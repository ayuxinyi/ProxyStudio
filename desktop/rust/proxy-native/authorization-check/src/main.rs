#![deny(unsafe_op_in_unsafe_fn)]

mod boundary;

use serde_json::{Value, json};
use std::ffi::c_int;

fn check(mode: c_int, name: &str, invalid: Option<bool>) -> Result<Value, String> {
    let (error, report) = boundary::invoke(mode, invalid)?;
    let expected = if invalid.is_some() {
        "系统代理配置编码无效"
    } else if report.create_status != 0 {
        "无法创建系统网络配置授权，未提交更改"
    } else if report.request_status == -60006 {
        "已取消系统网络配置授权，未提交更改"
    } else if report.request_status != 0 {
        "系统网络配置授权被拒绝，未提交更改"
    } else {
        "无法打开已授权的网络偏好设置，未提交更改"
    };
    let authorized = invalid.is_none() && report.create_status == 0;
    let prefs = u32::from(authorized && report.request_status == 0);
    if !error.starts_with(expected)
        || report.creates != u32::from(invalid.is_none())
        || report.requests != u32::from(authorized)
        || report.frees != u32::from(authorized)
        || report.preferences != prefs
        || report.violations != 0
        || report.create_flags != 0
        || (authorized && report.request_flags != 3)
        || report.query_flags != 0
        || report.free_flags != 0
        || (mode != 5
            && invalid.is_none()
            && report.create_status != if mode == 0 { -60005 } else { 0 })
        || (invalid.is_none()
            && (1..=4).contains(&mode)
            && report.request_status != [-60006, -60005, -60007, 0][mode as usize - 1])
    {
        return Err(format!("{name}: native authorization contract mismatch"));
    }
    if mode == 5
        && (report.create_status != 0 || ![-60005, -60007, 0].contains(&report.request_status))
    {
        return Err(format!(
            "{name}: unexpected real Security status {} / {}",
            report.create_status, report.request_status
        ));
    }
    Ok(json!({
        "case": name, "evidence": if invalid.is_some() { "native-input-validation" } else if mode == 5 { "real-security-query-only" } else { "injected-native-boundary" },
        "error": error, "createCalls": report.creates, "rightsCalls": report.requests,
        "freeCalls": report.frees, "fencedPreferencesCalls": report.preferences,
        "contractViolations": report.violations,
        "createStatus": (report.create_status != i32::MIN).then_some(report.create_status),
        "rightsStatus": (report.request_status != i32::MIN).then_some(report.request_status),
        "productionRequestFlags": authorized.then_some(report.request_flags),
        "actualQueryFlags": (mode == 5).then_some(report.query_flags),
    }))
}

fn run() -> Result<(), String> {
    if std::env::args_os().len() != 1 {
        return Err(
            "此开发检查不接受参数；只运行注入测试和无交互权限查询，不支持真实授权或系统写入".into(),
        );
    }
    let mut cases = Vec::new();
    for (mode, name, invalid) in [
        (4, "invalid-before-no-authorization", Some(false)),
        (4, "invalid-after-no-authorization", Some(true)),
        (0, "create-denied", None),
        (1, "canceled", None),
        (2, "denied", None),
        (3, "interaction-not-allowed", None),
        (4, "success-stopped-by-preferences-fence", None),
        (5, "real-security-existing-rights-query", None),
    ] {
        cases.push(check(mode, name, invalid)?);
    }
    println!(
        "{}",
        json!({
            "passed": true, "cases": cases, "systemWriteCalls": 0,
            "interactiveAuthorizationAttempted": false, "realDialogCancellationVerified": false,
        })
    );
    Ok(())
}

fn main() {
    if let Err(error) = run() {
        eprintln!("{error}");
        std::process::exit(1);
    }
}

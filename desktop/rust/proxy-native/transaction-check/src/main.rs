#![deny(unsafe_op_in_unsafe_fn)]

mod boundary;

use serde_json::{Value, json};

const CASES: [(&str, Option<&str>); 20] = [
    ("success", None),
    (
        "authorized-session-unavailable",
        Some("无法打开已授权的网络偏好设置，未提交更改"),
    ),
    ("lock-busy", Some("网络偏好设置正忙或无法锁定，未提交更改")),
    ("current-location-unavailable", Some("无法读取当前网络位置")),
    ("current-services-unavailable", Some("无法读取当前网络服务")),
    (
        "selected-service-removed",
        Some("网络服务已移除或不属于当前网络位置，请重新选择服务"),
    ),
    (
        "same-name-service-recreated",
        Some("网络服务已移除或不属于当前网络位置，请重新选择服务"),
    ),
    (
        "proxy-protocol-missing",
        Some("此网络服务没有可管理的代理协议，请在系统设置中检查该服务"),
    ),
    (
        "proxy-protocol-disabled",
        Some("此网络服务的代理协议已停用，请在系统设置中检查该服务"),
    ),
    (
        "concurrent-proxy-change",
        Some("系统代理配置已被其他程序修改，已停止覆盖。请刷新后重试"),
    ),
    ("stage-failed", Some("无法设置系统代理配置，未提交更改")),
    (
        "commit-failed",
        Some("系统代理配置提交失败，请刷新状态并检查备份"),
    ),
    (
        "apply-failed-after-save",
        Some("配置已保存，但应用到运行系统失败，可能部分生效。请刷新状态或使用备份恢复"),
    ),
    ("clear-configuration", None),
    ("create-from-absent", None),
    ("semantic-dictionary-equality", None),
    (
        "absent-versus-empty-conflict",
        Some("系统代理配置已被其他程序修改，已停止覆盖。请刷新后重试"),
    ),
    (
        "empty-versus-absent-conflict",
        Some("系统代理配置已被其他程序修改，已停止覆盖。请刷新后重试"),
    ),
    (
        "opaque-field-conflict",
        Some("系统代理配置已被其他程序修改，已停止覆盖。请刷新后重试"),
    ),
    ("stable-id-renamed-and-reordered", None),
];

fn expected_trace(mode: usize) -> (Vec<&'static str>, Vec<&'static str>) {
    let full = [
        "create-authorization",
        "authorize",
        "open-preferences",
        "lock",
        "current-location",
        "services",
        "service-id",
        "protocol",
        "protocol-enabled",
        "read-current",
        "stage",
        "commit",
        "apply",
    ];
    let end = match mode {
        1 => 3,
        2 => 4,
        3 => 5,
        4 => 6,
        5 | 6 => 7,
        7 => 8,
        8 => 9,
        9 | 16..=18 => 10,
        10 => 11,
        11 => 12,
        _ => 13,
    };
    let mut trace = full[..end].to_vec();
    let ids = match mode {
        1..=4 => vec![],
        5 => vec!["synthetic-other-id"],
        6 => vec!["synthetic-recreated-id", "synthetic-other-id"],
        19 => vec!["synthetic-other-id", "synthetic-selected-id"],
        _ => vec!["synthetic-selected-id"],
    };
    if ids.len() == 2 {
        trace.insert(7, "service-id");
    }
    if mode != 1 && mode != 2 {
        trace.push("unlock");
    }
    trace.push("free-authorization");
    (trace, ids)
}

fn check(mode: usize, name: &str, expected_error: Option<&str>) -> Result<Value, String> {
    let (outcome, report) = boundary::invoke(mode as i32)?;
    match (&outcome, expected_error) {
        (Ok(()), None) => {}
        (Err(error), Some(expected)) if error.starts_with(expected) => {}
        _ => return Err(format!("{name}: unexpected result {outcome:?}")),
    }
    let (trace, ids) = expected_trace(mode);
    let references = match mode {
        1 => 0,
        2 | 3 => 1,
        4 => 2,
        5 | 6 => 3,
        7 => 4,
        _ => 5,
    };
    if report["events"] != json!(trace)
        || report["visitedIDs"] != json!(ids)
        || report["referencesIssued"] != references
        || report["referencesIssued"] != report["referencesReleased"]
        || report["outstandingReferences"] != 0
        || report["authorizationLive"] != false
        || report["lockLive"] != false
    {
        return Err(format!("{name}: ordering/cleanup mismatch: {report}"));
    }
    let success = expected_error.is_none();
    let staged = if success || mode == 11 || mode == 12 {
        "target"
    } else {
        "current"
    };
    let persisted = if success || mode == 12 {
        "target"
    } else {
        "current"
    };
    let runtime = if success { "target" } else { "current" };
    for (actual, expected) in [
        ("staged", staged),
        ("persisted", persisted),
        ("runtime", runtime),
        ("otherAfter", "otherBefore"),
    ] {
        if !boundary::equal(&report[actual], &report[expected])? {
            return Err(format!("{name}: {actual} did not match {expected}"));
        }
    }
    Ok(json!({"case": name, "passed": true, "error": outcome.err(), "report": report}))
}

fn run() -> Result<(), String> {
    // Reject arguments before any Objective-C or production FFI entrypoint.
    if std::env::args_os().len() != 1 {
        return Err(
            "此开发检查不接受参数；只运行合成事务，不请求真实授权或访问系统网络偏好设置".into(),
        );
    }
    let mut cases = Vec::new();
    for (mode, (name, error)) in CASES.iter().enumerate() {
        cases.push(check(mode, name, *error)?);
    }
    println!(
        "{}",
        json!({"passed": true, "cases": cases,
        "evidence": "injected-shared-native-transaction", "realAuthorizationRequested": false,
        "realPreferencesOpened": false, "realSystemWriteCalls": 0,
        "realNetworkSwitchVerified": false, "realPartialApplyVerified": false})
    );
    Ok(())
}

fn main() {
    if let Err(error) = run() {
        eprintln!("{error}");
        std::process::exit(1);
    }
}

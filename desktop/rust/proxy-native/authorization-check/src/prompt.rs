#![deny(unsafe_op_in_unsafe_fn)]

mod boundary;

use boundary::Report;
use serde_json::{Value, json};

fn summarize(error: &str, report: &Report) -> Result<Value, String> {
    let created = report.create_status == 0;
    let granted = created && report.request_status == 0;
    let expected = if !created {
        "无法创建系统网络配置授权，未提交更改"
    } else if report.request_status == -60006 {
        "已取消系统网络配置授权，未提交更改"
    } else if !granted {
        "系统网络配置授权被拒绝，未提交更改"
    } else {
        "无法打开已授权的网络偏好设置，未提交更改"
    };
    if report.creates != 1
        || report.requests != u32::from(created)
        || report.frees != u32::from(created)
        || report.preferences != u32::from(granted)
        || report.violations != 0
        || report.create_flags != 0
        || report.free_flags != 0
        || (created && (report.request_flags != 3 || report.query_flags != 3))
        || (!created && (report.request_flags != 0 || report.query_flags != 0))
        || !error.starts_with(expected)
    {
        return Err("原生授权契约或写入拦截检查失败".into());
    }
    let outcome = if !created {
        "create-failed"
    } else {
        match report.request_status {
            0 => "granted",
            -60006 => "canceled",
            -60005 => "denied",
            -60007 => "interaction-not-allowed",
            _ => "error",
        }
    };
    Ok(json!({
        "boundaryCheckPassed": created && [0, -60006, -60005, -60007].contains(&report.request_status),
        "authorizationAttempted": true, "authorizationOutcome": outcome,
        "createStatus": report.create_status,
        "rightsStatus": created.then_some(report.request_status),
        "actualRequestFlags": created.then_some(report.query_flags),
        "createCalls": report.creates, "rightsCalls": report.requests, "freeCalls": report.frees,
        "fencedPreferencesCalls": report.preferences, "contractViolations": report.violations,
        "systemWriteCalls": 0, "realCancellationObserved": created && report.request_status == -60006,
        "realDenialObserved": created && report.request_status == -60005,
        "promptUIObserved": Value::Null, "nativeError": error,
    }))
}

fn run() -> Result<(), String> {
    let args: Vec<_> = std::env::args_os().skip(1).collect();
    if args.is_empty() {
        println!(
            "{}",
            json!({"status": "ready", "authorizationAttempted": false,
            "systemWriteCalls": 0, "requestCommand": "request"})
        );
        return Ok(());
    }
    if args.len() != 1 || args[0] != "request" {
        return Err("仅接受显式 request；默认不请求授权，不支持系统写入".into());
    }
    let (error, report) = boundary::invoke(6, None)?;
    println!("{}", summarize(&error, &report)?);
    Ok(())
}

fn main() {
    if let Err(error) = run() {
        eprintln!("{error}");
        std::process::exit(1);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn requested(status: i32) -> Report {
        Report {
            creates: 1,
            requests: 1,
            frees: 1,
            preferences: u32::from(status == 0),
            request_flags: 3,
            query_flags: 3,
            request_status: status,
            ..Report::default()
        }
    }

    #[test]
    fn success_does_not_claim_cancellation_or_a_visible_dialog() -> Result<(), String> {
        let result = summarize(
            "无法打开已授权的网络偏好设置，未提交更改（Success!）",
            &requested(0),
        )?;
        assert_eq!(result["authorizationOutcome"], "granted");
        assert_eq!(result["realCancellationObserved"], false);
        assert_eq!(result["realDenialObserved"], false);
        assert!(result["promptUIObserved"].is_null());
        Ok(())
    }

    #[test]
    fn cancellation_and_denial_remain_distinct_from_interaction_failure() -> Result<(), String> {
        for (status, canceled, denied) in [
            (-60006, true, false),
            (-60005, false, true),
            (-60007, false, false),
        ] {
            let message = if canceled {
                "已取消系统网络配置授权，未提交更改"
            } else {
                "系统网络配置授权被拒绝，未提交更改"
            };
            let result = summarize(message, &requested(status))?;
            assert_eq!(result["realCancellationObserved"], canceled);
            assert_eq!(result["realDenialObserved"], denied);
        }
        Ok(())
    }

    #[test]
    fn create_failure_and_unknown_status_are_not_acceptance_success() -> Result<(), String> {
        let failed = Report {
            creates: 1,
            create_status: -60008,
            request_status: i32::MIN,
            ..Report::default()
        };
        assert_eq!(
            summarize("无法创建系统网络配置授权，未提交更改", &failed)?["boundaryCheckPassed"],
            false
        );
        assert_eq!(
            summarize("系统网络配置授权被拒绝，未提交更改", &requested(-60008))?["boundaryCheckPassed"],
            false
        );
        Ok(())
    }

    #[test]
    fn wrong_flags_unreleased_authorization_and_premature_preferences_fail_closed() {
        for field in ["flags", "free", "preferences"] {
            let mut report = requested(-60006);
            match field {
                "flags" => report.query_flags = 0,
                "free" => report.frees = 0,
                _ => report.preferences = 1,
            }
            assert!(summarize("已取消系统网络配置授权，未提交更改", &report).is_err());
        }
    }
}

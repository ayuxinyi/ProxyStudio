//! Pure compatibility and field-shape rules. The backend must still enforce
//! scope/field allowlists, file targets and native configuration validity.

pub fn snapshot_compatibility(
    current_platform: &str,
    version: i64,
    platform: &str,
    network_service: &str,
    readable_system: bool,
) -> (bool, String) {
    let platform = if version == 3 && platform.is_empty() {
        "windows"
    } else {
        platform
    };
    if platform != current_platform {
        return (false, "此备份属于其他平台，不能在当前平台恢复".to_owned());
    }
    match (current_platform, version) {
        ("windows", 3) => (true, String::new()),
        ("darwin", 4) => {
            if readable_system && network_service.is_empty() {
                (false, "备份缺少网络服务标识，不能安全恢复".to_owned())
            } else {
                (true, String::new())
            }
        }
        _ => (
            false,
            "备份格式不兼容，请使用创建备份的原版本恢复".to_owned(),
        ),
    }
}

/// `allowed` and `item_count` are derived from the backend's allowlist and actual
/// value vector, not trusted fields accepted from an IPC client.
pub fn validate_field_value(
    scope: &str,
    allowed: bool,
    exists: bool,
    item_count: i64,
) -> Result<(), String> {
    if !allowed {
        return Err("快照包含未知字段".to_owned());
    }
    if exists && item_count == 0 {
        return Err("快照字段值无效".to_owned());
    }
    if scope != "git" && item_count > 1 {
        return Err("快照包含无效多值字段".to_owned());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::{snapshot_compatibility, validate_field_value};

    #[test]
    fn missing_service_matters_only_for_a_readable_macos_system_scope() {
        assert_eq!(
            snapshot_compatibility("darwin", 4, "darwin", "", false),
            (true, String::new())
        );
        assert_eq!(
            snapshot_compatibility("darwin", 4, "darwin", "", true),
            (false, "备份缺少网络服务标识，不能安全恢复".to_owned())
        );
        assert_eq!(
            snapshot_compatibility("windows", 3, "", "", true),
            (true, String::new())
        );
    }

    #[test]
    fn field_validation_keeps_original_error_precedence() {
        assert_eq!(
            validate_field_value("npm", false, true, 0),
            Err("快照包含未知字段".to_owned())
        );
        assert_eq!(
            validate_field_value("npm", true, true, 0),
            Err("快照字段值无效".to_owned())
        );
        assert_eq!(
            validate_field_value("npm", true, false, 2),
            Err("快照包含无效多值字段".to_owned())
        );
        assert_eq!(validate_field_value("git", true, true, 2), Ok(()));
    }
}

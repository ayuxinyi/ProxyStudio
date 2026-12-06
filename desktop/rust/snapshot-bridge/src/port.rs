//! Temporary migration entries for the shared snapshot policies.

#![forbid(unsafe_code)]

/// Port of `SnapshotCompatibility` (`internal/snapshotpolicy/validation.go:7`).
pub fn snapshot_compatibility(
    current_platform: String,
    version: i64,
    platform: String,
    network_service: String,
    readable_system: bool,
) -> Result<serde_json::Value, String> {
    let (compatible, reason) = proxy_core::snapshot::snapshot_compatibility(
        &current_platform,
        version,
        &platform,
        &network_service,
        readable_system,
    );
    Ok(serde_json::json!([compatible, reason]))
}

/// Port of `ValidateFieldValue` (`internal/snapshotpolicy/validation.go:28`).
pub fn validate_field_value(
    scope: String,
    allowed: bool,
    exists: bool,
    item_count: i64,
) -> Result<(), String> {
    proxy_core::snapshot::validate_field_value(&scope, allowed, exists, item_count)
}

#[cfg(test)]
mod tests {
    use super::{snapshot_compatibility, validate_field_value};

    #[test]
    fn compatibility_has_the_same_two_result_shape() {
        assert_eq!(
            snapshot_compatibility("windows".into(), 3, String::new(), String::new(), false),
            Ok(serde_json::json!([true, ""]))
        );
        assert_eq!(
            snapshot_compatibility("darwin".into(), 3, String::new(), String::new(), false),
            Ok(serde_json::json!([
                false,
                "此备份属于其他平台，不能在当前平台恢复"
            ]))
        );
    }

    #[test]
    fn field_error_types_and_text_are_preserved() {
        for (allowed, exists, count, message) in [
            (false, true, 0, "快照包含未知字段"),
            (true, true, 0, "快照字段值无效"),
            (true, false, 2, "快照包含无效多值字段"),
        ] {
            assert_eq!(
                validate_field_value("npm".into(), allowed, exists, count),
                Err(message.into())
            );
        }
    }

    #[test]
    fn git_multivalues_remain_valid() {
        assert_eq!(validate_field_value("git".into(), true, true, 2), Ok(()));
        assert_eq!(validate_field_value("npm".into(), true, false, 0), Ok(()));
    }
}

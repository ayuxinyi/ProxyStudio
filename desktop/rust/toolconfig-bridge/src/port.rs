//! Temporary calibration entries for the shared pure configuration decoders.

#![forbid(unsafe_code)]

/// Port of `ParseGitOutput` (`internal/toolconfig/parse.go:17`).
pub fn parse_git_output(output: String) -> Result<serde_json::Value, String> {
    serde_json::to_value(proxy_config::parse_git_output(&output)).map_err(|error| error.to_string())
}

/// Port of `ParseNpmOutput` (`internal/toolconfig/parse.go:21`).
pub fn parse_npm_output(output: String) -> Result<serde_json::Value, String> {
    let values = proxy_config::parse_npm_output(&output)?;
    serde_json::to_value(values).map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn git_return_shape_keeps_presence_and_items() {
        assert_eq!(
            parse_git_output("\0".into()),
            Ok(serde_json::json!({"exists":true,"items":[""]}))
        );
    }

    #[test]
    fn npm_missing_values_are_null_slices() {
        assert_eq!(
            parse_npm_output("{}".into()),
            Ok(
                serde_json::json!({"proxy":{"exists":false,"items":null},"https-proxy":{"exists":false,"items":null}})
            )
        );
    }

    #[test]
    fn invalid_npm_types_are_errors() {
        assert_eq!(
            parse_npm_output(r#"{"proxy":true}"#.into()),
            Err("npm 用户代理配置不是受支持的字符串值".into())
        );
    }
}

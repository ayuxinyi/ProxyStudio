//! Temporary migration entry point for the shared Rust endpoint rules.

#![forbid(unsafe_code)]

pub fn validate_endpoint(value: String, optional: bool) -> Result<(), String> {
    proxy_core::endpoint::validate_endpoint(&value, optional)
}

#[cfg(test)]
mod tests {
    use super::validate_endpoint;

    const ADDRESS_ERROR: &str = "地址应为 host:port，IPv6 使用 [::1]:端口";
    const PORT_ERROR: &str = "端口必须在 1–65535 之间";

    #[test]
    fn accepts_supported_addresses_and_optional_empty_input() {
        assert_eq!(validate_endpoint(String::new(), true), Ok(()));
        for value in [
            "localhost:1",
            "my-proxy.local:65535",
            "127.0.0.1:00080",
            "[::1]:80",
            "[::ffff:192.0.2.1]:443",
            "[localhost]:+80",
        ] {
            assert_eq!(
                validate_endpoint(value.to_owned(), false),
                Ok(()),
                "{value}"
            );
        }
    }

    #[test]
    fn preserves_error_messages_and_validation_order() {
        for (value, message) in [
            ("", ADDRESS_ERROR),
            (":80", ADDRESS_ERROR),
            ("::1:80", ADDRESS_ERROR),
            ("[::1]:80:90", ADDRESS_ERROR),
            ("localhost:80]", ADDRESS_ERROR),
            ("localhost:0", PORT_ERROR),
            ("localhost:65536", PORT_ERROR),
            ("localhost:-1", PORT_ERROR),
            ("localhost:８０", PORT_ERROR),
            ("主机:0", PORT_ERROR),
            ("a..b:80", "主机名无效"),
            ("-host:80", "主机名无效"),
            ("host.:80", "主机名无效"),
            ("主机:80", "主机名含非法字符"),
            ("[fe80::1%en0]:80", "主机名含非法字符"),
        ] {
            assert_eq!(
                validate_endpoint(value.to_owned(), false),
                Err(message.to_owned()),
                "{value}"
            );
        }
    }

    #[test]
    fn enforces_dns_byte_limits() {
        assert_eq!(
            validate_endpoint(format!("{}abc:80", "a.".repeat(125)), false),
            Ok(())
        );
        assert_eq!(
            validate_endpoint(format!("{}:80", "a".repeat(254)), false),
            Err("主机名过长".to_owned())
        );
        assert_eq!(
            validate_endpoint(format!("{}:80", "a".repeat(64)), false),
            Err("主机名无效".to_owned())
        );
    }
}

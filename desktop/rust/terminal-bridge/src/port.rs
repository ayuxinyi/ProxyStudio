//! Temporary Go migration bridge for the shared terminal rules.

#![forbid(unsafe_code)]

/// Port of `TerminalCommand` (`internal/terminal/command.go:12`).
pub fn terminal_command(
    shell: String,
    http_endpoint: String,
    socks_endpoint: String,
) -> Result<String, String> {
    proxy_core::terminal::terminal_command(&shell, &http_endpoint, &socks_endpoint)
}

#[cfg(test)]
mod tests {
    use super::terminal_command;

    #[test]
    fn preserves_validation_order_and_error_text() {
        for (http, socks, expected) in [
            (
                "bad",
                "bad",
                "HTTP: 地址应为 host:port，IPv6 使用 [::1]:端口",
            ),
            (
                "localhost:80",
                "bad",
                "SOCKS: 地址应为 host:port，IPv6 使用 [::1]:端口",
            ),
            ("localhost:80", "", "不支持的终端类型"),
        ] {
            assert_eq!(
                terminal_command("unknown".into(), http.into(), socks.into()),
                Err(expected.into())
            );
        }
    }

    #[test]
    fn selects_proxy_protocol_without_changing_endpoints() {
        for shell in ["posix", "powershell"] {
            for (socks, all) in [
                ("", "http://[::1]:80"),
                ("socks.local:1080", "socks5://socks.local:1080"),
            ] {
                let result = terminal_command(shell.into(), "[::1]:80".into(), socks.into());
                assert!(result.is_ok());
                if let Ok(command) = result {
                    assert!(command.contains("HTTP_PROXY='http://[::1]:80'"));
                    assert!(command.contains(&format!("ALL_PROXY='{all}'")));
                }
            }
        }
    }

    #[test]
    fn keeps_bypass_expansion_in_the_generated_shell() {
        let result = terminal_command("posix".into(), "localhost:80".into(), String::new());
        assert!(result.is_ok());
        if let Ok(command) = result {
            assert!(
                command.contains(
                    "export NO_PROXY=\"${NO_PROXY-${no_proxy-localhost,127.0.0.1,::1}}\""
                )
            );
            assert!(command.ends_with("export no_proxy=\"${no_proxy-$NO_PROXY}\""));
        }
    }
}

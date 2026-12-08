//! Shell command generation. This module never reads or modifies a process environment.

use crate::endpoint::validate_endpoint;

pub fn terminal_command(
    shell: &str,
    http_endpoint: &str,
    socks_endpoint: &str,
) -> Result<String, String> {
    validate_endpoint(http_endpoint, false).map_err(|e| format!("HTTP: {e}"))?;
    validate_endpoint(socks_endpoint, true).map_err(|e| format!("SOCKS: {e}"))?;
    let http = format!("http://{http_endpoint}");
    let all = if socks_endpoint.is_empty() {
        http.clone()
    } else {
        format!("socks5://{socks_endpoint}")
    };
    match shell {
        "posix" => {
            let mut command = format!(
                "export HTTP_PROXY={} HTTPS_PROXY={} ALL_PROXY={}\n",
                quote_posix(&http),
                quote_posix(&http),
                quote_posix(&all),
            );
            command.push_str(concat!(
                "export http_proxy=\"$HTTP_PROXY\" https_proxy=\"$HTTPS_PROXY\" all_proxy=\"$ALL_PROXY\"\n",
                "export NO_PROXY=\"${NO_PROXY-${no_proxy-localhost,127.0.0.1,::1}}\"\n",
                "export no_proxy=\"${no_proxy-$NO_PROXY}\"",
            ));
            Ok(command)
        }
        "powershell" => {
            let mut command = format!(
                "$env:HTTP_PROXY={}; $env:HTTPS_PROXY={}; $env:ALL_PROXY={}",
                quote_powershell(&http),
                quote_powershell(&http),
                quote_powershell(&all),
            );
            command.push_str(
                "; if ($null -eq $env:NO_PROXY) { $env:NO_PROXY='localhost,127.0.0.1,::1' }",
            );
            Ok(command)
        }
        _ => Err("不支持的终端类型".to_owned()),
    }
}

fn quote_posix(value: &str) -> String {
    format!("'{}'", value.replace('\'', "'\"'\"'"))
}

fn quote_powershell(value: &str) -> String {
    format!("'{}'", value.replace('\'', "''"))
}

#[cfg(test)]
mod tests {
    use super::{quote_posix, quote_powershell};

    #[test]
    fn quotes_remain_literal_even_if_the_validator_changes_later() {
        assert_eq!(quote_posix("a'b$(false)"), "'a'\"'\"'b$(false)'");
        assert_eq!(quote_powershell("a'b$(false)"), "'a''b$(false)'");
    }
}

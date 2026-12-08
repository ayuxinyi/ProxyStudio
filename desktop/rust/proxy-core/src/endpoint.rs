//! Proxy endpoint validation with the reference Go syntax and error ordering.

use std::net::IpAddr;

const ADDRESS_ERROR: &str = "地址应为 host:port，IPv6 使用 [::1]:端口";
const PORT_ERROR: &str = "端口必须在 1–65535 之间";

/// Port of `ValidateEndpoint` (`internal/endpoint/validation.go:13`).
pub fn validate_endpoint(value: &str, optional: bool) -> Result<(), String> {
    if value.is_empty() && optional {
        return Ok(());
    }
    let (host, port) = split_host_port(value).ok_or(ADDRESS_ERROR)?;
    if port.parse::<u16>().map_or(true, |p| p == 0) {
        return Err(PORT_ERROR.to_owned());
    }
    if host.parse::<IpAddr>().is_ok() {
        return Ok(());
    }
    if host.len() > 253 {
        return Err("主机名过长".to_owned());
    }
    for label in host.split('.') {
        if label.is_empty() || label.len() > 63 || label.starts_with('-') || label.ends_with('-') {
            return Err("主机名无效".to_owned());
        }
        if !label
            .bytes()
            .all(|c| c.is_ascii_alphanumeric() || c == b'-')
        {
            return Err("主机名含非法字符".to_owned());
        }
    }
    Ok(())
}

fn split_host_port(value: &str) -> Option<(&str, &str)> {
    let (prefix, port) = value.rsplit_once(':')?;
    if port.contains(['[', ']']) {
        return None;
    }
    // Go's SplitHostPort also accepts bracketed DNS names. Preserve that
    // behavior rather than tightening the input contract during migration.
    let host = if prefix.starts_with('[') {
        prefix.strip_prefix('[')?.strip_suffix(']')?
    } else {
        if prefix.contains(':') {
            return None;
        }
        prefix
    };
    if host.is_empty() || host.contains(['[', ']']) {
        return None;
    }
    Some((host, port))
}

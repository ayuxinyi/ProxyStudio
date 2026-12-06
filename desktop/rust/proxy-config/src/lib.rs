//! Output decoding only. Tool discovery, environment and subprocesses belong in
//! proxy-tools; keeping them out lets this crate be calibrated independently.

#![forbid(unsafe_code)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

const NPM_VALUE_ERROR: &str = "npm 用户代理配置不是受支持的字符串值";

#[derive(Clone, Debug, Default, Deserialize, Eq, PartialEq, Serialize)]
pub struct ConfigValue {
    pub exists: bool,
    // Go's nil slice is null, distinct from an explicit empty array.
    pub items: Option<Vec<String>>,
}

pub type ConfigValues = BTreeMap<String, ConfigValue>;

pub fn parse_git_output(output: &str) -> ConfigValue {
    ConfigValue {
        exists: true,
        items: Some(
            output
                .strip_suffix('\0')
                .unwrap_or(output)
                .split('\0')
                .map(str::to_owned)
                .collect(),
        ),
    }
}

pub fn parse_npm_output(output: &str) -> Result<ConfigValues, String> {
    // Typed values validate every duplicate occurrence, including an invalid
    // value subsequently overwritten by a string, as encoding/json does.
    let parsed: Option<BTreeMap<String, Option<String>>> =
        serde_json::from_str(&normalize_surrogates(output))
            .map_err(|_| NPM_VALUE_ERROR.to_owned())?;
    let mut parsed = parsed.unwrap_or_default();
    Ok(["proxy", "https-proxy"]
        .into_iter()
        .map(|key| {
            let value = match parsed.remove(key).flatten() {
                Some(value) => ConfigValue {
                    exists: true,
                    items: Some(vec![value]),
                },
                None => ConfigValue::default(),
            };
            (key.to_owned(), value)
        })
        .collect())
}

// encoding/json replaces each invalid UTF-8 byte; from_utf8_lossy may replace
// an incomplete multi-byte sequence just once. Git files can contain it.
pub fn decode_go_utf8(mut bytes: &[u8]) -> String {
    let mut output = String::new();
    while !bytes.is_empty() {
        match std::str::from_utf8(bytes) {
            Ok(valid) => {
                output.push_str(valid);
                break;
            }
            Err(error) => {
                let valid_len = error.valid_up_to();
                if let Ok(valid) = std::str::from_utf8(&bytes[..valid_len]) {
                    output.push_str(valid);
                }
                let invalid_len = error.error_len().unwrap_or(bytes.len() - valid_len);
                output.extend(std::iter::repeat_n('\u{fffd}', invalid_len));
                bytes = &bytes[valid_len + invalid_len..];
            }
        }
    }
    output
}

fn unicode_escape(bytes: &[u8], offset: usize) -> Option<u16> {
    let escape = bytes.get(offset..offset + 6)?;
    if &escape[..2] != b"\\u" {
        return None;
    }
    let mut value = 0;
    for byte in &escape[2..] {
        value = value * 16 + char::from(*byte).to_digit(16)? as u16;
    }
    Some(value)
}

// Go accepts isolated UTF-16 surrogates in JSON strings and replaces them with
// U+FFFD. Preserve that without relaxing other JSON syntax or value types.
fn normalize_surrogates(input: &str) -> String {
    let bytes = input.as_bytes();
    let mut output = String::with_capacity(input.len());
    let mut in_string = false;
    let mut offset = 0;
    while let Some(ch) = input[offset..].chars().next() {
        if in_string && ch == '\\' {
            if let Some(value) = unicode_escape(bytes, offset) {
                if (0xd800..=0xdbff).contains(&value)
                    && unicode_escape(bytes, offset + 6)
                        .is_some_and(|low| (0xdc00..=0xdfff).contains(&low))
                {
                    output.push_str(&input[offset..offset + 12]);
                    offset += 12;
                    continue;
                }
                if (0xd800..=0xdfff).contains(&value) {
                    output.push_str("\\ufffd");
                    offset += 6;
                    continue;
                }
            }
            output.push(ch);
            offset += 1;
            if let Some(escaped) = input[offset..].chars().next() {
                output.push(escaped);
                offset += escaped.len_utf8();
            }
            continue;
        }
        if ch == '"' {
            in_string = !in_string;
        }
        output.push(ch);
        offset += ch.len_utf8();
    }
    output
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn git_keeps_newlines_multivalues_and_explicit_empty() {
        assert_eq!(
            parse_git_output("one\nline\0\0").items,
            Some(vec!["one\nline".into(), String::new()])
        );
        assert!(parse_git_output("").exists);
        assert_eq!(parse_git_output("").items, Some(vec![String::new()]));
    }

    #[test]
    fn npm_distinguishes_absent_and_empty_without_expansion() {
        let values = parse_npm_output(r#"{"proxy":"${KEEP}","https-proxy":""}"#);
        assert!(values.is_ok());
        if let Ok(values) = values {
            assert_eq!(values["proxy"].items, Some(vec!["${KEEP}".into()]));
            assert_eq!(values["https-proxy"].items, Some(vec![String::new()]));
        }
        assert_eq!(
            parse_npm_output("null"),
            Ok(BTreeMap::from([
                ("proxy".into(), ConfigValue::default()),
                ("https-proxy".into(), ConfigValue::default())
            ]))
        );
    }

    #[test]
    fn npm_preserves_go_json_error_and_surrogate_rules() {
        assert_eq!(
            parse_npm_output(r#"{"proxy":true,"proxy":"later"}"#),
            Err(NPM_VALUE_ERROR.into())
        );
        assert_eq!(
            parse_npm_output(r#"{"proxy":"\ud800","https-proxy":"\\ud800"}"#).map(|values| (
                values["proxy"].items.clone(),
                values["https-proxy"].items.clone()
            )),
            Ok((Some(vec!["\u{fffd}".into()]), Some(vec!["\\ud800".into()])))
        );
    }

    #[test]
    fn invalid_utf8_is_replaced_per_byte() {
        assert_eq!(decode_go_utf8(b"x\xf0\x9fy"), "x\u{fffd}\u{fffd}y");
        assert_eq!(decode_go_utf8("中文".as_bytes()), "中文");
    }
}

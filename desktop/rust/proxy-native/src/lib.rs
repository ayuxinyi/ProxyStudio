//! Safe typed interface around the shared Objective-C OS boundary. No passwords,
//! shell, Keychain access or JSON conversion of the opaque property list.
#![deny(unsafe_op_in_unsafe_fn)]

mod ffi;

use base64::{Engine, engine::general_purpose::STANDARD};
use serde::{Deserialize, Serialize, de::DeserializeOwned};

#[derive(Clone, Debug, Default, Deserialize, Eq, PartialEq, Serialize)]
#[serde(default)]
pub struct Value {
    pub exists: bool,
    pub items: Option<Vec<String>>,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub kind: String,
}

impl Value {
    pub fn text(value: impl Into<String>) -> Self {
        Self {
            exists: true,
            items: Some(vec![value.into()]),
            kind: String::new(),
        }
    }
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
pub struct NetworkService {
    pub id: String,
    pub name: String,
    pub enabled: bool,
}

#[derive(Debug, Deserialize)]
pub struct Status {
    pub enabled: bool,
    pub summary: String,
}

fn decode<T: DeserializeOwned>(json: Result<String, String>) -> Result<T, String> {
    serde_json::from_str(&json?).map_err(|_| "无法解析系统配置结果".into())
}

fn native(value: &Value) -> Result<(std::ffi::CString, bool), String> {
    let items = value.items.as_deref().unwrap_or_default();
    if !value.exists {
        if !items.is_empty() || !value.kind.is_empty() {
            return Err("空系统代理配置格式无效".into());
        }
        return Ok((ffi::string("")?, false));
    }
    if value.kind != "plist" || items.len() != 1 || items[0].len() > 4 << 20 {
        return Err("系统代理配置格式无效".into());
    }
    STANDARD
        .decode(&items[0])
        .map_err(|_| "系统代理配置编码无效")?;
    Ok((ffi::string(&items[0])?, true))
}

fn service_id(id: &str) -> Result<std::ffi::CString, String> {
    if id.is_empty() || id.len() > 256 || id.contains(['\0', '\r', '\n']) {
        return Err("网络服务标识无效，请重新选择网络服务".into());
    }
    ffi::string(id)
}

pub fn services() -> Result<Vec<NetworkService>, String> {
    // SAFETY: the bridge writes only the initialized out pointer; ffi::result owns it.
    decode(ffi::result(|error| unsafe {
        ffi::ps_system_services(error)
    }))
}

pub fn read(id: &str) -> Result<Value, String> {
    let id = service_id(id)?;
    // SAFETY: the borrowed CString remains alive; returned strings go to ffi::result.
    decode(ffi::result(|error| unsafe {
        ffi::ps_system_read(id.as_ptr(), error)
    }))
}

fn endpoint(value: &str) -> Result<(String, u16), String> {
    proxy_core::endpoint::validate_endpoint(value, false)?;
    let (host, port) = value.rsplit_once(':').ok_or("代理地址格式无效")?;
    Ok((
        host.trim_start_matches('[').trim_end_matches(']').into(),
        port.parse().map_err(|_| "代理端口无效")?,
    ))
}

pub fn prepare(current: &Value, enabled: bool, http: &str, socks: &str) -> Result<Value, String> {
    let (value, exists) = native(current)?;
    let (http, http_port, socks, socks_port) = if enabled {
        let (host, port) = endpoint(http)?;
        let (socks, socks_port) = if socks.is_empty() {
            (String::new(), 0)
        } else {
            endpoint(socks)?
        };
        (host, port, socks, socks_port)
    } else {
        (String::new(), 0, String::new(), 0)
    };
    let http = ffi::string(&http)?;
    let socks = ffi::string(&socks)?;
    // SAFETY: owned CStrings and the initialized error pointer live through the
    // synchronous call. This prepares an in-memory plist and never writes preferences.
    decode(ffi::result(|error| unsafe {
        ffi::ps_system_prepare(
            value.as_ptr(),
            exists.into(),
            enabled.into(),
            http.as_ptr(),
            http_port.into(),
            socks.as_ptr(),
            socks_port.into(),
            error,
        )
    }))
}

pub fn status(current: &Value) -> Result<Status, String> {
    let (value, exists) = native(current)?;
    // SAFETY: CString lives through the synchronous, non-mutating call.
    decode(ffi::result(|error| unsafe {
        ffi::ps_system_status(value.as_ptr(), exists.into(), error)
    }))
}

pub fn equal(left: &Value, right: &Value) -> bool {
    let (Ok((left, a)), Ok((right, b))) = (native(left), native(right)) else {
        return false;
    };
    // SAFETY: both CString owners remain alive; this only compares decoded dictionaries.
    unsafe { ffi::ps_system_equal(left.as_ptr(), a.into(), right.as_ptr(), b.into()) != 0 }
}

pub fn write(id: &str, before: &Value, after: &Value) -> Result<(), String> {
    let id = service_id(id)?;
    let (before, a) = native(before).map_err(|error| format!("原系统代理配置无效: {error}"))?;
    let (after, b) = native(after).map_err(|error| format!("目标系统代理配置无效: {error}"))?;
    ffi::write(&id, &before, a, &after, b)
}

#[cfg(test)]
mod tests;

use std::collections::BTreeMap;
use std::path::PathBuf;

pub use proxy_native::{NetworkService, Value};
use serde::{
    Deserialize, Deserializer, Serialize,
    de::{MapAccess, Visitor},
};

pub type Values = BTreeMap<String, Value>;

#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Settings {
    pub http: String,
    pub socks: String,
    pub preset: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub network_service: String,
}
impl Default for Settings {
    fn default() -> Self {
        Self {
            http: "127.0.0.1:7897".into(),
            socks: "127.0.0.1:7898".into(),
            preset: "Clash Verge".into(),
            network_service: String::new(),
        }
    }
}
impl Settings {
    pub fn validate(&self) -> Result<(), String> {
        proxy_core::endpoint::validate_endpoint(&self.http, false)
            .map_err(|error| format!("HTTP: {error}"))?;
        proxy_core::endpoint::validate_endpoint(&self.socks, true)
            .map_err(|error| format!("SOCKS: {error}"))
    }
}

// Go unmarshals into initialized settings: absent/null fields retain their
// previous value, including a preceding duplicate field. Unknown fields survive
// on disk because reads never rewrite the settings file.
impl<'de> Deserialize<'de> for Settings {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct SettingsVisitor;
        impl<'de> Visitor<'de> for SettingsVisitor {
            type Value = Settings;
            fn expecting(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str("proxy settings")
            }
            fn visit_map<M: MapAccess<'de>>(self, mut map: M) -> Result<Settings, M::Error> {
                let mut settings = Settings::default();
                while let Some(key) = map.next_key::<String>()? {
                    // encoding/json matches these ASCII names case-insensitively,
                    // including Unicode simple-fold equivalents of S and K.
                    let folded: String = key
                        .chars()
                        .map(|ch| match ch {
                            '\u{017f}' => 'S',
                            '\u{212a}' => 'K',
                            other => other.to_ascii_uppercase(),
                        })
                        .collect();
                    let field = match folded.as_str() {
                        "HTTP" => &mut settings.http,
                        "SOCKS" => &mut settings.socks,
                        "PRESET" => &mut settings.preset,
                        "NETWORKSERVICE" => &mut settings.network_service,
                        _ => {
                            map.next_value::<serde::de::IgnoredAny>()?;
                            continue;
                        }
                    };
                    if let Some(value) = map.next_value::<Option<String>>()? {
                        *field = value;
                    }
                }
                Ok(settings)
            }
        }
        deserializer.deserialize_map(SettingsVisitor)
    }
}

#[derive(Clone, Debug, Default, Deserialize, Eq, PartialEq, Serialize)]
#[serde(default)]
pub struct ScopeState {
    pub id: String,
    pub readable: bool,
    pub enabled: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub summary: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
    pub values: Option<Values>,
}

#[derive(Clone, Debug, Default, Deserialize, Eq, PartialEq, Serialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Snapshot {
    pub version: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub platform: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub network_service: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub network_service_name: String,
    pub created_at: String,
    #[serde(deserialize_with = "null_scopes")]
    pub scopes: Vec<ScopeState>,
}
fn null_scopes<'de, D: Deserializer<'de>>(deserializer: D) -> Result<Vec<ScopeState>, D::Error> {
    Ok(Option::<Vec<ScopeState>>::deserialize(deserializer)?.unwrap_or_default())
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SnapshotInfo {
    pub id: String,
    pub created_at: String,
    pub legacy: bool,
    pub platform: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub network_service_name: String,
    pub compatible: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub reason: String,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct ResultItem {
    pub scope: String,
    pub success: bool,
    pub message: String,
}
#[derive(Debug, Deserialize, Serialize)]
pub struct Report {
    pub backup: String,
    pub results: Vec<ResultItem>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Dashboard {
    pub scopes: Vec<ScopeState>,
    pub settings: Settings,
    pub network_services: Vec<NetworkService>,
    pub http_reachable: bool,
    pub socks_reachable: bool,
    pub reachability_checked: bool,
    pub updated_at: String,
    pub data_dir: PathBuf,
}

pub fn compatibility(snapshot: &Snapshot) -> (bool, String) {
    proxy_core::snapshot::snapshot_compatibility(
        "darwin",
        snapshot.version,
        &snapshot.platform,
        &snapshot.network_service,
        snapshot
            .scopes
            .iter()
            .any(|scope| scope.id == "system" && scope.readable),
    )
}

pub(crate) fn same(expected: &Value, actual: &Value) -> bool {
    expected.exists == actual.exists
        && (!expected.exists
            || expected.items == actual.items
                && (expected.kind.is_empty() || expected.kind == actual.kind))
}

pub(crate) fn now() -> Result<String, String> {
    time::OffsetDateTime::now_utc()
        .format(&time::format_description::well_known::Rfc3339)
        .map_err(|_| "无法读取当前时间".into())
}

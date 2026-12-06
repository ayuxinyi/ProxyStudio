use std::path::{Path, PathBuf};

use proxy_tools::{ConfigValues, ReadOnlyTools, Scope};
use serde::{Deserialize, Serialize};

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(default, rename_all = "camelCase")]
pub struct Settings {
    pub http: String,
    pub socks: String,
    pub preset: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub network_service: Option<String>,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            http: "127.0.0.1:7897".into(),
            socks: "127.0.0.1:7898".into(),
            preset: "Clash Verge".into(),
            network_service: None,
        }
    }
}

impl Settings {
    fn validate(&self) -> Result<(), String> {
        proxy_core::endpoint::validate_endpoint(&self.http, false)
            .map_err(|error| format!("HTTP: {error}"))?;
        proxy_core::endpoint::validate_endpoint(&self.socks, true)
            .map_err(|error| format!("SOCKS: {error}"))
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Capabilities {
    platform: &'static str,
    scopes: [&'static str; 2],
    apps: bool,
    traffic: bool,
    tray: bool,
    auto_update: bool,
    auto_detect: bool,
    terminal: &'static str,
    read_only: bool,
    snapshots: bool,
    probe: bool,
}

pub fn readonly_capabilities() -> Capabilities {
    Capabilities {
        platform: "darwin",
        scopes: ["git", "npm"],
        apps: false,
        traffic: false,
        tray: false,
        auto_update: false,
        auto_detect: false,
        terminal: "posix",
        read_only: true,
        snapshots: false,
        probe: false,
    }
}

#[derive(Serialize)]
pub struct ScopeState {
    id: &'static str,
    readable: bool,
    enabled: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    target: Option<PathBuf>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
    values: Option<ConfigValues>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Dashboard {
    scopes: Vec<ScopeState>,
    settings: Settings,
    network_services: Vec<serde_json::Value>,
    http_reachable: bool,
    socks_reachable: bool,
    reachability_checked: bool,
    updated_at: String,
    data_dir: PathBuf,
}

pub struct ReadState {
    data_dir: PathBuf,
    gate: tokio::sync::Mutex<()>,
}

impl ReadState {
    pub fn new(data_dir: PathBuf) -> Self {
        Self {
            data_dir,
            gate: tokio::sync::Mutex::new(()),
        }
    }

    pub async fn dashboard(&self) -> Result<Dashboard, String> {
        let _guard = self.gate.lock().await;
        let settings = load_settings(&self.data_dir)?;
        let reader = ReadOnlyTools::default();
        let (git, npm) = tokio::join!(
            read_scope(&reader, Scope::Git, "git"),
            read_scope(&reader, Scope::Npm, "npm")
        );
        let updated_at = time::OffsetDateTime::now_utc()
            .format(&time::format_description::well_known::Rfc3339)
            .map_err(|_| "无法读取当前时间")?;
        Ok(Dashboard {
            scopes: vec![git, npm],
            settings,
            network_services: vec![],
            http_reachable: false,
            socks_reachable: false,
            reachability_checked: false,
            updated_at,
            data_dir: self.data_dir.clone(),
        })
    }
}

async fn read_scope(reader: &ReadOnlyTools, scope: Scope, id: &'static str) -> ScopeState {
    let mut state = ScopeState {
        id,
        readable: false,
        enabled: false,
        target: None,
        error: None,
        values: None,
    };
    let result = async {
        let path = reader.target(scope).await?;
        state.target = Some(path.clone());
        reader.read(scope, Some(&path)).await
    }
    .await;
    match result {
        Ok(values) => {
            state.readable = true;
            state.enabled = values.values().any(|value| {
                value.exists
                    && value
                        .items
                        .as_ref()
                        .is_some_and(|items| items.iter().any(|item| !item.is_empty()))
            });
            state.values = Some(values);
        }
        Err(error) => state.error = Some(error),
    }
    state
}

fn load_settings(root: &Path) -> Result<Settings, String> {
    let bytes = match std::fs::read(root.join("studio_settings.json")) {
        Ok(bytes) => bytes,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
            return Ok(Settings::default());
        }
        Err(_) => return Err("设置文件无法读取，未覆盖原文件".into()),
    };
    // Like Go unmarshalling into initialized settings: missing fields and a null
    // document keep defaults. Unknown historical fields are not rewritten.
    let settings = serde_json::from_slice::<Option<Settings>>(&bytes)
        .map_err(|_| "设置文件损坏，未覆盖原文件")?
        .unwrap_or_default();
    settings.validate()?;
    Ok(settings)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn settings_are_read_without_creating_or_rewriting_files()
    -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        assert_eq!(load_settings(root.path())?.http, "127.0.0.1:7897");
        assert_eq!(std::fs::read_dir(root.path())?.count(), 0);
        let path = root.path().join("studio_settings.json");
        for input in [
            "null",
            "{}",
            r#"{"http":"localhost:80","socks":"","extra":"retained"}"#,
        ] {
            std::fs::write(&path, input)?;
            assert!(load_settings(root.path()).is_ok());
            assert_eq!(std::fs::read_to_string(&path)?, input);
        }
        for input in ["{broken", r#"{"http":"bad"}"#, r#"{"http":true}"#] {
            std::fs::write(&path, input)?;
            assert!(load_settings(root.path()).is_err());
            assert_eq!(std::fs::read_to_string(&path)?, input);
        }
        Ok(())
    }
}

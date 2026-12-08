use std::path::{Path, PathBuf};
use std::sync::Arc;

pub use proxy_service::model::Settings;
use proxy_tools::{ConfigValues, ReadOnlyTools, Scope};
use serde::Serialize;

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Capabilities {
    platform: &'static str,
    scopes: &'static [&'static str],
    apps: bool,
    traffic: bool,
    pub(crate) tray: bool,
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
        scopes: &["git", "npm"],
        apps: false,
        traffic: false,
        tray: false,
        auto_update: false,
        auto_detect: false,
        terminal: "posix",
        read_only: true,
        snapshots: false,
        probe: true,
    }
}

pub fn writable_capabilities() -> Capabilities {
    Capabilities {
        scopes: &["system", "git", "npm"],
        read_only: false,
        snapshots: true,
        ..readonly_capabilities()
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
    writer: Option<Arc<proxy_service::Service>>,
}

impl ReadState {
    pub fn new(data_dir: PathBuf) -> Self {
        Self {
            data_dir,
            gate: tokio::sync::Mutex::new(()),
            writer: None,
        }
    }

    pub fn with_service(data_dir: PathBuf, writer: Arc<proxy_service::Service>) -> Self {
        Self {
            writer: Some(writer),
            ..Self::new(data_dir)
        }
    }
    pub fn writable(data_dir: PathBuf) -> Self {
        Self::with_service(
            data_dir.clone(),
            Arc::new(proxy_service::Service::new(data_dir)),
        )
    }
    pub fn is_writable(&self) -> bool {
        self.writer.is_some()
    }
    pub fn writer(&self) -> Result<Arc<proxy_service::Service>, String> {
        self.writer
            .clone()
            .ok_or("当前 Rust 入口只读；写入需要通过 --enable-write 显式启用".into())
    }
    pub async fn dashboard_wire(&self) -> Result<serde_json::Value, String> {
        if let Some(writer) = &self.writer {
            serde_json::to_value(writer.dashboard().await?)
        } else {
            serde_json::to_value(self.dashboard().await?)
        }
        .map_err(|_| "无法序列化代理状态".into())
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
        let (http_reachable, socks_reachable) = tokio::join!(
            proxy_network::reachable(&settings.http),
            proxy_network::reachable(&settings.socks)
        );
        Ok(Dashboard {
            scopes: vec![git, npm],
            settings,
            network_services: vec![],
            http_reachable,
            socks_reachable,
            reachability_checked: true,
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
    proxy_service::repository::Repository::new(root.into()).settings()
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

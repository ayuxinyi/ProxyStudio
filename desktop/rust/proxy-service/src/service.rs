use std::collections::{BTreeMap, BTreeSet};
use std::path::PathBuf;
use std::sync::Arc;

use proxy_tools::{ConfigValue, ConfigValues, Scope, TransactionalTools};

use crate::model::*;
use crate::{NativeSystem, SystemConfiguration, repository::Repository};

const SCOPES: [&str; 3] = ["system", "git", "npm"];
pub struct Service {
    repository: Repository,
    system: Arc<dyn SystemConfiguration>,
    tools: TransactionalTools,
    gate: tokio::sync::Mutex<()>,
}

fn tool_scope(id: &str) -> Result<Scope, String> {
    match id {
        "git" => Ok(Scope::Git),
        "npm" => Ok(Scope::Npm),
        _ => Err("不支持的配置范围".into()),
    }
}
fn fields(id: &str) -> &'static [&'static str] {
    match id {
        "system" => &["configuration"],
        "git" => &["http.proxy", "https.proxy"],
        "npm" => &["proxy", "https-proxy"],
        _ => &[],
    }
}
fn tool_values(values: &Values) -> ConfigValues {
    values
        .iter()
        .map(|(key, value)| {
            (
                key.clone(),
                ConfigValue {
                    exists: value.exists,
                    items: value.items.clone(),
                },
            )
        })
        .collect()
}
fn config(values: ConfigValues) -> Values {
    values
        .into_iter()
        .map(|(key, value)| {
            (
                key,
                Value {
                    exists: value.exists,
                    items: value.items,
                    kind: String::new(),
                },
            )
        })
        .collect()
}

impl Service {
    pub fn new(root: PathBuf) -> Self {
        Self::with_system(root, Arc::new(NativeSystem))
    }
    pub fn with_system(root: PathBuf, system: Arc<dyn SystemConfiguration>) -> Self {
        Self {
            repository: Repository::new(root),
            system,
            tools: TransactionalTools::default(),
            gate: tokio::sync::Mutex::new(()),
        }
    }
    fn network(
        &self,
        settings: &Settings,
    ) -> (Vec<NetworkService>, Option<NetworkService>, Option<String>) {
        let services = match self.system.services() {
            Ok(services) => services,
            Err(error) => return (vec![], None, Some(error)),
        };
        let selected = services
            .iter()
            .find(|service| {
                if settings.network_service.is_empty() {
                    service.enabled
                } else {
                    service.id == settings.network_service
                }
            })
            .cloned();
        let error = if selected.is_none() {
            Some("所选网络服务不存在，请重新选择网络服务".into())
        } else {
            None
        };
        (services, selected, error)
    }
    async fn capture(&self, service: &str) -> Result<Snapshot, String> {
        let mut snapshot = Snapshot {
            version: 4,
            platform: "darwin".into(),
            network_service: service.into(),
            created_at: now()?,
            ..Default::default()
        };
        for id in SCOPES {
            let mut state = ScopeState {
                id: id.into(),
                ..Default::default()
            };
            let result = if id == "system" {
                self.system.read(service).and_then(|value| {
                    let (enabled, summary) = self.system.status(&value)?;
                    state.enabled = enabled;
                    state.summary = summary;
                    Ok(Values::from([("configuration".into(), value)]))
                })
            } else {
                self.read_tool(id, &mut state).await
            };
            match result {
                Ok(values) => {
                    state.readable = true;
                    if id != "system" {
                        state.enabled = values.values().any(|value| {
                            value.exists
                                && value
                                    .items
                                    .as_ref()
                                    .is_some_and(|items| items.iter().any(|item| !item.is_empty()))
                        });
                    }
                    state.values = Some(values);
                }
                Err(error) => {
                    state.error = error;
                    state.enabled = false;
                }
            }
            snapshot.scopes.push(state);
        }
        Ok(snapshot)
    }
    async fn read_tool(&self, id: &str, state: &mut ScopeState) -> Result<Values, String> {
        let scope = tool_scope(id)?;
        let target = self.tools.target(scope).await?;
        state.target = target.to_str().ok_or("配置路径不是有效 UTF-8")?.into();
        self.tools.read(scope, Some(&target)).await.map(config)
    }
    pub async fn dashboard(&self) -> Result<Dashboard, String> {
        let _guard = self.gate.lock().await;
        let mut settings = self.repository.settings()?;
        let (services, selected, error) = self.network(&settings);
        let id = selected.as_ref().map_or("", |service| service.id.as_str());
        if settings.network_service.is_empty() {
            settings.network_service = id.into();
        }
        let mut snapshot = self.capture(id).await?;
        if let Some(error) = error
            && let Some(state) = snapshot.scopes.first_mut()
        {
            state.readable = false;
            state.enabled = false;
            state.error = error;
            state.values = None;
        }
        let (http_reachable, socks_reachable) = tokio::join!(
            proxy_network::reachable(&settings.http),
            proxy_network::reachable(&settings.socks)
        );
        Ok(Dashboard {
            scopes: snapshot.scopes,
            settings,
            network_services: services,
            http_reachable,
            socks_reachable,
            reachability_checked: true,
            updated_at: now()?,
            data_dir: self.repository.root().into(),
        })
    }
    pub async fn save_settings(&self, mut settings: Settings) -> Result<(), String> {
        let _guard = self.gate.lock().await;
        settings.validate()?;
        let (_, selected, error) = self.network(&settings);
        if let Some(error) = error {
            return Err(error);
        }
        settings.network_service = selected.ok_or("所选网络服务不存在")?.id;
        self.repository.save_settings(&settings)
    }
    pub async fn list_snapshots(&self) -> Result<Vec<SnapshotInfo>, String> {
        let _guard = self.gate.lock().await;
        self.repository.list()
    }
    pub async fn apply(
        &self,
        ids: Vec<String>,
        enabled: bool,
        settings: Settings,
    ) -> Result<Report, String> {
        let _guard = self.gate.lock().await;
        if ids.is_empty() {
            return Err("请至少选择一个配置范围".into());
        }
        if enabled {
            settings.validate()?;
        }
        let mut changes = BTreeMap::new();
        for id in ids {
            if fields(&id).is_empty() {
                return Err(format!("不支持的配置范围: {id}"));
            }
            if changes.contains_key(&id) {
                return Err("配置范围重复".into());
            }
            let values = if id == "system" {
                Values::new()
            } else {
                fields(&id)
                    .iter()
                    .map(|key| {
                        (
                            (*key).into(),
                            if enabled {
                                Value::text(format!("http://{}", settings.http))
                            } else {
                                Value::default()
                            },
                        )
                    })
                    .collect()
            };
            changes.insert(id, values);
        }
        let (_, selected, error) = self.network(&settings);
        if changes.contains_key("system")
            && let Some(error) = error
        {
            return Err(error);
        }
        let mut before = self
            .capture(selected.as_ref().map_or("", |service| service.id.as_str()))
            .await?;
        before.network_service_name = selected.map_or_else(String::new, |service| service.name);
        if changes.contains_key("system")
            && let Some(value) = before
                .scopes
                .iter()
                .find(|state| state.id == "system" && state.readable)
                .and_then(|state| state.values.as_ref())
                .and_then(|values| values.get("configuration"))
        {
            changes.insert(
                "system".into(),
                Values::from([(
                    "configuration".into(),
                    self.system.prepare(value, enabled, &settings)?,
                )]),
            );
        }
        self.change(changes, before, None).await
    }
    async fn change(
        &self,
        changes: BTreeMap<String, Values>,
        before: Snapshot,
        snapshot_directory: Option<&crate::repository::SnapshotDirectory>,
    ) -> Result<Report, String> {
        let mut backup = before.clone();
        backup
            .scopes
            .retain(|state| changes.contains_key(&state.id));
        if !changes.contains_key("system") {
            backup.network_service.clear();
            backup.network_service_name.clear();
        }
        let backup = match snapshot_directory {
            Some(directory) => self.repository.save_in(directory, &backup),
            None => self.repository.save(&backup),
        }
        .map_err(|error| format!("备份失败，未修改任何设置: {error}"))?;
        let mut report = Report {
            backup,
            results: vec![],
        };
        for state in before.scopes {
            let Some(values) = changes.get(&state.id) else {
                continue;
            };
            let mut result = ResultItem {
                scope: state.id.clone(),
                success: false,
                message: String::new(),
            };
            if !state.readable {
                result.message = format!("跳过：无法读取原配置。{}", state.error);
            } else {
                match self
                    .write_scope(&before.network_service, &state, values)
                    .await
                {
                    Ok(()) => {
                        result.success = true;
                        result.message = "已更新并通过回读验证".into();
                    }
                    Err(error) => result.message = format!("失败，可能部分生效：{error}"),
                }
            }
            report.results.push(result);
        }
        Ok(report)
    }
    async fn write_scope(
        &self,
        service: &str,
        before: &ScopeState,
        after: &Values,
    ) -> Result<(), String> {
        let previous = before.values.as_ref().ok_or("无法读取原配置")?;
        if before.id == "system" {
            let original = previous
                .get("configuration")
                .ok_or("缺少系统代理原配置")?
                .clone();
            let desired = after
                .get("configuration")
                .ok_or("缺少目标系统代理配置")?
                .clone();
            let system = self.system.clone();
            let id = service.to_owned();
            // Authorization may present an OS dialog. Never block the UI thread,
            // never collect a password. The IPC mutation task owns this operation
            // to completion even if its caller disconnects while the prompt is open.
            tokio::task::spawn_blocking(move || system.write(&id, &original, &desired))
                .await
                .map_err(|_| "系统配置任务失败，请检查备份")??;
            let actual = self.system.read(service)?;
            if !self
                .system
                .equal(after.get("configuration").ok_or("目标配置缺失")?, &actual)
            {
                return Err("回读不一致: configuration".into());
            }
        } else {
            let scope = tool_scope(&before.id)?;
            let target = self.tools.target(scope).await?;
            if target.to_str() != Some(&before.target) {
                return Err("用户配置文件位置已改变，请刷新后重试".into());
            }
            self.tools
                .compare_and_write(scope, &target, &tool_values(previous), &tool_values(after))
                .await?;
            let actual = config(self.tools.read(scope, Some(&target)).await?);
            for (key, expected) in after {
                if !same(expected, actual.get(key).unwrap_or(&Value::default())) {
                    return Err(format!("回读不一致: {key}"));
                }
            }
        }
        Ok(())
    }
    pub async fn restore(&self, id: String) -> Result<Report, String> {
        let _guard = self.gate.lock().await;
        crate::repository::validate_id(&id)?;
        let directory = self
            .repository
            .open_snapshots(false)
            .map_err(|_| "快照必须是可读普通文件")?;
        let snapshot = directory.load(&id)?;
        let (compatible, reason) = compatibility(&snapshot);
        if !compatible {
            return Err(reason);
        }
        let has_system = snapshot
            .scopes
            .iter()
            .any(|state| state.id == "system" && state.readable);
        if has_system {
            let (_, _, error) = self.network(&Settings {
                network_service: snapshot.network_service.clone(),
                ..Default::default()
            });
            if let Some(error) = error {
                return Err(format!("备份的网络服务不可用，未修改配置: {error}"));
            }
        }
        let mut changes = BTreeMap::new();
        let mut skipped = vec![];
        let mut seen = BTreeSet::new();
        for state in snapshot.scopes {
            let allowed = fields(&state.id);
            if allowed.is_empty() {
                return Err("快照包含未知范围".into());
            }
            if !seen.insert(state.id.clone()) {
                return Err("快照包含重复范围".into());
            }
            if !state.readable {
                skipped.push(ResultItem {
                    scope: state.id,
                    success: false,
                    message: "跳过：此快照中原配置读取失败".into(),
                });
                continue;
            }
            if state.id != "system"
                && self.tools.target(tool_scope(&state.id)?).await?.to_str() != Some(&state.target)
            {
                return Err("备份对应的用户配置文件位置与当前不同，未修改配置".into());
            }
            let values = state.values.unwrap_or_default();
            for (key, value) in &values {
                proxy_core::snapshot::validate_field_value(
                    &state.id,
                    allowed.contains(&key.as_str()),
                    value.exists,
                    value.items.as_ref().map_or(0, Vec::len) as i64,
                )?;
                if state.id == "system" {
                    self.system
                        .status(value)
                        .map_err(|error| format!("系统代理备份无效: {error}"))?;
                }
            }
            if !values.is_empty() {
                changes.insert(state.id, values);
            }
        }
        if changes.is_empty() {
            return Err("没有可安全恢复的配置".into());
        }
        let mut before = self.capture(&snapshot.network_service).await?;
        before.network_service_name = snapshot.network_service_name;
        let mut report = self.change(changes, before, Some(&directory)).await?;
        report.results.extend(skipped);
        Ok(report)
    }
}

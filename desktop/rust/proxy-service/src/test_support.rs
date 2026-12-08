//! Synthetic OS storage for calibration binaries and tests only. This module is
//! excluded from the production application unless test-support is requested.
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

use crate::SystemConfiguration;
use crate::model::{NetworkService, Settings, Value};

pub struct FixtureState {
    pub services: Vec<NetworkService>,
    pub values: BTreeMap<String, Value>,
    pub written: Vec<String>,
    pub error: String,
    pub conflict: bool,
    pub ignore_write: bool,
    pub attempts: usize,
    pub backup_root: Option<PathBuf>,
}
pub struct FixtureSystem {
    pub state: Mutex<FixtureState>,
    native_plist: bool,
}
impl Default for FixtureSystem {
    fn default() -> Self {
        Self::new()
    }
}
impl FixtureSystem {
    pub fn new() -> Self {
        Self {
            native_plist: false,
            state: Mutex::new(FixtureState {
                services: vec![
                    NetworkService {
                        id: "wifi-id".into(),
                        name: "Wi-Fi".into(),
                        enabled: true,
                    },
                    NetworkService {
                        id: "ethernet-id".into(),
                        name: "Ethernet".into(),
                        enabled: true,
                    },
                ],
                values: BTreeMap::from([
                    ("wifi-id".into(), Value::text("original-wifi")),
                    ("ethernet-id".into(), Value::text("original-ethernet")),
                ]),
                written: vec![],
                error: String::new(),
                conflict: false,
                ignore_write: false,
                attempts: 0,
                backup_root: None,
            }),
        }
    }
    pub fn native_plists() -> Result<Self, String> {
        let mut fixture = Self::new();
        fixture.native_plist = true;
        let value = proxy_native::prepare(&Value::default(), false, "", "")?;
        for current in fixture
            .state
            .lock()
            .map_err(|_| "fixture lock poisoned")?
            .values
            .values_mut()
        {
            *current = value.clone();
        }
        Ok(fixture)
    }
    pub fn inspect(&self) -> Result<serde_json::Value, String> {
        let state = self.state.lock().map_err(|_| "fixture lock poisoned")?;
        Ok(
            serde_json::json!({"values":state.values,"written":state.written,"attempts":state.attempts}),
        )
    }
}
impl SystemConfiguration for FixtureSystem {
    fn services(&self) -> Result<Vec<NetworkService>, String> {
        Ok(self
            .state
            .lock()
            .map_err(|_| "fixture lock poisoned")?
            .services
            .clone())
    }
    fn read(&self, id: &str) -> Result<Value, String> {
        self.state
            .lock()
            .map_err(|_| "fixture lock poisoned")?
            .values
            .get(id)
            .cloned()
            .ok_or("service missing".into())
    }
    fn prepare(
        &self,
        current: &Value,
        enabled: bool,
        settings: &Settings,
    ) -> Result<Value, String> {
        if self.native_plist {
            proxy_native::prepare(current, enabled, &settings.http, &settings.socks)
        } else {
            Ok(Value::text(if enabled {
                format!("enabled:{}", settings.http)
            } else {
                "disabled".into()
            }))
        }
    }
    fn status(&self, value: &Value) -> Result<(bool, String), String> {
        if self.native_plist {
            return proxy_native::status(value).map(|status| (status.enabled, status.summary));
        }
        if !value.exists || value.items.as_ref().is_none_or(|items| items.len() != 1) {
            return Err("bad configuration".into());
        }
        Ok((
            value
                .items
                .as_ref()
                .is_some_and(|items| items[0].starts_with("enabled:")),
            "手动代理状态".into(),
        ))
    }
    fn equal(&self, a: &Value, b: &Value) -> bool {
        if self.native_plist {
            proxy_native::equal(a, b)
        } else {
            crate::model::same(a, b)
        }
    }
    fn write(&self, id: &str, before: &Value, after: &Value) -> Result<(), String> {
        let mut state = self.state.lock().map_err(|_| "fixture lock poisoned")?;
        state.attempts += 1;
        if let Some(root) = &state.backup_root
            && std::fs::read_dir(root.join("backups"))
                .map_err(|_| "write attempted before backup")?
                .next()
                .is_none()
        {
            return Err("write attempted before backup".into());
        }
        if !state.error.is_empty() {
            return Err(state.error.clone());
        }
        if state.conflict {
            let external = if self.native_plist {
                proxy_native::prepare(&Value::default(), true, "external.invalid:80", "")?
            } else {
                Value::text("external-change")
            };
            state.values.insert(id.into(), external);
            return Err("configuration changed".into());
        }
        if !state
            .values
            .get(id)
            .is_some_and(|value| self.equal(value, before))
        {
            return Err("configuration changed".into());
        }
        state.written.push(id.into());
        if !state.ignore_write {
            state.values.insert(id.into(), after.clone());
        }
        Ok(())
    }
}

pub fn isolated_environment(data: &Path) -> Result<(), String> {
    let root = std::env::var_os("PROXYSTUDIO_TEST_ROOT")
        .map(PathBuf::from)
        .ok_or("calibration requires PROXYSTUDIO_TEST_ROOT")?;
    if !root.is_absolute() || !data.starts_with(&root) {
        return Err("calibration data must be inside the isolated test root".into());
    }
    for key in [
        "HOME",
        "GIT_CONFIG_GLOBAL",
        "NPM_CONFIG_USERCONFIG",
        "NPM_CONFIG_GLOBALCONFIG",
        "NPM_CONFIG_CACHE",
    ] {
        let value = std::env::var_os(key)
            .map(PathBuf::from)
            .ok_or(format!("missing isolated {key}"))?;
        if !value.starts_with(&root) {
            return Err(format!("{key} is not isolated"));
        }
    }
    Ok(())
}

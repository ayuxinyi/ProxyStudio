use crate::model::{NetworkService, Settings, Value};

// Inject the OS boundary for deterministic cancellation, conflict and partial
// failure tests. Production always uses the native SystemConfiguration bridge.
pub trait SystemConfiguration: Send + Sync {
    fn services(&self) -> Result<Vec<NetworkService>, String>;
    fn read(&self, id: &str) -> Result<Value, String>;
    fn prepare(&self, current: &Value, enabled: bool, settings: &Settings)
    -> Result<Value, String>;
    fn status(&self, value: &Value) -> Result<(bool, String), String>;
    fn equal(&self, a: &Value, b: &Value) -> bool;
    fn write(&self, id: &str, before: &Value, after: &Value) -> Result<(), String>;
}

pub struct NativeSystem;
impl SystemConfiguration for NativeSystem {
    fn services(&self) -> Result<Vec<NetworkService>, String> {
        proxy_native::services()
    }
    fn read(&self, id: &str) -> Result<Value, String> {
        proxy_native::read(id)
    }
    fn prepare(
        &self,
        current: &Value,
        enabled: bool,
        settings: &Settings,
    ) -> Result<Value, String> {
        proxy_native::prepare(current, enabled, &settings.http, &settings.socks)
    }
    fn status(&self, value: &Value) -> Result<(bool, String), String> {
        proxy_native::status(value).map(|status| (status.enabled, status.summary))
    }
    fn equal(&self, a: &Value, b: &Value) -> bool {
        proxy_native::equal(a, b)
    }
    fn write(&self, id: &str, before: &Value, after: &Value) -> Result<(), String> {
        proxy_native::write(id, before, after)
    }
}

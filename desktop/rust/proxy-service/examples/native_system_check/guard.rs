use std::process::Command;
use std::sync::Mutex;

use proxy_service::SystemConfiguration;
use proxy_service::model::{NetworkService, Settings, Value};

pub const SERVICE: &str = "Thunderbolt Bridge";

fn output(program: &str, args: &[&str]) -> Result<String, String> {
    let result = Command::new(program)
        .args(args)
        .output()
        .map_err(|e| e.to_string())?;
    if !result.status.success() {
        return Err(format!("{program} read-only preflight failed"));
    }
    String::from_utf8(result.stdout).map_err(|e| e.to_string())
}

pub fn inactive_bridge() -> Result<(), String> {
    let order = output("/usr/sbin/networksetup", &["-listnetworkserviceorder"])?;
    let link = output("/sbin/ifconfig", &["bridge0"])?;
    validate_inactive(&order, &link)
}

fn validate_inactive(order: &str, link: &str) -> Result<(), String> {
    let lines: Vec<_> = order.lines().map(str::trim).collect();
    if !lines.windows(2).any(|pair| {
        pair[0].ends_with(") Thunderbolt Bridge")
            && pair[1] == "(Hardware Port: Thunderbolt Bridge, Device: bridge0)"
    }) {
        return Err("Thunderbolt Bridge must map to bridge0".into());
    }
    let lines: Vec<_> = link.lines().map(str::trim).collect();
    if !lines.contains(&"status: inactive")
        || lines
            .iter()
            .any(|line| line.starts_with("inet ") || line.starts_with("inet6 "))
    {
        return Err("bridge0 must be inactive and have no IPv4/IPv6 address".into());
    }
    Ok(())
}

// A dev-only fence around the unchanged production native adapter. Only the
// reviewed service and three precomputed dictionaries can cross the write API.
pub struct GuardedSystem<S> {
    inner: S,
    target: NetworkService,
    allowed: [Value; 3],
    current: Mutex<Value>,
    enforce_link: bool,
}

impl<S: SystemConfiguration> GuardedSystem<S> {
    pub fn new(
        inner: S,
        target: NetworkService,
        original: Value,
        settings: &Settings,
    ) -> Result<Self, String> {
        let enabled = inner.prepare(&original, true, settings)?;
        let disabled = inner.prepare(&enabled, false, settings)?;
        Ok(Self {
            inner,
            target,
            current: Mutex::new(original.clone()),
            allowed: [original, enabled, disabled],
            enforce_link: true,
        })
    }
    pub fn resume_known(&self, actual: &Value) -> Result<(), String> {
        if !self.allowed.iter().any(|value| self.equal(value, actual)) {
            return Err("recovery refused: current dictionary is not a known test state".into());
        }
        *self
            .current
            .lock()
            .map_err(|_| "acceptance lock poisoned")? = actual.clone();
        Ok(())
    }
}

impl<S: SystemConfiguration> SystemConfiguration for GuardedSystem<S> {
    fn services(&self) -> Result<Vec<NetworkService>, String> {
        self.inner
            .services()?
            .into_iter()
            .find(|service| service == &self.target)
            .map(|service| vec![service])
            .ok_or("reviewed network service changed or disappeared".into())
    }
    fn read(&self, id: &str) -> Result<Value, String> {
        if id != self.target.id {
            return Err("service is outside reviewed scope".into());
        }
        self.inner.read(id)
    }
    fn prepare(
        &self,
        current: &Value,
        enabled: bool,
        settings: &Settings,
    ) -> Result<Value, String> {
        self.inner.prepare(current, enabled, settings)
    }
    fn status(&self, value: &Value) -> Result<(bool, String), String> {
        self.inner.status(value)
    }
    fn equal(&self, a: &Value, b: &Value) -> bool {
        self.inner.equal(a, b)
    }
    fn write(&self, id: &str, before: &Value, after: &Value) -> Result<(), String> {
        let mut current = self
            .current
            .lock()
            .map_err(|_| "acceptance lock poisoned")?;
        if id != self.target.id
            || !self.equal(before, &current)
            || !self.allowed.iter().any(|value| self.equal(value, after))
            || !self.equal(before, &self.read(id)?)
        {
            return Err("unreviewed service, state or external configuration change".into());
        }
        self.services()?;
        // Restoring our known original remains possible if the interface becomes
        // active. New test writes must stop in that case.
        if self.enforce_link && !self.equal(after, &self.allowed[0]) {
            inactive_bridge()?;
        }
        let result = self.inner.write(id, before, after);
        let actual = self.read(id)?;
        if !self.allowed.iter().any(|value| self.equal(value, &actual)) {
            return Err(
                "unexpected native state; automatic overwrite refused, inspect backup".into(),
            );
        }
        *current = actual;
        result
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use proxy_service::test_support::FixtureSystem;

    fn fixture() -> Result<GuardedSystem<FixtureSystem>, String> {
        let inner = FixtureSystem::native_plists()?;
        let target = inner.services()?.remove(0);
        let original = inner.read(&target.id)?;
        let mut system = GuardedSystem::new(inner, target, original, &Settings::default())?;
        system.enforce_link = false;
        Ok(system)
    }
    #[test]
    fn inactive_preflight_rejects_active_addressed_and_relocated_interfaces() {
        let order = "(2) Thunderbolt Bridge\n(Hardware Port: Thunderbolt Bridge, Device: bridge0)";
        assert!(validate_inactive(order, "bridge0:\n status: inactive").is_ok());
        for link in [
            "status: active",
            "status: inactive\n inet 192.0.2.1",
            "status: inactive\n inet6 fe80::1",
            "",
        ] {
            assert!(validate_inactive(order, link).is_err());
        }
        assert!(
            validate_inactive(&order.replace("bridge0", "bridge1"), "status: inactive").is_err()
        );
        assert!(
            validate_inactive(
                &order.replace("Thunderbolt Bridge", "Wi-Fi"),
                "status: inactive"
            )
            .is_err()
        );
    }
    #[test]
    fn renamed_service_is_rejected_before_write() -> Result<(), String> {
        let system = fixture()?;
        system.inner.state.lock().map_err(|_| "lock")?.services[0].name = "changed".into();
        assert!(
            system
                .write("wifi-id", &system.allowed[0], &system.allowed[1])
                .is_err()
        );
        assert_eq!(system.inner.state.lock().map_err(|_| "lock")?.attempts, 0);
        Ok(())
    }
    #[test]
    fn scope_and_dictionary_are_fenced_before_any_write() -> Result<(), String> {
        let system = fixture()?;
        let original = system.allowed[0].clone();
        assert_eq!(system.services()?.len(), 1);
        assert!(system.read("ethernet-id").is_err());
        assert!(
            system
                .write("ethernet-id", &original, &system.allowed[1])
                .is_err()
        );
        let unknown = system.prepare(
            &original,
            true,
            &Settings {
                http: "unexpected:80".into(),
                ..Default::default()
            },
        )?;
        assert!(system.write("wifi-id", &original, &unknown).is_err());
        assert_eq!(system.inner.state.lock().map_err(|_| "lock")?.attempts, 0);
        Ok(())
    }
    #[test]
    fn known_transitions_restore_exact_original_and_reject_stale_before() -> Result<(), String> {
        let system = fixture()?;
        let [original, enabled, disabled] = &system.allowed;
        system.write("wifi-id", original, enabled)?;
        assert!(system.write("wifi-id", original, disabled).is_err());
        system.write("wifi-id", enabled, disabled)?;
        system.write("wifi-id", disabled, original)?;
        assert!(system.equal(&system.read("wifi-id")?, original));
        assert_eq!(
            system.inner.state.lock().map_err(|_| "lock")?.written.len(),
            3
        );
        Ok(())
    }
    #[test]
    fn external_changes_are_not_overwritten() -> Result<(), String> {
        let system = fixture()?;
        system
            .inner
            .state
            .lock()
            .map_err(|_| "lock")?
            .values
            .insert("wifi-id".into(), Value::text("external"));
        assert!(
            system
                .write("wifi-id", &system.allowed[0], &system.allowed[1])
                .is_err()
        );
        assert_eq!(system.inner.state.lock().map_err(|_| "lock")?.attempts, 0);
        Ok(())
    }
    #[test]
    fn recovery_resumes_only_known_test_states() -> Result<(), String> {
        let system = fixture()?;
        assert!(system.resume_known(&Value::text("external")).is_err());
        system
            .inner
            .state
            .lock()
            .map_err(|_| "lock")?
            .values
            .insert("wifi-id".into(), system.allowed[1].clone());
        system.resume_known(&system.allowed[1])?;
        system.write("wifi-id", &system.allowed[1], &system.allowed[0])?;
        assert!(system.equal(&system.read("wifi-id")?, &system.allowed[0]));
        Ok(())
    }
    #[test]
    fn cancellation_is_returned_without_advancing_expected_state() -> Result<(), String> {
        let system = fixture()?;
        system.inner.state.lock().map_err(|_| "lock")?.error = "cancelled".into();
        assert_eq!(
            system.write("wifi-id", &system.allowed[0], &system.allowed[1]),
            Err("cancelled".into())
        );
        assert!(system.equal(
            &*system.current.lock().map_err(|_| "lock")?,
            &system.allowed[0]
        ));
        assert!(
            system
                .inner
                .state
                .lock()
                .map_err(|_| "lock")?
                .written
                .is_empty()
        );
        Ok(())
    }
}

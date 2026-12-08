//! Dev-only real SystemConfiguration acceptance. Default/check/preflight are
//! read-only with respect to OS settings. Run/restore require the reviewed ID.
#![forbid(unsafe_code)]

#[path = "native_system_check/guard.rs"]
mod guard;

use std::collections::BTreeMap;
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use guard::{GuardedSystem, SERVICE, inactive_bridge};
use proxy_service::model::{NetworkService, Report, ScopeState, Settings, Snapshot, Value};
use proxy_service::repository::Repository;
use proxy_service::test_support::isolated_environment;
use proxy_service::{NativeSystem, Service, SystemConfiguration};
use serde::{Deserialize, Serialize};
use serde_json::json;

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
struct Plan {
    version: u8,
    target: NetworkService,
    settings: Settings,
    original_snapshot: String,
    before: BTreeMap<String, Value>,
}

fn settings(id: &str) -> Settings {
    Settings {
        http: "127.0.0.1:17897".into(),
        socks: "127.0.0.1:17898".into(),
        preset: "原生系统验收".into(),
        network_service: id.into(),
    }
}
fn read_all() -> Result<BTreeMap<String, Value>, String> {
    NativeSystem
        .services()?
        .into_iter()
        .map(|s| NativeSystem.read(&s.id).map(|v| (s.id, v)))
        .collect()
}
fn same_all(a: &BTreeMap<String, Value>, b: &BTreeMap<String, Value>) -> bool {
    a.len() == b.len()
        && a.iter().all(|(id, value)| {
            b.get(id)
                .is_some_and(|other| NativeSystem.equal(value, other))
        })
}
fn private_json(path: &Path, value: &impl Serialize) -> Result<(), Box<dyn std::error::Error>> {
    let mut file = OpenOptions::new()
        .create_new(true)
        .write(true)
        .mode(0o600)
        .open(path)?;
    file.write_all(&serde_json::to_vec_pretty(value)?)?;
    file.sync_all()?;
    Ok(())
}
fn original(plan: &Plan) -> Result<&Value, String> {
    plan.before
        .get(&plan.target.id)
        .ok_or("original service missing from plan".into())
}
fn load_plan(data: &Path) -> Result<Plan, Box<dyn std::error::Error>> {
    let path = data.join("native-plan.json");
    if fs::symlink_metadata(&path)?.file_type().is_symlink() {
        return Err("plan must not be a symlink".into());
    }
    let plan: Plan = serde_json::from_slice(&fs::read(path)?)?;
    if plan.version != 1
        || plan.target.name != SERVICE
        || plan.settings != settings(&plan.target.id)
    {
        return Err("unsupported or changed acceptance plan".into());
    }
    let original = original(&plan)?;
    let snapshot = Repository::new(data.into()).load(&plan.original_snapshot)?;
    if snapshot.version != 4
        || snapshot.platform != "darwin"
        || snapshot.network_service != plan.target.id
        || snapshot.scopes.len() != 1
        || snapshot.scopes[0].id != "system"
        || !snapshot.scopes[0].readable
        || !snapshot.scopes[0]
            .values
            .as_ref()
            .and_then(|v| v.get("configuration"))
            .is_some_and(|v| NativeSystem.equal(v, original))
    {
        return Err("original recovery snapshot does not match reviewed plan".into());
    }
    Ok(plan)
}
fn check(plan: &Plan) -> Result<(), String> {
    inactive_bridge()?;
    if !NativeSystem.services()?.contains(&plan.target) || !same_all(&plan.before, &read_all()?) {
        return Err("network service or proxy baseline changed; prepare a new review".into());
    }
    Ok(())
}
fn report_ok(report: &Result<Report, String>) -> bool {
    report.as_ref().is_ok_and(|r| {
        r.results.len() == 1 && r.results[0].scope == "system" && r.results[0].success
    })
}
fn recovery_started(data: &Path, target: &NetworkService) -> Result<(), String> {
    let path = data.join("native-run-started.json");
    if fs::symlink_metadata(&path)
        .map_err(|_| "recovery requires this plan's started run")?
        .file_type()
        .is_symlink()
    {
        return Err("run marker must not be a symlink".into());
    }
    let marker: serde_json::Value =
        serde_json::from_slice(&fs::read(path).map_err(|e| e.to_string())?)
            .map_err(|e| e.to_string())?;
    if marker != json!({"service":target,"scopes":["system"]}) {
        return Err("run marker does not match reviewed target and scope".into());
    }
    Ok(())
}

async fn execute(
    data: &Path,
    plan: Plan,
    restore_only: bool,
) -> Result<(), Box<dyn std::error::Error>> {
    if restore_only {
        recovery_started(data, &plan.target)?;
    }
    let original = original(&plan)?.clone();
    let system = Arc::new(GuardedSystem::new(
        NativeSystem,
        plan.target.clone(),
        original.clone(),
        &plan.settings,
    )?);
    // A separate recovery invocation may resume only one of our known test states.
    let current = system.read(&plan.target.id)?;
    let service = Service::with_system(data.into(), system.clone());
    let mut stages = vec![];
    let mut steps_ok = true;
    if !restore_only {
        check(&plan)?;
        private_json(
            &data.join("native-run-started.json"),
            &json!({"service": plan.target, "scopes": ["system"]}),
        )?;
        for enabled in [true, false] {
            let report = service
                .apply(vec!["system".into()], enabled, plan.settings.clone())
                .await;
            let success = report_ok(&report);
            stages.push(
                json!({"operation": if enabled {"enable"} else {"disable"}, "result": report}),
            );
            if !success {
                steps_ok = false;
                break;
            }
        }
    } else {
        // Re-seed the fence from the actual value only after checking that it is
        // an original/enabled/disabled dictionary computed from this plan.
        system.resume_known(&current)?;
    }
    let restored = match system.read(&plan.target.id) {
        Err(error) => {
            stages.push(json!({"operation":"restore-original","blockedByReadError":error}));
            false
        }
        Ok(actual) if (!steps_ok || restore_only) && system.equal(&actual, &original) => {
            // A cancelled first authorization needs no second prompt or no-op write.
            stages.push(json!({"operation":"restore-original","skippedAlreadyOriginal":true}));
            true
        }
        Ok(_) => {
            let report = service.restore(plan.original_snapshot.clone()).await;
            let restored = report_ok(&report);
            stages.push(json!({"operation":"restore-original", "result":report}));
            restored
        }
    };
    let after = read_all();
    let unchanged = after
        .as_ref()
        .is_ok_and(|after| same_all(&plan.before, after));
    let result = json!({"target":plan.target,"stepsSucceeded":steps_ok,"restoreSucceeded":restored,"realSystemUnchanged":unchanged,"realServicesCompared":plan.before.len(),"readError":after.err(),"stages":stages});
    let name = if restore_only {
        format!(
            "native-recovery-{}.json",
            time::OffsetDateTime::now_utc().unix_timestamp_nanos()
        )
    } else {
        "native-live-result.json".into()
    };
    private_json(&data.join(name), &result)?;
    println!("{}", serde_json::to_string_pretty(&result)?);
    if !steps_ok || !restored || !unchanged {
        return Err("live acceptance incomplete; inspect result and original snapshot".into());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn recovery_requires_matching_started_run() -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        let target = NetworkService {
            id: "reviewed-id".into(),
            name: SERVICE.into(),
            enabled: true,
        };
        assert!(recovery_started(root.path(), &target).is_err());
        let path = root.path().join("native-run-started.json");
        private_json(&path, &json!({"service":target,"scopes":["git"]}))?;
        assert!(recovery_started(root.path(), &target).is_err());
        fs::write(
            &path,
            serde_json::to_vec(&json!({"service":target,"scopes":["system"]}))?,
        )?;
        recovery_started(root.path(), &target)?;
        let different = NetworkService {
            id: "another-id".into(),
            ..target
        };
        assert!(recovery_started(root.path(), &different).is_err());
        Ok(())
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = std::env::args().skip(1);
    let data = PathBuf::from(args.next().ok_or("missing isolated data directory")?);
    let action = args.next().unwrap_or_else(|| "check".into());
    if !["preflight", "check", "run", "restore"].contains(&action.as_str()) {
        return Err("unknown action".into());
    }
    let id = args.next();
    if args.next().is_some() || ((action == "run" || action == "restore") != id.is_some()) {
        return Err(
            "run/restore require exactly the reviewed service ID; other actions take no ID".into(),
        );
    }
    isolated_environment(&data)?;
    if action == "preflight" {
        if data.join("native-plan.json").try_exists()? {
            return Err("acceptance plan already exists; prepare a new isolated directory".into());
        }
        inactive_bridge()?;
        let targets: Vec<_> = NativeSystem
            .services()?
            .into_iter()
            .filter(|s| s.name == SERVICE && s.enabled)
            .collect();
        if targets.len() != 1 {
            return Err("require exactly one enabled Thunderbolt Bridge service".into());
        }
        let target = targets[0].clone();
        let before = read_all()?;
        let value = before
            .get(&target.id)
            .ok_or("missing target state")?
            .clone();
        let (enabled, summary) = NativeSystem.status(&value)?;
        if enabled {
            return Err("candidate already has manual proxies enabled".into());
        }
        let settings = settings(&target.id);
        NativeSystem.prepare(&value, true, &settings)?;
        let repository = Repository::new(data.clone());
        let snapshot = Snapshot {
            version: 4,
            platform: "darwin".into(),
            network_service: target.id.clone(),
            network_service_name: target.name.clone(),
            created_at: time::OffsetDateTime::now_utc()
                .format(&time::format_description::well_known::Rfc3339)?,
            scopes: vec![ScopeState {
                id: "system".into(),
                readable: true,
                summary,
                values: Some(BTreeMap::from([("configuration".into(), value)])),
                ..Default::default()
            }],
        };
        let plan = Plan {
            version: 1,
            target,
            settings,
            original_snapshot: repository.save(&snapshot)?,
            before,
        };
        repository.save_settings(&plan.settings)?;
        check(&plan)?;
        private_json(&data.join("native-plan.json"), &plan)?;
        println!(
            "{}",
            serde_json::to_string_pretty(
                &json!({"status":"prepared-only","systemWrites":0,"target":plan.target,"device":"bridge0","originalSnapshot":plan.original_snapshot,"servicesCaptured":plan.before.len(),"settings":plan.settings})
            )?
        );
    } else {
        let plan = load_plan(&data)?;
        if action == "check" {
            check(&plan)?;
            println!("reviewed baseline unchanged; systemWrites=0");
        } else {
            if id.as_deref() != Some(&plan.target.id) {
                return Err("service ID does not match reviewed plan".into());
            }
            execute(&data, plan, action == "restore").await?;
        }
    }
    Ok(())
}

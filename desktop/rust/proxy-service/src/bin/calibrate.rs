//! Test-only JSON-lines service calibration. Never uses the real system store.
use std::io::{self, BufRead};
use std::path::PathBuf;
use std::sync::Arc;

use proxy_service::{
    Service,
    model::Settings,
    repository::{Repository, validate_id},
    test_support::{FixtureSystem, isolated_environment},
};
use serde_json::{Value, json};

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let root = PathBuf::from(
        std::env::args_os()
            .nth(1)
            .ok_or("missing isolated data directory")?,
    );
    isolated_environment(&root)?;
    let system = Arc::new(FixtureSystem::new());
    system
        .state
        .lock()
        .map_err(|_| "fixture lock poisoned")?
        .backup_root = Some(root.clone());
    let service = Service::with_system(root.clone(), system.clone());
    let repository = Repository::new(root.clone());
    let mut remembered = std::collections::BTreeMap::<String, String>::new();
    for line in io::stdin().lock().lines() {
        let request: Value = serde_json::from_str(&line?)?;
        let settings = serde_json::from_value::<Settings>(
            request.get("settings").cloned().unwrap_or(json!({})),
        );
        let result: Result<Value, String> = async {
            match request["op"].as_str().ok_or("missing operation")? {
                "dashboard" => serde_json::to_value(service.dashboard().await?)
                    .map_err(|error| error.to_string()),
                "save_settings" => {
                    service
                        .save_settings(settings.map_err(|error| error.to_string())?)
                        .await?;
                    Ok(Value::Null)
                }
                "apply" => {
                    let report = service
                        .apply(
                            serde_json::from_value(request["ids"].clone())
                                .map_err(|error| error.to_string())?,
                            request["enabled"].as_bool().ok_or("missing enabled")?,
                            settings.map_err(|error| error.to_string())?,
                        )
                        .await?;
                    if let Some(name) = request["remember"].as_str() {
                        remembered.insert(name.into(), report.backup.clone());
                    }
                    serde_json::to_value(report).map_err(|error| error.to_string())
                }
                "restore" | "snapshot" => {
                    let id = request["id"].as_str().ok_or("missing snapshot id")?;
                    let id = if let Some(name) = id.strip_prefix('$') {
                        remembered
                            .get(name)
                            .ok_or("unknown snapshot reference")?
                            .clone()
                    } else {
                        id.into()
                    };
                    if request["op"] == "snapshot" {
                        serde_json::to_value(repository.load(&id)?)
                            .map_err(|error| error.to_string())
                    } else {
                        serde_json::to_value(service.restore(id).await?)
                            .map_err(|error| error.to_string())
                    }
                }
                "list_snapshots" => serde_json::to_value(service.list_snapshots().await?)
                    .map_err(|error| error.to_string()),
                "inspect" => system.inspect(),
                "fault" => {
                    let mut state = system.state.lock().map_err(|_| "fixture lock poisoned")?;
                    state.error = request["error"].as_str().unwrap_or_default().into();
                    state.conflict = request["conflict"].as_bool().unwrap_or(false);
                    state.ignore_write = request["ignoreWrite"].as_bool().unwrap_or(false);
                    if let Some(id) = request["removeService"].as_str() {
                        state.services.retain(|service| service.id != id);
                    }
                    Ok(Value::Null)
                }
                "write_snapshot" => {
                    let id = request["id"].as_str().ok_or("missing snapshot id")?;
                    validate_id(id)?;
                    std::fs::create_dir_all(root.join("backups"))
                        .map_err(|error| error.to_string())?;
                    std::fs::write(
                        root.join("backups").join(id),
                        serde_json::to_vec(&request["snapshot"])
                            .map_err(|error| error.to_string())?,
                    )
                    .map_err(|error| error.to_string())?;
                    Ok(Value::Null)
                }
                _ => Err("unknown calibration operation".into()),
            }
        }
        .await;
        println!(
            "{}",
            match result {
                Ok(value) => json!({"value":value}),
                Err(error) => json!({"error":error}),
            }
        );
    }
    Ok(())
}

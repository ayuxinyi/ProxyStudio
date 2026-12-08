//! Manual native WebKit acceptance with real isolated Git/npm and a synthetic
//! system writer. Never constructs a native Service or writes OS preferences.
#![forbid(unsafe_code)]

use std::collections::BTreeMap;
use std::fs::OpenOptions;
use std::io::Write;
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use proxy_service::test_support::{FixtureSystem, isolated_environment};
use proxy_service::{NativeSystem, Service, SystemConfiguration, model::Value};
use serde_json::json;
use tauri::Manager;

fn native_state() -> Result<BTreeMap<String, Value>, String> {
    let native = NativeSystem;
    native
        .services()?
        .into_iter()
        .map(|service| native.read(&service.id).map(|value| (service.id, value)))
        .collect()
}

fn private_json(path: &Path, value: &serde_json::Value) -> Result<(), Box<dyn std::error::Error>> {
    let mut file = OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o600)
        .open(path)?;
    file.write_all(&serde_json::to_vec_pretty(value)?)?;
    file.sync_all()?;
    Ok(())
}

// Test-only native observation: AX can report a successful minimize action
// without leaving the window minimized. Record the real window state instead
// of treating a successful API call as acceptance. No production startup uses it.
fn schedule_minimize_probe(app: tauri::AppHandle, root: PathBuf) {
    tauri::async_runtime::spawn(async move {
        let started = std::time::Instant::now();
        for step in 0..40 {
            tokio::time::sleep(std::time::Duration::from_millis(500)).await;
            let handle = app.clone();
            let root = root.clone();
            if let Err(error) = app.run_on_main_thread(move || {
                let Some(window) = handle.get_webview_window("main") else {
                    return;
                };
                let request = if step == 3 {
                    Some(window.minimize().map_err(|error| error.to_string()))
                } else {
                    None
                };
                let sample = json!({
                    "pid": std::process::id(), "step": step,
                    "elapsedMilliseconds": started.elapsed().as_millis(),
                    "minimizeRequest": request,
                    "minimized": window.is_minimized().ok(),
                    "visible": window.is_visible().ok(),
                    "focused": window.is_focused().ok(),
                });
                let write = || -> std::io::Result<()> {
                    let mut file = OpenOptions::new()
                        .append(true)
                        .create(true)
                        .mode(0o600)
                        .open(root.join("native-window-probe.jsonl"))?;
                    writeln!(file, "{sample}")
                };
                if let Err(error) = write() {
                    eprintln!("native minimize probe: {error}");
                }
            }) {
                eprintln!("native minimize probe scheduling: {error}");
            }
        }
    });
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = std::env::args_os().skip(1);
    let data = PathBuf::from(args.next().ok_or("missing isolated data directory")?);
    let (mut writable, mut tray) = (false, false);
    for arg in args {
        if arg == "--enable-write" && !writable {
            writable = true;
        } else if arg == "--enable-tray" && !tray {
            tray = true;
        } else {
            return Err("only one --enable-write and --enable-tray are supported".into());
        }
    }
    isolated_environment(&data)?;
    let root = std::env::var_os("PROXYSTUDIO_TEST_ROOT")
        .map(PathBuf::from)
        .ok_or("missing root")?;
    let minimize_probe = match std::env::var("PROXYSTUDIO_TEST_MINIMIZE") {
        Ok(value) if value == "1" && tray && !writable => true,
        Ok(_) => return Err("minimize probe requires an isolated readonly tray run".into()),
        Err(std::env::VarError::NotPresent) => false,
        Err(error) => return Err(error.into()),
    };
    let before = native_state()?;
    let fixture = Arc::new(FixtureSystem::native_plists()?);
    {
        let mut state = fixture.state.lock().map_err(|_| "fixture lock poisoned")?;
        state.backup_root = Some(data.clone());
        state.error = std::env::var("PROXYSTUDIO_TEST_SYSTEM_ERROR").unwrap_or_default();
    }
    let state = if writable {
        proxystudio_readonly::ReadState::with_service(
            data.clone(),
            Arc::new(Service::with_system(data, fixture.clone())),
        )
    } else {
        proxystudio_readonly::ReadState::new(data)
    };
    let mut context = proxystudio_readonly::context();
    // Each temporary bundle must have its own singleton socket, separate from
    // the production entry and every previous acceptance application.
    context.config_mut().identifier = std::env::var("PROXYSTUDIO_NATIVE_ID")?;
    // Do not reuse production localStorage/cookies or leave a test profile.
    for window in &mut context.config_mut().app.windows {
        window.incognito = true;
    }
    let session = Arc::new(proxystudio_readonly::lifecycle::Session::new(tray));
    let app = proxystudio_readonly::desktop_builder(tauri::Builder::default())
        .manage(session.clone())
        .manage(state)
        .build(context)?;
    app.run(move |app, event| {
        proxystudio_readonly::lifecycle::on_run_event(app, &event);
        match event {
        tauri::RunEvent::Ready => {
            if minimize_probe {
                schedule_minimize_probe(app.clone(), root.clone());
            }
            if session.tray_ready() {
                let handle = app.clone();
                tauri::async_runtime::spawn(async move {
                    tokio::time::sleep(std::time::Duration::from_secs(2)).await;
                    let caller = handle.clone();
                    let _ = caller.run_on_main_thread(move || {
                        if let Some(tray) = handle.tray_by_id("proxystudio-session") {
                            eprintln!("native delayed tray rect: {:?}", tray.rect());
                        }
                    });
                });
            }
            let tray_rect = app.tray_by_id("proxystudio-session").map(|tray| format!("{:?}", tray.rect()));
            let ready = json!({"pid":std::process::id(),"tray":session.tray_ready(),"writable":writable,"trayRect":tray_rect});
            if let Err(error) = private_json(&root.join("native-ready.json"), &ready) { eprintln!("ready result: {error}"); }
            // This is a synthetic in-flight operation, not an actual write or
            // authorization. It tests native close/quit handling with the same
            // guard that production mutations own until completion.
            if let Ok(milliseconds) = std::env::var("PROXYSTUDIO_TEST_BUSY_MS") {
                let milliseconds = milliseconds.parse::<u64>().expect("fixture duration");
                let guard = proxystudio_readonly::lifecycle::begin_mutation(app).expect("fixture guard");
                tauri::async_runtime::spawn(async move {
                    let _guard = guard;
                    tokio::time::sleep(std::time::Duration::from_millis(milliseconds)).await;
                    eprintln!("lifecycle: synthetic operation completed");
                });
            }
            if let Some(window) = app.get_webview_window("main") {
                let label = if writable {
                    "写入验收 · 系统模拟"
                } else {
                    "只读验收"
                };
                if let Err(error) = window.set_title(&format!("ProxyStudio · {label}")) {
                    eprintln!("{error}");
                }
            }
        }
        tauri::RunEvent::Exit => {
            let actual = native_state();
            let unchanged = actual.as_ref().is_ok_and(|after| {
                before.len() == after.len()
                    && before.iter().all(|(id, value)| {
                        after
                            .get(id)
                            .is_some_and(|current| NativeSystem.equal(value, current))
                    })
            });
            let report = json!({
                "mode": if writable { "synthetic-write" } else { "readonly" },
                "realSystemUnchanged": unchanged,
                "realServicesCompared": before.len(),
                "realSystemReadError": actual.err(),
                "tray": session.tray_ready(),
                "sessionPrefs": session.preferences().ok(),
                "syntheticSystem": fixture.inspect().ok(),
            });
            if let Err(error) = private_json(&root.join("native-result.json"), &report) {
                eprintln!("save acceptance result: {error}");
            }
        }
        _ => {}
        }
    });
    Ok(())
}

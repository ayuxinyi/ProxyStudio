//! IPC contract calibration only. Runs the real handlers/ACL on MockRuntime;
//! tests supply isolated HOME, config files and a backend-selected data directory.
use std::io::{self, BufRead};
use std::{path::PathBuf, sync::Arc};

use serde_json::{Value, json};
use tauri::{
    Manager,
    ipc::{CallbackFn, InvokeBody},
    test::{INVOKE_KEY, get_ipc_response, mock_builder},
    webview::InvokeRequest,
};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = std::env::args_os().skip(1);
    let root = PathBuf::from(args.next().ok_or("missing isolated data directory")?);
    let write_pilot = args.next().is_some_and(|arg| arg == "--synthetic-write");
    let mut fixture = None;
    let state = if write_pilot {
        proxy_service::test_support::isolated_environment(&root)?;
        let system = Arc::new(proxy_service::test_support::FixtureSystem::native_plists()?);
        {
            let mut state = system.state.lock().map_err(|_| "fixture lock poisoned")?;
            state.backup_root = Some(root.clone());
            state.error = std::env::var("PROXYSTUDIO_TEST_SYSTEM_ERROR").unwrap_or_default();
            state.conflict = std::env::var("PROXYSTUDIO_TEST_SYSTEM_CONFLICT").is_ok();
            state.ignore_write = std::env::var("PROXYSTUDIO_TEST_SYSTEM_IGNORE").is_ok();
        }
        fixture = Some(system.clone());
        proxystudio_readonly::ReadState::with_service(
            root.clone(),
            Arc::new(proxy_service::Service::with_system(root, system)),
        )
    } else {
        proxystudio_readonly::ReadState::new(root)
    };
    let mut app = proxystudio_readonly::builder(mock_builder())
        .manage(state)
        .build(proxystudio_readonly::context())?;
    // Execute the real startup hook, including the conditional write ACL.
    #[allow(deprecated)]
    app.run_iteration(|_, _| {});
    let main = match app.get_webview_window("main") {
        Some(window) => window,
        None => tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?,
    };
    let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
    let mut remembered = std::collections::BTreeMap::<String, String>::new();
    for line in io::stdin().lock().lines() {
        let mut request: Value = serde_json::from_str(&line?)?;
        if request["inspectFixture"] == true {
            println!(
                "{}",
                json!({"value":fixture.as_ref().ok_or("not a synthetic write fixture")?.inspect()?})
            );
            continue;
        }
        if let Some(name) = request["args"]["id"]
            .as_str()
            .and_then(|id| id.strip_prefix('$'))
        {
            let id = remembered
                .get(name)
                .ok_or("unknown snapshot reference")?
                .clone();
            request["args"]["id"] = id.into();
        }
        let view = if request["window"] == "other" {
            &other
        } else {
            &main
        };
        let response = get_ipc_response(
            view,
            InvokeRequest {
                cmd: request["command"]
                    .as_str()
                    .ok_or("missing command")?
                    .to_owned(),
                callback: CallbackFn(0),
                error: CallbackFn(1),
                url: request["origin"]
                    .as_str()
                    .unwrap_or("tauri://localhost")
                    .parse()?,
                body: InvokeBody::Json(request.get("args").cloned().unwrap_or(json!({}))),
                headers: Default::default(),
                invoke_key: INVOKE_KEY.to_owned(),
            },
        );
        let output = match response {
            Ok(body) => json!({"value":body.deserialize::<Value>()?}),
            Err(error) => json!({"error":error}),
        };
        if let (Some(name), Some(backup)) = (
            request["remember"].as_str(),
            output["value"]["backup"].as_str(),
        ) {
            remembered.insert(name.into(), backup.into());
        }
        println!("{output}");
    }
    Ok(())
}

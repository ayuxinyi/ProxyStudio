//! IPC contract calibration only. Runs the real handlers/ACL on MockRuntime;
//! tests supply isolated HOME, config files and a backend-selected data directory.
use std::io::{self, BufRead};

use serde_json::{Value, json};
use tauri::{
    Manager,
    ipc::{CallbackFn, InvokeBody},
    test::{INVOKE_KEY, get_ipc_response, mock_builder},
    webview::InvokeRequest,
};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let root = std::env::args_os()
        .nth(1)
        .ok_or("missing isolated data directory")?;
    let app = proxystudio_readonly::builder(mock_builder())
        .manage(proxystudio_readonly::ReadState::new(root.into()))
        .build(tauri::generate_context!())?;
    let main = match app.get_webview_window("main") {
        Some(window) => window,
        None => tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?,
    };
    let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
    for line in io::stdin().lock().lines() {
        let request: Value = serde_json::from_str(&line?)?;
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
        println!("{output}");
    }
    Ok(())
}

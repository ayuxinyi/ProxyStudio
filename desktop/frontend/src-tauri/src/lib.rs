//! An opt-in macOS read-only desktop entry. Existing Go/Wails writes stay in the
//! original application; no write or arbitrary-path command is registered here.

#![forbid(unsafe_code)]

mod model;

pub use model::ReadState;
use model::{Capabilities, Dashboard, Settings};

#[tauri::command]
fn capabilities() -> Capabilities {
    model::readonly_capabilities()
}

#[tauri::command]
async fn dashboard(state: tauri::State<'_, ReadState>) -> Result<Dashboard, String> {
    state.dashboard().await
}

#[tauri::command]
fn terminal_command(settings: Settings) -> Result<String, String> {
    proxy_core::terminal::terminal_command("posix", &settings.http, &settings.socks)
}

#[tauri::command]
fn app_version() -> String {
    format!("{}-rust-readonly", env!("CARGO_PKG_VERSION"))
}

pub fn builder<R: tauri::Runtime>(builder: tauri::Builder<R>) -> tauri::Builder<R> {
    builder.invoke_handler(tauri::generate_handler![
        capabilities,
        dashboard,
        terminal_command,
        app_version
    ])
}

fn data_dir() -> Result<std::path::PathBuf, String> {
    let mut args = std::env::args_os().skip(1);
    while let Some(arg) = args.next() {
        if arg == "--data-dir" {
            return args
                .next()
                .map(std::path::PathBuf::from)
                .ok_or("--data-dir 缺少路径".into());
        }
        return Err("只支持 --data-dir 参数".into());
    }
    let home = std::env::var_os("HOME")
        .filter(|home| !home.is_empty())
        .ok_or("$HOME is not defined")?;
    Ok(std::path::PathBuf::from(home).join("Library/Application Support/ProxyStudio"))
}

pub fn run() {
    let root = data_dir().expect("resolve the read-only data directory");
    builder(tauri::Builder::default())
        .manage(ReadState::new(root))
        .run(tauri::generate_context!())
        .expect("run the read-only Tauri application");
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::{Value, json};
    use tauri::{
        ipc::{CallbackFn, InvokeBody},
        test::{INVOKE_KEY, get_ipc_response, mock_builder},
        webview::InvokeRequest,
    };

    fn request(command: &str, args: Value, origin: &str) -> InvokeRequest {
        InvokeRequest {
            cmd: command.into(),
            callback: CallbackFn(0),
            error: CallbackFn(1),
            url: origin.parse().expect("test URL"),
            body: InvokeBody::Json(args),
            headers: Default::default(),
            invoke_key: INVOKE_KEY.into(),
        }
    }

    #[test]
    fn ipc_enforces_the_read_only_command_window_and_origin_contract()
    -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        let app = builder(mock_builder())
            .manage(ReadState::new(root.path().into()))
            .build(tauri::generate_context!())?;
        let main = tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?;
        let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
        let local = "tauri://localhost";
        let actual = get_ipc_response(&main, request("capabilities", json!({}), local))?
            .deserialize::<Value>()?;
        let expected: Value =
            serde_json::from_str(include_str!("../../tests/fixtures/tauri-capabilities.json"))?;
        assert_eq!(actual, expected);
        assert!(get_ipc_response(&main, request("app_version", json!({}), local)).is_ok());
        let settings = json!({"http":"localhost:7897","socks":"","preset":"test"});
        let actual = get_ipc_response(
            &main,
            request("terminal_command", json!({"settings":settings}), local),
        )?
        .deserialize::<String>()?;
        assert_eq!(
            actual,
            proxy_core::terminal::terminal_command("posix", "localhost:7897", "")?
        );
        assert!(
            get_ipc_response(
                &main,
                request(
                    "terminal_command",
                    json!({"settings":{"http":"bad"}}),
                    local
                )
            )
            .is_err()
        );
        for command in [
            "apply",
            "save_settings",
            "restore",
            "plugin:fs|read_file",
            "plugin:shell|execute",
        ] {
            assert!(
                get_ipc_response(&main, request(command, json!({}), local)).is_err(),
                "unexpectedly allowed {command}"
            );
        }
        assert!(get_ipc_response(&other, request("capabilities", json!({}), local)).is_err());
        assert!(
            get_ipc_response(
                &main,
                request("capabilities", json!({}), "https://example.invalid")
            )
            .is_err()
        );
        assert_eq!(std::fs::read_dir(root.path())?.count(), 0);
        Ok(())
    }
}

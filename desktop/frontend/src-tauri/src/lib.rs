//! Defaults to read-only. Local --enable-write adds the pilot capability and
//! mutation service; IPC callers cannot select a mode or arbitrary file path.

#![forbid(unsafe_code)]

mod diagnostics;
pub mod lifecycle;
mod model;

pub use model::ReadState;
use model::{Capabilities, Settings};
use proxy_service::model::{Report, SnapshotInfo};
use std::sync::Arc;
use tauri::Manager;

#[tauri::command]
fn capabilities(
    state: tauri::State<'_, ReadState>,
    session: tauri::State<'_, Arc<lifecycle::Session>>,
) -> Capabilities {
    let mut caps = if state.is_writable() {
        model::writable_capabilities()
    } else {
        model::readonly_capabilities()
    };
    caps.tray = session.tray_ready();
    caps
}

#[tauri::command]
fn get_prefs(
    session: tauri::State<'_, Arc<lifecycle::Session>>,
) -> Result<lifecycle::Preferences, String> {
    session.preferences()
}
#[tauri::command]
fn set_prefs(
    session: tauri::State<'_, Arc<lifecycle::Session>>,
    p: lifecycle::Preferences,
) -> Result<(), String> {
    session.set_preferences(p)
}
#[tauri::command]
fn set_tray_state<R: tauri::Runtime>(app: tauri::AppHandle<R>, on: bool) -> Result<(), String> {
    lifecycle::set_tray_state(&app, on)
}

#[tauri::command]
async fn dashboard(state: tauri::State<'_, ReadState>) -> Result<serde_json::Value, String> {
    state.dashboard_wire().await
}

#[tauri::command]
fn terminal_command(settings: Settings) -> Result<String, String> {
    proxy_core::terminal::terminal_command("posix", &settings.http, &settings.socks)
}

#[tauri::command]
async fn test_http_proxy(
    settings: Settings,
) -> Result<proxy_network::http_proxy::ProbeResult, String> {
    proxy_network::http_proxy::test_http_proxy(&settings.http, &settings.socks).await
}

#[tauri::command]
fn app_version(state: tauri::State<'_, ReadState>) -> String {
    format!(
        "{}-rust-{}",
        env!("CARGO_PKG_VERSION"),
        if state.is_writable() {
            "write-pilot"
        } else {
            "readonly"
        }
    )
}

#[tauri::command]
async fn save_settings<R: tauri::Runtime>(
    app: tauri::AppHandle<R>,
    state: tauri::State<'_, ReadState>,
    settings: Settings,
) -> Result<(), String> {
    let service = state.writer()?;
    let guard = lifecycle::begin_mutation(&app)?;
    // Dropping an IPC request must not release the transaction gate while native
    // authorization is still in flight. Detached mutation tasks finish safely.
    tauri::async_runtime::spawn(async move {
        let _guard = guard;
        service.save_settings(settings).await
    })
    .await
    .map_err(|_| "设置任务失败，请刷新后检查")?
}
#[tauri::command]
async fn apply<R: tauri::Runtime>(
    app: tauri::AppHandle<R>,
    state: tauri::State<'_, ReadState>,
    ids: Vec<String>,
    enabled: bool,
    settings: Settings,
) -> Result<Report, String> {
    let service = state.writer()?;
    let guard = lifecycle::begin_mutation(&app)?;
    tauri::async_runtime::spawn(async move {
        let _guard = guard;
        service.apply(ids, enabled, settings).await
    })
    .await
    .map_err(|_| "写入任务失败，请刷新状态并检查备份")?
}
#[tauri::command]
async fn list_snapshots(state: tauri::State<'_, ReadState>) -> Result<Vec<SnapshotInfo>, String> {
    state.writer()?.list_snapshots().await
}
#[tauri::command]
async fn restore<R: tauri::Runtime>(
    app: tauri::AppHandle<R>,
    state: tauri::State<'_, ReadState>,
    id: String,
) -> Result<Report, String> {
    let service = state.writer()?;
    let guard = lifecycle::begin_mutation(&app)?;
    tauri::async_runtime::spawn(async move {
        let _guard = guard;
        service.restore(id).await
    })
    .await
    .map_err(|_| "恢复任务失败，请刷新状态并检查备份")?
}

pub fn builder<R: tauri::Runtime>(builder: tauri::Builder<R>) -> tauri::Builder<R> {
    builder
        .invoke_handler(tauri::generate_handler![
            capabilities,
            dashboard,
            terminal_command,
            test_http_proxy,
            get_prefs,
            set_prefs,
            set_tray_state,
            app_version,
            save_settings,
            apply,
            list_snapshots,
            restore
        ])
        .on_window_event(lifecycle::on_window_event)
        .setup(|app| {
            lifecycle::setup(app)?;
            if app.state::<ReadState>().is_writable() {
                app.add_capability(include_str!("../runtime-capabilities/write-pilot.json"))?;
                if let Some(main) = app.get_webview_window("main") {
                    main.set_title("ProxyStudio · Rust 写入试用")?;
                }
            }
            Ok(())
        })
}

// Single-instance effects belong to real desktop startup, not MockRuntime IPC
// calibration. Secondary argv are ignored: they never change the first mode.
pub fn desktop_builder<R: tauri::Runtime>(builder: tauri::Builder<R>) -> tauri::Builder<R> {
    let builder = builder.plugin(tauri_plugin_single_instance::init(|app, _, _| {
        lifecycle::show_main(app)
    }));
    #[cfg(target_os = "macos")]
    let builder = builder.plugin(
        tauri::plugin::Builder::<R, ()>::new("native-exit")
            .setup(|app, _| {
                let handle = app.clone();
                proxy_lifecycle::install(move || handle.exit(0)).map_err(std::io::Error::other)?;
                Ok(())
            })
            .build(),
    );
    self::builder(
        builder
            .menu(lifecycle::desktop_menu)
            .on_menu_event(lifecycle::on_menu_event),
    )
}

// Generate assets, ACL and the macOS embedded plist exactly once per binary.
pub fn context<R: tauri::Runtime>() -> tauri::Context<R> {
    tauri::generate_context!()
}

fn launch_options(
    args: impl IntoIterator<Item = std::ffi::OsString>,
    default: std::path::PathBuf,
) -> Result<(std::path::PathBuf, bool, bool), String> {
    let mut args = args.into_iter();
    let mut root = None;
    let mut writable = false;
    let mut tray = false;
    while let Some(arg) = args.next() {
        if arg == "--enable-write" && !writable {
            writable = true;
        } else if arg == "--enable-tray" && !tray {
            tray = true;
        } else if arg == "--data-dir" && root.is_none() {
            root = Some(
                args.next()
                    .filter(|path| !path.is_empty() && !path.to_string_lossy().starts_with("--"))
                    .ok_or("--data-dir 缺少路径")?
                    .into(),
            );
        } else {
            return Err(
                "只支持各一个 --data-dir 路径、--enable-write 和 --enable-tray 参数".into(),
            );
        }
    }
    Ok((root.unwrap_or(default), writable, tray))
}

pub fn run() {
    let args: Vec<_> = std::env::args_os().skip(1).collect();
    // Diagnose before HOME/data setup, Tauri, or the single-instance plugin.
    // This path must neither launch a window nor wake an existing application.
    match diagnostics::requested(&args) {
        Ok(true) => std::process::exit(diagnostics::print()),
        Err(message) => {
            eprintln!("{message}");
            std::process::exit(2);
        }
        Ok(false) => {}
    }
    let home = std::env::var_os("HOME")
        .filter(|home| !home.is_empty())
        .expect("$HOME is not defined");
    let default = std::path::PathBuf::from(home).join("Library/Application Support/ProxyStudio");
    let (root, writable, tray) = launch_options(args, default).expect("resolve startup options");
    let state = if writable {
        ReadState::writable(root)
    } else {
        ReadState::new(root)
    };
    desktop_builder(tauri::Builder::default())
        .manage(Arc::new(lifecycle::Session::new(tray)))
        .manage(state)
        .build(context())
        .expect("build the Tauri application")
        .run(|app, event| lifecycle::on_run_event(app, &event));
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::{Value, json};
    use tauri::{
        Manager,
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
    #[cfg(feature = "custom-protocol")]
    fn packaged_context_contains_the_current_frontend_assets() {
        let context = context::<tauri::test::MockRuntime>();
        assert!(!tauri::is_dev());
        let index = context
            .assets()
            .get(&"/index.html".into())
            .expect("embedded index");
        let index = std::str::from_utf8(&index).expect("UTF-8 index");
        let source = include_str!("../../dist/index.html");
        let assets: Vec<_> = source
            .split('"')
            .filter(|value| value.starts_with("/assets/"))
            .collect();
        assert!(!assets.is_empty());
        for asset in assets {
            assert!(index.contains(asset), "stale embedded index: {asset}");
            assert!(
                !context
                    .assets()
                    .get(&asset.into())
                    .expect("embedded asset")
                    .is_empty()
            );
        }
    }

    #[test]
    fn ipc_enforces_the_read_only_command_window_and_origin_contract()
    -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        let mut app = builder(mock_builder())
            .manage(ReadState::new(root.path().into()))
            .build(context())?;
        // build() does not run Tauri's setup hook. Drive exactly one mock
        // iteration so this test exercises the production capability setup.
        #[allow(deprecated)]
        app.run_iteration(|_, _| {});
        let main = match app.get_webview_window("main") {
            Some(window) => window,
            None => tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?,
        };
        let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
        let local = "tauri://localhost";
        let actual = get_ipc_response(&main, request("capabilities", json!({}), local))
            .map_err(|error| error.to_string())?
            .deserialize::<Value>()?;
        let expected: Value =
            serde_json::from_str(include_str!("../../tests/fixtures/tauri-capabilities.json"))?;
        assert_eq!(actual, expected);
        assert!(get_ipc_response(&main, request("app_version", json!({}), local)).is_ok());
        let settings = json!({"http":"localhost:7897","socks":"","preset":"test"});
        let actual = get_ipc_response(
            &main,
            request("terminal_command", json!({"settings":settings}), local),
        )
        .map_err(|error| error.to_string())?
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
        for (window, origin) in [(&other, local), (&main, "https://example.invalid")] {
            assert!(
                get_ipc_response(
                    window,
                    request(
                        "test_http_proxy",
                        json!({"settings":{"http":"127.0.0.1:1","socks":""}}),
                        origin
                    )
                )
                .is_err()
            );
        }
        assert!(
            get_ipc_response(
                &main,
                request("capabilities", json!({}), "https://example.invalid")
            )
            .is_err()
        );
        // Even an accidentally granted ACL cannot turn a read-only state into
        // a writer; enabling writes is a process startup decision.
        app.add_capability(include_str!("../runtime-capabilities/write-pilot.json"))?;
        let error = get_ipc_response(
            &main,
            request(
                "save_settings",
                json!({"settings":{"http":"localhost:80","enableWrite":true}}),
                local,
            ),
        )
        .expect_err("read-only state must deny writes");
        assert!(error.to_string().contains("只读"));
        assert_eq!(std::fs::read_dir(root.path())?.count(), 0);
        Ok(())
    }

    #[test]
    fn write_pilot_requires_explicit_startup_and_keeps_local_window_acl()
    -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        let system = std::sync::Arc::new(proxy_service::test_support::FixtureSystem::new());
        let service = std::sync::Arc::new(proxy_service::Service::with_system(
            root.path().into(),
            system,
        ));
        let mut app = builder(mock_builder())
            .manage(ReadState::with_service(root.path().into(), service))
            .build(context())?;
        #[allow(deprecated)]
        app.run_iteration(|_, _| {});
        let main = match app.get_webview_window("main") {
            Some(window) => window,
            None => tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?,
        };
        let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
        let local = "tauri://localhost";
        let caps = get_ipc_response(&main, request("capabilities", json!({}), local))
            .map_err(|error| error.to_string())?
            .deserialize::<Value>()?;
        let expected: Value = serde_json::from_str(include_str!(
            "../../tests/fixtures/tauri-write-capabilities.json"
        ))?;
        assert_eq!(caps, expected);
        let settings =
            json!({"settings":{"http":"localhost:7897","socks":"","networkService":"wifi-id"}});
        get_ipc_response(&main, request("save_settings", settings.clone(), local))
            .map_err(|error| error.to_string())?;
        assert!(root.path().join("studio_settings.json").is_file());
        assert!(
            get_ipc_response(&other, request("save_settings", settings.clone(), local)).is_err()
        );
        assert!(
            get_ipc_response(
                &main,
                request("save_settings", settings, "https://example.invalid")
            )
            .is_err()
        );
        assert!(
            get_ipc_response(
                &main,
                request(
                    "apply",
                    json!({"ids":["unknown"],"enabled":false,"settings":{}}),
                    local
                )
            )
            .is_err()
        );
        assert!(
            get_ipc_response(
                &main,
                request("restore", json!({"id":"../outside.json"}), local)
            )
            .is_err()
        );
        assert!(!root.path().join("backups").exists());
        Ok(())
    }

    #[test]
    fn launch_options_default_to_readonly_and_reject_ambiguous_switches() {
        let parse = |args: &[&str]| {
            launch_options(args.iter().map(std::ffi::OsString::from), "/default".into())
        };
        assert_eq!(
            parse(&[]).expect("default options"),
            ("/default".into(), false, false)
        );
        assert_eq!(
            parse(&["--enable-write", "--data-dir", "/isolated"]).expect("pilot options"),
            ("/isolated".into(), true, false)
        );
        assert_eq!(
            parse(&["--enable-tray"]).expect("tray-only options"),
            ("/default".into(), false, true)
        );
        assert_eq!(
            parse(&["--enable-tray", "--enable-write"]).expect("combined pilots"),
            ("/default".into(), true, true)
        );
        for args in [
            vec!["--data-dir"],
            vec!["--data-dir", "--enable-write"],
            vec!["--enable-write", "--enable-write"],
            vec!["--enable-tray", "--enable-tray"],
            vec!["--data-dir", "/one", "--data-dir", "/two"],
            vec!["--unknown"],
        ] {
            assert!(parse(&args).is_err());
        }
    }
}

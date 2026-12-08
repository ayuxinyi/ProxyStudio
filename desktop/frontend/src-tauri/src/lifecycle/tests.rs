use super::*;

#[test]
fn default_close_exits_and_disallows_late_mutations() {
    let session = Arc::new(Session::new(false));
    assert!(!session.tray_ready());
    assert!(session.preferences().is_err());
    assert_eq!(session.close_action(), CloseAction::Exit);
    assert!(session.begin().is_err());
}

#[test]
fn requested_tray_cannot_hide_until_native_creation_succeeds() {
    let session = Session::new(true);
    assert!(!session.tray_ready());
    assert!(session.preferences().is_err());
    assert_eq!(session.close_action(), CloseAction::Exit);
}

#[test]
fn ready_tray_hides_but_explicit_exit_always_exits() {
    let session = Session::new(true);
    session.policy().tray_ready = true;
    assert_eq!(session.close_action(), CloseAction::Hide);
    assert!(session.allow_exit());
    assert_eq!(session.close_action(), CloseAction::Exit);
}

#[test]
fn session_preferences_are_validated_and_never_enable_updates() {
    let session = Session::new(true);
    session.policy().tray_ready = true;
    assert!(
        session
            .set_preferences(Preferences {
                close_to_tray: false,
                auto_update: true
            })
            .is_err()
    );
    assert!(session.preferences().unwrap().close_to_tray);
    session
        .set_preferences(Preferences {
            close_to_tray: false,
            auto_update: false,
        })
        .unwrap();
    assert!(!session.preferences().unwrap().close_to_tray);
    assert_eq!(session.close_action(), CloseAction::Exit);
    assert!(Session::new(true).policy().close_to_tray);
}

#[test]
fn all_pending_operations_block_close_and_quit_until_the_last_guard_drops() {
    for tray in [false, true] {
        let session = Arc::new(Session::new(tray));
        session.policy().tray_ready = tray;
        let first = session.begin().unwrap();
        let second = session.begin().unwrap();
        assert_eq!(session.close_action(), CloseAction::Block);
        assert!(!session.allow_exit());
        drop(first);
        assert!(!session.allow_exit());
        drop(second);
        assert_eq!(
            session.close_action(),
            if tray {
                CloseAction::Hide
            } else {
                CloseAction::Exit
            }
        );
        assert!(session.allow_exit());
        assert!(session.begin().is_err());
    }
}

#[tokio::test]
async fn dropping_the_waiter_keeps_a_detached_operation_guard_alive() {
    let session = Arc::new(Session::new(false));
    let operation = session.begin().unwrap();
    let (release, wait) = tokio::sync::oneshot::channel();
    let (done, finished) = tokio::sync::oneshot::channel();
    let task = tokio::spawn(async move {
        let _operation = operation;
        let _ = wait.await;
        drop(_operation);
        let _ = done.send(());
    });
    drop(task);
    assert!(!session.allow_exit());
    release.send(()).unwrap();
    finished.await.unwrap();
    assert!(session.allow_exit());
}

#[test]
fn tray_ipc_has_local_window_acl_session_gate_and_strict_arguments()
-> Result<(), Box<dyn std::error::Error>> {
    use serde_json::{Value, json};
    use tauri::{
        ipc::{CallbackFn, InvokeBody},
        test::{INVOKE_KEY, get_ipc_response, mock_builder},
        webview::InvokeRequest,
    };
    let root = tempfile::tempdir()?;
    let session = Arc::new(Session::new(false));
    let mut app = crate::builder(mock_builder())
        .manage(crate::ReadState::new(root.path().into()))
        .manage(session.clone())
        .build(crate::context())?;
    #[allow(deprecated)]
    app.run_iteration(|_, _| {});
    let main = match app.get_webview_window("main") {
        Some(window) => window,
        None => tauri::WebviewWindowBuilder::new(&app, "main", Default::default()).build()?,
    };
    let other = tauri::WebviewWindowBuilder::new(&app, "other", Default::default()).build()?;
    let request = |command: &str, args: Value, origin: &str| InvokeRequest {
        cmd: command.into(),
        callback: CallbackFn(0),
        error: CallbackFn(1),
        url: origin.parse().unwrap(),
        body: InvokeBody::Json(args),
        headers: Default::default(),
        invoke_key: INVOKE_KEY.into(),
    };
    let local = "tauri://localhost";
    for command in ["get_prefs", "set_prefs", "set_tray_state"] {
        assert!(get_ipc_response(&main, request(command, json!({}), local)).is_err());
    }
    // Granting ACL alone cannot activate a tray; no native UI is created here.
    app.add_capability(include_str!("../../runtime-capabilities/tray-pilot.json"))?;
    assert!(get_ipc_response(&main, request("get_prefs", json!({}), local)).is_err());
    session.policy().tray_ready = true;
    session.policy().close_to_tray = true;
    let caps = get_ipc_response(&main, request("capabilities", json!({}), local))
        .map_err(|error| error.to_string())?
        .deserialize::<Value>()?;
    assert_eq!(
        caps,
        serde_json::from_str::<Value>(include_str!(
            "../../../tests/fixtures/tauri-tray-capabilities.json"
        ))?
    );
    let actual = get_ipc_response(&main, request("get_prefs", json!({}), local))
        .map_err(|error| error.to_string())?
        .deserialize::<Value>()?;
    assert_eq!(actual, json!({"closeToTray":true,"autoUpdate":false}));
    let args = json!({"p":{"closeToTray":false,"autoUpdate":false,"dataDir":"/ignored","enableWrite":true}});
    get_ipc_response(&main, request("set_prefs", args.clone(), local))
        .map_err(|error| error.to_string())?;
    assert!(!session.preferences()?.close_to_tray);
    for command in ["get_prefs", "set_prefs", "set_tray_state"] {
        let args = if command == "set_tray_state" {
            json!({"on":true})
        } else {
            args.clone()
        };
        assert!(get_ipc_response(&other, request(command, args.clone(), local)).is_err());
        assert!(
            get_ipc_response(&main, request(command, args, "https://example.invalid")).is_err()
        );
    }
    for p in [
        json!({"closeToTray":"false","autoUpdate":false}),
        json!({"closeToTray":true,"autoUpdate":true}),
        json!({"closeToTray":true}),
    ] {
        assert!(get_ipc_response(&main, request("set_prefs", json!({"p":p}), local)).is_err());
    }
    assert!(
        get_ipc_response(
            &main,
            request("set_tray_state", json!({"on":"true"}), local)
        )
        .is_err()
    );
    assert!(get_ipc_response(&main, request("set_tray_state", json!({"on":true}), local)).is_err());
    assert_eq!(std::fs::read_dir(root.path())?.count(), 0);
    Ok(())
}

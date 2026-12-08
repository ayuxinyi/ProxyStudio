fn main() {
    // Register an application ACL manifest: otherwise custom commands are
    // allowed to local webviews by default, independently of plugin permissions.
    let manifest = tauri_build::AppManifest::new().commands(&[
        "capabilities",
        "dashboard",
        "terminal_command",
        "test_http_proxy",
        "get_prefs",
        "set_prefs",
        "set_tray_state",
        "app_version",
        "save_settings",
        "apply",
        "list_snapshots",
        "restore",
    ]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest))
        .expect("build the read-only Tauri manifest");
}

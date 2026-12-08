fn main() {
    assert_eq!(std::env::var("CARGO_CFG_TARGET_OS").as_deref(), Ok("macos"));
    let source = "../../../internal/proxy/system_darwin.m";
    for path in [
        source,
        "../../../internal/proxy/system_darwin.h",
        "hooks.m",
        "../src/ffi.rs",
    ] {
        println!("cargo:rerun-if-changed={path}");
    }
    // Only this standalone development package remaps the shared source. The
    // production proxy-native build and Go linkage are untouched.
    let mut bridge = cc::Build::new();
    bridge.file(source).flag("-fblocks").flag("-fno-objc-arc");
    for (original, hook) in [
        ("AuthorizationCreate", "ps_check_create"),
        ("AuthorizationCopyRights", "ps_check_rights"),
        ("AuthorizationFree", "ps_check_free"),
        ("SCPreferencesCreate", "ps_check_preferences"),
        (
            "SCPreferencesCreateWithAuthorization",
            "ps_check_authorized_preferences",
        ),
        ("SCPreferencesLock", "ps_check_lock"),
        ("SCPreferencesUnlock", "ps_check_unlock"),
        ("SCNetworkProtocolSetConfiguration", "ps_check_set"),
        ("SCPreferencesCommitChanges", "ps_check_commit"),
        ("SCPreferencesApplyChanges", "ps_check_apply"),
    ] {
        bridge.define(original, Some(hook));
    }
    bridge.warnings_into_errors(true).compile("ps_check_bridge");
    let mut hooks = cc::Build::new();
    hooks
        .file("hooks.m")
        .flag("-fno-objc-arc")
        .warnings_into_errors(true);
    if std::env::var_os("CARGO_FEATURE_INTERACTIVE_CHECK").is_some() {
        hooks.define("PS_CHECK_INTERACTIVE", None);
    }
    hooks.compile("ps_check_hooks");
    for framework in ["Foundation", "SystemConfiguration", "Security"] {
        println!("cargo:rustc-link-lib=framework={framework}");
    }
}

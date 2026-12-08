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
    // Compile the actual bridge; only this standalone checker redirects OS calls.
    let mut bridge = cc::Build::new();
    bridge.file(source).flag("-fblocks").flag("-fno-objc-arc");
    for (original, hook) in [
        ("AuthorizationCreate", "ps_tx_create"),
        ("AuthorizationCopyRights", "ps_tx_rights"),
        ("AuthorizationFree", "ps_tx_free"),
        ("SCError", "ps_tx_error"),
        ("SCErrorString", "ps_tx_error_string"),
        ("SCPreferencesCreate", "ps_tx_preferences"),
        (
            "SCPreferencesCreateWithAuthorization",
            "ps_tx_authorized_preferences",
        ),
        ("SCPreferencesLock", "ps_tx_lock"),
        ("SCPreferencesUnlock", "ps_tx_unlock"),
        ("SCNetworkSetCopyCurrent", "ps_tx_location"),
        ("SCNetworkSetCopyServices", "ps_tx_services"),
        ("SCNetworkSetGetServiceOrder", "ps_tx_order"),
        ("SCNetworkServiceGetServiceID", "ps_tx_service_id"),
        ("SCNetworkServiceGetName", "ps_tx_service_name"),
        ("SCNetworkServiceGetEnabled", "ps_tx_service_enabled"),
        ("SCNetworkServiceCopyProtocol", "ps_tx_protocol"),
        ("SCNetworkProtocolGetEnabled", "ps_tx_enabled"),
        ("SCNetworkProtocolGetConfiguration", "ps_tx_configuration"),
        ("SCNetworkProtocolSetConfiguration", "ps_tx_stage"),
        ("SCPreferencesCommitChanges", "ps_tx_commit"),
        ("SCPreferencesApplyChanges", "ps_tx_apply"),
        ("CFRetain", "ps_tx_retain"),
        ("CFRelease", "ps_tx_release"),
    ] {
        bridge.define(original, Some(hook));
    }
    bridge
        .warnings_into_errors(true)
        .compile("ps_transaction_bridge");
    cc::Build::new()
        .file("hooks.m")
        .flag("-fno-objc-arc")
        .warnings_into_errors(true)
        .compile("ps_transaction_hooks");
    for framework in ["Foundation", "SystemConfiguration", "Security"] {
        println!("cargo:rustc-link-lib=framework={framework}");
    }
}

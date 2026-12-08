fn main() {
    // Share the existing audited native implementation with Go. The Rust binary
    // links it directly and never starts or calls a Go process.
    let source = "../../internal/proxy/system_darwin.m";
    println!("cargo:rerun-if-changed={source}");
    println!("cargo:rerun-if-changed=../../internal/proxy/system_darwin.h");
    cc::Build::new()
        .file(source)
        .flag("-fblocks")
        .flag("-fno-objc-arc")
        .compile("proxystudio_system");
    for framework in ["Foundation", "SystemConfiguration", "Security"] {
        println!("cargo:rustc-link-lib=framework={framework}");
    }
}

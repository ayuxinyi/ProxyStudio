fn main() {
    let args: Vec<_> = std::env::args().skip(1).collect();
    if args.is_empty() {
        println!(
            "{}",
            serde_json::json!({"supported":cfg!(windows), "nativeReadAttempted":false,
            "usage":"identity <pid>", "readOnly":true})
        );
        return;
    }
    if args.len() != 2 || args[0] != "identity" {
        eprintln!("expected identity <pid>; no process mutation commands are available");
        std::process::exit(1);
    }
    let Ok(pid) = args[1].parse::<u32>() else {
        eprintln!("invalid PID");
        std::process::exit(1);
    };
    match proxy_process::identity(pid) {
        Ok(identity) => println!("{}", serde_json::json!({"identity":identity})),
        Err(error) => {
            println!("{}", serde_json::json!({"error":error}));
            std::process::exit(1);
        }
    }
}

//! Feature-gated JSONL calibration; not a frontend command or shipping binary.
#![forbid(unsafe_code)]

use std::io::{self, BufRead};

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    for line in io::stdin().lock().lines() {
        let request: serde_json::Value = serde_json::from_str(&line?)?;
        let endpoint = request["endpoint"].as_str().ok_or("missing endpoint")?;
        println!(
            "{}",
            serde_json::json!({"reachable": proxy_network::reachable(endpoint).await})
        );
    }
    Ok(())
}

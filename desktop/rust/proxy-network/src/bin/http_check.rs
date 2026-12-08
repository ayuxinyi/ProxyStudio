//! Test-only JSONL adapter; custom target/root never enter the shipping IPC.
#![forbid(unsafe_code)]
use std::io::{self, BufRead};

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    for line in io::stdin().lock().lines() {
        let input: serde_json::Value = serde_json::from_str(&line?)?;
        let http = input["http"].as_str().ok_or("missing http")?;
        let socks = input["socks"].as_str().unwrap_or("");
        let target = input["target"]
            .as_str()
            .unwrap_or(proxy_network::http_proxy::TARGET);
        let future = proxy_network::http_proxy::calibrate(
            http,
            socks,
            target,
            input["rootPem"].as_str().map(str::as_bytes),
        );
        let result = if let Some(ms) = input["cancelMs"].as_u64() {
            match tokio::time::timeout(std::time::Duration::from_millis(ms), future).await {
                Ok(result) => result,
                Err(_) => Err("canceled".into()),
            }
        } else {
            future.await
        };
        // Let aborted connection drivers drop their sockets before another line.
        tokio::task::yield_now().await;
        println!(
            "{}",
            match result {
                Ok(result) => serde_json::json!({"value":result}),
                Err(error) => serde_json::json!({"error":error}),
            }
        );
    }
    Ok(())
}

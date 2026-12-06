//! Calibration harness, not the desktop entry point or an IPC server. Reads
//! only; tests supply synthetic temporary configurations and isolated HOME.

use std::io::{self, BufRead};
use std::path::Path;

use proxy_tools::{ReadOnlyTools, Scope};
use serde_json::{Value, json};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()?;
    let tools = ReadOnlyTools::default();
    for line in io::stdin().lock().lines() {
        let input: Value = serde_json::from_str(&line?)?;
        let result = runtime.block_on(async {
            let op = input["op"].as_str().unwrap_or("");
            let scope = match input["scope"].as_str() {
                Some("git") => Scope::Git,
                Some("npm") => Scope::Npm,
                _ => {
                    return Err(if op == "target" {
                        "不支持的配置范围"
                    } else {
                        "macOS 不支持此配置范围"
                    }
                    .to_owned());
                }
            };
            match op {
                "target" => tools.target(scope).await.map(|path| json!(path)),
                "read" => tools
                    .read(
                        scope,
                        input["target"]
                            .as_str()
                            .filter(|path| !path.is_empty())
                            .map(Path::new),
                    )
                    .await
                    .map(|values| json!(values)),
                _ => Err("只支持 target/read 校准操作".into()),
            }
        });
        let output = match result {
            Ok(value) => json!({"value":value}),
            Err(error) => json!({"error":error}),
        };
        println!("{output}");
    }
    Ok(())
}

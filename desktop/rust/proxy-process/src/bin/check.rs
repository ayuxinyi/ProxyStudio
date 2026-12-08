use std::io::{self, BufRead};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    if std::env::args_os().len() != 1 {
        return Err("fixture checker takes JSONL on stdin only".into());
    }
    for line in io::stdin().lock().lines() {
        let value: proxy_process::test_support::Fixture = serde_json::from_str(&line?)?;
        let (result, calls) = proxy_process::test_support::run(value);
        println!(
            "{}",
            serde_json::json!({"identity": result.as_ref().ok(),
            "code": result.as_ref().err().and_then(|error| error.code), "calls": calls})
        );
    }
    Ok(())
}

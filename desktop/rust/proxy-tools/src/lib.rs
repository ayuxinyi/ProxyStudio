//! macOS user configuration adapters. ReadOnlyTools exposes reads only;
//! TransactionalTools stages and verifies writes for the opt-in Rust pilot.
//! Go/Wails remains the application's default backend.

#![forbid(unsafe_code)]
#![cfg(target_os = "macos")]

mod diagnostics;
mod paths;
mod process;
mod write;

pub use diagnostics::runtime_dependencies;
pub use write::TransactionalTools;

use std::ffi::OsStr;
use std::path::{Path, PathBuf};
use std::time::Duration;

pub use proxy_config::{ConfigValue, ConfigValues};

#[derive(Clone, Copy, Debug)]
pub enum Scope {
    Git,
    Npm,
}

pub struct ReadOnlyTools {
    timeout: Duration,
}

impl Default for ReadOnlyTools {
    fn default() -> Self {
        Self {
            timeout: Duration::from_secs(8),
        }
    }
}

impl ReadOnlyTools {
    pub fn with_timeout(timeout: Duration) -> Self {
        Self { timeout }
    }

    pub async fn target(&self, scope: Scope) -> Result<PathBuf, String> {
        if let Scope::Git = scope {
            return paths::git_target();
        }
        let npm = paths::npm_paths()?;
        let result = process::run(
            &npm.node,
            [
                npm.cli.as_os_str(),
                OsStr::new("config"),
                OsStr::new("get"),
                OsStr::new("userconfig"),
                OsStr::new("--location=user"),
            ],
            self.timeout,
        )
        .await;
        result.check(&npm.node)?;
        let path = result.output.trim();
        if path.is_empty() {
            return Err("npm 未返回用户配置路径".into());
        }
        paths::absolute_config_path(Path::new(path))
    }

    // An override is a backend-selected configuration file (the Go adapter uses
    // one for staging). Do not expose it as an unrestricted frontend IPC path.
    pub async fn read(&self, scope: Scope, target: Option<&Path>) -> Result<ConfigValues, String> {
        match scope {
            Scope::Git => self.read_git(target).await,
            Scope::Npm => self.read_npm(target).await,
        }
    }

    async fn read_git(&self, target: Option<&Path>) -> Result<ConfigValues, String> {
        let git = paths::executable("git")?;
        let path = match target {
            Some(path) => path.to_owned(),
            None => self.target(Scope::Git).await?,
        };
        let mut values = ConfigValues::new();
        for key in ["http.proxy", "https.proxy"] {
            let result = process::run(
                &git,
                [
                    OsStr::new("config"),
                    OsStr::new("--file"),
                    path.as_os_str(),
                    OsStr::new("--no-includes"),
                    OsStr::new("--null"),
                    OsStr::new("--get-all"),
                    OsStr::new(key),
                ],
                self.timeout,
            )
            .await;
            if result.code == 1 && result.output.is_empty() {
                values.insert(key.into(), ConfigValue::default());
                continue;
            }
            result.check(&git)?;
            values.insert(key.into(), proxy_config::parse_git_output(&result.output));
        }
        Ok(values)
    }

    async fn read_npm(&self, target: Option<&Path>) -> Result<ConfigValues, String> {
        let npm = paths::npm_paths()?;
        let path = match target {
            Some(path) => path.to_owned(),
            None => self.target(Scope::Npm).await?,
        };
        // Use npm's own installed INI parser on raw user values. config get proxy
        // would merge environment settings and expand ${...}, changing snapshots.
        let code = "const fs=require('fs'),ini=require(process.argv[1]),p=process.argv[2];const c=fs.existsSync(p)?ini.parse(fs.readFileSync(p,'utf8')):{};console.log(JSON.stringify({proxy:c.proxy??null,'https-proxy':c['https-proxy']??null}));";
        let result = process::run(
            &npm.node,
            [
                OsStr::new("-e"),
                OsStr::new(code),
                npm.ini.as_os_str(),
                path.as_os_str(),
            ],
            self.timeout,
        )
        .await;
        result.check(&npm.node)?;
        proxy_config::parse_npm_output(&result.output)
    }
}

//! Copy, verify and atomically rename; the CLI never receives the live target.
use std::ffi::OsString;
use std::fs::{self, File, OpenOptions};
use std::io::Write;
use std::os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt};
use std::path::{Path, PathBuf};

use crate::{ConfigValue, ConfigValues, ReadOnlyTools, Scope, paths, process};

#[derive(Default)]
pub struct TransactionalTools {
    reader: ReadOnlyTools,
}

struct FileState {
    bytes: Vec<u8>,
    metadata: Option<fs::Metadata>,
}
impl FileState {
    fn read(path: &Path) -> Result<Self, String> {
        let metadata = match fs::symlink_metadata(path) {
            Ok(value) => value,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
                return Ok(Self {
                    bytes: vec![],
                    metadata: None,
                });
            }
            Err(error) => return Err(error.to_string()),
        };
        if !metadata.is_file() {
            return Err("用户配置必须是普通文件".into());
        }
        Ok(Self {
            bytes: fs::read(path).map_err(|error| error.to_string())?,
            metadata: Some(metadata),
        })
    }
    fn matches(&self, other: &Self) -> bool {
        match (&self.metadata, &other.metadata) {
            (None, None) => true,
            (Some(a), Some(b)) => {
                a.dev() == b.dev()
                    && a.ino() == b.ino()
                    && a.mode() == b.mode()
                    && self.bytes == other.bytes
            }
            _ => false,
        }
    }
}

struct Lock {
    path: PathBuf,
    file: File,
    committed: bool,
}
impl Lock {
    fn owns_path(&self) -> bool {
        self.file
            .metadata()
            .ok()
            .zip(fs::symlink_metadata(&self.path).ok())
            .is_some_and(|(a, b)| {
                a.is_file() && b.is_file() && a.dev() == b.dev() && a.ino() == b.ino()
            })
    }
}
impl Drop for Lock {
    fn drop(&mut self) {
        if !self.committed && self.owns_path() {
            let _ = fs::remove_file(&self.path);
        }
    }
}
struct Stage {
    file: tempfile::NamedTempFile,
}
impl Drop for Stage {
    fn drop(&mut self) {
        let mut lock = self.file.path().as_os_str().to_os_string();
        lock.push(".lock");
        let _ = fs::remove_file(lock);
    }
}

fn same(a: &ConfigValue, b: Option<&ConfigValue>) -> bool {
    let empty = ConfigValue::default();
    let b = b.unwrap_or(&empty);
    a.exists == b.exists && (!a.exists || a.items == b.items)
}

impl TransactionalTools {
    pub async fn target(&self, scope: Scope) -> Result<PathBuf, String> {
        self.reader.target(scope).await
    }
    pub async fn read(&self, scope: Scope, target: Option<&Path>) -> Result<ConfigValues, String> {
        self.reader.read(scope, target).await
    }

    pub async fn compare_and_write(
        &self,
        scope: Scope,
        target: &Path,
        before: &ConfigValues,
        after: &ConfigValues,
    ) -> Result<(), String> {
        let keys = match scope {
            Scope::Git => ["http.proxy", "https.proxy"],
            Scope::Npm => ["proxy", "https-proxy"],
        };
        for (key, value) in after {
            if !keys.contains(&key.as_str()) {
                return Err("不支持的代理字段".into());
            }
            let count = value.items.as_ref().map_or(0, Vec::len);
            if value.exists && (count == 0 || matches!(scope, Scope::Npm) && count != 1) {
                return Err("代理字段值无效".into());
            }
        }
        if after.is_empty() {
            return Ok(());
        }
        if self.target(scope).await? != target {
            return Err("用户配置文件位置已改变，请刷新后重试".into());
        }
        let parent = target.parent().ok_or("配置目录无效")?;
        fs::DirBuilder::new()
            .recursive(true)
            .mode(0o700)
            .create(parent)
            .map_err(|error| error.to_string())?;
        let mut lock_path = target.as_os_str().to_os_string();
        lock_path.push(".lock");
        let file = OpenOptions::new()
            .write(true)
            .create_new(true)
            .mode(0o600)
            .open(&lock_path)
            .map_err(|_| "无法锁定用户配置，请等待其他写入结束后重试")?;
        let mut lock = Lock {
            path: lock_path.into(),
            file,
            committed: false,
        };
        let original = FileState::read(target)?;
        let mut stage = Stage {
            file: tempfile::Builder::new()
                .prefix(".proxystudio-config-")
                .tempfile_in(parent)
                .map_err(|error| error.to_string())?,
        };
        stage
            .file
            .write_all(&original.bytes)
            .map_err(|error| error.to_string())?;
        let current = self.read(scope, Some(stage.file.path())).await?;
        if before
            .iter()
            .any(|(key, value)| !same(value, current.get(key)))
        {
            return Err("代理配置已被其他程序修改，请刷新后重试".into());
        }
        self.write_staged(scope, stage.file.path(), &keys, after)
            .await?;
        let current = self.read(scope, Some(stage.file.path())).await?;
        if let Some((key, _)) = after
            .iter()
            .find(|(key, value)| !same(value, current.get(*key)))
        {
            return Err(format!("暂存配置回读不一致: {key}"));
        }
        let prepared = FileState::read(stage.file.path())?;
        if prepared.metadata.is_none() && matches!(scope, Scope::Git) {
            return Err("暂存配置文件已丢失，未修改原配置".into());
        }
        lock.file
            .write_all(&prepared.bytes)
            .map_err(|error| error.to_string())?;
        if let Some(metadata) = &original.metadata {
            lock.file
                .set_permissions(fs::Permissions::from_mode(metadata.mode() & 0o7777))
                .map_err(|error| error.to_string())?;
        }
        lock.file.sync_all().map_err(|error| error.to_string())?;
        if self.target(scope).await? != target {
            return Err("用户配置文件位置已改变，请刷新后重试".into());
        }
        if !original.matches(&FileState::read(target)?) {
            return Err("用户配置文件已被其他程序修改，请刷新后重试".into());
        }
        // The path may have been replaced while the CLI used the private stage.
        // Never rename a different writer's file, symlink or directory.
        if !lock.owns_path() {
            return Err("用户配置锁已被其他程序替换，请刷新后重试".into());
        }
        fs::rename(&lock.path, target).map_err(|error| error.to_string())?;
        lock.committed = true;
        File::open(parent)
            .and_then(|file| file.sync_all())
            .map_err(|error| error.to_string())?;
        Ok(())
    }

    async fn write_staged(
        &self,
        scope: Scope,
        stage: &Path,
        keys: &[&str; 2],
        values: &ConfigValues,
    ) -> Result<(), String> {
        let (program, cli) = match scope {
            Scope::Git => (paths::executable("git")?, None),
            Scope::Npm => {
                let paths = paths::npm_paths()?;
                (paths.node, Some(paths.cli))
            }
        };
        for key in keys {
            let Some(value) = values.get(*key) else {
                continue;
            };
            if let Some(cli) = &cli {
                let mut args = vec![
                    cli.as_os_str().to_owned(),
                    "config".into(),
                    if value.exists {
                        "set".into()
                    } else {
                        "delete".into()
                    },
                ];
                args.push(if value.exists {
                    format!(
                        "{key}={}",
                        value
                            .items
                            .as_ref()
                            .and_then(|items| items.first())
                            .ok_or("代理字段值无效")?
                    )
                    .into()
                } else {
                    (*key).into()
                });
                args.push("--location=user".into());
                let mut selected = OsString::from("--userconfig=");
                selected.push(stage);
                args.push(selected);
                process::run(&program, args, self.reader.timeout)
                    .await
                    .check(&program)?;
            } else {
                let result = process::run(
                    &program,
                    [
                        OsString::from("config"),
                        "--file".into(),
                        stage.into(),
                        "--unset-all".into(),
                        (*key).into(),
                    ],
                    self.reader.timeout,
                )
                .await;
                if result.code != 5 {
                    result.check(&program)?;
                }
                if value.exists {
                    for item in value.items.as_deref().unwrap_or_default() {
                        process::run(
                            &program,
                            [
                                OsString::from("config"),
                                "--file".into(),
                                stage.into(),
                                "--add".into(),
                                "--".into(),
                                (*key).into(),
                                item.into(),
                            ],
                            self.reader.timeout,
                        )
                        .await
                        .check(&program)?;
                    }
                }
            }
        }
        Ok(())
    }
}

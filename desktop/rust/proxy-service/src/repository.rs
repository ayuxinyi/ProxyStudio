use std::fs::{self, File};
use std::io::{Read, Write};
use std::os::unix::fs::DirBuilderExt;
use std::path::{Path, PathBuf};

use crate::model::{Settings, Snapshot, SnapshotInfo, compatibility};
use rustix::fs::{AtFlags, Dir, Mode, OFlags, openat};
use rustix::io::Errno;
use serde::{Serialize, de::DeserializeOwned};

pub struct SnapshotDirectory {
    file: File,
}

impl SnapshotDirectory {
    fn open_file(&self, id: &str) -> Result<File, String> {
        let fd = openat(
            &self.file,
            id,
            OFlags::RDONLY | OFlags::NOFOLLOW | OFlags::NONBLOCK | OFlags::CLOEXEC,
            Mode::empty(),
        )
        .map_err(|_| "快照必须是可读普通文件")?;
        let file = File::from(fd);
        if !file
            .metadata()
            .map_err(|error| error.to_string())?
            .is_file()
        {
            return Err("快照必须是普通文件".into());
        }
        Ok(file)
    }

    pub fn load(&self, id: &str) -> Result<Snapshot, String> {
        validate_id(id)?;
        let mut file = self.open_file(id)?;
        let mut bytes = Vec::new();
        file.read_to_end(&mut bytes)
            .map_err(|error| error.to_string())?;
        let snapshot: Snapshot = decode(&bytes)?;
        if !snapshot.created_at.is_empty() {
            time::OffsetDateTime::parse(
                &snapshot.created_at,
                &time::format_description::well_known::Rfc3339,
            )
            .map_err(|_| "快照时间格式无效")?;
        }
        Ok(snapshot)
    }

    pub fn save(&self, id: &str, snapshot: &Snapshot) -> Result<(), String> {
        let data = serde_json::to_vec_pretty(snapshot).map_err(|_| "无法序列化配置")?;
        let mut random = [0_u8; 12];
        getrandom::fill(&mut random).map_err(|_| "无法生成安全快照标识")?;
        let suffix: String = random.iter().map(|byte| format!("{byte:02x}")).collect();
        let temporary = format!(".proxy-{suffix}.tmp");
        let fd = openat(
            &self.file,
            temporary.as_str(),
            OFlags::WRONLY | OFlags::CREATE | OFlags::EXCL | OFlags::NOFOLLOW | OFlags::CLOEXEC,
            Mode::from(0o600),
        )
        .map_err(|error| error.to_string())?;
        let mut file = File::from(fd);
        let write_result = file.write_all(&data).and_then(|()| file.sync_all());
        drop(file);
        if let Err(error) = write_result {
            let _ = rustix::fs::unlinkat(&self.file, temporary.as_str(), AtFlags::empty());
            return Err(error.to_string());
        }
        let link_result = rustix::fs::linkat(
            &self.file,
            temporary.as_str(),
            &self.file,
            id,
            AtFlags::empty(),
        );
        let cleanup_result = rustix::fs::unlinkat(&self.file, temporary.as_str(), AtFlags::empty());
        link_result.map_err(|error| error.to_string())?;
        cleanup_result.map_err(|error| error.to_string())?;
        rustix::fs::fsync(&self.file).map_err(|error| error.to_string())
    }

    fn list(&self) -> Result<Vec<SnapshotInfo>, String> {
        let mut entries = Dir::read_from(&self.file).map_err(|error| error.to_string())?;
        let mut result = Vec::new();
        while let Some(entry) = entries.read() {
            let entry = entry.map_err(|error| error.to_string())?;
            let Ok(id) = std::str::from_utf8(entry.file_name().to_bytes()) else {
                continue;
            };
            if Path::new(id)
                .extension()
                .is_none_or(|extension| extension != "json")
            {
                continue;
            }
            let Ok(mut file) = self.open_file(id) else {
                continue;
            };
            let Ok(modified) = file.metadata().and_then(|metadata| metadata.modified()) else {
                continue;
            };
            let mut bytes = Vec::new();
            if file.read_to_end(&mut bytes).is_err() {
                continue;
            }
            let Ok(snapshot) = decode::<Snapshot>(&bytes) else {
                continue;
            };
            let (compatible, reason) = compatibility(&snapshot);
            let platform = if snapshot.platform.is_empty() && snapshot.version == 3 {
                "windows".into()
            } else {
                snapshot.platform
            };
            let Ok(created_at) = time::OffsetDateTime::from(modified)
                .format(&time::format_description::well_known::Rfc3339)
            else {
                continue;
            };
            result.push((
                modified,
                SnapshotInfo {
                    id: id.into(),
                    created_at,
                    legacy: snapshot.version != 3 && snapshot.version != 4,
                    platform,
                    network_service_name: snapshot.network_service_name,
                    compatible,
                    reason,
                },
            ));
        }
        result.sort_by(|a, b| b.0.cmp(&a.0).then_with(|| a.1.id.cmp(&b.1.id)));
        Ok(result.into_iter().map(|(_, info)| info).collect())
    }
}

pub struct Repository {
    root: PathBuf,
}
impl Repository {
    pub fn new(root: PathBuf) -> Self {
        Self { root }
    }
    pub fn root(&self) -> &Path {
        &self.root
    }
    pub fn settings(&self) -> Result<Settings, String> {
        let bytes = match fs::read(self.root.join("studio_settings.json")) {
            Ok(bytes) => bytes,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
                return Ok(Settings::default());
            }
            Err(_) => return Err("设置文件无法读取，未覆盖原文件".into()),
        };
        let settings = decode::<Option<Settings>>(&bytes)
            .map_err(|_| "设置文件损坏，未覆盖原文件")?
            .unwrap_or_default();
        settings.validate()?;
        Ok(settings)
    }
    pub fn save_settings(&self, settings: &Settings) -> Result<(), String> {
        settings.validate()?;
        atomic_json(&self.root.join("studio_settings.json"), settings, false)
    }
    pub fn save(&self, snapshot: &Snapshot) -> Result<String, String> {
        let directory = self
            .open_snapshots(true)
            .map_err(|error| error.to_string())?;
        self.save_in(&directory, snapshot)
    }

    pub fn save_in(
        &self,
        directory: &SnapshotDirectory,
        snapshot: &Snapshot,
    ) -> Result<String, String> {
        let mut random = [0_u8; 12];
        getrandom::fill(&mut random).map_err(|_| "无法生成安全快照标识")?;
        let suffix: String = random.iter().map(|byte| format!("{byte:02x}")).collect();
        let id = format!(
            "{}-{suffix}.json",
            time::OffsetDateTime::now_utc().unix_timestamp_nanos()
        );
        directory.save(&id, snapshot)?;
        if directory.load(&id)? != *snapshot {
            return Err("快照校验失败".into());
        }
        Ok(id)
    }
    pub fn load(&self, id: &str) -> Result<Snapshot, String> {
        validate_id(id)?;
        self.open_snapshots(false)
            .map_err(|error| error.to_string())?
            .load(id)
    }
    pub fn list(&self) -> Result<Vec<SnapshotInfo>, String> {
        match self.open_snapshots(false) {
            Ok(directory) => directory.list(),
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(vec![]),
            Err(error) => Err(error.to_string()),
        }
    }

    pub fn open_snapshots(&self, create: bool) -> std::io::Result<SnapshotDirectory> {
        if create {
            fs::create_dir_all(&self.root)?;
        }
        let root = openat(
            rustix::fs::CWD,
            &self.root,
            OFlags::RDONLY | OFlags::DIRECTORY | OFlags::NOFOLLOW | OFlags::CLOEXEC,
            Mode::empty(),
        )?;
        if create {
            match rustix::fs::mkdirat(&root, "backups", Mode::from(0o700)) {
                Ok(()) | Err(Errno::EXIST) => {}
                Err(error) => return Err(error.into()),
            }
        }
        let backups = openat(
            &root,
            "backups",
            OFlags::RDONLY | OFlags::DIRECTORY | OFlags::NOFOLLOW | OFlags::CLOEXEC,
            Mode::empty(),
        )?;
        Ok(SnapshotDirectory {
            file: File::from(backups),
        })
    }
}

pub fn validate_id(id: &str) -> Result<(), String> {
    if id.is_empty()
        || id.contains(['/', '\\', ':', '\0'])
        || Path::new(id)
            .extension()
            .is_none_or(|extension| extension != "json")
    {
        return Err("快照文件名无效".into());
    }
    Ok(())
}
fn decode<T: DeserializeOwned>(bytes: &[u8]) -> Result<T, String> {
    let bytes = bytes.strip_prefix(&[0xef, 0xbb, 0xbf]).unwrap_or(bytes);
    serde_json::from_slice(bytes).map_err(|_| "无法解析配置或快照文件".into())
}
fn atomic_json<T: Serialize>(path: &Path, value: &T, exclusive: bool) -> Result<(), String> {
    let data = serde_json::to_vec_pretty(value).map_err(|_| "无法序列化配置".to_string())?;
    let parent = path.parent().ok_or("数据目录无效")?;
    fs::DirBuilder::new()
        .recursive(true)
        .mode(0o700)
        .create(parent)
        .map_err(|error| error.to_string())?;
    let mut temp = tempfile::Builder::new()
        .prefix(".proxy-")
        .suffix(".tmp")
        .tempfile_in(parent)
        .map_err(|error| error.to_string())?;
    temp.write_all(&data)
        .and_then(|_| temp.as_file().sync_all())
        .map_err(|error| error.to_string())?;
    if exclusive {
        temp.persist_noclobber(path)
            .map_err(|error| error.to_string())?;
    } else {
        temp.persist(path).map_err(|error| error.to_string())?;
    }
    File::open(parent)
        .and_then(|directory| directory.sync_all())
        .map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::{PermissionsExt, symlink};
    #[test]
    fn snapshots_are_private_verified_and_path_confined() -> Result<(), Box<dyn std::error::Error>>
    {
        let root = tempfile::tempdir()?;
        let repository = Repository::new(root.path().join("data"));
        assert!(repository.list()?.is_empty());
        assert!(!repository.root().exists());
        let snapshot = Snapshot {
            version: 4,
            platform: "darwin".into(),
            created_at: crate::model::now()?,
            ..Default::default()
        };
        let id = repository.save(&snapshot)?;
        assert_eq!(repository.load(&id)?, snapshot);
        assert_eq!(
            fs::metadata(repository.root().join("backups"))?
                .permissions()
                .mode()
                & 0o777,
            0o700
        );
        assert_eq!(
            fs::metadata(repository.root().join("backups").join(&id))?
                .permissions()
                .mode()
                & 0o777,
            0o600
        );
        symlink(&id, repository.root().join("backups/link.json"))?;
        for id in [
            "",
            "../outside.json",
            "/tmp/test.json",
            "a:b.json",
            "a\\b.json",
            "link.json",
            "unknown.txt",
        ] {
            assert!(repository.load(id).is_err(), "{id}");
        }
        assert_eq!(repository.list()?.len(), 1);
        Ok(())
    }

    #[test]
    fn opened_backup_directory_survives_path_replacement() -> Result<(), Box<dyn std::error::Error>>
    {
        let root = tempfile::tempdir()?;
        let data = root.path().join("data");
        let repository = Repository::new(data.clone());
        let original = Snapshot {
            version: 4,
            platform: "darwin".into(),
            created_at: crate::model::now()?,
            ..Default::default()
        };
        let original_id = repository.save(&original)?;
        let external = root.path().join("external");
        fs::create_dir(&external)?;
        let external_snapshot = Snapshot {
            version: 4,
            platform: "darwin".into(),
            created_at: crate::model::now()?,
            network_service: "outside-service".into(),
            ..Default::default()
        };
        fs::write(
            external.join("external.json"),
            serde_json::to_vec_pretty(&external_snapshot)?,
        )?;
        let external_before = fs::read(external.join("external.json"))?;
        let directory = repository.open_snapshots(false)?;
        fs::rename(data.join("backups"), data.join("backups-held"))?;
        symlink(&external, data.join("backups"))?;

        assert_eq!(directory.load(&original_id)?, original);
        let listed = directory.list()?;
        assert_eq!(listed.len(), 1);
        assert_eq!(listed[0].id, original_id);

        let undo = Snapshot {
            version: 4,
            platform: "darwin".into(),
            created_at: crate::model::now()?,
            network_service: "undo-service".into(),
            ..Default::default()
        };
        let undo_id = repository.save_in(&directory, &undo)?;
        assert_eq!(directory.load(&undo_id)?, undo);
        assert!(data.join("backups-held").join(undo_id).is_file());
        assert_eq!(fs::read(external.join("external.json"))?, external_before);
        assert_eq!(fs::read_dir(&external)?.count(), 1);
        assert!(repository.open_snapshots(false).is_err());
        Ok(())
    }
    #[test]
    fn settings_preserve_go_defaults_nulls_bom_and_invalid_bytes()
    -> Result<(), Box<dyn std::error::Error>> {
        let root = tempfile::tempdir()?;
        let repository = Repository::new(root.path().into());
        let path = root.path().join("studio_settings.json");
        for json in [
            "null",
            "{}",
            "\u{feff}{\"http\":null}",
            r#"{"http":"localhost:80","http":null,"socks":""}"#,
        ] {
            fs::write(&path, json)?;
            assert!(repository.settings().is_ok());
            assert_eq!(fs::read_to_string(&path)?, json);
        }
        for json in ["{broken", r#"{"http":"bad"}"#, r#"{"http":true}"#] {
            fs::write(&path, json)?;
            assert!(repository.settings().is_err());
            assert_eq!(fs::read_to_string(&path)?, json);
        }
        fs::write(
            &path,
            r#"{"HTTP":"localhost:80","http":null,"SOcKſ":"","NETWORKSERVICE":"wifi-id"}"#,
        )?;
        let settings = repository.settings()?;
        assert_eq!(settings.http, "localhost:80");
        assert_eq!(settings.socks, "");
        assert_eq!(settings.network_service, "wifi-id");
        Ok(())
    }
}

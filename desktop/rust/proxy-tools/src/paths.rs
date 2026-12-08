use std::env;
use std::ffi::OsString;
use std::fs;
use std::io::ErrorKind;
use std::os::unix::fs::PermissionsExt;
use std::path::{Component, Path, PathBuf};

pub(crate) struct ToolResolver {
    search_path: Option<OsString>,
    fallback: Vec<PathBuf>,
}

impl ToolResolver {
    pub(crate) fn new(search_path: Option<OsString>, fallback: Vec<PathBuf>) -> Self {
        Self {
            search_path,
            fallback,
        }
    }

    pub(crate) fn environment() -> Self {
        let mut fallback = vec![
            PathBuf::from("/opt/homebrew/bin"),
            PathBuf::from("/usr/local/bin"),
            PathBuf::from("/usr/bin"),
        ];
        if let Some(home) = env::var_os("HOME")
            .map(PathBuf::from)
            .filter(|p| p.is_absolute())
        {
            fallback.push(home.join(".local/bin"));
        }
        Self::new(env::var_os("PATH"), fallback)
    }

    pub(crate) fn executable(&self, name: &str) -> Result<PathBuf, String> {
        if let Some(path) = &self.search_path {
            for dir in env::split_paths(path) {
                let candidate = dir.join(name);
                if is_executable(&candidate) {
                    // Match Go LookPath's ErrDot: do not execute a PATH hit relative
                    // to the current directory. Continue with the existing fallback.
                    if candidate.is_absolute() {
                        return fs::canonicalize(candidate).map_err(|error| error.to_string());
                    }
                    break;
                }
            }
        }
        for dir in &self.fallback {
            let candidate = dir.join(name);
            // An absent/relative HOME must not turn the fallback into a cwd search.
            if candidate.is_absolute() && is_executable(&candidate) {
                return fs::canonicalize(candidate).map_err(|error| error.to_string());
            }
        }
        Err(format!(
            "未找到 {name}，请安装工具并确认其可执行文件位于 PATH 或 Homebrew bin 目录"
        ))
    }

    pub(crate) fn npm_paths(&self) -> Result<NpmPaths, String> {
        let cli = self.executable("npm")?;
        if cli.file_name().is_none_or(|name| name != "npm-cli.js") {
            return Err("未找到标准 npm CLI；请使用 Node.js 官方版或 Homebrew 安装".into());
        }
        let node = self.executable("node")?;
        let ini = cli
            .parent()
            .and_then(Path::parent)
            .map(|root| root.join("node_modules/ini"))
            .ok_or("npm 安装不完整，缺少 ini 模块")?;
        if fs::metadata(&ini).is_err() {
            return Err("npm 安装不完整，缺少 ini 模块".into());
        }
        Ok(NpmPaths { node, cli, ini })
    }
}

pub(crate) fn executable(name: &str) -> Result<PathBuf, String> {
    ToolResolver::environment().executable(name)
}

fn is_executable(path: &Path) -> bool {
    fs::metadata(path).is_ok_and(|info| info.is_file() && info.permissions().mode() & 0o111 != 0)
}

pub(crate) struct NpmPaths {
    pub node: PathBuf,
    pub cli: PathBuf,
    pub ini: PathBuf,
}

pub(crate) fn npm_paths() -> Result<NpmPaths, String> {
    ToolResolver::environment().npm_paths()
}

pub(crate) fn git_target() -> Result<PathBuf, String> {
    if let Some(path) = env::var_os("GIT_CONFIG_GLOBAL").filter(|value| !value.is_empty()) {
        return absolute_config_path(Path::new(&path));
    }
    let home = env::var_os("HOME")
        .filter(|value| !value.is_empty())
        .map(PathBuf::from)
        .ok_or("$HOME is not defined")?;
    let mut path = home.join(".gitconfig");
    if fs::symlink_metadata(&path).is_err_and(|error| error.kind() == ErrorKind::NotFound) {
        let xdg = env::var_os("XDG_CONFIG_HOME")
            .filter(|value| !value.is_empty())
            .map(PathBuf::from)
            .unwrap_or_else(|| home.join(".config"));
        let candidate = xdg.join("git/config");
        if fs::metadata(&candidate).is_ok_and(|info| info.is_file()) {
            path = candidate;
        }
    }
    absolute_config_path(&path)
}

pub(crate) fn absolute_config_path(path: &Path) -> Result<PathBuf, String> {
    let absolute = if path.is_absolute() {
        path.to_owned()
    } else {
        env::current_dir()
            .map_err(|error| error.to_string())?
            .join(path)
    };
    canonical_config_path(&clean_absolute(&absolute), 0)
}

fn clean_absolute(path: &Path) -> PathBuf {
    let mut clean = PathBuf::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::ParentDir => {
                clean.pop();
            }
            other => clean.push(other.as_os_str()),
        }
    }
    clean
}

fn canonical_config_path(path: &Path, links: usize) -> Result<PathBuf, String> {
    if links > 40 {
        return Err("用户配置文件的符号链接过多".into());
    }
    if let Ok(resolved) = fs::canonicalize(path) {
        return Ok(resolved);
    }
    match fs::symlink_metadata(path) {
        Ok(info) if info.file_type().is_symlink() => {
            let target =
                fs::read_link(path).map_err(|error| path_error("readlink", path, error))?;
            let target = if target.is_absolute() {
                target
            } else {
                path.parent().unwrap_or(Path::new("/")).join(target)
            };
            return canonical_config_path(&clean_absolute(&target), links + 1);
        }
        Err(error) if error.kind() != ErrorKind::NotFound => {
            return Err(path_error("lstat", path, error));
        }
        _ => {}
    }
    let Some(parent) = path.parent() else {
        return Ok(path.to_owned());
    };
    let resolved = canonical_config_path(parent, links)?;
    Ok(match path.file_name() {
        Some(name) => resolved.join(name),
        None => resolved,
    })
}

fn path_error(operation: &str, path: &Path, error: std::io::Error) -> String {
    // Rust adds an OS-code suffix and capitalizes strerror; Go PathError keeps
    // the operation and path instead. Preserve that observable error shape.
    let message = error.to_string();
    let message = message
        .split(" (os error ")
        .next()
        .unwrap_or(&message)
        .to_lowercase();
    format!("{operation} {}: {message}", path.display())
}

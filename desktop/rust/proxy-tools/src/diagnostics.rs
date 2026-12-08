//! Resolve the same paths as the adapters without running tools or reading config.

use crate::paths::{NpmPaths, ToolResolver};
use serde_json::{Value, json};
use std::path::PathBuf;

pub fn runtime_dependencies() -> Value {
    report(&ToolResolver::environment())
}

fn path_text(path: PathBuf) -> Result<String, String> {
    path.into_os_string()
        .into_string()
        .map_err(|_| "工具路径不是有效 UTF-8，无法输出诊断路径".into())
}

fn executable(result: Result<String, String>) -> Value {
    match result {
        Ok(path) => json!({"resolved":true,"path":path,"error":null}),
        Err(error) => json!({"resolved":false,"path":null,"error":error}),
    }
}

fn report(resolver: &ToolResolver) -> Value {
    let git = resolver.executable("git").and_then(path_text);
    let node = resolver.executable("node").and_then(path_text);
    let npm = resolver.npm_paths().and_then(npm_details);
    let all_resolved = git.is_ok() && node.is_ok() && npm.is_ok();
    let npm = match npm {
        Ok(details) => details,
        Err(error) => json!({
            "resolved":false,"path":null,"nodePath":null,"iniModule":null,"error":error
        }),
    };
    json!({"allResolved":all_resolved,"tools":{"git":executable(git),"node":executable(node),"npm":npm}})
}

fn npm_details(paths: NpmPaths) -> Result<Value, String> {
    Ok(json!({
        "resolved":true,"path":path_text(paths.cli)?,"nodePath":path_text(paths.node)?,
        "iniModule":path_text(paths.ini)?,"error":null
    }))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;
    use std::os::unix::fs::{PermissionsExt, symlink};
    use std::path::Path;

    fn program(path: &Path) {
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        let marker = path
            .with_extension("executed")
            .display()
            .to_string()
            .replace('\'', "'\\''");
        fs::write(
            path,
            format!("#!/bin/sh\nprintf synthetic-secret\n: > '{marker}'\n"),
        )
        .unwrap();
        fs::set_permissions(path, fs::Permissions::from_mode(0o700)).unwrap();
    }

    fn fixture(root: &Path) -> ToolResolver {
        let bin = root.join("空 格/bin");
        program(&bin.join("git"));
        program(&bin.join("node"));
        let npm = root.join("npm/bin/npm-cli.js");
        program(&npm);
        fs::create_dir_all(root.join("npm/node_modules/ini")).unwrap();
        symlink(&npm, bin.join("npm")).unwrap();
        ToolResolver::new(Some(bin.into_os_string()), vec![])
    }

    #[test]
    fn diagnostics_only_resolves_paths_including_standard_npm_and_spaces() {
        let root = tempfile::tempdir().unwrap();
        let resolver = fixture(root.path());
        let actual = report(&resolver);
        assert_eq!(actual["allResolved"], true);
        assert_eq!(
            actual["tools"]["git"]["path"],
            fs::canonicalize(root.path().join("空 格/bin/git"))
                .unwrap()
                .to_str()
                .unwrap()
        );
        assert_eq!(
            actual["tools"]["npm"]["path"],
            fs::canonicalize(root.path().join("npm/bin/npm-cli.js"))
                .unwrap()
                .to_str()
                .unwrap()
        );
        assert!(!actual.to_string().contains("synthetic-secret"));
        for path in [
            "空 格/bin/git.executed",
            "空 格/bin/node.executed",
            "npm/bin/npm-cli.executed",
        ] {
            assert!(!root.path().join(path).exists());
        }
    }

    #[test]
    fn missing_node_is_not_hidden_by_a_resolved_git_or_npm_link() {
        let root = tempfile::tempdir().unwrap();
        let resolver = fixture(root.path());
        fs::remove_file(root.path().join("空 格/bin/node")).unwrap();
        let actual = report(&resolver);
        assert_eq!(actual["allResolved"], false);
        assert_eq!(actual["tools"]["git"]["resolved"], true);
        for name in ["node", "npm"] {
            assert_eq!(actual["tools"][name]["resolved"], false);
            assert!(actual["tools"][name]["path"].is_null());
            assert!(
                actual["tools"][name]["error"]
                    .as_str()
                    .unwrap()
                    .contains("node")
            );
        }
    }

    #[test]
    fn npm_wrappers_and_incomplete_installs_are_reported_without_execution() {
        let root = tempfile::tempdir().unwrap();
        let resolver = fixture(root.path());
        fs::remove_dir(root.path().join("npm/node_modules/ini")).unwrap();
        assert!(
            report(&resolver)["tools"]["npm"]["error"]
                .as_str()
                .unwrap()
                .contains("ini")
        );
        let npm = root.path().join("空 格/bin/npm");
        fs::remove_file(&npm).unwrap();
        program(&npm);
        assert!(
            report(&resolver)["tools"]["npm"]["error"]
                .as_str()
                .unwrap()
                .contains("标准 npm")
        );
    }

    #[test]
    fn non_executable_files_and_broken_links_do_not_resolve() {
        let root = tempfile::tempdir().unwrap();
        let resolver = fixture(root.path());
        let git = root.path().join("空 格/bin/git");
        fs::set_permissions(&git, fs::Permissions::from_mode(0o600)).unwrap();
        assert_eq!(report(&resolver)["tools"]["git"]["resolved"], false);
        fs::remove_file(root.path().join("npm/bin/npm-cli.js")).unwrap();
        assert_eq!(report(&resolver)["tools"]["npm"]["resolved"], false);
    }

    #[test]
    fn non_utf8_paths_fail_as_diagnostics_instead_of_panicking_in_json() {
        use std::os::unix::ffi::OsStringExt;
        // APFS rejects malformed filename bytes; test the JSON conversion
        // boundary directly rather than depending on that filesystem feature.
        let path = PathBuf::from(std::ffi::OsString::from_vec(vec![b'/', 0xff]));
        let actual = executable(path_text(path));
        assert_eq!(actual["resolved"], false);
        assert!(actual["path"].is_null());
        assert!(actual["error"].as_str().unwrap().contains("UTF-8"));
    }

    #[test]
    fn relative_path_hit_uses_the_existing_fallback_not_a_later_path_entry() {
        let root = tempfile::tempdir().unwrap();
        let relative_root = {
            let mut path = PathBuf::new();
            for _ in std::env::current_dir().unwrap().components().skip(1) {
                path.push("..");
            }
            path.join(root.path().strip_prefix("/").unwrap())
        };
        let local = relative_root.join("local");
        let later = root.path().join("later");
        let fallback = root.path().join("fallback");
        for dir in [&root.path().join("local"), &later, &fallback] {
            program(&dir.join("git"));
        }
        let resolver = ToolResolver::new(
            Some(std::env::join_paths([local, later]).unwrap()),
            vec![fallback.clone()],
        );
        assert_eq!(
            resolver.executable("git").unwrap(),
            fs::canonicalize(fallback.join("git")).unwrap()
        );
        let relative_fallback = ToolResolver::new(None, vec![relative_root.join("local")]);
        assert!(relative_fallback.executable("git").is_err());
    }
}

package proxy

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise both service implementations with real tools against temporary
// configs. The selected tool replaces only this test's transaction lock.
func TestMacCLITransactionLockOwnership(t *testing.T) {
	checkCLITransactionLockOwnership(t, false)
}

func TestRustServiceCLITransactionLockOwnership(t *testing.T) {
	if os.Getenv("PROXYSTUDIO_RUST_SERVICE") == "" {
		t.Skip("set PROXYSTUDIO_RUST_SERVICE to proxy-service-check")
	}
	checkCLITransactionLockOwnership(t, true)
}

func checkCLITransactionLockOwnership(t *testing.T, rust bool) {
	t.Helper()
	for _, scope := range []string{"git", "npm"} {
		t.Run(scope, func(t *testing.T) {
			for _, mode := range []string{"normal", "existing", "regular", "symlink", "directory", "missing", "cli-failure"} {
				t.Run(mode, func(t *testing.T) { cliTransactionLockCase(t, rust, scope, mode) })
			}
		})
	}
}

func cliTransactionLockCase(t *testing.T, rust bool, scope, mode string) {
	t.Helper()
	git, err := macExecutable("git")
	if err != nil {
		t.Fatal(err)
	}
	node, _, _, err := macNpmPaths()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(acceptanceEnvironment(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"home", "xdg", "bin"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{
		"PROXYSTUDIO_TEST_ROOT": root,
		"HOME":                  filepath.Join(root, "home"),
		"XDG_CONFIG_HOME":       filepath.Join(root, "xdg"),
		"GIT_CONFIG_GLOBAL":     filepath.Join(root, "gitconfig"),
		"GIT_CONFIG_PARAMETERS": "", "NODE_OPTIONS": "", "NODE_PATH": "",
		"NPM_CONFIG_USERCONFIG":   filepath.Join(root, "npmrc"),
		"NPM_CONFIG_GLOBALCONFIG": filepath.Join(root, "global-npmrc"),
		"NPM_CONFIG_CACHE":        filepath.Join(root, "npm-cache"),
	} {
		t.Setenv(key, value)
	}
	t.Chdir(root)
	initial := []byte("[http]\n\tproxy = http://old.invalid:80\n[user]\n\tname = Preserve Me\n")
	path, executable, realTool, trigger := os.Getenv("GIT_CONFIG_GLOBAL"), "git", git, `*" --unset-all "*`
	if scope == "npm" {
		initial = []byte("proxy=http://old.invalid:80\nfund=false\n")
		path, executable, realTool, trigger = os.Getenv("NPM_CONFIG_USERCONFIG"), "node", node, `*" config set "*`
	}
	if err := os.WriteFile(path, initial, 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	otherPath := os.Getenv("NPM_CONFIG_USERCONFIG")
	if scope == "npm" {
		otherPath = os.Getenv("GIT_CONFIG_GLOBAL")
	}
	otherContents, err := os.ReadFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	otherInfo, err := os.Lstat(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	foreign := []byte("foreign-lock-sentinel\n")
	victim := filepath.Join(root, "victim")
	if err := os.WriteFile(victim, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	if mode == "existing" {
		if err := os.WriteFile(path+".lock", foreign, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{
		"PROXY_TEST_REAL": realTool, "PROXY_TEST_CONFIG": path,
		"PROXY_TEST_LOCK_MODE": mode, "PROXY_TEST_VICTIM": victim,
		"PROXY_TEST_MARKER":   filepath.Join(root, "injected"),
		"PROXY_TEST_DETACHED": filepath.Join(root, "detached-owned-lock"),
	} {
		t.Setenv(key, value)
	}
	wrapper := `#!/bin/sh
set -eu
inject_lock() {
  case "$PROXY_TEST_LOCK_MODE" in normal|existing) return;; esac
  [ ! -e "$PROXY_TEST_MARKER" ] || return 0
  : > "$PROXY_TEST_MARKER"
  mv "$PROXY_TEST_CONFIG.lock" "$PROXY_TEST_DETACHED"
  case "$PROXY_TEST_LOCK_MODE" in
    regular|cli-failure) umask 077; printf '%s\n' foreign-lock-sentinel > "$PROXY_TEST_CONFIG.lock";;
    symlink) ln -s "$PROXY_TEST_VICTIM" "$PROXY_TEST_CONFIG.lock";;
    directory) mkdir "$PROXY_TEST_CONFIG.lock";;
    missing) ;;
    *) exit 91;;
  esac
  [ "$PROXY_TEST_LOCK_MODE" != cli-failure ] || exit 7
}
case " $* " in
  ` + trigger + `) inject_lock;;
esac
exec "$PROXY_TEST_REAL" "$@"
`
	if err := os.WriteFile(filepath.Join(root, "bin", executable), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	run := runGoService
	if rust {
		run = runRustService
	}
	data := filepath.Join(root, "data")
	replies := run(t, data, []map[string]any{
		{"op": "apply", "ids": []string{scope}, "enabled": true,
			"settings": map[string]any{"http": "127.0.0.1:7897", "socks": "", "networkService": "wifi-id"}},
		{"op": "inspect"},
	})
	if replies[0]["error"] != nil {
		t.Fatal("transaction must retain a backup and scope result", replies[0])
	}
	report := replies[0]["value"].(map[string]any)
	results := report["results"].([]any)
	if len(results) != 1 || results[0].(map[string]any)["scope"] != scope {
		t.Fatal("wrong result scope", report)
	}
	result := results[0].(map[string]any)
	if result["success"] != (mode == "normal") {
		t.Error("unexpected transaction outcome", result)
	}
	if mode != "normal" && mode != "existing" && mode != "cli-failure" &&
		!strings.Contains(result["message"].(string), "用户配置锁已被其他程序替换") {
		t.Error("missing lock identity error", result)
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "normal" {
		preserved := []byte("Preserve Me")
		if scope == "npm" {
			preserved = []byte("fund=false")
		}
		if !bytes.Contains(actual, []byte("127.0.0.1:7897")) || !bytes.Contains(actual, preserved) || after.Mode().Perm() != 0640 {
			t.Error("normal transaction did not preserve permissions and update config")
		}
	} else if !bytes.Equal(actual, initial) || !os.SameFile(before, after) || after.Mode().Perm() != before.Mode().Perm() {
		t.Error("replaced lock changed the live file, identity or permissions")
	}
	otherAfter, err := os.Lstat(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(otherPath); err != nil || !bytes.Equal(data, otherContents) ||
		!os.SameFile(otherInfo, otherAfter) || otherInfo.Mode().Perm() != otherAfter.Mode().Perm() {
		t.Error("transaction changed the unrelated CLI scope", err)
	}
	lock, err := os.Lstat(path + ".lock")
	switch mode {
	case "normal", "missing":
		if !os.IsNotExist(err) {
			t.Error("lock must remain absent", err)
		}
	case "symlink":
		link, linkErr := os.Readlink(path + ".lock")
		if err != nil || linkErr != nil || lock.Mode()&os.ModeSymlink == 0 || link != victim {
			t.Error("foreign symlink lock was changed", err, linkErr)
		}
	case "directory":
		if err != nil || !lock.IsDir() {
			t.Error("foreign directory lock was removed", err)
		}
	default:
		contents, readErr := os.ReadFile(path + ".lock")
		if err != nil || readErr != nil || !bytes.Equal(contents, foreign) || lock.Mode().Perm() != 0600 {
			t.Error("foreign regular lock was removed or changed", err, readErr)
		}
	}
	if contents, err := os.ReadFile(victim); err != nil || !bytes.Equal(contents, foreign) {
		t.Error("symlink sentinel was changed", err)
	}
	if mode != "normal" && mode != "existing" {
		if _, err := os.Stat(filepath.Join(root, "injected")); err != nil {
			t.Fatal("fault injection did not run", err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".proxystudio-config-") {
			t.Error("transaction stage leaked", entry.Name())
		}
	}
	var snapshot Snapshot
	backup := report["backup"].(string)
	if backup == "" || readJSON(filepath.Join(data, "backups", backup), &snapshot) != nil ||
		len(snapshot.Scopes) != 1 || snapshot.Scopes[0].ID != scope || snapshot.Scopes[0].Target != path || snapshot.NetworkService != "" {
		t.Error("transaction backup was not limited to its original scope", backup)
	}
	key := "http.proxy"
	if scope == "npm" {
		key = "proxy"
	}
	if len(snapshot.Scopes) == 1 && !sameValue(snapshot.Scopes[0].Values[key], Text("http://old.invalid:80")) {
		t.Error("backup did not retain the pre-transaction proxy value")
	}
	if replies[1]["value"].(map[string]any)["attempts"] != float64(0) {
		t.Error("CLI transaction attempted a synthetic system write")
	}
}

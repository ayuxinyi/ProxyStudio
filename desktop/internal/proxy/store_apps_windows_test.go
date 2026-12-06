package proxy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppsEmptySingletonAndDuplicate(t *testing.T) {
	a := NewApps(t.TempDir())
	apps, err := a.List()
	if err != nil || len(apps) != 0 {
		t.Fatal(apps, err)
	}
	app := ManagedApp{Name: "Shell", Path: "cmd.exe", Mode: "Env"}
	id, err := a.Save(app)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := a.Save(app)
	if err != nil || duplicate != id {
		t.Fatal("duplicate ID", err)
	}
	if err = a.Delete(id); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(a.root, "managed_apps.json"))
	if strings.TrimSpace(string(b)) != "[]" {
		t.Fatal("empty list not array")
	}
}
func TestAppCorruptionAndPreflight(t *testing.T) {
	a := NewApps(t.TempDir())
	path := filepath.Join(a.root, "managed_apps.json")
	os.WriteFile(path, []byte("broken"), 0600)
	if _, err := a.Save(ManagedApp{Name: "Shell", Path: "cmd.exe", Mode: "Env"}); err == nil {
		t.Fatal("corrupt configuration overwritten")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "broken" {
		t.Fatal("data lost")
	}
	if _, err := a.Start("missing", Settings{HTTP: "bad"}); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
	if _, err := resolveApp(`Z:\not-a-real-app.exe`); err == nil {
		t.Fatal("missing app accepted")
	}
}
func TestProxyEnvironmentRemovesCaseDuplicates(t *testing.T) {
	t.Setenv("http_proxy", "old")
	env := proxyEnvironment(config)
	count := 0
	for _, entry := range env {
		if strings.HasPrefix(strings.ToUpper(entry), "HTTP_PROXY=") {
			count++
			if entry != "HTTP_PROXY=http://127.0.0.1:7897" {
				t.Fatal(entry)
			}
		}
	}
	if count != 1 {
		t.Fatal("duplicate proxy variables")
	}
}
func TestCommandFailureAndTimeout(t *testing.T) {
	if _, err := run(context.Background(), "proxy-studio-nonexistent.exe"); err == nil {
		t.Fatal("missing tool succeeded")
	}
	r, err := run(context.Background(), "powershell.exe", "-NoProfile", "-Command", "exit 7")
	if err == nil || r.ExitCode != 7 {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r, err = run(ctx, "powershell.exe", "-NoProfile", "-Command", "Start-Sleep 5")
	if err == nil || !r.TimedOut {
		t.Fatal(r, err)
	}
}
func TestGitIsolatedRoundTrip(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	store := WindowsStore{}
	v := Value{Exists: true, Items: []string{"http://localhost:80", "http://localhost:81"}}
	if err := store.Write(context.Background(), "git", map[string]Value{"http.proxy": v}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Read(context.Background(), "git")
	if err != nil || !sameValue(v, got["http.proxy"]) {
		t.Fatal(got, err)
	}
	if err := store.Write(context.Background(), "git", map[string]Value{"http.proxy": {}}); err != nil {
		t.Fatal(err)
	}
	got, err = store.Read(context.Background(), "git")
	if err != nil || got["http.proxy"].Exists {
		t.Fatal(got, err)
	}
}
func TestNpmIsolatedUserScope(t *testing.T) {
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(t.TempDir(), "npmrc"))
	t.Setenv("NPM_CONFIG_PROXY", "http://environment:9999")
	store := WindowsStore{}
	if err := store.Write(context.Background(), "npm", map[string]Value{"proxy": Text("http://localhost:80")}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Read(context.Background(), "npm")
	if err != nil || !sameValue(Text("http://localhost:80"), got["proxy"]) {
		t.Fatal(got, err)
	}
	if err := store.Write(context.Background(), "npm", map[string]Value{"proxy": {}}); err != nil {
		t.Fatal(err)
	}
	got, err = store.Read(context.Background(), "npm")
	if err != nil || got["proxy"].Exists {
		t.Fatal(got, err)
	}
}

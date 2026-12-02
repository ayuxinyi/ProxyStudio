package proxy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu       sync.Mutex
	values   map[string]map[string]Value
	readErr  map[string]error
	writeErr map[string]error
	writes   int
	ignore   bool
}

func fake() *fakeStore {
	f := &fakeStore{values: map[string]map[string]Value{}, readErr: map[string]error{}, writeErr: map[string]error{}}
	for _, id := range Scopes {
		f.values[id] = map[string]Value{}
		for _, key := range fields[id] {
			f.values[id][key] = Value{}
		}
	}
	f.values["windows"]["ProxyOverride"] = Text("*.intranet;localhost")
	return f
}
func (f *fakeStore) Read(_ context.Context, id string) (map[string]Value, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	values := map[string]Value{}
	for k, v := range f.values[id] {
		values[k] = v
	}
	return values, f.readErr[id]
}
func (f *fakeStore) Write(_ context.Context, id string, values map[string]Value) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	if err := f.writeErr[id]; err != nil {
		return err
	}
	if !f.ignore {
		for k, v := range values {
			f.values[id][k] = v
		}
	}
	return nil
}
func (*fakeStore) Broadcast() {}

var config = Settings{HTTP: "127.0.0.1:7897", SOCKS: "127.0.0.1:7898", Preset: "Clash Verge"}

func TestEndpointValidation(t *testing.T) {
	for _, value := range []string{"localhost:80", "127.0.0.1:65535", "[::1]:7890", "my-proxy.local:1080"} {
		if err := ValidateEndpoint(value, false); err != nil {
			t.Fatalf("%s: %v", value, err)
		}
	}
	for _, value := range []string{"", "localhost:0", "localhost:65536", "http://localhost:80", "host:80;echo", "[::::]:80", "a..b:80", "-host:80"} {
		if ValidateEndpoint(value, false) == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	if ValidateEndpoint("", true) != nil {
		t.Fatal("optional socks rejected")
	}
}
func TestReadDoesNotWrite(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	if _, err := s.Dashboard(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.writes != 0 {
		t.Fatal("read mutated state")
	}
}
func TestInvalidInputBeforeBackup(t *testing.T) {
	s := New(t.TempDir(), fake())
	s.backup = func(Snapshot) (string, error) { t.Fatal("backup called"); return "", nil }
	if _, err := s.Apply(context.Background(), []string{"git"}, true, Settings{HTTP: "bad"}); err == nil {
		t.Fatal("invalid accepted")
	}
	if _, err := s.Apply(context.Background(), []string{"unknown"}, false, config); err == nil {
		t.Fatal("unknown accepted")
	}
}
func TestBackupFailurePreventsWrites(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	s.backup = func(Snapshot) (string, error) { return "", errors.New("disk full") }
	_, err := s.Apply(context.Background(), Scopes, true, config)
	if err == nil || f.writes != 0 {
		t.Fatal("write after failed backup", err)
	}
}
func TestPartialFailureAndReadFailure(t *testing.T) {
	f := fake()
	f.readErr["npm"] = errors.New("tool missing")
	f.writeErr["windows"] = errors.New("access denied")
	s := New(t.TempDir(), f)
	r, err := s.Apply(context.Background(), Scopes, true, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Results) != 4 || r.Results[0].Success || !r.Results[1].Success || !r.Results[2].Success || r.Results[3].Success || f.writes != 3 {
		t.Fatalf("bad partial results: %+v writes=%d", r, f.writes)
	}
	if _, err := os.Stat(filepath.Join(s.root, "backups", r.Backup)); err != nil {
		t.Fatal(err)
	}
}
func TestReadBackMismatch(t *testing.T) {
	f := fake()
	f.ignore = true
	s := New(t.TempDir(), f)
	r, err := s.Apply(context.Background(), []string{"git"}, true, config)
	if err != nil {
		t.Fatal(err)
	}
	if r.Results[0].Success {
		t.Fatal("false success")
	}
}
func TestPreservesBypassOnEnable(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	if _, err := s.Apply(context.Background(), []string{"windows"}, true, config); err != nil {
		t.Fatal(err)
	}
	if f.values["windows"]["ProxyOverride"].Items[0] != "*.intranet;localhost" {
		t.Fatal("bypass overwritten")
	}
}
func TestRestoreAndPreRestoreBackup(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	initial := s.capture(context.Background())
	r, err := s.Apply(context.Background(), []string{"windows", "git"}, true, config)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := s.Restore(context.Background(), r.Backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range restored.Results {
		if !result.Success {
			t.Fatalf("restore failed: %+v", result)
		}
	}
	after := s.capture(context.Background())
	if !reflect.DeepEqual(initial.Scopes, after.Scopes) {
		t.Fatal("restore mismatch")
	}
	var beforeRestore Snapshot
	if err := readJSON(filepath.Join(s.root, "backups", restored.Backup), &beforeRestore); err != nil {
		t.Fatal(err)
	}
	if !beforeRestore.Scopes[2].Values["http.proxy"].Exists {
		t.Fatal("restore did not back up current state")
	}
}
func TestRestoreRejectsTraversalAndUnknownVersion(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	for _, id := range []string{"../a.json", `..\a.json`, `C:\a.json`, ""} {
		if _, err := s.Restore(context.Background(), id); err == nil {
			t.Fatalf("accepted %s", id)
		}
	}
	if err := atomicJSON(filepath.Join(s.root, "backups", "old.json"), map[string]any{"SchemaVersion": 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(context.Background(), "old.json"); err == nil {
		t.Fatal("legacy snapshot silently restored")
	}
	if f.writes != 0 {
		t.Fatal("invalid snapshot wrote data")
	}
}
func TestRestoreFailedReadIsNotDeletion(t *testing.T) {
	f := fake()
	s := New(t.TempDir(), f)
	snap := s.capture(context.Background())
	snap.Scopes[2].Readable = false
	id, err := s.saveSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	f.values["git"]["http.proxy"] = Text("http://keep:80")
	r, err := s.Restore(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if f.values["git"]["http.proxy"].Items[0] != "http://keep:80" {
		t.Fatal("unknown state erased")
	}
	if r.Results[len(r.Results)-1].Success {
		t.Fatal("skip not reported")
	}
}
func TestSettingsPersistence(t *testing.T) {
	s := New(t.TempDir(), fake())
	if err := s.SaveSettings(config); err != nil {
		t.Fatal(err)
	}
	got, err := s.settings()
	if err != nil || got != config {
		t.Fatal(got, err)
	}
	path := filepath.Join(s.root, "studio_settings.json")
	os.WriteFile(path, []byte("broken"), 0600)
	if _, err := s.settings(); err == nil {
		t.Fatal("corrupt settings ignored")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "broken" {
		t.Fatal("corrupt file overwritten")
	}
}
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

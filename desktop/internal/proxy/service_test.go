package proxy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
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

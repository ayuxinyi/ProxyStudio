package proxy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type testSystem struct {
	mu       sync.Mutex
	services []NetworkService
	values   map[string]Value
	written  []string
	writeErr error
}

func systemFixture() *testSystem {
	return &testSystem{services: []NetworkService{{ID: "wifi-id", Name: "Wi-Fi", Enabled: true}, {ID: "ethernet-id", Name: "Ethernet", Enabled: true}}, values: map[string]Value{"wifi-id": Text("original-wifi"), "ethernet-id": Text("original-ethernet")}}
}
func (f *testSystem) Services(context.Context) ([]NetworkService, error) { return f.services, nil }
func (f *testSystem) Read(_ context.Context, id string) (Value, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[id]
	if !ok {
		return Value{}, errors.New("service missing")
	}
	return v, nil
}
func (f *testSystem) Prepare(v Value, on bool, cfg Settings) (Value, error) {
	if on {
		return Text("enabled:" + cfg.HTTP), nil
	}
	return Text("disabled"), nil
}
func (f *testSystem) Status(v Value) (bool, string, error) {
	if !v.Exists || len(v.Items) != 1 {
		return false, "", errors.New("bad configuration")
	}
	return strings.HasPrefix(v.Items[0], "enabled:"), "手动代理状态", nil
}
func (f *testSystem) Equal(a, b Value) bool { return sameValue(a, b) }
func (f *testSystem) Write(_ context.Context, id string, before, after Value) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	if !sameValue(f.values[id], before) {
		return errors.New("configuration changed")
	}
	f.written = append(f.written, id)
	f.values[id] = after
	return nil
}

func TestMacDashboardAndServiceSelection(t *testing.T) {
	system := systemFixture()
	s := NewMac(t.TempDir(), system, fake())
	d, err := s.Dashboard(context.Background())
	if err != nil || d.Settings.NetworkService != "wifi-id" || len(d.NetworkServices) != 2 || len(d.Scopes) != 3 {
		t.Fatal(d, err)
	}
	if len(system.written) != 0 {
		t.Fatal("dashboard wrote native settings")
	}
	cfg := config
	cfg.NetworkService = "ethernet-id"
	if err := s.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	d, err = s.Dashboard(context.Background())
	if err != nil || d.Settings.NetworkService != "ethernet-id" {
		t.Fatal(d, err)
	}
	cfg.NetworkService = "removed-id"
	if err := s.SaveSettings(cfg); err == nil {
		t.Fatal("saved missing service")
	}
}

func TestMacRestoreUsesSnapshotService(t *testing.T) {
	system := systemFixture()
	s := NewMac(t.TempDir(), system, fake())
	cfg := config
	cfg.NetworkService = "wifi-id"
	r, err := s.Apply(context.Background(), []string{"system"}, true, cfg)
	if err != nil || len(r.Results) != 1 || !r.Results[0].Success {
		t.Fatal(r, err)
	}
	var snapshot Snapshot
	if err := readJSON(filepath.Join(s.root, "backups", r.Backup), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Version != 4 || snapshot.Platform != "darwin" || snapshot.NetworkService != "wifi-id" || snapshot.NetworkServiceName != "Wi-Fi" {
		t.Fatal(snapshot)
	}
	cfg.NetworkService = "ethernet-id"
	if err := s.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	restored, err := s.Restore(context.Background(), r.Backup)
	if err != nil || len(restored.Results) != 1 {
		t.Fatal(restored, err)
	}
	for _, result := range restored.Results {
		if !result.Success {
			t.Fatal(result)
		}
	}
	if system.values["wifi-id"].Items[0] != "original-wifi" || system.values["ethernet-id"].Items[0] != "original-ethernet" {
		t.Fatal("restored wrong service")
	}
	if len(system.written) != 2 || system.written[1] != "wifi-id" {
		t.Fatal(system.written)
	}
}

func TestMacBackupFailureAndAuthorizationDenial(t *testing.T) {
	system := systemFixture()
	s := NewMac(t.TempDir(), system, fake())
	s.backup = func(Snapshot) (string, error) { return "", errors.New("disk full") }
	if _, err := s.Apply(context.Background(), []string{"system"}, true, config); err == nil || len(system.written) != 0 {
		t.Fatal("write after backup failure", err)
	}
	s.backup = s.saveSnapshot
	system.writeErr = errors.New("authorization denied")
	r, err := s.Apply(context.Background(), []string{"system", "git"}, true, config)
	if err != nil || len(r.Results) != 2 || r.Results[0].Success || !r.Results[1].Success || r.Backup == "" {
		t.Fatal(r, err)
	}
}

func TestMacRejectsForeignAndMissingServiceSnapshots(t *testing.T) {
	system := systemFixture()
	s := NewMac(t.TempDir(), system, fake())
	windows := New(s.root, fake())
	r, err := windows.Apply(context.Background(), []string{"git"}, true, config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(context.Background(), r.Backup); err == nil {
		t.Fatal("restored windows snapshot")
	}
	r, err = s.Apply(context.Background(), []string{"system"}, true, config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windows.Restore(context.Background(), r.Backup); err == nil {
		t.Fatal("restored mac snapshot on windows")
	}
	entries, err := s.ListSnapshots()
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	for _, entry := range entries {
		if entry.Platform == "windows" && entry.Compatible {
			t.Fatal("foreign backup marked compatible")
		}
	}
	system.services = system.services[1:]
	n := len(system.written)
	if _, err := s.Restore(context.Background(), r.Backup); err == nil || n != len(system.written) {
		t.Fatal("missing service restore wrote data", err)
	}
}

func TestMacRejectsUnsupportedScopesBeforeBackup(t *testing.T) {
	s := NewMac(t.TempDir(), systemFixture(), fake())
	s.backup = func(Snapshot) (string, error) { t.Fatal("invalid request backed up"); return "", nil }
	for _, ids := range [][]string{{"windows"}, {"environment"}, {"system", "system"}, {}} {
		if _, err := s.Apply(context.Background(), ids, true, config); err == nil {
			t.Fatal(ids)
		}
	}
}

func TestEnvironmentKeepsExistingBypass(t *testing.T) {
	f := fake()
	f.values["environment"]["NO_PROXY"] = Text(".corp,10.0.0.0/8")
	s := New(t.TempDir(), f)
	for _, on := range []bool{true, false} {
		if _, err := s.Apply(context.Background(), []string{"environment"}, on, config); err != nil {
			t.Fatal(err)
		}
		if f.values["environment"]["NO_PROXY"].Items[0] != ".corp,10.0.0.0/8" {
			t.Fatal("bypass overwritten")
		}
	}
}

func TestMacUndoOnlyTouchesRequestedScope(t *testing.T) {
	system := systemFixture()
	tools := fake()
	s := NewMac(t.TempDir(), system, tools)
	r, err := s.Apply(context.Background(), []string{"git"}, true, config)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot Snapshot
	if err := readJSON(filepath.Join(s.root, "backups", r.Backup), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Scopes) != 1 || snapshot.Scopes[0].ID != "git" || snapshot.NetworkService != "" {
		t.Fatal("backup contains untouched scopes")
	}
	tools.values["npm"]["proxy"] = Text("http://changed-elsewhere:80")
	if _, err := s.Restore(context.Background(), r.Backup); err != nil {
		t.Fatal(err)
	}
	if len(system.written) != 0 || tools.values["npm"]["proxy"].Items[0] != "http://changed-elsewhere:80" {
		t.Fatal("undo changed an unrelated scope")
	}
}

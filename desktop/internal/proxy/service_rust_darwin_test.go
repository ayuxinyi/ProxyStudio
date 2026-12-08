package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Synthetic system storage plus real Git/npm in an isolated HOME. No call in
// this suite constructs DarwinSystem or writes actual network preferences.
func isolatedServiceEnvironment(t *testing.T) (string, string, string) {
	t.Helper()
	if os.Getenv("PROXYSTUDIO_RUST_SERVICE") == "" {
		t.Skip("set PROXYSTUDIO_RUST_SERVICE to proxy-service-check")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configs, data := filepath.Join(root, "configs"), filepath.Join(root, "data")
	for _, dir := range []string{configs, filepath.Join(configs, "home"), filepath.Join(configs, "xdg")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "NPM_CONFIG_") || strings.HasPrefix(strings.ToUpper(key), "GIT_CONFIG_") {
			t.Setenv(key, "")
		}
	}
	for key, value := range map[string]string{
		"PROXYSTUDIO_TEST_ROOT": root,
		"HOME":                  filepath.Join(configs, "home"), "XDG_CONFIG_HOME": filepath.Join(configs, "xdg"),
		"GIT_CONFIG_GLOBAL": filepath.Join(configs, "gitconfig"), "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_PARAMETERS": "",
		"NPM_CONFIG_USERCONFIG": filepath.Join(configs, "npmrc"), "NPM_CONFIG_GLOBALCONFIG": filepath.Join(configs, "npm-global"),
		"NPM_CONFIG_CACHE": filepath.Join(root, "cache"), "NPM_CONFIG_LOGS_MAX": "0", "NPM_CONFIG_UPDATE_NOTIFIER": "false",
		"NPM_CONFIG_PROXY": "http://ignored-environment:9999", "NODE_OPTIONS": "", "NODE_PATH": "",
	} {
		t.Setenv(key, value)
	}
	t.Chdir(root)
	return root, configs, data
}

func runRustService(t *testing.T, data string, requests []map[string]any) []map[string]any {
	t.Helper()
	return runRustServiceWithin(t, data, requests, 90*time.Second)
}

func runRustServiceWithin(t *testing.T, data string, requests []map[string]any, timeout time.Duration) []map[string]any {
	t.Helper()
	var input bytes.Buffer
	for _, request := range requests {
		if err := json.NewEncoder(&input).Encode(request); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("PROXYSTUDIO_RUST_SERVICE"), data)
	cmd.Stdin, cmd.WaitDelay = &input, time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("Rust service: %v (context: %v): %s", err, ctx.Err(), stderr.String())
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	var replies []map[string]any
	for range requests {
		var reply map[string]any
		if err := decoder.Decode(&reply); err != nil {
			t.Fatal(err, string(output))
		}
		replies = append(replies, reply)
	}
	if decoder.More() {
		t.Fatal("extra Rust service response")
	}
	return replies
}

type serviceComparisonSystem struct {
	*testSystem
	attempts         int
	conflict, ignore bool
}

func (f *serviceComparisonSystem) Write(ctx context.Context, id string, before, after Value) error {
	f.attempts++
	if f.conflict {
		f.values[id] = Text("external-change")
		return errors.New("configuration changed")
	}
	if f.ignore {
		f.written = append(f.written, id)
		return nil
	}
	return f.testSystem.Write(ctx, id, before, after)
}

func runGoService(t *testing.T, data string, requests []map[string]any) []map[string]any {
	t.Helper()
	system := &serviceComparisonSystem{testSystem: systemFixture()}
	service := NewMac(data, system, MacCLIStore{})
	remembered := map[string]string{}
	var replies []map[string]any
	for _, request := range requests {
		var value any
		var err error
		cfg := Settings{HTTP: "127.0.0.1:7897", SOCKS: "127.0.0.1:7898", Preset: "Clash Verge"}
		if settings, ok := request["settings"]; ok {
			b, _ := json.Marshal(settings)
			if err := json.Unmarshal(b, &cfg); err != nil {
				t.Fatal(err)
			}
		}
		id, _ := request["id"].(string)
		if strings.HasPrefix(id, "$") {
			id = remembered[strings.TrimPrefix(id, "$")]
		}
		switch request["op"] {
		case "save_settings":
			err = service.SaveSettings(cfg)
		case "apply":
			ids, _ := request["ids"].([]string)
			var report Report
			report, err = service.Apply(context.Background(), ids, request["enabled"] == true, cfg)
			value = report
			if name, ok := request["remember"].(string); ok && err == nil {
				remembered[name] = report.Backup
			}
		case "restore":
			value, err = service.Restore(context.Background(), id)
		case "snapshot":
			var snapshot Snapshot
			err = readJSON(filepath.Join(data, "backups", id), &snapshot)
			value = snapshot
		case "list_snapshots":
			value, err = service.ListSnapshots()
		case "inspect":
			value = map[string]any{"values": system.values, "written": append([]string{}, system.written...), "attempts": system.attempts}
		case "fault":
			system.writeErr = nil
			if message, _ := request["error"].(string); message != "" {
				system.writeErr = errors.New(message)
			}
			system.conflict, _ = request["conflict"].(bool)
			system.ignore, _ = request["ignoreWrite"].(bool)
			if id, ok := request["removeService"].(string); ok {
				var services []NetworkService
				for _, service := range system.services {
					if service.ID != id {
						services = append(services, service)
					}
				}
				system.services = services
			}
		case "write_snapshot":
			err = atomicJSON(filepath.Join(data, "backups", id), request["snapshot"])
		default:
			t.Fatal("unsupported trace operation", request)
		}
		reply := map[string]any{"value": value}
		if err != nil {
			reply = map[string]any{"error": err.Error()}
		}
		// Freeze values now, before the next stateful operation changes them.
		b, _ := json.Marshal(reply)
		var frozen map[string]any
		if err := json.Unmarshal(b, &frozen); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, frozen)
	}
	return replies
}

func normalizeService(value any, root string, ids map[string]string) any {
	switch value := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range value {
			if key == "createdAt" || key == "updatedAt" {
				out[key] = "$TIME"
			} else {
				out[key] = normalizeService(item, root, ids)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = normalizeService(item, root, ids)
		}
		return out
	case []map[string]any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = normalizeService(item, root, ids)
		}
		return out
	case string:
		if id, ok := ids[value]; ok {
			return id
		}
		return strings.ReplaceAll(value, root, "$ROOT")
	default:
		return value
	}
}

func serviceTrace(t *testing.T, rust bool, fixture string, requests []map[string]any) any {
	t.Helper()
	root, configs, data := isolatedServiceEnvironment(t)
	var externalSnapshotPath string
	var externalSnapshotBefore []byte
	var configBefore map[string]string
	switch fixture {
	case "symlink-snapshot":
		target := filepath.Join(configs, "gitconfig")
		writeReadOnlyFixture(t, target, []byte("[http]\nproxy = original\n[user]\nname = preserve\n"))
		outside := filepath.Join(root, "external-snapshot.json")
		snapshot := Snapshot{
			Version: 4, Platform: "darwin", CreatedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
			Scopes: []ScopeState{{
				ID: "git", Readable: true, Target: target,
				Values: map[string]Value{"http.proxy": Text("http://external.invalid:80")},
			}},
		}
		if err := atomicJSON(outside, snapshot); err != nil {
			t.Fatal(err)
		}
		externalSnapshotPath = outside
		snapshotBytes, err := os.ReadFile(outside)
		if err != nil {
			t.Fatal(err)
		}
		externalSnapshotBefore = snapshotBytes
		if err := os.MkdirAll(filepath.Join(data, "backups"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(data, "backups", "linked.json")); err != nil {
			t.Fatal(err)
		}
		configBefore = configTree(t, configs)
	case "raw":
		writeReadOnlyFixture(t, filepath.Join(configs, "git-target"), []byte("[http]\nproxy = \"first\\nline\"\nproxy =\n[https]\nproxy = third\n[user]\nname = preserve\n"))
		if err := os.Chmod(filepath.Join(configs, "git-target"), 0640); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("git-target", os.Getenv("GIT_CONFIG_GLOBAL")); err != nil {
			t.Fatal(err)
		}
		writeReadOnlyFixture(t, os.Getenv("NPM_CONFIG_USERCONFIG"), []byte("proxy=${UNCHANGED_PROXY}\nhttps-proxy=\nregistry=https://registry.example.invalid\n"))
	case "last-npm-field":
		writeReadOnlyFixture(t, os.Getenv("NPM_CONFIG_USERCONFIG"), []byte("proxy=http://old:80\n"))
	}
	// Template targets are populated from the backend-selected isolated path.
	encoded, _ := json.Marshal(requests)
	encoded = bytes.ReplaceAll(encoded, []byte("$GIT_TARGET"), []byte(filepath.Join(configs, "gitconfig")))
	var expanded []map[string]any
	if err := json.Unmarshal(encoded, &expanded); err != nil {
		t.Fatal(err)
	}
	// Go's runner takes a typed list, while the JSON transport uses arrays.
	for _, request := range expanded {
		if values, ok := request["ids"].([]any); ok {
			ids := []string{}
			for _, id := range values {
				ids = append(ids, id.(string))
			}
			request["ids"] = ids
		}
	}
	run := runGoService
	if rust {
		run = runRustService
	}
	replies := run(t, data, expanded)
	if externalSnapshotPath != "" {
		if after, err := os.ReadFile(externalSnapshotPath); err != nil || !bytes.Equal(after, externalSnapshotBefore) {
			t.Fatal("external snapshot target was changed", err)
		}
		if target, err := os.Readlink(filepath.Join(data, "backups", "linked.json")); err != nil || target != externalSnapshotPath {
			t.Fatal("snapshot symlink was changed", err)
		}
		if !reflect.DeepEqual(configTree(t, configs), configBefore) {
			t.Fatal("symlink snapshot changed CLI configuration")
		}
	}
	ids := map[string]string{}
	for _, reply := range replies {
		if value, ok := reply["value"].(map[string]any); ok {
			if id, ok := value["backup"].(string); ok && id != "" {
				ids[id] = fmt.Sprintf("$BACKUP_%d", len(ids))
			}
		}
	}
	files := map[string]any{}
	for absolute, state := range configTree(t, configs) {
		files[strings.TrimPrefix(absolute, root)] = strings.ReplaceAll(state, root, "$ROOT")
	}
	backups := map[string]any{}
	for id, name := range ids {
		var snapshot any
		if err := readJSON(filepath.Join(data, "backups", id), &snapshot); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(data, "backups", id))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatal("backup is not private", info.Mode())
		}
		backups[name] = normalizeService(snapshot, root, ids)
	}
	return normalizeService(map[string]any{"replies": replies, "files": files, "backups": backups}, root, ids)
}

func TestRustServiceRejectsSymlinkSnapshotsLikeGo(t *testing.T) {
	requests := []map[string]any{{"op": "restore", "id": "linked.json"}, {"op": "list_snapshots"}, {"op": "inspect"}}
	want := serviceTrace(t, false, "symlink-snapshot", requests)
	got := serviceTrace(t, true, "symlink-snapshot", requests)
	for label, trace := range map[string]any{"Go": want, "Rust": got} {
		replies := trace.(map[string]any)["replies"].([]any)
		restore := replies[0].(map[string]any)
		if _, rejected := restore["error"]; !rejected {
			t.Fatalf("%s followed and restored the symlink snapshot: %+v", label, restore)
		}
		for _, snapshot := range replies[1].(map[string]any)["value"].([]any) {
			if snapshot.(map[string]any)["id"] == "linked.json" {
				t.Fatalf("%s listed a symlink snapshot: %+v", label, snapshot)
			}
		}
		if replies[2].(map[string]any)["value"].(map[string]any)["attempts"] != float64(0) {
			t.Fatalf("%s reached the synthetic system writer", label)
		}
		// Preserve the existing implementation-specific rejection text while
		// comparing every other observable state across both implementations.
		restore["error"] = "$REJECTED"
	}
	if !reflect.DeepEqual(got, want) {
		before, _ := json.MarshalIndent(want, "", "  ")
		after, _ := json.MarshalIndent(got, "", "  ")
		t.Fatalf("symlink snapshot contract differs\nGo: %s\nRust: %s", before, after)
	}
}

func TestRustServiceDifferential(t *testing.T) {
	cfg := map[string]any{"http": "localhost:7897", "socks": "", "preset": "fixture", "networkService": "wifi-id"}
	apply := func(ids []string, enabled bool, remember string) map[string]any {
		return map[string]any{"op": "apply", "ids": ids, "enabled": enabled, "settings": cfg, "remember": remember}
	}
	base := map[string]any{"version": 4, "platform": "darwin", "createdAt": "2026-12-06T00:00:00Z", "scopes": []any{map[string]any{"id": "git", "target": "$GIT_TARGET", "readable": true, "values": map[string]any{"http.proxy": Text("partial")}}}}
	for _, tc := range []struct {
		name, fixture string
		requests      []map[string]any
	}{
		{"roundtrip-raw-scope-service", "raw", []map[string]any{
			{"op": "save_settings", "settings": cfg}, apply([]string{"system", "git", "npm"}, true, "all"), {"op": "snapshot", "id": "$all"},
			apply([]string{"git"}, false, "git"), {"op": "snapshot", "id": "$git"}, apply([]string{"npm"}, false, "npm"),
			{"op": "restore", "id": "$git"}, {"op": "save_settings", "settings": map[string]any{"http": "localhost:80", "socks": "", "networkService": "ethernet-id"}},
			{"op": "restore", "id": "$all"}, {"op": "inspect"}, {"op": "list_snapshots"},
		}},
		{"missing-files-disable-restore", "", []map[string]any{apply([]string{"git", "npm"}, true, "on"), apply([]string{"git", "npm"}, false, "off"), {"op": "restore", "id": "$off"}, {"op": "restore", "id": "$on"}, {"op": "inspect"}}},
		{"npm-last-field", "last-npm-field", []map[string]any{apply([]string{"npm"}, false, "off"), {"op": "restore", "id": "$off"}}},
		{"denied-partial-success", "", []map[string]any{{"op": "fault", "error": "authorization denied"}, apply([]string{"system", "git"}, true, "denied"), {"op": "snapshot", "id": "$denied"}, {"op": "inspect"}}},
		{"external-system-conflict", "", []map[string]any{{"op": "fault", "conflict": true}, apply([]string{"system"}, true, "conflict"), {"op": "inspect"}}},
		{"system-readback-mismatch", "", []map[string]any{{"op": "fault", "ignoreWrite": true}, apply([]string{"system"}, true, "mismatch"), {"op": "inspect"}}},
		{"partial-field-restore", "", []map[string]any{apply([]string{"git"}, true, "on"), {"op": "write_snapshot", "id": "partial.json", "snapshot": base}, {"op": "restore", "id": "partial.json"}}},
		{"invalid-requests-no-backups", "", []map[string]any{apply([]string{}, true, ""), apply([]string{"git", "git"}, true, ""), apply([]string{"unknown"}, false, ""), {"op": "restore", "id": "../bad.json"}, {"op": "list_snapshots"}, {"op": "inspect"}}},
		{"removed-snapshot-service", "", []map[string]any{apply([]string{"system"}, true, "system"), {"op": "fault", "removeService": "wifi-id"}, {"op": "restore", "id": "$system"}, {"op": "inspect"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want, got any
			t.Run("Go", func(t *testing.T) { want = serviceTrace(t, false, tc.fixture, tc.requests) })
			t.Run("Rust", func(t *testing.T) { got = serviceTrace(t, true, tc.fixture, tc.requests) })
			if !reflect.DeepEqual(got, want) {
				a, _ := json.MarshalIndent(want, "", "  ")
				b, _ := json.MarshalIndent(got, "", "  ")
				t.Fatalf("service differential mismatch\nGo: %s\nRust: %s", a, b)
			}
		})
	}
}

func TestRustServiceCrossRestoresGoV4Snapshots(t *testing.T) {
	_, configs, goData := isolatedServiceEnvironment(t)
	writeReadOnlyFixture(t, os.Getenv("GIT_CONFIG_GLOBAL"), []byte("[http]\nproxy = original\nproxy =\n"))
	writeReadOnlyFixture(t, os.Getenv("NPM_CONFIG_USERCONFIG"), []byte("proxy=${UNCHANGED_PROXY}\nregistry=https://registry.example.invalid\n"))
	system := systemFixture()
	service := NewMac(goData, system, MacCLIStore{})
	cfg := Settings{HTTP: "localhost:7897", SOCKS: "", NetworkService: "wifi-id"}
	goReport, err := service.Apply(context.Background(), []string{"system", "git", "npm"}, true, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range goReport.Results {
		if !result.Success {
			t.Fatal(result)
		}
	}
	var goSnapshot Snapshot
	if err := readJSON(filepath.Join(goData, "backups", goReport.Backup), &goSnapshot); err != nil {
		t.Fatal(err)
	}
	rustData := filepath.Join(filepath.Dir(goData), "rust-data")
	if err := atomicJSON(filepath.Join(rustData, "backups", "go-v4.json"), goSnapshot); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(cfg)
	var wire map[string]any
	_ = json.Unmarshal(encoded, &wire)
	replies := runRustService(t, rustData, []map[string]any{
		{"op": "restore", "id": "go-v4.json"},
		{"op": "apply", "ids": []string{"system", "git", "npm"}, "enabled": true, "settings": wire, "remember": "rust"},
		{"op": "snapshot", "id": "$rust"},
	})
	for _, reply := range replies[:2] {
		if reply["error"] != nil {
			t.Fatal(reply)
		}
		for _, result := range reply["value"].(map[string]any)["results"].([]any) {
			if result.(map[string]any)["success"] != true {
				t.Fatal(result)
			}
		}
	}
	b, _ := json.Marshal(replies[2]["value"])
	var rustSnapshot Snapshot
	if err := json.Unmarshal(b, &rustSnapshot); err != nil {
		t.Fatal(err)
	}
	goSnapshot.CreatedAt, rustSnapshot.CreatedAt = time.Time{}, time.Time{}
	if !reflect.DeepEqual(goSnapshot, rustSnapshot) {
		t.Fatal("cross-language v4 snapshot content differs", goSnapshot, rustSnapshot)
	}
	if err := atomicJSON(filepath.Join(goData, "backups", "rust-v4.json"), rustSnapshot); err != nil {
		t.Fatal(err)
	}
	report, err := service.Restore(context.Background(), "rust-v4.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range report.Results {
		if !result.Success {
			t.Fatal(result)
		}
	}
	values, err := (MacCLIStore{}).Read(context.Background(), "git")
	if err != nil || !reflect.DeepEqual(values["http.proxy"].Items, []string{"original", ""}) {
		t.Fatal(values, err)
	}
	values, err = (MacCLIStore{}).Read(context.Background(), "npm")
	if err != nil || !reflect.DeepEqual(values["proxy"].Items, []string{"${UNCHANGED_PROXY}"}) {
		t.Fatal(values, err)
	}
	if !sameValue(system.values["wifi-id"], Text("original-wifi")) {
		t.Fatal("Go restored wrong system value")
	}
	if _, err := os.Stat(filepath.Join(configs, "npmrc.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("transaction lock leaked", err)
	}
}

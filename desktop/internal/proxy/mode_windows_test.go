package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoModeEvidence(t *testing.T) {
	cases := []struct {
		name, path, product string
		libs                []string
		nodes               []ProcessNode
		want                string
		reliable            bool
	}{
		{"unknown", "tool.exe", "", nil, nil, "Env", false},
		{"name alone", "chrome.exe", "", nil, nil, "Env", false},
		{"browser product", "chrome.exe", "Google Chrome", nil, nil, "Chromium", true},
		{"webview import", "tool.exe", "", []string{"WEBVIEW2LOADER.DLL"}, nil, "WebView2", true},
		{"webview child", "tool.exe", "", nil, []ProcessNode{{PID: 10, Path: "tool.exe", Birth: "10"}, {PID: 11, ParentPID: 10, Path: "msedgewebview2.exe", Birth: "11"}}, "WebView2", true},
		{"unrelated webview", "tool.exe", "", nil, []ProcessNode{{PID: 10, Path: "tool.exe", Birth: "10"}, {PID: 11, ParentPID: 50, Path: "msedgewebview2.exe", Birth: "11"}}, "Env", false},
		{"reused parent", "tool.exe", "", nil, []ProcessNode{{PID: 10, Path: "tool.exe", Birth: "20"}, {PID: 11, ParentPID: 10, Path: "msedgewebview2.exe", Birth: "11"}}, "Env", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := classifyMode(c.path, c.product, c.libs, c.nodes)
			if d.Mode != c.want || d.Reliable != c.reliable || d.Reason == "" {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func TestElectronDetection(t *testing.T) {
	flat := t.TempDir() // ChatGPT / Cursor / Antigravity: resources\app.asar beside the exe
	os.MkdirAll(filepath.Join(flat, "resources"), 0o755)
	os.WriteFile(filepath.Join(flat, "resources", "app.asar"), []byte("x"), 0o644)
	nested := t.TempDir() // VS Code: <exe dir>\<hash>\resources\app\package.json
	os.MkdirAll(filepath.Join(nested, "69047191fc", "resources", "app"), 0o755)
	os.WriteFile(filepath.Join(nested, "69047191fc", "resources", "app", "package.json"), []byte("{}"), 0o644)
	plain := t.TempDir()
	for dir, want := range map[string]string{flat: "Electron", nested: "Electron", plain: "Env"} {
		if d := classifyMode(filepath.Join(dir, "app.exe"), "", nil, nil); d.Mode != want {
			t.Errorf("%s: got %+v, want %s", dir, d, want)
		}
	}
	// A real browser keeps its own mode even though it is Chromium-based.
	if d := classifyMode(filepath.Join(flat, "chrome.exe"), "Google Chrome", nil, nil); d.Mode != "Chromium" {
		t.Errorf("chrome: %+v", d)
	}
}

func TestLaunchEnvironmentCoversEverything(t *testing.T) {
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	env, err := launchEnvironment("Electron", config)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	for _, want := range []string{"HTTP_PROXY=http://" + config.HTTP, "NODE_USE_ENV_PROXY=1", "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--proxy-server=http://" + config.HTTP} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s", want)
		}
	}
	// An inherited conflicting WebView2 flag blocks only WebView2 apps.
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--no-proxy-server")
	if _, err := launchEnvironment("Electron", config); err != nil {
		t.Errorf("electron launch should not fail: %v", err)
	}
	if _, err := launchEnvironment("WebView2", config); err == nil {
		t.Error("webview2 launch should report the conflict")
	}
	if !usesProxyArgument("Electron") || !usesProxyArgument("Chromium") || usesProxyArgument("Env") || usesProxyArgument("WebView2") {
		t.Error("proxy argument selection")
	}
}

func TestReadOnlyModeProbe(t *testing.T) {
	path := os.Getenv("PROXY_MODE_PROBE_PATH")
	if path == "" {
		t.Skip("optional read-only real-program probe")
	}
	d, err := DetectMode(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("mode=%s reliable=%v reason=%s", d.Mode, d.Reliable, d.Reason)
}

func TestManualModeAndAutoFingerprint(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app := ManagedApp{Path: path, Mode: "Env", ModeHint: &ModeDecision{Mode: "WebView2", Reliable: true, Fingerprint: fileFingerprint(path)}}
	d, err := resolveMode(app)
	if err != nil || d.Mode != "Env" {
		t.Fatal("manual selection overridden", d, err)
	}
	app.Mode = "Auto"
	d, err = resolveMode(app)
	if err != nil || d.Mode != "WebView2" {
		t.Fatal("same-file evidence lost", d, err)
	}
	app.ModeHint.Fingerprint = "old file"
	d, err = resolveMode(app)
	if err != nil || d.Mode != "Env" {
		t.Fatal("stale file evidence reused", d, err)
	}
}

func TestAutoSavePreservesTrustedEvidence(t *testing.T) {
	path, _ := os.Executable()
	a := NewApps(t.TempDir())
	defer a.Close()
	id, err := a.Save(ManagedApp{Name: "Test", Path: path, Mode: "Auto", ModeHint: &ModeDecision{Mode: "Chromium", Reliable: true}})
	if err != nil {
		t.Fatal(err)
	}
	apps, err := a.load()
	if err != nil || apps[0].Mode != "Auto" || apps[0].ModeHint.Mode != "Env" {
		t.Fatal("client hint trusted", apps, err)
	}
	apps[0].ModeHint = &ModeDecision{Mode: "WebView2", Reliable: true, Reason: "test", Fingerprint: fileFingerprint(path)}
	if err := atomicJSON(a.root+"/managed_apps.json", apps); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Save(ManagedApp{ID: id, Name: "Renamed", Path: path, Mode: "Auto"}); err != nil {
		t.Fatal(err)
	}
	apps, _ = a.load()
	if apps[0].ModeHint.Mode != "WebView2" {
		t.Fatal("rename discarded same-file evidence")
	}
}

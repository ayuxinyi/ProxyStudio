package proxy

import (
	"os"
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

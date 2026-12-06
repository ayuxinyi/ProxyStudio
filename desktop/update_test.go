//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v3.6.0", "3.5.0", true},
		{"3.5.1", "3.5.0", true},
		{"3.10.0", "3.9.9", true},
		{"3.5", "3.5.0", false},
		{"3.5.0", "3.5.0", false},
		{"3.4.9", "3.5.0", false},
		{"v3.6.0-beta", "3.5.0", true},
		{"3.6.0", "dev", false},
		{"garbage", "3.5.0", false},
	}
	for _, c := range cases {
		if got := newer(c.latest, c.current); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestSumFor(t *testing.T) {
	h := "ad359c4476c04be8759836ab0551cf988740b27345cb42c17356ad8859291b19"
	sums := h + "  ProxyStudio-v3.5.0.exe\r\n" + "0000  other.exe\n"
	if got := sumFor(sums, "ProxyStudio-v3.5.0.exe"); got != h {
		t.Fatalf("got %q", got)
	}
	if got := sumFor(sums, "missing.exe"); got != "" {
		t.Fatalf("missing file matched %q", got)
	}
}

func TestDownloadRequiresChecksumBeforeNetwork(t *testing.T) {
	app := &App{}
	tmp := filepath.Join(t.TempDir(), "update.exe")
	if err := app.download(context.Background(), &UpdateInfo{asset: "http://127.0.0.1/should-not-fetch"}, tmp); err == nil {
		t.Fatal("download accepted missing checksum")
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("unverified artifact created")
	}
}

func TestAssetPattern(t *testing.T) {
	for name, want := range map[string]bool{"ProxyStudio-v3.6.0.exe": true, "proxystudio-v3.6.exe": true, "SHA256SUMS.txt": false, "ProxyStudio-v3.6.0.exe.zip": false} {
		if assetPattern.MatchString(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

func TestCleanNotes(t *testing.T) {
	got := cleanNotes("![shot](x.png)\r\n\r\n## 更新\r\n- 托盘\r\n<details>\r\n")
	if got != "## 更新\n- 托盘" {
		t.Fatalf("got %q", got)
	}
}

func TestSwapExe(t *testing.T) {
	dir := t.TempDir()
	exe, tmp, old := filepath.Join(dir, "a.exe"), filepath.Join(dir, "a.exe.new"), filepath.Join(dir, "a.exe.old")
	os.WriteFile(exe, []byte("v1"), 0o644)
	os.WriteFile(tmp, []byte("v2"), 0o644)
	os.WriteFile(old, []byte("stale"), 0o644)
	if err := swapExe(exe, tmp, old); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "v2" {
		t.Fatalf("exe = %q", b)
	}
	if b, _ := os.ReadFile(old); string(b) != "v1" {
		t.Fatalf("old = %q", b)
	}
	// Missing new file: the original must be restored.
	if err := swapExe(exe, filepath.Join(dir, "missing"), old); err == nil {
		t.Fatal("expected error")
	}
	if b, _ := os.ReadFile(exe); string(b) != "v2" {
		t.Fatalf("exe not restored: %q", b)
	}
}

func TestPassThroughArgs(t *testing.T) {
	saved := os.Args
	defer func() { os.Args = saved }()
	os.Args = []string{"x", "--wait-pid", "12", "--data-dir", "D:\\d", "-wait-pid=3"}
	got := passThroughArgs()
	if len(got) != 2 || got[0] != "--data-dir" || got[1] != "D:\\d" {
		t.Fatalf("got %v", got)
	}
}

func TestPrefsDefaultsAndPersist(t *testing.T) {
	dir := t.TempDir()
	p := loadPrefs(dir)
	if v := p.get(); !v.CloseToTray || !v.AutoUpdate || v.TrayHintShown {
		t.Fatalf("defaults: %+v", v)
	}
	if err := p.update(func(v *Prefs) { v.CloseToTray = false }); err != nil {
		t.Fatal(err)
	}
	if v := loadPrefs(dir).get(); v.CloseToTray || !v.AutoUpdate {
		t.Fatalf("reloaded: %+v", v)
	}
	os.WriteFile(filepath.Join(dir, "ui_prefs.json"), []byte("{broken"), 0o644)
	if v := loadPrefs(dir).get(); !v.CloseToTray {
		t.Fatalf("broken file should keep defaults: %+v", v)
	}
}

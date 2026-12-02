package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"proxystudio/internal/proxy"
)

// Live checks touch the network and the notification area; run with PROXYSTUDIO_LIVE=1.
func TestLiveCheckUpdate(t *testing.T) {
	if os.Getenv("PROXYSTUDIO_LIVE") == "" {
		t.Skip("set PROXYSTUDIO_LIVE=1")
	}
	old := version
	version = "3.0.0"
	defer func() { version = old }()
	a := &App{ctx: context.Background(), service: proxy.New(t.TempDir(), proxy.WindowsStore{})}
	info, err := a.CheckUpdate()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("latest=%s available=%v size=%d asset=%s sums=%v", info.Latest, info.Available, info.Size, info.assetName, info.sums != "")
	if !info.Available || info.asset == "" || info.sums == "" {
		t.Fatalf("expected an update with asset and checksum: %+v", info)
	}
}

func TestLiveDownloadVerifies(t *testing.T) {
	if os.Getenv("PROXYSTUDIO_LIVE") == "" {
		t.Skip("set PROXYSTUDIO_LIVE=1")
	}
	old := version
	version = "3.0.0"
	defer func() { version = old }()
	a := &App{ctx: context.Background(), service: proxy.New(t.TempDir(), proxy.WindowsStore{})}
	info, err := a.CheckUpdate()
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "new.exe")
	if err = a.download(context.Background(), &info, dest); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(dest)
	t.Logf("downloaded %d bytes, checksum ok", st.Size())
	// Tampered checksum must be rejected.
	bad := info
	bad.sums = "https://raw.githubusercontent.com/xxll569/ProxyStudio/main/LICENSE"
	if err = a.download(context.Background(), &bad, dest+"2"); err == nil {
		t.Fatal("download without matching checksum should fail")
	}
}

func TestLiveTray(t *testing.T) {
	if os.Getenv("PROXYSTUDIO_LIVE") == "" {
		t.Skip("set PROXYSTUDIO_LIVE=1")
	}
	tr := &Tray{OnShow: func() {}, OnToggle: func() {}, OnQuit: func() {}}
	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	if tr.icon == 0 {
		t.Error("icon resource 3 was not loaded")
	}
	tr.SetProxyOn(true)
	time.Sleep(800 * time.Millisecond)
	tr.Close()
	time.Sleep(200 * time.Millisecond)
}

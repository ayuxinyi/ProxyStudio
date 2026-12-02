package proxy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExistingProcessPathDetection(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ids, err := existingProcesses(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if int(id) == os.Getpid() {
			return
		}
	}
	t.Fatal("current process not found by executable path")
}

func TestWebViewEnvironmentIsScoped(t *testing.T) {
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--disable-features=Example")
	env, err := webviewEnvironment(config)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, v := range env {
		if strings.HasPrefix(v, "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=") {
			found++
			if !strings.Contains(v, "--disable-features=Example --proxy-server=http://"+config.HTTP) {
				t.Fatal(v)
			}
		}
	}
	if found != 1 || os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") != "--disable-features=Example" {
		t.Fatal("parent environment modified or duplicate key")
	}
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--no-proxy-server")
	if _, err := webviewEnvironment(config); err == nil {
		t.Fatal("conflicting inherited flag accepted")
	}
}

// An Electron-looking app saved as Auto (and a legacy "Env" entry) must get both the
// --proxy-server argument and the proxy / Node environment.
func TestElectronLaunchGetsEverything(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "electron probe.exe")
	build := exec.Command("go", "build", "-ldflags=-H=windowsgui", "-o", fixture, "./testdata/launchprobe")
	build.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v %s", err, output)
	}
	os.MkdirAll(filepath.Join(dir, "resources"), 0o755)
	os.WriteFile(filepath.Join(dir, "resources", "app.asar"), []byte("x"), 0o644)
	for _, mode := range []string{"Auto", "Env"} {
		t.Run(mode, func(t *testing.T) {
			a := NewApps(t.TempDir())
			defer a.Close()
			output := filepath.Join(t.TempDir(), "proxy.txt")
			id, err := a.Save(ManagedApp{Name: "Electron probe", Path: fixture, Mode: mode, Arguments: syscall.EscapeArg(output) + " electron"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.Start(id, config); err != nil {
				t.Fatal(err)
			}
			args, _ := os.ReadFile(output + ".args")
			node, _ := os.ReadFile(output + ".node")
			httpProxy, _ := os.ReadFile(output)
			if string(args) != "--proxy-server=http://"+config.HTTP || string(node) != "1" || string(httpProxy) != "http://"+config.HTTP {
				t.Fatalf("args=%q node=%q http=%q", args, node, httpProxy)
			}
			time.Sleep(2500 * time.Millisecond) // let the probe exit before the temp dir is removed
		})
	}
}

func TestLaunchLifecycle(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "launch probe.exe")
	build := exec.Command("go", "build", "-ldflags=-H=windowsgui", "-o", fixture, "./testdata/launchprobe")
	build.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v %s", err, output)
	}
	for _, mode := range []string{"fail", "exit", "stay", "existing"} {
		t.Run(mode, func(t *testing.T) {
			a := NewApps(t.TempDir())
			output := filepath.Join(t.TempDir(), "proxy.txt")
			id, err := a.Save(ManagedApp{Name: "Probe", Path: fixture, Mode: "Env", Arguments: syscall.EscapeArg(output) + " " + mode})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "existing" {
				a.findExisting = func(string) ([]uint32, error) { return []uint32{123}, nil }
				if _, err := a.Start(id, config); err == nil || !strings.Contains(err.Error(), "123") {
					t.Fatal("existing instance not explained", err)
				}
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatal("should not have created a second process")
				}
				return
			}
			pid, err := a.Start(id, config)
			switch mode {
			case "fail":
				if err == nil || !strings.Contains(err.Error(), "launch-probe-failure") {
					t.Fatal("stderr/early failure lost", err)
				}
			case "exit":
				if err == nil || !strings.Contains(err.Error(), "启动进程已退出") {
					t.Fatal("early clean exit claimed success", err)
				}
			case "stay":
				if err != nil || pid == 0 {
					t.Fatal("live GUI process failed", pid, err)
				}
				listed, listErr := a.List()
				if listErr != nil || len(listed) != 1 || listed[0].Launch == nil || listed[0].Launch.Settings != config || listed[0].Launch.Mode != "Env" || listed[0].Launch.StartedAt.IsZero() {
					t.Fatalf("missing launch configuration: %+v %v", listed, listErr)
				}
				listed[0].Launch.Settings.HTTP = "127.0.0.1:9999"
				if _, err := a.Save(listed[0]); err != nil {
					t.Fatal(err)
				}
				stored, err := a.load()
				if err != nil || stored[0].Launch != nil {
					t.Fatal("runtime state persisted", err)
				}
				again, err := a.List()
				if err != nil || again[0].Launch == nil || again[0].Launch.Settings != config {
					t.Fatal("saved settings changed launch snapshot", err)
				}
			}
			data, err := os.ReadFile(output)
			if err != nil || string(data) != "http://127.0.0.1:7897" {
				t.Fatal("proxy not injected", string(data), err)
			}
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				apps, _ := a.List()
				if apps[0].PID == 0 {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("exited process retained in list")
		})
	}
	t.Run("observed traffic lifecycle", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("observed")) }))
		defer upstream.Close()
		a := NewApps(t.TempDir())
		defer a.Close()
		output := filepath.Join(t.TempDir(), "observed.txt")
		id, err := a.Save(ManagedApp{Name: "Observed probe", Path: fixture, Mode: "WebView2", Monitor: true, Arguments: syscall.EscapeArg(output) + " observe"})
		if err != nil {
			t.Fatal(err)
		}
		settings := Settings{HTTP: strings.TrimPrefix(upstream.URL, "http://"), SOCKS: "127.0.0.1:1"}
		if _, err = a.Start(id, settings); err != nil {
			t.Fatal(err)
		}
		apps, err := a.List()
		if err != nil || apps[0].Launch == nil || apps[0].Launch.Upstream == nil || *apps[0].Launch.Upstream != settings || apps[0].Launch.Settings.SOCKS != "" {
			t.Fatal("observation launch metadata invalid", err)
		}
		webview, _ := os.ReadFile(output + ".webview")
		allproxy, _ := os.ReadFile(output + ".allproxy")
		if !strings.Contains(string(webview), "--proxy-server=http://"+apps[0].Launch.Settings.HTTP) || string(allproxy) != "http://"+apps[0].Launch.Settings.HTTP {
			t.Fatal("WebView2/ALL_PROXY not routed to relay")
		}
		data, err := os.ReadFile(output + ".result")
		if err != nil || string(data) != "observed" {
			t.Fatal("application request did not traverse relay", err)
		}
		s := a.Traffic()
		if len(s) != 1 || s[0].Requests != 1 || s[0].Download <= 8 {
			t.Fatalf("missing application traffic: %+v", s)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if !a.Traffic()[0].Open {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("relay remained open after application exit")
	})
}

func TestConsoleGetsInteractiveHandles(t *testing.T) {
	a := NewApps(t.TempDir())
	output := filepath.Join(t.TempDir(), "console.txt")
	code := "[IO.File]::WriteAllText('" + strings.ReplaceAll(output, "'", "''") + "', [Console]::IsInputRedirected.ToString() + ',' + [Console]::IsOutputRedirected.ToString() + ',' + $env:HTTP_PROXY)"
	id, err := a.Save(ManagedApp{Name: "Console probe", Path: "powershell.exe", Mode: "Env", Arguments: "-NoProfile -Command " + syscall.EscapeArg(code)})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = a.Start(id, config)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(output)
		if err == nil {
			if string(data) != "False,False,http://127.0.0.1:7897" {
				t.Fatalf("invalid console handles or proxy: %s", data)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("console probe did not produce output")
}

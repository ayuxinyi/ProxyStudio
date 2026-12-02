package main

import (
	"context"
	"embed"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"proxystudio/internal/proxy"
)

//go:embed all:frontend/dist
var assets embed.FS

type App struct {
	ctx     context.Context
	service *proxy.Service
	apps    *proxy.Apps
}

func (a *App) startup(ctx context.Context)                { a.ctx = ctx }
func (a *App) Dashboard() (proxy.Dashboard, error)        { return a.service.Dashboard(a.ctx) }
func (a *App) SaveSettings(settings proxy.Settings) error { return a.service.SaveSettings(settings) }
func (a *App) Apply(ids []string, enabled bool, settings proxy.Settings) (proxy.Report, error) {
	return a.service.Apply(a.ctx, ids, enabled, settings)
}
func (a *App) ListSnapshots() ([]proxy.SnapshotInfo, error) { return a.service.ListSnapshots() }
func (a *App) Restore(id string) (proxy.Report, error)      { return a.service.Restore(a.ctx, id) }
func (a *App) ListApps() ([]proxy.ManagedApp, error)        { return a.apps.List() }
func (a *App) TestHTTPProxy(settings proxy.Settings) (proxy.ProbeResult, error) {
	return proxy.TestHTTPProxy(a.ctx, settings)
}
func (a *App) DetectProxy() (proxy.DetectResult, error) { return proxy.DetectProxy(a.ctx) }
func (a *App) SaveApp(app proxy.ManagedApp) (string, error) { return a.apps.Save(app) }
func (a *App) DeleteApp(id string) error                    { return a.apps.Delete(id) }
func (a *App) StartApp(id string, settings proxy.Settings) (int, error) {
	if err := a.apps.CheckLaunch(id, settings); err != nil {
		return 0, err
	}
	return a.apps.Start(id, settings)
}
func (a *App) DetectMode(path string) (proxy.ModeDecision, error) { return a.apps.DetectMode(path) }
func (a *App) TrafficHistory(start, end string) (proxy.HistoryResult, error) {
	return a.apps.TrafficHistory(start, end)
}
func (a *App) Traffic() []proxy.TrafficSession                   { return a.apps.Traffic() }
func (a *App) ListRunningPrograms() ([]proxy.ProcessNode, error) { return proxy.ListRunningPrograms() }
func (a *App) ImportRunning(selected proxy.ProcessNode) (proxy.ManagedApp, error) {
	return a.apps.ImportRunning(a.ctx, selected)
}
func (a *App) AppTree(id string) (proxy.ProcessTree, error) { return a.apps.Tree(id) }
func (a *App) PrepareRestart(selected proxy.ProcessNode, settings proxy.Settings) (proxy.PlanPreview, error) {
	app, err := a.apps.ImportRunning(a.ctx, selected)
	if err != nil {
		return proxy.PlanPreview{}, err
	}
	if err = a.apps.CheckLaunch(app.ID, settings); err != nil {
		return proxy.PlanPreview{}, err
	}
	return a.apps.PrepareRestart(a.ctx, selected, settings)
}
func (a *App) PrepareStop(id string) (proxy.PlanPreview, error) { return a.apps.PrepareStop(id) }
func (a *App) ExecuteProcessPlan(token string, force bool) (proxy.ProcessOutcome, error) {
	return a.apps.ExecuteProcessPlan(a.ctx, token, force)
}
func (a *App) PickExecutable() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择应用程序", Filters: []runtime.FileFilter{{DisplayName: "应用程序 (*.exe)", Pattern: "*.exe"}}})
}

// Windows Wails dialogs return API tokens, not translated button captions.
func preventClose(answer string, err error) bool {
	return err != nil || answer != "Yes"
}

func main() {
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	defaultDir := filepath.Join(filepath.Dir(executable), "data")
	// Wails development runs from this module; use the existing portable data directory.
	if cwd, err := os.Getwd(); err == nil {
		if _, err = os.Stat(filepath.Join(cwd, "wails.json")); err == nil {
			defaultDir = filepath.Join(cwd, "..", "data")
		}
	}
	dataDir := flag.String("data-dir", defaultDir, "Proxy Studio data directory")
	flag.Parse()
	root, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	app := &App{service: proxy.New(root, proxy.WindowsStore{}), apps: proxy.NewApps(root)}
	err = wails.Run(&options.App{
		Title: "ProxyStudio", Width: 1080, Height: 780, MinWidth: 760, MinHeight: 600, Frameless: true,
		BackgroundColour: &options.RGBA{R: 245, G: 247, B: 250, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets}, OnStartup: app.startup, Bind: []interface{}{app},
		OnShutdown: func(context.Context) { app.apps.Close() },
		OnBeforeClose: func(ctx context.Context) bool {
			for _, session := range app.apps.Traffic() {
				if session.Open {
					answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{Type: runtime.QuestionDialog, Title: "退出会停止流量转发", Message: "观测模式应用仍可能使用本地转发端口。退出会中断这些连接，但不会结束应用。确定退出？", Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No"})
					return preventClose(answer, err)
				}
			}
			return false
		},
		Windows: &windows.Options{WebviewIsTransparent: false, WindowIsTranslucent: false},
	})
	if err != nil {
		log.Fatal(err)
	}
}

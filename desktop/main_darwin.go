package main

import (
	"context"
	"embed"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"proxystudio/internal/proxy"
)

//go:embed all:frontend/dist
var assets embed.FS

type App struct {
	ctx     context.Context
	service *proxy.Service
	prefs   *prefStore
}

func (a *App) Capabilities() Capabilities {
	return Capabilities{Platform: "darwin", Scopes: []string{"system", "git", "npm"}, Terminal: "posix"}
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }
func (a *App) showWindow() {
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}
func (a *App) GetPrefs() Prefs { return Prefs{} }
func (a *App) SetPrefs(p Prefs) error {
	// The macOS MVP has no tray or automatic updater.
	return a.prefs.update(func(v *Prefs) { v.CloseToTray, v.AutoUpdate = false, false })
}
func (a *App) Dashboard() (proxy.Dashboard, error)        { return a.service.Dashboard(a.ctx) }
func (a *App) SaveSettings(settings proxy.Settings) error { return a.service.SaveSettings(settings) }
func (a *App) Apply(ids []string, enabled bool, settings proxy.Settings) (proxy.Report, error) {
	return a.service.Apply(a.ctx, ids, enabled, settings)
}
func (a *App) ListSnapshots() ([]proxy.SnapshotInfo, error) { return a.service.ListSnapshots() }
func (a *App) Restore(id string) (proxy.Report, error)      { return a.service.Restore(a.ctx, id) }
func (a *App) TestHTTPProxy(settings proxy.Settings) (proxy.ProbeResult, error) {
	return proxy.TestHTTPProxy(a.ctx, settings)
}

func macDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ProxyStudio"), nil
}

func main() {
	defaultDir, err := macDataDir()
	if err != nil {
		log.Fatal(err)
	}
	dataDir := flag.String("data-dir", defaultDir, "ProxyStudio user data directory")
	flag.Parse()
	root, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		log.Fatal(err)
	}
	app := &App{service: proxy.NewMac(root, proxy.MacSystem{}, proxy.MacCLIStore{}), prefs: loadPrefs(root)}
	appMenu := menu.NewMenu()
	appMenu.Append(menu.AppMenu())
	appMenu.Append(menu.EditMenu())
	err = wails.Run(&options.App{
		Title: "ProxyStudio", Width: 1080, Height: 780, MinWidth: 760, MinHeight: 600,
		BackgroundColour: &options.RGBA{R: 245, G: 247, B: 250, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets}, OnStartup: app.startup, Bind: []interface{}{app},
		Menu: appMenu,
		Mac:  &mac.Options{TitleBar: mac.TitleBarDefault(), About: &mac.AboutInfo{Title: "ProxyStudio", Message: "macOS Apple Silicon MVP\n管理系统、Git 与 npm 代理"}},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "proxystudio-xxll569-3f6c2a-macos",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.showWindow() },
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

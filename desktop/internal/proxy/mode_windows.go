package proxy

import (
	"debug/pe"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ModeDecision struct {
	Mode        string `json:"mode"`
	Reason      string `json:"reason"`
	Reliable    bool   `json:"reliable"`
	Fingerprint string `json:"fingerprint"`
}

func fileFingerprint(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", strings.ToLower(path), info.Size(), info.ModTime().UnixNano())
}

// Version resources are read as data; detection never executes the selected program.
func executableProduct(path string) string {
	dll := windows.NewLazySystemDLL("version.dll")
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	size, _, _ := dll.NewProc("GetFileVersionInfoSizeW").Call(uintptr(unsafe.Pointer(p)), 0)
	if size == 0 || size > 4<<20 {
		return ""
	}
	buf := make([]byte, int(size))
	ok, _, _ := dll.NewProc("GetFileVersionInfoW").Call(uintptr(unsafe.Pointer(p)), 0, size, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return ""
	}
	query := func(key string) (unsafe.Pointer, uint32) {
		k, _ := syscall.UTF16PtrFromString(key)
		var result unsafe.Pointer
		var n uint32
		ok, _, _ := dll.NewProc("VerQueryValueW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&result)), uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			return nil, 0
		}
		return result, n
	}
	trans, n := query(`\VarFileInfo\Translation`)
	if n < 4 || trans == nil {
		return ""
	}
	lang := unsafe.Slice((*uint16)(trans), 2)
	value, n := query(fmt.Sprintf(`\StringFileInfo\%04x%04x\ProductName`, lang[0], lang[1]))
	if value == nil || n == 0 || n > 4096 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(value), int(n)))
}

func classifyMode(path, product string, imported []string, nodes []ProcessNode) ModeDecision {
	for _, root := range nodes {
		if strings.EqualFold(root.Path, path) {
			for _, child := range descendants(nodes, root) {
				if child.PID != root.PID && strings.EqualFold(filepath.Base(child.Path), "msedgewebview2.exe") {
					return ModeDecision{Mode: "WebView2", Reason: "检测到该应用的 WebView2 后代进程", Reliable: true}
				}
			}
		}
	}
	for _, lib := range imported {
		if strings.EqualFold(filepath.Base(lib), "WebView2Loader.dll") {
			return ModeDecision{Mode: "WebView2", Reason: "可执行文件导入 WebView2Loader.dll", Reliable: true}
		}
	}
	known := map[string]string{"chrome.exe": "Google Chrome", "msedge.exe": "Microsoft Edge", "brave.exe": "Brave"}
	if want := known[strings.ToLower(filepath.Base(path))]; want != "" && strings.EqualFold(product, want) {
		return ModeDecision{Mode: "Chromium", Reason: "可执行文件产品信息识别为 " + want, Reliable: true}
	}
	if electronApp(path) {
		return ModeDecision{Mode: "Electron", Reason: "检测到 Electron / Chromium 内核应用（如 ChatGPT、Cursor、Antigravity、VS Code）", Reliable: true}
	}
	return ModeDecision{Mode: "Env", Reason: "未找到可靠浏览器特征，使用环境变量；兼容性待验证"}
}

// electronApp looks for Electron's packaged resources next to the exe, or one folder down
// (VS Code keeps them in a versioned sub-folder). Only file names are checked; nothing is executed.
func electronApp(path string) bool {
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return false
	}
	has := func(d string) bool {
		for _, marker := range []string{`resources\app.asar`, `resources\app\package.json`} {
			if _, err := os.Stat(filepath.Join(d, marker)); err == nil {
				return true
			}
		}
		return false
	}
	if has(dir) {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	checked := 0
	for _, e := range entries {
		if e.IsDir() && !strings.EqualFold(e.Name(), "resources") {
			if checked++; checked > 20 {
				break
			}
			if has(filepath.Join(dir, e.Name())) {
				return true
			}
		}
	}
	return false
}

func DetectMode(path string) (ModeDecision, error) {
	resolved, err := resolveApp(path)
	if err != nil {
		return ModeDecision{}, err
	}
	nodes, _ := processSnapshot()
	libs := importedLibraries(resolved)
	d := classifyMode(resolved, executableProduct(resolved), libs, nodes)
	d.Fingerprint = fileFingerprint(resolved)
	return d, nil
}

func importedLibraries(path string) (libs []string) {
	// Malformed PE metadata is inconclusive, not a reason to crash the launcher.
	defer func() {
		if recover() != nil {
			libs = nil
		}
	}()
	f, err := pe.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// debug/pe.ImportedLibraries is currently a stub; symbols contain the DLL suffix.
	symbols, err := f.ImportedSymbols()
	if err != nil {
		return nil
	}
	for _, symbol := range symbols {
		if i := strings.LastIndex(symbol, ":"); i >= 0 {
			libs = append(libs, symbol[i+1:])
		}
	}
	return libs
}

func resolveMode(app ManagedApp) (ModeDecision, error) {
	// Older versions let users pick "Env" by hand. Env is now a subset of every launch, so an
	// Env app that is really Electron / a browser is upgraded to also receive --proxy-server.
	if app.Mode == "Env" {
		if d, err := DetectMode(app.Path); err == nil && d.Reliable && usesProxyArgument(d.Mode) {
			d.Reason = "旧配置为环境变量，自动升级：" + d.Reason
			return d, nil
		}
	}
	if app.Mode != "Auto" {
		return ModeDecision{Mode: app.Mode, Reason: "手动指定", Reliable: true}, nil
	}
	d, err := DetectMode(app.Path)
	if err != nil {
		return d, err
	}
	if !d.Reliable && app.ModeHint != nil && app.ModeHint.Reliable && app.ModeHint.Fingerprint == d.Fingerprint && d.Fingerprint != "" {
		d = *app.ModeHint
		d.Reason = "相同程序文件的检测记录：" + d.Reason
	}
	return d, nil
}

func (a *Apps) DetectMode(path string) (ModeDecision, error) {
	resolved, err := resolveApp(path)
	if err != nil {
		return ModeDecision{}, err
	}
	a.mu.Lock()
	apps, err := a.load()
	a.mu.Unlock()
	if err != nil {
		return ModeDecision{}, err
	}
	app := ManagedApp{Path: resolved, Mode: "Auto"}
	for _, saved := range apps {
		p, e := resolveApp(saved.Path)
		if e == nil && strings.EqualFold(p, resolved) {
			app.ModeHint = saved.ModeHint
			break
		}
	}
	return resolveMode(app)
}

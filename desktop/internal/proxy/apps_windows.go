package proxy

import (
	"debug/pe"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keep legacy field names so both editions can read the same application list.
type ManagedApp struct {
	ModeHint     *ModeDecision `json:"ModeHint,omitempty"`
	Monitor      bool          `json:"Monitor,omitempty"`
	ID           string        `json:"Id"`
	Name         string        `json:"Name"`
	Path         string        `json:"Path"`
	Arguments    string        `json:"Arguments"`
	Mode         string        `json:"Mode"`
	PID          int           `json:"PID,omitempty"`
	ProcessCount int           `json:"ProcessCount,omitempty"`
	Launch       *LaunchInfo   `json:"Launch,omitempty"`
}
type LaunchInfo struct {
	ModeReason string    `json:"modeReason"`
	Upstream   *Settings `json:"upstream,omitempty"`
	Settings   Settings  `json:"settings"`
	Mode       string    `json:"mode"`
	StartedAt  time.Time `json:"startedAt"`
}
type Apps struct {
	ledger       *trafficLedger
	relays       map[string]*relay
	mu           sync.Mutex
	root         string
	running      map[string]*managedProcess
	findExisting func(string) ([]uint32, error)
	plans        map[string]*processPlan
}

type managedProcess struct {
	relay   *relay
	Process *os.Process
	wait    func() error
	job     windows.Handle
	launch  LaunchInfo
}

func NewApps(root string) *Apps {
	return &Apps{ledger: newTrafficLedger(root), relays: map[string]*relay{}, root: root, running: map[string]*managedProcess{}, findExisting: existingProcesses, plans: map[string]*processPlan{}}
}

// Compare executable paths, not names: unrelated programs may share a basename.
func existingProcesses(path string) ([]uint32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	ids := []uint32{}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), filepath.Base(path)) {
			continue
		}
		handle, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if openErr != nil {
			return nil, fmt.Errorf("发现同名进程 PID %d，但无法核实路径，请先检查该进程", entry.ProcessID)
		}
		buffer := make([]uint16, 32768)
		size := uint32(len(buffer))
		queryErr := windows.QueryFullProcessImageName(handle, 0, &buffer[0], &size)
		windows.CloseHandle(handle)
		if queryErr != nil {
			return nil, fmt.Errorf("无法核实同名进程 PID %d: %w", entry.ProcessID, queryErr)
		}
		if strings.EqualFold(filepath.Clean(windows.UTF16ToString(buffer[:size])), filepath.Clean(path)) {
			ids = append(ids, entry.ProcessID)
		}
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return ids, nil
}

type launchOutput struct {
	mu   sync.Mutex
	text string
}

func (w *launchOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.text += string(p)
	if len(w.text) > 4096 {
		w.text = w.text[len(w.text)-4096:]
	}
	return len(p), nil
}
func (w *launchOutput) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(w.text)
}

func consoleExecutable(path string) bool {
	f, err := pe.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
	case *pe.OptionalHeader64:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
	}
	return false
}

// A GUI parent has no console standard handles. Let Windows create all three
// handles for a new console rather than passing exec.Cmd's NUL handles.
func startConsole(path, commandLine, dir string, env []string) (*managedProcess, error) {
	application, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	command, err := windows.UTF16PtrFromString(commandLine)
	if err != nil {
		return nil, err
	}
	directory, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	if env == nil {
		env = os.Environ()
	}
	env = append([]string{}, env...)
	sort.Slice(env, func(i, j int) bool { return strings.ToUpper(env[i]) < strings.ToUpper(env[j]) })
	// Encode each entry separately, followed by the extra environment-block NUL.
	var environment []uint16
	for _, entry := range env {
		encoded, err := windows.UTF16FromString(entry)
		if err != nil {
			return nil, err
		}
		environment = append(environment, encoded...)
	}
	environment = append(environment, 0)
	if len(environment) == 1 {
		environment = append(environment, 0)
	}
	startup := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	var info windows.ProcessInformation
	if err := windows.CreateProcess(application, command, nil, nil, false, windows.CREATE_NEW_CONSOLE|windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED, &environment[0], directory, &startup, &info); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(info.Thread)
	defer windows.CloseHandle(info.Process)
	process, err := os.FindProcess(int(info.ProcessId))
	if err != nil {
		windows.TerminateProcess(info.Process, 1)
		return nil, err
	}
	job, err := attachJob(info.ProcessId)
	if err == nil {
		_, err = windows.ResumeThread(info.Thread)
	}
	if err != nil {
		process.Kill()
		process.Wait()
		if job != 0 {
			windows.CloseHandle(job)
		}
		return nil, err
	}
	return &managedProcess{Process: process, job: job, wait: func() error {
		state, err := process.Wait()
		if err != nil {
			return err
		}
		if !state.Success() {
			return &exec.ExitError{ProcessState: state}
		}
		return nil
	}}, nil
}
func (a *Apps) load() ([]ManagedApp, error) {
	apps := []ManagedApp{}
	path := filepath.Join(a.root, "managed_apps.json")
	err := readJSON(path, &apps)
	if errors.Is(err, os.ErrNotExist) {
		return []ManagedApp{}, nil
	}
	if err != nil {
		var one ManagedApp
		if readJSON(path, &one) == nil && one.ID != "" {
			apps = append(apps, one)
		} else {
			return nil, fmt.Errorf("应用配置损坏，原文件未覆盖: %w", err)
		}
	}
	seen := map[string]bool{}
	for _, app := range apps {
		if app.ID == "" || app.Path == "" || !validMode(app.Mode) || seen[app.ID] {
			return nil, errors.New("应用配置字段无效或 ID 重复")
		}
		seen[app.ID] = true
	}
	if apps == nil {
		return nil, errors.New("应用配置不是数组")
	}
	return apps, nil
}
func (a *Apps) List() ([]ManagedApp, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	apps, err := a.load()
	if err != nil {
		return nil, err
	}
	for i := range apps {
		apps[i].PID = 0
		apps[i].ProcessCount = 0
		apps[i].Launch = nil
		if cmd := a.running[apps[i].ID]; cmd != nil {
			nodes, err := jobMembers(cmd.job)
			if err != nil {
				return nil, err
			}
			apps[i].ProcessCount = len(nodes)
			if len(nodes) > 0 {
				apps[i].PID = int(nodes[0].PID)
				info := cmd.launch
				if info.Upstream != nil {
					v := *info.Upstream
					info.Upstream = &v
				}
				apps[i].Launch = &info
			}
		}
	}
	return apps, nil
}
func resolveApp(path string) (string, error) {
	// Expand Windows %NAME% references without executing a shell.
	parts := strings.Split(path, "%")
	for i := 1; i < len(parts); i += 2 {
		if value, ok := os.LookupEnv(parts[i]); ok {
			parts[i] = value
		} else {
			parts[i] = "%" + parts[i] + "%"
		}
	}
	path = strings.Join(parts, "")
	resolved, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("找不到可执行文件: %s", path)
	}
	if !strings.EqualFold(filepath.Ext(resolved), ".exe") {
		return "", errors.New("仅支持 .exe 程序")
	}
	return filepath.Abs(resolved)
}
func (a *Apps) Save(app ManagedApp) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(app.Name) == "" {
		return "", errors.New("请输入应用名称")
	}
	if !validMode(app.Mode) {
		return "", errors.New("启动模式无效")
	}
	resolved, err := resolveApp(app.Path)
	if err != nil {
		return "", err
	}
	app.Path = resolved
	app.ModeHint = nil
	if app.Mode == "Auto" {
		d, e := DetectMode(resolved)
		if e != nil {
			return "", e
		}
		app.ModeHint = &d
	}
	app.PID = 0
	app.ProcessCount = 0
	app.Launch = nil
	apps, err := a.load()
	if err != nil {
		return "", err
	}
	for i, existing := range apps {
		existingPath, _ := resolveApp(existing.Path)
		if existing.ID == app.ID || strings.EqualFold(existingPath, resolved) {
			app.ID = existing.ID
			if app.Mode == "Auto" && app.ModeHint != nil && !app.ModeHint.Reliable && existing.ModeHint != nil && existing.ModeHint.Reliable && existing.ModeHint.Fingerprint == app.ModeHint.Fingerprint {
				app.ModeHint = existing.ModeHint
			}
			apps[i] = app
			return app.ID, atomicJSON(filepath.Join(a.root, "managed_apps.json"), apps)
		}
	}
	app.ID = "app_" + randomID()
	apps = append(apps, app)
	return app.ID, atomicJSON(filepath.Join(a.root, "managed_apps.json"), apps)
}
func (a *Apps) Delete(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running[id] != nil {
		return errors.New("请先结束本工具启动的应用，再移除配置")
	}
	apps, err := a.load()
	if err != nil {
		return err
	}
	remaining := []ManagedApp{}
	for _, app := range apps {
		if app.ID != id {
			app.PID = 0
			app.ProcessCount = 0
			remaining = append(remaining, app)
		}
	}
	return atomicJSON(filepath.Join(a.root, "managed_apps.json"), remaining)
}
func validMode(mode string) bool {
	switch mode {
	case "Auto", "Env", "Chromium", "WebView2", "Electron":
		return true
	}
	return false
}

// proxyEnvironment covers command-line tools (HTTP_PROXY...) and Node.js 24+ children
// (NODE_USE_ENV_PROXY), which otherwise ignore both the system proxy and these variables.
func proxyEnvironment(settings Settings) []string {
	env := []string{}
	bypass := "localhost,127.0.0.1,::1"
	for _, entry := range os.Environ() {
		key := strings.SplitN(entry, "=", 2)[0]
		if strings.EqualFold(key, "NO_PROXY") {
			_, bypass, _ = strings.Cut(entry, "=")
		}
		switch strings.ToUpper(key) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "NODE_USE_ENV_PROXY":
			continue
		}
		env = append(env, entry)
	}
	all := "http://" + settings.HTTP
	if settings.SOCKS != "" {
		all = "socks5://" + settings.SOCKS
	}
	return append(env, "HTTP_PROXY=http://"+settings.HTTP, "HTTPS_PROXY=http://"+settings.HTTP, "ALL_PROXY="+all, "NO_PROXY="+bypass, "NODE_USE_ENV_PROXY=1")
}

// launchEnvironment injects everything that is harmless for programs that ignore it:
// proxy variables, the Node switch, and the WebView2 proxy argument for embedded web views.
// A conflicting inherited WebView2 argument is an error only for apps detected as WebView2.
func launchEnvironment(mode string, settings Settings) ([]string, error) {
	env, err := webviewEnvironment(settings)
	if err == nil {
		return env, nil
	}
	if mode == "WebView2" {
		return nil, err
	}
	return proxyEnvironment(settings), nil
}

// usesProxyArgument: Chromium browsers and Electron apps read --proxy-server, not HTTP_PROXY.
func usesProxyArgument(mode string) bool { return mode == "Chromium" || mode == "Electron" }

func webviewEnvironment(settings Settings) ([]string, error) {
	const key = "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"
	extra := os.Getenv(key)
	for _, flag := range []string{"--proxy-", "--no-proxy-server"} {
		if strings.Contains(strings.ToLower(extra), flag) {
			return nil, errors.New("当前进程已继承 WebView2 代理参数，存在冲突。请移除继承参数后重新打开管理器")
		}
	}
	env := []string{}
	for _, entry := range proxyEnvironment(settings) {
		if !strings.EqualFold(strings.SplitN(entry, "=", 2)[0], key) {
			env = append(env, entry)
		}
	}
	return append(env, key+"="+strings.TrimSpace(extra+" --proxy-server=http://"+settings.HTTP)), nil
}
func (a *Apps) Start(id string, settings Settings) (int, error) {
	a.mu.Lock()
	locked := true
	defer func() {
		if locked {
			a.mu.Unlock()
		}
	}()
	if err := validateSettings(settings); err != nil {
		return 0, err
	}
	if tracked := a.running[id]; tracked != nil {
		nodes, err := jobMembers(tracked.job)
		if err != nil {
			return 0, err
		}
		if len(nodes) > 0 {
			return 0, errors.New("该应用或其子进程已由本工具启动，请勿重复启动")
		}
		windows.CloseHandle(tracked.job)
		if tracked.relay != nil {
			tracked.relay.close()
		}
		delete(a.running, id)
	}
	apps, err := a.load()
	if err != nil {
		return 0, err
	}
	var selected *ManagedApp
	for i := range apps {
		if apps[i].ID == id {
			selected = &apps[i]
			break
		}
	}
	if selected == nil {
		return 0, errors.New("未找到应用")
	}
	path, err := resolveApp(selected.Path)
	if err != nil {
		return 0, err
	}
	ids, err := a.findExisting(path)
	if err != nil {
		return 0, err
	}
	if len(ids) > 0 && !consoleExecutable(path) {
		return 0, fmt.Errorf("%s 已在运行（PID %v）。无法把新的代理环境注入已有进程；请保存工作并自行完全退出该应用，再点击启动。本工具未结束任何已有进程", selected.Name, ids)
	}
	decision, err := resolveMode(*selected)
	if err != nil {
		return 0, err
	}
	selected.Mode = decision.Mode
	originalSettings := settings
	var observing *relay
	relayAccepted := false
	if selected.Monitor {
		if len(a.relays) >= 64 && a.relays[id] == nil {
			return 0, errors.New("本次会话已达 64 个观测应用，请重开管理器后再试")
		}
		if old := a.relays[id]; old != nil {
			old.close()
		}
		observing, err = newRelayWithLedger(id, selected.Name, settings.HTTP, a.ledger)
		if err != nil {
			return 0, err
		}
		settings.HTTP = observing.state.Endpoint
		settings.SOCKS = ""
		defer func() {
			if !relayAccepted {
				observing.close()
			}
		}()
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	commandLine := syscall.EscapeArg(path) + " " + selected.Arguments
	if usesProxyArgument(selected.Mode) {
		commandLine += " " + syscall.EscapeArg("--proxy-server=http://"+settings.HTTP)
	}
	if cmd.Env, err = launchEnvironment(selected.Mode, settings); err != nil {
		return 0, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: commandLine, CreationFlags: windows.CREATE_SUSPENDED}
	output := &launchOutput{}
	var tracked *managedProcess
	if consoleExecutable(path) {
		tracked, err = startConsole(path, commandLine, cmd.Dir, cmd.Env)
	} else {
		cmd.Stdout, cmd.Stderr = output, output
		cmd.WaitDelay = time.Second
		err = cmd.Start()
		if err == nil {
			var job windows.Handle
			job, err = attachJob(uint32(cmd.Process.Pid))
			if err == nil {
				err = resumePrimaryThread(uint32(cmd.Process.Pid))
			}
			if err != nil {
				cmd.Process.Kill()
				cmd.Wait()
				if job != 0 {
					windows.CloseHandle(job)
				}
			} else {
				tracked = &managedProcess{Process: cmd.Process, wait: cmd.Wait, job: job}
			}
		}
	}
	if err != nil {
		return 0, err
	}
	tracked.launch = LaunchInfo{Settings: settings, Mode: selected.Mode, ModeReason: decision.Reason, StartedAt: time.Now()}
	if observing != nil {
		tracked.relay = observing
		tracked.launch.Upstream = &originalSettings
		a.relays[id] = observing
		relayAccepted = true
	}
	a.running[id] = tracked
	done := make(chan error, 1)
	go func() {
		err := tracked.wait()
		done <- err
		// A launcher may exit while descendants remain alive. Keep its job until empty.
		for {
			a.mu.Lock()
			if a.running[id] != tracked {
				a.mu.Unlock()
				return
			}
			nodes, queryErr := jobMembers(tracked.job)
			if queryErr == nil && len(nodes) == 0 {
				delete(a.running, id)
				if tracked.relay != nil {
					tracked.relay.close()
				}
				windows.CloseHandle(tracked.job)
				a.mu.Unlock()
				return
			}
			a.mu.Unlock()
			time.Sleep(500 * time.Millisecond)
		}
	}()
	a.mu.Unlock()
	locked = false
	select {
	case err := <-done:
		a.mu.Lock()
		if a.running[id] == tracked {
			if nodes, e := jobMembers(tracked.job); e == nil && len(nodes) > 0 {
				a.mu.Unlock()
				return int(nodes[0].PID), nil
			}
		}
		a.mu.Unlock()
		if err != nil {
			return 0, fmt.Errorf("%s 启动后立即退出（%v）。%s", selected.Name, err, output.String())
		}
		return 0, fmt.Errorf("%s 的启动进程已退出，可能转交给已有实例或子进程；尚不能确认代理生效。%s", selected.Name, output.String())
	case <-time.After(1200 * time.Millisecond):
		return tracked.Process.Pid, nil
	}
}

func (a *Apps) Tree(id string) (ProcessTree, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tracked := a.running[id]
	if tracked == nil {
		return ProcessTree{Nodes: []ProcessNode{}, Note: "本次会话没有跟踪到此应用的活动进程"}, nil
	}
	nodes, err := jobMembers(tracked.job)
	return ProcessTree{Nodes: nodes, Tracked: true, Note: "通过 Windows Job 跟踪后代，按父 PID 展示；环境变量继承不代表强制流量代理"}, err
}
func (a *Apps) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.relays {
		r.close()
	}
	a.ledger.close()
	for id, p := range a.running {
		windows.CloseHandle(p.job)
		delete(a.running, id)
	}
}

package proxy

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type PlanPreview struct {
	Token     string        `json:"token"`
	Action    string        `json:"action"`
	Name      string        `json:"name"`
	Nodes     []ProcessNode `json:"nodes"`
	ExpiresAt time.Time     `json:"expiresAt"`
}
type ProcessOutcome struct {
	Message    string       `json:"message"`
	PID        int          `json:"pid"`
	NeedsForce bool         `json:"needsForce"`
	Next       *PlanPreview `json:"next,omitempty"`
}
type processPlan struct {
	preview      PlanPreview
	app          ManagedApp
	settings     Settings
	forceAllowed bool
}

var processActions sync.Mutex

func validatedSelection(selected ProcessNode) (ProcessNode, error) {
	if _, err := verifiedHandleAndClose(selected); err != nil {
		return ProcessNode{}, err
	}
	current, err := processIdentity(selected.PID)
	if err != nil {
		return ProcessNode{}, err
	}
	if !sameProcess(current, selected) {
		return ProcessNode{}, errors.New("所选进程已变化，请重新选择")
	}
	return current, nil
}
func verifiedHandleAndClose(node ProcessNode) (bool, error) {
	h, err := verifiedHandle(node, 0)
	if err != nil {
		return false, err
	}
	windows.CloseHandle(h)
	return true, nil
}

func (a *Apps) ImportRunning(ctx context.Context, selected ProcessNode) (ManagedApp, error) {
	current, err := validatedSelection(selected)
	if err != nil {
		return ManagedApp{}, err
	}
	a.mu.Lock()
	apps, err := a.load()
	a.mu.Unlock()
	if err != nil {
		return ManagedApp{}, err
	}
	for _, app := range apps {
		path, _ := resolveApp(app.Path)
		if strings.EqualFold(path, current.Path) {
			return app, nil
		}
	}
	// Read command line without executing any part of it. PID is formatted as an integer.
	script := fmt.Sprintf("[Console]::OutputEncoding=[Text.UTF8Encoding]::new(); $ErrorActionPreference='Stop'; $p=Get-CimInstance Win32_Process -Filter 'ProcessId=%d'; if (!$p.CommandLine) { throw 'Cannot read original command line' }; [Console]::Write($p.CommandLine)", current.PID)
	r, err := run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return ManagedApp{}, fmt.Errorf("无法读取原启动参数，请改用手动添加，未关闭任何进程: %w", err)
	}
	if _, err = validatedSelection(selected); err != nil {
		return ManagedApp{}, err
	}
	argv, err := windows.DecomposeCommandLine(r.Output)
	if err != nil || len(argv) == 0 {
		return ManagedApp{}, errors.New("无法解析原启动参数，未关闭任何进程")
	}
	mode := "Auto"
	// ComposeCommandLine treats its first argument as an executable, so quote each tail argument separately.
	args := []string{}
	for _, arg := range argv[1:] {
		args = append(args, windows.EscapeArg(arg))
	}
	app := ManagedApp{Name: current.Name, Path: current.Path, Arguments: strings.Join(args, " "), Mode: mode}
	id, err := a.Save(app)
	if err != nil {
		return ManagedApp{}, err
	}
	app.ID = id
	a.mu.Lock()
	saved, loadErr := a.load()
	a.mu.Unlock()
	if loadErr != nil {
		return ManagedApp{}, loadErr
	}
	for _, item := range saved {
		if item.ID == id {
			return item, nil
		}
	}
	return app, nil
}
func (a *Apps) registerPlan(action string, app ManagedApp, settings Settings, nodes []ProcessNode, force bool) (PlanPreview, error) {
	if len(nodes) == 0 {
		return PlanPreview{}, errors.New("进程已退出，请刷新")
	}
	for _, node := range nodes {
		if _, err := verifiedHandleAndClose(node); err != nil {
			return PlanPreview{}, err
		}
	}
	p := PlanPreview{Token: randomID(), Action: action, Name: app.Name, Nodes: nodes, ExpiresAt: time.Now().Add(2 * time.Minute)}
	a.mu.Lock()
	defer a.mu.Unlock()
	for key, plan := range a.plans {
		if time.Now().After(plan.preview.ExpiresAt) {
			delete(a.plans, key)
		}
	}
	if len(a.plans) > 64 {
		return PlanPreview{}, errors.New("待确认操作过多，请稍后重试")
	}
	a.plans[p.Token] = &processPlan{preview: p, app: app, settings: settings, forceAllowed: force}
	return p, nil
}
func (a *Apps) PrepareRestart(ctx context.Context, selected ProcessNode, settings Settings) (PlanPreview, error) {
	if err := validateSettings(settings); err != nil {
		return PlanPreview{}, err
	}
	app, err := a.ImportRunning(ctx, selected)
	if err != nil {
		return PlanPreview{}, err
	}
	if _, err = resolveApp(app.Path); err != nil {
		return PlanPreview{}, err
	}
	all, err := processSnapshot()
	if err != nil {
		return PlanPreview{}, err
	}
	nodes := descendants(all, selected)
	return a.registerPlan("restart", app, settings, nodes, false)
}
func (a *Apps) PrepareStop(id string) (PlanPreview, error) {
	tree, err := a.Tree(id)
	if err != nil {
		return PlanPreview{}, err
	}
	a.mu.Lock()
	apps, err := a.load()
	a.mu.Unlock()
	if err != nil {
		return PlanPreview{}, err
	}
	for _, app := range apps {
		if app.ID == id {
			return a.registerPlan("stop", app, Settings{}, tree.Nodes, false)
		}
	}
	return PlanPreview{}, errors.New("应用不存在")
}

func remainingNodes(nodes []ProcessNode) ([]ProcessNode, error) {
	all, err := processSnapshot()
	if err != nil {
		return nil, err
	}
	result := []ProcessNode{}
	seen := map[uint32]bool{}
	for _, root := range nodes {
		for _, node := range descendants(all, root) {
			if !seen[node.PID] {
				result = append(result, node)
				seen[node.PID] = true
			}
		}
	}
	return forest(result), nil
}
func sameTargets(current, approved []ProcessNode) bool {
	for _, node := range current {
		found := false
		for _, old := range approved {
			if sameProcess(node, old) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (a *Apps) appUnchanged(plan *processPlan) error {
	if err := validateSettings(plan.settings); err != nil {
		return err
	}
	a.mu.Lock()
	apps, err := a.load()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	for _, app := range apps {
		if app.ID != plan.app.ID {
			continue
		}
		app.PID = 0
		app.ProcessCount = 0
		expected := plan.app
		expected.PID = 0
		expected.ProcessCount = 0
		if !reflect.DeepEqual(app, expected) {
			return errors.New("应用配置已变更，请重新预览；未继续结束进程")
		}
		_, err := resolveApp(app.Path)
		return err
	}
	return errors.New("应用配置已删除")
}
func (a *Apps) ExecuteProcessPlan(ctx context.Context, token string, force bool) (ProcessOutcome, error) {
	processActions.Lock()
	defer processActions.Unlock()
	a.mu.Lock()
	plan := a.plans[token]
	delete(a.plans, token)
	a.mu.Unlock()
	if plan == nil || time.Now().After(plan.preview.ExpiresAt) {
		return ProcessOutcome{}, errors.New("确认已过期或已使用，请重新预览进程树")
	}
	if force && !plan.forceAllowed {
		return ProcessOutcome{}, errors.New("必须先尝试正常关闭，再单独确认强制结束")
	}
	if err := ctx.Err(); err != nil {
		return ProcessOutcome{}, err
	}
	if plan.preview.Action == "restart" {
		if err := a.appUnchanged(plan); err != nil {
			return ProcessOutcome{}, err
		}
	}
	current, err := remainingNodes(plan.preview.Nodes)
	if plan.preview.Action == "stop" {
		var tree ProcessTree
		tree, err = a.Tree(plan.app.ID)
		current = tree.Nodes
	}
	if err != nil {
		return ProcessOutcome{}, err
	}
	if !sameTargets(current, plan.preview.Nodes) {
		return ProcessOutcome{}, errors.New("进程树新增了进程，请重新预览并确认，未执行结束操作")
	}
	// Open and validate all targets first; retained handles cannot be redirected by PID reuse.
	handles := map[uint32]windows.Handle{}
	defer func() {
		for _, h := range handles {
			windows.CloseHandle(h)
		}
	}()
	access := uint32(windows.SYNCHRONIZE)
	if force {
		access |= windows.PROCESS_TERMINATE
	}
	for _, node := range current {
		h, e := verifiedHandle(node, access)
		if e != nil {
			return ProcessOutcome{}, e
		}
		handles[node.PID] = h
	}
	if force {
		for i := len(current) - 1; i >= 0; i-- {
			if err := windows.TerminateProcess(handles[current[i].PID], 1); err != nil {
				return ProcessOutcome{}, fmt.Errorf("部分进程可能已结束，PID %d 失败: %w", current[i].PID, err)
			}
		}
	} else {
		visible := visibleWindows()
		for _, node := range current {
			for _, hwnd := range visible[node.PID] {
				var pid uint32
				windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
				if pid != node.PID {
					continue
				}
				postMessage.Call(hwnd, 0x0010, 0, 0)
			}
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		allDone := true
		for _, h := range handles {
			state, e := windows.WaitForSingleObject(h, 0)
			if e != nil || state != windows.WAIT_OBJECT_0 {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		select {
		case <-ctx.Done():
			return ProcessOutcome{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	remaining, err := remainingNodes(current)
	if plan.preview.Action == "stop" {
		var tree ProcessTree
		tree, err = a.Tree(plan.app.ID)
		remaining = tree.Nodes
	}
	if err != nil {
		return ProcessOutcome{}, err
	}
	for pid, h := range handles {
		state, e := windows.WaitForSingleObject(h, 0)
		if e != nil {
			return ProcessOutcome{}, e
		}
		if state == windows.WAIT_OBJECT_0 {
			continue
		}
		found := false
		for _, node := range remaining {
			if node.PID == pid {
				found = true
				break
			}
		}
		if !found {
			return ProcessOutcome{}, fmt.Errorf("PID %d 仍存活但暂时无法读取，已停止重启，请刷新", pid)
		}
	}
	if len(remaining) > 0 {
		next, err := a.registerPlan(plan.preview.Action, plan.app, plan.settings, remaining, true)
		if err != nil {
			return ProcessOutcome{}, err
		}
		return ProcessOutcome{NeedsForce: true, Next: &next, Message: "仍有进程未退出。请先处理应用的保存提示；确认后可强制结束清单中的剩余进程。"}, nil
	}
	// Release an empty job now so restart does not wait for the monitor's next tick.
	a.mu.Lock()
	if p := a.running[plan.app.ID]; p != nil {
		if nodes, e := jobMembers(p.job); e == nil && len(nodes) == 0 {
			windows.CloseHandle(p.job)
			if p.relay != nil {
				p.relay.close()
			}
			delete(a.running, plan.app.ID)
		}
	}
	a.mu.Unlock()
	if plan.preview.Action == "stop" {
		return ProcessOutcome{Message: "清单内进程已结束"}, nil
	}
	if err := a.appUnchanged(plan); err != nil {
		return ProcessOutcome{}, fmt.Errorf("旧进程已关闭，但未重新启动: %w", err)
	}
	pid, err := a.Start(plan.app.ID, plan.settings)
	if err != nil {
		return ProcessOutcome{}, fmt.Errorf("旧进程已关闭，但重新启动未完成: %w", err)
	}
	return ProcessOutcome{PID: pid, Message: "已携带代理配置重启，后代进程由 Windows Job 跟踪；实际网络效果仍取决于应用支持"}, nil
}

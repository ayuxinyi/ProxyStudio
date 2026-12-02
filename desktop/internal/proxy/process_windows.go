package proxy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ProcessNode struct {
	PID       uint32 `json:"pid"`
	ParentPID uint32 `json:"parentPid"`
	Birth     string `json:"birth"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Depth     int    `json:"depth"`
}
type ProcessTree struct {
	Nodes   []ProcessNode `json:"nodes"`
	Tracked bool          `json:"tracked"`
	Note    string        `json:"note"`
}

func identityFromHandle(handle windows.Handle, pid uint32) (ProcessNode, error) {
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return ProcessNode{}, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return ProcessNode{}, err
	}
	if code != 259 {
		return ProcessNode{}, windows.ERROR_NOT_FOUND
	}
	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(handle, 0, &buffer[0], &size); err != nil {
		return ProcessNode{}, err
	}
	path := windows.UTF16ToString(buffer[:size])
	return ProcessNode{PID: pid, Birth: strconv.FormatUint(uint64(created.HighDateTime)<<32|uint64(created.LowDateTime), 10), Path: path, Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))}, nil
}
func processIdentity(pid uint32) (ProcessNode, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ProcessNode{}, err
	}
	defer windows.CloseHandle(handle)
	return identityFromHandle(handle, pid)
}
func sameProcess(a, b ProcessNode) bool {
	return a.PID == b.PID && a.Birth != "" && a.Birth == b.Birth && strings.EqualFold(filepath.Clean(a.Path), filepath.Clean(b.Path))
}
func bornAfter(child, parent ProcessNode) bool {
	c, e1 := strconv.ParseUint(child.Birth, 10, 64)
	p, e2 := strconv.ParseUint(parent.Birth, 10, 64)
	return e1 == nil && e2 == nil && c >= p
}

var user32 = windows.NewLazySystemDLL("user32.dll")
var enumWindows = user32.NewProc("EnumWindows")
var isWindowVisible = user32.NewProc("IsWindowVisible")
var getWindowText = user32.NewProc("GetWindowTextW")
var postMessage = user32.NewProc("PostMessageW")
var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
var visibleMu sync.Mutex
var visibleResult map[uint32][]uintptr

// Go callback thunks are never freed; allocate one for the lifetime of the application.
var visibleCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	visible, _, _ := isWindowVisible.Call(hwnd)
	if visible == 0 {
		return 1
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	if pid != 0 {
		visibleResult[pid] = append(visibleResult[pid], hwnd)
	}
	return 1
})

func visibleWindows() map[uint32][]uintptr {
	visibleMu.Lock()
	defer visibleMu.Unlock()
	visibleResult = map[uint32][]uintptr{}
	enumWindows.Call(visibleCallback, 0)
	result := visibleResult
	visibleResult = nil
	return result
}
func windowTitle(hwnd uintptr) string {
	buffer := make([]uint16, 1024)
	getWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return windows.UTF16ToString(buffer)
}

func processSnapshot() ([]ProcessNode, error) {
	handle, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(handle)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	result := []ProcessNode{}
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		return nil, err
	}
	for err = windows.Process32First(handle, &entry); err == nil; err = windows.Process32Next(handle, &entry) {
		var otherSession uint32
		if windows.ProcessIdToSessionId(entry.ProcessID, &otherSession) != nil || session != otherSession {
			continue
		}
		p, e := processIdentity(entry.ProcessID)
		if e != nil {
			continue
		}
		p.ParentPID = entry.ParentProcessID
		result = append(result, p)
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return result, nil
}

// Parent PID alone is insufficient: reject children older than a reused parent PID.
func descendants(all []ProcessNode, root ProcessNode) []ProcessNode {
	result := []ProcessNode{}
	visited := map[uint32]bool{}
	var walk func(ProcessNode, int)
	walk = func(parent ProcessNode, depth int) {
		if visited[parent.PID] {
			return
		}
		visited[parent.PID] = true
		parent.Depth = depth
		result = append(result, parent)
		for _, child := range all {
			if child.ParentPID == parent.PID && bornAfter(child, parent) {
				walk(child, depth+1)
			}
		}
	}
	for _, current := range all {
		if sameProcess(current, root) {
			walk(current, 0)
			break
		}
	}
	return result
}
func forest(all []ProcessNode) []ProcessNode {
	result := []ProcessNode{}
	seen := map[uint32]bool{}
	roots := []ProcessNode{}
	for _, node := range all {
		hasParent := false
		for _, parent := range all {
			if node.ParentPID == parent.PID && bornAfter(node, parent) {
				hasParent = true
				break
			}
		}
		if !hasParent {
			roots = append(roots, node)
		}
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].PID < roots[j].PID })
	for _, root := range roots {
		for _, node := range descendants(all, root) {
			if !seen[node.PID] {
				seen[node.PID] = true
				result = append(result, node)
			}
		}
	}
	for _, node := range all {
		if !seen[node.PID] {
			result = append(result, node)
		}
	}
	return result
}
func ListRunningPrograms() ([]ProcessNode, error) {
	all, err := processSnapshot()
	if err != nil {
		return nil, err
	}
	visible := visibleWindows()
	result := []ProcessNode{}
	for _, p := range all {
		if p.PID == uint32(os.Getpid()) {
			continue
		}
		for _, hwnd := range visible[p.PID] {
			if title := windowTitle(hwnd); title != "" {
				p.Title = title
				result = append(result, p)
				break
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name) })
	return result, nil
}
func verifiedHandle(node ProcessNode, access uint32) (windows.Handle, error) {
	if node.PID == uint32(os.Getpid()) || node.PID < 8 {
		return 0, errors.New("禁止操作管理器自身或系统进程")
	}
	switch strings.ToLower(filepath.Base(node.Path)) {
	case "explorer.exe", "winlogon.exe", "csrss.exe", "lsass.exe", "services.exe", "svchost.exe", "dwm.exe":
		return 0, errors.New("不支持对 Windows 系统桌面或服务进程执行关闭和重启")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|access, false, node.PID)
	if err != nil {
		return 0, err
	}
	current, err := identityFromHandle(h, node.PID)
	if err != nil || !sameProcess(current, node) {
		windows.CloseHandle(h)
		return 0, fmt.Errorf("PID %d 已退出或身份变化，请刷新", node.PID)
	}
	return h, nil
}
func jobMembers(job windows.Handle) ([]ProcessNode, error) {
	var list struct {
		Assigned uint32
		Count    uint32
		PIDs     [4096]uintptr
	}
	if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil); err != nil {
		return nil, err
	}
	if list.Count > uint32(len(list.PIDs)) {
		return nil, errors.New("进程树过大，无法安全展示")
	}
	all, err := processSnapshot()
	if err != nil {
		return nil, err
	}
	members := map[uint32]bool{}
	for i := uint32(0); i < list.Count; i++ {
		members[uint32(list.PIDs[i])] = true
	}
	result := []ProcessNode{}
	resolved := map[uint32]bool{}
	for _, node := range all {
		if !members[node.PID] {
			continue
		}
		h, err := verifiedHandle(node, 0)
		if err != nil {
			continue
		}
		var inJob int32
		ok, _, _ := isProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&inJob)))
		windows.CloseHandle(h)
		if ok != 0 && inJob != 0 {
			result = append(result, node)
			resolved[node.PID] = true
		}
	}
	// Unreadable active members must not be mistaken for an empty job.
	for pid := range members {
		if resolved[pid] {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
			continue
		}
		if e != nil {
			return nil, fmt.Errorf("无法读取受管进程 PID %d: %w", pid, e)
		}
		var inJob int32
		ok, _, _ := isProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&inJob)))
		var code uint32
		queryErr := windows.GetExitCodeProcess(h, &code)
		windows.CloseHandle(h)
		if ok != 0 && inJob != 0 && queryErr == nil && code == 259 {
			return nil, fmt.Errorf("受管进程 PID %d 正在变化，请刷新后重试", pid)
		}
	}
	return forest(result), nil
}
func attachJob(pid uint32) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err == nil {
		err = windows.AssignProcessToJobObject(job, h)
		windows.CloseHandle(h)
	}
	if err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("无法建立安全的子进程跟踪: %w", err)
	}
	return job, nil
}
func resumePrimaryThread(pid uint32) error {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(h, &entry); err == nil; err = windows.Thread32Next(h, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, e := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if e != nil {
			return e
		}
		_, e = windows.ResumeThread(thread)
		windows.CloseHandle(thread)
		return e
	}
	return errors.New("无法恢复应用主线程")
}

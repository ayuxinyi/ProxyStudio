package main

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A minimal notification-area icon: left click shows the window, right click opens a menu.
// It runs on its own locked OS thread with a hidden message-only window.

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	shell32                 = windows.NewLazySystemDLL("shell32.dll")
	procRegisterClassEx     = user32.NewProc("RegisterClassExW")
	procCreateWindowEx      = user32.NewProc("CreateWindowExW")
	procDefWindowProc       = user32.NewProc("DefWindowProcW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procGetMessage          = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessage     = user32.NewProc("DispatchMessageW")
	procPostMessage         = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenu          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procLoadImage           = user32.NewProc("LoadImageW")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procRegisterWindowMsg   = user32.NewProc("RegisterWindowMessageW")
	procShellNotifyIcon     = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmTray      = 0x8000 + 1 // WM_APP + 1
	wmTrayClose = 0x8000 + 2
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmLDblClick = 0x0203

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
	nifMsg    = 0x1
	nifIcon   = 0x2
	nifTip    = 0x4
	nifInfo   = 0x10

	menuShow   = 1
	menuToggle = 2
	menuQuit   = 3
)

type notifyIconData struct {
	Size            uint32
	Wnd             windows.HWND
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            windows.Handle
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     windows.Handle
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type msg struct {
	Hwnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type Tray struct {
	OnShow, OnToggle, OnQuit func()

	mu             sync.Mutex
	hwnd           windows.HWND
	icon           windows.Handle
	proxyOn        bool
	taskbarCreated uint32
}

var activeTray *Tray

// The callback thunk is never freed; create it once for the process lifetime.
var trayWndProc = syscall.NewCallback(func(hwnd windows.HWND, m uint32, w, l uintptr) uintptr {
	t := activeTray
	if t != nil {
		switch {
		case m == wmTray:
			switch uint32(l) & 0xffff {
			case wmLButtonUp, wmLDblClick:
				go t.OnShow()
			case wmRButtonUp:
				t.menu()
			}
			return 0
		case m == wmTrayClose:
			t.notify(nimDelete, 0)
			procDestroyWindow.Call(uintptr(hwnd))
			procPostQuitMessage.Call(0)
			return 0
		case t.taskbarCreated != 0 && m == t.taskbarCreated:
			t.notify(nimAdd, nifMsg|nifIcon|nifTip) // Explorer restarted: re-add the icon
			return 0
		}
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(m), w, l)
	return r
})

// Start creates the icon; it returns once the icon is visible (or failed).
func (t *Tray) Start() error {
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := t.create(); err != nil {
			ready <- err
			return
		}
		ready <- nil
		var m msg
		for {
			r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-ready
}

func (t *Tray) create() error {
	activeTray = t
	var inst windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &inst); err != nil {
		return err
	}
	className, _ := windows.UTF16PtrFromString("ProxyStudioTray")
	wc := wndClassEx{WndProc: trayWndProc, Instance: inst, ClassName: className}
	wc.Size = uint32(unsafe.Sizeof(wc))
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))) // already registered is fine
	hwnd, _, e := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0,
		^uintptr(2), // HWND_MESSAGE (-3)
		0, uintptr(inst), 0)
	if hwnd == 0 {
		return e
	}
	taskbar, _ := windows.UTF16PtrFromString("TaskbarCreated")
	tc, _, _ := procRegisterWindowMsg.Call(uintptr(unsafe.Pointer(taskbar)))
	cx, _, _ := procGetSystemMetrics.Call(49) // SM_CXSMICON
	cy, _, _ := procGetSystemMetrics.Call(50)
	icon, _, _ := procLoadImage.Call(uintptr(inst), 3, 1, cx, cy, 0) // icon group 3 from rsrc_windows_amd64.syso
	t.mu.Lock()
	t.hwnd, t.icon, t.taskbarCreated = windows.HWND(hwnd), windows.Handle(icon), uint32(tc)
	t.mu.Unlock()
	if !t.notify(nimAdd, nifMsg|nifIcon|nifTip) {
		return errors.New("无法创建托盘图标")
	}
	return nil
}

func (t *Tray) data(flags uint32) notifyIconData {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := notifyIconData{Wnd: t.hwnd, ID: 1, Flags: flags, CallbackMessage: wmTray, Icon: t.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	tip := "ProxyStudio · 代理已关闭"
	if t.proxyOn {
		tip = "ProxyStudio · 代理已开启"
	}
	copyUTF16(d.Tip[:], tip)
	return d
}

func (t *Tray) notify(op uint32, flags uint32) bool {
	d := t.data(flags)
	r, _, _ := procShellNotifyIcon.Call(uintptr(op), uintptr(unsafe.Pointer(&d)))
	return r != 0
}

func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// SetProxyOn updates the tooltip and the toggle menu label.
func (t *Tray) SetProxyOn(on bool) {
	t.mu.Lock()
	changed := t.proxyOn != on
	t.proxyOn = on
	t.mu.Unlock()
	if changed {
		t.notify(nimModify, nifTip)
	}
}

// Balloon shows a one-off notification next to the icon.
func (t *Tray) Balloon(title, text string) {
	d := t.data(nifInfo)
	copyUTF16(d.InfoTitle[:], title)
	copyUTF16(d.Info[:], text)
	d.InfoFlags = 1 // NIIF_INFO
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

func (t *Tray) menu() {
	t.mu.Lock()
	hwnd, on := t.hwnd, t.proxyOn
	t.mu.Unlock()
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	add := func(id uintptr, text string) {
		p, _ := windows.UTF16PtrFromString(text)
		procAppendMenu.Call(m, 0, id, uintptr(unsafe.Pointer(p)))
	}
	add(menuShow, "显示主窗口")
	if on {
		add(menuToggle, "关闭代理")
	} else {
		add(menuToggle, "开启代理")
	}
	procAppendMenu.Call(m, 0x800, 0, 0) // separator
	add(menuQuit, "退出 ProxyStudio")
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(uintptr(hwnd)) // required so the menu closes when clicking elsewhere
	cmd, _, _ := procTrackPopupMenu.Call(m, 0x0100|0x0002|0x0080, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
	procPostMessage.Call(uintptr(hwnd), 0, 0, 0)
	switch cmd {
	case menuShow:
		go t.OnShow()
	case menuToggle:
		go t.OnToggle()
	case menuQuit:
		go t.OnQuit()
	}
}

// Close removes the icon and stops the tray thread.
func (t *Tray) Close() {
	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd != 0 {
		procPostMessage.Call(uintptr(hwnd), wmTrayClose, 0, 0)
	}
}

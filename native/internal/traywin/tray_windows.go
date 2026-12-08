//go:build windows

package traywin

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")

	procGetModuleHandleW       = modKernel32.NewProc("GetModuleHandleW")
	procSetThreadExecutionStat = modKernel32.NewProc("SetThreadExecutionState")

	procRegisterClassExW         = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW          = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow            = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW           = modUser32.NewProc("DefWindowProcW")
	procGetMessageW              = modUser32.NewProc("GetMessageW")
	procTranslateMessage         = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW         = modUser32.NewProc("DispatchMessageW")
	procPostMessageW             = modUser32.NewProc("PostMessageW")
	procPostQuitMessage          = modUser32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW   = modUser32.NewProc("RegisterWindowMessageW")
	procCreateIconFromResourceEx = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = modUser32.NewProc("DestroyIcon")
	procLoadIconW                = modUser32.NewProc("LoadIconW")
	procCreatePopupMenu          = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW              = modUser32.NewProc("AppendMenuW")
	procDestroyMenu              = modUser32.NewProc("DestroyMenu")
	procTrackPopupMenuEx         = modUser32.NewProc("TrackPopupMenuEx")
	procSetForegroundWindow      = modUser32.NewProc("SetForegroundWindow")
	procGetCursorPos             = modUser32.NewProc("GetCursorPos")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")
)

const (
	wmApp         = 0x8000
	wmTrayCb      = wmApp + 1
	wmSetTooltip  = wmApp + 2
	wmQuitTray    = wmApp + 3
	wmCommand     = 0x0111
	wmDestroy     = 0x0002
	wmNull        = 0x0000
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfChecked   = 0x00000008
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100
	tpmNonotify    = 0x0080

	idiApplication = 32512

	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

// SingleInstance acquires a process-wide named Win32 mutex to ensure only one instance runs.
func SingleInstance(name string) (release func(), alreadyRunning bool, err error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, ptr)
	if h == 0 {
		return nil, false, err
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(h)
		return nil, true, nil
	}
	var once sync.Once
	return func() {
		once.Do(func() { _ = windows.CloseHandle(h) })
	}, false, nil
}

// KeepRunning prevents Windows from idling the system to sleep while active is true.
func KeepRunning(active bool) {
	flags := uintptr(esContinuous)
	if active {
		flags |= esSystemRequired
	}
	_, _, _ = procSetThreadExecutionStat.Call(flags)
}

func iconFromPNG(pngBytes []byte) uintptr {
	if len(pngBytes) > 0 {
		h, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&pngBytes[0])),
			uintptr(len(pngBytes)),
			1,
			0x00030000,
			0,
			0,
			0,
		)
		if h != 0 {
			return h
		}
	}
	h, _, _ := procLoadIconW.Call(0, idiApplication)
	return h
}

func copyUTF16Tip(dst *[128]uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	n := min(len(u), len(dst)-1)
	copy(dst[:n], u[:n])
	dst[n] = 0
}

var (
	trayRegMu sync.RWMutex
	trayByWin = map[uintptr]*Tray{}
	classOnce sync.Once
	className *uint16
	classErr  error
	wndProcCb = syscall.NewCallback(trayWndProc)
)

// Tray owns a Windows notification area icon and its dedicated Win32 message loop.
type Tray struct {
	opt          Options
	hwnd         atomic.Uintptr
	hicon        uintptr
	ownedIcon    bool
	taskbarMsg   uint32
	mu           sync.Mutex
	tooltip      string
	quitCalled   bool
	menuHandlers map[uintptr]func()
}

// New creates a new Tray ready to Run.
func New(opt Options) *Tray {
	return &Tray{
		opt:     opt,
		tooltip: opt.Tooltip,
	}
}

func ensureWindowClass() error {
	classOnce.Do(func() {
		name, err := windows.UTF16PtrFromString("SumikaTrayWindowClass")
		if err != nil {
			classErr = err
			return
		}
		hinst, _, _ := procGetModuleHandleW.Call(0)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProcCb,
			hInstance:     hinst,
			lpszClassName: name,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			classErr = err
			return
		}
		className = name
	})
	return classErr
}

// Run starts the Win32 tray message loop on a locked OS thread and blocks until Quit is called.
func (t *Tray) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ensureWindowClass(); err != nil {
		return err
	}
	hinst, _, _ := procGetModuleHandleW.Call(0)
	title, _ := windows.UTF16PtrFromString("Sumika Tray")
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0,
		0, 0, 0, 0,
		0, 0, hinst, 0,
	)
	if hwnd == 0 {
		return err
	}

	tbName, _ := windows.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbName)))
	t.taskbarMsg = uint32(tbMsg)

	t.hicon = iconFromPNG(t.opt.IconPNG)
	t.ownedIcon = len(t.opt.IconPNG) > 0 && t.hicon != 0

	t.hwnd.Store(hwnd)
	trayRegMu.Lock()
	trayByWin[hwnd] = t
	trayRegMu.Unlock()

	defer func() {
		t.removeIcon(hwnd)
		trayRegMu.Lock()
		delete(trayByWin, hwnd)
		trayRegMu.Unlock()
		t.hwnd.Store(0)
		_, _, _ = procDestroyWindow.Call(hwnd)
		if t.ownedIcon && t.hicon != 0 {
			_, _, _ = procDestroyIcon.Call(t.hicon)
			t.hicon = 0
		}
	}()

	if err := t.addIcon(hwnd); err != nil {
		return err
	}
	if t.opt.OnReady != nil {
		go t.opt.OnReady()
	}

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func (t *Tray) addIcon(hwnd uintptr) error {
	t.mu.Lock()
	tip := t.tooltip
	t.mu.Unlock()
	nid := notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCb,
		hIcon:            t.hicon,
	}
	copyUTF16Tip(&nid.szTip, tip)
	ok, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		return err
	}
	return nil
}

func (t *Tray) modifyTooltip(hwnd uintptr) {
	t.mu.Lock()
	tip := t.tooltip
	t.mu.Unlock()
	nid := notifyIconDataW{
		cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:   hwnd,
		uID:    1,
		uFlags: nifTip,
	}
	copyUTF16Tip(&nid.szTip, tip)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) removeIcon(hwnd uintptr) {
	nid := notifyIconDataW{
		cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:   hwnd,
		uID:    1,
	}
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

// SetTooltip updates the tray tooltip safely from any goroutine.
func (t *Tray) SetTooltip(s string) {
	t.mu.Lock()
	t.tooltip = s
	t.mu.Unlock()
	if hwnd := t.hwnd.Load(); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmSetTooltip, 0, 0)
	}
}

// Quit cleanly removes the tray icon and exits the message loop.
func (t *Tray) Quit() {
	t.mu.Lock()
	if t.quitCalled {
		t.mu.Unlock()
		return
	}
	t.quitCalled = true
	t.mu.Unlock()
	if hwnd := t.hwnd.Load(); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmQuitTray, 0, 0)
	}
}

func (t *Tray) showPopupMenu(hwnd uintptr) {
	if t.opt.BuildMenu == nil {
		return
	}
	items := t.opt.BuildMenu()
	if len(items) == 0 {
		return
	}
	hmenu, _, _ := procCreatePopupMenu.Call()
	if hmenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hmenu)

	handlers := make(map[uintptr]func(), len(items))
	var nextID uintptr = 1001
	for _, it := range items {
		if it.Separator {
			_, _, _ = procAppendMenuW.Call(hmenu, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		if it.Checked {
			flags |= mfChecked
		}
		if it.Disabled {
			flags |= mfGrayed | mfDisabled
		}
		labelPtr, err := windows.UTF16PtrFromString(it.Label)
		if err != nil {
			continue
		}
		id := nextID
		nextID++
		if it.OnClick != nil {
			handlers[id] = it.OnClick
		}
		_, _, _ = procAppendMenuW.Call(hmenu, flags, id, uintptr(unsafe.Pointer(labelPtr)))
	}

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	cmdID, _, _ := procTrackPopupMenuEx.Call(
		hmenu,
		tpmRightButton|tpmBottomAlign|tpmReturnCmd|tpmNonotify,
		uintptr(pt.x),
		uintptr(pt.y),
		hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
	if fn := handlers[cmdID]; fn != nil {
		go fn()
	}
}

func trayWndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	trayRegMu.RLock()
	t := trayByWin[hwnd]
	trayRegMu.RUnlock()

	if t != nil {
		if t.taskbarMsg != 0 && uint32(message) == t.taskbarMsg {
			_ = t.addIcon(hwnd)
			return 0
		}
		switch message {
		case wmTrayCb:
			switch lParam & 0xFFFF {
			case wmLButtonUp, wmLButtonDbl:
				if t.opt.OnLeftClick != nil {
					go t.opt.OnLeftClick()
				}
				return 0
			case wmRButtonUp, wmContextMenu:
				t.showPopupMenu(hwnd)
				return 0
			}
		case wmSetTooltip:
			t.modifyTooltip(hwnd)
			return 0
		case wmQuitTray:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		case wmDestroy:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return ret
}

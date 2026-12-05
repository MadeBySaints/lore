//go:build windows

package tray

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// The tray icon posts this window message; lParam is the mouse event.
const trayMessage = 0x8000 + 1

const (
	commandOpen = 1
	commandQuit = 2

	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmCommand       = 0x0111
	wmNull          = 0x0000
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0
	nimDelete = 2

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfSeparator = 0x800

	tpmRightButton = 0x2
	tpmBottomAlign = 0x20

	idiApplication = 32512
	classExists    = 1410 // ERROR_CLASS_ALREADY_EXISTS
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procPostMessage      = user32.NewProc("PostMessageW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForegroundWin = user32.NewProc("SetForegroundWindow")
	procLoadIcon         = user32.NewProc("LoadIconW")
	procExtractIconEx    = shell32.NewProc("ExtractIconExW")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
)

type window struct {
	handle uintptr
	menu   uintptr
	icon   uintptr
	data   notifyIconData
	cfg    Config
}

// active is the one tray icon this process owns; the window procedure runs
// outside Go's call stack and reads it.
var active *window

var wndProcCallback = syscall.NewCallback(wndProc)

// Run shows the Lore icon in the notification area and blocks until Quit is
// chosen from its menu.
func Run(cfg Config) error {
	// The window is owned by the thread that creates it, and GetMessage reads
	// that thread's queue. Pin the goroutine so the scheduler cannot move the
	// message loop to another thread and leave the tray unresponsive.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if active != nil {
		return errors.New("a Lore tray icon is already open")
	}
	instance, _, _ := procGetModuleHandle.Call(0)
	name, _ := syscall.UTF16PtrFromString("LoreTrayWindow")
	class := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   wndProcCallback,
		Instance:  instance,
		ClassName: name,
	}
	atom, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 && err != syscall.Errno(classExists) {
		return errors.New("cannot register the Lore tray window: " + err.Error())
	}
	handle, _, err := procCreateWindowEx.Call(0,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0,
		0, 0, 0, 0, 0, 0, instance, 0)
	if handle == 0 {
		return errors.New("cannot create the Lore tray window: " + err.Error())
	}
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		procDestroyWindow.Call(handle)
		return errors.New("cannot create the Lore tray menu")
	}
	w := &window{handle: handle, menu: menu, icon: loadIcon(instance), cfg: cfg}
	w.data = notifyIconData{
		Size:            uint32(unsafe.Sizeof(notifyIconData{})),
		Window:          handle,
		ID:              1,
		Flags:           nifMessage | nifIcon | nifTip,
		CallbackMessage: trayMessage,
		Icon:            w.icon,
	}
	tip, _ := syscall.UTF16FromString(cfg.Tip)
	copy(w.data.Tip[:], tip)
	active = w
	if ok, _, _ := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&w.data))); ok == 0 {
		active = nil
		procDestroyMenu.Call(menu)
		procDestroyWindow.Call(handle)
		return errors.New("Windows refused the Lore notification-area icon")
	}
	appendMenu(menu, mfString, commandOpen, "Open Lore")
	appendMenu(menu, mfSeparator, 0, "")
	appendMenu(menu, mfString, commandQuit, "Quit Lore")

	var msg message
	for {
		ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&w.data)))
	procDestroyMenu.Call(menu)
	active = nil
	return nil
}

func appendMenu(menu uintptr, flags, id uintptr, label string) {
	var text uintptr
	if label != "" {
		pointer, _ := syscall.UTF16PtrFromString(label)
		text = uintptr(unsafe.Pointer(pointer))
	}
	procAppendMenu.Call(menu, flags, id, text)
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	w := active
	switch msg {
	case trayMessage:
		switch lParam {
		case wmLButtonDblClk:
			w.openLore()
		case wmRButtonUp:
			w.showMenu()
		}
		return 0
	case wmCommand:
		switch uint32(wParam) & 0xFFFF {
		case commandOpen:
			w.openLore()
		case commandQuit:
			procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&w.data)))
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
	return ret
}

// openLore runs the callback off the message loop: opening a window can block.
func (w *window) openLore() {
	if w != nil && w.cfg.Open != nil {
		go w.cfg.Open()
	}
}

func (w *window) showMenu() {
	var point struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	procSetForegroundWin.Call(w.handle)
	procTrackPopupMenu.Call(w.menu, tpmRightButton|tpmBottomAlign,
		uintptr(point.X), uintptr(point.Y), 0, w.handle, 0)
	// Without this, the menu stays open until the next click elsewhere.
	procPostMessage.Call(w.handle, wmNull, 0, 0)
}

// loadIcon takes Lore's own icon out of this executable, so the tray matches
// the window and the shortcuts. A build without the embedded icon falls back to
// the standard application icon.
func loadIcon(instance uintptr) uintptr {
	if exe, err := os.Executable(); err == nil {
		path, _ := syscall.UTF16PtrFromString(exe)
		var large, small uintptr
		icons, _, _ := procExtractIconEx.Call(uintptr(unsafe.Pointer(path)), 0,
			uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
		if icons > 0 {
			if large != 0 {
				return large
			}
			return small
		}
	}
	icon, _, _ := procLoadIcon.Call(instance, idiApplication)
	return icon
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// notifyIconData is NOTIFYICONDATAW, whose size Windows checks on every call.
type notifyIconData struct {
	Size            uint32
	Window          uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            [16]byte
	BalloonIcon     uintptr
}

type message struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   struct{ X, Y int32 }
	Private uint32
}

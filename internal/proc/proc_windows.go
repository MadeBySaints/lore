//go:build windows

package proc

import (
	"syscall"
	"unsafe"
)

const createNoWindow = 0x08000000

func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

var (
	user32            = syscall.NewLazyDLL("user32.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procEnumWindows   = user32.NewProc("EnumWindows")
	procWindowTitle   = user32.NewProc("GetWindowTextW")
	procWindowLen     = user32.NewProc("GetWindowTextLengthW")
	procWindowClass   = user32.NewProc("GetClassNameW")
	procVisible       = user32.NewProc("IsWindowVisible")
	procShowWindow    = user32.NewProc("ShowWindow")
	procForeground    = user32.NewProc("GetForegroundWindow")
	procSetForeground = user32.NewProc("SetForegroundWindow")
	procBringToTop    = user32.NewProc("BringWindowToTop")
	procWindowThread  = user32.NewProc("GetWindowThreadProcessId")
	procAttachInput   = user32.NewProc("AttachThreadInput")
	procCurrentThread = kernel32.NewProc("GetCurrentThreadId")
)

// FocusWindow raises the visible Edge app window showing title instead of
// letting a launch stack a second copy of the dashboard.
func FocusWindow(title string) bool {
	found := uintptr(0)
	callback := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if visible, _, _ := procVisible.Call(hwnd); visible == 0 {
			return 1
		}
		if className(hwnd) != "Chrome_WidgetWin_1" || windowTitle(hwnd) != title {
			return 1
		}
		found = hwnd
		return 0
	})
	procEnumWindows.Call(callback, 0)
	if found == 0 {
		return false
	}
	procShowWindow.Call(found, 9) // SW_RESTORE
	raise(found)
	return true
}

// raise gives this process permission to take the foreground, which Windows
// otherwise grants only to the thread that owns the current foreground window.
func raise(hwnd uintptr) {
	foreground, _, _ := procForeground.Call()
	if foreground != 0 {
		target, _, _ := procWindowThread.Call(foreground, 0)
		current, _, _ := procCurrentThread.Call()
		if target != 0 && target != current {
			if ok, _, _ := procAttachInput.Call(current, target, 1); ok != 0 {
				defer procAttachInput.Call(current, target, 0)
				procSetForeground.Call(hwnd)
				procBringToTop.Call(hwnd)
				return
			}
		}
	}
	procSetForeground.Call(hwnd)
}

func windowTitle(hwnd uintptr) string {
	length, _, _ := procWindowLen.Call(hwnd)
	if length == 0 {
		return ""
	}
	buffer := make([]uint16, length+1)
	procWindowTitle.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer)
}

func className(hwnd uintptr) string {
	buffer := make([]uint16, 64)
	procWindowClass.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer)
}

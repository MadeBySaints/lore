//go:build !windows

package proc

import "syscall"

func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

// FocusWindow has no equivalent here; a launch opens a new tab instead.
func FocusWindow(string) bool { return false }

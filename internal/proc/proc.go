// Package proc starts detached Lore work and opens URLs.
package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Start launches a detached process with no inherited console streams.
func Start(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = detached()
	return cmd.Start()
}

// Self starts the current executable with args in the background. Hooks use it
// so a session start never waits for a full sync.
func Self(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return Start(exe, args...)
}

// OpenWindow shows target in a standalone application window instead of a
// browser tab. Windows always ships Edge, whose app mode gives the dashboard a
// window without tabs or an address bar; without it, the default browser opens.
func OpenWindow(target string) error {
	if edge := edgePath(); edge != "" {
		cmd := exec.Command(edge, "--app="+target, "--window-size=1180,820")
		cmd.Stdout, cmd.Stderr = nil, nil
		if err := cmd.Start(); err == nil {
			return nil
		}
	}
	return Open(target)
}

// edgePath is the Edge executable next to Program Files on 64- and 32-bit
// Windows, or empty when Edge is not installed.
func edgePath() string {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		if base == "" {
			continue
		}
		path := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// Open shows target with the platform's default handler.
func Open(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Start()
}

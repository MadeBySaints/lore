// Command lore-desktop opens Lore's dashboard without leaving a console open.
// The Windows build uses the GUI subsystem; the child lore.exe keeps serving.
package main

import (
	"os"
	"path/filepath"
	"runtime"

	"lore/internal/proc"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	name := "lore"
	if runtime.GOOS == "windows" {
		name = "lore.exe"
	}
	// The shortcut starts Lore in the notification area, so a coding session
	// does not need the dashboard window open.
	args := append([]string{"desktop", "--tray"}, os.Args[1:]...)
	if err := proc.Start(filepath.Join(filepath.Dir(exe), name), args...); err != nil {
		os.Exit(1)
	}
}

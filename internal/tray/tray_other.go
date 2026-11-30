//go:build !windows

package tray

import (
	"os"
	"os/signal"
	"syscall"
)

// Run keeps Lore serving until the process is interrupted. Other platforms have
// no notification area, so there is no icon to wait on.
func Run(cfg Config) error {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	<-stop
	return nil
}

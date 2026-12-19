//go:build darwin || linux

package cli

import (
	"os"
	"syscall"
)

func qqSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

//go:build !darwin && !linux

package cli

import "os"

func qqSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

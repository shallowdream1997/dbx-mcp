//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package app

import (
	"os"
	"syscall"
)

// This is the same advisory lock used by the 0.14.8 backend on Unix.
func lockPolicy(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			return err
		}
	}
}

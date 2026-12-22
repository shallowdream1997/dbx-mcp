package app

import (
	"os"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func lockPolicy(file *os.File) error {
	var position syscall.Overlapped
	// Lock the full range from byte zero, also overlapping the Rust sidecar lock.
	ok, _, err := lockFileEx.Call(file.Fd(), 2, 0, 0xffffffff, 0xffffffff, uintptr(unsafe.Pointer(&position)))
	if ok == 0 {
		return err
	}
	return nil
}

//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package runstore

import (
	"os"
	"syscall"
)

func lockRun(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

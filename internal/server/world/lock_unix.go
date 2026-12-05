//go:build unix && !linux

package world

import (
	"errors"
	"os"
	"syscall"
)

func lockSession(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errSessionLocked
	}
	return err
}

func unlockSession(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
}

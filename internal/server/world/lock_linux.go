//go:build linux

package world

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockSession(file *os.File) error {
	lk := unix.Flock_t{Type: unix.F_WRLCK}
	err := unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lk)
	if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EACCES) {
		return errSessionLocked
	}
	return err
}

func unlockSession(file *os.File) error {
	lk := unix.Flock_t{Type: unix.F_UNLCK}
	return unix.FcntlFlock(file.Fd(), unix.F_OFD_SETLK, &lk)
}

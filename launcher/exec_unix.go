//go:build unix

package main

import (
	"os"
	"syscall"
)

func runServer(bin string, args []string) error {
	return syscall.Exec(bin, append([]string{bin}, args...), os.Environ())
}

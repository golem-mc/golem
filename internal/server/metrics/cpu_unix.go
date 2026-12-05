//go:build unix

package metrics

import (
	"runtime"
	"syscall"
)

func processCPU() (int64, bool) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, false
	}
	return ru.Utime.Nano() + ru.Stime.Nano(), true
}

func numCPU() int { return runtime.NumCPU() }

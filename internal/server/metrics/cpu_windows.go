//go:build windows

package metrics

import (
	"runtime"
	"syscall"
)

func processCPU() (int64, bool) {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, false
	}
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, false
	}
	return filetimeNanos(kernel) + filetimeNanos(user), true
}

func filetimeNanos(ft syscall.Filetime) int64 {
	return (int64(ft.HighDateTime)<<32 + int64(ft.LowDateTime)) * 100
}

func numCPU() int { return runtime.NumCPU() }

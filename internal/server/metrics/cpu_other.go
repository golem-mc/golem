//go:build !unix && !windows

package metrics

import "runtime"

func processCPU() (int64, bool) { return 0, false }

func numCPU() int { return runtime.NumCPU() }

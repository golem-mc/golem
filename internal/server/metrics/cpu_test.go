package metrics

import (
	"testing"
	"time"
)

func TestProcessCPUTimeIsNonDecreasing(t *testing.T) {
	first, ok := processCPU()
	if !ok {
		t.Fatal("process CPU time is unavailable")
	}
	start := time.Now()
	for time.Since(start) < 10*time.Millisecond {
	}
	second, ok := processCPU()
	if !ok {
		t.Fatal("process CPU time is unavailable on the second read")
	}
	if second < first {
		t.Errorf("process CPU time went backwards: %d then %d", first, second)
	}
}

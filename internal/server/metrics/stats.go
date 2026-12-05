package metrics

import "math"

func VanillaPercentiles(sorted []int64) (p50, p95, p99 int64) {
	n := len(sorted)
	if n == 0 {
		return 0, 0, 0
	}
	return sorted[n/2], sorted[int(float64(n)*0.95)], sorted[int(float64(n)*0.99)]
}

func Percentile(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[int(math.Ceil(p*float64(len(sorted)-1)))]
}

type Summary struct {
	Mean     float64
	Min, Max int64
}

func Summarize(sorted []int64) Summary {
	if len(sorted) == 0 {
		return Summary{}
	}
	var sum int64
	for _, v := range sorted {
		sum += v
	}
	return Summary{
		Mean: float64(sum) / float64(len(sorted)),
		Min:  sorted[0],
		Max:  sorted[len(sorted)-1],
	}
}

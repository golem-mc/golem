//go:build !unix

package world

import "math"

func usableSpace(string) (uint64, error) { return math.MaxUint64, nil }

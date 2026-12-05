//go:build race

package servertest

import "time"

const ChunksSettledTimeout = 4 * time.Minute

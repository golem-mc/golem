//go:build !race

package servertest

import (
	"time"
)

const ChunksSettledTimeout = 30 * time.Second

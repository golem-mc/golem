//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package console

func keepOutputProcessing(int) {}

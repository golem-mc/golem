//go:build !unix

package world

import "os"

func lockSession(*os.File) error { return nil }

func unlockSession(*os.File) error { return nil }

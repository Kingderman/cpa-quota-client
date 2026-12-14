package main

import (
	"crypto/sha256"
	"errors"
	"io/fs"
)

type updateRecovery uint8

const (
	keepUpdateTarget updateRecovery = iota
	restoreUpdateBackup
	refuseUpdateRecovery
)

// Recover only a missing target or one provably occupied by our candidate.
// A different file or an unreadable path is not authorization to overwrite it.
func planUpdateRecovery(current [sha256.Size]byte, readErr error, old, candidate [sha256.Size]byte) updateRecovery {
	switch {
	case readErr == nil && current == old:
		return keepUpdateTarget
	case readErr == nil && current == candidate, errors.Is(readErr, fs.ErrNotExist):
		return restoreUpdateBackup
	default:
		return refuseUpdateRecovery
	}
}

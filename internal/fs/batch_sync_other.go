//go:build !darwin

package fs

import "os"

// SyncData is Sync on this system: every file reaches stable storage on its
// own. Flush, called once after the last file, has nothing left to do
// (ADR 016).
func SyncData(file *os.File) error {
	return Sync(file)
}

// Flush does nothing here: SyncData already made each file durable. It is
// called after a batch of SyncData so the caller is the same on every system.
func Flush(_ string) error {
	return nil
}

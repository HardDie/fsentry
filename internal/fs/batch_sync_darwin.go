//go:build darwin

package fs

import (
	"os"

	"golang.org/x/sys/unix"
)

// SyncData sends file's bytes to the drive with a plain fsync. On macOS that
// is cheap: the bytes may still sit in the drive's cache. Flush, called once
// after the last file, makes every SyncData before it durable (ADR 016).
func SyncData(file *os.File) error {
	conn, err := file.SyscallConn()
	if err != nil {
		return mapError(err)
	}
	var serr error
	if err := conn.Control(func(fd uintptr) {
		serr = unix.Fsync(int(fd))
	}); err != nil {
		return mapError(err)
	}
	return mapError(serr)
}

// Flush empties the drive's cache with F_FULLFSYNC on the file at path, so
// every SyncData on the same volume before it reaches stable storage.
func Flush(path string) error {
	file, err := OpenRead(path)
	if err != nil {
		return err
	}
	if err := Sync(file); err != nil {
		_ = Close(file)
		return err
	}
	return Close(file)
}

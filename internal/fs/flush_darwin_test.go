//go:build darwin

package fs

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestFlushMissing(t *testing.T) {
	err := Flush(filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, ErrNotExist) {
		t.Fatalf("got %v, want ErrNotExist", err)
	}
}

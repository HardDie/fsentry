package fs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncDataAndFlush(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	for _, p := range paths {
		file, err := CreateFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := Write(file, []byte("hello")); err != nil {
			t.Fatal(err)
		}
		if err := SyncData(file); err != nil {
			t.Fatal(err)
		}
		if err := Close(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := Flush(paths[len(paths)-1]); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "hello" {
			t.Fatalf("%s: got %q", p, got)
		}
	}
}

func TestSyncDataClosed(t *testing.T) {
	file, err := CreateFile(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := SyncData(file); !errors.Is(err, ErrInternal) {
		t.Fatalf("got %v, want ErrInternal", err)
	}
}

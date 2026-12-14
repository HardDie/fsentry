package fsentry

import (
	"strconv"
	"testing"
)

func BenchmarkCreateFolder(b *testing.B) {
	db := New(b.TempDir(), WithNoLockFile())
	if err := db.Init(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		if _, err := db.CreateFolder[any](strconv.Itoa(i), nil); err != nil {
			b.Fatal(err)
		}
		i++
	}
}

func BenchmarkDuplicateFolder(b *testing.B) {
	db := New(b.TempDir(), WithNoLockFile())
	if err := db.Init(); err != nil {
		b.Fatal(err)
	}
	if _, err := db.CreateFolder[any]("src", nil); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		if _, err := db.DuplicateFolder[any]("src", strconv.Itoa(i)); err != nil {
			b.Fatal(err)
		}
		i++
	}
}

// BenchmarkDuplicateFolderManyFiles copies a folder of 200 files of 64 KB, so
// the per-file sync cost shows (ADR 016).
func BenchmarkDuplicateFolderManyFiles(b *testing.B) {
	db := New(b.TempDir(), WithNoLockFile())
	if err := db.Init(); err != nil {
		b.Fatal(err)
	}
	if _, err := db.CreateFolder[any]("src", nil); err != nil {
		b.Fatal(err)
	}
	payload := make([]byte, 64<<10)
	for i := range 200 {
		if err := db.CreateBinary(strconv.Itoa(i), payload, "src"); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		if _, err := db.DuplicateFolder[any]("src", "copy"+strconv.Itoa(i)); err != nil {
			b.Fatal(err)
		}
		i++
	}
}

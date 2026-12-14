package fsentry_test

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/HardDie/fsentry"
)

// manyFiles is the file count of the many-file benchmarks.
const manyFiles = 200

func BenchmarkExport(b *testing.B) {
	db := fsentry.New(b.TempDir(), fsentry.WithNoLockFile())
	if err := db.Init(); err != nil {
		b.Fatal(err)
	}
	if _, err := db.CreateFolder("n", struct{}{}); err != nil {
		b.Fatal(err)
	}
	if err := db.CreateBinary("b", []byte("hello"), "n"); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var buf bytes.Buffer
		if err := db.Export(&buf); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkImport(b *testing.B) {
	src := fsentry.New(b.TempDir(), fsentry.WithNoLockFile())
	if err := src.Init(); err != nil {
		b.Fatal(err)
	}
	if _, err := src.CreateEntry("settings", struct{}{}); err != nil {
		b.Fatal(err)
	}
	var zipBuf bytes.Buffer
	if err := src.Export(&zipBuf); err != nil {
		b.Fatal(err)
	}
	data := zipBuf.Bytes()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		db := fsentry.New(b.TempDir(), fsentry.WithNoLockFile())
		if err := db.Init(); err != nil {
			b.Fatal(err)
		}
		if err := db.Import(bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkImportManyFiles imports 200 files of 64 KB, so the per-file sync
// cost shows (ADR 016).
func BenchmarkImportManyFiles(b *testing.B) {
	src := fsentry.New(b.TempDir(), fsentry.WithNoLockFile())
	if err := src.Init(); err != nil {
		b.Fatal(err)
	}
	if _, err := src.CreateFolder("n", struct{}{}); err != nil {
		b.Fatal(err)
	}
	payload := bytes.Repeat([]byte{7}, 64<<10)
	for i := range manyFiles {
		if err := src.CreateBinary(strconv.Itoa(i), payload, "n"); err != nil {
			b.Fatal(err)
		}
	}
	var zipBuf bytes.Buffer
	if err := src.Export(&zipBuf); err != nil {
		b.Fatal(err)
	}
	data := zipBuf.Bytes()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		db := fsentry.New(b.TempDir(), fsentry.WithNoLockFile())
		if err := db.Init(); err != nil {
			b.Fatal(err)
		}
		if err := db.Import(bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
	}
}

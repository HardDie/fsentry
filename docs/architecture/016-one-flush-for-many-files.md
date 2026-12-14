# 16. One drive-cache flush for a many-file write

* **Status:** Accepted
* **Date:** 2026-12-14
* **Authors:** @HardDie

---

## Context

1. Import and `DuplicateFolder` write many files in one call.
2. Each file was fsynced on its own (`fs.Sync`).
3. On macOS, Go's `File.Sync` is `F_FULLFSYNC`.
   1. It empties the whole drive cache, about 4 ms each time.
4. DeckBuilder imported a game of 1229 files (430 MB) in 5.9 s.
   1. About 4.9 s of it was fsync; CPU was 1.15 s.
5. Test on an M4, 1229 files of 360 KB:

| Sync | Time |
|---|---|
| `F_FULLFSYNC` each file (before) | 4.8–5.1 s |
| None | 0.19–0.20 s |
| `F_FULLFSYNC` on the last file only | 0.16–0.22 s |
| Plain `fsync` each file, one `F_FULLFSYNC` at the end | 0.26 s |
| `F_BARRIERFSYNC` each file, one `F_FULLFSYNC` at the end | 0.95–1.1 s |

6. One `F_FULLFSYNC` alone does not cover the other files.
   1. It writes only its own file's data, then empties the drive cache.
   2. Other files may still be in the OS cache.
7. Linux `fsync` and Windows `FlushFileBuffers` are per file too.
   1. Their cost was not measured.

## Considered options

1. **No sync on import and duplicate**
   1. Lost. A power cut soon after can leave cut-off files the caller thinks are good.
2. **`F_FULLFSYNC` on the last file only**
   1. Lost. Fast, but only the last file is safe.
3. **Plain `fsync` per file, one `F_FULLFSYNC` at the end, on macOS**
   1. Won. Same guarantee as before; about 20 times faster.
4. **`F_BARRIERFSYNC` per file, one `F_FULLFSYNC` at the end**
   1. Lost. Same guarantee, four times slower than option 3.

## Decision

Use option 3.

1. `internal/fs` gets `SyncData` and `Flush`.
2. macOS (`batch_sync_darwin.go`):
   1. `SyncData` is a plain `fsync`: the bytes reach the drive.
   2. `Flush(path)` opens the file and runs `F_FULLFSYNC`: the drive cache empties.
3. Other systems (`batch_sync_other.go`):
   1. `SyncData` is `Sync`.
   2. `Flush` does nothing.
4. Import calls `SyncData` per file, then `Flush` on the last file.
5. `DuplicateFolder` calls `SyncData` per copied file.
   1. Then `Flush` on the copied `.info.json`, before it is rewritten.
6. A failed `Flush` fails the call.
   1. Import rolls back what it created.
   2. `DuplicateFolder` removes the copy.
7. Single writes keep `Sync` (ADR 013 and the lock stamp).

## Consequences

### Positive

1. Import and duplicate on macOS: 200 files of 64 KB went from 765 ms to 27–31 ms.
2. Every file is still on stable storage when the call returns.

### Negative and risks

1. Two sync paths in `internal/fs` instead of one.
2. `Flush` covers only the volume of the file it opens.
   1. All files of one call are under one folder, so one volume.
   2. A mount point inside the store would break that.
3. Linux and Windows keep one full sync per file; still unmeasured.

### Neutral

1. Folders are still not fsynced, as in ADR 013.
2. A crash midway still leaves a partial tree; rollback runs only on an error.

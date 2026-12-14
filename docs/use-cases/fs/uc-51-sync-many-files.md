# UC-51: Sync many files with one flush

**Module:** `internal/fs`  
**Status:** Done  
**Actors:** Import and `DuplicateFolder` (ADR 016)  
**Goal:** Many new files reach stable storage with one drive-cache flush  
**Preconditions:** All files are on one volume. Callers never use `os.File.Sync`.

## Main scenario (happy path)

1. The caller writes a file and calls `SyncData(file)`.
   1. macOS: plain `fsync`; the bytes reach the drive.
   2. Other systems: same as `Sync` (UC-11).
2. The caller repeats step 1 for every file.
3. The caller calls `Flush(path)` once, with any file written in step 1.
   1. macOS: `F_FULLFSYNC` on that file; the drive cache empties.
   2. Other systems: nothing to do.

## Alternative scenarios and errors

* **1a. Closed handle:** `ErrInternal`.
* **3a. Missing path (macOS):** `ErrNotExist`.
* **3b. Flush fails:** the caller fails; import rolls back, duplicate removes the copy.

## Postconditions

* After `Flush` returns nil, every file synced with `SyncData` is on stable storage.

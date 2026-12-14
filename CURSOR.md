# fsentry Development Guidelines

fsentry is a **Go library** that treats a directory tree as a small database. Callers store hierarchical data as folders and files on disk. There is no SQL, no network server, and no DeckBuilder/TTS domain logic here.

This repo is a **clean rewrite** of [HardDie/fsentry](https://github.com/HardDie/fsentry). That library is unfinished (duplicate package trees, `List` is a stub, `package fsentry` lives in `main.go`). Do **not** copy that layout. Take the **on-disk format and public operations** that [HardDie/DeckBuilder](https://github.com/HardDie/DeckBuilder) already depends on, then implement them once, with tests and godoc.

**Reference implementations** (local clones):

- `/Users/oleg/Project/go/fsentry` — previous library (behavior and tests, not package layout)
- `/Users/oleg/Project/go/DeckBuilder` — first real consumer (`internal/db/*` talks only to `IFSEntry`)

Prefer matching DeckBuilder’s usage over inventing a second API.

---

## Product scope (this library)

**Must have (first vertical slice)**

- Open a store at a root directory (`New` + `Init`). Missing root is created; existing root is reused.
- Three object kinds at any folder path: **folder**, **entry** (`.json`), **binary** (`.bin`).
- Create / get / list / update / move / remove for all three. Folders also **duplicate** (deep copy).
- Path is a chain of folder IDs under the root (`"games", gameID, collectionID`).
- Stable on-disk layout so an existing DeckBuilder data directory keeps working.
- Sentinel errors that callers can `errors.Is` (`ErrExist`, `ErrNotExist`, `ErrBadName`, `ErrBadPath`, …).
- Inter-process lock file on the store (off in unit/integration tests unless the test is about locking).
- Benchmarks with `testing.B` / `ReportAllocs`; hot paths aim for **zero extra allocations**.
- Entry payloads are **generic methods on `*DB`** (`CreateEntry[T]`, `GetEntry[T]`, …), not `any`. Requires **Go 1.27+**.

**Port from old fsentry / DeckBuilder (same slice, not a follow-up)**

- Name → ID sanitization (`NameToID`) so file names are portable across macOS, Linux, and Windows.
- Folder sidecar `.info.json` (original name, timestamps, optional JSON payload).
- Entry JSON envelope (`id`, `name`, `createdAt`, `updatedAt`, `data`).
- `QuotedString` encoding for the `name` field on disk (DeckBuilder data already uses it).
- In-process mutex **and** an advisory lock file so two processes do not race the same tree.
- `Drop` deletes the whole root (tests and DeckBuilder `core.Drop`).
- `UpdateFolderNameWithoutTimestamp` (DeckBuilder import/rename path).

**Out of scope unless explicitly requested**

- Games, collections, decks, cards, images-as-domain, HTTP, GUI.
- SQL, SQLite, or any other backend. The filesystem **is** the database.
- Replication, a daemon, or a distributed lock service.
- Encryption, compression, or content-addressed blobs.
- Changing the on-disk format in a way that cannot read existing DeckBuilder trees.

---

## Mental model

Think **filesystem as nested documents**, not a POSIX wrapper.

| Object | On disk | Role |
|---|---|---|
| **Folder** | directory named by **ID** + file `.info.json` inside it | Hierarchy node. May contain folders, entries, binaries. Payload lives in `.info.json` `data`. |
| **Entry** | file `<id>.json` | One JSON document (Go struct in `data`). |
| **Binary** | file `<id>.bin` | Opaque bytes (images, audio, anything). No metadata file. |

A folder without a readable `.info.json` is **corrupted** (list it separately; `GetFolder` fails). Hidden names (leading `.`) are not user objects except the reserved `.info.json`.

**DeckBuilder layout** (illustrates nesting; this library does not know these names):

```text
<root>/                          # Init()
  settings.json                  # Entry
  games/                         # Folder
    .info.json
    my_game/                     # Folder (game)
      .info.json                 # description, image URL, …
      image.bin                  # Binary
      my_collection/             # Folder
        .info.json
        image.bin
        my_deck/                 # Folder
          .info.json
          image.bin
          cards/                 # Folder; payload is a JSON map of cards
            .info.json
            1.bin                # card image, name = card id
```

---

## On-disk contract

This is the library’s public format. Agents must not invent a parallel layout.

**Root.** Caller passes an absolute or relative directory. All operations stay under that root after `filepath.Clean`. Reject empty path segments, `.`, `..`, separators inside a name, and any resolved path that escapes the root (`ErrBadPath`).

**Parent path.** Methods that take `path ...string` walk every folder from the root to that parent before they read or write the target. Each segment must be a directory with a readable `.info.json` whose `id` and `NameToID(name)` match the disk ID. A missing parent is `ErrBadPath` (`*BadPathError`; `Path` is the prefix through the missing segment). A parent that exists but is not a valid folder is `ErrFolderCorrupted`. The store root itself is not a folder (no `.info.json`). `List()` / `Validate()` on the root still report corrupted *children*; they do not treat those children as parents for nested calls.

**ID from name.** `NameToID(name)`:

1. Lowercase.
2. Spaces → `_`.
3. Drop every rune that is not a Unicode letter, digit, or `_`.
4. Truncate to 200 characters.
5. Empty result, or a Windows reserved device name (`con`, `prn`, `aux`, `nul`, `com0`–`com9`, `lpt0`–`lpt9`), is `ErrBadName`.

Create/get/move take the **user name** (or an existing ID that already is a valid ID). The directory or file name on disk is always the ID. `GetFolder("My Game")` and `GetFolder("my_game")` address the same folder.

**Folder `.info.json`** (pretty-print when `WithPretty()`):

```json
{
  "id": "my_game",
  "name": "\"My Game\"",
  "createdAt": "2026-01-02T03:04:05Z",
  "updatedAt": "2026-01-02T03:04:05Z",
  "data": { }
}
```

`name` is a `QuotedString`: JSON string whose contents are a quoted Go string (double-encoded). That matches existing files. `data` is any JSON (object, array, `null`). Timestamps are UTC RFC3339. On create, `createdAt` and `updatedAt` are the same instant (not a null `updatedAt`).

**Entry `<id>.json`:** same envelope as folder info (`id`, `name`, `createdAt`, `updatedAt`, `data`). The file name is `id + ".json"`.

**Binary `<id>.bin`:** raw bytes, no envelope.

**List** of a path returns IDs (not display names):

- `Folders` — child directories that look like folders
- `Entries` — `*.json` files except `.info.json`, IDs without suffix
- `Binaries` — `*.bin` files, IDs without suffix
- `CorruptedFolder` — directories that exist but `.info.json` is missing or unreadable

Skip other files. Old fsentry omitted binaries from `List`; this rewrite includes them (additive; DeckBuilder does not need the field). Skip the lock file (`.fsentry.lock`).

**Writes.** Create uses `O_CREATE|O_EXCL` (exist → `ErrExist`). Update replaces an existing file (missing → `ErrNotExist`): JSON and binaries are written to `<file>.tmp` in the same folder, `Sync`ed, then `Rename`d over the file, so a crash never leaves a half file (ADR 013). Create folder: `Mkdir` the ID directory, then create `.info.json`; if the info file fails, remove the empty directory. `RemoveFolder` is recursive (`RemoveAll`). Duplicate folder is a deep copy, then rewrite the destination `.info.json` with the new name/id and fresh timestamps. Import and duplicate sync each new file with `SyncData`, then call `Flush` once, so a whole tree costs one drive-cache flush on macOS (ADR 016).

**Lock file.** Production stores take an advisory lock on `<root>/.fsentry.lock` for the duration of each public operation: shared for reads, exclusive for writes (ADR 012) (`flock` / `LockFileEx`, not a busy-wait “write pid and hope”). On acquire, the locker writes an 8-byte unix-nano stamp (a writer also truncates and fsyncs; a reader does not). If a waiter cannot take the lock and the stamp (or mtime if the stamp is missing) is older than the lock timeout, it **steals**: unlink the file, open a new inode, lock that. Default timeout is **10 minutes** (`internal/lock.DefaultTimeout`); `WithLockTimeout` on `New`/`Init` changes it. A crash usually drops the OS lock immediately; steal covers a hung process or a filesystem that keeps the lock. `Init` creates the file. `Drop` unlocks, closes, then removes the root. Hidden; `List` ignores it. This is **on by default**. Unit tests, integration tests, and benchmarks pass `WithNoLockFile()` so they stay fast, isolated, and race-detector-friendly. The exception is tests whose job is locking: those omit the option (or use `WithLockFile()`) and prove two `*DB` handles on the same root cannot enter a write at the same time. Do not spawn extra processes unless a lock test cannot be done with two handles in one process.

**Permissions.** Directories `0755`, files `0666` masked by umask (same idea as old code). Do not chmod through ACLs unless a Windows-only test proves we need `go-acl` again.

---

## Public Go API (this port)

Module: `github.com/HardDie/fsentry`. **One public package:** `fsentry`. Callers import only that. Do not split types into `pkg/fsentry` + constructor in another package (old layout).

```go
db := fsentry.New("path/to/root", fsentry.WithPretty())
if err := db.Init(); err != nil { ... }

ent, err := db.CreateEntry("settings", Settings{Theme: "dark"})
got, err := db.GetEntry[Settings]("settings")
```

**Options**

| Option | Default | Role |
|---|---|---|
| `WithPretty()` | compact JSON | indent with a tab |
| `WithLogger(Logger)` | discard | unexpected failures (Error/Warn); import steps (Debug); `*slog.Logger` fits |
| `WithNoLockFile()` | lock **on** | tests and benchmarks only |
| `WithLockTimeout(d)` | 10 minutes | steal if the lock stamp is older than `d`; `d <= 0` keeps the default |

No global state. Production callers do not pass `WithNoLockFile()`.

**Concrete type `*DB`.** Go **1.27** allows type parameters on methods. Entry and folder payload operations are **methods on `*DB`**, not package-level functions. Do not keep a parallel `data any` API.

**No interface for generic methods.** Go 1.27 still forbids type parameters on interface methods, and a generic method cannot satisfy an interface. Do not export `IFSEntry` (or any interface) that pretends to include `CreateEntry[T]`. Callers take `*DB`. Mock with a real temp-dir store in tests.

```text
(*DB) Init() error
(*DB) Drop() error
(*DB) List(path ...string) (List, error)

(*DB) CreateFolder[T any](name string, data T, path ...string) (FolderInfo[T], error)
(*DB) GetFolder[T any](name string, path ...string) (FolderInfo[T], error)
(*DB) MoveFolder[T any](oldName, newName string, path ...string) (FolderInfo[T], error)
(*DB) UpdateFolder[T any](name string, data T, path ...string) (FolderInfo[T], error)
(*DB) RemoveFolder(name string, path ...string) error
(*DB) DuplicateFolder[T any](srcName, dstName string, path ...string) (FolderInfo[T], error)
(*DB) UpdateFolderNameWithoutTimestamp[T any](oldName, newName string, path ...string) (FolderInfo[T], error)

(*DB) CreateEntry[T any](name string, data T, path ...string) (Entry[T], error)
(*DB) GetEntry[T any](name string, path ...string) (Entry[T], error)
(*DB) MoveEntry[T any](oldName, newName string, path ...string) (Entry[T], error)
(*DB) UpdateEntry[T any](name string, data T, path ...string) (Entry[T], error)
(*DB) DuplicateEntry[T any](srcName, dstName string, path ...string) (Entry[T], error)
(*DB) RemoveEntry(name string, path ...string) error

(*DB) CreateBinary(name string, data []byte, path ...string) error
(*DB) GetBinary(name string, buf []byte, path ...string) ([]byte, error)
(*DB) MoveBinary(oldName, newName string, path ...string) error
(*DB) UpdateBinary(name string, data []byte, path ...string) error
(*DB) RemoveBinary(name string, path ...string) error

(*DB) Export(w io.Writer, path ...string) error
(*DB) Import(r io.Reader, path ...string) error
(*DB) ExportFolder(w io.Writer, name string, path ...string) error
(*DB) ImportFolder(r io.Reader, name string, path ...string) (string, error)
(*DB) ImportWithProgress(r io.Reader, progress func(ImportProgress), path ...string) error
(*DB) ImportFolderWithProgress(r io.Reader, name string, progress func(ImportProgress), path ...string) (string, error)
(*DB) Validate(path ...string) ([]Problem, error)
```

```go
type Entry[T any] struct {
    ID, Name           string
    CreatedAt, UpdatedAt time.Time
    Data               T
}

type FolderInfo[T any] struct {
    ID, Name           string
    CreatedAt, UpdatedAt time.Time
    Data               T
}

type Problem struct {
    Path string      // relative, `/`
    Code ProblemCode // info, json, id, name, bad_name, temp, unexpected
}
```

Inference: `db.CreateFolder("g", myStruct)` and `db.CreateEntry("e", myStruct)` do not need `[T]`. `GetFolder` / `GetEntry` usually need `[T]`: `db.GetFolder[Game]("my_game")`. Escape hatch: `json.RawMessage`. Untyped `nil` payload requires `CreateFolder[any]("x", nil)` (JSON `null`).

Language: `go 1.27` in `go.mod` (generic methods). CI and local toolchain: latest **1.27.x** patch (currently 1.27.1). Do not set `go 1.22` and wait for a newer compiler.

**Return values.** Return structs **by value** (`Entry[T]`, `FolderInfo[T]`, `List`), not pointers, unless an API must distinguish missing from zero (errors do that). `GetBinary` reads into caller `buf` and returns that slice (or a grown one); passing a sized buffer is the zero-alloc path. `buf == nil` is allowed and allocates.

**Semantics**

- `path` is the parent folder chain from the root (IDs or names that map to IDs). Empty `path` is the root.
- Entry/folder `data` is marshaled with `encoding/json` into the envelope `data` field. Use a pointer only if the caller needs `null` vs omit; a zero `T` marshals as that value.
- Create returns the envelope so callers do not need a second Get.
- Move renames on disk (new ID) and updates `id`/`name` inside JSON; bumps `updatedAt` except `UpdateFolderNameWithoutTimestamp`.
- Update replaces `data` and bumps `updatedAt`; does not rename.
- `Export` writes a zip of the directory at `path` (empty = root). Zip paths use `/`. Skip `.fsentry.lock` and write temps (`*.tmp`), on export and on import. Non-root export prefixes entries with that folder's ID (DeckBuilder `ArchiveFolder`). `Import` extracts into `path`; existing files are `ErrExist`; zip-slip is `ErrBadArchive`; failed extract rolls back files this call created.
- `ExportFolder(w, name, path…)` writes one folder and its children. `name` is that folder; `path` is the parent chain (a DeckBuilder game is `ExportFolder(w, gameID, "games")`). The zip's top-level folder is that folder's ID. `ImportFolder(r, name, path…)` extracts that archive as a child of `path` inside an existing store and returns the written folder id. Empty `name` keeps the archive id. A non-empty `name` rewrites the zip root to `NameToID(name)` and updates `.info.json` id/name without bumping timestamps, so an existing folder with the archive id does not collide. The destination id, if it already exists, is `ErrExist` and is left unchanged. Several root folders, a file at the zip root, or a root that is not an id is `ErrBadArchive`. Missing `ExportFolder` source is `ErrNotExist` (same as `GetFolder`).
- `ImportWithProgress` / `ImportFolderWithProgress` are `Import` / `ImportFolder` plus a callback ([ADR 014](docs/architecture/014-import-progress-callback.md)). `ImportProgress{Files, FilesTotal, Bytes, BytesTotal}` counts files (not directories) and their uncompressed size from the zip headers (a rewritten `.info.json` counts its new body). It is called once before the first file, then after each file. It is not called when the archive is refused before extraction. It runs under the write lock, so it must not call the same `*DB`. A nil callback is the plain call.
- `Validate` walks the tree (empty `path` = root) and returns every on-disk defect (`Problem`). It does not repair. Nil slice means the tree matches the contract (IDs, envelopes, no stray files). Walk errors (missing dest, permission) are `err`.

**Errors** (`errors.Is` on package sentinels; OS errors are classified then dropped so `wrap` is zero-alloc):

| Sentinel | When |
|---|---|
| `ErrBadName` | name/id sanitizes to empty or reserved |
| `ErrBadPath` | parent missing (`*BadPathError` names the prefix), not a directory, or path escapes root |
| `ErrExist` | create/move/import target already exists |
| `ErrNotExist` | get/update/remove/move source missing |
| `ErrNotFile` / `ErrNotDirectory` | wrong object kind at that path |
| `ErrFolderCorrupted` | folder dir exists, `.info.json` unreadable or id/name mismatch; also when that folder is a parent path |
| `ErrBadArchive` | zip is invalid, or an entry would extract outside the destination |
| `ErrPermission` | OS permission denied |
| `ErrLock` | lock file open/flock failed |
| `ErrBusy` | `TryLock` while another handle holds the lock (internal; steal path) |
| `ErrInternal` | unexpected OS/JSON failure |

Do not panic on missing files. Do not return `os.ErrNotExist` as the only error; wrap so callers can keep using `fsentry.ErrNotExist` like DeckBuilder uses `fsentry_error.ErrorNotExist`. Keep aliases `ErrorNotExist` = `ErrNotExist` only if a compatibility shim is requested; default to `Err*` names and document the mapping for DeckBuilder.

**Concurrency (two layers)**

1. **In-process:** `sync.RWMutex` on `*DB` (write = Lock, Get/List = RLock). Required because a shared lock-file FD does not serialize goroutines.
2. **Inter-process:** advisory lock on `.fsentry.lock` for every public method. Reads take it shared (`RLock`), writes exclusive (`Lock`). Goroutines on one `*DB` count as one reader: the first takes the OS lock, the last releases it. Default on. Waiters poll `TryLock` / `TryLockShared` (~100ms). Stamp older than `WithLockTimeout` (default 10m) → steal.

Order: mutex first, then flock; reverse on the way out. `WithNoLockFile()` skips layer 2 only.

**Logger.** `slog`-shaped: short lowercase message, then key-value fields; errors as `"err", err` ([ADR 015](docs/architecture/015-structured-logs.md)). Default discards, so call sites never check for nil. Error: unexpected sync, unlock, rollback-remove failures, with `path`. Warn: an import rolled back. Debug: every import step (`import folder: started`, `locked`, `zip read`, `root found`, `targets free`, one `file written` per file, `finished` / `failed` with `step`), plus the cause hidden behind `ErrBadArchive` / `ErrExist`. Do not log payload bytes.

---

## Allocations and benchmarks

Goal: **zero allocations** on paths we control. `encoding/json` will still allocate for arbitrary `T` (maps, slices, strings). That does not excuse extra copies in this library.

**Do**

- Reuse per-`*DB` scratch buffers (path join, `NameToID`, JSON encode) under the mutex; `sync.Pool` only if the mutex-held buffer is not enough.
- `NameToID(dst []byte, name string) []byte` appends into `dst`; public helper may wrap it. Measure with `testing.AllocsPerRun` and keep the append-to-buffer path at **0 allocs**.
- Join paths without `filepath.Join` on the hot path if that allocates; write into the scratch buffer, still using OS separators and `Clean` rules (no `..` escape).
- `GetBinary(name, buf)`: `Read` into `buf`, grow with `append` only when short.
- Return `List` / `Entry[T]` / `FolderInfo[T]` by value. Do not `new` them.
- Success path: no `fmt.Errorf`, no `string(+)` in a loop, no `[]byte(str)` / `string(bytes)` if the bytes are only for I/O.

**Do not**

- Call `json.Marshal` then copy the buffer again; encode into the scratch/pool buffer.
- Intern every ID in a map “for speed” (hidden allocs + memory growth).
- Disable the mutex in benchmarks; **do** use `WithNoLockFile()` so the bench is not measuring `flock`.

**Benchmark files:** `*_bench_test.go` next to the **exported** helpers (no build tag unless OS-specific). `b.ReportAllocs()`. Do not add `Benchmark*` for unexported functions (`wrap`, `mapError`, `mapOS`); keep `testing.AllocsPerRun` in unit tests for those.

| Benchmark | What |
|---|---|
| `CreateFile` / `CreateFolder` | report OS allocs |
| `Write` empty buffer | **0 allocs** |
| `Write` (reused buffer) | **0 allocs** beyond `os.File.Write` |
| `RenameFile` / `RenameFolder` | report OS allocs |
| `NameToID` into a reused buffer | 0 allocs |
| `Read` into a sized buffer | **0 allocs** |
| `OpenRead` / `OpenWrite` / `Close` / `Sync` / `Stat` / `ReadDir` / `RemoveFile` / `RemoveFolder` | report OS allocs |
| `Lock` / `Unlock` | report OS allocs (same FD) |
| `internal/lock` `Lock` / `Unlock` | report OS allocs including stamp write |
| `TryLockShared` / `Unlock`, `internal/lock` `RLock` / `RUnlock` | report OS allocs; read path, no fsync |
| `CreateBinary` / `UpdateBinary` of a fixed `[]byte` | 0 extra besides OS |
| `GetEntry[struct{…}]` of a small fixed struct | report allocs; fight extras outside `json` |
| `List` of a small directory | report allocs (OS `Readdir` will allocate names) |
| `CreateEntry` small struct | report allocs (JSON marshal budget) |

```bash
make bench   # go test -bench=. -benchmem (Makefile uses '^$$' so make does not eat '$')
```

If a change raises allocs/op on `NameToID` or `GetBinary` (sized buf), treat it as a regression. List/JSON benches are recorded so we do not slide silently; do not fail CI on JSON allocs until we have a replacement encoder.

---

## Stack

| Layer | Choice |
|---|---|
| Language | Go **1.27+** (`go 1.27` in `go.mod`; generic methods on `*DB`) |
| Public API | package `fsentry` (`*DB` methods, including `CreateEntry[T]` / `GetEntry[T]`) |
| JSON | `encoding/json` into reused buffers |
| Lock file | `golang.org/x/sys` (`unix.Flock`, Windows `LockFileEx`) |
| Copy folder | `github.com/otiai10/copy` (already used by old fsentry / DeckBuilder) |
| Logging | optional `Logger` interface (`Debug/Info/Warn/Error`); no logrus |
| Tests | `go test -race`; `t.TempDir()`; `WithNoLockFile()` unless testing the lock |

No CGO. No Wails. No HTTP. `internal/` stays importable only from this module.

---

## Build & test

```bash
make help
make test          # go test -race ./...
make test-integration
make bench         # allocs/op; uses WithNoLockFile
make lint          # golangci-lint
make doc PKG=.     # go doc
make doc-all PKG=.
```

First slice: `go test -race ./...` must pass on darwin and linux with Go 1.27.x. Windows behavior (reserved names, ACL) is covered with unit tests for `NameToID` plus build-tagged integration if we keep Windows IO mapping. Do not compile this module with Go 1.26 or older (generic methods are a 1.27 language feature).

---

## Where things live

This file stays lean. **[README.md](README.md)** is the short user entry (what the library is, install, tiny example, status). This file is the agent/implementation spec. Architecture decisions go in **[docs/architecture](docs/architecture/INDEX.md)**. Use cases go in **[docs/use-cases](docs/use-cases/INDEX.md)** only after the code exists.

| If you need… | Read |
|---|---|
| What the library is, install, example | **[README.md](README.md)** |
| Worked examples, GitHub wiki | **[docs/wiki/](docs/wiki/Home.md)** (publish to [fsentry wiki](https://github.com/HardDie/fsentry/wiki)) |
| On-disk format, API, layout | this file |
| Why a decision was made | **[docs/architecture](docs/architecture/INDEX.md)** |
| Consumer that must keep working | `../DeckBuilder/internal/db/` |
| Previous implementation (do not copy tree) | `../fsentry` |

### Intended tree

This is a **library**, not an application. No `cmd/` until someone asks for a CLI. No `package main`.

```text
.
├── Makefile
├── README.md
├── CURSOR.md
├── LICENSE                     # GNU GPL v3
├── go.mod                      # module github.com/HardDie/fsentry; go 1.27
├── example_test.go             # godoc Example* (run by go test)
├── fsentry.go                  # New, options, *DB, Init/Drop/List
├── folder.go                   # folder methods
├── entry.go                    # (*DB) CreateEntry[T], GetEntry[T], …
├── binary.go                   # binary methods (GetBinary into buf)
├── archive.go                  # Export / Import and ExportFolder / ImportFolder
├── validate.go                 # Validate walk, Problem
├── types.go                    # List, Entry[T], FolderInfo[T]
├── errors.go                   # sentinels + Wrap
├── quoted_string.go            # QuotedString for on-disk name
├── doc.go                      # package comment
├── fsentry_test.go             # black-box tests; WithNoLockFile
├── fsentry_bench_test.go       # ReportAllocs
├── lock_integration_test.go    # //go:build integration; lock file on
├── internal/
│   ├── fs/                     # OS adapter: file.go, dir.go, lock_*.go, error_*.go
│   ├── lock/                   # advisory lock file (unix + windows)
│   ├── name/                   # NameToID into []byte
│   └── jsonutil/               # marshal envelope, pretty flag, scratch buf
├── examples/
│   ├── README.md
│   ├── basic/
│   ├── nested/
│   ├── typed/
│   ├── errors/
│   ├── options/
│   ├── mutate/
│   ├── binaries/
│   ├── export-import/
│   ├── validate/
│   └── notebook/
├── integration/                # external package; //go:build integration
├── docs/
│   ├── architecture/
│   ├── use-cases/              # UC files only after the code exists
│   └── wiki/                   # GitHub wiki pages (Home, Getting-Started, …)
└── .github/
    ├── dependabot.yml
    └── workflows/
        └── test.yml
```

**Layout rules**

- Exported surface lives at module root. `internal/` is OS and helpers only.
- Do **not** recreate old `internal/service` + `internal/folder/service` + `internal/repository` triples. One implementation per object kind is enough.
- Tests for public behavior sit next to the public files (`fsentry_test.go`, or `folder_test.go` in package `fsentry_test`). Tests for `NameToID` sit in `internal/name`. Default `New` in tests: `WithNoLockFile()`.
- `examples/` programs must run (`make examples`). They are documentation, not a dump of DeckBuilder.
- Full public-API flow: `integration/` package `integration_test` (`make test-integration`).
- Do not add `pkg/`. Do not add `internal/entity` that duplicates public types.

### Go package documentation (godoc)

Every package must have documentation `go doc` can print.

**Required**

- Package comment (`doc.go`): filesystem-as-database, three object kinds, not a generic file helper.
- Every exported type, func, method, const, var has a comment starting with the name.
- Document `errors.Is` sentinels, folder `path` chains, `WithNoLockFile`, and Go 1.27 generic methods (`Entry[T]` on `*DB`, not on an interface).
- `QuotedString` documents the double-encoded JSON and why it exists (compat).
- Every exported function and method has a runnable godoc example in `example_test.go` (`ExampleNameToID`, `ExampleDB_CreateFolder`, …) with an `Output:` block so `go test` executes it.

**Do not**

- Leave `TODO` or empty `// Foo …` on exports.
- Put DeckBuilder domain names in godoc except as a one-line “used by” mention.
- Put install steps in godoc; those belong in README.

```bash
make doc PKG=.
make doc-all PKG=.
```

### Tests

Every package **must** have unit tests. Integration tests when talking to the real disk.

| Kind | Files | Build tag | Command |
|---|---|---|---|
| Unit | `*_test.go` next to code | none | `make test` |
| Benchmark | `*_bench_test.go` | none | `make bench` |
| Integration (disk) | `*_integration_test.go` | `//go:build integration` | `make test-integration` |

**Rules**

- Table-driven tests. Cover happy path and `ErrBadName`, `ErrBadPath`, `ErrExist`, `ErrNotExist`, reserved Windows names, unicode letters in names, pretty vs compact JSON, nested paths, duplicate folder, list corrupted folder, binary round-trip, typed `GetEntry[T]`.
- Use `t.TempDir()`; never write into the repo as `test/` (old tests did that).
- **`WithNoLockFile()` on every unit, integration, and benchmark store** unless the test is specifically for the lock file.
- Race detector on. Mutex tests: concurrent create of different names under one `*DB` with the lock file off.
- Lock tests (integration): two `*DB` values, same root, lock file **on**; one holds a write while the other must not observe a torn file. Optional second-process test later.
- `testing.AllocsPerRun` for `NameToID` (buffer) and `GetBinary` (sized buf): **0**.
- Integration tests skip nothing on CI: they only need a temp directory.
- Porting is incomplete without tests, godoc, benchmarks for the hot paths, and a use-case file for that behavior.

CI (every push and PR): GitHub Actions [`.github/workflows/test.yml`](.github/workflows/test.yml). Go **1.27.x** from `go.mod`. Linux and macOS: `go test -race ./...` then `go test -tags=integration ./...`. Windows: the same without `-race` (race needs CGO). Ubuntu also runs `gofmt`, `go vet`, `go mod tidy`, `make examples`, and golangci-lint.

### Internal packages

Collapse by **object**, not by layer.

| Old fsentry | This library |
|---|---|
| `main.go` + `pkg/fsentry` + `pkg/fsentry_error` | root `fsentry` |
| `internal/service` + `internal/folder/service` + `internal/repository/folder` | `folder.go` + `internal/fs` |
| `internal/entity` | public `types.go` |
| `internal/utils.NameToID` | `internal/name` (append into `[]byte`) |
| `internal/io` + `internal/fs/storage` | `internal/fs` (one OS adapter) |
| process mutex only | mutex + `internal/lock` |

**Import direction:** public `fsentry` → `internal/fs`, `internal/lock`, `internal/name`, `internal/jsonutil`. Internals must not import the public API in a cycle; they may use stdlib plus `x/sys` and `copy`.

**`internal/fs` owns syscalls.** Other packages do not call `os.OpenFile`, `os.Mkdir`, `os.File.Write`/`WriteAt`/`Read`/`ReadAt`/`Close`/`Sync`/`Truncate`, `os.Rename`, `os.Remove`/`RemoveAll`, `os.ReadDir`, or `os.Stat`. Files follow package `os`: `file.go`, `dir.go`, `lock.go` + `lock_unix.go`/`lock_windows.go`, `error.go` + `mapOS` per GOOS. Stamp/steal live in `internal/lock`.

| Helper | Behavior |
|---|---|
| `CreateFile` | `O_EXCL`, empty write-only handle |
| `OpenRead` / `OpenWrite` | existing file; write truncates, no `O_CREATE` |
| `Write` / `Read` | all bytes / until EOF into caller buf |
| `WriteAt` / `ReadAt` / `Truncate` | offset I/O; short `ReadAt` is success |
| `Close` / `Sync` | handle close / fsync |
| `SyncData` / `Flush` | many-file write: plain fsync each, one `F_FULLFSYNC` at the end on macOS; elsewhere `Sync` each, `Flush` no-op (ADR 016) |
| `CreateFolder` | `Mkdir` only (no parents) |
| `CreateFolderAll` | `MkdirAll` (Init) |
| `RenameFile` / `RenameFolder` | `os.Rename` (no copy) |
| `RemoveFile` | `unlink` only (not rmdir) |
| `RemoveFolder` | `Stat` then recursive `RemoveAll`; missing is `ErrNotExist` |
| `ReadDir` / `Stat` | one directory listing / `FileInfo` |
| `OpenLock` / `Lock` / `TryLock` / `Unlock` | lock file: `O_RDWR\|O_CREATE`; exclusive `flock` / `LockFileEx`; `TryLock` → `ErrBusy` |

Helpers return only: `ErrExist`, `ErrNotExist`, `ErrPermission`, `ErrNotDirectory`, `ErrIsDirectory`, `ErrNoSpace`, `ErrReadOnly`, `ErrLock`, `ErrBusy`, `ErrInternal`. The OS error is classified then dropped (`wrap` is zero-alloc). Higher code `errors.Is` those sentinels; it does not inspect `syscall.Errno`. `mapOS` is split `error_unix.go` / `error_windows.go`. `internal/lock` opens the file, writes the stamp (`stamp.go`), polls `TryLock`, and steals after `DefaultTimeout`.

---

## Key facts to keep in mind

- **This is a library.** If you are about to add `main()`, HTTP, or a game type, stop.
- **Disk format is the API.** A user can zip the root and copy it. Do not store truth only in memory.
- **DeckBuilder is the compatibility test.** On-disk trees stay readable. Call sites change: `db.GetEntry[Settings]("settings")` instead of `GetEntry` + `json.Unmarshal`. Folders/binaries keep method names.
- **IDs are filesystem names; names are display strings.** Never put unsanitized user text in a path.
- **`.info.json` is not an entry.** List must not return it as `Entries`. Same for `.fsentry.lock`.
- **Cards in DeckBuilder are not entries.** They are a map inside the `cards` folder payload plus per-id binaries. This library still has no card type.
- **Entries and folders are `Entry[T]` / `FolderInfo[T]` on `*DB` methods (Go 1.27).** No `data any` on those APIs. No `IFSEntry` interface: generic methods cannot be interface methods.
- **Finish `List`.** Returning `nil, nil` (old rewrite) is a bug.
- **Timestamps are UTC `time.Time` in the public struct.** Pointers were a leftover; do not export them.
- **Pretty JSON is optional** and must not change semantics.
- **Lock file on in apps, off in tests.** Two processes, one root, without the lock is unsupported.
- **Zero extra allocs on `NameToID` and buffered `GetBinary`.** Benchmark those. JSON will allocate; do not add a second copy on top.
- **Smallest correct implementation.** One mutex, one lock file, one FS adapter, three object files. No repository/service/entity sandwich.

---

## Agent working agreements

- Match Go style: small functions, `errors.Is`, `slog`-shaped logger interface, no init() side effects.
- Keep this file updated when the on-disk format, exported methods, or directory layout change.
- **Keep [README.md](README.md) short.** Update it in the same change when install, example, or status change. Do not dump this file into the README.
- **Use cases only after code exists.** Add `docs/use-cases/uc-NN-….md` from the template when a behavior lands; set the row to Done in `docs/use-cases/INDEX.md`. Do not invent UC files for unimplemented methods.
- **Godoc on every package.** Verify with `go doc -all` before calling a package done.
- **Tests on every package.** Unit always; integration when hitting disk; benchmarks for hot paths. CI must stay green. Tests use `WithNoLockFile()` except lock tests.
- **New core decisions get an ADR** in `docs/architecture/` (next number, update INDEX). Do not leave accepted decisions only in chat.
- Prefer finishing one object kind (folder or entry or binary) end-to-end over a large rewrite.
- Do not copy files from `../fsentry` wholesale. Read them, then write the new tree.
- Do not add DeckBuilder types to this module.
- If a change would break reading existing `.info.json` / `*.json` / `*.bin` trees, it needs an explicit request and an ADR.

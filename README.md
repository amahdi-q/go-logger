# go-logger

[![Go Reference](https://pkg.go.dev/badge/github.com/amahdi-q/go-logger.svg)](https://pkg.go.dev/github.com/amahdi-q/go-logger)
[![Tests](https://github.com/amahdi-q/go-logger/actions/workflows/test.yml/badge.svg)](https://github.com/amahdi-q/go-logger/actions/workflows/test.yml)

Human-readable text log files for Go applications, organised by **area, year and month**, with **one file per day**.

```
C:\PIELogs\
├── Roles\
│   └── 2026\
│       └── 12\
│           ├── roles_2026-12-07.txt
│           └── roles_2026-12-08.txt
└── Users\
    └── 2026\
        └── 12\
            └── users_2026-12-08.txt
```

- **One file per area per day:** info, warnings and errors all in the same file.
- **Date and time on every line.**
- **Entries with a title** (e.g. `NEW ROLE`), written in one piece, so concurrent requests never mix their lines.
- **Files are never deleted** unless you choose a retention period (`KeepDays`).
- **Masking** for sensitive values (card numbers, national IDs …).
- Works on **Windows and Linux**, safe for concurrent use, **no dependencies** (standard library only).

## Install

```bash
go get github.com/amahdi-q/go-logger@latest
```

Requires Go 1.22 or newer.

## Quick start

```go
package main

import (
	"log"

	logger "github.com/amahdi-q/go-logger"
)

func main() {
	lg, err := logger.New(logger.Config{
		Dir: `C:\PIELogs`, // or "/var/log/myapp"
	})
	if err != nil {
		log.Fatal(err)
	}
	defer lg.Close()

	roles, err := lg.Folder("Roles")
	if err != nil {
		log.Fatal(err)
	}

	// a single line, written straight away
	roles.Info("Roles service started")

	// a titled entry, written in one piece when End is called
	e := roles.Entry("New role (request 9f2c4a1e)")
	defer e.End()
	e.Field("By", "Ali Mahdi")
	e.Field("Role name", "Finance Viewer")
	e.Info("Role created, id 8")
}
```

The package name is `logger`; the alias in the import is optional but makes it explicit.

## What the file looks like

`C:\PIELogs\Roles\2026\12\roles_2026-12-08.txt`

```
[08/12/2026 15:32:14] INFO  Roles service started
================================================================================
[08/12/2026 15:32:14] NEW ROLE (REQUEST 9F2C4A1E)
================================================================================
[08/12/2026 15:32:14] INFO  By: Ali Mahdi
[08/12/2026 15:32:14] INFO  Role name: Finance Viewer
[08/12/2026 15:32:14] INFO  Code: FINANCE_VIEWER
[08/12/2026 15:32:14] INFO  Role created, id 8

================================================================================
[08/12/2026 15:32:14] NEW ROLE (REQUEST B71D03AA)
================================================================================
[08/12/2026 15:32:14] INFO  By: Sara Ali
[08/12/2026 15:32:14] INFO  Role name: Finance Viewer
[08/12/2026 15:32:14] ERROR Could not save role: a role with this name already exists
```

## Writing logs

Get a `Writer` once per area and keep it (for example in your service struct):

```go
users, err := lg.Folder("Users")          // Users/2026/12/users_2026-12-08.txt
stc, err   := lg.Folder("Services/STC")   // Services/STC/2026/12/stc_2026-12-08.txt
```

Folder names may use letters, digits, spaces, `_`, `-` and `.`, with `/` between levels.

**Single lines** are written immediately:

| Method | Writes |
| --- | --- |
| `Info`, `Infof` | `[time] INFO  …` |
| `Warn`, `Warnf` | `[time] WARN  …` |
| `Error`, `Errorf` | `[time] ERROR …` |
| `Debug`, `Debugf` | `[time] DEBUG …` |
| `Field(label, value)` | `[time] INFO  label: value` (masked if `Mask` is set) |

**Entries** group the lines of one action under a title:

```go
e := users.Entry("New user")
defer e.End()                // always call End, or nothing is written

e.Field("By", actor)
e.Field("Email", email)
e.Payload("Request", body)   // multi-line text (JSON, XML …), indented
if err != nil {
	e.Errorf("Could not create user: %v", err)
	return err
}
e.Info("User created")
```

An entry is kept in memory and written to the file in one go by `End`, so two requests
running at the same time produce two clean blocks, never interleaved lines.
Calling `End` twice is safe; lines added after `End` are ignored.

## Configuration

Only `Dir` is required.

| Field | Default | Meaning |
| --- | --- | --- |
| `Dir` | *(required)* | Root folder for all log files. Created if missing. |
| `DirLayout` | `{folder}/{yyyy}/{mm}` | Folder path under `Dir`. |
| `FileName` | `{name}_{yyyy}-{mm}-{dd}` | File name without extension. |
| `FileExt` | `.txt` | File extension. |
| `TimeFormat` | `02/01/2006 15:04:05` | Go time layout at the start of each line (dd/mm/yyyy). |
| `Location` | `time.Local` | Time zone for line times and date folders. |
| `MinLevel` | `LevelDebug` | Lines below this level are dropped. |
| `KeepDays` | `0` | **0 = never delete.** Otherwise delete files not written to for this many days. |
| `CleanupEvery` | `1h` | How often old files are checked when `KeepDays > 0`. |
| `Mask` | none | Function applied to every `Field` value. |
| `OnError` | print to stderr | Called when a line can't be written (disk full, no permission …). |

**Tokens** for `DirLayout` and `FileName`:

| Token | Example | Meaning |
| --- | --- | --- |
| `{folder}` | `Services/STC` | The folder name passed to `Folder` |
| `{name}` | `stc` | Last part of the folder name, lower case |
| `{yyyy}` `{mm}` `{dd}` | `2026` `12` `08` | Date |
| `{hh}` | `15` | Hour (for one file per hour) |

Examples:

```go
// one folder per day instead of per month: Roles/2026/12/08/roles_2026-12-08.txt
logger.Config{Dir: dir, DirLayout: "{folder}/{yyyy}/{mm}/{dd}"}

// everything for the app in one daily file: App/2026/12/app_2026-12-08.txt
app, _ := lg.Folder("App")
```

## Keeping or deleting old files

By default **nothing is ever deleted**.

```go
logger.Config{Dir: dir}                // keep forever (default)
logger.Config{Dir: dir, KeepDays: 90}  // delete files not written to for 90 days
```

With `KeepDays` set, a background job runs when the logger starts and then every
`CleanupEvery`. It also removes folders left empty. Call `Close` when your program ends to stop it.

Safety rules of the cleanup:

- it only deletes **regular files ending in `FileExt`** (`.txt` by default) **inside `Dir`**;
- other files, symbolic links and `Dir` itself are never touched;
- a file's age is the time it was **last written to**.

You can also run it yourself: `deleted := lg.Cleanup()`.

## Time zone

Line times and the date in folder and file names use `Location`:

```go
import _ "time/tzdata" // include time zone data (needed on Windows)

bahrain, err := time.LoadLocation("Asia/Bahrain")
lg, err := logger.New(logger.Config{Dir: dir, Location: bahrain})
```

## Hiding sensitive values

```go
logger.Config{
	Dir: dir,
	Mask: func(label, value string) string {
		if label == "CPR" && len(value) > 3 {
			return strings.Repeat("*", len(value)-3) + value[len(value)-3:]
		}
		return value
	},
}
// users.Field("CPR", "880112345")  ->  CPR: ******345
```

Never log passwords, tokens or full card numbers.

## Errors

Logging never panics and never returns errors to your code: a failed write calls `Config.OnError`
(by default it prints to stderr) and your request carries on. `New` and `Folder` return errors
for invalid configuration or folder names.

## Performance notes

Each line (or each entry) opens the file, appends and closes it. This keeps files readable and
movable while the program runs, and is fast enough for typical business applications.
For very high volumes (thousands of lines per second), batch related lines in an `Entry`.

## Versioning

This module follows [semantic versioning](https://semver.org). Pin a version in your projects:

```bash
go get github.com/amahdi-q/go-logger@v1.0.0
```

## License

[MIT](LICENSE)

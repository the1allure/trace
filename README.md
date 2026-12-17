# `trace` — Caller-Aware, Auto-Rotating Go Logger

`trace` is a lightweight, thread-safe logging utility for Go that captures call-stack metadata (file, function, and line number), prints color-coded output to the terminal via [`https://github.com`](https://github.com), and persists logs to disk in automatically rotating hourly directories.

---

## Features

- **Automatic Caller Metadata:** Uses `runtime.Callers` to automatically prepend the calling filename, function name, and line number to every log entry.
- **Colorized Console Output:** Prints errors in **Red** and informational traces in **Yellow** to standard output.
- **Hourly Log Rotation:** Automatically organizes and rotates log files into hierarchical timestamped folders (`<logDir>/<Year>/<Month>/<Day>/<Hour>.log`).
- **Thread-Safe Concurrency:** Uses `sync.RWMutex` and a background ticker goroutine so concurrent goroutines can log safely without file corruption.
- **Zero-Setup Default Singleton:** Ready to use immediately via `trace.Trace(...)`, or instantiable as isolated `Tracer` instances with custom directories and verbosity settings.
- **Context Inspection Utility:** Includes `PrintContextInternals` for debugging nested `context.Context` values during development.

---

## Installation

1. Place the `trace` package inside your project (e.g., `./internal/trace` or `./pkg/trace`).
2. Install the color dependency:

```bash
go get https://github.com/the1allure/trace
```

---

## Quick Start (Default Singleton)

When imported, `trace` automatically initializes a default tracer writing to `./data/logs` with `verbose` mode enabled.

```go
package main

import (
	"errors"
	"github.com/the1allure/trace"
)

func main() {
	// Informational trace (prints in yellow & writes to disk)
	trace.Trace("Application started successfully", nil)

	// Error trace (prints in red & writes error details to disk)
	err := errors.New("connection refused on port 5432")
	trace.Trace("Failed to connect to database", err)
}
```

### Terminal Output
```text
main.go:->[main.main]:11|Application started successfully
main.go:->[main.main]:15|Failed to connect to database
```

---

## Custom `Tracer` Instances

For services or modules that require separate log directories, quieter production output (`verbose = false`), or controlled lifecycle cleanup, instantiate a dedicated `Tracer`:

```go
package main

import (
	"errors"
	"log"
	"github.com/the1allure/trace"
)

func main() {
	// verbose = false suppresses standard logs and only records errors
	workerTracer, err := trace.NewTracer("./var/logs/worker", false)
	if err != nil {
		log.Fatalf("Failed to initialize tracer: %v", err)
	}
	// Ensure background rotation goroutine and open file handle are closed on exit
	defer workerTracer.Close()

	// Ignored because verbose is false
	workerTracer.Trace("Polling queue...", nil)

	// Logged and printed in red because an error is present
	workerTracer.Trace("Job processing failed", errors.New("invalid payload"))
}
```

---

## Log Storage & File Structure

Logs are automatically partitioned by date and rotated every hour. A background goroutine checks the current timestamp every **1 minute** (`logInterval`) and opens a new file as soon as the hour rolls over.

### Directory Layout
```text
data/
└── logs/
    └── 2026/
        └── December/
            └── 17/
                ├── 0.log
                ├── 1.log
                └── 14.log
```

- **Default Root Path:** `./data/logs`
- **Path Pattern:** `<logDir>/<Year>/<Month>/<Day>/<Hour>.log` (e.g., `./data/logs/2026/December/17/14.log`)
- **File Permissions:** Directories are created with `os.ModePerm` (`0777` before umask) and log files are opened in append mode (`os.O_APPEND | os.O_CREATE`) with `0644` permissions.

### Log File Format
Each file entry includes a `[LOG]:` or `[ERROR]:` prefix, standard Go logger timestamp, caller location, and message:

```text
[LOG]:2026/12/17 14:05:12 trace.go:88: main.go:->[main.main]:11|Application started successfully

[ERROR]:2026/12/17 14:05:12 trace.go:88: main.go:->[main.main]:15|Failed to connect to database
connection refused on port 5432
```

---

## When to Use `trace`

| Scenario | Recommended Setup | Why |
| :--- | :--- | :--- |
| **CLI Tools & Local Development** | `trace.Trace(msg, err)` | Immediate color-coded console feedback with exact file/line numbers and zero boilerplate. |
| **Background Workers & Cron Jobs** | `NewTracer("./logs/jobs", false)` | Isolates job logs from main application logs and suppresses noisy info logs in production while still capturing errors. |
| **Debugging Call Flows** | `trace.Trace("checkpoint reached", nil)` | Eliminates manually typing function names or line numbers when tracing execution paths across packages. |
| **Low-Traffic / Medium-Throughput Apps** | Default or Custom `Tracer` | Automatically splits logs into manageable hourly files without external logrotate daemons. |

---

## Context Debugging (`PrintContextInternals`)

`trace` includes a reflection helper to inspect unexported key-value pairs stored inside a pointer-backed `context.Context` (such as `context.WithValue` chains):

```go
ctx := context.WithValue(context.Background(), "request_id", "req-98765")
trace.PrintContextInternals(ctx, false)
```

> **Warning:** `PrintContextInternals` uses `reflect` and `unsafe.Pointer` to read unexported struct fields. It expects a pointer to a struct (such as `*context.valueCtx`) and will panic if passed `nil` or a non-pointer context (like `context.Background()` directly). Restrict its use to local debugging rather than production hot paths.

---

## API Reference

| Function / Method | Description |
| :--- | :--- |
| `trace.Trace(msg string, x error) string` | Logs a message (and optional error) using the global `defaultTracer`. Returns the formatted trace string. |
| `trace.NewTracer(logDir string, verbose bool) (*Tracer, error)` | Creates a new `Tracer`, initializes the current hour's log file, and starts the background rotation worker. |
| `(t *Tracer) Trace(msg string, x error) string` | Logs a message (and optional error) using a specific `Tracer` instance. |
| `(t *Tracer) Close() error` | Stops the background rotation goroutine and closes the active `*os.File` handle. |
| `trace.PrintContextInternals(ctx interface{}, inner bool)` | Recursively prints unexported fields of a pointer-backed `context.Context` to stdout. |


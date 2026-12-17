// Declares this file as part of the 'trace' package, intended to be imported as a reusable logging utility.
package trace

import (
	// Standard library package for formatted I/O (used here to build log strings and print warnings).
	"fmt"
	// Standard library logging package (used for the internal xLogger field).
	"log"
	// Provides OS-level functionality for file creation, file handles (*os.File), and directory operations.
	"os"
	// Used to extract base filenames and function names from full file paths (e.g., filepath.Base).
	"path/filepath"
	// [UNUSED] Imported for runtime reflection, likely intended for inspecting struct fields (see fcontext/fkey/fvalue constants below).
	"reflect"
	// Used to inspect the call stack (runtime.Callers) to find the file, function, and line number where Trace was invoked.
	"runtime"
	// Provides mutual exclusion locks (sync.RWMutex) to make file access safe across concurrent goroutines.
	"sync"
	// Used for time durations (logInterval = 1 * time.Minute) and scheduling periodic log path checks.
	"time"
	// [UNUSED] Imported for low-level memory operations, likely intended to read unexported struct fields alongside 'reflect'.
	"unsafe"

	// Third-party ANSI terminal color library used to print red errors and yellow info logs to stdout.
	"github.com/fatih/color"
)

const (
	// Format string for log lines: "<filename>:->[<function>]:<line>|<message>\n"
	placeholder = "%s:->[%s]:%d|%v\n"
	// Fallback file path if dynamic log path generation fails.
	defaultPath = "./data/logs/log.log"
	// Prefix tag written to log files when an error is present.
	xflag = "[ERROR]:"
	// Prefix tag written to log files for standard informational traces.
	lflag = "[LOG]:"
	// Format string intended for hierarchical timestamped log paths (e.g., "year/month/day/hour/minute.log").
	fstamp = "%v/%v/%v/%v/%v.log"
	// Default root directory where log files will be stored.
	tracedir = "./data/logs"

	// Error message prefix when writing to the log file fails.
	defaultX = "Could not log to file:"
	// Error message template when creating the log directory fails.
	dirX = "failed to create the directory: %v"
	// Error message template when creating the log file fails.
	fileX = "failed to create the file: %v"
	// Error/warning message indicating an empty context value (likely for an unshown struct-dumping helper).
	xcontext = "context is empty (int)"

	// Format templates intended for a struct-inspection/reflection feature (not yet implemented in this snippet).
	fcontext = "\nFields for %s.%s\n"
	fkey     = "field name: %+v\n"
	fvalue   = "value: %+v\n"
	// Defines how often the background goroutine checks if a new log file path needs to be created (every 1 minute).
	logInterval = 1 * time.Minute
)

// Tracer encapsulates the logging state, file handles, and concurrency controls.
type Tracer struct {
	// Read/Write mutex to prevent race conditions when rotating or writing to logFile.
	mu sync.RWMutex
	// Flag controlling whether non-error (informational) logs are printed and written to disk.
	verbose bool
	// Root directory path for storing logs.
	logDir string
	// The currently active full file path being written to.
	loggerPath string
	// Standard Go logger instance (likely initialized inside the unshown autoLoggerFile method).
	xLogger *log.Logger
	// Active OS file descriptor for the current log file.
	logFile *os.File
	// Channel used to signal the background schedulePathCheck goroutine to terminate cleanly on Close().
	stopChan chan struct{}
}

// Package-level singleton instance so callers can use trace.Trace(...) without instantiating a Tracer manually.
var defaultTracer *Tracer

// Automatically runs when the package is imported to initialize the singleton defaultTracer.
func init() {
	var err error
	// Initializes defaultTracer pointing to "./data/logs" with verbose mode enabled.
	defaultTracer, err = NewTracer(tracedir, true)
	if err != nil {
		// Fails gracefully by printing a warning to stdout rather than panicking if disk logging cannot be set up.
		fmt.Printf("Warning: failed to initialize default tracer: %v\n", err)
	}
}

// NewTracer constructs a Tracer, initializes its initial log file, and launches a background rotation worker.
func NewTracer(logDir string, verbose bool) (*Tracer, error) {
	// Allocates and populates the Tracer struct with an unbuffered stop channel.
	t := &Tracer{
		logDir:   logDir,
		verbose:  verbose,
		stopChan: make(chan struct{}),
	}

	// [External Method] Expected to compute the timestamped file path, create directories, and open t.logFile.
	if err := t.autoLoggerFile(); err != nil {
		return nil, err
	}

	// [External Method] Starts a background goroutine (likely using time.NewTicker(logInterval)) to rotate log files.
	go t.schedulePathCheck()
	// Returns the initialized Tracer pointer.
	return t, nil
}

// Close gracefully shuts down the background worker and closes the open file handle.
func (t *Tracer) Close() error {
	// Broadcasts a close signal to stop the schedulePathCheck goroutine.
	close(t.stopChan)
	// Acquires an exclusive write lock so no active log writes happen while closing the file.
	t.mu.Lock()
	// Ensures the mutex is unlocked when the function exits.
	defer t.mu.Unlock()
	// Checks if a file handle is currently open.
	if t.logFile != nil {
		// Flushes and closes the underlying OS file descriptor.
		err := t.logFile.Close()
		// Sets the pointer to nil to prevent double-close errors.
		t.logFile = nil
		return err
	}
	return nil
}

// Trace captures caller metadata, prints color-coded output to the console, and writes to the log file.
func (t *Tracer) Trace(msg string, x error) string {
	// Allocates a slice to hold up to 15 program counters (memory addresses) from the call stack.
	pc := make([]uintptr, 15)
	// Captures the call stack, skipping 2 frames (runtime.Callers itself and t.Trace) to find the caller.
	n := runtime.Callers(2, pc)
	// Converts the raw program counters into human-readable stack frames.
	frames := runtime.CallersFrames(pc[:n])
	// Retrieves the immediate caller's frame (the first frame after skipping 2).
	frame, _ := frames.Next()

	// Strips the directory path, keeping only the source file name (e.g., "main.go").
	file := filepath.Base(frame.File)
	// Strips the full package path, keeping only the package.Function name.
	function := filepath.Base(frame.Function)

	// Formats the trace string using the constant template: "file:->[func]:line|msg\n".
	traceln := fmt.Sprintf(placeholder, file, function, frame.Line, msg)

	// Checks if an error was passed into Trace.
	if x != nil {
		// Prints the formatted trace line in red to the terminal.
		color.Red(traceln)
		// [External Method] Writes the error log entry and error details to disk using t.mu locking.
		t.logX(xflag, traceln, x)
	} else {
		// If no error was passed, only log if verbose mode is enabled on this Tracer instance.
		if t.verbose {
			// Prints the formatted trace line in yellow to the terminal.
			color.Yellow(traceln)
			// [External Method] Writes the informational log entry to disk.
			t.logToFile(lflag, traceln)
		}
	}

	// Returns the formatted string so the caller can reuse it if desired.
	return traceln
}

// Package-level Trace wraps defaultTracer so users can call trace.Trace(...) directly.
func Trace(msg string, x error) string {
	// Guards against nil pointer dereference if init() failed to create defaultTracer.
	if defaultTracer == nil {
		return ""
	}
	// Note: The comment below mentions skip=3, which would be needed if this delegated to defaultTracer.Trace().
	// Because the logic is duplicated inline here instead, skip=2 accurately points to the caller of trace.Trace().
	pc := make([]uintptr, 15)
	n := runtime.Callers(2, pc)
	frames := runtime.CallersFrames(pc[:n])
	frame, _ := frames.Next()

	file := filepath.Base(frame.File)
	function := filepath.Base(frame.Function)

	traceln := fmt.Sprintf(placeholder, file, function, frame.Line, msg)

	if x != nil {
		color.Red(traceln)
		defaultTracer.logX(xflag, traceln, x)
	} else {
		if defaultTracer.verbose {
			color.Yellow(traceln)
			defaultTracer.logToFile(lflag, traceln)
		}
	}

	return traceln
}
// Formats an error log entry by concatenating the trace message and the error value, then writes it to disk.
func (t *Tracer) logX(flag, msg string, x error) {
	// Note: Since 'msg' already ends with '\n' (from placeholder), 'x' will appear on the line below 'msg'.
	logmsg := fmt.Sprintf("%s%s", msg, x)
	// Delegates to logToFile using the "[ERROR]:" flag.
	t.logToFile(flag, logmsg)
}

// Acquires a lock, ensures the active log file matches the current hour, and writes the formatted log line.
func (t *Tracer) logToFile(flag, msg string) {
	// Acquires an exclusive write lock so concurrent goroutines cannot corrupt the file or swap t.logFile mid-write.
	t.mu.Lock()
	// Releases the lock automatically when logToFile returns.
	defer t.mu.Unlock()

	// Verifies that t.logFile is open and still points to the current hour's file path before writing.
	if err := t.autoLoggerFileLocked(); err != nil {
		// Falls back to printing an error to stdout if the log file cannot be opened or rotated.
		fmt.Printf("Could not render log path: %v\n", err)
		return
	}

	// Lazily initializes t.xLogger if it is somehow nil, configuring date, time, and short caller file flags.
	if t.xLogger == nil {
		t.xLogger = log.New(t.logFile, "", log.Ldate|log.Ltime|log.Lshortfile)
	}

	// Sets the line prefix ("[LOG]:" or "[ERROR]:") right before writing.
	t.xLogger.SetPrefix(flag)
	// Writes the final log entry to the underlying file (appending a newline automatically).
	t.xLogger.Println(msg)
}

// Thread-safe public/internal wrapper that locks t.mu before checking or rotating the log file.
func (t *Tracer) autoLoggerFile() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.autoLoggerFileLocked()
}

// Core log rotation logic. Assumes the caller ALREADY holds t.mu.Lock().
func (t *Tracer) autoLoggerFileLocked() error {
	// Captures the current local timestamp.
	now := time.Now()
	// Builds an hourly path using fstamp ("%v/%v/%v/%v/%v.log"): e.g., "./data/logs/2026/December/17/3.log".
	fpath := fmt.Sprintf(fstamp, t.logDir, now.Year(), now.Month(), now.Day(), now.Hour())

	// Fast-path: if the target hourly path hasn't changed and the file handle is open, do nothing.
	if fpath == t.loggerPath && t.logFile != nil {
		return nil
	}

	// If an older log file was open (e.g., from the previous hour), close it before opening the new one.
	if t.logFile != nil {
		t.logFile.Close()
	}

	// Extracts the parent directory path (e.g., "./data/logs/2026/December/17").
	dir := filepath.Dir(fpath)
	// Recursively creates any missing parent directories with 0777 (subject to umask) permissions.
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return fmt.Errorf(dirX, err)
	}

	// Opens the log file for write-only appending, creating it if it doesn't exist with -rw-r--r-- permissions.
	file, err := os.OpenFile(fpath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf(fileX, err)
	}

	// Updates the Tracer's active file handle, path tracker, and standard logger destination.
	t.logFile = file
	t.loggerPath = fpath
	t.xLogger = log.New(t.logFile, "", log.Ldate|log.Ltime|log.Lshortfile)

	return nil
}

// Background worker loop launched by NewTracer to proactively rotate log files every minute.
func (t *Tracer) schedulePathCheck() {
	// Creates a ticker firing every logInterval (1 minute).
	ticker := time.NewTicker(logInterval)
	// Ensures the ticker's internal channel and resources are released when the goroutine exits.
	defer ticker.Stop()
	for {
		select {
		// Fires every minute to check if the hour rolled over so a new log file is pre-created.
		case <-ticker.C:
			if err := t.autoLoggerFile(); err != nil {
				fmt.Printf("Ticker Error: %v\n", err)
			} else {
				// Commented-out self-trace (calling t.Trace here would log every minute even when idle).
				// t.Trace("Applied log file update.", nil)
			}
		// Exits the loop and terminates the goroutine cleanly when t.Close() closes stopChan.
		case <-t.stopChan:
			return
		}
	}
}

// Legacy no-op function preserved so older callers invoking trace.SchedulePathCheck() still compile.
func SchedulePathCheck() {
	// The defaultTracer already has its own scheduler.
}

// Debugging utility that uses reflection and unsafe pointers to inspect unexported fields inside a context.Context.
func PrintContextInternals(ctx interface{}, inner bool) {
	// Dereferences the pointer inside 'ctx' to access its underlying struct value and type metadata.
	// Note: Panics if 'ctx' is nil or is not a pointer.
	contextValues := reflect.ValueOf(ctx).Elem()
	contextKeys := reflect.TypeOf(ctx).Elem()

	// Prints the package path and struct name once at the top level (skipped during recursive calls).
	if !inner {
		fmt.Printf(fcontext, contextKeys.PkgPath(), contextKeys.Name())
	}

	// Verifies that the dereferenced type is actually a struct.
	if contextKeys.Kind() == reflect.Struct {
		// Iterates over every exported and unexported field in the struct.
		for i := 0; i < contextValues.NumField(); i++ {
			reflectValue := contextValues.Field(i)
			// Bypasses Go's unexported field restriction by creating a new addressable reflect.Value
			// pointing directly to the field's memory address via unsafe.Pointer.
			reflectValue = reflect.NewAt(reflectValue.Type(), unsafe.Pointer(reflectValue.UnsafeAddr())).Elem()

			reflectField := contextKeys.Field(i)

			// If the struct embeds a parent 'Context' field (standard in context.valueCtx / timerCtx), recurse into it.
			if reflectField.Name == "Context" {
				PrintContextInternals(reflectValue.Interface(), true)
			} else {
				// Prints the field's name and its extracted value.
				fmt.Printf(fkey, reflectField.Name)
				fmt.Printf(fvalue, reflectValue.Interface())
			}
		}
	} else {
		// Fallback message if the dereferenced value is not a struct (e.g., context.emptyCtx which is an int).
		fmt.Println(xcontext)
	}
}


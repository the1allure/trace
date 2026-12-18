package trace

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/fatih/color"
)

//
//

const (
	// Removed trailing '\n' so fmt.Println / log.Println do not create double blank lines
	placeholder = "%s:→ [%s]:%d|%v"
	defaultPath = "./data/logs/log.log"
	xflag       = "[ERROR]:"
	lflag       = "[LOG]:"
	// Zero-padded numeric format for chronological directory & file sorting: <dir>/2026/12/18/06.log
	fstamp   = "%s/%04d/%02d/%02d/%02d.log"
	tracedir = "./data/logs"

	defaultX = "Could not log to file:"
	dirX     = "failed to create the directory: %v"
	fileX    = "failed to create the file: %v"
	xcontext = "context has no inspectable struct fields"

	fcontext    = "\nFields for %s.%s\n"
	fkey        = "field name: %+v\n"
	fvalue      = "value: %+v\n"
	logInterval = 1 * time.Minute
)

// Tracer encapsulates the logging state and logic.
type Tracer struct {
	mu         sync.RWMutex
	verbose    bool
	logDir     string
	loggerPath string
	xLogger    *log.Logger
	logFile    *os.File
	stopChan   chan struct{}
	closeOnce  sync.Once
}

var defaultTracer *Tracer

func init() {
	var err error
	defaultTracer, err = NewTracer(tracedir, true)
	if err != nil {
		fmt.Printf("Warning: failed to initialize default tracer: %v\n", err)
	}
}

// NewTracer creates a new Tracer instance and starts the background path checker.
func NewTracer(logDir string, verbose bool) (*Tracer, error) {
	t := &Tracer{
		logDir:   logDir,
		verbose:  verbose,
		stopChan: make(chan struct{}),
	}

	if err := t.autoLoggerFile(); err != nil {
		return nil, err
	}

	go t.schedulePathCheck()
	return t, nil
}

// Close safely releases resources held by the tracer and is idempotent.
func (t *Tracer) Close() error {
	var closeErr error
	t.closeOnce.Do(func() {
		close(t.stopChan)
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.logFile != nil {
			closeErr = t.logFile.Close()
			t.logFile = nil
		}
	})
	return closeErr
}

// Trace logs the message and optional error with caller information.
func (t *Tracer) Trace(msg string, x error) string {
	return t.traceWithSkip(msg, x, 3)
}

// Package-level Trace using the default tracer.
func Trace(msg string, x error) string {
	if defaultTracer == nil {
		return ""
	}
	return defaultTracer.traceWithSkip(msg, x, 3)
}

func (t *Tracer) traceWithSkip(msg string, x error, skip int) string {
	pc := make([]uintptr, 15)
	n := runtime.Callers(skip, pc)
	frames := runtime.CallersFrames(pc[:n])
	frame, _ := frames.Next()

	file := filepath.Base(frame.File)
	function := filepath.Base(frame.Function)

	traceln := fmt.Sprintf(placeholder, file, function, frame.Line, msg)

	if x != nil {
		fmt.Println(color.RedString(traceln))
		t.logX(xflag, traceln, x)
	} else if t.verbose {
		fmt.Println(color.YellowString(traceln))
		t.logToFile(lflag, traceln)
	}

	return traceln
}

func (t *Tracer) logX(flag, msg string, x error) {
	logmsg := fmt.Sprintf("%s | error: %v", msg, x)
	t.logToFile(flag, logmsg)
}

func (t *Tracer) logToFile(flag, msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.autoLoggerFileLocked(); err != nil {
		fmt.Printf("Could not render log path: %v\n", err)
		return
	}

	if t.xLogger == nil {
		// Removed log.Lshortfile so it doesn't redundantly log "trace.go:<line>"
		t.xLogger = log.New(t.logFile, "", log.Ldate|log.Ltime)
	}

	t.xLogger.SetPrefix(flag)
	t.xLogger.Println(strings.TrimRight(msg, "\r\n"))
}

func (t *Tracer) autoLoggerFile() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.autoLoggerFileLocked()
}

func (t *Tracer) autoLoggerFileLocked() error {
	now := time.Now()
	fpath := fmt.Sprintf(fstamp, t.logDir, now.Year(), int(now.Month()), now.Day(), now.Hour())

	if fpath == t.loggerPath && t.logFile != nil {
		return nil
	}

	if t.logFile != nil {
		_ = t.logFile.Close()
		t.logFile = nil
	}

	dir := filepath.Dir(fpath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf(dirX, err)
	}

	file, err := os.OpenFile(fpath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf(fileX, err)
	}

	t.logFile = file
	t.loggerPath = fpath
	t.xLogger = log.New(t.logFile, "", log.Ldate|log.Ltime)

	return nil
}

func (t *Tracer) schedulePathCheck() {
	ticker := time.NewTicker(logInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := t.autoLoggerFile(); err != nil {
				fmt.Printf("Ticker Error: %v\n", err)
			}
		case <-t.stopChan:
			return
		}
	}
}

// SchedulePathCheck is kept for backward compatibility.
func SchedulePathCheck() {}

// PrintContextInternals safely inspects exported and unexported fields of a context.Context.
func PrintContextInternals(ctx interface{}, inner bool) {
	if ctx == nil {
		fmt.Println(xcontext)
		return
	}

	val := reflect.ValueOf(ctx)
	typ := reflect.TypeOf(ctx)

	// Guard against non-pointer contexts (such as modern context.Background() / context.TODO())
	if val.Kind() != reflect.Ptr || val.IsNil() {
		if !inner {
			fmt.Printf(fcontext, typ.PkgPath(), typ.Name())
		}
		fmt.Println(xcontext)
		return
	}

	contextValues := val.Elem()
	contextKeys := typ.Elem()

	if !inner {
		fmt.Printf(fcontext, contextKeys.PkgPath(), contextKeys.Name())
	}

	if contextKeys.Kind() == reflect.Struct {
		for i := 0; i < contextValues.NumField(); i++ {
			reflectValue := contextValues.Field(i)
			if !reflectValue.CanAddr() {
				continue
			}
			reflectValue = reflect.NewAt(reflectValue.Type(), unsafe.Pointer(reflectValue.UnsafeAddr())).Elem()
			reflectField := contextKeys.Field(i)

			if reflectField.Name == "Context" {
				PrintContextInternals(reflectValue.Interface(), true)
			} else {
				fmt.Printf(fkey, reflectField.Name)
				fmt.Printf(fvalue, reflectValue.Interface())
			}
		}
	} else {
		fmt.Println(xcontext)
	}
}


package trace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTracer(t *testing.T) {
	tempDir := t.TempDir()

	tracer, err := NewTracer(tempDir, true)
	if err != nil {
		t.Fatalf("failed to create tracer: %v", err)
	}
	defer tracer.Close()

	msg := "test log message"
	tracer.Trace(msg, nil)

	errMsg := "test error message"
	testErr := errors.New(errMsg)
	tracer.Trace("error occurred", testErr)

	now := time.Now()
	expectedFile := fmt.Sprintf(fstamp, tempDir, now.Year(), int(now.Month()), now.Day(), now.Hour())

	contentBytes, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("expected log file %s to exist and be readable: %v", expectedFile, err)
	}

	content := string(contentBytes)
	if !strings.Contains(content, msg) {
		t.Errorf("log file does not contain expected message: %s", msg)
	}
	if !strings.Contains(content, errMsg) {
		t.Errorf("log file does not contain expected error message: %s", errMsg)
	}
	if !strings.Contains(content, "trace_test.go") {
		t.Errorf("log file does not contain caller filename trace_test.go, got:\n%s", content)
	}
	if strings.Contains(content, "trace.go:") {
		t.Errorf("log file should not contain redundant internal trace.go caller info, got:\n%s", content)
	}
}

func TestTracerNonVerbose(t *testing.T) {
	tempDir := t.TempDir()

	tracer, err := NewTracer(tempDir, false)
	if err != nil {
		t.Fatalf("failed to create tracer: %v", err)
	}
	defer tracer.Close()

	suppressedMsg := "this info message should be suppressed"
	errorMsg := "this error message should be logged"

	tracer.Trace(suppressedMsg, nil)
	tracer.Trace("non-verbose failure", errors.New(errorMsg))

	now := time.Now()
	expectedFile := fmt.Sprintf(fstamp, tempDir, now.Year(), int(now.Month()), now.Day(), now.Hour())

	contentBytes, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("failed to read log file %s: %v", expectedFile, err)
	}

	content := string(contentBytes)
	if strings.Contains(content, suppressedMsg) {
		t.Errorf("expected info message to be suppressed when verbose=false, but found it in:\n%s", content)
	}
	if !strings.Contains(content, errorMsg) {
		t.Errorf("expected error message to be logged when verbose=false, got:\n%s", content)
	}
}

func TestTracerIdempotentClose(t *testing.T) {
	tempDir := t.TempDir()

	tracer, err := NewTracer(tempDir, true)
	if err != nil {
		t.Fatalf("failed to create tracer: %v", err)
	}

	// Calling Close() multiple times must not panic
	if err := tracer.Close(); err != nil {
		t.Errorf("first Close() returned unexpected error: %v", err)
	}
	if err := tracer.Close(); err != nil {
		t.Errorf("second Close() returned unexpected error: %v", err)
	}
}

func TestTracerConcurrentWrites(t *testing.T) {
	tempDir := t.TempDir()

	tracer, err := NewTracer(tempDir, true)
	if err != nil {
		t.Fatalf("failed to create tracer: %v", err)
	}
	defer tracer.Close()

	const workers = 10
	const logsPerWorker = 20

	var wg sync.WaitGroup
	wg.Add(workers)

	for w := 0; w < workers; w++ {
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < logsPerWorker; i++ {
				tracer.Trace(fmt.Sprintf("worker-%d-entry-%d", workerID, i), nil)
			}
		}(w)
	}

	wg.Wait()

	now := time.Now()
	expectedFile := fmt.Sprintf(fstamp, tempDir, now.Year(), int(now.Month()), now.Day(), now.Hour())

	contentBytes, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(contentBytes)), "\n")
	expectedCount := workers * logsPerWorker
	if len(lines) != expectedCount {
		t.Errorf("expected %d log lines, got %d", expectedCount, len(lines))
	}
}

func TestPrintContextInternals(t *testing.T) {
	// Ensure nil, empty non-pointer contexts, and nested value contexts do not panic
	PrintContextInternals(nil, false)
	PrintContextInternals(context.Background(), false)

	type ctxKey string
	ctx := context.WithValue(context.Background(), ctxKey("request_id"), "req-12345")
	ctx = context.WithValue(ctx, ctxKey("user_id"), 42)
	PrintContextInternals(ctx, false)
}

func TestLegacyTrace(t *testing.T) {
	// Ensure package-level Trace works and clean up defaultTracer artifacts afterward
	defer os.RemoveAll("./data")

	Trace("testing legacy trace", nil)
	Trace("testing legacy error trace", errors.New("legacy error"))
}


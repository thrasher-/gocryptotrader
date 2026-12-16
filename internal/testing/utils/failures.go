package path

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const recordFailuresTimeout = 10 * time.Second

// FailureRecorder is a concurrency-safe testing.TB wrapper that intercepts failure, skip, log and
// cleanup calls instead of failing or skipping its embedded test.
type FailureRecorder struct {
	testing.TB
	mu       sync.Mutex
	Failures []string
	// OnFailure runs after each recorded failure when set (outside the internal lock).
	OnFailure  func()
	failed     bool
	skipped    bool
	skipReason string
	logs       []string
	cleanups   []func()
}

// Helper is a no-op so FailureRecorder satisfies testing.TB without mutating the embedded test.
func (*FailureRecorder) Helper() {}

func (r *FailureRecorder) recordFailure(msg string) {
	r.mu.Lock()
	r.failed = true
	r.Failures = append(r.Failures, msg)
	cb := r.OnFailure
	r.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// Error records a failure instead of failing the embedded test.
func (r *FailureRecorder) Error(args ...any) {
	r.recordFailure(fmt.Sprint(args...))
}

// Errorf records a formatted failure instead of failing the embedded test.
func (r *FailureRecorder) Errorf(format string, args ...any) {
	r.recordFailure(fmt.Sprintf(format, args...))
}

// Fatal records a failure and terminates the calling goroutine without failing the embedded test.
func (r *FailureRecorder) Fatal(args ...any) {
	r.Error(args...)
	r.FailNow()
}

// Fatalf records a formatted failure and terminates the calling goroutine without failing the embedded test.
func (r *FailureRecorder) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	r.FailNow()
}

// Fail marks the recorder as failed without failing the embedded test.
func (r *FailureRecorder) Fail() {
	r.mu.Lock()
	r.failed = true
	r.mu.Unlock()
}

// FailNow marks the recorder as failed and ends the calling goroutine without failing the embedded
// test. Ending a test's goroutine this way can abort the test binary, so callers that may invoke
// FailNow should run inside Run or RecordFailures.
func (r *FailureRecorder) FailNow() {
	r.Fail()
	runtime.Goexit()
}

// Failed reports whether any failure has been recorded.
func (r *FailureRecorder) Failed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failed || len(r.Failures) > 0
}

// Log records a log message without writing to the embedded test.
func (r *FailureRecorder) Log(args ...any) {
	r.mu.Lock()
	r.logs = append(r.logs, fmt.Sprint(args...))
	r.mu.Unlock()
}

// Logf records a formatted log message without writing to the embedded test.
func (r *FailureRecorder) Logf(format string, args ...any) {
	r.mu.Lock()
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
	r.mu.Unlock()
}

// LogsSnapshot returns a copy of all logged messages.
func (r *FailureRecorder) LogsSnapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.logs)
}

// Skip records a skip reason and terminates the calling goroutine without skipping the embedded test.
func (r *FailureRecorder) Skip(args ...any) {
	r.mu.Lock()
	r.skipped = true
	r.skipReason = fmt.Sprint(args...)
	r.mu.Unlock()
	r.SkipNow()
}

// Skipf records a formatted skip reason and terminates the calling goroutine without skipping the embedded test.
func (r *FailureRecorder) Skipf(format string, args ...any) {
	r.mu.Lock()
	r.skipped = true
	r.skipReason = fmt.Sprintf(format, args...)
	r.mu.Unlock()
	r.SkipNow()
}

// SkipNow marks the recorder as skipped and terminates the calling goroutine without skipping the embedded test.
func (r *FailureRecorder) SkipNow() {
	r.mu.Lock()
	r.skipped = true
	r.mu.Unlock()
	runtime.Goexit()
}

// Skipped reports whether Skip, Skipf or SkipNow was called.
func (r *FailureRecorder) Skipped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.skipped
}

// SkipReason returns the message passed to Skip or Skipf.
func (r *FailureRecorder) SkipReason() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.skipReason
}

// Cleanup registers fn to be executed in LIFO order by RunCleanups.
func (r *FailureRecorder) Cleanup(fn func()) {
	r.mu.Lock()
	r.cleanups = append(r.cleanups, fn)
	r.mu.Unlock()
}

// RunCleanups executes all registered cleanup callbacks in LIFO order and clears the queue.
func (r *FailureRecorder) RunCleanups() {
	for {
		r.mu.Lock()
		if len(r.cleanups) == 0 {
			r.mu.Unlock()
			return
		}
		cleanups := r.cleanups
		r.cleanups = nil
		r.mu.Unlock()
		for _, fn := range slices.Backward(cleanups) {
			fn()
		}
	}
}

// FailuresSnapshot returns a concurrency-safe copy of recorded failure messages.
func (r *FailureRecorder) FailuresSnapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.Failures)
}

// FailureText returns all recorded failure messages joined with newlines.
func (r *FailureRecorder) FailureText() string {
	return strings.Join(r.FailuresSnapshot(), "\n")
}

// Run executes fn on a separate goroutine so FailNow and SkipNow terminate only fn without aborting
// the caller's test goroutine. Registered cleanups are not run automatically; call RunCleanups when
// ready to observe post-cleanup assertions.
func (r *FailureRecorder) Run(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	<-done
}

// RecordFailures runs fn in a separate goroutine, runs any cleanups registered on the supplied
// testing.TB once fn returns, and returns all failure messages recorded via assert, require or tb.
func RecordFailures(tb testing.TB, fn func(testing.TB)) []string {
	tb.Helper()
	return recordFailures(tb, fn, recordFailuresTimeout)
}

func recordFailures(tb testing.TB, fn func(testing.TB), timeout time.Duration) []string {
	tb.Helper()
	r := &FailureRecorder{TB: tb}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer r.RunCleanups()
		fn(r)
	}()
	select {
	case <-done:
		return r.FailuresSnapshot()
	case <-time.After(timeout):
		require.FailNow(tb, "RecordFailures must see fn return before its deadline")
		return nil
	}
}

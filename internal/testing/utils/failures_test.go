package path

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureRecorder(t *testing.T) {
	t.Parallel()
	var calls int
	r := &FailureRecorder{TB: t, OnFailure: func() { calls++ }}
	assert.False(t, r.Failed(), "fresh recorder should not be failed")
	assert.Fail(r, "first")
	assert.Fail(r, "second")
	require.Len(t, r.FailuresSnapshot(), 2, "Errorf must record each failure")
	assert.Contains(t, r.Failures[0], "first", "Errorf should record failures in order")
	assert.Contains(t, r.Failures[1], "second", "Errorf should record failures in order")
	assert.Contains(t, r.FailureText(), "first", "FailureText should join recorded failures")
	assert.Contains(t, r.FailureText(), "second", "FailureText should join recorded failures")
	assert.Equal(t, 2, calls, "Errorf should call OnFailure after each failure")
	assert.True(t, r.Failed(), "Failed should report true after recorded failures")
	assert.False(t, t.Failed(), "Errorf should not fail the embedded test")

	t.Run("Error, Fatal, Fatalf, Fail, Log and concurrent writes", func(t *testing.T) {
		t.Parallel()
		rec := &FailureRecorder{TB: t}
		rec.Log("note")
		rec.Logf("fmt %d", 2)
		assert.Equal(t, []string{"note", "fmt 2"}, rec.LogsSnapshot(), "LogsSnapshot should return recorded logs")

		rec.Run(func() {
			rec.Error("err-1")
			rec.Fatal("fatal-1")
			rec.Error("unreached")
		})
		assert.True(t, rec.Failed(), "Fatal should mark recorder failed")
		assert.Equal(t, []string{"err-1", "fatal-1"}, rec.FailuresSnapshot(), "Fatal should stop execution")

		rec2 := &FailureRecorder{TB: t}
		rec2.Run(func() {
			rec2.Fatalf("fatal-%d", 2)
			rec2.Error("unreached")
		})
		assert.Equal(t, []string{"fatal-2"}, rec2.FailuresSnapshot(), "Fatalf should format and stop")

		rec3 := &FailureRecorder{TB: t}
		rec3.Fail()
		assert.True(t, rec3.Failed(), "Fail should mark recorder failed without messages")

		rec4 := &FailureRecorder{TB: t}
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				rec4.Errorf("concurrent")
			})
		}
		wg.Wait()
		assert.Len(t, rec4.FailuresSnapshot(), 16, "concurrent Errorf calls should all be recorded safely")
	})

	t.Run("Skip, Skipf and SkipNow", func(t *testing.T) {
		t.Parallel()
		rec := &FailureRecorder{TB: t}
		rec.Run(func() {
			rec.Skip("not live")
			rec.Error("unreached")
		})
		assert.True(t, rec.Skipped(), "Skip should mark recorder skipped")
		assert.Equal(t, "not live", rec.SkipReason(), "SkipReason should capture the reason")
		assert.False(t, rec.Failed(), "Skip should not mark recorder failed")

		rec2 := &FailureRecorder{TB: t}
		rec2.Run(func() {
			rec2.Skipf("reason %d", 42)
			rec2.Error("unreached")
		})
		assert.True(t, rec2.Skipped(), "Skipf should mark recorder skipped")
		assert.Equal(t, "reason 42", rec2.SkipReason(), "Skipf should format the reason")

		rec3 := &FailureRecorder{TB: t}
		rec3.Run(func() {
			rec3.SkipNow()
			rec3.Error("unreached")
		})
		assert.True(t, rec3.Skipped(), "SkipNow should mark recorder skipped")
	})

	t.Run("Cleanup runs in LIFO order including nested cleanups", func(t *testing.T) {
		t.Parallel()
		rec := &FailureRecorder{TB: t}
		var order []string
		rec.Cleanup(func() { order = append(order, "first") })
		rec.Cleanup(func() {
			order = append(order, "second")
			rec.Cleanup(func() { order = append(order, "nested") })
		})
		rec.RunCleanups()
		assert.Equal(t, []string{"second", "first", "nested"}, order, "RunCleanups should execute callbacks in LIFO waves")
	})
}

func TestRecordFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		fn   func(testing.TB)
		exp  []string
	}{
		{name: "no failures", fn: func(testing.TB) {}},
		{name: "assert failures", fn: func(tb testing.TB) {
			tb.Helper()
			assert.Fail(tb, "first")
			assert.Fail(tb, "second")
		}, exp: []string{"first", "second"}},
		{name: "require failure ends fn", fn: func(tb testing.TB) {
			tb.Helper()
			require.FailNow(tb, "stop")
			assert.Fail(tb, "unreached")
		}, exp: []string{"stop"}},
		{name: "cleanup failures are recorded after fn exits", fn: func(tb testing.TB) {
			tb.Helper()
			tb.Cleanup(func() {
				assert.Fail(tb, "from-cleanup")
			})
			require.FailNow(tb, "from-body")
		}, exp: []string{"from-body", "from-cleanup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			failures := RecordFailures(t, tc.fn)
			require.Len(t, failures, len(tc.exp), "RecordFailures must return each failure fn reported")
			for i, exp := range tc.exp {
				assert.Containsf(t, failures[i], exp, "RecordFailures should return failure %d in order", i)
			}
		})
	}

	t.Run("fn past its deadline", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		failures := RecordFailures(t, func(tb testing.TB) {
			tb.Helper()
			recordFailures(tb, func(testing.TB) { <-release }, time.Millisecond)
		})
		require.Len(t, failures, 1, "recordFailures must report fn missing its deadline once")
		assert.Contains(t, failures[0], "fn return before its deadline", "recordFailures should report the missed deadline")
	})
}

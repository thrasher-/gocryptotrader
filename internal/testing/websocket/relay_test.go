package websocket

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/exchange/stream"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
)

func TestDrain(t *testing.T) {
	t.Parallel()
	r := stream.NewRelay(3)
	assert.Nil(t, Drain(r), "Drain should return immediately for an empty relay")
	require.NoError(t, r.Send(t.Context(), "first"), "Send must queue the first message")
	require.NoError(t, r.Send(t.Context(), nil), "Send must queue a nil payload")
	require.NoError(t, r.Send(t.Context(), 3), "Send must queue the third message")
	assert.Equal(t, []any{"first", nil, 3}, Drain(r), "Drain should preserve order and nil payloads")
	assert.Empty(t, r.C, "Drain should consume all queued messages")
	require.NoError(t, r.Send(t.Context(), 4), "Drain must leave the relay open")
	r.Close()
	assert.Equal(t, []any{4}, Drain(r), "Drain should read buffered data before stopping on close")
	assert.Nil(t, Drain(r), "Drain should stop immediately on a closed, empty relay")
}

func TestReceive(t *testing.T) {
	t.Parallel()
	r := stream.NewRelay(2)
	require.NoError(t, r.Send(t.Context(), "first"), "Send must queue a message")
	assert.Equal(t, "first", Receive[string](t, r), "Receive should return the typed payload")
	assert.Empty(t, r.C, "Receive should consume the message")
	t.Run("unexpected interface type", func(t *testing.T) {
		t.Parallel()
		r := stream.NewRelay(1)
		require.NoError(t, r.Send(t.Context(), 42), "Send must queue an unexpected type")
		failures := testutils.RecordFailures(t, func(tb testing.TB) {
			tb.Helper()
			_ = Receive[error](tb, r)
		})
		require.Len(t, failures, 1, "Receive must reject a non-error message")
		assert.Contains(t, failures[0], "error, got int", "Receive should name the expected interface and actual type")
	})
	for _, tc := range []struct {
		name string
		data []any
		want string
	}{
		{name: "empty", want: "exactly one"},
		{name: "extra message", data: []any{"one", "two"}, want: "exactly one"},
		{name: "wrong type", data: []any{3}, want: "must be string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := stream.NewRelay(2)
			for _, v := range tc.data {
				require.NoError(t, r.Send(t.Context(), v), "Send must queue the test message")
			}
			failures := testutils.RecordFailures(t, func(tb testing.TB) {
				tb.Helper()
				Receive[string](tb, r)
			})
			require.Len(t, failures, 1, "Receive must fail once")
			assert.Contains(t, failures[0], tc.want, "Receive should explain the unexpected message")
			assert.Empty(t, r.C, "Receive should drain the relay on failure")
		})
	}
}

func TestAwait(t *testing.T) {
	t.Parallel()
	t.Run("message arrives during the wait", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			r := stream.NewRelay(1)
			go func() {
				time.Sleep(time.Second)
				assert.NoError(t, r.Send(t.Context(), 42), "Send should queue a message before the deadline")
			}()
			assert.Equal(t, 42, Await[int](t, r, 2*time.Second), "Await should wait for the producer")
		})
	})
	r := stream.NewRelay(2)
	require.NoError(t, r.Send(t.Context(), 1), "Send must queue the first message")
	require.NoError(t, r.Send(t.Context(), 2), "Send must queue the second message")
	assert.Equal(t, 1, Await[int](t, r, time.Second), "Await should return the first message")
	assert.Len(t, r.C, 1, "Await should leave later messages queued")
	failures := testutils.RecordFailures(t, func(tb testing.TB) {
		tb.Helper()
		_ = Await[error](tb, r, time.Second)
	})
	require.Len(t, failures, 1, "Await must reject the wrong type")
	assert.Contains(t, failures[0], "error, got int", "Await should name the expected interface type and actual type")
	failures = testutils.RecordFailures(t, func(tb testing.TB) {
		tb.Helper()
		Await[int](tb, r, 0)
	})
	require.Len(t, failures, 1, "Await must time out when the relay is empty")
	assert.Contains(t, failures[0], "timed out", "Await should explain the timeout")
	r.Close()
	failures = testutils.RecordFailures(t, func(tb testing.TB) {
		tb.Helper()
		Await[int](tb, r, time.Second)
	})
	require.Len(t, failures, 1, "Await must reject a closed relay")
	assert.Contains(t, failures[0], "remain open", "Await should distinguish a closed relay from a timeout")
}

func TestFullRelay(t *testing.T) {
	t.Parallel()
	r := FullRelay(t)
	assert.Error(t, r.Send(t.Context(), 1), "a full relay should refuse another message")
	assert.Equal(t, []any{"filler"}, Drain(r), "the original message should still occupy the buffer")
	assert.NoError(t, r.Send(t.Context(), 2), "the relay should accept messages once drained")
}

package websocket

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/exchange/stream"
)

// Drain returns queued data in send order without waiting for another message or closing the relay.
func Drain(r *stream.Relay) []any {
	var data []any
	for {
		select {
		case p, ok := <-r.C:
			if !ok {
				return data
			}
			data = append(data, p.Data)
		default:
			return data
		}
	}
}

// Receive requires exactly one queued message of type T after a synchronous handler returns.
func Receive[T any](tb testing.TB, r *stream.Relay) T {
	tb.Helper()
	data := Drain(r)
	require.Lenf(tb, data, 1, "the relay must contain exactly one message, got %#v", data)
	got, ok := data[0].(T)
	require.Truef(tb, ok, "the message must be %v, got %T", reflect.TypeFor[T](), data[0])
	return got
}

// Await waits for the next message from an asynchronous producer and requires it to have type T.
func Await[T any](tb testing.TB, r *stream.Relay, timeout time.Duration) T {
	tb.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case p, open := <-r.C:
		require.True(tb, open, "the relay must remain open until the message arrives")
		got, ok := p.Data.(T)
		require.Truef(tb, ok, "the next message must be %v, got %T", reflect.TypeFor[T](), p.Data)
		return got
	case <-timer.C:
		require.FailNowf(tb, "the relay must receive a message", "timed out after %s", timeout)
		return *new(T)
	}
}

// FullRelay returns a relay with its sole buffer slot occupied so the next send fails.
func FullRelay(tb testing.TB) *stream.Relay {
	tb.Helper()
	r := stream.NewRelay(1)
	require.NoError(tb, r.Send(tb.Context(), "filler"), "Send must fill the relay")
	return r
}

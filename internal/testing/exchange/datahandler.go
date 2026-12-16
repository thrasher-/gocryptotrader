package exchange

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/exchange/stream"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
)

func dataHandlerChannel(tb testing.TB, e exchange.IBotExchange) <-chan stream.Payload {
	tb.Helper()
	require.NoError(tb, common.NilGuard(e), "exchange must not be nil")
	b := e.GetBase()
	require.NotNil(tb, b, "exchange base must not be nil")
	require.NotNil(tb, b.Websocket, "exchange websocket manager must not be nil")
	require.NotNil(tb, b.Websocket.DataHandler, "exchange DataHandler must not be nil")
	return b.Websocket.DataHandler.C
}

// DrainData returns every payload currently buffered in e's websocket DataHandler without blocking.
// If the DataHandler channel is closed, DrainData returns all remaining buffered payloads.
func DrainData(tb testing.TB, e exchange.IBotExchange) []any {
	tb.Helper()
	ch := dataHandlerChannel(tb, e)
	var out []any
	for {
		select {
		case payload, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, payload.Data)
		default:
			return out
		}
	}
}

// DrainDataOf drains every payload currently buffered in e's websocket DataHandler and requires
// each one to have type T.
func DrainDataOf[T any](tb testing.TB, e exchange.IBotExchange) []T {
	tb.Helper()
	raw := DrainData(tb, e)
	if len(raw) == 0 {
		return nil
	}
	out := make([]T, len(raw))
	for i, v := range raw {
		typed, ok := v.(T)
		require.Truef(tb, ok, "DataHandler payload %d must be %T, got %T", i, *new(T), v)
		out[i] = typed
	}
	return out
}

// RequireSingleData drains e's websocket DataHandler and requires that exactly one payload of type
// T was relayed.
func RequireSingleData[T any](tb testing.TB, e exchange.IBotExchange) T {
	tb.Helper()
	raw := DrainData(tb, e)
	require.Lenf(tb, raw, 1, "DataHandler must contain exactly one payload, got %#v", raw)
	typed, ok := raw[0].(T)
	require.Truef(tb, ok, "DataHandler payload must be %T, got %T", *new(T), raw[0])
	return typed
}

// RequireNoData drains e's websocket DataHandler and requires that no payloads were relayed.
func RequireNoData(tb testing.TB, e exchange.IBotExchange) {
	tb.Helper()
	raw := DrainData(tb, e)
	require.Emptyf(tb, raw, "DataHandler must not contain any payloads, got %#v", raw)
}

// WaitForData waits up to timeout for the next payload on e's websocket DataHandler and requires
// that it has type T.
func WaitForData[T any](tb testing.TB, e exchange.IBotExchange, timeout time.Duration) T {
	tb.Helper()
	require.Positive(tb, timeout, "timeout must be positive")
	ch := dataHandlerChannel(tb, e)

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case payload, ok := <-ch:
		require.True(tb, ok, "DataHandler must not be closed while waiting for data")
		typed, ok := payload.Data.(T)
		require.Truef(tb, ok, "DataHandler payload must be %T, got %T", *new(T), payload.Data)
		return typed
	case <-tb.Context().Done():
		require.FailNowf(tb, "context ended while waiting for DataHandler", "context error: %v", tb.Context().Err())
	case <-timer.C:
		require.FailNowf(tb, "timed out waiting for DataHandler", "no %T payload arrived within %s", *new(T), timeout)
	}
	return *new(T)
}

// FixtureToConnectionDataHandler streams each line of fixturePath to a multi-connection websocket
// handler (passing conn) and asserts no errors are returned.
func FixtureToConnectionDataHandler(tb testing.TB, fixturePath string, conn websocket.Connection, reader func(context.Context, websocket.Connection, []byte) error) {
	tb.Helper()
	require.NotNil(tb, reader, "reader must not be nil")
	FixtureToDataHandler(tb, fixturePath, func(ctx context.Context, msg []byte) error {
		return reader(ctx, conn, msg)
	})
}

// FixtureToConnectionDataHandlerWithErrors streams each line of fixturePath to a multi-connection
// websocket handler (passing conn) and returns any errors produced by reader.
func FixtureToConnectionDataHandlerWithErrors(tb testing.TB, fixturePath string, conn websocket.Connection, reader func(context.Context, websocket.Connection, []byte) error) []FixtureError {
	tb.Helper()
	require.NotNil(tb, reader, "reader must not be nil")
	return FixtureToDataHandlerWithErrors(tb, fixturePath, func(ctx context.Context, msg []byte) error {
		return reader(ctx, conn, msg)
	})
}

const maxFixtureLineBytes = 1 << 20 // 1 MiB supports large recorded orderbook snapshots

// FixtureLines reads every line of fixturePath into independent byte slices.
func FixtureLines(tb testing.TB, fixturePath string) [][]byte {
	tb.Helper()

	fixture, err := os.Open(fixturePath)
	require.NoErrorf(tb, err, "Opening fixture %q must not error", fixturePath)
	defer func() {
		assert.NoError(tb, fixture.Close(), "Closing the fixture file should not error")
	}()

	s := bufio.NewScanner(fixture)
	s.Buffer(make([]byte, 0, 64*1024), maxFixtureLineBytes)
	var lines [][]byte
	for s.Scan() {
		lines = append(lines, slices.Clone(s.Bytes()))
	}
	require.NoError(tb, s.Err(), "Fixture Scanner must not error")
	return lines
}

// FixtureLineContaining returns the first line in fixturePath that contains substr, failing tb if
// no line matches.
func FixtureLineContaining(tb testing.TB, fixturePath, substr string) []byte {
	tb.Helper()
	require.NotEmpty(tb, substr, "substr must not be empty")

	needle := []byte(substr)
	for _, line := range FixtureLines(tb, fixturePath) {
		if bytes.Contains(line, needle) {
			return line
		}
	}
	require.FailNowf(tb, "fixture line not found", "fixture %q must contain a line matching %q", fixturePath, substr)
	return nil
}

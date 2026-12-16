package exchange

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/exchange/stream"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/binance"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
)

func newRelayExchange(tb testing.TB, capacity uint) *binance.Exchange {
	tb.Helper()
	e := new(binance.Exchange)
	e.Websocket = websocket.NewManager()
	e.Websocket.DataHandler = stream.NewRelay(capacity)
	return e
}

type nilBaseExchange struct {
	sharedtestvalues.CustomEx
}

func (*nilBaseExchange) GetBase() *exchange.Base { return nil }

type cancelledTBRecorder struct {
	*testutils.FailureRecorder
}

func (*cancelledTBRecorder) Context() context.Context { return cancelled }

func TestDrainData(t *testing.T) {
	t.Parallel()

	t.Run("drains open and closed channels without blocking", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 4)
		assert.Empty(t, DrainData(t, e), "empty relay should drain no payloads")

		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "first"), "Send must not error")
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), 2), "Send must not error")
		assert.Equal(t, []any{"first", 2}, DrainData(t, e), "DrainData should return all queued payloads in order")
		assert.Empty(t, DrainData(t, e), "second DrainData should find an empty relay")

		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "last"), "Send must not error")
		e.Websocket.DataHandler.Close()
		assert.Equal(t, []any{"last"}, DrainData(t, e), "DrainData should drain buffered payloads from a closed relay")
		assert.Empty(t, DrainData(t, e), "DrainData should return immediately on a closed empty relay")
	})

	t.Run("nil guards", func(t *testing.T) {
		t.Parallel()
		var typedNil *binance.Exchange
		noWS := new(binance.Exchange)
		noHandler := new(binance.Exchange)
		noHandler.Websocket = &websocket.Manager{}

		for _, tc := range []struct {
			name string
			exch exchange.IBotExchange
			want string
		}{
			{name: "nil interface", exch: nil, want: "exchange must not be nil"},
			{name: "typed nil exchange", exch: typedNil, want: "exchange must not be nil"},
			{name: "nil base", exch: &nilBaseExchange{}, want: "exchange base must not be nil"},
			{name: "nil websocket", exch: noWS, want: "exchange websocket manager must not be nil"},
			{name: "nil data handler", exch: noHandler, want: "exchange DataHandler must not be nil"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { DrainData(rec, tc.exch) })
				assert.True(t, rec.Failed(), "invalid exchange state should fail")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should identify the nil component")
			})
		}
	})
}

func TestDrainDataOf(t *testing.T) {
	t.Parallel()

	t.Run("empty and matching types", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 4)
		assert.Nil(t, DrainDataOf[string](t, e), "empty relay should return nil slice")

		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "a"), "Send must not error")
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "b"), "Send must not error")
		assert.Equal(t, []string{"a", "b"}, DrainDataOf[string](t, e), "DrainDataOf should return typed payloads in order")
	})

	t.Run("mismatched type fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 4)
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "a"), "Send must not error")
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), 42), "Send must not error")

		rec := newTBRecorder(t)
		rec.Run(func() { DrainDataOf[string](rec, e) })
		assert.True(t, rec.Failed(), "mismatched payload type should fail")
		want := "DataHandler payload 1 must be string, got int"
		assert.Contains(t, rec.FailureText(), want, "failure should name index and types")
	})
}

func TestRequireSingleData(t *testing.T) {
	t.Parallel()

	t.Run("single matching payload", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 2)
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), 99), "Send must not error")
		assert.Equal(t, 99, RequireSingleData[int](t, e), "RequireSingleData should return the sole payload")
	})

	t.Run("empty, multiple or wrong type fail", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name     string
			payloads []any
			want     string
		}{
			{name: "empty", payloads: nil, want: "DataHandler must contain exactly one payload"},
			{name: "multiple", payloads: []any{1, 2}, want: "DataHandler must contain exactly one payload"},
			{name: "wrong type", payloads: []any{"nope"}, want: "DataHandler payload must be int, got string"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				e := newRelayExchange(t, 4)
				for _, p := range tc.payloads {
					require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), p), "Send must not error")
				}
				rec := newTBRecorder(t)
				rec.Run(func() { RequireSingleData[int](rec, e) })
				assert.True(t, rec.Failed(), "invalid relay contents should fail")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should describe the mismatch")
			})
		}
	})
}

func TestRequireNoData(t *testing.T) {
	t.Parallel()

	t.Run("empty passes", func(t *testing.T) {
		t.Parallel()
		RequireNoData(t, newRelayExchange(t, 2))
	})

	t.Run("non-empty fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 2)
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "unexpected"), "Send must not error")
		rec := newTBRecorder(t)
		rec.Run(func() { RequireNoData(rec, e) })
		assert.True(t, rec.Failed(), "non-empty relay should fail RequireNoData")
		want := "DataHandler must not contain any payloads"
		assert.Contains(t, rec.FailureText(), want, "failure should report unexpected payloads")
	})
}

func TestWaitForData(t *testing.T) {
	t.Parallel()

	t.Run("receives asynchronous payload", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e := newRelayExchange(t, 1)
			go func() {
				time.Sleep(50 * time.Millisecond)
				assert.NoError(t, e.Websocket.DataHandler.Send(t.Context(), "arrived"), "Send should not error")
			}()
			got := WaitForData[string](t, e, time.Second)
			assert.Equal(t, "arrived", got, "WaitForData should return the delayed payload")
		})
	})

	t.Run("timeout fails", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			e := newRelayExchange(t, 1)
			rec := newTBRecorder(t)
			rec.Run(func() { WaitForData[string](rec, e, 25*time.Millisecond) })
			assert.True(t, rec.Failed(), "timeout should fail WaitForData")
			assert.Contains(t, rec.FailureText(), "timed out waiting for DataHandler", "failure should report timeout")
		})
	})

	t.Run("closed channel fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 1)
		e.Websocket.DataHandler.Close()
		rec := newTBRecorder(t)
		rec.Run(func() { WaitForData[string](rec, e, time.Second) })
		assert.True(t, rec.Failed(), "closed relay should fail WaitForData")
		want := "DataHandler must not be closed"
		assert.Contains(t, rec.FailureText(), want, "failure should report closed channel")
	})

	t.Run("wrong type fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 1)
		require.NoError(t, e.Websocket.DataHandler.Send(t.Context(), 123), "Send must not error")
		rec := newTBRecorder(t)
		rec.Run(func() { WaitForData[string](rec, e, time.Second) })
		assert.True(t, rec.Failed(), "wrong type should fail WaitForData")
		want := "DataHandler payload must be string, got int"
		assert.Contains(t, rec.FailureText(), want, "failure should report type mismatch")
	})

	t.Run("cancelled context fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 1)
		rec := &cancelledTBRecorder{FailureRecorder: newTBRecorder(t)}
		rec.Run(func() { WaitForData[string](rec, e, time.Second) })
		assert.True(t, rec.Failed(), "cancelled context should fail WaitForData")
		assert.Contains(t, rec.FailureText(), "context ended while waiting for DataHandler", "failure should report context cancellation")
	})

	t.Run("non-positive timeout fails", func(t *testing.T) {
		t.Parallel()
		e := newRelayExchange(t, 1)
		rec := newTBRecorder(t)
		rec.Run(func() { WaitForData[string](rec, e, 0) })
		assert.True(t, rec.Failed(), "zero timeout should fail WaitForData")
		want := "timeout must be positive"
		assert.Contains(t, rec.FailureText(), want, "failure should report invalid timeout")
	})
}

func TestFixtureToConnectionDataHandler(t *testing.T) {
	t.Parallel()

	fixturePath := filepath.Join(t.TempDir(), "messages.jsonl")
	require.NoError(t, os.WriteFile(fixturePath, []byte("{\"n\":1}\n{\"n\":2}\n"), 0o600), "WriteFile must not error")

	t.Run("passes connection and lines to reader", func(t *testing.T) {
		t.Parallel()
		conn := &FakeWebsocketConnection{URL: "wss://fixture.test"}
		var gotLines []string
		FixtureToConnectionDataHandler(t, fixturePath, conn, func(_ context.Context, c websocket.Connection, msg []byte) error {
			assert.Same(t, conn, c, "reader should receive the supplied connection")
			gotLines = append(gotLines, string(msg))
			return nil
		})
		assert.Equal(t, []string{`{"n":1}`, `{"n":2}`}, gotLines, "reader should receive every JSONL line")
	})

	t.Run("collects errors with connection", func(t *testing.T) {
		t.Parallel()
		errBadLine := errors.New("bad line")
		var gotConns []websocket.Connection
		errs := FixtureToConnectionDataHandlerWithErrors(t, fixturePath, nil, func(_ context.Context, c websocket.Connection, msg []byte) error {
			gotConns = append(gotConns, c)
			if string(msg) == `{"n":2}` {
				return errBadLine
			}
			return nil
		})
		assert.Equal(t, []websocket.Connection{nil, nil}, gotConns, "nil connection should be forwarded unchanged")
		require.Len(t, errs, 1, "exactly one line error must be collected")
		assert.ErrorIs(t, errs[0].Err, errBadLine, "collected error should preserve sentinel")
		assert.Equal(t, `{"n":2}`, errs[0].Msg, "collected error should preserve offending line")
	})

	t.Run("nil reader fails", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			call func(*testutils.FailureRecorder)
		}{
			{name: "without errors", call: func(rec *testutils.FailureRecorder) { FixtureToConnectionDataHandler(rec, fixturePath, nil, nil) }},
			{name: "with errors", call: func(rec *testutils.FailureRecorder) {
				FixtureToConnectionDataHandlerWithErrors(rec, fixturePath, nil, nil)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { tc.call(rec) })
				assert.True(t, rec.Failed(), "nil reader should fail")
				want := "reader must not be nil"
				assert.Contains(t, rec.FailureText(), want, "failure should report nil reader")
			})
		}
	})
}

func TestFixtureLinesAndContaining(t *testing.T) {
	t.Parallel()

	fixturePath := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(fixturePath, []byte("{\"type\":\"ticker\",\"sym\":\"BTC\"}\n{\"type\":\"trade\",\"sym\":\"ETH\"}\n"), 0o600), "WriteFile must not error")

	lines := FixtureLines(t, fixturePath)
	require.Len(t, lines, 2, "FixtureLines must return both lines")
	assert.JSONEq(t, `{"type":"ticker","sym":"BTC"}`, string(lines[0]), "first line should match")
	assert.JSONEq(t, `{"type":"trade","sym":"ETH"}`, string(lines[1]), "second line should match")
	// Mutating one returned slice must not affect the other.
	lines[0][0] = 'X'
	assert.JSONEq(t, `{"type":"trade","sym":"ETH"}`, string(lines[1]), "returned lines should be independent clones")

	tradeLine := FixtureLineContaining(t, fixturePath, `"trade"`)
	assert.JSONEq(t, `{"type":"trade","sym":"ETH"}`, string(tradeLine), "FixtureLineContaining should return the matching line")

	t.Run("missing match and empty substr fail", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		rec.Run(func() { FixtureLineContaining(rec, fixturePath, `"missing"`) })
		assert.True(t, rec.Failed(), "missing substring should fail")
		assert.Contains(t, rec.FailureText(), "fixture line not found", "failure should explain missing line")

		rec2 := newTBRecorder(t)
		rec2.Run(func() { FixtureLineContaining(rec2, fixturePath, "") })
		assert.True(t, rec2.Failed(), "empty substring should fail")
		want := "substr must not be empty"
		assert.Contains(t, rec2.FailureText(), want, "failure should explain empty substr")
	})
}

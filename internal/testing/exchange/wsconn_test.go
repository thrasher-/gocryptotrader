package exchange

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	gws "github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
)

type stubInspector struct{}

func (stubInspector) IsFinal([]byte) bool { return true }

func TestFakeWebsocketConnection(t *testing.T) {
	t.Parallel()

	t.Run("zero value defaults and lifecycle", func(t *testing.T) {
		t.Parallel()
		conn := &FakeWebsocketConnection{
			URL:       "wss://initial.test",
			Response:  []byte(`{"ok":true}`),
			Responses: [][]byte{[]byte(`{"n":1}`), []byte(`{"n":2}`)},
		}

		assert.False(t, conn.IsConnected(), "connection should start disconnected")
		assert.Equal(t, "wss://initial.test", conn.GetURL(), "GetURL should return initial URL")

		conn.SetURL("wss://updated.test")
		conn.SetProxy("http://proxy.test:8080")
		assert.Equal(t, "wss://updated.test", conn.GetURL(), "GetURL should reflect SetURL")
		assert.Equal(t, "http://proxy.test:8080", conn.GetProxy(), "GetProxy should reflect SetProxy")

		hdr := http.Header{"X-Test": []string{"v1"}}
		vals := url.Values{"k": []string{"v1"}}
		require.NoError(t, conn.Dial(t.Context(), nil, hdr, vals), "Dial must succeed by default")
		hdr.Set("X-Test", "mutated")
		vals.Set("k", "mutated")
		assert.True(t, conn.IsConnected(), "successful Dial should mark connection connected")
		dialCalls := conn.DialCalls()
		require.Len(t, dialCalls, 1, "DialCalls must record the dial")
		assert.Equal(t, "v1", dialCalls[0].Headers.Get("X-Test"), "DialCalls should clone headers")
		assert.Equal(t, "v1", dialCalls[0].Values.Get("k"), "DialCalls should clone query values")

		conn.SetupPingHandler(request.Unset, websocket.PingHandler{Message: []byte("ping")})
		require.Len(t, conn.PingHandlers(), 1, "PingHandlers must record registered ping handler")
		assert.Equal(t, []byte("ping"), conn.PingHandlers()[0].Message, "PingHandlers should preserve handler config")

		assert.Equal(t, websocket.Response{}, conn.ReadMessage(), "default ReadMessage should return zero response")
		assert.Equal(t, 1, conn.ReadCalls(), "ReadCalls should track ReadMessage invocations")

		require.NoError(t, conn.SendJSONMessage(t.Context(), request.Unset, "payload"), "SendJSONMessage must not error")
		sentJSON := conn.SentJSON()
		require.Equal(t, []any{"payload"}, sentJSON, "SentJSON must record JSON payloads")
		sentJSON[0] = "mutated"
		assert.Equal(t, []any{"payload"}, conn.SentJSON(), "SentJSON should return an independent slice")

		rawBuf := []byte("raw")
		require.NoError(t, conn.SendRawMessage(t.Context(), request.Unset, gws.TextMessage, rawBuf), "SendRawMessage must not error")
		rawBuf[0] = 'X'
		sentRaw := conn.SentRaw()
		require.Len(t, sentRaw, 1, "SentRaw must record raw messages")
		assert.Equal(t, []byte("raw"), sentRaw[0].Message, "SentRaw should clone outbound bytes")

		resp, err := conn.SendMessageReturnResponse(t.Context(), request.Unset, "sig1", "req1")
		require.NoError(t, err, "SendMessageReturnResponse must not error")
		assert.Equal(t, []byte(`{"ok":true}`), resp, "SendMessageReturnResponse should return Response")
		resp[0] = 'X'
		resp2, err := conn.SendMessageReturnResponse(t.Context(), request.Unset, "sig2", "req2")
		require.NoError(t, err, "second SendMessageReturnResponse must not error")
		assert.Equal(t, []byte(`{"ok":true}`), resp2, "mutating a returned slice should not corrupt stored Response")

		resps, err := conn.SendMessageReturnResponses(t.Context(), request.Unset, "sig3", "req3", 2)
		require.NoError(t, err, "SendMessageReturnResponses must not error")
		assert.Equal(t, [][]byte{[]byte(`{"n":1}`), []byte(`{"n":2}`)}, resps, "SendMessageReturnResponses should return Responses")

		respsInsp, err := conn.SendMessageReturnResponsesWithInspector(t.Context(), request.Unset, "sig4", "req4", 2, stubInspector{})
		require.NoError(t, err, "SendMessageReturnResponsesWithInspector must fall back cleanly")
		assert.Equal(t, [][]byte{[]byte(`{"n":1}`), []byte(`{"n":2}`)}, respsInsp, "fallback inspector call should return Responses")
		assert.Len(t, conn.SentRequests(), 4, "SentRequests should record every request call without double-counting fallback")

		require.NoError(t, conn.RequireMatchWithData("m1", []byte("d1")), "RequireMatchWithData without Match must succeed and record")
		assert.False(t, conn.IncomingWithData("m2", []byte("d2")), "IncomingWithData without Match should return false and record")
		assert.Len(t, conn.MatchCalls(), 2, "MatchCalls should record both match attempts")

		_, err = conn.MatchReturnResponses(t.Context(), "m3", 1)
		assert.ErrorIs(t, err, ErrFakeConnectionNoMatch, "MatchReturnResponses without Match should return sentinel error")

		sub := &subscription.Subscription{Channel: "ticker"}
		require.NoError(t, conn.Subscriptions().Add(sub), "lazily initialised Subscriptions store must accept subscriptions")
		assert.Same(t, sub, conn.Subscriptions().Get(sub), "Subscriptions store should retain added subscriptions")

		require.NoError(t, conn.Shutdown(), "Shutdown must not error")
		assert.False(t, conn.IsConnected(), "Shutdown should mark connection disconnected")
		assert.Equal(t, 1, conn.ShutdownCalls(), "ShutdownCalls should increment")
	})

	t.Run("static errors and hooks", func(t *testing.T) {
		t.Parallel()
		errDial := errors.New("dial failed")
		errResp := errors.New("response failed")
		errShutdown := errors.New("shutdown failed")

		conn := &FakeWebsocketConnection{
			DialErr:     errDial,
			ResponseErr: errResp,
			ShutdownErr: errShutdown,
		}
		assert.ErrorIs(t, conn.Dial(t.Context(), nil, nil, nil), errDial, "Dial should return DialErr")
		assert.False(t, conn.IsConnected(), "failed Dial should leave connection disconnected")

		_, err := conn.SendMessageReturnResponse(t.Context(), request.Unset, nil, nil)
		assert.ErrorIs(t, err, errResp, "SendMessageReturnResponse should return ResponseErr")
		_, err = conn.SendMessageReturnResponses(t.Context(), request.Unset, nil, nil, 1)
		assert.ErrorIs(t, err, errResp, "SendMessageReturnResponses should return ResponseErr")
		assert.ErrorIs(t, conn.Shutdown(), errShutdown, "Shutdown should return ShutdownErr")

		hooked := &FakeWebsocketConnection{URL: "wss://hooked.test"}
		hooked.DialFn = func(context.Context, *gws.Dialer, http.Header, url.Values) error {
			// Verify calling methods inside hooks does not deadlock on c.mu.
			assert.Equal(t, "wss://hooked.test", hooked.GetURL(), "hook should be able to read URL without deadlocking")
			return nil
		}
		hooked.ReadMessageFn = func() websocket.Response { return websocket.Response{Raw: []byte("hello")} }
		hooked.SetupPingHandlerFn = func(_ request.EndpointLimit, h websocket.PingHandler) {
			assert.Equal(t, []byte("p"), h.Message, "SetupPingHandlerFn should receive ping handler")
		}
		hooked.SendJSONMessageFn = func(context.Context, request.EndpointLimit, any) error { return errResp }
		hooked.SendRawMessageFn = func(context.Context, request.EndpointLimit, int, []byte) error { return errResp }
		hooked.SendMessageReturnResponseFn = func(context.Context, request.EndpointLimit, any, any) ([]byte, error) {
			return []byte("from-hook"), nil
		}
		hooked.SendMessageReturnResponsesFn = func(context.Context, request.EndpointLimit, any, any, int) ([][]byte, error) {
			return [][]byte{[]byte("multi-hook")}, nil
		}
		hooked.SendMessageReturnResponsesWithInspectorFn = func(context.Context, request.EndpointLimit, any, any, int, websocket.Inspector) ([][]byte, error) {
			return [][]byte{[]byte("insp-hook")}, nil
		}
		hooked.RequireMatchWithDataFn = func(any, []byte) error { return errResp }
		hooked.IncomingWithDataFn = func(any, []byte) bool { return true }
		hooked.ShutdownFn = func() error { return nil }

		require.NoError(t, hooked.Dial(t.Context(), nil, nil, nil), "DialFn must succeed")
		assert.Equal(t, []byte("hello"), hooked.ReadMessage().Raw, "ReadMessageFn should supply response")
		hooked.SetupPingHandler(request.Unset, websocket.PingHandler{Message: []byte("p")})
		assert.ErrorIs(t, hooked.SendJSONMessage(t.Context(), request.Unset, nil), errResp, "SendJSONMessageFn error should propagate")
		assert.ErrorIs(t, hooked.SendRawMessage(t.Context(), request.Unset, gws.TextMessage, nil), errResp, "SendRawMessageFn error should propagate")

		b, err := hooked.SendMessageReturnResponse(t.Context(), request.Unset, nil, nil)
		require.NoError(t, err, "SendMessageReturnResponseFn must succeed")
		assert.Equal(t, []byte("from-hook"), b, "SendMessageReturnResponseFn result should be returned")

		bs, err := hooked.SendMessageReturnResponses(t.Context(), request.Unset, nil, nil, 1)
		require.NoError(t, err, "SendMessageReturnResponsesFn must succeed")
		assert.Equal(t, [][]byte{[]byte("multi-hook")}, bs, "SendMessageReturnResponsesFn result should be returned")

		insp, err := hooked.SendMessageReturnResponsesWithInspector(t.Context(), request.Unset, nil, nil, 1, stubInspector{})
		require.NoError(t, err, "SendMessageReturnResponsesWithInspectorFn must succeed")
		assert.Equal(t, [][]byte{[]byte("insp-hook")}, insp, "SendMessageReturnResponsesWithInspectorFn result should be returned")

		assert.ErrorIs(t, hooked.RequireMatchWithData("s", []byte("x")), errResp, "RequireMatchWithDataFn error should propagate")
		assert.True(t, hooked.IncomingWithData("s", []byte("x")), "IncomingWithDataFn result should propagate")
		assert.NoError(t, hooked.Shutdown(), "ShutdownFn result should propagate")
	})

	t.Run("match routing and MatchReturnResponses", func(t *testing.T) {
		t.Parallel()
		conn := &FakeWebsocketConnection{Match: websocket.NewMatch()}

		assert.ErrorIs(t, conn.RequireMatchWithData("missing", []byte("x")), websocket.ErrSignatureNotMatched, "unregistered signature should fail")
		assert.False(t, conn.IncomingWithData("missing", []byte("x")), "unregistered signature should return false")

		ch, err := conn.MatchReturnResponses(t.Context(), "sig", 2)
		require.NoError(t, err, "MatchReturnResponses must register signature")
		require.NoError(t, conn.RequireMatchWithData("sig", []byte("one")), "first match must succeed")
		assert.True(t, conn.IncomingWithData("sig", []byte("two")), "second match should succeed")

		select {
		case res := <-ch:
			require.NoError(t, res.Err, "MatchReturnResponses must not error")
			assert.Equal(t, [][]byte{[]byte("one"), []byte("two")}, res.Responses, "MatchReturnResponses should deliver matched payloads")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "MatchReturnResponses must deliver responses before timeout")
		}

		ctx, cancel := context.WithCancel(t.Context())
		chCancel, err := conn.MatchReturnResponses(ctx, "cancel-sig", 1)
		require.NoError(t, err, "MatchReturnResponses must register signature for cancellation case")
		cancel()
		select {
		case res := <-chCancel:
			assert.ErrorIs(t, res.Err, context.Canceled, "cancelled MatchReturnResponses should report context.Canceled")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "cancelled MatchReturnResponses must complete before timeout")
		}
	})

	t.Run("concurrent access", func(t *testing.T) {
		t.Parallel()
		conn := &FakeWebsocketConnection{Response: []byte(`{}`)}
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				conn.SetURL("wss://concurrent.test")
				_ = conn.GetURL()
				_ = conn.SendJSONMessage(t.Context(), request.Unset, id)
				_, _ = conn.SendMessageReturnResponse(t.Context(), request.Unset, id, id)
				_ = conn.SentJSON()
				_ = conn.SentRequests()
				_ = conn.Subscriptions()
			}(i)
		}
		wg.Wait()
		assert.Len(t, conn.SentJSON(), 8, "all concurrent JSON sends should be recorded")
		assert.Len(t, conn.SentRequests(), 8, "all concurrent requests should be recorded")
	})
}

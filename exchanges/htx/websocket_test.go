package htx

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/buger/jsonparser"
	gws "github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
	testsubs "github.com/thrasher-corp/gocryptotrader/internal/testing/subscriptions"
	mockws "github.com/thrasher-corp/gocryptotrader/internal/testing/websocket"
)

// websocketEndpoints are the endpoints of HTX's websocket connections
var websocketEndpoints = []exchange.URL{
	exchange.WebsocketSpot, exchange.WebsocketPrivate,
	exchange.WebsocketFutures, exchange.WebsocketFuturesPrivate,
	exchange.WebsocketCoinMargined, exchange.WebsocketCoinMarginedPrivate,
	exchange.WebsocketUSDTMargined, exchange.WebsocketUSDTMarginedPrivate,
	exchange.WebsocketTrade,
}

// setupWebsocketTestExchange sets an exchange up from its test config as testexch.Setup does, with authenticated
// websocket support when creds are set, which the trade connection needs when it is set up, and each websocket
// endpoint's URL rewritten by rewrite when it is given
func setupWebsocketTestExchange(ex *Exchange, creds *accounts.Credentials, rewrite func(endpoint string) (string, error)) error {
	if err := testexch.Setup(ex); err != nil {
		return err
	}
	authenticated := creds != nil && creds.Key != "" && creds.Secret != ""
	cfg := ex.Config
	cfg.API.AuthenticatedSupport = authenticated
	cfg.API.AuthenticatedWebsocketSupport = authenticated
	// Setup can run only once on a manager, and adds the connections with the URLs it finds
	ex.SetDefaults()
	ex.Websocket = sharedtestvalues.NewTestWebsocket()
	ex.Accounts = accounts.MustNewAccounts(ex)
	if rewrite != nil {
		for _, endpoint := range websocketEndpoints {
			u, err := ex.API.Endpoints.GetURL(endpoint)
			if err != nil {
				return err
			}
			if u, err = rewrite(u); err != nil {
				return err
			}
			if err := ex.API.Endpoints.SetRunningURL(endpoint.String(), u); err != nil {
				return err
			}
			// Setup applies the config's endpoints over the running ones
			if _, ok := cfg.API.Endpoints[endpoint.String()]; ok {
				cfg.API.Endpoints[endpoint.String()] = u
			}
		}
	}
	if err := ex.Setup(cfg); err != nil {
		return err
	}
	if authenticated {
		setTestCredentials(ex, creds)
	}
	return nil
}

// websocketPath returns the path of a websocket endpoint's URL
func websocketPath(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return u.Path
}

// connectWebsocketTestExchange connects an exchange's websocket with subs subscribed, or none
func connectWebsocketTestExchange(t *testing.T, ex *Exchange, subs subscription.List) {
	t.Helper()
	require.NoError(t, dialWebsocketTestExchange(t, ex, subs), "Connect must not error")
}

// dialWebsocketTestExchange connects an exchange's websocket as connectWebsocketTestExchange does, returning Connect's
// error. What it relays is recorded until the test ends, and its websocket is then disabled and shut down, so that its
// connection monitor does not redial
func dialWebsocketTestExchange(t *testing.T, ex *Exchange, subs subscription.List) error {
	t.Helper()
	ex.Features.Subscriptions = subs
	ex.Websocket.SetCanUseAuthenticatedEndpoints(ex.API.AuthenticatedWebsocketSupport)
	startRelayRecorder(t, ex)
	t.Cleanup(func() { stopWebsocketTestExchange(t, ex) })
	return ex.Websocket.Connect(t.Context())
}

// stopWebsocketTestExchange disables an exchange's websocket, so its connection monitor stops, then shuts it down
func stopWebsocketTestExchange(t *testing.T, ex *Exchange) {
	t.Helper()
	if ex.Websocket.IsEnabled() {
		assert.NoError(t, ex.Websocket.Disable(), "Disable should not error")
	}
	if err := ex.Websocket.Shutdown(); err != nil {
		assert.ErrorIs(t, err, websocket.ErrNotConnected, "Shutdown should only fail when the connection monitor has shut the connection down first")
	}
}

// relayRecorder keeps what a connected exchange relays, draining its data handler from before it connects, as a live
// feed fills the handler's buffer in seconds
type relayRecorder struct {
	mu       sync.Mutex
	payloads []any
}

// relayRecorders holds each connected test exchange's recorder
var relayRecorders sync.Map

// startRelayRecorder records what an exchange relays until the test ends
func startRelayRecorder(t *testing.T, ex *Exchange) {
	t.Helper()
	r := new(relayRecorder)
	relayRecorders.Store(ex, r)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case p := <-ex.Websocket.DataHandler.C:
				r.mu.Lock()
				r.payloads = append(r.payloads, p.Data)
				r.mu.Unlock()
			case <-done:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(done)
		<-stopped
		relayRecorders.Delete(ex)
	})
}

// relayed returns what a connected exchange has relayed, in order
func relayed(t *testing.T, ex *Exchange) []any {
	t.Helper()
	stored, ok := relayRecorders.Load(ex)
	require.True(t, ok, "the exchange must be connected with a relay recorder")
	r, ok := stored.(*relayRecorder)
	require.True(t, ok, "the relay recorder must be stored")
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.payloads)
}

// relayedErrors returns the errors a connected exchange has relayed, in order
func relayedErrors(t *testing.T, ex *Exchange) []error {
	t.Helper()
	var errs []error
	for _, p := range relayed(t, ex) {
		if err, ok := p.(error); ok {
			errs = append(errs, err)
		}
	}
	return errs
}

// relayedPayloads drains what an exchange that is not connected has relayed so far
func relayedPayloads(ex *Exchange) []any {
	var got []any
	for {
		select {
		case p := <-ex.Websocket.DataHandler.C:
			got = append(got, p.Data)
		default:
			return got
		}
	}
}

// websocketFixtures are the testdata files recording websocket frames, one a line: wsPublic.jsonl trimmed from live
// market data, the others HTX's documented examples of each endpoint's private pushes
var websocketFixtures = []string{"wsPublic.jsonl", "wsSpotPrivate.jsonl", "wsDeliveryPrivate.jsonl", "wsCoinMarginedPrivate.jsonl", "wsUSDTMarginedPrivate.jsonl"}

// recordedFrames holds each websocket fixture's frames by file name
var recordedFrames = sync.OnceValues(func() (map[string][][]byte, error) {
	frames := make(map[string][][]byte, len(websocketFixtures))
	for _, name := range websocketFixtures {
		recorded, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			return nil, err
		}
		for line := range bytes.Lines(recorded) {
			if frame := bytes.TrimSpace(line); len(frame) != 0 {
				frames[name] = append(frames[name], frame)
			}
		}
	}
	return frames, nil
})

// fixtureFrames returns the frames a websocket fixture recorded on a channel, or notification topic, in order
func fixtureFrames(tb testing.TB, fixture, channel string) [][]byte {
	tb.Helper()
	frames, err := recordedFrames()
	require.NoError(tb, err, "recordedFrames must not error")
	var got [][]byte
	for _, frame := range frames[fixture] {
		if frameChannel(frame) == channel {
			got = append(got, frame)
		}
	}
	require.NotEmptyf(tb, got, "fixture %s must record channel %s", fixture, channel)
	return got
}

// frameChannel returns a frame's channel, or its topic for a notification
func frameChannel(frame []byte) string {
	if channel, err := jsonparser.GetString(frame, "ch"); err == nil {
		return channel
	}
	topic, _ := jsonparser.GetString(frame, "topic")
	return topic
}

// topicMatches reports whether a notification on topic reaches a subscription to subscribed, which names the topic or,
// ending in *, every contract's
func topicMatches(subscribed, topic string) bool {
	if prefix, ok := strings.CutSuffix(subscribed, "*"); ok {
		return strings.HasPrefix(topic, prefix)
	}
	return topic == subscribed
}

// newChannelTestExchange returns an exchange named after the test, with placeholder credentials and its trade feed on,
// and a connection to an endpoint that its manager created and tracks, not dialled, for handling frames as they arrive
// on it
func newChannelTestExchange(t *testing.T, endpoint exchange.URL) (*Exchange, websocket.Connection) {
	t.Helper()
	ex := newTestExchange(t)
	setTestCredentials(ex, &accounts.Credentials{Key: testAPIKey, Secret: testAPISecret})
	ex.Features.Enabled.TradeFeed = true
	conn, err := ex.Websocket.CreateTestConnection(endpoint)
	require.NoError(t, err, "CreateTestConnection must not error")
	require.NoError(t, ex.Websocket.TrackTestConnection(endpoint, conn), "TrackTestConnection must not error")
	return ex, conn
}

// subscribeTestChannel holds a subscription on a connection, as the manager does once HTX acknowledges it
func subscribeTestChannel(t *testing.T, ex *Exchange, conn websocket.Connection, s *subscription.Subscription) *subscription.Subscription {
	t.Helper()
	s.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: s}, connection: conn})
	require.NoError(t, ex.Websocket.AddSuccessfulSubscriptions(conn, s), "AddSuccessfulSubscriptions must not error")
	return s
}

// matchedResponse returns the one response a request awaiting a match received
func matchedResponse(t *testing.T, responses <-chan websocket.MatchedResponse) []byte {
	t.Helper()
	select {
	case r := <-responses:
		require.NoError(t, r.Err, "the matched response must not error")
		require.Len(t, r.Responses, 1, "one response must be matched")
		return r.Responses[0]
	case <-time.After(time.Second):
		require.Fail(t, "a response must be matched")
		return nil
	}
}

// wsFixture answers a request with HTX's documented acknowledgement, for local test servers whose handlers stand in
// for HTX where the mock of its websocket cannot, such as rejections and held replies
func wsFixture(tb testing.TB, msg []byte, w *gws.Conn) error {
	tb.Helper()
	operation, _ := jsonparser.GetString(msg, "op")
	topic, _ := jsonparser.GetString(msg, "topic")
	if operation == wsAuthChannel {
		return w.WriteMessage(gws.TextMessage, []byte(`{"op":"auth","type":"api","ts":1489474081631,"err-code":0,"data":{"user-id":"12345678"}}`))
	}
	if operation == wsSubOp || operation == wsUnsubOp {
		return w.WriteMessage(gws.TextMessage, []byte(`{"op":"`+operation+`","topic":"`+topic+`","ts":1489474081631,"err-code":0}`))
	}
	if operation == "pong" {
		return nil
	}
	cid, _ := jsonparser.GetString(msg, "cid")
	switch operation {
	case "place_order", "cancel_order":
		return w.WriteMessage(gws.TextMessage, []byte(`{"code":200,"message":"Success","cid":"`+cid+`","data":{"order_id":"1","client_order_id":"2"},"rate_limit":{"limit":"24","interval":"3000","remaining":"19","reset":"1772779491561"}}`))
	case "place_batch_orders", "cancel_batch_orders", "cancel_all_orders":
		return w.WriteMessage(gws.TextMessage, []byte(`{"code":200,"message":"Success","cid":"`+cid+`","data":[{"order_id":"1","client_order_id":"2"}],"rate_limit":{"limit":"24","interval":"3000","remaining":"19","reset":"1772779491561"}}`))
	}
	action, _ := jsonparser.GetString(msg, "action")
	channel, _ := jsonparser.GetString(msg, "ch")
	if action == "req" && channel == "auth" {
		return w.WriteMessage(gws.TextMessage, []byte(`{"action":"req","code":200,"ch":"auth","data":{}}`))
	}
	if action == "sub" {
		return w.WriteMessage(gws.TextMessage, []byte(`{"action":"sub","code":200,"ch":"`+channel+`"}`))
	}
	id, _ := jsonparser.GetString(msg, "id")
	sub, _ := jsonparser.GetString(msg, "sub")
	if id != "" && sub != "" {
		return w.WriteMessage(gws.TextMessage, []byte(`{"id":"`+id+`","status":"ok","subbed":"`+sub+`"}`))
	}
	unsub, _ := jsonparser.GetString(msg, "unsub")
	if id != "" && unsub != "" {
		return w.WriteMessage(gws.TextMessage, []byte(`{"id":"`+id+`","status":"ok","unsubbed":"`+unsub+`"}`))
	}
	return fmt.Errorf("%w: %s", errUnhandledMockWebsocketMessage, msg)
}

func TestWebsocketFixture(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, request, response string
	}{
		{"derivatives login", `{"op":"auth"}`, `{"op":"auth","type":"api","ts":1489474081631,"err-code":0,"data":{"user-id":"12345678"}}`},
		{"derivatives subscription", `{"op":"sub","topic":"orders.*"}`, `{"op":"sub","topic":"orders.*","ts":1489474081631,"err-code":0}`},
		{"spot login", `{"action":"req","ch":"auth"}`, `{"action":"req","code":200,"ch":"auth","data":{}}`},
		{"public unsubscription", `{"id":"17","unsub":"market.btcusdt.detail"}`, `{"id":"17","status":"ok","unsubbed":"market.btcusdt.detail"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewTestServer(t, mockws.CurryWsMockUpgrader(t, wsFixture))
			server.Start()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			dialer := new(gws.Dialer)
			conn, response, err := dialer.DialContext(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if response != nil && response.Body != nil {
				t.Cleanup(func() { assert.NoError(t, response.Body.Close(), "handshake response should close") })
			}
			require.NoError(t, err, "local websocket must connect")
			t.Cleanup(func() { assert.NoError(t, conn.Close(), "local websocket should close") })
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)), "fixture read must have a deadline")
			require.NoError(t, conn.SetWriteDeadline(time.Now().Add(5*time.Second)), "fixture write must have a deadline")
			require.NoError(t, conn.WriteMessage(gws.TextMessage, []byte(tc.request)), "fixture request must be written")
			_, data, err := conn.ReadMessage()
			require.NoError(t, err, "fixture response must be readable")
			assert.JSONEq(t, tc.response, string(data), "fixture should return the documented acknowledgement")
		})
	}
	t.Run("heartbeat and unknown operations", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, wsFixture(t, []byte(`{"op":"pong"}`), nil), "heartbeat response must require no reply")
		require.ErrorIs(t, wsFixture(t, []byte(`{"op":"unknown"}`), nil), errUnhandledMockWebsocketMessage, "unknown operation must return its sentinel")
	})
}

func TestStringToOrderSide(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input string
		want  order.Side
		err   error
	}{
		{input: "buy-limit", want: order.Buy},
		{input: "sell-limit", want: order.Sell},
		{input: "woah-nelly", want: order.UnknownSide, err: errUnrecognisedOrderSide},
	} {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			got, err := stringToOrderSide(tc.input)
			require.ErrorIs(t, err, tc.err, "stringToOrderSide must return the expected error")
			assert.Equal(t, tc.want, got, "stringToOrderSide should return the order type's side")
		})
	}
}

func TestStringToOrderType(t *testing.T) {
	t.Parallel()
	type testCase struct {
		input    string
		expected order.Type
	}
	for _, tc := range []testCase{
		{"buy-limit", order.Limit}, {"sell-market", order.Market}, {"buy-stop-limit", order.StopLimit}, {"sell-stop-limit-fok", order.StopLimit}, {"buy-ioc", order.Limit}, {"sell-ioc", order.Limit}, {"woah-nelly", order.UnknownType},
	} {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			result, err := stringToOrderType(tc.input)
			if tc.expected == order.UnknownType {
				require.ErrorIs(t, err, errUnrecognisedOrderType, "unknown type must fail")
			} else {
				require.NoError(t, err, "documented type must decode")
			}
			assert.Equal(t, tc.expected, result, "order type should match")
		})
	}
}

func TestGetSubscriptionTemplate(t *testing.T) {
	t.Parallel()
	tmpl, err := e.GetSubscriptionTemplate(&subscription.Subscription{})
	require.NoError(t, err, "GetSubscriptionTemplate must not error")
	assert.NotNil(t, tmpl, "subscription template should be returned")
}

func TestWebsocketHandleData(t *testing.T) {
	t.Parallel()
	t.Run("nil connection", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
		// Held by its channel name and no connection, as a single connection exchange holds its subscriptions
		unscoped := &subscription.Subscription{Key: "market.btcusdt.detail", Asset: asset.Spot, Channel: subscription.TickerChannel, Pairs: currency.Pairs{btcusdtPair}, QualifiedChannel: "market.btcusdt.detail"}
		require.NoError(t, ex.Websocket.AddSuccessfulSubscriptions(nil, unscoped), "AddSuccessfulSubscriptions must not error")
		err := ex.wsHandleData(t.Context(), nil, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.detail")[0])
		require.ErrorIs(t, err, common.ErrNilPointer, "wsHandleData must require the connection the message arrived on")
		assert.Empty(t, relayedPayloads(ex), "wsHandleData should relay nothing for a message on no connection")
	})
	t.Run("unhandled message", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		raw := []byte(`{"unexpected":true}`)
		require.NoError(t, ex.wsHandleData(t.Context(), conn, raw), "wsHandleData must not error for an unhandled message")
		assert.Equal(t, []any{websocket.UnhandledMessageWarning{Message: ex.Name + websocket.UnhandledMessage + string(raw)}}, relayedPayloads(ex), "wsHandleData should relay a warning for an unhandled message")
	})
	t.Run("error reply", func(t *testing.T) {
		t.Parallel()
		_, conn := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		// Recorded live from the trade endpoint, for an operation on an unauthenticated connection
		err := e.wsHandleData(t.Context(), conn, []byte(`{"ts":1795405976194,"err-code":2002,"err-msg":"invalid.auth.state"}`))
		require.ErrorIs(t, err, errAPIResponse, "wsHandleData must return HTX's error")
		assert.ErrorContains(t, err, "invalid.auth.state (2002)", "wsHandleData should return HTX's error message and code")
	})
	t.Run("push without a subscription", func(t *testing.T) {
		t.Parallel()
		_, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		err := e.wsHandleData(t.Context(), conn, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.detail")[0])
		require.ErrorIs(t, err, subscription.ErrNotFound, "wsHandleData must refuse a push for no subscription on its connection")
		_, conn = newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
		err = e.wsHandleData(t.Context(), conn, fixtureFrames(t, "wsDeliveryPrivate.jsonl", "orders.ada")[0])
		require.ErrorIs(t, err, subscription.ErrNotFound, "wsHandleData must refuse a notification for no subscription on its connection")
	})
	t.Run("push on another connection", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		subscribeTestChannel(t, ex, conn, &subscription.Subscription{Asset: asset.Spot, Channel: subscription.TickerChannel, Pairs: currency.Pairs{btcusdtPair}, QualifiedChannel: "market.btcusdt.detail"})
		other, err := ex.Websocket.CreateTestConnection(exchange.WebsocketSpot)
		require.NoError(t, err, "CreateTestConnection must not error")
		require.NoError(t, ex.Websocket.TrackTestConnection(exchange.WebsocketSpot, other), "TrackTestConnection must not error")
		err = ex.wsHandleData(t.Context(), other, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.detail")[0])
		require.ErrorIs(t, err, subscription.ErrNotFound, "wsHandleData must not route a push to another connection's subscription")
		assert.Empty(t, relayedPayloads(ex), "wsHandleData should relay nothing for a push on another connection")
	})
	t.Run("push before its acknowledgement completes the batch", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		sub := &subscription.Subscription{Asset: asset.Spot, Channel: subscription.TickerChannel, Pairs: currency.Pairs{btcusdtPair}, QualifiedChannel: "market.btcusdt.detail"}
		sub.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: sub}, connection: conn})
		require.NoError(t, ex.Websocket.AddSubscriptions(conn, sub), "AddSubscriptions must not error")
		assert.Empty(t, conn.Subscriptions().List(), "the connection should not hold the subscription until its batch completes")
		require.NoError(t, ex.wsHandleData(t.Context(), conn, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.detail")[0]), "wsHandleData must route a push to its pending subscription")
		stored, err := ticker.GetTicker(ex.Name, btcusdtPair, asset.Spot)
		require.NoError(t, err, "GetTicker must find the pushed ticker")
		assert.Equal(t, 61291.15, stored.Last, "the pushed ticker should be stored")
	})
	for _, raw := range []string{`{"action":"sub"}`, `{"action":"unsub"}`, `{"action":"req"}`, `{"op":"sub"}`, `{"op":"unsub"}`, `{"op":"notify"}`} {
		t.Run("missing channel "+raw, func(t *testing.T) {
			t.Parallel()
			_, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
			require.ErrorIs(t, e.wsHandleData(t.Context(), conn, []byte(raw)), common.ErrParsingWSField, "wsHandleData must refuse a reply without its channel or topic")
		})
	}
	t.Run("replies reach their requests", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, signature, raw string
		}{
			{name: "request ID", signature: "1", raw: `{"id":"1","status":"ok"}`},
			{name: "client ID", signature: "40sG903yz80oDFWr", raw: `{"code":200,"message":"Success","data":{"order_id":"1358750089008340992","client_order_id":"2025010000011"},"ts":1743992865586,"cid":"40sG903yz80oDFWr"}`},
			{name: "private spot authentication", signature: wsAuthChannel, raw: `{"action":"req","code":200,"ch":"auth","data":{}}`},
			{name: "contract authentication", signature: wsAuthChannel, raw: `{"op":"auth","type":"api","ts":1489474081631,"err-code":0,"data":{"user-id":"12345678"}}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ex, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
				responses, err := conn.MatchReturnResponses(t.Context(), tc.signature, 1)
				require.NoError(t, err, "MatchReturnResponses must not error")
				require.NoError(t, ex.wsHandleData(t.Context(), conn, []byte(tc.raw)), "wsHandleData must not error for an awaited reply")
				assert.Equal(t, tc.raw, string(matchedResponse(t, responses)), "wsHandleData should pass the reply to its request")
				assert.Empty(t, relayedPayloads(ex), "wsHandleData should relay nothing for an awaited reply")
			})
		}
	})
	t.Run("heartbeats reach their handlers", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw, err string
		}{
			{raw: `{"ping":1795405851619}`, err: "error sending pong response"},
			{raw: `{"action":"ping","data":{"ts":1575537778295}}`, err: "error sending auth pong response"},
			{raw: `{"op":"ping","ts":"1795405895829"}`, err: "error sending futures pong response"},
		} {
			t.Run(tc.raw, func(t *testing.T) {
				t.Parallel()
				_, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
				// The connection is not dialled, so answering fails, naming the handler that answered
				assert.ErrorContains(t, e.wsHandleData(t.Context(), conn, []byte(tc.raw)), tc.err, "wsHandleData should pass a heartbeat to its handler")
			})
		}
	})
}

func TestWebsocketHandleChannelMsgs(t *testing.T) {
	t.Parallel()
	t.Run("candles", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
		sub := &subscription.Subscription{Asset: asset.Spot, Channel: subscription.CandlesChannel, Pairs: currency.Pairs{btcusdtPair}, Interval: kline.OneMin}
		require.NoError(t, ex.wsHandleChannelMsgs(t.Context(), sub, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.kline.1min")[0]), "wsHandleChannelMsgs must not error for a candle")
		relayedCandles := relayedPayloads(ex)
		require.Len(t, relayedCandles, 1, "wsHandleChannelMsgs must relay the candle")
		assert.IsType(t, kline.Item{}, relayedCandles[0], "wsHandleChannelMsgs should pass a candle to its handler")
	})
	t.Run("private contract channel", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleChannelMsgs(t.Context(), &subscription.Subscription{Asset: asset.Binary, Channel: subscription.MyOrdersChannel, Authenticated: true}, []byte(`{}`))
		assert.ErrorIs(t, err, asset.ErrNotSupported, "wsHandleChannelMsgs should pass a private contract channel to the contract handler")
	})
	t.Run("unsupported channel", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleChannelMsgs(t.Context(), &subscription.Subscription{Asset: asset.Spot, Channel: "unsupported"}, []byte(`{}`))
		assert.ErrorIs(t, err, common.ErrNotYetImplemented, "wsHandleChannelMsgs should refuse a channel it has no handler for")
	})
}

func TestManageSubs(t *testing.T) {
	t.Parallel()
	t.Run("expired delivery does not block later flush", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "HTX setup must succeed")
		server := httptest.NewServer(mockws.CurryWsMockUpgrader(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
			tb.Helper()
			unsub, _ := jsonparser.GetString(message, "unsub")
			assert.NotEqual(tb, "market.BTC200101.detail", unsub, "expired topics should be removed locally")
			return wsFixture(tb, message, conn)
		}))
		t.Cleanup(server.Close)
		t.Cleanup(func() {
			if err := h.Websocket.Disable(); err != nil {
				assert.ErrorIs(t, err, websocket.ErrAlreadyDisabled, "manager should disable cleanly")
			}
			if err := h.Websocket.Shutdown(); err != nil {
				assert.ErrorIs(t, err, websocket.ErrNotConnected, "test sockets should shut down cleanly")
			}
		})
		futurePair := currency.NewPair(currency.BTC, currency.NewCode(time.Now().UTC().AddDate(0, 0, 7).Format("060102")))
		h.API.AuthenticatedWebsocketSupport = false
		h.Features.Subscriptions = subscription.List{
			{Enabled: true, Asset: asset.Futures, Channel: subscription.TickerChannel, Pairs: currency.Pairs{futurePair}},
			{Enabled: true, Asset: asset.USDTMarginedFutures, Channel: subscription.TickerChannel, Pairs: currency.Pairs{btcusdtPair}},
		}
		require.NoError(t, h.Websocket.SetAllConnectionURLs("ws"+strings.TrimPrefix(server.URL, "http")), "mock websocket URLs must be set")
		require.NoError(t, h.Websocket.Connect(t.Context()), "test connections must open")
		conn, err := h.Websocket.GetConnection(exchange.WebsocketFutures)
		require.NoError(t, err, "delivery connection must exist")
		expired := &subscription.Subscription{Enabled: true, Asset: asset.Futures, Channel: subscription.TickerChannel, QualifiedChannel: "market.BTC200101.detail", Pairs: currency.Pairs{currency.NewPair(currency.BTC, currency.NewCode("200101"))}}
		require.NoError(t, h.manageSubs(t.Context(), conn, wsSubOp, subscription.List{expired}), "subscription from before delivery must be seeded")
		require.NoError(t, conn.Subscriptions().Add(expired), "connection ownership from before delivery must be seeded")
		ethusdt := currency.NewPair(currency.ETH, currency.USDT)
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair, ethusdt}, asset.USDTMarginedFutures, false), "USDT pairs must be available")
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair, ethusdt}, asset.USDTMarginedFutures, true), "USDT pairs must be enabled")
		h.Features.Subscriptions = subscription.List{h.Features.Subscriptions[0], expired, {Enabled: true, Asset: asset.USDTMarginedFutures, Channel: subscription.TickerChannel, Pairs: currency.Pairs{ethusdt}}}
		require.NoError(t, h.Websocket.FlushChannels(t.Context()), "expired delivery must not block later connection changes")
		assert.Nil(t, h.Websocket.GetSubscription(expired.EnsureKeyed()), "expired subscription should no longer be registered")
		usdtConn, err := h.Websocket.GetConnection(exchange.WebsocketUSDTMargined)
		require.NoError(t, err, "USDT connection must remain usable")
		assert.NotNil(t, usdtConn, "USDT connection should remain connected")
		var later *subscription.Subscription
		for _, sub := range h.Websocket.GetSubscriptions() {
			if sub.Asset == asset.USDTMarginedFutures && len(sub.Pairs) == 1 && sub.Pairs[0].Equal(ethusdt) {
				later = sub
			}
		}
		require.NotNil(t, later, "later USDT subscription must be registered")
		assert.Equal(t, subscription.SubscribedState, later.State(), "later USDT subscription should be active")
	})
	t.Run("expired delivery unregisters without sending", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketFutures)
		ex.now = func() time.Time { return time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC) }
		sub := &subscription.Subscription{Asset: asset.Futures, Channel: subscription.TickerChannel, QualifiedChannel: "market.BTC291228.detail", Pairs: currency.Pairs{currency.NewPair(currency.BTC, currency.NewCode("291228"))}}
		require.NoError(t, ex.Websocket.AddSubscriptions(conn, sub), "expired registration must be seeded")
		require.NoError(t, sub.SetState(subscription.SubscribedState), "seeded subscription must be active")
		require.NoError(t, ex.manageSubs(t.Context(), conn, wsUnsubOp, subscription.List{sub}), "expired topic must be removed without using the disconnected socket")
		assert.Empty(t, ex.Websocket.GetSubscriptions(), "expired registration should be removed")
	})
	t.Run("failed subscription removes registration", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		sub := &subscription.Subscription{Asset: asset.Spot, Channel: subscription.TickerChannel, QualifiedChannel: "market.btcusdt.detail", Pairs: currency.Pairs{btcusdtPair}}
		require.ErrorContains(t, ex.manageSubs(t.Context(), conn, wsSubOp, subscription.List{sub}), "websocket connection is disconnected", "subscription must fail on a disconnected socket")
		assert.Empty(t, ex.Websocket.GetSubscriptions(), "failed subscription should leave no registration")
	})
	t.Run("several subscriptions", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.manageSubs(t.Context(), nil, wsSubOp, nil), subscription.ErrBatchingNotSupported, "empty subscription batches must be rejected")
		require.ErrorIs(t, e.manageSubs(t.Context(), nil, wsSubOp, subscription.List{{}, {}}), subscription.ErrBatchingNotSupported, "subscription batches must be rejected")
	})
}

// subscriptionRequestCase is a subscription on one of HTX's websocket endpoints and the request that subscribes to it
type subscriptionRequestCase struct {
	name             string
	endpoint         exchange.URL
	url              string
	sub              *subscription.Subscription
	subscribe        string
	unsubscribe      string
	requiresLiveKeys bool
}

// subscriptionRequestCases covers each kind of subscription request: a market data topic, the private spot channels and
// the contract notification topics, the USDT-margined account topic taking no contract code
func subscriptionRequestCases() []subscriptionRequestCase {
	return []subscriptionRequestCase{
		{
			name: "market data", endpoint: exchange.WebsocketSpot, url: wsSpotURL + wsPublicPath,
			sub:         &subscription.Subscription{Enabled: true, Asset: asset.Spot, Channel: subscription.AllTradesChannel},
			subscribe:   `{"id":"sub:market.btcusdt.trade.detail","sub":"market.btcusdt.trade.detail"}`,
			unsubscribe: `{"id":"unsub:market.btcusdt.trade.detail","unsub":"market.btcusdt.trade.detail"}`,
		},
		{
			name: "private spot", endpoint: exchange.WebsocketPrivate, url: wsSpotURL + wsPrivatePath, requiresLiveKeys: true,
			sub:       &subscription.Subscription{Enabled: true, Asset: asset.Spot, Channel: subscription.MyTradesChannel, Authenticated: true},
			subscribe: `{"action":"sub","ch":"trade.clearing#*#1"}`, unsubscribe: `{"action":"unsub","ch":"trade.clearing#*#1"}`,
		},
		{
			name: "delivery notification", endpoint: exchange.WebsocketFuturesPrivate, url: wsFuturesPrivateURL, requiresLiveKeys: true,
			sub:       &subscription.Subscription{Enabled: true, Asset: asset.Futures, Channel: subscription.MyAccountChannel, Authenticated: true},
			subscribe: `{"op":"sub","topic":"accounts.*"}`, unsubscribe: `{"op":"unsub","topic":"accounts.*"}`,
		},
		{
			name: "coin-margined notification", endpoint: exchange.WebsocketCoinMarginedPrivate, url: wsCoinMarginedPrivateURL, requiresLiveKeys: true,
			sub:       &subscription.Subscription{Enabled: true, Asset: asset.CoinMarginedFutures, Channel: wsPositionsChannel, Authenticated: true},
			subscribe: `{"op":"sub","topic":"positions.*"}`, unsubscribe: `{"op":"unsub","topic":"positions.*"}`,
		},
		{
			name: "USDT-margined notification", endpoint: exchange.WebsocketUSDTMarginedPrivate, url: wsUSDTMarginedPrivateURL, requiresLiveKeys: true,
			sub:       &subscription.Subscription{Enabled: true, Asset: asset.USDTMarginedFutures, Channel: subscription.MyOrdersChannel, Authenticated: true},
			subscribe: `{"op":"sub","topic":"orders","contract_code":"*"}`, unsubscribe: `{"op":"unsub","topic":"orders","contract_code":"*"}`,
		},
		{
			name: "USDT-margined account notification", endpoint: exchange.WebsocketUSDTMarginedPrivate, url: wsUSDTMarginedPrivateURL, requiresLiveKeys: true,
			sub:       &subscription.Subscription{Enabled: true, Asset: asset.USDTMarginedFutures, Channel: subscription.MyAccountChannel, Authenticated: true},
			subscribe: `{"op":"sub","topic":"account"}`, unsubscribe: `{"op":"unsub","topic":"account"}`,
		},
	}
}

// connectedSubscriptionTestExchange returns an exchange connected to an endpoint with a subscription on it, as the
// manager connects only an endpoint with something to subscribe to, and the connection
func connectedSubscriptionTestExchange(t *testing.T, tc *subscriptionRequestCase) (*Exchange, *websocketVenue, websocket.Connection) {
	t.Helper()
	ex, venue := newWebsocketTestExchange(t)
	require.NoError(t, ex.SetPairs(currency.Pairs{btcusdtPair}, asset.Spot, true), "SetPairs must not error")
	seed := &subscription.Subscription{Enabled: true, Asset: tc.sub.Asset, Channel: subscription.TickerChannel}
	if tc.sub.Authenticated {
		seed = &subscription.Subscription{Enabled: true, Asset: tc.sub.Asset, Channel: subscription.MyOrdersChannel, Authenticated: true}
		if tc.sub.Channel == subscription.MyOrdersChannel {
			seed.Channel = subscription.MyAccountChannel
		}
	}
	connectWebsocketTestExchange(t, ex, subscription.List{seed})
	conn, err := ex.Websocket.GetConnection(tc.endpoint)
	require.NoError(t, err, "GetConnection must not error")
	return ex, venue, conn
}

// subscriptionOn returns the subscription held to a channel of an asset
func subscriptionOn(ex *Exchange, a asset.Item, channel string) *subscription.Subscription {
	for _, s := range ex.Websocket.GetSubscriptions() {
		if s.Asset == a && s.Channel == channel {
			return s
		}
	}
	return nil
}

func TestSubscribeConnection(t *testing.T) {
	t.Parallel()
	for _, tc := range subscriptionRequestCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.requiresLiveKeys {
				skipLiveWithoutCredentials(t)
			}
			ex, venue, conn := connectedSubscriptionTestExchange(t, &tc)
			require.NoError(t, ex.subscribeConnection(t.Context(), conn, subscription.List{tc.sub.Clone()}), "subscribeConnection must not error")
			s := subscriptionOn(ex, tc.sub.Asset, tc.sub.Channel)
			require.NotNil(t, s, "subscribeConnection must hold the subscription")
			assert.Equal(t, subscription.SubscribedState, s.State(), "subscribeConnection should hold the subscription as subscribed once HTX acknowledges it")
			if mockTests {
				requests := venue.received(websocketPath(tc.url))
				require.NotEmpty(t, requests, "the endpoint must receive the subscription")
				assert.JSONEq(t, tc.subscribe, string(requests[len(requests)-1]), "subscribeConnection should send HTX's subscription request")
			}
			assert.Empty(t, relayedErrors(t, ex), "the subscription's pushes should be handled without error")
		})
	}
	t.Run("market data pushes", func(t *testing.T) {
		t.Parallel()
		tc := subscriptionRequestCases()[0]
		ex, _, conn := connectedSubscriptionTestExchange(t, &tc)
		require.NoError(t, ex.subscribeConnection(t.Context(), conn, subscription.List{tc.sub.Clone()}), "subscribeConnection must not error")
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			var trades int
			for _, p := range relayed(t, ex) {
				if d, ok := p.(trade.Data); ok && d.CurrencyPair.Equal(btcusdtPair) {
					trades++
				}
			}
			assert.Positive(c, trades, "the subscribed trades should be relayed")
		}, 30*time.Second, 50*time.Millisecond, "the subscription must deliver HTX's pushes")
		assert.Empty(t, relayedErrors(t, ex), "the subscription's pushes should be handled without error")
	})
	t.Run("refused topic", func(t *testing.T) {
		t.Parallel()
		tc := subscriptionRequestCases()[0]
		ex, _, conn := connectedSubscriptionTestExchange(t, &tc)
		unlisted := &subscription.Subscription{
			Enabled: true, Asset: asset.Spot, Channel: subscription.TickerChannel, QualifiedChannel: "market.notapair.detail",
			Pairs: currency.Pairs{currency.NewPair(currency.NewCode("NOTAPAIR"), currency.USDT)},
		}
		err := ex.subscribeConnection(t.Context(), conn, subscription.List{unlisted})
		require.ErrorIs(t, err, errAPIResponse, "subscribeConnection must return HTX's refusal")
		assert.ErrorContains(t, err, "invalid symbol notapair (bad-request)", "subscribeConnection should return HTX's reason")
		assert.Nil(t, ex.Websocket.GetSubscription(unlisted), "a refused subscription should not be held")
	})
}

func TestUnsubscribeConnection(t *testing.T) {
	t.Parallel()
	for _, tc := range subscriptionRequestCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.requiresLiveKeys {
				skipLiveWithoutCredentials(t)
			}
			ex, venue, conn := connectedSubscriptionTestExchange(t, &tc)
			require.NoError(t, ex.subscribeConnection(t.Context(), conn, subscription.List{tc.sub.Clone()}), "subscribeConnection must not error")
			s := subscriptionOn(ex, tc.sub.Asset, tc.sub.Channel)
			require.NotNil(t, s, "subscribeConnection must hold the subscription")
			require.NoError(t, ex.unsubscribeConnection(t.Context(), conn, subscription.List{s}), "unsubscribeConnection must not error")
			assert.Nil(t, subscriptionOn(ex, tc.sub.Asset, tc.sub.Channel), "unsubscribeConnection should forget the subscription once HTX acknowledges it")
			assert.Equal(t, subscription.UnsubscribedState, s.State(), "unsubscribeConnection should mark the subscription unsubscribed")
			if mockTests {
				requests := venue.received(websocketPath(tc.url))
				require.NotEmpty(t, requests, "the endpoint must receive the unsubscription")
				assert.JSONEq(t, tc.unsubscribe, string(requests[len(requests)-1]), "unsubscribeConnection should send HTX's unsubscription request")
			}
		})
	}
	t.Run("topic not subscribed", func(t *testing.T) {
		t.Parallel()
		tc := subscriptionRequestCases()[0]
		ex, _, conn := connectedSubscriptionTestExchange(t, &tc)
		unsubscribed := &subscription.Subscription{Enabled: true, Asset: asset.Spot, Channel: subscription.AllTradesChannel, Pairs: currency.Pairs{btcusdtPair}, QualifiedChannel: "market.btcusdt.trade.detail"}
		err := ex.unsubscribeConnection(t.Context(), conn, subscription.List{unsubscribed})
		require.ErrorIs(t, err, errAPIResponse, "unsubscribeConnection must return HTX's refusal")
		assert.ErrorContains(t, err, "unsub with not subbed topic (bad-request)", "unsubscribeConnection should return HTX's reason")
	})
}

func TestChannelName(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "market.BTC-USD.kline", channelName(&subscription.Subscription{Channel: subscription.CandlesChannel}, btcusdPair), "candles should expand to the kline topic")
	assert.Equal(t, "public.BTC-USD.funding_rate", channelName(&subscription.Subscription{Channel: wsFundingRateChannel}, btcusdPair), "funding-rate channel should expand to the HTX topic")
	assert.Equal(t, "public.BTC-USD.funding_rate", channelName(&subscription.Subscription{Channel: wsFundingRateTopic}, btcusdPair), "saved funding-rate subscriptions should still expand")
	assert.Equal(t, "trade.clearing#*#1", channelName(&subscription.Subscription{Channel: subscription.MyTradesChannel}, btcusdPair), "private spot trades should expand to the clearing channel with cancellations")
	type testCase struct {
		channel string
		want    string
	}
	for _, tt := range []testCase{
		{channel: subscription.MyOrdersChannel, want: "orders"},
		{channel: wsTradeUpdatesChannel, want: "trade"},
		{channel: wsExecutionDetailsChannel, want: "trade_detail"},
		{channel: wsPositionsChannel, want: "positions"},
		{channel: subscription.MyAccountChannel, want: "account"},
		{channel: subscription.MyTradesChannel, want: "match_orders"},
		{channel: wsTriggerOrdersChannel, want: "algo_orders"},
	} {
		t.Run(tt.channel, func(t *testing.T) {
			t.Parallel()
			sub := &subscription.Subscription{Asset: asset.USDTMarginedFutures, Channel: tt.channel, Authenticated: true}
			assert.Equal(t, tt.want, channelName(sub), "private USDT-margined channel should use the documented V5 topic")
		})
	}
	assert.Equal(t, "orders.*", channelName(&subscription.Subscription{
		Asset:         asset.CoinMarginedFutures,
		Channel:       subscription.MyOrdersChannel,
		Authenticated: true,
	}), "coin-margined private channels should retain the documented wildcard topic")
	assert.Panics(t, func() { channelName(&subscription.Subscription{Channel: wsOrderbookChannel}, btcusdPair) }, "an unknown channel should panic")
}

func TestIsWildcardChannel(t *testing.T) {
	t.Parallel()
	assert.False(t, isWildcardChannel(&subscription.Subscription{Channel: subscription.CandlesChannel}), "market data channels should name their pairs")
	assert.True(t, isWildcardChannel(&subscription.Subscription{Channel: subscription.MyOrdersChannel}), "private order channels should cover every pair")
	assert.True(t, isWildcardChannel(&subscription.Subscription{Channel: subscription.MyAccountChannel}), "private account channels should cover every pair")
	assert.True(t, isWildcardChannel(&subscription.Subscription{Channel: wsPositionsChannel, Authenticated: true}), "authenticated channels should cover every pair")
}

func TestGetErrResp(t *testing.T) {
	t.Parallel()
	err := getErrResp([]byte(`{"status":"error","err-code":"bad-request","err-msg":"invalid topic promiscuous.drop🐻s.nearby"}`))
	assert.ErrorIs(t, err, errAPIResponse, "V1 API errors should wrap the API sentinel")
	assert.ErrorContains(t, err, "invalid topic promiscuous.drop🐻s.nearby (bad-request)", "V1 errors should return correctly")
	err = getErrResp([]byte(`{"status":"ok","subbed":"market.btcusdt.trade.detail"}`))
	assert.NoError(t, err, "V1 success should not error")

	err = getErrResp([]byte(`{"action":"sub","code":2001,"ch":"naughty.drop🐻s.locally","message":"invalid.ch"}`))
	assert.ErrorIs(t, err, errAPIResponse, "V2 API errors should wrap the API sentinel")
	assert.ErrorContains(t, err, "invalid.ch (2001)", "V2 errors should return correctly")

	err = getErrResp([]byte(`{"action":"sub","code":200,"ch":"orders#btcusdt","data":{}}`))
	assert.NoError(t, err, "V2 success should not error")

	err = getErrResp([]byte(`{"op":"auth","err-code":0}`))
	assert.NoError(t, err, "derivative websocket success should not error")
	err = getErrResp([]byte(`{"op":"auth","err-code":2001,"err-msg":"invalid authentication"}`))
	assert.ErrorIs(t, err, errAPIResponse, "derivative API errors should wrap the API sentinel")
	assert.ErrorContains(t, err, "invalid authentication (2001)", "derivative websocket errors should include their numeric code")
	assert.ErrorIs(t, getErrResp([]byte(`{"err-code":true}`)), common.ErrParsingWSField, "an error code of an unexpected type should be refused")
	assert.ErrorIs(t, getErrResp([]byte(`{"code":"x"}`)), common.ErrParsingWSField, "a V2 code of an unexpected type should be refused")
}

func TestWebsocketSubscriptionKeyMatch(t *testing.T) {
	t.Parallel()
	ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
	other, err := ex.Websocket.CreateTestConnection(exchange.WebsocketSpot)
	require.NoError(t, err, "second connection must be created")
	sub := &subscription.Subscription{Asset: asset.Spot, Channel: subscription.TickerChannel, QualifiedChannel: "market.btcusdt.detail", Pairs: currency.Pairs{btcusdtPair}}
	key := wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: sub}, connection: conn}
	type testCase struct {
		name  string
		query wsSubscriptionKey
		other subscription.MatchableKey
		want  bool
	}
	for _, tc := range []testCase{
		{name: "same connection and topic", query: key, other: key, want: true},
		{name: "different connection", query: key, other: wsSubscriptionKey{ExactKey: key.ExactKey, connection: other}},
		{name: "nil connection cannot select managed topic", query: wsSubscriptionKey{ExactKey: key.ExactKey}, other: key},
		{name: "different topic", query: key, other: wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: &subscription.Subscription{QualifiedChannel: "orders.*"}}, connection: conn}},
		{name: "nil query key", query: wsSubscriptionKey{}, other: key},
		{name: "nil query subscription", query: wsSubscriptionKey{ExactKey: &subscription.ExactKey{}}, other: key},
		{name: "nil candidate key", query: key, other: wsSubscriptionKey{}},
		{name: "nil candidate subscription", query: key, other: wsSubscriptionKey{ExactKey: &subscription.ExactKey{}}},
		{name: "ordinary key", query: key, other: key.ExactKey},
		{name: "nil candidate", query: key},
		{name: "typed nil candidate", query: key, other: (*wsSubscriptionKey)(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.query.Match(tc.other), "topic lookup should remain scoped to its connection")
		})
	}
	t.Run("regenerated settings retain registration", func(t *testing.T) {
		t.Parallel()
		store := subscription.NewStore()
		registered := sub.Clone()
		registered.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: registered}, connection: conn})
		require.NoError(t, store.Add(registered), "scoped subscription must register")
		fresh := registered.Clone()
		fresh.SetKey(nil)
		adds, removes := store.Diff(subscription.List{fresh})
		assert.Empty(t, adds, "equivalent regenerated settings should not subscribe again")
		assert.Empty(t, removes, "equivalent regenerated settings should not unsubscribe")
		fresh.Levels++
		adds, removes = store.Diff(subscription.List{fresh})
		assert.Len(t, adds, 1, "changed settings should require a new subscription")
		assert.Len(t, removes, 1, "changed settings should retire the previous subscription")
	})
}

func TestTopicKey(t *testing.T) {
	t.Parallel()
	_, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
	key := topicKey(conn, "market.btcusdt.detail")
	assert.Equal(t, "market.btcusdt.detail", key.GetQualifiedChannel(), "topicKey should key the topic")
	assert.True(t, key.Match(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: &subscription.Subscription{QualifiedChannel: "market.btcusdt.detail"}}, connection: conn}), "topicKey should match the topic's subscription on the connection")
}

func TestWebsocketHandleSubscriptionResponse(t *testing.T) {
	t.Parallel()
	for _, protocol := range []string{"public", "spot private", "derivative"} {
		for _, operation := range []string{wsSubOp, wsUnsubOp} {
			for _, rejected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/rejected=%t", protocol, operation, rejected), func(t *testing.T) {
					t.Parallel()
					ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
					channel := "market.btcusdt.detail"
					sub := &subscription.Subscription{Asset: asset.Spot, Channel: subscription.TickerChannel, QualifiedChannel: channel, Pairs: currency.Pairs{btcusdtPair}}
					sub.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: sub}, connection: conn})
					require.NoError(t, ex.Websocket.AddSubscriptions(conn, sub), "pending subscription must register")
					if operation == wsUnsubOp {
						require.NoError(t, sub.SetState(subscription.SubscribedState), "unsubscribe must start with an accepted subscription")
					}
					responses, err := conn.MatchReturnResponses(t.Context(), operation+":"+channel, 1)
					require.NoError(t, err, "acknowledgement waiter must register")
					status, code := "ok", 200
					if rejected {
						status, code = "error", 1000
					}
					var raw string
					switch protocol {
					case "public":
						raw = fmt.Sprintf(`{"id":%q,"status":%q,"code":%d}`, operation+":"+channel, status, code)
					case "spot private":
						raw = fmt.Sprintf(`{"action":%q,"ch":%q,"code":%d}`, operation, channel, code)
					case "derivative":
						raw = fmt.Sprintf(`{"op":%q,"topic":%q,"code":%d}`, operation, channel, code)
					}
					// Process the next push without waiting for the request goroutine or batch to finish.
					require.NoError(t, ex.wsHandleData(t.Context(), conn, []byte(raw)), "acknowledgement must update registration before returning")
					retained := operation == wsSubOp && !rejected || operation == wsUnsubOp && rejected
					if retained {
						assert.Equal(t, subscription.SubscribedState, sub.State(), "accepted subscription should already be active")
					} else {
						assert.Equal(t, subscription.UnsubscribedState, sub.State(), "removed subscription should already be inactive")
					}
					assert.Empty(t, conn.Subscriptions().List(), "routing should not depend on batch connection bookkeeping")
					err = ex.wsHandleData(t.Context(), conn, fixtureFrames(t, "wsPublic.jsonl", channel)[0])
					if retained {
						require.NoError(t, err, "immediate push must resolve its accepted subscription")
						stored, err := ticker.GetTicker(ex.Name, btcusdtPair, asset.Spot)
						require.NoError(t, err, "immediate ticker must reach the shared store")
						assert.Equal(t, 61291.15, stored.Last, "immediate push should retain its price")
					} else {
						require.ErrorIs(t, err, subscription.ErrNotFound, "push for removed subscription must not route")
					}
					assert.Equal(t, []byte(raw), matchedResponse(t, responses), "request waiter should receive the original reply")
				})
			}
		}
	}
}

func TestWebsocketConnect(t *testing.T) {
	t.Parallel()
	t.Run("disabled exchange", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketSpot)
		ex.SetEnabled(false)
		require.ErrorIs(t, ex.wsConnect(t.Context(), conn), websocket.ErrWebsocketNotEnabled, "wsConnect must refuse a disabled exchange")
	})
	t.Run("market data endpoint", func(t *testing.T) {
		t.Parallel()
		ex, venue := newWebsocketTestExchange(t)
		require.NoError(t, ex.SetPairs(currency.Pairs{btcusdtPair}, asset.Spot, true), "SetPairs must not error")
		connectWebsocketTestExchange(t, ex, subscription.List{{Enabled: true, Asset: asset.Spot, Channel: subscription.TickerChannel}})
		_, err := ex.Websocket.GetConnection(exchange.WebsocketSpot)
		require.NoError(t, err, "GetConnection must find the dialled connection")
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			stored, err := ticker.GetTicker(ex.Name, btcusdtPair, asset.Spot)
			if assert.NoError(c, err, "GetTicker should find the subscribed ticker") {
				assert.Positive(c, stored.Last, "the subscribed ticker should be priced")
			}
		}, 30*time.Second, 50*time.Millisecond, "the dialled connection must deliver its subscription's pushes")
		if mockTests {
			// The heartbeat's reply and the subscription race each other to HTX, which can read the reply after
			// streaming the subscription's pushes
			assert.EventuallyWithT(t, func(c *assert.CollectT) {
				assert.ElementsMatch(c, []json.RawMessage{
					json.RawMessage(`{"pong":1795405851619}`),
					json.RawMessage(`{"id":"sub:market.btcusdt.detail","sub":"market.btcusdt.detail"}`),
				}, venue.received(websocketPath(wsSpotURL+wsPublicPath)), "the connection should answer HTX's heartbeat and subscribe")
			}, 30*time.Second, 50*time.Millisecond, "HTX should receive the heartbeat's reply and the subscription")
		}
	})
}

func TestGenerateSubscriptionsForAsset(t *testing.T) {
	t.Parallel()
	for _, scoped := range []bool{false, true} {
		t.Run(fmt.Sprintf("expired deliveries scoped=%t", scoped), func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must succeed")
			// The exchange clock, not the wall clock, decides which contracts have delivered
			h.now = func() time.Time { return time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC) }
			futurePair := currency.NewPair(currency.BTC, currency.NewCode("300104"))
			pairs := currency.Pairs{currency.NewPair(currency.BTC, currency.NewCode("291228")), futurePair}
			require.NoError(t, h.SetPairs(pairs, asset.Futures, false), "delivery pairs must be available")
			require.NoError(t, h.SetPairs(pairs, asset.Futures, true), "delivery pairs must be enabled")
			sub := &subscription.Subscription{Enabled: true, Asset: asset.Futures, Channel: subscription.TickerChannel}
			if scoped {
				sub.Pairs = pairs
			}
			h.Features.Subscriptions = subscription.List{sub}
			subs, err := h.generateSubscriptionsForAsset(asset.Futures, false)
			require.NoError(t, err, "delivery subscriptions must generate")
			require.Len(t, subs, 1, "only the undelivered contract must be subscribed")
			require.Len(t, subs[0].Pairs, 1, "one future pair must remain")
			assert.True(t, subs[0].Pairs[0].Equal(futurePair), "future contract identity should remain intact")
		})
	}
	t.Run("spot", func(t *testing.T) {
		t.Parallel()

		e := new(Exchange)
		require.NoError(t, testexch.Setup(e), "Test instance Setup must not error")
		e.Features.Subscriptions = defaultSubscriptions.Clone()

		e.Websocket.SetCanUseAuthenticatedEndpoints(true)
		subs, err := e.generateSubscriptionsForAsset(asset.Spot, false)
		require.NoError(t, err, "public generateSubscriptionsForAsset must not error")
		privateSubs, err := e.generateSubscriptionsForAsset(asset.Spot, true)
		require.NoError(t, err, "private generateSubscriptionsForAsset must not error")
		subs = append(subs, privateSubs...)
		exp := subscription.List{}
		for _, s := range e.Features.Subscriptions {
			if s.Asset == asset.Empty {
				s := s.Clone() //nolint:govet // Intentional lexical scope shadow
				s.QualifiedChannel = channelName(s)
				exp = append(exp, s)
				continue
			}
			for _, a := range e.GetAssetTypes(true) {
				if s.Asset != asset.All && s.Asset != a {
					continue
				}
				pairs, err := e.GetEnabledPairs(a)
				require.NoErrorf(t, err, "GetEnabledPairs %s must not error", a)
				pairs = common.SortStrings(pairs).Format(currency.PairFormat{Uppercase: false, Delimiter: ""})
				s := s.Clone() //nolint:govet // Intentional lexical scope shadow
				s.Asset = a
				if isWildcardChannel(s) {
					s.Pairs = pairs
					s.QualifiedChannel = channelName(s)
					exp = append(exp, s)
					continue
				}
				for i, p := range pairs {
					s := s.Clone() //nolint:govet // Intentional lexical scope shadow
					s.QualifiedChannel = channelName(s, p)
					switch s.Channel {
					case subscription.OrderbookChannel:
						s.QualifiedChannel += ".step0"
					case subscription.CandlesChannel:
						s.QualifiedChannel += ".1min"
					}
					s.Pairs = pairs[i : i+1]
					exp = append(exp, s)
				}
			}
		}
		testsubs.EqualLists(t, exp, subs)
	})
	for _, monitorShutdown := range []bool{false, true} {
		t.Run(fmt.Sprintf("valid spot survives unsupported funding connection/monitorShutdown=%t", monitorShutdown), func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must not error")
			h.API.AuthenticatedWebsocketSupport = false
			h.Features.Subscriptions = subscription.List{
				{Enabled: true, Asset: asset.Spot, Channel: subscription.TickerChannel, Pairs: currency.Pairs{btcusdtPair}},
				{Enabled: true, Asset: asset.CoinMarginedFutures, Channel: wsFundingRateChannel, Pairs: currency.Pairs{btcusdPair}},
			}
			server := httptest.NewServer(mockws.CurryWsMockUpgrader(t, wsFixture))
			t.Cleanup(server.Close)
			t.Cleanup(func() {
				if err := h.Websocket.Disable(); err != nil {
					assert.ErrorIs(t, err, websocket.ErrAlreadyDisabled, "Disable should not error")
				}
				if err := h.Websocket.Shutdown(); err != nil {
					assert.ErrorIs(t, err, websocket.ErrNotConnected, "Shutdown should not error")
				}
			})
			require.NoError(t, h.Websocket.SetAllConnectionURLs("ws"+strings.TrimPrefix(server.URL, "http")), "SetAllConnectionURLs must not error")
			err := h.Websocket.Connect(t.Context())
			require.ErrorIs(t, err, websocket.ErrSubscriptionPartial, "Connect must report the partial subscription")
			require.ErrorIs(t, err, common.ErrNotYetImplemented, "Connect must report the unsupported funding channel")
			conn, err := h.Websocket.GetConnection(exchange.WebsocketSpot)
			require.NoError(t, err, "valid spot connection must survive")
			assert.NotEmpty(t, conn.Subscriptions().List(), "the valid spot subscription should be held")
			if monitorShutdown {
				require.NoError(t, h.Websocket.Disable(), "manager must stop reconnecting")
				require.Eventually(t, func() bool { return !h.Websocket.IsConnected() }, 5*time.Second, 10*time.Millisecond, "monitor must shut down the disabled manager before cleanup")
			}
		})
	}

	for _, channel := range []string{wsFundingRateChannel, wsFundingRateTopic} {
		t.Run("unsupported "+channel, func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "exchange setup must succeed")
			h.Features.Subscriptions = subscription.List{{Enabled: true, Asset: asset.CoinMarginedFutures, Channel: channel}}
			_, err := h.generateSubscriptionsForAsset(asset.CoinMarginedFutures, false)
			require.ErrorIs(t, err, common.ErrNotYetImplemented, "unsupported funding must report its contract error")
			require.ErrorIs(t, err, websocket.ErrSubscriptionPartial, "unsupported funding must leave other subscriptions usable")
			h.Features.Subscriptions[0].Enabled = false
			subs, err := h.generateSubscriptionsForAsset(asset.CoinMarginedFutures, false)
			require.NoError(t, err, "disabled legacy funding subscription must be preserved safely")
			assert.Empty(t, subs, "a disabled subscription should generate nothing")
		})
	}

	h := new(Exchange)
	require.NoError(t, testexch.Setup(h), "HTX setup must not error")
	h.Features.Subscriptions = defaultFuturesSubscriptions.Clone()
	require.NoError(t, h.SetPairs(currency.Pairs{btcusdPair}, asset.CoinMarginedFutures, true), "enabled pairs must be set")

	subs, err := h.generateSubscriptionsForAsset(asset.CoinMarginedFutures, false)
	require.NoError(t, err, "generateSubscriptionsForAsset must not error")
	require.Len(t, subs, 4, "coin-margined subscriptions must include each public market channel")
	for _, sub := range subs {
		assert.Equal(t, asset.CoinMarginedFutures, sub.Asset, "subscription asset should match")
		assert.False(t, sub.Authenticated, "public futures subscriptions should not require authentication")
		assert.NotEmpty(t, sub.QualifiedChannel, "subscription channel should be expanded")
	}

	h.Websocket.SetCanUseAuthenticatedEndpoints(true)
	for _, sub := range h.Features.Subscriptions {
		if sub.Authenticated {
			sub.Enabled = true
		}
	}
	privateSubs, err := h.generateSubscriptionsForAsset(asset.CoinMarginedFutures, true)
	require.NoError(t, err, "private generateSubscriptionsForAsset must not error")
	require.Len(t, privateSubs, 5, "coin-margined subscriptions must include each private notification channel")
	for _, sub := range privateSubs {
		assert.True(t, sub.Authenticated, "private futures subscriptions should require authentication")
		assert.Contains(t, sub.QualifiedChannel, "*", "private notification channels should use one wildcard subscription")
	}

	h.Features.Subscriptions = defaultFuturesSubscriptions.Clone()
	for _, sub := range h.Features.Subscriptions {
		if sub.Authenticated {
			sub.Enabled = true
		}
	}
	deliveryDate := time.Now().UTC().AddDate(0, 0, 7).Format("060102")
	h.deliveryAliases = map[string]aliasContract{"CW": {expiry: currency.NewCode(deliveryDate)}}
	deliveryPairs := currency.Pairs{currency.NewPairWithDelimiter("BTC", deliveryDate, "-")}
	require.NoError(t, h.SetPairs(deliveryPairs, asset.Futures, false), "available delivery pairs must be set")
	require.NoError(t, h.SetPairs(deliveryPairs, asset.Futures, true), "enabled delivery pairs must be set")
	subs, err = h.generateSubscriptionsForAsset(asset.Futures, false)
	require.NoError(t, err, "delivery generateSubscriptionsForAsset must not error")
	require.Len(t, subs, 4, "delivery subscriptions must include each public market channel")
	for _, sub := range subs {
		assert.Contains(t, sub.QualifiedChannel, "BTC"+deliveryDate, "dated delivery channel should use its immutable contract code")
		require.Len(t, sub.Pairs, 1, "delivery subscription must retain one canonical pair")
		assert.True(t, sub.Pairs[0].Equal(deliveryPairs[0]), "delivery subscription should retain the configured canonical pair")
	}
	h.Features.Subscriptions = subscription.List{{Enabled: true, Asset: asset.Futures, Channel: subscription.TickerChannel, Pairs: deliveryPairs}}
	multipleDeliveryPairs := currency.Pairs{deliveryPairs[0], currency.NewPairWithDelimiter("ETH", deliveryDate, "-")}
	require.NoError(t, h.SetPairs(multipleDeliveryPairs, asset.Futures, false), "multiple delivery pairs must be available")
	require.NoError(t, h.SetPairs(multipleDeliveryPairs, asset.Futures, true), "multiple delivery pairs must be enabled")
	subs, err = h.generateSubscriptionsForAsset(asset.Futures, false)
	require.NoError(t, err, "scoped delivery subscription generation must not error")
	require.Len(t, subs, 1, "scoped delivery subscription must not expand to every enabled contract")
	assert.Equal(t, deliveryPairs, subs[0].Pairs, "scoped delivery subscription should preserve its configured pair")
	beforeRollover := subs[0].QualifiedChannel
	h.deliveryAliases = map[string]aliasContract{"CW": {expiry: currency.NewCode("250905")}}
	subs, err = h.generateSubscriptionsForAsset(asset.Futures, false)
	require.NoError(t, err, "generation after rollover must succeed")
	require.Len(t, subs, 1, "generation after rollover must keep the scoped subscription")
	assert.Equal(t, beforeRollover, subs[0].QualifiedChannel, "dated topic should remain stable across rollover and reconnect generation")
	aliasPair := currency.NewPairWithDelimiter("BTC", "CW", "_")
	require.NoError(t, h.SetPairs(currency.Pairs{multipleDeliveryPairs[0], multipleDeliveryPairs[1], aliasPair}, asset.Futures, false), "alias pairs must be available")
	require.NoError(t, h.SetPairs(currency.Pairs{aliasPair}, asset.Futures, true), "alias pairs must be enabled")
	h.Features.Subscriptions[0].Pairs = currency.Pairs{aliasPair}
	subs, err = h.generateSubscriptionsForAsset(asset.Futures, false)
	require.NoError(t, err, "alias subscription generation must not error")
	require.Len(t, subs, 1, "alias subscription generation must keep the scoped subscription")
	assert.Contains(t, subs[0].QualifiedChannel, "BTC_CW", "alias pairs should retain their moving venue aliases")
	assert.Equal(t, currency.Pairs{aliasPair}, subs[0].Pairs, "alias subscription should keep its configured pair")

	require.NoError(t, h.CurrencyPairs.SetAssetEnabled(asset.Futures, false), "delivery futures must be disabled")
	subs, err = h.generateSubscriptionsForAsset(asset.Futures, false)
	require.NoError(t, err, "disabled delivery subscription generation must not error")
	assert.Empty(t, subs, "disabled delivery futures should not generate subscriptions")
}

func TestIsExpiredDeliveryContract(t *testing.T) {
	t.Parallel()
	delivery := time.Date(2026, time.October, 16, 8, 0, 0, 0, time.UTC)
	type testCase struct {
		name, quote string
		now         time.Time
		expired     bool
	}
	for _, tc := range []testCase{
		{name: "before delivery", quote: "261016", now: delivery.Add(-time.Nanosecond)},
		{name: "at delivery", quote: "261016", now: delivery, expired: true},
		{name: "after delivery", quote: "261016", now: delivery.Add(time.Nanosecond), expired: true},
		{name: "local timezone", quote: "261016", now: delivery.In(time.FixedZone("AEDT", 11*60*60)), expired: true},
		{name: "alias", quote: "CW", now: delivery},
		{name: "invalid date", quote: "261332", now: delivery},
		{name: "non date", quote: "ABCDEF", now: delivery},
		{name: "perpetual", quote: "USD", now: delivery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.expired, isExpiredDeliveryContract(currency.NewPair(currency.BTC, currency.NewCode(tc.quote)), tc.now), "expiry should follow the delivery instant")
		})
	}
}

func TestWebsocketSubscriptionKeyGetQualifiedChannel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		key  wsSubscriptionKey
		want string
	}{
		{name: "nil exact key"},
		{name: "nil subscription", key: wsSubscriptionKey{ExactKey: &subscription.ExactKey{}}},
		{name: "topic", key: wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: &subscription.Subscription{QualifiedChannel: "orders.*"}}}, want: "orders.*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.key.GetQualifiedChannel(), "key should expose only its exact wire topic")
		})
	}
}

func BenchmarkWebsocketSubscriptionKeyLookup(b *testing.B) {
	for _, count := range []int{16, 400, 2660} {
		for _, indexed := range []bool{false, true} {
			b.Run(fmt.Sprintf("subscriptions=%d/indexed=%t", count, indexed), func(b *testing.B) {
				store := subscription.NewStore()
				for i := range count {
					sub := &subscription.Subscription{QualifiedChannel: fmt.Sprintf("market.%d.detail", i)}
					sub.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: sub}})
					require.NoError(b, store.Add(sub), "benchmark subscriptions must register")
				}
				query := wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: &subscription.Subscription{QualifiedChannel: fmt.Sprintf("market.%d.detail", count-1)}}}
				var lookup any = query
				if !indexed {
					lookup = struct{ subscription.MatchableKey }{query}
				}
				for b.Loop() {
					store.Get(lookup)
				}
			})
		}
	}
}

package htx

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
	"github.com/thrasher-corp/gocryptotrader/exchanges/fill"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
	mockws "github.com/thrasher-corp/gocryptotrader/internal/testing/websocket"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// newV5TradeWebsocketTestExchange uses the production registration and authentication flow before testing trade requests.
func newV5TradeWebsocketTestExchange(t *testing.T, handler mockws.WsMockFunc) *Exchange {
	t.Helper()
	var authenticated atomic.Bool
	server := httptest.NewServer(mockws.CurryWsMockUpgrader(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
		tb.Helper()
		operation, _ := jsonparser.GetString(message, "op")
		if operation == wsAuthChannel {
			// Connect can return as soon as the client reads the reply.
			authenticated.Store(true)
			return wsFixture(tb, message, conn)
		}
		assert.True(tb, authenticated.Load(), "trade requests should follow authentication")
		return handler(tb, message, conn)
	}))
	t.Cleanup(server.Close)
	h := new(Exchange)
	require.NoError(t, testexch.Setup(h), "exchange defaults must load")
	cfg := h.Config
	cfg.API.AuthenticatedWebsocketSupport = true
	cfg.API.AuthenticatedSupport = true
	h.SetDefaults()
	require.NoError(t, h.Setup(cfg), "authenticated websocket setup must succeed")
	// Mock requests must not consume the rate budget shared by production instances.
	request.WithLimiter(newRateLimits())(h.Requester)

	h.SetCredentials(&accounts.Credentials{Key: "key", Secret: "secret"})
	h.Features.Subscriptions = nil
	require.NoError(t, h.Websocket.SetAllConnectionURLs("ws"+strings.TrimPrefix(server.URL, "http")), "websocket endpoints must use the mock server")
	t.Cleanup(func() {
		if err := h.Websocket.Disable(); err != nil {
			assert.ErrorIs(t, err, websocket.ErrAlreadyDisabled, "Disable should not error")
		}
		if err := h.Websocket.Shutdown(); err != nil {
			assert.ErrorIs(t, err, websocket.ErrNotConnected, "Shutdown should not error")
		}
	})
	require.NoError(t, h.Websocket.Connect(t.Context()), "trade connection must authenticate and connect")
	require.True(t, authenticated.Load(), "trade connection must authenticate before use")
	return h
}

func TestNewV5TradeWebsocketTestExchange(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
		tb.Helper()
		requests.Add(1)
		return wsFixture(tb, message, conn)
	})
	conn, err := h.Websocket.GetConnection(exchange.WebsocketTrade)
	require.NoError(t, err, "production trade connection must be available")
	subs := conn.Subscriptions().List()
	require.Len(t, subs, 1, "production trade connection must own its logical subscription")
	assert.Equal(t, "trade", subs[0].Channel, "logical subscription should identify the trade connection")
	assert.Equal(t, asset.USDTMarginedFutures, subs[0].Asset, "trade connection should belong to the USDT-margined asset")
	assert.True(t, subs[0].Authenticated, "logical subscription should require authentication")
	assert.Equal(t, subscription.SubscribedState, subs[0].State(), "trade connection should finish production registration")
	assert.Zero(t, requests.Load(), "logical registration should send no subscription request to HTX")
	resp, err := h.WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT"})
	require.NoError(t, err, "authenticated trade connection must complete an order request")
	require.NotNil(t, resp, "order acknowledgement must be returned")
	assert.Equal(t, "1", resp.Acknowledgement.OrderID, "order acknowledgement should decode")
	assert.Equal(t, int32(1), requests.Load(), "order request should use the production trade connection")
}

func TestSendV5TradeRequest(t *testing.T) {
	t.Parallel()
	t.Run("authentication required on connected socket", func(t *testing.T) {
		t.Parallel()
		h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
			tb.Helper()
			assert.Fail(tb, "unauthenticated trade request should not reach the socket")
			return wsFixture(tb, message, conn)
		})
		h.Websocket.SetCanUseAuthenticatedEndpoints(false)
		var response *V5WebsocketOrderResponse
		err := h.sendV5TradeRequest(t.Context(), "place_order", &V5OrderRequest{ContractCode: "BTC-USDT"}, &response)
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "trade request must require authentication even when connected")
		assert.Nil(t, response, "unauthenticated trade request should return no response")
	})
	type testCase struct {
		name        string
		setup       func(*testing.T) *Exchange
		expectedErr bool
		cancel      bool
	}
	for _, tc := range []testCase{
		{
			name: "success",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				return newV5TradeWebsocketTestExchange(t, wsFixture)
			},
		},
		{
			name: "missing connection",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				h := new(Exchange)
				require.NoError(t, testexch.Setup(h), "HTX setup must not error")
				h.Websocket.SetCanUseAuthenticatedEndpoints(true)
				return h
			},
			expectedErr: true,
		},
		{
			name: "cancelled context",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				return newV5TradeWebsocketTestExchange(t, wsFixture)
			},
			expectedErr: true,
			cancel:      true,
		},
		{
			name: "exchange error",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				fixture := func(tb testing.TB, message []byte, conn *gws.Conn) error {
					tb.Helper()
					cid, err := jsonparser.GetString(message, "cid")
					if err != nil {
						return err
					}
					return conn.WriteMessage(gws.TextMessage, []byte(`{"code":400,"message":"invalid request","cid":"`+cid+`"}`))
				}
				return newV5TradeWebsocketTestExchange(t, fixture)
			},
			expectedErr: true,
		},
		{
			name: "send error",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				h := newV5TradeWebsocketTestExchange(t, wsFixture)
				conn, err := h.Websocket.GetConnection(exchange.WebsocketTrade)
				require.NoError(t, err, "trade connection must be available")
				require.NoError(t, conn.Shutdown(), "trade connection must shut down")
				return h
			},
			expectedErr: true,
		},
		{
			name: "decode error",
			setup: func(t *testing.T) *Exchange {
				t.Helper()
				fixture := func(tb testing.TB, message []byte, conn *gws.Conn) error {
					tb.Helper()
					cid, err := jsonparser.GetString(message, "cid")
					if err != nil {
						return err
					}
					return conn.WriteMessage(gws.TextMessage, []byte(`{"code":200,"cid":"`+cid+`","data":[]}`))
				}
				return newV5TradeWebsocketTestExchange(t, fixture)
			},
			expectedErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := tc.setup(t)
			var response *V5WebsocketOrderResponse
			ctx := t.Context()
			if tc.cancel {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			err := h.sendV5TradeRequest(ctx, "place_order", &V5OrderRequest{ContractCode: "BTC-USDT"}, &response)
			if tc.expectedErr {
				require.Error(t, err, "sendV5TradeRequest must return the expected error")
				return
			}
			require.NoError(t, err, "sendV5TradeRequest must not error")
			require.NotNil(t, response, "sendV5TradeRequest response must not be nil")
			assert.Equal(t, "1", response.Acknowledgement.OrderID, "order ID should decode")
		})
	}
}

// lastTradeOperation returns the operation, client ID and data of the last trade operation the mock's trade endpoint
// received
func lastTradeOperation(t *testing.T, venue *websocketVenue) (operation, cid string, data json.RawMessage) {
	t.Helper()
	requests := venue.received(websocketPath(wsUSDTMarginedTradeURL))
	require.NotEmpty(t, requests, "the trade endpoint must receive the operation")
	var req struct {
		Operation string          `json:"op"`
		CID       string          `json:"cid"`
		Data      json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(requests[len(requests)-1], &req), "the operation must be JSON")
	require.NotEmpty(t, req.CID, "the operation must carry a client ID to match its reply with")
	return req.Operation, req.CID, req.Data
}

// documentedRateLimit is the rate limit HTX's documented trade replies carry
var documentedRateLimit = V5WebsocketRateLimit{Limit: 24, Interval: types.DurationMilliseconds(3 * time.Second), Remaining: 19, Reset: types.Time(time.UnixMilli(1772779491561))}

// rejectingTradeTestExchange returns an exchange whose trade connection is authenticated by a local server that answers
// each trade operation with response, as HTX answers an operation it rejects
func rejectingTradeTestExchange(t *testing.T, response string) *Exchange {
	t.Helper()
	return newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
		tb.Helper()
		cid, err := jsonparser.GetString(message, "cid")
		if err != nil {
			return err
		}
		return conn.WriteMessage(gws.TextMessage, []byte(`{"cid":"`+cid+`",`+response+`}`))
	})
}

// rejectedOperation is HTX's rejection of a trade operation as a whole, and rejectedOrder and rejectedOrders its
// rejection of the one order, or each order, an operation acts on
const (
	rejectedOperation = `"code":1001,"message":"invalid request"`
	rejectedOrder     = `"code":200,"data":{"code":1001,"message":"invalid request"}`
	rejectedOrders    = `"code":200,"data":[{"code":1001,"message":"invalid request"}]`
)

func TestWebsocketPlaceV5Order(t *testing.T) {
	t.Parallel()
	t.Run("places an order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			// HTX refuses an order of an invalid side, so this places nothing
			response, err := ex.WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "invalid", Type: "post_only", Price: 1, Volume: 1})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX's refusal must be an API error")
				return
			}
			require.NotNil(t, response, "HTX's refusal must decode")
			assert.NotContains(t, []uint64{0, 200}, response.Acknowledgement.Code, "an invalid side should be refused")
			assert.Empty(t, response.Acknowledgement.OrderID, "an invalid side should never create an order")
			return
		}
		got, err := ex.WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{
			ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "limit", TimeInForce: "gtc",
			ClientOrderID: "2025010000011", Price: 5000, Volume: 1,
		})
		require.NoError(t, err, "WebsocketPlaceV5Order must not error")
		operation, cid, data := lastTradeOperation(t, venue)
		assert.Equal(t, "place_order", operation, "WebsocketPlaceV5Order should place an order")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","side":"buy","type":"limit","client_order_id":"2025010000011","price":"5000","volume":"1","time_in_force":"gtc"}`, string(data), "WebsocketPlaceV5Order should send the order")
		exp := &V5WebsocketOrderResponse{
			Code: 200, Message: "Success",
			CID:             cid,
			Acknowledgement: V5OrderAcknowledgementResponse{OrderID: "1358750089008340992", ClientOrderID: "2025010000011"},
			RateLimit:       documentedRateLimit,
		}
		assert.Equal(t, exp, got, "WebsocketPlaceV5Order should return HTX's acknowledgement")
	})
	t.Run("rejected operation", func(t *testing.T) {
		t.Parallel()
		_, err := rejectingTradeTestExchange(t, rejectedOperation).WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1})
		require.ErrorIs(t, err, errAPIResponse, "WebsocketPlaceV5Order must return HTX's rejection")
	})
	t.Run("rejected order", func(t *testing.T) {
		t.Parallel()
		resp, err := rejectingTradeTestExchange(t, rejectedOrder).WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1})
		require.NoError(t, err, "WebsocketPlaceV5Order must return the order's rejection")
		require.NotNil(t, resp, "WebsocketPlaceV5Order must return the order's rejection")
		assert.Equal(t, V5OrderAcknowledgementResponse{Code: 1001, Message: "invalid request"}, resp.Acknowledgement, "WebsocketPlaceV5Order should return HTX's rejection of the order")
	})
	for _, quoted := range []bool{false, true} {
		t.Run(map[bool]string{false: "object rate limit", true: "string rate limit"}[quoted], func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, payload []byte, conn *gws.Conn) error {
				tb.Helper()
				cid, err := jsonparser.GetString(payload, "cid")
				if err != nil {
					return err
				}
				rate := `{"limit":"24","interval":"3000","remaining":"19","reset":"1772779491561"}`
				if quoted {
					encoded, err := json.Marshal(rate)
					if err != nil {
						return err
					}
					rate = string(encoded)
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"code":200,"message":"Success","cid":"`+cid+`","data":{"order_id":"1"},"rate_limit":`+rate+`}`))
			})
			resp, err := h.WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1})
			require.NoError(t, err, "trade acknowledgement must decode both documented shapes")
			require.NotNil(t, resp, "placed order acknowledgement must remain available")
			assert.Equal(t, documentedRateLimit, resp.RateLimit, "the rate limit should decode from either shape")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.WebsocketPlaceV5Order(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "WebsocketPlaceV5Order must reject nil request")
	})
	t.Run("unauthenticated", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		_, err := ex.WebsocketPlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT"})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketPlaceV5Order must reject unauthenticated requests")
	})
}

func TestWebsocketPlaceV5BatchOrders(t *testing.T) {
	t.Parallel()
	t.Run("places orders", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			// HTX refuses an order of an invalid side, so this places nothing
			response, err := ex.WebsocketPlaceV5BatchOrders(t.Context(), []*V5OrderRequest{{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "invalid", Type: "post_only", Price: 1, Volume: 1}})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX's refusal must be an API error")
				return
			}
			require.NotNil(t, response, "HTX's refusal must decode")
			require.Len(t, response.Acknowledgements, 1, "the order must have its refusal")
			assert.NotContains(t, []uint64{0, 200}, response.Acknowledgements[0].Code, "an invalid side should be refused")
			assert.Empty(t, response.Acknowledgements[0].OrderID, "an invalid side should never create an order")
			return
		}
		req := &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "limit", TimeInForce: "gtc", Price: 5000, Volume: 1}
		got, err := ex.WebsocketPlaceV5BatchOrders(t.Context(), []*V5OrderRequest{req, req})
		require.NoError(t, err, "WebsocketPlaceV5BatchOrders must not error")
		operation, cid, data := lastTradeOperation(t, venue)
		assert.Equal(t, "place_batch_orders", operation, "WebsocketPlaceV5BatchOrders should place a batch of orders")
		sent := `{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","side":"buy","type":"limit","price":"5000","volume":"1","time_in_force":"gtc"}`
		assert.JSONEq(t, `[`+sent+`,`+sent+`]`, string(data), "WebsocketPlaceV5BatchOrders should send each order")
		exp := &V5WebsocketBatchOrderResponse{
			Code: 200, Message: "Success",
			CID: cid,
			Acknowledgements: []V5OrderAcknowledgementResponse{
				{Code: 200, Message: "Success", OrderID: "1358936204495511552", ClientOrderID: "1358936204495511552"},
				{Code: 200, Message: "Success", OrderID: "1358936204537454592", ClientOrderID: "1358936204537454592"},
			},
			RateLimit: documentedRateLimit,
		}
		assert.Equal(t, exp, got, "WebsocketPlaceV5BatchOrders should return HTX's acknowledgements")
	})
	t.Run("rejected operation", func(t *testing.T) {
		t.Parallel()
		_, err := rejectingTradeTestExchange(t, rejectedOperation).WebsocketPlaceV5BatchOrders(t.Context(), []*V5OrderRequest{{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1}})
		require.ErrorIs(t, err, errAPIResponse, "WebsocketPlaceV5BatchOrders must return HTX's rejection")
	})
	t.Run("rejected order", func(t *testing.T) {
		t.Parallel()
		resp, err := rejectingTradeTestExchange(t, rejectedOrders).WebsocketPlaceV5BatchOrders(t.Context(), []*V5OrderRequest{{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1}})
		require.NoError(t, err, "WebsocketPlaceV5BatchOrders must return each order's rejection")
		require.NotNil(t, resp, "WebsocketPlaceV5BatchOrders must return each order's rejection")
		assert.Equal(t, []V5OrderAcknowledgementResponse{{Code: 1001, Message: "invalid request"}}, resp.Acknowledgements, "WebsocketPlaceV5BatchOrders should return HTX's rejection of each order")
	})
	t.Run("empty batch", func(t *testing.T) {
		t.Parallel()
		_, err := e.WebsocketPlaceV5BatchOrders(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrEmptyParams, "WebsocketPlaceV5BatchOrders must reject empty request")
	})
	t.Run("unauthenticated", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		_, err := ex.WebsocketPlaceV5BatchOrders(t.Context(), []*V5OrderRequest{{ContractCode: "BTC-USDT"}})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketPlaceV5BatchOrders must reject unauthenticated requests")
	})
}

func TestWebsocketCancelV5Order(t *testing.T) {
	t.Parallel()
	t.Run("cancels an order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			// HTX refuses to cancel an order it does not know
			response, err := ex.WebsocketCancelV5Order(t.Context(), &V5CancelOrderRequest{ContractCode: "BTC-USDT", OrderID: "9223372036854775807"})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX's refusal must be an API error")
				return
			}
			require.NotNil(t, response, "HTX's refusal must decode")
			assert.NotContains(t, []uint64{0, 200}, response.Acknowledgement.Code, "an unknown order should be refused")
			return
		}
		got, err := ex.WebsocketCancelV5Order(t.Context(), &V5CancelOrderRequest{ContractCode: "BTC-USDT", OrderID: "1358944503420903424", ClientOrderID: "1358944503420903424"})
		require.NoError(t, err, "WebsocketCancelV5Order must not error")
		operation, cid, data := lastTradeOperation(t, venue)
		assert.Equal(t, "cancel_order", operation, "WebsocketCancelV5Order should cancel an order")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","order_id":"1358944503420903424","client_order_id":"1358944503420903424"}`, string(data), "WebsocketCancelV5Order should send the order's IDs")
		exp := &V5WebsocketOrderResponse{
			Code: 200, Message: "Success",
			CID:             cid,
			Acknowledgement: V5OrderAcknowledgementResponse{OrderID: "1358944503420903424", ClientOrderID: "1358944503420903424"},
			RateLimit:       documentedRateLimit,
		}
		assert.Equal(t, exp, got, "WebsocketCancelV5Order should return HTX's acknowledgement")
	})
	t.Run("rejected operation", func(t *testing.T) {
		t.Parallel()
		_, err := rejectingTradeTestExchange(t, rejectedOperation).WebsocketCancelV5Order(t.Context(), &V5CancelOrderRequest{ContractCode: "BTC-USDT", OrderID: "1"})
		require.ErrorIs(t, err, errAPIResponse, "WebsocketCancelV5Order must return HTX's rejection")
	})
	t.Run("rejected order", func(t *testing.T) {
		t.Parallel()
		resp, err := rejectingTradeTestExchange(t, rejectedOrder).WebsocketCancelV5Order(t.Context(), &V5CancelOrderRequest{ContractCode: "BTC-USDT", OrderID: "1"})
		require.NoError(t, err, "WebsocketCancelV5Order must return the order's rejection")
		require.NotNil(t, resp, "WebsocketCancelV5Order must return the order's rejection")
		assert.Equal(t, V5OrderAcknowledgementResponse{Code: 1001, Message: "invalid request"}, resp.Acknowledgement, "WebsocketCancelV5Order should return HTX's rejection of the order")
	})
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.WebsocketCancelV5Order(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "WebsocketCancelV5Order must reject nil request")
	})
	t.Run("unauthenticated", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		_, err := ex.WebsocketCancelV5Order(t.Context(), &V5CancelOrderRequest{ContractCode: "BTC-USDT", OrderID: "1"})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketCancelV5Order must reject unauthenticated requests")
	})
}

func TestWebsocketCancelV5BatchOrders(t *testing.T) {
	t.Parallel()
	t.Run("cancels orders", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			// HTX refuses to cancel an order it does not know
			response, err := ex.WebsocketCancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"9223372036854775807"}})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX's refusal must be an API error")
				return
			}
			require.NotNil(t, response, "HTX's refusal must decode")
			require.Len(t, response.Acknowledgements, 1, "the order must have its refusal")
			assert.NotContains(t, []uint64{0, 200}, response.Acknowledgements[0].Code, "an unknown order should be refused")
			return
		}
		got, err := ex.WebsocketCancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1358944125296009216", "1358944503467040768"}})
		require.NoError(t, err, "WebsocketCancelV5BatchOrders must not error")
		operation, cid, data := lastTradeOperation(t, venue)
		assert.Equal(t, "cancel_batch_orders", operation, "WebsocketCancelV5BatchOrders should cancel a batch of orders")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","order_id":["1358944125296009216","1358944503467040768"]}`, string(data), "WebsocketCancelV5BatchOrders should send the orders' IDs")
		exp := &V5WebsocketBatchOrderResponse{
			Code: 200, Message: "Success",
			CID: cid,
			Acknowledgements: []V5OrderAcknowledgementResponse{
				{Code: 200, Message: "Success", OrderID: "1358944125296009216", ClientOrderID: "1358944125296009216"},
				{Code: 200, Message: "Success", OrderID: "1358944503467040768", ClientOrderID: "1358944503467040768"},
			},
			RateLimit: documentedRateLimit,
		}
		assert.Equal(t, exp, got, "WebsocketCancelV5BatchOrders should return HTX's acknowledgements")
	})
	t.Run("rejected operation", func(t *testing.T) {
		t.Parallel()
		_, err := rejectingTradeTestExchange(t, rejectedOperation).WebsocketCancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}})
		require.ErrorIs(t, err, errAPIResponse, "WebsocketCancelV5BatchOrders must return HTX's rejection")
	})
	t.Run("rejected order", func(t *testing.T) {
		t.Parallel()
		resp, err := rejectingTradeTestExchange(t, rejectedOrders).WebsocketCancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}})
		require.NoError(t, err, "WebsocketCancelV5BatchOrders must return each order's rejection")
		require.NotNil(t, resp, "WebsocketCancelV5BatchOrders must return each order's rejection")
		assert.Equal(t, []V5OrderAcknowledgementResponse{{Code: 1001, Message: "invalid request"}}, resp.Acknowledgements, "WebsocketCancelV5BatchOrders should return HTX's rejection of each order")
	})
	eleven := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
	for _, tc := range []struct {
		name    string
		request *V5CancelBatchOrdersRequest
		wantErr error
	}{
		{name: "nil request", wantErr: common.ErrNilPointer},
		{name: "mixed identifiers", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}, ClientOrderIDs: []string{"2"}}, wantErr: errMixedOrderIdentifiers},
		{name: "no identifiers", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT"}, wantErr: order.ErrOrderIDNotSet},
		{name: "order eleven IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: eleven}, wantErr: errCancelOrderLimitExceeded},
		{name: "order single empty ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{""}}, wantErr: order.ErrOrderIDNotSet},
		{name: "order empty first ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"", "2", "3"}}, wantErr: order.ErrOrderIDNotSet},
		{name: "order empty middle ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1", "", "3"}}, wantErr: order.ErrOrderIDNotSet},
		{name: "order empty last ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1", "2", ""}}, wantErr: order.ErrOrderIDNotSet},
		{name: "client order eleven IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: eleven}, wantErr: errCancelOrderLimitExceeded},
		{name: "client order single empty ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{""}}, wantErr: order.ErrOrderIDNotSet},
		{name: "client order empty first ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{"", "2", "3"}}, wantErr: order.ErrOrderIDNotSet},
		{name: "client order empty middle ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{"1", "", "3"}}, wantErr: order.ErrOrderIDNotSet},
		{name: "client order empty last ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{"1", "2", ""}}, wantErr: order.ErrOrderIDNotSet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.WebsocketCancelV5BatchOrders(t.Context(), tc.request)
			require.ErrorIs(t, err, tc.wantErr, "an invalid batch must return its validation error")
		})
	}
	for _, tc := range []struct {
		name    string
		request *V5CancelBatchOrdersRequest
	}{
		{name: "order one ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: eleven[:1]}},
		{name: "order ten IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: eleven[:10]}},
		{name: "client order one ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: eleven[:1]}},
		{name: "client order ten IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: eleven[:10]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var sent atomic.Int32
			h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, msg []byte, conn *gws.Conn) error {
				tb.Helper()
				if operation, _ := jsonparser.GetString(msg, "op"); operation == "cancel_batch_orders" {
					sent.Add(1)
				}
				return wsFixture(tb, msg, conn)
			})
			_, err := h.WebsocketCancelV5BatchOrders(t.Context(), tc.request)
			require.NoError(t, err, "a batch within HTX's limit must be sent")
			assert.Equal(t, int32(1), sent.Load(), "a batch within HTX's limit should be sent in one request")
		})
	}
	t.Run("unauthenticated", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		_, err := ex.WebsocketCancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketCancelV5BatchOrders must reject unauthenticated requests")
	})
}

func TestWebsocketCancelAllV5Orders(t *testing.T) {
	t.Parallel()
	t.Run("cancels orders", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			// HTX refuses to cancel orders of a contract it does not list
			response, err := ex.WebsocketCancelAllV5Orders(t.Context(), &V5CancelAllOrdersRequest{ContractCode: "INVALID-USDT", Side: "buy", PositionSide: "long"})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX's refusal must be an API error")
				return
			}
			require.NotNil(t, response, "HTX's refusal must decode")
			for _, ack := range response.Acknowledgements {
				assert.NotContains(t, []uint64{0, 200}, ack.Code, "an unlisted contract should be refused")
			}
			return
		}
		got, err := ex.WebsocketCancelAllV5Orders(t.Context(), &V5CancelAllOrdersRequest{ContractCode: "BTC-USDT", Side: "buy", PositionSide: "long"})
		require.NoError(t, err, "WebsocketCancelAllV5Orders must not error")
		operation, cid, data := lastTradeOperation(t, venue)
		assert.Equal(t, "cancel_all_orders", operation, "WebsocketCancelAllV5Orders should cancel every matching order")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","side":"buy","position_side":"long"}`, string(data), "WebsocketCancelAllV5Orders should send the orders to cancel")
		exp := &V5WebsocketBatchOrderResponse{
			Code: 200, Message: "Success",
			CID: cid,
			Acknowledgements: []V5OrderAcknowledgementResponse{
				{Code: 200, Message: "Success", OrderID: "1358942728592777216", ClientOrderID: "1358942728592777216"},
				{Code: 200, Message: "Success", OrderID: "1358944125191151616", ClientOrderID: "1358944125191151616"},
			},
			RateLimit: documentedRateLimit,
		}
		assert.Equal(t, exp, got, "WebsocketCancelAllV5Orders should return HTX's acknowledgements")
	})
	t.Run("rejected operation", func(t *testing.T) {
		t.Parallel()
		_, err := rejectingTradeTestExchange(t, rejectedOperation).WebsocketCancelAllV5Orders(t.Context(), &V5CancelAllOrdersRequest{ContractCode: "BTC-USDT"})
		require.ErrorIs(t, err, errAPIResponse, "WebsocketCancelAllV5Orders must return HTX's rejection")
	})
	t.Run("rejected order", func(t *testing.T) {
		t.Parallel()
		resp, err := rejectingTradeTestExchange(t, rejectedOrders).WebsocketCancelAllV5Orders(t.Context(), &V5CancelAllOrdersRequest{ContractCode: "BTC-USDT"})
		require.NoError(t, err, "WebsocketCancelAllV5Orders must return each order's rejection")
		require.NotNil(t, resp, "WebsocketCancelAllV5Orders must return each order's rejection")
		assert.Equal(t, []V5OrderAcknowledgementResponse{{Code: 1001, Message: "invalid request"}}, resp.Acknowledgements, "WebsocketCancelAllV5Orders should return HTX's rejection of each order")
	})
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.WebsocketCancelAllV5Orders(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "WebsocketCancelAllV5Orders must reject nil request")
	})
	t.Run("unauthenticated", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		_, err := ex.WebsocketCancelAllV5Orders(t.Context(), &V5CancelAllOrdersRequest{ContractCode: "BTC-USDT"})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketCancelAllV5Orders must reject unauthenticated requests")
	})
}

func TestSendV5WebsocketOrderUpdate(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		data := &V5WebsocketOrder{
			Side:              "buy",
			PositionSide:      "long",
			Type:              orderPriceTypePostOnly,
			OrderID:           "1",
			ClientOrderID:     "2",
			MarginMode:        "cross",
			Price:             100,
			Volume:            2,
			LeverageRate:      5,
			State:             "filled",
			ReduceOnly:        true,
			TimeInForce:       "rpi",
			TradeAveragePrice: 100,
			TradeVolume:       1,
			TradeTurnover:     100,
			FeeCurrency:       "HTX",
			Fee:               0.1,
			CreatedTime:       types.Time(time.UnixMilli(1000)),
			UpdatedTime:       types.Time(time.UnixMilli(2000)),
		}
		require.NoError(t, ex.sendV5WSOrderUpdate(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures}, "BTC-USDT", data), "sendV5WSOrderUpdate must convert and send the update")
		exp := []any{
			&order.Detail{
				TimeInForce:          order.PostOnly,
				ReduceOnly:           true,
				Leverage:             5,
				Price:                100,
				Amount:               2,
				AverageExecutedPrice: 100,
				ExecutedAmount:       1,
				RemainingAmount:      1,
				Cost:                 100,
				CostAsset:            currency.USDT,
				Fee:                  -0.1,
				FeeAsset:             currency.USDT,
				Exchange:             ex.Name,
				OrderID:              "1",
				ClientOrderID:        "2",
				Type:                 order.Limit,
				Side:                 order.Buy,
				Status:               order.Filled,
				AssetType:            asset.USDTMarginedFutures,
				Date:                 time.Unix(1, 0),
				LastUpdated:          time.Unix(2, 0),
				Pair:                 btcusdtPair,
				MarginType:           margin.Multi,
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "sendV5WSOrderUpdate should relay the order, its fee in USDT whatever HTX charged it in")
	})
	t.Run("invalid order", func(t *testing.T) {
		t.Parallel()
		err := e.sendV5WSOrderUpdate(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures}, "BTC-USDT", &V5WebsocketOrder{Side: "invalid"})
		require.Error(t, err, "sendV5WSOrderUpdate must reject an invalid order")
	})
}

func TestWebsocketHandleUSDTMarginedPrivateMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		channel, topic string
	}{
		{channel: subscription.MyOrdersChannel, topic: "orders"},
		{channel: wsTradeUpdatesChannel, topic: "trade"},
		{channel: wsExecutionDetailsChannel, topic: "trade_detail"},
		{channel: wsPositionsChannel, topic: "positions"},
		{channel: subscription.MyAccountChannel, topic: "account"},
		{channel: subscription.MyTradesChannel, topic: "match_orders"},
		{channel: wsTriggerOrdersChannel, topic: "algo_orders"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			t.Parallel()
			ex, errs := handleNotificationFrames(t, exchange.WebsocketUSDTMarginedPrivate, asset.USDTMarginedFutures, tc.channel, fixtureFrames(t, "wsUSDTMarginedPrivate.jsonl", tc.topic)...)
			require.Empty(t, errs, "the documented notification must be handled without error")
			assert.Equal(t, expectedUSDTMarginedNotifications(ex.Name)[tc.channel], relayedPayloads(ex), "wsHandleUSDTMarginedPrivateMessage should relay the notification")
			if tc.channel == subscription.MyAccountChannel {
				assert.Equal(t, accounts.Balance{
					Currency: currency.USDT,
					Total:    114.04054123314609,
					Free:     114.04054123314609,
				}, storedBalance(t, ex, "", asset.USDTMarginedFutures, currency.USDT), "wsHandleUSDTMarginedPrivateMessage should store the balance")
			}
		})
	}
	t.Run("later fill of an order", func(t *testing.T) {
		t.Parallel()
		// HTX's documented match as a maker's second fill, of one contract, leaving one of three unfilled
		frame := `{"op":"notify","topic":"match_orders","contract_code":"BTC-USDT","ts":1755076981482,"uid":"121993903","data":[{"side":"buy","type":"limit","price":"3100","volume":"3","state":"partially_filled","id":"100000034600800-1405240240295698432-2","contract_code":"BTC-USDT","contract_type":"swap","order_id":"1405240240295698432","position_side":"long","price_match":null,"client_order_id":"1405240240295698432","margin_mode":"cross","lever_rate":"","order_source":"web","reduce_only":false,"time_in_force":"gtc","cancel_reason":null,"trade_id":"4468","trade_volume":"1","total_trade_volume":"2","trade_price":"3090","trade_turnover":"3.09","role":"maker","created_time":"1755076981387","match_time":"1755076981458","self_match_prevent":"cancel_both","amend_origin_volume":"","amend_source":"","amend_result":"","in_time":"1755076981493"}]}`
		ex, errs := handleNotificationFrames(t, exchange.WebsocketUSDTMarginedPrivate, asset.USDTMarginedFutures, subscription.MyTradesChannel, []byte(frame))
		require.Empty(t, errs, "the match must be handled without error")
		exp := []any{
			&order.Detail{
				TimeInForce:     order.GoodTillCancel,
				Price:           3100,
				Amount:          3,
				ExecutedAmount:  2,
				RemainingAmount: 1,
				CostAsset:       currency.USDT,
				FeeAsset:        currency.USDT,
				Exchange:        ex.Name,
				OrderID:         "1405240240295698432",
				ClientOrderID:   "1405240240295698432",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.PartiallyFilled,
				AssetType:       asset.USDTMarginedFutures,
				Date:            time.UnixMilli(1755076981387),
				LastUpdated:     time.UnixMilli(1755076981458),
				Pair:            btcusdtPair,
				MarginType:      margin.Multi,
				Trades: []order.TradeHistory{
					{
						Price:     3090,
						Amount:    1,
						Exchange:  ex.Name,
						TID:       "4468",
						Type:      order.Limit,
						Side:      order.Buy,
						Timestamp: time.UnixMilli(1755076981458),
						IsMaker:   true,
						Total:     3.09,
					},
				},
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "wsHandleUSDTMarginedPrivateMessage should relay the match without taking its price and turnover for the whole order's")
	})
	t.Run("unsupported channel", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleUSDTMarginedPrivateMessage(t.Context(), &subscription.Subscription{Channel: "unsupported"}, []byte(`{}`))
		require.ErrorIs(t, err, common.ErrNotYetImplemented, "unknown private USDT-margined channels must be rejected")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		for _, channel := range []string{subscription.MyOrdersChannel, wsTradeUpdatesChannel, wsExecutionDetailsChannel, wsPositionsChannel, subscription.MyAccountChannel, subscription.MyTradesChannel, wsTriggerOrdersChannel} {
			assert.Errorf(t, e.wsHandleUSDTMarginedPrivateMessage(t.Context(), &subscription.Subscription{Channel: channel}, []byte(`{`)), "malformed %s notifications should be rejected", channel)
		}
	})
	t.Run("nil subscription", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.wsHandleUSDTMarginedPrivateMessage(t.Context(), nil, []byte(`{}`)), common.ErrNilPointer, "nil private USDT-margined subscriptions must be rejected")
	})
}

// expectedUSDTMarginedNotifications returns what an exchange relays from HTX's documented USDT-margined notifications,
// by channel
func expectedUSDTMarginedNotifications(exchangeName string) map[string][]any {
	return map[string][]any{
		subscription.MyOrdersChannel: {
			&order.Detail{
				TimeInForce:     order.GoodTillCancel,
				ReduceOnly:      true,
				Leverage:        30,
				Price:           0.0000124,
				Amount:          2,
				RemainingAmount: 2,
				CostAsset:       currency.USDT,
				FeeAsset:        currency.USDT,
				Exchange:        exchangeName,
				OrderID:         "1381668675223068672",
				ClientOrderID:   "1381668675223068672",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.New,
				AssetType:       asset.USDTMarginedFutures,
				Date:            time.UnixMilli(1749457082341),
				LastUpdated:     time.UnixMilli(1749457082341),
				Pair:            currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
				MarginType:      margin.Multi,
			},
		},
		wsTradeUpdatesChannel: {
			[]fill.Data{
				{
					ID:            "100005308993680-1381717672952373248-1",
					Timestamp:     time.UnixMilli(1749468764315),
					Exchange:      exchangeName,
					AssetType:     asset.USDTMarginedFutures,
					CurrencyPair:  currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
					Side:          order.Sell,
					OrderID:       "1381717672952373248",
					ClientOrderID: "111111222267",
					TradeID:       "100005308993680",
					Price:         0.000012686,
					Amount:        1,
				},
			},
		},
		wsExecutionDetailsChannel: {
			[]fill.Data{
				{
					ID:            "100007462361061-1524084047343882240-1",
					Timestamp:     time.UnixMilli(1783411553040),
					Exchange:      exchangeName,
					AssetType:     asset.USDTMarginedFutures,
					CurrencyPair:  currency.NewPairWithDelimiter("TRX", "USDT", "-"),
					Side:          order.Buy,
					OrderID:       "1524084047343882240",
					ClientOrderID: "1524084047343882240",
					TradeID:       "7183748",
					Price:         0.329727,
					Amount:        1,
				},
			},
		},
		wsPositionsChannel: {
			&V5WebsocketPositionUpdate{
				Event:        "snapshot",
				Operation:    "notify",
				Topic:        "positions",
				ContractCode: "DOGE-USDT",
				Timestamp:    types.Time(time.UnixMilli(1783421319399)),
				UID:          "562637220",
				Positions: []V5WebsocketPosition{
					{
						ContractCode:      "DOGE-USDT",
						Symbol:            currency.DOGE,
						PositionMode:      "dual_side",
						PositionSide:      "long",
						Direction:         "buy",
						MarginMode:        "cross",
						OpenAveragePrice:  types.Number(0.074821),
						Volume:            types.Number(1),
						Available:         types.Number(1),
						Fee:               types.Number(0.00448926),
						LeverageRate:      types.Number(1),
						ADLRiskPercent:    5,
						LiquidationPrice:  types.Number(-0.07140053305983539),
						InitialMargin:     types.Number(7.4806),
						MaintenanceMargin: types.Number(0.04937196),
						Margin:            types.Number(7.4806),
						ProfitUnreal:      types.Number(-0.0015),
						ProfitRate:        types.Number(-0.0002),
						MarginRate:        types.Number(0.0033),
						State:             "normal",
						LastPrice:         types.Number(0.074807),
						MarkPrice:         types.Number(0.074806),
						ContractType:      "swap",
						TotalTradeFee:     types.Number(0.00448926),
						BreakEvenPrice:    types.Number(0.0749107852),
						CreatedTime:       types.Time(time.UnixMilli(1783421181489)),
						UpdatedTime:       types.Time(time.UnixMilli(1783421181489)),
						Version:           11,
					},
				},
			},
		},
		subscription.MyAccountChannel: {
			[]accounts.Change{
				{
					AssetType: asset.USDTMarginedFutures,
					Balance: accounts.Balance{
						Currency:  currency.USDT,
						Total:     114.04054123314609,
						Free:      114.04054123314609,
						UpdatedAt: time.UnixMilli(1767856163969),
					},
				},
			},
		},
		subscription.MyTradesChannel: {
			&order.Detail{
				TimeInForce:          order.GoodTillCancel,
				Price:                3100,
				Amount:               3,
				AverageExecutedPrice: 3100,
				ExecutedAmount:       3,
				Cost:                 9.3,
				CostAsset:            currency.USDT,
				FeeAsset:             currency.USDT,
				Exchange:             exchangeName,
				OrderID:              "1405240240295698432",
				ClientOrderID:        "1405240240295698432",
				Type:                 order.Limit,
				Side:                 order.Buy,
				Status:               order.Filled,
				AssetType:            asset.USDTMarginedFutures,
				Date:                 time.UnixMilli(1755076981387),
				LastUpdated:          time.UnixMilli(1755076981448),
				Pair:                 btcusdtPair,
				MarginType:           margin.Multi,
				Trades: []order.TradeHistory{
					{
						Price:     3100,
						Amount:    3,
						Exchange:  exchangeName,
						TID:       "4467",
						Type:      order.Limit,
						Side:      order.Buy,
						Timestamp: time.UnixMilli(1755076981448),
						Total:     9.3,
					},
				},
			},
		},
		wsTriggerOrdersChannel: {
			&V5WebsocketAlgoOrderUpdate{
				Operation:    "notify",
				Topic:        "algo_orders",
				ContractCode: "ETH-USDT",
				Timestamp:    types.Time(time.UnixMilli(1767600751568)),
				UID:          "413618269",
				Orders: []V5AlgoOrderResponse{
					{
						AlgoID:         "1457768739645739008",
						ContractCode:   "ETH-USDT",
						Volume:         types.Number(1),
						Type:           "trailing_stop",
						State:          "active",
						PositionSide:   "long",
						MarginMode:     "isolated",
						Side:           "sell",
						ActivePrice:    types.Number(100500),
						OrderPriceType: "optimal_5",
						CallbackRate:   types.Number(0.05),
						ReduceOnly:     true,
						ActualVolume:   types.Number(1),
						CreatedTime:    types.Time(time.UnixMilli(1767600751565)),
						OrderSource:    "api",
					},
				},
			},
		},
	}
}

func TestSendV5WebsocketExecutionUpdates(t *testing.T) {
	t.Parallel()
	t.Run("exact IDs and multiple fills", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		var data []V5WebsocketExecution
		require.NoError(t, json.Unmarshal([]byte(`[{"contract_code":"BTC-USDT","side":"buy","order_id":1381717672952373249,"trade_id":"100005308993681","id":"first","trade_volume":"1","trade_price":"100","updated_time":1749468764315},{"direction":"sell","order_id":"1381717672952373251","trade_id":100005308993682,"id":"second","trade_volume":"2","trade_price":"101","created_time":"1749468764316"}]`), &data), "execution array must decode")
		require.NoError(t, ex.sendV5WSExecutionUpdates(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures}, "BTC-USDT", data), "execution conversion must succeed")
		exp := []any{
			[]fill.Data{
				{
					ID:           "first",
					Timestamp:    time.UnixMilli(1749468764315),
					Exchange:     ex.Name,
					AssetType:    asset.USDTMarginedFutures,
					CurrencyPair: btcusdtPair,
					Side:         order.Buy,
					OrderID:      "1381717672952373249",
					TradeID:      "100005308993681",
					Price:        100,
					Amount:       1,
				},
				{
					ID:           "second",
					Timestamp:    time.UnixMilli(1749468764316),
					Exchange:     ex.Name,
					AssetType:    asset.USDTMarginedFutures,
					CurrencyPair: btcusdtPair,
					Side:         order.Sell,
					OrderID:      "1381717672952373251",
					TradeID:      "100005308993682",
					Price:        101,
					Amount:       2,
				},
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "sendV5WSExecutionUpdates should relay every fill, its IDs exact, falling back to the envelope's contract and the creation time")
	})
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketUSDTMarginedPrivate)
		require.NoError(t, ex.sendV5WSExecutionUpdates(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures}, "BTC-USDT", nil), "sendV5WSExecutionUpdates must not error for no fills")
		assert.Empty(t, relayedPayloads(ex), "sendV5WSExecutionUpdates should relay nothing for no fills")
	})
	for _, tc := range []struct{ name, raw string }{
		{name: "invalid side", raw: `[{"contract_code":"BTC-USDT","side":"invalid"}]`},
		{name: "invalid symbol", raw: `[{"contract_code":"-","side":"buy"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var data []V5WebsocketExecution
			require.NoError(t, json.Unmarshal([]byte(tc.raw), &data), "execution array must decode")
			require.Error(t, e.sendV5WSExecutionUpdates(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures}, "BTC-USDT", data), "an invalid fill must be refused")
		})
	}
}

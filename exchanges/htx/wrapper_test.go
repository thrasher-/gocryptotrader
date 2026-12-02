package htx

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/buger/jsonparser"
	gws "github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/config"
	"github.com/thrasher-corp/gocryptotrader/core"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/order/limits"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/currencystate"
	"github.com/thrasher-corp/gocryptotrader/exchanges/deposit"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fundingrate"
	"github.com/thrasher-corp/gocryptotrader/exchanges/futures"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
	mockws "github.com/thrasher-corp/gocryptotrader/internal/testing/websocket"
	"github.com/thrasher-corp/gocryptotrader/portfolio/withdraw"
	"github.com/thrasher-corp/gocryptotrader/types/decimal"
)

// mockNow is the time the mock tests' exchanges read as now: after HTX sent the replies the mock recordings hold, and
// before the next funding time and delivery those replies show, so the recorded times keep the sides of now they had
var mockNow = time.Date(2026, time.November, 23, 7, 55, 0, 0, time.UTC)

// newReplyServerExchange returns a test server exchange whose test server, expecting only method requests for path,
// answers each with reply once check, when given, has inspected the request
func newReplyServerExchange(t *testing.T, method, path, reply string, check func(*http.Request)) *Exchange {
	t.Helper()
	return newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, method, r.Method, "the test server should receive the expected method")
		assert.Equal(t, path, r.URL.Path, "the test server should receive the expected path")
		if check != nil {
			check(r)
		}
		_, err := w.Write([]byte(reply))
		assert.NoError(t, err, "Write should not error")
	}))
}

func TestNewReplyServerExchange(t *testing.T) {
	t.Parallel()
	var checked atomic.Bool
	ex := newReplyServerExchange(t, http.MethodGet, "/v5/account/asset_mode", `{"code":200,"data":{"asset_mode":1}}`, func(r *http.Request) {
		checked.Store(true)
		assert.NotEmpty(t, r.URL.Query().Get("Signature"), "the request should be signed")
	})
	result, err := ex.GetV5AssetMode(t.Context())
	require.NoError(t, err, "GetV5AssetMode must not error against the test server")
	assert.Equal(t, &V5AssetModeResponse{AssetMode: 1}, result, "the test server should send its reply")
	assert.True(t, checked.Load(), "the test server should inspect the request")
}

// positionModeReply returns HTX's reply to a read of the position mode of an account in mode
func positionModeReply(mode string) string {
	return `{"code":200,"data":{"position_mode":"` + mode + `"}}`
}

// newPositionModeServerExchange returns a test server exchange whose test server answers position mode reads as HTX
// does for an account in mode, counting them in reads, and every other request, which must be a method request for
// path, with reply once check, when given, has inspected it
func newPositionModeServerExchange(t *testing.T, mode, method, path, reply string, check func(*http.Request)) (ex *Exchange, reads *atomic.Int64) {
	t.Helper()
	reads = new(atomic.Int64)
	ex = newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := reply
		if r.URL.Path == "/v5/position/mode" {
			assert.Equal(t, http.MethodGet, r.Method, "the position mode should only be read")
			reads.Add(1)
			body = positionModeReply(mode)
		} else {
			assert.Equal(t, method, r.Method, "the test server should receive the expected method")
			assert.Equal(t, path, r.URL.Path, "the test server should receive the expected path")
			if check != nil {
				check(r)
			}
		}
		_, err := w.Write([]byte(body))
		assert.NoError(t, err, "Write should not error")
	}))
	return ex, reads
}

func TestNewPositionModeServerExchange(t *testing.T) {
	t.Parallel()
	var checked atomic.Bool
	ex, reads := newPositionModeServerExchange(t, "dual_side", http.MethodGet, "/v5/account/asset_mode", `{"code":200,"data":{"asset_mode":1}}`, func(*http.Request) { checked.Store(true) })
	mode, err := ex.GetV5PositionMode(t.Context())
	require.NoError(t, err, "GetV5PositionMode must not error against the test server")
	assert.Equal(t, &V5PositionModeResponse{PositionMode: "dual_side"}, mode, "the test server should send the position mode")
	assetMode, err := ex.GetV5AssetMode(t.Context())
	require.NoError(t, err, "GetV5AssetMode must not error against the test server")
	assert.Equal(t, &V5AssetModeResponse{AssetMode: 1}, assetMode, "the test server should send its reply to every other request")
	assert.True(t, checked.Load(), "the test server should inspect every other request")
	assert.Equal(t, int64(1), reads.Load(), "the test server should count the position mode reads")
}

// serveTestRequests answers an exchange's REST requests with handler, for an exchange set up otherwise than
// newTestServerExchange sets one up, such as one trading through a mock websocket
func serveTestRequests(t *testing.T, ex *Exchange, handler http.Handler) {
	t.Helper()
	server := httptest.NewTestServer(t, handler)
	require.NoError(t, ex.SetHTTPClient(server.Client()), "SetHTTPClient must not error")
	for _, ep := range []exchange.URL{exchange.RestSpot, exchange.RestFutures, exchange.RestUSDTMargined} {
		require.NoErrorf(t, ex.API.Endpoints.SetRunningURL(ep.String(), server.URL), "SetRunningURL must not error for %s", ep)
	}
}

// servePositionMode answers an exchange's REST requests as HTX answers a read of the position mode of an account in
// mode
func servePositionMode(t *testing.T, ex *Exchange, mode string) {
	t.Helper()
	serveTestRequests(t, ex, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method, "the position mode should only be read")
		assert.Equal(t, "/v5/position/mode", r.URL.Path, "only the position mode should be requested")
		_, err := w.Write([]byte(positionModeReply(mode)))
		assert.NoError(t, err, "Write should not error")
	}))
}

func TestServePositionMode(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"single_side", "dual_side"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ex := new(Exchange)
			require.NoError(t, testexch.Setup(ex), "Setup must not error")
			setTestCredentials(ex, &accounts.Credentials{Key: testAPIKey, Secret: testAPISecret})
			servePositionMode(t, ex, mode)
			result, err := ex.GetV5PositionMode(t.Context())
			require.NoError(t, err, "GetV5PositionMode must not error against the test server")
			assert.Equal(t, &V5PositionModeResponse{PositionMode: mode}, result, "the test server should send the position mode")
		})
	}
}

func TestSetDefaults(t *testing.T) {
	t.Parallel()
	h := new(Exchange)
	h.SetDefaults()
	assert.Equal(t, "HTX", h.Name, "exchange name should match")
	assert.False(t, h.Features.Supports.WebsocketCapabilities.FundingRateFetching, "unsupported notification transport should not advertise websocket funding")
	assert.True(t, h.Features.Supports.WebsocketCapabilities.SubmitOrder, "websocket order submission should be supported")
	assert.True(t, h.Features.Supports.WebsocketCapabilities.SubmitOrders, "websocket batch order submission should be supported")
	assert.True(t, h.Features.Supports.WebsocketCapabilities.CancelOrder, "websocket order cancellation should be supported")
	assert.True(t, h.Features.TradingRequirements.SpotMarketBuyQuotation, "spot market buys should require quote amount")
	assert.True(t, h.Features.TradingRequirements.SpotMarketSellBase, "spot market sells should require base amount")
	assert.Len(t, h.Features.Subscriptions, 36, "default subscriptions should cover public and private spot and derivatives channels")
	for _, sub := range h.Features.Subscriptions {
		if sub.Authenticated && sub.Asset != asset.Spot {
			assert.False(t, sub.Enabled, "private derivative subscriptions should default to disabled")
		}
	}
	type testCase struct {
		endpoint exchange.URL
		want     string
	}
	for _, tt := range []testCase{
		{endpoint: exchange.WebsocketFuturesPrivate, want: wsFuturesPrivateURL},
		{endpoint: exchange.WebsocketCoinMarginedPrivate, want: wsCoinMarginedPrivateURL},
		{endpoint: exchange.WebsocketUSDTMarginedPrivate, want: wsUSDTMarginedPrivateURL},
		{endpoint: exchange.WebsocketTrade, want: wsUSDTMarginedTradeURL},
	} {
		got, err := h.API.Endpoints.GetURL(tt.endpoint)
		require.NoError(t, err, "private derivative endpoint must be configured")
		assert.Equal(t, tt.want, got, "private derivative endpoint should match HTX documentation")
	}
}

func TestSetup(t *testing.T) {
	t.Parallel()
	t.Run("trade connection requires authenticated websocket support", func(t *testing.T) {
		t.Parallel()
		h := testexch.MockWebsocketInstance[Exchange](t, mockws.CurryWsMockUpgrader(t, wsFixture))
		_, err := h.Websocket.GetConnection(exchange.WebsocketTrade)
		require.Error(t, err, "trade connection must be skipped while authenticated endpoints are disabled")
	})
	h := new(Exchange)
	require.NoError(t, testexch.Setup(h), "Setup must not error")
	assert.NotNil(t, h.Websocket, "websocket manager should be configured")
	assert.True(t, h.SupportsAsset(asset.Futures), "delivery futures should remain enabled")
	assert.True(t, h.SupportsAsset(asset.CoinMarginedFutures), "coin-margined futures should remain enabled")
	assert.True(t, h.SupportsAsset(asset.USDTMarginedFutures), "USDT-margined futures should remain enabled")
	tradeSetup := &websocket.ConnectionSetup{
		URL:                      wsUSDTMarginedTradeURL,
		Connector:                h.wsConnect,
		Handler:                  h.wsHandleData,
		MessageFilter:            exchange.WebsocketTrade,
		SubscriptionsNotRequired: true,
	}
	require.NoError(t, h.Websocket.SetupNewConnection(tradeSetup), "trade websocket must be omitted when authenticated websocket support is disabled")

	authenticated := new(Exchange)
	authenticated.SetDefaults()
	require.NoError(t, authenticated.Setup(&config.Exchange{
		Name:                    "HTX",
		Enabled:                 true,
		WebsocketTrafficTimeout: time.Second,
		API: config.APIConfig{
			AuthenticatedWebsocketSupport: true,
		},
	}), "Setup must configure authenticated websocket support")
	authenticatedTradeSetup := *tradeSetup
	authenticatedTradeSetup.Connector = authenticated.wsConnect
	authenticatedTradeSetup.Handler = authenticated.wsHandleData
	err := authenticated.Websocket.SetupNewConnection(&authenticatedTradeSetup)
	require.Error(t, err, "trade websocket must already be configured when authenticated websocket support is enabled")
}

// newDeliveryTestExchange returns a test exchange trading the delivery contracts HTX lists, with contract enabled, as
// the delivery wrapper functions match HTX's contract codes against the exchange's contracts
func newDeliveryTestExchange(t *testing.T, contract currency.Pair) *Exchange {
	t.Helper()
	ex := newTestExchange(t)
	contracts, err := ex.FetchTradablePairs(t.Context(), asset.Futures)
	require.NoError(t, err, "FetchTradablePairs must not error")
	require.NoError(t, ex.SetPairs(contracts, asset.Futures, false), "SetPairs must not error for the listed contracts")
	require.NoError(t, ex.SetPairs(currency.Pairs{contract}, asset.Futures, true), "SetPairs must not error for the enabled contract")
	return ex
}

func TestNewDeliveryTestExchange(t *testing.T) {
	t.Parallel()
	contract := deliveryContract(t)
	ex := newDeliveryTestExchange(t, contract)
	available, err := ex.GetAvailablePairs(asset.Futures)
	require.NoError(t, err, "GetAvailablePairs must not error")
	assert.True(t, available.Contains(contract, true), "the listed contracts should be available")
	enabled, err := ex.GetEnabledPairs(asset.Futures)
	require.NoError(t, err, "GetEnabledPairs must not error")
	assert.True(t, enabled.Equal(currency.Pairs{contract}), "only the contract should be enabled")
}

func TestFetchTradablePairs(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.FetchTradablePairs(t.Context(), asset.Binary)
		require.ErrorIs(t, err, asset.ErrNotSupported, "FetchTradablePairs must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		a   asset.Item
		exp currency.Pairs
	}{
		{a: asset.Spot, exp: currency.Pairs{
			currency.NewPair(currency.NewCode("bsv"), currency.NewCode("usdt")),
			currency.NewPair(currency.NewCode("cbk"), currency.NewCode("usdt")),
		}},
		{a: asset.CoinMarginedFutures, exp: currency.Pairs{
			btcusdPair,
			ethusdPair,
			currency.NewPairWithDelimiter("XRP", "USD", "-"),
			currency.NewPairWithDelimiter("TRX", "USD", "-"),
			currency.NewPairWithDelimiter("DOGE", "USD", "-"),
		}},
		{a: asset.USDTMarginedFutures, exp: currency.Pairs{
			btcusdtPair,
			ethusdtPair,
			currency.NewPairWithDelimiter("LTC", "USDT", "-"),
			currency.NewPairWithDelimiter("DOGE", "USDT", "-"),
			currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
		}},
		{a: asset.Futures, exp: currency.Pairs{
			recordedDeliveryContract,
			currency.NewPair(currency.BTC, currency.NewCode("261204")),
			currency.NewPair(currency.BTC, currency.NewCode("261225")),
			currency.NewPair(currency.ETH, currency.NewCode("261127")),
			currency.NewPair(currency.ETH, currency.NewCode("261204")),
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex := e
			if tc.a == asset.Futures {
				// FetchTradablePairs keeps the delivery aliases it finds on the exchange it is called on
				ex = newTestExchange(t)
			}
			result, err := ex.FetchTradablePairs(t.Context(), tc.a)
			require.NoErrorf(t, err, "FetchTradablePairs must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "FetchTradablePairs should return the listed pairs HTX is trading")
				return
			}
			want := map[asset.Item]currency.Pair{asset.Spot: btcusdtPair, asset.CoinMarginedFutures: btcusdPair, asset.USDTMarginedFutures: btcusdtPair}[tc.a]
			if tc.a == asset.Futures {
				want = deliveryContract(t)
			}
			assert.Truef(t, result.Contains(want, true), "FetchTradablePairs should list %s for %s", want, tc.a)
		})
	}
	t.Run("delivery contracts that trade", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/v1/contract_contract_info", r.URL.Path, "FetchTradablePairs should fetch the delivery contracts")
			_, err := w.Write([]byte(`{"status":"ok","data":[` +
				`{"symbol":"BTC","contract_code":"BTC261120","contract_type":"this_week","contract_status":0},` +
				`{"symbol":"BTC","contract_code":"BTC261127","contract_type":"this_week","contract_status":1,"delivery_time":"1795766400000"},` +
				`{"symbol":"BTC","contract_code":"BTC261204","contract_type":"next_week","contract_status":2},` +
				`{"symbol":"ETH","contract_code":"ETH261127","contract_type":"this_week","contract_status":3},` +
				`{"symbol":"LTC","contract_code":"LTC261127","contract_type":"this_week","contract_status":4},` +
				`{"symbol":"XRP","contract_code":"XRP261127","contract_type":"this_week","contract_status":5,"delivery_time":"1795766400000"},` +
				`{"symbol":"EOS","contract_code":"EOS261120","contract_type":"this_week","contract_status":6},` +
				`{"symbol":"BCH","contract_code":"BCH261127","contract_type":"this_week","contract_status":7,"delivery_time":"1795766400000"},` +
				`{"symbol":"TRX","contract_code":"TRX261120","contract_type":"this_week","contract_status":8}` +
				`],"ts":1795162900000}`))
			assert.NoError(t, err, "Write should not error")
		}))
		pairs, err := ex.FetchTradablePairs(t.Context(), asset.Futures)
		require.NoError(t, err, "FetchTradablePairs must not error")
		exp := currency.Pairs{
			currency.NewPair(currency.BTC, currency.NewCode("261127")),
			currency.NewPair(currency.XRP, currency.NewCode("261127")),
			currency.NewPair(currency.BCH, currency.NewCode("261127")),
		}
		assert.Equal(t, exp, pairs, "FetchTradablePairs should list the contracts that trade: listed, settling and settled")
	})
}

func TestUpdateTradablePairs(t *testing.T) {
	t.Parallel()
	ex := newTestExchange(t)
	require.NoError(t, ex.UpdateTradablePairs(t.Context()), "UpdateTradablePairs must not error")
	result := make(map[asset.Item]currency.Pairs)
	for _, a := range ex.GetAssetTypes(false) {
		pairs, err := ex.GetAvailablePairs(a)
		require.NoErrorf(t, err, "GetAvailablePairs must not error for %s", a)
		result[a] = pairs
	}
	if mockTests {
		exp := map[asset.Item]currency.Pairs{
			asset.CoinMarginedFutures: {
				btcusdPair,
				ethusdPair,
				currency.NewPairWithDelimiter("XRP", "USD", "-"),
				currency.NewPairWithDelimiter("TRX", "USD", "-"),
				currency.NewPairWithDelimiter("DOGE", "USD", "-"),
			},
			asset.Futures: {
				currency.NewPairWithDelimiter("BTC", "261127", "-").Upper(),
				currency.NewPairWithDelimiter("BTC", "261204", "-").Upper(),
				currency.NewPairWithDelimiter("BTC", "261225", "-").Upper(),
				currency.NewPairWithDelimiter("ETH", "261127", "-").Upper(),
				currency.NewPairWithDelimiter("ETH", "261204", "-").Upper(),
			},
			asset.Spot: {
				currency.NewPairWithDelimiter("BSV", "USDT", "-"),
				currency.NewPairWithDelimiter("CBK", "USDT", "-"),
			},
			asset.USDTMarginedFutures: {
				btcusdtPair,
				ethusdtPair,
				currency.NewPairWithDelimiter("LTC", "USDT", "-"),
				currency.NewPairWithDelimiter("DOGE", "USDT", "-"),
				currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
			},
		}
		assert.Equal(t, exp, result, "UpdateTradablePairs should store the listed pairs HTX is trading")
		return
	}
	for a, pairs := range result {
		assert.NotEmptyf(t, pairs, "UpdateTradablePairs should store %s's available pairs", a)
	}
	assert.True(t, result[asset.Spot].Contains(btcusdtPair, true), "UpdateTradablePairs should store BTC-USDT among the spot pairs")
}

func TestUpdateCurrencyStates(t *testing.T) {
	t.Parallel()
	for _, a := range []asset.Item{asset.Futures, asset.CoinMarginedFutures, asset.USDTMarginedFutures} {
		t.Run(a.String(), func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, e.UpdateCurrencyStates(t.Context(), a), common.ErrNotYetImplemented, "UpdateCurrencyStates must leave derivatives to the default currency states")
		})
	}
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.UpdateCurrencyStates(t.Context(), asset.Binary), asset.ErrNotSupported, "UpdateCurrencyStates must reject an asset HTX does not trade")
	})
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		ex := newTestExchange(t)
		require.NoError(t, ex.UpdateCurrencyStates(t.Context(), asset.Spot), "UpdateCurrencyStates must not error")
		snapshot, err := ex.States.GetCurrencyStateSnapshot()
		require.NoError(t, err, "GetCurrencyStateSnapshot must not error")
		result := make(map[string]currencystate.Options, len(snapshot))
		for i := range snapshot {
			result[snapshot[i].Code.Upper().String()] = currencystate.Options{Trade: snapshot[i].Trade, Deposit: snapshot[i].Deposit, Withdraw: snapshot[i].Withdraw}
		}
		if mockTests {
			exp := map[string]currencystate.Options{
				"GUSD": {
					Withdraw: new(true),
					Deposit:  new(true),
					Trade:    new(true),
				},
				"HUSD": {
					Withdraw: new(false),
					Deposit:  new(false),
					Trade:    new(false),
				},
				"TUSD": {
					Withdraw: new(true),
					Deposit:  new(true),
					Trade:    new(true),
				},
				"USDD": {
					Withdraw: new(true),
					Deposit:  new(true),
					Trade:    new(true),
				},
				"USDT": {
					Withdraw: new(true),
					Deposit:  new(true),
					Trade:    new(true),
				},
			}
			assert.Equal(t, exp, result, "UpdateCurrencyStates should store each currency's state")
			return
		}
		require.Contains(t, result, "BTC", "UpdateCurrencyStates must store BTC's state")
		assert.True(t, *result["BTC"].Trade, "UpdateCurrencyStates should let BTC trade")
	})
	t.Run("a chain allowing deposits or withdrawals enables them", func(t *testing.T) {
		t.Parallel()
		ex := newReplyServerExchange(t, http.MethodGet, "/v2/reference/currencies", `{
			"code":200,
			"data":[
				{"currency":"btc","instStatus":"normal","chains":[{"depositStatus":"allowed","withdrawStatus":"prohibited"},{"depositStatus":"prohibited","withdrawStatus":"allowed"},null]},
				{"currency":"bad","instStatus":"delisted","chains":[]}
			]
		}`, nil)
		require.NoError(t, ex.UpdateCurrencyStates(t.Context(), asset.Spot), "UpdateCurrencyStates must not error")
		assert.NoError(t, ex.CanTrade(currency.BTC, asset.Spot), "BTC trading should be enabled")
		assert.NoError(t, ex.CanDeposit(currency.BTC, asset.Spot), "BTC deposits should be enabled when one chain allows deposits")
		assert.NoError(t, ex.CanWithdraw(currency.BTC, asset.Spot), "BTC withdrawals should be enabled when one chain allows withdrawals")
		assert.Error(t, ex.CanTrade(currency.NewCode("BAD"), asset.Spot), "delisted currency trading should be disabled")
		assert.Error(t, ex.CanDeposit(currency.NewCode("BAD"), asset.Spot), "currency without chains should have deposits disabled")
		assert.Error(t, ex.CanWithdraw(currency.NewCode("BAD"), asset.Spot), "currency without chains should have withdrawals disabled")
	})
}

func TestUpdateTicker(t *testing.T) {
	t.Parallel()
	t.Run("empty pair", func(t *testing.T) {
		t.Parallel()
		_, err := e.UpdateTicker(t.Context(), currency.EMPTYPAIR, asset.Spot)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "UpdateTicker must reject an empty pair")
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.UpdateTicker(t.Context(), btcusdtPair, asset.Binary)
		require.ErrorIs(t, err, asset.ErrNotSupported, "UpdateTicker must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		name, venueError string
		a                asset.Item
		pair             currency.Pair
	}{
		{name: "spot invalid symbol", venueError: "invalid symbol", a: asset.Spot, pair: currency.NewPairWithDelimiter("INV", "ALID", "-")},
		{name: "coin margined futures invalid contract", venueError: "symbol data error", a: asset.CoinMarginedFutures, pair: currency.NewPairWithDelimiter("INV", "ALID", "_")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := newTestExchange(t).UpdateTicker(t.Context(), tc.pair, tc.a)
			assert.ErrorContains(t, err, tc.venueError, "UpdateTicker should return HTX's refusal of a pair it does not list")
		})
	}
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		ex := newTestExchange(t)
		result, err := ex.UpdateTicker(t.Context(), btcusdtPair, asset.Spot)
		require.NoError(t, err, "UpdateTicker must not error")
		if mockTests {
			exp := &ticker.Price{
				Last:         61266.34,
				High:         61956.21,
				Low:          58797.46,
				Bid:          61289.45,
				BidSize:      0.121023,
				Ask:          61289.46,
				AskSize:      0.028642,
				BaseVolume:   2337.105055418355,
				QuoteVolume:  141302356.9204576,
				Open:         59483.28,
				Close:        61266.34,
				Pair:         btcusdtPair,
				ExchangeName: ex.Name,
				AssetType:    asset.Spot,
				LastUpdated:  time.UnixMilli(1795406985853),
			}
			assert.Equal(t, exp, result, "UpdateTicker should store HTX's ticker")
			return
		}
		assertLiveTicker(t, result, btcusdtPair, asset.Spot)
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
		exp  *ticker.Price
	}{
		{a: asset.CoinMarginedFutures, pair: btcusdPair, exp: &ticker.Price{
			Last:        61413.7,
			High:        61939.8,
			Low:         60195.8,
			Bid:         61317.1,
			BidSize:     16,
			Ask:         61413.6,
			AskSize:     903,
			BaseVolume:  89.61734814968986,
			QuoteVolume: 5466200,
			Open:        60854.7,
			Close:       61413.7,
			Pair:        btcusdPair,
			AssetType:   asset.CoinMarginedFutures,
			LastUpdated: time.UnixMilli(1795407887924),
		}},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, exp: &ticker.Price{
			Last:        61328.8,
			High:        61950.3,
			Low:         60361.5,
			Bid:         61328.7,
			BidSize:     6015,
			Ask:         61328.8,
			AskSize:     273,
			BaseVolume:  7759.416,
			QuoteVolume: 470582087.2262,
			Open:        60862.3,
			Close:       61328.8,
			Pair:        btcusdtPair,
			AssetType:   asset.USDTMarginedFutures,
			LastUpdated: time.UnixMilli(1795407206087),
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex := newTestExchange(t)
			result, err := ex.UpdateTicker(t.Context(), tc.pair, tc.a)
			require.NoErrorf(t, err, "UpdateTicker must not error for %s", tc.a)
			if mockTests {
				exp := *tc.exp
				exp.ExchangeName = ex.Name
				assert.Equal(t, &exp, result, "UpdateTicker should store HTX's ticker at the time HTX sent it")
				return
			}
			assertLiveTicker(t, result, tc.pair, tc.a)
		})
	}
	t.Run("futures", func(t *testing.T) {
		t.Parallel()
		contract := deliveryContract(t)
		ex := newDeliveryTestExchange(t, contract)
		result, err := ex.UpdateTicker(t.Context(), contract, asset.Futures)
		require.NoError(t, err, "UpdateTicker must not error")
		if mockTests {
			exp := &ticker.Price{
				Last:         61304.65,
				High:         61749.85,
				Low:          60367.43,
				Bid:          61032.99,
				BidSize:      9,
				Ask:          61410.19,
				AskSize:      1,
				BaseVolume:   6.593734282897946,
				QuoteVolume:  399800,
				Open:         60883.85,
				Close:        61304.65,
				Pair:         recordedDeliveryContract,
				ExchangeName: ex.Name,
				AssetType:    asset.Futures,
				LastUpdated:  time.UnixMilli(1795411216518),
			}
			assert.Equal(t, exp, result, "UpdateTicker should store HTX's ticker at the time HTX sent it")
			return
		}
		assertLiveTicker(t, result, contract, asset.Futures)
	})
	type tickerResponseCase struct {
		name                       string
		a                          asset.Item
		pair                       currency.Pair
		body                       string
		wantBase, wantQuote        float64
		wantBid, wantBidSize       float64
		wantLastUpdatedFromPayload bool
	}
	for _, tc := range []tickerResponseCase{
		{
			// trimmed from GET /market/detail/merged?symbol=btcusdt
			name: "spot records the quote turnover and the book", a: asset.Spot,
			pair:     currency.NewBTCUSDT(),
			body:     `{"status":"ok","ts":1788926189000,"tick":{"amount":6454.5661,"vol":506778563.47,"high":79000,"low":78000,"open":78500,"close":78616.33,"bid":[78615,1.5],"ask":[78617,2.5]}}`,
			wantBase: 6454.5661, wantQuote: 506778563.47, wantBid: 78615, wantBidSize: 1.5,
			wantLastUpdatedFromPayload: true,
		},
		{
			// trimmed from GET /swap-ex/market/detail/merged?contract_code=BTC-USD, where vol is
			// 65744 contracts of 100 USD against amount 83.81 BTC
			name: "coin margined records quote turnover", a: asset.CoinMarginedFutures,
			pair:     currency.NewBTCUSD(),
			body:     `{"status":"ok","ts":1788926189000,"tick":{"amount":"83.8102","vol":"65744","high":"79434.2","low":"77567.2","open":"79212.4","close":"78741.1","bid":[78740,3600],"ask":[78742,1200]}}`,
			wantBase: 83.8102, wantQuote: 6574400, wantBid: 78740, wantBidSize: 3600,
		},
		{
			// trimmed from GET /swap-ex/market/detail/merged?contract_code=OAS-USD, one of the
			// coin margined swaps with nothing resting on either side, which the batch endpoint
			// records with a zero book
			name: "coin margined records an empty book", a: asset.CoinMarginedFutures,
			pair: currency.NewPair(currency.NewCode("OAS"), currency.USD),
			body: `{"ch":"market.OAS-USD.detail.merged","status":"ok","tick":{"amount":"0","ask":null,"bid":null,"close":"0.02","count":0,"high":"0.02","id":1789024695,"low":"0.02","open":"0.02","ts":1789024695555,"vol":"0"},"ts":1789024695555}`,
		},
		{
			// A side carrying only its price is recorded with a zero size, as on the futures paths
			name: "spot records a side carrying only its price", a: asset.Spot,
			pair:     currency.NewPair(currency.ETH, currency.USDT),
			body:     `{"status":"ok","ts":1788926189000,"tick":{"amount":1.5,"vol":3712.5,"high":2500,"low":2400,"open":2450,"close":2475,"bid":[2474.5],"ask":[2475.5,2]}}`,
			wantBase: 1.5, wantQuote: 3712.5, wantBid: 2474.5,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := fmt.Fprint(w, tc.body)
				assert.NoError(t, err, "writing the ticker response should not error")
			}))
			if tc.a == asset.CoinMarginedFutures || tc.a == asset.Futures {
				require.NoError(t, limits.Load([]limits.MinMaxLevel{{Key: key.NewExchangeAssetPair(ex.Name, tc.a, tc.pair), MultiplierDecimal: 100}}), "inverse multiplier must be loaded")
			}
			got, err := ex.UpdateTicker(t.Context(), tc.pair, tc.a)
			require.NoError(t, err, "UpdateTicker must not error")
			assert.Equal(t, tc.wantBase, got.BaseVolume, "amount should be recorded as the base volume")
			assert.Equal(t, tc.wantQuote, got.QuoteVolume, "only an endpoint serving the quote currency should set a quote volume")
			assert.Equal(t, got.Close, got.Last, "Last should carry the latest price, as Close does")
			assert.Equal(t, tc.wantBid, got.Bid, "the resting bid should reach the store")
			assert.Equal(t, tc.wantBidSize, got.BidSize, "the resting bid size should reach the store")
			if tc.wantLastUpdatedFromPayload {
				assert.Equal(t, int64(1788926189000), got.LastUpdated.UnixMilli(), "the response timestamp should reach the store")
			}
		})
	}
	t.Run("USDT quote turnover", func(t *testing.T) {
		t.Parallel()
		ex := newReplyServerExchange(t, http.MethodGet, "/linear-swap-ex/market/detail/merged", `{"status":"ok","tick":{"amount":"10","trade_turnover":"747978922.8898","vol":"100","open":"1","close":"2","high":"3","low":"1","bid":[1,2],"ask":[2,3]}}`, nil)
		price, err := ex.UpdateTicker(t.Context(), btcusdtPair, asset.USDTMarginedFutures)
		require.NoError(t, err, "single USDT ticker must decode")
		assert.Equal(t, 747978922.8898, price.QuoteVolume, "single ticker should retain quoted turnover")
	})
	t.Run("delivery alias quote turnover", func(t *testing.T) {
		t.Parallel()
		var contractInfoReads atomic.Int64
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodGet, r.Method, "the ticker and contract metadata should be read")
			reply := `{"status":"ok","tick":{"amount":"0.025","vol":"20","open":"79000","close":"80000","high":"81000","low":"78000","bid":[79999,2],"ask":[80001,3]}}`
			switch r.URL.Path {
			case "/api/v1/contract_contract_info":
				contractInfoReads.Add(1)
				reply = `{"status":"ok","data":[{"contract_code":"BTC261225","contract_type":"quarter","contract_status":1,"contract_size":100}]}`
			case "/market/detail/merged":
				assert.Equal(t, "BTC_CQ", r.URL.Query().Get("symbol"), "ticker request should retain the delivery alias")
			default:
				assert.Failf(t, "the test server should receive only the ticker and contract metadata requests", "not %s", r.URL.Path)
			}
			_, err := w.Write([]byte(reply))
			assert.NoError(t, err, "Write should not error")
		}))
		// The limits store outlives the subtest, so each run needs its own exchange key.
		ex.Name = t.Name() + "/" + rand.Text()
		datedPair := currency.NewPair(currency.BTC, currency.NewCode("261225"))
		ex.deliveryAliases = map[string]aliasContract{"CQ": {expiry: datedPair.Quote}}
		require.NoError(t, ex.CurrencyPairs.StorePairs(asset.Futures, currency.Pairs{datedPair}, false), "dated delivery contract must be available")
		aliasPair := currency.NewPair(currency.BTC, currency.NewCode("CQ")).Lower()
		price, err := ex.UpdateTicker(t.Context(), aliasPair, asset.Futures)
		require.NoError(t, err, "delivery alias ticker must use the dated contract multiplier")
		assert.Equal(t, 2000.0, price.QuoteVolume, "delivery quote turnover should use the contract face value")
		assert.Equal(t, 0.025, price.BaseVolume, "delivery base turnover should retain the payload amount")
		assert.Equal(t, aliasPair, price.Pair, "ticker should retain the requested delivery alias")
		assert.Equal(t, int64(1), contractInfoReads.Load(), "the contract metadata should be read once")
	})
}

// assertLiveTicker checks a live ticker is for the pair and asset, with a last price inside an uncrossed book
func assertLiveTicker(t *testing.T, result *ticker.Price, pair currency.Pair, a asset.Item) {
	t.Helper()
	require.NotNil(t, result, "the ticker must be returned")
	assert.True(t, result.Pair.Equal(pair), "the ticker should be for the requested pair")
	assert.Equal(t, a, result.AssetType, "the ticker should be for the requested asset")
	assert.Positive(t, result.Last, "the ticker should have a last price")
	assert.Less(t, result.Bid, result.Ask, "the ticker's book should not be crossed")
}

func TestUpdateOrderbook(t *testing.T) {
	t.Parallel()
	t.Run("empty pair", func(t *testing.T) {
		t.Parallel()
		_, err := e.UpdateOrderbook(t.Context(), currency.EMPTYPAIR, asset.Spot)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "UpdateOrderbook must reject an empty pair")
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.UpdateOrderbook(t.Context(), btcusdtPair, asset.Binary)
		require.ErrorIs(t, err, asset.ErrNotSupported, "UpdateOrderbook must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
		exp  *orderbook.Book
	}{
		{a: asset.Spot, pair: btcusdtPair, exp: &orderbook.Book{
			Bids: orderbook.Levels{
				{
					Amount: 0.028642,
					Price:  61331.69,
				},
				{
					Amount: 0.028642,
					Price:  61331.68,
				},
				{
					Amount: 0.029002,
					Price:  61328,
				},
				{
					Amount: 0.089364,
					Price:  61324.91,
				},
				{
					Amount: 0.089364,
					Price:  61321.23,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 0.169184,
					Price:  61331.7,
				},
				{
					Amount: 0.028642,
					Price:  61336.99,
				},
				{
					Amount: 0.017187,
					Price:  61337,
				},
				{
					Amount: 0.028642,
					Price:  61337.01,
				},
				{
					Amount: 0.028642,
					Price:  61337.02,
				},
			},
			Pair:              btcusdtPair,
			Asset:             asset.Spot,
			ValidateOrderbook: true,
			RestSnapshot:      true,
			LastUpdated:       time.UnixMilli(1795411213000),
		}},
		{a: asset.CoinMarginedFutures, pair: btcusdPair, exp: &orderbook.Book{
			Bids: orderbook.Levels{
				{
					Amount: 13,
					Price:  61317,
				},
				{
					Amount: 40,
					Price:  61316.3,
				},
				{
					Amount: 47,
					Price:  61308.1,
				},
				{
					Amount: 1,
					Price:  61278.3,
				},
				{
					Amount: 3,
					Price:  61270.2,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 903,
					Price:  61413.6,
				},
				{
					Amount: 5,
					Price:  61413.7,
				},
				{
					Amount: 10,
					Price:  61413.9,
				},
				{
					Amount: 1,
					Price:  61414.1,
				},
				{
					Amount: 1032,
					Price:  61414.4,
				},
			},
			Pair:              btcusdPair,
			Asset:             asset.CoinMarginedFutures,
			ValidateOrderbook: true,
			RestSnapshot:      true,
			LastUpdated:       time.UnixMilli(1795407884489),
		}},
		{a: asset.Futures, pair: btccwPair, exp: &orderbook.Book{
			Bids: orderbook.Levels{
				{
					Amount: 3,
					Price:  60826.06,
				},
				{
					Amount: 1,
					Price:  60825.75,
				},
				{
					Amount: 1,
					Price:  60825.44,
				},
				{
					Amount: 1,
					Price:  60825.13,
				},
				{
					Amount: 1,
					Price:  60824.82,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 2,
					Price:  61198.36,
				},
				{
					Amount: 1,
					Price:  61198.67,
				},
				{
					Amount: 3,
					Price:  61423.55,
				},
				{
					Amount: 1,
					Price:  61423.86,
				},
				{
					Amount: 1,
					Price:  61424.17,
				},
			},
			Pair:              currency.NewPair(currency.BTC, currency.NewCode("CW")),
			Asset:             asset.Futures,
			ValidateOrderbook: true,
			RestSnapshot:      true,
			LastUpdated:       time.UnixMilli(1795408301330),
		}},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, exp: &orderbook.Book{
			Bids: orderbook.Levels{
				{
					Amount: 5636,
					Price:  61328.7,
				},
				{
					Amount: 77,
					Price:  61328.5,
				},
				{
					Amount: 42,
					Price:  61322.6,
				},
				{
					Amount: 1479,
					Price:  61322.5,
				},
				{
					Amount: 3868,
					Price:  61322.4,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 4805,
					Price:  61328.8,
				},
				{
					Amount: 477,
					Price:  61330.3,
				},
				{
					Amount: 178,
					Price:  61330.4,
				},
				{
					Amount: 244,
					Price:  61330.5,
				},
				{
					Amount: 975,
					Price:  61332.9,
				},
			},
			Pair:              btcusdtPair,
			Asset:             asset.USDTMarginedFutures,
			ValidateOrderbook: true,
			RestSnapshot:      true,
			LastUpdated:       time.UnixMilli(1795407204634),
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex := newTestExchange(t)
			result, err := ex.UpdateOrderbook(t.Context(), tc.pair, tc.a)
			require.NoErrorf(t, err, "UpdateOrderbook must not error for %s", tc.a)
			if mockTests {
				exp := *tc.exp
				exp.Exchange, exp.InsertedAt = ex.Name, result.InsertedAt
				assert.Equal(t, &exp, result, "UpdateOrderbook should store HTX's book at the time HTX sent it")
				return
			}
			assertLiveBook(t, result, tc.pair, tc.a)
		})
	}
}

// assertLiveBook checks a live order book is for the pair and asset, with both sides populated and uncrossed
func assertLiveBook(t *testing.T, result *orderbook.Book, pair currency.Pair, a asset.Item) {
	t.Helper()
	require.NotNil(t, result, "the order book must be returned")
	assert.True(t, result.Pair.Equal(pair), "the order book should be for the requested pair")
	assert.Equal(t, a, result.Asset, "the order book should be for the requested asset")
	require.NotEmpty(t, result.Bids, "the order book must hold bids")
	require.NotEmpty(t, result.Asks, "the order book must hold asks")
	assert.Less(t, result.Bids[0].Price, result.Asks[0].Price, "the order book should not be crossed")
}

func TestUpdateOrderbookWithLimit(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		ex := newTestExchange(t)
		result, err := ex.UpdateOrderbookWithLimit(t.Context(), btcusdtPair, asset.Spot, 2)
		require.NoError(t, err, "UpdateOrderbookWithLimit must not error")
		if mockTests {
			exp := &orderbook.Book{
				Bids: orderbook.Levels{
					{
						Amount: 0.028642,
						Price:  61331.69,
					},
					{
						Amount: 0.028642,
						Price:  61331.68,
					},
				},
				Asks: orderbook.Levels{
					{
						Amount: 0.169184,
						Price:  61331.7,
					},
					{
						Amount: 0.028642,
						Price:  61336.99,
					},
				},
				Exchange:          ex.Name,
				Pair:              btcusdtPair,
				Asset:             asset.Spot,
				LastUpdated:       time.UnixMilli(1795411213000),
				InsertedAt:        result.InsertedAt,
				ValidateOrderbook: true,
				RestSnapshot:      true,
			}
			assert.Equal(t, exp, result, "UpdateOrderbookWithLimit should store the book's best levels")
			return
		}
		assertLiveBook(t, result, btcusdtPair, asset.Spot)
		assert.LessOrEqual(t, len(result.Bids), 2, "UpdateOrderbookWithLimit should keep at most the limit's bids")
		assert.LessOrEqual(t, len(result.Asks), 2, "UpdateOrderbookWithLimit should keep at most the limit's asks")
	})
	t.Run("capped depth", func(t *testing.T) {
		t.Parallel()
		ex := newReplyServerExchange(t, http.MethodGet, "/market/depth", `{"status":"ok","tick":{"ts":1604312615051,"bids":[[10,2],[9,3]],"asks":[[11,2],[12,3]]}}`, nil)
		book, err := ex.UpdateOrderbookWithLimit(t.Context(), btcusdtPair, asset.Spot, 1)
		require.NoError(t, err, "UpdateOrderbookWithLimit must not error")
		assert.Len(t, book.Bids, 1, "bid depth should be capped")
		assert.Len(t, book.Asks, 1, "ask depth should be capped")
	})
}

func TestGetOrderHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a          asset.Item
		pair       currency.Pair
		marginType margin.Type
		exp        order.FilteredOrders
	}{
		{a: asset.Spot, pair: xrpusdtPair, exp: order.FilteredOrders{
			{
				Price:           2.5,
				Amount:          5,
				RemainingAmount: 5,
				CostAsset:       currency.USDT,
				Exchange:        e.Name,
				OrderID:         "1322796192271763",
				AccountID:       "51906522",
				Type:            order.Limit,
				Side:            order.Sell,
				Status:          order.Cancelled,
				AssetType:       asset.Spot,
				Date:            time.UnixMilli(1747640289427),
				CloseTime:       time.UnixMilli(1747640302667),
				LastUpdated:     time.UnixMilli(1747640302667),
				Pair:            xrpusdtPair,
			},
		}},
		{a: asset.CoinMarginedFutures, pair: currency.NewPairWithDelimiter("THETA", "USD", "-"), exp: order.FilteredOrders{
			{
				TimeInForce:     order.PostOnly,
				Leverage:        20,
				Price:           0.6,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.THETA,
				Exchange:        e.Name,
				OrderID:         "771043577949732864",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.CoinMarginedFutures,
				Date:            time.UnixMilli(1603872714279),
				LastUpdated:     time.UnixMilli(1603872714279),
				Pair:            currency.NewPairWithDelimiter("THETA", "USD", "-"),
			},
		}},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, marginType: margin.Multi, exp: order.FilteredOrders{
			{
				TimeInForce:          order.GoodTillCancel,
				ReduceOnly:           true,
				Leverage:             20,
				Amount:               6,
				AverageExecutedPrice: 31769.5,
				ExecutedAmount:       6,
				Cost:                 190.617,
				CostAsset:            currency.USDT,
				Fee:                  0.1143702,
				FeeAsset:             currency.USDT,
				Exchange:             e.Name,
				OrderID:              "1342444059150655488",
				ClientOrderID:        "1342444059150655488",
				Type:                 order.Market,
				Side:                 order.Buy,
				Status:               order.Filled,
				AssetType:            asset.USDTMarginedFutures,
				Pair:                 btcusdtPair,
				MarginType:           margin.Multi,
			},
			{
				TimeInForce:     order.GoodTillCancel,
				ReduceOnly:      true,
				Leverage:        20,
				Price:           4100.6,
				Amount:          6,
				RemainingAmount: 6,
				CostAsset:       currency.USDT,
				FeeAsset:        currency.USDT,
				Exchange:        e.Name,
				OrderID:         "1342152155259641856",
				ClientOrderID:   "1342151603610202112",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Cancelled,
				AssetType:       asset.USDTMarginedFutures,
				Pair:            btcusdtPair,
				MarginType:      margin.Multi,
			},
			{
				TimeInForce:          order.GoodTillCancel,
				Leverage:             20,
				Price:                4000.601,
				Amount:               6,
				AverageExecutedPrice: 31350.5,
				ExecutedAmount:       2,
				RemainingAmount:      4,
				Cost:                 62.701,
				CostAsset:            currency.USDT,
				Fee:                  0.0376206,
				FeeAsset:             currency.USDT,
				Exchange:             e.Name,
				OrderID:              "1342151603389898752",
				ClientOrderID:        "1342151603389898752",
				Type:                 order.Limit,
				Side:                 order.Sell,
				Status:               order.Filled,
				AssetType:            asset.USDTMarginedFutures,
				Pair:                 btcusdtPair,
				MarginType:           margin.Multi,
			},
		}},
		{a: asset.Futures, pair: documentedDeliveryContract, exp: order.FilteredOrders{
			{
				TimeInForce:     order.PostOnly,
				ReduceOnly:      true,
				Leverage:        20,
				Price:           0.0925,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.ADA,
				Exchange:        e.Name,
				OrderID:         "773131315209248768",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.Futures,
				Date:            time.UnixMilli(1604370469629),
				LastUpdated:     time.UnixMilli(1604370469629),
				Pair:            currency.NewPair(currency.ADA, currency.NewCode("201225")),
			},
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			req := &order.MultiOrderRequest{AssetType: tc.a, Pairs: currency.Pairs{tc.pair}, Side: order.AnySide, Type: order.AnyType, MarginType: tc.marginType}
			if !mockTests {
				livePair := map[asset.Item]currency.Pair{asset.Spot: btcusdtPair, asset.CoinMarginedFutures: btcusdPair, asset.USDTMarginedFutures: btcusdtPair}[tc.a]
				if tc.a == asset.Futures {
					livePair = deliveryContract(t)
				}
				req.EndTime = time.Now().UTC().Truncate(time.Millisecond)
				req.Pairs, req.StartTime = currency.Pairs{livePair}, req.EndTime.Add(-49*time.Hour)
			}
			result, err := e.GetOrderHistory(t.Context(), req)
			require.NoErrorf(t, err, "GetOrderHistory must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetOrderHistory should return the account's orders")
				return
			}
			seen := make(map[string]bool, len(result))
			for _, detail := range result {
				assert.NotEmpty(t, detail.OrderID, "historical order should have an exchange ID")
				assert.False(t, seen[detail.OrderID], "historical order should appear once across pages and windows")
				seen[detail.OrderID] = true
				assert.True(t, detail.Pair.Equal(req.Pairs[0]), "historical order should belong to the requested market")
				assert.False(t, detail.Date.Before(req.StartTime), "historical order should respect the requested start")
				assert.False(t, detail.Date.After(req.EndTime), "historical order should respect the requested end")
			}
		})
	}
	t.Run("spot client order ID", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, field, id string
		}{
			{name: "provided", field: `,"client-order-id":"strategy-entry-19"`, id: "strategy-entry-19"},
			{name: "omitted"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				response := fmt.Sprintf(`{"status":"ok","data":[{"id":19,"account-id":72,"symbol":"btcusdt","type":"buy-limit","state":"filled"%s}]}`, tc.field)
				h := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders", response, nil)
				got, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Pairs: currency.Pairs{btcusdtPair}, Side: order.AnySide, Type: order.AnyType})
				require.NoError(t, err, "spot order must decode")
				require.Len(t, got, 1, "one spot order must be returned")
				assert.Equal(t, "19", got[0].OrderID, "exchange order ID should be retained")
				assert.Equal(t, "72", got[0].AccountID, "account ID should be retained")
				assert.Equal(t, tc.id, got[0].ClientOrderID, "client order ID should be retained when supplied")
			})
		}
	})
	for _, a := range []asset.Item{asset.Spot, asset.Futures, asset.CoinMarginedFutures, asset.USDTMarginedFutures} {
		for _, tc := range []struct {
			name  string
			pairs currency.Pairs
		}{
			{name: "missing pairs"},
			{name: "empty pairs", pairs: currency.Pairs{}},
		} {
			t.Run(a.String()+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := e.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: a, Type: order.AnyType, Side: order.AnySide, Pairs: tc.pairs})
				require.ErrorIs(t, err, errCurrencyNotSupplied, "history requests must supply pairs before contacting HTX")
			})
		}
	}
	for _, tc := range []struct {
		asset asset.Item
		pair  currency.Pair
		path  string
		body  map[string]any
		reply string
		exp   order.Detail
	}{
		{
			asset: asset.CoinMarginedFutures,
			pair:  currency.NewPairWithDelimiter("THETA", "USD", "-"),
			path:  "/swap-api/v3/swap_hisorders",
			body:  map[string]any{"contract": "THETA-USD", "trade_type": 0.0, "type": 1.0, "status": "0", "direct": "next", "limit": 50.0},
			reply: `{"code":200,"msg":"","data":[{"query_id":111000,"order_id":771043577949732900,"contract_code":"THETA-USD","symbol":"THETA","lever_rate":20,"direction":"buy","offset":"open","volume":1,"price":0.6,"create_date":1603872714279,"update_time":1603872714279,"order_source":"api","order_price_type":6,"order_type":1,"margin_frozen":0.8333333333333334,"profit":0,"trade_volume":0,"trade_turnover":0,"fee":0,"trade_avg_price":0,"status":3,"order_id_str":"771043577949732864","fee_asset":"THETA","liquidation_type":"0","is_tpsl":0,"real_profit":0,"canceled_source":"timeout-canceled-order"}],"ts":1604312615051}`,
			exp: order.Detail{
				TimeInForce:     order.PostOnly,
				Leverage:        20,
				Price:           0.6,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.THETA,
				OrderID:         "771043577949732864",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.CoinMarginedFutures,
				Date:            time.UnixMilli(1603872714279),
				LastUpdated:     time.UnixMilli(1603872714279),
				Pair:            currency.NewPairWithDelimiter("THETA", "USD", "-"),
			},
		},
		{
			asset: asset.Futures,
			pair:  currency.NewPair(currency.ADA, currency.NewCode("201225")),
			path:  "/api/v3/contract_hisorders",
			body:  map[string]any{"symbol": "ADA", "contract": "ADA201225", "trade_type": 0.0, "type": 1.0, "status": "0", "direct": "next", "limit": 50.0},
			reply: `{"code":200,"msg":"","data":[{"query_id":111000,"order_id":773131315209248768,"contract_code":"ADA201225","symbol":"ADA","lever_rate":20,"direction":"buy","offset":"close","volume":1,"price":0.0925,"create_date":1604370469629,"update_time":1604370469629,"order_source":"web","order_price_type":6,"order_type":1,"margin_frozen":0,"profit":0,"contract_type":"quarter","trade_volume":0,"trade_turnover":0,"fee":0,"trade_avg_price":0,"status":3,"order_id_str":"773131315209248768","fee_asset":"ADA","liquidation_type":"0","is_tpsl":"0","real_profit":0}],"ts":1604312615051}`,
			exp: order.Detail{
				TimeInForce:     order.PostOnly,
				ReduceOnly:      true,
				Leverage:        20,
				Price:           0.0925,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.ADA,
				OrderID:         "773131315209248768",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.Futures,
				Date:            time.UnixMilli(1604370469629),
				LastUpdated:     time.UnixMilli(1604370469629),
				Pair:            currency.NewPair(currency.ADA, currency.NewCode("201225")),
			},
		},
	} {
		t.Run(tc.asset.String()+" documented order", func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tc.path, r.URL.Path, "GetOrderHistory should read the order history")
				var body map[string]any
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the request body should decode") {
					assert.Equal(t, tc.body, body, "GetOrderHistory should ask for every order of the contract")
				}
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: tc.asset, Pairs: currency.Pairs{tc.pair}, Type: order.AnyType, Side: order.AnySide})
			require.NoError(t, err, "GetOrderHistory must not error")
			exp := tc.exp
			exp.Exchange = ex.Name
			assert.Equal(t, order.FilteredOrders{exp}, result, "GetOrderHistory should return the contract's orders")
		})
	}
	t.Run("spot windows and pages", func(t *testing.T) {
		t.Parallel()
		start := time.Now().UTC().Add(-7 * 24 * time.Hour).Truncate(time.Second)
		boundary := start.Add(48 * time.Hour)
		end := boundary.Add(time.Hour)
		type query struct {
			start, end, from, direct string
		}
		expected := []query{
			{start: strconv.FormatInt(boundary.UnixMilli(), 10), end: strconv.FormatInt(end.UnixMilli(), 10)},
			{start: strconv.FormatInt(boundary.UnixMilli(), 10), end: strconv.FormatInt(end.UnixMilli(), 10), from: "101", direct: "next"},
			{start: strconv.FormatInt(start.UnixMilli(), 10), end: strconv.FormatInt(boundary.UnixMilli(), 10)},
		}
		var mu sync.Mutex
		var requests []query
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			values := r.URL.Query()
			assert.Equal(t, "/v1/order/orders", r.URL.Path, "spot history path should match")
			assert.Equal(t, "100", values.Get("size"), "spot history should request a full page")
			request := query{values.Get("start-time"), values.Get("end-time"), values.Get("from"), values.Get("direct")}
			mu.Lock()
			requests = append(requests, request)
			index := len(requests) - 1
			mu.Unlock()
			if index >= len(expected) || request != expected[index] {
				http.Error(w, "unexpected history request", http.StatusBadRequest)
				return
			}
			var first, last int
			switch index {
			case 0:
				first, last = 200, 101
			case 1:
				first, last = 101, 100
			case 2:
				first, last = 100, 99
			}
			rows := make([]string, 0, first-last+1)
			for id := first; id >= last; id-- {
				created := boundary.Add(time.Duration(id-100) * time.Second)
				rows = append(rows, fmt.Sprintf(`{"id":%d,"type":"buy-limit","state":"filled","created-at":%d}`, id, created.UnixMilli()))
			}
			_, _ = w.Write([]byte(`{"status":"ok","data":[` + strings.Join(rows, ",") + `]}`))
		}))
		orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Side: order.AnySide, Type: order.AnyType, Pairs: currency.Pairs{btcusdtPair}, StartTime: start, EndTime: end})
		require.NoError(t, err, "older spot orders must be fetched")
		require.Len(t, orders, 102, "each order must be returned exactly once")
		for i, detail := range orders {
			assert.Equal(t, strconv.Itoa(200-i), detail.OrderID, "orders should retain descending page order")
		}
		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, expected, requests, "requests should cover the exact windows and cursors")
	})
	for _, bound := range []string{"start", "end"} {
		t.Run("spot "+bound+" only", func(t *testing.T) {
			t.Parallel()
			at := time.Now().UTC().Add(-7 * 24 * time.Hour).Truncate(time.Millisecond)
			h := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders", `{"status":"ok","data":[]}`, func(r *http.Request) {
				assert.Equal(t, strconv.FormatInt(at.UnixMilli(), 10), r.URL.Query().Get(bound+"-time"), "supplied bound should use milliseconds")
				assert.Len(t, r.URL.Query()["start-time"], map[string]int{"start": 1, "end": 0}[bound], "start should only be sent when supplied")
				assert.Len(t, r.URL.Query()["end-time"], map[string]int{"start": 0, "end": 1}[bound], "end should only be sent when supplied")
			})
			req := &order.MultiOrderRequest{AssetType: asset.Spot, Side: order.AnySide, Type: order.AnyType, Pairs: currency.Pairs{btcusdtPair}}
			if bound == "start" {
				req.StartTime = at
			} else {
				req.EndTime = at
			}
			_, err := h.GetOrderHistory(t.Context(), req)
			require.NoError(t, err, "one-sided spot history must be supported")
		})
	}
	type testCase struct {
		item           asset.Item
		pair           currency.Pair
		path, contract string
	}
	for _, tc := range []testCase{
		{asset.Futures, btccwPair, "/api/v3/contract_hisorders", "BTC_CW"},
		{asset.CoinMarginedFutures, btcusdPair, "/swap-api/v3/swap_hisorders", "BTC-USD"},
	} {
		t.Run(tc.item.String()+" window overlap", func(t *testing.T) {
			t.Parallel()
			start := time.Now().UTC().Add(-7 * 24 * time.Hour).Truncate(time.Second)
			boundary := start.Add(48 * time.Hour)
			end := start.Add(72 * time.Hour)
			response := fmt.Sprintf(`{"code":200,"data":[{"query_id":1,"order_id_str":"1","contract_code":%q,"direction":"buy","order_price_type":6,"status":6,"create_date":%d},{"query_id":2,"order_id_str":"2","contract_code":%q,"direction":"buy","order_price_type":6,"status":6,"create_date":%d}]}`,
				tc.contract, boundary.UnixMilli(), tc.contract, start.Add(-time.Second).UnixMilli())
			var calls atomic.Int32
			h := newReplyServerExchange(t, http.MethodPost, tc.path, response, func(r *http.Request) {
				var bounds struct {
					Start int64 `json:"start_time"`
					End   int64 `json:"end_time"`
				}
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&bounds), "history request should decode") {
					return
				}
				switch calls.Add(1) {
				case 1:
					assert.Equal(t, start.UnixMilli(), bounds.Start, "first window should start at the requested time")
					assert.Equal(t, boundary.UnixMilli(), bounds.End, "first window should end at the shared boundary")
				case 2:
					assert.Equal(t, boundary.UnixMilli(), bounds.Start, "second window should start at the shared boundary")
					assert.Equal(t, end.UnixMilli(), bounds.End, "second window should end at the requested time")
				}
			})
			orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: tc.item, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{tc.pair}, StartTime: start, EndTime: end})
			require.NoError(t, err, "history windows must decode")
			assert.Equal(t, int32(2), calls.Load(), "each history window should be requested")
			require.Len(t, orders, 1, "only the in-range order must remain after deduplication")
			assert.Equal(t, "1", orders[0].OrderID, "the boundary order should survive")
			assert.True(t, orders[0].Date.Equal(boundary), "creation date should retain the exchange timestamp")
		})
	}
	type orderTypeCase struct {
		requestType string
		timeInForce order.TimeInForce
	}
	for _, tc := range []orderTypeCase{
		{requestType: "buy-limit-maker", timeInForce: order.PostOnly},
		{requestType: "buy-ioc", timeInForce: order.ImmediateOrCancel},
		{requestType: "buy-limit-fok", timeInForce: order.FillOrKill},
	} {
		t.Run(tc.requestType, func(t *testing.T) {
			t.Parallel()
			response := fmt.Sprintf(`{"status":"ok","data":[{"id":1,"symbol":"btcusdt","amount":"2","price":"100","type":%q,"state":"filled"}]}`, tc.requestType)
			h := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders", response, nil)
			orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Type: order.Limit, Side: order.Buy, Pairs: currency.Pairs{btcusdtPair}})
			require.NoError(t, err, "spot orders must decode")
			require.Len(t, orders, 1, "special limit orders must survive side and type filtering")
			assert.Equal(t, order.Buy, orders[0].Side, "order side should match")
			assert.Equal(t, order.Limit, orders[0].Type, "order type should match")
			assert.Equal(t, tc.timeInForce, orders[0].TimeInForce, "time in force should match")
		})
	}

	t.Run("V5 pages", func(t *testing.T) {
		t.Parallel()
		const path, state = "/v5/trade/order/history", "filled"
		var mu sync.Mutex
		var cursors []string
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !assert.Equal(t, path, r.URL.Path, "pager path should match") {
				return
			}
			from := r.URL.Query().Get("from")
			mu.Lock()
			cursors = append(cursors, from)
			calls := len(cursors)
			mu.Unlock()
			var high, low int
			switch {
			case calls > 2:
				http.Error(w, "unexpected extra page", http.StatusBadRequest)
				return
			case from == "":
				high, low = 300, 201
			case from == "201":
				high, low = 200, 196
			default:
				http.Error(w, "unexpected cursor "+from, http.StatusBadRequest)
				return
			}
			rows := make([]string, 0, high-low+1)
			for id := high; id >= low; id-- {
				rows = append(rows, fmt.Sprintf(`{"id":"%d","order_id":"%d","contract_code":"BTC-USDT","side":"buy","type":"limit","state":%q,"time_in_force":"gtc","margin_mode":"cross","price":"1","volume":"1","trade_volume":"1"}`, id, id, state))
			}
			_, _ = w.Write([]byte(`{"code":200,"data":[` + strings.Join(rows, ",") + `]}`))
		}))
		req := &order.MultiOrderRequest{AssetType: asset.USDTMarginedFutures, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{btcusdtPair}, MarginType: margin.Multi}
		got, err := h.GetOrderHistory(t.Context(), req)
		require.NoError(t, err, "paged orders must be fetched")
		assert.Len(t, got, 105, "every page should be returned")
		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, []string{"", "201"}, cursors, "each page should start after the previous page's last id")
	})
	type optionalFieldCase struct {
		name, fields string
	}
	for _, tc := range []optionalFieldCase{
		{name: "documented response example", fields: `"field-amount":"1","field-cash-amount":"99.5","field-fees":"0.1"`},
		{name: "documented response table", fields: `"filled-amount":"1","filled-cash-amount":"99.5","filled-fees":"0.1"`},
	} {
		t.Run("spot "+tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders", `{"status":"ok","data":[{"id":1,"symbol":"btcusdt","amount":"2","price":"100","created-at":1604367611263,"finished-at":1604367700000,"type":"buy-limit","state":"partial-canceled",`+tc.fields+`}]}`, func(r *http.Request) {
				assert.Equal(t, "partial-canceled,filled,canceled", r.URL.Query().Get("states"), "history should request every final state")
			})
			orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{btcusdtPair}})
			require.NoError(t, err, "spot history must decode either documented field spelling")
			require.Len(t, orders, 1, "spot history must return one order")
			assert.Equal(t, 1.0, orders[0].ExecutedAmount, "executed amount should match")
			assert.Equal(t, 1.0, orders[0].RemainingAmount, "remaining amount should exclude executions")
			assert.Equal(t, 99.5, orders[0].Cost, "cost should match the executed quote amount")
			assert.Equal(t, 0.1, orders[0].Fee, "fee should match")
			assert.Equal(t, currency.USDT, orders[0].CostAsset, "spot turnover should use the quote currency")
			assert.Equal(t, time.UnixMilli(1604367700000), orders[0].CloseTime, "close time should use the completion timestamp")
		})
	}
	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		getOrdersRequest := order.MultiOrderRequest{
			AssetType: asset.Spot,
			Type:      order.AnyType,
			Side:      order.AnySide,
		}
		_, err := e.GetOrderHistory(t.Context(), &getOrdersRequest)
		require.ErrorContains(t, err, "currency must be supplied", "GetOrderHistory must require a currency pair for spot")

		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name        string
			pair        currency.Pair
			asset       asset.Item
			expectedErr error
		}
		testCases := []testCase{
			{name: "spot", pair: btcusdtPair, asset: asset.Spot, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "futures", pair: btccwPair, asset: asset.Futures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "unsupported asset", pair: btcusdtPair, asset: asset.Binary, expectedErr: asset.ErrNotSupported},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{
					Type:      order.AnyType,
					Pairs:     []currency.Pair{tt.pair},
					AssetType: tt.asset,
					Side:      order.AnySide,
					StartTime: time.Now().AddDate(0, 0, -1),
					EndTime:   time.Now(),
				})
				require.ErrorIs(t, err, tt.expectedErr, "GetOrderHistory must return the expected branch error")
			})
		}
	})
	type contractHistoryCase struct {
		name     string
		item     asset.Item
		pair     currency.Pair
		path     string
		contract string
	}
	for _, tc := range []contractHistoryCase{
		{
			name:     "coin margined futures",
			item:     asset.CoinMarginedFutures,
			pair:     btcusdPair,
			path:     "/swap-api/v3/swap_hisorders",
			contract: "BTC-USD",
		},
		{
			name:     "delivery futures",
			item:     asset.Futures,
			pair:     btccwPair,
			path:     "/api/v3/contract_hisorders",
			contract: "BTC_CW",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			startTime := time.Now().UTC().Add(-7 * 24 * time.Hour).Truncate(time.Second)
			var cursorsMu sync.Mutex
			var cursors []uint64
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tc.path, r.URL.Path, "history endpoint path should match")
				var requestBody struct {
					FromID uint64 `json:"from_id"`
					Direct string `json:"direct"`
					Limit  uint64 `json:"limit"`
				}
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&requestBody), "request body should decode") {
					http.Error(w, "invalid body", http.StatusBadRequest)
					return
				}
				assert.Equal(t, pageDirectionNext, requestBody.Direct, "history pagination should move forwards")
				assert.Equal(t, uint64(50), requestBody.Limit, "history should request 50 orders at a time")
				cursorsMu.Lock()
				cursors = append(cursors, requestBody.FromID)
				calls := len(cursors)
				cursorsMu.Unlock()
				var first, last int
				switch {
				case calls == 1 && requestBody.FromID == 0:
					first, last = 50, 1
				case calls == 2 && requestBody.FromID == 50:
					first, last = 51, 50
				default:
					http.Error(w, "unexpected history cursor", http.StatusBadRequest)
					return
				}
				entries := make([]map[string]any, 0, first-last+1)
				for queryID := first; queryID >= last; queryID-- {
					entries = append(entries, map[string]any{
						"fee": -0.1, "query_id": queryID, "order_id": queryID, "order_id_str": strconv.Itoa(queryID),
						"contract_code": tc.contract, "direction": "buy", "order_price_type": 6, "status": 6,
						"create_date": startTime.Add(time.Duration(queryID) * time.Second).UnixMilli(),
					})
				}
				assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": entries}), "history response should encode")
			}))
			orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{
				Type:      order.AnyType,
				Pairs:     []currency.Pair{tc.pair},
				AssetType: tc.item,
				Side:      order.AnySide,
				StartTime: startTime,
				EndTime:   startTime.Add(24 * time.Hour),
			})
			require.NoError(t, err, "GetOrderHistory must not error")
			require.Len(t, orders, 51, "all unique orders must be returned")
			expectedIDs := make([]string, 0, 51)
			for id := 50; id >= 1; id-- {
				expectedIDs = append(expectedIDs, strconv.Itoa(id))
			}
			expectedIDs = append(expectedIDs, "51")
			for i, detail := range orders {
				assert.Equal(t, expectedIDs[i], detail.OrderID, "orders should retain page ordering and skip the repeated boundary")
				assert.Equal(t, 0.1, detail.Fee, "history fees should use GCT charge signs")
			}
			assert.Equal(t, order.PostOnly, orders[0].TimeInForce, "numeric history type should retain post-only protection")
			cursorsMu.Lock()
			defer cursorsMu.Unlock()
			assert.Equal(t, []uint64{0, 50}, cursors, "the highest first-page query ID should be used for the next page")
		})
	}
	t.Run("USDT margined futures", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int64
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v5/trade/order/history", r.URL.Path, "history endpoint path should match")
			assert.Equal(t, "next", r.URL.Query().Get("direct"), "history pagination should move forwards")
			start, err := strconv.ParseInt(r.URL.Query().Get("start_time"), 10, 64)
			if !assert.NoError(t, err, "history start time should be valid") {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			end, err := strconv.ParseInt(r.URL.Query().Get("end_time"), 10, 64)
			if !assert.NoError(t, err, "history end time should be valid") {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			assert.LessOrEqual(t, end-start, int64(48*time.Hour/time.Millisecond), "V5 history windows should not exceed 48 hours")
			calls.Add(1)
			if r.URL.Query().Get("margin_mode") == "cross" {
				_, _ = w.Write([]byte(`{"code":200,"data":[{"id":"1","contract_code":"BTC-USDT","order_id":"1","side":"buy","type":"limit","state":"filled","time_in_force":"rpi","margin_mode":"cross","price":"100","volume":"2","trade_volume":"1"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":[]}`))
		}))
		startTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
		orders, err := h.GetOrderHistory(t.Context(), &order.MultiOrderRequest{
			Type:      order.AnyType,
			Pairs:     currency.Pairs{btcusdtPair},
			AssetType: asset.USDTMarginedFutures,
			Side:      order.AnySide,
			StartTime: startTime,
			EndTime:   startTime.Add(49 * time.Hour),
		})
		require.NoError(t, err, "GetOrderHistory must not error")
		require.Len(t, orders, 1, "one historical order must be returned")
		assert.Equal(t, "1", orders[0].OrderID, "order ID should match")
		assert.Equal(t, int64(4), calls.Load(), "each history window should query cross and isolated margin modes")
	})
	t.Run("error after a page returns no orders", func(t *testing.T) {
		t.Parallel()
		rows := make([]string, 50)
		for i := range rows {
			id := strconv.Itoa(771043577949732864 + i)
			rows[i] = `{"query_id":` + strconv.Itoa(111000+i) + `,"order_id":` + id + `,"contract_code":"THETA-USD","symbol":"THETA","lever_rate":20,"direction":"buy","offset":"open","volume":1,"price":0.6,"create_date":1603872714279,"order_price_type":6,"status":3,"order_id_str":"` + id + `","fee_asset":"THETA"}`
		}
		ex := pagedContractOrdersExchange(t, `{"code":200,"msg":"","data":[`+strings.Join(rows, ",")+`],"ts":1604312615051}`)
		result, err := ex.GetOrderHistory(t.Context(), &order.MultiOrderRequest{AssetType: asset.CoinMarginedFutures, Pairs: currency.Pairs{currency.NewPairWithDelimiter("THETA", "USD", "-")}, Type: order.AnyType, Side: order.AnySide})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetOrderHistory must return HTX's refusal of a later page")
		assert.Nil(t, result, "GetOrderHistory should return no orders with the error")
	})
}

func TestGetOrderHistoryWindows(t *testing.T) {
	t.Parallel()
	for _, startOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("incomplete interval startOnly=%t", startOnly), func(t *testing.T) {
			t.Parallel()
			start, end := time.Time{}, time.Now()
			if startOnly {
				start, end = end, start
			}
			_, err := getOrderHistoryWindows(start, end, 90*24*time.Hour)
			require.ErrorIs(t, err, errInvalidCreateDate, "history windows must require both interval bounds")
		})
	}
	t.Run("spot maximum span", func(t *testing.T) {
		t.Parallel()
		const maxSpan = 180 * 24 * time.Hour
		start := time.Now().UTC().Add(-maxSpan).Truncate(time.Second)
		windows, err := getOrderHistoryWindows(start, start.Add(maxSpan), maxSpan)
		require.NoError(t, err, "spot history must accept the full supported span")
		require.Len(t, windows, 90, "spot history must split 180 days into 48-hour windows")
		assert.Equal(t, start.Add(maxSpan), windows[89].end, "the final window should include the requested end")
		_, err = getOrderHistoryWindows(start, start.Add(maxSpan+time.Millisecond), maxSpan)
		require.ErrorIs(t, err, errInvalidCreateDate, "spot history must reject a span exceeding its limit")
	})
	for _, span := range []time.Duration{48 * time.Hour, 48*time.Hour + time.Millisecond, 96*time.Hour + 2*time.Millisecond} {
		t.Run(span.String(), func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
			windows, err := getOrderHistoryWindows(start, start.Add(span), 90*24*time.Hour)
			require.NoError(t, err, "windows must succeed")
			for i, window := range windows {
				assert.True(t, window.start.Before(window.end), "each window should have a positive duration")
				if i > 0 {
					assert.Equal(t, windows[i-1].end, window.start, "windows should share boundaries")
				}
			}
			assert.Equal(t, start.Add(span), windows[len(windows)-1].end, "windows should cover the full requested range")
		})
	}
	t.Run("equal times", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		_, err := getOrderHistoryWindows(now, now, 90*24*time.Hour)
		require.ErrorIs(t, err, common.ErrStartEqualsEnd, "equal dates must be rejected")
	})
	startTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(5 * 24 * time.Hour)
	windows, err := getOrderHistoryWindows(startTime, endTime, 90*24*time.Hour)
	require.NoError(t, err, "getOrderHistoryWindows must not error")
	require.Len(t, windows, 3, "five days must be split into three windows")
	for x := range windows {
		assert.LessOrEqual(t, windows[x].end.Sub(windows[x].start), 48*time.Hour, "each window should be at most 48 hours")
	}
	assert.Equal(t, startTime, windows[0].start, "first window should preserve the requested start")
	assert.Equal(t, endTime, windows[len(windows)-1].end, "last window should preserve the requested end")
	assert.Equal(t, windows[0].end, windows[1].start, "adjacent ranges should be contiguous")

	windows, err = getOrderHistoryWindows(time.Time{}, time.Time{}, 90*24*time.Hour)
	require.NoError(t, err, "getOrderHistoryWindows must accept an unspecified interval")
	require.Len(t, windows, 1, "an unspecified interval must produce one request")
	assert.True(t, windows[0].start.IsZero(), "unspecified start should remain zero")
	assert.True(t, windows[0].end.IsZero(), "unspecified end should remain zero")

	_, err = getOrderHistoryWindows(endTime, startTime, 90*24*time.Hour)
	require.ErrorIs(t, err, common.ErrStartAfterEnd, "getOrderHistoryWindows must reject reversed intervals")
	_, err = getOrderHistoryWindows(startTime, startTime.Add(91*24*time.Hour), 90*24*time.Hour)
	require.ErrorIs(t, err, errInvalidCreateDate, "getOrderHistoryWindows must reject intervals over 90 days")
}

func TestCancelAllDirection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		side order.Side
		exp  string
	}{
		{side: order.UnknownSide},
		{side: order.AnySide},
		{side: order.Buy, exp: "buy"},
		{side: order.Bid, exp: "buy"},
		{side: order.Long, exp: "buy"},
		{side: order.Sell, exp: "sell"},
		{side: order.Ask, exp: "sell"},
		{side: order.Short, exp: "sell"},
	} {
		t.Run(tc.side.String(), func(t *testing.T) {
			t.Parallel()
			direction, err := cancelAllDirection(tc.side)
			require.NoError(t, err, "cancelAllDirection must not error")
			assert.Equal(t, tc.exp, direction, "cancelAllDirection should return HTX's order side")
		})
	}
	t.Run("invalid side", func(t *testing.T) {
		t.Parallel()
		_, err := cancelAllDirection(order.ClosePosition)
		require.ErrorIs(t, err, order.ErrSideIsInvalid, "cancelAllDirection must reject a side HTX can't cancel by")
	})
}

func TestCancelAllOrders(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		accountID := "178211"
		if !mockTests {
			placeLiveSpotOrder(t)
			accountID = strconv.FormatUint(liveSpotOrderRequest(t).AccountID, 10)
		}
		_, err := e.CancelAllOrders(t.Context(), &order.Cancel{AssetType: asset.Spot, Pair: btcusdtPair, AccountID: accountID})
		if mockTests {
			// The replay answers every request with HTX's documented reply, whose next order to cancel stays the same
			require.ErrorIs(t, err, errOrderCancellationFailed, "CancelAllOrders must stop once HTX leaves the same order next")
			return
		}
		require.NoError(t, err, "CancelAllOrders must cancel the pair's open orders")
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
		side order.Side
		exp  map[string]string
	}{
		{
			a: asset.CoinMarginedFutures, pair: btcusdPair,
			exp: map[string]string{"769851022939828224": htxStatusSuccess, "770281496367714304": htxStatusSuccess, "771038739454672896": htxStatusSuccess},
		},
		{
			a: asset.USDTMarginedFutures, pair: testV5ContractCode, side: order.Buy,
			exp: map[string]string{
				"1329854624258510848": htxStatusSuccess, "1329854624317231104": htxStatusSuccess, "1329854624434671616": htxStatusSuccess,
				"1329854624686329856": htxStatusSuccess, "1329854624824741888": htxStatusSuccess,
			},
		},
		{
			a: asset.Futures, pair: documentedDeliveryContract, side: order.Buy,
			exp: map[string]string{"773120045672095744": htxStatusSuccess, "773120045684678656": htxStatusSuccess},
		},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			if !mockTests {
				placed := liveTestOrder(t, tc.a)
				result, err := e.CancelAllOrders(t.Context(), &order.Cancel{AssetType: tc.a, Pair: placed.Pair, Side: order.Buy})
				require.NoError(t, err, "CancelAllOrders must not error")
				assert.Equal(t, htxStatusSuccess, result.Status[placed.OrderID], "CancelAllOrders should cancel the open order")
				return
			}
			result, err := e.CancelAllOrders(t.Context(), &order.Cancel{AssetType: tc.a, Pair: tc.pair, Side: tc.side})
			require.NoError(t, err, "CancelAllOrders must not error")
			assert.Equal(t, order.CancelAllResponse{Status: tc.exp}, result, "CancelAllOrders should report each order HTX cancelled")
		})
	}
	for _, tc := range []struct {
		name      string
		asset     asset.Item
		side      order.Side
		direction string
		reply     string
		err       error
		status    map[string]string
	}{
		{
			name:      "delivery orders on one side",
			side:      order.Sell,
			direction: "sell",
			reply:     `{"status":"ok","data":{"errors":[{"order_id":"768883002062228992","err_code":1061,"err_msg":"` + missingOrderMessage + `"}],"successes":"768883002062228993"},"ts":1604302485505}`,
			status:    map[string]string{"768883002062228992": "fail: " + missingOrderMessage, "768883002062228993": htxStatusSuccess},
		},
		{
			name:   "delivery pair without open orders",
			reply:  `{"status":"error","err_code":1051,"err_msg":"No cancellable orders.","ts":1604302485505}`,
			status: map[string]string{},
		},
		{
			name:      "coin-margined orders on one side",
			asset:     asset.CoinMarginedFutures,
			side:      order.Buy,
			direction: "buy",
			reply:     `{"status":"ok","data":{"errors":[{"order_id":"770434885714452480","err_code":1071,"err_msg":"Repeated withdraw."}],"successes":"770434885714452481"},"ts":1604372201138}`,
			status:    map[string]string{"770434885714452480": "fail: Repeated withdraw.", "770434885714452481": htxStatusSuccess},
		},
		{
			name:   "coin-margined contract without open orders",
			asset:  asset.CoinMarginedFutures,
			reply:  `{"status":"error","err_code":1051,"err_msg":"No cancellable orders.","ts":1604372201138}`,
			status: map[string]string{},
		},
		{
			name:  "delivery cancellation refused",
			reply: `{"status":"error","err_code":1032,"err_msg":"Abnormal service.","ts":1604302485505}`,
			err:   request.ErrAuthRequestFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, pair, path, exp := asset.Futures, currency.NewPair(currency.BTC, currency.NewCode("261127")), "/api/v1/contract_cancelall", map[string]any{"symbol": "BTC", "contract_code": "BTC261127"}
			if tc.asset == asset.CoinMarginedFutures {
				a, pair, path, exp = tc.asset, btcusdPair, "/swap-api/v1/swap_cancelall", map[string]any{"contract_code": "BTC-USD"}
			}
			if tc.direction != "" {
				exp["direction"] = tc.direction
			}
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, path, r.URL.Path, "cancel-all should cancel the contract's orders")
				var body map[string]any
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the cancellation body should decode") {
					assert.Equal(t, exp, body, "cancel-all should name the contract and the side to cancel")
				}
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.CancelAllOrders(t.Context(), &order.Cancel{AssetType: a, Pair: pair, Side: tc.side})
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "CancelAllOrders must return HTX's refusal")
				return
			}
			require.NoError(t, err, "CancelAllOrders must not error")
			assert.Equal(t, tc.status, result.Status, "CancelAllOrders should report each order HTX answered for")
		})
	}
	for _, tc := range []struct {
		name     string
		replies  []string
		requests int
		err      error
	}{
		{
			name:     "spot orders over one request",
			replies:  []string{`{"status":"ok","data":{"success-count":100,"failed-count":0,"next-id":5454600}}`, `{"status":"ok","data":{"success-count":3,"failed-count":0,"next-id":-1}}`},
			requests: 2,
		},
		{
			name:     "spot orders failing to cancel",
			replies:  []string{`{"status":"ok","data":{"success-count":98,"failed-count":2,"next-id":5454600}}`},
			requests: 1,
			err:      errOrderCancellationFailed,
		},
		{
			name:     "spot orders leaving the same next order open",
			replies:  []string{`{"status":"ok","data":{"success-count":100,"failed-count":0,"next-id":5454600}}`, `{"status":"ok","data":{"success-count":100,"failed-count":0,"next-id":5454600}}`},
			requests: 2,
			err:      errOrderCancellationFailed,
		},
		{
			name:     "spot orders no longer cancelled",
			replies:  []string{`{"status":"ok","data":{"success-count":100,"failed-count":0,"next-id":5454600}}`, `{"status":"ok","data":{"success-count":0,"failed-count":0,"next-id":5454600}}`},
			requests: 2,
			err:      errOrderCancellationFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int64
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/order/orders/batchCancelOpenOrders", r.URL.Path, "spot cancel-all should cancel open orders in batches")
				n := int(requests.Add(1))
				if !assert.LessOrEqual(t, n, len(tc.replies), "spot cancel-all should stop when HTX reports no open orders left") {
					return
				}
				_, err := w.Write([]byte(tc.replies[n-1]))
				assert.NoError(t, err, "Write should not error")
			}))
			_, err := ex.CancelAllOrders(t.Context(), &order.Cancel{AssetType: asset.Spot, Pair: btcusdtPair, AccountID: "178211"})
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "CancelAllOrders must report orders left open")
			} else {
				require.NoError(t, err, "CancelAllOrders must not error")
			}
			assert.Equal(t, int64(tc.requests), requests.Load(), "CancelAllOrders should cancel until HTX reports no open orders")
		})
	}
	type testCase struct {
		name, response string
		wantErr        error
	}
	for _, tc := range []testCase{
		{name: "API rejection", response: `{"code":400,"message":"cancel unavailable"}`, wantErr: request.ErrAuthRequestFailed},
		{name: "null response", response: `null`, wantErr: errExpectedResponseBody},
	} {
		t.Run("USDT fanout after "+tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var requested []string
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method, "cancel-all should use POST")
				assert.Equal(t, "/v5/trade/cancel_all_orders", r.URL.Path, "cancel-all endpoint should match")
				var payload V5CancelAllOrdersRequest
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "cancel request should decode") {
					return
				}
				mu.Lock()
				requested = append(requested, payload.ContractCode)
				mu.Unlock()
				if payload.ContractCode == "BTC-USDT" {
					_, _ = w.Write([]byte(tc.response))
					return
				}
				_, _ = w.Write([]byte(`{"code":200,"data":[{"order_id":"8"},{"client_order_id":"77","code":200},{"order_id":"9","code":1061,"message":"not found"}]}`))
			}))
			pairs := currency.Pairs{btcusdtPair, currency.NewPair(currency.ETH, currency.USDT), currency.NewPair(currency.LTC, currency.USDT)}
			require.NoError(t, h.SetPairs(pairs, asset.USDTMarginedFutures, false), "available pairs must include the disabled pair")
			require.NoError(t, h.SetPairs(pairs[:2], asset.USDTMarginedFutures, true), "only the first two pairs must be enabled")
			response, err := h.CancelAllOrders(t.Context(), &order.Cancel{AssetType: asset.USDTMarginedFutures})
			require.ErrorIs(t, err, tc.wantErr, "cancel-all must retain the failed request")
			assert.Equal(t, map[string]string{"8": htxStatusSuccess, "9": "not found"}, response.Status, "later cancellations should retain every acknowledgement carrying an order ID")
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, []string{"BTC-USDT", "ETH-USDT"}, requested, "cancel-all should attempt every enabled pair after a failure")
		})
	}
	for _, tc := range []struct {
		name    string
		side    order.Side
		want    string
		wantErr error
	}{
		{name: "unset"},
		{name: "any", side: order.AnySide},
		{name: "buy", side: order.Buy, want: "buy"},
		{name: "bid", side: order.Bid, want: "buy"},
		{name: "long", side: order.Long, want: "buy"},
		{name: "sell", side: order.Sell, want: "sell"},
		{name: "ask", side: order.Ask, want: "sell"},
		{name: "short", side: order.Short, want: "sell"},
		{name: "buy and sell", side: order.Buy | order.Sell, wantErr: order.ErrSideIsInvalid},
		{name: "bid and ask", side: order.Bid | order.Ask, wantErr: order.ErrSideIsInvalid},
		{name: "invalid", side: order.Side(1 << 31), wantErr: order.ErrSideIsInvalid},
	} {
		for _, target := range []struct {
			name      string
			pair      currency.Pair
			contracts []string
		}{
			{name: "named pair", pair: btcusdtPair, contracts: []string{"BTC-USDT"}},
			{name: "enabled pairs", contracts: []string{"BTC-USDT", "ETH-USDT"}},
		} {
			t.Run("USDT side "+tc.name+" for "+target.name, func(t *testing.T) {
				t.Parallel()
				var mu sync.Mutex
				var sent []map[string]any
				h := newReplyServerExchange(t, http.MethodPost, "/v5/trade/cancel_all_orders", `{"code":200,"data":[{"order_id":"8"}]}`, func(r *http.Request) {
					var payload map[string]any
					if assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "cancel request should decode") {
						mu.Lock()
						sent = append(sent, payload)
						mu.Unlock()
					}
				})
				pairs := currency.Pairs{btcusdtPair, currency.NewPair(currency.ETH, currency.USDT), currency.NewPair(currency.LTC, currency.USDT)}
				require.NoError(t, h.SetPairs(pairs, asset.USDTMarginedFutures, false), "available pairs must include the disabled contract")
				require.NoError(t, h.SetPairs(pairs[:2], asset.USDTMarginedFutures, true), "only the requested contracts must be enabled")
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				_, err := h.CancelAllOrders(ctx, &order.Cancel{AssetType: asset.USDTMarginedFutures, Pair: target.pair, Side: tc.side})
				mu.Lock()
				requests := slices.Clone(sent)
				mu.Unlock()
				if tc.wantErr != nil {
					require.ErrorIs(t, err, tc.wantErr, "unsupported sides must be rejected")
					assert.Empty(t, requests, "invalid sides should be rejected before contacting HTX")
					return
				}
				require.NoError(t, err, "supported sides must cancel successfully")
				require.Len(t, requests, len(target.contracts), "cancel-all must request each target contract once")
				for i, payload := range requests {
					assert.Equal(t, target.contracts[i], payload["contract_code"], "cancel-all should retain contract scope")
					if tc.want == "" {
						assert.NotContains(t, payload, "side", "an unrestricted request should omit the side filter")
					} else {
						assert.Equal(t, tc.want, payload["side"], "every contract should retain the requested side filter")
					}
					assert.NotContains(t, payload, "position_side", "an order side should not restrict the position side")
				}
			})
		}
	}
	type cancellationRequestCase struct {
		name     string
		item     asset.Item
		pair     currency.Pair
		path     string
		response string
		want     map[string]string
	}
	for _, tc := range []cancellationRequestCase{
		{
			name: "coin margined", item: asset.CoinMarginedFutures, pair: btcusdPair, path: "/swap-api/v1/swap_cancelall",
			response: `{"status":"ok","data":{"errors":[{"order_id":"9","err_code":1061,"err_msg":"not found"}],"successes":"8"},"ts":1700000000000}`,
			want:     map[string]string{"8": htxStatusSuccess, "9": "fail: not found"},
		},
		{
			name: "delivery", item: asset.Futures, pair: currency.NewPair(currency.BTC, currency.NewCode("261016")), path: "/api/v1/contract_cancelall",
			response: `{"status":"ok","data":{"errors":[{"order_id":"9","err_code":1061,"err_msg":"not found"}],"successes":"8"},"ts":1700000000000}`,
			want:     map[string]string{"8": htxStatusSuccess, "9": "fail: not found"},
		},
		{
			name: "USDT margined", item: asset.USDTMarginedFutures, pair: btcusdtPair, path: "/v5/trade/cancel_all_orders",
			response: `{"code":200,"data":[{"order_id":"8","code":200,"message":"Success"},{"order_id":"9","code":1061,"message":"not found"}]}`,
			want:     map[string]string{"8": htxStatusSuccess, "9": "not found"},
		},
	} {
		for _, allPairs := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: " pair", true: " all pairs"}[allPairs], func(t *testing.T) {
				t.Parallel()
				var requested []string
				h := newReplyServerExchange(t, http.MethodPost, tc.path, tc.response, func(r *http.Request) {
					var payload map[string]any
					if assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "cancel-all payload should decode") {
						code, ok := payload["contract_code"].(string)
						assert.True(t, ok, "cancel-all should explicitly restrict the contract")
						requested = append(requested, code)
					}
				})
				otherPair := currency.NewPair(currency.ETH, tc.pair.Quote)
				pairs := currency.Pairs{tc.pair, otherPair}
				require.NoError(t, h.SetPairs(pairs, tc.item, false), "both contracts must be available")
				require.NoError(t, h.SetPairs(pairs, tc.item, true), "both contracts must be enabled")
				cancel := &order.Cancel{Exchange: h.Name, AssetType: tc.item, Pair: tc.pair}
				if allPairs {
					cancel.Pair = currency.EMPTYPAIR
				}
				resp, err := h.CancelAllOrders(t.Context(), cancel)
				require.NoError(t, err, "cancel-all must not error")
				assert.Equal(t, tc.want, resp.Status, "cancel-all should report failed cancellations as failures")
				expectedCode, err := h.FormatSymbol(tc.pair, tc.item)
				require.NoError(t, err, "selected contract must format")
				expected := []string{expectedCode}
				if allPairs {
					otherCode, err := h.FormatSymbol(otherPair, tc.item)
					require.NoError(t, err, "other contract must format")
					expected = append(expected, otherCode)
				}
				assert.Equal(t, expected, requested, "explicit-pair cancellation should never cancel another enabled contract")
			})
		}
	}
	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelAllOrders(t.Context(), nil)
		require.ErrorIs(t, err, order.ErrCancelOrderIsNil, "CancelAllOrders must reject nil cancellations")

		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name        string
			pair        currency.Pair
			asset       asset.Item
			expectedErr error
		}
		testCases := []testCase{
			{name: "spot", pair: btcusdtPair, asset: asset.Spot, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "futures", pair: btccwPair, asset: asset.Futures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "unsupported asset", pair: btcusdtPair, asset: asset.Binary, expectedErr: asset.ErrNotSupported},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.CancelAllOrders(t.Context(), &order.Cancel{
					OrderID:   "1",
					Pair:      tt.pair,
					AssetType: tt.asset,
				})
				require.ErrorIs(t, err, tt.expectedErr, "CancelAllOrders must return the expected branch error")
			})
		}
	})
	type cancellationResponseCase struct {
		name     string
		path     string
		cancel   order.Cancel
		response string
	}
	for _, tt := range []cancellationResponseCase{
		{
			name: "spot acknowledgement", path: "/v1/order/orders/batchCancelOpenOrders",
			cancel:   order.Cancel{AccountID: "1", Pair: btcusdtPair, AssetType: asset.Spot},
			response: `{"status":"ok","data":{"success-count":1,"failed-count":0,"next-id":-1}}`,
		},
		{
			name: "coin margined futures acknowledgement", path: "/swap-api/v1/swap_cancelall",
			cancel:   order.Cancel{Pair: btcusdPair, AssetType: asset.CoinMarginedFutures},
			response: `{"status":"ok","data":{"successes":"1","errors":[]}}`,
		},
		{
			name: "USDT margined futures acknowledgement", path: "/v5/trade/cancel_all_orders",
			cancel:   order.Cancel{Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures},
			response: `{"code":200,"data":[{"order_id":"1"}]}`,
		},
		{
			name: "delivery futures acknowledgement", path: "/api/v1/contract_cancelall",
			cancel:   order.Cancel{Pair: btccwPair, AssetType: asset.Futures},
			response: `{"status":"ok","data":{"successes":"1","errors":[]}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, tt.path, tt.response, nil)
			resp, err := h.CancelAllOrders(t.Context(), &tt.cancel)
			require.NoError(t, err, "CancelAllOrders must not error")
			if tt.cancel.AssetType != asset.Spot {
				assert.Equal(t, htxStatusSuccess, resp.Status["1"], "cancellation status should indicate success")
			}
		})
	}

	t.Run("spot fanout combines errors and attempts every pair", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		h := newReplyServerExchange(t, http.MethodPost, "/v1/order/orders/batchCancelOpenOrders", `{"status":"ok","data":{"success-count":0,"failed-count":1}}`, func(*http.Request) {
			calls.Add(1)
		})
		pairs := currency.Pairs{btcusdtPair, currency.NewPair(currency.ETH, currency.USDT)}
		require.NoError(t, h.SetPairs(pairs, asset.Spot, false), "available spot pairs must be set")
		require.NoError(t, h.SetPairs(pairs, asset.Spot, true), "enabled spot pairs must be set")
		_, err := h.CancelAllOrders(t.Context(), &order.Cancel{AccountID: "1", AssetType: asset.Spot})
		require.ErrorIs(t, err, errOrderCancellationFailed, "CancelAllOrders must retain cancellation failures")
		assert.Equal(t, int32(2), calls.Load(), "CancelAllOrders should attempt every enabled pair")
	})
}

// candleTestWindow returns the interval and window the candle tests ask an asset for: daily candles for spot, which HTX
// counts back from the latest, and hourly candles for the contracts. Mock tests ask for the window the recordings hold
// and live tests for the latest complete candles
func candleTestWindow(a asset.Item) (interval kline.Interval, start, end time.Time) {
	interval, end = kline.OneHour, time.Now().UTC().Truncate(time.Hour)
	if mockTests {
		end = time.Date(2026, time.November, 22, 5, 0, 0, 0, time.UTC)
	}
	if a == asset.Spot {
		interval, end = kline.OneDay, end.Truncate(24*time.Hour)
		return interval, end.AddDate(0, 0, -4), end
	}
	return interval, end.Add(-5 * time.Hour), end
}

// assertLiveCandles checks live candles are for the pair, asset and interval, each one inside the window with prices
func assertLiveCandles(t *testing.T, result *kline.Item, pair currency.Pair, a asset.Item, interval kline.Interval, start, end time.Time) {
	t.Helper()
	require.NotNil(t, result, "the candles must be returned")
	assert.True(t, result.Pair.Equal(pair), "the candles should be for the requested pair")
	assert.Equal(t, a, result.Asset, "the candles should be for the requested asset")
	assert.Equal(t, interval, result.Interval, "the candles should be for the requested interval")
	require.NotEmpty(t, result.Candles, "the window's candles must be returned")
	for _, c := range result.Candles {
		assert.Falsef(t, c.Time.Before(start) || !c.Time.Before(end), "the candle at %s should be inside the window", c.Time)
		assert.Positivef(t, c.Close, "the candle at %s should have a closing price", c.Time)
	}
}

func TestCandleTestWindow(t *testing.T) {
	t.Parallel()
	for a, candles := range map[asset.Item]uint64{asset.Spot: 4, asset.Futures: 5} {
		t.Run(a.String(), func(t *testing.T) {
			t.Parallel()
			interval, start, end := candleTestWindow(a)
			assert.Equal(t, end.Truncate(interval.Duration()), end, "the window should end where a candle starts")
			assert.Equal(t, candles, kline.TotalCandlesPerInterval(start, end, interval), "the window should hold the candles asked for")
		})
	}
}

// expectedHistoricCandles returns the candles an exchange returns for the test window from the recorded derivative
// replies, by asset, with their volume in the base currency
func expectedHistoricCandles(exchangeName string) map[asset.Item]*kline.Item {
	return map[asset.Item]*kline.Item{
		asset.CoinMarginedFutures: {
			Exchange: exchangeName,
			Pair:     currency.NewPairWithDelimiter("BTC", "USD", "-"),
			Asset:    asset.CoinMarginedFutures,
			Interval: kline.OneHour,
			Candles: []kline.Candle{
				{
					Time:   time.Unix(1795305600, 0),
					Open:   60108.3,
					High:   60265.4,
					Low:    60101.5,
					Close:  60103.5,
					Volume: 1.080024456098874,
				},
				{
					Time:   time.Unix(1795309200, 0),
					Open:   60101.7,
					High:   60119.6,
					Low:    59848.7,
					Close:  60049.7,
					Volume: 1.209021459196586,
				},
				{
					Time:   time.Unix(1795312800, 0),
					Open:   60049.6,
					High:   60049.6,
					Low:    59380.9,
					Close:  59386.9,
					Volume: 1.3060675675443472,
				},
				{
					Time:   time.Unix(1795316400, 0),
					Open:   59387.4,
					High:   59513.6,
					Low:    59087.4,
					Close:  59290.5,
					Volume: 1.7253440363698698,
				},
				{
					Time:   time.Unix(1795320000, 0),
					Open:   59281.8,
					High:   59547.1,
					Low:    59133.1,
					Close:  59216,
					Volume: 1.4401181347600727,
				},
			},
		},
		asset.USDTMarginedFutures: {
			Exchange: exchangeName,
			Pair:     currency.NewPairWithDelimiter("BTC", "USDT", "-"),
			Asset:    asset.USDTMarginedFutures,
			Interval: kline.OneHour,
			Candles: []kline.Candle{
				{
					Time:        time.Unix(1795305600, 0),
					Open:        60177.5,
					High:        60314.4,
					Low:         60120.4,
					Close:       60172.9,
					Volume:      64.584,
					QuoteVolume: 3889920.9434,
				},
				{
					Time:        time.Unix(1795309200, 0),
					Open:        60172.9,
					High:        60213.9,
					Low:         59981.6,
					Close:       60076,
					Volume:      73.35,
					QuoteVolume: 4409358.6398,
				},
				{
					Time:        time.Unix(1795312800, 0),
					Open:        60082.3,
					High:        60148.8,
					Low:         59390.8,
					Close:       59469.3,
					Volume:      293.23,
					QuoteVolume: 17485199.648,
				},
				{
					Time:        time.Unix(1795316400, 0),
					Open:        59463,
					High:        59572.9,
					Low:         59106.1,
					Close:       59325.5,
					Volume:      253.242,
					QuoteVolume: 15017776.1362,
				},
				{
					Time:        time.Unix(1795320000, 0),
					Open:        59322,
					High:        59637.9,
					Low:         59161.1,
					Close:       59290.9,
					Volume:      199.756,
					QuoteVolume: 11862088.069,
				},
			},
		},
		asset.Futures: {
			Exchange: exchangeName,
			Pair:     currency.NewPair(currency.BTC, currency.NewCode("261127")),
			Asset:    asset.Futures,
			Interval: kline.OneHour,
			Candles: []kline.Candle{
				{
					Time:   time.Unix(1795305600, 0),
					Open:   60174.05,
					High:   60317.05,
					Low:    60132.05,
					Close:  60180.35,
					Volume: 0.29880364695977657,
				},
				{
					Time:   time.Unix(1795309200, 0),
					Open:   60165.85,
					High:   60216.45,
					Low:    59988.85,
					Close:  60076.35,
					Volume: 0.2594335226774579,
				},
				{
					Time:   time.Unix(1795312800, 0),
					Open:   60133.45,
					High:   60145.95,
					Low:    59438.45,
					Close:  59469.25,
					Volume: 0.26438140017950845,
				},
				{
					Time:   time.Unix(1795316400, 0),
					Open:   59491.85,
					High:   59546.35,
					Low:    59118.05,
					Close:  59353.05,
					Volume: 0.2867263722394563,
				},
				{
					Time:   time.Unix(1795320000, 0),
					Open:   59335.75,
					High:   59557.05,
					Low:    59187.95,
					Close:  59328.55,
					Volume: 0.2830236736093038,
				},
			},
		},
	}
}

func TestGetHistoricCandles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
	}{
		{a: asset.Spot, pair: btcusdtPair},
		{a: asset.CoinMarginedFutures, pair: btcusdPair},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair},
		{a: asset.Futures},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			if mockTests && tc.a == asset.Spot {
				t.Skip("GetKlineRequest counts a spot window's 4 hour candles up to the wall clock, so a recorded window passes HTX's 2000 candle limit within a year")
			}
			ex, pair := e, tc.pair
			if tc.a == asset.Futures {
				pair = deliveryContract(t)
				ex = newDeliveryTestExchange(t, pair)
			}
			interval, start, end := candleTestWindow(tc.a)
			result, err := ex.GetHistoricCandles(t.Context(), pair, tc.a, interval, start, end)
			require.NoErrorf(t, err, "GetHistoricCandles must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, expectedHistoricCandles(ex.Name)[tc.a], result, "GetHistoricCandles should return the window's candles")
				return
			}
			assertLiveCandles(t, result, pair, tc.a, interval, start, end)
		})
	}
	t.Run("USDT margined endpoint", func(t *testing.T) {
		t.Parallel()
		now := time.Now().UTC().Truncate(time.Minute)
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/linear-swap-ex/market/history/kline", r.URL.Path, "USDT-margined kline path should match")
			_, _ = w.Write([]byte(`{"status":"ok","data":[{"id":` + strconv.FormatInt(now.Add(-time.Minute).Unix(), 10) + `,"open":1,"high":2,"low":0.5,"close":1.5,"vol":10}]}`))
		}))
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair}, asset.USDTMarginedFutures, false), "available pair must be set")
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair}, asset.USDTMarginedFutures, true), "enabled pair must be set")
		got, err := h.GetHistoricCandles(t.Context(), btcusdtPair, asset.USDTMarginedFutures, kline.OneMin, now.Add(-2*time.Minute), now)
		require.NoError(t, err, "GetHistoricCandles must not error for USDT-margined futures")
		require.NotEmpty(t, got.Candles, "candles must be returned")
	})
	for _, a := range []asset.Item{asset.Futures, asset.CoinMarginedFutures, asset.USDTMarginedFutures} {
		for _, count := range []int{1999, 2000} {
			t.Run(a.String()+"/"+strconv.Itoa(count), func(t *testing.T) {
				t.Parallel()
				pair, path := btcusdPair, "/swap-ex/market/history/kline"
				switch a {
				case asset.Futures:
					pair, path = btccwPair, "/market/history/kline"
				case asset.USDTMarginedFutures:
					pair, path = btcusdtPair, "/linear-swap-ex/market/history/kline"
				}
				end := time.Now().UTC().Truncate(time.Minute).Add(-24 * time.Hour)
				start := end.Add(-time.Duration(count) * time.Minute)
				h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, path, r.URL.Path, "candles should use the asset endpoint")
					from, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
					assert.NoError(t, err, "from should parse")
					to, err := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
					assert.NoError(t, err, "to should parse")
					assert.Equal(t, start.Unix(), from, "start should remain inclusive")
					assert.Equal(t, end.Unix()-1, to, "exclusive end should convert to inclusive seconds")
					if to-from >= 2000*60 {
						_, _ = w.Write([]byte(`{"status":"error","err-msg":"history kline query with invalid from to"}`))
						return
					}
					data := make([]map[string]any, 0, count)
					for at := from; at <= to; at += 60 {
						data = append(data, map[string]any{"id": at, "open": 10, "close": 10, "high": 10, "low": 10, "vol": 2})
					}
					assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"status": "ok", "data": data}), "candles should encode")
				}))
				require.NoError(t, h.SetPairs(currency.Pairs{pair}, a, false), "candle pair must be available")
				require.NoError(t, h.SetPairs(currency.Pairs{pair}, a, true), "candle pair must be enabled")
				candles, err := h.GetHistoricCandles(t.Context(), pair, a, kline.OneMin, start, end)
				require.NoError(t, err, "maximum candle request must succeed")
				require.Len(t, candles.Candles, count, "exclusive range must contain the requested candles")
				assert.Equal(t, end.Add(-time.Minute), candles.Candles[count-1].Time.UTC(), "last candle should start before exclusive end")
			})
		}
	}
}

func TestGetHistoricCandlesExtended(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		interval, start, end := candleTestWindow(asset.Spot)
		_, err := e.GetHistoricCandlesExtended(t.Context(), btcusdtPair, asset.Spot, interval, start, end)
		require.ErrorIs(t, err, common.ErrFunctionNotSupported, "GetHistoricCandlesExtended must refuse spot candles, which HTX counts back from the latest")
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
	}{
		{a: asset.CoinMarginedFutures, pair: btcusdPair},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair},
		{a: asset.Futures},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex, pair := e, tc.pair
			if tc.a == asset.Futures {
				pair = deliveryContract(t)
				ex = newDeliveryTestExchange(t, pair)
			}
			interval, start, end := candleTestWindow(tc.a)
			result, err := ex.GetHistoricCandlesExtended(t.Context(), pair, tc.a, interval, start, end)
			require.NoErrorf(t, err, "GetHistoricCandlesExtended must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, expectedHistoricCandles(ex.Name)[tc.a], result, "GetHistoricCandlesExtended should return the window's candles")
				return
			}
			assertLiveCandles(t, result, pair, tc.a, interval, start, end)
		})
	}
	t.Run("USDT margined endpoint", func(t *testing.T) {
		t.Parallel()
		now := time.Now().UTC().Truncate(time.Minute)
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/linear-swap-ex/market/history/kline", r.URL.Path, "USDT-margined kline path should match")
			_, _ = w.Write([]byte(`{"status":"ok","data":[{"id":` + strconv.FormatInt(now.Add(-time.Minute).Unix(), 10) + `,"open":1,"high":2,"low":0.5,"close":1.5,"vol":10}]}`))
		}))
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair}, asset.USDTMarginedFutures, false), "available pair must be set")
		require.NoError(t, h.SetPairs(currency.Pairs{btcusdtPair}, asset.USDTMarginedFutures, true), "enabled pair must be set")
		got, err := h.GetHistoricCandlesExtended(t.Context(), btcusdtPair, asset.USDTMarginedFutures, kline.OneMin, now.Add(-2*time.Minute), now)
		require.NoError(t, err, "GetHistoricCandlesExtended must not error for USDT-margined futures")
		require.NotEmpty(t, got.Candles, "extended candles must be returned")
	})
	type testCase struct {
		item asset.Item
		pair currency.Pair
		path string
	}
	for _, tc := range []testCase{
		{asset.Futures, btccwPair, "/market/history/kline"},
		{asset.CoinMarginedFutures, btcusdPair, "/swap-ex/market/history/kline"},
		{asset.USDTMarginedFutures, btcusdtPair, "/linear-swap-ex/market/history/kline"},
	} {
		t.Run(tc.item.String()+" full ranges", func(t *testing.T) {
			t.Parallel()
			start := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Minute)
			end := start.Add(36 * time.Hour)
			var calls atomic.Int64
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tc.path, r.URL.Path, "candles should use the asset endpoint")
				from, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
				assert.NoError(t, err, "from should parse")
				to, err := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
				assert.NoError(t, err, "to should parse")
				secondOfMinute := to % 60
				assert.Equal(t, int64(59), secondOfMinute, "exclusive range ends should become inclusive seconds")
				assert.Less(t, to-from, int64(2000*60), "inclusive requests should stay within the candle limit")
				candles := make([]map[string]any, 0, 2000)
				for at := from; at <= to; at += 60 {
					candles = append(candles, map[string]any{"id": at, "open": 10, "close": 10, "high": 10, "low": 10, "vol": 2})
				}
				payload, err := json.Marshal(map[string]any{"status": "ok", "data": candles})
				assert.NoError(t, err, "candles should encode")
				_, _ = w.Write(payload)
				calls.Add(1)
			}))
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, false), "candle pair must be available")
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, true), "candle pair must be enabled")
			candles, err := h.GetHistoricCandlesExtended(t.Context(), tc.pair, tc.item, kline.OneMin, start, end)
			require.NoError(t, err, "extended candles must fetch multiple full ranges")
			assert.Greater(t, calls.Load(), int64(1), "extended request should need multiple calls")
			assert.Len(t, candles.Candles, 2160, "all requested candles should return once")
		})
	}
}

func TestGetServerTime(t *testing.T) {
	t.Parallel()
	result, err := e.GetServerTime(t.Context(), asset.Spot)
	require.NoError(t, err, "GetServerTime must not error")
	if mockTests {
		assert.Equal(t, time.UnixMilli(1795406983564), result, "GetServerTime should return HTX's time")
		return
	}
	assert.WithinDuration(t, time.Now(), result, time.Minute, "GetServerTime should return HTX's current time")
}

func TestFormatWithdrawPermissions(t *testing.T) {
	t.Parallel()
	assert.Equal(t, exchange.AutoWithdrawCryptoWithSetupText+" & "+exchange.NoFiatWithdrawalsText, e.FormatWithdrawPermissions(), "FormatWithdrawPermissions should describe HTX's withdrawals")
}

// pagedContractOrdersExchange returns an exchange whose first page of orders is pageOne and whose later pages HTX
// refuses
func pagedContractOrdersExchange(t *testing.T, pageOne string) *Exchange {
	t.Helper()
	var requests atomic.Int64
	return newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reply := pageOne
		if requests.Add(1) > 1 {
			reply = `{"status":"error","err_code":1000,"err_msg":"System error.","ts":1604370488518}`
		}
		_, err := w.Write([]byte(reply))
		assert.NoError(t, err, "Write should not error")
	}))
}

func TestGetActiveOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		asset asset.Item
		path  string
		reply string
		exp   order.Detail
	}{
		{
			asset: asset.CoinMarginedFutures,
			path:  "/swap-api/v1/swap_openorders",
			exp: order.Detail{
				TimeInForce:     order.PostOnly,
				Leverage:        20,
				Price:           0.6,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.THETA,
				OrderID:         "771043577949732864",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.CoinMarginedFutures,
				Date:            time.UnixMilli(1603872714279),
				LastUpdated:     time.UnixMilli(1606975980467),
				Pair:            currency.NewPairWithDelimiter("THETA", "USD", "-"),
			},
			reply: `{"status":"ok","data":{"orders":[{"symbol":"THETA","contract_code":"THETA-USD","volume":1,"price":0.60,"order_price_type":"post_only","order_type":1,"direction":"buy","offset":"open","lever_rate":20,"order_id":771043577949732864,"client_order_id":null,"created_at":1603872714279,"trade_volume":0,"trade_turnover":0,"fee":0,"trade_avg_price":null,"margin_frozen":0.833333333333333333,"profit":0,"status":3,"order_source":"api","order_id_str":"771043577949732864","fee_asset":"THETA","liquidation_type":null,"canceled_at":null,"is_tpsl":0,"update_time":1606975980467,"real_profit":0}],"total_page":1,"current_page":1,"total_size":1},"ts":1603873042150}`,
		},
		{
			asset: asset.Futures,
			path:  "/api/v1/contract_openorders",
			exp: order.Detail{
				TimeInForce:     order.PostOnly,
				ReduceOnly:      true,
				Leverage:        20,
				Price:           0.0925,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.ADA,
				OrderID:         "773131315209248768",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.Futures,
				Date:            time.UnixMilli(1604370469629),
				LastUpdated:     time.UnixMilli(1606975980467),
				Pair:            currency.NewPair(currency.ADA, currency.NewCode("201225")),
			},
			reply: `{"status":"ok","data":{"orders":[{"symbol":"ADA","contract_code":"ADA201225","contract_type":"quarter","volume":1,"price":0.0925,"order_price_type":"post_only","order_type":1,"direction":"buy","offset":"close","lever_rate":20,"order_id":773131315209248768,"client_order_id":null,"created_at":1604370469629,"trade_volume":0,"trade_turnover":0,"fee":0,"trade_avg_price":null,"margin_frozen":0,"profit":0,"status":3,"order_source":"web","order_id_str":"773131315209248768","fee_asset":"ADA","liquidation_type":null,"canceled_at":null,"is_tpsl":0,"update_time":1606975980467,"real_profit":0}],"total_page":1,"current_page":1,"total_size":1},"ts":1604370488518}`,
		},
	} {
		t.Run(tc.asset.String()+" orders of every contract", func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int64
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assert.Equal(t, tc.path, r.URL.Path, "GetActiveOrders should read the open orders")
				var body map[string]any
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the request body should decode") {
					assert.Equal(t, map[string]any{"page_index": 1.0, "page_size": 50.0}, body, "GetActiveOrders should name no contract, so HTX returns every contract's orders")
				}
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: tc.asset, Type: order.AnyType, Side: order.AnySide})
			require.NoError(t, err, "GetActiveOrders must not error")
			exp := tc.exp
			exp.Exchange = ex.Name
			assert.Equal(t, order.FilteredOrders{exp}, result, "GetActiveOrders should return the open orders of every contract")
			assert.Equal(t, int64(1), requests.Load(), "GetActiveOrders should read one page")
		})
	}
	for _, tc := range []struct {
		a          asset.Item
		pairs      currency.Pairs
		marginType margin.Type
		exp        order.FilteredOrders
	}{
		{a: asset.Spot, pairs: currency.Pairs{apnusdtPair}, exp: order.FilteredOrders{
			{
				Price:           1.55555,
				Amount:          572.33,
				RemainingAmount: 572.33,
				CostAsset:       currency.USDT,
				Exchange:        e.Name,
				OrderID:         "357630527817871",
				AccountID:       "13496526",
				Type:            order.Limit,
				Side:            order.Sell,
				Status:          order.New,
				AssetType:       asset.Spot,
				Date:            time.UnixMilli(1630633835224),
				LastUpdated:     time.UnixMilli(1630633835224),
				Pair:            apnusdtPair,
			},
		}},
		{a: asset.CoinMarginedFutures, exp: order.FilteredOrders{
			{
				TimeInForce:     order.PostOnly,
				Leverage:        20,
				Price:           0.6,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.THETA,
				Exchange:        e.Name,
				OrderID:         "771043577949732864",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.CoinMarginedFutures,
				Date:            time.UnixMilli(1603872714279),
				LastUpdated:     time.UnixMilli(1606975980467),
				Pair:            currency.NewPairWithDelimiter("THETA", "USD", "-"),
			},
		}},
		{a: asset.USDTMarginedFutures, marginType: margin.Multi, exp: order.FilteredOrders{
			{
				TimeInForce:     order.GoodTillCancel,
				Leverage:        5,
				Price:           6409.114,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USDT,
				FeeAsset:        currency.USDT,
				Exchange:        e.Name,
				OrderID:         "1331226415994253312",
				ClientOrderID:   "1331226415994253312",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.New,
				AssetType:       asset.USDTMarginedFutures,
				Date:            time.UnixMilli(1737430710575),
				LastUpdated:     time.UnixMilli(1737455579520),
				Pair:            currency.NewPairWithDelimiter("BTC", "USDT-241122", "-"),
				MarginType:      margin.Multi,
			},
			{
				TimeInForce:     order.GoodTillCancel,
				Leverage:        5,
				Price:           5000,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USDT,
				FeeAsset:        currency.USDT,
				Exchange:        e.Name,
				OrderID:         "1331268439239704576",
				ClientOrderID:   "1331268439239704576",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.USDTMarginedFutures,
				Date:            time.UnixMilli(1737440729999),
				LastUpdated:     time.UnixMilli(1737455579520),
				Pair:            currency.NewPairWithDelimiter("BTC", "USDT-241129", "-"),
				MarginType:      margin.Multi,
			},
		}},
		{a: asset.Futures, exp: order.FilteredOrders{
			{
				TimeInForce:     order.PostOnly,
				ReduceOnly:      true,
				Leverage:        20,
				Price:           0.0925,
				Amount:          1,
				RemainingAmount: 1,
				CostAsset:       currency.USD,
				FeeAsset:        currency.ADA,
				Exchange:        e.Name,
				OrderID:         "773131315209248768",
				Type:            order.Limit,
				Side:            order.Buy,
				Status:          order.Active,
				AssetType:       asset.Futures,
				Date:            time.UnixMilli(1604370469629),
				LastUpdated:     time.UnixMilli(1606975980467),
				Pair:            currency.NewPair(currency.ADA, currency.NewCode("201225")),
			},
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			req := &order.MultiOrderRequest{AssetType: tc.a, Pairs: tc.pairs, Side: order.AnySide, Type: order.AnyType, MarginType: tc.marginType}
			if !mockTests {
				livePair := map[asset.Item]currency.Pair{asset.Spot: btcusdtPair, asset.CoinMarginedFutures: btcusdPair, asset.USDTMarginedFutures: btcusdtPair}[tc.a]
				if tc.a == asset.Futures {
					livePair = deliveryContract(t)
				}
				req.Pairs = currency.Pairs{livePair}
			}
			result, err := e.GetActiveOrders(t.Context(), req)
			require.NoErrorf(t, err, "GetActiveOrders must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetActiveOrders should return the account's open orders")
				return
			}
			for _, detail := range result {
				assert.NotEmpty(t, detail.OrderID, "active order should have an exchange ID")
				assert.True(t, detail.Pair.Equal(req.Pairs[0]), "active order should belong to the requested market")
				assert.Contains(t, []order.Status{order.New, order.Active, order.PartiallyFilled}, detail.Status, "active order should retain its open state")
			}
		})
	}
	t.Run("spot client order ID", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, field, id string
		}{
			{name: "provided", field: `,"client-order-id":"strategy-entry-19"`, id: "strategy-entry-19"},
			{name: "omitted"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				response := fmt.Sprintf(`{"status":"ok","data":[{"id":19,"account-id":72,"symbol":"btcusdt","type":"buy-limit","state":"submitted"%s}]}`, tc.field)
				h := newReplyServerExchange(t, http.MethodGet, "/v1/order/openOrders", response, nil)
				got, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Pairs: currency.Pairs{btcusdtPair}, Side: order.AnySide, Type: order.AnyType})
				require.NoError(t, err, "spot order must decode")
				require.Len(t, got, 1, "one spot order must be returned")
				assert.Equal(t, "19", got[0].OrderID, "exchange order ID should be retained")
				assert.Equal(t, "72", got[0].AccountID, "account ID should be retained")
				assert.Equal(t, tc.id, got[0].ClientOrderID, "client order ID should be retained when supplied")
			})
		}
	})
	t.Run("missing spot pairs", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Type: order.AnyType, Side: order.AnySide})
		require.ErrorIs(t, err, errCurrencyNotSupplied, "spot requests must supply pairs")
	})
	type testCase struct {
		requestType string
		timeInForce order.TimeInForce
	}
	for _, tc := range []testCase{
		{requestType: "buy-limit-maker", timeInForce: order.PostOnly},
		{requestType: "buy-ioc", timeInForce: order.ImmediateOrCancel},
		{requestType: "buy-limit-fok", timeInForce: order.FillOrKill},
	} {
		t.Run(tc.requestType, func(t *testing.T) {
			t.Parallel()
			response := fmt.Sprintf(`{"status":"ok","data":[{"id":1,"symbol":"btcusdt","amount":"2","price":"100","type":%q,"state":"submitted"}]}`, tc.requestType)
			h := newReplyServerExchange(t, http.MethodGet, "/v1/order/openOrders", response, nil)
			orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Type: order.Limit, Side: order.Buy, Pairs: currency.Pairs{btcusdtPair}})
			require.NoError(t, err, "spot orders must decode")
			require.Len(t, orders, 1, "special limit orders must survive side and type filtering")
			assert.Equal(t, order.Buy, orders[0].Side, "order side should match")
			assert.Equal(t, order.Limit, orders[0].Type, "order type should match")
			assert.Equal(t, tc.timeInForce, orders[0].TimeInForce, "time in force should match")
		})
	}

	type marginScopeCase struct {
		name       string
		marginType margin.Type
		expected   []string
	}
	for _, tc := range []marginScopeCase{
		{name: "cross", marginType: margin.Multi, expected: []string{"cross"}},
		{name: "isolated", marginType: margin.Isolated, expected: []string{"isolated"}},
		{name: "all margin modes", marginType: margin.Unset, expected: []string{"cross", "isolated"}},
	} {
		t.Run("all contracts "+tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var modes []string
			h := newReplyServerExchange(t, http.MethodGet, "/v5/trade/order/opens", `{"code":200,"data":[]}`, func(r *http.Request) {
				assert.NotContains(t, r.URL.Query(), "contract_code", "all-contract query should omit the pair filter")
				mu.Lock()
				modes = append(modes, r.URL.Query().Get("margin_mode"))
				mu.Unlock()
			})
			orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.USDTMarginedFutures, MarginType: tc.marginType, Side: order.AnySide, Type: order.AnyType})
			require.NoError(t, err, "all-contract lookup must support each accepted margin selection")
			assert.Empty(t, orders, "empty API pages should remain empty")
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, tc.expected, modes, "all-contract lookup should preserve the requested margin scope")
		})
	}

	for _, allPairs := range []bool{false, true} {
		t.Run(fmt.Sprintf("V5 pages all pairs %t", allPairs), func(t *testing.T) {
			t.Parallel()
			const path, state = "/v5/trade/order/opens", "new"
			var mu sync.Mutex
			var cursors []string
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !assert.Equal(t, path, r.URL.Path, "pager path should match") {
					return
				}
				if allPairs {
					assert.NotContains(t, r.URL.Query(), "contract_code", "all-contract query should omit contract_code")
				} else {
					assert.Equal(t, "BTC-USDT", r.URL.Query().Get("contract_code"), "paired query should restrict its contract")
				}
				from := r.URL.Query().Get("from")
				mu.Lock()
				cursors = append(cursors, from)
				calls := len(cursors)
				mu.Unlock()
				var high, low int
				switch {
				case calls > 2:
					http.Error(w, "unexpected extra page", http.StatusBadRequest)
					return
				case from == "":
					high, low = 300, 201
				case from == "201":
					high, low = 200, 196
				default:
					http.Error(w, "unexpected cursor "+from, http.StatusBadRequest)
					return
				}
				contract := "BTC-USDT"
				if allPairs && from != "" {
					contract = "ETH-USDT"
				}
				rows := make([]string, 0, high-low+1)
				for id := high; id >= low; id-- {
					rows = append(rows, fmt.Sprintf(`{"id":"%d","order_id":"%d","contract_code":%q,"side":"buy","type":"limit","state":%q,"time_in_force":"gtc","margin_mode":"cross","price":"1","volume":"1","trade_volume":"1"}`, id, id, contract, state))
				}
				_, _ = w.Write([]byte(`{"code":200,"data":[` + strings.Join(rows, ",") + `]}`))
			}))
			req := &order.MultiOrderRequest{AssetType: asset.USDTMarginedFutures, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{btcusdtPair}, MarginType: margin.Multi}
			if allPairs {
				req.Pairs = nil
			}
			got, err := h.GetActiveOrders(t.Context(), req)
			require.NoError(t, err, "paged orders must be fetched")
			require.Len(t, got, 105, "every page must be returned")
			if allPairs {
				assert.True(t, got[104].Pair.Equal(currency.NewPair(currency.ETH, currency.USDT)), "orders from other contracts should be retained")
			}
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, []string{"", "201"}, cursors, "each page should start after the previous page's last id")
		})
	}

	type contractRequestCase struct {
		item     asset.Item
		pair     currency.Pair
		path     string
		contract string
	}
	for _, tc := range []contractRequestCase{
		{asset.CoinMarginedFutures, btcusdPair, "/swap-api/v1/swap_openorders", "BTC-USD"},
		{asset.Futures, currency.NewPair(currency.BTC, currency.NewCode("261016")), "/api/v1/contract_openorders", "BTC261016"},
	} {
		t.Run(tc.item.String()+" pages", func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var pages []int64
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				type requestPayload struct {
					PageIndex int64 `json:"page_index"`
				}
				var body requestPayload
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "request should decode") {
					return
				}
				mu.Lock()
				pages = append(pages, body.PageIndex)
				calls := len(pages)
				mu.Unlock()
				if calls > 2 {
					http.Error(w, "unexpected extra page", http.StatusBadRequest)
					return
				}
				n := 50
				if body.PageIndex == 2 {
					n = 3
				}
				rows := make([]string, 0, n)
				for i := range n {
					rows = append(rows, `{"order_id_str":"`+strconv.FormatInt(body.PageIndex*1000+int64(i), 10)+`","contract_code":"`+tc.contract+`","direction":"buy","order_price_type":"limit","status":3,"volume":1}`)
				}
				_, _ = w.Write([]byte(`{"status":"ok","data":{"total_page":2,"orders":[` + strings.Join(rows, ",") + `]}}`))
			}))
			got, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: tc.item, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{tc.pair}})
			require.NoError(t, err, "paged open orders must be fetched")
			assert.Len(t, got, 53, "every page should be returned")
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, []int64{1, 2}, pages, "both pages should be requested once")
		})
	}
	t.Run("coin margined fractional frozen margin", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodPost, "/swap-api/v1/swap_openorders", `{"status":"ok","data":{"orders":[{"symbol":"THETA","contract_code":"THETA-USD","volume":1,"price":0.6,"order_price_type":"post_only","direction":"buy","offset":"open","lever_rate":20,"order_id_str":"771043577949732864","created_at":1603872714279,"trade_volume":0,"trade_turnover":0,"fee":0,"trade_avg_price":null,"margin_frozen":0.833333333333333333,"status":3,"fee_asset":"THETA"}],"total_page":1,"current_page":1,"total_size":1}}`, nil)
		orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{
			AssetType: asset.CoinMarginedFutures,
			Type:      order.AnyType,
			Side:      order.AnySide,
			Pairs:     currency.Pairs{currency.NewPair(currency.THETA, currency.USD)},
		})
		require.NoError(t, err, "fractional frozen margin must not prevent decoding open orders")
		require.Len(t, orders, 1, "one active order must be returned")
		assert.Equal(t, "771043577949732864", orders[0].OrderID, "order ID should match")
	})
	t.Run("validation", func(t *testing.T) {
		t.Parallel()

		getOrdersRequest := order.MultiOrderRequest{
			AssetType: asset.Spot,
			Type:      order.AnyType,
			Side:      order.AnySide,
		}
		_, err := e.GetActiveOrders(t.Context(), &getOrdersRequest)
		require.ErrorContains(t, err, "currency must be supplied", "GetActiveOrders must require a currency pair for spot")

		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name        string
			pair        currency.Pair
			asset       asset.Item
			expectedErr error
		}
		testCases := []testCase{
			{name: "spot", pair: btcusdtPair, asset: asset.Spot, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "futures", pair: btccwPair, asset: asset.Futures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "unsupported asset", pair: btcusdtPair, asset: asset.Binary, expectedErr: asset.ErrNotSupported},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{
					Type:      order.AnyType,
					Pairs:     []currency.Pair{tt.pair},
					AssetType: tt.asset,
					Side:      order.AnySide,
				})
				require.ErrorIs(t, err, tt.expectedErr, "GetActiveOrders must return the expected branch error")
			})
		}
	})
	type openOrderRequestCase struct {
		item           asset.Item
		pair           currency.Pair
		path, contract string
	}
	for _, tc := range []openOrderRequestCase{
		{asset.Futures, btccwPair, "/api/v1/contract_openorders", "BTC_CW"},
		{asset.CoinMarginedFutures, btcusdPair, "/swap-api/v1/swap_openorders", "BTC-USD"},
	} {
		for _, fee := range []float64{-0.1, 0, 0.02} {
			t.Run(fmt.Sprintf("%s fee %g", tc.item, fee), func(t *testing.T) {
				t.Parallel()
				response := fmt.Sprintf(`{"status":"ok","data":{"total_page":1,"orders":[{"order_id_str":"1","contract_code":%q,"direction":"sell","order_price_type":"ioc","status":4,"volume":4,"trade_volume":1,"price":100,"lever_rate":3,"fee":%g}]}}`, tc.contract, fee)
				h := newReplyServerExchange(t, http.MethodPost, tc.path, response, nil)
				orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: tc.item, Type: order.AnyType, Side: order.AnySide, Pairs: currency.Pairs{tc.pair}})
				require.NoError(t, err, "active orders must decode")
				require.Len(t, orders, 1, "one active order must be returned")
				assert.Equal(t, -fee, orders[0].Fee, "charges should be positive and rebates negative")
				assert.Equal(t, 1.0, orders[0].ExecutedAmount, "executed amount should match")
				assert.Equal(t, 3.0, orders[0].RemainingAmount, "remaining amount should exclude fills")
				assert.Equal(t, 100.0, orders[0].Price, "limit price should match")
				assert.Equal(t, 3.0, orders[0].Leverage, "leverage should match")
				assert.Equal(t, order.ImmediateOrCancel, orders[0].TimeInForce, "IOC should be retained")
				assert.Equal(t, order.PartiallyFilled, orders[0].Status, "partial status should match")
				assert.Equal(t, order.Sell, orders[0].Side, "side should match")
			})
		}
	}

	t.Run("delivery contracts share base", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		h := newReplyServerExchange(t, http.MethodPost, "/api/v1/contract_openorders", `{"status":"ok","data":{"total_page":1,"orders":[{"order_id_str":"1","contract_code":"BTC261009","direction":"buy","order_price_type":"limit","status":3},{"order_id_str":"2","contract_code":"BTC261016","direction":"buy","order_price_type":"limit","status":3}]}}`, func(_ *http.Request) { calls.Add(1) })
		pairs := currency.Pairs{currency.NewPair(currency.BTC, currency.NewCode("261009")), currency.NewPair(currency.BTC, currency.NewCode("261016"))}
		orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.Futures, Type: order.AnyType, Side: order.AnySide, Pairs: pairs})
		require.NoError(t, err, "delivery orders must decode")
		assert.Equal(t, int32(1), calls.Load(), "base-scoped orders should be fetched once")
		require.Len(t, orders, 2, "each requested contract order must occur once")
		assert.NotEqual(t, orders[0].OrderID, orders[1].OrderID, "separate orders should retain identity")
	})
	t.Run("spot side filter", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v1/order/openOrders", `{
			"status":"ok",
			"data":[{"id":1,"symbol":"btcusdt","account-id":2,"amount":"2","price":"100","type":"buy-limit","state":"submitted","filled-amount":"1","filled-fees":"0.1"}]
		}`, func(r *http.Request) {
			assert.Equal(t, "buy", r.URL.Query().Get("side"), "spot order-side filter should be forwarded")
		})
		orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.Spot, Type: order.AnyType, Pairs: []currency.Pair{currency.NewBTCUSDT()}, Side: order.Buy})
		require.NoError(t, err, "GetActiveOrders must not error")
		require.Len(t, orders, 1, "one active order must be returned")
		assert.Equal(t, "1", orders[0].OrderID, "order ID should match")
		assert.Equal(t, 1.0, orders[0].ExecutedAmount, "spot executed amount should match")
		assert.Equal(t, 1.0, orders[0].RemainingAmount, "spot remaining amount should exclude fills")
		assert.Equal(t, 0.1, orders[0].Fee, "spot fee should match")
	})
	t.Run("USDT margined futures in both margin modes", func(t *testing.T) {
		t.Parallel()
		var crossRequests, isolatedRequests atomic.Int32
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v5/trade/order/opens", r.URL.Path, "V5 open-order path should match")
			marginMode := r.URL.Query().Get("margin_mode")
			switch marginMode {
			case "cross":
				crossRequests.Add(1)
			case "isolated":
				isolatedRequests.Add(1)
			default:
				assert.Failf(t, "unexpected margin mode", "received %q", marginMode)
			}
			response, err := json.Marshal(map[string]any{
				"code": 200,
				"data": []map[string]string{{"id": "1", "contract_code": "BTC-USDT", "order_id": "1", "side": "buy", "type": "limit", "state": "submitted", "time_in_force": "rpi", "margin_mode": marginMode, "price": "100", "volume": "2", "trade_volume": "1"}},
			})
			assert.NoError(t, err, "response should encode")
			_, err = w.Write(response)
			assert.NoError(t, err, "response should write")
		}))
		orders, err := h.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.USDTMarginedFutures, Type: order.AnyType, Pairs: currency.Pairs{btcusdtPair}, Side: order.AnySide})
		require.NoError(t, err, "GetActiveOrders must query both margin modes")
		require.Len(t, orders, 2, "cross and isolated active orders must be returned")
		assert.Equal(t, int32(1), crossRequests.Load(), "cross mode should be queried once")
		assert.Equal(t, int32(1), isolatedRequests.Load(), "isolated mode should be queried once")
	})
	t.Run("error after a page returns no orders", func(t *testing.T) {
		t.Parallel()
		ex := pagedContractOrdersExchange(t, `{"status":"ok","data":{"orders":[{"symbol":"THETA","contract_code":"THETA-USD","volume":1,"price":0.60,"order_price_type":"post_only","order_type":1,"direction":"buy","offset":"open","lever_rate":20,"order_id":771043577949732864,"created_at":1603872714279,"status":3,"order_id_str":"771043577949732864","fee_asset":"THETA"}],"total_page":2,"current_page":1,"total_size":2},"ts":1603873042150}`)
		result, err := ex.GetActiveOrders(t.Context(), &order.MultiOrderRequest{AssetType: asset.CoinMarginedFutures, Type: order.AnyType, Side: order.AnySide})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetActiveOrders must return HTX's refusal of a later page")
		assert.Nil(t, result, "GetActiveOrders should return no orders with the error")
	})
}

func TestGetAccountFundingHistory(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetAccountFundingHistory(t.Context())
	require.NoError(t, err, "GetAccountFundingHistory must not error")
	if mockTests {
		exp := []exchange.FundingHistory{
			{
				ExchangeName:    e.Name,
				Status:          "confirmed",
				TransferID:      "45182894",
				Timestamp:       time.UnixMilli(1612261330443),
				Currency:        "USDT",
				Amount:          400,
				TransferType:    "withdraw",
				CryptoToAddress: "TRwkUYHWgUh23jbKpgTcYHgE9CcBzhGno9",
				CryptoChain:     "trc20usdt",
			},
			{
				ExchangeName:    e.Name,
				Status:          "confirmed",
				TransferID:      "61003926",
				Timestamp:       time.UnixMilli(1621416907639),
				Currency:        "USDT",
				Amount:          2,
				TransferType:    "withdraw",
				CryptoToAddress: "TYGvZSD1duPctGaMPSP12Fy8BrQMu2KCdp",
				CryptoChain:     "trc20usdt",
			},
		}
		assert.Equal(t, exp, result, "GetAccountFundingHistory should return the newest deposits and withdrawals")
		return
	}
	for i := range result {
		assert.NotEmptyf(t, result[i].TransferID, "GetAccountFundingHistory should return record %d's ID", i)
	}
}

func TestGetAccountID(t *testing.T) {
	t.Parallel()
	t.Run("accounts", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetAccountID(t.Context())
		require.NoError(t, err, "GetAccountID must not error")
		if mockTests {
			exp := []AccountResponse{
				{
					ID:    10000001,
					Type:  "spot",
					State: "working",
				},
				{
					ID:    10000002,
					Type:  "otc",
					State: "working",
				},
				{
					ID:    10000003,
					Type:  "point",
					State: "working",
				},
			}
			assert.Equal(t, exp, result, "GetAccountID should return the user's accounts")
			return
		}
		assert.NotEmpty(t, result, "the authenticated user should have an account")
	})
	t.Run("empty accounts", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v1/account/accounts", `{"status":"ok","data":[]}`, nil)
		_, err := h.GetAccountID(t.Context())
		require.ErrorIs(t, err, errNoAccountReturned, "empty accounts must return the sentinel")
	})
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		_, err := h.GetAccountID(t.Context())
		require.ErrorIs(t, err, exchange.ErrAuthenticationSupportNotEnabled, "GetAccountID must require credentials")
	})
}

func TestSubmitOrder(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		submission := &order.Submit{Exchange: e.Name, Pair: ethusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 100.1, Amount: 10.1, ClientID: "100009", ClientOrderID: "a0001"}
		if !mockTests {
			live := liveSpotOrderRequest(t)
			submission = &order.Submit{Exchange: e.Name, Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: live.Price, Amount: live.Amount, ClientID: strconv.FormatUint(live.AccountID, 10)}
		}
		before := time.Now()
		result, err := e.SubmitOrder(t.Context(), submission)
		require.NoError(t, err, "SubmitOrder must not error")
		if mockTests {
			assert.WithinRange(t, result.Date, before, time.Now(), "SubmitOrder should date the order when submitted")
			exp := &order.SubmitResponse{
				Exchange:      e.Name,
				Type:          order.Limit,
				Side:          order.Buy,
				Pair:          ethusdtPair,
				AssetType:     asset.Spot,
				Price:         100.1,
				Amount:        10.1,
				ClientID:      "100009",
				ClientOrderID: "a0001",
				LastUpdated:   result.LastUpdated,
				Date:          result.Date,
				Status:        order.New,
				OrderID:       "356501383558845",
			}
			assert.Equal(t, exp, result, "SubmitOrder should return the order HTX placed")
			return
		}
		require.NotEmpty(t, result.OrderID, "SubmitOrder must return the order's ID")
		t.Cleanup(func() {
			_ = e.CancelOrder(context.WithoutCancel(t.Context()), &order.Cancel{OrderID: result.OrderID, Pair: btcusdtPair, AssetType: asset.Spot})
		})
		assert.Equal(t, order.New, result.Status, "SubmitOrder should report the order placed")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex := newTestExchange(t)
		submission := &order.Submit{Exchange: ex.Name, Pair: testV5ContractCode, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 5000, Amount: 1}
		if !mockTests {
			submission.Pair, submission.Price, submission.TimeInForce = btcusdtPair, liveV5TestPrice(t).Float64(), order.PostOnly
		}
		before := time.Now()
		result, err := ex.SubmitOrder(t.Context(), submission)
		require.NoError(t, err, "SubmitOrder must not error")
		if mockTests {
			assert.WithinRange(t, result.Date, before, time.Now(), "SubmitOrder should date the order when submitted")
			exp := &order.SubmitResponse{
				Exchange:      ex.Name,
				Type:          order.Limit,
				Side:          order.Buy,
				Pair:          testV5ContractCode,
				AssetType:     asset.USDTMarginedFutures,
				Price:         5000,
				Amount:        1,
				ClientOrderID: "1329503956647878656",
				LastUpdated:   result.LastUpdated,
				Date:          result.Date,
				Status:        order.New,
				OrderID:       "1329503956647878656",
			}
			assert.Equal(t, exp, result, "SubmitOrder should return the order HTX placed")
			return
		}
		require.NotEmpty(t, result.OrderID, "SubmitOrder must return the order's ID")
		cancelLiveV5TestOrderOnCleanup(t, result.OrderID)
		assert.Equal(t, order.New, result.Status, "SubmitOrder should report the order placed")
	})
	t.Run("coinmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		submission := &order.Submit{Exchange: e.Name, Pair: btcusdPair, AssetType: asset.CoinMarginedFutures, Side: order.Buy, Type: order.Limit, TimeInForce: order.PostOnly, Price: 30000, Amount: 1, Leverage: 5}
		if !mockTests {
			submission.Price = liveSwapBuyPrice(t)
		}
		before := time.Now()
		result, err := e.SubmitOrder(t.Context(), submission)
		require.NoError(t, err, "SubmitOrder must not error")
		if mockTests {
			assert.WithinRange(t, result.Date, before, time.Now(), "SubmitOrder should date the order when submitted")
			exp := &order.SubmitResponse{
				Exchange:    e.Name,
				Type:        order.Limit,
				Side:        order.Buy,
				Pair:        btcusdPair,
				AssetType:   asset.CoinMarginedFutures,
				TimeInForce: order.PostOnly,
				Leverage:    5,
				Price:       30000,
				Amount:      1,
				LastUpdated: result.LastUpdated,
				Date:        result.Date,
				Status:      order.New,
				OrderID:     "796021813275869184",
			}
			assert.Equal(t, exp, result, "SubmitOrder should return the order HTX placed")
			return
		}
		require.NotEmpty(t, result.OrderID, "SubmitOrder must return the order's ID")
		cancelLiveSwapOrderOnCleanup(t, result.OrderID)
		assert.Equal(t, order.New, result.Status, "SubmitOrder should report the order placed")
	})
	t.Run("futures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		submission := &order.Submit{Exchange: e.Name, Pair: documentedDeliveryContract, AssetType: asset.Futures, Side: order.Sell, Type: order.Limit, TimeInForce: order.PostOnly, Price: 0.0933, Amount: 1, Leverage: 10}
		if !mockTests {
			live := liveDeliveryOrder(t)
			submission = &order.Submit{Exchange: e.Name, Pair: live.ContractCode, AssetType: asset.Futures, Side: order.Buy, Type: order.Limit, TimeInForce: order.PostOnly, Price: live.Price, Amount: live.Volume, Leverage: float64(live.LeverageRate)}
		}
		before := time.Now()
		result, err := e.SubmitOrder(t.Context(), submission)
		require.NoError(t, err, "SubmitOrder must not error")
		if mockTests {
			assert.WithinRange(t, result.Date, before, time.Now(), "SubmitOrder should date the order when submitted")
			exp := &order.SubmitResponse{
				Exchange:    e.Name,
				Type:        order.Limit,
				Side:        order.Sell,
				Pair:        documentedDeliveryContract,
				AssetType:   asset.Futures,
				TimeInForce: order.PostOnly,
				Leverage:    10,
				Price:       0.0933,
				Amount:      1,
				LastUpdated: result.LastUpdated,
				Date:        result.Date,
				Status:      order.New,
				OrderID:     "773119326353580033",
			}
			assert.Equal(t, exp, result, "SubmitOrder should return the order HTX placed")
			return
		}
		require.NotEmpty(t, result.OrderID, "SubmitOrder must return the order's ID")
		t.Cleanup(func() {
			assert.NoError(t, e.CancelOrder(context.WithoutCancel(t.Context()), &order.Cancel{OrderID: result.OrderID, Pair: submission.Pair, AssetType: asset.Futures}), "CancelOrder should cancel the live test order")
		})
		assert.Equal(t, order.New, result.Status, "SubmitOrder should report the order placed")
	})
	t.Run("refused USDT-margined order makes the next read the position mode", func(t *testing.T) {
		t.Parallel()
		var reads atomic.Int64
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v5/position/mode":
				reads.Add(1)
				_, err := w.Write([]byte(`{"code":200,"data":{"position_mode":"single_side"}}`))
				assert.NoError(t, err, "Write should not error")
			case "/v5/trade/order":
				_, err := w.Write([]byte(`{"code":1047,"message":"Insufficient margin available."}`))
				assert.NoError(t, err, "Write should not error")
			default:
				assert.Failf(t, "unexpected request", "%s %s", r.Method, r.URL.Path)
			}
		}))
		submission := &order.Submit{Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
		for range 2 {
			_, err := ex.SubmitOrder(t.Context(), submission)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "SubmitOrder must return HTX's refusal")
		}
		assert.Equal(t, int64(2), reads.Load(), "SubmitOrder should read the position mode again after HTX refuses an order")
	})
	t.Run("USDT-margined order returns HTX's client order ID", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reply := `{"code":200,"data":{"position_mode":"single_side"}}`
			if r.URL.Path == "/v5/trade/order" {
				reply = `{"code":200,"message":"Success","data":{"order_id":"1424335716154494976","client_order_id":"1424335716154494976"}}`
			}
			_, err := w.Write([]byte(reply))
			assert.NoError(t, err, "Write should not error")
		}))
		result, err := ex.SubmitOrder(t.Context(), &order.Submit{Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1})
		require.NoError(t, err, "SubmitOrder must not error")
		assert.Equal(t, "1424335716154494976", result.OrderID, "SubmitOrder should return HTX's order ID")
		assert.Equal(t, "1424335716154494976", result.ClientOrderID, "SubmitOrder should return the client order ID HTX echoes")
	})
	t.Run("spot submission during a position mode change", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodPost, "/v1/order/orders/place", `{"status":"ok","data":"1"}`, nil)
		h.positionModeState.Store(positionModeChanging)
		defer h.positionModeState.Store(0)
		response, err := h.SubmitOrder(t.Context(), &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1, ClientID: "1"})
		require.NoError(t, err, "a position mode change must not block spot orders")
		assert.Equal(t, "1", response.OrderID, "spot submission should reach the venue")
	})
	for _, second := range []string{"REST", "websocket", "websocket batch"} {
		t.Run("overlapping "+second+" submission protects mode", func(t *testing.T) {
			t.Parallel()
			started, release := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			h := newV5TradeWebsocketTestExchange(t, wsFixture)
			serveTestRequests(t, h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v5/position/mode" {
					assert.Equal(t, http.MethodGet, r.Method, "mode changes should not reach the venue during a submission")
					_, _ = w.Write([]byte(positionModeReply("single_side")))
					return
				}
				assert.Equal(t, "/v5/trade/order", r.URL.Path, "REST submissions should use the order endpoint")
				if calls.Add(1) == 1 {
					close(started)
					<-release
				}
				_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"1"}}`))
			}))
			var releaseOnce sync.Once
			t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
			submission := &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
			result := make(chan error, 1)
			go func() { _, err := h.SubmitOrder(t.Context(), submission); result <- err }()
			select {
			case <-started:
			case err := <-result:
				require.FailNowf(t, "submission must reach the mock transport", "SubmitOrder returned early: %v", err)
			case <-time.After(5 * time.Second):
				require.FailNow(t, "submission must reach the mock transport")
			}
			_, err := h.SetV5PositionMode(t.Context(), "dual_side")
			require.ErrorIs(t, err, errPositionModeInUse, "mode changes must be excluded until the order acknowledgement arrives")
			overlapping := make(chan error, 1)
			go func() {
				var err error
				switch second {
				case "REST":
					_, err = h.SubmitOrder(t.Context(), submission)
				case "websocket":
					_, err = h.WebsocketSubmitOrder(t.Context(), submission)
				case "websocket batch":
					_, err = h.WebsocketSubmitOrders(t.Context(), []*order.Submit{submission})
				}
				overlapping <- err
			}()
			select {
			case err := <-overlapping:
				require.NoError(t, err, "another submission must complete while the first acknowledgement is pending")
			case <-time.After(5 * time.Second):
				require.FailNow(t, "another submission must not wait for the first acknowledgement")
			}
			_, err = h.SetV5PositionMode(t.Context(), "dual_side")
			require.ErrorIs(t, err, errPositionModeInUse, "completing one submission must retain protection for the other")
			releaseOnce.Do(func() { close(release) })
			select {
			case err := <-result:
				require.NoError(t, err, "submission must complete after acknowledgement")
			case <-time.After(5 * time.Second):
				require.FailNow(t, "submission must complete after acknowledgement")
			}
			require.Zero(t, h.positionModeState.Load(), "completed submissions must release the guard")
		})
	}
	for _, mode := range []string{"rejected", "single_side"} {
		t.Run("release guard after failure in "+mode+" mode", func(t *testing.T) {
			t.Parallel()
			h, reads := newPositionModeServerExchange(t, mode, http.MethodPost, "/v5/trade/order", `{"code":400,"message":"rejected"}`, nil)
			_, err := h.SubmitOrder(t.Context(), &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1})
			require.Error(t, err, "failed mode lookup or rejected submission must return an error")
			require.Zero(t, h.positionModeState.Load(), "failed submission must release the guard")
			assert.Equal(t, int64(1), reads.Load(), "the position mode should be read once")
		})
	}

	for _, tc := range []struct {
		name         string
		amount       float64
		cancelled    bool
		initialState int64
		wantErr      error
	}{
		{name: "without an amount", initialState: 1, wantErr: order.ErrAmountIsInvalid},
		{name: "cancelled while idle", amount: 1, cancelled: true, wantErr: context.Canceled},
		{name: "cancelled with another submission", amount: 1, cancelled: true, initialState: 1, wantErr: context.Canceled},
	} {
		t.Run("refused USDT-margined submission "+tc.name+" preserves guard state", func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "exchange setup must succeed")
			h.positionModeState.Store(tc.initialState)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			_, err := h.SubmitOrder(ctx, &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: tc.amount})
			require.ErrorIs(t, err, tc.wantErr, "submission must be refused before reaching HTX")
			assert.Equal(t, tc.initialState, h.positionModeState.Load(), "refused submission should preserve the guard state")
		})
	}

	for _, leverage := range []float64{-1, 1.5, math.NaN(), math.Inf(1), math.Exp2(64)} {
		t.Run(fmt.Sprintf("invalid integral leverage %v", leverage), func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must succeed")
			_, err := h.SubmitOrder(t.Context(), &order.Submit{Exchange: h.Name, Pair: btccwPair, AssetType: asset.Futures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1, Leverage: leverage})
			require.ErrorIs(t, err, errInvalidLeverage, "SubmitOrder must reject leverage that cannot be represented as a non-negative integer before I/O")
		})
	}

	type testCase struct {
		name          string
		clientOrderID string
		wantID        string
	}
	for _, tc := range []testCase{
		{name: "spot without client order ID"},
		{name: "spot client order ID equal to account ID", clientOrderID: "1", wantID: "1"},
		{name: "spot distinct client order ID", clientOrderID: "client-1", wantID: "client-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			h := newReplyServerExchange(t, http.MethodPost, "/v1/order/orders/place", `{"status":"ok","data":"1"}`, func(r *http.Request) {
				calls.Add(1)
				var payload map[string]any
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "spot order request should decode") {
					return
				}
				assert.Equal(t, "1", payload["account-id"], "account ID should be retained")
				if tc.wantID == "" {
					assert.NotContains(t, payload, "client-order-id", "absent client order IDs should be omitted")
				} else {
					assert.Equal(t, tc.wantID, payload["client-order-id"], "explicit client order IDs should be submitted")
				}
			})
			submission := &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 5, Amount: 1, ClientID: "1", ClientOrderID: tc.clientOrderID}
			response, err := h.SubmitOrder(t.Context(), submission)
			require.NoError(t, err, "spot order submission must succeed")
			assert.Equal(t, "1", response.ClientID, "response should retain the account ID")
			assert.Equal(t, tc.wantID, response.ClientOrderID, "response should reflect the submitted client order ID")
			assert.Equal(t, tc.clientOrderID, submission.ClientOrderID, "submission should remain unchanged")
			assert.Equal(t, int32(1), calls.Load(), "submission should reach the endpoint once")
		})
	}
	t.Run("request bodies", func(t *testing.T) {
		t.Parallel()
		type marketCase struct {
			asset          asset.Item
			pair           currency.Pair
			path, response string
			contract       string
		}
		for _, market := range []marketCase{
			{asset.CoinMarginedFutures, btcusdPair, "/swap-api/v1/swap_order", `{"status":"ok","data":{"order_id_str":"1"}}`, "BTC-USD"},
			{asset.Futures, currency.NewPair(currency.BTC, currency.NewCode("261016")), "/api/v1/contract_order", `{"status":"ok","data":{"order_id_str":"1"}}`, "BTC261016"},
			{asset.USDTMarginedFutures, btcusdtPair, "/v5/trade/order", `{"code":200,"data":{"order_id":"1"}}`, "BTC-USDT"},
		} {
			for _, side := range []order.Side{order.Buy, order.Sell} {
				for _, reduceOnly := range []bool{false, true} {
					t.Run(market.asset.String()+" "+side.String()+map[bool]string{false: " open", true: " reduce"}[reduceOnly], func(t *testing.T) {
						t.Parallel()
						check := func(r *http.Request) {
							var payload map[string]any
							if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "order request should decode") {
								return
							}
							assert.Equal(t, market.contract, payload["contract_code"], "contract code should identify the instrument")
							if market.asset == asset.USDTMarginedFutures {
								assert.Equal(t, map[order.Side]string{order.Buy: "buy", order.Sell: "sell"}[side], payload["side"], "side should be preserved")
								assert.Equal(t, "5", payload["price"], "limit price should be submitted")
								assert.Equal(t, "2", payload["volume"], "contract volume should come from the base amount")
								assert.Equal(t, "77", payload["client_order_id"], "client order ID should be submitted")
								if reduceOnly {
									assert.Equal(t, 1.0, payload["reduce_only"], "reduce-only orders should be flagged")
								} else {
									assert.NotContains(t, payload, "reduce_only", "opening orders should not be flagged reduce-only")
								}
								return
							}
							assert.Equal(t, map[order.Side]string{order.Buy: "buy", order.Sell: "sell"}[side], payload["direction"], "direction should be the lower case side HTX documents")
							assert.Equal(t, map[bool]string{false: "open", true: "close"}[reduceOnly], payload["offset"], "offset should follow reduce-only")
							assert.Equal(t, 5.0, payload["price"], "limit price should be submitted")
							assert.Equal(t, 2.0, payload["volume"], "contract volume should come from the base amount")
							assert.Equal(t, 3.0, payload["lever_rate"], "leverage should be submitted")
							assert.Contains(t, []any{"77", 77.0}, payload["client_order_id"], "client order ID should be submitted")
						}
						var h *Exchange
						var reads *atomic.Int64
						if market.asset == asset.USDTMarginedFutures {
							h, reads = newPositionModeServerExchange(t, "single_side", http.MethodPost, market.path, market.response, check)
						} else {
							h = newReplyServerExchange(t, http.MethodPost, market.path, market.response, check)
						}
						response, err := h.SubmitOrder(t.Context(), &order.Submit{
							Exchange: h.Name, Pair: market.pair, AssetType: market.asset, Side: side, Type: order.Limit,
							Amount: 2, QuoteAmount: 9, Price: 5, Leverage: 3, ClientOrderID: "77", ReduceOnly: reduceOnly,
						})
						require.NoError(t, err, "order submission must succeed")
						assert.Equal(t, "1", response.OrderID, "submitted order ID should match")
						if reads != nil {
							assert.Equal(t, int64(1), reads.Load(), "the position mode should be read once")
						}
					})
				}
			}
		}
	})
	type marketCase struct {
		asset          asset.Item
		pair           currency.Pair
		path, response string
	}
	for _, market := range []marketCase{
		{asset.Spot, btcusdtPair, "/v1/order/orders/place", `{"status":"ok","data":"1"}`},
		{asset.CoinMarginedFutures, btcusdPair, "/swap-api/v1/swap_order", `{"status":"ok","data":{"order_id_str":"1"}}`},
		{asset.Futures, btccwPair, "/api/v1/contract_order", `{"status":"ok","data":{"order_id_str":"1"}}`},
	} {
		for _, side := range []order.Side{order.Buy, order.Sell} {
			type testCase struct {
				name                         string
				orderType                    order.Type
				timeInForce                  order.TimeInForce
				spotSuffix, derivativeType   string
				expectedErr, expectedSpotErr error
			}
			for _, tc := range []testCase{
				{name: "limit default", orderType: order.Limit, spotSuffix: "-limit", derivativeType: "limit"},
				{name: "limit GTC", orderType: order.Limit, timeInForce: order.GoodTillCancel, spotSuffix: "-limit", derivativeType: "limit"},
				{name: "limit post only", orderType: order.Limit, timeInForce: order.PostOnly, spotSuffix: "-limit-maker", derivativeType: "post_only"},
				{name: "limit GTC post only", orderType: order.Limit, timeInForce: order.GoodTillCancel | order.PostOnly, spotSuffix: "-limit-maker", derivativeType: "post_only"},
				{name: "limit IOC", orderType: order.Limit, timeInForce: order.ImmediateOrCancel, spotSuffix: "-ioc", derivativeType: "ioc"},
				{name: "limit FOK", orderType: order.Limit, timeInForce: order.FillOrKill, spotSuffix: "-limit-fok", derivativeType: "fok"},
				{name: "market default", orderType: order.Market, spotSuffix: "-market", derivativeType: "optimal_20"},
				{name: "market GTC", orderType: order.Market, timeInForce: order.GoodTillCancel, spotSuffix: "-market", derivativeType: "optimal_20"},
				{name: "market IOC", orderType: order.Market, timeInForce: order.ImmediateOrCancel, derivativeType: "optimal_20_ioc", expectedSpotErr: order.ErrUnsupportedTimeInForce},
				{name: "market FOK", orderType: order.Market, timeInForce: order.FillOrKill, derivativeType: "optimal_20_fok", expectedSpotErr: order.ErrUnsupportedTimeInForce},
				{name: "market post only", orderType: order.Market, timeInForce: order.PostOnly, expectedErr: order.ErrUnsupportedTimeInForce},
				{name: "limit timed expiry", orderType: order.Limit, timeInForce: order.GoodTillTime, expectedErr: order.ErrUnsupportedTimeInForce},
				{name: "limit combined expiry", orderType: order.Limit, timeInForce: order.GoodTillCancel | order.GoodTillTime, expectedErr: order.ErrUnsupportedTimeInForce},
				{name: "stop", orderType: order.Stop, expectedErr: order.ErrUnsupportedOrderType},
				{name: "stop limit", orderType: order.StopLimit, expectedErr: order.ErrUnsupportedOrderType},
				{name: "take profit", orderType: order.TakeProfit, expectedErr: order.ErrUnsupportedOrderType},
				{name: "take profit market", orderType: order.TakeProfitMarket, expectedErr: order.ErrUnsupportedOrderType},
				{name: "trailing stop", orderType: order.TrailingStop, expectedErr: order.ErrUnsupportedOrderType},
				{name: "trailing stop limit", orderType: order.TrailingStopLimit, expectedErr: order.ErrUnsupportedOrderType},
			} {
				t.Run(fmt.Sprintf("instructions %s %s %s", market.asset, side, tc.name), func(t *testing.T) {
					t.Parallel()
					expectedErr := tc.expectedErr
					if market.asset == asset.Spot && tc.expectedSpotErr != nil {
						expectedErr = tc.expectedSpotErr
					}
					h := newReplyServerExchange(t, http.MethodPost, market.path, market.response, func(r *http.Request) {
						if expectedErr != nil {
							assert.Fail(t, "unsupported order instructions should not reach HTX")
						}
						var payload map[string]any
						require.NoError(t, json.NewDecoder(r.Body).Decode(&payload), "order request must decode")
						if market.asset == asset.Spot {
							assert.Equal(t, strings.ToLower(side.String())+tc.spotSuffix, payload["type"], "spot order instructions should be preserved")
							if tc.orderType == order.Limit {
								assert.Equal(t, "5", payload["price"], "spot limit price should be submitted")
							}
						} else {
							assert.Equal(t, tc.derivativeType, payload["order_price_type"], "derivative order instructions should be preserved")
						}
					})
					response, err := h.SubmitOrder(t.Context(), &order.Submit{
						Exchange: h.Name, Pair: market.pair, AssetType: market.asset, Side: side,
						Type: tc.orderType, TimeInForce: tc.timeInForce, Amount: 1, QuoteAmount: 5, Price: 5, Leverage: 5, ClientID: "1",
					})
					if expectedErr != nil {
						require.ErrorIs(t, err, expectedErr, "unsupported order instructions must be rejected")
						assert.Nil(t, response, "rejected orders should have no submission response")
						return
					}
					require.NoError(t, err, "supported order instructions must be submitted")
					assert.Equal(t, "1", response.OrderID, "submitted order ID should match")
				})
			}
		}
	}
	t.Run("validation", func(t *testing.T) {
		t.Parallel()

		_, err := e.SubmitOrder(t.Context(), nil)
		require.ErrorIs(t, err, order.ErrSubmissionIsNil, "SubmitOrder must reject nil submissions")

		_, err = e.SubmitOrder(t.Context(), &order.Submit{
			Exchange: e.Name, Pair: btcusdtPair, AssetType: asset.Spot,
			Side: order.Buy, Type: order.Market, Amount: 1, ClientID: "1",
		})
		require.ErrorIs(t, err, order.ErrAmountMustBeSet, "SubmitOrder must require quote amount for spot market buys")

		_, err = e.SubmitOrder(t.Context(), &order.Submit{
			Exchange:  e.Name,
			Pair:      btcusdtPair,
			AssetType: asset.Spot,
			Side:      order.Buy,
			Type:      order.Limit,
			Price:     1,
			Amount:    1,
			ClientID:  "invalid",
		})
		require.Error(t, err, "SubmitOrder must reject invalid spot account IDs")

		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name        string
			pair        currency.Pair
			asset       asset.Item
			expectedErr error
		}
		testCases := []testCase{
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "futures", pair: btccwPair, asset: asset.Futures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "unsupported asset", pair: btcusdtPair, asset: asset.Binary, expectedErr: asset.ErrNotSupported},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.SubmitOrder(t.Context(), &order.Submit{
					Exchange:  h.Name,
					Pair:      tt.pair,
					AssetType: tt.asset,
					Side:      order.Buy,
					Type:      order.Limit,
					Price:     1,
					Amount:    1,
					Leverage:  1,
				})
				require.ErrorIs(t, err, tt.expectedErr, "SubmitOrder must return the expected branch error")
			})
		}
	})
	type submissionResponseCase struct {
		name              string
		path              string
		submission        order.Submit
		response          string
		status            order.Status
		check             func(*testing.T, *http.Request)
		readsPositionMode bool
	}
	for _, tt := range []submissionResponseCase{
		{
			name: "spot acknowledgement", path: "/v1/order/orders/place",
			submission: order.Submit{Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 5, Amount: 1, ClientID: "1"},
			response:   `{"status":"ok","data":"1"}`,
			status:     order.New,
		},
		{
			name: "spot market buy quote amount", path: "/v1/order/orders/place",
			submission: order.Submit{Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Market, QuoteAmount: 25, ClientID: "1", ClientOrderID: "client-1"},
			response:   `{"status":"ok","data":"1"}`,
			status:     order.New,
			check: func(t *testing.T, r *http.Request) {
				t.Helper()
				var req map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req), "spot market request must decode")
				assert.Equal(t, "25", req["amount"], "spot market buy should submit the quote amount")
				assert.Equal(t, "client-1", req["client-order-id"], "spot client order ID should be submitted")
			},
		},
		{
			name: "coin margined futures acknowledgement", path: "/swap-api/v1/swap_order",
			submission: order.Submit{Pair: btcusdPair, AssetType: asset.CoinMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 5, Amount: 1, Leverage: 5},
			response:   `{"status":"ok","data":{"order_id":1,"order_id_str":"1"}}`,
			status:     order.New,
		},
		{
			name: "USDT margined futures acknowledgement", path: "/v5/trade/order", readsPositionMode: true,
			submission: order.Submit{Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 5, Amount: 1, Leverage: 5, TimeInForce: order.GoodTillCancel | order.PostOnly},
			response:   `{"code":200,"data":{"order_id":"1"}}`,
			status:     order.New,
			check: func(t *testing.T, r *http.Request) {
				t.Helper()
				var req V5OrderRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req), "USDT-margined order request must decode")
				assert.Equal(t, orderPriceTypePostOnly, req.Type, "post-only protection should be preserved")
			},
		},
		{
			name: "delivery futures acknowledgement", path: "/api/v1/contract_order",
			submission: order.Submit{Pair: btccwPair, AssetType: asset.Futures, Side: order.Buy, Type: order.Limit, Price: 5, Amount: 1, Leverage: 5},
			response:   `{"status":"ok","data":{"order_id":1,"order_id_str":"1"}}`,
			status:     order.New,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var check func(*http.Request)
			if tt.check != nil {
				check = func(r *http.Request) { tt.check(t, r) }
			}
			var h *Exchange
			var reads *atomic.Int64
			if tt.readsPositionMode {
				h, reads = newPositionModeServerExchange(t, "single_side", http.MethodPost, tt.path, tt.response, check)
			} else {
				h = newReplyServerExchange(t, http.MethodPost, tt.path, tt.response, check)
			}
			tt.submission.Exchange = h.Name
			response, err := h.SubmitOrder(t.Context(), &tt.submission)
			require.NoError(t, err, "SubmitOrder must not error")
			assert.Equal(t, "1", response.OrderID, "order ID should match")
			assert.Equal(t, tt.status, response.Status, "response status should match")
			if reads != nil {
				assert.Equal(t, int64(1), reads.Load(), "the position mode should be read once")
			}
		})
	}
}

// liveTestOrder places an order far from the market on the asset's BTC contract, cancelling it once the test ends, and
// returns its cancellation
func liveTestOrder(t *testing.T, a asset.Item) order.Cancel {
	t.Helper()
	switch a {
	case asset.Spot:
		return order.Cancel{AssetType: a, Pair: btcusdtPair, OrderID: strconv.FormatUint(placeLiveSpotOrder(t), 10)}
	case asset.CoinMarginedFutures:
		placed, err := e.PlaceSwapOrders(t.Context(), &SwapOrderRequest{ContractCode: btcusdPair, Price: liveSwapBuyPrice(t), Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly})
		require.NoError(t, err, "PlaceSwapOrders must not error")
		require.NotNil(t, placed, "PlaceSwapOrders must return the order placed")
		t.Cleanup(func() {
			_, _ = e.CancelSwapOrder(context.WithoutCancel(t.Context()), placed.OrderIDString, "", btcusdPair)
		})
		return order.Cancel{AssetType: a, Pair: btcusdPair, OrderID: placed.OrderIDString}
	case asset.USDTMarginedFutures:
		return order.Cancel{AssetType: a, Pair: btcusdtPair, OrderID: placeLiveV5TestOrder(t)}
	case asset.Futures:
		return order.Cancel{AssetType: a, Pair: deliveryContract(t), OrderID: placeLiveDeliveryOrder(t).OrderIDString}
	}
	require.FailNowf(t, "liveTestOrder must be given an asset HTX trades", "not %s", a)
	return order.Cancel{}
}

func TestCancelOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cancel  order.Cancel
		refusal string
	}{
		{cancel: order.Cancel{OrderID: "356501495694025", Pair: btcusdtPair, AssetType: asset.Spot}},
		{cancel: order.Cancel{OrderID: "768503271974985728", Pair: btcusdPair, AssetType: asset.CoinMarginedFutures}, refusal: missingOrderMessage},
		{cancel: order.Cancel{OrderID: "1329854625038651392", Pair: testV5ContractCode, AssetType: asset.USDTMarginedFutures}},
		{cancel: order.Cancel{OrderID: "769206471845261312", Pair: documentedDeliveryContract, AssetType: asset.Futures}, refusal: "Thisorderdoesntexist."},
	} {
		t.Run(tc.cancel.AssetType.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			if !mockTests {
				placed := liveTestOrder(t, tc.cancel.AssetType)
				require.NoError(t, e.CancelOrder(t.Context(), &placed), "CancelOrder must not error")
				return
			}
			err := e.CancelOrder(t.Context(), &tc.cancel)
			if tc.refusal == "" {
				require.NoError(t, err, "CancelOrder must not error")
				return
			}
			require.ErrorIs(t, err, errAPIResponse, "CancelOrder must return HTX's refusal of the documented order")
			assert.ErrorContains(t, err, tc.refusal, "CancelOrder should return HTX's reason")
		})
	}
	for _, tc := range []struct {
		name, response string
		wantErr        error
	}{
		{name: "omitted acknowledgement code", response: `{"code":200,"data":{"order_id":"42"}}`},
		{name: "zero acknowledgement code", response: `{"code":200,"data":{"code":0,"order_id":"42"}}`},
		{name: "successful acknowledgement code", response: `{"code":200,"data":{"code":200,"order_id":"42"}}`},
		{name: "rejected acknowledgement", response: `{"code":200,"data":{"code":1061,"message":"Incorrect order state","order_id":"42"}}`, wantErr: errAPIResponse},
		{name: "outer request rejected", response: `{"code":400,"message":"Request rejected"}`, wantErr: request.ErrAuthRequestFailed},
		{name: "null response", response: `null`, wantErr: errExpectedResponseBody},
	} {
		t.Run("USDT margined "+tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, "/v5/trade/cancel_order", tc.response, nil)
			err := h.CancelOrder(t.Context(), &order.Cancel{OrderID: "42", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "cancellation rejection must return the expected error")
				if tc.wantErr == errAPIResponse {
					assert.ErrorContains(t, err, "Incorrect order state", "cancellation error should retain the exchange reason")
				}
				return
			}
			require.NoError(t, err, "successful cancellation must be accepted")
		})
	}

	t.Run("nil cancellation", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.CancelOrder(t.Context(), nil), order.ErrCancelOrderIsNil, "CancelOrder must reject nil cancellations")
	})
	t.Run("non-numeric spot order ID", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.CancelOrder(t.Context(), &order.Cancel{OrderID: "invalid", Pair: btcusdtPair, AssetType: asset.Spot}), strconv.ErrSyntax, "CancelOrder must reject non-numeric spot order IDs")
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.CancelOrder(t.Context(), &order.Cancel{OrderID: "1", Pair: btcusdtPair, AssetType: asset.Binary}), asset.ErrNotSupported, "CancelOrder must reject unsupported assets")
	})
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name  string
			pair  currency.Pair
			asset asset.Item
		}
		for _, tt := range []testCase{
			{name: "spot", pair: btcusdtPair, asset: asset.Spot},
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures},
			{name: "futures", pair: btccwPair, asset: asset.Futures},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				err := h.CancelOrder(t.Context(), &order.Cancel{OrderID: "1", Pair: tt.pair, AssetType: tt.asset})
				require.ErrorIs(t, err, exchange.ErrAuthenticationSupportNotEnabled, "CancelOrder must require credentials")
			})
		}
	})
	type cancellationRequestCase struct {
		name          string
		path          string
		cancel        order.Cancel
		expectedField string
		expectedValue any
		response      string
		expectedErr   error
	}
	for _, tt := range []cancellationRequestCase{
		{
			name: "spot response", path: "/v1/order/orders/42/submitcancel",
			cancel:   order.Cancel{OrderID: "42", Pair: btcusdtPair, AssetType: asset.Spot},
			response: `{"status":"ok","data":"42"}`,
		},
		{
			name: "spot client order ID", path: "/v1/order/orders/batchcancel",
			cancel:        order.Cancel{ClientOrderID: "client-42", Pair: btcusdtPair, AssetType: asset.Spot},
			expectedField: "client-order-ids", expectedValue: []any{"client-42"},
			response: `{"status":"ok","data":{"success":["client-42"],"failed":[]}}`,
		},
		{
			name: "spot client order ID failure", path: "/v1/order/orders/batchcancel",
			cancel:        order.Cancel{ClientOrderID: "client-42", Pair: btcusdtPair, AssetType: asset.Spot},
			expectedField: "client-order-ids", expectedValue: []any{"client-42"},
			response:    `{"status":"ok","data":{"success":[],"failed":[{"client-order-id":"client-42","err-code":"order-orderstate-error","err-msg":"Incorrect order state"}]}}`,
			expectedErr: errAPIResponse,
		},
		{
			name: "coin margined client order ID", path: "/swap-api/v1/swap_cancel",
			cancel:        order.Cancel{ClientOrderID: "client-42", Pair: btcusdPair, AssetType: asset.CoinMarginedFutures},
			expectedField: "client_order_id", expectedValue: "client-42",
			response: `{"status":"ok","data":{"successes":"client-42","errors":[]}}`,
		},
		{
			name: "USDT margined client order ID", path: "/v5/trade/cancel_order",
			cancel:        order.Cancel{ClientOrderID: "client-42", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures},
			expectedField: "client_order_id", expectedValue: "client-42",
			response: `{"code":200,"data":{"client_order_id":"client-42"}}`,
		},
		{
			name: "delivery futures order ID", path: "/api/v1/contract_cancel",
			cancel:        order.Cancel{OrderID: "42", Pair: btccwPair, AssetType: asset.Futures},
			expectedField: "order_id", expectedValue: "42",
			response: `{"status":"ok","data":{"successes":"42","errors":[]}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, tt.path, tt.response, func(r *http.Request) {
				if tt.expectedField == "" {
					return
				}
				payload, err := io.ReadAll(r.Body)
				require.NoError(t, err, "request body must be readable")
				var body map[string]any
				require.NoError(t, json.Unmarshal(payload, &body), "request body must decode")
				assert.Equal(t, tt.expectedValue, body[tt.expectedField], "order identifier should match")
			})
			err := h.CancelOrder(t.Context(), &tt.cancel)
			if tt.expectedErr != nil {
				require.ErrorIs(t, err, tt.expectedErr, "CancelOrder must return the expected error")
				if tt.name == "spot client order ID failure" {
					assert.ErrorContains(t, err, "Incorrect order state", "CancelOrder should include the exchange reason")
				}
			} else {
				require.NoError(t, err, "CancelOrder must not error")
			}
		})
	}
	for _, a := range []asset.Item{asset.CoinMarginedFutures, asset.Futures} {
		type identifierCase struct{ name, orderID, clientID, acknowledgement string }
		for _, identifiers := range []identifierCase{
			{"order ID", "9", "", "9"}, {"client ID", "", "7", "7"}, {"order ID takes precedence", "9", "7", "9"},
		} {
			type testCase struct {
				name, data string
				want       error
			}
			for _, tc := range []testCase{
				{"success", `{"successes":"` + identifiers.acknowledgement + `","errors":[]}`, nil},
				{"rejected", `{"successes":"","errors":[{"order_id":"9","err_code":1061,"err_msg":"order cannot be cancelled"}]}`, errAPIResponse},
				{"partial rejection", `{"successes":"` + identifiers.acknowledgement + `","errors":[{"order_id":"9","err_code":1061,"err_msg":"order cannot be cancelled"}]}`, errAPIResponse},
				{"empty acknowledgement", `{}`, common.ErrInvalidResponse},
				{"unrelated acknowledgement", `{"successes":"19","errors":[]}`, common.ErrInvalidResponse},
			} {
				t.Run(a.String()+"/"+identifiers.name+"/"+tc.name, func(t *testing.T) {
					t.Parallel()
					path := "/swap-api/v1/swap_cancel"
					if a == asset.Futures {
						path = "/api/v1/contract_cancel"
					}
					h := newReplyServerExchange(t, http.MethodPost, path, `{"status":"ok","data":`+tc.data+`}`, func(r *http.Request) {
						var body map[string]any
						if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "cancellation request should decode") {
							return
						}
						clientID := identifiers.clientID
						if identifiers.orderID != "" {
							clientID = ""
						}
						for field, value := range map[string]string{"order_id": identifiers.orderID, "client_order_id": clientID} {
							if value == "" {
								assert.NotContains(t, body, field, "unused identifier should be omitted")
							} else {
								assert.Equal(t, value, body[field], "request should preserve the selected identifier")
							}
						}
						if a == asset.Futures {
							assert.Equal(t, "BTC", body["symbol"], "delivery cancellation should select the base currency")
						} else {
							assert.Equal(t, "BTC-USD", body["contract_code"], "perpetual cancellation should select the contract")
						}
					})
					err := h.CancelOrder(t.Context(), &order.Cancel{AssetType: a, Pair: btcusdPair, OrderID: identifiers.orderID, ClientOrderID: identifiers.clientID, ClientID: "client-name"})
					assert.ErrorIs(t, err, tc.want, "cancellation should acknowledge the requested identifier and preserve rejections")
					if tc.want == errAPIResponse {
						assert.ErrorContains(t, err, "order cannot be cancelled", "rejection should retain the venue reason")
					}
				})
			}
		}
	}
}

// clearBalanceTimes checks each of the sub-accounts' balances was stamped since before, when UpdateAccountBalances
// stored it, and clears the stamps, so the balances compare with an expectation
func clearBalanceTimes(t *testing.T, subAccounts accounts.SubAccounts, before time.Time) {
	t.Helper()
	for _, sub := range subAccounts {
		for c, b := range sub.Balances {
			assert.WithinRangef(t, b.UpdatedAt, before, time.Now(), "%s's balance should be stamped when stored", c)
			b.UpdatedAt = time.Time{}
			sub.Balances[c] = b
		}
	}
}

func TestUpdateAccountBalances(t *testing.T) {
	t.Parallel()
	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type testCase struct {
			name        string
			asset       asset.Item
			expectedErr error
		}
		testCases := []testCase{
			{name: "spot", asset: asset.Spot, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "coin margined futures", asset: asset.CoinMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "usdt margined futures", asset: asset.USDTMarginedFutures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "futures", asset: asset.Futures, expectedErr: exchange.ErrAuthenticationSupportNotEnabled},
			{name: "unsupported asset", asset: asset.Binary, expectedErr: asset.ErrNotSupported},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.UpdateAccountBalances(t.Context(), tt.asset)
				require.ErrorIs(t, err, tt.expectedErr, "UpdateAccountBalances must return the expected branch error")
			})
		}
	})
	for _, tc := range []struct {
		a   asset.Item
		exp accounts.SubAccounts
	}{
		{a: asset.Spot, exp: accounts.SubAccounts{
			&accounts.SubAccount{
				ID:        "10000001",
				AssetType: asset.Spot,
				Balances: accounts.CurrencyBalances{
					currency.POLY: {
						Currency: currency.POLY,
						Total:    147.92899408284023,
						Free:     147.92899408284023,
					},
					currency.USDT: {
						Currency: currency.USDT,
						Total:    97.0100437976765,
						Hold:     5.16,
						Free:     91.8500437976765,
					},
				},
			},
		}},
		{a: asset.CoinMarginedFutures, exp: accounts.SubAccounts{
			&accounts.SubAccount{
				AssetType: asset.CoinMarginedFutures,
				Balances: accounts.CurrencyBalances{
					currency.THETA: {
						Currency: currency.THETA,
						Total:    717.6009609625614,
						Hold:     29.248885247238253,
						Free:     688.3520757153232,
					},
				},
			},
			&accounts.SubAccount{
				ID:        "123456789",
				AssetType: asset.CoinMarginedFutures,
				Balances: accounts.CurrencyBalances{
					currency.THETA: {
						Currency: currency.THETA,
						Total:    100,
						Hold:     1.5748031496062993,
						Free:     98.4251968503937,
					},
				},
			},
		}},
		{a: asset.USDTMarginedFutures, exp: accounts.SubAccounts{
			&accounts.SubAccount{
				AssetType: asset.USDTMarginedFutures,
				Balances: accounts.CurrencyBalances{
					currency.USDT: {
						Currency: currency.USDT,
						Total:    114.04054123314609,
						Hold:     0.5,
						Free:     113.54054123314609,
					},
				},
			},
		}},
		{a: asset.Futures, exp: accounts.SubAccounts{
			&accounts.SubAccount{
				AssetType: asset.Futures,
				Balances: accounts.CurrencyBalances{
					currency.ADA: {
						Currency: currency.ADA,
						Total:    453.1519557807875,
						Free:     453.1519557807875,
					},
				},
			},
			&accounts.SubAccount{
				ID:        "123456789",
				AssetType: asset.Futures,
				Balances: accounts.CurrencyBalances{
					currency.ADA: {
						Currency: currency.ADA,
						Total:    50,
						Free:     50,
					},
				},
			},
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			ex := newTestExchange(t)
			before := time.Now()
			result, err := ex.UpdateAccountBalances(t.Context(), tc.a)
			require.NoErrorf(t, err, "UpdateAccountBalances must not error for %s", tc.a)
			if mockTests {
				clearBalanceTimes(t, result, before)
				assert.Equal(t, tc.exp, result, "UpdateAccountBalances should return the account's balances")
				return
			}
			require.NotEmpty(t, result, "UpdateAccountBalances must return the account's balances")
			for i := range result {
				assert.Equalf(t, tc.a, result[i].AssetType, "sub-account %q should hold %s balances", result[i].ID, tc.a)
			}
		})
	}
	type testCase struct {
		name, data        string
		total, free, hold float64
	}
	for _, tc := range []testCase{
		{"documented balance", `"equity":"113.54","isolated_equity":"0.5","available":"113.54","isolated_available":"30"`, 114.04, 113.54, 0.5},
		{"losing cross position", `"equity":"90","available":"100","profit_unreal":"-10","initial_margin":"20"`, 90, 70, 20},
		{"isolated collateral", `"equity":"100","isolated_equity":"20","available":"100","isolated_available":"15"`, 120, 100, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v5/account/balance", `{"code":200,"data":{"details":[{"currency":"USDT",`+tc.data+`}]}}`, nil)
			subAccounts, err := h.UpdateAccountBalances(t.Context(), asset.USDTMarginedFutures)
			require.NoError(t, err, "REST balance must decode")
			balance := subAccounts[0].Balances[currency.USDT]
			assert.InDelta(t, tc.total, balance.Total, 1e-10, "total should include isolated equity")
			assert.InDelta(t, tc.free, balance.Free, 1e-10, "free should represent cross margin available for trading")
			assert.InDelta(t, tc.hold, balance.Hold, 1e-10, "held margin should reconcile with equity")
			raw := []byte(`{"ts":1603878749908,"data":{"details":[{"currency":"USDT",` + tc.data + `}]}}`)
			require.NoError(t, h.wsHandleUSDTMarginedPrivateMessage(t.Context(), &subscription.Subscription{Asset: asset.USDTMarginedFutures, Channel: subscription.MyAccountChannel}, raw), "equivalent websocket balance must decode")
			require.Len(t, h.Websocket.DataHandler.C, 1, "account push must dispatch one message")
			message := <-h.Websocket.DataHandler.C
			changes, ok := message.Data.([]accounts.Change)
			require.True(t, ok, "account push must contain changes")
			require.Len(t, changes, 1, "account push must contain one currency")
			assert.Equal(t, balance.Total, changes[0].Balance.Total, "REST and websocket total should agree")
			assert.Equal(t, balance.Free, changes[0].Balance.Free, "REST and websocket free should agree")
			assert.Equal(t, balance.Hold, changes[0].Balance.Hold, "REST and websocket held margin should agree")
		})
	}
	t.Run("null V5 response", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v5/account/balance", `null`, nil)
		_, err := h.UpdateAccountBalances(t.Context(), asset.USDTMarginedFutures)
		require.ErrorIs(t, err, errExpectedResponseBody, "null balances must return an error")
	})
	t.Run("spot frozen balances are held", func(t *testing.T) {
		t.Parallel()
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/account/accounts":
				_, _ = w.Write([]byte(`{"status":"ok","data":[{"id":1,"type":"spot","state":"working"}]}`))
			case "/v1/account/accounts/1/balance":
				_, _ = w.Write([]byte(`{"status":"ok","data":{"id":1,"type":"spot","state":"working","list":[{"currency":"btc","type":"trade","balance":"2"},{"currency":"btc","type":"frozen","balance":"3"},{"currency":"btc","type":"loan","balance":"7"}]}}`))
			default:
				http.NotFound(w, r)
			}
		}))
		subAccounts, err := h.UpdateAccountBalances(t.Context(), asset.Spot)
		require.NoError(t, err, "UpdateAccountBalances must not error")
		require.Len(t, subAccounts, 1, "one spot subaccount must be returned")
		balance := subAccounts[0].Balances[currency.BTC]
		assert.Equal(t, 5.0, balance.Total, "total should include free and held balances")
		assert.Equal(t, 2.0, balance.Free, "free balance should include trade funds")
		assert.Equal(t, 3.0, balance.Hold, "held balance should include frozen funds")
	})
	t.Run("USDT margined isolated collateral is held", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v5/account/balance",
			`{"code":200,"data":{"details":[{"currency":"USDT","equity":"10","isolated_equity":"3","available":"4","isolated_available":"2"}]}}`, nil)
		subAccounts, err := h.UpdateAccountBalances(t.Context(), asset.USDTMarginedFutures)
		require.NoError(t, err, "USDT-margined UpdateAccountBalances must not error")
		balance := subAccounts[0].Balances[currency.USDT]
		assert.Equal(t, 4.0, balance.Free, "free balance should exclude isolated collateral")
		assert.Equal(t, 13.0, balance.Total, "total should include isolated equity")
		assert.Equal(t, 9.0, balance.Hold, "held balance should include isolated collateral")
	})
}

func TestModifyOrder(t *testing.T) {
	t.Parallel()
	_, err := e.ModifyOrder(t.Context(), &order.Modify{AssetType: asset.Spot})
	require.ErrorIs(t, err, common.ErrFunctionNotSupported, "ModifyOrder must return unsupported")
}

func TestWithdrawCryptocurrencyFunds(t *testing.T) {
	t.Parallel()
	t.Run("invalid amount", func(t *testing.T) {
		t.Parallel()
		_, err := e.WithdrawCryptocurrencyFunds(t.Context(), &withdraw.Request{
			Exchange: e.Name, Amount: -1, Currency: currency.BTC, Description: "WITHDRAW IT ALL",
			Crypto: withdraw.CryptoRequest{Address: core.BitcoinDonationAddress},
		})
		require.ErrorContains(t, err, withdraw.ErrStrAmountMustBeGreaterThanZero, "WithdrawCryptocurrencyFunds must reject a negative amount")
	})
	t.Run("withdrawal", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.WithdrawCryptocurrencyFunds(t.Context(), &withdraw.Request{
				Exchange: e.Name, Type: withdraw.Crypto, Currency: currency.BTC, Amount: 1,
				Crypto: withdraw.CryptoRequest{Address: "fabricated-address", Chain: "btc"},
			})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject a withdrawal to a fabricated address")
			return
		}
		result, err := e.WithdrawCryptocurrencyFunds(t.Context(), &withdraw.Request{
			Exchange: e.Name, Type: withdraw.Crypto, Currency: currency.ETH, Amount: 0.05,
			Crypto: withdraw.CryptoRequest{Address: "0xde709f2102306220921060314715629080e2fb77", Chain: "usdterc20", FeeAmount: 0.01},
		})
		require.NoError(t, err, "WithdrawCryptocurrencyFunds must not error")
		assert.Equal(t, &withdraw.ExchangeResponse{
			ID: "700",
		}, result, "WithdrawCryptocurrencyFunds should return HTX's withdrawal ID")
	})
}

func TestWithdrawFiatFunds(t *testing.T) {
	t.Parallel()
	_, err := e.WithdrawFiatFunds(t.Context(), &withdraw.Request{})
	assert.ErrorIs(t, err, common.ErrFunctionNotSupported, "WithdrawFiatFunds should report HTX has no fiat withdrawals")
}

func TestWithdrawFiatFundsToInternationalBank(t *testing.T) {
	t.Parallel()
	_, err := e.WithdrawFiatFundsToInternationalBank(t.Context(), &withdraw.Request{})
	assert.ErrorIs(t, err, common.ErrFunctionNotSupported, "WithdrawFiatFundsToInternationalBank should report HTX has no fiat withdrawals")
}

func TestAuthenticateWebsocket(t *testing.T) {
	t.Parallel()
	err := e.AuthenticateWebsocket(t.Context())
	require.ErrorIs(t, err, common.ErrFunctionNotSupported, "AuthenticateWebsocket must defer to the connection setups")
}

func TestValidateAPICredentials(t *testing.T) {
	t.Parallel()
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		err := h.ValidateAPICredentials(t.Context(), asset.Spot)
		require.ErrorIs(t, err, exchange.ErrAuthenticationSupportNotEnabled, "ValidateAPICredentials must report authentication errors")
	})
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		require.NoError(t, newTestExchange(t).ValidateAPICredentials(t.Context(), asset.Spot), "ValidateAPICredentials must accept the credentials")
	})
}

func TestGetDepositAddress(t *testing.T) {
	t.Parallel()
	t.Run("usdt", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetDepositAddress(t.Context(), currency.USDT, "", "")
		require.NoError(t, err, "GetDepositAddress must not error")
		if mockTests {
			assert.Equal(t, &deposit.Address{
				Address: "72cd949b611879644cf606a8a26544997e029e4e",
			}, result, "GetDepositAddress should return USDT's address")
			return
		}
		require.NotNil(t, result, "GetDepositAddress must return the address")
		assert.NotEmpty(t, result.Address, "GetDepositAddress should return the address")
	})
	for _, tc := range []struct{ name, currency, chain string }{
		{name: "missing currency", currency: "btc"}, {name: "missing chain", currency: "usdt", chain: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v2/account/deposit/address", `{"code":200,"data":[{"currency":"usdt","address":"address","chain":"usdterc20"}]}`, nil)
			_, err := h.GetDepositAddress(t.Context(), currency.NewCode(tc.currency), "", tc.chain)
			require.ErrorIs(t, err, errDepositAddressNotFound, "unmatched deposit details must return the sentinel")
		})
	}
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		_, err := h.GetDepositAddress(t.Context(), currency.USDT, "", "uSdTeRc20")
		require.ErrorIs(t, err, exchange.ErrAuthenticationSupportNotEnabled, "GetDepositAddress must require credentials")
	})
	t.Run("chain matched in any case", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v2/account/deposit/address", `{
			"code":200,
			"data":[{"currency":"usdt","address":"address","addressTag":"","chain":"usdterc20"}]
		}`, nil)
		address, err := h.GetDepositAddress(t.Context(), currency.USDT, "", "uSdTeRc20")
		require.NoError(t, err, "GetDepositAddress must not error")
		assert.Equal(t, "address", address.Address, "deposit address should match")
	})
}

func TestV5FreeMargin(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name string
		data V5CurrencyBalance
		want float64
	}
	for _, tc := range []testCase{
		{name: "documented balance", data: V5CurrencyBalance{Available: 113.54}, want: 113.54},
		{name: "losing cross position", data: V5CurrencyBalance{Available: 100, ProfitUnreal: -10, InitialMargin: 20}, want: 70},
		{name: "profitable cross position", data: V5CurrencyBalance{Available: 100, ProfitUnreal: 10, InitialMargin: 20}, want: 90},
		{name: "isolated funds remain held", data: V5CurrencyBalance{Available: 100, IsolatedAvailable: 30, IsolatedEquity: 0.5}, want: 100},
		{name: "empty account"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, v5FreeMargin(&tc.data), "free margin should follow the cross-margin contract")
		})
	}
}

func TestFormatV5OrderDetail(t *testing.T) {
	t.Parallel()
	for _, tif := range []string{"gtc", "ioc", "fok", "rpi", "RPI"} {
		for _, feeCurrency := range []string{"USDT", "HTX", "USDT,HTX"} {
			t.Run(tif+"/"+feeCurrency, func(t *testing.T) {
				t.Parallel()
				h := new(Exchange)
				h.SetDefaults()
				detail, err := h.formatV5OrderDetail(&V5OrderResponse{ContractCode: "BTC-USDT", Side: "buy", Type: "limit", State: "filled", TimeInForce: tif, MarginMode: "cross", Fee: -0.1143702, FeeCurrency: feeCurrency}, asset.USDTMarginedFutures)
				require.NoError(t, err, "documented order enums must decode")
				assert.Equal(t, currency.USDT, detail.FeeAsset, "aggregate fee should remain denominated in USDT")
				assert.Equal(t, 0.1143702, detail.Fee, "charged fee should be positive in GCT")
				if strings.EqualFold(tif, "rpi") {
					assert.Equal(t, order.PostOnly, detail.TimeInForce, "RPI should retain resting liquidity behaviour")
				}
			})
		}
	}
	for _, contract := range []string{"BTC-USDT", "BTC-USDT-261113"} {
		for _, state := range []string{"submitted", "partially_filled", "filled"} {
			for _, feeCurrency := range []string{"", "USDT", "HTX", "USDT,HTX"} {
				t.Run("cost currency/"+contract+"/"+state+"/"+feeCurrency, func(t *testing.T) {
					t.Parallel()
					h := new(Exchange)
					h.SetDefaults()
					detail, err := h.formatV5OrderDetail(&V5OrderResponse{ContractCode: contract, Side: "buy", Type: "limit", State: V5OrderState(state), TimeInForce: "gtc", MarginMode: "cross", Price: 3100, Volume: 2, TradeVolume: 1, TradeTurnover: 3.1, FeeCurrency: feeCurrency}, asset.USDTMarginedFutures)
					require.NoError(t, err, "linear contract order must decode")
					assert.Equal(t, 3.1, detail.Cost, "turnover should remain the order cost")
					assert.Equal(t, currency.USDT, detail.CostAsset, "linear contract turnover should be denominated in USDT regardless of expiry or fee currency")
				})
			}
		}
	}

	h := new(Exchange)
	h.SetDefaults()
	_, err := h.formatV5OrderDetail(nil, asset.USDTMarginedFutures)
	require.ErrorIs(t, err, common.ErrNilPointer, "formatV5OrderDetail must reject nil data")
	detail, err := h.formatV5OrderDetail(&V5OrderResponse{
		ContractCode:      "BTC-USDT",
		OrderID:           "1",
		ClientOrderID:     "2",
		Side:              "buy",
		Type:              orderPriceTypePostOnly,
		State:             "filled",
		TimeInForce:       "gtc",
		MarginMode:        "cross",
		Price:             100,
		Volume:            2,
		TradeVolume:       1,
		TradeTurnover:     100,
		TradeAveragePrice: 100,
		Fee:               0.1,
		FeeCurrency:       "USDT",
		LeverageRate:      5,
		ReduceOnly:        true,
	}, asset.USDTMarginedFutures)
	require.NoError(t, err, "formatV5OrderDetail must not error")
	assert.Equal(t, "1", detail.OrderID, "order ID should match")
	assert.Equal(t, order.Buy, detail.Side, "side should match")
	assert.Equal(t, order.Limit, detail.Type, "type should match")
	assert.Equal(t, order.Filled, detail.Status, "status should match")
	assert.Equal(t, order.PostOnly, detail.TimeInForce, "post-only order should retain its time in force")
	assert.Equal(t, margin.Multi, detail.MarginType, "margin type should match")
	assert.Equal(t, 1.0, detail.RemainingAmount, "remaining amount should match")

	detail, err = h.formatV5OrderDetail(&V5OrderResponse{
		ContractCode: "BTC-USDT",
		Side:         "sell",
		Type:         "limit",
		State:        "partially_canceled",
		TimeInForce:  "gtc",
		MarginMode:   "isolated",
	}, asset.USDTMarginedFutures)
	require.NoError(t, err, "formatV5OrderDetail must accept documented partially-cancelled states")
	assert.Equal(t, order.PartiallyCancelled, detail.Status, "partially-cancelled state should be retained")
}

// assertLiveOrderInfo places an order far from the market on the asset's BTC contract and checks GetOrderInfo returns
// it resting on the book
func assertLiveOrderInfo(t *testing.T, a asset.Item) {
	t.Helper()
	placed := liveTestOrder(t, a)
	result, err := e.GetOrderInfo(t.Context(), placed.OrderID, placed.Pair, a)
	require.NoError(t, err, "GetOrderInfo must not error")
	assert.Equal(t, placed.OrderID, result.OrderID, "GetOrderInfo should return the order placed")
	assert.Equal(t, order.Buy, result.Side, "GetOrderInfo should return the order's side")
	assert.True(t, result.Pair.Equal(placed.Pair), "GetOrderInfo should return the order's contract")
}

func TestGetOrderInfo(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		if !mockTests {
			orders, err := e.GetOrders(t.Context(), &OrdersRequest{Symbol: btcusdtPair, States: "filled,partial-canceled,canceled", Size: 1})
			require.NoError(t, err, "GetOrders must not error")
			if len(orders) == 0 {
				t.Skip("The account has no recent BTC-USDT order to look up")
			}
			id := strconv.FormatUint(orders[0].ID, 10)
			result, err := e.GetOrderInfo(t.Context(), id, btcusdtPair, asset.Spot)
			require.NoError(t, err, "GetOrderInfo must not error")
			assert.Equal(t, id, result.OrderID, "GetOrderInfo should return the order's exchange ID")
			assert.Equal(t, orders[0].ClientOrderID, result.ClientOrderID, "GetOrderInfo should return the order's client order ID")
			assert.Equal(t, strconv.FormatUint(orders[0].AccountID, 10), result.AccountID, "GetOrderInfo should return the order's account ID")
			return
		}
		// ADA-USDT is available but not enabled
		ex := newTestExchange(t)
		result, err := ex.GetOrderInfo(t.Context(), "357632718898331", currency.NewPair(currency.ADA, currency.USDT), asset.Spot)
		require.NoError(t, err, "GetOrderInfo must not error")
		exp := &order.Detail{
			TimeInForce:     order.PostOnly,
			Price:           1,
			Amount:          5,
			RemainingAmount: 5,
			Exchange:        ex.Name,
			OrderID:         "357632718898331",
			ClientOrderID:   "23456",
			AccountID:       "13496526",
			Type:            order.Limit,
			Side:            order.Buy,
			Status:          order.New,
			AssetType:       asset.Spot,
			Date:            time.UnixMilli(1630649406687),
			Pair:            currency.NewPairWithDelimiter("ADA", "USDT", "-"),
		}
		assert.Equal(t, exp, result, "GetOrderInfo should return the order")
	})
	t.Run("unknown spot order", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		ex := e
		if mockTests {
			ex = newReplyServerExchange(t, http.MethodGet, "/v1/order/orders/9223372036854775807", `{"status":"error","err-code":"base-record-invalid","err-msg":"record invalid","data":null}`, nil)
		}
		_, err := ex.GetOrderInfo(t.Context(), "9223372036854775807", btcusdtPair, asset.Spot)
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetOrderInfo must return HTX's refusal of an order the account does not hold")
	})
	for _, tc := range []struct {
		name, state, orderType string
		exp                    order.Detail
	}{
		{
			name: "spot stop order awaiting its trigger", state: "created", orderType: "buy-stop-limit",
			exp: order.Detail{Type: order.StopLimit, Side: order.Buy, Status: order.Pending},
		},
		{
			name: "spot order being cancelled", state: "canceling", orderType: "sell-limit",
			exp: order.Detail{Type: order.Limit, Side: order.Sell, Status: order.PendingCancel},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders/357632718898331", `{"status":"ok","data":{"id":357632718898331,"symbol":"btcusdt","account-id":13496526,"client-order-id":"23456","amount":"5.000000000000000000","price":"1.000000000000000000","created-at":1630649406687,"type":"`+tc.orderType+`","field-amount":"0.0","field-cash-amount":"0.0","field-fees":"0.0","finished-at":0,"source":"spot-api","state":"`+tc.state+`","canceled-at":0}}`, nil)
			result, err := ex.GetOrderInfo(t.Context(), "357632718898331", btcusdtPair, asset.Spot)
			require.NoError(t, err, "GetOrderInfo must not error")
			exp := tc.exp
			exp.Exchange, exp.OrderID, exp.ClientOrderID, exp.AccountID = ex.Name, "357632718898331", "23456", "13496526"
			exp.Date, exp.Price, exp.Amount, exp.RemainingAmount, exp.AssetType = time.UnixMilli(1630649406687), 1, 5, 5, asset.Spot
			assert.True(t, result.Pair.Equal(btcusdtPair), "GetOrderInfo should return the order's pair")
			exp.Pair = result.Pair
			assert.Equal(t, &exp, result, "GetOrderInfo should convert the order's state")
		})
	}
	t.Run("coinmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assertLiveOrderInfo(t, asset.CoinMarginedFutures)
			return
		}
		result, err := e.GetOrderInfo(t.Context(), "771043577949732864", btcusdPair, asset.CoinMarginedFutures)
		require.NoError(t, err, "GetOrderInfo must not error")
		exp := &order.Detail{
			TimeInForce:     order.PostOnly,
			Leverage:        20,
			Price:           0.6,
			Amount:          1,
			RemainingAmount: 1,
			CostAsset:       currency.USD,
			FeeAsset:        currency.THETA,
			Exchange:        e.Name,
			OrderID:         "771043577949732864",
			Type:            order.Limit,
			Side:            order.Buy,
			Status:          order.Active,
			AssetType:       asset.CoinMarginedFutures,
			Date:            time.UnixMilli(1603872714279),
			LastUpdated:     time.UnixMilli(1603872714279),
			Pair:            btcusdPair,
			MarginType:      margin.Isolated,
		}
		assert.Equal(t, exp, result, "GetOrderInfo should return the order")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assertLiveOrderInfo(t, asset.USDTMarginedFutures)
			return
		}
		result, err := e.GetOrderInfo(t.Context(), "1463958523020918784", btcusdtPair, asset.USDTMarginedFutures)
		require.NoError(t, err, "GetOrderInfo must not error")
		exp := &order.Detail{
			TimeInForce:   order.GoodTillCancel,
			Leverage:      10,
			Price:         5000,
			CostAsset:     currency.USDT,
			FeeAsset:      currency.USDT,
			Exchange:      e.Name,
			OrderID:       "1463958523020918784",
			ClientOrderID: "5",
			Type:          order.Limit,
			Side:          order.Buy,
			Status:        order.New,
			AssetType:     asset.USDTMarginedFutures,
			Date:          time.UnixMilli(1769076510922),
			LastUpdated:   time.UnixMilli(1769076510922),
			Pair:          btcusdtPair,
			MarginType:    margin.Multi,
		}
		assert.Equal(t, exp, result, "GetOrderInfo should return the order")
	})
	t.Run("futures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assertLiveOrderInfo(t, asset.Futures)
			return
		}
		result, err := e.GetOrderInfo(t.Context(), "773119326353580033", documentedDeliveryContract, asset.Futures)
		require.NoError(t, err, "GetOrderInfo must not error")
		exp := &order.Detail{
			TimeInForce:          order.PostOnly,
			Leverage:             10,
			Price:                0.0933,
			Amount:               1,
			AverageExecutedPrice: 0.0933,
			ExecutedAmount:       1,
			Cost:                 10,
			CostAsset:            currency.USD,
			Fee:                  0.021436227224008574,
			FeeAsset:             currency.ADA,
			Exchange:             e.Name,
			OrderID:              "773119326353580033",
			Type:                 order.Limit,
			Side:                 order.Sell,
			Status:               order.Filled,
			AssetType:            asset.Futures,
			Date:                 time.UnixMilli(1604367611263),
			LastUpdated:          time.UnixMilli(1604367611263),
			Pair:                 currency.NewPair(currency.ADA, currency.NewCode("201225")),
			MarginType:           margin.Isolated,
		}
		assert.Equal(t, exp, result, "GetOrderInfo should return the order")
	})
	t.Run("spot client order ID", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, field, id string
		}{
			{name: "provided", field: `,"client-order-id":"strategy-entry-19"`, id: "strategy-entry-19"},
			{name: "omitted"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				response := fmt.Sprintf(`{"status":"ok","data":{"id":19,"account-id":72,"symbol":"btcusdt","type":"buy-limit","state":"filled"%s}}`, tc.field)
				h := newReplyServerExchange(t, http.MethodGet, "/v1/order/orders/19", response, nil)
				got, err := h.GetOrderInfo(t.Context(), "19", btcusdtPair, asset.Spot)
				require.NoError(t, err, "spot order must decode")
				assert.Equal(t, "19", got.OrderID, "exchange order ID should be retained")
				assert.Equal(t, "72", got.AccountID, "account ID should be retained")
				assert.Equal(t, tc.id, got.ClientOrderID, "client order ID should be retained when supplied")
			})
		}
	})
	t.Run("V5 execution prices and cost", func(t *testing.T) {
		t.Parallel()
		// Volumes count contracts of 0.001 BTC or 0.01 ETH, so turnover differs from volume times average price.
		type testCase struct {
			name, data                                        string
			pair                                              currency.Pair
			side                                              order.Side
			status                                            order.Status
			price, amount, executed, remaining, cost, average float64
		}
		for _, tc := range []testCase{
			{name: "partially filled sell", data: `"contract_code":"BTC-USDT","side":"sell","state":"partially_filled","price":"100","volume":"4000","trade_volume":"3000","trade_turnover":"303","trade_avg_price":"101"`, pair: btcusdtPair, side: order.Sell, status: order.PartiallyFilled, price: 100, amount: 4000, executed: 3000, remaining: 1000, cost: 303, average: 101},
			{name: "filled sell", data: `"contract_code":"BTC-USDT","side":"sell","state":"filled","price":"100","volume":"3","trade_volume":"3","trade_turnover":"0.303","trade_avg_price":"101"`, pair: btcusdtPair, side: order.Sell, status: order.Filled, price: 100, amount: 3, executed: 3, cost: 0.303, average: 101},
			{name: "partially filled buy", data: `"contract_code":"BTC-USDT","side":"buy","state":"partially_filled","price":"100","volume":"4","trade_volume":"3","trade_turnover":"0.297","trade_avg_price":"99"`, pair: btcusdtPair, side: order.Buy, status: order.PartiallyFilled, price: 100, amount: 4, executed: 3, remaining: 1, cost: 0.297, average: 99},
			{name: "filled buy", data: `"contract_code":"BTC-USDT","side":"buy","state":"filled","price":"100","volume":"3","trade_volume":"3","trade_turnover":"0.297","trade_avg_price":"99"`, pair: btcusdtPair, side: order.Buy, status: order.Filled, price: 100, amount: 3, executed: 3, cost: 0.297, average: 99},
			{name: "ETH-USDT partially filled sell", data: `"contract_code":"ETH-USDT","side":"sell","state":"partially_filled","price":"3000","volume":"4","trade_volume":"3","trade_turnover":"90.03","trade_avg_price":"3001"`, pair: currency.NewPairWithDelimiter("ETH", "USDT", "-"), side: order.Sell, status: order.PartiallyFilled, price: 3000, amount: 4, executed: 3, remaining: 1, cost: 90.03, average: 3001},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h := newReplyServerExchange(t, http.MethodGet, "/v5/trade/order", `{"code":200,"data":{"order_id":"9","type":"limit","time_in_force":"gtc","margin_mode":"cross",`+tc.data+`}}`, nil)
				got, err := h.GetOrderInfo(t.Context(), "9", tc.pair, asset.USDTMarginedFutures)
				require.NoError(t, err, "V5 order must decode")
				exp := order.Detail{
					Exchange:             h.Name,
					OrderID:              "9",
					Pair:                 tc.pair,
					Type:                 order.Limit,
					Side:                 tc.side,
					TimeInForce:          order.GoodTillCancel,
					Status:               tc.status,
					Price:                tc.price,
					Amount:               tc.amount,
					ExecutedAmount:       tc.executed,
					RemainingAmount:      tc.remaining,
					Cost:                 tc.cost,
					CostAsset:            currency.USDT,
					AverageExecutedPrice: tc.average,
					FeeAsset:             currency.USDT,
					AssetType:            asset.USDTMarginedFutures,
					MarginType:           margin.Multi,
				}
				assert.Equal(t, exp, *got, "V5 order detail should retain HTX's turnover and execution prices")
			})
		}
	})
	t.Run("derivative mapping", func(t *testing.T) {
		t.Parallel()
		const fields = `"volume":4,"price":0.1,"order_price_type":"ioc","direction":"sell","offset":"close","lever_rate":10,"order_id_str":"9","client_order_id":55,"created_at":1604367611263,"trade_volume":3,"trade_turnover":30,"trade_avg_price":0.09,"fee":-0.02,"status":5,"fee_asset":"ADA","liquidation_type":"0","canceled_at":1604367700000`
		type testCase struct {
			name      string
			asset     asset.Item
			pair      currency.Pair
			path      string
			body      map[string]any
			data      string
			costAsset currency.Code
		}
		for _, tc := range []testCase{
			{name: "delivery", asset: asset.Futures, pair: currency.NewPair(currency.ADA, currency.NewCode("201225")), path: "/api/v1/contract_order_info", body: map[string]any{"symbol": "ADA", "order_id": "9"}, data: `{"symbol":"ADA","contract_code":"ADA201225","contract_type":"quarter",` + fields + `}`, costAsset: currency.USD},
			{name: "coin margined", asset: asset.CoinMarginedFutures, pair: currency.NewPairWithDelimiter("ADA", "USD", "-"), path: "/swap-api/v1/swap_order_info", body: map[string]any{"contract_code": "ADA-USD", "order_id": "9"}, data: `{"symbol":"ADA","contract_code":"ADA-USD",` + fields + `}`, costAsset: currency.USD},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, tc.path, r.URL.Path, "GetOrderInfo should read the order")
					var body map[string]any
					if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the request body should decode") {
						assert.Equal(t, tc.body, body, "GetOrderInfo should name the order and its underlying or contract")
					}
					_, err := w.Write([]byte(`{"status":"ok","data":[` + tc.data + `]}`))
					assert.NoError(t, err, "Write should not error")
				}))
				detail, err := h.GetOrderInfo(t.Context(), "9", tc.pair, tc.asset)
				require.NoError(t, err, "derivative order information must decode")
				exp := order.Detail{
					Exchange:             h.Name,
					OrderID:              "9",
					ClientOrderID:        "55",
					Pair:                 tc.pair,
					Type:                 order.Limit,
					Side:                 order.Sell,
					TimeInForce:          order.ImmediateOrCancel,
					Date:                 time.UnixMilli(1604367611263),
					CloseTime:            time.UnixMilli(1604367700000),
					Status:               order.PartiallyCancelled,
					Price:                0.1,
					Amount:               4,
					ExecutedAmount:       3,
					RemainingAmount:      1,
					Cost:                 30,
					CostAsset:            tc.costAsset,
					AverageExecutedPrice: 0.09,
					Fee:                  0.02,
					FeeAsset:             currency.ADA,
					Leverage:             10,
					ReduceOnly:           true,
					AssetType:            tc.asset,
					MarginType:           margin.Isolated,
					LastUpdated:          time.UnixMilli(1604367700000),
				}
				assert.Equal(t, exp, *detail, "order detail should map every documented field")
			})
		}
	})
	type testCase struct {
		name      string
		asset     asset.Item
		pair      currency.Pair
		path      string
		data      string
		closeTime time.Time
		cost      float64
	}
	for _, tc := range []testCase{
		{
			name: "delivery filled", asset: asset.Futures,
			pair: currency.NewPair(currency.ADA, currency.NewCode("201225")), path: "/api/v1/contract_order_info",
			data: `{"symbol":"ADA","contract_code":"ADA201225","contract_type":"quarter","volume":1,"price":0.0933,"order_price_type":"post_only","direction":"sell","offset":"open","lever_rate":10,"order_id_str":"1","created_at":1604367611263,"trade_volume":1,"trade_turnover":10,"trade_avg_price":0.0933,"status":6,"fee_asset":"ADA","liquidation_type":LIQUIDATION_TYPE,"canceled_at":0}`,
			cost: 10,
		},
		{
			name: "delivery partially cancelled", asset: asset.Futures,
			pair: currency.NewPair(currency.ADA, currency.NewCode("201225")), path: "/api/v1/contract_order_info",
			data:      `{"symbol":"ADA","contract_code":"ADA201225","contract_type":"quarter","volume":2,"price":0.0933,"order_price_type":"post_only","direction":"sell","offset":"open","lever_rate":10,"order_id_str":"1","created_at":1604367611263,"trade_volume":1,"trade_turnover":10,"trade_avg_price":0.0933,"status":5,"fee_asset":"ADA","liquidation_type":LIQUIDATION_TYPE,"canceled_at":1604367700000}`,
			closeTime: time.UnixMilli(1604367700000), cost: 10,
		},
		{
			name: "coin margined cancelled", asset: asset.CoinMarginedFutures,
			pair: currency.NewPair(currency.THETA, currency.USD), path: "/swap-api/v1/swap_order_info",
			data:      `{"symbol":"THETA","contract_code":"THETA-USD","volume":1,"price":0.6,"order_price_type":"post_only","direction":"buy","offset":"open","lever_rate":20,"order_id_str":"1","created_at":1603872714279,"trade_volume":0,"trade_turnover":0,"trade_avg_price":null,"margin_frozen":0.8333333333333334,"status":7,"fee_asset":"THETA","liquidation_type":LIQUIDATION_TYPE,"canceled_at":1603872800000}`,
			closeTime: time.UnixMilli(1603872800000),
		},
	} {
		for _, liquidationType := range []string{`"0"`, `0`} {
			t.Run(tc.name+" liquidation type "+liquidationType, func(t *testing.T) {
				t.Parallel()
				response := `{"status":"ok","data":[` + strings.ReplaceAll(tc.data, "LIQUIDATION_TYPE", liquidationType) + `]}`
				h := newReplyServerExchange(t, http.MethodPost, tc.path, response, nil)
				detail, err := h.GetOrderInfo(t.Context(), "1", tc.pair, tc.asset)
				require.NoError(t, err, "derivative order information must decode")
				assert.Equal(t, "1", detail.OrderID, "order ID should match")
				assert.Equal(t, tc.closeTime, detail.CloseTime, "close time should match the cancellation timestamp")
				assert.Equal(t, tc.cost, detail.Cost, "cost should match the executed turnover")
				assert.Equal(t, currency.USD, detail.CostAsset, "inverse contract turnover should be denominated in USD")
			})
		}
	}

	for _, tc := range []struct {
		name, orderID string
		pair          currency.Pair
		a             asset.Item
		err           error
	}{
		{name: "no order ID", pair: btcusdtPair, a: asset.Spot, err: order.ErrOrderIDNotSet},
		{name: "empty pair", orderID: "1", a: asset.Spot, err: currency.ErrCurrencyPairEmpty},
		{name: "unsupported asset", orderID: "1", pair: btcusdtPair, a: asset.Binary, err: asset.ErrNotSupported},
		{name: "non-numeric spot order ID", orderID: "invalid", pair: btcusdtPair, a: asset.Spot, err: strconv.ErrSyntax},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetOrderInfo(t.Context(), tc.orderID, tc.pair, tc.a)
			require.ErrorIs(t, err, tc.err, "GetOrderInfo must reject the lookup")
		})
	}
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "Setup must not error")
		type validationCase struct {
			name  string
			pair  currency.Pair
			asset asset.Item
		}
		for _, tt := range []validationCase{
			{name: "spot", pair: btcusdtPair, asset: asset.Spot},
			{name: "coin margined futures", pair: btcusdPair, asset: asset.CoinMarginedFutures},
			{name: "usdt margined futures", pair: btcusdtPair, asset: asset.USDTMarginedFutures},
			{name: "futures", pair: btccwPair, asset: asset.Futures},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.GetOrderInfo(t.Context(), "1", tt.pair, tt.asset)
				require.ErrorIs(t, err, exchange.ErrAuthenticationSupportNotEnabled, "GetOrderInfo must require credentials")
			})
		}
	})
	type orderResponseCase struct {
		name               string
		method             string
		path               string
		pair               currency.Pair
		asset              asset.Item
		response           string
		expectedMarginMode string
		expectedType       order.Type
		expectedTIF        order.TimeInForce
	}
	for _, tt := range []orderResponseCase{
		{
			name: "spot maker response", method: http.MethodGet, path: "/v1/order/orders/1", pair: btcusdtPair, asset: asset.Spot,
			response:     `{"status":"ok","data":{"id":1,"symbol":"btcusdt","account-id":2,"amount":"2","price":"100","type":"buy-limit-maker","state":"filled","field-amount":"1","field-cash-amount":"100","field-fees":"0.1"}}`,
			expectedType: order.Limit, expectedTIF: order.PostOnly,
		},
		{
			name: "spot IOC response", method: http.MethodGet, path: "/v1/order/orders/1", pair: btcusdtPair, asset: asset.Spot,
			response:     `{"status":"ok","data":{"id":1,"symbol":"btcusdt","amount":"2","price":"100","type":"buy-ioc","state":"filled","field-amount":"1","field-cash-amount":"100","field-fees":"0.1"}}`,
			expectedType: order.Limit, expectedTIF: order.ImmediateOrCancel,
		},
		{
			name: "spot stop limit response", method: http.MethodGet, path: "/v1/order/orders/1", pair: btcusdtPair, asset: asset.Spot,
			response:     `{"status":"ok","data":{"id":1,"symbol":"btcusdt","account-id":2,"amount":"2","price":"100","type":"buy-stop-limit","state":"filled","filled-amount":"1","filled-cash-amount":"100","filled-fees":"0.1"}}`,
			expectedType: order.StopLimit,
		},
		{
			name: "spot limit FOK response", method: http.MethodGet, path: "/v1/order/orders/1", pair: btcusdtPair, asset: asset.Spot,
			response:     `{"status":"ok","data":{"id":1,"symbol":"btcusdt","account-id":2,"amount":"2","price":"100","type":"sell-limit-fok","state":"filled","filled-amount":"1","filled-cash-amount":"100","filled-fees":"0.1"}}`,
			expectedType: order.Limit, expectedTIF: order.FillOrKill,
		},
		{
			name: "spot stop limit FOK response", method: http.MethodGet, path: "/v1/order/orders/1", pair: btcusdtPair, asset: asset.Spot,
			response:     `{"status":"ok","data":{"id":1,"symbol":"btcusdt","account-id":2,"amount":"2","price":"100","type":"buy-stop-limit-fok","state":"filled","filled-amount":"1","filled-cash-amount":"100","filled-fees":"0.1"}}`,
			expectedType: order.StopLimit, expectedTIF: order.FillOrKill,
		},
		{
			name: "coin margined response", method: http.MethodPost, path: "/swap-api/v1/swap_order_info", pair: btcusdPair, asset: asset.CoinMarginedFutures,
			response: `{"status":"ok","data":[{"contract_code":"BTC-USD","volume":2,"price":100,"order_price_type":"limit","direction":"buy","offset":"close","lever_rate":5,"order_id":1,"order_id_str":"1","client_order_id":2,"trade_volume":1,"trade_turnover":100,"fee":-0.1,"trade_avg_price":100,"status":6,"fee_asset":"BTC"}]}`,
		},
		{
			name: "USDT margined response", method: http.MethodGet, path: "/v5/trade/order", pair: btcusdtPair, asset: asset.USDTMarginedFutures,
			response:           `{"code":200,"data":{"id":"1","contract_code":"BTC-USDT","order_id":"1","client_order_id":"2","side":"buy","type":"limit","state":"filled","time_in_force":"rpi","margin_mode":"isolated","price":"100","volume":"2","trade_volume":"1","trade_turnover":"100","trade_avg_price":"100","fee":"-0.1","fee_currency":"USDT","lever_rate":"5","reduce_only":true}}`,
			expectedMarginMode: "cross",
		},
		{
			name: "delivery futures response", method: http.MethodPost, path: "/api/v1/contract_order_info", pair: btccwPair, asset: asset.Futures,
			response: `{"status":"ok","data":[{"contract_code":"BTC_CW","volume":2,"price":100,"order_price_type":"limit","direction":"buy","offset":"close","lever_rate":5,"order_id":1,"order_id_str":"1","client_order_id":2,"trade_volume":1,"trade_turnover":100,"fee":-0.1,"trade_avg_price":100,"status":6,"fee_asset":"BTC"}]}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var check func(*http.Request)
			if tt.expectedMarginMode != "" {
				check = func(r *http.Request) {
					assert.Equal(t, tt.expectedMarginMode, r.URL.Query().Get("margin_mode"), "GetOrderInfo should query a concrete margin mode")
				}
			}
			h := newReplyServerExchange(t, tt.method, tt.path, tt.response, check)
			detail, err := h.GetOrderInfo(t.Context(), "1", tt.pair, tt.asset)
			require.NoError(t, err, "GetOrderInfo must not error")
			assert.Equal(t, "1", detail.OrderID, "order ID should match")
			assert.Equal(t, 2.0, detail.Amount, "amount should match")
			assert.Equal(t, 1.0, detail.ExecutedAmount, "executed amount should match")
			assert.Equal(t, 0.1, detail.Fee, "charged fee should be positive for every asset")
			assert.Equal(t, 100.0, detail.Cost, "executed cost should match")
			stored := &order.Detail{OrderID: detail.OrderID, Exchange: detail.Exchange, Pair: detail.Pair, AssetType: detail.AssetType}
			require.NoError(t, stored.UpdateOrderFromDetail(detail), "order store must accept the completed order")
			assert.Equal(t, detail.Fee, stored.Fee, "order store should record the charged fee")
			assert.Equal(t, detail.ExecutedAmount, stored.ExecutedAmount, "order store should record executed volume")
			assert.Equal(t, tt.asset, detail.AssetType, "asset type should match")
			if tt.expectedType != order.UnknownType {
				assert.Equal(t, tt.expectedType, detail.Type, "order type should match")
				assert.Equal(t, tt.expectedTIF, detail.TimeInForce, "time in force should match")
			}
		})
	}
	t.Run("USDT isolated fallback after cross error", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int64
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v5/trade/order", r.URL.Path, "order endpoint should match")
			calls.Add(1)
			if r.URL.Query().Get("margin_mode") == "cross" {
				_, _ = w.Write([]byte(`{"code":1048,"message":"order not found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"contract_code":"BTC-USDT","order_id":"1","side":"buy","type":"limit","state":"filled","time_in_force":"rpi","margin_mode":"isolated","price":"100","volume":"2","trade_volume":"1"}}`))
		}))

		detail, err := h.GetOrderInfo(t.Context(), "1", btcusdtPair, asset.USDTMarginedFutures)
		require.NoError(t, err, "GetOrderInfo must try isolated margin after a cross-margin lookup error")
		assert.Equal(t, margin.Isolated, detail.MarginType, "isolated order should retain its margin type")
		assert.Equal(t, int64(2), calls.Load(), "both margin modes should be queried")
	})
}

func TestFormatExchangeKlineInterval(t *testing.T) {
	t.Parallel()
	type testCase struct {
		interval kline.Interval
		output   string
	}
	for _, tt := range []testCase{
		{kline.OneMin, "1min"},
		{kline.FourHour, "4hour"},
		{kline.OneDay, "1day"},
		{kline.OneWeek, "1week"},
		{kline.OneMonth, "1mon"},
		{kline.OneYear, "1year"},
		{kline.TwoWeek, ""},
	} {
		assert.Equalf(t, tt.output, e.FormatExchangeKlineInterval(tt.interval), "FormatExchangeKlineInterval should return correctly for %s", tt.output)
	}
}

func TestGetRecentTrades(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetRecentTrades(t.Context(), btcusdtPair, asset.Binary)
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetRecentTrades must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
	}{
		{a: asset.Spot, pair: btcusdtPair},
		{a: asset.Futures, pair: btccwPair},
		{a: asset.CoinMarginedFutures, pair: btcusdPair},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			result, err := e.GetRecentTrades(t.Context(), tc.pair, tc.a)
			require.NoErrorf(t, err, "GetRecentTrades must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, expectedRecentTrades(e.Name)[tc.a], result, "GetRecentTrades should return HTX's latest trades, oldest first")
				return
			}
			require.NotEmpty(t, result, "GetRecentTrades must return the latest trades")
			for i := range result {
				assert.Positivef(t, result[i].Price, "trade %s should have a price", result[i].TID)
				assert.Positivef(t, result[i].Amount, "trade %s should have an amount", result[i].TID)
			}
		})
	}
	type testCase struct {
		asset asset.Item
		path  string
		pair  currency.Pair
	}
	for _, tc := range []testCase{
		{asset.CoinMarginedFutures, "/swap-ex/market/history/trade", btcusdPair},
		{asset.USDTMarginedFutures, "/linear-swap-ex/market/history/trade", btcusdtPair},
	} {
		t.Run(tc.asset.String()+" nested batches", func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, tc.path, `{"status":"ok","data":[{"id":1,"ts":1604312615051,"data":[{"id":123,"price":10,"amount":2,"quantity":0.002,"direction":"buy","ts":1604312615051},{"id":124,"price":11,"amount":3,"quantity":0.003,"direction":"sell","ts":1604312615052}]}]}`, nil)
			trades, err := h.GetRecentTrades(t.Context(), tc.pair, tc.asset)
			require.NoError(t, err, "recent trades must decode")
			require.Len(t, trades, 2, "nested executions must be flattened")
			assert.Equal(t, "123", trades[0].TID, "execution ID should be retained")
			assert.Equal(t, 10.0, trades[0].Price, "price should decode")
			assert.Equal(t, 0.002, trades[0].Amount, "amount should be the base currency quantity, not the contracts")
			assert.Equal(t, order.Buy, trades[0].Side, "buy side should decode")
			assert.Equal(t, order.Sell, trades[1].Side, "sell side should decode")
		})
	}
}

// expectedRecentTrades returns the trades an exchange returns from the recorded replies, by asset; contract trades
// count their amount in the base currency, which HTX names quantity
func expectedRecentTrades(exchangeName string) map[asset.Item][]trade.Data {
	return map[asset.Item][]trade.Data{
		asset.Spot: {
			{
				TID:          "103670590082",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61371,
				Amount:       0.517827,
				Timestamp:    time.UnixMilli(1795411161054),
			},
			{
				TID:          "103670590084",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61365.46,
				Amount:       0.028642,
				Timestamp:    time.UnixMilli(1795411164503),
			},
			{
				TID:          "103670590083",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61367.18,
				Amount:       0.028642,
				Timestamp:    time.UnixMilli(1795411164503),
			},
			{
				TID:          "103670590086",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61364,
				Amount:       0.022756,
				Timestamp:    time.UnixMilli(1795411165851),
			},
			{
				TID:          "103670590085",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61364,
				Amount:       0.00072,
				Timestamp:    time.UnixMilli(1795411165851),
			},
			{
				TID:          "103670590088",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61337,
				Amount:       0.017718,
				Timestamp:    time.UnixMilli(1795411212798),
			},
			{
				TID:          "103670590087",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.NewCode("btc"), currency.NewCode("usdt")),
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61337,
				Amount:       0.00072,
				Timestamp:    time.UnixMilli(1795411212798),
			},
		},
		asset.Futures: {
			{
				TID:          "2648000558581150000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.BTC, currency.NewCode("CW")),
				AssetType:    asset.Futures,
				Side:         order.Buy,
				Price:        60247.65,
				Amount:       0.006639263108187622,
				Timestamp:    time.UnixMilli(1795289069229),
			},
			{
				TID:          "2648000558600220000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.BTC, currency.NewCode("CW")),
				AssetType:    asset.Futures,
				Side:         order.Buy,
				Price:        60251.55,
				Amount:       0.0033194166789070156,
				Timestamp:    time.UnixMilli(1795289118229),
			},
			{
				TID:          "2648000558620770000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.BTC, currency.NewCode("CW")),
				AssetType:    asset.Futures,
				Side:         order.Sell,
				Price:        60249.15,
				Amount:       0.006639097812998191,
				Timestamp:    time.UnixMilli(1795289170803),
			},
			{
				TID:          "2648000558639830000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.BTC, currency.NewCode("CW")),
				AssetType:    asset.Futures,
				Side:         order.Buy,
				Price:        60243.95,
				Amount:       0.0033198354357574494,
				Timestamp:    time.UnixMilli(1795289219804),
			},
			{
				TID:          "2648000558666670000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPair(currency.BTC, currency.NewCode("CW")),
				AssetType:    asset.Futures,
				Side:         order.Buy,
				Price:        60273.95,
				Amount:       0.0033181830625004668,
				Timestamp:    time.UnixMilli(1795289287881),
			},
		},
		asset.CoinMarginedFutures: {
			{
				TID:          "1000050000109590000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USD", "-"),
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Buy,
				Price:        60802.5,
				Amount:       0.0032893384318079025,
				Timestamp:    time.UnixMilli(1795352467536),
			},
			{
				TID:          "1000050000115930000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USD", "-"),
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Buy,
				Price:        60802.6,
				Amount:       0.016446665109715704,
				Timestamp:    time.UnixMilli(1795352482770),
			},
			{
				TID:          "1000050000124230000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USD", "-"),
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Sell,
				Price:        60695.2,
				Amount:       0.006590306976498966,
				Timestamp:    time.UnixMilli(1795352510299),
			},
			{
				TID:          "1000050000124460000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USD", "-"),
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Sell,
				Price:        60695.2,
				Amount:       0.003295153488249483,
				Timestamp:    time.UnixMilli(1795352510339),
			},
			{
				TID:          "1000050000124470000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USD", "-"),
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Sell,
				Price:        60695.2,
				Amount:       0.003295153488249483,
				Timestamp:    time.UnixMilli(1795352510340),
			},
		},
		asset.USDTMarginedFutures: {
			{
				TID:          "1001349390993550000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USDT", "-"),
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Buy,
				Price:        61244,
				Amount:       0.002,
				Timestamp:    time.UnixMilli(1795405678386),
			},
			{
				TID:          "1001349390996780000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USDT", "-"),
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Buy,
				Price:        61244,
				Amount:       0.002,
				Timestamp:    time.UnixMilli(1795405679327),
			},
			{
				TID:          "1001349390999720000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USDT", "-"),
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61243.9,
				Amount:       0.032,
				Timestamp:    time.UnixMilli(1795405680265),
			},
			{
				TID:          "1001349391100570000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USDT", "-"),
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61278.3,
				Amount:       0.36,
				Timestamp:    time.UnixMilli(1795405685898),
			},
			{
				TID:          "1001349391108340000",
				Exchange:     exchangeName,
				CurrencyPair: currency.NewPairWithDelimiter("BTC", "USDT", "-"),
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61272.7,
				Amount:       0.822,
				Timestamp:    time.UnixMilli(1795405687788),
			},
		},
	}
}

func TestGetHistoricTrades(t *testing.T) {
	t.Parallel()
	_, err := e.GetHistoricTrades(t.Context(), btcusdtPair, asset.Spot, time.Now().Add(-time.Minute*15), time.Now())
	require.ErrorIs(t, err, common.ErrFunctionNotSupported, "GetHistoricTrades must report HTX has no trade history by time")
}

func TestGetV5PositionModeName(t *testing.T) {
	t.Parallel()
	t.Run("each API key's mode read once", func(t *testing.T) {
		t.Parallel()
		var mu sync.Mutex
		reads := make(map[string]int)
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v5/position/mode", r.URL.Path, "only the position mode should be read")
			key := r.URL.Query().Get("AccessKeyId")
			mu.Lock()
			reads[key]++
			mu.Unlock()
			mode := "single_side"
			if key == "second-account" {
				mode = "dual_side"
			}
			_, err := w.Write([]byte(`{"code":200,"data":{"position_mode":"` + mode + `"}}`))
			assert.NoError(t, err, "Write should not error")
		}))
		for _, tc := range []struct{ key, mode string }{{key: "first-account", mode: "single_side"}, {key: "second-account", mode: "dual_side"}} {
			ctx := accounts.DeployCredentialsToContext(t.Context(), &accounts.Credentials{Key: tc.key, Secret: "test-secret"})
			for range 2 {
				mode, err := ex.getV5PositionModeName(ctx)
				require.NoErrorf(t, err, "getV5PositionModeName must not error for %s", tc.key)
				assert.Equalf(t, tc.mode, mode, "getV5PositionModeName should return %s's mode", tc.key)
			}
		}
		assert.Equal(t, map[string]int{"first-account": 1, "second-account": 1}, reads, "getV5PositionModeName should read each API key's mode once")
	})
	for _, tc := range []struct {
		name      string
		setReply  string
		setErr    error
		wantMode  string
		wantReads int64
	}{
		{name: "mode set through GoCryptoTrader replaces the cached one", setReply: `{"code":200,"data":{"position_mode":"dual_side"}}`, wantMode: "dual_side", wantReads: 1},
		{name: "failed mode change drops the cached one", setReply: `{"code":1065,"message":"position mode change failed"}`, setErr: request.ErrAuthRequestFailed, wantMode: "single_side", wantReads: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var reads atomic.Int64
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v5/position/mode", r.URL.Path, "only the position mode should be read or set")
				reply := tc.setReply
				if r.Method == http.MethodGet {
					reads.Add(1)
					reply = `{"code":200,"data":{"position_mode":"single_side"}}`
				}
				_, err := w.Write([]byte(reply))
				assert.NoError(t, err, "Write should not error")
			}))
			mode, err := ex.getV5PositionModeName(t.Context())
			require.NoError(t, err, "getV5PositionModeName must not error")
			require.Equal(t, "single_side", mode, "getV5PositionModeName must return the account's mode")
			_, err = ex.SetV5PositionMode(t.Context(), "dual_side")
			if tc.setErr != nil {
				require.ErrorIs(t, err, tc.setErr, "SetV5PositionMode must return HTX's refusal")
			} else {
				require.NoError(t, err, "SetV5PositionMode must not error")
			}
			mode, err = ex.getV5PositionModeName(t.Context())
			require.NoError(t, err, "getV5PositionModeName must not error after the mode change")
			assert.Equal(t, tc.wantMode, mode, "getV5PositionModeName should return the account's current mode")
			assert.Equal(t, tc.wantReads, reads.Load(), "getV5PositionModeName should read the mode from HTX only when it isn't known")
		})
	}
	t.Run("context credentials remain independent", func(t *testing.T) {
		t.Parallel()
		h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mode := "single_side"
			if r.URL.Query().Get("AccessKeyId") == "second-account" {
				mode = "dual_side"
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"position_mode":"` + mode + `"}}`))
		}))
		type testCase struct{ key, mode string }
		for _, tc := range []testCase{{"first-account", "single_side"}, {"second-account", "dual_side"}} {
			t.Run(tc.key, func(t *testing.T) {
				t.Parallel()
				ctx := accounts.DeployCredentialsToContext(t.Context(), &accounts.Credentials{Key: tc.key, Secret: "test-secret"})
				for range 2 {
					mode, err := h.getV5PositionModeName(ctx)
					require.NoError(t, err, "context account mode must be fetched")
					assert.Equal(t, tc.mode, mode, "mode should belong to the context account")
				}
			})
		}
	})

	type testCase struct {
		name        string
		response    string
		expected    string
		expectedErr error
		wantErr     bool
	}
	for _, tc := range []testCase{
		{name: "success", response: `{"code":200,"data":{"position_mode":"dual_side"}}`, expected: "dual_side"},
		{name: "null response", response: `null`, expectedErr: errExpectedResponseBody},
		{name: "empty mode", response: `{"code":200,"data":{}}`, expectedErr: errEmptyResult},
		{name: "invalid mode", response: `{"code":200,"data":{"position_mode":"invalid"}}`, expectedErr: errInvalidPositionMode},
		{name: "decode error", response: `{`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v5/position/mode", tc.response, nil)
			mode, err := h.getV5PositionModeName(t.Context())
			if tc.wantErr || tc.expectedErr != nil {
				if tc.expectedErr != nil {
					require.ErrorIs(t, err, tc.expectedErr, "getV5PositionModeName must return the expected error")
				} else {
					require.Error(t, err, "getV5PositionModeName must return an endpoint error")
				}
				return
			}
			require.NoError(t, err, "getV5PositionModeName must not error")
			assert.Equal(t, tc.expected, mode, "position mode should match")
		})
	}
}

func TestFormatV5OrderRequest(t *testing.T) {
	t.Parallel()
	for _, expiry := range []order.TimeInForce{order.GoodTillTime, order.GoodTillDay, order.GoodTillCrossing, order.StopOrReduce} {
		for _, base := range []order.TimeInForce{order.GoodTillCancel, order.PostOnly} {
			t.Run("unsupported "+(base|expiry).String(), func(t *testing.T) {
				t.Parallel()
				h := new(Exchange)
				require.NoError(t, testexch.Setup(h), "HTX setup must succeed")
				_, err := h.formatV5OrderRequest(&order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Limit, TimeInForce: base | expiry, Price: 100, Amount: 1}, "single_side")
				require.ErrorIs(t, err, order.ErrUnsupportedTimeInForce, "unsupported expiry flags must not be dropped")
			})
		}
	}
	h := new(Exchange)
	require.NoError(t, testexch.Setup(h), "HTX setup must not error")
	_, err := h.formatV5OrderRequest(nil, "dual_side")
	require.ErrorIs(t, err, order.ErrSubmissionIsNil, "formatV5OrderRequest must reject nil submissions")

	for _, side := range []order.Side{order.Buy, order.Sell} {
		for _, reduce := range []bool{false, true} {
			for _, mode := range []string{"single_side", "dual_side"} {
				t.Run(fmt.Sprintf("%s reduce %t %s", side, reduce, mode), func(t *testing.T) {
					t.Parallel()
					orderRequest, err := h.formatV5OrderRequest(&order.Submit{Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: side, Type: order.Market, Amount: 1, ReduceOnly: reduce}, mode)
					require.NoError(t, err, "order formatting must succeed")
					expected := "both"
					if mode == "dual_side" {
						expected = "long"
						if (side == order.Buy && reduce) || (side == order.Sell && !reduce) {
							expected = "short"
						}
					}
					assert.Equal(t, expected, orderRequest.PositionSide, "position side should identify the opened or closed leg")
				})
			}
		}
	}

	type testCase struct {
		name             string
		submit           order.Submit
		expectedType     string
		expectedTIF      string
		expectedMode     string
		expectedPosition string
	}
	for _, tc := range []testCase{
		{
			name: "isolated post only",
			submit: order.Submit{
				Pair:          btcusdtPair,
				AssetType:     asset.USDTMarginedFutures,
				Side:          order.Buy,
				Type:          order.Limit,
				Price:         100,
				Amount:        2,
				MarginType:    margin.Isolated,
				TimeInForce:   order.GoodTillCancel | order.PostOnly,
				ReduceOnly:    true,
				ClientOrderID: "client-id",
			},
			expectedType:     orderPriceTypePostOnly,
			expectedTIF:      "gtc",
			expectedMode:     "isolated",
			expectedPosition: "short",
		},
		{
			name: "cross market FOK",
			submit: order.Submit{
				Pair:        btcusdtPair,
				AssetType:   asset.USDTMarginedFutures,
				Side:        order.Sell,
				Type:        order.Market,
				Amount:      2,
				MarginType:  margin.Multi,
				TimeInForce: order.FillOrKill,
			},
			expectedType:     "market",
			expectedTIF:      "fok",
			expectedMode:     "cross",
			expectedPosition: "short",
		},
		{
			name: "default GTC",
			submit: order.Submit{
				Pair:      btcusdtPair,
				AssetType: asset.USDTMarginedFutures,
				Side:      order.Buy,
				Type:      order.Limit,
				Price:     100,
				Amount:    2,
			},
			expectedType:     "limit",
			expectedTIF:      "gtc",
			expectedMode:     "cross",
			expectedPosition: "long",
		},
		{
			name: "IOC",
			submit: order.Submit{
				Pair:        btcusdtPair,
				AssetType:   asset.USDTMarginedFutures,
				Side:        order.Buy,
				Type:        order.Limit,
				Price:       100,
				Amount:      2,
				TimeInForce: order.ImmediateOrCancel,
			},
			expectedType:     "limit",
			expectedTIF:      "ioc",
			expectedMode:     "cross",
			expectedPosition: "long",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := h.formatV5OrderRequest(&tc.submit, "dual_side")
			require.NoError(t, err, "formatV5OrderRequest must not error")
			assert.Equal(t, "BTC-USDT", got.ContractCode, "contract code should be formatted")
			assert.Equal(t, tc.expectedType, got.Type, "order type should match")
			assert.Equal(t, tc.expectedTIF, got.TimeInForce, "time in force should match")
			assert.Equal(t, tc.expectedMode, got.MarginMode, "margin mode should match")
			assert.Equal(t, tc.expectedPosition, got.PositionSide, "position side should match")
		})
	}

	type validationCase struct {
		name        string
		submit      order.Submit
		expectedErr error
	}
	for _, tc := range []validationCase{
		{name: "empty pair", submit: order.Submit{Side: order.Buy, Type: order.Limit}, expectedErr: currency.ErrCurrencyPairEmpty},
		{name: "market post only", submit: order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Market, TimeInForce: order.PostOnly}, expectedErr: order.ErrUnsupportedTimeInForce},
		{name: "market GTC post only", submit: order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Market, TimeInForce: order.GoodTillCancel | order.PostOnly}, expectedErr: order.ErrUnsupportedTimeInForce},
		{name: "unsupported margin", submit: order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Limit, MarginType: margin.NoMargin}, expectedErr: margin.ErrMarginTypeUnsupported},
		{name: "invalid side", submit: order.Submit{Pair: btcusdtPair, Type: order.Limit}, expectedErr: order.ErrSideIsInvalid},
		{name: "unsupported type", submit: order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Stop}, expectedErr: order.ErrUnsupportedOrderType},
		{name: "unsupported time in force", submit: order.Submit{Pair: btcusdtPair, Side: order.Buy, Type: order.Limit, TimeInForce: order.TimeInForce(1 << 15)}, expectedErr: order.ErrUnsupportedTimeInForce},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := h.formatV5OrderRequest(&tc.submit, "dual_side")
			require.ErrorIs(t, err, tc.expectedErr, "formatV5OrderRequest must return the expected validation error")
		})
	}
	t.Run("unconfigured pair format", func(t *testing.T) {
		t.Parallel()
		_, err := new(Exchange).formatV5OrderRequest(&order.Submit{
			Pair: btcusdtPair,
			Side: order.Buy,
			Type: order.Limit,
		}, "dual_side")
		require.Error(t, err, "formatV5OrderRequest must return pair-format errors")
	})

	t.Run("single-side mode", func(t *testing.T) {
		t.Parallel()
		got, err := h.formatV5OrderRequest(&order.Submit{
			Pair: btcusdtPair,
			Side: order.Buy,
			Type: order.Market,
		}, "single_side")
		require.NoError(t, err, "formatV5OrderRequest must support single-side mode")
		assert.Equal(t, "both", got.PositionSide, "single-side mode should target both positions")
	})
}

func TestCheckWebsocketTradeAsset(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		asset   asset.Item
		wantErr error
	}{
		{asset: asset.USDTMarginedFutures},
		{asset: asset.Spot, wantErr: common.ErrNotYetImplemented},
		{asset: asset.CoinMarginedFutures, wantErr: common.ErrNotYetImplemented},
		{asset: asset.Futures, wantErr: common.ErrNotYetImplemented},
		{asset: asset.Binary, wantErr: asset.ErrNotSupported},
	} {
		t.Run(tc.asset.String(), func(t *testing.T) {
			t.Parallel()
			err := checkWebsocketTradeAsset(tc.asset)
			if tc.wantErr == nil {
				assert.NoError(t, err, "checkWebsocketTradeAsset should accept USDT-margined orders")
				return
			}
			assert.ErrorIs(t, err, tc.wantErr, "checkWebsocketTradeAsset should return the expected error")
		})
	}
}

func TestWebsocketSubmitOrder(t *testing.T) {
	t.Parallel()
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		submission := &order.Submit{Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 5000, Amount: 1, ClientOrderID: "2025010000011"}
		if !mockTests {
			submission.Pair, submission.ClientOrderID = currency.NewPairWithDelimiter("INVALID", "USDT", "-"), ""
			_, err := ex.WebsocketSubmitOrder(t.Context(), submission)
			require.ErrorIs(t, err, errAPIResponse, "HTX must reject an order for a contract it does not list")
			return
		}
		before := time.Now()
		result, err := ex.WebsocketSubmitOrder(t.Context(), submission)
		require.NoError(t, err, "WebsocketSubmitOrder must not error")
		operation, _, data := lastTradeOperation(t, venue)
		assert.Equal(t, "place_order", operation, "WebsocketSubmitOrder should place an order")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","side":"buy","type":"limit","client_order_id":"2025010000011","price":"5000","volume":"1","time_in_force":"gtc"}`, string(data), "WebsocketSubmitOrder should send the order in the account's position mode")
		assert.WithinRange(t, result.Date, before, time.Now(), "WebsocketSubmitOrder should date the order when submitted")
		exp := &order.SubmitResponse{
			Exchange:      ex.Name,
			Type:          order.Limit,
			Side:          order.Buy,
			Pair:          btcusdtPair,
			AssetType:     asset.USDTMarginedFutures,
			Price:         5000,
			Amount:        1,
			ClientOrderID: "2025010000011",
			LastUpdated:   result.LastUpdated,
			Date:          result.Date,
			Status:        order.New,
			OrderID:       "1358750089008340992",
		}
		assert.Equal(t, exp, result, "WebsocketSubmitOrder should return the order HTX placed")
	})
	for _, tc := range []struct {
		name, response string
		wantErr        error
	}{
		{name: "acknowledgement without a code", response: `"code":200,"data":{"order_id":"1","client_order_id":"2"}`},
		{name: "acknowledgement with code zero", response: `"code":200,"data":{"code":0,"order_id":"1","client_order_id":"2"}`},
		{name: "acknowledgement with code 200", response: `"code":200,"data":{"code":200,"order_id":"1","client_order_id":"2"}`},
		{name: "top-level rejection", response: `"code":1001,"message":"invalid request"`, wantErr: errAPIResponse},
		{name: "per-order rejection", response: `"code":200,"data":{"code":1001,"message":"invalid request"}`, wantErr: errAPIResponse},
		{name: "rejection with an order ID", response: `"code":200,"data":{"code":1001,"message":"invalid request","order_id":"1"}`, wantErr: errAPIResponse},
		{name: "acknowledgement without an order ID", response: `"code":200,"data":{"code":200}`, wantErr: order.ErrOrderIDNotSet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
				tb.Helper()
				var req V5WebsocketTradeRequest
				if err := json.Unmarshal(message, &req); err != nil {
					return err
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"cid":"`+req.CID+`",`+tc.response+`}`))
			})
			servePositionMode(t, h, "single_side")
			response, err := h.WebsocketSubmitOrder(t.Context(), &order.Submit{
				Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures,
				Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1,
			})
			assert.Zero(t, h.positionModeState.Load(), "acknowledgement processing should release the position mode guard")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "submission must preserve the rejection reason")
				assert.Nil(t, response, "rejected submission should not return an accepted order")
				if tc.wantErr == errAPIResponse {
					assert.ErrorContains(t, err, "1001", "venue rejection should retain the code")
					assert.ErrorContains(t, err, "invalid request", "venue rejection should retain the message")
				}
				return
			}
			require.NoError(t, err, "successful acknowledgement must be accepted")
			require.NotNil(t, response, "accepted submission must return an order")
			assert.Equal(t, "1", response.OrderID, "order ID should match")
			assert.Equal(t, "2", response.ClientOrderID, "client order ID should match")
			assert.Equal(t, order.New, response.Status, "accepted order should be new")
		})
	}
	t.Run("protect mode until submission completes", func(t *testing.T) {
		t.Parallel()
		started, release := make(chan struct{}), make(chan struct{})
		h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
			tb.Helper()
			var req V5WebsocketTradeRequest
			if err := json.Unmarshal(message, &req); err != nil {
				return err
			}
			if req.Operation == "place_order" {
				close(started)
				<-release
			}
			return wsFixture(tb, message, conn)
		})
		serveTestRequests(t, h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v5/position/mode" {
				assert.Equal(t, http.MethodGet, r.Method, "mode changes should not reach the venue during a submission")
				_, _ = w.Write([]byte(positionModeReply("single_side")))
				return
			}
			assert.Equal(t, "/v5/trade/order", r.URL.Path, "overlapping REST submission should reach the venue")
			_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"1"}}`))
		}))
		var releaseOnce sync.Once
		t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
		submission := &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
		result := make(chan error, 1)
		go func() { _, err := h.WebsocketSubmitOrder(t.Context(), submission); result <- err }()
		select {
		case <-started:
		case err := <-result:
			require.FailNowf(t, "submission must reach the mock transport", "WebsocketSubmitOrder returned early: %v", err)
		case <-time.After(5 * time.Second):
			require.FailNow(t, "submission must reach the mock transport")
		}
		_, err := h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, errPositionModeInUse, "mode changes must be excluded until the order acknowledgement arrives")
		overlapping := make(chan error, 1)
		go func() { _, err := h.SubmitOrder(t.Context(), submission); overlapping <- err }()
		select {
		case err := <-overlapping:
			require.NoError(t, err, "REST submission must complete while the websocket acknowledgement is pending")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "REST submission must not wait for the websocket acknowledgement")
		}
		_, err = h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, errPositionModeInUse, "completing REST submission must retain protection for the websocket submission")
		releaseOnce.Do(func() { close(release) })
		select {
		case err := <-result:
			require.NoError(t, err, "submission must complete after acknowledgement")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "submission must complete after acknowledgement")
		}
		require.Zero(t, h.positionModeState.Load(), "completed submission must release the guard")
	})

	for _, mode := range []string{"rejected", "single_side"} {
		t.Run("release guard after failure in "+mode+" mode", func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(_ testing.TB, message []byte, conn *gws.Conn) error {
				var req V5WebsocketTradeRequest
				if err := json.Unmarshal(message, &req); err != nil {
					return err
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"code":400,"message":"rejected","cid":"`+req.CID+`"}`))
			})
			servePositionMode(t, h, mode)
			_, err := h.WebsocketSubmitOrder(t.Context(), &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1})
			require.Error(t, err, "failed mode lookup or rejected submission must return an error")
			require.Zero(t, h.positionModeState.Load(), "failed submission must release the guard")
		})
	}

	for _, tc := range []struct {
		name          string
		authenticated bool
		submission    *order.Submit
		cancelled     bool
		initialState  int64
		wantErr       error
	}{
		{name: "without authentication", submission: &order.Submit{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}, initialState: 1, wantErr: request.ErrAuthRequestFailed},
		{name: "without an amount", authenticated: true, submission: &order.Submit{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100}, initialState: 1, wantErr: order.ErrAmountIsInvalid},
		{name: "for spot", authenticated: true, submission: &order.Submit{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}, initialState: 1, wantErr: common.ErrNotYetImplemented},
		{name: "cancelled while idle", authenticated: true, submission: &order.Submit{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}, cancelled: true, wantErr: context.Canceled},
		{name: "cancelled with another submission", authenticated: true, submission: &order.Submit{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}, cancelled: true, initialState: 1, wantErr: context.Canceled},
	} {
		t.Run("refused submission "+tc.name+" preserves guard state", func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "exchange setup must succeed")
			h.Websocket.SetCanUseAuthenticatedEndpoints(tc.authenticated)
			h.positionModeState.Store(tc.initialState)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			_, err := h.WebsocketSubmitOrder(ctx, tc.submission)
			require.ErrorIs(t, err, tc.wantErr, "submission must be refused before reaching HTX")
			assert.Equal(t, tc.initialState, h.positionModeState.Load(), "refused submission should preserve the guard state")
		})
	}
	for _, tc := range []struct {
		name   string
		reply  string
		err    error
		cached bool
	}{
		{name: "accepted", reply: `"code":200,"data":{"code":200,"order_id":"111","client_order_id":"c1"}`, cached: true},
		{name: "operation rejected", reply: `"code":1001,"message":"invalid request"`, err: errAPIResponse},
		{name: "order rejected", reply: `"code":200,"data":{"code":1001,"message":"invalid request"}`, err: errAPIResponse},
	} {
		t.Run("position mode cache "+tc.name, func(t *testing.T) {
			t.Parallel()
			ex := websocketTradeReplyExchange(t, tc.reply)
			_, err := ex.WebsocketSubmitOrder(t.Context(), &order.Submit{Exchange: ex.Name, AssetType: asset.USDTMarginedFutures, Pair: currency.NewBTCUSDT(), Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1, ClientOrderID: "c1"})
			require.ErrorIs(t, err, tc.err, "WebsocketSubmitOrder must return the expected error")
			_, cached := ex.cachedPositionMode(t.Context())
			assert.Equal(t, tc.cached, cached, "WebsocketSubmitOrder should keep the cached position mode only while HTX accepts the order")
		})
	}
}

// websocketTradeReplyExchange returns an authenticated trade connection whose operations HTX answers with reply, with
// the API key's position mode already cached
func websocketTradeReplyExchange(t *testing.T, reply string) *Exchange {
	t.Helper()
	ex := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
		tb.Helper()
		cid, err := jsonparser.GetString(message, "cid")
		if err != nil {
			return err
		}
		return conn.WriteMessage(gws.TextMessage, []byte(`{"cid":"`+cid+`",`+reply+`}`))
	})
	ex.cachePositionMode(t.Context(), "single_side")
	return ex
}

func TestWebsocketSubmitOrders(t *testing.T) {
	t.Parallel()
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		if !mockTests {
			responses, err := ex.WebsocketSubmitOrders(t.Context(), []*order.Submit{{
				Exchange: ex.Name, AssetType: asset.USDTMarginedFutures,
				Pair: currency.NewPairWithDelimiter("INVALID", "USDT", "-"), Side: order.Buy,
				Type: order.Limit, Price: 1, Amount: 1,
			}})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "HTX must reject a batch for a contract it does not list")
				return
			}
			require.Len(t, responses, 1, "the batch must report the order")
			require.NotNil(t, responses[0], "the rejected order must have a response")
			assert.ErrorIs(t, responses[0].SubmissionError, errAPIResponse, "HTX should reject an order for a contract it does not list")
			assert.Empty(t, responses[0].OrderID, "an order for a contract HTX does not list should never be placed")
			return
		}
		orders := make([]*order.Submit, 2)
		for i := range orders {
			orders[i] = &order.Submit{Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 5000, Amount: 1}
		}
		before := time.Now()
		result, err := ex.WebsocketSubmitOrders(t.Context(), orders)
		require.NoError(t, err, "WebsocketSubmitOrders must not error")
		operation, _, data := lastTradeOperation(t, venue)
		assert.Equal(t, "place_batch_orders", operation, "WebsocketSubmitOrders should place the orders together")
		assert.JSONEq(t, `[{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","side":"buy","type":"limit","price":"5000","volume":"1","time_in_force":"gtc"},{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","side":"buy","type":"limit","price":"5000","volume":"1","time_in_force":"gtc"}]`, string(data), "WebsocketSubmitOrders should send the orders in the account's position mode")
		exp := []*order.SubmitResponse{
			{
				Exchange:      ex.Name,
				Type:          order.Limit,
				Side:          order.Buy,
				Pair:          btcusdtPair,
				AssetType:     asset.USDTMarginedFutures,
				Price:         5000,
				Amount:        1,
				ClientOrderID: "1358936204495511552",
				Status:        order.New,
				OrderID:       "1358936204495511552",
			},
			{
				Exchange:      ex.Name,
				Type:          order.Limit,
				Side:          order.Buy,
				Pair:          btcusdtPair,
				AssetType:     asset.USDTMarginedFutures,
				Price:         5000,
				Amount:        1,
				ClientOrderID: "1358936204537454592",
				Status:        order.New,
				OrderID:       "1358936204537454592",
			},
		}
		require.Len(t, result, len(exp), "WebsocketSubmitOrders must return each order's response")
		for i := range result {
			assert.WithinRangef(t, result[i].Date, before, time.Now(), "WebsocketSubmitOrders should date order %d when submitted", i)
			exp[i].Date, exp[i].LastUpdated = result[i].Date, result[i].LastUpdated
		}
		assert.Equal(t, exp, result, "WebsocketSubmitOrders should return the orders HTX placed")
	})
	for _, tc := range []struct{ name, response string }{
		{name: "top-level rejection", response: `"code":1001,"message":"invalid contract"`},
		{name: "per-order rejection", response: `"code":200,"data":[{"code":1001,"message":"invalid contract"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
				tb.Helper()
				var req V5WebsocketTradeRequest
				if err := json.Unmarshal(message, &req); err != nil {
					return err
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"cid":"`+req.CID+`",`+tc.response+`}`))
			})
			servePositionMode(t, h, "single_side")
			responses, err := h.WebsocketSubmitOrders(t.Context(), []*order.Submit{{
				Exchange: h.Name, AssetType: asset.USDTMarginedFutures,
				Pair: currency.NewPairWithDelimiter("INVALID", "USDT", "-"), Side: order.Buy,
				Type: order.Limit, Price: 1, Amount: 1,
			}})
			if err != nil {
				require.ErrorIs(t, err, errAPIResponse, "venue must reject submission for the fabricated contract")
			} else {
				require.Len(t, responses, 1, "batch must report the fabricated order")
				require.NotNil(t, responses[0], "rejected order must have a response")
				assert.ErrorIs(t, responses[0].SubmissionError, errAPIResponse, "fabricated contract should be rejected")
				assert.Empty(t, responses[0].OrderID, "fabricated contract should never create an order")
			}
		})
	}
	t.Run("protect mode until submission completes", func(t *testing.T) {
		t.Parallel()
		started, release := make(chan struct{}), make(chan struct{})
		h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
			tb.Helper()
			var req V5WebsocketTradeRequest
			if err := json.Unmarshal(message, &req); err != nil {
				return err
			}
			if req.Operation == "place_batch_orders" {
				close(started)
				<-release
			}
			return wsFixture(tb, message, conn)
		})
		serveTestRequests(t, h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v5/position/mode" {
				assert.Equal(t, http.MethodGet, r.Method, "mode changes should not reach the venue during a submission")
				_, _ = w.Write([]byte(positionModeReply("single_side")))
				return
			}
			assert.Equal(t, "/v5/trade/order", r.URL.Path, "overlapping REST submission should reach the venue")
			_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"1"}}`))
		}))
		var releaseOnce sync.Once
		t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
		submission := &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
		result := make(chan error, 1)
		go func() { _, err := h.WebsocketSubmitOrders(t.Context(), []*order.Submit{submission}); result <- err }()
		select {
		case <-started:
		case err := <-result:
			require.FailNowf(t, "submission must reach the mock transport", "WebsocketSubmitOrders returned early: %v", err)
		case <-time.After(5 * time.Second):
			require.FailNow(t, "submission must reach the mock transport")
		}
		_, err := h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, errPositionModeInUse, "mode changes must be excluded until the order acknowledgement arrives")
		overlapping := make(chan error, 1)
		go func() { _, err := h.SubmitOrder(t.Context(), submission); overlapping <- err }()
		select {
		case err := <-overlapping:
			require.NoError(t, err, "REST submission must complete while the batch acknowledgement is pending")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "REST submission must not wait for the batch acknowledgement")
		}
		_, err = h.SetV5PositionMode(t.Context(), "dual_side")
		require.ErrorIs(t, err, errPositionModeInUse, "completing REST submission must retain protection for the batch submission")
		releaseOnce.Do(func() { close(release) })
		select {
		case err := <-result:
			require.NoError(t, err, "submission must complete after acknowledgement")
		case <-time.After(5 * time.Second):
			require.FailNow(t, "submission must complete after acknowledgement")
		}
		require.Zero(t, h.positionModeState.Load(), "completed submission must release the guard")
	})

	for _, mode := range []string{"rejected", "single_side"} {
		t.Run("release guard after failure in "+mode+" mode", func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(_ testing.TB, message []byte, conn *gws.Conn) error {
				var req V5WebsocketTradeRequest
				if err := json.Unmarshal(message, &req); err != nil {
					return err
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"code":400,"message":"rejected","cid":"`+req.CID+`"}`))
			})
			servePositionMode(t, h, mode)
			_, err := h.WebsocketSubmitOrders(t.Context(), []*order.Submit{{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}})
			require.Error(t, err, "failed mode lookup or rejected submission must return an error")
			require.Zero(t, h.positionModeState.Load(), "failed submission must release the guard")
		})
	}

	for _, tc := range []struct{ name, data string }{
		{name: "short acknowledgement", data: `[{"code":0,"order_id":"1","client_order_id":"first"}]`},
		{name: "long acknowledgement", data: `[{"code":0,"order_id":"1"},{"code":0,"order_id":"2"},{"code":0,"order_id":"3"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
				tb.Helper()
				var req V5WebsocketTradeRequest
				if err := json.Unmarshal(message, &req); err != nil {
					return err
				}
				if req.Operation != "place_batch_orders" {
					return wsFixture(tb, message, conn)
				}
				return conn.WriteMessage(gws.TextMessage, []byte(`{"code":200,"cid":"`+req.CID+`","data":`+tc.data+`}`))
			})
			servePositionMode(t, h, "dual_side")
			orders := make([]*order.Submit, 2)
			for i := range orders {
				orders[i] = &order.Submit{Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}
			}
			var err error
			require.NotPanics(t, func() { _, err = h.WebsocketSubmitOrders(t.Context(), orders) }, "mismatched acknowledgements must not panic")
			require.ErrorIs(t, err, errUnexpectedBatchResponseCount, "mismatched acknowledgements must return the sentinel")
		})
	}
	for _, tc := range []struct {
		name          string
		authenticated bool
		orders        []*order.Submit
		cancelled     bool
		initialState  int64
		wantErr       error
	}{
		{name: "without authentication", orders: []*order.Submit{{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}}, initialState: 1, wantErr: request.ErrAuthRequestFailed},
		{name: "without orders", authenticated: true, initialState: 1, wantErr: common.ErrEmptyParams},
		{name: "without an amount", authenticated: true, orders: []*order.Submit{{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100}}, initialState: 1, wantErr: order.ErrAmountIsInvalid},
		{name: "for spot", authenticated: true, orders: []*order.Submit{{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.Spot, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}}, initialState: 1, wantErr: common.ErrNotYetImplemented},
		{name: "cancelled while idle", authenticated: true, orders: []*order.Submit{{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}}, cancelled: true, wantErr: context.Canceled},
		{name: "cancelled with another submission", authenticated: true, orders: []*order.Submit{{Exchange: "HTX", Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1}}, cancelled: true, initialState: 1, wantErr: context.Canceled},
	} {
		t.Run("refused batch "+tc.name+" preserves guard state", func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "exchange setup must succeed")
			h.Websocket.SetCanUseAuthenticatedEndpoints(tc.authenticated)
			h.positionModeState.Store(tc.initialState)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			_, err := h.WebsocketSubmitOrders(ctx, tc.orders)
			require.ErrorIs(t, err, tc.wantErr, "batch must be refused before reaching HTX")
			assert.Equal(t, tc.initialState, h.positionModeState.Load(), "refused batch should preserve the guard state")
		})
	}
	t.Run("mocked mixed batch results", func(t *testing.T) {
		t.Parallel()
		h := newV5TradeWebsocketTestExchange(t, func(tb testing.TB, message []byte, conn *gws.Conn) error {
			tb.Helper()
			var req V5WebsocketTradeRequest
			if err := json.Unmarshal(message, &req); err != nil {
				return err
			}
			if req.Operation != "place_batch_orders" {
				return wsFixture(tb, message, conn)
			}
			return conn.WriteMessage(gws.TextMessage, []byte(`{"code":200,"cid":"`+req.CID+`","data":[{"code":0,"order_id":"1","client_order_id":"first"},{"code":400,"message":"insufficient margin","order_id":"","client_order_id":"rejected"},{"code":200,"order_id":"3","client_order_id":"last"}]}`))
		})
		servePositionMode(t, h, "single_side")
		orders := make([]*order.Submit, 3)
		for i := range orders {
			orders[i] = &order.Submit{
				Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures,
				Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1,
			}
		}
		responses, err := h.WebsocketSubmitOrders(t.Context(), orders)
		require.NoError(t, err, "a rejected member must not fail the entire batch")
		assert.Zero(t, h.positionModeState.Load(), "completed batch should release the guard once for the whole batch")
		require.Len(t, responses, 3, "each submitted order must retain its response")
		type expectedOrder struct{ orderID, clientOrderID string }
		for i, expected := range []expectedOrder{{"1", "first"}, {"", "rejected"}, {"3", "last"}} {
			require.NotNil(t, responses[i], "each response must be populated")
			assert.Equal(t, expected.orderID, responses[i].OrderID, "order IDs should retain batch order")
			assert.Equal(t, expected.clientOrderID, responses[i].ClientOrderID, "client order IDs should retain batch order")
			assert.Equal(t, h.Name, responses[i].Exchange, "each response should identify the exchange")
			if i == 1 {
				assert.ErrorIs(t, responses[i].SubmissionError, errAPIResponse, "rejection should identify an HTX API response error")
				assert.ErrorContains(t, responses[i].SubmissionError, "insufficient margin", "rejection should include the exchange reason")
				assert.EqualError(t, responses[i].SubmissionError, "400: HTX API response error: insufficient margin", "rejection should include its code and reason")
				assert.NotEqual(t, order.New, responses[i].Status, "rejected order should not be marked as accepted")
				continue
			}
			assert.NoError(t, responses[i].SubmissionError, "successful siblings should not have submission errors")
			assert.Equal(t, order.New, responses[i].Status, "successful siblings should retain their accepted status")
		}
	})
	h := newV5TradeWebsocketTestExchange(t, wsFixture)
	servePositionMode(t, h, "single_side")
	_, err := h.WebsocketSubmitOrders(t.Context(), nil)
	require.ErrorIs(t, err, common.ErrEmptyParams, "WebsocketSubmitOrders must reject empty submissions")
	responses, err := h.WebsocketSubmitOrders(t.Context(), []*order.Submit{{
		Exchange: h.Name, Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures,
		Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1,
	}})
	require.NoError(t, err, "WebsocketSubmitOrders must not error")
	require.Len(t, responses, 1, "one response must be returned")
	assert.Equal(t, "1", responses[0].OrderID, "order ID should match")
	submissions := func(ex *Exchange) []*order.Submit {
		return []*order.Submit{
			{Exchange: ex.Name, AssetType: asset.USDTMarginedFutures, Pair: currency.NewBTCUSDT(), Side: order.Buy, Type: order.Limit, Price: 100, Amount: 1, ClientOrderID: "c1"},
			{Exchange: ex.Name, AssetType: asset.USDTMarginedFutures, Pair: currency.NewBTCUSDT(), Side: order.Buy, Type: order.Limit, Price: 101, Amount: 1, ClientOrderID: "c2"},
		}
	}
	t.Run("rejected order takes no order ID", func(t *testing.T) {
		t.Parallel()
		ex := websocketTradeReplyExchange(t, `"code":200,"data":[{"code":200,"message":"Success","order_id":"111","client_order_id":"c1"},{"code":1001,"message":"invalid request","order_id":"222","client_order_id":"c2"}]`)
		orders := submissions(ex)
		result, err := ex.WebsocketSubmitOrders(t.Context(), orders)
		require.NoError(t, err, "WebsocketSubmitOrders must not error")
		require.Len(t, result, 2, "WebsocketSubmitOrders must return each order's result")
		exp, err := orders[0].DeriveSubmitResponse("111")
		require.NoError(t, err, "DeriveSubmitResponse must not error")
		exp.Status = order.New
		// DeriveSubmitResponse stamps the wall clock
		exp.Date, exp.LastUpdated = result[0].Date, result[0].LastUpdated
		assert.Equal(t, exp, result[0], "the accepted order should take its order ID")
		require.NotNil(t, result[1], "the rejected order must have a result")
		assert.ErrorIs(t, result[1].SubmissionError, errAPIResponse, "the rejected order should carry HTX's rejection")
		assert.Empty(t, result[1].OrderID, "the rejected order should not take the order ID HTX echoes")
		assert.Equal(t, "c2", result[1].ClientOrderID, "the rejected order should keep its client order ID")
		_, cached := ex.cachedPositionMode(t.Context())
		assert.False(t, cached, "a rejected order should drop the cached position mode")
	})
	for _, tc := range []struct {
		name   string
		reply  string
		err    error
		cached bool
	}{
		{name: "accepted", reply: `"code":200,"data":[{"code":200,"order_id":"111","client_order_id":"c1"},{"code":200,"order_id":"112","client_order_id":"c2"}]`, cached: true},
		{name: "operation rejected", reply: `"code":1001,"message":"invalid request"`, err: errAPIResponse},
	} {
		t.Run("position mode cache "+tc.name, func(t *testing.T) {
			t.Parallel()
			ex := websocketTradeReplyExchange(t, tc.reply)
			_, err := ex.WebsocketSubmitOrders(t.Context(), submissions(ex))
			require.ErrorIs(t, err, tc.err, "WebsocketSubmitOrders must return the expected error")
			_, cached := ex.cachedPositionMode(t.Context())
			assert.Equal(t, tc.cached, cached, "WebsocketSubmitOrders should keep the cached position mode only while HTX accepts the orders")
		})
	}
}

func TestWebsocketCancelOrder(t *testing.T) {
	t.Parallel()
	t.Run("nil cancellation", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.WebsocketCancelOrder(t.Context(), nil), order.ErrCancelOrderIsNil, "WebsocketCancelOrder must reject nil cancellations")
	})
	t.Run("spot order", func(t *testing.T) {
		t.Parallel()
		err := e.WebsocketCancelOrder(t.Context(), &order.Cancel{Pair: btcusdtPair, AssetType: asset.Spot, OrderID: "1"})
		require.ErrorIs(t, err, common.ErrNotYetImplemented, "WebsocketCancelOrder must reject spot orders")
	})
	t.Run("authentication required", func(t *testing.T) {
		t.Parallel()
		h := new(Exchange)
		require.NoError(t, testexch.Setup(h), "exchange setup must succeed")
		err := h.WebsocketCancelOrder(t.Context(), &order.Cancel{Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, OrderID: "1"})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "WebsocketCancelOrder must require websocket authentication")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, nil)
		cancel := &order.Cancel{Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, OrderID: "1358944503420903424"}
		if !mockTests {
			cancel.OrderID = placeLiveV5TestOrder(t)
		}
		require.NoError(t, ex.WebsocketCancelOrder(t.Context(), cancel), "WebsocketCancelOrder must not error")
		if !mockTests {
			return
		}
		operation, _, data := lastTradeOperation(t, venue)
		assert.Equal(t, "cancel_order", operation, "WebsocketCancelOrder should cancel the order")
		assert.JSONEq(t, `{"contract_code":"BTC-USDT","order_id":"1358944503420903424"}`, string(data), "WebsocketCancelOrder should name the contract and the order")
	})
	t.Run("client order ID", func(t *testing.T) {
		t.Parallel()
		h := newV5TradeWebsocketTestExchange(t, wsFixture)
		require.NoError(t, h.WebsocketCancelOrder(t.Context(), &order.Cancel{
			Pair: btcusdtPair, AssetType: asset.USDTMarginedFutures, ClientOrderID: "2",
		}), "WebsocketCancelOrder must accept a client order ID")
	})
}

func TestGetAvailableTransferChains(t *testing.T) {
	t.Parallel()
	t.Run("empty currencies", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v2/reference/currencies", `{"code":200,"data":[]}`, nil)
		_, err := h.GetAvailableTransferChains(t.Context(), currency.USDT)
		require.ErrorIs(t, err, errNoTransferChains, "missing currency metadata must return the sentinel")
	})
	t.Run("usdt", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetAvailableTransferChains(t.Context(), currency.USDT)
		require.NoError(t, err, "GetAvailableTransferChains must not error")
		if mockTests {
			exp := []string{
				"aptusdt",
				"arc20usdt",
				"bep20usdt",
				"btt2usdt",
				"cchainusdt",
			}
			assert.Equal(t, exp, result, "GetAvailableTransferChains should return the chains USDT moves on")
			return
		}
		require.NotEmpty(t, result, "GetAvailableTransferChains must return a chain USDT moves on")
		seen := make(map[string]bool, len(result))
		for _, chain := range result {
			assert.NotEmpty(t, chain, "each chain should be named")
			assert.Falsef(t, seen[chain], "chain %q should be returned once", chain)
			seen[chain] = true
		}
	})
}

func TestGetWithdrawalsHistory(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetWithdrawalsHistory(t.Context(), currency.BTC, asset.Futures)
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetWithdrawalsHistory must reject unsupported assets")
	})
	t.Run("withdrawals", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetWithdrawalsHistory(t.Context(), currency.USDT, asset.Spot)
		require.NoError(t, err, "GetWithdrawalsHistory must not error")
		if mockTests {
			exp := []exchange.WithdrawalHistory{
				{
					Status:          "confirmed",
					TransferID:      "45182894",
					Timestamp:       time.UnixMilli(1612261330443),
					Currency:        "USDT",
					Amount:          400,
					TransferType:    "withdraw",
					CryptoToAddress: "TRwkUYHWgUh23jbKpgTcYHgE9CcBzhGno9",
					CryptoChain:     "trc20usdt",
				},
				{
					Status:          "confirmed",
					TransferID:      "61003926",
					Timestamp:       time.UnixMilli(1621416907639),
					Currency:        "USDT",
					Amount:          2,
					TransferType:    "withdraw",
					CryptoToAddress: "TYGvZSD1duPctGaMPSP12Fy8BrQMu2KCdp",
					CryptoChain:     "trc20usdt",
				},
			}
			assert.Equal(t, exp, result, "GetWithdrawalsHistory should return the withdrawals under HTX's record IDs")
			return
		}
		for i := range result {
			assert.NotEmptyf(t, result[i].TransferID, "GetWithdrawalsHistory should return withdrawal %d's record ID", i)
		}
	})
}

func TestCompatibleVars(t *testing.T) {
	t.Parallel()

	for _, priceType := range []string{"optimal_20", "optimal_20_ioc", "optimal_20_fok", "lightning", "optimal_5", "optimal_10", "opponent_ioc", "opponent_fok"} {
		t.Run(priceType, func(t *testing.T) {
			t.Parallel()
			result, err := compatibleVars("buy", priceType, 3)
			require.NoError(t, err, "documented order type must be accepted")
			assert.Equal(t, order.Market, result.OrderType, "price matching should map to market")
			if strings.HasSuffix(priceType, "_ioc") {
				assert.Equal(t, order.ImmediateOrCancel, result.TimeInForce, "IOC should be retained")
			}
			if strings.HasSuffix(priceType, "_fok") {
				assert.Equal(t, order.FillOrKill, result.TimeInForce, "FOK should be retained")
			}
		})
	}

	type testCase struct {
		name           string
		side           string
		orderPriceType string
		status         uint64
		expectedSide   order.Side
		expectedType   order.Type
		expectedStatus order.Status
		expectedTIF    order.TimeInForce
		wantErr        bool
	}
	testCases := []testCase{
		{name: "buy limit active", side: "buy", orderPriceType: "limit", status: 3, expectedSide: order.Buy, expectedType: order.Limit, expectedStatus: order.Active},
		{name: "buy trigger active", side: "buy", orderPriceType: "trigger", status: 3, expectedSide: order.Buy, expectedType: order.Trigger, expectedStatus: order.Active},
		{name: "sell market filled", side: "sell", orderPriceType: "opponent", status: 6, expectedSide: order.Sell, expectedType: order.Market, expectedStatus: order.Filled},
		{name: "post only cancelled", side: "buy", orderPriceType: "post_only", status: 7, expectedSide: order.Buy, expectedType: order.Limit, expectedStatus: order.Cancelled, expectedTIF: order.PostOnly},
		{name: "invalid side", side: "hold", orderPriceType: "limit", status: 3, wantErr: true},
		{name: "invalid order price type", side: "buy", orderPriceType: "stop", status: 3, wantErr: true},
		{name: "invalid status", side: "buy", orderPriceType: "limit", status: 99, wantErr: true},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp, err := compatibleVars(tt.side, tt.orderPriceType, tt.status)
			if tt.wantErr {
				require.Error(t, err, "compatibleVars must reject invalid input")
				return
			}
			require.NoError(t, err, "compatibleVars must not error")
			assert.Equal(t, tt.expectedSide, resp.Side, "side should match")
			assert.Equal(t, tt.expectedType, resp.OrderType, "order type should match")
			assert.Equal(t, tt.expectedStatus, resp.Status, "status should match")
			assert.Equal(t, tt.expectedTIF, resp.TimeInForce, "time in force should match")
		})
	}
}

func TestContractBalance(t *testing.T) {
	t.Parallel()
	exp := accounts.Balance{Total: 10, Hold: 7, Free: 3}
	assert.Equal(t, exp, contractBalance(10, 5, 2, 3), "contractBalance should hold the margin of positions and open orders")
}

func TestContractOrderDetail(t *testing.T) {
	t.Parallel()
	filled := contractOrder{
		orderID:           "773119326353580033",
		contractCode:      "ADA201225",
		direction:         "sell",
		offset:            "open",
		orderPriceType:    "post_only",
		status:            6,
		leverage:          10,
		price:             0.0933,
		volume:            1,
		tradeVolume:       1,
		tradeTurnover:     10,
		tradeAveragePrice: 0.0933,
		fee:               -0.021436227224008574,
		feeAsset:          currency.ADA,
		created:           time.UnixMilli(1604367611263),
	}
	t.Run("filled order", func(t *testing.T) {
		t.Parallel()
		result, err := e.contractOrderDetail(asset.Futures, &filled)
		require.NoError(t, err, "contractOrderDetail must not error")
		exp := order.Detail{
			TimeInForce:          order.PostOnly,
			Leverage:             10,
			Price:                0.0933,
			Amount:               1,
			AverageExecutedPrice: 0.0933,
			ExecutedAmount:       1,
			Cost:                 10,
			CostAsset:            currency.USD,
			Fee:                  0.021436227224008574,
			FeeAsset:             currency.ADA,
			Exchange:             e.Name,
			OrderID:              "773119326353580033",
			Type:                 order.Limit,
			Side:                 order.Sell,
			Status:               order.Filled,
			AssetType:            asset.Futures,
			Date:                 time.UnixMilli(1604367611263),
			Pair:                 currency.NewPair(currency.ADA, currency.NewCode("201225")),
		}
		assert.Equal(t, exp, result, "contractOrderDetail should convert every field")
	})
	t.Run("client order ID", func(t *testing.T) {
		t.Parallel()
		o := filled
		o.clientOrderID = 55
		result, err := e.contractOrderDetail(asset.Futures, &o)
		require.NoError(t, err, "contractOrderDetail must not error")
		assert.Equal(t, "55", result.ClientOrderID, "contractOrderDetail should keep the client order ID")
	})
	for _, tc := range []struct {
		name   string
		mutate func(*contractOrder)
		err    error
	}{
		{name: "unrecognised side", mutate: func(o *contractOrder) { o.direction = "" }, err: errUnrecognisedOrderSide},
		{name: "unrecognised price type", mutate: func(o *contractOrder) { o.orderPriceType = "" }, err: errInvalidOrderPriceType},
		{name: "unrecognised status", mutate: func(o *contractOrder) { o.status = 0 }, err: errInvalidOrderStatus},
		{name: "contract code too short", mutate: func(o *contractOrder) { o.contractCode = "AD" }, err: currency.ErrCreatingPair},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := filled
			tc.mutate(&o)
			_, err := e.contractOrderDetail(asset.Futures, &o)
			require.ErrorIs(t, err, tc.err, "contractOrderDetail must reject the order")
		})
	}
}

func TestDeliveryContractType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		contractType string
		exp          futures.ContractType
	}{
		{contractType: "this_week", exp: futures.Weekly},
		{contractType: "next_week", exp: futures.Weekly},
		{contractType: "quarter", exp: futures.Quarterly},
		{contractType: "next_quarter", exp: futures.Quarterly},
		{contractType: "", exp: futures.Unknown},
		{contractType: "This_Week", exp: futures.Unknown},
	} {
		t.Run(strconv.Quote(tc.contractType), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.exp, deliveryContractType(tc.contractType), "deliveryContractType should convert HTX's contract type")
		})
	}
}

func TestSetSpotOrderAmounts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		orderType string
		exp       order.Detail
	}{
		{orderType: "buy-market", exp: order.Detail{QuoteAmount: 100, ExecutedAmount: 0.002, Cost: 99.5}},
		{orderType: "sell-market", exp: order.Detail{Amount: 100, ExecutedAmount: 0.002, RemainingAmount: 99.998, Cost: 99.5}},
		{orderType: "buy-limit", exp: order.Detail{Amount: 100, ExecutedAmount: 0.002, RemainingAmount: 99.998, Cost: 99.5}},
		{orderType: "buy-limit-maker", exp: order.Detail{Amount: 100, ExecutedAmount: 0.002, RemainingAmount: 99.998, Cost: 99.5}},
	} {
		t.Run(tc.orderType, func(t *testing.T) {
			t.Parallel()
			var d order.Detail
			setSpotOrderAmounts(&d, tc.orderType, 100, 0.002, 99.5)
			assert.Equal(t, tc.exp, d, "setSpotOrderAmounts should set the order's amounts in their currencies")
		})
	}
}

func TestSpotOrderStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state string
		exp   order.Status
	}{
		{state: "created", exp: order.Pending},
		{state: "submitted", exp: order.New},
		{state: "partial-filled", exp: order.PartiallyFilled},
		{state: "filled", exp: order.Filled},
		{state: "partial-canceled", exp: order.PartiallyCancelled},
		{state: "canceling", exp: order.PendingCancel},
		{state: "canceled", exp: order.Cancelled},
	} {
		t.Run(tc.state, func(t *testing.T) {
			t.Parallel()
			status, err := spotOrderStatus(tc.state)
			require.NoError(t, err, "spotOrderStatus must not error for a documented state")
			assert.Equal(t, tc.exp, status, "spotOrderStatus should convert the state")
		})
	}
	for _, state := range []string{"", "Filled", "cancelled", "rejected"} {
		t.Run("unknown state "+strconv.Quote(state), func(t *testing.T) {
			t.Parallel()
			status, err := spotOrderStatus(state)
			require.ErrorIs(t, err, order.ErrUnsupportedStatusType, "spotOrderStatus must reject an undocumented state")
			assert.Equal(t, order.UnknownStatus, status, "spotOrderStatus should return no status for an undocumented state")
		})
	}
}

func TestSetOrderSideStatusAndType(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		state          string
		requestType    string
		expectedSide   order.Side
		expectedType   order.Type
		expectedStatus order.Status
		expectedTIF    order.TimeInForce
	}
	testCases := []testCase{
		{
			name:           "buy market",
			state:          "filled",
			requestType:    string(SpotOrderTypeBuyMarket),
			expectedSide:   order.Buy,
			expectedType:   order.Market,
			expectedStatus: order.Filled,
		},
		{
			name:           "sell market",
			state:          "partial-filled",
			requestType:    string(SpotOrderTypeSellMarket),
			expectedSide:   order.Sell,
			expectedType:   order.Market,
			expectedStatus: order.PartiallyFilled,
		},
		{
			name:           "buy limit",
			state:          "submitted",
			requestType:    string(SpotOrderTypeBuyLimit),
			expectedSide:   order.Buy,
			expectedType:   order.Limit,
			expectedStatus: order.New,
		},
		{
			name:           "sell limit",
			state:          "canceled",
			requestType:    string(SpotOrderTypeSellLimit),
			expectedSide:   order.Sell,
			expectedType:   order.Limit,
			expectedStatus: order.Cancelled,
		},
		{name: "buy limit-maker", state: "submitted", requestType: "buy-limit-maker", expectedSide: order.Buy, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.PostOnly},
		{name: "buy ioc", state: "submitted", requestType: "buy-ioc", expectedSide: order.Buy, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.ImmediateOrCancel},
		{name: "buy limit-fok", state: "submitted", requestType: "buy-limit-fok", expectedSide: order.Buy, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.FillOrKill},
		{name: "buy stop-limit", state: "submitted", requestType: "buy-stop-limit", expectedSide: order.Buy, expectedType: order.StopLimit, expectedStatus: order.New, expectedTIF: order.UnknownTIF},
		{name: "buy stop-limit-fok", state: "submitted", requestType: "buy-stop-limit-fok", expectedSide: order.Buy, expectedType: order.StopLimit, expectedStatus: order.New, expectedTIF: order.FillOrKill},
		{name: "sell limit-maker", state: "submitted", requestType: "sell-limit-maker", expectedSide: order.Sell, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.PostOnly},
		{name: "sell ioc", state: "submitted", requestType: "sell-ioc", expectedSide: order.Sell, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.ImmediateOrCancel},
		{name: "sell limit-fok", state: "submitted", requestType: "sell-limit-fok", expectedSide: order.Sell, expectedType: order.Limit, expectedStatus: order.New, expectedTIF: order.FillOrKill},
		{name: "sell stop-limit", state: "submitted", requestType: "sell-stop-limit", expectedSide: order.Sell, expectedType: order.StopLimit, expectedStatus: order.New, expectedTIF: order.UnknownTIF},
		{name: "sell stop-limit-fok", state: "submitted", requestType: "sell-stop-limit-fok", expectedSide: order.Sell, expectedType: order.StopLimit, expectedStatus: order.New, expectedTIF: order.FillOrKill},
		{name: "stop-limit awaiting its trigger", state: "created", requestType: "buy-stop-limit", expectedSide: order.Buy, expectedType: order.StopLimit, expectedStatus: order.Pending},
		{name: "limit being cancelled", state: "canceling", requestType: "sell-limit", expectedSide: order.Sell, expectedType: order.Limit, expectedStatus: order.PendingCancel},
		{name: "unknown", state: "invalid", requestType: "invalid", expectedSide: order.UnknownSide, expectedType: order.UnknownType, expectedStatus: order.UnknownStatus},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			detail := &order.Detail{Exchange: e.Name}
			setOrderSideStatusAndType(tt.state, tt.requestType, detail)
			assert.Equal(t, tt.expectedSide, detail.Side, "side should match")
			assert.Equal(t, tt.expectedType, detail.Type, "order type should match")
			assert.Equal(t, tt.expectedStatus, detail.Status, "status should match")
			assert.Equal(t, tt.expectedTIF, detail.TimeInForce, "time in force should match")
		})
	}
}

func TestGetFuturesContractDetails(t *testing.T) {
	t.Parallel()
	t.Run("spot", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetFuturesContractDetails(t.Context(), asset.Spot)
		require.ErrorIs(t, err, futures.ErrNotFuturesAsset, "GetFuturesContractDetails must reject spot")
	})
	for _, tc := range []struct {
		a   asset.Item
		exp []futures.Contract
	}{
		{a: asset.CoinMarginedFutures, exp: []futures.Contract{
			{
				Exchange:           e.Name,
				Name:               btcusdPair,
				Underlying:         currency.NewBTCUSD(),
				Asset:              asset.CoinMarginedFutures,
				StartDate:          time.UnixMilli(1585094400000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.BTC,
				Multiplier:         100,
			},
			{
				Exchange:           e.Name,
				Name:               ethusdPair,
				Underlying:         currency.NewPair(currency.ETH, currency.USD),
				Asset:              asset.CoinMarginedFutures,
				StartDate:          time.UnixMilli(1585872000000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.ETH,
				Multiplier:         10,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("XRP", "USD", "-"),
				Underlying:         currency.NewPair(currency.XRP, currency.USD),
				Asset:              asset.CoinMarginedFutures,
				StartDate:          time.UnixMilli(1586476800000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.XRP,
				Multiplier:         10,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("TRX", "USD", "-"),
				Underlying:         currency.NewPair(currency.TRX, currency.USD),
				Asset:              asset.CoinMarginedFutures,
				StartDate:          time.UnixMilli(1586822400000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.TRX,
				Multiplier:         10,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("DOGE", "USD", "-"),
				Underlying:         currency.NewPair(currency.DOGE, currency.USD),
				Asset:              asset.CoinMarginedFutures,
				StartDate:          time.UnixMilli(1597190400000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.DOGE,
				Multiplier:         10,
			},
		}},
		{a: asset.USDTMarginedFutures, exp: []futures.Contract{
			{
				Exchange:           e.Name,
				Name:               btcusdtPair,
				Underlying:         btcusdtPair,
				Asset:              asset.USDTMarginedFutures,
				StartDate:          time.UnixMilli(1603238400000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Linear,
				SettlementCurrency: currency.USDT,
				Multiplier:         0.001,
			},
			{
				Exchange:           e.Name,
				Name:               ethusdtPair,
				Underlying:         ethusdtPair,
				Asset:              asset.USDTMarginedFutures,
				StartDate:          time.UnixMilli(1603238400000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Linear,
				SettlementCurrency: currency.USDT,
				Multiplier:         0.01,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("LTC", "USDT", "-"),
				Underlying:         currency.NewPairWithDelimiter("LTC", "USDT", "-"),
				Asset:              asset.USDTMarginedFutures,
				StartDate:          time.UnixMilli(1605052800000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Linear,
				SettlementCurrency: currency.USDT,
				Multiplier:         0.1,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("DOGE", "USDT", "-"),
				Underlying:         currency.NewPairWithDelimiter("DOGE", "USDT", "-"),
				Asset:              asset.USDTMarginedFutures,
				StartDate:          time.UnixMilli(1610496000000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Linear,
				SettlementCurrency: currency.USDT,
				Multiplier:         100,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
				Underlying:         currency.NewPairWithDelimiter("SHIB", "USDT", "-"),
				Asset:              asset.USDTMarginedFutures,
				StartDate:          time.UnixMilli(1620691200000).UTC(),
				IsActive:           true,
				Type:               futures.Perpetual,
				SettlementType:     futures.Linear,
				SettlementCurrency: currency.USDT,
				Multiplier:         1000,
			},
		}},
		{a: asset.Futures, exp: []futures.Contract{
			{
				Exchange:           e.Name,
				Name:               recordedDeliveryContract,
				Underlying:         currency.NewBTCUSD(),
				Asset:              asset.Futures,
				StartDate:          time.UnixMilli(1794528000000).UTC(),
				EndDate:            time.Unix(1795766400, 0),
				IsActive:           true,
				Type:               futures.Weekly,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.BTC,
				Multiplier:         100,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPair(currency.BTC, currency.NewCode("261204")),
				Underlying:         currency.NewBTCUSD(),
				Asset:              asset.Futures,
				StartDate:          time.UnixMilli(1795132800000).UTC(),
				EndDate:            time.Unix(1796371200, 0),
				IsActive:           true,
				Type:               futures.Weekly,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.BTC,
				Multiplier:         100,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPair(currency.BTC, currency.NewCode("261225")),
				Underlying:         currency.NewBTCUSD(),
				Asset:              asset.Futures,
				StartDate:          time.UnixMilli(1789084800000).UTC(),
				EndDate:            time.Unix(1798185600, 0),
				IsActive:           true,
				Type:               futures.Quarterly,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.BTC,
				Multiplier:         100,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPair(currency.ETH, currency.NewCode("261127")),
				Underlying:         currency.NewPair(currency.ETH, currency.USD),
				Asset:              asset.Futures,
				StartDate:          time.UnixMilli(1794528000000).UTC(),
				EndDate:            time.Unix(1795766400, 0),
				IsActive:           true,
				Type:               futures.Weekly,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.ETH,
				Multiplier:         10,
			},
			{
				Exchange:           e.Name,
				Name:               currency.NewPair(currency.ETH, currency.NewCode("261204")),
				Underlying:         currency.NewPair(currency.ETH, currency.USD),
				Asset:              asset.Futures,
				StartDate:          time.UnixMilli(1795132800000).UTC(),
				EndDate:            time.Unix(1796371200, 0),
				IsActive:           true,
				Type:               futures.Weekly,
				SettlementType:     futures.Inverse,
				SettlementCurrency: currency.ETH,
				Multiplier:         10,
			},
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			result, err := e.GetFuturesContractDetails(t.Context(), tc.a)
			require.NoErrorf(t, err, "GetFuturesContractDetails must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetFuturesContractDetails should return the contracts HTX lists")
				return
			}
			require.NotEmpty(t, result, "GetFuturesContractDetails must return the contracts HTX lists")
			for i := range result {
				assert.Equalf(t, tc.a, result[i].Asset, "contract %s should be for the requested asset", result[i].Name)
				assert.Positivef(t, result[i].Multiplier, "contract %s should have a contract size", result[i].Name)
			}
		})
	}
}

func TestGetLatestFundingRates(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLatestFundingRates(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "GetLatestFundingRates must reject a nil request")
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.Spot, Pair: btcusdtPair})
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetLatestFundingRates must reject an asset without funding")
	})
	t.Run("null reply", func(t *testing.T) {
		t.Parallel()
		ex := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate", `null`, nil)
		resp, err := ex.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair})
		require.ErrorIs(t, err, errExpectedResponseBody, "GetLatestFundingRates must refuse a reply without its rates")
		assert.Empty(t, resp, "GetLatestFundingRates should return no rates with the error")
	})
	t.Run("USDT margined predicted rate", func(t *testing.T) {
		t.Parallel()
		resp, err := e.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, IncludePredictedRate: true})
		require.ErrorIs(t, err, common.ErrFunctionNotSupported, "USDT-margined predicted funding rates must be rejected")
		assert.Empty(t, resp, "unsupported predicted funding rates should not be returned")
	})
	for _, tc := range []struct {
		name string
		req  *fundingrate.LatestRateRequest
		exp  []fundingrate.LatestRateResponse
	}{
		{name: "coinmarginedfutures", req: &fundingrate.LatestRateRequest{Asset: asset.CoinMarginedFutures, Pair: btcusdPair, IncludePredictedRate: true}, exp: []fundingrate.LatestRateResponse{
			{
				Exchange: e.Name,
				Asset:    asset.CoinMarginedFutures,
				Pair:     btcusdPair,
				LatestRate: fundingrate.Rate{
					Time: time.Unix(1795392000, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				TimeOfNextRate: time.Unix(1795420800, 0),
				TimeChecked:    mockNow,
			},
		}},
		{name: "usdtmarginedfutures", req: &fundingrate.LatestRateRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair}, exp: []fundingrate.LatestRateResponse{
			{
				Exchange: e.Name,
				Asset:    asset.USDTMarginedFutures,
				Pair:     btcusdtPair,
				LatestRate: fundingrate.Rate{
					Time: time.Unix(1795392000, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				TimeOfNextRate: time.Unix(1795420800, 0),
				TimeChecked:    mockNow,
			},
		}},
		{name: "usdtmarginedfutures enabled contracts", req: &fundingrate.LatestRateRequest{Asset: asset.USDTMarginedFutures}, exp: []fundingrate.LatestRateResponse{
			{
				Exchange: e.Name,
				Asset:    asset.USDTMarginedFutures,
				Pair:     btcusdtPair,
				LatestRate: fundingrate.Rate{
					Time: time.Unix(1795392000, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				TimeOfNextRate: time.Unix(1795420800, 0),
				TimeChecked:    mockNow,
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result, err := e.GetLatestFundingRates(t.Context(), tc.req)
			require.NoError(t, err, "GetLatestFundingRates must not error")
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetLatestFundingRates should return the contracts' latest and next funding")
				return
			}
			require.NotEmpty(t, result, "GetLatestFundingRates must return the contract's funding rate")
			for i := range result {
				assert.Truef(t, result[i].TimeOfNextRate.After(result[i].LatestRate.Time), "%s's next funding should follow its latest", result[i].Pair)
			}
		})
	}
	t.Run("coinmarginedfutures enabled contracts", func(t *testing.T) {
		t.Parallel()
		ex := newTestExchange(t)
		if mockTests {
			// The recording's contracts are the first HTX lists, among which BTC-USD is not
			cvxusd := currency.NewPairWithDelimiter("CVX", "USD", "-")
			require.NoError(t, ex.SetPairs(currency.Pairs{cvxusd}, asset.CoinMarginedFutures, false), "SetPairs must not error for the available contracts")
			require.NoError(t, ex.SetPairs(currency.Pairs{cvxusd}, asset.CoinMarginedFutures, true), "SetPairs must not error for the enabled contracts")
		}
		result, err := ex.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.CoinMarginedFutures, IncludePredictedRate: true})
		require.NoError(t, err, "GetLatestFundingRates must not error")
		if mockTests {
			exp := []fundingrate.LatestRateResponse{
				{
					Exchange: ex.Name,
					Asset:    asset.CoinMarginedFutures,
					Pair:     currency.NewPairWithDelimiter("CVX", "USD", "-"),
					LatestRate: fundingrate.Rate{
						Time: time.Unix(1795392000, 0),
						Rate: decimal.MustFromFloat(0.0001),
					},
					TimeOfNextRate: time.Unix(1795420800, 0),
					TimeChecked:    mockNow,
				},
			}
			assert.Equal(t, exp, result, "GetLatestFundingRates should return the enabled contracts' latest and next funding")
			return
		}
		require.NotEmpty(t, result, "GetLatestFundingRates must return the enabled contracts' funding rates")
	})
	t.Run("legacy missing prediction", func(t *testing.T) {
		t.Parallel()
		upcoming := mockNow.Add(time.Hour)
		h := newReplyServerExchange(t, http.MethodGet, "/swap-api/v1/swap_funding_rate",
			fmt.Sprintf(`{"status":"ok","data":{"contract_code":"BTC-USD","funding_rate":"0.001","funding_time":"%d","next_funding_time":null,"estimated_rate":null}}`, upcoming.UnixMilli()), nil)
		h.now = func() time.Time { return mockNow }
		rates, err := h.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.CoinMarginedFutures, Pair: btcusdPair, IncludePredictedRate: true})
		require.NoError(t, err, "legacy funding without a prediction must succeed")
		require.Len(t, rates, 1, "one legacy funding rate must return")
		assert.Equal(t, upcoming, rates[0].TimeOfNextRate.UTC(), "current future settlement should be the next funding time")
		assert.Equal(t, upcoming.Add(-8*time.Hour), rates[0].LatestRate.Time.UTC(), "legacy funding should retain its configured interval")
		assert.True(t, rates[0].PredictedUpcomingRate.Time.IsZero(), "an unavailable prediction should remain absent")
	})
	for _, interval := range []time.Duration{time.Hour, 4 * time.Hour, 8 * time.Hour} {
		t.Run(interval.String(), func(t *testing.T) {
			t.Parallel()
			upcoming := mockNow.Add(time.Hour)
			next := upcoming.Add(interval)
			h := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate", fmt.Sprintf(`{"code":200,"data":[{"contract_code":"BTC-USDT","funding_rate":"0.001","funding_time":"%d","next_funding_time":"%d"}]}`, upcoming.UnixMilli(), next.UnixMilli()), nil)
			h.now = func() time.Time { return mockNow }
			rates, err := h.GetLatestFundingRates(t.Context(), &fundingrate.LatestRateRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair})
			require.NoError(t, err, "per-contract rates must succeed")
			require.Len(t, rates, 1, "one funding rate must return")
			assert.Equal(t, upcoming, rates[0].TimeOfNextRate.UTC(), "upcoming rate time should remain future")
			assert.Equal(t, upcoming.Add(-interval), rates[0].LatestRate.Time.UTC(), "latest rate time should use the contract interval")
		})
	}
}

func TestIsPerpetualFutureCurrency(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a   asset.Item
		exp bool
	}{
		{a: asset.Binary},
		{a: asset.Spot},
		{a: asset.Futures},
		{a: asset.CoinMarginedFutures, exp: true},
		{a: asset.USDTMarginedFutures, exp: true},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			result, err := e.IsPerpetualFutureCurrency(tc.a, currency.NewBTCUSDT())
			require.NoError(t, err, "IsPerpetualFutureCurrency must not error")
			assert.Equal(t, tc.exp, result, "IsPerpetualFutureCurrency should report only the swaps perpetual")
		})
	}
}

func TestUpdateTickers(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.UpdateTickers(t.Context(), asset.Binary), asset.ErrNotSupported, "UpdateTickers must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		a              asset.Item
		recorded, live currency.Pair
		exp            *ticker.Price
	}{
		{a: asset.Spot, recorded: currency.NewPair(currency.NewCode("ZIG"), currency.USDT), live: btcusdtPair, exp: &ticker.Price{
			Last:        0.037,
			High:        0.037,
			Low:         0.037,
			Bid:         0.019249,
			BidSize:     107.8234,
			Ask:         0.069249,
			AskSize:     502,
			Open:        0.037,
			Close:       0.037,
			Pair:        currency.NewPairWithDelimiter("ZIG", "USDT", "-"),
			AssetType:   asset.Spot,
			LastUpdated: time.UnixMilli(1795406984276),
		}},
		{a: asset.CoinMarginedFutures, recorded: ethusdPair, live: btcusdPair, exp: &ticker.Price{
			Last:        1729.53,
			High:        1744,
			Low:         1696.73,
			Bid:         1725.74,
			BidSize:     120,
			Ask:         1729.55,
			AskSize:     109,
			BaseVolume:  1277.6219391981726,
			QuoteVolume: 2158680,
			Open:        1717.81,
			Close:       1729.53,
			Pair:        ethusdPair,
			AssetType:   asset.CoinMarginedFutures,
			LastUpdated: time.UnixMilli(1795406996384),
		}},
		{a: asset.USDTMarginedFutures, recorded: currency.NewPairWithDelimiter("QNTX", "USDT", "-"), live: btcusdtPair, exp: &ticker.Price{
			Last:        28.98,
			High:        29.06,
			Low:         28.59,
			Bid:         28.97,
			BidSize:     970,
			Ask:         29.06,
			AskSize:     265,
			BaseVolume:  18.74,
			QuoteVolume: 540.6302,
			Open:        28.84,
			Close:       28.98,
			Pair:        currency.NewPairWithDelimiter("QNTX", "USDT", "-"),
			AssetType:   asset.USDTMarginedFutures,
			LastUpdated: time.UnixMilli(1795406993788),
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex, pair := newTestExchange(t), tc.live
			if mockTests {
				// The batch recordings hold the first tickers HTX lists
				pair = tc.recorded
				require.NoError(t, ex.SetPairs(currency.Pairs{pair}, tc.a, false), "SetPairs must not error for the available pairs")
				require.NoError(t, ex.SetPairs(currency.Pairs{pair}, tc.a, true), "SetPairs must not error for the enabled pairs")
			}
			require.NoErrorf(t, ex.UpdateTickers(t.Context(), tc.a), "UpdateTickers must not error for %s", tc.a)
			result, err := ticker.GetTicker(ex.Name, pair, tc.a)
			require.NoError(t, err, "UpdateTickers must store the enabled pair's ticker")
			if mockTests {
				exp := *tc.exp
				exp.ExchangeName = ex.Name
				assert.Equal(t, &exp, result, "UpdateTickers should store HTX's ticker at the time HTX sent it")
				return
			}
			assertLiveTicker(t, result, pair, tc.a)
		})
	}
	t.Run("futures", func(t *testing.T) {
		t.Parallel()
		contract := deliveryContract(t)
		if mockTests {
			// The batch recording holds BTC's quarterly contract, not its weekly one
			contract = currency.NewPair(currency.BTC, currency.NewCode("261225"))
		}
		ex := newDeliveryTestExchange(t, contract)
		require.NoError(t, ex.UpdateTickers(t.Context(), asset.Futures), "UpdateTickers must not error")
		result, err := ticker.GetTicker(ex.Name, contract, asset.Futures)
		require.NoError(t, err, "UpdateTickers must store the enabled contract's ticker")
		if mockTests {
			exp := &ticker.Price{
				Last:         61255.05,
				High:         61808.25,
				Low:          60405.05,
				Bid:          60832.25,
				BidSize:      2,
				Ask:          61883.56,
				AskSize:      1,
				BaseVolume:   6.5726713343797165,
				QuoteVolume:  397800,
				Open:         60877.55,
				Close:        61255.05,
				Pair:         currency.NewPairWithDelimiter("BTC", "261225", "-").Upper(),
				ExchangeName: ex.Name,
				AssetType:    asset.Futures,
				LastUpdated:  time.UnixMilli(1795406995047),
			}
			assert.Equal(t, exp, result, "UpdateTickers should store HTX's ticker under the contract its alias names")
			return
		}
		assertLiveTicker(t, result, contract, asset.Futures)
	})
	type testCase struct {
		name     string
		item     asset.Item
		pair     currency.Pair
		path     string
		response string
	}
	for _, tc := range []testCase{
		{
			name: "spot last price", item: asset.Spot, pair: btcusdtPair, path: "/market/tickers",
			response: `{"status":"ok","data":[{"symbol":"btcusdt","open":1,"high":3,"low":1,"close":2,"amount":4,"vol":8,"bid":1.9,"bidSize":2,"ask":2.1,"askSize":3}]}`,
		},
		{
			name: "coin margined futures last price", item: asset.CoinMarginedFutures, pair: btcusdPair, path: "/v2/swap-ex/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC-USD","open":"1","high":"3","low":"1","close":"2","amount":"4","vol":"8","bid":[1.9,2],"ask":[2.1,3]}]}`,
		},
		{
			name: "USDT margined futures last price", item: asset.USDTMarginedFutures, pair: btcusdtPair, path: "/v2/linear-swap-ex/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC-USDT","open":"1","high":"3","low":"1","close":"2","amount":"4","vol":"8","bid":[1.9,2],"ask":[2.1,3]}]}`,
		},
		{
			name: "delivery futures last price", item: asset.Futures, pair: btccwPair, path: "/v2/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC_CW","open":"1","high":"3","low":"1","close":"2","amount":"4","vol":"8","bid":[1.9,2],"ask":[2.1,3]}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, tc.path, tc.response, nil)
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, false), "available pair must be set")
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, true), "enabled pair must be set")
			require.NoError(t, h.UpdateTickers(t.Context(), tc.item), "UpdateTickers must not error")
			price, err := ticker.GetTicker(h.Name, tc.pair, tc.item)
			require.NoError(t, err, "updated ticker must be cached")
			assert.Equal(t, price.Close, price.Last, "Last should carry the closing price")
		})
	}

	t.Run("delivery futures by alias", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v2/market/detail/batch_merged", `{"status":"ok","ticks":[{"symbol":"BTC_CW","open":"1","high":"3","low":"1","close":"2","amount":"4","vol":"800","number_of":"8","bid":[1.9,2],"ask":[2.1,3]}]}`, nil)
		dated := currency.NewPair(currency.BTC, currency.NewCode("261016"))
		require.NoError(t, h.SetPairs(currency.Pairs{dated}, asset.Futures, false), "dated pair must be available")
		require.NoError(t, h.SetPairs(currency.Pairs{dated}, asset.Futures, true), "dated pair must be enabled")
		h.deliveryAliases = map[string]aliasContract{"CW": {expiry: dated.Quote}}
		require.NoError(t, h.UpdateTickers(t.Context(), asset.Futures), "alias ticker must update")
		price, err := ticker.GetTicker(h.Name, dated, asset.Futures)
		require.NoError(t, err, "alias must resolve to its dated pair")
		assert.Equal(t, 2.0, price.Last, "alias ticker should retain its closing price")
		assert.Equal(t, 800.0, price.QuoteVolume, "batch vol should retain USD turnover")
	})

	type tickerResponseCase struct {
		name     string
		item     asset.Item
		pair     currency.Pair
		path     string
		response string
	}
	for _, tc := range []tickerResponseCase{
		{
			name: "coin margined empty bid", item: asset.CoinMarginedFutures, pair: btcusdPair, path: "/v2/swap-ex/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC-USD","bid":[],"ask":[2.1,3]}]}`,
		},
		{
			name: "USDT margined empty ask", item: asset.USDTMarginedFutures, pair: btcusdtPair, path: "/v2/linear-swap-ex/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC-USDT","bid":[1.9,2],"ask":[]}]}`,
		},
		{
			name: "delivery futures empty bid", item: asset.Futures, pair: btccwPair, path: "/v2/market/detail/batch_merged",
			response: `{"status":"ok","ticks":[{"contract_code":"BTC_CW","bid":[],"ask":[2.1,3]}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, tc.path, tc.response, nil)
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, false), "available pair must be set")
			otherPair := currency.NewPair(currency.ETH, tc.pair.Quote)
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair, otherPair}, tc.item, false), "available pairs must be set")
			require.NoError(t, h.SetPairs(currency.Pairs{otherPair}, tc.item, true), "another pair must be enabled")
			require.NoError(t, h.UpdateTickers(t.Context(), tc.item), "malformed disabled ticker must be ignored")
			require.NoError(t, h.SetPairs(currency.Pairs{tc.pair}, tc.item, true), "enabled pair must be set")
			err := h.UpdateTickers(t.Context(), tc.item)
			if strings.Contains(tc.name, "ask") {
				require.ErrorIs(t, err, errInvalidAskData, "UpdateTickers must reject an empty ask")
			} else {
				require.ErrorIs(t, err, errInvalidBidData, "UpdateTickers must reject an empty bid")
			}
		})
	}
}

func TestGetOpenInterest(t *testing.T) {
	t.Parallel()
	btcKey := key.PairAsset{Base: currency.BTC.Item, Quote: currency.USDT.Item, Asset: asset.USDTMarginedFutures}
	ltcKey := key.PairAsset{Base: currency.LTC.Item, Quote: currency.USDT.Item, Asset: asset.USDTMarginedFutures}
	ethKey := key.PairAsset{Base: currency.ETH.Item, Quote: currency.USDT.Item, Asset: asset.USDTMarginedFutures}
	for _, tc := range []struct {
		name          string
		keys          []key.PairAsset
		contracts     []string
		failed        string
		otherAssets   bool
		assetDisabled bool
		wantErr       error
	}{
		{name: "requested contracts only", keys: []key.PairAsset{btcKey, ethKey}, contracts: []string{"BTC-USDT", "ETH-USDT"}, failed: "XRP-USDT", otherAssets: true},
		{name: "same pair on another asset", keys: []key.PairAsset{btcKey, {Base: currency.ETH.Item, Quote: currency.USDT.Item, Asset: asset.CoinMarginedFutures}}, contracts: []string{"BTC-USDT"}, failed: "ETH-USDT"},
		{name: "explicit disabled contract", keys: []key.PairAsset{ltcKey}, contracts: []string{"LTC-USDT"}},
		{name: "mixed enabled and disabled contracts", keys: []key.PairAsset{ltcKey, btcKey}, contracts: []string{"LTC-USDT", "BTC-USDT"}},
		{name: "explicit contract with asset disabled", keys: []key.PairAsset{ltcKey}, contracts: []string{"LTC-USDT"}, assetDisabled: true},
		{name: "duplicate keys", keys: []key.PairAsset{btcKey, btcKey}, contracts: []string{"BTC-USDT"}, failed: "ETH-USDT"},
		{name: "all enabled contracts", contracts: []string{"BTC-USDT", "ETH-USDT", "XRP-USDT"}},
		{name: "empty keys", keys: []key.PairAsset{}, contracts: []string{"BTC-USDT", "ETH-USDT", "XRP-USDT"}},
		{name: "requested contract failure", keys: []key.PairAsset{btcKey, ethKey}, contracts: []string{"BTC-USDT", "ETH-USDT"}, failed: "ETH-USDT", wantErr: errAPIResponse},
	} {
		t.Run("V5 request scope "+tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var requested []string
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !assert.Equal(t, "/v5/market/open_interest", r.URL.Path, "only the requested asset should reach HTX") {
					http.Error(w, "unexpected asset request", http.StatusBadRequest)
					return
				}
				contract := r.URL.Query().Get("contract_code")
				mu.Lock()
				requested = append(requested, contract)
				mu.Unlock()
				if contract == tc.failed {
					_, _ = w.Write([]byte(`{"code":500,"message":"contract unavailable"}`))
					return
				}
				assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"data": map[string]any{"contract_code": contract, "amount": "10"},
				}), "mock open-interest response should encode")
			}))
			if !tc.otherAssets {
				for _, a := range h.GetAssetTypes(true) {
					if a != asset.USDTMarginedFutures {
						require.NoError(t, h.CurrencyPairs.SetAssetEnabled(a, false), "unrequested asset must be disabled")
					}
				}
			}
			pairs := currency.Pairs{btcusdtPair, currency.NewPair(currency.ETH, currency.USDT), currency.NewPair(currency.XRP, currency.USDT), currency.NewPair(currency.LTC, currency.USDT)}
			require.NoError(t, h.SetPairs(pairs, asset.USDTMarginedFutures, false), "available contracts must include the disabled pair")
			require.NoError(t, h.SetPairs(pairs[:3], asset.USDTMarginedFutures, true), "only the first three contracts must be enabled")
			if tc.assetDisabled {
				require.NoError(t, h.CurrencyPairs.SetAssetEnabled(asset.USDTMarginedFutures, false), "test must disable the entire asset")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := h.GetOpenInterest(ctx, tc.keys...)
			mu.Lock()
			contracts := slices.Clone(requested)
			mu.Unlock()
			assert.Equal(t, tc.contracts, contracts, "only selected contracts should be requested")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "requested contract errors must propagate")
				return
			}
			require.NoError(t, err, "unrequested contracts must not prevent successful results")
			require.Len(t, result, len(tc.contracts), "each requested contract must have one result")
			for i := range result {
				pair, err := currency.NewPairFromString(tc.contracts[i])
				require.NoError(t, err, "expected contract must parse")
				assert.True(t, pair.Equal(result[i].Key.Pair()), "result ordering and pair should match the requests")
				assert.Equal(t, asset.USDTMarginedFutures, result[i].Key.Asset, "result asset should match the requested asset")
				assert.Equal(t, 10.0, result[i].OpenInterest, "open interest should retain the venue amount")
			}
		})
	}
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("null V5 all=%v", all), func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v5/market/open_interest", `null`, nil)
			for _, a := range h.GetAssetTypes(true) {
				if a != asset.USDTMarginedFutures {
					require.NoError(t, h.CurrencyPairs.SetAssetEnabled(a, false), "other assets must be disabled for null V5 coverage")
				}
			}
			var keys []key.PairAsset
			if !all {
				keys = append(keys, key.PairAsset{Base: currency.BTC.Item, Quote: currency.USDT.Item, Asset: asset.USDTMarginedFutures})
			}
			_, err := h.GetOpenInterest(t.Context(), keys...)
			require.ErrorIs(t, err, errExpectedResponseBody, "null open interest must return an error")
		})
	}
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetOpenInterest(t.Context(), key.PairAsset{Base: currency.BTC.Item, Quote: currency.USDT.Item, Asset: asset.Spot})
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetOpenInterest must reject an asset without open interest")
	})
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
		exp  float64
	}{
		{a: asset.CoinMarginedFutures, pair: btcusdPair, exp: 272.0826134885213},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, exp: 9099.379},
		{a: asset.Futures, exp: 0.18241651390640892},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			ex, pair := e, tc.pair
			if tc.a == asset.Futures {
				pair = deliveryContract(t)
				ex = newDeliveryTestExchange(t, pair)
			}
			result, err := ex.GetOpenInterest(t.Context(), key.PairAsset{Base: pair.Base.Item, Quote: pair.Quote.Item, Asset: tc.a})
			require.NoErrorf(t, err, "GetOpenInterest must not error for %s", tc.a)
			if mockTests {
				exp := []futures.OpenInterest{{Key: key.NewExchangeAssetPair(ex.Name, tc.a, pair), OpenInterest: tc.exp}}
				assert.Equal(t, exp, result, "GetOpenInterest should return the contract's open interest")
				return
			}
			require.Len(t, result, 1, "GetOpenInterest must return the contract's open interest")
			assert.True(t, result[0].Key.Pair().Equal(pair), "GetOpenInterest should return the requested contract")
			assert.Positive(t, result[0].OpenInterest, "GetOpenInterest should return the contract's open interest")
		})
	}
	t.Run("every enabled contract", func(t *testing.T) {
		t.Parallel()
		ex := newDeliveryTestExchange(t, deliveryContract(t))
		result, err := ex.GetOpenInterest(t.Context())
		require.NoError(t, err, "GetOpenInterest must not error")
		if mockTests {
			exp := []futures.OpenInterest{
				{Key: key.NewExchangeAssetPair(ex.Name, asset.Futures, recordedDeliveryContract), OpenInterest: 0.19248132074809987},
				{Key: key.NewExchangeAssetPair(ex.Name, asset.USDTMarginedFutures, btcusdtPair), OpenInterest: 9099.379},
			}
			assert.Equal(t, exp, result, "GetOpenInterest should return the enabled contracts' open interest, by asset")
			return
		}
		assert.NotEmpty(t, result, "GetOpenInterest should return the enabled contracts' open interest")
	})
}

func TestGetCurrencyTradeURL(t *testing.T) {
	t.Parallel()
	for _, a := range e.GetAssetTypes(false) {
		pairs, err := e.CurrencyPairs.GetPairs(a, false)
		require.NoErrorf(t, err, "GetPairs must not error for %s", a)
		require.NotEmptyf(t, pairs, "GetPairs must return %s pairs", a)
		resp, err := e.GetCurrencyTradeURL(t.Context(), a, pairs[0])
		require.NoErrorf(t, err, "GetCurrencyTradeURL must not error for %s", a)
		assert.NotEmptyf(t, resp, "GetCurrencyTradeURL should return a URL for %s", a)
	}
}

func TestUpdateOrderExecutionLimits(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.UpdateOrderExecutionLimits(t.Context(), asset.Binary), asset.ErrNotSupported, "UpdateOrderExecutionLimits must reject an asset HTX does not trade")
	})
	for _, tc := range []struct {
		a              asset.Item
		recorded, live currency.Pair
		exp            limits.MinMaxLevel
	}{
		{
			a: asset.Spot, recorded: currency.NewPair(currency.BSV, currency.USDT), live: btcusdtPair,
			exp: limits.MinMaxLevel{PriceStepIncrementSize: 0.0001, MinimumBaseAmount: 0.001, MaximumBaseAmount: 10000, MinimumQuoteAmount: 1, AmountStepIncrementSize: 0.0001, QuoteStepIncrementSize: 0.00000001},
		},
		{
			a: asset.CoinMarginedFutures, recorded: btcusdPair, live: btcusdPair,
			exp: limits.MinMaxLevel{PriceStepIncrementSize: 0.1, MultiplierDecimal: 100, MinimumBaseAmount: 1, AmountStepIncrementSize: 1, Listed: time.UnixMilli(1585094400000).UTC()},
		},
		{
			a: asset.USDTMarginedFutures, recorded: btcusdtPair, live: btcusdtPair,
			exp: limits.MinMaxLevel{PriceStepIncrementSize: 0.1, MultiplierDecimal: 0.001, MinimumBaseAmount: 1, AmountStepIncrementSize: 1, Listed: time.UnixMilli(1603238400000).UTC()},
		},
		{
			a:   asset.Futures,
			exp: limits.MinMaxLevel{PriceStepIncrementSize: 0.01, MultiplierDecimal: 100, MinimumBaseAmount: 1, AmountStepIncrementSize: 1, Listed: time.UnixMilli(1794528000000).UTC(), Expiry: time.UnixMilli(1795766400000)},
		},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			pair := tc.live
			if mockTests {
				// The symbols recording holds the first symbols HTX lists, among which BTC-USDT is not
				pair = tc.recorded
			}
			ex := newTestExchange(t)
			if tc.a == asset.Futures {
				pair = deliveryContract(t)
				ex = newDeliveryTestExchange(t, pair)
			}
			before := time.Now()
			require.NoErrorf(t, ex.UpdateOrderExecutionLimits(t.Context(), tc.a), "UpdateOrderExecutionLimits must not error for %s", tc.a)
			result, err := ex.GetOrderExecutionLimits(tc.a, pair)
			require.NoErrorf(t, err, "GetOrderExecutionLimits must not error for %s", pair)
			if mockTests {
				assert.WithinRange(t, result.UpdatedAt, before, time.Now(), "UpdateOrderExecutionLimits should stamp the limits when loading them")
				exp := tc.exp
				exp.Key, exp.UpdatedAt = key.NewExchangeAssetPair(ex.Name, tc.a, pair), result.UpdatedAt
				assert.Equal(t, exp, result, "UpdateOrderExecutionLimits should load the pair's trading rules")
				return
			}
			assert.Positive(t, result.PriceStepIncrementSize, "PriceStepIncrementSize should be positive")
			assert.Positive(t, result.MinimumBaseAmount, "MinimumBaseAmount should be positive")
			assert.Positive(t, result.AmountStepIncrementSize, "AmountStepIncrementSize should be positive")
		})
	}
}

// updatePairsMutex serialises updatePairsOnce, which keeps the delivery aliases it finds in deliveryAliasesCache for
// the exchanges whose pairs it restores from testexch's cache
var (
	updatePairsMutex     sync.Mutex
	deliveryAliasesCache map[string]aliasContract
)

func TestCancelBatchOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a      asset.Item
		orders []order.Cancel
		exp    map[string]string
	}{
		{
			a:      asset.Spot,
			orders: []order.Cancel{{AssetType: asset.Spot, ClientOrderID: "12345"}, {AssetType: asset.Spot, ClientOrderID: "123456"}},
			exp:    map[string]string{"12345": htxStatusSuccess, "123456": "Incorrectorderstate", "357631450723117": "Incorrectorderstate"},
		},
		{
			a:      asset.CoinMarginedFutures,
			orders: []order.Cancel{{AssetType: asset.CoinMarginedFutures, Pair: btcusdPair, OrderID: "768503271974985728"}, {AssetType: asset.CoinMarginedFutures, Pair: btcusdPair, OrderID: "771038212360937472"}},
			exp:    map[string]string{"768503271974985728": missingOrderMessage, "771038212360937472": htxStatusSuccess},
		},
		{
			a: asset.USDTMarginedFutures,
			orders: []order.Cancel{
				{AssetType: asset.USDTMarginedFutures, Pair: testV5ContractCode, OrderID: "1329854623927160832"},
				{AssetType: asset.USDTMarginedFutures, Pair: testV5ContractCode, OrderID: "1329854624082350080"},
				{AssetType: asset.USDTMarginedFutures, Pair: testV5ContractCode, OrderID: "1329854624141070336"},
				{AssetType: asset.USDTMarginedFutures, Pair: testV5ContractCode, OrderID: "1329854624195596288"},
			},
			exp: map[string]string{
				"1329854623927160832": htxStatusSuccess, "1329854624082350080": htxStatusSuccess,
				"1329854624141070336": htxStatusSuccess, "1329854624195596288": htxStatusSuccess,
			},
		},
		{
			a:      asset.Futures,
			orders: []order.Cancel{{AssetType: asset.Futures, Pair: documentedDeliveryContract, OrderID: "769206471845261312"}, {AssetType: asset.Futures, Pair: documentedDeliveryContract, OrderID: "773120304138219520"}},
			exp:    map[string]string{"769206471845261312": "Thisorderdoesntexist.", "773120304138219520": htxStatusSuccess},
		},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			orders := tc.orders
			if !mockTests {
				orders = []order.Cancel{liveTestOrder(t, tc.a)}
			}
			result, err := e.CancelBatchOrders(t.Context(), orders)
			require.NoErrorf(t, err, "CancelBatchOrders must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, &order.CancelBatchResponse{Status: tc.exp}, result, "CancelBatchOrders should report each order HTX answered for")
				return
			}
			assert.Equal(t, htxStatusSuccess, result.Status[orders[0].OrderID], "CancelBatchOrders should cancel the order")
		})
	}
	type marketCase struct {
		assetType asset.Item
		path      string
		pair      currency.Pair
		limit     int
		response  string
	}
	markets := []marketCase{
		{assetType: asset.Spot, path: "/v1/order/orders/batchcancel", pair: btcusdtPair, limit: 50, response: `{"status":"ok","data":{"success":[],"failed":[]}}`},
		{assetType: asset.Futures, path: "/api/v1/contract_cancel", pair: btccwPair, limit: 10, response: `{"status":"ok","data":{"successes":"","errors":[]}}`},
		{assetType: asset.CoinMarginedFutures, path: "/swap-api/v1/swap_cancel", pair: btcusdPair, limit: 10, response: `{"status":"ok","data":{"successes":"","errors":[]}}`},
		{assetType: asset.USDTMarginedFutures, path: "/v5/trade/cancel_batch_orders", pair: btcusdtPair, limit: 10, response: `{"code":200,"data":[]}`},
	}
	for _, market := range markets {
		for _, clientIDs := range []bool{false, true} {
			type testCase struct {
				name    string
				count   int
				mixed   bool
				wantErr error
			}
			for _, tc := range []testCase{
				{name: "one", count: 1},
				{name: "maximum", count: market.limit},
				{name: "over maximum", count: market.limit + 1, wantErr: errCancelOrderLimitExceeded},
				{name: "mixed identifier kinds", count: 2, mixed: true, wantErr: errMixedOrderIdentifiers},
			} {
				t.Run(fmt.Sprintf("%s/clientIDs=%t/%s", market.assetType, clientIDs, tc.name), func(t *testing.T) {
					t.Parallel()
					cancels := make([]order.Cancel, tc.count)
					ids := make([]string, tc.count)
					for i := range cancels {
						ids[i] = strconv.Itoa(i + 1)
						cancels[i] = order.Cancel{AssetType: market.assetType, Pair: market.pair, OrderID: ids[i]}
						if clientIDs {
							// An individual order's client ID takes precedence over its exchange ID.
							cancels[i].OrderID = "ignored"
							cancels[i].ClientOrderID = ids[i]
						}
					}
					if tc.mixed {
						if clientIDs {
							cancels[1].ClientOrderID = ""
							cancels[1].OrderID = ids[1]
						} else {
							cancels[1].ClientOrderID = ids[1]
						}
					}
					var calls atomic.Int32
					h := newReplyServerExchange(t, http.MethodPost, market.path, market.response, func(r *http.Request) {
						calls.Add(1)
						var body map[string]any
						require.NoError(t, json.NewDecoder(r.Body).Decode(&body), "batch request must decode")
						field, omitted := "order_id", "client_order_id"
						if market.assetType == asset.Spot {
							field, omitted = "order-ids", "client-order-ids"
						}
						if clientIDs {
							field, omitted = omitted, field
						}
						assert.NotContains(t, body, omitted, "batch should contain one identifier kind")
						var sent []string
						if market.assetType == asset.Futures || market.assetType == asset.CoinMarginedFutures {
							joined, ok := body[field].(string)
							require.True(t, ok, "legacy identifiers must decode as a string")
							sent = strings.Split(joined, ",")
						} else {
							values, ok := body[field].([]any)
							require.True(t, ok, "batch identifiers must decode as an array")
							for _, value := range values {
								identifier, ok := value.(string)
								require.True(t, ok, "batch identifiers must be strings")
								sent = append(sent, identifier)
							}
						}
						assert.Equal(t, ids, sent, "one request should contain every selected identifier")
					})
					response, err := h.CancelBatchOrders(t.Context(), cancels)
					if tc.wantErr != nil {
						require.ErrorIs(t, err, tc.wantErr, "invalid batches must return the validation error")
						assert.Zero(t, calls.Load(), "invalid batches should not send a request")
						return
					}
					require.NoError(t, err, "supported batches must succeed")
					require.NotNil(t, response, "successful batches must return statuses")
					assert.Equal(t, int32(1), calls.Load(), "a batch should send exactly one request")
				})
			}
		}
		t.Run(market.assetType.String()+"/API error", func(t *testing.T) {
			t.Parallel()
			body := `{"status":"error","err_code":1000,"err_msg":"batch refused"}`
			switch market.assetType {
			case asset.Spot:
				body = `{"status":"error","err-code":"system-busy","err-msg":"batch refused"}`
			case asset.USDTMarginedFutures:
				body = `{"code":1000,"message":"batch refused"}`
			}
			var calls atomic.Int32
			h := newReplyServerExchange(t, http.MethodPost, market.path, body, func(*http.Request) { calls.Add(1) })
			_, err := h.CancelBatchOrders(t.Context(), []order.Cancel{{OrderID: "1", AssetType: market.assetType, Pair: market.pair}})
			require.ErrorContains(t, err, "batch refused", "API errors must reach the caller")
			assert.Equal(t, int32(1), calls.Load(), "a failed batch should send one request")
		})
		if market.assetType == asset.Spot || market.assetType == asset.USDTMarginedFutures {
			t.Run(market.assetType.String()+"/null result", func(t *testing.T) {
				t.Parallel()
				var calls atomic.Int32
				h := newReplyServerExchange(t, http.MethodPost, market.path, `null`, func(*http.Request) { calls.Add(1) })
				_, err := h.CancelBatchOrders(t.Context(), []order.Cancel{{OrderID: "1", AssetType: market.assetType, Pair: market.pair}})
				require.ErrorIs(t, err, errExpectedResponseBody, "null responses must return an error")
				assert.Equal(t, int32(1), calls.Load(), "a null result should come from one request")
			})
		}
	}
	type testCase struct {
		name    string
		orders  []order.Cancel
		wantErr error
	}
	for _, tc := range []testCase{
		{name: "empty", wantErr: order.ErrCancelOrderIsNil},
		{name: "missing identifier", orders: []order.Cancel{{}}, wantErr: order.ErrOrderIDNotSet},
		{name: "mixed assets", orders: []order.Cancel{{OrderID: "1", AssetType: asset.Spot}, {OrderID: "2", AssetType: asset.Futures}}, wantErr: errBatchAssetMismatch},
		{name: "mixed derivative pairs", orders: []order.Cancel{{OrderID: "1", AssetType: asset.Futures, Pair: btccwPair}, {OrderID: "2", AssetType: asset.Futures, Pair: ethusdPair}}, wantErr: errBatchPairMismatch},
		{name: "empty derivative pair", orders: []order.Cancel{{OrderID: "1", AssetType: asset.CoinMarginedFutures}}, wantErr: currency.ErrCurrencyPairEmpty},
		{name: "unsupported asset", orders: []order.Cancel{{OrderID: "1", AssetType: asset.Margin}}, wantErr: asset.ErrNotSupported},
	} {
		t.Run("validation/"+tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			h := newTestServerExchange(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
			_, err := h.CancelBatchOrders(t.Context(), tc.orders)
			require.ErrorIs(t, err, tc.wantErr, "invalid requests must return their validation error")
			assert.Zero(t, calls.Load(), "validation failures should not send a request")
		})
	}
	type cancellationFieldsCase struct {
		name string
		data string
		want map[string]string
	}
	for _, tc := range []cancellationFieldsCase{
		{name: "client failures", data: `{"success":[],"failed":[{"client-order-id":"client-1","err-msg":"first rejected"},{"client-order-id":"client-2","err-msg":"second rejected"}]}`, want: map[string]string{"client-1": "first rejected", "client-2": "second rejected"}},
		{name: "partial result", data: `{"success":["client-1"],"failed":[{"client-order-id":"client-2","err-msg":"second rejected"}]}`, want: map[string]string{"client-1": htxStatusSuccess, "client-2": "second rejected"}},
		{name: "exchange ID alias", data: `{"success":["client-1"],"failed":[{"order-id":"42","client-order-id":"client-2","err-msg":"second rejected"}]}`, want: map[string]string{"client-1": htxStatusSuccess, "42": "second rejected", "client-2": "second rejected"}},
		{name: "preserve existing alias status", data: `{"success":["client-2"],"failed":[{"order-id":"42","client-order-id":"client-2","err-msg":"second rejected"}]}`, want: map[string]string{"42": "second rejected", "client-2": htxStatusSuccess}},
		{name: "unrequested alias", data: `{"success":["client-1"],"failed":[{"order-id":"42","client-order-id":"other","err-msg":"second rejected"}]}`, want: map[string]string{"42": "second rejected", "client-1": htxStatusSuccess}},
	} {
		t.Run("spot statuses/"+tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, "/v1/order/orders/batchcancel", `{"status":"ok","data":`+tc.data+`}`, nil)
			response, err := h.CancelBatchOrders(t.Context(), []order.Cancel{{AssetType: asset.Spot, ClientOrderID: "client-1"}, {AssetType: asset.Spot, ClientOrderID: "client-2"}})
			require.NoError(t, err, "per-order result envelopes must decode")
			require.NotNil(t, response, "per-order statuses must be returned")
			assert.Equal(t, tc.want, response.Status, "statuses should retain individual failures and requested aliases")
		})
	}
	for _, clientIDs := range []bool{false, true} {
		t.Run(fmt.Sprintf("V5 statuses/clientIDs=%t", clientIDs), func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, "/v5/trade/cancel_batch_orders", `{"code":200,"data":[{"client_order_id":"100","order_id":"900","code":200,"message":"Success"},{"client_order_id":"101","order_id":"901","code":1061,"message":"not found"}]}`, nil)
			cancels := []order.Cancel{{OrderID: "900", AssetType: asset.USDTMarginedFutures, Pair: btcusdtPair}, {OrderID: "901", AssetType: asset.USDTMarginedFutures, Pair: btcusdtPair}}
			want := map[string]string{"900": htxStatusSuccess, "901": "not found"}
			if clientIDs {
				cancels[0].ClientOrderID, cancels[1].ClientOrderID = "100", "101"
				want["100"], want["101"] = htxStatusSuccess, "not found"
			}
			response, err := h.CancelBatchOrders(t.Context(), cancels)
			require.NoError(t, err, "V5 per-order results must decode")
			require.NotNil(t, response, "V5 statuses must be returned")
			assert.Equal(t, want, response.Status, "V5 statuses should retain failures and requested aliases")
		})
	}
	for _, market := range markets[1:3] {
		t.Run(market.assetType.String()+"/per-order rejection", func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, market.path, `{"status":"ok","data":{"successes":"1","errors":[{"order_id":"2","err_msg":"not found"}]}}`, nil)
			response, err := h.CancelBatchOrders(t.Context(), []order.Cancel{{OrderID: "1", AssetType: market.assetType, Pair: market.pair}, {OrderID: "2", AssetType: market.assetType, Pair: market.pair}})
			require.NoError(t, err, "legacy per-order results must decode")
			require.NotNil(t, response, "legacy statuses must be returned")
			assert.Equal(t, map[string]string{"1": htxStatusSuccess, "2": "not found"}, response.Status, "legacy statuses should retain individual rejections")
		})
	}
	for _, tc := range []struct {
		name  string
		asset asset.Item
		pair  currency.Pair
		path  string
		reply string
	}{
		{
			name:  "spot order ID equal to another order's client order ID",
			asset: asset.Spot,
			pair:  currency.NewBTCUSDT(),
			path:  "/v1/order/orders/batchcancel",
			reply: `{"status":"ok","data":{"success":["22"],"failed":[{"err-msg":"Incorrect order state","order-state":7,"order-id":"22","err-code":"order-orderstate-error","client-order-id":"11"}]}}`,
		},
		{
			name:  "USDT-margined order ID equal to another order's client order ID",
			asset: asset.USDTMarginedFutures,
			pair:  currency.NewBTCUSDT(),
			path:  "/v5/trade/cancel_batch_orders",
			reply: `{"code":200,"data":[{"client_order_id":"11","code":1001,"message":"Incorrect order state","order_id":"22"},{"client_order_id":"22","code":200,"message":"成功","order_id":"1329854624141070336"}],"message":"Success","ts":1737103890390}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tc.path, r.URL.Path, "CancelBatchOrders should cancel the batch")
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.CancelBatchOrders(t.Context(), []order.Cancel{
				{AssetType: tc.asset, Pair: tc.pair, ClientOrderID: "11"},
				{AssetType: tc.asset, Pair: tc.pair, ClientOrderID: "22"},
			})
			require.NoError(t, err, "CancelBatchOrders must not error")
			exp := &order.CancelBatchResponse{Status: map[string]string{"11": "Incorrect order state", "22": htxStatusSuccess}}
			if tc.asset == asset.USDTMarginedFutures {
				exp.Status["1329854624141070336"] = htxStatusSuccess
			}
			assert.Equal(t, exp, result, "CancelBatchOrders should report each order's result under its client order ID")
		})
	}
}

func TestRecordBatchCancelStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		recorded               map[string]string
		orderID, clientOrderID string
		requestedClientIDs     []string
		exp                    map[string]string
	}{
		{name: "order ID", orderID: "1", clientOrderID: "2", exp: map[string]string{"1": "done"}},
		{name: "requested client order ID", orderID: "1", clientOrderID: "2", requestedClientIDs: []string{"2"}, exp: map[string]string{"1": "done", "2": "done"}},
		{name: "unrequested client order ID", orderID: "1", clientOrderID: "3", requestedClientIDs: []string{"2"}, exp: map[string]string{"1": "done"}},
		{name: "order ID equal to a requested client order ID", orderID: "2", clientOrderID: "3", requestedClientIDs: []string{"2", "3"}, exp: map[string]string{"3": "done"}},
		{name: "first result stands", recorded: map[string]string{"1": "earlier", "2": "earlier"}, orderID: "1", clientOrderID: "2", requestedClientIDs: []string{"2"}, exp: map[string]string{"1": "earlier", "2": "earlier"}},
		{name: "identifiers omitted", requestedClientIDs: []string{"2"}, exp: map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status := make(map[string]string)
			maps.Copy(status, tc.recorded)
			recordBatchCancelStatus(status, tc.orderID, tc.clientOrderID, "done", tc.requestedClientIDs)
			assert.Equal(t, tc.exp, status, "recordBatchCancelStatus should record the result under the order's own identifiers")
		})
	}
}

func TestGetFeeByType(t *testing.T) {
	t.Parallel()
	feeBuilder := setFeeBuilder()

	h := new(Exchange)
	require.NoError(t, testexch.Setup(h), "Setup must not error")
	_, err := h.GetFeeByType(t.Context(), nil)
	require.ErrorIs(t, err, common.ErrNilPointer, "GetFeeByType must reject nil fee builder")

	_, err = h.GetFeeByType(t.Context(), feeBuilder)
	require.NoError(t, err, "GetFeeByType must not error")
	assert.Equal(t, exchange.OfflineTradeFee, feeBuilder.FeeType, "fee type should fall back when credentials are not valid")
}

// TestBookLevel covers a tick whose book side is short or absent. HTX serves null for the side
// when nothing rests there, so neither element can be indexed unconditionally
func TestBookLevel(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name                string
		level               []float64
		wantPrice, wantSize float64
	}
	for _, tc := range []testCase{
		{name: "price and size", level: []float64{78553, 12}, wantPrice: 78553, wantSize: 12},
		{name: "price only", level: []float64{78553}, wantPrice: 78553},
		{name: "empty side", level: []float64{}},
		{name: "absent side"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			price, size := bookLevel(tc.level)
			assert.Equal(t, tc.wantPrice, price, "bookLevel should return the resting price")
			assert.Equal(t, tc.wantSize, size, "bookLevel should return the resting size")
		})
	}
}

func TestInverseContractQuoteVolume(t *testing.T) {
	t.Parallel()
	for _, expiry := range []struct {
		code, date string
	}{
		{code: "CW", date: "261106"},
		{code: "NW", date: "261113"},
		{code: "CQ", date: "261225"},
		{code: "NQ", date: "270326"},
	} {
		for _, tc := range []struct {
			pair currency.Pair
			want float64
		}{
			{pair: currency.NewPair(currency.BTC, currency.NewCode(expiry.code)), want: 200},
			{pair: currency.NewPair(currency.BTC, currency.NewCode(expiry.code)).Lower(), want: 200},
			{pair: currency.NewPair(currency.ETH, currency.NewCode(expiry.code)).Lower(), want: 20},
			{pair: currency.NewPair(currency.BTC, currency.NewCode(expiry.date)), want: 200},
		} {
			t.Run(expiry.code+"/"+tc.pair.String(), func(t *testing.T) {
				t.Parallel()
				h := &Exchange{deliveryAliases: map[string]aliasContract{expiry.code: {expiry: currency.NewCode(expiry.date)}}}
				h.Name = t.Name()
				require.NoError(t, limits.Load([]limits.MinMaxLevel{
					{Key: key.NewExchangeAssetPair(h.Name, asset.Futures, currency.NewPair(currency.BTC, currency.NewCode(expiry.date))), MultiplierDecimal: 100},
					{Key: key.NewExchangeAssetPair(h.Name, asset.Futures, currency.NewPair(currency.ETH, currency.NewCode(expiry.date))), MultiplierDecimal: 10},
				}), "multiplier fixtures must distinguish the dated delivery contracts")
				got, err := h.inverseContractQuoteVolume(t.Context(), tc.pair, asset.Futures, 2)
				require.NoError(t, err, "delivery aliases and dated contracts must resolve their multiplier")
				assert.Equal(t, tc.want, got, "delivery quote turnover should use the matching base and dated contract's face value")
			})
		}
	}
	t.Run("zero volume without delivery metadata", func(t *testing.T) {
		t.Parallel()
		got, err := new(Exchange).inverseContractQuoteVolume(t.Context(), btccwPair, asset.Futures, 0)
		require.NoError(t, err, "inverseContractQuoteVolume must not need delivery metadata for zero volume")
		assert.Zero(t, got, "zero volume should have no quote turnover")
	})
	t.Run("delivery alias HTX does not list", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/v1/contract_contract_info", r.URL.Path, "inverseContractQuoteVolume should fetch the delivery contracts to resolve the alias")
			_, err := w.Write([]byte(`{"status":"ok","data":[{"symbol":"BTC","contract_code":"BTC261204","contract_type":"next_week","contract_status":1,"delivery_time":"1796371200000"}],"ts":1795162900000}`))
			assert.NoError(t, err, "Write should not error")
		}))
		got, err := ex.inverseContractQuoteVolume(t.Context(), btccwPair, asset.Futures, 1)
		require.ErrorIs(t, err, errInvalidContractType, "inverseContractQuoteVolume must reject an alias HTX does not list")
		assert.Zero(t, got, "an unresolved alias should have no quote turnover")
	})
	for _, tc := range []struct {
		name, body string
		want       float64
		wantErr    error
	}{
		{name: "load delivery metadata", body: `{"status":"ok","data":[{"contract_code":"BTC261225","contract_type":"quarter","contract_status":1,"contract_size":100}]}`, want: 200},
		{name: "delivery metadata request fails", body: `{"status":"error","err-msg":"unavailable"}`, wantErr: errAPIResponse},
		{name: "delivery metadata lacks requested contract", body: `{"status":"ok","data":[{"contract_code":"BTC270326","contract_type":"next_quarter","contract_status":1,"contract_size":100}]}`, wantErr: limits.ErrOrderLimitNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/api/v1/contract_contract_info", tc.body, nil)
			datedPair := currency.NewPair(currency.BTC, currency.NewCode("261225"))
			h.deliveryAliases = map[string]aliasContract{"CQ": {expiry: datedPair.Quote}}
			require.NoError(t, h.CurrencyPairs.StorePairs(asset.Futures, currency.Pairs{datedPair, currency.NewPair(currency.BTC, currency.NewCode("270326"))}, false), "dated delivery contracts must be available")
			got, err := h.inverseContractQuoteVolume(t.Context(), currency.NewPair(currency.BTC, currency.NewCode("CQ")), asset.Futures, 2)
			require.ErrorIs(t, err, tc.wantErr, "delivery metadata lookup must return the expected result")
			assert.Equal(t, tc.want, got, "loaded delivery metadata should determine quote turnover")
		})
	}
	t.Run("metadata request fails", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/swap-api/v1/swap_contract_info", `{"status":"error","err-msg":"unavailable"}`, nil)
		_, err := h.inverseContractQuoteVolume(t.Context(), btcusdPair, asset.CoinMarginedFutures, 1)
		require.ErrorIs(t, err, errAPIResponse, "metadata errors must propagate")
	})
	t.Run("metadata lacks requested pair", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/swap-api/v1/swap_contract_info", `{"status":"ok","data":[{"contract_code":"BTC-USD","contract_status":1,"contract_size":100}]}`, nil)
		_, err := h.inverseContractQuoteVolume(t.Context(), currency.NewPair(currency.ETH, currency.USD), asset.CoinMarginedFutures, 1)
		require.ErrorIs(t, err, limits.ErrOrderLimitNotFound, "missing requested contracts must preserve the lookup error")
	})

	for _, tc := range []struct {
		name                        string
		contracts, multiplier, want float64
		wantErr                     error
	}{
		{name: "BTC face value", contracts: 123, multiplier: 100, want: 12300},
		{name: "smaller face value", contracts: 123, multiplier: 10, want: 1230},
		{name: "zero volume", multiplier: 100},
		{name: "invalid multiplier", contracts: 1, wantErr: common.ErrInvalidResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := new(Exchange)
			h.Name = t.Name()
			require.NoError(t, limits.Load([]limits.MinMaxLevel{{Key: key.NewExchangeAssetPair(h.Name, asset.CoinMarginedFutures, btcusdPair), MultiplierDecimal: tc.multiplier}}), "multiplier fixture must load")
			got, err := h.inverseContractQuoteVolume(t.Context(), btcusdPair, asset.CoinMarginedFutures, tc.contracts)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "invalid multipliers must fail")
				return
			}
			require.NoError(t, err, "valid volume must convert")
			assert.Equal(t, tc.want, got, "quote turnover should use the contract face value")
		})
	}
	t.Run("load missing metadata", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/swap-api/v1/swap_contract_info", `{"status":"ok","data":[{"contract_code":"BTC-USD","contract_status":1,"contract_size":100}]}`, nil)
		got, err := h.inverseContractQuoteVolume(t.Context(), btcusdPair, asset.CoinMarginedFutures, 2)
		require.NoError(t, err, "missing multiplier must load from contract metadata")
		assert.Equal(t, 200.0, got, "loaded face value should convert contracts")
	})
}

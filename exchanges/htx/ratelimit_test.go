package htx

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

func TestRateLimits(t *testing.T) {
	t.Parallel()
	definitions := rateLimits
	assert.Contains(t, definitions, request.Unset, "spot limiter should be defined")
	assert.Contains(t, definitions, htxFuturesAuth, "delivery authenticated limiter should be defined")
	assert.Contains(t, definitions, htxFuturesUnAuth, "delivery public limiter should be defined")
	assert.Contains(t, definitions, htxSwapAuth, "swap authenticated limiter should be defined")
	assert.Contains(t, definitions, htxSwapUnAuth, "swap public limiter should be defined")
	assert.Contains(t, definitions, htxFuturesTransfer, "transfer limiter should be defined")

	testexch.AssertRateLimitDefinitions(t, definitions,
		testexch.RateLimitSpec{Name: "coin leverage switch", Endpoint: htxSwapSwitchLeverage, RequestsPerSecond: 1.0 / 3, Weight: 1, Pool: "switch-leverage"},
		testexch.RateLimitSpec{Name: "universal transfer", Endpoint: htxUniversalTransfer, RequestsPerSecond: 2.5, Weight: 1, Pool: "universal-transfer"},
		testexch.RateLimitSpec{Name: "spot", Endpoint: request.Unset, RequestsPerSecond: float64(definitions[request.Unset].Limit()), Pool: "spot"},
		testexch.RateLimitSpec{Name: "swap auth", Endpoint: htxSwapAuth, RequestsPerSecond: float64(definitions[htxSwapAuth].Limit()), Pool: "swap-auth"},
		testexch.RateLimitSpec{Name: "futures transfer", Endpoint: htxFuturesTransfer, RequestsPerSecond: float64(definitions[htxFuturesTransfer].Limit()), Pool: "futures-transfer"},
		testexch.RateLimitSpec{Name: "set asset mode", Endpoint: htxSetAssetMode, RequestsPerSecond: float64(definitions[htxSetAssetMode].Limit()), Pool: "set-asset-mode"},
	)

	t.Run("shared across instances and reinitialisation", func(t *testing.T) {
		t.Parallel()
		testexch.AssertSharedRateLimitBudgets[Exchange](t, rateLimits)
	})
}

func TestGetRateLimitID(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name          string
		endpoint      exchange.URL
		path          string
		method        string
		authenticated bool
		expected      request.EndpointLimit
	}
	for _, tc := range []testCase{
		{name: "set asset mode", endpoint: exchange.RestUSDTMargined, path: "/v5/account/asset_mode", method: http.MethodPost, authenticated: true, expected: htxSetAssetMode},
		{name: "get asset mode", endpoint: exchange.RestUSDTMargined, path: "/v5/account/asset_mode", method: http.MethodGet, authenticated: true, expected: htxSwapAuth},
		{name: "coin leverage switch", endpoint: exchange.RestFutures, path: "/swap-api/v1/swap_switch_lever_rate", method: http.MethodPost, authenticated: true, expected: htxSwapSwitchLeverage},
		{name: "dedicated coin endpoint", endpoint: exchange.RestCoinMargined, path: "/swap-api/v1/swap_switch_lever_rate", method: http.MethodPost, authenticated: true, expected: htxSwapSwitchLeverage},
		{name: "coin leverage public", endpoint: exchange.RestFutures, path: "/swap-api/v1/swap_switch_lever_rate", method: http.MethodPost, expected: htxSwapUnAuth},
		{name: "coin leverage wrong method", endpoint: exchange.RestFutures, path: "/swap-api/v1/swap_switch_lever_rate", method: http.MethodGet, authenticated: true, expected: htxSwapAuth},
		{name: "coin leverage wrong endpoint", endpoint: exchange.RestUSDTMargined, path: "/swap-api/v1/swap_switch_lever_rate", method: http.MethodPost, authenticated: true, expected: htxSwapAuth},
		{name: "universal transfer", endpoint: exchange.RestSpot, path: "/v5/account/universal_transfer", method: http.MethodPost, authenticated: true, expected: htxUniversalTransfer},
		{name: "universal transfer records", endpoint: exchange.RestSpot, path: "/v5/account/universal_transfer_records", method: http.MethodGet, authenticated: true, expected: request.Unset},
		{name: "universal transfer public", endpoint: exchange.RestSpot, path: "/v5/account/universal_transfer", method: http.MethodPost, expected: request.Unset},
		{name: "universal transfer wrong method", endpoint: exchange.RestSpot, path: "/v5/account/universal_transfer", method: http.MethodGet, authenticated: true, expected: request.Unset},
		{name: "universal transfer wrong endpoint", endpoint: exchange.RestFutures, path: "/v5/account/universal_transfer", method: http.MethodPost, authenticated: true, expected: htxFuturesTransfer},
		{name: "spot", endpoint: exchange.RestSpot, expected: request.Unset},
		{name: "delivery public", endpoint: exchange.RestFutures, path: "/api/v1/contract_info", expected: htxFuturesUnAuth},
		{name: "delivery private", endpoint: exchange.RestFutures, path: "/api/v1/contract_order", authenticated: true, expected: htxFuturesAuth},
		{name: "coin public", endpoint: exchange.RestFutures, path: "/swap-api/v1/swap_contract_info", expected: htxSwapUnAuth},
		{name: "coin private", endpoint: exchange.RestFutures, path: "/swap-api/v1/swap_order", authenticated: true, expected: htxSwapAuth},
		{name: "USDT public", endpoint: exchange.RestUSDTMargined, path: "/v5/market/open_interest", expected: htxSwapUnAuth},
		{name: "USDT private", endpoint: exchange.RestUSDTMargined, path: "/v5/trade/order", authenticated: true, expected: htxSwapAuth},
		{name: "transfer", endpoint: exchange.RestFutures, path: "/api/v1/contract_master_sub_transfer", authenticated: true, expected: htxFuturesTransfer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.expected, getRateLimitID(tc.endpoint, tc.path, tc.method, tc.authenticated), "rate-limit endpoint should match")
		})
	}
}

func TestNewRateLimits(t *testing.T) {
	t.Parallel()
	testexch.AssertIndependentRateLimitBudgets(t, newRateLimits(), newRateLimits(), rateLimits)
}

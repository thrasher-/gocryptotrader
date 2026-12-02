package htx

import (
	"context"
	"crypto/rand"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
	"github.com/thrasher-corp/gocryptotrader/types"
)

var (
	apnusdtPair  = currency.NewPair(currency.NewCode("APN"), currency.USDT)
	polyusdtPair = currency.NewPair(currency.NewCode("POLY"), currency.USDT)
	xrpusdtPair  = currency.NewPair(currency.XRP, currency.USDT)
)

// liveSpotOrderRequest returns a BTC-USDT buy limit order for the account's spot account, priced at half the latest
// price so it rests on the book without filling
func liveSpotOrderRequest(t *testing.T) *SpotOrderRequest {
	t.Helper()
	accountList, err := e.GetAccounts(t.Context())
	require.NoError(t, err, "GetAccounts must not error")
	var accountID uint64
	for i := range accountList {
		if accountList[i].Type == "spot" {
			accountID = accountList[i].ID
			break
		}
	}
	require.NotZero(t, accountID, "the account must have a spot account")
	price, err := e.GetLatestSpotPrice(t.Context(), btcusdtPair)
	require.NoError(t, err, "GetLatestSpotPrice must not error")
	// HTX takes BTC-USDT prices to two decimal places, and orders worth at least 1 USDT
	price = math.Round(price*50) / 100
	require.Positive(t, price, "the live test order must have a price")
	return &SpotOrderRequest{AccountID: accountID, Amount: 0.0001, Price: price, Source: "spot-api", Symbol: btcusdtPair, Type: SpotOrderTypeBuyLimit}
}

// placeLiveSpotOrder places liveSpotOrderRequest's order and cancels it once the test ends, whether or not the test
// cancelled it; cancelling an order already cancelled fails harmlessly
func placeLiveSpotOrder(t *testing.T) uint64 {
	t.Helper()
	orderID, err := e.SpotNewOrder(t.Context(), liveSpotOrderRequest(t))
	require.NoError(t, err, "SpotNewOrder must not error")
	require.NotZero(t, orderID, "SpotNewOrder must return the order's ID")
	t.Cleanup(func() {
		_, _ = e.CancelExistingOrder(context.WithoutCancel(t.Context()), orderID)
	})
	return orderID
}

func TestGetSignatureHost(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name    string
		in      string
		want    string
		wantErr error
	}
	for _, tt := range []testCase{
		{
			name: "spot",
			in:   "https://api.huobi.pro",
			want: "api.huobi.pro",
		},
		{
			name: "futures with path",
			in:   "https://api.hbdm.com/swap-api/v1",
			want: "api.hbdm.com",
		},
		{
			name: "custom host with port",
			in:   "https://localhost:8443",
			want: "localhost:8443",
		},
		{
			name:    "missing host",
			in:      "/v1/order/orders",
			wantErr: errInvalidEndpoint,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := getSignatureHost(tt.in)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr, "getSignatureHost must return expected error")
				return
			}
			require.NoError(t, err, "getSignatureHost must not error")
			assert.Equal(t, tt.want, got, "signature host should match")
		})
	}
}

func TestSendHTTPRequest(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name       string
		path       string
		statusCode int
		body       string
		nilResult  bool
		expected   error
		expectedID uint64
	}
	for _, tc := range []testCase{
		{name: "negative V5 code", path: "/v5/test", statusCode: http.StatusOK, body: `{"code":-1,"message":"negative failure","data":[]}`, expected: errAPIResponse},
		{name: "V3 failure", path: "/api/v3/public", statusCode: http.StatusOK, body: `{"code":403,"msg":"incorrect key","data":""}`, expected: errAPIResponse},
		{name: "V3 success", path: "/api/v3/public", statusCode: http.StatusOK, body: `{"code":200,"msg":"","data":1}`, expectedID: 1},

		{
			name:       "JSON response",
			statusCode: http.StatusOK,
			body:       `{"status":"ok","data":1}`,
			expectedID: 1,
		},
		{
			name:       "no content without result",
			statusCode: http.StatusNoContent,
			nilResult:  true,
		},
		{
			name:       "no content with result",
			statusCode: http.StatusNoContent,
			expected:   errExpectedResponseBody,
		},
		{
			name:       "unexpected response without result",
			statusCode: http.StatusOK,
			body:       `{"status":"ok"}`,
			nilResult:  true,
			expected:   errUnexpectedResponseBody,
		},
		{
			name:       "API response error",
			statusCode: http.StatusOK,
			body:       `{"status":"error","err-code":"bad-request","err-msg":"invalid request"}`,
			expected:   errAPIResponse,
		},
		{
			name:       "API error without message",
			statusCode: http.StatusOK,
			body:       `{"status":"error","err-code":"bad-request"}`,
			expected:   errAPIResponse,
		},
		{
			name:       "V5 API response error",
			path:       "/v5/public",
			statusCode: http.StatusOK,
			body:       `{"code":400,"message":"invalid request"}`,
			expected:   errAPIResponse,
		},
		{
			name:       "HTTP forbidden",
			statusCode: http.StatusForbidden,
			body:       `{"status":"error","err-msg":"forbidden"}`,
			expected:   request.ErrBadStatus,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := tc.path
			if path == "" {
				path = "/public"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, path, r.URL.Path, "request path should match")
				if tc.body != "" {
					w.Header().Set("Content-Type", "application/json")
				}
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)

			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must not error")
			require.NoError(t, h.API.Endpoints.SetRunningURL(exchange.RestSpot.String(), server.URL), "spot endpoint must be set")
			var response DataResponse[uint64]
			var result any = &response
			if tc.nilResult {
				result = nil
			}
			err := h.SendHTTPRequest(t.Context(), exchange.RestSpot, path, result)
			if tc.expected != nil {
				require.ErrorIs(t, err, tc.expected, "SendHTTPRequest must return the expected error")
				if tc.statusCode == http.StatusForbidden {
					assert.NotErrorIs(t, err, errAPIResponse, "HTTP status errors should not gain a message-derived API sentinel")
					assert.ErrorContains(t, err, "403", "HTTP status errors should retain the status code")
				}
				return
			}
			require.NoError(t, err, "SendHTTPRequest must not error")
			assert.Equal(t, tc.expectedID, response.Data, "response identifier should match")
		})
	}
}

func TestSendAuthenticatedHTTPRequest(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name         string
		statusCode   int
		body         string
		authenticate bool
		version2     bool
		nilResult    bool
		expected     []error
		expectedID   uint64
	}
	for _, tc := range []testCase{
		{
			name:       "authentication required",
			statusCode: http.StatusOK,
			expected:   []error{exchange.ErrAuthenticationSupportNotEnabled},
		},
		{
			name:         "JSON response",
			statusCode:   http.StatusOK,
			body:         `{"status":"ok","data":1}`,
			authenticate: true,
			expectedID:   1,
		},
		{
			name:         "no content without result",
			statusCode:   http.StatusNoContent,
			authenticate: true,
			nilResult:    true,
		},
		{
			name:         "no content with result",
			statusCode:   http.StatusNoContent,
			authenticate: true,
			expected:     []error{errExpectedResponseBody, request.ErrAuthRequestFailed},
		},
		{
			name:         "unexpected response without result",
			statusCode:   http.StatusOK,
			body:         `{"status":"ok"}`,
			authenticate: true,
			nilResult:    true,
			expected:     []error{errUnexpectedResponseBody, request.ErrAuthRequestFailed},
		},
		{
			name:         "API error without result",
			statusCode:   http.StatusOK,
			body:         `{"status":"error","err-code":"bad-request","err-msg":"invalid request"}`,
			authenticate: true,
			nilResult:    true,
			expected:     []error{request.ErrAuthRequestFailed},
		},
		{
			name:         "API error without message",
			statusCode:   http.StatusOK,
			body:         `{"status":"error","err-code":"bad-request"}`,
			authenticate: true,
			expected:     []error{request.ErrAuthRequestFailed},
		},
		{
			name:         "V2 API error without message",
			statusCode:   http.StatusOK,
			body:         `{"code":400}`,
			authenticate: true,
			version2:     true,
			expected:     []error{request.ErrAuthRequestFailed},
		},
		{
			name:         "HTTP forbidden",
			statusCode:   http.StatusForbidden,
			body:         `{"status":"error","err-msg":"forbidden"}`,
			authenticate: true,
			expected:     []error{request.ErrBadStatus, request.ErrAuthRequestFailed},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := "/v1/private"
				if tc.version2 {
					path = "/v2/private"
				}
				assert.Equal(t, path, r.URL.Path, "request path should match")
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"), "request content type should match")
				if tc.body != "" {
					w.Header().Set("Content-Type", "application/json")
				}
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)

			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must not error")
			if tc.authenticate {
				h.API.AuthenticatedSupport = true
				h.SetCredentials(&accounts.Credentials{Key: "key", Secret: "secret"})
			}
			require.NoError(t, h.API.Endpoints.SetRunningURL(exchange.RestSpot.String(), server.URL), "spot endpoint must be set")
			var response DataResponse[uint64]
			var result any = &response
			if tc.nilResult {
				result = nil
			}
			err := h.SendAuthenticatedHTTPRequest(t.Context(), exchange.RestSpot, http.MethodPost, "/private", nil, nil, result, tc.version2)
			for _, expected := range tc.expected {
				assert.ErrorIs(t, err, expected, "SendAuthenticatedHTTPRequest should return the expected error")
			}
			if len(tc.expected) != 0 {
				require.Error(t, err, "SendAuthenticatedHTTPRequest must return an error")
				return
			}
			require.NoError(t, err, "SendAuthenticatedHTTPRequest must not error")
			assert.Equal(t, tc.expectedID, response.Data, "response identifier should match")
		})
	}
}

func TestUnmarshalResponse(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name      string
		response  string
		nilResult bool
		expected  error
		malformed bool
	}
	for _, tc := range []testCase{
		{name: "empty response without result", nilResult: true},
		{name: "whitespace response without result", response: " \n\t", nilResult: true},
		{name: "empty response with result", expected: errExpectedResponseBody},
		{name: "unexpected response without result", response: `{}`, nilResult: true, expected: errUnexpectedResponseBody},
		{name: "malformed response", response: `{`, malformed: true},
		{name: "empty data", response: `{"code":200,"msg":"","data":"","ts":1604312615051}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			response := new(DataResponse[types.Number])
			var result any = response
			if tc.nilResult {
				result = nil
			}
			err := unmarshalResponse([]byte(tc.response), result)
			if tc.expected != nil {
				require.ErrorIs(t, err, tc.expected, "unmarshalResponse must return the expected error")
				return
			}
			if tc.malformed {
				require.Error(t, err, "unmarshalResponse must return malformed JSON errors")
				return
			}
			require.NoError(t, err, "unmarshalResponse must not error")
			if result != nil {
				assert.Zero(t, response.Data, "empty data should produce an empty result")
			}
		})
	}
}

func TestGetSymbols(t *testing.T) {
	t.Parallel()
	result, err := e.GetSymbols(t.Context())
	require.NoError(t, err, "GetSymbols must not error")
	if mockTests {
		exp := []SymbolResponse{
			{
				BaseCurrency:                    currency.NewCode("bsv"),
				QuoteCurrency:                   currency.NewCode("usdt"),
				PricePrecision:                  4,
				AmountPrecision:                 4,
				SymbolPartition:                 "main",
				Symbol:                          "bsvusdt",
				State:                           "online",
				ValuePrecision:                  8,
				MinimumOrderAmount:              0.001,
				MaximumOrderAmount:              10000,
				MinimumOrderValue:               1,
				LimitOrderMinimumOrderAmount:    0.001,
				LimitOrderMaximumOrderAmount:    10000,
				LimitOrderMaximumBuyAmount:      10000,
				LimitOrderMaximumSellAmount:     10000,
				BuyLimitMustLessThan:            1.1,
				SellLimitMustGreaterThan:        0.9,
				SellMarketMinimumOrderAmount:    0.001,
				SellMarketMaximumOrderAmount:    7063,
				BuyMarketMaximumOrderValue:      100000,
				MarketSellOrderRateMustLessThan: 0.1,
				MarketBuyOrderRateMustLessThan:  0.1,
				LeverageRatio:                   5,
				SuperMarginLeverageRatio:        3,
				APITrading:                      "enabled",
				Tags:                            "activities",
			},
			{
				BaseCurrency:                    currency.NewCode("lbl"),
				QuoteCurrency:                   currency.NewCode("usdt"),
				PricePrecision:                  6,
				AmountPrecision:                 4,
				SymbolPartition:                 "main",
				Symbol:                          "lblusdt",
				State:                           "offline",
				ValuePrecision:                  8,
				MinimumOrderAmount:              0.1,
				MaximumOrderAmount:              87950747,
				MinimumOrderValue:               1,
				LimitOrderMinimumOrderAmount:    0.1,
				LimitOrderMaximumOrderAmount:    87950747,
				LimitOrderMaximumBuyAmount:      87950747,
				LimitOrderMaximumSellAmount:     87950747,
				BuyLimitMustLessThan:            1.1,
				SellLimitMustGreaterThan:        0.9,
				SellMarketMinimumOrderAmount:    0.1,
				SellMarketMaximumOrderAmount:    8795074,
				BuyMarketMaximumOrderValue:      100000,
				MarketSellOrderRateMustLessThan: 0.1,
				MarketBuyOrderRateMustLessThan:  0.1,
				APITrading:                      "enabled",
			},
			{
				BaseCurrency:                    currency.NewCode("crv"),
				QuoteCurrency:                   currency.NewCode("eth"),
				PricePrecision:                  6,
				AmountPrecision:                 4,
				SymbolPartition:                 "main",
				Symbol:                          "crveth",
				State:                           "offline",
				ValuePrecision:                  8,
				MinimumOrderAmount:              0.01,
				MaximumOrderAmount:              2100000,
				MinimumOrderValue:               0.001,
				LimitOrderMinimumOrderAmount:    0.01,
				LimitOrderMaximumOrderAmount:    2100000,
				LimitOrderMaximumBuyAmount:      2100000,
				LimitOrderMaximumSellAmount:     2100000,
				BuyLimitMustLessThan:            1.1,
				SellLimitMustGreaterThan:        0.9,
				SellMarketMinimumOrderAmount:    0.01,
				SellMarketMaximumOrderAmount:    210000,
				BuyMarketMaximumOrderValue:      250,
				MarketSellOrderRateMustLessThan: 0.1,
				MarketBuyOrderRateMustLessThan:  0.1,
				APITrading:                      "enabled",
			},
			{
				BaseCurrency:                    currency.NewCode("efi"),
				QuoteCurrency:                   currency.NewCode("usdt"),
				PricePrecision:                  4,
				AmountPrecision:                 4,
				SymbolPartition:                 "main",
				Symbol:                          "efiusdt",
				State:                           "offline",
				ValuePrecision:                  8,
				MinimumOrderAmount:              0.01,
				MaximumOrderAmount:              1250156,
				MinimumOrderValue:               1,
				LimitOrderMinimumOrderAmount:    0.01,
				LimitOrderMaximumOrderAmount:    1250156,
				LimitOrderMaximumBuyAmount:      1250156,
				LimitOrderMaximumSellAmount:     1250156,
				BuyLimitMustLessThan:            1.1,
				SellLimitMustGreaterThan:        0.9,
				SellMarketMinimumOrderAmount:    0.01,
				SellMarketMaximumOrderAmount:    125015,
				BuyMarketMaximumOrderValue:      100000,
				MarketSellOrderRateMustLessThan: 0.1,
				MarketBuyOrderRateMustLessThan:  0.1,
				APITrading:                      "enabled",
			},
			{
				BaseCurrency:                    currency.NewCode("cbk"),
				QuoteCurrency:                   currency.NewCode("usdt"),
				PricePrecision:                  4,
				AmountPrecision:                 4,
				SymbolPartition:                 "main",
				Symbol:                          "cbkusdt",
				State:                           "online",
				ValuePrecision:                  8,
				MinimumOrderAmount:              0.1,
				MaximumOrderAmount:              1152737,
				MinimumOrderValue:               1,
				LimitOrderMinimumOrderAmount:    0.1,
				LimitOrderMaximumOrderAmount:    1152737,
				LimitOrderMaximumBuyAmount:      1152737,
				LimitOrderMaximumSellAmount:     1152737,
				BuyLimitMustLessThan:            1.1,
				SellLimitMustGreaterThan:        0.9,
				SellMarketMinimumOrderAmount:    0.1,
				SellMarketMaximumOrderAmount:    645306,
				BuyMarketMaximumOrderValue:      100000,
				MarketSellOrderRateMustLessThan: 0.1,
				MarketBuyOrderRateMustLessThan:  0.1,
				APITrading:                      "enabled",
			},
		}
		assert.Equal(t, exp, result, "GetSymbols should decode the symbols")
		return
	}
	require.NotEmpty(t, result, "GetSymbols must return symbols")
	assert.False(t, result[0].BaseCurrency.IsEmpty(), "GetSymbols should return each symbol's base currency")
	assert.False(t, result[0].QuoteCurrency.IsEmpty(), "GetSymbols should return each symbol's quote currency")
}

func TestGetCurrencies(t *testing.T) {
	t.Parallel()
	result, err := e.GetCurrencies(t.Context())
	require.NoError(t, err, "GetCurrencies must not error")
	if mockTests {
		exp := []currency.Code{
			currency.NewCode("usdt"),
			currency.NewCode("btc"),
			currency.NewCode("bch"),
			currency.NewCode("eth"),
			currency.NewCode("xrp"),
		}
		assert.Equal(t, exp, result, "GetCurrencies should decode the currencies")
		return
	}
	assert.True(t, slices.ContainsFunc(result, currency.USDT.Equal), "GetCurrencies should list USDT")
}

func TestGetCurrenciesIncludingChains(t *testing.T) {
	t.Parallel()
	t.Run("currency", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetCurrenciesIncludingChains(t.Context(), currency.USDT)
		require.NoError(t, err, "GetCurrenciesIncludingChains must not error")
		if mockTests {
			exp := []CurrencyChainsResponse{
				{
					Currency:         currency.NewCode("usdt"),
					AssetType:        1,
					InstrumentStatus: "normal",
					Chains: []*CurrencyChain{
						{
							Chain:                     "aptusdt",
							DisplayName:               "APT",
							FullName:                  "Aptos",
							BaseChain:                 "APTOS",
							BaseChainProtocol:         "APTCOINSTORE",
							ContractAddress:           "0x357b0b74bc833e95a115ad22604854d6b0fca151cecd94111770e5d6ffc9dc2b",
							NumberOfConfirmations:     1,
							NumberOfFastConfirmations: 1,
							DepositStatus:             "allowed",
							MinimumDepositAmount:      types.Number(1),
							WithdrawStatus:            "allowed",
							MinimumWithdrawAmount:     types.Number(10),
							WithdrawPrecision:         6,
							MaximumWithdrawAmount:     types.Number(1000000000000000000),
							WithdrawQuotaPerDay:       types.Number(1000000000000000000),
							WithdrawFeeType:           "fixed",
							TransactFeeWithdraw:       types.Number(0.1),
						},
						{
							Chain:                     "arc20usdt",
							DisplayName:               "ARBITRUM",
							FullName:                  "Arbitrum One",
							BaseChain:                 "ARB",
							BaseChainProtocol:         "ARC20",
							ContractAddress:           "0xFd086bC7CD5C481DCC9C85ebE478A1C0b69FCbb9",
							NumberOfConfirmations:     150,
							NumberOfFastConfirmations: 80,
							DepositStatus:             "allowed",
							MinimumDepositAmount:      types.Number(1),
							WithdrawStatus:            "prohibited",
							MinimumWithdrawAmount:     types.Number(1),
							WithdrawPrecision:         6,
							MaximumWithdrawAmount:     types.Number(1000000000000000000),
							WithdrawQuotaPerDay:       types.Number(1000000000000000000),
							WithdrawFeeType:           "fixed",
							TransactFeeWithdraw:       types.Number(0.1),
						},
						{
							Chain:                     "bep20usdt",
							DisplayName:               "BEP20",
							FullName:                  "BNB Smart Chain",
							BaseChain:                 "BSC",
							BaseChainProtocol:         "bep20",
							ContractAddress:           "55d398326f99059ff775485246999027b3197955",
							NumberOfConfirmations:     15,
							NumberOfFastConfirmations: 15,
							DepositStatus:             "allowed",
							MinimumDepositAmount:      types.Number(1),
							WithdrawStatus:            "allowed",
							MinimumWithdrawAmount:     types.Number(1),
							WithdrawPrecision:         8,
							MaximumWithdrawAmount:     types.Number(1000000000000000000),
							WithdrawQuotaPerDay:       types.Number(1000000000000000000),
							WithdrawFeeType:           "fixed",
							TransactFeeWithdraw:       types.Number(0.01),
						},
						{
							Chain:                     "btt2usdt",
							DisplayName:               "BTT",
							FullName:                  "BTT",
							BaseChain:                 "BTT",
							BaseChainProtocol:         "BTTRC20",
							ContractAddress:           "0xdB28719F7f938507dBfe4f0eAe55668903D34a15",
							NumberOfConfirmations:     64,
							NumberOfFastConfirmations: 64,
							DepositStatus:             "allowed",
							MinimumDepositAmount:      types.Number(1),
							WithdrawStatus:            "prohibited",
							MinimumWithdrawAmount:     types.Number(1),
							WithdrawPrecision:         6,
							MaximumWithdrawAmount:     types.Number(1000000000000000000),
							WithdrawQuotaPerDay:       types.Number(1000000000000000000),
							WithdrawFeeType:           "fixed",
							TransactFeeWithdraw:       types.Number(0.001),
						},
						{
							Chain:                     "cchainusdt",
							DisplayName:               "AVAXCCHAIN",
							BaseChain:                 "AVAXCCHAIN",
							BaseChainProtocol:         "CCHAINERC20",
							ContractAddress:           "0x9702230a8ea53601f5cd2dc00fdbc13d4df4a8c7",
							NumberOfConfirmations:     30,
							NumberOfFastConfirmations: 30,
							DepositStatus:             "allowed",
							MinimumDepositAmount:      types.Number(1),
							WithdrawStatus:            "allowed",
							MinimumWithdrawAmount:     types.Number(1),
							WithdrawPrecision:         6,
							MaximumWithdrawAmount:     types.Number(1000000000000000000),
							WithdrawQuotaPerDay:       types.Number(1000000000000000000),
							WithdrawFeeType:           "fixed",
							TransactFeeWithdraw:       types.Number(0.04),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetCurrenciesIncludingChains should decode the currency's chains")
			return
		}
		require.Len(t, result, 1, "GetCurrenciesIncludingChains must return the requested currency only")
		assert.True(t, result[0].Currency.Equal(currency.USDT), "GetCurrenciesIncludingChains should return the requested currency")
		assert.NotEmpty(t, result[0].Chains, "GetCurrenciesIncludingChains should return the currency's chains")
	})
	t.Run("API failure", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"status":"error","err-msg":"invalid currency"}`))
			assert.NoError(t, err, "Write should not error")
		}))
		result, err := ex.GetCurrenciesIncludingChains(t.Context(), currency.USDT)
		require.ErrorIs(t, err, errAPIResponse, "GetCurrenciesIncludingChains must return the API failure")
		assert.Nil(t, result, "GetCurrenciesIncludingChains should return no currencies with the API failure")
	})
}

func TestGetCurrentServerTime(t *testing.T) {
	t.Parallel()
	result, err := e.GetCurrentServerTime(t.Context())
	require.NoError(t, err, "GetCurrentServerTime must not error")
	if mockTests {
		exp := time.UnixMilli(1795406983564)
		assert.Equal(t, exp, result, "GetCurrentServerTime should decode the server time")
		return
	}
	assert.WithinDuration(t, time.Now(), result, time.Hour, "GetCurrentServerTime should return the current time")
}

func TestGetSpotKline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *KlinesRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no symbol", req: &KlinesRequest{Period: "1min"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no period", req: &KlinesRequest{Symbol: btcusdtPair}, err: errPeriodUnset},
		{name: "size above the maximum", req: &KlinesRequest{Symbol: btcusdtPair, Period: "1min", Size: 2001}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSpotKline(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSpotKline must reject an invalid request")
		})
	}
	t.Run("candles", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSpotKline(t.Context(), &KlinesRequest{Symbol: btcusdtPair, Period: "1min"})
		require.NoError(t, err, "GetSpotKline must not error")
		if mockTests {
			exp := []KlineResponse{
				{
					IDTimestamp: types.Time(time.Unix(1795406940, 0)),
					Open:        61266.34,
					Close:       61266.34,
					Low:         61266.34,
					High:        61266.34,
					Amount:      0.000017138285068114,
					Volume:      1.0499999999999954,
					Count:       1,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406880, 0)),
					Open:        61247,
					Close:       61247,
					Low:         61247,
					High:        61247,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406820, 0)),
					Open:        61214,
					Close:       61247,
					Low:         61214,
					High:        61274.61,
					Amount:      0.7400521442286812,
					Volume:      45313.61029207,
					Count:       23,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406760, 0)),
					Open:        61239,
					Close:       61228,
					Low:         61228,
					High:        61256.49,
					Amount:      0.731907322131576,
					Volume:      44815.78136007,
					Count:       20,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406700, 0)),
					Open:        61274.99,
					Close:       61267,
					Low:         61267,
					High:        61274.99,
					Amount:      14.023590138097648,
					Volume:      859289.09934853,
					Count:       9,
				},
			}
			assert.Equal(t, exp, result, "GetSpotKline should decode the candles")
			return
		}
		require.NotEmpty(t, result, "GetSpotKline must return candles")
		assert.True(t, result[0].IDTimestamp.Time().After(result[len(result)-1].IDTimestamp.Time()), "GetSpotKline should return the newest candle first")
	})
}

func TestGetMarketDetailMerged(t *testing.T) {
	t.Parallel()
	t.Run("no symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetMarketDetailMerged(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetMarketDetailMerged must require a symbol")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetMarketDetailMerged(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetMarketDetailMerged must not error")
		require.NotNil(t, result, "GetMarketDetailMerged must return the symbol's ticker")
		if mockTests {
			exp := &MarketDetailMergedResponse{
				Timestamp: types.Time(time.UnixMilli(1795406985853)),
				Tick: AggregatedTicker{
					ID:      391572127145,
					Version: 391572127145,
					Open:    59483.28,
					Close:   61266.34,
					Low:     58797.46,
					High:    61956.21,
					Amount:  2337.105055418355,
					Volume:  141302356.9204576,
					Count:   21352,
					Bid: []float64{
						61289.45,
						0.121023,
					},
					Ask: []float64{
						61289.46,
						0.028642,
					},
				},
			}
			assert.Equal(t, exp, result, "GetMarketDetailMerged should decode the symbol's ticker")
			return
		}
		assert.False(t, result.Timestamp.Time().IsZero(), "GetMarketDetailMerged should return the reply's time")
		assert.Len(t, result.Tick.Bid, 2, "GetMarketDetailMerged should return the best bid's price and size")
		assert.Len(t, result.Tick.Ask, 2, "GetMarketDetailMerged should return the best ask's price and size")
	})
}

func TestGetTickers(t *testing.T) {
	t.Parallel()
	result, err := e.GetTickers(t.Context())
	require.NoError(t, err, "GetTickers must not error")
	require.NotNil(t, result, "GetTickers must return the tickers")
	if mockTests {
		exp := &TickersResponse{
			Tickers: []Ticker{
				{
					Symbol:  "zigusdt",
					Open:    0.037,
					High:    0.037,
					Low:     0.037,
					Close:   0.037,
					Bid:     0.019249,
					BidSize: 107.8234,
					Ask:     0.069249,
					AskSize: 502,
				},
				{
					Symbol:  "sophusdt",
					Open:    0.00225,
					High:    0.00225,
					Low:     0.00225,
					Close:   0.00225,
					Bid:     0.001,
					BidSize: 1000,
					Ask:     0.00203,
					AskSize: 32132.2673,
				},
				{
					Symbol:  "funusdt",
					Open:    0.00216,
					High:    0.002418,
					Low:     0.002115,
					Close:   0.002115,
					Amount:  928596474.6038905,
					Volume:  1977627.703382233,
					Count:   34320,
					Bid:     0.002101,
					BidSize: 93617.2812,
					Ask:     0.00213,
					AskSize: 299754.735,
				},
				{
					Symbol:  "kernelusdt",
					Open:    0.041,
					High:    0.0449,
					Low:     0.041,
					Close:   0.0449,
					Amount:  105178.9987,
					Volume:  4645.81039983,
					Count:   92,
					Bid:     0.044,
					BidSize: 6514.7826,
					Ask:     0.045,
					AskSize: 118.7,
				},
				{
					Symbol:  "kctusdt",
					Open:    0.0003879,
					High:    0.000401,
					Low:     0.0003868,
					Close:   0.0003965,
					Amount:  75827583.6183,
					Volume:  30504.8469529732,
					Count:   1675,
					Bid:     0.0003649,
					BidSize: 433600.8329,
					Ask:     0.0004086,
					AskSize: 60225.8336,
				},
			},
			Timestamp: types.Time(time.UnixMilli(1795406984276)),
		}
		assert.Equal(t, exp, result, "GetTickers should decode the tickers")
		return
	}
	assert.NotEmpty(t, result.Tickers, "GetTickers should return tickers")
	assert.False(t, result.Timestamp.Time().IsZero(), "GetTickers should return the reply's time")
}

func TestGetDepth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *OrderBookRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no symbol", req: &OrderBookRequest{Type: OrderBookDepthTypeStep1}, err: currency.ErrCurrencyPairEmpty},
		{name: "no depth type", req: &OrderBookRequest{Symbol: btcusdtPair}, err: errDepthTypeUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetDepth(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetDepth must reject an invalid request")
		})
	}
	t.Run("order book", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetDepth(t.Context(), &OrderBookRequest{Symbol: btcusdtPair, Type: OrderBookDepthTypeStep1})
		require.NoError(t, err, "GetDepth must not error")
		require.NotNil(t, result, "GetDepth must return the order book")
		if mockTests {
			exp := &OrderBookResponse{
				Version:   195801219998,
				Timestamp: types.Time(time.UnixMilli(1795406987005)),
				Bids: [][2]float64{
					{
						61289.4,
						0.121023,
					},
					{
						61287.8,
						0.000131,
					},
					{
						61283.8,
						0.080701,
					},
					{
						61280.1,
						0.081725,
					},
					{
						61279.5,
						0.10479,
					},
				},
				Asks: [][2]float64{
					{
						61290.7,
						0.074383,
					},
					{
						61292,
						0.104514,
					},
					{
						61293,
						0.00072,
					},
					{
						61294,
						0.000131,
					},
					{
						61295,
						0.00072,
					},
				},
			}
			assert.Equal(t, exp, result, "GetDepth should decode the order book")
			return
		}
		require.NotEmpty(t, result.Bids, "GetDepth must return bids")
		require.NotEmpty(t, result.Asks, "GetDepth must return asks")
		assert.Less(t, result.Bids[0][0], result.Asks[0][0], "GetDepth should return a best bid below the best ask")
	})
}

func TestGetTrades(t *testing.T) {
	t.Parallel()
	t.Run("no symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetTrades(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetTrades must require a symbol")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTrades(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetTrades must not error")
		require.NotNil(t, result, "GetTrades must return the latest trades")
		if mockTests {
			exp := &TradesResponse{
				ID:        195801205873,
				Timestamp: types.Time(time.UnixMilli(1795406943836)),
				Trades: []Trade{
					{
						TradeID:   103670589394,
						Price:     61266.34,
						Amount:    0.000017138285068114,
						Direction: "buy",
						Timestamp: types.Time(time.UnixMilli(1795406943836)),
					},
				},
			}
			assert.Equal(t, exp, result, "GetTrades should decode the latest trades")
			return
		}
		require.NotEmpty(t, result.Trades, "GetTrades must return a trade")
		assert.Positive(t, result.Trades[0].Price, "GetTrades should return the trade's price")
	})
}

func TestGetTradeHistory(t *testing.T) {
	t.Parallel()
	t.Run("no symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetTradeHistory(t.Context(), currency.EMPTYPAIR, 50)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetTradeHistory must require a symbol")
	})
	t.Run("size above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetTradeHistory(t.Context(), btcusdtPair, 2001)
		require.ErrorIs(t, err, errLimitAboveMaximum, "GetTradeHistory must reject a size above 2000")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTradeHistory(t.Context(), btcusdtPair, 50)
		require.NoError(t, err, "GetTradeHistory must not error")
		if mockTests {
			exp := []TradesResponse{
				{
					ID:        195801205873,
					Timestamp: types.Time(time.UnixMilli(1795406943836)),
					Trades: []Trade{
						{
							TradeID:   103670589394,
							Price:     61266.34,
							Amount:    0.000017138285068114,
							Direction: "buy",
							Timestamp: types.Time(time.UnixMilli(1795406943836)),
						},
					},
				},
				{
					ID:        195801174751,
					Timestamp: types.Time(time.UnixMilli(1795406857633)),
					Trades: []Trade{
						{
							TradeID:   103670589393,
							Price:     61247,
							Amount:    0.009967,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406857633)),
						},
					},
				},
				{
					ID:        195801174749,
					Timestamp: types.Time(time.UnixMilli(1795406857633)),
					Trades: []Trade{
						{
							TradeID:   103670589392,
							Price:     61246,
							Amount:    0.0026,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406857633)),
						},
						{
							TradeID:   103670589391,
							Price:     61247,
							Amount:    0.000131,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406857633)),
						},
						{
							TradeID:   103670589390,
							Price:     61247,
							Amount:    0.0004,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406857633)),
						},
					},
				},
				{
					ID:        195801174260,
					Timestamp: types.Time(time.UnixMilli(1795406856598)),
					Trades: []Trade{
						{
							TradeID:   103670589389,
							Price:     61247.83,
							Amount:    0.000025,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406856598)),
						},
					},
				},
				{
					ID:        195801174257,
					Timestamp: types.Time(time.UnixMilli(1795406856597)),
					Trades: []Trade{
						{
							TradeID:   103670589388,
							Price:     61247.83,
							Amount:    0.000025,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795406856597)),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetTradeHistory should decode the trades")
			return
		}
		require.NotEmpty(t, result, "GetTradeHistory must return trades")
		assert.NotEmpty(t, result[0].Trades, "GetTradeHistory should return each match's trades")
	})
}

func TestGetLatestSpotPrice(t *testing.T) {
	t.Parallel()
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLatestSpotPrice(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetLatestSpotPrice must not error")
		if mockTests {
			exp := 61266.34
			assert.Equal(t, exp, result, "GetLatestSpotPrice should return the latest trade's price")
			return
		}
		assert.Positive(t, result, "GetLatestSpotPrice should return a price")
	})
	for _, tc := range []struct {
		name, reply string
	}{
		{name: "no matches", reply: `{"status":"ok","data":[]}`},
		{name: "a match without trades", reply: `{"status":"ok","data":[{"id":1,"ts":1795405607978,"data":[]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			_, err := ex.GetLatestSpotPrice(t.Context(), btcusdtPair)
			require.ErrorIs(t, err, errEmptyResult, "GetLatestSpotPrice must report a reply without a trade")
		})
	}
}

func TestGet24HourMarketSummary(t *testing.T) {
	t.Parallel()
	t.Run("no symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.Get24HourMarketSummary(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "Get24HourMarketSummary must require a symbol")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.Get24HourMarketSummary(t.Context(), btcusdtPair)
		require.NoError(t, err, "Get24HourMarketSummary must not error")
		require.NotNil(t, result, "Get24HourMarketSummary must return the symbol's summary")
		if mockTests {
			exp := &MarketSummary24HourResponse{
				ID:      391572127145,
				Version: 391572127145,
				Open:    59483.28,
				Close:   61266.34,
				Low:     58797.46,
				High:    61956.21,
				Amount:  2337.105055418355,
				Volume:  141302356.9204576,
				Count:   21352,
			}
			assert.Equal(t, exp, result, "Get24HourMarketSummary should decode the symbol's summary")
			return
		}
		assert.Positive(t, result.Close, "Get24HourMarketSummary should return the latest price")
	})
}

func TestGetAccounts(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetAccounts(t.Context())
	require.NoError(t, err, "GetAccounts must not error")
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
		assert.Equal(t, exp, result, "GetAccounts should decode the accounts")
		return
	}
	for i := range result {
		assert.NotZero(t, result[i].ID, "GetAccounts should return each account's ID")
	}
}

func TestGetAccountBalance(t *testing.T) {
	t.Parallel()
	t.Run("no account ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetAccountBalance(t.Context(), 0)
		require.ErrorIs(t, err, errAccountIDUnset, "GetAccountBalance must require an account ID")
	})
	t.Run("no credentials", func(t *testing.T) {
		t.Parallel()
		ex := new(Exchange)
		require.NoError(t, testexch.Setup(ex), "Setup must not error")
		ex.API.AuthenticatedSupport = true
		_, err := ex.GetAccountBalance(t.Context(), 1)
		require.ErrorIs(t, err, exchange.ErrCredentialsAreEmpty, "GetAccountBalance must require credentials")
	})
	t.Run("account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetAccountBalance(t.Context(), 1000001)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetAccountBalance must report HTX's rejection of an account the user does not hold")
			return
		}
		require.NoError(t, err, "GetAccountBalance must not error")
		exp := &AccountBalanceResponse{
			ID:    1000001,
			Type:  "spot",
			State: "working",
			Balances: []AccountBalance{
				{
					Currency:       currency.NewCode("usdt"),
					Type:           "trade",
					Balance:        types.Number(91.8500437976765),
					SequenceNumber: types.Number(477),
				},
				{
					Currency:       currency.NewCode("usdt"),
					Type:           "frozen",
					Balance:        types.Number(5.16),
					SequenceNumber: types.Number(477),
				},
				{
					Currency:       currency.NewCode("poly"),
					Type:           "trade",
					Balance:        types.Number(147.92899408284023),
					SequenceNumber: types.Number(2),
				},
			},
		}
		assert.Equal(t, exp, result, "GetAccountBalance should decode the account's balances")
	})
}

func TestSpotNewOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SpotOrderRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no account ID", req: &SpotOrderRequest{Symbol: ethusdtPair, Type: SpotOrderTypeBuyLimit, Amount: 1, Price: 1}, err: errAccountIDUnset},
		{name: "no symbol", req: &SpotOrderRequest{AccountID: 1, Type: SpotOrderTypeBuyLimit, Amount: 1, Price: 1}, err: currency.ErrCurrencyPairEmpty},
		{name: "no type", req: &SpotOrderRequest{AccountID: 1, Symbol: ethusdtPair, Amount: 1, Price: 1}, err: order.ErrTypeIsInvalid},
		{name: "no amount", req: &SpotOrderRequest{AccountID: 1, Symbol: ethusdtPair, Type: SpotOrderTypeBuyLimit, Price: 1}, err: order.ErrAmountIsInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.SpotNewOrder(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "SpotNewOrder must reject an invalid request")
		})
	}
	t.Run("limit order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assert.NotZero(t, placeLiveSpotOrder(t), "SpotNewOrder should return the order's ID")
			return
		}
		result, err := e.SpotNewOrder(t.Context(), &SpotOrderRequest{AccountID: 100009, Amount: 10.1, Price: 100.1, Source: "spot-api", Symbol: ethusdtPair, Type: SpotOrderTypeBuyLimit, ClientOrderID: "a0001"})
		require.NoError(t, err, "SpotNewOrder must not error")
		assert.Equal(t, uint64(356501383558845), result, "SpotNewOrder should return the order's ID")
	})
}

func TestCancelExistingOrder(t *testing.T) {
	t.Parallel()
	t.Run("no order ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelExistingOrder(t.Context(), 0)
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "CancelExistingOrder must require an order ID")
	})
	t.Run("order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		orderID := uint64(356501495694025)
		if !mockTests {
			orderID = placeLiveSpotOrder(t)
		}
		result, err := e.CancelExistingOrder(t.Context(), orderID)
		require.NoError(t, err, "CancelExistingOrder must not error")
		assert.Equal(t, orderID, result, "CancelExistingOrder should return the cancelled order's ID")
	})
}

func TestGetOpenOrders(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetOpenOrders(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "GetOpenOrders must reject a nil request")
	})
	t.Run("size above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetOpenOrders(t.Context(), &OpenOrdersRequest{Symbol: btcusdtPair, Size: 501})
		require.ErrorIs(t, err, errLimitAboveMaximum, "GetOpenOrders must reject a size above 500")
	})
	t.Run("orders", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &OpenOrdersRequest{Symbol: apnusdtPair, AccountID: "13496526", Side: "sell", Size: 10}
		if !mockTests {
			req = &OpenOrdersRequest{Symbol: btcusdtPair, Size: 10}
		}
		result, err := e.GetOpenOrders(t.Context(), req)
		require.NoError(t, err, "GetOpenOrders must not error")
		if mockTests {
			exp := []OrderResponse{
				{
					ID:        357630527817871,
					Symbol:    "apnusdt",
					AccountID: 13496526,
					Amount:    types.Number(572.33),
					Price:     types.Number(1.55555),
					CreatedAt: types.Time(time.UnixMilli(1630633835224)),
					Type:      "sell-limit",
					Source:    "web",
					State:     "submitted",
				},
			}
			assert.Equal(t, exp, result, "GetOpenOrders should decode the open orders")
			return
		}
		for i := range result {
			assert.Equal(t, "btcusdt", result[i].Symbol, "GetOpenOrders should return orders for the requested symbol")
		}
	})
}

func TestCancelOpenOrdersBatch(t *testing.T) {
	t.Parallel()
	t.Run("no symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelOpenOrdersBatch(t.Context(), "178211", currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "CancelOpenOrdersBatch must require a symbol")
	})
	t.Run("orders left open", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			// A live cancellation would cancel every open BTC-USDT order the account holds, so it names an account HTX rejects
			_, err := e.CancelOpenOrdersBatch(t.Context(), "9223372036854775807", btcusdtPair)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "CancelOpenOrdersBatch must report HTX's rejection of an account the user does not hold")
			return
		}
		result, err := e.CancelOpenOrdersBatch(t.Context(), "178211", btcusdtPair)
		require.NoError(t, err, "CancelOpenOrdersBatch must not error with orders left for another request")
		exp := &CancelOpenOrdersBatchResponse{
			SuccessCount: 2,
			NextID:       5454600,
		}
		assert.Equal(t, exp, result, "CancelOpenOrdersBatch should return the cancellation counts and the next open order")
	})
}

func TestValidateCancelOpenOrdersBatchResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		result *CancelOpenOrdersBatchResponse
		err    error
	}{
		{name: "nil response", err: common.ErrNilPointer},
		{name: "every order cancelled", result: &CancelOpenOrdersBatchResponse{SuccessCount: 2, NextID: -1}},
		{name: "failed orders", result: &CancelOpenOrdersBatchResponse{FailedCount: 2, NextID: -1}, err: errOrderCancellationFailed},
		{name: "more open orders", result: &CancelOpenOrdersBatchResponse{SuccessCount: 100, NextID: 5454600}},
		{name: "failed orders with more open", result: &CancelOpenOrdersBatchResponse{SuccessCount: 98, FailedCount: 2, NextID: 5454600}, err: errOrderCancellationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCancelOpenOrdersBatchResponse(tc.result)
			if tc.err == nil {
				assert.NoError(t, err, "validateCancelOpenOrdersBatchResponse should accept a cancellation without failures")
				return
			}
			assert.ErrorIs(t, err, tc.err, "validateCancelOpenOrdersBatchResponse should return the expected error")
		})
	}
}

func TestCancelOrderBatch(t *testing.T) {
	t.Parallel()
	orderIDs := func(n int) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = strconv.Itoa(i + 1)
		}
		return ids
	}
	for _, tc := range []struct {
		name                     string
		orderIDs, clientOrderIDs []string
		err                      error
	}{
		{name: "no identifiers", err: order.ErrOrderIDNotSet},
		{name: "mixed identifiers", orderIDs: []string{"1"}, clientOrderIDs: []string{"a"}, err: errMixedOrderIdentifiers},
		{name: "order IDs above the maximum", orderIDs: orderIDs(51), err: errCancelOrderLimitExceeded},
		{name: "client order IDs above the maximum", clientOrderIDs: orderIDs(51), err: errCancelOrderLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelOrderBatch(t.Context(), tc.orderIDs, tc.clientOrderIDs)
			require.ErrorIs(t, err, tc.err, "CancelOrderBatch must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name                     string
		key                      string
		orderIDs, clientOrderIDs []string
	}{
		{name: "the maximum order IDs", key: "order-ids", orderIDs: orderIDs(50)},
		{name: "the maximum client order IDs", key: "client-order-ids", clientOrderIDs: orderIDs(50)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int64
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var body map[string][]string
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the request body should decode")
				assert.Len(t, body, 1, "the request should carry one kind of identifier")
				assert.Len(t, body[tc.key], 50, "the request should carry every identifier")
				_, err := w.Write([]byte(`{"status":"ok","data":{"success":["1"],"failed":[]}}`))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.CancelOrderBatch(t.Context(), tc.orderIDs, tc.clientOrderIDs)
			require.NoError(t, err, "CancelOrderBatch must not error")
			assert.Equal(t, &CancelOrderBatchResponse{Success: []string{"1"}, Failed: []OrderCancellationFailure{}}, result, "CancelOrderBatch should decode the cancellation")
			assert.Equal(t, int64(1), requests.Load(), "CancelOrderBatch should send one request")
		})
	}
	for _, tc := range []struct {
		name, reply string
		err         error
	}{
		{name: "no data", reply: `{"status":"ok","data":null}`, err: errEmptyResult},
		{name: "API failure", reply: `{"status":"error","err-code":"bad-request","err-msg":"rejected"}`, err: request.ErrAuthRequestFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.CancelOrderBatch(t.Context(), []string{"1"}, nil)
			require.ErrorIs(t, err, tc.err, "CancelOrderBatch must return the expected error")
			assert.Nil(t, result, "CancelOrderBatch should return no cancellation with an error")
		})
	}
	t.Run("client order IDs", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			orderID := strconv.FormatUint(placeLiveSpotOrder(t), 10)
			result, err := e.CancelOrderBatch(t.Context(), []string{orderID}, nil)
			require.NoError(t, err, "CancelOrderBatch must not error")
			assert.Equal(t, []string{orderID}, result.Success, "CancelOrderBatch should cancel the order")
			return
		}
		result, err := e.CancelOrderBatch(t.Context(), nil, []string{"12345", "123456"})
		require.NoError(t, err, "CancelOrderBatch must not error")
		exp := &CancelOrderBatchResponse{
			Success: []string{
				"12345",
			},
			Failed: []OrderCancellationFailure{
				{
					OrderID:       "357631450723117",
					ClientOrderID: "123456",
					ErrorCode:     "order-orderstate-error",
					ErrorMessage:  "Incorrectorderstate",
					OrderState:    7,
				},
			},
		}
		assert.Equal(t, exp, result, "CancelOrderBatch should decode the cancellations")
	})
}

func TestGetOrder(t *testing.T) {
	t.Parallel()
	t.Run("no order ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetOrder(t.Context(), 0)
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "GetOrder must require an order ID")
	})
	t.Run("order", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetOrder(t.Context(), 357632718898331)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetOrder must report HTX's rejection of an order the user does not hold")
			return
		}
		require.NoError(t, err, "GetOrder must not error")
		exp := &OrderResponse{
			ID:            357632718898331,
			ClientOrderID: "23456",
			Symbol:        "adausdt",
			AccountID:     13496526,
			Amount:        types.Number(5),
			Price:         types.Number(1),
			CreatedAt:     types.Time(time.UnixMilli(1630649406687)),
			Type:          "buy-limit-maker",
			Source:        "spot-api",
			State:         "submitted",
		}
		assert.Equal(t, exp, result, "GetOrder should decode the order")
	})
}

func TestGetOrderMatchResults(t *testing.T) {
	t.Parallel()
	t.Run("no order ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetOrderMatchResults(t.Context(), 0)
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "GetOrderMatchResults must require an order ID")
	})
	t.Run("order", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetOrderMatchResults(t.Context(), 345487249132375)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetOrderMatchResults must report HTX's rejection of an order the user does not hold")
			return
		}
		require.NoError(t, err, "GetOrderMatchResults must not error")
		exp := []OrderMatchResponse{
			{
				ID:                313288753120940,
				OrderID:           345487249132375,
				MatchID:           5014,
				TradeID:           1085,
				Symbol:            "polyusdt",
				Type:              "buy-market",
				Source:            "spot-web",
				Role:              "taker",
				Price:             types.Number(0.338),
				FilledAmount:      types.Number(147.92899408284023),
				FeeCurrency:       currency.NewCode("poly"),
				FilledPoints:      types.Number(0.1),
				FeeDeductCurrency: currency.NewCode("hbpoint"),
				FeeDeductState:    "done",
				CreatedAt:         types.Time(time.UnixMilli(1629443051839)),
			},
		}
		assert.Equal(t, exp, result, "GetOrderMatchResults should decode the order's trades")
	})
}

func TestGetOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *OrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no symbol", req: &OrdersRequest{States: "canceled"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no states", req: &OrdersRequest{Symbol: xrpusdtPair}, err: errOrderStatesUnset},
		{name: "size above the maximum", req: &OrdersRequest{Symbol: xrpusdtPair, States: "canceled", Size: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &OrdersRequest{Symbol: xrpusdtPair, States: "canceled", StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetOrders must reject an invalid request")
		})
	}
	t.Run("orders", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &OrdersRequest{Symbol: xrpusdtPair, States: "canceled", StartTime: time.UnixMilli(1747640000000), EndTime: time.UnixMilli(1747645000000), Size: 10}
		if !mockTests {
			end := time.Now()
			req = &OrdersRequest{Symbol: btcusdtPair, States: "filled,partial-canceled,canceled", StartTime: end.Add(-time.Hour), EndTime: end, Size: 10}
		}
		result, err := e.GetOrders(t.Context(), req)
		require.NoError(t, err, "GetOrders must not error")
		if mockTests {
			exp := []OrderResponse{
				{
					ID:                        1322796192271763,
					Symbol:                    "xrpusdt",
					AccountID:                 51906522,
					Amount:                    types.Number(5),
					Price:                     types.Number(2.5),
					CreatedAt:                 types.Time(time.UnixMilli(1747640289427)),
					UpdatedAt:                 types.Time(time.UnixMilli(1747640302667)),
					Type:                      "sell-limit",
					FinishedAt:                types.Time(time.UnixMilli(1747640302667)),
					Source:                    "spot-web",
					State:                     "canceled",
					CanceledAt:                types.Time(time.UnixMilli(1747640302663)),
					CanceledSource:            116,
					CanceledSourceDescription: manualCancellationSource,
					Role:                      "none",
				},
			}
			assert.Equal(t, exp, result, "GetOrders should decode the orders")
			return
		}
		for i := range result {
			assert.Equal(t, "btcusdt", result[i].Symbol, "GetOrders should return orders for the requested symbol")
			assert.False(t, result[i].CreatedAt.Time().Before(req.StartTime.Truncate(time.Millisecond)), "GetOrders should return orders created within the window")
		}
	})
}

func TestGetOrdersMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *OrdersMatchRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no symbol", req: &OrdersMatchRequest{Size: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "size above the maximum", req: &OrdersMatchRequest{Symbol: polyusdtPair, Size: 501}, err: errLimitAboveMaximum},
		{name: "start after end", req: &OrdersMatchRequest{Symbol: polyusdtPair, StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetOrdersMatch(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetOrdersMatch must reject an invalid request")
		})
	}
	t.Run("trades", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &OrdersMatchRequest{Symbol: polyusdtPair, StartTime: time.UnixMilli(1629440000000), EndTime: time.UnixMilli(1629445000000), Size: 10}
		if !mockTests {
			end := time.Now()
			req = &OrdersMatchRequest{Symbol: btcusdtPair, StartTime: end.Add(-time.Hour), EndTime: end, Size: 10}
		}
		result, err := e.GetOrdersMatch(t.Context(), req)
		require.NoError(t, err, "GetOrdersMatch must not error")
		if mockTests {
			exp := []OrderMatchResponse{
				{
					ID:                313288753120940,
					OrderID:           345487249132375,
					MatchID:           5014,
					TradeID:           1085,
					Symbol:            "polyusdt",
					Type:              "buy-market",
					Source:            "spot-web",
					Role:              "taker",
					Price:             types.Number(0.338),
					FilledAmount:      types.Number(147.92899408284023),
					FeeCurrency:       currency.NewCode("poly"),
					FilledPoints:      types.Number(0.1),
					FeeDeductCurrency: currency.NewCode("hbpoint"),
					FeeDeductState:    "done",
					CreatedAt:         types.Time(time.UnixMilli(1629443051839)),
				},
			}
			assert.Equal(t, exp, result, "GetOrdersMatch should decode the trades")
			return
		}
		for i := range result {
			assert.NotZero(t, result[i].ID, "GetOrdersMatch should return each trade's ID")
		}
	})
}

func TestMarginTransfer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		symbol currency.Pair
		ccy    currency.Code
		amount float64
		err    error
	}{
		{name: "no symbol", ccy: currency.ETH, amount: 1, err: currency.ErrCurrencyPairEmpty},
		{name: "no currency", symbol: ethusdtPair, amount: 1, err: currency.ErrCurrencyCodeEmpty},
		{name: "no amount", symbol: ethusdtPair, ccy: currency.ETH, err: order.ErrAmountIsInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.MarginTransfer(t.Context(), tc.symbol, tc.ccy, tc.amount, true)
			require.ErrorIs(t, err, tc.err, "MarginTransfer must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name string
		in   bool
	}{
		{name: "into margin", in: true},
		{name: "out of margin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			if !mockTests {
				// A live transfer would move the account's funds, so it names a currency HTX rejects
				_, err := e.MarginTransfer(t.Context(), btcusdtPair, currency.NewCode("INVALID"), 1, tc.in)
				require.ErrorIs(t, err, request.ErrAuthRequestFailed, "MarginTransfer must report HTX's rejection of an invalid currency")
				return
			}
			result, err := e.MarginTransfer(t.Context(), ethusdtPair, currency.ETH, 1, tc.in)
			require.NoError(t, err, "MarginTransfer must not error")
			assert.Equal(t, uint64(46971504), result, "MarginTransfer should return the transfer's ID")
		})
	}
}

func TestGetMarginRates(t *testing.T) {
	t.Parallel()
	t.Run("empty symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetMarginRates(t.Context(), currency.Pairs{btcusdtPair, currency.EMPTYPAIR})
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetMarginRates must reject an empty symbol")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetMarginRates(t.Context(), currency.Pairs{btcusdtPair})
		require.NoError(t, err, "GetMarginRates must not error")
		if mockTests {
			exp := []MarginRatesResponse{
				{
					Symbol: "btcusdt",
					Currencies: []MarginRateCurrency{
						{
							Currency:          currency.NewCode("btc"),
							InterestRate:      types.Number(0.00098),
							MinimumLoanAmount: types.Number(0.02),
							MaximumLoanAmount: types.Number(550),
							LoanableAmount:    types.Number(0.045696),
							ActualRate:        types.Number(0.00098),
						},
						{
							Currency:          currency.NewCode("usdt"),
							InterestRate:      types.Number(0.00098),
							MinimumLoanAmount: types.Number(100),
							MaximumLoanAmount: types.Number(4000000),
							LoanableAmount:    types.Number(400),
							ActualRate:        types.Number(0.00098),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetMarginRates should decode the symbol's loan rates")
			return
		}
		require.Len(t, result, 1, "GetMarginRates must return the requested symbol only")
		assert.Equal(t, "btcusdt", result[0].Symbol, "GetMarginRates should return the requested symbol")
	})
	t.Run("several symbols", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "btcusdt,ethusdt", r.URL.Query().Get("symbols"), "GetMarginRates should send the symbols HTX documents, comma separated")
			assert.NotContains(t, r.URL.Query(), "symbol", "GetMarginRates should not send the undocumented symbol parameter")
			_, err := w.Write([]byte(`{"status":"ok","data":[]}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.GetMarginRates(t.Context(), currency.Pairs{btcusdtPair, ethusdtPair})
		require.NoError(t, err, "GetMarginRates must not error")
	})
	t.Run("API failure", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"status":"error","err-code":"invalid-symbol","err-msg":"invalid symbol"}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.GetMarginRates(t.Context(), currency.Pairs{btcusdtPair})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetMarginRates must return the API failure")
	})
}

func TestMarginOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		symbol currency.Pair
		ccy    currency.Code
		amount float64
		err    error
	}{
		{name: "no symbol", ccy: currency.ETH, amount: 1, err: currency.ErrCurrencyPairEmpty},
		{name: "no currency", symbol: ethusdtPair, amount: 1, err: currency.ErrCurrencyCodeEmpty},
		{name: "no amount", symbol: ethusdtPair, ccy: currency.ETH, err: order.ErrAmountIsInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.MarginOrder(t.Context(), tc.symbol, tc.ccy, tc.amount)
			require.ErrorIs(t, err, tc.err, "MarginOrder must reject an invalid request")
		})
	}
	t.Run("loan", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			// A live loan would accrue interest, so it names a currency HTX rejects
			_, err := e.MarginOrder(t.Context(), btcusdtPair, currency.NewCode("INVALID"), 1)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "MarginOrder must report HTX's rejection of an invalid currency")
			return
		}
		result, err := e.MarginOrder(t.Context(), ethusdtPair, currency.ETH, 1)
		require.NoError(t, err, "MarginOrder must not error")
		assert.Equal(t, uint64(1000), result, "MarginOrder should return the loan's ID")
	})
}

func TestMarginRepayment(t *testing.T) {
	t.Parallel()
	t.Run("no loan ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.MarginRepayment(t.Context(), 0, 1)
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "MarginRepayment must require a loan ID")
	})
	t.Run("no amount", func(t *testing.T) {
		t.Parallel()
		_, err := e.MarginRepayment(t.Context(), 1000, 0)
		require.ErrorIs(t, err, order.ErrAmountIsInvalid, "MarginRepayment must require an amount")
	})
	t.Run("repayment", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.MarginRepayment(t.Context(), 9223372036854775807, 1)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "MarginRepayment must report HTX's rejection of a loan the user does not hold")
			return
		}
		result, err := e.MarginRepayment(t.Context(), 1000, 1)
		require.NoError(t, err, "MarginRepayment must not error")
		assert.Equal(t, uint64(1000), result, "MarginRepayment should return the loan's ID")
	})
}

func TestGetMarginLoanOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *MarginLoanOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no symbol", req: &MarginLoanOrdersRequest{Size: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "size above the maximum", req: &MarginLoanOrdersRequest{Symbol: btcusdtPair, Size: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &MarginLoanOrdersRequest{Symbol: btcusdtPair, StartDate: time.UnixMilli(2), EndDate: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetMarginLoanOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetMarginLoanOrders must reject an invalid request")
		})
	}
	t.Run("loans", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &MarginLoanOrdersRequest{Symbol: btcusdtPair, StartDate: time.Date(2020, 7, 27, 0, 0, 0, 0, time.UTC), EndDate: time.Date(2020, 7, 28, 0, 0, 0, 0, time.UTC), Size: 10}
		if !mockTests {
			req = &MarginLoanOrdersRequest{Symbol: btcusdtPair, Size: 10}
		}
		result, err := e.GetMarginLoanOrders(t.Context(), req)
		require.NoError(t, err, "GetMarginLoanOrders must not error")
		if mockTests {
			exp := []MarginLoanOrderResponse{
				{
					ID:               7839857,
					UserID:           5574974,
					AccountID:        5463409,
					Symbol:           "btcusdt",
					Currency:         currency.NewCode("usdt"),
					LoanAmount:       types.Number(100),
					InterestRate:     types.Number(0.00004083),
					InterestAmount:   types.Number(0.004083),
					CreatedAt:        types.Time(time.UnixMilli(1595831651478)),
					AccruedAt:        types.Time(time.UnixMilli(1595831651478)),
					UpdatedAt:        types.Time(time.UnixMilli(1595832010845)),
					State:            "cleared",
					PaidCoin:         types.Number(0.004083),
					DeductRate:       types.Number(1),
					HourInterestRate: types.Number(0.00004083),
					DayInterestRate:  types.Number(0.00098),
				},
			}
			assert.Equal(t, exp, result, "GetMarginLoanOrders should decode the loans")
			return
		}
		for i := range result {
			assert.Equal(t, "btcusdt", result[i].Symbol, "GetMarginLoanOrders should return loans for the requested symbol")
		}
	})
}

func TestGetMarginAccountBalance(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetMarginAccountBalance(t.Context(), btcusdtPair)
	require.NoError(t, err, "GetMarginAccountBalance must not error")
	if mockTests {
		exp := []MarginAccountBalanceResponse{
			{
				ID:                    18264,
				Type:                  "margin",
				State:                 "working",
				Symbol:                "btcusdt",
				ForcedLiquidationType: "safe",
				RiskRate:              types.Number(475.9525710869942),
				Balances: []AccountBalance{
					{
						Currency: currency.NewCode("btc"),
						Type:     "trade",
						Balance:  types.Number(1168.533),
					},
					{
						Currency: currency.NewCode("btc"),
						Type:     "frozen",
					},
					{
						Currency: currency.NewCode("btc"),
						Type:     "loan",
						Balance:  types.Number(-2.433),
					},
					{
						Currency: currency.NewCode("btc"),
						Type:     "interest",
						Balance:  types.Number(-0.000533),
					},
					{
						Currency: currency.NewCode("btc"),
						Type:     "transfer-out-available",
						Balance:  types.Number(1163.87217467),
					},
					{
						Currency: currency.NewCode("btc"),
						Type:     "loan-available",
						Balance:  types.Number(8161.876538350676),
					},
				},
			},
		}
		assert.Equal(t, exp, result, "GetMarginAccountBalance should decode the margin account's balances")
		return
	}
	for i := range result {
		assert.Equal(t, "btcusdt", result[i].Symbol, "GetMarginAccountBalance should return the requested symbol's account")
	}
}

func TestQueryDepositAddress(t *testing.T) {
	t.Parallel()
	t.Run("no currency", func(t *testing.T) {
		t.Parallel()
		_, err := e.QueryDepositAddress(t.Context(), currency.EMPTYCODE)
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "QueryDepositAddress must require a currency")
	})
	t.Run("addresses", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.QueryDepositAddress(t.Context(), currency.USDT)
		require.NoError(t, err, "QueryDepositAddress must not error")
		if mockTests {
			exp := []DepositAddressResponse{
				{
					UserID:   11525419,
					Currency: currency.NewCode("usdt"),
					Address:  "72cd949b611879644cf606a8a26544997e029e4e",
					Chain:    "usdterc20",
				},
				{
					UserID:   11525419,
					Currency: currency.NewCode("usdt"),
					Address:  "152f15001fafb22b3096a97d29ebec0ff912bae7",
					Chain:    "usdterc20",
				},
				{
					UserID:   11525419,
					Currency: currency.NewCode("usdt"),
					Address:  "cf7bfd3b76001c2ed7416d0223049c2316ec1858",
					Chain:    "usdterc20",
				},
				{
					UserID:          11525419,
					Currency:        currency.NewCode("usdt"),
					Address:         "e7a4c1e2d16eec1520b3d28d6ed194fd2227df5f",
					Chain:           "usdterc20",
					LastDepositID:   7995,
					LastDepositTime: types.Time(time.UnixMilli(1790670592962)),
				},
			}
			assert.Equal(t, exp, result, "QueryDepositAddress should decode the addresses")
			return
		}
		for i := range result {
			assert.True(t, result[i].Currency.Equal(currency.USDT), "QueryDepositAddress should return addresses for the requested currency")
			assert.NotEmpty(t, result[i].Address, "QueryDepositAddress should return each address")
		}
	})
	for _, tc := range []struct {
		name, reply string
		err         error
	}{
		{name: "no address", reply: `{"code":200,"data":[]}`, err: errDepositAddressMissing},
		{name: "API failure", reply: `{"code":400,"message":"invalid currency"}`, err: request.ErrAuthRequestFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.QueryDepositAddress(t.Context(), currency.USDT)
			require.ErrorIs(t, err, tc.err, "QueryDepositAddress must return the expected error")
			assert.Nil(t, result, "QueryDepositAddress should return no addresses with an error")
		})
	}
}

func TestQueryWithdrawQuotas(t *testing.T) {
	t.Parallel()
	t.Run("no currency", func(t *testing.T) {
		t.Parallel()
		_, err := e.QueryWithdrawQuotas(t.Context(), currency.EMPTYCODE)
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "QueryWithdrawQuotas must require a currency")
	})
	t.Run("quotas", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.QueryWithdrawQuotas(t.Context(), currency.USDT)
		require.NoError(t, err, "QueryWithdrawQuotas must not error")
		require.NotNil(t, result, "QueryWithdrawQuotas must return the quotas")
		if mockTests {
			exp := &WithdrawQuotaResponse{
				Currency: currency.NewCode("usdt"),
				Chains: []ChainQuota{
					{
						Chain:                         "hrc20usdt",
						MaximumWithdrawAmount:         types.Number(2000000),
						WithdrawQuotaPerDay:           types.Number(4845303.99999991),
						RemainingWithdrawQuotaPerDay:  types.Number(4845303.99999991),
						WithdrawQuotaPerYear:          types.Number(-1),
						RemainingWithdrawQuotaPerYear: types.Number(-1),
						WithdrawQuotaTotal:            types.Number(-1),
						RemainingWithdrawQuotaTotal:   types.Number(-1),
					},
					{
						Chain:                         "trc20usdt",
						MaximumWithdrawAmount:         types.Number(1000000),
						WithdrawQuotaPerDay:           types.Number(4845303.99999991),
						RemainingWithdrawQuotaPerDay:  types.Number(4845303.99999991),
						WithdrawQuotaPerYear:          types.Number(-1),
						RemainingWithdrawQuotaPerYear: types.Number(-1),
						WithdrawQuotaTotal:            types.Number(-1),
						RemainingWithdrawQuotaTotal:   types.Number(-1),
					},
					{
						Chain:                         "usdt",
						MaximumWithdrawAmount:         types.Number(600000),
						WithdrawQuotaPerDay:           types.Number(4845303.99999991),
						RemainingWithdrawQuotaPerDay:  types.Number(4845303.99999991),
						WithdrawQuotaPerYear:          types.Number(-1),
						RemainingWithdrawQuotaPerYear: types.Number(-1),
						WithdrawQuotaTotal:            types.Number(-1),
						RemainingWithdrawQuotaTotal:   types.Number(-1),
					},
					{
						Chain:                         "usdterc20",
						MaximumWithdrawAmount:         types.Number(1000000),
						WithdrawQuotaPerDay:           types.Number(4845303.99999991),
						RemainingWithdrawQuotaPerDay:  types.Number(4845303.99999991),
						WithdrawQuotaPerYear:          types.Number(-1),
						RemainingWithdrawQuotaPerYear: types.Number(-1),
						WithdrawQuotaTotal:            types.Number(-1),
						RemainingWithdrawQuotaTotal:   types.Number(-1),
					},
				},
			}
			assert.Equal(t, exp, result, "QueryWithdrawQuotas should decode the quotas")
			return
		}
		assert.True(t, result.Currency.Equal(currency.USDT), "QueryWithdrawQuotas should return the requested currency's quotas")
	})
	t.Run("API failure", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"code":400,"message":"invalid currency"}`))
			assert.NoError(t, err, "Write should not error")
		}))
		result, err := ex.QueryWithdrawQuotas(t.Context(), currency.USDT)
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "QueryWithdrawQuotas must return the API failure")
		assert.Nil(t, result, "QueryWithdrawQuotas should return no quotas with the API failure")
	})
}

func TestWithdraw(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *WithdrawRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no currency", req: &WithdrawRequest{Address: "address", Amount: 1}, err: errWithdrawDetailsUnset},
		{name: "no address", req: &WithdrawRequest{Currency: currency.USDT, Amount: 1}, err: errWithdrawDetailsUnset},
		{name: "no amount", req: &WithdrawRequest{Currency: currency.USDT, Address: "address"}, err: errWithdrawDetailsUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.Withdraw(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "Withdraw must reject an invalid request")
		})
	}
	t.Run("withdrawal", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			// A live withdrawal would move the account's funds, so it names an address HTX rejects
			_, err := e.Withdraw(t.Context(), &WithdrawRequest{Currency: currency.BTC, Address: "invalid-address", Chain: "btc", Amount: 0.001, Fee: 0.0001})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "Withdraw must report HTX's rejection of an invalid address")
			return
		}
		result, err := e.Withdraw(t.Context(), &WithdrawRequest{Currency: currency.ETH, Address: "0xde709f2102306220921060314715629080e2fb77", Chain: "usdterc20", Amount: 0.05, Fee: 0.01})
		require.NoError(t, err, "Withdraw must not error")
		assert.Equal(t, uint64(700), result, "Withdraw should return the withdrawal's ID")
	})
}

func TestCancelWithdraw(t *testing.T) {
	t.Parallel()
	t.Run("no withdrawal ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelWithdraw(t.Context(), 0)
		require.ErrorIs(t, err, errWithdrawIDUnset, "CancelWithdraw must require a withdrawal ID")
	})
	t.Run("withdrawal", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		result, err := e.CancelWithdraw(t.Context(), 700)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "CancelWithdraw must report HTX's rejection of a withdrawal the user did not make")
			return
		}
		require.NoError(t, err, "CancelWithdraw must not error")
		assert.Equal(t, uint64(700), result, "CancelWithdraw should return the withdrawal's ID")
	})
}

func TestSearchForExistedWithdrawsAndDeposits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *DepositWithdrawalHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no type", req: &DepositWithdrawalHistoryRequest{Currency: currency.USDT}, err: errInvalidTransferType},
		{name: "unknown type", req: &DepositWithdrawalHistoryRequest{Type: "transfer"}, err: errInvalidTransferType},
		{name: "size above the maximum", req: &DepositWithdrawalHistoryRequest{Type: "deposit", Size: spotDepositWithdrawalHistoryLimit + 1}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.SearchForExistedWithdrawsAndDeposits(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "SearchForExistedWithdrawsAndDeposits must reject an invalid request")
		})
	}
	t.Run("withdrawals", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.SearchForExistedWithdrawsAndDeposits(t.Context(), &DepositWithdrawalHistoryRequest{Currency: currency.USDT, Type: "withdraw", Direction: "next", Size: 10})
		require.NoError(t, err, "SearchForExistedWithdrawsAndDeposits must not error")
		if mockTests {
			exp := []DepositWithdrawalResponse{
				{
					ID:        45182894,
					Type:      "withdraw",
					SubType:   "FAST",
					Currency:  currency.NewCode("usdt"),
					Chain:     "trc20usdt",
					Amount:    400,
					Address:   "TRwkUYHWgUh23jbKpgTcYHgE9CcBzhGno9",
					State:     "confirmed",
					CreatedAt: types.Time(time.UnixMilli(1612261330443)),
					UpdatedAt: types.Time(time.UnixMilli(1612261389250)),
				},
				{
					ID:        61003926,
					Type:      "withdraw",
					SubType:   "FAST",
					Currency:  currency.NewCode("usdt"),
					Chain:     "trc20usdt",
					Amount:    2,
					Address:   "TYGvZSD1duPctGaMPSP12Fy8BrQMu2KCdp",
					State:     "confirmed",
					CreatedAt: types.Time(time.UnixMilli(1621416907639)),
					UpdatedAt: types.Time(time.UnixMilli(1621416907788)),
				},
			}
			assert.Equal(t, exp, result, "SearchForExistedWithdrawsAndDeposits should decode the withdrawals")
			return
		}
		for i := range result {
			assert.Equal(t, "withdraw", result[i].Type, "SearchForExistedWithdrawsAndDeposits should return withdrawals only")
		}
	})
}

func TestGetAggregatedBalance(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetAggregatedBalance(t.Context())
	require.NoError(t, err, "GetAggregatedBalance must not error")
	if mockTests {
		exp := []AggregatedBalanceResponse{
			{
				Currency: currency.NewCode("hbpoint"),
				Type:     "point",
				Balance:  types.Number(10),
			},
			{
				Currency: currency.NewCode("ada"),
				Type:     "spot",
			},
			{
				Currency: currency.NewCode("usdt"),
				Type:     "spot",
				Balance:  types.Number(8.08559165),
			},
		}
		assert.Equal(t, exp, result, "GetAggregatedBalance should decode the balances")
		return
	}
	for i := range result {
		assert.False(t, result[i].Currency.IsEmpty(), "GetAggregatedBalance should return each balance's currency")
	}
}

func TestGetBatchLinearSwapContracts(t *testing.T) {
	t.Parallel()
	result, err := e.GetBatchLinearSwapContracts(t.Context())
	require.NoError(t, err, "GetBatchLinearSwapContracts must not error")
	if mockTests {
		exp := []FuturesBatchTickerResponse{
			{
				ID:        1795406993,
				Timestamp: types.Time(time.UnixMilli(1795406993788)),
				Ask: []float64{
					29.06,
					265,
				},
				Bid: []float64{
					28.97,
					970,
				},
				BusinessType:   "swap",
				ContractCode:   "QNTX-USDT",
				Open:           types.Number(28.84),
				Close:          types.Number(28.98),
				Low:            types.Number(28.59),
				High:           types.Number(29.06),
				Amount:         types.Number(18.74),
				Count:          377,
				Volume:         types.Number(540.6302),
				NumberOf:       types.Number(1874),
				TradePartition: "USDT",
			},
			{
				ID:        1795406993,
				Timestamp: types.Time(time.UnixMilli(1795406993788)),
				Ask: []float64{
					100.18,
					2,
				},
				Bid: []float64{
					98.41,
					49,
				},
				BusinessType:   "swap",
				ContractCode:   "MDT-USDT",
				Open:           types.Number(99.55),
				Close:          types.Number(100.14),
				Low:            types.Number(97.74),
				High:           types.Number(100.39),
				Amount:         types.Number(376.7),
				Count:          718,
				Volume:         types.Number(37541.4758),
				NumberOf:       types.Number(37670),
				TradePartition: "USDT",
			},
			{
				ID:        1795406993,
				Timestamp: types.Time(time.UnixMilli(1795406993788)),
				Ask: []float64{
					578.4,
					1,
				},
				Bid: []float64{
					569.9,
					8,
				},
				BusinessType:   "swap",
				ContractCode:   "SPOT-USDT",
				Open:           types.Number(582.6),
				Close:          types.Number(578.3),
				Low:            types.Number(554.2),
				High:           types.Number(610),
				Amount:         types.Number(49.48),
				Count:          988,
				Volume:         types.Number(28692.796),
				NumberOf:       types.Number(4948),
				TradePartition: "USDT",
			},
			{
				ID:        1795406993,
				Timestamp: types.Time(time.UnixMilli(1795406993788)),
				Ask: []float64{
					0.888,
					47700,
				},
				Bid: []float64{
					0.884,
					29487,
				},
				BusinessType:   "swap",
				ContractCode:   "TRUMP-USDT",
				Open:           types.Number(0.898),
				Close:          types.Number(0.886),
				Low:            types.Number(0.872),
				High:           types.Number(0.905),
				Amount:         types.Number(418102.6),
				Count:          2744,
				Volume:         types.Number(374152.0942),
				NumberOf:       types.Number(4181026),
				TradePartition: "USDT",
			},
			{
				ID:        1795406993,
				Timestamp: types.Time(time.UnixMilli(1795406993788)),
				Ask: []float64{
					180.54,
					260,
				},
				Bid: []float64{
					171.8,
					97,
				},
				BusinessType:   "swap",
				ContractCode:   "TWLO-USDT",
				Open:           types.Number(173.02),
				Close:          types.Number(174.38),
				Low:            types.Number(173.02),
				High:           types.Number(175.11),
				Amount:         types.Number(306.82),
				Count:          1354,
				Volume:         types.Number(53100.4426),
				NumberOf:       types.Number(30682),
				TradePartition: "USDT",
			},
		}
		assert.Equal(t, exp, result, "GetBatchLinearSwapContracts should decode the tickers")
		return
	}
	require.NotEmpty(t, result, "GetBatchLinearSwapContracts must return tickers")
	assert.NotEmpty(t, result[0].ContractCode, "GetBatchLinearSwapContracts should return each ticker's contract")
}

func TestGetBatchFuturesContracts(t *testing.T) {
	t.Parallel()
	result, err := e.GetBatchFuturesContracts(t.Context())
	require.NoError(t, err, "GetBatchFuturesContracts must not error")
	if mockTests {
		exp := []FuturesBatchTickerResponse{
			{
				ID:        1795406995,
				Timestamp: types.Time(time.UnixMilli(1795406995047)),
				Symbol:    "DORA_CW",
				Open:      types.Number(4.5),
				Close:     types.Number(4.5),
				Low:       types.Number(4.5),
				High:      types.Number(4.5),
			},
			{
				ID:        1795406995,
				Timestamp: types.Time(time.UnixMilli(1795406995047)),
				Ask: []float64{
					61883.56,
					1,
				},
				Bid: []float64{
					60832.25,
					2,
				},
				Symbol:   "BTC_CQ",
				Open:     types.Number(60877.55),
				Close:    types.Number(61255.05),
				Low:      types.Number(60405.05),
				High:     types.Number(61808.25),
				Amount:   types.Number(6.5726713343797165),
				Count:    1404,
				Volume:   types.Number(397800),
				NumberOf: types.Number(3978),
			},
			{
				ID:        1795406995,
				Timestamp: types.Time(time.UnixMilli(1795406995047)),
				Ask: []float64{
					1749.893,
					59,
				},
				Bid: []float64{
					1730.209,
					25,
				},
				Symbol:   "ETH_CQ",
				Open:     types.Number(1718.075),
				Close:    types.Number(1730.645),
				Low:      types.Number(1700.626),
				High:     types.Number(1750.503),
				Amount:   types.Number(38.511443446867126),
				Count:    1635,
				Volume:   types.Number(65640),
				NumberOf: types.Number(6564),
			},
			{
				ID:        1795406995,
				Timestamp: types.Time(time.UnixMilli(1795406995047)),
				Symbol:    "CEEK_CW",
				Open:      types.Number(0.004),
				Close:     types.Number(0.004),
				Low:       types.Number(0.004),
				High:      types.Number(0.004),
			},
			{
				ID:        1795406995,
				Timestamp: types.Time(time.UnixMilli(1795406995047)),
				Ask: []float64{
					61366.72,
					2,
				},
				Symbol:   "BTC_NW",
				Open:     types.Number(60878.95),
				Close:    types.Number(61263.45),
				Low:      types.Number(59836.37),
				High:     types.Number(61739.71),
				Amount:   types.Number(6.64217266325952),
				Count:    1425,
				Volume:   types.Number(402000),
				NumberOf: types.Number(4020),
			},
		}
		assert.Equal(t, exp, result, "GetBatchFuturesContracts should decode the tickers")
		return
	}
	require.NotEmpty(t, result, "GetBatchFuturesContracts must return tickers")
	assert.NotEmpty(t, result[0].Symbol, "GetBatchFuturesContracts should return each ticker's contract")
}

func TestGetBatchCoinMarginSwapContracts(t *testing.T) {
	t.Parallel()
	result, err := e.GetBatchCoinMarginSwapContracts(t.Context())
	require.NoError(t, err, "GetBatchCoinMarginSwapContracts must not error")
	if mockTests {
		exp := []FuturesBatchTickerResponse{
			{
				ID:        1795406996,
				Timestamp: types.Time(time.UnixMilli(1795406996384)),
				Ask: []float64{
					0.93182,
					2,
				},
				Bid: []float64{
					0.93046,
					3,
				},
				ContractCode: "XRP-USD",
				Open:         types.Number(0.9246),
				Close:        types.Number(0.93157),
				Low:          types.Number(0.91261),
				High:         types.Number(0.93715),
				Amount:       types.Number(479324.2800650064),
				Count:        1393,
				Volume:       types.Number(442920),
				NumberOf:     types.Number(44292),
			},
			{
				ID:        1795406996,
				Timestamp: types.Time(time.UnixMilli(1795406996384)),
				Ask: []float64{
					1729.55,
					109,
				},
				Bid: []float64{
					1725.74,
					120,
				},
				ContractCode: "ETH-USD",
				Open:         types.Number(1717.81),
				Close:        types.Number(1729.53),
				Low:          types.Number(1696.73),
				High:         types.Number(1744),
				Amount:       types.Number(1277.6219391981726),
				Count:        1988,
				Volume:       types.Number(2158680),
				NumberOf:     types.Number(215868),
			},
			{
				ID:        1795406996,
				Timestamp: types.Time(time.UnixMilli(1795406996384)),
				Ask: []float64{
					0.05539,
					325,
				},
				Bid: []float64{
					0.055145,
					990,
				},
				ContractCode: "DOGE-USD",
				Open:         types.Number(0.055285),
				Close:        types.Number(0.055365),
				Low:          types.Number(0.054415),
				High:         types.Number(0.055605),
				Amount:       types.Number(6950758.954747587),
				Count:        1153,
				Volume:       types.Number(382260),
				NumberOf:     types.Number(38226),
			},
			{
				ID:           1795406996,
				Timestamp:    types.Time(time.UnixMilli(1795406996384)),
				ContractCode: "OAS-USD",
				Open:         types.Number(0.02),
				Close:        types.Number(0.02),
				Low:          types.Number(0.02),
				High:         types.Number(0.02),
			},
			{
				ID:           1795406996,
				Timestamp:    types.Time(time.UnixMilli(1795406996384)),
				ContractCode: "CLV-USD",
				Open:         types.Number(0.01),
				Close:        types.Number(0.01),
				Low:          types.Number(0.01),
				High:         types.Number(0.01),
			},
		}
		assert.Equal(t, exp, result, "GetBatchCoinMarginSwapContracts should decode the tickers")
		return
	}
	require.NotEmpty(t, result, "GetBatchCoinMarginSwapContracts must return tickers")
	assert.NotEmpty(t, result[0].ContractCode, "GetBatchCoinMarginSwapContracts should return each ticker's contract")
}

func setFeeBuilder() *exchange.FeeBuilder {
	return &exchange.FeeBuilder{
		Amount:  1,
		FeeType: exchange.CryptocurrencyTradeFee,
		Pair: currency.NewPairWithDelimiter(currency.BTC.String(),
			currency.LTC.String(),
			"_"),
		PurchasePrice:       1,
		FiatCurrency:        currency.USD,
		BankTransactionType: exchange.WireTransfer,
	}
}

func TestSetFeeBuilder(t *testing.T) {
	t.Parallel()
	first := setFeeBuilder()
	first.Amount = 25
	first.FeeType = exchange.OfflineTradeFee
	second := setFeeBuilder()
	assert.Equal(t, float64(1), second.Amount, "new fee fixtures should start at the default quantity")
	assert.Equal(t, exchange.CryptocurrencyTradeFee, second.FeeType, "new fee fixtures should start with the default fee type")
	assert.Equal(t, "BTC_LTC", second.Pair.String(), "fee fixtures should retain the cryptocurrency pair and delimiter")
}

func TestGetFee(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		build func(*exchange.FeeBuilder)
		exp   float64
	}{
		{name: "trade fee", exp: 0.002},
		{name: "trade fee for a high quantity", build: func(f *exchange.FeeBuilder) { f.Amount, f.PurchasePrice = 1000, 1000 }, exp: 2000},
		{name: "maker trade fee", build: func(f *exchange.FeeBuilder) { f.IsMaker = true }, exp: 0.002},
		{name: "offline trade fee", build: func(f *exchange.FeeBuilder) { f.FeeType = exchange.OfflineTradeFee }, exp: 0.002},
		{name: "trade fee for a negative purchase price", build: func(f *exchange.FeeBuilder) { f.PurchasePrice = -1000 }},
		{name: "cryptocurrency withdrawal fee", build: func(f *exchange.FeeBuilder) { f.FeeType = exchange.CryptocurrencyWithdrawalFee }},
		{name: "cryptocurrency withdrawal fee for an unknown currency", build: func(f *exchange.FeeBuilder) {
			f.Pair.Base = currency.NewCode("hello")
			f.FeeType = exchange.CryptocurrencyWithdrawalFee
		}},
		{name: "cryptocurrency deposit fee", build: func(f *exchange.FeeBuilder) { f.FeeType = exchange.CryptocurrencyDepositFee }},
		{name: "international bank deposit fee", build: func(f *exchange.FeeBuilder) { f.FeeType = exchange.InternationalBankDepositFee }},
		{name: "international bank withdrawal fee", build: func(f *exchange.FeeBuilder) { f.FeeType = exchange.InternationalBankWithdrawalFee }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			feeBuilder := setFeeBuilder()
			if tc.build != nil {
				tc.build(feeBuilder)
			}
			fee, err := e.GetFee(feeBuilder)
			require.NoError(t, err, "GetFee must not error")
			assert.InDelta(t, tc.exp, fee, 1e-12, "GetFee should return the expected fee")
		})
	}
}

func TestCalculateTradingFee(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name     string
		pair     currency.Pair
		expected float64
	}
	for _, tc := range []testCase{
		{name: "crypto fiat", pair: currency.NewBTCUSD(), expected: 0.1},
		{name: "non-fiat quote", pair: currency.NewPair(currency.BTC, currency.ETH), expected: 0.2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.expected, calculateTradingFee(tc.pair, 100, 1), "trading fee should use the documented rate")
		})
	}
}

func TestFormatSpotSymbol(t *testing.T) {
	t.Parallel()
	t.Run("empty symbol", func(t *testing.T) {
		t.Parallel()
		_, err := e.formatSpotSymbol(currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "formatSpotSymbol must reject an empty symbol")
	})
	t.Run("symbol", func(t *testing.T) {
		t.Parallel()
		result, err := e.formatSpotSymbol(btcusdtPair)
		require.NoError(t, err, "formatSpotSymbol must not error")
		assert.Equal(t, "btcusdt", result, "formatSpotSymbol should format the symbol as HTX's spot endpoints take it")
	})
}

func TestMarginAmountRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		symbol currency.Pair
		ccy    currency.Code
		amount float64
		err    error
	}{
		{name: "no symbol", ccy: currency.ETH, amount: 1, err: currency.ErrCurrencyPairEmpty},
		{name: "no currency", symbol: ethusdtPair, amount: 1, err: currency.ErrCurrencyCodeEmpty},
		{name: "zero amount", symbol: ethusdtPair, ccy: currency.ETH, err: order.ErrAmountIsInvalid},
		{name: "negative amount", symbol: ethusdtPair, ccy: currency.ETH, amount: -1, err: order.ErrAmountIsInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.MarginAmountWireRequest(tc.symbol, tc.ccy, tc.amount)
			require.ErrorIs(t, err, tc.err, "MarginAmountWireRequest must reject an invalid request")
		})
	}
	t.Run("request", func(t *testing.T) {
		t.Parallel()
		result, err := e.MarginAmountWireRequest(ethusdtPair, currency.ETH, 1.25)
		require.NoError(t, err, "MarginAmountWireRequest must not error")
		assert.Equal(t, &MarginAmountWireRequest{Symbol: "ethusdt", Currency: "eth", Amount: "1.25"}, result, "MarginAmountWireRequest should format the body as HTX takes it")
	})
}

func TestParseSpotOrderID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orderID string
		exp           uint64
		err           error
	}{
		{name: "order ID", orderID: "356501383558845", exp: 356501383558845},
		{name: "order ID beyond float precision", orderID: "9007199254740993", exp: 9007199254740993},
		{name: "empty order ID", err: strconv.ErrSyntax},
		{name: "malformed order ID", orderID: "12a", err: strconv.ErrSyntax},
		{name: "order ID out of range", orderID: "18446744073709551616", err: strconv.ErrRange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result, err := parseSpotOrderID(tc.orderID)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "parseSpotOrderID must reject an invalid order ID")
				return
			}
			require.NoError(t, err, "parseSpotOrderID must not error")
			assert.Equal(t, tc.exp, result, "parseSpotOrderID should return the order ID")
		})
	}
}

func TestSpotHistoryParams(t *testing.T) {
	t.Parallel()
	t.Run("every parameter", func(t *testing.T) {
		t.Parallel()
		result, err := spotHistoryParams(time.UnixMilli(1747640000000), time.UnixMilli(1747645000000), 7, "next", 100, 100)
		require.NoError(t, err, "spotHistoryParams must not error")
		assert.Equal(t, "direct=next&end-time=1747645000000&from=7&size=100&start-time=1747640000000", result.Encode(), "spotHistoryParams should set every parameter")
	})
	t.Run("no parameters", func(t *testing.T) {
		t.Parallel()
		result, err := spotHistoryParams(time.Time{}, time.Time{}, 0, "", 0, 100)
		require.NoError(t, err, "spotHistoryParams must not error")
		assert.Empty(t, result, "spotHistoryParams should set no parameters")
	})
	t.Run("equal window bounds", func(t *testing.T) {
		t.Parallel()
		_, err := spotHistoryParams(time.UnixMilli(1), time.UnixMilli(1), 0, "", 0, 100)
		assert.NoError(t, err, "spotHistoryParams should accept a window whose bounds are equal")
	})
	t.Run("size above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := spotHistoryParams(time.Time{}, time.Time{}, 0, "", 101, 100)
		require.ErrorIs(t, err, errLimitAboveMaximum, "spotHistoryParams must reject a size above the maximum")
	})
	t.Run("start after end", func(t *testing.T) {
		t.Parallel()
		_, err := spotHistoryParams(time.UnixMilli(2), time.UnixMilli(1), 0, "", 0, 100)
		require.ErrorIs(t, err, common.ErrStartAfterEnd, "spotHistoryParams must reject a start after the end")
	})
}

func updatePairsOnce(tb testing.TB, h *Exchange) {
	tb.Helper()

	updatePairsMutex.Lock()
	defer updatePairsMutex.Unlock()

	testexch.UpdatePairsOnce(tb, h)

	h.deliveryAliasesMu.Lock()
	if len(h.deliveryAliases) == 0 {
		// Pairs restored from the shared cache skip FetchTradablePairs, which caches the delivery aliases
		require.NotEmpty(tb, deliveryAliasesCache, "deliveryAliasesCache must not be empty")
		h.deliveryAliases = deliveryAliasesCache
	} else {
		deliveryAliasesCache = h.deliveryAliases
	}
	h.deliveryAliasesMu.Unlock()

	if btcFutureDatedPair.Equal(currency.EMPTYPAIR) {
		p, err := h.resolveDeliveryAlias(tb.Context(), btccwPair)
		require.NoError(tb, err, "resolveDeliveryAlias must not error")
		btcFutureDatedPair = p
	}

	err := h.CurrencyPairs.EnablePair(asset.Futures, btcFutureDatedPair) // Must enable every time we refresh the CurrencyPairs from cache
	require.NoError(tb, common.ExcludeError(err, currency.ErrPairAlreadyEnabled))
}

func TestUpdatePairsOnce(t *testing.T) {
	// The helper updates the expiry cache shared by HTX's other tests
	previousPair, previousExpiry := btcFutureDatedPair, deliveryAliasesCache
	t.Cleanup(func() {
		btcFutureDatedPair, deliveryAliasesCache = previousPair, previousExpiry
	})
	btcFutureDatedPair = currency.EMPTYPAIR
	deliveryAliasesCache = nil
	replies := map[string]string{
		"/v1/common/symbols":                     `{"status":"ok","data":[{"base-currency":"btc","quote-currency":"usdt","state":"online"}]}`,
		"/api/v1/contract_contract_info":         `{"status":"ok","data":[{"contract_code":"BTC271231","contract_type":"this_week","contract_status":1}]}`,
		"/swap-api/v1/swap_contract_info":        `{"status":"ok","data":[{"contract_code":"BTC-USD","contract_status":1}]}`,
		"/linear-swap-api/v1/swap_contract_info": `{"status":"ok","data":[{"contract_code":"BTC-USDT","contract_status":1}]}`,
	}
	var requests [4]atomic.Int64
	paths := []string{"/v1/common/symbols", "/api/v1/contract_contract_info", "/swap-api/v1/swap_contract_info", "/linear-swap-api/v1/swap_contract_info"}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range paths {
			if r.URL.Path == paths[i] {
				requests[i].Add(1)
			}
		}
		reply, ok := replies[r.URL.Path]
		assert.Truef(t, ok, "the test server should only receive the tradable pair requests, not %s", r.URL.Path)
		_, err := w.Write([]byte(reply))
		assert.NoError(t, err, "Write should not error")
	})
	h := newTestServerExchange(t, handler)
	// The pairs cache outlives the test within one process, so the name is unique to the run
	h.Name = t.Name() + " " + rand.Text()
	updatePairsOnce(t, h)

	restored := newTestServerExchange(t, handler)
	restored.Name = h.Name
	updatePairsOnce(t, restored)
	for _, venue := range []*Exchange{h, restored} {
		pair, err := venue.resolveDeliveryAlias(t.Context(), btccwPair)
		require.NoError(t, err, "resolveDeliveryAlias must find the current-week expiry on both exchanges")
		assert.Equal(t, "271231", pair.Quote.String(), "the current-week alias should resolve to the cached expiry")
		pairs, err := venue.GetEnabledPairs(asset.Futures)
		require.NoError(t, err, "GetEnabledPairs must not error")
		assert.True(t, pairs.Contains(pair, true), "the resolved delivery pair should be enabled")
	}
	for i := range paths {
		assert.Equalf(t, int64(1), requests[i].Load(), "restoring a second exchange should not request %s again", paths[i])
	}
}

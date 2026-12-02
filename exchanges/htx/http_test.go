package htx

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestHTTPResponseUnmarshalJSON(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name, payload                              string
		authenticated, futures, version2, version5 bool
		nilResult                                  bool
		wantErr                                    error
		invalid                                    bool
		message                                    string
		code                                       string
	}
	for _, tc := range []testCase{
		{name: "public success", payload: `{"status":"ok","data":{"equity":"12.5"}}`},
		{name: "public hyphenated error", payload: `{"err-code":"bad-request","err-msg":"hyphenated failure"}`, wantErr: errAPIResponse, message: "hyphenated failure", code: "bad-request"},
		{name: "public underscored error", payload: `{"err_code":123,"err_msg":"underscored failure"}`, wantErr: errAPIResponse, message: "underscored failure", code: "123"},
		{name: "public status error", payload: `{"status":"error"}`, wantErr: errAPIResponse},
		{name: "public V5 success", version5: true, payload: `{"code":200,"data":{"equity":"12.5"}}`},
		{name: "public V5 error", version5: true, payload: `{"code":-1,"message":"V5 failure"}`, wantErr: errAPIResponse, message: "V5 failure", code: "-1"},
		{name: "spot authenticated success", authenticated: true, payload: `{"status":"ok","data":{"equity":"12.5"}}`},
		{name: "spot authenticated error", authenticated: true, payload: `{"status":"error","err-code":"bad-request","err-msg":"spot failure"}`, wantErr: request.ErrAuthRequestFailed, message: "spot failure", code: "bad-request"},
		{name: "spot authenticated error with a numeric code", authenticated: true, payload: `{"status":"error","err-code":1003,"err-msg":"spot failure"}`, wantErr: request.ErrAuthRequestFailed, message: "spot failure", code: "1003"},
		{name: "spot authenticated error with a malformed timestamp", authenticated: true, payload: `{"status":"error","err-code":"bad-request","err-msg":"spot failure","ts":"soon"}`, wantErr: request.ErrAuthRequestFailed, message: "spot failure", code: "bad-request"},
		{name: "spot authenticated status error", authenticated: true, payload: `{"status":"error"}`, wantErr: request.ErrAuthRequestFailed},
		{name: "V2 success", authenticated: true, version2: true, payload: `{"code":200,"data":{"equity":"12.5"}}`},
		{name: "V2 error", authenticated: true, version2: true, payload: `{"code":-1,"message":"V2 failure"}`, wantErr: request.ErrAuthRequestFailed, message: "V2 failure", code: "-1"},
		{name: "futures success", authenticated: true, futures: true, payload: `{"status":"ok","data":{"equity":"12.5"}}`},
		{name: "futures hyphenated error", authenticated: true, futures: true, payload: `{"err-code":123,"err-msg":"hyphenated failure"}`, wantErr: request.ErrAuthRequestFailed, message: "hyphenated failure", code: "123"},
		{name: "futures underscored error", authenticated: true, futures: true, payload: `{"err_code":123,"err_msg":"underscored failure"}`, wantErr: request.ErrAuthRequestFailed, message: "underscored failure", code: "123"},
		{name: "no cancellable orders", authenticated: true, futures: true, payload: `{"status":"error","err_code":1051,"err_msg":"No cancellable orders.","ts":1795404761471}`, wantErr: request.ErrAuthRequestFailed, message: "No cancellable orders.", code: "1051"},
		{name: "futures status error", authenticated: true, futures: true, payload: `{"status":"error"}`, wantErr: request.ErrAuthRequestFailed},
		{name: "error with a malformed timestamp", authenticated: true, futures: true, payload: `{"status":"error","err_code":1051,"err_msg":"No cancellable orders.","ts":1}`, wantErr: request.ErrAuthRequestFailed, message: "No cancellable orders.", code: "1051"},
		{name: "V5 error with a malformed timestamp", version5: true, payload: `{"code":1051,"message":"No cancellable orders.","ts":"soon"}`, wantErr: errAPIResponse, message: "No cancellable orders.", code: "1051"},
		{name: "V5 success", authenticated: true, futures: true, version5: true, payload: `{"code":0,"data":{"equity":"12.5"}}`},
		{name: "V5 error", authenticated: true, futures: true, version5: true, payload: `{"code":-1,"message":"V5 failure"}`, wantErr: request.ErrAuthRequestFailed, message: "V5 failure", code: "-1"},
		{name: "V3 error", authenticated: true, futures: true, version5: true, payload: `{"code":-1,"msg":"V3 failure"}`, wantErr: request.ErrAuthRequestFailed, message: "V3 failure", code: "-1"},
		{name: "public V3 error", version5: true, payload: `{"code":-1,"msg":"V3 failure"}`, wantErr: errAPIResponse, message: "V3 failure", code: "-1"},
		{name: "no result", payload: `{}`, nilResult: true, wantErr: errUnexpectedResponseBody},
		{name: "authenticated no result", authenticated: true, payload: `{}`, nilResult: true, wantErr: request.ErrAuthRequestFailed},
		{name: "empty body", wantErr: errExpectedResponseBody},
		{name: "null body", payload: `null`, wantErr: errExpectedResponseBody},
		{name: "authenticated null body", authenticated: true, version5: true, futures: true, payload: ` null `, wantErr: errExpectedResponseBody},
		{name: "malformed document", payload: `{`, invalid: true},
		{name: "invalid balance", payload: `{"data":{"equity":true}}`, invalid: true},
		{name: "authenticated invalid balance", authenticated: true, payload: `{"data":{"equity":true}}`, wantErr: request.ErrAuthRequestFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var balance DataResponse[V5AccountBalanceResponse]
			response := httpResponse{Result: &balance, Authenticated: tc.authenticated, Futures: tc.futures, Version2: tc.version2, Version5: tc.version5}
			if tc.nilResult {
				response.Result = nil
			}
			err := response.UnmarshalJSON([]byte(tc.payload))
			assert.True(t, response.Received, "decoder should record receiving a body")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "response must preserve the expected error")
				if tc.message != "" {
					assert.ErrorContains(t, err, tc.message, "response should preserve the exchange error message")
				}
				var apiErr *APIError
				if tc.code == "" {
					assert.NotErrorAs(t, err, &apiErr, "response should return no API error without an exchange error code")
					return
				}
				require.ErrorAs(t, err, &apiErr, "response must return an API error")
				assert.Equal(t, &APIError{Kind: tc.wantErr, Code: tc.code, Message: tc.message}, apiErr, "response should carry the exchange error")
				return
			}
			if tc.invalid {
				require.Error(t, err, "invalid responses must fail decoding")
				return
			}
			require.NoError(t, err, "successful responses must decode directly into their concrete type")
			assert.Equal(t, types.Number(12.5), balance.Data.Equity, "balance should retain its quoted decimal value")
		})
	}
}

func TestIsAPIErrorCode(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("cancelling: %w", &APIError{Kind: errAPIResponse, Code: "1051", Message: "No cancellable orders."})
	assert.True(t, isAPIErrorCode(err, "1051"), "isAPIErrorCode should find the code in a wrapped API error")
	assert.False(t, isAPIErrorCode(err, "1050"), "isAPIErrorCode should reject another code")
	assert.False(t, isAPIErrorCode(errAPIResponse, "1051"), "isAPIErrorCode should reject an error without a code")
	assert.False(t, isAPIErrorCode(nil, "1051"), "isAPIErrorCode should reject no error")
}

func TestAPIErrorError(t *testing.T) {
	t.Parallel()
	err := &APIError{Kind: errAPIResponse, Code: "1051", Message: "No cancellable orders."}
	assert.Equal(t, "HTX API response error (code 1051): No cancellable orders.", err.Error(), "Error should report the kind, code and message")
	assert.ErrorIs(t, err, errAPIResponse, "APIError should unwrap to its kind")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type callerContextKey struct{}

func TestTimedOutRequestRetries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, route string
		retried     bool
		call        func(context.Context, *Exchange) error
	}{
		{name: "AccountTransferData", route: "POST /swap-api/v1/swap_master_sub_transfer", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.AccountTransferData(ctx, &SwapMasterSubTransferRequest{ContractCode: ethusdPair, SubUID: 123, Amount: 15, Type: "master_to_sub"})
			return err
		}},
		{name: "PlaceSwapOrders", route: "POST /swap-api/v1/swap_order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceSwapOrders(ctx, &SwapOrderRequest{ContractCode: ethusdPair, Direction: "buy", Offset: "open", OrderPriceType: orderPriceTypeLimit, Price: 0.01, Volume: 1, LeverageRate: 1})
			return err
		}},
		{name: "PlaceSwapBatchOrders", route: "POST /swap-api/v1/swap_batchorder", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceSwapBatchOrders(ctx, &SwapBatchOrderRequest{Orders: []SwapOrderRequest{{ContractCode: ethusdPair, Price: 5, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 1, OrderPriceType: orderPriceTypeLimit}}})
			return err
		}},
		{name: "PlaceLightningCloseOrder", route: "POST /swap-api/v1/swap_lightning_close_position", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceLightningCloseOrder(ctx, &SwapLightningCloseOrderRequest{ContractCode: ethusdPair, Direction: "buy", OrderPriceType: "lightning", Volume: 5})
			return err
		}},
		{name: "PlaceSwapTriggerOrder", route: "POST /swap-api/v1/swap_trigger_order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceSwapTriggerOrder(ctx, &SwapTriggerOrderRequest{ContractCode: ethusdPair, TriggerType: "greaterOrEqual", Direction: "buy", Offset: "open", OrderPriceType: "optimal_5", TriggerPrice: 5, OrderPrice: 3, Volume: 1, LeverageRate: 1})
			return err
		}},
		{name: "FuturesTransfer", route: "POST /api/v1/contract_master_sub_transfer", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesTransfer(ctx, &FuturesTransferRequest{SubUID: 154263566, Symbol: currency.BTC, Amount: 5, Type: "sub_to_master"})
			return err
		}},
		{name: "FuturesOrder", route: "POST /api/v1/contract_order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesOrder(ctx, &FuturesOrderRequest{Symbol: currency.BTC, ContractType: "quarter", Direction: "buy", Offset: "open", OrderPriceType: orderPriceTypeLimit, Price: 1, Volume: 1, LeverageRate: 1})
			return err
		}},
		{name: "FuturesPlaceBatchOrder", route: "POST /api/v1/contract_batchorder", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesPlaceBatchOrder(ctx, []*FuturesOrderRequest{{Symbol: currency.BTC, ContractType: "quarter", Price: 5, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 1, OrderPriceType: orderPriceTypeLimit}})
			return err
		}},
		{name: "FuturesFlashCloseOrder", route: "POST /api/v1/lightning_close_position", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesFlashCloseOrder(ctx, &FuturesFlashCloseOrderRequest{Symbol: currency.BTC, ContractType: "quarter", Direction: "buy", OrderPriceType: "lightning", Volume: 1})
			return err
		}},
		{name: "FuturesPlaceTriggerOrder", route: "POST /api/v1/contract_trigger_order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesPlaceTriggerOrder(ctx, &FuturesTriggerOrderRequest{Symbol: currency.BTC, ContractType: "quarter", TriggerType: "greaterOrEqual", OrderPriceType: orderPriceTypeLimit, Direction: "buy", Offset: "open", TriggerPrice: 1.1, OrderPrice: 1.05, Volume: 5, LeverageRate: 2})
			return err
		}},
		{name: "SpotNewOrder", route: "POST /v1/order/orders/place", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.SpotNewOrder(ctx, &SpotOrderRequest{Symbol: btcusdtPair, AccountID: 123, Amount: 0.01, Price: 10.1, Type: SpotOrderTypeBuyLimit})
			return err
		}},
		{name: "MarginOrder", route: "POST /v1/margin/orders", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.MarginOrder(ctx, btcusdtPair, currency.USDT, 1.25)
			return err
		}},
		{name: "MarginTransferIn", route: "POST /v1/dw/transfer-in/margin", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.MarginTransfer(ctx, btcusdtPair, currency.USDT, 1, true)
			return err
		}},
		{name: "MarginTransferOut", route: "POST /v1/dw/transfer-out/margin", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.MarginTransfer(ctx, btcusdtPair, currency.USDT, 1, false)
			return err
		}},
		{name: "MarginRepayment", route: "POST /v1/margin/orders/1234/repay", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.MarginRepayment(ctx, 1234, 1)
			return err
		}},
		{name: "Withdraw", route: "POST /v1/dw/withdraw/api/create", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.Withdraw(ctx, &WithdrawRequest{Currency: currency.USDT, Address: "address", Chain: "trc20usdt", Amount: 1, Fee: 0.1})
			return err
		}},
		{name: "V5UniversalTransfer", route: "POST /v5/account/universal_transfer", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.V5UniversalTransfer(ctx, &V5UniversalTransferRequest{Amount: 1, Currency: currency.USDT, FromAccountType: "spot", ToAccountType: "linear-swap"})
			return err
		}},
		{name: "PlaceV5AlgoOrder", route: "POST /v5/algo/order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceV5AlgoOrder(ctx, &V5AlgoOrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "trigger", Volume: 1, Price: 1, TriggerPrice: 2, TriggerPriceType: "last", OrderPriceType: orderPriceTypeLimit})
			return err
		}},
		{name: "AdjustV5PositionMargin", route: "POST /v5/position/margin", call: func(ctx context.Context, h *Exchange) error {
			return h.AdjustV5PositionMargin(ctx, &V5AdjustPositionMarginRequest{ContractCode: "BTC-USDT", PositionSide: "long", Type: "add", Amount: 1})
		}},
		{name: "PlaceV5Order", route: "POST /v5/trade/order", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceV5Order(ctx, &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "post_only", Price: 1, Volume: 1})
			return err
		}},
		{name: "PlaceV5BatchOrders", route: "POST /v5/trade/batch_orders", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.PlaceV5BatchOrders(ctx, []*V5OrderRequest{{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "post_only", Price: 1, Volume: 1}})
			return err
		}},
		{name: "CloseV5Position", route: "POST /v5/trade/position", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.CloseV5Position(ctx, &V5ClosePositionRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: "long"})
			return err
		}},
		{name: "CloseAllV5Positions", route: "POST /v5/trade/position_all", call: func(ctx context.Context, h *Exchange) error {
			_, err := h.CloseAllV5Positions(ctx)
			return err
		}},
		{name: "GetAccounts", route: "GET /v1/account/accounts", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.GetAccounts(ctx)
			return err
		}},
		{name: "GetV5PositionMode", route: "GET /v5/position/mode", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.GetV5PositionMode(ctx)
			return err
		}},
		{name: "CancelV5Order", route: "POST /v5/trade/cancel_order", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.CancelV5Order(ctx, btcusdtPair, "1", "")
			return err
		}},
		{name: "FuturesCancelOrder", route: "POST /api/v1/contract_cancel", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.FuturesCancelOrder(ctx, currency.BTC, "1", "")
			return err
		}},
		{name: "SwitchCoinMarginedLeverage", route: "POST /swap-api/v1/swap_switch_lever_rate", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.SwitchCoinMarginedLeverage(ctx, ethusdPair, 5)
			return err
		}},
		{name: "SetV5PositionMode", route: "POST /v5/position/mode", retried: true, call: func(ctx context.Context, h *Exchange) error {
			_, err := h.SetV5PositionMode(ctx, "dual_side")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int64
			var route, caller atomic.Value
			h := new(Exchange)
			require.NoError(t, testexch.Setup(h), "HTX setup must not error")
			request.WithLimiter(newRateLimits())(h.Requester)
			h.API.AuthenticatedSupport = true
			h.SetCredentials(&accounts.Credentials{Key: "key", Secret: "secret"})
			// The first attempt fails as a client timeout does, without racing a clock, and a retry is refused
			require.NoError(t, h.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if requests.Add(1) == 1 {
					route.Store(r.Method + " " + r.URL.Path)
					caller.Store(r.Context().Value(callerContextKey{}))
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: http.NoBody, Request: r}, nil
			})}), "SetHTTPClient must not error")
			for _, ep := range []exchange.URL{exchange.RestSpot, exchange.RestFutures, exchange.RestUSDTMargined} {
				require.NoErrorf(t, h.API.Endpoints.SetRunningURL(ep.String(), "http://htx.invalid"), "%s must not point at HTX", ep)
			}
			err := tc.call(context.WithValue(t.Context(), callerContextKey{}, tc.name), h)
			assert.Equalf(t, tc.route, route.Load(), "%s should time out on its own request", tc.name)
			assert.Equalf(t, tc.name, caller.Load(), "%s should send with the caller's context", tc.name)
			if tc.retried {
				assert.ErrorIsf(t, err, request.ErrBadStatus, "%s should return its retry's reply", tc.name)
				assert.Equalf(t, int64(2), requests.Load(), "%s should send a timed-out request again", tc.name)
				return
			}
			assert.ErrorIsf(t, err, context.DeadlineExceeded, "%s should return the timeout", tc.name)
			assert.Equalf(t, int64(1), requests.Load(), "%s should send a timed-out request once", tc.name)
		})
	}
}

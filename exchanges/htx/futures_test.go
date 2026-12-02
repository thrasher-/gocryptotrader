package htx

import (
	"context"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

var (
	// recordedDeliveryContract is the BTC weekly contract the recorded delivery replies are for
	recordedDeliveryContract = currency.NewPair(currency.BTC, currency.NewCode("261127"))
	// documentedDeliveryContract is the contract HTX's documented delivery examples are for
	documentedDeliveryContract = currency.NewPair(currency.ADA, currency.NewCode("201225"))
)

// deliveryContract returns BTC's weekly delivery contract: the recorded one in mock tests and the one trading live,
// since HTX refuses a delivered contract
func deliveryContract(t *testing.T) currency.Pair {
	t.Helper()
	if mockTests {
		return recordedDeliveryContract
	}
	contracts, err := e.FuturesGetContractInfo(t.Context(), currency.BTC, "this_week", currency.EMPTYPAIR)
	require.NoError(t, err, "FuturesGetContractInfo must not error")
	require.NotEmpty(t, contracts, "FuturesGetContractInfo must return BTC's weekly contract")
	expiry, ok := strings.CutPrefix(contracts[0].ContractCode, "BTC")
	require.True(t, ok, "BTC's weekly contract code must start with BTC")
	return currency.NewPair(currency.BTC, currency.NewCode(expiry))
}

// liveDeliveryOrder returns a post-only buy of one BTC weekly contract at the lowest price HTX allows, so it rests on
// the book unfilled
func liveDeliveryOrder(t *testing.T) *FuturesOrderRequest {
	t.Helper()
	code := deliveryContract(t)
	limits, err := e.FuturesContractPriceLimitations(t.Context(), currency.EMPTYCODE, "", code)
	require.NoError(t, err, "FuturesContractPriceLimitations must not error")
	require.Len(t, limits, 1, "FuturesContractPriceLimitations must return the contract's limits")
	return &FuturesOrderRequest{
		ContractCode:   code,
		Direction:      "buy",
		Offset:         "open",
		OrderPriceType: orderPriceTypePostOnly,
		Price:          math.Ceil(limits[0].LowLimit*100) / 100,
		Volume:         1,
		LeverageRate:   1,
	}
}

// placeLiveDeliveryOrder places liveDeliveryOrder's order and cancels it once the test ends
func placeLiveDeliveryOrder(t *testing.T) *FuturesOrderResponse {
	t.Helper()
	resp, err := e.FuturesOrder(t.Context(), liveDeliveryOrder(t))
	require.NoError(t, err, "FuturesOrder must not error")
	require.NotNil(t, resp, "FuturesOrder must return the order placed")
	t.Cleanup(func() {
		_, _ = e.FuturesCancelOrder(context.WithoutCancel(t.Context()), currency.BTC, resp.OrderIDString, "")
	})
	return resp
}

// placeLiveDeliveryTriggerOrder places a trigger order to buy one BTC weekly contract once the price falls to the lowest
// price HTX allows, and cancels it once the test ends
func placeLiveDeliveryTriggerOrder(t *testing.T) *FuturesTriggerOrderResponse {
	t.Helper()
	live := liveDeliveryOrder(t)
	resp, err := e.FuturesPlaceTriggerOrder(t.Context(), &FuturesTriggerOrderRequest{
		ContractCode:   live.ContractCode,
		TriggerType:    "smallerOrEqual",
		TriggerPrice:   live.Price,
		OrderPrice:     live.Price,
		OrderPriceType: orderPriceTypeLimit,
		Volume:         1,
		Direction:      "buy",
		Offset:         "open",
		LeverageRate:   1,
	})
	require.NoError(t, err, "FuturesPlaceTriggerOrder must not error")
	require.NotNil(t, resp, "FuturesPlaceTriggerOrder must return the order placed")
	t.Cleanup(func() {
		_, _ = e.FuturesCancelTriggerOrder(context.WithoutCancel(t.Context()), currency.BTC, resp.OrderIDString)
	})
	return resp
}

func TestFuturesAuthenticatedHTTPRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		path         string
		statusCode   int
		body         string
		unauthorised bool
		nilResult    bool
		expected     []error
	}{
		{name: "negative V5 code", path: "/v5/test", statusCode: http.StatusOK, body: `{"code":-1,"message":"negative failure","data":[]}`, expected: []error{request.ErrAuthRequestFailed}},
		{name: "V3 failure", path: "/api/v3/contract_hisorders", statusCode: http.StatusOK, body: `{"code":403,"msg":"incorrect key","data":""}`, expected: []error{request.ErrAuthRequestFailed}},
		{name: "V3 success", path: "/api/v3/contract_hisorders", statusCode: http.StatusOK, body: `{"code":200,"msg":"","data":[]}`},
		{name: "authentication required", statusCode: http.StatusOK, unauthorised: true, expected: []error{exchange.ErrAuthenticationSupportNotEnabled}},
		{name: "empty data", statusCode: http.StatusOK, body: `{"status":"ok","data":[],"ts":1604312615051}`},
		{name: "no content without result", statusCode: http.StatusNoContent, nilResult: true},
		{name: "no content with result", statusCode: http.StatusNoContent, expected: []error{errExpectedResponseBody, request.ErrAuthRequestFailed}},
		{name: "unexpected response without result", statusCode: http.StatusOK, body: `{"code":200,"msg":"","data":[]}`, nilResult: true, expected: []error{errUnexpectedResponseBody, request.ErrAuthRequestFailed}},
		{name: "API error without result", statusCode: http.StatusOK, body: `{"status":"error","err_code":1001,"err_msg":"invalid request"}`, nilResult: true, expected: []error{request.ErrAuthRequestFailed}},
		{name: "API error without message", statusCode: http.StatusOK, body: `{"status":"error","err_code":1001}`, expected: []error{request.ErrAuthRequestFailed}},
		{name: "HTTP forbidden", statusCode: http.StatusForbidden, body: `{"status":"error","err_msg":"forbidden"}`, expected: []error{request.ErrBadStatus, request.ErrAuthRequestFailed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := tc.path
			if path == "" {
				path = "/private"
			}
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, path, r.URL.Path, "request path should match")
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"), "request content type should match")
				w.WriteHeader(tc.statusCode)
				_, err := w.Write([]byte(tc.body))
				assert.NoError(t, err, "Write should not error")
			}))
			if tc.unauthorised {
				ex.API.AuthenticatedSupport = false
				ex.API.AuthenticatedWebsocketSupport = false
			}
			response := new(DataResponse[[]FuturesFinancialRecordResponse])
			var result any = response
			if tc.nilResult {
				result = nil
			}
			err := ex.FuturesAuthenticatedHTTPRequest(t.Context(), exchange.RestFutures, http.MethodPost, path, nil, nil, result)
			for _, expected := range tc.expected {
				assert.ErrorIs(t, err, expected, "FuturesAuthenticatedHTTPRequest should return the expected error")
			}
			if len(tc.expected) != 0 {
				require.Error(t, err, "FuturesAuthenticatedHTTPRequest must return an error")
				return
			}
			require.NoError(t, err, "FuturesAuthenticatedHTTPRequest must not error")
			if result != nil {
				assert.Empty(t, response.Data, "empty data should produce an empty result")
			}
		})
	}
}

func TestAddV3HistoryTimeRange(t *testing.T) {
	t.Parallel()
	req := make(map[string]any)
	err := addV3HistoryTimeRange(req, 2)
	require.NoError(t, err, "addV3HistoryTimeRange must accept a two-day lookback")
	startTime, ok := req["start_time"].(int64)
	require.True(t, ok, "start time must be set")
	endTime, ok := req["end_time"].(int64)
	require.True(t, ok, "end time must be set")
	assert.Greater(t, endTime, startTime, "end time should be after start time")
	assert.InDelta(t, int64(48*time.Hour/time.Millisecond), endTime-startTime, float64(time.Minute/time.Millisecond), "lookback should cover 48 hours")

	emptyReq := make(map[string]any)
	require.NoError(t, addV3HistoryTimeRange(emptyReq, 0), "addV3HistoryTimeRange must accept a zero lookback")
	assert.Empty(t, emptyReq, "zero lookback should not set a time range")
	require.ErrorIs(t, addV3HistoryTimeRange(make(map[string]any), 3), errInvalidLookbackDays, "addV3HistoryTimeRange must reject lookbacks over two days")
}

func TestFormatFuturesOrderStatuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		statuses    []order.Status
		expected    string
		expectedErr error
	}{
		{name: "empty", expected: "0"},
		{name: "single", statuses: []order.Status{order.Active}, expected: "3"},
		{name: "multiple", statuses: []order.Status{order.PartiallyCancelled, order.Active}, expected: "5,3"},
		{name: "invalid", statuses: []order.Status{order.Rejected}, expectedErr: errInvalidOrderStatus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			actual, err := formatFuturesOrderStatuses(tc.statuses)
			if tc.expectedErr != nil {
				require.ErrorIs(t, err, tc.expectedErr, "formatFuturesOrderStatuses must return the expected error")
				assert.Contains(t, err.Error(), tc.statuses[0].String(), "error should include the invalid status")
				return
			}
			require.NoError(t, err, "formatFuturesOrderStatuses must not error")
			assert.Equal(t, tc.expected, actual, "formatted statuses should match")
		})
	}
}

func TestSetFuturesHistoryWindow(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1604966400000)
	for _, tc := range []struct {
		name       string
		start, end time.Time
		exp        map[string]any
		err        error
	}{
		{name: "no window", exp: map[string]any{}},
		{name: "start only", start: start, exp: map[string]any{"start_time": int64(1604966400000)}},
		{name: "end only", end: start, exp: map[string]any{"end_time": int64(1604966400000)}},
		{name: "longest window", start: start, end: start.Add(futuresHistoryWindowMaximum), exp: map[string]any{"start_time": int64(1604966400000), "end_time": int64(1605139200000)}},
		{name: "window too long", start: start, end: start.Add(futuresHistoryWindowMaximum + time.Millisecond), err: errHistoryTimeRangeExceeded},
		{name: "start after end", start: start.Add(time.Millisecond), end: start, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := make(map[string]any)
			err := setFuturesHistoryWindow(body, tc.start, tc.end)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "setFuturesHistoryWindow must reject the window")
				return
			}
			require.NoError(t, err, "setFuturesHistoryWindow must not error")
			assert.Equal(t, tc.exp, body, "setFuturesHistoryWindow should set the window's bounds")
		})
	}
}

func TestSetFuturesHistoryPaging(t *testing.T) {
	t.Parallel()
	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		body := make(map[string]any)
		setFuturesHistoryPaging(body, "", 0, 0)
		assert.Equal(t, map[string]any{"direct": pageDirectionNext}, body, "setFuturesHistoryPaging should page forwards by default")
	})
	t.Run("every parameter", func(t *testing.T) {
		t.Parallel()
		body := make(map[string]any)
		setFuturesHistoryPaging(body, "prev", 11, 50)
		assert.Equal(t, map[string]any{"direct": "prev", "from_id": uint64(11), "limit": uint64(50)}, body, "setFuturesHistoryPaging should set every parameter given")
	})
}

func TestParseFuturesClientOrderID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, id string
		exp      uint64
		err      error
	}{
		{name: "minimum", id: "1", exp: 1},
		{name: "maximum", id: "9223372036854775807", exp: 9223372036854775807},
		{name: "zero", id: "0", err: errInvalidClientOrderID},
		{name: "negative", id: "-1", err: errInvalidClientOrderID},
		{name: "overflow", id: "9223372036854775808", err: errInvalidClientOrderID},
		{name: "not a number", id: "invalid", err: errInvalidClientOrderID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id, err := parseFuturesClientOrderID(tc.id)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "parseFuturesClientOrderID must reject an ID outside the range HTX takes")
				return
			}
			require.NoError(t, err, "parseFuturesClientOrderID must not error")
			assert.Equal(t, tc.exp, id, "parseFuturesClientOrderID should keep the ID's every digit")
		})
	}
}

func TestFuturesContractParams(t *testing.T) {
	t.Parallel()
	t.Run("invalid contract type", func(t *testing.T) {
		t.Parallel()
		_, err := e.futuresContractParams(currency.BTC, "fortnight", currency.EMPTYPAIR)
		require.ErrorIs(t, err, errInvalidContractType, "futuresContractParams must reject an unknown contract type")
	})
	t.Run("every parameter", func(t *testing.T) {
		t.Parallel()
		params, err := e.futuresContractParams(currency.NewCode("btc"), "This_Week", recordedDeliveryContract)
		require.NoError(t, err, "futuresContractParams must not error")
		assert.Equal(t, "contract_code=BTC261127&contract_type=this_week&symbol=BTC", params.Encode(), "futuresContractParams should format every parameter as HTX takes it")
	})
	t.Run("no parameters", func(t *testing.T) {
		t.Parallel()
		params, err := e.futuresContractParams(currency.EMPTYCODE, "", currency.EMPTYPAIR)
		require.NoError(t, err, "futuresContractParams must not error")
		assert.Empty(t, params, "futuresContractParams should leave out every unset parameter")
	})
}

func TestFuturesGetContractInfo(t *testing.T) {
	t.Parallel()
	t.Run("invalid contract type", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetContractInfo(t.Context(), currency.BTC, "fortnight", currency.EMPTYPAIR)
		require.ErrorIs(t, err, errInvalidContractType, "FuturesGetContractInfo must reject an unknown contract type")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetContractInfo(t.Context(), currency.EMPTYCODE, "", currency.EMPTYPAIR)
		require.NoError(t, err, "FuturesGetContractInfo must not error")
		if mockTests {
			exp := []FuturesContractInfoResponse{
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261127",
					ContractType:   "this_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1795766400, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261204",
					ContractType:   "next_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1796371200, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261225",
					ContractType:   "quarter",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1798185600, 0)),
					CreateDate:     types.Time(time.Date(2026, time.September, 11, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.ETH,
					ContractCode:   "ETH261127",
					ContractType:   "this_week",
					ContractSize:   10,
					PriceTick:      0.001,
					DeliveryDate:   types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1795766400, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"new",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.ETH,
					ContractCode:   "ETH261204",
					ContractType:   "next_week",
					ContractSize:   10,
					PriceTick:      0.001,
					DeliveryDate:   types.Time(time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1796371200, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"new",
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetContractInfo should decode every contract")
			return
		}
		assert.Greater(t, len(result), 1, "FuturesGetContractInfo should return every contract")
	})
	t.Run("underlying", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetContractInfo(t.Context(), currency.BTC, "", currency.EMPTYPAIR)
		require.NoError(t, err, "FuturesGetContractInfo must not error")
		if mockTests {
			exp := []FuturesContractInfoResponse{
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261127",
					ContractType:   "this_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1795766400, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261204",
					ContractType:   "next_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1796371200, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261225",
					ContractType:   "quarter",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1798185600, 0)),
					CreateDate:     types.Time(time.Date(2026, time.September, 11, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetContractInfo should decode the underlying's contracts")
			return
		}
		require.NotEmpty(t, result, "FuturesGetContractInfo must return the underlying's contracts")
		for i := range result {
			assert.Truef(t, result[i].Symbol.Equal(currency.BTC), "FuturesGetContractInfo should return BTC contracts only, not %s", result[i].Symbol)
		}
	})
	t.Run("contract type", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetContractInfo(t.Context(), currency.BTC, "this_week", currency.EMPTYPAIR)
		require.NoError(t, err, "FuturesGetContractInfo must not error")
		if mockTests {
			exp := []FuturesContractInfoResponse{
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261127",
					ContractType:   "this_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1795766400, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetContractInfo should decode the contract type's contract")
			return
		}
		require.Len(t, result, 1, "FuturesGetContractInfo must return the requested contract type only")
		assert.Equal(t, "this_week", result[0].ContractType, "FuturesGetContractInfo should return the requested contract type")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		code := deliveryContract(t)
		result, err := e.FuturesGetContractInfo(t.Context(), currency.EMPTYCODE, "", code)
		require.NoError(t, err, "FuturesGetContractInfo must not error")
		if mockTests {
			exp := []FuturesContractInfoResponse{
				{
					Symbol:         currency.BTC,
					ContractCode:   "BTC261127",
					ContractType:   "this_week",
					ContractSize:   100,
					PriceTick:      0.01,
					DeliveryDate:   types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:   types.Time(time.Unix(1795766400, 0)),
					CreateDate:     types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus: 1,
					SettlementTime: types.Time(time.Unix(1795420800, 0)),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetContractInfo should decode the contract")
			return
		}
		require.Len(t, result, 1, "FuturesGetContractInfo must return the requested contract only")
		assert.Equal(t, "BTC"+code.Quote.String(), result[0].ContractCode, "FuturesGetContractInfo should return the requested contract")
	})
}

func TestFuturesIndexPriceInfo(t *testing.T) {
	t.Parallel()
	result, err := e.FuturesIndexPriceInfo(t.Context(), currency.BTC)
	require.NoError(t, err, "FuturesIndexPriceInfo must not error")
	if mockTests {
		exp := []FuturesIndexPriceResponse{
			{
				Symbol:         currency.BTC,
				IndexPrice:     61309.7975,
				IndexTimestamp: types.Time(time.UnixMilli(1795407673859)),
			},
		}
		assert.Equal(t, exp, result, "FuturesIndexPriceInfo should decode the underlying's index price")
		return
	}
	require.Len(t, result, 1, "FuturesIndexPriceInfo must return the requested underlying only")
	assert.Positive(t, result[0].IndexPrice, "FuturesIndexPriceInfo should return a positive index price")
}

func TestFuturesContractPriceLimitations(t *testing.T) {
	t.Parallel()
	t.Run("invalid contract type", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesContractPriceLimitations(t.Context(), currency.BTC, "fortnight", currency.EMPTYPAIR)
		require.ErrorIs(t, err, errInvalidContractType, "FuturesContractPriceLimitations must reject an unknown contract type")
	})
	t.Run("contract type", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesContractPriceLimitations(t.Context(), currency.BTC, "this_week", currency.EMPTYPAIR)
		require.NoError(t, err, "FuturesContractPriceLimitations must not error")
		if mockTests {
			exp := []FuturesPriceLimitResponse{
				{
					Symbol:       currency.BTC,
					ContractCode: "BTC261127",
					ContractType: "this_week",
					HighLimit:    62577.81,
					LowLimit:     60123.79,
				},
			}
			assert.Equal(t, exp, result, "FuturesContractPriceLimitations should decode the contract type's limits")
			return
		}
		require.Len(t, result, 1, "FuturesContractPriceLimitations must return the requested contract type only")
		assert.Equal(t, "this_week", result[0].ContractType, "FuturesContractPriceLimitations should return the requested contract type")
		assert.Greater(t, result[0].HighLimit, result[0].LowLimit, "FuturesContractPriceLimitations should return a high limit above the low limit")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		code := deliveryContract(t)
		result, err := e.FuturesContractPriceLimitations(t.Context(), currency.EMPTYCODE, "", code)
		require.NoError(t, err, "FuturesContractPriceLimitations must not error")
		if mockTests {
			exp := []FuturesPriceLimitResponse{
				{
					Symbol:       currency.BTC,
					ContractCode: "BTC261127",
					ContractType: "this_week",
					HighLimit:    62577.8,
					LowLimit:     60123.78,
				},
			}
			assert.Equal(t, exp, result, "FuturesContractPriceLimitations should decode the contract's limits")
			return
		}
		require.Len(t, result, 1, "FuturesContractPriceLimitations must return the requested contract only")
		assert.Equal(t, "BTC"+code.Quote.String(), result[0].ContractCode, "FuturesContractPriceLimitations should return the requested contract")
	})
}

func TestFuturesContractOpenInterest(t *testing.T) {
	t.Parallel()
	t.Run("invalid contract type", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesContractOpenInterest(t.Context(), currency.BTC, "fortnight", currency.EMPTYPAIR)
		require.ErrorIs(t, err, errInvalidContractType, "FuturesContractOpenInterest must reject an unknown contract type")
	})
	t.Run("alias HTX does not list", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/v1/contract_contract_info", r.URL.Path, "FuturesContractOpenInterest should only fetch the contracts to resolve the alias")
			_, err := w.Write([]byte(`{"status":"ok","data":[{"symbol":"BTC","contract_code":"BTC261127","contract_type":"this_week","contract_status":1,"delivery_time":"1795766400000"}],"ts":1795162900000}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.FuturesContractOpenInterest(t.Context(), currency.EMPTYCODE, "", currency.NewPair(currency.BTC, currency.NewCode("NQ")))
		require.ErrorIs(t, err, errInvalidContractType, "FuturesContractOpenInterest must reject an alias HTX does not list")
	})
	t.Run("contract type", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesContractOpenInterest(t.Context(), currency.BTC, "this_week", currency.EMPTYPAIR)
		require.NoError(t, err, "FuturesContractOpenInterest must not error")
		if mockTests {
			exp := []FuturesOpenInterestResponse{
				{
					Symbol:        currency.BTC,
					ContractType:  "this_week",
					ContractCode:  "BTC261127",
					Volume:        112,
					Amount:        0.18241651390640892,
					TradeAmount:   6.595802905869048,
					TradeVolume:   3994,
					TradeTurnover: 399400,
				},
			}
			assert.Equal(t, exp, result, "FuturesContractOpenInterest should decode the contract type's open interest")
			return
		}
		require.Len(t, result, 1, "FuturesContractOpenInterest must return the requested contract type only")
		assert.Equal(t, "this_week", result[0].ContractType, "FuturesContractOpenInterest should return the requested contract type")
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := newTestExchange(t).FuturesContractOpenInterest(t.Context(), currency.EMPTYCODE, "", btccwPair)
		require.NoError(t, err, "FuturesContractOpenInterest must not error")
		if mockTests {
			exp := []FuturesOpenInterestResponse{
				{
					Symbol:        currency.BTC,
					ContractType:  "this_week",
					ContractCode:  "BTC261127",
					Volume:        112,
					Amount:        0.18241651390640892,
					TradeAmount:   6.595802905869048,
					TradeVolume:   3994,
					TradeTurnover: 399400,
				},
			}
			assert.Equal(t, exp, result, "FuturesContractOpenInterest should decode the open interest of the contract the alias stands for")
			return
		}
		require.Len(t, result, 1, "FuturesContractOpenInterest must return the contract the alias stands for only")
		assert.Equal(t, "this_week", result[0].ContractType, "FuturesContractOpenInterest should return the current week's contract")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		code := deliveryContract(t)
		result, err := e.FuturesContractOpenInterest(t.Context(), currency.EMPTYCODE, "", code)
		require.NoError(t, err, "FuturesContractOpenInterest must not error")
		if mockTests {
			exp := []FuturesOpenInterestResponse{
				{
					Symbol:        currency.BTC,
					ContractType:  "this_week",
					ContractCode:  "BTC261127",
					Volume:        112,
					Amount:        0.18241651390640892,
					TradeAmount:   6.595802905869048,
					TradeVolume:   3994,
					TradeTurnover: 399400,
				},
			}
			assert.Equal(t, exp, result, "FuturesContractOpenInterest should decode the contract's open interest")
			return
		}
		require.Len(t, result, 1, "FuturesContractOpenInterest must return the requested contract only")
		assert.Equal(t, "BTC"+code.Quote.String(), result[0].ContractCode, "FuturesContractOpenInterest should return the requested contract")
	})
}

func TestFuturesGetEstimatedDeliveryPrice(t *testing.T) {
	t.Parallel()
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetEstimatedDeliveryPrice(t.Context(), currency.EMPTYCODE)
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesGetEstimatedDeliveryPrice must require an underlying")
	})
	t.Run("underlying", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetEstimatedDeliveryPrice(t.Context(), currency.BTC)
		require.NoError(t, err, "FuturesGetEstimatedDeliveryPrice must not error")
		require.NotNil(t, result, "FuturesGetEstimatedDeliveryPrice must return the estimate")
		if mockTests {
			exp := &FuturesEstimatedDeliveryPriceResponse{
				DeliveryPrice: 61740.36881816917,
			}
			assert.Equal(t, exp, result, "FuturesGetEstimatedDeliveryPrice should decode the estimate")
			return
		}
		assert.Positive(t, result.DeliveryPrice, "FuturesGetEstimatedDeliveryPrice should return a positive price")
	})
}

func TestFuturesGetMarketDepth(t *testing.T) {
	t.Parallel()
	t.Run("no contract", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetMarketDepth(t.Context(), currency.EMPTYPAIR, "step0")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "FuturesGetMarketDepth must require a contract")
	})
	t.Run("no depth type", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetMarketDepth(t.Context(), btccwPair, "")
		require.ErrorIs(t, err, errDepthTypeUnset, "FuturesGetMarketDepth must require a depth type")
	})
	t.Run("unaggregated", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetMarketDepth(t.Context(), btccwPair, "step0")
		require.NoError(t, err, "FuturesGetMarketDepth must not error")
		require.NotNil(t, result, "FuturesGetMarketDepth must return the order book")
		if mockTests {
			exp := &FuturesMarketDepthResponse{
				Asks: orderbook.LevelsArrayPriceAmount{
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
				Bids: orderbook.LevelsArrayPriceAmount{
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
				Channel:   "market.BTC_CW.depth.step0",
				ID:        1795408301,
				MRID:      264800062056253,
				Timestamp: types.Time(time.UnixMilli(1795408301330)),
				Version:   1795408301,
			}
			assert.Equal(t, exp, result, "FuturesGetMarketDepth should decode the unaggregated order book")
			return
		}
		assert.Equal(t, "market.BTC_CW.depth.step0", result.Channel, "FuturesGetMarketDepth should return the requested contract's book")
		assert.NotEmpty(t, result.Bids, "FuturesGetMarketDepth should return bids")
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetMarketDepth(t.Context(), btccwPair, "step5")
		require.NoError(t, err, "FuturesGetMarketDepth must not error")
		require.NotNil(t, result, "FuturesGetMarketDepth must return the order book")
		if mockTests {
			exp := &FuturesMarketDepthResponse{
				Asks: orderbook.LevelsArrayPriceAmount{
					{
						Amount: 3,
						Price:  61485.2,
					},
					{
						Amount: 2,
						Price:  61711.4,
					},
					{
						Amount: 9,
						Price:  61711.7,
					},
					{
						Amount: 1,
						Price:  61712,
					},
					{
						Amount: 1,
						Price:  61712.3,
					},
				},
				Bids: orderbook.LevelsArrayPriceAmount{
					{
						Amount: 2,
						Price:  61111.1,
					},
					{
						Amount: 1,
						Price:  61110.8,
					},
					{
						Amount: 1,
						Price:  61110.5,
					},
					{
						Amount: 1,
						Price:  61110.1,
					},
					{
						Amount: 1,
						Price:  61109.8,
					},
				},
				Channel:   "market.BTC_CW.depth.step5",
				ID:        1795407676,
				MRID:      264800062020193,
				Timestamp: types.Time(time.UnixMilli(1795407676611)),
				Version:   1795407676,
			}
			assert.Equal(t, exp, result, "FuturesGetMarketDepth should decode the order book")
			return
		}
		assert.Equal(t, "market.BTC_CW.depth.step5", result.Channel, "FuturesGetMarketDepth should return the requested contract's book")
		require.NotEmpty(t, result.Bids, "FuturesGetMarketDepth must return bids")
		require.NotEmpty(t, result.Asks, "FuturesGetMarketDepth must return asks")
		assert.Less(t, result.Bids[0].Price, result.Asks[0].Price, "FuturesGetMarketDepth should return a best bid below the best ask")
	})
}

func TestFuturesGetKline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesKlineRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract", req: &FuturesKlineRequest{Period: "5min"}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", req: &FuturesKlineRequest{Symbol: btccwPair, Period: "invalid"}, err: common.ErrInvalidPeriod},
		{name: "start only", req: &FuturesKlineRequest{Symbol: btccwPair, Period: "5min", StartTime: time.Unix(1795400000, 0)}, err: common.ErrDateUnset},
		{name: "start after end", req: &FuturesKlineRequest{Symbol: btccwPair, Period: "5min", StartTime: time.Unix(1795400001, 0), EndTime: time.Unix(1795400000, 0)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetKline(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesGetKline must reject an invalid request")
		})
	}
	t.Run("latest candles", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetKline(t.Context(), &FuturesKlineRequest{Symbol: btccwPair, Period: "5min", Size: 5})
		require.NoError(t, err, "FuturesGetKline must not error")
		if mockTests {
			exp := []FuturesKlineResponse{
				{
					IDTimestamp: types.Time(time.Unix(1795406400, 0)),
					Open:        61228.05,
					Close:       61271.05,
					High:        61341.91,
					Low:         61200.05,
					Amount:      0.026117896536784053,
					Volume:      16,
					Count:       6,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406700, 0)),
					Open:        61234.05,
					Close:       61263.45,
					High:        61263.45,
					Low:         61029.84,
					Amount:      0.029414079548312273,
					Volume:      18,
					Count:       5,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407000, 0)),
					Open:        61229.05,
					Close:       61368.05,
					High:        61368.05,
					Low:         61188.77,
					Amount:      0.01631904861201375,
					Volume:      10,
					Count:       5,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407300, 0)),
					Open:        61336.05,
					Close:       61304.65,
					High:        61336.05,
					Low:         61164.47,
					Amount:      0.022851176711476302,
					Volume:      14,
					Count:       4,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407600, 0)),
					Open:        61397.95,
					Close:       61397.95,
					High:        61397.95,
					Low:         61397.95,
					Amount:      0.0065148754966574615,
					Volume:      4,
					Count:       1,
				},
			}
			assert.Equal(t, exp, result, "FuturesGetKline should decode the latest candles")
			return
		}
		require.Len(t, result, 5, "FuturesGetKline must return the candles requested")
		assert.Positive(t, result[0].Close, "FuturesGetKline should return a positive close")
	})
	t.Run("window", func(t *testing.T) {
		t.Parallel()
		start, end := time.Unix(1795400100, 0), time.Unix(1795401000, 0)
		if !mockTests {
			end = time.Now().Truncate(5 * time.Minute)
			start = end.Add(-15 * time.Minute)
		}
		result, err := e.FuturesGetKline(t.Context(), &FuturesKlineRequest{Symbol: btccwPair, Period: "5min", StartTime: start, EndTime: end})
		require.NoError(t, err, "FuturesGetKline must not error")
		if mockTests {
			exp := []FuturesKlineResponse{
				{
					IDTimestamp: types.Time(time.Unix(1795400100, 0)),
					Open:        60807.08,
					Close:       60784.47,
					High:        60839.42,
					Low:         60671.37,
					Amount:      0.02304372659926273,
					Volume:      14,
					Count:       5,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795400400, 0)),
					Open:        60629.3,
					Close:       60715.25,
					High:        60796,
					Low:         60629.3,
					Amount:      0.01646626225789026,
					Volume:      10,
					Count:       4,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795400700, 0)),
					Open:        60724.05,
					Close:       60760.06,
					High:        60846.78,
					Low:         60572.81,
					Amount:      0.019759204065357937,
					Volume:      12,
					Count:       4,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795401000, 0)),
					Open:        60787.34,
					Close:       60853.99,
					High:        60853.99,
					Low:         60674.9,
					Amount:      0.02961271180230088,
					Volume:      18,
					Count:       5,
				},
			}
			assert.Equal(t, exp, result, "FuturesGetKline should decode the window's candles")
			return
		}
		require.Len(t, result, 4, "FuturesGetKline must return the window's candles, both bounds included")
		assert.Equal(t, start, result[0].IDTimestamp.Time(), "FuturesGetKline should start at the window's start")
	})
}

func TestFuturesGetMarketOverview(t *testing.T) {
	t.Parallel()
	t.Run("no contract", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetMarketOverview(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "FuturesGetMarketOverview must require a contract")
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetMarketOverview(t.Context(), btccwPair)
		require.NoError(t, err, "FuturesGetMarketOverview must not error")
		require.NotNil(t, result, "FuturesGetMarketOverview must return the summary")
		if mockTests {
			exp := &FuturesMarketOverviewResponse{
				ID:     1795407677,
				Amount: types.Number(6.595802905869048),
				Ask: []float64{
					61711.68,
					6,
				},
				Bid: []float64{
					61111.12,
					1,
				},
				Open:      types.Number(60883.85),
				Close:     types.Number(61397.95),
				High:      types.Number(61749.85),
				Low:       types.Number(60367.43),
				Count:     1415,
				Volume:    types.Number(3994),
				Timestamp: types.Time(time.UnixMilli(1795407677610)),
			}
			assert.Equal(t, exp, result, "FuturesGetMarketOverview should decode the summary")
			return
		}
		assert.Positive(t, result.Close.Float64(), "FuturesGetMarketOverview should return a positive close")
		assert.Len(t, result.Bid, 2, "FuturesGetMarketOverview should return the best bid's price and size")
	})
}

func TestFuturesLastTrade(t *testing.T) {
	t.Parallel()
	t.Run("no contract", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesLastTrade(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "FuturesLastTrade must require a contract")
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesLastTrade(t.Context(), btccwPair)
		require.NoError(t, err, "FuturesLastTrade must not error")
		require.NotNil(t, result, "FuturesLastTrade must return the latest trades")
		if mockTests {
			exp := &FuturesTradeBatchResponse{
				ID:        1795407677905,
				Timestamp: types.Time(time.UnixMilli(1795407677905)),
				Trades: []FuturesTrade{
					{
						ID:        2648000620173910000,
						Timestamp: types.Time(time.UnixMilli(1795407633908)),
						Symbol:    "BTC_CW",
						Direction: "sell",
						Price:     types.Number(61397.95),
						Amount:    types.Number(4),
						Quantity:  types.Number(0.0065148754966574615),
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesLastTrade should decode the latest trades")
			return
		}
		require.NotEmpty(t, result.Trades, "FuturesLastTrade must return a trade")
		assert.Equal(t, "BTC_CW", result.Trades[0].Symbol, "FuturesLastTrade should return the requested contract's trade")
	})
}

func TestFuturesRequestPublicBatchTrades(t *testing.T) {
	t.Parallel()
	t.Run("no contract", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesRequestPublicBatchTrades(t.Context(), currency.EMPTYPAIR, 5)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "FuturesRequestPublicBatchTrades must require a contract")
	})
	for _, tc := range []struct {
		name string
		size uint64
	}{
		{name: "size zero"},
		{name: "size above the maximum", size: futuresMarketHistoryMaximum + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesRequestPublicBatchTrades(t.Context(), btccwPair, tc.size)
			require.ErrorIs(t, err, errInvalidSize, "FuturesRequestPublicBatchTrades must reject a size outside 1 to 2000")
		})
	}
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesRequestPublicBatchTrades(t.Context(), btccwPair, 5)
		require.NoError(t, err, "FuturesRequestPublicBatchTrades must not error")
		if mockTests {
			exp := []FuturesTradeBatchResponse{
				{
					ID:        264800061999114,
					Timestamp: types.Time(time.UnixMilli(1795407341698)),
					Trades: []FuturesTrade{
						{
							ID:        2648000619991140000,
							Timestamp: types.Time(time.UnixMilli(1795407341698)),
							Direction: "sell",
							Price:     types.Number(61336.05),
							Amount:    types.Number(4),
							Quantity:  types.Number(0.0065214502727188985),
						},
					},
				},
				{
					ID:        264800062002992,
					Timestamp: types.Time(time.UnixMilli(1795407409343)),
					Trades: []FuturesTrade{
						{
							ID:        2648000620029920000,
							Timestamp: types.Time(time.UnixMilli(1795407409343)),
							Direction: "buy",
							Price:     types.Number(61252.15),
							Amount:    types.Number(2),
							Quantity:  types.Number(0.003265191507563408),
						},
					},
				},
				{
					ID:        264800062006763,
					Timestamp: types.Time(time.UnixMilli(1795407470023)),
					Trades: []FuturesTrade{
						{
							ID:        2648000620067630000,
							Timestamp: types.Time(time.UnixMilli(1795407470023)),
							Direction: "buy",
							Price:     types.Number(61164.47),
							Amount:    types.Number(4),
							Quantity:  types.Number(0.0065397443973601015),
						},
					},
				},
				{
					ID:        264800062012208,
					Timestamp: types.Time(time.UnixMilli(1795407552342)),
					Trades: []FuturesTrade{
						{
							ID:        2648000620122080000,
							Timestamp: types.Time(time.UnixMilli(1795407552342)),
							Direction: "buy",
							Price:     types.Number(61304.65),
							Amount:    types.Number(4),
							Quantity:  types.Number(0.006524790533833894),
						},
					},
				},
				{
					ID:        264800062017391,
					Timestamp: types.Time(time.UnixMilli(1795407633908)),
					Trades: []FuturesTrade{
						{
							ID:        2648000620173910000,
							Timestamp: types.Time(time.UnixMilli(1795407633908)),
							Direction: "sell",
							Price:     types.Number(61397.95),
							Amount:    types.Number(4),
							Quantity:  types.Number(0.0065148754966574615),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesRequestPublicBatchTrades should decode the trades")
			return
		}
		require.NotEmpty(t, result, "FuturesRequestPublicBatchTrades must return trades")
		require.NotEmpty(t, result[0].Trades, "FuturesRequestPublicBatchTrades must return each batch's trades")
		assert.Positive(t, result[0].Trades[0].Price.Float64(), "FuturesRequestPublicBatchTrades should return a positive price")
	})
}

func TestFuturesQueryTieredAdjustmentFactor(t *testing.T) {
	t.Parallel()
	result, err := e.FuturesQueryTieredAdjustmentFactor(t.Context(), currency.BTC)
	require.NoError(t, err, "FuturesQueryTieredAdjustmentFactor must not error")
	if mockTests {
		exp := []FuturesTieredAdjustmentFactorResponse{
			{
				Symbol: currency.BTC,
				LeverageTiers: []FuturesLeverageAdjustmentFactors{
					{
						LeverageRate: 20,
						Ladders: []FuturesAdjustmentFactorLadder{
							{
								MaximumSize:  999,
								AdjustFactor: 0.1,
							},
							{
								Ladder:       1,
								MinimumSize:  1000,
								MaximumSize:  9999,
								AdjustFactor: 0.2,
							},
							{
								Ladder:       2,
								MinimumSize:  10000,
								MaximumSize:  49999,
								AdjustFactor: 0.28,
							},
							{
								Ladder:       3,
								MinimumSize:  50000,
								MaximumSize:  99999,
								AdjustFactor: 0.4,
							},
							{
								Ladder:       4,
								MinimumSize:  100000,
								AdjustFactor: 0.5,
							},
						},
					},
					{
						LeverageRate: 19,
						Ladders: []FuturesAdjustmentFactorLadder{
							{
								MaximumSize:  999,
								AdjustFactor: 0.05,
							},
							{
								Ladder:       1,
								MinimumSize:  1000,
								MaximumSize:  9999,
								AdjustFactor: 0.1,
							},
							{
								Ladder:       2,
								MinimumSize:  10000,
								MaximumSize:  49999,
								AdjustFactor: 0.14,
							},
							{
								Ladder:       3,
								MinimumSize:  50000,
								MaximumSize:  99999,
								AdjustFactor: 0.2,
							},
							{
								Ladder:       4,
								MinimumSize:  100000,
								AdjustFactor: 0.25,
							},
						},
					},
					{
						LeverageRate: 18,
						Ladders: []FuturesAdjustmentFactorLadder{
							{
								MaximumSize:  999,
								AdjustFactor: 0.05,
							},
							{
								Ladder:       1,
								MinimumSize:  1000,
								MaximumSize:  9999,
								AdjustFactor: 0.1,
							},
							{
								Ladder:       2,
								MinimumSize:  10000,
								MaximumSize:  49999,
								AdjustFactor: 0.14,
							},
							{
								Ladder:       3,
								MinimumSize:  50000,
								MaximumSize:  99999,
								AdjustFactor: 0.2,
							},
							{
								Ladder:       4,
								MinimumSize:  100000,
								AdjustFactor: 0.25,
							},
						},
					},
					{
						LeverageRate: 17,
						Ladders: []FuturesAdjustmentFactorLadder{
							{
								MaximumSize:  999,
								AdjustFactor: 0.05,
							},
							{
								Ladder:       1,
								MinimumSize:  1000,
								MaximumSize:  9999,
								AdjustFactor: 0.1,
							},
							{
								Ladder:       2,
								MinimumSize:  10000,
								MaximumSize:  49999,
								AdjustFactor: 0.14,
							},
							{
								Ladder:       3,
								MinimumSize:  50000,
								MaximumSize:  99999,
								AdjustFactor: 0.2,
							},
							{
								Ladder:       4,
								MinimumSize:  100000,
								AdjustFactor: 0.25,
							},
						},
					},
					{
						LeverageRate: 16,
						Ladders: []FuturesAdjustmentFactorLadder{
							{
								MaximumSize:  999,
								AdjustFactor: 0.05,
							},
							{
								Ladder:       1,
								MinimumSize:  1000,
								MaximumSize:  9999,
								AdjustFactor: 0.1,
							},
							{
								Ladder:       2,
								MinimumSize:  10000,
								MaximumSize:  49999,
								AdjustFactor: 0.14,
							},
							{
								Ladder:       3,
								MinimumSize:  50000,
								MaximumSize:  99999,
								AdjustFactor: 0.2,
							},
							{
								Ladder:       4,
								MinimumSize:  100000,
								AdjustFactor: 0.25,
							},
						},
					},
				},
			},
		}
		assert.Equal(t, exp, result, "FuturesQueryTieredAdjustmentFactor should decode the underlying's adjustment factors")
		return
	}
	require.Len(t, result, 1, "FuturesQueryTieredAdjustmentFactor must return the requested underlying only")
	require.NotEmpty(t, result[0].LeverageTiers, "FuturesQueryTieredAdjustmentFactor must return a leverage rate's ladders")
	assert.NotEmpty(t, result[0].LeverageTiers[0].Ladders, "FuturesQueryTieredAdjustmentFactor should return the leverage rate's ladders")
}

func TestFuturesQueryHisOpenInterest(t *testing.T) {
	t.Parallel()
	valid := FuturesHistoricalOpenInterestRequest{Symbol: currency.BTC, ContractType: "this_week", Period: "60min", Size: 3, AmountType: "cont"}
	for _, tc := range []struct {
		name   string
		update func(*FuturesHistoricalOpenInterestRequest)
		err    error
	}{
		{name: "no underlying", update: func(r *FuturesHistoricalOpenInterestRequest) { r.Symbol = currency.EMPTYCODE }, err: currency.ErrCurrencyCodeEmpty},
		{name: "no contract type", update: func(r *FuturesHistoricalOpenInterestRequest) { r.ContractType = "" }, err: errInvalidContractType},
		{name: "invalid contract type", update: func(r *FuturesHistoricalOpenInterestRequest) { r.ContractType = "fortnight" }, err: errInvalidContractType},
		{name: "invalid period", update: func(r *FuturesHistoricalOpenInterestRequest) { r.Period = "2min" }, err: common.ErrInvalidPeriod},
		{name: "size zero", update: func(r *FuturesHistoricalOpenInterestRequest) { r.Size = 0 }, err: errInvalidSize},
		{name: "size above the maximum", update: func(r *FuturesHistoricalOpenInterestRequest) { r.Size = 201 }, err: errInvalidSize},
		{name: "invalid amount type", update: func(r *FuturesHistoricalOpenInterestRequest) { r.AmountType = "lots" }, err: errInvalidAmountType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesQueryHisOpenInterest(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesQueryHisOpenInterest must reject an invalid request")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryHisOpenInterest(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesQueryHisOpenInterest must reject a nil request")
	})
	t.Run("contract type", func(t *testing.T) {
		t.Parallel()
		req := valid
		result, err := e.FuturesQueryHisOpenInterest(t.Context(), &req)
		require.NoError(t, err, "FuturesQueryHisOpenInterest must not error")
		require.NotNil(t, result, "FuturesQueryHisOpenInterest must return the open interest")
		if mockTests {
			exp := &FuturesHistoricalOpenInterestResponse{
				Symbol:       currency.BTC,
				ContractType: "this_week",
				Ticks: []FuturesOpenInterestTick{
					{
						Volume:     types.Number(120),
						AmountType: 1,
						Timestamp:  types.Time(time.Unix(1795406400, 0)),
					},
					{
						Volume:     types.Number(117),
						AmountType: 1,
						Timestamp:  types.Time(time.Unix(1795402800, 0)),
					},
					{
						Volume:     types.Number(116),
						AmountType: 1,
						Timestamp:  types.Time(time.Unix(1795399200, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesQueryHisOpenInterest should decode the open interest")
			return
		}
		assert.Equal(t, "this_week", result.ContractType, "FuturesQueryHisOpenInterest should return the requested contract type")
		assert.Len(t, result.Ticks, 3, "FuturesQueryHisOpenInterest should return the samples requested")
	})
}

func TestFuturesQuerySystemStatus(t *testing.T) {
	t.Parallel()
	result, err := e.FuturesQuerySystemStatus(t.Context(), currency.BTC)
	require.NoError(t, err, "FuturesQuerySystemStatus must not error")
	if mockTests {
		exp := []FuturesSystemStatusResponse{
			{
				Symbol:            currency.BTC,
				Open:              true,
				Close:             true,
				Cancel:            true,
				TransferIn:        true,
				TransferOut:       true,
				MasterTransferSub: true,
				SubTransferMaster: true,
			},
		}
		assert.Equal(t, exp, result, "FuturesQuerySystemStatus should decode the underlying's status")
		return
	}
	require.Len(t, result, 1, "FuturesQuerySystemStatus must return the requested underlying only")
	assert.True(t, result[0].Symbol.Equal(currency.BTC), "FuturesQuerySystemStatus should return the requested underlying")
}

func TestFuturesQueryTopAccountsRatio(t *testing.T) {
	t.Parallel()
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryTopAccountsRatio(t.Context(), currency.EMPTYCODE, "5min")
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesQueryTopAccountsRatio must require an underlying")
	})
	t.Run("invalid period", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryTopAccountsRatio(t.Context(), currency.BTC, "2min")
		require.ErrorIs(t, err, common.ErrInvalidPeriod, "FuturesQueryTopAccountsRatio must reject an invalid period")
	})
	t.Run("underlying", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesQueryTopAccountsRatio(t.Context(), currency.BTC, "5min")
		require.NoError(t, err, "FuturesQueryTopAccountsRatio must not error")
		require.NotNil(t, result, "FuturesQueryTopAccountsRatio must return the ratios")
		if mockTests {
			exp := &FuturesTopAccountsRatioResponse{
				Symbol: currency.BTC,
				Snapshots: []FuturesTopAccountsRatio{
					{
						BuyRatio:  0.375,
						SellRatio: 0.625,
						Timestamp: types.Time(time.Unix(1795398900, 0)),
					},
					{
						BuyRatio:  0.375,
						SellRatio: 0.625,
						Timestamp: types.Time(time.Unix(1795399200, 0)),
					},
					{
						BuyRatio:  0.375,
						SellRatio: 0.625,
						Timestamp: types.Time(time.Unix(1795399500, 0)),
					},
					{
						BuyRatio:  0.375,
						SellRatio: 0.625,
						Timestamp: types.Time(time.Unix(1795399800, 0)),
					},
					{
						BuyRatio:  0.375,
						SellRatio: 0.625,
						Timestamp: types.Time(time.Unix(1795400100, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesQueryTopAccountsRatio should decode the ratios")
			return
		}
		assert.True(t, result.Symbol.Equal(currency.BTC), "FuturesQueryTopAccountsRatio should return the requested underlying")
		require.NotEmpty(t, result.Snapshots, "FuturesQueryTopAccountsRatio must return a ratio")
		assert.False(t, result.Snapshots[0].Timestamp.Time().IsZero(), "FuturesQueryTopAccountsRatio should return each ratio's time")
	})
}

func TestFuturesQueryTopPositionsRatio(t *testing.T) {
	t.Parallel()
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryTopPositionsRatio(t.Context(), currency.EMPTYCODE, "5min")
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesQueryTopPositionsRatio must require an underlying")
	})
	t.Run("invalid period", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryTopPositionsRatio(t.Context(), currency.BTC, "2min")
		require.ErrorIs(t, err, common.ErrInvalidPeriod, "FuturesQueryTopPositionsRatio must reject an invalid period")
	})
	t.Run("underlying", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesQueryTopPositionsRatio(t.Context(), currency.BTC, "5min")
		require.NoError(t, err, "FuturesQueryTopPositionsRatio must not error")
		require.NotNil(t, result, "FuturesQueryTopPositionsRatio must return the ratios")
		if mockTests {
			exp := &FuturesTopPositionsRatioResponse{
				Symbol: currency.BTC,
				Snapshots: []FuturesTopPositionsRatio{
					{
						BuyRatio:  0.5,
						SellRatio: 0.5,
						Timestamp: types.Time(time.Unix(1795398900, 0)),
					},
					{
						BuyRatio:  0.5,
						SellRatio: 0.5,
						Timestamp: types.Time(time.Unix(1795399200, 0)),
					},
					{
						BuyRatio:  0.5,
						SellRatio: 0.5,
						Timestamp: types.Time(time.Unix(1795399500, 0)),
					},
					{
						BuyRatio:  0.5,
						SellRatio: 0.5,
						Timestamp: types.Time(time.Unix(1795399800, 0)),
					},
					{
						BuyRatio:  0.5,
						SellRatio: 0.5,
						Timestamp: types.Time(time.Unix(1795400100, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesQueryTopPositionsRatio should decode the ratios")
			return
		}
		assert.True(t, result.Symbol.Equal(currency.BTC), "FuturesQueryTopPositionsRatio should return the requested underlying")
		require.NotEmpty(t, result.Snapshots, "FuturesQueryTopPositionsRatio must return a ratio")
		assert.False(t, result.Snapshots[0].Timestamp.Time().IsZero(), "FuturesQueryTopPositionsRatio should return each ratio's time")
	})
}

func TestFuturesLiquidationOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesLiquidationOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesLiquidationOrdersRequest{TradeType: "all"}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid trade type", req: &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "filled"}, err: errInvalidTradeType},
		{name: "start after end", req: &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "all", StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesLiquidationOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesLiquidationOrders must reject an invalid request")
		})
	}
	assertLive := func(t *testing.T, result []FuturesLiquidationOrderResponse) {
		t.Helper()
		for i := range result {
			assert.Truef(t, result[i].Symbol.Equal(currency.BTC), "FuturesLiquidationOrders should return BTC orders only, not %s", result[i].Symbol)
		}
	}
	t.Run("latest", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesLiquidationOrders(t.Context(), &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "all"})
		require.NoError(t, err, "FuturesLiquidationOrders must not error")
		if mockTests {
			exp := []FuturesLiquidationOrderResponse{
				{
					QueryID:      158741427683,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       6,
					Amount:       0.01078301610541964,
					Price:        55643.05887463478,
					CreatedAt:    types.Time(time.UnixMilli(1795235111286)),
				},
			}
			assert.Equal(t, exp, result, "FuturesLiquidationOrders should decode the latest liquidation orders")
			return
		}
		assertLive(t, result)
	})
	t.Run("window", func(t *testing.T) {
		t.Parallel()
		req := &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "all", StartTime: time.UnixMilli(1795230000000), EndTime: time.UnixMilli(1795240000000)}
		if !mockTests {
			req.EndTime = time.Now()
			req.StartTime = req.EndTime.Add(-24 * time.Hour)
		}
		result, err := e.FuturesLiquidationOrders(t.Context(), req)
		require.NoError(t, err, "FuturesLiquidationOrders must not error")
		if mockTests {
			exp := []FuturesLiquidationOrderResponse{
				{
					QueryID:      158741050735,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       11,
					Amount:       0.01930953923048206,
					Price:        56966.66227351188,
					CreatedAt:    types.Time(time.UnixMilli(1795232129795)),
				},
				{
					QueryID:      158741427683,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       6,
					Amount:       0.01078301610541964,
					Price:        55643.05887463478,
					CreatedAt:    types.Time(time.UnixMilli(1795235111286)),
				},
			}
			assert.Equal(t, exp, result, "FuturesLiquidationOrders should decode the window's liquidation orders")
			return
		}
		assertLive(t, result)
	})
	t.Run("start only", func(t *testing.T) {
		t.Parallel()
		req := &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "liquidateLong", StartTime: time.UnixMilli(1795231000000)}
		if !mockTests {
			req.StartTime = time.Now().Add(-time.Hour)
		}
		result, err := e.FuturesLiquidationOrders(t.Context(), req)
		require.NoError(t, err, "FuturesLiquidationOrders must not error")
		if mockTests {
			exp := []FuturesLiquidationOrderResponse{
				{
					QueryID:      158741050735,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       11,
					Amount:       0.01930953923048206,
					Price:        56966.66227351188,
					CreatedAt:    types.Time(time.UnixMilli(1795232129795)),
				},
				{
					QueryID:      158741427683,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       6,
					Amount:       0.01078301610541964,
					Price:        55643.05887463478,
					CreatedAt:    types.Time(time.UnixMilli(1795235111286)),
				},
			}
			assert.Equal(t, exp, result, "FuturesLiquidationOrders should decode the liquidation orders since the start")
			return
		}
		assertLive(t, result)
	})
	t.Run("end only", func(t *testing.T) {
		t.Parallel()
		req := &FuturesLiquidationOrdersRequest{Symbol: currency.BTC, TradeType: "all", EndTime: time.UnixMilli(1795390000000), Direction: "prev"}
		if !mockTests {
			req.EndTime = time.Now()
		}
		result, err := e.FuturesLiquidationOrders(t.Context(), req)
		require.NoError(t, err, "FuturesLiquidationOrders must not error")
		if mockTests {
			exp := []FuturesLiquidationOrderResponse{
				{
					QueryID:      158741427683,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       6,
					Amount:       0.01078301610541964,
					Price:        55643.05887463478,
					CreatedAt:    types.Time(time.UnixMilli(1795235111286)),
				},
				{
					QueryID:      158741050735,
					Symbol:       currency.BTC,
					ContractCode: "BTC261225",
					Direction:    "sell",
					Offset:       "close",
					Volume:       11,
					Amount:       0.01930953923048206,
					Price:        56966.66227351188,
					CreatedAt:    types.Time(time.UnixMilli(1795232129795)),
				},
			}
			assert.Equal(t, exp, result, "FuturesLiquidationOrders should decode the liquidation orders before the end")
			return
		}
		assertLive(t, result)
	})
}

func TestFuturesIndexKline(t *testing.T) {
	t.Parallel()
	t.Run("no index", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesIndexKline(t.Context(), currency.EMPTYPAIR, "5min", 5)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "FuturesIndexKline must require an index")
	})
	t.Run("invalid period", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesIndexKline(t.Context(), btcusdPair, "2min", 5)
		require.ErrorIs(t, err, common.ErrInvalidPeriod, "FuturesIndexKline must reject an invalid period")
	})
	for _, tc := range []struct {
		name string
		size uint64
	}{
		{name: "size zero"},
		{name: "size above the maximum", size: futuresMarketHistoryMaximum + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesIndexKline(t.Context(), btcusdPair, "5min", tc.size)
			require.ErrorIs(t, err, errInvalidSize, "FuturesIndexKline must reject a size outside 1 to 2000")
		})
	}
	t.Run("index", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesIndexKline(t.Context(), currency.NewBTCUSD(), "5min", 5)
		require.NoError(t, err, "FuturesIndexKline must not error")
		if mockTests {
			exp := []FuturesKlineResponse{
				{
					IDTimestamp: types.Time(time.Unix(1795406400, 0)),
					Open:        61180.06,
					Close:       61168.5875,
					High:        61214.5575,
					Low:         61102.13,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795406700, 0)),
					Open:        61168.5875,
					Close:       61185.6275,
					High:        61186.175,
					Low:         61108.2075,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407000, 0)),
					Open:        61185.6275,
					Close:       61289.58,
					High:        61303.9925,
					Low:         61146.315,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407300, 0)),
					Open:        61286.18,
					Close:       61303.44,
					High:        61303.44,
					Low:         61168.15,
				},
				{
					IDTimestamp: types.Time(time.Unix(1795407600, 0)),
					Open:        61306.415,
					Close:       61302.715,
					High:        61321.9475,
					Low:         61302.715,
				},
			}
			assert.Equal(t, exp, result, "FuturesIndexKline should decode the index's candles")
			return
		}
		require.Len(t, result, 5, "FuturesIndexKline must return the candles requested")
		assert.Positive(t, result[0].Close, "FuturesIndexKline should return a positive close")
	})
}

func TestFuturesGetBasis(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, period, priceType string
		pair                    currency.Pair
		size                    uint64
		err                     error
	}{
		{name: "no contract", period: "5min", size: 5, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", pair: btccwPair, period: "2min", size: 5, err: common.ErrInvalidPeriod},
		{name: "invalid basis price type", pair: btccwPair, period: "5min", priceType: "median", size: 5, err: errInvalidBasisPriceType},
		{name: "size zero", pair: btccwPair, period: "5min", err: errInvalidSize},
		{name: "size above the maximum", pair: btccwPair, period: "5min", size: futuresMarketHistoryMaximum + 1, err: errInvalidSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetBasis(t.Context(), tc.pair, tc.period, tc.priceType, tc.size)
			require.ErrorIs(t, err, tc.err, "FuturesGetBasis must reject an invalid request")
		})
	}
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		result, err := e.FuturesGetBasis(t.Context(), btccwPair, "5min", "open", 5)
		require.NoError(t, err, "FuturesGetBasis must not error")
		if mockTests {
			exp := []FuturesBasisResponse{
				{
					ID:            1795406400,
					ContractPrice: types.Number(61228.05),
					IndexPrice:    types.Number(61180.06),
					Basis:         types.Number(47.99),
					BasisRate:     types.Number(0.0007844058995692387),
				},
				{
					ID:            1795406700,
					ContractPrice: types.Number(61234.05),
					IndexPrice:    types.Number(61168.5875),
					Basis:         types.Number(65.4625),
					BasisRate:     types.Number(0.0010701979999129456),
				},
				{
					ID:            1795407000,
					ContractPrice: types.Number(61229.05),
					IndexPrice:    types.Number(61185.6275),
					Basis:         types.Number(43.4225),
					BasisRate:     types.Number(0.0007096846395830458),
				},
				{
					ID:            1795407300,
					ContractPrice: types.Number(61336.05),
					IndexPrice:    types.Number(61286.18),
					Basis:         types.Number(49.87),
					BasisRate:     types.Number(0.0008137234201903268),
				},
				{
					ID:            1795407600,
					ContractPrice: types.Number(61397.95),
					IndexPrice:    types.Number(61306.415),
					Basis:         types.Number(91.535),
					BasisRate:     types.Number(0.0014930737672395294),
				},
			}
			assert.Equal(t, exp, result, "FuturesGetBasis should decode the contract's basis")
			return
		}
		assert.LessOrEqual(t, len(result), 5, "FuturesGetBasis should return no more periods than requested")
		for i := range result {
			assert.Positivef(t, result[i].IndexPrice.Float64(), "FuturesGetBasis should return a positive index price for period %d", result[i].ID)
		}
	})
}

func TestFuturesGetAccountInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetAccountInfo(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetAccountInfo must not error")
	if mockTests {
		exp := []FuturesAccountInfoResponse{
			{
				Symbol:            currency.ADA,
				MarginBalance:     453.1519557807875,
				MarginAvailable:   453.1519557807875,
				ProfitReal:        16.356351557512742,
				WithdrawAvailable: 436.7956042232747,
				LeverageRate:      10,
				AdjustFactor:      0.2,
				MarginStatic:      453.1519557807875,
			},
		}
		assert.Equal(t, exp, result, "FuturesGetAccountInfo should decode the documented balance")
		return
	}
	for i := range result {
		assert.Truef(t, result[i].Symbol.Equal(symbol), "FuturesGetAccountInfo should return the requested underlying only, not %s", result[i].Symbol)
	}
}

func TestFuturesGetPositionsInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetPositionsInfo(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetPositionsInfo must not error")
	if mockTests {
		exp := []FuturesPositionResponse{
			{
				Symbol:           currency.ADA,
				ContractCode:     "ADA201225",
				ContractType:     "quarter",
				Volume:           1,
				Available:        1,
				CostOpen:         0.0991,
				CostHold:         0.0991,
				PositionMargin:   10.090817356205852,
				LeverageRate:     10,
				Direction:        "sell",
				LastPrice:        0.0991,
				ADLRiskPercent:   types.Number(3),
				LiquidationPrice: types.Number(123.45),
			},
		}
		assert.Equal(t, exp, result, "FuturesGetPositionsInfo should decode the documented position")
		return
	}
	for i := range result {
		assert.Truef(t, result[i].Symbol.Equal(symbol), "FuturesGetPositionsInfo should return the requested underlying only, not %s", result[i].Symbol)
	}
}

func TestFuturesGetAllSubAccountAssets(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetAllSubAccountAssets(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetAllSubAccountAssets must not error")
	if mockTests {
		exp := []FuturesSubAccountAssetsResponse{
			{
				SubUID: 123456789,
				Balances: []FuturesSubAccountAsset{
					{
						Symbol:        currency.ADA,
						MarginBalance: 50,
					},
				},
			},
		}
		assert.Equal(t, exp, result, "FuturesGetAllSubAccountAssets should decode the documented balances")
		return
	}
	for i := range result {
		assert.NotZero(t, result[i].SubUID, "FuturesGetAllSubAccountAssets should return each sub-account's UID")
	}
}

func TestFuturesGetSingleSubAccountInfo(t *testing.T) {
	t.Parallel()
	t.Run("no sub-account UID", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetSingleSubAccountInfo(t.Context(), currency.ADA, 0)
		require.ErrorIs(t, err, errSubAccountUIDUnset, "FuturesGetSingleSubAccountInfo must require a sub-account UID")
	})
	t.Run("documented sub-account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.FuturesGetSingleSubAccountInfo(t.Context(), currency.ADA, 123456789)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "FuturesGetSingleSubAccountInfo must return HTX's refusal of the documented sub-account")
			return
		}
		require.NoError(t, err, "FuturesGetSingleSubAccountInfo must not error")
		exp := []FuturesAccountInfoResponse{
			{
				Symbol:            currency.ADA,
				MarginBalance:     50,
				MarginAvailable:   50,
				WithdrawAvailable: 50,
				LeverageRate:      5,
				AdjustFactor:      0.1,
				MarginStatic:      5,
			},
		}
		assert.Equal(t, exp, result, "FuturesGetSingleSubAccountInfo should decode the documented balance")
	})
}

func TestFuturesGetSingleSubPositions(t *testing.T) {
	t.Parallel()
	t.Run("no sub-account UID", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetSingleSubPositions(t.Context(), currency.ADA, 0)
		require.ErrorIs(t, err, errSubAccountUIDUnset, "FuturesGetSingleSubPositions must require a sub-account UID")
	})
	t.Run("documented sub-account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.FuturesGetSingleSubPositions(t.Context(), currency.ADA, 123456789)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "FuturesGetSingleSubPositions must return HTX's refusal of the documented sub-account")
			return
		}
		require.NoError(t, err, "FuturesGetSingleSubPositions must not error")
		exp := []FuturesPositionResponse{
			{
				Symbol:           currency.ADA,
				ContractCode:     "ADA201225",
				ContractType:     "quarter",
				Volume:           1,
				Available:        1,
				CostOpen:         0.0991,
				CostHold:         0.0991,
				ProfitUnreal:     -0.04686106551835051,
				ProfitRate:       -0.002321965796434265,
				Profit:           -0.04686106551835051,
				PositionMargin:   20.191006925515374,
				LeverageRate:     5,
				Direction:        "buy",
				LastPrice:        0.099054,
				ADLRiskPercent:   types.Number(3),
				LiquidationPrice: types.Number(7786),
			},
		}
		assert.Equal(t, exp, result, "FuturesGetSingleSubPositions should decode the documented position")
	})
}

func TestFuturesGetFinancialRecords(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1604966400000)
	for _, tc := range []struct {
		name string
		req  *FuturesFinancialRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesFinancialRecordsRequest{RecordType: "closeLong"}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid record type", req: &FuturesFinancialRecordsRequest{Symbol: currency.ADA, RecordType: "bogus"}, err: errInvalidRecordType},
		{name: "window too long", req: &FuturesFinancialRecordsRequest{Symbol: currency.ADA, StartTime: start, EndTime: start.Add(futuresHistoryWindowMaximum + time.Millisecond)}, err: errHistoryTimeRangeExceeded},
		{name: "start after end", req: &FuturesFinancialRecordsRequest{Symbol: currency.ADA, StartTime: start.Add(time.Millisecond), EndTime: start}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetFinancialRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesGetFinancialRecords must reject an invalid request")
		})
	}
	t.Run("documented records", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesFinancialRecordsRequest{Symbol: currency.BTC, RecordType: "closePositionsMakerFees", Limit: 20}
		if mockTests {
			req = &FuturesFinancialRecordsRequest{Symbol: currency.ADA, RecordType: "closePositionsMakerFees", StartTime: start, EndTime: start.Add(24 * time.Hour), Limit: 20}
		}
		result, err := e.FuturesGetFinancialRecords(t.Context(), req)
		require.NoError(t, err, "FuturesGetFinancialRecords must not error")
		if mockTests {
			exp := []FuturesFinancialRecordResponse{
				{
					QueryID:      111000,
					ID:           3662498355,
					Timestamp:    types.Time(time.UnixMilli(1605014144415)),
					Symbol:       currency.ADA,
					ContractCode: "ADA201225",
					Type:         8,
					Amount:       -0.07476635514018691,
				},
			}
			assert.Equal(t, exp, result, "FuturesGetFinancialRecords should decode the documented records")
			return
		}
		for i := range result {
			assert.Equalf(t, uint64(8), result[i].Type, "FuturesGetFinancialRecords should return the requested record type only, not %d", result[i].Type)
		}
	})
}

func TestFuturesGetSettlementRecords(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1603929600000)
	for _, tc := range []struct {
		name string
		req  *FuturesSettlementRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesSettlementRecordsRequest{StartTime: start, EndTime: start.Add(time.Hour)}, err: currency.ErrCurrencyCodeEmpty},
		{name: "start only", req: &FuturesSettlementRecordsRequest{Symbol: currency.ADA, StartTime: start}, err: common.ErrDateUnset},
		{name: "start after end", req: &FuturesSettlementRecordsRequest{Symbol: currency.ADA, StartTime: start.Add(time.Hour), EndTime: start}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetSettlementRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesGetSettlementRecords must reject an invalid request")
		})
	}
	t.Run("documented records", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesSettlementRecordsRequest{Symbol: currency.BTC, PageIndex: 1, PageSize: 20}
		if mockTests {
			req = &FuturesSettlementRecordsRequest{Symbol: currency.ADA, StartTime: start, EndTime: start.Add(48 * time.Hour), PageIndex: 1, PageSize: 20}
		}
		result, err := e.FuturesGetSettlementRecords(t.Context(), req)
		require.NoError(t, err, "FuturesGetSettlementRecords must not error")
		require.NotNil(t, result, "FuturesGetSettlementRecords must return a page")
		if mockTests {
			exp := &FuturesSettlementRecordsResponse{
				SettlementRecords: []FuturesSettlementRecord{
					{
						Symbol:               currency.ADA,
						MarginBalanceInitial: 436.4159070661078,
						MarginBalance:        436.7956042232747,
						SettlementProfitReal: 0.37969715716693053,
						SettlementTime:       types.Time(time.UnixMilli(1604044800130)),
						OffsetProfitLoss:     13.259773191595539,
						Fee:                  -0.5653571299770925,
						FeeAsset:             currency.ADA,
						Positions: []FuturesSettlementPosition{
							{
								Symbol:                 currency.ADA,
								ContractCode:           "ADA201225",
								Direction:              "buy",
								Volume:                 2,
								CostOpen:               0.098,
								CostHoldPre:            0.098,
								CostHold:               0.092423,
								SettlementProfitUnreal: -12.314718904451516,
								SettlementPrice:        0.092423,
								SettlementType:         "settlement",
							},
						},
					},
				},
				TotalPage:   13,
				CurrentPage: 1,
				TotalSize:   13,
			}
			assert.Equal(t, exp, result, "FuturesGetSettlementRecords should decode the documented records")
			return
		}
		assert.Equal(t, uint64(1), result.CurrentPage, "FuturesGetSettlementRecords should return the requested page")
	})
}

func TestFuturesGetOrderLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, priceType string
	}{
		{name: "no order price type"},
		{name: "unknown order price type", priceType: "not-real"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetOrderLimits(t.Context(), currency.ADA, tc.priceType)
			require.ErrorIs(t, err, errInvalidOrderPriceType, "FuturesGetOrderLimits must reject an invalid order price type")
		})
	}
	t.Run("documented limits", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		symbol := currency.BTC
		if mockTests {
			symbol = currency.ADA
		}
		result, err := e.FuturesGetOrderLimits(t.Context(), symbol, orderPriceTypeLimit)
		require.NoError(t, err, "FuturesGetOrderLimits must not error")
		require.NotNil(t, result, "FuturesGetOrderLimits must return the limits")
		if mockTests {
			exp := &FuturesOrderLimitsResponse{
				OrderPriceType: "limit",
				SymbolLimits: []FuturesSymbolOrderLimit{
					{
						Symbol: currency.ADA,
						ContractTypes: []FuturesContractTypeOrderLimit{
							{
								ContractType: "this_week",
								OpenLimit:    6000,
								CloseLimit:   12000,
							},
							{
								ContractType: "next_week",
								OpenLimit:    6000,
								CloseLimit:   12000,
							},
							{
								ContractType: "quarter",
								OpenLimit:    6000,
								CloseLimit:   12000,
							},
							{
								ContractType: "next_quarter",
								OpenLimit:    6000,
								CloseLimit:   12000,
							},
						},
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetOrderLimits should decode the documented limits")
			return
		}
		assert.Equal(t, orderPriceTypeLimit, result.OrderPriceType, "FuturesGetOrderLimits should return the requested order price type")
	})
}

func TestFuturesContractTradingFee(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesContractTradingFee(t.Context(), symbol)
	require.NoError(t, err, "FuturesContractTradingFee must not error")
	if mockTests {
		exp := []FuturesTradingFeeResponse{
			{
				Symbol:        currency.ADA,
				FeeAsset:      currency.ADA,
				OpenMakerFee:  types.Number(0.0002),
				OpenTakerFee:  types.Number(0.0004),
				CloseMakerFee: types.Number(0.0002),
				CloseTakerFee: types.Number(0.0004),
				DeliveryFee:   types.Number(0.0005),
			},
		}
		assert.Equal(t, exp, result, "FuturesContractTradingFee should decode the documented fees")
		return
	}
	require.Len(t, result, 1, "FuturesContractTradingFee must return the requested underlying only")
	assert.True(t, result[0].FeeAsset.Equal(symbol), "FuturesContractTradingFee should return fees in the underlying")
}

func TestFuturesGetTransferLimits(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetTransferLimits(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetTransferLimits must not error")
	if mockTests {
		exp := []FuturesTransferLimitResponse{
			{
				Symbol:                     currency.ADA,
				TransferInMaximumEach:      1500000000,
				TransferInMinimumEach:      16,
				TransferOutMaximumEach:     150000000,
				TransferOutMinimumEach:     0.000001,
				TransferInMaximumDaily:     15000000000,
				TransferOutMaximumDaily:    3000000000,
				NetTransferInMaximumDaily:  7500000000,
				NetTransferOutMaximumDaily: 1500000000,
			},
		}
		assert.Equal(t, exp, result, "FuturesGetTransferLimits should decode the documented limits")
		return
	}
	require.Len(t, result, 1, "FuturesGetTransferLimits must return the requested underlying only")
	assert.Positive(t, result[0].TransferInMaximumEach, "FuturesGetTransferLimits should return a positive transfer limit")
}

func TestFuturesGetPositionLimits(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetPositionLimits(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetPositionLimits must not error")
	if mockTests {
		exp := []FuturesPositionLimitResponse{
			{
				Symbol: currency.ADA,
				ContractLimits: []FuturesContractPositionLimit{
					{
						ContractType: "this_week",
						BuyLimit:     60000,
						SellLimit:    60000,
					},
					{
						ContractType: "next_week",
						BuyLimit:     60000,
						SellLimit:    60000,
					},
					{
						ContractType: "quarter",
						BuyLimit:     60000,
						SellLimit:    60000,
					},
					{
						ContractType: "next_quarter",
						BuyLimit:     60000,
						SellLimit:    60000,
					},
					{
						ContractType: "all",
						BuyLimit:     240000,
						SellLimit:    240000,
					},
				},
			},
		}
		assert.Equal(t, exp, result, "FuturesGetPositionLimits should decode the documented limits")
		return
	}
	require.Len(t, result, 1, "FuturesGetPositionLimits must return the requested underlying only")
	assert.NotEmpty(t, result[0].ContractLimits, "FuturesGetPositionLimits should return each contract type's limits")
}

func TestFuturesGetAssetsAndPositions(t *testing.T) {
	t.Parallel()
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetAssetsAndPositions(t.Context(), currency.EMPTYCODE)
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesGetAssetsAndPositions must require an underlying")
	})
	t.Run("documented account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		symbol := currency.BTC
		if mockTests {
			symbol = currency.ADA
		}
		result, err := e.FuturesGetAssetsAndPositions(t.Context(), symbol)
		require.NoError(t, err, "FuturesGetAssetsAndPositions must not error")
		if mockTests {
			exp := []FuturesAssetsAndPositionsResponse{
				{
					Symbol:            currency.ADA,
					MarginBalance:     405.2261241458438,
					MarginPosition:    10.300252356182726,
					MarginAvailable:   394.9258717896611,
					ProfitReal:        16.33616992280033,
					ProfitUnreal:      2.094349999768738,
					RiskRate:          39.14137826269924,
					WithdrawAvailable: 386.7956042232747,
					LeverageRate:      10,
					AdjustFactor:      0.2,
					MarginStatic:      403.13177414607503,
					Positions: []FuturesPositionResponse{
						{
							Symbol:         currency.ADA,
							ContractCode:   "ADA201225",
							ContractType:   "quarter",
							Volume:         1,
							Available:      1,
							CostOpen:       0.0991,
							CostHold:       0.0991,
							ProfitUnreal:   2.094349999768738,
							ProfitRate:     0.20755008497708194,
							Profit:         2.094349999768738,
							PositionMargin: 10.300252356182726,
							LeverageRate:   10,
							Direction:      "sell",
							LastPrice:      0.097085,
							ADLRiskPercent: types.Number(3),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesGetAssetsAndPositions should decode the documented account")
			return
		}
		require.Len(t, result, 1, "FuturesGetAssetsAndPositions must return the requested underlying only")
		assert.True(t, result[0].Symbol.Equal(symbol), "FuturesGetAssetsAndPositions should return the requested underlying")
	})
}

func TestFuturesTransfer(t *testing.T) {
	t.Parallel()
	valid := FuturesTransferRequest{SubUID: 123456789, Symbol: currency.ADA, Amount: 1, Type: "master_to_sub"}
	for _, tc := range []struct {
		name   string
		update func(*FuturesTransferRequest)
		err    error
	}{
		{name: "no sub-account UID", update: func(r *FuturesTransferRequest) { r.SubUID = 0 }, err: errSubAccountUIDUnset},
		{name: "no underlying", update: func(r *FuturesTransferRequest) { r.Symbol = currency.EMPTYCODE }, err: currency.ErrCurrencyCodeEmpty},
		{name: "no amount", update: func(r *FuturesTransferRequest) { r.Amount = 0 }, err: errInvalidTransferAmount},
		{name: "invalid type", update: func(r *FuturesTransferRequest) { r.Type = "sideways" }, err: errInvalidTransferType},
		{name: "invalid client order ID", update: func(r *FuturesTransferRequest) { r.ClientOrderID = "0" }, err: errInvalidClientOrderID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesTransfer(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesTransfer must reject an invalid request")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesTransfer(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesTransfer must reject a nil request")
	})
	t.Run("documented transfer", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := valid
		req.Type = "Master_To_Sub"
		result, err := e.FuturesTransfer(t.Context(), &req)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "FuturesTransfer must return HTX's refusal of the documented sub-account")
			return
		}
		require.NoError(t, err, "FuturesTransfer must not error")
		exp := &FuturesTransferResponse{
			OrderID: "772874532490125313",
		}
		assert.Equal(t, exp, result, "FuturesTransfer should decode the documented transfer")
	})
}

func TestFuturesGetTransferRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesTransferRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesTransferRecordsRequest{CreateDate: 90}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid transfer type", req: &FuturesTransferRecordsRequest{Symbol: currency.ADA, TransferType: "sideways", CreateDate: 90}, err: errInvalidTransferType},
		{name: "no lookback", req: &FuturesTransferRecordsRequest{Symbol: currency.ADA}, err: errInvalidCreateDate},
		{name: "lookback above the maximum", req: &FuturesTransferRecordsRequest{Symbol: currency.ADA, CreateDate: 91}, err: errInvalidCreateDate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesGetTransferRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesGetTransferRecords must reject an invalid request")
		})
	}
	t.Run("documented records", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesTransferRecordsRequest{Symbol: currency.BTC, TransferType: "master_to_sub", CreateDate: 90, PageIndex: 1, PageSize: 20}
		if mockTests {
			req.Symbol = currency.ADA
		}
		result, err := e.FuturesGetTransferRecords(t.Context(), req)
		require.NoError(t, err, "FuturesGetTransferRecords must not error")
		require.NotNil(t, result, "FuturesGetTransferRecords must return a page")
		if mockTests {
			exp := &FuturesTransferRecordsResponse{
				TransferRecords: []FuturesTransferRecord{
					{
						ID:             3657499070,
						Timestamp:      types.Time(time.UnixMilli(1604309247860)),
						Symbol:         currency.ADA,
						SubUID:         "123456789",
						SubAccountName: "tom",
						TransferType:   34,
						Amount:         -1,
					},
					{
						ID:             3657420904,
						Timestamp:      types.Time(time.UnixMilli(1604301623314)),
						Symbol:         currency.ADA,
						SubUID:         "123456789",
						SubAccountName: "tom",
						TransferType:   34,
						Amount:         -50,
					},
				},
				TotalPage:   1,
				CurrentPage: 1,
				TotalSize:   2,
			}
			assert.Equal(t, exp, result, "FuturesGetTransferRecords should decode the documented records")
			return
		}
		for i := range result.TransferRecords {
			assert.Equalf(t, uint64(34), result.TransferRecords[i].TransferType, "FuturesGetTransferRecords should return transfers to sub-accounts only, not type %d", result.TransferRecords[i].TransferType)
		}
	})
}

func TestFuturesGetAvailableLeverage(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetAvailableLeverage(t.Context(), symbol)
	require.NoError(t, err, "FuturesGetAvailableLeverage must not error")
	if mockTests {
		exp := []FuturesAvailableLeverageResponse{
			{
				Symbol:                currency.ADA,
				AvailableLeverageRate: "1,2,3,5,10,20,30,50,75",
			},
		}
		assert.Equal(t, exp, result, "FuturesGetAvailableLeverage should decode the documented leverage rates")
		return
	}
	require.Len(t, result, 1, "FuturesGetAvailableLeverage must return the requested underlying only")
	assert.NotEmpty(t, result[0].AvailableLeverageRate, "FuturesGetAvailableLeverage should return the leverage rates")
}

func TestFuturesSwitchLeverage(t *testing.T) {
	t.Parallel()
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesSwitchLeverage(t.Context(), currency.EMPTYCODE, 5)
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesSwitchLeverage must require an underlying")
	})
	t.Run("no leverage", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesSwitchLeverage(t.Context(), currency.ADA, 0)
		require.ErrorIs(t, err, errInvalidLeverage, "FuturesSwitchLeverage must require a leverage rate")
	})
	t.Run("documented leverage", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		symbol := currency.BTC
		if mockTests {
			symbol = currency.ADA
		}
		result, err := e.FuturesSwitchLeverage(t.Context(), symbol, 20)
		require.NoError(t, err, "FuturesSwitchLeverage must not error")
		require.NotNil(t, result, "FuturesSwitchLeverage must return the leverage rate switched to")
		if mockTests {
			exp := &FuturesSwitchLeverageResponse{
				Symbol:       currency.NewCode("ada"),
				LeverageRate: 20,
			}
			assert.Equal(t, exp, result, "FuturesSwitchLeverage should decode the documented leverage rate")
			return
		}
		assert.Equal(t, uint64(20), result.LeverageRate, "FuturesSwitchLeverage should return the requested leverage rate")
	})
}

func TestFuturesOrder(t *testing.T) {
	t.Parallel()
	valid := FuturesOrderRequest{Symbol: currency.BTC, ContractType: "quarter", Direction: "buy", Offset: "open", OrderPriceType: orderPriceTypeLimit, Price: 1, Volume: 1, LeverageRate: 1}
	for _, tc := range []struct {
		name   string
		update func(*FuturesOrderRequest)
		err    error
	}{
		{name: "no contract", update: func(r *FuturesOrderRequest) { r.Symbol = currency.EMPTYCODE }, err: errContractUnset},
		{name: "no contract type", update: func(r *FuturesOrderRequest) { r.ContractType = "" }, err: errContractUnset},
		{name: "invalid contract type", update: func(r *FuturesOrderRequest) { r.ContractType = "fortnight" }, err: errInvalidContractType},
		{name: "invalid offset", update: func(r *FuturesOrderRequest) { r.Offset = "bogus" }, err: errInvalidOffsetAmounts},
		{name: "no offset", update: func(r *FuturesOrderRequest) { r.Offset = "" }, err: errInvalidOffsetAmounts},
		{name: "invalid order price type", update: func(r *FuturesOrderRequest) { r.OrderPriceType = "market" }, err: errInvalidOrderPriceType},
		{name: "zero client order ID", update: func(r *FuturesOrderRequest) { r.ClientOrderID = "0" }, err: errInvalidClientOrderID},
		{name: "negative client order ID", update: func(r *FuturesOrderRequest) { r.ClientOrderID = "-1" }, err: errInvalidClientOrderID},
		{name: "overflowing client order ID", update: func(r *FuturesOrderRequest) { r.ClientOrderID = "9223372036854775808" }, err: errInvalidClientOrderID},
		{name: "invalid client order ID", update: func(r *FuturesOrderRequest) { r.ClientOrderID = "invalid" }, err: errInvalidClientOrderID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesOrder(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesOrder must reject an invalid order")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesOrder(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesOrder must reject a nil order")
	})
	t.Run("largest client order ID keeps its precision", func(t *testing.T) {
		t.Parallel()
		var clientOrderID atomic.Uint64
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ClientOrderID uint64 `json:"client_order_id"`
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the order should decode")
			clientOrderID.Store(body.ClientOrderID)
			_, err := w.Write([]byte(`{"status":"ok","data":{"order_id":1,"order_id_str":"1","client_order_id":9223372036854775807},"ts":1604367611267}`))
			assert.NoError(t, err, "Write should not error")
		}))
		req := valid
		req.ClientOrderID = "9223372036854775807"
		result, err := ex.FuturesOrder(t.Context(), &req)
		require.NoError(t, err, "FuturesOrder must not error")
		assert.Equal(t, uint64(9223372036854775807), clientOrderID.Load(), "FuturesOrder should send the client order ID as an exact JSON integer")
		assert.Equal(t, uint64(9223372036854775807), result.ClientOrderID, "FuturesOrder should decode the client order ID exactly")
	})
	t.Run("documented order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			result := placeLiveDeliveryOrder(t)
			assert.NotEmpty(t, result.OrderIDString, "FuturesOrder should return the order's ID")
			return
		}
		result, err := e.FuturesOrder(t.Context(), &FuturesOrderRequest{
			ContractCode:   documentedDeliveryContract,
			Direction:      "sell",
			Offset:         "open",
			OrderPriceType: orderPriceTypePostOnly,
			Price:          0.0933,
			Volume:         1,
			LeverageRate:   10,
		})
		require.NoError(t, err, "FuturesOrder must not error")
		exp := &FuturesOrderResponse{
			OrderID:       773119326353580033,
			OrderIDString: "773119326353580033",
		}
		assert.Equal(t, exp, result, "FuturesOrder should decode the documented order")
	})
}

func TestFuturesPlaceBatchOrder(t *testing.T) {
	t.Parallel()
	validOrder := func() *FuturesOrderRequest {
		return &FuturesOrderRequest{Symbol: currency.BTC, ContractType: "quarter", Price: 5, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 1, OrderPriceType: orderPriceTypeLimit}
	}
	for _, tc := range []struct {
		name   string
		orders []*FuturesOrderRequest
		err    error
	}{
		{name: "nil batch", err: errEmptyOrderBatch},
		{name: "empty batch", orders: []*FuturesOrderRequest{}, err: errEmptyOrderBatch},
		{name: "more orders than the maximum", orders: make([]*FuturesOrderRequest, 11), err: errBatchOrderLimitExceeded},
		{name: "nil order", orders: []*FuturesOrderRequest{validOrder(), nil}, err: common.ErrNilPointer},
		{name: "invalid offset", orders: []*FuturesOrderRequest{{Symbol: currency.BTC, ContractType: "quarter", Offset: "bogus", OrderPriceType: orderPriceTypeLimit}}, err: errInvalidOffsetAmounts},
		{name: "no offset", orders: []*FuturesOrderRequest{{Symbol: currency.BTC, ContractType: "quarter", OrderPriceType: orderPriceTypeLimit}}, err: errInvalidOffsetAmounts},
		{name: "no contract", orders: []*FuturesOrderRequest{{Offset: "open", OrderPriceType: orderPriceTypeLimit}}, err: errContractUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesPlaceBatchOrder(t.Context(), tc.orders)
			require.ErrorIs(t, err, tc.err, "FuturesPlaceBatchOrder must reject an invalid batch")
		})
	}
	t.Run("maximum batch", func(t *testing.T) {
		t.Parallel()
		var orders atomic.Int64
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Orders []map[string]any `json:"orders_data"`
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the batch should decode")
			orders.Add(int64(len(body.Orders)))
			_, err := w.Write([]byte(`{"status":"ok","data":{"errors":[],"success":[]},"ts":1604367844388}`))
			assert.NoError(t, err, "Write should not error")
		}))
		batch := make([]*FuturesOrderRequest, 10)
		for i := range batch {
			batch[i] = validOrder()
		}
		_, err := ex.FuturesPlaceBatchOrder(t.Context(), batch)
		require.NoError(t, err, "FuturesPlaceBatchOrder must accept the largest batch HTX takes")
		assert.Equal(t, int64(10), orders.Load(), "FuturesPlaceBatchOrder should send every order in one request")
	})
	t.Run("documented batch", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			result, err := e.FuturesPlaceBatchOrder(t.Context(), []*FuturesOrderRequest{liveDeliveryOrder(t)})
			require.NoError(t, err, "FuturesPlaceBatchOrder must not error")
			require.Len(t, result.Success, 1, "FuturesPlaceBatchOrder must place the order")
			t.Cleanup(func() {
				_, _ = e.FuturesCancelOrder(context.WithoutCancel(t.Context()), currency.BTC, result.Success[0].OrderIDString, "")
			})
			return
		}
		result, err := e.FuturesPlaceBatchOrder(t.Context(), []*FuturesOrderRequest{
			{ContractCode: documentedDeliveryContract, Direction: "sell", Offset: "open", OrderPriceType: orderPriceTypePostOnly, Price: 0.0933, Volume: 1, LeverageRate: 100},
			{ContractCode: documentedDeliveryContract, Direction: "sell", Offset: "open", OrderPriceType: orderPriceTypePostOnly, Price: 0.0934, Volume: 1, LeverageRate: 10},
		})
		require.NoError(t, err, "FuturesPlaceBatchOrder must not error")
		exp := &FuturesBatchOrderResponse{
			Errors: []BatchOrderError{
				{
					ErrorCode:    1037,
					ErrorMessage: "Theleverageisinvalid.Pleasecontactthecustomerservice.",
					Index:        1,
				},
			},
			Success: []BatchOrderSuccess{
				{
					Index:         2,
					OrderID:       773120304138219520,
					OrderIDString: "773120304138219520",
				},
			},
		}
		assert.Equal(t, exp, result, "FuturesPlaceBatchOrder should decode the documented results")
	})
}

func TestFuturesCancelOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		orderIDs, clientIDs string
		symbol              currency.Code
		err                 error
	}{
		{name: "missing identifiers", symbol: currency.ADA, err: order.ErrOrderIDNotSet},
		{name: "mixed identifiers", symbol: currency.ADA, orderIDs: "123", clientIDs: "456", err: errMixedOrderIdentifiers},
		{name: "too many orders", symbol: currency.ADA, orderIDs: "1,2,3,4,5,6,7,8,9,10,11", err: errCancelOrderLimitExceeded},
		{name: "too many client orders", symbol: currency.ADA, clientIDs: "1,2,3,4,5,6,7,8,9,10,11", err: errCancelOrderLimitExceeded},
		{name: "no underlying", orderIDs: "123", err: currency.ErrCurrencyCodeEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesCancelOrder(t.Context(), tc.symbol, tc.orderIDs, tc.clientIDs)
			require.ErrorIs(t, err, tc.err, "FuturesCancelOrder must reject an invalid cancellation")
		})
	}
	for _, tc := range []struct {
		name, orderIDs, clientIDs string
	}{
		{name: "ten orders", orderIDs: "1,2,3,4,5,6,7,8,9,10"},
		{name: "ten client orders", clientIDs: "1,2,3,4,5,6,7,8,9,10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var body atomic.Pointer[string]
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, err := io.ReadAll(r.Body)
				assert.NoError(t, err, "ReadAll should not error")
				body.Store(new(string(payload)))
				_, err = w.Write([]byte(`{"status":"ok","data":{"errors":[],"successes":""},"ts":1604367997451}`))
				assert.NoError(t, err, "Write should not error")
			}))
			_, err := ex.FuturesCancelOrder(t.Context(), currency.BTC, tc.orderIDs, tc.clientIDs)
			require.NoError(t, err, "FuturesCancelOrder must accept the most orders HTX cancels at once")
			exp := `{"order_id":"` + tc.orderIDs + `","symbol":"BTC"}`
			if tc.clientIDs != "" {
				exp = `{"client_order_id":"` + tc.clientIDs + `","symbol":"BTC"}`
			}
			require.NotNil(t, body.Load(), "FuturesCancelOrder must send the cancellation")
			assert.JSONEq(t, exp, *body.Load(), "FuturesCancelOrder should send every ID in one request")
		})
	}
	t.Run("documented cancellation", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			placed := placeLiveDeliveryOrder(t)
			result, err := e.FuturesCancelOrder(t.Context(), currency.BTC, placed.OrderIDString, "")
			require.NoError(t, err, "FuturesCancelOrder must not error")
			assert.Equal(t, placed.OrderIDString, result.Successes, "FuturesCancelOrder should cancel the order")
			return
		}
		result, err := e.FuturesCancelOrder(t.Context(), currency.ADA, "769206471845261312,773120304138219520", "")
		require.NoError(t, err, "FuturesCancelOrder must not error")
		exp := &FuturesCancelOrderResponse{
			Errors: []FuturesCancelOrderError{
				{
					OrderID:      769206471845261312,
					ErrorCode:    1061,
					ErrorMessage: "Thisorderdoesntexist.",
				},
			},
			Successes: "773120304138219520",
		}
		assert.Equal(t, exp, result, "FuturesCancelOrder should decode the documented cancellation")
	})
}

func TestFuturesCancelAllOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesCancelAllOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesCancelAllOrdersRequest{ContractCode: documentedDeliveryContract}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid contract type", req: &FuturesCancelAllOrdersRequest{Symbol: currency.ADA, ContractType: "fortnight"}, err: errInvalidContractType},
		{name: "invalid offset", req: &FuturesCancelAllOrdersRequest{Symbol: currency.ADA, Offset: "bogus"}, err: errInvalidOffset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesCancelAllOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesCancelAllOrders must reject an invalid request")
		})
	}
	t.Run("documented cancellation", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			placed := placeLiveDeliveryOrder(t)
			result, err := e.FuturesCancelAllOrders(t.Context(), &FuturesCancelAllOrdersRequest{Symbol: currency.BTC, ContractCode: deliveryContract(t), Direction: "buy", Offset: "open"})
			require.NoError(t, err, "FuturesCancelAllOrders must not error")
			assert.Contains(t, strings.Split(result.Successes, ","), placed.OrderIDString, "FuturesCancelAllOrders should cancel the order")
			return
		}
		result, err := e.FuturesCancelAllOrders(t.Context(), &FuturesCancelAllOrdersRequest{Symbol: currency.ADA, ContractCode: documentedDeliveryContract, Direction: "buy", Offset: "close"})
		require.NoError(t, err, "FuturesCancelAllOrders must not error")
		exp := &FuturesCancelOrderResponse{
			Errors:    []FuturesCancelOrderError{},
			Successes: "773120045672095744,773120045684678656",
		}
		assert.Equal(t, exp, result, "FuturesCancelAllOrders should decode the documented cancellation")
	})
}

func TestFuturesFlashCloseOrder(t *testing.T) {
	t.Parallel()
	valid := FuturesFlashCloseOrderRequest{Symbol: currency.ADA, ContractType: "quarter", Direction: "buy", Volume: 1}
	for _, tc := range []struct {
		name   string
		update func(*FuturesFlashCloseOrderRequest)
		err    error
	}{
		{name: "no contract", update: func(r *FuturesFlashCloseOrderRequest) { r.ContractType = "" }, err: errContractUnset},
		{name: "invalid order price type", update: func(r *FuturesFlashCloseOrderRequest) { r.OrderPriceType = orderPriceTypeLimit }, err: errInvalidOrderPriceType},
		{name: "invalid client order ID", update: func(r *FuturesFlashCloseOrderRequest) { r.ClientOrderID = "0" }, err: errInvalidClientOrderID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesFlashCloseOrder(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesFlashCloseOrder must reject an invalid order")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesFlashCloseOrder(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesFlashCloseOrder must reject a nil order")
	})
	t.Run("documented order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := valid
		req.ClientOrderID = "9086"
		req.OrderPriceType = "lightning"
		if !mockTests {
			req.Symbol = currency.BTC
			req.ContractType = "this_week"
		}
		result, err := e.FuturesFlashCloseOrder(t.Context(), &req)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "FuturesFlashCloseOrder must return HTX's refusal to close a position the account does not hold")
			return
		}
		require.NoError(t, err, "FuturesFlashCloseOrder must not error")
		exp := &FuturesOrderResponse{
			OrderID:       633766664829804544,
			OrderIDString: "633766664829804544",
			ClientOrderID: 9086,
		}
		assert.Equal(t, exp, result, "FuturesFlashCloseOrder should decode the documented order")
	})
}

func TestFuturesGetOrderInfo(t *testing.T) {
	t.Parallel()
	t.Run("no order ID", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetOrderInfo(t.Context(), currency.ADA, "", "")
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "FuturesGetOrderInfo must require an order ID")
	})
	t.Run("no underlying", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetOrderInfo(t.Context(), currency.EMPTYCODE, "", "773119326353580033")
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "FuturesGetOrderInfo must require an underlying")
	})
	t.Run("documented order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			placed := placeLiveDeliveryOrder(t)
			result, err := e.FuturesGetOrderInfo(t.Context(), currency.BTC, "", placed.OrderIDString)
			require.NoError(t, err, "FuturesGetOrderInfo must not error")
			require.Len(t, result, 1, "FuturesGetOrderInfo must return the order")
			assert.Equal(t, placed.OrderIDString, result[0].OrderIDString, "FuturesGetOrderInfo should return the requested order")
			return
		}
		result, err := e.FuturesGetOrderInfo(t.Context(), currency.ADA, "", "773119326353580033")
		require.NoError(t, err, "FuturesGetOrderInfo must not error")
		exp := []FuturesOrderInfoResponse{
			{
				Symbol:            currency.ADA,
				ContractType:      "quarter",
				ContractCode:      "ADA201225",
				Volume:            1,
				Price:             0.0933,
				OrderPriceType:    "post_only",
				OrderType:         1,
				Direction:         "sell",
				Offset:            "open",
				LeverageRate:      10,
				OrderID:           773119326353580033,
				OrderIDString:     "773119326353580033",
				CreatedAt:         types.Time(time.UnixMilli(1604367611263)),
				TradeVolume:       1,
				TradeTurnover:     10,
				Fee:               -0.021436227224008574,
				TradeAveragePrice: 0.0933,
				Status:            6,
				OrderSource:       "api",
				FeeAsset:          currency.ADA,
			},
		}
		assert.Equal(t, exp, result, "FuturesGetOrderInfo should decode the documented order")
	})
}

func TestFuturesOrderDetails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesOrderDetailsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no order ID", req: &FuturesOrderDetailsRequest{Symbol: currency.ADA}, err: order.ErrOrderIDNotSet},
		{name: "no underlying", req: &FuturesOrderDetailsRequest{OrderID: 773119326353580033}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid order type", req: &FuturesOrderDetailsRequest{Symbol: currency.ADA, OrderID: 773119326353580033, OrderType: "bogus"}, err: errInvalidOrderType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesOrderDetails(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesOrderDetails must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name      string
		createdAt time.Time
	}{
		{name: "documented order"},
		{name: "documented order and creation time", createdAt: time.UnixMilli(1604367611263)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			if !mockTests {
				placed := placeLiveDeliveryOrder(t)
				info, err := e.FuturesGetOrderInfo(t.Context(), currency.BTC, "", placed.OrderIDString)
				require.NoError(t, err, "FuturesGetOrderInfo must not error")
				require.Len(t, info, 1, "FuturesGetOrderInfo must return the order placed")
				result, err := e.FuturesOrderDetails(t.Context(), &FuturesOrderDetailsRequest{Symbol: currency.BTC, OrderID: placed.OrderID, CreatedAt: info[0].CreatedAt.Time(), OrderType: "quotation"})
				require.NoError(t, err, "FuturesOrderDetails must not error")
				assert.Equal(t, placed.OrderID, result.OrderID, "FuturesOrderDetails should return the requested order")
				return
			}
			result, err := e.FuturesOrderDetails(t.Context(), &FuturesOrderDetailsRequest{Symbol: currency.ADA, OrderID: 773119326353580033, CreatedAt: tc.createdAt, OrderType: "quotation", PageIndex: 1, PageSize: 20})
			require.NoError(t, err, "FuturesOrderDetails must not error")
			exp := &FuturesOrderDetailsResponse{
				Symbol:            currency.ADA,
				ContractType:      "quarter",
				ContractCode:      "ADA201225",
				LeverageRate:      10,
				Direction:         "sell",
				Offset:            "open",
				Volume:            1,
				Price:             0.0933,
				CreatedAt:         types.Time(time.UnixMilli(1604367611263)),
				OrderSource:       "api",
				OrderPriceType:    "post_only",
				TotalPage:         1,
				CurrentPage:       1,
				TotalSize:         1,
				FeeAsset:          currency.ADA,
				OrderID:           773119326353580033,
				OrderIDString:     "773119326353580033",
				TradeVolume:       1,
				TradeTurnover:     10,
				Fee:               -0.021436227224008574,
				TradeAveragePrice: 0.0933,
				Status:            6,
				OrderType:         types.Number(1),
				Trades: []FuturesOrderTrade{
					{
						ID:            "113887800667-773119326353580033-1",
						TradeID:       113887800667,
						TradePrice:    0.0933,
						TradeVolume:   1,
						TradeTurnover: 10,
						TradeFee:      -0.021436227224008574,
						Role:          "maker",
						CreatedAt:     types.Time(time.UnixMilli(1604368087894)),
					},
				},
			}
			assert.Equal(t, exp, result, "FuturesOrderDetails should decode the documented order")
		})
	}
}

func TestFuturesGetOpenOrders(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	symbol := currency.BTC
	if mockTests {
		symbol = currency.ADA
	}
	result, err := e.FuturesGetOpenOrders(t.Context(), symbol, 1, 20)
	require.NoError(t, err, "FuturesGetOpenOrders must not error")
	require.NotNil(t, result, "FuturesGetOpenOrders must return a page")
	if mockTests {
		exp := &FuturesOpenOrdersResponse{
			Orders: []FuturesOrderInfoResponse{
				{
					Symbol:         currency.ADA,
					ContractType:   "quarter",
					ContractCode:   "ADA201225",
					Volume:         1,
					Price:          0.0925,
					OrderPriceType: "post_only",
					OrderType:      1,
					Direction:      "buy",
					Offset:         "close",
					LeverageRate:   20,
					OrderID:        773131315209248768,
					OrderIDString:  "773131315209248768",
					CreatedAt:      types.Time(time.UnixMilli(1604370469629)),
					UpdateTime:     types.Time(time.UnixMilli(1606975980467)),
					Status:         3,
					OrderSource:    "web",
					FeeAsset:       currency.ADA,
				},
			},
			TotalPage:   1,
			CurrentPage: 1,
			TotalSize:   1,
		}
		assert.Equal(t, exp, result, "FuturesGetOpenOrders should decode the documented orders")
		return
	}
	for i := range result.Orders {
		assert.Truef(t, result.Orders[i].Symbol.Equal(symbol), "FuturesGetOpenOrders should return the requested underlying's orders only, not %s", result.Orders[i].Symbol)
	}
}

func TestFuturesGetOrderHistory(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1604318400000)
	valid := FuturesOrderHistoryRequest{Symbol: currency.ADA, TradeType: "all", Type: "all", StartTime: start, EndTime: start.Add(futuresHistoryWindowMaximum)}
	for _, tc := range []struct {
		name   string
		update func(*FuturesOrderHistoryRequest)
		err    error
	}{
		{name: "no underlying", update: func(r *FuturesOrderHistoryRequest) { r.Symbol = currency.EMPTYCODE }, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid trade type", update: func(r *FuturesOrderHistoryRequest) { r.TradeType = "bogus" }, err: errInvalidTradeType},
		{name: "invalid request type", update: func(r *FuturesOrderHistoryRequest) { r.Type = "bogus" }, err: errInvalidRequestType},
		{name: "invalid status", update: func(r *FuturesOrderHistoryRequest) { r.Statuses = []order.Status{order.Rejected} }, err: errInvalidOrderStatus},
		{name: "start only", update: func(r *FuturesOrderHistoryRequest) { r.EndTime = time.Time{} }, err: errInvalidCreateDate},
		{name: "start after end", update: func(r *FuturesOrderHistoryRequest) { r.StartTime, r.EndTime = r.EndTime, r.StartTime }, err: common.ErrStartAfterEnd},
		{name: "window too long", update: func(r *FuturesOrderHistoryRequest) { r.EndTime = r.EndTime.Add(time.Millisecond) }, err: errHistoryTimeRangeExceeded},
		{name: "invalid order type", update: func(r *FuturesOrderHistoryRequest) { r.OrderType = "bogus" }, err: errInvalidOrderType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesGetOrderHistory(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesGetOrderHistory must reject an invalid request")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesGetOrderHistory(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesGetOrderHistory must reject a nil request")
	})
	t.Run("documented orders", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesOrderHistoryRequest{Symbol: currency.BTC, TradeType: "all", Type: "all", Limit: 20}
		if mockTests {
			documented := valid
			req = &documented
			req.ContractCode = documentedDeliveryContract
			req.OrderType = "postOnly"
			req.Statuses = []order.Status{order.Active, order.Filled}
			req.FromID = 110000
			req.Limit = 20
		}
		result, err := e.FuturesGetOrderHistory(t.Context(), req)
		require.NoError(t, err, "FuturesGetOrderHistory must not error")
		if mockTests {
			exp := []FuturesOrderHistoryResponse{
				{
					QueryID:        111000,
					OrderID:        773131315209248768,
					OrderIDString:  "773131315209248768",
					Symbol:         currency.ADA,
					ContractCode:   "ADA201225",
					ContractType:   "quarter",
					LeverageRate:   20,
					Direction:      "buy",
					Offset:         "close",
					Volume:         1,
					Price:          0.0925,
					CreateDate:     types.Time(time.UnixMilli(1604370469629)),
					UpdateTime:     types.Time(time.UnixMilli(1604370469629)),
					OrderSource:    "web",
					OrderPriceType: LegacyOrderPriceType("post_only"),
					Status:         3,
					OrderType:      1,
					FeeAsset:       currency.ADA,
				},
			}
			assert.Equal(t, exp, result, "FuturesGetOrderHistory should decode the documented orders")
			return
		}
		for i := range result {
			assert.Truef(t, result[i].Symbol.Equal(currency.BTC), "FuturesGetOrderHistory should return BTC orders only, not %s", result[i].Symbol)
		}
	})
}

func TestFuturesTradeHistory(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1604318400000)
	for _, tc := range []struct {
		name string
		req  *FuturesTradeHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesTradeHistoryRequest{TradeType: "all"}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid trade type", req: &FuturesTradeHistoryRequest{Symbol: currency.ADA, TradeType: "bogus"}, err: errInvalidTradeType},
		{name: "window too long", req: &FuturesTradeHistoryRequest{Symbol: currency.ADA, TradeType: "all", StartTime: start, EndTime: start.Add(futuresHistoryWindowMaximum + time.Millisecond)}, err: errHistoryTimeRangeExceeded},
		{name: "start after end", req: &FuturesTradeHistoryRequest{Symbol: currency.ADA, TradeType: "all", StartTime: start.Add(time.Millisecond), EndTime: start}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesTradeHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesTradeHistory must reject an invalid request")
		})
	}
	t.Run("documented trades", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesTradeHistoryRequest{Symbol: currency.BTC, TradeType: "all", Limit: 20}
		if mockTests {
			req = &FuturesTradeHistoryRequest{Symbol: currency.ADA, ContractCode: documentedDeliveryContract, TradeType: "openLong", StartTime: start, EndTime: start.Add(futuresHistoryWindowMaximum), Limit: 20}
		}
		result, err := e.FuturesTradeHistory(t.Context(), req)
		require.NoError(t, err, "FuturesTradeHistory must not error")
		if mockTests {
			exp := []FuturesTradeHistoryResponse{
				{
					QueryID:       111000,
					ID:            "113891764710-773135295142658048-1",
					MatchID:       113891764710,
					OrderID:       773135295142658048,
					OrderIDString: "773135295142658048",
					Symbol:        currency.ADA,
					ContractType:  "quarter",
					ContractCode:  "ADA201225",
					Direction:     "buy",
					Offset:        "open",
					TradeVolume:   1,
					TradePrice:    0.092,
					TradeTurnover: 10,
					CreateDate:    types.Time(time.UnixMilli(1604371703183)),
					TradeFee:      -0.021739130434782608,
					Role:          "Maker",
					FeeAsset:      currency.ADA,
					OrderSource:   "web",
				},
			}
			assert.Equal(t, exp, result, "FuturesTradeHistory should decode the documented trades")
			return
		}
		for i := range result {
			assert.Truef(t, result[i].Symbol.Equal(currency.BTC), "FuturesTradeHistory should return BTC trades only, not %s", result[i].Symbol)
		}
	})
}

func TestFuturesPlaceTriggerOrder(t *testing.T) {
	t.Parallel()
	valid := FuturesTriggerOrderRequest{Symbol: currency.ADA, ContractType: "quarter", TriggerType: "smallerOrEqual", TriggerPrice: 0.0895, OrderPrice: 0.0895, OrderPriceType: orderPriceTypeLimit, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 20}
	for _, tc := range []struct {
		name   string
		update func(*FuturesTriggerOrderRequest)
		err    error
	}{
		{name: "no contract", update: func(r *FuturesTriggerOrderRequest) { r.Symbol = currency.EMPTYCODE }, err: errContractUnset},
		{name: "invalid trigger type", update: func(r *FuturesTriggerOrderRequest) { r.TriggerType = "ge" }, err: errInvalidTriggerType},
		{name: "invalid offset", update: func(r *FuturesTriggerOrderRequest) { r.Offset = "bogus" }, err: errInvalidOffset},
		{name: "no offset", update: func(r *FuturesTriggerOrderRequest) { r.Offset = "" }, err: errInvalidOffset},
		{name: "invalid order price type", update: func(r *FuturesTriggerOrderRequest) { r.OrderPriceType = orderPriceTypePostOnly }, err: errInvalidOrderPriceType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesPlaceTriggerOrder(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesPlaceTriggerOrder must reject an invalid order")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesPlaceTriggerOrder(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesPlaceTriggerOrder must reject a nil order")
	})
	t.Run("documented order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			result := placeLiveDeliveryTriggerOrder(t)
			assert.NotEmpty(t, result.OrderIDString, "FuturesPlaceTriggerOrder should return the order's ID")
			return
		}
		req := valid
		result, err := e.FuturesPlaceTriggerOrder(t.Context(), &req)
		require.NoError(t, err, "FuturesPlaceTriggerOrder must not error")
		exp := &FuturesTriggerOrderResponse{
			OrderID:       28312412,
			OrderIDString: "28312412",
		}
		assert.Equal(t, exp, result, "FuturesPlaceTriggerOrder should decode the documented order")
	})
}

func TestFuturesCancelTriggerOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orderIDs string
		symbol         currency.Code
		err            error
	}{
		{name: "no order ID", symbol: currency.ADA, err: order.ErrOrderIDNotSet},
		{name: "too many orders", symbol: currency.ADA, orderIDs: "1,2,3,4,5,6,7,8,9,10,11", err: errCancelOrderLimitExceeded},
		{name: "no underlying", orderIDs: "28312406", err: currency.ErrCurrencyCodeEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesCancelTriggerOrder(t.Context(), tc.symbol, tc.orderIDs)
			require.ErrorIs(t, err, tc.err, "FuturesCancelTriggerOrder must reject an invalid cancellation")
		})
	}
	t.Run("documented cancellation", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		symbol, orderIDs := currency.ADA, "28312406,28312412"
		if !mockTests {
			symbol, orderIDs = currency.BTC, "28312406"
		}
		result, err := e.FuturesCancelTriggerOrder(t.Context(), symbol, orderIDs)
		if !mockTests && err != nil {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "FuturesCancelTriggerOrder must return HTX's refusal to cancel the documented order")
			return
		}
		require.NoError(t, err, "FuturesCancelTriggerOrder must not error")
		require.NotNil(t, result, "FuturesCancelTriggerOrder must return the cancellation's results")
		if mockTests {
			exp := &FuturesCancelOrderResponse{
				Errors: []FuturesCancelOrderError{
					{
						OrderID:      28312406,
						ErrorCode:    1061,
						ErrorMessage: "Thisorderdoesntexist.",
					},
				},
				Successes: "28312412",
			}
			assert.Equal(t, exp, result, "FuturesCancelTriggerOrder should decode the documented cancellation")
			return
		}
		assert.Empty(t, result.Successes, "FuturesCancelTriggerOrder should cancel no order of another account")
	})
}

func TestFuturesCancelAllTriggerOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesCancelAllOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesCancelAllOrdersRequest{ContractType: "this_week"}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid contract type", req: &FuturesCancelAllOrdersRequest{Symbol: currency.ADA, ContractType: "fortnight"}, err: errInvalidContractType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesCancelAllTriggerOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesCancelAllTriggerOrders must reject an invalid request")
		})
	}
	t.Run("documented cancellation", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			placed := placeLiveDeliveryTriggerOrder(t)
			result, err := e.FuturesCancelAllTriggerOrders(t.Context(), &FuturesCancelAllOrdersRequest{Symbol: currency.BTC, ContractCode: deliveryContract(t)})
			require.NoError(t, err, "FuturesCancelAllTriggerOrders must not error")
			assert.Contains(t, strings.Split(result.Successes, ","), placed.OrderIDString, "FuturesCancelAllTriggerOrders should cancel the trigger order")
			return
		}
		result, err := e.FuturesCancelAllTriggerOrders(t.Context(), &FuturesCancelAllOrdersRequest{Symbol: currency.ADA, ContractType: "quarter", Direction: "buy", Offset: "open"})
		require.NoError(t, err, "FuturesCancelAllTriggerOrders must not error")
		exp := &FuturesCancelOrderResponse{
			Errors:    []FuturesCancelOrderError{},
			Successes: "28312413,28312414",
		}
		assert.Equal(t, exp, result, "FuturesCancelAllTriggerOrders should decode the documented cancellation")
	})
}

func TestFuturesQueryTriggerOpenOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *FuturesTriggerOpenOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no underlying", req: &FuturesTriggerOpenOrdersRequest{}, err: currency.ErrCurrencyCodeEmpty},
		{name: "invalid trade type", req: &FuturesTriggerOpenOrdersRequest{Symbol: currency.ADA, TradeType: "bogus"}, err: errInvalidTradeType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.FuturesQueryTriggerOpenOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "FuturesQueryTriggerOpenOrders must reject an invalid request")
		})
	}
	t.Run("documented orders", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &FuturesTriggerOpenOrdersRequest{Symbol: currency.BTC, PageIndex: 1, PageSize: 20}
		if mockTests {
			req = &FuturesTriggerOpenOrdersRequest{Symbol: currency.ADA, ContractCode: documentedDeliveryContract, TradeType: "openLong", PageIndex: 1, PageSize: 20}
		}
		result, err := e.FuturesQueryTriggerOpenOrders(t.Context(), req)
		require.NoError(t, err, "FuturesQueryTriggerOpenOrders must not error")
		require.NotNil(t, result, "FuturesQueryTriggerOpenOrders must return a page")
		if mockTests {
			exp := &FuturesTriggerOpenOrdersResponse{
				Orders: []FuturesTriggerOpenOrder{
					{
						Symbol:         currency.ADA,
						ContractCode:   "ADA201225",
						ContractType:   "quarter",
						TriggerType:    "le",
						Volume:         1,
						OrderType:      1,
						Direction:      "buy",
						Offset:         "open",
						LeverageRate:   20,
						OrderID:        28312415,
						OrderIDString:  "28312415",
						OrderSource:    "api",
						TriggerPrice:   0.0895,
						OrderPrice:     0.0895,
						CreatedAt:      types.Time(time.UnixMilli(1604374041289)),
						OrderPriceType: "limit",
						Status:         2,
					},
				},
				TotalPage:   1,
				CurrentPage: 1,
				TotalSize:   1,
			}
			assert.Equal(t, exp, result, "FuturesQueryTriggerOpenOrders should decode the documented orders")
			return
		}
		for i := range result.Orders {
			assert.Truef(t, result.Orders[i].Symbol.Equal(currency.BTC), "FuturesQueryTriggerOpenOrders should return BTC orders only, not %s", result.Orders[i].Symbol)
		}
	})
}

func TestFuturesQueryTriggerOrderHistory(t *testing.T) {
	t.Parallel()
	valid := FuturesTriggerOrderHistoryRequest{Symbol: currency.ADA, TradeType: "all", Status: "all", CreateDate: 90}
	for _, tc := range []struct {
		name   string
		update func(*FuturesTriggerOrderHistoryRequest)
		err    error
	}{
		{name: "no underlying", update: func(r *FuturesTriggerOrderHistoryRequest) { r.Symbol = currency.EMPTYCODE }, err: currency.ErrCurrencyCodeEmpty},
		{name: "no trade type", update: func(r *FuturesTriggerOrderHistoryRequest) { r.TradeType = "" }, err: errInvalidTradeType},
		{name: "invalid status", update: func(r *FuturesTriggerOrderHistoryRequest) { r.Status = "bogus" }, err: errInvalidOrderStatus},
		{name: "no lookback", update: func(r *FuturesTriggerOrderHistoryRequest) { r.CreateDate = 0 }, err: errInvalidCreateDate},
		{name: "lookback above the maximum", update: func(r *FuturesTriggerOrderHistoryRequest) { r.CreateDate = 91 }, err: errInvalidCreateDate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.update(&req)
			_, err := e.FuturesQueryTriggerOrderHistory(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "FuturesQueryTriggerOrderHistory must reject an invalid request")
		})
	}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.FuturesQueryTriggerOrderHistory(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "FuturesQueryTriggerOrderHistory must reject a nil request")
	})
	t.Run("documented orders", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := valid
		req.PageIndex, req.PageSize = 1, 20
		if mockTests {
			req.ContractCode = documentedDeliveryContract
		} else {
			req.Symbol = currency.BTC
		}
		result, err := e.FuturesQueryTriggerOrderHistory(t.Context(), &req)
		require.NoError(t, err, "FuturesQueryTriggerOrderHistory must not error")
		require.NotNil(t, result, "FuturesQueryTriggerOrderHistory must return a page")
		if mockTests {
			exp := &FuturesTriggerOrderHistoryResponse{
				Orders: []FuturesTriggerHistoryOrder{
					{
						Symbol:          currency.ADA,
						ContractCode:    "ADA201225",
						ContractType:    "quarter",
						TriggerType:     "le",
						Volume:          1,
						OrderType:       1,
						Direction:       "buy",
						Offset:          "open",
						LeverageRate:    20,
						OrderID:         28312415,
						OrderIDString:   "28312415",
						RelationOrderID: "773147284987842560",
						OrderPriceType:  "limit",
						Status:          4,
						OrderSource:     "api",
						TriggerPrice:    0.0895,
						TriggeredPrice:  0.089497,
						OrderPrice:      0.0895,
						CreatedAt:       types.Time(time.UnixMilli(1604374041289)),
						TriggeredAt:     types.Time(time.UnixMilli(1604374277082)),
						OrderInsertAt:   types.Time(time.UnixMilli(1604374277124)),
						UpdateTime:      types.Time(time.UnixMilli(1604374277124)),
					},
				},
				TotalPage:   4,
				CurrentPage: 1,
				TotalSize:   4,
			}
			assert.Equal(t, exp, result, "FuturesQueryTriggerOrderHistory should decode the documented orders")
			return
		}
		for i := range result.Orders {
			assert.Truef(t, result.Orders[i].Symbol.Equal(currency.BTC), "FuturesQueryTriggerOrderHistory should return BTC orders only, not %s", result.Orders[i].Symbol)
		}
	})
}

func TestFormatFuturesPair(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, want string
		pair       currency.Pair
		wantErr    error
	}{
		{name: "empty pair", wantErr: currency.ErrCurrencyPairEmpty},
		{name: "delivery alias", pair: btccwPair, want: "BTC_CW"},
		{name: "lowercase dated pair", pair: currency.NewPair(currency.BTC, currency.NewCode("271231")).Lower(), want: "BTC271231"},
		{name: "stable quote", pair: currency.NewBTCUSDT(), want: "BTC-USDT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := e.formatFuturesPair(tc.pair)
			require.ErrorIs(t, err, tc.wantErr, "formatFuturesPair must return the expected error")
			assert.Equal(t, tc.want, got, "formatFuturesPair should format the alias or contract code")
		})
	}
}

func TestFormatFuturesCode(t *testing.T) {
	t.Parallel()
	formatted, err := e.formatFuturesCode(currency.NewCode("btc"))
	require.NoError(t, err, "formatFuturesCode must not error")
	assert.Equal(t, "BTC", formatted, "formatFuturesCode should use the configured case")
}

func TestResolveDeliveryAlias(t *testing.T) {
	t.Parallel()
	delivered := time.Date(2026, time.November, 20, 8, 0, 0, 0, time.UTC)
	now := delivered.Add(time.Hour)
	week := aliasContract{expiry: currency.NewCode("261127"), delivery: time.Date(2026, time.November, 27, 8, 0, 0, 0, time.UTC)}
	quarter := aliasContract{expiry: currency.NewCode("261225"), delivery: time.Date(2026, time.December, 25, 8, 0, 0, 0, time.UTC)}
	previousWeek := aliasContract{expiry: currency.NewCode("261120"), delivery: delivered}
	const (
		rolledReply = `{"status":"ok","data":[{"symbol":"BTC","contract_code":"BTC261127","contract_type":"this_week","contract_status":1,"delivery_time":"1795766400000"}],"ts":1795162900000}`
		// HTX lists a delivered contract under its alias until it rolls its contracts over
		unrolledReply = `{"status":"ok","data":[{"symbol":"BTC","contract_code":"BTC261120","contract_type":"this_week","contract_status":5,"delivery_time":"1795161600000"}],"ts":1795162900000}`
		errorReply    = `{"status":"error","err_code":1000,"err_msg":"System error.","ts":1795162900000}`
	)
	for _, tc := range []struct {
		name     string
		aliases  map[string]aliasContract
		updated  time.Time
		pair     currency.Pair
		reply    string
		requests int64
		exp      currency.Pair
		err      error
	}{
		{name: "cached current week", aliases: map[string]aliasContract{"CW": week}, pair: btccwPair, exp: currency.NewPair(currency.BTC, week.expiry)},
		{name: "cached next quarter", aliases: map[string]aliasContract{"NQ": quarter}, pair: currency.NewPair(currency.BTC, currency.NewCode("NQ")), exp: currency.NewPair(currency.BTC, quarter.expiry)},
		{name: "lowercase alias", aliases: map[string]aliasContract{"CW": week}, pair: btccwPair.Lower(), exp: currency.NewPair(currency.NewCode("btc"), week.expiry)},
		{name: "underlying kept", aliases: map[string]aliasContract{"CW": week}, pair: currency.NewPair(currency.ETH, currency.NewCode("CW")), exp: currency.NewPair(currency.ETH, week.expiry)},
		{name: "dated contract unchanged", pair: currency.NewPair(currency.BTC, week.expiry), exp: currency.NewPair(currency.BTC, week.expiry)},
		{name: "unknown alias fetched", pair: btccwPair, reply: rolledReply, requests: 1, exp: currency.NewPair(currency.BTC, week.expiry)},
		{name: "delivered alias fetched", aliases: map[string]aliasContract{"CW": previousWeek}, updated: delivered.Add(-time.Hour), pair: btccwPair, reply: rolledReply, requests: 1, exp: currency.NewPair(currency.BTC, week.expiry)},
		{name: "delivered alias fetched within the interval", aliases: map[string]aliasContract{"CW": previousWeek}, updated: now.Add(-deliveryAliasRefreshInterval / 2), pair: btccwPair, exp: currency.NewPair(currency.BTC, previousWeek.expiry)},
		{name: "delivered contract still listed", aliases: map[string]aliasContract{"CW": previousWeek}, updated: now.Add(-deliveryAliasRefreshInterval), pair: btccwPair, reply: unrolledReply, requests: 1, exp: currency.NewPair(currency.BTC, previousWeek.expiry)},
		{name: "alias not listed", pair: currency.NewPair(currency.BTC, currency.NewCode("NQ")), reply: rolledReply, requests: 1, err: errInvalidContractType},
		{name: "contract info refused", pair: btccwPair, reply: errorReply, requests: 1, err: errAPIResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int64
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				assert.Equal(t, "/api/v1/contract_contract_info", r.URL.Path, "resolveDeliveryAlias should fetch the delivery contracts")
				assert.Empty(t, r.URL.RawQuery, "resolveDeliveryAlias should fetch every delivery contract")
				_, err := w.Write([]byte(tc.reply))
				assert.NoError(t, err, "Write should not error")
			}))
			ex.now = func() time.Time { return now }
			ex.deliveryAliases, ex.deliveryAliasesUpdated = tc.aliases, tc.updated
			result, err := ex.resolveDeliveryAlias(t.Context(), tc.pair)
			require.ErrorIs(t, err, tc.err, "resolveDeliveryAlias must return the expected error")
			assert.Equal(t, tc.exp, result, "resolveDeliveryAlias should return the contract the alias stands for")
			assert.Equal(t, tc.requests, requests.Load(), "resolveDeliveryAlias should fetch the contracts only when the alias is unknown or delivered")
		})
	}
}

func TestRefreshDeliveryAliases(t *testing.T) {
	t.Parallel()
	ex := newTestExchange(t)
	require.NoError(t, ex.refreshDeliveryAliases(t.Context()), "refreshDeliveryAliases must not error")
	if mockTests {
		exp := map[string]aliasContract{
			"CW": {expiry: currency.NewCode("261127"), delivery: time.UnixMilli(1795766400000)},
			"NW": {expiry: currency.NewCode("261204"), delivery: time.UnixMilli(1796371200000)},
			"CQ": {expiry: currency.NewCode("261225"), delivery: time.UnixMilli(1798185600000)},
		}
		assert.Equal(t, exp, ex.deliveryAliases, "refreshDeliveryAliases should cache the recorded contracts")
		return
	}
	// HTX lists only the aliases it offers at the time, and listed no next quarter contract in November 2026
	assert.Contains(t, ex.deliveryAliases, "CW", "refreshDeliveryAliases should cache the current week's contract")
	for alias, contract := range ex.deliveryAliases {
		assert.Containsf(t, validContractExpiryCodes, alias, "refreshDeliveryAliases should cache delivery aliases only, not %s", alias)
		assert.Truef(t, contract.delivery.After(time.Now()), "the %s contract should deliver in the future", alias)
	}
}

func TestCacheDeliveryAliases(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.November, 23, 6, 0, 0, 0, time.UTC)
	weekDelivery := types.Time(time.Date(2026, time.November, 27, 8, 0, 0, 0, time.UTC))
	contracts := []FuturesContractInfoResponse{
		{ContractCode: "BTC261127", ContractType: "this_week", ContractStatus: 1, DeliveryTime: weekDelivery},
		{ContractCode: "ETH261127", ContractType: "this_week", ContractStatus: 5, DeliveryTime: weekDelivery},
		{ContractCode: "BTC261204", ContractType: "next_week", ContractStatus: 5, DeliveryTime: types.Time(time.Date(2026, time.December, 4, 8, 0, 0, 0, time.UTC))},
		{ContractCode: "BTC261225", ContractType: "quarter", ContractStatus: 7, DeliveryTime: types.Time(time.Date(2026, time.December, 25, 8, 0, 0, 0, time.UTC))},
		{ContractCode: "BTC270326", ContractType: "next_quarter", ContractStatus: 6},
		{ContractCode: "BTC270625", ContractType: "unlisted_type", ContractStatus: 1},
	}
	previous := map[string]aliasContract{"CW": {expiry: currency.NewCode("261120")}}
	for _, tc := range []struct {
		name      string
		contracts []FuturesContractInfoResponse
		exp       map[string]aliasContract
		updated   time.Time
		err       error
	}{
		{
			name:      "tradable contracts",
			contracts: contracts,
			exp: map[string]aliasContract{
				"CW": {expiry: currency.NewCode("261127"), delivery: weekDelivery.Time()},
				"NW": {expiry: currency.NewCode("261204"), delivery: time.Date(2026, time.December, 4, 8, 0, 0, 0, time.UTC)},
				"CQ": {expiry: currency.NewCode("261225"), delivery: time.Date(2026, time.December, 25, 8, 0, 0, 0, time.UTC)},
			},
			updated: now,
		},
		{
			name:      "inconsistent expiry",
			contracts: []FuturesContractInfoResponse{contracts[0], {ContractCode: "ETH261204", ContractType: "this_week", ContractStatus: 1}},
			exp:       previous,
			err:       errInconsistentContractExpiry,
		},
		{
			name:      "contract code too short",
			contracts: []FuturesContractInfoResponse{{ContractCode: "BT", ContractType: "this_week", ContractStatus: 1}},
			exp:       previous,
			err:       currency.ErrCreatingPair,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := &Exchange{deliveryAliases: previous, now: func() time.Time { return now }}
			err := ex.cacheDeliveryAliases(tc.contracts)
			require.ErrorIs(t, err, tc.err, "cacheDeliveryAliases must return the expected error")
			assert.Equal(t, tc.exp, ex.deliveryAliases, "cacheDeliveryAliases should cache the contracts that trade, keeping the previous aliases on error")
			assert.Equal(t, tc.updated, ex.deliveryAliasesUpdated, "cacheDeliveryAliases should record when it cached the aliases")
		})
	}
}

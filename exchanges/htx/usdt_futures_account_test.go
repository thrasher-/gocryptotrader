package htx

import (
	"io"
	"math"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// testPreciseNumber returns the PreciseNumber a reply's numeric text decodes to
func testPreciseNumber(t *testing.T, s string) types.PreciseNumber {
	t.Helper()
	n, err := types.NewPreciseNumberFromString(s)
	require.NoError(t, err, "NewPreciseNumberFromString must not error")
	return n
}

// newAssetModeServerExchange returns an exchange whose asset mode requests a test server answers with reply, checking a
// setter sends body
func newAssetModeServerExchange(t *testing.T, body, reply string) *Exchange {
	t.Helper()
	return newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v5/account/asset_mode", r.URL.Path, "the request should reach the asset mode endpoint")
		if r.Method == http.MethodPost {
			sent, err := io.ReadAll(r.Body)
			if assert.NoError(t, err, "ReadAll should not error") {
				assert.JSONEq(t, body, string(sent), "the setter should send only the asset mode")
			}
		}
		_, err := w.Write([]byte(reply))
		assert.NoError(t, err, "Write should not error")
	}))
}

func TestGetV5AccountBalance(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetV5AccountBalance(t.Context())
	require.NoError(t, err, "GetV5AccountBalance must not error")
	require.NotNil(t, result, "GetV5AccountBalance must return the balance")
	if mockTests {
		exp := &V5AccountBalanceResponse{
			State:       "normal",
			CreatedTime: types.Time(time.UnixMilli(1755246156916)),
			UpdatedTime: types.Time(time.UnixMilli(1766390998717)),
			Details: []V5CurrencyBalance{
				{
					Currency:          currency.USDT,
					Equity:            types.Number(113.54054123314609),
					IsolatedEquity:    types.Number(0.5),
					Available:         types.Number(113.54054123314609),
					IsolatedAvailable: types.Number(30),
					WithdrawAvailable: types.Number(113.54054123314609),
					AvailableMargin:   types.Number(113.54054123314609),
					CreatedTime:       types.Time(time.UnixMilli(1755261041303)),
					UpdatedTime:       types.Time(time.UnixMilli(1767771949096)),
				},
			},
		}
		assert.Equal(t, exp, result, "GetV5AccountBalance should decode the balance")
		return
	}
	assert.NotEmpty(t, result.State, "GetV5AccountBalance should return the account state")
	for i := range result.Details {
		assert.Falsef(t, result.Details[i].Currency.IsEmpty(), "GetV5AccountBalance should return balance %d's currency", i)
	}
}

func TestSetV5AssetMode(t *testing.T) {
	t.Parallel()
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.SetV5AssetMode(t.Context(), 99)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse an undocumented asset mode")
			return
		}
		result, err := e.SetV5AssetMode(t.Context(), 1)
		require.NoError(t, err, "SetV5AssetMode must not error")
		// HTX's documented reply to setting mode 1 carries mode 0
		exp := &V5AssetModeResponse{AssetMode: 0}
		assert.Equal(t, exp, result, "SetV5AssetMode should decode the asset mode")
	})
	t.Run("legacy mode 0 sent", func(t *testing.T) {
		t.Parallel()
		result, err := newAssetModeServerExchange(t, `{"asset_mode":0}`, `{"code":200,"data":{"asset_mode":0}}`).SetV5AssetMode(t.Context(), 0)
		require.NoError(t, err, "SetV5AssetMode must not error")
		assert.Equal(t, &V5AssetModeResponse{AssetMode: 0}, result, "SetV5AssetMode should send and confirm HTX's legacy mode 0")
	})
	for _, tc := range []struct {
		name, reply string
		err         error
		exp         *V5AssetModeResponse
	}{
		{name: "confirming reply", reply: `{"code":200,"data":{"asset_mode":1}}`, exp: &V5AssetModeResponse{AssetMode: 1}},
		{name: "reply confirming mode 0", reply: `{"code":200,"data":{"asset_mode":0}}`, exp: &V5AssetModeResponse{AssetMode: 0}},
		{name: "empty object", reply: `{"code":200,"data":{}}`, err: errAssetModeUnconfirmed},
		{name: "null data", reply: `{"code":200,"data":null}`, err: errAssetModeUnconfirmed},
		{name: "no data", reply: `{"code":200}`, err: errAssetModeUnconfirmed},
		{name: "null asset mode", reply: `{"code":200,"data":{"asset_mode":null}}`, err: errAssetModeUnconfirmed},
		{name: "English table's assets_mode key", reply: `{"code":200,"data":{"assets_mode":1}}`, err: errAssetModeUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newAssetModeServerExchange(t, `{"asset_mode":1}`, tc.reply)
			result, err := ex.SetV5AssetMode(t.Context(), 1)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "SetV5AssetMode must refuse a reply not confirming the asset mode")
				assert.Nil(t, result, "SetV5AssetMode should return no asset mode with the error")
				return
			}
			require.NoError(t, err, "SetV5AssetMode must not error")
			assert.Equal(t, tc.exp, result, "SetV5AssetMode should return the asset mode the reply confirms")
		})
	}
}

func TestV5AssetModeResponseUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, data string
		exp        V5AssetModeResponse
		err        error
	}{
		{name: "mode 0", data: `{"asset_mode":0}`, exp: V5AssetModeResponse{AssetMode: 0}},
		{name: "mode 2", data: `{"asset_mode":2}`, exp: V5AssetModeResponse{AssetMode: 2}},
		{name: "no asset mode", data: `{}`, err: errAssetModeUnconfirmed},
		{name: "null asset mode", data: `{"asset_mode":null}`, err: errAssetModeUnconfirmed},
		{name: "English table's assets_mode key", data: `{"assets_mode":1}`, err: errAssetModeUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := V5AssetModeResponse{AssetMode: 7}
			err := result.UnmarshalJSON([]byte(tc.data))
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "UnmarshalJSON must refuse an object without the asset mode")
				assert.Equal(t, V5AssetModeResponse{AssetMode: 7}, result, "UnmarshalJSON should leave the asset mode unchanged on failure")
				return
			}
			require.NoError(t, err, "UnmarshalJSON must not error")
			assert.Equal(t, tc.exp, result, "UnmarshalJSON should decode the asset mode")
		})
	}
	t.Run("malformed object", func(t *testing.T) {
		t.Parallel()
		var result V5AssetModeResponse
		assert.Error(t, result.UnmarshalJSON([]byte(`{"asset_mode":"1"`)), "UnmarshalJSON should reject malformed JSON")
	})
}

func TestGetV5AssetMode(t *testing.T) {
	t.Parallel()
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetV5AssetMode(t.Context())
		require.NoError(t, err, "GetV5AssetMode must not error")
		require.NotNil(t, result, "GetV5AssetMode must return the asset mode")
		if mockTests {
			exp := &V5AssetModeResponse{AssetMode: 1}
			assert.Equal(t, exp, result, "GetV5AssetMode should decode the asset mode")
			return
		}
		assert.Contains(t, []uint64{0, 1, 2}, result.AssetMode, "GetV5AssetMode should return a documented asset mode")
	})
	for _, tc := range []struct{ name, reply string }{
		{name: "empty object", reply: `{"code":200,"data":{}}`},
		{name: "null data", reply: `{"code":200,"data":null}`},
		{name: "English table's assets_mode key", reply: `{"code":200,"data":{"assets_mode":1}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := newAssetModeServerExchange(t, "", tc.reply).GetV5AssetMode(t.Context())
			require.ErrorIs(t, err, errAssetModeUnconfirmed, "GetV5AssetMode must refuse a reply without the asset mode")
		})
	}
}

func TestSetV5FeeDeductionCurrency(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.SetV5FeeDeductionCurrency(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "SetV5FeeDeductionCurrency must reject a nil request")
	})
	t.Run("no deduction currency", func(t *testing.T) {
		t.Parallel()
		_, err := e.SetV5FeeDeductionCurrency(t.Context(), &V5SetFeeDeductionCurrencyRequest{FeeOption: 1})
		require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "SetV5FeeDeductionCurrency must require a deduction currency")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.SetV5FeeDeductionCurrency(t.Context(), &V5SetFeeDeductionCurrencyRequest{FeeOption: 99, DeductionCurrency: currency.NewCode("INVALID")})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse an undocumented fee deduction setting")
			return
		}
		result, err := e.SetV5FeeDeductionCurrency(t.Context(), &V5SetFeeDeductionCurrencyRequest{FeeOption: 1, DeductionCurrency: currency.NewCode("htx")})
		require.NoError(t, err, "SetV5FeeDeductionCurrency must not error")
		exp := &V5FeeDeductionCurrencyResponse{FeeOption: 1, DeductionCurrency: currency.NewCode("htx")}
		assert.Equal(t, exp, result, "SetV5FeeDeductionCurrency should decode the setting")
	})
}

func TestGetV5FeeDeductionCurrency(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetV5FeeDeductionCurrency(t.Context())
	require.NoError(t, err, "GetV5FeeDeductionCurrency must not error")
	require.NotNil(t, result, "GetV5FeeDeductionCurrency must return the setting")
	if mockTests {
		exp := &V5FeeDeductionCurrencyResponse{FeeOption: 1, DeductionCurrency: currency.NewCode("htx")}
		assert.Equal(t, exp, result, "GetV5FeeDeductionCurrency should decode the setting")
		return
	}
	assert.Contains(t, []uint64{0, 1}, result.FeeOption, "GetV5FeeDeductionCurrency should return a documented fee option")
}

func TestGetV5AccountBills(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5AccountBillsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "limit above the maximum", req: &V5AccountBillsRequest{Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5AccountBillsRequest{StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5AccountBills(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5AccountBills must reject an invalid request")
		})
	}
	t.Run("transfers to spot", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetV5AccountBills(t.Context(), &V5AccountBillsRequest{MarginMode: "cross", Type: "15", Limit: 10, Direction: "next"})
		require.NoError(t, err, "GetV5AccountBills must not error")
		if mockTests {
			exp := []V5AccountBillResponse{
				{
					ID:          "7071168",
					Type:        "15",
					MarginMode:  "cross",
					Currency:    currency.USDT,
					Amount:      types.Number(-1),
					CreatedTime: types.Time(time.UnixMilli(1767694969541)),
				},
			}
			assert.Equal(t, exp, result, "GetV5AccountBills should decode the records")
			return
		}
		for i := range result {
			assert.Equalf(t, "15", result[i].Type, "GetV5AccountBills should return record %d of the requested type", i)
		}
	})
}

func TestV5UniversalTransfer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5UniversalTransferRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "zero amount", req: &V5UniversalTransferRequest{Currency: currency.USDT, FromAccountType: "spot", ToAccountType: "linear-swap"}, err: errInvalidTransferAmount},
		{name: "amount above the signed 64-bit maximum", req: &V5UniversalTransferRequest{Amount: math.MaxInt64 + 1, Currency: currency.USDT, FromAccountType: "spot", ToAccountType: "linear-swap"}, err: errInvalidTransferAmount},
		{name: "no currency", req: &V5UniversalTransferRequest{Amount: 1, FromAccountType: "spot", ToAccountType: "linear-swap"}, err: currency.ErrCurrencyCodeEmpty},
		{name: "no source account type", req: &V5UniversalTransferRequest{Amount: 1, Currency: currency.USDT, ToAccountType: "linear-swap"}, err: errInvalidTransferType},
		{name: "no destination account type", req: &V5UniversalTransferRequest{Amount: 1, Currency: currency.USDT, FromAccountType: "spot"}, err: errInvalidTransferType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.V5UniversalTransfer(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "V5UniversalTransfer must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name   string
		amount uint64
	}{
		{name: "documented amount", amount: 123},
		{name: "signed 64-bit maximum", amount: math.MaxInt64},
	} {
		t.Run(tc.name+" sent as an exact integer", func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body V5UniversalTransferRequest
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the transfer body should decode") {
					assert.Equal(t, tc.amount, body.Amount, "the transfer should send its amount as an exact integer")
				}
				_, err := w.Write([]byte(`{"code":200,"message":"Success","data":{"transfer_id":123456}}`))
				assert.NoError(t, err, "Write should not error")
			}))
			_, err := ex.V5UniversalTransfer(t.Context(), &V5UniversalTransferRequest{Amount: tc.amount, Currency: currency.BTC, FromAccountType: "spot", ToAccountType: "linear-swap"})
			require.NoError(t, err, "V5UniversalTransfer must not error")
		})
	}
	t.Run("dedicated rate limit", func(t *testing.T) {
		t.Parallel()
		var sent atomic.Int32
		ex := newTestServerExchange(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
		require.NoError(t, ex.EnableRateLimiter(), "EnableRateLimiter must not error")
		// An hour's refill makes the routing observable without timing assertions or sleeps
		limits := newRateLimits()
		limits[htxUniversalTransfer] = request.NewRateLimitWithWeight(time.Hour, 1, 1)
		request.WithLimiter(limits)(ex.Requester)
		require.NoError(t, limits[htxUniversalTransfer].RateLimit(t.Context()), "the dedicated allowance must be exhausted")
		_, err := ex.V5UniversalTransfer(request.WithDelayNotAllowed(t.Context()), &V5UniversalTransferRequest{Amount: 1, Currency: currency.USDT, FromAccountType: "spot", ToAccountType: "linear-swap"})
		require.ErrorIs(t, err, request.ErrDelayNotAllowed, "V5UniversalTransfer must wait for its exhausted dedicated allowance")
		assert.Zero(t, sent.Load(), "a rate limited transfer should not reach the server")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.V5UniversalTransfer(t.Context(), &V5UniversalTransferRequest{Amount: 1, Currency: currency.NewCode("INVALID"), FromAccountType: "spot", ToAccountType: "linear-swap"})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse a transfer of an unknown currency")
			return
		}
		result, err := e.V5UniversalTransfer(t.Context(), &V5UniversalTransferRequest{Amount: 123, Currency: currency.NewCode("HTX"), FromAccountType: "spot", ToAccountType: "linear-swap", ToAssetType: "HTX"})
		require.NoError(t, err, "V5UniversalTransfer must not error")
		exp := &V5UniversalTransferResponse{TransferID: 123456}
		assert.Equal(t, exp, result, "V5UniversalTransfer should decode the transfer ID")
	})
}

func TestGetV5UniversalTransferRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5UniversalTransferRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "limit above the maximum", req: &V5UniversalTransferRecordsRequest{Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5UniversalTransferRecordsRequest{StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5UniversalTransferRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5UniversalTransferRecords must reject an invalid request")
		})
	}
	for _, tc := range []struct{ name, raw string }{
		{name: "large quoted transfer ID", raw: `"9223372036854775807"`},
		{name: "large bare transfer ID", raw: `9223372036854775807`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(`{"code":200,"data":[{"transfer_id":` + tc.raw + `}]}`))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.GetV5UniversalTransferRecords(t.Context(), &V5UniversalTransferRecordsRequest{})
			require.NoError(t, err, "GetV5UniversalTransferRecords must not error")
			exp := []V5UniversalTransferRecordResponse{{TransferID: testPreciseNumber(t, "9223372036854775807")}}
			assert.Equal(t, exp, result, "GetV5UniversalTransferRecords should keep every digit of the transfer ID")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5UniversalTransferRecordsRequest{Currency: currency.USDT, Limit: 10}
		if mockTests {
			req = &V5UniversalTransferRecordsRequest{Currency: currency.USDT, StartTime: time.UnixMilli(1757875840000), EndTime: time.UnixMilli(1757875890000), From: 12345, Limit: 100, Direction: "next"}
		}
		result, err := e.GetV5UniversalTransferRecords(t.Context(), req)
		require.NoError(t, err, "GetV5UniversalTransferRecords must not error")
		if mockTests {
			exp := []V5UniversalTransferRecordResponse{
				{
					ID:              12345,
					TransferID:      testPreciseNumber(t, "12345"),
					Amount:          types.Number(10),
					Currency:        currency.USDT,
					Status:          "success",
					FromAccountType: "spot",
					ToAccountType:   "margin",
					ToAssetType:     "ETHUSDT",
					TransferTime:    types.Time(time.Unix(1770357494, 0)),
				},
				{
					ID:              12346,
					TransferID:      testPreciseNumber(t, "12346"),
					Amount:          types.Number(10),
					Currency:        currency.NewCode("HTX"),
					Status:          "success",
					FromAccountType: "spot",
					ToAccountType:   "inear-swap",
					ToAssetType:     "HTX",
					TransferTime:    types.Time(time.Unix(1770357495, 0)),
				},
				{
					ID:              12347,
					TransferID:      testPreciseNumber(t, "12347"),
					Amount:          types.Number(10),
					Currency:        currency.USDT,
					Status:          "success",
					FromAccountType: "spot",
					ToAccountType:   "otc",
					TransferTime:    types.Time(time.Unix(1770357496, 0)),
				},
			}
			assert.Equal(t, exp, result, "GetV5UniversalTransferRecords should decode the records")
			return
		}
		for i := range result {
			assert.Truef(t, result[i].Currency.Equal(currency.USDT), "GetV5UniversalTransferRecords should return record %d in the requested currency", i)
		}
	})
}

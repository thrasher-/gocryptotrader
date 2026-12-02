package htx

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/collateral"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fundingrate"
	"github.com/thrasher-corp/gocryptotrader/exchanges/futures"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
	"github.com/thrasher-corp/gocryptotrader/types/decimal"
)

func TestAppendFuturesCandles(t *testing.T) {
	t.Parallel()
	start := time.Unix(100, 0)
	end := time.Unix(200, 0)
	type testCase struct {
		name     string
		candles  []FuturesKlineResponse
		expected int
	}
	for _, tc := range []testCase{
		{
			name: "inclusive range and field mapping",
			candles: []FuturesKlineResponse{
				{IDTimestamp: types.Time(start), Open: 1, High: 2, Low: 0.5, Close: 1.5, Amount: 0.003, Volume: 3},
				{IDTimestamp: types.Time(end), Open: 4, High: 5, Low: 3.5, Close: 4.5, Volume: 6},
			},
			expected: 2,
		},
		{
			name: "outside range",
			candles: []FuturesKlineResponse{
				{IDTimestamp: types.Time(start.Add(-time.Second))},
				{IDTimestamp: types.Time(end.Add(time.Second))},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := appendFuturesCandles(nil, tc.candles, start, end)
			require.Len(t, result, tc.expected, "appendFuturesCandles must return the expected candles")
			if tc.expected == 0 {
				return
			}
			assert.Equal(t, start, result[0].Time, "candle time should map")
			assert.Equal(t, float64(1), result[0].Open, "open should map")
			assert.Equal(t, float64(2), result[0].High, "high should map")
			assert.Equal(t, float64(0.5), result[0].Low, "low should map")
			assert.Equal(t, float64(1.5), result[0].Close, "close should map")
			assert.Equal(t, 0.003, result[0].Volume, "volume should be the base currency amount, not the contracts")
		})
	}
}

func TestAppendSpotCandles(t *testing.T) {
	t.Parallel()
	start, end := time.Unix(1795406940, 0), time.Unix(1795407000, 0)
	candles := []KlineResponse{
		{IDTimestamp: types.Time(start.Add(-time.Minute)), Open: 1},
		{IDTimestamp: types.Time(start), Open: 61266.34, Close: 61266.34, Low: 61266.34, High: 61266.34, Amount: 1.7138285068114e-05, Volume: 1.0499999999999954, Count: 1},
		{IDTimestamp: types.Time(end.Add(time.Minute)), Open: 1},
	}
	exp := []kline.Candle{{Time: start, Open: 61266.34, High: 61266.34, Low: 61266.34, Close: 61266.34, Volume: 1.7138285068114e-05, QuoteVolume: 1.0499999999999954}}
	assert.Equal(t, exp, appendSpotCandles(nil, candles, start, end), "appendSpotCandles should keep the window's candles with their base volume and quote turnover")
}

func TestAppendLinearSwapCandles(t *testing.T) {
	t.Parallel()
	start, end := time.Unix(1795406640, 0), time.Unix(1795406700, 0)
	candles := []LinearSwapKlineResponse{
		{ID: types.Time(start.Add(-time.Minute)), Open: 1},
		{ID: types.Time(start), Open: 61277, Close: 61246.7, High: 61281.5, Low: 61246.7, Amount: 0.57, Volume: 570, TradeTurnover: 34920.1822, Count: 17},
		{ID: types.Time(end.Add(time.Minute)), Open: 1},
	}
	exp := []kline.Candle{{Time: start, Open: 61277, High: 61281.5, Low: 61246.7, Close: 61246.7, Volume: 0.57, QuoteVolume: 34920.1822}}
	assert.Equal(t, exp, appendLinearSwapCandles(nil, candles, start, end), "appendLinearSwapCandles should keep the window's candles with their base volume and USDT turnover")
}

// fundingHistoryWindow returns the window the funding history tests ask for: the day the recordings hold in mock tests,
// and the last day live
func fundingHistoryWindow() (start, end time.Time) {
	if mockTests {
		start = time.Date(2026, time.November, 22, 0, 0, 0, 0, time.UTC)
		return start, start.Add(24 * time.Hour)
	}
	end = time.Now().UTC()
	return end.Add(-24 * time.Hour), end
}

func TestGetHistoricalFundingRates(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetHistoricalFundingRates(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "GetHistoricalFundingRates must reject a nil request")
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.Spot})
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetHistoricalFundingRates must reject unsupported assets")
	})
	t.Run("empty pair", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.CoinMarginedFutures})
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetHistoricalFundingRates must require a pair")
	})
	t.Run("null reply", func(t *testing.T) {
		t.Parallel()
		ex := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate_history", `null`, nil)
		resp, err := ex.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair})
		require.ErrorIs(t, err, errExpectedResponseBody, "GetHistoricalFundingRates must refuse a reply without its rates")
		assert.Nil(t, resp, "GetHistoricalFundingRates should return no rates with the error")
	})
	start, end := fundingHistoryWindow()
	for _, tc := range []struct {
		a    asset.Item
		pair currency.Pair
		exp  *fundingrate.HistoricalRates
	}{
		{a: asset.CoinMarginedFutures, pair: btcusdPair, exp: &fundingrate.HistoricalRates{
			Exchange:  e.Name,
			Asset:     asset.CoinMarginedFutures,
			Pair:      btcusdPair,
			StartDate: start,
			EndDate:   end,
			FundingRates: []fundingrate.Rate{
				{
					Time: time.Unix(1795305600, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				{
					Time: time.Unix(1795334400, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				{
					Time: time.Unix(1795363200, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
				{
					Time: time.Unix(1795392000, 0),
					Rate: decimal.MustFromFloat(0.0001),
				},
			},
		}},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, exp: &fundingrate.HistoricalRates{
			Exchange:  e.Name,
			Asset:     asset.USDTMarginedFutures,
			Pair:      btcusdtPair,
			StartDate: start,
			EndDate:   end,
			FundingRates: []fundingrate.Rate{
				{
					Time: time.Unix(1795305600, 0),
					Rate: decimal.MustFromFloat(-0.00007856144917864),
				},
				{
					Time: time.Unix(1795334400, 0),
					Rate: decimal.MustFromFloat(-0.000065270746578561),
				},
				{
					Time: time.Unix(1795363200, 0),
					Rate: decimal.MustFromFloat(0.000028041759300971),
				},
				{
					Time: time.Unix(1795392000, 0),
					Rate: decimal.MustFromFloat(0.000058996903193694),
				},
			},
		}},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			result, err := e.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: tc.a, Pair: tc.pair, StartDate: start, EndDate: end})
			require.NoErrorf(t, err, "GetHistoricalFundingRates must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetHistoricalFundingRates should return the window's funding rates, oldest first")
				return
			}
			require.NotEmpty(t, result.FundingRates, "GetHistoricalFundingRates must return the day's funding rates")
			for _, rate := range result.FundingRates {
				assert.Falsef(t, rate.Time.Before(start) || rate.Time.After(end), "the funding rate at %s should be inside the window", rate.Time)
			}
		})
	}
	for _, bounded := range []bool{false, true} {
		t.Run(fmt.Sprintf("exact millisecond bounds/%t", bounded), func(t *testing.T) {
			t.Parallel()
			at := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
			body := fmt.Sprintf(`{"code":200,"data":[{"id":"1","funding_time":"%d","funding_rate":"0.001"},{"id":"2","funding_time":"%d","funding_rate":"0.002"},{"id":"3","funding_time":"%d","funding_rate":"0.003"}]}`, at.UnixMilli(), at.Add(time.Second).UnixMilli(), at.Add(2*time.Second).UnixMilli())
			h := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate_history", body, nil)
			req := &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair}
			if bounded {
				req.StartDate = at.Add(500 * time.Millisecond)
				req.EndDate = at.Add(1500 * time.Millisecond)
			}
			result, err := h.GetHistoricalFundingRates(t.Context(), req)
			require.NoError(t, err, "funding history must decode")
			if bounded {
				require.Len(t, result.FundingRates, 1, "only the exact requested interval must remain")
				assert.Equal(t, at.Add(time.Second), result.FundingRates[0].Time.UTC(), "sub-second bounds should exclude earlier and later settlements")
			} else {
				require.Len(t, result.FundingRates, 3, "omitted dates must preserve all settlements")
			}
		})
	}
	type testCase struct {
		name       string
		start, end time.Time
		wantErr    error
	}
	for _, tc := range []testCase{
		{name: "reversed bounds", start: time.Date(2020, time.January, 2, 0, 0, 0, 0, time.UTC), end: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC), wantErr: common.ErrStartAfterEnd},
		{name: "equal bounds", start: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC), end: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC), wantErr: common.ErrStartEqualsEnd},
		{name: "start after default end", start: time.Now().UTC().Add(24 * time.Hour), wantErr: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var sent atomic.Int32
			h := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate_history", `{"code":200,"data":[]}`, func(*http.Request) { sent.Add(1) })
			_, err := h.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, StartDate: tc.start, EndDate: tc.end})
			require.ErrorIs(t, err, tc.wantErr, "invalid funding bounds must return their validation error")
			assert.Zero(t, sent.Load(), "invalid funding bounds should not reach HTTP")
		})
	}
	t.Run("repeated funding cursor", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
		rows := make([]string, 50)
		for i := range rows {
			rows[i] = fmt.Sprintf(`{"id":"%d","funding_time":"%d","funding_rate":"0.001"}`, i+1, at.Add(time.Duration(i)*time.Millisecond).UnixMilli())
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var sent atomic.Int32
		h := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate_history", `{"code":200,"data":[`+strings.Join(rows, ",")+`]}`, func(*http.Request) {
			if sent.Add(1) > 2 {
				// Bound the test if cursor termination regresses.
				cancel()
			}
		})
		result, err := h.GetHistoricalFundingRates(ctx, &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, StartDate: at, EndDate: at.Add(time.Minute)})
		require.NoError(t, err, "repeated cursor must stop funding pagination")
		assert.Len(t, result.FundingRates, 50, "repeated page should not duplicate funding rates")
		assert.Equal(t, int32(2), sent.Load(), "non-advancing cursor should stop after the repeated page")
	})
	type fundingWindowCase struct {
		name       string
		start, end time.Time
	}
	for _, tc := range []fundingWindowCase{
		{name: "over 90 days", start: time.Now().UTC().Add(-100 * 24 * time.Hour), end: time.Now().UTC()},
		{name: "old historical range", start: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC), end: time.Date(2020, time.January, 8, 0, 0, 0, 0, time.UTC)},
		{name: "start only", start: time.Now().UTC().Add(-72 * time.Hour)},
		{name: "end only", end: time.Date(2020, time.January, 8, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			before := time.Now().UTC()
			var calls atomic.Int32
			var cursors []string
			h := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				startMillis, err := strconv.ParseInt(query.Get("start_time"), 10, 64)
				if !assert.NoError(t, err, "funding start should be sent") {
					return
				}
				endMillis, err := strconv.ParseInt(query.Get("end_time"), 10, 64)
				if !assert.NoError(t, err, "funding end should be sent") {
					return
				}
				if tc.end.IsZero() {
					assert.GreaterOrEqual(t, endMillis, before.UnixMilli(), "omitted end should default to now")
					assert.LessOrEqual(t, endMillis, time.Now().UnixMilli(), "default end should not be in the future")
				} else {
					assert.Equal(t, tc.end.UnixMilli(), endMillis, "explicit end should be preserved")
				}
				if tc.start.IsZero() {
					assert.Equal(t, endMillis-int64((48*time.Hour)/time.Millisecond), startMillis, "omitted start should use a 48-hour range")
				} else {
					assert.Equal(t, tc.start.UnixMilli(), startMillis, "explicit start should be preserved without truncation")
				}
				assert.Equal(t, "next", query.Get("direct"), "history should use the documented cursor direction")
				cursors = append(cursors, query.Get("from"))
				switch calls.Add(1) {
				case 1:
					rows := make([]string, 50)
					for i := range rows {
						rows[i] = fmt.Sprintf(`{"id":"%d","funding_time":"%d","funding_rate":"0.001"}`, 100-i, startMillis+int64(100-i))
					}
					_, _ = fmt.Fprintf(w, `{"code":200,"data":[%s]}`, strings.Join(rows, ","))
				case 2:
					_, _ = fmt.Fprintf(w, `{"code":200,"data":[{"id":"51","funding_time":"%d","funding_rate":"0.001"},{"id":"50","funding_time":"%d","funding_rate":"0.002"}]}`, startMillis+51, startMillis+50)
				default:
					http.Error(w, "unexpected funding page", http.StatusBadRequest)
				}
			}))
			result, err := h.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, StartDate: tc.start, EndDate: tc.end})
			require.NoError(t, err, "funding history must support its own time range")
			require.Len(t, result.FundingRates, 51, "every page must be retained with duplicate timestamps removed")
			assert.True(t, result.FundingRates[0].Time.Before(result.FundingRates[50].Time), "funding rates should be sorted oldest first")
			assert.Equal(t, []string{"", "51"}, cursors, "funding cursor should advance independently of the time range")
			assert.Equal(t, tc.start, result.StartDate, "request start should remain unchanged")
			assert.Equal(t, tc.end, result.EndDate, "request end should remain unchanged")
		})
	}
	at := time.UnixMilli(1604312615051)
	t.Run("coin margined page", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/swap-api/v1/swap_historical_funding_rate", `{"status":"ok","data":{"total_page":1,"current_page":1,"total_size":1,"data":[{"funding_rate":"0.001","funding_time":"1604312615051","contract_code":"BTC-USD"}]}}`, nil)
		got, err := h.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.CoinMarginedFutures, Pair: btcusdPair, StartDate: at.Add(-time.Minute), EndDate: at.Add(time.Minute)})
		require.NoError(t, err, "GetHistoricalFundingRates must not error")
		require.Len(t, got.FundingRates, 1, "one funding rate must be returned")
		assert.Equal(t, at, got.FundingRates[0].Time, "funding time should match")
		assert.Equal(t, "0.001", got.FundingRates[0].Rate.String(), "funding rate should match")
	})
	t.Run("USDT margined window", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v5/market/funding_rate_history", `{"code":200,"data":[{"id":"1","funding_rate":"0.001","funding_time":"1604312615051","contract_code":"BTC-USDT"}]}`, func(r *http.Request) {
			assert.Equal(t, strconv.FormatInt(at.Add(-time.Minute).UnixMilli(), 10), r.URL.Query().Get("start_time"), "start time should be sent")
			assert.Equal(t, strconv.FormatInt(at.Add(time.Minute).UnixMilli(), 10), r.URL.Query().Get("end_time"), "end time should be sent")
		})
		got, err := h.GetHistoricalFundingRates(t.Context(), &fundingrate.HistoricalRatesRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, StartDate: at.Add(-time.Minute), EndDate: at.Add(time.Minute)})
		require.NoError(t, err, "USDT-margined GetHistoricalFundingRates must not error")
		require.Len(t, got.FundingRates, 1, "one USDT-margined funding rate must be returned")
		assert.Equal(t, at, got.FundingRates[0].Time, "USDT-margined funding time should match")
	})
}

func TestSetLeverage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a          asset.Item
		pair, live currency.Pair
		marginType margin.Type
		leverage   float64
		side       order.Side
	}{
		{a: asset.CoinMarginedFutures, pair: btcusdPair, live: invalidSwapPair, marginType: margin.Isolated, leverage: 10},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, live: currency.NewPairWithDelimiter("INVALID", "USDT", "-"), marginType: margin.Multi, leverage: 5, side: order.Buy},
		{a: asset.Futures, pair: documentedDeliveryContract, live: currency.NewPair(currency.NewCode("INVALID"), currency.NewCode("261127")), marginType: margin.Isolated, leverage: 20},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			// The USDT-margined leverage follows the position mode the exchange keeps for its API key
			ex := newTestExchange(t)
			if !mockTests {
				err := ex.SetLeverage(t.Context(), tc.a, tc.live, tc.marginType, tc.leverage, tc.side)
				require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject leverage changes for a contract it does not list")
				return
			}
			require.NoError(t, ex.SetLeverage(t.Context(), tc.a, tc.pair, tc.marginType, tc.leverage, tc.side), "SetLeverage must not error")
		})
	}
	type testCase struct {
		mode     margin.Type
		expected string
	}
	for _, tc := range []testCase{{margin.Unset, "cross"}, {margin.Multi, "cross"}, {margin.Isolated, "isolated"}} {
		t.Run(tc.mode.String()+" outbound mode", func(t *testing.T) {
			t.Parallel()
			h, reads := newPositionModeServerExchange(t, "single_side", http.MethodPost, "/v5/position/lever", `{"code":200,"data":{}}`, func(r *http.Request) {
				var req V5SetLeverageRequest
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&req), "leverage payload should decode") {
					assert.Equal(t, tc.expected, req.MarginMode, "leverage mode should agree with submission defaults")
				}
			})
			require.NoError(t, h.SetLeverage(t.Context(), asset.USDTMarginedFutures, btcusdtPair, tc.mode, 5, order.UnknownSide), "leverage change must succeed")
			assert.Equal(t, int64(1), reads.Load(), "the position mode should be read once")
		})
	}
	t.Run("largest representable float below uint64 boundary", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodPost, "/api/v1/contract_switch_lever_rate", `{"status":"ok","data":{}}`, func(r *http.Request) {
			type requestPayload struct {
				Leverage uint64 `json:"lever_rate"`
			}
			var req requestPayload
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req), "leverage payload must decode")
			assert.Equal(t, uint64(18446744073709549568), req.Leverage, "representable leverage should reach the API without wrapping")
		})
		require.NoError(t, h.SetLeverage(t.Context(), asset.Futures, btcusdPair, margin.Isolated, math.Nextafter(math.Exp2(64), 0), order.UnknownSide), "representable leverage must pass local conversion validation")
	})
	type validationCase struct {
		name       string
		item       asset.Item
		pair       currency.Pair
		marginType margin.Type
		amount     float64
		expected   error
	}
	for _, tc := range []validationCase{
		{name: "empty pair", item: asset.Futures, marginType: margin.Isolated, amount: 5, expected: currency.ErrCurrencyPairEmpty},
		{name: "zero leverage", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, expected: errInvalidLeverage},
		{name: "negative leverage", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: -5, expected: errInvalidLeverage},
		{name: "NaN leverage", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: math.NaN(), expected: errInvalidLeverage},
		{name: "positive infinity", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: math.Inf(1), expected: errInvalidLeverage},
		{name: "negative infinity", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: math.Inf(-1), expected: errInvalidLeverage},
		{name: "uint64 upper boundary", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: math.Exp2(64), expected: errInvalidLeverage},
		{name: "above uint64 boundary", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: math.Nextafter(math.Exp2(64), math.Inf(1)), expected: errInvalidLeverage},
		{name: "fractional leverage", item: asset.Futures, pair: btcusdPair, marginType: margin.Isolated, amount: 1.5, expected: errInvalidLeverage},
		{name: "unsupported asset", item: asset.Spot, pair: btcusdPair, marginType: margin.Isolated, amount: 5, expected: asset.ErrNotSupported},
		{name: "delivery cross margin", item: asset.Futures, pair: btcusdPair, marginType: margin.Multi, amount: 5, expected: margin.ErrMarginTypeUnsupported},
		{name: "coin cross margin", item: asset.CoinMarginedFutures, pair: btcusdPair, marginType: margin.Multi, amount: 5, expected: margin.ErrMarginTypeUnsupported},
		{name: "USDT unsupported margin", item: asset.USDTMarginedFutures, pair: btcusdtPair, marginType: margin.NoMargin, amount: 5, expected: margin.ErrMarginTypeUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := e.SetLeverage(t.Context(), tc.item, tc.pair, tc.marginType, tc.amount, order.UnknownSide)
			require.ErrorIs(t, err, tc.expected, "SetLeverage must return the expected validation error")
		})
	}
	t.Run("USDT one-way position side", func(t *testing.T) {
		t.Parallel()
		h, reads := newPositionModeServerExchange(t, "single_side", http.MethodPost, "/v5/position/lever", `{"code":200,"data":{"contract_code":"BTC-USDT","lever_rate":"5"}}`, func(r *http.Request) {
			var request V5SetLeverageRequest
			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&request), "leverage request should decode") {
				return
			}
			assert.Equal(t, "both", request.PositionSide, "one-way sell leverage should target both sides")
		})
		require.NoError(t, h.SetLeverage(t.Context(), asset.USDTMarginedFutures, btcusdtPair, margin.Isolated, 5, order.Sell), "SetLeverage must use the account position mode")
		assert.Equal(t, int64(1), reads.Load(), "the position mode should be read once")
	})
}

func TestSettlementCurrencyForContract(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name     string
		item     asset.Item
		pair     currency.Pair
		expected currency.Code
		err      error
	}
	for _, tc := range []testCase{
		{name: "delivery futures", item: asset.Futures, pair: btccwPair, expected: currency.BTC},
		{name: "coin margined futures", item: asset.CoinMarginedFutures, pair: btcusdPair, expected: currency.BTC},
		{name: "USDT margined futures", item: asset.USDTMarginedFutures, pair: btcusdtPair, expected: currency.USDT},
		{name: "empty pair", item: asset.Futures, err: currency.ErrCurrencyPairEmpty},
		{name: "unsupported asset", item: asset.Spot, pair: btcusdtPair, err: asset.ErrNotSupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := settlementCurrencyForContract(tc.item, tc.pair)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "settlementCurrencyForContract must return the expected error")
				return
			}
			require.NoError(t, err, "settlementCurrencyForContract must not error")
			assert.Equal(t, tc.expected, got, "settlement currency should match")
		})
	}
}

func TestGetCollateralCurrencyForContract(t *testing.T) {
	t.Parallel()
	h := new(Exchange)
	code, item, err := h.GetCollateralCurrencyForContract(asset.CoinMarginedFutures, btcusdPair)
	require.NoError(t, err, "GetCollateralCurrencyForContract must not error")
	assert.Equal(t, currency.BTC, code, "collateral currency should match")
	assert.Equal(t, asset.CoinMarginedFutures, item, "collateral asset should match")
}

func TestGetCurrencyForRealisedPNL(t *testing.T) {
	t.Parallel()
	h := new(Exchange)
	code, item, err := h.GetCurrencyForRealisedPNL(asset.USDTMarginedFutures, btcusdtPair)
	require.NoError(t, err, "GetCurrencyForRealisedPNL must not error")
	assert.Equal(t, currency.USDT, code, "realised PNL currency should match")
	assert.Equal(t, asset.USDTMarginedFutures, item, "realised PNL asset should match")
}

func TestSetCollateralMode(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.SetCollateralMode(t.Context(), asset.Spot, collateral.MultiMode), asset.ErrNotSupported, "SetCollateralMode must reject unsupported assets")
	})
	t.Run("unsupported mode", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.SetCollateralMode(t.Context(), asset.USDTMarginedFutures, collateral.PortfolioMode), collateral.ErrInvalidCollateralMode, "SetCollateralMode must reject unsupported modes")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		require.NoError(t, e.SetCollateralMode(t.Context(), asset.USDTMarginedFutures, collateral.SingleMode), "SetCollateralMode must not error")
	})
	type testCase struct {
		name         string
		mode         collateral.Mode
		expectedMode uint64
		requestMode  uint64
		wantErr      error
	}
	for _, tc := range []testCase{
		{name: "multi asset", mode: collateral.MultiMode, expectedMode: 1, requestMode: 1},
		{name: "single asset", mode: collateral.SingleMode, expectedMode: 2, requestMode: 2},
		{name: "legacy single asset", mode: collateral.SingleMode, expectedMode: 0, requestMode: 2},
		{name: "multi asset unchanged", mode: collateral.MultiMode, expectedMode: 2, requestMode: 1, wantErr: collateral.ErrInvalidCollateralMode},
		{name: "single asset unchanged", mode: collateral.SingleMode, expectedMode: 1, requestMode: 2, wantErr: collateral.ErrInvalidCollateralMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodPost, "/v5/account/asset_mode", `{"code":200,"data":{"asset_mode":`+strconv.FormatUint(tc.expectedMode, 10)+`}}`, func(r *http.Request) {
				var req map[string]uint64
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req), "asset-mode request must decode")
				assert.Equal(t, map[string]uint64{"asset_mode": tc.requestMode}, req, "HTX asset-mode request should use the documented singular key")
			})
			err := h.SetCollateralMode(t.Context(), asset.USDTMarginedFutures, tc.mode)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "unchanged collateral mode must be rejected")
				return
			}
			require.NoError(t, err, "SetCollateralMode must not error")
		})
	}
	for _, tc := range []struct {
		name        string
		mode        collateral.Mode
		requestMode uint64
		reply       string
		err         error
	}{
		{name: "multi asset legacy reply", mode: collateral.MultiMode, requestMode: 1, reply: `{"code":200,"data":{"asset_mode":0}}`, err: collateral.ErrInvalidCollateralMode},
		{name: "multi asset unknown reply", mode: collateral.MultiMode, requestMode: 1, reply: `{"code":200,"data":{"asset_mode":3}}`, err: collateral.ErrInvalidCollateralMode},
		{name: "single asset unknown reply", mode: collateral.SingleMode, requestMode: 2, reply: `{"code":200,"data":{"asset_mode":3}}`, err: collateral.ErrInvalidCollateralMode},
		{name: "refused", mode: collateral.SingleMode, requestMode: 2, reply: `{"code":400,"message":"asset mode unavailable"}`, err: request.ErrAuthRequestFailed},
		{name: "null data", mode: collateral.SingleMode, requestMode: 2, reply: `{"code":200,"data":null}`, err: errAssetModeUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newAssetModeServerExchange(t, `{"asset_mode":`+strconv.FormatUint(tc.requestMode, 10)+`}`, tc.reply)
			require.ErrorIs(t, ex.SetCollateralMode(t.Context(), asset.USDTMarginedFutures, tc.mode), tc.err, "SetCollateralMode must return a change HTX did not make")
		})
	}
	for _, a := range []asset.Item{asset.Spot, asset.CoinMarginedFutures, asset.Futures} {
		t.Run(a.String()+" unsupported", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, e.SetCollateralMode(t.Context(), a, collateral.MultiMode), asset.ErrNotSupported, "SetCollateralMode must reject an asset without a collateral mode")
		})
	}
}

func TestGetCollateralMode(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetCollateralMode(t.Context(), asset.Spot)
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetCollateralMode must reject unsupported assets")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetCollateralMode(t.Context(), asset.USDTMarginedFutures)
		require.NoError(t, err, "GetCollateralMode must not error")
		if mockTests {
			assert.Equal(t, collateral.MultiMode, result, "GetCollateralMode should return the account's multi-asset mode")
			return
		}
		assert.Contains(t, []collateral.Mode{collateral.SingleMode, collateral.MultiMode}, result, "GetCollateralMode should return a mode HTX offers")
	})
	type testCase struct {
		name      string
		assetMode uint64
		expected  collateral.Mode
		err       error
	}
	for _, tc := range []testCase{
		{name: "multi asset", assetMode: 1, expected: collateral.MultiMode},
		{name: "legacy single asset", assetMode: 0, expected: collateral.SingleMode},
		{name: "single asset", assetMode: 2, expected: collateral.SingleMode},
		{name: "unknown asset mode", assetMode: 3, err: collateral.ErrInvalidCollateralMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, http.MethodGet, "/v5/account/asset_mode", `{"code":200,"data":{"asset_mode":`+strconv.FormatUint(tc.assetMode, 10)+`}}`, nil)
			got, err := h.GetCollateralMode(t.Context(), asset.USDTMarginedFutures)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "GetCollateralMode must return the expected error")
				return
			}
			require.NoError(t, err, "GetCollateralMode must not error")
			assert.Equal(t, tc.expected, got, "collateral mode should match")
		})
	}
}

func TestGetLeverage(t *testing.T) {
	t.Parallel()
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLeverage(t.Context(), asset.Spot, btcusdtPair, margin.Unset, order.UnknownSide)
		require.ErrorIs(t, err, asset.ErrNotSupported, "GetLeverage must reject unsupported assets")
	})
	t.Run("empty pair", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLeverage(t.Context(), asset.Futures, currency.EMPTYPAIR, margin.Unset, order.UnknownSide)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetLeverage must reject empty pairs")
	})
	for _, tc := range []struct {
		a          asset.Item
		pair, live currency.Pair
		marginType margin.Type
		side       order.Side
		exp        float64
	}{
		{a: asset.CoinMarginedFutures, pair: currency.NewPairWithDelimiter("THETA", "USD", "-"), live: btcusdPair, marginType: margin.Isolated, exp: 20},
		{a: asset.USDTMarginedFutures, pair: btcusdtPair, live: btcusdtPair, marginType: margin.Multi, side: order.Buy, exp: 5},
		{a: asset.Futures, pair: documentedDeliveryContract, exp: 10},
	} {
		t.Run(tc.a.String(), func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			pair := tc.pair
			if !mockTests {
				pair = tc.live
				if tc.a == asset.Futures {
					pair = deliveryContract(t)
				}
			}
			result, err := e.GetLeverage(t.Context(), tc.a, pair, tc.marginType, tc.side)
			require.NoErrorf(t, err, "GetLeverage must not error for %s", tc.a)
			if mockTests {
				assert.Equal(t, tc.exp, result, "GetLeverage should return the contract's leverage")
				return
			}
			assert.Positive(t, result, "GetLeverage should return the contract's leverage")
		})
	}
	t.Run("null V5 response", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodGet, "/v5/position/lever", `null`, nil)
		_, err := h.GetLeverage(t.Context(), asset.USDTMarginedFutures, btcusdtPair, margin.Unset, order.UnknownSide)
		require.ErrorIs(t, err, errExpectedResponseBody, "null leverage must return an error")
	})
	type testCase struct {
		name       string
		item       asset.Item
		pair       currency.Pair
		marginType margin.Type
		method     string
		path       string
		response   string
	}
	for _, tc := range []testCase{
		{
			name: "delivery futures", item: asset.Futures, pair: btccwPair, marginType: margin.Isolated,
			method: http.MethodPost, path: "/api/v1/contract_account_info",
			response: `{"status":"ok","data":[{"symbol":"BTC","lever_rate":5}]}`,
		},
		{
			name: "coin margined futures", item: asset.CoinMarginedFutures, pair: btcusdPair, marginType: margin.Isolated,
			method: http.MethodPost, path: "/swap-api/v1/swap_account_info",
			response: `{"status":"ok","data":[{"contract_code":"BTC-USD","lever_rate":5}]}`,
		},
		{
			name: "USDT margined futures", item: asset.USDTMarginedFutures, pair: btcusdtPair, marginType: margin.Multi,
			method: http.MethodGet, path: "/v5/position/lever",
			response: `{"code":200,"data":[{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"both","lever_rate":5}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newReplyServerExchange(t, tc.method, tc.path, tc.response, nil)
			got, err := h.GetLeverage(t.Context(), tc.item, tc.pair, tc.marginType, order.UnknownSide)
			require.NoError(t, err, "GetLeverage must not error")
			assert.Equal(t, 5.0, got, "leverage should match")
		})
	}

	const oneWay = `[{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"both","lever_rate":5}]`
	const hedge = `[{"contract_code":"ETH-USDT","margin_mode":"cross","position_side":"both","lever_rate":50},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"both","lever_rate":25},{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"short","lever_rate":10},{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","lever_rate":5}]`
	type leverageResponseCase struct {
		name     string
		isolated bool
		side     order.Side
		data     string
		want     float64
		wantErr  error
	}
	for _, tc := range []leverageResponseCase{
		{name: "one-way buy", side: order.Buy, data: oneWay, want: 5},
		{name: "one-way sell", side: order.Sell, data: oneWay, want: 5},
		{name: "one-way long", side: order.Long, data: oneWay, want: 5},
		{name: "one-way short", side: order.Short, data: oneWay, want: 5},
		{name: "one-way unspecified", side: order.UnknownSide, data: oneWay, want: 5},
		{name: "one-way isolated buy", isolated: true, side: order.Buy, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"both","lever_rate":5}]`, want: 5},
		{name: "one-way isolated sell", isolated: true, side: order.Sell, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"both","lever_rate":5}]`, want: 5},
		{name: "hedge buy", side: order.Buy, data: hedge, want: 5},
		{name: "hedge sell", side: order.Sell, data: hedge, want: 10},
		{name: "hedge long", side: order.Long, data: hedge, want: 5},
		{name: "hedge short", side: order.Short, data: hedge, want: 10},
		{name: "hedge isolated buy", isolated: true, side: order.Buy, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"short","lever_rate":10}]`, want: 5},
		{name: "hedge isolated sell", isolated: true, side: order.Sell, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"short","lever_rate":10}]`, want: 10},
		{name: "hedge isolated unspecified long first", isolated: true, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"short","lever_rate":10}]`, wantErr: order.ErrSideIsInvalid},
		{name: "hedge isolated unspecified short first", isolated: true, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"short","lever_rate":10},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5}]`, wantErr: order.ErrSideIsInvalid},
		{name: "hedge isolated unspecified equal leverage", isolated: true, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"short","lever_rate":5},{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5}]`, wantErr: order.ErrSideIsInvalid},
		{name: "hedge isolated unspecified one side", isolated: true, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5}]`, wantErr: order.ErrSideIsInvalid},
		{name: "one-way isolated unspecified", isolated: true, data: `[{"contract_code":"BTC-USDT","margin_mode":"isolated","position_side":"both","lever_rate":5}]`, want: 5},
		{name: "cross unspecified", data: `[{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"long","lever_rate":5},{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"short","lever_rate":5}]`, want: 5},
		{name: "isolated different contract", isolated: true, data: `[{"contract_code":"ETH-USDT","margin_mode":"isolated","position_side":"long","lever_rate":5}]`, wantErr: futures.ErrPositionNotFound},
		{name: "missing requested side", side: order.Buy, data: `[{"contract_code":"BTC-USDT","margin_mode":"cross","position_side":"short","lever_rate":10}]`, wantErr: futures.ErrPositionNotFound},
		{name: "invalid side", side: order.AnySide, data: oneWay, wantErr: order.ErrSideIsInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			marginType, marginMode := margin.Multi, "cross"
			if tc.isolated {
				marginType, marginMode = margin.Isolated, "isolated"
			}
			h := newReplyServerExchange(t, http.MethodGet, "/v5/position/lever", `{"code":200,"data":`+tc.data+`}`, func(r *http.Request) {
				assert.Equal(t, "BTC-USDT", r.URL.Query().Get("contract_code"), "query should identify the contract")
				assert.Equal(t, marginMode, r.URL.Query().Get("margin_mode"), "query should identify the margin mode")
				assert.NotContains(t, r.URL.Query(), "position_side", "query should allow HTX to return the account's position sides")
			})
			got, err := h.GetLeverage(t.Context(), asset.USDTMarginedFutures, btcusdtPair, marginType, tc.side)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "GetLeverage must return the expected selection error")
				return
			}
			require.NoError(t, err, "GetLeverage must select the account's matching position")
			assert.Equal(t, tc.want, got, "leverage should match the selected position")
		})
	}
	t.Run("missing leverage data", func(t *testing.T) {
		t.Parallel()
		_, err := newReplyServerExchange(t, http.MethodPost, "/api/v1/contract_account_info", `{"status":"ok","data":[]}`, nil).
			GetLeverage(t.Context(), asset.Futures, btccwPair, margin.Isolated, order.UnknownSide)
		require.ErrorIs(t, err, futures.ErrPositionNotFound, "GetLeverage must report missing leverage data")
	})
}

func TestChangePositionMargin(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.ChangePositionMargin(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "ChangePositionMargin must reject nil requests")
	})
	for _, tc := range []struct {
		name string
		req  *margin.PositionChangeRequest
		err  error
	}{
		{name: "unsupported asset", req: &margin.PositionChangeRequest{Asset: asset.Spot}, err: asset.ErrNotSupported},
		{name: "empty pair", req: &margin.PositionChangeRequest{Asset: asset.USDTMarginedFutures}, err: currency.ErrCurrencyPairEmpty},
		{name: "cross margin", req: &margin.PositionChangeRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Multi}, err: margin.ErrMarginTypeUnsupported},
		{name: "no new margin", req: &margin.PositionChangeRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Isolated, OriginalAllocatedMargin: 2}, err: margin.ErrNewAllocatedMarginRequired},
		{name: "no original margin", req: &margin.PositionChangeRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Isolated, NewAllocatedMargin: 2}, err: margin.ErrOriginalPositionMarginRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.ChangePositionMargin(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "ChangePositionMargin must reject the request")
		})
	}
	t.Run("unchanged margin", func(t *testing.T) {
		t.Parallel()
		resp, err := e.ChangePositionMargin(t.Context(), &margin.PositionChangeRequest{
			Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Isolated,
			OriginalAllocatedMargin: 2, NewAllocatedMargin: 2,
		})
		require.NoError(t, err, "ChangePositionMargin must accept a no-op adjustment")
		assert.Equal(t, &margin.PositionChangeResponse{Exchange: e.Name, Pair: btcusdtPair, Asset: asset.USDTMarginedFutures, AllocatedMargin: 2, MarginType: margin.Isolated}, resp, "ChangePositionMargin should leave the allocated margin unchanged")
	})
	t.Run("usdtmarginedfutures", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := &margin.PositionChangeRequest{Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Isolated, MarginSide: "long", OriginalAllocatedMargin: 10, NewAllocatedMargin: 20}
		if !mockTests {
			req.Pair = currency.NewPairWithDelimiter("INVALID", "USDT", "-")
			_, err := e.ChangePositionMargin(t.Context(), req)
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject margin changes for a contract it does not list")
			return
		}
		result, err := e.ChangePositionMargin(t.Context(), req)
		require.NoError(t, err, "ChangePositionMargin must not error")
		exp := &margin.PositionChangeResponse{
			Exchange:        e.Name,
			Pair:            btcusdtPair,
			Asset:           asset.USDTMarginedFutures,
			AllocatedMargin: 20,
			MarginType:      margin.Isolated,
		}
		assert.Equal(t, exp, result, "ChangePositionMargin should return the position's new margin")
	})
	t.Run("reply without data", func(t *testing.T) {
		t.Parallel()
		h := newReplyServerExchange(t, http.MethodPost, "/v5/position/margin", `{"code":200}`, nil)
		resp, err := h.ChangePositionMargin(t.Context(), &margin.PositionChangeRequest{
			Asset: asset.USDTMarginedFutures, Pair: btcusdtPair, MarginType: margin.Isolated,
			OriginalAllocatedMargin: 2, NewAllocatedMargin: 5,
		})
		require.NoError(t, err, "ChangePositionMargin must not error")
		assert.Equal(t, 5.0, resp.AllocatedMargin, "allocated margin should match")
	})
}

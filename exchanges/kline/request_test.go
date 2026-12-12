package kline

import (
	"context"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
)

func TestCreateKlineRequest(t *testing.T) {
	t.Parallel()
	_, err := CreateKlineRequest("", currency.EMPTYPAIR, currency.EMPTYPAIR, 0, 0, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, ErrUnsetName)

	_, err = CreateKlineRequest("name", currency.EMPTYPAIR, currency.EMPTYPAIR, 0, 0, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty)

	pair := currency.NewBTCUSDT()
	_, err = CreateKlineRequest("name", pair, currency.EMPTYPAIR, 0, 0, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty)

	pair2 := pair.Upper()
	_, err = CreateKlineRequest("name", pair, pair2, 0, 0, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, asset.ErrNotSupported)

	_, err = CreateKlineRequest("name", pair, pair2, asset.Spot, 0, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, ErrInvalidInterval)

	_, err = CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, 0, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, ErrInvalidInterval)

	_, err = CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, OneMin, time.Time{}, time.Time{}, 0)
	require.ErrorIs(t, err, common.ErrDateUnset)

	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err = CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, OneMin, start, time.Time{}, 0)
	require.ErrorIs(t, err, common.ErrDateUnset)

	end := start.AddDate(0, 0, 1)
	_, err = CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, OneMin, start, end, 0)
	require.ErrorIs(t, err, errInvalidSpecificEndpointLimit)

	r, err := CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, OneMin, start, end, 1)
	require.NoError(t, err)

	if r.Exchange != "name" {
		t.Fatalf("received: '%v' but expected: '%v'", r.Exchange, "name")
	}

	if !r.Pair.Equal(pair) {
		t.Fatalf("received: '%v' but expected: '%v'", r.Pair, pair)
	}

	if r.Asset != asset.Spot {
		t.Fatalf("received: '%v' but expected: '%v'", r.Asset, asset.Spot)
	}

	if r.ExchangeInterval != OneMin {
		t.Fatalf("received: '%v' but expected: '%v'", r.ExchangeInterval, OneMin)
	}

	if r.ClientRequired != OneHour {
		t.Fatalf("received: '%v' but expected: '%v'", r.ClientRequired, OneHour)
	}

	if r.Start != start {
		t.Fatalf("received: '%v' but expected: '%v'", r.Start, start)
	}

	if r.End != end {
		t.Fatalf("received: '%v' but expected: '%v'", r.End, end)
	}

	if r.RequestFormatted.String() != "BTCUSDT" {
		t.Fatalf("received: '%v' but expected: '%v'", r.RequestFormatted.String(), "BTCUSDT")
	}

	// Check end date/time shift if the request time is mid candle and not
	// aligned correctly.
	end = end.Round(0)
	end = end.Add(time.Second * 30)
	r, err = CreateKlineRequest("name", pair, pair2, asset.Spot, OneHour, OneMin, start, end, 1)
	require.NoError(t, err)

	if !r.End.Equal(end.Add(OneHour.Duration() - (time.Second * 30))) {
		t.Fatalf("received: '%v', but expected '%v'", r.End, end.Add(OneHour.Duration()-(time.Second*30)))
	}
}

func TestCreateKlineRequest_OneMonthAlignment(t *testing.T) {
	t.Parallel()

	pair := currency.NewBTCUSDT()
	start := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	end := time.Date(2024, 2, 15, 12, 0, 0, 0, time.UTC)

	r, err := CreateKlineRequest("name", pair, pair, asset.Spot, OneMonth, OneMonth, start, end, 1)
	require.NoError(t, err)

	assert.Equal(t, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), r.Start)
	assert.Equal(t, time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC), r.End)
}

func TestGetRanges(t *testing.T) {
	t.Parallel()

	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	pair := currency.NewBTCUSDT()

	var r *Request
	_, err := r.GetRanges(100)
	require.ErrorIs(t, err, errNilRequest)

	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneMin, start, end, 1)
	require.NoError(t, err)

	holder, err := r.GetRanges(100)
	require.NoError(t, err)

	if len(holder.Ranges) != 15 {
		t.Fatalf("received: '%v', but expected '%v'", len(holder.Ranges), 15)
	}
}

var protecThyCandles sync.Mutex

func getOneMinute() []Candle {
	protecThyCandles.Lock()
	candles := make([]Candle, len(oneMinuteCandles))
	copy(candles, oneMinuteCandles)
	protecThyCandles.Unlock()
	return candles
}

var oneMinuteCandles = func() []Candle {
	candles := make([]Candle, 1442) // two extra candles.
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for x := range candles {
		candles[x] = Candle{
			Time:   start,
			Volume: 1,
			Open:   1,
			High:   float64(1 + x),
			Low:    float64(-(1 + x)),
			Close:  1,
		}
		start = start.Add(time.Minute)
	}
	return candles
}()

func getOneHour() []Candle {
	protecThyCandles.Lock()
	candles := make([]Candle, len(oneHourCandles))
	copy(candles, oneHourCandles)
	protecThyCandles.Unlock()
	return candles
}

var oneHourCandles = func() []Candle {
	candles := make([]Candle, 24)
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for x := range candles {
		candles[x] = Candle{
			Time:   start,
			Volume: 1,
			Open:   1,
			High:   float64(1 + x),
			Low:    float64(-(1 + x)),
			Close:  1,
		}
		start = start.Add(time.Hour)
	}
	return candles
}()

func TestRequest_ProcessResponse(t *testing.T) {
	t.Parallel()

	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	pair := currency.NewBTCUSDT()

	var r *Request
	_, err := r.ProcessResponse(nil)
	require.ErrorIs(t, err, errNilRequest)

	r = &Request{}
	_, err = r.ProcessResponse(nil)
	require.ErrorIs(t, err, ErrNoTimeSeriesDataToConvert)

	hourStart := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	february := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name             string
		exchangeInterval Interval
		clientRequired   Interval
		start            time.Time
		end              time.Time
		timeSeries       []Candle
		expected         []Candle
		err              error
	}{
		{
			name:             "partial period too short to convert returns the conversion error",
			exchangeInterval: OneMin,
			clientRequired:   OneHour,
			start:            hourStart,
			end:              hourStart.Add(OneHour.Duration()),
			timeSeries:       []Candle{{Time: hourStart, Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}},
			err:              ErrInsufficientCandleData,
		},
		{
			name:             "candles outside the range leave none after the partial purge",
			exchangeInterval: OneHour,
			clientRequired:   OneHour,
			start:            hourStart,
			end:              hourStart.Add(OneHour.Duration()),
			timeSeries:       []Candle{{Time: hourStart.Add(-OneHour.Duration()), Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}},
			err:              ErrNoTimeSeriesDataToConvert,
		},
		{
			// February holds one 15-day slot, so a frame opening after the 1st leaves only padding
			name:             "month from 15-day candles leaves none to convert after the partial purge",
			exchangeInterval: FifteenDay,
			clientRequired:   OneMonth,
			start:            february,
			end:              february.AddDate(0, 1, 0),
			timeSeries:       []Candle{{Time: february.AddDate(0, 0, 5), Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}},
			err:              ErrNoTimeSeriesDataToConvert,
		},
		{
			name:             "partial purge leaving one candle returns it",
			exchangeInterval: OneHour,
			clientRequired:   OneHour,
			start:            hourStart,
			end:              hourStart.Add(2 * OneHour.Duration()),
			timeSeries:       []Candle{{Time: hourStart, Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}},
			expected:         []Candle{{Time: hourStart, Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := &Request{
				Exchange:         "name",
				Pair:             pair,
				RequestFormatted: pair,
				Asset:            asset.Spot,
				ExchangeInterval: tc.exchangeInterval,
				ClientRequired:   tc.clientRequired,
				Start:            tc.start,
				End:              tc.end,
				PartialCandle:    true,
				RequestLimit:     1,
			}
			holder, err := req.ProcessResponse(tc.timeSeries)
			require.ErrorIs(t, err, tc.err, "ProcessResponse must return the expected error")
			if tc.err != nil {
				assert.Nil(t, holder, "ProcessResponse should not return a holder on error")
				return
			}
			require.NotNil(t, holder, "ProcessResponse must return a holder")
			assert.Equal(t, tc.expected, holder.Candles, "ProcessResponse should return the candle the partial purge leaves")
		})
	}

	_, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneHour, start, end, 0)
	require.ErrorIs(t, err, errInvalidSpecificEndpointLimit)

	// no conversion
	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneHour, start, end, 1)
	require.NoError(t, err)

	holder, err := r.ProcessResponse(getOneHour())
	require.NoError(t, err)

	if len(holder.Candles) != 24 {
		t.Fatalf("received: '%v', but expected '%v'", len(holder.Candles), 24)
	}

	// with conversion
	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneMin, start, end, 1)
	require.NoError(t, err)

	holder, err = r.ProcessResponse(getOneMinute())
	require.NoError(t, err)

	if len(holder.Candles) != 24 {
		t.Fatalf("received: '%v', but expected '%v'", len(holder.Candles), 24)
	}

	// Potential partial candle
	end = time.Now().UTC()
	start = end.AddDate(0, 0, -5).Truncate(time.Duration(OneDay))
	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneDay, OneDay, start, end, 1)
	require.NoError(t, err)

	if !r.PartialCandle {
		t.Fatalf("received: '%v', but expected '%v'", r.PartialCandle, true)
	}

	hasIncomplete := []Candle{
		{Time: start, Close: 1},
		{Time: start.Add(OneDay.Duration()), Close: 2},
		{Time: start.Add(OneDay.Duration() * 2), Close: 3},
		{Time: start.Add(OneDay.Duration() * 3), Close: 4},
		{Time: start.Add(OneDay.Duration() * 4), Close: 5},
		{Time: start.Add(OneDay.Duration() * 5), Close: 5.5},
	}

	sweetItem, err := r.ProcessResponse(hasIncomplete)
	require.NoError(t, err)

	if sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues != PartialCandle {
		t.Fatalf("received: '%v', but expected '%v'", "no issues", PartialCandle)
	}

	missingIncomplete := []Candle{
		{Time: start, Close: 1},
		{Time: start.Add(OneDay.Duration()), Close: 2},
		{Time: start.Add(OneDay.Duration() * 2), Close: 3},
		{Time: start.Add(OneDay.Duration() * 3), Close: 4},
		{Time: start.Add(OneDay.Duration() * 4), Close: 5},
	}

	sweetItem, err = r.ProcessResponse(missingIncomplete)
	require.NoError(t, err)

	if sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues == PartialCandle {
		t.Fatalf("received: '%v', but expected '%v'", sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues, "no issues")
	}

	// end date far into the dark depths of future reality
	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneDay, OneDay, start, end.AddDate(1, 0, 0), 1)
	require.NoError(t, err)

	sweetItem, err = r.ProcessResponse(hasIncomplete)
	require.NoError(t, err)

	if sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues != PartialCandle {
		t.Fatalf("received: '%v', but expected '%v'", "no issues", PartialCandle)
	}

	sweetItem, err = r.ProcessResponse(missingIncomplete)
	require.NoError(t, err)

	if len(sweetItem.Candles) != 5 {
		t.Fatalf("received: '%v', but expected '%v'", len(sweetItem.Candles), 5)
	}

	if sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues == PartialCandle {
		t.Fatalf("received: '%v', but expected '%v'", sweetItem.Candles[len(sweetItem.Candles)-1].ValidationIssues, "no issues")
	}

	laterEndDate := end.AddDate(1, 0, 0).UTC().Truncate(time.Duration(OneDay)).Add(-time.Duration(OneDay))
	if sweetItem.Candles[len(sweetItem.Candles)-1].Time.Equal(laterEndDate) {
		t.Fatalf("received: '%v', but expected '%v'", sweetItem.Candles[len(sweetItem.Candles)-1].Time, "should not equal")
	}
}

func TestRequest_ProcessResponse_OneMonth(t *testing.T) {
	t.Parallel()

	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
	pair := currency.NewBTCUSDT()

	r, err := CreateKlineRequest("name", pair, pair, asset.Spot, OneMonth, OneMonth, start, end, 1)
	require.NoError(t, err)

	holder, err := r.ProcessResponse([]Candle{
		{Time: start, Close: 1},
		{Time: start.AddDate(0, 1, 0), Close: 2},
		{Time: start.AddDate(0, 2, 0), Close: 3},
	})
	require.NoError(t, err)
	require.Len(t, holder.Candles, 3)

	assert.Equal(t, start, holder.Candles[0].Time)
	assert.Equal(t, start.AddDate(0, 1, 0), holder.Candles[1].Time)
	assert.Equal(t, start.AddDate(0, 2, 0), holder.Candles[2].Time)
}

func TestFetchRanges(t *testing.T) {
	t.Parallel()
	pair := currency.NewBTCUSDT()
	candles := getOneHour()
	start := candles[0].Time
	newRequest := func(t *testing.T, limit uint64) *ExtendedRequest {
		t.Helper()
		req, err := CreateKlineRequest("test", pair, pair, asset.Spot, OneHour, OneHour, start, start.Add(5*time.Hour), limit)
		require.NoError(t, err, "CreateKlineRequest must succeed")
		req.IsExtended = true
		ranges, err := req.GetRanges(limit)
		require.NoError(t, err, "GetRanges must succeed")
		return &ExtendedRequest{Request: req, RangeHolder: ranges}
	}

	for _, tc := range []struct {
		name string
		req  *ExtendedRequest
		want error
	}{
		{name: "nil receiver", want: errNilRequest},
		{name: "missing request", req: &ExtendedRequest{RangeHolder: &IntervalRangeHolder{}}, want: errNilRequest},
		{name: "missing ranges", req: &ExtendedRequest{Request: &Request{}}, want: errNilRequest},
		{name: "nil fetch function", req: newRequest(t, 2), want: common.ErrNilPointer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.req.FetchRanges(nil)
			assert.ErrorIs(t, err, tc.want, "FetchRanges should reject incomplete input")
			assert.Nil(t, got, "FetchRanges should return no item for invalid input")
		})
	}
	for _, tc := range []struct {
		name    string
		limit   uint64
		windows [][2]int
	}{
		{name: "one full request", limit: 5, windows: [][2]int{{0, 5}}},
		{name: "limit larger than the request", limit: math.MaxUint64, windows: [][2]int{{0, 5}}},
		{name: "short last request", limit: 2, windows: [][2]int{{0, 2}, {2, 4}, {4, 5}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := newRequest(t, tc.limit)
			var windows [][2]int
			got, err := req.FetchRanges(func(from, to time.Time) ([]Candle, error) {
				first, last := int(from.Sub(start)/time.Hour), int(to.Sub(start)/time.Hour)
				windows = append(windows, [2]int{first, last})
				return candles[first:last], nil
			})
			require.NoError(t, err, "FetchRanges must process the returned candles")
			assert.Equal(t, tc.windows, windows, "FetchRanges should request each window once in order")
			exp := &Item{Exchange: "test", Pair: pair, Asset: asset.Spot, Interval: OneHour, Candles: candles[:5]}
			assert.Equal(t, exp, got, "FetchRanges should combine the complete series")
			assert.Equal(t, exp.Candles, req.ProcessedCandles, "FetchRanges should keep processed candles for gap detection")
		})
	}
	t.Run("overlapping pages", func(t *testing.T) {
		t.Parallel()
		req := newRequest(t, 3)
		repeated := candles[2]
		repeated.Volume = 100
		got, err := req.FetchRanges(func(from, _ time.Time) ([]Candle, error) {
			if from.Equal(start) {
				return slices.Clone(candles[:3]), nil
			}
			return []Candle{candles[4], candles[3], repeated}, nil
		})
		require.NoError(t, err, "FetchRanges must accept overlapping pages")
		exp := &Item{Exchange: "test", Pair: pair, Asset: asset.Spot, Interval: OneHour, Candles: candles[:5]}
		assert.Equal(t, exp, got, "FetchRanges should keep the first candle at the boundary and sort the full series")
	})
	t.Run("empty middle page", func(t *testing.T) {
		t.Parallel()
		req := newRequest(t, 2)
		got, err := req.FetchRanges(func(from, to time.Time) ([]Candle, error) {
			if from.Equal(candles[2].Time) {
				return nil, nil
			}
			return candles[from.Sub(start)/time.Hour : to.Sub(start)/time.Hour], nil
		})
		require.NoError(t, err, "FetchRanges must continue after an empty page")
		exp := &Item{Exchange: "test", Pair: pair, Asset: asset.Spot, Interval: OneHour, Candles: []Candle{
			candles[0], candles[1], {Time: candles[2].Time}, {Time: candles[3].Time}, candles[4],
		}}
		assert.Equal(t, exp, got, "FetchRanges should pad the gap and preserve the last page")
		assert.False(t, req.RangeHolder.HasDataAtDate(candles[2].Time), "the empty page should remain marked as missing")
		assert.True(t, req.RangeHolder.HasDataAtDate(candles[4].Time), "the final page should be marked as populated")
	})
	t.Run("failed second request", func(t *testing.T) {
		t.Parallel()
		req := newRequest(t, 2)
		calls := 0
		got, err := req.FetchRanges(func(time.Time, time.Time) ([]Candle, error) {
			calls++
			if calls == 1 {
				return candles[:2], nil
			}
			return nil, context.Canceled
		})
		assert.ErrorIs(t, err, context.Canceled, "FetchRanges should preserve the fetch error")
		assert.Equal(t, 2, calls, "FetchRanges should stop on the first error")
		assert.Nil(t, got, "FetchRanges should discard partial results")
		assert.Nil(t, req.ProcessedCandles, "FetchRanges should skip processing on failure")
	})
	t.Run("empty responses", func(t *testing.T) {
		t.Parallel()
		req := newRequest(t, 2)
		got, err := req.FetchRanges(func(time.Time, time.Time) ([]Candle, error) { return nil, nil })
		assert.ErrorIs(t, err, ErrNoTimeSeriesDataToConvert, "FetchRanges should propagate processing errors")
		assert.Nil(t, got, "FetchRanges should return no item without candle data")
	})
	t.Run("no ranges", func(t *testing.T) {
		t.Parallel()
		// An empty range list must be rejected before allocating for the implied candle count, which cannot fit in a slice.
		req := &ExtendedRequest{
			Request:     &Request{Start: start, End: start.Add(time.Duration(math.MaxInt64)), ExchangeInterval: Interval(time.Nanosecond)},
			RangeHolder: &IntervalRangeHolder{},
		}
		got, err := req.FetchRanges(func(time.Time, time.Time) ([]Candle, error) {
			assert.Fail(t, "FetchRanges should skip the callback without ranges")
			return nil, nil
		})
		assert.ErrorIs(t, err, ErrNoTimeSeriesDataToConvert, "FetchRanges should report missing candle data")
		assert.Nil(t, got, "FetchRanges should return no item without ranges")
	})
}

func TestExtendedRequest_ProcessResponse(t *testing.T) {
	t.Parallel()
	ohc := getOneHour()
	start := ohc[0].Time
	end := ohc[len(ohc)-1].Time.Add(OneHour.Duration())
	pair := currency.NewBTCUSDT()

	var rExt *ExtendedRequest
	_, err := rExt.ProcessResponse(nil)
	require.ErrorIs(t, err, errNilRequest)

	rExt = &ExtendedRequest{}
	_, err = rExt.ProcessResponse(nil)
	require.ErrorIs(t, err, ErrNoTimeSeriesDataToConvert)

	// no conversion
	r, err := CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneHour, start, end, 1)
	require.NoError(t, err)

	r.ProcessedCandles = ohc
	dates, err := r.GetRanges(100)
	require.NoError(t, err)

	rExt = &ExtendedRequest{r, dates}

	holder, err := rExt.ProcessResponse(ohc)
	require.NoError(t, err)

	if len(holder.Candles) != 24 {
		t.Fatalf("received: '%v', but expected '%v'", len(holder.Candles), 24)
	}

	// with conversion
	ohc = getOneMinute()
	r, err = CreateKlineRequest("name", pair, pair, asset.Spot, OneHour, OneMin, start, end, 1)
	require.NoError(t, err)

	dates, err = r.GetRanges(100)
	require.NoError(t, err)

	r.IsExtended = true
	rExt = &ExtendedRequest{r, dates}
	holder, err = rExt.ProcessResponse(ohc)
	require.NoError(t, err)

	if len(holder.Candles) != 24 {
		t.Fatalf("received: '%v', but expected '%v'", len(holder.Candles), 24)
	}
}

func TestExtendedRequest_Size(t *testing.T) {
	t.Parallel()

	var rExt *ExtendedRequest
	if rExt.Size() != 0 {
		t.Fatalf("received: '%v', but expected '%v'", rExt.Size(), 0)
	}

	rExt = &ExtendedRequest{RangeHolder: &IntervalRangeHolder{Limit: 100, Ranges: []IntervalRange{{}, {}}}}
	if rExt.Size() != 200 {
		t.Fatalf("received: '%v', but expected '%v'", rExt.Size(), 200)
	}
}

func TestRequest_Size(t *testing.T) {
	t.Parallel()

	var r *Request
	if r.Size() != 0 {
		t.Fatalf("received: '%v', but expected '%v'", r.Size(), 0)
	}

	r = &Request{
		Start:            time.Now().Add(-time.Hour * 2).Truncate(time.Hour),
		End:              time.Now().Truncate(time.Hour),
		ExchangeInterval: OneHour,
	}
	if r.Size() != 2 {
		t.Fatalf("received: '%v', but expected '%v'", r.Size(), 2)
	}
}

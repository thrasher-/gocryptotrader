package htx

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestGetLinearSwapMarkets(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLinearSwapMarkets(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "GetLinearSwapMarkets must reject a nil request")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapMarkets(t.Context(), &LinearSwapMarketsRequest{ContractCode: btcusdtPair})
		require.NoError(t, err, "GetLinearSwapMarkets must not error")
		if mockTests {
			exp := []LinearSwapMarketResponse{
				{
					Symbol:            "BTC",
					ContractCode:      "BTC-USDT",
					ContractSize:      0.001,
					PriceTick:         0.1,
					CreateDate:        types.Time(time.Date(2020, time.October, 21, 0, 0, 0, 0, time.UTC)),
					ContractStatus:    1,
					SettlementDate:    types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod:  types.Number(8),
					SupportMarginMode: "all",
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
					TradFiLabels:   []string{},
					EnableRPI:      true,
					BusinessType:   "swap",
					Pair:           "BTC-USDT",
					ContractType:   "swap",
					TradePartition: "USDT",
				},
			}
			assert.Equal(t, exp, result, "GetLinearSwapMarkets should decode the contract's information")
			return
		}
		require.Len(t, result, 1, "GetLinearSwapMarkets must return the requested contract only")
		assert.Equal(t, "BTC-USDT", result[0].ContractCode, "GetLinearSwapMarkets should return the requested contract")
		assert.Positive(t, result[0].ContractSize, "GetLinearSwapMarkets should return the contract size")
	})
	t.Run("dated futures of a pair", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapMarkets(t.Context(), &LinearSwapMarketsRequest{Pair: btcusdtPair, BusinessType: "futures"})
		require.NoError(t, err, "GetLinearSwapMarkets must not error")
		if mockTests {
			exp := []LinearSwapMarketResponse{
				{
					Symbol:            "BTC",
					ContractCode:      "BTC-USDT-261127",
					ContractSize:      0.001,
					PriceTick:         0.1,
					DeliveryDate:      types.Time(time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:      types.Time(time.Unix(1795766400, 0)),
					CreateDate:        types.Time(time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC)),
					ContractStatus:    1,
					SettlementDate:    types.Time(time.Unix(1795766400, 0)),
					SupportMarginMode: "cross",
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
					TradFiLabels:   []string{},
					EnableRPI:      true,
					BusinessType:   "futures",
					Pair:           "BTC-USDT",
					ContractType:   "this_week",
					TradePartition: "USDT",
				},
				{
					Symbol:            "BTC",
					ContractCode:      "BTC-USDT-261204",
					ContractSize:      0.001,
					PriceTick:         0.1,
					DeliveryDate:      types.Time(time.Date(2026, time.December, 4, 0, 0, 0, 0, time.UTC)),
					DeliveryTime:      types.Time(time.Unix(1796371200, 0)),
					CreateDate:        types.Time(time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)),
					ContractStatus:    1,
					SettlementDate:    types.Time(time.Unix(1796371200, 0)),
					SupportMarginMode: "cross",
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
					TradFiLabels:   []string{},
					EnableRPI:      true,
					BusinessType:   "futures",
					Pair:           "BTC-USDT",
					ContractType:   "next_week",
					TradePartition: "USDT",
				},
			}
			assert.Equal(t, exp, result, "GetLinearSwapMarkets should decode the dated futures' information")
			return
		}
		require.NotEmpty(t, result, "GetLinearSwapMarkets must return the pair's dated futures")
		for i := range result {
			assert.Equal(t, "futures", result[i].BusinessType, "GetLinearSwapMarkets should return dated futures only")
			assert.False(t, result[i].DeliveryDate.Time().IsZero(), "GetLinearSwapMarkets should return a dated future's delivery date")
		}
	})
	t.Run("malformed delivery date", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"status":"ok","data":[{"contract_code":"BTC-USDT-211303","delivery_date":"20211303"}]}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.GetLinearSwapMarkets(t.Context(), &LinearSwapMarketsRequest{})
		assert.Error(t, err, "GetLinearSwapMarkets should reject a delivery date that is not a date")
	})
}

func TestGetLinearSwapMarketDepth(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLinearSwapMarketDepth(t.Context(), currency.EMPTYPAIR, "step0")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetLinearSwapMarketDepth must require a contract code")
	})
	t.Run("no depth type", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLinearSwapMarketDepth(t.Context(), btcusdtPair, "")
		require.ErrorIs(t, err, errDepthTypeUnset, "GetLinearSwapMarketDepth must require a depth type")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapMarketDepth(t.Context(), btcusdtPair, "step0")
		require.NoError(t, err, "GetLinearSwapMarketDepth must not error")
		require.NotNil(t, result, "GetLinearSwapMarketDepth must return the order book")
		if mockTests {
			exp := &LinearSwapMarketDepthResponse{
				Asks: [][]float64{
					{
						61328.8,
						4805,
					},
					{
						61330.3,
						477,
					},
					{
						61330.4,
						178,
					},
					{
						61330.5,
						244,
					},
					{
						61332.9,
						975,
					},
				},
				Bids: [][]float64{
					{
						61328.7,
						5636,
					},
					{
						61328.5,
						77,
					},
					{
						61322.6,
						42,
					},
					{
						61322.5,
						1479,
					},
					{
						61322.4,
						3868,
					},
				},
				Channel:   "market.BTC-USDT.depth.step0",
				ID:        1795407204,
				MRID:      100134940710332,
				Timestamp: types.Time(time.UnixMilli(1795407204634)),
				Version:   1795407204,
			}
			assert.Equal(t, exp, result, "GetLinearSwapMarketDepth should decode the order book")
			return
		}
		require.NotEmpty(t, result.Asks, "GetLinearSwapMarketDepth must return asks")
		require.NotEmpty(t, result.Bids, "GetLinearSwapMarketDepth must return bids")
		assert.Greater(t, result.Asks[0][0], result.Bids[0][0], "GetLinearSwapMarketDepth should return the best ask above the best bid")
	})
}

func TestGetLinearSwapMarketOverview(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLinearSwapMarketOverview(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetLinearSwapMarketOverview must require a contract code")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapMarketOverview(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetLinearSwapMarketOverview must not error")
		require.NotNil(t, result, "GetLinearSwapMarketOverview must return the market overview")
		if mockTests {
			exp := &LinearSwapMarketOverviewResponse{
				ID:     types.Time(time.Unix(1795407206, 0)),
				Amount: types.Number(7759.416),
				Ask: []float64{
					61328.8,
					273,
				},
				Bid: []float64{
					61328.7,
					6015,
				},
				Open:          types.Number(60862.3),
				Close:         types.Number(61328.8),
				Count:         83278,
				High:          types.Number(61950.3),
				Low:           types.Number(60361.5),
				Volume:        types.Number(7759416),
				TradeTurnover: types.Number(470582087.2262),
				Timestamp:     types.Time(time.UnixMilli(1795407206087)),
			}
			assert.Equal(t, exp, result, "GetLinearSwapMarketOverview should decode the market overview")
			return
		}
		assert.Positive(t, result.Close.Float64(), "GetLinearSwapMarketOverview should return the last price")
		assert.GreaterOrEqual(t, result.High.Float64(), result.Low.Float64(), "GetLinearSwapMarketOverview should return a high no lower than the low")
	})
}

func TestGetLinearSwapKlineData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *LinearSwapKlineRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &LinearSwapKlineRequest{Period: "1min", Size: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", req: &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "2min", Size: 10}, err: common.ErrInvalidPeriod},
		{name: "size above the maximum", req: &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min", Size: linearSwapSizeLimit + 1}, err: errInvalidSize},
		{name: "no size or window", req: &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min"}, err: errInvalidSize},
		{name: "start without end", req: &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min", StartTime: time.Unix(1795405800, 0)}, err: common.ErrDateUnset},
		{name: "start after end", req: &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min", StartTime: time.Unix(1795406040, 0), EndTime: time.Unix(1795405800, 0)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetLinearSwapKlineData(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetLinearSwapKlineData must reject an invalid request")
		})
	}
	t.Run("size", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapKlineData(t.Context(), &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min", Size: 10})
		require.NoError(t, err, "GetLinearSwapKlineData must not error")
		if mockTests {
			exp := []LinearSwapKlineResponse{
				{
					ID:            types.Time(time.Unix(1795406640, 0)),
					Open:          61277,
					Close:         61246.7,
					High:          61281.5,
					Low:           61246.7,
					Amount:        0.57,
					Volume:        570,
					TradeTurnover: 34920.1822,
					Count:         17,
				},
				{
					ID:            types.Time(time.Unix(1795406700, 0)),
					Open:          61252.4,
					Close:         61223.5,
					High:          61252.4,
					Low:           61223.4,
					Amount:        0.924,
					Volume:        924,
					TradeTurnover: 56581.0124,
					Count:         22,
				},
				{
					ID:            types.Time(time.Unix(1795406760, 0)),
					Open:          61211.9,
					Close:         61189.7,
					High:          61242.8,
					Low:           61189.7,
					Amount:        3.788,
					Volume:        3788,
					TradeTurnover: 231902.1644,
					Count:         55,
				},
				{
					ID:            types.Time(time.Unix(1795406820, 0)),
					Open:          61189.8,
					Close:         61223.2,
					High:          61242.8,
					Low:           61189.8,
					Amount:        4.584,
					Volume:        4584,
					TradeTurnover: 280600.8474,
					Count:         67,
				},
				{
					ID:            types.Time(time.Unix(1795406880, 0)),
					Open:          61229.3,
					Close:         61246.4,
					High:          61274,
					Low:           61229.2,
					Amount:        4.132,
					Volume:        4132,
					TradeTurnover: 253129.4386,
					Count:         41,
				},
			}
			assert.Equal(t, exp, result, "GetLinearSwapKlineData should decode the candles")
			return
		}
		require.Len(t, result, 10, "GetLinearSwapKlineData must return the requested number of candles")
		assert.Positive(t, result[0].Close, "GetLinearSwapKlineData should return a candle's close price")
	})
	t.Run("window", func(t *testing.T) {
		t.Parallel()
		req := &LinearSwapKlineRequest{ContractCode: btcusdtPair, Period: "1min", StartTime: time.Unix(1795405800, 0), EndTime: time.Unix(1795406040, 0)}
		if !mockTests {
			req.EndTime = time.Now().Truncate(time.Minute)
			req.StartTime = req.EndTime.Add(-4 * time.Minute)
		}
		result, err := e.GetLinearSwapKlineData(t.Context(), req)
		require.NoError(t, err, "GetLinearSwapKlineData must not error")
		if mockTests {
			exp := []LinearSwapKlineResponse{
				{
					ID:            types.Time(time.Unix(1795405800, 0)),
					Open:          61225.2,
					Close:         61188,
					High:          61250,
					Low:           61188,
					Amount:        2.932,
					Volume:        2932,
					TradeTurnover: 179497.9876,
					Count:         40,
				},
				{
					ID:            types.Time(time.Unix(1795405860, 0)),
					Open:          61181.2,
					Close:         61268.5,
					High:          61268.5,
					Low:           61178,
					Amount:        5.828,
					Volume:        5828,
					TradeTurnover: 356864.2864,
					Count:         54,
				},
				{
					ID:            types.Time(time.Unix(1795405920, 0)),
					Open:          61270,
					Close:         61246.6,
					High:          61291.3,
					Low:           61246.6,
					Amount:        2.372,
					Volume:        2372,
					TradeTurnover: 145350.946,
					Count:         33,
				},
				{
					ID:            types.Time(time.Unix(1795405980, 0)),
					Open:          61240,
					Close:         61257.8,
					High:          61257.8,
					Low:           61222.7,
					Amount:        3.41,
					Volume:        3410,
					TradeTurnover: 208817.523,
					Count:         50,
				},
				{
					ID:            types.Time(time.Unix(1795406040, 0)),
					Open:          61251.5,
					Close:         61282.7,
					High:          61282.7,
					Low:           61251.5,
					Amount:        0.912,
					Volume:        912,
					TradeTurnover: 55875.4228,
					Count:         20,
				},
			}
			assert.Equal(t, exp, result, "GetLinearSwapKlineData should decode the window's candles")
			return
		}
		require.NotEmpty(t, result, "GetLinearSwapKlineData must return the window's candles")
		for i := range result {
			assert.Falsef(t, result[i].ID.Time().Before(req.StartTime), "GetLinearSwapKlineData should return candle %d inside the window", i)
		}
	})
}

func TestGetLinearSwapBatchTrades(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetLinearSwapBatchTrades(t.Context(), currency.EMPTYPAIR, 10)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetLinearSwapBatchTrades must require a contract code")
	})
	for _, tc := range []struct {
		name string
		size uint64
	}{
		{name: "zero size", size: 0},
		{name: "size above the maximum", size: linearSwapSizeLimit + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetLinearSwapBatchTrades(t.Context(), btcusdtPair, tc.size)
			require.ErrorIs(t, err, errInvalidSize, "GetLinearSwapBatchTrades must take a size between 1 and the maximum")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLinearSwapBatchTrades(t.Context(), btcusdtPair, 10)
		require.NoError(t, err, "GetLinearSwapBatchTrades must not error")
		if mockTests {
			exp := []LinearSwapTradeBatchResponse{
				{
					ID:        100134940689240,
					Timestamp: types.Time(time.UnixMilli(1795407197028)),
					Data: []LinearSwapTrade{
						{
							ID:            1001349406892400000,
							Amount:        40,
							Quantity:      0.04,
							TradeTurnover: 2452.8,
							Price:         61320,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407197028)),
						},
					},
				},
				{
					ID:        100134940689406,
					Timestamp: types.Time(time.UnixMilli(1795407197046)),
					Data: []LinearSwapTrade{
						{
							ID:            1001349406894060000,
							Amount:        538,
							Quantity:      0.538,
							TradeTurnover: 32990.16,
							Price:         61320,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407197046)),
						},
						{
							ID:            1001349406894060000,
							Amount:        2,
							Quantity:      0.002,
							TradeTurnover: 122.641,
							Price:         61320.5,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407197046)),
						},
					},
				},
				{
					ID:        100134940698792,
					Timestamp: types.Time(time.UnixMilli(1795407200271)),
					Data: []LinearSwapTrade{
						{
							ID:            1001349406987920000,
							Amount:        2,
							Quantity:      0.002,
							TradeTurnover: 122.6514,
							Price:         61325.7,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407200271)),
						},
					},
				},
				{
					ID:        100134940704714,
					Timestamp: types.Time(time.UnixMilli(1795407201112)),
					Data: []LinearSwapTrade{
						{
							ID:            1001349407047140000,
							Amount:        30,
							Quantity:      0.03,
							TradeTurnover: 1839.549,
							Price:         61318.3,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407201112)),
						},
						{
							ID:            1001349407047140000,
							Amount:        120,
							Quantity:      0.12,
							TradeTurnover: 7358.196,
							Price:         61318.3,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407201112)),
						},
					},
				},
				{
					ID:        100134940704725,
					Timestamp: types.Time(time.UnixMilli(1795407201113)),
					Data: []LinearSwapTrade{
						{
							ID:            1001349407047250000,
							Amount:        24,
							Quantity:      0.024,
							TradeTurnover: 1471.6392,
							Price:         61318.3,
							Direction:     "buy",
							Timestamp:     types.Time(time.UnixMilli(1795407201113)),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetLinearSwapBatchTrades should decode the trades")
			return
		}
		require.NotEmpty(t, result, "GetLinearSwapBatchTrades must return trades")
		require.NotEmpty(t, result[0].Data, "GetLinearSwapBatchTrades must return a match's trades")
		assert.Positive(t, result[0].Data[0].Price, "GetLinearSwapBatchTrades should return a trade's price")
	})
}

func TestV5Cursor(t *testing.T) {
	t.Parallel()
	assert.Empty(t, v5Cursor(0), "v5Cursor should leave the first page's cursor unset")
	assert.Equal(t, "1331225286568849408", v5Cursor(1331225286568849408), "v5Cursor should format the record ID")
}

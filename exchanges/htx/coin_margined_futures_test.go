package htx

import (
	"context"
	"maps"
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
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

var (
	// swapKlineWindowStart and swapKlineWindowEnd bound the candles the window test gets
	swapKlineWindowStart = time.Date(2026, time.November, 22, 0, 0, 0, 0, time.UTC)
	swapKlineWindowEnd   = swapKlineWindowStart.Add(25 * time.Minute)
	// invalidSwapPair is a contract HTX does not list, which live tests that change the account send so HTX rejects them
	invalidSwapPair = currency.NewPairWithDelimiter("INVALID", "USD", "-")
)

// swapHistoryWindow returns the window the history tests search: the documented replies' 48 hours in mock mode, and
// the last day live, as HTX searches only the last 90 days
func swapHistoryWindow() (start, end time.Time) {
	if mockTests {
		end = time.Date(2026, time.November, 23, 0, 0, 0, 0, time.UTC)
		return end.Add(-swapHistoryWindowLimit), end
	}
	end = time.Now().UTC()
	return end.Add(-24 * time.Hour), end
}

// liveSwapBuyPrice returns half of BTC-USD's last price, rounded to its 0.1 price tick, so a live buy order or trigger
// rests without filling
func liveSwapBuyPrice(t *testing.T) float64 {
	t.Helper()
	overview, err := e.GetSwapMarketOverview(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapMarketOverview must not error")
	require.NotNil(t, overview, "GetSwapMarketOverview must return the market")
	price := math.Round(overview.Close.Float64()*5) / 10
	require.Positive(t, price, "the live test order must have a price")
	return price
}

// cancelLiveSwapOrderOnCleanup cancels an order a live test placed once the test ends
func cancelLiveSwapOrderOnCleanup(t *testing.T, orderID string) {
	t.Helper()
	t.Cleanup(func() {
		_, err := e.CancelSwapOrder(context.WithoutCancel(t.Context()), orderID, "", btcusdPair)
		assert.NoError(t, err, "CancelSwapOrder should cancel the live test order")
	})
}

func TestGetTieredAdjustmentFactorInfo(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTieredAdjustmentFactorInfo(t.Context(), btcusdPair)
		require.NoError(t, err, "GetTieredAdjustmentFactorInfo must not error")
		if mockTests {
			exp := []SwapAdjustmentFactorResponse{
				{
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 125,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  1999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       1,
									MinimumSize:  2000,
									MaximumSize:  9999,
									AdjustFactor: 0.6,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									AdjustFactor: 0.7,
								},
							},
						},
						{
							LeverageRate: 124,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  1999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  2000,
									MaximumSize:  9999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 123,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  1999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  2000,
									MaximumSize:  9999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 122,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  1999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  2000,
									MaximumSize:  9999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 121,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  1999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  2000,
									MaximumSize:  9999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									AdjustFactor: 0.65,
								},
							},
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetTieredAdjustmentFactorInfo should decode the contract's adjustment factors")
			return
		}
		require.Len(t, result, 1, "GetTieredAdjustmentFactorInfo must return the requested contract only")
		assert.Equal(t, "BTC-USD", result[0].ContractCode, "GetTieredAdjustmentFactorInfo should return the requested contract")
		assert.NotEmpty(t, result[0].List, "GetTieredAdjustmentFactorInfo should return the contract's leverage rates")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTieredAdjustmentFactorInfo(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetTieredAdjustmentFactorInfo must not error")
		if mockTests {
			exp := []SwapAdjustmentFactorResponse{
				{
					Symbol:       "XRP",
					ContractCode: "XRP-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 75,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.45,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  19999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       2,
									MinimumSize:  20000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 74,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  19999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  20000,
									AdjustFactor: 0.6,
								},
							},
						},
						{
							LeverageRate: 73,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  19999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  20000,
									AdjustFactor: 0.6,
								},
							},
						},
						{
							LeverageRate: 72,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  19999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  20000,
									AdjustFactor: 0.6,
								},
							},
						},
						{
							LeverageRate: 71,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  19999,
									AdjustFactor: 0.5,
								},
								{
									Ladder:       2,
									MinimumSize:  20000,
									AdjustFactor: 0.6,
								},
							},
						},
					},
				},
				{
					Symbol:       "ETH",
					ContractCode: "ETH-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 125,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  59999,
									AdjustFactor: 0.6,
								},
								{
									Ladder:       2,
									MinimumSize:  60000,
									AdjustFactor: 0.7,
								},
							},
						},
						{
							LeverageRate: 124,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.45,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  59999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       2,
									MinimumSize:  60000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 123,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.45,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  59999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       2,
									MinimumSize:  60000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 122,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.45,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  59999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       2,
									MinimumSize:  60000,
									AdjustFactor: 0.65,
								},
							},
						},
						{
							LeverageRate: 121,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  9999,
									AdjustFactor: 0.45,
								},
								{
									Ladder:       1,
									MinimumSize:  10000,
									MaximumSize:  59999,
									AdjustFactor: 0.55,
								},
								{
									Ladder:       2,
									MinimumSize:  60000,
									AdjustFactor: 0.65,
								},
							},
						},
					},
				},
				{
					Symbol:       "DOGE",
					ContractCode: "DOGE-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 20,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  4999,
									AdjustFactor: 0.2,
								},
								{
									Ladder:       1,
									MinimumSize:  5000,
									MaximumSize:  9999,
									AdjustFactor: 0.3,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									MaximumSize:  14999,
									AdjustFactor: 0.35,
								},
								{
									Ladder:       3,
									MinimumSize:  15000,
									MaximumSize:  19999,
									AdjustFactor: 0.4,
								},
								{
									Ladder:       4,
									MinimumSize:  20000,
									AdjustFactor: 0.5,
								},
							},
						},
						{
							LeverageRate: 19,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  4999,
									AdjustFactor: 0.15,
								},
								{
									Ladder:       1,
									MinimumSize:  5000,
									MaximumSize:  9999,
									AdjustFactor: 0.175,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									MaximumSize:  14999,
									AdjustFactor: 0.2,
								},
								{
									Ladder:       3,
									MinimumSize:  15000,
									MaximumSize:  19999,
									AdjustFactor: 0.25,
								},
								{
									Ladder:       4,
									MinimumSize:  20000,
									AdjustFactor: 0.3,
								},
							},
						},
						{
							LeverageRate: 18,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  4999,
									AdjustFactor: 0.15,
								},
								{
									Ladder:       1,
									MinimumSize:  5000,
									MaximumSize:  9999,
									AdjustFactor: 0.175,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									MaximumSize:  14999,
									AdjustFactor: 0.2,
								},
								{
									Ladder:       3,
									MinimumSize:  15000,
									MaximumSize:  19999,
									AdjustFactor: 0.25,
								},
								{
									Ladder:       4,
									MinimumSize:  20000,
									AdjustFactor: 0.3,
								},
							},
						},
						{
							LeverageRate: 17,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  4999,
									AdjustFactor: 0.15,
								},
								{
									Ladder:       1,
									MinimumSize:  5000,
									MaximumSize:  9999,
									AdjustFactor: 0.175,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									MaximumSize:  14999,
									AdjustFactor: 0.2,
								},
								{
									Ladder:       3,
									MinimumSize:  15000,
									MaximumSize:  19999,
									AdjustFactor: 0.25,
								},
								{
									Ladder:       4,
									MinimumSize:  20000,
									AdjustFactor: 0.3,
								},
							},
						},
						{
							LeverageRate: 16,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									MaximumSize:  4999,
									AdjustFactor: 0.15,
								},
								{
									Ladder:       1,
									MinimumSize:  5000,
									MaximumSize:  9999,
									AdjustFactor: 0.175,
								},
								{
									Ladder:       2,
									MinimumSize:  10000,
									MaximumSize:  14999,
									AdjustFactor: 0.2,
								},
								{
									Ladder:       3,
									MinimumSize:  15000,
									MaximumSize:  19999,
									AdjustFactor: 0.25,
								},
								{
									Ladder:       4,
									MinimumSize:  20000,
									AdjustFactor: 0.3,
								},
							},
						},
					},
				},
				{
					Symbol:       "OAS",
					ContractCode: "OAS-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 20,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.4,
								},
							},
						},
						{
							LeverageRate: 19,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.2,
								},
							},
						},
						{
							LeverageRate: 18,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.2,
								},
							},
						},
						{
							LeverageRate: 17,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.2,
								},
							},
						},
						{
							LeverageRate: 16,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.2,
								},
							},
						},
					},
				},
				{
					Symbol:       "CLV",
					ContractCode: "CLV-USD",
					List: []SwapAdjustmentFactorLeverage{
						{
							LeverageRate: 20,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.8,
								},
							},
						},
						{
							LeverageRate: 19,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.8,
								},
							},
						},
						{
							LeverageRate: 18,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.8,
								},
							},
						},
						{
							LeverageRate: 17,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.8,
								},
							},
						},
						{
							LeverageRate: 16,
							Ladders: []SwapAdjustmentFactorLadder{
								{
									AdjustFactor: 0.8,
								},
							},
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetTieredAdjustmentFactorInfo should decode every contract's adjustment factors")
			return
		}
		assert.Greater(t, len(result), 1, "GetTieredAdjustmentFactorInfo should return every contract")
	})
}

func TestGetOpenInterestInfo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapHistoricalOpenInterestRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapHistoricalOpenInterestRequest{Period: "60min", AmountType: "cryptocurrency", Size: 50}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", req: &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "invalid", AmountType: "cryptocurrency", Size: 50}, err: common.ErrInvalidPeriod},
		{name: "undocumented period", req: &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "5min", AmountType: "cryptocurrency", Size: 50}, err: common.ErrInvalidPeriod},
		{name: "zero size", req: &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "60min", AmountType: "cryptocurrency"}, err: errInvalidSize},
		{name: "size above the maximum", req: &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "60min", AmountType: "cryptocurrency", Size: swapOpenInterestLimit + 1}, err: errInvalidSize},
		{name: "invalid amount type", req: &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "60min", AmountType: "invalid", Size: 50}, err: errInvalidAmountType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetOpenInterestInfo(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetOpenInterestInfo must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetOpenInterestInfo(t.Context(), &SwapHistoricalOpenInterestRequest{ContractCode: btcusdPair, Period: "60min", AmountType: "cryptocurrency", Size: 50})
		require.NoError(t, err, "GetOpenInterestInfo must not error")
		if mockTests {
			exp := &SwapHistoricalOpenInterestResponse{
				Symbol:       "BTC",
				ContractCode: "BTC-USD",
				Tick: []SwapHistoricalOpenInterest{
					{
						Volume:     273.11054875496967,
						AmountType: 2,
						Timestamp:  types.Time(time.Unix(1795406400, 0)),
					},
					{
						Volume:     281.4514251175419,
						AmountType: 2,
						Timestamp:  types.Time(time.Unix(1795402800, 0)),
					},
					{
						Volume:     280.70449621380993,
						AmountType: 2,
						Timestamp:  types.Time(time.Unix(1795399200, 0)),
					},
					{
						Volume:     278.91671215503743,
						AmountType: 2,
						Timestamp:  types.Time(time.Unix(1795395600, 0)),
					},
					{
						Volume:     279.266159527834,
						AmountType: 2,
						Timestamp:  types.Time(time.Unix(1795392000, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "GetOpenInterestInfo should decode the contract's open interest")
			return
		}
		require.NotNil(t, result, "GetOpenInterestInfo must return the contract's open interest")
		assert.Equal(t, "BTC-USD", result.ContractCode, "GetOpenInterestInfo should return the requested contract")
		require.NotEmpty(t, result.Tick, "GetOpenInterestInfo must return a sample")
		assert.Equal(t, uint64(2), result.Tick[0].AmountType, "GetOpenInterestInfo should count coins as requested")
	})
}

func TestGetTraderSentimentIndexAccount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, period string
		code         currency.Pair
		err          error
	}{
		{name: "no contract code", period: "5min", err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", code: btcusdPair, period: "bogus", err: common.ErrInvalidPeriod},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetTraderSentimentIndexAccount(t.Context(), tc.code, tc.period)
			require.ErrorIs(t, err, tc.err, "GetTraderSentimentIndexAccount must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTraderSentimentIndexAccount(t.Context(), btcusdPair, "5min")
		require.NoError(t, err, "GetTraderSentimentIndexAccount must not error")
		if mockTests {
			exp := &SwapEliteAccountRatioResponse{
				Symbol:       "BTC",
				ContractCode: "BTC-USD",
				List: []SwapEliteAccountRatio{
					{
						BuyRatio:  0.775,
						SellRatio: 0.225,
						Timestamp: types.Time(time.Unix(1795398900, 0)),
					},
					{
						BuyRatio:  0.775,
						SellRatio: 0.225,
						Timestamp: types.Time(time.Unix(1795399200, 0)),
					},
					{
						BuyRatio:  0.775,
						SellRatio: 0.225,
						Timestamp: types.Time(time.Unix(1795399500, 0)),
					},
					{
						BuyRatio:  0.775,
						SellRatio: 0.225,
						Timestamp: types.Time(time.Unix(1795399800, 0)),
					},
					{
						BuyRatio:  0.775,
						SellRatio: 0.225,
						Timestamp: types.Time(time.Unix(1795400100, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "GetTraderSentimentIndexAccount should decode the account ratios")
			return
		}
		require.NotNil(t, result, "GetTraderSentimentIndexAccount must return the account ratios")
		assert.Equal(t, "BTC-USD", result.ContractCode, "GetTraderSentimentIndexAccount should return the requested contract")
		assert.NotEmpty(t, result.List, "GetTraderSentimentIndexAccount should return a ratio")
	})
}

func TestGetTraderSentimentIndexPosition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, period string
		code         currency.Pair
		err          error
	}{
		{name: "no contract code", period: "5min", err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", code: btcusdPair, period: "bogus", err: common.ErrInvalidPeriod},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetTraderSentimentIndexPosition(t.Context(), tc.code, tc.period)
			require.ErrorIs(t, err, tc.err, "GetTraderSentimentIndexPosition must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetTraderSentimentIndexPosition(t.Context(), btcusdPair, "5min")
		require.NoError(t, err, "GetTraderSentimentIndexPosition must not error")
		if mockTests {
			exp := &SwapElitePositionRatioResponse{
				Symbol:       "BTC",
				ContractCode: "BTC-USD",
				List: []SwapElitePositionRatio{
					{
						BuyRatio:  0.489,
						SellRatio: 0.511,
						Timestamp: types.Time(time.Unix(1795398900, 0)),
					},
					{
						BuyRatio:  0.489,
						SellRatio: 0.511,
						Timestamp: types.Time(time.Unix(1795399200, 0)),
					},
					{
						BuyRatio:  0.489,
						SellRatio: 0.511,
						Timestamp: types.Time(time.Unix(1795399500, 0)),
					},
					{
						BuyRatio:  0.489,
						SellRatio: 0.511,
						Timestamp: types.Time(time.Unix(1795399800, 0)),
					},
					{
						BuyRatio:  0.489,
						SellRatio: 0.511,
						Timestamp: types.Time(time.Unix(1795400100, 0)),
					},
				},
			}
			assert.Equal(t, exp, result, "GetTraderSentimentIndexPosition should decode the position ratios")
			return
		}
		require.NotNil(t, result, "GetTraderSentimentIndexPosition must return the position ratios")
		assert.Equal(t, "BTC-USD", result.ContractCode, "GetTraderSentimentIndexPosition should return the requested contract")
		assert.NotEmpty(t, result.List, "GetTraderSentimentIndexPosition should return a ratio")
	})
}

func TestGetSystemStatusInfo(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSystemStatusInfo(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSystemStatusInfo must not error")
		if mockTests {
			exp := []SwapSystemStatusResponse{
				{
					Symbol:            "BTC",
					ContractCode:      "BTC-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferIn:        1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
			}
			assert.Equal(t, exp, result, "GetSystemStatusInfo should decode the contract's status")
			return
		}
		require.Len(t, result, 1, "GetSystemStatusInfo must return the requested contract only")
		assert.Equal(t, "BTC-USD", result[0].ContractCode, "GetSystemStatusInfo should return the requested contract")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSystemStatusInfo(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetSystemStatusInfo must not error")
		if mockTests {
			exp := []SwapSystemStatusResponse{
				{
					Symbol:            "VRA",
					ContractCode:      "VRA-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
				{
					Symbol:            "BBF",
					ContractCode:      "BBF-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
				{
					Symbol:            "DOGE",
					ContractCode:      "DOGE-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferIn:        1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
				{
					Symbol:            "CLV",
					ContractCode:      "CLV-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
				{
					Symbol:            "XRP",
					ContractCode:      "XRP-USD",
					Open:              1,
					Close:             1,
					Cancel:            1,
					TransferIn:        1,
					TransferOut:       1,
					MasterTransferSub: 1,
					SubTransferMaster: 1,
				},
			}
			assert.Equal(t, exp, result, "GetSystemStatusInfo should decode every contract's status")
			return
		}
		assert.Greater(t, len(result), 1, "GetSystemStatusInfo should return every contract")
	})
}

func TestGetSwapFundingRate(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapFundingRate(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetSwapFundingRate must require a contract code")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapFundingRate(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSwapFundingRate must not error")
		if mockTests {
			exp := &SwapFundingRateResponse{
				Symbol:       "BTC",
				ContractCode: "BTC-USD",
				FeeAsset:     currency.BTC,
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			}
			assert.Equal(t, exp, result, "GetSwapFundingRate should decode the contract's funding rate")
			return
		}
		require.NotNil(t, result, "GetSwapFundingRate must return the contract's funding rate")
		assert.Equal(t, "BTC-USD", result.ContractCode, "GetSwapFundingRate should return the requested contract")
		assert.False(t, result.FundingTime.Time().IsZero(), "GetSwapFundingRate should return the funding time")
	})
}

func TestGetSwapFundingRates(t *testing.T) {
	t.Parallel()
	result, err := e.GetSwapFundingRates(t.Context())
	require.NoError(t, err, "GetSwapFundingRates must not error")
	if mockTests {
		exp := []SwapFundingRateResponse{
			{
				Symbol:       "CVX",
				ContractCode: "CVX-USD",
				FeeAsset:     currency.NewCode("CVX"),
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			},
			{
				Symbol:       "VRA",
				ContractCode: "VRA-USD",
				FeeAsset:     currency.NewCode("VRA"),
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			},
			{
				Symbol:       "SIS",
				ContractCode: "SIS-USD",
				FeeAsset:     currency.NewCode("SIS"),
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			},
			{
				Symbol:       "BBF",
				ContractCode: "BBF-USD",
				FeeAsset:     currency.NewCode("BBF"),
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			},
			{
				Symbol:       "XRP",
				ContractCode: "XRP-USD",
				FeeAsset:     currency.NewCode("XRP"),
				FundingTime:  types.Time(time.Unix(1795420800, 0)),
				FundingRate:  types.Number(0.0001),
			},
		}
		assert.Equal(t, exp, result, "GetSwapFundingRates should decode every contract's funding rate")
		return
	}
	assert.Greater(t, len(result), 1, "GetSwapFundingRates should return every contract")
}

func TestGetHistoricalFundingRatesForPair(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetHistoricalFundingRatesForPair(t.Context(), currency.EMPTYPAIR, 20, 1)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetHistoricalFundingRatesForPair must require a contract code")
	})
	t.Run("page size above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetHistoricalFundingRatesForPair(t.Context(), btcusdPair, swapPageSizeLimit+1, 1)
		require.ErrorIs(t, err, errLimitAboveMaximum, "GetHistoricalFundingRatesForPair must reject a page size above the maximum")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetHistoricalFundingRatesForPair(t.Context(), btcusdPair, 20, 1)
		require.NoError(t, err, "GetHistoricalFundingRatesForPair must not error")
		if mockTests {
			exp := &SwapHistoricalFundingRatesResponse{
				TotalPage:   366,
				CurrentPage: 1,
				TotalSize:   7301,
				Data: []SwapHistoricalFundingRate{
					{
						Symbol:              "BTC",
						ContractCode:        "BTC-USD",
						FeeAsset:            currency.BTC,
						FundingTime:         types.Time(time.Unix(1795392000, 0)),
						FundingRate:         types.Number(0.0001),
						AveragePremiumIndex: types.Number(-0.000003899484269574),
					},
					{
						Symbol:              "BTC",
						ContractCode:        "BTC-USD",
						FeeAsset:            currency.BTC,
						FundingTime:         types.Time(time.Unix(1795363200, 0)),
						FundingRate:         types.Number(0.0001),
						AveragePremiumIndex: types.Number(-0.000004531179136871),
					},
					{
						Symbol:              "BTC",
						ContractCode:        "BTC-USD",
						FeeAsset:            currency.BTC,
						FundingTime:         types.Time(time.Unix(1795334400, 0)),
						FundingRate:         types.Number(0.0001),
						AveragePremiumIndex: types.Number(-0.000000446181573068),
					},
					{
						Symbol:              "BTC",
						ContractCode:        "BTC-USD",
						FeeAsset:            currency.BTC,
						FundingTime:         types.Time(time.Unix(1795305600, 0)),
						FundingRate:         types.Number(0.0001),
						AveragePremiumIndex: types.Number(-0.000007571490121421),
					},
					{
						Symbol:              "BTC",
						ContractCode:        "BTC-USD",
						FeeAsset:            currency.BTC,
						FundingTime:         types.Time(time.Unix(1795276800, 0)),
						FundingRate:         types.Number(0.0001),
						AveragePremiumIndex: types.Number(0.000011303397600652),
					},
				},
			}
			assert.Equal(t, exp, result, "GetHistoricalFundingRatesForPair should decode the page of funding rates")
			return
		}
		require.NotNil(t, result, "GetHistoricalFundingRatesForPair must return a page")
		assert.Equal(t, uint64(1), result.CurrentPage, "GetHistoricalFundingRatesForPair should return the requested page")
		require.NotEmpty(t, result.Data, "GetHistoricalFundingRatesForPair must return a funding rate")
		assert.Equal(t, "BTC-USD", result.Data[0].ContractCode, "GetHistoricalFundingRatesForPair should return the requested contract")
	})
}

func TestGetLiquidationOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapLiquidationOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapLiquidationOrdersRequest{TradeType: "closed"}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid trade type", req: &SwapLiquidationOrdersRequest{ContractCode: btcusdPair, TradeType: "invalid"}, err: errInvalidTradeType},
		{name: "start after end", req: &SwapLiquidationOrdersRequest{ContractCode: btcusdPair, TradeType: "closed", StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetLiquidationOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetLiquidationOrders must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLiquidationOrders(t.Context(), &SwapLiquidationOrdersRequest{ContractCode: btcusdPair, TradeType: "closed"})
		require.NoError(t, err, "GetLiquidationOrders must not error")
		if mockTests {
			exp := []SwapLiquidationOrderResponse{
				{
					QueryID:      133411480333,
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					Direction:    "sell",
					Offset:       "close",
					Volume:       1,
					Price:        55147.48109380026,
					Amount:       0.001813319448442444,
					CreatedAt:    types.Time(time.UnixMilli(1795241815971)),
				},
				{
					QueryID:      133413070312,
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					Direction:    "sell",
					Offset:       "close",
					Volume:       6,
					Price:        59736.89474368548,
					Amount:       0.010044044012907505,
					CreatedAt:    types.Time(time.UnixMilli(1795336982509)),
				},
				{
					QueryID:      133414015047,
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					Direction:    "sell",
					Offset:       "close",
					Volume:       228,
					Price:        60078.2642997252,
					Amount:       0.37950497181897264,
					CreatedAt:    types.Time(time.UnixMilli(1795401760718)),
				},
			}
			assert.Equal(t, exp, result, "GetLiquidationOrders should decode the contract's liquidation orders")
			return
		}
		for i := range result {
			assert.Equal(t, "BTC-USD", result[i].ContractCode, "GetLiquidationOrders should return the requested contract's orders")
			assert.Equal(t, "sell", result[i].Direction, "GetLiquidationOrders should return liquidated longs only")
		}
	})
	t.Run("error reply", func(t *testing.T) {
		t.Parallel()
		// HTX's reply to a contract it does not list, which sends data as an empty string beside the error code
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"code":1014,"msg":null,"data":"","ts":1795406146977}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.GetLiquidationOrders(t.Context(), &SwapLiquidationOrdersRequest{ContractCode: invalidSwapPair, TradeType: "closed"})
		require.ErrorIs(t, err, errAPIResponse, "GetLiquidationOrders must return HTX's error")
		assert.ErrorContains(t, err, "1014", "GetLiquidationOrders should report HTX's error code")
	})
}

func TestGetSwapMarkets(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapMarkets(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSwapMarkets must not error")
		if mockTests {
			exp := []SwapMarketResponse{
				{
					Symbol:           "BTC",
					ContractCode:     "BTC-USD",
					ContractSize:     100,
					PriceTick:        0.1,
					CreateDate:       types.Time(time.Date(2020, time.March, 25, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "GetSwapMarkets should decode the contract's specification")
			return
		}
		require.Len(t, result, 1, "GetSwapMarkets must return the requested contract only")
		assert.Equal(t, "BTC-USD", result[0].ContractCode, "GetSwapMarkets should return the requested contract")
		assert.Positive(t, result[0].ContractSize, "GetSwapMarkets should return the contract size")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapMarkets(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetSwapMarkets must not error")
		if mockTests {
			exp := []SwapMarketResponse{
				{
					Symbol:           "BTC",
					ContractCode:     "BTC-USD",
					ContractSize:     100,
					PriceTick:        0.1,
					CreateDate:       types.Time(time.Date(2020, time.March, 25, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"globalindex",
						"hot",
						"common",
					},
				},
				{
					Symbol:           "ETH",
					ContractCode:     "ETH-USD",
					ContractSize:     10,
					PriceTick:        0.01,
					CreateDate:       types.Time(time.Date(2020, time.April, 3, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"new",
						"hot",
						"common",
					},
				},
				{
					Symbol:           "XRP",
					ContractCode:     "XRP-USD",
					ContractSize:     10,
					PriceTick:        0.00001,
					CreateDate:       types.Time(time.Date(2020, time.April, 10, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"hot",
						"common",
					},
				},
				{
					Symbol:           "TRX",
					ContractCode:     "TRX-USD",
					ContractSize:     10,
					PriceTick:        0.000001,
					CreateDate:       types.Time(time.Date(2020, time.April, 14, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"common",
					},
				},
				{
					Symbol:           "DOGE",
					ContractCode:     "DOGE-USD",
					ContractSize:     10,
					PriceTick:        0.000001,
					CreateDate:       types.Time(time.Date(2020, time.August, 12, 0, 0, 0, 0, time.UTC)),
					ContractStatus:   1,
					SettlementDate:   types.Time(time.Unix(1795420800, 0)),
					SettlementPeriod: types.Number(8),
					Labels: []string{
						"hot",
						"common",
					},
				},
			}
			assert.Equal(t, exp, result, "GetSwapMarkets should decode every contract's specification")
			return
		}
		assert.Greater(t, len(result), 1, "GetSwapMarkets should return every contract")
	})
}

func TestQuerySwapIndexPriceInfo(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.QuerySwapIndexPriceInfo(t.Context(), btcusdPair)
		require.NoError(t, err, "QuerySwapIndexPriceInfo must not error")
		if mockTests {
			exp := []SwapIndexPriceResponse{
				{
					ContractCode:   "BTC-USD",
					IndexPrice:     61362.1475,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
			}
			assert.Equal(t, exp, result, "QuerySwapIndexPriceInfo should decode the contract's index price")
			return
		}
		require.Len(t, result, 1, "QuerySwapIndexPriceInfo must return the requested contract only")
		assert.Equal(t, "BTC-USD", result[0].ContractCode, "QuerySwapIndexPriceInfo should return the requested contract")
		assert.Positive(t, result[0].IndexPrice, "QuerySwapIndexPriceInfo should return the index price")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.QuerySwapIndexPriceInfo(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "QuerySwapIndexPriceInfo must not error")
		if mockTests {
			exp := []SwapIndexPriceResponse{
				{
					ContractCode:   "VRA-USD",
					IndexPrice:     0.000006423749944755188,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
				{
					ContractCode:   "BBF-USD",
					IndexPrice:     0.0003510559338594267,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
				{
					ContractCode:   "DOGE-USD",
					IndexPrice:     0.055474484096798934,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
				{
					ContractCode:   "CLV-USD",
					IndexPrice:     0.003218205519418718,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
				{
					ContractCode:   "XRP-USD",
					IndexPrice:     0.9350890086264022,
					IndexTimestamp: types.Time(time.UnixMilli(1795407878859)),
				},
			}
			assert.Equal(t, exp, result, "QuerySwapIndexPriceInfo should decode every contract's index price")
			return
		}
		assert.Greater(t, len(result), 1, "QuerySwapIndexPriceInfo should return every contract")
	})
}

func TestGetSwapPriceLimits(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapPriceLimits(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSwapPriceLimits must not error")
		if mockTests {
			exp := []SwapPriceLimitResponse{
				{
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					HighLimit:    62610.5,
					LowLimit:     60155.3,
				},
			}
			assert.Equal(t, exp, result, "GetSwapPriceLimits should decode the contract's price limits")
			return
		}
		require.Len(t, result, 1, "GetSwapPriceLimits must return the requested contract only")
		assert.Greater(t, result[0].HighLimit, result[0].LowLimit, "GetSwapPriceLimits should return a high limit above the low limit")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapPriceLimits(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetSwapPriceLimits must not error")
		if mockTests {
			exp := []SwapPriceLimitResponse{
				{
					Symbol:       "BTC",
					ContractCode: "BTC-USD",
					HighLimit:    62610.5,
					LowLimit:     60155.3,
				},
				{
					Symbol:       "ETH",
					ContractCode: "ETH-USD",
					HighLimit:    1786.15,
					LowLimit:     1682.12,
				},
				{
					Symbol:       "XRP",
					ContractCode: "XRP-USD",
					HighLimit:    0.96371,
					LowLimit:     0.90758,
				},
				{
					Symbol:       "TRX",
					ContractCode: "TRX-USD",
					HighLimit:    0.314453,
					LowLimit:     0.296136,
				},
				{
					Symbol:       "DOGE",
					ContractCode: "DOGE-USD",
					HighLimit:    0.057178,
					LowLimit:     0.053848,
				},
			}
			assert.Equal(t, exp, result, "GetSwapPriceLimits should decode every contract's price limits")
			return
		}
		assert.Greater(t, len(result), 1, "GetSwapPriceLimits should return every contract")
	})
}

func TestSwapOpenInterestInformation(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.SwapOpenInterestInformation(t.Context(), btcusdPair)
		require.NoError(t, err, "SwapOpenInterestInformation must not error")
		if mockTests {
			exp := []SwapOpenInterestResponse{
				{
					Symbol:        "BTC",
					ContractCode:  "BTC-USD",
					Volume:        167096,
					Amount:        272.0826134885213,
					TradeAmount:   89.61734814968986,
					TradeVolume:   54662,
					TradeTurnover: 5466200,
				},
			}
			assert.Equal(t, exp, result, "SwapOpenInterestInformation should decode the contract's open interest")
			return
		}
		require.Len(t, result, 1, "SwapOpenInterestInformation must return the requested contract only")
		assert.Equal(t, "BTC-USD", result[0].ContractCode, "SwapOpenInterestInformation should return the requested contract")
		assert.Positive(t, result[0].Volume, "SwapOpenInterestInformation should return the open volume")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.SwapOpenInterestInformation(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "SwapOpenInterestInformation must not error")
		if mockTests {
			exp := []SwapOpenInterestResponse{
				{
					Symbol:        "XRP",
					ContractCode:  "XRP-USD",
					Volume:        10941,
					Amount:        116897.27015332016,
					TradeAmount:   479354.7852051636,
					TradeVolume:   44302,
					TradeTurnover: 443020,
				},
				{
					Symbol:        "ETH",
					ContractCode:  "ETH-USD",
					Volume:        399467,
					Amount:        2302.602530478139,
					TradeAmount:   1280.5291659447532,
					TradeVolume:   216410,
					TradeTurnover: 2164100,
				},
				{
					Symbol:        "DOGE",
					ContractCode:  "DOGE-USD",
					Volume:        80625,
					Amount:        14523101.864360984,
					TradeAmount:   6946094.011705119,
					TradeVolume:   38206,
					TradeTurnover: 382060,
				},
				{
					Symbol:       "OAS",
					ContractCode: "OAS-USD",
					Volume:       1,
					Amount:       500,
				},
				{
					Symbol:       "CLV",
					ContractCode: "CLV-USD",
					Volume:       1,
					Amount:       1000,
				},
			}
			assert.Equal(t, exp, result, "SwapOpenInterestInformation should decode every contract's open interest")
			return
		}
		assert.Greater(t, len(result), 1, "SwapOpenInterestInformation should return every contract")
	})
}

func TestGetSwapMarketDepth(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapMarketDepth(t.Context(), currency.EMPTYPAIR, "step0")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetSwapMarketDepth must require a contract code")
	})
	t.Run("no depth type", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapMarketDepth(t.Context(), btcusdPair, "")
		require.ErrorIs(t, err, common.ErrParameterRequired, "GetSwapMarketDepth must require a depth type")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapMarketDepth(t.Context(), btcusdPair, "step0")
		require.NoError(t, err, "GetSwapMarketDepth must not error")
		if mockTests {
			exp := &SwapMarketDepthResponse{
				Asks: [][]float64{
					{
						61413.6,
						903,
					},
					{
						61413.7,
						5,
					},
					{
						61413.9,
						10,
					},
					{
						61414.1,
						1,
					},
					{
						61414.4,
						1032,
					},
				},
				Bids: [][]float64{
					{
						61317,
						13,
					},
					{
						61316.3,
						40,
					},
					{
						61308.1,
						47,
					},
					{
						61278.3,
						1,
					},
					{
						61270.2,
						3,
					},
				},
				Channel:   "market.BTC-USD.depth.step0",
				ID:        1795407884,
				MRID:      100005001596634,
				Timestamp: types.Time(time.UnixMilli(1795407884489)),
				Version:   1795407884,
			}
			assert.Equal(t, exp, result, "GetSwapMarketDepth should decode the order book")
			return
		}
		require.NotNil(t, result, "GetSwapMarketDepth must return the order book")
		assert.Equal(t, "market.BTC-USD.depth.step0", result.Channel, "GetSwapMarketDepth should return the requested order book")
		require.NotEmpty(t, result.Asks, "GetSwapMarketDepth must return asks")
		require.NotEmpty(t, result.Bids, "GetSwapMarketDepth must return bids")
		assert.Greater(t, result.Asks[0][0], result.Bids[0][0], "GetSwapMarketDepth should return the best ask above the best bid")
	})
}

func TestGetSwapKlineData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapKlineRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapKlineRequest{Period: "5min"}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "invalid"}, err: common.ErrInvalidPeriod},
		{name: "size above the maximum", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: swapCandleLimit + 1}, err: errInvalidSize},
		{name: "missing start", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: 5, EndTime: time.Now()}, err: common.ErrDateUnset},
		{name: "missing end", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: 5, StartTime: time.Now()}, err: common.ErrDateUnset},
		{name: "reversed range", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: 5, StartTime: time.Unix(200, 0), EndTime: time.Unix(100, 0)}, err: common.ErrStartAfterEnd},
		{name: "equal range", req: &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: 5, StartTime: time.Unix(100, 0), EndTime: time.Unix(100, 0)}, err: common.ErrStartEqualsEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapKlineData(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapKlineData must reject an invalid request")
		})
	}
	t.Run("last candles", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapKlineData(t.Context(), &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", Size: 5})
		require.NoError(t, err, "GetSwapKlineData must not error")
		if mockTests {
			exp := []FuturesKlineResponse{
				{
					Volume:      50,
					Close:       61241.3,
					Count:       9,
					High:        61246.8,
					IDTimestamp: types.Time(time.Unix(1795406400, 0)),
					Low:         61165.6,
					Open:        61171.2,
					Amount:      0.08171700360338056,
				},
				{
					Volume:      92,
					Close:       61219.2,
					Count:       11,
					High:        61224.2,
					IDTimestamp: types.Time(time.Unix(1795406700, 0)),
					Low:         61177.8,
					Open:        61224.2,
					Amount:      0.15029963716365008,
				},
				{
					Volume:      34,
					Close:       61320.1,
					Count:       9,
					High:        61321.7,
					IDTimestamp: types.Time(time.Unix(1795407000, 0)),
					Low:         61204.6,
					Open:        61205.9,
					Amount:      0.05549950913771545,
				},
				{
					Volume:      72,
					Close:       61224.7,
					Count:       14,
					High:        61319.7,
					IDTimestamp: types.Time(time.Unix(1795407300, 0)),
					Low:         61176.7,
					Open:        61319.7,
					Amount:      0.11755546099975593,
				},
				{
					Volume:      48,
					Close:       61413.7,
					Count:       9,
					High:        61413.7,
					IDTimestamp: types.Time(time.Unix(1795407600, 0)),
					Low:         61326,
					Open:        61326,
					Amount:      0.07821140222335748,
				},
			}
			assert.Equal(t, exp, result, "GetSwapKlineData should decode the last candles")
			return
		}
		require.Len(t, result, 5, "GetSwapKlineData must return the requested number of candles")
		assert.Positive(t, result[0].Close, "GetSwapKlineData should return the close price")
	})
	t.Run("window", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapKlineData(t.Context(), &SwapKlineRequest{ContractCode: btcusdPair, Period: "5min", StartTime: swapKlineWindowStart, EndTime: swapKlineWindowEnd})
		require.NoError(t, err, "GetSwapKlineData must not error")
		if mockTests {
			exp := []FuturesKlineResponse{
				{
					Volume:      36,
					Close:       60105.2,
					Count:       6,
					High:        60108.3,
					IDTimestamp: types.Time(time.Unix(1795305600, 0)),
					Low:         60105.2,
					Open:        60108.3,
					Amount:      0.05989372746514586,
				},
				{
					Volume:      64,
					Close:       60265.4,
					Count:       11,
					High:        60265.4,
					IDTimestamp: types.Time(time.Unix(1795305900, 0)),
					Low:         60101.5,
					Open:        60104,
					Amount:      0.10638279062943179,
				},
				{
					Volume:      68,
					Close:       60232.3,
					Count:       9,
					High:        60264.8,
					IDTimestamp: types.Time(time.Unix(1795306200, 0)),
					Low:         60232.3,
					Open:        60264.8,
					Amount:      0.11288124203960816,
				},
				{
					Volume:      50,
					Close:       60224.1,
					Count:       9,
					High:        60231.4,
					IDTimestamp: types.Time(time.Unix(1795306500, 0)),
					Low:         60224.1,
					Open:        60231.4,
					Amount:      0.0830171157354405,
				},
				{
					Volume:      48,
					Close:       60212.5,
					Count:       8,
					High:        60222.3,
					IDTimestamp: types.Time(time.Unix(1795306800, 0)),
					Low:         60212.5,
					Open:        60222.3,
					Amount:      0.0797106616537761,
				},
			}
			assert.Equal(t, exp, result, "GetSwapKlineData should decode the window's candles")
			return
		}
		require.NotEmpty(t, result, "GetSwapKlineData must return the window's candles")
		for i := range result {
			assert.Falsef(t, result[i].IDTimestamp.Time().Before(swapKlineWindowStart), "GetSwapKlineData should return candle %d inside the window", i)
			assert.Falsef(t, result[i].IDTimestamp.Time().After(swapKlineWindowEnd), "GetSwapKlineData should return candle %d inside the window", i)
		}
	})
}

func TestGetSwapMarketOverview(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapMarketOverview(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetSwapMarketOverview must require a contract code")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetSwapMarketOverview(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSwapMarketOverview must not error")
		if mockTests {
			exp := &SwapMarketOverviewResponse{
				ID:     1795407887,
				Amount: types.Number(89.61734814968986),
				Ask: []float64{
					61413.6,
					903,
				},
				Bid: []float64{
					61317.1,
					16,
				},
				Close:     types.Number(61413.7),
				Count:     3193,
				High:      types.Number(61939.8),
				Low:       types.Number(60195.8),
				Open:      types.Number(60854.7),
				Timestamp: types.Time(time.UnixMilli(1795407887924)),
				Volume:    types.Number(54662),
			}
			assert.Equal(t, exp, result, "GetSwapMarketOverview should decode the market overview")
			return
		}
		require.NotNil(t, result, "GetSwapMarketOverview must return the market overview")
		assert.Positive(t, result.Close.Float64(), "GetSwapMarketOverview should return the last price")
		assert.Len(t, result.Ask, 2, "GetSwapMarketOverview should return the best ask's price and amount")
	})
}

func TestGetLastTrade(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLastTrade(t.Context(), btcusdPair)
		require.NoError(t, err, "GetLastTrade must not error")
		if mockTests {
			exp := &SwapLastTradeResponse{
				Data: []SwapLastTrade{
					{
						ID:           1000050015961780000,
						Price:        types.Number(61413.7),
						Amount:       types.Number(10),
						Quantity:     types.Number(0.01628301177098921),
						Direction:    "sell",
						Timestamp:    types.Time(time.UnixMilli(1795407863369)),
						ContractCode: "BTC-USD",
					},
				},
				ID:        1795407889542,
				Timestamp: types.Time(time.UnixMilli(1795407889542)),
			}
			assert.Equal(t, exp, result, "GetLastTrade should decode the contract's last trade")
			return
		}
		require.NotNil(t, result, "GetLastTrade must return the last trades")
		require.NotEmpty(t, result.Data, "GetLastTrade must return a trade")
		assert.Equal(t, "BTC-USD", result.Data[0].ContractCode, "GetLastTrade should return the requested contract's trade")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetLastTrade(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetLastTrade must not error")
		if mockTests {
			exp := &SwapLastTradeResponse{
				Data: []SwapLastTrade{
					{
						ID:           1000016807206950000,
						Price:        types.Number(0.93595),
						Amount:       types.Number(18),
						Quantity:     types.Number(192.31796570329612),
						Direction:    "buy",
						Timestamp:    types.Time(time.UnixMilli(1795407883211)),
						ContractCode: "XRP-USD",
					},
					{
						ID:           1000054243339160000,
						Price:        types.Number(1734.85),
						Amount:       types.Number(100),
						Quantity:     types.Number(0.5764187105513445),
						Direction:    "sell",
						Timestamp:    types.Time(time.UnixMilli(1795407883050)),
						ContractCode: "ETH-USD",
					},
					{
						ID:           1000019768721850000,
						Price:        types.Number(0.055515),
						Amount:       types.Number(4),
						Quantity:     types.Number(720.5259839682968),
						Direction:    "sell",
						Timestamp:    types.Time(time.UnixMilli(1795407745993)),
						ContractCode: "DOGE-USD",
					},
					{
						ID:           1000000008272550000,
						Price:        types.Number(0.02),
						Amount:       types.Number(2),
						Quantity:     types.Number(1000),
						Direction:    "buy",
						Timestamp:    types.Time(time.UnixMilli(1734935985263)),
						ContractCode: "OAS-USD",
					},
					{
						ID:           1000000010841370000,
						Price:        types.Number(0.01),
						Amount:       types.Number(2),
						Quantity:     types.Number(2000),
						Direction:    "sell",
						Timestamp:    types.Time(time.UnixMilli(1750313499824)),
						ContractCode: "CLV-USD",
					},
				},
				ID:        1795407889733,
				Timestamp: types.Time(time.UnixMilli(1795407889733)),
			}
			assert.Equal(t, exp, result, "GetLastTrade should decode every contract's last trade")
			return
		}
		require.NotNil(t, result, "GetLastTrade must return the last trades")
		assert.Greater(t, len(result.Data), 1, "GetLastTrade should return every contract's trade")
	})
}

func TestGetBatchTrades(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		code currency.Pair
		size uint64
		err  error
	}{
		{name: "no contract code", size: 5, err: currency.ErrCurrencyPairEmpty},
		{name: "zero size", code: btcusdPair, err: errInvalidSize},
		{name: "size above the maximum", code: btcusdPair, size: swapCandleLimit + 1, err: errInvalidSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetBatchTrades(t.Context(), tc.code, tc.size)
			require.ErrorIs(t, err, tc.err, "GetBatchTrades must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetBatchTrades(t.Context(), btcusdPair, 5)
		require.NoError(t, err, "GetBatchTrades must not error")
		if mockTests {
			exp := []SwapTradeBatchResponse{
				{
					ID:        100005001592121,
					Timestamp: types.Time(time.UnixMilli(1795407731429)),
					Data: []SwapTrade{
						{
							ID:        1000050015921210000,
							Price:     61336.9,
							Amount:    2,
							Quantity:  0.003260679949589888,
							Direction: "buy",
							Timestamp: types.Time(time.UnixMilli(1795407731429)),
						},
					},
				},
				{
					ID:        100005001593685,
					Timestamp: types.Time(time.UnixMilli(1795407776070)),
					Data: []SwapTrade{
						{
							ID:        1000050015936850000,
							Price:     61388.7,
							Amount:    10,
							Quantity:  0.016289642882159096,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795407776070)),
						},
					},
				},
				{
					ID:        100005001593884,
					Timestamp: types.Time(time.UnixMilli(1795407786697)),
					Data: []SwapTrade{
						{
							ID:        1000050015938840000,
							Price:     61388.5,
							Amount:    2,
							Quantity:  0.0032579391905650083,
							Direction: "buy",
							Timestamp: types.Time(time.UnixMilli(1795407786697)),
						},
					},
				},
				{
					ID:        100005001594680,
					Timestamp: types.Time(time.UnixMilli(1795407818693)),
					Data: []SwapTrade{
						{
							ID:        1000050015946800000,
							Price:     61387.6,
							Amount:    4,
							Quantity:  0.006515973910040464,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795407818693)),
						},
					},
				},
				{
					ID:        100005001596178,
					Timestamp: types.Time(time.UnixMilli(1795407863369)),
					Data: []SwapTrade{
						{
							ID:        1000050015961780000,
							Price:     61413.7,
							Amount:    10,
							Quantity:  0.01628301177098921,
							Direction: "sell",
							Timestamp: types.Time(time.UnixMilli(1795407863369)),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetBatchTrades should decode the trade batches")
			return
		}
		require.NotEmpty(t, result, "GetBatchTrades must return a batch")
		require.NotEmpty(t, result[0].Data, "GetBatchTrades must return a batch's trades")
		assert.Positive(t, result[0].Data[0].Price, "GetBatchTrades should return the trade price")
	})
}

func TestGetPremiumIndexKlineData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, period string
		code         currency.Pair
		size         uint64
		err          error
	}{
		{name: "no contract code", period: "5min", size: 15, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", code: btcusdPair, period: "invalid", size: 15, err: common.ErrInvalidPeriod},
		{name: "zero size", code: btcusdPair, period: "5min", err: errInvalidSize},
		{name: "size above the maximum", code: btcusdPair, period: "5min", size: swapCandleLimit + 1, err: errInvalidSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetPremiumIndexKlineData(t.Context(), tc.code, tc.period, tc.size)
			require.ErrorIs(t, err, tc.err, "GetPremiumIndexKlineData must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetPremiumIndexKlineData(t.Context(), btcusdPair, "5min", 15)
		require.NoError(t, err, "GetPremiumIndexKlineData must not error")
		if mockTests {
			exp := []SwapIndexKlineResponse{
				{
					ID:  types.Time(time.Unix(1795403400, 0)),
					Low: types.Number(-0.000026565775119399),
				},
				{
					ID:  types.Time(time.Unix(1795403700, 0)),
					Low: types.Number(-0.000407362629631359),
				},
				{
					ID:   types.Time(time.Unix(1795404000, 0)),
					Low:  types.Number(-0.000094356857678295),
					High: types.Number(0.002488019086387945),
				},
				{
					ID: types.Time(time.Unix(1795404300, 0)),
				},
				{
					ID: types.Time(time.Unix(1795404600, 0)),
				},
			}
			assert.Equal(t, exp, result, "GetPremiumIndexKlineData should decode the premium index candles")
			return
		}
		// HTX occasionally returns no candles, so only their number is bounded
		assert.LessOrEqual(t, len(result), 15, "GetPremiumIndexKlineData should return at most the requested number of candles")
		for i := range result {
			assert.Falsef(t, result[i].ID.Time().IsZero(), "GetPremiumIndexKlineData should return candle %d's start time", i)
		}
	})
}

func TestGetEstimatedFundingRates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, period string
		code         currency.Pair
		size         uint64
		err          error
	}{
		{name: "no contract code", period: "5min", size: 15, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", code: btcusdPair, period: "invalid", size: 15, err: common.ErrInvalidPeriod},
		{name: "zero size", code: btcusdPair, period: "5min", err: errInvalidSize},
		{name: "size above the maximum", code: btcusdPair, period: "5min", size: swapCandleLimit + 1, err: errInvalidSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetEstimatedFundingRates(t.Context(), tc.code, tc.period, tc.size)
			require.ErrorIs(t, err, tc.err, "GetEstimatedFundingRates must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetEstimatedFundingRates(t.Context(), btcusdPair, "5min", 15)
		require.NoError(t, err, "GetEstimatedFundingRates must not error")
		if mockTests {
			exp := []SwapIndexKlineResponse{
				{
					ID:    types.Time(time.Unix(1795403400, 0)),
					Open:  types.Number(0.0001),
					Close: types.Number(0.0001),
					Low:   types.Number(0.0001),
					High:  types.Number(0.0001),
				},
				{
					ID:    types.Time(time.Unix(1795403700, 0)),
					Open:  types.Number(0.0001),
					Close: types.Number(0.0001),
					Low:   types.Number(0.0001),
					High:  types.Number(0.0001),
				},
				{
					ID:    types.Time(time.Unix(1795404000, 0)),
					Open:  types.Number(0.0001),
					Close: types.Number(0.0001),
					Low:   types.Number(0.0001),
					High:  types.Number(0.0001),
				},
				{
					ID:    types.Time(time.Unix(1795404300, 0)),
					Open:  types.Number(0.0001),
					Close: types.Number(0.0001),
					Low:   types.Number(0.0001),
					High:  types.Number(0.0001),
				},
				{
					ID:    types.Time(time.Unix(1795404600, 0)),
					Open:  types.Number(0.0001),
					Close: types.Number(0.0001),
					Low:   types.Number(0.0001),
					High:  types.Number(0.0001),
				},
			}
			assert.Equal(t, exp, result, "GetEstimatedFundingRates should decode the estimated funding rate candles")
			return
		}
		// HTX occasionally returns no candles, so only their number is bounded
		assert.LessOrEqual(t, len(result), 15, "GetEstimatedFundingRates should return at most the requested number of candles")
		for i := range result {
			assert.Falsef(t, result[i].ID.Time().IsZero(), "GetEstimatedFundingRates should return candle %d's start time", i)
		}
	})
}

func TestGetBasisData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapBasisRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapBasisRequest{Period: "5min", BasisPriceType: "close", Size: 5}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid period", req: &SwapBasisRequest{ContractCode: btcusdPair, Period: "invalid", BasisPriceType: "close", Size: 5}, err: common.ErrInvalidPeriod},
		{name: "zero size", req: &SwapBasisRequest{ContractCode: btcusdPair, Period: "5min", BasisPriceType: "close"}, err: errInvalidSize},
		{name: "size above the maximum", req: &SwapBasisRequest{ContractCode: btcusdPair, Period: "5min", BasisPriceType: "open", Size: swapCandleLimit + 1}, err: errInvalidSize},
		{name: "invalid basis price type", req: &SwapBasisRequest{ContractCode: btcusdPair, Period: "5min", BasisPriceType: "invalid", Size: 5}, err: errInvalidBasisPriceType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetBasisData(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetBasisData must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetBasisData(t.Context(), &SwapBasisRequest{ContractCode: btcusdPair, Period: "5min", BasisPriceType: "close", Size: 5})
		require.NoError(t, err, "GetBasisData must not error")
		if mockTests {
			exp := []SwapBasisResponse{
				{
					ID:            types.Time(time.Unix(1795406700, 0)),
					ContractPrice: types.Number(61219.2),
					IndexPrice:    types.Number(61185.6275),
					Basis:         types.Number(33.5725),
					BasisRate:     types.Number(0.0005486991205573563),
				},
				{
					ID:            types.Time(time.Unix(1795407000, 0)),
					ContractPrice: types.Number(61320.1),
					IndexPrice:    types.Number(61289.58),
					Basis:         types.Number(30.52),
					BasisRate:     types.Number(0.0004979639279629588),
				},
				{
					ID:            types.Time(time.Unix(1795407300, 0)),
					ContractPrice: types.Number(61224.7),
					IndexPrice:    types.Number(61303.44),
					Basis:         types.Number(-78.74),
					BasisRate:     types.Number(-0.0012844303680184994),
				},
				{
					ID:            types.Time(time.Unix(1795407600, 0)),
					ContractPrice: types.Number(61413.7),
					IndexPrice:    types.Number(61349.4325),
					Basis:         types.Number(64.2675),
					BasisRate:     types.Number(0.0010475647024118765),
				},
				{
					ID:            types.Time(time.Unix(1795407900, 0)),
					ContractPrice: types.Number(61413.4),
					IndexPrice:    types.Number(61351.7225),
					Basis:         types.Number(61.6775),
					BasisRate:     types.Number(0.0010053099976125364),
				},
			}
			assert.Equal(t, exp, result, "GetBasisData should decode the basis samples")
			return
		}
		// HTX occasionally returns no samples, so only their number is bounded
		assert.LessOrEqual(t, len(result), 5, "GetBasisData should return at most the requested number of samples")
		for i := range result {
			assert.Positivef(t, result[i].IndexPrice.Float64(), "GetBasisData should return sample %d's index price", i)
		}
	})
}

func TestGetSwapAccountInfo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		code currency.Pair
	}{
		{name: "contract", code: btcusdPair},
		{name: "every contract"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			result, err := e.GetSwapAccountInfo(t.Context(), tc.code)
			require.NoErrorf(t, err, "GetSwapAccountInfo must not error for %s", tc.name)
			if mockTests {
				exp := []SwapAccountResponse{
					{
						Symbol:            currency.NewCode("THETA"),
						ContractCode:      "THETA-USD",
						MarginBalance:     717.6009609625614,
						MarginStatic:      723.9229498590471,
						MarginPosition:    15.4834713942866,
						MarginFrozen:      13.765413852951653,
						MarginAvailable:   688.3520757153232,
						ProfitUnreal:      -6.321988896485648,
						RiskRate:          24.134301218550508,
						LiquidationPrice:  0.1985845228428234,
						WithdrawAvailable: 688.3520757153232,
						LeverageRate:      20,
						AdjustFactor:      0.4,
					},
				}
				assert.Equalf(t, exp, result, "GetSwapAccountInfo should decode the account for %s", tc.name)
				return
			}
			for i := range result {
				assert.NotEmptyf(t, result[i].ContractCode, "GetSwapAccountInfo should return each contract's code for %s", tc.name)
			}
		})
	}
}

func TestGetSwapPositionsInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetSwapPositionsInfo(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapPositionsInfo must not error")
	if mockTests {
		exp := []SwapPositionResponse{
			{
				Symbol:           "THETA",
				ContractCode:     "THETA-USD",
				Volume:           20,
				Available:        20,
				CostOpen:         0.6048347107438017,
				CostHold:         0.65931,
				ProfitUnreal:     -10.5257562398811,
				ProfitRate:       1.0158596753357925,
				Profit:           16.795657677889032,
				PositionMargin:   15.693659761456372,
				LeverageRate:     20,
				Direction:        "buy",
				LastPrice:        0.6372,
				ADLRiskPercent:   types.Number(3),
				LiquidationPrice: types.Number(112),
			},
		}
		assert.Equal(t, exp, result, "GetSwapPositionsInfo should decode the positions")
		return
	}
	for i := range result {
		assert.Equal(t, "BTC-USD", result[i].ContractCode, "GetSwapPositionsInfo should return the requested contract's positions")
	}
}

func TestGetSwapAssetsAndPositions(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapAssetsAndPositions(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetSwapAssetsAndPositions must require a contract code")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapAssetsAndPositions(t.Context(), btcusdPair)
		require.NoError(t, err, "GetSwapAssetsAndPositions must not error")
		if mockTests {
			exp := []SwapAccountPositionResponse{
				{
					Symbol:            currency.NewCode("THETA"),
					ContractCode:      "THETA-USD",
					MarginBalance:     713.633454962959,
					MarginStatic:      723.9229498590471,
					MarginPosition:    15.681846694266717,
					MarginFrozen:      13.765413852951653,
					MarginAvailable:   684.1861944157407,
					ProfitUnreal:      -10.289494896088003,
					RiskRate:          23.834290107178404,
					LiquidationPrice:  0.1985845228428234,
					WithdrawAvailable: 684.1861944157407,
					LeverageRate:      20,
					AdjustFactor:      0.4,
					Positions: []SwapPositionResponse{
						{
							Symbol:         "THETA",
							ContractCode:   "THETA-USD",
							Volume:         20,
							Available:      20,
							CostOpen:       0.6048347107438017,
							CostHold:       0.65931,
							ProfitUnreal:   -10.289494896088003,
							ProfitRate:     1.0301495814890964,
							Profit:         17.03191902168213,
							PositionMargin: 15.681846694266717,
							LeverageRate:   20,
							Direction:      "buy",
							LastPrice:      0.63768,
							ADLRiskPercent: types.Number(3),
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetSwapAssetsAndPositions should decode the account with its positions")
			return
		}
		for i := range result {
			assert.Equal(t, "BTC-USD", result[i].ContractCode, "GetSwapAssetsAndPositions should return the requested contract")
		}
	})
}

func TestGetSwapAllSubAccountAssets(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetSwapAllSubAccountAssets(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapAllSubAccountAssets must not error")
	if mockTests {
		exp := []SwapSubAccountAssetsResponse{
			{
				SubUID: 123456789,
				List: []SwapSubAccountAsset{
					{
						Symbol:        "THETA",
						ContractCode:  "THETA-USD",
						MarginBalance: 100,
						RiskRate:      63.1,
					},
				},
			},
		}
		assert.Equal(t, exp, result, "GetSwapAllSubAccountAssets should decode every sub-account's margin")
		return
	}
	for i := range result {
		assert.NotZero(t, result[i].SubUID, "GetSwapAllSubAccountAssets should return each sub-account's UID")
	}
}

func TestGetSwapSubAccountAssets(t *testing.T) {
	t.Parallel()
	t.Run("no sub-account UID", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapSubAccountAssets(t.Context(), btcusdPair, 0)
		require.ErrorIs(t, err, common.ErrParameterRequired, "GetSwapSubAccountAssets must require a sub-account UID")
	})
	t.Run("sub-account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapSubAccountAssets(t.Context(), btcusdPair, 123456789)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject a sub-account UID from its documentation")
			return
		}
		require.NoError(t, err, "GetSwapSubAccountAssets must not error")
		exp := []SwapAccountResponse{
			{
				Symbol:            currency.NewCode("THETA"),
				ContractCode:      "THETA-USD",
				MarginBalance:     100,
				MarginStatic:      100,
				MarginFrozen:      1.5748031496062993,
				MarginAvailable:   98.4251968503937,
				RiskRate:          63.1,
				WithdrawAvailable: 98.4251968503937,
				LeverageRate:      20,
				AdjustFactor:      0.4,
			},
		}
		assert.Equal(t, exp, result, "GetSwapSubAccountAssets should decode the sub-account's margin")
	})
}

func TestGetSwapSubAccountPositions(t *testing.T) {
	t.Parallel()
	t.Run("no sub-account UID", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapSubAccountPositions(t.Context(), btcusdPair, 0)
		require.ErrorIs(t, err, common.ErrParameterRequired, "GetSwapSubAccountPositions must require a sub-account UID")
	})
	t.Run("sub-account", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapSubAccountPositions(t.Context(), btcusdPair, 123456789)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject a sub-account UID from its documentation")
			return
		}
		require.NoError(t, err, "GetSwapSubAccountPositions must not error")
		exp := []SwapPositionResponse{
			{
				Symbol:           "THETA",
				ContractCode:     "THETA-USD",
				Volume:           2,
				Available:        2,
				CostOpen:         0.62995,
				CostHold:         0.62995,
				ProfitUnreal:     -0.0166228057147171,
				ProfitRate:       -0.01047153645998604,
				Profit:           -0.0166228057147171,
				PositionMargin:   1.586596433331218,
				LeverageRate:     20,
				Direction:        "sell",
				LastPrice:        0.63028,
				ADLRiskPercent:   types.Number(3),
				LiquidationPrice: types.Number(9980),
			},
		}
		assert.Equal(t, exp, result, "GetSwapSubAccountPositions should decode the sub-account's positions")
	})
}

func TestGetAccountFinancialRecords(t *testing.T) {
	t.Parallel()
	start, end := swapHistoryWindow()
	for _, tc := range []struct {
		name string
		req  *SwapFinancialRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapFinancialRecordsRequest{Type: "3,4"}, err: currency.ErrCurrencyPairEmpty},
		{name: "missing start", req: &SwapFinancialRecordsRequest{ContractCode: btcusdPair, EndTime: end}, err: common.ErrDateUnset},
		{name: "start after end", req: &SwapFinancialRecordsRequest{ContractCode: btcusdPair, StartTime: end, EndTime: start}, err: common.ErrStartAfterEnd},
		{name: "window above the maximum", req: &SwapFinancialRecordsRequest{ContractCode: btcusdPair, StartTime: end.Add(-swapHistoryWindowLimit - time.Millisecond), EndTime: end}, err: errHistoryTimeRangeExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetAccountFinancialRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetAccountFinancialRecords must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetAccountFinancialRecords(t.Context(), &SwapFinancialRecordsRequest{ContractCode: btcusdPair, Type: "3,4", StartTime: start, EndTime: end, FromID: 1110, Limit: 20})
		require.NoError(t, err, "GetAccountFinancialRecords must not error")
		if mockTests {
			exp := []SwapFinancialRecordResponse{
				{
					QueryID:      111000,
					ID:           927489216,
					Timestamp:    types.Time(time.UnixMilli(1603869236526)),
					Symbol:       "THETA",
					ContractCode: "THETA-USD",
					Type:         34,
					Amount:       -100,
				},
			}
			assert.Equal(t, exp, result, "GetAccountFinancialRecords should decode the financial records")
			return
		}
		for i := range result {
			assert.Equal(t, "BTC-USD", result[i].ContractCode, "GetAccountFinancialRecords should return the requested contract's records")
		}
	})
}

func TestGetAvailableLeverage(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetAvailableLeverage(t.Context(), btcusdPair)
	require.NoError(t, err, "GetAvailableLeverage must not error")
	if mockTests {
		exp := []SwapAvailableLeverageResponse{
			{
				ContractCode:       "THETA-USD",
				AvailableLevelRate: "1,2,3,5,10,20,30,50,75",
			},
		}
		assert.Equal(t, exp, result, "GetAvailableLeverage should decode the available leverage rates")
		return
	}
	require.Len(t, result, 1, "GetAvailableLeverage must return the requested contract only")
	assert.NotEmpty(t, result[0].AvailableLevelRate, "GetAvailableLeverage should return the available leverage rates")
}

func TestGetSwapOrderLimitInfo(t *testing.T) {
	t.Parallel()
	t.Run("invalid order price type", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapOrderLimitInfo(t.Context(), btcusdPair, "invalid")
		require.ErrorIs(t, err, errInvalidOrderType, "GetSwapOrderLimitInfo must reject an invalid order price type")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapOrderLimitInfo(t.Context(), btcusdPair, "limit")
		require.NoError(t, err, "GetSwapOrderLimitInfo must not error")
		if mockTests {
			exp := &SwapOrderLimitResponse{
				OrderPriceType: "limit",
				List: []SwapOrderLimit{
					{
						Symbol:       "THETA",
						ContractCode: "THETA-USD",
						OpenLimit:    6000,
						CloseLimit:   12000,
					},
				},
			}
			assert.Equal(t, exp, result, "GetSwapOrderLimitInfo should decode the order limits")
			return
		}
		require.NotNil(t, result, "GetSwapOrderLimitInfo must return the order limits")
		assert.Equal(t, "limit", result.OrderPriceType, "GetSwapOrderLimitInfo should return the requested order price type")
	})
}

func TestGetSwapTradingFeeInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetSwapTradingFeeInfo(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapTradingFeeInfo must not error")
	if mockTests {
		exp := []SwapTradingFeeResponse{
			{
				Symbol:        "THETA",
				ContractCode:  "THETA-USD",
				FeeAsset:      currency.NewCode("THETA"),
				OpenMakerFee:  types.Number(0.0002),
				OpenTakerFee:  types.Number(0.0005),
				CloseMakerFee: types.Number(0.0002),
				CloseTakerFee: types.Number(0.0005),
			},
		}
		assert.Equal(t, exp, result, "GetSwapTradingFeeInfo should decode the fee rates")
		return
	}
	require.Len(t, result, 1, "GetSwapTradingFeeInfo must return the requested contract only")
	assert.Equal(t, currency.BTC, result[0].FeeAsset, "GetSwapTradingFeeInfo should return the contract's fee currency")
}

func TestGetSwapTransferLimitInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetSwapTransferLimitInfo(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapTransferLimitInfo must not error")
	if mockTests {
		exp := []SwapTransferLimitResponse{
			{
				Symbol:                     "THETA",
				ContractCode:               "THETA-USD",
				TransferInMaximumEach:      301000000,
				TransferInMinimumEach:      4,
				TransferOutMaximumEach:     30100000,
				TransferOutMinimumEach:     0.000001,
				TransferInMaximumDaily:     3010000000,
				TransferOutMaximumDaily:    602000000,
				NetTransferInMaximumDaily:  1505000000,
				NetTransferOutMaximumDaily: 301000000,
			},
		}
		assert.Equal(t, exp, result, "GetSwapTransferLimitInfo should decode the transfer limits")
		return
	}
	require.Len(t, result, 1, "GetSwapTransferLimitInfo must return the requested contract only")
	assert.Positive(t, result[0].TransferInMaximumEach, "GetSwapTransferLimitInfo should return the largest transfer in")
}

func TestGetSwapPositionLimitInfo(t *testing.T) {
	t.Parallel()
	skipLiveWithoutCredentials(t)
	result, err := e.GetSwapPositionLimitInfo(t.Context(), btcusdPair)
	require.NoError(t, err, "GetSwapPositionLimitInfo must not error")
	if mockTests {
		exp := []SwapPositionLimitResponse{
			{
				Symbol:       "THETA",
				ContractCode: "THETA-USD",
				BuyLimit:     60000,
				SellLimit:    60000,
			},
		}
		assert.Equal(t, exp, result, "GetSwapPositionLimitInfo should decode the position limits")
		return
	}
	require.Len(t, result, 1, "GetSwapPositionLimitInfo must return the requested contract only")
	assert.Positive(t, result[0].BuyLimit, "GetSwapPositionLimitInfo should return the largest long position")
}

func TestAccountTransferData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapMasterSubTransferRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapMasterSubTransferRequest{SubUID: 123456789, Amount: 1, Type: "master_to_sub"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no sub-account UID", req: &SwapMasterSubTransferRequest{ContractCode: btcusdPair, Amount: 1, Type: "master_to_sub"}, err: common.ErrParameterRequired},
		{name: "zero amount", req: &SwapMasterSubTransferRequest{ContractCode: btcusdPair, SubUID: 123456789, Type: "master_to_sub"}, err: errInvalidTransferAmount},
		{name: "invalid transfer type", req: &SwapMasterSubTransferRequest{ContractCode: btcusdPair, SubUID: 123456789, Amount: 1, Type: "invalid"}, err: errInvalidTransferType},
		{name: "client order ID above the maximum", req: &SwapMasterSubTransferRequest{ContractCode: btcusdPair, SubUID: 123456789, Amount: 1, Type: "master_to_sub", ClientOrderID: math.MaxInt64 + 1}, err: errInvalidClientOrderID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.AccountTransferData(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "AccountTransferData must reject an invalid request")
		})
	}
	t.Run("transfer", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		result, err := e.AccountTransferData(t.Context(), &SwapMasterSubTransferRequest{ContractCode: btcusdPair, SubUID: 123456789, Amount: 1, Type: "master_to_sub", ClientOrderID: math.MaxInt64})
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject a sub-account UID from its documentation")
			return
		}
		require.NoError(t, err, "AccountTransferData must not error")
		exp := &SwapMasterSubTransferResponse{OrderID: "771036657058648064"}
		assert.Equal(t, exp, result, "AccountTransferData should decode the transfer")
	})
}

func TestAccountTransferRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapMasterSubTransferRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapMasterSubTransferRecordsRequest{CreateDate: 30}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid transfer type", req: &SwapMasterSubTransferRecordsRequest{ContractCode: btcusdPair, TransferType: "invalid", CreateDate: 30}, err: errInvalidTransferType},
		{name: "zero lookback", req: &SwapMasterSubTransferRecordsRequest{ContractCode: btcusdPair}, err: errInvalidCreateDate},
		{name: "lookback above the maximum", req: &SwapMasterSubTransferRecordsRequest{ContractCode: btcusdPair, CreateDate: swapLookbackDayLimit + 1}, err: errInvalidCreateDate},
		{name: "page size above the maximum", req: &SwapMasterSubTransferRecordsRequest{ContractCode: btcusdPair, CreateDate: 30, PageSize: swapPageSizeLimit + 1}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.AccountTransferRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "AccountTransferRecords must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, transferType string
	}{
		{name: "to sub-accounts", transferType: "master_to_sub"},
		{name: "from sub-accounts", transferType: "sub_to_master"},
		{name: "both directions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			result, err := e.AccountTransferRecords(t.Context(), &SwapMasterSubTransferRecordsRequest{ContractCode: btcusdPair, TransferType: tc.transferType, CreateDate: swapLookbackDayLimit, PageIndex: 1, PageSize: swapPageSizeLimit})
			require.NoErrorf(t, err, "AccountTransferRecords must not error for transfers %s", tc.name)
			if mockTests {
				exp := &SwapMasterSubTransferRecordsResponse{
					TotalPage:   2,
					CurrentPage: 1,
					TotalSize:   4,
					TransferRecord: []SwapMasterSubTransferRecord{
						{
							ID:             927517392,
							Timestamp:      types.Time(time.UnixMilli(1603871064212)),
							Symbol:         "THETA",
							ContractCode:   "THETA-USD",
							SubUID:         "123456789",
							SubAccountName: "tom",
							TransferType:   35,
							Amount:         10,
						},
						{
							ID:             927489221,
							Timestamp:      types.Time(time.UnixMilli(1603869236524)),
							Symbol:         "THETA",
							ContractCode:   "THETA-USD",
							SubUID:         "123456789",
							SubAccountName: "tom",
							TransferType:   34,
							Amount:         -100,
						},
					},
				}
				assert.Equalf(t, exp, result, "AccountTransferRecords should decode the transfers %s", tc.name)
				return
			}
			require.NotNilf(t, result, "AccountTransferRecords must return a page of transfers %s", tc.name)
			assert.Equalf(t, uint64(1), result.CurrentPage, "AccountTransferRecords should return the requested page of transfers %s", tc.name)
		})
	}
}

func TestPlaceSwapOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapOrderRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapOrderRequest{Price: 30000, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}, err: currency.ErrCurrencyPairEmpty},
		{name: "zero volume", req: &SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}, err: order.ErrAmountIsInvalid},
		{name: "invalid direction", req: &SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Volume: 1, Direction: "invalid", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}, err: order.ErrSideIsInvalid},
		{name: "invalid offset", req: &SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Volume: 1, Direction: "buy", Offset: "invalid", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}, err: errInvalidOffset},
		{name: "invalid order price type", req: &SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: "invalid"}, err: errInvalidOrderType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.PlaceSwapOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "PlaceSwapOrders must reject an invalid order")
		})
	}
	t.Run("post-only order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := &SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}
		if !mockTests {
			req.Price = liveSwapBuyPrice(t)
		}
		result, err := e.PlaceSwapOrders(t.Context(), req)
		require.NoError(t, err, "PlaceSwapOrders must not error")
		require.NotNil(t, result, "PlaceSwapOrders must return the order placed")
		if mockTests {
			exp := &SwapOrderResponse{OrderID: 796021813275869184, OrderIDString: "796021813275869184"}
			assert.Equal(t, exp, result, "PlaceSwapOrders should decode the order placed")
			return
		}
		cancelLiveSwapOrderOnCleanup(t, result.OrderIDString)
		assert.NotEmpty(t, result.OrderIDString, "PlaceSwapOrders should return the order's ID")
	})
}

func TestPlaceSwapBatchOrders(t *testing.T) {
	t.Parallel()
	validOrder := SwapOrderRequest{ContractCode: btcusdPair, Price: 30000, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}
	for _, tc := range []struct {
		name string
		req  *SwapBatchOrderRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "nil orders", req: &SwapBatchOrderRequest{}, err: errEmptyOrderBatch},
		{name: "empty batch", req: &SwapBatchOrderRequest{Orders: []SwapOrderRequest{}}, err: errEmptyOrderBatch},
		{name: "more orders than the maximum", req: &SwapBatchOrderRequest{Orders: make([]SwapOrderRequest, swapBatchLimit+1)}, err: errBatchOrderLimitExceeded},
		{name: "invalid order", req: &SwapBatchOrderRequest{Orders: []SwapOrderRequest{validOrder, {Price: 30000, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypePostOnly}}}, err: currency.ErrCurrencyPairEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.PlaceSwapBatchOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "PlaceSwapBatchOrders must reject an invalid batch")
		})
	}
	t.Run("orders", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		limitOrder := validOrder
		limitOrder.OrderPriceType = orderPriceTypeLimit
		req := &SwapBatchOrderRequest{Orders: []SwapOrderRequest{validOrder, limitOrder}}
		if !mockTests {
			price := liveSwapBuyPrice(t)
			req.Orders[0].Price, req.Orders[1].Price = price, price
		}
		result, err := e.PlaceSwapBatchOrders(t.Context(), req)
		require.NoError(t, err, "PlaceSwapBatchOrders must not error")
		require.NotNil(t, result, "PlaceSwapBatchOrders must return the batch's results")
		if mockTests {
			exp := &SwapBatchOrderResponse{
				Errors: []BatchOrderError{
					{
						ErrorCode:    1034,
						ErrorMessage: "Incorrect field of order price type.",
						Index:        2,
					},
				},
				Success: []BatchOrderSuccess{
					{
						Index:         1,
						OrderID:       771038739454672896,
						OrderIDString: "771038739454672896",
					},
				},
			}
			assert.Equal(t, exp, result, "PlaceSwapBatchOrders should decode the orders placed and rejected")
			return
		}
		for i := range result.Success {
			cancelLiveSwapOrderOnCleanup(t, result.Success[i].OrderIDString)
		}
		assert.Len(t, result.Success, 2, "PlaceSwapBatchOrders should place both orders resting below the market")
	})
}

func TestCancelSwapOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orderIDs, clientOrderIDs string
		code                           currency.Pair
		err                            error
	}{
		{name: "missing IDs", code: btcusdPair, err: order.ErrOrderIDNotSet},
		{name: "mixed IDs", code: btcusdPair, orderIDs: "123", clientOrderIDs: "456", err: errMixedOrderIdentifiers},
		{name: "more order IDs than the maximum", code: btcusdPair, orderIDs: strings.Repeat("123,", swapBatchLimit) + "123", err: errCancelOrderLimitExceeded},
		{name: "more client order IDs than the maximum", code: btcusdPair, clientOrderIDs: strings.Repeat("123,", swapBatchLimit) + "123", err: errCancelOrderLimitExceeded},
		{name: "no contract code", orderIDs: "123", err: currency.ErrCurrencyPairEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelSwapOrder(t.Context(), tc.orderIDs, tc.clientOrderIDs, tc.code)
			require.ErrorIs(t, err, tc.err, "CancelSwapOrder must reject invalid identifiers")
		})
	}
	for _, tc := range []struct {
		name, orderIDs, clientOrderIDs string
	}{
		{name: "order IDs", orderIDs: "768503271974985728,771038212360937472"},
		{name: "client order IDs", clientOrderIDs: "768503271974985728,771038212360937472"},
		{name: "the maximum order IDs", orderIDs: strings.Repeat("768503271974985728,", swapBatchLimit-1) + "771038212360937472"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			result, err := e.CancelSwapOrder(t.Context(), tc.orderIDs, tc.clientOrderIDs, btcusdPair)
			if !mockTests {
				if err != nil {
					require.ErrorIsf(t, err, request.ErrAuthRequestFailed, "HTX must reject cancelling %s from its documentation", tc.name)
					return
				}
				require.NotNilf(t, result, "CancelSwapOrder must return the cancellations of %s", tc.name)
				assert.NotEmptyf(t, result.Errors, "HTX should fail to cancel %s from its documentation", tc.name)
				return
			}
			require.NoErrorf(t, err, "CancelSwapOrder must not error for %s", tc.name)
			exp := &SwapCancelOrdersResponse{
				Errors:    []SwapCancelOrderError{{OrderID: "768503271974985728", ErrorCode: 1061, ErrorMessage: missingOrderMessage}},
				Successes: "771038212360937472",
			}
			assert.Equalf(t, exp, result, "CancelSwapOrder should decode the cancellations of %s", tc.name)
		})
	}
}

func TestCancelAllSwapOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, direction, offset string
		code                    currency.Pair
		err                     error
	}{
		{name: "no contract code", err: currency.ErrCurrencyPairEmpty},
		{name: "invalid direction", code: btcusdPair, direction: "invalid", err: order.ErrSideIsInvalid},
		{name: "invalid offset", code: btcusdPair, offset: "invalid", err: errInvalidOffset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelAllSwapOrders(t.Context(), tc.code, tc.direction, tc.offset)
			require.ErrorIs(t, err, tc.err, "CancelAllSwapOrders must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, direction, offset string
	}{
		{name: "every order"},
		{name: "buys opening positions", direction: "buy", offset: "open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			code := btcusdPair
			if !mockTests {
				code = invalidSwapPair
			}
			result, err := e.CancelAllSwapOrders(t.Context(), code, tc.direction, tc.offset)
			if !mockTests {
				require.ErrorIsf(t, err, request.ErrAuthRequestFailed, "HTX must reject cancelling %s of a contract it does not list", tc.name)
				return
			}
			require.NoErrorf(t, err, "CancelAllSwapOrders must not error for %s", tc.name)
			exp := &SwapCancelOrdersResponse{Errors: []SwapCancelOrderError{}, Successes: "769851022939828224,770281496367714304,771038739454672896"}
			assert.Equalf(t, exp, result, "CancelAllSwapOrders should decode the cancellations of %s", tc.name)
		})
	}
}

func TestSwitchCoinMarginedLeverage(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.SwitchCoinMarginedLeverage(t.Context(), currency.EMPTYPAIR, 10)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "SwitchCoinMarginedLeverage must require a contract code")
	})
	t.Run("zero leverage", func(t *testing.T) {
		t.Parallel()
		_, err := e.SwitchCoinMarginedLeverage(t.Context(), btcusdPair, 0)
		require.ErrorIs(t, err, errInvalidLeverage, "SwitchCoinMarginedLeverage must require a leverage rate")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		code := btcusdPair
		if !mockTests {
			code = invalidSwapPair
		}
		result, err := e.SwitchCoinMarginedLeverage(t.Context(), code, 10)
		if !mockTests {
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject switching the leverage of a contract it does not list")
			return
		}
		require.NoError(t, err, "SwitchCoinMarginedLeverage must not error")
		exp := &SwitchCoinMarginedLeverageResponse{ContractCode: "theta-usd", LeverageRate: 10}
		assert.Equal(t, exp, result, "SwitchCoinMarginedLeverage should decode the leverage rate switched to")
	})
	t.Run("error reply", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// HTX's documented reply to a leverage rate it rejects
			_, err := w.Write([]byte(`{"status":"error","err_code":1037,"err_msg":"The leverage is invalid. Please contact the customer service.","ts":1603872583224}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.SwitchCoinMarginedLeverage(t.Context(), btcusdPair, 10)
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "SwitchCoinMarginedLeverage must return HTX's error")
		assert.ErrorContains(t, err, "The leverage is invalid", "SwitchCoinMarginedLeverage should report HTX's error message")
	})
	t.Run("dedicated rate limit", func(t *testing.T) {
		t.Parallel()
		var sent atomic.Int32
		ex := newTestServerExchange(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
		require.NoError(t, ex.EnableRateLimiter(), "EnableRateLimiter must not error")
		// A long refill interval makes routing observable without timing assertions or sleeps
		limits := maps.Clone(ex.Requester.GetRateLimiterDefinitions())
		request.WithLimiter(limits)(ex.Requester)
		limits[htxSwapSwitchLeverage] = request.NewRateLimitWithWeight(time.Hour, 1, 1)
		require.NoError(t, limits[htxSwapSwitchLeverage].RateLimit(t.Context()), "the dedicated allowance must be exhausted")
		_, err := ex.SwitchCoinMarginedLeverage(request.WithDelayNotAllowed(t.Context()), btcusdPair, 10)
		require.ErrorIs(t, err, request.ErrDelayNotAllowed, "SwitchCoinMarginedLeverage must use its exhausted dedicated allowance")
		assert.Zero(t, sent.Load(), "a rate-limited request should not reach the server")
	})
}

func TestGetSwapOrderInfo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orderIDs, clientOrderIDs string
		code                           currency.Pair
		err                            error
	}{
		{name: "missing IDs", code: btcusdPair, err: order.ErrOrderIDNotSet},
		{name: "mixed IDs", code: btcusdPair, orderIDs: "123", clientOrderIDs: "456", err: errMixedOrderIdentifiers},
		{name: "more order IDs than the maximum", code: btcusdPair, orderIDs: strings.Repeat("123,", swapOrderInfoLimit) + "123", err: errLimitAboveMaximum},
		{name: "no contract code", orderIDs: "123", err: currency.ErrCurrencyPairEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapOrderInfo(t.Context(), tc.code, tc.orderIDs, tc.clientOrderIDs)
			require.ErrorIs(t, err, tc.err, "GetSwapOrderInfo must reject invalid identifiers")
		})
	}
	t.Run("order", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapOrderInfo(t.Context(), btcusdPair, "771043577949732864", "")
		if !mockTests {
			if err != nil {
				require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject an order ID from its documentation")
				return
			}
			assert.Empty(t, result, "GetSwapOrderInfo should find no order by an ID from HTX's documentation")
			return
		}
		require.NoError(t, err, "GetSwapOrderInfo must not error")
		exp := []SwapOrderInfoResponse{
			{
				Symbol:          "THETA",
				ContractCode:    "THETA-USD",
				Volume:          1,
				Price:           0.6,
				OrderPriceType:  "post_only",
				OrderType:       1,
				Direction:       "buy",
				Offset:          "open",
				LeverageRate:    20,
				OrderID:         771043577949732900,
				OrderIDString:   "771043577949732864",
				CreatedAt:       types.Time(time.UnixMilli(1603872714279)),
				FeeAsset:        currency.NewCode("THETA"),
				MarginFrozen:    0.8333333333333334,
				Status:          3,
				OrderSource:     "api",
				CancelledSource: "timeout-canceled-order",
			},
		}
		assert.Equal(t, exp, result, "GetSwapOrderInfo should decode the order")
	})
}

func TestGetSwapOrderDetails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapOrderDetailsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapOrderDetailsRequest{OrderID: "770434885714452480"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no order ID", req: &SwapOrderDetailsRequest{ContractCode: btcusdPair}, err: order.ErrOrderIDNotSet},
		{name: "invalid order type", req: &SwapOrderDetailsRequest{ContractCode: btcusdPair, OrderID: "770434885714452480", OrderType: "invalid"}, err: errInvalidOrderType},
		{name: "page size above the maximum", req: &SwapOrderDetailsRequest{ContractCode: btcusdPair, OrderID: "770434885714452480", PageSize: swapPageSizeLimit + 1}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapOrderDetails(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapOrderDetails must reject an invalid request")
		})
	}
	t.Run("order", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapOrderDetails(t.Context(), &SwapOrderDetailsRequest{ContractCode: btcusdPair, OrderID: "770434885714452480", CreatedAt: time.UnixMilli(1603727590740), OrderType: "quotation", PageIndex: 1, PageSize: 20})
		if !mockTests {
			if err != nil {
				require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must reject an order ID from its documentation")
				return
			}
			require.NotNil(t, result, "GetSwapOrderDetails must return a reply")
			assert.Zero(t, result.OrderID, "GetSwapOrderDetails should find no order by an ID from HTX's documentation")
			return
		}
		require.NoError(t, err, "GetSwapOrderDetails must not error")
		exp := &SwapOrderDetailResponse{
			Symbol:            "THETA",
			ContractCode:      "THETA-USD",
			LeverageRate:      20,
			Direction:         "buy",
			Offset:            "close",
			Volume:            10,
			Price:             0.66,
			CreatedAt:         types.Time(time.UnixMilli(1603727590740)),
			OrderSource:       "android",
			OrderPriceType:    "post_only",
			Profit:            1.0803950690222015,
			TotalPage:         1,
			CurrentPage:       1,
			TotalSize:         1,
			Fee:               -0.030303030303030304,
			FeeAsset:          currency.NewCode("THETA"),
			OrderID:           770434885714452500,
			OrderIDString:     "770434885714452480",
			OrderType:         types.Number(1),
			Status:            6,
			TradeAveragePrice: 0.66,
			TradeTurnover:     100,
			TradeVolume:       10,
			CancelledSource:   "timeout-canceled-order",
			Trades: []SwapOrderDetailTrade{
				{
					TradeID:       49637561388,
					ID:            "49637561388-770434885714452480-1",
					TradePrice:    0.66,
					TradeVolume:   10,
					TradeTurnover: 100,
					TradeFee:      -0.030303030303030304,
					FeeAsset:      currency.NewCode("THETA"),
					Role:          "maker",
					CreatedAt:     types.Time(time.UnixMilli(1603728041854)),
					Profit:        1.0803950690222015,
				},
			},
		}
		assert.Equal(t, exp, result, "GetSwapOrderDetails should decode the order with its trades")
	})
}

func TestGetSwapOpenOrders(t *testing.T) {
	t.Parallel()
	t.Run("page size above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetSwapOpenOrders(t.Context(), btcusdPair, 1, swapPageSizeLimit+1)
		require.ErrorIs(t, err, errLimitAboveMaximum, "GetSwapOpenOrders must reject a page size above the maximum")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapOpenOrders(t.Context(), btcusdPair, 1, 20)
		require.NoError(t, err, "GetSwapOpenOrders must not error")
		if mockTests {
			exp := &SwapOpenOrdersResponse{
				Orders: []SwapOpenOrder{
					{
						Symbol:         "THETA",
						ContractCode:   "THETA-USD",
						Volume:         1,
						Price:          0.6,
						OrderPriceType: "post_only",
						OrderType:      1,
						Direction:      "buy",
						Offset:         "open",
						LeverageRate:   20,
						OrderID:        771043577949732864,
						OrderIDString:  "771043577949732864",
						CreatedAt:      types.Time(time.UnixMilli(1603872714279)),
						UpdateTime:     types.Time(time.UnixMilli(1606975980467)),
						FeeAsset:       currency.NewCode("THETA"),
						MarginFrozen:   0.8333333333333334,
						Status:         3,
						OrderSource:    "api",
					},
				},
				TotalPage:   1,
				CurrentPage: 1,
				TotalSize:   1,
			}
			assert.Equal(t, exp, result, "GetSwapOpenOrders should decode the page of open orders")
			return
		}
		require.NotNil(t, result, "GetSwapOpenOrders must return a page")
		for i := range result.Orders {
			assert.Equal(t, "BTC-USD", result.Orders[i].ContractCode, "GetSwapOpenOrders should return the requested contract's orders")
		}
	})
}

func TestGetSwapOrderHistory(t *testing.T) {
	t.Parallel()
	start, end := swapHistoryWindow()
	for _, tc := range []struct {
		name string
		req  *SwapOrderHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapOrderHistoryRequest{TradeType: "all", Type: "all"}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid trade type", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "invalid", Type: "all"}, err: errInvalidTradeType},
		{name: "invalid request type", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "invalid"}, err: errInvalidRequestType},
		{name: "invalid status", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "all", Statuses: []order.Status{order.Rejected}}, err: errInvalidOrderStatus},
		{name: "missing end", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "all", StartTime: start}, err: common.ErrDateUnset},
		{name: "start after end", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "all", StartTime: end, EndTime: start}, err: common.ErrStartAfterEnd},
		{name: "empty window", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "all", StartTime: start, EndTime: start}, err: common.ErrStartEqualsEnd},
		{name: "window above the maximum", req: &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", Type: "all", StartTime: end.Add(-swapHistoryWindowLimit - time.Millisecond), EndTime: end}, err: errHistoryTimeRangeExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapOrderHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapOrderHistory must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, tradeType, requestType string
	}{
		{name: "every type", tradeType: "all", requestType: "all"},
		{name: "default types"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			result, err := e.GetSwapOrderHistory(t.Context(), &SwapOrderHistoryRequest{ContractCode: btcusdPair, TradeType: tc.tradeType, Type: tc.requestType, StartTime: start, EndTime: end, FromID: 1110, Limit: 50})
			require.NoErrorf(t, err, "GetSwapOrderHistory must not error for %s", tc.name)
			if mockTests {
				exp := []SwapOrderHistoryResponse{
					{
						QueryID:         111000,
						OrderID:         771043577949732900,
						OrderIDString:   "771043577949732864",
						Symbol:          "THETA",
						ContractCode:    "THETA-USD",
						LeverageRate:    20,
						Direction:       "buy",
						Offset:          "open",
						Volume:          1,
						Price:           0.6,
						CreateDate:      types.Time(time.UnixMilli(1603872714279)),
						UpdateTime:      types.Time(time.UnixMilli(1603872714279)),
						OrderSource:     "api",
						OrderPriceType:  LegacyOrderPriceType("post_only"),
						MarginFrozen:    0.8333333333333334,
						Status:          3,
						OrderType:       1,
						FeeAsset:        currency.NewCode("THETA"),
						CancelledSource: "timeout-canceled-order",
					},
				}
				assert.Equalf(t, exp, result, "GetSwapOrderHistory should decode the order history for %s", tc.name)
				return
			}
			for i := range result {
				assert.Equalf(t, "BTC-USD", result[i].ContractCode, "GetSwapOrderHistory should return the requested contract's orders for %s", tc.name)
			}
		})
	}
	t.Run("error reply", func(t *testing.T) {
		t.Parallel()
		// HTX's reply to a contract it does not list, which sends data as an empty string beside the error code
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := w.Write([]byte(`{"code":1014,"msg":null,"data":"","ts":1795406146977}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.GetSwapOrderHistory(t.Context(), &SwapOrderHistoryRequest{ContractCode: invalidSwapPair, TradeType: "all", Type: "all"})
		require.ErrorIs(t, err, request.ErrAuthRequestFailed, "GetSwapOrderHistory must return HTX's error")
		assert.ErrorContains(t, err, "1014", "GetSwapOrderHistory should report HTX's error code")
	})
}

func TestGetSwapTradeHistory(t *testing.T) {
	t.Parallel()
	start, end := swapHistoryWindow()
	for _, tc := range []struct {
		name string
		req  *SwapTradeHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapTradeHistoryRequest{TradeType: "all"}, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid trade type", req: &SwapTradeHistoryRequest{ContractCode: btcusdPair, TradeType: "invalid"}, err: errInvalidTradeType},
		{name: "window above the maximum", req: &SwapTradeHistoryRequest{ContractCode: btcusdPair, TradeType: "all", StartTime: end.Add(-swapHistoryWindowLimit - time.Millisecond), EndTime: end}, err: errHistoryTimeRangeExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapTradeHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapTradeHistory must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, tradeType string
	}{
		{name: "every trade type", tradeType: "all"},
		{name: "default trade type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			result, err := e.GetSwapTradeHistory(t.Context(), &SwapTradeHistoryRequest{ContractCode: btcusdPair, TradeType: tc.tradeType, StartTime: start, EndTime: end, FromID: 1110, Limit: 50})
			require.NoErrorf(t, err, "GetSwapTradeHistory must not error for %s", tc.name)
			if mockTests {
				exp := []SwapTradeHistoryResponse{
					{
						QueryID:          111000,
						ID:               "49637561388-770434885714452480-1",
						MatchID:          49637561388,
						OrderID:          770434885714452480,
						OrderIDString:    "770434885714452480",
						Symbol:           "THETA",
						ContractCode:     "THETA-USD",
						Direction:        "buy",
						Offset:           "close",
						TradeVolume:      10,
						TradePrice:       0.66,
						TradeTurnover:    100,
						CreateDate:       types.Time(time.UnixMilli(1603728041854)),
						OffsetProfitLoss: 1.0803950690222015,
						TradeFee:         -0.030303030303030304,
						Role:             "Maker",
						FeeAsset:         currency.NewCode("THETA"),
						OrderSource:      "android",
					},
				}
				assert.Equalf(t, exp, result, "GetSwapTradeHistory should decode the trade history for %s", tc.name)
				return
			}
			for i := range result {
				assert.Equalf(t, "BTC-USD", result[i].ContractCode, "GetSwapTradeHistory should return the requested contract's trades for %s", tc.name)
			}
		})
	}
}

func TestPlaceLightningCloseOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapLightningCloseOrderRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapLightningCloseOrderRequest{Volume: 1, Direction: "sell"}, err: currency.ErrCurrencyPairEmpty},
		{name: "zero volume", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Direction: "sell"}, err: order.ErrAmountIsInvalid},
		{name: "invalid direction", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "invalid"}, err: order.ErrSideIsInvalid},
		{name: "client order ID above the maximum", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "sell", ClientOrderID: math.MaxInt64 + 1}, err: errInvalidClientOrderID},
		{name: "invalid price type", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "sell", OrderPriceType: "invalid"}, err: errInvalidOrderPriceType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.PlaceLightningCloseOrder(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "PlaceLightningCloseOrder must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name string
		req  *SwapLightningCloseOrderRequest
	}{
		{name: "client order ID", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "sell", ClientOrderID: 9086, OrderPriceType: orderPriceTypeLightning}},
		{name: "maximum client order ID", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "sell", ClientOrderID: math.MaxInt64, OrderPriceType: orderPriceTypeLightning}},
		{name: "default order price type", req: &SwapLightningCloseOrderRequest{ContractCode: btcusdPair, Volume: 1, Direction: "sell"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			if !mockTests {
				tc.req.ContractCode = invalidSwapPair
			}
			result, err := e.PlaceLightningCloseOrder(t.Context(), tc.req)
			if !mockTests {
				require.ErrorIsf(t, err, request.ErrAuthRequestFailed, "HTX must reject closing a position with a %s in a contract it does not list", tc.name)
				return
			}
			require.NoErrorf(t, err, "PlaceLightningCloseOrder must not error with a %s", tc.name)
			exp := &SwapOrderResponse{OrderID: 770434885714452480, OrderIDString: "770434885714452480", ClientOrderID: 9086}
			assert.Equalf(t, exp, result, "PlaceLightningCloseOrder should decode the order placed with a %s", tc.name)
		})
	}
}

func TestPlaceSwapTriggerOrder(t *testing.T) {
	t.Parallel()
	valid := SwapTriggerOrderRequest{ContractCode: btcusdPair, TriggerType: "smallerOrEqual", TriggerPrice: 30000, OrderPrice: 30000, OrderPriceType: orderPriceTypeLimit, Volume: 1, Direction: "buy", Offset: "open", LeverageRate: 5}
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.PlaceSwapTriggerOrder(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "PlaceSwapTriggerOrder must reject a nil request")
	})
	for _, tc := range []struct {
		name   string
		modify func(*SwapTriggerOrderRequest)
		err    error
	}{
		{name: "no contract code", modify: func(r *SwapTriggerOrderRequest) { r.ContractCode = currency.EMPTYPAIR }, err: currency.ErrCurrencyPairEmpty},
		{name: "invalid trigger type", modify: func(r *SwapTriggerOrderRequest) { r.TriggerType = "invalid" }, err: errInvalidTriggerType},
		{name: "zero trigger price", modify: func(r *SwapTriggerOrderRequest) { r.TriggerPrice = 0 }, err: common.ErrParameterRequired},
		{name: "zero volume", modify: func(r *SwapTriggerOrderRequest) { r.Volume = 0 }, err: order.ErrAmountIsInvalid},
		{name: "invalid direction", modify: func(r *SwapTriggerOrderRequest) { r.Direction = "invalid" }, err: order.ErrSideIsInvalid},
		{name: "invalid offset", modify: func(r *SwapTriggerOrderRequest) { r.Offset = "invalid" }, err: errInvalidOffset},
		{name: "invalid order price type", modify: func(r *SwapTriggerOrderRequest) { r.OrderPriceType = "invalid" }, err: errInvalidOrderPriceType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := valid
			tc.modify(&req)
			_, err := e.PlaceSwapTriggerOrder(t.Context(), &req)
			require.ErrorIs(t, err, tc.err, "PlaceSwapTriggerOrder must reject an invalid order")
		})
	}
	t.Run("trigger order", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		req := valid
		if !mockTests {
			req.TriggerPrice = liveSwapBuyPrice(t)
			req.OrderPrice = req.TriggerPrice
		}
		result, err := e.PlaceSwapTriggerOrder(t.Context(), &req)
		require.NoError(t, err, "PlaceSwapTriggerOrder must not error")
		require.NotNil(t, result, "PlaceSwapTriggerOrder must return the trigger order placed")
		if mockTests {
			exp := &SwapTriggerOrderResponse{OrderID: 7002240, OrderIDString: "7002240"}
			assert.Equal(t, exp, result, "PlaceSwapTriggerOrder should decode the trigger order placed")
			return
		}
		t.Cleanup(func() {
			_, err := e.CancelSwapTriggerOrder(context.WithoutCancel(t.Context()), btcusdPair, result.OrderIDString)
			assert.NoError(t, err, "CancelSwapTriggerOrder should cancel the live test trigger order")
		})
		assert.NotEmpty(t, result.OrderIDString, "PlaceSwapTriggerOrder should return the trigger order's ID")
	})
}

func TestCancelSwapTriggerOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orderIDs string
		code           currency.Pair
		err            error
	}{
		{name: "no contract code", orderIDs: "7002236", err: currency.ErrCurrencyPairEmpty},
		{name: "no order ID", code: btcusdPair, err: order.ErrOrderIDNotSet},
		{name: "more order IDs than the maximum", code: btcusdPair, orderIDs: strings.Repeat("7002236,", swapBatchLimit) + "7002242", err: errCancelOrderLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelSwapTriggerOrder(t.Context(), tc.code, tc.orderIDs)
			require.ErrorIs(t, err, tc.err, "CancelSwapTriggerOrder must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, orderIDs string
	}{
		{name: "orders", orderIDs: "7002236,7002242"},
		{name: "the maximum orders", orderIDs: strings.Repeat("7002236,", swapBatchLimit-1) + "7002242"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			result, err := e.CancelSwapTriggerOrder(t.Context(), btcusdPair, tc.orderIDs)
			if !mockTests {
				if err != nil {
					require.ErrorIsf(t, err, request.ErrAuthRequestFailed, "HTX must reject cancelling %s from its documentation", tc.name)
					return
				}
				require.NotNilf(t, result, "CancelSwapTriggerOrder must return the cancellations of %s", tc.name)
				assert.NotEmptyf(t, result.Errors, "HTX should fail to cancel %s from its documentation", tc.name)
				return
			}
			require.NoErrorf(t, err, "CancelSwapTriggerOrder must not error for %s", tc.name)
			exp := &SwapCancelOrdersResponse{
				Errors:    []SwapCancelOrderError{{OrderID: "7002236", ErrorCode: 1061, ErrorMessage: missingOrderMessage}},
				Successes: "7002242",
			}
			assert.Equalf(t, exp, result, "CancelSwapTriggerOrder should decode the cancellations of %s with the failed orders' quoted IDs", tc.name)
		})
	}
}

func TestCancelAllSwapTriggerOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, direction, offset string
		code                    currency.Pair
		err                     error
	}{
		{name: "no contract code", err: currency.ErrCurrencyPairEmpty},
		{name: "invalid direction", code: btcusdPair, direction: "invalid", err: order.ErrSideIsInvalid},
		{name: "invalid offset", code: btcusdPair, offset: "invalid", err: errInvalidOffset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelAllSwapTriggerOrders(t.Context(), tc.code, tc.direction, tc.offset)
			require.ErrorIs(t, err, tc.err, "CancelAllSwapTriggerOrders must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name, direction, offset string
	}{
		{name: "every trigger order"},
		{name: "sells closing positions", direction: "sell", offset: "close"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveUnlessCanManipulate(t)
			code := btcusdPair
			if !mockTests {
				code = invalidSwapPair
			}
			result, err := e.CancelAllSwapTriggerOrders(t.Context(), code, tc.direction, tc.offset)
			if !mockTests {
				require.ErrorIsf(t, err, request.ErrAuthRequestFailed, "HTX must reject cancelling %s of a contract it does not list", tc.name)
				return
			}
			require.NoErrorf(t, err, "CancelAllSwapTriggerOrders must not error for %s", tc.name)
			exp := &SwapCancelOrdersResponse{Errors: []SwapCancelOrderError{}, Successes: "7002240,7002241"}
			assert.Equalf(t, exp, result, "CancelAllSwapTriggerOrders should decode the cancellations of %s", tc.name)
		})
	}
}

func TestGetSwapTriggerOrderHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapTriggerOrderHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapTriggerOrderHistoryRequest{Status: "0", TradeType: "all", CreateDate: 30}, err: currency.ErrCurrencyPairEmpty},
		{name: "no status", req: &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, TradeType: "all", CreateDate: 30}, err: common.ErrParameterRequired},
		{name: "invalid trade type", req: &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, Status: "0", TradeType: "invalid", CreateDate: 30}, err: errInvalidTradeType},
		{name: "zero lookback", req: &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, Status: "0", TradeType: "all"}, err: errInvalidCreateDate},
		{name: "lookback above the maximum", req: &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, Status: "0", TradeType: "all", CreateDate: swapLookbackDayLimit + 1}, err: errInvalidCreateDate},
		{name: "page size above the maximum", req: &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, Status: "0", TradeType: "all", CreateDate: 30, PageSize: swapPageSizeLimit + 1}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapTriggerOrderHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapTriggerOrderHistory must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapTriggerOrderHistory(t.Context(), &SwapTriggerOrderHistoryRequest{ContractCode: btcusdPair, Status: "0", TradeType: "all", CreateDate: 30, PageIndex: 1, PageSize: 20})
		require.NoError(t, err, "GetSwapTriggerOrderHistory must not error")
		if mockTests {
			exp := &SwapTriggerOrderHistoryResponse{
				Orders: []SwapTriggerOrder{
					{
						Symbol:          "THETA",
						ContractCode:    "THETA-USD",
						TriggerType:     "ge",
						Volume:          25,
						OrderType:       1,
						Direction:       "sell",
						Offset:          "open",
						LeverageRate:    20,
						OrderID:         7002242,
						OrderIDString:   "7002242",
						RelationOrderID: "-1",
						OrderPriceType:  "limit",
						Status:          6,
						OrderSource:     "api",
						TriggerPrice:    0.72,
						OrderPrice:      0.72,
						CreatedAt:       types.Time(time.UnixMilli(1603874287699)),
						CancelledAt:     types.Time(time.UnixMilli(1603874307539)),
						UpdateTime:      types.Time(time.UnixMilli(1603874287699)),
					},
				},
				TotalPage:   7,
				CurrentPage: 1,
				TotalSize:   7,
			}
			assert.Equal(t, exp, result, "GetSwapTriggerOrderHistory should decode the page of trigger orders")
			return
		}
		require.NotNil(t, result, "GetSwapTriggerOrderHistory must return a page")
		for i := range result.Orders {
			assert.Equal(t, "BTC-USD", result.Orders[i].ContractCode, "GetSwapTriggerOrderHistory should return the requested contract's trigger orders")
		}
	})
}

func TestGetSwapSettlementRecords(t *testing.T) {
	t.Parallel()
	start, end := swapHistoryWindow()
	for _, tc := range []struct {
		name string
		req  *SwapSettlementRecordsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &SwapSettlementRecordsRequest{StartTime: start, EndTime: end}, err: currency.ErrCurrencyPairEmpty},
		{name: "missing end", req: &SwapSettlementRecordsRequest{ContractCode: btcusdPair, StartTime: start}, err: common.ErrDateUnset},
		{name: "start after end", req: &SwapSettlementRecordsRequest{ContractCode: btcusdPair, StartTime: end, EndTime: start}, err: common.ErrStartAfterEnd},
		{name: "page size above the maximum", req: &SwapSettlementRecordsRequest{ContractCode: btcusdPair, PageSize: swapPageSizeLimit + 1}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetSwapSettlementRecords(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetSwapSettlementRecords must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetSwapSettlementRecords(t.Context(), &SwapSettlementRecordsRequest{ContractCode: btcusdPair, StartTime: start, EndTime: end, PageIndex: 1, PageSize: 20})
		require.NoError(t, err, "GetSwapSettlementRecords must not error")
		if mockTests {
			exp := &SwapSettlementRecordsResponse{
				TotalPage:   231,
				CurrentPage: 1,
				TotalSize:   231,
				SettlementRecords: []SwapSettlementRecord{
					{
						Symbol:               "THETA",
						ContractCode:         "THETA-USD",
						MarginBalanceInitial: 716.9105820184488,
						MarginBalance:        723.9229498590471,
						SettlementProfitReal: 7.012367840598277,
						SettlementTime:       types.Time(time.UnixMilli(1603843204027)),
						FundingFee:           0.15243320057344192,
						FeeAsset:             currency.NewCode("THETA"),
						Positions: []SwapSettlementPosition{
							{
								Symbol:                 "THETA",
								ContractCode:           "THETA-USD",
								Direction:              "buy",
								Volume:                 20,
								CostOpen:               0.6048347107438017,
								CostHoldPrevious:       0.64473,
								CostHold:               0.65931,
								SettlementProfitUnreal: 6.859934640024835,
								SettlementPrice:        0.65931,
								SettlementType:         "settlement",
							},
						},
					},
				},
			}
			assert.Equal(t, exp, result, "GetSwapSettlementRecords should decode the page of settlement records")
			return
		}
		require.NotNil(t, result, "GetSwapSettlementRecords must return a page")
		for i := range result.SettlementRecords {
			assert.Equal(t, "BTC-USD", result.SettlementRecords[i].ContractCode, "GetSwapSettlementRecords should return the requested contract's settlements")
		}
	})
}

func TestFormatSwapContractCode(t *testing.T) {
	t.Parallel()
	_, err := e.formatSwapContractCode(currency.EMPTYPAIR)
	require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "formatSwapContractCode must reject an empty contract code")
	code, err := e.formatSwapContractCode(currency.NewBTCUSD())
	require.NoError(t, err, "formatSwapContractCode must not error")
	assert.Equal(t, "BTC-USD", code, "formatSwapContractCode should format the contract code as HTX expects")
}

func TestAddSwapPage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		pageIndex, pageSize uint64
		exp                 map[string]any
		err                 error
	}{
		{name: "no page", exp: map[string]any{}},
		{name: "first page", pageIndex: 1, pageSize: 20, exp: map[string]any{"page_index": uint64(1), "page_size": uint64(20)}},
		{name: "the maximum page size", pageSize: swapPageSizeLimit, exp: map[string]any{"page_size": uint64(swapPageSizeLimit)}},
		{name: "page size above the maximum", pageSize: swapPageSizeLimit + 1, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := make(map[string]any)
			err := addSwapPage(body, tc.pageIndex, tc.pageSize)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "addSwapPage must reject an invalid page")
				return
			}
			require.NoError(t, err, "addSwapPage must not error")
			assert.Equal(t, tc.exp, body, "addSwapPage should set the page asked for")
		})
	}
}

func TestAddSwapHistoryWindow(t *testing.T) {
	t.Parallel()
	start := time.UnixMilli(1795219200000)
	for _, tc := range []struct {
		name          string
		start, end    time.Time
		fromID, limit uint64
		exp           map[string]any
		err           error
	}{
		{name: "no window", exp: map[string]any{"direct": "next"}},
		{name: "every parameter", start: start, end: start.Add(time.Hour), fromID: 1110, limit: 50, exp: map[string]any{"start_time": int64(1795219200000), "end_time": int64(1795222800000), "direct": "next", "from_id": uint64(1110), "limit": uint64(50)}},
		{name: "the maximum window", start: start, end: start.Add(swapHistoryWindowLimit), exp: map[string]any{"start_time": int64(1795219200000), "end_time": int64(1795392000000), "direct": "next"}},
		{name: "window above the maximum", start: start, end: start.Add(swapHistoryWindowLimit + time.Millisecond), err: errHistoryTimeRangeExceeded},
		{name: "missing start", end: start, err: common.ErrDateUnset},
		{name: "start after end", start: start.Add(time.Hour), end: start, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := make(map[string]any)
			err := addSwapHistoryWindow(body, tc.start, tc.end, tc.fromID, tc.limit)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "addSwapHistoryWindow must reject an invalid window")
				return
			}
			require.NoError(t, err, "addSwapHistoryWindow must not error")
			assert.Equal(t, tc.exp, body, "addSwapHistoryWindow should set the window and paging asked for")
		})
	}
}

func TestSwapOrderBody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *SwapOrderRequest
		exp  map[string]any
	}{
		{
			name: "limit order",
			req:  &SwapOrderRequest{ContractCode: btcusdPair, ClientOrderID: "77", Price: 30000, Volume: 2, Direction: "BUY", Offset: "close", LeverageRate: 5, OrderPriceType: orderPriceTypeLimit},
			exp:  map[string]any{"contract_code": "BTC-USD", "client_order_id": "77", "price": 30000.0, "volume": 2.0, "direction": "BUY", "offset": "close", "lever_rate": 5.0, "order_price_type": orderPriceTypeLimit},
		},
		{
			name: "optimal order without a price or client order ID",
			req:  &SwapOrderRequest{ContractCode: btcusdPair, Volume: 2, Direction: "sell", Offset: "open", LeverageRate: 5, OrderPriceType: orderPriceTypeOptimal20},
			exp:  map[string]any{"contract_code": "BTC-USD", "volume": 2.0, "direction": "sell", "offset": "open", "lever_rate": 5.0, "order_price_type": orderPriceTypeOptimal20},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body, err := e.swapOrderBody(tc.req)
			require.NoError(t, err, "swapOrderBody must not error")
			assert.Equal(t, tc.exp, body, "swapOrderBody should send the order's documented keys only")
		})
	}
}

func TestValidateSwapDirection(t *testing.T) {
	t.Parallel()
	for _, direction := range []string{"buy", "sell", "BUY", "SELL"} {
		assert.NoErrorf(t, validateSwapDirection(direction), "validateSwapDirection should accept %s", direction)
	}
	for _, direction := range []string{"", "long", "invalid"} {
		assert.ErrorIsf(t, validateSwapDirection(direction), order.ErrSideIsInvalid, "validateSwapDirection should reject %q", direction)
	}
}

func TestValidateSwapOffset(t *testing.T) {
	t.Parallel()
	for _, offset := range []string{"open", "close", "OPEN"} {
		assert.NoErrorf(t, validateSwapOffset(offset), "validateSwapOffset should accept %s", offset)
	}
	for _, offset := range []string{"", "both", "invalid"} {
		assert.ErrorIsf(t, validateSwapOffset(offset), errInvalidOffset, "validateSwapOffset should reject %q", offset)
	}
}

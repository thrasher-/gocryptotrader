package htx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestGetV5OpenInterest(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5OpenInterest(t.Context(), currency.EMPTYPAIR)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5OpenInterest must require a contract code")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5OpenInterest(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetV5OpenInterest must not error")
		require.NotNil(t, result, "GetV5OpenInterest must return the contract's open interest")
		if mockTests {
			exp := &V5OpenInterestResponse{
				ContractCode:  "BTC-USDT",
				Amount:        types.Number(9099.379),
				Volume:        types.Number(9099379),
				Value:         types.Number(559611808.5),
				TradeAmount:   types.Number(7676.962),
				TradeVolume:   types.Number(7676962),
				TradeTurnover: types.Number(465200348.2946),
			}
			assert.Equal(t, exp, result, "GetV5OpenInterest should decode the contract's open interest")
			return
		}
		assert.Equal(t, "BTC-USDT", result.ContractCode, "GetV5OpenInterest should return the requested contract")
		assert.Positive(t, result.Volume.Float64(), "GetV5OpenInterest should return the contract's open volume")
	})
}

func TestGetV5AssetsDeductionCurrencies(t *testing.T) {
	t.Parallel()
	result, err := e.GetV5AssetsDeductionCurrencies(t.Context())
	require.NoError(t, err, "GetV5AssetsDeductionCurrencies must not error")
	require.NotNil(t, result, "GetV5AssetsDeductionCurrencies must return the deduction currencies")
	if mockTests {
		exp := &V5AssetsDeductionCurrenciesResponse{
			Currency: []currency.Code{
				currency.NewCode("HTX"),
			},
		}
		assert.Equal(t, exp, result, "GetV5AssetsDeductionCurrencies should decode the deduction currencies")
		return
	}
	assert.NotEmpty(t, result.Currency, "GetV5AssetsDeductionCurrencies should return a currency")
}

func TestGetV5MultiAssetsMarginCurrencies(t *testing.T) {
	t.Parallel()
	result, err := e.GetV5MultiAssetsMarginCurrencies(t.Context())
	require.NoError(t, err, "GetV5MultiAssetsMarginCurrencies must not error")
	require.NotNil(t, result, "GetV5MultiAssetsMarginCurrencies must return the collateral currencies")
	if mockTests {
		exp := &V5MultiAssetsMarginCurrenciesResponse{
			MultiAssets: []currency.Code{
				currency.BTC,
				currency.NewCode("BETH"),
				currency.ETH,
				currency.NewCode("USDD"),
				currency.USDT,
				currency.USDC,
				currency.TRX,
				currency.NewCode("HTX"),
			},
		}
		assert.Equal(t, exp, result, "GetV5MultiAssetsMarginCurrencies should decode the collateral currencies")
		return
	}
	assert.Contains(t, result.MultiAssets, currency.USDT, "GetV5MultiAssetsMarginCurrencies should accept USDT as collateral")
}

func TestGetV5EliteAccountRatio(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5EliteAccountRatio(t.Context(), currency.EMPTYPAIR, "5min")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5EliteAccountRatio must require a contract code")
	})
	t.Run("no period", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5EliteAccountRatio(t.Context(), btcusdtPair, "")
		require.ErrorIs(t, err, errPeriodUnset, "GetV5EliteAccountRatio must require a period")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5EliteAccountRatio(t.Context(), btcusdtPair, "5min")
		require.NoError(t, err, "GetV5EliteAccountRatio must not error")
		if mockTests {
			exp := []V5EliteRatioResponse{
				{
					Timestamp:    types.Time(time.Unix(1795395900, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.33),
					SellRatio:    types.Number(0.17),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396200, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.33),
					SellRatio:    types.Number(0.17),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396500, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.33),
					SellRatio:    types.Number(0.16),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396800, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.33),
					SellRatio:    types.Number(0.16),
				},
				{
					Timestamp:    types.Time(time.Unix(1795397100, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.33),
					SellRatio:    types.Number(0.16),
				},
			}
			assert.Equal(t, exp, result, "GetV5EliteAccountRatio should decode the account ratios")
			return
		}
		require.NotEmpty(t, result, "GetV5EliteAccountRatio must return a ratio")
		assert.Equal(t, "BTC-USDT", result[0].ContractCode, "GetV5EliteAccountRatio should return the requested contract")
	})
}

func TestGetV5ElitePositionRatio(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5ElitePositionRatio(t.Context(), currency.EMPTYPAIR, "5min")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5ElitePositionRatio must require a contract code")
	})
	t.Run("no period", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5ElitePositionRatio(t.Context(), btcusdtPair, "")
		require.ErrorIs(t, err, errPeriodUnset, "GetV5ElitePositionRatio must require a period")
	})
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5ElitePositionRatio(t.Context(), btcusdtPair, "5min")
		require.NoError(t, err, "GetV5ElitePositionRatio must not error")
		if mockTests {
			exp := []V5EliteRatioResponse{
				{
					Timestamp:    types.Time(time.Unix(1795395900, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.464),
					SellRatio:    types.Number(0.536),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396200, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.463),
					SellRatio:    types.Number(0.537),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396500, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.465),
					SellRatio:    types.Number(0.535),
				},
				{
					Timestamp:    types.Time(time.Unix(1795396800, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.464),
					SellRatio:    types.Number(0.536),
				},
				{
					Timestamp:    types.Time(time.Unix(1795397100, 0)),
					ContractCode: "BTC-USDT",
					BuyRatio:     types.Number(0.465),
					SellRatio:    types.Number(0.535),
				},
			}
			assert.Equal(t, exp, result, "GetV5ElitePositionRatio should decode the position ratios")
			return
		}
		require.NotEmpty(t, result, "GetV5ElitePositionRatio must return a ratio")
		assert.Equal(t, "BTC-USDT", result[0].ContractCode, "GetV5ElitePositionRatio should return the requested contract")
	})
}

func TestGetV5EstimatedSettlementPrice(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5EstimatedSettlementPrice(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetV5EstimatedSettlementPrice must not error")
		if mockTests {
			exp := []V5EstimatedSettlementPriceResponse{
				{
					ContractCode:             "BTC-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(61461.6),
				},
			}
			assert.Equal(t, exp, result, "GetV5EstimatedSettlementPrice should decode the contract's estimate")
			return
		}
		require.Len(t, result, 1, "GetV5EstimatedSettlementPrice must return the requested contract only")
		assert.Equal(t, "BTC-USDT", result[0].ContractCode, "GetV5EstimatedSettlementPrice should return the requested contract")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5EstimatedSettlementPrice(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetV5EstimatedSettlementPrice must not error")
		if mockTests {
			exp := []V5EstimatedSettlementPriceResponse{
				{
					ContractCode:             "MDT-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(100.08),
				},
				{
					ContractCode:             "SPOT-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(582.1),
				},
				{
					ContractCode:             "TWLO-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(174.61),
				},
				{
					ContractCode:             "ADI-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(355.8),
				},
				{
					ContractCode:             "CVXSTOCK-USDT",
					SettlementType:           "settlement",
					EstimatedSettlementPrice: types.Number(208.66),
				},
			}
			assert.Equal(t, exp, result, "GetV5EstimatedSettlementPrice should decode every contract's estimate")
			return
		}
		assert.Greater(t, len(result), 1, "GetV5EstimatedSettlementPrice should return every contract")
	})
}

func TestGetV5FundingRates(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5FundingRates(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "GetV5FundingRates must reject a nil request")
	})
	for _, tc := range []struct {
		name  string
		codes currency.Pairs
	}{
		{name: "no contracts"},
		{name: "more contracts than the maximum", codes: make(currency.Pairs, 11)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5FundingRates(t.Context(), &V5FundingRatesRequest{ContractCodes: tc.codes})
			require.ErrorIs(t, err, errContractCodeLimitExceeded, "GetV5FundingRates must take between 1 and 10 contracts")
		})
	}
	t.Run("empty contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5FundingRates(t.Context(), &V5FundingRatesRequest{ContractCodes: currency.Pairs{btcusdtPair, currency.EMPTYPAIR}})
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5FundingRates must reject an empty contract code")
	})
	t.Run("contracts", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5FundingRates(t.Context(), &V5FundingRatesRequest{ContractCodes: currency.Pairs{btcusdtPair, ethusdtPair}})
		require.NoError(t, err, "GetV5FundingRates must not error")
		if mockTests {
			exp := []V5FundingRateResponse{
				{
					ContractCode:       "BTC-USDT",
					FundingRate:        types.Number(0.00009382113025727),
					FundingTime:        types.Time(time.Unix(1795420800, 0)),
					NextFundingTime:    types.Time(time.Unix(1795449600, 0)),
					MinimumFundingRate: types.Number(-0.003),
					MaximumFundingRate: types.Number(0.003),
				},
				{
					ContractCode:       "ETH-USDT",
					FundingRate:        types.Number(0.0000184545700872),
					FundingTime:        types.Time(time.Unix(1795420800, 0)),
					NextFundingTime:    types.Time(time.Unix(1795449600, 0)),
					MinimumFundingRate: types.Number(-0.003),
					MaximumFundingRate: types.Number(0.003),
				},
			}
			assert.Equal(t, exp, result, "GetV5FundingRates should decode the contracts' funding rates")
			return
		}
		require.Len(t, result, 2, "GetV5FundingRates must return the requested contracts")
		assert.True(t, result[0].NextFundingTime.Time().After(result[0].FundingTime.Time()), "GetV5FundingRates should return the next funding time after the current one")
	})
}

func TestGetV5FundingRateHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5FundingRateHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5FundingRateHistoryRequest{Limit: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "limit above the maximum", req: &V5FundingRateHistoryRequest{ContractCode: btcusdtPair, Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5FundingRateHistoryRequest{ContractCode: btcusdtPair, StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5FundingRateHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5FundingRateHistory must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5FundingRateHistory(t.Context(), &V5FundingRateHistoryRequest{ContractCode: btcusdtPair, Limit: 10})
		require.NoError(t, err, "GetV5FundingRateHistory must not error")
		if mockTests {
			exp := []V5FundingRateHistoryResponse{
				{
					ID:             "15956",
					ContractCode:   "BTC-USDT",
					FundingRate:    types.Number(0.000058996903193694),
					FundingTime:    types.Time(time.Unix(1795392000, 0)),
					FundingFeeType: "normal",
				},
				{
					ID:             "15954",
					ContractCode:   "BTC-USDT",
					FundingRate:    types.Number(0.000028041759300971),
					FundingTime:    types.Time(time.Unix(1795363200, 0)),
					FundingFeeType: "normal",
				},
				{
					ID:             "15952",
					ContractCode:   "BTC-USDT",
					FundingRate:    types.Number(-0.000065270746578561),
					FundingTime:    types.Time(time.Unix(1795334400, 0)),
					FundingFeeType: "normal",
				},
				{
					ID:             "15950",
					ContractCode:   "BTC-USDT",
					FundingRate:    types.Number(-0.00007856144917864),
					FundingTime:    types.Time(time.Unix(1795305600, 0)),
					FundingFeeType: "normal",
				},
				{
					ID:             "15947",
					ContractCode:   "BTC-USDT",
					FundingRate:    types.Number(-0.000064444502719097),
					FundingTime:    types.Time(time.Unix(1795276800, 0)),
					FundingFeeType: "normal",
				},
			}
			assert.Equal(t, exp, result, "GetV5FundingRateHistory should decode the contract's funding rates")
			return
		}
		require.NotEmpty(t, result, "GetV5FundingRateHistory must return a funding rate")
		assert.Equal(t, "BTC-USDT", result[0].ContractCode, "GetV5FundingRateHistory should return the requested contract")
	})
}

func TestGetV5PriceLimits(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5PriceLimits(t.Context(), btcusdtPair)
		require.NoError(t, err, "GetV5PriceLimits must not error")
		if mockTests {
			exp := []V5PriceLimitResponse{
				{
					ContractCode: "BTC-USDT",
					HighLimit:    types.Number(64549.6),
					LowLimit:     types.Number(58402.1),
				},
			}
			assert.Equal(t, exp, result, "GetV5PriceLimits should decode the contract's price limits")
			return
		}
		require.Len(t, result, 1, "GetV5PriceLimits must return the requested contract only")
		assert.Greater(t, result[0].HighLimit.Float64(), result[0].LowLimit.Float64(), "GetV5PriceLimits should return a high limit above the low limit")
	})
	t.Run("every contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5PriceLimits(t.Context(), currency.EMPTYPAIR)
		require.NoError(t, err, "GetV5PriceLimits must not error")
		if mockTests {
			exp := []V5PriceLimitResponse{
				{
					ContractCode: "BTC-USDT",
					HighLimit:    types.Number(64551.1),
					LowLimit:     types.Number(58403.4),
				},
				{
					ContractCode: "BTC-USDT-261127",
					HighLimit:    types.Number(62715.2),
					LowLimit:     types.Number(60255.8),
				},
				{
					ContractCode: "BTC-USDT-261204",
					HighLimit:    types.Number(62716.2),
					LowLimit:     types.Number(60256.8),
				},
				{
					ContractCode: "ETH-USDT-261127",
					HighLimit:    types.Number(1767.78),
					LowLimit:     types.Number(1698.46),
				},
				{
					ContractCode: "ETH-USDT-261204",
					HighLimit:    types.Number(1767.68),
					LowLimit:     types.Number(1698.37),
				},
			}
			assert.Equal(t, exp, result, "GetV5PriceLimits should decode every contract's price limits")
			return
		}
		assert.Greater(t, len(result), 1, "GetV5PriceLimits should return every contract")
	})
}

func TestGetV5LiquidationOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5LiquidationOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code or pair", req: &V5LiquidationOrdersRequest{Limit: 10}, err: errContractCodeOrPairUnset},
		{name: "limit above the maximum", req: &V5LiquidationOrdersRequest{ContractCode: btcusdtPair, Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5LiquidationOrdersRequest{Pair: btcusdtPair, StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5LiquidationOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5LiquidationOrders must reject an invalid request")
		})
	}
	for _, tc := range []struct {
		name string
		req  *V5LiquidationOrdersRequest
	}{
		{name: "contract", req: &V5LiquidationOrdersRequest{ContractCode: btcusdtPair, Limit: 10}},
		{name: "pair", req: &V5LiquidationOrdersRequest{Pair: btcusdtPair, Limit: 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result, err := e.GetV5LiquidationOrders(t.Context(), tc.req)
			require.NoErrorf(t, err, "GetV5LiquidationOrders must not error for a %s", tc.name)
			if mockTests {
				exp := []V5LiquidationOrderResponse{
					{
						ID:              "187231485841",
						ContractCode:    "BTC-USDT",
						LiquidationTime: types.Time(time.UnixMilli(1795398449451)),
						Side:            "sell",
						PositionSide:    "long",
						Volume:          types.Number(16),
						Amount:          types.Number(16),
						BankruptPrice:   types.Number(60730.7),
						TradeTurnover:   types.Number(971.6912),
					},
					{
						ID:              "125879072803",
						ContractCode:    "BTC-USDT",
						LiquidationTime: types.Time(time.UnixMilli(1795401717493)),
						Side:            "sell",
						PositionSide:    "long",
						Volume:          types.Number(1050),
						Amount:          types.Number(1050),
						BankruptPrice:   types.Number(60419.9),
						TradeTurnover:   types.Number(63440.895),
					},
					{
						ID:              "125235206943",
						ContractCode:    "BTC-USDT",
						LiquidationTime: types.Time(time.UnixMilli(1795401717425)),
						Side:            "sell",
						PositionSide:    "long",
						Volume:          types.Number(59),
						Amount:          types.Number(59),
						BankruptPrice:   types.Number(60413.5),
						TradeTurnover:   types.Number(3564.3965),
					},
					{
						ID:              "125235199520",
						ContractCode:    "BTC-USDT",
						LiquidationTime: types.Time(time.UnixMilli(1795401713461)),
						Side:            "sell",
						PositionSide:    "both",
						Volume:          types.Number(8),
						Amount:          types.Number(8),
						BankruptPrice:   types.Number(60429.6),
						TradeTurnover:   types.Number(483.4368),
					},
					{
						ID:              "124914767709",
						ContractCode:    "BTC-USDT",
						LiquidationTime: types.Time(time.UnixMilli(1795401717496)),
						Side:            "buy",
						PositionSide:    "long",
						Volume:          types.Number(1050),
						Amount:          types.Number(1050),
						BankruptPrice:   types.Number(60419.9),
						TradeTurnover:   types.Number(63440.895),
					},
				}
				assert.Equalf(t, exp, result, "GetV5LiquidationOrders should decode the %s's liquidation orders", tc.name)
				return
			}
			for i := range result {
				assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5LiquidationOrders should return the requested %s's orders", tc.name)
			}
		})
	}
}

func TestGetV5MarketRiskLimit(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5MarketRiskLimit(t.Context(), currency.EMPTYPAIR, "cross", 1)
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "GetV5MarketRiskLimit must require a contract code")
	})
	t.Run("one tier", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5MarketRiskLimit(t.Context(), btcusdtPair, "cross", 1)
		require.NoError(t, err, "GetV5MarketRiskLimit must not error")
		if mockTests {
			exp := []V5MarketRiskLimitResponse{
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  1,
					MaximumLeverage:       types.Number(200),
					MaintenanceMarginRate: types.Number(0.0028),
					MaximumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  2,
					MaximumLeverage:       types.Number(175),
					MaintenanceMarginRate: types.Number(0.003),
					MaximumVolume:         types.Number(450000),
					MinimumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  3,
					MaximumLeverage:       types.Number(150),
					MaintenanceMarginRate: types.Number(0.0035),
					MaximumVolume:         types.Number(500000),
					MinimumVolume:         types.Number(450000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  4,
					MaximumLeverage:       types.Number(125),
					MaintenanceMarginRate: types.Number(0.004),
					MaximumVolume:         types.Number(600000),
					MinimumVolume:         types.Number(500000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  5,
					MaximumLeverage:       types.Number(100),
					MaintenanceMarginRate: types.Number(0.0055),
					MaximumVolume:         types.Number(3600000),
					MinimumVolume:         types.Number(600000),
					VolumeUnit:            "usdt",
				},
			}
			assert.Equal(t, exp, result, "GetV5MarketRiskLimit should decode the contract's first tier")
			return
		}
		require.NotEmpty(t, result, "GetV5MarketRiskLimit must return a tier")
		assert.Equal(t, uint64(1), result[0].Tier, "GetV5MarketRiskLimit should return the requested tier")
	})
	t.Run("every tier", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5MarketRiskLimit(t.Context(), btcusdtPair, "", 0)
		require.NoError(t, err, "GetV5MarketRiskLimit must not error")
		if mockTests {
			exp := []V5MarketRiskLimitResponse{
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  1,
					MaximumLeverage:       types.Number(200),
					MaintenanceMarginRate: types.Number(0.0028),
					MaximumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  2,
					MaximumLeverage:       types.Number(175),
					MaintenanceMarginRate: types.Number(0.003),
					MaximumVolume:         types.Number(450000),
					MinimumVolume:         types.Number(400000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  3,
					MaximumLeverage:       types.Number(150),
					MaintenanceMarginRate: types.Number(0.0035),
					MaximumVolume:         types.Number(500000),
					MinimumVolume:         types.Number(450000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  4,
					MaximumLeverage:       types.Number(125),
					MaintenanceMarginRate: types.Number(0.004),
					MaximumVolume:         types.Number(600000),
					MinimumVolume:         types.Number(500000),
					VolumeUnit:            "usdt",
				},
				{
					ContractCode:          "BTC-USDT",
					MarginMode:            "cross",
					Tier:                  5,
					MaximumLeverage:       types.Number(100),
					MaintenanceMarginRate: types.Number(0.0055),
					MaximumVolume:         types.Number(3600000),
					MinimumVolume:         types.Number(600000),
					VolumeUnit:            "usdt",
				},
			}
			assert.Equal(t, exp, result, "GetV5MarketRiskLimit should decode the contract's tiers")
			return
		}
		assert.Greater(t, len(result), 1, "GetV5MarketRiskLimit should return every tier")
	})
}

func TestGetV5SettlementHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5SettlementHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5SettlementHistoryRequest{Limit: 10}, err: currency.ErrCurrencyPairEmpty},
		{name: "limit above the maximum", req: &V5SettlementHistoryRequest{ContractCode: btcusdtPair, Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5SettlementHistoryRequest{ContractCode: btcusdtPair, StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5SettlementHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5SettlementHistory must reject an invalid request")
		})
	}
	t.Run("contract", func(t *testing.T) {
		t.Parallel()
		result, err := e.GetV5SettlementHistory(t.Context(), &V5SettlementHistoryRequest{ContractCode: btcusdtPair, Limit: 10})
		require.NoError(t, err, "GetV5SettlementHistory must not error")
		if mockTests {
			exp := []V5SettlementHistoryResponse{
				{
					ID:              "15956",
					ContractCode:    "BTC-USDT",
					SettlementTime:  types.Time(time.Unix(1795392000, 0)),
					SettlementPrice: types.Number(61252.2),
				},
				{
					ID:              "15954",
					ContractCode:    "BTC-USDT",
					SettlementTime:  types.Time(time.Unix(1795363200, 0)),
					SettlementPrice: types.Number(60866.9),
				},
				{
					ID:              "15952",
					ContractCode:    "BTC-USDT",
					SettlementTime:  types.Time(time.Unix(1795334400, 0)),
					SettlementPrice: types.Number(59146.2),
				},
				{
					ID:              "15950",
					ContractCode:    "BTC-USDT",
					SettlementTime:  types.Time(time.Unix(1795305600, 0)),
					SettlementPrice: types.Number(60178.9),
				},
				{
					ID:              "15947",
					ContractCode:    "BTC-USDT",
					SettlementTime:  types.Time(time.Unix(1795276800, 0)),
					SettlementPrice: types.Number(59897.9),
				},
			}
			assert.Equal(t, exp, result, "GetV5SettlementHistory should decode the contract's settlements")
			return
		}
		require.NotEmpty(t, result, "GetV5SettlementHistory must return a settlement")
		assert.Positive(t, result[0].SettlementPrice.Float64(), "GetV5SettlementHistory should return a settlement price")
	})
}

func TestV5HistoryParams(t *testing.T) {
	t.Parallel()
	t.Run("every parameter", func(t *testing.T) {
		t.Parallel()
		params, err := v5HistoryParams(time.UnixMilli(1700000000000), time.UnixMilli(1700000060000), "15956", v5HistoryLimit, "next")
		require.NoError(t, err, "v5HistoryParams must not error")
		exp := "direct=next&end_time=1700000060000&from=15956&limit=100&start_time=1700000000000"
		assert.Equal(t, exp, params.Encode(), "v5HistoryParams should send every parameter set")
	})
	t.Run("no parameters", func(t *testing.T) {
		t.Parallel()
		params, err := v5HistoryParams(time.Time{}, time.Time{}, "", 0, "")
		require.NoError(t, err, "v5HistoryParams must not error")
		assert.Empty(t, params, "v5HistoryParams should send no parameters unset")
	})
	t.Run("equal window bounds", func(t *testing.T) {
		t.Parallel()
		_, err := v5HistoryParams(time.UnixMilli(1), time.UnixMilli(1), "", 0, "")
		assert.NoError(t, err, "v5HistoryParams should accept a window starting and ending together")
	})
	t.Run("limit above the maximum", func(t *testing.T) {
		t.Parallel()
		_, err := v5HistoryParams(time.Time{}, time.Time{}, "", v5HistoryLimit+1, "")
		assert.ErrorIs(t, err, errLimitAboveMaximum, "v5HistoryParams should reject a limit above the maximum")
	})
	t.Run("start after end", func(t *testing.T) {
		t.Parallel()
		_, err := v5HistoryParams(time.UnixMilli(2), time.UnixMilli(1), "", 0, "")
		assert.ErrorIs(t, err, common.ErrStartAfterEnd, "v5HistoryParams should reject a window starting after it ends")
	})
}

func TestFormatV5ContractCode(t *testing.T) {
	t.Parallel()
	_, err := e.formatV5ContractCode(currency.EMPTYPAIR)
	require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "formatV5ContractCode must reject an empty contract code")
	code, err := e.formatV5ContractCode(currency.NewBTCUSDT())
	require.NoError(t, err, "formatV5ContractCode must not error")
	assert.Equal(t, "BTC-USDT", code, "formatV5ContractCode should format the contract code as HTX expects")
}

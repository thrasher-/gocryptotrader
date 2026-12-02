package htx

import (
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5OpenInterestResponse holds a USDT-margined contract's current open interest
type V5OpenInterestResponse struct {
	ContractCode  string       `json:"contract_code"`
	Amount        types.Number `json:"amount"`
	Volume        types.Number `json:"volume"`
	Value         types.Number `json:"value"`
	TradeAmount   types.Number `json:"trade_amount"`
	TradeVolume   types.Number `json:"trade_volume"`
	TradeTurnover types.Number `json:"trade_turnover"`
}

// V5AssetsDeductionCurrenciesResponse holds the currencies fees can be deducted in
type V5AssetsDeductionCurrenciesResponse struct {
	Currency []currency.Code `json:"currency"`
}

// V5MultiAssetsMarginCurrenciesResponse holds the currencies accepted as collateral in multi-assets margin mode
type V5MultiAssetsMarginCurrenciesResponse struct {
	MultiAssets []currency.Code `json:"multi_assets"`
}

// V5EliteRatioResponse holds one sample of elite traders' long/short ratio
type V5EliteRatioResponse struct {
	Timestamp    types.Time   `json:"ts"`
	ContractCode string       `json:"contract_code"`
	BuyRatio     types.Number `json:"buy_ratio"`
	SellRatio    types.Number `json:"sell_ratio"`
}

// V5EstimatedSettlementPriceResponse holds a contract's estimated settlement price
type V5EstimatedSettlementPriceResponse struct {
	ContractCode             string       `json:"contract_code"`
	SettlementType           string       `json:"settlement_type"`
	EstimatedSettlementPrice types.Number `json:"estimated_settlement_price"`
}

// V5FundingRatesRequest holds the contracts to get the current funding rates of
type V5FundingRatesRequest struct {
	ContractCodes currency.Pairs
}

// V5FundingRateResponse holds a contract's current funding rate and the time of the next one
type V5FundingRateResponse struct {
	ContractCode       string       `json:"contract_code"`
	FundingRate        types.Number `json:"funding_rate"`
	FundingTime        types.Time   `json:"funding_time"`
	NextFundingTime    types.Time   `json:"next_funding_time"`
	MinimumFundingRate types.Number `json:"min_funding_rate"`
	MaximumFundingRate types.Number `json:"max_funding_rate"`
}

// V5FundingRateHistoryRequest holds the filters for a contract's past funding rates
type V5FundingRateHistoryRequest struct {
	ContractCode currency.Pair
	StartTime    time.Time
	EndTime      time.Time
	From         string
	Limit        uint64
	Direction    string
}

// V5FundingRateHistoryResponse holds one of a contract's past funding rates
type V5FundingRateHistoryResponse struct {
	ID             string       `json:"id"`
	ContractCode   string       `json:"contract_code"`
	FundingRate    types.Number `json:"funding_rate"`
	FundingTime    types.Time   `json:"funding_time"`
	FundingFeeType string       `json:"funding_fee_type"`
}

// V5PriceLimitResponse holds the highest buy and lowest sell prices allowed for a contract
type V5PriceLimitResponse struct {
	ContractCode string       `json:"contract_code"`
	HighLimit    types.Number `json:"high_limit"`
	LowLimit     types.Number `json:"low_limit"`
}

// V5LiquidationOrdersRequest holds the filters for liquidation orders; ContractCode or Pair must be set
type V5LiquidationOrdersRequest struct {
	ContractCode currency.Pair
	Pair         currency.Pair
	StartTime    time.Time
	EndTime      time.Time
	Direction    string
	From         string
	Limit        uint64
}

// V5LiquidationOrderResponse holds a liquidation order
type V5LiquidationOrderResponse struct {
	ID              string       `json:"id"`
	ContractCode    string       `json:"contract_code"`
	LiquidationTime types.Time   `json:"liquidation_time"`
	Side            string       `json:"side"`
	PositionSide    string       `json:"position_side"`
	Volume          types.Number `json:"volume"`
	Amount          types.Number `json:"amount"`
	BankruptPrice   types.Number `json:"bankrupt_price"`
	TradeTurnover   types.Number `json:"trade_turnover"`
}

// V5MarketRiskLimitResponse holds one of a contract's risk limit tiers
type V5MarketRiskLimitResponse struct {
	ContractCode          string       `json:"contract_code"`
	MarginMode            string       `json:"margin_mode"`
	Tier                  uint64       `json:"tier"`
	MaximumLeverage       types.Number `json:"max_lever"`
	MaintenanceMarginRate types.Number `json:"maintenance_margin_rate"`
	MaximumVolume         types.Number `json:"max_volume"`
	MinimumVolume         types.Number `json:"min_volume"`
	VolumeUnit            string       `json:"volume_unit"`
}

// V5SettlementHistoryRequest holds the filters for a contract's past settlements
type V5SettlementHistoryRequest struct {
	ContractCode currency.Pair
	StartTime    time.Time
	EndTime      time.Time
	Direction    string
	From         string
	Limit        uint64
}

// V5SettlementHistoryResponse holds one of a contract's past settlements
type V5SettlementHistoryResponse struct {
	ID              string       `json:"id"`
	ContractCode    string       `json:"contract_code"`
	SettlementTime  types.Time   `json:"settlement_time"`
	ClawbackRatio   types.Number `json:"clawback_ratio"`
	SettlementPrice types.Number `json:"settlement_price"`
}

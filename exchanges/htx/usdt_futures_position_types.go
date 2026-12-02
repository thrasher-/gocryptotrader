package htx

import (
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5OpenPositionResponse holds a USDT-margined position
type V5OpenPositionResponse struct {
	ContractCode     string       `json:"contract_code"`
	PositionSide     string       `json:"position_side"`
	Direction        string       `json:"direction"`
	OpenAveragePrice types.Number `json:"open_avg_price"`
	MarginMode       string       `json:"margin_mode"`
	Volume           types.Number `json:"volume"`
	Available        types.Number `json:"available"`
	LeverageRate     uint64       `json:"lever_rate"`
	// ADLRiskPercent ranks the position's auto-deleveraging risk from 1, the lowest, to 5
	ADLRiskPercent    uint64        `json:"adl_risk_percent"`
	LiquidationPrice  types.Number  `json:"liquidation_price"`
	InitialMargin     types.Number  `json:"initial_margin"`
	MaintenanceMargin types.Number  `json:"maintenance_margin"`
	Margin            types.Number  `json:"margin"`
	ProfitUnreal      types.Number  `json:"profit_unreal"`
	ProfitRate        types.Number  `json:"profit_rate"`
	MarginRate        types.Number  `json:"margin_rate"`
	MarginCurrency    currency.Code `json:"margin_currency"`
	LastPrice         types.Number  `json:"last_price"`
	MarkPrice         types.Number  `json:"mark_price"`
	ContractType      string        `json:"contract_type"`
	CreatedTime       types.Time    `json:"created_time"`
	UpdatedTime       types.Time    `json:"updated_time"`
}

// V5LeverageResponse holds a contract's leverage and the leverage it can be set to
type V5LeverageResponse struct {
	ContractCode      string   `json:"contract_code"`
	ContractType      string   `json:"contract_type"`
	MarginMode        string   `json:"margin_mode"`
	PositionSide      string   `json:"position_side"`
	LeverageRate      uint64   `json:"lever_rate"`
	AvailableLeverage []uint64 `json:"available_lever"`
}

// V5SetLeverageRequest holds a contract's leverage to set; PositionSide is required for isolated margin on a two-way
// account and ignored for cross margin, whose long and short leverage HTX keeps equal
type V5SetLeverageRequest struct {
	ContractCode string       `json:"contract_code"`
	MarginMode   string       `json:"margin_mode"`
	PositionSide string       `json:"position_side,omitempty"`
	LeverageRate types.Number `json:"lever_rate"`
}

// V5SetLeverageResponse holds a contract's leverage after a change
type V5SetLeverageResponse struct {
	ContractCode string       `json:"contract_code"`
	MarginMode   string       `json:"margin_mode"`
	PositionSide string       `json:"position_side"`
	LeverageRate types.Number `json:"lever_rate"`
}

// V5PositionModeResponse holds the account's position mode: single_side for one-way positions or dual_side for
// separately held long and short positions
type V5PositionModeResponse struct {
	PositionMode string `json:"position_mode"`
}

// V5SetPositionModeRequest holds an account position mode to set
type V5SetPositionModeRequest struct {
	PositionMode string `json:"position_mode"`
}

// V5PositionRiskLimitResponse holds the risk limit of a position's current tier
type V5PositionRiskLimitResponse struct {
	ContractCode          string       `json:"contract_code"`
	ContractType          string       `json:"contract_type"`
	MarginMode            string       `json:"margin_mode"`
	PositionSide          string       `json:"position_side"`
	MaximumLeverage       types.Number `json:"max_lever"`
	MaintenanceMarginRate types.Number `json:"maintenance_margin_rate"`
	MaximumVolume         types.Number `json:"max_volume"`
	MinimumVolume         types.Number `json:"min_volume"`
	VolumeUnit            string       `json:"volume_unit"`
}

// V5PositionRiskLimitTierResponse holds one of a contract's position risk limit tiers
type V5PositionRiskLimitTierResponse struct {
	ContractCode          string       `json:"contract_code"`
	MarginMode            string       `json:"margin_mode"`
	Tier                  uint64       `json:"tier"`
	MaximumLeverage       types.Number `json:"max_lever"`
	MaintenanceMarginRate types.Number `json:"maintenance_margin_rate"`
	MaximumVolume         types.Number `json:"max_volume"`
	MinimumVolume         types.Number `json:"min_volume"`
	VolumeUnit            string       `json:"volume_unit"`
}

// V5AdjustPositionMarginRequest holds a change to an isolated position's margin: Type add or reduce, and Amount in USDT
type V5AdjustPositionMarginRequest struct {
	ContractCode string       `json:"contract_code"`
	PositionSide string       `json:"position_side"`
	Type         string       `json:"type"`
	Amount       types.Number `json:"amount"`
}

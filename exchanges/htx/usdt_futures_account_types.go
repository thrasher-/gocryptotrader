package htx

import (
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5AccountBalanceResponse holds a USDT-margined account's balance; the account-wide figures, in USD, apply to
// multi-assets collateral mode
type V5AccountBalanceResponse struct {
	State                 string              `json:"state"`
	Equity                types.Number        `json:"equity"`
	InitialMargin         types.Number        `json:"initial_margin"`
	MaintenanceMargin     types.Number        `json:"maintenance_margin"`
	MaintenanceMarginRate types.Number        `json:"maintenance_margin_rate"`
	ProfitUnreal          types.Number        `json:"profit_unreal"`
	AvailableMargin       types.Number        `json:"available_margin"`
	VoucherValue          types.Number        `json:"voucher_value"`
	CreatedTime           types.Time          `json:"created_time"`
	UpdatedTime           types.Time          `json:"updated_time"`
	Details               []V5CurrencyBalance `json:"details"`
	Version               uint64              `json:"version"`
}

// V5CurrencyBalance holds an account's balance of one collateral currency; Available is the cross margin balance, which
// with ProfitUnreal makes Equity
type V5CurrencyBalance struct {
	Currency              currency.Code `json:"currency"`
	Equity                types.Number  `json:"equity"`
	IsolatedEquity        types.Number  `json:"isolated_equity"`
	Available             types.Number  `json:"available"`
	IsolatedAvailable     types.Number  `json:"isolated_available"`
	WithdrawAvailable     types.Number  `json:"withdraw_available"`
	ProfitUnreal          types.Number  `json:"profit_unreal"`
	IsolatedProfitUnreal  types.Number  `json:"isolated_profit_unreal"`
	InitialMargin         types.Number  `json:"initial_margin"`
	MaintenanceMargin     types.Number  `json:"maintenance_margin"`
	MaintenanceMarginRate types.Number  `json:"maintenance_margin_rate"`
	InitialMarginRate     types.Number  `json:"initial_margin_rate"`
	Voucher               types.Number  `json:"voucher"`
	VoucherValue          types.Number  `json:"voucher_value"`
	AvailableMargin       types.Number  `json:"available_margin"`
	CrossOrderFrozen      types.Number  `json:"cross_order_frozen"`
	IsolatedOrderFrozen   types.Number  `json:"isolated_order_frozen"`
	CreatedTime           types.Time    `json:"created_time"`
	UpdatedTime           types.Time    `json:"updated_time"`
}

// V5SetAssetModeRequest holds an account asset mode to set
type V5SetAssetModeRequest struct {
	AssetMode uint64 `json:"asset_mode"`
}

// V5AssetModeResponse holds an account's asset mode: 0 single-asset collateral (old), 1 multi-assets collateral or 2
// single-asset collateral (new)
type V5AssetModeResponse struct {
	AssetMode uint64 `json:"asset_mode"`
}

// UnmarshalJSON decodes an asset mode, refusing a reply without asset_mode, which would otherwise read as mode 0
func (r *V5AssetModeResponse) UnmarshalJSON(data []byte) error {
	var reply v5AssetModeReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return err
	}
	if reply.AssetMode == nil {
		return errAssetModeUnconfirmed
	}
	r.AssetMode = *reply.AssetMode
	return nil
}

// v5AssetModeReply tells a reply without asset_mode from one carrying mode 0
type v5AssetModeReply struct {
	AssetMode *uint64 `json:"asset_mode"`
}

// V5AccountBillsRequest holds the filters for an account's financial records
type V5AccountBillsRequest struct {
	ContractCode currency.Pair
	MarginMode   string
	// Type is one or more comma-separated record types, such as 3 for closing a long position
	Type      string
	StartTime time.Time
	EndTime   time.Time
	From      uint64
	Limit     uint64
	Direction string
}

// V5AccountBillResponse holds one of an account's financial records
type V5AccountBillResponse struct {
	ID           string        `json:"id"`
	Type         string        `json:"type"`
	ContractCode string        `json:"contract_code"`
	MarginMode   string        `json:"margin_mode"`
	Currency     currency.Code `json:"currency"`
	Amount       types.Number  `json:"amount"`
	CreatedTime  types.Time    `json:"created_time"`
}

// V5SetFeeDeductionCurrencyRequest holds a fee deduction setting; FeeOption 1 deducts fees in DeductionCurrency and 0
// does not
type V5SetFeeDeductionCurrencyRequest struct {
	FeeOption         uint64        `json:"fee_option"`
	DeductionCurrency currency.Code `json:"deduction_currency"`
}

// V5FeeDeductionCurrencyResponse holds an account's fee deduction setting; DeductionCurrency is empty when FeeOption is 0
type V5FeeDeductionCurrencyResponse struct {
	FeeOption         uint64        `json:"fee_option"`
	DeductionCurrency currency.Code `json:"deduction_currency"`
}

// V5UniversalTransferRequest holds a transfer between account types. FromAssetType and ToAssetType name the pair of an
// isolated margin account, such as ETH-USDT, or the currency of a unified USDT-margined account
type V5UniversalTransferRequest struct {
	// Amount is a whole number, which HTX takes as a signed 64-bit integer
	Amount          uint64        `json:"amount"`
	Currency        currency.Code `json:"currency"`
	FromAccountType string        `json:"from_account_type"`
	ToAccountType   string        `json:"to_account_type"`
	FromAssetType   string        `json:"from_asset_type,omitempty"`
	ToAssetType     string        `json:"to_asset_type,omitempty"`
}

// V5UniversalTransferResponse holds an accepted transfer's ID
type V5UniversalTransferResponse struct {
	TransferID uint64 `json:"transfer_id"`
}

// V5UniversalTransferRecordsRequest holds the filters for transfer records
type V5UniversalTransferRecordsRequest struct {
	TransferID uint64
	Currency   currency.Code
	Status     string
	StartTime  time.Time
	EndTime    time.Time
	From       uint64
	Limit      uint64
	Direction  string
}

// V5UniversalTransferRecordResponse holds a transfer record
type V5UniversalTransferRecordResponse struct {
	ID              uint64              `json:"id"`
	TransferID      types.PreciseNumber `json:"transfer_id"`
	Amount          types.Number        `json:"amount"`
	Currency        currency.Code       `json:"currency"`
	Status          string              `json:"status"`
	FromAccountType string              `json:"from_account_type"`
	ToAccountType   string              `json:"to_account_type"`
	FromAssetType   string              `json:"from_asset_type"`
	ToAssetType     string              `json:"to_asset_type"`
	TransferTime    types.Time          `json:"transfer_time"`
}

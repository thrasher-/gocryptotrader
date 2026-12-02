package htx

import (
	"fmt"
	"slices"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5OrderRequest holds a USDT-margined order; PositionSide is required on a two-way account, and the take profit and
// stop loss fields attach those orders to it
type V5OrderRequest struct {
	ContractCode               string        `json:"contract_code"`
	MarginMode                 string        `json:"margin_mode"`
	PositionSide               string        `json:"position_side,omitempty"`
	Side                       string        `json:"side"`
	Type                       string        `json:"type"`
	PriceMatch                 string        `json:"price_match,omitempty"`
	ClientOrderID              string        `json:"client_order_id,omitempty"`
	Price                      types.Number  `json:"price,omitempty"`
	Volume                     types.Number  `json:"volume"`
	ReduceOnly                 uint64        `json:"reduce_only,omitempty"`
	TimeInForce                string        `json:"time_in_force,omitempty"`
	TakeProfitTriggerPrice     types.Number  `json:"tp_trigger_price,omitempty"`
	TakeProfitOrderPrice       types.Number  `json:"tp_order_price,omitempty"`
	TakeProfitType             string        `json:"tp_type,omitempty"`
	TakeProfitTriggerPriceType string        `json:"tp_trigger_price_type,omitempty"`
	StopLossTriggerPrice       types.Number  `json:"sl_trigger_price,omitempty"`
	StopLossOrderPrice         types.Number  `json:"sl_order_price,omitempty"`
	StopLossType               string        `json:"sl_type,omitempty"`
	StopLossTriggerPriceType   string        `json:"sl_trigger_price_type,omitempty"`
	PriceProtect               types.Boolean `json:"price_protect,omitempty"`
	SelfMatchPrevent           string        `json:"self_match_prevent,omitempty"`
}

// Validate checks that an order sets the contract, margin mode, side, type and volume HTX requires
func (r *V5OrderRequest) Validate() error {
	if r == nil {
		return common.ErrNilPointer
	}
	if r.ContractCode == "" {
		return currency.ErrCurrencyPairEmpty
	}
	if r.MarginMode == "" {
		return errMarginModeUnset
	}
	if r.Side == "" {
		return order.ErrSideIsInvalid
	}
	if r.Type == "" {
		return fmt.Errorf("%w: order type must be set", errInvalidOrderType)
	}
	if r.Volume <= 0 {
		return order.ErrAmountIsInvalid
	}
	return nil
}

// V5OrderAcknowledgementResponse holds HTX's acknowledgement of an order placed, cancelled or closing a position; Code
// and Message report each order of a batch
type V5OrderAcknowledgementResponse struct {
	Code          uint64 `json:"code"`
	Message       string `json:"message"`
	OrderID       string `json:"order_id"`
	ClientOrderID string `json:"client_order_id"`
}

// UnmarshalJSON preserves order identifiers regardless of whether HTX emits them as strings or bare numbers.
func (v *V5OrderAcknowledgementResponse) UnmarshalJSON(data []byte) error {
	var raw V5OrderAcknowledgementPayload
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	v.Code = raw.Code
	v.Message = raw.Message
	v.OrderID = string(raw.OrderID)
	v.ClientOrderID = string(raw.ClientOrderID)
	return nil
}

// V5OrderAcknowledgementPayload preserves numeric and string order identifiers before decoding.
type V5OrderAcknowledgementPayload struct {
	Code          uint64            `json:"code"`
	Message       string            `json:"message"`
	OrderID       v5OrderIdentifier `json:"order_id"`
	ClientOrderID v5OrderIdentifier `json:"client_order_id"`
}

// V5CancelOrderRequest identifies an order to cancel by OrderID or ClientOrderID; HTX uses OrderID when both are set
type V5CancelOrderRequest struct {
	ContractCode  string `json:"contract_code"`
	OrderID       string `json:"order_id,omitempty"`
	ClientOrderID string `json:"client_order_id,omitempty"`
}

// V5CancelBatchOrdersRequest identifies up to 10 orders of a contract to cancel, by one kind of identifier
type V5CancelBatchOrdersRequest struct {
	ContractCode   string   `json:"contract_code"`
	OrderIDs       []string `json:"order_id,omitempty"`
	ClientOrderIDs []string `json:"client_order_id,omitempty"`
}

// Validate checks that one cancellation request contains one identifier kind within HTX's ten-order limit.
func (r *V5CancelBatchOrdersRequest) Validate() error {
	if r == nil {
		return common.ErrNilPointer
	}
	if r.ContractCode == "" {
		return currency.ErrCurrencyPairEmpty
	}
	if len(r.OrderIDs) != 0 && len(r.ClientOrderIDs) != 0 {
		return errMixedOrderIdentifiers
	}
	if len(r.OrderIDs)+len(r.ClientOrderIDs) == 0 {
		return order.ErrOrderIDNotSet
	}
	if len(r.OrderIDs)+len(r.ClientOrderIDs) > 10 {
		return fmt.Errorf("%w: maximum 10 orders", errCancelOrderLimitExceeded)
	}
	if slices.Contains(r.OrderIDs, "") || slices.Contains(r.ClientOrderIDs, "") {
		return order.ErrOrderIDNotSet
	}
	return nil
}

// V5CancelAllOrdersRequest holds the optional filters for the orders to cancel
type V5CancelAllOrdersRequest struct {
	ContractCode string `json:"contract_code,omitempty"`
	Side         string `json:"side,omitempty"`
	PositionSide string `json:"position_side,omitempty"`
}

// V5ClosePositionRequest identifies a position to close at market
type V5ClosePositionRequest struct {
	ContractCode  string `json:"contract_code"`
	MarginMode    string `json:"margin_mode"`
	PositionSide  string `json:"position_side"`
	ClientOrderID string `json:"client_order_id,omitempty"`
}

// V5OpenOrdersRequest holds the optional filters for open orders
type V5OpenOrdersRequest struct {
	ContractCode  currency.Pair
	MarginMode    string
	OrderID       string
	ClientOrderID string
	From          uint64
	Limit         uint64
	Direction     string
}

// V5OrderDetailsRequest holds the filters for a contract's executions of the last three days
type V5OrderDetailsRequest struct {
	ContractCode currency.Pair
	OrderID      string
	StartTime    time.Time
	EndTime      time.Time
	From         uint64
	Limit        uint64
	Direction    string
}

// V5OrderDetailResponse holds an execution
type V5OrderDetailResponse struct {
	ID            string `json:"id"`
	ContractCode  string `json:"contract_code"`
	OrderID       string `json:"order_id"`
	TradeID       string `json:"trade_id"`
	ClientOrderID string `json:"client_order_id"`
	Side          string `json:"side"`
	PositionSide  string `json:"position_side"`
	// OrderType is how the execution came about: 1 trade, 3 liquidation, 4 delivery or 22 auto-deleveraging
	OrderType      string        `json:"order_type"`
	MarginMode     string        `json:"margin_mode"`
	Type           string        `json:"type"`
	Role           string        `json:"role"`
	TradePrice     types.Number  `json:"trade_price"`
	TradeVolume    types.Number  `json:"trade_volume"`
	TradeTurnover  types.Number  `json:"trade_turnover"`
	CreatedTime    types.Time    `json:"created_time"`
	UpdatedTime    types.Time    `json:"updated_time"`
	OrderSource    string        `json:"order_source"`
	FeeCurrency    currency.Code `json:"fee_currency"`
	TradeFee       types.Number  `json:"trade_fee"`
	DeductionPrice types.Number  `json:"deduction_price"`
	Profit         types.Number  `json:"profit"`
	ContractType   string        `json:"contract_type"`
}

// V5OrderHistoryRequest holds the filters for a contract's past orders; ContractCode and MarginMode are required
type V5OrderHistoryRequest struct {
	ContractCode currency.Pair
	MarginMode   string
	// States is one or more comma-separated states: filled, partially_canceled or canceled
	States      string
	Type        string
	PriceMatch  string
	TimeInForce string
	StartTime   time.Time
	EndTime     time.Time
	From        uint64
	Limit       uint64
	Direction   string
}

// V5OrderInfoRequest identifies an order by OrderID or ClientOrderID; HTX uses OrderID when both are set, and looks in
// cross margin when MarginMode is empty
type V5OrderInfoRequest struct {
	ContractCode  currency.Pair
	MarginMode    string
	OrderID       string
	ClientOrderID string
}

// V5OrderResponse holds a USDT-margined order
type V5OrderResponse struct {
	ID                         string       `json:"id"`
	ContractCode               string       `json:"contract_code"`
	Side                       string       `json:"side"`
	PositionSide               string       `json:"position_side"`
	Type                       string       `json:"type"`
	PriceMatch                 string       `json:"price_match"`
	OrderID                    string       `json:"order_id"`
	ClientOrderID              string       `json:"client_order_id"`
	MarginMode                 string       `json:"margin_mode"`
	Price                      types.Number `json:"price"`
	Volume                     types.Number `json:"volume"`
	LeverageRate               types.Number `json:"lever_rate"`
	State                      V5OrderState `json:"state"`
	OrderSource                string       `json:"order_source"`
	ReduceOnly                 V5Boolean    `json:"reduce_only"`
	TimeInForce                string       `json:"time_in_force"`
	TakeProfitTriggerPrice     types.Number `json:"tp_trigger_price"`
	TakeProfitOrderPrice       types.Number `json:"tp_order_price"`
	TakeProfitType             string       `json:"tp_type"`
	TakeProfitTriggerPriceType string       `json:"tp_trigger_price_type"`
	StopLossTriggerPrice       types.Number `json:"sl_trigger_price"`
	StopLossOrderPrice         types.Number `json:"sl_order_price"`
	StopLossType               string       `json:"sl_type"`
	StopLossTriggerPriceType   string       `json:"sl_trigger_price_type"`
	TradeAveragePrice          types.Number `json:"trade_avg_price"`
	TradeVolume                types.Number `json:"trade_volume"`
	CancelVolume               types.Number `json:"cancel_volume"`
	TradeTurnover              types.Number `json:"trade_turnover"`
	FeeCurrency                string       `json:"fee_currency"` // HTX may send a comma-separated list of fee currencies.
	Fee                        types.Number `json:"fee"`
	PriceProtect               V5Boolean    `json:"price_protect"`
	Profit                     types.Number `json:"profit"`
	RealisedProfit             types.Number `json:"real_profit"`
	ContractType               string       `json:"contract_type"`
	CreatedTime                types.Time   `json:"created_time"`
	UpdatedTime                types.Time   `json:"updated_time"`
	CancelReason               string       `json:"cancel_reason"`
	SelfMatchPrevent           string       `json:"self_match_prevent"`
}

// V5CancelAfterRequest holds the dead man's switch setting HTX takes: OnOff 1 or 0, and TimeOut in milliseconds
type V5CancelAfterRequest struct {
	OnOff   string       `json:"on_off"`
	TimeOut types.Number `json:"time_out,omitempty"`
}

// V5CancelAfterResponse holds HTX's time and the time the dead man's switch cancels every open order unless set again
type V5CancelAfterResponse struct {
	CurrentTime types.Time `json:"current_time"`
	TriggerTime types.Time `json:"trigger_time"`
}

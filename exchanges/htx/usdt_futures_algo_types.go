package htx

import (
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5AlgoOrderRequest holds a strategy order: Type tp, sl or tpsl sets the take profit and stop loss fields, trigger the
// trigger fields, and trailing_stop ActivePrice, OrderPriceType, CallbackRate and ReduceOnly
type V5AlgoOrderRequest struct {
	ContractCode               string       `json:"contract_code"`
	Type                       string       `json:"type"`
	PositionSide               string       `json:"position_side,omitempty"`
	Side                       string       `json:"side"`
	AlgoClientOrderID          string       `json:"algo_client_order_id,omitempty"`
	MarginMode                 string       `json:"margin_mode"`
	Volume                     types.Number `json:"volume,omitempty"`
	TakeProfitTriggerPrice     types.Number `json:"tp_trigger_price,omitempty"`
	TakeProfitOrderPrice       types.Number `json:"tp_order_price,omitempty"`
	TakeProfitType             string       `json:"tp_type,omitempty"`
	TakeProfitTriggerPriceType string       `json:"tp_trigger_price_type,omitempty"`
	StopLossTriggerPrice       types.Number `json:"sl_trigger_price,omitempty"`
	StopLossOrderPrice         types.Number `json:"sl_order_price,omitempty"`
	StopLossType               string       `json:"sl_type,omitempty"`
	StopLossTriggerPriceType   string       `json:"sl_trigger_price_type,omitempty"`
	Price                      types.Number `json:"price,omitempty"`
	PriceMatch                 string       `json:"price_match,omitempty"`
	TriggerPrice               types.Number `json:"trigger_price,omitempty"`
	TriggerPriceType           string       `json:"trigger_price_type,omitempty"`
	// ActivePrice is the price that activates a trailing stop, which is active from placement without one
	ActivePrice    types.Number  `json:"active_price,omitempty"`
	OrderPriceType string        `json:"order_price_type,omitempty"`
	CallbackRate   types.Number  `json:"callback_rate,omitempty"`
	ReduceOnly     types.Boolean `json:"reduce_only,omitempty"`
}

// V5CancelAlgoOrderRequest identifies a strategy order to cancel by AlgoID or AlgoClientOrderID; HTX uses AlgoID when
// both are set
type V5CancelAlgoOrderRequest struct {
	ContractCode      string `json:"contract_code"`
	AlgoID            string `json:"algo_id,omitempty"`
	AlgoClientOrderID string `json:"algo_client_order_id,omitempty"`
}

// V5AlgoAcknowledgementResponse holds HTX's acknowledgement of a strategy order placed or cancelled
type V5AlgoAcknowledgementResponse struct {
	Code              uint64 `json:"code"`
	Message           string `json:"message"`
	AlgoID            string `json:"algo_id"`
	AlgoClientOrderID string `json:"algo_client_order_id"`
}

// V5OpenAlgoOrdersRequest holds the filters for open strategy orders; Type is required
type V5OpenAlgoOrdersRequest struct {
	ContractCode      currency.Pair
	AlgoID            string
	AlgoClientOrderID string
	Type              string
	From              uint64
	Limit             uint64
	Direction         string
}

// V5AlgoOrderHistoryRequest holds the filters for past strategy orders; Type is required
type V5AlgoOrderHistoryRequest struct {
	ContractCode currency.Pair
	MarginMode   string
	// States is one or more comma-separated states: effective, canceled or failed
	States    string
	Type      string
	StartTime time.Time
	EndTime   time.Time
	From      uint64
	Limit     uint64
	Direction string
}

// V5AlgoOrderResponse holds a strategy order
type V5AlgoOrderResponse struct {
	ID                         types.PreciseNumber `json:"id"`
	AlgoID                     string              `json:"algo_id"`
	AlgoClientOrderID          string              `json:"algo_client_order_id"`
	ContractCode               string              `json:"contract_code"`
	Volume                     types.Number        `json:"volume"`
	Type                       string              `json:"type"`
	State                      string              `json:"state"`
	PositionSide               string              `json:"position_side"`
	MarginMode                 string              `json:"margin_mode"`
	Side                       string              `json:"side"`
	TakeProfitTriggerPrice     types.Number        `json:"tp_trigger_price"`
	TakeProfitOrderPrice       types.Number        `json:"tp_order_price"`
	TakeProfitType             string              `json:"tp_type"`
	TakeProfitTriggerPriceType string              `json:"tp_trigger_price_type"`
	StopLossTriggerPrice       types.Number        `json:"sl_trigger_price"`
	StopLossOrderPrice         types.Number        `json:"sl_order_price"`
	StopLossType               string              `json:"sl_type"`
	StopLossTriggerPriceType   string              `json:"sl_trigger_price_type"`
	Price                      types.Number        `json:"price"`
	PriceMatch                 string              `json:"price_match"`
	TriggerPrice               types.Number        `json:"trigger_price"`
	TriggerPriceType           string              `json:"trigger_price_type"`
	// ActivePrice is the price that activates a trailing stop
	ActivePrice    types.Number `json:"active_price"`
	OrderPriceType string       `json:"order_price_type"`
	CallbackRate   types.Number `json:"callback_rate"`
	ReduceOnly     V5Boolean    `json:"reduce_only"`
	ActualVolume   types.Number `json:"actual_volume"`
	ActualPrice    types.Number `json:"actual_price"`
	ActualTime     types.Time   `json:"actual_time"`
	// RelationOrderID is the order a triggered strategy order placed, or -1 before it triggers
	RelationOrderID string     `json:"relation_order_id"`
	CreatedTime     types.Time `json:"created_time"`
	UpdatedTime     types.Time `json:"updated_time"`
	OrderSource     string     `json:"order_source"`
}

package htx

import (
	"bytes"
	"fmt"
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// V5Boolean accepts the empty-string false value returned by some V5 order endpoints.
type V5Boolean types.Boolean

// UnmarshalJSON decodes documented V5 boolean representations.
func (b *V5Boolean) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte(`""`)) {
		*b = false
		return nil
	}
	var value types.Boolean
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*b = V5Boolean(value)
	return nil
}

// Bool returns the underlying boolean value.
func (b V5Boolean) Bool() bool { return bool(b) }

// V5OrderState accepts both named and legacy numeric order states.
type V5OrderState string

// UnmarshalJSON decodes both V5 order-state representations.
func (s *V5OrderState) UnmarshalJSON(data []byte) error {
	if len(data) != 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*s = V5OrderState(value)
		return nil
	}
	var state uint64
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}

	var status order.Status
	switch state {
	case 1, 2:
		status = order.New
	case 3:
		status = order.Active
	case 4:
		status = order.PartiallyFilled
	case 5:
		status = order.PartiallyCancelled
	case 6:
		status = order.Filled
	case 7:
		status = order.Cancelled
	case 11:
		status = order.Cancelling
	default:
		return errInvalidOrderStatus
	}
	*s = V5OrderState(status.String())
	return nil
}

// v5OrderIdentifier preserves both numeric order IDs and client-supplied strings.
type v5OrderIdentifier string

// UnmarshalJSON preserves identifier precision without a floating-point conversion.
func (i *v5OrderIdentifier) UnmarshalJSON(payload []byte) error {
	payload = bytes.TrimSpace(payload)
	if bytes.Equal(payload, []byte("null")) {
		*i = ""
		return nil
	}
	if len(payload) > 0 && payload[0] == '"' {
		var value string
		if err := json.Unmarshal(payload, &value); err != nil {
			return fmt.Errorf("error decoding V5 order identifier: %w", err)
		}
		*i = v5OrderIdentifier(value)
		return nil
	}
	var value uint64
	if err := json.Unmarshal(payload, &value); err != nil {
		return fmt.Errorf("error decoding V5 order identifier: %w", err)
	}
	*i = v5OrderIdentifier(payload)
	return nil
}

// LinearSwapMarketsRequest holds the filters for USDT-margined contract information; every filter is optional
type LinearSwapMarketsRequest struct {
	ContractCode      currency.Pair
	SupportMarginMode string
	Pair              currency.Pair
	ContractType      string
	BusinessType      string
}

// LinearSwapMarketResponse holds a USDT-margined contract's information. HTX documents its adjust, price_estimated and
// open_type fields as unused, so they are left out
type LinearSwapMarketResponse struct {
	Symbol         string     `json:"symbol"`
	ContractCode   string     `json:"contract_code"`
	ContractSize   float64    `json:"contract_size"`
	PriceTick      float64    `json:"price_tick"`
	DeliveryDate   types.Time `json:"delivery_date"`
	DeliveryTime   types.Time `json:"delivery_time"`
	CreateDate     types.Time `json:"create_date"`
	ContractStatus uint64     `json:"contract_status"`
	SettlementDate types.Time `json:"settlement_date"`
	// SettlementPeriod is the hours between a perpetual contract's settlements
	SettlementPeriod  types.Number `json:"settlement_period"`
	SupportMarginMode string       `json:"support_margin_mode"`
	Labels            []string     `json:"labels"`
	TradFiLabels      []string     `json:"tradfi_labels"`
	EnableRPI         bool         `json:"enable_rpi"`
	BusinessType      string       `json:"business_type"`
	Pair              string       `json:"pair"`
	ContractType      string       `json:"contract_type"`
	TradePartition    string       `json:"trade_partition"`
}

// LinearSwapMarketDepthResponse holds a USDT-margined contract's order book; each level is a price and a number of
// contracts
type LinearSwapMarketDepthResponse struct {
	Asks      [][]float64 `json:"asks"`
	Bids      [][]float64 `json:"bids"`
	Channel   string      `json:"ch"`
	ID        uint64      `json:"id"`
	MRID      uint64      `json:"mrid"`
	Timestamp types.Time  `json:"ts"`
	Version   uint64      `json:"version"`
}

// LinearSwapMarketOverviewResponse holds a USDT-margined contract's market overview of the last 24 hours; Ask and Bid
// are the best price and its number of contracts
type LinearSwapMarketOverviewResponse struct {
	// ID is the time of the candle the overview belongs to
	ID            types.Time   `json:"id"`
	Amount        types.Number `json:"amount"`
	Ask           []float64    `json:"ask"`
	Bid           []float64    `json:"bid"`
	Open          types.Number `json:"open"`
	Close         types.Number `json:"close"`
	Count         uint64       `json:"count"`
	High          types.Number `json:"high"`
	Low           types.Number `json:"low"`
	Volume        types.Number `json:"vol"`
	TradeTurnover types.Number `json:"trade_turnover"`
	Timestamp     types.Time   `json:"ts"`
}

// LinearSwapKlineRequest holds the parameters for a USDT-margined contract's candles: Size, or StartTime with EndTime,
// selects them, and HTX ignores the window when both are set
type LinearSwapKlineRequest struct {
	ContractCode currency.Pair
	Period       string
	Size         uint64
	StartTime    time.Time
	EndTime      time.Time
}

// LinearSwapKlineResponse holds one of a USDT-margined contract's candles
type LinearSwapKlineResponse struct {
	// ID is the candle's open time
	ID            types.Time `json:"id"`
	Open          float64    `json:"open"`
	Close         float64    `json:"close"`
	High          float64    `json:"high"`
	Low           float64    `json:"low"`
	Amount        float64    `json:"amount"`
	Volume        float64    `json:"vol"`
	TradeTurnover float64    `json:"trade_turnover"`
	Count         uint64     `json:"count"`
}

// LinearSwapTradeBatchResponse holds the trades one match made in a USDT-margined contract
type LinearSwapTradeBatchResponse struct {
	ID        uint64            `json:"id"`
	Timestamp types.Time        `json:"ts"`
	Data      []LinearSwapTrade `json:"data"`
}

// LinearSwapTrade holds a trade in a USDT-margined contract; Amount counts contracts and Quantity the base currency
type LinearSwapTrade struct {
	ID            uint64     `json:"id"`
	Amount        float64    `json:"amount"`
	Quantity      float64    `json:"quantity"`
	TradeTurnover float64    `json:"trade_turnover"`
	Price         float64    `json:"price"`
	Direction     string     `json:"direction"`
	IsRPITrade    bool       `json:"is_rpi_trade"`
	Timestamp     types.Time `json:"ts"`
}

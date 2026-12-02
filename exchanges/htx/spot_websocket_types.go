package htx

import (
	"bytes"
	"fmt"

	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// WebsocketTradeID preserves large integer identifiers without floating-point conversion.
type WebsocketTradeID string

// UnmarshalJSON accepts the numeric and quoted identifier representations used by HTX feeds.
func (i *WebsocketTradeID) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return errInvalidTradeID
	}
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*i = WebsocketTradeID(value)
		return nil
	}
	for _, character := range data {
		if character < '0' || character > '9' {
			return fmt.Errorf("%w %q", errInvalidTradeID, data)
		}
	}
	*i = WebsocketTradeID(data)
	return nil
}

// WebsocketSubscriptionRequest subscribes to or unsubscribes from a market data topic; the private spot connection takes
// a WebsocketRequest and the notification connections a FuturesWebsocketSubscriptionRequest instead
type WebsocketSubscriptionRequest struct {
	ID          string `json:"id,omitempty"`
	Subscribe   string `json:"sub,omitempty"`
	Unsubscribe string `json:"unsub,omitempty"`
}

// WebsocketPongRequest answers a market data connection's heartbeat with its value
type WebsocketPongRequest struct {
	Pong int64 `json:"pong"` // Signed to echo the ping exactly as jsonparser.GetInt reads it.
}

// WebsocketDepthTick is a market depth snapshot; contract books also carry their channel, second, match ID and time
type WebsocketDepthTick struct {
	Bids      [][]any    `json:"bids"`
	Asks      [][]any    `json:"asks"`
	Channel   string     `json:"ch"`
	ID        uint64     `json:"id"`
	MRID      uint64     `json:"mrid"`
	Timestamp types.Time `json:"ts"`
	Version   uint64     `json:"version"`
}

// WebsocketKlineTick is a candle; ID is its start time in Unix seconds. Spot candles count Amount in the base currency
// and Volume in the quote currency, contract candles Amount in the base currency and Volume in contracts, and
// USDT-margined candles their quote turnover in TradeTurnover
type WebsocketKlineTick struct {
	ID            uint64  `json:"id"`
	MRID          uint64  `json:"mrid"`
	Open          float64 `json:"open"`
	Close         float64 `json:"close"`
	Low           float64 `json:"low"`
	High          float64 `json:"high"`
	Amount        float64 `json:"amount"`
	Volume        float64 `json:"vol"`
	TradeTurnover float64 `json:"trade_turnover"`
	Count         uint64  `json:"count"`
}

// WebsocketTickerTick is a rolling 24 hour market summary; contract summaries also carry the best bid and ask, and
// count Volume in contracts rather than the quote currency
type WebsocketTickerTick struct {
	ID            uint64    `json:"id"`
	MRID          uint64    `json:"mrid"`
	Bid           []float64 `json:"bid"`
	Ask           []float64 `json:"ask"`
	Amount        float64   `json:"amount"`
	Close         float64   `json:"close"`
	Count         uint64    `json:"count"`
	High          float64   `json:"high"`
	Low           float64   `json:"low"`
	Open          float64   `json:"open"`
	Volume        float64   `json:"vol"`
	TradeTurnover float64   `json:"trade_turnover"`
	Version       uint64    `json:"version"`
}

// WebsocketTradeTick groups executions published together under one exchange update ID.
type WebsocketTradeTick struct {
	ID        uint64                    `json:"id"`
	Timestamp types.Time                `json:"ts"`
	Trades    []WebsocketTradeExecution `json:"data"`
}

// WebsocketTradeExecution is a market trade. Spot trades carry their trade ID in TradeID and contract trades only an ID;
// contract trades count Amount in contracts and Quantity in the base currency
type WebsocketTradeExecution struct {
	Amount        float64          `json:"amount"`
	Quantity      float64          `json:"quantity"`
	TradeTurnover float64          `json:"trade_turnover"`
	Timestamp     types.Time       `json:"ts"`
	ID            WebsocketTradeID `json:"id"`
	TradeID       WebsocketTradeID `json:"tradeId"`
	Price         float64          `json:"price"`
	Direction     string           `json:"direction"`
	// IsRPITrade and IsContractRPITrade mark a retail price improvement trade, which spot and contract feeds name
	// differently
	IsRPITrade         bool `json:"isRpiTrade"`
	IsContractRPITrade bool `json:"is_rpi_trade"`
}

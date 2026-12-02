package htx

import (
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// WebsocketRequest is a request on the private spot connection: an authentication with its parameters, or a
// subscription or unsubscription
type WebsocketRequest struct {
	Action  string `json:"action"`
	Channel string `json:"ch"`
	Params  any    `json:"params,omitempty"`
}

// WebsocketAuthenticationRequest holds the private spot connection's authentication parameters
type WebsocketAuthenticationRequest struct {
	AuthType         string `json:"authType"`
	AccessKey        string `json:"accessKey"`
	SignatureMethod  string `json:"signatureMethod"`
	SignatureVersion string `json:"signatureVersion"`
	Timestamp        string `json:"timestamp"`
	Signature        string `json:"signature"`
}

// WebsocketAccountUpdate is a push of a spot or margin account's balance in one currency. Balance and Available are nil
// when the push leaves them unchanged, as HTX sends only the one that changed when subscribed to modes 0 and 1
type WebsocketAccountUpdate struct {
	Currency       currency.Code       `json:"currency"`
	AccountID      uint64              `json:"accountId"`
	Balance        *types.Number       `json:"balance"`
	Available      *types.Number       `json:"available"`
	ChangeType     string              `json:"changeType"`
	AccountType    string              `json:"accountType"`
	ChangeTime     types.Time          `json:"changeTime"`
	SequenceNumber types.PreciseNumber `json:"seqNum"`
}

// WebsocketOrderUpdate is a push of an order's creation, fill or cancellation, or of a conditional order's failure to
// trigger or cancellation before triggering, which carry no order ID
type WebsocketOrderUpdate struct {
	EventType                  string       `json:"eventType"`
	Symbol                     string       `json:"symbol"`
	AccountID                  uint64       `json:"accountId"`
	OrderID                    uint64       `json:"orderId"`
	ClientOrderID              string       `json:"clientOrderId"`
	OrderSource                string       `json:"orderSource"`
	OrderPrice                 types.Number `json:"orderPrice"`
	OrderSize                  types.Number `json:"orderSize"`
	OrderValue                 types.Number `json:"orderValue"`
	Type                       string       `json:"type"`
	TradePrice                 types.Number `json:"tradePrice"`
	TradeVolume                types.Number `json:"tradeVolume"`
	TradeID                    uint64       `json:"tradeId"`
	TradeTime                  types.Time   `json:"tradeTime"`
	Aggressor                  bool         `json:"aggressor"`
	RemainingAmount            types.Number `json:"remainAmt"`
	ExecutedAmount             types.Number `json:"execAmt"`
	TotalTradeAmount           types.Number `json:"totalTradeAmount"`
	OrderSide                  order.Side   `json:"orderSide"`
	OrderStatus                string       `json:"orderStatus"`
	LastActivityTime           types.Time   `json:"lastActTime"`
	OrderCreateTime            types.Time   `json:"orderCreateTime"`
	CancelledSource            string       `json:"canceledSource"`
	CancelledSourceDescription string       `json:"canceledSourceDesc"`
	ErrorCode                  uint64       `json:"errCode"`
	ErrorMessage               string       `json:"errMessage"`
}

// WebsocketTradeUpdate is a push of an order's fill or, subscribed with mode 1, its cancellation, which carries no trade
type WebsocketTradeUpdate struct {
	EventType        string        `json:"eventType"`
	Symbol           string        `json:"symbol"`
	OrderID          uint64        `json:"orderId"`
	TradePrice       types.Number  `json:"tradePrice"`
	TradeVolume      types.Number  `json:"tradeVolume"`
	OrderSide        order.Side    `json:"orderSide"`
	OrderType        string        `json:"orderType"`
	Aggressor        bool          `json:"aggressor"`
	TradeID          uint64        `json:"tradeId"`
	TradeTime        types.Time    `json:"tradeTime"`
	TransactionFee   types.Number  `json:"transactFee"`
	FeeCurrency      currency.Code `json:"feeCurrency"`
	FeeDeduction     types.Number  `json:"feeDeduct"`
	FeeDeductionType string        `json:"feeDeductType"`
	AccountID        uint64        `json:"accountId"`
	Source           string        `json:"source"`
	OrderPrice       types.Number  `json:"orderPrice"`
	OrderSize        types.Number  `json:"orderSize"`
	OrderValue       types.Number  `json:"orderValue"`
	ClientOrderID    string        `json:"clientOrderId"`
	StopPrice        types.Number  `json:"stopPrice"`
	Operator         string        `json:"operator"`
	OrderCreateTime  types.Time    `json:"orderCreateTime"`
	OrderStatus      string        `json:"orderStatus"`
	RemainingAmount  types.Number  `json:"remainAmt"`
}

// WebsocketPrivatePongRequest answers the private spot connection's heartbeat with its timestamp
type WebsocketPrivatePongRequest struct {
	Action    string             `json:"action"`
	Heartbeat WebsocketHeartbeat `json:"data"`
}

// WebsocketHeartbeat is the timestamp a private spot heartbeat carries
type WebsocketHeartbeat struct {
	Timestamp int64 `json:"ts"` // Signed to echo the ping exactly as jsonparser.GetInt reads it.
}

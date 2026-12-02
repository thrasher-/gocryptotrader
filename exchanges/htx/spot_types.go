package htx

import (
	"bytes"
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// Order price types referenced when mapping GoCryptoTrader order types onto the HTX API
const (
	orderPriceTypeLightning    = "lightning"
	orderPriceTypeLightningIOC = "lightning_ioc"
	orderTimeInForceFOK        = "fok"
	orderTimeInForceIOC        = "ioc"
	marginModeCross            = "cross"
	marginModeIsolated         = "isolated"
	orderPriceTypeLimit        = "limit"
	orderPriceTypeOpponent     = "opponent"
	orderPriceTypeOptimal5     = "optimal_5"
	orderPriceTypeOptimal10    = "optimal_10"
	orderPriceTypeOptimal20    = "optimal_20"
	orderPriceTypeOptimal20IOC = "optimal_20_ioc"
	orderPriceTypeOptimal20FOK = "optimal_20_fok"
	orderPriceTypePostOnly     = "post_only"
)

// SymbolResponse holds a spot symbol's trading rules
type SymbolResponse struct {
	BaseCurrency  currency.Code `json:"base-currency"`
	QuoteCurrency currency.Code `json:"quote-currency"`
	// The precisions are the number of decimal places a price, an amount and an order value take
	PricePrecision               uint8   `json:"price-precision"`
	AmountPrecision              uint8   `json:"amount-precision"`
	ValuePrecision               uint8   `json:"value-precision"`
	SymbolPartition              string  `json:"symbol-partition"`
	Symbol                       string  `json:"symbol"`
	State                        string  `json:"state"`
	MinimumOrderAmount           float64 `json:"min-order-amt"`
	MaximumOrderAmount           float64 `json:"max-order-amt"`
	MinimumOrderValue            float64 `json:"min-order-value"`
	MaximumOrderValue            float64 `json:"max-order-value"`
	LimitOrderMinimumOrderAmount float64 `json:"limit-order-min-order-amt"`
	LimitOrderMaximumOrderAmount float64 `json:"limit-order-max-order-amt"`
	LimitOrderMaximumBuyAmount   float64 `json:"limit-order-max-buy-amt"`
	LimitOrderMaximumSellAmount  float64 `json:"limit-order-max-sell-amt"`
	// BuyLimitMustLessThan and SellLimitMustGreaterThan bound a limit order's price as multiples of the latest price
	BuyLimitMustLessThan         float64 `json:"buy-limit-must-less-than"`
	SellLimitMustGreaterThan     float64 `json:"sell-limit-must-greater-than"`
	SellMarketMinimumOrderAmount float64 `json:"sell-market-min-order-amt"`
	SellMarketMaximumOrderAmount float64 `json:"sell-market-max-order-amt"`
	BuyMarketMaximumOrderValue   float64 `json:"buy-market-max-order-value"`
	// MarketSellOrderRateMustLessThan and MarketBuyOrderRateMustLessThan bound how far from the latest price, as a fraction
	// of it, a market order may fill
	MarketSellOrderRateMustLessThan float64 `json:"market-sell-order-rate-must-less-than"`
	MarketBuyOrderRateMustLessThan  float64 `json:"market-buy-order-rate-must-less-than"`
	LeverageRatio                   float64 `json:"leverage-ratio"`
	SuperMarginLeverageRatio        float64 `json:"super-margin-leverage-ratio"`
	FundingLeverageRatio            float64 `json:"funding-leverage-ratio"`
	APITrading                      string  `json:"api-trading"`
	Tags                            string  `json:"tags"`
}

// CurrencyChainsResponse holds a currency's status and the chains it moves on
type CurrencyChainsResponse struct {
	Currency         currency.Code    `json:"currency"`
	AssetType        uint64           `json:"assetType"`
	InstrumentStatus string           `json:"instStatus"`
	Chains           []*CurrencyChain `json:"chains"`
}

// CurrencyChain holds a chain's deposit and withdrawal rules for a currency
type CurrencyChain struct {
	Chain                      string       `json:"chain"`
	DisplayName                string       `json:"displayName"`
	FullName                   string       `json:"fullName"`
	BaseChain                  string       `json:"baseChain"`
	BaseChainProtocol          string       `json:"baseChainProtocol"`
	ContractAddress            string       `json:"contractAddress"`
	IsDynamic                  bool         `json:"isDynamic"`
	NumberOfConfirmations      uint64       `json:"numOfConfirmations"`
	NumberOfFastConfirmations  uint64       `json:"numOfFastConfirmations"`
	DepositStatus              string       `json:"depositStatus"`
	MinimumDepositAmount       types.Number `json:"minDepositAmt"`
	WithdrawStatus             string       `json:"withdrawStatus"`
	MinimumWithdrawAmount      types.Number `json:"minWithdrawAmt"`
	WithdrawPrecision          uint64       `json:"withdrawPrecision"`
	MaximumWithdrawAmount      types.Number `json:"maxWithdrawAmt"`
	WithdrawQuotaPerDay        types.Number `json:"withdrawQuotaPerDay"`
	WithdrawQuotaPerYear       types.Number `json:"withdrawQuotaPerYear"`
	WithdrawQuotaTotal         types.Number `json:"withdrawQuotaTotal"`
	WithdrawFeeType            string       `json:"withdrawFeeType"`
	TransactFeeWithdraw        types.Number `json:"transactFeeWithdraw"`
	MinimumTransactFeeWithdraw types.Number `json:"minTransactFeeWithdraw"`
	MaximumTransactFeeWithdraw types.Number `json:"maxTransactFeeWithdraw"`
	TransactFeeRateWithdraw    types.Number `json:"transactFeeRateWithdraw"`
	AddressWithTag             bool         `json:"addrWithTag"`
	AddressDepositTag          bool         `json:"addrDepositTag"`
}

// KlinesRequest holds a spot symbol's candle interval and the number of candles to get
type KlinesRequest struct {
	Symbol currency.Pair
	Period string // Candle interval, such as 1min or 1day
	Size   uint64 // At most 2000
}

// KlineResponse holds a spot candle
type KlineResponse struct {
	IDTimestamp types.Time `json:"id"` // HTX identifies a candle by its open time in seconds
	Open        float64    `json:"open"`
	Close       float64    `json:"close"`
	Low         float64    `json:"low"`
	High        float64    `json:"high"`
	Amount      float64    `json:"amount"`
	Volume      float64    `json:"vol"`
	Count       uint64     `json:"count"`
}

// MarketDetailMergedResponse holds a spot symbol's rolling 24-hour summary with its best bid and ask. It keeps the
// reply's time, as the summary carries none of its own
type MarketDetailMergedResponse struct {
	Timestamp types.Time       `json:"ts"`
	Tick      AggregatedTicker `json:"tick"`
}

// AggregatedTicker holds a spot symbol's rolling 24-hour summary with its best bid and ask, each a price and size
type AggregatedTicker struct {
	ID      uint64    `json:"id"`
	Version uint64    `json:"version"`
	Open    float64   `json:"open"`
	Close   float64   `json:"close"`
	Low     float64   `json:"low"`
	High    float64   `json:"high"`
	Amount  float64   `json:"amount"`
	Volume  float64   `json:"vol"`
	Count   uint64    `json:"count"`
	Bid     []float64 `json:"bid"`
	Ask     []float64 `json:"ask"`
}

// TickersResponse holds every spot symbol's ticker. It keeps the reply's time, as the tickers carry none of their own
type TickersResponse struct {
	Tickers   []Ticker   `json:"data"`
	Timestamp types.Time `json:"ts"`
}

// Ticker holds a spot symbol's rolling 24-hour summary with its best bid and ask
type Ticker struct {
	Symbol  string  `json:"symbol"`
	Open    float64 `json:"open"`
	High    float64 `json:"high"`
	Low     float64 `json:"low"`
	Close   float64 `json:"close"`
	Amount  float64 `json:"amount"`
	Volume  float64 `json:"vol"`
	Count   uint64  `json:"count"`
	Bid     float64 `json:"bid"`
	BidSize float64 `json:"bidSize"`
	Ask     float64 `json:"ask"`
	AskSize float64 `json:"askSize"`
}

// OrderBookDepthType selects how far an order book's price levels are merged
type OrderBookDepthType string

// OrderBookDepthType values range from step0, which merges no price levels, to step5, which merges the most
var (
	OrderBookDepthTypeStep0 = OrderBookDepthType("step0")
	OrderBookDepthTypeStep1 = OrderBookDepthType("step1")
	OrderBookDepthTypeStep2 = OrderBookDepthType("step2")
	OrderBookDepthTypeStep3 = OrderBookDepthType("step3")
	OrderBookDepthTypeStep4 = OrderBookDepthType("step4")
	OrderBookDepthTypeStep5 = OrderBookDepthType("step5")
)

// OrderBookRequest holds a spot symbol and how far its order book's price levels are merged
type OrderBookRequest struct {
	Symbol currency.Pair
	Type   OrderBookDepthType
}

// OrderBookResponse holds a spot symbol's order book, each level a price and size
type OrderBookResponse struct {
	Version   uint64       `json:"version"`
	Timestamp types.Time   `json:"ts"`
	Bids      [][2]float64 `json:"bids"`
	Asks      [][2]float64 `json:"asks"`
}

// TradesResponse holds the trades of one match, under the match's ID and time
type TradesResponse struct {
	ID        uint64     `json:"id"`
	Timestamp types.Time `json:"ts"`
	Trades    []Trade    `json:"data"`
}

// Trade holds a spot trade
type Trade struct {
	TradeID    uint64     `json:"trade-id"`
	Price      float64    `json:"price"`
	Amount     float64    `json:"amount"`
	Direction  string     `json:"direction"`
	Timestamp  types.Time `json:"ts"`
	IsRPITrade bool       `json:"is-rpi-trade"` // Whether a retail price improvement order made the trade
}

// MarketSummary24HourResponse holds a spot symbol's rolling 24-hour summary
type MarketSummary24HourResponse struct {
	ID      uint64  `json:"id"`
	Version uint64  `json:"version"`
	Open    float64 `json:"open"`
	Close   float64 `json:"close"`
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Amount  float64 `json:"amount"`
	Volume  float64 `json:"vol"`
	Count   uint64  `json:"count"`
}

// AccountResponse holds one of the user's accounts
type AccountResponse struct {
	ID      uint64 `json:"id"`
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	State   string `json:"state"`
}

// AccountBalanceResponse holds an account's balances
type AccountBalanceResponse struct {
	ID       uint64           `json:"id"`
	Type     string           `json:"type"`
	State    string           `json:"state"`
	Balances []AccountBalance `json:"list"`
}

// AccountBalance holds one of an account's balances of a currency, whose type says what it is
type AccountBalance struct {
	Currency       currency.Code `json:"currency"`
	Type           string        `json:"type"`
	Balance        types.Number  `json:"balance"`
	SequenceNumber types.Number  `json:"seq-num"`
}

// SpotOrderType is a spot order's side and type
type SpotOrderType string

// SpotOrderType values for market and limit orders
var (
	SpotOrderTypeBuyMarket  = SpotOrderType("buy-market")
	SpotOrderTypeSellMarket = SpotOrderType("sell-market")
	SpotOrderTypeBuyLimit   = SpotOrderType("buy-limit")
	SpotOrderTypeSellLimit  = SpotOrderType("sell-limit")
)

// SpotOrderRequest holds a spot order to place
type SpotOrderRequest struct {
	// AccountID is the spot account's ID for spot trading, and the margin account's for margin trading
	AccountID uint64
	// ClientOrderID lets callers reconcile an accepted order when the HTTP response is lost
	ClientOrderID string
	// Amount is in the base currency, except for a buy market order, whose amount is in the quote currency
	Amount float64
	Price  float64 // Market orders take no price
	Source string  // spot-api for spot trading, margin-api for isolated and super-margin-api for cross margin trading
	Symbol currency.Pair
	Type   SpotOrderType
}

// SpotOrderWireRequest serialises spot order quantities and identifiers using HTX wire formats
type SpotOrderWireRequest struct {
	AccountID     uint64 `json:"account-id,string"`
	ClientOrderID string `json:"client-order-id,omitempty"`
	Amount        string `json:"amount"`
	Price         string `json:"price"`
	Source        string `json:"source"`
	Symbol        string `json:"symbol"`
	Type          string `json:"type"`
}

// OpenOrdersRequest holds the filters for an account's open spot orders
type OpenOrdersRequest struct {
	Symbol    currency.Pair
	AccountID string
	Side      string // buy or sell; both when empty
	Size      uint64 // At most 500
}

// CancelOpenOrdersBatchWireRequest scopes cancellation to a spot account and symbol
type CancelOpenOrdersBatchWireRequest struct {
	AccountID string `json:"account-id"`
	Symbol    string `json:"symbol"`
}

// CancelOpenOrdersBatchResponse holds how many open orders were cancelled and the ID of the next one left open
type CancelOpenOrdersBatchResponse struct {
	SuccessCount uint64 `json:"success-count"`
	FailedCount  uint64 `json:"failed-count"`
	NextID       int64  `json:"next-id"` // Signed because the API sends -1 when no open orders remain
}

// CancelOrderBatchWireRequest accepts one identifier kind per request
type CancelOrderBatchWireRequest struct {
	ClientOrderIDs []string `json:"client-order-ids,omitempty"`
	OrderIDs       []string `json:"order-ids,omitempty"`
}

// CancelOrderBatchResponse holds the orders a batch cancellation accepted and those it rejected
type CancelOrderBatchResponse struct {
	Success []string                   `json:"success"`
	Failed  []OrderCancellationFailure `json:"failed"`
}

// OrderCancellationFailure identifies an individual rejected cancellation within an otherwise successful batch request
type OrderCancellationFailure struct {
	OrderID       string `json:"order-id"`
	ClientOrderID string `json:"client-order-id"`
	ErrorCode     string `json:"err-code"`
	ErrorMessage  string `json:"err-msg"`
	OrderState    int64  `json:"order-state"` // Signed because the API sends -1 for an order closed long ago
}

// OrderResponse holds a spot order. HTX spells filled as field in the field- amounts, which its order detail and
// history endpoints send, while its open orders endpoint sends the filled- amounts
type OrderResponse struct {
	ID                        uint64       `json:"id"`
	ClientOrderID             string       `json:"client-order-id"`
	Symbol                    string       `json:"symbol"`
	AccountID                 uint64       `json:"account-id"`
	Amount                    types.Number `json:"amount"`
	MarketAmount              types.Number `json:"market-amount"`
	Price                     types.Number `json:"price"`
	CreatedAt                 types.Time   `json:"created-at"`
	UpdatedAt                 types.Time   `json:"updated-at"`
	Type                      string       `json:"type"`
	FieldAmount               types.Number `json:"field-amount"`
	FieldCashAmount           types.Number `json:"field-cash-amount"`
	FieldFees                 types.Number `json:"field-fees"`
	FilledAmount              types.Number `json:"filled-amount"`
	FilledCashAmount          types.Number `json:"filled-cash-amount"`
	FilledFees                types.Number `json:"filled-fees"`
	FinishedAt                types.Time   `json:"finished-at"`
	Source                    string       `json:"source"`
	State                     string       `json:"state"`
	CanceledAt                types.Time   `json:"canceled-at"`
	CanceledSource            uint64       `json:"canceled-source"`
	CanceledSourceDescription string       `json:"canceled-source-desc"`
	StopPrice                 types.Number `json:"stop-price"`
	Operator                  string       `json:"operator"` // How the stop price is compared with the latest price: gte or lte
	IsIce                     bool         `json:"is-ice"`   // Whether the order is an iceberg order
	IceAmount                 types.Number `json:"ice-amount"`
	Role                      string       `json:"role"`
}

// OrdersRequest holds the filters for a spot symbol's orders
type OrdersRequest struct {
	Symbol    currency.Pair
	Types     string // Comma-separated order types
	StartTime time.Time
	EndTime   time.Time
	States    string // Comma-separated order states
	From      uint64 // The order ID to page from
	Direction string // next or prev
	Size      uint64 // At most 100
}

// OrdersMatchRequest holds the filters for a spot symbol's trades
type OrdersMatchRequest struct {
	Symbol    currency.Pair
	Types     string // Comma-separated order types
	StartTime time.Time
	EndTime   time.Time
	From      uint64 // The trade record ID to page from
	Direction string // next or prev
	Size      uint64 // At most 500
}

// OrderMatchResponse holds a spot trade one of the user's orders made
type OrderMatchResponse struct {
	ID                uint64        `json:"id"`
	OrderID           uint64        `json:"order-id"`
	MatchID           uint64        `json:"match-id"`
	TradeID           uint64        `json:"trade-id"`
	Symbol            string        `json:"symbol"`
	Type              string        `json:"type"`
	Source            string        `json:"source"`
	Role              string        `json:"role"`
	Price             types.Number  `json:"price"`
	FilledAmount      types.Number  `json:"filled-amount"`
	FilledFees        types.Number  `json:"filled-fees"` // Negative for a rebate
	FeeCurrency       currency.Code `json:"fee-currency"`
	FilledPoints      types.Number  `json:"filled-points"`
	FeeDeductCurrency currency.Code `json:"fee-deduct-currency"`
	FeeDeductState    string        `json:"fee-deduct-state"`
	CreatedAt         types.Time    `json:"created-at"`
}

// MarginAmountWireRequest specifies an amount in the borrowing or transfer currency
type MarginAmountWireRequest struct {
	Symbol   string `json:"symbol"`
	Currency string `json:"currency"` // Lower case, as HTX requires
	Amount   string `json:"amount"`
}

// MarginRatesResponse holds a spot symbol's isolated margin loan rates and limits, by currency
type MarginRatesResponse struct {
	Symbol     string               `json:"symbol"`
	Currencies []MarginRateCurrency `json:"currencies"`
}

// MarginRateCurrency holds the loan rates and limits of one of a symbol's currencies
type MarginRateCurrency struct {
	Currency          currency.Code `json:"currency"`
	InterestRate      types.Number  `json:"interest-rate"`
	MinimumLoanAmount types.Number  `json:"min-loan-amt"`
	MaximumLoanAmount types.Number  `json:"max-loan-amt"`
	LoanableAmount    types.Number  `json:"loanable-amt"`
	ActualRate        types.Number  `json:"actual-rate"`
}

// MarginRepaymentWireRequest serialises the loan repayment amount as a decimal string
type MarginRepaymentWireRequest struct {
	Amount string `json:"amount"`
}

// MarginLoanOrdersRequest holds the filters for a spot symbol's isolated margin loans; the dates are UTC days
type MarginLoanOrdersRequest struct {
	Symbol    currency.Pair
	StartDate time.Time
	EndDate   time.Time
	States    string // Comma-separated loan states
	From      uint64 // The loan ID to page from
	Direction string // next or prev
	Size      uint64 // At most 100
}

// MarginLoanOrderResponse holds an isolated margin loan
type MarginLoanOrderResponse struct {
	ID               uint64        `json:"id"`
	UserID           uint64        `json:"user-id"`
	AccountID        uint64        `json:"account-id"`
	Symbol           string        `json:"symbol"`
	Currency         currency.Code `json:"currency"`
	LoanAmount       types.Number  `json:"loan-amount"`
	LoanBalance      types.Number  `json:"loan-balance"`
	InterestRate     types.Number  `json:"interest-rate"`
	InterestAmount   types.Number  `json:"interest-amount"`
	InterestBalance  types.Number  `json:"interest-balance"`
	CreatedAt        types.Time    `json:"created-at"`
	AccruedAt        types.Time    `json:"accrued-at"`
	UpdatedAt        types.Time    `json:"updated-at"`
	State            string        `json:"state"`
	PaidPoint        types.Number  `json:"paid-point"`
	PaidCoin         types.Number  `json:"paid-coin"`
	DeductRate       types.Number  `json:"deduct-rate"`
	DeductCurrency   currency.Code `json:"deduct-currency"`
	DeductAmount     types.Number  `json:"deduct-amount"`
	HourInterestRate types.Number  `json:"hour-interest-rate"`
	DayInterestRate  types.Number  `json:"day-interest-rate"`
}

// MarginAccountBalanceResponse holds an isolated margin account's balances and liquidation risk
type MarginAccountBalanceResponse struct {
	ID                     uint64           `json:"id"`
	Type                   string           `json:"type"`
	State                  string           `json:"state"`
	Symbol                 string           `json:"symbol"`
	ForcedLiquidationPrice types.Number     `json:"fl-price"`
	ForcedLiquidationType  string           `json:"fl-type"`
	RiskRate               types.Number     `json:"risk-rate"`
	Balances               []AccountBalance `json:"list"`
}

// DepositAddressResponse holds one of the user's deposit addresses
type DepositAddressResponse struct {
	UserID          uint64        `json:"userId"`
	Currency        currency.Code `json:"currency"`
	Address         string        `json:"address"`
	AddressTag      string        `json:"addressTag"`
	Chain           string        `json:"chain"`
	LastDepositID   uint64        `json:"last-deposit-id"`
	LastDepositTime types.Time    `json:"last-deposit-time"`
}

// WithdrawQuotaResponse holds the user's withdrawal limits for a currency, by chain
type WithdrawQuotaResponse struct {
	Currency currency.Code `json:"currency"`
	Chains   []ChainQuota  `json:"chains"`
}

// ChainQuota holds the user's withdrawal limits for a currency on one chain; -1 means no limit
type ChainQuota struct {
	Chain                         string       `json:"chain"`
	MaximumWithdrawAmount         types.Number `json:"maxWithdrawAmt"`
	WithdrawQuotaPerDay           types.Number `json:"withdrawQuotaPerDay"`
	RemainingWithdrawQuotaPerDay  types.Number `json:"remainWithdrawQuotaPerDay"`
	WithdrawQuotaPerYear          types.Number `json:"withdrawQuotaPerYear"`
	RemainingWithdrawQuotaPerYear types.Number `json:"remainWithdrawQuotaPerYear"`
	WithdrawQuotaTotal            types.Number `json:"withdrawQuotaTotal"`
	RemainingWithdrawQuotaTotal   types.Number `json:"remainWithdrawQuotaTotal"`
}

// WithdrawRequest holds a withdrawal to make; Currency, Address and a positive Amount must be set
type WithdrawRequest struct {
	Currency   currency.Code
	Address    string
	AddressTag string
	Chain      string // Required for a currency on more than one chain
	Amount     float64
	Fee        float64 // HTX works the fee out when it is zero
}

// WithdrawWireRequest selects a withdrawal network and optional destination tag
type WithdrawWireRequest struct {
	Address    string `json:"address"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"` // Lower case, as HTX requires
	Fee        string `json:"fee,omitempty"`
	Chain      string `json:"chain,omitempty"`
	AddressTag string `json:"addr-tag,omitempty"`
}

// DepositWithdrawalHistoryRequest holds the filters for the user's deposits or withdrawals
type DepositWithdrawalHistoryRequest struct {
	Currency  currency.Code // Every currency when empty
	Type      string        // deposit or withdraw
	From      uint64        // The record ID to page from
	Size      uint64        // At most 50
	Direction string        // next or prev
}

// DepositWithdrawalResponse holds one of the user's deposits or withdrawals
type DepositWithdrawalResponse struct {
	ID              uint64        `json:"id"`
	Type            string        `json:"type"`
	SubType         string        `json:"sub-type"`
	Currency        currency.Code `json:"currency"`
	TransactionHash string        `json:"tx-hash"`
	Chain           string        `json:"chain"`
	Amount          float64       `json:"amount"`
	Address         string        `json:"address"`
	AddressTag      string        `json:"address-tag"`
	FromAddressTag  string        `json:"from-addr-tag"`
	Fee             float64       `json:"fee"`
	State           string        `json:"state"`
	ErrorCode       string        `json:"error-code"`
	ErrorMessage    string        `json:"error-msg"`
	CreatedAt       types.Time    `json:"created-at"`
	UpdatedAt       types.Time    `json:"updated-at"`
}

// AggregatedBalanceResponse holds the user's and its sub-users' balances of a currency added together, by account type
type AggregatedBalanceResponse struct {
	Currency currency.Code `json:"currency"`
	Type     string        `json:"type"`
	Balance  types.Number  `json:"balance"`
}

// FuturesBatchTickerResponse holds a derivative contract's rolling 24-hour summary with its best bid and ask, each a
// price and a number of contracts
type FuturesBatchTickerResponse struct {
	ID             uint64       `json:"id"`
	Timestamp      types.Time   `json:"ts"`
	Ask            []float64    `json:"ask"`
	Bid            []float64    `json:"bid"`
	BusinessType   string       `json:"business_type"`
	ContractCode   string       `json:"contract_code"`
	Symbol         string       `json:"symbol"` // Set in place of ContractCode by the delivery futures endpoint
	Open           types.Number `json:"open"`
	Close          types.Number `json:"close"`
	Low            types.Number `json:"low"`
	High           types.Number `json:"high"`
	Amount         types.Number `json:"amount"`
	Count          uint64       `json:"count"`
	Volume         types.Number `json:"vol"`
	NumberOf       types.Number `json:"number_of"` // The number of contracts traded
	TradePartition string       `json:"trade_partition"`
}

// OrderVars stores side, status and type for any order/trade
type OrderVars struct {
	Side        order.Side
	Status      order.Status
	OrderType   order.Type
	TimeInForce order.TimeInForce
	Fee         float64
}

// Variables below are used to check api requests being sent out

var (
	validPeriods = []string{"1min", "5min", "15min", "30min", "60min", "4hour", "1day", "1mon"}

	validBasisPriceTypes = []string{"open", "close", "high", "low", "average"}

	validAmountType = map[string]uint64{
		"cont":           1,
		"cryptocurrency": 2,
	}

	validTransferType = []string{
		"master_to_sub", "sub_to_master",
	}

	validTradeTypes = map[string]uint64{
		"filled": 0,
		"closed": 5,
		"open":   6,
	}

	validOrderType = map[string]uint64{
		"quotation":         1,
		"cancelledOrder":    2,
		"forcedLiquidation": 3,
		"deliveryOrder":     4,
	}

	validOrderTypes = []string{
		orderPriceTypePostOnly,
		orderPriceTypeLimit, orderPriceTypeOpponent, orderPriceTypeLightning, orderPriceTypeOptimal5, orderPriceTypeOptimal10, orderPriceTypeOptimal20,
		orderTimeInForceFOK, orderTimeInForceIOC, "opponent_ioc", orderPriceTypeLightningIOC, "optimal_5_ioc",
		"optimal_10_ioc", orderPriceTypeOptimal20IOC, "opponent_fok", orderPriceTypeOptimal20FOK,
	}

	validTriggerType = map[string]string{
		"greaterOrEqual": "ge",
		"smallerOrEqual": "le",
	}

	validOrderPriceType = []string{
		orderPriceTypeLimit, orderPriceTypeOptimal5, orderPriceTypeOptimal10, orderPriceTypeOptimal20,
	}

	validLightningOrderPriceType = []string{
		orderPriceTypeLightning, "lightning_fok", orderPriceTypeLightningIOC,
	}

	validTradeType = map[string]uint64{
		"all":            0,
		"openLong":       1,
		"openShort":      2,
		"closeShort":     3,
		"closeLong":      4,
		"liquidateLong":  5,
		"liquidateShort": 6,
	}

	validFuturesTradeType = map[string]uint64{
		"all":            0,
		"openLong":       1,
		"openShort":      2,
		"closeShort":     3,
		"closeLong":      4,
		"liquidateLong":  5,
		"liquidateShort": 6,
		"deliveryLong":   7,
		"deliveryShort":  8,
		"reduceLong":     11,
		"reduceShort":    12,
	}

	contractExpiryNames = map[string]string{
		"this_week":    "CW",
		"next_week":    "NW",
		"quarter":      "CQ",
		"next_quarter": "NQ",
	}

	validContractExpiryCodes = []string{"CW", "NW", "CQ", "NQ"}

	validFuturesPeriods = []string{
		"1min", "5min", "15min", "30min", "60min", "1hour", "4hour", "1day",
	}

	validFuturesOrderPriceTypes = []string{
		orderPriceTypePostOnly,
		orderPriceTypeLimit, orderPriceTypeOpponent, orderPriceTypeLightning, orderPriceTypeOptimal5, orderPriceTypeOptimal10,
		orderPriceTypeOptimal20, orderTimeInForceFOK, orderTimeInForceIOC, "opponent_ioc", orderPriceTypeLightningIOC,
		"optimal_5_ioc", "optimal_10_ioc", orderPriceTypeOptimal20IOC, "opponent_fok",
		"lightning_fok", "optimal_5_fok", "optimal_10_fok", orderPriceTypeOptimal20FOK,
	}

	validFuturesRecordTypes = map[string]string{
		"closeLong":                   "3",
		"closeShort":                  "4",
		"openOpenPositionsTakerFees":  "5",
		"openPositionsMakerFees":      "6",
		"closePositionsTakerFees":     "7",
		"closePositionsMakerFees":     "8",
		"closeLongDelivery":           "9",
		"closeShortDelivery":          "10",
		"deliveryFee":                 "11",
		"longLiquidationClose":        "12",
		"shortLiquidationClose":       "13",
		"transferFromSpotToContracts": "14",
		"transferFromContractsToSpot": "15",
		"settleUnrealizedLongPNL":     "16",
		"settleUnrealizedShortPNL":    "17",
		"clawback":                    "19",
		"system":                      "26",
		"activityPrizeRewards":        "28",
		"rebate":                      "29",
		"transferToSub":               "34",
		"transferFromSub":             "35",
		"transferToMaster":            "36",
		"transferFromMaster":          "37",
	}

	validOffsetTypes = []string{
		"open", "close",
	}

	validOPTypes = []string{
		orderPriceTypeLightning, "lightning_fok", orderPriceTypeLightningIOC,
	}

	validFuturesReqType = map[string]uint64{
		"all":            1,
		"finishedStatus": 2,
	}

	validFuturesOrderTypes = map[string]uint64{
		orderPriceTypeLimit:     1,
		orderPriceTypeOpponent:  3,
		orderPriceTypeLightning: 4,
		"triggerOrder":          5,
		"postOnly":              6,
		orderPriceTypeOptimal5:  7,
		orderPriceTypeOptimal10: 8,
		orderPriceTypeOptimal20: 9,
		orderTimeInForceFOK:     10,
		orderTimeInForceIOC:     11,
	}

	validOrderStatus = map[order.Status]uint64{
		order.AnyStatus:          0,
		order.Active:             3,
		order.PartiallyFilled:    4,
		order.PartiallyCancelled: 5,
		order.Filled:             6,
		order.Cancelled:          7,
	}

	validStatusTypes = map[string]uint64{
		"all":       0,
		"success":   4,
		"failed":    5,
		"cancelled": 6,
	}
)

func isEmptyHTXData(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) == 0 ||
		bytes.Equal(trimmed, []byte(`""`)) ||
		bytes.Equal(trimmed, []byte("null"))
}

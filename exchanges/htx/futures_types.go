package htx

import (
	"bytes"
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// futuresTransferRecordTypes maps the transfer directions to the transfer types HTX's transfer records take
var futuresTransferRecordTypes = map[string]string{
	"master_to_sub": "34",
	"sub_to_master": "35",
}

// FuturesContractInfoResponse holds a delivery contract's size, price tick and lifecycle
type FuturesContractInfoResponse struct {
	Symbol         currency.Code `json:"symbol"`
	ContractCode   string        `json:"contract_code"`
	ContractType   string        `json:"contract_type"`
	ContractSize   float64       `json:"contract_size"`
	PriceTick      float64       `json:"price_tick"`
	DeliveryDate   types.Time    `json:"delivery_date"`
	DeliveryTime   types.Time    `json:"delivery_time"`
	CreateDate     types.Time    `json:"create_date"`
	ContractStatus uint64        `json:"contract_status"`
	SettlementTime types.Time    `json:"settlement_time"`
	Labels         []string      `json:"labels"`
}

// FuturesIndexPriceResponse holds an underlying's current index price
type FuturesIndexPriceResponse struct {
	Symbol         currency.Code `json:"symbol"`
	IndexPrice     float64       `json:"index_price"`
	IndexTimestamp types.Time    `json:"index_ts"`
}

// FuturesPriceLimitResponse holds the highest buy and lowest sell prices a delivery contract allows
type FuturesPriceLimitResponse struct {
	Symbol       currency.Code `json:"symbol"`
	ContractCode string        `json:"contract_code"`
	ContractType string        `json:"contract_type"`
	HighLimit    float64       `json:"high_limit"`
	LowLimit     float64       `json:"low_limit"`
}

// FuturesOpenInterestResponse holds a delivery contract's open interest and 24 hour volume
type FuturesOpenInterestResponse struct {
	Symbol        currency.Code `json:"symbol"`
	ContractType  string        `json:"contract_type"`
	ContractCode  string        `json:"contract_code"`
	Volume        float64       `json:"volume"`
	Amount        float64       `json:"amount"`
	TradeAmount   float64       `json:"trade_amount"`
	TradeVolume   float64       `json:"trade_volume"`
	TradeTurnover float64       `json:"trade_turnover"`
}

// FuturesEstimatedDeliveryPriceResponse holds an underlying's estimated delivery price
type FuturesEstimatedDeliveryPriceResponse struct {
	DeliveryPrice float64 `json:"delivery_price"`
}

// FuturesMarketDepthResponse holds a delivery contract's order book
type FuturesMarketDepthResponse struct {
	Asks      orderbook.LevelsArrayPriceAmount `json:"asks"`
	Bids      orderbook.LevelsArrayPriceAmount `json:"bids"`
	Channel   string                           `json:"ch"`
	ID        uint64                           `json:"id"`
	MRID      uint64                           `json:"mrid"`
	Timestamp types.Time                       `json:"ts"`
	Version   uint64                           `json:"version"`
}

// FuturesKlineRequest holds the filters for a delivery contract's candles
type FuturesKlineRequest struct {
	Symbol    currency.Pair
	Period    string
	Size      uint64
	StartTime time.Time
	EndTime   time.Time
}

// FuturesKlineResponse holds a candle of a delivery contract, an index or a coin-margined swap
type FuturesKlineResponse struct {
	IDTimestamp types.Time `json:"id"`
	Open        float64    `json:"open"`
	Close       float64    `json:"close"`
	High        float64    `json:"high"`
	Low         float64    `json:"low"`
	Amount      float64    `json:"amount"`
	Volume      float64    `json:"vol"`
	Count       uint64     `json:"count"`
}

// FuturesMarketOverviewResponse holds a delivery contract's rolling 24 hour summary and its best bid and ask
type FuturesMarketOverviewResponse struct {
	ID        uint64       `json:"id"`
	Amount    types.Number `json:"amount"`
	Ask       []float64    `json:"ask"`
	Bid       []float64    `json:"bid"`
	Open      types.Number `json:"open"`
	Close     types.Number `json:"close"`
	High      types.Number `json:"high"`
	Low       types.Number `json:"low"`
	Count     uint64       `json:"count"`
	Volume    types.Number `json:"vol"`
	Timestamp types.Time   `json:"ts"`
}

// FuturesTradeBatchResponse holds delivery trades HTX published together
type FuturesTradeBatchResponse struct {
	ID        uint64         `json:"id"`
	Timestamp types.Time     `json:"ts"`
	Trades    []FuturesTrade `json:"data"`
}

// FuturesTrade holds a delivery trade; Symbol is set by the latest trade endpoint only
type FuturesTrade struct {
	ID        uint64       `json:"id"`
	Timestamp types.Time   `json:"ts"`
	Symbol    string       `json:"symbol"`
	Direction string       `json:"direction"`
	Price     types.Number `json:"price"`
	Amount    types.Number `json:"amount"`
	Quantity  types.Number `json:"quantity"`
}

// FuturesTieredAdjustmentFactorResponse holds an underlying's margin adjustment factors for each leverage rate
type FuturesTieredAdjustmentFactorResponse struct {
	Symbol        currency.Code                      `json:"symbol"`
	LeverageTiers []FuturesLeverageAdjustmentFactors `json:"list"`
}

// FuturesLeverageAdjustmentFactors holds the adjustment factor ladders of a leverage rate
type FuturesLeverageAdjustmentFactors struct {
	LeverageRate float64                         `json:"lever_rate"`
	Ladders      []FuturesAdjustmentFactorLadder `json:"ladders"`
}

// FuturesAdjustmentFactorLadder holds the adjustment factor of a net position size range
type FuturesAdjustmentFactorLadder struct {
	Ladder      uint64  `json:"ladder"`
	MinimumSize float64 `json:"min_size"`
	// MaximumSize is zero on the last ladder, which has no maximum
	MaximumSize  float64 `json:"max_size"`
	AdjustFactor float64 `json:"adjust_factor"`
}

// FuturesHistoricalOpenInterestRequest holds the filters for an underlying's historical open interest
type FuturesHistoricalOpenInterestRequest struct {
	Symbol       currency.Code
	ContractType string
	Period       string
	Size         uint64
	AmountType   string
}

// FuturesHistoricalOpenInterestResponse holds the historical open interest of an underlying's contract type
type FuturesHistoricalOpenInterestResponse struct {
	Symbol       currency.Code             `json:"symbol"`
	ContractType string                    `json:"contract_type"`
	Ticks        []FuturesOpenInterestTick `json:"tick"`
}

// FuturesOpenInterestTick holds a contract type's open interest at a time
type FuturesOpenInterestTick struct {
	Volume     types.Number `json:"volume"`
	AmountType uint64       `json:"amount_type"`
	Timestamp  types.Time   `json:"ts"`
}

// FuturesSystemStatusResponse holds the operations an underlying's delivery contracts allow
type FuturesSystemStatusResponse struct {
	Symbol            currency.Code `json:"symbol"`
	Open              types.Boolean `json:"open"`
	Close             types.Boolean `json:"close"`
	Cancel            types.Boolean `json:"cancel"`
	TransferIn        types.Boolean `json:"transfer_in"`
	TransferOut       types.Boolean `json:"transfer_out"`
	MasterTransferSub types.Boolean `json:"master_transfer_sub"`
	SubTransferMaster types.Boolean `json:"sub_transfer_master"`
}

// FuturesTopAccountsRatioResponse holds the long/short ratios of an underlying's elite trader accounts
type FuturesTopAccountsRatioResponse struct {
	Symbol    currency.Code             `json:"symbol"`
	Snapshots []FuturesTopAccountsRatio `json:"list"`
}

// FuturesTopAccountsRatio holds the shares of elite trader accounts net long, net short and locked at a time
type FuturesTopAccountsRatio struct {
	BuyRatio    float64    `json:"buy_ratio"`
	SellRatio   float64    `json:"sell_ratio"`
	LockedRatio float64    `json:"locked_ratio"`
	Timestamp   types.Time `json:"ts"`
}

// FuturesTopPositionsRatioResponse holds the long/short ratios of an underlying's elite trader positions
type FuturesTopPositionsRatioResponse struct {
	Symbol    currency.Code              `json:"symbol"`
	Snapshots []FuturesTopPositionsRatio `json:"list"`
}

// FuturesTopPositionsRatio holds the shares of elite trader positions long and short at a time
type FuturesTopPositionsRatio struct {
	BuyRatio  float64    `json:"buy_ratio"`
	SellRatio float64    `json:"sell_ratio"`
	Timestamp types.Time `json:"ts"`
}

// FuturesLiquidationOrdersRequest holds the filters for an underlying's liquidation orders
type FuturesLiquidationOrdersRequest struct {
	Symbol    currency.Code
	TradeType string
	StartTime time.Time
	EndTime   time.Time
	Direction string
	FromID    uint64
}

// FuturesLiquidationOrderResponse holds a delivery liquidation order
type FuturesLiquidationOrderResponse struct {
	QueryID      uint64        `json:"query_id"`
	Symbol       currency.Code `json:"symbol"`
	ContractCode string        `json:"contract_code"`
	Direction    string        `json:"direction"`
	Offset       string        `json:"offset"`
	Volume       float64       `json:"volume"`
	Amount       float64       `json:"amount"`
	Price        float64       `json:"price"`
	CreatedAt    types.Time    `json:"created_at"`
}

// FuturesBasisResponse holds a delivery contract's basis for a period
type FuturesBasisResponse struct {
	ID            uint64       `json:"id"`
	ContractPrice types.Number `json:"contract_price"`
	IndexPrice    types.Number `json:"index_price"`
	Basis         types.Number `json:"basis"`
	BasisRate     types.Number `json:"basis_rate"`
}

// FuturesAccountInfoResponse holds a delivery account's balance, margin and profit in an underlying
type FuturesAccountInfoResponse struct {
	Symbol            currency.Code `json:"symbol"`
	MarginBalance     float64       `json:"margin_balance"`
	MarginPosition    float64       `json:"margin_position"`
	MarginFrozen      float64       `json:"margin_frozen"`
	MarginAvailable   float64       `json:"margin_available"`
	ProfitReal        float64       `json:"profit_real"`
	ProfitUnreal      float64       `json:"profit_unreal"`
	RiskRate          float64       `json:"risk_rate"`
	NewRiskRate       types.Number  `json:"new_risk_rate"`
	TradePartition    string        `json:"trade_partition"`
	LiquidationPrice  float64       `json:"liquidation_price"`
	WithdrawAvailable float64       `json:"withdraw_available"`
	LeverageRate      float64       `json:"lever_rate"`
	AdjustFactor      float64       `json:"adjust_factor"`
	MarginStatic      float64       `json:"margin_static"`
}

// FuturesPositionResponse holds a delivery position
type FuturesPositionResponse struct {
	Symbol           currency.Code `json:"symbol"`
	ContractCode     string        `json:"contract_code"`
	ContractType     string        `json:"contract_type"`
	Volume           float64       `json:"volume"`
	Available        float64       `json:"available"`
	Frozen           float64       `json:"frozen"`
	CostOpen         float64       `json:"cost_open"`
	CostHold         float64       `json:"cost_hold"`
	ProfitUnreal     float64       `json:"profit_unreal"`
	ProfitRate       float64       `json:"profit_rate"`
	Profit           float64       `json:"profit"`
	PositionMargin   float64       `json:"position_margin"`
	LeverageRate     uint64        `json:"lever_rate"`
	Direction        string        `json:"direction"`
	LastPrice        float64       `json:"last_price"`
	ADLRiskPercent   types.Number  `json:"adl_risk_percent"`
	LiquidationPrice types.Number  `json:"liq_px"`
	NewRiskRate      types.Number  `json:"new_risk_rate"`
	TradePartition   string        `json:"trade_partition"`
}

// FuturesSubAccountAssetsResponse holds a sub-account's delivery balances
type FuturesSubAccountAssetsResponse struct {
	SubUID   uint64                   `json:"sub_uid"`
	Balances []FuturesSubAccountAsset `json:"list"`
}

// FuturesSubAccountAsset holds a sub-account's balance and risk in an underlying
type FuturesSubAccountAsset struct {
	Symbol           currency.Code `json:"symbol"`
	MarginBalance    float64       `json:"margin_balance"`
	LiquidationPrice float64       `json:"liquidation_price"`
	RiskRate         float64       `json:"risk_rate"`
	QueryID          uint64        `json:"query_id"`
}

// FuturesFinancialRecordsRequest holds the filters for an underlying's financial records
type FuturesFinancialRecordsRequest struct {
	Symbol currency.Code
	// RecordType names one of the record types; empty for every type
	RecordType string
	StartTime  time.Time
	EndTime    time.Time
	Direction  string
	FromID     uint64
	Limit      uint64
}

// FuturesFinancialRecordResponse holds a delivery financial record
type FuturesFinancialRecordResponse struct {
	QueryID      uint64        `json:"query_id"`
	ID           uint64        `json:"id"`
	Timestamp    types.Time    `json:"ts"`
	Symbol       currency.Code `json:"symbol"`
	ContractCode string        `json:"contract_code"`
	Type         uint64        `json:"type"`
	Amount       float64       `json:"amount"`
}

// FuturesSettlementRecordsRequest holds the filters for an underlying's settlement records
type FuturesSettlementRecordsRequest struct {
	Symbol    currency.Code
	StartTime time.Time
	EndTime   time.Time
	PageIndex uint64
	PageSize  uint64
}

// FuturesSettlementRecordsResponse holds a page of an account's settlements
type FuturesSettlementRecordsResponse struct {
	SettlementRecords []FuturesSettlementRecord `json:"settlement_records"`
	TotalPage         uint64                    `json:"total_page"`
	CurrentPage       uint64                    `json:"current_page"`
	TotalSize         uint64                    `json:"total_size"`
}

// FuturesSettlementRecord holds an account's balance and positions at a settlement
type FuturesSettlementRecord struct {
	Symbol               currency.Code               `json:"symbol"`
	MarginBalanceInitial float64                     `json:"margin_balance_init"`
	MarginBalance        float64                     `json:"margin_balance"`
	SettlementProfitReal float64                     `json:"settlement_profit_real"`
	SettlementTime       types.Time                  `json:"settlement_time"`
	Clawback             float64                     `json:"clawback"`
	DeliveryFee          float64                     `json:"delivery_fee"`
	OffsetProfitLoss     float64                     `json:"offset_profitloss"`
	Fee                  float64                     `json:"fee"`
	FeeAsset             currency.Code               `json:"fee_asset"`
	Positions            []FuturesSettlementPosition `json:"positions"`
}

// FuturesSettlementPosition holds a position's costs and profit at a settlement
type FuturesSettlementPosition struct {
	Symbol                 currency.Code `json:"symbol"`
	ContractCode           string        `json:"contract_code"`
	Direction              string        `json:"direction"`
	Volume                 float64       `json:"volume"`
	CostOpen               float64       `json:"cost_open"`
	CostHoldPre            float64       `json:"cost_hold_pre"`
	CostHold               float64       `json:"cost_hold"`
	SettlementProfitUnreal float64       `json:"settlement_profit_unreal"`
	SettlementPrice        float64       `json:"settlement_price"`
	SettlementType         string        `json:"settlement_type"`
}

// FuturesOrderLimitsResponse holds the most contracts an order of a price type can open or close
type FuturesOrderLimitsResponse struct {
	OrderPriceType string                    `json:"order_price_type"`
	SymbolLimits   []FuturesSymbolOrderLimit `json:"list"`
}

// FuturesSymbolOrderLimit holds the order limits of an underlying's contract types
type FuturesSymbolOrderLimit struct {
	Symbol        currency.Code                   `json:"symbol"`
	ContractTypes []FuturesContractTypeOrderLimit `json:"types"`
}

// FuturesContractTypeOrderLimit holds the most contracts an order of a contract type can open or close
type FuturesContractTypeOrderLimit struct {
	ContractType string `json:"contract_type"`
	OpenLimit    uint64 `json:"open_limit"`
	CloseLimit   uint64 `json:"close_limit"`
}

// FuturesTradingFeeResponse holds an underlying's delivery fee rates
type FuturesTradingFeeResponse struct {
	Symbol        currency.Code `json:"symbol"`
	FeeAsset      currency.Code `json:"fee_asset"`
	OpenMakerFee  types.Number  `json:"open_maker_fee"`
	OpenTakerFee  types.Number  `json:"open_taker_fee"`
	CloseMakerFee types.Number  `json:"close_maker_fee"`
	CloseTakerFee types.Number  `json:"close_taker_fee"`
	DeliveryFee   types.Number  `json:"delivery_fee"`
}

// FuturesTransferLimitResponse holds the limits on transfers of an underlying in and out of a delivery account
type FuturesTransferLimitResponse struct {
	Symbol                     currency.Code `json:"symbol"`
	TransferInMaximumEach      float64       `json:"transfer_in_max_each"`
	TransferInMinimumEach      float64       `json:"transfer_in_min_each"`
	TransferOutMaximumEach     float64       `json:"transfer_out_max_each"`
	TransferOutMinimumEach     float64       `json:"transfer_out_min_each"`
	TransferInMaximumDaily     float64       `json:"transfer_in_max_daily"`
	TransferOutMaximumDaily    float64       `json:"transfer_out_max_daily"`
	NetTransferInMaximumDaily  float64       `json:"net_transfer_in_max_daily"`
	NetTransferOutMaximumDaily float64       `json:"net_transfer_out_max_daily"`
}

// FuturesPositionLimitResponse holds the largest positions an underlying's contract types allow
type FuturesPositionLimitResponse struct {
	Symbol         currency.Code                  `json:"symbol"`
	ContractLimits []FuturesContractPositionLimit `json:"list"`
}

// FuturesContractPositionLimit holds the largest long and short positions of a contract type, in contracts
type FuturesContractPositionLimit struct {
	ContractType string  `json:"contract_type"`
	BuyLimit     float64 `json:"buy_limit"`
	SellLimit    float64 `json:"sell_limit"`
}

// FuturesAssetsAndPositionsResponse holds a delivery account's balance in an underlying and its positions
type FuturesAssetsAndPositionsResponse struct {
	FuturesAccountInfoResponse
	Positions []FuturesPositionResponse `json:"positions"`
}

// FuturesTransferRequest holds a transfer between the master account and a sub-account
type FuturesTransferRequest struct {
	SubUID uint64
	Symbol currency.Code
	Amount float64
	// Type is master_to_sub or sub_to_master
	Type          string
	ClientOrderID string
}

// FuturesTransferResponse holds the order IDs of a transfer
type FuturesTransferResponse struct {
	OrderID       string `json:"order_id"`
	ClientOrderID uint64 `json:"client_order_id"`
}

// FuturesTransferRecordsRequest holds the filters for transfers between the master account and sub-accounts
type FuturesTransferRecordsRequest struct {
	Symbol currency.Code
	// TransferType is master_to_sub or sub_to_master; empty for both
	TransferType string
	// CreateDate is the number of days to look back, from 1 to 90
	CreateDate uint64
	PageIndex  uint64
	PageSize   uint64
}

// FuturesTransferRecordsResponse holds a page of transfers between the master account and sub-accounts
type FuturesTransferRecordsResponse struct {
	TransferRecords []FuturesTransferRecord `json:"transfer_record"`
	TotalPage       uint64                  `json:"total_page"`
	CurrentPage     uint64                  `json:"current_page"`
	TotalSize       uint64                  `json:"total_size"`
}

// FuturesTransferRecord holds a transfer between the master account and a sub-account
type FuturesTransferRecord struct {
	ID             uint64        `json:"id"`
	Timestamp      types.Time    `json:"ts"`
	Symbol         currency.Code `json:"symbol"`
	SubUID         string        `json:"sub_uid"`
	SubAccountName string        `json:"sub_account_name"`
	TransferType   uint64        `json:"transfer_type"`
	Amount         float64       `json:"amount"`
}

// FuturesAvailableLeverageResponse holds the leverage rates an underlying's delivery contracts allow
type FuturesAvailableLeverageResponse struct {
	Symbol currency.Code `json:"symbol"`
	// AvailableLeverageRate lists the rates separated by commas
	AvailableLeverageRate string `json:"available_level_rate"`
}

// FuturesSwitchLeverageRequest holds the leverage rate to switch an underlying's delivery contracts to
type FuturesSwitchLeverageRequest struct {
	Symbol       string `json:"symbol"`
	LeverageRate uint64 `json:"lever_rate"`
}

// FuturesSwitchLeverageResponse holds the leverage rate HTX switched an underlying's delivery contracts to
type FuturesSwitchLeverageResponse struct {
	Symbol       currency.Code `json:"symbol"`
	LeverageRate uint64        `json:"lever_rate"`
}

// FuturesOrderRequest holds a delivery order; ContractCode, or Symbol and ContractType, choose the contract
type FuturesOrderRequest struct {
	ContractCode   currency.Pair
	Symbol         currency.Code
	ContractType   string
	ClientOrderID  string
	Price          float64
	Volume         float64
	Direction      string
	Offset         string
	LeverageRate   uint64
	OrderPriceType string
}

// FuturesOrderResponse holds the IDs of a delivery order HTX accepted
type FuturesOrderResponse struct {
	OrderID       uint64 `json:"order_id"`
	OrderIDString string `json:"order_id_str"`
	ClientOrderID uint64 `json:"client_order_id"`
}

// FuturesBatchOrderResponse holds the orders of a delivery batch HTX accepted and those it rejected
type FuturesBatchOrderResponse struct {
	Errors  []BatchOrderError   `json:"errors"`
	Success []BatchOrderSuccess `json:"success"`
}

// FuturesCancelOrderResponse holds the orders a cancellation cancelled and those it failed to
type FuturesCancelOrderResponse struct {
	Errors []FuturesCancelOrderError `json:"errors"`
	// Successes lists the IDs of the orders cancelled, separated by commas
	Successes string `json:"successes"`
}

// FuturesCancelOrderError holds an order a cancellation failed to cancel
type FuturesCancelOrderError struct {
	OrderID      uint64 `json:"order_id,string"`
	ErrorCode    uint64 `json:"err_code"`
	ErrorMessage string `json:"err_msg"`
}

// FuturesCancelAllOrdersRequest holds the filters for cancelling an underlying's delivery orders
type FuturesCancelAllOrdersRequest struct {
	Symbol       currency.Code
	ContractCode currency.Pair
	ContractType string
	Direction    string
	Offset       string
}

// FuturesFlashCloseOrderRequest holds an order closing a delivery position at the best prices available
type FuturesFlashCloseOrderRequest struct {
	ContractCode   currency.Pair
	Symbol         currency.Code
	ContractType   string
	Direction      string
	Volume         float64
	ClientOrderID  string
	OrderPriceType string
}

// FuturesOrderInfoResponse holds a delivery order
type FuturesOrderInfoResponse struct {
	Symbol            currency.Code `json:"symbol"`
	ContractType      string        `json:"contract_type"`
	ContractCode      string        `json:"contract_code"`
	Volume            float64       `json:"volume"`
	Price             float64       `json:"price"`
	OrderPriceType    string        `json:"order_price_type"`
	OrderType         uint64        `json:"order_type"`
	Direction         string        `json:"direction"`
	Offset            string        `json:"offset"`
	LeverageRate      uint64        `json:"lever_rate"`
	OrderID           uint64        `json:"order_id"`
	OrderIDString     string        `json:"order_id_str"`
	ClientOrderID     uint64        `json:"client_order_id"`
	CreatedAt         types.Time    `json:"created_at"`
	CanceledAt        types.Time    `json:"canceled_at"`
	UpdateTime        types.Time    `json:"update_time"`
	TradeVolume       float64       `json:"trade_volume"`
	TradeTurnover     float64       `json:"trade_turnover"`
	Fee               float64       `json:"fee"`
	TradeAveragePrice float64       `json:"trade_avg_price"`
	MarginFrozen      float64       `json:"margin_frozen"`
	Profit            float64       `json:"profit"`
	RealProfit        float64       `json:"real_profit"`
	Status            uint64        `json:"status"`
	OrderSource       string        `json:"order_source"`
	FeeAsset          currency.Code `json:"fee_asset"`
	LiquidationType   types.Number  `json:"liquidation_type"`
	IsTPSL            types.Boolean `json:"is_tpsl"`
	CanceledSource    string        `json:"canceled_source"`
	SelfMatchPrevent  uint64        `json:"self_match_prevent"`
}

// FuturesOrderDetailsRequest holds the filters for a delivery order's details and fills
type FuturesOrderDetailsRequest struct {
	Symbol    currency.Code
	OrderID   uint64
	CreatedAt time.Time
	// OrderType names the order type: quotation, cancelledOrder, forcedLiquidation or deliveryOrder
	OrderType string
	PageIndex uint64
	PageSize  uint64
}

// FuturesOrderDetailsResponse holds a delivery order and a page of its fills
type FuturesOrderDetailsResponse struct {
	Symbol            currency.Code       `json:"symbol"`
	ContractType      string              `json:"contract_type"`
	ContractCode      string              `json:"contract_code"`
	LeverageRate      uint64              `json:"lever_rate"`
	Direction         string              `json:"direction"`
	Offset            string              `json:"offset"`
	Volume            float64             `json:"volume"`
	Price             float64             `json:"price"`
	CreatedAt         types.Time          `json:"created_at"`
	CanceledAt        types.Time          `json:"canceled_at"`
	OrderSource       string              `json:"order_source"`
	OrderPriceType    string              `json:"order_price_type"`
	MarginFrozen      float64             `json:"margin_frozen"`
	Profit            float64             `json:"profit"`
	RealProfit        float64             `json:"real_profit"`
	CanceledSource    string              `json:"canceled_source"`
	TotalPage         uint64              `json:"total_page"`
	CurrentPage       uint64              `json:"current_page"`
	TotalSize         uint64              `json:"total_size"`
	InstrumentPrice   float64             `json:"instrument_price"`
	FinalInterest     float64             `json:"final_interest"`
	AdjustValue       float64             `json:"adjust_value"`
	FeeAsset          currency.Code       `json:"fee_asset"`
	LiquidationType   types.Number        `json:"liquidation_type"`
	OrderID           uint64              `json:"order_id"`
	OrderIDString     string              `json:"order_id_str"`
	ClientOrderID     uint64              `json:"client_order_id"`
	TradeVolume       float64             `json:"trade_volume"`
	TradeTurnover     float64             `json:"trade_turnover"`
	Fee               float64             `json:"fee"`
	TradeAveragePrice float64             `json:"trade_avg_price"`
	Status            uint64              `json:"status"`
	OrderType         types.Number        `json:"order_type"`
	IsTPSL            types.Boolean       `json:"is_tpsl"`
	SelfMatchPrevent  uint64              `json:"self_match_prevent"`
	Trades            []FuturesOrderTrade `json:"trades"`
}

// FuturesOrderTrade holds a fill of a delivery order
type FuturesOrderTrade struct {
	ID            string     `json:"id"`
	TradeID       uint64     `json:"trade_id"`
	TradePrice    float64    `json:"trade_price"`
	TradeVolume   float64    `json:"trade_volume"`
	TradeTurnover float64    `json:"trade_turnover"`
	TradeFee      float64    `json:"trade_fee"`
	Role          string     `json:"role"`
	CreatedAt     types.Time `json:"created_at"`
	RealProfit    float64    `json:"real_profit"`
	Profit        float64    `json:"profit"`
}

// FuturesOpenOrdersResponse holds a page of an account's open delivery orders
type FuturesOpenOrdersResponse struct {
	Orders      []FuturesOrderInfoResponse `json:"orders"`
	TotalPage   uint64                     `json:"total_page"`
	CurrentPage uint64                     `json:"current_page"`
	TotalSize   uint64                     `json:"total_size"`
}

// FuturesOrderHistoryRequest holds the filters for an account's delivery order history
type FuturesOrderHistoryRequest struct {
	Symbol       currency.Code
	ContractCode currency.Pair
	// TradeType names the trade type, such as all, openLong or closeShort
	TradeType string
	// Type is all, for every order, or finishedStatus, for finished orders only
	Type string
	// OrderType names the order type, such as limit or opponent; empty for every type
	OrderType string
	// Statuses holds the order statuses to return; empty for every status
	Statuses  []order.Status
	StartTime time.Time
	EndTime   time.Time
	Direction string
	FromID    uint64
	Limit     uint64
}

// FuturesOrderHistoryResponse holds a delivery order from the account's order history
type FuturesOrderHistoryResponse struct {
	QueryID           uint64               `json:"query_id"`
	OrderID           uint64               `json:"order_id"`
	OrderIDString     string               `json:"order_id_str"`
	Symbol            currency.Code        `json:"symbol"`
	ContractCode      string               `json:"contract_code"`
	ContractType      string               `json:"contract_type"`
	LeverageRate      uint64               `json:"lever_rate"`
	Direction         string               `json:"direction"`
	Offset            string               `json:"offset"`
	Volume            float64              `json:"volume"`
	Price             float64              `json:"price"`
	CreateDate        types.Time           `json:"create_date"`
	UpdateTime        types.Time           `json:"update_time"`
	OrderSource       string               `json:"order_source"`
	OrderPriceType    LegacyOrderPriceType `json:"order_price_type"`
	MarginFrozen      float64              `json:"margin_frozen"`
	Profit            float64              `json:"profit"`
	RealProfit        float64              `json:"real_profit"`
	TradeVolume       float64              `json:"trade_volume"`
	TradeTurnover     float64              `json:"trade_turnover"`
	Fee               float64              `json:"fee"`
	TradeAveragePrice float64              `json:"trade_avg_price"`
	Status            uint64               `json:"status"`
	OrderType         uint64               `json:"order_type"`
	FeeAsset          currency.Code        `json:"fee_asset"`
	LiquidationType   types.Number         `json:"liquidation_type"`
	IsTPSL            types.Boolean        `json:"is_tpsl"`
	CanceledSource    string               `json:"canceled_source"`
	SelfMatchPrevent  uint64               `json:"self_match_prevent"`
}

// FuturesTradeHistoryRequest holds the filters for an account's delivery fills
type FuturesTradeHistoryRequest struct {
	Symbol       currency.Code
	ContractCode currency.Pair
	// TradeType names the trade type, such as all, openLong or closeShort
	TradeType string
	StartTime time.Time
	EndTime   time.Time
	Direction string
	FromID    uint64
	Limit     uint64
}

// FuturesTradeHistoryResponse holds a delivery fill from the account's trade history
type FuturesTradeHistoryResponse struct {
	QueryID          uint64        `json:"query_id"`
	ID               string        `json:"id"`
	MatchID          uint64        `json:"match_id"`
	OrderID          uint64        `json:"order_id"`
	OrderIDString    string        `json:"order_id_str"`
	Symbol           currency.Code `json:"symbol"`
	ContractType     string        `json:"contract_type"`
	ContractCode     string        `json:"contract_code"`
	Direction        string        `json:"direction"`
	Offset           string        `json:"offset"`
	TradeVolume      float64       `json:"trade_volume"`
	TradePrice       float64       `json:"trade_price"`
	TradeTurnover    float64       `json:"trade_turnover"`
	CreateDate       types.Time    `json:"create_date"`
	OffsetProfitLoss float64       `json:"offset_profitloss"`
	TradeFee         float64       `json:"trade_fee"`
	Role             string        `json:"role"`
	RealProfit       float64       `json:"real_profit"`
	FeeAsset         currency.Code `json:"fee_asset"`
	OrderSource      string        `json:"order_source"`
}

// FuturesTriggerOrderRequest holds a delivery trigger order; ContractCode, or Symbol and ContractType, choose the
// contract
type FuturesTriggerOrderRequest struct {
	ContractCode currency.Pair
	Symbol       currency.Code
	ContractType string
	// TriggerType is greaterOrEqual or smallerOrEqual
	TriggerType    string
	TriggerPrice   float64
	OrderPrice     float64
	OrderPriceType string
	Volume         float64
	Direction      string
	Offset         string
	LeverageRate   uint64
}

// FuturesTriggerOrderResponse holds the IDs of a delivery trigger order HTX accepted
type FuturesTriggerOrderResponse struct {
	OrderID       uint64 `json:"order_id"`
	OrderIDString string `json:"order_id_str"`
}

// FuturesTriggerOpenOrdersRequest holds the filters for an underlying's open delivery trigger orders
type FuturesTriggerOpenOrdersRequest struct {
	Symbol       currency.Code
	ContractCode currency.Pair
	// TradeType names the trade type, such as all, openLong or closeShort; empty for every type
	TradeType string
	PageIndex uint64
	PageSize  uint64
}

// FuturesTriggerOpenOrdersResponse holds a page of an account's open delivery trigger orders
type FuturesTriggerOpenOrdersResponse struct {
	Orders      []FuturesTriggerOpenOrder `json:"orders"`
	TotalPage   uint64                    `json:"total_page"`
	CurrentPage uint64                    `json:"current_page"`
	TotalSize   uint64                    `json:"total_size"`
}

// FuturesTriggerOpenOrder holds a delivery trigger order waiting for its trigger price
type FuturesTriggerOpenOrder struct {
	Symbol         currency.Code `json:"symbol"`
	ContractCode   string        `json:"contract_code"`
	ContractType   string        `json:"contract_type"`
	TriggerType    string        `json:"trigger_type"`
	Volume         float64       `json:"volume"`
	OrderType      uint64        `json:"order_type"`
	Direction      string        `json:"direction"`
	Offset         string        `json:"offset"`
	LeverageRate   uint64        `json:"lever_rate"`
	OrderID        uint64        `json:"order_id"`
	OrderIDString  string        `json:"order_id_str"`
	OrderSource    string        `json:"order_source"`
	TriggerPrice   float64       `json:"trigger_price"`
	OrderPrice     float64       `json:"order_price"`
	CreatedAt      types.Time    `json:"created_at"`
	OrderPriceType string        `json:"order_price_type"`
	Status         uint64        `json:"status"`
}

// FuturesTriggerOrderHistoryRequest holds the filters for an underlying's finished delivery trigger orders
type FuturesTriggerOrderHistoryRequest struct {
	Symbol       currency.Code
	ContractCode currency.Pair
	// TradeType names the trade type, such as all, openLong or closeShort
	TradeType string
	// Status is all, success, failed or cancelled
	Status string
	// CreateDate is the number of days to look back, from 1 to 90
	CreateDate uint64
	PageIndex  uint64
	PageSize   uint64
}

// FuturesTriggerOrderHistoryResponse holds a page of an account's finished delivery trigger orders
type FuturesTriggerOrderHistoryResponse struct {
	Orders      []FuturesTriggerHistoryOrder `json:"orders"`
	TotalPage   uint64                       `json:"total_page"`
	CurrentPage uint64                       `json:"current_page"`
	TotalSize   uint64                       `json:"total_size"`
}

// FuturesTriggerHistoryOrder holds a finished delivery trigger order and the order it placed
type FuturesTriggerHistoryOrder struct {
	Symbol        currency.Code `json:"symbol"`
	ContractCode  string        `json:"contract_code"`
	ContractType  string        `json:"contract_type"`
	TriggerType   string        `json:"trigger_type"`
	Volume        float64       `json:"volume"`
	OrderType     uint64        `json:"order_type"`
	Direction     string        `json:"direction"`
	Offset        string        `json:"offset"`
	LeverageRate  uint64        `json:"lever_rate"`
	OrderID       uint64        `json:"order_id"`
	OrderIDString string        `json:"order_id_str"`
	// RelationOrderID is the ID of the order the trigger placed, or -1 before it triggers
	RelationOrderID string     `json:"relation_order_id"`
	OrderPriceType  string     `json:"order_price_type"`
	Status          uint64     `json:"status"`
	OrderSource     string     `json:"order_source"`
	TriggerPrice    float64    `json:"trigger_price"`
	TriggeredPrice  float64    `json:"triggered_price"`
	OrderPrice      float64    `json:"order_price"`
	CreatedAt       types.Time `json:"created_at"`
	TriggeredAt     types.Time `json:"triggered_at"`
	OrderInsertAt   types.Time `json:"order_insert_at"`
	CanceledAt      types.Time `json:"canceled_at"`
	UpdateTime      types.Time `json:"update_time"`
	FailCode        uint64     `json:"fail_code"`
	FailReason      string     `json:"fail_reason"`
}

// futuresV3Response decodes a V3 history reply whose records are an array or, from older endpoints, a page object
type futuresV3Response[T, P any] struct {
	Records   futuresV3Records[T, P] `json:"data"`
	Timestamp types.Time             `json:"ts"`
}

// futuresV3Records decodes V3 history records as an array or as a page object
type futuresV3Records[T, P any] struct {
	Array *[]T
	Page  *P
}

// UnmarshalJSON accepts empty V3 results, record arrays and older page objects
func (r *futuresV3Records[T, P]) UnmarshalJSON(payload []byte) error {
	if isEmptyHTXData(payload) {
		return nil
	}
	if bytes.HasPrefix(bytes.TrimSpace(payload), []byte("[")) {
		return json.Unmarshal(payload, r.Array)
	}
	return json.Unmarshal(payload, r.Page)
}

// unmarshalV3FuturesResponse decodes a V3 history reply into its array or page form and its timestamp
func unmarshalV3FuturesResponse[T, P any](data []byte, timestamp *types.Time, arrayResponse *[]T, legacyResponse *P) error {
	response := futuresV3Response[T, P]{Records: futuresV3Records[T, P]{Array: arrayResponse, Page: legacyResponse}}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	*timestamp = response.Timestamp
	return nil
}

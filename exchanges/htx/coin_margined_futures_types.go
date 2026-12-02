package htx

import (
	"slices"
	"time"

	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

var (
	// swapOpenInterestPeriods are the periods HTX samples historical open interest over
	swapOpenInterestPeriods = []string{"60min", "4hour", "12hour", "1day"}
	// swapIndexKlinePeriods are the periods of HTX's premium index, estimated funding rate and basis candles, which
	// take a week as well as the periods of its contract candles
	swapIndexKlinePeriods = append(slices.Clone(validPeriods), "1week")
)

// SwapAdjustmentFactorResponse holds a coin-margined perpetual contract's adjustment factors by leverage rate
type SwapAdjustmentFactorResponse struct {
	Symbol       string                         `json:"symbol"`
	ContractCode string                         `json:"contract_code"`
	List         []SwapAdjustmentFactorLeverage `json:"list"`
}

// SwapAdjustmentFactorLeverage holds a leverage rate's adjustment factors by net position size
type SwapAdjustmentFactorLeverage struct {
	LeverageRate uint64                       `json:"lever_rate"`
	Ladders      []SwapAdjustmentFactorLadder `json:"ladders"`
}

// SwapAdjustmentFactorLadder holds the adjustment factor of a range of net position sizes
type SwapAdjustmentFactorLadder struct {
	Ladder      uint64  `json:"ladder"`
	MinimumSize float64 `json:"min_size"`
	// MaximumSize is zero on the top ladder, which HTX sends without a maximum
	MaximumSize  float64 `json:"max_size"`
	AdjustFactor float64 `json:"adjust_factor"`
}

// SwapHistoricalOpenInterestRequest holds a coin-margined perpetual contract and the open interest samples to get
type SwapHistoricalOpenInterestRequest struct {
	ContractCode currency.Pair
	// Period is one of 60min, 4hour, 12hour or 1day
	Period string
	// AmountType is cont to count contracts or cryptocurrency to count coins
	AmountType string
	// Size is between 1 and 200
	Size uint64
}

// SwapHistoricalOpenInterestResponse holds a coin-margined perpetual contract's past open interest, newest first
type SwapHistoricalOpenInterestResponse struct {
	Symbol       string                       `json:"symbol"`
	ContractCode string                       `json:"contract_code"`
	Tick         []SwapHistoricalOpenInterest `json:"tick"`
}

// SwapHistoricalOpenInterest holds a contract's open interest at one time
type SwapHistoricalOpenInterest struct {
	Volume float64 `json:"volume"`
	// AmountType is the unit of Volume: 1 for contracts, 2 for coins
	AmountType uint64     `json:"amount_type"`
	Timestamp  types.Time `json:"ts"`
}

// SwapEliteAccountRatioResponse holds the long/short ratio of a coin-margined perpetual contract's elite traders'
// accounts over time
type SwapEliteAccountRatioResponse struct {
	Symbol       string                  `json:"symbol"`
	ContractCode string                  `json:"contract_code"`
	List         []SwapEliteAccountRatio `json:"list"`
}

// SwapEliteAccountRatio holds the shares of elite traders' accounts net long, net short and locked at one time
type SwapEliteAccountRatio struct {
	BuyRatio    float64    `json:"buy_ratio"`
	SellRatio   float64    `json:"sell_ratio"`
	LockedRatio float64    `json:"locked_ratio"`
	Timestamp   types.Time `json:"ts"`
}

// SwapElitePositionRatioResponse holds the long/short ratio of a coin-margined perpetual contract's elite traders'
// positions over time
type SwapElitePositionRatioResponse struct {
	Symbol       string                   `json:"symbol"`
	ContractCode string                   `json:"contract_code"`
	List         []SwapElitePositionRatio `json:"list"`
}

// SwapElitePositionRatio holds the shares of elite traders' positions long and short at one time
type SwapElitePositionRatio struct {
	BuyRatio  float64    `json:"buy_ratio"`
	SellRatio float64    `json:"sell_ratio"`
	Timestamp types.Time `json:"ts"`
}

// SwapSystemStatusResponse holds the operations a coin-margined perpetual contract allows, each 1 when available
// and 0 when not
type SwapSystemStatusResponse struct {
	Symbol            string `json:"symbol"`
	ContractCode      string `json:"contract_code"`
	Open              uint64 `json:"open"`
	Close             uint64 `json:"close"`
	Cancel            uint64 `json:"cancel"`
	TransferIn        uint64 `json:"transfer_in"`
	TransferOut       uint64 `json:"transfer_out"`
	MasterTransferSub uint64 `json:"master_transfer_sub"`
	SubTransferMaster uint64 `json:"sub_transfer_master"`
}

// SwapFundingRateResponse holds a coin-margined perpetual contract's current funding rate
type SwapFundingRateResponse struct {
	Symbol       string        `json:"symbol"`
	ContractCode string        `json:"contract_code"`
	FeeAsset     currency.Code `json:"fee_asset"`
	FundingTime  types.Time    `json:"funding_time"`
	FundingRate  types.Number  `json:"funding_rate"`
	// EstimatedRate and NextFundingTime are deprecated, and HTX sends them null
	EstimatedRate   *types.Number `json:"estimated_rate"`
	NextFundingTime types.Time    `json:"next_funding_time"`
}

// SwapHistoricalFundingRatesResponse holds a page of a coin-margined perpetual contract's past funding rates
type SwapHistoricalFundingRatesResponse struct {
	TotalPage   uint64                      `json:"total_page"`
	CurrentPage uint64                      `json:"current_page"`
	TotalSize   uint64                      `json:"total_size"`
	Data        []SwapHistoricalFundingRate `json:"data"`
}

// SwapHistoricalFundingRate holds one of a contract's past funding rates
type SwapHistoricalFundingRate struct {
	Symbol       string        `json:"symbol"`
	ContractCode string        `json:"contract_code"`
	FeeAsset     currency.Code `json:"fee_asset"`
	FundingTime  types.Time    `json:"funding_time"`
	FundingRate  types.Number  `json:"funding_rate"`
	// RealizedRate is deprecated, and HTX sends it null
	RealizedRate        types.Number `json:"realized_rate"`
	AveragePremiumIndex types.Number `json:"avg_premium_index"`
}

// SwapLiquidationOrdersRequest holds a coin-margined perpetual contract and the filters for its liquidation orders
type SwapLiquidationOrdersRequest struct {
	ContractCode currency.Pair
	// TradeType is filled for every liquidation, closed for liquidated longs or open for liquidated shorts
	TradeType string
	StartTime time.Time
	EndTime   time.Time
	// Direction is next to page forwards from FromID or prev to page backwards
	Direction string
	FromID    uint64
}

// SwapLiquidationOrderResponse holds a coin-margined perpetual contract's liquidation order
type SwapLiquidationOrderResponse struct {
	QueryID      uint64     `json:"query_id"`
	Symbol       string     `json:"symbol"`
	ContractCode string     `json:"contract_code"`
	Direction    string     `json:"direction"`
	Offset       string     `json:"offset"`
	Volume       float64    `json:"volume"`
	Price        float64    `json:"price"`
	Amount       float64    `json:"amount"`
	CreatedAt    types.Time `json:"created_at"`
}

// SwapMarketResponse holds a coin-margined perpetual contract's specification
type SwapMarketResponse struct {
	Symbol         string     `json:"symbol"`
	ContractCode   string     `json:"contract_code"`
	ContractSize   float64    `json:"contract_size"`
	PriceTick      float64    `json:"price_tick"`
	DeliveryTime   types.Time `json:"delivery_time"`
	CreateDate     types.Time `json:"create_date"`
	ContractStatus uint64     `json:"contract_status"`
	SettlementDate types.Time `json:"settlement_date"`
	// SettlementPeriod is the number of hours between settlements
	SettlementPeriod types.Number `json:"settlement_period"`
	Labels           []string     `json:"labels"`
}

// SwapIndexPriceResponse holds a coin-margined perpetual contract's index price
type SwapIndexPriceResponse struct {
	ContractCode   string     `json:"contract_code"`
	IndexPrice     float64    `json:"index_price"`
	IndexTimestamp types.Time `json:"index_ts"`
}

// SwapPriceLimitResponse holds the highest buy and lowest sell prices allowed for a coin-margined perpetual contract
type SwapPriceLimitResponse struct {
	Symbol       string  `json:"symbol"`
	ContractCode string  `json:"contract_code"`
	HighLimit    float64 `json:"high_limit"`
	LowLimit     float64 `json:"low_limit"`
}

// SwapOpenInterestResponse holds a coin-margined perpetual contract's open interest and 24-hour trading volume
type SwapOpenInterestResponse struct {
	Symbol        string  `json:"symbol"`
	ContractCode  string  `json:"contract_code"`
	Volume        float64 `json:"volume"`
	Amount        float64 `json:"amount"`
	TradeAmount   float64 `json:"trade_amount"`
	TradeVolume   float64 `json:"trade_volume"`
	TradeTurnover float64 `json:"trade_turnover"`
}

// SwapMarketDepthResponse holds a perpetual contract's order book, each level a price and an amount of contracts
type SwapMarketDepthResponse struct {
	Asks      [][]float64 `json:"asks"`
	Bids      [][]float64 `json:"bids"`
	Channel   string      `json:"ch"`
	ID        uint64      `json:"id"`
	MRID      uint64      `json:"mrid"`
	Timestamp types.Time  `json:"ts"`
	Version   uint64      `json:"version"`
}

// SwapKlineRequest holds a coin-margined perpetual contract and its candles to get: the last Size candles, or those
// from StartTime to EndTime
type SwapKlineRequest struct {
	ContractCode currency.Pair
	Period       string
	// Size is at most 2000, and HTX returns 150 candles when it is zero
	Size      uint64
	StartTime time.Time
	EndTime   time.Time
}

// SwapMarketOverviewResponse holds a perpetual contract's market over the last 24 hours, with its best bid and ask
type SwapMarketOverviewResponse struct {
	ID            uint64       `json:"id"`
	Amount        types.Number `json:"amount"`
	Ask           []float64    `json:"ask"`
	Bid           []float64    `json:"bid"`
	Close         types.Number `json:"close"`
	Count         uint64       `json:"count"`
	High          types.Number `json:"high"`
	Low           types.Number `json:"low"`
	Open          types.Number `json:"open"`
	Timestamp     types.Time   `json:"ts"`
	Volume        types.Number `json:"vol"`
	TradeTurnover types.Number `json:"trade_turnover"`
}

// SwapLastTradeResponse holds the latest trades of a coin-margined perpetual contract, or of every contract
type SwapLastTradeResponse struct {
	Data      []SwapLastTrade `json:"data"`
	ID        uint64          `json:"id"`
	Timestamp types.Time      `json:"ts"`
}

// SwapLastTrade holds one of the latest trades, its amount in contracts and its quantity in coins
type SwapLastTrade struct {
	ID           uint64       `json:"id"`
	Price        types.Number `json:"price"`
	Amount       types.Number `json:"amount"`
	Quantity     types.Number `json:"quantity"`
	Direction    string       `json:"direction"`
	Timestamp    types.Time   `json:"ts"`
	ContractCode string       `json:"contract_code"`
}

// SwapTradeBatchResponse holds the trades a perpetual contract matched together
type SwapTradeBatchResponse struct {
	ID        uint64      `json:"id"`
	Timestamp types.Time  `json:"ts"`
	Data      []SwapTrade `json:"data"`
}

// SwapTrade holds a matched trade, its amount in contracts and its quantity in coins
type SwapTrade struct {
	ID        uint64     `json:"id"`
	Price     float64    `json:"price"`
	Amount    float64    `json:"amount"`
	Quantity  float64    `json:"quantity"`
	Direction string     `json:"direction"`
	Timestamp types.Time `json:"ts"`
}

// SwapIndexKlineResponse holds a candle of a coin-margined perpetual contract's premium index or estimated funding
// rate, whose volumes HTX sends as zero
type SwapIndexKlineResponse struct {
	// ID is the candle's start time
	ID     types.Time   `json:"id"`
	Volume types.Number `json:"vol"`
	Count  types.Number `json:"count"`
	Open   types.Number `json:"open"`
	Close  types.Number `json:"close"`
	Low    types.Number `json:"low"`
	High   types.Number `json:"high"`
	Amount types.Number `json:"amount"`
}

// SwapBasisRequest holds a coin-margined perpetual contract and the basis samples to get
type SwapBasisRequest struct {
	ContractCode currency.Pair
	Period       string
	// BasisPriceType is open, close, high, low or average, and HTX uses open when it is empty
	BasisPriceType string
	// Size is between 1 and 2000
	Size uint64
}

// SwapBasisResponse holds a coin-margined perpetual contract's basis over one period
type SwapBasisResponse struct {
	// ID is the period's start time
	ID            types.Time   `json:"id"`
	ContractPrice types.Number `json:"contract_price"`
	IndexPrice    types.Number `json:"index_price"`
	Basis         types.Number `json:"basis"`
	BasisRate     types.Number `json:"basis_rate"`
}

// SwapAccountResponse holds a coin-margined perpetual account's margin and risk in one contract
type SwapAccountResponse struct {
	Symbol            currency.Code `json:"symbol"`
	ContractCode      string        `json:"contract_code"`
	MarginBalance     float64       `json:"margin_balance"`
	MarginStatic      float64       `json:"margin_static"`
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
}

// SwapPositionResponse holds a coin-margined perpetual position
type SwapPositionResponse struct {
	Symbol           string       `json:"symbol"`
	ContractCode     string       `json:"contract_code"`
	Volume           float64      `json:"volume"`
	Available        float64      `json:"available"`
	Frozen           float64      `json:"frozen"`
	CostOpen         float64      `json:"cost_open"`
	CostHold         float64      `json:"cost_hold"`
	ProfitUnreal     float64      `json:"profit_unreal"`
	ProfitRate       float64      `json:"profit_rate"`
	Profit           float64      `json:"profit"`
	PositionMargin   float64      `json:"position_margin"`
	LeverageRate     uint64       `json:"lever_rate"`
	Direction        string       `json:"direction"`
	LastPrice        float64      `json:"last_price"`
	ADLRiskPercent   types.Number `json:"adl_risk_percent"`
	LiquidationPrice types.Number `json:"liq_px"`
	NewRiskRate      types.Number `json:"new_risk_rate"`
	TradePartition   string       `json:"trade_partition"`
}

// SwapAccountPositionResponse holds a coin-margined perpetual account's margin and risk in one contract, with its
// positions there
type SwapAccountPositionResponse struct {
	SwapAccountResponse
	Positions []SwapPositionResponse `json:"positions"`
}

// SwapSubAccountAssetsResponse holds a sub-account's coin-margined perpetual margin by contract
type SwapSubAccountAssetsResponse struct {
	SubUID uint64                `json:"sub_uid"`
	List   []SwapSubAccountAsset `json:"list"`
}

// SwapSubAccountAsset holds a sub-account's margin and risk in one contract
type SwapSubAccountAsset struct {
	Symbol           string  `json:"symbol"`
	ContractCode     string  `json:"contract_code"`
	MarginBalance    float64 `json:"margin_balance"`
	LiquidationPrice float64 `json:"liquidation_price"`
	RiskRate         float64 `json:"risk_rate"`
	QueryID          uint64  `json:"query_id"`
}

// SwapFinancialRecordsRequest holds a coin-margined perpetual contract and the filters for its financial records;
// StartTime and EndTime, when set, span at most 48 hours
type SwapFinancialRecordsRequest struct {
	ContractCode currency.Pair
	// Type holds the record types to get, separated by commas, or is empty for every type
	Type      string
	StartTime time.Time
	EndTime   time.Time
	FromID    uint64
	Limit     uint64
}

// SwapFinancialRecordResponse holds a coin-margined perpetual account's financial record
type SwapFinancialRecordResponse struct {
	QueryID      uint64     `json:"query_id"`
	ID           uint64     `json:"id"`
	Timestamp    types.Time `json:"ts"`
	Symbol       string     `json:"symbol"`
	ContractCode string     `json:"contract_code"`
	Type         uint64     `json:"type"`
	Amount       float64    `json:"amount"`
}

// SwapSettlementRecordsRequest holds a coin-margined perpetual contract and the page of its settlement records to get
type SwapSettlementRecordsRequest struct {
	ContractCode currency.Pair
	StartTime    time.Time
	EndTime      time.Time
	PageIndex    uint64
	PageSize     uint64
}

// SwapSettlementRecordsResponse holds a page of a coin-margined perpetual account's settlement records, newest first
type SwapSettlementRecordsResponse struct {
	TotalPage         uint64                 `json:"total_page"`
	CurrentPage       uint64                 `json:"current_page"`
	TotalSize         uint64                 `json:"total_size"`
	SettlementRecords []SwapSettlementRecord `json:"settlement_records"`
}

// SwapSettlementRecord holds an account's settlement in one contract
type SwapSettlementRecord struct {
	Symbol               string                   `json:"symbol"`
	ContractCode         string                   `json:"contract_code"`
	MarginBalanceInitial float64                  `json:"margin_balance_init"`
	MarginBalance        float64                  `json:"margin_balance"`
	SettlementProfitReal float64                  `json:"settlement_profit_real"`
	SettlementTime       types.Time               `json:"settlement_time"`
	Clawback             float64                  `json:"clawback"`
	FundingFee           float64                  `json:"funding_fee"`
	OffsetProfitLoss     float64                  `json:"offset_profitloss"`
	Fee                  float64                  `json:"fee"`
	FeeAsset             currency.Code            `json:"fee_asset"`
	Positions            []SwapSettlementPosition `json:"positions"`
}

// SwapSettlementPosition holds a position as a settlement found it
type SwapSettlementPosition struct {
	Symbol                 string  `json:"symbol"`
	ContractCode           string  `json:"contract_code"`
	Direction              string  `json:"direction"`
	Volume                 float64 `json:"volume"`
	CostOpen               float64 `json:"cost_open"`
	CostHoldPrevious       float64 `json:"cost_hold_pre"`
	CostHold               float64 `json:"cost_hold"`
	SettlementProfitUnreal float64 `json:"settlement_profit_unreal"`
	SettlementPrice        float64 `json:"settlement_price"`
	SettlementType         string  `json:"settlement_type"`
}

// SwapAvailableLeverageResponse holds the leverage rates available for a coin-margined perpetual contract
type SwapAvailableLeverageResponse struct {
	ContractCode string `json:"contract_code"`
	// AvailableLevelRate holds the available leverage rates, separated by commas
	AvailableLevelRate string `json:"available_level_rate"`
}

// SwapOrderLimitResponse holds the largest orders of an order price type allowed for coin-margined perpetual
// contracts
type SwapOrderLimitResponse struct {
	OrderPriceType string           `json:"order_price_type"`
	List           []SwapOrderLimit `json:"list"`
}

// SwapOrderLimit holds the largest opening and closing orders allowed for a contract
type SwapOrderLimit struct {
	Symbol       string  `json:"symbol"`
	ContractCode string  `json:"contract_code"`
	OpenLimit    float64 `json:"open_limit"`
	CloseLimit   float64 `json:"close_limit"`
}

// SwapTradingFeeResponse holds a coin-margined perpetual contract's maker and taker fee rates
type SwapTradingFeeResponse struct {
	Symbol        string        `json:"symbol"`
	ContractCode  string        `json:"contract_code"`
	FeeAsset      currency.Code `json:"fee_asset"`
	OpenMakerFee  types.Number  `json:"open_maker_fee"`
	OpenTakerFee  types.Number  `json:"open_taker_fee"`
	CloseMakerFee types.Number  `json:"close_maker_fee"`
	CloseTakerFee types.Number  `json:"close_taker_fee"`
}

// SwapTransferLimitResponse holds the limits on transfers into and out of a coin-margined perpetual contract
type SwapTransferLimitResponse struct {
	Symbol                     string  `json:"symbol"`
	ContractCode               string  `json:"contract_code"`
	TransferInMaximumEach      float64 `json:"transfer_in_max_each"`
	TransferInMinimumEach      float64 `json:"transfer_in_min_each"`
	TransferOutMaximumEach     float64 `json:"transfer_out_max_each"`
	TransferOutMinimumEach     float64 `json:"transfer_out_min_each"`
	TransferInMaximumDaily     float64 `json:"transfer_in_max_daily"`
	TransferOutMaximumDaily    float64 `json:"transfer_out_max_daily"`
	NetTransferInMaximumDaily  float64 `json:"net_transfer_in_max_daily"`
	NetTransferOutMaximumDaily float64 `json:"net_transfer_out_max_daily"`
}

// SwapPositionLimitResponse holds the largest long and short positions allowed in a coin-margined perpetual contract
type SwapPositionLimitResponse struct {
	Symbol       string  `json:"symbol"`
	ContractCode string  `json:"contract_code"`
	BuyLimit     float64 `json:"buy_limit"`
	SellLimit    float64 `json:"sell_limit"`
}

// SwapMasterSubTransferRequest holds a transfer of a coin-margined perpetual contract's margin between the master
// account and a sub-account
type SwapMasterSubTransferRequest struct {
	ContractCode currency.Pair
	SubUID       uint64
	Amount       float64
	// Type is master_to_sub or sub_to_master
	Type string
	// ClientOrderID is optional, and HTX takes it at most once a transfer direction in eight hours
	ClientOrderID uint64
}

// SwapMasterSubTransferResponse holds the IDs of a transfer between the master account and a sub-account
type SwapMasterSubTransferResponse struct {
	OrderID       string `json:"order_id"`
	ClientOrderID uint64 `json:"client_order_id"`
}

// SwapMasterSubTransferRecordsRequest holds a coin-margined perpetual contract and the page of its transfers between
// the master account and sub-accounts to get
type SwapMasterSubTransferRecordsRequest struct {
	ContractCode currency.Pair
	// TransferType is master_to_sub or sub_to_master, or is empty for both
	TransferType string
	// CreateDate is the number of days to look back, between 1 and 90
	CreateDate uint64
	PageIndex  uint64
	PageSize   uint64
}

// SwapMasterSubTransferRecordsResponse holds a page of transfers between the master account and sub-accounts
type SwapMasterSubTransferRecordsResponse struct {
	TotalPage      uint64                        `json:"total_page"`
	CurrentPage    uint64                        `json:"current_page"`
	TotalSize      uint64                        `json:"total_size"`
	TransferRecord []SwapMasterSubTransferRecord `json:"transfer_record"`
}

// SwapMasterSubTransferRecord holds a transfer between the master account and a sub-account
type SwapMasterSubTransferRecord struct {
	ID           uint64     `json:"id"`
	Timestamp    types.Time `json:"ts"`
	Symbol       string     `json:"symbol"`
	ContractCode string     `json:"contract_code"`
	// SubUID is a sub-account's UID, which HTX sends quoted here
	SubUID         string `json:"sub_uid"`
	SubAccountName string `json:"sub_account_name"`
	// TransferType is 34 for a transfer to the sub-account or 35 for one from it
	TransferType uint64  `json:"transfer_type"`
	Amount       float64 `json:"amount"`
}

// SwapOrderRequest holds a coin-margined perpetual order; HTX ignores Price for opponent and optimal orders
type SwapOrderRequest struct {
	ContractCode currency.Pair
	// ClientOrderID is optional, and HTX takes it as a number between 1 and 9223372036854775807
	ClientOrderID string
	Price         float64
	// Volume is a number of contracts
	Volume float64
	// Direction is buy or sell
	Direction string
	// Offset is open or close
	Offset         string
	LeverageRate   float64
	OrderPriceType string
}

// SwapOrderResponse holds the IDs of a coin-margined perpetual order placed
type SwapOrderResponse struct {
	OrderID       uint64 `json:"order_id"`
	OrderIDString string `json:"order_id_str"`
	ClientOrderID uint64 `json:"client_order_id"`
}

// SwapBatchOrderRequest holds between 1 and 10 coin-margined perpetual orders to place together
type SwapBatchOrderRequest struct {
	Orders []SwapOrderRequest
}

// SwapBatchOrderResponse holds the orders of a batch HTX placed and rejected, each by its index in the batch
type SwapBatchOrderResponse struct {
	Errors  []BatchOrderError   `json:"errors"`
	Success []BatchOrderSuccess `json:"success"`
}

// BatchOrderError holds an order HTX rejected from a batch
type BatchOrderError struct {
	ErrorCode    uint64 `json:"err_code"`
	ErrorMessage string `json:"err_msg"`
	Index        uint64 `json:"index"`
}

// BatchOrderSuccess holds an order HTX placed from a batch
type BatchOrderSuccess struct {
	Index         uint64 `json:"index"`
	OrderID       uint64 `json:"order_id"`
	OrderIDString string `json:"order_id_str"`
	ClientOrderID uint64 `json:"client_order_id"`
}

// SwapCancelOrdersResponse holds the orders or trigger orders HTX cancelled and failed to cancel
type SwapCancelOrdersResponse struct {
	Errors []SwapCancelOrderError `json:"errors"`
	// Successes holds the IDs of the orders cancelled, separated by commas
	Successes string `json:"successes"`
}

// SwapCancelOrderError holds an order HTX failed to cancel
type SwapCancelOrderError struct {
	OrderID      string `json:"order_id"`
	ErrorCode    uint64 `json:"err_code"`
	ErrorMessage string `json:"err_msg"`
}

// SwitchCoinMarginedLeverageRequest holds the leverage rate to switch a coin-margined perpetual contract to
type SwitchCoinMarginedLeverageRequest struct {
	ContractCode string `json:"contract_code"`
	LeverageRate uint64 `json:"lever_rate"`
}

// SwitchCoinMarginedLeverageResponse holds the leverage rate a coin-margined perpetual contract switched to
type SwitchCoinMarginedLeverageResponse struct {
	ContractCode string `json:"contract_code"`
	LeverageRate uint64 `json:"lever_rate"`
}

// SwapOrderInfoResponse holds a coin-margined perpetual order
type SwapOrderInfoResponse struct {
	Symbol            string        `json:"symbol"`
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
	CancelledAt       types.Time    `json:"canceled_at"`
	TradeVolume       float64       `json:"trade_volume"`
	TradeTurnover     float64       `json:"trade_turnover"`
	Fee               float64       `json:"fee"`
	FeeAsset          currency.Code `json:"fee_asset"`
	TradeAveragePrice float64       `json:"trade_avg_price"`
	MarginFrozen      float64       `json:"margin_frozen"`
	Profit            float64       `json:"profit"`
	RealProfit        float64       `json:"real_profit"`
	Status            uint64        `json:"status"`
	OrderSource       string        `json:"order_source"`
	LiquidationType   types.Number  `json:"liquidation_type"`
	IsTPSL            uint64        `json:"is_tpsl"`
	CancelledSource   string        `json:"canceled_source"`
	SelfMatchPrevent  uint64        `json:"self_match_prevent"`
}

// SwapOrderDetailsRequest holds the coin-margined perpetual order to get the details and trades of
type SwapOrderDetailsRequest struct {
	ContractCode currency.Pair
	OrderID      string
	// CreatedAt, with OrderType, lets HTX find cancelled orders up to 6 hours old rather than 2
	CreatedAt time.Time
	// OrderType is quotation, cancelledOrder, forcedLiquidation or deliveryOrder, or is empty for any
	OrderType string
	PageIndex uint64
	PageSize  uint64
}

// SwapOrderDetailResponse holds a coin-margined perpetual order with a page of its trades
type SwapOrderDetailResponse struct {
	Symbol            string                 `json:"symbol"`
	ContractCode      string                 `json:"contract_code"`
	LeverageRate      uint64                 `json:"lever_rate"`
	Direction         string                 `json:"direction"`
	Offset            string                 `json:"offset"`
	Volume            float64                `json:"volume"`
	Price             float64                `json:"price"`
	CreatedAt         types.Time             `json:"created_at"`
	CancelledAt       types.Time             `json:"canceled_at"`
	OrderSource       string                 `json:"order_source"`
	OrderPriceType    string                 `json:"order_price_type"`
	MarginFrozen      float64                `json:"margin_frozen"`
	Profit            float64                `json:"profit"`
	RealProfit        float64                `json:"real_profit"`
	TotalPage         uint64                 `json:"total_page"`
	CurrentPage       uint64                 `json:"current_page"`
	TotalSize         uint64                 `json:"total_size"`
	InstrumentPrice   float64                `json:"instrument_price"`
	FinalInterest     float64                `json:"final_interest"`
	AdjustValue       float64                `json:"adjust_value"`
	Fee               float64                `json:"fee"`
	FeeAsset          currency.Code          `json:"fee_asset"`
	LiquidationType   types.Number           `json:"liquidation_type"`
	OrderID           uint64                 `json:"order_id"`
	OrderIDString     string                 `json:"order_id_str"`
	ClientOrderID     uint64                 `json:"client_order_id"`
	OrderType         types.Number           `json:"order_type"`
	Status            uint64                 `json:"status"`
	TradeAveragePrice float64                `json:"trade_avg_price"`
	TradeTurnover     float64                `json:"trade_turnover"`
	TradeVolume       float64                `json:"trade_volume"`
	IsTPSL            uint64                 `json:"is_tpsl"`
	CancelledSource   string                 `json:"canceled_source"`
	Trades            []SwapOrderDetailTrade `json:"trades"`
}

// SwapOrderDetailTrade holds one of an order's trades
type SwapOrderDetailTrade struct {
	TradeID          uint64        `json:"trade_id"`
	ID               string        `json:"id"`
	TradePrice       float64       `json:"trade_price"`
	TradeVolume      float64       `json:"trade_volume"`
	TradeTurnover    float64       `json:"trade_turnover"`
	TradeFee         float64       `json:"trade_fee"`
	FeeAsset         currency.Code `json:"fee_asset"`
	Role             string        `json:"role"`
	CreatedAt        types.Time    `json:"created_at"`
	Profit           float64       `json:"profit"`
	RealProfit       float64       `json:"real_profit"`
	SelfMatchPrevent uint64        `json:"self_match_prevent"`
}

// SwapOpenOrdersResponse holds a page of a coin-margined perpetual contract's open orders
type SwapOpenOrdersResponse struct {
	Orders      []SwapOpenOrder `json:"orders"`
	TotalPage   uint64          `json:"total_page"`
	CurrentPage uint64          `json:"current_page"`
	TotalSize   uint64          `json:"total_size"`
}

// SwapOpenOrder holds an open coin-margined perpetual order
type SwapOpenOrder struct {
	Symbol            string        `json:"symbol"`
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
	UpdateTime        types.Time    `json:"update_time"`
	CancelledAt       types.Time    `json:"canceled_at"`
	TradeVolume       float64       `json:"trade_volume"`
	TradeTurnover     float64       `json:"trade_turnover"`
	Fee               float64       `json:"fee"`
	FeeAsset          currency.Code `json:"fee_asset"`
	TradeAveragePrice float64       `json:"trade_avg_price"`
	MarginFrozen      float64       `json:"margin_frozen"`
	Profit            float64       `json:"profit"`
	RealProfit        float64       `json:"real_profit"`
	Status            uint64        `json:"status"`
	OrderSource       string        `json:"order_source"`
	LiquidationType   types.Number  `json:"liquidation_type"`
	IsTPSL            uint64        `json:"is_tpsl"`
	CancelledSource   string        `json:"canceled_source"`
	SelfMatchPrevent  uint64        `json:"self_match_prevent"`
}

// SwapOrderHistoryRequest holds a coin-margined perpetual contract and the filters for its order history; StartTime
// and EndTime, when set, span at most 48 hours
type SwapOrderHistoryRequest struct {
	ContractCode currency.Pair
	// TradeType is all, openLong, openShort, closeShort, closeLong, liquidateLong, liquidateShort, deliveryLong,
	// deliveryShort, reduceLong or reduceShort, and all when it is empty
	TradeType string
	// Type is all or finishedStatus, and all when it is empty
	Type      string
	Statuses  []order.Status
	StartTime time.Time
	EndTime   time.Time
	FromID    uint64
	Limit     uint64
}

// SwapOrderHistoryResponse holds a coin-margined perpetual order from the order history
type SwapOrderHistoryResponse struct {
	QueryID           uint64               `json:"query_id"`
	OrderID           uint64               `json:"order_id"`
	OrderIDString     string               `json:"order_id_str"`
	Symbol            string               `json:"symbol"`
	ContractCode      string               `json:"contract_code"`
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
	IsTPSL            uint64               `json:"is_tpsl"`
	CancelledSource   string               `json:"canceled_source"`
	SelfMatchPrevent  uint64               `json:"self_match_prevent"`
}

// SwapTradeHistoryRequest holds a coin-margined perpetual contract and the filters for its trade history; StartTime
// and EndTime, when set, span at most 48 hours
type SwapTradeHistoryRequest struct {
	ContractCode currency.Pair
	// TradeType is all, openLong, openShort, closeShort, closeLong, liquidateLong or liquidateShort, and all when it is
	// empty
	TradeType string
	StartTime time.Time
	EndTime   time.Time
	FromID    uint64
	Limit     uint64
}

// SwapTradeHistoryResponse holds a coin-margined perpetual trade from the account's trade history
type SwapTradeHistoryResponse struct {
	QueryID          uint64        `json:"query_id"`
	ID               string        `json:"id"`
	MatchID          uint64        `json:"match_id"`
	OrderID          uint64        `json:"order_id"`
	OrderIDString    string        `json:"order_id_str"`
	Symbol           string        `json:"symbol"`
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

// SwapLightningCloseOrderRequest holds a coin-margined perpetual position to close at the best prices of up to 30
// levels of the order book
type SwapLightningCloseOrderRequest struct {
	ContractCode currency.Pair
	// Volume is a number of contracts
	Volume float64
	// Direction is buy to close a short position or sell to close a long one
	Direction string
	// ClientOrderID is optional, at most 9223372036854775807
	ClientOrderID uint64
	// OrderPriceType is lightning, lightning_fok or lightning_ioc, and HTX uses lightning when it is empty
	OrderPriceType string
}

// SwapTriggerOrderRequest holds a coin-margined perpetual trigger order
type SwapTriggerOrderRequest struct {
	ContractCode currency.Pair
	// TriggerType is greaterOrEqual or smallerOrEqual, comparing TriggerPrice with the latest price
	TriggerType  string
	TriggerPrice float64
	OrderPrice   float64
	// OrderPriceType is limit, optimal_5, optimal_10 or optimal_20
	OrderPriceType string
	// Volume is a number of contracts
	Volume       float64
	Direction    string
	Offset       string
	LeverageRate float64
}

// SwapTriggerOrderResponse holds the IDs of a coin-margined perpetual trigger order placed
type SwapTriggerOrderResponse struct {
	OrderID       uint64 `json:"order_id"`
	OrderIDString string `json:"order_id_str"`
}

// SwapTriggerOrderHistoryRequest holds a coin-margined perpetual contract and the page of its finished trigger orders
// to get
type SwapTriggerOrderHistoryRequest struct {
	ContractCode currency.Pair
	// Status holds the trigger order states to get, separated by commas: 0 for every finished state, 4 for placed, 5
	// for failed and 6 for cancelled
	Status string
	// TradeType is all, openLong, openShort, closeShort or closeLong
	TradeType string
	// CreateDate is the number of days to look back, between 1 and 90
	CreateDate uint64
	PageIndex  uint64
	PageSize   uint64
}

// SwapTriggerOrderHistoryResponse holds a page of a coin-margined perpetual contract's finished trigger orders
type SwapTriggerOrderHistoryResponse struct {
	Orders      []SwapTriggerOrder `json:"orders"`
	TotalPage   uint64             `json:"total_page"`
	CurrentPage uint64             `json:"current_page"`
	TotalSize   uint64             `json:"total_size"`
}

// SwapTriggerOrder holds a finished trigger order
type SwapTriggerOrder struct {
	Symbol        string  `json:"symbol"`
	ContractCode  string  `json:"contract_code"`
	TriggerType   string  `json:"trigger_type"`
	Volume        float64 `json:"volume"`
	OrderType     uint64  `json:"order_type"`
	Direction     string  `json:"direction"`
	Offset        string  `json:"offset"`
	LeverageRate  uint64  `json:"lever_rate"`
	OrderID       uint64  `json:"order_id"`
	OrderIDString string  `json:"order_id_str"`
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
	CancelledAt     types.Time `json:"canceled_at"`
	UpdateTime      types.Time `json:"update_time"`
	FailCode        uint64     `json:"fail_code"`
	FailReason      string     `json:"fail_reason"`
}

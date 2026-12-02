package htx

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
)

const (
	// pageDirectionNext asks HTX's paged endpoints for records after the cursor, oldest first
	pageDirectionNext = "next"
	// futuresHistoryAll selects every trade type, and every order rather than finished ones only, in a history request
	futuresHistoryAll = "all"
	// futuresHistoryWindowMaximum is the longest window HTX's V3 delivery history endpoints search
	futuresHistoryWindowMaximum = 48 * time.Hour
	// futuresMarketHistoryMaximum is the most candles or trades a delivery market history request returns
	futuresMarketHistoryMaximum = 2000
	// deliveryAliasRefreshInterval bounds how often a delivered contract that HTX still lists under its alias is
	// fetched again while HTX rolls its contracts over
	deliveryAliasRefreshInterval = time.Minute
)

// tradableDeliveryContractStatuses are the statuses of delivery contracts that trade: listed, and settling or settled
// as HTX settles every contract daily
var tradableDeliveryContractStatuses = []uint64{1, 5, 7}

// aliasContract is the dated contract a delivery alias stands for
type aliasContract struct {
	expiry   currency.Code
	delivery time.Time
}

// FuturesGetContractInfo gets delivery contracts' size, price tick and lifecycle; symbol, contractType and code each
// narrow the contracts returned when set
func (e *Exchange) FuturesGetContractInfo(ctx context.Context, symbol currency.Code, contractType string, code currency.Pair) ([]FuturesContractInfoResponse, error) {
	params, err := e.futuresContractParams(symbol, contractType, code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesContractInfoResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_contract_info", params), &resp)
	return resp.Data, err
}

// FuturesIndexPriceInfo gets the index price of an underlying, or of every underlying when symbol is empty
func (e *Exchange) FuturesIndexPriceInfo(ctx context.Context, symbol currency.Code) ([]FuturesIndexPriceResponse, error) {
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesIndexPriceResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_index", params), &resp)
	return resp.Data, err
}

// FuturesContractPriceLimitations gets the highest buy and lowest sell prices delivery contracts allow; symbol,
// contractType and code each narrow the contracts returned when set
func (e *Exchange) FuturesContractPriceLimitations(ctx context.Context, symbol currency.Code, contractType string, code currency.Pair) ([]FuturesPriceLimitResponse, error) {
	params, err := e.futuresContractParams(symbol, contractType, code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesPriceLimitResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_price_limit", params), &resp)
	return resp.Data, err
}

// FuturesContractOpenInterest gets delivery contracts' open interest; symbol, contractType and code each narrow the
// contracts returned when set, and code may be an alias such as BTC-CW
func (e *Exchange) FuturesContractOpenInterest(ctx context.Context, symbol currency.Code, contractType string, code currency.Pair) ([]FuturesOpenInterestResponse, error) {
	params, err := e.futuresContractParams(symbol, contractType, currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	if !code.IsEmpty() {
		if code, err = e.resolveDeliveryAlias(ctx, code); err != nil {
			return nil, err
		}
		codeValue, err := e.formatFuturesPair(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	var resp DataResponse[[]FuturesOpenInterestResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_open_interest", params), &resp)
	return resp.Data, err
}

// FuturesGetEstimatedDeliveryPrice gets an underlying's estimated delivery price
func (e *Exchange) FuturesGetEstimatedDeliveryPrice(ctx context.Context, symbol currency.Code) (*FuturesEstimatedDeliveryPriceResponse, error) {
	if symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesEstimatedDeliveryPriceResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_delivery_price", params), &resp)
	return resp.Data, err
}

// FuturesGetMarketDepth gets a delivery contract's order book; symbol is an alias such as BTC-CW or a contract code
// such as BTC-261127, and dataType sets the depth and price aggregation, such as step0
func (e *Exchange) FuturesGetMarketDepth(ctx context.Context, symbol currency.Pair, dataType string) (*FuturesMarketDepthResponse, error) {
	symbolValue, err := e.formatFuturesPair(symbol)
	if err != nil {
		return nil, err
	}
	if dataType == "" {
		return nil, errDepthTypeUnset
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	params.Set("type", dataType)
	var resp TickResponse[*FuturesMarketDepthResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/market/depth", params), &resp)
	return resp.Tick, err
}

// FuturesGetKline gets a delivery contract's candles
func (e *Exchange) FuturesGetKline(ctx context.Context, req *FuturesKlineRequest) ([]FuturesKlineResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbolValue, err := e.formatFuturesPair(req.Symbol)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validFuturesPeriods, req.Period) {
		return nil, common.ErrInvalidPeriod
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	params.Set("period", req.Period)
	if req.Size != 0 {
		params.Set("size", strconv.FormatUint(req.Size, 10))
	}
	if !req.StartTime.IsZero() || !req.EndTime.IsZero() {
		if err := common.StartEndTimeCheck(req.StartTime, req.EndTime); err != nil {
			return nil, err
		}
		params.Set("from", strconv.FormatInt(req.StartTime.Unix(), 10))
		params.Set("to", strconv.FormatInt(req.EndTime.Unix(), 10))
	}
	var resp DataResponse[[]FuturesKlineResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/market/history/kline", params), &resp)
	return resp.Data, err
}

// FuturesGetMarketOverview gets a delivery contract's rolling 24 hour summary and its best bid and ask
func (e *Exchange) FuturesGetMarketOverview(ctx context.Context, symbol currency.Pair) (*FuturesMarketOverviewResponse, error) {
	symbolValue, err := e.formatFuturesPair(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	var resp TickResponse[*FuturesMarketOverviewResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/market/detail/merged", params), &resp)
	return resp.Tick, err
}

// FuturesLastTrade gets a delivery contract's latest trades
func (e *Exchange) FuturesLastTrade(ctx context.Context, symbol currency.Pair) (*FuturesTradeBatchResponse, error) {
	symbolValue, err := e.formatFuturesPair(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	var resp TickResponse[*FuturesTradeBatchResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/market/trade", params), &resp)
	return resp.Tick, err
}

// FuturesRequestPublicBatchTrades gets a delivery contract's recent trades, between 1 and 2000 of them
func (e *Exchange) FuturesRequestPublicBatchTrades(ctx context.Context, symbol currency.Pair, size uint64) ([]FuturesTradeBatchResponse, error) {
	symbolValue, err := e.formatFuturesPair(symbol)
	if err != nil {
		return nil, err
	}
	if size == 0 || size > futuresMarketHistoryMaximum {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, futuresMarketHistoryMaximum)
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]FuturesTradeBatchResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/market/history/trade", params), &resp)
	return resp.Data, err
}

// FuturesQueryTieredAdjustmentFactor gets the margin adjustment factors of an underlying, or of every underlying when
// symbol is empty
func (e *Exchange) FuturesQueryTieredAdjustmentFactor(ctx context.Context, symbol currency.Code) ([]FuturesTieredAdjustmentFactorResponse, error) {
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesTieredAdjustmentFactorResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_adjustfactor", params), &resp)
	return resp.Data, err
}

// FuturesQueryHisOpenInterest gets the historical open interest of an underlying's contract type
func (e *Exchange) FuturesQueryHisOpenInterest(ctx context.Context, req *FuturesHistoricalOpenInterestRequest) (*FuturesHistoricalOpenInterestResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	if req.ContractType == "" {
		return nil, fmt.Errorf("%w: contract type unset", errInvalidContractType)
	}
	params, err := e.futuresContractParams(req.Symbol, req.ContractType, currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validPeriods, req.Period) {
		return nil, common.ErrInvalidPeriod
	}
	if req.Size == 0 || req.Size > 200 {
		return nil, fmt.Errorf("%w: %d is not between 1 and 200", errInvalidSize, req.Size)
	}
	amountType, ok := validAmountType[req.AmountType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidAmountType, req.AmountType)
	}
	params.Set("period", req.Period)
	params.Set("size", strconv.FormatUint(req.Size, 10))
	params.Set("amount_type", strconv.FormatUint(amountType, 10))
	var resp DataResponse[*FuturesHistoricalOpenInterestResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_his_open_interest", params), &resp)
	return resp.Data, err
}

// FuturesQuerySystemStatus gets the operations an underlying's delivery contracts allow, or every underlying's when
// symbol is empty
func (e *Exchange) FuturesQuerySystemStatus(ctx context.Context, symbol currency.Code) ([]FuturesSystemStatusResponse, error) {
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesSystemStatusResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_api_state", params), &resp)
	return resp.Data, err
}

// FuturesQueryTopAccountsRatio gets the long/short ratios of an underlying's elite trader accounts
func (e *Exchange) FuturesQueryTopAccountsRatio(ctx context.Context, symbol currency.Code, period string) (*FuturesTopAccountsRatioResponse, error) {
	params, err := e.futuresEliteRatioParams(symbol, period)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesTopAccountsRatioResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_elite_account_ratio", params), &resp)
	return resp.Data, err
}

// FuturesQueryTopPositionsRatio gets the long/short ratios of an underlying's elite trader positions
func (e *Exchange) FuturesQueryTopPositionsRatio(ctx context.Context, symbol currency.Code, period string) (*FuturesTopPositionsRatioResponse, error) {
	params, err := e.futuresEliteRatioParams(symbol, period)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesTopPositionsRatioResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v1/contract_elite_position_ratio", params), &resp)
	return resp.Data, err
}

func (e *Exchange) futuresEliteRatioParams(symbol currency.Code, period string) (url.Values, error) {
	if symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	if !common.StringSliceCompareInsensitive(validPeriods, period) {
		return nil, common.ErrInvalidPeriod
	}
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	params.Set("period", period)
	return params, nil
}

// FuturesLiquidationOrders gets an underlying's delivery liquidation orders
func (e *Exchange) FuturesLiquidationOrders(ctx context.Context, req *FuturesLiquidationOrdersRequest) ([]FuturesLiquidationOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	tradeType, ok := validFuturesTradeType[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	if !req.StartTime.IsZero() && !req.EndTime.IsZero() && req.StartTime.After(req.EndTime) {
		return nil, common.ErrStartAfterEnd
	}
	params, err := e.futuresContractParams(req.Symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	params.Set("trade_type", strconv.FormatUint(tradeType, 10))
	if !req.StartTime.IsZero() {
		params.Set("start_time", strconv.FormatInt(req.StartTime.UnixMilli(), 10))
	}
	if !req.EndTime.IsZero() {
		params.Set("end_time", strconv.FormatInt(req.EndTime.UnixMilli(), 10))
	}
	if req.Direction != "" {
		params.Set("direct", req.Direction)
	}
	if req.FromID != 0 {
		params.Set("from_id", strconv.FormatUint(req.FromID, 10))
	}
	var resp DataResponse[[]FuturesLiquidationOrderResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/api/v3/contract_liquidation_orders", params), &resp)
	return resp.Data, err
}

// FuturesIndexKline gets an index's candles; symbol is the index, such as BTC-USD, and size is between 1 and 2000
func (e *Exchange) FuturesIndexKline(ctx context.Context, symbol currency.Pair, period string, size uint64) ([]FuturesKlineResponse, error) {
	if symbol.IsEmpty() {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if !common.StringSliceCompareInsensitive(validFuturesPeriods, period) {
		return nil, common.ErrInvalidPeriod
	}
	if size == 0 || size > futuresMarketHistoryMaximum {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, futuresMarketHistoryMaximum)
	}
	params := url.Values{}
	params.Set("symbol", symbol.Format(currency.PairFormat{Delimiter: currency.DashDelimiter, Uppercase: true}).String())
	params.Set("period", period)
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]FuturesKlineResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/index/market/history/index", params), &resp)
	return resp.Data, err
}

// FuturesGetBasis gets a delivery contract's basis for each period; basisPriceType sets the price the basis is taken
// from, the open price when empty, and size is between 1 and 2000
func (e *Exchange) FuturesGetBasis(ctx context.Context, symbol currency.Pair, period, basisPriceType string, size uint64) ([]FuturesBasisResponse, error) {
	symbolValue, err := e.formatFuturesPair(symbol)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validFuturesPeriods, period) {
		return nil, common.ErrInvalidPeriod
	}
	if basisPriceType != "" && !common.StringSliceCompareInsensitive(validBasisPriceTypes, basisPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidBasisPriceType, basisPriceType)
	}
	if size == 0 || size > futuresMarketHistoryMaximum {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, futuresMarketHistoryMaximum)
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	params.Set("period", period)
	if basisPriceType != "" {
		params.Set("basis_price_type", basisPriceType)
	}
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]FuturesBasisResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/index/market/history/basis", params), &resp)
	return resp.Data, err
}

// FuturesGetAccountInfo gets the delivery account's balances, or its balance in symbol when set
func (e *Exchange) FuturesGetAccountInfo(ctx context.Context, symbol currency.Code) ([]FuturesAccountInfoResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesAccountInfoResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_account_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetPositionsInfo gets the delivery account's positions, or its positions in symbol when set
func (e *Exchange) FuturesGetPositionsInfo(ctx context.Context, symbol currency.Code) ([]FuturesPositionResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesPositionResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_position_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetAllSubAccountAssets gets every sub-account's delivery balances, or their balances in symbol when set
func (e *Exchange) FuturesGetAllSubAccountAssets(ctx context.Context, symbol currency.Code) ([]FuturesSubAccountAssetsResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesSubAccountAssetsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_sub_account_list", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetSingleSubAccountInfo gets a sub-account's delivery balances, or its balance in symbol when set
func (e *Exchange) FuturesGetSingleSubAccountInfo(ctx context.Context, symbol currency.Code, subUID uint64) ([]FuturesAccountInfoResponse, error) {
	if subUID == 0 {
		return nil, errSubAccountUIDUnset
	}
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	body["sub_uid"] = subUID
	var resp DataResponse[[]FuturesAccountInfoResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_sub_account_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetSingleSubPositions gets a sub-account's delivery positions, or its positions in symbol when set
func (e *Exchange) FuturesGetSingleSubPositions(ctx context.Context, symbol currency.Code, subUID uint64) ([]FuturesPositionResponse, error) {
	if subUID == 0 {
		return nil, errSubAccountUIDUnset
	}
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	body["sub_uid"] = subUID
	var resp DataResponse[[]FuturesPositionResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_sub_position_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetFinancialRecords gets an underlying's delivery financial records
func (e *Exchange) FuturesGetFinancialRecords(ctx context.Context, req *FuturesFinancialRecordsRequest) ([]FuturesFinancialRecordResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.RecordType != "" {
		recordType, ok := validFuturesRecordTypes[req.RecordType]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidRecordType, req.RecordType)
		}
		body["type"] = recordType
	}
	if err := setFuturesHistoryWindow(body, req.StartTime, req.EndTime); err != nil {
		return nil, err
	}
	setFuturesHistoryPaging(body, req.Direction, req.FromID, req.Limit)
	var resp DataResponse[[]FuturesFinancialRecordResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v3/contract_financial_record", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetSettlementRecords gets a page of an underlying's delivery settlements
func (e *Exchange) FuturesGetSettlementRecords(ctx context.Context, req *FuturesSettlementRecordsRequest) (*FuturesSettlementRecordsResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	if !req.StartTime.IsZero() || !req.EndTime.IsZero() {
		if err := common.StartEndTimeCheck(req.StartTime, req.EndTime); err != nil {
			return nil, err
		}
		body["start_time"] = req.StartTime.UnixMilli()
		body["end_time"] = req.EndTime.UnixMilli()
	}
	setFuturesPage(body, req.PageIndex, req.PageSize)
	var resp DataResponse[*FuturesSettlementRecordsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_user_settlement_records", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetOrderLimits gets the most contracts an order of orderPriceType can open or close, for an underlying when
// symbol is set or every underlying when empty
func (e *Exchange) FuturesGetOrderLimits(ctx context.Context, symbol currency.Code, orderPriceType string) (*FuturesOrderLimitsResponse, error) {
	if !common.StringSliceCompareInsensitive(validFuturesOrderPriceTypes, orderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, orderPriceType)
	}
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	body["order_price_type"] = orderPriceType
	var resp DataResponse[*FuturesOrderLimitsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_order_limit", nil, body, &resp)
	return resp.Data, err
}

// FuturesContractTradingFee gets the delivery fee rates of an underlying, or of every underlying when symbol is empty
func (e *Exchange) FuturesContractTradingFee(ctx context.Context, symbol currency.Code) ([]FuturesTradingFeeResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesTradingFeeResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_fee", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetTransferLimits gets the limits on transfers in and out of the delivery account, for an underlying when
// symbol is set or every underlying when empty
func (e *Exchange) FuturesGetTransferLimits(ctx context.Context, symbol currency.Code) ([]FuturesTransferLimitResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesTransferLimitResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_transfer_limit", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetPositionLimits gets the largest delivery positions the account may hold, in an underlying when symbol is
// set or every underlying when empty
func (e *Exchange) FuturesGetPositionLimits(ctx context.Context, symbol currency.Code) ([]FuturesPositionLimitResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesPositionLimitResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_position_limit", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetAssetsAndPositions gets the delivery account's balance in an underlying and its positions in it
func (e *Exchange) FuturesGetAssetsAndPositions(ctx context.Context, symbol currency.Code) ([]FuturesAssetsAndPositionsResponse, error) {
	body, err := e.futuresRequiredSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesAssetsAndPositionsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_account_position_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesTransfer transfers an underlying between the master account's and a sub-account's delivery accounts
func (e *Exchange) FuturesTransfer(ctx context.Context, req *FuturesTransferRequest) (*FuturesTransferResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.SubUID == 0 {
		return nil, errSubAccountUIDUnset
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.Amount <= 0 {
		return nil, fmt.Errorf("%w: %v", errInvalidTransferAmount, req.Amount)
	}
	transferType := strings.ToLower(req.Type)
	if !slices.Contains(validTransferType, transferType) {
		return nil, fmt.Errorf("%w: %q", errInvalidTransferType, req.Type)
	}
	body["sub_uid"] = req.SubUID
	body["amount"] = req.Amount
	body["type"] = transferType
	if req.ClientOrderID != "" {
		clientOrderID, err := parseFuturesClientOrderID(req.ClientOrderID)
		if err != nil {
			return nil, err
		}
		body["client_order_id"] = clientOrderID
	}
	var resp DataResponse[*FuturesTransferResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/api/v1/contract_master_sub_transfer", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetTransferRecords gets a page of an underlying's transfers between the master account and sub-accounts
func (e *Exchange) FuturesGetTransferRecords(ctx context.Context, req *FuturesTransferRecordsRequest) (*FuturesTransferRecordsResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.TransferType != "" {
		transferType, ok := futuresTransferRecordTypes[strings.ToLower(req.TransferType)]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidTransferType, req.TransferType)
		}
		body["transfer_type"] = transferType
	}
	if req.CreateDate == 0 || req.CreateDate > 90 {
		return nil, fmt.Errorf("%w: %d days is not between 1 and 90", errInvalidCreateDate, req.CreateDate)
	}
	body["create_date"] = req.CreateDate
	setFuturesPage(body, req.PageIndex, req.PageSize)
	var resp DataResponse[*FuturesTransferRecordsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_master_sub_transfer_record", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetAvailableLeverage gets the leverage rates an underlying's delivery contracts allow, or every underlying's
// when symbol is empty
func (e *Exchange) FuturesGetAvailableLeverage(ctx context.Context, symbol currency.Code) ([]FuturesAvailableLeverageResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]FuturesAvailableLeverageResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_available_level_rate", nil, body, &resp)
	return resp.Data, err
}

// FuturesSwitchLeverage switches the leverage rate of an underlying's delivery contracts
func (e *Exchange) FuturesSwitchLeverage(ctx context.Context, symbol currency.Code, leverage uint64) (*FuturesSwitchLeverageResponse, error) {
	if symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	if leverage == 0 {
		return nil, fmt.Errorf("%w: %d", errInvalidLeverage, leverage)
	}
	symbolValue, err := e.formatFuturesCode(symbol)
	if err != nil {
		return nil, err
	}
	req := &FuturesSwitchLeverageRequest{Symbol: symbolValue, LeverageRate: leverage}
	var resp DataResponse[*FuturesSwitchLeverageResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_switch_lever_rate", nil, req, &resp)
	return resp.Data, err
}

// FuturesOrder places a delivery order
func (e *Exchange) FuturesOrder(ctx context.Context, req *FuturesOrderRequest) (*FuturesOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresOrderBody(req)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/api/v1/contract_order", nil, body, &resp)
	return resp.Data, err
}

// FuturesPlaceBatchOrder places between 1 and 10 delivery orders
func (e *Exchange) FuturesPlaceBatchOrder(ctx context.Context, orders []*FuturesOrderRequest) (*FuturesBatchOrderResponse, error) {
	if len(orders) == 0 {
		return nil, errEmptyOrderBatch
	}
	if len(orders) > 10 {
		return nil, errBatchOrderLimitExceeded
	}
	ordersData := make([]map[string]any, len(orders))
	for i := range orders {
		if orders[i] == nil {
			return nil, fmt.Errorf("%w: order %d", common.ErrNilPointer, i)
		}
		body, err := e.futuresOrderBody(orders[i])
		if err != nil {
			return nil, fmt.Errorf("order %d: %w", i, err)
		}
		ordersData[i] = body
	}
	var resp DataResponse[*FuturesBatchOrderResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/api/v1/contract_batchorder", nil, map[string]any{"orders_data": ordersData}, &resp)
	return resp.Data, err
}

// futuresOrderBody validates a delivery order and returns the body HTX takes it in
func (e *Exchange) futuresOrderBody(req *FuturesOrderRequest) (map[string]any, error) {
	body, err := e.futuresOrderContractBody(req.Symbol, req.ContractType, req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.ClientOrderID != "" {
		clientOrderID, err := parseFuturesClientOrderID(req.ClientOrderID)
		if err != nil {
			return nil, err
		}
		body["client_order_id"] = clientOrderID
	}
	if !common.StringSliceCompareInsensitive(validOffsetTypes, req.Offset) {
		return nil, fmt.Errorf("%w: %q", errInvalidOffsetAmounts, req.Offset)
	}
	if !common.StringSliceCompareInsensitive(validFuturesOrderPriceTypes, req.OrderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, req.OrderPriceType)
	}
	body["price"] = req.Price
	body["volume"] = req.Volume
	body["direction"] = req.Direction
	body["offset"] = req.Offset
	body["lever_rate"] = req.LeverageRate
	body["order_price_type"] = req.OrderPriceType
	return body, nil
}

// FuturesCancelOrder cancels up to 10 of an underlying's delivery orders, by order IDs or client order IDs separated
// by commas
func (e *Exchange) FuturesCancelOrder(ctx context.Context, symbol currency.Code, orderID, clientOrderID string) (*FuturesCancelOrderResponse, error) {
	if orderID == "" && clientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if orderID != "" && clientOrderID != "" {
		return nil, errMixedOrderIdentifiers
	}
	if strings.Count(orderID+clientOrderID, ",") >= 10 {
		return nil, errCancelOrderLimitExceeded
	}
	body, err := e.futuresRequiredSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	if orderID != "" {
		body["order_id"] = orderID
	}
	if clientOrderID != "" {
		body["client_order_id"] = clientOrderID
	}
	var resp DataResponse[*FuturesCancelOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_cancel", nil, body, &resp)
	return resp.Data, err
}

// FuturesCancelAllOrders cancels an underlying's delivery orders, narrowed by the request's other filters when set
func (e *Exchange) FuturesCancelAllOrders(ctx context.Context, req *FuturesCancelAllOrdersRequest) (*FuturesCancelOrderResponse, error) {
	body, err := e.futuresCancelAllBody(req)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesCancelOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_cancelall", nil, body, &resp)
	return resp.Data, err
}

// futuresCancelAllBody validates a request to cancel an underlying's orders and returns the body HTX takes it in
func (e *Exchange) futuresCancelAllBody(req *FuturesCancelAllOrdersRequest) (map[string]any, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params, err := e.futuresContractParams(req.Symbol, req.ContractType, req.ContractCode)
	if err != nil {
		return nil, err
	}
	body := bodyFromParams(params)
	if req.Direction != "" {
		body["direction"] = req.Direction
	}
	if req.Offset != "" {
		if !common.StringSliceCompareInsensitive(validOffsetTypes, req.Offset) {
			return nil, fmt.Errorf("%w: %q", errInvalidOffset, req.Offset)
		}
		body["offset"] = req.Offset
	}
	return body, nil
}

// FuturesFlashCloseOrder closes a delivery position at the best prices available
func (e *Exchange) FuturesFlashCloseOrder(ctx context.Context, req *FuturesFlashCloseOrderRequest) (*FuturesOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresOrderContractBody(req.Symbol, req.ContractType, req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.ClientOrderID != "" {
		clientOrderID, err := parseFuturesClientOrderID(req.ClientOrderID)
		if err != nil {
			return nil, err
		}
		body["client_order_id"] = clientOrderID
	}
	if req.OrderPriceType != "" {
		if !common.StringSliceCompareInsensitive(validOPTypes, req.OrderPriceType) {
			return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, req.OrderPriceType)
		}
		body["order_price_type"] = req.OrderPriceType
	}
	body["volume"] = req.Volume
	body["direction"] = req.Direction
	var resp DataResponse[*FuturesOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/api/v1/lightning_close_position", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetOrderInfo gets an underlying's delivery orders by order IDs or client order IDs separated by commas
func (e *Exchange) FuturesGetOrderInfo(ctx context.Context, symbol currency.Code, clientOrderID, orderID string) ([]FuturesOrderInfoResponse, error) {
	if orderID == "" && clientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	body, err := e.futuresRequiredSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	if orderID != "" {
		body["order_id"] = orderID
	}
	if clientOrderID != "" {
		body["client_order_id"] = clientOrderID
	}
	var resp DataResponse[[]FuturesOrderInfoResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_order_info", nil, body, &resp)
	return resp.Data, err
}

// FuturesOrderDetails gets a delivery order and a page of its fills
func (e *Exchange) FuturesOrderDetails(ctx context.Context, req *FuturesOrderDetailsRequest) (*FuturesOrderDetailsResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.OrderID == 0 {
		return nil, order.ErrOrderIDNotSet
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	body["order_id"] = req.OrderID
	if !req.CreatedAt.IsZero() {
		body["created_at"] = req.CreatedAt.UnixMilli()
	}
	if req.OrderType != "" {
		orderType, ok := validOrderType[req.OrderType]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidOrderType, req.OrderType)
		}
		body["order_type"] = orderType
	}
	setFuturesPage(body, req.PageIndex, req.PageSize)
	var resp DataResponse[*FuturesOrderDetailsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_order_detail", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetOpenOrders gets a page of the account's open delivery orders, in an underlying when symbol is set or
// every underlying when empty
func (e *Exchange) FuturesGetOpenOrders(ctx context.Context, symbol currency.Code, pageIndex, pageSize uint64) (*FuturesOpenOrdersResponse, error) {
	body, err := e.futuresSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	setFuturesPage(body, pageIndex, pageSize)
	var resp DataResponse[*FuturesOpenOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_openorders", nil, body, &resp)
	return resp.Data, err
}

// FuturesGetOrderHistory gets an underlying's delivery orders created within a window of at most 48 hours, or the last
// 48 hours when the window is unset
func (e *Exchange) FuturesGetOrderHistory(ctx context.Context, req *FuturesOrderHistoryRequest) ([]FuturesOrderHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validFuturesTradeType[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	requestType, ok := validFuturesReqType[req.Type]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidRequestType, req.Type)
	}
	statuses, err := formatFuturesOrderStatuses(req.Statuses)
	if err != nil {
		return nil, err
	}
	if req.StartTime.IsZero() != req.EndTime.IsZero() {
		return nil, fmt.Errorf("%w: the start and end times must be set together", errInvalidCreateDate)
	}
	if !req.StartTime.IsZero() {
		if err := common.StartEndTimeCheck(req.StartTime, req.EndTime); err != nil {
			return nil, err
		}
		if err := setFuturesHistoryWindow(body, req.StartTime, req.EndTime); err != nil {
			return nil, err
		}
	}
	if !req.ContractCode.IsEmpty() {
		codeValue, err := e.FormatSymbol(req.ContractCode, asset.Futures)
		if err != nil {
			return nil, err
		}
		body["contract"] = codeValue
	}
	if req.OrderType != "" {
		orderType, ok := validFuturesOrderTypes[req.OrderType]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidOrderType, req.OrderType)
		}
		body["order_type"] = orderType
	}
	body["trade_type"] = tradeType
	body["type"] = requestType
	body["status"] = statuses
	setFuturesHistoryPaging(body, req.Direction, req.FromID, req.Limit)
	var resp DataResponse[[]FuturesOrderHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v3/contract_hisorders", nil, body, &resp)
	return resp.Data, err
}

// FuturesTradeHistory gets an underlying's delivery fills within a window of at most 48 hours, or the last 48 hours
// when the window is unset
func (e *Exchange) FuturesTradeHistory(ctx context.Context, req *FuturesTradeHistoryRequest) ([]FuturesTradeHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresRequiredSymbolBody(req.Symbol)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validTradeType[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	if err := setFuturesHistoryWindow(body, req.StartTime, req.EndTime); err != nil {
		return nil, err
	}
	if !req.ContractCode.IsEmpty() {
		codeValue, err := e.FormatSymbol(req.ContractCode, asset.Futures)
		if err != nil {
			return nil, err
		}
		body["contract"] = codeValue
	}
	body["trade_type"] = tradeType
	setFuturesHistoryPaging(body, req.Direction, req.FromID, req.Limit)
	var resp DataResponse[[]FuturesTradeHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v3/contract_matchresults", nil, body, &resp)
	return resp.Data, err
}

// setFuturesHistoryWindow sets the start and end times of a V3 history request, which may be set alone
func setFuturesHistoryWindow(body map[string]any, start, end time.Time) error {
	if !start.IsZero() && !end.IsZero() {
		if start.After(end) {
			return common.ErrStartAfterEnd
		}
		if end.Sub(start) > futuresHistoryWindowMaximum {
			return fmt.Errorf("%w: %s", errHistoryTimeRangeExceeded, end.Sub(start))
		}
	}
	if !start.IsZero() {
		body["start_time"] = start.UnixMilli()
	}
	if !end.IsZero() {
		body["end_time"] = end.UnixMilli()
	}
	return nil
}

// setFuturesHistoryPaging sets the paging of a V3 history request, which HTX pages forwards unless told otherwise
func setFuturesHistoryPaging(body map[string]any, direction string, fromID, limit uint64) {
	if direction == "" {
		direction = pageDirectionNext
	}
	body["direct"] = direction
	if fromID != 0 {
		body["from_id"] = fromID
	}
	if limit != 0 {
		body["limit"] = limit
	}
}

func addV3HistoryTimeRange(req map[string]any, lookbackDays uint64) error {
	if lookbackDays > 2 {
		return errInvalidLookbackDays
	}
	if lookbackDays == 0 {
		return nil
	}
	endTime := time.Now().UTC()
	req["start_time"] = endTime.AddDate(0, 0, -int(lookbackDays)).UnixMilli()
	req["end_time"] = endTime.UnixMilli()
	return nil
}

func formatFuturesOrderStatuses(statuses []order.Status) (string, error) {
	if len(statuses) == 0 {
		return "0", nil
	}
	formatted := make([]string, len(statuses))
	for i := range statuses {
		status, ok := validOrderStatus[statuses[i]]
		if !ok {
			return "", fmt.Errorf("%w: %s", errInvalidOrderStatus, statuses[i])
		}
		formatted[i] = strconv.FormatUint(status, 10)
	}
	return strings.Join(formatted, ","), nil
}

// FuturesPlaceTriggerOrder places a delivery trigger order
func (e *Exchange) FuturesPlaceTriggerOrder(ctx context.Context, req *FuturesTriggerOrderRequest) (*FuturesTriggerOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.futuresOrderContractBody(req.Symbol, req.ContractType, req.ContractCode)
	if err != nil {
		return nil, err
	}
	triggerType, ok := validTriggerType[req.TriggerType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTriggerType, req.TriggerType)
	}
	if !common.StringSliceCompareInsensitive(validOffsetTypes, req.Offset) {
		return nil, fmt.Errorf("%w: %q", errInvalidOffset, req.Offset)
	}
	if req.OrderPriceType != "" {
		if !common.StringSliceCompareInsensitive(validOrderPriceType, req.OrderPriceType) {
			return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, req.OrderPriceType)
		}
		body["order_price_type"] = req.OrderPriceType
	}
	body["trigger_type"] = triggerType
	body["trigger_price"] = req.TriggerPrice
	body["order_price"] = req.OrderPrice
	body["volume"] = req.Volume
	body["direction"] = req.Direction
	body["offset"] = req.Offset
	body["lever_rate"] = req.LeverageRate
	var resp DataResponse[*FuturesTriggerOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/api/v1/contract_trigger_order", nil, body, &resp)
	return resp.Data, err
}

// FuturesCancelTriggerOrder cancels up to 10 of an underlying's delivery trigger orders, by order IDs separated by
// commas
func (e *Exchange) FuturesCancelTriggerOrder(ctx context.Context, symbol currency.Code, orderID string) (*FuturesCancelOrderResponse, error) {
	if orderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if strings.Count(orderID, ",") >= 10 {
		return nil, errCancelOrderLimitExceeded
	}
	body, err := e.futuresRequiredSymbolBody(symbol)
	if err != nil {
		return nil, err
	}
	body["order_id"] = orderID
	var resp DataResponse[*FuturesCancelOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_trigger_cancel", nil, body, &resp)
	return resp.Data, err
}

// FuturesCancelAllTriggerOrders cancels an underlying's delivery trigger orders, narrowed by the request's other
// filters when set
func (e *Exchange) FuturesCancelAllTriggerOrders(ctx context.Context, req *FuturesCancelAllOrdersRequest) (*FuturesCancelOrderResponse, error) {
	body, err := e.futuresCancelAllBody(req)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*FuturesCancelOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_trigger_cancelall", nil, body, &resp)
	return resp.Data, err
}

// FuturesQueryTriggerOpenOrders gets a page of an underlying's open delivery trigger orders
func (e *Exchange) FuturesQueryTriggerOpenOrders(ctx context.Context, req *FuturesTriggerOpenOrdersRequest) (*FuturesTriggerOpenOrdersResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params, err := e.futuresContractParams(req.Symbol, "", req.ContractCode)
	if err != nil {
		return nil, err
	}
	body := bodyFromParams(params)
	if req.TradeType != "" {
		tradeType, ok := validTradeType[req.TradeType]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
		}
		body["trade_type"] = tradeType
	}
	setFuturesPage(body, req.PageIndex, req.PageSize)
	var resp DataResponse[*FuturesTriggerOpenOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_trigger_openorders", nil, body, &resp)
	return resp.Data, err
}

// FuturesQueryTriggerOrderHistory gets a page of an underlying's finished delivery trigger orders
func (e *Exchange) FuturesQueryTriggerOrderHistory(ctx context.Context, req *FuturesTriggerOrderHistoryRequest) (*FuturesTriggerOrderHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params, err := e.futuresContractParams(req.Symbol, "", req.ContractCode)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validTradeType[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	status, ok := validStatusTypes[req.Status]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderStatus, req.Status)
	}
	if req.CreateDate == 0 || req.CreateDate > 90 {
		return nil, fmt.Errorf("%w: %d days is not between 1 and 90", errInvalidCreateDate, req.CreateDate)
	}
	body := bodyFromParams(params)
	body["trade_type"] = tradeType
	body["status"] = status
	body["create_date"] = req.CreateDate
	setFuturesPage(body, req.PageIndex, req.PageSize)
	var resp DataResponse[*FuturesTriggerOrderHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/api/v1/contract_trigger_hisorders", nil, body, &resp)
	return resp.Data, err
}

// futuresContractParams formats the symbol, contract type and contract code delivery endpoints choose contracts by,
// leaving out those unset
func (e *Exchange) futuresContractParams(symbol currency.Code, contractType string, code currency.Pair) (url.Values, error) {
	params := url.Values{}
	if !symbol.IsEmpty() {
		symbolValue, err := e.formatFuturesCode(symbol)
		if err != nil {
			return nil, err
		}
		params.Set("symbol", symbolValue)
	}
	if contractType != "" {
		contractTypeValue := strings.ToLower(contractType)
		if _, ok := contractExpiryNames[contractTypeValue]; !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidContractType, contractType)
		}
		params.Set("contract_type", contractTypeValue)
	}
	if !code.IsEmpty() {
		codeValue, err := e.FormatSymbol(code, asset.Futures)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	return params, nil
}

// futuresOrderContractBody returns the body of an order narrowed to its contract, which ContractCode, or Symbol and
// ContractType, choose
func (e *Exchange) futuresOrderContractBody(symbol currency.Code, contractType string, code currency.Pair) (map[string]any, error) {
	if code.IsEmpty() && (symbol.IsEmpty() || contractType == "") {
		return nil, errContractUnset
	}
	params, err := e.futuresContractParams(symbol, contractType, code)
	if err != nil {
		return nil, err
	}
	return bodyFromParams(params), nil
}

// futuresSymbolBody returns the body of an account endpoint, narrowed to symbol when set
func (e *Exchange) futuresSymbolBody(symbol currency.Code) (map[string]any, error) {
	params, err := e.futuresContractParams(symbol, "", currency.EMPTYPAIR)
	if err != nil {
		return nil, err
	}
	return bodyFromParams(params), nil
}

// futuresRequiredSymbolBody returns the body of an account endpoint that requires a symbol
func (e *Exchange) futuresRequiredSymbolBody(symbol currency.Code) (map[string]any, error) {
	if symbol.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	return e.futuresSymbolBody(symbol)
}

func bodyFromParams(params url.Values) map[string]any {
	body := make(map[string]any, len(params))
	for key := range params {
		body[key] = params.Get(key)
	}
	return body
}

func setFuturesPage(body map[string]any, pageIndex, pageSize uint64) {
	if pageIndex != 0 {
		body["page_index"] = pageIndex
	}
	if pageSize != 0 {
		body["page_size"] = pageSize
	}
}

// parseFuturesClientOrderID parses a client order ID, which HTX takes from 1 to the largest signed 64-bit integer
func parseFuturesClientOrderID(clientOrderID string) (uint64, error) {
	id, err := strconv.ParseUint(clientOrderID, 10, 63)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errInvalidClientOrderID, err)
	}
	if id == 0 {
		return 0, fmt.Errorf("%w: zero", errInvalidClientOrderID)
	}
	return id, nil
}

func (e *Exchange) formatFuturesCode(p currency.Code) (string, error) {
	pairFmt, err := e.GetPairFormat(asset.Futures, true)
	if err != nil {
		return "", err
	}
	if pairFmt.Uppercase {
		return p.Upper().String(), nil
	}
	return p.Lower().String(), nil
}

// formatFuturesPair formats a delivery contract as an alias, such as BTC_CW, or a contract code, such as BTC210827
func (e *Exchange) formatFuturesPair(p currency.Pair) (string, error) {
	if p.IsEmpty() {
		return "", currency.ErrCurrencyPairEmpty
	}
	if slices.Contains(validContractExpiryCodes, strings.ToUpper(p.Quote.String())) {
		return p.Format(currency.PairFormat{Delimiter: "_", Uppercase: true}).String(), nil
	}
	if p.Quote.IsStableCurrency() {
		return p.Format(currency.PairFormat{Delimiter: "-", Uppercase: true}).String(), nil
	}

	return e.FormatSymbol(p, asset.Futures)
}

// resolveDeliveryAlias returns the dated contract a delivery alias pair, such as BTC-CW, stands for, fetching the
// aliases from HTX when the alias is unknown or its contract has delivered; other pairs are returned unchanged
func (e *Exchange) resolveDeliveryAlias(ctx context.Context, p currency.Pair) (currency.Pair, error) {
	alias := strings.ToUpper(p.Quote.String())
	if !slices.Contains(validContractExpiryCodes, alias) {
		return p, nil
	}
	e.deliveryAliasesMu.RLock()
	contract, ok := e.deliveryAliases[alias]
	now := e.currentTime()
	stale := !ok || (!contract.delivery.IsZero() && !now.Before(contract.delivery) && now.Sub(e.deliveryAliasesUpdated) >= deliveryAliasRefreshInterval)
	e.deliveryAliasesMu.RUnlock()
	if stale {
		if err := e.refreshDeliveryAliases(ctx); err != nil {
			return currency.EMPTYPAIR, err
		}
		e.deliveryAliasesMu.RLock()
		contract, ok = e.deliveryAliases[alias]
		e.deliveryAliasesMu.RUnlock()
		if !ok {
			return currency.EMPTYPAIR, fmt.Errorf("%w: %s", errInvalidContractType, alias)
		}
	}
	p.Quote = contract.expiry
	return p, nil
}

// refreshDeliveryAliases fetches the delivery contracts HTX lists and caches the contract each alias stands for
func (e *Exchange) refreshDeliveryAliases(ctx context.Context) error {
	contracts, err := e.FuturesGetContractInfo(ctx, currency.EMPTYCODE, "", currency.EMPTYPAIR)
	if err != nil {
		return err
	}
	return e.cacheDeliveryAliases(contracts)
}

// cacheDeliveryAliases caches the contract HTX lists under each delivery alias
func (e *Exchange) cacheDeliveryAliases(contracts []FuturesContractInfoResponse) error {
	aliases := make(map[string]aliasContract, len(validContractExpiryCodes))
	for i := range contracts {
		c := &contracts[i]
		alias, ok := contractExpiryNames[c.ContractType]
		if !ok || !slices.Contains(tradableDeliveryContractStatuses, c.ContractStatus) {
			continue
		}
		pair, err := currency.NewPairFromString(c.ContractCode)
		if err != nil {
			return err
		}
		if cached, ok := aliases[alias]; ok {
			if !cached.expiry.Equal(pair.Quote) {
				return fmt.Errorf("%w: %s (%s vs %s)", errInconsistentContractExpiry, alias, cached.expiry, pair.Quote)
			}
			continue
		}
		aliases[alias] = aliasContract{expiry: pair.Quote, delivery: c.DeliveryTime.Time()}
	}
	e.deliveryAliasesMu.Lock()
	e.deliveryAliases = aliases
	e.deliveryAliasesUpdated = e.currentTime()
	e.deliveryAliasesMu.Unlock()
	return nil
}

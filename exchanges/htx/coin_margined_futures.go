package htx

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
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
	// swapPageSizeLimit is the most records a page of HTX's coin-margined perpetual endpoints holds
	swapPageSizeLimit = 50
	// swapHistoryWindowLimit is the longest window HTX's coin-margined perpetual V3 history endpoints search
	swapHistoryWindowLimit = 48 * time.Hour
	// swapBatchLimit is the most orders HTX places, or cancels by ID, in one coin-margined perpetual request
	swapBatchLimit = 10
	// swapOrderInfoLimit is the most orders HTX looks up by ID in one coin-margined perpetual request
	swapOrderInfoLimit = 50
	// swapCandleLimit is the most candles, trades or basis samples HTX returns in one coin-margined perpetual request
	swapCandleLimit = 2000
	// swapOpenInterestLimit is the most historical open interest samples HTX returns in one request
	swapOpenInterestLimit = 200
	// swapLookbackDayLimit is the most days HTX's coin-margined perpetual transfer and trigger order records look back
	swapLookbackDayLimit = 90
	// swapEveryType is the trade and request type an empty one in the order and trade history defaults to
	swapEveryType = "all"
)

// swapTransferRecordTypes maps a transfer direction to the transfer type HTX's transfer records filter by
var swapTransferRecordTypes = map[string]string{
	"master_to_sub": "34",
	"sub_to_master": "35",
}

// GetTieredAdjustmentFactorInfo gets a coin-margined perpetual contract's adjustment factors, or every contract's
// when code is empty
func (e *Exchange) GetTieredAdjustmentFactorInfo(ctx context.Context, code currency.Pair) ([]SwapAdjustmentFactorResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapAdjustmentFactorResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_adjustfactor", params), &resp)
	return resp.Data, err
}

// GetOpenInterestInfo gets a coin-margined perpetual contract's past open interest
func (e *Exchange) GetOpenInterestInfo(ctx context.Context, req *SwapHistoricalOpenInterestRequest) (*SwapHistoricalOpenInterestResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	params, err := e.swapContractCodeQuery(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(swapOpenInterestPeriods, req.Period) {
		return nil, fmt.Errorf("%w: %q", common.ErrInvalidPeriod, req.Period)
	}
	if req.Size == 0 || req.Size > swapOpenInterestLimit {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, req.Size, swapOpenInterestLimit)
	}
	amountType, ok := validAmountType[req.AmountType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidAmountType, req.AmountType)
	}
	params.Set("period", req.Period)
	params.Set("size", strconv.FormatUint(req.Size, 10))
	params.Set("amount_type", strconv.FormatUint(amountType, 10))
	var resp DataResponse[*SwapHistoricalOpenInterestResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_his_open_interest", params), &resp)
	return resp.Data, err
}

// GetTraderSentimentIndexAccount gets the long/short ratio of a coin-margined perpetual contract's elite traders'
// accounts
func (e *Exchange) GetTraderSentimentIndexAccount(ctx context.Context, code currency.Pair, period string) (*SwapEliteAccountRatioResponse, error) {
	return getSwapEliteRatio[SwapEliteAccountRatioResponse](ctx, e, "/swap-api/v1/swap_elite_account_ratio", code, period)
}

// GetTraderSentimentIndexPosition gets the long/short ratio of a coin-margined perpetual contract's elite traders'
// positions
func (e *Exchange) GetTraderSentimentIndexPosition(ctx context.Context, code currency.Pair, period string) (*SwapElitePositionRatioResponse, error) {
	return getSwapEliteRatio[SwapElitePositionRatioResponse](ctx, e, "/swap-api/v1/swap_elite_position_ratio", code, period)
}

// getSwapEliteRatio gets a long/short ratio of a coin-margined perpetual contract's elite traders
func getSwapEliteRatio[T any](ctx context.Context, e *Exchange, path string, code currency.Pair, period string) (*T, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validPeriods, period) {
		return nil, fmt.Errorf("%w: %q", common.ErrInvalidPeriod, period)
	}
	params.Set("period", period)
	var resp DataResponse[*T]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues(path, params), &resp)
	return resp.Data, err
}

// GetSystemStatusInfo gets the operations a coin-margined perpetual contract allows, or every contract's when code is
// empty
func (e *Exchange) GetSystemStatusInfo(ctx context.Context, code currency.Pair) ([]SwapSystemStatusResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapSystemStatusResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_api_state", params), &resp)
	return resp.Data, err
}

// GetSwapFundingRate gets a coin-margined perpetual contract's current funding rate
func (e *Exchange) GetSwapFundingRate(ctx context.Context, code currency.Pair) (*SwapFundingRateResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapFundingRateResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_funding_rate", params), &resp)
	return resp.Data, err
}

// GetSwapFundingRates gets every coin-margined perpetual contract's current funding rate
func (e *Exchange) GetSwapFundingRates(ctx context.Context) ([]SwapFundingRateResponse, error) {
	var resp DataResponse[[]SwapFundingRateResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestFutures, "/swap-api/v1/swap_batch_funding_rate", &resp)
	return resp.Data, err
}

// GetHistoricalFundingRatesForPair gets a page of a coin-margined perpetual contract's past funding rates, newest
// first
func (e *Exchange) GetHistoricalFundingRatesForPair(ctx context.Context, code currency.Pair, pageSize, pageIndex uint64) (*SwapHistoricalFundingRatesResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	if pageSize > swapPageSizeLimit {
		return nil, fmt.Errorf("%w: page size %d is above %d", errLimitAboveMaximum, pageSize, swapPageSizeLimit)
	}
	if pageIndex != 0 {
		params.Set("page_index", strconv.FormatUint(pageIndex, 10))
	}
	if pageSize != 0 {
		params.Set("page_size", strconv.FormatUint(pageSize, 10))
	}
	var resp DataResponse[*SwapHistoricalFundingRatesResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_historical_funding_rate", params), &resp)
	return resp.Data, err
}

// GetLiquidationOrders gets a coin-margined perpetual contract's liquidation orders
func (e *Exchange) GetLiquidationOrders(ctx context.Context, req *SwapLiquidationOrdersRequest) ([]SwapLiquidationOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatSwapContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validTradeTypes[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	if !req.StartTime.IsZero() && !req.EndTime.IsZero() && req.StartTime.After(req.EndTime) {
		return nil, common.ErrStartAfterEnd
	}
	params := url.Values{}
	params.Set("contract", codeValue)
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
	var resp DataResponse[[]SwapLiquidationOrderResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v3/swap_liquidation_orders", params), &resp)
	return resp.Data, err
}

// GetSwapMarkets gets a coin-margined perpetual contract's specification, or every contract's when code is empty
func (e *Exchange) GetSwapMarkets(ctx context.Context, code currency.Pair) ([]SwapMarketResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapMarketResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_contract_info", params), &resp)
	return resp.Data, err
}

// QuerySwapIndexPriceInfo gets a coin-margined perpetual contract's index price, or every contract's when code is
// empty
func (e *Exchange) QuerySwapIndexPriceInfo(ctx context.Context, code currency.Pair) ([]SwapIndexPriceResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapIndexPriceResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_index", params), &resp)
	return resp.Data, err
}

// GetSwapPriceLimits gets the highest buy and lowest sell prices allowed for a coin-margined perpetual contract, or
// for every contract when code is empty
func (e *Exchange) GetSwapPriceLimits(ctx context.Context, code currency.Pair) ([]SwapPriceLimitResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapPriceLimitResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_price_limit", params), &resp)
	return resp.Data, err
}

// SwapOpenInterestInformation gets a coin-margined perpetual contract's open interest, or every contract's when code
// is empty
func (e *Exchange) SwapOpenInterestInformation(ctx context.Context, code currency.Pair) ([]SwapOpenInterestResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapOpenInterestResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-api/v1/swap_open_interest", params), &resp)
	return resp.Data, err
}

// GetSwapMarketDepth gets a coin-margined perpetual contract's order book, aggregated by the step depthType names,
// such as step0
func (e *Exchange) GetSwapMarketDepth(ctx context.Context, code currency.Pair, depthType string) (*SwapMarketDepthResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	if depthType == "" {
		return nil, fmt.Errorf("%w: depth type", common.ErrParameterRequired)
	}
	params.Set("type", depthType)
	var resp TickResponse[*SwapMarketDepthResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-ex/market/depth", params), &resp)
	return resp.Tick, err
}

// GetSwapKlineData gets a coin-margined perpetual contract's candles
func (e *Exchange) GetSwapKlineData(ctx context.Context, req *SwapKlineRequest) ([]FuturesKlineResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	params, err := e.swapContractCodeQuery(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validPeriods, req.Period) {
		return nil, fmt.Errorf("%w: %q", common.ErrInvalidPeriod, req.Period)
	}
	if req.Size > swapCandleLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errInvalidSize, req.Size, swapCandleLimit)
	}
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
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-ex/market/history/kline", params), &resp)
	return resp.Data, err
}

// GetSwapMarketOverview gets a coin-margined perpetual contract's market over the last 24 hours, with its best bid
// and ask
func (e *Exchange) GetSwapMarketOverview(ctx context.Context, code currency.Pair) (*SwapMarketOverviewResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp TickResponse[*SwapMarketOverviewResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-ex/market/detail/merged", params), &resp)
	return resp.Tick, err
}

// GetLastTrade gets the latest trades of a coin-margined perpetual contract, or of every contract when code is empty
func (e *Exchange) GetLastTrade(ctx context.Context, code currency.Pair) (*SwapLastTradeResponse, error) {
	params, err := e.swapOptionalContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	var resp TickResponse[*SwapLastTradeResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-ex/market/trade", params), &resp)
	return resp.Tick, err
}

// GetBatchTrades gets a coin-margined perpetual contract's last trades, between 1 and 2000 of them, in the batches
// HTX matched them in
func (e *Exchange) GetBatchTrades(ctx context.Context, code currency.Pair, size uint64) ([]SwapTradeBatchResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	if size == 0 || size > swapCandleLimit {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, swapCandleLimit)
	}
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]SwapTradeBatchResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/swap-ex/market/history/trade", params), &resp)
	return resp.Data, err
}

// GetPremiumIndexKlineData gets between 1 and 2000 candles of a coin-margined perpetual contract's premium index
func (e *Exchange) GetPremiumIndexKlineData(ctx context.Context, code currency.Pair, period string, size uint64) ([]SwapIndexKlineResponse, error) {
	return e.getSwapIndexKline(ctx, "/index/market/history/swap_premium_index_kline", code, period, size)
}

// GetEstimatedFundingRates gets between 1 and 2000 candles of a coin-margined perpetual contract's estimated funding
// rate
func (e *Exchange) GetEstimatedFundingRates(ctx context.Context, code currency.Pair, period string, size uint64) ([]SwapIndexKlineResponse, error) {
	return e.getSwapIndexKline(ctx, "/index/market/history/swap_estimated_rate_kline", code, period, size)
}

// getSwapIndexKline gets candles of a coin-margined perpetual contract's premium index or estimated funding rate
func (e *Exchange) getSwapIndexKline(ctx context.Context, path string, code currency.Pair, period string, size uint64) ([]SwapIndexKlineResponse, error) {
	params, err := e.swapContractCodeQuery(code)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(swapIndexKlinePeriods, period) {
		return nil, fmt.Errorf("%w: %q", common.ErrInvalidPeriod, period)
	}
	if size == 0 || size > swapCandleLimit {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, swapCandleLimit)
	}
	params.Set("period", period)
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]SwapIndexKlineResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues(path, params), &resp)
	return resp.Data, err
}

// GetBasisData gets a coin-margined perpetual contract's basis over its last periods
func (e *Exchange) GetBasisData(ctx context.Context, req *SwapBasisRequest) ([]SwapBasisResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	params, err := e.swapContractCodeQuery(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(swapIndexKlinePeriods, req.Period) {
		return nil, fmt.Errorf("%w: %q", common.ErrInvalidPeriod, req.Period)
	}
	if req.Size == 0 || req.Size > swapCandleLimit {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, req.Size, swapCandleLimit)
	}
	if req.BasisPriceType != "" && !common.StringSliceCompareInsensitive(validBasisPriceTypes, req.BasisPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidBasisPriceType, req.BasisPriceType)
	}
	params.Set("period", req.Period)
	if req.BasisPriceType != "" {
		params.Set("basis_price_type", req.BasisPriceType)
	}
	params.Set("size", strconv.FormatUint(req.Size, 10))
	var resp DataResponse[[]SwapBasisResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestFutures, common.EncodeURLValues("/index/market/history/swap_basis", params), &resp)
	return resp.Data, err
}

// GetSwapAccountInfo gets the account's coin-margined perpetual margin and risk in a contract, or in every contract
// when code is empty
func (e *Exchange) GetSwapAccountInfo(ctx context.Context, code currency.Pair) ([]SwapAccountResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapAccountResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_account_info", nil, body, &resp)
	return resp.Data, err
}

// GetSwapPositionsInfo gets the account's coin-margined perpetual positions in a contract, or in every contract when
// code is empty
func (e *Exchange) GetSwapPositionsInfo(ctx context.Context, code currency.Pair) ([]SwapPositionResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapPositionResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_position_info", nil, body, &resp)
	return resp.Data, err
}

// GetSwapAssetsAndPositions gets the account's coin-margined perpetual margin and risk in a contract, with its
// positions there
func (e *Exchange) GetSwapAssetsAndPositions(ctx context.Context, code currency.Pair) ([]SwapAccountPositionResponse, error) {
	body, err := e.swapContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapAccountPositionResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_account_position_info", nil, body, &resp)
	return resp.Data, err
}

// GetSwapAllSubAccountAssets gets every sub-account's coin-margined perpetual margin in a contract, or in every
// contract when code is empty
func (e *Exchange) GetSwapAllSubAccountAssets(ctx context.Context, code currency.Pair) ([]SwapSubAccountAssetsResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapSubAccountAssetsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_sub_account_list", nil, body, &resp)
	return resp.Data, err
}

// GetSwapSubAccountAssets gets a sub-account's coin-margined perpetual margin and risk in a contract, or in every
// contract when code is empty
func (e *Exchange) GetSwapSubAccountAssets(ctx context.Context, code currency.Pair, subUID uint64) ([]SwapAccountResponse, error) {
	body, err := e.swapSubAccountBody(code, subUID)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapAccountResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_sub_account_info", nil, body, &resp)
	return resp.Data, err
}

// GetSwapSubAccountPositions gets a sub-account's coin-margined perpetual positions in a contract, or in every
// contract when code is empty
func (e *Exchange) GetSwapSubAccountPositions(ctx context.Context, code currency.Pair, subUID uint64) ([]SwapPositionResponse, error) {
	body, err := e.swapSubAccountBody(code, subUID)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapPositionResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_sub_position_info", nil, body, &resp)
	return resp.Data, err
}

// GetAccountFinancialRecords gets the account's coin-margined perpetual financial records in a contract
func (e *Exchange) GetAccountFinancialRecords(ctx context.Context, req *SwapFinancialRecordsRequest) ([]SwapFinancialRecordResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatSwapContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"contract": codeValue}
	if req.Type != "" {
		body["type"] = req.Type
	}
	if err := addSwapHistoryWindow(body, req.StartTime, req.EndTime, req.FromID, req.Limit); err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapFinancialRecordResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v3/swap_financial_record", nil, body, &resp)
	return resp.Data, err
}

// GetAvailableLeverage gets the leverage rates available for a coin-margined perpetual contract, or for every
// contract when code is empty
func (e *Exchange) GetAvailableLeverage(ctx context.Context, code currency.Pair) ([]SwapAvailableLeverageResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapAvailableLeverageResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_available_level_rate", nil, body, &resp)
	return resp.Data, err
}

// GetSwapOrderLimitInfo gets the largest orders of an order price type allowed for a coin-margined perpetual contract,
// or for every contract when code is empty
func (e *Exchange) GetSwapOrderLimitInfo(ctx context.Context, code currency.Pair, orderPriceType string) (*SwapOrderLimitResponse, error) {
	if !common.StringSliceCompareInsensitive(validOrderTypes, orderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderType, orderPriceType)
	}
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	body["order_price_type"] = orderPriceType
	var resp DataResponse[*SwapOrderLimitResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_order_limit", nil, body, &resp)
	return resp.Data, err
}

// GetSwapTradingFeeInfo gets a coin-margined perpetual contract's fee rates, or every contract's when code is empty
func (e *Exchange) GetSwapTradingFeeInfo(ctx context.Context, code currency.Pair) ([]SwapTradingFeeResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapTradingFeeResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_fee", nil, body, &resp)
	return resp.Data, err
}

// GetSwapTransferLimitInfo gets the limits on transfers into and out of a coin-margined perpetual contract, or every
// contract's when code is empty
func (e *Exchange) GetSwapTransferLimitInfo(ctx context.Context, code currency.Pair) ([]SwapTransferLimitResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapTransferLimitResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_transfer_limit", nil, body, &resp)
	return resp.Data, err
}

// GetSwapPositionLimitInfo gets the largest positions allowed in a coin-margined perpetual contract, or in every
// contract when code is empty
func (e *Exchange) GetSwapPositionLimitInfo(ctx context.Context, code currency.Pair) ([]SwapPositionLimitResponse, error) {
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapPositionLimitResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_position_limit", nil, body, &resp)
	return resp.Data, err
}

// AccountTransferData transfers a coin-margined perpetual contract's margin between the master account and a
// sub-account
func (e *Exchange) AccountTransferData(ctx context.Context, req *SwapMasterSubTransferRequest) (*SwapMasterSubTransferResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.SubUID == 0 {
		return nil, fmt.Errorf("%w: sub-account UID", common.ErrParameterRequired)
	}
	if req.Amount <= 0 {
		return nil, fmt.Errorf("%w: %v", errInvalidTransferAmount, req.Amount)
	}
	if !common.StringSliceCompareInsensitive(validTransferType, req.Type) {
		return nil, fmt.Errorf("%w: %q", errInvalidTransferType, req.Type)
	}
	if req.ClientOrderID > math.MaxInt64 {
		return nil, fmt.Errorf("%w: %d is above %d", errInvalidClientOrderID, req.ClientOrderID, int64(math.MaxInt64))
	}
	body["sub_uid"] = req.SubUID
	body["amount"] = req.Amount
	body["type"] = req.Type
	if req.ClientOrderID != 0 {
		body["client_order_id"] = req.ClientOrderID
	}
	var resp DataResponse[*SwapMasterSubTransferResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_master_sub_transfer", nil, body, &resp)
	return resp.Data, err
}

// AccountTransferRecords gets a page of a coin-margined perpetual contract's transfers between the master account and
// sub-accounts
func (e *Exchange) AccountTransferRecords(ctx context.Context, req *SwapMasterSubTransferRecordsRequest) (*SwapMasterSubTransferRecordsResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.TransferType != "" {
		transferType, ok := swapTransferRecordTypes[req.TransferType]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errInvalidTransferType, req.TransferType)
		}
		body["transfer_type"] = transferType
	}
	if req.CreateDate == 0 || req.CreateDate > swapLookbackDayLimit {
		return nil, fmt.Errorf("%w: %d days is not between 1 and %d", errInvalidCreateDate, req.CreateDate, swapLookbackDayLimit)
	}
	body["create_date"] = req.CreateDate
	if err := addSwapPage(body, req.PageIndex, req.PageSize); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapMasterSubTransferRecordsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_master_sub_transfer_record", nil, body, &resp)
	return resp.Data, err
}

// PlaceSwapOrders places a coin-margined perpetual order
func (e *Exchange) PlaceSwapOrders(ctx context.Context, req *SwapOrderRequest) (*SwapOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapOrderBody(req)
	if err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_order", nil, body, &resp)
	return resp.Data, err
}

// PlaceSwapBatchOrders places between 1 and 10 coin-margined perpetual orders together
func (e *Exchange) PlaceSwapBatchOrders(ctx context.Context, req *SwapBatchOrderRequest) (*SwapBatchOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if len(req.Orders) == 0 {
		return nil, errEmptyOrderBatch
	}
	if len(req.Orders) > swapBatchLimit {
		return nil, fmt.Errorf("%w: received %d", errBatchOrderLimitExceeded, len(req.Orders))
	}
	orders := make([]map[string]any, len(req.Orders))
	for i := range req.Orders {
		body, err := e.swapOrderBody(&req.Orders[i])
		if err != nil {
			return nil, fmt.Errorf("order %d: %w", i, err)
		}
		orders[i] = body
	}
	var resp DataResponse[*SwapBatchOrderResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_batchorder", nil, map[string]any{"orders_data": orders}, &resp)
	return resp.Data, err
}

// CancelSwapOrder cancels up to 10 coin-margined perpetual orders, by their order IDs or by their client order IDs,
// each list separated by commas
func (e *Exchange) CancelSwapOrder(ctx context.Context, orderID, clientOrderID string, contractCode currency.Pair) (*SwapCancelOrdersResponse, error) {
	if orderID == "" && clientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if orderID != "" && clientOrderID != "" {
		return nil, errMixedOrderIdentifiers
	}
	identifiers := orderID
	if identifiers == "" {
		identifiers = clientOrderID
	}
	if count := strings.Count(identifiers, ",") + 1; count > swapBatchLimit {
		return nil, fmt.Errorf("%w: maximum %d, received %d", errCancelOrderLimitExceeded, swapBatchLimit, count)
	}
	body, err := e.swapContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if orderID != "" {
		body["order_id"] = orderID
	}
	if clientOrderID != "" {
		body["client_order_id"] = clientOrderID
	}
	var resp DataResponse[*SwapCancelOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_cancel", nil, body, &resp)
	return resp.Data, err
}

// CancelAllSwapOrders cancels a coin-margined perpetual contract's orders, limited to a direction and an offset when
// they are set
func (e *Exchange) CancelAllSwapOrders(ctx context.Context, contractCode currency.Pair, direction, offset string) (*SwapCancelOrdersResponse, error) {
	body, err := e.swapContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if err := addSwapDirectionAndOffset(body, direction, offset); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapCancelOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_cancelall", nil, body, &resp)
	return resp.Data, err
}

// SwitchCoinMarginedLeverage switches the leverage rate of a coin-margined perpetual contract, which HTX allows only
// while the contract has no open orders
func (e *Exchange) SwitchCoinMarginedLeverage(ctx context.Context, code currency.Pair, leverage uint64) (*SwitchCoinMarginedLeverageResponse, error) {
	codeValue, err := e.formatSwapContractCode(code)
	if err != nil {
		return nil, err
	}
	if leverage == 0 {
		return nil, errInvalidLeverage
	}
	req := &SwitchCoinMarginedLeverageRequest{
		ContractCode: codeValue,
		LeverageRate: leverage,
	}
	var resp DataResponse[*SwitchCoinMarginedLeverageResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_switch_lever_rate", nil, req, &resp)
	return resp.Data, err
}

// GetSwapOrderInfo gets up to 50 coin-margined perpetual orders, by their order IDs or by their client order IDs,
// each list separated by commas
func (e *Exchange) GetSwapOrderInfo(ctx context.Context, contractCode currency.Pair, orderID, clientOrderID string) ([]SwapOrderInfoResponse, error) {
	if orderID == "" && clientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if orderID != "" && clientOrderID != "" {
		return nil, errMixedOrderIdentifiers
	}
	identifiers := orderID
	if identifiers == "" {
		identifiers = clientOrderID
	}
	if count := strings.Count(identifiers, ",") + 1; count > swapOrderInfoLimit {
		return nil, fmt.Errorf("%w: %d orders, at most %d", errLimitAboveMaximum, count, swapOrderInfoLimit)
	}
	body, err := e.swapContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if orderID != "" {
		body["order_id"] = orderID
	}
	if clientOrderID != "" {
		body["client_order_id"] = clientOrderID
	}
	var resp DataResponse[[]SwapOrderInfoResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_order_info", nil, body, &resp)
	return resp.Data, err
}

// GetSwapOrderDetails gets a coin-margined perpetual order with a page of its trades
func (e *Exchange) GetSwapOrderDetails(ctx context.Context, req *SwapOrderDetailsRequest) (*SwapOrderDetailResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.OrderID == "" {
		return nil, order.ErrOrderIDNotSet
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
	if err := addSwapPage(body, req.PageIndex, req.PageSize); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapOrderDetailResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_order_detail", nil, body, &resp)
	return resp.Data, err
}

// GetSwapOpenOrders gets a page of the account's open orders in a coin-margined perpetual contract, or in every
// contract when contractCode is empty
func (e *Exchange) GetSwapOpenOrders(ctx context.Context, contractCode currency.Pair, pageIndex, pageSize uint64) (*SwapOpenOrdersResponse, error) {
	body, err := e.swapOptionalContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if err := addSwapPage(body, pageIndex, pageSize); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapOpenOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_openorders", nil, body, &resp)
	return resp.Data, err
}

// GetSwapOrderHistory gets the account's coin-margined perpetual order history in a contract, oldest first from
// FromID
func (e *Exchange) GetSwapOrderHistory(ctx context.Context, req *SwapOrderHistoryRequest) ([]SwapOrderHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatSwapContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validFuturesTradeType[cmp.Or(req.TradeType, swapEveryType)]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	requestType, ok := validFuturesReqType[cmp.Or(req.Type, swapEveryType)]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidRequestType, req.Type)
	}
	statuses, err := formatFuturesOrderStatuses(req.Statuses)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"contract":   codeValue,
		"trade_type": tradeType,
		"type":       requestType,
		"status":     statuses,
	}
	if err := addSwapHistoryWindow(body, req.StartTime, req.EndTime, req.FromID, req.Limit); err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapOrderHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v3/swap_hisorders", nil, body, &resp)
	return resp.Data, err
}

// GetSwapTradeHistory gets the account's coin-margined perpetual trade history in a contract, oldest first from
// FromID
func (e *Exchange) GetSwapTradeHistory(ctx context.Context, req *SwapTradeHistoryRequest) ([]SwapTradeHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatSwapContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	tradeType, ok := validTradeType[cmp.Or(req.TradeType, swapEveryType)]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	body := map[string]any{
		"contract":   codeValue,
		"trade_type": tradeType,
	}
	if err := addSwapHistoryWindow(body, req.StartTime, req.EndTime, req.FromID, req.Limit); err != nil {
		return nil, err
	}
	var resp DataResponse[[]SwapTradeHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v3/swap_matchresults", nil, body, &resp)
	return resp.Data, err
}

// PlaceLightningCloseOrder closes a coin-margined perpetual position at the best prices of up to 30 levels of the
// order book, leaving any part unfilled as a limit order
func (e *Exchange) PlaceLightningCloseOrder(ctx context.Context, req *SwapLightningCloseOrderRequest) (*SwapOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.Volume <= 0 {
		return nil, fmt.Errorf("%w: %v", order.ErrAmountIsInvalid, req.Volume)
	}
	if err := validateSwapDirection(req.Direction); err != nil {
		return nil, err
	}
	if req.ClientOrderID > math.MaxInt64 {
		return nil, fmt.Errorf("%w: %d is above %d", errInvalidClientOrderID, req.ClientOrderID, int64(math.MaxInt64))
	}
	if req.OrderPriceType != "" && !common.StringSliceCompareInsensitive(validLightningOrderPriceType, req.OrderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, req.OrderPriceType)
	}
	body["volume"] = req.Volume
	body["direction"] = req.Direction
	if req.ClientOrderID != 0 {
		body["client_order_id"] = req.ClientOrderID
	}
	if req.OrderPriceType != "" {
		body["order_price_type"] = req.OrderPriceType
	}
	var resp DataResponse[*SwapOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_lightning_close_position", nil, body, &resp)
	return resp.Data, err
}

// PlaceSwapTriggerOrder places a coin-margined perpetual trigger order, which places its order once the latest price
// reaches the trigger price
func (e *Exchange) PlaceSwapTriggerOrder(ctx context.Context, req *SwapTriggerOrderRequest) (*SwapTriggerOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	triggerType, ok := validTriggerType[req.TriggerType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTriggerType, req.TriggerType)
	}
	if req.TriggerPrice <= 0 {
		return nil, fmt.Errorf("%w: trigger price", common.ErrParameterRequired)
	}
	if req.Volume <= 0 {
		return nil, fmt.Errorf("%w: %v", order.ErrAmountIsInvalid, req.Volume)
	}
	if err := validateSwapDirection(req.Direction); err != nil {
		return nil, err
	}
	if err := validateSwapOffset(req.Offset); err != nil {
		return nil, err
	}
	if req.OrderPriceType != "" && !common.StringSliceCompareInsensitive(validOrderPriceType, req.OrderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderPriceType, req.OrderPriceType)
	}
	body["trigger_type"] = triggerType
	body["trigger_price"] = req.TriggerPrice
	body["volume"] = req.Volume
	body["direction"] = req.Direction
	body["offset"] = req.Offset
	if req.OrderPrice != 0 {
		body["order_price"] = req.OrderPrice
	}
	if req.OrderPriceType != "" {
		body["order_price_type"] = req.OrderPriceType
	}
	if req.LeverageRate != 0 {
		body["lever_rate"] = req.LeverageRate
	}
	var resp DataResponse[*SwapTriggerOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_trigger_order", nil, body, &resp)
	return resp.Data, err
}

// CancelSwapTriggerOrder cancels up to 10 coin-margined perpetual trigger orders, their IDs separated by commas
func (e *Exchange) CancelSwapTriggerOrder(ctx context.Context, contractCode currency.Pair, orderID string) (*SwapCancelOrdersResponse, error) {
	body, err := e.swapContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if orderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if count := strings.Count(orderID, ",") + 1; count > swapBatchLimit {
		return nil, fmt.Errorf("%w: maximum %d, received %d", errCancelOrderLimitExceeded, swapBatchLimit, count)
	}
	body["order_id"] = orderID
	var resp DataResponse[*SwapCancelOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_trigger_cancel", nil, body, &resp)
	return resp.Data, err
}

// CancelAllSwapTriggerOrders cancels a coin-margined perpetual contract's trigger orders, limited to a direction and
// an offset when they are set
func (e *Exchange) CancelAllSwapTriggerOrders(ctx context.Context, contractCode currency.Pair, direction, offset string) (*SwapCancelOrdersResponse, error) {
	body, err := e.swapContractCodeBody(contractCode)
	if err != nil {
		return nil, err
	}
	if err := addSwapDirectionAndOffset(body, direction, offset); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapCancelOrdersResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_trigger_cancelall", nil, body, &resp)
	return resp.Data, err
}

// GetSwapTriggerOrderHistory gets a page of a coin-margined perpetual contract's finished trigger orders
func (e *Exchange) GetSwapTriggerOrderHistory(ctx context.Context, req *SwapTriggerOrderHistoryRequest) (*SwapTriggerOrderHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.Status == "" {
		return nil, fmt.Errorf("%w: status", common.ErrParameterRequired)
	}
	tradeType, ok := validTradeType[req.TradeType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errInvalidTradeType, req.TradeType)
	}
	if req.CreateDate == 0 || req.CreateDate > swapLookbackDayLimit {
		return nil, fmt.Errorf("%w: %d days is not between 1 and %d", errInvalidCreateDate, req.CreateDate, swapLookbackDayLimit)
	}
	body["status"] = req.Status
	body["trade_type"] = tradeType
	body["create_date"] = req.CreateDate
	if err := addSwapPage(body, req.PageIndex, req.PageSize); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapTriggerOrderHistoryResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_trigger_hisorders", nil, body, &resp)
	return resp.Data, err
}

// GetSwapSettlementRecords gets a page of the account's coin-margined perpetual settlement records in a contract,
// from the last 90 days
func (e *Exchange) GetSwapSettlementRecords(ctx context.Context, req *SwapSettlementRecordsRequest) (*SwapSettlementRecordsResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	body, err := e.swapContractCodeBody(req.ContractCode)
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
	if err := addSwapPage(body, req.PageIndex, req.PageSize); err != nil {
		return nil, err
	}
	var resp DataResponse[*SwapSettlementRecordsResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestFutures, http.MethodPost, "/swap-api/v1/swap_user_settlement_records", nil, body, &resp)
	return resp.Data, err
}

// formatSwapContractCode formats a coin-margined perpetual contract code, which most of its endpoints require
func (e *Exchange) formatSwapContractCode(code currency.Pair) (string, error) {
	if code.IsEmpty() {
		return "", currency.ErrCurrencyPairEmpty
	}
	return e.FormatSymbol(code, asset.CoinMarginedFutures)
}

// swapContractCodeQuery returns the query of an endpoint requiring a contract code
func (e *Exchange) swapContractCodeQuery(code currency.Pair) (url.Values, error) {
	codeValue, err := e.formatSwapContractCode(code)
	if err != nil {
		return nil, err
	}
	return url.Values{"contract_code": {codeValue}}, nil
}

// swapOptionalContractCodeQuery returns the query of an endpoint taking an optional contract code, which HTX reads as
// every contract when it is missing
func (e *Exchange) swapOptionalContractCodeQuery(code currency.Pair) (url.Values, error) {
	if code.IsEmpty() {
		return url.Values{}, nil
	}
	return e.swapContractCodeQuery(code)
}

// swapContractCodeBody returns the body of an endpoint requiring a contract code
func (e *Exchange) swapContractCodeBody(code currency.Pair) (map[string]any, error) {
	codeValue, err := e.formatSwapContractCode(code)
	if err != nil {
		return nil, err
	}
	return map[string]any{"contract_code": codeValue}, nil
}

// swapOptionalContractCodeBody returns the body of an endpoint taking an optional contract code, which HTX reads as
// every contract when it is missing
func (e *Exchange) swapOptionalContractCodeBody(code currency.Pair) (map[string]any, error) {
	if code.IsEmpty() {
		return make(map[string]any), nil
	}
	return e.swapContractCodeBody(code)
}

// swapSubAccountBody returns the body of a sub-account endpoint taking an optional contract code
func (e *Exchange) swapSubAccountBody(code currency.Pair, subUID uint64) (map[string]any, error) {
	if subUID == 0 {
		return nil, fmt.Errorf("%w: sub-account UID", common.ErrParameterRequired)
	}
	body, err := e.swapOptionalContractCodeBody(code)
	if err != nil {
		return nil, err
	}
	body["sub_uid"] = subUID
	return body, nil
}

// swapOrderBody validates a coin-margined perpetual order and returns the body HTX takes it in
func (e *Exchange) swapOrderBody(o *SwapOrderRequest) (map[string]any, error) {
	body, err := e.swapContractCodeBody(o.ContractCode)
	if err != nil {
		return nil, err
	}
	if o.Volume <= 0 {
		return nil, fmt.Errorf("%w: %v", order.ErrAmountIsInvalid, o.Volume)
	}
	if err := validateSwapDirection(o.Direction); err != nil {
		return nil, err
	}
	if err := validateSwapOffset(o.Offset); err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validOrderTypes, o.OrderPriceType) {
		return nil, fmt.Errorf("%w: %q", errInvalidOrderType, o.OrderPriceType)
	}
	body["volume"] = o.Volume
	body["direction"] = o.Direction
	body["offset"] = o.Offset
	body["lever_rate"] = o.LeverageRate
	body["order_price_type"] = o.OrderPriceType
	if o.Price != 0 {
		body["price"] = o.Price
	}
	if o.ClientOrderID != "" {
		body["client_order_id"] = o.ClientOrderID
	}
	return body, nil
}

// validateSwapDirection checks an order's direction is buy or sell, in either case
func validateSwapDirection(direction string) error {
	if strings.EqualFold(direction, order.Buy.Lower()) || strings.EqualFold(direction, order.Sell.Lower()) {
		return nil
	}
	return fmt.Errorf("%w: %q", order.ErrSideIsInvalid, direction)
}

// validateSwapOffset checks an order's offset is open or close
func validateSwapOffset(offset string) error {
	if common.StringSliceCompareInsensitive(validOffsetTypes, offset) {
		return nil
	}
	return fmt.Errorf("%w: %q", errInvalidOffset, offset)
}

// addSwapDirectionAndOffset limits a cancellation to a direction and an offset when they are set
func addSwapDirectionAndOffset(body map[string]any, direction, offset string) error {
	if direction != "" {
		if err := validateSwapDirection(direction); err != nil {
			return err
		}
		body["direction"] = direction
	}
	if offset != "" {
		if err := validateSwapOffset(offset); err != nil {
			return err
		}
		body["offset"] = offset
	}
	return nil
}

// addSwapPage sets the page of records a request asks for
func addSwapPage(body map[string]any, pageIndex, pageSize uint64) error {
	if pageSize > swapPageSizeLimit {
		return fmt.Errorf("%w: page size %d is above %d", errLimitAboveMaximum, pageSize, swapPageSizeLimit)
	}
	if pageIndex != 0 {
		body["page_index"] = pageIndex
	}
	if pageSize != 0 {
		body["page_size"] = pageSize
	}
	return nil
}

// addSwapHistoryWindow sets the window and the forward paging of a V3 history request; HTX searches the last 48
// hours when the window is unset
func addSwapHistoryWindow(body map[string]any, start, end time.Time, fromID, limit uint64) error {
	if !start.IsZero() || !end.IsZero() {
		if err := common.StartEndTimeCheck(start, end); err != nil {
			return err
		}
		if end.Sub(start) > swapHistoryWindowLimit {
			return errHistoryTimeRangeExceeded
		}
		body["start_time"] = start.UnixMilli()
		body["end_time"] = end.UnixMilli()
	}
	body["direct"] = pageDirectionNext
	if fromID != 0 {
		body["from_id"] = fromID
	}
	if limit != 0 {
		body["limit"] = limit
	}
	return nil
}

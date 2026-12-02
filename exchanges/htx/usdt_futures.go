package htx

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
)

const (
	// linearSwapSizeLimit is the most candles or trades HTX's linear swap market endpoints return a request
	linearSwapSizeLimit = 2000
	// contractTypeSwap is the contract and business type HTX gives perpetual contracts
	contractTypeSwap = "swap"
)

// GetLinearSwapMarkets gets the information of USDT-margined contracts
func (e *Exchange) GetLinearSwapMarkets(ctx context.Context, req *LinearSwapMarketsRequest) ([]LinearSwapMarketResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	params := url.Values{}
	if !req.ContractCode.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(req.ContractCode)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	if req.SupportMarginMode != "" {
		params.Set("support_margin_mode", req.SupportMarginMode)
	}
	if !req.Pair.IsEmpty() {
		pairValue, err := e.formatV5ContractCode(req.Pair)
		if err != nil {
			return nil, err
		}
		params.Set("pair", pairValue)
	}
	if req.ContractType != "" {
		params.Set("contract_type", req.ContractType)
	}
	if req.BusinessType != "" {
		params.Set("business_type", req.BusinessType)
	}
	var resp DataResponse[[]LinearSwapMarketResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/linear-swap-api/v1/swap_contract_info", params), &resp)
	return resp.Data, err
}

// GetLinearSwapMarketDepth gets a USDT-margined contract's order book at a depth type, such as step0
func (e *Exchange) GetLinearSwapMarketDepth(ctx context.Context, code currency.Pair, depthType string) (*LinearSwapMarketDepthResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	if depthType == "" {
		return nil, errDepthTypeUnset
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	params.Set("type", depthType)
	var resp TickResponse[*LinearSwapMarketDepthResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/linear-swap-ex/market/depth", params), &resp)
	return resp.Tick, err
}

// GetLinearSwapMarketOverview gets a USDT-margined contract's market overview of the last 24 hours
func (e *Exchange) GetLinearSwapMarketOverview(ctx context.Context, code currency.Pair) (*LinearSwapMarketOverviewResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	var resp TickResponse[*LinearSwapMarketOverviewResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/linear-swap-ex/market/detail/merged", params), &resp)
	return resp.Tick, err
}

// GetLinearSwapKlineData gets a USDT-margined contract's candles
func (e *Exchange) GetLinearSwapKlineData(ctx context.Context, req *LinearSwapKlineRequest) ([]LinearSwapKlineResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if !common.StringSliceCompareInsensitive(validPeriods, req.Period) {
		return nil, common.ErrInvalidPeriod
	}
	if req.Size > linearSwapSizeLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errInvalidSize, req.Size, linearSwapSizeLimit)
	}
	// HTX answers a request without a size or window with no candles rather than an error
	if req.Size == 0 && req.StartTime.IsZero() && req.EndTime.IsZero() {
		return nil, fmt.Errorf("%w: a size, or a start and end time, must be set", errInvalidSize)
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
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
	var resp DataResponse[[]LinearSwapKlineResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/linear-swap-ex/market/history/kline", params), &resp)
	return resp.Data, err
}

// GetLinearSwapBatchTrades gets a USDT-margined contract's recent trades, grouped by the match that made them
func (e *Exchange) GetLinearSwapBatchTrades(ctx context.Context, code currency.Pair, size uint64) ([]LinearSwapTradeBatchResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	if size == 0 || size > linearSwapSizeLimit {
		return nil, fmt.Errorf("%w: %d is not between 1 and %d", errInvalidSize, size, linearSwapSizeLimit)
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	params.Set("size", strconv.FormatUint(size, 10))
	var resp DataResponse[[]LinearSwapTradeBatchResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/linear-swap-ex/market/history/trade", params), &resp)
	return resp.Data, err
}

// v5Cursor formats the record ID a V5 page starts from, leaving it unset when zero, as HTX starts from 0 by default
func v5Cursor(from uint64) string {
	if from == 0 {
		return ""
	}
	return strconv.FormatUint(from, 10)
}

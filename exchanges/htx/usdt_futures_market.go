package htx

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
)

// v5HistoryLimit is the most records HTX's V5 history endpoints return a page
const v5HistoryLimit = 100

// GetV5OpenInterest gets the current open interest of a USDT-margined contract
func (e *Exchange) GetV5OpenInterest(ctx context.Context, code currency.Pair) (*V5OpenInterestResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	var resp DataResponse[*V5OpenInterestResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/open_interest", params), &resp)
	return resp.Data, err
}

// GetV5AssetsDeductionCurrencies gets the currencies fees can be deducted in
func (e *Exchange) GetV5AssetsDeductionCurrencies(ctx context.Context) (*V5AssetsDeductionCurrenciesResponse, error) {
	var resp DataResponse[*V5AssetsDeductionCurrenciesResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, "/v5/market/assets_deduction_currency", &resp)
	return resp.Data, err
}

// GetV5MultiAssetsMarginCurrencies gets the currencies accepted as collateral in multi-assets margin mode
func (e *Exchange) GetV5MultiAssetsMarginCurrencies(ctx context.Context) (*V5MultiAssetsMarginCurrenciesResponse, error) {
	var resp DataResponse[*V5MultiAssetsMarginCurrenciesResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, "/v5/market/multi_assets_margin", &resp)
	return resp.Data, err
}

// GetV5EliteAccountRatio gets the long/short ratio of elite traders' accounts
func (e *Exchange) GetV5EliteAccountRatio(ctx context.Context, code currency.Pair, period string) ([]V5EliteRatioResponse, error) {
	return e.getV5EliteRatio(ctx, "/v5/market/elite_account_ratio", code, period)
}

// GetV5ElitePositionRatio gets the long/short ratio of elite traders' positions
func (e *Exchange) GetV5ElitePositionRatio(ctx context.Context, code currency.Pair, period string) ([]V5EliteRatioResponse, error) {
	return e.getV5EliteRatio(ctx, "/v5/market/elite_position_ratio", code, period)
}

func (e *Exchange) getV5EliteRatio(ctx context.Context, path string, code currency.Pair, period string) ([]V5EliteRatioResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	if period == "" {
		return nil, errPeriodUnset
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	params.Set("period", period)
	var resp DataResponse[[]V5EliteRatioResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues(path, params), &resp)
	return resp.Data, err
}

// GetV5EstimatedSettlementPrice gets the estimated settlement price of a contract, or of every contract when code is
// empty
func (e *Exchange) GetV5EstimatedSettlementPrice(ctx context.Context, code currency.Pair) ([]V5EstimatedSettlementPriceResponse, error) {
	params := url.Values{}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	var resp DataResponse[[]V5EstimatedSettlementPriceResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/estimated_settlement_price", params), &resp)
	return resp.Data, err
}

// GetV5FundingRates gets the current funding rates of between 1 and 10 contracts
func (e *Exchange) GetV5FundingRates(ctx context.Context, req *V5FundingRatesRequest) ([]V5FundingRateResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if len(req.ContractCodes) == 0 || len(req.ContractCodes) > 10 {
		return nil, errContractCodeLimitExceeded
	}
	codes := make([]string, len(req.ContractCodes))
	for i := range req.ContractCodes {
		code, err := e.formatV5ContractCode(req.ContractCodes[i])
		if err != nil {
			return nil, err
		}
		codes[i] = code
	}
	params := url.Values{}
	params.Set("contract_code", strings.Join(codes, ","))
	var resp DataResponse[[]V5FundingRateResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/funding_rate", params), &resp)
	return resp.Data, err
}

// GetV5FundingRateHistory gets a contract's past funding rates
func (e *Exchange) GetV5FundingRateHistory(ctx context.Context, req *V5FundingRateHistoryRequest) ([]V5FundingRateHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, req.From, req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	params.Set("contract_code", codeValue)
	var resp DataResponse[[]V5FundingRateHistoryResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/funding_rate_history", params), &resp)
	return resp.Data, err
}

// GetV5PriceLimits gets the highest buy and lowest sell prices allowed for a contract, or for every contract when
// code is empty
func (e *Exchange) GetV5PriceLimits(ctx context.Context, code currency.Pair) ([]V5PriceLimitResponse, error) {
	params := url.Values{}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	var resp DataResponse[[]V5PriceLimitResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/price_limit", params), &resp)
	return resp.Data, err
}

// GetV5LiquidationOrders gets the liquidation orders of a contract, or of every contract of a pair
func (e *Exchange) GetV5LiquidationOrders(ctx context.Context, req *V5LiquidationOrdersRequest) ([]V5LiquidationOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.ContractCode.IsEmpty() && req.Pair.IsEmpty() {
		return nil, errContractCodeOrPairUnset
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, req.From, req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	if !req.ContractCode.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(req.ContractCode)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	if !req.Pair.IsEmpty() {
		pairValue, err := e.formatV5ContractCode(req.Pair)
		if err != nil {
			return nil, err
		}
		params.Set("pair", pairValue)
	}
	var resp DataResponse[[]V5LiquidationOrderResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/liquidation_orders", params), &resp)
	return resp.Data, err
}

// GetV5MarketRiskLimit gets a contract's risk limit tiers, or one tier when tier is set
func (e *Exchange) GetV5MarketRiskLimit(ctx context.Context, code currency.Pair, marginMode string, tier uint64) ([]V5MarketRiskLimitResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	if marginMode != "" {
		params.Set("margin_mode", marginMode)
	}
	if tier != 0 {
		params.Set("tier", strconv.FormatUint(tier, 10))
	}
	var resp DataResponse[[]V5MarketRiskLimitResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/risk/limit", params), &resp)
	return resp.Data, err
}

// GetV5SettlementHistory gets a contract's past settlements
func (e *Exchange) GetV5SettlementHistory(ctx context.Context, req *V5SettlementHistoryRequest) ([]V5SettlementHistoryResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, req.From, req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	params.Set("contract_code", codeValue)
	var resp DataResponse[[]V5SettlementHistoryResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestUSDTMargined, common.EncodeURLValues("/v5/market/settlement_history", params), &resp)
	return resp.Data, err
}

// formatV5ContractCode formats a USDT-margined contract code, which most V5 endpoints require
func (e *Exchange) formatV5ContractCode(code currency.Pair) (string, error) {
	if code.IsEmpty() {
		return "", currency.ErrCurrencyPairEmpty
	}
	return e.FormatSymbol(code, asset.USDTMarginedFutures)
}

// v5HistoryParams returns the window and paging parameters HTX's V5 history endpoints share
func v5HistoryParams(start, end time.Time, from string, limit uint64, direction string) (url.Values, error) {
	if limit > v5HistoryLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, limit, v5HistoryLimit)
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		return nil, common.ErrStartAfterEnd
	}
	params := url.Values{}
	if !start.IsZero() {
		params.Set("start_time", strconv.FormatInt(start.UnixMilli(), 10))
	}
	if !end.IsZero() {
		params.Set("end_time", strconv.FormatInt(end.UnixMilli(), 10))
	}
	if from != "" {
		params.Set("from", from)
	}
	if limit != 0 {
		params.Set("limit", strconv.FormatUint(limit, 10))
	}
	if direction != "" {
		params.Set("direct", direction)
	}
	return params, nil
}

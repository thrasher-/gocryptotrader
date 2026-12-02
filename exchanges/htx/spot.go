package htx

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

const (
	htxAPIURL         = "https://api.huobi.pro"
	htxURL            = "https://api.hbdm.com"
	htxFuturesURL     = htxURL
	htxAPIVersion     = "1"
	htxAPIVersion2    = "2"
	tradeBaseURL      = "https://www.htx.com/"
	tradeSpot         = "trade/"
	tradeFutures      = "futures/linear_swap/exchange#contract_code="
	tradeCoinMargined = "futures/swap/exchange/#symbol="

	htxStatusSuccess = "success"
	htxStatusError   = "error"
)

// The most records HTX's spot endpoints return a request
const (
	spotKlineLimit                    = 2000
	spotTradeHistoryLimit             = 2000
	spotOpenOrdersLimit               = 500
	spotOrdersLimit                   = 100
	spotOrdersMatchLimit              = 500
	spotMarginLoanOrdersLimit         = 100
	spotDepositWithdrawalHistoryLimit = 50
)

// The record types HTX's deposit and withdrawal history takes
const (
	depositWithdrawalTypeDeposit  = "deposit"
	depositWithdrawalTypeWithdraw = "withdraw"
)

// Exchange implements exchange.IBotExchange and contains additional API methods for interacting with HTX.
type Exchange struct {
	exchange.Base
	AccountID string
	// positionModeState is 0 when idle, positive for active USDT-margined wrapper
	// submission calls, and -1 for an exclusive position mode change. Submissions
	// can overlap each other while preventing a mode change until acknowledgement.
	// It cannot account for exchange-side modifications or changes made by other clients or instances.
	positionModeState atomic.Int64
	// deliveryAliases maps each delivery alias, such as CW, to the contract it stands for until that contract delivers
	deliveryAliasesMu sync.RWMutex
	deliveryAliases   map[string]aliasContract
	// deliveryAliasesUpdated is when deliveryAliases was last fetched, so a delivered contract HTX still lists under its
	// alias is fetched again at most once per deliveryAliasRefreshInterval
	deliveryAliasesUpdated time.Time
	// positionModes caches each API key's USDT-margined position mode, which shapes every V5 order
	positionModesMu sync.RWMutex
	positionModes   map[string]string
	// now is the clock funding and delivery times are judged against, time.Now when unset; tests pin it so a recorded
	// reply's times stay in the future or the past
	now func() time.Time
}

func (e *Exchange) currentTime() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func getSignatureHost(endpoint string) (string, error) {
	parsedEndpoint, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errInvalidEndpoint, err)
	}
	if parsedEndpoint.Host == "" {
		return "", fmt.Errorf("%w: missing host", errInvalidEndpoint)
	}
	return parsedEndpoint.Host, nil
}

// GetSymbols gets the spot symbols and their trading rules
func (e *Exchange) GetSymbols(ctx context.Context) ([]SymbolResponse, error) {
	var resp DataResponse[[]SymbolResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestSpot, "/v1/common/symbols", &resp)
	return resp.Data, err
}

// GetCurrencies gets the currencies the spot API supports
func (e *Exchange) GetCurrencies(ctx context.Context) ([]currency.Code, error) {
	var resp DataResponse[[]currency.Code]
	err := e.SendHTTPRequest(ctx, exchange.RestSpot, "/v1/common/currencys", &resp)
	return resp.Data, err
}

// GetCurrenciesIncludingChains gets every currency's chains and transfer rules, or one currency's when curr is set
func (e *Exchange) GetCurrenciesIncludingChains(ctx context.Context, curr currency.Code) ([]CurrencyChainsResponse, error) {
	params := url.Values{}
	if !curr.IsEmpty() {
		params.Set("currency", curr.Lower().String())
	}
	var resp DataResponse[[]CurrencyChainsResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/v2/reference/currencies", params), &resp)
	return resp.Data, err
}

// GetCurrentServerTime gets HTX's current time
func (e *Exchange) GetCurrentServerTime(ctx context.Context) (time.Time, error) {
	var resp DataResponse[types.Time]
	err := e.SendHTTPRequest(ctx, exchange.RestSpot, "/v1/common/timestamp", &resp)
	return resp.Data.Time(), err
}

// GetSpotKline gets a spot symbol's candles, newest first
func (e *Exchange) GetSpotKline(ctx context.Context, req *KlinesRequest) ([]KlineResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.Period == "" {
		return nil, errPeriodUnset
	}
	if req.Size > spotKlineLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, req.Size, spotKlineLimit)
	}
	params := url.Values{}
	params.Set("symbol", symbol)
	params.Set("period", req.Period)
	if req.Size != 0 {
		params.Set("size", strconv.FormatUint(req.Size, 10))
	}
	var resp DataResponse[[]KlineResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/history/kline", params), &resp)
	return resp.Data, err
}

// GetMarketDetailMerged gets a spot symbol's rolling 24-hour summary with its best bid and ask
func (e *Exchange) GetMarketDetailMerged(ctx context.Context, symbol currency.Pair) (*MarketDetailMergedResponse, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	var resp *MarketDetailMergedResponse
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/detail/merged", params), &resp)
	return resp, err
}

// GetTickers gets every spot symbol's rolling 24-hour summary with its best bid and ask
func (e *Exchange) GetTickers(ctx context.Context) (*TickersResponse, error) {
	var resp *TickersResponse
	err := e.SendHTTPRequest(ctx, exchange.RestSpot, "/market/tickers", &resp)
	return resp, err
}

// GetDepth gets a spot symbol's order book
func (e *Exchange) GetDepth(ctx context.Context, req *OrderBookRequest) (*OrderBookResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.Type == "" {
		return nil, errDepthTypeUnset
	}
	params := url.Values{}
	params.Set("symbol", symbol)
	params.Set("type", string(req.Type))
	var resp TickResponse[*OrderBookResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/depth", params), &resp)
	return resp.Tick, err
}

// GetTrades gets a spot symbol's latest trades
func (e *Exchange) GetTrades(ctx context.Context, symbol currency.Pair) (*TradesResponse, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	var resp TickResponse[*TradesResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/trade", params), &resp)
	return resp.Tick, err
}

// GetTradeHistory gets a spot symbol's recent trades, newest first, grouped by match; size is at most 2000
func (e *Exchange) GetTradeHistory(ctx context.Context, symbol currency.Pair, size uint64) ([]TradesResponse, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	if size > spotTradeHistoryLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, size, spotTradeHistoryLimit)
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	if size != 0 {
		params.Set("size", strconv.FormatUint(size, 10))
	}
	var resp DataResponse[[]TradesResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/history/trade", params), &resp)
	return resp.Data, err
}

// GetLatestSpotPrice gets the price of a spot symbol's latest trade
func (e *Exchange) GetLatestSpotPrice(ctx context.Context, symbol currency.Pair) (float64, error) {
	matches, err := e.GetTradeHistory(ctx, symbol, 1)
	if err != nil {
		return 0, err
	}
	if len(matches) == 0 || len(matches[0].Trades) == 0 {
		return 0, errEmptyResult
	}
	return matches[0].Trades[0].Price, nil
}

// Get24HourMarketSummary gets a spot symbol's rolling 24-hour summary
func (e *Exchange) Get24HourMarketSummary(ctx context.Context, symbol currency.Pair) (*MarketSummary24HourResponse, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("symbol", symbolValue)
	var resp TickResponse[*MarketSummary24HourResponse]
	err = e.SendHTTPRequest(ctx, exchange.RestSpot, common.EncodeURLValues("/market/detail", params), &resp)
	return resp.Tick, err
}

// GetAccounts gets the user's accounts
func (e *Exchange) GetAccounts(ctx context.Context) ([]AccountResponse, error) {
	var resp DataResponse[[]AccountResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/account/accounts", nil, nil, &resp, false)
	return resp.Data, err
}

// GetAccountBalance gets an account's balances
func (e *Exchange) GetAccountBalance(ctx context.Context, accountID uint64) (*AccountBalanceResponse, error) {
	if accountID == 0 {
		return nil, errAccountIDUnset
	}
	var resp DataResponse[*AccountBalanceResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/account/accounts/"+strconv.FormatUint(accountID, 10)+"/balance", nil, nil, &resp, false)
	return resp.Data, err
}

// SpotNewOrder places a spot order and returns its ID
func (e *Exchange) SpotNewOrder(ctx context.Context, req *SpotOrderRequest) (uint64, error) {
	if req == nil {
		return 0, common.ErrNilPointer
	}
	if req.AccountID == 0 {
		return 0, errAccountIDUnset
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return 0, err
	}
	if req.Type == "" {
		return 0, order.ErrTypeIsInvalid
	}
	if req.Amount <= 0 {
		return 0, order.ErrAmountIsInvalid
	}
	data := &SpotOrderWireRequest{
		AccountID:     req.AccountID,
		ClientOrderID: req.ClientOrderID,
		Amount:        strconv.FormatFloat(req.Amount, 'f', -1, 64),
		Source:        req.Source,
		Symbol:        symbol,
		Type:          string(req.Type),
	}
	if req.Type != SpotOrderTypeBuyMarket && req.Type != SpotOrderTypeSellMarket {
		data.Price = strconv.FormatFloat(req.Price, 'f', -1, 64)
	}
	var resp DataResponse[string]
	if err := e.SendAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, "/order/orders/place", nil, data, &resp, false); err != nil {
		return 0, err
	}
	return parseSpotOrderID(resp.Data)
}

// CancelExistingOrder cancels a spot order and returns its ID
func (e *Exchange) CancelExistingOrder(ctx context.Context, orderID uint64) (uint64, error) {
	if orderID == 0 {
		return 0, order.ErrOrderIDNotSet
	}
	var resp DataResponse[string]
	if err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodPost, "/order/orders/"+strconv.FormatUint(orderID, 10)+"/submitcancel", nil, nil, &resp, false); err != nil {
		return 0, err
	}
	return parseSpotOrderID(resp.Data)
}

// GetOpenOrders gets the user's open spot orders
func (e *Exchange) GetOpenOrders(ctx context.Context, req *OpenOrdersRequest) ([]OrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Size > spotOpenOrdersLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, req.Size, spotOpenOrdersLimit)
	}
	params := url.Values{}
	if !req.Symbol.IsEmpty() {
		symbol, err := e.formatSpotSymbol(req.Symbol)
		if err != nil {
			return nil, err
		}
		params.Set("symbol", symbol)
	}
	if req.AccountID != "" {
		params.Set("account-id", req.AccountID)
	}
	if req.Side != "" {
		params.Set("side", req.Side)
	}
	if req.Size != 0 {
		params.Set("size", strconv.FormatUint(req.Size, 10))
	}
	var resp DataResponse[[]OrderResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/order/openOrders", params, nil, &resp, false)
	return resp.Data, err
}

// CancelOpenOrdersBatch cancels up to 100 of an account's open orders for a spot symbol. It returns an error with
// the result when some fail to cancel or more remain open
func (e *Exchange) CancelOpenOrdersBatch(ctx context.Context, accountID string, symbol currency.Pair) (*CancelOpenOrdersBatchResponse, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	data := &CancelOpenOrdersBatchWireRequest{
		AccountID: accountID,
		Symbol:    symbolValue,
	}
	var resp DataResponse[*CancelOpenOrdersBatchResponse]
	if err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodPost, "/order/orders/batchCancelOpenOrders", nil, data, &resp, false); err != nil {
		return nil, err
	}
	return resp.Data, validateCancelOpenOrdersBatchResponse(resp.Data)
}

// validateCancelOpenOrdersBatchResponse rejects a cancellation HTX reports failed orders for; a NextID other than -1
// means more open orders remain for another request to cancel
func validateCancelOpenOrdersBatchResponse(result *CancelOpenOrdersBatchResponse) error {
	if result == nil {
		return common.ErrNilPointer
	}
	if result.FailedCount > 0 {
		return fmt.Errorf("%w: %d orders failed to cancel", errOrderCancellationFailed, result.FailedCount)
	}
	return nil
}

// CancelOrderBatch cancels up to 50 spot orders by their IDs, or by their client order IDs
func (e *Exchange) CancelOrderBatch(ctx context.Context, orderIDs, clientOrderIDs []string) (*CancelOrderBatchResponse, error) {
	if len(orderIDs) == 0 && len(clientOrderIDs) == 0 {
		return nil, order.ErrOrderIDNotSet
	}
	if len(orderIDs) != 0 && len(clientOrderIDs) != 0 {
		return nil, errMixedOrderIdentifiers
	}
	if len(orderIDs) > 50 || len(clientOrderIDs) > 50 {
		return nil, fmt.Errorf("%w: maximum 50 orders", errCancelOrderLimitExceeded)
	}
	data := &CancelOrderBatchWireRequest{OrderIDs: orderIDs, ClientOrderIDs: clientOrderIDs}
	var resp DataResponse[*CancelOrderBatchResponse]
	if err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodPost, "/order/orders/batchcancel", nil, data, &resp, false); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errEmptyResult
	}
	return resp.Data, nil
}

// GetOrder gets a spot order
func (e *Exchange) GetOrder(ctx context.Context, orderID uint64) (*OrderResponse, error) {
	if orderID == 0 {
		return nil, order.ErrOrderIDNotSet
	}
	var resp DataResponse[*OrderResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/order/orders/"+strconv.FormatUint(orderID, 10), nil, nil, &resp, false)
	return resp.Data, err
}

// GetOrderMatchResults gets the trades a spot order made
func (e *Exchange) GetOrderMatchResults(ctx context.Context, orderID uint64) ([]OrderMatchResponse, error) {
	if orderID == 0 {
		return nil, order.ErrOrderIDNotSet
	}
	var resp DataResponse[[]OrderMatchResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/order/orders/"+strconv.FormatUint(orderID, 10)+"/matchresults", nil, nil, &resp, false)
	return resp.Data, err
}

// GetOrders gets a spot symbol's orders in the requested states, from a window of at most 48 hours
func (e *Exchange) GetOrders(ctx context.Context, req *OrdersRequest) ([]OrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.States == "" {
		return nil, errOrderStatesUnset
	}
	params, err := spotHistoryParams(req.StartTime, req.EndTime, req.From, req.Direction, req.Size, spotOrdersLimit)
	if err != nil {
		return nil, err
	}
	params.Set("symbol", symbol)
	params.Set("states", req.States)
	if req.Types != "" {
		params.Set("types", req.Types)
	}
	var resp DataResponse[[]OrderResponse]
	err = e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/order/orders", params, nil, &resp, false)
	return resp.Data, err
}

// GetOrdersMatch gets the trades a spot symbol's orders made, from a window of at most 48 hours
func (e *Exchange) GetOrdersMatch(ctx context.Context, req *OrdersMatchRequest) ([]OrderMatchResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return nil, err
	}
	params, err := spotHistoryParams(req.StartTime, req.EndTime, req.From, req.Direction, req.Size, spotOrdersMatchLimit)
	if err != nil {
		return nil, err
	}
	params.Set("symbol", symbol)
	if req.Types != "" {
		params.Set("types", req.Types)
	}
	var resp DataResponse[[]OrderMatchResponse]
	err = e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/order/matchresults", params, nil, &resp, false)
	return resp.Data, err
}

// MarginTransfer transfers a currency from the spot account into a symbol's isolated margin account when in is set,
// or back out of it otherwise, and returns the transfer's ID
func (e *Exchange) MarginTransfer(ctx context.Context, symbol currency.Pair, ccy currency.Code, amount float64, in bool) (uint64, error) {
	data, err := e.MarginAmountWireRequest(symbol, ccy, amount)
	if err != nil {
		return 0, err
	}
	path := "/dw/transfer-in/margin"
	if !in {
		path = "/dw/transfer-out/margin"
	}
	var resp DataResponse[uint64]
	err = e.SendAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, path, nil, data, &resp, false)
	return resp.Data, err
}

// GetMarginRates gets the isolated margin loan rates and limits of every spot symbol, or of the symbols given
func (e *Exchange) GetMarginRates(ctx context.Context, symbols currency.Pairs) ([]MarginRatesResponse, error) {
	params := url.Values{}
	if len(symbols) != 0 {
		values := make([]string, len(symbols))
		for i := range symbols {
			symbol, err := e.formatSpotSymbol(symbols[i])
			if err != nil {
				return nil, err
			}
			values[i] = symbol
		}
		params.Set("symbols", strings.Join(values, ","))
	}
	var resp DataResponse[[]MarginRatesResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/margin/loan-info", params, nil, &resp, false)
	return resp.Data, err
}

// MarginOrder borrows a currency in a symbol's isolated margin account and returns the loan's ID
func (e *Exchange) MarginOrder(ctx context.Context, symbol currency.Pair, ccy currency.Code, amount float64) (uint64, error) {
	data, err := e.MarginAmountWireRequest(symbol, ccy, amount)
	if err != nil {
		return 0, err
	}
	var resp DataResponse[uint64]
	err = e.SendAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, "/margin/orders", nil, data, &resp, false)
	return resp.Data, err
}

// MarginRepayment repays an isolated margin loan and returns the loan's ID
func (e *Exchange) MarginRepayment(ctx context.Context, orderID uint64, amount float64) (uint64, error) {
	if orderID == 0 {
		return 0, order.ErrOrderIDNotSet
	}
	if amount <= 0 {
		return 0, order.ErrAmountIsInvalid
	}
	data := &MarginRepaymentWireRequest{
		Amount: strconv.FormatFloat(amount, 'f', -1, 64),
	}
	var resp DataResponse[uint64]
	err := e.SendAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, "/margin/orders/"+strconv.FormatUint(orderID, 10)+"/repay", nil, data, &resp, false)
	return resp.Data, err
}

// GetMarginLoanOrders gets a spot symbol's isolated margin loans
func (e *Exchange) GetMarginLoanOrders(ctx context.Context, req *MarginLoanOrdersRequest) ([]MarginLoanOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	symbol, err := e.formatSpotSymbol(req.Symbol)
	if err != nil {
		return nil, err
	}
	if req.Size > spotMarginLoanOrdersLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, req.Size, spotMarginLoanOrdersLimit)
	}
	if !req.StartDate.IsZero() && !req.EndDate.IsZero() && req.StartDate.After(req.EndDate) {
		return nil, common.ErrStartAfterEnd
	}
	params := url.Values{}
	params.Set("symbol", symbol)
	if !req.StartDate.IsZero() {
		params.Set("start-date", req.StartDate.UTC().Format(time.DateOnly))
	}
	if !req.EndDate.IsZero() {
		params.Set("end-date", req.EndDate.UTC().Format(time.DateOnly))
	}
	if req.States != "" {
		params.Set("states", req.States)
	}
	if req.From != 0 {
		params.Set("from", strconv.FormatUint(req.From, 10))
	}
	if req.Direction != "" {
		params.Set("direct", req.Direction)
	}
	if req.Size != 0 {
		params.Set("size", strconv.FormatUint(req.Size, 10))
	}
	var resp DataResponse[[]MarginLoanOrderResponse]
	err = e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/margin/loan-orders", params, nil, &resp, false)
	return resp.Data, err
}

// GetMarginAccountBalance gets the user's isolated margin accounts' balances, or one symbol's when symbol is set
func (e *Exchange) GetMarginAccountBalance(ctx context.Context, symbol currency.Pair) ([]MarginAccountBalanceResponse, error) {
	params := url.Values{}
	if !symbol.IsEmpty() {
		symbolValue, err := e.formatSpotSymbol(symbol)
		if err != nil {
			return nil, err
		}
		params.Set("symbol", symbolValue)
	}
	var resp DataResponse[[]MarginAccountBalanceResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/margin/accounts/balance", params, nil, &resp, false)
	return resp.Data, err
}

// QueryDepositAddress gets the user's deposit addresses for a currency
func (e *Exchange) QueryDepositAddress(ctx context.Context, c currency.Code) ([]DepositAddressResponse, error) {
	if c.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params := url.Values{}
	params.Set("currency", c.Lower().String())
	var resp DataResponse[[]DepositAddressResponse]
	if err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/account/deposit/address", params, nil, &resp, true); err != nil {
		return nil, err
	}
	if len(resp.Data) == 0 {
		return nil, errDepositAddressMissing
	}
	return resp.Data, nil
}

// QueryWithdrawQuotas gets the user's withdrawal limits for a currency
func (e *Exchange) QueryWithdrawQuotas(ctx context.Context, c currency.Code) (*WithdrawQuotaResponse, error) {
	if c.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	params := url.Values{}
	params.Set("currency", c.Lower().String())
	var resp DataResponse[*WithdrawQuotaResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/account/withdraw/quota", params, nil, &resp, true)
	return resp.Data, err
}

// Withdraw withdraws a currency and returns the withdrawal's ID
func (e *Exchange) Withdraw(ctx context.Context, req *WithdrawRequest) (uint64, error) {
	if req == nil {
		return 0, common.ErrNilPointer
	}
	if req.Currency.IsEmpty() || req.Address == "" || req.Amount <= 0 {
		return 0, errWithdrawDetailsUnset
	}
	data := &WithdrawWireRequest{
		Address:    req.Address,
		Currency:   req.Currency.Lower().String(),
		Amount:     strconv.FormatFloat(req.Amount, 'f', -1, 64),
		AddressTag: req.AddressTag,
		Chain:      strings.ToLower(req.Chain),
	}
	if req.Fee > 0 {
		data.Fee = strconv.FormatFloat(req.Fee, 'f', -1, 64)
	}
	var resp DataResponse[uint64]
	err := e.SendAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, "/dw/withdraw/api/create", nil, data, &resp, false)
	return resp.Data, err
}

// CancelWithdraw cancels a withdrawal and returns its ID
func (e *Exchange) CancelWithdraw(ctx context.Context, withdrawID uint64) (uint64, error) {
	if withdrawID == 0 {
		return 0, errWithdrawIDUnset
	}
	var resp DataResponse[uint64]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodPost, "/dw/withdraw-virtual/"+strconv.FormatUint(withdrawID, 10)+"/cancel", nil, nil, &resp, false)
	return resp.Data, err
}

// SearchForExistedWithdrawsAndDeposits gets the user's deposits or withdrawals
func (e *Exchange) SearchForExistedWithdrawsAndDeposits(ctx context.Context, req *DepositWithdrawalHistoryRequest) ([]DepositWithdrawalResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Type != depositWithdrawalTypeDeposit && req.Type != depositWithdrawalTypeWithdraw {
		return nil, fmt.Errorf("%w: %q", errInvalidTransferType, req.Type)
	}
	if req.Size > spotDepositWithdrawalHistoryLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, req.Size, spotDepositWithdrawalHistoryLimit)
	}
	params := url.Values{}
	params.Set("type", req.Type)
	if !req.Currency.IsEmpty() {
		params.Set("currency", req.Currency.Lower().String())
	}
	if req.From != 0 {
		params.Set("from", strconv.FormatUint(req.From, 10))
	}
	if req.Size != 0 {
		params.Set("size", strconv.FormatUint(req.Size, 10))
	}
	if req.Direction != "" {
		params.Set("direct", req.Direction)
	}
	var resp DataResponse[[]DepositWithdrawalResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/query/deposit-withdraw", params, nil, &resp, false)
	return resp.Data, err
}

// GetAggregatedBalance gets the user's and its sub-users' balances added together
func (e *Exchange) GetAggregatedBalance(ctx context.Context) ([]AggregatedBalanceResponse, error) {
	var resp DataResponse[[]AggregatedBalanceResponse]
	err := e.SendAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/subuser/aggregate-balance", nil, nil, &resp, false)
	return resp.Data, err
}

// GetBatchLinearSwapContracts gets every USDT-margined contract's ticker
func (e *Exchange) GetBatchLinearSwapContracts(ctx context.Context) ([]FuturesBatchTickerResponse, error) {
	var resp TicksResponse[[]FuturesBatchTickerResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestFutures, "/v2/linear-swap-ex/market/detail/batch_merged", &resp)
	return resp.Ticks, err
}

// GetBatchFuturesContracts gets every coin-margined delivery futures contract's ticker
func (e *Exchange) GetBatchFuturesContracts(ctx context.Context) ([]FuturesBatchTickerResponse, error) {
	var resp TicksResponse[[]FuturesBatchTickerResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestFutures, "/v2/market/detail/batch_merged", &resp)
	return resp.Ticks, err
}

// GetBatchCoinMarginSwapContracts gets every coin-margined swap contract's ticker
func (e *Exchange) GetBatchCoinMarginSwapContracts(ctx context.Context) ([]FuturesBatchTickerResponse, error) {
	var resp TicksResponse[[]FuturesBatchTickerResponse]
	err := e.SendHTTPRequest(ctx, exchange.RestFutures, "/v2/swap-ex/market/detail/batch_merged", &resp)
	return resp.Ticks, err
}

// GetFee returns an estimate of fee based on type of transaction
func (e *Exchange) GetFee(feeBuilder *exchange.FeeBuilder) (float64, error) {
	var fee float64
	if feeBuilder.FeeType == exchange.OfflineTradeFee || feeBuilder.FeeType == exchange.CryptocurrencyTradeFee {
		fee = calculateTradingFee(feeBuilder.Pair, feeBuilder.PurchasePrice, feeBuilder.Amount)
	}
	if fee < 0 {
		fee = 0
	}

	return fee, nil
}

func calculateTradingFee(c currency.Pair, price, amount float64) float64 {
	if c.IsCryptoFiatPair() {
		return 0.001 * price * amount
	}
	return 0.002 * price * amount
}

// formatSpotSymbol formats a spot symbol, which every spot endpoint taking one requires
func (e *Exchange) formatSpotSymbol(symbol currency.Pair) (string, error) {
	if symbol.IsEmpty() {
		return "", currency.ErrCurrencyPairEmpty
	}
	return e.FormatSymbol(symbol, asset.Spot)
}

// MarginAmountWireRequest returns the body HTX's isolated margin transfer and loan endpoints share
func (e *Exchange) MarginAmountWireRequest(symbol currency.Pair, ccy currency.Code, amount float64) (*MarginAmountWireRequest, error) {
	symbolValue, err := e.formatSpotSymbol(symbol)
	if err != nil {
		return nil, err
	}
	if ccy.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	if amount <= 0 {
		return nil, order.ErrAmountIsInvalid
	}
	return &MarginAmountWireRequest{
		Symbol:   symbolValue,
		Currency: ccy.Lower().String(),
		Amount:   strconv.FormatFloat(amount, 'f', -1, 64),
	}, nil
}

// parseSpotOrderID parses the order ID HTX's spot order placement and cancellation send as a string
func parseSpotOrderID(orderID string) (uint64, error) {
	id, err := strconv.ParseUint(orderID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("error parsing order ID %q: %w", orderID, err)
	}
	return id, nil
}

// spotHistoryParams returns the window and paging parameters HTX's spot order history endpoints share
func spotHistoryParams(start, end time.Time, from uint64, direction string, size, maximumSize uint64) (url.Values, error) {
	if size > maximumSize {
		return nil, fmt.Errorf("%w: %d is above %d", errLimitAboveMaximum, size, maximumSize)
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		return nil, common.ErrStartAfterEnd
	}
	params := url.Values{}
	if !start.IsZero() {
		params.Set("start-time", strconv.FormatInt(start.UnixMilli(), 10))
	}
	if !end.IsZero() {
		params.Set("end-time", strconv.FormatInt(end.UnixMilli(), 10))
	}
	if from != 0 {
		params.Set("from", strconv.FormatUint(from, 10))
	}
	if direction != "" {
		params.Set("direct", direction)
	}
	if size != 0 {
		params.Set("size", strconv.FormatUint(size, 10))
	}
	return params, nil
}

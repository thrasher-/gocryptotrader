package htx

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
)

// v5AlgoCancelLimit is the most strategy orders HTX cancels a request
const v5AlgoCancelLimit = 10

// PlaceV5AlgoOrder places a strategy order: take profit, stop loss, trigger or trailing stop
func (e *Exchange) PlaceV5AlgoOrder(ctx context.Context, req *V5AlgoOrderRequest) ([]V5AlgoAcknowledgementResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.ContractCode == "" {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if req.Type == "" {
		return nil, fmt.Errorf("%w: strategy order type must be set", errInvalidOrderType)
	}
	if req.Side == "" {
		return nil, order.ErrSideIsInvalid
	}
	if req.MarginMode == "" {
		return nil, errMarginModeUnset
	}
	var resp DataResponse[[]V5AlgoAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/algo/order", nil, req, &resp)
	return resp.Data, err
}

// CancelV5AlgoOrders cancels up to 10 strategy orders
func (e *Exchange) CancelV5AlgoOrders(ctx context.Context, req []*V5CancelAlgoOrderRequest) ([]V5AlgoAcknowledgementResponse, error) {
	if len(req) == 0 {
		return nil, common.ErrEmptyParams
	}
	if len(req) > v5AlgoCancelLimit {
		return nil, fmt.Errorf("%w: %d is above %d", errCancelOrderLimitExceeded, len(req), v5AlgoCancelLimit)
	}
	for _, cancel := range req {
		if cancel == nil {
			return nil, common.ErrNilPointer
		}
		if cancel.ContractCode == "" {
			return nil, currency.ErrCurrencyPairEmpty
		}
		if cancel.AlgoID == "" && cancel.AlgoClientOrderID == "" {
			return nil, order.ErrOrderIDNotSet
		}
	}
	var resp DataResponse[[]V5AlgoAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/algo/cancel_orders", nil, req, &resp)
	return resp.Data, err
}

// GetV5AlgoOrder gets a strategy order of a type, such as trigger, by its algo ID or client order ID; HTX uses the algo
// ID when both are set
func (e *Exchange) GetV5AlgoOrder(ctx context.Context, algoID, algoClientOrderID, orderType string) ([]V5AlgoOrderResponse, error) {
	if algoID == "" && algoClientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if orderType == "" {
		return nil, fmt.Errorf("%w: strategy order type must be set", errInvalidOrderType)
	}
	params := url.Values{}
	if algoID != "" {
		params.Set("algo_id", algoID)
	}
	if algoClientOrderID != "" {
		params.Set("algo_client_order_id", algoClientOrderID)
	}
	params.Set("type", orderType)
	var resp DataResponse[[]V5AlgoOrderResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/algo/order", params, nil, &resp)
	return resp.Data, err
}

// GetV5OpenAlgoOrders gets strategy orders not yet triggered
func (e *Exchange) GetV5OpenAlgoOrders(ctx context.Context, req *V5OpenAlgoOrdersRequest) ([]V5AlgoOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Type == "" {
		return nil, fmt.Errorf("%w: strategy order type must be set", errInvalidOrderType)
	}
	params, err := v5HistoryParams(time.Time{}, time.Time{}, v5Cursor(req.From), req.Limit, req.Direction)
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
	if req.AlgoID != "" {
		params.Set("algo_id", req.AlgoID)
	}
	if req.AlgoClientOrderID != "" {
		params.Set("algo_client_order_id", req.AlgoClientOrderID)
	}
	params.Set("type", req.Type)
	var resp DataResponse[[]V5AlgoOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/algo/order/opens", params, nil, &resp)
	return resp.Data, err
}

// GetV5AlgoOrderHistory gets triggered, cancelled and failed strategy orders
func (e *Exchange) GetV5AlgoOrderHistory(ctx context.Context, req *V5AlgoOrderHistoryRequest) ([]V5AlgoOrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Type == "" {
		return nil, fmt.Errorf("%w: strategy order type must be set", errInvalidOrderType)
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, v5Cursor(req.From), req.Limit, req.Direction)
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
	if req.MarginMode != "" {
		params.Set("margin_mode", req.MarginMode)
	}
	if req.States != "" {
		params.Set("states", req.States)
	}
	params.Set("type", req.Type)
	var resp DataResponse[[]V5AlgoOrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/algo/order/history", params, nil, &resp)
	return resp.Data, err
}

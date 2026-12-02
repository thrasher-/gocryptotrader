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
	"github.com/thrasher-corp/gocryptotrader/types"
)

// v5CancelAfterMinimumTimeout is the shortest dead man's switch timeout HTX takes
const v5CancelAfterMinimumTimeout = 5 * time.Second

// PlaceV5Order places a USDT-margined order
func (e *Exchange) PlaceV5Order(ctx context.Context, req *V5OrderRequest) (*V5OrderAcknowledgementResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	var resp DataResponse[*V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/order", nil, req, &resp)
	return resp.Data, err
}

// PlaceV5BatchOrders places several USDT-margined orders; each acknowledgement's Code and Message report its order
func (e *Exchange) PlaceV5BatchOrders(ctx context.Context, req []*V5OrderRequest) ([]V5OrderAcknowledgementResponse, error) {
	if len(req) == 0 {
		return nil, common.ErrEmptyParams
	}
	for _, o := range req {
		if err := o.Validate(); err != nil {
			return nil, err
		}
	}
	var resp DataResponse[[]V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/batch_orders", nil, req, &resp)
	return resp.Data, err
}

// CancelV5Order cancels a USDT-margined order by its order ID or client order ID; HTX uses the order ID when both are
// set
func (e *Exchange) CancelV5Order(ctx context.Context, code currency.Pair, orderID, clientOrderID string) (*V5OrderAcknowledgementResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	if orderID == "" && clientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	req := &V5CancelOrderRequest{
		ContractCode:  codeValue,
		OrderID:       orderID,
		ClientOrderID: clientOrderID,
	}
	var resp DataResponse[*V5OrderAcknowledgementResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/cancel_order", nil, req, &resp)
	return resp.Data, err
}

// CancelV5BatchOrders cancels up to 10 of a contract's orders; each acknowledgement's Code and Message report its order
func (e *Exchange) CancelV5BatchOrders(ctx context.Context, req *V5CancelBatchOrdersRequest) ([]V5OrderAcknowledgementResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	var resp DataResponse[[]V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/cancel_batch_orders", nil, req, &resp)
	return resp.Data, err
}

// CancelAllV5Orders cancels every open order, other than strategy orders, matching the optional contract, side and
// position side
func (e *Exchange) CancelAllV5Orders(ctx context.Context, code currency.Pair, side, positionSide string) ([]V5OrderAcknowledgementResponse, error) {
	req := &V5CancelAllOrdersRequest{
		Side:         side,
		PositionSide: positionSide,
	}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		req.ContractCode = codeValue
	}
	var resp DataResponse[[]V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/cancel_all_orders", nil, req, &resp)
	return resp.Data, err
}

// CloseV5Position closes a position at market
func (e *Exchange) CloseV5Position(ctx context.Context, req *V5ClosePositionRequest) (*V5OrderAcknowledgementResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.ContractCode == "" {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if req.MarginMode == "" {
		return nil, errMarginModeUnset
	}
	if req.PositionSide == "" {
		return nil, errPositionSideUnset
	}
	var resp DataResponse[*V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/position", nil, req, &resp)
	return resp.Data, err
}

// CloseAllV5Positions closes every position at market; each acknowledgement's Code and Message report its position
func (e *Exchange) CloseAllV5Positions(ctx context.Context) ([]V5OrderAcknowledgementResponse, error) {
	var resp DataResponse[[]V5OrderAcknowledgementResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/position_all", nil, nil, &resp)
	return resp.Data, err
}

// GetV5OpenOrders gets open USDT-margined orders, oldest first
func (e *Exchange) GetV5OpenOrders(ctx context.Context, req *V5OpenOrdersRequest) ([]V5OrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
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
	if req.MarginMode != "" {
		params.Set("margin_mode", req.MarginMode)
	}
	if req.OrderID != "" {
		params.Set("order_id", req.OrderID)
	}
	if req.ClientOrderID != "" {
		params.Set("client_order_id", req.ClientOrderID)
	}
	var resp DataResponse[[]V5OrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/trade/order/opens", params, nil, &resp)
	return resp.Data, err
}

// GetV5OrderDetails gets a contract's executions of the last three days
func (e *Exchange) GetV5OrderDetails(ctx context.Context, req *V5OrderDetailsRequest) ([]V5OrderDetailResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, v5Cursor(req.From), req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	params.Set("contract_code", codeValue)
	if req.OrderID != "" {
		params.Set("order_id", req.OrderID)
	}
	var resp DataResponse[[]V5OrderDetailResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/trade/order/details", params, nil, &resp)
	return resp.Data, err
}

// GetV5OrderHistory gets a contract's filled and cancelled orders
func (e *Exchange) GetV5OrderHistory(ctx context.Context, req *V5OrderHistoryRequest) ([]V5OrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.MarginMode == "" {
		return nil, errMarginModeUnset
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, v5Cursor(req.From), req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	params.Set("contract_code", codeValue)
	params.Set("margin_mode", req.MarginMode)
	if req.States != "" {
		params.Set("states", req.States)
	}
	if req.Type != "" {
		params.Set("type", req.Type)
	}
	if req.PriceMatch != "" {
		params.Set("price_match", req.PriceMatch)
	}
	if req.TimeInForce != "" {
		params.Set("time_in_force", req.TimeInForce)
	}
	var resp DataResponse[[]V5OrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/trade/order/history", params, nil, &resp)
	return resp.Data, err
}

// GetV5Order gets a USDT-margined order
func (e *Exchange) GetV5Order(ctx context.Context, req *V5OrderInfoRequest) (*V5OrderResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	codeValue, err := e.formatV5ContractCode(req.ContractCode)
	if err != nil {
		return nil, err
	}
	if req.OrderID == "" && req.ClientOrderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	if req.MarginMode != "" {
		params.Set("margin_mode", req.MarginMode)
	}
	if req.OrderID != "" {
		params.Set("order_id", req.OrderID)
	}
	if req.ClientOrderID != "" {
		params.Set("client_order_id", req.ClientOrderID)
	}
	var resp DataResponse[*V5OrderResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/trade/order", params, nil, &resp)
	return resp.Data, err
}

// SetV5CancelAfter turns the dead man's switch on or off: while on, HTX cancels every open order unless it is set again
// within timeout, which is 5 seconds when zero and can be no shorter
func (e *Exchange) SetV5CancelAfter(ctx context.Context, enabled bool, timeout time.Duration) (*V5CancelAfterResponse, error) {
	if timeout != 0 && timeout < v5CancelAfterMinimumTimeout {
		return nil, fmt.Errorf("%w: %s is below %s", errInvalidTimeout, timeout, v5CancelAfterMinimumTimeout)
	}
	req := &V5CancelAfterRequest{OnOff: "0", TimeOut: types.Number(timeout.Milliseconds())}
	if enabled {
		req.OnOff = "1"
	}
	var resp DataResponse[*V5CancelAfterResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/trade/cancel-after", nil, req, &resp)
	return resp.Data, err
}

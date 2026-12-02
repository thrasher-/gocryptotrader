package htx

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// positionModeChanging reserves positionModeState for one exclusive mode change.
// The negative value distinguishes it from zero (idle) and positive submission counts.
const positionModeChanging = -1

// GetV5OpenPositions gets the account's USDT-margined positions, or a contract's when code is set
func (e *Exchange) GetV5OpenPositions(ctx context.Context, code currency.Pair) ([]V5OpenPositionResponse, error) {
	params := url.Values{}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	var resp DataResponse[[]V5OpenPositionResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/trade/position/opens", params, nil, &resp)
	return resp.Data, err
}

// GetV5Leverage gets contracts' leverage and the leverage they can be set to; every filter is optional
func (e *Exchange) GetV5Leverage(ctx context.Context, code currency.Pair, marginMode, positionSide string) ([]V5LeverageResponse, error) {
	params := url.Values{}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	if marginMode != "" {
		params.Set("margin_mode", marginMode)
	}
	if positionSide != "" {
		params.Set("position_side", positionSide)
	}
	var resp DataResponse[[]V5LeverageResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/position/lever", params, nil, &resp)
	return resp.Data, err
}

// SetV5Leverage sets a contract's leverage
func (e *Exchange) SetV5Leverage(ctx context.Context, req *V5SetLeverageRequest) (*V5SetLeverageResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.ContractCode == "" {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if req.MarginMode == "" {
		return nil, errMarginModeUnset
	}
	if req.LeverageRate <= 0 {
		return nil, fmt.Errorf("%w: %v", errInvalidLeverage, req.LeverageRate)
	}
	var resp DataResponse[*V5SetLeverageResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/position/lever", nil, req, &resp)
	return resp.Data, err
}

// GetV5PositionMode gets the account's position mode
func (e *Exchange) GetV5PositionMode(ctx context.Context) (*V5PositionModeResponse, error) {
	var resp DataResponse[*V5PositionModeResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/position/mode", nil, nil, &resp)
	return resp.Data, err
}

// SetV5PositionMode sets the account's position mode: single_side or dual_side
func (e *Exchange) SetV5PositionMode(ctx context.Context, positionMode string) (*V5PositionModeResponse, error) {
	if positionMode == "" {
		return nil, fmt.Errorf("%w: position mode must be set", errInvalidPositionMode)
	}
	// Reserving idle state atomically excludes existing submissions and competing mode changes.
	if !e.positionModeState.CompareAndSwap(0, positionModeChanging) {
		return nil, errPositionModeInUse
	}
	defer e.positionModeState.Store(0)
	var resp DataResponse[*V5PositionModeResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/position/mode", nil, &V5SetPositionModeRequest{PositionMode: positionMode}, &resp)
	if err != nil || resp.Data == nil || resp.Data.PositionMode == "" {
		e.forgetPositionMode(ctx)
		return resp.Data, err
	}
	e.cachePositionMode(ctx, resp.Data.PositionMode)
	return resp.Data, nil
}

// cachedPositionMode returns the position mode last read or set for the request's API key
func (e *Exchange) cachedPositionMode(ctx context.Context) (string, bool) {
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return "", false
	}
	e.positionModesMu.RLock()
	defer e.positionModesMu.RUnlock()
	mode, ok := e.positionModes[creds.Key]
	return mode, ok
}

// cachePositionMode records the position mode of the request's API key
func (e *Exchange) cachePositionMode(ctx context.Context, mode string) {
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return
	}
	e.positionModesMu.Lock()
	defer e.positionModesMu.Unlock()
	if e.positionModes == nil {
		e.positionModes = make(map[string]string)
	}
	e.positionModes[creds.Key] = mode
}

// forgetPositionMode drops the request's API key's position mode, so the next order reads it from HTX again; done
// when the mode may have changed outside GoCryptoTrader, such as when HTX refuses an order
func (e *Exchange) forgetPositionMode(ctx context.Context) {
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return
	}
	e.positionModesMu.Lock()
	defer e.positionModesMu.Unlock()
	delete(e.positionModes, creds.Key)
}

// acquirePositionModeForSubmission prevents a mode change while a wrapper reads
// the mode and awaits its order acknowledgement. After successful acquisition,
// the caller must defer positionModeState.Add(-1) to release its submission count.
func (e *Exchange) acquirePositionModeForSubmission(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		active := e.positionModeState.Load()
		if active < 0 {
			return errPositionModeInUse
		}
		// CAS makes checking for a mode change and counting this submission atomic,
		// so a setter cannot reserve idle state between those operations.
		if e.positionModeState.CompareAndSwap(active, active+1) {
			return nil
		}
	}
}

// GetV5PositionRiskLimit gets the risk limits of the account's positions' current tiers; every filter is optional
func (e *Exchange) GetV5PositionRiskLimit(ctx context.Context, code currency.Pair, marginMode, positionSide string) ([]V5PositionRiskLimitResponse, error) {
	params := url.Values{}
	if !code.IsEmpty() {
		codeValue, err := e.formatV5ContractCode(code)
		if err != nil {
			return nil, err
		}
		params.Set("contract_code", codeValue)
	}
	if marginMode != "" {
		params.Set("margin_mode", marginMode)
	}
	if positionSide != "" {
		params.Set("position_side", positionSide)
	}
	var resp DataResponse[[]V5PositionRiskLimitResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/position/risk/limit", params, nil, &resp)
	return resp.Data, err
}

// GetV5PositionRiskLimitTiers gets a contract's position risk limit tiers
func (e *Exchange) GetV5PositionRiskLimitTiers(ctx context.Context, code currency.Pair, marginMode string) ([]V5PositionRiskLimitTierResponse, error) {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("contract_code", codeValue)
	if marginMode != "" {
		params.Set("margin_mode", marginMode)
	}
	var resp DataResponse[[]V5PositionRiskLimitTierResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/position/risk/limit_tier", params, nil, &resp)
	return resp.Data, err
}

// AdjustV5PositionMargin adds margin to an isolated position or removes margin from it
func (e *Exchange) AdjustV5PositionMargin(ctx context.Context, req *V5AdjustPositionMarginRequest) error {
	if req == nil {
		return common.ErrNilPointer
	}
	if req.ContractCode == "" {
		return currency.ErrCurrencyPairEmpty
	}
	if req.PositionSide == "" {
		return errPositionSideUnset
	}
	if req.Type == "" {
		return fmt.Errorf("%w: margin adjustment type must be set", errInvalidRequestType)
	}
	if req.Amount <= 0 {
		return fmt.Errorf("%w: %v", errInvalidTransferAmount, req.Amount)
	}
	// HTX replies with null data, so only the reply's status matters
	var resp DataResponse[any]
	return e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestUSDTMargined, http.MethodPost, "/v5/position/margin", nil, req, &resp)
}

// SwitchLinearSwapLeverage sets a USDT-margined contract's leverage for the account's position mode
func (e *Exchange) SwitchLinearSwapLeverage(ctx context.Context, code currency.Pair, leverage uint64, crossMargin bool, side order.Side) error {
	codeValue, err := e.formatV5ContractCode(code)
	if err != nil {
		return err
	}
	marginMode := marginModeIsolated
	if crossMargin {
		marginMode = marginModeCross
	}
	var positionSide string
	switch {
	case side == order.UnknownSide:
	case side.IsLong():
		positionSide = "long"
	case side.IsShort():
		positionSide = "short"
	default:
		return order.ErrSideIsInvalid
	}
	positionMode, err := e.getV5PositionModeName(ctx)
	if err != nil {
		return err
	}
	if positionMode == "single_side" {
		positionSide = "both"
	} else if positionSide == "" && !crossMargin {
		return order.ErrSideIsInvalid
	}
	_, err = e.SetV5Leverage(ctx, &V5SetLeverageRequest{
		ContractCode: codeValue,
		MarginMode:   marginMode,
		PositionSide: positionSide,
		LeverageRate: types.Number(leverage),
	})
	return err
}

package htx

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
)

// GetV5AccountBalance gets a USDT-margined account's balance
func (e *Exchange) GetV5AccountBalance(ctx context.Context) (*V5AccountBalanceResponse, error) {
	var resp DataResponse[*V5AccountBalanceResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/account/balance", nil, nil, &resp)
	return resp.Data, err
}

// SetV5AssetMode sets the account's asset mode and returns the mode HTX's reply carries. The caller compares it with the
// mode requested, since HTX's documented reply can carry another
func (e *Exchange) SetV5AssetMode(ctx context.Context, assetMode uint64) (*V5AssetModeResponse, error) {
	var resp DataResponse[*V5AssetModeResponse]
	if err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/account/asset_mode", nil, &V5SetAssetModeRequest{AssetMode: assetMode}, &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errAssetModeUnconfirmed
	}
	return resp.Data, nil
}

// GetV5AssetMode gets the account's asset mode
func (e *Exchange) GetV5AssetMode(ctx context.Context) (*V5AssetModeResponse, error) {
	var resp DataResponse[*V5AssetModeResponse]
	if err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/account/asset_mode", nil, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errAssetModeUnconfirmed
	}
	return resp.Data, nil
}

// SetV5FeeDeductionCurrency sets whether the account's trading fees are deducted in another currency, such as HTX; only
// a main account can set it
func (e *Exchange) SetV5FeeDeductionCurrency(ctx context.Context, req *V5SetFeeDeductionCurrencyRequest) (*V5FeeDeductionCurrencyResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.DeductionCurrency.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	var resp DataResponse[*V5FeeDeductionCurrencyResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodPost, "/v5/account/fee_deduction_currency", nil, req, &resp)
	return resp.Data, err
}

// GetV5FeeDeductionCurrency gets whether the account's trading fees are deducted in another currency
func (e *Exchange) GetV5FeeDeductionCurrency(ctx context.Context) (*V5FeeDeductionCurrencyResponse, error) {
	var resp DataResponse[*V5FeeDeductionCurrencyResponse]
	err := e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/account/fee_deduction_currency", nil, nil, &resp)
	return resp.Data, err
}

// GetV5AccountBills gets the account's financial records
func (e *Exchange) GetV5AccountBills(ctx context.Context, req *V5AccountBillsRequest) ([]V5AccountBillResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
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
	if req.Type != "" {
		params.Set("type", req.Type)
	}
	var resp DataResponse[[]V5AccountBillResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestUSDTMargined, http.MethodGet, "/v5/account/bills", params, nil, &resp)
	return resp.Data, err
}

// V5UniversalTransfer transfers funds between account types, such as spot and USDT-margined contracts
func (e *Exchange) V5UniversalTransfer(ctx context.Context, req *V5UniversalTransferRequest) (*V5UniversalTransferResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	if req.Amount == 0 || req.Amount > math.MaxInt64 {
		return nil, fmt.Errorf("%w: %d", errInvalidTransferAmount, req.Amount)
	}
	if req.Currency.IsEmpty() {
		return nil, currency.ErrCurrencyCodeEmpty
	}
	if req.FromAccountType == "" || req.ToAccountType == "" {
		return nil, fmt.Errorf("%w: from and to account types must be set", errInvalidTransferType)
	}
	var resp DataResponse[*V5UniversalTransferResponse]
	err := e.FuturesAuthenticatedHTTPRequest(request.WithRetryNotAllowed(ctx), exchange.RestSpot, http.MethodPost, "/v5/account/universal_transfer", nil, req, &resp)
	return resp.Data, err
}

// GetV5UniversalTransferRecords gets the account's transfers between account types
func (e *Exchange) GetV5UniversalTransferRecords(ctx context.Context, req *V5UniversalTransferRecordsRequest) ([]V5UniversalTransferRecordResponse, error) {
	if req == nil {
		return nil, common.ErrNilPointer
	}
	params, err := v5HistoryParams(req.StartTime, req.EndTime, v5Cursor(req.From), req.Limit, req.Direction)
	if err != nil {
		return nil, err
	}
	if req.TransferID != 0 {
		params.Set("transfer_id", strconv.FormatUint(req.TransferID, 10))
	}
	if !req.Currency.IsEmpty() {
		params.Set("currency", req.Currency.String())
	}
	if req.Status != "" {
		params.Set("status", req.Status)
	}
	var resp DataResponse[[]V5UniversalTransferRecordResponse]
	err = e.FuturesAuthenticatedHTTPRequest(ctx, exchange.RestSpot, http.MethodGet, "/v5/account/universal_transfer_records", params, nil, &resp)
	return resp.Data, err
}

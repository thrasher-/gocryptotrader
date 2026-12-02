package htx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
)

func TestV5OrderRequestValidate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		request *V5OrderRequest
		wantErr error
	}{
		{name: "nil", wantErr: common.ErrNilPointer},
		{name: "no contract code", request: &V5OrderRequest{MarginMode: "cross", Side: "buy", Type: "limit", Volume: 1}, wantErr: currency.ErrCurrencyPairEmpty},
		{name: "no margin mode", request: &V5OrderRequest{ContractCode: "BTC-USDT", Side: "buy", Type: "limit", Volume: 1}, wantErr: errMarginModeUnset},
		{name: "no side", request: &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Type: "limit", Volume: 1}, wantErr: order.ErrSideIsInvalid},
		{name: "no type", request: &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Volume: 1}, wantErr: errInvalidOrderType},
		{name: "no volume", request: &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "limit"}, wantErr: order.ErrAmountIsInvalid},
		{name: "negative volume", request: &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "limit", Volume: -1}, wantErr: order.ErrAmountIsInvalid},
		{name: "market order", request: &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "market", Volume: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.request.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "Validate must return the expected validation error")
				return
			}
			require.NoError(t, err, "Validate must accept an order setting every required field")
		})
	}
}

func TestV5OrderAcknowledgementResponseUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, payload string
		exp           V5OrderAcknowledgementResponse
		wantErr       bool
	}{
		{name: "unsigned code", payload: `{"code":18446744073709551615}`, exp: V5OrderAcknowledgementResponse{Code: 18446744073709551615}},
		{name: "negative code", payload: `{"code":-1}`, wantErr: true},
		{name: "string identifiers", payload: `{"order_id":"123","client_order_id":"456"}`, exp: V5OrderAcknowledgementResponse{OrderID: "123", ClientOrderID: "456"}},
		{name: "bare identifiers", payload: `{"order_id":1358944503420903424,"client_order_id":1358944503420903425}`, exp: V5OrderAcknowledgementResponse{OrderID: "1358944503420903424", ClientOrderID: "1358944503420903425"}},
		{name: "batch member", payload: `{"code":1061,"message":"Incorrect order state","order_id":"1"}`, exp: V5OrderAcknowledgementResponse{Code: 1061, Message: "Incorrect order state", OrderID: "1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var result V5OrderAcknowledgementResponse
			err := json.Unmarshal([]byte(tc.payload), &result)
			if tc.wantErr {
				require.Error(t, err, "Unmarshal must reject a negative acknowledgement code")
				return
			}
			require.NoError(t, err, "Unmarshal must not error")
			assert.Equal(t, tc.exp, result, "Unmarshal should keep every identifier's exact value")
		})
	}
}

func TestV5CancelBatchOrdersRequestValidate(t *testing.T) {
	t.Parallel()
	eleven := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
	for _, tc := range []struct {
		name    string
		request *V5CancelBatchOrdersRequest
		wantErr error
	}{
		{name: "nil", wantErr: common.ErrNilPointer},
		{name: "no contract code", request: &V5CancelBatchOrdersRequest{OrderIDs: []string{"1"}}, wantErr: currency.ErrCurrencyPairEmpty},
		{name: "empty", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT"}, wantErr: order.ErrOrderIDNotSet},
		{name: "mixed", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}, ClientOrderIDs: []string{"2"}}, wantErr: errMixedOrderIdentifiers},
		{name: "empty order ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{""}}, wantErr: order.ErrOrderIDNotSet},
		{name: "empty client ID", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{""}}, wantErr: order.ErrOrderIDNotSet},
		{name: "order IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: []string{"1"}}},
		{name: "client IDs", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: []string{"2"}}},
		{name: "ten orders", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: eleven[:10]}},
		{name: "eleven orders", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: eleven}, wantErr: errCancelOrderLimitExceeded},
		{name: "eleven client orders", request: &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", ClientOrderIDs: eleven}, wantErr: errCancelOrderLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.request.Validate()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "Validate must return the expected validation error")
				return
			}
			require.NoError(t, err, "Validate must accept one identifier kind within the limit")
		})
	}
}

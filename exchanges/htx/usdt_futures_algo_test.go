package htx

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// placeLiveV5TestAlgoOrder places a BTC-USDT trigger buy of one contract at half the last price, so it never triggers,
// and cancels it once the test ends
func placeLiveV5TestAlgoOrder(t *testing.T) string {
	t.Helper()
	price := liveV5TestPrice(t)
	result, err := e.PlaceV5AlgoOrder(t.Context(), &V5AlgoOrderRequest{
		ContractCode:     "BTC-USDT",
		Type:             "trigger",
		PositionSide:     liveV5TestPositionSide(t),
		Side:             "buy",
		MarginMode:       "cross",
		Volume:           1,
		Price:            price,
		TriggerPrice:     price,
		TriggerPriceType: "last",
	})
	require.NoError(t, err, "PlaceV5AlgoOrder must not error")
	require.Len(t, result, 1, "PlaceV5AlgoOrder must acknowledge the order")
	require.NotEmpty(t, result[0].AlgoID, "PlaceV5AlgoOrder must return the order's algo ID")
	t.Cleanup(func() {
		_, _ = e.CancelV5AlgoOrders(context.WithoutCancel(t.Context()), []*V5CancelAlgoOrderRequest{{ContractCode: "BTC-USDT", AlgoID: result[0].AlgoID}})
	})
	return result[0].AlgoID
}

func TestPlaceV5AlgoOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5AlgoOrderRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5AlgoOrderRequest{Type: "trigger", Side: "buy", MarginMode: "cross"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no type", req: &V5AlgoOrderRequest{ContractCode: "BTC-USDT", Side: "buy", MarginMode: "cross"}, err: errInvalidOrderType},
		{name: "no side", req: &V5AlgoOrderRequest{ContractCode: "BTC-USDT", Type: "trigger", MarginMode: "cross"}, err: order.ErrSideIsInvalid},
		{name: "no margin mode", req: &V5AlgoOrderRequest{ContractCode: "BTC-USDT", Type: "trigger", Side: "buy"}, err: errMarginModeUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.PlaceV5AlgoOrder(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "PlaceV5AlgoOrder must reject an invalid request")
		})
	}
	for _, tc := range []struct{ name, priceMatch string }{
		{name: "price match unset"},
		{name: "price match set", priceMatch: "optimal_5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			priceMatch := tc.priceMatch
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the strategy order body should decode") {
					if priceMatch == "" {
						assert.NotContains(t, body, "price_match", "an unset price match should be left out")
					} else {
						assert.Equal(t, priceMatch, body["price_match"], "a price match should be sent")
					}
					assert.NotContains(t, body, "price_type", "the English table's price_type key should never be sent")
				}
				_, err := w.Write([]byte(`{"code":200,"data":[{"algo_id":"1"}]}`))
				assert.NoError(t, err, "Write should not error")
			}))
			_, err := ex.PlaceV5AlgoOrder(t.Context(), &V5AlgoOrderRequest{ContractCode: "BTC-USDT", Type: "trigger", PositionSide: "long", Side: "buy", MarginMode: "cross", Volume: 1, PriceMatch: priceMatch})
			require.NoError(t, err, "PlaceV5AlgoOrder must not error")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assert.NotEmpty(t, placeLiveV5TestAlgoOrder(t), "PlaceV5AlgoOrder should place the strategy order")
			return
		}
		result, err := e.PlaceV5AlgoOrder(t.Context(), &V5AlgoOrderRequest{
			ContractCode:               "ETH-USDT",
			Type:                       "tpsl",
			PositionSide:               "long",
			Side:                       "sell",
			AlgoClientOrderID:          "314499733684306",
			MarginMode:                 "cross",
			Volume:                     1,
			TakeProfitTriggerPrice:     800000,
			TakeProfitType:             "market",
			TakeProfitTriggerPriceType: "last",
			StopLossTriggerPrice:       100,
			StopLossType:               "market",
			StopLossTriggerPriceType:   "last",
		})
		require.NoError(t, err, "PlaceV5AlgoOrder must not error")
		exp := []V5AlgoAcknowledgementResponse{
			{
				AlgoID:            "1455859601501908993",
				AlgoClientOrderID: "314499733684306",
			},
			{
				AlgoID:            "1455859601501908992",
				AlgoClientOrderID: "314499733684306",
			},
		}
		assert.Equal(t, exp, result, "PlaceV5AlgoOrder should decode the acknowledgements")
	})
}

func TestCancelV5AlgoOrders(t *testing.T) {
	t.Parallel()
	eleven := make([]*V5CancelAlgoOrderRequest, 11)
	for i := range eleven {
		eleven[i] = &V5CancelAlgoOrderRequest{ContractCode: "BTC-USDT", AlgoID: strconv.Itoa(i + 1)}
	}
	for _, tc := range []struct {
		name string
		req  []*V5CancelAlgoOrderRequest
		err  error
	}{
		{name: "no orders", err: common.ErrEmptyParams},
		{name: "more orders than the maximum", req: eleven, err: errCancelOrderLimitExceeded},
		{name: "nil order", req: []*V5CancelAlgoOrderRequest{eleven[0], nil}, err: common.ErrNilPointer},
		{name: "no contract code", req: []*V5CancelAlgoOrderRequest{{AlgoID: "1"}}, err: currency.ErrCurrencyPairEmpty},
		{name: "no identifiers", req: []*V5CancelAlgoOrderRequest{eleven[0], {ContractCode: "BTC-USDT"}}, err: order.ErrOrderIDNotSet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CancelV5AlgoOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "CancelV5AlgoOrders must reject an invalid request")
		})
	}
	t.Run("maximum orders", func(t *testing.T) {
		t.Parallel()
		ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body []V5CancelAlgoOrderRequest
			if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body), "the cancellation body should decode") {
				assert.Len(t, body, 10, "every cancellation should be sent")
			}
			_, err := w.Write([]byte(`{"code":200,"data":[]}`))
			assert.NoError(t, err, "Write should not error")
		}))
		_, err := ex.CancelV5AlgoOrders(t.Context(), eleven[:10])
		require.NoError(t, err, "CancelV5AlgoOrders must take the maximum number of orders")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			algoID := placeLiveV5TestAlgoOrder(t)
			result, err := e.CancelV5AlgoOrders(t.Context(), []*V5CancelAlgoOrderRequest{{ContractCode: "BTC-USDT", AlgoID: algoID}})
			require.NoError(t, err, "CancelV5AlgoOrders must not error")
			require.Len(t, result, 1, "CancelV5AlgoOrders must acknowledge the cancellation")
			assert.Equal(t, algoID, result[0].AlgoID, "CancelV5AlgoOrders should cancel the order placed")
			return
		}
		result, err := e.CancelV5AlgoOrders(t.Context(), []*V5CancelAlgoOrderRequest{
			{ContractCode: "BTC-USDT", AlgoID: "1329854623927160832", AlgoClientOrderID: "1329854623927160832"},
			{ContractCode: "BTC-USDT", AlgoID: "1329854624082350080", AlgoClientOrderID: "1329854624082350080"},
		})
		require.NoError(t, err, "CancelV5AlgoOrders must not error")
		exp := []V5AlgoAcknowledgementResponse{
			{
				Code:              200,
				Message:           "Success",
				AlgoID:            "1329854623927160832",
				AlgoClientOrderID: "1329854623927160832",
			},
			{
				Code:              200,
				Message:           "Success",
				AlgoID:            "1329854624082350080",
				AlgoClientOrderID: "1329854624082350080",
			},
		}
		assert.Equal(t, exp, result, "CancelV5AlgoOrders should decode the acknowledgements")
	})
}

func TestGetV5AlgoOrder(t *testing.T) {
	t.Parallel()
	t.Run("no identifiers", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5AlgoOrder(t.Context(), "", "", "trigger")
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "GetV5AlgoOrder must require an identifier")
	})
	t.Run("no type", func(t *testing.T) {
		t.Parallel()
		_, err := e.GetV5AlgoOrder(t.Context(), "1", "", "")
		require.ErrorIs(t, err, errInvalidOrderType, "GetV5AlgoOrder must require a strategy order type")
	})
	for _, tc := range []struct{ name, raw string }{
		{name: "large quoted ID", raw: `"9223372036854775807"`},
		{name: "large bare ID", raw: `9223372036854775807`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(`{"code":200,"data":[{"id":` + tc.raw + `}]}`))
				assert.NoError(t, err, "Write should not error")
			}))
			result, err := ex.GetV5AlgoOrder(t.Context(), "1", "", "trigger")
			require.NoError(t, err, "GetV5AlgoOrder must not error")
			exp := []V5AlgoOrderResponse{{ID: testPreciseNumber(t, "9223372036854775807")}}
			assert.Equal(t, exp, result, "GetV5AlgoOrder should keep every digit of the ID")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		algoID, orderType := "1455519071773233152", "trailing_stop"
		if !mockTests {
			open, err := e.GetV5OpenAlgoOrders(t.Context(), &V5OpenAlgoOrdersRequest{ContractCode: btcusdtPair, Type: "trigger", Limit: 1})
			require.NoError(t, err, "GetV5OpenAlgoOrders must not error")
			if len(open) == 0 {
				t.Skip("The account has no open BTC-USDT trigger order to look up")
			}
			algoID, orderType = open[0].AlgoID, "trigger"
		}
		result, err := e.GetV5AlgoOrder(t.Context(), algoID, "", orderType)
		require.NoError(t, err, "GetV5AlgoOrder must not error")
		if mockTests {
			exp := []V5AlgoOrderResponse{
				{
					ID:                testPreciseNumber(t, "140324"),
					AlgoID:            "1455519071773233152",
					AlgoClientOrderID: "1111111111111111124",
					ContractCode:      "ETH-USDT",
					Volume:            types.Number(1),
					Type:              "trailing_stop",
					State:             "active",
					PositionSide:      "short",
					MarginMode:        "cross",
					Side:              "sell",
					ActivePrice:       types.Number(99999),
					OrderPriceType:    "formula_price",
					CallbackRate:      types.Number(0.01),
					RelationOrderID:   "-1",
					CreatedTime:       types.Time(time.UnixMilli(1767064388947)),
					UpdatedTime:       types.Time(time.UnixMilli(1767064389028)),
					OrderSource:       "api",
				},
			}
			assert.Equal(t, exp, result, "GetV5AlgoOrder should decode the strategy order")
			return
		}
		require.Len(t, result, 1, "GetV5AlgoOrder must return the order looked up")
		assert.Equal(t, algoID, result[0].AlgoID, "GetV5AlgoOrder should return the order looked up")
	})
}

func TestGetV5OpenAlgoOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5OpenAlgoOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no type", req: &V5OpenAlgoOrdersRequest{Limit: 10}, err: errInvalidOrderType},
		{name: "limit above the maximum", req: &V5OpenAlgoOrdersRequest{Type: "trigger", Limit: 101}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5OpenAlgoOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5OpenAlgoOrders must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5OpenAlgoOrdersRequest{Type: "trigger"}
		if !mockTests {
			req = &V5OpenAlgoOrdersRequest{ContractCode: btcusdtPair, Type: "trigger", Limit: 10}
		}
		result, err := e.GetV5OpenAlgoOrders(t.Context(), req)
		require.NoError(t, err, "GetV5OpenAlgoOrders must not error")
		if mockTests {
			exp := []V5AlgoOrderResponse{
				{
					ID:             testPreciseNumber(t, "141383"),
					AlgoID:         "1455983435683549184",
					ContractCode:   "ETH-USDT",
					Volume:         types.Number(1),
					Type:           "trailing_stop",
					State:          "canceled",
					PositionSide:   "long",
					MarginMode:     "isolated",
					Side:           "sell",
					ActivePrice:    types.Number(100500),
					OrderPriceType: "optimal_5",
					CallbackRate:   types.Number(0.05),
					ReduceOnly:     true,
					CreatedTime:    types.Time(time.UnixMilli(1767175101932)),
					UpdatedTime:    types.Time(time.UnixMilli(1767176769551)),
					OrderSource:    "api",
				},
			}
			assert.Equal(t, exp, result, "GetV5OpenAlgoOrders should decode the strategy orders")
			return
		}
		for i := range result {
			assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5OpenAlgoOrders should return order %d of the requested contract", i)
			assert.Equalf(t, "trigger", result[i].Type, "GetV5OpenAlgoOrders should return order %d of the requested type", i)
		}
	})
}

func TestGetV5AlgoOrderHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5AlgoOrderHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no type", req: &V5AlgoOrderHistoryRequest{Limit: 10}, err: errInvalidOrderType},
		{name: "limit above the maximum", req: &V5AlgoOrderHistoryRequest{Type: "trigger", Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5AlgoOrderHistoryRequest{Type: "trigger", StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5AlgoOrderHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5AlgoOrderHistory must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5AlgoOrderHistoryRequest{Type: "trigger"}
		if !mockTests {
			end := time.Now().UTC()
			req = &V5AlgoOrderHistoryRequest{ContractCode: btcusdtPair, MarginMode: "cross", Type: "trigger", StartTime: end.Add(-24 * time.Hour), EndTime: end, Limit: 10}
		}
		result, err := e.GetV5AlgoOrderHistory(t.Context(), req)
		require.NoError(t, err, "GetV5AlgoOrderHistory must not error")
		if mockTests {
			exp := []V5AlgoOrderResponse{
				{
					ID:               testPreciseNumber(t, "142352"),
					AlgoID:           "1451163482782412800",
					ContractCode:     "BTC-USDT",
					Volume:           types.Number(1),
					Type:             "trigger",
					State:            "effective",
					PositionSide:     "long",
					MarginMode:       "isolated",
					Side:             "buy",
					PriceMatch:       "optimal_5",
					TriggerPrice:     types.Number(22029),
					TriggerPriceType: "last",
					ActualVolume:     types.Number(1),
					ActualPrice:      types.Number(22029.074),
					ActualTime:       types.Time(time.UnixMilli(1766025949178)),
					RelationOrderID:  "1451163539788017664",
					CreatedTime:      types.Time(time.UnixMilli(1766025935609)),
					UpdatedTime:      types.Time(time.UnixMilli(1766025992991)),
					OrderSource:      "web",
				},
			}
			assert.Equal(t, exp, result, "GetV5AlgoOrderHistory should decode the strategy orders")
			return
		}
		for i := range result {
			assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5AlgoOrderHistory should return order %d of the requested contract", i)
		}
	})
}

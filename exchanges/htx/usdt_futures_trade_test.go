package htx

import (
	"context"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/types"
)

var (
	// testV5ContractCode is the dated contract HTX's documented order examples trade
	testV5ContractCode = currency.NewPairWithDelimiter("BTC", "USDT-241115", "-")
	// testV5DocumentedOrder is an order HTX's documented order examples place
	testV5DocumentedOrder = V5OrderRequest{ContractCode: "BTC-USDT-241115", MarginMode: "cross", PositionSide: "long", Side: "buy", Type: "limit", Price: 5000, Volume: 1, TimeInForce: "gtc", PriceProtect: true}
)

// liveV5TestPrice returns half BTC-USDT's last price, rounded to its 0.1 price tick, far enough from the market for an
// order there to rest unfilled
func liveV5TestPrice(t *testing.T) types.Number {
	t.Helper()
	overview, err := e.GetLinearSwapMarketOverview(t.Context(), btcusdtPair)
	require.NoError(t, err, "GetLinearSwapMarketOverview must not error")
	require.NotNil(t, overview, "GetLinearSwapMarketOverview must return the market overview")
	price := math.Round(overview.Close.Float64()*5) / 10
	require.Positive(t, price, "the live test price must be positive")
	return types.Number(price)
}

// liveV5TestPositionSide returns the position side a long order takes in the account's position mode
func liveV5TestPositionSide(t *testing.T) string {
	t.Helper()
	mode, err := e.GetV5PositionMode(t.Context())
	require.NoError(t, err, "GetV5PositionMode must not error")
	require.NotNil(t, mode, "GetV5PositionMode must return the position mode")
	if mode.PositionMode == "dual_side" {
		return "long"
	}
	return "both"
}

// liveV5TestOrderRequest returns a post-only BTC-USDT buy of one contract at liveV5TestPrice
func liveV5TestOrderRequest(t *testing.T) *V5OrderRequest {
	t.Helper()
	return &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", PositionSide: liveV5TestPositionSide(t), Side: "buy", Type: "post_only", Price: liveV5TestPrice(t), Volume: 1}
}

// cancelLiveV5TestOrderOnCleanup cancels an order the test placed once it ends, whether or not the test cancelled it;
// cancelling an order already cancelled fails harmlessly
func cancelLiveV5TestOrderOnCleanup(t *testing.T, orderID string) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = e.CancelV5Order(context.WithoutCancel(t.Context()), btcusdtPair, orderID, "")
	})
}

// placeLiveV5TestOrder places liveV5TestOrderRequest's order and returns its ID, cancelling it once the test ends
func placeLiveV5TestOrder(t *testing.T) string {
	t.Helper()
	result, err := e.PlaceV5Order(t.Context(), liveV5TestOrderRequest(t))
	require.NoError(t, err, "PlaceV5Order must not error")
	require.NotNil(t, result, "PlaceV5Order must acknowledge the order")
	require.NotEmpty(t, result.OrderID, "PlaceV5Order must return the order's ID")
	cancelLiveV5TestOrderOnCleanup(t, result.OrderID)
	return result.OrderID
}

func TestPlaceV5Order(t *testing.T) {
	t.Parallel()
	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		_, err := e.PlaceV5Order(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrNilPointer, "PlaceV5Order must reject a nil request")
	})
	t.Run("invalid order", func(t *testing.T) {
		t.Parallel()
		_, err := e.PlaceV5Order(t.Context(), &V5OrderRequest{ContractCode: "BTC-USDT", MarginMode: "cross", Side: "buy", Type: "limit"})
		require.ErrorIs(t, err, order.ErrAmountIsInvalid, "PlaceV5Order must validate the order")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			assert.NotEmpty(t, placeLiveV5TestOrder(t), "PlaceV5Order should place the order")
			return
		}
		req := testV5DocumentedOrder
		req.TakeProfitTriggerPrice, req.TakeProfitOrderPrice, req.TakeProfitTriggerPriceType, req.TakeProfitType = 6000, 6000, "last", "limit"
		req.StopLossTriggerPrice, req.StopLossOrderPrice, req.StopLossTriggerPriceType, req.StopLossType = 4000, 4000, "last", "limit"
		result, err := e.PlaceV5Order(t.Context(), &req)
		require.NoError(t, err, "PlaceV5Order must not error")
		exp := &V5OrderAcknowledgementResponse{OrderID: "1329503956647878656", ClientOrderID: "1329503956647878656"}
		assert.Equal(t, exp, result, "PlaceV5Order should decode the acknowledgement")
	})
}

func TestPlaceV5BatchOrders(t *testing.T) {
	t.Parallel()
	t.Run("no orders", func(t *testing.T) {
		t.Parallel()
		_, err := e.PlaceV5BatchOrders(t.Context(), nil)
		require.ErrorIs(t, err, common.ErrEmptyParams, "PlaceV5BatchOrders must reject an empty batch")
	})
	t.Run("invalid order", func(t *testing.T) {
		t.Parallel()
		valid := testV5DocumentedOrder
		_, err := e.PlaceV5BatchOrders(t.Context(), []*V5OrderRequest{&valid, {ContractCode: "BTC-USDT", Side: "buy", Type: "limit", Volume: 1}})
		require.ErrorIs(t, err, errMarginModeUnset, "PlaceV5BatchOrders must validate every order")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			orders := []*V5OrderRequest{liveV5TestOrderRequest(t), liveV5TestOrderRequest(t)}
			result, err := e.PlaceV5BatchOrders(t.Context(), orders)
			require.NoError(t, err, "PlaceV5BatchOrders must not error")
			require.Len(t, result, len(orders), "PlaceV5BatchOrders must acknowledge every order")
			for i := range result {
				cancelLiveV5TestOrderOnCleanup(t, result[i].OrderID)
				assert.Equalf(t, uint64(200), result[i].Code, "PlaceV5BatchOrders should place order %d", i)
			}
			return
		}
		orders := make([]*V5OrderRequest, 5)
		for i := range orders {
			req := testV5DocumentedOrder
			orders[i] = &req
		}
		result, err := e.PlaceV5BatchOrders(t.Context(), orders)
		require.NoError(t, err, "PlaceV5BatchOrders must not error")
		exp := []V5OrderAcknowledgementResponse{
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854623927160832",
				ClientOrderID: "1329854623927160832",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624082350080",
				ClientOrderID: "1329854624082350080",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624141070336",
				ClientOrderID: "1329854624141070336",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624195596288",
				ClientOrderID: "1329854624195596288",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624258510848",
				ClientOrderID: "1329854624258510848",
			},
		}
		assert.Equal(t, exp, result, "PlaceV5BatchOrders should decode the acknowledgements")
	})
}

func TestCancelV5Order(t *testing.T) {
	t.Parallel()
	t.Run("no contract code", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelV5Order(t.Context(), currency.EMPTYPAIR, "1", "")
		require.ErrorIs(t, err, currency.ErrCurrencyPairEmpty, "CancelV5Order must require a contract code")
	})
	t.Run("no identifiers", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelV5Order(t.Context(), btcusdtPair, "", "")
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "CancelV5Order must require an identifier")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			orderID := placeLiveV5TestOrder(t)
			result, err := e.CancelV5Order(t.Context(), btcusdtPair, orderID, "")
			require.NoError(t, err, "CancelV5Order must not error")
			require.NotNil(t, result, "CancelV5Order must acknowledge the cancellation")
			assert.Equal(t, orderID, result.OrderID, "CancelV5Order should cancel the order placed")
			return
		}
		result, err := e.CancelV5Order(t.Context(), testV5ContractCode, "1329854625038651392", "1329854625038651392")
		require.NoError(t, err, "CancelV5Order must not error")
		exp := &V5OrderAcknowledgementResponse{OrderID: "1329854625038651392", ClientOrderID: "1329854625038651392"}
		assert.Equal(t, exp, result, "CancelV5Order should decode the acknowledgement")
	})
}

func TestCancelV5BatchOrders(t *testing.T) {
	t.Parallel()
	t.Run("invalid request", func(t *testing.T) {
		t.Parallel()
		_, err := e.CancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT"})
		require.ErrorIs(t, err, order.ErrOrderIDNotSet, "CancelV5BatchOrders must validate the request")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			orderIDs := []string{placeLiveV5TestOrder(t), placeLiveV5TestOrder(t)}
			result, err := e.CancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{ContractCode: "BTC-USDT", OrderIDs: orderIDs})
			require.NoError(t, err, "CancelV5BatchOrders must not error")
			require.Len(t, result, len(orderIDs), "CancelV5BatchOrders must acknowledge every cancellation")
			for i := range result {
				assert.Containsf(t, orderIDs, result[i].OrderID, "CancelV5BatchOrders should cancel order %d placed", i)
			}
			return
		}
		result, err := e.CancelV5BatchOrders(t.Context(), &V5CancelBatchOrdersRequest{
			ContractCode: "BTC-USDT-241115",
			OrderIDs:     []string{"1329854623927160832", "1329854624082350080", "1329854624141070336", "1329854624195596288"},
		})
		require.NoError(t, err, "CancelV5BatchOrders must not error")
		exp := []V5OrderAcknowledgementResponse{
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624141070336",
				ClientOrderID: "1329854624141070336",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624082350080",
				ClientOrderID: "1329854624082350080",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854623927160832",
				ClientOrderID: "1329854623927160832",
			},
			{
				Code:          200,
				Message:       "成功",
				OrderID:       "1329854624195596288",
				ClientOrderID: "1329854624195596288",
			},
		}
		assert.Equal(t, exp, result, "CancelV5BatchOrders should decode the acknowledgements")
	})
}

func TestCancelAllV5Orders(t *testing.T) {
	t.Parallel()
	skipLiveUnlessCanManipulate(t)
	if !mockTests {
		orderID := placeLiveV5TestOrder(t)
		result, err := e.CancelAllV5Orders(t.Context(), btcusdtPair, "buy", "")
		require.NoError(t, err, "CancelAllV5Orders must not error")
		ids := make([]string, len(result))
		for i := range result {
			ids[i] = result[i].OrderID
		}
		assert.Contains(t, ids, orderID, "CancelAllV5Orders should cancel the order placed")
		return
	}
	result, err := e.CancelAllV5Orders(t.Context(), testV5ContractCode, "buy", "long")
	require.NoError(t, err, "CancelAllV5Orders must not error")
	exp := []V5OrderAcknowledgementResponse{
		{
			Code:          200,
			Message:       "成功",
			OrderID:       "1329854624317231104",
			ClientOrderID: "1329854624317231104",
		},
		{
			Code:          200,
			Message:       "成功",
			OrderID:       "1329854624434671616",
			ClientOrderID: "1329854624434671616",
		},
		{
			Code:          200,
			Message:       "成功",
			OrderID:       "1329854624824741888",
			ClientOrderID: "1329854624824741888",
		},
		{
			Code:          200,
			Message:       "成功",
			OrderID:       "1329854624686329856",
			ClientOrderID: "1329854624686329856",
		},
		{
			Code:          200,
			Message:       "成功",
			OrderID:       "1329854624258510848",
			ClientOrderID: "1329854624258510848",
		},
	}
	assert.Equal(t, exp, result, "CancelAllV5Orders should decode the acknowledgements")
}

func TestCloseV5Position(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5ClosePositionRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5ClosePositionRequest{MarginMode: "cross", PositionSide: "long"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no margin mode", req: &V5ClosePositionRequest{ContractCode: "BTC-USDT", PositionSide: "long"}, err: errMarginModeUnset},
		{name: "no position side", req: &V5ClosePositionRequest{ContractCode: "BTC-USDT", MarginMode: "cross"}, err: errPositionSideUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.CloseV5Position(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "CloseV5Position must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			_, err := e.CloseV5Position(t.Context(), &V5ClosePositionRequest{ContractCode: "INVALID-USDT", MarginMode: "cross", PositionSide: "long"})
			require.ErrorIs(t, err, request.ErrAuthRequestFailed, "HTX must refuse to close a position in an unknown contract")
			return
		}
		result, err := e.CloseV5Position(t.Context(), &V5ClosePositionRequest{ContractCode: "BTC-USDT-241129", MarginMode: "cross", PositionSide: "long", ClientOrderID: "1330969352647610368"})
		require.NoError(t, err, "CloseV5Position must not error")
		exp := &V5OrderAcknowledgementResponse{OrderID: "1339200243479453696", ClientOrderID: "1330969352647610368"}
		assert.Equal(t, exp, result, "CloseV5Position should decode the acknowledgement")
	})
}

func TestCloseAllV5Positions(t *testing.T) {
	t.Parallel()
	skipLiveUnlessCanManipulate(t)
	result, err := e.CloseAllV5Positions(t.Context())
	require.NoError(t, err, "CloseAllV5Positions must not error")
	if mockTests {
		exp := []V5OrderAcknowledgementResponse{{Code: 200, Message: "Success", OrderID: "1339201278633680896", ClientOrderID: "1339201278633680896"}}
		assert.Equal(t, exp, result, "CloseAllV5Positions should decode the acknowledgements")
		return
	}
	for i := range result {
		assert.Equalf(t, uint64(200), result[i].Code, "CloseAllV5Positions should close position %d", i)
	}
}

func TestGetV5OpenOrders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5OpenOrdersRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "limit above the maximum", req: &V5OpenOrdersRequest{Limit: 101}, err: errLimitAboveMaximum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5OpenOrders(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5OpenOrders must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5OpenOrdersRequest{MarginMode: "cross", From: 1331225286568849408, Limit: 2, Direction: "next"}
		if !mockTests {
			req = &V5OpenOrdersRequest{ContractCode: btcusdtPair, MarginMode: "cross", Limit: 10}
		}
		result, err := e.GetV5OpenOrders(t.Context(), req)
		require.NoError(t, err, "GetV5OpenOrders must not error")
		if mockTests {
			exp := []V5OrderResponse{
				{
					ID:               "1331226415994253312",
					ContractCode:     "BTC-USDT-241122",
					Side:             "buy",
					PositionSide:     "long",
					Type:             "limit",
					PriceMatch:       "optimal_20",
					OrderID:          "1331226415994253312",
					ClientOrderID:    "1331226415994253312",
					MarginMode:       "cross",
					Price:            types.Number(6409.114),
					Volume:           types.Number(1),
					LeverageRate:     types.Number(5),
					State:            V5OrderState("new"),
					OrderSource:      "web",
					TimeInForce:      "gtc",
					TakeProfitType:   "0",
					StopLossType:     "0",
					ContractType:     "this_week",
					CreatedTime:      types.Time(time.UnixMilli(1737430710575)),
					UpdatedTime:      types.Time(time.UnixMilli(1737455579520)),
					SelfMatchPrevent: "cancel_both",
				},
				{
					ID:               "1331268439239704576",
					ContractCode:     "BTC-USDT-241129",
					Side:             "buy",
					PositionSide:     "long",
					Type:             "limit",
					OrderID:          "1331268439239704576",
					ClientOrderID:    "1331268439239704576",
					MarginMode:       "cross",
					Price:            types.Number(5000),
					Volume:           types.Number(1),
					LeverageRate:     types.Number(5),
					State:            V5OrderState("ACTIVE"),
					OrderSource:      "api",
					TimeInForce:      "gtc",
					TakeProfitType:   "0",
					StopLossType:     "0",
					ContractType:     "next_week",
					CreatedTime:      types.Time(time.UnixMilli(1737440729999)),
					UpdatedTime:      types.Time(time.UnixMilli(1737455579520)),
					SelfMatchPrevent: "cancel_both",
				},
			}
			assert.Equal(t, exp, result, "GetV5OpenOrders should decode the orders")
			return
		}
		for i := range result {
			assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5OpenOrders should return order %d of the requested contract", i)
			assert.Equalf(t, "cross", result[i].MarginMode, "GetV5OpenOrders should return order %d of the requested margin mode", i)
		}
	})
}

func TestGetV5OrderDetails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5OrderDetailsRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5OrderDetailsRequest{OrderID: "1"}, err: currency.ErrCurrencyPairEmpty},
		{name: "limit above the maximum", req: &V5OrderDetailsRequest{ContractCode: btcusdtPair, Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5OrderDetailsRequest{ContractCode: btcusdtPair, StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5OrderDetails(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5OrderDetails must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5OrderDetailsRequest{ContractCode: btcusdtPair, OrderID: "1343541341268738048"}
		if !mockTests {
			end := time.Now().UTC()
			req = &V5OrderDetailsRequest{ContractCode: btcusdtPair, StartTime: end.Add(-24 * time.Hour), EndTime: end, Limit: 10}
		}
		result, err := e.GetV5OrderDetails(t.Context(), req)
		require.NoError(t, err, "GetV5OrderDetails must not error")
		if mockTests {
			exp := []V5OrderDetailResponse{
				{
					ID:            "1124147771",
					ContractCode:  "BTC-USDT",
					OrderID:       "1343541341268738048",
					TradeID:       "100000032538647",
					Side:          "sell",
					PositionSide:  "short",
					OrderType:     "1",
					MarginMode:    "cross",
					Type:          "limit",
					Role:          "TAKER",
					TradePrice:    types.Number(31400),
					TradeVolume:   types.Number(1),
					TradeTurnover: types.Number(31.4),
					CreatedTime:   types.Time(time.UnixMilli(1740366817564)),
					UpdatedTime:   types.Time(time.UnixMilli(1740366817564)),
					OrderSource:   "api",
					FeeCurrency:   currency.USDT,
					TradeFee:      types.Number(0.01884),
					ContractType:  "swap",
				},
			}
			assert.Equal(t, exp, result, "GetV5OrderDetails should decode the executions")
			return
		}
		for i := range result {
			assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5OrderDetails should return execution %d of the requested contract", i)
			assert.NotEmptyf(t, result[i].TradeID, "GetV5OrderDetails should return execution %d's trade ID", i)
		}
	})
}

func TestGetV5OrderHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5OrderHistoryRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5OrderHistoryRequest{MarginMode: "cross"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no margin mode", req: &V5OrderHistoryRequest{ContractCode: btcusdtPair}, err: errMarginModeUnset},
		{name: "limit above the maximum", req: &V5OrderHistoryRequest{ContractCode: btcusdtPair, MarginMode: "cross", Limit: 101}, err: errLimitAboveMaximum},
		{name: "start after end", req: &V5OrderHistoryRequest{ContractCode: btcusdtPair, MarginMode: "cross", StartTime: time.UnixMilli(2), EndTime: time.UnixMilli(1)}, err: common.ErrStartAfterEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5OrderHistory(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5OrderHistory must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		result, err := e.GetV5OrderHistory(t.Context(), &V5OrderHistoryRequest{ContractCode: btcusdtPair, MarginMode: "cross"})
		require.NoError(t, err, "GetV5OrderHistory must not error")
		if mockTests {
			exp := []V5OrderResponse{
				{
					ID:                "1342444059268263936",
					ContractCode:      "BTC-USDT",
					Side:              "buy",
					PositionSide:      "short",
					Type:              "market",
					OrderID:           "1342444059150655488",
					ClientOrderID:     "1342444059150655488",
					MarginMode:        "cross",
					Volume:            types.Number(6),
					LeverageRate:      types.Number(20),
					State:             V5OrderState("filled"),
					OrderSource:       "api",
					ReduceOnly:        true,
					TimeInForce:       "gtc",
					TradeAveragePrice: types.Number(31769.5),
					TradeVolume:       types.Number(6),
					TradeTurnover:     types.Number(190.617),
					FeeCurrency:       "USDT",
					Fee:               types.Number(-0.1143702),
					Profit:            types.Number(-0.304),
					ContractType:      "swap",
					SelfMatchPrevent:  "cancel_both",
				},
				{
					ID:               "1342152155381149696",
					ContractCode:     "BTC-USDT",
					Side:             "buy",
					PositionSide:     "both",
					Type:             "limit",
					OrderID:          "1342152155259641856",
					ClientOrderID:    "1342151603610202112",
					MarginMode:       "cross",
					Price:            types.Number(4100.6),
					Volume:           types.Number(6),
					LeverageRate:     types.Number(20),
					State:            V5OrderState("canceled"),
					OrderSource:      "tpsl",
					ReduceOnly:       true,
					TimeInForce:      "gtc",
					CancelVolume:     types.Number(6),
					FeeCurrency:      "USDT",
					ContractType:     "swap",
					SelfMatchPrevent: "cancel_both",
				},
				{
					ID:                         "1342151603528183808",
					ContractCode:               "BTC-USDT",
					Side:                       "sell",
					PositionSide:               "both",
					Type:                       "limit",
					OrderID:                    "1342151603389898752",
					ClientOrderID:              "1342151603389898752",
					MarginMode:                 "cross",
					Price:                      types.Number(4000.601),
					Volume:                     types.Number(6),
					LeverageRate:               types.Number(20),
					State:                      V5OrderState("filled"),
					OrderSource:                "api",
					TimeInForce:                "gtc",
					TakeProfitTriggerPrice:     types.Number(1.8),
					TakeProfitOrderPrice:       types.Number(1.8),
					TakeProfitType:             "limit",
					TakeProfitTriggerPriceType: "last",
					StopLossTriggerPrice:       types.Number(4100.601),
					StopLossOrderPrice:         types.Number(4100.6),
					StopLossType:               "limit",
					StopLossTriggerPriceType:   "last",
					TradeAveragePrice:          types.Number(31350.5),
					TradeVolume:                types.Number(2),
					TradeTurnover:              types.Number(62.701),
					FeeCurrency:                "USDT",
					Fee:                        types.Number(-0.0376206),
					ContractType:               "swap",
					SelfMatchPrevent:           "cancel_both",
				},
			}
			assert.Equal(t, exp, result, "GetV5OrderHistory should decode the orders")
			return
		}
		for i := range result {
			assert.Equalf(t, "BTC-USDT", result[i].ContractCode, "GetV5OrderHistory should return order %d of the requested contract", i)
		}
	})
	t.Run("next page", func(t *testing.T) {
		t.Parallel()
		if mockTests {
			t.Skip("Paging needs the live order history")
		}
		skipLiveWithoutCredentials(t)
		end := time.Now().UTC()
		req := V5OrderHistoryRequest{ContractCode: btcusdtPair, MarginMode: "cross", StartTime: end.Add(-24 * time.Hour), EndTime: end, Limit: 2}
		first, err := e.GetV5OrderHistory(t.Context(), &req)
		require.NoError(t, err, "GetV5OrderHistory must not error")
		if len(first) < 2 {
			t.Skip("The account needs two recent BTC-USDT cross margin orders to page through")
		}
		req.From, err = strconv.ParseUint(first[1].ID, 10, 64)
		require.NoError(t, err, "the order history cursor must be numeric")
		req.Direction = "next"
		second, err := e.GetV5OrderHistory(t.Context(), &req)
		require.NoError(t, err, "GetV5OrderHistory must accept the returned cursor")
		for i := range second {
			assert.NotEqualf(t, first[0].OrderID, second[i].OrderID, "GetV5OrderHistory should return order %d after the first page's", i)
		}
	})
}

func TestGetV5Order(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		req  *V5OrderInfoRequest
		err  error
	}{
		{name: "nil request", err: common.ErrNilPointer},
		{name: "no contract code", req: &V5OrderInfoRequest{OrderID: "1"}, err: currency.ErrCurrencyPairEmpty},
		{name: "no identifiers", req: &V5OrderInfoRequest{ContractCode: btcusdtPair}, err: order.ErrOrderIDNotSet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := e.GetV5Order(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.err, "GetV5Order must reject an invalid request")
		})
	}
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		req := &V5OrderInfoRequest{ContractCode: btcusdtPair, MarginMode: "cross", OrderID: "1463958523020918784"}
		if !mockTests {
			open, err := e.GetV5OpenOrders(t.Context(), &V5OpenOrdersRequest{ContractCode: btcusdtPair, MarginMode: "cross", Limit: 1})
			require.NoError(t, err, "GetV5OpenOrders must not error")
			if len(open) == 0 {
				t.Skip("The account has no open BTC-USDT cross margin order to look up")
			}
			req.OrderID = open[0].OrderID
		}
		result, err := e.GetV5Order(t.Context(), req)
		require.NoError(t, err, "GetV5Order must not error")
		require.NotNil(t, result, "GetV5Order must return the order")
		if mockTests {
			exp := &V5OrderResponse{
				ID:               "1463958523020918784",
				ContractCode:     "BTC-USDT",
				Side:             "buy",
				PositionSide:     "long",
				Type:             "limit",
				OrderID:          "1463958523020918784",
				ClientOrderID:    "5",
				MarginMode:       "cross",
				Price:            types.Number(5000),
				LeverageRate:     types.Number(10),
				State:            V5OrderState("new"),
				OrderSource:      "api",
				TimeInForce:      "gtc",
				TakeProfitType:   "0",
				StopLossType:     "0",
				PriceProtect:     true,
				ContractType:     "swap",
				CreatedTime:      types.Time(time.UnixMilli(1769076510922)),
				UpdatedTime:      types.Time(time.UnixMilli(1769076510922)),
				SelfMatchPrevent: "cancel_taker",
			}
			assert.Equal(t, exp, result, "GetV5Order should decode the order")
			return
		}
		assert.Equal(t, req.OrderID, result.OrderID, "GetV5Order should return the order looked up")
	})
}

func TestSetV5CancelAfter(t *testing.T) {
	t.Parallel()
	t.Run("timeout below the minimum", func(t *testing.T) {
		t.Parallel()
		_, err := e.SetV5CancelAfter(t.Context(), true, v5CancelAfterMinimumTimeout-time.Millisecond)
		require.ErrorIs(t, err, errInvalidTimeout, "SetV5CancelAfter must reject a timeout below the minimum")
	})
	t.Run("negative timeout", func(t *testing.T) {
		t.Parallel()
		_, err := e.SetV5CancelAfter(t.Context(), true, -v5CancelAfterMinimumTimeout)
		require.ErrorIs(t, err, errInvalidTimeout, "SetV5CancelAfter must reject a negative timeout")
	})
	t.Run("documented reply", func(t *testing.T) {
		t.Parallel()
		skipLiveUnlessCanManipulate(t)
		if !mockTests {
			// Turning the switch off leaves no timer armed to cancel the account's orders
			result, err := e.SetV5CancelAfter(t.Context(), false, 0)
			require.NoError(t, err, "SetV5CancelAfter must not error")
			require.NotNil(t, result, "SetV5CancelAfter must return the switch's times")
			assert.False(t, result.CurrentTime.Time().IsZero(), "SetV5CancelAfter should return HTX's time")
			return
		}
		result, err := e.SetV5CancelAfter(t.Context(), true, v5CancelAfterMinimumTimeout)
		require.NoError(t, err, "SetV5CancelAfter must not error")
		exp := &V5CancelAfterResponse{CurrentTime: types.Time(time.UnixMilli(1767149159445)), TriggerTime: types.Time(time.UnixMilli(1767149164445))}
		assert.Equal(t, exp, result, "SetV5CancelAfter should decode the switch's times")
	})
}

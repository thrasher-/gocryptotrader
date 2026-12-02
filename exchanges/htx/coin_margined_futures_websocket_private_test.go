package htx

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestWebsocketHandleCoinMarginedPrivateMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		channel, topic string
	}{
		{channel: subscription.MyOrdersChannel, topic: "orders.theta-usd"},
		{channel: subscription.MyTradesChannel, topic: "matchOrders.theta-usd"},
		{channel: subscription.MyAccountChannel, topic: "accounts.theta-usd"},
		{channel: wsPositionsChannel, topic: "positions.theta-usd"},
		{channel: wsTriggerOrdersChannel, topic: "trigger_order.theta-usd"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			t.Parallel()
			ex, errs := handleNotificationFrames(t, exchange.WebsocketCoinMarginedPrivate, asset.CoinMarginedFutures, tc.channel, fixtureFrames(t, "wsCoinMarginedPrivate.jsonl", tc.topic)...)
			require.Empty(t, errs, "the documented notification must be handled without error")
			assert.Equal(t, expectedCoinMarginedNotifications(ex.Name)[tc.channel], relayedPayloads(ex), "wsHandleCoinMarginedPrivateMessage should relay the notification")
			if tc.channel == subscription.MyAccountChannel {
				assert.Equal(t, accounts.Balance{
					Currency: currency.NewCode("THETA"),
					Total:    621.1875601514919,
					Hold:     0.8333333333333334,
					Free:     604.5316923645898,
				}, storedBalance(t, ex, "", asset.CoinMarginedFutures, currency.NewCode("THETA")), "wsHandleCoinMarginedPrivateMessage should store the balance under the symbol its margin is held in")
			}
		})
	}
	// HTX documents the margin asset an account's balance is held in, but its example omits it
	t.Run("margin asset", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleNotificationFrames(t, exchange.WebsocketCoinMarginedPrivate, asset.CoinMarginedFutures, subscription.MyAccountChannel,
			[]byte(`{"op":"notify","topic":"accounts.theta-usd","ts":1603878749908,"event":"order.match","data":[{"symbol":"THETA","contract_code":"THETA-USD","margin_asset":"USDT","margin_balance":2,"margin_frozen":0.5,"margin_available":1.5}]}`))
		require.Empty(t, errs, "the notification must be handled without error")
		require.Len(t, relayedPayloads(ex), 1, "the balance must be relayed")
		assert.Equal(t, accounts.Balance{Currency: currency.USDT, Total: 2, Hold: 0.5, Free: 1.5}, storedBalance(t, ex, "", asset.CoinMarginedFutures, currency.USDT), "wsHandleCoinMarginedPrivateMessage should store the balance under its margin asset")
	})
	for _, status := range []uint64{9, 10} {
		// HTX documents these statuses but publishes no example of them
		t.Run(fmt.Sprintf("match while cancelling with status %d", status), func(t *testing.T) {
			t.Parallel()
			ex, errs := handleNotificationFrames(t, exchange.WebsocketCoinMarginedPrivate, asset.CoinMarginedFutures, subscription.MyTradesChannel, fmt.Appendf(nil, `{"op":"notify","topic":"matchOrders.theta-usd","status":%d}`, status))
			require.Empty(t, errs, "the notification must be handled without error")
			assert.Empty(t, relayedPayloads(ex), "a match while the order is being cancelled should not be relayed")
		})
	}
	t.Run("unsupported channel", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleCoinMarginedPrivateMessage(t.Context(), &subscription.Subscription{Channel: "unsupported"}, []byte(`{}`))
		require.ErrorIs(t, err, common.ErrNotYetImplemented, "unknown private coin-margined channels must be rejected")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		for _, channel := range []string{subscription.MyOrdersChannel, subscription.MyTradesChannel, subscription.MyAccountChannel, wsPositionsChannel, wsTriggerOrdersChannel} {
			assert.Errorf(t, e.wsHandleCoinMarginedPrivateMessage(t.Context(), &subscription.Subscription{Channel: channel}, []byte(`{`)), "malformed %s notifications should be rejected", channel)
		}
	})
	t.Run("nil subscription", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.wsHandleCoinMarginedPrivateMessage(t.Context(), nil, []byte(`{}`)), common.ErrNilPointer, "nil private coin-margined subscriptions must be rejected")
	})
}

// expectedCoinMarginedNotifications returns what an exchange relays from HTX's documented coin-margined notifications,
// by channel
func expectedCoinMarginedNotifications(exchangeName string) map[string][]any {
	return map[string][]any{
		subscription.MyOrdersChannel: {
			&order.Detail{
				Leverage:             20,
				Price:                0.63191,
				Amount:               1,
				AverageExecutedPrice: 0.63191,
				ExecutedAmount:       1,
				Cost:                 10,
				CostAsset:            currency.USD,
				Fee:                  0.00791251918785903,
				FeeAsset:             currency.NewCode("THETA"),
				Exchange:             exchangeName,
				OrderID:              "771068893090799616",
				Type:                 order.Market,
				Side:                 order.Sell,
				Status:               order.Filled,
				AssetType:            asset.CoinMarginedFutures,
				Date:                 time.UnixMilli(1603878749878),
				Pair:                 currency.NewPairWithDelimiter("THETA", "USD", "-"),
				MarginType:           margin.Isolated,
				Trades: []order.TradeHistory{
					{
						Price:     0.63191,
						Amount:    1,
						Fee:       0.00791251918785903,
						Exchange:  exchangeName,
						TID:       "49703426706-771068893090799616-1",
						Type:      order.Market,
						Side:      order.Sell,
						Timestamp: time.UnixMilli(1603878749883),
						FeeAsset:  "THETA",
						Total:     10,
					},
				},
			},
		},
		subscription.MyTradesChannel: {
			&order.Detail{
				Leverage:       20,
				Price:          0.63191,
				Amount:         1,
				ExecutedAmount: 1,
				CostAsset:      currency.USD,
				Exchange:       exchangeName,
				OrderID:        "771068893090799616",
				Type:           order.Market,
				Side:           order.Sell,
				Status:         order.Filled,
				AssetType:      asset.CoinMarginedFutures,
				Date:           time.UnixMilli(1603878749878),
				Pair:           currency.NewPairWithDelimiter("THETA", "USD", "-"),
				MarginType:     margin.Isolated,
				Trades:         []order.TradeHistory{},
			},
		},
		subscription.MyAccountChannel: {
			[]accounts.Change{
				{
					AssetType: asset.CoinMarginedFutures,
					Balance: accounts.Balance{
						Currency:  currency.NewCode("THETA"),
						Total:     621.1875601514919,
						Hold:      0.8333333333333334,
						Free:      604.5316923645898,
						UpdatedAt: time.UnixMilli(1603878749908),
					},
				},
			},
		},
		wsPositionsChannel: {
			&SwapWebsocketPositionUpdates{
				Operation: "notify",
				Topic:     "positions.theta-usd",
				UID:       "123456789",
				Timestamp: types.Time(time.UnixMilli(1603878749908)),
				Event:     "order.match",
				Positions: []SwapWebsocketPosition{
					{
						Symbol:         "THETA",
						ContractCode:   "THETA-USD",
						Volume:         1,
						Available:      1,
						CostOpen:       0.63191,
						CostHold:       0.63191,
						ProfitUnreal:   -0.00250392214928847,
						ProfitRate:     -0.00316450689071376,
						Profit:         -0.00250392214928847,
						PositionMargin: 0.7911267226784386,
						LeverageRate:   20,
						Direction:      "sell",
						LastPrice:      0.63201,
						ADLRiskPercent: 3,
					},
				},
			},
		},
		wsTriggerOrdersChannel: {
			&SwapWebsocketTriggerOrderUpdates{
				Operation: "notify",
				Topic:     "trigger_order.theta-usd",
				UID:       "123456789",
				Event:     "order",
				Orders: []SwapWebsocketTriggerOrder{
					{
						Symbol:          "THETA",
						ContractCode:    "THETA-USD",
						Volume:          20,
						OrderType:       1,
						Direction:       "buy",
						Offset:          "open",
						LeverageRate:    20,
						OrderID:         7002244,
						OrderIDString:   "7002244",
						RelationOrderID: "-1",
						OrderPriceType:  "limit",
						Status:          2,
						OrderSource:     "web",
						TriggerPrice:    0.59,
						OrderPrice:      0.59,
						CreatedAt:       types.Time(time.UnixMilli(1603880263721)),
					},
				},
			},
		},
	}
}

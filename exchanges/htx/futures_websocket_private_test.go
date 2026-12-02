package htx

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/types"
)

// notificationCase is a private contract endpoint, a subscription that connects and authenticates it, and its fixture
type notificationCase struct {
	name     string
	endpoint exchange.URL
	url      string
	asset    asset.Item
	fixture  string
}

// notificationCases are the private contract endpoints: the delivery, coin-margined and USDT-margined notification
// endpoints and the USDT-margined trade endpoint, which takes no subscription
var notificationCases = []notificationCase{
	{name: "delivery", endpoint: exchange.WebsocketFuturesPrivate, url: wsFuturesPrivateURL, asset: asset.Futures, fixture: "wsDeliveryPrivate.jsonl"},
	{name: "coin-margined", endpoint: exchange.WebsocketCoinMarginedPrivate, url: wsCoinMarginedPrivateURL, asset: asset.CoinMarginedFutures, fixture: "wsCoinMarginedPrivate.jsonl"},
	{name: "USDT-margined", endpoint: exchange.WebsocketUSDTMarginedPrivate, url: wsUSDTMarginedPrivateURL, asset: asset.USDTMarginedFutures, fixture: "wsUSDTMarginedPrivate.jsonl"},
	{name: "trade", endpoint: exchange.WebsocketTrade, url: wsUSDTMarginedTradeURL, asset: asset.USDTMarginedFutures},
}

// subscriptions returns what connects and authenticates the endpoint: an order subscription, or none for the trade
// endpoint, which connects whenever authenticated
func (c *notificationCase) subscriptions() subscription.List {
	if c.endpoint == exchange.WebsocketTrade {
		return nil
	}
	return subscription.List{{Enabled: true, Asset: c.asset, Channel: subscription.MyOrdersChannel, Authenticated: true}}
}

// handleNotificationFrames holds a subscription to a private contract channel on a new connection to an endpoint, then
// handles frames, returning the exchange and the errors handling them
func handleNotificationFrames(t *testing.T, endpoint exchange.URL, a asset.Item, channel string, frames ...[]byte) (*Exchange, []error) {
	t.Helper()
	ex, conn := newChannelTestExchange(t, endpoint)
	sub := &subscription.Subscription{Asset: a, Channel: channel, Authenticated: true}
	sub.QualifiedChannel = channelName(sub)
	subscribeTestChannel(t, ex, conn, sub)
	var errs []error
	for _, frame := range frames {
		if err := ex.wsHandleData(t.Context(), conn, frame); err != nil {
			errs = append(errs, err)
		}
	}
	return ex, errs
}

func TestFormatLegacyFuturesWebsocketOrder(t *testing.T) {
	t.Parallel()
	base := legacyFuturesWSOrder{
		asset:          asset.Futures,
		contractCode:   "BTC-USD",
		direction:      "buy",
		status:         6,
		orderID:        123,
		clientOrderID:  456,
		volume:         2,
		price:          100,
		tradeVolume:    1,
		tradeTurnover:  100,
		fee:            -0.1,
		feeAsset:       currency.BTC,
		leverage:       5,
		createdAt:      types.Time(time.UnixMilli(1000)),
		cancelledAt:    types.Time(time.UnixMilli(2000)),
		reduceOnly:     true,
		orderIDString:  "order-id",
		orderPriceType: "limit",
	}
	t.Run("full order", func(t *testing.T) {
		t.Parallel()
		got, err := e.formatLegacyFuturesWSOrder(&base)
		require.NoError(t, err, "formatLegacyFuturesWSOrder must not error")
		assert.Equal(t, order.Detail{
			Exchange: e.Name, OrderID: "order-id", ClientOrderID: "456", Pair: btcusdPair, Type: order.Limit, Side: order.Buy, Status: order.Filled,
			Date: time.UnixMilli(1000), CloseTime: time.UnixMilli(2000), Price: 100, Amount: 2, ExecutedAmount: 1, RemainingAmount: 1, Cost: 100,
			CostAsset: currency.USD, Fee: 0.1, FeeAsset: currency.BTC, Leverage: 5, ReduceOnly: true, AssetType: asset.Futures, MarginType: margin.Isolated,
			Trades: []order.TradeHistory{},
		}, got, "formatLegacyFuturesWSOrder should convert every field, charging the fee HTX reports as a negative")
	})
	t.Run("absent optional values", func(t *testing.T) {
		t.Parallel()
		detail, err := e.formatLegacyFuturesWSOrder(&legacyFuturesWSOrder{contractCode: "BTC-USD", direction: "buy", orderPriceType: "limit", status: 3})
		require.NoError(t, err, "conversion must succeed")
		assert.Empty(t, detail.ClientOrderID, "absent client ID should stay empty")
		assert.True(t, detail.Date.IsZero(), "absent creation time should stay zero")
		assert.True(t, detail.CloseTime.IsZero(), "absent cancellation time should stay zero")
	})
	type testCase struct {
		name            string
		update          func(*legacyFuturesWSOrder)
		expectedType    order.Type
		expectedTIF     order.TimeInForce
		expectedOrderID string
		expectedErr     error
		wantErr         bool
	}
	for _, tc := range []testCase{
		{name: "numeric limit", update: func(data *legacyFuturesWSOrder) {
			data.orderPriceType = ""
			data.orderType = 1
			data.orderIDString = ""
		}, expectedType: order.Limit, expectedOrderID: "123"},
		{name: "numeric market", update: func(data *legacyFuturesWSOrder) { data.orderPriceType = ""; data.orderType = 3 }, expectedType: order.Market, expectedOrderID: "order-id"},
		{name: "numeric post only", update: func(data *legacyFuturesWSOrder) { data.orderPriceType = ""; data.orderType = 6 }, expectedType: order.Limit, expectedTIF: order.PostOnly, expectedOrderID: "order-id"},
		{name: "invalid numeric type", update: func(data *legacyFuturesWSOrder) { data.orderPriceType = "" }, expectedErr: errInvalidOrderPriceType},
		{name: "invalid direction", update: func(data *legacyFuturesWSOrder) { data.direction = "invalid" }, expectedErr: errUnrecognisedOrderSide},
		{name: "invalid price type", update: func(data *legacyFuturesWSOrder) { data.orderPriceType = "invalid" }, expectedErr: errInvalidOrderPriceType},
		{name: "invalid status", update: func(data *legacyFuturesWSOrder) { data.status = 99 }, expectedErr: errInvalidOrderStatus},
		{name: "invalid pair", update: func(data *legacyFuturesWSOrder) { data.contractCode = "" }, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := base
			tc.update(&data)
			detail, err := e.formatLegacyFuturesWSOrder(&data)
			if tc.expectedErr != nil {
				require.ErrorIs(t, err, tc.expectedErr, "formatLegacyFuturesWSOrder must return the expected error")
				return
			}
			if tc.wantErr {
				require.Error(t, err, "formatLegacyFuturesWSOrder must reject invalid data")
				return
			}
			require.NoError(t, err, "formatLegacyFuturesWSOrder must convert the notification")
			assert.Equal(t, tc.expectedType, detail.Type, "order type should match")
			assert.Equal(t, tc.expectedTIF, detail.TimeInForce, "time in force should match")
			assert.Equal(t, tc.expectedOrderID, detail.OrderID, "order ID should match")
		})
	}
	for _, item := range []asset.Item{asset.Futures, asset.CoinMarginedFutures} {
		t.Run(item.String()+" cost asset", func(t *testing.T) {
			t.Parallel()
			detail, err := e.formatLegacyFuturesWSOrder(&legacyFuturesWSOrder{asset: item, contractCode: "ADA-USD", direction: "sell", orderPriceType: "post_only", status: 6, volume: 1, tradeVolume: 1, tradeTurnover: 10})
			require.NoError(t, err, "order notification must convert")
			assert.Equal(t, currency.USD, detail.CostAsset, "inverse contract turnover should be costed in USD")
		})
	}
}

func TestWebsocketGenerateFuturesSignature(t *testing.T) {
	t.Parallel()
	_, conn := newChannelTestExchange(t, exchange.WebsocketCoinMarginedPrivate)
	conn.SetURL(wsCoinMarginedPrivateURL)
	creds := &accounts.Credentials{Key: "access", Secret: "secret"}
	signature, err := e.wsGenerateFuturesSignature(conn, creds, "2017-05-11T15:19:30")
	require.NoError(t, err, "wsGenerateFuturesSignature must not error")
	mac := hmac.New(sha256.New, []byte(creds.Secret))
	_, err = mac.Write([]byte("GET\napi.hbdm.com\n/swap-notification\nAccessKeyId=access&SignatureMethod=HmacSHA256&SignatureVersion=2&Timestamp=2017-05-11T15%3A19%3A30"))
	require.NoError(t, err, "hash write must not error")
	assert.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), base64.StdEncoding.EncodeToString(signature), "signature should match HTX's derivative signing format")

	conn.SetURL("://invalid")
	_, err = e.wsGenerateFuturesSignature(conn, creds, "timestamp")
	require.ErrorIs(t, err, errInvalidEndpoint, "wsGenerateFuturesSignature must reject invalid endpoints")
	conn.SetURL("/swap-notification")
	_, err = e.wsGenerateFuturesSignature(conn, creds, "timestamp")
	require.ErrorIs(t, err, errInvalidEndpoint, "wsGenerateFuturesSignature must reject an endpoint without a host")
	_, err = e.wsGenerateFuturesSignature(nil, creds, "timestamp")
	require.ErrorIs(t, err, common.ErrNilPointer, "wsGenerateFuturesSignature must reject nil connections")
	_, err = e.wsGenerateFuturesSignature(conn, nil, "timestamp")
	require.ErrorIs(t, err, common.ErrNilPointer, "wsGenerateFuturesSignature must reject nil credentials")
}

func TestWebsocketFuturesLogin(t *testing.T) {
	t.Parallel()
	for _, tc := range notificationCases {
		t.Run(tc.name+" authenticates", func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			ex, venue := newWebsocketTestExchange(t)
			connectWebsocketTestExchange(t, ex, tc.subscriptions())
			_, err := ex.Websocket.GetConnection(tc.endpoint)
			require.NoError(t, err, "the connection must authenticate")
			assert.True(t, ex.Websocket.CanUseAuthenticatedEndpoints(), "wsFuturesLogin should leave authenticated endpoints usable")
			if mockTests {
				var auth []map[string]any
				for _, raw := range venue.received(websocketPath(tc.url)) {
					var req map[string]any
					require.NoError(t, json.Unmarshal(raw, &req), "each request must be JSON")
					if req["op"] != wsAuthChannel {
						continue
					}
					// The mock has checked the signature, which signs the time of the request
					delete(req, "Signature")
					delete(req, "Timestamp")
					auth = append(auth, req)
				}
				assert.Equal(t, []map[string]any{{"op": "auth", "type": "api", "AccessKeyId": testAPIKey, "SignatureMethod": "HmacSHA256", "SignatureVersion": "2"}}, auth, "wsFuturesLogin should authenticate once with HTX's parameters")
			}
		})
		t.Run(tc.name+" rejected credentials", func(t *testing.T) {
			t.Parallel()
			ex, _ := newWebsocketTestExchange(t, rejectedCredentials)
			err := dialWebsocketTestExchange(t, ex, tc.subscriptions())
			require.ErrorIs(t, err, errAPIResponse, "Connect must return HTX's refusal of the credentials")
			assert.ErrorContains(t, err, "Incorrect Access key", "Connect should return HTX's reason")
		})
	}
	t.Run("nil connection", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.wsFuturesLogin(t.Context(), nil), common.ErrNilPointer, "wsFuturesLogin must reject nil connections")
	})
}

func TestWebsocketHandleFuturesPing(t *testing.T) {
	t.Parallel()
	for _, tc := range notificationCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			skipLiveWithoutCredentials(t)
			ex, venue := newWebsocketTestExchange(t)
			connectWebsocketTestExchange(t, ex, tc.subscriptions())
			conn, err := ex.Websocket.GetConnection(tc.endpoint)
			require.NoError(t, err, "GetConnection must not error")
			require.NoError(t, ex.wsHandleFuturesPing(t.Context(), conn, []byte(`{"op":"ping","ts":1492420473027}`)), "wsHandleFuturesPing must answer a heartbeat")
			if mockTests {
				assert.EventuallyWithT(t, func(c *assert.CollectT) {
					assert.Subset(c, venue.received(websocketPath(tc.url)), []json.RawMessage{
						json.RawMessage(`{"op":"pong","ts":"1795405895829"}`),
						json.RawMessage(`{"op":"pong","ts":1492420473027}`),
					}, "each heartbeat should be answered with its timestamp as HTX sent it")
				}, 5*time.Second, 10*time.Millisecond, "HTX must receive each heartbeat's answer")
			}
		})
	}
	for _, tc := range []struct {
		name, raw string
		err       error
	}{
		{name: "missing timestamp", raw: `{"op":"ping"}`, err: common.ErrParsingWSField},
		{name: "zero timestamp", raw: `{"op":"ping","ts":null}`, err: common.ErrParsingWSField},
		{name: "malformed", raw: `{`},
		{name: "invalid timestamp", raw: `{"op":"ping","ts":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, conn := newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
			err := e.wsHandleFuturesPing(t.Context(), conn, []byte(tc.raw))
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err, "wsHandleFuturesPing must refuse the heartbeat")
				return
			}
			require.Error(t, err, "wsHandleFuturesPing must refuse the heartbeat")
		})
	}
}

func TestGetFuturesPrivateSubscription(t *testing.T) {
	t.Parallel()
	ex, conn := newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
	other, err := ex.Websocket.CreateTestConnection(exchange.WebsocketCoinMarginedPrivate)
	require.NoError(t, err, "CreateTestConnection must not error")
	require.NoError(t, ex.Websocket.TrackTestConnection(exchange.WebsocketCoinMarginedPrivate, other), "TrackTestConnection must not error")
	wildcard := subscribeTestChannel(t, ex, conn, &subscription.Subscription{Asset: asset.Futures, Channel: subscription.MyOrdersChannel, Authenticated: true, QualifiedChannel: "orders.*"})
	exact := subscribeTestChannel(t, ex, conn, &subscription.Subscription{Asset: asset.Futures, Channel: subscription.MyAccountChannel, Authenticated: true, QualifiedChannel: "accounts.btc"})
	for _, tc := range []struct {
		name, topic string
		conn        websocket.Connection
		want        *subscription.Subscription
	}{
		{name: "contract topic", topic: "orders.ada", conn: conn, want: wildcard},
		{name: "wildcard topic", topic: "orders.*", conn: conn, want: wildcard},
		{name: "bare topic", topic: "orders", conn: conn, want: wildcard},
		{name: "exact topic", topic: "accounts.btc", conn: conn, want: exact},
		{name: "topic without a subscription", topic: "positions.ada", conn: conn},
		{name: "another connection", topic: "orders.ada", conn: other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Same(t, tc.want, ex.getFuturesPrivateSubscription(tc.conn, tc.topic), "getFuturesPrivateSubscription should find the topic's subscription on its connection")
		})
	}
	t.Run("pending subscription", func(t *testing.T) {
		t.Parallel()
		ex, conn := newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
		sub := &subscription.Subscription{Asset: asset.Futures, Channel: subscription.MyOrdersChannel, Authenticated: true, QualifiedChannel: "orders.*"}
		sub.SetKey(wsSubscriptionKey{ExactKey: &subscription.ExactKey{Subscription: sub}, connection: conn})
		require.NoError(t, ex.Websocket.AddSubscriptions(conn, sub), "AddSubscriptions must not error")
		assert.Same(t, sub, ex.getFuturesPrivateSubscription(conn, "orders.ada"), "a notification should reach its subscription before the batch holding it completes")
	})
}

func TestWebsocketHandleFuturesPrivateMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range notificationCases[:3] {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex, conn := newChannelTestExchange(t, tc.endpoint)
			sub := &subscription.Subscription{Asset: tc.asset, Channel: wsPositionsChannel, Authenticated: true}
			sub.QualifiedChannel = channelName(sub)
			subscribeTestChannel(t, ex, conn, sub)
			frames, err := recordedFrames()
			require.NoError(t, err, "recordedFrames must not error")
			for _, frame := range frames[tc.fixture] {
				if topicMatches(sub.QualifiedChannel, frameChannel(frame)) {
					require.NoError(t, ex.wsHandleFuturesPrivateMessage(t.Context(), sub, frame), "wsHandleFuturesPrivateMessage must not error")
				}
			}
			relayedPositions := relayedPayloads(ex)
			require.Len(t, relayedPositions, 1, "wsHandleFuturesPrivateMessage must relay the position update")
			assert.IsType(t, map[asset.Item]any{asset.Futures: &FuturesWebsocketSubPositionUpdates{}, asset.CoinMarginedFutures: &SwapWebsocketPositionUpdates{}, asset.USDTMarginedFutures: &V5WebsocketPositionUpdate{}}[tc.asset], relayedPositions[0], "wsHandleFuturesPrivateMessage should decode a notification as its asset's")
		})
	}
	t.Run("fill lifecycle", func(t *testing.T) {
		t.Parallel()
		for _, a := range []asset.Item{asset.Futures, asset.CoinMarginedFutures} {
			for _, feeAsset := range []string{"", "BTC"} {
				t.Run(fmt.Sprintf("%s/fillFeeAsset=%s", a, feeAsset), func(t *testing.T) {
					t.Parallel()
					ex, _ := newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
					sub := &subscription.Subscription{Asset: a, Channel: subscription.MyOrdersChannel, Authenticated: true}
					// Distinct global IDs can share the venue's non-unique match trade_id
					raw := fmt.Appendf(nil, `{"op":"notify","topic":"orders.BTC-USD","contract_code":"BTC-USD","direction":"buy","order_price_type":"limit","status":6,"order_id":1,"order_id_str":"order-1","volume":2,"price":110,"trade_volume":2,"trade_turnover":200,"trade_avg_price":100,"fee":-0.003,"fee_asset":"BTC","trade":[{"id":"9007199254740993","trade_id":42,"trade_volume":1,"trade_price":90,"trade_fee":-0.001,"trade_turnover":90,"created_at":1603878749908,"role":"maker","fee_asset":%q},{"id":"9007199254740994","trade_id":42,"trade_volume":1,"trade_price":110,"trade_fee":-0.002,"trade_turnover":110,"created_at":1603878749909,"role":"taker","fee_asset":%q}]}`, feeAsset, feeAsset)
					require.NoError(t, ex.wsHandleFuturesPrivateMessage(t.Context(), sub, raw), "order notification must pass through its asset handler")
					fills := []order.TradeHistory{
						{TID: "9007199254740993", Exchange: ex.Name, Price: 90, Amount: 1, Fee: 0.001, FeeAsset: "BTC", Total: 90, Timestamp: time.UnixMilli(1603878749908), IsMaker: true, Type: order.Limit, Side: order.Buy},
						{TID: "9007199254740994", Exchange: ex.Name, Price: 110, Amount: 1, Fee: 0.002, FeeAsset: "BTC", Total: 110, Timestamp: time.UnixMilli(1603878749909), Type: order.Limit, Side: order.Buy},
					}
					filled := &order.Detail{
						Exchange: ex.Name, OrderID: "order-1", Pair: btcusdPair, Type: order.Limit, Side: order.Buy, Status: order.Filled, Price: 110, Amount: 2,
						ExecutedAmount: 2, AverageExecutedPrice: 100, Cost: 200, CostAsset: currency.USD, Fee: 0.003, FeeAsset: currency.BTC, AssetType: a,
						MarginType: margin.Isolated, Trades: fills,
					}
					assert.Equal(t, []any{filled}, relayedPayloads(ex), "the order's fills should each be relayed with their charged fee, the fill's fee asset or the order's")
					stored := &order.Detail{OrderID: filled.OrderID, Exchange: filled.Exchange, Pair: filled.Pair, AssetType: filled.AssetType}
					require.NoError(t, stored.UpdateOrderFromDetail(filled), "order store must accept the charged fee")

					sub.Channel = subscription.MyTradesChannel
					match := []byte(`{"op":"notify","topic":"matchOrders.BTC-USD","contract_code":"BTC-USD","direction":"buy","lever_rate":5,"order_type":1,"status":6,"order_id":1,"order_id_str":"order-1","volume":2,"price":110,"trade_volume":2,"trade":[{"id":"9007199254740993","trade_id":42,"trade_volume":1,"trade_price":90,"created_at":1603878749908,"role":"maker"},{"id":"9007199254740994","trade_id":42,"trade_volume":1,"trade_price":110,"created_at":1603878749909,"role":"taker"}]}`)
					require.NoError(t, ex.wsHandleFuturesPrivateMessage(t.Context(), sub, match), "fee-less match notification must pass through its asset handler")
					matched := &order.Detail{
						Exchange: ex.Name, OrderID: "order-1", Pair: btcusdPair, Type: order.Limit, Side: order.Buy, Status: order.Filled, Price: 110, Amount: 2,
						ExecutedAmount: 2, CostAsset: currency.USD, Leverage: 5, AssetType: a, MarginType: margin.Isolated, Trades: []order.TradeHistory{},
					}
					assert.Equal(t, []any{matched}, relayedPayloads(ex), "a fee-less match should be relayed without fills, so it cannot overwrite fee-bearing ones")
					require.NoError(t, stored.UpdateOrderFromDetail(matched), "order management merge must accept the match update")
					assert.Equal(t, fills, stored.Trades, "subsequent fee-less match should preserve every recorded fill field")
					assert.Equal(t, filled.AverageExecutedPrice, stored.AverageExecutedPrice, "subsequent match should preserve the average execution price")
					assert.Equal(t, filled.Fee, stored.Fee, "subsequent match should preserve the aggregate fee")
				})
			}
		}
	})
	t.Run("unsupported asset", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleFuturesPrivateMessage(t.Context(), &subscription.Subscription{Asset: asset.Binary}, []byte(`{}`))
		require.ErrorIs(t, err, asset.ErrNotSupported, "wsHandleFuturesPrivateMessage must reject unsupported assets")
	})
	t.Run("nil subscription", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.wsHandleFuturesPrivateMessage(t.Context(), nil, []byte(`{}`)), common.ErrNilPointer, "wsHandleFuturesPrivateMessage must reject nil subscriptions")
	})
}

func TestWebsocketHandleDeliveryFuturesPrivateMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		channel, topic string
	}{
		{channel: subscription.MyOrdersChannel, topic: "orders.ada"},
		{channel: subscription.MyTradesChannel, topic: "matchOrders.ada"},
		{channel: subscription.MyAccountChannel, topic: "accounts.ada"},
		{channel: wsPositionsChannel, topic: "positions.ada"},
		{channel: wsTriggerOrdersChannel, topic: "trigger_order.ADA"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			t.Parallel()
			ex, errs := handleNotificationFrames(t, exchange.WebsocketFuturesPrivate, asset.Futures, tc.channel, fixtureFrames(t, "wsDeliveryPrivate.jsonl", tc.topic)...)
			require.Empty(t, errs, "the documented notification must be handled without error")
			assert.Equal(t, expectedDeliveryNotifications(ex.Name)[tc.channel], relayedPayloads(ex), "wsHandleDeliveryFuturesPrivateMessage should relay the notification")
			if tc.channel == subscription.MyAccountChannel {
				assert.Equal(t, accounts.Balance{
					Currency: currency.NewCode("ADA"),
					Total:    446.41764168122273,
					Free:     435.36791792431666,
				}, storedBalance(t, ex, "", asset.Futures, currency.NewCode("ADA")), "wsHandleDeliveryFuturesPrivateMessage should store the balance")
			}
		})
	}
	for _, status := range []uint64{9, 10} {
		// HTX documents these statuses but publishes no example of them
		t.Run(fmt.Sprintf("match while cancelling with status %d", status), func(t *testing.T) {
			t.Parallel()
			ex, errs := handleNotificationFrames(t, exchange.WebsocketFuturesPrivate, asset.Futures, subscription.MyTradesChannel, fmt.Appendf(nil, `{"op":"notify","topic":"matchOrders.ada","status":%d}`, status))
			require.Empty(t, errs, "the notification must be handled without error")
			assert.Empty(t, relayedPayloads(ex), "a match while the order is being cancelled should not be relayed")
		})
	}
	t.Run("unsupported channel", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleDeliveryFuturesPrivateMessage(t.Context(), &subscription.Subscription{Channel: "unsupported"}, []byte(`{}`))
		require.ErrorIs(t, err, common.ErrNotYetImplemented, "unknown private delivery channels must be rejected")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		for _, channel := range []string{subscription.MyOrdersChannel, subscription.MyTradesChannel, subscription.MyAccountChannel, wsPositionsChannel, wsTriggerOrdersChannel} {
			assert.Errorf(t, e.wsHandleDeliveryFuturesPrivateMessage(t.Context(), &subscription.Subscription{Channel: channel}, []byte(`{`)), "malformed %s notifications should be rejected", channel)
		}
	})
	t.Run("nil subscription", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, e.wsHandleDeliveryFuturesPrivateMessage(t.Context(), nil, []byte(`{}`)), common.ErrNilPointer, "nil private delivery subscriptions must be rejected")
	})
}

// expectedDeliveryNotifications returns what an exchange relays from HTX's documented delivery notifications, by channel
func expectedDeliveryNotifications(exchangeName string) map[string][]any {
	return map[string][]any{
		subscription.MyOrdersChannel: {
			&order.Detail{
				TimeInForce:          order.PostOnly,
				Leverage:             20,
				Price:                0.0905,
				Amount:               1,
				AverageExecutedPrice: 0.0905,
				ExecutedAmount:       1,
				Cost:                 10,
				CostAsset:            currency.USD,
				Fee:                  0.022099447513812154,
				FeeAsset:             currency.NewCode("ADA"),
				Exchange:             exchangeName,
				OrderID:              "773207641127878656",
				Type:                 order.Limit,
				Side:                 order.Sell,
				Status:               order.Filled,
				AssetType:            asset.Futures,
				Date:                 time.UnixMilli(1604388667146),
				Pair:                 currency.NewPair(currency.NewCode("ADA"), currency.NewCode("201225")),
				MarginType:           margin.Isolated,
				Trades: []order.TradeHistory{
					{
						Price:     0.0905,
						Amount:    1,
						Fee:       0.022099447513812154,
						Exchange:  exchangeName,
						TID:       "113913755890-773207641127878656-1",
						Type:      order.Limit,
						Side:      order.Sell,
						Timestamp: time.UnixMilli(1604388667194),
						IsMaker:   true,
						FeeAsset:  "ADA",
						Total:     10,
					},
				},
			},
		},
		subscription.MyTradesChannel: {
			&order.Detail{
				TimeInForce:    order.PostOnly,
				Leverage:       20,
				Price:          0.0905,
				Amount:         1,
				ExecutedAmount: 1,
				CostAsset:      currency.USD,
				Exchange:       exchangeName,
				OrderID:        "773207641127878656",
				Type:           order.Limit,
				Side:           order.Sell,
				Status:         order.Filled,
				AssetType:      asset.Futures,
				Date:           time.UnixMilli(1604388667146),
				Pair:           currency.NewPair(currency.NewCode("ADA"), currency.NewCode("201225")),
				MarginType:     margin.Isolated,
				Trades:         []order.TradeHistory{},
			},
		},
		subscription.MyAccountChannel: {
			[]accounts.Change{
				{
					AssetType: asset.Futures,
					Balance: accounts.Balance{
						Currency:  currency.NewCode("ADA"),
						Total:     446.41764168122273,
						Free:      435.36791792431666,
						UpdatedAt: time.UnixMilli(1604388667226),
					},
				},
			},
		},
		wsPositionsChannel: {
			&FuturesWebsocketSubPositionUpdates{
				Operation: "notify",
				Topic:     "positions.ada",
				UID:       "123456789",
				Timestamp: types.Time(time.UnixMilli(1604388667226)),
				Event:     "order.match",
				Positions: []FuturesWebsocketPosition{
					{
						Symbol:         "ADA",
						ContractCode:   "ADA201225",
						ContractType:   "quarter",
						Volume:         1,
						Available:      1,
						CostOpen:       0.0905,
						CostHold:       0.0905,
						PositionMargin: 5.524861878453039,
						LeverageRate:   20,
						Direction:      "sell",
						LastPrice:      0.0905,
						ADLRiskPercent: 3,
					},
				},
			},
		},
		wsTriggerOrdersChannel: {
			&FuturesWebsocketSubTriggerOrderUpdates{
				Operation: "notify",
				Topic:     "trigger_order.ADA",
				UID:       "123456789",
				Event:     "order",
				Orders: []FuturesWebsocketTriggerOrder{
					{
						Symbol:          "ADA",
						ContractCode:    "ADA201225",
						ContractType:    "quarter",
						TriggerType:     "le",
						Volume:          1,
						OrderType:       1,
						Direction:       "buy",
						Offset:          "close",
						LeverageRate:    20,
						OrderID:         28312417,
						OrderIDString:   "28312417",
						RelationOrderID: "-1",
						OrderPriceType:  "limit",
						Status:          2,
						OrderSource:     "web",
						TriggerPrice:    0.09,
						OrderPrice:      0.09,
						CreatedAt:       types.Time(time.UnixMilli(1604390110565)),
					},
				},
			},
		},
	}
}

func TestStoreWebsocketBalances(t *testing.T) {
	t.Parallel()
	for _, a := range []asset.Item{asset.Futures, asset.CoinMarginedFutures, asset.USDTMarginedFutures} {
		t.Run(a.String(), func(t *testing.T) {
			t.Parallel()
			ex, _ := newChannelTestExchange(t, exchange.WebsocketFuturesPrivate)
			creds, err := ex.GetCredentials(t.Context())
			require.NoError(t, err, "GetCredentials must not error")
			for i, skew := range []time.Duration{-time.Second, -200 * time.Millisecond, 2 * time.Second} {
				before := time.Now()
				change := accounts.Change{AssetType: a, Balance: accounts.Balance{Currency: currency.USDT, Total: float64(i + 2), Free: float64(i + 1), Hold: 1, UpdatedAt: before.Add(skew)}}
				require.NoError(t, ex.storeWebsocketBalances(t.Context(), a, []accounts.Change{change}), "storeWebsocketBalances must not error")
				stored, err := ex.Accounts.GetBalance("", creds, a, currency.USDT)
				require.NoError(t, err, "GetBalance must find the stored balance")
				assert.WithinRange(t, stored.UpdatedAt, before, time.Now(), "the balance should be stored as of its arrival")
				stored.UpdatedAt = time.Time{}
				assert.Equal(t, accounts.Balance{Currency: currency.USDT, Total: change.Balance.Total, Free: change.Balance.Free, Hold: change.Balance.Hold}, stored, "storeWebsocketBalances should store the balance")
				// A REST-style snapshot must remain admissible after a future-dated push
				snapshot := accounts.SubAccounts{accounts.NewSubAccount(a, "")}
				snapshot[0].Balances.Set(currency.USDT, accounts.Balance{Currency: currency.USDT, Total: 100, Free: 99, Hold: 1, UpdatedAt: time.Now()})
				require.NoError(t, ex.Accounts.Save(t.Context(), snapshot, false), "Save must not error")
			}
			require.NoError(t, ex.storeWebsocketBalances(t.Context(), a, nil), "storeWebsocketBalances must not error for no balances")
			err = ex.storeWebsocketBalances(t.Context(), a, []accounts.Change{{Balance: accounts.Balance{Currency: currency.EMPTYCODE}}})
			require.ErrorIs(t, err, currency.ErrCurrencyCodeEmpty, "storeWebsocketBalances must refuse a balance without a currency")
		})
	}
}

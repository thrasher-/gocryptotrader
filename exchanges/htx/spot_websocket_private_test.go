package htx

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/buger/jsonparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
)

// handleSpotPrivateFrames holds a private spot subscription to each channel on a new connection, then handles frames,
// returning the exchange and the errors handling them
func handleSpotPrivateFrames(t *testing.T, channel string, qualifiedChannels []string, frames ...[]byte) (*Exchange, []error) {
	t.Helper()
	ex, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
	for _, qualified := range qualifiedChannels {
		subscribeTestChannel(t, ex, conn, &subscription.Subscription{Asset: asset.Spot, Channel: channel, Authenticated: true, QualifiedChannel: qualified})
	}
	var errs []error
	for _, frame := range frames {
		if err := ex.wsHandleData(t.Context(), conn, frame); err != nil {
			errs = append(errs, err)
		}
	}
	return ex, errs
}

// storedBalance returns the balance an exchange holds for an asset's account, its update time left out as the store
// sets it on arrival
func storedBalance(t *testing.T, ex *Exchange, account string, a asset.Item, c currency.Code) accounts.Balance {
	t.Helper()
	creds, err := ex.GetCredentials(t.Context())
	require.NoError(t, err, "GetCredentials must not error")
	stored, err := ex.Accounts.GetBalance(account, creds, a, c)
	require.NoErrorf(t, err, "GetBalance must find account %q's %s %s balance", account, a, c)
	require.NotZero(t, stored.UpdatedAt, "the store must record when the balance arrived")
	stored.UpdatedAt = time.Time{}
	return stored
}

func TestWebsocketHandleMyAccountMsg(t *testing.T) {
	t.Parallel()
	t.Run("documented pushes", func(t *testing.T) {
		t.Parallel()
		frames := append(fixtureFrames(t, "wsSpotPrivate.jsonl", "accounts.update#0"), fixtureFrames(t, "wsSpotPrivate.jsonl", "accounts.update#1")...)
		ex, errs := handleSpotPrivateFrames(t, subscription.MyAccountChannel, []string{"accounts.update#0", "accounts.update#1"}, frames...)
		require.Empty(t, errs, "the documented pushes must be handled without error")
		exp := []any{
			[]accounts.Change{
				{
					Account:   "123456",
					AssetType: asset.Spot,
					Balance: accounts.Balance{
						Currency:  currency.BTC,
						Total:     23.111,
						Hold:      23.111,
						UpdatedAt: time.Unix(1568601800, 0),
					},
				},
			},
			[]accounts.Change{
				{
					Account:   "33385",
					AssetType: asset.Spot,
					Balance: accounts.Balance{
						Currency:  currency.BTC,
						Free:      2028.6994266198371,
						UpdatedAt: time.UnixMilli(1574393385167),
					},
				},
			},
			[]accounts.Change{
				{
					Account:   "33385",
					AssetType: asset.Spot,
					Balance: accounts.Balance{
						Currency:  currency.BTC,
						Total:     2065.1002676198373,
						Hold:      36.40084100000013,
						Free:      2028.6994266198371,
						UpdatedAt: time.UnixMilli(1574393385122),
					},
				},
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "wsHandleMyAccountMsg should relay each balance it stores, as of when it changed")
		assert.Equal(t, accounts.Balance{
			Currency: currency.BTC,
			Total:    23.111,
			Hold:     23.111,
		}, storedBalance(t, ex, "123456", asset.Spot, currency.BTC), "wsHandleMyAccountMsg should store the account's balance")
		assert.Equal(t, accounts.Balance{
			Currency: currency.BTC,
			Total:    2065.1002676198373,
			Hold:     36.40084100000013,
			Free:     2028.6994266198371,
		}, storedBalance(t, ex, "33385", asset.Spot, currency.BTC), "wsHandleMyAccountMsg should store the account's latest balance and available amount")
	})
	// HTX documents no push of a balance with its available amount, as the subscription in mode 2 receives
	t.Run("balance and available amount", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyAccountChannel, []string{wsMyAccountChannel},
			[]byte(`{"action":"push","ch":"accounts.update#2","data":{"currency":"usdt","accountId":14884859,"balance":"20.5","available":"20.25","changeType":"order.place","accountType":"trade","seqNum":"86872993929","changeTime":1574393385200}}`))
		require.Empty(t, errs, "the push must be handled without error")
		exp := accounts.Balance{Currency: currency.USDT, Total: 20.5, Hold: 0.25, Free: 20.25}
		relayedChange := exp
		relayedChange.UpdatedAt = time.UnixMilli(1574393385200)
		assert.Equal(t, []any{[]accounts.Change{{Account: "14884859", AssetType: asset.Spot, Balance: relayedChange}}}, relayedPayloads(ex), "wsHandleMyAccountMsg should relay the balance as of when it changed")
		assert.Equal(t, exp, storedBalance(t, ex, "14884859", asset.Spot, currency.USDT), "wsHandleMyAccountMsg should hold the balance not available")
	})
	t.Run("margin loan", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyAccountChannel, []string{wsMyAccountChannel},
			[]byte(`{"action":"push","ch":"accounts.update#2","data":{"currency":"usdt","accountId":14884860,"balance":"-20","available":"-20","changeType":"margin.loan","accountType":"loan","seqNum":"86872993930","changeTime":1574393385300}}`))
		require.Empty(t, errs, "the push must be handled without error")
		assert.Empty(t, relayedPayloads(ex), "wsHandleMyAccountMsg should relay nothing for a margin loan, which is not a holding")
		creds, err := ex.GetCredentials(t.Context())
		require.NoError(t, err, "GetCredentials must not error")
		_, err = ex.Accounts.GetBalance("14884860", creds, asset.Spot, currency.USDT)
		assert.Error(t, err, "wsHandleMyAccountMsg should store nothing for a margin loan")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, e.wsHandleMyAccountMsg(t.Context(), []byte(`{"data":{"accountId":"x"}}`)), "wsHandleMyAccountMsg should refuse a malformed push")
	})
}

func TestWebsocketHandleMyOrdersMsg(t *testing.T) {
	t.Parallel()
	t.Run("documented pushes", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyOrdersChannel, []string{"orders#btcusdt", wsMyOrdersChannel},
			append(fixtureFrames(t, "wsSpotPrivate.jsonl", "orders#btcusdt"), fixtureFrames(t, "wsSpotPrivate.jsonl", wsMyOrdersChannel)...)...)
		require.Len(t, errs, 1, "the conditional order's trigger failure must be returned")
		assert.ErrorIs(t, errs[0], errAPIResponse, "the trigger failure should be HTX's error")
		assert.ErrorContains(t, errs[0], `conditional order "abc123" failed to trigger: invalid.client.order.id(NT) (2002)`, "the trigger failure should name the order and HTX's reason")
		exp := []any{
			&order.Detail{
				Price:         77,
				Amount:        2,
				Exchange:      ex.Name,
				OrderID:       "27163533",
				ClientOrderID: "abc123",
				Type:          order.Limit,
				Side:          order.Sell,
				Status:        order.New,
				AssetType:     asset.Spot,
				LastUpdated:   time.UnixMilli(1583853365586),
				Pair:          btcusdtPair,
			},
			&order.Detail{
				Price:           15000,
				Amount:          0.01,
				ExecutedAmount:  2,
				RemainingAmount: 0.0000000000000004,
				Exchange:        ex.Name,
				OrderID:         "27163536",
				ClientOrderID:   "abc123",
				Type:            order.Limit,
				Side:            order.Sell,
				Status:          order.Filled,
				AssetType:       asset.Spot,
				LastUpdated:     time.UnixMilli(1583854188883),
				Pair:            btcusdtPair,
			},
			&order.Detail{
				Price:           15000,
				Amount:          0.01,
				ExecutedAmount:  2,
				RemainingAmount: 2,
				Exchange:        ex.Name,
				OrderID:         "27163533",
				ClientOrderID:   "abc123",
				Type:            order.Limit,
				Side:            order.Sell,
				Status:          order.Cancelled,
				AssetType:       asset.Spot,
				LastUpdated:     time.UnixMilli(1583853475406),
				Pair:            btcusdtPair,
			},
			&order.Detail{
				Price:       70000,
				Amount:      0.000157,
				Exchange:    ex.Name,
				OrderID:     "1199329381585359",
				Type:        order.Limit,
				Side:        order.Buy,
				Status:      order.New,
				AssetType:   asset.Spot,
				LastUpdated: time.UnixMilli(1731039387696),
				Pair:        btcusdtPair,
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "wsHandleMyOrdersMsg should relay each order's update, and nothing for a conditional order that never became an order")
	})
	for _, tc := range []struct {
		orderType   string
		side        order.Side
		kind        order.Type
		timeInForce order.TimeInForce
	}{
		{orderType: "buy-limit", side: order.Buy, kind: order.Limit},
		{orderType: "sell-market", side: order.Sell, kind: order.Market},
		{orderType: "buy-limit-maker", side: order.Buy, kind: order.Limit, timeInForce: order.PostOnly},
		{orderType: "sell-ioc", side: order.Sell, kind: order.Limit, timeInForce: order.ImmediateOrCancel},
		{orderType: "buy-limit-fok", side: order.Buy, kind: order.Limit, timeInForce: order.FillOrKill},
		{orderType: "sell-stop-limit-fok", side: order.Sell, kind: order.StopLimit, timeInForce: order.FillOrKill},
	} {
		// HTX documents no push of an order of these types
		t.Run("time in force of "+tc.orderType, func(t *testing.T) {
			t.Parallel()
			ex, errs := handleSpotPrivateFrames(t, subscription.MyOrdersChannel, []string{"orders#btcusdt"},
				fmt.Appendf(nil, `{"action":"push","ch":"orders#btcusdt","data":{"orderSize":"2","orderCreateTime":1583853365586,"accountId":992701,"orderPrice":"77","type":%q,"orderId":27163533,"clientOrderId":"abc123","orderSource":"spot-api","orderStatus":"submitted","symbol":"btcusdt","eventType":"creation"}}`, tc.orderType))
			require.Empty(t, errs, "the push must be handled without error")
			exp := &order.Detail{
				Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.Spot, OrderID: "27163533", ClientOrderID: "abc123", Price: 77, Amount: 2,
				Side: tc.side, Type: tc.kind, TimeInForce: tc.timeInForce, Status: order.New, LastUpdated: time.UnixMilli(1583853365586),
			}
			assert.Equal(t, []any{exp}, relayedPayloads(ex), "wsHandleMyOrdersMsg should relay the time in force the order type names")
		})
	}
	t.Run("update without an order ID", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyOrdersChannel, []string{"orders#btcusdt"},
			[]byte(`{"action":"push","ch":"orders#btcusdt","data":{"orderSize":"2","orderCreateTime":1583853365586,"orderPrice":"77","type":"sell-limit","clientOrderId":"abc123","orderStatus":"submitted","symbol":"btcusdt","eventType":"creation"}}`))
		require.Len(t, errs, 1, "the update must be refused")
		assert.ErrorIs(t, errs[0], order.ErrOrderIDNotSet, "an order update without an order ID should be refused")
		assert.Empty(t, relayedPayloads(ex), "an order update without an order ID should not be relayed")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, e.wsHandleMyOrdersMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot}, []byte(`{"data":{"orderId":"x"}}`)), "wsHandleMyOrdersMsg should refuse a malformed push")
	})
}

func TestWebsocketHandleMyTradesMsg(t *testing.T) {
	t.Parallel()
	t.Run("documented fill", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyTradesChannel, []string{"trade.clearing#btcusdt#0"}, fixtureFrames(t, "wsSpotPrivate.jsonl", "trade.clearing#btcusdt#0")...)
		require.Empty(t, errs, "the documented fill must be handled without error")
		// HTX's example gives its times in 12 digits, which types.Time reads as milliseconds missing a trailing digit
		exp := []any{
			&order.Detail{
				Price:         10000,
				Amount:        1,
				Exchange:      ex.Name,
				OrderID:       "99998888",
				ClientOrderID: "a001",
				Side:          order.Buy,
				Status:        order.PartiallyFilled,
				AssetType:     asset.Spot,
				Date:          time.UnixMilli(9987878978780),
				LastUpdated:   time.UnixMilli(9987878978780),
				Pair:          btcusdtPair,
				Trades: []order.TradeHistory{
					{
						Price:     9999.99,
						Amount:    0.96,
						Fee:       19.88,
						Exchange:  ex.Name,
						TID:       "919219323232",
						Side:      order.Buy,
						Timestamp: time.UnixMilli(9987878978780),
						FeeAsset:  "btc",
					},
				},
			},
		}
		assert.Equal(t, exp, relayedPayloads(ex), "wsHandleMyTradesMsg should relay the order with its fill")
	})
	// HTX documents a cancellation's fields but publishes no example of one
	t.Run("cancellation", func(t *testing.T) {
		t.Parallel()
		ex, errs := handleSpotPrivateFrames(t, subscription.MyTradesChannel, []string{wsMyTradesChannel},
			[]byte(`{"ch":"trade.clearing#*#1","data":{"eventType":"cancellation","symbol":"btcusdt","orderId":99998888,"orderSide":"buy","orderType":"buy-limit-maker","accountId":9912791,"source":"spot-api","orderPrice":"10000","orderSize":"1","clientOrderId":"a001","orderCreateTime":1583853365586,"remainAmt":"0.04","orderStatus":"partial-canceled"}}`))
		require.Empty(t, errs, "the cancellation must be handled without error")
		exp := &order.Detail{
			Exchange: ex.Name, Pair: btcusdtPair, AssetType: asset.Spot, OrderID: "99998888", ClientOrderID: "a001", Price: 10000, Amount: 1,
			RemainingAmount: 0.04, Side: order.Buy, Type: order.Limit, TimeInForce: order.PostOnly, Status: order.PartiallyCancelled,
			Date: time.UnixMilli(1583853365586),
		}
		assert.Equal(t, []any{exp}, relayedPayloads(ex), "wsHandleMyTradesMsg should relay a cancellation as the order's, with the time in force its type names and without a fill")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, e.wsHandleMyTradesMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot}, []byte(`{"data":{"orderId":"x"}}`)), "wsHandleMyTradesMsg should refuse a malformed push")
	})
}

func TestSpotOrderTimeInForce(t *testing.T) {
	t.Parallel()
	for orderType, exp := range map[string]order.TimeInForce{
		"buy-limit": order.UnknownTIF, "sell-market": order.UnknownTIF, "buy-stop-limit": order.UnknownTIF,
		"buy-limit-maker": order.PostOnly, "sell-limit-maker": order.PostOnly,
		"buy-ioc": order.ImmediateOrCancel, "sell-ioc": order.ImmediateOrCancel,
		"buy-limit-fok": order.FillOrKill, "sell-stop-limit-fok": order.FillOrKill,
	} {
		t.Run(orderType, func(t *testing.T) {
			t.Parallel()
			assert.Equalf(t, exp, spotOrderTimeInForce(orderType), "spotOrderTimeInForce should return the time in force %s names", orderType)
		})
	}
}

func TestWebsocketGenerateSignature(t *testing.T) {
	t.Parallel()
	_, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
	conn.SetURL(wsSpotURL + wsPrivatePath)
	creds := &accounts.Credentials{Key: "0664b695-rfhfg2mkl3-abbf6c5d-49810", Secret: "secret"}
	signature, err := e.wsGenerateSignature(conn, creds, "2019-12-05T11:53:03")
	require.NoError(t, err, "wsGenerateSignature must not error")
	// HTX's documented string to sign
	mac := hmac.New(sha256.New, []byte(creds.Secret))
	_, err = mac.Write([]byte("GET\napi.huobi.pro\n/ws/v2\naccessKey=0664b695-rfhfg2mkl3-abbf6c5d-49810&signatureMethod=HmacSHA256&signatureVersion=2.1&timestamp=2019-12-05T11%3A53%3A03"))
	require.NoError(t, err, "hash write must not error")
	assert.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), base64.StdEncoding.EncodeToString(signature), "wsGenerateSignature should sign HTX's private spot string")
	_, err = e.wsGenerateSignature(nil, creds, "")
	require.ErrorIs(t, err, common.ErrNilPointer, "wsGenerateSignature must require a connection")
	_, err = e.wsGenerateSignature(conn, nil, "")
	require.ErrorIs(t, err, common.ErrNilPointer, "wsGenerateSignature must require credentials")
	conn.SetURL("://invalid")
	_, err = e.wsGenerateSignature(conn, creds, "")
	require.ErrorIs(t, err, errInvalidEndpoint, "wsGenerateSignature must refuse an invalid endpoint")
}

// rejectedCredentials are credentials HTX does not know, which it refuses to authenticate
var rejectedCredentials = &accounts.Credentials{Key: "rejected-key", Secret: "rejected-secret"}

// spotPrivateSubscriptions subscribes to the private spot order channel, so that the manager connects and authenticates
// the private spot endpoint
var spotPrivateSubscriptions = subscription.List{{Enabled: true, Asset: asset.Spot, Channel: subscription.MyOrdersChannel, Authenticated: true}}

func TestWebsocketLogin(t *testing.T) {
	t.Parallel()
	t.Run("authenticates", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, spotPrivateSubscriptions.Clone())
		_, err := ex.Websocket.GetConnection(exchange.WebsocketPrivate)
		require.NoError(t, err, "the private spot connection must authenticate")
		assert.True(t, ex.Websocket.CanUseAuthenticatedEndpoints(), "wsLogin should leave authenticated endpoints usable")
		if mockTests {
			var auth []map[string]any
			for _, raw := range venue.received(websocketPath(wsSpotURL + wsPrivatePath)) {
				var req map[string]any
				require.NoError(t, json.Unmarshal(raw, &req), "each request must be JSON")
				if req["action"] != wsRequestOp {
					continue
				}
				params, ok := req["params"].(map[string]any)
				require.True(t, ok, "the authentication must carry its parameters")
				// The mock has checked the signature, which signs the time of the request
				delete(params, "signature")
				delete(params, "timestamp")
				auth = append(auth, req)
			}
			assert.Equal(t, []map[string]any{{"action": "req", "ch": "auth", "params": map[string]any{
				"authType": "api", "accessKey": testAPIKey, "signatureMethod": "HmacSHA256", "signatureVersion": "2.1",
			}}}, auth, "wsLogin should authenticate once with HTX's parameters")
		}
	})
	t.Run("rejected credentials", func(t *testing.T) {
		t.Parallel()
		ex, _ := newWebsocketTestExchange(t, rejectedCredentials)
		err := dialWebsocketTestExchange(t, ex, spotPrivateSubscriptions.Clone())
		require.ErrorIs(t, err, errAPIResponse, "Connect must return HTX's refusal of the credentials")
		assert.ErrorContains(t, err, "auth.fail (2002)", "Connect should return HTX's reason")
	})
}

func TestWebsocketHandleV2Ping(t *testing.T) {
	t.Parallel()
	t.Run("answers", func(t *testing.T) {
		t.Parallel()
		skipLiveWithoutCredentials(t)
		ex, venue := newWebsocketTestExchange(t)
		connectWebsocketTestExchange(t, ex, spotPrivateSubscriptions.Clone())
		conn, err := ex.Websocket.GetConnection(exchange.WebsocketPrivate)
		require.NoError(t, err, "GetConnection must not error")
		require.NoError(t, ex.wsHandleV2ping(t.Context(), conn, []byte(`{"action":"ping","data":{"ts":1575537778296}}`)), "wsHandleV2ping must answer the heartbeat")
		if mockTests {
			assert.EventuallyWithT(t, func(c *assert.CollectT) {
				assert.Subset(c, venue.received(websocketPath(wsSpotURL+wsPrivatePath)), []json.RawMessage{
					json.RawMessage(`{"action":"pong","data":{"ts":1575537778295}}`),
					json.RawMessage(`{"action":"pong","data":{"ts":1575537778296}}`),
				}, "each heartbeat should be answered with its timestamp")
			}, 5*time.Second, 10*time.Millisecond, "HTX must receive each heartbeat's answer")
		}
	})
	t.Run("missing timestamp", func(t *testing.T) {
		t.Parallel()
		_, conn := newChannelTestExchange(t, exchange.WebsocketPrivate)
		require.ErrorIs(t, e.wsHandleV2ping(t.Context(), conn, []byte(`{"action":"ping"}`)), jsonparser.KeyPathNotFoundError, "wsHandleV2ping must require the heartbeat's timestamp")
	})
}

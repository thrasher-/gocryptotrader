package htx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/order/limits"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
)

// btc261225Pair is the quarterly delivery contract the market data fixture recorded
var btc261225Pair = currency.NewPairWithDelimiter("BTC", "261225", "-")

// marketDataCase is a market whose channels testdata/wsPublic.jsonl recorded live, and the endpoint it streams on
type marketDataCase struct {
	name     string
	endpoint exchange.URL
	asset    asset.Item
	pair     currency.Pair
	symbol   string
}

// marketDataCases are the markets wsPublic.jsonl recorded: spot, a delivery contract and the coin-margined and
// USDT-margined perpetual swaps
var marketDataCases = []marketDataCase{
	{name: "spot", endpoint: exchange.WebsocketSpot, asset: asset.Spot, pair: btcusdtPair, symbol: "btcusdt"},
	{name: "delivery", endpoint: exchange.WebsocketFutures, asset: asset.Futures, pair: btc261225Pair, symbol: "BTC261225"},
	{name: "coin-margined", endpoint: exchange.WebsocketCoinMargined, asset: asset.CoinMarginedFutures, pair: btcusdPair, symbol: "BTC-USD"},
	{name: "USDT-margined", endpoint: exchange.WebsocketUSDTMargined, asset: asset.USDTMarginedFutures, pair: btcusdtPair, symbol: "BTC-USDT"},
}

// replayMarketData holds a subscription to a market's recorded channel on a new connection, then handles the channel's
// frames, returning the exchange
func replayMarketData(t *testing.T, tc *marketDataCase, sub *subscription.Subscription, channel string) *Exchange {
	t.Helper()
	ex, conn := newChannelTestExchange(t, tc.endpoint)
	// HTX's BTC inverse contracts are each worth 100 USD
	if tc.asset == asset.Futures || tc.asset == asset.CoinMarginedFutures {
		require.NoError(t, limits.Load([]limits.MinMaxLevel{{Key: key.NewExchangeAssetPair(ex.Name, tc.asset, tc.pair), MultiplierDecimal: 100}}), "limits.Load must not error")
	}
	sub.Asset, sub.Pairs, sub.QualifiedChannel = tc.asset, currency.Pairs{tc.pair}, "market."+tc.symbol+"."+channel
	subscribeTestChannel(t, ex, conn, sub)
	for _, frame := range fixtureFrames(t, "wsPublic.jsonl", sub.QualifiedChannel) {
		require.NoErrorf(t, ex.wsHandleData(t.Context(), conn, frame), "wsHandleData must not error for %s", frame)
	}
	return ex
}

func TestWebsocketHandleCandleMsg(t *testing.T) {
	t.Parallel()
	for _, tc := range marketDataCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := replayMarketData(t, &tc, &subscription.Subscription{Channel: subscription.CandlesChannel, Interval: kline.OneMin}, "kline.1min")
			assert.Equal(t, expectedCandles(ex.Name)[tc.name], relayedPayloads(ex), "wsHandleCandleMsg should relay each recorded candle")
		})
	}
	t.Run("timestamp overflow", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
		err := ex.wsHandleCandleMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair}}, []byte(`{"tick":{"id":9223372036854775808}}`))
		require.ErrorIs(t, err, common.ErrInvalidResponse, "an unrepresentable candle timestamp must be rejected before dispatch")
		assert.Empty(t, relayedPayloads(ex), "invalid timestamps should not dispatch a candle")
	})
	t.Run("several pairs", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleCandleMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair, ethusdtPair}}, []byte(`{}`))
		assert.ErrorIs(t, err, subscription.ErrNotSinglePair, "wsHandleCandleMsg should refuse a subscription to several pairs")
	})
	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, e.wsHandleCandleMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair}}, []byte(`{`)), "wsHandleCandleMsg should refuse a malformed push")
	})
}

// expectedCandles returns the candles relayed from each market's recorded frames by an exchange. Candles count Volume
// in the base currency, which HTX names amount; QuoteVolume is spot's vol and USDT-margined contracts' trade_turnover,
// as inverse contracts send no quote volume
func expectedCandles(exchangeName string) map[string][]any {
	return map[string][]any{
		"spot": {
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdtPair,
				Asset:    asset.Spot,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:        time.UnixMilli(1795406520000).UTC(),
						Open:        61293.46,
						High:        61299.13,
						Low:         61291.15,
						Close:       61291.15,
						Volume:      0.000556002975487169,
						QuoteVolume: 34.07914064999996,
					},
				},
			},
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdtPair,
				Asset:    asset.Spot,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:        time.UnixMilli(1795406520000).UTC(),
						Open:        61293.46,
						High:        61299.13,
						Low:         61283,
						Close:       61283,
						Volume:      0.030298002975487168,
						QuoteVolume: 1856.75812665,
					},
				},
			},
		},
		"delivery": {
			kline.Item{
				Exchange: exchangeName,
				Pair:     btc261225Pair,
				Asset:    asset.Futures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61270.95,
						High:   61270.95,
						Low:    61270.95,
						Close:  61270.95,
						Volume: 0.0032641896363611142,
					},
				},
			},
			kline.Item{
				Exchange: exchangeName,
				Pair:     btc261225Pair,
				Asset:    asset.Futures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61270.95,
						High:   61270.95,
						Low:    61267.45,
						Close:  61267.45,
						Volume: 0.009792941853076515,
					},
				},
			},
		},
		"coin-margined": {
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdPair,
				Asset:    asset.CoinMarginedFutures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61170.8,
						High:   61170.8,
						Low:    61170.8,
						Close:  61170.8,
						Volume: 0.0032695338298665377,
					},
				},
			},
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdPair,
				Asset:    asset.CoinMarginedFutures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61170.8,
						High:   61170.8,
						Low:    61170.8,
						Close:  61170.8,
						Volume: 0.019617202979199225,
					},
				},
			},
		},
		"USDT-margined": {
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdtPair,
				Asset:    asset.USDTMarginedFutures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61277,
						High:   61280.8,
						Low:    61248.8,
						Close:  61248.8,
						Volume: 0.91, QuoteVolume: 55755.1564,
					},
				},
			},
			kline.Item{
				Exchange: exchangeName,
				Pair:     btcusdtPair,
				Asset:    asset.USDTMarginedFutures,
				Interval: kline.OneMin,
				Candles: []kline.Candle{
					{
						Time:   time.UnixMilli(1795406520000).UTC(),
						Open:   61277,
						High:   61280.8,
						Low:    61248.8,
						Close:  61280.6,
						Volume: 10.91, QuoteVolume: 668561.1564,
					},
				},
			},
		},
	}
}

func TestWebsocketHandleOrderbookMsg(t *testing.T) {
	t.Parallel()
	for _, tc := range marketDataCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := replayMarketData(t, &tc, &subscription.Subscription{Channel: subscription.OrderbookChannel}, "depth.step0")
			book, err := ex.Websocket.Orderbook.GetOrderbook(tc.pair, tc.asset)
			require.NoError(t, err, "GetOrderbook must find the recorded book")
			require.NotZero(t, book.InsertedAt, "the book must record when it was loaded")
			book.InsertedAt = time.Time{}
			assert.Equal(t, expectedBooks(ex.Name)[tc.name], book, "wsHandleOrderbookMsg should load the last recorded snapshot")
		})
	}
	type testCase struct {
		name  string
		raw   string
		pairs currency.Pairs
		err   error
	}
	for _, tc := range []testCase{
		{name: "bid price type", raw: `{"tick":{"bids":[["100",2]]}}`, err: errBidPriceTypeAssertion},
		{name: "bid amount type", raw: `{"tick":{"bids":[[100,"2"]]}}`, err: errBidAmountTypeAssertion},
		{name: "ask price type", raw: `{"tick":{"asks":[["100",2]]}}`, err: errAskPriceTypeAssertion},
		{name: "ask amount type", raw: `{"tick":{"asks":[[100,"2"]]}}`, err: errAskAmountTypeAssertion},
		{name: "empty bid", raw: `{"tick":{"bids":[[]]}}`, err: errInvalidBidData},
		{name: "short bid", raw: `{"tick":{"bids":[[100]]}}`, err: errInvalidBidData},
		{name: "long bid", raw: `{"tick":{"bids":[[100,2,3]]}}`, err: errInvalidBidData},
		{name: "empty ask", raw: `{"tick":{"asks":[[]]}}`, err: errInvalidAskData},
		{name: "short ask", raw: `{"tick":{"asks":[[100]]}}`, err: errInvalidAskData},
		{name: "long ask", raw: `{"tick":{"asks":[[100,2,3]]}}`, err: errInvalidAskData},
		{name: "several pairs", raw: `{}`, pairs: currency.Pairs{btcusdtPair, ethusdtPair}, err: subscription.ErrNotSinglePair},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
			pairs := tc.pairs
			if pairs == nil {
				pairs = currency.Pairs{btcusdtPair}
			}
			require.ErrorIs(t, ex.wsHandleOrderbookMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: pairs}, []byte(tc.raw)), tc.err, "an invalid book must be rejected")
			assert.Empty(t, relayedPayloads(ex), "an invalid book should not dispatch")
		})
	}
}

// expectedBooks returns the books an exchange loads from each market's last recorded snapshot
func expectedBooks(exchangeName string) map[string]*orderbook.Book {
	return map[string]*orderbook.Book{
		"spot": {
			Bids: orderbook.Levels{
				{
					Amount: 0.028642,
					Price:  61279.09,
				},
				{
					Amount: 0.080517,
					Price:  61278.71,
				},
				{
					Amount: 0.032623,
					Price:  61275,
				},
				{
					Amount: 0.109159,
					Price:  61274.99,
				},
				{
					Amount: 0.000131,
					Price:  61274.17,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 0.028642,
					Price:  61280.52,
				},
				{
					Amount: 0.000131,
					Price:  61280.53,
				},
				{
					Amount: 0.024254,
					Price:  61288.54,
				},
				{
					Amount: 0.081252,
					Price:  61288.55,
				},
				{
					Amount: 0.001933,
					Price:  61290.4,
				},
			},
			Exchange:          exchangeName,
			Pair:              btcusdtPair,
			Asset:             asset.Spot,
			LastUpdated:       time.UnixMilli(1795406558139),
			ValidateOrderbook: true,
		},
		"delivery": {
			Bids: orderbook.Levels{
				{
					Amount: 1,
					Price:  60815.15,
				},
				{
					Amount: 1,
					Price:  60814.9,
				},
				{
					Amount: 1,
					Price:  60814.65,
				},
				{
					Amount: 1,
					Price:  60814.4,
				},
				{
					Amount: 1,
					Price:  60814.15,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 3,
					Price:  61864.58,
				},
				{
					Amount: 1,
					Price:  61864.83,
				},
				{
					Amount: 1,
					Price:  61865.08,
				},
				{
					Amount: 1,
					Price:  61865.33,
				},
				{
					Amount: 1,
					Price:  61865.58,
				},
			},
			Exchange:          exchangeName,
			Pair:              btc261225Pair,
			Asset:             asset.Futures,
			LastUpdated:       time.UnixMilli(1795406557624),
			ValidateOrderbook: true,
		},
		"coin-margined": {
			Bids: orderbook.Levels{
				{
					Amount: 43,
					Price:  61154.8,
				},
				{
					Amount: 48,
					Price:  61134.6,
				},
				{
					Amount: 1,
					Price:  61105.3,
				},
				{
					Amount: 3,
					Price:  61087.6,
				},
				{
					Amount: 1,
					Price:  61081.1,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 125,
					Price:  61170.8,
				},
				{
					Amount: 1,
					Price:  61171,
				},
				{
					Amount: 7,
					Price:  61192.6,
				},
				{
					Amount: 1,
					Price:  61224.2,
				},
				{
					Amount: 1,
					Price:  61224.8,
				},
			},
			Exchange:          exchangeName,
			Pair:              btcusdPair,
			Asset:             asset.CoinMarginedFutures,
			LastUpdated:       time.UnixMilli(1795406557490),
			ValidateOrderbook: true,
		},
		"USDT-margined": {
			Bids: orderbook.Levels{
				{
					Amount: 5354,
					Price:  61254.8,
				},
				{
					Amount: 307,
					Price:  61253.2,
				},
				{
					Amount: 771,
					Price:  61253.1,
				},
				{
					Amount: 467,
					Price:  61252.2,
				},
				{
					Amount: 966,
					Price:  61251.1,
				},
			},
			Asks: orderbook.Levels{
				{
					Amount: 1940,
					Price:  61254.9,
				},
				{
					Amount: 77,
					Price:  61255.9,
				},
				{
					Amount: 125,
					Price:  61256,
				},
				{
					Amount: 77,
					Price:  61258,
				},
				{
					Amount: 229,
					Price:  61258.2,
				},
			},
			Exchange:          exchangeName,
			Pair:              btcusdtPair,
			Asset:             asset.USDTMarginedFutures,
			LastUpdated:       time.UnixMilli(1795406557635),
			ValidateOrderbook: true,
		},
	}
}

func TestWebsocketHandleAllTradesMsg(t *testing.T) {
	t.Parallel()
	for _, tc := range marketDataCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := replayMarketData(t, &tc, &subscription.Subscription{Channel: subscription.AllTradesChannel}, "trade.detail")
			assert.Equal(t, expectedTrades(ex.Name)[tc.name], relayedPayloads(ex), "wsHandleAllTradesMsg should relay each recorded trade")
		})
	}
	t.Run("trade feed off", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
		ex.Features.Enabled.TradeFeed = false
		require.NoError(t, ex.wsHandleAllTradesMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair}}, fixtureFrames(t, "wsPublic.jsonl", "market.btcusdt.trade.detail")[0]), "wsHandleAllTradesMsg must not error with the trade feed off")
		assert.Empty(t, relayedPayloads(ex), "wsHandleAllTradesMsg should relay nothing with the trade feed off")
	})
	t.Run("several pairs", func(t *testing.T) {
		t.Parallel()
		ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
		err := ex.wsHandleAllTradesMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair, ethusdtPair}}, []byte(`{}`))
		assert.ErrorIs(t, err, subscription.ErrNotSinglePair, "wsHandleAllTradesMsg should refuse a subscription to several pairs")
	})
}

// expectedTrades returns the trades an exchange relays from each market's recorded frames. Spot trades carry HTX's trade
// ID, contract trades only their ID, and contract trades count Amount in contracts
func expectedTrades(exchangeName string) map[string][]any {
	return map[string][]any{
		"spot": {
			trade.Data{
				TID:          "103670589321",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.Spot,
				Side:         order.Sell,
				Price:        61291.15,
				Amount:       0.000131,
				Timestamp:    time.UnixMilli(1795406526078).UTC(),
			},
			trade.Data{
				TID:          "103670589323",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.Spot,
				Side:         order.Buy,
				Price:        61283,
				Amount:       0.028642,
				Timestamp:    time.UnixMilli(1795406559909).UTC(),
			},
			trade.Data{
				TID:          "103670589322",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.Spot,
				Side:         order.Buy,
				Price:        61283,
				Amount:       0.0011,
				Timestamp:    time.UnixMilli(1795406559909).UTC(),
			},
		},
		"delivery": {
			trade.Data{
				TID:          "2652002649085330000",
				Exchange:     exchangeName,
				CurrencyPair: btc261225Pair,
				AssetType:    asset.Futures,
				Side:         order.Sell,
				Price:        61270.95,
				Amount:       0.0032641896363611142,
				Timestamp:    time.UnixMilli(1795406525425).UTC(),
			},
			trade.Data{
				TID:          "2652002649100140000",
				Exchange:     exchangeName,
				CurrencyPair: btc261225Pair,
				AssetType:    asset.Futures,
				Side:         order.Sell,
				Price:        61267.45,
				Amount:       0.006528752216715401,
				Timestamp:    time.UnixMilli(1795406574418).UTC(),
			},
		},
		"coin-margined": {
			trade.Data{
				TID:          "1000050015584030000",
				Exchange:     exchangeName,
				CurrencyPair: btcusdPair,
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Sell,
				Price:        61170.8,
				Amount:       0.0032695338298665377,
				Timestamp:    time.UnixMilli(1795406531432).UTC(),
			},
			trade.Data{
				TID:          "1000050015599100000",
				Exchange:     exchangeName,
				CurrencyPair: btcusdPair,
				AssetType:    asset.CoinMarginedFutures,
				Side:         order.Sell,
				Price:        61170.8,
				Amount:       0.016347669149332687,
				Timestamp:    time.UnixMilli(1795406579772).UTC(),
			},
		},
		"USDT-margined": {
			trade.Data{
				TID:          "1001349398915650000",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61248.8,
				Amount:       0.006,
				Timestamp:    time.UnixMilli(1795406549405).UTC(),
			},
			trade.Data{
				TID:          "1001349399128760000",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61280.6,
				Amount:       0.98,
				Timestamp:    time.UnixMilli(1795406562739).UTC(),
			},
			trade.Data{
				TID:          "1001349399128760001",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61280.6,
				Amount:       0.076,
				Timestamp:    time.UnixMilli(1795406562739).UTC(),
			},
			trade.Data{
				TID:          "1001349399128760002",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61280.6,
				Amount:       0.088,
				Timestamp:    time.UnixMilli(1795406562739).UTC(),
			},
			trade.Data{
				TID:          "1001349399128760003",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61280.6,
				Amount:       0.082,
				Timestamp:    time.UnixMilli(1795406562739).UTC(),
			},
			trade.Data{
				TID:          "1001349399128760004",
				Exchange:     exchangeName,
				CurrencyPair: btcusdtPair,
				AssetType:    asset.USDTMarginedFutures,
				Side:         order.Sell,
				Price:        61280.6,
				Amount:       0.158,
				Timestamp:    time.UnixMilli(1795406562739).UTC(),
			},
		},
	}
}

func TestWebsocketHandleTickerMsg(t *testing.T) {
	t.Parallel()
	for _, tc := range marketDataCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex := replayMarketData(t, &tc, &subscription.Subscription{Channel: subscription.TickerChannel}, "detail")
			exp := expectedTickers(ex.Name)[tc.name]
			assert.Equal(t, exp, relayedPayloads(ex), "wsHandleTickerMsg should relay each recorded ticker")
			stored, err := ticker.GetTicker(ex.Name, tc.pair, tc.asset)
			require.NoError(t, err, "GetTicker must find the recorded ticker")
			require.NotEmpty(t, exp, "a ticker must be expected")
			assert.Equal(t, exp[len(exp)-1], stored, "wsHandleTickerMsg should store the last recorded ticker")
		})
	}
	type testCase struct {
		name string
		raw  string
		err  error
	}
	for _, tc := range []testCase{
		{name: "short bid", raw: `{"tick":{"bid":[100]}}`, err: errInvalidBidData},
		{name: "long ask", raw: `{"tick":{"ask":[101,3,4]}}`, err: errInvalidAskData},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ex, _ := newChannelTestExchange(t, exchange.WebsocketSpot)
			require.ErrorIs(t, ex.wsHandleTickerMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair}}, []byte(tc.raw)), tc.err, "invalid quote tuple must be rejected")
			assert.Empty(t, relayedPayloads(ex), "invalid tick should not dispatch")
		})
	}
	t.Run("several pairs", func(t *testing.T) {
		t.Parallel()
		err := e.wsHandleTickerMsg(t.Context(), &subscription.Subscription{Asset: asset.Spot, Pairs: currency.Pairs{btcusdtPair, ethusdtPair}}, []byte(`{}`))
		assert.ErrorIs(t, err, subscription.ErrNotSinglePair, "wsHandleTickerMsg should refuse a subscription to several pairs")
	})
}

// expectedTickers returns the tickers an exchange relays from each market's recorded frames. Contract tickers carry the
// best bid and ask, and the inverse contracts' quote volume is their contracts' value in USD
func expectedTickers(exchangeName string) map[string][]any {
	return map[string][]any{
		"spot": {
			&ticker.Price{
				Last:         61291.15,
				High:         61956.21,
				Low:          58797.46,
				BaseVolume:   2320.1251004225164,
				QuoteVolume:  140261256.19999874,
				Open:         59610.4,
				Close:        61291.15,
				Pair:         btcusdtPair,
				ExchangeName: exchangeName,
				AssetType:    asset.Spot,
				LastUpdated:  time.UnixMilli(1795406526080),
			},
			&ticker.Price{
				Last:         61283,
				High:         61956.21,
				Low:          58797.46,
				BaseVolume:   2320.1548424225166,
				QuoteVolume:  140263078.87898472,
				Open:         59610.4,
				Close:        61283,
				Pair:         btcusdtPair,
				ExchangeName: exchangeName,
				AssetType:    asset.Spot,
				LastUpdated:  time.UnixMilli(1795406559912),
			},
		},
		"delivery": {
			&ticker.Price{
				Last:         61270.95,
				High:         61808.25,
				Low:          60405.05,
				Bid:          61270.95,
				BidSize:      1,
				Ask:          61880.94,
				AskSize:      2,
				BaseVolume:   6.570378552247695,
				QuoteVolume:  397600,
				Open:         60877.55,
				Close:        61270.95,
				Pair:         btc261225Pair,
				ExchangeName: exchangeName,
				AssetType:    asset.Futures,
				LastUpdated:  time.UnixMilli(1795406525427),
			},
			&ticker.Price{
				Last:         61267.45,
				High:         61808.25,
				Low:          60405.05,
				Bid:          61267.45,
				BidSize:      2,
				Ask:          61888.46,
				AskSize:      3,
				BaseVolume:   6.576907304464411,
				QuoteVolume:  398000,
				Open:         60877.55,
				Close:        61267.45,
				Pair:         btc261225Pair,
				ExchangeName: exchangeName,
				AssetType:    asset.Futures,
				LastUpdated:  time.UnixMilli(1795406574421),
			},
		},
		"coin-margined": {
			&ticker.Price{
				Last:         61170.8,
				High:         61939.8,
				Low:          60195.8,
				Bid:          61170.8,
				BidSize:      1,
				Ask:          61171,
				AskSize:      1,
				BaseVolume:   89.77961718665136,
				QuoteVolume:  5475000,
				Open:         60854.7,
				Close:        61170.8,
				Pair:         btcusdPair,
				ExchangeName: exchangeName,
				AssetType:    asset.CoinMarginedFutures,
				LastUpdated:  time.UnixMilli(1795406531435),
			},
			&ticker.Price{
				Last:         61170.8,
				High:         61939.8,
				Low:          60195.8,
				Bid:          61154.8,
				BidSize:      40,
				Ask:          61171,
				AskSize:      1,
				BaseVolume:   89.79596485580069,
				QuoteVolume:  5476000,
				Open:         60854.7,
				Close:        61170.8,
				Pair:         btcusdPair,
				ExchangeName: exchangeName,
				AssetType:    asset.CoinMarginedFutures,
				LastUpdated:  time.UnixMilli(1795406579775),
			},
		},
		"USDT-margined": {
			&ticker.Price{
				Last:         61248.8,
				High:         61950.3,
				Low:          60361.5,
				Bid:          61248.8,
				BidSize:      5786,
				Ask:          61248.9,
				AskSize:      1360,
				BaseVolume:   7751.698,
				QuoteVolume:  470052791.3926,
				Open:         60862.3,
				Close:        61248.8,
				Pair:         btcusdtPair,
				ExchangeName: exchangeName,
				AssetType:    asset.USDTMarginedFutures,
				LastUpdated:  time.UnixMilli(1795406549408),
			},
			&ticker.Price{
				Last:         61280.6,
				High:         61950.3,
				Low:          60361.5,
				Bid:          61280.6,
				BidSize:      5136,
				Ask:          61280.7,
				AskSize:      1514,
				BaseVolume:   7761.698,
				QuoteVolume:  470665597.3926,
				Open:         60862.3,
				Close:        61280.6,
				Pair:         btcusdtPair,
				ExchangeName: exchangeName,
				AssetType:    asset.USDTMarginedFutures,
				LastUpdated:  time.UnixMilli(1795406562740),
			},
		},
	}
}

func TestWebsocketHandleV1Ping(t *testing.T) {
	t.Parallel()
	ex, venue := newWebsocketTestExchange(t)
	require.NoError(t, ex.SetPairs(currency.Pairs{btcusdtPair}, asset.Spot, true), "SetPairs must not error")
	connectWebsocketTestExchange(t, ex, subscription.List{{Enabled: true, Asset: asset.Spot, Channel: subscription.TickerChannel}})
	conn, err := ex.Websocket.GetConnection(exchange.WebsocketSpot)
	require.NoError(t, err, "GetConnection must not error")
	require.NoError(t, ex.wsHandleV1ping(t.Context(), conn, 1795405851620), "wsHandleV1ping must answer the heartbeat")
	if mockTests {
		assert.EventuallyWithT(t, func(c *assert.CollectT) {
			assert.Subset(c, venue.received(websocketPath(wsSpotURL+wsPublicPath)), []json.RawMessage{
				json.RawMessage(`{"pong":1795405851619}`),
				json.RawMessage(`{"pong":1795405851620}`),
			}, "each heartbeat should be answered with its value")
		}, 5*time.Second, 10*time.Millisecond, "HTX must receive each heartbeat's answer")
	}
}

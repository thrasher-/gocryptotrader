package gate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

func buildBenchOBUSnapshotPayload(levels int) []byte {
	var bids, asks strings.Builder
	for i := range levels {
		if i > 0 {
			bids.WriteByte(',')
			asks.WriteByte(',')
		}
		fmt.Fprintf(&bids, `["%.1f","%.4f"]`, 95000.0-float64(i)*0.5, 0.25+float64(i)*0.01)
		fmt.Fprintf(&asks, `["%.1f","%.4f"]`, 95000.5+float64(i)*0.5, 0.25+float64(i)*0.01)
	}
	return fmt.Appendf(nil, `{"time":1757377580,"time_ms":1757377580046,"channel":"spot.obu","event":"update","result":{"t":1757377580046,"full":true,"s":"ob.BTC_USDT.50","u":1000,"b":[%s],"a":[%s]}}`, bids.String(), asks.String())
}

func buildBenchFuturesOBSnapshotPayload(levels int) []byte {
	var bids, asks strings.Builder
	for i := range levels {
		if i > 0 {
			bids.WriteByte(',')
			asks.WriteByte(',')
		}
		fmt.Fprintf(&bids, `{"p":"%.1f","s":%d}`, 95000.0-float64(i)*0.5, 10+i)
		fmt.Fprintf(&asks, `{"p":"%.1f","s":%d}`, 95000.5+float64(i)*0.5, 10+i)
	}
	return fmt.Appendf(nil, `{"time":1757377580,"time_ms":1757377580046,"channel":"futures.order_book","event":"all","result":{"t":1757377580046,"contract":"BTC_USDT","id":1000,"bids":[%s],"asks":[%s]}}`, bids.String(), asks.String())
}

// BenchmarkWsHandleData measures each Gate websocket handler separately, so a regression names its handler
func BenchmarkWsHandleData(b *testing.B) {
	ex := new(Exchange)
	require.NoError(b, testexch.Setup(ex), "Test instance Setup must not error")
	ex.Name = "BenchmarkGateWS"
	ex.ValidateOrderbook = true

	btcUSDT := currency.NewPairWithDelimiter("BTC", "USDT", currency.UnderscoreDelimiter)
	require.NoError(b, ex.CurrencyPairs.StorePairs(asset.Spot, currency.Pairs{btcUSDT}, false), "StorePairs must not error for spot available")
	require.NoError(b, ex.CurrencyPairs.StorePairs(asset.Spot, currency.Pairs{btcUSDT}, true), "StorePairs must not error for spot enabled")
	require.NoError(b, ex.CurrencyPairs.StorePairs(asset.USDTMarginedFutures, currency.Pairs{btcUSDT}, false), "StorePairs must not error for futures available")
	require.NoError(b, ex.CurrencyPairs.StorePairs(asset.USDTMarginedFutures, currency.Pairs{btcUSDT}, true), "StorePairs must not error for futures enabled")
	for _, a := range []asset.Item{asset.Margin, asset.CrossMargin} {
		require.NoError(b, ex.CurrencyPairs.SetAssetEnabled(a, false), "SetAssetEnabled must not error")
	}

	obuSnapshot := buildBenchOBUSnapshotPayload(50)
	// FirstUpdateID 1001 matches the seeded LastUpdateID 1000, and LastUpdateID 1000 keeps it matched across iterations.
	obuUpdate := []byte(`{"time":1757377580,"time_ms":1757377580073,"channel":"spot.obu","event":"update","result":{"t":1757377580073,"s":"ob.BTC_USDT.50","u":1000,"U":1001,"b":[["95000.0","0.5000"],["94999.5","0.3000"]],"a":[["95000.5","0.4000"],["95001.0","0.2000"]]}}`)
	spotTicker := []byte(`{"time":1757377580,"time_ms":1757377580100,"channel":"spot.tickers","event":"update","result":{"currency_pair":"BTC_USDT","last":"95000.1","lowest_ask":"95000.5","highest_bid":"95000.0","change_percentage":"1.25","base_volume":"1234.5","quote_volume":"117277500.0","high_24h":"96000.0","low_24h":"93500.0"}}`)
	spotTrade := []byte(`{"time":1757377580,"time_ms":1757377580120,"channel":"spot.trades","event":"update","result":{"id":987654321,"create_time":1757377580,"create_time_ms":"1757377580120.0","side":"buy","currency_pair":"BTC_USDT","amount":"0.05","price":"95000.5"}}`)
	spotCandle := []byte(`{"time":1757377580,"time_ms":1757377580150,"channel":"spot.candlesticks","event":"update","result":{"t":"1757377580","v":"2362.32","c":"95000.1","h":"95100.0","l":"94900.0","o":"94950.0","n":"5m_BTC_USDT"}}`)
	spotBookTicker := []byte(`{"time":1757377580,"time_ms":1757377580160,"channel":"spot.book_ticker","event":"update","result":{"t":1757377580160,"u":48733182,"s":"BTC_USDT","b":"95000.0","B":"0.5","a":"95000.5","A":"0.4"}}`)
	spotOrder := []byte(`{"time":1757377580,"time_ms":1757377580170,"channel":"spot.orders","event":"update","result":[{"id":"12345678","text":"t-bench1","create_time":"1757377570","create_time_ms":"1757377570000","update_time":"1757377580","update_time_ms":"1757377580170","event":"finish","currency_pair":"BTC_USDT","type":"limit","account":"spot","side":"buy","amount":"1.0","price":"95000.0","time_in_force":"gtc","left":"0","filled_total":"95000.0","avg_deal_price":"95000.0","fee":"0.0001","fee_currency":"BTC","finish_as":"filled"}]}`)

	futuresTicker := []byte(`{"time":1757377580,"time_ms":1757377580200,"channel":"futures.tickers","event":"update","result":[{"contract":"BTC_USDT","last":"95000.5","change_percentage":"1.2","funding_rate":"0.0001","funding_rate_indicative":"0.0001","mark_price":"95001.0","index_price":"95000.2","total_size":"500000","volume_24h":"100000","volume_24h_btc":"1000","volume_24h_usd":"95000000","quanto_base_rate":"0","volume_24h_quote":"95000000","volume_24h_settle":"95000000","volume_24h_base":"1000","low_24h":"93500.0","high_24h":"96000.0"}]}`)
	futuresTrade := []byte(`{"time":1757377580,"time_ms":1757377580210,"channel":"futures.trades","event":"update","result":[{"size":15,"id":987654322,"create_time_ms":1757377580210,"price":"95000.5","contract":"BTC_USDT"}]}`)
	futuresCandle := []byte(`{"time":1757377580,"time_ms":1757377580220,"channel":"futures.candlesticks","event":"update","result":[{"t":1757377580,"v":2500,"c":"95000.5","h":"95100.0","l":"94900.0","o":"94950.0","n":"5m_BTC_USDT"}]}`)
	futuresOrder := []byte(`{"time":1757377580,"time_ms":1757377580230,"channel":"futures.orders","event":"update","result":[{"contract":"BTC_USDT","create_time":1757377570,"create_time_ms":1757377570000,"fill_price":95000.5,"finish_as":"filled","finish_time":1757377580,"finish_time_ms":1757377580230,"id":12345679,"left":0,"price":95000.5,"size":10,"status":"finished","text":"t-bench2","tif":"gtc","user":1001}]}`)
	futuresOBSnapshot := buildBenchFuturesOBSnapshotPayload(20)

	drain := func(relays bool) {
		select {
		case <-ex.Websocket.DataHandler.C:
			if !relays {
				b.Fatal("handler must not relay this message")
			}
		default:
			if relays {
				b.Fatal("handler must relay this message")
			}
		}
	}

	// Seed the spot OBU book before running incremental updates.
	require.NoError(b, ex.WebsocketHandleSpotData(b.Context(), nil, obuSnapshot), "seed spot.obu snapshot must not error")
	drain(true)

	for _, tc := range []struct {
		name    string
		payload []byte
		futures bool
		relays  bool
	}{
		{name: "SpotOBUSnapshot", payload: obuSnapshot, relays: true},
		{name: "SpotOBUUpdate", payload: obuUpdate, relays: true},
		{name: "SpotTicker", payload: spotTicker, relays: true},
		{name: "SpotTrade", payload: spotTrade, relays: true},
		{name: "SpotCandlestick", payload: spotCandle, relays: true},
		{name: "SpotBookTicker", payload: spotBookTicker, relays: true},
		{name: "SpotOrder", payload: spotOrder, relays: true},
		{name: "FuturesTicker", payload: futuresTicker, futures: true, relays: true},
		{name: "FuturesTrade", payload: futuresTrade, futures: true, relays: true},
		{name: "FuturesCandlestick", payload: futuresCandle, futures: true, relays: true},
		{name: "FuturesOrder", payload: futuresOrder, futures: true, relays: true},
		{name: "FuturesOrderbookSnapshot", payload: futuresOBSnapshot, futures: true, relays: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			run := func() error {
				if tc.futures {
					return ex.WebsocketHandleFuturesData(ctx, nil, tc.payload, asset.USDTMarginedFutures)
				}
				return ex.WebsocketHandleSpotData(ctx, nil, tc.payload)
			}
			// Warm up lazy indices/stores before measuring steady-state streaming.
			if tc.name == "SpotOBUUpdate" {
				require.NoError(b, ex.WebsocketHandleSpotData(ctx, nil, obuSnapshot), "seed snapshot must not error")
				drain(true)
			}
			require.NoError(b, run(), "warm-up handler call must not error")
			drain(tc.relays)

			for b.Loop() {
				if err := run(); err != nil {
					b.Fatal(err)
				}
				drain(tc.relays)
			}
		})
	}
}

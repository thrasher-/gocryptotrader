package gate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	gws "github.com/gorilla/websocket"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fill"
	"github.com/thrasher-corp/gocryptotrader/exchanges/futures"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
	"github.com/thrasher-corp/gocryptotrader/log"
	"github.com/thrasher-corp/gocryptotrader/types"
)

const (
	btcFuturesWebsocketURL         = "wss://fx-ws.gateio.ws/v4/ws/btc"
	usdtFuturesWebsocketURL        = "wss://fx-ws.gateio.ws/v4/ws/usdt"
	testnetBTCFuturesWebsocketURL  = "wss://fx-ws-testnet.gateio.ws/v4/ws/btc"
	testnetUSDTFuturesWebsocketURL = "wss://ws-testnet.gate.com/v4/ws/futures/usdt"

	futuresPingChannel            = "futures.ping"
	futuresTickersChannel         = "futures.tickers"
	futuresTradesChannel          = "futures.trades"
	futuresOrderbookChannel       = "futures.order_book"
	futuresOrderbookTickerChannel = "futures.book_ticker"
	futuresOrderbookUpdateChannel = "futures.order_book_update"
	futuresOrderbookV2            = "futures.obu"
	futuresCandlesticksChannel    = "futures.candlesticks"
	futuresOrdersChannel          = "futures.orders"

	//  authenticated channels
	futuresUserTradesChannel        = "futures.usertrades"
	futuresLiquidatesChannel        = "futures.liquidates"
	futuresAutoDeleveragesChannel   = "futures.auto_deleverages"
	futuresAutoPositionCloseChannel = "futures.position_closes"
	futuresBalancesChannel          = "futures.balances"
	futuresReduceRiskLimitsChannel  = "futures.reduce_risk_limits"
	futuresPositionsChannel         = "futures.positions"
	futuresAutoOrdersChannel        = "futures.autoorders"

	futuresOrderbookUpdateLimit uint64 = 20
	futuresOrderbookV2Limit     uint64 = 50
)

var defaultFuturesSubscriptions = []string{
	futuresTickersChannel,
	futuresTradesChannel,
	futuresOrderbookV2,
	futuresCandlesticksChannel,
}

var defaultCoinMarginedFuturesSubscriptions = []string{
	futuresTickersChannel,
	futuresTradesChannel,
	futuresOrderbookUpdateChannel,
	futuresCandlesticksChannel,
}

var errNoChannelsSupplied = errors.New("no channels supplied")

const (
	allFuturesContracts          = "!all"
	contractPayloadOverrideParam = "contractPayloadOverride"
	omitContractParam            = "omitContract"
	requiresUserPlaceholderParam = "requiresUserPlaceholder"
	invalidUserID                = "invalidUserID"
)

// WebsocketFuturesConnect initiates a websocket connection for a perpetual futures asset
func (e *Exchange) WebsocketFuturesConnect(ctx context.Context, conn websocket.Connection, a asset.Item) error {
	if err := e.CurrencyPairs.IsAssetEnabled(a); err != nil {
		return err
	}
	if err := conn.Dial(ctx, &gws.Dialer{}, http.Header{sizeDecimalHeader: []string{"1"}}, nil); err != nil {
		return err
	}
	pingHandler, err := getWSPingHandler(futuresPingChannel)
	if err != nil {
		return err
	}
	conn.SetupPingHandler(websocketRateLimitNotNeededEPL, pingHandler)
	return nil
}

// prepareFuturesUserIDs warms the credential and settlement-scoped account ID cache used by
// authenticated futures subscriptions. Bootstrap calls it eagerly and websocket pre-connect
// calls it outside the manager lock, allowing a later reconnect to retry failed lookups without
// putting REST requests in subscription generation. A failed lookup leaves the cache cold so
// generation can retain public and user-ID-independent channels.
func (e *Exchange) prepareFuturesUserIDs(ctx context.Context) {
	if !e.Websocket.IsEnabled() || !e.Websocket.CanUseAuthenticatedEndpoints() {
		return
	}
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		e.Websocket.SetCanUseAuthenticatedEndpoints(false)
		return
	}

	for _, a := range []asset.Item{asset.USDTMarginedFutures, asset.CoinMarginedFutures} {
		pairs, err := e.GetEnabledPairs(a)
		if err != nil || len(pairs) == 0 {
			continue
		}
		settlementCurrency, err := getSettlementCurrency(currency.EMPTYPAIR, a)
		if err != nil || e.getFuturesUserID(creds.Key, settlementCurrency) != "" {
			continue
		}
		if err := e.cacheFuturesUserID(ctx, creds.Key, settlementCurrency); err != nil {
			log.Errorf(log.ExchangeSys, "%s: error preparing futures account user ID: %v", e.Name, err)
		}
	}
}

// GenerateFuturesDefaultSubscriptions returns default subscriptions information.
// TODO: Update to use the new subscription template system
func (e *Exchange) GenerateFuturesDefaultSubscriptions(ctx context.Context, a asset.Item) (subscription.List, error) {
	if a != asset.USDTMarginedFutures && a != asset.CoinMarginedFutures {
		return nil, fmt.Errorf("%w: %s", asset.ErrNotSupported, a)
	}

	channelsToSubscribe := defaultFuturesSubscriptions
	if a == asset.CoinMarginedFutures {
		channelsToSubscribe = defaultCoinMarginedFuturesSubscriptions
	}

	pairs, err := e.GetEnabledPairs(a)
	if err != nil {
		if errors.Is(err, asset.ErrNotEnabled) {
			return nil, nil // no enabled pairs, subscriptions require an associated pair.
		}
		return nil, err
	}

	if len(pairs) == 0 {
		return nil, nil
	}

	var userID string
	if e.Websocket.CanUseAuthenticatedEndpoints() {
		creds, err := e.GetCredentials(ctx)
		if err != nil {
			e.Websocket.SetCanUseAuthenticatedEndpoints(false)
		} else {
			settlementCurrency, err := getSettlementCurrency(currency.EMPTYPAIR, a)
			if err != nil {
				return nil, err
			}
			if userID = e.getFuturesUserID(creds.Key, settlementCurrency); userID == "" {
				userID = invalidUserID
			}
		}
	}

	var subscriptions subscription.List
	for i := range channelsToSubscribe {
		for j := range pairs {
			var params map[string]any
			switch channelsToSubscribe[i] {
			case futuresOrderbookChannel:
				params = map[string]any{"limit": 100, intervalParamKey: "0"}
			case futuresCandlesticksChannel:
				params = map[string]any{intervalParamKey: kline.FiveMin}
			case futuresOrderbookUpdateChannel:
				// This is the fastest frequency available for futures orderbook updates 20 levels every 20ms
				params = map[string]any{
					"frequency": kline.TwentyMilliseconds,
					"level":     strconv.FormatUint(futuresOrderbookUpdateLimit, 10),
				}
			case futuresOrderbookV2:
				// Fastest frequency available. 50 levels which defaults to 20ms frequency
				params = map[string]any{"level": futuresOrderbookV2Limit}
			}
			fPair, err := e.FormatExchangeCurrency(pairs[j], a)
			if err != nil {
				return nil, err
			}
			sub := &subscription.Subscription{
				Channel: channelsToSubscribe[i],
				Pairs:   currency.Pairs{fPair.Upper()},
				Params:  params,
				Asset:   a,
			}
			if sub.Channel == futuresOrderbookV2 {
				sub.QualifiedChannel = "ob." + sub.Pairs[0].String() + "." + strconv.FormatUint(futuresOrderbookV2Limit, 10)
			}
			subscriptions = append(subscriptions, sub)
		}
	}
	if e.Websocket.CanUseAuthenticatedEndpoints() {
	channels:
		for _, channel := range []string{
			futuresOrdersChannel,
			futuresUserTradesChannel,
			futuresLiquidatesChannel,
			futuresAutoDeleveragesChannel,
			futuresAutoPositionCloseChannel,
			futuresBalancesChannel,
			futuresReduceRiskLimitsChannel,
			futuresPositionsChannel,
			futuresAutoOrdersChannel,
		} {
			params := map[string]any{contractPayloadOverrideParam: allFuturesContracts}
			switch channel {
			case futuresPositionsChannel:
				// Gate deprecated the user ID value but still requires its positional placeholder.
				params[requiresUserPlaceholderParam] = true
			case futuresBalancesChannel:
				if userID == invalidUserID {
					log.Errorf(log.WebsocketMgr, "%s: skipping authenticated channel subscription: invalid user ID for %s channel", e.Name, channel)
					continue channels
				}
				delete(params, contractPayloadOverrideParam)
				params[omitContractParam] = true
				params["user"] = userID
			case futuresAutoOrdersChannel:
			default:
				if userID == invalidUserID {
					log.Errorf(log.WebsocketMgr, "%s: skipping authenticated channel subscription: invalid user ID for %s channel", e.Name, channel)
					continue channels
				}
				params["user"] = userID
			}
			subscriptions = append(subscriptions, &subscription.Subscription{
				Channel: channel,
				Pairs:   pairs[0:1],
				Params:  params,
				Asset:   a,
			})
		}
	}
	return subscriptions, nil
}

// futuresUserIDKey scopes a cached account ID to one credential and settlement account;
// Gate treats each settlement currency as a separate futures account.
func futuresUserIDKey(credentialKey string, settlementCurrency currency.Code) string {
	return credentialKey + "/" + settlementCurrency.Upper().String()
}

func (e *Exchange) setFuturesUserID(credentialKey string, settlementCurrency currency.Code, userID string) {
	e.futuresUserIDMu.Lock()
	defer e.futuresUserIDMu.Unlock()
	if e.futuresUserIDs == nil {
		e.futuresUserIDs = make(map[string]string)
	}
	e.futuresUserIDs[futuresUserIDKey(credentialKey, settlementCurrency)] = userID
}

func (e *Exchange) getFuturesUserID(credentialKey string, settlementCurrency currency.Code) string {
	e.futuresUserIDMu.RLock()
	defer e.futuresUserIDMu.RUnlock()
	return e.futuresUserIDs[futuresUserIDKey(credentialKey, settlementCurrency)]
}

func (e *Exchange) cacheFuturesUserID(ctx context.Context, credentialKey string, settlementCurrency currency.Code) error {
	account, err := e.QueryFuturesAccount(ctx, settlementCurrency)
	if err != nil {
		return err
	}
	if account == nil || account.User == 0 {
		return fmt.Errorf("futures account user ID missing for %s", settlementCurrency)
	}
	e.setFuturesUserID(credentialKey, settlementCurrency, strconv.FormatUint(account.User, 10))
	return nil
}

// FuturesSubscribe sends a websocket message to stop receiving data from the channel
func (e *Exchange) FuturesSubscribe(ctx context.Context, conn websocket.Connection, channelsToUnsubscribe subscription.List) error {
	return e.handleSubscription(ctx, conn, subscribeEvent, channelsToUnsubscribe, e.generateFuturesPayload)
}

// FuturesUnsubscribe sends a websocket message to stop receiving data from the channel
func (e *Exchange) FuturesUnsubscribe(ctx context.Context, conn websocket.Connection, channelsToUnsubscribe subscription.List) error {
	return e.handleSubscription(ctx, conn, unsubscribeEvent, channelsToUnsubscribe, e.generateFuturesPayload)
}

// WebsocketHandleFuturesData handles futures websocket data
func (e *Exchange) WebsocketHandleFuturesData(ctx context.Context, conn websocket.Connection, respRaw []byte, a asset.Item) error {
	hdr, err := parseWSHeaderValue(respRaw)
	if err != nil {
		return err
	}

	if len(hdr.requestID) != 0 {
		return conn.RequireMatchWithData(string(hdr.requestID), respRaw)
	}

	if string(hdr.event) == subscribeEvent || string(hdr.event) == unsubscribeEvent {
		return conn.RequireMatchWithData(hdr.id, respRaw)
	}

	switch string(hdr.channel) {
	case futuresTickersChannel:
		return e.processFuturesTickersResult(ctx, hdr.result, hdr.envelopeTime(), a)
	case futuresTradesChannel:
		return e.processFuturesTradesResult(hdr.result, a)
	case futuresOrderbookChannel:
		return e.processFuturesOrderbookSnapshot(ctx, string(hdr.event), hdr.result, a, hdr.pushTime)
	case futuresOrderbookTickerChannel:
		var data WebsocketFuturesOrderbookTicker
		return e.processResponse(ctx, hdr.result, &data)
	case futuresOrderbookUpdateChannel:
		return e.processFuturesOrderbookUpdate(ctx, hdr.result, a, hdr.pushTime)
	case futuresOrderbookV2:
		return e.processOrderbookUpdateWithSnapshot(ctx, conn, hdr.result, hdr.pushTime, a)
	case futuresCandlesticksChannel:
		return e.processFuturesCandlesticksResult(ctx, hdr.result, a)
	case futuresOrdersChannel:
		processed, err := e.processFuturesOrdersResult(hdr.result, types.Time(hdr.envelopeTime()), a)
		if err != nil {
			return err
		}
		return e.Websocket.DataHandler.Send(ctx, processed)
	case futuresUserTradesChannel:
		return e.processFuturesUserTradesResult(hdr.result, a)
	case futuresLiquidatesChannel:
		return sendWebsocketResponse[[]*WebsocketFuturesLiquidationNotification](ctx, e, &hdr)
	case futuresAutoDeleveragesChannel:
		return sendWebsocketResponse[[]*WebsocketFuturesAutoDeleveragesNotification](ctx, e, &hdr)
	case futuresAutoPositionCloseChannel:
		return e.processPositionCloseResult(ctx, hdr.result, a)
	case futuresBalancesChannel:
		return e.processBalancePushData(ctx, hdr.result, a)
	case futuresReduceRiskLimitsChannel:
		return sendWebsocketResponse[[]*WebsocketFuturesReduceRiskLimitNotification](ctx, e, &hdr)
	case futuresPositionsChannel:
		return e.processFuturesPositionsResult(ctx, hdr.result, a)
	case futuresAutoOrdersChannel:
		return sendWebsocketResponse[[]*WebsocketFuturesAutoOrder](ctx, e, &hdr)
	case "futures.pong":
		return nil
	default:
		return e.Websocket.DataHandler.Send(ctx, websocket.UnhandledMessageWarning{
			Message: e.Name + websocket.UnhandledMessage + string(respRaw),
		})
	}
}

func sendWebsocketResponse[T any](ctx context.Context, e *Exchange, hdr *wsHeader) error {
	resp := &websocketResponse[T]{
		Time:    types.Time(hdr.envelopeTime()),
		Channel: string(hdr.channel),
		Event:   string(hdr.event),
	}
	if len(hdr.result) != 0 {
		if err := json.Unmarshal(hdr.result, &resp.Result); err != nil {
			return err
		}
	}
	return e.Websocket.DataHandler.Send(ctx, resp)
}

func (e *Exchange) generateFuturesPayload(ctx context.Context, event string, channelsToSubscribe subscription.List) ([]*WebsocketChannelRequest, error) {
	if len(channelsToSubscribe) == 0 {
		return nil, errNoChannelsSupplied
	}

	var creds *accounts.Credentials
	var err error
	if e.Websocket.CanUseAuthenticatedEndpoints() {
		creds, err = e.GetCredentials(ctx)
		if err != nil {
			e.Websocket.SetCanUseAuthenticatedEndpoints(false)
		}
	}

	outbound := make([]*WebsocketChannelRequest, len(channelsToSubscribe))
	for i := range channelsToSubscribe {
		if len(channelsToSubscribe[i].Pairs) != 1 {
			return nil, subscription.ErrNotSinglePair
		}
		var auth *WebsocketAuthInput
		timestamp := time.Now()
		params := []string{channelsToSubscribe[i].Pairs[0].String()}
		if omitContract, _ := channelsToSubscribe[i].Params[omitContractParam].(bool); omitContract {
			params = nil
		} else if contractOverride, ok := channelsToSubscribe[i].Params[contractPayloadOverrideParam].(string); ok {
			params[0] = contractOverride
		}
		if e.Websocket.CanUseAuthenticatedEndpoints() {
			switch channelsToSubscribe[i].Channel {
			case futuresOrdersChannel, futuresUserTradesChannel,
				futuresLiquidatesChannel, futuresAutoDeleveragesChannel,
				futuresAutoPositionCloseChannel, futuresBalancesChannel,
				futuresReduceRiskLimitsChannel, futuresPositionsChannel,
				futuresAutoOrdersChannel:
				userID, hasUserID := channelsToSubscribe[i].Params["user"].(string)
				if channelsToSubscribe[i].Channel == futuresAutoPositionCloseChannel && (!hasUserID || userID == "") {
					return nil, fmt.Errorf("%w: user ID for %s", common.ErrParameterRequired, futuresAutoPositionCloseChannel)
				}
				if requiresUserPlaceholder, _ := channelsToSubscribe[i].Params[requiresUserPlaceholderParam].(bool); requiresUserPlaceholder {
					params = append([]string{""}, params...)
				} else if hasUserID {
					params = append([]string{userID}, params...)
				}
				var sigTemp string
				sigTemp, err = e.generateWebsocketSignature(creds.Secret, event, channelsToSubscribe[i].Channel, unixSeconds(timestamp))
				if err != nil {
					return nil, err
				}
				auth = &WebsocketAuthInput{
					Method: "api_key",
					Key:    creds.Key,
					Sign:   sigTemp,
				}
			}
		}
		frequency, okay := channelsToSubscribe[i].Params["frequency"].(kline.Interval)
		if okay {
			var frequencyString string
			frequencyString, err = getIntervalString(frequency)
			if err != nil {
				return nil, err
			}
			params = append(params, frequencyString)
		}
		levelString, okay := channelsToSubscribe[i].Params["level"].(string)
		if okay {
			params = append(params, levelString)
		}
		limit, okay := channelsToSubscribe[i].Params["limit"].(int)
		if okay {
			params = append(params, strconv.Itoa(limit))
		}
		accuracy, okay := channelsToSubscribe[i].Params["accuracy"].(string)
		if okay {
			params = append(params, accuracy)
		}
		switch channelsToSubscribe[i].Channel {
		case futuresCandlesticksChannel:
			interval, okay := channelsToSubscribe[i].Params["interval"].(kline.Interval)
			if okay {
				var intervalString string
				intervalString, err = getIntervalString(interval)
				if err != nil {
					return nil, err
				}
				params = append([]string{intervalString}, params...)
			}
		case futuresOrderbookChannel:
			intervalString, okay := channelsToSubscribe[i].Params["interval"].(string)
			if okay {
				params = append(params, intervalString)
			}
		case futuresOrderbookV2:
			level, ok := channelsToSubscribe[i].Params["level"]
			if !ok {
				return nil, fmt.Errorf("%w: %q for %q", common.ErrParameterRequired, "level", futuresOrderbookV2)
			}
			uintLvl, ok := level.(uint64)
			if !ok {
				return nil, common.GetTypeAssertError("uint64", level, "level must be of type uint64")
			}
			if len(params) != 1 || params[0] == "" {
				return nil, fmt.Errorf("%w: currency pair for %q", common.ErrParameterRequired, futuresOrderbookV2)
			}
			params[0] = "ob." + params[0] + "." + strconv.FormatUint(uintLvl, 10)
		}
		outbound[i] = &WebsocketChannelRequest{
			ID:      e.MessageSequence(),
			Event:   event,
			Channel: channelsToSubscribe[i].Channel,
			Payload: params,
			Auth:    auth,
			Time:    unixSeconds(timestamp),
		}
	}
	return outbound, nil
}

// wsFutureTicker decodes only the fields processFuturesTickersResult reads, skipping unused numeric fields on the hot path
type wsFutureTicker struct {
	Contract          currency.Pair `json:"contract"`
	Last              types.Number  `json:"last"`
	MarkPrice         types.Number  `json:"mark_price"`
	IndexPrice        types.Number  `json:"index_price"`
	Volume24HourQuote types.Number  `json:"volume_24h_quote"`
	Volume24HourBase  types.Number  `json:"volume_24h_base"`
	Low24Hour         types.Number  `json:"low_24h"`
	High24Hour        types.Number  `json:"high_24h"`
}

func (e *Exchange) processFuturesTickers(ctx context.Context, data []byte, assetType asset.Item) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processFuturesTickersResult(ctx, resp.Result, resp.Time.Time(), assetType)
}

func (e *Exchange) processFuturesTickersResult(ctx context.Context, result []byte, pushTime time.Time, assetType asset.Item) error {
	var tickers []wsFutureTicker
	if len(result) != 0 {
		if err := json.Unmarshal(result, &tickers); err != nil {
			return err
		}
	}
	if len(tickers) == 0 {
		return nil
	}
	if len(tickers) == 1 {
		tick := ticker.Price{
			ExchangeName: e.Name,
			BaseVolume:   tickers[0].Volume24HourBase.Float64(),
			QuoteVolume:  tickers[0].Volume24HourQuote.Float64(),
			High:         tickers[0].High24Hour.Float64(),
			Low:          tickers[0].Low24Hour.Float64(),
			Last:         tickers[0].Last.Float64(),
			MarkPrice:    tickers[0].MarkPrice.Float64(),
			IndexPrice:   tickers[0].IndexPrice.Float64(),
			AssetType:    assetType,
			Pair:         tickers[0].Contract,
			LastUpdated:  pushTime,
		}
		if err := ticker.ProcessTicker(&tick); err != nil {
			return err
		}
		return e.Websocket.DataHandler.Send(ctx, []ticker.Price{tick})
	}
	tickerPriceDatas := make([]ticker.Price, len(tickers))
	for x := range tickers {
		tickerPriceDatas[x] = ticker.Price{
			ExchangeName: e.Name,
			BaseVolume:   tickers[x].Volume24HourBase.Float64(),
			QuoteVolume:  tickers[x].Volume24HourQuote.Float64(),
			High:         tickers[x].High24Hour.Float64(),
			Low:          tickers[x].Low24Hour.Float64(),
			Last:         tickers[x].Last.Float64(),
			MarkPrice:    tickers[x].MarkPrice.Float64(),
			IndexPrice:   tickers[x].IndexPrice.Float64(),
			AssetType:    assetType,
			Pair:         tickers[x].Contract,
			LastUpdated:  pushTime,
		}
	}
	processed, err := ticker.ProcessBatch(tickerPriceDatas)
	if len(processed) == 0 {
		return err
	}
	return common.AppendError(err, e.Websocket.DataHandler.Send(ctx, processed))
}

func (e *Exchange) processFuturesTrades(data []byte, assetType asset.Item) error {
	saveTradeData := e.IsSaveTradeDataEnabled()
	if !saveTradeData && !e.IsTradeFeedEnabled() {
		return nil
	}
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processFuturesTradesResult(resp.Result, assetType)
}

func (e *Exchange) processFuturesTradesResult(result []byte, assetType asset.Item) error {
	saveTradeData := e.IsSaveTradeDataEnabled()
	if !saveTradeData && !e.IsTradeFeedEnabled() {
		return nil
	}

	var items []WebsocketFuturesTrades
	if len(result) != 0 {
		if err := json.Unmarshal(result, &items); err != nil {
			return err
		}
	}

	trades := make([]trade.Data, len(items))
	for x := range items {
		side, amount := tradeSideAndAmount(items[x].Size.Float64())
		trades[x] = trade.Data{
			Timestamp:    items[x].CreateTime.Time(),
			CurrencyPair: items[x].Contract,
			AssetType:    assetType,
			Exchange:     e.Name,
			Price:        items[x].Price.Float64(),
			Amount:       amount,
			Side:         side,
			TID:          strconv.FormatUint(items[x].ID, 10),
		}
	}
	return e.Websocket.Trade.Update(saveTradeData, trades...)
}

func (e *Exchange) processFuturesCandlesticks(ctx context.Context, data []byte, assetType asset.Item) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processFuturesCandlesticksResult(ctx, resp.Result, assetType)
}

func (e *Exchange) processFuturesCandlesticksResult(ctx context.Context, result []byte, assetType asset.Item) error {
	var items []*FuturesCandlestickResponse
	if len(result) != 0 {
		if err := json.Unmarshal(result, &items); err != nil {
			return err
		}
	}
	klineDatas := make([]kline.Item, len(items))
	for x := range items {
		intervalStr, pairStr, ok := splitCandlestickSubscription(items[x].Name)
		if !ok {
			return fmt.Errorf("%w: futures candlestick websocket", common.ErrMalformedData)
		}
		interval, err := e.GetIntervalFromString(intervalStr)
		if err != nil {
			return err
		}
		currencyPair, err := currency.NewPairFromString(pairStr)
		if err != nil {
			return err
		}
		klineDatas[x] = kline.Item{
			Pair:     currencyPair,
			Asset:    assetType,
			Exchange: e.Name,
			Interval: interval,
			Candles: []kline.Candle{{
				Time:   items[x].Timestamp.Time(),
				Open:   items[x].OpenPrice.Float64(),
				Close:  items[x].ClosePrice.Float64(),
				High:   items[x].HighestPrice.Float64(),
				Low:    items[x].LowestPrice.Float64(),
				Volume: items[x].Volume.Float64(),
			}},
		}
	}
	return e.Websocket.DataHandler.Send(ctx, klineDatas)
}

type wsFuturesOrderbookUpdate struct {
	Timestamp      types.Time     `json:"t"`
	ContractName   currency.Pair  `json:"s"`
	FirstUpdatedID int64          `json:"U"`
	LastUpdatedID  int64          `json:"u"`
	Bids           wsObjectLevels `json:"b"`
	Asks           wsObjectLevels `json:"a"`
}

func (e *Exchange) processFuturesOrderbookUpdate(ctx context.Context, incoming []byte, a asset.Item, pushTime time.Time) error {
	var data wsFuturesOrderbookUpdate
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}

	return e.wsOBUpdateMgr.ProcessOrderbookUpdate(ctx, data.FirstUpdatedID, &orderbook.Update{
		UpdateID:   data.LastUpdatedID,
		UpdateTime: data.Timestamp.Time(),
		LastPushed: pushTime,
		Pair:       data.ContractName,
		Asset:      a,
		Asks:       orderbook.Levels(data.Asks),
		Bids:       orderbook.Levels(data.Bids),
		AllowEmpty: true,
	})
}

type wsFuturesOrderbookSnapshot struct {
	Timestamp   types.Time     `json:"t"`
	Contract    currency.Pair  `json:"contract"`
	OrderbookID uint64         `json:"id"`
	Asks        wsObjectLevels `json:"asks"`
	Bids        wsObjectLevels `json:"bids"`
}

func (e *Exchange) processFuturesOrderbookSnapshot(ctx context.Context, event string, incoming []byte, assetType asset.Item, lastPushed time.Time) error {
	if event == "all" {
		var data wsFuturesOrderbookSnapshot
		if err := json.Unmarshal(incoming, &data); err != nil {
			return err
		}
		return e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
			Asset:             assetType,
			Exchange:          e.Name,
			Pair:              data.Contract,
			LastUpdated:       data.Timestamp.Time(),
			LastPushed:        lastPushed,
			ValidateOrderbook: e.ValidateOrderbook,
			Asks:              orderbook.Levels(data.Asks),
			Bids:              orderbook.Levels(data.Bids),
		})
	}
	var data []*WebsocketFuturesOrderbookUpdateEvent
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	dataMap := map[string][2][]orderbook.Level{}
	for x := range data {
		ab := dataMap[data[x].CurrencyPair]
		if data[x].Amount > 0 {
			ab[1] = append(ab[1], orderbook.Level{
				Price:  data[x].Price.Float64(),
				Amount: data[x].Amount.Float64(),
			})
		} else {
			ab[0] = append(ab[0], orderbook.Level{
				Price:  data[x].Price.Float64(),
				Amount: -data[x].Amount.Float64(),
			})
		}
		dataMap[data[x].CurrencyPair] = ab
	}
	if len(dataMap) == 0 {
		return errors.New("missing orderbook ask and bid data")
	}
	for key, ab := range dataMap {
		currencyPair, err := currency.NewPairFromString(key)
		if err != nil {
			return err
		}
		if err := e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
			Asks:              ab[0],
			Bids:              ab[1],
			Asset:             assetType,
			Exchange:          e.Name,
			Pair:              currencyPair,
			LastUpdated:       lastPushed,
			LastPushed:        lastPushed,
			ValidateOrderbook: e.ValidateOrderbook,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e *Exchange) processFuturesOrdersPushData(data []byte, assetType asset.Item) ([]order.Detail, error) {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return e.processFuturesOrdersResult(resp.Result, resp.Time, assetType)
}

func (e *Exchange) processFuturesOrdersResult(result []byte, pushTime types.Time, assetType asset.Item) ([]order.Detail, error) {
	var orders []FuturesOrderResponse
	if len(result) != 0 {
		if err := json.Unmarshal(result, &orders); err != nil {
			return nil, err
		}
	}
	orderDetails := make([]order.Detail, len(orders))
	for x := range orders {
		var (
			status order.Status
			err    error
		)
		if orders[x].Status == statusFinished && orders[x].FinishAs != "" {
			status, err = orderStatusFromFinishAs(orders[x].FinishAs)
		} else {
			status, err = order.StringToOrderStatus(orders[x].Status)
		}
		if err != nil {
			return nil, err
		}
		side, amount, remaining := getSideAndAmountFromSize(orders[x].Size.Float64(), orders[x].RemainingAmount.Float64())
		tif := order.GoodTillCancel // Gate documents tif as optional and defaults it to gtc.
		if orders[x].TimeInForce != "" {
			if tif, err = timeInForceFromString(orders[x].TimeInForce); err != nil {
				return nil, err
			}
		}

		// A push without an update or finish time is dated by the push, as the order's creation time would move a
		// stored order's last update back
		orderDetails[x] = order.Detail{
			Amount:               amount,
			ContractAmount:       amount,
			Exchange:             e.Name,
			OrderID:              strconv.FormatUint(orders[x].ID, 10),
			ClientOrderID:        getClientOrderIDFromText(orders[x].Text),
			Status:               status,
			Pair:                 orders[x].Contract,
			LastUpdated:          orderLastUpdated(orders[x].UpdateTime, orders[x].FinishTime, pushTime),
			Date:                 orders[x].CreateTime.Time(),
			ExecutedAmount:       amount - remaining,
			RemainingAmount:      remaining,
			Price:                orders[x].Price.Float64(),
			AverageExecutedPrice: orders[x].FillPrice.Float64(),
			AssetType:            assetType,
			AccountID:            orders[x].User.String(),
			CloseTime:            orders[x].FinishTime.Time(),
			Side:                 side,
			Type:                 getTypeFromTimeInForce(orders[x].TimeInForce, orders[x].Price.Float64()),
			TimeInForce:          tif,
			ReduceOnly:           orders[x].IsReduceOnly,
		}
	}
	return orderDetails, nil
}

func (e *Exchange) processFuturesUserTrades(data []byte, assetType asset.Item) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processFuturesUserTradesResult(resp.Result, assetType)
}

func (e *Exchange) processFuturesUserTradesResult(result []byte, assetType asset.Item) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var trades []WebsocketFuturesUserTrade
	if len(result) != 0 {
		if err := json.Unmarshal(result, &trades); err != nil {
			return err
		}
	}
	fills := make([]fill.Data, len(trades))
	for x := range trades {
		side, amount, _ := getSideAndAmountFromSize(trades[x].Size.Float64(), 0)
		fills[x] = fill.Data{
			Timestamp:    trades[x].CreateTime.Time(),
			Exchange:     e.Name,
			CurrencyPair: trades[x].Contract,
			Side:         side,
			OrderID:      trades[x].OrderID,
			TradeID:      trades[x].ID,
			Price:        trades[x].Price.Float64(),
			Amount:       amount,
			AssetType:    assetType,
		}
	}
	return e.Websocket.Fills.Update(fills...)
}

type wsPositionClose struct {
	Contract      string       `json:"contract"`
	ProfitAndLoss types.Number `json:"pnl,omitempty"`
	Side          string       `json:"side"`
	Text          string       `json:"text"`
	Time          types.Time   `json:"time_ms"`
}

// processPositionCloseData emits zero-size canonical futures positions
func (e *Exchange) processPositionCloseData(ctx context.Context, data []byte, a asset.Item) error {
	var resp websocketResponse[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processPositionCloseResult(ctx, resp.Result, a)
}

func (e *Exchange) processPositionCloseResult(ctx context.Context, result []byte, a asset.Item) error {
	var closes []wsPositionClose
	if len(result) != 0 {
		if err := json.Unmarshal(result, &closes); err != nil {
			return err
		}
	}
	positions := make([]futures.Position, len(closes))
	for i := range closes {
		pair, err := e.MatchSymbolWithAvailablePairs(closes[i].Contract, a, true)
		if err != nil {
			return err
		}
		direction, err := order.StringToOrderSide(closes[i].Side)
		if err != nil {
			return err
		}
		collateralCurrency, err := getSettlementCurrency(pair, a)
		if err != nil {
			return err
		}
		riskStatus := order.UnknownStatus
		switch {
		case closes[i].Text == "auto_deleveraging":
			riskStatus = order.AutoDeleverage
		case closes[i].Text == "liquidation",
			closes[i].Text == "pm_liquidate",
			closes[i].Text == "comb_margin_liquidate",
			closes[i].Text == "scm_liquidate",
			closes[i].Text == "insurance",
			strings.HasPrefix(closes[i].Text, "liq-"),
			strings.HasPrefix(closes[i].Text, "hedge-liq-"):
			riskStatus = order.Liquidated
		}
		positions[i] = futures.Position{
			Exchange:           e.Name,
			Asset:              a,
			Pair:               pair,
			Underlying:         pair.Base,
			CollateralCurrency: collateralCurrency,
			Status:             order.Closed,
			RiskStatus:         riskStatus,
			RealisedPNL:        closes[i].ProfitAndLoss.Decimal(),
			OpeningDirection:   direction,
			LatestDirection:    direction,
			LastUpdated:        closes[i].Time.Time(),
			CloseDate:          closes[i].Time.Time(),
		}
	}
	return e.Websocket.DataHandler.Send(ctx, positions)
}

func (e *Exchange) processBalancePushData(ctx context.Context, data []byte, assetType asset.Item) error {
	var resp []*WebsocketBalance
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	// Gate's websocket user value identifies the same primary account that REST stores with an empty ID.
	// Using it as a subaccount ID retains both snapshots and causes portfolio balances to be double counted.
	subAcct := accounts.NewSubAccount(assetType, "")
	for _, bal := range resp {
		c := bal.Currency
		if c.IsEmpty() {
			var err error
			c, err = getSettlementCurrency(currency.EMPTYPAIR, assetType)
			if err != nil {
				return err
			}
		}
		balance, err := e.Accounts.UpdateBalance(ctx, "", assetType, c, func(balance *accounts.Balance) {
			balance.Total = bal.Balance.Float64()
			balance.Free = max(balance.Total-balance.Hold, 0)
			balance.AvailableWithoutBorrow = balance.Free
		})
		if err != nil {
			return err
		}
		subAcct.Balances.Set(c, balance)
	}
	return e.Websocket.DataHandler.Send(ctx, accounts.SubAccounts{subAcct})
}

// processFuturesPositionsNotification emits canonical positions with Gate's
// signed contract size represented as absolute size plus direction.
func (e *Exchange) processFuturesPositionsNotification(ctx context.Context, data []byte, a asset.Item) error {
	var resp websocketResponse[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processFuturesPositionsResult(ctx, resp.Result, a)
}

func (e *Exchange) processFuturesPositionsResult(ctx context.Context, result []byte, a asset.Item) error {
	var items []WebsocketFuturesPosition
	if len(result) != 0 {
		if err := json.Unmarshal(result, &items); err != nil {
			return err
		}
	}
	positions := make([]futures.Position, len(items))
	for i := range items {
		pair, err := e.MatchSymbolWithAvailablePairs(items[i].Contract, a, true)
		if err != nil {
			return err
		}
		size := items[i].Size.Decimal()
		direction := order.UnknownSide
		switch {
		case size.IsNegative():
			direction = order.Short
			size = size.Abs()
		case size.IsPositive():
			direction = order.Long
		case items[i].Mode == "dual_long":
			direction = order.Long
		case items[i].Mode == "dual_short":
			direction = order.Short
		}
		collateralCurrency, err := getSettlementCurrency(pair, a)
		if err != nil {
			return err
		}
		leverage := items[i].Leverage.Decimal()
		switch {
		case items[i].PositionMarginMode != "":
			leverage = items[i].PositionLeverage.Decimal()
		case leverage.IsZero():
			// Gate reports classic cross margin as leverage zero and carries its multiplier separately.
			leverage = items[i].CrossLeverageLimit.Decimal()
		}
		status := order.Closed
		if !size.IsZero() {
			status = order.Open
		}
		var closeDate time.Time
		if size.IsZero() {
			closeDate = items[i].Time.Time()
		}
		positions[i] = futures.Position{
			Exchange:                  e.Name,
			Asset:                     a,
			Pair:                      pair,
			Underlying:                pair.Base,
			CollateralCurrency:        collateralCurrency,
			Status:                    status,
			Leverage:                  leverage,
			PositionMargin:            items[i].Margin.Decimal(),
			MaintenanceMarginFraction: items[i].MaintenanceRate.Decimal(),
			EstimatedLiquidationPrice: items[i].LiquidationPrice.Decimal(),
			UpdateID:                  items[i].UpdateID,
			RealisedPNL:               items[i].RealisedPNL.Decimal(),
			OpeningPrice:              items[i].EntryPrice.Decimal(),
			OpeningDirection:          direction,
			LatestSize:                size,
			LatestDirection:           direction,
			LastUpdated:               items[i].Time.Time(),
			CloseDate:                 closeDate,
		}
	}
	return e.Websocket.DataHandler.Send(ctx, positions)
}

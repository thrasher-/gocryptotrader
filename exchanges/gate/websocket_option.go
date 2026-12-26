package gate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	gws "github.com/gorilla/websocket"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fill"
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
	optionsWebsocketURL        = "wss://op-ws.gateio.live/v4/ws"
	optionsWebsocketTestnetURL = "wss://ws-testnet.gate.com/v4/ws/options"

	// channels
	optionsPingChannel                   = "options.ping"
	optionsContractTickersChannel        = "options.contract_tickers"
	optionsUnderlyingTickersChannel      = "options.ul_tickers"
	optionsTradesChannel                 = "options.trades"
	optionsUnderlyingTradesChannel       = "options.ul_trades"
	optionsUnderlyingPriceChannel        = "options.ul_price"
	optionsMarkPriceChannel              = "options.mark_prices"
	optionsSettlementChannel             = "options.settlements"
	optionsContractsChannel              = "options.contracts"
	optionsContractCandlesticksChannel   = "options.contract_candlesticks"
	optionsUnderlyingCandlesticksChannel = "options.ul_candlesticks"
	optionsOrderbookChannel              = "options.order_book"
	optionsOrderbookTickerChannel        = "options.book_ticker"
	optionsOrderbookUpdateChannel        = "options.order_book_update"
	optionsOrdersChannel                 = "options.orders"
	optionsUserTradesChannel             = "options.usertrades"
	optionsLiquidatesChannel             = "options.liquidates"
	optionsUserSettlementChannel         = "options.user_settlements"
	optionsPositionCloseChannel          = "options.position_closes"
	optionsBalancesChannel               = "options.balances"
	optionsPositionsChannel              = "options.positions"

	optionOrderbookUpdateLimit uint64 = 50
)

var defaultOptionsSubscriptions = []string{
	optionsContractTickersChannel,
	optionsUnderlyingTickersChannel,
	optionsTradesChannel,
	optionsUnderlyingTradesChannel,
	optionsContractCandlesticksChannel,
	optionsUnderlyingCandlesticksChannel,
	optionsOrderbookUpdateChannel,
}

// WebsocketOptionsConnect initiates a websocket connection to options websocket endpoints.
func (e *Exchange) WebsocketOptionsConnect(ctx context.Context, conn websocket.Connection) error {
	if err := e.CurrencyPairs.IsAssetEnabled(asset.Options); err != nil {
		return err
	}
	if err := conn.Dial(ctx, &gws.Dialer{}, nil, nil); err != nil {
		return err
	}
	pingHandler, err := getWSPingHandler(optionsPingChannel)
	if err != nil {
		return err
	}
	conn.SetupPingHandler(websocketRateLimitNotNeededEPL, pingHandler)
	return nil
}

func (e *Exchange) prepareWebsocketUserIDs(ctx context.Context) {
	e.prepareFuturesUserIDs(ctx)
	e.prepareOptionsUserID(ctx)
}

func (e *Exchange) setOptionsUserID(credentialKey string, userID uint64) {
	e.optionsUserIDMu.Lock()
	defer e.optionsUserIDMu.Unlock()
	if e.optionsUserIDs == nil {
		e.optionsUserIDs = make(map[string]uint64)
	}
	e.optionsUserIDs[credentialKey] = userID
}

func (e *Exchange) getOptionsUserID(credentialKey string) uint64 {
	e.optionsUserIDMu.RLock()
	defer e.optionsUserIDMu.RUnlock()
	return e.optionsUserIDs[credentialKey]
}

// prepareOptionsUserID warms the credential-scoped options account user ID cache outside the websocket manager lock.
func (e *Exchange) prepareOptionsUserID(ctx context.Context) {
	if !e.Websocket.IsEnabled() || !e.Websocket.CanUseAuthenticatedEndpoints() {
		return
	}
	pairs, err := e.GetEnabledPairs(asset.Options)
	if err != nil || len(pairs) == 0 {
		return
	}
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		e.Websocket.SetCanUseAuthenticatedEndpoints(false)
		return
	}
	if e.getOptionsUserID(creds.Key) != 0 {
		return
	}
	response, err := e.GetOptionAccount(ctx)
	if err != nil {
		log.Errorf(log.ExchangeSys, "%s: error preparing options account user ID: %v", e.Name, err)
		return
	}
	if response != nil && response.UserID != 0 {
		e.setOptionsUserID(creds.Key, response.UserID)
	}
}

// GenerateOptionsDefaultSubscriptions generates list of channel subscriptions for options asset type.
// TODO: Update to use the new subscription template system
func (e *Exchange) GenerateOptionsDefaultSubscriptions(ctx context.Context) (subscription.List, error) {
	channelsToSubscribe := defaultOptionsSubscriptions
	pairs, err := e.GetEnabledPairs(asset.Options)
	if err != nil {
		if errors.Is(err, asset.ErrNotEnabled) {
			return nil, nil // no enabled pairs, subscriptions require an associated pair.
		}
		return nil, err
	}
	var userID uint64
	if e.Websocket.CanUseAuthenticatedEndpoints() {
		creds, err := e.GetCredentials(ctx)
		if err != nil {
			e.Websocket.SetCanUseAuthenticatedEndpoints(false)
			goto buildSubscriptions
		}
		userID = e.getOptionsUserID(creds.Key)
		if userID == 0 {
			response, err := e.GetOptionAccount(ctx)
			if err != nil {
				return nil, err
			}
			userID = response.UserID
			if userID != 0 {
				e.setOptionsUserID(creds.Key, userID)
			}
		}
		channelsToSubscribe = append(
			channelsToSubscribe,
			optionsUserTradesChannel,
			optionsBalancesChannel,
		)
	}

buildSubscriptions:

	var subscriptions subscription.List
	for i := range channelsToSubscribe {
		for j := range pairs {
			var params map[string]any
			switch channelsToSubscribe[i] {
			case optionsOrderbookChannel:
				params = map[string]any{"accuracy": "0", "level": "20"}
			case optionsContractCandlesticksChannel, optionsUnderlyingCandlesticksChannel:
				params = map[string]any{intervalParamKey: kline.FiveMin}
			case optionsOrderbookUpdateChannel:
				params = map[string]any{
					intervalParamKey: kline.HundredMilliseconds,
					"level":          strconv.FormatUint(optionOrderbookUpdateLimit, 10),
				}
			case optionsOrdersChannel,
				optionsUserTradesChannel,
				optionsLiquidatesChannel,
				optionsUserSettlementChannel,
				optionsPositionCloseChannel,
				optionsBalancesChannel,
				optionsPositionsChannel:
				if userID == 0 {
					continue
				}
				params = map[string]any{"user_id": userID}
			}
			fPair, err := e.FormatExchangeCurrency(pairs[j], asset.Options)
			if err != nil {
				return nil, err
			}
			subscriptions = append(subscriptions, &subscription.Subscription{
				Channel: channelsToSubscribe[i],
				Pairs:   currency.Pairs{fPair.Upper()},
				Params:  params,
				Asset:   asset.Options,
			})
		}
	}
	return subscriptions, nil
}

func (e *Exchange) generateOptionsPayload(ctx context.Context, event string, channelsToSubscribe subscription.List) ([]*WebsocketChannelRequest, error) {
	if len(channelsToSubscribe) == 0 {
		return nil, errNoChannelsSupplied
	}
	var (
		err            error
		intervalString string
		creds          *accounts.Credentials
	)
	payloads := make([]*WebsocketChannelRequest, len(channelsToSubscribe))
	for i := range channelsToSubscribe {
		if len(channelsToSubscribe[i].Pairs) != 1 {
			return nil, subscription.ErrNotSinglePair
		}
		var auth *WebsocketAuthInput
		timestamp := time.Now()
		var params []string
		switch channelsToSubscribe[i].Channel {
		case optionsUnderlyingTickersChannel,
			optionsUnderlyingTradesChannel,
			optionsUnderlyingPriceChannel,
			optionsUnderlyingCandlesticksChannel:
			var uly currency.Pair
			uly, err = e.GetUnderlyingFromCurrencyPair(channelsToSubscribe[i].Pairs[0])
			if err != nil {
				return nil, err
			}
			params = append(params, uly.String())
		case optionsBalancesChannel:
			// options.balance channel does not require underlying or contract
		default:
			channelsToSubscribe[i].Pairs[0].Delimiter = currency.UnderscoreDelimiter
			params = append(params, channelsToSubscribe[i].Pairs[0].String())
		}
		switch channelsToSubscribe[i].Channel {
		case optionsOrderbookChannel:
			accuracy, ok := channelsToSubscribe[i].Params["accuracy"].(string)
			if !ok {
				return nil, fmt.Errorf("%w, invalid options orderbook accuracy", orderbook.ErrOrderbookInvalid)
			}
			level, ok := channelsToSubscribe[i].Params["level"].(string)
			if !ok {
				return nil, fmt.Errorf("%w, invalid options orderbook level", orderbook.ErrOrderbookInvalid)
			}
			params = append(
				params,
				level,
				accuracy,
			)
		case optionsUserTradesChannel,
			optionsBalancesChannel,
			optionsOrdersChannel,
			optionsLiquidatesChannel,
			optionsUserSettlementChannel,
			optionsPositionCloseChannel,
			optionsPositionsChannel:
			userID, ok := channelsToSubscribe[i].Params["user_id"].(uint64)
			if !ok {
				return nil, fmt.Errorf("%w for channel %s", errUserIDRequired, channelsToSubscribe[i].Channel)
			}
			params = append([]string{strconv.FormatUint(userID, 10)}, params...)
			if creds == nil {
				creds, err = e.GetCredentials(ctx)
				if err != nil {
					return nil, err
				}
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
		case optionsOrderbookUpdateChannel:
			interval, ok := channelsToSubscribe[i].Params["interval"].(kline.Interval)
			if !ok {
				return nil, fmt.Errorf("%w, missing options orderbook interval", orderbook.ErrOrderbookInvalid)
			}
			intervalString, err = getIntervalString(interval)
			if err != nil {
				return nil, err
			}
			params = append(params,
				intervalString)
			if value, ok := channelsToSubscribe[i].Params["level"].(int); ok {
				params = append(params, strconv.Itoa(value))
			}
		case optionsContractCandlesticksChannel,
			optionsUnderlyingCandlesticksChannel:
			interval, ok := channelsToSubscribe[i].Params["interval"].(kline.Interval)
			if !ok {
				return nil, errors.New("missing options underlying candlesticks interval")
			}
			intervalString, err = getIntervalString(interval)
			if err != nil {
				return nil, err
			}
			params = append(
				[]string{intervalString},
				params...,
			)
		}
		payloads[i] = &WebsocketChannelRequest{
			ID:      e.MessageSequence(),
			Event:   event,
			Channel: channelsToSubscribe[i].Channel,
			Payload: params,
			Auth:    auth,
			Time:    unixSeconds(timestamp),
		}
	}
	return payloads, nil
}

// OptionsSubscribe sends a websocket message to stop receiving data for asset type options
func (e *Exchange) OptionsSubscribe(ctx context.Context, conn websocket.Connection, channelsToUnsubscribe subscription.List) error {
	return e.handleSubscription(ctx, conn, subscribeEvent, channelsToUnsubscribe, e.generateOptionsPayload)
}

// OptionsUnsubscribe sends a websocket message to stop receiving data for asset type options
func (e *Exchange) OptionsUnsubscribe(ctx context.Context, conn websocket.Connection, channelsToUnsubscribe subscription.List) error {
	return e.handleSubscription(ctx, conn, unsubscribeEvent, channelsToUnsubscribe, e.generateOptionsPayload)
}

// WebsocketHandleOptionsData handles options websocket data
func (e *Exchange) WebsocketHandleOptionsData(ctx context.Context, conn websocket.Connection, respRaw []byte) error {
	hdr, err := parseWSHeaderValue(respRaw)
	if err != nil {
		return err
	}

	if string(hdr.event) == subscribeEvent || string(hdr.event) == unsubscribeEvent {
		return conn.RequireMatchWithData(hdr.id, respRaw)
	}

	switch string(hdr.channel) {
	case optionsContractTickersChannel:
		return e.processOptionsContractTickers(ctx, hdr.result)
	case optionsUnderlyingTickersChannel:
		var data WebsocketOptionUnderlyingTicker
		return e.processResponse(ctx, hdr.result, &data)
	case optionsTradesChannel,
		optionsUnderlyingTradesChannel:
		return e.processOptionsTradesResult(hdr.result)
	case optionsUnderlyingPriceChannel:
		var data WebsocketOptionsUnderlyingPrice
		return e.processResponse(ctx, hdr.result, &data)
	case optionsMarkPriceChannel:
		var data WebsocketOptionsMarkPrice
		return e.processResponse(ctx, hdr.result, &data)
	case optionsSettlementChannel:
		var data WebsocketOptionsSettlement
		return e.processResponse(ctx, hdr.result, &data)
	case optionsContractsChannel:
		var data WebsocketOptionsContract
		return e.processResponse(ctx, hdr.result, &data)
	case optionsContractCandlesticksChannel,
		optionsUnderlyingCandlesticksChannel:
		return e.processOptionsCandlestickResult(ctx, hdr.result)
	case optionsOrderbookChannel:
		return e.processOptionsOrderbookSnapshotPushData(ctx, string(hdr.event), hdr.result, hdr.pushTime)
	case optionsOrderbookTickerChannel:
		var data WebsocketOptionsOrderbookTicker
		return e.processResponse(ctx, hdr.result, &data)
	case optionsOrderbookUpdateChannel:
		return e.processOptionsOrderbookUpdate(ctx, hdr.result, asset.Options, hdr.pushTime)
	case optionsOrdersChannel:
		return e.processOptionsOrderResult(ctx, hdr.result)
	case optionsUserTradesChannel:
		return e.processOptionsUserTradesResult(hdr.result)
	case optionsLiquidatesChannel:
		return sendWebsocketResponse[[]*WebsocketOptionsLiquidates](ctx, e, &hdr)
	case optionsUserSettlementChannel:
		return sendWebsocketResponse[[]*WebsocketOptionsUserSettlement](ctx, e, &hdr)
	case optionsPositionCloseChannel:
		return sendWebsocketResponse[[]*WebsocketPositionClose](ctx, e, &hdr)
	case optionsBalancesChannel:
		return e.processBalancePushData(ctx, hdr.result, asset.Options)
	case optionsPositionsChannel:
		return sendWebsocketResponse[[]*WebsocketOptionsPosition](ctx, e, &hdr)
	case "options.pong":
		return nil
	default:
		return e.Websocket.DataHandler.Send(ctx, websocket.UnhandledMessageWarning{
			Message: e.Name + websocket.UnhandledMessage + string(respRaw),
		})
	}
}

func (e *Exchange) processOptionsContractTickers(ctx context.Context, incoming []byte) error {
	var data OptionsTickerResponse
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	tick := &ticker.Price{
		Pair:         data.Name,
		Last:         data.LastPrice.Float64(),
		MarkPrice:    data.MarkPrice.Float64(),
		IndexPrice:   data.IndexPrice.Float64(),
		Bid:          data.Bid1Price.Float64(),
		Ask:          data.Ask1Price.Float64(),
		AskSize:      data.Ask1Size.Float64(),
		BidSize:      data.Bid1Size.Float64(),
		ExchangeName: e.Name,
		AssetType:    asset.Options,
	}
	if err := ticker.ProcessTicker(tick); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, tick)
}

func (e *Exchange) processOptionsTradesPushData(data []byte) error {
	saveTradeData := e.IsSaveTradeDataEnabled()
	if !saveTradeData && !e.IsTradeFeedEnabled() {
		return nil
	}
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processOptionsTradesResult(resp.Result)
}

func (e *Exchange) processOptionsTradesResult(result []byte) error {
	saveTradeData := e.IsSaveTradeDataEnabled()
	if !saveTradeData && !e.IsTradeFeedEnabled() {
		return nil
	}
	var items []WebsocketOptionsTrades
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
			AssetType:    asset.Options,
			Exchange:     e.Name,
			Price:        items[x].Price.Float64(),
			Amount:       amount,
			Side:         side,
			TID:          strconv.FormatUint(items[x].ID, 10),
		}
	}
	return e.Websocket.Trade.Update(saveTradeData, trades...)
}

func (e *Exchange) processResponse(ctx context.Context, incoming []byte, data any) error {
	if err := json.Unmarshal(incoming, data); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, data)
}

func (e *Exchange) processOptionsCandlestickPushData(ctx context.Context, data []byte) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processOptionsCandlestickResult(ctx, resp.Result)
}

func (e *Exchange) processOptionsCandlestickResult(ctx context.Context, result []byte) error {
	var items []WebsocketOptionsContractCandlestick
	if len(result) != 0 {
		if err := json.Unmarshal(result, &items); err != nil {
			return err
		}
	}
	klineDatas := make([]kline.Item, len(items))
	for x := range items {
		intervalStr, pairStr, ok := splitCandlestickSubscription(items[x].NameOfSubscription)
		if !ok {
			return errors.New("malformed options candlestick websocket push data")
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
			Asset:    asset.Options,
			Exchange: e.Name,
			Interval: interval,
			Candles: []kline.Candle{{
				Time:   items[x].Timestamp.Time(),
				Open:   items[x].OpenPrice.Float64(),
				Close:  items[x].ClosePrice.Float64(),
				High:   items[x].HighestPrice.Float64(),
				Low:    items[x].LowestPrice.Float64(),
				Volume: items[x].Amount.Float64(),
			}},
		}
	}
	return e.Websocket.DataHandler.Send(ctx, klineDatas)
}

func (e *Exchange) processOptionsOrderbookUpdate(ctx context.Context, incoming []byte, a asset.Item, pushTime time.Time) error {
	var data wsFuturesOrderbookUpdate
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	return e.wsOBUpdateMgr.ProcessOrderbookUpdate(ctx, data.FirstUpdatedID, &orderbook.Update{
		Asset:      a,
		UpdateID:   data.LastUpdatedID,
		UpdateTime: data.Timestamp.Time(),
		LastPushed: pushTime,
		Pair:       data.ContractName,
		Asks:       orderbook.Levels(data.Asks),
		Bids:       orderbook.Levels(data.Bids),
		AllowEmpty: true,
	})
}

type wsOptionsOrderbookSnapshot struct {
	ID        uint64         `json:"id"`
	Timestamp types.Time     `json:"t"`
	Contract  currency.Pair  `json:"contract"`
	Asks      wsObjectLevels `json:"asks"`
	Bids      wsObjectLevels `json:"bids"`
}

func (e *Exchange) processOptionsOrderbookSnapshotPushData(ctx context.Context, event string, incoming []byte, lastPushed time.Time) error {
	if event == "all" {
		var data wsOptionsOrderbookSnapshot
		if err := json.Unmarshal(incoming, &data); err != nil {
			return err
		}
		return e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
			Asset:             asset.Options,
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
				Price: data[x].Price.Float64(), Amount: data[x].Amount.Float64(),
			})
		} else {
			ab[0] = append(ab[0], orderbook.Level{
				Price: data[x].Price.Float64(), Amount: -data[x].Amount.Float64(),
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
			Asset:             asset.Options,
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

func (e *Exchange) processOptionsOrderPushData(ctx context.Context, data []byte) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processOptionsOrderResult(ctx, resp.Result)
}

func (e *Exchange) processOptionsOrderResult(ctx context.Context, result []byte) error {
	var orders []WebsocketOptionsOrder
	if len(result) != 0 {
		if err := json.Unmarshal(result, &orders); err != nil {
			return err
		}
	}
	orderDetails := make([]order.Detail, len(orders))
	for x := range orders {
		// A finished order says how it finished in finish_as
		status := order.Cancelled
		var err error
		switch {
		case orders[x].Status != statusFinished:
			status, err = order.StringToOrderStatus(orders[x].Status)
		case orders[x].FinishAs != "":
			status, err = orderStatusFromFinishAs(orders[x].FinishAs)
		}
		if err != nil {
			return err
		}
		tif := order.GoodTillCancel // Gate documents tif as optional and defaults it to gtc.
		if orders[x].TimeInForce != "" {
			if tif, err = timeInForceFromString(orders[x].TimeInForce); err != nil {
				return err
			}
		}
		side, amount, remaining := getSideAndAmountFromSize(orders[x].Size.Float64(), orders[x].RemainingAmount.Float64())
		// The remaining amount is left out, as the order store ignores a zero and a filled order would keep the
		// remainder of its last partial fill
		orderDetails[x] = order.Detail{
			Amount:               amount,
			Exchange:             e.Name,
			OrderID:              strconv.FormatUint(orders[x].ID, 10),
			ClientOrderID:        getClientOrderIDFromText(orders[x].Text),
			Side:                 side,
			Type:                 getTypeFromTimeInForce(orders[x].TimeInForce, orders[x].Price.Float64()),
			TimeInForce:          tif,
			ReduceOnly:           orders[x].IsReduceOnly,
			Status:               status,
			Pair:                 orders[x].Contract,
			Date:                 orders[x].CreateTime.Time(),
			LastUpdated:          orders[x].MessageTime.Time(),
			ExecutedAmount:       amount - remaining,
			Price:                orders[x].Price.Float64(),
			AverageExecutedPrice: orders[x].FillPrice.Float64(),
			AssetType:            asset.Options,
			AccountID:            orders[x].User,
		}
	}
	return e.Websocket.DataHandler.Send(ctx, orderDetails)
}

func (e *Exchange) processOptionsUserTradesPushData(data []byte) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processOptionsUserTradesResult(resp.Result)
}

func (e *Exchange) processOptionsUserTradesResult(result []byte) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var trades []WebsocketOptionsUserTrade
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
			AssetType:    asset.Options,
		}
	}
	return e.Websocket.Fills.Update(fills...)
}

package gate

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/buger/jsonparser"
	gws "github.com/gorilla/websocket"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fill"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
	"github.com/thrasher-corp/gocryptotrader/types"
)

const (
	gateWebsocketEndpoint   = "wss://api.gateio.ws/ws/v4/"
	testnetSpotWebsocketURL = "wss://ws-testnet.gate.com/v4/ws/spot"

	spotPingChannel            = "spot.ping"
	spotPongChannel            = "spot.pong"
	spotTickerChannel          = "spot.tickers"
	spotTradesChannel          = "spot.trades"
	spotCandlesticksChannel    = "spot.candlesticks"
	spotOrderbookTickerChannel = "spot.book_ticker"       // Best bid or ask price
	spotOrderbookUpdateChannel = "spot.order_book_update" // Changed order book levels
	spotOrderbookChannel       = "spot.order_book"        // Limited-Level Full Order Book Snapshot
	spotOrderbookV2            = "spot.obu"
	spotOrdersChannel          = "spot.orders"
	spotUserTradesChannel      = "spot.usertrades"
	spotBalancesChannel        = "spot.balances"
	marginBalancesChannel      = "spot.margin_balances"
	spotFundingBalanceChannel  = "spot.funding_balances"
	crossMarginBalanceChannel  = "spot.cross_balances"
	crossMarginLoanChannel     = "spot.cross_loan"

	subscribeEvent   = "subscribe"
	unsubscribeEvent = "unsubscribe"
	finishEvent      = "finish" // The last spot.orders push of an order, sent when it fills or is cancelled
)

var defaultSubscriptions = subscription.List{
	{Enabled: true, Channel: subscription.TickerChannel, Asset: asset.Spot},
	{Enabled: true, Channel: subscription.CandlesChannel, Asset: asset.Spot, Interval: kline.FiveMin},
	{Enabled: false, Channel: subscription.OrderbookChannel, Asset: asset.Spot, Interval: kline.HundredMilliseconds},
	{Enabled: false, Channel: spotOrderbookTickerChannel, Asset: asset.Spot, Interval: kline.TenMilliseconds, Levels: 1},
	{Enabled: false, Channel: spotOrderbookChannel, Asset: asset.Spot, Interval: kline.HundredMilliseconds, Levels: 100},
	{Enabled: true, Channel: spotOrderbookV2, Asset: asset.Spot, Levels: 50},
	{Enabled: true, Channel: spotBalancesChannel, Asset: asset.Spot, Authenticated: true},
	{Enabled: true, Channel: crossMarginBalanceChannel, Asset: asset.CrossMargin, Authenticated: true},
	{Enabled: true, Channel: marginBalancesChannel, Asset: asset.Margin, Authenticated: true},
	{Enabled: false, Channel: subscription.AllTradesChannel, Asset: asset.Spot},
}

var subscriptionNames = map[string]string{
	subscription.TickerChannel:    spotTickerChannel,
	subscription.OrderbookChannel: spotOrderbookUpdateChannel,
	subscription.CandlesChannel:   spotCandlesticksChannel,
	subscription.AllTradesChannel: spotTradesChannel,
}

var (
	standardMarginAssetTypes = []asset.Item{asset.Spot, asset.Margin, asset.CrossMargin}
	validPingChannels        = []string{optionsPingChannel, futuresPingChannel, spotPingChannel}
)

var errInvalidPingChannel = errors.New("invalid ping channel")

// WebsocketConnectSpot initiates a websocket connection
func (e *Exchange) WebsocketConnectSpot(ctx context.Context, conn websocket.Connection) error {
	if err := e.CurrencyPairs.IsAssetEnabled(asset.Spot); err != nil {
		return err
	}
	if err := conn.Dial(ctx, &gws.Dialer{}, nil, nil); err != nil {
		return err
	}
	pingHandler, err := getWSPingHandler(spotPingChannel)
	if err != nil {
		return err
	}
	conn.SetupPingHandler(websocketRateLimitNotNeededEPL, pingHandler)
	return nil
}

// websocketLogin authenticates the websocket connection
func (e *Exchange) websocketLogin(ctx context.Context, conn websocket.Connection, channel string) error {
	if conn == nil {
		return fmt.Errorf("%w: %T", common.ErrNilPointer, conn)
	}

	if channel == "" {
		return errChannelEmpty
	}

	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return err
	}

	tn := unixSeconds(time.Now())
	msg := "api\n" + channel + "\n" + "\n" + strconv.FormatUint(tn, 10)
	mac := hmac.New(sha512.New, []byte(creds.Secret))
	if _, err = mac.Write([]byte(msg)); err != nil {
		return err
	}
	signature := hex.EncodeToString(mac.Sum(nil))

	payload := WebsocketPayload{
		RequestID: e.MessageID(),
		APIKey:    creds.Key,
		Signature: signature,
		Timestamp: strconv.FormatUint(tn, 10),
	}

	resp, err := conn.SendMessageReturnResponse(ctx, websocketRateLimitNotNeededEPL, payload.RequestID, &WebsocketRequest{Time: tn, Channel: channel, Event: "api", Payload: payload})
	if err != nil {
		return err
	}

	_, err = parseWebsocketAPIResponse(resp)
	return err
}

// parseWebsocketAPIResponse decodes a WebSocket API reply, returning the error a failed one carries under data's errs
func parseWebsocketAPIResponse(raw []byte) (*WebsocketAPIResponse, error) {
	var inbound *WebsocketAPIResponse
	if err := json.Unmarshal(raw, &inbound); err != nil {
		return nil, err
	}
	if inbound == nil {
		return nil, common.ErrNoResponse
	}
	if inbound.Header.Status == http.StatusOK {
		return inbound, nil
	}
	var wsErr *WebsocketErrorsResponse
	if err := json.Unmarshal(inbound.Data, &wsErr); err != nil {
		return nil, err
	}
	if wsErr == nil || wsErr.Errors == (WebsocketAPIError{}) {
		return nil, fmt.Errorf("%w: status %d", common.ErrNoResponse, inbound.Header.Status)
	}
	return nil, fmt.Errorf("%s: %s", wsErr.Errors.Label, wsErr.Errors.Message)
}

func (e *Exchange) generateWebsocketSignature(secret, event, channel string, t uint64) (string, error) {
	mac := hmac.New(sha512.New, []byte(secret))
	if _, err := mac.Write([]byte("channel=" + channel + "&event=" + event + "&time=" + strconv.FormatUint(t, 10))); err != nil {
		return "", err
	}
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// WebsocketHandleSpotData handles spot data
func (e *Exchange) WebsocketHandleSpotData(ctx context.Context, conn websocket.Connection, respRaw []byte) error {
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
	case spotTickerChannel:
		return e.processTicker(ctx, hdr.result, hdr.pushTime)
	case spotTradesChannel:
		return e.processTrades(hdr.result)
	case spotCandlesticksChannel:
		return e.processCandlestick(ctx, hdr.result)
	case spotOrderbookTickerChannel:
		return e.processOrderbookTicker(ctx, hdr.result, hdr.pushTime)
	case spotOrderbookUpdateChannel:
		return e.processOrderbookUpdate(ctx, hdr.result, hdr.pushTime)
	case spotOrderbookChannel:
		return e.processOrderbookSnapshot(ctx, hdr.result, hdr.pushTime)
	case spotOrderbookV2:
		return e.processOrderbookUpdateWithSnapshot(ctx, conn, hdr.result, hdr.pushTime, asset.Spot)
	case spotOrdersChannel:
		return e.processSpotOrdersResult(ctx, hdr.result)
	case spotUserTradesChannel:
		return e.processUserPersonalTradesResult(hdr.result)
	case spotBalancesChannel:
		return e.processSpotBalances(ctx, hdr.result)
	case marginBalancesChannel:
		return e.processMarginBalancesResult(ctx, hdr.result)
	case spotFundingBalanceChannel:
		return e.processFundingBalancesResult(ctx, &hdr)
	case crossMarginBalanceChannel:
		return e.processCrossMarginBalanceResult(ctx, hdr.result)
	case crossMarginLoanChannel:
		return e.processCrossMarginLoansResult(ctx, &hdr)
	case spotPongChannel:
	default:
		return e.Websocket.DataHandler.Send(ctx, websocket.UnhandledMessageWarning{
			Message: e.Name + websocket.UnhandledMessage + string(respRaw),
		})
	}
	return nil
}

// wsHeader holds top-level Gate websocket envelope fields as slices into the incoming frame so dispatch does not allocate
type wsHeader struct {
	id        int64
	pushTime  time.Time
	timeSec   time.Time
	channel   []byte
	event     []byte
	requestID []byte
	result    []byte
}

const intervalParamKey = "interval"

func (h *wsHeader) envelopeTime() time.Time {
	if !h.timeSec.IsZero() {
		return h.timeSec
	}
	return h.pushTime
}

func skipWSJSONWhitespace(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

// scanWSJSONString scans a JSON string starting at b[i] == '"' and returns the raw inner bytes,
// whether any escape sequence was seen, and the index immediately after the closing '"'
func scanWSJSONString(b []byte, i int) (inner []byte, escaped bool, next int, ok bool) {
	if i >= len(b) || b[i] != '"' {
		return nil, false, i, false
	}
	i++
	start := i
	for i < len(b) {
		c := b[i]
		if c == '"' {
			return b[start:i], escaped, i + 1, true
		}
		if c == '\\' {
			escaped = true
			i += 2
			continue
		}
		if c < 0x20 {
			return nil, false, i, false
		}
		i++
	}
	return nil, false, i, false
}

type wsJSONValueSpan struct {
	start    int
	end      int
	next     int
	isString bool
	escaped  bool
}

// scanWSJSONValue scans one complete JSON value starting at b[i] and returns its start/end offsets and whether
// it is a quoted string (in which case inner bounds exclude the quotes)
func scanWSJSONValue(b []byte, i int) (wsJSONValueSpan, bool) {
	i = skipWSJSONWhitespace(b, i)
	if i >= len(b) {
		return wsJSONValueSpan{next: i}, false
	}
	switch b[i] {
	case '"':
		innerStart := i + 1
		inner, esc, n, valid := scanWSJSONString(b, i)
		if !valid {
			return wsJSONValueSpan{next: i}, false
		}
		return wsJSONValueSpan{
			start:    innerStart,
			end:      innerStart + len(inner),
			next:     n,
			isString: true,
			escaped:  esc,
		}, true
	case '{', '[':
		start := i
		depth := 1
		i++
		for i < len(b) && depth > 0 {
			switch b[i] {
			case '"':
				_, _, n, valid := scanWSJSONString(b, i)
				if !valid {
					return wsJSONValueSpan{next: i}, false
				}
				i = n
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			i++
		}
		if depth != 0 {
			return wsJSONValueSpan{next: i}, false
		}
		return wsJSONValueSpan{start: start, end: i, next: i}, true
	default:
		start := i
		for i < len(b) {
			switch b[i] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				if i == start {
					return wsJSONValueSpan{next: i}, false
				}
				return wsJSONValueSpan{start: start, end: i, next: i}, true
			}
			i++
		}
		if i == start {
			return wsJSONValueSpan{next: i}, false
		}
		return wsJSONValueSpan{start: start, end: i, next: i}, true
	}
}

func parseWSInt64(b []byte) (int64, error) {
	if len(b) == 0 {
		return strconv.ParseInt("", 10, 64)
	}
	neg := false
	i := 0
	if b[0] == '-' {
		neg = true
		i = 1
	}
	if i >= len(b) || len(b)-i > 18 {
		return strconv.ParseInt(string(b), 10, 64)
	}
	var n int64
	for ; i < len(b); i++ {
		c := b[i]
		if c < '0' || c > '9' {
			return strconv.ParseInt(string(b), 10, 64)
		}
		n = n*10 + int64(c-'0')
	}
	if neg {
		return -n, nil
	}
	return n, nil
}

func parseWSHeaderValue(msg []byte) (hdr wsHeader, errs error) {
	i := skipWSJSONWhitespace(msg, 0)
	if i >= len(msg) || msg[i] != '{' {
		return hdr, nil
	}
	i = skipWSJSONWhitespace(msg, i+1)
	if i < len(msg) && msg[i] == '}' {
		return hdr, nil
	}
	for i < len(msg) {
		field, fieldEsc, next, ok := scanWSJSONString(msg, i)
		if !ok {
			return hdr, errs
		}
		if fieldEsc {
			if unesc, err := jsonparser.Unescape(field, nil); err == nil {
				field = unesc
			}
		}
		i = skipWSJSONWhitespace(msg, next)
		if i >= len(msg) || msg[i] != ':' {
			return hdr, errs
		}
		span, ok := scanWSJSONValue(msg, i+1)
		if !ok {
			return hdr, errs
		}
		val := msg[span.start:span.end]
		switch string(field) {
		case "time_ms":
			if ts, err := parseWSInt64(val); err != nil {
				errs = common.AppendError(errs, fmt.Errorf("%w parsing `time_ms`", err))
			} else {
				hdr.pushTime = time.UnixMilli(ts)
			}
		case "time":
			if ts, err := parseWSInt64(val); err != nil {
				if hdr.pushTime.IsZero() {
					errs = common.AppendError(errs, fmt.Errorf("%w parsing `time`", err))
				}
			} else {
				hdr.timeSec = time.Unix(ts, 0)
				if hdr.pushTime.IsZero() {
					hdr.pushTime = hdr.timeSec
				}
			}
		case "channel":
			if span.escaped {
				if unesc, err := jsonparser.Unescape(val, nil); err == nil {
					val = unesc
				}
			}
			hdr.channel = val
		case "event":
			if span.escaped {
				if unesc, err := jsonparser.Unescape(val, nil); err == nil {
					val = unesc
				}
			}
			hdr.event = val
		case "request_id":
			if span.escaped {
				if unesc, err := jsonparser.Unescape(val, nil); err == nil {
					val = unesc
				}
			}
			hdr.requestID = val
		case "id":
			if id, err := parseWSInt64(val); err != nil {
				errs = common.AppendError(errs, fmt.Errorf("%w parsing `id`", err))
			} else {
				hdr.id = id
			}
		case "result":
			if span.isString {
				hdr.result = msg[span.start-1 : span.end+1]
			} else {
				hdr.result = val
			}
		}
		i = skipWSJSONWhitespace(msg, span.next)
		if i >= len(msg) {
			break
		}
		if msg[i] == ',' {
			i = skipWSJSONWhitespace(msg, i+1)
			continue
		}
		break
	}
	return hdr, errs
}

func parseWSHeader(msg []byte) (*WebsocketMessage, error) {
	hdr, err := parseWSHeaderValue(msg)
	return &WebsocketMessage{
		ID:        hdr.id,
		Time:      hdr.pushTime,
		Channel:   string(hdr.channel),
		Event:     string(hdr.event),
		RequestID: string(hdr.requestID),
		Result:    json.RawMessage(hdr.result),
	}, err
}

func splitCandlestickSubscription(name string) (intervalStr, pairStr string, ok bool) {
	intervalStr, pairStr, ok = strings.Cut(name, currency.UnderscoreDelimiter)
	if !ok || !strings.Contains(pairStr, currency.UnderscoreDelimiter) {
		return "", "", false
	}
	return intervalStr, pairStr, true
}

// wsObjectLevels decodes Gate's [{"p":"price","s":size}] futures/options orderbook arrays directly into orderbook.Levels
type wsObjectLevels orderbook.Levels

func parseWSLevelNumber(data []byte, i int) (val float64, next int, ok bool) {
	i = skipWSJSONWhitespace(data, i)
	if i >= len(data) {
		return 0, i, false
	}
	switch data[i] {
	case '"':
		inner, esc, next, ok := scanWSJSONString(data, i)
		if !ok || esc {
			return 0, i, false
		}
		if len(inner) == 0 {
			return 0, next, true
		}
		v, err := strconv.ParseFloat(string(inner), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, i, false
		}
		return v, next, true
	case 'n':
		if i+4 <= len(data) && string(data[i:i+4]) == "null" {
			return 0, i + 4, true
		}
		return 0, i, false
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		start := i
		i++
		for i < len(data) {
			c := data[i]
			if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
				i++
			} else {
				break
			}
		}
		v, err := strconv.ParseFloat(string(data[start:i]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, i, false
		}
		return v, i, true
	default:
		return 0, i, false
	}
}

func (l *wsObjectLevels) UnmarshalJSON(data []byte) error {
	i := skipWSJSONWhitespace(data, 0)
	if i < len(data) && data[i] == '[' {
		i = skipWSJSONWhitespace(data, i+1)
		if i < len(data) && data[i] == ']' && skipWSJSONWhitespace(data, i+1) == len(data) {
			*l = make(wsObjectLevels, 0)
			return nil
		}
		est := 0
		for _, b := range data[i:] {
			if b == '}' {
				est++
			}
		}
		out := make(wsObjectLevels, 0, est)
		fastOK := true
		for {
			if i >= len(data) || data[i] != '{' {
				fastOK = false
				break
			}
			i = skipWSJSONWhitespace(data, i+1)
			var lv orderbook.Level
			if i < len(data) && data[i] != '}' {
				for {
					field, fieldEsc, next, ok := scanWSJSONString(data, i)
					if !ok || fieldEsc {
						fastOK = false
						break
					}
					i = skipWSJSONWhitespace(data, next)
					if i >= len(data) || data[i] != ':' {
						fastOK = false
						break
					}
					switch string(field) {
					case "p":
						var v float64
						v, i, ok = parseWSLevelNumber(data, i+1)
						if !ok {
							fastOK = false
						} else {
							lv.Price = v
						}
					case "s":
						var v float64
						v, i, ok = parseWSLevelNumber(data, i+1)
						if !ok {
							fastOK = false
						} else {
							lv.Amount = v
						}
					default:
						span, okVal := scanWSJSONValue(data, i+1)
						if !okVal {
							fastOK = false
						} else {
							i = span.next
						}
					}
					if !fastOK {
						break
					}
					i = skipWSJSONWhitespace(data, i)
					if i < len(data) && data[i] == ',' {
						i = skipWSJSONWhitespace(data, i+1)
						continue
					}
					if i < len(data) && data[i] == '}' {
						break
					}
					fastOK = false
					break
				}
			}
			if !fastOK || i >= len(data) || data[i] != '}' {
				fastOK = false
				break
			}
			out = append(out, lv)
			i = skipWSJSONWhitespace(data, i+1)
			if i < len(data) && data[i] == ',' {
				i = skipWSJSONWhitespace(data, i+1)
				continue
			}
			if i < len(data) && data[i] == ']' && skipWSJSONWhitespace(data, i+1) == len(data) {
				*l = out
				return nil
			}
			fastOK = false
			break
		}
		_ = fastOK
	}

	var fallback []Level
	if err := json.Unmarshal(data, &fallback); err != nil {
		return err
	}
	out := make(wsObjectLevels, len(fallback))
	for x := range fallback {
		out[x] = orderbook.Level{
			Price:  fallback[x].Price.Float64(),
			Amount: fallback[x].Size.Float64(),
		}
	}
	*l = out
	return nil
}

func (e *Exchange) processTicker(ctx context.Context, incoming []byte, pushTime time.Time) error {
	var data WebsocketTicker
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	var enabledAssets [3]asset.Item
	n := 0
	for _, a := range standardMarginAssetTypes {
		if enabled, _ := e.CurrencyPairs.IsPairEnabled(data.CurrencyPair, a); enabled {
			enabledAssets[n] = a
			n++
		}
	}
	if n == 0 {
		return nil
	}
	if n == 1 {
		tick := ticker.Price{
			ExchangeName: e.Name,
			BaseVolume:   data.BaseVolume.Float64(),
			QuoteVolume:  data.QuoteVolume.Float64(),
			High:         data.High24Hour.Float64(),
			Low:          data.Low24Hour.Float64(),
			Last:         data.Last.Float64(),
			Bid:          data.HighestBid.Float64(),
			Ask:          data.LowestAsk.Float64(),
			AssetType:    enabledAssets[0],
			Pair:         data.CurrencyPair,
			LastUpdated:  pushTime,
		}
		if err := ticker.ProcessTicker(&tick); err != nil {
			return err
		}
		return e.Websocket.DataHandler.Send(ctx, []ticker.Price{tick})
	}
	out := make([]ticker.Price, n)
	for i := range n {
		out[i] = ticker.Price{
			ExchangeName: e.Name,
			BaseVolume:   data.BaseVolume.Float64(),
			QuoteVolume:  data.QuoteVolume.Float64(),
			High:         data.High24Hour.Float64(),
			Low:          data.Low24Hour.Float64(),
			Last:         data.Last.Float64(),
			Bid:          data.HighestBid.Float64(),
			Ask:          data.LowestAsk.Float64(),
			AssetType:    enabledAssets[i],
			Pair:         data.CurrencyPair,
			LastUpdated:  pushTime,
		}
	}
	processed, err := ticker.ProcessBatch(out)
	if len(processed) == 0 {
		return err
	}
	return common.AppendError(err, e.Websocket.DataHandler.Send(ctx, processed))
}

func (e *Exchange) processTrades(incoming []byte) error {
	saveTradeData := e.IsSaveTradeDataEnabled()
	if !saveTradeData && !e.IsTradeFeedEnabled() {
		return nil
	}

	var data WebsocketTrade
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}

	side, err := order.StringToOrderSide(data.Side)
	if err != nil {
		return err
	}

	var tid string
	for _, a := range standardMarginAssetTypes {
		if enabled, _ := e.CurrencyPairs.IsPairEnabled(data.CurrencyPair, a); enabled {
			if tid == "" {
				tid = strconv.FormatUint(data.ID, 10)
			}
			if err := e.Websocket.Trade.Update(saveTradeData, trade.Data{
				Timestamp:    data.CreateTime.Time(),
				CurrencyPair: data.CurrencyPair,
				AssetType:    a,
				Exchange:     e.Name,
				Price:        data.Price.Float64(),
				Amount:       data.Amount.Float64(),
				Side:         side,
				TID:          tid,
			}); err != nil {
				return err
			}
		}
	}

	return nil
}

func (e *Exchange) processCandlestick(ctx context.Context, incoming []byte) error {
	var data WebsocketCandlesticks
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	intervalStr, pairStr, ok := splitCandlestickSubscription(data.NameOfSubscription)
	if !ok {
		return fmt.Errorf("%w: candlestick websocket", common.ErrMalformedData)
	}
	interval, err := e.GetIntervalFromString(intervalStr)
	if err != nil {
		return err
	}
	currencyPair, err := currency.NewPairFromString(pairStr)
	if err != nil {
		return err
	}

	var enabledAssets [3]asset.Item
	n := 0
	for _, a := range standardMarginAssetTypes {
		if enabled, _ := e.CurrencyPairs.IsPairEnabled(currencyPair, a); enabled {
			enabledAssets[n] = a
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]kline.Item, n)
	candle := kline.Candle{
		Time:   data.Timestamp.Time(),
		Open:   data.OpenPrice.Float64(),
		Close:  data.ClosePrice.Float64(),
		High:   data.HighestPrice.Float64(),
		Low:    data.LowestPrice.Float64(),
		Volume: data.TotalVolume.Float64(),
	}
	for i := range n {
		out[i] = kline.Item{
			Pair:     currencyPair,
			Asset:    enabledAssets[i],
			Exchange: e.Name,
			Interval: interval,
			Candles:  []kline.Candle{candle},
		}
	}
	return e.Websocket.DataHandler.Send(ctx, out)
}

func (e *Exchange) processOrderbookTicker(ctx context.Context, incoming []byte, lastPushed time.Time) error {
	var data WebsocketOrderbookTicker
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	bids := [1]orderbook.Level{{Price: data.BestBidPrice.Float64(), Amount: data.BestBidAmount.Float64()}}
	asks := [1]orderbook.Level{{Price: data.BestAskPrice.Float64(), Amount: data.BestAskAmount.Float64()}}
	return e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
		Exchange:    e.Name,
		Pair:        data.Pair,
		Asset:       asset.Spot,
		LastUpdated: data.UpdateTime.Time(),
		LastPushed:  lastPushed,
		Bids:        bids[:],
		Asks:        asks[:],
	})
}

func (e *Exchange) processOrderbookUpdate(ctx context.Context, incoming []byte, lastPushed time.Time) error {
	var data WebsocketOrderbookUpdate
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}
	return e.wsOBUpdateMgr.ProcessOrderbookUpdate(ctx, data.FirstUpdateID, &orderbook.Update{
		UpdateID:   data.LastUpdateID,
		UpdateTime: data.UpdateTime.Time(),
		LastPushed: lastPushed,
		Pair:       data.Pair,
		Asset:      asset.Spot,
		Asks:       data.Asks.Levels(),
		Bids:       data.Bids.Levels(),
		AllowEmpty: true,
	})
}

func (e *Exchange) processOrderbookSnapshot(ctx context.Context, incoming []byte, lastPushed time.Time) error {
	var data WebsocketOrderbookSnapshot
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}

	for _, a := range standardMarginAssetTypes {
		if enabled, _ := e.CurrencyPairs.IsPairEnabled(data.CurrencyPair, a); enabled {
			if err := e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
				Exchange:          e.Name,
				Pair:              data.CurrencyPair,
				Asset:             a,
				LastUpdated:       data.UpdateTime.Time(),
				LastPushed:        lastPushed,
				ValidateOrderbook: e.ValidateOrderbook,
				Bids:              data.Bids.Levels(),
				Asks:              data.Asks.Levels(),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Exchange) processOrderbookUpdateWithSnapshot(ctx context.Context, conn websocket.Connection, incoming []byte, lastPushed time.Time, a asset.Item) error {
	var data WebsocketOrderbookUpdateWithSnapshot
	if err := json.Unmarshal(incoming, &data); err != nil {
		return err
	}

	_, rest, ok := strings.Cut(data.Channel, ".")
	pairStr, _, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 {
		return fmt.Errorf("%w: %q", common.ErrMalformedData, data.Channel)
	}

	pair, err := currency.NewPairFromString(pairStr)
	if err != nil {
		return err
	}

	if data.Full {
		err := e.Websocket.Orderbook.LoadSnapshot(ctx, &orderbook.Book{
			Exchange:          e.Name,
			Pair:              pair,
			Asset:             a,
			LastUpdated:       data.UpdateTime.Time(),
			LastPushed:        lastPushed,
			LastUpdateID:      data.LastUpdateID,
			Bids:              data.Bids.Levels(),
			Asks:              data.Asks.Levels(),
			ValidateOrderbook: e.ValidateOrderbook,
		})
		e.wsOBResubMgr.CompletedResubscribe(pair, a) // Clear even when loading fails, otherwise later updates are dropped and nothing resubscribes
		return err
	}

	if e.wsOBResubMgr.IsResubscribing(pair, a) {
		return nil // Drop incremental updates; waiting for a fresh snapshot
	}

	err = e.Websocket.Orderbook.Update(ctx, &orderbook.Update{
		Pair:                 pair,
		Asset:                a,
		UpdateTime:           data.UpdateTime.Time(),
		LastPushed:           lastPushed,
		UpdateID:             data.LastUpdateID,
		Bids:                 data.Bids.Levels(),
		Asks:                 data.Asks.Levels(),
		AllowEmpty:           true,
		CheckLastUpdateID:    true,
		ExpectedLastUpdateID: data.FirstUpdateID - 1,
	})
	if err != nil {
		if errors.Is(err, orderbook.ErrUpdateIDMismatch) {
			return e.wsOBResubMgr.Resubscribe(ctx, e, conn, data.Channel, pair, a)
		}
		if errors.Is(err, orderbook.ErrDepthNotFound) || errors.Is(err, orderbook.ErrOrderbookInvalid) {
			return common.AppendError(err, e.wsOBResubMgr.Resubscribe(ctx, e, conn, data.Channel, pair, a))
		}
		return err
	}
	return nil
}

func (e *Exchange) processSpotOrders(ctx context.Context, data []byte) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processSpotOrdersResult(ctx, resp.Result)
}

func (e *Exchange) processSpotOrdersResult(ctx context.Context, result []byte) error {
	var orders []*WebsocketSpotOrder
	if len(result) != 0 {
		if err := json.Unmarshal(result, &orders); err != nil {
			return err
		}
	}
	details := make([]order.Detail, len(orders))
	for x, o := range orders {
		side, err := order.StringToOrderSide(o.Side)
		if err != nil {
			return err
		}
		orderType, err := spotOrderType(o.Type)
		if err != nil {
			return err
		}
		a, err := spotOrderAsset(o.Account)
		if err != nil {
			return err
		}
		details[x] = order.Detail{
			Amount:         o.Amount.Float64(),
			Exchange:       e.Name,
			OrderID:        o.ID,
			ClientOrderID:  getClientOrderIDFromText(o.Text),
			Side:           side,
			Type:           orderType,
			Pair:           o.CurrencyPair,
			AssetType:      a,
			Price:          o.Price.Float64(),
			ExecutedAmount: o.Amount.Float64() - o.Left.Float64(),
			Date:           o.CreateTime.Time(),
			LastUpdated:    o.UpdateTime.Time(),
		}
		// The order store keeps the last status, fee and cost it is given, so only a finish event's are relayed: a delayed
		// earlier push would otherwise reopen a finished order or put back an older fee. The remaining amount is left out
		// as the store ignores a zero, so a filled order would keep the remainder of its last partial fill
		if o.Event != finishEvent {
			continue
		}
		if o.FinishAs != "" {
			if details[x].Status, err = orderStatusFromFinishAs(o.FinishAs); err != nil {
				return err
			}
		}
		details[x].Cost = o.FilledTotal.Float64()
		details[x].CostAsset = o.TradeQuote
		if details[x].CostAsset.IsEmpty() {
			details[x].CostAsset = o.CurrencyPair.Quote
		}
		details[x].Fee = o.Fee.Float64()
		if details[x].Fee > 0 { // The store keeps a stored fee when given none, so a lone currency would relabel it
			details[x].FeeAsset = o.FeeCurrency
		}
		details[x].AverageExecutedPrice = o.AverageFillPrice.Float64()
	}
	return e.Websocket.DataHandler.Send(ctx, details)
}

func (e *Exchange) processUserPersonalTrades(data []byte) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processUserPersonalTradesResult(resp.Result)
}

func (e *Exchange) processUserPersonalTradesResult(result []byte) error {
	if !e.IsFillsFeedEnabled() {
		return nil
	}
	var trades []*WebsocketUserPersonalTrade
	if len(result) != 0 {
		if err := json.Unmarshal(result, &trades); err != nil {
			return err
		}
	}
	fills := make([]fill.Data, len(trades))
	for x := range fills {
		side, err := order.StringToOrderSide(trades[x].Side)
		if err != nil {
			return err
		}
		fills[x] = fill.Data{
			Timestamp:    trades[x].CreateTime.Time(),
			Exchange:     e.Name,
			CurrencyPair: trades[x].CurrencyPair,
			Side:         side,
			OrderID:      trades[x].OrderID,
			TradeID:      strconv.FormatUint(trades[x].ID, 10),
			Price:        trades[x].Price.Float64(),
			Amount:       trades[x].Amount.Float64(),
		}
	}
	return e.Websocket.Fills.Update(fills...)
}

func (e *Exchange) processSpotBalances(ctx context.Context, data []byte) error {
	var resp []*WebsocketSpotBalance
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	// Gate's websocket user value identifies the same primary account that REST stores with an empty ID, so saving under
	// it would count the account's balances twice
	subAcct := accounts.NewSubAccount(asset.Spot, "")
	for _, bal := range resp {
		balance, err := e.Accounts.UpdateBalance(ctx, "", asset.Spot, bal.Currency, func(balance *accounts.Balance) {
			balance.Total = bal.Total.Float64()
			balance.Free = bal.Available.Float64()
			balance.Hold = bal.Freeze.Float64()
			balance.AvailableWithoutBorrow = bal.Available.Float64()
		})
		if err != nil {
			return err
		}
		subAcct.Balances.Set(bal.Currency, balance)
	}
	return e.Websocket.DataHandler.Send(ctx, accounts.SubAccounts{subAcct})
}

func (e *Exchange) processMarginBalances(ctx context.Context, data []byte) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processMarginBalancesResult(ctx, resp.Result)
}

func (e *Exchange) processMarginBalancesResult(ctx context.Context, result []byte) error {
	var balances []*WebsocketMarginBalance
	if len(result) != 0 {
		if err := json.Unmarshal(result, &balances); err != nil {
			return err
		}
	}
	subAccts := accounts.SubAccounts{}
	for _, bal := range balances {
		a := accounts.NewSubAccount(asset.Margin, bal.User)
		a.Balances.Set(bal.Currency, accounts.Balance{
			Total:     bal.Available.Float64() + bal.Freeze.Float64(),
			Free:      bal.Available.Float64(),
			Hold:      bal.Freeze.Float64(),
			UpdatedAt: bal.Timestamp.Time(),
		})
		subAccts = subAccts.Merge(a)
	}
	if err := e.Accounts.Save(ctx, subAccts, false); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, subAccts)
}

func (e *Exchange) processFundingBalances(ctx context.Context, data []byte) error {
	var resp WebsocketPush[[]*WebsocketFundingBalance]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, resp)
}

func (e *Exchange) processFundingBalancesResult(ctx context.Context, hdr *wsHeader) error {
	resp := WebsocketPush[[]*WebsocketFundingBalance]{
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

func (e *Exchange) processCrossMarginBalance(ctx context.Context, data []byte) error {
	var resp WebsocketPush[json.RawMessage]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.processCrossMarginBalanceResult(ctx, resp.Result)
}

func (e *Exchange) processCrossMarginBalanceResult(ctx context.Context, result []byte) error {
	var balances []*WebsocketCrossMarginBalance
	if len(result) != 0 {
		if err := json.Unmarshal(result, &balances); err != nil {
			return err
		}
	}
	subAccts := accounts.SubAccounts{}
	for _, bal := range balances {
		a := accounts.NewSubAccount(asset.CrossMargin, bal.User)
		a.Balances.Set(bal.Currency, accounts.Balance{
			Total:     bal.Total.Float64(),
			Free:      bal.Available.Float64(),
			UpdatedAt: bal.Timestamp.Time(),
		})
		subAccts = subAccts.Merge(a)
	}
	if err := e.Accounts.Save(ctx, subAccts, false); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, subAccts)
}

func (e *Exchange) processCrossMarginLoans(ctx context.Context, data []byte) error {
	var resp WebsocketPush[WebsocketCrossMarginLoan]
	if err := json.Unmarshal(data, &resp); err != nil {
		return err
	}
	return e.Websocket.DataHandler.Send(ctx, resp)
}

func (e *Exchange) processCrossMarginLoansResult(ctx context.Context, hdr *wsHeader) error {
	resp := WebsocketPush[WebsocketCrossMarginLoan]{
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

// generateSubscriptionsSpot returns configured subscriptions
func (e *Exchange) generateSubscriptionsSpot(_ context.Context) (subscription.List, error) {
	return e.Features.Subscriptions.ExpandTemplates(e)
}

var spotSubscriptionTemplate = template.Must(template.New("master.tmpl").
	Funcs(template.FuncMap{
		"channelName":             channelName,
		"singleSymbolChannel":     singleSymbolChannel,
		"orderbookInterval":       orderbookChannelInterval,
		"candlesInterval":         candlesChannelInterval,
		"levels":                  channelLevels,
		"compactOrderbookPayload": isCompactOrderbookPayload,
	}).Parse(subTplText))

// GetSubscriptionTemplate returns a subscription channel template
func (e *Exchange) GetSubscriptionTemplate(_ *subscription.Subscription) (*template.Template, error) {
	return spotSubscriptionTemplate, nil
}

// manageSubs sends a websocket message to subscribe or unsubscribe from a list of channel
func (e *Exchange) manageSubs(ctx context.Context, event string, conn websocket.Connection, subs subscription.List) error {
	subs, err := subs.ExpandTemplates(e)
	if err != nil {
		return err
	}

	return e.ParallelChanOp(ctx, subs, func(ctx context.Context, batch subscription.List) error {
		for _, s := range batch {
			if err := func() error {
				msg, err := e.manageSubReq(ctx, event, s)
				if err != nil {
					return err
				}
				result, err := conn.SendMessageReturnResponse(ctx, websocketRateLimitNotNeededEPL, msg.ID, msg)
				if err != nil {
					return err
				}
				var resp *WebsocketEventResponse
				if err := json.Unmarshal(result, &resp); err != nil {
					return err
				}
				if resp == nil {
					return common.ErrNoResponse
				}
				if resp.Error != nil && resp.Error.Code != 0 {
					return fmt.Errorf("(%d) %s", resp.Error.Code, resp.Error.Message)
				}
				if event == "unsubscribe" {
					return e.Websocket.RemoveSubscriptions(conn, s)
				}
				return e.Websocket.AddSuccessfulSubscriptions(conn, s)
			}(); err != nil {
				return fmt.Errorf("%s %s %s: %w", s.Channel, s.Asset, s.Pairs, err)
			}
		}
		return nil
	}, 1)
}

// manageSubReq constructs the subscription management message for a subscription
func (e *Exchange) manageSubReq(ctx context.Context, event string, s *subscription.Subscription) (*WebsocketChannelRequest, error) {
	req := &WebsocketChannelRequest{
		ID:      e.MessageSequence(),
		Event:   event,
		Channel: channelName(s),
		Time:    unixSeconds(time.Now()),
		Payload: strings.Split(s.QualifiedChannel, ","),
	}
	if s.Authenticated {
		creds, err := e.GetCredentials(ctx)
		if err != nil {
			return nil, err
		}
		sig, err := e.generateWebsocketSignature(creds.Secret, event, req.Channel, req.Time)
		if err != nil {
			return nil, err
		}
		req.Auth = &WebsocketAuthInput{
			Method: "api_key",
			Key:    creds.Key,
			Sign:   sig,
		}
	}
	return req, nil
}

// Subscribe sends a websocket message to stop receiving data from the channel
func (e *Exchange) Subscribe(ctx context.Context, conn websocket.Connection, subs subscription.List) error {
	return e.manageSubs(ctx, subscribeEvent, conn, subs)
}

// Unsubscribe sends a websocket message to stop receiving data from the channel
func (e *Exchange) Unsubscribe(ctx context.Context, conn websocket.Connection, subs subscription.List) error {
	return e.manageSubs(ctx, unsubscribeEvent, conn, subs)
}

// channelName converts global channel names to Gate specific channel names
func channelName(s *subscription.Subscription) string {
	if name, ok := subscriptionNames[s.Channel]; ok {
		return name
	}
	return s.Channel
}

// singleSymbolChannel returns if the channel should be fanned out into single symbol requests
func singleSymbolChannel(name string) bool {
	switch name {
	case spotCandlesticksChannel, spotOrderbookUpdateChannel, spotOrderbookChannel, spotOrderbookV2:
		return true
	}
	return false
}

// ValidateSubscriptions implements the subscription.ListValidator interface.
// It ensures that, for each orderbook pair asset, only one type of subscription (e.g., best bid/ask, orderbook update, or orderbook snapshot)
// is active at a time. Multiple concurrent subscriptions for the same asset are disallowed to prevent orderbook data corruption.
func (e *Exchange) ValidateSubscriptions(l subscription.List) error {
	orderbookGuard := map[key.PairAsset]string{}
	for _, s := range l {
		n := channelName(s)
		if !isSingleOrderbookChannel(n) {
			continue
		}
		for _, p := range s.Pairs {
			k := key.PairAsset{Base: p.Base.Item, Quote: p.Quote.Item, Asset: s.Asset}
			existingChanName, ok := orderbookGuard[k]
			if !ok {
				orderbookGuard[k] = n
				continue
			}
			if existingChanName != n {
				return fmt.Errorf("%w for %q %q between %q and %q, please enable only one type", subscription.ErrExclusiveSubscription, k.Pair(), k.Asset, existingChanName, n)
			}
		}
	}
	return nil
}

// isSingleOrderbookChannel checks if the specified channel represents a single orderbook subscription.
// It returns true for channels like orderbook updates, snapshots, or tickers, as multiple subscriptions
// for the same pair asset could corrupt the stored orderbook data.
func isSingleOrderbookChannel(name string) bool {
	switch name {
	case spotOrderbookUpdateChannel,
		spotOrderbookChannel,
		spotOrderbookTickerChannel,
		spotOrderbookV2,
		futuresOrderbookChannel,
		futuresOrderbookTickerChannel,
		futuresOrderbookUpdateChannel,
		futuresOrderbookV2,
		optionsOrderbookChannel,
		optionsOrderbookTickerChannel,
		optionsOrderbookUpdateChannel:
		return true
	}
	return false
}

var channelIntervalsMap = map[asset.Item]map[string][]kline.Interval{
	asset.Spot: {
		spotOrderbookTickerChannel: {},
		spotOrderbookChannel:       {kline.HundredMilliseconds, kline.ThousandMilliseconds},
		spotOrderbookUpdateChannel: {kline.TwentyMilliseconds, kline.HundredMilliseconds},
	},
	asset.Futures: {
		futuresOrderbookTickerChannel: {},
		futuresOrderbookChannel:       {0},
		futuresOrderbookUpdateChannel: {kline.TwentyMilliseconds, kline.HundredMilliseconds},
	},
	asset.DeliveryFutures: {
		futuresOrderbookTickerChannel: {},
		futuresOrderbookChannel:       {0},
		futuresOrderbookUpdateChannel: {kline.HundredMilliseconds, kline.ThousandMilliseconds},
	},
	asset.Options: {
		optionsOrderbookTickerChannel: {},
		optionsOrderbookChannel:       {0},
		optionsOrderbookUpdateChannel: {kline.HundredMilliseconds, kline.ThousandMilliseconds},
	},
}

func candlesChannelInterval(s *subscription.Subscription) (string, error) {
	if s.Channel == subscription.CandlesChannel {
		return getIntervalString(s.Interval)
	}
	return "", nil
}

func orderbookChannelInterval(s *subscription.Subscription, a asset.Item) (string, error) {
	cName := channelName(s)

	assetChannels, ok := channelIntervalsMap[a]
	if !ok {
		return "", nil
	}

	switch intervals, ok := assetChannels[cName]; {
	case !ok:
		return "", nil
	case len(intervals) == 0:
		if s.Interval != 0 {
			return "", fmt.Errorf("%w for %s: %q; interval not supported for channel", subscription.ErrInvalidInterval, cName, s.Interval)
		}
		return "", nil
	case !slices.Contains(intervals, s.Interval):
		return "", fmt.Errorf("%w for %s: %q; supported: %q", subscription.ErrInvalidInterval, cName, s.Interval, intervals)
	case cName == futuresOrderbookUpdateChannel && s.Interval == kline.TwentyMilliseconds && s.Levels != 20:
		return "", fmt.Errorf("%w for %q: 20ms only valid with Levels 20", subscription.ErrInvalidInterval, cName)
	case s.Interval == 0:
		return "0", nil // Do not move this into getIntervalString, it's only valid for ws subs
	}

	return getIntervalString(s.Interval)
}

var channelLevelsMap = map[asset.Item]map[string][]int{
	asset.Spot: {
		spotOrderbookTickerChannel: {},
		spotOrderbookUpdateChannel: {},
		spotOrderbookChannel:       {1, 5, 10, 20, 50, 100},
		spotOrderbookV2:            {50, 400},
	},
	asset.Futures: {
		futuresOrderbookChannel:       {1, 5, 10, 20, 50, 100},
		futuresOrderbookTickerChannel: {},
		futuresOrderbookUpdateChannel: {20, 50, 100},
	},
	asset.DeliveryFutures: {
		futuresOrderbookChannel:       {1, 5, 10, 20, 50, 100},
		futuresOrderbookTickerChannel: {},
		futuresOrderbookUpdateChannel: {5, 10, 20, 50, 100},
	},
	asset.Options: {
		optionsOrderbookTickerChannel: {},
		optionsOrderbookUpdateChannel: {5, 10, 20, 50},
		optionsOrderbookChannel:       {5, 10, 20, 50},
	},
}

func channelLevels(s *subscription.Subscription, a asset.Item) (string, error) {
	cName := channelName(s)
	assetChannels, ok := channelLevelsMap[a]
	if !ok {
		return "", nil
	}

	switch levels, ok := assetChannels[cName]; {
	case !ok:
		return "", nil
	case len(levels) == 0:
		if s.Levels != 0 {
			return "", fmt.Errorf("%w for %s: `%d`; levels not supported for channel", subscription.ErrInvalidLevel, cName, s.Levels)
		}
		return "", nil
	case !slices.Contains(levels, s.Levels):
		return "", fmt.Errorf("%w for %s: %d; supported: %v", subscription.ErrInvalidLevel, cName, s.Levels, levels)
	}

	return strconv.Itoa(s.Levels), nil
}

func isCompactOrderbookPayload(channel string) bool {
	return channel == spotOrderbookV2
}

const subTplText = `
{{- with $name := channelName $.S }}
	{{- range $asset, $pairs := $.AssetPairs }}
		{{- if singleSymbolChannel $name }}
			{{- range $i, $p := $pairs -}}
				{{- if compactOrderbookPayload $name }}	
					{{- with $l := levels $.S $asset -}}
					ob.{{ $p }}.{{ $l }}
					{{- end -}}
					{{- $.PairSeparator }}
				{{- else }}
					{{- with $i := candlesInterval $.S }}{{ $i -}} , {{- end }}
					{{- $p }}
					{{- with $l := levels $.S $asset -}} , {{- $l }}{{ end }}
					{{- with $i := orderbookInterval $.S $asset -}} , {{- $i }}{{- end }}
					{{- $.PairSeparator }}
				{{- end }}
			{{- end }}
			{{- $.AssetSeparator }}
		{{- else }}
		  {{- $pairs.Join }}
		{{- end }}
	{{- end }}
{{- end }}
`

// GeneratePayload returns the payload for a websocket message
type GeneratePayload func(ctx context.Context, event string, channelsToSubscribe subscription.List) ([]*WebsocketChannelRequest, error)

// handleSubscription sends a websocket message to receive data from the channel
func (e *Exchange) handleSubscription(ctx context.Context, conn websocket.Connection, event string, channelsToSubscribe subscription.List, generatePayload GeneratePayload) error {
	payloads, err := generatePayload(ctx, event, channelsToSubscribe)
	if err != nil {
		return err
	}
	index := make(map[*subscription.Subscription]int, len(channelsToSubscribe))
	for i, s := range channelsToSubscribe {
		index[s] = i
	}
	return e.ParallelChanOp(ctx, channelsToSubscribe, func(ctx context.Context, batch subscription.List) error {
		for _, s := range batch {
			if err := func() error {
				k, ok := index[s]
				if !ok {
					return fmt.Errorf("subscription not found for %s %s", s.Channel, s.Asset)
				}
				result, err := conn.SendMessageReturnResponse(ctx, websocketRateLimitNotNeededEPL, payloads[k].ID, payloads[k])
				if err != nil {
					return err
				}
				var resp *WebsocketEventResponse
				if err := json.Unmarshal(result, &resp); err != nil {
					return err
				}
				if resp == nil {
					return common.ErrNoResponse
				}
				if resp.Error != nil && resp.Error.Code != 0 {
					return fmt.Errorf("error while %s to channel %s error code: %d message: %s", payloads[k].Event, payloads[k].Channel, resp.Error.Code, resp.Error.Message)
				}
				if event == subscribeEvent {
					return e.Websocket.AddSuccessfulSubscriptions(conn, s)
				}
				return e.Websocket.RemoveSubscriptions(conn, s)
			}(); err != nil {
				return fmt.Errorf("%s %s %s: %w", s.Channel, s.Asset, s.Pairs, err)
			}
		}
		return nil
	}, 1)
}

type resultHolder struct {
	Result any `json:"result"`
}

// SendWebsocketRequest sends a websocket request to the exchange
func (e *Exchange) SendWebsocketRequest(ctx context.Context, epl request.EndpointLimit, channel string, connSignature, params, result any, expectedResponses int) error {
	paramPayload, err := json.Marshal(params)
	if err != nil {
		return err
	}

	conn, err := e.Websocket.GetConnection(connSignature)
	if err != nil {
		return err
	}

	tn := unixSeconds(time.Now())
	req := &WebsocketRequest{
		Time:    tn,
		Channel: channel,
		Event:   "api",
		Payload: WebsocketPayload{
			RequestID:    e.MessageID(),
			RequestParam: paramPayload,
			Timestamp:    strconv.FormatUint(tn, 10),
		},
	}

	responses, err := conn.SendMessageReturnResponsesWithInspector(ctx, epl, req.Payload.RequestID, req, expectedResponses, wsRespAckInspector{})
	if err != nil {
		return err
	}

	if len(responses) == 0 {
		return common.ErrNoResponse
	}

	// responses may include an ack resp, which we skip
	endResponse := responses[len(responses)-1]

	inbound, err := parseWebsocketAPIResponse(endResponse)
	if err != nil {
		return err
	}

	return json.Unmarshal(inbound.Data, &resultHolder{Result: result})
}

type wsRespAckInspector struct{}

// IsFinal reports whether a response is the request's result rather than its ack, ending the wait for further
// responses. Only the top level ack field marks an ack, since a result may carry the word in any field.
func (wsRespAckInspector) IsFinal(data []byte) bool {
	ack, err := jsonparser.GetBoolean(data, "ack")
	return err != nil || !ack
}

func getWSPingHandler(channel string) (websocket.PingHandler, error) {
	if !slices.Contains(validPingChannels, channel) {
		return websocket.PingHandler{}, fmt.Errorf("%w: %q", errInvalidPingChannel, channel)
	}
	pingMessage, err := json.Marshal(WebsocketChannelRequest{Channel: channel})
	if err != nil {
		return websocket.PingHandler{}, err
	}
	return websocket.PingHandler{
		Delay:       time.Second * 10, // Arbitrary reasonable delay
		Message:     pingMessage,
		MessageType: gws.TextMessage,
	}, nil
}

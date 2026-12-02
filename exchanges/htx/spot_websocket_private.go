package htx

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/buger/jsonparser"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/crypto"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
)

// wsHandleV2ping answers the private spot connection's heartbeat
func (e *Exchange) wsHandleV2ping(ctx context.Context, conn websocket.Connection, respRaw []byte) error {
	ts, err := jsonparser.GetInt(respRaw, "data", "ts")
	if err != nil {
		return fmt.Errorf("error getting ts from auth ping: %w", err)
	}
	if err := conn.SendJSONMessage(ctx, request.Unset, &WebsocketPrivatePongRequest{Action: "pong", Heartbeat: WebsocketHeartbeat{Timestamp: ts}}); err != nil {
		return fmt.Errorf("error sending auth pong response: %w", err)
	}
	return nil
}

func (e *Exchange) wsGenerateSignature(conn websocket.Connection, creds *accounts.Credentials, timestamp string) ([]byte, error) {
	if err := common.NilGuard(conn, creds); err != nil {
		return nil, err
	}
	signatureHost, err := getSignatureHost(conn.GetURL())
	if err != nil {
		return nil, err
	}
	values := url.Values{}
	values.Set("accessKey", creds.Key)
	values.Set("signatureMethod", signatureMethod)
	values.Set("signatureVersion", signatureVersion)
	values.Set("timestamp", timestamp)
	payload := http.MethodGet + "\n" + signatureHost + "\n" + wsPrivatePath + "\n" + values.Encode()
	return crypto.GetHMAC(crypto.HashSHA256, []byte(payload), []byte(creds.Secret))
}

func (e *Exchange) wsLogin(ctx context.Context, conn websocket.Connection) error {
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return err
	}

	ts := time.Now().UTC().Format(wsDateTimeFormatting)
	hmac, err := e.wsGenerateSignature(conn, creds, ts)
	if err != nil {
		return err
	}
	req := &WebsocketRequest{
		Action:  wsRequestOp,
		Channel: wsAuthChannel,
		Params: &WebsocketAuthenticationRequest{
			AuthType:         "api",
			AccessKey:        creds.Key,
			SignatureMethod:  signatureMethod,
			SignatureVersion: signatureVersion,
			Signature:        base64.StdEncoding.EncodeToString(hmac),
			Timestamp:        ts,
		},
	}
	resp, err := conn.SendMessageReturnResponse(ctx, request.Unset, wsAuthChannel, req)
	if err != nil {
		return err
	}
	if err := getErrResp(resp); err != nil {
		return err
	}
	e.Websocket.SetCanUseAuthenticatedEndpoints(true)
	return nil
}

// wsHandleMyAccountMsg stores a trade balance push under its account's ID, as UpdateAccountBalances stores the spot
// account's, and relays the balance stored; margin accounts' loan and interest pushes are not holdings
func (e *Exchange) wsHandleMyAccountMsg(ctx context.Context, respRaw []byte) error {
	var push DataResponse[WebsocketAccountUpdate]
	if err := json.Unmarshal(respRaw, &push); err != nil {
		return err
	}
	u := &push.Data
	if u.AccountType != "trade" {
		return nil
	}
	accountID := strconv.FormatUint(u.AccountID, 10)
	balance, err := e.Accounts.UpdateBalance(ctx, accountID, asset.Spot, u.Currency.Upper(), func(b *accounts.Balance) {
		if u.Balance != nil {
			b.Total = u.Balance.Float64()
		}
		if u.Available != nil {
			b.Free = u.Available.Float64()
		}
		// Modes 0 and 1 push the balance and the available amount apart, which can disagree until the other arrives
		b.Hold = max(b.Total-b.Free, 0)
	})
	if err != nil {
		return err
	}
	balance.UpdatedAt = u.ChangeTime.Time()
	return e.Websocket.DataHandler.Send(ctx, []accounts.Change{{Account: accountID, AssetType: asset.Spot, Balance: balance}})
}

// wsHandleMyOrdersMsg relays an order update. A conditional order that failed to trigger, or was cancelled before it
// triggered, never became an order, so has no ID to relay it under: its trigger failure is returned instead
func (e *Exchange) wsHandleMyOrdersMsg(ctx context.Context, s *subscription.Subscription, respRaw []byte) error {
	var push DataResponse[WebsocketOrderUpdate]
	if err := json.Unmarshal(respRaw, &push); err != nil {
		return err
	}
	o := &push.Data
	if o.OrderID == 0 {
		switch o.EventType {
		case "trigger":
			return fmt.Errorf("%w: conditional order %q failed to trigger: %s (%d)", errAPIResponse, o.ClientOrderID, o.ErrorMessage, o.ErrorCode)
		case "deletion":
			return nil
		}
		return fmt.Errorf("%w: %s update of client order %q", order.ErrOrderIDNotSet, o.EventType, o.ClientOrderID)
	}
	p, err := e.CurrencyPairs.Match(o.Symbol, s.Asset)
	if err != nil {
		return err
	}
	d := &order.Detail{
		ClientOrderID:   o.ClientOrderID,
		OrderID:         strconv.FormatUint(o.OrderID, 10),
		Price:           o.OrderPrice.Float64(),
		Amount:          o.OrderSize.Float64(),
		ExecutedAmount:  o.ExecutedAmount.Float64(),
		RemainingAmount: o.RemainingAmount.Float64(),
		TimeInForce:     spotOrderTimeInForce(o.Type),
		Exchange:        e.Name,
		Side:            o.OrderSide,
		AssetType:       s.Asset,
		Pair:            p,
	}
	switch o.EventType {
	case "cancellation":
		d.LastUpdated = o.LastActivityTime.Time()
	case "creation":
		d.LastUpdated = o.OrderCreateTime.Time()
	case "trade":
		d.LastUpdated = o.TradeTime.Time()
	}
	if d.Status, err = order.StringToOrderStatus(o.OrderStatus); err != nil {
		return &order.ClassificationError{
			Exchange: e.Name,
			OrderID:  d.OrderID,
			Err:      err,
		}
	}
	if o.OrderSide == order.UnknownSide {
		d.Side, err = stringToOrderSide(o.Type)
		if err != nil {
			return &order.ClassificationError{
				Exchange: e.Name,
				OrderID:  d.OrderID,
				Err:      err,
			}
		}
	}
	if o.Type != "" {
		d.Type, err = stringToOrderType(o.Type)
		if err != nil {
			return &order.ClassificationError{
				Exchange: e.Name,
				OrderID:  d.OrderID,
				Err:      err,
			}
		}
	}
	return e.Websocket.DataHandler.Send(ctx, d)
}

// wsHandleMyTradesMsg relays an order's fill, or its cancellation, which carries no trade
func (e *Exchange) wsHandleMyTradesMsg(ctx context.Context, s *subscription.Subscription, respRaw []byte) error {
	var push DataResponse[WebsocketTradeUpdate]
	if err := json.Unmarshal(respRaw, &push); err != nil {
		return err
	}
	t := &push.Data
	p, err := e.CurrencyPairs.Match(t.Symbol, s.Asset)
	if err != nil {
		return err
	}
	d := &order.Detail{
		ClientOrderID: t.ClientOrderID,
		Price:         t.OrderPrice.Float64(),
		Amount:        t.OrderSize.Float64(),
		TimeInForce:   spotOrderTimeInForce(t.OrderType),
		Exchange:      e.Name,
		Side:          t.OrderSide,
		AssetType:     s.Asset,
		Pair:          p,
		Date:          t.OrderCreateTime.Time(),
		OrderID:       strconv.FormatUint(t.OrderID, 10),
	}
	if d.Status, err = order.StringToOrderStatus(t.OrderStatus); err != nil {
		return &order.ClassificationError{
			Exchange: e.Name,
			OrderID:  d.OrderID,
			Err:      err,
		}
	}
	if t.OrderSide == order.UnknownSide {
		d.Side, err = stringToOrderSide(t.OrderType)
		if err != nil {
			return &order.ClassificationError{
				Exchange: e.Name,
				OrderID:  d.OrderID,
				Err:      err,
			}
		}
	}
	if t.OrderType != "" {
		d.Type, err = stringToOrderType(t.OrderType)
		if err != nil {
			return &order.ClassificationError{
				Exchange: e.Name,
				OrderID:  d.OrderID,
				Err:      err,
			}
		}
	}
	if t.EventType == "cancellation" {
		d.RemainingAmount = t.RemainingAmount.Float64()
		return e.Websocket.DataHandler.Send(ctx, d)
	}
	d.LastUpdated = t.TradeTime.Time()
	d.Trades = []order.TradeHistory{
		{
			Price:     t.TradePrice.Float64(),
			Amount:    t.TradeVolume.Float64(),
			Fee:       t.TransactionFee.Float64(),
			FeeAsset:  t.FeeCurrency.String(),
			Exchange:  e.Name,
			TID:       strconv.FormatUint(t.TradeID, 10),
			Type:      d.Type,
			Side:      d.Side,
			IsMaker:   !t.Aggressor,
			Timestamp: t.TradeTime.Time(),
		},
	}
	return e.Websocket.DataHandler.Send(ctx, d)
}

// spotOrderTimeInForce returns the time in force a spot order type names; a plain limit or market order names none
func spotOrderTimeInForce(orderType string) order.TimeInForce {
	switch {
	case strings.HasSuffix(orderType, "-limit-maker"):
		return order.PostOnly
	case strings.HasSuffix(orderType, "-ioc"):
		return order.ImmediateOrCancel
	case strings.HasSuffix(orderType, "-fok"):
		return order.FillOrKill
	}
	return order.UnknownTIF
}

const (
	wsPrivatePath      = "/ws/v2"
	wsMyOrdersChannel  = "orders#*"
	wsMyTradesChannel  = "trade.clearing#*#1" // 0=Only trade events, 1=Trade and Cancellation events
	wsMyAccountChannel = "accounts.update#2"  // 0=Only balance, 1=Balance or Available, 2=Balance and Available when either change
	signatureVersion   = "2.1"
	wsRequestOp        = "req"
)

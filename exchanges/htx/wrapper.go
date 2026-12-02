package htx

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/config"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchange/order/limits"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/currencystate"
	"github.com/thrasher-corp/gocryptotrader/exchanges/deposit"
	"github.com/thrasher-corp/gocryptotrader/exchanges/fundingrate"
	"github.com/thrasher-corp/gocryptotrader/exchanges/futures"
	"github.com/thrasher-corp/gocryptotrader/exchanges/kline"
	"github.com/thrasher-corp/gocryptotrader/exchanges/margin"
	"github.com/thrasher-corp/gocryptotrader/exchanges/order"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/protocol"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/exchanges/ticker"
	"github.com/thrasher-corp/gocryptotrader/exchanges/trade"
	"github.com/thrasher-corp/gocryptotrader/log"
	"github.com/thrasher-corp/gocryptotrader/portfolio/withdraw"
	"github.com/thrasher-corp/gocryptotrader/types"
	"github.com/thrasher-corp/gocryptotrader/types/decimal"
)

// SetDefaults sets default values for the exchange
func (e *Exchange) SetDefaults() {
	e.Name = "HTX"
	e.Enabled = true
	e.Verbose = true
	e.API.CredentialsValidator.RequiresKey = true
	e.API.CredentialsValidator.RequiresSecret = true

	for _, a := range []asset.Item{asset.Spot, asset.CoinMarginedFutures, asset.USDTMarginedFutures, asset.Futures} {
		ps := currency.PairStore{
			AssetEnabled:  true,
			RequestFormat: &currency.PairFormat{Uppercase: true},
			ConfigFormat:  &currency.PairFormat{Uppercase: true, Delimiter: currency.DashDelimiter},
		}
		switch a {
		case asset.Spot:
			ps.RequestFormat.Uppercase = false
		case asset.CoinMarginedFutures, asset.USDTMarginedFutures:
			ps.RequestFormat.Delimiter = currency.DashDelimiter
		}
		if err := e.SetAssetPairStore(a, ps); err != nil {
			log.Errorf(log.ExchangeSys, "%s error storing %q default asset formats: %s", e.Name, a, err)
		}
	}

	e.Features = exchange.Features{
		TradingRequirements: protocol.TradingRequirements{
			SpotMarketBuyQuotation: true,
			SpotMarketSellBase:     true,
		},
		Supports: exchange.FeaturesSupported{
			REST:      true,
			Websocket: true,
			RESTCapabilities: protocol.Features{
				TickerFetching:                 true,
				TickerBatching:                 true,
				KlineFetching:                  true,
				TradeFetching:                  true,
				OrderbookFetching:              true,
				AutoPairUpdates:                true,
				AccountInfo:                    true,
				GetOrder:                       true,
				GetOrders:                      true,
				CancelOrders:                   true,
				CancelOrder:                    true,
				SubmitOrder:                    true,
				CryptoDeposit:                  true,
				CryptoWithdrawal:               true,
				TradeFee:                       true,
				MultiChainDeposits:             true,
				MultiChainWithdrawals:          true,
				HasAssetTypeAccountSegregation: true,
				FundingRateFetching:            true,
				PredictedFundingRate:           true,
			},
			WebsocketCapabilities: protocol.Features{
				KlineFetching:          true,
				OrderbookFetching:      true,
				TradeFetching:          true,
				SubmitOrder:            true,
				SubmitOrders:           true,
				CancelOrder:            true,
				Subscribe:              true,
				Unsubscribe:            true,
				AuthenticatedEndpoints: true,
				AccountInfo:            true,
				MessageCorrelation:     true,
				GetOrder:               true,
				GetOrders:              true,
				TickerFetching:         true,
			},
			WithdrawPermissions: exchange.AutoWithdrawCryptoWithSetup |
				exchange.NoFiatWithdrawals,
			Kline: kline.ExchangeCapabilitiesSupported{
				Intervals: true,
			},
			FuturesCapabilities: exchange.FuturesCapabilities{
				FundingRates: true,
				SupportedFundingRateFrequencies: map[kline.Interval]bool{
					kline.EightHour: true,
				},
				FundingRateBatching: map[asset.Item]bool{
					asset.CoinMarginedFutures: true,
					asset.USDTMarginedFutures: true,
				},
				OpenInterest: exchange.OpenInterestSupport{
					Supported:         true,
					SupportsRestBatch: true,
				},
			},
		},
		Enabled: exchange.FeaturesEnabled{
			AutoPairUpdates: true,
			Kline: kline.ExchangeCapabilitiesEnabled{
				Intervals: kline.DeployExchangeIntervals(
					kline.IntervalCapacity{Interval: kline.OneMin},
					kline.IntervalCapacity{Interval: kline.FiveMin},
					kline.IntervalCapacity{Interval: kline.FifteenMin},
					kline.IntervalCapacity{Interval: kline.ThirtyMin},
					kline.IntervalCapacity{Interval: kline.OneHour},
					kline.IntervalCapacity{Interval: kline.FourHour},
					kline.IntervalCapacity{Interval: kline.OneYear},
					// NOTE: The supported time intervals below are returned
					// offset to the Asia/Shanghai time zone. This may lead to
					// issues with candle quality and conversion as the
					// intervals may be broken up. The below intervals
					// are constructed from hourly candles.
					// kline.IntervalCapacity{Interval: kline.OneDay},
					// kline.IntervalCapacity{Interval: kline.OneWeek},
					// kline.IntervalCapacity{Interval: kline.OneMonth},
				),
				GlobalResultLimit: 2000,
			},
		},
		Subscriptions: append(defaultSubscriptions.Clone(), defaultFuturesSubscriptions.Clone()...),
	}

	var err error
	e.Requester, err = request.New(e.Name,
		common.NewHTTPClientWithTimeout(exchange.DefaultHTTPTimeout),
		request.WithLimiter(rateLimits))
	if err != nil {
		log.Errorln(log.ExchangeSys, err)
	}
	e.API.Endpoints = e.NewEndpoints()
	err = e.API.Endpoints.SetDefaultEndpoints(map[exchange.URL]string{
		exchange.RestSpot:                     htxAPIURL,
		exchange.RestFutures:                  htxFuturesURL,
		exchange.RestCoinMargined:             htxFuturesURL,
		exchange.RestUSDTMargined:             htxFuturesURL,
		exchange.WebsocketSpot:                wsSpotURL + wsPublicPath,
		exchange.WebsocketPrivate:             wsSpotURL + wsPrivatePath,
		exchange.WebsocketFutures:             wsFuturesURL,
		exchange.WebsocketFuturesPrivate:      wsFuturesPrivateURL,
		exchange.WebsocketCoinMargined:        wsCoinMarginedURL,
		exchange.WebsocketCoinMarginedPrivate: wsCoinMarginedPrivateURL,
		exchange.WebsocketUSDTMargined:        wsUSDTMarginedURL,
		exchange.WebsocketUSDTMarginedPrivate: wsUSDTMarginedPrivateURL,
		exchange.WebsocketTrade:               wsUSDTMarginedTradeURL,
	})
	if err != nil {
		log.Errorln(log.ExchangeSys, err)
	}
	e.Websocket = websocket.NewManager()
	e.WebsocketResponseMaxLimit = exchange.DefaultWebsocketResponseMaxLimit
	e.WebsocketResponseCheckTimeout = exchange.DefaultWebsocketResponseCheckTimeout
}

// Setup sets user configuration
func (e *Exchange) Setup(exch *config.Exchange) error {
	err := exch.Validate()
	if err != nil {
		return err
	}
	if !exch.Enabled {
		e.SetEnabled(false)
		return nil
	}
	err = e.SetupDefaults(exch)
	if err != nil {
		return err
	}

	if err := e.Websocket.Setup(&websocket.ManagerSetup{
		ExchangeConfig:               exch,
		Features:                     &e.Features.Supports.WebsocketCapabilities,
		UseMultiConnectionManagement: true,
	}); err != nil {
		return err
	}

	for _, ws := range []websocketEndpoint{
		{endpoint: exchange.WebsocketSpot, asset: asset.Spot},
		{endpoint: exchange.WebsocketPrivate, asset: asset.Spot, private: true},
		{endpoint: exchange.WebsocketFutures, asset: asset.Futures},
		{endpoint: exchange.WebsocketFuturesPrivate, asset: asset.Futures, private: true},
		{endpoint: exchange.WebsocketCoinMargined, asset: asset.CoinMarginedFutures},
		{endpoint: exchange.WebsocketCoinMarginedPrivate, asset: asset.CoinMarginedFutures, private: true},
		{endpoint: exchange.WebsocketUSDTMargined, asset: asset.USDTMarginedFutures},
		{endpoint: exchange.WebsocketUSDTMarginedPrivate, asset: asset.USDTMarginedFutures, private: true},
		{endpoint: exchange.WebsocketTrade, asset: asset.USDTMarginedFutures, private: true, trade: true},
	} {
		if ws.trade && !e.Websocket.CanUseAuthenticatedEndpoints() {
			continue
		}
		runningURL, err := e.API.Endpoints.GetURL(ws.endpoint)
		if err != nil {
			return err
		}
		rateLimitDuration := 20 * time.Millisecond
		if ws.private && ws.asset != asset.Spot {
			rateLimitDuration = 25 * time.Millisecond
		}
		if ws.trade {
			rateLimitDuration = 3 * time.Second / 24
		}
		setup := &websocket.ConnectionSetup{
			URL:                      runningURL,
			RateLimit:                request.NewWeightedRateLimitByDuration(rateLimitDuration),
			ResponseCheckTimeout:     exch.WebsocketResponseCheckTimeout,
			ResponseMaxLimit:         exch.WebsocketResponseMaxLimit,
			Connector:                e.wsConnect,
			Handler:                  e.wsHandleData,
			Subscriber:               e.subscribeConnection,
			Unsubscriber:             e.unsubscribeConnection,
			MessageFilter:            ws.endpoint,
			SubscriptionsNotRequired: ws.trade,
			GenerateSubscriptions: func(context.Context) (subscription.List, error) {
				if ws.trade {
					return nil, nil
				}
				return e.generateSubscriptionsForAsset(ws.asset, ws.private)
			},
		}
		if ws.private {
			if ws.asset == asset.Spot {
				setup.Authenticate = e.wsLogin
			} else {
				setup.Authenticate = e.wsFuturesLogin
			}
		}
		if ws.trade {
			// A logical subscription lets asset changes close and recreate the
			// request-only socket without sending a market subscription to HTX.
			setup.SubscriptionsNotRequired = false
			setup.Authenticated = true
			setup.GenerateSubscriptions = func(context.Context) (subscription.List, error) {
				if err := e.CurrencyPairs.IsAssetEnabled(asset.USDTMarginedFutures); err != nil {
					if errors.Is(err, asset.ErrNotEnabled) {
						return nil, nil
					}
					return nil, err
				}
				if !e.Websocket.CanUseAuthenticatedEndpoints() {
					return nil, nil
				}
				return subscription.List{{Enabled: true, Asset: asset.USDTMarginedFutures, Channel: "trade", Authenticated: true}}, nil
			}
			setup.Subscriber = func(_ context.Context, conn websocket.Connection, subs subscription.List) error {
				return e.Websocket.AddSuccessfulSubscriptions(conn, subs...)
			}
			setup.Unsubscriber = func(_ context.Context, conn websocket.Connection, subs subscription.List) error {
				return e.Websocket.RemoveSubscriptions(conn, subs...)
			}
		}
		if err := e.Websocket.SetupNewConnection(setup); err != nil {
			return err
		}
	}
	return nil
}

// FetchTradablePairs returns a list of the exchanges tradable pairs
func (e *Exchange) FetchTradablePairs(ctx context.Context, a asset.Item) (currency.Pairs, error) {
	if !e.SupportsAsset(a) {
		return nil, fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}

	var pairs []currency.Pair
	switch a {
	case asset.Spot:
		symbols, err := e.GetSymbols(ctx)
		if err != nil {
			return nil, err
		}

		pairs = make([]currency.Pair, 0, len(symbols))
		for x := range symbols {
			if symbols[x].State != "online" {
				continue
			}

			pair, err := currency.NewPairFromStrings(symbols[x].BaseCurrency.String(),
				symbols[x].QuoteCurrency.String())
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair)
		}
	case asset.CoinMarginedFutures:
		symbols, err := e.GetSwapMarkets(ctx, currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}

		pairs = make([]currency.Pair, 0, len(symbols))
		for z := range symbols {
			if symbols[z].ContractStatus != 1 {
				continue
			}
			pair, err := currency.NewPairFromString(symbols[z].ContractCode)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair)
		}
	case asset.USDTMarginedFutures:
		symbols, err := e.GetLinearSwapMarkets(ctx, &LinearSwapMarketsRequest{ContractType: contractTypeSwap, BusinessType: contractTypeSwap})
		if err != nil {
			return nil, err
		}

		pairs = make([]currency.Pair, 0, len(symbols))
		for z := range symbols {
			if symbols[z].ContractStatus != 1 {
				continue
			}
			pair, err := currency.NewPairFromString(symbols[z].ContractCode)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair)
		}
	case asset.Futures:
		contracts, err := e.FuturesGetContractInfo(ctx, currency.EMPTYCODE, "", currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}
		pairs = make([]currency.Pair, 0, len(contracts))
		for i := range contracts {
			if !slices.Contains(tradableDeliveryContractStatuses, contracts[i].ContractStatus) {
				continue
			}
			pair, err := currency.NewPairFromString(contracts[i].ContractCode)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, pair)
		}
		if err := e.cacheDeliveryAliases(contracts); err != nil {
			return nil, err
		}
	}
	return pairs, nil
}

// UpdateTradablePairs updates the exchanges available pairs and stores
// them in the exchanges config
func (e *Exchange) UpdateTradablePairs(ctx context.Context) error {
	assets := e.GetAssetTypes(false)
	for x := range assets {
		pairs, err := e.FetchTradablePairs(ctx, assets[x])
		if err != nil {
			return err
		}
		if err := e.UpdatePairs(pairs, assets[x], false); err != nil {
			return err
		}
	}
	return e.EnsureOnePairEnabled()
}

// UpdateCurrencyStates refreshes spot trading, deposit and withdrawal availability.
func (e *Exchange) UpdateCurrencyStates(ctx context.Context, a asset.Item) error {
	if a == asset.Futures || a == asset.CoinMarginedFutures || a == asset.USDTMarginedFutures {
		return fmt.Errorf("%w %v", common.ErrNotYetImplemented, a)
	}
	if a != asset.Spot {
		return fmt.Errorf("%w %v", asset.ErrNotSupported, a)
	}
	currencies, err := e.GetCurrenciesIncludingChains(ctx, currency.EMPTYCODE)
	if err != nil {
		return err
	}
	updates := make(map[currency.Code]currencystate.Options, len(currencies))
	for i := range currencies {
		var canDeposit, canWithdraw bool
		for j := range currencies[i].Chains {
			if currencies[i].Chains[j] == nil {
				continue
			}
			canDeposit = canDeposit || currencies[i].Chains[j].DepositStatus == "allowed"
			canWithdraw = canWithdraw || currencies[i].Chains[j].WithdrawStatus == "allowed"
		}
		updates[currencies[i].Currency] = currencystate.Options{
			Deposit:  new(canDeposit),
			Withdraw: new(canWithdraw),
			Trade:    new(currencies[i].InstrumentStatus == "normal"),
		}
	}
	return e.States.UpdateAll(a, updates)
}

// UpdateTickers updates the ticker for all currency pairs of a given asset type
func (e *Exchange) UpdateTickers(ctx context.Context, a asset.Item) error {
	var errs error
	switch a {
	case asset.Spot:
		ticks, err := e.GetTickers(ctx)
		if err != nil {
			return err
		}
		for i := range ticks.Tickers {
			var cp currency.Pair
			var enabled bool
			cp, enabled, err = e.MatchSymbolCheckEnabled(ticks.Tickers[i].Symbol, a, false)
			if err != nil {
				if !errors.Is(err, currency.ErrPairNotFound) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			if !enabled {
				continue
			}
			err = ticker.ProcessTicker(&ticker.Price{
				High:         ticks.Tickers[i].High,
				Low:          ticks.Tickers[i].Low,
				Bid:          ticks.Tickers[i].Bid,
				Ask:          ticks.Tickers[i].Ask,
				BaseVolume:   ticks.Tickers[i].Amount,
				QuoteVolume:  ticks.Tickers[i].Volume,
				Open:         ticks.Tickers[i].Open,
				Last:         ticks.Tickers[i].Close,
				Close:        ticks.Tickers[i].Close,
				BidSize:      ticks.Tickers[i].BidSize,
				AskSize:      ticks.Tickers[i].AskSize,
				Pair:         cp,
				ExchangeName: e.Name,
				AssetType:    a,
				LastUpdated:  ticks.Timestamp.Time(),
			})
			if err != nil {
				errs = common.AppendError(errs, err)
			}
		}
	case asset.CoinMarginedFutures:
		ticks, err := e.GetBatchCoinMarginSwapContracts(ctx)
		if err != nil {
			return err
		}
		for i := range ticks {
			var cp currency.Pair
			var enabled bool
			cp, enabled, err = e.MatchSymbolCheckEnabled(ticks[i].ContractCode, a, true)
			if err != nil {
				if !errors.Is(err, currency.ErrPairNotFound) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			if !enabled {
				continue
			}
			if len(ticks[i].Bid) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidBidData, cp))
				continue
			}
			if len(ticks[i].Ask) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidAskData, cp))
				continue
			}
			tt := ticks[i].Timestamp.Time()
			err = ticker.ProcessTicker(&ticker.Price{
				High:         ticks[i].High.Float64(),
				Low:          ticks[i].Low.Float64(),
				BaseVolume:   ticks[i].Amount.Float64(),
				QuoteVolume:  ticks[i].Volume.Float64(),
				Open:         ticks[i].Open.Float64(),
				Last:         ticks[i].Close.Float64(),
				Close:        ticks[i].Close.Float64(),
				Bid:          ticks[i].Bid[0],
				BidSize:      ticks[i].Bid[1],
				Ask:          ticks[i].Ask[0],
				AskSize:      ticks[i].Ask[1],
				Pair:         cp,
				ExchangeName: e.Name,
				AssetType:    a,
				LastUpdated:  tt,
			})
			if err != nil {
				errs = common.AppendError(errs, err)
			}
		}
	case asset.USDTMarginedFutures:
		ticks, err := e.GetBatchLinearSwapContracts(ctx)
		if err != nil {
			return err
		}
		for i := range ticks {
			cp, enabled, err := e.MatchSymbolCheckEnabled(ticks[i].ContractCode, a, true)
			if err != nil {
				if !errors.Is(err, currency.ErrPairNotFound) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			if !enabled {
				continue
			}
			if len(ticks[i].Bid) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidBidData, cp))
				continue
			}
			if len(ticks[i].Ask) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidAskData, cp))
				continue
			}
			err = ticker.ProcessTicker(&ticker.Price{
				High:         ticks[i].High.Float64(),
				Low:          ticks[i].Low.Float64(),
				BaseVolume:   ticks[i].Amount.Float64(),
				QuoteVolume:  ticks[i].Volume.Float64(),
				Open:         ticks[i].Open.Float64(),
				Last:         ticks[i].Close.Float64(),
				Close:        ticks[i].Close.Float64(),
				Bid:          ticks[i].Bid[0],
				BidSize:      ticks[i].Bid[1],
				Ask:          ticks[i].Ask[0],
				AskSize:      ticks[i].Ask[1],
				Pair:         cp,
				ExchangeName: e.Name,
				AssetType:    a,
				LastUpdated:  ticks[i].Timestamp.Time(),
			})
			if err != nil {
				errs = common.AppendError(errs, err)
			}
		}
	case asset.Futures:
		ticks := []FuturesBatchTickerResponse{}
		if futureTicks, err := e.GetBatchFuturesContracts(ctx); err != nil {
			errs = common.AppendError(errs, err)
		} else {
			ticks = append(ticks, futureTicks...)
		}
		for i := range ticks {
			var cp currency.Pair
			var enabled bool
			var err error
			if ticks[i].Symbol != "" {
				cp, err = currency.NewPairFromString(ticks[i].Symbol)
				if err == nil {
					cp, err = e.resolveDeliveryAlias(ctx, cp)
				}
				if err == nil {
					cp, enabled, err = e.MatchSymbolCheckEnabled(cp.String(), a, true)
				}
			} else {
				cp, enabled, err = e.MatchSymbolCheckEnabled(ticks[i].ContractCode, a, true)
			}
			if err != nil {
				if !errors.Is(err, currency.ErrPairNotFound) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			if !enabled {
				continue
			}
			if len(ticks[i].Bid) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidBidData, cp))
				continue
			}
			if len(ticks[i].Ask) < 2 {
				errs = common.AppendError(errs, fmt.Errorf("%w for %s", errInvalidAskData, cp))
				continue
			}
			err = ticker.ProcessTicker(&ticker.Price{
				High:         ticks[i].High.Float64(),
				Low:          ticks[i].Low.Float64(),
				BaseVolume:   ticks[i].Amount.Float64(),
				QuoteVolume:  ticks[i].Volume.Float64(),
				Open:         ticks[i].Open.Float64(),
				Last:         ticks[i].Close.Float64(),
				Close:        ticks[i].Close.Float64(),
				Bid:          ticks[i].Bid[0],
				BidSize:      ticks[i].Bid[1],
				Ask:          ticks[i].Ask[0],
				AskSize:      ticks[i].Ask[1],
				Pair:         cp,
				ExchangeName: e.Name,
				AssetType:    a,
				LastUpdated:  ticks[i].Timestamp.Time(),
			})
			if err != nil {
				errs = common.AppendError(errs, err)
			}
		}
	default:
		return fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}
	return errs
}

// bookLevel returns the price and size one side of a tick carries. HTX serves each side as a two
// element array and null when nothing rests there, so neither element can be indexed
// unconditionally, and a contract with an empty book still has a ticker to record
func bookLevel(level []float64) (price, size float64) {
	if len(level) > 0 {
		price = level[0]
	}
	if len(level) > 1 {
		size = level[1]
	}
	return price, size
}

// inverseContractQuoteVolume converts inverse contracts to their fixed quote-currency face value.
func (e *Exchange) inverseContractQuoteVolume(ctx context.Context, p currency.Pair, a asset.Item, contracts float64) (float64, error) {
	if contracts == 0 {
		return 0, nil
	}
	if a == asset.Futures {
		var err error
		if p, err = e.resolveDeliveryAlias(ctx, p.Upper()); err != nil {
			return 0, err
		}
	}
	k := key.NewExchangeAssetPair(e.Name, a, p)
	level, err := limits.GetOrderExecutionLimits(k)
	if err != nil {
		if err := e.UpdateOrderExecutionLimits(ctx, a); err != nil {
			return 0, err
		}
		level, err = limits.GetOrderExecutionLimits(k)
		if err != nil {
			return 0, err
		}
	}
	if level.MultiplierDecimal <= 0 {
		return 0, fmt.Errorf("%w: inverse contract multiplier must be positive", common.ErrInvalidResponse)
	}
	return contracts * level.MultiplierDecimal, nil
}

// UpdateTicker updates and returns the ticker for a currency pair
func (e *Exchange) UpdateTicker(ctx context.Context, p currency.Pair, a asset.Item) (*ticker.Price, error) {
	if p.IsEmpty() {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if !e.SupportsAsset(a) {
		return nil, fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}
	switch a {
	case asset.Spot:
		// the merged endpoint rather than the 24 hour summary, since the store overwrites a pair
		// wholesale and the summary carries no bid or ask for UpdateTickers' entry to keep
		tickerData, err := e.GetMarketDetailMerged(ctx, p)
		if err != nil {
			return nil, err
		}
		bid, bidSize := bookLevel(tickerData.Tick.Bid)
		ask, askSize := bookLevel(tickerData.Tick.Ask)
		if err := ticker.ProcessTicker(&ticker.Price{
			High:         tickerData.Tick.High,
			Low:          tickerData.Tick.Low,
			BaseVolume:   tickerData.Tick.Amount,
			QuoteVolume:  tickerData.Tick.Volume,
			Open:         tickerData.Tick.Open,
			Last:         tickerData.Tick.Close,
			Close:        tickerData.Tick.Close,
			Bid:          bid,
			BidSize:      bidSize,
			Ask:          ask,
			AskSize:      askSize,
			Pair:         p,
			ExchangeName: e.Name,
			AssetType:    asset.Spot,
			LastUpdated:  tickerData.Timestamp.Time(),
		}); err != nil {
			return nil, err
		}
	case asset.CoinMarginedFutures:
		marketData, err := e.GetSwapMarketOverview(ctx, p)
		if err != nil {
			return nil, err
		}
		if marketData == nil {
			return nil, errEmptyResult
		}
		bid, bidSize := bookLevel(marketData.Bid)
		ask, askSize := bookLevel(marketData.Ask)
		quoteVolume, err := e.inverseContractQuoteVolume(ctx, p, a, marketData.Volume.Float64())
		if err != nil {
			return nil, err
		}
		if err := ticker.ProcessTicker(&ticker.Price{
			High:        marketData.High.Float64(),
			Low:         marketData.Low.Float64(),
			BaseVolume:  marketData.Amount.Float64(),
			QuoteVolume: quoteVolume,
			Open:        marketData.Open.Float64(),
			Last:        marketData.Close.Float64(),
			Close:       marketData.Close.Float64(),
			Pair:        p, Bid: bid, BidSize: bidSize, Ask: ask, AskSize: askSize,
			ExchangeName: e.Name, AssetType: a, LastUpdated: marketData.Timestamp.Time(),
		}); err != nil {
			return nil, err
		}
	case asset.USDTMarginedFutures:
		marketData, err := e.GetLinearSwapMarketOverview(ctx, p)
		if err != nil {
			return nil, err
		}
		if marketData == nil {
			return nil, errEmptyResult
		}
		bid, bidSize := bookLevel(marketData.Bid)
		ask, askSize := bookLevel(marketData.Ask)
		// vol counts contracts on this endpoint, so it cannot supply quote volume.
		if err := ticker.ProcessTicker(&ticker.Price{
			High:        marketData.High.Float64(),
			Low:         marketData.Low.Float64(),
			BaseVolume:  marketData.Amount.Float64(),
			QuoteVolume: marketData.TradeTurnover.Float64(),
			Open:        marketData.Open.Float64(),
			Last:        marketData.Close.Float64(),
			Close:       marketData.Close.Float64(),
			Pair:        p, Bid: bid, BidSize: bidSize, Ask: ask, AskSize: askSize,
			ExchangeName: e.Name, AssetType: a, LastUpdated: marketData.Timestamp.Time(),
		}); err != nil {
			return nil, err
		}
	case asset.Futures:
		marketData, err := e.FuturesGetMarketOverview(ctx, p)
		if err != nil {
			return nil, err
		}
		bid, bidSize := bookLevel(marketData.Bid)
		ask, askSize := bookLevel(marketData.Ask)
		quoteVolume, err := e.inverseContractQuoteVolume(ctx, p, a, marketData.Volume.Float64())
		if err != nil {
			return nil, err
		}
		if err := ticker.ProcessTicker(&ticker.Price{
			High:        marketData.High.Float64(),
			Low:         marketData.Low.Float64(),
			BaseVolume:  marketData.Amount.Float64(),
			QuoteVolume: quoteVolume,
			Open:        marketData.Open.Float64(),
			Last:        marketData.Close.Float64(),
			Close:       marketData.Close.Float64(),
			Pair:        p, Bid: bid, BidSize: bidSize, Ask: ask, AskSize: askSize,
			ExchangeName: e.Name, AssetType: a, LastUpdated: marketData.Timestamp.Time(),
		}); err != nil {
			return nil, err
		}
	}
	return ticker.GetTicker(e.Name, p, a)
}

// UpdateOrderbook updates and returns the orderbook for a currency pair
func (e *Exchange) UpdateOrderbook(ctx context.Context, p currency.Pair, assetType asset.Item) (*orderbook.Book, error) {
	return e.UpdateOrderbookWithLimit(ctx, p, assetType, 0)
}

// UpdateOrderbookWithLimit updates and returns an orderbook capped to the requested depth.
func (e *Exchange) UpdateOrderbookWithLimit(ctx context.Context, p currency.Pair, assetType asset.Item, limit uint64) (*orderbook.Book, error) {
	if p.IsEmpty() {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if !assetType.IsValid() {
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, assetType)
	}
	book := &orderbook.Book{
		Exchange:          e.Name,
		Pair:              p,
		Asset:             assetType,
		ValidateOrderbook: e.ValidateOrderbook,
	}
	var err error
	switch assetType {
	case asset.Spot:
		var orderbookNew *OrderBookResponse
		orderbookNew, err = e.GetDepth(ctx,
			&OrderBookRequest{
				Symbol: p,
				Type:   OrderBookDepthTypeStep0,
			})
		if err != nil {
			return book, err
		}
		book.LastUpdated = orderbookNew.Timestamp.Time()

		book.Bids = make(orderbook.Levels, len(orderbookNew.Bids))
		for x := range orderbookNew.Bids {
			book.Bids[x] = orderbook.Level{
				Amount: orderbookNew.Bids[x][1],
				Price:  orderbookNew.Bids[x][0],
			}
		}
		book.Asks = make(orderbook.Levels, len(orderbookNew.Asks))
		for x := range orderbookNew.Asks {
			book.Asks[x] = orderbook.Level{
				Amount: orderbookNew.Asks[x][1],
				Price:  orderbookNew.Asks[x][0],
			}
		}

	case asset.Futures:
		var orderbookNew *FuturesMarketDepthResponse
		orderbookNew, err = e.FuturesGetMarketDepth(ctx, p, "step0")
		if err != nil {
			return book, err
		}
		book.LastUpdated = orderbookNew.Timestamp.Time()

		book.Asks = make(orderbook.Levels, len(orderbookNew.Asks))
		for x := range orderbookNew.Asks {
			book.Asks[x] = orderbook.Level{
				Amount: orderbookNew.Asks[x].Amount,
				Price:  orderbookNew.Asks[x].Price,
			}
		}
		book.Bids = make(orderbook.Levels, len(orderbookNew.Bids))
		for y := range orderbookNew.Bids {
			book.Bids[y] = orderbook.Level{
				Amount: orderbookNew.Bids[y].Amount,
				Price:  orderbookNew.Bids[y].Price,
			}
		}

	case asset.CoinMarginedFutures:
		var orderbookNew *SwapMarketDepthResponse
		orderbookNew, err = e.GetSwapMarketDepth(ctx, p, "step0")
		if err != nil {
			return book, err
		}
		if orderbookNew == nil {
			return book, errEmptyResult
		}
		book.LastUpdated = orderbookNew.Timestamp.Time()

		book.Asks = make(orderbook.Levels, len(orderbookNew.Asks))
		for x := range orderbookNew.Asks {
			book.Asks[x] = orderbook.Level{
				Amount: orderbookNew.Asks[x][1],
				Price:  orderbookNew.Asks[x][0],
			}
		}

		book.Bids = make(orderbook.Levels, len(orderbookNew.Bids))
		for y := range orderbookNew.Bids {
			book.Bids[y] = orderbook.Level{
				Amount: orderbookNew.Bids[y][1],
				Price:  orderbookNew.Bids[y][0],
			}
		}
	case asset.USDTMarginedFutures:
		var orderbookNew *LinearSwapMarketDepthResponse
		orderbookNew, err = e.GetLinearSwapMarketDepth(ctx, p, "step0")
		if err != nil {
			return book, err
		}
		if orderbookNew == nil {
			return book, errEmptyResult
		}
		book.LastUpdated = orderbookNew.Timestamp.Time()

		book.Asks = make(orderbook.Levels, len(orderbookNew.Asks))
		for x := range orderbookNew.Asks {
			book.Asks[x] = orderbook.Level{
				Amount: orderbookNew.Asks[x][1],
				Price:  orderbookNew.Asks[x][0],
			}
		}

		book.Bids = make(orderbook.Levels, len(orderbookNew.Bids))
		for y := range orderbookNew.Bids {
			book.Bids[y] = orderbook.Level{
				Amount: orderbookNew.Bids[y][1],
				Price:  orderbookNew.Bids[y][0],
			}
		}
	default:
		return book, fmt.Errorf("%w %v", asset.ErrNotSupported, assetType)
	}
	if limit != 0 {
		book.Asks = book.Asks[:min(uint64(len(book.Asks)), limit)]
		book.Bids = book.Bids[:min(uint64(len(book.Bids)), limit)]
	}
	err = book.Process()
	if err != nil {
		return book, err
	}
	return orderbook.Get(e.Name, p, assetType)
}

// GetAccountID returns the account ID for trades
func (e *Exchange) GetAccountID(ctx context.Context) ([]AccountResponse, error) {
	acc, err := e.GetAccounts(ctx)
	if err != nil {
		return nil, err
	}

	if len(acc) < 1 {
		return nil, errNoAccountReturned
	}

	return acc, nil
}

// UpdateAccountBalances retrieves currency balances
func (e *Exchange) UpdateAccountBalances(ctx context.Context, assetType asset.Item) (subAccts accounts.SubAccounts, err error) {
	switch assetType {
	case asset.Spot:
		resp, err := e.GetAccountID(ctx)
		if err != nil {
			return nil, err
		}
		subAccts = make(accounts.SubAccounts, 0, len(resp))
		for i := range resp {
			if resp[i].Type != "spot" {
				continue
			}
			a := accounts.NewSubAccount(assetType, strconv.FormatUint(resp[i].ID, 10))
			balances, err := e.GetAccountBalance(ctx, resp[i].ID)
			if err != nil {
				return nil, err
			}
			for j := range balances.Balances {
				amount := balances.Balances[j].Balance.Float64()
				code := balances.Balances[j].Currency.Upper()
				switch balances.Balances[j].Type {
				case "frozen":
					err = a.Balances.Add(code, accounts.Balance{Total: amount, Hold: amount})
				case "trade":
					err = a.Balances.Add(code, accounts.Balance{Total: amount, Free: amount})
				default:
					continue
				}
				if err != nil {
					return nil, err
				}
			}
			subAccts = subAccts.Merge(a)
		}
	case asset.CoinMarginedFutures:
		mainResp, err := e.GetSwapAccountInfo(ctx, currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}
		subAccts = accounts.SubAccounts{accounts.NewSubAccount(assetType, "")}
		for i := range mainResp {
			subAccts[0].Balances.Set(mainResp[i].Symbol, contractBalance(mainResp[i].MarginBalance, mainResp[i].MarginPosition, mainResp[i].MarginFrozen, mainResp[i].MarginAvailable))
		}
		subResp, err := e.GetSwapAllSubAccountAssets(ctx, currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}
		for i := range subResp {
			resp, err := e.GetSwapSubAccountAssets(ctx, currency.EMPTYPAIR, subResp[i].SubUID)
			if err != nil {
				return nil, err
			}
			a := accounts.NewSubAccount(assetType, strconv.FormatUint(subResp[i].SubUID, 10))
			for j := range resp {
				a.Balances.Set(resp[j].Symbol, contractBalance(resp[j].MarginBalance, resp[j].MarginPosition, resp[j].MarginFrozen, resp[j].MarginAvailable))
			}
			subAccts = subAccts.Merge(a)
		}
	case asset.USDTMarginedFutures:
		resp, err := e.GetV5AccountBalance(ctx)
		if err != nil {
			return nil, err
		}
		if resp == nil {
			return nil, errEmptyResult
		}
		subAccts = accounts.SubAccounts{accounts.NewSubAccount(assetType, "")}
		for i := range resp.Details {
			curr := resp.Details[i].Currency
			free := v5FreeMargin(&resp.Details[i])
			subAccts[0].Balances.Set(curr, accounts.Balance{
				Total: resp.Details[i].Equity.Float64() + resp.Details[i].IsolatedEquity.Float64(),
				Hold:  resp.Details[i].Equity.Float64() + resp.Details[i].IsolatedEquity.Float64() - free,
				Free:  free,
			})
		}
	case asset.Futures:
		mainResp, err := e.FuturesGetAccountInfo(ctx, currency.EMPTYCODE)
		if err != nil {
			return nil, err
		}
		subAccts = accounts.SubAccounts{accounts.NewSubAccount(assetType, "")}
		for i := range mainResp {
			subAccts[0].Balances.Set(mainResp[i].Symbol, contractBalance(mainResp[i].MarginBalance, mainResp[i].MarginPosition, mainResp[i].MarginFrozen, mainResp[i].MarginAvailable))
		}
		subResp, err := e.FuturesGetAllSubAccountAssets(ctx, currency.EMPTYCODE)
		if err != nil {
			return nil, err
		}
		for i := range subResp {
			a := accounts.NewSubAccount(assetType, strconv.FormatUint(subResp[i].SubUID, 10))
			resp, err := e.FuturesGetSingleSubAccountInfo(ctx, currency.EMPTYCODE, subResp[i].SubUID)
			if err != nil {
				return nil, err
			}
			for j := range resp {
				a.Balances.Set(resp[j].Symbol, contractBalance(resp[j].MarginBalance, resp[j].MarginPosition, resp[j].MarginFrozen, resp[j].MarginAvailable))
			}
			subAccts = subAccts.Merge(a)
		}
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, assetType)
	}
	return subAccts, e.Accounts.Save(ctx, subAccts, true)
}

// contractBalance converts a delivery or coin-margined account's margin fields; HTX's available margin excludes both
// the margin its positions hold and the margin frozen for open orders
func contractBalance(marginBalance, marginPosition, marginFrozen, marginAvailable float64) accounts.Balance {
	return accounts.Balance{Total: marginBalance, Hold: marginPosition + marginFrozen, Free: marginAvailable}
}

// GetAccountFundingHistory returns funding history, deposits and withdrawals.
func (e *Exchange) GetAccountFundingHistory(ctx context.Context) ([]exchange.FundingHistory, error) {
	deposits, err := e.SearchForExistedWithdrawsAndDeposits(ctx, &DepositWithdrawalHistoryRequest{Type: depositWithdrawalTypeDeposit, Direction: pageDirectionNext, Size: spotDepositWithdrawalHistoryLimit})
	if err != nil {
		return nil, err
	}
	withdrawals, err := e.SearchForExistedWithdrawsAndDeposits(ctx, &DepositWithdrawalHistoryRequest{Type: depositWithdrawalTypeWithdraw, Direction: pageDirectionNext, Size: spotDepositWithdrawalHistoryLimit})
	if err != nil {
		return nil, err
	}
	records := make([]exchange.FundingHistory, 0, len(deposits)+len(withdrawals))
	histories := make([]DepositWithdrawalResponse, len(deposits)+len(withdrawals))
	copy(histories, deposits)
	copy(histories[len(deposits):], withdrawals)
	for i := range histories {
		history := &histories[i]
		records = append(records, exchange.FundingHistory{
			ExchangeName:    e.Name,
			Status:          history.State,
			TransferID:      strconv.FormatUint(history.ID, 10),
			Description:     history.ErrorMessage,
			Timestamp:       history.CreatedAt.Time(),
			Currency:        history.Currency.Upper().String(),
			Amount:          history.Amount,
			Fee:             history.Fee,
			TransferType:    history.Type,
			CryptoToAddress: history.Address,
			CryptoTxID:      history.TransactionHash,
			CryptoChain:     history.Chain,
		})
	}
	return records, nil
}

// GetWithdrawalsHistory returns previous withdrawals data
func (e *Exchange) GetWithdrawalsHistory(ctx context.Context, c currency.Code, a asset.Item) ([]exchange.WithdrawalHistory, error) {
	if a != asset.Spot {
		return nil, fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}
	withdrawals, err := e.SearchForExistedWithdrawsAndDeposits(ctx, &DepositWithdrawalHistoryRequest{Currency: c, Type: depositWithdrawalTypeWithdraw, Direction: pageDirectionNext, Size: spotDepositWithdrawalHistoryLimit})
	if err != nil {
		return nil, err
	}
	resp := make([]exchange.WithdrawalHistory, len(withdrawals))
	for i := range withdrawals {
		resp[i] = exchange.WithdrawalHistory{
			Status:          withdrawals[i].State,
			TransferID:      strconv.FormatUint(withdrawals[i].ID, 10),
			Description:     withdrawals[i].ErrorMessage,
			Timestamp:       withdrawals[i].CreatedAt.Time(),
			Currency:        withdrawals[i].Currency.Upper().String(),
			Amount:          withdrawals[i].Amount,
			Fee:             withdrawals[i].Fee,
			TransferType:    withdrawals[i].Type,
			CryptoToAddress: withdrawals[i].Address,
			CryptoTxID:      withdrawals[i].TransactionHash,
			CryptoChain:     withdrawals[i].Chain,
		}
	}
	return resp, nil
}

// GetRecentTrades returns the most recent trades for a currency and asset
func (e *Exchange) GetRecentTrades(ctx context.Context, p currency.Pair, a asset.Item) ([]trade.Data, error) {
	var resp []trade.Data
	pFmt, err := e.GetPairFormat(a, true)
	if err != nil {
		return nil, err
	}

	p = p.Format(pFmt)
	switch a {
	case asset.Spot:
		var sTrades []TradesResponse
		sTrades, err = e.GetTradeHistory(ctx, p, 2000)
		if err != nil {
			return nil, err
		}
		for i := range sTrades {
			for j := range sTrades[i].Trades {
				var side order.Side
				side, err = order.StringToOrderSide(sTrades[i].Trades[j].Direction)
				if err != nil {
					return nil, err
				}
				resp = append(resp, trade.Data{
					Exchange:     e.Name,
					TID:          strconv.FormatUint(sTrades[i].Trades[j].TradeID, 10),
					CurrencyPair: p,
					AssetType:    a,
					Side:         side,
					Price:        sTrades[i].Trades[j].Price,
					Amount:       sTrades[i].Trades[j].Amount,
					Timestamp:    sTrades[i].Timestamp.Time(),
				})
			}
		}
	case asset.Futures:
		var fTrades []FuturesTradeBatchResponse
		fTrades, err = e.FuturesRequestPublicBatchTrades(ctx, p, 2000)
		if err != nil {
			return nil, err
		}
		for i := range fTrades {
			for j := range fTrades[i].Trades {
				var side order.Side
				if fTrades[i].Trades[j].Direction != "" {
					side, err = order.StringToOrderSide(fTrades[i].Trades[j].Direction)
					if err != nil {
						return nil, err
					}
				}
				resp = append(resp, trade.Data{
					Exchange:     e.Name,
					TID:          strconv.FormatUint(fTrades[i].Trades[j].ID, 10),
					CurrencyPair: p,
					AssetType:    a,
					Side:         side,
					Price:        fTrades[i].Trades[j].Price.Float64(),
					Amount:       fTrades[i].Trades[j].Quantity.Float64(),
					Timestamp:    fTrades[i].Trades[j].Timestamp.Time(),
				})
			}
		}
	case asset.CoinMarginedFutures:
		var batches []SwapTradeBatchResponse
		batches, err = e.GetBatchTrades(ctx, p, 2000)
		if err != nil {
			return nil, err
		}
		for _, batch := range batches {
			for _, execution := range batch.Data {
				var side order.Side
				if execution.Direction != "" {
					side, err = order.StringToOrderSide(execution.Direction)
					if err != nil {
						return nil, err
					}
				}
				resp = append(resp, trade.Data{
					Exchange:     e.Name,
					TID:          strconv.FormatUint(execution.ID, 10),
					CurrencyPair: p,
					AssetType:    a,
					Side:         side,
					Price:        execution.Price,
					Amount:       execution.Quantity,
					Timestamp:    execution.Timestamp.Time(),
				})
			}
		}
	case asset.USDTMarginedFutures:
		var batches []LinearSwapTradeBatchResponse
		batches, err = e.GetLinearSwapBatchTrades(ctx, p, 2000)
		if err != nil {
			return nil, err
		}
		for _, batch := range batches {
			for _, execution := range batch.Data {
				var side order.Side
				if execution.Direction != "" {
					side, err = order.StringToOrderSide(execution.Direction)
					if err != nil {
						return nil, err
					}
				}
				resp = append(resp, trade.Data{
					Exchange:     e.Name,
					TID:          strconv.FormatUint(execution.ID, 10),
					CurrencyPair: p,
					AssetType:    a,
					Side:         side,
					Price:        execution.Price,
					Amount:       execution.Quantity,
					Timestamp:    execution.Timestamp.Time(),
				})
			}
		}
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, a)
	}

	err = e.AddTradesToBuffer(resp...)
	if err != nil {
		return nil, err
	}

	trade.SortByDate(resp)
	return resp, nil
}

// GetHistoricTrades returns historic trade data within the timeframe provided
func (e *Exchange) GetHistoricTrades(_ context.Context, _ currency.Pair, _ asset.Item, _, _ time.Time) ([]trade.Data, error) {
	return nil, common.ErrFunctionNotSupported
}

// getV5PositionModeName returns the current position mode required when placing V5 orders.
// getV5PositionModeName returns the request's API key's position mode, reading it from HTX only when it isn't cached
func (e *Exchange) getV5PositionModeName(ctx context.Context) (string, error) {
	if mode, ok := e.cachedPositionMode(ctx); ok {
		return mode, nil
	}
	mode, err := e.GetV5PositionMode(ctx)
	if err != nil {
		return "", err
	}
	if mode == nil || mode.PositionMode == "" {
		return "", errEmptyResult
	}
	switch mode.PositionMode {
	case "single_side", "dual_side":
		e.cachePositionMode(ctx, mode.PositionMode)
		return mode.PositionMode, nil
	default:
		return "", fmt.Errorf("%w %q", errInvalidPositionMode, mode.PositionMode)
	}
}

// formatV5OrderRequest maps the generic order model to HTX's current position and margin modes.
func (e *Exchange) formatV5OrderRequest(s *order.Submit, positionMode string) (*V5OrderRequest, error) {
	if s == nil {
		return nil, order.ErrSubmissionIsNil
	}
	if s.Pair.IsEmpty() {
		return nil, currency.ErrCurrencyPairEmpty
	}
	formattedPair, err := e.FormatSymbol(s.Pair, asset.USDTMarginedFutures)
	if err != nil {
		return nil, err
	}
	req := &V5OrderRequest{
		ContractCode:  formattedPair,
		MarginMode:    marginModeCross,
		PositionSide:  "both",
		ClientOrderID: s.ClientOrderID,
		Volume:        types.Number(s.Amount),
		TimeInForce:   "gtc",
	}
	switch s.MarginType {
	case margin.Unset, margin.Multi:
	case margin.Isolated:
		req.MarginMode = marginModeIsolated
	default:
		return nil, fmt.Errorf("%w %v", margin.ErrMarginTypeUnsupported, s.MarginType)
	}
	switch {
	case s.Side.IsLong():
		req.Side = directionBuy
		if positionMode == "dual_side" {
			req.PositionSide = "long"
			if s.ReduceOnly {
				req.PositionSide = "short"
			}
		}
	case s.Side.IsShort():
		req.Side = directionSell
		if positionMode == "dual_side" {
			req.PositionSide = "short"
			if s.ReduceOnly {
				req.PositionSide = "long"
			}
		}
	default:
		return nil, order.ErrSideIsInvalid
	}
	switch s.Type {
	case order.Market:
		req.Type = "market"
	case order.Limit:
		req.Type = orderPriceTypeLimit
		req.Price = types.Number(s.Price)
	default:
		return nil, fmt.Errorf("%w %v", order.ErrUnsupportedOrderType, s.Type)
	}
	switch s.TimeInForce {
	case order.UnknownTIF, order.GoodTillCancel:
	case order.PostOnly, order.GoodTillCancel | order.PostOnly:
		if s.Type != order.Limit {
			return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
		}
		req.Type = orderPriceTypePostOnly
	case order.ImmediateOrCancel:
		req.TimeInForce = orderTimeInForceIOC
	case order.FillOrKill:
		req.TimeInForce = orderTimeInForceFOK
	default:
		return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
	}
	if s.ReduceOnly {
		req.ReduceOnly = 1
	}
	return req, nil
}

// SubmitOrder submits a new order
func (e *Exchange) SubmitOrder(ctx context.Context, s *order.Submit) (*order.SubmitResponse, error) {
	if err := s.Validate(e.GetTradingRequirements()); err != nil {
		return nil, err
	}

	var orderID, clientOrderID string
	switch s.AssetType {
	case asset.Spot:
		accountID, err := strconv.ParseUint(s.ClientID, 10, 64)
		if err != nil {
			return nil, err
		}
		direction := directionBuy
		if s.Side.IsShort() {
			direction = directionSell
		}
		params := SpotOrderRequest{
			AccountID:     accountID,
			ClientOrderID: s.ClientOrderID,
			Amount:        s.GetTradeAmount(e.GetTradingRequirements()),
			Source:        "api",
			Symbol:        s.Pair,
		}
		switch s.Type {
		case order.Market:
			if s.TimeInForce != order.UnknownTIF && s.TimeInForce != order.GoodTillCancel {
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
			params.Type = SpotOrderType(direction + "-market")
		case order.Limit:
			params.Price = s.Price
			switch s.TimeInForce {
			case order.UnknownTIF, order.GoodTillCancel:
				params.Type = SpotOrderType(direction + "-limit")
			case order.PostOnly, order.GoodTillCancel | order.PostOnly:
				params.Type = SpotOrderType(direction + "-limit-maker")
			case order.ImmediateOrCancel:
				params.Type = SpotOrderType(direction + "-ioc")
			case order.FillOrKill:
				params.Type = SpotOrderType(direction + "-limit-fok")
			default:
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
		default:
			return nil, fmt.Errorf("%w %v", order.ErrUnsupportedOrderType, s.Type)
		}
		response, err := e.SpotNewOrder(ctx, &params)
		if err != nil {
			return nil, err
		}
		orderID = strconv.FormatUint(response, 10)

	case asset.CoinMarginedFutures:
		var oDirection string
		switch {
		case s.Side.IsLong():
			oDirection = directionBuy
		case s.Side.IsShort():
			oDirection = directionSell
		}
		var oType string
		switch s.Type {
		case order.Market:
			// https://huobiapi.github.io/docs/dm/v1/en/#order-and-trade
			// At present, HTX Futures does not support unlimited slippage market price when placing an order.
			// To increase the probability of a transaction, users can choose to place an order based on BBO price (opponent),
			// optimal 5 (optimal_5), optimal 10 (optimal_10), optimal 20 (optimal_20), among which the success probability of
			// optimal 20 is the largest, while the slippage always is the largest as well.
			//
			// It is important to note that the above methods will not guarantee the order to be fully-filled
			// The exchange will obtain the optimal N price when the order is placed
			oType = orderPriceTypeOptimal20
			switch s.TimeInForce {
			case order.UnknownTIF, order.GoodTillCancel:
			case order.ImmediateOrCancel:
				oType = orderPriceTypeOptimal20IOC
			case order.FillOrKill:
				oType = orderPriceTypeOptimal20FOK
			default:
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
		case order.Limit:
			oType = orderPriceTypeLimit
			switch s.TimeInForce {
			case order.UnknownTIF, order.GoodTillCancel:
			case order.PostOnly, order.GoodTillCancel | order.PostOnly:
				oType = orderPriceTypePostOnly
			case order.ImmediateOrCancel:
				oType = orderTimeInForceIOC
			case order.FillOrKill:
				oType = orderTimeInForceFOK
			default:
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
		default:
			return nil, fmt.Errorf("%w %v", order.ErrUnsupportedOrderType, s.Type)
		}
		offset := "open"
		if s.ReduceOnly {
			offset = orderOffsetClose
		}
		orderResp, err := e.PlaceSwapOrders(ctx, &SwapOrderRequest{
			ContractCode:   s.Pair,
			ClientOrderID:  s.ClientOrderID,
			Direction:      oDirection,
			Offset:         offset,
			OrderPriceType: oType,
			Price:          s.Price,
			Volume:         s.Amount,
			LeverageRate:   s.Leverage,
		})
		if err != nil {
			return nil, err
		}
		if orderResp == nil {
			return nil, errEmptyResult
		}
		orderID = orderResp.OrderIDString
	case asset.USDTMarginedFutures:
		if err := e.acquirePositionModeForSubmission(ctx); err != nil {
			return nil, err
		}
		// Keep this submission counted through mode lookup and acknowledgement processing.
		// On every return, including errors, release only its count so other submissions still block mode changes.
		defer e.positionModeState.Add(-1)
		positionMode, err := e.getV5PositionModeName(ctx)
		if err != nil {
			return nil, err
		}
		v5Req, err := e.formatV5OrderRequest(s, positionMode)
		if err != nil {
			return nil, err
		}
		orderResp, err := e.PlaceV5Order(ctx, v5Req)
		if err != nil {
			e.forgetPositionMode(ctx)
			return nil, err
		}
		if orderResp == nil {
			return nil, errEmptyResult
		}
		orderID, clientOrderID = orderResp.OrderID, orderResp.ClientOrderID
	case asset.Futures:
		var oDirection string
		switch {
		case s.Side.IsLong():
			oDirection = directionBuy
		case s.Side.IsShort():
			oDirection = directionSell
		}
		var oType string
		switch s.Type {
		case order.Market:
			// https://huobiapi.github.io/docs/dm/v1/en/#order-and-trade
			// At present, HTX Futures does not support unlimited slippage market price when placing an order.
			// To increase the probability of a transaction, users can choose to place an order based on BBO price (opponent),
			// optimal 5 (optimal_5), optimal 10 (optimal_10), optimal 20 (optimal_20), among which the success probability of
			// optimal 20 is the largest, while the slippage always is the largest as well.
			//
			// It is important to note that the above methods will not guarantee the order to be fully-filled
			// The exchange will obtain the optimal N price when the order is placed
			oType = orderPriceTypeOptimal20
			switch s.TimeInForce {
			case order.UnknownTIF, order.GoodTillCancel:
			case order.ImmediateOrCancel:
				oType = orderPriceTypeOptimal20IOC
			case order.FillOrKill:
				oType = orderPriceTypeOptimal20FOK
			default:
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
		case order.Limit:
			oType = orderPriceTypeLimit
			switch s.TimeInForce {
			case order.UnknownTIF, order.GoodTillCancel:
			case order.PostOnly, order.GoodTillCancel | order.PostOnly:
				oType = orderPriceTypePostOnly
			case order.ImmediateOrCancel:
				oType = orderTimeInForceIOC
			case order.FillOrKill:
				oType = orderTimeInForceFOK
			default:
				return nil, fmt.Errorf("%w %v", order.ErrUnsupportedTimeInForce, s.TimeInForce)
			}
		default:
			return nil, fmt.Errorf("%w %v", order.ErrUnsupportedOrderType, s.Type)
		}
		offset := "open"
		if s.ReduceOnly {
			offset = orderOffsetClose
		}
		if math.IsNaN(s.Leverage) || math.IsInf(s.Leverage, 0) || s.Leverage < 0 || s.Leverage >= math.Exp2(64) || math.Trunc(s.Leverage) != s.Leverage {
			return nil, errInvalidLeverage
		}
		o, err := e.FuturesOrder(ctx, &FuturesOrderRequest{
			ContractCode:   s.Pair,
			ClientOrderID:  s.ClientOrderID,
			Direction:      oDirection,
			Offset:         offset,
			OrderPriceType: oType,
			Price:          s.Price,
			Volume:         s.Amount,
			LeverageRate:   uint64(s.Leverage),
		})
		if err != nil {
			return nil, err
		}
		orderID = o.OrderIDString
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, s.AssetType)
	}
	resp, err := s.DeriveSubmitResponse(orderID)
	if err != nil {
		return nil, err
	}
	if clientOrderID != "" {
		resp.ClientOrderID = clientOrderID
	}
	resp.Status = order.New
	return resp, nil
}

// ModifyOrder modifies an existing order
func (e *Exchange) ModifyOrder(context.Context, *order.Modify) (*order.ModifyResponse, error) {
	return nil, common.ErrFunctionNotSupported
}

// checkWebsocketTradeAsset returns nil for USDT-margined orders, the only ones traded here over the websocket; HTX
// also trades spot, coin-margined and delivery orders over websocket connections this package does not implement
func checkWebsocketTradeAsset(a asset.Item) error {
	switch a {
	case asset.USDTMarginedFutures:
		return nil
	case asset.Spot, asset.CoinMarginedFutures, asset.Futures:
		return fmt.Errorf("%w: %s orders over HTX's websocket", common.ErrNotYetImplemented, a)
	}
	return fmt.Errorf("%w %v", asset.ErrNotSupported, a)
}

// WebsocketSubmitOrder submits a USDT-margined order through HTX's V5 trade connection.
func (e *Exchange) WebsocketSubmitOrder(ctx context.Context, s *order.Submit) (*order.SubmitResponse, error) {
	if err := s.Validate(e.GetTradingRequirements()); err != nil {
		return nil, err
	}
	if err := checkWebsocketTradeAsset(s.AssetType); err != nil {
		return nil, err
	}
	if !e.Websocket.CanUseAuthenticatedEndpoints() {
		return nil, request.ErrAuthRequestFailed
	}
	if err := e.acquirePositionModeForSubmission(ctx); err != nil {
		return nil, err
	}
	// Keep this submission counted through mode lookup and acknowledgement processing.
	// On every return, including errors, release only its count so other submissions still block mode changes.
	defer e.positionModeState.Add(-1)
	positionMode, err := e.getV5PositionModeName(ctx)
	if err != nil {
		return nil, err
	}
	req, err := e.formatV5OrderRequest(s, positionMode)
	if err != nil {
		return nil, err
	}
	orderResp, err := e.WebsocketPlaceV5Order(ctx, req)
	if err != nil {
		e.forgetPositionMode(ctx)
		return nil, err
	}
	if orderResp == nil {
		return nil, errEmptyResult
	}
	if orderResp.Acknowledgement.Code != 0 && orderResp.Acknowledgement.Code != 200 {
		e.forgetPositionMode(ctx)
		return nil, fmt.Errorf("%d: %w: %s", orderResp.Acknowledgement.Code, errAPIResponse, orderResp.Acknowledgement.Message)
	}
	resp, err := s.DeriveSubmitResponse(orderResp.Acknowledgement.OrderID)
	if err != nil {
		return nil, err
	}
	if orderResp.Acknowledgement.ClientOrderID != "" {
		resp.ClientOrderID = orderResp.Acknowledgement.ClientOrderID
	}
	resp.Status = order.New
	return resp, nil
}

// WebsocketSubmitOrders submits USDT-margined orders through HTX's V5 trade connection.
func (e *Exchange) WebsocketSubmitOrders(ctx context.Context, orders []*order.Submit) ([]*order.SubmitResponse, error) {
	if len(orders) == 0 {
		return nil, common.ErrEmptyParams
	}
	requests := make([]*V5OrderRequest, len(orders))
	for i := range orders {
		if err := orders[i].Validate(e.GetTradingRequirements()); err != nil {
			return nil, err
		}
		if err := checkWebsocketTradeAsset(orders[i].AssetType); err != nil {
			return nil, err
		}
	}
	if !e.Websocket.CanUseAuthenticatedEndpoints() {
		return nil, request.ErrAuthRequestFailed
	}
	if err := e.acquirePositionModeForSubmission(ctx); err != nil {
		return nil, err
	}
	// Count the whole batch once through mode lookup and acknowledgement processing.
	// On every return, including errors, release only its count so other submissions still block mode changes.
	defer e.positionModeState.Add(-1)
	positionMode, err := e.getV5PositionModeName(ctx)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		requests[i], err = e.formatV5OrderRequest(orders[i], positionMode)
		if err != nil {
			return nil, err
		}
	}
	orderResp, err := e.WebsocketPlaceV5BatchOrders(ctx, requests)
	if err != nil {
		e.forgetPositionMode(ctx)
		return nil, err
	}
	if orderResp == nil {
		return nil, errEmptyResult
	}
	if len(orderResp.Acknowledgements) != len(orders) {
		return nil, fmt.Errorf("%w: got %d, expected %d", errUnexpectedBatchResponseCount, len(orderResp.Acknowledgements), len(orders))
	}
	responses := make([]*order.SubmitResponse, len(orders))
	for i := range orders {
		if orderResp.Acknowledgements[i].Code != 0 && orderResp.Acknowledgements[i].Code != 200 {
			e.forgetPositionMode(ctx)
			responses[i] = &order.SubmitResponse{
				Exchange:        e.Name,
				ClientOrderID:   orderResp.Acknowledgements[i].ClientOrderID,
				SubmissionError: fmt.Errorf("%d: %w: %s", orderResp.Acknowledgements[i].Code, errAPIResponse, orderResp.Acknowledgements[i].Message),
			}
			continue
		}
		responses[i], err = orders[i].DeriveSubmitResponse(orderResp.Acknowledgements[i].OrderID)
		if err != nil {
			return nil, err
		}
		if orderResp.Acknowledgements[i].ClientOrderID != "" {
			responses[i].ClientOrderID = orderResp.Acknowledgements[i].ClientOrderID
		}
		responses[i].Status = order.New
	}
	return responses, nil
}

// WebsocketCancelOrder cancels a USDT-margined order through HTX's V5 trade connection.
func (e *Exchange) WebsocketCancelOrder(ctx context.Context, ord *order.Cancel) error {
	if ord == nil {
		return order.ErrCancelOrderIsNil
	}
	if err := ord.Validate(ord.PairAssetRequired()); err != nil {
		return err
	}
	if err := checkWebsocketTradeAsset(ord.AssetType); err != nil {
		return err
	}
	if ord.OrderID == "" && ord.ClientOrderID == "" {
		return order.ErrOrderIDNotSet
	}
	if !e.Websocket.CanUseAuthenticatedEndpoints() {
		return request.ErrAuthRequestFailed
	}
	formattedPair, err := e.FormatSymbol(ord.Pair, asset.USDTMarginedFutures)
	if err != nil {
		return err
	}
	resp, err := e.WebsocketCancelV5Order(ctx, &V5CancelOrderRequest{
		ContractCode:  formattedPair,
		OrderID:       ord.OrderID,
		ClientOrderID: ord.ClientOrderID,
	})
	if err != nil {
		return err
	}
	if resp == nil {
		return errEmptyResult
	}
	if resp.Acknowledgement.Code != 0 && resp.Acknowledgement.Code != 200 {
		return fmt.Errorf("%d: %w: %s", resp.Acknowledgement.Code, errAPIResponse, resp.Acknowledgement.Message)
	}
	return nil
}

// CancelOrder cancels an order by its corresponding ID number
func (e *Exchange) CancelOrder(ctx context.Context, o *order.Cancel) error {
	if o == nil {
		return order.ErrCancelOrderIsNil
	}
	if err := o.Validate(o.PairAssetRequired()); err != nil {
		return err
	}
	if o.OrderID == "" && o.ClientOrderID == "" {
		return order.ErrOrderIDNotSet
	}
	clientOrderID := o.ClientOrderID
	if o.OrderID != "" {
		clientOrderID = ""
	}
	var err error
	var successes string
	switch o.AssetType {
	case asset.Spot:
		if o.OrderID == "" {
			var cancelledOrders *CancelOrderBatchResponse
			cancelledOrders, err = e.CancelOrderBatch(ctx, nil, []string{o.ClientOrderID})
			if err != nil {
				return err
			}
			if cancelledOrders == nil {
				return errEmptyResult
			}
			for i := range cancelledOrders.Failed {
				if cancelledOrders.Failed[i].ClientOrderID == o.ClientOrderID {
					return fmt.Errorf("failed to cancel client order %s: %w: %s", o.ClientOrderID, errAPIResponse, cancelledOrders.Failed[i].ErrorMessage)
				}
			}
			if !slices.Contains(cancelledOrders.Success, o.ClientOrderID) {
				return errEmptyResult
			}
			return nil
		}
		var orderIDInt uint64
		orderIDInt, err = strconv.ParseUint(o.OrderID, 10, 64)
		if err != nil {
			return err
		}
		_, err = e.CancelExistingOrder(ctx, orderIDInt)
	case asset.CoinMarginedFutures:
		result, cancelErr := e.CancelSwapOrder(ctx, o.OrderID, clientOrderID, o.Pair)
		if cancelErr != nil {
			return cancelErr
		}
		if result == nil {
			return errEmptyResult
		}
		if len(result.Errors) != 0 {
			failure := result.Errors[0]
			return fmt.Errorf("%w: order %s code %d: %s", errAPIResponse, failure.OrderID, failure.ErrorCode, failure.ErrorMessage)
		}
		successes = result.Successes
	case asset.USDTMarginedFutures:
		cancelledOrder, err := e.CancelV5Order(ctx, o.Pair, o.OrderID, clientOrderID)
		if err != nil {
			return err
		}
		if cancelledOrder == nil {
			return errEmptyResult
		}
		if cancelledOrder.Code != 0 && cancelledOrder.Code != 200 {
			return fmt.Errorf("%d: %w: %s", cancelledOrder.Code, errAPIResponse, cancelledOrder.Message)
		}
	case asset.Futures:
		result, cancelErr := e.FuturesCancelOrder(ctx, o.Pair.Base, o.OrderID, clientOrderID)
		if cancelErr != nil {
			return cancelErr
		}
		if len(result.Errors) != 0 {
			failure := result.Errors[0]
			return fmt.Errorf("%w: order %d code %d: %s", errAPIResponse, failure.OrderID, failure.ErrorCode, failure.ErrorMessage)
		}
		successes = result.Successes
	default:
		return fmt.Errorf("%w %v", asset.ErrNotSupported, o.AssetType)
	}
	if o.AssetType == asset.Futures || o.AssetType == asset.CoinMarginedFutures {
		identifier := o.OrderID
		if identifier == "" {
			identifier = o.ClientOrderID
		}
		if !slices.Contains(strings.Split(successes, ","), identifier) {
			return fmt.Errorf("%w: cancellation response missing identifier %s", common.ErrInvalidResponse, identifier)
		}
	}
	return err
}

// recordBatchCancelStatus records an order's batch cancellation result under HTX's order ID, and under its client
// order ID when the batch named it; the first result recorded for an ID stands, and an order ID equal to a requested
// client order ID is not recorded, so one order's result cannot overwrite another's
func recordBatchCancelStatus(status map[string]string, orderID, clientOrderID, result string, requestedClientIDs []string) {
	if orderID != "" && !slices.Contains(requestedClientIDs, orderID) {
		if _, recorded := status[orderID]; !recorded {
			status[orderID] = result
		}
	}
	if clientOrderID != "" && slices.Contains(requestedClientIDs, clientOrderID) {
		if _, recorded := status[clientOrderID]; !recorded {
			status[clientOrderID] = result
		}
	}
}

// CancelBatchOrders cancels an orders by their corresponding ID numbers
func (e *Exchange) CancelBatchOrders(ctx context.Context, o []order.Cancel) (*order.CancelBatchResponse, error) {
	if len(o) == 0 {
		return nil, order.ErrCancelOrderIsNil
	}
	item := o[0].AssetType
	pair := o[0].Pair
	ids := make([]string, 0, len(o))
	clientIDs := make([]string, 0, len(o))
	for i := range o {
		if o[i].AssetType != item {
			return nil, fmt.Errorf("%w: %v and %v", errBatchAssetMismatch, item, o[i].AssetType)
		}
		if item != asset.Spot && !o[i].Pair.Equal(pair) {
			return nil, fmt.Errorf("%w: %s and %s", errBatchPairMismatch, pair, o[i].Pair)
		}
		switch {
		case o[i].ClientOrderID != "":
			clientIDs = append(clientIDs, o[i].ClientOrderID)
		case o[i].OrderID != "":
			ids = append(ids, o[i].OrderID)
		default:
			return nil, order.ErrOrderIDNotSet
		}
	}
	if len(ids) != 0 && len(clientIDs) != 0 {
		return nil, errMixedOrderIdentifiers
	}
	resp := &order.CancelBatchResponse{Status: make(map[string]string)}
	switch item {
	case asset.Spot:
		cancelledOrders, err := e.CancelOrderBatch(ctx, ids, clientIDs)
		if err != nil {
			return nil, err
		}
		if cancelledOrders == nil {
			return nil, errEmptyResult
		}
		for _, id := range cancelledOrders.Success {
			resp.Status[id] = htxStatusSuccess
		}
		for i := range cancelledOrders.Failed {
			row := &cancelledOrders.Failed[i]
			recordBatchCancelStatus(resp.Status, row.OrderID, row.ClientOrderID, row.ErrorMessage, clientIDs)
		}
	case asset.CoinMarginedFutures:
		if pair.IsEmpty() {
			return nil, currency.ErrCurrencyPairEmpty
		}
		cancelledOrders, err := e.CancelSwapOrder(ctx, strings.Join(ids, ","), strings.Join(clientIDs, ","), pair)
		if err != nil {
			return nil, err
		}
		if cancelledOrders == nil {
			return nil, errEmptyResult
		}
		for id := range strings.SplitSeq(cancelledOrders.Successes, ",") {
			if id != "" {
				resp.Status[id] = htxStatusSuccess
			}
		}
		for i := range cancelledOrders.Errors {
			row := &cancelledOrders.Errors[i]
			resp.Status[row.OrderID] = row.ErrorMessage
		}
	case asset.USDTMarginedFutures:
		if pair.IsEmpty() {
			return nil, currency.ErrCurrencyPairEmpty
		}
		formattedPair, err := e.FormatSymbol(pair, item)
		if err != nil {
			return nil, err
		}
		cancelledOrders, err := e.CancelV5BatchOrders(ctx, &V5CancelBatchOrdersRequest{ContractCode: formattedPair, OrderIDs: ids, ClientOrderIDs: clientIDs})
		if err != nil {
			return nil, err
		}
		if cancelledOrders == nil {
			return nil, errEmptyResult
		}
		for i := range cancelledOrders {
			row := &cancelledOrders[i]
			status := htxStatusSuccess
			if row.Code != 0 && row.Code != 200 {
				status = row.Message
			}
			recordBatchCancelStatus(resp.Status, row.OrderID, row.ClientOrderID, status, clientIDs)
		}
	case asset.Futures:
		if pair.IsEmpty() {
			return nil, currency.ErrCurrencyPairEmpty
		}
		cancelledOrders, err := e.FuturesCancelOrder(ctx, pair.Base, strings.Join(ids, ","), strings.Join(clientIDs, ","))
		if err != nil {
			return nil, err
		}
		for id := range strings.SplitSeq(cancelledOrders.Successes, ",") {
			if id != "" {
				resp.Status[id] = htxStatusSuccess
			}
		}
		for i := range cancelledOrders.Errors {
			row := &cancelledOrders.Errors[i]
			resp.Status[strconv.FormatUint(row.OrderID, 10)] = row.ErrorMessage
		}
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, item)
	}
	return resp, nil
}

// CancelAllOrders cancels all orders associated with a currency pair
func (e *Exchange) CancelAllOrders(ctx context.Context, orderCancellation *order.Cancel) (order.CancelAllResponse, error) {
	if err := orderCancellation.Validate(); err != nil {
		return order.CancelAllResponse{}, err
	}
	var cancelAllOrdersResponse order.CancelAllResponse
	cancelAllOrdersResponse.Status = make(map[string]string)
	var errs error
	switch orderCancellation.AssetType {
	case asset.Spot:
		pairs := currency.Pairs{orderCancellation.Pair}
		if orderCancellation.Pair.IsEmpty() {
			var err error
			pairs, err = e.GetEnabledPairs(asset.Spot)
			if err != nil {
				return cancelAllOrdersResponse, err
			}
		}
		for i := range pairs {
			errs = common.AppendError(errs, e.cancelAllSpotOrders(ctx, orderCancellation.AccountID, pairs[i]))
		}
	case asset.CoinMarginedFutures:
		direction, err := cancelAllDirection(orderCancellation.Side)
		if err != nil {
			return cancelAllOrdersResponse, err
		}
		pairs := currency.Pairs{orderCancellation.Pair}
		if orderCancellation.Pair.IsEmpty() {
			if pairs, err = e.GetEnabledPairs(asset.CoinMarginedFutures); err != nil {
				return cancelAllOrdersResponse, err
			}
		}
		for i := range pairs {
			a, err := e.CancelAllSwapOrders(ctx, pairs[i], direction, "")
			if err != nil {
				if !isAPIErrorCode(err, contractNoCancellableOrders) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			if a == nil {
				errs = common.AppendError(errs, errEmptyResult)
				continue
			}
			for id := range strings.SplitSeq(a.Successes, ",") {
				if id != "" {
					cancelAllOrdersResponse.Status[id] = htxStatusSuccess
				}
			}
			for y := range a.Errors {
				cancelAllOrdersResponse.Status[a.Errors[y].OrderID] = "fail: " + a.Errors[y].ErrorMessage
			}
		}
	case asset.USDTMarginedFutures:
		side, err := cancelAllDirection(orderCancellation.Side)
		if err != nil {
			return cancelAllOrdersResponse, err
		}
		pairs := currency.Pairs{orderCancellation.Pair}
		if orderCancellation.Pair.IsEmpty() {
			if pairs, err = e.GetEnabledPairs(asset.USDTMarginedFutures); err != nil {
				return cancelAllOrdersResponse, err
			}
		}
		for i := range pairs {
			a, err := e.CancelAllV5Orders(ctx, pairs[i], side, "")
			if err != nil {
				errs = common.AppendError(errs, err)
				continue
			}
			if a == nil {
				errs = common.AppendError(errs, errEmptyResult)
				continue
			}
			for j := range a {
				accepted := a[j].Code == 0 || a[j].Code == 200
				switch {
				case a[j].OrderID != "" && accepted:
					cancelAllOrdersResponse.Status[a[j].OrderID] = htxStatusSuccess
				case a[j].OrderID != "":
					cancelAllOrdersResponse.Status[a[j].OrderID] = a[j].Message
				case !accepted:
					// Status is keyed by order ID; a client order ID could name another order there
					errs = common.AppendError(errs, fmt.Errorf("%w: %s: %d %s", errOrderCancellationFailed, pairs[i], a[j].Code, a[j].Message))
				}
			}
		}
	case asset.Futures:
		direction, err := cancelAllDirection(orderCancellation.Side)
		if err != nil {
			return cancelAllOrdersResponse, err
		}
		pairs := currency.Pairs{orderCancellation.Pair}
		if orderCancellation.Pair.IsEmpty() {
			if pairs, err = e.GetEnabledPairs(asset.Futures); err != nil {
				return cancelAllOrdersResponse, err
			}
		}
		for i := range pairs {
			a, err := e.FuturesCancelAllOrders(ctx, &FuturesCancelAllOrdersRequest{Symbol: pairs[i].Base, ContractCode: pairs[i], Direction: direction})
			if err != nil {
				if !isAPIErrorCode(err, contractNoCancellableOrders) {
					errs = common.AppendError(errs, err)
				}
				continue
			}
			for id := range strings.SplitSeq(a.Successes, ",") {
				if id != "" {
					cancelAllOrdersResponse.Status[id] = htxStatusSuccess
				}
			}
			for y := range a.Errors {
				cancelAllOrdersResponse.Status[strconv.FormatUint(a.Errors[y].OrderID, 10)] = "fail: " + a.Errors[y].ErrorMessage
			}
		}
	default:
		return cancelAllOrdersResponse, fmt.Errorf("%w %v", asset.ErrNotSupported, orderCancellation.AssetType)
	}
	return cancelAllOrdersResponse, errs
}

// contractOrder holds the fields HTX's coin-margined and delivery order replies share
type contractOrder struct {
	orderID           string
	clientOrderID     uint64
	contractCode      string
	direction         string
	offset            string
	orderPriceType    string
	status            uint64
	leverage          uint64
	price             float64
	volume            float64
	tradeVolume       float64
	tradeTurnover     float64
	tradeAveragePrice float64
	fee               float64
	feeAsset          currency.Code
	created, updated  time.Time
}

// contractOrderDetail converts a coin-margined or delivery order; volumes count contracts, the turnover is in USD as
// each contract's face value is, and HTX reports fees as negative amounts
func (e *Exchange) contractOrderDetail(a asset.Item, o *contractOrder) (order.Detail, error) {
	vars, err := compatibleVars(o.direction, o.orderPriceType, o.status)
	if err != nil {
		return order.Detail{}, err
	}
	pair, err := currency.NewPairFromString(o.contractCode)
	if err != nil {
		return order.Detail{}, err
	}
	d := order.Detail{
		Exchange:             e.Name,
		AssetType:            a,
		Pair:                 pair,
		OrderID:              o.orderID,
		TimeInForce:          vars.TimeInForce,
		Side:                 vars.Side,
		Type:                 vars.OrderType,
		Status:               vars.Status,
		ReduceOnly:           o.offset == orderOffsetClose,
		Leverage:             float64(o.leverage),
		Price:                o.price,
		Amount:               o.volume,
		ExecutedAmount:       o.tradeVolume,
		RemainingAmount:      o.volume - o.tradeVolume,
		AverageExecutedPrice: o.tradeAveragePrice,
		Cost:                 o.tradeTurnover,
		CostAsset:            currency.USD,
		Fee:                  -o.fee,
		FeeAsset:             o.feeAsset,
		Date:                 o.created,
		LastUpdated:          o.updated,
	}
	if o.clientOrderID != 0 {
		d.ClientOrderID = strconv.FormatUint(o.clientOrderID, 10)
	}
	return d, nil
}

// contractNoCancellableOrders is the error code HTX's contract endpoints return to a cancel-all finding no open orders
const contractNoCancellableOrders = "1051"

// cancelAllDirection returns the order side HTX's cancel-all endpoints take; empty cancels both sides
func cancelAllDirection(side order.Side) (string, error) {
	switch {
	case side == order.UnknownSide, side == order.AnySide:
		return "", nil
	case side.IsLong():
		return directionBuy, nil
	case side.IsShort():
		return directionSell, nil
	}
	return "", fmt.Errorf("%w: %s", order.ErrSideIsInvalid, side)
}

// cancelAllSpotOrders cancels a pair's open spot orders, which HTX cancels up to 100 a request; a request cancelling
// nothing, or leaving the same next open order as the last, stops it rather than repeating it
func (e *Exchange) cancelAllSpotOrders(ctx context.Context, accountID string, pair currency.Pair) error {
	var previousNextID int64
	for {
		result, err := e.CancelOpenOrdersBatch(ctx, accountID, pair)
		if err != nil {
			return err
		}
		if result.NextID == -1 {
			return nil
		}
		if result.SuccessCount == 0 || result.NextID == previousNextID {
			return fmt.Errorf("%w: %s open orders from %d remain uncancelled", errOrderCancellationFailed, pair, result.NextID)
		}
		previousNextID = result.NextID
	}
}

// v5FreeMargin derives free cross margin from fields shared by HTX REST balances and account pushes.
func v5FreeMargin(data *V5CurrencyBalance) float64 {
	return data.Available.Float64() + data.ProfitUnreal.Float64() - data.InitialMargin.Float64()
}

// formatV5OrderDetail converts V5 REST and websocket responses into the canonical order type.
func (e *Exchange) formatV5OrderDetail(data *V5OrderResponse, item asset.Item) (order.Detail, error) {
	if data == nil {
		return order.Detail{}, common.ErrNilPointer
	}
	side, err := order.StringToOrderSide(data.Side)
	if err != nil {
		return order.Detail{}, err
	}
	orderType := order.Limit
	timeInForce := order.UnknownTIF
	if data.Type == orderPriceTypePostOnly {
		timeInForce = order.PostOnly
	} else {
		orderType, err = order.StringToOrderType(data.Type)
		if err != nil {
			return order.Detail{}, err
		}
	}
	status, err := order.StringToOrderStatus(string(data.State))
	if err != nil {
		return order.Detail{}, err
	}
	if timeInForce == order.UnknownTIF {
		if strings.EqualFold(data.TimeInForce, "rpi") {
			// RPI liquidity can only rest on the book for retail takers.
			timeInForce = order.PostOnly
		} else if timeInForce, err = order.StringToTimeInForce(data.TimeInForce); err != nil {
			return order.Detail{}, err
		}
	}
	marginType, err := margin.StringToMarginType(data.MarginMode)
	if err != nil {
		return order.Detail{}, err
	}
	pair, err := currency.NewPairFromString(data.ContractCode)
	if err != nil {
		return order.Detail{}, err
	}
	detail := order.Detail{
		Exchange:             e.Name,
		OrderID:              data.OrderID,
		ClientOrderID:        data.ClientOrderID,
		Pair:                 pair,
		Type:                 orderType,
		Side:                 side,
		TimeInForce:          timeInForce,
		Date:                 data.CreatedTime.Time(),
		LastUpdated:          data.UpdatedTime.Time(),
		Status:               status,
		Price:                data.Price.Float64(),
		Amount:               data.Volume.Float64(),
		ExecutedAmount:       data.TradeVolume.Float64(),
		RemainingAmount:      data.Volume.Float64() - data.TradeVolume.Float64(),
		Cost:                 data.TradeTurnover.Float64(),
		CostAsset:            currency.USDT,
		AverageExecutedPrice: data.TradeAveragePrice.Float64(),
		Fee:                  -data.Fee.Float64(),
		FeeAsset:             currency.USDT,
		Leverage:             data.LeverageRate.Float64(),
		ReduceOnly:           data.ReduceOnly.Bool(),
		AssetType:            item,
		MarginType:           marginType,
	}
	detail.InferCostsAndTimes()
	return detail, nil
}

// GetOrderInfo returns order information based on order ID
func (e *Exchange) GetOrderInfo(ctx context.Context, orderID string, pair currency.Pair, assetType asset.Item) (*order.Detail, error) {
	if orderID == "" {
		return nil, order.ErrOrderIDNotSet
	}
	if pair.IsEmpty() {
		return nil, currency.ErrCurrencyPairEmpty
	}
	if err := e.CurrencyPairs.IsAssetEnabled(assetType); err != nil {
		return nil, err
	}

	var orderDetail order.Detail
	switch assetType {
	case asset.Spot:
		oID, err := strconv.ParseUint(orderID, 10, 64)
		if err != nil {
			return nil, err
		}
		resp, err := e.GetOrder(ctx, oID)
		if err != nil {
			return nil, err
		}
		if resp.ID == 0 {
			return nil, fmt.Errorf("%s - order not found for orderid %s", e.Name, orderID)
		}
		responseID := strconv.FormatUint(resp.ID, 10)
		if responseID != orderID {
			return nil, fmt.Errorf("%s - GetOrderInfo order ID mismatch; expected %s, received %s", e.Name, orderID, responseID)
		}
		if !strings.Contains(resp.Type, "-") {
			return nil, fmt.Errorf("%w %q", errInvalidOrderPriceType, resp.Type)
		}
		orderSide, err := stringToOrderSide(resp.Type)
		if err != nil {
			return nil, err
		}
		orderType, err := stringToOrderType(resp.Type)
		if err != nil {
			return nil, err
		}
		timeInForce := order.UnknownTIF
		switch {
		case strings.Contains(resp.Type, "maker"):
			timeInForce = order.PostOnly
		case strings.HasSuffix(resp.Type, "-fok"):
			timeInForce = order.FillOrKill
		case strings.HasSuffix(resp.Type, "-ioc"):
			timeInForce = order.ImmediateOrCancel
		}
		orderStatus, err := spotOrderStatus(resp.State)
		if err != nil {
			return nil, err
		}
		p, err := e.MatchSymbolWithAvailablePairs(resp.Symbol, asset.Spot, false)
		if err != nil {
			return nil, err
		}
		orderDetail = order.Detail{
			Exchange:      e.Name,
			OrderID:       orderID,
			ClientOrderID: resp.ClientOrderID,
			AccountID:     strconv.FormatUint(resp.AccountID, 10),
			Pair:          p,
			Type:          orderType,
			Side:          orderSide,
			TimeInForce:   timeInForce,
			Date:          resp.CreatedAt.Time(),
			Status:        orderStatus,
			Price:         resp.Price.Float64(),
			Fee:           cmp.Or(resp.FieldFees, resp.FilledFees).Float64(),
			AssetType:     asset.Spot,
		}
		setSpotOrderAmounts(&orderDetail, resp.Type, resp.Amount.Float64(), cmp.Or(resp.FieldAmount, resp.FilledAmount).Float64(), cmp.Or(resp.FieldCashAmount, resp.FilledCashAmount).Float64())
	case asset.CoinMarginedFutures:
		orderInfo, err := e.GetSwapOrderInfo(ctx, pair, orderID, "")
		if err != nil {
			return nil, err
		}
		if len(orderInfo) == 0 {
			return nil, errEmptyResult
		}
		data := orderInfo[0]
		orderVars, err := compatibleVars(data.Direction, data.OrderPriceType, data.Status)
		if err != nil {
			return nil, err
		}
		orderDetail = order.Detail{
			Exchange:             e.Name,
			OrderID:              data.OrderIDString,
			Pair:                 pair,
			Type:                 orderVars.OrderType,
			Side:                 orderVars.Side,
			TimeInForce:          orderVars.TimeInForce,
			Date:                 data.CreatedAt.Time(),
			Status:               orderVars.Status,
			Price:                data.Price,
			Amount:               data.Volume,
			ExecutedAmount:       data.TradeVolume,
			RemainingAmount:      data.Volume - data.TradeVolume,
			Cost:                 data.TradeTurnover,
			AverageExecutedPrice: data.TradeAveragePrice,
			Fee:                  -data.Fee,
			FeeAsset:             data.FeeAsset,
			Leverage:             float64(data.LeverageRate),
			ReduceOnly:           data.Offset == orderOffsetClose,
			AssetType:            assetType,
			MarginType:           margin.Isolated,
		}
		if orderDetail.OrderID == "" {
			orderDetail.OrderID = strconv.FormatUint(data.OrderID, 10)
		}
		if orderDetail.OrderID != orderID {
			return nil, fmt.Errorf("GetOrderInfo order ID mismatch: expected %s, received %s", orderID, orderDetail.OrderID)
		}
		if data.ClientOrderID != 0 {
			orderDetail.ClientOrderID = strconv.FormatUint(data.ClientOrderID, 10)
		}
		if !data.CancelledAt.Time().IsZero() {
			orderDetail.CloseTime = data.CancelledAt.Time()
		}
		orderDetail.InferCostsAndTimes()
	case asset.USDTMarginedFutures:
		var orderInfo *V5OrderResponse
		var lookupErr error
		for _, marginMode := range []string{marginModeCross, marginModeIsolated} {
			var err error
			orderInfo, err = e.GetV5Order(ctx, &V5OrderInfoRequest{ContractCode: pair, MarginMode: marginMode, OrderID: orderID})
			if err != nil {
				lookupErr = common.AppendError(lookupErr, fmt.Errorf("%s margin order lookup: %w", marginMode, err))
				continue
			}
			if orderInfo != nil && orderInfo.OrderID != "" {
				break
			}
		}
		if orderInfo == nil || orderInfo.OrderID == "" {
			if lookupErr != nil {
				return nil, lookupErr
			}
			return nil, errEmptyResult
		}
		var err error
		orderDetail, err = e.formatV5OrderDetail(orderInfo, assetType)
		if err != nil {
			return nil, err
		}
		if orderDetail.OrderID != orderID {
			return nil, fmt.Errorf("GetOrderInfo order ID mismatch: expected %s, received %s", orderID, orderDetail.OrderID)
		}
	case asset.Futures:
		orderInfo, err := e.FuturesGetOrderInfo(ctx, pair.Base, "", orderID)
		if err != nil {
			return nil, err
		}
		if len(orderInfo) == 0 {
			return nil, errEmptyResult
		}
		data := orderInfo[0]
		orderVars, err := compatibleVars(data.Direction, data.OrderPriceType, data.Status)
		if err != nil {
			return nil, err
		}
		orderDetail = order.Detail{
			Exchange:             e.Name,
			OrderID:              data.OrderIDString,
			Pair:                 pair,
			Type:                 orderVars.OrderType,
			Side:                 orderVars.Side,
			TimeInForce:          orderVars.TimeInForce,
			Date:                 data.CreatedAt.Time(),
			Status:               orderVars.Status,
			Price:                data.Price,
			Amount:               data.Volume,
			ExecutedAmount:       data.TradeVolume,
			RemainingAmount:      data.Volume - data.TradeVolume,
			Cost:                 data.TradeTurnover,
			CostAsset:            currency.USD,
			AverageExecutedPrice: data.TradeAveragePrice,
			Fee:                  -data.Fee,
			FeeAsset:             data.FeeAsset,
			Leverage:             float64(data.LeverageRate),
			ReduceOnly:           data.Offset == orderOffsetClose,
			AssetType:            assetType,
			MarginType:           margin.Isolated,
		}
		if orderDetail.OrderID == "" {
			orderDetail.OrderID = strconv.FormatUint(data.OrderID, 10)
		}
		if orderDetail.OrderID != orderID {
			return nil, fmt.Errorf("GetOrderInfo order ID mismatch: expected %s, received %s", orderID, orderDetail.OrderID)
		}
		if data.ClientOrderID != 0 {
			orderDetail.ClientOrderID = strconv.FormatUint(data.ClientOrderID, 10)
		}
		if !data.CanceledAt.Time().IsZero() {
			orderDetail.CloseTime = data.CanceledAt.Time()
		}
		orderDetail.InferCostsAndTimes()
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, assetType)
	}
	return &orderDetail, nil
}

// GetDepositAddress returns a deposit address for a specified currency
func (e *Exchange) GetDepositAddress(ctx context.Context, cryptocurrency currency.Code, _, chain string) (*deposit.Address, error) {
	resp, err := e.QueryDepositAddress(ctx, cryptocurrency)
	if err != nil {
		return nil, err
	}

	for x := range resp {
		if chain != "" && strings.EqualFold(resp[x].Chain, chain) {
			return &deposit.Address{
				Address: resp[x].Address,
				Tag:     resp[x].AddressTag,
			}, nil
		} else if chain == "" && strings.EqualFold(resp[x].Currency.String(), cryptocurrency.String()) {
			return &deposit.Address{
				Address: resp[x].Address,
				Tag:     resp[x].AddressTag,
			}, nil
		}
	}
	return nil, errDepositAddressNotFound
}

// WithdrawCryptocurrencyFunds returns a withdrawal ID when a withdrawal is
// submitted
func (e *Exchange) WithdrawCryptocurrencyFunds(ctx context.Context, withdrawRequest *withdraw.Request) (*withdraw.ExchangeResponse, error) {
	if err := withdrawRequest.Validate(); err != nil {
		return nil, err
	}
	resp, err := e.Withdraw(ctx, &WithdrawRequest{
		Currency:   withdrawRequest.Currency,
		Address:    withdrawRequest.Crypto.Address,
		AddressTag: withdrawRequest.Crypto.AddressTag,
		Chain:      withdrawRequest.Crypto.Chain,
		Amount:     withdrawRequest.Amount,
		Fee:        withdrawRequest.Crypto.FeeAmount,
	})
	if err != nil {
		return nil, err
	}
	return &withdraw.ExchangeResponse{
		ID: strconv.FormatUint(resp, 10),
	}, err
}

// WithdrawFiatFunds returns a withdrawal ID when a
// withdrawal is submitted
func (e *Exchange) WithdrawFiatFunds(_ context.Context, _ *withdraw.Request) (*withdraw.ExchangeResponse, error) {
	return nil, common.ErrFunctionNotSupported
}

// WithdrawFiatFundsToInternationalBank returns a withdrawal ID when a
// withdrawal is submitted
func (e *Exchange) WithdrawFiatFundsToInternationalBank(_ context.Context, _ *withdraw.Request) (*withdraw.ExchangeResponse, error) {
	return nil, common.ErrFunctionNotSupported
}

// GetFeeByType returns an estimate of fee based on type of transaction
func (e *Exchange) GetFeeByType(ctx context.Context, feeBuilder *exchange.FeeBuilder) (float64, error) {
	if feeBuilder == nil {
		return 0, fmt.Errorf("%T %w", feeBuilder, common.ErrNilPointer)
	}
	if !e.AreCredentialsValid(ctx) && // Todo check connection status
		feeBuilder.FeeType == exchange.CryptocurrencyTradeFee {
		feeBuilder.FeeType = exchange.OfflineTradeFee
	}
	return e.GetFee(feeBuilder)
}

// GetActiveOrders retrieves any orders that are active/open
func (e *Exchange) GetActiveOrders(ctx context.Context, req *order.MultiOrderRequest) (order.FilteredOrders, error) {
	err := req.Validate()
	if err != nil {
		return nil, err
	}
	var orders []order.Detail
	switch req.AssetType {
	case asset.Spot:
		if len(req.Pairs) == 0 {
			return nil, errCurrencyNotSupplied
		}
		side := ""
		if req.Side == order.Buy || req.Side == order.Sell {
			side = req.Side.Lower()
		}
		creds, err := e.GetCredentials(ctx)
		if err != nil {
			return nil, err
		}
		for i := range req.Pairs {
			resp, err := e.GetOpenOrders(ctx, &OpenOrdersRequest{
				Symbol:    req.Pairs[i],
				AccountID: creds.ClientID,
				Side:      side,
				Size:      500,
			})
			if err != nil {
				return nil, err
			}
			for x := range resp {
				orderDetail := order.Detail{
					OrderID:       strconv.FormatUint(resp[x].ID, 10),
					ClientOrderID: resp[x].ClientOrderID,
					Price:         resp[x].Price.Float64(),
					Pair:          req.Pairs[i],
					AssetType:     asset.Spot,
					Exchange:      e.Name,
					Date:          resp[x].CreatedAt.Time(),
					AccountID:     strconv.FormatUint(resp[x].AccountID, 10),
					Fee:           resp[x].FilledFees.Float64(),
				}
				setSpotOrderAmounts(&orderDetail, resp[x].Type, resp[x].Amount.Float64(), resp[x].FilledAmount.Float64(), resp[x].FilledCashAmount.Float64())
				setOrderSideStatusAndType(resp[x].State, resp[x].Type, &orderDetail)
				orderDetail.InferCostsAndTimes()
				orders = append(orders, orderDetail)
			}
		}
	case asset.CoinMarginedFutures:
		pairs := req.Pairs
		if len(pairs) == 0 {
			// HTX returns every contract's open orders when the request names none
			pairs = currency.Pairs{currency.EMPTYPAIR}
		}
		for x := range pairs {
			for currentPage := uint64(1); ; currentPage++ {
				openOrders, err := e.GetSwapOpenOrders(ctx, pairs[x], currentPage, 50)
				if err != nil {
					return nil, err
				}
				if openOrders == nil {
					return nil, errEmptyResult
				}

				for i := range openOrders.Orders {
					o := &openOrders.Orders[i]
					detail, err := e.contractOrderDetail(req.AssetType, &contractOrder{
						orderID: o.OrderIDString, clientOrderID: o.ClientOrderID, contractCode: o.ContractCode,
						direction: o.Direction, offset: o.Offset, orderPriceType: o.OrderPriceType, status: o.Status,
						leverage: o.LeverageRate, price: o.Price, volume: o.Volume, tradeVolume: o.TradeVolume,
						tradeTurnover: o.TradeTurnover, tradeAveragePrice: o.TradeAveragePrice, fee: o.Fee, feeAsset: o.FeeAsset,
						created: o.CreatedAt.Time(), updated: o.UpdateTime.Time(),
					})
					if err != nil {
						return nil, err
					}
					orders = append(orders, detail)
				}
				if openOrders.TotalPage == 0 || currentPage >= openOrders.TotalPage {
					break
				}
			}
		}
	case asset.USDTMarginedFutures:
		marginModes := []string{marginModeCross, marginModeIsolated}
		switch req.MarginType {
		case margin.Unset:
		case margin.Multi:
			marginModes = marginModes[:1]
		case margin.Isolated:
			marginModes = marginModes[1:]
		default:
			return nil, fmt.Errorf("%w %v", margin.ErrMarginTypeUnsupported, req.MarginType)
		}
		pairs := req.Pairs
		if len(pairs) == 0 {
			// Omitting contract_code asks HTX for orders across all contracts.
			pairs = currency.Pairs{currency.EMPTYPAIR}
		}
		for _, pair := range pairs {
			for _, marginMode := range marginModes {
				var from uint64
				for {
					openOrders, err := e.GetV5OpenOrders(ctx, &V5OpenOrdersRequest{ContractCode: pair, MarginMode: marginMode, From: from, Limit: 100, Direction: pageDirectionNext})
					if err != nil {
						return nil, err
					}
					if openOrders == nil {
						return nil, errEmptyResult
					}
					for y := range openOrders {
						detail, err := e.formatV5OrderDetail(&openOrders[y], req.AssetType)
						if err != nil {
							return nil, err
						}
						orders = append(orders, detail)
					}
					if len(openOrders) < 100 {
						break
					}
					cursor := openOrders[len(openOrders)-1].ID
					if cursor == "" {
						cursor = openOrders[len(openOrders)-1].OrderID
					}
					next, err := strconv.ParseUint(cursor, 10, 64)
					if err != nil {
						return nil, fmt.Errorf("invalid HTX order cursor %q: %w", cursor, err)
					}
					if next == from {
						break
					}
					from = next
				}
			}
		}
	case asset.Futures:
		// HTX returns every underlying's open orders when the request names none
		symbols := []currency.Code{currency.EMPTYCODE}
		if len(req.Pairs) != 0 {
			symbols = symbols[:0]
			for x := range req.Pairs {
				if !slices.ContainsFunc(symbols, req.Pairs[x].Base.Equal) {
					symbols = append(symbols, req.Pairs[x].Base)
				}
			}
		}
		for x := range symbols {
			for currentPage := uint64(1); ; currentPage++ {
				openOrders, err := e.FuturesGetOpenOrders(ctx, symbols[x], currentPage, 50)
				if err != nil {
					return nil, err
				}
				for i := range openOrders.Orders {
					o := &openOrders.Orders[i]
					detail, err := e.contractOrderDetail(req.AssetType, &contractOrder{
						orderID: o.OrderIDString, clientOrderID: o.ClientOrderID, contractCode: o.ContractCode,
						direction: o.Direction, offset: o.Offset, orderPriceType: o.OrderPriceType, status: o.Status,
						leverage: o.LeverageRate, price: o.Price, volume: o.Volume, tradeVolume: o.TradeVolume,
						tradeTurnover: o.TradeTurnover, tradeAveragePrice: o.TradeAveragePrice, fee: o.Fee, feeAsset: o.FeeAsset,
						created: o.CreatedAt.Time(), updated: o.UpdateTime.Time(),
					})
					if err != nil {
						return nil, err
					}
					orders = append(orders, detail)
				}
				if openOrders.TotalPage == 0 || currentPage >= openOrders.TotalPage {
					break
				}
			}
		}
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, req.AssetType)
	}
	return req.Filter(e.Name, orders), nil
}

type orderHistoryWindow struct {
	start time.Time
	end   time.Time
}

func getOrderHistoryWindows(startTime, endTime time.Time, maxRange time.Duration) ([]orderHistoryWindow, error) {
	if startTime.IsZero() && endTime.IsZero() {
		return []orderHistoryWindow{{}}, nil
	}
	if startTime.IsZero() || endTime.IsZero() {
		return nil, errInvalidCreateDate
	}
	if err := common.StartEndTimeCheck(startTime, endTime); err != nil {
		return nil, err
	}
	if endTime.Sub(startTime) > maxRange {
		return nil, errInvalidCreateDate
	}
	windows := make([]orderHistoryWindow, 0, int(endTime.Sub(startTime)/(48*time.Hour))+1)
	for startTime.Before(endTime) {
		windowEnd := startTime.Add(48 * time.Hour)
		if windowEnd.After(endTime) {
			windowEnd = endTime
		}
		windows = append(windows, orderHistoryWindow{start: startTime, end: windowEnd})
		startTime = windowEnd
	}
	return windows, nil
}

// GetOrderHistory retrieves account order information
// Can Limit response to specific order status
func (e *Exchange) GetOrderHistory(ctx context.Context, req *order.MultiOrderRequest) (order.FilteredOrders, error) {
	err := req.Validate()
	if err != nil {
		return nil, err
	}
	var orders []order.Detail
	switch req.AssetType {
	case asset.Spot:
		if len(req.Pairs) == 0 {
			return nil, errCurrencyNotSupplied
		}
		const states = "partial-canceled,filled,canceled"
		const pageSize = 100
		windows := []orderHistoryWindow{{start: req.StartTime, end: req.EndTime}}
		if !req.StartTime.IsZero() && !req.EndTime.IsZero() {
			windows, err = getOrderHistoryWindows(req.StartTime, req.EndTime, 180*24*time.Hour)
			if err != nil {
				return nil, err
			}
		}
		for i := range req.Pairs {
			seen := make(map[uint64]struct{})
			for _, window := range slices.Backward(windows) {
				var cursor uint64
				var direction string
				for {
					resp, err := e.GetOrders(ctx, &OrdersRequest{Symbol: req.Pairs[i], StartTime: window.start, EndTime: window.end, States: states, From: cursor, Direction: direction, Size: pageSize})
					if err != nil {
						return nil, err
					}
					for x := range resp {
						if _, duplicate := seen[resp[x].ID]; duplicate {
							continue
						}
						seen[resp[x].ID] = struct{}{}
						orderDetail := order.Detail{
							OrderID:       strconv.FormatUint(resp[x].ID, 10),
							ClientOrderID: resp[x].ClientOrderID,
							Price:         resp[x].Price.Float64(),
							CostAsset:     req.Pairs[i].Quote,
							Pair:          req.Pairs[i],
							AssetType:     asset.Spot,
							Exchange:      e.Name,
							Date:          resp[x].CreatedAt.Time(),
							CloseTime:     resp[x].FinishedAt.Time(),
							AccountID:     strconv.FormatUint(resp[x].AccountID, 10),
							Fee:           cmp.Or(resp[x].FieldFees, resp[x].FilledFees).Float64(),
						}
						setSpotOrderAmounts(&orderDetail, resp[x].Type, resp[x].Amount.Float64(), cmp.Or(resp[x].FieldAmount, resp[x].FilledAmount).Float64(), cmp.Or(resp[x].FieldCashAmount, resp[x].FilledCashAmount).Float64())
						setOrderSideStatusAndType(resp[x].State, resp[x].Type, &orderDetail)
						orderDetail.InferCostsAndTimes()
						orders = append(orders, orderDetail)
					}
					if len(resp) < pageSize {
						break
					}
					next := resp[len(resp)-1].ID
					if next == 0 || (cursor != 0 && next >= cursor) {
						break
					}
					cursor = next
					direction = pageDirectionNext
				}
			}
		}
	case asset.CoinMarginedFutures:
		if len(req.Pairs) == 0 {
			return nil, errCurrencyNotSupplied
		}
		windows, err := getOrderHistoryWindows(req.StartTime, req.EndTime, 90*24*time.Hour)
		if err != nil {
			return nil, err
		}
		for x := range req.Pairs {
			seen := make(map[uint64]bool)
			for _, window := range windows {
				var cursor uint64
				for {
					orderHistory, err := e.GetSwapOrderHistory(ctx, &SwapOrderHistoryRequest{
						ContractCode: req.Pairs[x],
						Statuses:     []order.Status{order.AnyStatus},
						StartTime:    window.start,
						EndTime:      window.end,
						FromID:       cursor,
						Limit:        50,
					})
					if err != nil {
						return nil, err
					}
					for x := range orderHistory {
						if orderHistory[x].QueryID != 0 {
							if _, ok := seen[orderHistory[x].QueryID]; ok {
								continue
							}
							seen[orderHistory[x].QueryID] = true
						}
						o := &orderHistory[x]
						detail, err := e.contractOrderDetail(req.AssetType, &contractOrder{
							orderID: o.OrderIDString, contractCode: o.ContractCode, direction: o.Direction, offset: o.Offset,
							orderPriceType: string(o.OrderPriceType), status: o.Status, leverage: o.LeverageRate, price: o.Price,
							volume: o.Volume, tradeVolume: o.TradeVolume, tradeTurnover: o.TradeTurnover,
							tradeAveragePrice: o.TradeAveragePrice, fee: o.Fee, feeAsset: o.FeeAsset,
							created: o.CreateDate.Time(), updated: o.UpdateTime.Time(),
						})
						if err != nil {
							return nil, err
						}
						orders = append(orders, detail)
					}
					if len(orderHistory) < 50 {
						break
					}
					nextCursor := cursor
					for x := range orderHistory {
						nextCursor = max(nextCursor, orderHistory[x].QueryID)
					}
					if nextCursor == cursor {
						break
					}
					cursor = nextCursor
				}
			}
		}
	case asset.USDTMarginedFutures:
		if len(req.Pairs) == 0 {
			return nil, errCurrencyNotSupplied
		}
		windows, err := getOrderHistoryWindows(req.StartTime, req.EndTime, 90*24*time.Hour)
		if err != nil {
			return nil, err
		}
		marginModes := []string{marginModeCross, marginModeIsolated}
		switch req.MarginType {
		case margin.Unset:
		case margin.Multi:
			marginModes = marginModes[:1]
		case margin.Isolated:
			marginModes = marginModes[1:]
		default:
			return nil, fmt.Errorf("%w %v", margin.ErrMarginTypeUnsupported, req.MarginType)
		}
		for x := range req.Pairs {
			for _, marginMode := range marginModes {
				seen := make(map[string]bool)
				for _, window := range windows {
					var from uint64
					for {
						orderHistory, err := e.GetV5OrderHistory(ctx, &V5OrderHistoryRequest{
							ContractCode: req.Pairs[x],
							MarginMode:   marginMode,
							StartTime:    window.start,
							EndTime:      window.end,
							From:         from,
							Limit:        100,
							Direction:    pageDirectionNext,
						})
						if err != nil {
							return nil, err
						}
						if orderHistory == nil {
							return nil, errEmptyResult
						}
						for i := range orderHistory {
							orderKey := orderHistory[i].OrderID
							if orderKey == "" {
								orderKey = orderHistory[i].ID
							}
							if orderKey != "" {
								if _, found := seen[orderKey]; found {
									continue
								}
								seen[orderKey] = true
							}
							detail, err := e.formatV5OrderDetail(&orderHistory[i], req.AssetType)
							if err != nil {
								return nil, err
							}
							orders = append(orders, detail)
						}
						if len(orderHistory) < 100 {
							break
						}
						cursor := orderHistory[len(orderHistory)-1].ID
						if cursor == "" {
							cursor = orderHistory[len(orderHistory)-1].OrderID
						}
						next, err := strconv.ParseUint(cursor, 10, 64)
						if err != nil {
							return nil, fmt.Errorf("invalid HTX order cursor %q: %w", cursor, err)
						}
						if next == from {
							break
						}
						from = next
					}
				}
			}
		}
	case asset.Futures:
		if len(req.Pairs) == 0 {
			return nil, errCurrencyNotSupplied
		}
		windows, err := getOrderHistoryWindows(req.StartTime, req.EndTime, 90*24*time.Hour)
		if err != nil {
			return nil, err
		}
		for x := range req.Pairs {
			seen := make(map[uint64]bool)
			for _, window := range windows {
				var cursor uint64
				for {
					openOrders, err := e.FuturesGetOrderHistory(ctx, &FuturesOrderHistoryRequest{
						Symbol:       req.Pairs[x].Base,
						ContractCode: req.Pairs[x],
						TradeType:    futuresHistoryAll,
						Type:         futuresHistoryAll,
						Statuses:     []order.Status{order.AnyStatus},
						StartTime:    window.start,
						EndTime:      window.end,
						FromID:       cursor,
						Limit:        50,
					})
					if err != nil {
						return nil, err
					}
					for x := range openOrders {
						if openOrders[x].QueryID != 0 {
							if _, ok := seen[openOrders[x].QueryID]; ok {
								continue
							}
							seen[openOrders[x].QueryID] = true
						}
						o := &openOrders[x]
						detail, err := e.contractOrderDetail(req.AssetType, &contractOrder{
							orderID: o.OrderIDString, contractCode: o.ContractCode, direction: o.Direction, offset: o.Offset,
							orderPriceType: string(o.OrderPriceType), status: o.Status, leverage: o.LeverageRate, price: o.Price,
							volume: o.Volume, tradeVolume: o.TradeVolume, tradeTurnover: o.TradeTurnover,
							tradeAveragePrice: o.TradeAveragePrice, fee: o.Fee, feeAsset: o.FeeAsset,
							created: o.CreateDate.Time(), updated: o.UpdateTime.Time(),
						})
						if err != nil {
							return nil, err
						}
						orders = append(orders, detail)
					}
					if len(openOrders) < 50 {
						break
					}
					nextCursor := cursor
					for x := range openOrders {
						nextCursor = max(nextCursor, openOrders[x].QueryID)
					}
					if nextCursor == cursor {
						break
					}
					cursor = nextCursor
				}
			}
		}
	default:
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, req.AssetType)
	}
	return req.Filter(e.Name, orders), nil
}

// spotOrderStatus converts an HTX spot order state; created is a stop order HTX holds out of the matching queue until
// it triggers
func spotOrderStatus(state string) (order.Status, error) {
	switch state {
	case "created":
		return order.Pending, nil
	case "submitted":
		return order.New, nil
	case "partial-filled":
		return order.PartiallyFilled, nil
	case "filled":
		return order.Filled, nil
	case "partial-canceled":
		return order.PartiallyCancelled, nil
	case "canceling":
		return order.PendingCancel, nil
	case "canceled":
		return order.Cancelled, nil
	}
	return order.UnknownStatus, fmt.Errorf("%w: %q", order.ErrUnsupportedStatusType, state)
}

// setSpotOrderAmounts sets a spot order's amounts; a buy-market order's amount is the quote currency it spends, so
// such an order has no base amount, and what remains of it is not a base amount either
func setSpotOrderAmounts(d *order.Detail, orderType string, amount, filledAmount, filledCashAmount float64) {
	d.ExecutedAmount = filledAmount
	d.Cost = filledCashAmount
	if orderType == string(SpotOrderTypeBuyMarket) {
		d.QuoteAmount = amount
		return
	}
	d.Amount = amount
	d.RemainingAmount = amount - filledAmount
}

func setOrderSideStatusAndType(orderState, requestType string, orderDetail *order.Detail) {
	var err error
	if orderDetail.Status, err = spotOrderStatus(orderState); err != nil {
		log.Errorf(log.ExchangeSys, "%s %v", orderDetail.Exchange, err)
	}

	if orderDetail.Side, err = stringToOrderSide(requestType); err != nil {
		log.Errorf(log.ExchangeSys, "%s %v", orderDetail.Exchange, err)
	}
	if orderDetail.Type, err = stringToOrderType(requestType); err != nil {
		log.Errorf(log.ExchangeSys, "%s %v", orderDetail.Exchange, err)
	}
	switch {
	case strings.Contains(requestType, "maker"):
		orderDetail.TimeInForce = order.PostOnly
	case strings.HasSuffix(requestType, "-fok"):
		orderDetail.TimeInForce = order.FillOrKill
	case strings.HasSuffix(requestType, "-ioc"):
		orderDetail.TimeInForce = order.ImmediateOrCancel
	}
}

// ValidateAPICredentials validates current credentials used for wrapper functionality
func (e *Exchange) ValidateAPICredentials(ctx context.Context, assetType asset.Item) error {
	_, err := e.UpdateAccountBalances(ctx, assetType)
	return e.CheckTransientError(err)
}

// FormatExchangeKlineInterval returns Interval to exchange formatted string
func (e *Exchange) FormatExchangeKlineInterval(in kline.Interval) string {
	switch in {
	case kline.OneMin, kline.FiveMin, kline.FifteenMin, kline.ThirtyMin:
		return in.Short() + "in"
	case kline.OneHour:
		return "60min"
	case kline.FourHour:
		return "4hour"
	case kline.OneDay:
		return "1day"
	case kline.OneMonth:
		return "1mon"
	case kline.OneWeek:
		return "1week"
	case kline.OneYear:
		return "1year"
	}
	return ""
}

// GetHistoricCandles returns candles between a time period for a set time interval
func (e *Exchange) GetHistoricCandles(ctx context.Context, pair currency.Pair, a asset.Item, interval kline.Interval, start, end time.Time) (*kline.Item, error) {
	if !e.SupportsAsset(a) {
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, a)
	}
	// Spot klines reach back from now; derivative endpoints accept the requested range.
	req, err := e.GetKlineRequest(pair, a, interval, start, end, a == asset.Spot)
	if err != nil {
		return nil, err
	}

	timeSeries := make([]kline.Candle, 0, req.Size())
	switch a {
	case asset.Spot:
		candles, err := e.GetSpotKline(ctx, &KlinesRequest{
			Period: e.FormatExchangeKlineInterval(req.ExchangeInterval),
			Symbol: req.Pair,
			Size:   req.RequestLimit,
		})
		if err != nil {
			return nil, err
		}
		timeSeries = appendSpotCandles(timeSeries, candles, req.Start, req.End)
	case asset.Futures:
		// if size, from, to are all populated, only size is considered
		var size uint64
		candles, err := e.FuturesGetKline(ctx, &FuturesKlineRequest{Symbol: req.Pair, Period: e.FormatExchangeKlineInterval(req.ExchangeInterval), Size: size, StartTime: req.Start, EndTime: req.End.Add(-time.Second)})
		if err != nil {
			return nil, err
		}
		timeSeries = appendFuturesCandles(timeSeries, candles, req.Start, req.End)
	case asset.CoinMarginedFutures:
		candles, err := e.GetSwapKlineData(ctx, &SwapKlineRequest{
			ContractCode: req.Pair,
			Period:       e.FormatExchangeKlineInterval(req.ExchangeInterval),
			StartTime:    req.Start,
			EndTime:      req.End.Add(-time.Second),
		})
		if err != nil {
			return nil, err
		}
		timeSeries = appendFuturesCandles(timeSeries, candles, req.Start, req.End)
	case asset.USDTMarginedFutures:
		candles, err := e.GetLinearSwapKlineData(ctx, &LinearSwapKlineRequest{ContractCode: req.Pair, Period: e.FormatExchangeKlineInterval(req.ExchangeInterval), StartTime: req.Start, EndTime: req.End.Add(-time.Second)})
		if err != nil {
			return nil, err
		}
		timeSeries = appendLinearSwapCandles(timeSeries, candles, req.Start, req.End)
	}

	return req.ProcessResponse(timeSeries)
}

// GetHistoricCandlesExtended returns candles between a time period for a set time interval
func (e *Exchange) GetHistoricCandlesExtended(ctx context.Context, pair currency.Pair, a asset.Item, interval kline.Interval, start, end time.Time) (*kline.Item, error) {
	if !e.SupportsAsset(a) {
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, a)
	}
	req, err := e.GetKlineExtendedRequest(pair, a, interval, start, end)
	if err != nil {
		return nil, err
	}

	timeSeries := make([]kline.Candle, 0, req.Size())
	switch a {
	case asset.Spot:
		return nil, common.ErrFunctionNotSupported
	case asset.Futures:
		for i := range req.RangeHolder.Ranges {
			// if size, from, to are all populated, only size is considered
			var size uint64
			var candles []FuturesKlineResponse
			candles, err = e.FuturesGetKline(ctx, &FuturesKlineRequest{Symbol: req.Pair, Period: e.FormatExchangeKlineInterval(req.ExchangeInterval), Size: size, StartTime: req.RangeHolder.Ranges[i].Start.Time, EndTime: req.RangeHolder.Ranges[i].End.Time.Add(-time.Second)})
			if err != nil {
				return nil, err
			}
			timeSeries = appendFuturesCandles(timeSeries, candles, req.Start, req.End)
		}
	case asset.CoinMarginedFutures:
		for i := range req.RangeHolder.Ranges {
			var candles []FuturesKlineResponse
			candles, err = e.GetSwapKlineData(ctx, &SwapKlineRequest{
				ContractCode: req.Pair,
				Period:       e.FormatExchangeKlineInterval(req.ExchangeInterval),
				StartTime:    req.RangeHolder.Ranges[i].Start.Time,
				EndTime:      req.RangeHolder.Ranges[i].End.Time.Add(-time.Second),
			})
			if err != nil {
				return nil, err
			}
			timeSeries = appendFuturesCandles(timeSeries, candles, req.Start, req.End)
		}
	case asset.USDTMarginedFutures:
		for i := range req.RangeHolder.Ranges {
			var candles []LinearSwapKlineResponse
			candles, err = e.GetLinearSwapKlineData(ctx, &LinearSwapKlineRequest{ContractCode: req.Pair, Period: e.FormatExchangeKlineInterval(req.ExchangeInterval), StartTime: req.RangeHolder.Ranges[i].Start.Time, EndTime: req.RangeHolder.Ranges[i].End.Time.Add(-time.Second)})
			if err != nil {
				return nil, err
			}
			timeSeries = appendLinearSwapCandles(timeSeries, candles, req.Start, req.End)
		}
	}

	return req.ProcessResponse(timeSeries)
}

// compatibleVars gets compatible variables for order vars
func compatibleVars(side, orderPriceType string, status uint64) (OrderVars, error) {
	var resp OrderVars
	switch side {
	case directionBuy:
		resp.Side = order.Buy
	case directionSell:
		resp.Side = order.Sell
	default:
		return resp, errUnrecognisedOrderSide
	}

	switch orderPriceType {
	case "trigger":
		resp.OrderType = order.Trigger
	case orderPriceTypeLimit, orderTimeInForceIOC, orderTimeInForceFOK:
		resp.OrderType = order.Limit
	case "market", orderPriceTypeOpponent, orderPriceTypeLightning, orderPriceTypeOptimal5, orderPriceTypeOptimal10, orderPriceTypeOptimal20,
		"opponent_ioc", orderPriceTypeLightningIOC, "optimal_5_ioc", "optimal_10_ioc", orderPriceTypeOptimal20IOC,
		"opponent_fok", "lightning_fok", "optimal_5_fok", "optimal_10_fok", orderPriceTypeOptimal20FOK:
		resp.OrderType = order.Market
	case orderPriceTypePostOnly:
		resp.OrderType = order.Limit
		resp.TimeInForce = order.PostOnly
	default:
		return resp, errInvalidOrderPriceType
	}
	switch {
	case orderPriceType == orderTimeInForceIOC || strings.HasSuffix(orderPriceType, "_ioc"):
		resp.TimeInForce = order.ImmediateOrCancel
	case orderPriceType == orderTimeInForceFOK || strings.HasSuffix(orderPriceType, "_fok"):
		resp.TimeInForce = order.FillOrKill
	}

	switch status {
	case 1, 2, 11:
		resp.Status = order.UnknownStatus
	case 3:
		resp.Status = order.Active
	case 4:
		resp.Status = order.PartiallyFilled
	case 5:
		resp.Status = order.PartiallyCancelled
	case 6:
		resp.Status = order.Filled
	case 7:
		resp.Status = order.Cancelled
	default:
		return resp, errInvalidOrderStatus
	}
	return resp, nil
}

// GetAvailableTransferChains returns the available transfer blockchains for the specific cryptocurrency
func (e *Exchange) GetAvailableTransferChains(ctx context.Context, cryptocurrency currency.Code) ([]string, error) {
	resp, err := e.GetCurrenciesIncludingChains(ctx, cryptocurrency)
	if err != nil {
		return nil, err
	}

	if len(resp) == 0 {
		return nil, errNoTransferChains
	}

	chains := resp[0].Chains

	availableChains := make([]string, 0, len(chains))
	for _, c := range chains {
		if c.DepositStatus == "allowed" || c.WithdrawStatus == "allowed" {
			availableChains = append(availableChains, c.Chain)
		}
	}
	return availableChains, nil
}

// GetServerTime returns the current exchange server time.
func (e *Exchange) GetServerTime(ctx context.Context, _ asset.Item) (time.Time, error) {
	return e.GetCurrentServerTime(ctx)
}

// GetFuturesContractDetails returns details about futures contracts
func (e *Exchange) GetFuturesContractDetails(ctx context.Context, item asset.Item) ([]futures.Contract, error) {
	if !item.IsFutures() {
		return nil, futures.ErrNotFuturesAsset
	}
	if !e.SupportsAsset(item) {
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, item)
	}

	switch item {
	case asset.CoinMarginedFutures:
		result, err := e.GetSwapMarkets(ctx, currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}
		resp := make([]futures.Contract, 0, len(result))
		for x := range result {
			cp, err := currency.NewPairFromString(result[x].ContractCode)
			if err != nil {
				return nil, err
			}
			underlying, err := currency.NewPairFromStrings(result[x].Symbol, "USD")
			if err != nil {
				return nil, err
			}

			resp = append(resp, futures.Contract{
				Exchange:           e.Name,
				Name:               cp,
				Underlying:         underlying,
				Asset:              item,
				StartDate:          result[x].CreateDate.Time(),
				SettlementType:     futures.Inverse,
				IsActive:           result[x].ContractStatus == 1,
				Type:               futures.Perpetual,
				SettlementCurrency: cp.Base,
				Multiplier:         result[x].ContractSize,
			})
		}
		return resp, nil
	case asset.USDTMarginedFutures:
		result, err := e.GetLinearSwapMarkets(ctx, &LinearSwapMarketsRequest{ContractType: contractTypeSwap, BusinessType: contractTypeSwap})
		if err != nil {
			return nil, err
		}
		resp := make([]futures.Contract, 0, len(result))
		for x := range result {
			cp, err := currency.NewPairFromString(result[x].ContractCode)
			if err != nil {
				return nil, err
			}
			underlying, err := currency.NewPairFromString(result[x].Pair)
			if err != nil {
				return nil, err
			}
			resp = append(resp, futures.Contract{
				Exchange:           e.Name,
				Name:               cp,
				Underlying:         underlying,
				Asset:              item,
				StartDate:          result[x].CreateDate.Time(),
				SettlementType:     futures.Linear,
				IsActive:           result[x].ContractStatus == 1,
				Type:               futures.Perpetual,
				SettlementCurrency: currency.USDT,
				Multiplier:         result[x].ContractSize,
			})
		}
		return resp, nil
	case asset.Futures:
		result, err := e.FuturesGetContractInfo(ctx, currency.EMPTYCODE, "", currency.EMPTYPAIR)
		if err != nil {
			return nil, err
		}
		resp := make([]futures.Contract, 0, len(result))
		for x := range result {
			expiry, ok := strings.CutPrefix(result[x].ContractCode, result[x].Symbol.String())
			if !ok || expiry == "" {
				return nil, fmt.Errorf("%w from contract code %q", currency.ErrCreatingPair, result[x].ContractCode)
			}
			cp, err := currency.NewPairFromStrings(result[x].Symbol.String(), expiry)
			if err != nil {
				return nil, err
			}
			underlying, err := currency.NewPairFromStrings(result[x].Symbol.String(), "USD")
			if err != nil {
				return nil, err
			}
			endTime := result[x].DeliveryTime.Time()
			if endTime.IsZero() {
				endTime = result[x].SettlementTime.Time()
			}
			resp = append(resp, futures.Contract{
				Exchange:           e.Name,
				Name:               cp,
				Underlying:         underlying,
				Asset:              item,
				StartDate:          result[x].CreateDate.Time(),
				EndDate:            endTime,
				SettlementType:     futures.Inverse,
				IsActive:           result[x].ContractStatus == 1,
				Type:               deliveryContractType(result[x].ContractType),
				SettlementCurrency: cp.Base,
				Multiplier:         result[x].ContractSize,
			})
		}
		return resp, nil
	}
	return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, item)
}

// deliveryContractType converts HTX's delivery contract type; HTX lists each weekly contract two weeks before its
// delivery, so a contract's listing span doesn't tell weekly from fortnightly
func deliveryContractType(contractType string) futures.ContractType {
	switch contractType {
	case "this_week", "next_week":
		return futures.Weekly
	case "quarter", "next_quarter":
		return futures.Quarterly
	}
	return futures.Unknown
}

// GetLatestFundingRates returns the latest funding rates data
func (e *Exchange) GetLatestFundingRates(ctx context.Context, r *fundingrate.LatestRateRequest) ([]fundingrate.LatestRateResponse, error) {
	if r == nil {
		return nil, fmt.Errorf("%w LatestRateRequest", common.ErrNilPointer)
	}
	if r.Asset != asset.CoinMarginedFutures && r.Asset != asset.USDTMarginedFutures {
		return nil, fmt.Errorf("%w %v", asset.ErrNotSupported, r.Asset)
	}
	if r.Asset == asset.USDTMarginedFutures && r.IncludePredictedRate {
		return nil, fmt.Errorf("%w IncludePredictedRate", common.ErrFunctionNotSupported)
	}

	var rates []SwapFundingRateResponse
	switch r.Asset {
	case asset.CoinMarginedFutures:
		if r.Pair.IsEmpty() {
			batchRates, err := e.GetSwapFundingRates(ctx)
			if err != nil {
				return nil, err
			}
			rates = batchRates
		} else {
			rateResp, err := e.GetSwapFundingRate(ctx, r.Pair)
			if err != nil {
				return nil, err
			}
			if rateResp == nil {
				return nil, errEmptyResult
			}
			rates = append(rates, *rateResp)
		}
	case asset.USDTMarginedFutures:
		var pairs currency.Pairs
		if r.Pair.IsEmpty() {
			var err error
			pairs, err = e.GetEnabledPairs(asset.USDTMarginedFutures)
			if err != nil {
				return nil, err
			}
		} else {
			pairs = currency.Pairs{r.Pair}
		}
		for _, batch := range common.Batch(pairs, 10) {
			rateResp, err := e.GetV5FundingRates(ctx, &V5FundingRatesRequest{ContractCodes: batch})
			if err != nil {
				return nil, err
			}
			for i := range rateResp {
				rates = append(rates, SwapFundingRateResponse{
					FundingRate:     rateResp[i].FundingRate,
					ContractCode:    rateResp[i].ContractCode,
					FundingTime:     rateResp[i].FundingTime,
					NextFundingTime: rateResp[i].NextFundingTime,
				})
			}
		}
	}
	resp := make([]fundingrate.LatestRateResponse, 0, len(rates))
	for i := range rates {
		if rates[i].ContractCode == "" {
			// formatting to match documentation
			if r.Asset == asset.CoinMarginedFutures {
				rates[i].ContractCode = rates[i].Symbol + "-USD"
			} else {
				rates[i].ContractCode = rates[i].Symbol + "-USDT"
			}
		}
		cp, isEnabled, err := e.MatchSymbolCheckEnabled(rates[i].ContractCode, r.Asset, true)
		if err != nil && !errors.Is(err, currency.ErrPairNotFound) {
			return nil, err
		}
		if !isEnabled {
			continue
		}
		var isPerp bool
		isPerp, err = e.IsPerpetualFutureCurrency(r.Asset, cp)
		if err != nil {
			return nil, err
		}
		if !isPerp {
			continue
		}
		ft, nft := rates[i].FundingTime.Time(), rates[i].NextFundingTime.Time()
		var fri time.Duration
		if !ft.IsZero() && nft.After(ft) {
			fri = nft.Sub(ft)
		} else if r.Asset == asset.CoinMarginedFutures && len(e.Features.Supports.FuturesCapabilities.SupportedFundingRateFrequencies) == 1 {
			// Legacy coin-margined replies can omit the next time; only use a known exchange interval then.
			for k := range e.Features.Supports.FuturesCapabilities.SupportedFundingRateFrequencies {
				fri = k.Duration()
			}
		}
		if ft.IsZero() && !nft.IsZero() && fri > 0 {
			ft = nft.Add(-fri)
		}
		if ft.IsZero() {
			return nil, fmt.Errorf("%w: funding time missing for %s", errEmptyResult, cp)
		}
		if ft.After(e.currentTime()) {
			nft = ft
			if fri > 0 {
				ft = ft.Add(-fri)
			} else {
				return nil, fmt.Errorf("%w: funding interval missing for %s", errEmptyResult, cp)
			}
		} else if nft.IsZero() && !ft.IsZero() && fri > 0 {
			nft = ft.Add(fri)
		}
		rate := fundingrate.LatestRateResponse{
			Exchange: e.Name,
			Asset:    r.Asset,
			Pair:     cp,
			LatestRate: fundingrate.Rate{
				Time: ft,
				Rate: decimal.MustFromFloat(rates[i].FundingRate.Float64()),
			},
			TimeOfNextRate: nft,
			TimeChecked:    e.currentTime(),
		}
		if r.IncludePredictedRate && rates[i].EstimatedRate != nil {
			rate.PredictedUpcomingRate = fundingrate.Rate{
				Time: rate.TimeOfNextRate,
				Rate: decimal.MustFromFloat(rates[i].EstimatedRate.Float64()),
			}
		}
		resp = append(resp, rate)
	}
	return resp, nil
}

// IsPerpetualFutureCurrency ensures a given asset and currency is a perpetual future
func (e *Exchange) IsPerpetualFutureCurrency(a asset.Item, _ currency.Pair) (bool, error) {
	return a == asset.CoinMarginedFutures || a == asset.USDTMarginedFutures, nil
}

// UpdateOrderExecutionLimits updates order execution limits
func (e *Exchange) UpdateOrderExecutionLimits(ctx context.Context, a asset.Item) error {
	if !e.SupportsAsset(a) {
		return fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}
	var l []limits.MinMaxLevel
	switch a {
	case asset.Spot:
		symbols, err := e.GetSymbols(ctx)
		if err != nil {
			return err
		}
		l = make([]limits.MinMaxLevel, 0, len(symbols))
		for i := range symbols {
			if symbols[i].State != "online" {
				continue
			}
			p, err := currency.NewPairFromStrings(symbols[i].BaseCurrency.String(), symbols[i].QuoteCurrency.String())
			if err != nil {
				return err
			}
			minBaseAmt := symbols[i].LimitOrderMinimumOrderAmount
			if minBaseAmt == 0 {
				minBaseAmt = symbols[i].MinimumOrderAmount
			}
			l = append(l, limits.MinMaxLevel{
				Key:                     key.NewExchangeAssetPair(e.Name, a, p),
				MinimumBaseAmount:       minBaseAmt,
				MaximumBaseAmount:       symbols[i].LimitOrderMaximumOrderAmount,
				MinimumQuoteAmount:      symbols[i].MinimumOrderValue,
				AmountStepIncrementSize: math.Pow10(-int(symbols[i].AmountPrecision)),
				PriceStepIncrementSize:  math.Pow10(-int(symbols[i].PricePrecision)),
				QuoteStepIncrementSize:  math.Pow10(-int(symbols[i].ValuePrecision)),
			})
		}
	case asset.Futures:
		contracts, err := e.FuturesGetContractInfo(ctx, currency.EMPTYCODE, "", currency.EMPTYPAIR)
		if err != nil {
			return err
		}
		l = make([]limits.MinMaxLevel, 0, len(contracts))
		for i := range contracts {
			if contracts[i].ContractStatus != 1 {
				continue
			}
			p, err := e.MatchSymbolWithAvailablePairs(contracts[i].ContractCode, a, true)
			if err != nil {
				return err
			}
			endTime := contracts[i].DeliveryTime.Time()
			if endTime.IsZero() {
				endTime = contracts[i].SettlementTime.Time()
			}
			l = append(l, limits.MinMaxLevel{
				Key:                     key.NewExchangeAssetPair(e.Name, a, p),
				MinimumBaseAmount:       1,
				AmountStepIncrementSize: 1, // orders are in number of contracts
				PriceStepIncrementSize:  contracts[i].PriceTick,
				MultiplierDecimal:       contracts[i].ContractSize,
				Listed:                  contracts[i].CreateDate.Time(),
				Expiry:                  endTime,
			})
		}
	case asset.CoinMarginedFutures:
		contracts, err := e.GetSwapMarkets(ctx, currency.EMPTYPAIR)
		if err != nil {
			return err
		}
		l = make([]limits.MinMaxLevel, 0, len(contracts))
		for i := range contracts {
			if contracts[i].ContractStatus != 1 {
				continue
			}
			p, err := e.MatchSymbolWithAvailablePairs(contracts[i].ContractCode, a, true)
			if err != nil {
				if errors.Is(err, currency.ErrPairNotFound) {
					continue
				}
				return err
			}

			l = append(l, limits.MinMaxLevel{
				Key:                     key.NewExchangeAssetPair(e.Name, a, p),
				MinimumBaseAmount:       1,
				AmountStepIncrementSize: 1, // orders are in number of contracts
				PriceStepIncrementSize:  contracts[i].PriceTick,
				MultiplierDecimal:       contracts[i].ContractSize,
				Listed:                  contracts[i].CreateDate.Time(),
				Delisted:                contracts[i].DeliveryTime.Time(),
			})
		}
	case asset.USDTMarginedFutures:
		contracts, err := e.GetLinearSwapMarkets(ctx, &LinearSwapMarketsRequest{ContractType: contractTypeSwap, BusinessType: contractTypeSwap})
		if err != nil {
			return err
		}
		l = make([]limits.MinMaxLevel, 0, len(contracts))
		for i := range contracts {
			if contracts[i].ContractStatus != 1 {
				continue
			}
			p, err := e.MatchSymbolWithAvailablePairs(contracts[i].ContractCode, a, true)
			if err != nil {
				if errors.Is(err, currency.ErrPairNotFound) {
					continue
				}
				return err
			}

			l = append(l, limits.MinMaxLevel{
				Key:                     key.NewExchangeAssetPair(e.Name, a, p),
				MinimumBaseAmount:       1,
				AmountStepIncrementSize: 1,
				PriceStepIncrementSize:  contracts[i].PriceTick,
				MultiplierDecimal:       contracts[i].ContractSize,
				Listed:                  contracts[i].CreateDate.Time(),
			})
		}
	}
	return limits.Load(l)
}

// GetOpenInterest returns the open interest rate for a given asset pair
func (e *Exchange) GetOpenInterest(ctx context.Context, k ...key.PairAsset) ([]futures.OpenInterest, error) {
	for i := range k {
		if k[i].Asset != asset.Futures && k[i].Asset != asset.CoinMarginedFutures && k[i].Asset != asset.USDTMarginedFutures {
			// avoid API calls or returning errors after a successful retrieval
			return nil, fmt.Errorf("%w %v %v", asset.ErrNotSupported, k[i].Asset, k[i].Pair())
		}
	}
	if len(k) == 1 {
		switch k[0].Asset {
		case asset.Futures:
			data, err := e.FuturesContractOpenInterest(ctx, currency.EMPTYCODE, "", k[0].Pair())
			if err != nil {
				return nil, err
			}

			for i := range data {
				var p currency.Pair
				p, err = e.MatchSymbolWithAvailablePairs(data[i].ContractCode, k[0].Asset, true)
				if err != nil {
					if errors.Is(err, currency.ErrPairNotFound) {
						continue
					}
					return nil, err
				}
				return []futures.OpenInterest{
					{
						Key:          key.NewExchangeAssetPair(e.Name, k[0].Asset, p),
						OpenInterest: data[i].Amount,
					},
				}, nil
			}
		case asset.CoinMarginedFutures:
			data, err := e.SwapOpenInterestInformation(ctx, k[0].Pair())
			if err != nil {
				return nil, err
			}
			for i := range data {
				var p currency.Pair
				p, err = e.MatchSymbolWithAvailablePairs(data[i].ContractCode, k[0].Asset, true)
				if err != nil {
					if errors.Is(err, currency.ErrPairNotFound) {
						continue
					}
					return nil, err
				}
				return []futures.OpenInterest{
					{
						Key:          key.NewExchangeAssetPair(e.Name, k[0].Asset, p),
						OpenInterest: data[i].Amount,
					},
				}, nil
			}
		}
	}
	var explicitUSDTPairs currency.Pairs
	for _, requested := range k {
		if requested.Asset == asset.USDTMarginedFutures && !explicitUSDTPairs.Contains(requested.Pair(), true) {
			explicitUSDTPairs = append(explicitUSDTPairs, requested.Pair())
		}
	}
	assets := e.GetAssetTypes(true)
	if len(explicitUSDTPairs) != 0 && !assets.Contains(asset.USDTMarginedFutures) {
		assets = append(assets, asset.USDTMarginedFutures)
	}
	// The asset types come from a map, so sorting them keeps the result's order stable
	slices.Sort(assets)
	var resp []futures.OpenInterest
	for _, a := range assets {
		if len(k) > 0 && !slices.ContainsFunc(k, func(requested key.PairAsset) bool { return requested.Asset == a }) {
			continue
		}
		switch a {
		case asset.Futures:
			data, err := e.FuturesContractOpenInterest(ctx, currency.EMPTYCODE, "", currency.EMPTYPAIR)
			if err != nil {
				return nil, err
			}
			for i := range data {
				var p currency.Pair
				var isEnabled, appendData bool
				p, isEnabled, err = e.MatchSymbolCheckEnabled(data[i].ContractCode, a, true)
				if err != nil && !errors.Is(err, currency.ErrPairNotFound) {
					return nil, err
				}
				if !isEnabled {
					continue
				}
				for j := range k {
					if k[j].Asset == a && k[j].Pair().Equal(p) {
						appendData = true
						break
					}
				}
				if len(k) > 0 && !appendData {
					continue
				}
				resp = append(resp, futures.OpenInterest{
					Key:          key.NewExchangeAssetPair(e.Name, a, p),
					OpenInterest: data[i].Amount,
				})
			}
		case asset.USDTMarginedFutures:
			pairs := explicitUSDTPairs
			if len(k) == 0 {
				var err error
				pairs, err = e.GetEnabledPairs(a)
				if err != nil {
					return nil, err
				}
			}
			for _, pair := range pairs {
				data, err := e.GetV5OpenInterest(ctx, pair)
				if err != nil {
					return nil, err
				}
				if data == nil {
					return nil, errEmptyResult
				}
				p, err := e.MatchSymbolWithAvailablePairs(data.ContractCode, a, true)
				if errors.Is(err, currency.ErrPairNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if !pair.Equal(p) {
					continue
				}
				resp = append(resp, futures.OpenInterest{
					Key:          key.NewExchangeAssetPair(e.Name, a, p),
					OpenInterest: data.Amount.Float64(),
				})
			}
		case asset.CoinMarginedFutures:
			data, err := e.SwapOpenInterestInformation(ctx, currency.EMPTYPAIR)
			if err != nil {
				return nil, err
			}
			for i := range data {
				p, isEnabled, err := e.MatchSymbolCheckEnabled(data[i].ContractCode, a, true)
				if err != nil && !errors.Is(err, currency.ErrPairNotFound) {
					return nil, err
				}
				if !isEnabled {
					continue
				}
				var appendData bool
				for j := range k {
					if k[j].Asset == a && k[j].Pair().Equal(p) {
						appendData = true
						break
					}
				}
				if len(k) > 0 && !appendData {
					continue
				}
				resp = append(resp, futures.OpenInterest{
					Key:          key.NewExchangeAssetPair(e.Name, a, p),
					OpenInterest: data[i].Amount,
				})
			}
		}
	}
	return resp, nil
}

// GetCurrencyTradeURL returns the UR˜L to the exchange's trade page for the given asset and currency pair
func (e *Exchange) GetCurrencyTradeURL(ctx context.Context, a asset.Item, cp currency.Pair) (string, error) {
	_, err := e.CurrencyPairs.IsPairEnabled(cp, a)
	if err != nil {
		return "", err
	}
	switch a {
	case asset.Spot:
		cp.Delimiter = currency.UnderscoreDelimiter
		return tradeBaseURL + tradeSpot + cp.Lower().String(), nil
	case asset.Futures:
		if cp, err = e.resolveDeliveryAlias(ctx, cp); err != nil {
			return "", err
		}
		cp.Delimiter = currency.DashDelimiter
		return tradeBaseURL + tradeFutures + cp.Upper().String(), nil
	case asset.USDTMarginedFutures:
		cp.Delimiter = currency.DashDelimiter
		return tradeBaseURL + tradeFutures + cp.Upper().String(), nil
	case asset.CoinMarginedFutures:
		return tradeBaseURL + tradeCoinMargined + cp.Base.Upper().String(), nil
	default:
		return "", fmt.Errorf("%w %q", asset.ErrNotSupported, a)
	}
}

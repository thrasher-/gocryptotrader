package gate

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/orderbook"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
	"github.com/thrasher-corp/gocryptotrader/log"
)

type wsOBResubManager struct {
	active atomic.Int32
	lookup map[key.PairAsset]bool
	m      sync.RWMutex
}

func newWSOBResubManager() *wsOBResubManager {
	return &wsOBResubManager{lookup: make(map[key.PairAsset]bool)}
}

// IsResubscribing checks if a subscription is currently being resubscribed
func (m *wsOBResubManager) IsResubscribing(pair currency.Pair, a asset.Item) bool {
	if m.active.Load() == 0 {
		return false
	}
	m.m.RLock()
	defer m.m.RUnlock()
	return m.lookup[key.PairAsset{Base: pair.Base.Item, Quote: pair.Quote.Item, Asset: a}]
}

// Resubscribe marks a subscription as resubscribing and starts the unsubscribe/resubscribe process
func (m *wsOBResubManager) Resubscribe(ctx context.Context, e *Exchange, conn websocket.Connection, qualifiedChannel string, pair currency.Pair, a asset.Item) error {
	if err := e.Websocket.Orderbook.InvalidateOrderbook(pair, a); err != nil && !errors.Is(err, orderbook.ErrDepthNotFound) {
		return err
	}

	sub := e.Websocket.GetSubscription(qualifiedChannelKey{&subscription.Subscription{QualifiedChannel: qualifiedChannel, Asset: a}})
	if sub == nil {
		return fmt.Errorf("%w: %q", subscription.ErrNotFound, qualifiedChannel)
	}

	m.m.Lock()
	defer m.m.Unlock()

	k := key.PairAsset{Base: pair.Base.Item, Quote: pair.Quote.Item, Asset: a}
	if !m.lookup[k] {
		m.lookup[k] = true
		m.active.Add(1)
	}

	go func() { // Has to be called in routine to not impede websocket throughput
		if err := e.Websocket.ResubscribeToChannel(ctx, conn, sub); err != nil {
			m.CompletedResubscribe(pair, a) // Ensure we clear the map entry on failure too
			log.Errorf(log.ExchangeSys, "Failed to resubscribe to channel %q: %v", qualifiedChannel, err)
		}
	}()

	return nil
}

func (m *wsOBResubManager) markResubscribing(pair currency.Pair, a asset.Item) {
	m.m.Lock()
	defer m.m.Unlock()
	k := key.PairAsset{Base: pair.Base.Item, Quote: pair.Quote.Item, Asset: a}
	if !m.lookup[k] {
		m.lookup[k] = true
		m.active.Add(1)
	}
}

// CompletedResubscribe removes a subscription from the resubscribing map
func (m *wsOBResubManager) CompletedResubscribe(pair currency.Pair, a asset.Item) {
	if m.active.Load() == 0 {
		return
	}
	m.m.Lock()
	defer m.m.Unlock()
	k := key.PairAsset{Base: pair.Base.Item, Quote: pair.Quote.Item, Asset: a}
	if m.lookup[k] {
		delete(m.lookup, k)
		m.active.Add(-1)
	}
}

type qualifiedChannelKey struct {
	*subscription.Subscription
}

func (k qualifiedChannelKey) Match(eachKey subscription.MatchableKey) bool {
	s := eachKey.GetSubscription()
	return k.Subscription.QualifiedChannel == s.QualifiedChannel && k.Subscription.Asset == s.Asset
}

func (k qualifiedChannelKey) GetSubscription() *subscription.Subscription {
	return k.Subscription
}

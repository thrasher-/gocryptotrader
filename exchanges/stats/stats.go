package stats

import (
	"cmp"
	"errors"
	"slices"

	"github.com/thrasher-corp/gocryptotrader/common/key"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
)

// Add adds or updates the Item stats
func Add(exchange string, p currency.Pair, a asset.Item, price, volume float64) error {
	if exchange == "" ||
		a == asset.Empty ||
		price == 0 ||
		volume == 0 ||
		p.Base.IsEmpty() ||
		p.Quote.IsEmpty() {
		return errors.New("cannot add or update, invalid params")
	}

	if p.Base.Equal(currency.XBT) {
		Append(exchange, currency.NewPair(currency.BTC, p.Quote), a, price, volume)
	}

	if p.Quote.Equal(currency.USDT) {
		Append(exchange, currency.NewPair(p.Base, currency.USD), a, price, volume)
	}

	Append(exchange, p, a, price, volume)
	return nil
}

// Append adds the Item stats for a specific currency pair and asset type
// if it doesn't exist
func Append(exchange string, p currency.Pair, a asset.Item, price, volume float64) {
	statMutex.Lock()
	defer statMutex.Unlock()
	if alreadyExistsRequiresLock(exchange, p, a, price, volume) {
		return
	}
	idx := len(items)
	items = append(items, Item{
		Exchange:  exchange,
		Pair:      p,
		AssetType: a,
		Price:     price,
		Volume:    volume,
	})
	if itemIndex == nil {
		itemIndex = make(map[key.ExchangeAssetPair]int)
	}
	itemIndex[key.NewExchangeAssetPair(exchange, a, p)] = idx
}

func syncItemIndexLocked() {
	if len(itemIndex) == len(items) && (len(items) == 0 || itemIndex != nil) {
		return
	}
	itemIndex = make(map[key.ExchangeAssetPair]int, len(items))
	for i := range items {
		itemIndex[key.NewExchangeAssetPair(items[i].Exchange, items[i].AssetType, items[i].Pair)] = i
	}
}

// alreadyExistsRequiresLock checks to see if Item info already exists
// requires a locking beforehand because of globals
func alreadyExistsRequiresLock(exchange string, p currency.Pair, assetType asset.Item, price, volume float64) bool {
	syncItemIndexLocked()
	if idx, ok := itemIndex[key.NewExchangeAssetPair(exchange, assetType, p)]; ok {
		items[idx].Price, items[idx].Volume = price, volume
		return true
	}
	if !p.Base.Equal(p.Quote) {
		if idx, ok := itemIndex[key.ExchangeAssetPair{Exchange: exchange, Base: p.Quote.Item, Quote: p.Base.Item, Asset: assetType}]; ok {
			items[idx].Price, items[idx].Volume = price, volume
			return true
		}
	}
	return false
}

// AlreadyExists checks to see if Item info already exists
// for a specific currency pair and asset type
func AlreadyExists(exchange string, p currency.Pair, assetType asset.Item, price, volume float64) bool {
	statMutex.Lock()
	defer statMutex.Unlock()
	return alreadyExistsRequiresLock(exchange, p, assetType, price, volume)
}

// SortExchangesByVolume sorts Item info by volume for a specific
// currency pair and asset type. Reverse will reverse the order from lowest to
// highest
func SortExchangesByVolume(p currency.Pair, assetType asset.Item, reverse bool) []Item {
	var result []Item
	statMutex.Lock()
	defer statMutex.Unlock()
	for x := range items {
		if items[x].Pair.EqualIncludeReciprocal(p) &&
			items[x].AssetType == assetType {
			result = append(result, items[x])
		}
	}

	sortItems(result, reverse, func(a, b Item) int { return cmp.Compare(a.Volume, b.Volume) })
	return result
}

// SortExchangesByPrice sorts Item info by volume for a specific
// currency pair and asset type. Reverse will reverse the order from lowest to
// highest
func SortExchangesByPrice(p currency.Pair, assetType asset.Item, reverse bool) []Item {
	var result []Item
	statMutex.Lock()
	defer statMutex.Unlock()
	for x := range items {
		if items[x].Pair.EqualIncludeReciprocal(p) &&
			items[x].AssetType == assetType {
			result = append(result, items[x])
		}
	}

	sortItems(result, reverse, func(a, b Item) int { return cmp.Compare(a.Price, b.Price) })
	return result
}

// sortItems sorts in place by cmpFn, or by its inverse when reverse is set
func sortItems(items []Item, reverse bool, cmpFn func(a, b Item) int) {
	if reverse {
		slices.SortFunc(items, func(a, b Item) int { return cmpFn(b, a) })
		return
	}
	slices.SortFunc(items, cmpFn)
}

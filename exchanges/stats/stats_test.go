package stats

import (
	"cmp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
)

const testExchange = "Okx"

// Tests and benchmarks replacing the package store must run serially.
func resetStats(tb testing.TB) {
	tb.Helper()
	items = nil
	clear(itemIndex)
}

func TestResetStats(t *testing.T) {
	resetStats(t)
	p := currency.NewBTCUSD()
	Append(testExchange, p, asset.Spot, 10, 20)
	resetStats(t)
	require.Empty(t, items, "reset must discard the stats")
	require.Empty(t, itemIndex, "reset must discard the corresponding indexes")
	Append(testExchange, p, asset.Spot, 30, 40)
	assert.Equal(t, []Item{{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 30, Volume: 40}}, items, "a new entry should start at the first index")
}

func TestAdd(t *testing.T) {
	resetStats(t)
	p := currency.NewBTCUSD()
	require.NoError(t, Add(testExchange, p, asset.Spot, 1200, 42), "adding BTC/USD must succeed")
	require.Error(t, Add("", p, asset.Empty, 0, 0), "invalid stats must be rejected")
	assert.Equal(t, []Item{{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 1200, Volume: 42}}, items, "invalid stats should leave the original entry intact")

	xbt := currency.NewPair(currency.XBT, currency.USD)
	require.NoError(t, Add(testExchange, xbt, asset.Spot, 1201, 43), "adding XBT/USD must update BTC/USD as well")
	eth := currency.NewPair(currency.ETH, currency.USDT)
	require.NoError(t, Add(testExchange, eth, asset.Spot, 300, 1000), "adding ETH/USDT must include ETH/USD")
	require.NoError(t, Add(testExchange, eth, asset.Spot, 301, 1001), "updating ETH/USDT must update both entries")
	assert.Equal(t, []Item{
		{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 1201, Volume: 43},
		{Exchange: testExchange, Pair: xbt, AssetType: asset.Spot, Price: 1201, Volume: 43},
		{Exchange: testExchange, Pair: currency.NewPair(currency.ETH, currency.USD), AssetType: asset.Spot, Price: 301, Volume: 1001},
		{Exchange: testExchange, Pair: eth, AssetType: asset.Spot, Price: 301, Volume: 1001},
	}, items, "aliases should update in place and retain the original pairs")
}

func TestAppend(t *testing.T) {
	resetStats(t)
	p := currency.NewBTCUSD()
	Append("sillyexchange", p, asset.Spot, 1000, 17)
	Append("sillyexchange", p, asset.Spot, 1234, 45)
	Append(testExchange, p, asset.Spot, 1, 2)
	Append(testExchange, p, asset.Futures, 3, 4)
	Append(testExchange, currency.NewBTCUSDT(), asset.Spot, 5, 6)
	Append(testExchange, p.Swap(), asset.Spot, 7, 8)
	assert.Equal(t, []Item{
		{Exchange: "sillyexchange", Pair: p, AssetType: asset.Spot, Price: 1234, Volume: 45},
		{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 7, Volume: 8},
		{Exchange: testExchange, Pair: p, AssetType: asset.Futures, Price: 3, Volume: 4},
		{Exchange: testExchange, Pair: currency.NewBTCUSDT(), AssetType: asset.Spot, Price: 5, Volume: 6},
	}, items, "only the matching exchange, asset and pair should be updated")
}

func TestAlreadyExistsRequiresLock(t *testing.T) {
	p := currency.NewBTCUSD()
	formatted := p.Lower()
	formatted.Delimiter = "-"
	for _, tc := range []struct {
		name, exchange string
		pair           currency.Pair
		assetType      asset.Item
		found          bool
	}{
		{"same pair", testExchange, p, asset.Spot, true},
		{"different format", testExchange, formatted, asset.Spot, true},
		{"reciprocal", testExchange, formatted.Swap(), asset.Spot, true},
		{"different exchange case", "OKX", p, asset.Spot, false},
		{"different asset", testExchange, p, asset.Futures, false},
		{"different quote", testExchange, currency.NewBTCUSDT(), asset.Spot, false},
		{"different base", testExchange, currency.NewPair(currency.ETH, currency.USD), asset.Spot, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetStats(t)
			Append(testExchange, p, asset.Spot, 10, 20)
			statMutex.Lock()
			found := alreadyExistsRequiresLock(tc.exchange, tc.pair, tc.assetType, 30, 40)
			statMutex.Unlock()
			assert.Equal(t, tc.found, found, "the lookup should match only the same market")
			want := Item{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 10, Volume: 20}
			if tc.found {
				want.Price, want.Volume = 30, 40
			}
			assert.Equal(t, []Item{want}, items, "the update should preserve the original pair and change only the matching values")
		})
	}

	t.Run("distinct currencies with the same symbol", func(t *testing.T) {
		resetStats(t)
		other := p
		other.Base.Item = &currency.Item{Symbol: p.Base.Item.Symbol, Lower: p.Base.Item.Lower}
		require.Equal(t, p.String(), other.String(), "both pairs must have the same display symbol")
		require.NotSame(t, p.Base.Item, other.Base.Item, "the base currencies must have different identities")
		Append(testExchange, p, asset.Spot, 10, 20)
		Append(testExchange, other, asset.Spot, 30, 40)
		statMutex.Lock()
		found := alreadyExistsRequiresLock(testExchange, other.Swap(), asset.Spot, 50, 60)
		statMutex.Unlock()
		require.True(t, found, "the reciprocal pair must match the second currency")
		assert.Equal(t, []Item{
			{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 10, Volume: 20},
			{Exchange: testExchange, Pair: other, AssetType: asset.Spot, Price: 50, Volume: 60},
		}, items, "the first currency should keep its own stats")
	})
}

func TestAlreadyExists(t *testing.T) {
	resetStats(t)
	p := currency.NewBTCUSD()
	assert.False(t, AlreadyExists(testExchange, p, asset.Spot, 1200, 42), "an empty store should miss")
	Append(testExchange, p, asset.Spot, 1, 2)
	assert.True(t, AlreadyExists(testExchange, p, asset.Spot, 1200, 42), "an existing market should be updated")
	assert.False(t, AlreadyExists("bla", currency.NewPair(currency.NewCode("dii"), currency.USD), asset.Spot, 1234, 123), "an unknown market should miss")
	assert.Equal(t, []Item{{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 1200, Volume: 42}}, items, "a miss should not insert or update stats")
}

func setupExchangeStats(t *testing.T) (first, second, third Item) {
	t.Helper()
	resetStats(t)
	p := currency.NewBTCUSD()
	first = Item{Exchange: testExchange, Pair: p, AssetType: asset.Spot, Price: 1200, Volume: 42}
	second = Item{Exchange: "sillyexchange", Pair: p, AssetType: asset.Spot, Price: 1234, Volume: 45}
	third = Item{Exchange: "third", Pair: p, AssetType: asset.Spot, Price: 1170, Volume: 44}
	for _, entry := range []Item{first, second, third} {
		Append(entry.Exchange, entry.Pair, entry.AssetType, entry.Price, entry.Volume)
	}
	Append(testExchange, currency.NewPair(currency.ETH, currency.USD), asset.Spot, 100, 10)
	Append(testExchange, p, asset.Futures, 5000, 100)
	return first, second, third
}

func TestSetupExchangeStats(t *testing.T) {
	resetStats(t)
	Append("old", currency.NewBTCUSD(), asset.Spot, 5, 6)
	first, second, third := setupExchangeStats(t)
	assert.Equal(t, []Item{
		first, second, third,
		{Exchange: testExchange, Pair: currency.NewPair(currency.ETH, currency.USD), AssetType: asset.Spot, Price: 100, Volume: 10},
		{Exchange: testExchange, Pair: currency.NewBTCUSD(), AssetType: asset.Futures, Price: 5000, Volume: 100},
	}, items, "the fixture should replace the existing store with the ranking and filter cases")
	assert.Len(t, itemIndex, len(items), "only the fixture markets should remain indexed")
}

func TestSortExchangesByVolume(t *testing.T) {
	first, second, third := setupExchangeStats(t)
	for _, tc := range []struct {
		name    string
		reverse bool
		want    []Item
	}{
		{"descending", true, []Item{second, third, first}},
		{"ascending", false, []Item{first, third, second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := SortExchangesByVolume(first.Pair, asset.Spot, tc.reverse)
			assert.Equal(t, tc.want, got, "exchanges should be ordered by volume")
		})
	}
}

func TestSortExchangesByPrice(t *testing.T) {
	first, second, third := setupExchangeStats(t)
	for _, tc := range []struct {
		name    string
		reverse bool
		want    []Item
	}{
		{"descending", true, []Item{second, first, third}},
		{"ascending", false, []Item{third, first, second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := SortExchangesByPrice(first.Pair, asset.Spot, tc.reverse)
			assert.Equal(t, tc.want, got, "exchanges should be ordered by price")
		})
	}
}

func TestSortItems(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		reverse bool
		want    []float64
	}{
		{
			name: "ascending",
			want: []float64{1, 2, 2, 3},
		},
		{
			name:    "descending",
			reverse: true,
			want:    []float64{3, 2, 2, 1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			items := []Item{
				{Price: 2},
				{Price: 3},
				{Price: 1},
				{Price: 2},
			}
			sortItems(items, tc.reverse, func(a, b Item) int { return cmp.Compare(a.Price, b.Price) })

			got := make([]float64, len(items))
			for i := range items {
				got[i] = items[i].Price
			}
			assert.Equal(t, tc.want, got, "sortItems should order the prices")
		})
	}

	assert.NotPanics(t, func() { sortItems(nil, true, func(a, b Item) int { return cmp.Compare(a.Price, b.Price) }) },
		"sortItems should accept a nil slice")
}

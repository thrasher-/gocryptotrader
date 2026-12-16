package exchange

import (
	"math"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"golang.org/x/time/rate"
)

const rateLimitDelta = 1e-12

// RateLimitSpec describes the expected rate, optional weight and optional shared budget pool for
// a single endpoint in AssertRateLimitDefinitions.
type RateLimitSpec struct {
	// Name is an optional label used in failure messages; when empty, Endpoint is formatted.
	Name string
	// Endpoint is the endpoint key looked up in the definitions map.
	Endpoint request.EndpointLimit
	// RequestsPerSecond is the expected limiter rate in actions per second (or math.Inf(1) for rate.Inf).
	RequestsPerSecond float64
	// Weight, when positive, is asserted against limiter.Weight().
	Weight request.Weight
	// Pool, when non-empty, groups endpoints expected to share an underlying limiter budget.
	// Endpoints with the same Pool must share a budget; endpoints in distinct named Pools must not.
	Pool string
}

// AssertRateLimitDefinitions verifies that defs configures every endpoint in specs with its
// expected rate, weight and pool-sharing relationships.
func AssertRateLimitDefinitions(tb testing.TB, defs request.RateLimitDefinitions, specs ...RateLimitSpec) {
	tb.Helper()
	require.NotNil(tb, defs, "rate limit definitions must not be nil")
	require.NotEmpty(tb, specs, "rate limit specs must not be empty")

	for i, spec := range specs {
		label := spec.Name
		if label == "" {
			label = "endpoint"
		}
		limiter, ok := defs[spec.Endpoint]
		require.Truef(tb, ok, "%s (%d) must be present in rate limit definitions", label, spec.Endpoint)
		require.NotNilf(tb, limiter, "%s (%d) limiter must not be nil", label, spec.Endpoint)

		if math.IsInf(spec.RequestsPerSecond, 1) {
			assert.Equalf(tb, rate.Inf, limiter.Limit(), "%s (%d) should have an unrestricted limit", label, spec.Endpoint)
		} else {
			assert.InDeltaf(tb, spec.RequestsPerSecond, float64(limiter.Limit()), rateLimitDelta, "%s (%d) rate should match", label, spec.Endpoint)
		}
		if spec.Weight > 0 {
			assert.Equalf(tb, spec.Weight, limiter.Weight(), "%s (%d) weight should match", label, spec.Endpoint)
		}

		if spec.Pool == "" {
			continue
		}
		for j := range i {
			other := specs[j]
			if other.Pool == "" {
				continue
			}
			otherLimiter := defs[other.Endpoint]
			if spec.Pool == other.Pool {
				assert.Truef(tb, limiter.SharesBudgetWith(otherLimiter), "endpoints %d and %d in pool %q should share a budget", spec.Endpoint, other.Endpoint, spec.Pool)
			} else {
				assert.Falsef(tb, limiter.SharesBudgetWith(otherLimiter), "endpoints %d (%q) and %d (%q) should not share a budget", spec.Endpoint, spec.Pool, other.Endpoint, other.Pool)
			}
		}
	}
}

// AssertSharedRateLimitBudgets verifies that two separate exchange instances created via
// SetDefaults own distinct requesters that share every endpoint budget with expected and with each
// other, and that calling SetDefaults again replaces the requester while preserving shared budgets.
func AssertSharedRateLimitBudgets[T any, PT interface {
	*T
	exchange.IBotExchange
}](tb testing.TB, expected request.RateLimitDefinitions) {
	tb.Helper()
	require.NotEmpty(tb, expected, "expected rate limit definitions must not be empty")

	first := PT(new(T))
	first.SetDefaults()
	second := PT(new(T))
	second.SetDefaults()

	firstReq := first.GetBase().Requester
	secondReq := second.GetBase().Requester
	require.NotNil(tb, firstReq, "first exchange requester must be configured")
	require.NotNil(tb, secondReq, "second exchange requester must be configured")
	assert.NotSame(tb, firstReq, secondReq, "separate exchange instances should own separate requesters")

	firstDefs := firstReq.GetRateLimiterDefinitions()
	secondDefs := secondReq.GetRateLimiterDefinitions()
	require.Len(tb, firstDefs, len(expected), "first requester must receive all rate limits")
	require.Len(tb, secondDefs, len(expected), "second requester must receive all rate limits")

	for endpoint, limiter := range expected {
		require.Containsf(tb, firstDefs, endpoint, "first requester must define endpoint %v", endpoint)
		require.Containsf(tb, secondDefs, endpoint, "second requester must define endpoint %v", endpoint)
		assert.Truef(tb, limiter.SharesBudgetWith(firstDefs[endpoint]), "first requester should share the package budget for endpoint %v", endpoint)
		assert.Truef(tb, firstDefs[endpoint].SharesBudgetWith(secondDefs[endpoint]), "separate exchanges should share the budget for endpoint %v", endpoint)
	}

	first.SetDefaults()
	reinitReq := first.GetBase().Requester
	require.NotNil(tb, reinitReq, "reinitialised requester must be configured")
	assert.NotSame(tb, firstReq, reinitReq, "reinitialisation should replace the requester")

	reinitDefs := reinitReq.GetRateLimiterDefinitions()
	require.Len(tb, reinitDefs, len(expected), "reinitialised requester must receive all rate limits")
	for endpoint, limiter := range firstDefs {
		require.Containsf(tb, reinitDefs, endpoint, "reinitialised requester must define endpoint %v", endpoint)
		assert.Truef(tb, limiter.SharesBudgetWith(reinitDefs[endpoint]), "reinitialisation should preserve the budget for endpoint %v", endpoint)
	}
}

// AssertIndependentRateLimitBudgets verifies that first and second define every endpoint present
// in prod with matching rates and weights, while keeping budgets independent of each other and prod.
func AssertIndependentRateLimitBudgets(tb testing.TB, first, second, prod request.RateLimitDefinitions) {
	tb.Helper()
	require.NotEmpty(tb, prod, "production rate limits must not be empty")
	require.Len(tb, first, len(prod), "first budget set must cover every production endpoint")
	require.Len(tb, second, len(prod), "second budget set must cover every production endpoint")

	for endpoint, prodLimiter := range prod {
		require.Containsf(tb, first, endpoint, "first budget set must define endpoint %v", endpoint)
		require.Containsf(tb, second, endpoint, "second budget set must define endpoint %v", endpoint)
		firstLimiter := first[endpoint]
		secondLimiter := second[endpoint]
		if prodLimiter == nil {
			assert.Nilf(tb, firstLimiter, "first budget set should keep nil limiter for endpoint %v", endpoint)
			assert.Nilf(tb, secondLimiter, "second budget set should keep nil limiter for endpoint %v", endpoint)
			continue
		}
		require.NotNilf(tb, firstLimiter, "first budget set must not have nil limiter for endpoint %v", endpoint)
		require.NotNilf(tb, secondLimiter, "second budget set must not have nil limiter for endpoint %v", endpoint)
		assert.Falsef(tb, firstLimiter.SharesBudgetWith(secondLimiter), "independent budgets should not share endpoint %v", endpoint)
		assert.Falsef(tb, firstLimiter.SharesBudgetWith(prodLimiter), "test budgets should not share production endpoint %v", endpoint)
		assert.Equal(tb, prodLimiter.Limit(), firstLimiter.Limit(), "fresh budgets should retain production rates")
		assert.Equal(tb, prodLimiter.Weight(), firstLimiter.Weight(), "fresh budgets should retain production weights")
	}
}

const countingRateLimitBurst = 1_000_000

type countedEndpoint struct {
	limiter  *rate.Limiter
	weight   request.Weight
	baseline float64
}

// RateLimitCounter observes tokens drawn from definitions constructed by NewCountingRateLimits
// without waiting or consuming production rate-limit budgets.
type RateLimitCounter struct {
	mu        sync.Mutex
	endpoints map[any]*countedEndpoint
}

// NewCountingRateLimits clones src into a RateLimitDefinitions map whose every non-nil endpoint
// owns a zero-refill, high-burst limiter preserving src's weights. Admissions succeed immediately
// without sleeping and can be inspected via the returned RateLimitCounter.
func NewCountingRateLimits(tb testing.TB, src request.RateLimitDefinitions) (request.RateLimitDefinitions, *RateLimitCounter) {
	tb.Helper()
	require.NotEmpty(tb, src, "source rate limit definitions must not be empty")

	defs := make(request.RateLimitDefinitions, len(src))
	counter := &RateLimitCounter{
		endpoints: make(map[any]*countedEndpoint, len(src)),
	}
	for ep, srcLimiter := range src {
		if srcLimiter == nil {
			defs[ep] = nil
			continue
		}
		lim := rate.NewLimiter(0, countingRateLimitBurst)
		defs[ep] = request.GetRateLimiterWithWeight(lim, srcLimiter.Weight())
		counter.endpoints[ep] = &countedEndpoint{
			limiter:  lim,
			weight:   srcLimiter.Weight(),
			baseline: countingRateLimitBurst,
		}
	}
	return defs, counter
}

// WeightUsed returns the total weight drawn from endpoint since construction or the last Reset.
func (c *RateLimitCounter) WeightUsed(endpoint request.EndpointLimit) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.endpoints[endpoint]
	if !ok {
		return 0
	}
	used := entry.baseline - entry.limiter.Tokens()
	return int(math.Round(used))
}

// Calls returns the number of requests admitted for endpoint since construction or the last Reset.
func (c *RateLimitCounter) Calls(endpoint request.EndpointLimit) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.endpoints[endpoint]
	if !ok || entry.weight == 0 {
		return 0
	}
	used := math.Round(entry.baseline - entry.limiter.Tokens())
	return int(used) / int(entry.weight)
}

// Reset zeroes all counters by snapshotting each limiter's current token balance.
func (c *RateLimitCounter) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.endpoints {
		entry.baseline = entry.limiter.Tokens()
	}
}

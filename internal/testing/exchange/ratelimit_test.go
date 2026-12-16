package exchange

import (
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/htx"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
	"golang.org/x/time/rate"
)

type sharedRateLimitExch struct {
	sharedtestvalues.CustomEx
}

var testSharedRateLimits = request.RateLimitDefinitions{
	request.Unset:  request.NewRateLimitWithWeight(time.Second, 10, 1),
	request.Auth:   request.NewRateLimitWithWeight(time.Second, 5, 2),
	request.UnAuth: request.NewRateLimitWithWeight(time.Second, 20, 1),
}

func (s *sharedRateLimitExch) GetBase() *exchange.Base { return &s.Base }

func (s *sharedRateLimitExch) SetDefaults() {
	s.Name = "sharedRateLimitExch"
	var err error
	s.Requester, err = request.New(s.Name, new(http.Client), request.WithLimiter(testSharedRateLimits))
	if err != nil {
		panic(err)
	}
}

func TestAssertRateLimitDefinitions(t *testing.T) {
	t.Parallel()

	sharedPool := request.NewRateLimit(time.Second, 10)
	otherPool := request.NewRateLimit(3*time.Second, 1)
	unrestricted := rate.NewLimiter(rate.Inf, 1)

	defs := request.RateLimitDefinitions{
		request.Unset:            request.GetRateLimiterWithWeight(sharedPool, 1),
		request.Auth:             request.GetRateLimiterWithWeight(sharedPool, 5),
		request.UnAuth:           request.GetRateLimiterWithWeight(otherPool, 1),
		request.EndpointLimit(9): request.GetRateLimiterWithWeight(unrestricted, 1),
	}

	AssertRateLimitDefinitions(t, defs,
		RateLimitSpec{Name: "unset", Endpoint: request.Unset, RequestsPerSecond: 10, Weight: 1, Pool: "shared"},
		RateLimitSpec{Name: "auth", Endpoint: request.Auth, RequestsPerSecond: 10, Weight: 5, Pool: "shared"},
		RateLimitSpec{Name: "unauth", Endpoint: request.UnAuth, RequestsPerSecond: 1.0 / 3, Weight: 1, Pool: "other"},
		RateLimitSpec{Endpoint: request.EndpointLimit(9), RequestsPerSecond: math.Inf(1)},
	)

	t.Run("detects wrong pool sharing", func(t *testing.T) {
		t.Parallel()
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() {
			AssertRateLimitDefinitions(rec, defs,
				RateLimitSpec{Endpoint: request.Unset, RequestsPerSecond: 10, Pool: "a"},
				RateLimitSpec{Endpoint: request.Auth, RequestsPerSecond: 10, Pool: "b"},
			)
		})
		assert.True(t, rec.Failed(), "unexpected shared pool should fail")
		assert.Contains(t, rec.FailureText(), "should not share a budget", "failure should explain pool mismatch")
	})

	t.Run("detects missing shared pool", func(t *testing.T) {
		t.Parallel()
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() {
			AssertRateLimitDefinitions(rec, defs,
				RateLimitSpec{Endpoint: request.Unset, RequestsPerSecond: 10, Pool: "same"},
				RateLimitSpec{Endpoint: request.UnAuth, RequestsPerSecond: 1.0 / 3, Pool: "same"},
			)
		})
		assert.True(t, rec.Failed(), "separate limiters in same pool should fail")
		assert.Contains(t, rec.FailureText(), "should share a budget", "failure should explain missing sharing")
	})
}

func TestAssertSharedRateLimitBudgets(t *testing.T) {
	t.Parallel()
	AssertSharedRateLimitBudgets[sharedRateLimitExch](t, testSharedRateLimits)

	// Verify against a real exchange package as well.
	sample := new(htx.Exchange)
	sample.SetDefaults()
	AssertSharedRateLimitBudgets[htx.Exchange](t, sample.Requester.GetRateLimiterDefinitions())
}

func TestAssertIndependentRateLimitBudgets(t *testing.T) {
	t.Parallel()
	makeDefs := func() request.RateLimitDefinitions {
		return request.RateLimitDefinitions{
			request.Unset:  request.NewRateLimitWithWeight(time.Second, 10, 1),
			request.Auth:   request.NewRateLimitWithWeight(time.Second, 5, 2),
			request.UnAuth: nil,
		}
	}
	prod := makeDefs()
	AssertIndependentRateLimitBudgets(t, makeDefs(), makeDefs(), prod)

	t.Run("fails when budgets are shared with production", func(t *testing.T) {
		t.Parallel()
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() {
			AssertIndependentRateLimitBudgets(rec, prod, makeDefs(), prod)
		})
		assert.True(t, rec.Failed(), "sharing production budget should fail")
		assert.Contains(t, rec.FailureText(), "should not share production", "failure should identify shared production budget")
	})
}

func TestNewCountingRateLimits(t *testing.T) {
	t.Parallel()

	src := request.RateLimitDefinitions{
		request.Unset:  request.NewRateLimitWithWeight(time.Hour, 1, 1),
		request.Auth:   request.NewRateLimitWithWeight(time.Hour, 1, 5),
		request.UnAuth: nil,
	}
	defs, counter := NewCountingRateLimits(t, src)
	require.Nil(t, defs[request.UnAuth], "nil source endpoint must stay nil")

	req, err := request.New("counting-test", new(http.Client), request.WithLimiter(defs))
	require.NoError(t, err, "request.New must not error")

	require.NoError(t, req.InitiateRateLimit(t.Context(), request.Unset), "InitiateRateLimit must admit immediately")
	require.NoError(t, req.InitiateRateLimit(t.Context(), request.Auth), "InitiateRateLimit must admit weighted endpoint immediately")
	require.NoError(t, req.InitiateRateLimit(t.Context(), request.Auth), "second admission must not block")

	assert.Equal(t, 1, counter.WeightUsed(request.Unset), "Unset weight used should be 1")
	assert.Equal(t, 1, counter.Calls(request.Unset), "Unset calls should be 1")
	assert.Equal(t, 10, counter.WeightUsed(request.Auth), "Auth weight used should reflect 2 calls of weight 5")
	assert.Equal(t, 2, counter.Calls(request.Auth), "Auth calls should be 2")
	assert.Zero(t, counter.WeightUsed(request.UnAuth), "nil endpoint should report 0 weight")
	assert.Zero(t, counter.Calls(request.UnAuth), "nil endpoint should report 0 calls")

	counter.Reset()
	assert.Zero(t, counter.WeightUsed(request.Auth), "Reset should zero weight counters")
	assert.Zero(t, counter.Calls(request.Auth), "Reset should zero call counters")

	require.NoError(t, req.InitiateRateLimit(t.Context(), request.Auth), "post-reset admission must succeed")
	assert.Equal(t, 5, counter.WeightUsed(request.Auth), "post-reset weight should count only new calls")
	assert.Equal(t, 1, counter.Calls(request.Auth), "post-reset calls should be 1")
}

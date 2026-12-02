package htx

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/currency"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

const (
	// canManipulateRealOrders lets live tests with credentials change the account they act for: place and cancel
	// orders priced away from the market, and change and restore account settings
	canManipulateRealOrders = false
	// missingOrderMessage is HTX's refusal of an order it does not hold, in HTX's spelling
	missingOrderMessage = "This order doesnt exist."
	// manualCancellationSource is HTX's description of an order cancelled on its website, in HTX's spelling
	manualCancellationSource = "Manual cancelation - Web"
	// testAPIKey and testAPISecret are placeholder credentials, which the mock responses and the test servers accept
	testAPIKey    = "mock-api-key"
	testAPISecret = "mock-api-secret"
	// testServerRequestLimit is the most requests a test server answers, several times as many as any test sends one,
	// so a pager no longer advancing fails its test rather than hangs it
	testServerRequestLimit = 100
)

var (
	_ exchange.IBotExchange = (*Exchange)(nil)
	e *Exchange

	btcFutureDatedPair currency.Pair
	btccwPair          = currency.NewPair(currency.BTC, currency.NewCode("CW"))
	btcusdPair         = currency.NewPairWithDelimiter("BTC", "USD", "-")
	btcusdtPair        = currency.NewPairWithDelimiter("BTC", "USDT", "-")
	ethusdPair         = currency.NewPairWithDelimiter("ETH", "USD", "-")
	ethusdtPair        = currency.NewPairWithDelimiter("ETH", "USDT", "-")

	// liveAccountMu keeps live tests reading the account apart from live tests changing it
	liveAccountMu sync.RWMutex
)

// liveCredentials keeps an explicitly configured key pair together when choosing the credential source
func liveCredentials(key, secret string) *accounts.Credentials {
	if key == "" && secret == "" {
		key, secret = os.Getenv("HTX_API_KEY"), os.Getenv("HTX_API_SECRET")
	}
	return &accounts.Credentials{Key: key, Secret: secret}
}

func TestLiveCredentials(t *testing.T) {
	// Environment settings are process-wide
	t.Setenv("HTX_API_KEY", "environment-key")
	t.Setenv("HTX_API_SECRET", "environment-secret")
	for _, tc := range []struct {
		name, key, secret, wantKey, wantSecret string
	}{
		{name: "environment fallback", wantKey: "environment-key", wantSecret: "environment-secret"},
		{name: "configured pair", key: "configured-key", secret: "configured-secret", wantKey: "configured-key", wantSecret: "configured-secret"},
		{name: "configured key only", key: "configured-key", wantKey: "configured-key"},
		{name: "configured secret only", secret: "configured-secret", wantSecret: "configured-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := liveCredentials(tc.key, tc.secret)
			assert.Equal(t, &accounts.Credentials{Key: tc.wantKey, Secret: tc.wantSecret}, got, "credentials should come from one configured source")
		})
	}
	t.Run("unset sources", func(t *testing.T) {
		t.Setenv("HTX_API_KEY", "")
		t.Setenv("HTX_API_SECRET", "")
		assert.Equal(t, new(accounts.Credentials), liveCredentials("", ""), "missing sources should leave credentials unset")
	})
}

// setTestCredentials enables authenticated support with the given credentials
func setTestCredentials(ex *Exchange, creds *accounts.Credentials) {
	ex.API.AuthenticatedSupport = true
	ex.API.AuthenticatedWebsocketSupport = true
	ex.SetCredentials(creds)
}

// skipLiveWithoutCredentials skips a live test of an authenticated endpoint when no credentials are set; mock tests
// always run against the recorded responses
func skipLiveWithoutCredentials(tb testing.TB) {
	tb.Helper()
	if mockTests {
		return
	}
	sharedtestvalues.SkipTestIfCredentialsUnset(tb, e)
	liveAccountMu.RLock()
	tb.Cleanup(liveAccountMu.RUnlock)
}

// skipLiveUnlessCanManipulate skips a live test that changes the account unless credentials are set and
// canManipulateRealOrders allows it; mock tests always run against the recorded responses
func skipLiveUnlessCanManipulate(tb testing.TB) {
	tb.Helper()
	if mockTests {
		return
	}
	sharedtestvalues.SkipTestIfCredentialsUnset(tb, e, canManipulateRealOrders)
	liveAccountMu.Lock()
	tb.Cleanup(liveAccountMu.Unlock)
}

// newTestServerExchange returns an exchange, with placeholder credentials, whose REST requests the handler serves, for
// responses the mock recording cannot express, such as malformed payloads, errors and page sequences
func newTestServerExchange(t *testing.T, handler http.Handler) *Exchange {
	t.Helper()
	ex := new(Exchange)
	require.NoError(t, testexch.Setup(ex), "Setup must not error")
	require.NoError(t, ex.DisableRateLimiter(), "DisableRateLimiter must not error")
	ex.Name = t.Name()
	setTestCredentials(ex, &accounts.Credentials{Key: testAPIKey, Secret: testAPISecret})
	var requests atomic.Int64
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := requests.Add(1); n > testServerRequestLimit {
			// Reported once, as a client that keeps sending would otherwise fill the test's log
			if n == testServerRequestLimit+1 {
				assert.Failf(t, "the test server should receive no more requests than its limit", "at most %d, not %s %s", testServerRequestLimit, r.Method, r.URL.Path)
			}
			http.Error(w, "too many requests", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler.ServeHTTP(w, r)
	}))
	require.NoError(t, ex.SetHTTPClient(server.Client()), "SetHTTPClient must not error")
	for _, ep := range []exchange.URL{exchange.RestSpot, exchange.RestFutures, exchange.RestUSDTMargined} {
		require.NoErrorf(t, ex.API.Endpoints.SetRunningURL(ep.String(), server.URL), "SetRunningURL must not error for %s", ep)
	}
	return ex
}

func TestNewTestServerExchange(t *testing.T) {
	t.Parallel()
	var requests atomic.Int64
	ex := newTestServerExchange(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "/v1/common/timestamp", r.URL.Path, "the request should reach the test server's path")
		_, err := w.Write([]byte(`{"status":"ok","data":1700000000000}`))
		assert.NoError(t, err, "Write should not error")
	}))
	assert.Equal(t, t.Name(), ex.Name, "the exchange should be named after the test")
	assert.True(t, sharedtestvalues.AreAPICredentialsSet(ex), "the exchange should carry placeholder credentials")
	_, err := ex.GetCurrentServerTime(t.Context())
	require.NoError(t, err, "GetCurrentServerTime must not error against the test server")
	assert.Equal(t, int64(1), requests.Load(), "the test server should serve the request")
}

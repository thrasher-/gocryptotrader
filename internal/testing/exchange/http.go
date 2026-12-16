package exchange

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/config"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
)

type mockHTTPOptions struct {
	configure       []func(*config.Exchange)
	pathSuffix      []string
	endpoints       []exchange.URL
	credentials     *accounts.Credentials
	credentialsSet  bool
	checkAuth       bool
	keepRateLimiter bool
	requestLimit    int
	requestLimitSet bool
	name            string
	nameSet         bool
}

// MockHTTPOption configures an exchange created by MockHTTPHandler.
type MockHTTPOption func(*mockHTTPOptions)

// WithConfig applies configure to the exchange's copy of its test config before Setup runs.
// Multiple WithConfig options run in the order passed.
func WithConfig(configure func(*config.Exchange)) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		if configure != nil {
			o.configure = append(o.configure, configure)
		}
	}
}

// WithVerbose overrides the exchange's Verbose configuration flag before Setup runs.
func WithVerbose(verbose bool) MockHTTPOption {
	return WithConfig(func(c *config.Exchange) {
		c.Verbose = verbose
	})
}

// WithPathSuffix appends path elements to the mock server URL before configuring endpoints,
// for example "/" or "/api/v4/".
func WithPathSuffix(elems ...string) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.pathSuffix = append(o.pathSuffix, elems...)
	}
}

// WithEndpoints restricts endpoint rewriting to the given exchange URL keys instead of rewriting
// every endpoint in the exchange's URL map.
func WithEndpoints(urls ...exchange.URL) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.endpoints = append(o.endpoints, urls...)
	}
}

// WithCredentials enables REST authentication support and installs creds on the mock exchange.
func WithCredentials(creds *accounts.Credentials) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.credentials = creds
		o.credentialsSet = true
	}
}

// WithAuthCheck keeps SkipAuthCheck disabled so tests can exercise credential validation paths.
func WithAuthCheck() MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.checkAuth = true
	}
}

// WithRateLimiter keeps the exchange's rate limiter enabled instead of disabling it for local mock requests.
func WithRateLimiter() MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.keepRateLimiter = true
	}
}

// WithRequestLimit wraps the mock server handler in MaxRequests so runaway loops fail promptly.
func WithRequestLimit(limit int) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.requestLimit = limit
		o.requestLimitSet = true
	}
}

// WithName overrides the exchange's Name after Setup completes, isolating global caches such as
// the ticker and orderbook registries between tests.
func WithName(name string) MockHTTPOption {
	return func(o *mockHTTPOptions) {
		o.name = name
		o.nameSet = true
	}
}

// WithIsolatedName overrides the exchange's Name after Setup completes with IsolatedName(tb).
func WithIsolatedName(tb testing.TB) MockHTTPOption {
	tb.Helper()
	return WithName(IsolatedName(tb))
}

// IsolatedName returns a deterministic exchange name derived from tb.Name() with path separators
// replaced, so parallel tests do not collide in global registries keyed on exchange name.
func IsolatedName(tb testing.TB) string {
	tb.Helper()
	return strings.ReplaceAll(tb.Name(), "/", "-")
}

// New creates a fresh exchange instance configured from its testdata/configtest.json entry,
// applying any non-nil configure callbacks in order before Setup runs.
func New[T any, PT interface {
	*T
	exchange.IBotExchange
}](tb testing.TB, configure ...func(*config.Exchange)) *T {
	tb.Helper()
	var fn func(*config.Exchange)
	if len(configure) > 0 {
		fn = func(exchConf *config.Exchange) {
			for _, cb := range configure {
				if cb != nil {
					cb(exchConf)
				}
			}
		}
	}
	e := PT(new(T))
	require.NoError(tb, SetupWithConfig(e, fn), "Test exchange Setup must not error")
	return e
}

// NewIsolated creates a fresh exchange instance via New and assigns IsolatedName(tb) to its Base
// Name so parallel tests stay isolated in global ticker and orderbook caches.
func NewIsolated[T any, PT interface {
	*T
	exchange.IBotExchange
}](tb testing.TB, configure ...func(*config.Exchange)) *T {
	tb.Helper()
	e := PT(New[T, PT](tb, configure...))
	e.GetBase().Name = IsolatedName(tb)
	return e
}

// CleanupWithTimeout registers a tb.Cleanup callback that runs fn with a fresh, non-cancelled
// timeout context, suitable for live or remote teardown that must succeed after tb.Context ends.
func CleanupWithTimeout(tb testing.TB, timeout time.Duration, fn func(context.Context)) {
	tb.Helper()
	require.Positive(tb, timeout, "cleanup timeout must be positive")
	require.NotNil(tb, fn, "cleanup callback must not be nil")
	tb.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		fn(ctx)
	})
}

// MockHTTPHandler creates an isolated exchange instance backed by an in-memory httptest server
// serving h. By default it sets SkipAuthCheck, disables the rate limiter so mock requests do not
// contend for package-shared budgets, attaches the server's HTTP client and points every endpoint
// in the exchange's URL map at the server.
func MockHTTPHandler[T any, PT interface {
	*T
	exchange.IBotExchange
}](tb testing.TB, h http.Handler, opts ...MockHTTPOption) *T {
	tb.Helper()
	require.NoError(tb, common.NilGuard(h), "handler must not be nil")

	var cfg mockHTTPOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	if cfg.requestLimitSet {
		h = MaxRequests(tb, cfg.requestLimit, h)
	}
	if cfg.credentialsSet {
		require.NotNil(tb, cfg.credentials, "credentials must not be nil")
	}
	if cfg.nameSet {
		require.NotEmpty(tb, cfg.name, "exchange name must not be empty")
	}

	e := PT(New[T, PT](tb, cfg.configure...))

	b := e.GetBase()
	if cfg.nameSet {
		b.Name = cfg.name
	}
	b.SkipAuthCheck = !cfg.checkAuth
	if cfg.credentialsSet {
		b.API.AuthenticatedSupport = true
		b.SetCredentials(cfg.credentials)
	}
	if !cfg.keepRateLimiter {
		if err := b.DisableRateLimiter(); err != nil && !errors.Is(err, request.ErrRateLimiterAlreadyDisabled) {
			require.NoError(tb, err, "DisableRateLimiter must not error")
		}
	}

	srv := httptest.NewTestServer(tb, h)
	require.NoError(tb, b.SetHTTPClient(srv.Client()), "SetHTTPClient must not error")

	serverURL := srv.URL
	if len(cfg.pathSuffix) > 0 {
		joined, err := url.JoinPath(serverURL, cfg.pathSuffix...)
		require.NoError(tb, err, "url.JoinPath must not error")
		serverURL = joined
	}

	if len(cfg.endpoints) > 0 {
		for _, ep := range cfg.endpoints {
			require.NoErrorf(tb, b.API.Endpoints.SetRunningURL(ep.String(), serverURL), "SetRunningURL must not error for %s", ep)
		}
	} else {
		for k := range b.API.Endpoints.GetURLMap() {
			require.NoErrorf(tb, b.API.Endpoints.SetRunningURL(k, serverURL), "SetRunningURL must not error for %s", k)
		}
	}

	return e
}

// MaxRequests serves the first limit requests with next and fails tb while replying with
// HTTP 400 Bad Request for any further request. This bounds pagination and retry loops so a
// regression fails immediately instead of stalling until go test's timeout.
func MaxRequests(tb testing.TB, limit int, next http.Handler) http.Handler {
	tb.Helper()
	require.Positive(tb, limit, "request limit must be positive")
	require.NoError(tb, common.NilGuard(next), "handler must not be nil")

	var served atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := served.Add(1); n > int64(limit) {
			assert.Failf(tb, "mock request limit exceeded", "request %d to %s %s should not exceed limit of %d", n, r.Method, r.URL.RequestURI(), limit)
			http.Error(w, "mock request limit exceeded", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RejectDuplicateRequests records the non-empty key returned by keyFn for each request and fails
// tb while replying with HTTP 400 Bad Request if the same key is requested again. Returning an
// empty key bypasses duplicate detection for that request.
func RejectDuplicateRequests(tb testing.TB, keyFn func(*http.Request) string, next http.Handler) http.Handler {
	tb.Helper()
	require.NotNil(tb, keyFn, "keyFn must not be nil")
	require.NoError(tb, common.NilGuard(next), "handler must not be nil")

	var mu sync.Mutex
	seen := make(common.Seen[string])
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key := keyFn(r); key != "" {
			mu.Lock()
			repeated := seen.CheckAndRecord(key)
			mu.Unlock()
			if repeated {
				assert.Failf(tb, "duplicate mock request", "request key %q for %s %s should not be repeated", key, r.Method, r.URL.RequestURI())
				http.Error(w, "duplicate mock request", http.StatusBadRequest)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type suffixRoute struct {
	suffix string
	body   string
}

// JSONRoutes returns a handler that matches requests by longest URL path suffix and writes the
// corresponding JSON body. Unmatched paths fail tb and receive HTTP 404 Not Found.
func JSONRoutes(tb testing.TB, bySuffix map[string]string) http.Handler {
	tb.Helper()
	require.NotEmpty(tb, bySuffix, "routes must not be empty")

	routes := make([]suffixRoute, 0, len(bySuffix))
	for suffix, body := range bySuffix {
		require.NotEmpty(tb, suffix, "route suffix must not be empty")
		routes = append(routes, suffixRoute{suffix: suffix, body: body})
	}
	slices.SortFunc(routes, func(a, b suffixRoute) int {
		if c := cmp.Compare(len(b.suffix), len(a.suffix)); c != 0 {
			return c
		}
		return cmp.Compare(a.suffix, b.suffix)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, route := range routes {
			if strings.HasSuffix(r.URL.Path, route.suffix) {
				w.Header().Set("Content-Type", "application/json")
				_, err := io.WriteString(w, route.body)
				assert.NoError(tb, err, "writing mock JSON response should not error")
				return
			}
		}
		assert.Failf(tb, "unexpected mock request path", "request path %q should match a configured route", r.URL.Path)
		http.Error(w, "unexpected path", http.StatusNotFound)
	})
}

// HTTPRoute describes a single expected route for MockHTTPRoutes.
type HTTPRoute struct {
	// Method matches r.Method when non-empty; an empty Method matches any HTTP method.
	Method string
	// Path matches r.URL.Path exactly.
	Path string
	// Status is the HTTP status code written; zero defaults to http.StatusOK.
	Status int
	// Body is written as the response payload with Content-Type application/json.
	Body string
	// Check is invoked with the incoming request before writing the response when non-nil.
	Check func(*http.Request)
	// ExpectedCalls, when non-nil, asserts the exact number of requests served by this route
	// during test cleanup.
	ExpectedCalls *int
}

type compiledRoute struct {
	method        string
	path          string
	status        int
	body          string
	check         func(*http.Request)
	checkCalls    bool
	expectedCalls int64
}

// MockHTTPRoutes returns a handler serving routes by exact path and HTTP method, verifying any
// non-nil ExpectedCalls counts on test cleanup. Exact (method, path) entries take precedence over
// wildcard-method entries for the same path.
func MockHTTPRoutes(tb testing.TB, routes ...HTTPRoute) http.Handler {
	tb.Helper()
	require.NotEmpty(tb, routes, "routes must not be empty")

	entries := make([]compiledRoute, len(routes))
	for i, route := range routes {
		require.NotEmptyf(tb, route.Path, "route %d path must not be empty", i)
		entry := compiledRoute{
			method: route.Method,
			path:   route.Path,
			status: route.Status,
			body:   route.Body,
			check:  route.Check,
		}
		if entry.status == 0 {
			entry.status = http.StatusOK
		}
		if route.ExpectedCalls != nil {
			require.GreaterOrEqualf(tb, *route.ExpectedCalls, 0, "route %d expected call count must not be negative", i)
			entry.checkCalls = true
			entry.expectedCalls = int64(*route.ExpectedCalls)
		}
		entries[i] = entry
	}

	counts := make([]atomic.Int64, len(entries))
	tb.Cleanup(func() {
		for i, entry := range entries {
			if !entry.checkCalls {
				continue
			}
			method := entry.method
			if method == "" {
				method = "*"
			}
			assert.Equalf(tb, entry.expectedCalls, counts[i].Load(), "%s %s request count should match", method, entry.path)
		}
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		match := -1
		pathMatched := false
		for i, entry := range entries {
			if entry.path != r.URL.Path {
				continue
			}
			pathMatched = true
			if entry.method == r.Method {
				match = i
				break
			}
			if entry.method == "" && match == -1 {
				match = i
			}
		}

		if match == -1 {
			if pathMatched {
				assert.Failf(tb, "unexpected mock HTTP method", "method %s for %q should match a configured route", r.Method, r.URL.Path)
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			assert.Failf(tb, "unexpected mock request path", "request %s %q should match a configured route", r.Method, r.URL.Path)
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}

		counts[match].Add(1)
		entry := entries[match]
		if entry.check != nil {
			entry.check(r)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(entry.status)
		_, err := io.WriteString(w, entry.body)
		assert.NoError(tb, err, "writing mock route response should not error")
	})
}

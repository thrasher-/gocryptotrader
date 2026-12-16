package exchange

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/config"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/asset"
	"github.com/thrasher-corp/gocryptotrader/exchanges/binance"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
)

func newTBRecorder(tb testing.TB) *testutils.FailureRecorder {
	tb.Helper()
	return &testutils.FailureRecorder{TB: tb}
}

func TestMockHTTPHandler(t *testing.T) {
	t.Parallel()

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		var gotPath string
		b := MockHTTPHandler[binance.Exchange](t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_, err := io.WriteString(w, `{"serverTime":1700000000000}`)
			assert.NoError(t, err, "writing mock response should not error")
		}))

		assert.True(t, b.SkipAuthCheck, "MockHTTPHandler should enable SkipAuthCheck by default")
		assert.ErrorIs(t, b.DisableRateLimiter(), request.ErrRateLimiterAlreadyDisabled, "MockHTTPHandler should disable the rate limiter by default")

		spotURL, err := b.API.Endpoints.GetURL(exchange.RestSpot)
		require.NoError(t, err, "GetURL must not error for RestSpot")
		for k, v := range b.API.Endpoints.GetURLMap() {
			assert.Equalf(t, spotURL, v, "endpoint %s should point at the mock server", k)
		}

		ts, err := b.GetServerTime(t.Context(), asset.Spot)
		require.NoError(t, err, "GetServerTime must succeed against the mock server")
		assert.Equal(t, int64(1700000000000), ts.UnixMilli(), "server time should come from the mock handler")
		assert.Equal(t, "/api/v3/exchangeInfo", gotPath, "handler should receive the expected REST path")
	})

	t.Run("options", func(t *testing.T) {
		t.Parallel()
		var order []string
		b := MockHTTPHandler[binance.Exchange](t,
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{}`)
			}),
			nil,
			WithConfig(func(*config.Exchange) { order = append(order, "first") }),
			WithConfig(func(*config.Exchange) { order = append(order, "second") }),
			WithVerbose(true),
			WithPathSuffix("/api", "v4/"),
			WithEndpoints(exchange.RestSpot),
			WithCredentials(&accounts.Credentials{Key: "test-key", Secret: "test-secret"}),
			WithAuthCheck(),
			WithRateLimiter(),
		)

		assert.Equal(t, []string{"first", "second"}, order, "WithConfig callbacks should run in registration order")
		assert.True(t, b.IsVerbose(), "WithVerbose should set verbose mode")
		assert.False(t, b.SkipAuthCheck, "WithAuthCheck should keep SkipAuthCheck false")
		assert.True(t, b.API.AuthenticatedSupport, "WithCredentials should enable REST authenticated support")
		require.NotNil(t, b.GetDefaultCredentials(), "WithCredentials must populate default credentials")
		assert.Equal(t, "test-key", b.GetDefaultCredentials().Key, "WithCredentials should store the key")
		assert.ErrorIs(t, b.EnableRateLimiter(), request.ErrRateLimiterAlreadyEnabled, "WithRateLimiter should keep rate limiting enabled")

		spotURL, err := b.API.Endpoints.GetURL(exchange.RestSpot)
		require.NoError(t, err, "GetURL must not error for RestSpot")
		assert.True(t, strings.HasSuffix(spotURL, "/api/v4/"), "WithPathSuffix should append the joined path preserving trailing slash")

		futuresURL, err := b.API.Endpoints.GetURL(exchange.RestUSDTMargined)
		require.NoError(t, err, "GetURL must not error for RestUSDTMargined")
		assert.NotEqual(t, spotURL, futuresURL, "WithEndpoints should leave unspecified endpoints unchanged")
	})

	t.Run("request limit option", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		var b *binance.Exchange
		rec.Run(func() {
			b = MockHTTPHandler[binance.Exchange](rec, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"serverTime":1700000000000}`)
			}), WithRequestLimit(1))
		})
		require.False(t, rec.Failed(), "setup must not fail with a valid limit")
		t.Cleanup(rec.RunCleanups)

		_, err := b.GetServerTime(t.Context(), asset.Spot)
		require.NoError(t, err, "first request within limit must succeed")

		_, err = b.GetServerTime(t.Context(), asset.Spot)
		require.Error(t, err, "request past limit must fail")
		assert.True(t, rec.Failed(), "request past limit should fail the test recorder")
		assert.Contains(t, rec.FailureText(), "mock request limit exceeded", "failure message should explain the exceeded limit")
	})

	t.Run("name options", func(t *testing.T) {
		t.Parallel()
		b := MockHTTPHandler[binance.Exchange](t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithIsolatedName(t))
		assert.Equal(t, IsolatedName(t), b.GetName(), "WithIsolatedName should isolate the exchange name")
		assert.NotContains(t, b.GetName(), "/", "IsolatedName should replace slashes")

		b2 := MockHTTPHandler[binance.Exchange](t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithName("custom-name"))
		assert.Equal(t, "custom-name", b2.GetName(), "WithName should apply custom name")
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		var typedNilHandler http.HandlerFunc
		for _, tc := range []struct {
			name string
			call func(*testutils.FailureRecorder)
			want string
		}{
			{
				name: "nil interface handler",
				call: func(rec *testutils.FailureRecorder) { MockHTTPHandler[binance.Exchange](rec, nil) },
				want: "handler must not be nil",
			},
			{
				name: "typed nil handler",
				call: func(rec *testutils.FailureRecorder) { MockHTTPHandler[binance.Exchange](rec, typedNilHandler) },
				want: "handler must not be nil",
			},
			{
				name: "nil credentials",
				call: func(rec *testutils.FailureRecorder) {
					MockHTTPHandler[binance.Exchange](rec, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithCredentials(nil))
				},
				want: "credentials must not be nil",
			},
			{
				name: "empty name",
				call: func(rec *testutils.FailureRecorder) {
					MockHTTPHandler[binance.Exchange](rec, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithName(""))
				},
				want: "exchange name must not be empty",
			},
			{
				name: "zero request limit",
				call: func(rec *testutils.FailureRecorder) {
					MockHTTPHandler[binance.Exchange](rec, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithRequestLimit(0))
				},
				want: "request limit must be positive",
			},
			{
				name: "negative request limit",
				call: func(rec *testutils.FailureRecorder) {
					MockHTTPHandler[binance.Exchange](rec, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), WithRequestLimit(-3))
				},
				want: "request limit must be positive",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { tc.call(rec) })
				assert.True(t, rec.Failed(), "invalid argument should fail the test")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should describe the invalid argument")
			})
		}
	})
}

func TestNewAndNewIsolated(t *testing.T) {
	t.Parallel()

	e := New[binance.Exchange](t, nil, func(c *config.Exchange) { c.Verbose = true })
	assert.Equal(t, "Binance", e.GetName(), "New should preserve default exchange name")
	assert.True(t, e.IsVerbose(), "New should apply configure callbacks")

	iso := NewIsolated[binance.Exchange](t)
	assert.Equal(t, IsolatedName(t), iso.GetName(), "NewIsolated should assign isolated test name")
}

func TestCleanupWithTimeout(t *testing.T) {
	t.Parallel()

	rec := newTBRecorder(t)
	var ran bool
	var ctxErr error
	var hasDeadline bool
	CleanupWithTimeout(rec, 2*time.Second, func(ctx context.Context) {
		ran = true
		ctxErr = ctx.Err()
		_, hasDeadline = ctx.Deadline()
	})
	assert.False(t, ran, "cleanup callback should not run immediately")
	rec.RunCleanups()
	assert.True(t, ran, "cleanup callback should run during Cleanup")
	assert.NoError(t, ctxErr, "cleanup context should not be cancelled")
	assert.True(t, hasDeadline, "cleanup context should carry a timeout deadline")

	for _, tc := range []struct {
		name string
		call func(*testutils.FailureRecorder)
		want string
	}{
		{name: "non-positive timeout", call: func(r *testutils.FailureRecorder) { CleanupWithTimeout(r, 0, func(context.Context) {}) }, want: "cleanup timeout must be positive"},
		{name: "nil callback", call: func(r *testutils.FailureRecorder) { CleanupWithTimeout(r, time.Second, nil) }, want: "cleanup callback must not be nil"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTBRecorder(t)
			r.Run(func() { tc.call(r) })
			assert.True(t, r.Failed(), "invalid CleanupWithTimeout argument should fail")
			assert.Contains(t, r.FailureText(), tc.want, "failure should identify invalid argument")
		})
	}
}

func TestMaxRequests(t *testing.T) {
	t.Parallel()

	t.Run("allows up to limit then fails", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		var served atomic.Int32
		h := MaxRequests(rec, 2, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			served.Add(1)
			w.WriteHeader(http.StatusOK)
		}))

		for range 2 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders?page=1", http.NoBody))
			assert.Equal(t, http.StatusOK, w.Code, "request within limit should succeed")
		}
		assert.False(t, rec.Failed(), "requests within limit should not fail the test")

		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders?page=3", http.NoBody))
		assert.Equal(t, http.StatusBadRequest, w.Code, "request over limit should return HTTP 400")
		assert.Equal(t, int32(2), served.Load(), "underlying handler should not run once the limit is exceeded")
		assert.True(t, rec.Failed(), "request over limit should record a test failure")
		assert.Contains(t, rec.FailureText(), "/orders?page=3", "failure should include the offending request URI")
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		var typedNil http.HandlerFunc
		for _, tc := range []struct {
			name string
			call func(*testutils.FailureRecorder)
			want string
		}{
			{
				name: "zero limit",
				call: func(rec *testutils.FailureRecorder) {
					MaxRequests(rec, 0, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
				},
				want: "request limit must be positive",
			},
			{
				name: "nil handler",
				call: func(rec *testutils.FailureRecorder) { MaxRequests(rec, 1, nil) },
				want: "handler must not be nil",
			},
			{
				name: "typed nil handler",
				call: func(rec *testutils.FailureRecorder) { MaxRequests(rec, 1, typedNil) },
				want: "handler must not be nil",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { tc.call(rec) })
				assert.True(t, rec.Failed(), "invalid argument should fail the test")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should report the invalid argument")
			})
		}
	})
}

func TestRejectDuplicateRequests(t *testing.T) {
	t.Parallel()

	t.Run("rejects repeated non-empty keys and bypasses empty keys", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		var served atomic.Int32
		h := RejectDuplicateRequests(rec, func(r *http.Request) string {
			if !strings.HasSuffix(r.URL.Path, "/trades") {
				return ""
			}
			return r.URL.Query().Get("cursor")
		}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			served.Add(1)
			w.WriteHeader(http.StatusOK)
		}))

		// Unmonitored endpoint (empty key) may be called repeatedly.
		for range 2 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/time", http.NoBody))
			assert.Equal(t, http.StatusOK, w.Code, "requests with an empty key should not be deduplicated")
		}

		// Distinct keys succeed.
		for _, cursor := range []string{"1", "2"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/trades?cursor="+cursor, http.NoBody))
			assert.Equal(t, http.StatusOK, w.Code, "distinct request keys should succeed")
		}
		assert.False(t, rec.Failed(), "distinct keys should not fail the test")

		// Duplicate key fails and returns HTTP 400.
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/trades?cursor=1", http.NoBody))
		assert.Equal(t, http.StatusBadRequest, w.Code, "duplicate request key should return HTTP 400")
		assert.Equal(t, int32(4), served.Load(), "underlying handler should not run on duplicate key")
		assert.True(t, rec.Failed(), "duplicate request key should record a test failure")
		assert.Contains(t, rec.FailureText(), `"1"`, "failure should include the repeated key")
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		var typedNil http.HandlerFunc
		for _, tc := range []struct {
			name string
			call func(*testutils.FailureRecorder)
			want string
		}{
			{
				name: "nil keyFn",
				call: func(rec *testutils.FailureRecorder) {
					RejectDuplicateRequests(rec, nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
				},
				want: "keyFn must not be nil",
			},
			{
				name: "nil handler",
				call: func(rec *testutils.FailureRecorder) {
					RejectDuplicateRequests(rec, func(*http.Request) string { return "k" }, nil)
				},
				want: "handler must not be nil",
			},
			{
				name: "typed nil handler",
				call: func(rec *testutils.FailureRecorder) {
					RejectDuplicateRequests(rec, func(*http.Request) string { return "k" }, typedNil)
				},
				want: "handler must not be nil",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { tc.call(rec) })
				assert.True(t, rec.Failed(), "invalid argument should fail the test")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should report the invalid argument")
			})
		}
	})
}

func TestJSONRoutes(t *testing.T) {
	t.Parallel()

	t.Run("longest suffix wins and unmatched fails", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		routes := map[string]string{
			"/orders":    `{"route":"generic"}`,
			"/v5/orders": `{"route":"v5"}`,
		}
		h := JSONRoutes(rec, routes)
		// Mutating the caller's map after construction must not affect the handler.
		routes["/v5/orders"] = `{"route":"mutated"}`

		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v5/orders", http.NoBody))
		assert.Equal(t, http.StatusOK, w.Code, "matched route should return HTTP 200")
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"), "matched route should set JSON content type")
		assert.JSONEq(t, `{"route":"v5"}`, w.Body.String(), "longest matching suffix should win deterministically")

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v3/orders", http.NoBody))
		assert.JSONEq(t, `{"route":"generic"}`, w.Body.String(), "shorter suffix should match when longer suffix does not")
		assert.False(t, rec.Failed(), "matched routes should not fail the test")

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/unknown", http.NoBody))
		assert.Equal(t, http.StatusNotFound, w.Code, "unmatched path should return HTTP 404")
		assert.True(t, rec.Failed(), "unmatched path should fail the test")
		assert.Contains(t, rec.FailureText(), "/api/unknown", "failure should include the unmatched path")
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			routes map[string]string
			want   string
		}{
			{name: "empty map", routes: nil, want: "routes must not be empty"},
			{name: "empty suffix", routes: map[string]string{"": `{}`}, want: "route suffix must not be empty"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { JSONRoutes(rec, tc.routes) })
				assert.True(t, rec.Failed(), "invalid routes should fail the test")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should report the invalid routes")
			})
		}
	})
}

func TestMockHTTPRoutes(t *testing.T) {
	t.Parallel()

	t.Run("method matching, precedence, checks and expected call counts", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		var checked bool
		expectedOnce := 1
		expectedZero := 0
		h := MockHTTPRoutes(rec,
			HTTPRoute{Path: "/orders", Body: `{"handler":"wildcard"}`},
			HTTPRoute{
				Method:        http.MethodPost,
				Path:          "/orders",
				Status:        http.StatusCreated,
				Body:          `{"handler":"post"}`,
				ExpectedCalls: &expectedOnce,
				Check: func(r *http.Request) {
					checked = true
					assert.Equal(t, "1", r.URL.Query().Get("test"), "check callback should inspect the request")
				},
			},
			HTTPRoute{
				Method:        http.MethodDelete,
				Path:          "/unused",
				Body:          `{}`,
				ExpectedCalls: &expectedZero,
			},
		)
		// Mutating caller's pointer after construction must not alter the cleanup assertion.
		expectedOnce = 99

		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/orders?test=1", http.NoBody))
		assert.Equal(t, http.StatusCreated, w.Code, "exact method route should use its configured status")
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"), "route should set JSON content type")
		assert.JSONEq(t, `{"handler":"post"}`, w.Body.String(), "exact method route should take precedence over wildcard")
		assert.True(t, checked, "route Check callback should be called")

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orders", http.NoBody))
		assert.Equal(t, http.StatusOK, w.Code, "wildcard route should default to HTTP 200")
		assert.JSONEq(t, `{"handler":"wildcard"}`, w.Body.String(), "wildcard route should answer other methods")

		rec.RunCleanups()
		assert.False(t, rec.Failed(), "matching routes and expected counts should not fail")
	})

	t.Run("wrong method, unknown path and call count mismatch", func(t *testing.T) {
		t.Parallel()
		rec := newTBRecorder(t)
		h := MockHTTPRoutes(rec, HTTPRoute{
			Method:        http.MethodGet,
			Path:          "/positions",
			Body:          `[]`,
			ExpectedCalls: new(1),
		})

		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/positions", http.NoBody))
		assert.Equal(t, http.StatusMethodNotAllowed, w.Code, "wrong method on known path should return HTTP 405")
		assert.Contains(t, rec.FailureText(), "unexpected mock HTTP method", "wrong method should report method failure")

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/missing", http.NoBody))
		assert.Equal(t, http.StatusNotFound, w.Code, "unknown path should return HTTP 404")
		assert.Contains(t, rec.FailureText(), "unexpected mock request path", "unknown path should report path failure")

		rec.RunCleanups()
		assert.Contains(t, rec.FailureText(), "GET /positions request count should match", "cleanup should report missed call count")
	})

	t.Run("invalid routes", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			routes []HTTPRoute
			want   string
		}{
			{name: "empty", routes: nil, want: "routes must not be empty"},
			{name: "empty path", routes: []HTTPRoute{{Method: http.MethodGet}}, want: "path must not be empty"},
			{name: "negative expected calls", routes: []HTTPRoute{{Path: "/a", ExpectedCalls: new(-1)}}, want: "must not be negative"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rec := newTBRecorder(t)
				rec.Run(func() { MockHTTPRoutes(rec, tc.routes...) })
				assert.True(t, rec.Failed(), "invalid route should fail the test")
				assert.Contains(t, rec.FailureText(), tc.want, "failure should report the invalid route")
			})
		}
	})
}

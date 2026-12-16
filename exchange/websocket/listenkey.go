package websocket

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
)

const defaultListenKeyCloseTimeout = 5 * time.Second

// Listen-key helper errors.
var (
	ErrEmptyListenKey           = errors.New("listen key is empty")
	errInvalidListenKeyInterval = errors.New("listen key keep-alive interval must be positive")
	errNilListenKeyExtend       = errors.New("listen key extend function is nil")
	errInvalidListenKeyRetry    = errors.New("listen key retry delay must be less than validity")
	errEmptyQueryParamKey       = errors.New("query parameter key is empty")
)

// ListenKeyConfig configures KeepListenKeyAlive for a stream that requires periodic listen-key renewal.
type ListenKeyConfig struct {
	// Key is the listen key kept alive. Required.
	Key string
	// Interval is how often Extend is called after creation and after each successful extension. Required.
	Interval time.Duration
	// Validity is how long a listen key remains valid after creation or a successful extension.
	// When both Validity and RetryDelay are positive, failed extensions are retried with exponential
	// backoff starting at RetryDelay while the next attempt still falls at least RetryDelay before
	// expiry; once no retry fits, OnExpired is called and KeepListenKeyAlive returns.
	// When Validity is zero, failed extensions are reported to OnExtendError and retried at Interval.
	Validity time.Duration
	// RetryDelay is the initial backoff delay after a failed extension when Validity is positive.
	RetryDelay time.Duration
	// Shutdown, when non-nil, stops the loop and cancels any in-flight Extend call once closed.
	Shutdown <-chan struct{}
	// IsAlive, when non-nil, is checked before each extension attempt. Returning false stops the loop.
	IsAlive func() bool
	// Extend refreshes Key on the exchange. Required.
	Extend func(ctx context.Context, key string) error
	// OnExtendError, when non-nil, is called when Extend fails and the loop context is not done.
	// retryIn is the delay until the next scheduled Extend attempt.
	OnExtendError func(err error, retryIn time.Duration)
	// OnExpired, when non-nil, is called when Validity is positive and no retry fits before expiry.
	OnExpired func(err error)
	// Close, when non-nil, releases Key when KeepListenKeyAlive exits using a detached context
	// bounded by CloseTimeout.
	Close func(ctx context.Context, key string) error
	// OnCloseError, when non-nil, is called if Close returns an error.
	OnCloseError func(err error)
	// CloseTimeout bounds Close when it runs; defaults to 5 seconds when non-positive.
	CloseTimeout time.Duration
}

// Validate checks that cfg has all required fields set consistently.
func (cfg *ListenKeyConfig) Validate() error {
	if cfg == nil {
		return common.ErrNilPointer
	}
	if cfg.Key == "" {
		return ErrEmptyListenKey
	}
	if cfg.Interval <= 0 {
		return errInvalidListenKeyInterval
	}
	if cfg.Extend == nil {
		return errNilListenKeyExtend
	}
	if cfg.Validity > 0 && cfg.RetryDelay > 0 && cfg.RetryDelay >= cfg.Validity {
		return errInvalidListenKeyRetry
	}
	return nil
}

// KeepListenKeyAlive renews a stream listen key on a timer until ctx is cancelled, cfg.Shutdown
// closes, cfg.IsAlive returns false, or (when cfg.Validity and cfg.RetryDelay are positive) failed
// extension retries can no longer complete before key expiry.
// When cfg.Close is set, the key is released on exit via ReleaseListenKey.
func KeepListenKeyAlive(ctx context.Context, cfg *ListenKeyConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Close != nil {
		defer func() {
			if err := ReleaseListenKey(ctx, cfg.CloseTimeout, cfg.Key, cfg.Close); err != nil && cfg.OnCloseError != nil {
				cfg.OnCloseError(err)
			}
		}()
	}

	var watchWg sync.WaitGroup
	defer watchWg.Wait()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if cfg.Shutdown != nil {
		select {
		case <-cfg.Shutdown:
			return nil
		default:
		}
		watchWg.Go(func() {
			select {
			case <-cfg.Shutdown:
				cancel()
			case <-runCtx.Done():
			}
		})
	}

	extended := time.Now()
	var retryWait time.Duration
	timer := time.NewTimer(cfg.Interval)
	defer timer.Stop()

	for {
		select {
		case <-runCtx.Done():
			return nil
		case <-timer.C:
		}
		if cfg.IsAlive != nil && !cfg.IsAlive() {
			return nil
		}
		err := cfg.Extend(runCtx, cfg.Key)
		if err == nil {
			extended = time.Now()
			retryWait = 0
			timer.Reset(cfg.Interval)
			continue
		}
		if runCtx.Err() != nil {
			return nil
		}
		if cfg.Validity > 0 && cfg.RetryDelay > 0 {
			var retry bool
			retryWait, retry = nextListenKeyRetryWait(extended, time.Now(), retryWait, cfg.RetryDelay, cfg.Validity)
			if !retry {
				if cfg.OnExpired != nil {
					cfg.OnExpired(err)
				}
				return nil
			}
			if cfg.OnExtendError != nil {
				cfg.OnExtendError(err, retryWait)
			}
			timer.Reset(retryWait)
			continue
		}
		if cfg.OnExtendError != nil {
			cfg.OnExtendError(err, cfg.Interval)
		}
		timer.Reset(cfg.Interval)
	}
}

// nextListenKeyRetryWait returns the next exponential backoff delay after a failed extension and
// reports whether that attempt still falls at least firstWait before key expiry.
func nextListenKeyRetryWait(extended, now time.Time, lastWait, firstWait, validity time.Duration) (time.Duration, bool) {
	wait := firstWait
	if lastWait > 0 {
		wait = lastWait * 2
	}
	return wait, now.Add(wait).Before(extended.Add(validity - firstWait))
}

// ReleaseListenKey closes key using closeFn under a detached context bounded by timeout (defaulting
// to 5 seconds when timeout <= 0), so listen keys can still be released after the connection context
// has been cancelled.
func ReleaseListenKey(ctx context.Context, timeout time.Duration, key string, closeFn func(context.Context, string) error) error {
	if key == "" {
		return ErrEmptyListenKey
	}
	if closeFn == nil {
		return common.ErrNilPointer
	}
	if timeout <= 0 {
		timeout = defaultListenKeyCloseTimeout
	}
	if ctx == nil {
		ctx = context.Background()
	}
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	return closeFn(closeCtx, key)
}

// ConnectionAlive returns a liveness predicate for conn. If conn implements IsConnected() bool, the
// predicate returns its result; otherwise it reports true.
func ConnectionAlive(conn Connection) func() bool {
	return func() bool {
		if common.NilGuard(conn) != nil {
			return true
		}
		if c, ok := conn.(interface{ IsConnected() bool }); ok {
			return c.IsConnected()
		}
		return true
	}
}

// SetURLQueryParam strictly parses conn's URL and existing query string, sets key=value, and writes
// the updated URL back to conn. Parsing strictly avoids silently dropping malformed query segments.
func SetURLQueryParam(conn Connection, key, value string) error {
	if err := common.NilGuard(conn); err != nil {
		return err
	}
	if key == "" {
		return errEmptyQueryParamKey
	}
	u, err := url.Parse(conn.GetURL())
	if err != nil {
		return fmt.Errorf("error parsing websocket URL: %w", err)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return fmt.Errorf("error parsing websocket URL query: %w", err)
	}
	query.Set(key, value)
	u.RawQuery = query.Encode()
	conn.SetURL(u.String())
	return nil
}

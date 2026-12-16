package websocket

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common"
)

func TestListenKeyConfigValidate(t *testing.T) {
	t.Parallel()
	noop := func(context.Context, string) error { return nil }

	for _, tc := range []struct {
		name string
		cfg  *ListenKeyConfig
		want error
	}{
		{name: "nil config", cfg: nil, want: common.ErrNilPointer},
		{name: "non-positive interval", cfg: &ListenKeyConfig{Key: "k", Extend: noop}, want: errInvalidListenKeyInterval},
		{name: "nil extend", cfg: &ListenKeyConfig{Key: "k", Interval: time.Minute}, want: errNilListenKeyExtend},
		{name: "retry delay >= validity", cfg: &ListenKeyConfig{Key: "k", Interval: time.Minute, Validity: time.Minute, RetryDelay: time.Minute, Extend: noop}, want: errInvalidListenKeyRetry},
		{name: "valid basic", cfg: &ListenKeyConfig{Key: "k", Interval: time.Minute, Extend: noop}},
		{name: "valid without a key", cfg: &ListenKeyConfig{Interval: time.Minute, Extend: noop}},
		{name: "valid with backoff", cfg: &ListenKeyConfig{Key: "k", Interval: 30 * time.Minute, Validity: 60 * time.Minute, RetryDelay: time.Minute, Extend: noop}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.ErrorIs(t, tc.cfg.Validate(), tc.want, "Validate should match expected error")
			if tc.want != nil {
				assert.ErrorIs(t, KeepListenKeyAlive(t.Context(), tc.cfg), tc.want, "KeepListenKeyAlive should return validation error immediately")
			}
		})
	}
}

func TestKeepListenKeyAlive(t *testing.T) {
	t.Parallel()

	t.Run("renews on interval and releases on cancel with detached context", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			var extendCount atomic.Int64
			var closedKey string
			var closeCtxErr error
			var hasCloseDeadline bool

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(ctx, &ListenKeyConfig{
					Key:          "key-1",
					Interval:     30 * time.Minute,
					CloseTimeout: 7 * time.Second,
					Extend: func(_ context.Context, key string) error {
						assert.Equal(t, "key-1", key, "Extend should receive the configured key")
						extendCount.Add(1)
						return nil
					},
					Close: func(closeCtx context.Context, key string) error {
						closedKey = key
						closeCtxErr = closeCtx.Err()
						_, hasCloseDeadline = closeCtx.Deadline()
						return nil
					},
				})
			}()

			synctest.Wait()
			assert.Zero(t, extendCount.Load(), "Extend should not run before the first interval")

			time.Sleep(30 * time.Minute)
			synctest.Wait()
			assert.Equal(t, int64(1), extendCount.Load(), "Extend should run after one interval")

			time.Sleep(30 * time.Minute)
			synctest.Wait()
			assert.Equal(t, int64(2), extendCount.Load(), "Extend should run after a second interval")

			cancel()
			require.NoError(t, <-done, "KeepListenKeyAlive must return nil on context cancel")
			assert.Equal(t, "key-1", closedKey, "Close should release the listen key on exit")
			assert.NoError(t, closeCtxErr, "Close should receive a non-cancelled detached context")
			assert.True(t, hasCloseDeadline, "Close context should carry a timeout deadline")
		})
	})

	t.Run("extends and releases without a key", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			var extended, closed []string

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(ctx, &ListenKeyConfig{
					Interval: 30 * time.Minute,
					Extend: func(_ context.Context, key string) error {
						extended = append(extended, key)
						return nil
					},
					Close: func(_ context.Context, key string) error {
						closed = append(closed, key)
						return nil
					},
					OnCloseError: func(err error) {
						assert.NoError(t, err, "releasing without a key should not error")
					},
				})
			}()

			time.Sleep(time.Hour)
			synctest.Wait()
			cancel()
			require.NoError(t, <-done, "KeepListenKeyAlive must not error without a key")
			assert.Equal(t, []string{"", ""}, extended, "Extend should run each interval with an empty key")
			assert.Equal(t, []string{""}, closed, "Close should run once with an empty key")
		})
	})

	t.Run("shutdown cancels in-flight extend and stops loop", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			shutdown := make(chan struct{})
			inExtend := make(chan struct{})
			var extendCancelled atomic.Bool
			var closed atomic.Bool

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(t.Context(), &ListenKeyConfig{
					Key:      "key-2",
					Interval: 10 * time.Minute,
					Shutdown: shutdown,
					Extend: func(extendCtx context.Context, _ string) error {
						close(inExtend)
						<-extendCtx.Done()
						extendCancelled.Store(true)
						return extendCtx.Err()
					},
					OnExtendError: func(error, time.Duration) {
						assert.Fail(t, "OnExtendError should not run when shutdown cancels Extend")
					},
					Close: func(context.Context, string) error {
						closed.Store(true)
						return nil
					},
				})
			}()

			time.Sleep(10 * time.Minute)
			<-inExtend
			close(shutdown)

			require.NoError(t, <-done, "KeepListenKeyAlive must return nil on shutdown")
			assert.True(t, extendCancelled.Load(), "shutdown should cancel an in-flight Extend call")
			assert.True(t, closed.Load(), "shutdown should still release the key")
		})
	})

	t.Run("pre-closed shutdown exits immediately and releases key", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			shutdown := make(chan struct{})
			close(shutdown)
			var closed atomic.Bool
			err := KeepListenKeyAlive(t.Context(), &ListenKeyConfig{
				Key:      "key-closed",
				Interval: time.Minute,
				Shutdown: shutdown,
				Extend: func(context.Context, string) error {
					assert.Fail(t, "Extend should not run when shutdown is already closed")
					return nil
				},
				Close: func(context.Context, string) error {
					closed.Store(true)
					return nil
				},
			})
			require.NoError(t, err, "KeepListenKeyAlive must not error on pre-closed shutdown")
			assert.True(t, closed.Load(), "Close should still release the key")
		})
	})

	t.Run("stops when IsAlive becomes false", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var connected atomic.Bool
			connected.Store(true)
			var extends atomic.Int64
			var closeErrReported error
			errCloseBoom := errors.New("close boom")

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(t.Context(), &ListenKeyConfig{
					Key:      "key-3",
					Interval: 5 * time.Minute,
					IsAlive:  connected.Load,
					Extend: func(context.Context, string) error {
						extends.Add(1)
						return nil
					},
					Close: func(context.Context, string) error {
						return errCloseBoom
					},
					OnCloseError: func(err error) {
						closeErrReported = err
					},
				})
			}()

			time.Sleep(5 * time.Minute)
			synctest.Wait()
			assert.Equal(t, int64(1), extends.Load(), "Extend should run while connection is alive")

			connected.Store(false)
			time.Sleep(5 * time.Minute)
			require.NoError(t, <-done, "KeepListenKeyAlive must exit once connection is dead")
			assert.Equal(t, int64(1), extends.Load(), "Extend should not run after connection disconnects")
			assert.ErrorIs(t, closeErrReported, errCloseBoom, "OnCloseError should receive the Close error")
		})
	})

	t.Run("fixed interval retries on error without Validity", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			errExtend := errors.New("temporary extend failure")
			var mu sync.Mutex
			var retries []time.Duration
			var calls atomic.Int64

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(ctx, &ListenKeyConfig{
					Key:      "key-4",
					Interval: 10 * time.Minute,
					Extend: func(context.Context, string) error {
						if calls.Add(1) == 1 {
							return errExtend
						}
						return nil
					},
					OnExtendError: func(err error, wait time.Duration) {
						assert.ErrorIs(t, err, errExtend, "OnExtendError should receive Extend error")
						mu.Lock()
						retries = append(retries, wait)
						mu.Unlock()
					},
				})
			}()

			time.Sleep(20 * time.Minute)
			synctest.Wait()
			cancel()
			require.NoError(t, <-done, "KeepListenKeyAlive must exit cleanly")
			assert.Equal(t, int64(2), calls.Load(), "Extend should retry on next interval")
			mu.Lock()
			assert.Equal(t, []time.Duration{10 * time.Minute}, retries, "fixed-interval mode should report Interval as the wait")
			mu.Unlock()
		})
	})

	t.Run("exponential backoff resets after recovery and expires when budget runs out", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			errExtend := errors.New("extend failed")
			var calls atomic.Int64
			var mu sync.Mutex
			var retryWaits []time.Duration
			var expiredErr error

			done := make(chan error, 1)
			go func() {
				done <- KeepListenKeyAlive(t.Context(), &ListenKeyConfig{
					Key:        "key-5",
					Interval:   30 * time.Minute,
					Validity:   60 * time.Minute,
					RetryDelay: time.Minute,
					Extend: func(context.Context, string) error {
						if calls.Add(1) == 3 {
							return nil
						}
						return errExtend
					},
					OnExtendError: func(_ error, wait time.Duration) {
						mu.Lock()
						retryWaits = append(retryWaits, wait)
						mu.Unlock()
					},
					OnExpired: func(err error) {
						expiredErr = err
					},
				})
			}()

			// The last failure comes 45 minutes after the third call's extension, so a 16 minute wait would outlast the key
			require.NoError(t, <-done, "KeepListenKeyAlive must return nil when key expires")
			assert.ErrorIs(t, expiredErr, errExtend, "OnExpired should receive the final extend error")
			mu.Lock()
			assert.Equal(t, []time.Duration{
				1 * time.Minute,
				2 * time.Minute,
				1 * time.Minute,
				2 * time.Minute,
				4 * time.Minute,
				8 * time.Minute,
			}, retryWaits, "backoff should double on consecutive failures and reset after a successful extension")
			mu.Unlock()
		})
	})
}

func TestReleaseListenKey(t *testing.T) {
	t.Parallel()
	noop := func(context.Context, string) error { return nil }

	assert.ErrorIs(t, ReleaseListenKey(t.Context(), time.Second, "k", nil), common.ErrNilPointer, "nil closeFn should error")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var gotKey string
	var ctxErr error
	require.NoError(t, ReleaseListenKey(ctx, 0, "k-1", func(closeCtx context.Context, key string) error {
		gotKey = key
		ctxErr = closeCtx.Err()
		return nil
	}), "ReleaseListenKey must succeed with a cancelled parent context")
	assert.Equal(t, "k-1", gotKey, "closeFn should receive the key")
	assert.NoError(t, ctxErr, "closeFn should receive a detached context")

	require.NoError(t, ReleaseListenKey(context.TODO(), time.Second, "k-2", noop), "ReleaseListenKey must handle TODO context")
}

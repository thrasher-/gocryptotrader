package exchange

import (
	"testing"

	"github.com/thrasher-corp/gocryptotrader/common"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	"github.com/thrasher-corp/gocryptotrader/internal/testing/livetest"
)

const (
	defaultSkipWhileRecordingReason = "test is skipped while recording HTTP cassettes"
	defaultRequireReplayReason      = "test only runs against recorded HTTP mock fixtures"
)

// IsRecording reports whether e is currently recording live HTTP responses into a mock fixture.
func IsRecording(e exchange.IBotExchange) bool {
	if common.NilGuard(e) != nil {
		return false
	}
	b := e.GetBase()
	return b != nil && b.HTTPRecording
}

// IsReplaying reports whether tests are running in mock mode and e is replaying recorded fixtures
// rather than recording against the live exchange.
func IsReplaying(e exchange.IBotExchange) bool {
	return isReplaying(e, livetest.Mock)
}

func isReplaying(e exchange.IBotExchange, isMock bool) bool {
	return isMock && !IsRecording(e)
}

// SkipWhileRecording skips tb when e is recording HTTP fixtures. An optional reason overrides the
// default skip message.
func SkipWhileRecording(tb testing.TB, e exchange.IBotExchange, reason ...string) {
	tb.Helper()
	if !IsRecording(e) {
		return
	}
	msg := defaultSkipWhileRecordingReason
	if len(reason) > 0 && reason[0] != "" {
		msg = reason[0]
	}
	tb.Skip(msg)
}

// RequireReplay skips tb unless tests are replaying recorded mock fixtures (that is, built in mock
// mode and not recording). Use this for synthetic or destructive recorded tests that must never hit
// a live venue. An optional reason overrides the default skip message.
func RequireReplay(tb testing.TB, e exchange.IBotExchange, reason ...string) {
	tb.Helper()
	requireReplay(tb, e, livetest.Mock, reason...)
}

func requireReplay(tb testing.TB, e exchange.IBotExchange, isMock bool, reason ...string) {
	tb.Helper()
	if isReplaying(e, isMock) {
		return
	}
	msg := defaultRequireReplayReason
	if len(reason) > 0 && reason[0] != "" {
		msg = reason[0]
	}
	tb.Skip(msg)
}

// SkipIfRecordingOrCredentialsUnset skips tb when running live or recording HTTP fixtures without
// valid credentials (or without order manipulation permission when supplied). Replaying mocked
// fixtures always runs without credentials.
func SkipIfRecordingOrCredentialsUnset(tb testing.TB, e exchange.IBotExchange, canManipulateOrders ...bool) {
	tb.Helper()
	sharedtestvalues.SkipLiveTestIfCredentialsUnset(tb, e, livetest.Mock, canManipulateOrders...)
}

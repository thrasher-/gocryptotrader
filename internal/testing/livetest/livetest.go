package livetest

import (
	"os"
	"strings"
	"testing"
)

const (
	// LiveTestingSkipped is the log message when live testing is skipped
	LiveTestingSkipped = "Live testing skipped for %s exchange"

	defaultRequireLiveReason = "Live testing requires the mock_test_off build tag"
	defaultRequireMockReason = "Mock testing requires the default build without mock_test_off"
)

// ShouldSkip returns true when CI should avoid live endpoint testing
func ShouldSkip() bool {
	return envIsTrue("GCT_SKIP_LIVE_TESTS")
}

// RequireLive skips tb when tests are built in mock mode (without the mock_test_off build tag).
// An optional custom skip reason overrides the default message.
func RequireLive(tb testing.TB, reason ...string) {
	tb.Helper()
	requireLive(tb, Mock, reason...)
}

func requireLive(tb testing.TB, isMock bool, reason ...string) {
	tb.Helper()
	if !isMock {
		return
	}
	msg := defaultRequireLiveReason
	if len(reason) > 0 && reason[0] != "" {
		msg = reason[0]
	}
	tb.Skip(msg)
}

// RequireMock skips tb when tests are built in live mode (with the mock_test_off build tag).
// An optional custom skip reason overrides the default message.
func RequireMock(tb testing.TB, reason ...string) {
	tb.Helper()
	requireMock(tb, Mock, reason...)
}

func requireMock(tb testing.TB, isMock bool, reason ...string) {
	tb.Helper()
	if isMock {
		return
	}
	msg := defaultRequireMockReason
	if len(reason) > 0 && reason[0] != "" {
		msg = reason[0]
	}
	tb.Skip(msg)
}

func envIsTrue(name string) bool {
	value := strings.TrimSpace(os.Getenv(name))
	return strings.EqualFold(value, "true") || value == "1"
}

package livetest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
)

func TestEnvIsTrue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		value    string
		expected bool
	}{
		{name: "empty", value: "", expected: false},
		{name: "whitespace", value: "  ", expected: false},
		{name: "true lowercase", value: "true", expected: true},
		{name: "true uppercase", value: "TRUE", expected: true},
		{name: "true mixed", value: "tRuE", expected: true},
		{name: "one", value: "1", expected: true},
		{name: "zero", value: "0", expected: false},
		{name: "other", value: "yes", expected: false},
		{name: "true with whitespace", value: " true ", expected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GCT_TEST_ENV_TRUE", tc.value)
			got := envIsTrue("GCT_TEST_ENV_TRUE")
			assert.Equalf(t, tc.expected, got, "envIsTrue should be %v for value %q", tc.expected, tc.value)
		})
	}
}

func TestShouldSkip(t *testing.T) {
	for _, tc := range []struct {
		name     string
		gctSkip  string
		expected bool
	}{
		{name: "none", expected: false},
		{name: "gct skip true", gctSkip: "true", expected: true},
		{name: "gct skip one", gctSkip: "1", expected: true},
		{name: "gct skip false", gctSkip: "false", expected: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GCT_SKIP_LIVE_TESTS", tc.gctSkip)
			got := ShouldSkip()
			assert.Equalf(t, tc.expected, got, "ShouldSkip should be %v (GCT_SKIP_LIVE_TESTS=%q)", tc.expected, tc.gctSkip)
		})
	}
}

func TestRequireLiveAndMock(t *testing.T) {
	t.Parallel()

	t.Run("RequireLive skips in mock mode with default and custom reasons", func(t *testing.T) {
		t.Parallel()
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() { requireLive(rec, true) })
		assert.True(t, rec.Skipped(), "requireLive should skip when mock mode is active")
		assert.Equal(t, defaultRequireLiveReason, rec.SkipReason(), "default reason should match")

		rec2 := &testutils.FailureRecorder{TB: t}
		rec2.Run(func() { requireLive(rec2, true, "needs live websocket") })
		assert.True(t, rec2.Skipped(), "requireLive should skip with custom reason")
		assert.Equal(t, "needs live websocket", rec2.SkipReason(), "custom reason should override default")

		rec3 := &testutils.FailureRecorder{TB: t}
		rec3.Run(func() { requireLive(rec3, false) })
		assert.False(t, rec3.Skipped(), "requireLive should continue when running live")
	})

	t.Run("RequireMock skips in live mode with default and custom reasons", func(t *testing.T) {
		t.Parallel()
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() { requireMock(rec, false) })
		assert.True(t, rec.Skipped(), "requireMock should skip when running live")
		assert.Equal(t, defaultRequireMockReason, rec.SkipReason(), "default reason should match")

		rec2 := &testutils.FailureRecorder{TB: t}
		rec2.Run(func() { requireMock(rec2, false, "synthetic fixture only") })
		assert.True(t, rec2.Skipped(), "requireMock should skip with custom reason")
		assert.Equal(t, "synthetic fixture only", rec2.SkipReason(), "custom reason should override default")

		rec3 := &testutils.FailureRecorder{TB: t}
		rec3.Run(func() { requireMock(rec3, true) })
		assert.False(t, rec3.Skipped(), "requireMock should continue when mock mode is active")
	})

	t.Run("exported wrappers respect Mock build tag", func(t *testing.T) {
		t.Parallel()
		liveRec := &testutils.FailureRecorder{TB: t}
		liveRec.Run(func() { RequireLive(liveRec) })
		assert.Equal(t, Mock, liveRec.Skipped(), "RequireLive should skip iff Mock is true")

		mockRec := &testutils.FailureRecorder{TB: t}
		mockRec.Run(func() { RequireMock(mockRec) })
		assert.Equal(t, !Mock, mockRec.Skipped(), "RequireMock should skip iff Mock is false")
	})
}

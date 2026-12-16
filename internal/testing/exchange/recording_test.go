package exchange

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/binance"
	"github.com/thrasher-corp/gocryptotrader/internal/testing/livetest"
	testutils "github.com/thrasher-corp/gocryptotrader/internal/testing/utils"
)

func TestIsRecordingAndReplaying(t *testing.T) {
	t.Parallel()

	var typedNil *binance.Exchange
	assert.False(t, IsRecording(nil), "nil interface should not be recording")
	assert.False(t, IsRecording(typedNil), "typed-nil exchange should not be recording")
	assert.False(t, IsRecording(&nilBaseExchange{}), "exchange with nil base should not be recording")

	e := new(binance.Exchange)
	assert.False(t, IsRecording(e), "fresh exchange should not be recording")
	assert.True(t, isReplaying(e, true), "mock mode without HTTPRecording should report replaying")
	assert.False(t, isReplaying(e, false), "live mode without HTTPRecording should not report replaying")
	assert.Equal(t, livetest.Mock, IsReplaying(e), "IsReplaying should reflect livetest.Mock when not recording")

	e.HTTPRecording = true
	assert.True(t, IsRecording(e), "exchange with HTTPRecording should report recording")
	assert.False(t, isReplaying(e, true), "mock mode while recording should not report replaying")
	assert.False(t, isReplaying(e, false), "live mode while recording should not report replaying")
	assert.False(t, IsReplaying(e), "IsReplaying should be false while recording")
}

func TestSkipWhileRecording(t *testing.T) {
	t.Parallel()

	e := new(binance.Exchange)
	rec := &testutils.FailureRecorder{TB: t}
	rec.Run(func() { SkipWhileRecording(rec, e) })
	assert.False(t, rec.Skipped(), "non-recording exchange should not skip")

	e.HTTPRecording = true
	rec2 := &testutils.FailureRecorder{TB: t}
	rec2.Run(func() { SkipWhileRecording(rec2, e) })
	assert.True(t, rec2.Skipped(), "recording exchange should skip")
	assert.Equal(t, defaultSkipWhileRecordingReason, rec2.SkipReason(), "default skip reason should match")

	rec3 := &testutils.FailureRecorder{TB: t}
	rec3.Run(func() { SkipWhileRecording(rec3, e, "avoid live order") })
	assert.True(t, rec3.Skipped(), "recording exchange should skip with custom reason")
	assert.Equal(t, "avoid live order", rec3.SkipReason(), "custom skip reason should override default")
}

func TestRequireReplay(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		isMock    bool
		recording bool
		reason    []string
		wantSkip  bool
		wantMsg   string
	}{
		{name: "replaying mock", isMock: true, recording: false, wantSkip: false},
		{name: "recording mock", isMock: true, recording: true, wantSkip: true, wantMsg: defaultRequireReplayReason},
		{name: "live", isMock: false, recording: false, wantSkip: true, wantMsg: defaultRequireReplayReason},
		{name: "live with custom reason", isMock: false, recording: false, reason: []string{"synthetic only"}, wantSkip: true, wantMsg: "synthetic only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := new(binance.Exchange)
			e.HTTPRecording = tc.recording
			rec := &testutils.FailureRecorder{TB: t}
			rec.Run(func() { requireReplay(rec, e, tc.isMock, tc.reason...) })
			assert.Equal(t, tc.wantSkip, rec.Skipped(), "requireReplay skip decision should match")
			if tc.wantSkip {
				assert.Equal(t, tc.wantMsg, rec.SkipReason(), "requireReplay skip reason should match")
			}
		})
	}

	t.Run("exported RequireReplay matches livetest.Mock", func(t *testing.T) {
		t.Parallel()
		e := new(binance.Exchange)
		rec := &testutils.FailureRecorder{TB: t}
		rec.Run(func() { RequireReplay(rec, e) })
		assert.Equal(t, !livetest.Mock, rec.Skipped(), "RequireReplay should skip iff not replaying")
	})
}

func TestSkipIfRecordingOrCredentialsUnset(t *testing.T) {
	t.Parallel()

	e := new(binance.Exchange)
	e.API.CredentialsValidator.RequiresKey = true
	e.API.CredentialsValidator.RequiresSecret = true

	// Replaying without credentials must not skip in mock builds
	rec := &testutils.FailureRecorder{TB: t}
	rec.Run(func() { SkipIfRecordingOrCredentialsUnset(rec, e) })
	assert.Equal(t, !livetest.Mock, rec.Skipped(), "replaying without credentials should run in mock mode")

	// Recording without credentials always skips
	e.HTTPRecording = true
	rec2 := &testutils.FailureRecorder{TB: t}
	rec2.Run(func() { SkipIfRecordingOrCredentialsUnset(rec2, e) })
	assert.True(t, rec2.Skipped(), "recording without credentials should skip")

	// Recording with valid credentials runs unless order manipulation is false
	e.SetCredentials(&accounts.Credentials{Key: "k", Secret: "s"})
	rec3 := &testutils.FailureRecorder{TB: t}
	rec3.Run(func() { SkipIfRecordingOrCredentialsUnset(rec3, e) })
	assert.False(t, rec3.Skipped(), "recording with valid credentials should run")

	rec4 := &testutils.FailureRecorder{TB: t}
	rec4.Run(func() { SkipIfRecordingOrCredentialsUnset(rec4, e, false) })
	assert.True(t, rec4.Skipped(), "recording with canManipulateOrders=false should skip")

	// Ensure interface check compiles against exchange.IBotExchange
	var iface exchange.IBotExchange = e
	assert.True(t, IsRecording(iface), "IBotExchange wrapper should report recording")
}

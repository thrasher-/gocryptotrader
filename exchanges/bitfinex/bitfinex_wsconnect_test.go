package bitfinex

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

func waitForWaitGroup(t *testing.T, wg *sync.WaitGroup, timeout time.Duration) {
	t.Helper()
	waitDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(waitDone)
	}()

	select {
	case <-waitDone:
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for websocket waitgroup within %s", timeout)
	}
}

func TestWsConnectAuthDialFailureSkipsAuthReaderAndAuthSend(t *testing.T) {
	t.Parallel()

	ex := new(Exchange)
	require.NoError(t, testexch.Setup(ex), "Setup must not error")

	ex.API.AuthenticatedSupport = true
	ex.API.AuthenticatedWebsocketSupport = true
	ex.SetCredentials(&accounts.Credentials{Key: "key", Secret: "secret"})
	ex.Websocket.SetCanUseAuthenticatedEndpoints(true)

	publicConn := &testexch.FakeWebsocketConnection{}
	authConn := &testexch.FakeWebsocketConnection{DialErr: errors.New("auth dial failed")}
	ex.Websocket.Conn = publicConn
	ex.Websocket.AuthConn = authConn

	err := ex.WsConnect()
	require.NoError(t, err, "WsConnect must not error when auth dial fails")

	waitForWaitGroup(t, &ex.Websocket.Wg, 2*time.Second)

	assert.False(t, ex.Websocket.CanUseAuthenticatedEndpoints(), "auth endpoints should be disabled on auth dial failure")
	assert.Len(t, publicConn.DialCalls(), 1, "public conn should dial once")
	assert.Equal(t, 1, publicConn.ReadCalls(), "public reader should run once")
	assert.Len(t, publicConn.SentJSON(), 1, "ConfigureWS should send once on public connection")
	assert.Len(t, authConn.DialCalls(), 1, "auth conn should attempt dial once")
	assert.Zero(t, authConn.ReadCalls(), "auth reader should not start after failed auth dial")
	assert.Empty(t, authConn.SentJSON(), "auth send should be skipped after failed auth dial")
}

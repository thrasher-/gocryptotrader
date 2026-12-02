//go:build mock_test_off

// This will build if build tag mock_test_off is parsed and will do live testing
// using all tests in _test.go
package htx

import (
	"log"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	"github.com/thrasher-corp/gocryptotrader/exchanges/sharedtestvalues"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

const (
	mockTests = false
	// apiKey and apiSecret hold live credentials; when both are empty, HTX_API_KEY and HTX_API_SECRET supply them
	apiKey    = ""
	apiSecret = ""
)

func TestMain(m *testing.M) {
	e = new(Exchange)
	if err := setupLiveExchange(e); err != nil {
		log.Fatalf("HTX Setup error: %s", err)
	}
	log.Printf(sharedtestvalues.LiveTesting, e.Name)
	os.Exit(m.Run())
}

// setupLiveExchange sets an exchange up for live testing, with the credentials in helpers_test.go when they are set
func setupLiveExchange(ex *Exchange) error {
	if err := testexch.Setup(ex); err != nil {
		return err
	}
	if creds := liveCredentials(apiKey, apiSecret); creds.Key != "" && creds.Secret != "" {
		setTestCredentials(ex, creds)
	}
	return nil
}

// newTestExchange returns a live exchange named after the test, so the ticker, order book and account stores it
// writes do not collide with other tests'. It shares the package exchange's requester, so the tests keep to HTX's
// rate limits together
func newTestExchange(tb testing.TB) *Exchange {
	tb.Helper()
	ex := new(Exchange)
	require.NoError(tb, setupLiveExchange(ex), "setupLiveExchange must not error")
	ex.Name = tb.Name()
	ex.Requester = e.Requester
	return ex
}

// newWebsocketTestExchange returns a live exchange named after the test, with the credentials in helpers_test.go when
// they are set, or creds when given, whose websocket connections, the trade connection among them when authenticated,
// dial HTX; nothing records the requests sent live, so the venue is nil. connectWebsocketTestExchange connects it
func newWebsocketTestExchange(t *testing.T, creds ...*accounts.Credentials) (*Exchange, *websocketVenue) {
	t.Helper()
	signing := liveCredentials(apiKey, apiSecret)
	if len(creds) != 0 {
		signing = creds[0]
	}
	ex := new(Exchange)
	require.NoError(t, setupWebsocketTestExchange(ex, signing, nil), "setupWebsocketTestExchange must not error")
	ex.Name = t.Name()
	ex.Requester = e.Requester
	return ex, nil
}

// websocketVenue stands in for the mock of HTX's websocket, which live tests do not have
type websocketVenue struct{}

func (*websocketVenue) received(string) []json.RawMessage { return nil }

package sharedtestvalues

import (
	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
)

// SetTestCredentials enables an exchange's authenticated REST and websocket support and sets the
// supplied credentials. A nil exchange or nil base is a no-op.
func SetTestCredentials(exch interface{ GetBase() *exchange.Base }, creds *accounts.Credentials) {
	if common.NilGuard(exch) != nil {
		return
	}
	b := exch.GetBase()
	if b == nil {
		return
	}
	b.API.AuthenticatedSupport = true
	b.API.AuthenticatedWebsocketSupport = true
	b.SetCredentials(creds)
}

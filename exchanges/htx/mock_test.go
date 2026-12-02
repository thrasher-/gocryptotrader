//go:build !mock_test_off

// This will build if build tag mock_test_off is not parsed and will try to mock
// all tests in _test.go
package htx

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/buger/jsonparser"
	gws "github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/common/crypto"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/exchange/accounts"
	testexch "github.com/thrasher-corp/gocryptotrader/internal/testing/exchange"
)

const mockTests = true

func TestMain(m *testing.M) {
	e = new(Exchange)
	if err := setupMockExchange(e); err != nil {
		log.Fatalf("HTX mock setup error: %s", err)
	}
	os.Exit(m.Run())
}

// setupMockExchange serves an exchange from testdata/http.json, whose public endpoint responses are live recordings and
// whose authenticated endpoint responses follow HTX's documented examples, signing with placeholder credentials so the
// authenticated endpoints run against their recorded responses too, and judging the recorded times against mockNow
func setupMockExchange(ex *Exchange) error {
	if err := testexch.Setup(ex); err != nil {
		return err
	}
	setTestCredentials(ex, &accounts.Credentials{Key: testAPIKey, Secret: testAPISecret})
	if err := testexch.MockHTTPInstance(ex); err != nil {
		return err
	}
	ex.now = func() time.Time { return mockNow }
	return nil
}

// newTestExchange returns a mock exchange named after the test, so the ticker, order book and account stores it
// writes do not collide with other tests'
func newTestExchange(tb testing.TB) *Exchange {
	tb.Helper()
	ex := new(Exchange)
	require.NoError(tb, setupMockExchange(ex), "setupMockExchange must not error")
	ex.Name = tb.Name()
	return ex
}

var errWebsocketVenueRequest = errors.New("unexpected request to the mock websocket")

// venueTimestamp is the time the mock stamps its replies with, taken from a live reply
const venueTimestamp = 1795406599209

// newWebsocketTestExchange returns a mock exchange named after the test, signing with placeholder credentials, or creds
// when given, whose websocket connections, the trade connection among them, dial a new mock of HTX's websocket
// endpoints, and the mock, which records the requests it receives. connectWebsocketTestExchange connects it
func newWebsocketTestExchange(t *testing.T, creds ...*accounts.Credentials) (*Exchange, *websocketVenue) {
	t.Helper()
	signing := &accounts.Credentials{Key: testAPIKey, Secret: testAPISecret}
	if len(creds) != 0 {
		signing = creds[0]
	}
	venue := new(websocketVenue)
	server := httptest.NewTestServer(t, venue.handler(t))
	// The exchange dials with its own dialer, which reaches a listener but not the in-memory network
	server.Start()
	// Registered first so it runs last, once the exchange's websocket has shut down
	t.Cleanup(venue.close)
	base := "ws" + strings.TrimPrefix(server.URL, "http")
	ex := new(Exchange)
	require.NoError(t, setupWebsocketTestExchange(ex, signing, func(endpoint string) (string, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return "", err
		}
		return base + u.Path, nil
	}), "setupWebsocketTestExchange must not error")
	require.NoError(t, testexch.MockHTTPInstance(ex), "MockHTTPInstance must not error")
	ex.now = func() time.Time { return mockNow }
	ex.Name = t.Name()
	return ex, venue
}

// websocketVenue mocks HTX's websocket endpoints, told apart by path as HTX's are: market data, private spot, contract
// notification and USDT-margined trade. Each sends its connection a heartbeat, answers requests as HTX does,
// authenticating requests signed with the placeholder credentials, and follows a subscription with the frames
// recorded for its topic: testdata/wsPublic.jsonl's live market data, or the private pushes HTX documents
type websocketVenue struct {
	mu       sync.Mutex
	requests []venueRequest
	// conns are the connections the mock serves, and handlers its goroutines serving them, which outlive the test
	// server, as it does not track the connections it upgrades
	conns    []*gws.Conn
	closed   bool
	handlers sync.WaitGroup
}

// venueRequest is a request the mock received and the path of the endpoint it arrived on
type venueRequest struct {
	path    string
	request json.RawMessage
}

var venueUpgrader = gws.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

// handler upgrades each request to a websocket and answers its requests until the client or close ends it. A request
// HTX would not answer fails the test; the client going away ends the frames being written, which is not reported
func (v *websocketVenue) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		if v.closed {
			v.mu.Unlock()
			http.Error(w, "mock closed", http.StatusServiceUnavailable)
			return
		}
		v.handlers.Add(1)
		v.mu.Unlock()
		defer v.handlers.Done()
		conn, err := venueUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		v.mu.Lock()
		v.conns = append(v.conns, conn)
		v.mu.Unlock()
		c := &venueConnection{venue: v, conn: conn, host: r.Host, path: r.URL.Path, subscribed: map[string]bool{}}
		if err := c.write([]byte(c.heartbeat())); err != nil {
			return
		}
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			v.mu.Lock()
			v.requests = append(v.requests, venueRequest{path: c.path, request: bytes.Clone(bytes.TrimSpace(msg))})
			v.mu.Unlock()
			if err := c.answer(msg); errors.Is(err, errWebsocketVenueRequest) {
				assert.NoError(t, err, "the mock websocket should receive only requests HTX answers")
			}
		}
	}
}

// close closes the mock's connections and waits for its goroutines to end
func (v *websocketVenue) close() {
	v.mu.Lock()
	v.closed = true
	for _, conn := range v.conns {
		_ = conn.Close()
	}
	v.mu.Unlock()
	v.handlers.Wait()
}

// received returns the requests that arrived on the endpoint at path, in arrival order
func (v *websocketVenue) received(path string) []json.RawMessage {
	v.mu.Lock()
	defer v.mu.Unlock()
	var got []json.RawMessage
	for _, r := range v.requests {
		if r.path == path {
			got = append(got, r.request)
		}
	}
	return got
}

// venueConnection is a connection to the mock, answered as the HTX endpoint at its path answers
type venueConnection struct {
	venue         *websocketVenue
	conn          *gws.Conn
	host, path    string
	authenticated bool
	subscribed    map[string]bool
}

// heartbeat returns the heartbeat the endpoint sends: the market data endpoints' and the contract endpoints' are from
// live frames, the private spot endpoint's from HTX's documentation, as it sends none to an unauthenticated connection
func (c *venueConnection) heartbeat() string {
	switch c.path {
	case websocketPath(wsSpotURL + wsPrivatePath):
		return `{"action":"ping","data":{"ts":1575537778295}}`
	case websocketPath(wsFuturesPrivateURL), websocketPath(wsCoinMarginedPrivateURL), websocketPath(wsUSDTMarginedPrivateURL), websocketPath(wsUSDTMarginedTradeURL):
		return `{"op":"ping","ts":"1795405895829"}`
	}
	return `{"ping":1795405851619}`
}

// write sends a frame as the endpoint does: compressed by gzip but for the private spot and USDT-margined notification
// endpoints
func (c *venueConnection) write(frame []byte) error {
	switch c.path {
	case websocketPath(wsSpotURL + wsPrivatePath), websocketPath(wsUSDTMarginedPrivateURL):
		return c.conn.WriteMessage(gws.TextMessage, frame)
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(frame); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return c.conn.WriteMessage(gws.BinaryMessage, compressed.Bytes())
}

// writeJSON sends a frame encoding v
func (c *venueConnection) writeJSON(v any) error {
	frame, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.write(frame)
}

// answer replies to a request as the HTX endpoint at the connection's path does
func (c *venueConnection) answer(msg []byte) error {
	switch c.path {
	case websocketPath(wsSpotURL + wsPrivatePath):
		return c.answerSpotPrivate(msg)
	case websocketPath(wsFuturesPrivateURL), websocketPath(wsCoinMarginedPrivateURL), websocketPath(wsUSDTMarginedPrivateURL):
		return c.answerNotification(msg)
	case websocketPath(wsUSDTMarginedTradeURL):
		return c.answerTrade(msg)
	}
	return c.answerMarketData(msg)
}

// answerMarketData answers a market data subscription, which HTX follows with the topic's frames, an unsubscription or a
// heartbeat reply; its replies and refusals are from live frames
func (c *venueConnection) answerMarketData(msg []byte) error {
	var req struct {
		ID          string          `json:"id"`
		Subscribe   string          `json:"sub"`
		Unsubscribe string          `json:"unsub"`
		Pong        json.RawMessage `json:"pong"`
	}
	if err := json.Unmarshal(msg, &req); err != nil {
		return fmt.Errorf("%w: %s: %w", errWebsocketVenueRequest, msg, err)
	}
	switch {
	case req.Pong != nil:
		return nil
	case req.Subscribe != "":
		var symbol string
		if parts := strings.Split(req.Subscribe, "."); len(parts) > 1 {
			symbol = parts[1]
		}
		if strings.HasPrefix(strings.ToLower(symbol), "notapair") {
			errMessage := "invalid topic " + req.Subscribe
			if symbol == strings.ToLower(symbol) {
				errMessage = "invalid symbol " + symbol
			}
			return c.writeJSON(map[string]any{"status": "error", "ts": venueTimestamp, "id": req.ID, "err-code": "bad-request", "err-msg": errMessage})
		}
		c.subscribed[req.Subscribe] = true
		if err := c.writeJSON(map[string]any{"id": req.ID, "status": "ok", "subbed": req.Subscribe, "ts": venueTimestamp}); err != nil {
			return err
		}
		return c.stream("wsPublic.jsonl", func(frame []byte) bool { return frameChannel(frame) == req.Subscribe })
	case req.Unsubscribe != "":
		if !c.subscribed[req.Unsubscribe] {
			return c.writeJSON(map[string]any{"status": "error", "ts": venueTimestamp, "id": req.ID, "err-code": "bad-request", "err-msg": "unsub with not subbed topic"})
		}
		delete(c.subscribed, req.Unsubscribe)
		return c.writeJSON(map[string]any{"id": req.ID, "status": "ok", "unsubbed": req.Unsubscribe, "ts": venueTimestamp})
	}
	return fmt.Errorf("%w: %s", errWebsocketVenueRequest, msg)
}

// answerSpotPrivate answers an authentication, subscription, unsubscription or heartbeat reply on the private spot
// endpoint, which refuses subscriptions until authenticated; its acknowledgements are from HTX's documentation and its
// refusals from live frames
func (c *venueConnection) answerSpotPrivate(msg []byte) error {
	var req struct {
		Action  string                          `json:"action"`
		Channel string                          `json:"ch"`
		Params  *WebsocketAuthenticationRequest `json:"params"`
	}
	if err := json.Unmarshal(msg, &req); err != nil {
		return fmt.Errorf("%w: %s: %w", errWebsocketVenueRequest, msg, err)
	}
	switch req.Action {
	case "pong":
		return nil
	case wsRequestOp:
		if req.Channel != wsAuthChannel || req.Params == nil {
			return fmt.Errorf("%w: %s", errWebsocketVenueRequest, msg)
		}
		signature, err := venueSignature(c.host, wsPrivatePath, url.Values{
			"accessKey": {req.Params.AccessKey}, "signatureMethod": {req.Params.SignatureMethod},
			"signatureVersion": {req.Params.SignatureVersion}, "timestamp": {req.Params.Timestamp},
		})
		if err != nil {
			return err
		}
		if req.Params.AuthType != "api" || req.Params.AccessKey != testAPIKey || req.Params.SignatureMethod != signatureMethod ||
			req.Params.SignatureVersion != signatureVersion || req.Params.Signature != signature {
			return c.write([]byte(`{"action":"req","code":2002,"ch":"auth","message":"auth.fail"}`))
		}
		c.authenticated = true
		return c.write([]byte(`{"action":"req","code":200,"ch":"auth","data":{}}`))
	case wsSubOp, wsUnsubOp:
		if !c.authenticated {
			return c.writeJSON(map[string]any{"action": req.Action, "code": 2002, "ch": req.Channel, "message": "invalid.auth.state"})
		}
		if err := c.writeJSON(map[string]any{"action": req.Action, "code": 200, "ch": req.Channel, "data": map[string]any{}}); err != nil || req.Action == wsUnsubOp {
			return err
		}
		return c.stream("wsSpotPrivate.jsonl", func(frame []byte) bool { return frameChannel(frame) == req.Channel })
	}
	return fmt.Errorf("%w: %s", errWebsocketVenueRequest, msg)
}

// venueFuturesRequest is a request on a contract notification or trade endpoint
type venueFuturesRequest struct {
	FuturesWebsocketAuthenticationRequest
	Topic        string  `json:"topic"`
	CID          *string `json:"cid"`
	ContractCode *string `json:"contract_code"`
}

// authenticate reports whether a contract endpoint's authentication is signed with the placeholder credentials
func (c *venueConnection) authenticate(req *venueFuturesRequest) (bool, error) {
	signature, err := venueSignature(c.host, c.path, url.Values{
		"AccessKeyId": {req.AccessKeyID}, "SignatureMethod": {req.SignatureMethod},
		"SignatureVersion": {req.SignatureVersion}, "Timestamp": {req.Timestamp},
	})
	if err != nil {
		return false, err
	}
	return req.AuthType == "api" && req.AccessKeyID == testAPIKey && req.SignatureMethod == signatureMethod &&
		req.SignatureVersion == wsFuturesSignatureVersion && req.Signature == signature, nil
}

// answerNotification answers an authentication, subscription, unsubscription or heartbeat reply on a contract
// notification endpoint, which refuses subscriptions until authenticated and follows one with the pushes recorded for
// its topic; its acknowledgements are from HTX's documentation and its refusals from live frames
func (c *venueConnection) answerNotification(msg []byte) error {
	var req venueFuturesRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		return fmt.Errorf("%w: %s: %w", errWebsocketVenueRequest, msg, err)
	}
	switch req.Operation {
	case "pong":
		return nil
	case wsAuthChannel:
		ok, err := c.authenticate(&req)
		if err != nil {
			return err
		}
		if !ok {
			return c.writeJSON(map[string]any{"op": wsAuthChannel, "type": "api", "ts": venueTimestamp, "err-code": 2003, "err-msg": "Incorrect Access key [Access key错误]"})
		}
		c.authenticated = true
		return c.writeJSON(map[string]any{"op": wsAuthChannel, "type": "api", "ts": venueTimestamp, "err-code": 0, "data": map[string]any{"user-id": "12345678"}})
	case wsSubOp, wsUnsubOp:
		reply := map[string]any{"op": req.Operation, "topic": req.Topic, "ts": venueTimestamp, "err-code": 0}
		if req.CID != nil {
			reply["cid"] = *req.CID
		}
		// The USDT-margined endpoint echoes the contract code, which its account topic takes none of
		if c.path == websocketPath(wsUSDTMarginedPrivateURL) {
			reply["contract_code"] = ""
			if req.ContractCode != nil {
				reply["contract_code"] = *req.ContractCode
			}
		}
		if !c.authenticated {
			reply["err-code"], reply["err-msg"] = 2002, "Authentication required."
			return c.writeJSON(reply)
		}
		if err := c.writeJSON(reply); err != nil || req.Operation == wsUnsubOp {
			return err
		}
		return c.stream(notificationFixtures[c.path], func(frame []byte) bool { return topicMatches(req.Topic, frameChannel(frame)) })
	}
	return fmt.Errorf("%w: %s", errWebsocketVenueRequest, msg)
}

// notificationFixtures are the files recording each contract notification endpoint's pushes, which follow HTX's
// documented examples
var notificationFixtures = map[string]string{
	websocketPath(wsFuturesPrivateURL):      "wsDeliveryPrivate.jsonl",
	websocketPath(wsCoinMarginedPrivateURL): "wsCoinMarginedPrivate.jsonl",
	websocketPath(wsUSDTMarginedPrivateURL): "wsUSDTMarginedPrivate.jsonl",
}

// venueTradeReplies are HTX's documented replies to the USDT-margined trade operations. The documentation renders all but
// the first's rate limit in single quotes, a JSON string here
var venueTradeReplies = map[string]string{
	"place_order":         `{"code":200,"message":"Success","data":{"order_id":"1358750089008340992","client_order_id":"2025010000011"},"ts":1743992865586,"cid":"40sG903yz80oDFWr","rate_limit":{"limit":"24","interval":"3000","remaining":"19","reset":"1772779491561"}}`,
	"place_batch_orders":  `{"code":200,"message":"Success","data":[{"order_id":"1358936204495511552","client_order_id":"1358936204495511552","code":200,"message":"Success"},{"order_id":"1358936204537454592","client_order_id":"1358936204537454592","code":200,"message":"Success"}],"ts":1744037238982,"cid":"place_batch_orders_1234","rate_limit":"{\"limit\":\"24\",\"interval\":\"3000\",\"remaining\":\"19\",\"reset\":\"1772779491561\"}"}`,
	"cancel_order":        `{"code":200,"message":"Success","data":{"order_id":"1358944503420903424","client_order_id":"1358944503420903424"},"ts":1744040619492,"cid":"cancel_order_1240","rate_limit":"{\"limit\":\"24\",\"interval\":\"3000\",\"remaining\":\"19\",\"reset\":\"1772779491561\"}"}`,
	"cancel_batch_orders": `{"code":200,"message":"Success","data":[{"order_id":"1358944125296009216","client_order_id":"1358944125296009216","code":200,"message":"Success"},{"order_id":"1358944503467040768","client_order_id":"1358944503467040768","code":200,"message":"Success"}],"ts":1744041034439,"cid":"cancel_batch_orders_1240","rate_limit":"{\"limit\":\"24\",\"interval\":\"3000\",\"remaining\":\"19\",\"reset\":\"1772779491561\"}"}`,
	"cancel_all_orders":   `{"code":200,"message":"Success","data":[{"order_id":"1358942728592777216","client_order_id":"1358942728592777216","code":200,"message":"Success"},{"order_id":"1358944125191151616","client_order_id":"1358944125191151616","code":200,"message":"Success"}],"ts":1744041165732,"cid":"cancel_all_orders_1242","rate_limit":"{\"limit\":\"24\",\"interval\":\"3000\",\"remaining\":\"19\",\"reset\":\"1772779491561\"}"}`,
}

// answerTrade answers an authentication, trade operation or heartbeat reply on the USDT-margined trade endpoint, which
// refuses operations until authenticated; its replies to operations are HTX's documented replies, under the request's
// client ID, and its refusals live frames
func (c *venueConnection) answerTrade(msg []byte) error {
	var req venueFuturesRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		return fmt.Errorf("%w: %s: %w", errWebsocketVenueRequest, msg, err)
	}
	switch req.Operation {
	case "pong":
		return nil
	case wsAuthChannel:
		ok, err := c.authenticate(&req)
		if err != nil {
			return err
		}
		if !ok {
			return c.writeJSON(map[string]any{"op": wsAuthChannel, "type": "api", "ts": venueTimestamp, "err-code": 12007, "err-msg": "Incorrect Access key [Access key错误]"})
		}
		c.authenticated = true
		return c.writeJSON(map[string]any{"op": wsAuthChannel, "type": "api", "ts": venueTimestamp, "err-code": 0, "data": map[string]any{"user-id": "12345678"}})
	}
	reply, ok := venueTradeReplies[req.Operation]
	if !ok || req.CID == nil {
		return fmt.Errorf("%w: %s", errWebsocketVenueRequest, msg)
	}
	if !c.authenticated {
		return c.writeJSON(map[string]any{"ts": venueTimestamp, "err-code": 2002, "err-msg": "invalid.auth.state"})
	}
	cid, err := json.Marshal(*req.CID)
	if err != nil {
		return err
	}
	frame, err := jsonparser.Set([]byte(reply), cid, "cid")
	if err != nil {
		return err
	}
	return c.write(frame)
}

// stream sends the frames a fixture recorded that a subscription receives
func (c *venueConnection) stream(fixture string, receives func([]byte) bool) error {
	frames, err := recordedFrames()
	if err != nil {
		return err
	}
	for _, frame := range frames[fixture] {
		if !receives(frame) {
			continue
		}
		if err := c.write(frame); err != nil {
			return err
		}
	}
	return nil
}

// venueSignature returns the signature of an authentication made on a mock endpoint with the placeholder secret
func venueSignature(host, path string, values url.Values) (string, error) {
	signature, err := crypto.GetHMAC(crypto.HashSHA256, []byte(http.MethodGet+"\n"+host+"\n"+path+"\n"+values.Encode()), []byte(testAPISecret))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

package exchange

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"

	gws "github.com/gorilla/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchange/websocket"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
	"github.com/thrasher-corp/gocryptotrader/exchanges/subscription"
)

// ErrFakeConnectionNoMatch is returned by FakeWebsocketConnection.MatchReturnResponses when Match is nil.
var ErrFakeConnectionNoMatch = errors.New("fake websocket connection has no Match configured")

// FakeDialCall records arguments passed to FakeWebsocketConnection.Dial.
type FakeDialCall struct {
	Headers http.Header
	Values  url.Values
}

// FakeRawMessage records arguments passed to FakeWebsocketConnection.SendRawMessage.
type FakeRawMessage struct {
	EndpointLimit request.EndpointLimit
	MessageType   int
	Message       []byte
}

// FakeRequestCall records arguments passed to FakeWebsocketConnection.SendMessageReturnResponse* methods.
type FakeRequestCall struct {
	EndpointLimit request.EndpointLimit
	Signature     any
	Request       any
	Expected      int
}

// FakeMatchCall records arguments passed to FakeWebsocketConnection.RequireMatchWithData or IncomingWithData.
type FakeMatchCall struct {
	Signature any
	Data      []byte
}

// FakeWebsocketConnection is a configurable, thread-safe websocket.Connection test double.
// Its zero value is ready for use and records dials, pings, outbound messages, request calls
// and match routing without requiring a live socket.
type FakeWebsocketConnection struct {
	URL         string
	Proxy       string
	DialErr     error
	Response    []byte
	Responses   [][]byte
	ResponseErr error
	ShutdownErr error
	Match       *websocket.Match

	DialFn                                    func(context.Context, *gws.Dialer, http.Header, url.Values) error
	ReadMessageFn                             func() websocket.Response
	SetupPingHandlerFn                        func(request.EndpointLimit, websocket.PingHandler)
	SendJSONMessageFn                         func(context.Context, request.EndpointLimit, any) error
	SendRawMessageFn                          func(context.Context, request.EndpointLimit, int, []byte) error
	SendMessageReturnResponseFn               func(context.Context, request.EndpointLimit, any, any) ([]byte, error)
	SendMessageReturnResponsesFn              func(context.Context, request.EndpointLimit, any, any, int) ([][]byte, error)
	SendMessageReturnResponsesWithInspectorFn func(context.Context, request.EndpointLimit, any, any, int, websocket.Inspector) ([][]byte, error)
	ShutdownFn                                func() error
	RequireMatchWithDataFn                    func(any, []byte) error
	IncomingWithDataFn                        func(any, []byte) bool
	MatchReturnResponsesFn                    func(context.Context, any, int) (<-chan websocket.MatchedResponse, error)

	mu            sync.Mutex
	connected     bool
	subscriptions *subscription.Store
	dialCalls     []FakeDialCall
	readCalls     int
	pingHandlers  []websocket.PingHandler
	sentJSON      []any
	sentRaw       []FakeRawMessage
	sentRequests  []FakeRequestCall
	matchCalls    []FakeMatchCall
	shutdownCalls int
}

var _ websocket.Connection = (*FakeWebsocketConnection)(nil)

func cloneURLValues(v url.Values) url.Values {
	if v == nil {
		return nil
	}
	out := make(url.Values, len(v))
	for k, vals := range v {
		out[k] = slices.Clone(vals)
	}
	return out
}

func cloneByteSlices(src [][]byte) [][]byte {
	if src == nil {
		return nil
	}
	out := make([][]byte, len(src))
	for i, b := range src {
		out[i] = bytes.Clone(b)
	}
	return out
}

// Dial records the dial call and delegates to DialFn when set, otherwise returns DialErr.
// A nil error marks the connection as connected.
func (c *FakeWebsocketConnection) Dial(ctx context.Context, dialer *gws.Dialer, headers http.Header, values url.Values) error {
	c.mu.Lock()
	c.dialCalls = append(c.dialCalls, FakeDialCall{
		Headers: headers.Clone(),
		Values:  cloneURLValues(values),
	})
	fn := c.DialFn
	dialErr := c.DialErr
	c.mu.Unlock()

	var err error
	if fn != nil {
		err = fn(ctx, dialer, headers, values)
	} else {
		err = dialErr
	}
	if err == nil {
		c.SetConnected(true)
	}
	return err
}

// ReadMessage records the read call and delegates to ReadMessageFn when set.
func (c *FakeWebsocketConnection) ReadMessage() websocket.Response {
	c.mu.Lock()
	c.readCalls++
	fn := c.ReadMessageFn
	c.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return websocket.Response{}
}

// SetupPingHandler records handler and delegates to SetupPingHandlerFn when set.
func (c *FakeWebsocketConnection) SetupPingHandler(epl request.EndpointLimit, handler websocket.PingHandler) {
	c.mu.Lock()
	c.pingHandlers = append(c.pingHandlers, handler)
	fn := c.SetupPingHandlerFn
	c.mu.Unlock()

	if fn != nil {
		fn(epl, handler)
	}
}

// SendJSONMessage records payload and delegates to SendJSONMessageFn when set.
func (c *FakeWebsocketConnection) SendJSONMessage(ctx context.Context, epl request.EndpointLimit, payload any) error {
	c.mu.Lock()
	c.sentJSON = append(c.sentJSON, payload)
	fn := c.SendJSONMessageFn
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, epl, payload)
	}
	return nil
}

// SendRawMessage records the raw message and delegates to SendRawMessageFn when set.
func (c *FakeWebsocketConnection) SendRawMessage(ctx context.Context, epl request.EndpointLimit, messageType int, message []byte) error {
	c.mu.Lock()
	c.sentRaw = append(c.sentRaw, FakeRawMessage{
		EndpointLimit: epl,
		MessageType:   messageType,
		Message:       bytes.Clone(message),
	})
	fn := c.SendRawMessageFn
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, epl, messageType, message)
	}
	return nil
}

// SendMessageReturnResponse records the request and delegates to SendMessageReturnResponseFn when set,
// otherwise returns ResponseErr or a copy of Response.
func (c *FakeWebsocketConnection) SendMessageReturnResponse(ctx context.Context, epl request.EndpointLimit, signature, req any) ([]byte, error) {
	c.mu.Lock()
	c.sentRequests = append(c.sentRequests, FakeRequestCall{
		EndpointLimit: epl,
		Signature:     signature,
		Request:       req,
		Expected:      1,
	})
	fn := c.SendMessageReturnResponseFn
	respErr := c.ResponseErr
	resp := bytes.Clone(c.Response)
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, epl, signature, req)
	}
	if respErr != nil {
		return nil, respErr
	}
	return resp, nil
}

// SendMessageReturnResponses records the request and delegates to SendMessageReturnResponsesFn when set,
// otherwise returns ResponseErr or a copy of Responses.
func (c *FakeWebsocketConnection) SendMessageReturnResponses(ctx context.Context, epl request.EndpointLimit, signature, req any, expected int) ([][]byte, error) {
	c.mu.Lock()
	c.sentRequests = append(c.sentRequests, FakeRequestCall{
		EndpointLimit: epl,
		Signature:     signature,
		Request:       req,
		Expected:      expected,
	})
	fn := c.SendMessageReturnResponsesFn
	respErr := c.ResponseErr
	resps := cloneByteSlices(c.Responses)
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, epl, signature, req, expected)
	}
	if respErr != nil {
		return nil, respErr
	}
	return resps, nil
}

// SendMessageReturnResponsesWithInspector delegates to SendMessageReturnResponsesWithInspectorFn when set,
// otherwise falls back to SendMessageReturnResponses.
func (c *FakeWebsocketConnection) SendMessageReturnResponsesWithInspector(ctx context.Context, epl request.EndpointLimit, signature, req any, expected int, inspector websocket.Inspector) ([][]byte, error) {
	c.mu.Lock()
	fn := c.SendMessageReturnResponsesWithInspectorFn
	if fn != nil {
		c.sentRequests = append(c.sentRequests, FakeRequestCall{
			EndpointLimit: epl,
			Signature:     signature,
			Request:       req,
			Expected:      expected,
		})
	}
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, epl, signature, req, expected, inspector)
	}
	return c.SendMessageReturnResponses(ctx, epl, signature, req, expected)
}

// SetURL updates the connection URL.
func (c *FakeWebsocketConnection) SetURL(u string) {
	c.mu.Lock()
	c.URL = u
	c.mu.Unlock()
}

// GetURL returns the connection URL.
func (c *FakeWebsocketConnection) GetURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.URL
}

// SetProxy updates the connection proxy URL.
func (c *FakeWebsocketConnection) SetProxy(p string) {
	c.mu.Lock()
	c.Proxy = p
	c.mu.Unlock()
}

// GetProxy returns the connection proxy URL.
func (c *FakeWebsocketConnection) GetProxy() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Proxy
}

// Shutdown marks the connection disconnected, increments the shutdown count and delegates to
// ShutdownFn when set, otherwise returns ShutdownErr.
func (c *FakeWebsocketConnection) Shutdown() error {
	c.mu.Lock()
	c.connected = false
	c.shutdownCalls++
	fn := c.ShutdownFn
	shutdownErr := c.ShutdownErr
	c.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return shutdownErr
}

// IsConnected reports whether the fake connection is currently connected.
func (c *FakeWebsocketConnection) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected
}

// SetConnected sets the fake connection's connected state.
func (c *FakeWebsocketConnection) SetConnected(connected bool) {
	c.mu.Lock()
	c.connected = connected
	c.mu.Unlock()
}

// RequireMatchWithData records the match attempt and delegates to RequireMatchWithDataFn,
// then Match when configured; otherwise it returns nil.
func (c *FakeWebsocketConnection) RequireMatchWithData(signature any, incoming []byte) error {
	c.mu.Lock()
	c.matchCalls = append(c.matchCalls, FakeMatchCall{
		Signature: signature,
		Data:      bytes.Clone(incoming),
	})
	fn := c.RequireMatchWithDataFn
	match := c.Match
	c.mu.Unlock()

	if fn != nil {
		return fn(signature, incoming)
	}
	if match != nil {
		return match.RequireMatchWithData(signature, incoming)
	}
	return nil
}

// IncomingWithData records the match attempt and delegates to IncomingWithDataFn,
// then Match when configured; otherwise it returns false.
func (c *FakeWebsocketConnection) IncomingWithData(signature any, data []byte) bool {
	c.mu.Lock()
	c.matchCalls = append(c.matchCalls, FakeMatchCall{
		Signature: signature,
		Data:      bytes.Clone(data),
	})
	fn := c.IncomingWithDataFn
	match := c.Match
	c.mu.Unlock()

	if fn != nil {
		return fn(signature, data)
	}
	if match != nil {
		return match.IncomingWithData(signature, data)
	}
	return false
}

// MatchReturnResponses delegates to MatchReturnResponsesFn when set, otherwise collects expected
// matched responses from Match until complete or ctx is done.
func (c *FakeWebsocketConnection) MatchReturnResponses(ctx context.Context, signature any, expected int) (<-chan websocket.MatchedResponse, error) {
	c.mu.Lock()
	fn := c.MatchReturnResponsesFn
	match := c.Match
	c.mu.Unlock()

	if fn != nil {
		return fn(ctx, signature, expected)
	}
	if match == nil {
		return nil, ErrFakeConnectionNoMatch
	}

	ch, err := match.Set(signature, expected)
	if err != nil {
		return nil, err
	}

	out := make(chan websocket.MatchedResponse, 1)
	go func() {
		defer close(out)
		resps := make([][]byte, 0, expected)
		for range expected {
			select {
			case resp, ok := <-ch:
				if !ok {
					out <- websocket.MatchedResponse{Responses: resps}
					return
				}
				resps = append(resps, resp)
			case <-ctx.Done():
				match.RemoveSignature(signature)
				out <- websocket.MatchedResponse{Err: ctx.Err()}
				return
			}
		}
		out <- websocket.MatchedResponse{Responses: resps}
	}()
	return out, nil
}

// Subscriptions returns the connection's subscription store, initialising it lazily on first use.
func (c *FakeWebsocketConnection) Subscriptions() *subscription.Store {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subscriptions == nil {
		c.subscriptions = subscription.NewStore()
	}
	return c.subscriptions
}

// DialCalls returns an independent snapshot of recorded Dial calls.
func (c *FakeWebsocketConnection) DialCalls() []FakeDialCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]FakeDialCall, len(c.dialCalls))
	for i, call := range c.dialCalls {
		out[i] = FakeDialCall{
			Headers: call.Headers.Clone(),
			Values:  cloneURLValues(call.Values),
		}
	}
	return out
}

// ReadCalls returns the number of times ReadMessage was called.
func (c *FakeWebsocketConnection) ReadCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readCalls
}

// PingHandlers returns an independent snapshot of recorded ping handlers.
func (c *FakeWebsocketConnection) PingHandlers() []websocket.PingHandler {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.pingHandlers)
}

// SentJSON returns an independent snapshot of payloads passed to SendJSONMessage.
func (c *FakeWebsocketConnection) SentJSON() []any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sentJSON)
}

// SentRaw returns an independent snapshot of messages passed to SendRawMessage.
func (c *FakeWebsocketConnection) SentRaw() []FakeRawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]FakeRawMessage, len(c.sentRaw))
	for i, msg := range c.sentRaw {
		out[i] = FakeRawMessage{
			EndpointLimit: msg.EndpointLimit,
			MessageType:   msg.MessageType,
			Message:       bytes.Clone(msg.Message),
		}
	}
	return out
}

// SentRequests returns an independent snapshot of calls to SendMessageReturnResponse*.
func (c *FakeWebsocketConnection) SentRequests() []FakeRequestCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sentRequests)
}

// MatchCalls returns an independent snapshot of recorded match calls.
func (c *FakeWebsocketConnection) MatchCalls() []FakeMatchCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]FakeMatchCall, len(c.matchCalls))
	for i, call := range c.matchCalls {
		out[i] = FakeMatchCall{
			Signature: call.Signature,
			Data:      bytes.Clone(call.Data),
		}
	}
	return out
}

// ShutdownCalls returns the number of times Shutdown was called.
func (c *FakeWebsocketConnection) ShutdownCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shutdownCalls
}

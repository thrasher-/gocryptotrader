// Package standin answers HTTP requests with canned replies, so tests run without the services they call
package standin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Package errors.
var (
	// ErrNoReply is returned for a request that no canned reply covers
	ErrNoReply = errors.New("no stand-in reply")
	// ErrRefusedDecode is returned by RefusingDecoder.UnmarshalJSON
	ErrRefusedDecode = errors.New("decode refused")
)

// Reply is a canned HTTP reply
type Reply struct {
	Status int
	Body   string
}

// Transport answers each request with the reply its function returns
type Transport func(*http.Request) (Reply, error)

// RoundTrip answers with the function's reply, or with the context's cause if the request is already cancelled. It then
// closes the body the request was sent with, and returns the close error if answering succeeded.
func (t Transport) RoundTrip(r *http.Request) (resp *http.Response, err error) {
	if body := r.Body; body != nil {
		defer func() {
			if closeErr := body.Close(); closeErr != nil && err == nil {
				resp, err = nil, closeErr
			}
		}()
	}
	if ctx := r.Context(); ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	reply, err := t(r)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: reply.Status,
		Status:     strconv.Itoa(reply.Status) + " " + http.StatusText(reply.Status),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(reply.Body)),
		Request:    r,
	}, nil
}

// Client returns an HTTP client whose every request the transport answers
func Client(t Transport) *http.Client {
	return &http.Client{Transport: t}
}

// HostReplies returns a transport that answers each request with the reply for its URL's host, and refuses a request
// to any other host with ErrNoReply
func HostReplies(replies map[string]Reply) Transport {
	return func(r *http.Request) (Reply, error) {
		if reply, ok := replies[r.URL.Host]; ok {
			return reply, nil
		}
		return Reply{}, fmt.Errorf("%w for host %q", ErrNoReply, r.URL.Host)
	}
}

// CloseErrorReader is a request body that reads from its Reader and returns Err from Close, for tests of what code does
// when closing a body fails
type CloseErrorReader struct {
	io.Reader
	Err error
}

// Close returns Err
func (c CloseErrorReader) Close() error {
	return c.Err
}

// RefusingDecoder refuses every JSON decode with ErrRefusedDecode, standing in for a result type
// that a reply cannot decode into so tests can follow decode errors through HTTP senders.
type RefusingDecoder struct{}

// UnmarshalJSON always returns ErrRefusedDecode.
func (*RefusingDecoder) UnmarshalJSON([]byte) error {
	return ErrRefusedDecode
}

// FailTransport returns a Transport that fails every request with err (defaulting to ErrNoReply
// when err is nil), without making any network calls.
func FailTransport(err error) Transport {
	if err == nil {
		err = ErrNoReply
	}
	return func(*http.Request) (Reply, error) {
		return Reply{}, err
	}
}

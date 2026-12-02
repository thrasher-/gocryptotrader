package htx

import "github.com/thrasher-corp/gocryptotrader/types"

// httpResponse checks exchange errors before decoding the endpoint's concrete response.
// Received distinguishes HTTP 204, for which the requester skips JSON decoding.
type httpResponse struct {
	Result        any
	Authenticated bool
	Version2      bool
	Futures       bool
	Version5      bool // V3 and V5 share numeric status metadata.
	Received      bool
}

// DataResponse is the envelope HTX returns most REST payloads in, under data; the status fields beside it are checked
// before the payload is decoded
type DataResponse[T any] struct {
	Data      T          `json:"data"`
	Timestamp types.Time `json:"ts"`
}

// TicksResponse is the envelope HTX's derivative batch ticker endpoints return their tickers in, under ticks
type TicksResponse[T any] struct {
	Ticks     T          `json:"ticks"`
	Timestamp types.Time `json:"ts"`
}

// TickResponse is the envelope HTX returns market data payloads in, under tick
type TickResponse[T any] struct {
	Channel   string     `json:"ch"`
	Tick      T          `json:"tick"`
	Timestamp types.Time `json:"ts"`
}

// ResponseStatus holds the status and error fields of HTX's replies: market data and spot endpoints name the error
// err-code and err-msg, contract endpoints err_code and err_msg, and the code is a string or a number by endpoint
type ResponseStatus struct {
	Status               string `json:"status"`
	ErrorCode            any    `json:"err-code"`
	ErrorMessage         string `json:"err-msg"`
	ContractErrorCode    any    `json:"err_code"`
	ContractErrorMessage string `json:"err_msg"`
}

// ResponseV2 holds the status fields of HTX's version 2 spot replies
type ResponseV2 struct {
	// Signed so a negative API error cannot fail decoding and bypass the status check
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

// V5Response holds the status fields of HTX's V3 and V5 replies, whose message keys differ
type V5Response struct {
	// Signed so a negative API error cannot fail decoding and bypass the status check
	Code      int64  `json:"code"`
	Message   string `json:"message"`
	V3Message string `json:"msg"`
}

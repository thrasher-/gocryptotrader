package htx

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thrasher-corp/gocryptotrader/common"
	"github.com/thrasher-corp/gocryptotrader/common/crypto"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	exchange "github.com/thrasher-corp/gocryptotrader/exchanges"
	"github.com/thrasher-corp/gocryptotrader/exchanges/request"
)

// APIError is an error HTX returned in a reply; Kind is errAPIResponse, or request.ErrAuthRequestFailed for an
// authenticated request, and Code is HTX's error code, which is a number or a string depending on the endpoint
type APIError struct {
	Kind    error
	Code    string
	Message string
}

func newAPIError(kind error, code any, message string) *APIError {
	return &APIError{Kind: kind, Code: fmt.Sprint(code), Message: message}
}

// Error returns the error's kind, code and message
func (e *APIError) Error() string {
	return fmt.Sprintf("%s (code %s): %s", e.Kind, e.Code, e.Message)
}

// Unwrap returns the error's kind
func (e *APIError) Unwrap() error {
	return e.Kind
}

// isAPIErrorCode reports whether err is an HTX reply carrying the given error code
func isAPIErrorCode(err error, code string) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// UnmarshalJSON decodes the response directly without retaining an untyped JSON payload.
func (r *httpResponse) UnmarshalJSON(payload []byte) error {
	r.Received = true
	errorKind := errAPIResponse
	if r.Authenticated {
		errorKind = request.ErrAuthRequestFailed
	}
	status := new(ResponseStatus)
	if err := json.Unmarshal(payload, status); err == nil {
		if status.ErrorMessage != "" {
			return newAPIError(errorKind, status.ErrorCode, status.ErrorMessage)
		}
		if status.ContractErrorMessage != "" {
			return newAPIError(errorKind, status.ContractErrorCode, status.ContractErrorMessage)
		}
		if status.Status == htxStatusError {
			return fmt.Errorf("%w: status %s", errorKind, status.Status)
		}
	}
	if r.Version2 {
		status := new(ResponseV2)
		if err := json.Unmarshal(payload, status); err == nil && status.Code != 0 && status.Code != http.StatusOK {
			return newAPIError(errorKind, status.Code, status.Message)
		}
	} else if r.Version5 {
		status := new(V5Response)
		if err := json.Unmarshal(payload, status); err == nil && status.Code != 0 && status.Code != http.StatusOK {
			message := status.Message
			if message == "" {
				message = status.V3Message
			}
			return newAPIError(errorKind, status.Code, message)
		}
	}
	if err := unmarshalResponse(payload, r.Result); err != nil {
		if r.Authenticated {
			return common.AppendError(err, request.ErrAuthRequestFailed)
		}
		return err
	}
	return nil
}

// SendHTTPRequest sends an unauthenticated HTTP request
func (e *Exchange) SendHTTPRequest(ctx context.Context, ep exchange.URL, path string, result any) error {
	endpoint, err := e.API.Endpoints.GetURL(ep)
	if err != nil {
		return err
	}
	response := &httpResponse{
		Result:   result,
		Version5: strings.HasPrefix(path, "/v5/") || strings.Contains(path, "/v3/"),
	}

	item := &request.Item{
		Method:                 http.MethodGet,
		Path:                   endpoint + path,
		Result:                 response,
		Verbose:                e.Verbose,
		HTTPDebugging:          e.HTTPDebugging,
		HTTPRecording:          e.HTTPRecording,
		HTTPMockDataSliceLimit: e.HTTPMockDataSliceLimit,
	}

	err = e.SendPayload(ctx, getRateLimitID(ep, path, http.MethodGet, false), func() (*request.Item, error) {
		return item, nil
	}, request.UnauthenticatedRequest)
	if err != nil {
		return err
	}

	if !response.Received && result != nil {
		return errExpectedResponseBody
	}
	return nil
}

// SendAuthenticatedHTTPRequest sends authenticated requests to the HTX API
func (e *Exchange) SendAuthenticatedHTTPRequest(ctx context.Context, ep exchange.URL, method, endpoint string, values url.Values, data, result any, isVersion2API bool) error {
	var err error
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return err
	}
	ePoint, err := e.API.Endpoints.GetURL(ep)
	if err != nil {
		return err
	}
	signatureHost, err := getSignatureHost(ePoint)
	if err != nil {
		return err
	}
	if values == nil {
		values = url.Values{}
	}

	response := &httpResponse{Result: result, Authenticated: true, Version2: isVersion2API}
	newRequest := func() (*request.Item, error) {
		values.Del("Signature")
		values.Set("AccessKeyId", creds.Key)
		values.Set("SignatureMethod", "HmacSHA256")
		values.Set("SignatureVersion", "2")
		values.Set("Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05"))

		signatureEndpoint := endpoint
		if isVersion2API {
			signatureEndpoint = "/v" + htxAPIVersion2 + signatureEndpoint
		} else {
			signatureEndpoint = "/v" + htxAPIVersion + signatureEndpoint
		}

		payload := fmt.Sprintf("%s\n%s\n%s\n%s",
			method, signatureHost, signatureEndpoint, values.Encode())

		headers := make(map[string]string)

		if method == http.MethodGet {
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		} else {
			headers["Content-Type"] = "application/json"
		}

		hmac, err := crypto.GetHMAC(crypto.HashSHA256, []byte(payload), []byte(creds.Secret))
		if err != nil {
			return nil, err
		}

		values.Set("Signature", base64.StdEncoding.EncodeToString(hmac))

		var body []byte
		if data != nil {
			body, err = json.Marshal(data)
			if err != nil {
				return nil, err
			}
		}

		return &request.Item{
			Method:                 method,
			Path:                   ePoint + common.EncodeURLValues(signatureEndpoint, values),
			Headers:                headers,
			Body:                   bytes.NewReader(body),
			Result:                 response,
			Verbose:                e.Verbose,
			HTTPDebugging:          e.HTTPDebugging,
			HTTPRecording:          e.HTTPRecording,
			HTTPMockDataSliceLimit: e.HTTPMockDataSliceLimit,
		}, nil
	}

	if err := e.SendPayload(ctx, getRateLimitID(ep, endpoint, method, true), newRequest, request.AuthenticatedRequest); err != nil {
		return err
	}

	if !response.Received && result != nil {
		return common.AppendError(errExpectedResponseBody, request.ErrAuthRequestFailed)
	}
	return nil
}

// FuturesAuthenticatedHTTPRequest sends authenticated requests to the HTX API
func (e *Exchange) FuturesAuthenticatedHTTPRequest(ctx context.Context, ep exchange.URL, method, endpoint string, values url.Values, data, result any) error {
	creds, err := e.GetCredentials(ctx)
	if err != nil {
		return err
	}
	ePoint, err := e.API.Endpoints.GetURL(ep)
	if err != nil {
		return err
	}
	if ep == exchange.RestFutures {
		// prevent signature errors for non-standard paths until we can
		// have a method to force update endpoints
		ePoint = strings.TrimSuffix(ePoint, "/")
	}
	signatureHost, err := getSignatureHost(ePoint)
	if err != nil {
		return err
	}
	if values == nil {
		values = url.Values{}
	}

	response := &httpResponse{
		Result:        result,
		Authenticated: true,
		Futures:       true,
		Version5:      strings.HasPrefix(endpoint, "/v5/") || strings.Contains(endpoint, "/v3/"),
	}
	newRequest := func() (*request.Item, error) {
		values.Del("Signature")
		values.Set("AccessKeyId", creds.Key)
		values.Set("SignatureMethod", "HmacSHA256")
		values.Set("SignatureVersion", "2")
		values.Set("Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05"))
		sigPath := method + "\n" + signatureHost + "\n" + endpoint + "\n" + values.Encode()
		headers := make(map[string]string)
		if method == http.MethodGet {
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		} else {
			headers["Content-Type"] = "application/json"
		}

		hmac, err := crypto.GetHMAC(crypto.HashSHA256, []byte(sigPath), []byte(creds.Secret))
		if err != nil {
			return nil, err
		}

		values.Set("Signature", base64.StdEncoding.EncodeToString(hmac))
		var body io.Reader
		var payload []byte
		if data != nil {
			payload, err = json.Marshal(data)
			if err != nil {
				return nil, err
			}
			body = bytes.NewBuffer(payload)
		}

		return &request.Item{
			Method:                 method,
			Path:                   common.EncodeURLValues(ePoint+endpoint, values),
			Headers:                headers,
			Body:                   body,
			Result:                 response,
			Verbose:                e.Verbose,
			HTTPDebugging:          e.HTTPDebugging,
			HTTPRecording:          e.HTTPRecording,
			HTTPMockDataSliceLimit: e.HTTPMockDataSliceLimit,
		}, nil
	}

	if err := e.SendPayload(ctx, getRateLimitID(ep, endpoint, method, true), newRequest, request.AuthenticatedRequest); err != nil {
		return err
	}
	if !response.Received && result != nil {
		return common.AppendError(errExpectedResponseBody, request.ErrAuthRequestFailed)
	}
	return nil
}

func unmarshalResponse(response []byte, result any) error {
	trimmed := bytes.TrimSpace(response)
	// A null reply decodes into nothing without an error, so it would pass for an empty success
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		if result == nil {
			return nil
		}
		return errExpectedResponseBody
	}
	if result == nil {
		return fmt.Errorf("%w: received %d bytes", errUnexpectedResponseBody, len(trimmed))
	}
	return json.Unmarshal(trimmed, result)
}

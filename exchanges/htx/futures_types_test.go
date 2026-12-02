package htx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestUnmarshalV3FuturesResponse(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name           string
		payload        string
		expectedArray  int
		expectedLegacy int64
		expectedErr    bool
	}
	for _, tc := range []testCase{
		{name: "array", payload: `{"data":[{"id":1}],"ts":1604312615051}`, expectedArray: 1},
		{name: "legacy", payload: `{"data":{"items":[{"id":1}],"total_page":2},"ts":1604312615051}`, expectedLegacy: 2},
		{name: "empty string", payload: `{"data":"","ts":1604312615051}`},
		{name: "null", payload: `{"data":null,"ts":1604312615051}`},
		{name: "malformed document", payload: `{`, expectedErr: true},
		{name: "malformed data", payload: `{"data":1}`, expectedErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var timestamp types.Time
			type record struct {
				ID int64 `json:"id"`
			}
			type page struct {
				Items     []record `json:"items"`
				TotalPage int64    `json:"total_page"`
			}
			var array []record
			var legacy page
			err := unmarshalV3FuturesResponse([]byte(tc.payload), &timestamp, &array, &legacy)
			if tc.expectedErr {
				require.Error(t, err, "unmarshalV3FuturesResponse must return the expected error")
				return
			}
			require.NoError(t, err, "unmarshalV3FuturesResponse must not error")
			assert.Len(t, array, tc.expectedArray, "array response should decode")
			assert.Equal(t, tc.expectedLegacy, legacy.TotalPage, "legacy pagination should decode")
			assert.Equal(t, time.UnixMilli(1604312615051), timestamp.Time(), "timestamp should decode")
		})
	}
}

func TestFuturesV3RecordsUnmarshalJSON(t *testing.T) {
	t.Parallel()
	type record struct {
		QueryID uint64 `json:"query_id"`
	}
	type page struct {
		Records   []record `json:"financial_record"`
		TotalPage uint64   `json:"total_page"`
	}
	for _, tc := range []struct {
		name, payload string
		wantID        uint64
		wantPage      uint64
		wantErr       bool
	}{
		{name: "array", payload: `[{"query_id":18446744073709551615}]`, wantID: 18446744073709551615},
		{name: "page", payload: `{"financial_record":[{"query_id":12}],"total_page":2}`, wantID: 12, wantPage: 2},
		{name: "empty string", payload: `""`},
		{name: "null", payload: `null`},
		{name: "missing result"},
		{name: "empty array", payload: `[]`},
		{name: "empty page", payload: `{}`},
		{name: "malformed array", payload: `[{`, wantErr: true},
		{name: "wrong shape", payload: `true`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var records []record
			var p page
			response := futuresV3Records[record, page]{Array: &records, Page: &p}
			err := response.UnmarshalJSON([]byte(tc.payload))
			if tc.wantErr {
				require.Error(t, err, "invalid V3 record shapes must fail")
				return
			}
			require.NoError(t, err, "supported V3 record shapes must decode")
			assert.Equal(t, tc.wantPage, p.TotalPage, "legacy pagination should remain available")
			if tc.wantPage != 0 {
				records = p.Records
			}
			if tc.wantID == 0 {
				assert.Empty(t, records, "empty responses should contain no records")
				return
			}
			require.Len(t, records, 1, "response must contain one record")
			assert.Equal(t, tc.wantID, records[0].QueryID, "record identifier should retain its full range")
		})
	}
}

func TestFuturesOrderHistoryResponseUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, payload string
		exp           LegacyOrderPriceType
	}{
		{name: "numeric order price type", payload: `{"order_price_type":6,"is_tpsl":"0"}`, exp: "post_only"},
		{name: "named order price type", payload: `{"order_price_type":"limit","is_tpsl":0}`, exp: "limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var response FuturesOrderHistoryResponse
			require.NoError(t, json.Unmarshal([]byte(tc.payload), &response), "Unmarshal must not error")
			assert.Equal(t, tc.exp, response.OrderPriceType, "Unmarshal should decode both forms of the order price type")
		})
	}
}

func TestFuturesContractInfoResponseUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		date          string
		expected      time.Time
		expectedError bool
	}{
		{name: "delivery date", date: "20210813", expected: time.Date(2021, time.August, 13, 0, 0, 0, 0, time.UTC)},
		{name: "empty date"},
		{name: "invalid date", date: "20211313", expectedError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := []byte(`{"contract_code":"BTC210813","delivery_date":"` + tc.date + `","contract_status":1}`)
			var response FuturesContractInfoResponse
			err := json.Unmarshal(payload, &response)
			if tc.expectedError {
				require.ErrorIs(t, err, types.ErrInvalidTimestampFormat, "invalid delivery dates must fail decoding")
				return
			}
			require.NoError(t, err, "contract information must decode")
			assert.Equal(t, tc.expected, response.DeliveryDate.Time(), "delivery date should use the documented calendar format")
			assert.Equal(t, uint64(1), response.ContractStatus, "contract status should decode")
		})
	}
}

func TestFuturesErrorCodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, key string
		response  any
	}{
		{name: "FuturesCancelOrderError", key: "err_code", response: new(FuturesCancelOrderError)},
		{name: "FuturesTriggerHistoryOrder", key: "fail_code", response: new(FuturesTriggerHistoryOrder)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, json.Unmarshal([]byte(`{"`+tc.key+`":1001}`), tc.response), "documented positive error code must decode")
			require.Error(t, json.Unmarshal([]byte(`{"`+tc.key+`":-1}`), tc.response), "negative error code must not decode into an unsigned field")
		})
	}
}

package htx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/types"
)

func TestSwapTriggerOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, triggered, inserted   string
		wantTriggered, wantInserted time.Time
	}{
		{name: "executed", triggered: `1603874307537`, inserted: `1603874307538`, wantTriggered: time.UnixMilli(1603874307537), wantInserted: time.UnixMilli(1603874307538)},
		{name: "not executed", triggered: `null`, inserted: `0`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := `{"status":"ok","ts":1603874865911,"data":{"orders":[{"order_id":9007199254740993,"created_at":1603874307536,"canceled_at":1603874307539,"order_id_str":"9007199254740993","triggered_at":` + tc.triggered + `,"order_insert_at":` + tc.inserted + `}],"total_page":1,"current_page":1,"total_size":1}}`
			var resp DataResponse[*SwapTriggerOrderHistoryResponse]
			require.NoError(t, json.Unmarshal([]byte(raw), &resp), "the trigger order history must decode")
			exp := &SwapTriggerOrderHistoryResponse{
				Orders: []SwapTriggerOrder{{
					OrderID:       9007199254740993,
					OrderIDString: "9007199254740993",
					CreatedAt:     types.Time(time.UnixMilli(1603874307536)),
					TriggeredAt:   types.Time(tc.wantTriggered),
					OrderInsertAt: types.Time(tc.wantInserted),
					CancelledAt:   types.Time(time.UnixMilli(1603874307539)),
				}},
				TotalPage:   1,
				CurrentPage: 1,
				TotalSize:   1,
			}
			assert.Equal(t, exp, resp.Data, "the trigger order should keep every digit of its ID and its times by execution state")
		})
	}
}

func TestSwapErrorCodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, key string
		response  any
	}{
		{name: "BatchOrderError", key: "err_code", response: new(BatchOrderError)},
		{name: "SwapCancelOrderError", key: "err_code", response: new(SwapCancelOrderError)},
		{name: "SwapTriggerOrder", key: "fail_code", response: new(SwapTriggerOrder)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, json.Unmarshal([]byte(`{"`+tc.key+`":1001}`), tc.response), "a documented positive error code must decode")
			require.Error(t, json.Unmarshal([]byte(`{"`+tc.key+`":-1}`), tc.response), "a negative error code must not decode into an unsigned field")
		})
	}
}

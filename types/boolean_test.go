package types

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

func TestBooleanUnmarshal(t *testing.T) {
	t.Parallel()
	data := []byte(`{"value": true, "another_value": "true", "third_value": "false", "fourth_value": 1, "fifth_value": 0, "sixth_value": "1", "seventh_value": "0", "empty": "", "upper_true": "TRUE", "upper_false": "FALSE"}`)
	var result map[string]Boolean
	err := json.Unmarshal(data, &result)
	require.NoError(t, err, "Unmarshal must not error")
	assert.True(t, result["value"].Bool(), "true should decode as true")
	assert.True(t, result["another_value"].Bool(), `"true" should decode as true`)
	assert.False(t, result["third_value"].Bool(), `"false" should decode as false`)
	assert.True(t, result["fourth_value"].Bool(), "1 should decode as true")
	assert.False(t, result["fifth_value"].Bool(), "0 should decode as false")
	assert.True(t, result["sixth_value"].Bool(), `"1" should decode as true`)
	assert.False(t, result["seventh_value"].Bool(), `"0" should decode as false`)
	assert.False(t, result["empty"].Bool(), `"" should decode as false`)
	assert.True(t, result["upper_true"].Bool(), `"TRUE" should decode as true`)
	assert.False(t, result["upper_false"].Bool(), `"FALSE" should decode as false`)

	for _, invalid := range []string{`{"value": "3"}`, `{"value": null}`} {
		err = json.Unmarshal([]byte(invalid), &result)
		require.ErrorIsf(t, err, errInvalidBooleanValue, "Unmarshal must reject %s", invalid)
	}
}

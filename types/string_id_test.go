package types

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

func TestStringIDUnmarshalJSON(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		input string
		exp   StringID
	}{
		{name: "null", input: `null`, exp: ""},
		{name: "empty string", input: `""`, exp: ""},
		{name: "client string", input: `"my-order-1"`, exp: "my-order-1"},
		{name: "escaped string", input: `"my\u002dorder"`, exp: "my-order"},
		{name: "bare zero", input: `0`, exp: "0"},
		{name: "bare max uint64", input: `18446744073709551615`, exp: "18446744073709551615"},
		{name: "padded integer", input: ` 123 `, exp: "123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got StringID
			require.NoError(t, json.Unmarshal([]byte(tc.input), &got), "Unmarshal must decode a valid StringID")
			assert.Equal(t, tc.exp, got, "StringID should match expected value")
			assert.Equal(t, string(tc.exp), got.String(), "String should return the underlying string")

			held := StringID("previous")
			require.NoError(t, held.UnmarshalJSON([]byte(tc.input)), "UnmarshalJSON must decode a valid StringID")
			assert.Equal(t, tc.exp, held, "UnmarshalJSON should overwrite the prior value")
		})
	}

	v, err := StringID("18446744073709551615").Uint64()
	require.NoError(t, err, "Uint64 must parse a decimal StringID")
	assert.Equal(t, uint64(18446744073709551615), v, "Uint64 should match parsed value")
	_, err = StringID("my-order-1").Uint64()
	assert.Error(t, err, "Uint64 should reject a non-numeric StringID")

	for _, invalid := range []string{``, `-1`, `1.5`, `18446744073709551616`, `true`, `{}`, `"`} {
		t.Run("invalid "+invalid, func(t *testing.T) {
			t.Parallel()
			held := StringID("previous")
			assert.ErrorIs(t, held.UnmarshalJSON([]byte(invalid)), ErrInvalidStringID, "UnmarshalJSON should reject invalid input")
			assert.Equal(t, StringID("previous"), held, "failed decode should preserve the prior StringID")
		})
	}

	t.Run("nil receiver", func(t *testing.T) {
		t.Parallel()
		var s *StringID
		assert.ErrorIs(t, s.UnmarshalJSON([]byte(`"abc"`)), ErrInvalidStringID, "nil receiver should error")
	})
}

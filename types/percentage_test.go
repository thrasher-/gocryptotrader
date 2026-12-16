package types

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

func TestPercentageUnmarshalJSON(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		input string
		exp   Percentage
	}{
		{name: "bare number", input: `0.05`, exp: 0.05},
		{name: "negative bare number", input: `-2.5`, exp: -2.5},
		{name: "quoted number", input: `"0.05"`, exp: 0.05},
		{name: "quoted with percent sign", input: `"5.25%"`, exp: 5.25},
		{name: "negative quoted with percent sign", input: `"-1.5%"`, exp: -1.5},
		{name: "empty string", input: `""`, exp: 0},
		{name: "null", input: `null`, exp: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got Percentage
			require.NoError(t, json.Unmarshal([]byte(tc.input), &got), "Unmarshal must decode a valid Percentage")
			assert.Equal(t, tc.exp, got, "Percentage should match expected value")
			assert.Equal(t, float64(tc.exp), got.Float64(), "Float64 should return the underlying value")

			direct := Percentage(99)
			require.NoError(t, direct.UnmarshalJSON([]byte(tc.input)), "UnmarshalJSON must decode a valid Percentage")
			assert.Equal(t, tc.exp, direct, "UnmarshalJSON should overwrite prior value")
		})
	}

	for _, invalid := range []string{``, `"%"`, `"5%%"`, `5%`, `"abc"`, `"1.2`, `true`, `{}`} {
		t.Run("invalid "+invalid, func(t *testing.T) {
			t.Parallel()
			held := Percentage(7)
			assert.ErrorIs(t, held.UnmarshalJSON([]byte(invalid)), ErrInvalidPercentage, "UnmarshalJSON should reject invalid percentage")
			assert.Equal(t, Percentage(7), held, "failed decode should preserve the prior Percentage")
		})
	}

	for _, nonFinite := range []string{`"NaN"`, `"NaN%"`, `"Inf"`, `"-Infinity%"`} {
		t.Run("non-finite "+nonFinite, func(t *testing.T) {
			t.Parallel()
			held := Percentage(7)
			assert.ErrorIs(t, held.UnmarshalJSON([]byte(nonFinite)), ErrNonFiniteNumber, "UnmarshalJSON should reject non-finite percentage")
			assert.Equal(t, Percentage(7), held, "failed decode should preserve the prior Percentage")
		})
	}

	t.Run("nil receiver", func(t *testing.T) {
		t.Parallel()
		var p *Percentage
		input := []byte(`"5%"`)
		assert.ErrorIs(t, p.UnmarshalJSON(input), ErrInvalidPercentage, "nil receiver should error")
	})
}

package htx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestV5BooleanUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input string
		expected    V5Boolean
		wantErr     bool
	}{
		{name: "empty string", input: `""`},
		{name: "boolean", input: `true`, expected: true},
		{name: "quoted boolean", input: `"true"`, expected: true},
		{name: "invalid", input: `null`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var value V5Boolean
			err := value.UnmarshalJSON([]byte(tc.input))
			if tc.wantErr {
				require.Error(t, err, "UnmarshalJSON must reject an invalid V5 boolean")
				return
			}
			require.NoError(t, err, "UnmarshalJSON must decode a V5 boolean")
			assert.Equal(t, tc.expected, value, "UnmarshalJSON should decode the boolean")
		})
	}
}

func TestV5BooleanBool(t *testing.T) {
	t.Parallel()
	assert.True(t, V5Boolean(true).Bool(), "Bool should return true")
	assert.False(t, V5Boolean(false).Bool(), "Bool should return false")
}

func TestV5OrderStateUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input string
		expected    V5OrderState
		expectedErr error
		wantErr     bool
	}{
		{name: "named", input: `"filled"`, expected: "filled"},
		{name: "preparing", input: `1`, expected: "NEW"},
		{name: "submitting", input: `2`, expected: "NEW"},
		{name: "cancelling", input: `11`, expected: "CANCELLING"},
		{name: "numeric", input: `3`, expected: "ACTIVE"},
		{name: "malformed named", input: `"filled`, wantErr: true},
		{name: "non-numeric", input: `true`, wantErr: true},
		{name: "unsupported numeric", input: `99`, expectedErr: errInvalidOrderStatus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var state V5OrderState
			err := state.UnmarshalJSON([]byte(tc.input))
			switch {
			case tc.expectedErr != nil:
				require.ErrorIs(t, err, tc.expectedErr, "UnmarshalJSON must return the expected state error")
			case tc.wantErr:
				require.Error(t, err, "UnmarshalJSON must reject invalid state data")
			default:
				require.NoError(t, err, "UnmarshalJSON must decode a V5 order state")
				assert.Equal(t, tc.expected, state, "UnmarshalJSON should decode the state")
			}
		})
	}
}

func TestV5OrderIdentifierUnmarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, payload, want string
		wantErr             bool
	}{
		{name: "null", payload: `null`},
		{name: "empty string", payload: `""`},
		{name: "client identifier", payload: `"my-order-1"`, want: "my-order-1"},
		{name: "escaped identifier", payload: `"my-order"`, want: "my-order"},
		{name: "zero", payload: `0`, want: "0"},
		{name: "maximum integer", payload: `18446744073709551615`, want: "18446744073709551615"},
		{name: "whitespace", payload: ` 123 `, want: "123"},
		{name: "negative integer", payload: `-1`, wantErr: true},
		{name: "fraction", payload: `1.5`, wantErr: true},
		{name: "overflow", payload: `18446744073709551616`, wantErr: true},
		{name: "boolean", payload: `true`, wantErr: true},
		{name: "object", payload: `{}`, wantErr: true},
		{name: "invalid string", payload: `"`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identifier := v5OrderIdentifier("previous")
			err := identifier.UnmarshalJSON([]byte(tc.payload))
			if tc.wantErr {
				require.Error(t, err, "UnmarshalJSON must reject an invalid identifier")
				assert.Equal(t, v5OrderIdentifier("previous"), identifier, "UnmarshalJSON should leave the identifier unchanged on failure")
				return
			}
			require.NoError(t, err, "UnmarshalJSON must decode a valid identifier")
			assert.Equal(t, tc.want, string(identifier), "UnmarshalJSON should keep the identifier's exact value")
		})
	}
}

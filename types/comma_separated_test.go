package types

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

type customTag string

type upperText string

var errEmptyUpperText = errors.New("empty upper text")

func (u *upperText) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		return errEmptyUpperText
	}
	*u = upperText(text)
	return nil
}

func (u upperText) MarshalText() ([]byte, error) {
	if u == "FAIL" {
		return nil, errEmptyUpperText
	}
	return []byte(u), nil
}

func TestCommaSeparatedUnmarshalJSON(t *testing.T) {
	t.Parallel()

	t.Run("strings", func(t *testing.T) {
		t.Parallel()
		var got CommaSeparated[string]
		require.NoError(t, json.Unmarshal([]byte(`"BNB,BTC,ETH"`), &got), "Unmarshal must decode string elements")
		assert.Equal(t, CommaSeparated[string]{"BNB", "BTC", "ETH"}, got, "decoded strings should match")
	})

	t.Run("named string type", func(t *testing.T) {
		t.Parallel()
		var got CommaSeparated[customTag]
		require.NoError(t, json.Unmarshal([]byte(`"SPOT,MARGIN"`), &got), "Unmarshal must decode named string elements")
		assert.Equal(t, CommaSeparated[customTag]{"SPOT", "MARGIN"}, got, "decoded named strings should match")
	})

	t.Run("uint64", func(t *testing.T) {
		t.Parallel()
		var got CommaSeparated[uint64]
		require.NoError(t, json.Unmarshal([]byte(`"12345678,12345679"`), &got), "Unmarshal must decode uint64 elements")
		assert.Equal(t, CommaSeparated[uint64]{12345678, 12345679}, got, "decoded uint64 values should match")

		held := CommaSeparated[uint64]{1, 2}
		assert.ErrorIs(t, json.Unmarshal([]byte(`"123,bad"`), &held), ErrInvalidListElement, "invalid uint64 element should fail")
		assert.Equal(t, CommaSeparated[uint64]{1, 2}, held, "failed decode should leave prior slice unchanged")
	})

	t.Run("int64", func(t *testing.T) {
		t.Parallel()
		var got CommaSeparated[int64]
		require.NoError(t, json.Unmarshal([]byte(`"-5,0,42"`), &got), "Unmarshal must decode int64 elements")
		assert.Equal(t, CommaSeparated[int64]{-5, 0, 42}, got, "decoded int64 values should match")

		assert.ErrorIs(t, json.Unmarshal([]byte(`"1,notint"`), &got), ErrInvalidListElement, "invalid int64 element should fail")
	})

	t.Run("TextUnmarshaler", func(t *testing.T) {
		t.Parallel()
		var got CommaSeparated[upperText]
		require.NoError(t, json.Unmarshal([]byte(`"BTC,ETH"`), &got), "Unmarshal must decode TextUnmarshaler elements")
		assert.Equal(t, CommaSeparated[upperText]{"BTC", "ETH"}, got, "decoded TextUnmarshaler values should match")

		err := json.Unmarshal([]byte(`"BTC,"`), &got)
		assert.ErrorIs(t, err, ErrInvalidListElement, "TextUnmarshaler failure should wrap ErrInvalidListElement")
		assert.ErrorIs(t, err, errEmptyUpperText, "TextUnmarshaler failure should retain underlying error")
	})

	t.Run("empty and null", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{`""`, `null`} {
			prior := CommaSeparated[string]{"held"}
			got := prior
			require.NoError(t, json.Unmarshal([]byte(input), &got), "Unmarshal must accept empty or null input")
			assert.Nil(t, got, "empty or null input should decode to a nil slice")
			assert.Equal(t, CommaSeparated[string]{"held"}, prior, "prior slice backing array should stay untouched")
		}
	})

	t.Run("unsupported element type and non-string JSON", func(t *testing.T) {
		t.Parallel()
		var unsupported CommaSeparated[bool]
		assert.ErrorIs(t, json.Unmarshal([]byte(`"true,false"`), &unsupported), ErrUnsupportedListElement, "unsupported element type should fail")

		var s CommaSeparated[string]
		assert.Error(t, json.Unmarshal([]byte(`123`), &s), "non-string JSON should fail")

		var nilReceiver *CommaSeparated[string]
		assert.ErrorIs(t, nilReceiver.UnmarshalJSON([]byte(`"a"`)), ErrInvalidListElement, "nil receiver should error")
	})
}

func TestCommaSeparatedMarshalJSON(t *testing.T) {
	t.Parallel()

	data, err := json.Marshal(CommaSeparated[string]{"BNB", "BTC"})
	require.NoError(t, err, "Marshal must encode string elements")
	assert.Equal(t, `"BNB,BTC"`, string(data), "encoded string list should match")

	data, err = json.Marshal(CommaSeparated[customTag]{"SPOT", "MARGIN"})
	require.NoError(t, err, "Marshal must encode named string elements")
	assert.Equal(t, `"SPOT,MARGIN"`, string(data), "encoded named string list should match")

	data, err = json.Marshal(CommaSeparated[uint64]{1, 2})
	require.NoError(t, err, "Marshal must encode uint64 elements")
	assert.Equal(t, `"1,2"`, string(data), "encoded uint64 list should match")

	data, err = json.Marshal(CommaSeparated[int64]{-1, 2})
	require.NoError(t, err, "Marshal must encode int64 elements")
	assert.Equal(t, `"-1,2"`, string(data), "encoded int64 list should match")

	data, err = json.Marshal(CommaSeparated[upperText]{"BTC", "ETH"})
	require.NoError(t, err, "Marshal must encode TextMarshaler elements")
	assert.Equal(t, `"BTC,ETH"`, string(data), "encoded TextMarshaler list should match")

	data, err = json.Marshal(CommaSeparated[string]{})
	require.NoError(t, err, "Marshal must encode empty slice")
	assert.Equal(t, `""`, string(data), "empty slice should marshal to empty string")

	var nilList CommaSeparated[string]
	data, err = json.Marshal(nilList)
	require.NoError(t, err, "Marshal must encode nil slice")
	assert.Equal(t, `null`, string(data), "nil slice should marshal to null")

	_, err = json.Marshal(CommaSeparated[upperText]{"FAIL"})
	assert.ErrorIs(t, err, ErrInvalidListElement, "TextMarshaler error should propagate")

	_, err = json.Marshal(CommaSeparated[bool]{true})
	assert.ErrorIs(t, err, ErrUnsupportedListElement, "unsupported element type should fail MarshalJSON")
}

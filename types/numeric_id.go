package types

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"

	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

// Identifier decoding errors.
var (
	ErrInvalidNumericID = errors.New("invalid numeric ID")
	ErrInvalidStringID  = errors.New("invalid string ID")
)

// NumericID is an unsigned integer identifier that exchanges send as a bare JSON number on some
// endpoints and as a quoted decimal string on others. Parsing integer tokens directly avoids
// float64 precision loss for identifiers above 2^53.
type NumericID uint64

// UnmarshalJSON decodes a bare unsigned integer or a quoted decimal string into n.
// null and an empty string decode to 0; failed decodes leave n unchanged.
func (n *NumericID) UnmarshalJSON(data []byte) error {
	if n == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidNumericID)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return fmt.Errorf("%w: empty input", ErrInvalidNumericID)
	}
	if bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*n = 0
		return nil
	}
	if data[0] == '"' {
		if len(data) < 2 || data[len(data)-1] != '"' {
			return fmt.Errorf("%w: %q", ErrInvalidNumericID, data)
		}
		data = data[1 : len(data)-1]
	}
	v, err := strconv.ParseUint(string(data), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: %q: %w", ErrInvalidNumericID, data, err)
	}
	*n = NumericID(v)
	return nil
}

// Uint64 returns the identifier as a uint64.
func (n NumericID) Uint64() uint64 {
	return uint64(n)
}

// String returns the identifier in decimal.
func (n NumericID) String() string {
	return strconv.FormatUint(uint64(n), 10)
}

// StringID is an identifier that exchanges send either as a JSON string (including non-numeric
// client order IDs) or as a bare unsigned JSON integer without float64 precision loss.
type StringID string

// UnmarshalJSON decodes a JSON string or a bare unsigned 64-bit integer into s.
// null decodes to ""; failed decodes leave s unchanged.
func (s *StringID) UnmarshalJSON(data []byte) error {
	if s == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidStringID)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return fmt.Errorf("%w: empty input", ErrInvalidStringID)
	}
	if bytes.Equal(data, []byte("null")) {
		*s = ""
		return nil
	}
	if data[0] == '"' {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidStringID, err)
		}
		*s = StringID(v)
		return nil
	}
	var v uint64
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStringID, err)
	}
	*s = StringID(strconv.FormatUint(v, 10))
	return nil
}

// String returns the identifier as a string.
func (s StringID) String() string {
	return string(s)
}

// Uint64 parses the identifier as a base-10 uint64.
func (s StringID) Uint64() (uint64, error) {
	return strconv.ParseUint(string(s), 10, 64)
}

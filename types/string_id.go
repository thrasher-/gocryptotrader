package types

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"

	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

// ErrInvalidStringID is returned when a value cannot be decoded as a StringID.
var ErrInvalidStringID = errors.New("invalid string ID")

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

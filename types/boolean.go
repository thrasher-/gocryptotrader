package types

import (
	"bytes"
	"errors"
	"strings"
)

var errInvalidBooleanValue = errors.New("invalid value for Boolean type")

// Boolean represents a boolean value and implements json.Unmarshaler
type Boolean bool

// UnmarshalJSON implements json.Unmarshaler and converts JSON boolean, numeric 0/1,
// empty-string and quoted boolean representations into a Boolean value.
func (b *Boolean) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch string(data) {
	case "1", "true":
		*b = Boolean(true)
		return nil
	case "0", "false":
		*b = Boolean(false)
		return nil
	}
	if len(data) >= 2 && data[0] == '"' && data[len(data)-1] == '"' {
		inner := string(data[1 : len(data)-1])
		switch {
		case inner == "1" || strings.EqualFold(inner, "true"):
			*b = Boolean(true)
			return nil
		case inner == "" || inner == "0" || strings.EqualFold(inner, "false"):
			*b = Boolean(false)
			return nil
		}
	}
	return errInvalidBooleanValue
}

// Bool returns the underlying bool
func (b Boolean) Bool() bool {
	return bool(b)
}

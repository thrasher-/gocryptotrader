package types

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrInvalidPercentage is returned when a Percentage cannot be decoded from JSON.
var ErrInvalidPercentage = errors.New("invalid percentage")

// Percentage is a floating-point percentage that exchanges send as a JSON number or a string with
// or without a trailing percent sign, such as 0.05, "0.05" or "5%". The numeric value is kept as
// sent without rescaling.
type Percentage float64

// UnmarshalJSON decodes a percentage from a bare number or a quoted string with an optional
// trailing percent sign. null and an empty string decode to 0; non-finite values return
// ErrNonFiniteNumber.
func (p *Percentage) UnmarshalJSON(data []byte) error {
	if p == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidPercentage)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return fmt.Errorf("%w: empty input", ErrInvalidPercentage)
	}
	if bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*p = 0
		return nil
	}
	var raw string
	if data[0] == '"' {
		if len(data) < 2 || data[len(data)-1] != '"' {
			return fmt.Errorf("%w: %s", ErrInvalidPercentage, data)
		}
		raw = strings.TrimSuffix(string(data[1:len(data)-1]), "%")
	} else {
		raw = string(data)
	}
	if raw == "" {
		return fmt.Errorf("%w: %s", ErrInvalidPercentage, data)
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidPercentage, data)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%w: %s", ErrNonFiniteNumber, data)
	}
	*p = Percentage(v)
	return nil
}

// Float64 returns the percentage as a float64.
func (p Percentage) Float64() float64 {
	return float64(p)
}

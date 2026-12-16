package types

import (
	"bytes"
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/thrasher-corp/gocryptotrader/encoding/json"
)

// CommaSeparated decoding and encoding errors.
var (
	ErrInvalidListElement     = errors.New("invalid comma-separated list element")
	ErrUnsupportedListElement = errors.New("unsupported comma-separated list element type")
)

// CommaSeparated holds a list sent as a single comma-separated JSON string, such as "BNB,BTC,ETH"
// or "12345678,12345679". Elements may be string (or any named string type), uint64, int64, or any
// type whose pointer implements encoding.TextUnmarshaler (such as currency.Code).
type CommaSeparated[T any] []T

// UnmarshalJSON decodes a comma-separated JSON string into new slice elements. null and an empty
// string decode into a nil slice; failed decodes leave c unchanged.
func (c *CommaSeparated[T]) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidListElement)
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*c = nil
		return nil
	}
	var list string
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	if list == "" {
		*c = nil
		return nil
	}
	items := strings.Split(list, ",")
	elements := make(CommaSeparated[T], len(items))
	elemKind := reflect.TypeFor[T]().Kind()
	for i, item := range items {
		switch dst := any(&elements[i]).(type) {
		case encoding.TextUnmarshaler:
			if err := dst.UnmarshalText([]byte(item)); err != nil {
				return fmt.Errorf("%w %q: %w", ErrInvalidListElement, item, err)
			}
		case *string:
			*dst = item
		case *uint64:
			v, err := strconv.ParseUint(item, 10, 64)
			if err != nil {
				return fmt.Errorf("%w %q: %w", ErrInvalidListElement, item, err)
			}
			*dst = v
		case *int64:
			v, err := strconv.ParseInt(item, 10, 64)
			if err != nil {
				return fmt.Errorf("%w %q: %w", ErrInvalidListElement, item, err)
			}
			*dst = v
		default:
			if elemKind == reflect.String {
				reflect.ValueOf(&elements[i]).Elem().SetString(item)
				continue
			}
			return fmt.Errorf("%w: %T", ErrUnsupportedListElement, elements[i])
		}
	}
	*c = elements
	return nil
}

// MarshalJSON encodes c as a single comma-separated JSON string, or null when c is nil.
func (c CommaSeparated[T]) MarshalJSON() ([]byte, error) {
	if c == nil {
		return []byte("null"), nil
	}
	if len(c) == 0 {
		return []byte(`""`), nil
	}
	parts := make([]string, len(c))
	elemKind := reflect.TypeFor[T]().Kind()
	for i, elem := range c {
		switch v := any(elem).(type) {
		case encoding.TextMarshaler:
			text, err := v.MarshalText()
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrInvalidListElement, err)
			}
			parts[i] = string(text)
		case string:
			parts[i] = v
		case uint64:
			parts[i] = strconv.FormatUint(v, 10)
		case int64:
			parts[i] = strconv.FormatInt(v, 10)
		case fmt.Stringer:
			parts[i] = v.String()
		default:
			if elemKind == reflect.String {
				parts[i] = reflect.ValueOf(elem).String()
				continue
			}
			return nil, fmt.Errorf("%w: %T", ErrUnsupportedListElement, elem)
		}
	}
	return json.Marshal(strings.Join(parts, ","))
}

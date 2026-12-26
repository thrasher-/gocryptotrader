package currency

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thrasher-corp/gocryptotrader/encoding/json"
	"github.com/thrasher-corp/gocryptotrader/internal/bsonwire"
)

// Public errors
var (
	ErrCurrencyCodeEmpty    = errors.New("currency code is empty")
	ErrCurrencyNotFound     = errors.New("currency code not found in list")
	ErrCurrencyPairEmpty    = errors.New("currency pair is empty")
	ErrCurrencyNotSupported = errors.New("currency not supported")
	ErrCurrencyPairsEmpty   = errors.New("currency pairs is empty")
	ErrCurrencyCodesEmpty   = errors.New("currency codes is empty")
)

var (
	errItemIsNil   = errors.New("item is nil")
	errItemIsEmpty = errors.New("item is empty")
	errRoleUnset   = errors.New("role unset")
)

var (
	// EMPTYCODE is an empty currency code
	EMPTYCODE Code
	// EMPTYPAIR is an empty currency pair
	EMPTYPAIR Pair
)

// String implements the stringer interface and returns a string representation
// of the underlying role.
func (r Role) String() string {
	switch r {
	case Fiat:
		return FiatCurrencyString
	case Cryptocurrency:
		return CryptocurrencyString
	case Token:
		return TokenString
	case Contract:
		return ContractString
	case Stable:
		return StableString
	default:
		return UnsetRoleString
	}
}

// MarshalJSON conforms Role to the marshaller interface
func (r Role) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.String())
}

// UnmarshalJSON conforms Role to the unmarshaller interface
func (r *Role) UnmarshalJSON(d []byte) error {
	var incoming string
	err := json.Unmarshal(d, &incoming)
	if err != nil {
		return err
	}

	switch incoming {
	case UnsetRoleString:
		*r = Unset
	case FiatCurrencyString:
		*r = Fiat
	case CryptocurrencyString:
		*r = Cryptocurrency
	case TokenString:
		*r = Token
	case ContractString:
		*r = Contract
	case StableString:
		*r = Stable
	default:
		return fmt.Errorf("unmarshal error role type %s unsupported for currency",
			incoming)
	}
	return nil
}

// HasData returns true if the type contains data
func (b *BaseCodes) HasData() bool {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	return len(b.Items) != 0
}

// GetFullCurrencyData returns a type that is read to dump to file
func (b *BaseCodes) GetFullCurrencyData() (File, error) {
	var file File
	b.mtx.Lock()
	defer b.mtx.Unlock()
	for _, stored := range b.Items {
		for x := range stored {
			switch stored[x].Role {
			case Unset:
				file.UnsetCurrency = append(file.UnsetCurrency, stored[x])
			case Fiat:
				file.FiatCurrency = append(file.FiatCurrency, stored[x])
			case Cryptocurrency:
				file.Cryptocurrency = append(file.Cryptocurrency, stored[x])
			case Token:
				file.Token = append(file.Token, stored[x])
			case Contract:
				file.Contracts = append(file.Contracts, stored[x])
			case Stable:
				file.Stable = append(file.Stable, stored[x])
			default:
				return file, errors.New("role undefined")
			}
		}
	}
	file.LastMainUpdate = b.LastMainUpdate.Unix()
	return file, nil
}

// GetCurrencies gets the full currency list from the base code type available
// from the currency system
func (b *BaseCodes) GetCurrencies() Currencies {
	b.mtx.Lock()
	currencies := make(Currencies, len(b.Items))
	var target int
	for _, stored := range b.Items {
		if len(stored) == 0 {
			continue
		}
		currencies[target] = Code{Item: stored[0]}
		target++
	}
	b.mtx.Unlock()
	return currencies
}

// UpdateCurrency updates or registers a currency/contract
func (b *BaseCodes) UpdateCurrency(update *Item) error {
	if update == nil {
		return errItemIsNil
	}

	if update.Symbol == "" {
		return errSymbolEmpty
	}

	if update.Role == Unset {
		return fmt.Errorf("cannot update currency %w for %s", errRoleUnset, update.Symbol)
	}

	update.Symbol = strings.ToUpper(update.Symbol)
	update.Lower = strings.ToLower(update.Symbol)

	b.mtx.Lock()
	defer b.mtx.Unlock()

	stored, ok := b.Items[update.Symbol]
	if ok {
		for x := range stored {
			if stored[x].Role != Unset && stored[x].Role != update.Role {
				continue
			}

			stored[x].Role = update.Role // NOTE: Update role is checked above.

			if update.FullName != "" {
				stored[x].FullName = update.FullName
			}
			if update.AssocChain != "" {
				stored[x].AssocChain = update.AssocChain
			}
			if update.ID != 0 {
				stored[x].ID = update.ID
			}
			return nil
		}
	}
	b.Items[update.Symbol] = append(b.Items[update.Symbol], update)
	if len(b.Items[update.Symbol]) == 1 {
		b.unpromoted.Add(1)
	}
	return nil
}

// Register registers a currency from a string and returns a currency code, this
// can optionally include a role when it is known.
func (b *BaseCodes) Register(c string, newRole Role) Code {
	if c == "" {
		return EMPTYCODE
	}
	if newRole == Unset {
		if code, ok := b.lookup(c); ok {
			return code
		}
	}

	isUpperCase := strings.ContainsFunc(c, func(r rune) bool { return unicode.IsLetter(r) && unicode.IsUpper(r) })

	// Force upper string storage and matching
	c = strings.ToUpper(c)

	b.mtx.Lock()
	defer b.mtx.Unlock()

	if b.Items == nil {
		b.Items = make(map[string][]*Item)
	}

	stored, ok := b.Items[c]
	if ok {
		for x := range stored {
			if newRole != Unset {
				if stored[x].Role != Unset && stored[x].Role != newRole {
					// This will duplicate item with same name but different
					// role if not matched in stored list.
					// TODO: This will need a specific update to NewCode() or
					// new function to find the exact name and role.
					continue
				}
				stored[x].Role = newRole
			}
			return Code{Item: stored[x], upperCase: isUpperCase}
		}
	}

	newItem := &Item{Symbol: c, Lower: strings.ToLower(c), Role: newRole}
	b.Items[c] = append(b.Items[c], newItem)
	if len(b.Items[c]) == 1 {
		b.unpromoted.Add(1)
	}
	return Code{Item: newItem, upperCase: isUpperCase}
}

// registerBytes registers a currency from raw bytes without allocating when the code is already registered
func (b *BaseCodes) registerBytes(c []byte) Code {
	if len(c) == 0 {
		return EMPTYCODE
	}
	if code, ok := b.lookupBytes(c); ok {
		return code
	}
	return b.Register(string(c), Unset)
}

func (b *BaseCodes) promoteSnapshot() {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	if b.snapshot.Load() != nil && b.unpromoted.Load() == 0 {
		return
	}
	snap := make(map[string]*Item, len(b.Items))
	for k, stored := range b.Items {
		if len(stored) != 0 {
			snap[k] = stored[0]
		}
	}
	b.snapshot.Store(&snap)
	b.unpromoted.Store(0)
	b.snapshotMisses.Store(0)
}

func (b *BaseCodes) lookupUpper(upper []byte, isUpperCase bool) (Code, bool) {
	snap := b.snapshot.Load()
	if snap != nil {
		if item := (*snap)[string(upper)]; item != nil {
			return Code{Item: item, upperCase: isUpperCase}, true
		}
		if b.unpromoted.Load() == 0 {
			return EMPTYCODE, false
		}
	}
	b.mtx.RLock()
	stored := b.Items[string(upper)]
	var item *Item
	if len(stored) != 0 {
		item = stored[0]
	}
	b.mtx.RUnlock()
	if item == nil {
		return EMPTYCODE, false
	}
	if snap == nil || b.snapshotMisses.Add(1) >= b.unpromoted.Load() {
		b.promoteSnapshot()
	}
	return Code{Item: item, upperCase: isUpperCase}, true
}

// lookup returns the code already registered for c, upper casing c on the stack, so that registering
// a known code of up to 32 ASCII bytes without a role neither allocates nor takes a lock once promoted;
// it reports false for codes it cannot upper case that way
func (b *BaseCodes) lookup(c string) (Code, bool) {
	var upper [32]byte
	if len(c) > len(upper) {
		return EMPTYCODE, false
	}
	var isUpperCase bool
	for i := range len(c) {
		ch := c[i]
		switch {
		case ch >= utf8.RuneSelf:
			return EMPTYCODE, false
		case 'a' <= ch && ch <= 'z':
			ch -= 'a' - 'A'
		case 'A' <= ch && ch <= 'Z':
			isUpperCase = true
		}
		upper[i] = ch
	}
	return b.lookupUpper(upper[:len(c)], isUpperCase)
}

func (b *BaseCodes) lookupBytes(c []byte) (Code, bool) {
	var upper [32]byte
	if len(c) > len(upper) {
		return EMPTYCODE, false
	}
	var isUpperCase bool
	for i, ch := range c {
		switch {
		case ch >= utf8.RuneSelf:
			return EMPTYCODE, false
		case 'a' <= ch && ch <= 'z':
			ch -= 'a' - 'A'
		case 'A' <= ch && ch <= 'Z':
			isUpperCase = true
		}
		upper[i] = ch
	}
	return b.lookupUpper(upper[:len(c)], isUpperCase)
}

// LoadItem sets item data
func (b *BaseCodes) LoadItem(item *Item) error {
	if item == nil {
		return errItemIsNil
	}

	if *item == (Item{}) {
		return errItemIsEmpty
	}

	item.Symbol = strings.ToUpper(item.Symbol)
	item.Lower = strings.ToLower(item.Symbol)

	b.mtx.Lock()
	defer b.mtx.Unlock()

	stored, ok := b.Items[item.Symbol]
	if ok {
		for x := range stored {
			if stored[x].Role == item.Role {
				return nil
			}

			if stored[x].Role == Unset && item.Role != Unset {
				stored[x].Role = item.Role
				return nil
			}
		}
	}
	b.Items[item.Symbol] = append(b.Items[item.Symbol], item)
	if len(b.Items[item.Symbol]) == 1 {
		b.unpromoted.Add(1)
	}
	return nil
}

// NewCode returns a new currency registered code
func NewCode(c string) Code {
	return storage.ValidateCode(c)
}

func newCodeFromBytes(c []byte) Code {
	return storage.currencyCodes.registerBytes(c)
}

// String conforms to the stringer interface
func (i *Item) String() string {
	return i.Symbol
}

// String converts the code to string
func (c Code) String() string {
	if c.Item == nil {
		return ""
	}
	if c.upperCase {
		return c.Item.Symbol
	}
	return c.Item.Lower
}

// Lower flags the Code to use LowerCase formatting, but does not change Symbol
// If Code cannot be lowercased then it will return Code unchanged
func (c Code) Lower() Code {
	if c.Item == nil {
		return c
	}
	c.upperCase = false
	return c
}

// Upper flags the Code to use UpperCase formatting, but does not change Symbol
// If Code cannot be uppercased then it will return Code unchanged
func (c Code) Upper() Code {
	if c.Item == nil {
		return c
	}
	c.upperCase = true
	return c
}

// UnmarshalJSON conforms type to the unmarshaler interface
func (c *Code) UnmarshalJSON(d []byte) error {
	if len(d) >= 2 && d[0] == '"' && d[len(d)-1] == '"' {
		inner := d[1 : len(d)-1]
		plainASCII := true
		for _, ch := range inner {
			if ch < 0x20 || ch >= utf8.RuneSelf || ch == '"' || ch == '\\' {
				plainASCII = false
				break
			}
		}
		if plainASCII {
			*c = newCodeFromBytes(inner)
			return nil
		}
	}
	var newcode string
	err := json.Unmarshal(d, &newcode)
	if err != nil {
		return err
	}
	*c = NewCode(newcode)
	return nil
}

// MarshalJSON conforms type to the marshaler interface
func (c Code) MarshalJSON() ([]byte, error) {
	if c.Item == nil {
		return json.Marshal("")
	}
	return json.Marshal(c.String())
}

// MarshalBSONValue implements bson.ValueMarshaler, storing the code as its string and keeping its case
func (c Code) MarshalBSONValue() (typ byte, data []byte, err error) {
	return bsonwire.TypeString, bsonwire.MarshalString(c.String()), nil
}

// UnmarshalBSONValue implements bson.ValueUnmarshaler.
func (c *Code) UnmarshalBSONValue(typ byte, data []byte) error {
	str, err := bsonwire.UnmarshalString(typ, data)
	if err != nil {
		return fmt.Errorf("currency.Code: %w", err)
	}
	*c = NewCode(str)
	return nil
}

// MarshalText implements encoding.TextMarshaler. sonic ignores MarshalJSON for map keys and
// consults this instead, as v1 did, so without it a map[Code]T cannot encode under sonic_on
func (c Code) MarshalText() ([]byte, error) {
	return []byte(c.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler, the decode half of the same map key contract
func (c *Code) UnmarshalText(d []byte) error {
	*c = NewCode(string(d))
	return nil
}

// IsEmpty returns true if the code is empty
func (c Code) IsEmpty() bool {
	return c.Item == nil || c.Item.Symbol == ""
}

// Equal returns if the code supplied is the same as the corresponding code
func (c Code) Equal(check Code) bool {
	return c.Item == check.Item
}

// IsFiatCurrency checks if the currency passed is an enabled fiat currency
func (c Code) IsFiatCurrency() bool {
	return c.Item != nil && c.Item.Role == Fiat
}

// IsCryptocurrency checks if the currency passed is an enabled CRYPTO currency.
// NOTE: All unset currencies will default to cryptocurrencies and stable coins
// are cryptocurrencies as well.
func (c Code) IsCryptocurrency() bool {
	return c.Item != nil && c.Item.Role&(Cryptocurrency|Stable) == c.Item.Role
}

// IsStableCurrency checks if the currency is a stable currency.
func (c Code) IsStableCurrency() bool {
	return c.Item != nil && c.Item.Role == Stable
}

// Currency allows an item to revert to a code
func (i *Item) Currency() Code {
	if i == nil {
		return EMPTYCODE
	}
	return NewCode(i.Symbol)
}

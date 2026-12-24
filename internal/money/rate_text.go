// SPDX-License-Identifier: MIT

package money

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// maxRateText is the longest text and the largest power of ten that ParseRate reads. Real rates are
// far shorter, and without a limit a few characters could ask for gigabytes of digits.
const maxRateText = 400

// ParseRate reads what Rate.String writes: a decimal number such as 1.08 or 6.6e-05, or a fraction
// of whole numbers such as 127/108. The value is exact.
func ParseRate(text string) (Rate, error) {
	if len(text) > maxRateText || strings.ContainsAny(text, "_xXbBoOpP") {
		return Rate{}, invalidRate(text)
	}
	if strings.ContainsAny(text, "eE") {
		if _, power, ok := strings.Cut(strings.ToLower(text), "e"); ok {
			if n, err := json.Number(strings.TrimPrefix(power, "+")).Int64(); err != nil || n > maxRateText || n < -maxRateText {
				return Rate{}, invalidRate(text)
			}
		}
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return Rate{}, invalidRate(text)
	}
	return fromRat(value), nil
}

func invalidRate(text string) error {
	return fmt.Errorf("%w: %.40q", ErrInvalidRate, text)
}

// reduced returns the value as math/big has it.
func (r Rate) reduced() *big.Rat {
	if r.Sign() == 0 {
		return new(big.Rat)
	}
	return new(big.Rat).SetFrac(r.num, r.den)
}

// String writes the rate exactly: as a decimal number when it has an end, and as a fraction in its
// lowest terms otherwise. ParseRate reads both.
func (r Rate) String() string {
	value := r.reduced()
	if places, finite := value.FloatPrec(); finite {
		return value.FloatString(places)
	}
	return value.String()
}

// Decimal writes the rate for a person, with at most the given number of decimals, rounded half
// away from zero, and without zeros at the end.
func (r Rate) Decimal(places int) string {
	text := r.reduced().FloatString(places)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	if text == "-0" {
		return "0"
	}
	return text
}

// Cmp returns -1, 0 or +1 when r is below, equal to or above s.
func (r Rate) Cmp(s Rate) int { return r.reduced().Cmp(s.reduced()) }

// MarshalJSON writes a number when the rate has an end as a decimal, which is what earlier versions
// wrote and read, and a text such as "127/108" otherwise.
func (r Rate) MarshalJSON() ([]byte, error) {
	text := r.String()
	if strings.Contains(text, "/") {
		return json.Marshal(text)
	}
	return []byte(text), nil
}

// UnmarshalJSON reads both forms. A number is taken as it is written, digit by digit.
func (r *Rate) UnmarshalJSON(data []byte) error {
	text := string(data)
	if text == "null" {
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
	}
	read, err := ParseRate(text)
	if err != nil {
		return err
	}
	*r = read
	return nil
}

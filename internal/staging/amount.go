// SPDX-License-Identifier: MIT

package staging

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/amountmath"
)

// ParseAmount reads the amount of a row as a person, a statement or a model wrote it. It is stricter
// than amountmath.Read in one way: an amount has a sign or a DR/CR marker, not both.
func ParseAmount(value string, decimals int) (int64, error) {
	marked := strings.ToUpper(strings.TrimSpace(value))
	if (strings.HasSuffix(marked, "DR") || strings.HasSuffix(marked, "CR")) && strings.ContainsAny(marked, "+-()\u2212") {
		return 0, fmt.Errorf("parse amount: %w", amountmath.ErrSigns)
	}
	minor, err := amountmath.Read(value, decimals, amountmath.Separators{})
	if err != nil {
		return 0, fmt.Errorf("parse amount: %w", err)
	}
	return minor, nil
}

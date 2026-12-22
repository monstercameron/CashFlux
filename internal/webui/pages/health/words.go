// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const currencyRates = "/settings?view=currencies"

// at is the address of a page with a query, given as names and values. Empty values are left out.
func at(path string, query ...string) string {
	values := url.Values{}
	for i := 0; i < len(query); i += 2 {
		if query[i+1] != "" {
			values.Set(query[i], query[i+1])
		}
	}
	if len(values) == 0 {
		return path
	}
	return path + "?" + values.Encode()
}

func dayWord(day time.Time) string { return day.Format(time.DateOnly) }

// whole writes an amount for a sentence.
func whole(m money.Money) string { return design.AmountText(m) }

func currencies(codes []string) design.Part {
	return design.Word("currencies", strings.Join(codes, ", "))
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, i18n.Int("count", count))...)
}

// line is a name with its value.
type line struct{ name, value string }

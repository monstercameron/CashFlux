// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// valueText writes a figure as its kind asks for.
func valueText(ctx context.Context, value studio.Value) string {
	switch value.Kind {
	case studio.Amount:
		return design.AmountText(value.Money)
	case studio.Percent:
		return i18n.T(ctx, "web.studio.percent", i18n.Str("number", numberText(ctx, value.Hundredths)))
	case studio.InMonths, studio.InDays:
		return i18n.Plural(ctx, "web.studio.in."+string(value.Kind), plotHundredths(value.Hundredths), i18n.Str("number", numberText(ctx, value.Hundredths)))
	case studio.YesNo:
		if value.Yes {
			return i18n.T(ctx, "web.studio.yes")
		}
		return i18n.T(ctx, "web.studio.no")
	case studio.Month:
		return design.Month(value.Day)
	}
	return numberText(ctx, value.Hundredths)
}

// shortPercents writes two percentages without decimals, unless they would then look the same.
func shortPercents(ctx context.Context, a, b studio.Value) (first, last string) {
	short := func(value studio.Value) string {
		half := int64(50)
		if value.Hundredths < 0 {
			half = -half
		}
		value.Hundredths = (value.Hundredths + half) / 100 * 100
		return i18n.T(ctx, "web.studio.percent", i18n.Str("number", numberText(ctx, value.Hundredths)))
	}
	if first, last = short(a), short(b); first == last {
		return valueText(ctx, a), valueText(ctx, b)
	}
	return first, last
}

// sumText writes a figure and beside it what it leaves out, so that a sum that is not complete never
// looks like one that is.
func sumText(ctx context.Context, value studio.Value, missing []string) string {
	if len(missing) == 0 {
		return valueText(ctx, value)
	}
	return i18n.T(ctx, "web.studio.part", i18n.Str("value", valueText(ctx, value)), i18n.Str("currencies", strings.Join(missing, i18n.T(ctx, "web.studio.sep"))))
}

// numberText writes a number that is kept in hundredths, without zeros at its end.
func numberText(_ context.Context, hundredths int64) string {
	return design.Decimal(hundredths, 2)
}

func decimalText(_ context.Context, value float64) string {
	fixed := strconv.FormatFloat(value, 'f', 2, 64)
	if hundredths, err := strconv.ParseInt(strings.ReplaceAll(fixed, ".", ""), 10, 64); err == nil {
		return design.Decimal(hundredths, 2)
	}
	return fixed
}

// plotHundredths is a number for a chart and for writing it down, never for a sum.
func plotHundredths(hundredths int64) float64 { return float64(hundredths) / 100 }

// labelText is the name of a figure: the household's own words or the translated ones of CashFlux.
func labelText(ctx context.Context, label studio.Label) string {
	if label.Code == "" {
		return label.Text
	}
	return design.Wording(ctx, label.Code, label.Args...)
}

func problemText(ctx context.Context, problem *kernel.Problem) string {
	if problem == nil {
		return ""
	}
	return design.Wording(ctx, problem.Code, problem.Args...)
}

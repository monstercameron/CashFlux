// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/web/intl"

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

// numberText writes a number that is kept in hundredths, without zeros at its end.
func numberText(ctx context.Context, hundredths int64) string {
	return decimalText(ctx, plotHundredths(hundredths))
}

func decimalText(ctx context.Context, value float64) string {
	return i18n.FormatNumber(ctx, value, intl.NumberOptions{MaximumFractionDigits: 2})
}

// plotHundredths is a number for a chart and for writing it down, never for a sum.
func plotHundredths(hundredths int64) float64 { return float64(hundredths) / 100 }

// labelText is the name of a figure: the household's own words or the translated ones of CashFlux.
func labelText(ctx context.Context, label studio.Label) string {
	if label.Code == "" {
		return label.Text
	}
	return wording(ctx, label.Code, label.Args...)
}

// explained are the problems that stand on the page while somebody types, with wording of its own.
var explained = map[string]string{
	studio.ProblemFormula: "formula", studio.ProblemUnknown: "unknown", studio.ProblemMixed: "mixed",
	studio.ProblemZero: "zero", studio.ProblemCircle: "circle",
}

func problemText(ctx context.Context, problem *kernel.Problem) string {
	if problem == nil {
		return ""
	}
	key, ok := explained[problem.Code]
	if !ok {
		return wording(ctx, problem.Code, problem.Args...)
	}
	var names []string
	for _, arg := range problem.Args {
		names = append(names, fmt.Sprint(arg))
	}
	return i18n.T(ctx, "web.studio.problem."+key, i18n.Str("name", strings.Join(names, ", ")))
}

// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// whole writes an amount for a sentence: without its cents, unless they are all there is.
func whole(m money.Money) string {
	if text := design.Whole(m); text != design.Whole(money.New(0, m.Currency)) {
		return text
	}
	return design.AmountText(m)
}

// percent is the part a line is of its list. A small one is not called nothing.
func percent(ctx context.Context, line reports.Line) string {
	if *line.Percent == 0 && !line.Amount.IsZero() {
		return i18n.T(ctx, "web.reports.underOne")
	}
	return strconv.Itoa(*line.Percent) + design.PercentMark()
}

// pair puts two facts on one line.
func pair(ctx context.Context, first, second string) string {
	return i18n.T(ctx, "web.reports.pair", i18n.Str("first", first), i18n.Str("second", second))
}

func currencies(ctx context.Context, codes []string) string {
	return strings.Join(codes, i18n.T(ctx, "web.reports.sep"))
}

// mergeMissing returns all unique currency codes from lists, sorted.
func mergeMissing(lists ...[]string) []string {
	var all []string
	for _, list := range lists {
		all = append(all, list...)
	}
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// negOrSame returns the negated amount using NegChecked.
func negOrSame(m money.Money) money.Money {
	if neg, err := m.NegChecked(); err == nil {
		return neg
	}
	return m
}

// weekdayName returns the localized full name of a weekday using a fixed Sunday (2023-01-01) base.
func weekdayName(day time.Weekday) string {
	return design.DateText(time.Date(2023, time.January, 1+int(day), 0, 0, 0, 0, time.UTC), design.DayInWeek)
}

// weekdayShort returns the localized short label of a weekday for charts.
func weekdayShort(ctx context.Context, day time.Weekday) string {
	return i18n.T(ctx, "web.reports.weekday.short."+strconv.Itoa(int(day)))
}

// monthName leaves the year out while it is the present one.
func monthName(month, today time.Time) string {
	if month.Year() == today.Year() {
		return design.DateText(month, design.MonthName)
	}
	return design.Month(month)
}

// calendar is the name of the month or the year a time is, and empty for any other time.
func calendar(span reports.Span, today time.Time) string {
	switch {
	case span.Time.Kind == reports.Month, span.Time.Kind == reports.Months && span.Time.Months == 1:
		return monthName(span.From, today)
	case span.Time.Kind == reports.Year:
		return span.From.Format(yearLayout)
	}
	return ""
}

// when says which time a figure is for, to go into a sentence: "in the last 12 months".
func when(ctx context.Context, p reports.Page) string {
	span := p.Span
	if name := calendar(span, p.Today); name != "" {
		key := "web.reports.when.in"
		if span.Running {
			key = "web.reports.when.soFar"
		}
		return i18n.T(ctx, key, i18n.Str("name", name))
	}
	from := i18n.Str("from", design.Day(ctx, span.From, p.Today))
	switch {
	case span.Time.Kind == reports.Months:
		return design.Plural(ctx, "web.reports.when.months", span.Time.Months)
	case span.Time.Kind == reports.AllDays:
		return i18n.T(ctx, "web.reports.when.since", from)
	case span.Days == 1:
		return i18n.T(ctx, "web.reports.when.day", from)
	}
	return i18n.T(ctx, "web.reports.when.days", i18n.Str("from", design.Day(ctx, span.From, p.Today)), i18n.Str("to", design.Day(ctx, span.To, p.Today)))
}

// than says what a figure is compared with, to go behind "more than".
func than(ctx context.Context, p reports.Page) string {
	if p.Before == nil {
		return ""
	}
	if name := calendar(*p.Before, p.Today); name != "" {
		key := "web.reports.than.in"
		if p.Before.Running {
			key = "web.reports.than.byDay"
		}
		return i18n.T(ctx, key, i18n.Str("name", name))
	}
	if p.Against == reports.YearBefore {
		return i18n.T(ctx, "web.reports.than.year")
	}
	if p.RightBefore() {
		return design.Plural(ctx, "web.reports.than.days", p.Before.Days)
	}
	return i18n.T(ctx, "web.reports.than.dates", i18n.Str("from", design.Day(ctx, p.Before.From, p.Today)), i18n.Str("to", design.Day(ctx, p.Before.To, p.Today)))
}

// stepName names a day, a month or a year of the time shown.
func stepName(ctx context.Context, step reports.Step, kind reports.StepKind, today time.Time) string {
	name := step.From.Format(yearLayout)
	switch kind {
	case reports.Daily:
		return design.DayAlone(ctx, step.From, today)
	case reports.Monthly:
		name = monthName(step.From, today)
	}
	if step.Running {
		return i18n.T(ctx, "web.reports.step.soFar", i18n.Str("name", name))
	}
	return name
}

// itself ends the id of what belongs to a category and to none of its subcategories.
const itself = "/."

// lineName names a line. What has no value is called by what it lacks.
func lineName(ctx context.Context, line reports.Line, by reports.By) string {
	switch line.Kind {
	case reports.Named:
		if strings.HasSuffix(line.ID, itself) {
			return i18n.T(ctx, "web.reports.line.itself", i18n.Str("name", line.Name))
		}
		return line.Name
	case reports.NoValue:
		if strings.HasPrefix(string(by), reports.FieldPrefix) {
			by = "field"
		}
		return i18n.T(ctx, "web.reports.none."+wayKey(by))
	}
	return i18n.T(ctx, "web.reports.line."+string(line.Kind), i18n.Str("currency", line.Amount.Currency))
}

// wayKey is the word of a way to list in copy keys.
func wayKey(by reports.By) string {
	if by == reports.ByCategory {
		return "category"
	}
	return string(by)
}

// wayOfID says by what a line with this id is listed.
func wayOfID(id string) reports.By {
	kind, _, found := strings.Cut(id[strings.LastIndex(id, "/")+1:], ":") // of a part, what it is itself
	switch by := reports.By(kind); {
	case !found || kind == "in":
		return reports.ByCategory
	default:
		return by
	}
}

func missing(ctx context.Context, total kernel.Total) string {
	if len(total.Missing) == 0 {
		return ""
	}
	return i18n.Plural(ctx, "web.reports.missing", float64(len(total.Missing)), i18n.Str("currencies", currencies(ctx, total.Missing)))
}

// says is a paragraph in a panel or a drawer, drawn again when its words or the language change.
func says(sentences rx.Getter[[]design.Sentence]) h.Node {
	return h.If(rx.Const(true), func(ctx context.Context) h.Node {
		language := design.Tongue(ctx)
		return h.Key(func(t *rx.Track) string {
			list := sentences(t)
			if len(list) == 0 {
				return ""
			}
			var text strings.Builder
			text.WriteString(language(t))
			for _, s := range list {
				text.WriteString(s.Key + strconv.Itoa(s.Count))
				for _, part := range s.Parts {
					text.WriteString(" " + part.Text)
				}
			}
			return text.String()
		}, func(ctx context.Context, text string) h.Node {
			if text == "" {
				return h.Fragment()
			}
			items := []h.Item{ds.Prose}
			for i, s := range sentences(rx.Untracked()) {
				if i > 0 {
					items = append(items, h.T(" "))
				}
				items = append(items, s.Nodes(ctx))
			}
			return h.P(items...)
		})
	})
}

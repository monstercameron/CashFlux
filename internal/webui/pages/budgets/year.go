// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The view of a whole year in the address: ?view=year&year=2026. Without it the page shows a month.
const (
	viewKey  = "view"
	yearView = "year"
)

// The rows of the table that are no budget.
const (
	totalRow    = "row-total"
	expectedRow = "row-expected"
)

const monthLayout = "2006-01"

// yearly reports that the page shows a year. A year has the budgets month by month, so with one amount for
// everything there is none.
func (p *plan) yearly(t *rx.Track) bool {
	return p.rc.Query(t, viewKey) == yearView && !p.oneAmount(t)
}

func (p *plan) years() design.PeriodOpts {
	opts := p.period()
	opts.Years, opts.AsWideAsMonths = true, true
	return opts
}

// yearAsked is which year to load. Only the page that shows one asks for it.
type yearAsked struct {
	on     bool
	year   int
	member string
}

func (p *plan) yearAsked(t *rx.Track) yearAsked {
	return yearAsked{on: p.yearly(t), year: design.PeriodDays(p.rc, p.years())(t).From.Year(), member: p.rc.Query(t, design.MemberKey)}
}

func (p *plan) loadYear(ctx context.Context, want yearAsked) (budgets.Year, error) {
	if !want.on {
		return budgets.Year{}, nil
	}
	return p.area.Year(ctx, want.year, want.member)
}

// views changes between one month and a whole year.
func (p *plan) views(ctx context.Context) h.Node {
	shown := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { shown.Set(p.rc.Query(t, viewKey)) })
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{Size: kit.SizeSm}, Label: kit.Msg("web.budgets.year.view"), Value: shown,
		Options: []kit.Option{{Value: "", Label: kit.Msg("web.budgets.year.month")}, {Value: yearView, Label: kit.Msg("web.budgets.year.year")}},
		OnChange: func(view string) {
			var words []string
			if view == yearView {
				from := p.view(rx.Untracked()).From
				p.lastMonth = from
				words = []string{viewKey, view, "year", strconv.Itoa(from.Year())}
			} else if target, ok := p.monthForYear(p.yearAsked(rx.Untracked()).year); ok {
				words = []string{"month", target.Format(monthLayout)}
			}
			p.rc.Navigate(p.elsewhere(words...), router.WithScroll(false))
		},
	})
}

// monthForYear picks which month to open when returning from Year view to Month view.
// Returning false leaves ?month= omitted (today's month).
func (p *plan) monthForYear(year int) (time.Time, bool) {
	if raw := p.rc.Query(rx.Untracked(), "month"); raw != "" {
		if parsed, err := time.Parse(monthLayout, raw); err == nil && parsed.Year() == year {
			return parsed, true
		}
	}
	if !p.lastMonth.IsZero() && p.lastMonth.Year() == year {
		return p.lastMonth, true
	}
	if year == p.today(rx.Untracked()).Year() {
		return time.Time{}, false
	}
	return time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC), true
}

// yearAnswer says what the year comes to.
func yearAnswer(ctx context.Context, year budgets.Year) *design.Opening {
	if len(year.Budgets) == 0 {
		return nil
	}
	if missing := allUnratedYear(year); len(missing) > 0 {
		return &design.Opening{Subject: "year", Answer: []design.Sentence{
			design.Say("web.budgets.answer.unknown", design.Word("currencies", design.Listed(ctx, missing))),
		}}
	}
	out := &design.Opening{Subject: "year", Answer: []design.Sentence{design.Say("web.budgets.year.answer", design.Word("year", yearName(year)),
		design.Word("planned", design.AmountText(year.Planned)), design.Figure("spent", design.AmountText(year.Spent), design.Plain))}}
	if len(year.LeftOut) > 0 {
		out.Answer = append(out.Answer, design.Say("web.budgets.year.left", design.Word("budgets", design.Listed(ctx, year.LeftOut))))
	}
	if len(year.Missing) > 0 {
		out.Answer = append(out.Answer, design.Say("web.budgets.year.missing", design.Word("currencies", design.Listed(ctx, year.Missing))))
	}
	return out
}

func yearName(year budgets.Year) string { return monthOf(year, 0).Format("2006") }

// allUnratedYear returns the sorted missing currencies when every budget in the year lacks an
// exchange rate, or nil when at least one budget has figures.
func allUnratedYear(year budgets.Year) []string {
	if len(year.Budgets) == 0 {
		return nil
	}
	var codes []string
	for _, line := range year.Budgets {
		if len(line.Missing) == 0 {
			return nil
		}
		codes = append(codes, line.Missing...)
	}
	return design.Together(year.Missing, codes)
}

func monthOf(year budgets.Year, i int) time.Time {
	return time.Date(year.Year, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
}

// year has every budget month by month. On a phone it shows one month at a time.
func (p *plan) year(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[budgets.Year]{
		Data: p.whole, Lines: 12, View: p.matrix, Empty: func(year budgets.Year) bool { return len(year.Budgets) == 0 },
		EmptyView: &widgets.EmptyOpts{HeadingLevel: 2, Title: kit.Msg("web.budgets.empty.title"), Text: kit.Msg("web.budgets.empty.text")},
	})
}

func (p *plan) matrix(ctx context.Context, year rx.Getter[budgets.Year]) h.Node {
	rows := rx.NewEqual([]widgets.MatrixRow(nil), nil)
	rx.WatchSync(ctx, func(t *rx.Track) { rows.Set(yearRows(ctx, year(t))) })
	// The months are drawn once for a year, with a mark on this one, so another month draws them anew.
	return h.Key(func(t *rx.Track) string { return strconv.Itoa(year(t).Year) + p.today(t).Format(monthLayout) }, func(ctx context.Context, _ string) h.Node {
		now, today := year(rx.Untracked()), p.today(rx.Untracked())
		months := make([]widgets.MatrixPeriod, len(now.Months))
		shown := monthOf(now, 0)
		for i := range months {
			month := monthOf(now, i)
			current := month.Year() == today.Year() && month.Month() == today.Month()
			if current {
				shown = month
			}
			months[i] = widgets.MatrixPeriod{ID: month.Format(monthLayout), Label: design.LiveText(ctx, func() string { return design.ShortMonth(month) }), Current: current}
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.FullMatrix(ctx, func(ctx context.Context) h.Node {
					return widgets.MatrixTable(ctx, widgets.MatrixTableOpts{
						Common: kit.Common{ID: "year"}, Label: kit.Msg("web.budgets.year.title", i18n.Str("year", yearName(now))), Rows: rows, Periods: months,
						SortByValue: true, ActivePeriod: rx.New(shown.Format(monthLayout)), OnActivate: p.fromYear,
					})
				})
			},
			func(ctx context.Context) h.Node { return h.P(kit.Msg("web.budgets.year.help").Node(ctx)) },
			func(ctx context.Context) h.Node {
				return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.budgets.year.reports"), Href: "/reports"})
			},
		}})
	})
}

// fromYear opens the budget of a cell as it was in that month, or the month for a cell of all.
func (p *plan) fromYear(row, month string) {
	at := p.elsewhere("month", month)
	if row != totalRow && row != expectedRow {
		at = p.elsewhere("month", month, viewKey, yearView, "year", month[:4], openVerb, row)
	}
	p.rc.Navigate(at, router.WithScroll(false))
}

func yearRows(ctx context.Context, year budgets.Year) []widgets.MatrixRow {
	row := func(id string, name kit.Text, months [12]budgets.Month) widgets.MatrixRow {
		out := widgets.MatrixRow{ID: id, Label: name, Cells: make([]widgets.MatrixCell, len(months))}
		for i, month := range months {
			out.Cells[i] = yearCell(ctx, month, i >= year.Ahead)
		}
		return out
	}
	var out []widgets.MatrixRow
	for _, line := range year.Budgets {
		if len(line.Missing) > 0 {
			out = append(out, widgets.MatrixRow{ID: line.ID, Label: kit.Lit(line.Name)}) // the answer says why it is empty
			continue
		}
		out = append(out, row(line.ID, kit.Lit(line.Name), line.Months))
	}
	if len(allUnratedYear(year)) > 0 {
		return out
	}
	total := row(totalRow, kit.Msg("web.budgets.year.total"), year.Months)
	total.Total = true
	out = append(out, total)
	expected, any := widgets.MatrixRow{ID: expectedRow, Label: kit.Msg("web.budgets.year.expected"), Total: true, Cells: make([]widgets.MatrixCell, len(year.Months))}, false
	for i, month := range year.Months {
		if i >= year.Ahead && !month.Expected.IsZero() {
			expected.Cells[i], any = widgets.MatrixCell{Text: design.Whole(month.Expected), Sort: month.Expected.Amount}, true
		}
	}
	if any {
		out = append(out, expected)
	}
	return out
}

// yearCell is what was spent in a month, and by how much it was over. A month ahead shows its plan.
func yearCell(ctx context.Context, month budgets.Month, ahead bool) widgets.MatrixCell {
	if ahead {
		return widgets.MatrixCell{Text: design.Whole(month.Planned), Sort: month.Planned.Amount}
	}
	cell := widgets.MatrixCell{Text: design.Whole(month.Spent), Sort: month.Spent.Amount}
	if month.Over {
		cell.Tone, cell.Detail = widgets.ToneDanger, i18n.T(ctx, "web.budgets.row.over", i18n.Str("amount", design.Whole(month.By)))
	} else if month.PoolCovered.IsPositive() {
		cell.Detail = i18n.T(ctx, "web.budgets.year.poolCovered", i18n.Str("amount", design.Whole(month.PoolCovered)))
	}
	return cell
}

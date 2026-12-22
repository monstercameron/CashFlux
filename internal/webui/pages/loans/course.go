// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// chart is what is owed until the end, as things stand and with the extra amount.
func chart(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	line := func(pick func(loans.Loan) money.Money) kit.Text {
		return kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.loans.chart.line", i18n.Str("payment", design.AmountText(pick(loan(t)))))
		})
	}
	points := func(pick func(loans.Loan) []loans.DayAmount) rx.Getter[[]design.DayAmount] {
		return func(t *rx.Track) []design.DayAmount {
			var out []design.DayAmount
			for _, p := range pick(loan(t)) {
				out = append(out, design.DayAmount(p))
			}
			return out
		}
	}
	return widgets.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "course"}, Body: func(ctx context.Context) h.Node {
		return design.Trend(ctx, design.TrendOpts{
			Title:     kit.Msg("web.loans.chart"),
			Name:      line(func(l loans.Loan) money.Money { return l.Payment }),
			OtherName: line(func(l loans.Loan) money.Money { return chosen(l).Pays }),
			Past:      points(func(l loans.Loan) []loans.DayAmount { return l.Balances }),
			Other:     points(func(l loans.Loan) []loans.DayAmount { return l.FasterBalances }),
		})
	}})
}

// chosen is the extra amount that is tried, or what happens without one.
func chosen(l loans.Loan) loans.Stop { return stopAt(l, l.Place) }

// years are the payments still to come, by year. The figure at the edge is always interest, so the
// column means the same from top to bottom.
func years(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	// turned are the years that are not as they were at first, when only the first one is open.
	turned := rx.NewEqual(map[string]bool{}, nil)
	title := kit.Fn(func(t *rx.Track) string {
		if l := loan(t); l.Chosen != nil {
			return i18n.T(ctx, "web.loans.years.more", i18n.Str("extra", design.AmountText(l.Chosen.Extra)))
		}
		return i18n.T(ctx, "web.loans.years")
	})
	return design.Rows(ctx, design.RowsOpts{
		Label: title, Title: title,
		Total: func(t *rx.Track) *kernel.Total { return &kernel.Total{Amount: chosen(loan(t)).Interest} },
		Groups: func(t *rx.Track) []design.Group {
			l, turned := loan(t), turned.Get(t)
			groups := make([]design.Group, len(l.Years))
			for i, year := range l.Years {
				id := strconv.Itoa(year.Year)
				groups[i] = yearGroup(ctx, year, id, chosen(l), i == len(l.Years)-1)
				groups[i].Folded = (i == 0) == turned[id]
				if !groups[i].Folded {
					groups[i].Rows = months(ctx, year, i == len(l.Years)-1)
				}
			}
			return groups
		},
		OnFold: func(id string, _ bool) {
			turned.Update(func(old map[string]bool) map[string]bool {
				next := map[string]bool{id: !old[id]}
				for other, was := range old {
					if other != id {
						next[other] = was
					}
				}
				return next
			})
		},
	})
}

func yearGroup(ctx context.Context, year loans.Year, id string, stop loans.Stop, last bool) design.Group {
	note := i18n.T(ctx, "web.loans.years.left", i18n.Str("amount", design.AmountText(year.Left)))
	if last {
		note = i18n.T(ctx, "web.loans.years.done", i18n.Str("month", design.Month(stop.Ends)))
	}
	return design.Group{ID: id, Title: id, Note: note, Total: &kernel.Total{Amount: year.Interest}}
}

func months(ctx context.Context, year loans.Year, last bool) []design.Row {
	rows := make([]design.Row, len(year.Months))
	for i, month := range year.Months {
		left := i18n.T(ctx, "web.loans.month.left", i18n.Str("amount", design.AmountText(month.Left)))
		if last && i == len(rows)-1 {
			left = i18n.T(ctx, "web.loans.month.last")
		}
		rows[i] = design.Row{
			ID: month.Day.Format("2006-01"), Title: month.Day.Format("January"), Total: &kernel.Total{Amount: month.Interest},
			Facts: []design.Fact{{Text: i18n.T(ctx, "web.loans.month.off", i18n.Str("amount", design.AmountText(month.Principal)))}, {Text: left}},
		}
	}
	return rows
}

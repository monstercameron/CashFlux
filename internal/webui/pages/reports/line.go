// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"errors"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// somePayments is how many payments a drawer shows at first, and how many a press adds.
const somePayments = 20

// askedLine is a line of what the address asks for.
type askedLine struct {
	asked
	id       string
	payments int
}

// opened is what is behind the open line. One that is gone has an err instead.
type opened struct {
	id     string
	detail reports.Detail
	err    error
}

func (r *report) askedLine(t *rx.Track) askedLine {
	if id := r.opens(t); isLine(id) {
		return askedLine{r.asked(t), id, r.shown.Get(t)}
	}
	return askedLine{}
}

func (r *report) readLine(ctx context.Context, a askedLine) (opened, error) {
	if a.id == "" {
		return opened{}, nil
	}
	detail, err := r.area.Line(ctx, a.view(), a.id, a.payments)
	if err != nil && !errors.Is(err, kernel.ErrNotFound) {
		return opened{}, err
	}
	return opened{id: a.id, detail: detail, err: err}, nil
}

// sameFilters are the filters of this page that Transactions has as well.
func (a asked) sameFilters() url.Values {
	filters := url.Values{}
	for key, value := range map[string]string{design.MemberKey: a.member, bankKey: a.bank, kindKey: a.kind, accountKey: a.account} {
		if value != "" {
			filters.Set(key, value)
		}
	}
	return filters
}

func (r *report) sameFilters() url.Values {
	return r.asked(rx.Untracked()).sameFilters()
}

func (r *report) lineDrawer(ctx context.Context, page rx.Getter[reports.Page], close func()) h.Node {
	return h.Key(func(t *rx.Track) bool { line, _ := r.line.Get(t); return line.err != nil }, func(ctx context.Context, gone bool) h.Node {
		if gone {
			return design.Gone(ctx, close)
		}
		detail := design.Field(r.line, func(o opened) reports.Detail { return o.detail })
		return r.lineRecord(ctx, page, detail, close)
	})
}

func (r *report) lineRecord(ctx context.Context, page rx.Getter[reports.Page], detail rx.Getter[reports.Detail], close func()) h.Node {
	now := detail(rx.Untracked())
	filters := r.sameFilters()
	var actions []widgets.Action
	hasLineFilter := false
	for key, value := range map[string]string{"category": now.CategoryID, design.MemberKey: now.MemberID, "shop": now.Shop, "tag": design.JoinWord([]string{now.Tag})} {
		if value != "" {
			filters.Set(key, value)
			hasLineFilter = true
		}
	}
	if now.CategoryID == reports.None {
		side := "spending"
		if now.Income {
			side = "income"
		}
		filters.Set("side", side)
	}
	if hasLineFilter {
		actions = append(actions, widgets.Action{ID: "transactions", Label: kit.Msg("web.reports.transactions"), Href: transactionsIn(page(rx.Untracked()).Span, filters)})
	}
	if now.BudgetID != "" {
		actions = append(actions, widgets.Action{ID: "budget", Label: kit.Msg("web.reports.budget"), Href: budgetsPage + openAddress(now.BudgetID)})
	}
	if codes := lineLeftOut(now); len(codes) > 0 && page(rx.Untracked()).CanEdit {
		actions = append(actions, addRate(ctx, codes))
	}
	if n := len(now.PartOf); n > 0 {
		of := now.PartOf[n-1]
		actions = append(actions, widgets.Action{ID: "whole", Label: kit.Msg("web.reports.partOfLine", design.Named("name", lineName(ctx, of, wayOfID(of.ID)))), OnClick: func() { r.open(of.ID) }, Keep: true})
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return lineAnswer(ctx, page(t), detail(t)) }, Actions: actions,
		Sections: []design.Section{
			{
				Title: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.reports.over."+string(page(t).StepKind)) }),
				When:  func(t *rx.Track) bool { return hasHeights(detail(t).Points) },
				Body:  func(ctx context.Context) h.Node { return points(ctx, page, detail) },
			},
			{
				Title: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.reports.parts."+string(detail(t).PartsBy)) }),
				When:  func(t *rx.Track) bool { return len(detail(t).Parts) > 1 },
				Body: func(ctx context.Context) h.Node {
					return shortList(ctx, kit.Msg("web.reports.parts"), fewSources, func(t *rx.Track) []design.Row {
						d := detail(t)
						by := map[reports.PartsBy]reports.By{reports.Shops: reports.ByShop}[d.PartsBy]
						return lineRows(ctx, page(t), reports.List{Lines: d.Parts}, by)
					})
				},
			},
			{
				Title: kit.Msg("web.reports.payments"), When: func(t *rx.Track) bool { return detail(t).Count > 0 },
				Body: func(ctx context.Context) h.Node { return r.payments(ctx, page, detail) },
			},
		},
	})
}

// lineLeftOut returns the currencies without a rate in a line, or in what it is compared with.
func lineLeftOut(d reports.Detail) []string { return design.Together(d.Missing, d.BeforeMissing) }

// hasHeights reports whether there is something to draw. What has no exchange rate has no height.
func hasHeights(points []reports.Point) bool {
	return len(points) > 1 && slices.ContainsFunc(points, func(p reports.Point) bool { return !p.Amount.IsZero() })
}

// lineAnswer is what a line comes to, and then what that leaves out.
func lineAnswer(ctx context.Context, p reports.Page, d reports.Detail) []design.Sentence {
	key := "only"
	switch {
	case d.Count == 0:
		return []design.Sentence{design.Say("web.reports.nothing")}
	case len(d.Missing) > 0 && d.Line.Amount.IsZero():
		return []design.Sentence{design.Say("web.reports.row.noRates", design.Word("currencies", design.Listed(ctx, d.Missing)))}
	case d.Income:
		key = "income"
	case d.Line.Change != nil && d.Line.Change.Way == reports.Fresh && len(d.BeforeMissing) > 0:
		// There was something before, only nobody knows how much.
	case d.Line.Change != nil:
		key = string(d.Line.Change.Way)
	}
	parts := []design.Part{design.Figure("amount", whole(d.Line.Amount), design.Plain), design.Word("when", when(ctx, p)), design.Word("than", than(ctx, p))}
	if d.Line.Change != nil {
		parts = append(parts, design.Figure("change", whole(d.Line.Change.By), design.Plain))
	}
	out := []design.Sentence{design.Say("web.reports.row."+key, parts...)}
	if codes := lineLeftOut(d); len(codes) > 0 {
		out = append(out, design.Say("web.reports.because.missing", design.Word("currencies", design.Listed(ctx, codes))))
	}
	return out
}

func points(ctx context.Context, page rx.Getter[reports.Page], detail rx.Getter[reports.Detail]) h.Node {
	series := barSeries{"out", kit.Msg("web.reports.out"), outSlot}
	if detail(rx.Untracked()).Income {
		series = barSeries{"in", kit.Msg("web.reports.in"), inSlot}
	}
	return bars(ctx, kit.Msg("web.reports.over."+string(page(rx.Untracked()).StepKind)), []barSeries{series}, func(t *rx.Track) []bar {
		p, all := page(t), detail(t).Points
		out := make([]bar, len(all))
		for i, point := range all {
			out[i] = bar{key: point.Step.ID, label: stepName(ctx, point.Step, p.StepKind, p.Today), amounts: []money.Money{point.Amount}}
		}
		return out
	}, nil)
}

// payments are those that belong to the line, the newest first.
func (r *report) payments(ctx context.Context, page rx.Getter[reports.Page], detail rx.Getter[reports.Detail]) h.Node {
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.payments"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			p, all := page(t), detail(t).Payments
			rows := make([]design.Row, len(all))
			for i, payment := range all {
				rows[i] = design.Row{
					ID: payment.TransactionID, Title: payment.Name, Href: transactionsPage + openAddress(payment.TransactionID),
					Detail: pair(ctx, design.DayAlone(ctx, payment.Day, p.Today), payment.Account), Total: &kernel.Total{Amount: payment.Counted}, Note: note(ctx, payment),
				}
			}
			return rows
		}}),
		h.If(func(t *rx.Track) bool { d := detail(t); return d.Count > len(d.Payments) }, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "more-payments", Size: kit.SizeSm}, Variant: kit.Ghost, Label: kit.Msg("web.reports.morePayments"),
				OnClick: func() { r.shown.Set(r.shown.Peek() + somePayments) },
			}))
		}),
	)
}

// note says why less counts than was paid, or nothing at all.
func note(ctx context.Context, p reports.Payment) string {
	less := noteLess(ctx, p)
	if !p.NoRate {
		return less
	}
	without := i18n.T(ctx, "web.reports.notInTotal", i18n.Str("currency", p.Counted.Currency))
	if less == "" {
		return without
	}
	return i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", less), i18n.Str("missing", without))
}

func noteLess(ctx context.Context, p reports.Payment) string {
	switch {
	case p.Whole == nil:
		return ""
	case p.Returned != nil:
		return i18n.T(ctx, "web.reports.returned", i18n.Str("amount", design.AmountText(*p.Returned)), i18n.Str("whole", design.AmountText(*p.Whole)))
	}
	return i18n.T(ctx, "web.reports.partOf", i18n.Str("whole", design.AmountText(*p.Whole)))
}

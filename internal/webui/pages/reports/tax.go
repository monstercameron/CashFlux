// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	categoriesPage  = "/categories"
	investmentsPage = "/investments"

	// openTaxes is the drawer in which a person says what the estimate needs.
	openTaxes = "taxes"

	// taxView is the word of the address for the taxes.
	taxView    = "tax"
	taxAddress = "/reports?" + viewKey + "=" + taxView
)

// taxes is the page as a help for the taxes of a calendar year.
type taxes struct {
	area reports.API
	rc   *router.Context
	data *design.Data[reports.Tax]
	run  *design.Command
}

func taxPage(ctx context.Context, rc *router.Context, area reports.API) h.Node {
	x := &taxes{area: area, rc: rc, run: design.NewCommand(ctx)}
	x.data = design.ReadBy(ctx, func(t *rx.Track) int { return yearOf(rc.Query(t, yearKey)) }, area.Tax)
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.reports.tax"),
			Scope: func(ctx context.Context) h.Node {
				return h.If(x.data.Ready, func(ctx context.Context) h.Node {
					return design.Period(ctx, rc, design.PeriodOpts{Years: true, Today: design.Field(x.data, defaultTaxDay)})
				})
			},
			MoreFn:   x.menu(ctx),
			ViewOnly: func(t *rx.Track) bool { tax, ok := x.data.Get(t); return ok && !tax.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { tax, ok := x.data.Get(t); return taxOpening(ctx, tax, ok) },
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[reports.Tax]{Data: x.data, Lines: 8, View: x.body})
			},
		}),
		x.drawer(ctx),
	)
}

// menu has the tables for whoever does the taxes.
func (x *taxes) menu(ctx context.Context) rx.Getter[[]widgets.MenuEntry] {
	return func(*rx.Track) []widgets.MenuEntry {
		var entries []widgets.MenuEntry
		for _, kind := range []reports.FileKind{reports.DeductionsFile, reports.SalesFile} {
			entries = append(entries, widgets.MenuEntry{ID: string(kind), Label: kit.Msg("web.reports.file." + string(kind)), OnSelect: func() {
				download(ctx, x.run, x.area, reports.View{}, reports.FileRequest{Kind: kind, Year: yearOf(x.rc.PeekQuery(yearKey))})
			}})
		}
		return entries
	}
}

// yearOf is 0, the default tax year, for a word that is none.
func yearOf(word string) int {
	if day, err := time.Parse(yearLayout, word); err == nil {
		return day.Year()
	}
	return 0
}

// defaultTaxDay gives design.Period the year Tax(0) opens on, so the year picker matches the page
// before the last payment day of the prior year has passed.
func defaultTaxDay(tax reports.Tax) time.Time {
	if tax.DefaultYear > 0 {
		return time.Date(tax.DefaultYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	}
	if !tax.Span.From.IsZero() {
		return tax.Span.From
	}
	return tax.Today
}

// shownYear returns the calendar year this Tax answer is about.
func shownYear(tax reports.Tax) int {
	if tax.Draft.Year > 0 {
		return tax.Draft.Year
	}
	if !tax.Span.From.IsZero() {
		return tax.Span.From.Year()
	}
	return tax.Today.Year()
}

func taxOpening(ctx context.Context, tax reports.Tax, loaded bool) *design.Opening {
	if !loaded {
		return nil
	}
	during := design.Word("when", when(ctx, reports.Page{Today: tax.Today, Span: tax.Span}))
	answer := []design.Sentence{design.Say("web.reports.tax.nothing", during)}
	if !tax.Deductible.Amount.IsZero() {
		answer[0] = design.Say("web.reports.tax.says", design.Figure("amount", whole(tax.Deductible.Amount), design.Plain), during)
	}
	var salesMissing, estMissing []string
	if tax.Sales != nil {
		salesMissing = tax.Sales.Missing
	}
	if tax.Estimate != nil {
		estMissing = tax.Estimate.Missing
	}
	if codes := design.Together(tax.Deductible.Missing, salesMissing, estMissing); len(codes) > 0 {
		answer = append(answer, design.Say("web.reports.because.missing", design.Word("currencies", design.Listed(ctx, codes))))
	}
	if e := tax.Estimate; e != nil {
		if e.Due.IsZero() {
			answer = append(answer, design.Say("web.reports.tax.enough"))
		} else {
			answer = append(answer, design.Say("web.reports.tax.send", design.Figure("amount", whole(e.Due), design.Plain), design.Word("day", design.Day(ctx, e.DueDay, tax.Today))))
		}
	}
	return &design.Opening{Answer: append(answer, design.Say("web.reports.tax.whole")), Links: []widgets.Action{{ID: "back", Label: kit.Msg("web.reports.back"), Href: "/reports"}}}
}

func (x *taxes) body(ctx context.Context, tax rx.Getter[reports.Tax]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return deductions(ctx, tax) },
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return tax(t).Sales != nil }, func(ctx context.Context) h.Node { return sales(ctx, tax) })
		},
		func(ctx context.Context) h.Node { return x.estimated(ctx, tax) },
	}})
}

// deductions are the deductible categories by line of the tax form.
func deductions(ctx context.Context, tax rx.Getter[reports.Tax]) h.Node {
	title := kit.Msg("web.reports.tax.deduct")
	return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "deductions"}, Title: title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return len(tax(t).Lines) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Groups: func(t *rx.Track) []design.Group {
				now := tax(t)
				groups := make([]design.Group, len(now.Lines))
				for i, line := range now.Lines {
					groups[i] = design.Group{ID: "line-" + line.Key, Title: taxLine(ctx, line), Total: &kernel.Total{Amount: line.Total, Missing: now.Deductible.Missing}}
					for _, category := range line.Categories {
						groups[i].Rows = append(groups[i].Rows, deductible(ctx, now, line.Key == "", category))
					}
				}
				return groups
			}})
		}, func(ctx context.Context) h.Node {
			return h.Fragment(h.P(ds.Muted, kit.Msg("web.reports.tax.how").Node(ctx)), h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "categories", Size: kit.SizeSm}, Label: kit.Msg("web.reports.tax.categories"), Variant: kit.Outline, Href: categoriesPage,
			})))
		})
	}})
}

func taxLine(ctx context.Context, line reports.TaxLine) string {
	if line.Key == "" {
		return i18n.T(ctx, "web.reports.tax.noLine")
	}
	return i18n.T(ctx, "web.reports.tax.onLine", i18n.Str("code", line.Code), design.Named("name", i18n.T(ctx, "web.reports.form."+line.Key)))
}

func deductible(ctx context.Context, tax reports.Tax, noLine bool, category reports.Line) design.Row {
	row := design.Row{
		ID: category.ID, Title: lineName(ctx, category, reports.ByCategory), Total: &kernel.Total{Amount: category.Amount},
		Href: transactionsIn(tax.Span, url.Values{"category": {category.ID}}),
	}
	if noLine && tax.CanEdit {
		name := lineName(ctx, category, reports.ByCategory)
		row.Actions = []widgets.Action{{ID: "line", Label: kit.Msg("web.reports.tax.line"), Variant: kit.Ghost, Href: categoriesPage + openAddress(category.ID)}}
		row.ActionLabels = []kit.Text{kit.Msg("web.reports.tax.lineOf", design.Named("name", name))}
	}
	return row
}

// sales are the investments that were sold, by how long they were held.
func sales(ctx context.Context, tax rx.Getter[reports.Tax]) h.Node {
	title := kit.Msg("web.reports.tax.sales")
	sold := func(t *rx.Track) reports.Sales {
		if now := tax(t).Sales; now != nil {
			return *now
		}
		return reports.Sales{}
	}
	return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "sales"}, Title: title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Groups: func(t *rx.Track) []design.Group {
				now, today := sold(t), tax(t).Today
				var groups []design.Group
				add := func(id string, all []reports.Sale, gain money.Money) {
					if len(all) == 0 {
						return
					}
					group := design.Group{ID: id, Title: i18n.T(ctx, "web.reports.tax.sales."+id), Total: &kernel.Total{Amount: gain, Missing: now.Missing}}
					for _, sale := range all {
						day := design.DayAlone(ctx, sale.Day, today)
						row := design.Row{ID: sale.ID, Title: sale.Name, Href: investmentsPage + openAddress(sale.ID), Total: &kernel.Total{Amount: sale.Gain}, Signed: true}
						if sale.Undated {
							row.Facts = []design.Fact{{Text: day}, {Text: i18n.T(ctx, "web.reports.tax.undated")}}
						} else {
							row.Detail = day
						}
						if sale.Gain.IsPositive() {
							row.Tone = design.Good
						}
						group.Rows = append(group.Rows, row)
					}
					groups = append(groups, group)
				}
				add("long", now.Long, now.LongGain)
				add("short", now.Short, now.ShortGain)
				unknown := design.Group{ID: "leftOut", Title: i18n.T(ctx, "web.reports.tax.leftOut"), Note: i18n.T(ctx, "web.reports.tax.leftOut.note")}
				within := design.Group{ID: "retirement", Title: i18n.T(ctx, "web.reports.tax.retirement"), Note: i18n.T(ctx, "web.reports.tax.retirement.note")}
				for _, sale := range now.LeftOut {
					row := design.Row{ID: sale.ID, Title: sale.Name, Detail: design.DayAlone(ctx, sale.Day, today), Href: investmentsPage + openAddress(sale.ID)}
					if sale.Why == reports.InRetirement {
						within.Rows = append(within.Rows, row)
						continue
					}
					row.Reading = i18n.T(ctx, "web.reports.tax.leftOut."+string(sale.Why))
					unknown.Rows = append(unknown.Rows, row)
				}
				for _, group := range []design.Group{lossBefore(ctx, now.Before), unknown, within} {
					if len(group.Rows) > 0 {
						groups = append(groups, group)
					}
				}
				return groups
			}}),
			says(func(t *rx.Track) []design.Sentence { return lossSentences(ctx, sold(t)) }),
		)
	}})
}

// lossBefore has what comes over from earlier years, apart as the tax form asks for it. It has no rows without one.
func lossBefore(ctx context.Context, before *reports.LossBefore) design.Group {
	group := design.Group{ID: "before", Title: i18n.T(ctx, "web.reports.tax.before")}
	if before == nil {
		return group
	}
	for _, part := range []struct {
		id   string
		loss money.Money
	}{{"long", before.Long}, {"short", before.Short}} {
		if !part.loss.IsZero() {
			group.Rows = append(group.Rows, design.Row{ID: "before-" + part.id, Title: i18n.T(ctx, "web.reports.tax.sales."+part.id), Total: &kernel.Total{Amount: part.loss.Neg()}, Signed: true})
		}
	}
	return group
}

// lossSentences say what becomes of a loss, and what is not in the sums.
func lossSentences(ctx context.Context, sold reports.Sales) []design.Sentence {
	var out []design.Sentence
	if sold.LossNow != nil {
		out = append(out, design.Say("web.reports.tax.loss", design.Figure("amount", whole(*sold.LossNow), design.Plain)))
	}
	if sold.LossLater != nil && !sold.LossLater.IsZero() {
		out = append(out, design.Say("web.reports.tax.later", design.Figure("amount", whole(*sold.LossLater), design.Plain)))
	}
	if len(sold.Missing) > 0 {
		out = append(out, design.Say("web.reports.because.missing", design.Word("currencies", design.Listed(ctx, sold.Missing))))
	}
	if sold.Before != nil && len(sold.Before.Missing) > 0 {
		out = append(out, design.Say("web.reports.tax.before.missing", design.Word("currencies", design.Listed(ctx, sold.Before.Missing))))
	}
	if sold.Before != nil && sold.Before.Unknown > 0 {
		out = append(out, design.SayCount("web.reports.tax.before.unknown", sold.Before.Unknown))
	}
	if sold.LossesGoOver {
		out = append(out, design.Say("web.reports.tax.known"))
	}
	return out
}

// estimated is how much tax to send during the year, or the question whether one has to.
func (x *taxes) estimated(ctx context.Context, tax rx.Getter[reports.Tax]) h.Node {
	return h.Key(func(t *rx.Track) [2]bool {
		now := tax(t)
		return [2]bool{now.Estimate != nil, now.CanEdit && !now.NoRules}
	}, func(ctx context.Context, is [2]bool) h.Node {
		known, canEdit := is[0], is[1]
		if !known && !canEdit {
			return h.Fragment()
		}
		label, content := "web.reports.tax.start", func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.reports.tax.ask").Node(ctx)) }
		if known {
			label, content = "web.reports.tax.edit", func(ctx context.Context) h.Node { return estimateFacts(ctx, tax) }
		}
		title := kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.reports.tax.estimate", i18n.Int("year", shownYear(tax(t))))
		})
		return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "estimate"}, Title: title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
			parts := []h.Item{
				content(ctx),
				says(func(t *rx.Track) []design.Sentence { return lastPaymentLine(ctx, tax(t)) }),
				says(func(t *rx.Track) []design.Sentence {
					if e := tax(t).Estimate; e != nil && len(e.Missing) > 0 {
						return []design.Sentence{design.Say("web.reports.because.missing", design.Word("currencies", design.Listed(ctx, e.Missing)))}
					}
					return nil
				}),
			}
			if canEdit {
				parts = append(parts, h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "taxes"}, Label: kit.Msg(label), Variant: kit.Outline,
					OnClick: func() { x.rc.SetQuery(design.OpenKey, openTaxes, router.WithScroll(false)) },
				})))
			}
			return h.Fragment(append(parts, h.P(ds.Muted, kit.Msg("web.reports.tax.advice").Node(ctx)))...)
		}})
	})
}

func lastPaymentLine(ctx context.Context, tax reports.Tax) []design.Sentence {
	if len(tax.DueDays) == 0 {
		return nil
	}
	key := "web.reports.tax.lastDue"
	if tax.LastDuePassed {
		key = "web.reports.tax.lastDuePassed"
	}
	last := tax.DueDays[len(tax.DueDays)-1]
	return []design.Sentence{design.Say(key,
		design.Word("year", strconv.Itoa(shownYear(tax))),
		design.Word("day", design.Day(ctx, last, tax.Today)),
	)}
}

func estimateFacts(ctx context.Context, tax rx.Getter[reports.Tax]) h.Node {
	// The amounts are few and change together, so they are drawn again as one.
	return h.Key(func(t *rx.Track) string {
		now, key := tax(t), ""
		if now.Estimate != nil {
			for _, item := range estimateItems(ctx, now) {
				key += item.Term.Resolve(ctx) + item.Value.Resolve(ctx) + " "
			}
		}
		return key
	}, func(ctx context.Context, key string) h.Node {
		if key == "" {
			return h.Fragment()
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: estimateItems(ctx, tax(rx.Untracked()))})
	})
}

func estimateItems(ctx context.Context, tax reports.Tax) []widgets.Description {
	e := tax.Estimate
	line := func(term kit.Text, amount money.Money) widgets.Description {
		return widgets.Description{Term: term, Value: kit.Lit(design.AmountText(amount))}
	}
	items := []widgets.Description{
		line(kit.Msg("web.reports.tax.income"), e.Income), line(kit.Msg("web.reports.tax.minus"), e.Deductions),
		line(yearTaxLabel(tax.Draft.Rate, *e), e.YearTax),
	}
	if e.EnoughPercent > 0 {
		items = append(items, line(kit.Msg("web.reports.tax.enoughTarget", i18n.Str("percent", strconv.Itoa(e.EnoughPercent))), e.Enough))
	}
	if e.Safe != nil {
		items = append(items, line(kit.Msg("web.reports.tax.safe", i18n.Str("percent", strconv.Itoa(e.SafePercent))), *e.Safe))
	}
	dueDay := design.Day(ctx, e.DueDay, tax.Today)
	if e.PartDue() {
		items = append(items, line(kit.Msg("web.reports.tax.dueShare", i18n.Str("day", dueDay), i18n.Int("payment", e.Payment)), e.DueShare))
	}
	return append(items, line(kit.Msg("web.reports.tax.sent"), e.Sent), line(kit.Msg("web.reports.tax.due", i18n.Str("day", dueDay)), e.Due))
}

func yearTaxLabel(rate *int, e reports.Estimate) kit.Text {
	passed, days := i18n.Int("passed", e.DaysPassed), i18n.Int("days", e.DaysInYear)
	switch {
	case rate != nil && e.Scaled():
		return kit.Msg("web.reports.tax.yearAtScaled", i18n.Str("rate", design.Percent(*rate)), passed, days)
	case rate != nil:
		return kit.Msg("web.reports.tax.yearAt", i18n.Str("rate", design.Percent(*rate)))
	case e.Scaled():
		return kit.Msg("web.reports.tax.yearScaled", passed, days)
	default:
		return kit.Msg("web.reports.tax.year")
	}
}

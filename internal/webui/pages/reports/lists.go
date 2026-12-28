// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	bySize = "size"

	// fewLines and fewSources are how many rows a list shows before a press shows the rest.
	fewLines   = 8
	fewSources = 5
)

// folding is a list that is closed to its heading on a phone, where the picture above it says the
// largest part already. It is open when there is no picture, or when somebody asked for another list.
func (r *report) folding(ctx context.Context, page rx.Getter[reports.Page], panel widgets.PanelOpts) h.Node {
	return h.Key(r.phone, func(ctx context.Context, phone bool) h.Node {
		o := panel
		if o.Collapsible = phone; phone {
			o.Open = rx.New(page(rx.Untracked()).Flow == nil || r.rc.PeekQuery(byKey) != "" || r.rc.PeekQuery(sortKey) != "")
		}
		return design.Panel(ctx, o)
	})
}

// went lists where the money went, by what the person asks for.
func (r *report) went(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	by := func(t *rx.Track) reports.By { return byIn(t, r, page(t).Ways) }
	return r.folding(ctx, page, widgets.PanelOpts{
		Common: kit.Common{ID: "went"}, Title: kit.Msg("web.reports.went"), HeadingLevel: 2,
		Subtitle: kit.Fn(func(t *rx.Track) string { return inAll(ctx, page(t).Went.Total) }),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node { return r.chooseWay(ctx, page) },
					func(ctx context.Context) h.Node { return r.chooseOrder(ctx, page, by) },
				}}),
				// Another way to list starts a list of its own, so that it is short again.
				h.IfElse(r.reasonsReady, func(ctx context.Context) h.Node {
					return h.Key(func(t *rx.Track) reports.By { return r.listedBy(t, page(t).Ways) }, func(ctx context.Context, by reports.By) h.Node {
						return shortList(ctx, kit.Msg("web.reports.went"), fewLines, func(t *rx.Track) []design.Row { return lineRows(ctx, page(t), page(t).Went, by) })
					})
				}, func(ctx context.Context) h.Node {
					return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
				}))
		},
	})
}

func (r *report) chooseWay(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(string(byIn(t, r, page(t).Ways))) })
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: byKey, Size: kit.SizeSm, AriaLabel: kit.Msg("web.reports.by")}, Value: chosen,
		OnChange: func(by string) { design.SetWord(r.rc, byKey, by) },
		OptionsFn: func(t *rx.Track) []kit.Option {
			var options []kit.Option
			for _, way := range page(t).Ways {
				option := kit.Option{Value: string(way.By), Label: kit.Lit(way.Name)}
				if way.Name == "" {
					option.Label = kit.Msg("web.reports.by." + wayKey(way.By))
				}
				options = append(options, option)
			}
			return options
		},
	})
}

// chooseOrder is there while there is a change to go by.
func (r *report) chooseOrder(ctx context.Context, page rx.Getter[reports.Page], by rx.Getter[reports.By]) h.Node {
	return h.If(func(t *rx.Track) bool { return page(t).Before != nil && by(t) != reports.ByPayment }, func(ctx context.Context) h.Node {
		shown := func(t *rx.Track) string {
			if r.rc.Query(t, sortKey) == mostChanged {
				return mostChanged
			}
			return bySize
		}
		return switcher(ctx, sortKey, kit.Msg("web.reports.sort"), shown, r.rc, []kit.Option{
			{Value: bySize, Label: kit.Msg("web.reports.sort.size")}, {Value: mostChanged, Label: kit.Msg("web.reports.sort.change")},
		})
	})
}

func (r *report) came(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return r.folding(ctx, page, widgets.PanelOpts{
		Common: kit.Common{ID: "came"}, Title: kit.Msg("web.reports.came"), HeadingLevel: 2,
		Subtitle: kit.Fn(func(t *rx.Track) string { return inAll(ctx, page(t).Came.Total) }),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.If(func(t *rx.Track) bool { return len(page(t).Came.Lines) == 0 }, func(ctx context.Context) h.Node {
					return says(rx.Const([]design.Sentence{design.Say("web.reports.because.noIncome")}))
				}),
				shortList(ctx, kit.Msg("web.reports.came"), fewSources, func(t *rx.Track) []design.Row { return lineRows(ctx, page(t), page(t).Came, reports.ByCategory) }))
		},
	})
}

// inAll is the sum of a list, with what it leaves out.
func inAll(ctx context.Context, total kernel.Total) string {
	text := i18n.T(ctx, "web.reports.inAll", i18n.Str("amount", design.AmountText(total.Amount)))
	if without := missing(ctx, total); without != "" {
		return i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", text), i18n.Str("missing", without))
	}
	return text
}

// lineKey tells the lines of a list apart. Some have no id: there is nothing behind them to open.
func lineKey(line reports.Line) string {
	return cmp.Or(line.TransactionID, line.ID, string(line.Kind)+line.Amount.Currency)
}

func lineRows(ctx context.Context, p reports.Page, list reports.List, by reports.By) []design.Row {
	rows := make([]design.Row, len(list.Lines))
	for i, line := range list.Lines {
		rows[i] = design.Row{ID: lineKey(line), Title: lineName(ctx, line, by), Total: &kernel.Total{Amount: line.Amount}}
		switch {
		case line.TransactionID != "":
			rows[i].Href = transactionsPage + openAddress(line.TransactionID)
			rows[i].Detail = pair(ctx, design.DayAlone(ctx, line.Day, p.Today), line.Account)
		case line.ID != "":
			rows[i].Href = openAddress(line.ID)
		}
		if line.Percent != nil {
			rows[i].Meter = &design.Meter{Percent: *line.Percent}
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: percent(ctx, line)})
		}
		if text := changeText(ctx, line); text != "" {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: text})
		}
	}
	return rows
}

// shortList shows the first rows of a list and a button for the rest.
func shortList(ctx context.Context, label kit.Text, few int, rows rx.Getter[[]design.Row]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: label, Plain: true, Limit: few, Rows: rows})
}

// findings are those that say something: an event does when it says what it cost.
func findings(p reports.Page) []reports.Finding {
	return slices.DeleteFunc(slices.Clone(p.Findings), func(f reports.Finding) bool { return f.Kind == reports.Event && f.Amount == nil })
}

// worthKnowing is what one would not see in the figures at once.
func worthKnowing(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "findings"}, Title: kit.Msg("web.reports.know"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.know"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				p := page(t)
				var rows []design.Row
				for _, finding := range findings(p) {
					rows = append(rows, findingRow(ctx, p, finding))
				}
				return rows
			}})
		},
	})
}

func findingRow(ctx context.Context, p reports.Page, f reports.Finding) design.Row {
	key := "web.reports.know." + string(f.Kind)
	row := design.Row{ID: string(f.Kind) + f.EventID}
	if f.Amount != nil {
		row.Total = &kernel.Total{Amount: *f.Amount, Missing: f.Missing}
	}
	switch f.Kind {
	case reports.FreeDays:
		row.Title, row.Href = design.Plural(ctx, key, f.Count), openAddress(openDays)
	case reports.BillShare:
		row.Title, row.Href = i18n.T(ctx, key, i18n.Int("percent", f.Percent)), "?"+byKey+"="+string(reports.ByClass)
	case reports.Dearest:
		row.Title, row.Href = i18n.T(ctx, key+"."+string(p.StepKind)), openAddress(f.Step.ID)
		row.Detail = stepName(ctx, f.Step, p.StepKind, p.Today)
	case reports.Biggest:
		row.Title, row.Href = i18n.T(ctx, key), transactionsPage+openAddress(f.TransactionID)
		row.Detail = pair(ctx, f.Name, design.DayAlone(ctx, f.Day, p.Today))
	case reports.Event:
		row.Title, row.Detail, row.Href = f.Name, design.DayAlone(ctx, f.Day, p.Today), eventsPage+openAddress(f.EventID)
	case reports.Fees:
		row.Title, row.Href = i18n.T(ctx, key), openAddress(reports.FeesID)
	case reports.Deductible:
		row.Title, row.Href = i18n.T(ctx, key, i18n.Int("year", f.Year)), taxAddress+"&"+yearKey+"="+strconv.Itoa(f.Year)
		if f.Household {
			row.Detail = i18n.T(ctx, "web.reports.tax.whole")
		}
	}
	return row
}

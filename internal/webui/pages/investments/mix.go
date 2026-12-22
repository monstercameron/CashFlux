// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// chosenSplit is the division the address asks for, or the first one.
func (p *page) chosenSplit(t *rx.Track, s sheet) investments.Split {
	for _, split := range s.Mix.By {
		if p.is(splitKey, string(split.Kind))(t) {
			return split
		}
	}
	if len(s.Mix.By) == 0 {
		return investments.Split{}
	}
	return s.Mix.By[0]
}

// mix says what the money is invested in, and how far that is from the targets.
func (p *page) mix(ctx context.Context, data rx.Getter[sheet], canEdit bool) h.Node {
	split := func(t *rx.Track) investments.Split { return p.chosenSplit(t, data(t)) }
	aims := func(t *rx.Track) bool { return data(t).Mix.HasTargets && split(t).Kind == investments.SplitClass }
	title := kit.Msg("web.investments.mix")
	var actions []widgets.Action
	if canEdit {
		actions = []widgets.Action{{ID: "aims", Href: openAddress(targetsWord), Variant: kit.Ghost, Label: kit.Fn(func(t *rx.Track) string {
			if data(t).Mix.HasTargets {
				return i18n.T(ctx, "web.investments.targets")
			}
			return i18n.T(ctx, "web.investments.mix.ask")
		})}}
	}
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "mix"}, Title: title, HeadingLevel: 2, HeaderActions: actions,
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.Key(func(t *rx.Track) string { return splitsOf(data(t).Mix) }, func(ctx context.Context, _ string) h.Node {
					by := data(rx.Untracked()).Mix.By
					if len(by) < 2 {
						return h.Fragment()
					}
					ways := make([]way, len(by))
					for i, s := range by {
						ways[i].label = kit.Msg("web.investments.mix." + string(s.Kind))
						if i > 0 {
							ways[i].word = string(s.Kind)
						}
					}
					return p.segmented(ctx, splitKey, "web.investments.mix.by", ways...)
				}),
				h.Key(aims, func(ctx context.Context, aims bool) h.Node {
					o := charts.ShareBarOpts{
						Common: kit.Common{AriaLabel: title}, Shares: func(t *rx.Track) []charts.Share { return parts(ctx, split(t)) },
					}
					if !aims {
						return charts.ShareBar(ctx, o)
					}
					o.Legend = charts.LegendNone // the rows say it
					return h.Fragment(charts.ShareBar(ctx, o), design.Rows(ctx, design.RowsOpts{
						Label: title, Plain: true, Rows: func(t *rx.Track) []design.Row { return partRows(ctx, split(t), wants(data(t).Mix)) },
					}))
				}),
			)
		},
	})
}

// splitsOf tells one set of divisions from another.
func splitsOf(m investments.Mix) string {
	out := ""
	for _, split := range m.By {
		out += string(split.Kind) + " "
	}
	return out
}

func partName(ctx context.Context, kind investments.SplitKind, part investments.Part) string {
	switch {
	case part.Kind == investments.Uninvested:
		return i18n.T(ctx, "web.investments.cash")
	case part.Kind == investments.Unnamed:
		return i18n.T(ctx, "web.investments.mix.none")
	case kind == investments.SplitClass:
		return i18n.T(ctx, classKey(investments.Class(part.ID)))
	}
	return part.ID
}

func classKey(class investments.Class) string {
	if class == investments.Unsorted {
		return "web.investments.mix.none"
	}
	return "web.investments.kind." + string(class)
}

// partID tells a part nobody has named from one that has the same word.
func partID(part investments.Part) string { return string(part.Kind) + ":" + part.ID }

func parts(ctx context.Context, split investments.Split) []charts.Share {
	out := make([]charts.Share, len(split.Parts))
	for i, part := range split.Parts {
		out[i] = charts.Share{ID: partID(part), Label: kit.Lit(partName(ctx, split.Kind, part)), Value: float64(part.Percent), Text: kit.Lit(whole(part.Value.Amount))}
	}
	return out
}

// hundredths is how many units of a target are one percent, for the place of its mark on the bar.
const hundredths = 100

// wants are the targets in hundredths of a percent, for the split by class.
func wants(m investments.Mix) map[string]int {
	out := map[string]int{}
	for _, target := range m.Targets {
		if target.Percent != nil {
			out[string(target.Class)] = *target.Percent
		}
	}
	return out
}

func partRows(ctx context.Context, split investments.Split, wanted map[string]int) []design.Row {
	rows := make([]design.Row, len(split.Parts))
	for i, part := range split.Parts {
		share := i18n.T(ctx, "web.investments.mix.share", i18n.Str("percent", percent(part.Percent)))
		value := part.Value
		rows[i] = design.Row{
			ID: partID(part), Title: partName(ctx, split.Kind, part), Total: &value,
			Facts: []design.Fact{{Text: share}}, Meter: &design.Meter{Percent: int(part.Percent)},
		}
		if want, ok := wanted[part.ID]; ok && part.Kind == investments.Named {
			said := i18n.T(ctx, "web.investments.mix.want", i18n.Str("percent", design.Percent(want)))
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: said})
			rows[i].Meter.Marker, rows[i].Meter.MarkerText = want/hundredths, said
		}
		if part.Off != nil && part.Move != nil {
			rows[i].Note = off(ctx, *part.Off, whole(*part.Move))
		}
	}
	return rows
}

// off says how far a part is from its target. CashFlux trades nothing, so it only names the amount.
func off(ctx context.Context, points int64, amount string) string {
	key := "web.investments.mix.over"
	switch {
	case points == 0:
		return i18n.T(ctx, "web.investments.mix.on")
	case points < 0:
		key, points = "web.investments.mix.under", -points
	}
	return i18n.Plural(ctx, key, float64(points), i18n.Str("points", percent(points)), i18n.Str("amount", amount))
}

// fees says what the funds take each year without sending a bill.
func (p *page) fees(ctx context.Context, data rx.Getter[sheet]) h.Node {
	fees := func(t *rx.Track) investments.Fees { return data(t).Fees }
	title := kit.Msg("web.investments.fees")
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "fees"}, Title: title, HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				says(ctx, func(t *rx.Track) []design.Sentence { return costs(fees(t)) }),
				h.If(func(t *rx.Track) bool { return len(fees(t).Rows) > 0 }, func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
						rows := make([]design.Row, len(fees(t).Rows))
						for i, fee := range fees(t).Rows {
							rows[i] = design.Row{
								ID: fee.HoldingID, Title: fee.Name, Href: openAddress(fee.HoldingID), Total: total(fee.Yearly),
								Detail: i18n.T(ctx, "web.investments.fees.rate", i18n.Str("percent", decimal(fee.Percent, 0))),
							}
						}
						return rows
					}})
				}),
				h.Key(func(t *rx.Track) feeless { return noFees(data(t).Page) }, func(ctx context.Context, first feeless) h.Node {
					if first.id == "" {
						return h.Fragment()
					}
					return kit.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "enter-fee", Size: kit.SizeSm}, Label: kit.Msg("web.investments.fees.enter", i18n.Str("name", first.name)), Variant: kit.Secondary,
						OnClick: func() { p.open(panel{verb: editKey, id: first.id}) },
					})
				}),
				note(func(t *rx.Track) string {
					if n := fees(t).Unknown; n > 0 && len(fees(t).Rows) > 0 {
						return plural(ctx, "web.investments.fees.missing", n)
					}
					return ""
				}),
			)
		},
	})
}

// feeless is the holding to begin with while no fee is known: the first of the largest account.
type feeless struct{ id, name string }

func noFees(p investments.Page) feeless {
	if !p.CanEdit || len(p.Fees.Rows) > 0 || len(p.Accounts) == 0 || len(p.Accounts[0].Rows) == 0 {
		return feeless{}
	}
	first := p.Accounts[0].Rows[0]
	return feeless{first.ID, first.Name}
}

func costs(fees investments.Fees) []design.Sentence {
	switch {
	case len(fees.Rows) == 0:
		return []design.Sentence{design.Say("web.investments.fees.none")}
	case len(fees.Yearly.Missing) > 0:
		return []design.Sentence{design.Say("web.investments.fees.says", figure("amount", whole(fees.Yearly.Amount))), design.Say("web.investments.answer.partial", currencies(fees.Yearly.Missing))}
	}
	return []design.Sentence{design.Say("web.investments.fees.says", figure("amount", whole(fees.Yearly.Amount)))}
}

// sold lists the sales by year. Few people need them, so they start closed.
func (p *page) sold(ctx context.Context, data rx.Getter[sheet]) h.Node {
	title := kit.Msg("web.investments.sold")
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "sold"}, Title: title, HeadingLevel: 2, Collapsible: true, Open: rx.New(false),
		HeaderActions: []widgets.Action{{ID: "reports", Label: kit.Msg("web.investments.sold.reports"), Href: taxReport, Variant: kit.Ghost}},
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Limit: atFirst, Groups: func(t *rx.Track) []design.Group {
				s := data(t)
				out := make([]design.Group, len(s.Sales))
				for i, year := range s.Sales {
					out[i] = design.Group{ID: strconv.Itoa(year.Year), Title: strconv.Itoa(year.Year), Rows: soldRows(ctx, s.Today, year.Rows)}
					if len(year.Rows) > year.Unknown {
						gain := year.Gain
						out[i].Total = &gain
					}
					if year.Unknown > 0 {
						out[i].Note = plural(ctx, "web.investments.sold.unknown", year.Unknown)
					}
				}
				return out
			}})
		},
	})
}

func soldRows(ctx context.Context, today time.Time, sales []investments.Sold) []design.Row {
	rows := make([]design.Row, len(sales))
	for i, sale := range sales {
		rows[i] = design.Row{
			ID: sale.ID, Title: sale.Name, Href: openAddress(sale.ID), Signed: true,
			Facts: []design.Fact{{Text: many(ctx, "web.investments.sale.count", sale.Shares, investments.NoUnit)}, {Text: design.Day(ctx, sale.Day, today)}},
		}
		if sale.Unclear {
			rows[i].Note, rows[i].NoteTone = i18n.T(ctx, "web.investments.unclear.row"), design.Watch
			continue
		}
		if sale.Gain == nil {
			rows[i].Note = i18n.T(ctx, "web.investments.gain.noCost")
			continue
		}
		rows[i].Total = &kernel.Total{Amount: *sale.Gain}
		if sale.Gain.IsPositive() {
			rows[i].Tone = design.Good
		}
	}
	return rows
}

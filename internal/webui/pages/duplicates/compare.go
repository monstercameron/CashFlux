// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// line is one detail of the ticked entries, side by side.
type line struct {
	id, label string
	cells     []cell
	// question is set where one has to say which value is right.
	question *duplicates.Question
}

// cell is what one entry says. A lit one is not what the others say.
type cell struct {
	text, href string
	lit        bool
}

// linesOf lays the ticked entries side by side: what they share, what differs, and what only some
// of them know.
func linesOf(ctx context.Context, g duplicates.Comparison) []line {
	var entries []duplicates.Copy
	for _, c := range g.Copies {
		if slices.Contains(g.Ticked, c.TransactionID) {
			entries = append(entries, c)
		}
	}
	each := func(id string, says func(duplicates.Copy) string) line {
		out := line{id: id, label: i18n.T(ctx, "web.duplicates.line."+id)}
		for _, c := range entries {
			out.cells = append(out.cells, cell{text: says(c)})
		}
		differs := slices.ContainsFunc(out.cells, func(c cell) bool { return c.text != out.cells[0].text })
		for i := range out.cells {
			out.cells[i].lit = differs && out.cells[i].text != ""
		}
		return out
	}
	lines := []line{
		each("source", func(c duplicates.Copy) string { return source(ctx, c) }),
		each("amount", func(duplicates.Copy) string { return design.AmountText(g.Amount) }),
		each("account", func(duplicates.Copy) string { return accountOf(ctx, g.Group) }),
	}
	if !slices.ContainsFunc(g.Questions, func(q duplicates.Question) bool { return q.Field == duplicates.FieldDay }) {
		lines = append(lines, each("day", func(c duplicates.Copy) string { return design.Day(ctx, c.Day, g.Today) }))
	}
	if g.To == "" && slices.ContainsFunc(entries, func(c duplicates.Copy) bool { return c.Transfer }) {
		lines = append(lines, each("transfer", func(c duplicates.Copy) string { return yesNo(ctx, c.Transfer) }))
	}
	if slices.ContainsFunc(entries, func(c duplicates.Copy) bool { return !c.Statement.IsZero() }) {
		lines = append(lines, each("statement", func(c duplicates.Copy) string { return dayOrNone(ctx, c.Statement, g.Today) }))
	}
	for i, q := range g.Questions {
		out := line{id: "field-" + string(q.Field), label: fieldName(ctx, q.Field, q.Label), question: &g.Questions[i]}
		for _, c := range entries {
			at := slices.IndexFunc(q.Options, func(o duplicates.Option) bool { return slices.Contains(o.TransactionIDs, c.TransactionID) })
			if at < 0 {
				out.cells = append(out.cells, cell{})
				continue
			}
			out.cells = append(out.cells, cell{text: valueText(ctx, q.Options[at].Value, g.Today), lit: true})
		}
		lines = append(lines, out)
	}
	for i, k := range g.Carried {
		out := line{id: "carried-" + strconv.Itoa(i), label: carriedName(ctx, k)}
		for _, c := range entries {
			switch {
			case slices.Contains(k.TransactionIDs, c.TransactionID):
				out.cells = append(out.cells, cell{text: carriedText(ctx, k, g.Today), lit: true})
			case k.Kind == duplicates.CarriedCleared, k.Kind == duplicates.CarriedOrder:
				out.cells = append(out.cells, cell{text: yesNo(ctx, false)})
			default:
				out.cells = append(out.cells, cell{})
			}
		}
		lines = append(lines, out)
	}
	open := each("open", func(duplicates.Copy) string { return "" })
	for i, c := range entries {
		open.cells[i] = cell{text: i18n.T(ctx, "web.duplicates.line.open.do"), href: "/transactions?open=" + url.QueryEscape(c.TransactionID)}
	}
	return append(lines, open)
}

func dayOrNone(ctx context.Context, day, today time.Time) string {
	if day.IsZero() {
		return ""
	}
	return design.Day(ctx, day, today)
}

// sideBySide is the comparison. What is the same is quiet, what differs is lit, and where only one
// value can stay, pressing one says which.
func sideBySide(now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	shape := func(t *rx.Track) string {
		g := now(t)
		out := fmt.Sprint(g.CanEdit, g.Ticked)
		for _, c := range g.Copies {
			out += fmt.Sprint(c.Entry, c.Day, c.File, c.Cleared, c.Statement)
		}
		for _, q := range g.Questions {
			out += fmt.Sprint(q)
		}
		return out + fmt.Sprint(g.Carried)
	}
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		g := now(rx.Untracked())
		if len(g.Ticked) < 2 {
			return h.Fragment()
		}
		lines := linesOf(ctx, g)
		columns := []widgets.Column[line]{{
			ID: "detail", Title: kit.Msg("web.duplicates.detail"), RowHeader: true, Look: widgets.LookSoft, Value: func(l line) string { return l.label },
		}}
		for i, id := range g.Ticked {
			number := 1 + slices.IndexFunc(g.Copies, func(c duplicates.Copy) bool { return c.TransactionID == id })
			columns = append(columns, widgets.Column[line]{
				ID: "entry-" + strconv.Itoa(number), Title: kit.Msg("web.duplicates.entry", i18n.Int("number", number)),
				Value: func(l line) string { return l.cells[i].text },
				Cell:  func(ctx context.Context, l line) h.Node { return drawCell(ctx, g, l, i, number, c) },
			})
		}
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return widgets.Table(ctx, widgets.TableOpts[line]{
				Common: kit.Common{AriaLabel: kit.Msg("web.duplicates.compare")}, Columns: columns, Rows: rx.NewEqual(lines, nil),
				Key: func(l line) string { return l.id }, Ruled: true, Dense: true,
			})
		}}
		if len(g.Questions) > 0 && g.CanEdit {
			items = append(items, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.duplicates.differ").Node(ctx)) })
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
	})
}

func drawCell(ctx context.Context, g duplicates.Comparison, l line, at, number int, c *choice) h.Node {
	says := l.cells[at]
	switch {
	case says.text == "":
		return h.Span(ds.Muted, kit.Msg("web.duplicates.none").Node(ctx))
	case says.href != "":
		return kit.Link(ctx, kit.LinkOpts{
			Common: kit.Common{ID: l.id + "-" + strconv.Itoa(number), AriaLabel: kit.Msg("web.duplicates.line.open.entry", i18n.Int("number", number))},
			Label:  kit.Lit(says.text), Href: says.href,
		})
	case l.question != nil && g.CanEdit:
		q := *l.question
		option := optionOf(q, g.Ticked[at])
		return kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: l.id + "-" + strconv.Itoa(number), Size: kit.SizeSm, AriaLabel: kit.Msg("web.duplicates.differ.pick",
				i18n.Str("field", l.label), i18n.Str("value", says.text), i18n.Int("number", number))},
			Label: kit.Lit(says.text), Variant: kit.Outline, Align: kit.ButtonAlignStart,
			Pressed: func(t *rx.Track) bool { return c.rightFor(t, q) == option }, OnClick: func() { c.choose(q.Field, q.Options[option].TransactionIDs[0]) },
		})
	case says.lit:
		return widgets.Badge(ctx, widgets.BadgeOpts{Common: kit.Common{Size: kit.SizeLg}, Label: kit.Lit(says.text), Tone: widgets.ToneInfo, Square: true})
	}
	return h.Span(ds.Muted, h.T(says.text))
}

// tickList asks which of three or more entries are the same payment.
func (d *deck) tickList(ctx context.Context, now rx.Getter[duplicates.Comparison]) h.Node {
	asks := func(t *rx.Track) bool { g := now(t); return g.CanEdit && len(g.Copies) > 2 }
	return h.If(asks, func(ctx context.Context) h.Node {
		title := kit.Msg("web.duplicates.entries.which")
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: title, Title: title, Rows: func(t *rx.Track) []design.Row {
			g := now(t)
			rows := make([]design.Row, len(g.Copies))
			for i, entry := range g.Copies {
				number := i18n.Int("number", i+1)
				rows[i] = design.Row{
					ID: entry.TransactionID, Title: i18n.T(ctx, "web.duplicates.entry", number),
					Facts: []design.Fact{{Text: source(ctx, entry)}, {Text: design.Day(ctx, entry.Day, g.Today)}},
					Tick: &design.Tick{
						Done: slices.Contains(g.Ticked, entry.TransactionID), Label: i18n.T(ctx, "web.duplicates.entry.tick", number),
						Set: func(on bool) { d.tick(g.Ticked, entry.TransactionID, on) },
					},
				}
			}
			return rows
		}})
	})
}

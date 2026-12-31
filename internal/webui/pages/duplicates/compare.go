// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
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

// inLines are the kinds of things that the details of the kernel show by themselves, by their field.
// CarriedValue names its field, and a match with a statement has a line of its own.
var inLines = map[duplicates.CarriedKind]duplicates.Field{
	duplicates.CarriedNote: duplicates.FieldNote, duplicates.CarriedTag: duplicates.FieldTags, duplicates.CarriedReceipts: duplicates.FieldReceipts,
	duplicates.CarriedBill: duplicates.FieldBill, duplicates.CarriedDebt: duplicates.FieldBill,
}

func fieldOf(k duplicates.Carried) duplicates.Field {
	if k.Kind == duplicates.CarriedValue {
		return k.Field
	}
	return inLines[k.Kind]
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
	if g.To == "" && slices.ContainsFunc(entries, func(c duplicates.Copy) bool { return c.Transfer }) {
		lines = append(lines, each("transfer", func(c duplicates.Copy) string { return yesNo(ctx, c.Transfer) }))
	}
	if slices.ContainsFunc(entries, func(c duplicates.Copy) bool { return !c.Statement.IsZero() }) {
		lines = append(lines, each("statement", func(c duplicates.Copy) string { return dayOrNone(ctx, c.Statement, g.Today) }))
	}
	for _, l := range g.Lines {
		if out := detail(ctx, g, l); slices.ContainsFunc(out.cells, func(c cell) bool { return c.text != "" }) {
			lines = append(lines, out)
		}
	}
	link := func(id string, k duplicates.Carried, lit bool) {
		out := line{id: id, label: i18n.T(ctx, "web.duplicates.line."+string(k.Kind))}
		for _, c := range entries {
			switch {
			case slices.Contains(k.TransactionIDs, c.TransactionID):
				out.cells = append(out.cells, cell{text: carriedText(ctx, k, g.Today), lit: lit})
			case k.Kind == duplicates.CarriedCleared, k.Kind == duplicates.CarriedOrder:
				out.cells = append(out.cells, cell{text: yesNo(ctx, false)})
			default:
				out.cells = append(out.cells, cell{})
			}
		}
		lines = append(lines, out)
	}
	for i, list := range [][]duplicates.Carried{g.Carried, g.Shared} {
		for j, k := range list {
			if fieldOf(k) == "" && k.Kind != duplicates.CarriedStatement {
				link(fmt.Sprint("link-", i, "-", j), k, i == 0)
			}
		}
	}
	open := each("open", func(duplicates.Copy) string { return "" })
	for i, c := range entries {
		open.cells[i] = cell{text: i18n.T(ctx, "web.duplicates.line.open.do"), href: "/transactions?open=" + url.QueryEscape(c.TransactionID)}
	}
	return append(lines, open)
}

// detail is one detail as the kernel read it from every entry. What it says about all of them may not
// hold for the ticked ones, so a cell is lit when its value is asked about or is taken over.
func detail(ctx context.Context, g duplicates.Comparison, l duplicates.Line) line {
	out := line{id: "field-" + string(l.Field), label: fieldName(ctx, l.Field, l.Label)}
	if at := slices.IndexFunc(g.Questions, func(q duplicates.Question) bool { return q.Field == l.Field }); at >= 0 {
		out.question = &g.Questions[at]
	}
	for i, c := range g.Copies {
		if !slices.Contains(g.Ticked, c.TransactionID) {
			continue
		}
		taken := slices.ContainsFunc(g.Carried, func(k duplicates.Carried) bool {
			return fieldOf(k) == l.Field && slices.Contains(k.TransactionIDs, c.TransactionID)
		})
		says := cell{text: valueText(ctx, l.Field, l.Values[i], g.Today)}
		says.lit = says.text != "" && l.Match != duplicates.MatchSame && (out.question != nil || taken)
		out.cells = append(out.cells, says)
	}
	return out
}

func dayOrNone(ctx context.Context, day, today time.Time) string {
	if day.IsZero() {
		return ""
	}
	return design.DayAlone(ctx, day, today)
}

// sideBySide is the comparison. What is the same is quiet, what differs is lit, and where only one
// value can stay, pressing one says which. A phone has no room for a column of names, so each name
// stands above its values there.
func (d *deck) sideBySide(ctx context.Context, now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	language := design.Tongue(ctx)
	shape := func(t *rx.Track) string {
		return language(t) + "\x00" + comparisonKey(d.phone(t), now(t))
	}
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		g := now(rx.Untracked())
		if len(g.Ticked) < 2 {
			return h.Fragment()
		}
		lines, named := linesOf(ctx, g), d.phone(rx.Untracked())
		var columns []widgets.Column[line]
		if !named {
			columns = append(columns, widgets.Column[line]{
				ID: "detail", Title: kit.Msg("web.duplicates.detail"), RowHeader: true, Look: widgets.LookSoft, Value: func(l line) string { return l.label },
			})
		}
		for i, id := range g.Ticked {
			number := 1 + slices.IndexFunc(g.Copies, func(c duplicates.Copy) bool { return c.TransactionID == id })
			columns = append(columns, widgets.Column[line]{
				ID: "entry-" + strconv.Itoa(number), Title: kit.Msg("web.duplicates.entry", i18n.Int("number", number)),
				Value: func(l line) string { return l.cells[i].text },
				Cell: func(ctx context.Context, l line) h.Node {
					drawn := drawCell(ctx, g, l, i, number, c)
					if named {
						return h.Fragment(nameAbove(l.label, i == 0), drawn)
					}
					return drawn
				},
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

// nameAbove writes the name of a detail over its value. It is to be seen once and to be heard with
// every value.
func nameAbove(name string, seen bool) h.Node {
	if seen {
		return h.Div(ds.Strong, h.T(name))
	}
	return h.Div(h.Span(ds.SrOnly, h.T(name)), h.Span(h.Attr("aria-hidden", "true"), h.T("\u00a0")))
}

// valueKey formats a Value using value semantics so freshly allocated On pointers
// keep the same key while still distinguishing nil, false, and true.
func valueKey(v duplicates.Value) string {
	hasOn := v.On != nil
	on := hasOn && *v.On
	v.On = nil
	return fmt.Sprint(v, hasOn, on)
}

func carriedKeys(items []duplicates.Carried) []string {
	out := make([]string, len(items))
	for i, k := range items {
		vk := valueKey(k.Value)
		k.Value = duplicates.Value{}
		out[i] = fmt.Sprint(k, vk)
	}
	return out
}

func questionKey(q duplicates.Question) string {
	opts := make([]string, len(q.Options))
	for i, opt := range q.Options {
		opts[i] = fmt.Sprint(opt.TransactionIDs, valueKey(opt.Value))
	}
	return fmt.Sprint(q.Field, q.Label, q.Chosen, opts)
}

func comparisonKey(phone bool, g duplicates.Comparison) string {
	var b strings.Builder
	b.WriteString(fmt.Sprint(phone, g.CanEdit, g.Ticked))
	for _, c := range g.Copies {
		b.WriteString(fmt.Sprint(c.Entry, c.Day, c.File, c.Cleared, c.Statement))
	}
	for _, q := range g.Questions {
		b.WriteString(questionKey(q))
	}
	b.WriteString(fmt.Sprint(carriedKeys(g.Carried), carriedKeys(g.Shared), lineTexts(g)))
	return b.String()
}

// lineTexts are the values of the details, to tell when they change.
func lineTexts(g duplicates.Comparison) []string {
	var out []string
	for _, l := range g.Lines {
		for _, v := range l.Values {
			out = append(out, fmt.Sprint(l.Field, l.Match, valueKey(v)))
		}
	}
	return out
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
		return design.Button(ctx, kit.ButtonOpts{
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
					Facts: []design.Fact{{Text: source(ctx, entry)}, {Text: design.DayAlone(ctx, entry.Day, g.Today)}},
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

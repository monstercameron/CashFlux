// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The choices of a field that changes several transactions. Every field starts with keep.
const (
	keep = ""
	yes  = "yes"
	no   = "no"
)

// change is what to set on the selected transactions, as chosen in the form.
type change struct{ category, member, tags, cleared, reports, moneyBack, adjustment string }

func (c change) of(refs []transactions.Ref) transactions.Change {
	out := transactions.Change{Transactions: refs, AddTags: tagsIn(c.tags)}
	switch c.member {
	case keep:
	case transactions.None:
		out.MemberIDs = []string{}
	default:
		out.MemberIDs = []string{c.member}
	}
	if c.cleared != keep {
		cleared := c.cleared == yes
		out.Cleared = &cleared
	}
	if c.adjustment != yes {
		if c.category != keep {
			out.CategoryID = &c.category
		}
		if c.reports != keep {
			leftOut := c.reports == no
			out.LeftOut = &leftOut
		}
		if c.moneyBack != keep {
			moneyBack := c.moneyBack == yes
			out.MoneyBack = &moneyBack
		}
	}
	if c.adjustment != keep {
		adjustment := c.adjustment == yes
		out.Adjustment = &adjustment
	}
	return out
}

// changing sets the same details on several transactions, and says beforehand how many change.
func (p *ledger) changing(ctx context.Context, refs []transactions.Ref) h.Node {
	start := change{category: keep, member: keep, cleared: keep, reports: keep, moneyBack: keep, adjustment: keep}
	preview := func(ctx context.Context, c change) (transactions.ChangePreview, error) {
		return p.area.PreviewChange(ctx, c.of(refs))
	}
	offers := design.Read(ctx, func(ctx context.Context) (transactions.ChangePreview, error) { return preview(ctx, start) })
	// Giving up leaves the selection as it was; saving ends it.
	changed := rx.New(0)
	leave := func() {
		if sel := p.activeSelection(); changed.Peek() > 0 && sel != nil {
			sel.End()
		}
		p.close()
	}
	return design.Load(ctx, design.LoadOpts[transactions.ChangePreview]{Data: offers, Lines: 5, View: func(ctx context.Context, now rx.Getter[transactions.ChangePreview]) h.Node {
		return design.Anew(ctx, now, nil, func(ctx context.Context, offered transactions.ChangePreview) h.Node {
			return design.Editor(ctx, design.EditorOpts[change]{
				Initial: start, Close: leave, SaveLabel: kit.Msg("web.transactions.form.save"),
				Saved: kit.Fn(func(*rx.Track) string { return design.Plural(ctx, "web.transactions.did.change", changed.Peek()) }),
				Fields: func(m *validate.TypedForm[change]) []widgets.FormField[change] {
					return changeFields(ctx, m, offered)
				},
				Says: func(ctx context.Context, c change) ([]design.Sentence, error) {
					now, err := preview(ctx, c)
					return changeSays(now), err
				},
				SaysFirst: true,
				Save: func(ctx context.Context, c change) (kernel.Receipt, error) {
					selected := make(map[string]bool, len(refs))
					for _, ref := range refs {
						selected[ref.ID] = true
					}
					receipt, err := p.area.Change(ctx, c.of(refs))
					if err == nil {
						n := 0
						for _, ch := range receipt.Changes {
							if ch.Table == kernel.Transactions.Table() && selected[ch.ID] {
								n++
							}
						}
						changed.Set(n)
					}
					return receipt, err
				},
			})
		})
	}})
}

func changeSays(preview transactions.ChangePreview) []design.Sentence {
	out := []design.Sentence{design.SayCount("web.transactions.change.preview", preview.Changed,
		design.Figure("changed", design.CountText(preview.Changed), design.Plain), design.Word("total", design.CountText(preview.Of)))}
	for _, part := range []struct {
		key   string
		count int
	}{{"transfers", preview.Transfers}, {"direction", preview.Direction}, {"parts", preview.Splits}, {"matched", preview.Matched}} {
		if part.count > 0 {
			out = append(out, design.SayCount("web.transactions.change."+part.key, part.count))
		}
	}
	return out
}

func changeFields(ctx context.Context, m *validate.TypedForm[change], offered transactions.ChangePreview) []widgets.FormField[change] {
	kept := kit.Option{Value: keep, Label: kit.Msg("web.transactions.change.keep")}
	yesOrNo := []kit.Option{kept, {Value: yes, Label: kit.Msg("web.transactions.yes")}, {Value: no, Label: kit.Msg("web.transactions.no")}}
	isAdjustment := func(t *rx.Track, _ func(string) string) bool {
		return m.Value(t).adjustment == yes
	}
	language := design.Tongue(ctx)
	adjustmentHelp := kit.Fn(func(t *rx.Track) string {
		language(t)
		if m.Value(t).adjustment == yes {
			return i18n.T(ctx, "web.transactions.change.adjustment.help")
		}
		return ""
	})
	choice := func(name, label string, get func(*change) *string, options []kit.Option) widgets.FormField[change] {
		return design.ChoiceInput(m, widgets.Field{Name: name, Label: kit.Msg("web.transactions." + label)},
			func(c change) string { return *get(&c) }, func(c *change, v string) { *get(c) = v }, options)
	}
	out := []widgets.FormField[change]{
		design.ChoiceInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.transactions.form.category"), Hidden: isAdjustment},
			func(c change) string { return c.category }, func(c *change, v string) { c.category = v }, append([]kit.Option{kept}, optionsOf(offered.Categories)...)),
	}
	if len(offered.Members) > 1 {
		nobody := kit.Option{Value: transactions.None, Label: kit.Msg("web.transactions.member.none")}
		out = append(out, choice("memberIds", "form.for", func(c *change) *string { return &c.member }, append([]kit.Option{kept, nobody}, optionsOf(offered.Members)...)))
	}
	return append(out,
		design.TextInput(m, widgets.Field{Name: "addTags", Label: kit.Msg("web.transactions.change.tags"), Help: kit.Msg("web.transactions.form.tags.help")},
			func(c change) string { return c.tags }, func(c *change, v string) { c.tags = v }),
		choice("cleared", "form.cleared", func(c *change) *string { return &c.cleared }, yesOrNo),
		design.ChoiceInput(m, widgets.Field{Name: "leftOut", Label: kit.Msg("web.transactions.change.reports"), Hidden: isAdjustment},
			func(c change) string { return c.reports }, func(c *change, v string) { c.reports = v }, yesOrNo),
		design.ChoiceInput(m, widgets.Field{Name: "moneyBack", Label: kit.Msg("web.transactions.change.moneyBack"), Hidden: isAdjustment},
			func(c change) string { return c.moneyBack }, func(c *change, v string) { c.moneyBack = v }, yesOrNo),
		design.ChoiceInput(m, widgets.Field{Name: "adjustment", Label: kit.Msg("web.transactions.change.adjustment"), Help: adjustmentHelp},
			func(c change) string { return c.adjustment }, func(c *change, v string) { c.adjustment = v }, yesOrNo))
}

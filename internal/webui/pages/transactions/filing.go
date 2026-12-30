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

// filing is what the drawer to choose a category asks.
type filing struct {
	categoryID   string
	same, always bool
}

// categorizing files one transaction, and with it the others of its payee. In a review it goes on
// with the next one.
func (p *ledger) categorizing(ctx context.Context, open transactions.Filing) h.Node {
	saved, moved, ruleID := false, false, kernel.NewID()
	var formModel *validate.TypedForm[filing]
	openNow := func(t *rx.Track) transactions.Filing {
		if loaded, ok := p.opened.Get(t); ok && loaded.panel.verb == fileVerb && loaded.panel.id == open.ID && loaded.err == nil {
			return loaded.filing
		}
		return open
	}
	next := func() {
		if saved && openNow(rx.Untracked()).NextID != "" {
			p.open(panel{fileVerb, openNow(rx.Untracked()).NextID})
			return
		}
		p.close()
	}
	if open.Place > 0 {
		p.watchAutoAdvance(ctx, open.ID, &saved, &moved, func() bool { return formModel != nil && formModel.IsDirty(rx.Untracked()) })
	}
	start := filing{categoryID: open.CategoryID, same: open.Place > 0 && len(open.Same) > 0}
	if start.categoryID == "" && open.Suggested != nil {
		start.categoryID = open.Suggested.CategoryID
	}
	skip := func(id, done string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.transactions.file." + id), OnClick: func() {
			p.do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return do(ctx, []transactions.Ref{openNow(rx.Untracked()).Ref})
				},
				Done: kit.Msg(done), Then: func(kernel.Receipt) { saved = true; next() },
			})
		}}
	}
	var others []widgets.Action
	if open.Place > 0 {
		others = []widgets.Action{skip("later", "web.transactions.did.later", p.area.Snooze)}
		if !needsCategory(open.Row) {
			others = append(others, skip("nothing", "web.transactions.did.right", p.area.Accept))
		}
	}
	var links []widgets.Action
	if open.NoCategories {
		links = append(links, startSet())
	}
	fields := categorizeFields(ctx, open)
	editor := design.Editor(ctx, design.EditorOpts[filing]{
		Actions: others, Links: links,
		Fields: fields, Shown: func(m *validate.TypedForm[filing], _ []widgets.FormField[filing]) { formModel = m }, Initial: start, Close: next, Equal: func(a, b filing) bool { return a == b },
		SaveLabel: kit.Msg("web.transactions.file.save"), Saved: kit.Msg("web.transactions.did.filed"),
		Save: func(ctx context.Context, f filing) (kernel.Receipt, error) {
			cur := openNow(rx.Untracked())
			choice := transactions.Categorized{Transactions: []transactions.Ref{cur.Ref}, CategoryID: f.categoryID}
			if f.same {
				choice.Transactions = append(choice.Transactions, cur.Same...)
			}
			if f.always {
				choice.RuleID = ruleID
			}
			receipt, err := p.area.Categorize(ctx, choice)
			saved = err == nil
			return receipt, err
		},
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Record(ctx, design.RecordOpts{Answer: func(t *rx.Track) []design.Sentence { return p.filingSays(ctx, openNow(t)) }})
		},
		func(context.Context) h.Node { return editor },
	}})
}

// startSet leads to the step of the setup that offers a set of categories. The setup has it only for a
// household without any.
func startSet() widgets.Action {
	return widgets.Action{ID: "set", Label: kit.Msg("web.transactions.file.set"), Href: "/setup?view=categories"}
}

// filingSays is what helps to recognize a payment.
func (p *ledger) filingSays(ctx context.Context, open transactions.Filing) []design.Sentence {
	amount := design.Figure("amount", design.AmountText(open.Amount.Abs()), design.Plain)
	day := design.Word("day", design.OnDay(ctx, open.Day, p.today(rx.Untracked())))
	var out []design.Sentence
	switch {
	case open.Flow == transactions.Moved && open.Other != "":
		from, to := open.Account, open.Other
		if open.Arrives {
			from, to = open.Other, open.Account
		}
		out = []design.Sentence{design.Say("web.transactions.is.moved", amount, design.Word("account", from), design.Word("other", to), day)}
	case open.Flow == transactions.Moved:
		out = []design.Sentence{design.Say("web.transactions.is.unmatched", amount, day, design.Word("account", open.Account))}
	case open.Flow == transactions.In:
		out = []design.Sentence{design.Say("web.transactions.file.in", amount, day, design.Word("account", open.Account))}
	default:
		out = []design.Sentence{design.Say("web.transactions.file.out", amount, day, design.Word("account", open.Account))}
	}
	if open.BankText != "" {
		out = append(out, design.Say("web.transactions.file.bank", design.Word("text", open.BankText)))
	}
	if open.Place > 0 {
		if open.Category != "" && open.Flow != transactions.Moved {
			cat := design.Word("category", open.Category)
			switch {
			case open.Times >= 2:
				out = append(out, design.Say("web.transactions.file.filed.high", cat, design.Word("count", design.CountText(open.Times))))
			case open.ByItself:
				out = append(out, design.Say("web.transactions.file.filed.itself", cat))
			default:
				out = append(out, design.Say("web.transactions.file.filed.flagged", cat))
			}
		}
		out = append(out, design.Say("web.transactions.file.place", design.Word("number", design.CountText(open.Place)), design.Word("count", design.CountText(open.Of))))
	}
	if open.Parts > 0 {
		out = append(out, design.Say("web.transactions.file.splitWarning"))
	}
	return out
}

func categorizeFields(ctx context.Context, open transactions.Filing) func(*validate.TypedForm[filing]) []widgets.FormField[filing] {
	payee := design.Named("payee", titleOf(ctx, open.Row))
	return func(m *validate.TypedForm[filing]) []widgets.FormField[filing] {
		category := widgets.Field{Name: "category", Label: kit.Msg("web.transactions.form.category"), Required: true}
		if use := open.Suggested; use != nil {
			category.Help = kit.Fn(func(t *rx.Track) string {
				if m.Value(t).categoryID != use.CategoryID {
					return ""
				}
				return because(ctx, "web.transactions.why.", *use)
			})
		}
		out := []widgets.FormField[filing]{design.PickInput(m, category,
			func(f filing) string { return f.categoryID }, func(f *filing, v string) { f.categoryID = v },
			func(context.Context, filing) ([]kit.Option, error) { return optionsOf(open.Categories), nil })}
		if len(open.Same) > 0 {
			out = append(out, design.SwitchInput(m, widgets.Field{Name: "same", Label: kit.Lit(design.Plural(ctx, "web.transactions.file.same", len(open.Same), payee))},
				func(f filing) bool { return f.same }, func(f *filing, v bool) { f.same = v }))
		}
		if open.CanRule {
			out = append(out, design.SwitchInput(m, widgets.Field{Name: "always", Label: kit.Msg("web.transactions.do.rule")},
				func(f filing) bool { return f.always }, func(f *filing, v bool) { f.always = v }))
		}
		return out
	}
}

func (p *ledger) watchAutoAdvance(ctx context.Context, id string, saved, moved *bool, dirty func() bool) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		if *saved || *moved || dirty() {
			return
		}
		if loaded, ok := p.opened.Get(t); ok && loaded.panel.verb == fileVerb && loaded.panel.id == id && loaded.err == nil && loaded.filing.Place == 0 {
			*moved = true
			if loaded.filing.NextID != "" {
				p.open(panel{fileVerb, loaded.filing.NextID})
			} else {
				p.close()
			}
		}
	})
}

// because says where a suggestion comes from.
func because(ctx context.Context, prefix string, use transactions.Suggestion) string {
	category, text := design.Named("category", use.Category), design.Named("text", use.Text)
	if use.Why == transactions.WhyBefore {
		return design.Plural(ctx, prefix+string(use.Why), use.Count, category)
	}
	return i18n.T(ctx, prefix+string(use.Why), category, text)
}

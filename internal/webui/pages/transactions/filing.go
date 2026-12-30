// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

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

// maxSamePreview bounds how many other unfiled transactions of the same payee are loaded to show
// their dates and accounts in the categorize drawer.
const maxSamePreview = 10

// filing is what the drawer to choose a category asks.
type filing struct {
	categoryID   string
	same, always bool
}

// categorizing files one transaction, and optionally the others of its payee. In a review it goes
// on with the next one. Applying to other payments defaults off so a user never updates another
// account or month by surprise.
func (p *ledger) categorizing(ctx context.Context, open transactions.Filing) h.Node {
	saved, moved, ruleID := false, false, kernel.NewID()
	var formModel *validate.TypedForm[filing]
	applySame := rx.New(false)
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
	start := filing{categoryID: open.CategoryID}
	if start.categoryID == "" && open.Suggested != nil {
		start.categoryID = open.Suggested.CategoryID
	}
	sameInfo := p.samePreview(ctx, openNow)
	others := p.filingSkipActions(open, openNow, func() { saved = true; next() })
	links := p.filingLinks(open, openNow)
	fields := categorizeFields(ctx, open, sameInfo, p.today)
	saveLabel, savedLabel := filingSaveLabels(ctx, openNow, applySame)
	editor := design.Editor(ctx, design.EditorOpts[filing]{
		Actions: others, Links: links,
		Fields: fields,
		Shown: func(m *validate.TypedForm[filing], _ []widgets.FormField[filing]) {
			formModel = m
			rx.WatchSync(ctx, func(t *rx.Track) { applySame.Set(m.Value(t).same) })
		},
		Initial: start, Close: next, Equal: func(a, b filing) bool { return a == b },
		SaveLabel: saveLabel, Saved: savedLabel,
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

func (p *ledger) filingSkipActions(open transactions.Filing, openNow rx.Getter[transactions.Filing], done func()) []widgets.Action {
	if open.Place <= 0 {
		return nil
	}
	skip := func(id, doneKey string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.transactions.file." + id), OnClick: func() {
			p.do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return do(ctx, []transactions.Ref{openNow(rx.Untracked()).Ref})
				},
				Done: kit.Msg(doneKey), Then: func(kernel.Receipt) { done() },
			})
		}}
	}
	others := []widgets.Action{skip("later", "web.transactions.did.later", p.area.Snooze)}
	if !needsCategory(open.Row) {
		others = append(others, skip("nothing", "web.transactions.did.right", p.area.Accept))
	}
	return others
}

func (p *ledger) filingLinks(open transactions.Filing, openNow rx.Getter[transactions.Filing]) []widgets.Action {
	links := []widgets.Action{{
		ID: "open-details", Label: kit.Msg("web.transactions.file.details"),
		OnClick: func() { p.open(panel{openVerb, openNow(rx.Untracked()).ID}) },
	}}
	if open.NoCategories {
		links = append(links, startSet())
	}
	return links
}

func filingSaveLabels(ctx context.Context, openNow rx.Getter[transactions.Filing], applySame *rx.Signal[bool]) (saveLabel, savedLabel kit.Text) {
	pick := func(oneKey, manyKey string) kit.Text {
		return kit.Fn(func(t *rx.Track) string {
			design.Tongue(ctx)(t)
			if applySame.Get(t) {
				if n := len(openNow(t).Same); n > 0 {
					return design.Plural(ctx, manyKey, n+1)
				}
			}
			return i18n.T(ctx, oneKey)
		})
	}
	return pick("web.transactions.file.save", "web.transactions.file.saveMany"),
		pick("web.transactions.did.filed", "web.transactions.did.filedAll")
}

func (p *ledger) samePreview(ctx context.Context, openNow rx.Getter[transactions.Filing]) *design.Data[[]transactions.Row] {
	key := func(t *rx.Track) string {
		same := openNow(t).Same
		if len(same) == 0 {
			return ""
		}
		n := min(len(same), maxSamePreview)
		ids := make([]string, n)
		for i := range n {
			ids[i] = same[i].ID
		}
		return strings.Join(ids, "\n")
	}
	return design.ReadBy(ctx, key, func(ctx context.Context, raw string) ([]transactions.Row, error) {
		if raw == "" {
			return nil, nil
		}
		var rows []transactions.Row
		for _, id := range strings.Split(raw, "\n") {
			d, err := p.area.Transaction(ctx, id)
			switch {
			case err == nil:
				rows = append(rows, d.Row)
			case !errors.Is(err, kernel.ErrNotFound):
				return nil, err
			}
		}
		return rows, nil
	})
}

func sameScopeText(ctx context.Context, rows []transactions.Row, total int, today time.Time) string {
	if len(rows) == 0 {
		return ""
	}
	var accts []string
	var first, last time.Time
	for _, r := range rows {
		if r.Account != "" && !slices.Contains(accts, r.Account) {
			accts = append(accts, r.Account)
		}
		if !r.Day.IsZero() {
			if first.IsZero() || r.Day.Before(first) {
				first = r.Day
			}
			if last.IsZero() || r.Day.After(last) {
				last = r.Day
			}
		}
	}
	var days string
	if !first.IsZero() {
		if first.Equal(last) {
			days = design.DayStarts(ctx, first, today)
		} else {
			from, to := ends(ctx, design.DayAlone, first, last, today)
			days = i18n.T(ctx, "web.transactions.days", i18n.Str("from", from), i18n.Str("to", to))
		}
	}
	summary := days
	if len(accts) > 0 && days != "" {
		summary = i18n.T(ctx, "web.transactions.file.same.scope", i18n.Str("accounts", design.Listed(ctx, accts)), i18n.Str("days", days))
	} else if len(accts) > 0 {
		summary = design.Listed(ctx, accts)
	}
	if left := total - len(rows); left > 0 && summary != "" {
		summary += i18n.T(ctx, "web.transactions.sep") + design.Plural(ctx, "web.transactions.file.same.more", left)
	}
	return summary
}

func sameRowsNode(ctx context.Context, sameInfo *design.Data[[]transactions.Row], total int, today rx.Getter[time.Time]) h.Node {
	return h.If(func(t *rx.Track) bool {
		rows, ok := sameInfo.Get(t)
		return ok && len(rows) > 0
	}, func(ctx context.Context) h.Node {
		rows, _ := sameInfo.Get(rx.Untracked())
		now := today(rx.Untracked())
		sep := i18n.T(ctx, "web.transactions.sep")
		items := make([]design.FactItem, len(rows))
		for i, r := range rows {
			term := design.DayStarts(ctx, r.Day, now)
			if r.Account != "" {
				term += sep + r.Account
			}
			items[i] = design.FactItem{Term: kit.Lit(term), Value: design.AmountText(r.Amount.Abs())}
		}
		if left := total - len(rows); left > 0 {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return design.Facts(ctx, items) },
				func(ctx context.Context) h.Node {
					return h.P(h.T(design.Plural(ctx, "web.transactions.file.same.more", left)))
				},
			}})
		}
		return design.Facts(ctx, items)
	})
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

func categorizeFields(ctx context.Context, open transactions.Filing, sameInfo *design.Data[[]transactions.Row], today rx.Getter[time.Time]) func(*validate.TypedForm[filing]) []widgets.FormField[filing] {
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
			sameHelp := kit.Fn(func(t *rx.Track) string {
				design.Tongue(ctx)(t)
				rows, ok := sameInfo.Get(t)
				if !ok {
					return ""
				}
				return sameScopeText(ctx, rows, len(open.Same), today(t))
			})
			out = append(out, design.SwitchInput(m, widgets.Field{Name: "same", Label: kit.Lit(design.Plural(ctx, "web.transactions.file.same", len(open.Same), payee)), Help: sameHelp},
				func(f filing) bool { return f.same }, func(f *filing, v bool) { f.same = v }))
			listLabel := kit.Lit(design.Plural(ctx, "web.transactions.file.same.list", len(open.Same)))
			previewField := widgets.FormField[filing]{Field: widgets.Field{
				Name: "samePreview", Label: listLabel, Span: -1,
				Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
					return sameRowsNode(ctx, sameInfo, len(open.Same), today)
				},
			}}
			out = append(out, design.FoldOpen(listLabel, false, previewField)...)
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

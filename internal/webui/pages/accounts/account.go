// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// buttons decides which actions an account has. While it stays the same the drawer is only updated.
type buttons struct {
	id                                         string
	edit, archived, match, transfer, own       bool
	checks, debt, invested                     bool
	alertPay, alertTransfer, alertTransactions bool
}

func (p *page) buttons(t *rx.Track, d accounts.Details) buttons {
	_, checks := p.check(t, d.AccountID)
	out := buttons{
		id: d.AccountID, edit: d.Form.CanEdit, archived: d.Archived, match: d.CanMatch, transfer: d.CanTransfer,
		own: d.Form.CanEdit && !d.Archived, checks: checks && !d.Archived, debt: d.Debt, invested: string(d.Kind) == "invested",
	}
	shown := 0
	for _, c := range d.Concerns {
		if c.Kind == accounts.NoRate && !out.edit {
			continue
		}
		if shown++; shown > 3 {
			break
		}
		covers := c.Kind == accounts.Overdrawn || c.Kind == accounts.OverLimit || c.Kind == accounts.WillRunShort
		switch {
		case !out.edit || covers && !out.transfer:
			out.alertTransactions = true
		case c.Kind == accounts.Overdrawn || c.Kind == accounts.WillRunShort:
			out.alertTransfer = true
		case c.Kind == accounts.OverLimit:
			out.alertPay = true
		}
	}
	return out
}

// account is one account to read: what it holds, what can be done with it, and what is known about it.
func (p *page) account(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) accounts.Details { return open(t).details }
	return h.Key(func(t *rx.Track) buttons { return p.buttons(t, now(t)) }, func(ctx context.Context, can buttons) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(ds.Prose, h.Text(func(t *rx.Track) string { return written(ctx, p.standingOf(ctx, now(t))) }))
			},
			func(ctx context.Context) h.Node { return p.accountAlerts(ctx, can, now) },
			func(ctx context.Context) h.Node { return p.accountBar(ctx, can, now) },
			section("soon", func(t *rx.Track) bool { return len(now(t).Soon) > 0 }, func(ctx context.Context) h.Node { return p.soon(ctx, now) }),
			section("course", func(*rx.Track) bool { return true }, func(ctx context.Context) h.Node { return p.course(ctx, now) }),
			section("aside", func(t *rx.Track) bool { return len(now(t).Aside) > 0 }, func(ctx context.Context) h.Node { return p.aside(ctx, now) }),
			section("details", func(*rx.Track) bool { return true }, func(ctx context.Context) h.Node { return p.particulars(ctx, now) }),
			section("files", func(t *rx.Track) bool { return len(now(t).Documents) > 0 }, func(ctx context.Context) h.Node { return p.documents(ctx, can, now) }),
		}})
	})
}

// accountAlerts surfaces urgent account concerns (over-limit, overdrawn, running short, etc.) at
// the top of the drawer, before the balance trend chart.
func (p *page) accountAlerts(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).Concerns) > 0 }, func(ctx context.Context) h.Node {
		return design.OpeningPart(ctx, func(t *rx.Track) *design.Opening {
			d := now(t)
			if len(d.Concerns) == 0 {
				return nil
			}
			out := &design.Opening{}
			r := rights{today: p.today(), edit: can.edit, transfer: can.transfer}
			for _, concern := range d.Concerns {
				if concern.Kind == accounts.NoRate && !can.edit {
					continue
				}
				item := attention(ctx, concern, r, p.inPlace)
				item.ID = "drawer-" + item.ID
				if item.Action.ID != "" {
					item.Action.ID = "drawer-" + item.Action.ID
				}
				out.Attention = append(out.Attention, item)
			}
			if len(out.Attention) == 0 {
				return nil
			}
			return out
		})
	})
}

// accountBar is the buttons of an account, the main one first and the rare ones in a menu.
func (p *page) accountBar(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) h.Node {
	var items []func(context.Context) h.Node
	add := func(action widgets.Action, variant kit.Variant) {
		items = append(items, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: action.ID + "-account"}, Label: action.Label, Href: action.Href, OnClick: action.OnClick, Variant: variant})
		})
	}
	if can.edit && can.checks {
		variant := kit.Primary
		if can.alertTransfer || can.alertPay {
			variant = kit.Outline
		}
		add(p.inPlace(panel{verb: confirmVerb, id: can.id}, widgets.Action{ID: "update", Label: kit.Msg("web.accounts.update")}), variant)
	}
	if can.edit && can.archived {
		add(widgets.Action{ID: "restore", Label: kit.Msg("web.accounts.restore"), OnClick: func() { p.setArchived(can.id, false) }}, kit.Outline)
	}
	for _, action := range p.accountActions(can) {
		add(action, kit.Outline)
	}
	if can.edit {
		items = append(items, func(ctx context.Context) h.Node {
			return design.Menu(ctx, widgets.MenuOpts{Label: kit.Msg("web.more"), Items: p.accountMenu(ctx, can, now), Variant: kit.Ghost, Placement: a11y.BottomEnd})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: items})
}

// section is a part of the drawer under a heading of its own. Without anything to show there is no
// heading either.
func section(name string, when rx.Getter[bool], body func(context.Context) h.Node) func(context.Context) h.Node {
	return func(context.Context) h.Node {
		return h.If(when, func(ctx context.Context) h.Node {
			return h.Section(widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return design.SectionTitle(ctx, kit.Msg("web.accounts."+name)) }, body,
			}}))
		})
	}
}

// written joins sentences to one text.
func written(ctx context.Context, sentences []design.Sentence) string {
	out := make([]string, len(sentences))
	for i, s := range sentences {
		args := make([]i18n.Arg, len(s.Parts))
		for j, part := range s.Parts {
			args[j] = i18n.Str(part.Name, part.Text)
		}
		out[i] = i18n.T(ctx, s.Key, args...)
	}
	return strings.Join(out, " ")
}

// today is the household's day.
func (p *page) today() time.Time { return p.day(rx.Untracked()) }

// standingOf says what is in an account. An amount on the unusual side of zero has a sentence of its
// own, so that nobody has to read a minus.
func (p *page) standingOf(ctx context.Context, d accounts.Details) []design.Sentence {
	account := design.Word("account", d.Name)
	if d.Amount == nil {
		return []design.Sentence{design.Say("web.accounts.answer.unknown", design.Word("accounts", d.Name))}
	}
	key, amount, tone := "holds", *d.Amount, design.Plain
	switch {
	case amount.IsNegative() && d.Debt:
		key, amount = "favor", negOf(amount)
	case amount.IsNegative():
		key, amount, tone = "answer.overdrawn", negOf(amount), design.Bad
	case d.Debt:
		key = "owes"
	}
	out := []design.Sentence{design.Say("web.accounts."+key, account, design.Figure("amount", design.AmountText(amount), tone))}
	if d.Archived {
		return append(out, design.Say("web.accounts.archived.what"))
	}
	if _, checks := p.check(rx.Untracked(), d.AccountID); !checks {
		return out
	}
	if d.Checked.IsZero() {
		return append(out, design.Say("web.accounts.last.never"))
	}
	return append(out, design.Say("web.accounts.last", design.Word("day", design.Day(ctx, d.Checked, p.today()))))
}

// accountActions are the buttons beside the main one. An action already offered by an alert in the
// drawer is left out so the same button is not shown twice.
func (p *page) accountActions(can buttons) []widgets.Action {
	var out []widgets.Action
	switch {
	case can.invested:
		out = append(out, widgets.Action{ID: "holdings", Label: kit.Msg("web.accounts.holdings"), Href: pageOf("/investments", accountKey, can.id)})
	case can.transfer && can.debt:
		if !can.alertPay {
			out = append(out, p.inPlace(panel{verb: openVerb, id: transferID, to: can.id}, widgets.Action{ID: "pay", Label: kit.Msg("web.accounts.pay")}))
		}
	case can.transfer:
		if !can.alertTransfer {
			out = append(out, p.inPlace(panel{verb: openVerb, id: transferID, from: can.id}, widgets.Action{ID: "transfer", Label: kit.Msg("web.accounts.transfer")}))
		}
	}
	if !can.alertTransactions {
		out = append(out, widgets.Action{ID: "transactions", Label: kit.Msg("web.accounts.transactions"), Href: pageOf("/transactions", accountKey, can.id)})
	}
	return out
}

// accountMenu is what people do with an account once in a while.
func (p *page) accountMenu(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	add := func(when bool, id string, do func()) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.accounts." + id), OnSelect: do})
		}
	}
	tick := func(id string, on func(accounts.Details) bool, set func(accountID string)) {
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.accounts." + id), Checked: func(t *rx.Track) bool { return on(now(t)) }, OnSelect: func() {
			if on(now(rx.Untracked())) {
				set("")
				return
			}
			set(can.id)
		}})
	}
	add(can.match, "match", func() { p.open(panel{verb: matchVerb, id: can.id}) })
	add(true, "edit", func() { p.open(panel{verb: editVerb, id: can.id}) })
	add(true, "attach", func() { p.open(panel{verb: attachVerb, id: can.id}) })
	add(true, "signIn", func() { p.rc.Navigate("/settings?view=vault&account=" + escape(can.id)) })
	if can.own {
		out = append(out, widgets.MenuEntry{Separator: true})
		tick("default.mine", func(d accounts.Details) bool { return d.Mine }, func(accountID string) {
			p.setDefault(accountID, func(ctx context.Context) (kernel.Receipt, error) {
				chosen, err := p.area.SetMemberDefault(ctx, design.Use(ctx).Kernel.Actor().MemberID, accountID)
				return chosen.Receipt, err
			})
		})
		tick("default.all", func(d accounts.Details) bool { return d.Everyones }, func(accountID string) {
			p.setDefault(accountID, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetHouseholdDefault(ctx, accountID) })
		})
	}
	out = append(out, widgets.MenuEntry{Separator: true})
	add(!can.archived, "archive", func() { p.setArchived(can.id, true) })
	// When it cannot be deleted, the refusal says why and what to do. Without the entry nobody would find out.
	add(true, "remove", func() {
		p.do.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, can.id) },
			Done: kit.Msg("web.accounts.remove.done"), Then: func(kernel.Receipt) { p.close() },
		})
	})
	return out
}

func (p *page) setDefault(accountID string, do func(context.Context) (kernel.Receipt, error)) {
	done := "web.accounts.default.set"
	if accountID == "" {
		done = "web.accounts.default.off"
	}
	p.do.Run(design.RunOpts{Do: do, Done: kit.Msg(done)})
}

func (p *page) setArchived(accountID string, archived bool) {
	o := design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetArchived(ctx, accountID, archived) },
		Done: kit.Msg("web.accounts.restore.done"),
	}
	if archived {
		o.Done, o.Then = kit.Msg("web.accounts.archive.done"), func(kernel.Receipt) { p.close() }
	}
	p.do.Run(o)
}

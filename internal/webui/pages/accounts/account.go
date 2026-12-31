// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// buttons decides which actions an account has. While it stays the same the drawer is only updated.
type buttons struct {
	id                                         string
	edit, archived, match, transfer            bool
	mine, everyones                            bool
	checks, debt, invested, valued             bool
	alertPay, alertTransfer, alertTransactions bool
}

func (p *page) buttons(t *rx.Track, d accounts.Details) buttons {
	_, checks := p.check(t, d.AccountID)
	out := buttons{
		id: d.AccountID, edit: d.Form.CanEdit, archived: d.Archived, match: d.CanMatch, transfer: d.CanTransfer,
		mine: d.CanBeMine(), everyones: d.CanBeEveryones(), checks: checks && !d.Archived, debt: d.Debt,
		invested: d.Invested() && !d.Archived, valued: d.Valued,
	}
	for _, c := range d.Concerns {
		switch {
		case c.Kind == accounts.Overdrawn && !out.transfer:
		case c.Kind.NeedsMoney() && !out.transfer:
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
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return p.standingOf(ctx, t, now(t)) },
			Attention: func(t *rx.Track) []design.Attention {
				return append(p.debtDoubt(ctx, t, can.id), p.accountAlerts(ctx, can, now(t))...)
			},
			Sections: []design.Section{
				section("soon", func(t *rx.Track) bool { return len(now(t).Soon) > 0 }, func(ctx context.Context) h.Node { return p.soon(ctx, now) }),
				section(courseSectionKey(can.valued), nil, func(ctx context.Context) h.Node { return p.course(ctx, can.debt, now) }),
				section("valuations", func(t *rx.Track) bool { return len(now(t).Valuations) > 0 }, func(ctx context.Context) h.Node { return p.valuations(ctx, can, now) }),
				section("aside", func(t *rx.Track) bool { return len(now(t).Aside) > 0 }, func(ctx context.Context) h.Node { return p.aside(ctx, now) }),
				section("details", nil, func(ctx context.Context) h.Node { return p.particulars(ctx, now) }),
				section("files", func(t *rx.Track) bool { return len(now(t).Documents) > 0 }, func(ctx context.Context) h.Node { return p.documents(ctx, can, now) }),
			},
		}
		o.Main, o.Actions = p.accountActions(can)
		if can.edit || can.mine {
			o.More = p.accountMenu(ctx, can, now)
		}
		return design.Record(ctx, o)
	})
}

// section is a part of the drawer under a heading of its own.
func section(name string, when rx.Getter[bool], body func(context.Context) h.Node) design.Section {
	return design.Section{Title: kit.Msg("web.accounts." + name), When: when, Body: body}
}

func courseSectionKey(valued bool) string {
	if valued {
		return "course.value"
	}
	return "course"
}

// accountAlerts is what needs attention in the account. The page behind the drawer can say the same, so the ids differ.
func (p *page) accountAlerts(ctx context.Context, can buttons, d accounts.Details) []design.Attention {
	var out []design.Attention
	for _, concern := range d.Concerns {
		if concern.Kind == accounts.Overdrawn && !can.transfer {
			continue // standingOf already says it is overdrawn, and a viewer has no Move money action
		}
		item := attention(ctx, concern, rights{p.today(), can.transfer}, p.inPlace)
		if concern.Kind == accounts.OtherCurrency {
			item.Action = widgets.Action{ID: "act-separate-" + can.id, Label: kit.Msg("web.accounts.act.separate"), OnClick: func() { p.separate(can.id) }}
		}
		item.ID, item.Action.ID = "drawer-"+item.ID, "drawer-"+item.Action.ID
		out = append(out, item)
	}
	return out
}

// debtDoubt asks in the drawer of an old debt what the page asks about it, so that the amount does not look certain.
func (p *page) debtDoubt(ctx context.Context, t *rx.Track, accountID string) []design.Attention {
	s, _ := p.data.Get(t)
	i := slices.IndexFunc(s.debts, func(row accounts.DebtRepairRow) bool { return row.AccountID == accountID })
	if i < 0 {
		return nil
	}
	doubt := debtNeed(ctx, s.debts[i:i+1], s.CanEdit)
	doubt.ID, doubt.Action.ID, doubt.Action.Href = "drawer-"+doubt.ID, "drawer-"+doubt.Action.ID, ""
	doubt.Action.OnClick = func() { p.open(panel{verb: settleVerb, id: accountID}) }
	return []design.Attention{*doubt}
}

// today is the household's day.
func (p *page) today() time.Time { return p.day(rx.Untracked()) }

// standingOf says what is in an account and when somebody last looked.
func (p *page) standingOf(ctx context.Context, t *rx.Track, d accounts.Details) []design.Sentence {
	name := accountName(ctx, d.Name)
	if d.Standing == nil {
		return []design.Sentence{design.Say("web.accounts.answer.unknown", design.Word("accounts", name))}
	}
	tone := design.Plain
	if d.Standing.Kind == accounts.BelowZero {
		tone = design.Bad
	}
	out := []design.Sentence{design.Say("web.accounts.standing."+string(d.Standing.Kind),
		design.Word("account", name), design.Figure("amount", design.AmountText(d.Standing.Amount), tone))}
	if d.Archived {
		return append(out, design.Say("web.accounts.archived.what"))
	}
	if _, checks := p.check(t, d.AccountID); !checks {
		return out
	}
	if d.Checked.IsZero() {
		if d.Valued {
			return append(out, design.Say("web.accounts.last.value.never"))
		}
		return append(out, design.Say("web.accounts.last.never"))
	}
	lastKey := "web.accounts.last"
	if d.Valued {
		lastKey = "web.accounts.last.value"
	}
	return append(out, design.Say(lastKey, design.Word("day", design.Day(ctx, d.Checked, p.day(t)))))
}

// accountActions are the buttons of an account: the main one, which is what is done most often, and those beside it.
// An action already offered by an alert in the drawer is left out so the same button is not shown twice.
func (p *page) accountActions(can buttons) (main *widgets.Action, others []widgets.Action) {
	if can.edit {
		main = &widgets.Action{ID: "edit-account", Label: kit.Msg("web.accounts.entry.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: can.id}) }}
	}
	if can.edit && (can.checks || can.archived) {
		others, main = []widgets.Action{*main}, p.keepsUp(can)
	}
	if main != nil && (can.alertTransfer || can.alertPay || can.archived) {
		main.Variant = kit.Outline
	}
	switch {
	case can.invested:
		others = append(others, widgets.Action{ID: "holdings-account", Label: kit.Msg("web.accounts.holdings"), Href: pageOf("/investments", accountKey, can.id)})
	case can.transfer && can.debt:
		if !can.alertPay {
			others = append(others, p.inPlace(panel{verb: openVerb, id: transferID, to: can.id}, widgets.Action{ID: "pay-account", Label: kit.Msg("web.accounts.pay")}))
		}
	case can.transfer:
		if !can.alertTransfer {
			others = append(others, p.inPlace(panel{verb: openVerb, id: transferID, from: can.id}, widgets.Action{ID: "transfer-account", Label: kit.Msg("web.accounts.transfer")}))
		}
	}
	if !can.alertTransactions {
		others = append(others, widgets.Action{ID: "transactions-account", Label: kit.Msg("web.accounts.transactions"), Href: pageOf("/transactions", accountKey, can.id)})
	}
	return main, others
}

// keepsUp is what keeps the balance of an account right, or brings back an account that was put away.
func (p *page) keepsUp(can buttons) *widgets.Action {
	if can.archived {
		return &widgets.Action{ID: "restore-account", Label: kit.Msg("web.accounts.restore"), OnClick: func() { p.setArchived(can.id, false) }}
	}
	label := "web.accounts.update"
	if can.valued {
		label = "web.accounts.value.update"
	}
	update := p.inPlace(panel{verb: confirmVerb, id: can.id}, widgets.Action{ID: "update-account", Label: kit.Msg(label)})
	return &update
}

// accountMenu is what people do with an account once in a while.
func (p *page) accountMenu(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	add := func(when bool, id string, do func()) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.accounts." + id), OnSelect: do})
		}
	}
	tick := func(when bool, id string, on func(accounts.Details) bool, set func(ctx context.Context, accountID string) (kernel.Receipt, error)) {
		if !when {
			return
		}
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.accounts." + id), Checked: func(t *rx.Track) bool { return on(now(t)) }, OnSelect: func() {
			if on(now(rx.Untracked())) {
				p.setDefault("", set)
				return
			}
			p.setDefault(can.id, set)
		}})
	}
	mine := func() {
		tick(can.mine, "default.mine", func(d accounts.Details) bool { return d.Mine }, p.area.SetMemberDefault)
	}
	if !can.edit {
		mine()
		return out
	}
	add(can.match, "match", func() { p.open(panel{verb: matchVerb, id: can.id}) })
	add(true, "attach", func() { p.open(panel{verb: attachVerb, id: can.id}) })
	add(true, "signIn", func() { p.rc.Navigate("/settings?view=vault&account=" + escape(can.id)) })
	if can.mine || can.everyones {
		out = append(out, widgets.MenuEntry{Separator: true})
	}
	mine()
	tick(can.everyones, "default.all", func(d accounts.Details) bool { return d.Everyones }, p.area.SetHouseholdDefault)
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

// setDefault lets new transactions start with an account, or with none without an id. set says whose.
func (p *page) setDefault(accountID string, set func(ctx context.Context, accountID string) (kernel.Receipt, error)) {
	done := "web.accounts.default.set"
	if accountID == "" {
		done = "web.accounts.default.off"
	}
	p.do.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return set(ctx, accountID) }, Done: kit.Msg(done)})
}

// separate puts the entries that the balance of an account leaves out into accounts of their own.
func (p *page) separate(accountID string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SeparateCurrencies(ctx, accountID) },
		Done: kit.Msg("web.accounts.separate.done"),
	})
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

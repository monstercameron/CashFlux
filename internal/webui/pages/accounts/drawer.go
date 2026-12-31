// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// record is what the open drawer shows, with the panel it was loaded for. A panel fills in only what
// it needs.
type record struct {
	panel           panel
	details         accounts.Details
	form            accounts.Form
	match           accounts.Reconciliation
	transfer        accounts.TransferForm
	transferPreview *accounts.TransferPreview
	groups          accounts.Groups
	group           accounts.GroupForm
	banks           accounts.Institutions
	spare           accounts.Sweeps
	rule            accounts.SweepForm
	papers          accounts.Documents
	question        debtQuestion
	billMove        accounts.BillMoveForm
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, want asked) (record, error) {
	at := want.panel
	out := record{panel: at}
	switch {
	case !at.open(), at.updates(): // Checks are there already
	case at.adds():
		out.form, out.err = p.area.Form(ctx, "")
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, at.id)
	case at.verb == matchVerb:
		out.match, out.err = p.area.Reconciliation(ctx, at.id, nil)
	case at.verb == attachVerb:
		out.papers, out.err = p.area.Documents(ctx, at.id)
	case at.verb == settleVerb:
		out.question, out.err = p.question(ctx, at.id)
	case at.verb == moveBillVerb:
		out.billMove, out.err = p.area.BillMoveForm(ctx, at.id)
	case at.id == transferID:
		out.transfer, out.err = p.area.TransferForm(ctx, at.from, at.to)
		if out.err == nil && at.from == "" && at.to != "" {
			if from := startOf(out, p.today()).From; from != "" {
				out.transfer, out.err = p.area.TransferForm(ctx, from, at.to)
			}
		}
		if out.err == nil {
			if mv := startOf(out, p.today()).moving(); mv != (moving{}) {
				if preview, err := p.area.PreviewTransfer(ctx, mv.transfer()); err == nil {
					out.transferPreview = &preview
				}
			}
		}
	case at.id == groupsID && at.sub != "":
		out.group, out.err = p.area.GroupForm(ctx, idOf(at.sub))
	case at.id == groupsID:
		out.groups, out.err = p.area.Groups(ctx)
	case at.id == banksID:
		out.banks, out.err = p.area.Institutions(ctx)
	case at.id == spareID:
		if out.spare, out.err = p.area.Sweeps(ctx); out.err == nil && at.sub != "" {
			out.rule, out.err = p.area.SweepForm(ctx)
		}
	default:
		out.details, out.err = p.area.Details(ctx, at.id, want.months)
	}
	return out, nil
}

// idOf is the id a form is for: none for a new record.
func idOf(word string) string {
	if word == design.OpenNew {
		return ""
	}
	return word
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
}

// drawer shows an account, a form or a list. When one follows another, the first stays until the
// second has loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	at := panelAt(p.rc)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			now := at(t)
			if !now.open() || now.updates() {
				return now.key()
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.key()
		},
		Ready: func(t *rx.Track) bool { return p.data.Ready(t) && p.checks.Ready(t) },
		Close: p.close,
		Title: func(key string) kit.Text { return p.drawerTitle(ctx, panelOf(key)) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			if at := panelOf(key); at.updates() {
				return p.update(ctx, at)
			}
			now := p.opened.Follow(ctx, func(r record) bool { return r.panel.key() == key })
			return design.Anew(ctx, now, alike, p.shown)
		},
	})
}

// edits reports that this person may change what the drawer is about.
func (r record) edits() bool {
	return r.form.CanEdit || r.match.CanEdit || r.papers.CanEdit || r.question.edit || r.billMove.CanMove || r.transfer.CanEdit ||
		r.group.CanEdit || r.groups.CanEdit || r.banks.CanEdit || r.spare.CanEdit || r.rule.CanEdit
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by
// itself, and so do the steps of matching and of settling.
func alike(a, b record) bool {
	at := a.panel
	forms := at.adds() || at.verb == editVerb || at.verb == moveBillVerb || at.id == transferID || at.sub != ""
	return design.StillThere(a.err, b.err) && a.edits() == b.edits() && (!forms || design.Same(a, b))
}

func (p *page) shown(ctx context.Context, open record) h.Node {
	at := open.panel
	switch {
	case errors.Is(open.err, kernel.ErrNotFound) && at.verb == settleVerb:
		return p.settled(ctx)
	case errors.Is(open.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case errors.Is(open.err, kernel.ErrInvalid) && at.verb == moveBillVerb:
		return p.cannotMoveBill(ctx, at.id, open.err)
	case open.err != nil:
		return design.LoadFailed(ctx, open.err, p.opened.Reload)
	case at.adds():
		return p.ifCanEdit(ctx, open.form.CanEdit, func() h.Node { return p.adding(ctx, open.form) })
	case at.verb == editVerb:
		return p.ifCanEdit(ctx, open.form.CanEdit, func() h.Node { return p.editing(ctx, open.form) })
	case at.verb == matchVerb:
		return p.ifCanEdit(ctx, open.match.CanEdit, func() h.Node { return p.matching(ctx, open.match) })
	case at.verb == attachVerb:
		return p.ifCanEdit(ctx, open.papers.CanEdit, func() h.Node { return p.attaching(ctx, at.id) })
	case at.verb == settleVerb:
		return p.settling(ctx)
	case at.verb == moveBillVerb:
		return p.ifCanEdit(ctx, open.billMove.CanMove, func() h.Node { return p.movingBill(ctx, open.billMove) })
	case at.id == transferID:
		return p.ifCanEdit(ctx, open.transfer.CanEdit, func() h.Node { return p.transferring(ctx, open) })
	case at.id == groupsID && at.sub != "":
		return p.ifCanEdit(ctx, open.group.CanEdit, func() h.Node { return p.groupForm(ctx, open.group) })
	case at.id == groupsID:
		return p.groupList(ctx)
	case at.id == banksID && at.sub != "":
		return p.ifCanEdit(ctx, open.banks.CanEdit, func() h.Node { return p.bankForm(ctx, open) })
	case at.id == banksID:
		return p.bankList(ctx)
	case at.id == spareID && at.sub != "":
		return p.ifCanEdit(ctx, open.rule.CanEdit, func() h.Node { return p.ruleForm(ctx, open.rule) })
	case at.id == spareID:
		return p.spareMoney(ctx)
	}
	return p.account(ctx)
}

func (p *page) ifCanEdit(ctx context.Context, canEdit bool, draw func() h.Node) h.Node {
	if !canEdit {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx),
			Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close}},
		})
	}
	return draw()
}

func (p *page) cannotMoveBill(ctx context.Context, accountID string, err error) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{
			{ID: "open-account", Label: kit.Msg("web.accounts.moveBill.openAccount"), Variant: kit.Primary, OnClick: func() { p.open(panel{verb: openVerb, id: accountID}) }},
			{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close},
		},
	})
}

// titles are the headings of the drawers that are not about one account.
var titles = map[string]string{
	confirmID: "update.all", transferID: "transfer", design.OpenNew: "add",
	groupsID: "groups", banksID: "banks", spareID: "spare",
}

func (p *page) drawerTitle(ctx context.Context, at panel) kit.Text {
	switch {
	case at.verb == confirmVerb:
		return kit.Fn(func(t *rx.Track) string {
			if check, ok := p.check(t, at.id); ok && check.Valued {
				return kit.Msg("web.accounts.value.update").Getter(ctx)(t)
			}
			return kit.Msg("web.accounts.update").Getter(ctx)(t)
		})
	case at.verb == editVerb:
		return kit.Fn(func(t *rx.Track) string {
			loaded, _ := p.opened.Get(t)
			if loaded.panel != at || !kernel.Seen(loaded.form.Name) {
				return kit.Msg("web.accounts.edit").Getter(ctx)(t)
			}
			return kit.Msg("web.accounts.entry.editOf", design.Named("name", loaded.form.Name)).Getter(ctx)(t)
		})
	case at.verb == matchVerb:
		return kit.Msg("web.accounts.match")
	case at.verb == attachVerb:
		return kit.Msg("web.accounts.attach")
	case at.verb == settleVerb:
		return kit.Msg("web.accounts.settle")
	case at.verb == moveBillVerb:
		return kit.Msg("web.accounts.moveBill.title")
	case at.sub != "":
		word := map[string]string{groupsID: "group", banksID: "bank", spareID: "rule"}[at.id]
		if at.sub == design.OpenNew {
			return kit.Msg("web.accounts." + word + ".add")
		}
		return kit.Msg("web.accounts." + word + ".edit")
	case titles[at.id] != "":
		return kit.Msg("web.accounts." + titles[at.id])
	}
	return kit.Fn(func(t *rx.Track) string {
		if loaded, _ := p.opened.Get(t); loaded.panel == at && loaded.err == nil {
			return accountName(ctx, loaded.details.Name)
		}
		return kit.Msg("web.accounts.account").Getter(ctx)(t)
	})
}

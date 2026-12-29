// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Copies keeps the household as it is before a debt is settled, for when an Undo is no longer possible.
type Copies interface {
	// KeepCopy returns kernel.ErrConflict when the household changed while it was copied.
	KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error)
}

// Device is what the page needs of the device. Without Copies no debt can be settled.
type Device struct {
	Copies Copies
	// Unsynced is accounts.DebtQuery.Unsynced. Nil means that there is no sync.
	Unsynced func() bool
}

func (d Device) unsynced() bool { return d.Unsynced != nil && d.Unsynced() }

// waiting are the debts that need a person (#530). The others are corrected without one.
func waiting(all accounts.DebtRepairs) []accounts.DebtRepairRow {
	pick := func(state accounts.DebtState) []accounts.DebtRepairRow {
		return slices.DeleteFunc(slices.Clone(all.Rows), func(row accounts.DebtRepairRow) bool { return row.State != state })
	}
	return slices.Concat(pick(accounts.DebtAsks), pick(accounts.DebtWaits), pick(accounts.DebtLeft))
}

// debtNeed asks about the debts that wait for a person, or returns nil when there are none. It leads to
// the first, and when that is settled it asks about the next.
func debtNeed(ctx context.Context, debts []accounts.DebtRepairRow, canEdit bool) *design.Attention {
	if len(debts) == 0 {
		return nil
	}
	first := debts[0]
	same := slices.DeleteFunc(slices.Clone(debts), func(row accounts.DebtRepairRow) bool { return row.State != first.State })
	key := "web.accounts.need.settle"
	switch first.State {
	case accounts.DebtWaits:
		key = "web.accounts.need.settleLater"
	case accounts.DebtLeft:
		key = "web.accounts.need.settleLeft"
	}
	out := &design.Attention{ID: "need-settle", Tone: design.Watch}
	if len(same) > maxNamed {
		out.Text = design.SayCount(key+".count", len(same), design.Word("count", design.CountText(len(same))))
	} else {
		names := make([]string, len(same))
		for i, row := range same {
			names[i] = row.Account
		}
		out.Text = design.SayCount(key, len(same), design.Word("accounts", design.Listed(ctx, names)))
	}
	label := "web.accounts.act.settle"
	if !canEdit {
		label = "web.accounts.act.look"
	}
	out.Action = panelHref(panel{verb: settleVerb, id: first.AccountID}, widgets.Action{ID: "act-settle", Label: kit.Msg(label)})
	return out
}

// debtQuestion is a debt that waits for a person, with what it was asked with.
type debtQuestion struct {
	accounts.DebtRepairRow
	edit, unsynced bool
}

// question returns kernel.ErrNotFound when nobody has to decide about the debt.
func (p *page) question(ctx context.Context, accountID string) (debtQuestion, error) {
	unsynced := p.device.unsynced()
	all, err := p.area.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: unsynced})
	if err != nil {
		return debtQuestion{}, err
	}
	debts := waiting(all)
	i := slices.IndexFunc(debts, func(row accounts.DebtRepairRow) bool { return row.AccountID == accountID })
	if i < 0 {
		return debtQuestion{}, kernel.ErrNotFound
	}
	return debtQuestion{debts[i], all.CanEdit, unsynced}, nil
}

// way is an answer, and the balance it leads to.
type way struct {
	// word is the part of the copy keys that belongs to the answer.
	word    string
	reading accounts.DebtReading
	balance money.Money
	// whole is the balance with the entries dated ahead, for the check before saving.
	whole money.Money
}

func (q debtQuestion) ways() []way {
	if q.State == accounts.DebtLeft {
		return []way{{"left", accounts.DebtUndecided, q.After, q.Full.After}}
	}
	var out []way
	if q.Shown != nil {
		word := "shown"
		if !q.On.IsZero() {
			// The entry came after the correction, or is doubted since. By now it counts the other way.
			word = "before"
		}
		out = append(out, way{word, accounts.DebtAsShown, *q.Shown, *q.Full.Shown})
	}
	if q.Typed != nil {
		word := "typed"
		if q.State == accounts.DebtWaits {
			word = "alone"
		}
		out = append(out, way{word, accounts.DebtAsTyped, *q.Typed, *q.Full.Typed})
	}
	return out
}

// settling is the drawer in which a person says how the entries of a debt were meant.
type settling struct {
	page   *page
	now    rx.Getter[debtQuestion]
	asking *rx.Signal[bool]
	// chosen is what the last question is about, with the balances that were on the screen then.
	chosen *rx.Signal[choice]
}

type choice struct {
	way
	id, account string
	before      money.Money
	unsynced    bool
}

func (p *page) settling(ctx context.Context) h.Node {
	open := p.follow(ctx)
	s := &settling{page: p, now: func(t *rx.Track) debtQuestion { return open(t).question }, asking: rx.New(false), chosen: rx.New(choice{})}
	return h.Fragment(widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return quiet(func(t *rx.Track) string { return s.now(t).why(ctx) }) },
		s.entries,
		s.purchases,
		s.answers,
		s.elsewhere,
	}}), s.confirm(ctx))
}

// why says why there is a question. When no answer is possible yet, the kernel's own words say what
// has to be put right first.
func (q debtQuestion) why(ctx context.Context) string {
	account := design.Named("account", q.Account)
	switch {
	case q.State == accounts.DebtWaits || len(q.ways()) == 0:
		problem := kernel.Problem{Code: q.Question}
		if q.Question == accounts.ProblemDebtStatement {
			problem.Args = []any{q.Account, q.Statement}
		}
		return design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{problem}})
	case q.State == accounts.DebtLeft:
		return i18n.T(ctx, "web.accounts.settle.why.left", account)
	case len(q.Open) == 0:
		return i18n.T(ctx, "web.accounts.settle.why.checked", account)
	}
	return i18n.T(ctx, "web.accounts.settle.why", account)
}

// entries are the ones in question. Their amounts have no sign, because that is what nobody knows: the
// line below says what is written there.
func (s *settling) entries(ctx context.Context) h.Node {
	return s.list("web.accounts.settle.entries", func(q debtQuestion) []accounts.StatementRow {
		if q.State == accounts.DebtWaits {
			return q.Alone
		}
		return q.Open
	})
}

// purchases count as such with either answer, unless another device knows better. A debt that only waits
// for that has them as the entries in question.
func (s *settling) purchases(ctx context.Context) h.Node {
	return s.list("web.accounts.settle.purchases", func(q debtQuestion) []accounts.StatementRow {
		if q.State == accounts.DebtWaits {
			return nil
		}
		return q.Alone
	})
}

func (s *settling) list(title string, pick func(debtQuestion) []accounts.StatementRow) h.Node {
	rows := func(t *rx.Track) []accounts.StatementRow { return pick(s.now(t)) }
	return h.If(func(t *rx.Track) bool { return len(rows(t)) > 0 }, func(ctx context.Context) h.Node {
		label := kit.Msg(title)
		return design.Rows(ctx, design.RowsOpts{Label: label, Title: label, Plain: true, Limit: 5, Rows: func(t *rx.Track) []design.Row {
			found := rows(t)
			out := make([]design.Row, len(found))
			for i, entry := range found {
				out[i] = s.entry(ctx, entry)
			}
			return out
		}})
	})
}

func (s *settling) entry(ctx context.Context, entry accounts.StatementRow) design.Row {
	name, written := entry.Payee, "web.accounts.settle.in"
	if name == "" {
		name = entry.Description
	}
	if name == "" {
		name = i18n.T(ctx, "web.accounts.match.unnamed")
	}
	if entry.Amount.IsNegative() {
		written = "web.accounts.settle.out"
	}
	return design.Row{
		ID: entry.ID, Title: name, Href: pageOf("/transactions", design.OpenKey, entry.ID), Total: &kernel.Total{Amount: entry.Amount.Abs()},
		Facts: []design.Fact{{Text: design.Day(ctx, entry.Day, s.page.today())}, {Text: i18n.T(ctx, written)}},
	}
}

// debtShape is what the answers are drawn anew for.
type debtShape struct {
	shown, typed, before money.Money
	hasShown, hasTyped   bool
	edit, late           bool
	state                accounts.DebtState
}

func (q debtQuestion) shape() debtShape {
	out := debtShape{before: q.Before, edit: q.edit, late: !q.On.IsZero(), state: q.State}
	if q.State == accounts.DebtLeft {
		out.typed = q.After
	}
	if q.Shown != nil {
		out.shown, out.hasShown = *q.Shown, true
	}
	if q.Typed != nil {
		out.typed, out.hasTyped = *q.Typed, true
	}
	return out
}

// answers are the ways to settle the debt, each with what it does to the balance. None is chosen
// beforehand, and who may only look sees them without buttons.
func (s *settling) answers(ctx context.Context) h.Node {
	return h.Key(func(t *rx.Track) debtShape { return s.now(t).shape() }, func(ctx context.Context, _ debtShape) h.Node {
		q := s.now(rx.Untracked())
		ways := q.ways()
		if len(ways) == 0 {
			return h.Fragment()
		}
		var items []func(context.Context) h.Node
		say := func(key string) {
			items = append(items, func(context.Context) h.Node { return quiet(kit.Msg(key).Getter(ctx)) })
		}
		for _, w := range ways {
			items = append(items, s.answer(q, w))
		}
		if q.State == accounts.DebtAsks && len(ways) == 1 {
			say("web.accounts.settle.only")
		}
		if !q.edit {
			say("web.accounts.settle.viewer")
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: items})
	})
}

func (s *settling) answer(q debtQuestion, w way) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node { return quiet(rx.Const(q.effect(ctx, w))) }}
		if q.edit {
			items = append(items, func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "settle-" + w.word, Disabled: s.page.do.IsBusy}, Variant: kit.Outline,
					Label: kit.Msg("web.accounts.settle."+w.word+".use", i18n.Str("balance", owed(ctx, w.balance))),
					OnClick: func() {
						s.chosen.Set(choice{way: w, id: q.AccountID, account: q.Account, before: q.Before, unsynced: q.unsynced})
						s.asking.Set(true)
					},
				}))
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: items})
	}
}

// effect says in words what an answer means and what becomes of the balance.
func (q debtQuestion) effect(ctx context.Context, w way) string {
	key := "web.accounts.settle.becomes"
	switch {
	case w.balance == q.Before:
		key = "web.accounts.settle.stays"
	case w.word == "shown":
		key = "web.accounts.settle.certain" // the entries in question change nothing, others do
	}
	return i18n.T(ctx, "web.accounts.settle."+w.word) + " " +
		i18n.T(ctx, key, i18n.Str("before", owed(ctx, q.Before)), i18n.Str("after", owed(ctx, w.balance)))
}

// owed writes the balance of a debt without a minus: "$495 owed".
func owed(ctx context.Context, balance money.Money) string {
	key := "web.accounts.settle.owed"
	switch {
	case balance.IsZero():
		key = "web.accounts.settle.nothing"
	case balance.IsPositive():
		key = "web.accounts.settle.credit"
	}
	return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(balance.Abs())))
}

// elsewhere leads to what has to be put right first, when no answer is possible.
func (s *settling) elsewhere(ctx context.Context) h.Node {
	stuck := func(t *rx.Track) string {
		if q := s.now(t); q.AccountID != "" && len(q.ways()) == 0 {
			return q.Question
		}
		return ""
	}
	return h.Key(stuck, func(ctx context.Context, code string) h.Node {
		q := s.now(rx.Untracked())
		action := widgets.Action{ID: "transactions", Label: kit.Msg("web.accounts.transactions"), Href: pageOf("/transactions", accountKey, q.AccountID)}
		switch {
		case code == "":
			return h.Fragment()
		case code == accounts.ProblemDebtStatement && q.edit:
			action = s.page.inPlace(panel{verb: matchVerb, id: q.AccountID}, widgets.Action{ID: "statements", Label: kit.Msg("web.accounts.settle.statements")})
		}
		return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "settle-" + action.ID}, Label: action.Label, Href: action.Href, OnClick: action.OnClick, Variant: kit.Outline}))
	})
}

// confirm asks once more, because after the next entry on the debt nothing takes the answer back but the copy.
func (s *settling) confirm(ctx context.Context) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{ID: "settle"}, Open: s.asking, Dismissible: true,
		Title: kit.Msg("web.accounts.settle.sure"),
		Text: kit.Fn(func(t *rx.Track) string {
			c, key := s.chosen.Get(t), "web.accounts.settle.sure.becomes"
			if c.balance == c.before {
				key = "web.accounts.settle.sure.stays"
			}
			return i18n.T(ctx, key, design.Named("account", c.account), i18n.Str("before", owed(ctx, c.before)), i18n.Str("after", owed(ctx, c.balance))) +
				" " + i18n.T(ctx, "web.accounts.settle.sure.more")
		}),
		Actions: []widgets.Action{
			{ID: "cancel", Label: kit.Msg("web.cancel"), Variant: kit.Ghost},
			{ID: "confirm", Label: kit.Msg("web.accounts.settle.do"), OnClick: func() { s.settle(ctx) }},
		},
	}})
}

func (s *settling) settle(ctx context.Context) {
	c := s.chosen.Peek()
	s.page.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return s.page.settle(ctx, c) },
		Done: kit.Msg("web.accounts.settle.done", design.Named("account", c.account), i18n.Str("after", owed(ctx, c.balance))),
		Then: func(kernel.Receipt) {
			s.page.settledID.Set(c.id)
			s.page.close()
		},
	})
}

// leadToAnswer moves the focus to what the page says first once a debt is settled. The drawer gives it back
// to the button that asked about the debt, and that one leaves when the page has read again.
func (p *page) leadToAnswer(ctx context.Context) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		done, open := p.settledID.Get(t), p.asked(t).open()
		s, _ := p.data.Get(t)
		if done == "" || open || slices.ContainsFunc(s.debts, func(row accounts.DebtRepairRow) bool { return row.AccountID == done }) {
			return
		}
		rx.After(ctx, 0, func() { // the drawer leaves first
			p.settledID.Set("")
			if !p.around.Closest("body").Find(":focus").IsConnected() {
				p.around.Closest("[data-page]").Find("[data-answer]").Focus()
			}
		})
	})
}

// settle keeps a copy and then gives the debt the sign every other account has. Without a copy nothing
// changes. It is settings.CopyDebts also for an entry that came late: the app drops settings.CopyLateDebts
// for the next one it makes by itself, and with later entries this copy is the only way to change one's mind. The copy stays
// when the change is refused, because it can have taken the place of an earlier one that is the same.
func (p *page) settle(ctx context.Context, c choice) (kernel.Receipt, error) {
	noCopy := &kernel.InvalidError{Problems: []kernel.Problem{{Field: "copy", Code: accounts.ProblemNoCopy}}}
	if p.device.Copies == nil {
		return kernel.Receipt{}, noCopy
	}
	kept, err := p.device.Copies.KeepCopy(ctx, settings.CopyDebts)
	switch {
	case errors.Is(err, kernel.ErrConflict):
		return kernel.Receipt{}, err
	case err != nil:
		slog.ErrorContext(ctx, "no copy, so the debt was not settled", "err", err)
		return kernel.Receipt{}, noCopy
	}
	return p.area.RepairDebt(ctx, c.id, accounts.DebtRepair{Copy: kept.ID, Reading: c.reading, Expected: &c.whole, Unsynced: c.unsynced})
}

// settled is shown for a debt nobody has to decide about, such as one that was settled on another device.
func (p *page) settled(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Msg("web.accounts.settle.none"), Text: kit.Msg("web.accounts.settle.none.text"),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close}},
	})
}

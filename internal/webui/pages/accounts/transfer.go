// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// move is the form for moving money.
type move struct {
	From, To              string
	Amount, Received, Fee *money.Money
	Day                   time.Time
	PaysBill              bool
	Note                  string
}

// moving is a move in a form that can be compared, to ask the kernel what it would do.
type moving struct {
	from, to              string
	amount, received, fee money.Money
	day                   time.Time
}

func (m move) moving() moving {
	if m.From == "" || m.To == "" || m.Amount == nil {
		return moving{}
	}
	out := moving{from: m.From, to: m.To, amount: *m.Amount, day: m.Day}
	if m.Received != nil {
		out.received = *m.Received
	}
	if m.Fee != nil {
		out.fee = *m.Fee
	}
	return out
}

// effect is what a move would do, or nothing when it cannot be made as it is.
type effect struct {
	asked  moving
	change *accounts.TransferPreview
}

// ends are the two accounts of a move, and pair what the kernel knows about them together.
type ends struct{ from, to string }

type pair struct {
	ends ends
	accounts.TransferForm
}

// transfer is the open form with what the kernel says about it.
type transfer struct {
	page           *page
	choices        []accounts.TransferChoice
	now            *rx.Signal[move]
	pair           *design.Data[pair]
	effect         *design.Data[effect]
	initialEnds    ends
	initialForm    accounts.TransferForm
	initialMoving  moving
	initialPreview *accounts.TransferPreview
}

// startOf is a move with what the address says about it. Another page can fill in the amount and the
// day; what cannot be read is left for the person to say.
func startOf(open record, today time.Time) move {
	at := open.panel
	out := move{From: at.from, To: at.to, Day: today, PaysBill: !at.extra}
	if day, err := time.Parse(time.DateOnly, at.day); err == nil {
		out.Day = day
	}
	code := cmp.Or(currencyIn(open.transfer.Accounts, at.from), currencyIn(open.transfer.Accounts, at.to))
	if minor, err := money.ParseMinor(at.amount, currency.Decimals(code)); err == nil && code != "" && minor > 0 {
		out.Amount = &money.Money{Amount: minor, Currency: code}
	}
	if out.From == "" && out.To != "" && code != "" {
		needs := money.Zero(code)
		if out.Amount != nil {
			needs = *out.Amount
		}
		source := open.transfer.SourceFor(out.To, needs)
		out.From = source.AccountID
		if out.From != "" && out.Amount != nil {
			out.Amount = &source.Sends
		}
	}
	return out
}

func (p *page) transferring(ctx context.Context, open record) h.Node {
	if have := len(open.transfer.Accounts); have < 2 {
		title, text := kit.Msg("web.accounts.move.alone"), kit.Msg("web.accounts.move.alone.text")
		if have == 0 {
			title, text = kit.Msg("web.accounts.move.none"), kit.Msg("web.accounts.move.none.text")
		}
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: title, Text: text,
			Actions: []widgets.Action{{ID: "add", Label: kit.Msg("web.accounts.add"), Variant: kit.Primary, OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}},
		})
	}
	start := startOf(open, p.today())
	f := &transfer{
		page: p, choices: open.transfer.Accounts,
		now: rx.NewEqual(start, func(a, b move) bool {
			return a.moving() == b.moving() && a.From == b.From && a.To == b.To && a.Day.Equal(b.Day)
		}),
		initialEnds:    ends{start.From, start.To},
		initialForm:    open.transfer,
		initialMoving:  start.moving(),
		initialPreview: open.transferPreview,
	}
	f.pair = design.ReadBy(ctx, func(t *rx.Track) ends { now := f.now.Get(t); return ends{now.From, now.To} }, func(ctx context.Context, asked ends) (pair, error) {
		form, err := p.area.TransferForm(ctx, asked.from, asked.to)
		return pair{asked, form}, err
	})
	f.effect = design.ReadBy(ctx, func(t *rx.Track) moving { return f.now.Get(t).moving() }, f.ask)
	id, done := kernel.NewID(), rx.NewEqual(kit.Msg("web.accounts.move.done"), nil)
	return design.Editor(ctx, design.EditorOpts[move]{
		Initial: start, Close: p.back, SaveLabel: kit.Msg("web.accounts.transfer"), Saved: kit.Fn(func(t *rx.Track) string { return done.Get(t).Getter(ctx)(t) }),
		Save: func(ctx context.Context, m move) (kernel.Receipt, error) {
			t := m.moving().transfer()
			t.ID, t.Source, t.Description, t.Shown = id, accounts.ByHand, m.Note, f.shown(rx.Untracked())
			t.FromAccountID, t.ToAccountID, t.Day = m.From, m.To, m.Day
			if t.Description == "" {
				t.Description = i18n.T(ctx, "web.accounts.move.entry")
			}
			if bill := f.bill(rx.Untracked()); bill != nil && m.PaysBill {
				t.Bill = &bill.BillDue
			}
			moved, err := p.area.Transfer(ctx, t)
			if t.Shown != nil && t.Shown.Later { // nothing has moved yet
				done.Set(kit.Msg("web.accounts.move.planned", i18n.Str("when", design.OnDay(ctx, t.Shown.Day, f.page.today()))))
			}
			return moved.Receipt, err
		},
		Fields: func(model *validate.TypedForm[move]) []widgets.FormField[move] {
			return f.fields(ctx, model)
		},
		Shown: func(model *validate.TypedForm[move], _ []widgets.FormField[move]) {
			rx.WatchSync(ctx, func(t *rx.Track) { f.now.Set(model.Value(t)) })
		},
	})
}

func (m moving) transfer() accounts.Transfer {
	out := accounts.Transfer{FromAccountID: m.from, ToAccountID: m.to, Amount: m.amount, Day: m.day}
	if m.received != (money.Money{}) {
		out.Received = &m.received
	}
	if m.fee != (money.Money{}) {
		out.Fee = &m.fee
	}
	return out
}

func (f *transfer) ask(ctx context.Context, asked moving) (effect, error) {
	if asked == (moving{}) {
		return effect{}, nil
	}
	change, err := f.page.area.PreviewTransfer(ctx, asked.transfer())
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) || errors.Is(err, kernel.ErrNotFound) {
		return effect{asked: asked}, nil // the form says what is wrong when it is saved
	}
	return effect{asked, &change}, err
}

// shown is what the move does, or nil while the kernel has not answered what the form says now. No
// figure on the screen may belong to another amount.
func (f *transfer) shown(t *rx.Track) *accounts.TransferPreview {
	want := f.now.Get(t).moving()
	if now, ok := f.effect.Get(t); ok && now.asked == want {
		return now.change
	}
	if want != (moving{}) && want == f.initialMoving {
		return f.initialPreview
	}
	return nil
}

func (f *transfer) formFor(t *rx.Track, want ends) (accounts.TransferForm, bool) {
	if known, ok := f.pair.Get(t); ok && known.ends == want {
		return known.TransferForm, true
	}
	if want == f.initialEnds {
		return f.initialForm, true
	}
	return accounts.TransferForm{}, false
}

// bill is the one that the move pays on its day, or nil.
func (f *transfer) bill(t *rx.Track) *accounts.TransferBill {
	now := f.now.Get(t)
	if known, ok := f.formFor(t, ends{now.From, now.To}); ok && known.Bill != nil && known.Bill.PaidBy(now.Day) {
		return known.Bill
	}
	return nil
}

// left is what is still to be paid of the bill after the move, and zero when the move pays it, when there
// is no bill or while the kernel has not answered.
func (f *transfer) left(t *rx.Track) money.Money {
	if bill, change := f.bill(t), f.shown(t); bill != nil && change != nil {
		return bill.LeftAfter(f.now.Get(t).moving().amount, change.Arrives)
	}
	return money.Money{}
}

// currency is that of an account, or "" while none is chosen.
func (f *transfer) currency(accountID string) string { return currencyIn(f.choices, accountID) }

func (f *transfer) fields(ctx context.Context, model *validate.TypedForm[move]) []widgets.FormField[move] {
	from := func(m move) string { return f.currency(m.From) }
	same := func(t *rx.Track, _ func(string) string) bool {
		now := f.now.Get(t)
		here, there := f.currency(now.From), f.currency(now.To)
		return here == "" || there == "" || here == there
	}
	names := accountOptions(ctx, f.choices)
	out := []widgets.FormField[move]{
		design.ChoiceInput(model, widgets.Field{Name: "from", Label: kit.Msg("web.accounts.move.from"), Help: f.nowhere(ctx), Required: true},
			func(m move) string { return m.From }, func(m *move, v string) { m.From = v }, names),
		design.ChoiceInput(model, widgets.Field{Name: "to", Label: kit.Msg("web.accounts.move.to"), Required: true},
			func(m move) string { return m.To }, func(m *move, v string) { m.To = v }, names),
		design.AccountAmountInput(model, widgets.Field{Name: "amount", Label: kit.Msg("web.accounts.move.amount"), Required: true},
			func(m move) *money.Money { return m.Amount }, func(m *move, v *money.Money) { m.Amount = v },
			func(m move) string { return cmp.Or(f.currency(m.From), f.currency(m.To)) }),
		design.AccountAmountInput(model, widgets.Field{Name: "received", Label: kit.Msg("web.accounts.move.received"), Help: f.rate(ctx), Hidden: same},
			func(m move) *money.Money { return m.Received }, func(m *move, v *money.Money) { m.Received = v }, func(m move) string { return f.currency(m.To) }),
		design.DayInput(model, widgets.Field{Name: "day", Label: kit.Msg("web.accounts.move.day"), Required: true},
			func(m move) time.Time { return m.Day }, func(m *move, v time.Time) { m.Day = v }),
		design.SwitchInput(model, widgets.Field{Name: "bill", Label: kit.Fn(func(t *rx.Track) string {
			if bill := f.bill(t); bill != nil {
				return i18n.T(ctx, "web.accounts.move.bill", i18n.Str("day", design.Day(ctx, bill.Day, f.page.today())))
			}
			return ""
		}), Hidden: func(t *rx.Track, _ func(string) string) bool { return f.bill(t) == nil || !f.left(t).IsZero() }},
			func(m move) bool { return m.PaysBill }, func(m *move, v bool) { m.PaysBill = v }),
	}
	// What the move does stands above the rare choices, where nobody has to look for it.
	out = append(out, f.effects(ctx)...)
	return append(out, design.Fold(kit.Msg("web.accounts.form.more"),
		design.AmountInput(model, widgets.Field{Name: "fee", Label: kit.Msg("web.accounts.move.fee")},
			func(m move) *money.Money { return m.Fee }, func(m *move, v *money.Money) { m.Fee = v }, from),
		design.TextInput(model, widgets.Field{Name: "note", Label: kit.Msg("web.accounts.move.note")},
			func(m move) string { return m.Note }, func(m *move, v string) { m.Note = v }))...)
}

// effects say what both accounts hold after the move.
func (f *transfer) effects(ctx context.Context) []widgets.FormField[move] {
	after := func(name string, side func(*accounts.TransferPreview) accounts.TransferSide) widgets.FormField[move] {
		return preview[move](name, func(t *rx.Track) string {
			if change := f.shown(t); change != nil {
				return becomes(ctx, side(change))
			}
			return ""
		})
	}
	return []widgets.FormField[move]{
		preview[move]("bill-left", func(t *rx.Track) string {
			left := f.left(t)
			if left.IsZero() {
				return ""
			}
			return i18n.T(ctx, "web.accounts.move.bill.left", i18n.Str("amount", design.AmountText(left)), i18n.Str("day", design.Day(ctx, f.bill(t).Day, f.page.today())))
		}),
		preview[move]("later", func(t *rx.Track) string {
			if change := f.shown(t); change != nil && change.Later {
				return i18n.T(ctx, "web.accounts.move.later", i18n.Str("day", design.Day(ctx, change.Day, f.page.today())))
			}
			return ""
		}),
		after("after-from", func(change *accounts.TransferPreview) accounts.TransferSide { return change.From }),
		after("after-to", func(change *accounts.TransferPreview) accounts.TransferSide { return change.To }),
		preview[move]("loan-charges", func(t *rx.Track) string {
			if change := f.shown(t); change != nil {
				return loanCharges(ctx, change.To)
			}
			return ""
		}),
	}
}

// nowhere says why no account is chosen to take the money from: none of those for cash has as much. It says nothing when
// one of them has a currency without a rate, because that one may.
func (f *transfer) nowhere(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		now := f.now.Get(t)
		if now.From != "" || now.To == "" || now.Amount == nil || !f.initialForm.NobodyHas(now.To, *now.Amount) {
			return ""
		}
		return i18n.T(ctx, "web.accounts.move.nowhere", i18n.Str("amount", design.AmountText(*now.Amount)))
	})
}

// rate says what arrives when nobody fills it in.
func (f *transfer) rate(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		if change := f.shown(t); change != nil && change.Converted {
			return i18n.T(ctx, "web.accounts.move.rate", i18n.Str("amount", design.AmountText(change.Arrives)))
		}
		if now := f.now.Get(t); now.Received == nil {
			if known, ok := f.formFor(t, ends{now.From, now.To}); ok && !known.Rated {
				return i18n.T(ctx, "web.accounts.move.unrated")
			}
		}
		return ""
	})
}

// becomes says what one account holds before and after. What is owed or in your favor on a debt is
// said in words, not with a minus.
func becomes(ctx context.Context, side accounts.TransferSide) string {
	key, before, after := "web.accounts.move.after", side.Before, side.After
	if side.Debt {
		before, after = absMoney(before), absMoney(after)
		beforeSide, afterSide := accounts.DebtSideOf(side.Before), accounts.DebtSideOf(side.After)
		switch {
		case side.Owing:
			key = "web.accounts.move.debt"
		case beforeSide == accounts.StillOwed && afterSide == accounts.PaidTooMuch:
			key = "web.accounts.move.debt.toFavor"
		case beforeSide == accounts.PaidTooMuch && afterSide == accounts.StillOwed:
			key = "web.accounts.move.debt.toOwed"
		default:
			key = "web.accounts.move.debt.favor"
		}
	}
	return i18n.T(ctx, key, design.Named("account", accountName(ctx, side.Account)), i18n.Str("before", design.AmountText(before)), i18n.Str("after", design.AmountText(after)))
}

// loanCharges explains any interest or taxes and insurance booked on a loan alongside the payment.
func loanCharges(ctx context.Context, side accounts.TransferSide) string {
	hasInterest, hasIncluded := side.Interest.IsPositive(), side.Included.IsPositive()
	switch {
	case hasInterest && hasIncluded:
		return i18n.T(ctx, "web.accounts.move.interestAndIncluded",
			i18n.Str("interest", design.AmountText(side.Interest)),
			i18n.Str("included", design.AmountText(side.Included)))
	case hasInterest:
		return i18n.T(ctx, "web.accounts.move.interest", i18n.Str("interest", design.AmountText(side.Interest)))
	case hasIncluded:
		return i18n.T(ctx, "web.accounts.move.included", i18n.Str("included", design.AmountText(side.Included)))
	}
	return ""
}

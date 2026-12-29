// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// balances is a check of the lines against the statement, as it is kept. Amounts are money in the
// account, so a debt is below zero.
type balances struct {
	Start *int64    `json:"start,omitempty"`
	End   *int64    `json:"end,omitempty"`
	Off   *int64    `json:"off,omitempty"`
	From  time.Time `json:"from,omitzero"`
	To    time.Time `json:"to,omitzero"`
	Line  int       `json:"line,omitempty"`
}

// step is a line with the balance written beside it.
type step struct {
	number int
	statement.Step
}

// firstBreak returns the number of the first line that does not follow from the one before, and how many
// such lines there are. 0 means that the balances add up.
func firstBreak(steps []step) (number, breaks int) {
	plain := make([]statement.Step, len(steps))
	for i, s := range steps {
		plain[i] = s.Step
	}
	first, breaks := statement.Breaks(plain)
	if first == 0 {
		return 0, 0
	}
	return steps[first-1].number, breaks
}

// running finds the balances a file writes beside its lines. A file may begin with its newest line,
// and one of a debt may write what is owed without a minus, so of the ways to read it the one that
// adds up best is taken.
func (c compared) running() (steps []step, line int) {
	var plain []step
	for _, v := range c.verdicts {
		if amount, ok := c.effect(v); ok && v.line.Number > 0 && v.said.HasBalance {
			plain = append(plain, step{v.line.Number, statement.Step{Amount: amount, Balance: v.said.Balance}})
		}
	}
	if len(plain) == 0 {
		return nil, 0
	}
	reversed := slices.Clone(plain)
	slices.Reverse(reversed)
	ways := [][]step{plain, reversed}
	if c.account.IsLiability() {
		if neg, ok := owed(plain); ok {
			ways = append(ways, neg)
		}
		if neg, ok := owed(reversed); ok {
			ways = append(ways, neg)
		}
	}
	fewest := -1
	for _, way := range ways {
		if number, breaks := firstBreak(way); fewest < 0 || breaks < fewest {
			steps, line, fewest = way, number, breaks
		}
	}
	return steps, line
}

func owed(steps []step) ([]step, bool) {
	out := slices.Clone(steps)
	for i := range out {
		neg, err := money.Neg(out[i].Balance)
		if err != nil {
			return nil, false
		}
		out[i].Balance = neg
	}
	return out, true
}

// balances compares the lines that belong to the account with what the statement says. It is nil when
// no balance is known.
func (c compared) balances(in *imported) *balances {
	if in.Kind != Statement {
		return nil
	}
	read := func(raw string) *int64 {
		if !c.known {
			return nil
		}
		return in.written(raw, c.account, c.said.reading.Decimal, c.world.units.Decimals(c.account.Currency))
	}
	out := balances{Start: in.stated(cmp.Or(in.Start, read(in.StartRaw)), c.account), End: in.stated(cmp.Or(in.End, read(in.EndRaw)), c.account)}
	steps, line := c.running()
	out.Line = line
	if len(steps) > 0 {
		if start, err := money.Sub(steps[0].Balance, steps[0].Amount); err == nil && out.Start == nil {
			out.Start = &start
		}
		if out.End == nil {
			out.End = &steps[len(steps)-1].Balance
		}
	}
	if out.Start == nil && out.End == nil {
		return nil
	}
	out.From, out.To = c.period(in)
	if out.Start != nil && out.End != nil {
		var amounts []int64
		for _, v := range c.verdicts {
			if amount, ok := c.effect(v); ok && (v.state == StateNew || v.state == StateHere) {
				amounts = append(amounts, amount)
			}
		}
		if miss, err := statement.Off(*out.Start, *out.End, amounts); err == nil {
			out.Off = &miss
		}
	}
	return &out
}

// statedIn returns the currency of the balances that a statement gives, when it is another one than that of its
// account. They say nothing about the balance of the account then.
func (h head) statedIn(account domain.Account) string {
	if account.ID == "" {
		return ""
	}
	if h.Currency != "" && h.Currency != account.Currency {
		return h.Currency
	}
	for _, mark := range currency.Marks(h.StartRaw + "\n" + h.EndRaw) {
		if !currency.Fits(mark, account.Currency) {
			return cmp.Or(currency.Named(mark), mark)
		}
	}
	return ""
}

// unchecked says that the balances of a statement were not compared, when it gives some and that is why.
func (h head) unchecked(account domain.Account) *kernel.Notice {
	stated := h.statedIn(account)
	if h.Kind != Statement || h.StartRaw == "" && h.EndRaw == "" || stated == "" {
		return nil
	}
	return &kernel.Notice{Code: NoticeNotCompared, Args: []any{stated, account.Currency}}
}

// written reads a balance as the file writes it. How many decimals it has is known once there is an account. A
// printed statement writes it like its amounts, and any other file in one way only.
func (in *imported) written(raw string, account domain.Account, mark rune, decimals int) *int64 {
	if raw == "" || in.statedIn(account) != "" {
		return nil
	}
	if !in.Bank && in.ReadBy == "" {
		if minor, ok := (statement.Source{}).Amount(raw, mark, decimals); ok {
			return &minor
		}
		return nil
	}
	minor, err := ofx.ParseAmount(raw, decimals)
	if err != nil {
		return nil
	}
	return &minor
}

// stated returns a balance of the statement as money in the account.
func (in *imported) stated(minor *int64, account domain.Account) *int64 {
	if minor == nil || !in.Printed || !account.IsLiability() {
		return minor
	}
	owed, err := money.Neg(*minor)
	if err != nil {
		return nil
	}
	return &owed
}

// check is balances for a page, also while the account is not known.
func (c compared) check(in *imported) *Check {
	account := c.account
	account.Currency = c.said.code
	return c.balances(in).check(account)
}

// check returns the check for a page. For a debt the balances are what is owed.
func (b *balances) check(account domain.Account) *Check {
	if b == nil {
		return nil
	}
	out := &Check{From: b.From, To: b.To, Line: b.Line}
	shown := func(minor *int64, turn bool) *money.Money {
		if minor == nil {
			return nil
		}
		m := money.New(*minor, account.Currency)
		if turn {
			var err error
			if m, err = m.NegChecked(); err != nil {
				return nil
			}
		}
		return &m
	}
	out.Start, out.End = shown(b.Start, account.IsLiability()), shown(b.End, account.IsLiability())
	out.Off = shown(b.Off, false)
	return out
}

// period returns the days a file covers: those of the statement, else of its first and last line. A
// file that ends too early does not cover the days it was meant for.
func (c compared) period(in *imported) (from, to time.Time) {
	begin, until := in.Begin, in.Until
	if in.Cut {
		begin, until = time.Time{}, time.Time{}
	}
	from, to = begin, until
	for _, v := range c.verdicts {
		if d := v.said.Day; !d.IsZero() && v.state != StateNeed {
			if begin.IsZero() && (from.IsZero() || d.Before(from)) {
				from = d
			}
			if until.IsZero() && d.After(to) {
				to = d
			}
		}
	}
	return from, to
}

// sums says what adding would do to the account.
func (c compared) sums() Sums {
	code := cmp.Or(c.account.Currency, c.said.code, c.world.base)
	out := Sums{Flow: Flow{In: money.Zero(code), Out: money.Zero(code)}}
	rows := slices.Clone(c.world.all)
	for _, v := range c.verdicts {
		if v.state == StateNew {
			rows = append(rows, v.plan)
		}
		if v.amends != nil {
			at := slices.IndexFunc(rows, func(t domain.Transaction) bool { return t.ID == v.amends.ID })
			rows[at].Amount.Amount = v.booked
		}
		if v.back != nil && v.back.answer == TakeOut {
			rows = slices.DeleteFunc(rows, func(t domain.Transaction) bool { return t.ID == v.back.payment.ID })
		}
	}
	own, others, err := c.flows(code)
	if err != nil {
		return out
	}
	out.Flow, out.Others = own, others
	if !c.known {
		return out
	}
	followed, err := provisional.Follow(c.account, c.world.all, rows)
	if err != nil {
		return out
	}
	rows = provisional.Kept(rows, followed)
	before, errBefore := ledger.BalanceThrough(c.account, c.world.all, c.world.today)
	after, errAfter := ledger.BalanceThrough(c.account, rows, c.world.today)
	if errBefore != nil || errAfter != nil {
		return out
	}
	if sign := c.account.InflowSign(); c.account.IsLiability() {
		out.Debt = true
		owedBefore, errBefore := before.Mul(-sign)
		owedAfter, errAfter := after.Mul(-sign)
		if out.Owed = errBefore == nil && errAfter == nil && !owedBefore.IsNegative() && !owedAfter.IsNegative(); out.Owed {
			before, after = owedBefore, owedAfter
		} else if sign < 0 {
			var err error
			if before, err = before.NegChecked(); err != nil {
				return out
			}
			if after, err = after.NegChecked(); err != nil {
				return out
			}
		}
	}
	out.Before, out.After = &before, &after
	return out
}

// DebtMove describes how a debt's balance changes across Before and After.
type DebtMove string

const (
	// NotDebt means the account is not a debt or its balances are unknown.
	NotDebt DebtMove = ""
	// MoveOwed stays owed (or zero to owed, owed to zero).
	MoveOwed DebtMove = "owe"
	// MoveFavor stays in favor (or zero to favor, favor to zero).
	MoveFavor DebtMove = "favor"
	// MoveToFavor crosses from owed to in favor.
	MoveToFavor DebtMove = "toFavor"
	// MoveToOwed crosses from in favor to owed.
	MoveToOwed DebtMove = "toOwed"
)

// DebtMove says how a debt moves between Before and After.
func (s Sums) DebtMove() DebtMove {
	if s.Before == nil || s.After == nil {
		return NotDebt
	}
	if s.Owed {
		return MoveOwed
	}
	if !s.Debt {
		return NotDebt
	}
	switch {
	case s.Before.IsNegative() && s.After.IsPositive():
		return MoveToFavor
	case s.Before.IsPositive() && s.After.IsNegative():
		return MoveToOwed
	default:
		return MoveFavor
	}
}

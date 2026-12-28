// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountselect"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/quickline"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func (s service) Read(ctx context.Context, line string) (Reading, error) {
	return query(ctx, s, func(b *books) (Reading, error) {
		draft, asks, err := b.understand(line, false, s.k.Actor().MemberID)
		if err != nil {
			return Reading{}, err
		}
		out := Reading{Amount: draft.Amount, ComesIn: draft.ComesIn, Payee: draft.Payee, Day: draft.Day, Account: b.account[draft.AccountID].Name, Problem: asks}
		if draft.Amount == nil {
			return out, nil
		}
		t, err := b.filled(draft)
		out.Category = b.category[t.CategoryID].Name
		return out, err
	})
}

func (s service) AddLine(ctx context.Context, transactionID, line string, asTyped bool) (kernel.Receipt, error) {
	return s.change(ctx, "addLine", func(tx *kernel.Tx, b *books) error {
		draft, asks, err := b.understand(line, asTyped, tx.Actor().MemberID)
		if err != nil {
			return err
		}
		if asks != nil {
			return &kernel.InvalidError{Problems: []kernel.Problem{*asks}}
		}
		draft.ID = transactionID
		return b.add(tx, draft)
	})
}

// understand reads a line such as "42 Whole Foods yesterday". A payee that is known goes to the
// account it went to the last time, and money in a currency that the line names to an account in that
// currency. With asTyped nothing but the amount is taken out of the words. A draft without an amount comes
// with what has to be asked.
func (b *books) understand(line string, asTyped bool, memberID string) (Draft, *kernel.Problem, error) {
	places, err := b.places(memberID)
	if err != nil {
		return Draft{}, nil, err
	}
	days, err := kernelread.TypedDays(b.r, memberID)
	if err != nil {
		return Draft{}, nil, err
	}
	comma, err := kernelread.DecimalComma(b.r)
	if err != nil {
		return Draft{}, nil, err
	}
	home := quickline.Household{Usual: b.account[places[""]].Currency, Codes: slices.DeleteFunc(slices.Collect(maps.Keys(places)), func(code string) bool { return code == "" }), Shop: func(name string) bool {
		_, known := b.known(name, "")
		return known
	}, Days: days, DecimalComma: comma}
	said := quickline.Read(line, b.now, asTyped, home)
	draft := Draft{Day: b.today, ComesIn: said.Way == quickline.In, Payee: said.Payee}
	if asTyped {
		draft.Payee = said.Words
	}
	if !said.Day.IsZero() {
		draft.Day = dateutil.CalendarDayUTC(said.Day)
	}
	if draft.Payee != "" {
		if known, ok := b.known(draft.Payee, said.Code); ok {
			draft.AccountID = known.AccountID
			if !asTyped {
				draft.Payee = known.Name
			}
		}
	}
	draft.AccountID = cmp.Or(draft.AccountID, places[said.Code])
	asks := b.asks(said)
	if asks == nil {
		code := cmp.Or(b.account[draft.AccountID].Currency, b.rates.Base)
		minor, err := said.Amount(b.rates.TwoDecimals, code)
		if err == nil && minor == 0 {
			err = money.ErrInvalidAmount
		}
		if asks = b.refused(err, code); asks == nil {
			draft.Amount = sized(minor, code)
		}
	}
	if !asTyped && draft.Payee != "" && draft.CategoryID == "" && draft.Amount != nil {
		filer, err := b.rulesOf()
		if err != nil {
			return Draft{}, nil, err
		}
		probe := domain.Transaction{Payee: draft.Payee, Desc: draft.Payee, Amount: draft.signed()}
		if filer.Decide(probe).By(rules.SetsCategory) == nil {
			draft.CategoryID = b.unambiguousCategory(draft.Payee, draft.ComesIn)
			draft.MoneyBack = moneyback.Marked(false, draft.ComesIn, draft.CategoryID, b.kinds)
		}
	}
	return draft, asks, nil
}

// places returns where a payment goes that says no more than its currency: to the usual account when it is in
// that currency, to the one in it that was used last, or to one that payments are made from. Under "" is the
// usual account. A currency in which only a house or a loan is kept has no place.
func (b *books) places(memberID string) (map[string]string, error) {
	usual, err := b.usualAccount(memberID)
	if err != nil {
		return nil, err
	}
	last := map[string]domain.Transaction{}
	if err := b.eachTxn(func(t *domain.Transaction) error {
		a, ok := b.account[t.AccountID]
		if ok && !a.Archived && !t.IsTransfer() && !t.IsBalanceCheckpoint() && !dateutil.CalendarDayUTC(t.Date).After(b.today) {
			if now, seen := last[a.Currency]; !seen || newestFirst(*t, now) < 0 {
				last[a.Currency] = *t
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[string]string{"": usual}
	for _, a := range b.accounts {
		if a.Archived || out[a.Currency] != "" {
			continue
		}
		same := slices.DeleteFunc(slices.Clone(b.accounts), func(other domain.Account) bool { return other.Archived || other.Currency != a.Currency })
		card := slices.IndexFunc(same, func(other domain.Account) bool { return other.Type.IsRevolving() })
		switch id := cmp.Or(last[a.Currency].AccountID, accountselect.DefaultIDAt(same, nil, "", b.today)); {
		case b.account[usual].Currency == a.Currency:
			out[a.Currency] = usual
		case id != "":
			out[a.Currency] = id
		case card >= 0:
			out[a.Currency] = same[card].ID
		}
	}
	return out, nil
}

// asks turns a doubt about a line into a question for the person.
func (b *books) asks(said quickline.Reading) *kernel.Problem {
	args := []any{said.About}
	var code string
	switch said.Doubt {
	case "":
		return nil
	case quickline.Amounts:
		code, args = ProblemAmounts, []any{b.rates.Base}
	case quickline.DayOrAmount:
		code = ProblemDayOrAmount
	case quickline.Unclear:
		code, args = ProblemSign, []any{said.About, strings.Join(said.Codes, ", "), said.Codes[0]}
	case quickline.NoSuch:
		code = ProblemNoAccountIn
	case quickline.TwoKinds:
		code = ProblemTwoCurrencies
	case quickline.Moves:
		code, args = ProblemMoves, nil
	default:
		code, args = ProblemNoAmount, nil
	}
	return &kernel.Problem{Field: "line", Code: code, Args: args}
}

// refused says why a number is no amount in a currency, or nothing when it is one.
func (b *books) refused(err error, currency string) *kernel.Problem {
	p := &kernel.Problem{Field: "line"}
	decimals := b.rates.TwoDecimals.Decimals(currency)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, money.ErrSeparators):
		p.Code = ProblemCommas
	case errors.Is(err, money.ErrOverflow):
		p.Code = ProblemTooLarge
	case !errors.Is(err, money.ErrTooPrecise):
		p.Code = ProblemAmount
	case decimals == 0:
		p.Code, p.Args = ProblemWhole, []any{currency}
	default:
		p.Code, p.Args = ProblemDecimals, []any{decimals, currency}
	}
	return p
}

// unambiguousCategory returns the sole category previously used for a payee in the given
// direction, or empty when there is no history or conflicting categories.
func (b *books) unambiguousCategory(name string, comesIn bool) string {
	want, found := strings.ToLower(b.names.Resolve(name)), ""
	conflict := false
	_ = b.eachTxn(func(t *domain.Transaction) error {
		if conflict || b.shopOf(t) != want || t.IsTransfer() || t.IsBalanceCheckpoint() || t.HasSplits() || t.Amount.IsPositive() != comesIn {
			return nil
		}
		cat := b.categoryInUse(t.CategoryID)
		if cat == "" {
			return nil
		}
		if found == "" {
			found = cat
		} else if found != cat {
			conflict = true
		}
		return nil
	})
	if conflict {
		return ""
	}
	return found
}

// known returns the payee of this name as the household dealt with it last. With a currency its account
// is the last one in that currency.
func (b *books) known(name, currency string) (Payee, bool) {
	want := strings.ToLower(b.names.Resolve(name))
	var last, paid domain.Transaction
	_ = b.eachTxn(func(t *domain.Transaction) error {
		if b.shopOf(t) != want || t.IsTransfer() || t.IsBalanceCheckpoint() {
			return nil
		}
		if last.ID == "" || newestFirst(*t, last) < 0 {
			last = *t
		}
		if a := b.account[t.AccountID]; a.Currency == currency && !a.Archived && (paid.ID == "" || newestFirst(*t, paid) < 0) {
			paid = *t
		}
		return nil
	})
	out := b.payeeAsIn(last)
	if currency != "" {
		out.AccountID = paid.AccountID
	}
	return out, last.ID != ""
}

// fromLine fills in what a draft leaves empty from what a line says.
func (b *books) fromLine(draft *Draft, line, memberID string) error {
	said, _, err := b.understand(line, false, memberID)
	if err != nil {
		return err
	}
	if draft.AccountID == "" {
		draft.AccountID = said.AccountID
	}
	if draft.Amount == nil && said.Amount != nil {
		draft.Amount, draft.ComesIn = said.Amount, said.ComesIn
	}
	draft.Payee = cmp.Or(draft.Payee, said.Payee)
	if draft.Day.IsZero() {
		draft.Day = said.Day
	}
	return nil
}

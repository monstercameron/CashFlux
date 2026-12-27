// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rapidcapture"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/smartcatview"
)

func (s service) Read(ctx context.Context, line string) (Reading, error) {
	return query(ctx, s, func(b *books) (Reading, error) {
		draft, err := b.understand(line, false, s.k.Actor().MemberID)
		if err != nil {
			return Reading{}, err
		}
		out := Reading{Amount: draft.Amount, ComesIn: draft.ComesIn, Payee: draft.Payee, Day: draft.Day, Account: b.account[draft.AccountID].Name}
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
		draft, err := b.understand(line, asTyped, tx.Actor().MemberID)
		if err != nil {
			return err
		}
		if draft.Amount == nil {
			return problem("line", ProblemNoAmount)
		}
		draft.ID = transactionID
		return b.add(tx, draft)
	})
}

// understand reads a line such as "42 Whole Foods yesterday". A payee that is known goes to the
// account it went to the last time. With asTyped nothing but the amount is taken out of the words.
func (b *books) understand(line string, asTyped bool, memberID string) (Draft, error) {
	draft := Draft{Day: b.today}
	number, words := "", ""
	if said := smartcatview.ParseSentence(line, b.now); !asTyped && !said.Transfer {
		number, words, draft.ComesIn = said.AmountMajor, said.Payee, said.Income
		if !said.Date.IsZero() {
			draft.Day = dateutil.CalendarDayUTC(said.Date)
		}
	} else if typed := rapidcapture.Parse(line); len(typed) > 0 {
		number, words = typed[0].MajorString, typed[0].Label
	}
	if draft.Payee = strings.TrimSpace(words); draft.Payee != "" {
		if known, ok := b.known(draft.Payee); ok {
			draft.AccountID = known.AccountID
			if !asTyped {
				draft.Payee = known.Name
			}
		}
	}
	if draft.AccountID == "" {
		var err error
		if draft.AccountID, err = b.usualAccount(memberID); err != nil {
			return Draft{}, err
		}
	}
	code := cmp.Or(b.account[draft.AccountID].Currency, b.rates.Base)
	if minor, err := money.ParseMinor(strings.TrimPrefix(number, "-"), b.rates.TwoDecimals.Decimals(code)); err == nil {
		draft.Amount = sized(minor, code)
	}
	if !asTyped && draft.Payee != "" && draft.CategoryID == "" && draft.Amount != nil {
		filer, err := b.rulesOf()
		if err != nil {
			return Draft{}, err
		}
		probe := domain.Transaction{Payee: draft.Payee, Desc: draft.Payee, Amount: draft.signed()}
		if filer.Decide(probe).By(rules.SetsCategory) == nil {
			draft.CategoryID = b.unambiguousCategory(draft.Payee, draft.ComesIn)
		}
	}
	return draft, nil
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

// known returns the payee of this name as the household dealt with it last.
func (b *books) known(name string) (Payee, bool) {
	want := strings.ToLower(b.names.Resolve(name))
	var last domain.Transaction
	_ = b.eachTxn(func(t *domain.Transaction) error {
		if b.shopOf(t) == want && !t.IsTransfer() && !t.IsBalanceCheckpoint() && (last.ID == "" || newestFirst(*t, last) < 0) {
			last = *t
		}
		return nil
	})
	return b.payeeAsIn(last), last.ID != ""
}

// fromLine fills in what a draft leaves empty from what a line says.
func (b *books) fromLine(draft *Draft, line, memberID string) error {
	said, err := b.understand(line, false, memberID)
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

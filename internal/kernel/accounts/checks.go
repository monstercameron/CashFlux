// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Checks are the balances to go through with the banks at hand.
type Checks struct {
	Today   time.Time
	Banks   []Bank
	CanEdit bool
}

// Bank is the accounts held in one place. Name is empty for those without one.
type Bank struct {
	Name string
	// Rows start with the balance checked longest ago.
	Rows []Check
}

// Check is one balance to confirm or correct.
type Check struct {
	AccountID string
	Name      string
	// Checked is the day it was last confirmed, or zero. Old is set when that is too long ago.
	Checked      time.Time
	Old          bool
	CheckedToday bool
	// Owed is set when Amount is owed, and BalanceUpdate.Owed says the same about what is typed.
	Owed bool
	// Debt is set for an account meant for money owed, whichever way it stands now.
	Debt bool
	// Valued is set for things that somebody has to put a value on.
	Valued bool
	// Shown is the balance to send along as BalanceUpdate.Shown, and Amount the same without its
	// sign.
	Shown  money.Money
	Amount money.Money
}

func (s service) Checks(ctx context.Context) (Checks, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Checks, error) {
		b, err := readBooks(r, s.k.Now())
		if err != nil {
			return Checks{}, err
		}
		out := Checks{Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords)}
		for _, group := range b.byBank(b.rows(b.inUse, nil)) {
			bank := Bank{Name: group.Name}
			for _, row := range group.Rows {
				account := b.accounts[row.AccountID]
				if !accountkind.Confirmable(account) || row.Amount == nil {
					continue
				}
				owned, _ := balancesheet.SideOf(account, row.Amount.Amount)
				check := Check{AccountID: row.AccountID, Name: row.Name, Checked: row.Checked, Old: row.Old,
					CheckedToday: row.Checked.Equal(b.today), Debt: account.IsLiability(), Owed: !owned,
					Valued: valued(row.Kind), Shown: *row.Amount, Amount: row.Amount.Abs()}
				bank.Rows = append(bank.Rows, check)
			}
			slices.SortStableFunc(bank.Rows, func(x, y Check) int { return x.Checked.Compare(y.Checked) })
			if len(bank.Rows) > 0 {
				out.Banks = append(out.Banks, bank)
			}
		}
		return out, nil
	})
}

// TransferForm is what the form for moving money offers.
type TransferForm struct {
	// Accounts are the ones to choose from on both sides, by kind and then by size.
	Accounts []TransferChoice
	// Bill is the next bill of the debt that is paid, or nil when there is none open.
	Bill *TransferBill
	// Rated is false when the two chosen accounts have different currencies and there is no rate
	// between them, so the amount that arrives has to be filled in.
	Rated   bool
	CanEdit bool
}

// TransferChoice is one account of a transfer.
type TransferChoice struct {
	AccountID string
	Name      string
	Bank      string
	Kind      accountkind.Kind
	// Balance is nil when it cannot be worked out. Money owed is negative.
	Balance *money.Money
}

// TransferBill is a bill a transfer can pay. BillDue goes into Transfer.Bill.
type TransferBill struct {
	BillDue
	Amount money.Money
}

func (s service) TransferForm(ctx context.Context, fromID, toID string) (TransferForm, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (TransferForm, error) {
		b, err := readBooks(r, s.k.Now())
		if err != nil {
			return TransferForm{}, err
		}
		out := TransferForm{Rated: true, CanEdit: s.k.Allows(kernel.EditRecords)}
		rows := b.rows(b.inUse, nil)
		slices.SortStableFunc(rows, func(x, y Row) int {
			return cmp.Compare(slices.Index(accountkind.All(), x.Kind), slices.Index(accountkind.All(), y.Kind))
		})
		for _, row := range rows {
			choice := TransferChoice{AccountID: row.AccountID, Name: row.Name, Bank: row.Bank, Kind: row.Kind, Balance: row.Amount}
			if account := b.accounts[row.AccountID]; transfer.CanReceive(account) {
				out.Accounts = append(out.Accounts, choice)
			}
		}
		from, sends := b.accounts[fromID]
		to, receives := b.accounts[toID]
		if sends && receives && from.Currency != to.Currency {
			_, err := b.rates.Convert(money.New(1, from.Currency), to.Currency)
			out.Rated = err == nil
		}
		if receives {
			out.Bill, err = b.nextBill(to)
		}
		return out, err
	})
}

// nextBill is the first bill of a debt that nobody paid yet.
func (b *books) nextBill(debt domain.Account) (*TransferBill, error) {
	raw, _, err := kernel.Value(b.r, kernel.Values, bills.PaidKey)
	if err != nil {
		return nil, err
	}
	paid, err := bills.IsPaid(raw)
	if err != nil {
		return nil, err
	}
	isPaid := func(bill bills.Bill) bool { return paid(bill.AccountID, bill.DueDate) }
	open := bills.FilterPaid(bills.Upcoming([]domain.Account{debt}, b.today), isPaid, b.transactions)
	if len(open) == 0 {
		return nil, nil
	}
	return &TransferBill{BillDue: BillDue{ID: open[0].AccountID, Day: open[0].DueDate}, Amount: open[0].Amount}, nil
}

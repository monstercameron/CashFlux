// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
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
		b, err := readPageBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return Checks{}, err
		}
		out := Checks{Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords)}
		for _, group := range b.byBank(b.checkRows(b.inUse)) {
			bank := Bank{Name: group.Name}
			for _, row := range group.Rows {
				account := b.accounts[row.AccountID]
				if !accountkind.Confirmable(account) || row.Amount == nil {
					continue
				}
				owned, _ := balancesheet.SideOf(account, row.Amount.Amount)
				absAmount, err := row.Amount.AbsChecked()
				if err != nil {
					return Checks{}, err
				}
				check := Check{AccountID: row.AccountID, Name: row.Name, Checked: row.Checked, Old: row.Old,
					CheckedToday: row.Checked.Equal(b.today), Debt: account.IsLiability(), Owed: !owned,
					Valued: valued(row.Kind), Shown: *row.Amount, Amount: absAmount}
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

// checkRows matches b.rows(list, nil) without computing sparklines or concerns.
func (b *books) checkRows(list []domain.Account) []Row {
	size := map[string]int64{}
	unknown := func(id string) bool { _, ok := size[id]; return !ok }
	out := make([]Row, 0, len(list))
	for _, account := range list {
		row := Row{
			AccountID: account.ID, Name: account.Name, Type: account.Type, Kind: accountkind.Of(account, b.today), Bank: b.bank(account),
			Owner: b.owner(account), LeftOut: !account.Archived && !accountkind.Counts(account), Checked: b.checked(account), Old: !account.Archived && b.old(account),
		}
		if amount, ok := b.stated(account); ok {
			row.Amount = &amount
			row.InFavor = account.IsLiability() && amount.IsPositive()
			if converted, ok := b.inBase(amount); ok {
				size[account.ID] = converted.Amount
				if amount.Currency != b.rates.Base {
					row.InBase = &converted
				}
			}
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(x, y Row) int {
		return cmp.Or(rank(unknown(x.AccountID))-rank(unknown(y.AccountID)), cmp.Compare(size[y.AccountID], size[x.AccountID]))
	})
	return out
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

// DefaultFromID returns the first cash account in code other than toID, or "" when none exists.
func (f TransferForm) DefaultFromID(toID, code string) string {
	for _, c := range f.Accounts {
		if c.AccountID == toID || c.Kind != accountkind.Cash {
			continue
		}
		if c.Balance != nil && c.Balance.Currency == code {
			return c.AccountID
		}
	}
	return ""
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
	// Amount is what is still to be paid of it.
	Amount money.Money
	// InDebt is that in the currency of the debt, by the saved exchange rate. It is Amount when they have one
	// currency, and the zero Money without a rate.
	InDebt money.Money
}

// LeftAfter returns what is still to be paid of the bill once an amount was sent and has arrived, and zero
// when that pays it. A smaller amount must not mark the bill as paid: the rest would disappear from what is
// due. What was sent decides when it is in the currency of the bill, and else what arrives. Without a rate
// amounts in two currencies cannot be compared, so then the person decides.
func (b TransferBill) LeftAfter(sent, arrives money.Money) money.Money {
	due, paid := b.Amount, arrives
	switch due.Currency {
	case sent.Currency:
		paid = sent
	case arrives.Currency:
	default:
		due = b.InDebt
	}
	if due.Currency != paid.Currency || paid.Amount >= due.Amount {
		return money.Zero(due.Currency)
	}
	return money.New(due.Amount-max(paid.Amount, 0), due.Currency)
}

func (s service) TransferForm(ctx context.Context, fromID, toID string) (TransferForm, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (TransferForm, error) {
		b, err := readBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return TransferForm{}, err
		}
		out := TransferForm{Rated: true, CanEdit: s.k.Allows(kernel.EditRecords)}
		rows := b.checkRows(b.inUse)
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

// nextBill is the first bill of a debt within a month that nobody paid yet: its minimum payment, or the
// item that stands for it. After one is paid the next month's is not offered at once.
func (b *books) nextBill(debt domain.Account) (*TransferBill, error) {
	open, err := b.openBills(debt)
	if err != nil || len(open) == 0 {
		return nil, err
	}
	return &open[0], nil
}

// openBills are the bills of a debt within a month that nobody paid yet, one that is late first.
func (b *books) openBills(debt domain.Account) ([]TransferBill, error) {
	coming, err := b.dues.Ahead(dateutil.AddMonthsClamped(b.today, 1).AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	var out []TransferBill
	for _, d := range coming {
		if d.DebtID != debt.ID || d.BillID == "" {
			continue
		}
		size, err := d.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		inDebt, err := b.rates.Convert(size, debt.Currency)
		if err != nil {
			inDebt = money.Money{}
		}
		out = append(out, TransferBill{BillDue: BillDue{ID: d.BillID, Day: d.Day}, Amount: size, InDebt: inDebt})
	}
	return out, nil
}

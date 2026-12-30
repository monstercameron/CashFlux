// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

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

// TransferSource is where the money of a transfer can come from.
type TransferSource struct {
	// AccountID is "" when no cash account has as much.
	AccountID string
	// Sends is what has to leave the account, in its currency, for the wanted amount to arrive.
	Sends money.Money
	// Unsure is set when no account was found and one has another currency without a saved rate: it may have as much.
	Unsure bool
}

// SourceFor returns the first cash account other than toID that has an amount in the currency of toID. Money that covers
// one account must not come from one that is overdrawn by it. An account in the same currency comes before one whose money
// has to be exchanged. With a zero amount it is the first account in the currency.
func (f TransferForm) SourceFor(toID string, amount money.Money) TransferSource {
	var abroad TransferSource
	for _, c := range f.Accounts {
		if c.AccountID == toID || c.Kind != accountkind.Cash || c.Balance == nil {
			continue
		}
		if c.Balance.Currency == amount.Currency {
			if amount.IsZero() || c.Balance.Amount >= amount.Amount {
				return TransferSource{AccountID: c.AccountID, Sends: amount}
			}
			continue
		}
		if amount.IsZero() || abroad.AccountID != "" {
			continue
		}
		if c.Costs.Sign() == 0 {
			abroad.Unsure = true
			continue
		}
		// Rounded up, because the wanted amount has to arrive. What is too large to work out is more than anybody has.
		if sends, err := c.Costs.Of(amount.Amount, money.RoundCeiling); err == nil && c.Balance.Amount >= sends {
			abroad = TransferSource{AccountID: c.AccountID, Sends: money.New(sends, c.Balance.Currency)}
		}
	}
	return abroad
}

// NobodyHas reports that no cash account has an amount to send to toID. While one of them could have it, because its
// currency has no rate, nobody knows.
func (f TransferForm) NobodyHas(toID string, amount money.Money) bool {
	source := f.SourceFor(toID, amount)
	return amount.IsPositive() && source.AccountID == "" && !source.Unsure
}

// TransferChoice is one account of a transfer.
type TransferChoice struct {
	AccountID string
	Name      string
	Kind      accountkind.Kind
	Debt      bool
	Currency  string
	// Balance is nil when it cannot be worked out. Money owed is negative.
	Balance *money.Money
	// Costs is what one minor unit of the currency of the receiving account costs in this one's, by the saved rate. It
	// is zero while no receiving account is chosen and when there is no rate.
	Costs money.Rate
}

// TransferBill is a bill a transfer can pay. BillDue goes into Transfer.Bill.
type TransferBill struct {
	BillDue
	// Amount is what is still to be paid of it.
	Amount money.Money
	// InDebt is that in the currency of the debt, by the saved exchange rate. It is Amount when they have one
	// currency, and the zero Money without a rate.
	InDebt money.Money
	// From is the first day on which a payment is for it. What is paid earlier is for the due date before it.
	From time.Time
}

// PaidBy reports whether a payment of a day is for the bill. Before the statement of a card is closed it is not for the
// bill that comes after it: marking that one as paid would count one payment for two due dates.
func (b TransferBill) PaidBy(day time.Time) bool { return !day.Before(b.From) }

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
		b, err := readPageBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return TransferForm{}, err
		}
		out := TransferForm{Rated: true, CanEdit: s.k.Allows(kernel.EditRecords)}
		out.Accounts = b.choices(transfer.CanReceive)
		from, sends := b.accounts[fromID]
		to, receives := b.accounts[toID]
		if sends && receives && from.Currency != to.Currency {
			_, err := b.rates.Convert(money.New(1, from.Currency), to.Currency)
			out.Rated = err == nil
		}
		if receives {
			for i, choice := range out.Accounts {
				// Without a rate it stays zero, and the form asks for both amounts.
				out.Accounts[i].Costs, _ = b.rates.Worth(to.Currency, choice.Currency)
			}
			out.Bill, err = b.nextBill(to)
		}
		return out, err
	})
}

// choices are the accounts in use that fit, by kind and then by size.
func (b *books) choices(fits func(domain.Account) bool) []TransferChoice {
	rows := b.plainRows()
	slices.SortStableFunc(rows, func(x, y Row) int {
		return cmp.Compare(slices.Index(accountkind.All(), x.Kind), slices.Index(accountkind.All(), y.Kind))
	})
	var out []TransferChoice
	for _, row := range rows {
		if account := b.accounts[row.AccountID]; fits(account) {
			out = append(out, TransferChoice{AccountID: account.ID, Name: account.Name, Kind: row.Kind, Debt: account.IsLiability(), Currency: account.Currency, Balance: row.Amount})
		}
	}
	return out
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

// debtBills are the open bills of a debt, or why they are beyond counting: only who asks for them has to know that.
type debtBills struct {
	open []TransferBill
	err  error
}

// billsByDebt returns the open bills of every debt, by its id.
func (b *books) billsByDebt() (map[string]debtBills, error) {
	out := map[string]debtBills{}
	for _, account := range b.accountList {
		if !account.IsLiability() {
			continue
		}
		open, err := b.openBills(account)
		if err != nil && !errors.Is(err, money.ErrOverflow) {
			return nil, err
		}
		out[account.ID] = debtBills{open, err}
	}
	return out, nil
}

// openBills are the bills of a debt within a month that nobody paid yet, one that is late first.
func (b *books) openBills(debt domain.Account) ([]TransferBill, error) {
	if b.cachedBills != nil {
		bills := b.cachedBills[debt.ID]
		return bills.open, bills.err
	}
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
		from, err := b.dues.Payable().TakesFrom(d.BillID, d.Named())
		if err != nil {
			return nil, err
		}
		out = append(out, TransferBill{BillDue: BillDue{ID: d.BillID, Day: d.Day}, Amount: size, InDebt: inDebt, From: from})
	}
	return out, nil
}

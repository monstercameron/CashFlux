// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Transfer moves money from one account to another.
type Transfer struct {
	// ID comes from kernel.NewID when the form opens. Sending the form twice moves the money once.
	// A preview does not need it.
	ID            string
	FromAccountID string
	ToAccountID   string
	// Amount leaves the first account, in its currency.
	Amount money.Money
	// Received arrives in the second account, in its currency. Nil converts Amount at the saved
	// rate. It is needed when there is none, and has no meaning between accounts of one currency.
	Received *money.Money
	// Fee is what the bank charges on the first account. It is booked as spending.
	Fee *money.Money
	// Day is zero for today.
	Day         time.Time
	Description string
	// Source is ByHand for what a person moved.
	Source domain.TxnSource
	// Bill is a bill this transfer pays. It is marked as paid in the same step, unless less arrives than
	// is still to be paid of it: then it stays open with the rest.
	Bill *BillDue
	// Shown is the preview the person agreed to. The command is refused when it would do something
	// else now. Nil skips the check.
	Shown *TransferPreview
}

// ByHand is the source of a transfer that somebody entered.
const ByHand = domain.TxnSourceManual

// BillDue is one due date of a bill.
type BillDue struct {
	ID  string
	Day time.Time
}

// TransferPreview is what a transfer does.
type TransferPreview struct {
	Day time.Time
	// Later is set when Day is still to come: until then both accounts hold what they hold today.
	Later bool
	From  TransferSide
	To    TransferSide
	// Fee is part of what leaves From.
	Fee money.Money
	// Arrives is the payment amount that arrives in To's currency, before any loan interest or
	// escrow entries booked on To in the same commit.
	Arrives money.Money
	// Converted is set when the amount that arrives was worked out with the saved exchange rate.
	Converted bool
}

// TransferSide is one of the two accounts, in the convention a person reads: money owed is negative.
type TransferSide struct {
	AccountID string
	Account   string
	// Debt is set when money that arrives pays off a debt.
	Debt bool
	// Before is the balance on the day of the transfer, or today when that is later, and After is
	// what it becomes.
	Before money.Money
	Change money.Money
	After  money.Money
	// Owing is set for a debt that nobody has paid too much on, before or after: both amounts are what is owed.
	Owing bool
	// Interest and Included are any loan interest and taxes-and-insurance charges that saving this
	// transfer books on the account (positive amounts in the account's currency).
	Interest money.Money
	Included money.Money
}

// Transferred is the outcome of a transfer: the ids of the two transactions.
type Transferred struct {
	kernel.Receipt
	OutID string
	InID  string
}

func (s service) PreviewTransfer(ctx context.Context, t Transfer) (TransferPreview, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (TransferPreview, error) {
		plan, err := planTransfer(r, t, s.k.Now(), s.k.Today())
		return plan.TransferPreview, err
	})
}

func (s service) Transfer(ctx context.Context, t Transfer) (Transferred, error) {
	out := Transferred{OutID: transfer.RowID(t.ID, "out"), InID: transfer.RowID(t.ID, "in")}
	receipt, err := s.do(ctx, "accounts.transfer", func(tx *kernel.Tx) error {
		if t.ID == "" {
			return refuse("id", ProblemMissing)
		}
		plan, err := planTransfer(tx, t, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		earlier, found, err := kernel.Get(tx, kernel.Transactions, plan.rows.Out.ID)
		if err != nil {
			return err
		}
		if found {
			// The group id stands for everything that was asked for, so this is the same transfer.
			if earlier.TransferGroupID == plan.rows.Out.TransferGroupID {
				return nil
			}
			return kernel.ErrExists
		}
		if t.Shown != nil && *t.Shown != plan.TransferPreview {
			return kernel.ErrConflict
		}
		if err := t.Bill.check(tx, t.ToAccountID); err != nil {
			return err
		}
		part, err := t.paysPart(tx, plan.Arrives)
		if err != nil {
			return err
		}
		if err := createRows(tx, plan.rows); err != nil || part {
			return err
		}
		return payBill(tx, t.Bill, t.ToAccountID, plan.Day)
	})
	if err != nil {
		return Transferred{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// book makes a transfer that another command decided on.
func book(tx *kernel.Tx, t Transfer, today time.Time) error {
	plan, err := planTransfer(tx, t, tx.Now(), today)
	if err != nil {
		return err
	}
	return createRows(tx, plan.rows)
}

func createRows(tx *kernel.Tx, rows transfer.Rows) error {
	for _, row := range rows.All() {
		if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
			return err
		}
	}
	return nil
}

// check refuses a bill that is gone or belongs to another debt, as when it was changed while the form was open.
func (due *BillDue) check(tx *kernel.Tx, toID string) error {
	if due == nil {
		return nil
	}
	pays := due.ID
	if itemID, repeats := bills.RecurringIDFromAccount(due.ID); repeats {
		item, there, err := kernel.Get(tx, kernel.Recurring, itemID)
		if err != nil {
			return err
		}
		if !item.RemovedOn.IsZero() {
			return kernel.ErrConflict
		}
		if pays = item.PaysAccountID; there && pays == "" {
			pays = toID // Nobody has said yet which debt it pays: see linkBill.
		}
	}
	if pays != toID || due.Day.IsZero() || dateutil.Mistyped(due.Day) {
		return kernel.ErrConflict
	}
	return nil
}

// paysPart reports whether less arrives than is still to be paid of the bill. It has to be asked before the
// money is moved.
func (t Transfer) paysPart(tx *kernel.Tx, arrives money.Money) (bool, error) {
	if t.Bill == nil {
		return false, nil
	}
	b, err := readBooks(tx, tx.Now(), tx.Today())
	if err != nil {
		return false, err
	}
	open, err := b.openBills(b.accounts[t.ToAccountID])
	at := slices.IndexFunc(open, func(bill TransferBill) bool { return bill.BillDue == *t.Bill })
	if err != nil || at < 0 {
		return false, err
	}
	return !open[at].LeftAfter(t.Amount, arrives).IsZero(), nil
}

// payBill records that a due date of a bill is paid on a day.
func payBill(tx *kernel.Tx, bill *BillDue, toID string, day time.Time) error {
	if bill == nil {
		return nil
	}
	if err := linkBill(tx, bill.ID, toID); err != nil {
		return err
	}
	raw, err := kernelread.MarkedPaid(tx)
	if err != nil {
		return err
	}
	due, err := kernelread.NamedDay(tx, bill.ID, bill.Day)
	if err != nil {
		return err
	}
	if raw, err = bills.MarkPaid(raw, bill.ID, due, bills.PaidAt(tx.Now(), day)); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, bills.PaidKey, raw)
}

// linkBill saves which debt a bill pays, now that a payment of it went there and nobody had said.
func linkBill(tx *kernel.Tx, billID, toID string) error {
	itemID, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return nil
	}
	item, there, err := kernel.Get(tx, kernel.Recurring, itemID)
	if err != nil || !there || !item.RemovedOn.IsZero() || item.PaysAccountID != "" || item.PaysNoDebt {
		return err
	}
	debt, err := kernel.Require(tx, kernel.Accounts, toID)
	if err != nil || !txnclassify.CanBePaidBy(debt, item.AccountID) {
		return err
	}
	item.PaysAccountID = debt.ID
	return kernel.Put(tx, kernel.Recurring, item)
}

type transferPlan struct {
	TransferPreview
	rows transfer.Rows
}

// planTransfer checks a transfer and works out what it does.
func planTransfer(r kernel.Reader, t Transfer, now, today time.Time) (transferPlan, error) {
	from, err := kernel.Require(r, kernel.Accounts, t.FromAccountID)
	if err != nil {
		return transferPlan{}, err
	}
	to, err := kernel.Require(r, kernel.Accounts, t.ToAccountID)
	if err != nil {
		return transferPlan{}, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return transferPlan{}, err
	}
	if err := t.check(from, to); err != nil {
		return transferPlan{}, err
	}
	if t.Day.IsZero() {
		t.Day = today
	}
	details := transfer.Details{ID: t.ID, Amount: t.Amount.Amount, Date: t.Day, Description: t.Description, Source: t.Source}
	if t.Received != nil && from.Currency != to.Currency {
		details.Received = t.Received.Amount
	}
	if t.Fee != nil {
		details.Fee = t.Fee.Amount
	}
	rows, err := transfer.Build(from, to, details, settings.RatesIn(settings.BaseCurrency))
	if errors.Is(err, transfer.ErrNoRate) {
		return transferPlan{}, refuse("received", ProblemNoRate, from.Currency, to.Currency)
	}
	if errors.Is(err, money.ErrOverflow) {
		return transferPlan{}, amountProblem(err)
	}
	if errors.Is(err, transfer.ErrAmount) { // the saved rate makes nothing of it, so only the person knows what arrived
		return transferPlan{}, refuse("received", ProblemNotPositive)
	}
	if err != nil {
		return transferPlan{}, err
	}
	if rows.Out.Amount.ExceedsMax() || rows.In.Amount.ExceedsMax() || rows.Fee != nil && rows.Fee.Amount.ExceedsMax() {
		return transferPlan{}, amountProblem(money.ErrOverflow)
	}

	arrives := money.New(reconcile.Stated(rows.In.Amount.Amount, reconcile.ConventionFor(to)), to.Currency)
	plan := transferPlan{rows: rows, TransferPreview: TransferPreview{Day: rows.Out.Date, Fee: money.New(details.Fee, from.Currency),
		Arrives: arrives, Converted: from.Currency != to.Currency && details.Received == 0}}
	through := dateutil.CalendarDayUTC(today)
	if plan.Later = plan.Day.After(through); plan.Later {
		through = plan.Day
	}
	leaving := []domain.Transaction{rows.Out}
	if rows.Fee != nil {
		leaving = append(leaving, *rows.Fee)
	}
	if plan.From, err = transferSide(r, from, leaving, now, through); err != nil {
		return transferPlan{}, err
	}
	plan.To, err = transferSide(r, to, []domain.Transaction{rows.In}, now, through)
	return plan, err
}

// transferSide compares the balance of an account with and without the new rows, including any
// loan interest or escrow entries that saving books or works out anew next to them.
func transferSide(r kernel.Reader, account domain.Account, added []domain.Transaction, now, through time.Time) (TransferSide, error) {
	convention := reconcile.ConventionFor(account)
	side := TransferSide{AccountID: account.ID, Account: account.Name, Debt: account.IsLiability()}
	own, err := readOwnEntries(r, account.ID)
	if err != nil {
		return TransferSide{}, err
	}
	kept := slices.DeleteFunc(own, func(t domain.Transaction) bool {
		return slices.ContainsFunc(added, func(a domain.Transaction) bool { return a.ID == t.ID })
	})
	if err := checkOpening(account, "amount"); err != nil {
		return TransferSide{}, err
	}
	before, err := ledger.BalanceThrough(account, kept, through)
	if err != nil {
		return TransferSide{}, err
	}
	home, err := kernelread.PayableFor(r, account, now)
	if err != nil {
		return TransferSide{}, err
	}
	afterRows, err := repay.PreviewAdded(account, kept, added, now, home)
	if err != nil {
		return TransferSide{}, amountProblem(err)
	}
	followed, err := provisional.Follow(account, kept, afterRows)
	if err != nil {
		return TransferSide{}, amountProblem(err)
	}
	after, err := ledger.BalanceThrough(account, provisional.Kept(afterRows, followed), through)
	if err != nil {
		return TransferSide{}, amountProblem(err)
	}
	side.Before = money.New(reconcile.Stated(before.Amount, convention), account.Currency)
	side.After = money.New(reconcile.Stated(after.Amount, convention), account.Currency)
	side.Owing = side.Debt && !side.Before.IsPositive() && !side.After.IsPositive()
	if side.Change, err = side.After.Sub(side.Before); err != nil {
		return TransferSide{}, amountProblem(err)
	}
	if side.Interest, side.Included, err = loanChargesAdded(account, kept, afterRows, through, convention); err != nil {
		return TransferSide{}, amountProblem(err)
	}
	return side, nil
}

// loanChargesAdded returns the positive interest and taxes-and-insurance charges that previewing
// a transfer added on or before through.
func loanChargesAdded(account domain.Account, before, after []domain.Transaction, through time.Time, convention reconcile.Convention) (interest, included money.Money, err error) {
	if !account.IsInstallment() {
		return money.Money{}, money.Money{}, nil
	}
	intPrefix := repay.InterestPrefix + account.ID + "-"
	incPrefix := repay.IncludedPrefix + account.ID + "-"
	sum := func(rows []domain.Transaction, prefix string) (int64, error) {
		var total int64
		for _, row := range rows {
			if !strings.HasPrefix(row.ID, prefix) || dateutil.CalendarDayUTC(row.Date).After(through) {
				continue
			}
			stated := reconcile.Stated(row.Amount.Amount, convention)
			if total, err = money.Add(total, stated); err != nil {
				return 0, err
			}
		}
		return total, nil
	}
	added := func(prefix string) (money.Money, error) {
		was, err := sum(before, prefix)
		if err != nil {
			return money.Money{}, err
		}
		now, err := sum(after, prefix)
		if err != nil {
			return money.Money{}, err
		}
		// Charges lower a debt's stated balance (making it more negative), so added charge = was - now.
		diff, err := money.Sub(was, now)
		if err != nil || diff <= 0 {
			return money.Money{}, err
		}
		return money.New(diff, account.Currency), nil
	}
	if interest, err = added(intPrefix); err != nil {
		return money.Money{}, money.Money{}, err
	}
	included, err = added(incPrefix)
	return interest, included, err
}

func amountProblem(err error) error {
	var problems kernel.Problems
	if errors.Is(err, money.ErrOverflow) {
		problems.Add("amount", ProblemTooLarge)
	} else {
		problems.Add("amount", ProblemUnusable)
	}
	return problems.Err()
}

// check refuses a transfer that cannot be meant.
func (t Transfer) check(from, to domain.Account) error {
	var problems kernel.Problems
	if from.ID == to.ID {
		problems.Add("to", ProblemSameAccount)
	}
	for _, side := range []struct {
		field   string
		account domain.Account
	}{{"from", from}, {"to", to}} {
		switch {
		case side.account.Archived:
			problems.Add(side.field, ProblemArchived, side.account.Name)
		case !transfer.CanReceive(side.account):
			problems.Add(side.field, ProblemNoCash, side.account.Name)
		}
	}
	oversized := false
	amount := func(field string, m money.Money, code string, least int64) {
		switch {
		case m.Currency != code:
			problems.Add(field, ProblemUnusable)
		case m.Amount < least:
			problems.Add(field, ProblemNotPositive)
		case m.ExceedsMax() && !oversized:
			problems.Add(field, ProblemTooLarge)
			oversized = true
		}
	}
	amount("amount", t.Amount, from.Currency, 1)
	if t.Received != nil && from.Currency != to.Currency {
		amount("received", *t.Received, to.Currency, 1)
	}
	if t.Fee != nil {
		amount("fee", *t.Fee, from.Currency, 0)
	}
	problems.CheckDay("day", t.Day)
	return problems.Err()
}

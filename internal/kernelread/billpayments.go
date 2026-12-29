// SPDX-License-Identifier: MIT

package kernelread

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// BillPaymentBooks carries preloaded records for BillPayments so callers avoid reloading tables
// they already read. Any nil field falls back to reading from r.
type BillPaymentBooks struct {
	Today    time.Time
	Now      time.Time
	Accounts []domain.Account
	Items    []domain.Recurring
	Matched  map[string]string
	Marked   map[string]int64
	// Payable returns the household debt tracker (called only for debt bills that use due dates).
	Payable func() (repay.Household, error)
	// EachTxn visits every transaction of the household.
	EachTxn func(func(*domain.Transaction) error) error
	// HasTxn reports whether a transaction ID currently exists.
	HasTxn func(id string) bool
	// OtherSideID returns the linked other leg ID of a transfer.
	OtherSideID func(id string) (string, bool, error)
}

// BillPaymentSet is the transactions that pay one bill: every leg ID in IDs (for filtering and
// drawer lookup), and the distinct payment count in Count (each transfer pair counted once, only
// counting transactions that currently exist).
type BillPaymentSet struct {
	IDs   map[string]bool
	Count int
}

// BillPayments returns the transactions that belong to billID: matched links, booked payments,
// transfers paying a debt bill (via repay.Household.Given or txnclassify.TransferPays, skipping
// pairs the person took apart), and non-transfer expenses linked via BillAccountID when billID is
// the only active bill paying that debt.
func BillPayments(r kernel.Reader, billID string, books BillPaymentBooks) (BillPaymentSet, error) {
	if id, ok := bills.RecurringIDFromAccount(billID); ok {
		billID = id
	}
	bp := &billPaymentBuilder{
		r:       r,
		books:   books,
		today:   dateutil.CalendarDayUTC(books.Today),
		out:     BillPaymentSet{IDs: make(map[string]bool)},
		counted: make(map[string]bool),
	}
	if err := bp.prepare(); err != nil {
		return BillPaymentSet{}, err
	}
	bp.addMatched(billID)
	bp.addBooked(billID)
	if item, ok := bp.findItem(billID); ok && item.Amount.IsNegative() {
		if err := bp.addDebtPayments(item); err != nil {
			return BillPaymentSet{}, err
		}
	}
	return bp.out, nil
}

type billPaymentBuilder struct {
	r          kernel.Reader
	books      BillPaymentBooks
	today      time.Time
	accounts   []domain.Account
	accountMap map[string]domain.Account
	items      []domain.Recurring
	matched    map[string]string
	marked     map[string]int64
	byGroup    map[string]string
	out        BillPaymentSet
	counted    map[string]bool
}

func (bp *billPaymentBuilder) prepare() error {
	bp.accounts = bp.books.Accounts
	if bp.accounts == nil {
		var err error
		if bp.accounts, err = kernel.List(bp.r, kernel.Accounts); err != nil {
			return err
		}
	}
	bp.items = bp.books.Items
	if bp.items == nil {
		var err error
		if bp.items, err = Recurring(bp.r); err != nil {
			return err
		}
	}
	bp.matched = bp.books.Matched
	if bp.matched == nil {
		links, err := kernel.List(bp.r, kernel.TxnLinks)
		if err != nil {
			return err
		}
		bp.matched = bills.MatchesOf(links).ByDue
	}
	bp.marked = bp.books.Marked
	if bp.marked == nil {
		var err error
		if bp.marked, err = kernel.SavedBy(bp.r, kernel.Values, bills.PaidKey, bills.Paid); err != nil {
			return err
		}
	}
	return nil
}

func (bp *billPaymentBuilder) findItem(billID string) (domain.Recurring, bool) {
	for _, item := range bp.items {
		if item.ID == billID {
			return item, true
		}
	}
	return domain.Recurring{}, false
}

func (bp *billPaymentBuilder) hasTxn(id string) bool {
	if bp.books.HasTxn != nil {
		return bp.books.HasTxn(id)
	}
	_, ok, err := kernel.Get(bp.r, kernel.Transactions, id)
	return err == nil && ok
}

func (bp *billPaymentBuilder) add(ids ...string) {
	present, already := false, false
	for _, id := range ids {
		if id == "" {
			continue
		}
		bp.out.IDs[id] = true
		if bp.counted[id] {
			already = true
		}
		if bp.hasTxn(id) {
			present = true
		}
	}
	if present && !already {
		bp.out.Count++
	}
	for _, id := range ids {
		if id != "" {
			bp.counted[id] = true
		}
	}
}

func (bp *billPaymentBuilder) addMatched(billID string) {
	prefix := billID + "|"
	for key, txnID := range bp.matched {
		if strings.HasPrefix(key, prefix) && txnID != "" {
			bp.add(txnID)
		}
	}
}

func (bp *billPaymentBuilder) addBooked(billID string) {
	bookedPrefix := bills.RecurringBill(billID) + "|"
	for key := range bp.marked {
		dayText, ok := strings.CutPrefix(key, bookedPrefix)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		bookingID := bills.BookingID(billID, due)
		bp.add(transfer.RowID(bookingID, "transaction"))
		bp.add(transfer.RowID(bookingID, "out"), transfer.RowID(bookingID, "in"))
	}
}

func (bp *billPaymentBuilder) eachTxn(fn func(*domain.Transaction) error) error {
	if bp.books.EachTxn != nil {
		return bp.books.EachTxn(fn)
	}
	return kernel.EachRef(bp.r, kernel.Transactions, fn)
}

func (bp *billPaymentBuilder) accountsByID() map[string]domain.Account {
	if bp.accountMap == nil {
		bp.accountMap = make(map[string]domain.Account, len(bp.accounts))
		for _, a := range bp.accounts {
			bp.accountMap[a.ID] = a
		}
	}
	return bp.accountMap
}

func (bp *billPaymentBuilder) otherSideID(t domain.Transaction) (string, error) {
	if bp.books.OtherSideID != nil {
		other, _, err := bp.books.OtherSideID(t.ID)
		return other, err
	}
	if t.TransferGroupID == "" {
		return "", nil
	}
	if bp.byGroup == nil {
		bp.byGroup = make(map[string]string)
		if err := bp.eachTxn(func(row *domain.Transaction) error {
			if row.IsTransfer() && row.TransferGroupID != "" {
				bp.byGroup[row.TransferGroupID+"|"+row.AccountID+"|"+row.TransferAccountID] = row.ID
			}
			return nil
		}); err != nil {
			return "", err
		}
	}
	return bp.byGroup[t.TransferGroupID+"|"+t.TransferAccountID+"|"+t.AccountID], nil
}

func (bp *billPaymentBuilder) addDebtPayments(item domain.Recurring) error {
	debt, paysDebt := txnclassify.DebtPaidBy(item, bp.accounts)
	if !paysDebt {
		return nil
	}
	refused, err := refusedForBill(bp.r, item.ID)
	if err != nil {
		return err
	}
	addPair := func(leftID, rightID string) {
		if refused[leftID] || refused[rightID] {
			return
		}
		bp.add(leftID, rightID)
	}
	others := othersPay(debt, item.ID, bp.items, bp.accounts)
	if usesDueDates(debt, others) {
		given, err := bp.given()
		if err != nil {
			return err
		}
		for leftID, g := range given {
			if g.Bills[item.ID] > 0 {
				addPair(leftID, g.Entry)
			}
		}
		if others {
			return nil
		}
		return bp.eachTxn(func(t *domain.Transaction) error {
			if bp.expensePaysDebt(*t, debt.ID) {
				addPair(t.ID, "")
			}
			return nil
		})
	}
	accountMap := bp.accountsByID()
	return bp.eachTxn(func(t *domain.Transaction) error {
		if !others && bp.expensePaysDebt(*t, debt.ID) {
			addPair(t.ID, "")
			return nil
		}
		if pays, _ := txnclassify.TransferPays(item, *t, accountMap); !pays {
			return nil
		}
		other, err := bp.otherSideID(*t)
		if err != nil {
			return err
		}
		addPair(t.ID, other)
		return nil
	})
}

func (bp *billPaymentBuilder) expensePaysDebt(t domain.Transaction, debtID string) bool {
	return t.BillAccountID == debtID && !t.IsTransfer() && t.Amount.IsNegative() && !dateutil.CalendarDayUTC(t.Date).After(bp.today)
}

func (bp *billPaymentBuilder) given() (map[string]repay.Given, error) {
	if bp.books.Payable != nil {
		household, err := bp.books.Payable()
		if err != nil {
			return nil, err
		}
		return household.Given()
	}
	return keptGiven(bp.r, bp.books.Now)
}

var givenDeps = []string{kernel.SettingsTable, kernel.Values.Table(), kernel.Accounts.Table(), kernel.Transactions.Table(), kernel.Categories.Table(),
	kernel.TxnLinks.Table(), kernel.Recurring.Table(), kernel.History.Table(), kernel.BalanceSnapshots.Table(), kernel.Cancellations.Table()}

// keptGiven is Debts.Given, kept until something it depends on changes. Nobody may change the answer.
func keptGiven(r kernel.Reader, now time.Time) (map[string]repay.Given, error) {
	return givenOnce(r, now, func() (*Debts, error) { return ReadDebts(r, now) })
}

// givenOnce is keptGiven for somebody who may have read the debts. read has to return those of r and now.
func givenOnce(r kernel.Reader, now time.Time, read func() (*Debts, error)) (map[string]repay.Given, error) {
	return kernel.Cached(r, "kernelread.given", dateutil.DayZoneKey(now), givenDeps, nil, func() (map[string]repay.Given, error) {
		debts, err := read()
		if err != nil {
			return nil, err
		}
		return debts.Given()
	})
}

func usesDueDates(debt domain.Account, others bool) bool {
	return others || debt.Type.IsRevolving() || !debt.Archived && debt.DueDayOfMonth > 0 && !debt.MinPayment.IsZero()
}

func othersPay(debt domain.Account, billID string, items []domain.Recurring, accounts []domain.Account) bool {
	for _, r := range items {
		if r.ID == billID || !r.Active() || !r.Amount.IsNegative() || r.Label == "" || r.NextDue.IsZero() {
			continue
		}
		if to, ok := txnclassify.DebtPaidBy(r, accounts); ok && to.ID == debt.ID {
			return true
		}
	}
	return false
}

func refusedForBill(r kernel.Reader, billID string) (map[string]bool, error) {
	pairs, _, err := kernel.Saved[[]string](r, kernel.Values, billmatch.RefusedKey)
	if err != nil || len(pairs) == 0 {
		return nil, err
	}
	prefix := billID + "|"
	var out map[string]bool
	for _, pair := range pairs {
		rest, ok := strings.CutPrefix(pair, prefix)
		if !ok {
			continue
		}
		if _, txnID, ok := strings.Cut(rest, "|"); ok && txnID != "" {
			if out == nil {
				out = map[string]bool{}
			}
			out[txnID] = true
		}
	}
	return out, nil
}

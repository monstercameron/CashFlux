// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// readPageStart loads only what PageWithoutFindings needs (empty check, service, starters) without
// running kernelread.ReadDebts or cloning the full transactions table unless a starter fallback
// genuinely requires debt balances or subscriptions.
func readPageStart(r kernel.Reader, now time.Time) (today time.Time, empty bool, starters []Fact, err error) {
	today = dateutil.CalendarDayUTC(now)
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return today, false, nil, err
	}
	if len(accounts) == 0 {
		return today, true, nil, nil
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return today, false, nil, err
	}
	rates := kernelread.Rates(household)
	if hasCashAccount(accounts, today) {
		starters = append(starters, Fact{Kind: StartSpendable})
	}
	var loadedDues *dues.Book
	ensureDues := func() (dues.Book, error) {
		if loadedDues == nil {
			d, err := dues.Read(r, now)
			if err != nil {
				return dues.Book{}, err
			}
			loadedDues = &d
		}
		return *loadedDues, nil
	}
	hasBills, err := hasStarterBills(r, now, today, accounts, rates, ensureDues)
	if err != nil {
		return today, false, nil, err
	}
	if hasBills {
		starters = append(starters, Fact{Kind: StartBills})
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return today, false, nil, err
	}
	if catFact, ok, err := lastMonthTopCategory(r, today, rates, categories); err != nil {
		return today, false, nil, err
	} else if ok {
		starters = append(starters, catFact)
	}
	if len(starters) >= 3 {
		return today, false, starters[:3], nil
	}
	d, err := ensureDues()
	if err != nil {
		return today, false, nil, err
	}
	names := make(map[string]string, len(categories))
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	b := &books{r: r, now: now, Book: saving.Book{Book: d}, categories: categories, names: names}
	list, err := b.subscriptions()
	if err != nil {
		return today, false, nil, err
	}
	if len(list) > 0 {
		starters = append(starters, Fact{Kind: StartSubscriptions})
	}
	return today, false, starters[:min(len(starters), 3)], nil
}

func hasCashAccount(accounts []domain.Account, today time.Time) bool {
	for _, a := range accounts {
		if accountkind.Counts(a) && accountkind.Of(a, today) == accountkind.Cash {
			return true
		}
	}
	return false
}

// hasStarterBills reports whether any bill or debt minimum is due up to month end, checking
// non-debt recurring bills directly from DueDates so ReadDebts is skipped when one is open.
func hasStarterBills(r kernel.Reader, now, today time.Time, accounts []domain.Account, rates currency.Rates, ensureDues func() (dues.Book, error)) (bool, error) {
	items, err := kernelread.Recurring(r)
	if err != nil {
		return false, err
	}
	for i, item := range items {
		items[i] = kernelread.ByDay(item)
	}
	inUse := make([]domain.Account, 0, len(accounts))
	hasDebtDue := false
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		inUse = append(inUse, a)
		if a.Class == domain.ClassLiability && a.DueDayOfMonth > 0 && !a.MinPayment.IsZero() {
			hasDebtDue = true
		}
	}
	if len(items) == 0 && !hasDebtDue {
		return false, nil
	}
	slices.SortFunc(inUse, func(x, y domain.Account) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	dueDates, err := kernelread.ReadDueDates(r)
	if err != nil {
		return false, err
	}
	rep := repay.Household{Accounts: inUse, Items: items, Dealt: dueDates.Settled, Today: today, Rates: rates}
	debtItems := map[string]bool{}
	for _, a := range inUse {
		if item, ok := rep.Item(a); ok {
			debtItems[item.ID] = true
		}
	}
	nonDebt := make([]domain.Recurring, 0, len(items))
	for _, item := range items {
		if !debtItems[item.ID] && !txnclassify.PaysArchived(item, accounts) {
			nonDebt = append(nonDebt, item)
		}
	}
	if len(nonDebt) > 0 {
		open, err := bills.Outstanding(nil, nonDebt, dueDates.Settled, today, monthEnd(today), rates)
		if err != nil {
			return false, err
		}
		if len(open) > 0 {
			return true, nil
		}
	}
	if !hasDebtDue {
		return false, nil
	}
	d, err := ensureDues()
	if err != nil {
		return false, err
	}
	b := &books{r: r, now: now, Book: saving.Book{Book: d}}
	return b.hasBillsUntil(monthEnd(today))
}

// lastMonthTopCategory returns the StartCategory starter for last month by streaming only last
// month's transactions (plus any refund-linked transactions) into lookback.New.
func lastMonthTopCategory(r kernel.Reader, today time.Time, rates currency.Rates, categories []domain.Category) (Fact, bool, error) {
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return Fact{}, false, err
	}
	last := lookback.Month(dateutil.AddMonths(dateutil.MonthStart(today), -1))
	refundLinked := map[string]bool{}
	for _, link := range links {
		if link.Kind == domain.TxnLinkRefundPair {
			for _, id := range link.TxnIDs {
				refundLinked[id] = true
			}
		}
	}
	const margin = 72 * time.Hour
	var subset []domain.Transaction
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if refundLinked[t.ID] {
			subset = append(subset, t)
			return nil
		}
		if last.From.Sub(t.Date) > margin || t.Date.Sub(last.To) > margin {
			return nil
		}
		if last.Has(t.Date) {
			subset = append(subset, t)
		}
		return nil
	}); err != nil {
		return Fact{}, false, err
	}
	spent, err := lookback.New(subset, links, rates, today, lookback.Asked{From: last.From, To: last.To})
	if err != nil {
		return Fact{}, false, err
	}
	names := make(map[string]string, len(categories))
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	b := &books{spent: spent, categories: categories, names: names}
	rows, err := b.byRoot(last)
	if err != nil {
		return Fact{}, false, err
	}
	for _, row := range rows {
		if name := names[row.Key]; name != "" && row.Amount.IsPositive() && row.NoRate == "" {
			if _, single := one(categories, named(name), func(c domain.Category) string { return c.Name }); single {
				return Fact{Kind: StartCategory, Name: name, Day: last.From, Until: last.To}, true, nil
			}
		}
	}
	return Fact{}, false, nil
}

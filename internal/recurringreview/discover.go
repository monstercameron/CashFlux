// SPDX-License-Identifier: MIT

// Package recurringreview prepares a household's records for the search for repeating charges, and
// decides which of the patterns found are worth showing to a person.
package recurringreview

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// Household is what the search reads.
type Household struct {
	Accounts     []domain.Account
	Categories   []domain.Category
	Transactions []domain.Transaction
	Recurring    []domain.Recurring
	Links        []domain.TxnLink
	Rates        currency.Rates
	// Payee returns the clean name for what the bank prints.
	Payee     func(string) string
	Decisions Decisions
	Now       time.Time
}

// Found is what the search returned.
type Found struct {
	recurdiscover.Result
	// Missing lists the currencies without an exchange rate. Amounts in them cannot be compared
	// with the others, so their transactions were not looked at.
	Missing []string
}

// Discover looks for charges and paychecks that repeat and are not tracked yet. Those that do not
// read as something the household owes or is owed keep the lowest tier.
func Discover(h Household) (Found, error) {
	txns, missing, err := Transactions(h)
	if err != nil {
		return Found{}, err
	}
	known, err := Commitments(h)
	if err != nil {
		return Found{}, err
	}
	out := Found{Missing: missing}
	out.Result = recurdiscover.Discover(txns, known, h.Decisions.Pins(), recurdiscover.Options{Now: h.Now})
	out.Candidates = DemoteNoise(h, out.Candidates)
	return out, nil
}

// statementPayee returns the payee text printed on a statement, falling back to Desc when Payee is blank.
func statementPayee(t *domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

// Transactions returns the household's transactions in the shape the search reads, and the
// currencies of those it had to leave out. Transfers between own accounts are not repeating charges,
// and what was entered for a later day has not been charged yet.
func Transactions(h Household) ([]recurdiscover.Txn, []string, error) {
	out := make([]recurdiscover.Txn, 0, len(h.Transactions))
	missing, today := map[string]bool{}, dateutil.CalendarDayUTC(h.Now)
	payeeCache := make(map[string]string, 64)
	resolve := func(raw string) string {
		if clean, ok := payeeCache[raw]; ok {
			return clean
		}
		clean := h.Payee(raw)
		payeeCache[raw] = clean
		return clean
	}
	for i := range h.Transactions {
		t := &h.Transactions[i]
		if t.TransferAccountID != "" || t.Amount.IsZero() || t.OnlyCorrects() || t.IsBalanceCheckpoint() || t.MoneyBack ||
			domain.IsRefund(h.Links, t.ID) ||
			!h.Now.IsZero() && dateutil.CalendarDayUTC(t.Date).After(today) {
			continue
		}
		amount, rated, err := size(t.Amount, h.Rates)
		if err != nil {
			return nil, nil, err
		}
		if !rated {
			missing[t.Amount.Currency] = true
			continue
		}
		payee := resolve(statementPayee(t))
		if strings.TrimSpace(payee) == "" {
			continue
		}
		direction := recurdiscover.In
		if t.Amount.IsNegative() {
			direction = recurdiscover.Out
		}
		out = append(out, recurdiscover.Txn{ID: t.ID, Date: t.Date, Payee: payee,
			AmountMinor: amount.Amount, AccountID: t.AccountID, Direction: direction, Currency: h.Rates.Base})
	}
	return out, slices.Sorted(maps.Keys(missing)), nil
}

// size returns an amount without its sign in the base currency, and whether there is a rate for it.
func size(amount money.Money, rates currency.Rates) (money.Money, bool, error) {
	amount, err := amount.AbsChecked()
	if err != nil {
		return amount, false, err
	}
	amount, err = rates.Convert(amount, rates.Base)
	if currency.NoRate(err) {
		return money.Money{}, false, nil
	}
	return amount, err == nil, err
}

// Commitments describes what the household tracks already, so that it is not found again. A name
// alone is not enough: the household says "Mortgage payment" where the bank prints the lender. So
// each one also lists the payees of the transactions that paid it, and its amount and rhythm.
func Commitments(h Household) ([]recurdiscover.Commitment, error) {
	signatures := map[string]map[string]bool{}
	sigCache := map[string]string{}
	add := func(itemID, payee string) {
		if itemID == "" || strings.TrimSpace(payee) == "" {
			return
		}
		signature, ok := sigCache[payee]
		if !ok {
			signature = recurdiscover.Signature(h.Payee(payee))
			sigCache[payee] = signature
		}
		if signature == "" {
			return
		}
		if signatures[itemID] == nil {
			signatures[itemID] = map[string]bool{}
		}
		signatures[itemID][signature] = true
	}
	linked := map[string][]string{} // the items each transaction was matched to
	for _, link := range h.Links {
		if link.Kind == domain.TxnLinkBillMatch {
			for _, id := range link.TxnIDs {
				linked[id] = append(linked[id], link.RecurringID)
			}
		}
	}
	for i := range h.Transactions {
		t := &h.Transactions[i]
		payee := statementPayee(t)
		if itemID, ok := bills.RecurringIDFromAccount(t.BillAccountID); ok {
			add(itemID, payee)
		}
		for _, itemID := range linked[t.ID] {
			add(itemID, payee)
		}
	}
	out := make([]recurdiscover.Commitment, 0, len(h.Recurring))
	for _, r := range h.Recurring {
		c := recurdiscover.Commitment{ID: r.ID, Payee: r.Label, AccountID: r.AccountID, Direction: recurdiscover.In,
			Signatures: slices.Sorted(maps.Keys(signatures[r.ID])), Cadence: recurdiscover.FromDomainCadence(r.Cadence)}
		if r.Amount.IsNegative() {
			c.Direction = recurdiscover.Out
		}
		// Without a rate the amount stays zero, which means that it is not compared.
		amount, _, err := size(r.Amount, h.Rates)
		if err != nil {
			return nil, err
		}
		c.AmountMinor = amount.Amount
		out = append(out, c)
	}
	return out, nil
}

// DemoteNoise gives the lowest tier to patterns that are habits or everyday spending instead of
// something owed: groceries, fuel, eating out, loan payments, refunds. Nothing is dropped.
func DemoteNoise(h Household, found []recurdiscover.Candidate) []recurdiscover.Candidate {
	n := noise{transactions: h.Transactions, at: make(map[string]int, len(h.Transactions)), ordinary: map[string]bool{},
		categories: make(map[string]string, len(h.Categories)), debts: map[string]bool{}, planned: map[string]bool{}}
	for i := range h.Transactions {
		n.at[h.Transactions[i].ID] = i
	}
	for _, c := range h.Categories {
		n.categories[c.ID] = c.Name
	}
	for _, a := range h.Accounts {
		n.debts[a.ID] = a.Class == domain.ClassLiability || a.Type.IsLiability()
	}
	for _, r := range h.Recurring {
		n.planned[nameKey(r.Label)] = true
	}
	out := slices.Clone(found)
	for i, c := range out {
		if n.is(c) {
			out[i].Tier = recurdiscover.TierSilent
		}
	}
	return out
}

type noise struct {
	transactions []domain.Transaction
	// at is where each transaction is, by its id.
	at map[string]int
	// ordinary remembers what everydayName said about a text, because most come back many times.
	ordinary       map[string]bool
	categories     map[string]string
	debts, planned map[string]bool
}

func (n noise) is(c recurdiscover.Candidate) bool {
	if c.Direction == recurdiscover.In {
		return !looksLikePay(c.Evidence)
	}
	return n.planned[nameKey(c.Payee)] || recurdiscover.OverFrequent(c.Evidence) || variable(c.Evidence.Amount) || n.everyday(c)
}

// everyday reports whether the payee, or a payee, text or category of the charges behind a
// pattern, names ordinary spending or a lender. Money that went to a debt account pays it off.
func (n noise) everyday(c recurdiscover.Candidate) bool {
	ordinary := func(text string) bool {
		is, known := n.ordinary[text]
		if !known {
			is = everydayName(text)
			n.ordinary[text] = is
		}
		return is
	}
	if ordinary(c.Payee) {
		return true
	}
	return slices.ContainsFunc(c.Evidence.TxnIDs, func(id string) bool {
		at, ok := n.at[id]
		if !ok {
			return false
		}
		t := &n.transactions[at]
		return n.debts[t.AccountID] || ordinary(t.Payee) || ordinary(t.Desc) || ordinary(n.categories[t.CategoryID])
	})
}

// everydayName reports whether a text names ordinary spending or a lender.
func everydayName(text string) bool {
	return subscriptions.IsEssentialName(text) || subscriptions.IsLenderName(text) || subscriptions.IsHabitualName(text)
}

// variable reports whether the amounts are more than 40% of the usual one apart. A price that
// changed once is not variable.
func variable(a recurdiscover.AmountModel) bool {
	return a.Kind == recurdiscover.AmountBanded && a.Typical > 0 && a.HighMinor-a.LowMinor > a.Typical/10*4+a.Typical%10*4/10
}

// looksLikePay reports whether money that comes in has the rhythm of a paycheck.
func looksLikePay(e recurdiscover.Evidence) bool {
	switch e.Cadence {
	case recurdiscover.CadenceWeekly, recurdiscover.CadenceBiweekly, recurdiscover.CadenceSemimonthly, recurdiscover.CadenceMonthly:
		return e.Count >= 3
	default:
		return false
	}
}

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Ordered returns patterns with the surest first, then those that weigh most in a month.
func Ordered(found []recurdiscover.Candidate) []recurdiscover.Candidate {
	out := slices.Clone(found)
	slices.SortStableFunc(out, func(a, b recurdiscover.Candidate) int {
		return cmp.Or(cmp.Compare(b.Tier, a.Tier), cmp.Compare(yearly(b.Evidence), yearly(a.Evidence)), cmp.Compare(a.Payee, b.Payee))
	})
	return out
}

// yearly is what a pattern adds up to in a year, to compare rhythms with each other.
func yearly(e recurdiscover.Evidence) int64 {
	times := map[recurdiscover.Cadence]int64{
		recurdiscover.CadenceWeekly: 52, recurdiscover.CadenceBiweekly: 26, recurdiscover.CadenceSemimonthly: 24,
		recurdiscover.CadenceEvery4Weeks: 13, recurdiscover.CadenceQuarterly: 4, recurdiscover.CadenceSemiannual: 2, recurdiscover.CadenceAnnual: 1,
	}[e.Cadence]
	out, err := money.Mul(e.Amount.Typical, cmp.Or(times, 12))
	if err != nil {
		return math.MaxInt64
	}
	return out
}

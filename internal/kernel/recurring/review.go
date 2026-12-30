// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	"github.com/monstercameron/CashFlux/internal/textutil"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// lateDays is how late a payment may be before it counts as missed.
const lateDays = 7

// Review returns what the app noticed.
func (s service) Review(ctx context.Context) (Review, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Review, error) {
		return s.review(r)
	})
}

func (s service) review(r kernel.Reader) (Review, error) {
	now := s.k.Now()
	return kernel.Cached(r, "recurring.review", dateutil.DayZoneKey(now), reviewDeps, cloneReview, func() (Review, error) {
		book, err := dues.Read(r, now)
		if err != nil {
			return Review{}, err
		}
		return records{Book: book, now: now}.reviewUncached(r)
	})
}

var reviewDeps = []string{
	kernel.Transactions.Table(),
	kernel.Recurring.Table(),
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Categories.Table(),
	kernel.Budgets.Table(),
	kernel.History.Table(),
	kernel.TxnLinks.Table(),
	kernel.PayeeAliases.Table(),
	kernel.Cancellations.Table(),
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
}

func (b records) review(r kernel.Reader) (Review, error) {
	return kernel.Cached(r, "recurring.review", dateutil.DayZoneKey(b.now), reviewDeps, cloneReview, func() (Review, error) {
		return b.reviewUncached(r)
	})
}

func cloneReview(in Review) Review {
	out := in
	out.Found = slices.Clone(in.Found)
	for i := range out.Found {
		out.Found[i].Charges = slices.Clone(out.Found[i].Charges)
	}
	out.Weak = slices.Clone(in.Weak)
	for i := range out.Weak {
		out.Weak[i].Charges = slices.Clone(out.Weak[i].Charges)
	}
	out.Missing = slices.Clone(in.Missing)
	out.Dismissed = slices.Clone(in.Dismissed)
	out.Prices = slices.Clone(in.Prices)
	for i := range out.Prices {
		out.Prices[i].Charges = slices.Clone(out.Prices[i].Charges)
	}
	out.Charging = slices.Clone(in.Charging)
	for i := range out.Charging {
		out.Charging[i].Total.Missing = slices.Clone(out.Charging[i].Total.Missing)
	}
	out.Stopped = slices.Clone(in.Stopped)
	out.CardOffers = slices.Clone(in.CardOffers)
	return out
}

func (b records) reviewUncached(r kernel.Reader) (Review, error) {
	var out Review
	household, err := b.searched(r)
	if err != nil {
		return out, err
	}
	if err := kernel.Turn(r); err != nil {
		return out, err
	}
	found, err := recurringreview.Discover(household)
	if err != nil {
		return out, err
	}
	if err := kernel.Turn(r); err != nil {
		return out, err
	}
	out.Missing, out.Dismissed = found.Missing, household.Decisions.Dismissed()
	for _, c := range recurringreview.Ordered(found.Candidates) {
		finding, err := b.found(c)
		if err != nil {
			return out, err
		}
		if strings.TrimSpace(finding.Name) == "" || strings.TrimSpace(finding.Signature) == "" {
			continue
		}
		if finding.Certainty == Unlikely {
			out.Weak = append(out.Weak, finding)
		} else {
			out.Found = append(out.Found, finding)
		}
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return out, err
	}
	if out.Charging, err = b.charging(cancelled); err != nil {
		return out, err
	}
	if err := kernel.Turn(r); err != nil {
		return out, err
	}
	if out.Stopped, err = b.stopped(found.CycleMatches); err != nil {
		return out, err
	}
	out.Prices, err = b.prices(r, household.Categories, household.Links)
	if err != nil {
		return out, err
	}
	if err := kernel.Turn(r); err != nil {
		return out, err
	}
	out.CardOffers, err = b.cardOffers(r, household.Payee)
	out.Count = len(out.Found) + len(out.Prices) + len(out.Charging) + len(out.Stopped) + len(out.CardOffers)
	return out, err
}

// searched gathers what the search for repeating charges reads.
func (b records) searched(r kernel.Reader) (recurringreview.Household, error) {
	out := recurringreview.Household{Accounts: b.Accounts, Transactions: b.Transactions, Recurring: b.Items, Rates: b.Rates, Now: b.now}
	var err error
	if out.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return out, err
	}
	if out.Links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return out, err
	}
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return out, err
	}
	out.Payee = payeealias.NewResolver(aliases).Resolve
	out.Decisions, err = decisions(r)
	return out, err
}

var (
	certainties = map[recurdiscover.Tier]Certainty{
		recurdiscover.TierLikely: Likely, recurdiscover.TierNeedsReview: Possible, recurdiscover.TierSilent: Unlikely,
	}
	rhythms = map[recurdiscover.Cadence]Rhythm{
		recurdiscover.CadenceEvery4Weeks: EveryFourWeeks, recurdiscover.CadenceSemiannual: TwiceAYear,
	}
)

func (b records) found(c recurdiscover.Candidate) (Found, error) {
	e, base := c.Evidence, b.base()
	out := Found{Signature: c.Signature, Name: c.Payee, Certainty: certainties[c.Tier],
		Amount: money.New(e.Amount.Typical, base), Low: money.New(e.Amount.LowMinor, base), High: money.New(e.Amount.HighMinor, base),
		Changed: e.Amount.Kind == recurdiscover.AmountStepped, Cadence: recurdiscover.DomainCadence(e.Cadence),
		Day: e.AnchorDay, By: e.PostsBy, MonthDays: e.MonthDays, Count: e.Count, First: e.FirstSeen, Last: e.LastSeen, AccountID: c.AccountID}
	out.Rhythm = cmp.Or(rhythms[e.Cadence], Rhythm(out.Cadence))
	if c.Direction == recurdiscover.Out {
		neg, err := out.Amount.NegChecked()
		if err != nil {
			return Found{}, err
		}
		out.Amount = neg
	}
	for _, a := range b.Accounts {
		if a.ID == c.AccountID {
			out.Account = a.Name
		}
	}
	out.Charges = slices.Grow(out.Charges, len(e.TxnIDs))
	for _, id := range e.TxnIDs {
		if t, ok := b.Payment(id); ok {
			out.Charges = append(out.Charges, Seen{
				TransactionID: id,
				Payee:         statementPayee(&t),
				Day:           t.Date,
				Amount:        t.Amount,
			})
		}
	}
	return b.asCharged(out)
}

// asCharged gives a finding the amounts of its charges. The search compares in the household's
// currency, and a yen subscription that is converted there and back does not cost what it did (#535).
// The usual amount is that of the last charge that comes closest to it.
func (b records) asCharged(f Found) (Found, error) {
	if len(f.Charges) == 0 {
		return f, nil
	}
	out, code, closest := f, f.Charges[0].Amount.Currency, int64(0)
	for i, c := range f.Charges {
		value, err := b.Value(c.Amount)
		if err != nil {
			return f, err
		}
		size, err := c.Amount.AbsChecked()
		if err != nil {
			return f, err
		}
		if value == nil || code == f.Amount.Currency || size.Currency != code {
			return f, nil
		}
		off, err := value.Sub(f.Amount)
		if err != nil {
			return f, err
		}
		if off, err = off.AbsChecked(); err != nil {
			return f, err
		}
		if i == 0 || off.Amount <= closest {
			out.Amount, closest = c.Amount, off.Amount
		}
		if i == 0 || size.Amount < out.Low.Amount {
			out.Low = size
		}
		if i == 0 || size.Amount > out.High.Amount {
			out.High = size
		}
	}
	return out, nil
}

// charging lists what still charges after it was cancelled. One last charge soon after is expected.
// An item-scoped cancellation is skipped when an active sibling schedule shares the same name.
func (b records) charging(cancelled []domain.SubscriptionCancellation) ([]StillCharging, error) {
	marked := cancelwatch.Mark(b.Items, cancelled)
	var watch []domain.SubscriptionCancellation
	itemByCancel := make(map[string]string, len(cancelled))
	for _, c := range cancelled {
		if c.ItemID != "" && slices.ContainsFunc(marked, func(other domain.Recurring) bool {
			return other.ID != c.ItemID && other.Active() && cancelwatch.SameName(other.Label, c.SubName)
		}) {
			continue
		}
		watch = append(watch, c)
		if c.ID != "" {
			itemByCancel[c.ID] = c.ItemID
		}
	}
	var out []StillCharging
	for _, c := range cancelwatch.StillCharging(cancelwatch.Check(watch, b.expensesAfter(watch), dateutil.WallClockUTC(b.now))) {
		sum := total{sum: money.Zero(b.base())}
		for _, charge := range c.Charges {
			value, err := b.Value(charge)
			if err != nil {
				return nil, err
			}
			if err := sum.add(value, charge.Currency); err != nil {
				return nil, err
			}
		}
		out = append(out, StillCharging{ItemID: itemByCancel[c.CancellationID], Name: c.Name, CancelledOn: c.CancelledOn, Count: c.ChargesSince, Total: sum.total(), Last: c.LastChargeOn})
	}
	return out, nil
}

// expensesAfter returns the expenses after the first of the cancellations. Those before it say nothing
// about whether one of them took effect, and are most of what a household has.
func (b records) expensesAfter(cancelled []domain.SubscriptionCancellation) []domain.Transaction {
	var first time.Time
	for _, c := range cancelled {
		if !c.CancelledOn.IsZero() && (first.IsZero() || c.CancelledOn.Before(first)) {
			first = c.CancelledOn
		}
	}
	if first.IsZero() {
		return nil
	}
	return picked(b.Transactions, func(t *domain.Transaction) bool { return t.Date.After(first) && t.IsExpense() })
}

// picked returns the transactions that keep says yes to. It counts them first, because a list that
// grows moves every record several times.
func picked(all []domain.Transaction, keep func(*domain.Transaction) bool) []domain.Transaction {
	var at []int
	for i := range all {
		if keep(&all[i]) {
			at = append(at, i)
		}
	}
	out := make([]domain.Transaction, len(at))
	for i, from := range at {
		out[i] = all[from]
	}
	return out
}

// stopped lists items in use whose payments no longer come. Where somebody cancelled the item that
// is what they wanted. Each commitment uses only its most recent cycle so an older historical cluster
// cannot mark an active item as stopped. Pay that did not come is in Page.Absent already.
func (b records) stopped(cycles []recurdiscover.CommitmentCycle) ([]Stopped, error) {
	absent, err := b.Absent()
	if err != nil {
		return nil, err
	}
	latest := make(map[string]recurdiscover.CommitmentCycle, len(cycles))
	var order []string
	for _, cycle := range cycles {
		prev, seen := latest[cycle.CommitmentID]
		if !seen {
			order = append(order, cycle.CommitmentID)
			latest[cycle.CommitmentID] = cycle
			continue
		}
		if cycle.Evidence.LastSeen.After(prev.Evidence.LastSeen) {
			latest[cycle.CommitmentID] = cycle
		}
	}
	var out []Stopped
	for _, id := range order {
		cycle := latest[id]
		item, ok := b.Item(id)
		if !ok || !item.Active() || txnclassify.PaysArchived(item, b.Accounts) ||
			slices.ContainsFunc(absent, func(d dues.Due) bool { return d.ItemID == id }) {
			continue
		}
		if stop, ok := recurdiscover.DetectStopped(item.ID, cycle.Evidence, b.now, lateDays); ok {
			out = append(out, Stopped{ItemID: item.ID, Name: item.Label, Last: stop.LastSeen, Missed: stop.MissedCount})
		}
	}
	return out, nil
}

// prices lists the items that became more expensive. Each is compared in its own currency, because
// a change of the exchange rate is not a change of the price.
func (b records) prices(r kernel.Reader, categories []domain.Category, links []domain.TxnLink) ([]PriceRise, error) {
	budgets, err := kernelread.HeldBudgets(r)
	if err != nil {
		return nil, err
	}
	preferences, err := kernelread.Preferences(r)
	if err != nil {
		return nil, err
	}
	matched := billMatchesByTxn(links)
	var out []PriceRise
	active := slices.DeleteFunc(slices.Clone(b.Items), func(item domain.Recurring) bool { return !item.Active() || txnclassify.PaysArchived(item, b.Accounts) })
	for _, c := range smartengine.CreepInOwnCurrency(smartengine.Input{Now: dateutil.WallClockUTC(b.now), Rates: b.Rates, Transactions: b.Transactions, Recurring: active}) {
		item, _ := b.Item(c.RecurringID)
		rise := PriceRise{ItemID: item.ID, Name: item.Label, Old: money.New(c.ExpectedMinor, c.Currency), New: money.New(c.NewMinor, c.Currency), Times: c.Cycles}
		if rise.Charges, rise.Linked, err = b.priceCharges(r, item, rise, matched); err != nil {
			return nil, err
		}
		if counting := budgeting.BudgetsOfBill(item, b.Accounts, categories, budgets); len(counting) > 0 {
			budget := counting[0]
			start := budgeting.AmountStart(budget, b.Today, preferences.WeekStartWeekday(), preferences.PayAnchor())
			if now, after, err := raised(budget.WithBaseCurrency(b.base()), item, rise.New, start, b.Rates); err == nil {
				rise.BudgetID, rise.Budget, rise.Now, rise.After = budget.ID, budget.Name, now, after
			}
		}
		out = append(out, rise)
	}
	slices.SortStableFunc(out, func(a, b PriceRise) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func statementPayee(t *domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

func billMatchesByTxn(links []domain.TxnLink) map[string][]string {
	out := map[string][]string{}
	for _, l := range links {
		if l.Kind != domain.TxnLinkBillMatch {
			continue
		}
		for _, txnID := range l.TxnIDs {
			out[txnID] = append(out[txnID], l.RecurringID)
		}
	}
	return out
}

func (b records) priceCharges(r kernel.Reader, item domain.Recurring, rise PriceRise, matched map[string][]string) ([]Seen, bool, error) {
	paidCount, err := register{Book: b.Book, now: b.now}.paymentCount(r, item.ID)
	if err != nil {
		return nil, false, err
	}
	expected := rise.Old.Amount
	threshold, maxAmt := max(expected+expected/100, expected+1), expected*3
	today := dateutil.CalendarDayUTC(b.now)
	samePayee := b.priceRisePayees(item, threshold, expected, today)
	var named, fallback []domain.Transaction
	for i := range b.Transactions {
		t := &b.Transactions[i]
		if t.IsTransfer() || !t.Amount.IsNegative() || (!b.now.IsZero() && dateutil.CalendarDayUTC(t.Date).After(today)) {
			continue
		}
		billID, hasBill := bills.RecurringIDFromAccount(t.BillAccountID)
		isLinked := (hasBill && billID == item.ID) || slices.Contains(matched[t.ID], item.ID)
		if (hasBill && billID != item.ID) || (!isLinked && len(matched[t.ID]) > 0) {
			continue
		}
		amt, ok := b.inItemCurrency(*t, rise.Old.Currency)
		if !ok || amt <= threshold || amt > maxAmt {
			continue
		}
		if isLinked || textutil.Names(statementPayee(t), item.Label) {
			named = append(named, *t)
		} else if item.CategoryID != "" && t.CategoryID == item.CategoryID && samePayee[payeebase.Key(*t)] {
			fallback = append(fallback, *t)
		}
	}
	chosen := named
	if len(chosen) == 0 {
		chosen = fallback
	}
	slices.SortStableFunc(chosen, func(a, b domain.Transaction) int { return a.Date.Compare(b.Date) })
	if limit := max(rise.Times, 1); len(chosen) > limit {
		chosen = chosen[len(chosen)-limit:]
	}
	out := make([]Seen, len(chosen))
	for i, t := range chosen {
		out[i] = Seen{TransactionID: t.ID, Payee: statementPayee(&t), Day: t.Date, Amount: t.Amount}
	}
	return out, paidCount > 0, nil
}

func (b records) inItemCurrency(t domain.Transaction, code string) (int64, bool) {
	if t.Amount.Currency == "" {
		return 0, false
	}
	absAmt, err := t.Amount.AbsChecked()
	if err != nil {
		return 0, false
	}
	conv, err := b.Rates.Convert(absAmt, code)
	if err != nil {
		return 0, false
	}
	return conv.Amount, true
}

func (b records) priceRisePayees(item domain.Recurring, threshold, expected int64, today time.Time) map[string]bool {
	known := map[string]bool{}
	if item.CategoryID == "" {
		return known
	}
	for i := range b.Transactions {
		t := &b.Transactions[i]
		if t.IsTransfer() || !t.Amount.IsNegative() || t.CategoryID != item.CategoryID || (!b.now.IsZero() && dateutil.CalendarDayUTC(t.Date).After(today)) {
			continue
		}
		if billID, hasBill := bills.RecurringIDFromAccount(t.BillAccountID); hasBill && billID != item.ID {
			continue
		}
		if amt, ok := b.inItemCurrency(*t, item.Amount.Currency); ok && amt <= threshold && expected-amt <= threshold-expected {
			if k := payeebase.Key(*t); k != "" {
				known[k] = true
			}
		}
	}
	return known
}

func decisions(r kernel.Reader) (recurringreview.Decisions, error) {
	return kernel.SavedBy(r, kernel.SettingValues, recurringreview.DecisionsKey, recurringreview.ParseDecisions)
}

func (s service) decide(ctx context.Context, name string, change func(recurringreview.Decisions) recurringreview.Decisions) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		known, err := decisions(tx)
		if err != nil {
			return err
		}
		raw, err := change(known).Encode()
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, recurringreview.DecisionsKey, raw)
	})
}

func (s service) Dismiss(ctx context.Context, signature, name string) (kernel.Receipt, error) {
	return s.do(ctx, "dismiss", func(tx *kernel.Tx) error {
		sig := plainname.Clean(strings.TrimSpace(signature))
		cleanName := plainname.Clean(strings.TrimSpace(name))
		if !kernel.Seen(sig) {
			return problem("name", ProblemName)
		}
		if utf8.RuneCountInString(sig) > domain.LongestText || utf8.RuneCountInString(cleanName) > domain.LongestText {
			return problem("name", ProblemName)
		}
		known, err := decisions(tx)
		if err != nil {
			return err
		}
		raw, err := known.Dismiss(sig, cleanName).Encode()
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, recurringreview.DecisionsKey, raw)
	})
}

func (s service) Restore(ctx context.Context, signature string) (kernel.Receipt, error) {
	return s.decide(ctx, "restore", func(d recurringreview.Decisions) recurringreview.Decisions { return d.Restore(signature) })
}

func (s service) Confirm(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "confirm", func(tx *kernel.Tx) error {
		clean := strings.ToLower(plainname.Clean(strings.TrimSpace(name)))
		if !kernel.Seen(clean) || utf8.RuneCountInString(clean) > domain.LongestText {
			return problem("name", ProblemName)
		}
		confirmed, err := confirmedNames(tx)
		if err != nil {
			return err
		}
		confirmed[clean] = true
		raw, err := json.Marshal(slices.Sorted(maps.Keys(confirmed)))
		if err != nil {
			return fmt.Errorf("recurring: remember the confirmed subscription: %w", err)
		}
		return kernel.SetValue(tx, kernel.Values, confirmedKey, string(raw))
	})
}

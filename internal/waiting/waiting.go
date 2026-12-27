// SPDX-License-Identifier: MIT

// Package waiting knows the transfers that somebody decided on Allocate and still has to make. Until
// then the money is in the account it comes from, and no page offers it again (#570).
//
// An entry of an older version does not say where its money is. It stays on the list, and nothing is
// taken off any account for it.
package waiting

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Counts reports whether a waiting transfer still counts: neither its source nor its destination is
// an archived account. An account missing from lookup counts as not archived, so member-scoped views
// and older entries whose account is unknown keep working.
func Counts(e domain.Earmark, account func(id string) (domain.Account, bool)) bool {
	if e.FromID != "" {
		if from, ok := account(e.FromID); ok && from.Archived {
			return false
		}
	}
	if e.DestinationID != "" {
		if to, ok := account(e.DestinationID); ok && to.Archived {
			return false
		}
	}
	return true
}

// Filter returns the waiting transfers for which Counts reports true.
func Filter(all []domain.Earmark, account func(id string) (domain.Account, bool)) []domain.Earmark {
	if len(all) == 0 {
		return nil
	}
	var out []domain.Earmark
	for _, e := range all {
		if Counts(e, account) {
			out = append(out, e)
		}
	}
	return out
}

// Active returns the waiting transfers that still count for accounts (see Counts).
func Active(all []domain.Earmark, accounts []domain.Account) []domain.Earmark {
	if len(all) == 0 {
		return nil
	}
	byID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		byID[a.ID] = a
	}
	return Filter(all, func(id string) (domain.Account, bool) { a, ok := byID[id]; return a, ok })
}

// Open returns the waiting transfers that are still open on today: neither endpoint account is
// archived (see Counts), and no transfer booked on or before today that came after the
// decision (settles) has settled it yet. Because settlement is derived on read, any transfer settles a waiting transfer
// from its own day on however it arrived (made, paired, imported, edited, or synced), and undoing,
// ending, or removing the transfer brings the waiting transfer back.
func Open(all []domain.Earmark, accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, today time.Time) ([]domain.Earmark, error) {
	if len(all) == 0 {
		return nil, nil
	}
	byID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		byID[a.ID] = a
	}
	lookup := func(id string) (domain.Account, bool) { a, ok := byID[id]; return a, ok }
	active := Filter(all, lookup)
	if len(active) == 0 || len(transactions) == 0 {
		return active, nil
	}
	day := dateutil.CalendarDayUTC(today)
	var transfers []domain.Transaction
	for _, t := range transactions {
		if t.TransferAccountID == "" {
			continue
		}
		if !today.IsZero() && dateutil.CalendarDayUTC(t.Date).After(day) {
			continue
		}
		transfers = append(transfers, t)
	}
	if len(transfers) == 0 {
		return active, nil
	}
	slices.SortFunc(transfers, func(a, b domain.Transaction) int {
		return cmp.Or(
			dateutil.CalendarDayUTC(a.Date).Compare(dateutil.CalendarDayUTC(b.Date)),
			a.Date.Compare(b.Date),
			cmp.Compare(a.ID, b.ID),
		)
	})
	made, err := Made(active, transfers, lookup, rates)
	if err != nil || len(made) == 0 {
		return active, err
	}
	done := make(map[string]bool, len(made))
	for _, id := range made {
		done[id] = true
	}
	out := make([]domain.Earmark, 0, len(active)-len(made))
	for _, e := range active {
		if !done[e.ID] {
			out = append(out, e)
		}
	}
	return out, nil
}

// Since is the day a transfer was decided. A transfer from before does not make it.
func Since(e domain.Earmark) time.Time { return dateutil.CalendarDayUTC(e.CreatedAt) }

// knownDays is how far back Known looks. An older one is only in the way of a decision once its date is
// corrected by more than that.
const knownDays = 31

// Known returns the transactions that have brought money to an account by today, for a decision that is
// made now. One of today would look like a transfer that carries the decision out, and so would one of
// the days before once its date is corrected or its other side is found.
func Known(place domain.Account, transactions []domain.Transaction, today time.Time) []string {
	today = dateutil.CalendarDayUTC(today)
	since := today.AddDate(0, 0, -knownDays)
	var out []string
	for _, t := range transactions {
		day := dateutil.CalendarDayUTC(t.Date)
		if t.AccountID == place.ID && !day.After(today) && !day.Before(since) && brings(t, place) {
			out = append(out, t.ID)
		}
	}
	slices.Sort(out)
	return out
}

// brings reports whether a transaction adds to what an account holds or takes from what is owed on it.
func brings(t domain.Transaction, place domain.Account) bool {
	return t.Amount.IsPositive() == (place.InflowSign() > 0) && !t.Amount.IsZero()
}

// settles reports whether a transfer can carry a decision out: it goes to the same place, is not from a
// day before, and was not there yet when the decision was made.
func settles(t domain.Transaction, e domain.Earmark) bool {
	return e.DestinationID == t.AccountID && !dateutil.CalendarDayUTC(t.Date).Before(Since(e)) && !slices.Contains(e.KnownTxnIDs, t.ID)
}

// Amount is what leaves, in the currency of the account it comes from.
func Amount(e domain.Earmark) money.Money {
	if e.Amount.Currency == "" {
		return money.New(e.Amount.Amount, e.Currency)
	}
	return e.Amount
}

// Arrives is what gets to an account in its currency. For an entry of an older version it is worked
// out at the rate of today, and known is false without one.
func Arrives(e domain.Earmark, code string, rates currency.Rates) (amount money.Money, known bool, err error) {
	from := Amount(e)
	if e.Arrives != nil {
		from = *e.Arrives
	}
	converted, err := rates.Convert(from, code)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return money.Zero(code), false, nil
	}
	return converted, err == nil, err
}

// Leaving adds up what still has to leave each account, by its id and in its currency. due is how much
// of the money that goes from one account to another is taken off already, because a bill for it is
// due, or zero: paying off a card also pays its minimum.
func Leaving(all []domain.Earmark, due func(fromID, toID string) money.Money) (map[string]money.Money, error) {
	out := map[string]money.Money{}
	for _, way := range ways(all) {
		amount, err := sum(way, Amount)
		if err == nil {
			amount, err = without(amount, due(way[0].FromID, way[0].DestinationID))
		}
		if err != nil {
			return nil, err
		}
		if so, ok := out[way[0].FromID]; ok {
			if amount, err = amount.Add(so); err != nil {
				return nil, err
			}
		}
		out[way[0].FromID] = amount
	}
	return out, nil
}

// TakenOff returns what is not there to spend any more, because it goes from accounts that hold money
// to spend to places that do not. Each amount is in the currency of its place. due is how much of what
// goes to a place is taken off already, as a bill.
func TakenOff(all []domain.Earmark, spendable func(accountID string) bool, due func(accountID string) money.Money) ([]money.Money, error) {
	leaves := slices.DeleteFunc(slices.Clone(all), func(e domain.Earmark) bool {
		return e.FromID == "" || !spendable(e.FromID) || spendable(e.DestinationID)
	})
	for i := range leaves {
		leaves[i].FromID = "any" // The money for one place counts together, wherever it is.
	}
	var out []money.Money
	for _, way := range ways(leaves) {
		amount, err := sum(way, arrives)
		if err == nil {
			amount, err = without(amount, due(way[0].DestinationID))
		}
		if err != nil {
			return nil, err
		}
		if amount.IsPositive() {
			out = append(out, amount)
		}
	}
	return out, nil
}

func arrives(e domain.Earmark) money.Money {
	if e.Arrives != nil {
		return *e.Arrives
	}
	return Amount(e)
}

// ways groups the entries that say where their money is by the two accounts they are between.
func ways(all []domain.Earmark) [][]domain.Earmark {
	at := map[[2]string]int{}
	var out [][]domain.Earmark
	for _, e := range all {
		if e.FromID == "" {
			continue
		}
		way := [2]string{e.FromID, e.DestinationID}
		if _, ok := at[way]; !ok {
			at[way], out = len(out), append(out, nil)
		}
		out[at[way]] = append(out[at[way]], e)
	}
	return out
}

func sum(entries []domain.Earmark, of func(domain.Earmark) money.Money) (money.Money, error) {
	total := money.Zero(of(entries[0]).Currency)
	for _, e := range entries {
		var err error
		if total, err = total.Add(of(e)); err != nil {
			return total, err
		}
	}
	return total, nil
}

// without takes off what is taken off elsewhere. An amount in another currency is taken off nothing,
// so that the money rather counts as gone twice than as there twice.
func without(amount, due money.Money) (money.Money, error) {
	if due.Currency != amount.Currency || !due.IsPositive() {
		return amount, nil
	}
	left, err := amount.Sub(due)
	if err != nil || left.IsNegative() {
		return money.Zero(amount.Currency), err
	}
	return left, nil
}

// Made returns the ids of the entries that new transactions make true. A transaction does so when it
// brings money into the place as a transfer, on the day of the entry or later, and was not there yet when
// the entry was made (settles). It counts for the entry that is just as much. Without one it counts for the oldest entries, as long as its money lasts:
// somebody may pay two decisions in one go. formal/allocation/Share.tla shows why the order matters.
func Made(all []domain.Earmark, added []domain.Transaction, account func(id string) (domain.Account, bool), rates currency.Rates) ([]string, error) {
	open := Filter(all, account)
	slices.SortFunc(open, func(a, b domain.Earmark) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	var made []string
	for _, t := range added {
		place, ok := account(t.AccountID)
		if !ok || t.TransferAccountID == "" || t.Amount.Currency != place.Currency {
			continue
		}
		comes, err := t.Amount.Mul(place.InflowSign())
		if err != nil {
			return nil, err
		}
		makes, err := covered(open, t, place.Currency, comes.Amount, rates)
		if err != nil {
			return nil, err
		}
		made = append(made, makes...)
		open = slices.DeleteFunc(open, func(e domain.Earmark) bool { return slices.Contains(makes, e.ID) })
	}
	return made, nil
}

// covered returns the entries that the money of one transfer makes true. open has the oldest first.
func covered(open []domain.Earmark, t domain.Transaction, code string, comes int64, rates currency.Rates) ([]string, error) {
	var makes []string
	left := comes
	for _, e := range open {
		if !settles(t, e) {
			continue
		}
		should, known, err := Arrives(e, code, rates)
		switch {
		case err != nil:
			return nil, err
		case !known || !should.IsPositive():
			continue
		case should.Amount == comes:
			return []string{e.ID}, nil
		case should.Amount <= left:
			makes, left = append(makes, e.ID), left-should.Amount
		}
	}
	return makes, nil
}

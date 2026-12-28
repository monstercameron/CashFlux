// SPDX-License-Identifier: MIT

// Package waiting knows the transfers that somebody decided on Allocate and still has to make. Until
// then the money is in the account it comes from, and no page offers it again (#570).
//
// An entry of an older version does not say where its money is. It stays on the list, and nothing is
// taken off any account for it.
package waiting

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// Counts reports whether a waiting transfer still counts: neither its source nor its destination is
// an archived account. An account missing from lookup counts as not archived, so member-scoped views
// and older entries whose account is unknown keep working. One that is not InTheirCurrencies does not count either.
func Counts(e domain.Earmark, account func(id string) (domain.Account, bool)) bool {
	if !InTheirCurrencies(e, account) {
		return false
	}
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

// InTheirCurrencies reports whether the amount of a waiting transfer is in the currency of the account that holds the
// money, and what arrives in that of the one that gets it. Others can only come from a damaged file. No sum could be
// made with them, and the app names them on every page, see kernelread/unusable.
func InTheirCurrencies(e domain.Earmark, account func(id string) (domain.Account, bool)) bool {
	if from, ok := account(e.FromID); ok && e.Amount.Currency != from.Currency {
		return false
	}
	to, ok := account(e.DestinationID)
	return e.Arrives == nil || ok && e.Arrives.Currency == to.Currency || !ok && currency.Valid(e.Arrives.Currency)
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
// archived (see Counts), and no transfer of which a side is booked on or before today, and that came after the
// decision (settles), has settled it yet. Because settlement is derived on read, any transfer settles a waiting transfer
// from its own day on however it arrived (made, paired, imported, edited, or synced), and undoing,
// ending, or removing the transfer brings the waiting transfer back. A bank can take money days before another one
// books it. It is gone from its account by then, so it counts from the first of the two days.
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
	if len(active) == 0 {
		return active, nil
	}
	// Only what can settle an entry is looked at: in ten years there are thousands of transfers, and next to none are
	// newer than a decision.
	moves := moved(func(t *domain.Transaction) bool {
		return slices.ContainsFunc(active, func(e domain.Earmark) bool { return settles(t, e) })
	}, transactions, rates, accounts)
	if day := dateutil.CalendarDayUTC(today); !today.IsZero() {
		moves = slices.DeleteFunc(moves, func(m Move) bool { return m.day().After(day) })
	}
	if len(moves) == 0 {
		return active, nil
	}
	made, err := Made(active, moves, lookup, rates)
	if err != nil || len(made) == 0 {
		return active, err
	}
	return slices.DeleteFunc(slices.Clone(active), func(e domain.Earmark) bool { return slices.Contains(made, e.ID) }), nil
}

// Move is a transfer as the place sees it that gets the money.
type Move struct {
	// In is the side that brings the money, and Out the one that takes it from its account. Out is nil when
	// nobody knows it.
	In  domain.Transaction
	Out *domain.Transaction
}

// moved returns the transfers whose side that brings the money is wanted, in the order of their days.
func moved(wanted func(in *domain.Transaction) bool, transactions []domain.Transaction, rates currency.Rates, accounts []domain.Account) []Move {
	var in []domain.Transaction
	for i := range transactions {
		if t := &transactions[i]; t.TransferAccountID != "" && wanted(t) {
			in = append(in, *t)
		}
	}
	if len(in) == 0 {
		return nil
	}
	sides := transferpair.NewSidesFor(in, transactions, rates, accounts...)
	out := make([]Move, len(in))
	for i := range in {
		out[i].In = in[i]
		if other, ok := sides.Of(in[i].ID); ok {
			out[i].Out = &other
		}
	}
	slices.SortFunc(out, func(a, b Move) int {
		return cmp.Or(a.day().Compare(b.day()), a.In.Date.Compare(b.In.Date), cmp.Compare(a.In.ID, b.In.ID))
	})
	return out
}

// day is the first day on which some of the transfer is booked.
func (m Move) day() time.Time {
	day := dateutil.CalendarDayUTC(m.In.Date)
	if m.Out != nil {
		if left := dateutil.CalendarDayUTC(m.Out.Date); left.Before(day) {
			return left
		}
	}
	return day
}

// left is what the transfer took from an account, in the currency of that account. It is not known without
// that side.
func (m Move) left() (money.Money, bool) {
	if m.Out == nil {
		return money.Money{}, false
	}
	amount, err := m.Out.Amount.AbsChecked()
	return amount, err == nil && amount.IsPositive()
}

// Since is the day a transfer was decided. A transfer from before does not make it.
func Since(e domain.Earmark) time.Time { return dateutil.CalendarDayUTC(e.CreatedAt) }

// knownDays is how far back Known looks. An older one is only in the way of a decision once its date is
// corrected by more than that.
const knownDays = 31

// Known returns the transactions that have brought money to an account by today, for a decision that is
// made now. One of today would look like a transfer that carries the decision out, and so would one of
// the days before once its date is corrected or its other side is found. One that is booked later belongs to
// them when the money has left the other account by today.
func Known(place domain.Account, accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, today time.Time) []string {
	today = dateutil.CalendarDayUTC(today)
	since := today.AddDate(0, 0, -knownDays)
	var out []string
	add := func(t domain.Transaction, day time.Time) {
		if t.AccountID == place.ID && !day.After(today) && !day.Before(since) && brings(t, place) {
			out = append(out, t.ID)
		}
	}
	for _, t := range transactions {
		add(t, dateutil.CalendarDayUTC(t.Date))
	}
	for _, m := range moved(func(t *domain.Transaction) bool { return t.AccountID == place.ID }, transactions, rates, accounts) {
		add(m.In, m.day())
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// brings reports whether a transaction adds to what an account holds or takes from what is owed on it.
func brings(t domain.Transaction, place domain.Account) bool {
	return t.Amount.IsPositive() == (place.InflowSign() > 0) && !t.Amount.IsZero()
}

// settles reports whether a transfer can carry a decision out: it goes to the same place, is not from a
// day before, and was not there yet when the decision was made.
func settles(t *domain.Transaction, e domain.Earmark) bool {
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
	if currency.NoRate(err) {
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

// Made returns the ids of the entries that transfers make true. A transfer does so when it
// brings money into the place, on the day of the entry or later, and was not there yet when
// the entry was made (settles). It counts for the entry that is just as much (Move.makes). Without one it counts for the
// oldest entries, as long as its money lasts: somebody may pay two decisions in one go. formal/allocation/Share.tla
// shows why the order matters.
func Made(all []domain.Earmark, moves []Move, account func(id string) (domain.Account, bool), rates currency.Rates) ([]string, error) {
	open := Filter(all, account)
	slices.SortFunc(open, func(a, b domain.Earmark) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	var made []string
	for _, m := range moves {
		place, ok := account(m.In.AccountID)
		if !ok || m.In.TransferAccountID == "" || m.In.Amount.Currency != place.Currency {
			continue
		}
		comes, err := m.In.Amount.Mul(place.InflowSign())
		if err != nil {
			return nil, err
		}
		if !comes.IsPositive() {
			continue
		}
		makes, err := m.makes(open, comes, rates)
		if err != nil {
			return nil, err
		}
		made = append(made, makes...)
		open = slices.DeleteFunc(open, func(e domain.Earmark) bool { return slices.Contains(makes, e.ID) })
	}
	return made, nil
}

// asked is what an entry asks of one transfer.
type asked struct {
	id string
	// takes is the part of the transfer that carries it out, measured like the whole of it: by what left the
	// account, or by what arrives when nobody knows what left.
	takes int64
	// decided says that takes is the amount that somebody decided to move out of this account.
	decided bool
	// arrives is what was expected at the place, or zero without an exchange rate.
	arrives int64
}

// makes returns the entries that one transfer makes true. open has the oldest first. What was decided is an
// amount that leaves an account. So an entry is done when just that much left it, whatever the bank made of it in
// another currency, or when just what was expected arrives. Then the transfer is for that entry alone. Otherwise
// what left it is used up from the oldest entry on, and when that is not enough for any, one is done for which as
// much arrives as was expected, because the rate was better.
func (m Move) makes(open []domain.Earmark, comes money.Money, rates currency.Rates) ([]string, error) {
	whole, known := m.left()
	if !known {
		whole = comes
	}
	var all []asked
	for _, e := range open {
		if !settles(&m.In, e) {
			continue
		}
		one, err := m.asks(e, whole, comes, rates)
		if err != nil {
			return nil, err
		}
		if one.takes > 0 {
			all = append(all, one)
		}
	}
	for _, just := range []func(asked) bool{
		func(a asked) bool { return a.decided && a.takes == whole.Amount },
		func(a asked) bool { return a.arrives == comes.Amount },
	} {
		if i := slices.IndexFunc(all, just); i >= 0 {
			return []string{all[i].id}, nil
		}
	}
	var out []string
	lasts := whole.Amount
	for _, a := range all {
		if a.takes <= lasts {
			out, lasts = append(out, a.id), lasts-a.takes
		}
	}
	if len(out) == 0 {
		if i := slices.IndexFunc(all, func(a asked) bool { return a.arrives > 0 && a.arrives <= comes.Amount }); i >= 0 {
			return []string{all[i].id}, nil
		}
	}
	return out, nil
}

// asks says what an entry asks of a transfer of which whole left and comes arrives. It takes nothing when
// that is not known.
func (m Move) asks(e domain.Earmark, whole, comes money.Money, rates currency.Rates) (asked, error) {
	out := asked{id: e.ID}
	should, known, err := Arrives(e, comes.Currency, rates)
	if err != nil {
		return out, err
	}
	if known && should.IsPositive() {
		out.arrives = should.Amount
	}
	if amount := Amount(e); m.Out != nil && e.FromID == m.Out.AccountID && amount.Currency == whole.Currency {
		out.takes, out.decided = amount.Amount, true
		return out, nil
	}
	// The money of the entry is elsewhere, or nobody knows where. Its part of what left is as large as its part of
	// what arrives.
	out.takes, err = money.MulDiv(out.arrives, whole.Amount, comes.Amount, money.RoundCeiling)
	return out, err
}

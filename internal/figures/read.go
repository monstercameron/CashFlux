// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"time"

	countedpkg "github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Records are what figures are worked out from.
type Records struct {
	// Data holds the records in view. Its time, period and ledger are ignored: Of sets them.
	Data engineenv.Data
	// All are the transactions of the whole household when Data holds only some of them, because a
	// refund and its purchase can lie in different accounts. Nil means that Data holds all.
	All   []domain.Transaction
	Links []domain.TxnLink
	// AllAccounts holds every account of the household (including archived accounts) when Data.Accounts
	// is narrowed to a member, so payment ownership resolves solo accounts the same way on every page.
	AllAccounts []domain.Account
	// MemberID is set by of when reading figures for one member.
	MemberID string
	// Lines are all transactions of the whole household with what each counts for, when somebody has
	// worked that out already with the rates of Data. Nil means that it is still to be done.
	Lines *lookback.Book
	// Own are the household's own definitions.
	Own []Definition
}

// Window is the time figures are about. Balances are those at the end of Today, which is the last day of
// a period that is over. What was spent or came in is counted from From to To, both included, and never
// after Today. Which refunds are known does not depend on it: money that came back since then lowers what
// was spent in the period, as on every page, from Data.Now of the Records on.
type Window struct{ Today, From, To time.Time }

// MonthOf returns the window of the calendar month of a day.
func MonthOf(day time.Time) Window {
	p := lookback.Month(day)
	return Window{Today: dateutil.CalendarDayUTC(day), From: p.From, To: p.To}
}

// period is the days whose payments are counted.
func (w Window) period() lookback.Period {
	return lookback.Period{From: dateutil.CalendarDayUTC(w.From), To: dateutil.CalendarDayUTC(w.To)}
}

// lastMonth is the month before the one that Today is in.
func (w Window) lastMonth() lookback.Period {
	return lookback.Month(lookback.Month(dateutil.CalendarDayUTC(w.Today)).From.AddDate(0, 0, -1))
}

// shopDays are the days up to Today in which the largest shop is looked for.
func (w Window) shopDays() lookback.Period {
	today := dateutil.CalendarDayUTC(w.Today)
	return lookback.Period{From: today.AddDate(0, 0, -engineenv.AssistantMerchantWindowDays), To: today}
}

// Since returns the first day that Records.Lines must have for the figures of a window, seen from today. With
// fewer days, a figure would silently count only a part of its payments.
func (w Window) Since(today time.Time) time.Time {
	since := w.period().Before(today).From
	for _, days := range []lookback.Period{w.lastMonth(), w.shopDays()} {
		if days.From.Before(since) {
			since = days.From
		}
	}
	return since
}

// Household is every figure of a household at one moment.
type Household struct {
	*Set
	// BuiltIn describes the figures of CashFlux by name.
	BuiltIn map[string]About
	// Decimals is how many decimals the main currency has.
	Decimals int
}

// Of works out the figures of a window. A currency without an exchange rate is no error: what it
// has a part in names it. The error is an amount too large to work with.
func Of(r Records, w Window) (*Household, error) {
	s, err := Open(r)
	if err != nil {
		return nil, err
	}
	return s.In(w)
}

// Vars returns the figures as the plain numbers that conditions compare, laid over those the engine
// worked out by itself. A figure that has no value, or leaves out a currency without a rate, is taken
// out: a condition that names it then fails and says so, instead of acting on a part of the money.
func (h *Household) Vars(engine map[string]float64) map[string]float64 {
	for name := range engine {
		if _, err := h.Unit(name); ProblemOf(err) != nil && ProblemOf(err).Reason == Unknown {
			continue
		}
		v, err := h.Value(name)
		problem := ProblemOf(err)
		switch {
		case problem != nil && problem.Reason != NoValue:
			// A definition from before units were checked keeps the engine's value.
		case err != nil, len(v.Missing) > 0:
			delete(engine, name)
		default:
			engine[name] = v.Float()
		}
	}
	if v, err := h.Value(ThisMonth); err == nil && v.Unit == Month {
		engine[ThisMonth] = v.Float()
	}
	return engine
}

// OfMember works out the figures of one member and what everybody shares. A figure that names a
// record, such as the balance of an account, is about that record whoever looks.
func OfMember(r Records, w Window, memberID string) (*Household, error) {
	s, err := OpenFor(r, memberID)
	if err != nil {
		return nil, err
	}
	return s.In(w)
}

// of limits records to those of one member and what everybody shares, as Home does.
func (r Records) of(memberID string) Records {
	theirs := func(ownerID string) bool { return domain.InViewOf(ownerID, memberID) }
	d := r.Data
	// The amount to keep is about the cash of the whole household, so it does not count for one member.
	d.Keep = money.Money{}
	r.All = r.everything()
	r.AllAccounts = r.allAccounts()
	d.AllAccounts = r.AllAccounts
	r.MemberID = memberID
	d.Accounts = slices.DeleteFunc(slices.Clone(d.Accounts), func(a domain.Account) bool {
		return !a.InViewOf(memberID)
	})
	d.Budgets = slices.DeleteFunc(slices.Clone(d.Budgets), func(b domain.Budget) bool { return !theirs(b.OwnerID) })
	d.Goals = slices.DeleteFunc(slices.Clone(d.Goals), func(g domain.Goal) bool { return !theirs(g.OwnerID) })
	d.Tasks = slices.DeleteFunc(slices.Clone(d.Tasks), func(t domain.Task) bool { return !theirs(t.MemberID) })
	r.Data = d
	mine := r.inView()
	r.Data.Transactions = slices.DeleteFunc(slices.Clone(d.Transactions), func(t domain.Transaction) bool { return !mine[t.AccountID] })
	return r
}

// value turns a figure that was read into an exact one. The engine gives amounts in major units;
// every amount is a whole number of minor units, which rounding finds again up to mostExact. It is false for a figure that could not be read.
func (h *Household) value(a About, read reading) (Value, bool) {
	raw, known := read.values[a.Name]
	missing := read.missing[a.Name]
	switch {
	case !known && a.Unit == Amount && len(missing) > 0:
		// Everything in it is in a currency without a rate.
		return Money(0, h.Decimals, missing...), true
	case !known:
		return Value{}, false
	}
	exact, ok := new(big.Rat).SetString(strconv.FormatFloat(raw, 'g', -1, 64))
	if !ok {
		return Value{}, false
	}
	if a.Unit == Amount {
		minor := halfAway(exact.Mul(exact, new(big.Rat).SetInt(powerOfTen(h.Decimals))))
		if minor.CmpAbs(mostExact) > 0 {
			return Value{}, false
		}
		return Money(minor.Int64(), h.Decimals, missing...), true
	}
	return Value{Unit: a.Unit, exact: exact, Missing: missing}, true
}

// mostExact is the largest number of minor units that is certain to come back from a float64 of major
// units: dividing by a power of ten and writing the shortest decimal each lose at most a 2^53rd part.
var mostExact = new(big.Int).Lsh(big.NewInt(1), 51)

// flows returns what came in and was spent. They come from the same calculation as on every other page,
// which takes refunds off and leaves out what somebody marked to leave out.
func (s *Source) flows(w Window) (map[string]Value, error) {
	book := s.book.Through(w.Today)
	period := w.period()
	flow, err := book.Flow(period)
	if err != nil {
		return nil, fmt.Errorf("figures: %w", err)
	}
	before, err := book.Flow(period.Before(s.today()))
	if err != nil {
		return nil, fmt.Errorf("figures: %w", err)
	}
	values := map[string]Value{}
	for name, sum := range map[string]lookback.Sum{
		"income": flow.In, "expense": flow.Out, "report_prev_income": before.In, "report_prev_spend": before.Out,
	} {
		values[name] = Money(sum.Amount.Amount, s.decimals, sum.NoRate...)
	}
	last := w.To
	if last.After(w.Today) {
		last = w.Today
	}
	values[ThisMonth] = InMonth(last)
	values["income_count"], values["expense_count"] = Count(flow.In.Count), Count(flow.Out.Count)
	return values, nil
}

// book returns the transactions in view with what each counts for.
func (r Records) book(rates currency.Rates, today time.Time) (*lookback.Book, error) {
	asked := lookback.Asked{}
	if r.MemberID != "" {
		accts := r.accountIndex()
		memberID := r.MemberID
		asked.Line = func(t domain.Transaction, line countedpkg.Line) bool {
			return t.LineBelongsTo(line.Split, accts[t.AccountID], memberID)
		}
	} else if r.All != nil {
		mine := r.inView()
		asked.Account = func(id string) bool { return mine[id] }
	}
	var book *lookback.Book
	var err error
	if r.Lines != nil {
		book, err = r.Lines.AsOf(today).Of(asked)
	} else {
		book, err = lookback.New(r.everything(), r.Links, rates, today, asked)
	}
	if err != nil {
		return nil, fmt.Errorf("figures: %w", err)
	}
	return book, nil
}

// allAccounts returns every account of the household, including archived ones.
func (r Records) allAccounts() []domain.Account {
	if r.AllAccounts != nil {
		return r.AllAccounts
	}
	return r.Data.Accounts
}

func (r Records) accountIndex() map[string]domain.Account {
	all := r.allAccounts()
	out := make(map[string]domain.Account, len(all))
	for _, a := range all {
		out[a.ID] = a
	}
	return out
}

// everything is every transaction of the household.
func (r Records) everything() []domain.Transaction {
	if r.All != nil {
		return r.All
	}
	return r.Data.Transactions
}

// inView are the ids of the accounts in view.
func (r Records) inView() map[string]bool {
	mine := make(map[string]bool, len(r.Data.Accounts))
	for _, account := range r.Data.Accounts {
		mine[account.ID] = true
	}
	return mine
}

// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// Records are what figures are worked out from.
type Records struct {
	// Data holds the records in view. Its time, period and ledger are ignored: Of sets them.
	Data engineenv.Data
	// All are the transactions of the whole household when Data holds only some of them, because a
	// refund and its purchase can lie in different accounts. Nil means that Data holds all.
	All   []domain.Transaction
	Links []domain.TxnLink
	// Own are the household's own definitions.
	Own []Definition
}

// Window is the time figures are about. Balances are those at the end of Today. What was spent or
// came in is counted from From to To, both included, and never after Today.
type Window struct{ Today, From, To time.Time }

// MonthOf returns the window of the calendar month of a day.
func MonthOf(day time.Time) Window {
	p := lookback.Month(day)
	return Window{Today: dateutil.CalendarDayUTC(day), From: p.From, To: p.To}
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
	d := r.Data
	if d.Rates.Base == "" {
		d.Rates.Base = "USD"
	}
	d.Now, d.PeriodStart, d.PeriodEnd = w.Today, w.From, w.To.AddDate(0, 0, 1)
	d.Molecules = nil
	out := &Household{BuiltIn: map[string]About{}, Decimals: currency.Decimals(d.Rates.Base)}
	about := describe(d)
	for _, a := range about {
		out.BuiltIn[a.Name] = a
	}
	read := measure(r, d)
	definitions := append(builtIn(d), r.Own...)
	defined := map[string]bool{}
	for _, definition := range definitions {
		defined[definition.Name] = true
	}
	values := make(map[string]Value, len(about))
	var without []About
	for _, a := range about {
		if defined[a.Name] {
			continue
		}
		v, ok := out.value(a, read)
		if !ok {
			without = append(without, a)
			continue
		}
		values[a.Name] = v
	}
	if err := flows(values, r, d, w); err != nil {
		return nil, err
	}
	out.Set = NewSet(values, definitions...)
	for _, a := range without {
		if _, ok := values[a.Name]; !ok {
			out.Without(a.Name, a.Unit)
		}
	}
	return out, nil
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
	whole, err := Of(r, w)
	if err != nil {
		return nil, err
	}
	part, err := Of(r.of(memberID), w)
	if err != nil {
		return nil, err
	}
	// The interest is a sum over the member's own debts, by names that are replaced below.
	if interest, err := part.Value(interestTotal); err == nil {
		part.values[interestTotal] = interest
	}
	for name, about := range whole.BuiltIn {
		if about.Of == "" || about.Subject == OfFields {
			continue
		}
		part.BuiltIn[name] = about
		delete(part.values, name)
		delete(part.missing, name)
		delete(part.formulas, name)
		if v, ok := whole.values[name]; ok {
			part.values[name] = v
		}
		if unit, ok := whole.missing[name]; ok {
			part.missing[name] = unit
		}
		if d, ok := whole.formulas[name]; ok {
			part.formulas[name] = &defined{formula: d.formula, unread: d.unread}
		}
	}
	return part, nil
}

// of limits records to those of one member and what everybody shares, as Home does.
func (r Records) of(memberID string) Records {
	theirs := func(ownerID string) bool {
		return ownerID == memberID || ownerID == "" || ownerID == domain.GroupOwnerID
	}
	d := r.Data
	r.All = r.everything()
	d.Accounts = slices.DeleteFunc(slices.Clone(d.Accounts), func(a domain.Account) bool {
		return a.OwnerID != memberID && a.OwnerID != domain.GroupOwnerID && a.Scope != domain.ScopeShared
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

// flows sets what came in and was spent. They come from the same calculation as on every other page,
// which takes refunds off and leaves out what somebody marked to leave out.
func flows(values map[string]Value, r Records, d engineenv.Data, w Window) error {
	book, err := r.book(d.Rates, w.Today)
	if err != nil {
		return fmt.Errorf("figures: %w", err)
	}
	period := lookback.Period{From: dateutil.CalendarDayUTC(w.From), To: dateutil.CalendarDayUTC(w.To)}
	flow, err := book.Flow(period)
	if err != nil {
		return fmt.Errorf("figures: %w", err)
	}
	before, err := book.Flow(period.DaysBefore())
	if err != nil {
		return fmt.Errorf("figures: %w", err)
	}
	decimals := currency.Decimals(d.Rates.Base)
	for name, sum := range map[string]lookback.Sum{
		"income": flow.In, "expense": flow.Out, "report_prev_income": before.In, "report_prev_spend": before.Out,
	} {
		values[name] = Money(sum.Amount.Amount, decimals, sum.NoRate...)
	}
	last := w.To
	if last.After(w.Today) {
		last = w.Today
	}
	values[ThisMonth] = InMonth(last)
	values["income_count"], values["expense_count"] = Count(flow.In.Count), Count(flow.Out.Count)
	return nil
}

// book returns the transactions in view with what each counts for.
func (r Records) book(rates currency.Rates, today time.Time) (*lookback.Book, error) {
	asked := lookback.Asked{}
	if r.All != nil {
		mine := r.inView()
		asked.Account = func(id string) bool { return mine[id] }
	}
	return lookback.New(r.everything(), r.Links, rates, today, asked)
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

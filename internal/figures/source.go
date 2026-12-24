// SPDX-License-Identifier: MIT

package figures

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// Source is the records of a household made ready to read several windows from, such as the months of a
// chart. What does not depend on the window is worked out once. The records must not change while it is
// in use, and it is for one goroutine.
type Source struct {
	records     Records
	about       []About
	builtIn     map[string]About
	definitions []definition
	defined     map[string]bool
	decimals    int
	book        *lookback.Book
	// readings are the records for each calculation, nil before the first one.
	readings *readings
	// balance caches assets/liabilities computed via balancesheet.Series per cutoff day.
	balance *balanceBook
	// whole is set for a member. It has the figures about records, which are the same for everybody, and
	// ofWhole their names.
	whole   *Source
	ofWhole map[string]bool
}

// Open makes records ready. A currency without an exchange rate is no error: what it has a part in names
// it. The error is an amount too large to work with.
func Open(r Records) (*Source, error) {
	if r.Data.Rates.Base == "" {
		r.Data.Rates.Base = "USD"
	}
	r.Data.Molecules = nil
	s := &Source{records: r, about: describe(r.Data), builtIn: map[string]About{}, defined: map[string]bool{}, decimals: r.Data.Rates.TwoDecimals.Decimals(r.Data.Rates.Base)}
	for _, a := range s.about {
		s.builtIn[a.Name] = a
	}
	s.definitions = readAll(append(builtIn(r.Data), r.Own...))
	for _, d := range s.definitions {
		s.defined[d.name] = true
	}
	var err error
	s.book, err = r.book(r.Data.Rates, time.Time{})
	return s, err
}

// OpenFor makes the records of one member and what everybody shares ready. A figure that names a record,
// such as the balance of an account, is about that record whoever looks.
func OpenFor(r Records, memberID string) (*Source, error) {
	whole, err := Open(r)
	if err != nil {
		return nil, err
	}
	s, err := Open(whole.records.of(memberID))
	if err != nil {
		return nil, err
	}
	s.whole, s.ofWhole = whole, map[string]bool{}
	for name, about := range whole.builtIn {
		if about.Of != "" && about.Subject != OfFields && !r.defines(name) {
			s.builtIn[name], s.ofWhole[name] = about, true
		}
	}
	return s, nil
}

// defines reports whether the household has a definition of its own with a name.
func (r Records) defines(name string) bool {
	return slices.ContainsFunc(r.Own, func(d Definition) bool { return d.Name == name })
}

// In returns the figures of a window. What came in and was spent is worked out at once, and the others
// when somebody asks for the value of one of them.
func (s *Source) In(w Window) (*Household, error) {
	values, err := s.flows(w)
	if err != nil {
		return nil, err
	}
	out := &Household{Set: newSet(values, s.definitions), BuiltIn: s.builtIn, Decimals: s.decimals}
	if s.whole != nil {
		whole, err := s.whole.In(w)
		if err != nil {
			return nil, err
		}
		out.whole, out.ofWhole = whole.Set, s.ofWhole
	}
	var ofBalances, ofHealth, ofBudgets, others []About
	for _, a := range s.about {
		_, known := values[a.Name]
		switch {
		case known || s.defined[a.Name]:
		case balanceNames[a.Name]:
			ofBalances = append(ofBalances, a)
		case healthNames[a.Name]:
			ofHealth = append(ofHealth, a)
		case a.ofBudgets():
			ofBudgets = append(ofBudgets, a)
		default:
			others = append(others, a)
		}
	}
	out.later(ofBalances, func() { out.take(ofBalances, s.balances(w)) })
	out.later(ofHealth, func() { out.take(ofHealth, s.measure(w, health)) })
	out.later(ofBudgets, func() { out.take(ofBudgets, s.measure(w, budgeted)) })
	if s.whole != nil && s.defined[interestTotal] && !s.records.defines(interestTotal) {
		// The interest is a sum over the member's own debts, by names that the whole household has too.
		out.later(append(others, s.builtIn[interestTotal]), func() {
			out.take(others, s.measure(w, recorded))
			own := &Set{values: out.values, missing: out.missing, formulas: out.formulas, unread: out.unread}
			delete(out.unread, interestTotal)
			if interest, err := own.Value(interestTotal); err == nil {
				out.values[interestTotal] = interest
			}
		})
		return out, nil
	}
	out.later(others, func() { out.take(others, s.measure(w, recorded)) })
	return out, nil
}

// later leaves figures to be read when somebody asks for the value of one of them.
func (s *Set) later(figures []About, read func()) {
	for _, a := range figures {
		s.unread[a.Name] = unread{unit: a.Unit, read: read}
	}
}

// take fills in figures that were read.
func (h *Household) take(figures []About, from reading) {
	for _, a := range figures {
		delete(h.unread, a.Name)
		if v, ok := h.value(a, from); ok {
			h.values[a.Name] = v
		} else {
			h.Without(a.Name, a.Unit)
		}
	}
}

// readings are the records as they are read. When every currency has a rate, only plain is set.
type readings struct {
	plain engineenv.Data
	// high has the records with a high rate for each currency without one. The others have a low one, as
	// all of them have in plain. rest has them without the amounts in those currencies.
	high map[string]engineenv.Data
	rest engineenv.Data
}

func (s *Source) read() *readings {
	if s.readings != nil {
		return s.readings
	}
	d := s.records.Data
	d.Ledger = s.records.ledger()
	s.readings = &readings{plain: d}
	if codes := unrated(d); len(codes) > 0 {
		s.readings.plain = withRates(d, codes, "")
		s.readings.high = make(map[string]engineenv.Data, len(codes))
		for _, code := range codes {
			s.readings.high[code] = withRates(d, codes, code)
		}
		without := s.records.without(codes)
		s.readings.rest = without.Data
		s.readings.rest.Ledger = without.ledger()
	}
	return s.readings
}

// ledger returns the transactions in view with refunds taken off their purchases.
func (r Records) ledger() budgeting.NettedLedger {
	ledger := budgeting.NewNettedLedger(r.everything(), r.Links)
	if r.All == nil {
		return ledger
	}
	mine := r.inView()
	return slices.DeleteFunc(slices.Clone(ledger), func(t domain.Transaction) bool { return !mine[t.AccountID] })
}

// measure reads some of the figures. When a currency has no exchange rate, a figure that comes out the
// same whatever the rate is does not depend on it. Every other one is worked out without the amounts in
// that currency, and names it.
func (s *Source) measure(w Window, figures func(engineenv.Data) map[string]float64) reading {
	from := s.read()
	in := func(d engineenv.Data) map[string]float64 {
		d.Now, d.PeriodStart, d.PeriodEnd = w.Today, w.From, w.To.AddDate(0, 0, 1)
		return figures(d)
	}
	low := in(from.plain)
	if len(from.high) == 0 {
		return reading{values: low}
	}
	out := reading{values: map[string]float64{}, missing: map[string][]string{}}
	for _, code := range slices.Sorted(maps.Keys(from.high)) {
		high := in(from.high[code])
		for _, name := range names(low, high) {
			a, inLow := low[name]
			b, inHigh := high[name]
			if a != b || inLow != inHigh {
				out.missing[name] = append(out.missing[name], code)
			}
		}
	}
	rest := in(from.rest)
	for _, name := range names(low, rest) {
		from := low
		if len(out.missing[name]) > 0 {
			from = rest
		}
		if v, ok := from[name]; ok {
			out.values[name] = v
		}
	}
	return out
}

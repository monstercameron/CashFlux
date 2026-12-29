// SPDX-License-Identifier: MIT

package figures

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// Source is the records of a household made ready to read several windows from, such as the months of a
// chart. What does not depend on the window is worked out once. The records must not change while it is
// in use, and it is for one goroutine.
type Source struct {
	records     Records
	about       []About
	builtIn     map[string]About
	definitions map[string]definition
	defined     map[string]bool
	// groups are the figures that are read when somebody asks for one, nil before the first window.
	groups   *groups
	decimals int
	book     *lookback.Book
	// readings are the records for each calculation, nil before the first one.
	readings *readings
	// balance caches assets/liabilities computed via balancesheet.Series per cutoff day.
	balance *balanceBook
	// whole is set for a member. It has the figures about records, which are the same for everybody, and
	// ofWhole their names.
	whole   *Source
	ofWhole map[string]bool
	// calls has what formulas call the records of the whole household.
	calls Calls
}

// Open makes records ready. A currency without an exchange rate is no error: what it has a part in names
// it. The error is an amount too large to work with.
func Open(r Records) (*Source, error) {
	if r.Data.Rates.Base == "" {
		r.Data.Rates.Base = "USD"
	}
	r.Data.Molecules = nil
	s := &Source{records: r, about: describe(r.Data), builtIn: map[string]About{}, defined: map[string]bool{}, calls: NewCalls(RecordsOf(r.Data)),
		decimals: r.Data.Rates.TwoDecimals.Decimals(r.Data.Rates.Base)}
	for _, a := range s.about {
		s.builtIn[a.Name] = a
	}
	s.definitions = byName(readAll(append(builtIn(r.Data), r.Own...)))
	for name := range s.definitions {
		s.defined[name] = true
	}
	var err error
	s.book, err = r.book(r.Data.Rates, r.Data.Now)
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
	s.whole, s.ofWhole, s.calls = whole, map[string]bool{}, whole.calls
	for name, about := range whole.builtIn {
		if (about.Of != "" && about.Subject != OfFields || everydayFigure(about, r.Data)) && !r.defines(name) {
			s.builtIn[name], s.ofWhole[name] = about, true
		}
	}
	return s, nil
}

// today is the day the records are seen from, also when a window ends earlier.
func (s *Source) today() time.Time { return dateutil.CalendarDayUTC(s.records.Data.Now) }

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
	out.calls = s.calls
	s.withoutBefore(w, out)
	if s.whole != nil {
		whole, err := s.whole.In(w)
		if err != nil {
			return nil, err
		}
		out.whole, out.ofWhole = whole.Set, s.ofWhole
	}
	if s.groups == nil {
		s.groups = s.divide(values)
	}
	out.unread = unread{of: s.groups.of, read: make([]func(), len(s.groups.about))}
	at := sync.OnceValue(func() *versions { return s.at(w) })
	for i, about := range s.groups.about {
		if len(about) > 0 {
			switch i {
			case inReports:
				out.unread.read[i] = func() { out.takeValues(about, s.reportStats(w)) }
			case inAssistant:
				out.unread.read[i] = func() { out.takeValues(about, s.assistantFlowStats(w)) }
			default:
				out.unread.read[i] = func() { out.take(about, s.reads(i, w, at)) }
			}
		}
	}
	if s.sumsInterest() {
		// The interest is a sum over the member's own debts, by names that the whole household has too.
		others := s.groups.about[engineenv.Rest]
		out.unread.read[engineenv.Rest] = func() {
			out.take(others, s.reads(int(engineenv.Rest), w, at))
			own := &Set{values: out.values, missing: out.missing, definitions: out.definitions, formulas: out.formulas, unread: out.unread, calls: out.calls}
			if interest, err := own.Value(interestTotal); err == nil {
				out.values[interestTotal] = interest
			}
		}
	}
	return out, nil
}

// sumsInterest reports whether the interest on all debts is worked out from those of a member.
func (s *Source) sumsInterest() bool {
	return s.whole != nil && s.defined[interestTotal] && !s.records.defines(interestTotal)
}

// groups are the figures that are read from the records, divided by what reads them together. The first
// of them are the parts of engineenv.
type groups struct {
	about [][]About
	of    map[string]slot
}

// The groups after the parts of engineenv.
const (
	inBalances = int(engineenv.Assistance) + 1 + iota
	inReports
	inAssistant
	inHealth
	inTypical
	inBudgets
	allGroups
)

// divide puts every figure into its group that is neither known already nor has a formula.
func (s *Source) divide(known map[string]Value) *groups {
	out := &groups{about: make([][]About, allGroups), of: make(map[string]slot, len(s.about))}
	for _, a := range s.about {
		if _, ok := known[a.Name]; ok || s.defined[a.Name] {
			continue
		}
		group := groupOf(a)
		out.about[group] = append(out.about[group], a)
		out.of[a.Name] = slot{group: group, unit: a.Unit}
	}
	if s.sumsInterest() {
		out.of[interestTotal] = slot{group: int(engineenv.Rest), unit: s.builtIn[interestTotal].Unit}
	}
	return out
}

func groupOf(a About) int {
	switch {
	case balanceNames[a.Name]:
		return inBalances
	case reportNames[a.Name]:
		return inReports
	case assistantFlowNames[a.Name]:
		return inAssistant
	case slices.Contains(engineenv.TypicalVarNames, a.Name):
		return inTypical
	case healthNames[a.Name]:
		return inHealth
	case a.ofBudgets():
		return inBudgets
	case a.Name == creditProxy, a.Name == creditUse:
		return int(engineenv.Credit)
	}
	return int(engineenv.PartOf(a.Name))
}

// reads works out a group. The parts of engineenv have one reading of the records between them.
func (s *Source) reads(group int, w Window, at func() *versions) reading {
	switch group {
	case inBalances:
		return s.balances(w)
	case inHealth:
		return health(s.given(w))
	case inTypical:
		return s.measure(w, typical)
	case inBudgets:
		return s.measure(w, budgeted)
	}
	out := at().measure(func(v *version) map[string]float64 { return v.atoms(engineenv.Part(group)) })
	if engineenv.Part(group) == engineenv.Rest {
		s.unknownGoals(w.Today, out)
	}
	if engineenv.Part(group) == engineenv.Credit {
		out.cardsUsed(at().plain.reading.CardsUsed(s.records.Data.Rates))
	}
	s.withoutHabit(w.Today, out)
	return out
}

// wholeMonths is how many whole months of records it takes to say each figure about what is usual: one for an
// average, and two to call a month unusual.
var wholeMonths = map[string]int{
	"essential_monthly": 1, "cash_runway_days": 1, "report_burn": 1, "report_runway_months": 1, "assistant_highlights": 2,
}

// withoutHabit takes out what is said about a usual month while the records have too few whole ones. Nothing is
// not what such a month costs.
func (s *Source) withoutHabit(today time.Time, out reading) {
	first, _ := cashflow.FirstDay(s.read().plain.Ledger)
	for name, fewest := range wholeMonths {
		if _, _, months := cashflow.WholeMonths(first, today, fewest); months < fewest {
			delete(out.values, name)
		}
	}
}

// withoutBefore takes out what compares a window with the time before it when the records began in those, as
// Reports does.
func (s *Source) withoutBefore(w Window, out *Household) {
	before := w.period().Before(s.today())
	if first, _ := cashflow.FirstDay(s.records.everything()); cashflow.HasWhole(before.From, first) {
		return
	}
	for _, name := range []string{"report_income_delta_pct", "report_spend_delta_pct"} {
		if !s.records.defines(name) {
			out.Without(name, Number)
		}
	}
}

// unknownGoals says of every goal that lacks an exchange rate that nobody knows how far it is, as the Goals
// page does. Trying other rates does not find it when all of the goal is in one currency.
func (s *Source) unknownGoals(today time.Time, out reading) {
	d := s.records.Data
	if len(unrated(d)) == 0 {
		return
	}
	for _, base := range engineenv.GoalVarBases(d.Goals) {
		attained, err := goals.Attain(base.Goal, goals.TaskSummary{}, d.Rates, today)
		if err != nil || attained.Known() {
			continue
		}
		for _, field := range []string{"progress", "done"} {
			out.values[base.Prefix+field], out.missing[base.Prefix+field] = 0, attained.Missing
		}
	}
}

// takeValues fills in figures already computed as exact Values.
func (h *Household) takeValues(figures []About, from map[string]Value) {
	for _, a := range figures {
		if v, ok := from[a.Name]; ok {
			h.values[a.Name] = v
		} else {
			h.Without(a.Name, a.Unit)
		}
	}
}

// take fills in figures that were read.
func (h *Household) take(figures []About, from reading) {
	for _, a := range figures {
		if v, ok := h.value(a, from); ok {
			h.values[a.Name] = v
		} else {
			h.Without(a.Name, a.Unit, from.missing[a.Name]...)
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
	if len(d.Links) == 0 {
		d.Links = s.records.Links
	}
	d.Ledger = s.records.ledger()
	s.readings = &readings{plain: d}
	if codes := unrated(d); len(codes) > 0 {
		s.readings.plain = withRates(d, codes, "")
		s.readings.high = make(map[string]engineenv.Data, len(codes))
		for _, code := range codes {
			s.readings.high[code] = withRates(d, codes, code)
		}
		without := s.records.without(codes)
		without.Data.Links = without.Links
		without.Data.Ledger = nil
		s.readings.rest = without.Data
		s.readings.rest.Ledger = without.ledger()
	}
	return s.readings
}

// ledger returns the transactions in view with refunds taken off their purchases. When Data.Ledger
// already holds the whole household's netted transactions (as kernelread.RecordsWithOwn supplies),
// it is reused instead of cloning every transaction again. Refunds are those known on Data.Now, whatever
// the window is.
func (r Records) ledger() budgeting.NettedLedger {
	ledger := r.Data.Ledger
	if ledger == nil {
		ledger = budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(r.everything(), r.Data.Now, r.Links), r.allAccounts())
	}
	if r.All == nil {
		return ledger
	}
	mine := r.inView()
	return slices.DeleteFunc(slices.Clone(ledger), func(t domain.Transaction) bool { return !mine[t.AccountID] })
}

// version is the records of one window with one set of rates.
type version struct {
	data    engineenv.Data
	reading *engineenv.Reading // nil before the first figure of it
}

// atoms returns the figures of one part. What several parts need is worked out once.
func (v *version) atoms(part engineenv.Part) map[string]float64 {
	if v.reading == nil {
		v.reading = engineenv.NewReading(v.data)
	}
	out := v.reading.Atoms(part)
	if part == engineenv.Credit {
		if score, known := v.reading.CreditProxy(); known {
			out[creditProxy] = float64(score)
		}
	}
	return out
}

// versions are the readings of the records in one window.
type versions struct {
	plain, rest *version
	high        map[string]*version
}

// given returns the records of a window with the rates that the household has.
func (s *Source) given(w Window) engineenv.Data {
	d := s.read().plain
	d.Rates = s.records.Data.Rates
	return w.of(d)
}

// of returns the records as they are seen in the window.
func (w Window) of(d engineenv.Data) engineenv.Data {
	d.Now, d.PeriodStart, d.PeriodEnd = w.Today, w.From, w.To.AddDate(0, 0, 1)
	return d
}

func (s *Source) at(w Window) *versions {
	from := s.read()
	in := func(d engineenv.Data) *version { return &version{data: w.of(d)} }
	out := &versions{plain: in(from.plain)}
	if len(from.high) > 0 {
		out.rest, out.high = in(from.rest), make(map[string]*version, len(from.high))
		for code, d := range from.high {
			out.high[code] = in(d)
		}
	}
	return out
}

func (s *Source) measure(w Window, figures func(engineenv.Data) map[string]float64) reading {
	return s.at(w).measure(func(v *version) map[string]float64 { return figures(v.data) })
}

// measure reads some of the figures. When a currency has no exchange rate, a figure that comes out the
// same whatever the rate is does not depend on it. Every other one is worked out without the amounts in
// that currency, and names it.
func (v *versions) measure(figures func(*version) map[string]float64) reading {
	low := figures(v.plain)
	if len(v.high) == 0 {
		return reading{values: low}
	}
	out := reading{values: map[string]float64{}, missing: map[string][]string{}}
	for _, code := range slices.Sorted(maps.Keys(v.high)) {
		high := figures(v.high[code])
		for _, name := range names(low, high) {
			a, inLow := low[name]
			b, inHigh := high[name]
			if a != b || inLow != inHigh {
				out.missing[name] = append(out.missing[name], code)
			}
		}
	}
	rest := figures(v.rest)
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

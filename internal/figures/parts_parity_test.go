// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// recorded works out all figures that are read from the records at once, as was done for the first of
// them before each part was worked out alone.
func recorded(d engineenv.Data) map[string]float64 {
	out := engineenv.Atoms(d)
	if credit := credithealth.EvaluateWithRates(engineenv.CreditInputs(d), d.Rates); credit.ProxyKnown {
		out[creditProxy] = float64(credit.ProxyScore)
	}
	return out
}

// recorded has the figures of recorded, and the used part of the limits, which needs the rates of the household.
func (s *Source) recorded(w Window) reading {
	out, d := s.measure(w, recorded), s.given(w)
	out.cardsUsed(engineenv.NewReading(d).CardsUsed(d.Rates))
	return out
}

// later leaves figures to be read when somebody asks for the value of one of them.
func (s *Set) later(figures []About, read func()) {
	for _, a := range figures {
		s.unread.of[a.Name] = slot{group: len(s.unread.read), unit: a.Unit}
	}
	s.unread.read = append(s.unread.read, read)
}

// allAtOnce is the reading of a window as it was before the figures were divided into parts.
func allAtOnce(t *testing.T, s *Source, w Window) *Household {
	t.Helper()
	values, err := s.flows(w)
	if err != nil {
		t.Fatal(err)
	}
	out := &Household{Set: newSet(values, s.definitions), BuiltIn: s.builtIn, Decimals: s.decimals}
	s.withoutBefore(w, out)
	if s.whole != nil {
		out.whole, out.ofWhole = allAtOnce(t, s.whole, w).Set, s.ofWhole
	}
	out.unread.of = map[string]slot{}
	var ofReports, ofAssistant, ofTypical, ofHealth, ofBudgets, others []About
	for _, a := range s.about {
		_, known := values[a.Name]
		switch {
		case known || s.defined[a.Name]:
		case reportNames[a.Name]:
			ofReports = append(ofReports, a)
		case assistantFlowNames[a.Name]:
			ofAssistant = append(ofAssistant, a)
		case slices.Contains(engineenv.TypicalVarNames, a.Name):
			ofTypical = append(ofTypical, a)
		case healthNames[a.Name]:
			ofHealth = append(ofHealth, a)
		case a.ofBudgets():
			ofBudgets = append(ofBudgets, a)
		default:
			others = append(others, a)
		}
	}
	out.later(ofReports, func() { out.takeValues(ofReports, s.reportStats(w)) })
	out.later(ofAssistant, func() { out.takeValues(ofAssistant, s.assistantFlowStats(w)) })
	out.later(ofTypical, func() { out.take(ofTypical, s.measure(w, typical)) })
	out.later(ofHealth, func() { out.take(ofHealth, health(s.given(w))) })
	out.later(ofBudgets, func() { out.take(ofBudgets, s.measure(w, budgeted)) })
	if s.whole != nil && s.defined[interestTotal] && !s.records.defines(interestTotal) {
		out.later(append(others, s.builtIn[interestTotal]), func() {
			out.take(others, s.recorded(w))
			own := &Set{values: out.values, missing: out.missing, definitions: out.definitions, formulas: out.formulas, unread: out.unread}
			if interest, err := own.Value(interestTotal); err == nil {
				out.values[interestTotal] = interest
			}
		})
		return out
	}
	out.later(others, func() { out.take(others, s.recorded(w)) })
	return out
}

// partsHousehold is a random household that has a figure in every part.
func partsHousehold(seed uint64) Records {
	r, rest := randomBalancesHousehold(seed), records()
	rng := rand.New(rand.NewPCG(seed, 7))
	owners := []string{"", "ann", "bob", domain.GroupOwnerID}
	for i := range r.Data.Accounts {
		if a := &r.Data.Accounts[i]; a.Class == domain.ClassLiability {
			a.InterestRateAPR = new(float64(rng.IntN(3000)) / 100)
			a.DueDayOfMonth = 1 + rng.IntN(28)
		}
	}
	// Months before this one, so that there is an average month.
	for back := range 7 {
		day := time.Date(2026, time.June, 3, 0, 0, 0, 0, time.UTC).AddDate(0, -back, 0)
		for i, amount := range []int64{250_000 + rng.Int64N(50_000), -90_000 - rng.Int64N(60_000)} {
			account := r.Data.Accounts[rng.IntN(len(r.Data.Accounts))]
			value := usd(amount)
			value.Currency = account.Currency
			r.Data.Transactions = append(r.Data.Transactions, entry(fmt.Sprintf("m%d-%d", back, i), account.ID, []string{"work", "food"}[i], day, value))
		}
	}
	d := &r.Data
	d.Goals, d.Tasks, d.Plans, d.Alloc, d.Planning, d.CustomDefs = rest.Data.Goals, rest.Data.Tasks, rest.Data.Plans, rest.Data.Alloc, rest.Data.Planning, rest.Data.CustomDefs
	d.Goals[0].OwnerID = owners[rng.IntN(len(owners))]
	d.Tasks[0].MemberID = owners[rng.IntN(3)]
	d.Recurring = []domain.Recurring{
		{ID: "r", Label: "Rent", Amount: usd(-90_000), Cadence: domain.CadenceMonthly, NextDue: on(time.June, 20), AccountID: "a0"},
		{ID: "w", Label: "Pay", Amount: usd(120_000), Cadence: domain.CadenceBiweekly, NextDue: on(time.June, 5), AccountID: "a1"},
	}
	d.Pools = []engineenv.PoolDef{{Name: "Safe", AccountIDs: []string{"a0", "a2"}}}
	d.Groups = []engineenv.AccountGroupDef{{Name: "Ours", AccountIDs: []string{"a0", "a1"}}}
	d.Events = []engineenv.EventDef{{Name: "Summer", TxnIDs: []string{"t1", "t2"}}}
	if seed%4 == 1 {
		r.Own = []Definition{{"kept", "income - health_score + credit_score_estimate"}, {"safe_to_spend", "liquid_cash / 2"}}
	}
	return r
}

// TestPartsChangeNoFigure asks for every figure of random households, with and without some exchange
// rates, of each member and in a random order, and compares each with the way that worked out all at once.
func TestPartsChangeNoFigure(t *testing.T) {
	windows := []Window{MonthOf(on(time.June, 18)), MonthOf(on(time.April, 30)), {From: on(time.March, 1), To: on(time.May, 31), Today: on(time.June, 18)}}
	withValue := map[engineenv.Part]bool{}
	for seed := uint64(1); seed <= 24; seed++ {
		r := partsHousehold(seed)
		for _, member := range []string{"", "ann", "bob"} {
			open := func(r Records) *Source {
				s, err := Open(r)
				if member != "" {
					s, err = OpenFor(r, member)
				}
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			shared := r
			var err error
			if shared.Lines, err = lookback.New(r.Data.Transactions, r.Links, r.Data.Rates, on(time.June, 18), lookback.Asked{}); err != nil {
				t.Fatal(err)
			}
			old, now, withLines := open(r), open(r), open(shared)
			for i, w := range windows {
				want := allAtOnce(t, old, w)
				got, err := now.In(w)
				if err != nil {
					t.Fatal(err)
				}
				lines, err := withLines.In(w)
				if err != nil {
					t.Fatal(err)
				}
				asked := slices.Sorted(maps.Keys(want.BuiltIn))
				for _, d := range r.Own {
					asked = append(asked, d.Name)
				}
				rng := rand.New(rand.NewPCG(seed, uint64(i)))
				rng.Shuffle(len(asked), func(a, b int) { asked[a], asked[b] = asked[b], asked[a] })
				for _, name := range asked {
					w := said(want, name)
					if g := said(got, name); g != w {
						t.Errorf("seed %d member %q window %d: %s = %s, want %s", seed, member, i, name, g, w)
					}
					if g := said(lines, name); g != w {
						t.Errorf("seed %d member %q window %d, lines counted before: %s = %s, want %s", seed, member, i, name, g, w)
					}
					if v, err := want.Value(name); err == nil && v.String() != "0" {
						withValue[engineenv.PartOf(name)] = true
					}
				}
			}
		}
		if t.Failed() {
			return
		}
	}
	for part := engineenv.Rest; part <= engineenv.Assistance; part++ {
		if !withValue[part] {
			t.Errorf("no household has a figure in part %d", part)
		}
	}
}

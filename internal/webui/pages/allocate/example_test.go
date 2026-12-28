// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// MadeUp answers with made-up records, for tests of what the page makes of an answer. Tests of the
// page on the kernel are in household_test.go.
//
// ?member= shows other households: "maya" may only look and has one place, "robin" left out every
// place, "kim" has nowhere to share money out from, and "sam" has nothing at all.
func MadeUp() allocation.API {
	return &example{
		rules: allocation.Rules{Stamp: "version-0", MixID: allocation.MixPlan, Split: allocation.Each, NeverFromIDs: []string{"bills"}, Points: []allocation.Points{
			{Kind: allocation.Cash, Safe: 100, Access: 100}, {Kind: allocation.Investment, Safe: 40, Access: 70},
			{Kind: allocation.Debt, Safe: 100}, {Kind: allocation.Goal, Safe: 80, Access: 60},
		}},
		waiting: []allocation.Waiting{
			{ID: "w3", AccountID: "reise", Name: "Reisekonto", FromAccountID: "everyday", From: "Everyday Checking", Amount: usd(150_00), Arrives: eur(138_89), Since: on(2025, time.December, 18)},
			{ID: "w2", AccountID: "car", Name: "Car Loan", FromAccountID: "everyday", From: "Everyday Checking", Amount: usd(200_00), Arrives: usd(200_00), Since: on(2025, time.December, 12)},
			{ID: "w1", AccountID: "index", Name: "Index Fund", Amount: usd(75_00), Arrives: usd(75_00), Since: on(2025, time.November, 3)},
		},
	}
}

type example struct {
	mu      sync.Mutex
	version int
	commits *rx.Signal[uint64] // what the kernel would raise after a command
	out     []string
	waiting []allocation.Waiting
	rules   allocation.Rules
}

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }
func eur(cents int64) money.Money { return money.New(cents, "EUR") }

// to converts at 1.08 dollars for a euro.
func to(m money.Money, currency string) money.Money {
	cents := m.Amount
	switch {
	case m.Currency == "EUR" && currency == "USD":
		cents, _ = money.MulDiv(cents, 108, 100, money.RoundHalfAwayFromZero)
	case m.Currency == "USD" && currency == "EUR":
		cents, _ = money.MulDiv(cents, 100, 108, money.RoundHalfAwayFromZero)
	}
	return money.New(cents, currency)
}

func rate(basisPoints int64) *money.Rate {
	r, _ := money.NewRate(basisPoints, 100_00)
	return &r
}

func pointer[T any](v T) *T { return &v }

// place starts a place with points for interest, safety, access, debts and goals.
func place(kind allocation.Kind, id, name string, does allocation.Does, points ...int) allocation.Place {
	prefix := "account:"
	if kind == allocation.Goal {
		prefix = "goal:"
	}
	p := allocation.Place{ID: prefix + id, RecordID: id, Name: name, Kind: kind, Does: does}
	sum := 0
	for i, by := range []allocation.Criterion{allocation.ByInterest, allocation.BySafe, allocation.ByAccess, allocation.ByDebt, allocation.ByGoal} {
		p.Lines = append(p.Lines, allocation.Line{By: by, Points: points[i], Weight: 10})
		sum += points[i]
	}
	p.Score = (sum*2 + 5) / 10
	return p
}

// examplePlaces are the places in their order.
func examplePlaces() []allocation.Place {
	card := place(allocation.Debt, "sapphire", "Sapphire Card", allocation.Transfer, 100, 100, 0, 100, 0)
	card.Rate, card.Highest, card.Lacks, card.InPlan = rate(22_00), true, pointer(usd(3_620_00)), true
	trip := place(allocation.Goal, "trip", "Trip to Portugal", allocation.SetAside, 0, 80, 60, 0, 72)
	trip.Lacks, trip.Monthly, trip.Day = pointer(usd(900_00)), pointer(usd(150_00)), on(2026, time.June, 30)
	rainy := place(allocation.Cash, "rainy", "Rainy Day Savings", allocation.Transfer, 18, 100, 100, 0, 0)
	rainy.Rate = rate(4_00)
	reise := place(allocation.Cash, "reise", "Reisekonto", allocation.Transfer, 7, 100, 100, 0, 0)
	reise.Rate = rate(1_50)
	old := place(allocation.Cash, "old", "Old Savings", allocation.Transfer, 0, 100, 100, 0, 0)
	index := place(allocation.Investment, "index", "Index Fund", allocation.Transfer, 25, 40, 70, 0, 0)
	index.Rate = rate(5_50)
	roof := place(allocation.Goal, "roof", "New roof and insulation for the house on Maple Street", allocation.SetAside, 0, 80, 60, 0, 2)
	roof.Lacks = pointer(usd(125_000_00))
	return []allocation.Place{card, trip, rainy, reise, old, index, roof}
}

func (e *example) Sources(_ context.Context, member string) ([]allocation.Source, error) {
	if member == "sam" || member == "kim" {
		return nil, nil
	}
	return []allocation.Source{
		{AccountID: "everyday", Name: "Everyday Checking", Free: usd(1_980_00)},
		{AccountID: "rainy", Name: "Rainy Day Savings", Free: usd(1_200_00)},
		{AccountID: "reise", Name: "Reisekonto", Free: eur(340_00)},
	}, nil
}

func (e *example) Plan(ctx context.Context, ask allocation.Ask) (allocation.Plan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commits = design.Use(ctx).Commits
	return e.plan(ask), nil
}

// Trial has a stop at every fifty dollars up to all of the amount.
func (e *example) Trial(ctx context.Context, ask allocation.Ask, id string) (allocation.Trial, error) {
	fixed := maps.Clone(ask.Fixed)
	delete(fixed, id)
	ask.Fixed = fixed
	plan, err := e.Plan(ctx, ask)
	at := slices.IndexFunc(plan.Places, func(p allocation.Place) bool { return p.ID == id })
	if err != nil || at < 0 || plan.Amount == nil {
		return allocation.Trial{}, err
	}
	stops := []int64{plan.Places[at].Gets.Amount}
	for cents := int64(0); cents <= plan.Amount.Amount; cents += 50_00 {
		stops = append(stops, cents)
	}
	slices.Sort(stops)
	out := allocation.Trial{PlaceID: id, Now: slices.Index(stops, plan.Places[at].Gets.Amount)}
	for i, cents := range slices.Compact(stops) {
		stop := ask
		stop.Fixed = map[string]money.Money{id: money.New(cents, plan.Amount.Currency)}
		maps.Copy(stop.Fixed, fixed)
		if i == out.Now {
			delete(stop.Fixed, id)
		}
		there, err := e.Plan(ctx, stop)
		if err != nil {
			return allocation.Trial{}, err
		}
		out.Stops = append(out.Stops, allocation.Stop{Amount: money.New(cents, plan.Amount.Currency), Plan: there})
	}
	return out, nil
}

func (e *example) plan(ask allocation.Ask) allocation.Plan {
	p := allocation.Plan{Today: on(2025, time.December, 22), Stamp: e.rules.Stamp, CanEdit: ask.MemberID != "maya", Rules: e.rules, Keep: pointer(usd(500_00)), Waiting: slices.Clone(e.waiting),
		Members: []allocation.Choice{{ID: "maya", Name: "Maya"}, {ID: "sam", Name: "Sam"}}, Opening: allocation.Opening{Case: allocation.CaseEmpty}}
	if ask.MemberID == "sam" {
		p.Waiting = nil
		return p
	}
	for i, place := range examplePlaces() {
		switch {
		case slices.Contains(e.out, place.ID) || ask.MemberID == "robin":
			p.LeftOut = append(p.LeftOut, allocation.LeftOut{ID: place.ID, RecordID: place.RecordID, Name: place.Name, Kind: place.Kind, Why: allocation.Chosen})
		case ask.MemberID != "maya" || i == 0:
			p.Places = append(p.Places, place)
		}
	}
	p.LeftOut = append(p.LeftOut,
		allocation.LeftOut{ID: "account:alpine", RecordID: "alpine", Name: "Alpine Fund", Kind: allocation.Investment, Why: allocation.NoRate, Currency: "CHF"},
		allocation.LeftOut{ID: "account:deposit", RecordID: "deposit", Name: "Two-year deposit", Kind: allocation.Cash, Why: allocation.Locked, Until: on(2026, time.September, 1)},
		allocation.LeftOut{ID: "account:store", RecordID: "store", Name: "Store Card", Kind: allocation.Debt, Why: allocation.NoInterest},
		allocation.LeftOut{ID: "account:sofa", RecordID: "sofa", Name: "Sofa Loan", Kind: allocation.Debt, Why: allocation.InterestFree})
	if sources, _ := e.Sources(context.Background(), ask.MemberID); len(sources) > 0 {
		p.Sources = sources
		at := max(0, slices.IndexFunc(sources, func(s allocation.Source) bool { return s.AccountID == ask.FromAccountID }))
		p.Source = &sources[at]
		p.Spendable = usd(1_412_00)
		p.Available = money.New(min(p.Source.Free.Amount, 1_412_00), p.Source.Free.Currency)
	}
	if ask.UseAvailable && (ask.Amount == nil || !ask.Amount.IsPositive()) && p.Source != nil && p.Available.IsPositive() {
		available := p.Available
		ask.Amount = &available
	}
	if ask.Amount != nil && ask.Amount.IsPositive() && p.Source != nil {
		split(&p, *ask.Amount, ask.Fixed)
	}
	p.Opening = opens(p)
	p.Opening.Missing = []string{"CHF"}
	return p
}

// split gives the places the amounts that were chosen, and shares the rest in proportion to their scores.
func split(p *allocation.Plan, amount money.Money, fixed map[string]money.Money) {
	p.Amount, p.Whole = &amount, 100
	left, score := amount.Amount, int64(0)
	for _, place := range p.Places {
		if chosen, ok := fixed[place.ID]; ok {
			left -= chosen.Amount
			continue
		}
		score += int64(place.Score)
	}
	if left < 0 {
		p.Over = pointer(money.New(-left, amount.Currency))
		left = 0
	}
	for i := range p.Places {
		place := &p.Places[i]
		var gets int64
		chosen, given := fixed[place.ID]
		if given {
			gets, place.Fixed = chosen.Amount, true
		} else {
			gets, _ = money.MulDiv(left, int64(place.Score), score, money.RoundHalfAwayFromZero)
			score -= int64(place.Score)
		}
		own := amount.Currency
		if place.RecordID == "reise" {
			own = "EUR"
		}
		whole := amount
		if place.Lacks != nil {
			if most := to(*place.Lacks, amount.Currency); most.Amount < amount.Amount {
				place.Most, whole = &most, most
				if gets >= most.Amount { // only the trip is that small
					gets, place.Full = most.Amount, allocation.Reaches
				}
			}
		}
		if p.Source.AccountID == place.RecordID {
			place.Does = allocation.Stay
		}
		if !place.Fixed {
			left -= gets
		}
		place.Gets = pointer(money.New(gets, amount.Currency))
		place.Arrives = pointer(to(*place.Gets, own))
		place.Yearly = yearly(*place.Gets, place.Rate)
		p.Compare = append(p.Compare, allocation.Yearly{PlaceID: place.ID, Name: place.Name, Amount: yearly(whole, place.Rate)})
	}
	slices.SortStableFunc(p.Compare, func(a, b allocation.Yearly) int { return cmp.Compare(units(b.Amount), units(a.Amount)) })
	p.Rest = money.New(left, amount.Currency)
	over := money.New(amount.Amount-p.Source.Free.Amount, amount.Currency)
	spoken := money.New(amount.Amount-p.Available.Amount, amount.Currency)
	p.CanShare = p.CanEdit && left < amount.Amount && !over.IsPositive() && p.Over == nil
	switch {
	case over.IsPositive():
		p.Concern = &allocation.Concern{Kind: allocation.ConcernShort, Amount: over, Use: &p.Source.Free}
	case spoken.IsPositive():
		p.Concern = &allocation.Concern{Kind: allocation.ConcernSpoken, Amount: spoken, Until: on(2025, time.December, 31), Use: &p.Available}
	case amount.Amount > 1_000_00:
		p.Concern = &allocation.Concern{Kind: allocation.ConcernKeep, Amount: usd(410_00), Use: pointer(money.New(1_000_00, amount.Currency))}
	case amount.Amount > 700_00:
		p.Concern = &allocation.Concern{Kind: allocation.ConcernGoals, Amount: usd(350_00)}
	}
}

func units(m *money.Money) int64 {
	if m == nil {
		return -1
	}
	return m.Amount
}

func yearly(m money.Money, rate *money.Rate) *money.Money {
	if rate == nil {
		return nil
	}
	cents, _ := rate.Of(m.Amount, money.RoundHalfAwayFromZero)
	if cents < 100 {
		return nil
	}
	return pointer(money.New((cents+50)/100*100, m.Currency))
}

func opens(p allocation.Plan) allocation.Opening {
	if len(p.Places) == 0 {
		return allocation.Opening{Case: allocation.CaseLeftOut}
	}
	out := allocation.Opening{Case: allocation.CaseNext, First: &p.Places[0]}
	if len(p.Places) > 1 {
		out.Second = &p.Places[1]
	}
	if p.Amount != nil {
		out.Case, out.More = allocation.CaseMany, len(p.Places)-1
		if out.More < 2 {
			out.Case = [...]allocation.Case{allocation.CaseOne, allocation.CaseTwo}[out.More]
		}
	}
	return out
}

func (e *example) Rules(context.Context) (allocation.RulesForm, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	form := allocation.RulesForm{Rules: e.rules, CanEdit: true, Currency: "USD", Keep: pointer(usd(500_00)),
		Fits:     &allocation.Fit{MixID: allocation.MixDebt, Rate: rate(22_00)},
		Accounts: []allocation.Choice{{ID: "everyday", Name: "Everyday Checking"}, {ID: "bills", Name: "Bills Checking"}, {ID: "rainy", Name: "Rainy Day Savings"}, {ID: "old", Name: "Old Savings"}, {ID: "reise", Name: "Reisekonto"}}}
	for _, id := range []string{allocation.MixPlan, allocation.MixBalanced, allocation.MixReturns, allocation.MixSafety, allocation.MixDebt, allocation.MixGoals} {
		form.Mixes = append(form.Mixes, allocation.Mix{ID: id, Weights: allocation.Weights{Interest: 10, Safe: 10, Access: 10, Debt: 10, Goal: 10}})
	}
	return form, nil
}

// change runs a command on the memory and lets the page read again. The receipt is empty: there is
// nothing the kernel could undo.
func (e *example) change(edit func()) (kernel.Receipt, error) {
	e.mu.Lock()
	edit()
	e.version++
	e.rules.Stamp = kernel.Stamp("version-" + strconv.Itoa(e.version))
	commits := e.commits
	e.mu.Unlock()
	commits.Update(func(n uint64) uint64 { return n + 1 })
	return kernel.Receipt{}, nil
}

func (e *example) Share(_ context.Context, share allocation.Share) (kernel.Receipt, error) {
	return e.change(func() {
		plan := e.plan(share.Ask)
		for _, place := range plan.Places {
			if place.Does == allocation.Transfer && place.Gets.IsPositive() {
				e.waiting = slices.Insert(e.waiting, 0, allocation.Waiting{ID: share.ID + place.ID, AccountID: place.RecordID, Name: place.Name,
					FromAccountID: plan.Source.AccountID, From: plan.Source.Name, Amount: *place.Gets, Arrives: *place.Arrives, Since: plan.Today})
			}
		}
	})
}

func (e *example) Transferred(_ context.Context, id string, _ kernel.Stamp) (kernel.Receipt, error) {
	return e.change(func() {
		e.waiting = slices.DeleteFunc(e.waiting, func(w allocation.Waiting) bool { return w.ID == id })
	})
}

func (e *example) Forget(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return e.Transferred(ctx, id, stamp)
}

func (e *example) LeaveOut(_ context.Context, id string, out bool) (kernel.Receipt, error) {
	return e.change(func() {
		e.out = slices.DeleteFunc(e.out, func(other string) bool { return other == id })
		if out {
			e.out = append(e.out, id)
		}
	})
}

func (e *example) SetRules(_ context.Context, rules allocation.Rules) (kernel.Receipt, error) {
	return e.change(func() { e.rules = rules })
}

func (e *example) AddMix(_ context.Context, mix allocation.Mix) (kernel.Receipt, error) {
	return e.change(func() { e.rules.MixID, e.rules.Weights = "", mix.Weights })
}

func (e *example) RemoveMix(context.Context, string, kernel.Stamp) (kernel.Receipt, error) {
	return e.change(func() { e.rules.MixID = "" })
}

// SPDX-License-Identifier: MIT

package allocation

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/allocate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// closeUnits is the difference in interest over a year, in units of the household's currency, up to
// which it does not matter which of two places comes first.
const closeUnits = 10

func (s service) Sources(ctx context.Context, memberID string) ([]Source, error) {
	return query(ctx, s, func(b *book, _ time.Time) ([]Source, error) { return b.sources(memberID) })
}

func (s service) Plan(ctx context.Context, ask Ask) (Plan, error) {
	return query(ctx, s, func(b *book, now time.Time) (Plan, error) {
		d, err := b.draft(now, ask)
		if err != nil {
			return Plan{}, err
		}
		return s.seen(d), nil
	})
}

// seen is a plan as the person at hand sees it.
func (s service) seen(d *draft) Plan {
	d.plan.CanEdit = s.k.Allows(kernel.EditRecords)
	d.plan.CanShare = d.plan.CanEdit && d.refusal() == nil
	return d.plan
}

func query[T any](ctx context.Context, s service, answer func(*book, time.Time) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		now := s.k.Now()
		b, err := cachedBook(r, now)
		if err != nil {
			var none T
			return none, err
		}
		if err := kernel.Turn(r); err != nil {
			var none T
			return none, err
		}
		return answer(b, now)
	})
}

// draft is a plan with what Share needs to know besides.
type draft struct {
	plan   Plan
	places []candidate
	gets   []int64
	// fixed is what a person chose for some places, by id.
	fixed map[string]int64
	// wrong says that somebody chose an amount that a place cannot take.
	wrong bool
}

// refusal says why the plan cannot be shared out; nil when it can.
func (d *draft) refusal() error {
	var problems kernel.Problems
	switch p := &d.plan; {
	case p.Amount == nil || p.Amount.ExceedsMax():
		problems.Add("amount", ProblemAmount)
	case p.Source == nil:
		problems.Add("from", ProblemFrom)
	case d.wrong || p.Over != nil:
		problems.Add("fixed", ProblemFixed)
	case p.Amount.Amount > p.Source.Free.Amount:
		problems.Add("amount", ProblemFree, p.Source.Name, p.Source.Free)
	case !d.movesSomething():
		problems.Add("amount", ProblemNothing)
	}
	return problems.Err()
}

// movesSomething reports whether at least one place gets money that actually moves or is set aside.
func (d *draft) movesSomething() bool {
	for i, c := range d.places {
		if d.gets[i] > 0 && c.Does != Stay {
			return true
		}
	}
	return false
}

func (b *book) draft(now time.Time, ask Ask) (*draft, error) {
	d, err := b.ready(now, ask)
	if err != nil {
		return nil, err
	}
	if err := kernel.Turn(b.r); err != nil {
		return nil, err
	}
	if ask.UseAvailable && (ask.Amount == nil || !ask.Amount.IsPositive()) && d.plan.Available.IsPositive() {
		available := d.plan.Available
		ask.Amount = &available
	}
	return b.fill(*d, ask)
}

// ready is a plan before the amount is split. It is the same whatever Ask.Amount and Ask.Fixed are.
func (b *book) ready(now time.Time, ask Ask) (*draft, error) {
	base := b.Rates.Base
	d := &draft{plan: Plan{Today: b.Today, Available: money.Zero(base), Spendable: money.New(max(b.spend.Left.Amount.Amount, 0), base), Short: b.short(),
		Rest: money.Zero(base), Rules: b.stored.rulesOf(b)}}
	p := &d.plan
	if b.Keep.IsPositive() {
		keep := b.Keep
		p.Keep = &keep
	}
	if b.spend.Loose.Amount.IsPositive() {
		loose := b.spend.Loose.Amount
		p.UnlinkedGoals = &loose
	}
	if i := slices.IndexFunc(b.stored.own, func(m domain.AllocationProfile) bool { return m.ID == b.stored.rules.Mix }); i >= 0 {
		p.MixName = b.stored.own[i].Name
	}
	var err error
	if b.cached != nil {
		p.Members = slices.Clone(b.cached.members)
	} else {
		members, mErr := kernel.List(b.r, kernel.Members)
		if mErr != nil {
			return nil, mErr
		}
		for _, m := range members {
			p.Members = append(p.Members, Choice{ID: m.ID, Name: m.Name})
		}
		slices.SortFunc(p.Members, byName)
	}
	sources, err := b.sources(ask.MemberID)
	if err != nil {
		return nil, err
	}
	p.Sources = sources
	code := base
	if len(sources) > 0 {
		from := sources[max(0, slices.IndexFunc(sources, func(s Source) bool { return s.AccountID == ask.FromAccountID }))]
		p.Source, code = &from, from.Free.Currency
	}
	if d.places, p.LeftOut, err = b.places(p.Source, code, ask.MemberID); err != nil {
		return nil, err
	}
	if err := rank(d.places, b.stored.rules.Weights, b.stored.rules.Points); err != nil {
		return nil, err
	}
	// Asked before a step moves its places to the front: the rules share what the step leaves.
	leads := len(d.places) > 0 && d.places[0].Does == Stay
	if b.stored.rules.Mix == MixPlan {
		step, openQ, err := b.next(now)
		if err != nil {
			return nil, err
		}
		if step != nil {
			p.Step = &Step{Kind: string(step.Kind), Ask: step.State != fixstep.ToDo, OpenQuestion: openQ}
			if err := b.serve(d.places, *step, code); err != nil {
				return nil, err
			}
		}
	}
	d.places = slices.DeleteFunc(d.places, func(c candidate) bool { return c.Does == Stay && !c.InPlan && (c.idle || !leads) })
	if p.Waiting, err = b.list(ask.MemberID); err != nil {
		return nil, err
	}
	p.Rest = money.Zero(code)
	return d, b.available(p, code)
}

// fillShared carries values that stay identical across every stop of a Trial.
type fillShared struct {
	need    int64
	compare []Yearly
	close   *money.Money
}

// fill splits the amount of a plan that is ready. What it was given stays as it was.
func (b *book) fill(d draft, ask Ask) (*draft, error) {
	return b.fillWith(d, ask, nil)
}

func (b *book) fillWith(d draft, ask Ask, shared *fillShared) (*draft, error) {
	p, code := &d.plan, d.plan.Rest.Currency
	d.places, d.gets = slices.Clone(d.places), make([]int64, len(d.places))
	if p.Source != nil && ask.Amount != nil && ask.Amount.IsPositive() && ask.Amount.Currency == code {
		amount := *ask.Amount
		p.Amount = &amount
		if err := b.split(&d, ask.Fixed, code, shared); err != nil {
			return nil, err
		}
	}
	var preNeed *int64
	if shared != nil {
		preNeed = &shared.need
	}
	if err := b.concern(&d, ask.MemberID, code, preNeed); err != nil {
		return nil, err
	}
	for _, c := range d.places {
		p.Places = append(p.Places, c.Place)
	}
	p.Opening = d.opening(b.missing)
	p.Stamp = d.stamp()
	return &d, nil
}

func byName(a, b Choice) int {
	return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
}

// available works out what the page offers to fill in.
func (b *book) available(p *Plan, code string) error {
	p.Available = money.Zero(code)
	if p.Source == nil {
		return nil
	}
	most, err := b.within(p.Spendable.Amount, code)
	p.Available.Amount = min(p.Source.Free.Amount, most)
	return err
}

var shortOf = map[safespend.Verdict]ShortKind{
	safespend.Short: ShortBills, safespend.AsideShort: ShortAside, safespend.GoalsShort: ShortGoals, safespend.KeepShort: ShortKeep,
}

// short says what Home says is missing; nil when nothing is, and without an account that holds cash.
func (b *book) short() *Short {
	kind, missing := shortOf[b.spend.Verdict]
	if !missing || len(b.spend.Accounts) == 0 && len(b.spend.OverdrawnAccounts) == 0 {
		return nil
	}
	return &Short{Kind: kind, Amount: b.spend.Lacking}
}

// split gives every place its part of the amount.
func (b *book) split(d *draft, chosen map[string]money.Money, code string, shared *fillShared) error {
	fixed := map[string]int64{}
	for id, amount := range chosen {
		i := slices.IndexFunc(d.places, func(c candidate) bool { return c.ID == id })
		if i < 0 && id == "account:"+d.plan.Source.AccountID {
			continue // Chosen while the money was somewhere else.
		}
		if i < 0 || amount.IsNegative() || amount.Currency != code {
			d.wrong = true
			continue
		}
		fixed[id] = amount.Amount
		d.wrong = d.wrong || amount.Amount > d.places[i].most
	}
	p := &d.plan
	gets, rest, over, err := divide(p.Amount.Amount, d.places, fixed, b.stored.rules.Split)
	if err != nil {
		return err
	}
	d.gets, d.fixed, p.Rest = gets, fixed, money.New(rest, code)
	if over > 0 {
		much := money.New(over, code)
		p.Over = &much
	}
	for i := range d.places {
		c := &d.places[i]
		_, c.Fixed = fixed[c.ID]
		if err := b.give(c, gets[i], code); err != nil {
			return err
		}
	}
	if shared != nil {
		p.Compare = slices.Clone(shared.compare)
		if shared.close != nil {
			near := *shared.close
			p.Close = &near
		}
		return nil
	}
	return d.compare(b.Rates, code)
}

// give says what a part does at its place.
func (b *book) give(c *candidate, amount int64, code string) error {
	gets := money.New(amount, code)
	arrives, err := b.Rates.Convert(gets, c.code)
	if err != nil {
		return err
	}
	if c.Lacks != nil && (amount >= c.enough || arrives.Amount > c.Lacks.Amount) {
		arrives = *c.Lacks
	}
	c.Gets, c.Arrives = &gets, &arrives
	if c.most != allocate.NoLimit {
		most := money.New(c.most, code)
		c.Most = &most
		switch {
		case amount < c.most:
		case c.most < c.enough:
			c.Full = AtTheMost
		case c.Kind == Goal:
			c.Full = Reaches
		default:
			c.Full = PaysOff
		}
	}
	if c.Rate == nil {
		return nil
	}
	yearly, err := whole(interest(*c.Rate, amount), code, b.Rates.TwoDecimals)
	if err == nil && yearly.IsPositive() {
		c.Yearly = &yearly
	}
	return err
}

// interest is what an amount earns or saves in a year, not rounded, in minor units.
func interest(rate money.Rate, amount int64) money.Rate {
	times, _ := money.NewRate(amount, 1) // fails only for a division by zero
	return rate.Mul(times)
}

// whole rounds an amount in minor units to whole units of its currency.
func whole(minor money.Rate, code string, in currency.Units) (money.Money, error) {
	one := in.Whole(code)
	per, err := money.NewRate(1, one)
	if err != nil {
		return money.Money{}, err
	}
	count, err := minor.Mul(per).Of(1, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(count, code).Mul(one)
}

// compare works out what the whole amount would do at each place.
func (d *draft) compare(rates currency.Rates, code string) error {
	yearly := func(c candidate) money.Rate { return interest(c.interest, min(d.plan.Amount.Amount, c.most)) }
	order := slices.Clone(d.places)
	slices.SortStableFunc(order, func(x, y candidate) int {
		if known := func(c candidate) int {
			if c.Rate != nil {
				return 0
			}
			return 1
		}; known(x) != known(y) {
			return known(x) - known(y)
		}
		return yearly(y).Cmp(yearly(x))
	})
	for _, c := range order {
		line := Yearly{PlaceID: c.ID, Name: c.Name}
		if c.Rate != nil {
			amount, err := whole(yearly(c), code, rates.TwoDecimals)
			if err != nil {
				return err
			}
			line.Amount = &amount
		}
		d.plan.Compare = append(d.plan.Compare, line)
	}
	if len(d.places) < 2 || d.places[0].Rate == nil || d.places[1].Rate == nil {
		return nil
	}
	minus, err := money.NewRate(-1, 1)
	if err != nil {
		return err
	}
	apart := yearly(d.places[0]).Add(yearly(d.places[1]).Mul(minus))
	if apart.Sign() < 0 {
		apart = apart.Mul(minus)
	}
	minor, err := apart.Of(1, money.RoundHalfAwayFromZero)
	if err != nil {
		return err
	}
	base, err := rates.Convert(money.New(minor, code), rates.Base)
	if err != nil {
		return err
	}
	if base.Amount > closeUnits*rates.TwoDecimals.Whole(rates.Base) {
		return nil
	}
	near, err := whole(apart, code, rates.TwoDecimals)
	if err != nil {
		return err
	}
	d.plan.Close = &near
	return nil
}

func (d *draft) opening(extra []string) Opening {
	var out Opening
	out.Missing = append(out.Missing, extra...)
	for _, l := range d.plan.LeftOut {
		if l.Why == NoRate {
			out.Missing = append(out.Missing, l.Currency)
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	named := d.places
	if d.plan.Amount != nil {
		named = nil
		for i, c := range d.places {
			if d.gets[i] > 0 {
				named = append(named, c)
			}
		}
	}
	place := func(i int) *Place {
		if i >= len(named) {
			return nil
		}
		return &named[i].Place
	}
	out.First, out.Second = place(0), place(1)
	switch {
	case len(d.places) == 0 && len(d.plan.LeftOut) == 0:
		out.Case = CaseEmpty
	case len(d.places) == 0:
		out.Case = CaseLeftOut
	case d.plan.Amount == nil:
		out.Case = CaseNext
	case len(named) == 0:
		out.Case = CaseNone
	case len(named) == 1:
		out.Case = CaseOne
	case len(named) == 2:
		out.Case = CaseTwo
	default:
		out.Case, out.More = CaseMany, len(named)-1
	}
	return out
}

// stamp changes with the split, the limits and the reasons, and not with a name.
func (d *draft) stamp() kernel.Stamp {
	p := &d.plan
	places := slices.Clone(p.Places)
	for i := range places {
		places[i].Name = ""
		places[i].Goals = slices.Clone(places[i].Goals)
		for j := range places[i].Goals {
			places[i].Goals[j].Name = ""
		}
	}
	from := ""
	if p.Source != nil {
		from = p.Source.AccountID
	}
	return stampOf(from, p.Amount, p.Rest, p.Over, p.Step, places)
}

// list returns the transfers still to be made, the newest first.
func (b *book) list(memberID string) ([]Waiting, error) {
	var out []Waiting
	for _, e := range b.waiting {
		to, there := b.Account(e.DestinationID)
		from, known := b.Account(e.FromID)
		if there && !sees(memberID, to.OwnerID) {
			continue
		}
		w := Waiting{ID: e.ID, AccountID: e.DestinationID, Name: to.Name, Amount: waiting.Amount(e), Since: waiting.Since(e)}
		if known {
			w.FromAccountID, w.From = from.ID, from.Name
		}
		if w.Amount.Currency == "" {
			w.Amount.Currency = b.Rates.Base
		}
		w.Arrives = w.Amount
		if there {
			comes, rated, err := waiting.Arrives(e, to.Currency, b.Rates)
			if err != nil {
				return nil, err
			}
			if rated {
				w.Arrives = comes
			}
		}
		if b.cached != nil {
			w.Stamp = b.cached.waitingStamps[e.ID]
		} else {
			var err error
			if w.Stamp, err = kernel.StampOf(b.r, kernel.Earmarks, e.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, w)
	}
	created := map[string]time.Time{}
	for _, e := range b.waiting {
		created[e.ID] = e.CreatedAt
	}
	slices.SortFunc(out, func(x, y Waiting) int {
		return cmp.Or(created[y.ID].Compare(created[x.ID]), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

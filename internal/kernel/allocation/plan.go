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
	return query(ctx, s, func(b *book) ([]Source, error) { return b.sources(memberID) })
}

func (s service) Plan(ctx context.Context, ask Ask) (Plan, error) {
	return query(ctx, s, func(b *book) (Plan, error) {
		d, err := b.draft(s.k.Now(), ask)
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

func query[T any](ctx context.Context, s service, answer func(*book) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		b, err := read(r, s.k.Now())
		if err != nil {
			var none T
			return none, err
		}
		return answer(b)
	})
}

// draft is a plan with what Share needs to know besides.
type draft struct {
	plan   Plan
	places []candidate
	gets   []int64
	// wrong says that somebody chose an amount that a place cannot take.
	wrong bool
}

// refusal says why the plan cannot be shared out; nil when it can.
func (d *draft) refusal() error {
	var problems kernel.Problems
	switch p := &d.plan; {
	case p.Amount == nil:
		problems.Add("amount", ProblemAmount)
	case p.Source == nil:
		problems.Add("from", ProblemFrom)
	case d.wrong || p.Over != nil:
		problems.Add("fixed", ProblemFixed)
	case p.Amount.Amount > p.Source.Free.Amount:
		problems.Add("amount", ProblemFree, p.Source.Name, p.Source.Free)
	case !slices.ContainsFunc(d.gets, func(amount int64) bool { return amount > 0 }):
		problems.Add("amount", ProblemNothing)
	}
	return problems.Err()
}

func (b *book) draft(now time.Time, ask Ask) (*draft, error) {
	d, err := b.ready(now, ask)
	if err != nil {
		return nil, err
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
	if i := slices.IndexFunc(b.stored.own, func(m domain.AllocationProfile) bool { return m.ID == b.stored.rules.Mix }); i >= 0 {
		p.MixName = b.stored.own[i].Name
	}
	members, err := kernel.List(b.r, kernel.Members)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		p.Members = append(p.Members, Choice{ID: m.ID, Name: m.Name})
	}
	slices.SortFunc(p.Members, byName)
	sources, err := b.sources(ask.MemberID)
	if err != nil {
		return nil, err
	}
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
	if b.stored.rules.Mix == MixPlan {
		step, err := b.next(now)
		if err != nil {
			return nil, err
		}
		if step != nil {
			p.Step = &Step{Kind: string(step.Kind), Ask: step.State != fixstep.ToDo}
			if err := b.serve(d.places, *step, code); err != nil {
				return nil, err
			}
		}
	}
	if p.Waiting, err = b.list(ask.MemberID); err != nil {
		return nil, err
	}
	p.Rest = money.Zero(code)
	return d, b.available(p, code)
}

// fill splits the amount of a plan that is ready. What it was given stays as it was.
func (b *book) fill(d draft, ask Ask) (*draft, error) {
	p, code := &d.plan, d.plan.Rest.Currency
	d.places, d.gets = slices.Clone(d.places), make([]int64, len(d.places))
	if p.Source != nil && ask.Amount != nil && ask.Amount.IsPositive() && ask.Amount.Currency == code {
		amount := *ask.Amount
		p.Amount = &amount
		if err := b.split(&d, ask.Fixed, code); err != nil {
			return nil, err
		}
	}
	if err := b.concern(&d, ask.MemberID, code); err != nil {
		return nil, err
	}
	for _, c := range d.places {
		p.Places = append(p.Places, c.Place)
	}
	p.Opening = d.opening()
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
	if !missing || len(b.spend.Accounts) == 0 {
		return nil
	}
	return &Short{Kind: kind, Amount: b.spend.Lacking}
}

// split gives every place its part of the amount.
func (b *book) split(d *draft, chosen map[string]money.Money, code string) error {
	fixed := map[string]int64{}
	for id, amount := range chosen {
		i := slices.IndexFunc(d.places, func(c candidate) bool { return c.ID == id })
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
	d.gets, p.Rest = gets, money.New(rest, code)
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
	yearly, err := units(interest(*c.Rate, amount), code)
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

// unit is how many minor units a unit of a currency has.
func unit(code string) int64 {
	one := int64(1)
	for range currency.Decimals(code) {
		one *= 10
	}
	return one
}

// units rounds an amount in minor units to whole units of its currency.
func units(minor money.Rate, code string) (money.Money, error) {
	one := unit(code)
	per, err := money.NewRate(1, one)
	if err != nil {
		return money.Money{}, err
	}
	whole, err := minor.Mul(per).Of(1, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, err
	}
	return money.New(whole, code).Mul(one)
}

// compare works out what the whole amount would do at each place.
func (d *draft) compare(rates currency.Rates, code string) error {
	whole := func(c candidate) money.Rate { return interest(c.interest, min(d.plan.Amount.Amount, c.most)) }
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
		return whole(y).Cmp(whole(x))
	})
	for _, c := range order {
		line := Yearly{PlaceID: c.ID, Name: c.Name}
		if c.Rate != nil {
			amount, err := units(whole(c), code)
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
	apart := whole(d.places[0]).Add(whole(d.places[1]).Mul(minus))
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
	if base.Amount > closeUnits*unit(rates.Base) {
		return nil
	}
	near, err := units(apart, code)
	if err != nil {
		return err
	}
	d.plan.Close = &near
	return nil
}

// concern finds the one thing to know before sharing out.
func (b *book) concern(d *draft, memberID, code string) error {
	p := &d.plan
	use := func(amount int64) *money.Money {
		if amount <= 0 {
			return nil
		}
		out := money.New(amount, code)
		return &out
	}
	if p.Amount != nil && p.Amount.Amount > p.Source.Free.Amount {
		p.Concern = &Concern{Kind: ConcernShort, Amount: money.New(p.Amount.Amount-p.Source.Free.Amount, code), Use: use(p.Source.Free.Amount)}
		return nil
	}
	var needs []money.Money
	for _, g := range b.Goals {
		if sees(memberID, g.OwnerID) {
			needs = append(needs, g.Needs)
		}
	}
	need, err := b.sum(needs)
	if err != nil {
		return err
	}
	if p.Amount != nil {
		if spoken, err := b.spoken(d, code, use); err != nil || spoken {
			return err
		}
	}
	if need > 0 {
		p.Concern = &Concern{Kind: ConcernGoals, Amount: money.New(need, b.Rates.Base)}
		return nil
	}
	if p.Amount == nil {
		return nil
	}
	return b.keeps(d, code, use)
}

// spoken warns when the amount takes money that bills or goals need. What goals get in the split of the
// part they still need this month is no such money, because Home has taken it off for them already.
func (b *book) spoken(d *draft, code string, use func(int64) *money.Money) (bool, error) {
	spare, err := b.within(b.left, code)
	if err != nil {
		return false, err
	}
	over := func(amount int64, gets []int64) (int64, error) {
		for i, c := range d.places {
			needs, err := b.needs(c, code)
			if err != nil {
				return 0, err
			}
			amount -= min(max(gets[i], 0), needs)
		}
		return amount - spare, nil
	}
	much, err := over(d.plan.Amount.Amount, d.gets)
	if err != nil || much <= 0 {
		return false, err
	}
	most, err := b.most(d, func(amount int64, gets []int64) (bool, error) {
		much, err := over(amount, gets)
		return much <= 0, err
	})
	d.plan.Concern = &Concern{Kind: ConcernSpoken, Amount: money.New(much, code), Until: safespend.Until(b.Today), Use: use(most)}
	return true, err
}

// needs is what the goals of a place still ask for this month, those that pay off a debt at its place.
func (b *book) needs(c candidate, code string) (int64, error) {
	of := c.Goals
	if c.Kind == Goal {
		of = []Choice{{ID: c.RecordID}}
	}
	var sum int64
	for _, goal := range of {
		g, ok := b.Goal(goal.ID)
		if !ok || g.Needs.IsZero() {
			continue
		}
		needs, err := b.Rates.Convert(g.Needs, code)
		if err == nil {
			sum, err = money.Add(sum, needs.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// most returns the largest amount below the one of the plan that fits when it is split by the rules. When
// an amount fits, every smaller one has to fit too.
func (b *book) most(d *draft, fits func(amount int64, gets []int64) (bool, error)) (int64, error) {
	low, high := int64(0), d.plan.Amount.Amount
	for low+1 < high {
		middle := low + (high-low)/2
		gets, _, _, err := divide(middle, d.places, nil, b.stored.rules.Split)
		if err != nil {
			return 0, err
		}
		if ok, err := fits(middle, gets); err != nil {
			return 0, err
		} else if ok {
			low = middle
		} else {
			high = middle
		}
	}
	return low, nil
}

// keeps warns when less would stay after bills and goals than the household wants to keep. What is set
// aside for a goal does not count as kept, because no cent counts for both (CashFlux.SafeSpend).
func (b *book) keeps(d *draft, code string, use func(int64) *money.Money) error {
	if !b.Keep.IsPositive() || !b.isCash(d.plan.Source.AccountID) {
		return nil
	}
	left := func(gets []int64) (after int64, leaves bool, err error) {
		var goes int64
		for i, c := range d.places {
			if c.Does == SetAside || c.Does == Transfer && !b.isCash(c.RecordID) {
				goes += gets[i]
			}
		}
		base, err := b.Rates.Convert(money.New(goes, code), b.Rates.Base)
		if err != nil {
			return 0, false, err
		}
		after, err = money.Sub(b.left, base.Amount)
		return after, goes > 0, err
	}
	after, leaves, err := left(d.gets)
	if err != nil || !leaves || after >= b.Keep.Amount {
		return err
	}
	most, err := b.most(d, func(_ int64, gets []int64) (bool, error) {
		there, _, err := left(gets)
		return there >= b.Keep.Amount, err
	})
	d.plan.Concern = &Concern{Kind: ConcernKeep, Amount: money.New(max(after, 0), b.Rates.Base), Use: use(most)}
	return err
}

func (d *draft) opening() Opening {
	var out Opening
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
		var err error
		if w.Stamp, err = kernel.StampOf(b.r, kernel.Earmarks, e.ID); err != nil {
			return nil, err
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

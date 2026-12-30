// SPDX-License-Identifier: MIT

package allocation

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/allocate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// candidate is a place while its part is worked out. Amounts without a currency are in the one of the
// source.
type candidate struct {
	Place
	code string
	// enough is what it takes to give a debt or a goal all that it lacks, and allocate.NoLimit for other
	// places. most is the same, or Rules.Most when that is less.
	enough, most int64
	// below is Overdrawn in the currency of the plan.
	below int64
	// first is what it gets before the others when it serves the step of Fix my finances.
	first    int64
	percent  int // of a goal
	interest money.Rate
	// idle is the source when it earns nothing: money that stays there went nowhere. It is a place only
	// when a step of Fix my finances wants savings and nothing else can hold them.
	idle bool
	// rank is its position by the rules, before a step moves its places to the front.
	rank int
}

// places returns where money can go, without an order, and what is left out.
func (b *book) places(from *Source, code, memberID string) ([]candidate, []LeftOut, error) {
	var in []candidate
	var out []LeftOut
	add := func(c candidate, why LeftOut) error {
		if b.cached.leftOut[c.ID] {
			why = LeftOut{Why: Chosen}
		}
		if why.Why != "" && c.idle {
			return nil
		}
		if why.Why != "" {
			why.ID, why.RecordID, why.Name, why.Kind = c.ID, c.RecordID, c.Name, c.Kind
			out = append(out, why)
			return nil
		}
		if err := b.limit(&c, code); err != nil {
			return err
		}
		in = append(in, c)
		return nil
	}
	for _, a := range b.Accounts {
		if a.Archived || !a.InViewOf(memberID) {
			continue
		}
		c, why, ok, err := b.account(a, code)
		if err == nil && ok {
			if from != nil && from.AccountID == a.ID {
				c.Does, c.idle = Stay, c.Rate == nil
			}
			err = add(c, why)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	for _, g := range b.Goals {
		if !g.Active() || !sees(memberID, g.OwnerID) {
			continue
		}
		if _, pays := b.Debt(g.Goal); pays && g.Known() {
			continue // The debt is the place, and names the goal.
		}
		if err := add(b.goal(g, code)); err != nil {
			return nil, nil, err
		}
	}
	slices.SortFunc(out, func(x, y LeftOut) int { return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID)) })
	return in, out, nil
}

// account returns an account as a place. ok is false for one that is none and not worth mentioning.
func (b *book) account(a domain.Account, code string) (c candidate, why LeftOut, ok bool, err error) {
	c = candidate{code: a.Currency, Place: Place{ID: "account:" + a.ID, RecordID: a.ID, Name: a.Name, Does: Transfer}}
	why = b.rated(a.Currency, code)
	if a.IsLiability() {
		if a.Type == domain.TypeUtilities {
			return c, why, false, nil
		}
		lacks, err := b.owed(a)
		if err != nil || !lacks.IsPositive() {
			return c, why, false, err
		}
		c.Kind, c.Lacks = Debt, &lacks
		percent, known := a.RateAPROn(b.Today)
		rate, bad := money.Percent(percent)
		switch {
		case why.Why != "":
		case !known || bad != nil || rate.Sign() < 0 || !possible(rate):
			why.Why = NoInterest
		case rate.Sign() == 0:
			why.Why = InterestFree
		default:
			c.Rate = &rate
		}
		b.goalsOf(a, &c)
		if len(c.Goals) > 0 && (why.Why == NoInterest || why.Why == InterestFree) {
			why = LeftOut{} // Somebody wants to pay it off, whatever it costs.
		}
		return c, why, true, nil
	}
	switch accountkind.OfType(a.Type) {
	case accountkind.Cash:
		c.Kind = Cash
	case accountkind.Invested:
		c.Kind = Investment
	default:
		return c, why, false, nil
	}
	lacks, err := b.owed(a)
	if err != nil {
		return c, why, false, err
	}
	if lacks.IsPositive() {
		c.Overdrawn = &lacks
	}
	if until := b.lockedUntil(a); !until.IsZero() && why.Why == "" {
		why = LeftOut{Why: Locked, Until: until}
	}
	for _, percent := range []float64{a.APY, a.ExpectedReturnAPR} { // float: rates as the account stores them, read exactly below
		if rate, err := money.Percent(percent); err == nil && rate.Sign() > 0 && possible(rate) {
			c.Rate = &rate
			break
		}
	}
	return c, why, true, nil
}

// possible reports whether money can earn or cost as much in a year: less than a thousand times itself. A damaged file
// can say more, and nothing could be worked out with that.
func possible(rate money.Rate) bool {
	most, err := money.NewRate(1000, 1)
	return err == nil && rate.Cmp(most) < 0
}

// goalsOf puts the active goals that pay off a debt with it: the one for which it is needed first says
// what a month needs, and by what day.
func (b *book) goalsOf(debt domain.Account, c *candidate) {
	for _, g := range b.Goals {
		if to, pays := b.Debt(g.Goal); !pays || to.ID != debt.ID || !g.Active() || !g.Known() {
			continue
		}
		if len(c.Goals) == 0 {
			c.percent = percentOf(g)
			if !g.TargetDate.IsZero() {
				c.Day, c.Monthly = dateutil.CalendarDayUTC(g.TargetDate), partOf(g)
			}
		}
		c.Goals = append(c.Goals, Choice{ID: g.ID, Name: g.Name})
	}
}

// partOf is a goal's part of a month as a copy: the goal itself is kept for the next answer.
func partOf(g goalplan.Goal) *money.Money {
	if g.Part == nil {
		return nil
	}
	part := *g.Part
	return &part
}

func (b *book) goal(g goalplan.Goal, code string) (candidate, LeftOut) {
	c := candidate{code: g.TargetAmount.Currency, Place: Place{ID: "goal:" + g.ID, RecordID: g.ID, Name: g.Name, Kind: Goal, Does: SetAside}}
	if !g.Known() {
		b.addMissing(g.Missing...)
		return c, LeftOut{Why: NoRate, Currency: g.Missing[0]}
	}
	lacks := g.ToGo
	c.Lacks = &lacks
	if !g.TargetDate.IsZero() {
		c.Day, c.Monthly = dateutil.CalendarDayUTC(g.TargetDate), partOf(g)
	}
	c.percent = percentOf(g)
	if debt, looks := b.AsksFor(g.Goal); looks {
		return c, LeftOut{Why: MaybeDebt, DebtID: debt.ID, Debt: debt.Name}
	}
	return c, b.rated(c.code, code)
}

func percentOf(g goalplan.Goal) int {
	percent, err := money.MulDiv(max(g.Have.Amount, 0), 100, g.TargetAmount.Amount, money.RoundTowardZero)
	if err != nil {
		return 0
	}
	return int(min(percent, 100))
}

// rated says when an amount in a currency cannot be given in another one.
func (b *book) rated(place, code string) LeftOut {
	for _, currency := range []string{place, code} {
		if !b.Rates.Has(currency) {
			return LeftOut{Why: NoRate, Currency: currency}
		}
	}
	return LeftOut{}
}

// owed returns what is still owed on a debt, or missing in an overdrawn account, when all waiting transfers to it
// are made.
func (b *book) owed(a domain.Account) (money.Money, error) {
	left, err := b.Owed(a)
	if err != nil {
		return left, err
	}
	for _, e := range b.waiting {
		if e.DestinationID != a.ID {
			continue
		}
		comes, known, err := waiting.Arrives(e, a.Currency, b.Rates)
		if err == nil && known {
			left, err = left.Sub(comes)
		}
		if err != nil {
			return left, err
		}
	}
	return left, nil
}

// limit works out the most a place can take.
func (b *book) limit(c *candidate, code string) error {
	c.enough, c.most = allocate.NoLimit, allocate.NoLimit
	var err error
	if c.Lacks != nil {
		if c.enough, err = b.enough(*c.Lacks, code); err != nil {
			return err
		}
		c.most = c.enough
	}
	if c.Overdrawn != nil {
		if c.below, err = b.enough(*c.Overdrawn, code); err != nil {
			return err
		}
	}
	if rule := b.stored.rules.Most; rule != nil {
		base, err := b.Rates.Convert(*rule, b.Rates.Base)
		if currency.NoRate(err) {
			return nil
		}
		if err != nil {
			return err
		}
		most, err := b.within(base.Amount, code)
		if err != nil {
			return err
		}
		c.most = min(c.most, most)
	}
	return nil
}

// rank gives every place its points and puts them in their order. The source is before a place that is just
// as good, because no money has to move for it.
func rank(places []candidate, weights Weights, points []Points) error {
	var highest *money.Rate
	for _, c := range places {
		if c.Rate != nil && (highest == nil || c.Rate.Cmp(*highest) > 0) {
			highest = c.Rate
		}
	}
	for i := range places {
		c := &places[i]
		var interest, debt int64
		if c.Rate != nil {
			c.Highest, c.interest = c.Rate.Cmp(*highest) == 0, *c.Rate
			part, err := c.Rate.Div(*highest)
			if err != nil {
				return err
			}
			if interest, err = part.Of(100, money.RoundHalfAwayFromZero); err != nil {
				return err
			}
		}
		if c.Kind == Debt {
			debt = 100
		}
		at := slices.IndexFunc(points, func(p Points) bool { return p.Kind == c.Kind })
		c.Lines = []Line{{ByInterest, int(interest), weights.Interest}, {BySafe, points[at].Safe, weights.Safe},
			{ByAccess, points[at].Access, weights.Access}, {ByDebt, int(debt), weights.Debt}, {ByGoal, c.percent, weights.Goal}}
		c.Score = score(c.Lines)
	}
	stays := func(c candidate) int {
		if c.Does == Stay {
			return 0
		}
		return 1
	}
	slices.SortFunc(places, func(x, y candidate) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), y.interest.Cmp(x.interest), stays(x)-stays(y), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	for i := range places {
		places[i].rank = i
	}
	return nil
}

// score is the average of the points, each counted with its weight, rounded half up.
func score(lines []Line) int {
	sum, weight := 0, 0
	for _, l := range lines {
		sum, weight = sum+l.Points*l.Weight, weight+l.Weight
	}
	return (2*sum + weight) / (2 * weight)
}

// serve puts the places first that serve a step of Fix my finances, in the order of that step. When
// the step is a question that nobody answered, nobody knows which places those are.
//
// A debt comes first with all that is owed, and so does an overdrawn account with what it still lacks. Savings have no end of
// their own there: what is shared out is counted in them already, and stays in them.
func serve(places []candidate, step fixstep.Step) {
	if step.State != fixstep.ToDo {
		return
	}
	at := map[string]int{}
	take := func(id string, first int64) {
		i := slices.IndexFunc(places, func(c candidate) bool { return c.ID == id && !c.InPlan })
		if i >= 0 && first > 0 {
			places[i].InPlan, places[i].first = true, first
			at[id] = len(at)
		}
	}
	switch step.Kind {
	case fixstep.Starter, fixstep.Reserve, fixstep.Deductibles:
		if step.Savings != nil && step.Savings.GoalID != "" {
			take("goal:"+step.Savings.GoalID, allocate.NoLimit)
		}
		for _, c := range places {
			if c.Kind == Cash && !c.idle {
				take(c.ID, allocate.NoLimit)
			}
		}
		if i := slices.IndexFunc(places, func(c candidate) bool { return c.Kind == Cash && c.idle }); i >= 0 && len(at) == 0 {
			take(places[i].ID, allocate.NoLimit)
		}
	default:
		for _, debt := range step.Debts {
			id, first := "account:"+debt.AccountID, int64(allocate.NoLimit)
			if i := slices.IndexFunc(places, func(c candidate) bool { return c.ID == id }); i >= 0 && debt.Overdrawn {
				first = places[i].below
			}
			take(id, first)
		}
	}
	slices.SortStableFunc(places, func(x, y candidate) int {
		switch {
		case x.InPlan && y.InPlan:
			return cmp.Compare(at[x.ID], at[y.ID])
		case x.InPlan:
			return -1
		case y.InPlan:
			return 1
		}
		return 0
	})
}

// byRank gives the first place by the rules all it has room for, then the next.
func byRank(amount int64, places []candidate, room []int64) (gets []int64, rest int64) {
	at := make([]int, len(places))
	for i := range at {
		at[i] = i
	}
	slices.SortStableFunc(at, func(x, y int) int { return cmp.Compare(places[x].rank, places[y].rank) })
	ranked := make([]int64, len(at))
	for i, place := range at {
		ranked[i] = room[place]
	}
	parts, rest := allocate.InOrder(amount, ranked)
	gets = make([]int64, len(at))
	for i, place := range at {
		gets[place] = parts[i]
	}
	return gets, rest
}

// divide splits an amount: first what a person chose, then the places that serve the step, then all by
// the rules. over is how much more a person chose than there is.
func divide(amount int64, places []candidate, fixed map[string]int64, split Split) (gets []int64, rest, over int64, err error) {
	gets = make([]int64, len(places))
	first, room := make([]int64, len(places)), make([]int64, len(places))
	rest = amount
	for i, c := range places {
		if chosen, ok := fixed[c.ID]; ok {
			gets[i] = chosen
			if rest, err = money.Sub(rest, chosen); err != nil {
				return nil, 0, 0, err
			}
			continue
		}
		first[i], room[i] = min(c.first, c.most), c.most
	}
	if rest < 0 {
		return gets, 0, -rest, nil
	}
	early, rest := allocate.InOrder(rest, first)
	parts := make([]allocate.Part, len(places))
	for i, c := range places {
		var err error
		if gets[i], err = money.Add(gets[i], early[i]); err != nil {
			return nil, 0, 0, err
		}
		if room[i], err = money.Sub(room[i], early[i]); err != nil {
			return nil, 0, 0, err
		}
		parts[i] = allocate.Part{Weight: int64(c.Score), Most: room[i]}
	}
	var late []int64
	if split == Order {
		late, rest = byRank(rest, places, room)
	} else if late, rest, err = allocate.Each(rest, parts); err != nil {
		return nil, 0, 0, err
	}
	for i := range gets {
		if gets[i], err = money.Add(gets[i], late[i]); err != nil {
			return nil, 0, 0, err
		}
	}
	return gets, rest, 0, nil
}

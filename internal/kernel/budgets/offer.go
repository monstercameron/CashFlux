// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// need is a budget that asks for money.
type need struct {
	budget domain.Budget
	stamp  kernel.Stamp
	// amount is what was asked for, and by what it is over or short for its bills now.
	amount, by money.Money
}

func (s service) CoverOffer(ctx context.Context, ask CoverAsk) (CoverOffer, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (CoverOffer, error) {
		in, err := s.view(r, ask.Day)
		if err != nil {
			return CoverOffer{}, err
		}
		p := picture{calendar: in}
		if p.figures, err = in.figures(r); err != nil {
			return CoverOffer{}, err
		}
		all, err := kernelread.LiveBudgets(r)
		if err != nil {
			return CoverOffer{}, err
		}
		member, err := in.member(r, ask.MemberID)
		if err != nil {
			return CoverOffer{}, err
		}
		all, _ = split(budgeting.ViewBudgets(all, member), func(b domain.Budget) bool { return p.figures.Period.Own(b).Begun(b) })
		needs, err := p.needs(r, all, ask)
		if err != nil {
			return CoverOffer{}, err
		}
		poolAsOf := dateutil.DayStart(in.day)
		if today := dateutil.DayStart(in.now); poolAsOf.After(today) {
			poolAsOf = today
		}
		snap, err := s.loadPool(r, in, poolAsOf)
		if err != nil {
			return CoverOffer{}, err
		}
		out := CoverOffer{
			NextGives:  len(needs) > 0 && !slices.ContainsFunc(needs, func(n need) bool { return p.keepsLeft(n.budget) }),
			PoolStamps: snap.stamps,
		}
		if snap.pool != nil {
			out.Pool = snap.pool.Currencies
		}
		switch {
		case ask.FromNext:
			err = p.fromNext(needs, &out)
		case ask.UsePool || ask.PoolOnly:
			err = p.fromPoolAndOthers(r, all, needs, ask, snap, &out)
		default:
			err = p.fromOthers(all, needs, ask.FromIDs, &out)
		}
		if err != nil {
			return CoverOffer{}, err
		}
		return out, p.addUp(r, needs, &out)
	})
}

// own returns the figures to measure a budget with.
func (p picture) own(b domain.Budget) budgeting.ViewInput {
	in := p.figures
	in.Period = in.Period.Own(b)
	return in
}

// needs lists the budgets that ask for money, by name.
func (p picture) needs(r kernel.Reader, all []domain.Budget, ask CoverAsk) ([]need, error) {
	var out []need
	var problems kernel.Problems
	for id := range ask.To {
		if !slices.ContainsFunc(all, func(b domain.Budget) bool { return b.ID == id }) {
			if b, err := kernel.Require(r, kernel.Budgets, id); err != nil {
				return nil, err
			} else if !b.EndedOn.IsZero() {
				return nil, kernel.ErrNotFound
			}
			problems.Add("", ProblemSource) // It belongs to somebody else.
		}
	}
	for _, b := range all {
		asked, named := ask.To[b.ID]
		if ask.To != nil && !named || ask.To == nil && (b.IsSaving() || b.TrackingOnly) {
			continue
		}
		b = b.WithBaseCurrency(p.base)
		line := p.figuresOf(budgeting.EvaluateViewBudget(b, p.own(b)))
		p.stand(&line)
		by := money.Zero(b.Limit.Currency)
		if line.Standing == OverLimit || named && line.Standing == ShortForBills {
			by = line.By
		}
		if asked.Currency == "" && line.Standing != Unknown {
			asked = by
		}
		switch {
		case b.IsSaving() || b.TrackingOnly:
			problems.Add("", ProblemSource)
		case line.Standing == Unknown && named:
			problems.Add("", ProblemUnavailable, b.Name)
		case line.Standing == Unknown || !named && !asked.IsPositive():
		case asked.Currency != b.Limit.Currency:
			problems.Add("amount", ProblemCurrency, b.Limit.Currency)
		case asked.IsNegative():
			problems.Add("amount", ProblemAmount)
		default:
			stamp, err := kernel.StampOf(r, kernel.Budgets, b.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, need{budget: b, stamp: stamp, amount: asked, by: by})
		}
	}
	slices.SortFunc(out, func(a, b need) int {
		return cmp.Or(cmp.Compare(a.budget.Name, b.budget.Name), cmp.Compare(a.budget.ID, b.budget.ID))
	})
	return out, problems.Err()
}

// keepsLeft reports whether what the budget leaves or misses counts in its next period, so that borrowing from there
// would count it twice.
func (p picture) keepsLeft(b domain.Budget) bool {
	return p.figures.CarriesOn(b, p.of(b).day) || p.figures.PoolsOn(b, p.of(b).day) || p.pooled
}

// fromPoolAndOthers allocates from the shared overflow pool first per currency, then optionally
// splits any remaining need across donor budgets, merging each destination into a single Move.
func (p picture) fromPoolAndOthers(r kernel.Reader, all []domain.Budget, needs []need, ask CoverAsk, snap poolSnapshot, out *CoverOffer) error {
	avail := make(map[string]int64, len(snap.positions))
	for cur, pos := range snap.positions {
		if len(snap.missing[cur]) == 0 && pos.Available > 0 {
			avail[cur] = pos.Available
		}
	}
	poolDraws := make(map[string]money.Money)
	drawnByCur := make(map[string]int64)
	var poolAmounts []money.Money
	var remNeeds []need
	for _, n := range needs {
		cur := n.amount.Currency
		draw := min(n.amount.Amount, avail[cur])
		if draw > 0 {
			avail[cur] -= draw
			sum, err := money.Add(drawnByCur[cur], draw)
			if err != nil {
				return err
			}
			drawnByCur[cur] = sum
			m := money.New(draw, cur)
			poolDraws[n.budget.ID] = m
			poolAmounts = append(poolAmounts, m)
		}
		rem := n.amount.Amount - draw
		if rem > 0 {
			rn := n
			rn.amount = money.New(rem, cur)
			remNeeds = append(remNeeds, rn)
		}
	}
	for _, cur := range slices.Sorted(maps.Keys(drawnByCur)) {
		availAmt := snap.positions[cur].Available
		if len(snap.missing[cur]) > 0 {
			availAmt = 0
		}
		remAmt, err := money.Sub(availAmt, drawnByCur[cur])
		if err != nil {
			return err
		}
		out.PoolDraws = append(out.PoolDraws, OverflowPoolDrawSummary{
			Currency:  cur,
			Drawn:     money.New(drawnByCur[cur], cur),
			Available: money.New(availAmt, cur),
			Remaining: money.New(max(remAmt, 0), cur),
		})
	}
	var err error
	if out.PoolUsed, err = p.sumOwn(r, poolAmounts); err != nil {
		return err
	}
	if !ask.PoolOnly && len(remNeeds) > 0 {
		if err := p.fromOthers(all, remNeeds, ask.FromIDs, out); err != nil {
			return err
		}
	} else {
		// Still report available donor budgets so the UI knows whether other budgets can supplement or replace the pool.
		sources, _, err := p.collectSources(all, needs, []string{})
		if err != nil {
			return err
		}
		out.Sources = sources
	}
	for _, n := range needs {
		draw, ok := poolDraws[n.budget.ID]
		if !ok {
			continue
		}
		i := slices.IndexFunc(out.Moves, func(m Move) bool { return m.ToID == n.budget.ID })
		if i >= 0 {
			out.Moves[i].FromPool = draw
			continue
		}
		out.Moves = append(out.Moves, Move{ToID: n.budget.ID, Stamp: n.stamp, FromPool: draw})
	}
	return nil
}

// fromNext takes what each budget needs from its own next period, as far as that has it.
func (p picture) fromNext(needs []need, out *CoverOffer) error {
	for _, n := range needs {
		if p.keepsLeft(n.budget) {
			var problems kernel.Problems
			problems.Add("", ProblemFromNext, n.budget.Name)
			return problems.Err()
		}
		next := p.figures
		_, next.Period.Anchor = budgeting.RangeOn(n.budget, p.of(n.budget).day, p.weekStart, p.payday)
		funds, err := budgeting.CoverSourceFunds(n.budget, next)
		if err != nil {
			return err
		}
		if amount := min(n.amount.Amount, funds.Free.Amount); amount > 0 {
			out.Moves = append(out.Moves, Move{ToID: n.budget.ID, Stamp: n.stamp, FromNext: money.New(amount, n.amount.Currency)})
		}
	}
	return nil
}

// fromOthers takes the money from other budgets, which can only give in their own currency.
func (p picture) fromOthers(all []domain.Budget, needs []need, fromIDs []string, out *CoverOffer) error {
	sources, byCode, err := p.collectSources(all, needs, fromIDs)
	if err != nil {
		return err
	}
	out.Sources = sources
	for _, code := range slices.Sorted(maps.Keys(byCode)) {
		if err := share(out, byCode[code], code, fromIDs == nil); err != nil {
			return err
		}
	}
	return nil
}

// collectSources lists eligible donor budgets in the currencies of needs, sorted by available room.
func (p picture) collectSources(all []domain.Budget, needs []need, fromIDs []string) ([]Source, map[string][]need, error) {
	byCode := make(map[string][]need)
	for _, n := range needs {
		byCode[n.amount.Currency] = append(byCode[n.amount.Currency], n)
	}
	var sources []Source
	for _, b := range all {
		b = b.WithBaseCurrency(p.base)
		if b.IsSaving() || b.TrackingOnly || byCode[b.Limit.Currency] == nil || slices.ContainsFunc(needs, func(n need) bool { return n.budget.ID == b.ID }) {
			continue
		}
		v := budgeting.EvaluateViewBudget(b, p.own(b))
		funds, err := budgeting.CoverSourceFunds(b, p.figures)
		if currency.NoRate(err) {
			continue // It is on the page as a budget without figures.
		}
		if err != nil {
			return nil, nil, err
		}
		if !funds.CanGive() {
			continue
		}
		line := p.figuresOf(v)
		p.stand(&line)
		sources = append(sources, Source{
			ID: b.ID, Name: b.Name, Free: funds.Free, Kept: funds.Committed, After: funds.Remaining,
			// Until the choice below, Chosen says that the kernel may take from it.
			Chosen: slices.Contains(fromIDs, b.ID) || fromIDs == nil && !slices.Contains(needLook, line.Standing),
		})
	}
	slices.SortFunc(sources, func(a, b Source) int {
		return cmp.Or(cmp.Compare(a.Free.Currency, b.Free.Currency), cmp.Compare(b.Free.Amount, a.Free.Amount), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return sources, byCode, nil
}

// share splits what the budgets of one currency need among the sources and writes the moves.
func share(out *CoverOffer, needs []need, code string, few bool) error {
	wanted := make([]int64, len(needs))
	var total int64
	for i, n := range needs {
		wanted[i] = n.amount.Amount
		var err error
		if total, err = money.Add(total, n.amount.Amount); err != nil {
			return err
		}
	}
	missing := total
	var maxFree int64
	for i := range out.Sources {
		if s := &out.Sources[i]; s.Free.Currency == code && s.Chosen && s.Free.Amount > maxFree {
			maxFree = s.Free.Amount
		}
	}
	var inputs []budgeting.CoverSplitInput
	for i := range out.Sources {
		s := &out.Sources[i]
		if s.Free.Currency != code {
			continue
		}
		if s.Chosen = s.Chosen && s.Free.IsPositive() && (!few || missing > 0); s.Chosen {
			inputs = append(inputs, budgeting.CoverSplitInput{ID: s.ID, Cap: s.Free.Amount, Weight: coverWeight(s.Free.Amount, maxFree)})
			missing -= min(missing, s.Free.Amount)
		}
	}
	split, _ := budgeting.CoverSplit(total, inputs)
	if len(inputs) > 0 && total > 0 && split == nil {
		return fmt.Errorf("cover split failed for %s", code)
	}
	gives := make([]int64, len(inputs))
	for i, input := range inputs {
		gives[i] = split[input.ID]
	}
	for i := range out.Sources {
		s := &out.Sources[i]
		if s.Free.Currency == code {
			s.Gives = money.New(split[s.ID], code)
			s.After = money.New(s.After.Amount-split[s.ID], code)
		}
	}
	for i, parts := range budgeting.Deliver(wanted, gives) {
		from := make(map[string]money.Money)
		for j, part := range parts {
			if part > 0 {
				from[inputs[j].ID] = money.New(part, code)
			}
		}
		if len(from) > 0 {
			out.Moves = append(out.Moves, Move{ToID: needs[i].budget.ID, Stamp: needs[i].stamp, From: from})
		}
	}
	return nil
}

// addUp works out the totals of an offer.
func (p picture) addUp(r kernel.Reader, needs []need, out *CoverOffer) error {
	brings := make(map[string]money.Money)
	for _, move := range out.Moves {
		sum := move.FromNext
		if move.FromPool.IsPositive() {
			var err error
			if sum.Amount, err = money.Add(sum.Amount, move.FromPool.Amount); err != nil {
				return err
			}
			sum.Currency = move.FromPool.Currency
		}
		for _, amount := range move.From {
			var err error
			if sum.Amount, err = money.Add(sum.Amount, amount.Amount); err != nil {
				return err
			}
			sum.Currency = amount.Currency
		}
		if prev, ok := brings[move.ToID]; ok && prev.Currency != "" {
			var err error
			if sum, err = prev.Add(sum); err != nil {
				return err
			}
		}
		brings[move.ToID] = sum
	}
	var found, short, lacking []money.Money
	for _, n := range needs {
		got, ok := brings[n.budget.ID]
		if !ok {
			got = money.Zero(n.amount.Currency)
		}
		rest, err := n.amount.Sub(got)
		if err != nil {
			return err
		}
		stays, err := n.by.Sub(got)
		if err != nil {
			return err
		}
		if stays.Amount < rest.Amount {
			stays = rest
		}
		found, short, lacking = append(found, got), append(short, rest), append(lacking, stays)
	}
	var err error
	if out.Total, err = p.sumOwn(r, found); err != nil {
		return err
	}
	if out.Short, err = p.sumOwn(r, short); err != nil {
		return err
	}
	out.Lacking, err = p.sumOwn(r, lacking)
	return err
}

// coverWeight scales a minor-unit balance into a positive int weight without 32-bit overflow.
func coverWeight(amount, maxFree int64) int {
	if amount <= 0 {
		return 1
	}
	for maxFree > math.MaxInt {
		maxFree >>= 1
		amount >>= 1
	}
	if amount <= 0 {
		return 1
	}
	return int(amount)
}

// sumOwn adds amounts up in their own currency when they share one, otherwise in the base currency.
func (p picture) sumOwn(r kernel.Reader, amounts []money.Money) (kernel.Total, error) {
	if len(amounts) == 0 || slices.ContainsFunc(amounts, func(m money.Money) bool { return m.Currency != amounts[0].Currency }) {
		return p.sum(r, amounts)
	}
	sum := money.Zero(amounts[0].Currency)
	for _, amount := range amounts {
		var err error
		if sum, err = sum.Add(amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return kernel.Total{Amount: sum}, nil
}

// SPDX-License-Identifier: MIT

package debt

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

const (
	mostConcerns = 3
	mostPoints   = 60
	pastMonths   = 12
)

func (b *books) frame(members []domain.Member) Frame {
	out := Frame{CanEdit: b.canEdit, Currency: b.base}
	for _, account := range b.InUse {
		stated, known := b.Stated(account)
		out.HasDebts = out.HasDebts || account.Type != domain.TypeUtilities && (isDebt(account) || known && stated < 0)
		out.HasLoans = out.HasLoans || account.IsInstallment()
		out.HasCards = out.HasCards || account.Type == domain.TypeCreditCard
	}
	for _, d := range b.ordered(b.saved.Strategy) {
		out.Planned = append(out.Planned, Planned{AccountID: d.Account.ID, Name: d.Account.Name, Card: isCard(d.Account)})
	}
	for _, m := range members {
		out.Members = append(out.Members, Member{ID: m.ID, Name: m.Name})
	}
	return out
}

// ordered are the debts in the plan in the order in which money beyond the minimums reaches them.
func (b *books) ordered(by payoff.Strategy) []kernelread.PlannedDebt {
	out := make([]kernelread.PlannedDebt, 0, len(b.planned))
	for _, d := range payoff.Focus(b.debts(), by) {
		i := slices.IndexFunc(b.planned, func(p kernelread.PlannedDebt) bool { return p.Account.ID == d.ID })
		out = append(out, b.planned[i])
	}
	return out
}

// shown is the plan a view names: an extra and an order, and what comes of them.
type shown struct {
	extra int64
	by    payoff.Strategy
	ending
	// rows are the months of each planned debt in its own currency; the first two when it never ends.
	rows map[string][]payoff.DebtMonth
	// base are the same in the base currency.
	base map[string][]payoff.DebtMonth
}

func (b *books) show(extra int64, by payoff.Strategy) (shown, error) {
	out := shown{extra: extra, by: by, rows: map[string][]payoff.DebtMonth{}, base: map[string][]payoff.DebtMonth{}}
	var err error
	if out.ending, err = b.run(extra, by); err != nil {
		return shown{}, err
	}
	parts := out.plan.Debts
	if !out.ends {
		if parts, err = payoff.Months(b.debts(), extra, by, waits(b.debts())+2); err != nil {
			return shown{}, err
		}
	}
	for _, part := range parts {
		out.base[part.ID], out.rows[part.ID] = part.Rows, part.Own()
	}
	return out, nil
}

// view returns the extra and the order that a view asks for. What it does not name is as saved.
func (b *books) view(view View) (extra int64, by payoff.Strategy) {
	extra = b.saved.Extra
	if view.Extra != "" {
		if asked, err := money.ParseMinor(view.Extra, b.Rates.TwoDecimals.Decimals(b.base)); err == nil && asked >= 0 && asked <= mostExtra {
			extra = asked
		}
	}
	return extra, strategy(view.By, b.saved.Strategy)
}

func (b *books) canPay() bool {
	return b.canMove() && slices.ContainsFunc(b.InUse, func(a domain.Account) bool {
		return !a.IsLiability() && transfer.CanReceive(a)
	})
}

func (b *books) canMove() bool {
	if !b.canEdit {
		return false
	}
	count := 0
	for _, a := range b.InUse {
		if transfer.CanReceive(a) {
			count++
			if count >= 2 {
				return true
			}
		}
	}
	return false
}

func (b *books) pageWithBase(view View, base pageBaseCache) (Page, error) {
	out := Page{Today: b.Today, CanEdit: b.canEdit, CanPay: b.canPay(), CanMove: b.canMove(), Answer: base.answer, Concerns: base.concerns}
	b.alone = base.alone
	for _, late := range b.late {
		if slices.ContainsFunc(b.all, func(d kernelread.PlannedDebt) bool { return d.Account.ID == late.DebtID }) {
			out.Late = append(out.Late, late)
		}
	}
	extra, by := b.view(view)
	out.Trying = extra != b.saved.Extra || by != b.saved.Strategy
	now := base.saved
	var err error
	if out.Trying {
		if now, err = b.show(extra, by); err != nil {
			return Page{}, err
		}
	}
	if len(b.planned) > 0 {
		if !out.Trying && base.plan != nil {
			out.Plan, out.Trend = base.plan, base.trend
		} else {
			if out.Plan, err = b.plan(now); err != nil {
				return Page{}, err
			}
			if out.Trend, err = b.trend(now); err != nil {
				return Page{}, err
			}
		}
	}
	if out.Planned, err = b.group(b.ordered(by), now); err != nil {
		return Page{}, err
	}
	out.Outside, err = b.group(b.outside(), now)
	return out, err
}

// outside are the debts that are not in the plan, largest first and those without a known size last.
func (b *books) outside() []kernelread.PlannedDebt {
	type sized struct {
		kernelread.PlannedDebt
		size int64
	}
	var all []sized
	for _, d := range b.all {
		if d.Outside == kernelread.InPlan {
			continue
		}
		size := int64(-1)
		if converted, err := b.Rates.Convert(money.New(d.Terms.Owed, d.Account.Currency), b.base); err == nil && d.Known {
			size = converted.Amount
		}
		all = append(all, sized{d, size})
	}
	slices.SortStableFunc(all, func(x, y sized) int { return cmp.Compare(y.size, x.size) })
	out := make([]kernelread.PlannedDebt, len(all))
	for i, d := range all {
		out[i] = d.PlannedDebt
	}
	return out
}

func (b *books) group(debts []kernelread.PlannedDebt, now shown) (Group, error) {
	out := Group{}
	var err error
	if out.Total, err = b.total(debts); err != nil {
		return Group{}, err
	}
	for _, d := range debts {
		row, err := b.row(d, now)
		if err != nil {
			return Group{}, err
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// total is what is owed on debts, without those left out of the household's totals.
func (b *books) total(debts []kernelread.PlannedDebt) (kernel.Total, error) {
	out := kernel.Total{Amount: money.Zero(b.base)}
	for _, d := range debts {
		if d.Outside == kernelread.LeftOut || !d.Known {
			continue
		}
		if err := b.AddTo(&out, money.New(d.Terms.Owed, d.Account.Currency)); err != nil {
			return kernel.Total{}, err
		}
	}
	return out, nil
}

func (b *books) row(d kernelread.PlannedDebt, now shown) (Row, error) {
	out := Row{AccountID: d.Account.ID, Name: d.Account.Name, Reason: Reason(d.Outside), Late: kernelread.LateOn(b.late, d.Account.ID)}
	if d.Known {
		owed := money.New(d.Terms.Owed, d.Account.Currency)
		out.Owed = &owed
	}
	if missing, err := b.Unbooked(d.Account); err != nil {
		return Row{}, err
	} else if missing > 0 {
		wrong := money.New(missing, d.Account.Currency)
		out.WrongBalance = &wrong
	}
	if apr, known := d.Account.RateAPROn(b.Today); known {
		rate, err := money.Percent(apr)
		if err != nil {
			return Row{}, err
		}
		out.Rate = &rate
	}
	if next, found := d.Account.NextRateAfter(b.Today); found {
		rate, err := money.Percent(next.APR)
		if err != nil {
			return Row{}, err
		}
		out.NextRate, out.RateFrom = &rate, next.From
	}
	if d.Outside == kernelread.NoExchange {
		out.Currency = d.Account.Currency
	}
	if d.Outside != kernelread.InPlan {
		return out, nil
	}
	out.Next, _ = b.next(d, now)
	if now.ends {
		out.Done = clockOf(d).at(len(now.rows[d.Account.ID]))
		out.More = b.more(d, now)
	}
	return out, nil
}

// adds is what the first payment adds to a debt, when it does not cover the taxes and insurance in it.
func adds(d kernelread.PlannedDebt) int64 { return d.Terms.Ahead - d.Ahead }

// opened splits the first month of a plan over the due dates that are open in it.
func opened(d kernelread.PlannedDebt, row payoff.DebtMonth) []repay.DuePart {
	return d.Terms.Opened(row.Paid-adds(d), row.Interest, row.Left)
}

// next is the next payment of a debt in the plan, and its month in the plan from 1 on. A month in which nothing is
// left to pay is passed over.
func (b *books) next(d kernelread.PlannedDebt, now shown) (Next, int) {
	out := Next{AccountID: d.Account.ID, Name: d.Account.Name, Amount: money.Zero(d.Account.Currency), Includes: money.Zero(d.Account.Currency)}
	for i, row := range now.rows[d.Account.ID] {
		includes := kernelread.Includes(d.Account)
		if i == 0 {
			includes = d.Terms.Includes - adds(d)
		}
		if row.Paid > 0 || includes > 0 {
			out.Amount.Amount, out.Includes.Amount = row.Paid, includes
			if d.Account.DueDayOfMonth > 0 {
				out.Day = clockOf(d).at(i + 1)
			}
			if i == 0 {
				first, whole := opened(d, row)[0], d.Terms.Includes
				if len(d.Terms.Lines) > 0 {
					out.Day, whole = first.Day, d.Terms.Lines[0].Includes
				}
				out.Amount.Amount, out.Includes.Amount = max(0, first.Paid), whole-max(0, -first.Paid) // what the payment is enough for
			}
			if d.Account.Type.IsRevolving() && row.Paid <= row.Least { // the interest that is still to come is no part of what is due now
				out.Amount.Amount = min(out.Amount.Amount, d.Terms.Owed)
			}
			return out, i + 1
		}
	}
	return out, 0
}

func (b *books) answer(saved shown) (Answer, error) {
	out := Answer{Count: len(b.planned)}
	for _, d := range b.all {
		out.Others = out.Others || d.Outside != kernelread.InPlan
	}
	least, err := b.minimums()
	if err != nil {
		return Answer{}, err
	}
	monthly, err := money.Add(least, b.saved.Extra)
	if err != nil {
		return Answer{}, err
	}
	damaged := slices.IndexFunc(b.all, func(d kernelread.PlannedDebt) bool { return d.Outside == kernelread.Damaged })
	switch {
	case damaged >= 0:
		out.Case, out.Debt = Unknown, b.all[damaged].Account.Name
	case len(b.all) == 0:
		out.Case = Nothing
	case len(b.planned) == 0:
		return b.unplanned(out)
	case !saved.ends:
		out.Case, out.Monthly = Never, b.amount(monthly)
		if len(b.planned) == 1 {
			out.Debt = b.planned[0].Account.Name
		}
		needed, err := b.needed(b.saved.Extra, b.saved.Strategy)
		if err != nil {
			return Answer{}, err
		}
		out.Needed = b.amount(needed)
	default:
		out.Monthly, out.Done = b.amount(monthly), saved.Last
		out.MinimumsOnly = End{Ends: b.alone.ends, Done: b.alone.Last}
		if out.Case, out.Next, err = b.first(saved); err != nil {
			return Answer{}, err
		}
	}
	return out, nil
}

// unplanned is the answer when no debt can be planned.
func (b *books) unplanned(out Answer) (Answer, error) {
	var waiting []kernelread.PlannedDebt
	for _, d := range b.all {
		switch d.Outside {
		case kernelread.NoRate, kernelread.NoLeast, kernelread.NoRateNorLeast, kernelread.NoExchange:
			waiting = append(waiting, d)
		}
	}
	switch {
	case len(waiting) == 0:
		out.Case = NonePlanned
		var err error
		out.Owed, err = b.total(b.all)
		return out, err
	case len(waiting) == 1 && waiting[0].Outside == kernelread.NoRate:
		out.Case, out.Debt = NeedsRate, waiting[0].Account.Name
	case len(waiting) == 1 && waiting[0].Outside == kernelread.NoLeast:
		out.Case, out.Debt = NeedsMinimum, waiting[0].Account.Name
	default:
		out.Case = NeedsDetails
	}
	return out, nil
}

// first is the payment to name: the one that goes beyond the minimum of a debt, in the first month that
// has one still to make. With a single debt it is its next payment.
func (b *books) first(saved shown) (Case, Next, error) {
	if len(b.planned) == 1 {
		next, _ := b.next(b.planned[0], saved)
		return One, next, nil
	}
	for month := range 2 {
		for _, d := range b.ordered(b.saved.Strategy) {
			rows := saved.rows[d.Account.ID]
			if month >= len(rows) || rows[month].Paid == 0 {
				continue
			}
			paid, least := rows[month].Paid, rows[month].Least
			if month == 0 {
				var err error
				if paid, err = money.Add(paid, d.Ahead); err != nil {
					return "", Next{}, err
				}
				least = d.Terms.Payment
			}
			if paid <= least {
				continue
			}
			next, k := b.next(d, saved)
			if k != month+1 {
				continue // its minimum of the month before comes first
			}
			if rows[month].Left == 0 {
				return PayOff, next, nil
			}
			return Pay, next, nil
		}
	}
	return Minimums, Next{}, nil
}

// concerns are what is wrong with debts, worst first.
func (b *books) concerns(debts []kernelread.PlannedDebt) ([]Concern, error) {
	var grows, wrong, rate, minimum, exchange []Concern
	for _, d := range debts {
		c := Concern{AccountID: d.Account.ID, Debt: d.Account.Name}
		missing, err := b.Unbooked(d.Account)
		if err != nil {
			return nil, err
		}
		if missing > 0 {
			c := c
			c.Kind, c.Amount = WrongBalance, money.New(missing, d.Account.Currency)
			wrong = append(wrong, c)
		}
		switch d.Outside {
		case kernelread.InPlan:
			interest, err := repay.Interest(d.Terms.Owed, d.Terms.APR, 1)
			if err != nil {
				return nil, err
			}
			if d.Terms.Payment <= interest {
				c.Kind = Grows
				c.Minimum, c.Interest = money.New(d.Terms.Payment, d.Account.Currency), money.New(interest, d.Account.Currency)
				grows = append(grows, c)
			}
		case kernelread.NoRate, kernelread.NoRateNorLeast:
			c.Kind = NoRate
			rate = append(rate, c)
		case kernelread.NoLeast:
			c.Kind = NoMinimum
			minimum = append(minimum, c)
		case kernelread.NoExchange:
			c.Kind, c.Currency = NoExchange, d.Account.Currency
			exchange = append(exchange, c)
		}
	}
	return slices.Concat(grows, wrong, rate, minimum, exchange), nil
}

func (b *books) plan(now shown) (*Plan, error) {
	least, err := b.minimums()
	if err != nil {
		return nil, err
	}
	monthly, err := money.Add(least, now.extra)
	if err != nil {
		return nil, err
	}
	out := &Plan{Minimums: b.amount(least), Monthly: b.amount(monthly),
		Edit: PlanEdit{Extra: b.amount(now.extra), By: orderOf(now.by), Stamp: b.stamp}}
	if out.Interest, err = b.planInterest(now); err != nil {
		return nil, err
	}
	handed := now.ending
	if now.extra != 0 {
		if handed, err = b.runSummary(b.debts(), 0, now.by); err != nil {
			return nil, err
		}
	}
	for _, extra := range repay.Stops(least/2, b.Rates.TwoDecimals.Decimals(b.base), b.saved.Extra) {
		if err := b.yield(); err != nil {
			return nil, err
		}
		if extra <= now.extra {
			out.At = len(out.Stops)
		}
		after := now.ending
		if extra != now.extra {
			if after, err = b.run(extra, now.by); err != nil {
				return nil, err
			}
		}
		stop, err := b.stop(extra, now.by, after, handed)
		if err != nil {
			return nil, err
		}
		out.Stops = append(out.Stops, stop)
	}
	if out.Chosen, err = b.stop(now.extra, now.by, now.ending, handed); err != nil {
		return nil, err
	}
	if len(b.planned) < 2 {
		return out, nil
	}
	for _, by := range []payoff.Strategy{payoff.Avalanche, payoff.Snowball} {
		result := now.ending
		if by != now.by {
			if result, err = b.runSummary(b.sameMoney(now.by), now.extra, by); err != nil {
				return nil, err
			}
		}
		out.Orders = append(out.Orders, OrderResult{By: orderOf(by), Ends: result.ends, Done: result.Last,
			Interest: b.amount(result.Interest), Chosen: by == now.by})
	}
	return out, nil
}

// planInterest sums how much of each planned debt's first open payment is interest, matching
// Detail.NextInterest (and using one month's interest for paid-ahead debts).
func (b *books) planInterest(now shown) (money.Money, error) {
	interest := int64(0)
	for _, d := range b.planned {
		own := now.rows[d.Account.ID]
		if len(own) == 0 {
			continue
		}
		first := opened(d, own[0])[0]
		paid := max(0, first.Paid)
		if d.Account.Type.IsRevolving() && own[0].Paid <= own[0].Least {
			paid = min(paid, d.Terms.Owed)
		}
		part := first.Interest
		overdue := len(d.Terms.Lines) > 0 && d.Terms.Lines[0].Day.Before(b.Today)
		if d.Terms.MoreMonths > 0 && !overdue {
			one, err := repay.Interest(d.Terms.Owed, d.Terms.APR, 1)
			if err != nil {
				return money.Money{}, err
			}
			part = one
		}
		converted, err := b.Rates.Convert(money.New(max(0, min(part, paid)), d.Account.Currency), b.base)
		if err != nil {
			return money.Money{}, err
		}
		if interest, err = money.Add(interest, converted.Amount); err != nil {
			return money.Money{}, err
		}
	}
	return b.amount(interest), nil
}

// stop is what an extra does. handed is the same plan without it.
func (b *books) stop(extra int64, by payoff.Strategy, after, handed ending) (Stop, error) {
	out := Stop{Extra: b.amount(extra), Done: after.Last, Saves: money.Zero(b.base), Less: money.Zero(b.base)}
	effect, sooner, saves, err := repay.Compare(b.alone.Outcome, after.Outcome)
	if err != nil {
		return Stop{}, err
	}
	switch effect {
	case repay.Sooner:
		out.Effect, out.By, out.Saves.Amount = Sooner, Span(sooner), max(0, saves)
	case repay.Cheaper:
		out.Effect, out.Saves.Amount = Cheaper, saves
	case repay.EndsNow:
		out.Effect = Ends
	case repay.Still:
		out.Effect = Still
	default:
		out.Effect = Same
	}
	effect, sooner, saves, err = repay.Compare(handed.Outcome, after.Outcome)
	if err != nil {
		return Stop{}, err
	}
	switch effect {
	case repay.Sooner, repay.Cheaper:
		out.Sooner, out.Less.Amount = Span(sooner), max(0, saves)
	case repay.EndsNow:
		out.Rescues = true
	}
	out.Road, err = b.road(extra, by, after)
	return out, err
}

func (b *books) trend(now shown) (Trend, error) {
	accounts := make([]domain.Account, len(b.planned))
	for i, d := range b.planned {
		accounts[i] = d.Account
	}
	owed, err := b.Past(accounts, pastMonths)
	if err != nil {
		return Trend{}, err
	}
	past := make([]DayAmount, len(owed))
	for i, d := range owed {
		past[i] = DayAmount{Day: d.Day, Amount: d.Owed}
	}
	out := Trend{Past: past, Way: Equal, Amount: money.Zero(b.base)}
	if out.Ahead, err = b.ahead(now.ending); err != nil {
		return Trend{}, err
	}
	if out.Minimum, err = b.ahead(b.alone); err != nil {
		return Trend{}, err
	}
	if len(past) < 2 {
		return out, nil
	}
	out.Since = past[0].Day
	if out.Amount, err = past[len(past)-1].Amount.Sub(past[0].Amount); err != nil {
		return Trend{}, err
	}
	switch {
	case out.Amount.IsNegative():
		neg, err := out.Amount.NegChecked()
		if err != nil {
			return Trend{}, err
		}
		out.Way, out.Amount = Less, neg
	case out.Amount.IsPositive():
		out.Way = More
	}
	return out, nil
}

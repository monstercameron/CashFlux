// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

const (
	// longestList is how many budgets or goals an answer names.
	longestList = 3
)

// answer is what the device says to a question, and the figures it is made from.
type answer struct {
	says    []Fact
	figures []Figure
	// needs is what the service would have to see when the device cannot say it.
	needs Share
}

func cannot(needs Share) answer {
	return answer{says: []Fact{{Kind: CannotSay}}, needs: needs}
}

// say adds a sentence about a total. What the total leaves out is said too, and when it leaves out
// everything there is no figure to name.
func (a *answer) say(f Fact, total kernel.Total) {
	if total.Complete() {
		a.says = append(a.says, f)
		return
	}
	if total.Amount.IsZero() {
		a.says = append(a.says, Fact{Kind: SayUnknown, Name: f.Name, Currencies: total.Missing})
		return
	}
	a.says = append(a.says, f, Fact{Kind: SayMissing, Currencies: total.Missing})
}

func (a *answer) figure(kind FactKind, name string, total kernel.Total, owner Owner, id string, days lookback.Period) {
	a.figures = append(a.figures, Figure{Says: Fact{Kind: kind, Name: name}, Total: total, Owner: owner, ID: id, From: days.From, To: days.To})
}

func (b *books) known() known {
	return known{today: b.Today, weekStart: b.weekStart, base: b.Rates.Base, units: b.Rates.TwoDecimals}
}

// heard is what other areas said about a question. What was not asked is nil.
type heard struct {
	afforded *Afforded
	health   *Health
}

// answer answers a question.
func (b *books) answer(q asks, from heard) (answer, error) {
	switch q.topic {
	case onLargest:
		return b.sayLargest(q)
	case onMost:
		return b.sayMost(q)
	case onLatest, onBought:
		return b.sayLatest(q, q.topic == onLatest)
	case onSpent:
		return b.sayWhatWasSpent(q)
	case onSpendable:
		return b.saySpendable(q)
	case onBills:
		return b.sayBills(q)
	case onBudgets:
		return b.sayBudgets(q)
	case onGoals:
		return b.sayGoals(q)
	case onAccounts:
		return b.sayAccounts(q)
	case onDebt:
		return b.sayDebt(q)
	case onAfford:
		if from.afforded != nil {
			return sayAfford(q, *from.afforded)
		}
	case onAffordAsk:
		return answer{says: []Fact{{Kind: SayAffordAsk, Amount: q.askPrice}}}, nil
	}
	if len(q.words) > 0 || q.timed {
		return cannot(Totals), nil
	}
	switch q.topic {
	case onHealth:
		return sayHealth(from.health), nil
	case onSubscriptions:
		return b.saySubscriptions()
	case onWorth:
		return b.sayWorth()
	case onTasks:
		return b.sayTasks()
	case onFindings:
		found, err := b.findings()
		out := answer{says: []Fact{{Kind: SayFindings, Count: count(found.list)}}}
		if len(found.unchecked) > 0 {
			out.says = append(out.says, Fact{Kind: SayUnchecked, Currencies: found.unchecked})
		}
		return out, err
	}
	return cannot(Totals), nil
}

// those returns the records whose name is said with these words. When some have exactly these words as
// their name, it is only them: "gas" is Gas and not Van Gas.
func those[T any](list []T, words []string, name func(T) string) []T {
	var exact, near []T
	for _, value := range list {
		own := split(name(value))
		switch {
		case len(own) == 0:
		case sameWords(whole(own), words):
			exact = append(exact, value)
		case sameWords(named(name(value)), words):
			near = append(near, value)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return near
}

// one returns the only record whose name is said with these words.
func one[T any](list []T, words []string, name func(T) string) (T, bool) {
	found := those(list, words, name)
	if len(found) != 1 {
		var none T
		return none, false
	}
	return found[0], true
}

func (b *books) sayWhatWasSpent(q asks) (answer, error) {
	var category domain.Category
	if len(q.words) > 0 {
		var ok bool
		if category, ok = one(b.categories, q.words, func(c domain.Category) string { return c.Name }); !ok {
			// It may be a shop, which is only known from single payments.
			return cannot(Detail), nil
		}
	}
	days := q.days
	if !q.timed {
		days = lookback.Month(b.Today)
	}
	if days.From.After(b.Today) {
		return cannot(Totals), nil
	}
	whole := days
	days = days.Until(b.Today)
	now, _, err := b.spentOn(category.ID, days)
	if err != nil {
		return answer{}, err
	}
	var out answer
	out.figure(FigureSpent, category.Name, now, OfTransactions, category.ID, days)
	switch {
	case now.Amount.IsZero() && now.Complete():
		out.says = []Fact{{Kind: SaySpentNothing, Name: category.Name, Day: days.From, Until: days.To}}
		return out, nil
	case now.Amount.IsNegative():
		// More came back than was spent, which is no amount that was spent.
		return cannot(Detail), nil
	}
	out.say(Fact{Kind: SaySpent, Name: category.Name, Amount: now.Amount, Day: days.From, Until: days.To}, now)
	earlier := before(days, whole)
	was, count, err := b.spentOn(category.ID, earlier)
	if err != nil || count == 0 || !b.recorded(earlier.From) || !was.Complete() || !now.Complete() {
		return out, err
	}
	way, by, err := compare(was.Amount, now.Amount)
	if err != nil {
		return out, err
	}
	kind := map[Comparison]FactKind{More: SayMore, Less: SayLess, Same: SaySame}[way]
	out.says = append(out.says, Fact{Kind: kind, Amount: by, Day: earlier.From, Until: earlier.To})
	out.figure(FigureSpent, category.Name, was, OfTransactions, category.ID, earlier)
	return out, nil
}

// before returns the days that others are compared with. A month and a year, also one that is not over
// yet, are compared with the same days of the one before, and any other days with as many before them.
func before(days, whole lookback.Period) lookback.Period {
	switch whole {
	case lookback.Month(whole.From):
		return days.MonthsBack(1, days == whole)
	case lookback.Year(whole.From.Year()):
		return days.MonthsBack(12, days == whole)
	}
	return days.DaysBefore()
}

// compare says how an amount relates to the one before, and by how much.
func compare(before, now money.Money) (Comparison, money.Money, error) {
	by, err := now.Sub(before)
	if err != nil {
		return NotCompared, by, err
	}
	switch {
	case by.IsZero():
		return Same, by, nil
	case by.IsPositive():
		return More, by, nil
	}
	by, err = by.NegChecked()
	return Less, by, err
}

func (b *books) saySpendable(q asks) (answer, error) {
	month := lookback.Month(b.Today)
	if q.timed && q.days != month && !(q.days.From.Equal(b.Today) && q.days.To.Equal(b.Today)) {
		return cannot(Totals), nil
	}
	if len(q.words) > 0 {
		limits := slices.DeleteFunc(slices.Clone(b.budgets), func(budget domain.Budget) bool { return budget.IsSaving() })
		wanted := func(budget domain.Budget) bool { return false }
		if budget, ok := one(limits, q.words, b.budgetName); ok {
			wanted = func(other domain.Budget) bool { return other.ID == budget.ID }
		}
		if category, ok := one(b.categories, q.words, func(c domain.Category) string { return c.Name }); ok {
			counting := budgeting.BudgetsOfSpending(category.ID, "", b.categories, limits)
			of := func(budget domain.Budget) bool {
				return slices.ContainsFunc(counting, func(other domain.Budget) bool { return other.ID == budget.ID })
			}
			if slices.ContainsFunc(limits, of) {
				wanted = of
			}
		}
		if !slices.ContainsFunc(limits, wanted) {
			return cannot(Totals), nil
		}
		now, err := b.budgetsNow()
		if err != nil {
			return answer{}, err
		}
		return b.sayBudgetOf(now, wanted)
	}
	spend, err := b.ToSpend(saving.View{})
	if err != nil {
		return answer{}, err
	}
	if len(spend.Accounts) == 0 && len(spend.OverdrawnAccounts) == 0 {
		return cannot(Totals), nil
	}
	var out answer
	fact := Fact{Kind: SaySpendable, Amount: spend.Left.Amount, Until: spend.Until}
	switch spend.Verdict {
	case safespend.Free, safespend.Spent, safespend.KeepShort:
	default:
		fact.Kind, fact.Amount = SayShort, spend.Lacking
	}
	out.say(fact, spend.Left)
	if spend.Verdict == safespend.KeepShort {
		out.says = append(out.says, Fact{Kind: SayKeepShort, Amount: spend.Lacking})
	}
	until := lookback.Period{From: b.Today, To: spend.Until}
	out.figure(FigureCash, "", spend.Cash, OfAccounts, "", lookback.Period{})
	out.figure(FigureOverdrawn, "", spend.Overdrawn, OfAccounts, "", lookback.Period{})
	out.figures[1].Says.Count = len(spend.OverdrawnAccounts)
	out.figure(FigureBills, "", spend.Bills, OfBills, "", until)
	out.figures[2].Says.Count = len(spend.Owed.Open)
	out.figure(FigureLate, "", spend.Late, OfBills, "", lookback.Period{})
	out.figures[3].Says.Count = len(spend.Owed.Late)
	out.figure(FigureAside, "", spend.Aside, OfGoals, "", lookback.Period{})
	out.figure(FigureGoals, "", spend.Goals, OfGoals, "", until)
	out.figure(FigurePlanned, "", spend.Planned, OfPlanning, "", lookback.Period{})
	out.figure(FigureKept, "", kernel.Total{Amount: spend.Keep}, OfPlanning, "", lookback.Period{})
	out.figures = slices.DeleteFunc(out.figures, func(f Figure) bool {
		return f.Says.Kind != FigureCash && f.Total.Amount.IsZero() && f.Total.Complete()
	})
	return out, nil
}

func (b *books) sayBills(q asks) (answer, error) {
	until := monthEnd(b.Today)
	if q.timed {
		if until = q.days.To; until.Before(b.Today) || q.days.From.After(b.Today) {
			return cannot(Detail), nil
		}
	}
	if len(q.words) > 0 {
		return cannot(Detail), nil
	}
	all, _, err := b.billsUntil(until)
	if err != nil {
		return answer{}, err
	}
	var late, open []dues.Due
	for _, d := range all {
		if d.State == dues.Overdue {
			late = append(late, d)
		} else {
			open = append(open, d)
		}
	}
	_, total, err := b.Sums(open)
	if err != nil {
		return answer{}, err
	}
	var out answer
	out.figure(FigureBills, "", total, OfBills, "", lookback.Period{From: b.Today, To: until})
	out.figures[0].Says.Count = len(open)
	if err := b.sayLate(&out, late); err != nil {
		return answer{}, err
	}
	if len(open) == 0 {
		out.says = append(out.says, Fact{Kind: SayNoBills, Until: until})
		return out, nil
	}
	out.say(Fact{Kind: SayBills, Count: len(open), Amount: total.Amount, Until: until}, total)
	first := open[0]
	amount, err := first.Amount.AbsChecked()
	out.says = append(out.says, Fact{Kind: SayBill, Name: first.Name, Amount: amount, Day: first.Day})
	return out, err
}

// sayLate says which bills are late, the oldest first, and nothing when none is. A single one is named
// with its own amount, which needs no exchange rate.
func (b *books) sayLate(out *answer, late []dues.Due) error {
	if len(late) == 0 {
		return nil
	}
	_, total, err := b.Sums(late)
	if err != nil {
		return err
	}
	out.figure(FigureLate, "", total, OfBills, "", lookback.Period{})
	out.figures[len(out.figures)-1].Says.Count = len(late)
	fact := Fact{Kind: SayLate, Name: late[0].Name, Count: len(late), Amount: total.Amount, Day: late[0].Day}
	switch {
	case len(late) == 1:
		fact.Amount, err = late[0].Amount.AbsChecked()
		out.says = append(out.says, fact)
	case total.Amount.IsZero() && !total.Complete():
		out.says = append(out.says, Fact{Kind: SayUnknown, Currencies: total.Missing})
	default:
		out.say(fact, total)
	}
	return err
}

func (b *books) sayGoals(q asks) (answer, error) {
	if q.timed {
		return cannot(Totals), nil
	}
	months, err := b.goalMonths()
	if err != nil {
		return answer{}, err
	}
	var out answer
	any, wanted := false, b.Goals
	if len(q.words) > 0 {
		wanted = those(b.Goals, q.words, func(g goalplan.Goal) string { return g.Name })
	}
	for _, goal := range b.Goals {
		any = any || !goal.Archived
		if goal.Archived || len(out.figures) == longestList || !slices.ContainsFunc(wanted, func(w goalplan.Goal) bool { return w.ID == goal.ID }) {
			continue
		}
		if !goal.Known() {
			out.says = append(out.says, Fact{Kind: SayUnknown, Name: goal.Name, Currencies: goal.Missing})
			continue
		}
		fact := Fact{Kind: SayGoal, Name: goal.Name, Amount: goal.Have, Than: goal.TargetAmount}
		if !goal.TargetAmount.IsPositive() {
			fact = Fact{Kind: SayGoalOpen, Name: goal.Name, Amount: goal.Have}
		}
		out.says = append(out.says, fact)
		if month, ok := months[goal.ID]; ok {
			out.says = append(out.says, Fact{Kind: SayGoalBy, Name: goal.Name, Day: month})
		}
		out.figure(FigureGoal, goal.Name, kernel.Total{Amount: goal.Have}, OfGoals, goal.ID, lookback.Period{})
	}
	if !any {
		return answer{says: []Fact{{Kind: SayNoGoals}}}, nil
	}
	if len(out.says) == 0 {
		return cannot(Totals), nil
	}
	return out, nil
}

func (b *books) sayAccounts(q asks) (answer, error) {
	if q.timed && !(q.days.From.Equal(b.Today) && q.days.To.Equal(b.Today)) {
		return cannot(Detail), nil
	}
	if len(q.words) == 0 {
		spend, err := b.ToSpend(saving.View{})
		if err != nil || len(spend.Accounts) == 0 && len(spend.OverdrawnAccounts) == 0 {
			return cannot(Totals), err
		}
		var out answer
		out.say(Fact{Kind: SayCash, Amount: spend.Cash.Amount}, spend.Cash)
		out.figure(FigureCash, "", spend.Cash, OfAccounts, "", lookback.Period{})
		if n := len(spend.OverdrawnAccounts); n > 0 {
			out.figure(FigureOverdrawn, "", spend.Overdrawn, OfAccounts, "", lookback.Period{})
			out.figures[1].Says.Count = n
		}
		return out, nil
	}
	open := slices.DeleteFunc(slices.Clone(b.Accounts), func(a domain.Account) bool { return a.Archived })
	account, ok := one(open, q.words, func(a domain.Account) string { return a.Name })
	if !ok {
		return cannot(Detail), nil
	}
	balance, err := b.stated(account)
	if err != nil {
		return answer{}, err
	}
	fact := Fact{Kind: SayAccount, Name: account.Name, Amount: balance}
	if balance.IsNegative() {
		fact.Kind = SayDebt
		if fact.Amount, err = balance.NegChecked(); err != nil {
			return answer{}, err
		}
	}
	out := answer{says: []Fact{fact}}
	out.figure(FigureAccount, account.Name, kernel.Total{Amount: balance}, OfAccounts, account.ID, lookback.Period{})
	return out, nil
}

func (b *books) sayDebt(q asks) (answer, error) {
	if len(q.words) > 0 {
		return b.sayAccounts(q)
	}
	if q.timed && !(q.days.From.Equal(b.Today) && q.days.To.Equal(b.Today)) {
		return cannot(Detail), nil
	}
	total, parts, err := b.sheet()
	if err != nil {
		return answer{}, err
	}
	owed := kernel.Total{Amount: parts.Than, Missing: total.Missing}
	var out answer
	out.say(Fact{Kind: SayDebt, Amount: owed.Amount}, owed)
	out.figure(FigureDebt, "", owed, OfWorth, "", lookback.Period{To: b.Today})
	return out, nil
}

func sayAfford(q asks, a Afforded) (answer, error) {
	day := q.month
	out := answer{}
	switch a.State {
	case AffordFits:
		out.says = []Fact{{Kind: SayAfford, Amount: q.price, Than: a.Left, Day: day, Until: a.Until}}
	case AffordLater, AffordNot:
		out.says = []Fact{{Kind: SayNotAfford, Amount: q.price, Than: a.Short, Day: day, Until: a.Until}}
		if a.Sooner != nil {
			out.says = append(out.says, Fact{Kind: SayAffordSooner, Amount: q.price, Than: a.Sooner.Left, Day: a.Sooner.Month, Until: a.Until})
		}
		if !a.By.IsZero() {
			out.says = append(out.says, Fact{Kind: SayAffordBy, Amount: q.price, Day: a.By})
		}
		if !a.Ready.IsZero() {
			out.says = append(out.says, Fact{Kind: SayNoPace, Day: a.Ready})
		}
	case AffordUnclear:
		out.says = []Fact{{Kind: SayNoPace, Day: a.Ready}}
	case AffordTooFar:
		return cannot(Totals), nil
	default:
		return cannot(Nothing), nil
	}
	if len(a.Missing) > 0 {
		out.says = append(out.says, Fact{Kind: SayMissing, Currencies: a.Missing})
	}
	total := kernel.Total{Amount: a.Left, Missing: a.Missing}
	if out.says[0].Kind == SayNotAfford {
		short, err := a.Short.NegChecked()
		if err != nil {
			return answer{}, err
		}
		total.Amount = short
	}
	if out.says[0].Kind != SayNoPace {
		out.figure(FigureAfter, "", total, OfPlanning, "", lookback.Period{To: a.Until})
		out.figures[0].Says.Amount = q.price
	}
	return out, nil
}

// subscriptions lists the payments that are for a subscription, as Bills does.
func (b *books) subscriptions() ([]domain.Recurring, error) {
	return b.Book.Subscriptions(b.names)
}

func (b *books) saySubscriptions() (answer, error) {
	list, err := b.subscriptions()
	if err != nil {
		return answer{}, err
	}
	reg, err := b.SubscriptionTotal(list)
	if err != nil {
		return answer{}, err
	}
	total := reg.Month
	var out answer
	out.say(Fact{Kind: SaySubscriptions, Count: len(list), Amount: total.Amount}, total)
	out.figure(FigureSubscriptions, "", total, OfBills, "", lookback.Period{})
	out.figures[0].Says.Count = len(list)
	return out, nil
}

func (b *books) sayWorth() (answer, error) {
	total, parts, err := b.sheet()
	if err != nil {
		return answer{}, err
	}
	fact := Fact{Kind: SayWorth, Amount: total.Amount}
	if total.Amount.IsNegative() {
		fact.Kind = SayOwed
		if fact.Amount, err = total.Amount.NegChecked(); err != nil {
			return answer{}, err
		}
	}
	var out answer
	out.say(fact, total)
	if out.says[0].Kind == fact.Kind {
		out.says = slices.Insert(out.says, 1, parts)
	}
	out.figure(FigureWorth, "", total, OfWorth, "", lookback.Period{To: b.Today})
	return out, nil
}

func (b *books) sayTasks() (answer, error) {
	tasks, err := kernel.List(b.r, kernel.Tasks)
	open := 0
	for _, task := range tasks {
		if task.Status != domain.StatusDone {
			open++
		}
	}
	return answer{says: []Fact{{Kind: SayTasks, Count: open}}}, err
}

// starters are three questions that can be answered here from what the household has.
func (b *books) starters() ([]Fact, error) {
	var out []Fact
	if len(b.CashAccounts()) > 0 {
		out = append(out, Fact{Kind: StartSpendable})
	}
	hasBills, err := b.hasBillsUntil(monthEnd(b.Today))
	if err != nil {
		return nil, err
	}
	if hasBills {
		out = append(out, Fact{Kind: StartBills})
	}
	last := lookback.Month(dateutil.AddMonths(dateutil.MonthStart(b.Today), -1))
	rows, err := b.byRoot(last)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if name := b.names[row.Key]; name != "" && row.Amount.IsPositive() && row.NoRate == "" {
			if _, single := one(b.categories, named(name), func(c domain.Category) string { return c.Name }); single {
				out = append(out, Fact{Kind: StartCategory, Name: name, Day: last.From, Until: last.To})
				break
			}
		}
	}
	if len(out) >= 3 {
		return out[:3], nil
	}
	list, err := b.subscriptions()
	if err != nil {
		return nil, err
	}
	if len(list) > 0 {
		out = append(out, Fact{Kind: StartSubscriptions})
	}
	return out[:min(len(out), 3)], nil
}

func matches(text, words string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(words)))
}

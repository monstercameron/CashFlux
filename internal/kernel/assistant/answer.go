// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

const (
	keyConfirmed = "cashflux:subs:confirmed"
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
	return known{today: b.Today, weekStart: b.weekStart, base: b.Rates.Base}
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
	case onAfford:
		if from.afforded != nil {
			return sayAfford(q, *from.afforded), nil
		}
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
		return answer{says: []Fact{{Kind: SayFindings, Count: count(found.list)}}}, err
	}
	return cannot(Totals), nil
}

// one returns the only record whose name is said with these words.
func one[T any](list []T, words []string, name func(T) string) (T, bool) {
	var found T
	count := 0
	for _, value := range list {
		if own := named(name(value)); len(own) > 0 && sameWords(own, words) {
			found = value
			count++
		}
	}
	return found, count == 1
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
	if err != nil || count == 0 || !was.Complete() || !now.Complete() {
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
		category, ok := one(b.categories, q.words, func(c domain.Category) string { return c.Name })
		if !ok {
			return cannot(Totals), nil
		}
		return b.sayBudgetOf(func(budget domain.Budget) bool { return budget.CategoryID == category.ID })
	}
	spend, err := b.ToSpend(saving.View{})
	if err != nil {
		return answer{}, err
	}
	if len(spend.Accounts) == 0 {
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
	out.figure(FigureBills, "", spend.Bills, OfBills, "", until)
	out.figures[1].Says.Count = len(spend.Owed.Open)
	out.figure(FigureLate, "", spend.Late, OfBills, "", lookback.Period{})
	out.figures[2].Says.Count = len(spend.Owed.Late)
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
	open, total, err := b.billsUntil(until)
	if err != nil {
		return answer{}, err
	}
	var out answer
	out.figure(FigureBills, "", total, OfBills, "", lookback.Period{From: b.Today, To: until})
	out.figures[0].Says.Count = len(open)
	if len(open) == 0 {
		out.says = []Fact{{Kind: SayNoBills, Until: until}}
		return out, nil
	}
	out.say(Fact{Kind: SayBills, Count: len(open), Amount: total.Amount, Until: until}, total)
	first := open[0]
	amount, err := first.Amount.AbsChecked()
	out.says = append(out.says, Fact{Kind: SayBill, Name: first.Name, Amount: amount, Day: first.Day})
	return out, err
}

func (b *books) sayBudgets(q asks) (answer, error) {
	if q.timed && q.days != lookback.Month(b.Today) {
		return cannot(Totals), nil
	}
	if len(q.words) > 0 {
		budget, ok := one(b.budgets, q.words, b.budgetName)
		if !ok {
			return cannot(Totals), nil
		}
		return b.sayBudgetOf(func(other domain.Budget) bool { return other.ID == budget.ID })
	}
	return b.sayBudgetOf(func(domain.Budget) bool { return true })
}

// sayBudgetOf says how the budgets that are wanted stand, the worst first.
func (b *books) sayBudgetOf(wanted func(domain.Budget) bool) (answer, error) {
	statuses, err := b.budgetStatuses()
	if err != nil {
		return answer{}, err
	}
	var out answer
	for _, status := range statuses {
		if !wanted(status.Budget) || len(out.figures) == longestList {
			continue
		}
		fact, total, err := budgetFact(status)
		if err != nil {
			return answer{}, err
		}
		out.says = append(out.says, fact)
		out.figure(FigureBudget, fact.Name, total, OfBudgets, status.Budget.ID, lookback.Period{From: status.Start, To: fact.Until})
	}
	for _, budget := range b.budgets {
		if code, unknown := b.noRate[budget.ID]; unknown && wanted(budget) && len(out.says) < longestList {
			out.says = append(out.says, Fact{Kind: SayUnknown, Name: b.budgetName(budget), Currencies: []string{code}})
		}
	}
	if len(out.says) == 0 {
		return cannot(Totals), nil
	}
	return out, nil
}

// budgetFact says what is left of a budget, or by how much it is over.
func budgetFact(status budgeting.Status) (Fact, kernel.Total, error) {
	left, err := status.Limit.Sub(status.Spent)
	if err != nil {
		return Fact{}, kernel.Total{}, err
	}
	fact := Fact{Kind: SayBudget, Name: status.Budget.Name, Amount: left, Until: dateutil.CalendarDayUTC(status.End.AddDate(0, 0, -1))}
	if left.IsNegative() {
		fact.Kind = SayBudgetOver
		fact.Amount, err = left.NegChecked()
	}
	return fact, kernel.Total{Amount: left}, err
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
	for _, goal := range b.Goals {
		if goal.Archived || len(out.figures) == longestList || len(q.words) > 0 && !sameWords(named(goal.Name), q.words) {
			continue
		}
		if !goal.Known() {
			out.says = append(out.says, Fact{Kind: SayUnknown, Name: goal.Name, Currencies: goal.Missing})
			continue
		}
		out.says = append(out.says, Fact{Kind: SayGoal, Name: goal.Name, Amount: goal.Have, Than: goal.TargetAmount})
		if month, ok := months[goal.ID]; ok {
			out.says = append(out.says, Fact{Kind: SayGoalBy, Name: goal.Name, Day: month})
		}
		out.figure(FigureGoal, goal.Name, kernel.Total{Amount: goal.Have}, OfGoals, goal.ID, lookback.Period{})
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
		if err != nil || len(spend.Accounts) == 0 {
			return cannot(Totals), err
		}
		var out answer
		out.say(Fact{Kind: SayCash, Amount: spend.Cash.Amount}, spend.Cash)
		out.figure(FigureCash, "", spend.Cash, OfAccounts, "", lookback.Period{})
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

func sayAfford(q asks, a Afforded) answer {
	day := q.month
	out := answer{}
	switch a.State {
	case AffordFits:
		out.says = []Fact{{Kind: SayAfford, Amount: q.price, Than: a.Left, Day: day, Until: a.Until}}
	case AffordLater, AffordNot:
		out.says = []Fact{{Kind: SayNotAfford, Amount: q.price, Than: a.Short, Day: day, Until: a.Until}}
		if !a.By.IsZero() {
			out.says = append(out.says, Fact{Kind: SayAffordBy, Amount: q.price, Day: a.By})
		}
		if !a.Ready.IsZero() {
			out.says = append(out.says, Fact{Kind: SayNoPace, Day: a.Ready})
		}
	case AffordUnclear:
		out.says = []Fact{{Kind: SayNoPace, Day: a.Ready}}
	case AffordTooFar:
		return cannot(Totals)
	default:
		return cannot(Nothing)
	}
	if len(a.Missing) > 0 {
		out.says = append(out.says, Fact{Kind: SayMissing, Currencies: a.Missing})
	}
	total := kernel.Total{Amount: a.Left, Missing: a.Missing}
	if out.says[0].Kind == SayNotAfford {
		if short, err := a.Short.NegChecked(); err == nil {
			total.Amount = short
		}
	}
	if out.says[0].Kind != SayNoPace {
		out.figure(FigureAfter, "", total, OfPlanning, "", lookback.Period{To: a.Until})
		out.figures[0].Says.Amount = q.price
	}
	return out
}

// subscriptions lists the payments that are for a subscription, as Bills does.
func (b *books) subscriptions() ([]domain.Recurring, error) {
	names, err := storedIn[[]string](b.r, kernel.Values, keyConfirmed)
	if err != nil {
		return nil, err
	}
	confirmed := map[string]bool{}
	for _, name := range names {
		confirmed[name] = true
	}
	debts := bills.LiabilityAnchors(b.Accounts, b.Items, b.Today, b.Today.AddDate(0, 0, dues.Longest))
	return slices.DeleteFunc(slices.Clone(b.Items), func(item domain.Recurring) bool {
		return !item.Active() || !item.Amount.IsNegative() || debts[item.ID] != "" || !subscriptions.IsSubscriptionCommitment(item.Label, b.names[item.CategoryID], confirmed)
	}), nil
}

func (b *books) saySubscriptions() (answer, error) {
	list, err := b.subscriptions()
	if err != nil {
		return answer{}, err
	}
	var each []dues.Due
	var out answer
	for _, item := range list {
		month, _, err := b.Worth(item.Amount, item.Cadence)
		if err != nil {
			return answer{}, err
		}
		each = append(each, dues.Due{Amount: item.Amount, Value: month})
	}
	_, total, err := b.Sums(each)
	if err != nil {
		return answer{}, err
	}
	out.say(Fact{Kind: SaySubscriptions, Count: len(list), Amount: total.Amount}, total)
	out.figure(FigureSubscriptions, "", total, OfBills, "", lookback.Period{})
	out.figures[0].Says.Count = len(list)
	return out, nil
}

func (b *books) sayWorth() (answer, error) {
	total, err := b.worth()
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
	open, _, err := b.billsUntil(monthEnd(b.Today))
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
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

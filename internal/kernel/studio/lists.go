// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tasksort"
)

// billDays is how many days ahead bills are listed.
const billDays = 30

// record is a record in a list or between steps.
type record struct {
	Row
	// name, category, account, kind and status are what steps can keep and add up by.
	category, account, kind, status string
	// size is what a transaction counts for without its sign and signed the same with it, both in the
	// main currency. For other records both are the value of Amount, which is below zero for a debt. They
	// are nil without an exchange rate for the currency lacks.
	size, signed *money.Money
	// height is signed without its sign, by which lists are sorted: that of what a transaction or its part
	// counts for, and that of a balance.
	height *money.Money
	limit  *money.Money
	lacks  string
	// value is what a group of records comes to, exactly.
	value *figures.Value
	// nothing marks a transaction that is left out of reports. It is listed and adds nothing up.
	nothing bool
	// parts are the lines of a transaction, each with its own category.
	parts []part
}

type part struct {
	category     string
	size, signed *money.Money
	// booked is what a line has in the transaction, with its sign and in its currency.
	booked money.Money
	// fits is true for a line that the limits of a list or step ask for.
	fits bool
}

// recordsOf returns the records a list or a step is about, in their standard order.
func (m *moment) recordsOf(of Listed, limits List, p lookback.Period) ([]record, []string, error) {
	if err := m.limitsExist(limits); err != nil {
		return nil, nil, err
	}
	who := m.whose(limits.MemberID)
	switch of {
	case Accounts:
		rows, err := m.accountRows(who)
		return rows, nil, err
	case Budgets:
		return m.budgetRows(who, limits)
	case Goals:
		return m.goalRows(who)
	case Bills:
		rows, err := m.billRows(who, limits)
		return rows, nil, err
	case Tasks:
		return m.taskRows(who), nil, nil
	case Categories:
		return m.categoryRows(limits, p)
	}
	rows, err := m.transactionRows(who, limits, p)
	return rows, nil, err
}

// limitsExist reports a goneError when a tile is limited to a record that was deleted. It then shows
// nothing instead of counting everything.
func (m *moment) limitsExist(l List) error {
	d := m.records.Data
	switch {
	case l.AccountID != "" && !slices.ContainsFunc(d.Accounts, func(a domain.Account) bool { return a.ID == l.AccountID }):
		return goneError{"account", l.AccountID}
	case l.CategoryID != "" && !m.hasCategory(l.CategoryID):
		return goneError{"category", l.CategoryID}
	case l.MemberID != "" && !slices.ContainsFunc(d.Members, func(one domain.Member) bool { return one.ID == l.MemberID }):
		return goneError{"member", l.MemberID}
	}
	return nil
}

func (m *moment) hasCategory(id string) bool {
	return slices.ContainsFunc(m.records.Data.Categories, func(c domain.Category) bool { return c.ID == id })
}

// below returns a category with those below it, and nil for none.
func (m *moment) below(categoryID string) map[string]bool {
	if categoryID == "" {
		return nil
	}
	out := categorytree.Descendants(m.records.Data.Categories, categoryID)
	out[categoryID] = true
	return out
}

// inMain returns an amount in the main currency, or nil without an exchange rate. Nothing needs none.
func (m *moment) inMain(amount money.Money) (*money.Money, error) {
	if amount.IsZero() {
		none := money.Zero(m.rates.Base)
		return &none, nil
	}
	if !m.rates.Has(amount.Currency) {
		return nil, nil
	}
	out, err := m.rates.Convert(amount, m.rates.Base)
	return &out, err
}

// valued fills in the value of a record in the main currency. size and signed both keep the signed
// amount so sums add up signed values, while height keeps its magnitude for largest-first ordering.
func (m *moment) valued(row *record) error {
	if row.Amount == nil {
		return nil
	}
	signed, err := m.inMain(*row.Amount)
	if err != nil {
		return err
	}
	if signed == nil {
		row.lacks = row.Amount.Currency
		return nil
	}
	height, err := signed.AbsChecked()
	row.signed, row.size, row.height = signed, signed, &height
	if err != nil || row.Of == nil {
		return err
	}
	row.limit, err = m.inMain(*row.Of)
	return err
}

// holds reports whether a transaction is on this side.
func (s Side) holds(_ domain.Transaction, kind counted.Kind) bool {
	switch s {
	case Spent:
		return kind == counted.Spent
	case Earned:
		return kind == counted.Income
	}
	return true
}

// counting is a transaction with what it counts for.
type counting struct {
	of    *domain.Transaction
	entry counted.Entry
}

// counted returns the transactions of a period that somebody wants, up to today, each with what it
// counts for. They are not in order.
func (m *moment) counted(p lookback.Period, wanted func(*domain.Transaction) bool) ([]counting, error) {
	var out []counting
	all, err := m.lines(lookback.Asked{})
	if err == nil {
		err = all.All(p, func(t *domain.Transaction, entry counted.Entry) error {
			if wanted(t) {
				out = append(out, counting{t, entry})
			}
			return nil
		})
		return out, err
	}
	// Some amount is too large to work with. It may not be one of those that are wanted.
	d := m.records.Data
	counter, window := counted.NewAsOf(d.Transactions, m.records.Links, m.rates, m.today), p.Until(m.today)
	for i := range d.Transactions {
		t := &d.Transactions[i]
		if !window.Has(t.Date) || !wanted(t) {
			continue
		}
		entry, err := counter.Count(*t)
		if err != nil {
			return nil, err
		}
		out = append(out, counting{t, entry})
	}
	return out, nil
}

func (m *moment) transactionRows(who whose, limits List, p lookback.Period) ([]record, error) {
	accounts, fits := m.accounts(), m.fits(who, limits)
	matched, err := m.counted(p, func(t *domain.Transaction) bool {
		return (limits.AccountID == "" || t.AccountID == limits.AccountID) && (limits.Tag == "" || hasTag(*t, limits.Tag))
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(matched, func(x, y counting) int {
		return cmp.Or(y.of.Date.Compare(x.of.Date), cmp.Compare(x.of.ID, y.of.ID))
	})
	var rows []record
	for _, one := range matched {
		t, entry := *one.of, one.entry
		if !limits.Only.holds(t, entry.Kind) {
			continue
		}
		mine := slices.DeleteFunc(slices.Clone(entry.Lines), func(line counted.Line) bool { return !fits(t, line) })
		if len(mine) == 0 && (len(entry.Lines) > 0 || !fits(t, counted.Line{})) {
			continue
		}
		amount := t.Amount
		row := record{
			Row:      Row{ID: t.ID, Title: cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc)), Day: dateutil.CalendarDayUTC(t.Date), Amount: &amount},
			account:  accounts[t.AccountID].Name,
			category: m.categoryName(largestLine(mine)),
			kind:     map[counted.Kind]string{counted.Spent: "spending", counted.Income: "income", counted.Moved: "transfer"}[entry.Kind],
		}
		row.About = row.category
		if err := m.counts(&row, entry, func(line counted.Line) bool { return fits(t, line) }); err != nil {
			return nil, err
		}
		if len(mine) < len(entry.Lines) {
			if row, _, err = row.only(func(p part) bool { return p.fits }); err != nil {
				return nil, err
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// fits returns which lines of transactions the limits of a list ask for: those in a category or below
// it, and those of a member under the shared payment-ownership rule.
func (m *moment) fits(who whose, limits List) func(domain.Transaction, counted.Line) bool {
	accounts, categories := m.accounts(), m.below(limits.CategoryID)
	return func(t domain.Transaction, line counted.Line) bool {
		if categories != nil && !categories[line.CategoryID] {
			return false
		}
		if who.memberID == "" {
			return true
		}
		return t.LineBelongsTo(line.Split, accounts[t.AccountID], who.memberID)
	}
}

// counts fills in what a transaction counts for, as a whole and by its lines.
func (m *moment) counts(row *record, entry counted.Entry, fits func(counted.Line) bool) error {
	row.nothing = entry.Kind == counted.Nothing
	if entry.NoRate {
		row.lacks = entry.Own.Currency
		for _, line := range entry.Lines {
			row.parts = append(row.parts, part{category: m.categoryName(line.CategoryID), booked: booked(*row.Amount, line), fits: fits(line)})
		}
		return nil
	}
	var size money.Money
	var err error
	if entry.Kind == counted.Spent {
		size, err = entry.Value.NegChecked()
	} else {
		size, err = entry.Value.AbsChecked()
	}
	if err != nil {
		return err
	}
	signed := entry.Value
	height, err := signed.AbsChecked()
	if err != nil {
		return err
	}
	row.size, row.signed, row.height = &size, &signed, &height
	for _, line := range entry.Lines {
		lineSize := line.Value
		if entry.Kind == counted.Spent || signed.IsNegative() {
			if lineSize, err = lineSize.NegChecked(); err != nil {
				return err
			}
		}
		row.parts = append(row.parts, part{category: m.categoryName(line.CategoryID), size: &lineSize, signed: &line.Value, booked: booked(*row.Amount, line), fits: fits(line)})
	}
	return nil
}

// booked is what a line of a transaction over amount says in the books, before anything came back.
func booked(amount money.Money, line counted.Line) money.Money {
	if line.Split.Amount.Currency == "" && line.Split.Amount.IsZero() {
		return amount
	}
	return money.New(line.Split.Amount.Amount, amount.Currency)
}

// largestLine is the category that most of some lines belongs to.
func largestLine(lines []counted.Line) string {
	id, most := "", int64(-1)
	for _, line := range lines {
		abs, err := line.Own.AbsChecked()
		if err != nil {
			continue
		}
		if size := abs.Amount; size > most {
			id, most = line.CategoryID, size
		}
	}
	return id
}

func hasTag(t domain.Transaction, tag string) bool {
	return slices.ContainsFunc(t.Tags, func(one string) bool { return strings.EqualFold(strings.TrimSpace(one), strings.TrimSpace(tag)) })
}

func (m *moment) accountRows(who whose) ([]record, error) {
	var rows []record
	for _, account := range m.records.Data.Accounts {
		if account.Archived || !who.account(account) {
			continue
		}
		balance, err := ledger.BalanceThrough(account, m.records.Data.Transactions, m.today)
		if err != nil {
			return nil, err
		}
		// A debt is stored negative or as the amount owed. An overpaid one is money owned.
		if account.InflowSign() < 0 {
			if balance, err = balance.NegChecked(); err != nil {
				return nil, err
			}
		}
		row := record{Row: Row{ID: account.ID, Title: account.Name, Amount: &balance}, account: account.Name, kind: string(account.Type)}
		if err := m.valued(&row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// budgetRows measures the budgets as the Budgets page does, the most used first.
func (m *moment) budgetRows(who whose, limits List) ([]record, []string, error) {
	input, err := kernelread.Budgets(m.r, m.now)
	if err != nil {
		return nil, nil, err
	}
	categories, end := m.below(limits.CategoryID), dateutil.AddMonths(dateutil.MonthStart(m.today), 1)
	var rows []record
	var missing []string
	add := func(budget domain.Budget, status budgeting.Status) error {
		spent, limit := status.Spent, status.Limit
		row := record{
			Row:  Row{ID: budget.ID, Title: cmp.Or(budget.Name, m.categoryName(budget.CategoryID)), Amount: &spent, Of: &limit, Used: status.Percent},
			kind: string(budgeting.RhythmOn(budget, m.today)), category: m.categoryName(budget.CategoryID),
		}
		err := m.valued(&row)
		rows = append(rows, row)
		return err
	}
	// The everyday amount is about no category more than about another, so a list of one leaves it out.
	if everyday, ok := input.EverydayBudget(); ok && categories == nil && who.owns(everyday.Budget.OwnerID) {
		missing = append(missing, everyday.NoRate...)
		if everyday.Valid {
			if err := add(everyday.Budget, everyday.Status); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, budget := range budgeting.OneByOne(m.records.Data.Budgets, input.HouseholdMethod) {
		if !who.owns(budget.OwnerID) || categories != nil && !slices.ContainsFunc(budget.TrackedCategoryIDs(), func(id string) bool { return categories[id] }) {
			continue
		}
		own := input
		var begun bool
		if own.Period, begun = input.Period.For(budget, end); !begun {
			continue // It begins after this month, so it has no limit yet.
		}
		budget = budgeting.WithDirectionOf(budget, own.Period.Anchor)
		view := budgeting.EvaluateViewBudget(budget, own)
		if view.Error != nil {
			lacks := own.Unrated(view)
			if len(lacks) == 0 {
				return nil, nil, view.Error
			}
			missing = append(missing, lacks...)
			continue
		}
		if err := add(budget, view.Status.Stands()); err != nil {
			return nil, nil, err
		}
	}
	slices.SortStableFunc(rows, func(a, b record) int { return b.Used - a.Used })
	return rows, union(missing), nil
}

// goalRows lists the goals with what there is of them, as the Goals page says it, and the currencies that
// keep that unknown.
func (m *moment) goalRows(who whose) ([]record, []string, error) {
	book, err := saving.Read(m.r, m.now)
	if err != nil {
		return nil, nil, err
	}
	statuses, err := book.GoalStatuses(m.records.Data.Tasks)
	if err != nil {
		return nil, nil, err
	}
	var rows []record
	var missing []string
	for _, goal := range statuses {
		if goal.Goal.Archived || !who.owns(goal.Goal.OwnerID) {
			continue
		}
		row := record{Row: Row{ID: goal.Goal.ID, Title: goal.Goal.Name, Used: goal.Percent}, kind: string(goal.Goal.EffectiveKind())}
		if !goal.Known() {
			missing = append(missing, goal.Missing...)
		} else if goal.Goal.IsFinancial() {
			row.Amount, row.Of = &goal.Have, &goal.Target
		}
		if err := m.valued(&row); err != nil {
			return nil, nil, err
		}
		rows = append(rows, row)
	}
	return rows, union(missing), nil
}

// billRows lists what is late and what falls due in the next days, soonest first.
func (m *moment) billRows(who whose, limits List) ([]record, error) {
	book, err := dues.Read(m.r, m.now)
	if err != nil {
		return nil, err
	}
	ahead, err := book.Ahead(m.today.AddDate(0, 0, billDays))
	if err != nil {
		return nil, err
	}
	var rows []record
	for _, due := range ahead {
		account, _ := book.Account(due.AccountID)
		owned, somebodys := book.Account(due.Whose())
		if due.BillID == "" || limits.AccountID != "" && due.AccountID != limits.AccountID || somebodys && !who.account(owned) || !somebodys && who.only {
			continue
		}
		asks, err := due.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		row := record{
			Row:     Row{ID: due.BillID, Title: due.Name, About: account.Name, Day: due.Day, Amount: &asks},
			account: account.Name, status: string(due.State), kind: "bill",
		}
		if err := m.valued(&row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b record) int { return a.Day.Compare(b.Day) })
	return rows, nil
}

// taskRows lists the open to-dos, soonest first and those without a day last.
func (m *moment) taskRows(who whose) []record {
	var rows []record
	for _, task := range tasksort.OrderBy(m.records.Data.Tasks, tasksort.ModeDue) {
		if task.Status == domain.StatusDone || !who.owns(task.MemberID) {
			continue
		}
		row := record{Row: Row{ID: task.ID, Title: task.Title}, status: string(task.Status), kind: string(task.Priority)}
		if !task.Due.IsZero() {
			row.Day = dateutil.CalendarDayUTC(task.Due)
		}
		rows = append(rows, row)
	}
	return rows
}

// categoryRows lists the categories money was spent on, the largest first. Main categories have what
// is below them in it, as in Reports. A category that a list is limited to is split into its own.
func (m *moment) categoryRows(limits List, p lookback.Period) ([]record, []string, error) {
	spent, missing, err := m.spending(limits, p)
	if err != nil {
		return nil, nil, err
	}
	rows := make([]record, 0, len(spent))
	for _, one := range spent {
		amount := one.Amount
		row := record{Row: Row{ID: one.Key, Title: m.categoryName(one.Key), Amount: &amount}, category: m.categoryName(one.Key), kind: "spending"}
		if err := m.valued(&row); err != nil {
			return nil, nil, err
		}
		rows = append(rows, row)
	}
	return rows, missing, nil
}

// spending returns what was spent by main category, the largest first.
func (m *moment) spending(limits List, p lookback.Period) ([]lookback.Row, []string, error) {
	asked := m.flowAsked()
	if limits.MemberID != "" {
		asked = lookback.Asked{Line: m.fits(m.whose(limits.MemberID), limits)}
	}
	book, err := m.lines(asked)
	if err != nil {
		return nil, nil, err
	}
	roots := categorytree.Roots(m.records.Data.Categories)
	all, err := book.Rows(p, lookback.Out, lookback.ByCategory(func(id string) string { return roots[id] }))
	if err != nil {
		return nil, nil, err
	}
	rows := slices.DeleteFunc(slices.Clone(all), func(row lookback.Row) bool { return row.NoRate != "" || row.Amount.IsZero() })
	return rows, lookback.Currencies(all), nil
}

// ordered puts records in another order than their standard one.
func ordered(rows []record, order Order) {
	switch order {
	case Largest:
		slices.SortStableFunc(rows, bySize)
	case ByName:
		slices.SortStableFunc(rows, func(a, b record) int { return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	case Oldest:
		slices.Reverse(rows)
	}
}

// bySize puts the largest first and those without an exchange rate or an amount last.
func bySize(a, b record) int {
	a.size, b.size = cmp.Or(a.height, a.size), cmp.Or(b.height, b.size)
	switch {
	case a.value != nil && b.value != nil:
		return b.value.Size().Compare(a.value.Size())
	case a.size == nil && b.size == nil:
		return 0
	case a.size == nil:
		return 1
	case b.size == nil:
		return -1
	}
	return cmp.Compare(b.size.Amount, a.size.Amount)
}

// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// days are the first and last day of a time; zero is open.
type days struct{ from, to time.Time }

func (d days) has(t time.Time) bool {
	if !d.from.IsZero() && d.from.Sub(t) > farAway || !d.to.IsZero() && t.Sub(d.to) > farAway {
		return false
	}
	day := dateutil.CalendarDayUTC(t)
	return (d.from.IsZero() || !day.Before(d.from)) && (d.to.IsZero() || !day.After(d.to))
}

// farAway is how far a moment has to be from the beginning of a day in UTC to be on another day on any
// clock: the day itself, and less than one for the clock. The calendar need not be asked then.
const farAway = 72 * time.Hour

// daysOf returns which days a time covers, seen from today.
func daysOf(at Time, today time.Time) days {
	month := func(t time.Time, before int) days {
		first := dateutil.MonthStart(t).AddDate(0, -before, 0)
		return days{first, dateutil.MonthStart(t).AddDate(0, 1, -1)}
	}
	switch at.Kind {
	case Month:
		if at.From.IsZero() {
			return month(dateutil.MonthStart(today).AddDate(0, -at.Months, 0), 0)
		}
		return month(at.From, 0)
	case Year:
		first := time.Date(day(at.From, today).Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
		return days{first, first.AddDate(1, 0, -1)}
	case Months:
		return month(today, max(at.Months, 1)-1)
	case AllDays:
		return days{}
	case Days:
		from, to := day(at.From, time.Time{}), day(at.To, time.Time{})
		if !from.IsZero() && !to.IsZero() && to.Before(from) {
			from, to = to, from // the same days, whichever was said first
		}
		return days{from, to}
	default:
		return month(today, 0)
	}
}

// day returns the calendar day of a time, or another one when there is none.
func day(t, otherwise time.Time) time.Time {
	if t.IsZero() {
		return otherwise
	}
	return dateutil.CalendarDayUTC(t)
}

// filter finds the transactions of a view.
type filter struct {
	b    *books
	view View
	days days
	// text is what is searched for, and amountSought the same as an amount.
	text         string
	amountSought soughtAmount
	textASCII    bool

	accounts          map[string]bool
	debts             map[string]bool // transactions linked to one of the accounts as payments
	categories        map[string]bool
	members           map[string]bool
	tags              map[string]bool
	event             map[string]bool
	bill              map[string]bool
	budget            *budgetScope
	banks             kernelread.BankBook
	uncompared        int
	uncomparedMissing []string
	showCorrections   bool
}

// hit is a transaction that matches. entry holds what counts of it, and part is set when that is not
// all of its lines.
type hit struct {
	domain.Transaction
	entry counted.Entry
	part  bool
}

func (b *books) filterOf(view View) (*filter, error) {
	text := strings.ToLower(strings.TrimSpace(view.Search))
	f := &filter{b: b, view: view, days: daysOf(view.Time, b.today),
		text: text, amountSought: sought(view.Search), textASCII: isASCII(text),
		accounts: set(view.AccountIDs), members: set(view.MemberIDs)}
	if len(view.CategoryIDs) > 0 {
		f.categories = categorytree.DescendantsOfAll(b.categories, view.CategoryIDs)
		for _, id := range view.CategoryIDs {
			f.categories[id] = true
		}
	}
	if len(view.Tags) > 0 {
		f.tags = make(map[string]bool, len(view.Tags))
		for _, tag := range view.Tags {
			f.tags[strings.ToLower(strings.TrimSpace(tag))] = true
		}
	}
	if len(view.AccountIDs) > 0 {
		payments, err := kernel.List(b.r, kernel.DebtPayments)
		if err != nil {
			return nil, err
		}
		f.debts = make(map[string]bool)
		for _, p := range payments {
			if f.accounts[p.DebtAccountID] {
				for _, id := range p.TransactionIDs {
					f.debts[id] = true
				}
			}
		}
	}
	if view.EventID != "" {
		f.event = make(map[string]bool)
		for _, link := range b.links {
			if link.Kind == domain.TxnLinkEventTxn && link.EventID == view.EventID {
				f.event[link.Primary()] = true
			}
		}
	}
	if view.BillID != "" {
		var err error
		if f.bill, err = b.billPayments(view.BillID); err != nil {
			return nil, err
		}
	}
	if view.BankID != "" {
		institutions, err := kernel.List(b.r, kernel.Institutions)
		if err != nil {
			return nil, err
		}
		f.banks = kernelread.NewBankBook(institutions)
	}
	if view.BudgetID != "" {
		var err error
		if f.budget, err = b.budgetScope(view.BudgetID, days{}); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func set(ids []string) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func newestFirst(x, y domain.Transaction) int {
	if c := dateutil.CalendarDayUTC(y.Date).Compare(dateutil.CalendarDayUTC(x.Date)); c != 0 {
		return c
	}
	return strings.Compare(x.ID, y.ID)
}

// arrives reports whether a side of a transfer is the one the money came to.
func (b *books) arrives(t domain.Transaction) bool {
	if b.account[t.AccountID].InflowSign() < 0 {
		return t.Amount.IsNegative()
	}
	return t.Amount.IsPositive()
}

// byLine reports whether the view asks for something that the lines of a split can differ in.
func (f *filter) byLine() bool {
	return f.categories != nil || f.view.Elsewhere != "" || f.view.Side != "" || f.members != nil || f.budget != nil
}

func (f *filter) line(t domain.Transaction, kind counted.Kind, l counted.Line) bool {
	if f.categories != nil && !f.categories[l.CategoryID] {
		if _, known := f.b.category[l.CategoryID]; known || !f.categories[None] {
			return false
		}
	}
	if f.view.Elsewhere != "" && !f.elsewhere(kind, l) {
		return false
	}
	if f.view.Side != "" && !f.side(kind, l) {
		return false
	}
	if f.members != nil && !f.forMember(t, l.Split) {
		return false
	}
	return f.budget == nil || f.budget.line(t, l)
}

func (f *filter) side(kind counted.Kind, l counted.Line) bool {
	if l.Own.IsZero() && l.Value.IsZero() {
		return false
	}
	switch f.view.Side {
	case SideSpending:
		return kind == counted.Spent
	case SideIncome:
		return kind == counted.Income
	default:
		return false
	}
}

func (f *filter) elsewhere(kind counted.Kind, l counted.Line) bool {
	if l.Own.IsZero() && l.Value.IsZero() {
		return false
	}
	c, ok := f.b.category[l.CategoryID]
	if !ok {
		return false
	}
	switch f.view.Elsewhere {
	case ElsewhereSpending:
		return kind == counted.Spent && c.Kind == domain.KindIncome
	case ElsewhereIncome:
		return kind == counted.Income && c.Kind != domain.KindIncome
	default:
		return false
	}
}

func (f *filter) forMember(t domain.Transaction, split domain.CategorySplit) bool {
	acct := f.b.account[t.AccountID]
	if f.members[None] && t.LineBelongsToHousehold(split, acct) {
		return true
	}
	return slices.ContainsFunc(f.view.MemberIDs, func(id string) bool { return id != None && t.LineBelongsTo(split, acct, id) })
}

// fits checks everything that is the same for all of a transaction, but for its amount.
func (f *filter) fits(t domain.Transaction) (bool, error) {
	v, account := f.view, f.b.account[t.AccountID]
	switch {
	case f.accounts != nil && !f.accounts[t.AccountID] && (!f.debts[t.ID] || t.IsTransfer()) && (t.BillAccountID == "" || t.IsTransfer() || !f.accounts[t.BillAccountID]),
		v.BankID != "" && bankChoice(f.banks, account).ID != v.BankID,
		v.Kind != "" && account.Type != v.Kind,
		v.ImportID != "" && t.SourceDocID != v.ImportID,
		v.Source != "" && t.Source != v.Source,
		v.Flow != "" && flowOf(t) != v.Flow,
		v.Flow == "" && !f.showCorrections && t.OnlyCorrects(),
		f.event != nil && !f.event[t.ID],
		f.bill != nil && !f.bill[t.ID],
		f.budget != nil && !f.budget.rows[t.ID],
		(f.categories != nil || f.view.Elsewhere != "" || f.view.Side != "") && (t.IsTransfer() || t.OnlyCorrects()),
		v.Shop != "" && (t.IsTransfer() || !strings.EqualFold(f.b.payee(t), strings.TrimSpace(v.Shop))):
		return false, nil
	}
	if f.tags != nil && !slices.ContainsFunc(t.Tags, func(tag string) bool {
		return !domain.IsSystemTag(tag) && f.tags[strings.ToLower(strings.TrimSpace(tag))]
	}) {
		return false, nil
	}
	ok, err := f.state(t)
	if err != nil || !ok {
		return false, err
	}
	return f.text == "" || f.says(t) || f.inNote(t), nil
}

func (f *filter) state(t domain.Transaction) (bool, error) {
	switch f.view.State {
	case Uncleared:
		return !t.Cleared, nil
	case Cleared:
		return t.Cleared, nil
	case LeftOut:
		return t.ExcludeFromReports && !t.IsBalanceCheckpoint(), nil
	case WithReceipt:
		return len(t.Attachments) > 0, nil
	case Unpaired:
		return f.b.unpaired(t)
	case Uneven:
		return uneven(t), nil
	case Sorted:
		return f.b.sorted(t), nil
	default:
		return true, nil
	}
}

// unpaired reports whether a transfer has no other side among all transactions of the household,
// whatever a page lists (#641). Sides that are not linked belong together when they are the only ones
// that fit within a few days.
func (b *books) unpaired(t domain.Transaction) (bool, error) {
	if !t.IsTransfer() {
		return false, nil
	}
	if _, ok, err := b.otherSideID(t.ID); err != nil || ok {
		return false, err
	}
	unlinked, err := b.unlinked()
	if err != nil {
		return false, err
	}
	return unlinked.Orphans[t.ID], nil
}

// says reports whether the search is in what a list shows of a transaction.
func (f *filter) says(t domain.Transaction) bool {
	if f.amountSought.is(t.Amount, f.b.rates.TwoDecimals) {
		return true
	}
	if f.holds(t.Payee) || f.holds(t.Desc) {
		return true
	}
	if payee := f.b.payee(t); payee != t.Payee && payee != t.Desc && f.holds(payee) {
		return true
	}
	if f.holds(f.b.account[t.AccountID].Name) {
		return true
	}
	for _, tag := range t.Tags {
		if !domain.IsSystemTag(tag) && f.holds(tag) {
			return true
		}
	}
	switch {
	case t.IsTransfer():
		if f.holds(f.b.account[t.TransferAccountID].Name) {
			return true
		}
	case t.HasSplits():
		for _, part := range t.Splits {
			if f.holds(f.b.category[part.CategoryID].Name) {
				return true
			}
		}
	default:
		if f.holds(f.b.category[t.CategoryID].Name) {
			return true
		}
	}
	for _, value := range t.Custom {
		if text, ok := value.(string); ok && f.holds(text) {
			return true
		}
	}
	return false
}

func (f *filter) inNote(t domain.Transaction) bool { return f.holds(t.Note) }

func (f *filter) holds(text string) bool {
	if f.text == "" {
		return true
	}
	if text == "" {
		return false
	}
	if isASCII(text) {
		if !f.textASCII {
			return false
		}
		return containsASCIIFold(text, f.text)
	}
	return strings.Contains(strings.ToLower(text), f.text)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// containsASCIIFold reports whether ASCII string haystack contains lowercase ASCII string needle
// case-insensitively without allocating.
func containsASCIIFold(haystack, needle string) bool {
	n := len(needle)
	if n == 0 {
		return true
	}
	if n > len(haystack) {
		return false
	}
	first := needle[0]
	limit := len(haystack) - n
	for i := 0; i <= limit; i++ {
		c := haystack[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			hc := haystack[i+j]
			if hc >= 'A' && hc <= 'Z' {
				hc += 'a' - 'A'
			}
			if hc != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// soughtAmount is an amount that somebody searches for, read as every amount field reads one: "$1,204.50"
// and "1204.5" are the same, and "12,50" is "12.50".
type soughtAmount struct {
	number string // empty when the text is no amount
	mark   string // the currency that was written with it
	sign   byte   // '+' for money in, '-' for money out, or 0
}

func sought(text string) (out soughtAmount) {
	text, err := money.PointDecimals(text, 2)
	if err != nil { // no amount, but words can still match
		return soughtAmount{}
	}
	number, mark := currency.SplitMark(text)
	if number != "" && (number[0] == '+' || number[0] == '-') {
		out.sign, number = number[0], number[1:]
	}
	plain, err := money.Ungroup(number)
	if err != nil || strings.Trim(plain, "0123456789.") != "" || strings.Trim(plain, ".") == "" || strings.Count(plain, ".") > 1 {
		return soughtAmount{}
	}
	out.number, out.mark = withoutZeros(plain), mark
	return out
}

func withoutZeros(number string) string {
	if strings.Contains(number, ".") {
		number = strings.TrimRight(strings.TrimRight(number, "0"), ".")
	}
	return number
}

// is reports whether an amount is the one that is sought.
func (s soughtAmount) is(amount money.Money, units currency.Units) bool {
	return s.number != "" && s.number == withoutZeros(units.Plain(amount.Abs())) && (s.mark == "" || currency.Fits(s.mark, amount.Currency)) &&
		(s.sign == 0 || (s.sign == '-') == amount.IsNegative())
}

// amount compares what is listed of a transaction with Min and Max. unrated is true when the entry
// lacks an exchange rate to the household's currency and therefore cannot be compared.
func (f *filter) amount(h hit) (ok, unrated bool, err error) {
	if f.view.Min == nil && f.view.Max == nil {
		return true, false, nil
	}
	size, converted, err := f.b.size(h)
	if err != nil {
		return false, false, err
	}
	if !converted {
		return false, true, nil
	}
	return (f.view.Min == nil || size >= f.view.Min.Amount) && (f.view.Max == nil || size <= f.view.Max.Amount), false, nil
}

// size returns the listed amount in the household's currency without its sign.
func (b *books) size(h hit) (int64, bool, error) {
	listed, err := listed(h)
	if err != nil {
		return 0, false, err
	}
	if listed, err = listed.AbsChecked(); err != nil {
		return 0, false, err
	}
	converted, err := b.rates.Convert(listed, b.rates.Base)
	if currency.NoRate(err) {
		return 0, false, nil
	}
	return converted.Amount, err == nil, err
}

// listed is the amount a row shows: as booked, or the parts that match.
func listed(h hit) (money.Money, error) {
	if !h.part {
		return h.Amount, nil
	}
	total := money.Zero(h.Amount.Currency)
	for _, l := range h.entry.Lines {
		var err error
		if total, err = total.Add(money.New(l.Split.Amount.Amount, total.Currency)); err != nil {
			return money.Money{}, err
		}
	}
	return total, nil
}

// budgetScope is what counts toward a budget.
type budgetScope struct {
	domain.Budget
	accounts map[string]domain.Account
	covers   map[string]bool
	ledger   budgeting.NettedLedger
	rows     map[string]bool
}

// budgetScope returns an empty scope when the budget is gone, so that nothing matches.
func (b *books) budgetScope(id string, within days) (*budgetScope, error) {
	budget, ok, err := kernel.Get(b.r, kernel.Budgets, id)
	if err != nil {
		return nil, err
	}
	scope := &budgetScope{Budget: budget, accounts: b.account, rows: map[string]bool{}}
	if !ok {
		return scope, nil
	}
	scope.covers = categorytree.DescendantsOfAll(b.categories, budget.TrackedCategoryIDs())
	all, err := b.txns()
	if err != nil {
		return nil, err
	}
	scope.ledger = budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(all, b.today, b.links), b.accounts)
	start, end := within.from, within.to
	if end.IsZero() {
		end = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)
	}
	for _, t := range budgeting.Contributing(budget, scope.ledger, start, end.AddDate(0, 0, 1), scope.tracks) {
		scope.rows[t.ID] = true
	}
	return scope, nil
}

func (s *budgetScope) tracks(categoryID string) bool {
	return s.TracksCategory(categoryID) || s.covers[categoryID]
}

func (s *budgetScope) line(t domain.Transaction, l counted.Line) bool {
	return budgeting.CountsLine(s.Budget, t, domain.CategorySplit{CategoryID: l.CategoryID, MemberID: l.Split.MemberID}, s.accounts[t.AccountID], s.covers)
}

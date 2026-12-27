// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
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
	// text is what is searched for, and number the same as an amount is written.
	text, number string
	textASCII    bool

	accounts   map[string]bool
	debts      map[string]bool // transactions linked to one of the accounts as payments
	categories map[string]bool
	members    map[string]bool
	tags       map[string]bool
	event      map[string]bool
	bill       map[string]bool
	budget     *budgetScope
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
		text: text, number: writtenNumber(view.Search), textASCII: isASCII(text),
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
	if view.BudgetID != "" {
		var err error
		if f.budget, err = b.budgetScope(view.BudgetID, f.days); err != nil {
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

// find returns the matches within the days given, the newest first. A transfer whose sides both match
// is there once, as the side the money left.
func (f *filter) find(within func(time.Time) bool) ([]hit, error) {
	hits, _, err := f.findTwo(within, nil)
	return hits, err
}

// findTwo collects matches for two date windows in a single pass over the transactions table,
// applying transfer-side deduplication and newest-first sorting independently to each window.
func (f *filter) findTwo(first, second func(time.Time) bool) ([]hit, []hit, error) {
	out1, out2, _, err := f.findBuckets(first, second, nil)
	return out1, out2, err
}

// findBuckets collects matches for up to two sorted windows plus an optional unsorted count-only
// window (used for Page.Elsewhere) in a single pass over the transactions table.
func (f *filter) findBuckets(first, second, countOnly func(time.Time) bool) ([]hit, []hit, int, error) {
	var out1, out2 []hit
	var arrives1, arrives2, arrives3 map[string]bool
	var count3 int
	var transferIDs3 []string
	if err := f.b.eachTxn(func(t domain.Transaction) error {
		in1 := first != nil && first(t.Date)
		in2 := second != nil && second(t.Date)
		in3 := countOnly != nil && countOnly(t.Date)
		if !in1 && !in2 && !in3 {
			return nil
		}
		fits, err := f.fits(t)
		if err != nil {
			return err
		}
		if !fits {
			return nil
		}
		var h hit
		needHit := in1 || in2 || f.byLine() || f.view.Min != nil || f.view.Max != nil
		if needHit {
			entry, err := f.b.count(t)
			if err != nil {
				return err
			}
			h = hit{Transaction: t, entry: entry}
			if f.byLine() {
				part, ok, err := entry.Of(func(l counted.Line) bool { return f.line(t, l) })
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
				h.entry, h.part = part, len(part.Lines) < len(entry.Lines)
			}
			if ok, err := f.amount(h); err != nil {
				return err
			} else if !ok {
				return nil
			}
		}
		var arrives bool
		if t.IsTransfer() {
			arrives = f.b.arrives(t)
		}
		if in1 {
			if t.IsTransfer() {
				if arrives1 == nil {
					arrives1 = make(map[string]bool)
				}
				arrives1[t.ID] = arrives
			}
			out1 = append(out1, h)
		}
		if in2 {
			if t.IsTransfer() {
				if arrives2 == nil {
					arrives2 = make(map[string]bool)
				}
				arrives2[t.ID] = arrives
			}
			out2 = append(out2, h)
		}
		if in3 {
			count3++
			if t.IsTransfer() {
				if arrives3 == nil {
					arrives3 = make(map[string]bool)
				}
				arrives3[t.ID] = arrives
				if arrives {
					transferIDs3 = append(transferIDs3, t.ID)
				}
			}
		}
		return nil
	}); err != nil {
		return nil, nil, 0, err
	}
	for _, id := range transferIDs3 {
		otherID, ok, err := f.b.otherSideID(id)
		if err != nil {
			return nil, nil, 0, err
		}
		if ok {
			if otherArrives, inFound := arrives3[otherID]; inFound && !otherArrives {
				count3--
			}
		}
	}
	res1, err := f.finishHits(out1, arrives1)
	if err != nil {
		return nil, nil, 0, err
	}
	res2, err := f.finishHits(out2, arrives2)
	if err != nil {
		return nil, nil, 0, err
	}
	return res1, res2, count3, nil
}

func (f *filter) finishHits(out []hit, transferArrives map[string]bool) ([]hit, error) {
	if len(transferArrives) > 0 {
		var firstErr error
		out = slices.DeleteFunc(out, func(h hit) bool {
			if firstErr != nil || !h.IsTransfer() || !transferArrives[h.ID] {
				return false
			}
			otherID, ok, err := f.b.otherSideID(h.ID)
			if err != nil {
				firstErr = err
				return false
			}
			if !ok {
				return false
			}
			otherArrives, inFound := transferArrives[otherID]
			return inFound && !otherArrives
		})
		if firstErr != nil {
			return nil, firstErr
		}
	}
	return sortHitsNewestFirst(out), nil
}

func sortHitsNewestFirst(out []hit) []hit {
	if len(out) < 2 {
		return out
	}
	type sortKey struct {
		day   time.Time
		id    string
		index int
	}
	keys := make([]sortKey, len(out))
	for i := range out {
		keys[i] = sortKey{
			day:   dateutil.CalendarDayUTC(out[i].Date),
			id:    out[i].ID,
			index: i,
		}
	}
	slices.SortFunc(keys, func(a, b sortKey) int {
		if c := b.day.Compare(a.day); c != 0 {
			return c
		}
		if c := strings.Compare(a.id, b.id); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})
	sorted := make([]hit, len(out))
	for i, k := range keys {
		sorted[i] = out[k.index]
	}
	return sorted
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
func (f *filter) byLine() bool { return f.categories != nil || f.members != nil || f.budget != nil }

func (f *filter) line(t domain.Transaction, l counted.Line) bool {
	if f.categories != nil && !f.categories[l.CategoryID] {
		if _, known := f.b.category[l.CategoryID]; known || !f.categories[None] {
			return false
		}
	}
	if f.members != nil && !f.forMember(t, l.Split) {
		return false
	}
	return f.budget == nil || f.budget.line(t, l)
}

func (f *filter) forMember(t domain.Transaction, split domain.CategorySplit) bool {
	if f.members[None] && t.SplitLineIsUnassigned(split) {
		return true
	}
	return slices.ContainsFunc(f.view.MemberIDs, func(id string) bool { return id != None && t.SplitLineHasOwner(split, id) })
}

// fits checks everything that is the same for all of a transaction, but for its amount.
func (f *filter) fits(t domain.Transaction) (bool, error) {
	v, account := f.view, f.b.account[t.AccountID]
	switch {
	case f.accounts != nil && !f.accounts[t.AccountID] && !f.debts[t.ID] && (t.BillAccountID == "" || !f.accounts[t.BillAccountID]),
		v.BankID != "" && account.InstitutionID != v.BankID,
		v.Kind != "" && account.Type != v.Kind,
		v.ImportID != "" && t.SourceDocID != v.ImportID,
		v.Source != "" && t.Source != v.Source,
		v.Flow != "" && flowOf(t) != v.Flow,
		f.event != nil && !f.event[t.ID],
		f.bill != nil && !f.bill[t.ID],
		f.budget != nil && !f.budget.rows[t.ID],
		f.categories != nil && (t.IsTransfer() || t.IsBalanceCheckpoint()),
		v.Shop != "" && (t.IsTransfer() || !strings.EqualFold(f.b.payee(t), strings.TrimSpace(v.Shop))):
		return false, nil
	}
	if f.tags != nil && !slices.ContainsFunc(t.Tags, func(tag string) bool { return f.tags[strings.ToLower(strings.TrimSpace(tag))] }) {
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
	if f.number != "" && f.number == writtenNumber(f.b.rates.TwoDecimals.Plain(t.Amount.Abs())) {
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
		if f.holds(tag) {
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

// writtenNumber returns a number without the signs, spaces and separators that people leave out or
// put in, or nothing when the text is no number: "$1,204.50" and "1204.5" are the same.
func writtenNumber(text string) string {
	text = strings.Map(func(r rune) rune {
		if strings.ContainsRune(" ,'$€£¥+-−", r) {
			return -1
		}
		return r
	}, text)
	if text == "" || strings.Trim(text, "0123456789.") != "" || strings.Count(text, ".") > 1 {
		return ""
	}
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

// amount compares what is listed of a transaction with Min and Max.
func (f *filter) amount(h hit) (bool, error) {
	if f.view.Min == nil && f.view.Max == nil {
		return true, nil
	}
	size, ok, err := f.b.size(h)
	if err != nil || !ok {
		return false, err
	}
	return (f.view.Min == nil || size >= f.view.Min.Amount) && (f.view.Max == nil || size <= f.view.Max.Amount), nil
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
	if missingRate(err) {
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
	covers map[string]bool
	ledger budgeting.NettedLedger
	rows   map[string]bool
}

// budgetScope returns nil when the budget is gone, so that the view is about everything.
func (b *books) budgetScope(id string, within days) (*budgetScope, error) {
	budget, ok, err := kernel.Get(b.r, kernel.Budgets, id)
	if err != nil {
		return nil, err
	}
	scope := &budgetScope{Budget: budget, rows: map[string]bool{}}
	if !ok {
		return scope, nil
	}
	scope.covers = categorytree.DescendantsOfAll(b.categories, budget.TrackedCategoryIDs())
	all, err := b.txns()
	if err != nil {
		return nil, err
	}
	scope.ledger = budgeting.NewNettedLedger(all, b.links)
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
	own := s.Scope != domain.ScopeIndividual || t.SplitLineHasOwner(l.Split, s.OwnerID)
	if s.TracksAnyTag(t.Tags) {
		return s.Scope != domain.ScopeIndividual || t.HasOwner(s.OwnerID)
	}
	return own && s.tracks(l.CategoryID)
}

// billPayments returns the IDs of transactions joined to a bill by link, booking or match.
func (b *books) billPayments(billID string) (map[string]bool, error) {
	if id, ok := bills.RecurringIDFromAccount(billID); ok {
		billID = id
	}
	out := make(map[string]bool)
	for _, link := range b.links {
		if id, _, ok := link.OccurrenceRef(); ok && id == billID {
			for _, txnID := range link.TxnIDs {
				if txnID != "" {
					out[txnID] = true
				}
			}
		}
	}
	raw, _, err := kernel.Value(b.r, kernel.Values, bills.PaidKey)
	if err != nil {
		return nil, err
	}
	marked, err := bills.Paid(raw)
	if err != nil {
		return nil, err
	}
	prefix := bills.RecurringBill(billID) + "|"
	for key := range marked {
		dayText, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		bookingID := bills.BookingID(billID, due)
		for _, side := range []string{"transaction", "out", "in"} {
			out[transfer.RowID(bookingID, side)] = true
		}
	}
	return out, nil
}

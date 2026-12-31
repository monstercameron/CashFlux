// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	monthKey  = "month"
	yearKey   = "year"
	monthsKey = "months"
	fromKey   = "from"
	toKey     = "to"

	accountKey   = "account"
	categoryKey  = "category"
	elsewhereKey = "elsewhere"
	sideKey      = "side"
	budgetKey    = "budget"
	billKey      = "bill"
	eventKey     = "event"
	tagKey       = "tag"
	shopKey      = "shop"
	bankKey      = "bank"
	kindKey      = "kind"
	documentKey  = "document"
	flowKey      = "flow"
	stateKey     = "state"
	sourceKey    = "source"
	minKey       = "min"
	maxKey       = "max"
	reviewKey    = "review"

	viewKey = "view"
	byKey   = "by"
	dayKey  = "day"
	// showKey is how many transactions a page of the list has, pageKey which page it is.
	showKey = "show"
	pageKey = "page"
	// sortKey is the column of the table, with a minus before it when the largest comes first.
	sortKey = "sort"
)

const (
	monthLayout = "2006-01"
	// allMonths is the value of monthsKey for every day there is.
	allMonths = "all"
	// thisMonth is the explicit value of monthsKey for this calendar month when bill, event,
	// import or Review would otherwise default to all dates.
	thisMonth = "this"
	// customMonths opens the custom date range drawer when picked in the Filter drawer's Time select.
	customMonths = "custom"
	// calendarView is the value of viewKey for the calendar.
	calendarView = "calendar"
	// restBeforeSearch is how long typing pauses before a drawer searches.
	restBeforeSearch = 250 * time.Millisecond
)

// pageSizes are how many transactions a page can have. The first one is the usual one.
var pageSizes = []int{25, 50, 100}

var (
	timeKeys   = []string{monthKey, yearKey, monthsKey, fromKey, toKey}
	filterKeys = []string{
		design.SearchKey, accountKey, categoryKey, elsewhereKey, sideKey, design.MemberKey, budgetKey, billKey, eventKey, tagKey, shopKey,
		bankKey, kindKey, documentKey, flowKey, stateKey, sourceKey, minKey, maxKey,
	}
	lookKeys = append(slices.Concat(timeKeys, filterKeys), reviewKey, viewKey, byKey, sortKey, dayKey, showKey, pageKey, savedKey)

	elsewheres = []transactions.Elsewhere{transactions.ElsewhereSpending, transactions.ElsewhereIncome}
	sides      = []transactions.Side{transactions.SideSpending, transactions.SideIncome}
	flows      = []transactions.Flow{transactions.In, transactions.Out, transactions.Moved, transactions.Correction}
	states     = []transactions.State{
		transactions.Uncleared, transactions.Cleared, transactions.LeftOut, transactions.WithReceipt, transactions.Unpaired, transactions.Uneven, transactions.Sorted,
	}
	sorts = []transactions.Sort{
		transactions.SortDay, transactions.SortPayee, transactions.SortCategory, transactions.SortAccount, transactions.SortMember, transactions.SortAmount,
	}
	orders = []transactions.By{transactions.ByCategory, transactions.ByShop, transactions.ByAccount, transactions.ByAmount}
)

// layout is the shape of the evidence.
type layout int

const (
	listing layout = iota
	reviewing
	calendar
)

// look is what the address asks the page to show: its layout, and the words that matter for the
// kernel, in one text so that two of them can be compared.
type look struct {
	layout layout
	words  string
	// wide says that the window has room for a table; reviewWide says that the frame itself has
	// room for Review's extra columns without scrolling or breaking names.
	wide       bool
	reviewWide bool
	// by, sort and down are read from the words once, because every row asks for them.
	by   transactions.By
	sort transactions.Sort
	down bool
}

// newLook reads what the words of an address ask for.
func newLook(words url.Values, wide bool) look {
	out := look{words: words.Encode(), wide: wide, reviewWide: wide, by: known(orders, words.Get(byKey))}
	out.sort, out.down = sortIn(words)
	switch {
	case words.Get(reviewKey) != "":
		out.layout = reviewing
	case words.Get(viewKey) == calendarView:
		out.layout = calendar
	}
	return out
}

// paged reports that the list is one long one, with pages, and not a group for each category, shop or
// account.
func (l look) paged() bool {
	return l.layout == listing && (l.by == transactions.ByDay || l.by == transactions.ByAmount)
}

// table reports that the list is a table with headings.
func (l look) table() bool { return l.wide && l.paged() }

// reviewTable reports that the review is a table with headings.
func (l look) reviewTable() bool { return l.reviewWide && l.layout == reviewing }

// flat reports that it has no days either: a table, or on a narrow screen a list that somebody sorted.
func (l look) flat() bool {
	return l.paged() && (l.wide || l.sort != "")
}

func lookAt(rc *router.Context, wide, reviewWide rx.Getter[bool]) rx.Getter[look] {
	return func(t *rx.Track) look {
		// Location is not followed from here (monstercameron/GoWebFrameWerks#224), and the words change
		// one after the other: between "from" and "to" they ask for days nobody chose. So the page
		// follows the words and reads all of them from the address.
		asked, _ := url.ParseQuery(rc.Location(rx.Untracked()).RawQuery)
		words := url.Values{}
		for _, key := range lookKeys {
			rc.QueryAll(t, key)
			if values := asked[key]; len(values) > 0 {
				words[key] = values
			}
		}
		out := newLook(words, wide(t))
		if out.layout == reviewing {
			out.reviewWide = reviewWide(t)
		}
		return out
	}
}

// days returns the chosen calendar days from the address, normalized and sorted ascending.
func (l look) days() []time.Time { return parseDays(l.values()[dayKey]) }

func (l look) values() url.Values {
	words, _ := url.ParseQuery(l.words)
	return words
}

// filtered reports that something besides the time narrows the list.
func (l look) filtered() bool { return l.filteredBeside("") }

// filteredBeside reports the same without counting one word.
func (l look) filteredBeside(but string) bool {
	words := l.values()
	return slices.ContainsFunc(filterKeys, func(key string) bool { return key != but && words.Get(key) != "" })
}

// view asks the kernel for it. A word nobody can read counts as left out, so that an old or mistyped
// link still shows the list.
func (l look) view() transactions.View {
	words := l.values()
	out := transactions.View{
		Time: timeIn(words), Search: words.Get(design.SearchKey), Shop: words.Get(shopKey),
		AccountIDs: several(words[accountKey]), CategoryIDs: several(words[categoryKey]), MemberIDs: several(words[design.MemberKey]), Tags: several(words[tagKey]),
		BankID:   words.Get(bankKey),
		BudgetID: words.Get(budgetKey), BillID: words.Get(billKey), EventID: words.Get(eventKey), ImportID: words.Get(documentKey),
		Elsewhere: known(elsewheres, words.Get(elsewhereKey)),
		Side:      known(sides, words.Get(sideKey)),
		Flow:      known(flows, words.Get(flowKey)), State: known(states, words.Get(stateKey)), By: l.by,
	}
	out.Kind, out.Source = transactions.AccountKind(words.Get(kindKey)), transactions.Source(words.Get(sourceKey))
	if l.layout == reviewing {
		out.Review = transactions.AllWaiting
		if words.Get(reviewKey) == string(transactions.TransfersOnly) {
			out.Review = transactions.TransfersOnly
		}
	}
	if l.flat() || l.reviewTable() {
		out.Table = true
		out.Sort, out.Down = l.sort, l.down
	}
	out.Days = parseDays(words[dayKey])
	if n, err := strconv.Atoi(words.Get(showKey)); err == nil && n > 0 {
		out.Limit = n
	}
	if l.paged() || l.reviewTable() {
		out.Limit = cmp.Or(out.Limit, pageSizes[0])
		if page, err := strconv.Atoi(words.Get(pageKey)); err == nil && page > 1 {
			out.Skip = (page - 1) * out.Limit
		}
	}
	return out
}

// sortIn reads the column of a table. What a phone calls the largest first is the amount here.
func sortIn(words url.Values) (transactions.Sort, bool) {
	word, down := strings.CutPrefix(words.Get(sortKey), "-")
	by := known(sorts, word)
	if by == "" && words.Get(byKey) == string(transactions.ByAmount) {
		return transactions.SortAmount, false
	}
	return by, down && by != ""
}

// sortWord is sortIn turned round.
func sortWord(by transactions.Sort, down bool) string {
	if by != "" && down {
		return "-" + string(by)
	}
	return string(by)
}

// amounts are the filter by amount, in the household's currency.
func (p *ledger) amounts() *design.AmountRange {
	return &design.AmountRange{Min: minKey, Max: maxKey, Currency: design.Field(p.data, func(s sheet) string { return s.Currency })}
}

// view is what the address asks the kernel for.
func (p *ledger) view() transactions.View {
	out := p.look(rx.Untracked()).view()
	out.Min, out.Max = p.amounts().Of(p.rc)(rx.Untracked())
	return out
}

// defaultsToAll reports whether an address without a time word shows all dates instead of this month.
func defaultsToAll(words url.Values) bool {
	return words.Get(eventKey)+words.Get(billKey)+words.Get(documentKey)+words.Get(reviewKey) != ""
}

// hasExplicitDate reports whether the address holds a readable day range, month or year.
func hasExplicitDate(words url.Values) bool {
	if _, err := time.Parse(time.DateOnly, words.Get(fromKey)); err == nil {
		return true
	}
	if _, err := time.Parse(time.DateOnly, words.Get(toKey)); err == nil {
		return true
	}
	if _, err := time.Parse(monthLayout, words.Get(monthKey)); err == nil {
		return true
	}
	_, err := time.Parse("2006", words.Get(yearKey))
	return err == nil
}

// timeIn reads the days. What is about one event, one bill, one import or the review is asked for
// whole when nothing says which days. A readable day range, month or year wins over months=this so
// stepping the period arrows changes the list as well as the heading while keeping months=this for
// stepping back to the current month.
func timeIn(words url.Values) transactions.Time {
	switch months := words.Get(monthsKey); {
	case months == allMonths:
		return transactions.Time{Kind: transactions.AllDays}
	case months != thisMonth:
		if n, err := strconv.Atoi(months); err == nil && n > 0 {
			return transactions.Time{Kind: transactions.Months, Months: n}
		}
	}
	from, noFrom := time.Parse(time.DateOnly, words.Get(fromKey))
	to, noTo := time.Parse(time.DateOnly, words.Get(toKey))
	if noFrom == nil || noTo == nil {
		return transactions.Time{Kind: transactions.Days, From: from, To: to}
	}
	if month, err := time.Parse(monthLayout, words.Get(monthKey)); err == nil {
		return transactions.Time{Kind: transactions.Month, From: month}
	}
	if year, err := time.Parse("2006", words.Get(yearKey)); err == nil {
		return transactions.Time{Kind: transactions.Year, From: year}
	}
	if words.Get(monthsKey) == thisMonth {
		return transactions.Time{}
	}
	if defaultsToAll(words) {
		return transactions.Time{Kind: transactions.AllDays}
	}
	return transactions.Time{}
}

// several reads a word that takes more than one value, repeated or with commas between them.
func several(values []string) []string {
	var out []string
	for _, value := range values {
		out = append(out, design.SplitWord(value)...)
	}
	return out
}

func known[T ~string](all []T, word string) T {
	if slices.Contains(all, T(word)) {
		return T(word)
	}
	return ""
}

// words puts a saved view into the words of the address. Those that are empty leave it.
func words(view transactions.View) map[string]string {
	day := func(day time.Time) string {
		if day.IsZero() {
			return ""
		}
		return day.Format(time.DateOnly)
	}
	out := without(lookKeys...)
	switch view.Time.Kind {
	case transactions.Month:
		out[monthKey] = view.Time.From.Format(monthLayout)
	case transactions.Year:
		out[yearKey] = view.Time.From.Format("2006")
	case transactions.Months:
		out[monthsKey] = strconv.Itoa(view.Time.Months)
	case transactions.AllDays:
		out[monthsKey] = allMonths
	case transactions.Days:
		out[fromKey], out[toKey] = day(view.Time.From), day(view.Time.To)
	case transactions.ThisMonth:
		if view.EventID != "" || view.BillID != "" || view.ImportID != "" || view.Review != "" {
			out[monthsKey] = thisMonth
		}
	}
	for key, value := range map[string]string{
		design.SearchKey: view.Search, shopKey: view.Shop, bankKey: view.BankID, kindKey: string(view.Kind), sourceKey: string(view.Source),
		budgetKey: view.BudgetID, billKey: view.BillID, eventKey: view.EventID, documentKey: view.ImportID, elsewhereKey: string(view.Elsewhere), sideKey: string(view.Side), flowKey: string(view.Flow), stateKey: string(view.State), byKey: string(view.By), sortKey: sortWord(view.Sort, view.Down),
		reviewKey:  string(view.Review),
		accountKey: design.JoinWord(view.AccountIDs), categoryKey: design.JoinWord(view.CategoryIDs),
		design.MemberKey: design.JoinWord(view.MemberIDs), tagKey: design.JoinWord(view.Tags),
	} {
		out[key] = value
	}
	for key, amount := range map[string]*money.Money{minKey: view.Min, maxKey: view.Max} {
		if amount != nil {
			out[key] = money.FormatMinor(amount.Amount, currency.Decimals(amount.Currency))
		}
	}
	return out
}

// without takes words out of the address.
func without(keys ...string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = ""
	}
	return out
}

// sameIDs tells none yet from none any more.
func sameIDs(a, b []string) bool { return (a == nil) == (b == nil) && slices.Equal(a, b) }

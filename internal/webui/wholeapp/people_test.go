// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wholeapp

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/store"
)

func number(name string, otherwise int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return otherwise
}

// TestEveryPageSaysTheSameOfAPerson makes random households of two to four people, opens every page that can show a
// person for each of them and for everybody, and holds each figure against a sum of its own. Every link from Home has
// to lead to a page that says the same of the same person.
//
// CASHFLUX_PEOPLE_SEED runs one seed. CASHFLUX_PEOPLE_SEEDS says how many to run, CASHFLUX_PEOPLE_FIRST from which on.
func TestEveryPageSaysTheSameOfAPerson(t *testing.T) {
	first, count := number("CASHFLUX_PEOPLE_FIRST", 1), number("CASHFLUX_PEOPLE_SEEDS", 6)
	if one := number("CASHFLUX_PEOPLE_SEED", 0); one > 0 {
		first, count = one, 1
	}
	seen := map[string]int{}
	for seed := first; seed < first+count; seed++ {
		t.Run(fmt.Sprint("seed_", seed), func(t *testing.T) {
			h := newHousehold(uint64(seed), seen)
			records := h.records(store.Settings{BaseCurrency: "USD", BudgetMethodology: pick(h, "", "zero-based"), FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
			c := &check{T: t, household: h, app: newApp(t, records, h.today.Add(12*time.Hour))}
			for _, person := range append([]string{""}, h.people...) {
				c.person, c.want = person, h.sumsOf(person)
				c.home()
				c.accountsPage()
				c.goalsPage()
				c.budgetsPage()
				c.worthPage()
				c.moneyThatCameAndWent()
				c.records()
			}
			c.budgetsAndBills()
		})
	}
	if count < 50 {
		return
	}
	for _, what := range []string{"nothing of their own", "shared by a member", "in parts", "overdrawn", "of two people", "a part with a member", "a bill from nowhere", "late", "two budgets for a bill", "short", "lacking"} {
		if seen[what] == 0 {
			t.Errorf("no household had this: %s", what)
		}
	}
}

// check is a household in the app, looked at for one person.
type check struct {
	*testing.T
	*household
	app    *app
	person string
	want   sums
}

// at is an address for the person that is looked at.
func (c *check) at(path string) string {
	if c.person == "" {
		return path
	}
	mark := "?"
	if strings.Contains(path, "?") {
		mark = "&"
	}
	return path + mark + "member=" + c.person
}

// page opens an address for the person and returns what it says.
func (c *check) page(path string) (*screen, string) {
	c.Helper()
	s := c.app.open(c.T, c.at(path))
	return s, s.says()
}

// says holds a page to texts it has to have.
func (c *check) says(path, text string, wants ...string) {
	c.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			c.Errorf("%s does not say %q: %s", c.at(path), want, text)
		}
	}
}

// names holds a page to the names of exactly those records that are in the view of the person.
func (c *check) names(path, text, name string, shown bool) {
	c.Helper()
	if strings.Contains(text+" ", name+" ") != shown {
		c.Errorf("%s names %q: %v, want %v: %s", c.at(path), name, !shown, shown, text)
	}
}

// choices holds a page to offering every person.
func (c *check) choices(path, text string) {
	c.Helper()
	all := "Everyone"
	for _, id := range c.people {
		all += " " + names[id]
	}
	c.says(path, text, all)
}

func (c *check) you(own string) string {
	if c.person == "" {
		return "You"
	}
	return names[c.person] + own
}

func (c *check) home() {
	s, text := c.page("/")
	w := c.want
	c.choices("/", text)
	sum := between(text, "In your accounts", "Budgets All")
	c.says("/ (how it adds up)", "In your accounts"+sum, "In your accounts "+dollars(w.cash), "Left to spend "+dollars(w.left))
	c.row(sum, "Overdrawn accounts", -w.overdrawn)
	c.row(sum, "Set aside for goals", -w.aside)
	c.row(sum, "Still to set aside this month", -w.goals)
	c.count(sum, `(\d+) late bills?`, w.lateBills, w.late)
	c.count(sum, `(\d+) bills? still to come`, w.openBills, w.bills)
	if w.in == 0 && w.out == 0 {
		c.says("/", text, "Nothing has come in or gone out yet.")
	} else {
		c.says("/", text, "Came in "+dollars(w.in), "Went out "+dollars(w.out))
	}
	c.says("/", text, "You own "+dollars(w.own), "You owe "+dollars(w.owe), "2026"+dollars(w.net))
	for _, b := range c.budgets {
		if holds(c.person, b.OwnerID) && strings.Contains(text, "All budgets") {
			c.says("/", text, b.Name)
			c.says("/", text, dollars(c.spent(b))+" of "+dollars(b.Limit.Amount))
		}
	}
	c.links(s)
}

// row holds a line of a sum to its amount, which is not there when it is zero.
func (c *check) row(sum, name string, amount int64) {
	c.Helper()
	if amount == 0 {
		if strings.Contains(sum, name) {
			c.Errorf("Home of %q has a line %q, want none: %s", c.person, name, sum)
		}
		return
	}
	c.says("/ (how it adds up)", sum, name+" "+dollars(amount))
}

var amountIn = regexp.MustCompile(`−?\$[\d,]+(\.\d\d)?`)

// count holds a line with a number of bills to that number and its amount.
func (c *check) count(sum, name string, bills int, amount int64) {
	c.Helper()
	found := regexp.MustCompile(name).FindStringSubmatchIndex(sum)
	if found == nil {
		if amount != 0 {
			c.Errorf("Home of %q has no line %s, want %d: %s", c.person, name, bills, sum)
		}
		return
	}
	got, says := sum[found[2]:found[3]], amountIn.FindString(sum[found[1]:])
	if got != fmt.Sprint(bills) || says != strings.TrimSuffix(dollars(-amount), " ") && amount != 0 {
		c.Errorf("Home of %q: %s come to %s, want %d with %s: %s", c.person, sum[found[0]:found[1]], says, bills, dollars(-amount), sum)
	}
}

// showing are the pages that show one person as Home does.
var showing = []string{"/", "/transactions", "/accounts", "/todo", "/budgets", "/goals", "/reports", "/networth", "/activity", "/notifications"}

var hrefs = regexp.MustCompile(`<a [^>]*href="([^"]*)"`)

// links holds every link from Home to the person: a page that can show one gets them, and no other does. What the
// pages say is held against the same sums as Home.
func (c *check) links(s *screen) {
	source := s.source
	if at := strings.Index(source, "<main"); at >= 0 {
		source, _, _ = strings.Cut(source[at:], "</main>") // the menu leads to the pages of everybody
	}
	followed := map[string]bool{}
	for _, found := range hrefs.FindAllStringSubmatch(source, -1) {
		to, err := url.Parse(html.UnescapeString(found[1]))
		if err != nil {
			c.Fatal(err)
		}
		if to.Path == "" || !strings.Contains(to.RawQuery, "=") && !slices.Contains(showing, to.Path) {
			continue
		}
		can := slices.Contains(showing, to.Path) || to.Path == "/debt" && to.Query().Get("view") != ""
		adds := to.Query().Get("open") == "new"
		if got := to.Query().Get("member"); !adds && (can && got != c.person || !can && got != "") {
			c.Errorf("Home of %q leads to %s", c.person, to)
		}
		if to.Path == "/transactions" && to.Query().Get("flow") != "" && !followed[to.String()] {
			followed[to.String()] = true
			amount, text := c.want.in, c.app.open(c.T, to.String()).says()
			if to.Query().Get("flow") == "out" {
				amount = c.want.out
			}
			if amount != 0 && !strings.Contains(text, dollars(amount)) {
				c.Errorf("Home of %q leads to %s, which does not say %s: %s", c.person, to, dollars(amount), text)
			}
		}
	}
}

var heading = regexp.MustCompile(`\b(Owned|Debts): `)

func (c *check) accountsPage() {
	_, text := c.page("/accounts")
	c.choices("/accounts", text)
	own, owe := "You own ", "You owe "
	if c.person != "" { // the page is about somebody, who need not be the reader
		own, owe = "Owned ", "Debts "
		text = heading.ReplaceAllString(text, "$1 ") // the picture says "Owned: $5", the list "Owned $5"
		if strings.Contains(text, "You own ") || strings.Contains(text, "You owe ") {
			c.Errorf("%s speaks to the reader: %s", c.at("/accounts"), text)
		}
	}
	if c.want.own > 0 {
		c.says("/accounts", text, own+dollars(c.want.own))
	}
	if c.want.owe > 0 {
		c.says("/accounts", text, owe+dollars(c.want.owe))
	}
	for _, a := range c.accounts {
		c.names("/accounts", text, a.Name, sees(c.person, a))
	}
}

func (c *check) goalsPage() {
	w := c.want
	for _, path := range []string{"/goals", "/goals?open=aside"} {
		_, text := c.page(path)
		c.choices(path, text)
		any := false
		for _, g := range c.goals {
			shown := holds(c.person, g.OwnerID)
			any = any || shown
			c.names(path, text, g.Name, shown)
		}
		switch {
		case !any:
			c.says(path, text, c.you("")+" and the household have no goals")
		case w.goals > w.free:
			c.seen["lacking"]++
			c.says(path, text, "need "+dollars(w.goals-w.free)+" more this month than the "+dollars(w.free)+" that is left after bills.")
		default:
			can := "you can spend "
			if c.person != "" {
				can = names[c.person] + " can spend "
			}
			c.says(path, text, "Set aside "+dollars(w.goals)+" this month", can+dollars(max(w.left, 0))+".")
		}
		if any && path != "/goals" && w.free > 0 {
			c.says(path, text, dollars(w.free)+" is free after bills")
			_, drawer, _ := strings.Cut(text, "=DRAWER=")
			for _, a := range c.accounts {
				if !sees(c.person, a) {
					c.names(path+" (the drawer)", drawer, a.Name, false)
				}
			}
		}
	}
}

func (c *check) budgetsPage() {
	w := c.want
	_, text := c.page("/budgets")
	c.choices("/budgets", text)
	page, err := c.app.host.Budgets.Page(c.Context(), budgets.View{MemberID: c.person})
	if err != nil {
		c.Fatal(err)
	}
	lines := map[string]budgets.Line{}
	for _, line := range page.Budgets {
		lines[line.ID] = line
	}
	held := map[string]int64{}
	for _, b := range c.budgets {
		line, shown := lines[b.ID]
		if shown != holds(c.person, b.OwnerID) {
			c.Errorf("the page of %q has %s: %v", c.person, b.Name, shown)
		}
		if !shown {
			continue
		}
		c.says("/budgets", text, b.Name)
		var bills int64
		for _, bill := range c.bills {
			if c.counts(b, bill) {
				bills -= bill.Amount.Amount * worth[bill.Amount.Currency]
				held[bill.ID] = -bill.Amount.Amount * worth[bill.Amount.Currency]
			}
		}
		if spent := c.spent(b); line.Spent.Amount != spent || line.BillsDue.Amount.Amount != bills || line.Free.Amount != b.Limit.Amount-spent-bills {
			c.Errorf("%s of %q: %v spent, %v for bills, %v free; want %d, %d and %d", b.Name, c.person, line.Spent, line.BillsDue.Amount, line.Free, spent, bills, b.Limit.Amount-spent-bills)
		}
		c.says("/budgets", text, dollars(c.spent(b))+" of "+dollars(b.Limit.Amount))
		if line.Standing == budgets.ShortForBills {
			c.seen["short"]++
		}
	}
	var together, without int64
	for _, bill := range held {
		together += bill
	}
	if page.Whole != nil && page.Whole.Bills.Amount.Amount != together {
		c.Errorf("all budgets of %q hold back %v for bills, want %d", c.person, page.Whole.Bills, together)
	}
	came, none := "Come in so far ", "No budget counts this "
	if c.person != "" {
		came, none = "Come in for "+names[c.person]+" so far ", "What "+names[c.person]+" spent that no budget counts "
	}
	c.says("/budgets", text, came+dollars(w.in))
	for _, category := range categories {
		if amount := w.without[category.ID]; amount != 0 {
			without += amount
			c.says("/budgets", text, category.Name+" "+dollars(amount))
		}
	}
	if without != 0 {
		c.says("/budgets", text, none+dollars(without))
	}
	if c.person != "" && (strings.Contains(text, "Not planned") || strings.Contains(text, "than comes in") || strings.Contains(text, "Income you count on")) {
		c.Errorf("the budgets of %q speak of the income of the household: %s", c.person, text)
	}
	c.year(together)
}

// year holds the months ahead of a year to the same bills, each of which comes once a month.
func (c *check) year(together int64) {
	_, text := c.page("/budgets?view=year")
	year, err := c.app.host.Budgets.Year(c.Context(), 2026, c.person)
	if err != nil {
		c.Fatal(err)
	}
	const may = 4
	if got := year.Months[may].Expected.Amount; got != together {
		c.Errorf("the budgets of %q expect %d in May, want %d: %s", c.person, got, together, text)
	}
	for _, line := range year.Budgets {
		var bills int64
		b := c.budgets[slices.IndexFunc(c.budgets, func(b domain.Budget) bool { return b.ID == line.ID })]
		for _, bill := range c.bills {
			if c.counts(b, bill) {
				bills -= bill.Amount.Amount * worth[bill.Amount.Currency]
			}
		}
		if got := line.Months[may].Expected.Amount; got != bills {
			c.Errorf("%s expects %d in May, want %d", b.Name, got, bills)
		}
		c.says("/budgets?view=year", text, b.Name)
	}
}

func (c *check) worthPage() {
	_, text := c.page("/networth?months=1")
	c.choices("/networth", text)
	c.says("/networth?months=1", text, "2026"+dollars(c.want.net))
	for _, a := range c.accounts {
		if !sees(c.person, a) && strings.Contains(text, a.Name+" ") {
			c.Errorf("net worth of %q names %s", c.person, a.Name)
		}
	}
	if c.person != "" {
		c.says("/networth?months=1", text, names[c.person]+" and the household")
	}
}

func (c *check) moneyThatCameAndWent() {
	w := c.want
	_, text := c.page("/reports?month=2026-03")
	if w.out > 0 {
		c.says("/reports?month=2026-03", text, "Where it went"+dollars(w.out)+" in all")
	}
	if w.in > 0 {
		c.says("/reports?month=2026-03", text, "Where it came from"+dollars(w.in)+" in all")
	}
	_, text = c.page("/transactions?month=2026-03")
	switch {
	case w.in > 0 && w.out > 0 && c.person == "":
		c.says("/transactions?month=2026-03", text, "you spent "+dollars(w.out)+" and "+dollars(w.in)+" came in")
	case w.in > 0 && w.out > 0:
		c.says("/transactions?month=2026-03", text, dollars(w.out)+" went out and "+dollars(w.in)+" came in")
	case w.out > 0:
		c.says("/transactions?month=2026-03", text, dollars(w.out))
	}
}

// records holds the pages that list what belongs to somebody to their names, and opens the others.
func (c *check) records() {
	_, text := c.page("/todo")
	if len(c.tasks) > 0 {
		c.choices("/todo", text)
	}
	for _, task := range c.tasks {
		c.names("/todo", text, task.Title, holds(c.person, task.MemberID))
	}
	for view, kind := range map[string]domain.AccountType{"credit": domain.TypeCreditCard, "loans": domain.TypeLoan} {
		path := "/debt?view=" + view
		any := slices.ContainsFunc(c.accounts, func(a domain.Account) bool { return a.Type == kind })
		if !any {
			continue
		}
		_, text := c.page(path)
		c.choices(path, text)
		for _, a := range c.accounts {
			if a.Type == kind {
				c.names(path, text, a.Name, sees(c.person, a))
			}
		}
	}
	if slices.ContainsFunc(c.accounts, func(a domain.Account) bool {
		return a.Type == domain.TypeInvestment && a.OwnerID != domain.GroupOwnerID && a.Scope != domain.ScopeShared
	}) {
		c.investments()
	}
	for _, path := range []string{"/notifications", "/activity"} {
		_, text := c.page(path)
		c.choices(path, text)
		if c.person != "" && strings.Contains(text, "Going well") {
			c.says(path, text, "Going well in the household")
		}
	}
}

// investments leaves the shared accounts out, so Home does not lead there with a person. Everybody can be chosen.
func (c *check) investments() {
	_, text := c.page("/investments")
	for _, id := range c.people {
		c.says("/investments", text, " "+names[id]+" ")
	}
	for _, a := range c.accounts {
		if a.Type == domain.TypeInvestment && c.person != "" {
			theirs := a.OwnerID == c.person
			if len(a.OwnershipShares) > 0 {
				theirs = a.OwnershipShares[c.person] > 0
			}
			listed := between(text, "What you hold", "Home Transactions")
			c.names("/investments", listed, a.Name, theirs)
		}
	}
}

// budgetsAndBills holds the two pages to each other: the bills that a budget lists are those that Bills shows for it.
func (c *check) budgetsAndBills() {
	c.person = ""
	for _, b := range c.budgets {
		_, budget, _ := strings.Cut(c.app.open(c.T, "/budgets?open="+b.ID).says(), "=DRAWER=")
		bills := c.app.open(c.T, "/recurring?view=all&budget="+b.ID).says()
		for _, bill := range c.bills {
			counted := c.counts(b, bill)
			c.names("/budgets?open="+b.ID, budget, bill.Label, counted)
			c.names("/recurring?view=all&budget="+b.ID, between(bills, "Budget: "+b.Name, "Home Transactions"), bill.Label, counted)
		}
	}
	for _, bill := range c.bills {
		_, text, _ := strings.Cut(c.app.open(c.T, "/recurring?open="+bill.ID).says(), "=DRAWER=")
		for _, b := range c.budgets {
			c.names("/recurring?open="+bill.ID, text, b.Name, c.counts(b, bill))
		}
	}
}

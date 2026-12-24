// SPDX-License-Identifier: MIT

package household

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
//
// Four people share costs in two currencies, Priya has the PIN 2580, somebody else has left, and
// Theo is even with everyone and can be removed.
func Example() household.API {
	e := &example{using: "marcus", pins: map[string]string{"priya": "2580"}, people: []household.PersonDetails{
		examplePerson("marcus", "Marcus", owner, 4_395_000, 201_040, 425_000),
		examplePerson("priya", "Priya", admin, 6_120_000, 124_010, 310_000),
		examplePerson("sam", "Samantha Okonkwo-Fitzgerald", viewer, 128_460_035, 88_000, 0),
		examplePerson("theo", "Theo", viewer, 0, 0, 0),
	}}
	e.people[0].Default = true
	e.people[2].Worth.Missing = []string{"ISK"}
	three := []string{"marcus", "priya", "sam"}
	for week := range 22 {
		e.add("", "Groceries", three[week%3], 4_310+int64(week*173), "USD", 154-7*week, three...)
	}
	e.add("jo", "Moving van", "marcus", 9_000, "USD", 40, "marcus", "jo")
	e.pay("jo-pays", "jo", "marcus", 4_500, "USD", 39)
	e.add("lake", "Weekend at the lake with the neighbours, their two dogs and a boat", "priya", 1_248_000, "USD", 13, three...)
	e.pay("back", "marcus", "priya", 400_000, "USD", 5)
	e.add("porto", "Dinner in Porto", "sam", 9_640, "EUR", 3, "sam", "marcus")
	e.add("phone", "", "marcus", 5_000, "USD", 1, "marcus", "priya")
	e.entries[len(e.entries)-1].How = household.AsSaved
	e.entries[len(e.entries)-1].parts = []household.Part{{Who: e.who("marcus"), Amount: money.New(1_500, "USD")}, {Who: e.who("priya"), Amount: money.New(3_500, "USD")}}
	return e
}

var exampleToday = time.Date(2026, time.June, 8, 0, 0, 0, 0, time.UTC)

// example keeps its records in memory.
type example struct {
	mu      sync.Mutex
	refresh func()
	people  []household.PersonDetails
	entries []exampleEntry // oldest first
	using   string
	pins    map[string]string
}

// exampleEntry is a cost, or a payment to somebody.
type exampleEntry struct {
	household.CostDraft
	to    string
	parts []household.Part
}

func examplePerson(id, name, role string, worth, spent, income int64) household.PersonDetails {
	flow := func(amount int64) *kernel.Total {
		if amount == 0 {
			return nil
		}
		return &kernel.Total{Amount: money.New(amount, "USD")}
	}
	month := household.Flow{Spent: flow(spent), Income: flow(income)}
	out := household.PersonDetails{
		Person:    household.Person{ID: id, Name: name, Worth: kernel.Total{Amount: money.New(worth, "USD")}, Month: month},
		LastMonth: household.Flow{Spent: flow(spent + spent/3), Income: flow(income)}, Accounts: 3, Budgets: 2, Goals: 1, CanSetPIN: true,
	}
	setRole(&out.Role, role)
	return out
}

func (e *example) add(id, what, payer string, amount int64, currency string, daysAgo int, sharedBy ...string) {
	if id == "" {
		id = fmt.Sprint("cost-", daysAgo)
	}
	price := money.New(amount, currency)
	draft := household.CostDraft{ID: id, What: what, PayerID: payer, Amount: &price, Currency: currency, Day: exampleToday.AddDate(0, 0, -daysAgo), SharedBy: sharedBy, How: household.Equally}
	e.entries = append(e.entries, exampleEntry{CostDraft: draft, parts: e.divide(draft)})
}

func (e *example) pay(id, from, to string, amount int64, currency string, daysAgo int) {
	price := money.New(amount, currency)
	e.entries = append(e.entries, exampleEntry{to: to, CostDraft: household.CostDraft{ID: id, PayerID: from, Amount: &price, Currency: currency, Day: exampleToday.AddDate(0, 0, -daysAgo)}})
}

func (e *example) who(id string) household.Who {
	if i := e.person(id); i >= 0 {
		return household.Who{ID: id, Name: e.people[i].Name}
	}
	return household.Who{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Left: true}
}

func (e *example) person(id string) int {
	return slices.IndexFunc(e.people, func(p household.PersonDetails) bool { return p.ID == id })
}

// divide gives everybody in the draft their part, in the order of the people.
func (e *example) divide(d household.CostDraft) []household.Part {
	var who []household.Who
	var weights []int64
	for _, person := range append(e.names(), household.Who{ID: "jo", Name: "Jo", Left: true}) {
		if !slices.Contains(d.SharedBy, person.ID) {
			continue
		}
		weight := int64(1)
		if parts := d.Parts[person.ID]; d.How == household.ByParts && parts != nil {
			weight = int64(*parts)
		}
		who, weights = append(who, person), append(weights, weight)
	}
	amounts, err := money.Allocate(d.Amount.Amount, weights)
	if err != nil {
		return nil
	}
	out := make([]household.Part, len(who))
	for i := range who {
		out[i] = household.Part{Who: who[i], Amount: money.New(amounts[i], d.Currency)}
	}
	return out
}

func (e *example) names() []household.Who {
	out := make([]household.Who, len(e.people))
	for i, p := range e.people {
		out[i] = household.Who{ID: p.ID, Name: p.Name}
	}
	return out
}

func (e *example) entry(x exampleEntry) household.Entry {
	out := household.Entry{ID: x.ID, Kind: household.Cost, Day: x.Day, From: e.who(x.PayerID), What: x.What, Amount: *x.Amount}
	if x.to != "" {
		out.Kind, out.To = household.Payment, e.who(x.to)
	}
	return out
}

// settle works out the balances and the payments, one currency after the other.
func (e *example) settle() (balances []household.Balance, debts []household.Debt) {
	kinds := []household.LineKind{household.LinePaid, household.LinePart, household.LineGave, household.LineGot}
	for _, currency := range []string{"USD", "EUR"} {
		sums, nets := map[string]*[4]int64{}, map[string]int64{}
		count := func(id string, line int, amount, sign int64) {
			if sums[id] == nil {
				sums[id] = &[4]int64{}
			}
			sums[id][line] += amount
			nets[id] += sign * amount
		}
		for _, x := range e.entries {
			switch {
			case x.Currency != currency:
			case x.to != "":
				count(x.PayerID, 2, x.Amount.Amount, 1)
				count(x.to, 3, x.Amount.Amount, -1)
			default:
				count(x.PayerID, 0, x.Amount.Amount, 1)
				for _, part := range x.parts {
					count(part.Who.ID, 1, part.Amount.Amount, -1)
				}
			}
		}
		people := make([]string, 0, len(nets))
		for id := range nets {
			people = append(people, id)
		}
		slices.SortFunc(people, func(a, b string) int {
			return cmp.Or(cmp.Compare(uint(e.person(a)), uint(e.person(b))), cmp.Compare(a, b))
		})
		for _, id := range people {
			balance := household.Balance{Who: e.who(id), Open: money.New(max(nets[id], -nets[id]), currency), Standing: household.IsEven}
			switch {
			case nets[id] > 0:
				balance.Standing = household.Owed
			case nets[id] < 0:
				balance.Standing = household.Owes
			}
			for i, sum := range sums[id] {
				if sum != 0 {
					balance.Lines = append(balance.Lines, household.Line{Kind: kinds[i], Amount: money.New(sum, currency)})
				}
			}
			balances = append(balances, balance)
		}
		byNet := func(a, b string) int { return cmp.Compare(nets[a], nets[b]) }
		for len(people) > 0 {
			from, to := slices.MinFunc(people, byNet), slices.MaxFunc(people, byNet)
			amount := min(-nets[from], nets[to])
			if amount <= 0 {
				break
			}
			nets[from], nets[to] = nets[from]+amount, nets[to]-amount
			debts = append(debts, household.Debt{ID: fmt.Sprintf("%s-%s-%s-%d", from, to, currency, len(e.entries)), From: e.who(from), To: e.who(to), Amount: money.New(amount, currency)})
		}
	}
	return balances, debts
}

// course is a month whose last day has the figures of the people: money in on the first and the
// fifth, and spending spread over the days.
func (e *example) course() *household.Course {
	days := exampleToday.Day()
	c := &household.Course{Kept: make([]money.Money, days), Missing: []string{"ISK"}}
	kept := make([]int64, days)
	add := func(who household.Who, income, spent int64) {
		part := household.CoursePart{Who: who, In: make([]money.Money, days), Out: make([]money.Money, days)}
		for i := range days {
			in, out := int64(0), spent*int64(i+1)/int64(days)
			if i >= len(c.Parts)*4 {
				in = income
			}
			part.In[i], part.Out[i] = money.New(in, "USD"), money.New(out, "USD")
			kept[i] += in - out
		}
		c.Parts = append(c.Parts, part)
	}
	amount := func(total *kernel.Total) int64 {
		if total == nil {
			return 0
		}
		return total.Amount.Amount
	}
	for _, p := range e.people {
		if p.Month.Spent != nil || p.Month.Income != nil {
			add(household.Who{ID: p.ID, Name: p.Name}, amount(p.Month.Income), amount(p.Month.Spent))
		}
	}
	add(household.Who{}, 0, 21_265)
	for i := range days {
		c.Days, c.Kept[i] = append(c.Days, exampleToday.AddDate(0, 0, i+1-days)), money.New(kept[i], "USD")
	}
	return c
}

// costs are how many there are, and the day of the first.
func (e *example) costs() (count int, since time.Time) {
	for _, x := range e.entries {
		if x.to == "" {
			if count++; count == 1 {
				since = x.Day
			}
		}
	}
	return count, since
}

func (e *example) Page(ctx context.Context, view household.View) (household.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	commits := design.Use(ctx).Commits // what the kernel would raise after a command
	e.refresh = func() { commits.Update(func(n uint64) uint64 { return n + 1 }) }
	shared, lost, usd := int64(7_725_000), []string{"ISK"}, func(amount int64) kernel.Total { return kernel.Total{Amount: money.New(amount, "USD")} }
	page := household.Page{Today: exampleToday, CanEdit: true, CanManage: true, CanSplit: len(e.people) > 1, Shared: usd(shared)}
	for _, p := range e.people {
		page.People = append(page.People, p.Person)
		shared += p.Worth.Amount.Amount
	}
	page.Worth = usd(shared)
	if e.person("sam") >= 0 {
		page.Worth.Missing = lost
	}
	unset := usd(21_265)
	page.Unassigned = &household.Unassigned{Count: 6, From: exampleToday.AddDate(0, 0, -7), To: exampleToday, Flow: household.Flow{Spent: &unset}}
	page.Course = e.course()
	page.Balances, page.Payments = e.settle()
	page.Opening = household.Opening{Case: household.Even, Count: len(page.Payments), LastSplit: exampleToday}
	if len(page.Payments) > 0 {
		page.Opening.Costs, page.Opening.Since = e.costs()
	}
	switch {
	case len(page.Payments) == 1:
		page.Opening.Case, page.Opening.Largest = household.One, page.Payments[0]
	case len(page.Payments) > 1:
		page.Opening.Case, page.Opening.Largest = household.Several, page.Payments[0]
	case len(e.people) == 1:
		page.Opening.Case, page.Opening.Name = household.Alone, e.people[0].Name
	}
	newest := slices.Clone(e.entries)
	slices.Reverse(newest)
	slices.SortStableFunc(newest, func(a, b exampleEntry) int { return b.Day.Compare(a.Day) })
	shown := min(max(view.History, 20), len(newest))
	page.Older = len(newest) - shown
	for _, x := range newest[:shown] {
		first := x.Day.AddDate(0, 0, 1-x.Day.Day())
		if n := len(page.History); n == 0 || !page.History[n-1].First.Equal(first) {
			page.History = append(page.History, household.Month{First: first})
		}
		month := &page.History[len(page.History)-1]
		month.Entries = append(month.Entries, e.entry(x))
	}
	return page, nil
}

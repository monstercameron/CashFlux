// SPDX-License-Identifier: MIT

package apphost_test

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// The plain model of what goals hold. It knows what was entered on which day, and plays all of it again from
// the first day whenever it is asked: day by day, the purchases of a day first and then the refunds. A purchase
// takes on its day, or when it is entered if that is later, and so does a refund. One euro is 1.25 dollars, and
// all amounts are such that nothing has to be rounded.

type plainPlace struct {
	account string
	amount  int64
}

type plainGoal struct {
	id, category, currency string
	places                 []plainPlace
}

// plainPart is what a purchase took in one place: amount and back in the currency of the place, paid in that
// of the purchase.
type plainPart struct {
	goal, place, category string
	amount, back, paid    int64
}

type plainEntry struct {
	id, account string
	categories  []string // of its lines, which are equally large
	amount      int64
	day         int
	out         bool   // left out of reports
	refunds     string // the purchase that it is linked to
	comesIn     bool
}

type plainBooks struct {
	today   int
	goals   []*plainGoal
	entries map[string]plainEntry
	taken   map[string][]plainPart
	booked  map[string]bool
}

func currencyOfPlace(account string) string {
	if account == "euro" {
		return "EUR"
	}
	return "USD"
}

func plainWorth(amount int64, from, to string) int64 {
	num, den := int64(1), int64(1)
	switch {
	case from == "EUR" && to == "USD":
		num, den = 5, 4
	case from == "USD" && to == "EUR":
		num, den = 4, 5
	}
	if amount*num%den != 0 {
		panic(fmt.Sprintf("the model would have to round %d %s", amount, from))
	}
	return amount * num / den
}

func (b *plainBooks) goal(id string) *plainGoal {
	return b.goals[slices.IndexFunc(b.goals, func(g *plainGoal) bool { return g.id == id })]
}

func (g *plainGoal) add(account string, amount int64) {
	i := slices.IndexFunc(g.places, func(p plainPlace) bool { return p.account == account })
	if i < 0 {
		g.places, i = append(g.places, plainPlace{account: account}), len(g.places)
	}
	if g.places[i].amount += amount; g.places[i].amount == 0 {
		g.places = slices.Delete(g.places, i, i+1)
	}
}

func (g *plainGoal) in(account string) int64 {
	for _, p := range g.places {
		if p.account == account {
			return p.amount
		}
	}
	return 0
}

func (g *plainGoal) has() int64 {
	sum := int64(0)
	for _, p := range g.places {
		sum += plainWorth(p.amount, currencyOfPlace(p.account), g.currency)
	}
	return sum
}

func (e plainEntry) spends(category string) int64 {
	sum := int64(0)
	for _, c := range e.categories {
		if c == category && !e.out && !e.comesIn {
			sum += e.amount / int64(len(e.categories))
		}
	}
	return sum
}

// draw takes an amount for a category out of the goals: in their order, and in each from the account that paid
// first.
func (b *plainBooks) draw(e plainEntry, category string, left int64) {
	money := currencyOfPlace(e.account)
	for _, g := range b.goals {
		if g.category != category {
			continue
		}
		places := slices.Clone(g.places)
		slices.SortStableFunc(places, func(x, y plainPlace) int {
			switch {
			case x.account == e.account && y.account != e.account:
				return -1
			case y.account == e.account && x.account != e.account:
				return 1
			}
			return 0
		})
		for _, p := range places {
			paid := min(left, plainWorth(p.amount, currencyOfPlace(p.account), money))
			if paid == 0 {
				continue
			}
			amount := plainWorth(paid, money, currencyOfPlace(p.account))
			g.add(p.account, -amount)
			b.taken[e.id] = append(b.taken[e.id], plainPart{goal: g.id, place: p.account, category: category, amount: amount, paid: paid})
			left -= paid
		}
	}
}

func (b *plainBooks) buy(e plainEntry) {
	b.booked[e.id] = true
	for _, category := range []string{"car", "trip"} {
		b.draw(e, category, e.spends(category))
	}
}

func (b *plainBooks) giveBack(id string) {
	for _, p := range b.taken[id] {
		b.goal(p.goal).add(p.place, p.amount-p.back)
	}
	delete(b.taken, id)
	delete(b.booked, id)
}

// refund brings what came back of a purchase to what its refunds of today are worth: what was taken last comes
// back first.
func (b *plainBooks) refund(id string) {
	e, exists := b.entries[id]
	if !exists || !b.booked[id] || e.out {
		return
	}
	came := int64(0)
	for _, r := range b.entries {
		if r.refunds == id && !r.out && r.day <= b.today {
			came += r.amount
		}
	}
	for _, category := range []string{"car", "trip"} {
		left := came * e.spends(category) / e.amount
		for i := len(b.taken[id]) - 1; i >= 0; i-- {
			p := &b.taken[id][i]
			if p.category != category {
				continue
			}
			mine := min(left, p.paid)
			left -= mine
			back := plainWorth(mine, currencyOfPlace(e.account), currencyOfPlace(p.place))
			g := b.goal(p.goal)
			if back >= p.back {
				if back > p.back {
					g.add(p.place, back-p.back)
				}
				p.back = back
				continue
			}
			// It takes that again: from where it went, and the rest from where it takes its money.
			again := p.back - back
			there := min(again, g.in(p.place))
			if there > 0 {
				g.add(p.place, -there)
			}
			p.back = back
			p.amount -= again - there
			lost := plainWorth(again-there, currencyOfPlace(p.place), currencyOfPlace(e.account))
			p.paid -= lost
			b.draw(e, category, lost)
		}
	}
}

func (b *plainBooks) until(day int) {
	for b.today < day {
		b.today++
		ids := slices.Sorted(maps.Keys(b.entries))
		for _, id := range ids {
			if e := b.entries[id]; !b.booked[id] && !e.comesIn && e.day <= b.today {
				b.buy(e)
			}
		}
		for _, id := range ids {
			b.refund(id)
		}
	}
}

// set enters an entry, or changes it.
func (b *plainBooks) set(e plainEntry) {
	was, exists := b.entries[e.id]
	b.entries[e.id] = e
	if e.comesIn {
		for _, id := range []string{was.refunds, e.refunds} {
			b.refund(id)
		}
		return
	}
	same := exists && was.account == e.account && (was.day <= b.today) == (e.day <= b.today)
	for _, category := range []string{"car", "trip"} {
		same = same && was.spends(category) == e.spends(category)
	}
	if !same {
		b.giveBack(e.id)
		if e.day <= b.today {
			b.buy(e)
		}
	}
	b.refund(e.id)
}

func (b *plainBooks) remove(id string) {
	e := b.entries[id]
	delete(b.entries, id)
	if e.comesIn {
		b.refund(e.refunds)
		return
	}
	b.giveBack(id)
	for other, r := range b.entries {
		if r.refunds == id {
			r.refunds = ""
			b.entries[other] = r
		}
	}
}

// plainStep is something that was done on a day. A step that is undone was never done.
type plainStep struct {
	day    int
	what   string
	do     func(*plainBooks)
	undone bool
}

func plainReplay(steps []plainStep, today int) *plainBooks {
	b := &plainBooks{entries: map[string]plainEntry{}, taken: map[string][]plainPart{}, booked: map[string]bool{}, goals: []*plainGoal{
		{id: "g1", category: "car", currency: "USD"}, {id: "g2", category: "car", currency: "EUR"},
		{id: "g3", category: "trip", currency: "USD"}, {id: "g4", currency: "USD"},
	}}
	for _, step := range steps {
		if !step.undone {
			b.until(step.day)
			step.do(b)
		}
	}
	b.until(today)
	return b
}

// randomFunds drives the app and the model.
type randomFunds struct {
	fundEnv
	rng      *rand.Rand
	seed     uint64
	first    time.Time
	today    int
	steps    []plainStep
	receipts []kernel.Receipt // of steps
	next     int
	refused  int
}

func (r *randomFunds) date(day int) time.Time { return r.first.AddDate(0, 0, day) }

func newRandomFunds(t *testing.T, seed uint64) *randomFunds {
	first := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	r := &randomFunds{fundEnv: fundEnv{newWriteTestEnv(t, first.Add(12*time.Hour))}, rng: rand.New(rand.NewPCG(seed, 511)), seed: seed, first: first}
	r.addAccount("checking", "Checking", domain.TypeChecking, 100_000_00)
	r.addAccount("savings", "Savings", domain.TypeSavings, 100_000_00)
	_, err := r.host.Settings.SetRate(r.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.25", Day: first}})
	r.ok(err)
	_, err = r.host.Accounts.Add(r.ctx, accounts.Draft{ID: "euro", Start: &accounts.Start{Amount: money.New(100_000_00, "EUR")},
		Details: accountedit.Details{Name: "Euro", Type: domain.TypeChecking, Currency: "EUR", OwnerID: domain.GroupOwnerID}})
	r.ok(err)
	for _, id := range []string{"car", "trip", "food"} {
		r.addCategory(id, id, categories.Spending)
	}
	for _, g := range plainReplay(nil, 0).goals {
		target := money.New(9000_00, g.currency)
		_, err := r.host.Goals.Add(r.ctx, goals.Draft{ID: g.id, Name: g.id, Measure: goals.Money, Currency: g.currency, Target: &target,
			OwnerID: goals.Shared, CategoryID: g.category, Day: time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)})
		r.ok(err)
	}
	_, err = r.host.Goals.SetOrder(r.ctx, []string{"g1", "g2", "g3", "g4"})
	r.ok(err)
	return r
}

// did notes a command that was carried out. One that the app refuses changes nothing.
func (r *randomFunds) did(what string, receipt kernel.Receipt, err error, do func(*plainBooks)) {
	r.t.Helper()
	if errors.Is(err, kernel.ErrInvalid) {
		r.refused++
		return
	}
	if err != nil {
		r.t.Fatalf("seed %d: %s: %v\n%s", r.seed, what, err, r.story())
	}
	// Nobody puts back what was undone before this.
	for len(r.steps) > 0 && r.steps[len(r.steps)-1].undone {
		r.steps, r.receipts = r.steps[:len(r.steps)-1], r.receipts[:len(r.receipts)-1]
	}
	r.steps, r.receipts = append(r.steps, plainStep{day: r.today, what: what, do: do}), append(r.receipts, receipt)
}

func (r *randomFunds) story() string {
	var out strings.Builder
	for _, s := range r.steps {
		fmt.Fprintf(&out, "  day %d: %s", s.day, s.what)
		if s.undone {
			out.WriteString(" (undone)")
		}
		out.WriteByte('\n')
	}
	return out.String() + fmt.Sprintf("  today is day %d\n", r.today)
}

func pick[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// amount is one that can be divided by two and changed into the other currency without rounding.
func (r *randomFunds) amount(account string, most int) int64 {
	return plainWorth(int64(1+r.rng.IntN(most))*40_00, "USD", currencyOfPlace(account))
}

func (r *randomFunds) add() {
	r.next++
	e := plainEntry{id: fmt.Sprintf("t%02d", (r.next*37)%100), account: pick(r.rng, []string{"checking", "checking", "savings", "euro"}),
		categories: []string{pick(r.rng, []string{"car", "car", "trip", "food"})}, day: r.today + r.rng.IntN(14) - 5, out: r.rng.IntN(12) == 0}
	e.amount, e.comesIn = r.amount(e.account, 12), r.rng.IntN(4) == 0
	amount := money.New(e.amount, currencyOfPlace(e.account))
	receipt, err := r.host.Transactions.Add(r.ctx, transactions.Draft{ID: e.id, AccountID: e.account, CategoryID: e.categories[0],
		Day: r.date(e.day), Amount: &amount, ComesIn: e.comesIn, MoneyBack: e.comesIn, LeftOut: e.out, Payee: "Shop " + e.id})
	r.did(fmt.Sprintf("add %+v", e), receipt, err, func(b *plainBooks) { b.set(e) })
}

func (r *randomFunds) edit(b *plainBooks, e plainEntry) {
	form, err := r.host.Transactions.Form(r.ctx, e.id, transactions.Seed{})
	r.ok(err)
	draft := form.Edit.Draft
	came := int64(0)
	for _, other := range b.entries {
		if other.refunds == e.id {
			came += other.amount
		}
	}
	switch r.rng.IntN(7) {
	case 0:
		draft.Note = fmt.Sprintf("note %d", r.rng.IntN(1000))
	case 1:
		draft.Payee = fmt.Sprintf("Shop %d", r.rng.IntN(1000))
	case 2:
		e.day = r.today + r.rng.IntN(14) - 5
		draft.Day = r.date(e.day)
	case 3:
		if e.refunds != "" {
			return // the link says how much it is for
		}
		e.amount = came + r.amount(e.account, 12)
	case 4:
		if len(e.categories) > 1 {
			return
		}
		e.categories = []string{pick(r.rng, []string{"car", "trip", "food"})}
		draft.CategoryID = e.categories[0]
	case 5:
		if e.account == "euro" {
			return
		}
		e.account = pick(r.rng, []string{"checking", "savings"})
		draft.AccountID = e.account
	case 6:
		e.out = !e.out
		draft.LeftOut = e.out
	}
	amount := money.New(e.amount, currencyOfPlace(e.account))
	draft.Amount = &amount
	receipt, err := r.host.Transactions.Edit(r.ctx, transactions.Edit{Draft: draft, Stamp: form.Edit.Stamp})
	r.did(fmt.Sprintf("edit to %+v", e), receipt, err, func(b *plainBooks) { b.set(e) })
}

func (r *randomFunds) split(e plainEntry) {
	if e.comesIn {
		return
	}
	split := transactions.Split{Ref: r.refOf(e.id)}
	if len(e.categories) > 1 {
		e.categories = e.categories[:1]
	} else {
		e.categories = []string{pick(r.rng, []string{"car", "trip"}), pick(r.rng, []string{"trip", "food"})}
		half := money.New(e.amount/2, currencyOfPlace(e.account))
		for i, category := range e.categories {
			split.Lines = append(split.Lines, transactions.SplitLine{ID: strconv.Itoa(i), CategoryID: category, Amount: &half})
		}
	}
	receipt, err := r.host.Transactions.Split(r.ctx, split)
	r.did(fmt.Sprintf("split %+v", e), receipt, err, func(b *plainBooks) { b.set(e) })
}

func (r *randomFunds) linkRefund(b *plainBooks, refund plainEntry) {
	if refund.refunds != "" {
		purchase := refund.refunds
		receipt, err := r.host.Transactions.Unlink(r.ctx, transactions.Link{Transaction: r.refOf(purchase), Kind: transactions.LinkRefund, RecordID: refund.id})
		refund.refunds = ""
		r.did(fmt.Sprintf("unlink %s from %s", refund.id, purchase), receipt, err, func(b *plainBooks) {
			b.entries[refund.id] = refund
			b.refund(purchase)
		})
		return
	}
	for _, id := range slices.Sorted(maps.Keys(b.entries)) {
		e, came := b.entries[id], refund.amount
		for _, other := range b.entries {
			if other.refunds == id {
				came += other.amount
			}
		}
		if e.comesIn || currencyOfPlace(e.account) != currencyOfPlace(refund.account) || came > e.amount || r.rng.IntN(3) == 0 {
			continue
		}
		receipt, err := r.host.Transactions.Link(r.ctx, transactions.Link{Transaction: r.refOf(id), Kind: transactions.LinkRefund, RecordID: refund.id})
		refund.refunds = id
		r.did(fmt.Sprintf("link %s to %s", refund.id, id), receipt, err, func(b *plainBooks) { b.set(refund) })
		return
	}
}

func (r *randomFunds) setAside() {
	r.next++
	id, goal, account := fmt.Sprintf("aside-%d", r.next), pick(r.rng, []string{"g1", "g2", "g3", "g4"}), pick(r.rng, []string{"checking", "savings", "euro"})
	amount := r.amount(account, 10)
	value := money.New(amount, currencyOfPlace(account))
	aside, err := r.host.Goals.SetAside(r.ctx, goals.SetAside{ID: id, GoalID: goal, AccountID: account, Amount: &value, Day: r.date(r.today)})
	r.did(fmt.Sprintf("set aside %v in %s for %s", value, account, goal), aside.Receipt, err, func(b *plainBooks) { b.goal(goal).add(account, amount) })
}

func (r *randomFunds) takeOut(b *plainBooks) {
	g := pick(r.rng, b.goals)
	if len(g.places) == 0 {
		return
	}
	r.next++
	place := pick(r.rng, g.places)
	amount := place.amount
	if r.rng.IntN(2) == 0 {
		amount = min(amount, r.amount(place.account, 4))
	}
	value := money.New(amount, currencyOfPlace(place.account))
	receipt, err := r.host.Goals.TakeOut(r.ctx, goals.TakeOut{ID: fmt.Sprintf("out-%d", r.next), GoalID: g.id, AccountID: place.account, Amount: &value})
	r.did(fmt.Sprintf("take %v in %s out of %s", value, place.account, g.id), receipt, err, func(b *plainBooks) { b.goal(g.id).add(place.account, -amount) })
}

// takeBack takes the last step back that stands, or puts back the last one that was undone.
func (r *randomFunds) takeBack(redo bool) {
	at := -1
	for i, s := range r.steps {
		if redo && s.undone {
			at = i
			break
		}
		if !redo && !s.undone {
			at = i
		}
	}
	if at < 0 {
		return
	}
	receipt, err := r.host.Kernel.Undo(r.ctx, r.receipts[at])
	if err != nil {
		r.t.Fatalf("seed %d: undo (again: %v) of %q: %v\n%s", r.seed, redo, r.steps[at].what, err, r.story())
	}
	r.receipts[at], r.steps[at].undone = receipt, !redo
}

func (r *randomFunds) step() {
	b := plainReplay(r.steps, r.today)
	entries := slices.Sorted(maps.Keys(b.entries))
	switch n := r.rng.IntN(100); {
	case n < 18 || len(entries) == 0:
		r.add()
	case n < 34:
		r.setAside()
	case n < 40:
		r.takeOut(b)
	case n < 58:
		r.edit(b, b.entries[pick(r.rng, entries)])
	case n < 63:
		r.split(b.entries[pick(r.rng, entries)])
	case n < 74:
		if refunds := slices.DeleteFunc(entries, func(id string) bool { return !b.entries[id].comesIn }); len(refunds) > 0 {
			r.linkRefund(b, b.entries[pick(r.rng, refunds)])
		}
	case n < 79:
		id := pick(r.rng, entries)
		receipt, err := r.host.Transactions.Remove(r.ctx, []transactions.Ref{r.refOf(id)})
		r.did("remove "+id, receipt, err, func(b *plainBooks) { b.remove(id) })
	case n < 86:
		r.takeBack(false)
	case n < 91:
		r.takeBack(true)
	default:
		r.today += 1 + r.rng.IntN(4)
		r.now = r.date(r.today).Add(12 * time.Hour)
	}
}

// compare looks at every page that says what a goal has.
func (r *randomFunds) compare() {
	r.t.Helper()
	b := plainReplay(r.steps, r.today)
	fail := func(page, goal string, got any, want int64) {
		r.t.Helper()
		r.t.Fatalf("seed %d: %s says that %s has %v, want %d\n%s", r.seed, page, goal, got, want, r.story())
	}
	page, err := r.host.Goals.Page(r.ctx, goals.View{})
	r.ok(err)
	rows := map[string]goals.Row{}
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			rows[row.ID] = row
		}
	}
	home, err := r.host.Dashboard.Page(r.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileGoals: {}}})
	r.ok(err)
	aside, funds := int64(0), int64(0)
	for _, g := range b.goals {
		want := money.New(g.has(), g.currency)
		if have := rows[g.id].Have; have == nil || *have != want {
			fail("Goals", g.id, have, want.Amount)
		}
		goal, err := r.host.Goals.Goal(r.ctx, g.id)
		r.ok(err)
		if goal.Have == nil || *goal.Have != want {
			fail("the goal", g.id, goal.Have, want.Amount)
		}
		if g.category != "" && goal.Monthly != nil {
			funds += plainMonth(*goal.Monthly)
		}
		for _, account := range []string{"checking", "savings", "euro"} {
			held := int64(0)
			for _, p := range goal.Places {
				if p.AccountID == account {
					held += p.Amount.Amount
				}
			}
			if held != g.in(account) {
				fail("the goal, in "+account+",", g.id, held, g.in(account))
			}
			aside += plainWorth(held, currencyOfPlace(account), "USD")
		}
		i := slices.IndexFunc(home.Tiles.Goals.Rows, func(row dashboard.GoalRow) bool { return row.ID == g.id })
		if i < 0 || home.Tiles.Goals.Rows[i].Saved != want {
			fail("Home", g.id, home.Tiles.Goals.Rows, want.Amount)
		}
		shown, err := r.host.Studio.Preview(r.ctx, studio.Draft{Kind: studio.Figure, Title: "Saved", Lines: []studio.Line{{Formula: "goal_" + g.id + "_coverage", Shown: studio.Amount}}}, studio.View{})
		r.ok(err)
		if got := shown.Lines[0].Value.Money.Amount; got != plainWorth(want.Amount, g.currency, "USD") && got != want.Amount {
			fail("Studio", g.id, got, want.Amount)
		}
	}
	for _, account := range []string{"checking", "savings", "euro"} {
		details, err := r.host.Accounts.Details(r.ctx, account, 30)
		r.ok(err)
		held := map[string]int64{}
		for _, a := range details.Aside {
			held[a.GoalID] += a.Amount.Amount
		}
		for _, g := range b.goals {
			if held[g.id] != g.in(account) {
				fail("Accounts, "+account+",", g.id, held[g.id], g.in(account))
			}
		}
	}
	if got := home.Spendable.Aside.Amount.Amount; got != aside {
		fail("You can spend", "every goal", got, aside)
	}
	from := time.Date(r.now.Year(), r.now.Month(), 1, 0, 0, 0, 0, time.UTC)
	month, err := r.host.Budgets.Page(r.ctx, budgets.View{From: from, To: from.AddDate(0, 1, -1)})
	r.ok(err)
	if got := month.Funds.Amount.Amount; got < funds-3 || got > funds+3 { // each amount is rounded by itself
		fail("Budgets, which asks for", "every fund", got, funds)
	}
}

// plainMonth is an amount in dollars, rounded.
func plainMonth(amount money.Money) int64 {
	if amount.Currency == "EUR" {
		return (amount.Amount*5 + 2) / 4
	}
	return amount.Amount
}

// TestWhatGoalsHoldRandom enters, changes, splits, links, removes and takes back purchases and refunds of several
// goals while days pass, and compares every page that says what a goal has with the plain model. Set
// CASHFLUX_GOAL_SEEDS to "from-to" for other households.
func TestWhatGoalsHoldRandom(t *testing.T) {
	t.Parallel()
	// Each of these fails when one of the rules is broken: the order of days, what is settled first, what a
	// refund that goes takes again, what comes back first, and Undo and Redo of a purchase that was removed.
	seeds := []uint64{12, 16, 19, 23, 35, 39, 49, 121, 136, 193}
	if asked := os.Getenv("CASHFLUX_GOAL_SEEDS"); asked != "" {
		var from, to uint64
		if _, err := fmt.Sscanf(asked, "%d-%d", &from, &to); err != nil {
			t.Fatal(err)
		}
		seeds = nil
		for seed := from; seed < to; seed++ {
			seeds = append(seeds, seed)
		}
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			r := newRandomFunds(t, seed)
			for range 60 {
				r.step()
				r.compare()
			}
			if done := len(r.steps); done < 15 || r.refused > done {
				t.Errorf("seed %d: %d steps, %d refused", seed, done, r.refused)
			}
		})
	}
}

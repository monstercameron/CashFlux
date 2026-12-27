// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestRandomBudgetsAgreeOnEveryPage makes households that pay a linked loan in parts and from two currencies, put
// money aside each month for a yearly bill, enter payments ahead and carry over what is left, on a random day of
// December. Some buy something in francs, for which there is no rate. It adds up its own list of payments, and
// holds Budgets, its earlier months, the year, finishing a month, Health and Notifications against that.
//
// CASHFLUX_BUDGETS_SEED and CASHFLUX_BUDGETS_SEEDS work as in TestRandomHouseholdsAddUp.
func TestRandomBudgetsAgreeOnEveryPage(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	seen := map[string]int{}
	first, count := number("CASHFLUX_BUDGETS_SEED", 1), number("CASHFLUX_BUDGETS_SEEDS", 60)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newMixedHome(t, seed).check(seen) })
	}
	// The households have what they are for, or this test would find nothing.
	for _, what := range []string{"over by what is set aside", "over by a transfer", "loan partly paid", "kept", "no rate", "judged last month", "judged last month by what was set aside", "carried over", "dated ahead"} {
		if !t.Failed() && count >= 60 && seen[what] == 0 {
			t.Errorf("no household had: %s", what)
		}
	}
}

// mixedHome is a household and the test's own books: what every budget has in each month from October to January,
// in cents of a dollar.
type mixedHome struct {
	t      *testing.T
	f      *kerneltest.Fixture
	random *rand.Rand
	seed   int
	today  time.Time
	francs bool
	loan   int64 // the monthly payment of the car
	budget map[string]domain.Budget
	spent  map[string]*[4]int64 // by category, up to today
	paid   [4]int64             // to the loan, up to today
	ahead  bool
}

const yearlyInsurance = 1200_00

func newMixedHome(t *testing.T, seed int) *mixedHome {
	h := &mixedHome{t: t, f: kerneltest.New(t), random: rand.New(rand.NewPCG(uint64(seed), 11)), seed: seed, francs: seed%3 == 0, budget: map[string]domain.Budget{}, spent: map[string]*[4]int64{}}
	h.today = in2026(time.December, 1+h.random.IntN(28))
	if h.random.IntN(4) == 0 {
		h.today = in2026(time.December, 1+h.random.IntN(3)) // Health still judges November
	}
	h.f.Clock.Set(h.today.Add(12 * time.Hour))
	if _, err := h.f.Do(t.Context(), kernel.Command{Name: "rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.FXRates = currency.Quotes(map[string]float64{"EUR": 1.25}) // exact for every amount of this test
		return kernel.PutSettings(tx, household)
	}}); err != nil {
		t.Fatal(err)
	}
	account := func(id, code string, kind domain.AccountType, class domain.AccountClass, opening int64) domain.Account {
		return domain.Account{ID: id, Name: id, Type: kind, Class: class, Currency: code, OwnerID: budgets.Shared, OpeningBalance: money.New(opening, code)}
	}
	h.loan = 100_00 * (1 + h.random.Int64N(8))
	car := account("car loan", "USD", domain.TypeLoan, domain.ClassLiability, -30_000_00)
	car.MinPayment, car.DueDayOfMonth = usd(h.loan), 15
	kerneltest.Seed(t, h.f, kernel.Accounts, account("checking", "USD", domain.TypeChecking, domain.ClassAsset, 90_000_00),
		account("euros", "EUR", domain.TypeChecking, domain.ClassAsset, 90_000_00), account("francs", "CHF", domain.TypeChecking, domain.ClassAsset, 90_000_00), car)
	for _, id := range []string{"food", "car", "insurance", "trips"} {
		h.spent[id] = &[4]int64{}
		code := "USD"
		if h.random.IntN(3) == 0 {
			code = "EUR"
		}
		b := domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly,
			Limit: money.New(100_00*(1+h.random.Int64N(12)), code), EffectiveFrom: in2026(time.October, 1)}
		if id == "insurance" {
			b.Limit.Amount = 100_00 * (1 + h.random.Int64N(3)) // so that what is set aside often decides
		}
		if h.random.IntN(2) == 0 {
			b.Rollover, b.RolloverStart = true, b.EffectiveFrom
		}
		h.budget[id] = b
		kerneltest.Seed(t, h.f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
		kerneltest.Seed(t, h.f, kernel.Budgets, b)
	}
	// The bill of the car begins with the first month: money for a day before a bill begins counts for its next one.
	kerneltest.Seed(t, h.f, kernel.Recurring,
		domain.Recurring{ID: "car-bill", Label: "Car payment", Amount: usd(-h.loan), Cadence: domain.CadenceMonthly, NextDue: in2026(time.October, 15), AccountID: "checking", CategoryID: "car", PaysAccountID: "car loan"},
		domain.Recurring{ID: "insurance-bill", Label: "Home insurance", Amount: usd(-yearlyInsurance), Cadence: domain.CadenceYearly, NextDue: in2026(time.November+12, 20), AccountID: "checking", CategoryID: "insurance", SmoothIntoBudgets: true})
	// September was paid, before any budget. Without it a late first payment is taken as an early one for November.
	kerneltest.Seed(t, h.f, kernel.Transactions,
		domain.Transaction{ID: "september", AccountID: "checking", TransferAccountID: "car loan", TransferGroupID: "september", Desc: "Car payment", Payee: "Car payment", Date: in2026(time.September, 10), Amount: usd(-h.loan)},
		domain.Transaction{ID: "september-in", AccountID: "car loan", TransferAccountID: "checking", TransferGroupID: "september", Desc: "Car payment", Payee: "Car payment", Date: in2026(time.September, 10), Amount: usd(h.loan)})
	for month := range 4 {
		h.pay(month)
	}
	return h
}

func monthOf(i int) time.Time { return in2026(time.October+time.Month(i), 1) }

// pay enters the payments of a month: what was bought, and the loan in one to three parts, which add up to the bill
// in October and November and to no more in December.
func (h *mixedHome) pay(month int) {
	day := func() time.Time { return monthOf(month).AddDate(0, 0, h.random.IntN(28)) }
	counts := func(at time.Time) bool {
		h.ahead = h.ahead || at.After(h.today)
		return !at.After(h.today)
	}
	id := 0
	enter := func(t domain.Transaction) {
		id++
		t.ID = fmt.Sprint(month, "-", id)
		kerneltest.Seed(h.t, h.f, kernel.Transactions, t)
	}
	for range 5 {
		category, amount, at := []string{"food", "car", "insurance", "trips"}[h.random.IntN(4)], 5_00*(1+h.random.Int64N(50)), day()
		account, code, worth := "checking", "USD", amount
		if h.random.IntN(3) == 0 {
			account, code, worth = "euros", "EUR", amount*5/4
		}
		enter(domain.Transaction{AccountID: account, CategoryID: category, Desc: "Shop", Payee: "Shop", Date: at, Amount: money.New(-amount, code)})
		if counts(at) {
			h.spent[category][month] += worth
		}
	}
	if month == 1 { // the yearly bill, which is paid from what each month puts aside
		if at := in2026(time.November, 20); counts(at) {
			enter(domain.Transaction{AccountID: "checking", CategoryID: "insurance", Desc: "Home insurance", Payee: "Home insurance", Date: at, Amount: usd(-yearlyInsurance)})
		}
	}
	if h.francs && month == 1 {
		enter(domain.Transaction{AccountID: "francs", CategoryID: "trips", Desc: "Chalet", Payee: "Chalet", Date: day(), Amount: money.New(-90_00, "CHF")})
	}
	if month == 3 {
		return
	}
	for left := h.loan; left > 0; {
		part, at := min(left, 20_00*(1+h.random.Int64N(h.loan/20_00))), day()
		left -= part
		if month == 2 && h.random.IntN(3) == 0 {
			continue // this part is not paid yet
		}
		from, code, sent := "checking", "USD", part
		if h.random.IntN(3) == 0 {
			from, code, sent = "euros", "EUR", part*4/5
		}
		group := fmt.Sprint("loan", month, "-", id)
		enter(domain.Transaction{AccountID: from, TransferAccountID: "car loan", TransferGroupID: group, Desc: "Car payment", Payee: "Car payment", Date: at, Amount: money.New(-sent, code)})
		enter(domain.Transaction{AccountID: "car loan", TransferAccountID: from, TransferGroupID: group, Desc: "Car payment", Payee: "Car payment", Date: at, Amount: usd(part)})
		if counts(at) {
			h.paid[month] += part
		}
	}
}

// figures are what the test's own books say of a budget in a month, in cents of a dollar.
type figures struct {
	limit, spent, paid, aside int64
	// known is false for the budget that has something in francs in that month or carries it on.
	known bool
}

func (f figures) gone() int64 { return f.spent + f.paid + f.aside }

func (h *mixedHome) figures(id string, month int) figures {
	b := h.budget[id]
	inDollars := func(m money.Money) int64 {
		if m.Currency == "EUR" {
			return m.Amount * 5 / 4
		}
		return m.Amount
	}
	out := figures{limit: inDollars(b.Limit), spent: h.spent[id][month], known: !(h.francs && id == "trips" && month == 1)}
	if id == "car" {
		out.paid = h.paid[month]
	}
	if id == "insurance" && month < 2 {
		out.aside = yearlyInsurance / 12
	}
	if b.Rollover && month > 0 {
		before := h.figures(id, month-1)
		out.limit += before.limit - before.gone()
		out.known = out.known && before.known
	}
	return out
}

func (h *mixedHome) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Errorf("seed %d, on %s: %s", h.seed, h.today.Format(time.DateOnly), fmt.Sprintf(format, args...))
}

// same compares an amount of a page, in dollars or euros, with one of the books.
func (h *mixedHome) same(what string, got money.Money, want int64) {
	h.t.Helper()
	if got.Currency == "EUR" {
		want = want * 4 / 5
	}
	if got.Amount != want {
		h.fail("%s: %v, want %d", what, got, want)
	}
}

func (h *mixedHome) check(seen map[string]int) {
	if err := checkIntegrity(h.t.Context(), h.f.Kernel, h.f.Today()); err != nil {
		h.fail("%v", err)
	}
	api := budgets.New(h.f.Kernel)
	for month := range 4 {
		page, err := api.Page(h.t.Context(), budgets.View{From: monthOf(month), To: monthOf(month+1).AddDate(0, 0, -1)})
		if err != nil {
			h.t.Fatalf("seed %d: %v", h.seed, err)
		}
		if len(page.Budgets) != len(h.budget) {
			h.fail("%d budgets in month %d", len(page.Budgets), month)
		}
		for _, line := range page.Budgets {
			h.line(line, month, seen)
		}
	}
	if h.ahead {
		seen["dated ahead"]++
	}
	h.earlier(api)
	h.year(api)
	h.closing(api)
	h.judged(seen)
}

func (h *mixedHome) line(l budgets.Line, month int, seen map[string]int) {
	name, want := fmt.Sprint(l.ID, " in ", monthOf(month).Month()), h.figures(l.ID, month)
	if !want.known {
		seen["no rate"]++
		if l.State != budgets.Unavailable || !slices.Equal(l.Missing, []string{"CHF"}) {
			h.fail("%s: %s without %v, want no figures for want of a rate for francs", name, l.State, l.Missing)
		}
		return
	}
	h.same(name+": spent", l.Spent, want.spent)
	h.same(name+": paid by transfer", l.PaidByTransfer, want.paid)
	h.same(name+": set aside", l.SetAside, want.aside)
	h.same(name+": gone", l.Gone(), want.gone())
	if month == 3 && h.budget[l.ID].Rollover && l.ID == "insurance" {
		want.limit -= yearlyInsurance / 12 // December puts its part aside before January begins.
	}
	h.same(name+": the limit", l.Limit, want.limit)
	if month == 3 {
		return // It has not begun.
	}
	h.same(name+": left", l.LeftAfterTransfer(), want.limit-want.gone())
	over := want.gone() > want.limit
	if (l.State == budgets.Over) != over || (l.Standing == budgets.OverLimit) != over {
		h.fail("%s: %s and %s, with %d gone of %d", name, l.State, l.Standing, want.gone(), want.limit)
	}
	if over && want.limit > 0 && l.Percent < 100 {
		h.fail("%s: over at %d%%", name, l.Percent)
	}
	if l.ID == "car" && month == 2 {
		h.same(name+": still to pay", l.BillsDue.Amount, h.loan-want.paid)
	}
	for what, had := range map[string]bool{
		"over by what is set aside": over && want.gone()-want.aside <= want.limit, "over by a transfer": over && want.gone()-want.paid <= want.limit,
		"loan partly paid": l.ID == "car" && want.paid > 0 && want.paid < h.loan, "carried over": month > 0 && h.budget[l.ID].Rollover,
	} {
		if had {
			seen[what]++
		}
	}
}

// earlier checks what a budget says of the months before the running one.
func (h *mixedHome) earlier(api budgets.API) {
	for id := range h.budget {
		why, err := api.Why(h.t.Context(), id, h.today)
		if err != nil {
			h.t.Fatalf("seed %d: %v", h.seed, err)
		}
		if before := h.figures(id, 1); why.Line.Previous != nil && before.known {
			h.same(id+": the month before", why.Line.Previous.Spent, before.gone())
		}
		for _, past := range why.Earlier {
			month := int(past.From.Month() - time.October)
			if want := h.figures(id, month); month >= 0 && want.known {
				h.same(fmt.Sprint(id, ": earlier, ", past.From.Month()), past.Spent, want.gone())
				h.same(fmt.Sprint(id, ": earlier, left in ", past.From.Month()), past.Left, want.limit-want.gone())
			}
		}
	}
}

func (h *mixedHome) year(api budgets.API) {
	year, err := api.Year(h.t.Context(), 2026, "")
	if err != nil {
		h.t.Fatalf("seed %d: %v", h.seed, err)
	}
	var all [3]int64
	for _, row := range year.Budgets {
		if h.francs && row.ID == "trips" {
			if !slices.Equal(row.Missing, []string{"CHF"}) {
				h.fail("trips in the year miss %v", row.Missing)
			}
			continue
		}
		for month := range all {
			gone := h.figures(row.ID, month).gone()
			all[month] += gone
			h.same(fmt.Sprint(row.ID, " in the year, ", monthOf(month).Month()), row.Months[9+month].Spent, gone)
		}
	}
	for month, gone := range all {
		h.same(fmt.Sprint("all budgets in the year, ", monthOf(month).Month()), year.Months[9+month].Spent, gone)
	}
	h.same("all budgets, the whole year", year.Spent, all[0]+all[1]+all[2])
}

// closing checks which budgets a month that is over ended with too much gone.
func (h *mixedHome) closing(api budgets.API) {
	for month := range 2 {
		closing, err := api.Closing(h.t.Context(), monthOf(month), "")
		if err != nil {
			h.t.Fatalf("seed %d: %v", h.seed, err)
		}
		var over []string
		for _, b := range closing.Over {
			over = append(over, b.ID)
			want := h.figures(b.ID, month)
			h.same(fmt.Sprint("finishing ", monthOf(month).Month(), ": ", b.ID), b.Amount, want.gone()-want.limit)
		}
		h.sameNames(fmt.Sprint("finishing ", monthOf(month).Month()), over, h.over(month))
	}
}

// over are the budgets of a month that more is gone of than they allow.
func (h *mixedHome) over(month int) (out []string) {
	for id := range h.budget {
		if f := h.figures(id, month); f.known && f.gone() > f.limit {
			out = append(out, id)
		}
	}
	return out
}

func (h *mixedHome) sameNames(what string, got, want []string) {
	h.t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		h.fail("%s: %v are over, want %v", what, got, want)
	}
}

// judged holds Health and Notifications against the books.
func (h *mixedHome) judged(seen map[string]int) {
	page, err := health.New(h.f.Kernel).Page(h.t.Context())
	if err != nil {
		h.t.Fatalf("seed %d: %v", h.seed, err)
	}
	if page.Budgets == nil {
		h.fail("Health says nothing of the budgets")
		return
	}
	month, known := int(page.Budgets.Month.Month()-time.October), 0
	if page.Budgets.Last {
		seen["judged last month"]++
		if f := h.figures("insurance", month); f.gone() > f.limit && f.gone()-f.aside <= f.limit {
			seen["judged last month by what was set aside"]++
		}
	}
	for id := range h.budget {
		if h.figures(id, month).known {
			known++
		}
	}
	var over []string
	for _, item := range page.Budgets.Over {
		over = append(over, item.ID)
	}
	h.sameNames("Health", over, h.over(month))
	if want := known - len(h.over(month)); page.Budgets.Count != known || page.Budgets.Kept != want {
		h.fail("Health: %d of %d budgets kept, want %d of %d", page.Budgets.Kept, page.Budgets.Count, want, known)
	}
	wins, err := notifications.New(h.f.Kernel).Wins(h.t.Context())
	if err != nil {
		h.t.Fatalf("seed %d: %v", h.seed, err)
	}
	kept, told := 0, 0
	for id := range h.budget {
		if f := h.figures(id, 1); f.known && f.gone() > 0 && f.gone() <= f.limit {
			kept++
		}
	}
	for _, win := range wins {
		if win.Kind == notifications.BudgetsKept {
			told = win.Count
			seen["kept"]++
		}
	}
	if told != kept {
		h.fail("Notifications: %d budgets kept in November, want %d", told, kept)
	}
}

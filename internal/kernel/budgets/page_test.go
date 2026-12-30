// SPDX-License-Identifier: MIT

package budgets_test

import (
	"bytes"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// recorded holds what the page showed for a fixed household when the results were last looked over.
//
//go:embed testdata/page.txt
var recorded string

// lived is a household with three months behind it: shared and personal budgets of several periods,
// one that carries over, a savings budget, tags, a split, a refund, bills, goals and euros.
func lived(t *testing.T) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	setRate(t, f, "EUR", 1.1)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	category := func(id, parent string, kind domain.CategoryKind, class domain.CategoryClass) domain.Category {
		return domain.Category{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], ParentID: parent, Kind: kind, CategoryClass: class}
	}
	kerneltest.Seed(t, f, kernel.Categories,
		category("food", "", domain.KindExpense, domain.ClassFlex), category("dining", "food", domain.KindExpense, domain.ClassFlex),
		category("home", "", domain.KindExpense, domain.ClassFixed), category("hobby", "", domain.KindExpense, domain.ClassFlex),
		category("car", "", domain.KindExpense, domain.ClassNonMonthly), category("gifts", "", domain.KindExpense, domain.ClassFlex),
		category("salary", "", domain.KindIncome, ""),
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "euros", Name: "Euros", Type: domain.TypeChecking, Currency: "EUR", OwnerID: budgets.Shared},
		domain.Account{ID: "savings", Name: "Rainy day", Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(25000)})
	budget := func(id, category, owner string, period domain.Period, limit money.Money) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: category, OwnerID: owner, Period: period, Limit: limit}
	}
	food := budget("food", "food", budgets.Shared, domain.PeriodMonthly, usd(60000))
	food.Rollover, food.RolloverStart = true, date(time.January, 1)
	home := budget("home", "home", budgets.Shared, domain.PeriodMonthly, usd(150000))
	hobby := budget("hobby", "hobby", "ana", domain.PeriodWeekly, money.New(4000, "EUR"))
	car := budget("car", "car", "ben", domain.PeriodYearly, usd(120000))
	pot := budget("pot", "gifts", budgets.Shared, domain.PeriodMonthly, usd(10000))
	pot.Direction = domain.DirectionSave
	later := budget("later", "gifts", budgets.Shared, domain.PeriodMonthly, usd(5000))
	later.EffectiveFrom = date(time.April, 1)
	kerneltest.Seed(t, f, kernel.Budgets, food, home, hobby, car, pot, later)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", CategoryID: "home", AccountID: "checking", Amount: usd(-120000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 1)},
		domain.Recurring{ID: "water", Label: "Water", CategoryID: "home", AccountID: "checking", Amount: usd(-4500), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 25)})
	var transactions []domain.Transaction
	for i, month := range []time.Month{time.January, time.February, time.March} {
		n := fmt.Sprint(i)
		pay := spend("pay"+n, "salary", date(month, 2), -420000)
		split := spend("mix"+n, "", date(month, 9), 9000)
		split.Splits = []domain.CategorySplit{{CategoryID: "dining", Amount: usd(-6000)}, {CategoryID: "gifts", Amount: usd(-3000)}}
		hobbies := spend("hobby"+n, "hobby", date(month, 16), 0)
		hobbies.Amount, hobbies.AccountID = money.New(-3333, "EUR"), "euros"
		transactions = append(transactions, pay, split, hobbies,
			spend("rent"+n, "home", date(month, 1), 120000), spend("food"+n, "food", date(month, 5), 31000+int64(i)*7001),
			spend("eat"+n, "dining", date(month, 12), 14000), spend("fuel"+n, "car", date(month, 14), 5000), spend("odd"+n, "", date(month, 17), 1234))
	}
	kerneltest.Seed(t, f, kernel.Transactions, transactions...)
	billsPaid(t, f)
	return f, budgets.New(f.Kernel)
}

func setRate(t *testing.T, f *kerneltest.Fixture, code string, rate float64) {
	t.Helper()
	change(t, f, func(s *settings.Settings) {
		s.BaseCurrency = "USD"
		if s.FXRates == nil {
			s.FXRates = currency.Quotes(map[string]float64{})
		}
		if s.FXRates[code] = currency.Quote(rate); rate == 0 {
			delete(s.FXRates, code)
		}
	})
}

func change(t *testing.T, f *kerneltest.Fixture, edit func(*settings.Settings)) {
	t.Helper()
	do(t, f, func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		edit(&household)
		return kernel.PutSettings(tx, household)
	})
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func page(t *testing.T, api budgets.API, view budgets.View) budgets.Page {
	t.Helper()
	got, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func monthView(month time.Month, member string) budgets.View {
	return budgets.View{From: date(month, 1), To: date(month+1, 0), MemberID: member}
}

func line(t *testing.T, p budgets.Page, id string) budgets.Line {
	t.Helper()
	for _, l := range p.Budgets {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("no budget %s on the page", id)
	return budgets.Line{}
}

// A budget can begin in the middle of a month, because its own periods are shorter. It is on the page from
// that month on, measured over a period that it had, and Home counts the same budgets.
func TestABudgetThatBeginsDuringTheMonthIsOnThePage(t *testing.T) {
	for _, c := range []struct {
		period budgets.Period
		begins int
	}{{budgets.Weekly, 22}, {budgets.EveryTwoWeeks, 22}, {budgets.TwiceAMonth, 16}, {budgets.Monthly, 1}} {
		t.Run(string(c.period), func(t *testing.T) {
			f, api := household(t)
			f.Clock.Set(date(time.March, 27))
			added := draft("travel", 72001)
			added.Period, added.Day = c.period, date(time.March, 27)
			if _, err := api.Add(t.Context(), added); err != nil {
				t.Fatal(err)
			}
			begins := stored(t, f, added.ID).EffectiveFrom
			if !begins.Equal(date(time.March, c.begins)) {
				t.Fatalf("it begins on %v", begins)
			}
			kerneltest.Seed(t, f, kernel.Transactions, spend("ticket", "travel", date(time.March, 27), 5000))
			on := func(month time.Month) (found *budgets.Line) {
				for _, l := range page(t, api, monthView(month, "")).Budgets {
					if l.ID == added.ID {
						found = &l
					}
				}
				return found
			}
			// In the month itself, and when somebody looks back at it.
			for _, today := range []time.Time{date(time.March, 27), date(time.May, 4)} {
				f.Clock.Set(today)
				if l := on(time.March); l == nil || !l.From.Equal(begins) || l.Spent != usd(5000) || l.Limit != usd(72001) {
					t.Errorf("on %s March has %+v, and it begins on %v", today.Format(time.DateOnly), l, begins)
				}
				if l := on(time.February); l != nil {
					t.Errorf("on %s February has a budget that begins in March: %+v", today.Format(time.DateOnly), l)
				}
				if on(time.April) == nil {
					t.Errorf("on %s April does not have it", today.Format(time.DateOnly))
				}
			}
		})
	}
}

func write(out *bytes.Buffer, p budgets.Page) {
	total := func(name string, v kernel.Total) { fmt.Fprintf(out, "  %-10s %v %v\n", name, v.Amount, v.Missing) }
	total("planned", p.Planned)
	total("spent", p.Spent)
	total("unbudgeted", p.Unbudgeted)
	total("income", p.Income)
	total("received", p.Received)
	total("carried in", p.CarriedIn)
	total("saved", p.Saved)
	total("funds", p.Funds)
	if p.Unassigned != nil {
		fmt.Fprintf(out, "  unassigned %v\n", *p.Unassigned)
	}
	if p.Pool != nil {
		fmt.Fprintf(out, "  pool       %v - %v = %v fixed %v irregular %v\n", p.Pool.Target, p.Pool.Spent, p.Pool.Left, p.Pool.Fixed, p.Pool.SetAside)
	}
	for _, l := range p.Budgets {
		fmt.Fprintf(out, "  %-6s %s..%s %s %d%%: %v + %v + %v = %v; spent %v left %v; bills %v free %v; a day %v; over by %v", l.ID,
			l.From.Format("01-02"), l.To.Format("01-02"), l.State, l.Percent, l.Base, l.CarriedIn, l.Raised, l.Limit, l.Spent, l.Left, l.BillsDue.Amount, l.Free, l.PerDay, l.ProjectedOver)
		if l.Previous != nil {
			fmt.Fprintf(out, "; before %v of %v", l.Previous.Spent, l.Previous.Limit)
		}
		out.WriteByte('\n')
	}
}

func TestPageMatchesRecordedResults(t *testing.T) {
	f, api := lived(t)
	change(t, f, func(s *settings.Settings) { s.FlexBudget = 90000 })
	var out bytes.Buffer
	for _, method := range []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex} {
		if _, err := api.SetMethod(t.Context(), method); err != nil {
			t.Fatal(err)
		}
		for _, month := range []time.Month{time.February, time.March, time.April} {
			for _, member := range []string{"", "ana"} {
				p := page(t, api, monthView(month, member))
				fmt.Fprintf(&out, "%s, %s (%s), member %q\n", method, month, p.Phase, member)
				write(&out, p)
			}
		}
	}
	got, expected := strings.Split(out.String(), "\n"), strings.Split(strings.ReplaceAll(recorded, "\r\n", "\n"), "\n")
	for i := range got {
		if i >= len(expected) || got[i] != expected[i] {
			t.Fatalf("line %d is\n%s\nrecorded in testdata/page.txt:\n%s\n\nall results:\n%s", i+1, got[i], expected[min(i, len(expected)-1)], out.String())
		}
	}
	if len(got) != len(expected) {
		t.Fatalf("%d lines, %d recorded", len(got), len(expected))
	}
}

// A budget for a quarter: 50.00 a month on the car since January, and fourteen days left with today.
// The records do not have the quarter before.
func TestABudgetForAQuarter(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "quarter", Name: "quarter", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodQuarterly, Limit: usd(30000)})
	got := line(t, page(t, api, monthView(time.March, "")), "quarter")
	if !got.From.Equal(date(time.January, 1)) || !got.To.Equal(date(time.March, 31)) || got.Limit != usd(30000) || got.Spent != usd(15000) ||
		got.Left != usd(15000) || got.Percent != 50 || got.PerDay != usd(1071) || got.ProjectedOver != usd(0) || got.Previous != nil {
		t.Errorf("in March %+v, before %+v", got, got.Previous)
	}
	got = line(t, page(t, api, monthView(time.April, "")), "quarter")
	if !got.From.Equal(date(time.April, 1)) || !got.To.Equal(date(time.June, 30)) || got.Spent != usd(0) || got.Left != usd(30000) || got.Previous == nil || got.Previous.Spent != usd(15000) {
		t.Errorf("in April %+v, before %+v", got, got.Previous)
	}
}

func TestTheLastDayOfAViewCounts(t *testing.T) {
	f, api := lived(t)
	before, day := page(t, api, monthView(time.March, "")), date(time.March, 17)
	if before.From != date(time.March, 1) || before.To != date(time.March, 31) || line(t, before, "food").To != date(time.March, 31) {
		t.Fatalf("March is %v to %v", before.From, before.To)
	}
	if p := page(t, api, budgets.View{}); p.From != before.From || p.To != before.To {
		t.Errorf("without days the view is %v to %v", p.From, p.To)
	}
	single := budgets.View{From: day, To: day}
	spent := page(t, api, single)
	kerneltest.Seed(t, f, kernel.Transactions, spend("that-day", "food", day, 700), spend("next-day", "food", day.AddDate(0, 0, 1), 90))
	after := page(t, api, single)
	if after.From != day || after.To != day || after.Phase != budgets.Past {
		t.Errorf("one day is %v to %v, %s", after.From, after.To, after.Phase)
	}
	if got := after.Spent.Amount.Amount - spent.Spent.Amount.Amount; got != 700 {
		t.Errorf("spent %d more on that day, want 700", got)
	}
	if p := page(t, api, budgets.View{From: date(time.March, 18), To: date(time.March, 18)}); p.Phase != budgets.Current {
		t.Errorf("a view that ends today is %s", p.Phase)
	}
}

func TestEveryLineAddsUp(t *testing.T) {
	f, api := lived(t)
	for _, raise := range []string{"food", "home", "car"} {
		b := form(t, api, raise, date(time.March, 10))
		if _, err := api.Raise(t.Context(), budgets.Raise{ID: raise, Stamp: b.Stamp, Day: date(time.March, 10), Amount: usd(1111)}); err != nil {
			t.Fatal(err)
		}
	}
	periods := []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly}
	seen := map[budgets.Period]bool{}
	for _, method := range []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex} {
		if _, err := api.SetMethod(t.Context(), method); err != nil {
			t.Fatal(err)
		}
		for _, period := range periods {
			for _, b := range kerneltest.All(t, f, kernel.Budgets) {
				b.Period = domain.Period(period)
				do(t, f, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Budgets, b) })
			}
			for _, month := range []time.Month{time.January, time.February, time.March, time.April} {
				for _, l := range page(t, api, monthView(month, "")).Budgets {
					if l.State == budgets.Unavailable {
						t.Fatalf("%s has no figures", l.ID)
					}
					if sum := l.Base.Amount + l.CarriedIn.Amount + l.Raised.Amount; sum != l.Limit.Amount {
						t.Errorf("%s %s %s %s: %d + %d + %d is not the limit %d", method, period, month, l.ID, l.Base.Amount, l.CarriedIn.Amount, l.Raised.Amount, l.Limit.Amount)
					}
					if l.Limit.Amount-l.Spent.Amount != l.Left.Amount {
						t.Errorf("%s %s %s %s: %v - %v is not %v", method, period, month, l.ID, l.Limit, l.Spent, l.Left)
					}
					seen[l.Period] = true
				}
			}
		}
	}
	if len(seen) != len(periods) {
		t.Fatalf("saw periods %v", seen)
	}
}

func TestPageNamesCurrenciesWithoutRate(t *testing.T) {
	f, api := lived(t)
	yen := spend("yen", "food", date(time.March, 4), 0)
	yen.Amount, yen.AccountID = money.New(-900, "JPY"), "JPY"
	stray := spend("stray", "", date(time.March, 4), 0)
	stray.Amount, stray.AccountID = money.New(-900, "SEK"), "SEK"
	bonus := spend("bonus", "salary", date(time.February, 20), 0)
	bonus.Amount, bonus.AccountID = money.New(50000, "CHF"), "CHF"
	for _, code := range []string{"JPY", "SEK", "CHF"} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: code, Name: code, Currency: code})
	}
	kerneltest.Seed(t, f, kernel.Transactions, yen, stray, bonus)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "club", Label: "Club", CategoryID: "home", AccountID: "checking", Amount: money.New(-2000, "GBP"), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 28)})
	p := page(t, api, budgets.View{})
	if food := line(t, p, "food"); food.State != budgets.Unavailable || !slices.Equal(food.Missing, []string{"JPY"}) {
		t.Errorf("food is %s, missing %v", food.State, food.Missing)
	}
	home := line(t, p, "home")
	if home.State == budgets.Unavailable || !slices.Equal(home.BillsDue.Missing, []string{"GBP"}) || home.BillsDue.Amount != usd(4500) {
		t.Errorf("home is %s with bills %+v", home.State, home.BillsDue)
	}
	if len(home.Bills) != 2 || home.Bills[1].Name != "Club" || home.Bills[1].Amount != money.New(2000, "GBP") {
		t.Errorf("home has bills %+v", home.Bills)
	}
	for _, check := range []struct {
		name string
		got  kernel.Total
		want string
	}{{"spent", p.Spent, "JPY"}, {"unbudgeted", p.Unbudgeted, "SEK"}, {"income", p.Income, "CHF"}} {
		if !slices.Equal(check.got.Missing, []string{check.want}) || check.got.Amount.IsZero() {
			t.Errorf("%s is %+v, want the rest and %s missing", check.name, check.got, check.want)
		}
	}
	if p.Unassigned != nil {
		t.Errorf("unassigned is %v although a part of the income is missing", *p.Unassigned)
	}
	setRate(t, f, "EUR", 0)
	p = page(t, api, budgets.View{})
	if hobby := line(t, p, "hobby"); !slices.Equal(hobby.Missing, []string{"EUR"}) || !slices.Contains(p.Planned.Missing, "EUR") {
		t.Errorf("hobby misses %v, the plan %v", hobby.Missing, p.Planned.Missing)
	}
}

func TestPageUnassigned(t *testing.T) {
	f, api := lived(t)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000,"budgetRolloverLeftover":true}`)
	p := page(t, api, budgets.View{})
	if p.CarriedIn.Amount.IsZero() || p.Income.Amount != usd(500000) || p.Unassigned == nil {
		t.Fatalf("carried in %v, income %v, unassigned %v", p.CarriedIn, p.Income, p.Unassigned)
	}
	if want := p.Income.Amount.Amount + p.CarriedIn.Amount.Amount - p.Planned.Amount.Amount - p.Saved.Amount.Amount; p.Unassigned.Amount != want {
		t.Errorf("unassigned is %v, want %d", *p.Unassigned, want)
	}
	if p.Saved.Amount != usd(35000) {
		t.Errorf("saved is %v, want the account's 250.00 and the budget's 100.00", p.Saved.Amount)
	}
	savePrefs(t, f, `{}`)
	kerneltest.Seed(t, f, kernel.Transactions, spend("x", "", date(time.May, 1), 1))
	if p := page(t, api, monthView(time.January, "")); p.Unassigned != nil {
		t.Errorf("unassigned is %v without an income", *p.Unassigned)
	}
}

func TestPageCountsSinkingFundsAndSetAsides(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "tyres", Name: "Tyres", OwnerID: budgets.Shared, IsSinkingFund: true, TargetAmount: usd(60000), CurrentAmount: usd(0), TargetDate: date(time.September, 18)},
		domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, AccountID: "savings", TargetAmount: usd(100000), CurrentAmount: usd(0)})
	bill := func(id, code string) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, CategoryID: "home", AccountID: "checking", Amount: money.New(-12000, code), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true, NextDue: date(time.October, 1)}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("insurance", "USD"), bill("dues", "GBP"), domain.Recurring{ID: "later", Label: "Later", CategoryID: "home", AccountID: "checking", Amount: money.New(-1, "GBP"), Cadence: domain.CadenceYearly, NextDue: date(time.October, 1)})
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	p := page(t, api, budgets.View{})
	if p.Funds.Amount != usd(8572) {
		t.Errorf("the sinking fund asks for %v, want 600.00 over the seven months from March to September", p.Funds.Amount)
	}
	if got := p.Savings; len(got) != 1 || got[0].GoalID != "trip" || got[0].Match == nil || *got[0].Match != usd(25000) || got[0].Matched {
		t.Errorf("savings are %+v", got)
	}
	want := []budgets.Bill{
		{RecurringID: "water", Name: "Water", Amount: usd(4500), Due: date(time.March, 25)},
		{RecurringID: "insurance", Name: "insurance", Amount: usd(1000), Due: date(time.October, 1), SetAside: true, Whole: usd(12000)},
		{RecurringID: "dues", Name: "dues", Amount: money.New(1000, "GBP"), Due: date(time.October, 1), SetAside: true, Whole: money.New(12000, "GBP")},
	}
	bills := line(t, p, "home").Bills
	slices.SortFunc(bills, func(a, b budgets.Bill) int { return -strings.Compare(a.RecurringID, b.RecurringID) })
	if !slices.Equal(bills, want) {
		t.Errorf("home has bills %+v, want %+v", bills, want)
	}
	if p.Pool == nil || len(p.Pool.Fixed) != 1 {
		t.Errorf("the pool is %+v", p.Pool)
	}
}

func TestPageCannotBeReadFromBrokenRecords(t *testing.T) {
	for _, table := range []string{"budgets", "accounts", "goals", "payeealiases", "transactions"} {
		f, api := lived(t)
		f.Unreadable("the page says that it cannot read a record")
		f.Store.Write(t, table, "broken", "not a record")
		_, pageErr := api.Page(t.Context(), budgets.View{})
		_, yearErr := api.Year(t.Context(), 2026, "")
		_, whyErr := api.Why(t.Context(), "food", time.Time{})
		if pageErr == nil && yearErr == nil && whyErr == nil {
			t.Errorf("%s: nothing was reported", table)
		}
	}
	f, api := lived(t)
	savePrefs(t, f, "{")
	if _, err := api.Page(t.Context(), budgets.View{}); err != nil {
		t.Errorf("broken preferences close the page: %v", err)
	}
}

func TestWhy(t *testing.T) {
	f, api := lived(t)
	shop := func(id string, day int, amount int64) domain.Transaction {
		tx := spend(id, "hobby", date(time.March, day), amount)
		tx.Payee = "Model Shop"
		return tx
	}
	kerneltest.Seed(t, f, kernel.Transactions, shop("s1", 16, 9000), shop("s2", 17, 2000), shop("s3", 21, 700))
	why, err := api.Why(t.Context(), "hobby", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if why.Line.State != budgets.Over || why.Reason != budgets.OneShop || why.Payments != 3 || !why.By.IsPositive() {
		t.Errorf("got %s, %s, %d payments, over by %v", why.Line.State, why.Reason, why.Payments, why.By)
	}
	if len(why.Shops) == 0 || why.Shops[0].Name != "Model Shop" || !why.Shops[0].Last.Equal(date(time.March, 17)) {
		t.Errorf("shops are %+v", why.Shops)
	}
	if !slices.Equal(why.TransactionIDs, []string{"s2", "hobby2", "s1"}) && !slices.Equal(why.TransactionIDs, []string{"s2", "s1", "hobby2"}) {
		t.Errorf("transactions are %v; the one of the 21st has not happened yet", why.TransactionIDs)
	}
	p := page(t, api, budgets.View{})
	if on := line(t, p, "hobby"); on.Spent != why.Line.Spent || on.Limit != why.Line.Limit {
		t.Errorf("the page has %v of %v, why has %v of %v", on.Spent, on.Limit, why.Line.Spent, why.Line.Limit)
	}
	if _, err := api.Why(t.Context(), "gone", time.Time{}); err == nil {
		t.Error("a budget that does not exist was explained")
	}
	setRate(t, f, "EUR", 0)
	if why, err := api.Why(t.Context(), "hobby", time.Time{}); err != nil || why.Line.State != budgets.Unavailable || why.Reason != budgets.NoReason {
		t.Errorf("without a rate: %+v, %v", why, err)
	}
}

func TestYear(t *testing.T) {
	f, api := lived(t)
	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if year.Ahead != 3 || len(year.Budgets) != 6 || len(year.LeftOut) != 0 || len(year.Missing) != 0 {
		t.Fatalf("ahead %d, %d budgets, left out %v, missing %v", year.Ahead, len(year.Budgets), year.LeftOut, year.Missing)
	}
	var planned, spent int64
	for m, month := range year.Months {
		planned, spent = planned+month.Planned.Amount, spent+month.Spent.Amount
		var rows int64
		for _, b := range year.Budgets {
			if !b.Saving {
				rows += b.Months[m].Planned.Amount
			}
		}
		if rows != month.Planned.Amount {
			t.Errorf("month %d: the budgets plan %d, the total is %v", m+1, rows, month.Planned)
		}
	}
	// Forty euros a week are $346.67 a month. Twelve of those are $0.04 more than the $4,160.00 of the year.
	if planned+year.Rest.Amount != year.Planned.Amount || year.Rest != usd(-4) || spent != year.Spent.Amount {
		t.Errorf("months add up to %d and %d and the rest is %v, the year to %v and %v", planned, spent, year.Rest, year.Planned, year.Spent)
	}
	if got := year.Months[3].Expected; got != usd(124500) {
		t.Errorf("April expects %v, want rent and water", got)
	}
	setRate(t, f, "EUR", 0)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "club", Label: "Club", CategoryID: "home", AccountID: "checking", Amount: money.New(-2000, "GBP"), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 28)})
	if year, err = api.Year(t.Context(), 2026, "ana"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(year.LeftOut, []string{"hobby"}) || !slices.Equal(year.Missing, []string{"GBP"}) {
		t.Errorf("left out %v, missing %v", year.LeftOut, year.Missing)
	}
}

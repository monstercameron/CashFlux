// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// small is a household with a checking account, a salary of 3,000.00 on the first of each month and
// a category for each budget it is given, named like the budget. Today is March 18.
func small(t *testing.T, list ...domain.Budget) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	setRate(t, f, "EUR", 2)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ben", Name: "Ben"}, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Currency: "USD"}, domain.Account{ID: "euros", Name: "Euros", Currency: "EUR"},
		domain.Account{ID: "jar", Name: "Jar", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome})
	for _, b := range list {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: b.ID, Name: b.ID, Kind: domain.KindExpense})
		b.Name, b.CategoryID = b.ID, b.ID
		if b.OwnerID == "" {
			b.OwnerID = budgets.Shared
		}
		if b.Period == "" {
			b.Period = domain.PeriodMonthly
		}
		kerneltest.Seed(t, f, kernel.Budgets, b)
	}
	for month := time.January; month <= time.March; month++ {
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("pay", month), "salary", date(month, 1), -300000))
	}
	return f, budgets.New(f.Kernel)
}

func limit(id string, amount int64) domain.Budget { return domain.Budget{ID: id, Limit: usd(amount)} }

func saving(id string, amount int64) domain.Budget {
	return domain.Budget{ID: id, Limit: usd(amount), Direction: domain.DirectionSave}
}

func due(id string, day time.Time, amount int64) domain.Recurring {
	return domain.Recurring{ID: "bill-" + id, Label: id, CategoryID: id, AccountID: "checking", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: day}
}

// putAside moves money to the jar, which is what a budget that saves up counts.
func putAside(t *testing.T, f *kerneltest.Fixture, category string, day time.Time, amount int64) {
	t.Helper()
	f.Broken("saving budget test seeds category on transfer", integrity.CheckTransferExtras)
	id := fmt.Sprintf("%s-%s", category, day.Format("01-02"))
	out, in := spend(id+"-out", category, day, amount), spend(id+"-in", category, day, -amount)
	out.TransferAccountID, out.TransferGroupID = "jar", id
	in.AccountID, in.TransferAccountID, in.TransferGroupID = "jar", "checking", id
	kerneltest.Seed(t, f, kernel.Transactions, out, in)
}

func total(amount int64) kernel.Total { return kernel.Total{Amount: usd(amount)} }

func TestStandings(t *testing.T) {
	f, api := small(t, limit("over", 10000), limit("bills", 10000), limit("heading", 10000), limit("near", 10000), limit("fine", 10000), limit("empty", 10000),
		limit("reserved", 10000), limit("untouched", 10000), saving("saving", 10000), saving("reached", 10000), domain.Budget{ID: "zloty", Limit: money.New(100, "PLN")})
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "over", date(3, 2), 13800), spend("2", "bills", date(3, 2), 7000), spend("3", "heading", date(3, 16), 3000), spend("3b", "heading", date(3, 17), 4000),
		spend("4", "near", date(3, 2), 8000), spend("5", "fine", date(3, 2), 1000), spend("6", "empty", date(3, 2), 10000), spend("7", "reserved", date(3, 2), 1000), spend("7b", "reserved", date(3, 3), 3000),
		spend("10", "fine", date(2, 3), 4000), spend("11", "over", date(2, 3), 10500))
	putAside(t, f, "saving", date(3, 2), 2500)
	putAside(t, f, "reached", date(3, 2), 12000)
	putAside(t, f, "saving", date(2, 3), 4000)
	kerneltest.Seed(t, f, kernel.Recurring, due("bills", date(3, 25), 4500), due("reserved", date(3, 28), 6000), due("untouched", date(3, 28), 10000), due("near", date(3, 2), 8000), due("empty", date(3, 2), 10000))
	billsPaid(t, f)
	type row struct {
		id       string
		standing budgets.Standing
		by       int64
		group    budgets.Group
	}
	for _, tt := range []struct {
		month time.Month
		want  []row
	}{
		{time.March, []row{
			{"over", budgets.OverLimit, 3800, budgets.NeedsLook}, {"bills", budgets.ShortForBills, 1500, budgets.NeedsLook}, {"heading", budgets.HeadingOver, 2098, budgets.NeedsLook},
			{"reserved", budgets.HeadingOver, 2913, budgets.NeedsLook}, {"near", budgets.NearlyUsed, 0, budgets.NeedsLook}, {"empty", budgets.UsedUp, 0, budgets.InOrder}, {"fine", budgets.Fine, 0, budgets.InOrder},
			{"untouched", budgets.ForBills, 0, budgets.InOrder}, {"reached", budgets.Reached, 0, budgets.SavingUp}, {"saving", budgets.StillSaving, 7500, budgets.SavingUp}, {"zloty", budgets.Unknown, 0, budgets.NoFigures}}},
		{time.February, []row{
			{"over", budgets.OverLimit, 500, budgets.NeedsLook}, {"bills", budgets.Ended, 0, budgets.InOrder}, {"empty", budgets.Ended, 0, budgets.InOrder}, {"fine", budgets.Ended, 0, budgets.InOrder},
			{"heading", budgets.Ended, 0, budgets.InOrder}, {"near", budgets.Ended, 0, budgets.InOrder}, {"reserved", budgets.Ended, 0, budgets.InOrder}, {"untouched", budgets.Ended, 0, budgets.InOrder},
			{"reached", budgets.FellShort, 10000, budgets.SavingUp}, {"saving", budgets.FellShort, 6000, budgets.SavingUp}, {"zloty", budgets.Unknown, 0, budgets.NoFigures}}},
		{time.April, []row{
			{"bills", budgets.Planned, 0, budgets.InOrder}, {"empty", budgets.Planned, 0, budgets.InOrder}, {"fine", budgets.Planned, 0, budgets.InOrder}, {"heading", budgets.Planned, 0, budgets.InOrder},
			{"near", budgets.Planned, 0, budgets.InOrder}, {"over", budgets.Planned, 0, budgets.InOrder}, {"reserved", budgets.Planned, 0, budgets.InOrder}, {"untouched", budgets.Planned, 0, budgets.InOrder},
			{"reached", budgets.Planned, 0, budgets.SavingUp}, {"saving", budgets.Planned, 0, budgets.SavingUp}, {"zloty", budgets.Unknown, 0, budgets.NoFigures}}},
	} {
		p := page(t, api, monthView(tt.month, ""))
		var got []row
		for _, l := range p.Budgets {
			got = append(got, row{l.ID, l.Standing, l.By.Amount, l.Group()})
			current := tt.month == time.March
			if l.Days != date(tt.month+1, 0).Day() || current != (l.Day == 18 && l.DaysLeft == 13 && l.Elapsed == 58) || !current && l.Day+l.DaysLeft+l.Elapsed != 0 {
				t.Errorf("%s in %s: day %d of %d, %d left, %d%%", l.ID, tt.month, l.Day, l.Days, l.DaysLeft, l.Elapsed)
			}
			if want := form(t, api, l.ID, date(3, 1)).Stamp; l.Stamp != want {
				t.Errorf("%s has stamp %q, want %q", l.ID, l.Stamp, want)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\ngot  %v\nwant %v", tt.month, got, tt.want)
		}
	}
}

func TestOpenings(t *testing.T) {
	weekly, yearly := limit("week", 7000), limit("year", 365000)
	weekly.Period, yearly.Period = domain.PeriodWeekly, domain.PeriodYearly
	euros := domain.Budget{ID: "euros", Limit: money.New(5000, "EUR")}
	for _, tt := range []struct {
		name    string
		budgets []domain.Budget
		spent   map[string]int64 // on March 2
		aside   int64            // for budget a
		month   time.Month
		prefs   string
		edit    func(*settings.Settings)
		want    budgets.Opening
	}{
		{name: "no budgets", want: budgets.Opening{Case: budgets.NoBudgets}},
		{name: "fine", budgets: []domain.Budget{limit("a", 10000), limit("b", 5000)}, spent: map[string]int64{"a": 2000},
			want: budgets.Opening{Case: budgets.AllFine, Left: total(13000)}},
		{name: "one over", budgets: []domain.Budget{limit("a", 10000), limit("b", 5000)}, spent: map[string]int64{"a": 13800},
			want: budgets.Opening{Case: budgets.OneOver, Count: 1, BudgetID: "a", Budget: "a", Amount: total(3800), Left: total(5000)}},
		{name: "one over in its own currency", budgets: []domain.Budget{euros}, spent: map[string]int64{"euros": 11000},
			want: budgets.Opening{Case: budgets.OneOver, Count: 1, BudgetID: "euros", Budget: "euros", Amount: kernel.Total{Amount: money.New(500, "EUR")}}},
		{name: "two over", budgets: []domain.Budget{limit("a", 1000), euros, limit("c", 100)}, spent: map[string]int64{"a": 1100, "euros": 11000},
			want: budgets.Opening{Case: budgets.ManyOver, Count: 2, Amount: total(1100), Left: total(100)}},
		{name: "nothing left", budgets: []domain.Budget{limit("a", 1000)}, spent: map[string]int64{"a": 1000}, want: budgets.Opening{Case: budgets.NothingLeft}},
		{name: "only saving", budgets: []domain.Budget{saving("a", 1000), saving("b", 500)}, aside: 250,
			want: budgets.Opening{Case: budgets.OnlySaving, Amount: total(250), Of: total(1500)}},
		// Sunday March 15 to 21 has 70.00, then a week and the three days to the 31st.
		{name: "weeks in a month", budgets: []domain.Budget{weekly}, want: budgets.Opening{Case: budgets.AllFine, Left: total(7000 + 7000 + 3000)}},
		// 3,650.00 are left for the 289 days from March 18 on, 14 of them in view.
		{name: "a part of a year", budgets: []domain.Budget{yearly}, want: budgets.Opening{Case: budgets.AllFine, Left: total(17682)}},
		{name: "a past month", budgets: []domain.Budget{limit("a", 10000), limit("b", 500), weekly}, month: time.February,
			want: budgets.Opening{Case: budgets.PastFine, Amount: total(10500 + 4*7000)}},
		{name: "a past month of a year", budgets: []domain.Budget{yearly}, month: time.February, want: budgets.Opening{Case: budgets.PastFine, Amount: total(30417)}},
		{name: "next month", budgets: []domain.Budget{limit("a", 200000), saving("s", 5000)}, month: time.April,
			want: budgets.Opening{Case: budgets.NextFits, Amount: total(205000), Of: total(300000)}},
		{name: "next month too much", budgets: []domain.Budget{limit("a", 310000)}, month: time.April,
			want: budgets.Opening{Case: budgets.NextOver, Amount: total(10000), Of: total(300000)}},
		{name: "next month without income", budgets: []domain.Budget{limit("a", 310000)}, month: time.April, prefs: `{"budgetIncomeMode":"fixed"}`,
			want: budgets.Opening{Case: budgets.NextPlain, Basis: budgets.FixedIncome, Amount: total(310000)}},
		{name: "a rate is missing", budgets: []domain.Budget{limit("a", 1000), {ID: "z", Limit: money.New(1, "PLN")}},
			want: budgets.Opening{Case: budgets.AllFine, Left: kernel.Total{Amount: usd(1000), Missing: []string{"PLN"}}}},
		{name: "all rates are missing", budgets: []domain.Budget{{ID: "z", Limit: money.New(1, "PLN")}},
			want: budgets.Opening{Case: budgets.NoRates, Left: kernel.Total{Amount: usd(0), Missing: []string{"PLN"}}}},
		{name: "flex", budgets: []domain.Budget{limit("a", 1000)}, spent: map[string]int64{"a": 300}, edit: func(s *settings.Settings) { s.FlexBudget = 5000 },
			want: budgets.Opening{Case: budgets.FlexLeft, Amount: total(4700)}},
		{name: "flex over", budgets: []domain.Budget{limit("a", 1000)}, spent: map[string]int64{"a": 5300}, edit: func(s *settings.Settings) { s.FlexBudget = 5000 },
			want: budgets.Opening{Case: budgets.FlexOver, Amount: total(300)}},
		{name: "flex without an amount", budgets: []domain.Budget{limit("a", 1000)}, spent: map[string]int64{"a": 5300}, edit: func(*settings.Settings) {},
			want: budgets.Opening{Case: budgets.FlexUnset}},
		{name: "average of paychecks", budgets: []domain.Budget{limit("a", 1000)}, prefs: `{"budgetIncomeMode":"paychecks","budgetIncomeAvgMonths":3}`,
			want: budgets.Opening{Case: budgets.AllFine, Left: total(1000), Basis: budgets.Paychecks, Months: 2}}, // the records begin in January
		{name: "a set amount from before there were kinds", budgets: []domain.Budget{limit("a", 1000)}, prefs: `{"monthlyIncomeMinor":100000}`,
			want: budgets.Opening{Case: budgets.AllFine, Left: total(1000), Basis: budgets.FixedIncome}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := small(t, tt.budgets...)
			for id, amount := range tt.spent {
				kerneltest.Seed(t, f, kernel.Transactions, spend("spent-"+id, id, date(3, 2), amount))
			}
			if tt.aside != 0 {
				putAside(t, f, "a", date(3, 2), tt.aside)
			}
			if tt.prefs != "" {
				savePrefs(t, f, tt.prefs)
			}
			if tt.edit != nil {
				change(t, f, func(s *settings.Settings) { s.BudgetMethodology = string(budgets.Flex); tt.edit(s) })
			}
			if tt.month == 0 {
				tt.month = time.March
			}
			if tt.want.Basis == "" {
				tt.want.Basis, tt.want.Months = budgets.AllIncome, 1
			}
			for _, v := range []*kernel.Total{&tt.want.Amount, &tt.want.Left, &tt.want.Of} {
				if v.Amount.Currency == "" {
					v.Amount = usd(0)
				}
			}
			if got := page(t, api, monthView(tt.month, "")).Opening; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// What the other budgets allow does not count money twice that is carried into the next week.
func TestOpeningCountsCarriedMoneyOnce(t *testing.T) {
	weekly := limit("week", 7000)
	weekly.Period, weekly.Rollover, weekly.RolloverStart = domain.PeriodWeekly, true, date(3, 8)
	_, api := small(t, weekly)
	if got := page(t, api, budgets.View{}).Opening.Left; got.Amount != usd(7000+7000+7000+3000) {
		t.Errorf("left %v", got)
	}
}

func TestConcerns(t *testing.T) {
	seen := func(p budgets.Page) (out []string) {
		for _, c := range p.Concerns {
			out = append(out, fmt.Sprintf("%s %s %d %d %d %d %s %v", c.Kind, c.Budget, c.Amount.Amount, c.Count, c.DaysLeft, c.Hundredths, c.Day.Format("01-02"), c.Missing))
		}
		return out
	}
	expect := func(t *testing.T, p budgets.Page, want ...string) {
		t.Helper()
		if got := seen(p); !slices.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
	none := "01-01"
	t.Run("budgets", func(t *testing.T) {
		f, api := small(t, limit("food", 10000), limit("rent", 10000), limit("fun", 10000), domain.Budget{ID: "z", Limit: money.New(1, "PLN")})
		expect(t, page(t, api, budgets.View{}), "rate  0 1 0 0 "+none+" [PLN]")
		kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 2), 13800), spend("2", "fun", date(3, 17), 7000), spend("3", "rent", date(3, 2), 7000))
		kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(3, 25), 4500))
		expect(t, page(t, api, budgets.View{}), "over food 3800 0 13 0 03-31 []", "bills rent 1500 0 13 0 03-25 []", "rate  0 1 0 0 "+none+" [PLN]")
		f.Clock.Set(date(3, 31).Add(20 * time.Hour))
		if got := seen(page(t, api, budgets.View{})); got[0] != "over-last food 3800 0 0 0 03-31 []" {
			t.Errorf("on the last day: %q", got)
		}
		f.Clock.Set(date(4, 2))
		expect(t, page(t, api, monthView(3, "")), "over-past food 3800 0 0 0 03-31 []", "rate  0 1 0 0 "+none+" [PLN]")
		kerneltest.Seed(t, f, kernel.Transactions, spend("4", "fun", date(3, 18), 3100))
		expect(t, page(t, api, monthView(3, "")), "many  3900 2 0 0 "+none+" []", "rate  0 1 0 0 "+none+" [PLN]")
	})
	t.Run("pace", func(t *testing.T) {
		f, api := small(t, limit("fun", 10000))
		kerneltest.Seed(t, f, kernel.Transactions, spend("2", "fun", date(3, 17), 3000), spend("2b", "fun", date(3, 17), 4000))
		expect(t, page(t, api, budgets.View{})) // one day is no pace, however many payments it has
		kerneltest.Seed(t, f, kernel.Transactions, spend("2b", "fun", date(3, 16), 4000))
		expect(t, page(t, api, budgets.View{}), "pace fun 2098 0 13 0 03-31 []")
	})
	t.Run("future over", func(t *testing.T) {
		// In a future month a carried-over budget that is already over says "over", not "over-past" (R2-S2-N11).
		f, api := small(t, domain.Budget{ID: "carry", Name: "carry", CategoryID: "carry", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000), Rollover: true, RolloverStart: date(3, 1)})
		kerneltest.Seed(t, f, kernel.Transactions, spend("over-mar", "carry", date(3, 2), 28000))
		if got := seen(page(t, api, monthView(4, ""))); len(got) == 0 || !strings.HasPrefix(got[0], "over carry ") {
			t.Errorf("future month over concern: %q, want prefix %q", got, "over carry ")
		}
	})
	t.Run("plan", func(t *testing.T) {
		_, api := small(t, limit("all", 300100))
		expect(t, page(t, api, monthView(4, "")), "plan  100 0 0 0 "+none+" []")
		// February brought 3,000.00, and March has as well.
		expect(t, page(t, api, budgets.View{}), "plan  100 0 0 0 "+none+" []")
	})
	t.Run("income", func(t *testing.T) {
		f, api := small(t, limit("all", 400000), saving("s", 1000))
		savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000}`)
		// 3,000.00 came in for 4,010.00, with what is saved up. AdjustAll lowers both: less by 25.19%.
		expect(t, page(t, api, budgets.View{}), "income  200000 0 0 -2519 "+none+" []")
		f.Clock.Set(date(3, 14))
		expect(t, page(t, api, budgets.View{}))
		f.Clock.Set(date(3, 18))
		do(t, f, func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "payMarch")
			return err
		})
		expect(t, page(t, api, budgets.View{}), "income  500000 0 0 0 "+none+" []")
	})
	t.Run("funds", func(t *testing.T) {
		f, api := small(t, limit("all", 299000))
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "tyres", Name: "Tyres", OwnerID: budgets.Shared, IsSinkingFund: true, TargetAmount: usd(60000), CurrentAmount: usd(0), TargetDate: date(9, 18)})
		// 600.00 in seven months, March to September, are 85.72 a month, and 10.00 are left.
		expect(t, page(t, api, budgets.View{}), "funds  7572 0 0 0 "+none+" []")
	})
	t.Run("leftover", func(t *testing.T) {
		f, api := small(t, limit("food", 10000))
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "pot", Name: "Pot", Currency: "USD", OpeningBalance: usd(100000)})
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, AccountID: "pot", TargetAmount: usd(60000), CurrentAmount: usd(0)})
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, BudgetIDs: []string{"food"}, GoalID: "trip"}); err != nil {
			t.Fatal(err)
		}
		expect(t, page(t, api, budgets.View{}), "leftover  10000 0 0 0 02-01 []")
		expect(t, page(t, api, monthView(4, "")))
	})
}

func TestPageKnowsWhoLooks(t *testing.T) {
	mine := limit("mine", 1000)
	mine.OwnerID = "ana"
	f, api := small(t, mine, limit("ours", 1000))
	p := page(t, api, budgets.View{})
	if !p.CanEdit || !p.Today.Equal(date(3, 18)) || !slices.Equal(p.Members, []budgets.Choice{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}}) {
		t.Errorf("can edit %t, today %s, members %v", p.CanEdit, p.Today, p.Members)
	}
	if line(t, p, "mine").OwnerName != "Ana" || line(t, p, "ours").OwnerName != "" {
		t.Errorf("owners %q and %q", line(t, p, "mine").OwnerName, line(t, p, "ours").OwnerName)
	}
	f.Identity.Become(domain.RoleViewer)
	if page(t, api, budgets.View{}).CanEdit {
		t.Error("somebody who only looks can edit")
	}
}

func TestWhyTellsTheRest(t *testing.T) {
	food := limit("food", 10000)
	food.TrackedTags = []string{"treat"}
	f, api := small(t, food, limit("other", 100))
	for month := time.January; month <= time.March; month++ {
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("f", month), "food", date(month, 5), 1000*int64(month)))
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "a", Name: "Archived", Archived: true, TargetAmount: usd(100), BudgetIDs: []string{"food"}},
		domain.Goal{ID: "b", Name: "Picnic", TargetAmount: usd(100), BudgetIDs: []string{"food"}}, domain.Goal{ID: "c", Name: "Party", TargetAmount: usd(100), BudgetIDs: []string{"food"}})
	about := func(id, budget string, status domain.TaskStatus) domain.Task {
		return domain.Task{ID: id, Title: id, RelatedType: domain.RelatedBudget, RelatedID: budget, Status: status}
	}
	kerneltest.Seed(t, f, kernel.Tasks, about("1", "food", domain.StatusOpen), about("2", "food", domain.StatusDone), about("3", "other", domain.StatusOpen))
	why := func(day time.Time) budgets.Why {
		t.Helper()
		got, err := api.Why(t.Context(), "food", day)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := why(time.Time{})
	if !slices.Equal(got.Counts, []string{"food", "treat"}) || got.OpenTasks != 1 || got.Goal == nil || got.Goal.Name != "Picnic" || !got.CanRelease {
		t.Errorf("counts %v, %d to-dos, goal %v, can release %t", got.Counts, got.OpenTasks, got.Goal, got.CanRelease)
	}
	if got.Form.Name != "food" || got.Form.Amount != usd(10000) || got.Form.Stamp != got.Line.Stamp {
		t.Errorf("form %+v", got.Form)
	}
	want := []budgets.PastPeriod{
		{From: date(2, 1), To: date(2, 28), Limit: usd(10000), Spent: usd(2000), Left: usd(8000)},
		{From: date(1, 1), To: date(1, 31), Limit: usd(10000), Spent: usd(1000), Left: usd(9000)},
	}
	if !reflect.DeepEqual(got.Earlier, want) {
		t.Errorf("earlier %+v, want %+v", got.Earlier, want)
	}
	if wantAvg := usd(1500); got.EarlierAverage == nil || *got.EarlierAverage != wantAvg {
		t.Errorf("earlier average %v, want %v", got.EarlierAverage, wantAvg)
	}
	if past := why(date(2, 10)); past.CanRelease || len(past.Earlier) != 1 {
		t.Errorf("in February: can release %t, earlier %+v", past.CanRelease, past.Earlier)
	}
	do(t, f, func(tx *kernel.Tx) error {
		b, err := kernel.Require(tx, kernel.Budgets, "food")
		if err != nil {
			return err
		}
		b.LinkedGoalID, b.EffectiveFrom = "c", date(2, 1)
		return kernel.Put(tx, kernel.Budgets, b)
	})
	if got := why(time.Time{}); got.Goal.Name != "Party" || len(got.Earlier) != 1 {
		t.Errorf("goal %v, earlier %+v", got.Goal, got.Earlier)
	}
	f.Identity.Become(domain.RoleViewer)
	if why(time.Time{}).CanRelease {
		t.Error("somebody who only looks can lower it")
	}
}

func TestABudgetIsCalledLikeItsCategory(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c", Name: "Travel", Kind: domain.KindExpense})
	for id, d := range map[string]budgets.Draft{"Travel": {CategoryIDs: []string{"c", "food"}}, "Books": {NewCategory: " Books "}, "Food & fun": {CategoryIDs: []string{"food"}, Name: "Food & fun"}} {
		d.ID, d.OwnerID, d.Period, d.Amount = id, budgets.Shared, budgets.Weekly, usd(500)
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		if got := stored(t, f, id).Name; got != id {
			t.Errorf("%s is called %q", id, got)
		}
	}
}

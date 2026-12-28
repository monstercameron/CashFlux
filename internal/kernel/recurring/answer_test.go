// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

func pageOf(t *testing.T, api API, view View) Page {
	t.Helper()
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func called(id, name string, amount money.Money, due time.Time) domain.Recurring {
	r := bill(id, due)
	r.Label, r.Amount = name, amount
	return r
}

func TestOpeningPicksTheSentence(t *testing.T) {
	broke := func(t *testing.T, f *kerneltest.Fixture) {
		kerneltest.Seed(t, f, kernel.Transactions, spend("shop", "Shop", day(3, 1), usd(-1000)))
	}
	have := func(minor int64) func(*testing.T, *kerneltest.Fixture) {
		return func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(minor)))
		}
	}
	for _, tt := range []struct {
		name  string
		start func(*testing.T, *kerneltest.Fixture)
		keep  int64
		items []domain.Recurring
		want  Opening
	}{
		{"nothing", have(100), 0, nil, Opening{Case: CaseNothingDue, Low: Balance{Day: day(3, 18), Amount: usd(100)}}},
		{"overdrawn", broke, 0, nil, Opening{Case: CaseRunsOut, Low: Balance{Day: day(3, 18), Amount: usd(-1000)}, Short: Balance{Day: day(3, 18), Amount: usd(1000)}}},
		{"enough", have(100000), 0, []domain.Recurring{called("gym", "Gym", usd(-3000), day(3, 20))},
			Opening{Case: CaseEnough, Low: Balance{Day: day(3, 20), Amount: usd(97000)}, LowAfter: "Gym"}},
		{"tight", have(4000), 0, []domain.Recurring{called("gym", "Gym", usd(-3000), day(3, 20)), called("small", "Small", usd(-1), day(3, 20))},
			Opening{Case: CaseTight, Low: Balance{Day: day(3, 20), Amount: usd(999)}, LowAfter: "Gym"}},
		{"under", have(4000), 1000, []domain.Recurring{called("gym", "Gym", usd(-3500), day(3, 20))},
			Opening{Case: CaseUnderKeep, Low: Balance{Day: day(3, 20), Amount: usd(500)}, LowAfter: "Gym"}},
		{"short and shorter", have(4000), 0, []domain.Recurring{called("late", "Late", usd(-1000), day(3, 10)), called("gym", "Gym", usd(-3500), day(3, 20)), called("tv", "TV", usd(-100), day(3, 22))},
			Opening{Case: CaseRunsOut, Late: 1, Low: Balance{Day: day(4, 10), Amount: usd(-1600)}, LowAfter: "Late", Short: Balance{Day: day(3, 20), Amount: usd(500)}, ShortAfter: "Gym"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := setup(t, tt.items...)
			tt.start(t, f)
			if _, err := api.SetKeep(t.Context(), usd(tt.keep)); err != nil {
				t.Fatal(err)
			}
			tt.want.Until, tt.want.Keep = day(4, 17), usd(tt.keep)
			got := pageOf(t, api, View{}).Opening
			if got.Missing != nil || fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
	f, api := setup(t)
	for _, id := range []string{"chk", "eur"} {
		mustDo(t, f, func(tx *kernel.Tx) error {
			account, err := kernel.Require(tx, kernel.Accounts, id)
			if err != nil {
				return err
			}
			account.Archived = true
			return kernel.Put(tx, kernel.Accounts, account)
		})
	}
	if got := pageOf(t, api, View{}); got.Opening.Case != CaseNoCash || !got.Empty || got.CanSearch {
		t.Errorf("without an account: %+v", got)
	}
}

// Whatever a household has: what the page says about the days ahead comes from the one forecast.
func TestWhatIsAheadAddsUp(t *testing.T) {
	cadences := domain.Cadences()
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 0))
		var items []domain.Recurring
		for i := range r.IntN(9) {
			one := called(fmt.Sprint("r", i), fmt.Sprint("Item ", i), money.New(int64(r.IntN(200000)-150001), []string{"USD", "USD", "USD", "EUR"}[r.IntN(4)]), day(3, 18).AddDate(0, 0, r.IntN(80)-40))
			one.Cadence, one.Autopay, one.Paused, one.AccountID = cadences[r.IntN(len(cadences))], r.IntN(4) == 0, r.IntN(6) == 0, []string{"chk", "eur", "car", ""}[r.IntN(4)]
			items = append(items, one)
		}
		f, api := setup(t, items...)
		for i := range r.IntN(5) {
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", i), "Something", day(3, 18).AddDate(0, 0, r.IntN(40)-20), usd(int64(r.IntN(400000)-100001))))
		}
		page := pageOf(t, api, View{From: day(3, 1), To: day(4, 30)})
		paying, count, rows := int64(0), 0, 0
		balance := map[time.Time]money.Money{}
		for _, d := range page.Forecast.Days {
			balance[d.Day] = d.Amount
		}
		for at, s := range page.Ahead {
			count, paying, rows = count+s.Count, paying+s.ToPay.Amount.Amount, rows+len(s.Dues)
			for i, d := range s.Dues {
				if d.Day.After(s.To) || d.State != Overdue && d.Day.Before(s.From) || (d.State == Overdue) != (s.Kind == StretchLate) {
					t.Fatalf("seed %d: %+v is in the stretch from %v to %v", seed, d, s.From, s.To)
				}
				last := i+1 == len(s.Dues) || !s.Dues[i+1].Day.Equal(d.Day)
				if want := last && d.State != Overdue; (d.Left != nil) != want || want && *d.Left != balance[d.Day] {
					t.Fatalf("seed %d: %v is left after %+v, want %v", seed, d.Left, d, balance[d.Day])
				}
			}
			if s.Kind == StretchUntilIncome && (page.Ahead[at+1].Kind != StretchAfterIncome || !page.Ahead[at+1].From.Equal(s.To) || !page.Ahead[at+1].Dues[0].Day.Equal(s.To)) {
				t.Fatalf("seed %d: the income of %v does not start the next stretch", seed, s.To)
			}
		}
		if rows != len(page.Forecast.Events)+len(page.Forecast.OutsideCash) || paying != page.Forecast.Out.Amount.Amount {
			t.Fatalf("seed %d: %d rows that come to %d, but the forecast has %d and %v", seed, rows, paying, len(page.Forecast.Events), page.Forecast.Out.Amount)
		}
		var listed []Due
		for i, d := range page.Agenda.ByDay {
			if !d.Day.Equal(day(3, 1).AddDate(0, 0, i)) || (d.Balance != nil) != !d.Day.Before(day(3, 18)) {
				t.Fatalf("seed %d: %+v at %d", seed, d, i)
			}
			listed = append(listed, d.Dues...)
		}
		if len(page.Agenda.ByDay) != 61 || fmt.Sprint(listed) != fmt.Sprint(page.Agenda.Dues) {
			t.Fatalf("seed %d: the days have other dues than the agenda", seed)
		}
		grouped := [2]int64{}
		for _, g := range page.Groups {
			for i, item := range g.Items {
				if i > 0 && item.Year.Abs().Amount > g.Items[i-1].Year.Abs().Amount {
					t.Fatalf("seed %d: %s comes after a smaller one", seed, item.Name)
				}
			}
			switch g.Kind {
			case Paused, Cancelled:
			case Income:
				grouped[0] += g.Year.Amount.Amount
			default:
				grouped[1] += g.Year.Amount.Amount
			}
		}
		if grouped != [2]int64{page.In.Year.Amount.Amount, page.Out.Year.Amount.Amount} {
			t.Fatalf("seed %d: the groups come to %v, the page says %v and %v", seed, grouped, page.In.Year.Amount, page.Out.Year.Amount)
		}
	}
}

func TestTheRowsSayHowToPay(t *testing.T) {
	posts := called("posts", "Posts", usd(-100), day(3, 12))
	posts.Autopost = true
	auto, euro, nowhere, later := called("auto", "Auto", usd(-100), day(3, 20)), called("euro", "Euro", money.New(-100, "EUR"), day(3, 20)), called("nowhere", "Nowhere", usd(-100), day(3, 20)), called("later", "Later", usd(-100), day(3, 26))
	auto.Autopay, nowhere.AccountID = true, ""
	week := called("week", "Week", usd(-100), day(3, 25))
	pay := called("pay", "Pay", usd(5000), day(3, 21))
	behind := called("behind", "Behind", usd(-700), day(3, 3))
	behind.Cadence = domain.CadenceWeekly
	f, api := setup(t, posts, auto, euro, nowhere, later, week, pay, behind)
	mustDo(t, f, func(tx *kernel.Tx) error {
		loan, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		loan.DueDayOfMonth = 22
		return kernel.Put(tx, kernel.Accounts, loan)
	})
	kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(900000)), spend("trip", "Trip", day(3, 24), usd(-50)))
	want := map[string]string{"Posts": "now true", "Auto": "now false", "Euro": "ask true", "Nowhere": "ask true", "Later": "now false", "Week": "now true",
		"Pay": "now false", "Behind": "now true", "Car Loan": "transfer true", "Trip": " false"}
	seen := map[string]bool{}
	for _, s := range pageOf(t, api, View{}).Ahead {
		for _, d := range s.Dues {
			if seen[d.Name] {
				continue
			}
			seen[d.Name] = true
			if got := fmt.Sprint(d.Way, " ", d.Ask); got != want[d.Name] {
				t.Errorf("%s: %q, want %q", d.Name, got, want[d.Name])
			}
			if d.Name == "Behind" && d.Missed != 2 {
				t.Errorf("%d more are open", d.Missed)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("listed %v", seen)
	}
}

func TestNoBalanceWithoutARate(t *testing.T) {
	_, api := lived(t)
	page := pageOf(t, api, View{})
	for _, s := range page.Ahead {
		for _, d := range s.Dues {
			if d.Left != nil && !d.Day.Before(day(3, 22)) {
				t.Errorf("%s leaves %v, although the yen of March 22 are not counted", d.Name, d.Left)
			}
		}
	}
	if !slices.Equal(page.Opening.Missing, []string{"JPY"}) || !page.CanSearch || page.Empty || page.WeekStart != time.Sunday {
		t.Errorf("%+v, search %t, empty %t, week from %s", page.Opening, page.CanSearch, page.Empty, page.WeekStart)
	}
}

func TestFiltersOnlyNarrowTheLists(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(5000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
	all := pageOf(t, api, View{From: day(3, 1), To: day(3, 31)})
	for _, tt := range []struct {
		view View
		want string
	}{
		{View{Kind: Income}, "Paycheck"},
		{View{Kind: DebtPayment}, "Car payment, Visa"},
		{View{AccountID: "card"}, "Visa"},
		{View{AccountID: "car"}, "Car payment"},
		{View{BudgetID: "fun"}, "Gym membership"},
		{View{BudgetID: NoBudget, Kind: Subscription}, "Magazine, Month-end club, Tokyo Cloud"},
		{View{Search: " FUN "}, "Gym membership"},
		{View{Search: "journal"}, "Le Journal"},
		{View{Search: "nothing like it"}, ""},
	} {
		tt.view.From, tt.view.To = day(3, 1), day(3, 31)
		page := pageOf(t, api, tt.view)
		var got []string
		for _, g := range page.Groups {
			for _, item := range g.Items {
				got = append(got, item.Name)
			}
		}
		slices.Sort(got)
		if strings.Join(got, ", ") != tt.want {
			t.Errorf("%+v: %v, want %s", tt.view, got, tt.want)
		}
		for _, s := range page.Ahead {
			for _, d := range s.Dues {
				if d.Left != nil || !slices.Contains(got, d.Name) {
					t.Errorf("%+v: %s is listed, with %v left", tt.view, d.Name, d.Left)
				}
			}
			if len(s.Dues) == 0 {
				t.Errorf("%+v: an empty stretch %s", tt.view, s.Kind)
			}
		}
		for _, d := range page.Agenda.Dues {
			if !slices.Contains(got, d.Name) {
				t.Errorf("%+v: %s is in the agenda", tt.view, d.Name)
			}
		}
		if fmt.Sprint(page.Opening, page.In, page.Out, len(page.Items)) != fmt.Sprint(all.Opening, all.In, all.Out, len(all.Items)) {
			t.Errorf("%+v changed the answer", tt.view)
		}
	}
	// What is entered for later pays no item: it is income or nothing, and no budget knows it.
	kerneltest.Seed(t, f, kernel.Transactions, spend("refund", "Refund", day(3, 29), usd(700)))
	for _, tt := range []struct {
		view View
		want bool
	}{{View{Kind: Income}, true}, {View{Kind: Commitment}, false}, {View{BudgetID: NoBudget}, false}, {View{AccountID: "chk"}, true}, {View{Search: "refu"}, true}} {
		found := false
		for _, s := range pageOf(t, api, tt.view).Ahead {
			found = found || slices.ContainsFunc(s.Dues, func(d Due) bool { return d.Name == "Refund" })
		}
		if found != tt.want {
			t.Errorf("%+v: the refund is listed: %t", tt.view, found)
		}
	}
}

func TestNeeds(t *testing.T) {
	f, api := setup(t, called("rent", "Rent", usd(-9000), day(4, 1)), called("gym", "Gym Plus", usd(-3000), day(3, 25)))
	kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(8000)),
		spend("g1", "Gym Plus", day(3, 1), usd(-10)), spend("g2", "Gym Plus", day(3, 10), usd(-20)))
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: "gym plus", CancelledOn: day(1, 3)})
	got := pageOf(t, api, View{}).Needs
	want := []Need{{Kind: AccountShort, ID: "chk", Name: "Checking", Cause: "Rent", Amount: kernel.Total{Amount: usd(1030)}, Day: day(4, 1)},
		{Kind: ChargingAgain, ID: "gym", Name: "gym plus", Amount: kernel.Total{Amount: usd(30)}, Day: day(1, 3)}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if again, err := api.Item(t.Context(), "gym"); err != nil || again.Charging == nil || again.Charging.Count != 2 || again.Bill != nil {
		t.Errorf("the gym: %+v, %v", again, err)
	}
}

func TestNeedsReportsOverdrawnPayingAccountFirst(t *testing.T) {
	// R7-14-5: Joint Checking is -$1,820 with a late gym bill ($50), while another account runs short.
	f, api := setup(t, called("gym", "Gym", usd(-50_00), day(3, 3)))
	second := domain.Account{
		ID: "sav", Name: "Backup", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(10_00),
	}
	idleOver := domain.Account{
		ID: "idle", Name: "Idle Overdrawn", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(-500_00),
	}
	kerneltest.Seed(t, f, kernel.Accounts, second, idleOver)
	kerneltest.Seed(t, f, kernel.Transactions, spend("over", "Overdraft", day(3, 1), usd(-1_820_00)))
	rent := called("rent", "Rent", usd(-200_00), day(3, 25))
	rent.AccountID = "sav"
	paycheck := called("pay", "Pay", usd(500_00), day(3, 25))
	paycheck.AccountID = "idle"
	kerneltest.Seed(t, f, kernel.Recurring, rent, paycheck)

	got := pageOf(t, api, View{}).Needs
	want := []Need{
		{Kind: AccountOverdrawn, ID: "chk", Name: "Checking", Amount: kernel.Total{Amount: usd(1_820_00)}, Day: day(3, 18)},
		{Kind: AccountShort, ID: "sav", Name: "Backup", Cause: "Rent", Amount: kernel.Total{Amount: usd(190_00)}, Day: day(3, 25)},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestItem(t *testing.T) {
	f, api := lived(t)
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 10), Amount: usd(3140)}); err != nil {
		t.Fatal(err)
	}
	gym, err := api.Item(t.Context(), bills.RecurringBill("gym"))
	if err != nil {
		t.Fatal(err)
	}
	if gym.ID != "gym" || gym.Category != "Fun" || gym.Bill == nil || !gym.Bill.Day.Equal(day(4, 10)) || len(gym.Ahead) != 3 || !gym.Ahead[2].Day.Equal(day(6, 10)) {
		t.Errorf("ahead: %+v", gym)
	}
	if len(gym.Past) != 2 || gym.Past[0].TransactionID == "" || *gym.Past[0].Paid != usd(-3140) || *gym.Past[0].Over != usd(140) || !gym.Past[0].PaidOn.Equal(day(3, 18)) || gym.Past[1].TransactionID != "gym1" || gym.Past[1].Over != nil || gym.Past[0].Matched || !gym.Past[1].Matched {
		t.Errorf("paid: %+v", gym.Past)
	}
	if !gym.Since.Equal(day(2, 10)) || *gym.Lowest != usd(3000) || gym.Payments != 2 {
		t.Errorf("since %v, lowest %v, payments %d", gym.Since, gym.Lowest, gym.Payments)
	}
	visa, err := api.Item(t.Context(), "card")
	if err != nil || !visa.Minimum || visa.Bill == nil || !visa.Bill.Day.Equal(day(4, 5)) || visa.Bill.Way != PayTransfer || len(visa.Ahead) != 3 {
		t.Errorf("the card: %+v, %v", visa, err)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Goals, domain.Goal{ID: "save", Name: "For the tax", TargetAmount: usd(120001), CurrentAmount: usd(0), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Custom: map[string]any{smoothing.GoalCustomKey: "tax"}})
	})
	tax, err := api.Item(t.Context(), "tax")
	if err != nil || len(tax.Ahead) != 3 || !tax.Ahead[2].Day.Equal(time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC)) || len(tax.Past) != 0 || tax.Payments != 0 || tax.Lowest != nil || tax.GoalID != "save" || tax.Goal != "For the tax" {
		t.Errorf("the tax: %+v, %v", tax, err)
	}
	late, err := api.Item(t.Context(), "old")
	if err != nil || late.Bill != nil {
		t.Errorf("a paused item has a bill: %+v, %v", late.Bill, err)
	}
	if _, err := api.Item(t.Context(), "nobody"); err == nil {
		t.Error("found an item that does not exist")
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, recurringreview.DecisionsKey, "[")
	})
	if _, err := api.Item(t.Context(), "gym"); err != nil {
		t.Errorf("decisions that nobody can read close the item: %v", err)
	}
	_, api = setup(t, bill("rent", day(1, 10)))
	rent, err := api.Item(t.Context(), "rent")
	if err != nil || rent.Bill == nil || rent.Bill.State != Overdue || !rent.Bill.Day.Equal(day(1, 10)) || rent.Bill.Missed != 2 || !rent.Ahead[0].Day.Equal(day(4, 10)) {
		t.Errorf("behind: %+v, %v", rent, err)
	}
	if coming := rent.Coming(); len(coming) != 4 || !coming[0].Day.Equal(day(1, 10)) || !coming[1].Day.Equal(day(4, 10)) {
		t.Errorf("the payment that is late does not come first: %+v", coming)
	}
	if coming := gym.Coming(); len(coming) != 3 || !coming[0].Day.Equal(day(4, 10)) {
		t.Errorf("without a late payment: %+v", coming)
	}
}

func TestPayingAnotherAmountDayAndAccount(t *testing.T) {
	f, api := setup(t, called("power", "Power", usd(-9000), day(3, 10)), called("yen", "Cloud", money.New(-990, "JPY"), day(3, 12)), called("pay", "Pay", usd(100000), day(3, 13)))
	for _, tt := range []struct {
		payment Payment
		want    domain.Transaction
	}{
		{Payment{ID: "power", Due: day(3, 10), Amount: usd(9640), On: day(3, 9), Note: "for the 10th"}, domain.Transaction{Amount: usd(-9640), Date: day(3, 9), AccountID: "chk", Note: "for the 10th"}},
		{Payment{ID: "yen", Due: day(3, 12), Amount: money.New(610, "EUR"), AccountID: "eur", On: day(3, 12), Note: "not needed"}, domain.Transaction{Amount: money.New(-610, "EUR"), Date: day(3, 12), AccountID: "eur"}},
		{Payment{ID: "pay", Due: day(3, 13), Amount: usd(99000)}, domain.Transaction{Amount: usd(99000), Date: day(3, 18), AccountID: "chk"}},
	} {
		paid, err := api.Pay(t.Context(), tt.payment)
		if err != nil || paid.Already {
			t.Fatalf("%+v: %v", tt.payment, err)
		}
		rows := booked(t, f)
		got := rows[slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.Amount == tt.want.Amount })]
		if !got.Date.Equal(tt.want.Date) || got.AccountID != tt.want.AccountID || got.Note != tt.want.Note {
			t.Errorf("booked %+v, want %+v", got, tt.want)
		}
	}
	if got := item(t, f, "power"); got.Amount != usd(-9000) || got.AccountID != "chk" || !got.NextDue.Equal(day(4, 10)) {
		t.Errorf("the item changed to %+v", got)
	}
	for code, payment := range map[string]Payment{
		ProblemAmount:   {ID: "power", Due: day(4, 10), Amount: usd(-1)},
		ProblemCurrency: {ID: "power", Due: day(4, 10), Amount: money.New(100, "EUR")},
		ProblemAccount:  {ID: "power", Due: day(4, 10), AccountID: "gone"},
	} {
		_, err := api.Pay(t.Context(), payment)
		refused(t, err, code)
	}
}

func TestSeveralArePaidWithOneUndo(t *testing.T) {
	f, api := setup(t, called("a", "A", usd(-1), day(3, 10)), called("b", "B", usd(-1), day(3, 11)))
	receipt, err := api.MarkAllPaid(t.Context(), Bill{bills.RecurringBill("a"), day(3, 10)}, Bill{bills.RecurringBill("b"), day(3, 11)})
	if err != nil {
		t.Fatal(err)
	}
	if got := pageOf(t, api, View{}).Opening.Late; got != 0 || len(booked(t, f)) != 0 {
		t.Errorf("%d are late, %d booked", got, len(booked(t, f)))
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := pageOf(t, api, View{}).Opening.Late; got != 2 {
		t.Errorf("%d are late after undo", got)
	}
}

func TestSetKeep(t *testing.T) {
	_, api := setup(t)
	for _, tt := range []struct {
		amount, want money.Money
	}{{usd(50000), usd(50000)}, {money.New(100, "EUR"), usd(125)}, {usd(0), usd(0)}} {
		if _, err := api.SetKeep(t.Context(), tt.amount); err != nil {
			t.Fatal(err)
		}
		if got := pageOf(t, api, View{}).Opening.Keep; got != tt.want {
			t.Errorf("%v is kept, want %v", got, tt.want)
		}
	}
	_, err := api.SetKeep(t.Context(), usd(-1))
	refused(t, err, ProblemAmount)
	_, err = api.SetKeep(t.Context(), money.New(1, "JPY"))
	refused(t, err, ProblemRate)
}

func TestTrackingAgainWhatWasCancelled(t *testing.T) {
	_, api := setup(t)
	for id, add := range map[string]func(string) error{
		"added": func(id string) error {
			d := draft(id)
			d.Name = "Netflix"
			_, err := api.Add(t.Context(), d)
			return err
		},
		"tracked": func(id string) error {
			_, err := api.Track(t.Context(), Charge{ID: id, Name: "NETFLIX", Amount: usd(-1599), Cadence: domain.CadenceMonthly, LastSeen: day(3, 7), AccountID: "chk"})
			return err
		},
	} {
		if _, err := api.Cancel(t.Context(), "netflix"); err != nil {
			t.Fatal(err)
		}
		if err := add(id); err != nil {
			t.Fatal(err)
		}
		if got, err := api.Item(t.Context(), id); err != nil || !got.InUse() {
			t.Errorf("%s: %+v, %v", id, got.Item, err)
		}
	}
}

func TestChoicesAndExport(t *testing.T) {
	f, api := lived(t)
	mustDo(t, f, func(tx *kernel.Tx) error {
		one, err := kernel.Require(tx, kernel.Recurring, "phone")
		if err != nil {
			return err
		}
		one.Provider, one.Label = " Sonic ", "=HYPERLINK(1)"
		return kernel.Put(tx, kernel.Recurring, one)
	})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "extra", Name: "Extra", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(100, "EUR"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	choices, err := api.Choices(t.Context())
	if err != nil || !slices.Contains(choices.Budgets, Choice{ID: "extra", Name: "Extra", Currency: "EUR"}) || choices.Base != "USD" || !slices.Equal(choices.Companies, []string{"Sonic"}) || len(choices.Categories) != 2 {
		t.Fatalf("%+v, %v", choices, err)
	}
	var names []string
	for _, a := range choices.Accounts {
		names = append(names, a.Name+" "+a.Currency)
	}
	if !slices.Contains(names, "Checking USD") || !slices.Contains(names, "Euro EUR") || !slices.IsSorted(names) {
		t.Errorf("one can pay from %v", names)
	}
	ahead, err := api.Export(t.Context(), View{Search: "hyper"})
	if want := csvsafe.Mark + "day,name,amount,currency\n2026-03-18,'=HYPERLINK(1),-45.50,USD\n2026-04-18,'=HYPERLINK(1),-45.50,USD\n"; err != nil || string(ahead) != want {
		t.Errorf("%q, %v", ahead, err)
	}
	month, err := api.Export(t.Context(), View{From: day(5, 1), To: day(5, 31), Search: "cloud"})
	if want := csvsafe.Mark + "day,name,amount,currency\n2026-05-22,Tokyo Cloud,-1200,JPY\n"; err != nil || string(month) != want {
		t.Errorf("%q, %v", month, err)
	}
	if _, err := api.Export(t.Context(), View{From: day(5, 2), To: day(5, 1)}); err == nil {
		t.Error("exported an impossible range")
	}
}

func TestLater(t *testing.T) {
	pay := called("pay", "Paycheck", usd(50000), day(3, 27))
	weekly := called("weekly", "Weekly", usd(-100), day(3, 26))
	weekly.Cadence = domain.CadenceWeekly
	f, api := setup(t, pay, weekly, called("power", "City Power", usd(-9600), day(3, 25)), called("phone", "Phone", usd(-400), day(3, 24)), called("early", "Early", usd(-5000), day(3, 19)))
	kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(20000)))
	before := pageOf(t, api, View{}).Opening.Low
	got, err := api.Later(t.Context())
	want := []LaterDay{{ItemID: "power", Name: "City Power", Day: day(3, 25), New: day(3, 28), Gain: usd(9600)}, {ItemID: "phone", Name: "Phone", Day: day(3, 24), New: day(3, 28), Gain: usd(400)}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %+v\nwant %+v\n%v, lowest %+v", got, want, err, before)
	}
	// The gain is what the forecast says once the bill is due on that day.
	mustDo(t, f, func(tx *kernel.Tx) error {
		one, err := kernel.Require(tx, kernel.Recurring, "phone")
		if err != nil {
			return err
		}
		one.NextDue = got[1].New
		return kernel.Put(tx, kernel.Recurring, one)
	})
	if after := pageOf(t, api, View{}).Opening.Low.Amount.Amount; after-before.Amount.Amount != got[1].Gain.Amount {
		t.Errorf("the lowest balance went from %v to %d", before.Amount, after)
	}
}

// #535: what is charged in another currency was converted to the household's and back.
func TestAFindingHasTheAmountsOfItsCharges(t *testing.T) {
	f, api := setup(t)
	for month := time.January; month <= time.March; month++ {
		charge := spend(fmt.Sprint("n", month), "LE JOURNAL", day(month, 7), money.New(-999, "EUR"))
		charge.AccountID = "eur"
		kerneltest.Seed(t, f, kernel.Transactions, charge)
	}
	review, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	all := slices.Concat(review.Found, review.Weak)
	if len(all) != 1 || all[0].Amount != money.New(-999, "EUR") || all[0].Low != money.New(999, "EUR") || all[0].High != money.New(999, "EUR") || review.Count != len(review.Found) {
		t.Fatalf("%+v", review)
	}
	if _, err := api.Track(t.Context(), all[0].Charge("news")); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "news"); got.Amount != money.New(-999, "EUR") {
		t.Errorf("tracked with %v", got.Amount)
	}
}

// #765: a minimum payment left every list the day after it was due. The loan asks for $480.00 on the 10th,
// and it was paid in February.
func TestAMissedMinimumPaymentIsListed(t *testing.T) {
	paid := func(id string, on time.Time, amount int64) []domain.Transaction {
		in, out := spend(id, "Loan", on, usd(amount)), spend(id+" out", "Loan", on, usd(-amount))
		in.AccountID, in.TransferAccountID, in.TransferGroupID = "car", "chk", id
		out.AccountID, out.TransferAccountID, out.TransferGroupID = "chk", "car", id
		return []domain.Transaction{in, out}
	}
	for name, c := range map[string]struct {
		due     int
		part    int64
		state   DueState
		ask     bool
		rest    int64
		overdue int
	}{
		"missed":               {10, 0, Overdue, true, 48000, 1},
		"it can still arrive":  {16, 0, Waiting, false, 48000, 0},
		"a part of it arrived": {10, 18000, Waiting, false, 30000, 0},
	} {
		f, api := setup(t)
		mustDo(t, f, func(tx *kernel.Tx) error {
			loan, err := kernel.Require(tx, kernel.Accounts, "car")
			if err != nil {
				return err
			}
			loan.DueDayOfMonth = c.due
			return kernel.Put(tx, kernel.Accounts, loan)
		})
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(900000)))
		kerneltest.Seed(t, f, kernel.Transactions, paid("february", day(2, 9), 48000)...)
		if c.part > 0 {
			kerneltest.Seed(t, f, kernel.Transactions, paid("part", day(3, 9), c.part)...)
		}
		page := pageOf(t, api, View{})
		first := page.Ahead[0].Dues[0]
		if first.DebtID != "car" || !first.Day.Equal(day(3, c.due)) || first.State != c.state || first.Ask != c.ask || first.Way != PayTransfer ||
			first.Amount != usd(-c.rest) || first.Left != nil || (first.Whole != nil) != (c.part > 0) || len(page.Overdue) != c.overdue {
			t.Errorf("%s: %+v, %d late", name, first, len(page.Overdue))
		}
		if len(page.Items) != 1 || page.Items[0].Amount != usd(-48000) || page.Out.Month.Amount != usd(48000) {
			t.Errorf("%s: by month %+v, items %+v", name, page.Out.Month, page.Items)
		}
		agenda, err := agendaOf(t, api, day(3, 1), day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		if len(agenda.Dues) != 1 || agenda.Dues[0].State != c.state || agenda.ToPay.Amount != usd(c.rest) {
			t.Errorf("%s: March has %+v, %v to pay", name, agenda.Dues, agenda.ToPay.Amount)
		}
		one, err := api.Item(t.Context(), "car")
		if err != nil {
			t.Fatal(err)
		}
		if one.Bill == nil || !one.Bill.Day.Equal(day(3, c.due)) || one.Bill.State != c.state {
			t.Errorf("%s: the page of the loan has %+v", name, one.Bill)
		}
		// Marking it takes it off, and the next one comes.
		if _, err := api.MarkPaid(t.Context(), "car", day(3, c.due)); err != nil {
			t.Fatal(err)
		}
		if page = pageOf(t, api, View{}); len(page.Overdue) != 0 || !page.Ahead[0].Dues[0].Day.Equal(day(4, c.due)) {
			t.Errorf("%s: after it was marked %+v", name, page.Ahead)
		}
	}
}

// A shared budget counts a bill from anybody's account, and a person's own only theirs: Bills finds what Budgets lists.
func TestBillsFindsTheBudgetsOfABill(t *testing.T) {
	bens := called("gym", "Gym", usd(-3000), day(3, 25))
	bens.AccountID, bens.CategoryID = "bens", "fun"
	anas := called("films", "Films", usd(-1500), day(3, 26))
	anas.AccountID, anas.CategoryID = "anas", "fun"
	f, api := setup(t, bens, anas)
	own := func(id, owner string) domain.Account {
		return domain.Account{ID: id, Name: id, Currency: "USD", OwnerID: owner, Scope: domain.ScopeIndividual, Class: domain.ClassAsset, Type: domain.TypeChecking}
	}
	kerneltest.Seed(t, f, kernel.Accounts, own("bens", "ben"), own("anas", "ana"))
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "all", Name: "Everybody", CategoryID: "fun", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(9000)},
		domain.Budget{ID: "own", Name: "Ben", CategoryID: "fun", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(9000)})
	for budget, want := range map[string][]string{"all": {"Films", "Gym"}, "own": {"Gym"}} {
		var got []string
		for _, group := range pageOf(t, api, View{BudgetID: budget}).Groups {
			for _, item := range group.Items {
				got = append(got, item.Name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s has %v, want %v", budget, got, want)
		}
	}
	if item, err := api.Item(t.Context(), "gym"); err != nil || !slices.Equal(item.Budgets, []Choice{{ID: "own", Name: "Ben"}, {ID: "all", Name: "Everybody"}}) {
		t.Errorf("the gym counts in %+v (%v)", item.Budgets, err)
	}
}

func TestABillIsInACurrencyThatThereIs(t *testing.T) {
	f, api := setup(t)
	before := f.Store.Dump()
	d := draft("odd")
	d.Amount = money.New(-1500, "QQQ")
	_, err := api.Add(t.Context(), d)
	refused(t, err, ProblemRate)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused bill left something behind")
	}
}

// SPDX-License-Identifier: MIT

package debt_test

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func oldPage(t *testing.T, f *kerneltest.Fixture) debt.OldPage {
	t.Helper()
	got, err := debt.NewOld(f.Kernel).OldPage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A debt too large for an amount is named, and the others are added up without it.
func TestADebtThatFitsNoAmountIsNamed(t *testing.T) {
	f, _ := household(t, visa(), with(owes("huge", 1, 6, 100_00, 1), func(a *domain.Account) { a.OpeningBalance.Amount = math.MinInt64 }))
	f.Broken("a debt beyond what can be added up", integrity.CheckNetWorth)
	if got := oldPage(t, f); !slices.Equal(got.Unknown, []string{"The huge"}) || got.Owed.Amount != usd(1000_00) {
		t.Errorf("unknown %q, owed %v", got.Unknown, got.Owed)
	}
}

// The old screen shows the same plan as the new page.
func TestTheOldPageShowsThePlan(t *testing.T) {
	checking := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(4000_00)}
	home := with(owes("home", 9000_00, 6, 100_00, 1), func(a *domain.Account) { a.Type = domain.TypeMortgage })
	f, api := household(t, visa(), store(), checking, home, overpaid("extra"))
	refund(t, f, []domain.Account{overpaid("extra")})
	save(t, f, `{"defaultStrategy":"snowball","defaultExtraMinor":7500}`)
	got, page := oldPage(t, f), page(t, api, debt.View{})

	var ids []string
	for _, d := range got.Debts {
		ids = append(ids, d.Account.ID+" "+string(d.Reason))
	}
	if want := []string{"store ", "visa ", "home mortgage", "extra "}; !slices.Equal(ids, want) {
		t.Errorf("debts %q", ids)
	}
	if first, last := got.Debts[0], got.Debts[3]; first.Rank != 1 || *first.Owed != usd(500_00) || first.Minimum != usd(25_00) || first.Interest != usd(5_00) ||
		got.Debts[1].Rank != 2 || got.Debts[2].Rank != 0 || last.Rank != 0 || *last.Owed != usd(0) || last.Minimum != usd(10_00) || !last.Interest.IsZero() {
		t.Errorf("first %+v, last %+v", first, last)
	}
	if got.Count != 2 || got.Owed.Amount != usd(10500_00) || got.Planned.Amount != usd(1500_00) || got.Outside.Amount != usd(9000_00) || got.Assets.Amount != usd(4020_00) || got.Unknown != nil {
		t.Errorf("count %d, owed %v, planned %v, outside %v, assets %v", got.Count, got.Owed, got.Planned, got.Outside, got.Assets)
	}
	// 10500 of 4020 is 261.19%, and 50 + 25 + 100 are the payments of all three.
	if got.Share != 261 || got.Minimums.Amount != usd(175_00) {
		t.Errorf("share %d, minimums %v", got.Share, got.Minimums)
	}
	if got.Edit != page.Plan.Edit || !reflect.DeepEqual(got.Plan, page.Plan) || !reflect.DeepEqual(got.Trend, page.Trend) {
		t.Errorf("%+v is not %+v", got, page.Plan)
	}
	// A quarter of the minimums, and the 26 payments of the visa by itself.
	if got.Suggested != usd(18_75) || got.Alone != 26 {
		t.Errorf("suggested %v, alone %d", got.Suggested, got.Alone)
	}
	if got.Rate.OrderResult != page.Plan.Orders[0] || got.Balance.OrderResult != page.Plan.Orders[1] {
		t.Errorf("orders %+v and %+v", got.Rate, got.Balance)
	}
	if !reflect.DeepEqual(got.Balance.Left, page.Trend.Ahead) || got.Balance.Months != simulateFrom(0, []int{0, 1}, []int64{500_00, 1000_00}, []int64{1200, 2400}, []int64{25_00, 50_00}, 75_00).months-1 {
		t.Errorf("after each of %d months %+v", got.Balance.Months, got.Balance.Left)
	}
	if want := []debt.OldCleared{{Name: "The store", Day: on(2026, 11, 28)}, {Name: "The visa", Day: on(2027, 5, 5)}}; !reflect.DeepEqual(got.Balance.Cleared, want) {
		t.Errorf("cleared %+v", got.Balance.Cleared)
	}
	saves, err := got.Balance.Interest.Sub(got.Rate.Interest)
	if err != nil {
		t.Fatal(err)
	}
	// The highest rate first ends in May 2027 too, on the 28th with the store card.
	if want := (debt.OldBetter{Cheaper: debt.ByRate, Saves: saves}); got.Better != want {
		t.Errorf("better %+v", got.Better)
	}
}

func TestTheOldPageWithoutAPlan(t *testing.T) {
	bare := with(visa(), func(a *domain.Account) { a.InterestRateAPR = nil })
	f, _ := household(t, bare)
	got := oldPage(t, f)
	if got.Count != 0 || got.Plan != nil || len(got.Debts) != 1 || got.Debts[0].Reason != debt.RateMissing || !got.Debts[0].Interest.IsZero() ||
		got.Owed.Amount != usd(1000_00) || !reflect.DeepEqual(got.Rate, debt.OldOrder{}) {
		t.Errorf("%+v", got)
	}
}

func TestTheOldPageWhenAPlanNeverEnds(t *testing.T) {
	f, _ := household(t, owes("grows", 1000_00, 24, 20_00, 5), store())
	// What the store card leaves behind clears the other one.
	got := oldPage(t, f)
	if got.Alone != 0 || got.Plan.Chosen.Effect != debt.Ends || !got.Rate.Ends {
		t.Errorf("alone %d, saved %+v", got.Alone, got.Plan.Chosen)
	}
	f, _ = household(t, owes("grows", 1000_00, 24, 20_00, 5))
	if got = oldPage(t, f); got.Plan.Chosen.Effect != debt.Still || got.Rate.Ends || got.Balance.Ends || got.Rate.Left != nil || got.Better != (debt.OldBetter{Saves: usd(0)}) {
		t.Errorf("%+v", got)
	}
}

// With one debt, both orders are the same.
func TestTheOldPageWithOneDebt(t *testing.T) {
	f, _ := household(t, visa())
	if got := oldPage(t, f); got.Better != (debt.OldBetter{Saves: usd(0)}) || got.Plan.Chosen.Effect != debt.Same {
		t.Errorf("%+v", got)
	}
}

func TestTheOldPageNamesADamagedBalance(t *testing.T) {
	f, _ := household(t, visa(), store())
	f.Broken("a sum that is larger than any number", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "visa", Date: on(2026, 5, 1), Amount: usd(-math.MaxInt64)})
	got := oldPage(t, f)
	if !slices.Equal(got.Unknown, []string{"The visa"}) || got.Debts[1].Owed != nil || got.Owed.Amount != usd(500_00) {
		t.Errorf("%+v", got)
	}
}

// Payments that were saved before their interest was booked took off too much. The page says so for
// every loan, also for one outside the plan.
func TestABalanceThatIsTooLowIsAConcern(t *testing.T) {
	// $1,000 at 12%, and a payment of $100 of which $10 is interest.
	car := with(owes("car", 1000_00, 12, 100_00, 5), func(a *domain.Account) { a.Type, a.BalanceAsOf = domain.TypeLoan, time.Time{} })
	checking := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(4000_00)}
	for name, change := range map[string]func(*domain.Account){
		"in the plan": func(*domain.Account) {},
		"outside":     func(a *domain.Account) { a.IncludeInPayoff = ptr(false) },
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, with(car, change), checking)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "car", Date: on(2026, 6, 5), Amount: usd(-100_00), Desc: "Payment"},
				domain.Transaction{ID: "in", AccountID: "car", TransferAccountID: "checking", Date: on(2026, 6, 5), Amount: usd(100_00), Desc: "Payment"})
			want := []debt.Concern{{Kind: debt.WrongBalance, AccountID: "car", Debt: "The car", Amount: usd(10_00)}}
			if got := page(t, api, debt.View{}); !reflect.DeepEqual(got.Concerns, want) {
				t.Errorf("concerns %+v", got.Concerns)
			}
			if got := detail(t, api, "car", debt.View{}); !reflect.DeepEqual(got.Concerns, want) {
				t.Errorf("concerns of the loan %+v", got.Concerns)
			}
			if got := oldPage(t, f); got.Debts[0].Unbooked != usd(10_00) {
				t.Errorf("the old page %+v", got.Debts[0])
			}
			// The lender's own figure settles it.
			kerneltest.Seed(t, f, kernel.Accounts, with(with(car, change), func(a *domain.Account) { a.BalanceAsOf = on(2026, 6, 6) }))
			if got := page(t, api, debt.View{}); len(got.Concerns) != 0 {
				t.Errorf("after the balance was confirmed %+v", got.Concerns)
			}
		})
	}
}

// A record that cannot be read is an error, and not a debt less.
func TestAnUnreadableRecordStopsEveryPage(t *testing.T) {
	for _, table := range []string{"accounts", "transactions", "recurring", "members"} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t, visa(), store())
			f.Unreadable("every kind of record in turn cannot be read")
			f.Store.Write(t, table, "zz-broken", "not a record")
			if got, err := api.Frame(t.Context()); err == nil {
				t.Errorf("frame %+v", got)
			}
			if table == "members" {
				return
			}
			if got, err := api.Page(t.Context(), debt.View{}); err == nil {
				t.Errorf("page %+v", got)
			}
			if got, err := debt.NewOld(f.Kernel).OldPage(t.Context()); err == nil {
				t.Errorf("old page %+v", got)
			}
		})
	}
}

// The minimums and the extra together do not fit in a figure.
func TestAnExtraBeyondCounting(t *testing.T) {
	f, api := household(t, visa(), store())
	save(t, f, `{"defaultExtraMinor":9223372036854775807}`)
	if got, err := api.Page(t.Context(), debt.View{}); err == nil {
		t.Errorf("page %+v", got)
	}
	if got, err := debt.NewOld(f.Kernel).OldPage(t.Context()); err == nil {
		t.Errorf("old page %+v", got)
	}
	offer := debt.Offer{AccountIDs: []string{"visa", "store"}, Rate: percent(t, 5), Count: ptr(12)}
	if got, err := api.Combine(t.Context(), offer); err == nil {
		t.Errorf("combined %+v", got)
	}
	if got, err := api.Detail(t.Context(), "visa", debt.View{}); err == nil {
		t.Errorf("detail %+v", got)
	}
}

// What is owned does not fit in a figure either.
func TestAssetsBeyondCounting(t *testing.T) {
	account := domain.Account{ID: "a", Name: "A", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(1<<63 - 1)}
	f, _ := household(t, visa(), account, with(account, func(a *domain.Account) { a.ID = "b" }))
	f.Broken("balances beyond what can be added up", integrity.CheckNetWorth)
	if got, err := debt.NewOld(f.Kernel).OldPage(t.Context()); err == nil {
		t.Errorf("old page %+v", got)
	}
}

// The highest rate first never costs more interest than the smallest debt first, and never ends in a later month, on whatever days
// the debts are due and whichever order is saved. Both have the same money: the extra of June is spent in both or in none.
func TestTheHighestRateFirstIsNeverTheWorseOrder(t *testing.T) {
	for _, days := range [][2]int{{5, 28}, {28, 5}, {5, 5}} {
		for _, saved := range []string{"avalanche", "snowball"} {
			for extra := 5; extra <= 200; extra += 15 {
				f, api := household(t, with(visa(), func(a *domain.Account) { a.DueDayOfMonth = days[0] }), with(store(), func(a *domain.Account) { a.DueDayOfMonth = days[1] }))
				save(t, f, `{"defaultStrategy":"`+saved+`","defaultExtraMinor":`+strconv.Itoa(extra*100)+`}`)
				if got := oldPage(t, f).Better; got.Sooner == debt.ByBalance || got.Cheaper == debt.ByBalance {
					t.Errorf("due on %v, %s with $%d: %+v", days, saved, extra, got)
				}
				if o := page(t, api, debt.View{}).Plan.Orders; o[0].Interest.Amount > o[1].Interest.Amount || o[0].Done.Format("200601") > o[1].Done.Format("200601") {
					t.Errorf("due on %v, %s with $%d: %+v", days, saved, extra, o)
				}
			}
		}
	}
}

// What a person tries is what the page shows once it is saved, whichever debt has its payment of the month already.
func TestAPlanThatIsTriedIsThePlanOnceItIsSaved(t *testing.T) {
	for _, days := range [][2]int{{5, 28}, {28, 5}} {
		f, api := household(t, with(visa(), func(a *domain.Account) { a.DueDayOfMonth = days[0] }), with(store(), func(a *domain.Account) { a.DueDayOfMonth = days[1] }))
		save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500}`)
		tried := page(t, api, debt.View{Extra: "50", By: debt.ByBalance})
		edit := tried.Plan.Edit
		if _, err := api.SetPlan(t.Context(), edit); err != nil {
			t.Fatal(err)
		}
		saved := page(t, api, debt.View{})
		if !reflect.DeepEqual(tried.Plan.Chosen, saved.Plan.Chosen) || !reflect.DeepEqual(tried.Plan.Orders, saved.Plan.Orders) || !reflect.DeepEqual(tried.Planned, saved.Planned) {
			t.Errorf("due on %v: tried %+v, saved %+v", days, tried.Planned, saved.Planned)
		}
	}
}

func TestTheOldPageSaysWhatIsLeftOfALimit(t *testing.T) {
	limit := func(amount money.Money) func(*domain.Account) {
		return func(a *domain.Account) { a.CreditLimit = amount }
	}
	f, _ := household(t, with(visa(), limit(usd(4000_00))), with(store(), limit(usd(400_00))),
		with(owes("euro", 100_00, 5, 10_00, 1), limit(money.New(1000_00, "EUR"))), with(owes("yen", 90_00, 5, 10_00, 1), limit(money.New(1, "JPY"))))
	type use struct {
		used int
		free *money.Money
	}
	got := map[string]use{}
	for _, d := range oldPage(t, f).Debts {
		got[d.Account.ID] = use{d.Used, d.Free}
	}
	// A euro is two dollars.
	want := map[string]use{"visa": {25, ptr(usd(3000_00))}, "store": {125, ptr(usd(0))}, "euro": {5, ptr(usd(1900_00))}, "yen": {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestOldPageShareIsZeroWhenFXMissing(t *testing.T) {
	f, _ := household(t,
		domain.Account{ID: "cash", Name: "Cash", Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000_00, "USD")},
		visa(),
		with(owes("chf", 500_00, 10, 20_00, 1), func(a *domain.Account) {
			a.Currency = "CHF"
			a.OpeningBalance = money.New(-500_00, "CHF")
			a.MinPayment = money.New(20_00, "CHF")
		}),
	)
	got := oldPage(t, f)
	if got.Owed.Complete() {
		t.Fatal("expected missing FX on Owed")
	}
	if got.Share != 0 {
		t.Fatalf("Share = %d with missing FX, want 0", got.Share)
	}
}

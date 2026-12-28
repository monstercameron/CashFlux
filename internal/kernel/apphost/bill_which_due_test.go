// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// rentHouse pays a rent of $1,200.00 on the 25th from $20,000.00 in checking, and has a budget of $1,500.00 for it.
// February is paid, and today is what now says.
func rentHouse(t *testing.T, now *time.Time, method budgets.Method) *Host {
	t.Helper()
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")}}, nil, nil)
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		for _, err := range []error{
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex}),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: money.New(-1200_00, "USD"), Cadence: domain.CadenceMonthly,
				NextDue: utcOn(2026, 2, 25), AccountID: "checking", CategoryID: "home", CreatedAt: utcOn(2026, 2, 1)}),
			kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(1500_00, "USD"),
				Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)}),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	})
	if _, err := h.Budgets.SetMethod(t.Context(), method); err != nil {
		t.Fatal(err)
	}
	if method == budgets.Flex {
		if _, err := h.Budgets.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: utcOn(2026, 1, 1), Amount: money.New(500_00, "USD"), ForGood: true}); err != nil {
			t.Fatal(err)
		}
	}
	rentPaid(t, h, "Rent", rentPayment{utcOn(2026, 2, 25), 1200})
	return h
}

// rentPaid enters payments of the rent, each in dollars by its day.
func rentPaid(t *testing.T, h *Host, name string, payments ...rentPayment) {
	t.Helper()
	for _, p := range payments {
		edited(t, h.Kernel, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: fmt.Sprint(p.on.Format("0102"), p.dollars, len(name)), AccountID: "checking", CategoryID: "home", Date: p.on,
				Desc: name, Payee: name, Amount: money.New(-p.dollars*100, "USD")})
		})
	}
}

type rentPayment struct {
	on      time.Time
	dollars int64
}

// openRent returns the days of the rent that Bills still asks for or that are entered for later, in the 30 days
// that it looks ahead, and holds Budgets, Home and Planning against them.
func openRent(t *testing.T, h *Host, now time.Time) []string {
	t.Helper()
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	month := utcOn(now.Year(), now.Month(), 1)
	bills, err := h.Recurring.Page(ctx, recurring.View{})
	must(err)
	var days []string
	all, ofMonth := int64(0), int64(0)
	for _, d := range bills.Forecast.Events {
		if d.Name != "Rent" {
			continue
		}
		days = append(days, fmt.Sprint(d.Day.Format("Jan 2"), " ", d.State))
		if d.Day.Before(month.AddDate(0, 1, 0)) {
			all -= d.Amount.Amount
			if !d.Day.Before(month) {
				ofMonth -= d.Amount.Amount
			}
		}
	}
	home, err := h.Dashboard.Page(ctx, dashboard.View{})
	must(err)
	if got := home.Spendable.Late.Amount.Amount + home.Spendable.Bills.Amount.Amount; got != all {
		t.Errorf("Home takes %d off for the rent, and Bills asks for %v", got, days)
	}
	plan, err := h.Planning.Purchase(ctx, planning.PurchaseTry{})
	must(err)
	if plan.Free.Amount != home.Spendable.Left.Amount {
		t.Errorf("Planning has %v to spend, and Home %v", plan.Free.Amount, home.Spendable.Left.Amount)
	}
	page := budgetPage(t, h, month, month.AddDate(0, 1, -1))
	for _, line := range page.Budgets {
		if line.BillsDue.Amount.Amount != ofMonth || line.Free.Amount != line.Left.Amount-line.PaidByTransfer.Amount-ofMonth {
			t.Errorf("Budgets holds %v back and has %v free of %v, and Bills asks for %v", line.BillsDue.Amount, line.Free, line.Left, days)
		}
	}
	if page.Pool != nil {
		for _, fixed := range page.Pool.Fixed {
			if fixed.Done != (ofMonth == 0) {
				t.Errorf("Flex says done %v, and Bills asks for %v", fixed.Done, days)
			}
		}
	}
	return days
}

// A payment pays one due date, the oldest open one first, and every page asks for the same ones after it. Budgets
// had its own idea: a rent of March that was paid in April was the one of April there, and Bills asked for both.
// A payment more than four days late was none at all for Bills.
func TestEveryPageKnowsWhichRentWasPaid(t *testing.T) {
	early, late := utcOn(2026, 3, 18), utcOn(2026, 4, 4)
	for _, tt := range []struct {
		name     string
		today    time.Time
		payments []rentPayment
		want     []string
	}{
		{"not paid", early, nil, []string{"Mar 25 open"}},
		{"paid early", early, []rentPayment{{utcOn(2026, 3, 12), 1200}}, nil},
		{"entered for the 27th", early, []rentPayment{{utcOn(2026, 3, 27), 1200}}, []string{"Mar 27 entered"}},
		{"a part", early, []rentPayment{{utcOn(2026, 3, 12), 700}}, []string{"Mar 25 open"}},
		{"not paid by April", late, nil, []string{"Mar 25 overdue", "Apr 25 open"}},
		{"paid in April", late, []rentPayment{{late, 1200}}, []string{"Apr 25 open"}},
		{"paid twice in April", late, []rentPayment{{utcOn(2026, 4, 2), 1200}, {late, 1200}}, nil},
		{"paid on its day and once more", late, []rentPayment{{utcOn(2026, 3, 25), 1200}, {late, 1200}}, nil},
	} {
		for _, method := range []budgets.Method{budgets.ZeroBased, budgets.Simple, budgets.Envelope, budgets.Flex} {
			t.Run(fmt.Sprint(tt.name, "/", method), func(t *testing.T) {
				now := tt.today.Add(12 * time.Hour)
				h := rentHouse(t, &now, method)
				rentPaid(t, h, "Rent", tt.payments...)
				if got := openRent(t, h, now); !slices.Equal(got, tt.want) {
					t.Errorf("Bills asks for %v, want %v", got, tt.want)
				}
			})
		}
	}
}

// What has another name can be anything, and is no payment of the rent when it is far from its day.
func TestAPaymentWithAnotherNameIsNoLateRent(t *testing.T) {
	now := utcOn(2026, 4, 4).Add(12 * time.Hour)
	h := rentHouse(t, &now, budgets.Simple)
	rentPaid(t, h, "Furniture", rentPayment{utcOn(2026, 4, 4), 1200})
	if got := openRent(t, h, now); !slices.Equal(got, []string{"Mar 25 overdue", "Apr 25 open"}) {
		t.Errorf("Bills asks for %v", got)
	}
}

// The rent of March and the one of April both go out by transfer in April, to the account of the landlord in the
// same household. Both are gone from the budget of April: only one was taken off.
func TestABudgetCountsBothTransfersOfOneMonth(t *testing.T) {
	now := utcOn(2026, 4, 27).Add(12 * time.Hour)
	h := rentHouse(t, &now, budgets.Simple)
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Accounts, domain.Account{ID: "landlord", Name: "Owed to the landlord", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-9000_00, "USD")})
	})
	for _, day := range []int{4, 25} {
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: fmt.Sprint("t", day), FromAccountID: "checking", ToAccountID: "landlord",
			Amount: money.New(1200_00, "USD"), Day: utcOn(2026, 4, day), Description: "Rent"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := openRent(t, h, now); !slices.Equal(got, []string{"May 25 open"}) {
		t.Errorf("Bills asks for %v", got)
	}
	line := budgetPage(t, h, utcOn(2026, 4, 1), utcOn(2026, 4, 30)).Budgets[0]
	if line.PaidByTransfer != money.New(2400_00, "USD") || line.Free != money.New(-900_00, "USD") {
		t.Errorf("%v paid by transfer, %v free, want $2,400.00 and $900.00 over", line.PaidByTransfer, line.Free)
	}
}

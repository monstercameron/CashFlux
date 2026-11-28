// SPDX-License-Identifier: MIT

package accountview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildAccountProfile(t *testing.T) {
	t.Run("monthly utility bill differs from installment loan", func(t *testing.T) {
		bill := domain.Account{
			Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
			DueDayOfMonth: 15, MinPayment: money.New(14500, "USD"),
		}
		got := BuildAccountProfile(bill, money.New(-14500, "USD"))
		if got.Archetype != ArchetypeBill || got.RowClass != "is-bill" || got.BadgeKey != "accountsGlance.typeBill" {
			t.Fatalf("bill profile=%+v", got)
		}
		if !got.HasMinPayment || got.DueOrdinal != "15th" || got.HasUtilization {
			t.Fatalf("bill specs=%+v", got)
		}
	})

	t.Run("revolving credit card tracks utilization and escalates at 75%", func(t *testing.T) {
		low := domain.Account{
			Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			CreditLimit: money.New(1000000, "USD"), DueDayOfMonth: 21, InterestRateAPR: domain.APR(19.99),
		}
		pLow := BuildAccountProfile(low, money.New(-150000, "USD"))
		if pLow.Archetype != ArchetypeRevolving || pLow.RowClass != "is-revolving" || !pLow.HasUtilization || pLow.UtilPct != 15 || pLow.UtilTone != UtilToneOK || pLow.DueOrdinal != "21st" || pLow.APRText != "19.99" {
			t.Fatalf("low util card=%+v", pLow)
		}

		pHigh := BuildAccountProfile(low, money.New(-820000, "USD"))
		if pHigh.RowClass != "is-revolving is-revolving-high" || pHigh.UtilTone != UtilToneDanger || pHigh.UtilPct != 82 {
			t.Fatalf("high util card=%+v", pHigh)
		}
	})

	t.Run("mortgage and installment loan expose payment, apr, due day, and term", func(t *testing.T) {
		mtg := domain.Account{
			Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			InterestRateAPR: domain.APR(4.1), MinPayment: money.New(148000, "USD"), DueDayOfMonth: 1, TermMonths: 360,
		}
		got := BuildAccountProfile(mtg, money.New(-15372000, "USD"))
		if got.Archetype != ArchetypeLoan || got.RowClass != "is-loan" || got.BadgeKey != "accountsGlance.typeMortgage" || !got.HasMinPayment || !got.HasAPR || got.APRText != "4.1" || got.DueOrdinal != "1st" || got.TermMonths != 360 {
			t.Fatalf("mortgage=%+v", got)
		}

		car := domain.Account{Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", InterestRateAPR: domain.APR(0)}
		gotCar := BuildAccountProfile(car, money.New(-500000, "USD"))
		if gotCar.BadgeKey != "accountsGlance.typeLoan" || !gotCar.HasAPR || gotCar.APRText != "0" {
			t.Fatalf("car=%+v", gotCar)
		}
	})

	t.Run("asset archetypes separate cash, retirement, investment, and held assets", func(t *testing.T) {
		sav := domain.Account{Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", APY: 4.4, MonthlySavings: money.New(50000, "USD")}
		if got := BuildAccountProfile(sav, money.New(1611000, "USD")); got.Archetype != ArchetypeCash || !got.HasAPY || got.APYText != "4.4" || !got.HasMonthlySav {
			t.Fatalf("savings=%+v", got)
		}
		ret := domain.Account{Class: domain.ClassAsset, Type: domain.TypeRetirement, Currency: "USD"}
		if got := BuildAccountProfile(ret, money.New(1750000, "USD")); got.Archetype != ArchetypeRetirement || got.RowClass != "is-retirement" {
			t.Fatalf("retirement=%+v", got)
		}
		inv := domain.Account{Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD"}
		if got := BuildAccountProfile(inv, money.New(819000, "USD")); got.Archetype != ArchetypeInvest || got.RowClass != "is-invest" {
			t.Fatalf("invest=%+v", got)
		}
		home := domain.Account{Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD"}
		if got := BuildAccountProfile(home, money.New(30400000, "USD")); got.Archetype != ArchetypeHeld || got.BadgeKey != "accountsGlance.typeHeld" {
			t.Fatalf("home=%+v", got)
		}
	})
}

func TestDayOrdinal(t *testing.T) {
	cases := map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 23: "23rd", 31: "31st"}
	for d, want := range cases {
		if got := dayOrdinal(d); got != want {
			t.Errorf("dayOrdinal(%d)=%q want %q", d, got, want)
		}
	}
}

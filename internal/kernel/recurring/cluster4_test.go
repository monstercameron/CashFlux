// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNoCashAccountOmitsRowLeftBalance(t *testing.T) {
	f, api := setup(t, called("rent", "Rent", usd(-120000), day(3, 25)))
	for _, id := range []string{"chk", "eur"} {
		mustDo(t, f, func(tx *kernel.Tx) error {
			a, err := kernel.Require(tx, kernel.Accounts, id)
			if err != nil {
				return err
			}
			a.Archived = true
			return kernel.Put(tx, kernel.Accounts, a)
		})
	}
	page := pageOf(t, api, View{})
	if page.Opening.Case != CaseNoCash {
		t.Fatalf("Opening.Case = %v, want %v", page.Opening.Case, CaseNoCash)
	}
	for _, s := range page.Ahead {
		for _, d := range s.Dues {
			if d.Left != nil {
				t.Errorf("CaseNoCash row %s had Left=%v, want nil", d.Name, *d.Left)
			}
		}
	}
}

func TestCanTransferOnPage(t *testing.T) {
	f, api := setup(t, called("rent", "Rent", usd(-120000), day(3, 25)))
	if p := pageOf(t, api, View{}); !p.CanTransfer {
		t.Errorf("with 2 cash accounts CanTransfer=false, want true")
	}
	for _, id := range []string{"eur", "car"} {
		mustDo(t, f, func(tx *kernel.Tx) error {
			a, err := kernel.Require(tx, kernel.Accounts, id)
			if err != nil {
				return err
			}
			a.Archived = true
			return kernel.Put(tx, kernel.Accounts, a)
		})
	}
	if p := pageOf(t, api, View{}); p.CanTransfer {
		t.Errorf("with 1 active transferable account CanTransfer=true, want false")
	}
}

func TestDueMovableFlagForFutureYearlyBill(t *testing.T) {
	yr := called("yr", "Annual Club", usd(-20000), day(5, 20))
	yr.Cadence = domain.CadenceYearly
	_, api := setup(t, yr)
	page := pageOf(t, api, View{From: day(5, 1), To: day(5, 31)})
	at := slices.IndexFunc(page.Agenda.Dues, func(d Due) bool { return d.ItemID == "yr" })
	if at < 0 {
		t.Fatalf("yearly bill missing from May agenda: %+v", page.Agenda.Dues)
	}
	if !page.Agenda.Dues[at].Movable {
		t.Errorf("yearly bill due >31 days ahead has Due.Movable=false, want true")
	}
	later := pageOf(t, api, View{From: time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 5, 31, 0, 0, 0, 0, time.UTC)})
	at2 := slices.IndexFunc(later.Agenda.Dues, func(d Due) bool { return d.ItemID == "yr" })
	if at2 >= 0 && later.Agenda.Dues[at2].Movable {
		t.Errorf("second yearly occurrence has Due.Movable=true, want false")
	}
}

func TestLaterAndMovesRespectStopsAtMissingRate(t *testing.T) {
	rent := called("rent", "Rent", usd(-80000), day(3, 5))
	chf := called("chf", "Swiss Bill", money.New(-50000, "CHF"), day(3, 8))
	chf.AccountID = ""
	pay := called("pay", "Paycheck", usd(200000), day(3, 10))
	f, api := setup(t, rent, chf, pay)
	f.Clock.Set(day(3, 1))
	kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))

	later, err := api.Later(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range later {
		if !l.New.Before(day(3, 8)) {
			t.Errorf("Later suggested moving %s to %s past unrated CHF bill on 2026-03-08 (gain %v)", l.Name, l.New.Format(time.DateOnly), l.Gain)
		}
	}
	moves, err := api.Moves(t.Context(), "recurring:rent", day(3, 5))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range moves {
		if !m.Day.Before(day(3, 8)) {
			t.Errorf("Moves returned day %s on/past unrated CHF bill on 2026-03-08 (low %v, gain %v)", m.Day.Format(time.DateOnly), m.Low.Amount, m.Gain)
		}
	}
}

func TestOverdueIncludesOutsideCashBills(t *testing.T) {
	gym := called("gym", "Gym", usd(-5000), day(3, 10))
	gym.AccountID = "visa"
	f, api := setup(t, gym)
	kerneltest.Seed(t, f, kernel.Accounts, creditCard("visa", "Visa", "USD", -10000, 0, 0))
	page := pageOf(t, api, View{})
	if page.Opening.Late != 1 {
		t.Errorf("Opening.Late = %d, want 1", page.Opening.Late)
	}
	if len(page.Overdue) != 1 || page.Overdue[0].ItemID != "gym" {
		t.Errorf("Page.Overdue = %+v, want [gym]", page.Overdue)
	}
}

func TestMovesOpeningCaseRespectsStopsAtAndCaseNoCash(t *testing.T) {
	t.Run("bill after stopDay does not trigger CaseRunsOut or leak Days", func(t *testing.T) {
		rent := called("rent", "Rent", usd(-80000), day(3, 5))
		pay := called("pay", "Paycheck", usd(50000), day(3, 6))
		chf := called("chf", "Swiss Bill", money.New(-50000, "CHF"), day(3, 8))
		chf.AccountID = ""
		huge := called("huge", "Huge Bill", usd(-200000), day(3, 12))
		f, api := setup(t, rent, pay, chf, huge)
		f.Clock.Set(day(3, 1))
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))

		moves, err := api.Moves(t.Context(), "recurring:rent", day(3, 5))
		if err != nil {
			t.Fatal(err)
		}
		var mar7 *Moved
		for i := range moves {
			if moves[i].Day.Equal(day(3, 7)) {
				mar7 = &moves[i]
				break
			}
		}
		if mar7 == nil {
			t.Fatalf("missing move for 2026-03-07: %+v", moves)
		}
		if mar7.Case == CaseRunsOut {
			t.Errorf("Mar 7 Case = %q (Low=%s, Gain=%s), want not runs-out", mar7.Case, mar7.Low.Amount, mar7.Gain)
		}
		if len(mar7.Days) != 7 {
			t.Errorf("Mar 7 Days len = %d, want 7 (Mar 1..Mar 7 before stopDay Mar 8)", len(mar7.Days))
		}
	})

	t.Run("CaseNoCash returns empty Later and Moves", func(t *testing.T) {
		rent := called("rent", "Rent", usd(-80000), day(3, 5))
		pay := called("pay", "Paycheck", usd(200000), day(3, 10))
		f, api := setup(t, rent, pay)
		f.Clock.Set(day(3, 1))
		mustDo(t, f, func(tx *kernel.Tx) error {
			if _, err := kernel.Delete(tx, kernel.Accounts, "chk"); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Accounts, domain.Account{
				ID: "swiss", Name: "Swiss", Type: domain.TypeChecking, Currency: "CHF",
				OpeningBalance: money.New(100000, "CHF"),
			})
		})

		later, err := api.Later(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(later) != 0 {
			t.Errorf("Later under CaseNoCash = %+v, want empty", later)
		}
		moves, err := api.Moves(t.Context(), "recurring:rent", day(3, 5))
		if err != nil {
			t.Fatal(err)
		}
		if len(moves) != 0 {
			t.Errorf("Moves under CaseNoCash returned %d entries, want 0", len(moves))
		}
	})
}

// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func seedTransfer(t *testing.T, host *Host, id, from, to string, day time.Time, amount int64) {
	t.Helper()
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.transfer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: id, AccountID: to, TransferAccountID: from, TransferGroupID: id,
				Date: day, Desc: "Payment", Amount: money.New(amount, "USD"),
			}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: id + "-out", AccountID: from, TransferAccountID: to, TransferGroupID: id,
				Date: day, Desc: "Payment", Amount: money.New(-amount, "USD"),
			}),
		)
	}}); err != nil {
		t.Fatalf("seed transfer %s: %v", id, err)
	}
}

// Case 1: card due the 10th, $220 minimum, -$900 balance, paid Nov 8, missed Dec 10, paid $220 late
// on Dec 18, today Dec 22. Dec 10 is done, Jan 10 is NOT done, Safe to spend reserves $220 for Jan 10,
// and Bills, Home, Planning, Debt, Loans, Cards, and Coming all agree.
func TestLatePaymentCountsForOneDueDateAcrossPages(t *testing.T) {
	on := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	dec10 := on(2026, 12, 10)
	dec22 := on(2026, 12, 22)
	jan2 := on(2027, 1, 2)
	jan10 := on(2027, 1, 10)

	setupHousehold := func(t *testing.T, clockDay time.Time, lateAmt int64, withLoan bool) (*Host, func(string)) {
		t.Helper()
		app, host := emptyHost(t)
		app.SetClock(func() time.Time { return clockDay.Add(12 * time.Hour) })
		aprCard := 19.99
		// Opening checking is sized so checking holds $2,000.00 after Nov 8 ($220) + Dec 18 (lateAmt).
		checkingOpen := int64(2000_00) + 220_00 + lateAmt
		if withLoan {
			checkingOpen += 220_00 + lateAmt
		}
		accounts := []domain.Account{
			{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(checkingOpen, "USD")},
			{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(-(900_00 + 220_00 + lateAmt), "USD"),
				LiabilitySign:  domain.LiabilityNegativeOwed,
				CreditLimit:    money.New(5000_00, "USD"),
				MinPayment:     money.New(220_00, "USD"), DueDayOfMonth: 10, InterestRateAPR: &aprCard},
		}
		if withLoan {
			aprLoan := 7.4
			accounts = append(accounts, domain.Account{
				ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(-(5000_00 + 220_00 + lateAmt), "USD"),
				LiabilitySign:  domain.LiabilityNegativeOwed,
				MinPayment:     money.New(220_00, "USD"), DueDayOfMonth: 10, InterestRateAPR: &aprLoan,
			})
		}
		for _, a := range accounts {
			if err := app.PutAccount(a); err != nil {
				t.Fatal(err)
			}
		}
		seedTransfer(t, host, "card-nov", "checking", "card", on(2026, 11, 8), 220_00)
		seedTransfer(t, host, "card-late", "checking", "card", on(2026, 12, 18), lateAmt)
		if withLoan {
			seedTransfer(t, host, "loan-nov", "checking", "loan", on(2026, 11, 8), 220_00)
			seedTransfer(t, host, "loan-late", "checking", "loan", on(2026, 12, 18), lateAmt)
		}
		return host, func(why string) {
			t.Helper()
			agree(t, app, host, why)
			agreeOnMissed(t, app, host, why)
		}
	}

	t.Run("exact $220 late payment on Dec 18 pays Dec 10 only and reserves $220 for Jan 10", func(t *testing.T) {
		// On Dec 22: Planning cash line, Bills, Cards, Debt, Home, and Coming all agree that
		// Dec 10 is done and Jan 10 is still open for $220.00.
		host, checkAgree := setupHousehold(t, dec22, 220_00, false)
		checkAgree("card late $220 on Dec 22")

		// Planning cash forecast reserves $220.00 on Jan 10 (lowest balance $1,780.00, not $2,000.00).
		cash, err := host.Planning.Cash(t.Context(), 30)
		if err != nil {
			t.Fatal(err)
		}
		if cash.Low.Amount.Amount != 1780_00 {
			t.Errorf("Planning.Cash Low = %v, want $1,780.00 (Jan 10 $220 reserved)", cash.Low.Amount)
		}

		// Bills / Coming: Dec 10 is NOT overdue, Jan 10 is open for -$220.00.
		rec, err := host.Recurring.Page(t.Context(), recurring.View{From: on(2026, 12, 1), To: on(2027, 1, 20)})
		if err != nil {
			t.Fatal(err)
		}
		sawJan10 := false
		for _, d := range rec.Agenda.Dues {
			if d.DebtID == "card" && d.Day.Equal(dec10) && d.State == recurring.Overdue {
				t.Errorf("Bills shows Dec 10 as Overdue even though Dec 18 paid it: %+v", d)
			}
			if d.DebtID == "card" && d.Day.Equal(jan10) {
				sawJan10 = true
				if d.State == recurring.Settled {
					t.Errorf("Bills shows Jan 10 as Settled from Dec 18's late Dec 10 payment: %+v", d)
				}
				if d.Amount.Amount != -220_00 {
					t.Errorf("Bills Jan 10 amount = %v, want -$220.00", d.Amount)
				}
			}
		}
		if !sawJan10 {
			t.Fatal("Bills agenda did not include Jan 10")
		}

		// Cards: Jan 10 is NOT paid, PaidOn is zero, DueLeast = $220.00.
		cards, err := host.Credit.Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(cards.Cards, func(c credit.Card) bool { return c.AccountID == "card" })
		if idx < 0 {
			t.Fatal("card missing from Credit.Page")
		}
		c := cards.Cards[idx]
		if !c.Due.Equal(jan10) || c.DuePaid || !c.PaidOn.IsZero() || c.DueLeast == nil || c.DueLeast.Amount != 220_00 {
			t.Errorf("Cards: Due=%s DuePaid=%v PaidOn=%s DueLeast=%v, want Jan 10 unpaid $220",
				c.Due.Format(time.DateOnly), c.DuePaid, c.PaidOn.Format(time.DateOnly), c.DueLeast)
		}

		// Debt: Jan 10 is still open with $220.00 next payment (ahead = 0).
		dp, err := host.Debt.Page(t.Context(), debt.View{})
		if err != nil {
			t.Fatal(err)
		}
		rIdx := slices.IndexFunc(dp.Planned.Rows, func(r debt.Row) bool { return r.AccountID == "card" })
		if rIdx < 0 {
			t.Fatal("card missing from Debt.Page")
		}
		if got := dp.Planned.Rows[rIdx].Next; !got.Day.Equal(jan10) || got.Amount.Amount != 220_00 {
			t.Errorf("Debt.Page Next = (%s, %v), want (2027-01-10, $220.00)", got.Day.Format(time.DateOnly), got.Amount)
		}

		// Home Safe-to-Spend (month-end horizon): on Jan 2 (same late Dec 18 payment, Jan 10 inside
		// month-end), Spendable reserves $220.00 for Jan 10 so Left is $1,780.00 (not $2,000.00).
		hostJan, checkAgreeJan := setupHousehold(t, jan2, 220_00, false)
		checkAgreeJan("card late $220 on Jan 2")
		homeJan, err := hostJan.Dashboard.Page(t.Context(), dashboard.View{
			Tiles: map[string]widgetcfg.Config{dashboard.TileBills: {}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if homeJan.Spendable.Bills.Amount != money.New(220_00, "USD") {
			t.Errorf("Home Jan Spendable.Bills = %v, want $220.00", homeJan.Spendable.Bills.Amount)
		}
		if homeJan.Spendable.Left.Amount != money.New(1780_00, "USD") {
			t.Errorf("Home Jan Spendable.Left = %v, want $1,780.00", homeJan.Spendable.Left.Amount)
		}
	})

	t.Run("card and loan both late $220 on Dec 18: Loans, Cards, Bills, Home, Debt, Planning agree", func(t *testing.T) {
		host, checkAgree := setupHousehold(t, dec22, 220_00, true)
		checkAgree("card + loan late $220")

		lp, err := host.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
		if err != nil {
			t.Fatal(err)
		}
		if lp.Loan == nil || lp.Loan.Next == nil || !lp.Loan.Next.Day.Equal(jan10) {
			t.Fatalf("Loans.Page Next = %+v, want Jan 10", lp.Loan)
		}
	})

	t.Run("$440 on Dec 18 pays both Dec 10 and Jan 10; $300 leaves $140 for Jan 10", func(t *testing.T) {
		host440, checkAgree440 := setupHousehold(t, jan2, 440_00, false)
		checkAgree440("late $440")
		home440, err := host440.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if home440.Spendable.Bills.Amount != money.New(0, "USD") {
			t.Errorf("$440: Spendable.Bills = %v, want $0.00", home440.Spendable.Bills.Amount)
		}
		cards440, err := host440.Credit.Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		if !cards440.Cards[0].DuePaid || !cards440.Cards[0].PaidOn.Equal(on(2026, 12, 18)) {
			t.Errorf("$440: Cards DuePaid=%v PaidOn=%s, want true 2026-12-18",
				cards440.Cards[0].DuePaid, cards440.Cards[0].PaidOn.Format(time.DateOnly))
		}

		host300, checkAgree300 := setupHousehold(t, jan2, 300_00, false)
		checkAgree300("late $300")
		home300, err := host300.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if home300.Spendable.Bills.Amount != money.New(140_00, "USD") {
			t.Errorf("$300: Spendable.Bills = %v, want $140.00", home300.Spendable.Bills.Amount)
		}
		if home300.Spendable.Left.Amount != money.New(1860_00, "USD") {
			t.Errorf("$300: Spendable.Left = %v, want $1,860.00", home300.Spendable.Left.Amount)
		}
		dp300, err := host300.Debt.Page(t.Context(), debt.View{})
		if err != nil {
			t.Fatal(err)
		}
		if got := dp300.Planned.Rows[0].Next; !got.Day.Equal(jan10) || got.Amount.Amount != 140_00 {
			t.Errorf("$300: Debt.Page Next = (%s, %v), want (2027-01-10, $140.00)", got.Day.Format(time.DateOnly), got.Amount)
		}
	})

	t.Run("self-healing: marking Dec 10 paid or paying on Jan 10 ends the shift", func(t *testing.T) {
		// 1. Mark Dec 10 as paid -> Dec 18 $220 now counts for Jan 10.
		hostMark, checkAgreeMark := setupHousehold(t, jan2, 220_00, false)
		if _, err := hostMark.Recurring.MarkPaid(t.Context(), "card", dec10); err != nil {
			t.Fatal(err)
		}
		checkAgreeMark("after marking Dec 10 paid")
		homeMark, err := hostMark.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if homeMark.Spendable.Bills.Amount != money.New(0, "USD") {
			t.Errorf("after marking Dec 10 paid: Spendable.Bills = %v, want $0.00", homeMark.Spendable.Bills.Amount)
		}

		// 2. Pay $220 on Jan 10 (on/after due date) -> Jan 10 is paid and next early payment on Jan 20 counts for Feb 10.
		hostHeal, checkAgreeHeal := setupHousehold(t, on(2027, 1, 25), 220_00, false)
		seedTransfer(t, hostHeal, "card-jan", "checking", "card", jan10, 220_00)
		seedTransfer(t, hostHeal, "card-feb-early", "checking", "card", on(2027, 1, 20), 220_00)
		checkAgreeHeal("after paying Jan 10 on time and Feb 10 early")
		cardsHeal, err := hostHeal.Credit.Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		feb10 := on(2027, 2, 10)
		if !cardsHeal.Cards[0].Due.Equal(feb10) || !cardsHeal.Cards[0].DuePaid || !cardsHeal.Cards[0].PaidOn.Equal(on(2027, 1, 20)) {
			t.Errorf("after self-heal: Cards Due=%s DuePaid=%v PaidOn=%s, want Feb 10 paid on 2027-01-20",
				cardsHeal.Cards[0].Due.Format(time.DateOnly), cardsHeal.Cards[0].DuePaid, cardsHeal.Cards[0].PaidOn.Format(time.DateOnly))
		}
	})
}

// TestMarkPaidOnTimeVsSettledByLater checks the 2026-12-29 rule for "Mark as paid" on settled debt
// due dates (repay.Household.MarkAt / SettledByLater) for both a card and a loan:
//   - Settled by an on-time payment: MarkPaid says nothing new and changes nothing (empty receipt,
//     no mark, no interest change).
//   - Settled only because a later payment was pulled back onto it (Dec 18 -> Dec 10): MarkPaid
//     frees Dec 18 for Jan 10 (self-healing, even on Dec 18 itself), rebooks loan interest once per
//     due date, and Undo restores the exact prior due dates, interest, and balance.
func TestMarkPaidOnTimeVsSettledByLater(t *testing.T) {
	on := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	nov10, dec10, dec18 := on(2026, 11, 10), on(2026, 12, 10), on(2026, 12, 18)
	jan2, jan10, feb10 := on(2027, 1, 2), on(2027, 1, 10), on(2027, 2, 10)

	t.Run("card settled on time: MarkPaid is a strict no-op", func(t *testing.T) {
		app, host := emptyHost(t)
		app.SetClock(func() time.Time { return jan2.Add(12 * time.Hour) })
		apr := 19.99
		for _, a := range []domain.Account{
			{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(2440_00, "USD")},
			{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(-1340_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
				CreditLimit: money.New(5000_00, "USD"), MinPayment: money.New(220_00, "USD"),
				DueDayOfMonth: 10, InterestRateAPR: &apr},
		} {
			if err := app.PutAccount(a); err != nil {
				t.Fatal(err)
			}
		}
		seedTransfer(t, host, "c-nov", "checking", "card", on(2026, 11, 8), 220_00)
		seedTransfer(t, host, "c-dec", "checking", "card", dec10, 220_00)

		marked, err := host.Recurring.MarkPaid(t.Context(), "card", dec10)
		if err != nil {
			t.Fatal(err)
		}
		if marked.Changed() {
			t.Fatalf("MarkPaid on on-time settled card due date changed %d records, want 0", len(marked.Changes))
		}
		home, err := host.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if home.Spendable.Bills.Amount != money.New(220_00, "USD") {
			t.Fatalf("Spendable.Bills = %v, want $220.00 (Jan 10 still open)", home.Spendable.Bills.Amount)
		}
	})

	t.Run("card settled only by later payment: MarkPaid frees Dec 18 for Jan 10 and Undo restores", func(t *testing.T) {
		for _, markDay := range []time.Time{jan2, dec18} {
			app, host := emptyHost(t)
			app.SetClock(func() time.Time { return markDay.Add(12 * time.Hour) })
			apr := 19.99
			for _, a := range []domain.Account{
				{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
					Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					OpeningBalance: money.New(2440_00, "USD")},
				{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
					Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					OpeningBalance: money.New(-1340_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
					CreditLimit: money.New(5000_00, "USD"), MinPayment: money.New(220_00, "USD"),
					DueDayOfMonth: 10, InterestRateAPR: &apr},
			} {
				if err := app.PutAccount(a); err != nil {
					t.Fatal(err)
				}
			}
			seedTransfer(t, host, "c-nov", "checking", "card", on(2026, 11, 8), 220_00)
			seedTransfer(t, host, "c-late", "checking", "card", dec18, 220_00)

			marked, err := host.Recurring.MarkPaid(t.Context(), "card", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if !marked.Changed() {
				t.Fatalf("on %s: MarkPaid on late-settled card due date made no changes, want self-healing mark", markDay.Format(time.DateOnly))
			}
			cards, err := host.Credit.Page(t.Context(), credit.View{})
			if err != nil {
				t.Fatal(err)
			}
			if !cards.Cards[0].Due.Equal(jan10) || !cards.Cards[0].DuePaid || !cards.Cards[0].PaidOn.Equal(dec18) {
				t.Fatalf("on %s after MarkPaid: Card Due=%s DuePaid=%v PaidOn=%s, want Jan 10 paid on Dec 18",
					markDay.Format(time.DateOnly), cards.Cards[0].Due.Format(time.DateOnly), cards.Cards[0].DuePaid, cards.Cards[0].PaidOn.Format(time.DateOnly))
			}
			if _, err := host.Kernel.Undo(t.Context(), marked); err != nil {
				t.Fatal(err)
			}
			cardsBack, err := host.Credit.Page(t.Context(), credit.View{})
			if err != nil {
				t.Fatal(err)
			}
			if !cardsBack.Cards[0].Due.Equal(jan10) || cardsBack.Cards[0].DuePaid {
				t.Fatalf("on %s after Undo: Card Due=%s DuePaid=%v, want Jan 10 unpaid",
					markDay.Format(time.DateOnly), cardsBack.Cards[0].Due.Format(time.DateOnly), cardsBack.Cards[0].DuePaid)
			}
		}
	})

	interestOf := func(t *testing.T, host *Host) map[string]int64 {
		t.Helper()
		rows, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, row := range rows {
			if month, ok := strings.CutPrefix(row.ID, repay.InterestPrefix+"loan-"); ok {
				out[month] = -row.Amount.Amount
			}
		}
		return out
	}

	setupLoan := func(t *testing.T, clockDay, secondPayDay time.Time) *Host {
		t.Helper()
		app, host := emptyHost(t)
		now := on(2026, 11, 10).Add(12 * time.Hour)
		app.SetClock(func() time.Time { return now })
		apr := 12.0
		for _, a := range []domain.Account{
			{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(5000_00, "USD")},
			{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
				Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				OpeningBalance: money.New(-10_000_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
				MinPayment: money.New(500_00, "USD"), DueDayOfMonth: 10, InterestRateAPR: &apr},
		} {
			if err := app.PutAccount(a); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := host.Accounts.Transfer(t.Context(), accounts.Transfer{
			ID: "p-nov", FromAccountID: "checking", ToAccountID: "loan", Amount: money.New(500_00, "USD"), Day: nov10,
		}); err != nil {
			t.Fatal(err)
		}
		now = secondPayDay.Add(12 * time.Hour)
		if _, err := host.Accounts.Transfer(t.Context(), accounts.Transfer{
			ID: "p-second", FromAccountID: "checking", ToAccountID: "loan", Amount: money.New(500_00, "USD"), Day: secondPayDay,
		}); err != nil {
			t.Fatal(err)
		}
		now = clockDay.Add(12 * time.Hour)
		return host
	}

	t.Run("loan settled on time: MarkPaid changes nothing (no mark, no interest change)", func(t *testing.T) {
		host := setupLoan(t, jan2, dec10)
		wantInt := map[string]int64{"2026-11": 100_00, "2026-12": 96_00}
		if got := interestOf(t, host); !maps.Equal(got, wantInt) {
			t.Fatalf("before MarkPaid interest = %v, want %v", got, wantInt)
		}
		marked, err := host.Recurring.MarkPaid(t.Context(), "loan", dec10)
		if err != nil {
			t.Fatal(err)
		}
		if marked.Changed() {
			t.Fatalf("MarkPaid on on-time settled loan due date changed %d records, want 0", len(marked.Changes))
		}
		if got := interestOf(t, host); !maps.Equal(got, wantInt) {
			t.Fatalf("after MarkPaid interest = %v, want %v", got, wantInt)
		}
		lp, err := host.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
		if err != nil {
			t.Fatal(err)
		}
		if lp.Loan.Owed.Amount != 9_196_00 || lp.Loan.Next == nil || !lp.Loan.Next.Day.Equal(jan10) {
			t.Fatalf("after MarkPaid: owed=%v next=%+v, want $9,196.00 next Jan 10", lp.Loan.Owed, lp.Loan.Next)
		}
	})

	t.Run("loan settled only by later payment: MarkPaid frees Dec 18 for Jan 10, rebooks exact interest, and Undo restores", func(t *testing.T) {
		for _, markDay := range []time.Time{jan2, dec18} {
			host := setupLoan(t, markDay, dec18)
			wantBefore := map[string]int64{"2026-11": 100_00, "2026-12": 96_00}
			if got := interestOf(t, host); !maps.Equal(got, wantBefore) {
				t.Fatalf("on %s before MarkPaid interest = %v, want %v", markDay.Format(time.DateOnly), got, wantBefore)
			}
			lpBefore, err := host.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
			if err != nil {
				t.Fatal(err)
			}
			if lpBefore.Loan.Owed.Amount != 9_196_00 || lpBefore.Loan.Next == nil || !lpBefore.Loan.Next.Day.Equal(jan10) || lpBefore.Loan.Next.Interest.Amount != 91_96 {
				t.Fatalf("on %s before MarkPaid: owed=%v next=%+v, want $9,196.00 next Jan 10 ($91.96)", markDay.Format(time.DateOnly), lpBefore.Loan.Owed, lpBefore.Loan.Next)
			}

			marked, err := host.Recurring.MarkPaid(t.Context(), "loan", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if !marked.Changed() {
				t.Fatalf("on %s: MarkPaid on late-settled loan due date made no changes, want self-healing mark", markDay.Format(time.DateOnly))
			}
			// Dec 18 moves from Dec 10 to Jan 10. With no payment recorded in CashFlux for Dec 10,
			// Jan 10 carries 2 months of interest (Dec + Jan: 2% of $9,600 = $192.00), leaving
			// $9,600 + $192 - $500 = $9,292.00 owed and Feb 10 open ($92.92 interest).
			wantAfter := map[string]int64{"2026-11": 100_00, "2027-01": 192_00}
			if got := interestOf(t, host); !maps.Equal(got, wantAfter) {
				t.Fatalf("on %s after MarkPaid interest = %v, want %v", markDay.Format(time.DateOnly), got, wantAfter)
			}
			lpAfter, err := host.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
			if err != nil {
				t.Fatal(err)
			}
			if lpAfter.Loan.Owed.Amount != 9_292_00 || lpAfter.Loan.Next == nil || !lpAfter.Loan.Next.Day.Equal(feb10) || lpAfter.Loan.Next.Interest.Amount != 92_92 {
				t.Fatalf("on %s after MarkPaid: owed=%v next=%+v, want $9,292.00 next Feb 10 ($92.92)", markDay.Format(time.DateOnly), lpAfter.Loan.Owed, lpAfter.Loan.Next)
			}

			if _, err := host.Kernel.Undo(t.Context(), marked); err != nil {
				t.Fatal(err)
			}
			if got := interestOf(t, host); !maps.Equal(got, wantBefore) {
				t.Fatalf("on %s after Undo interest = %v, want %v", markDay.Format(time.DateOnly), got, wantBefore)
			}
			lpUndo, err := host.Loans.Page(t.Context(), loans.View{AccountID: "loan"})
			if err != nil {
				t.Fatal(err)
			}
			if lpUndo.Loan.Owed.Amount != 9_196_00 || lpUndo.Loan.Next == nil || !lpUndo.Loan.Next.Day.Equal(jan10) {
				t.Fatalf("on %s after Undo: owed=%v next=%+v, want $9,196.00 next Jan 10", markDay.Format(time.DateOnly), lpUndo.Loan.Owed, lpUndo.Loan.Next)
			}
		}
	})
}

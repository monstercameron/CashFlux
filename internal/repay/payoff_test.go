// SPDX-License-Identifier: MIT

package repay

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// The vectors are from payOff in formal/lean/CashFlux/LoanPages.lean.
func TestOpenBillsMatchTheProvedModel(t *testing.T) {
	seen := 0
	for _, line := range leanvectors.Lines(t, "loan-pages-payments.tsv") {
		if !strings.HasPrefix(line, "2\t") {
			continue
		}
		seen++
		var f []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			f = append(f, n)
		}
		card := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 10}
		h := household(time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), -f[1], nil, nil, nil, card)
		var list []bills.Bill
		for i, ask := range []int64{f[2], f[3], f[4], f[4]} {
			list = append(list, bills.Bill{AccountID: "card", Amount: money.New(ask, "USD"), DueDate: time.Date(2026, time.Month(3+i), 10, 0, 0, 0, 0, time.UTC)})
		}
		got, err := h.payOff(h.Accounts[0], list)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range f[5:9] {
			if got.bills[i].Amount.Amount != want {
				t.Errorf("%s: bill %d asks for %d, want %d", line, i+1, got.bills[i].Amount.Amount, want)
			}
		}
	}
	if seen < 60 {
		t.Fatalf("%d vectors", seen)
	}
}

// Regression test (debt seed 239): passedOver advances an autopost item's NextDue during read-only
// payoff simulation; it must preserve existing Moves so an earlier moved due date does not
// retroactively jump a prior payment into the next month and inflate interest.
func TestPassedOverPreservesMovesDuringPayoffSimulation(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	apr12 := 12.0
	loan := domain.Account{
		ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-180000, "USD"),
		InterestRateAPR: &apr12,
		RateHistory:     []domain.RateChange{{APR: 6.0}, {From: on(7, 28), APR: 12.0}},
		MinPayment:      money.New(77540, "USD"), DueDayOfMonth: 10,
		LiabilitySign: domain.LiabilityNegativeOwed,
	}
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	item := domain.Recurring{
		ID: "a", Label: "Biweekly", Amount: money.New(-38770, "USD"),
		Cadence: domain.CadenceBiweekly, NextDue: on(7, 25),
		Moves:     []domain.DueMove{{From: on(7, 25), To: on(7, 30)}},
		AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(6, 1), Autopost: true,
	}
	rows := []domain.Transaction{
		{ID: "p1", AccountID: "debt", TransferAccountID: "checking", Date: on(7, 8), Amount: money.New(38770, "USD")},
		{ID: InterestPrefix + "debt-2026-07", AccountID: "debt", Date: on(7, 8), Amount: money.New(-900, "USD")},
		{ID: "p2", AccountID: "debt", TransferAccountID: "checking", Date: on(7, 22), Amount: money.New(12923, "USD")},
		{ID: "p3", AccountID: "debt", TransferAccountID: "checking", Date: on(8, 4), Amount: money.New(77540, "USD")},
		{ID: "p4", AccountID: "debt", TransferAccountID: "checking", Date: on(8, 5), Amount: money.New(38770, "USD")},
		{ID: InterestPrefix + "debt-2026-08", AccountID: "debt", Date: on(8, 5), Amount: money.New(-1326, "USD")},
	}
	h := Household{
		Accounts: []domain.Account{chk, loan},
		Items:    []domain.Recurring{item},
		Rows: func(id string) []domain.Transaction {
			if id == "debt" {
				return rows
			}
			return nil
		},
		Stated: func(domain.Account) (int64, bool) { return -14223, true },
		Today:  on(8, 11), Now: on(8, 11),
		Dealt: func(string, time.Time) (bool, error) { return false, nil },
	}
	advanced := h.passedOver(item, on(9, 5))
	if len(advanced.Moves) != 1 || !advanced.Moves[0].From.Equal(on(7, 25)) || !advanced.Moves[0].To.Equal(on(7, 30)) {
		t.Fatalf("passedOver dropped Moves: got %+v, want [{2026-07-25 -> 2026-07-30}]", advanced.Moves)
	}
	got, err := h.asked(loan, on(9, 10))
	if err != nil {
		t.Fatal(err)
	}
	// Remaining balance is 142.23; final payoff bill on 2026-09-05 (or 2026-08-22) must not
	// retroactively re-price August interest from 13.26 to 21.01.
	var total int64
	for _, b := range got.bills {
		total += b.Amount.Amount
	}
	if total > 150_00 {
		t.Fatalf("total asked = %d (> 15000, phantom August interest from dropped Moves); bills = %+v", total, got.bills)
	}
}

// Regression test (debt seed 259): OnTheirDays must keep overdue autopost bills on their due dates
// and include missed overdue occurrences omitted by Ahead, so its final payoff bill matches payOff.
func TestOnTheirDaysPreservesAutopostDatesAndMissedOccurrences(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	apr := 7.25
	debt := domain.Account{
		ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-113060, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(36000, "USD"), DueDayOfMonth: 11,
		LiabilitySign: domain.LiabilityNegativeOwed,
	}
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	items := []domain.Recurring{
		{ID: "a", Label: "First", Amount: money.New(-12000, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(2, 18), AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(2, 1)},
		{ID: "b", Label: "Second", Amount: money.New(-12000, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(2, 28), AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(2, 1)},
		{ID: "c", Label: "Third", Amount: money.New(-12000, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(2, 15), AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(2, 1), Autopost: true},
	}
	rows := []domain.Transaction{
		{ID: InterestPrefix + "debt-2026-02", AccountID: "debt", Date: on(3, 10), Desc: "Interest, estimated", Amount: money.New(-683, "USD")},
		{ID: "p1", AccountID: "debt", TransferAccountID: "checking", TransferGroupID: "g1", Date: on(3, 10), Amount: money.New(12000, "USD")},
		{ID: "p2", AccountID: "debt", TransferAccountID: "checking", TransferGroupID: "g2", Date: on(4, 4), Amount: money.New(12000, "USD")},
	}
	dealt := map[string]time.Time{
		"recurring:c|2026-02-15": on(3, 10),
		"recurring:a|2026-02-18": on(4, 4),
		"recurring:b|2026-02-28": {},
	}
	h := Household{
		Accounts: []domain.Account{chk, debt},
		Items:    items,
		Rows: func(id string) []domain.Transaction {
			if id == "debt" {
				return rows
			}
			return nil
		},
		Stated: func(domain.Account) (int64, bool) { return -89743, true },
		Today:  on(4, 16), Now: on(4, 16).Add(12 * time.Hour),
		Dealt: func(billID string, due time.Time) (bool, error) {
			_, ok := dealt[billID+"|"+due.Format(time.DateOnly)]
			return ok, nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			return dealt[billID+"|"+due.Format(time.DateOnly)], nil
		},
		TakenBack: func(itemID string, due time.Time) (bool, error) {
			return itemID == "a" && due.Equal(on(2, 18)), nil
		},
		ByHand: func(billID string, due time.Time) bool {
			return billID == "recurring:a" && due.Equal(on(2, 18)) || billID == "recurring:c" && due.Equal(on(2, 15))
		},
	}
	for _, cached := range []bool{false, true} {
		cur := h
		if cached {
			cur = h.Remembering()
		}
		open, err := bills.Outstanding(cur.Accounts, cur.Items, cur.Settled, on(4, 16), on(5, 21), cur.Rates)
		if err != nil {
			t.Fatal(err)
		}
		left, err := cur.OnTheirDays(debt, open, nil)
		if err != nil {
			t.Fatal(err)
		}
		asked, err := cur.asked(debt, on(5, 21))
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range open {
			want, ok := asked.of(b)
			if !ok {
				t.Fatalf("cached=%v: asked missing %s %s", cached, b.AccountID, b.DueDate.Format(time.DateOnly))
			}
			if left[i].Amount != want.Amount {
				t.Fatalf("cached=%v: OnTheirDays(%s %s) = %d, want %d", cached, b.AccountID, b.DueDate.Format(time.DateOnly), left[i].Amount, want.Amount)
			}
		}
		if last := left[len(left)-1].Amount; last != 6945 {
			t.Fatalf("cached=%v: final bill = %d, want 6945", cached, last)
		}
	}
}

// Regression test (debt seed 262): simulating the payment of a debt's own overdue bill in
// OnTheirDays must mark that due date settled on its payment day, so it does not consume the next
// month's own bill when an earlier extra bill moved now.first() before today.
func TestOnTheirDaysKeepsDebtOwnNextBillOpenWhenOverduePaidAfterExtraBillDay(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	apr := 3.0
	debt := domain.Account{
		ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-185710, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(60000, "USD"), DueDayOfMonth: 8,
		LiabilitySign: domain.LiabilityNegativeOwed,
	}
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	extra := domain.Recurring{
		ID: "x", Label: "On top", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: on(4, 4), AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(4, 1), Autopost: true,
	}
	rows := []domain.Transaction{
		{ID: "p1", AccountID: "debt", TransferAccountID: "checking", Date: on(3, 8), Amount: money.New(60000, "USD")},
		{ID: InterestPrefix + "debt-2026-03", AccountID: "debt", Date: on(3, 8), Amount: money.New(-464, "USD")},
		{ID: "p2", AccountID: "debt", TransferAccountID: "checking", Date: on(4, 1), Amount: money.New(60000, "USD")},
		{ID: InterestPrefix + "debt-2026-04", AccountID: "debt", Date: on(4, 1), Amount: money.New(-315, "USD")},
		{ID: transfer.RowID(bills.BookingID("x", on(6, 4)), "in"), AccountID: "debt", TransferAccountID: "checking", Date: on(5, 24), Amount: money.New(1659, "USD")},
		{ID: InterestPrefix + "debt-2026-06", AccountID: "debt", Date: on(5, 24), Amount: money.New(-332, "USD")},
	}
	dealt := map[string]time.Time{
		"recurring:x|2026-04-04": {},
		"recurring:x|2026-05-04": {},
		"recurring:x|2026-06-04": on(5, 24),
	}
	h := Household{
		Accounts: []domain.Account{chk, debt},
		Items:    []domain.Recurring{extra},
		Rows: func(id string) []domain.Transaction {
			if id == "debt" {
				return rows
			}
			return nil
		},
		Stated: func(domain.Account) (int64, bool) { return -65162, true },
		Today:  on(6, 5), Now: on(6, 5),
		Dealt: func(billID string, due time.Time) (bool, error) {
			_, ok := dealt[billID+"|"+due.Format(time.DateOnly)]
			return ok, nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			return dealt[billID+"|"+due.Format(time.DateOnly)], nil
		},
	}.Remembering()
	open := []bills.Bill{
		{AccountID: "debt", Amount: money.New(60000, "USD"), DueDate: on(5, 8)},
		{AccountID: "debt", Amount: money.New(60000, "USD"), DueDate: on(6, 8)},
	}
	left, err := h.OnTheirDays(debt, open, nil)
	if err != nil {
		t.Fatal(err)
	}
	if left[0].Amount != 60000 || left[1].Amount != 5162 {
		t.Fatalf("OnTheirDays = [%d, %d], want [60000, 5162]", left[0].Amount, left[1].Amount)
	}
}

// Regression test (debt seed 526): when the next open bill is an autopost bill moved into the next
// calendar month (e.g. Aug 19 -> Sep 3), Begin must resolve rates and booked interest using its
// named due date (Aug 19, already charged), not the moved display date (Sep 3).
func TestBeginUsesNamedDueDateForMovedAutopostBill(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	apr := 3.0
	debt := domain.Account{
		ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-222290, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(72000, "USD"), DueDayOfMonth: 9,
		LiabilitySign: domain.LiabilityNegativeOwed,
	}
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	extra := domain.Recurring{
		ID: "x", Label: "On top", Amount: money.New(-6000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: on(6, 19), Moves: []domain.DueMove{{From: on(8, 19), To: on(9, 3)}},
		AccountID: "checking", PaysAccountID: "debt", CreatedAt: on(6, 1), Autopost: true,
	}
	rows := []domain.Transaction{
		{ID: "p1", AccountID: "debt", TransferAccountID: "checking", Date: on(5, 9), Amount: money.New(72000, "USD")},
		{ID: InterestPrefix + "debt-2026-05", AccountID: "debt", Date: on(5, 9), Amount: money.New(-556, "USD")},
		{ID: transfer.RowID(bills.BookingID("x", on(7, 19)), "in"), AccountID: "debt", TransferAccountID: "checking", Date: on(7, 2), Amount: money.New(1406, "USD")},
		{ID: InterestPrefix + "debt-2026-07", AccountID: "debt", Date: on(7, 2), Amount: money.New(-754, "USD")},
		{ID: "p3", AccountID: "debt", TransferAccountID: "checking", Date: on(7, 18), Amount: money.New(6000, "USD")},
		{ID: "p4", AccountID: "debt", TransferAccountID: "checking", Date: on(8, 11), Amount: money.New(144000, "USD")},
		{ID: InterestPrefix + "debt-2026-08", AccountID: "debt", Date: on(8, 11), Amount: money.New(-360, "USD")},
		{ID: "p5", AccountID: "debt", TransferAccountID: "checking", Date: on(8, 29), Amount: money.New(184, "USD")},
	}
	dealt := map[string]time.Time{
		"recurring:x|2026-07-19": on(7, 2),
		"recurring:x|2026-06-19": on(7, 18),
	}
	h := Household{
		Accounts: []domain.Account{chk, debt},
		Items:    []domain.Recurring{extra},
		Rows: func(id string) []domain.Transaction {
			if id == "debt" {
				return rows
			}
			return nil
		},
		Stated: func(domain.Account) (int64, bool) { return -370, true },
		Today:  on(9, 3), Now: on(9, 3),
		Dealt: func(billID string, due time.Time) (bool, error) {
			_, ok := dealt[billID+"|"+due.Format(time.DateOnly)]
			return ok, nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			return dealt[billID+"|"+due.Format(time.DateOnly)], nil
		},
	}.Remembering()
	open, ok, err := h.Begin(debt, money.New(78000, "USD"))
	if err != nil || !ok {
		t.Fatalf("Begin: ok=%v err=%v", ok, err)
	}
	if len(open.Lines) != 1 || open.Lines[0].Amount != 370 {
		t.Fatalf("Begin lines = %+v, want 1 line of 370", open.Lines)
	}
	if open.Interest == nil || *open.Interest != 0 {
		t.Fatalf("Begin interest = %v, want 0 (moved Aug 19 bill already has 2026-08 interest booked)", open.Interest)
	}
	if len(open.Rates) != 0 {
		t.Fatalf("Begin rates = %v, want empty (2026-08 already charged)", open.Rates)
	}
}

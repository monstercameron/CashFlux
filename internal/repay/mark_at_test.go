// SPDX-License-Identifier: MIT

package repay

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSettledByLaterAndMarkAt(t *testing.T) {
	on := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	nov10, dec10, dec18, jan2 := on(2026, 11, 10), on(2026, 12, 10), on(2026, 12, 18), on(2027, 1, 2)

	card := domain.Account{
		ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		MinPayment: money.New(220_00, "USD"), DueDayOfMonth: 10,
	}
	pay := func(id string, d time.Time, amt int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "card", TransferAccountID: "chk", Date: d, Amount: money.New(amt, "USD")}
	}

	t.Run("non-debt bill always marks at Now", func(t *testing.T) {
		now := jan2.Add(12 * time.Hour)
		h := household(jan2, -900_00, nil, nil, nil, card)
		h.Now = now
		ok, at, err := h.MarkAt("recurring:rent", dec10)
		if err != nil || !ok || !at.Equal(now) {
			t.Fatalf("MarkAt(non-debt) = (%v, %v, %v), want (true, %v, nil)", ok, at, err, now)
		}
	})

	t.Run("open debt due date marks at Now", func(t *testing.T) {
		now := jan2.Add(12 * time.Hour)
		h := household(jan2, -900_00, nil, []domain.Transaction{pay("p1", nov10, 220_00)}, nil, card)
		h.Now = now
		byLater, err := h.SettledByLater("card", dec10)
		if err != nil || byLater {
			t.Fatalf("SettledByLater(open) = (%v, %v), want (false, nil)", byLater, err)
		}
		ok, at, err := h.MarkAt("card", dec10)
		if err != nil || !ok || !at.Equal(now) {
			t.Fatalf("MarkAt(open) = (%v, %v, %v), want (true, %v, nil)", ok, at, err, now)
		}
	})

	t.Run("on-time settled debt due date is a no-op", func(t *testing.T) {
		now := jan2.Add(12 * time.Hour)
		rows := []domain.Transaction{pay("p1", nov10, 220_00), pay("p2", dec10, 220_00)}
		h := household(jan2, -900_00, nil, rows, nil, card)
		h.Now = now
		if byLater, err := h.SettledByLater("card", dec10); err != nil || byLater {
			t.Fatalf("SettledByLater(on-time) = (%v, %v), want (false, nil)", byLater, err)
		}
		if ok, _, err := h.MarkAt("card", dec10); err != nil || ok {
			t.Fatalf("MarkAt(on-time) = (%v, _, %v), want (false, _, nil)", ok, err)
		}
	})

	t.Run("settled only by later payment marks at Now on another day and at due date on payment day", func(t *testing.T) {
		rows := []domain.Transaction{pay("p1", nov10, 220_00), pay("p2", dec18, 220_00)}

		// Different day (Jan 2): marks at Now.
		nowJan := jan2.Add(12 * time.Hour)
		hJan := household(jan2, -900_00, nil, rows, nil, card)
		hJan.Now = nowJan
		if byLater, err := hJan.SettledByLater("card", dec10); err != nil || !byLater {
			t.Fatalf("SettledByLater(late) = (%v, %v), want (true, nil)", byLater, err)
		}
		if ok, at, err := hJan.MarkAt("card", dec10); err != nil || !ok || !at.Equal(nowJan) {
			t.Fatalf("MarkAt(late, Jan 2) = (%v, %v, %v), want (true, %v, nil)", ok, at, err, nowJan)
		}

		// Same day as late payment (Dec 18): marks on due date (Dec 10) so Dec 18 is freed.
		nowDec18 := dec18.Add(12 * time.Hour)
		hSame := household(dec18, -900_00, nil, rows, nil, card)
		hSame.Now = nowDec18
		wantAt := bills.PaidAt(nowDec18, dec10)
		if ok, at, err := hSame.MarkAt("card", dec10); err != nil || !ok || !at.Equal(wantAt) {
			t.Fatalf("MarkAt(late, Dec 18) = (%v, %v, %v), want (true, %v, nil)", ok, at, err, wantAt)
		}
	})

	t.Run("already dealt or paid off is a no-op", func(t *testing.T) {
		rows := []domain.Transaction{pay("p1", nov10, 220_00), pay("p2", dec18, 220_00)}
		hDealt := household(jan2, -900_00, nil, rows, nil, card)
		hDealt.Now = jan2.Add(12 * time.Hour)
		hDealt.Dealt = func(billID string, due time.Time) (bool, error) { return billID == "card" && due.Equal(dec10), nil }
		if ok, _, err := hDealt.MarkAt("card", dec10); err != nil || ok {
			t.Fatalf("MarkAt(already dealt) = (%v, _, %v), want (false, _, nil)", ok, err)
		}

		hZero := household(jan2, 0, nil, rows, nil, card)
		hZero.Now = jan2.Add(12 * time.Hour)
		if ok, _, err := hZero.MarkAt("card", dec10); err != nil || ok {
			t.Fatalf("MarkAt(paid off) = (%v, _, %v), want (false, _, nil)", ok, err)
		}
	})
}

// A loan of $1,500.00 and a bill of $50.00 are due on March 20. $1,500.00 came on that day and $1,409.41 on March 26, of which
// $50.00 count for the bill. Whoever says on March 26 that the bill was paid already gets the same as on March 27: all
// of the later payment is for April, which asks for $90.59 and not for $140.59.
func TestMarkingOnTheDayOfALaterPaymentFreesIt(t *testing.T) {
	march, april := day(2026, 3, 20), day(2026, 4, 20)
	loan := dueLoan("loan", 5_000_00, 1_500_00, 0, 20)
	extra := domain.Recurring{ID: "extra", Label: "More for the loan", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: march, AccountID: "checking", PaysAccountID: "loan", CreatedAt: day(2026, 3, 1)}
	rows := []domain.Transaction{payRow("p1", "loan", march, 1_500_00), payRow("p2", "loan", day(2026, 3, 26), 1_409_41)}
	for _, today := range []time.Time{day(2026, 3, 26), day(2026, 3, 27)} {
		h := household(today, -2_090_59, nil, rows, []domain.Recurring{extra}, loan)
		h.Now = today.Add(12 * time.Hour)
		billID := bills.RecurringBill("extra")
		ok, at, err := h.MarkAt(billID, march)
		if err != nil || !ok {
			t.Fatalf("on %s the mark says nothing new: %v", today.Format(time.DateOnly), err)
		}
		h.Dealt = func(id string, due time.Time) (bool, error) { return id == billID && due.Equal(march), nil }
		h.DealtOn = func(id string, due time.Time) (time.Time, error) {
			if id == billID && due.Equal(march) {
				return day(at.Year(), at.Month(), at.Day()), nil
			}
			return time.Time{}, nil
		}
		payments, err := h.Payments(loan)
		if err != nil {
			t.Fatal(err)
		}
		for due, want := range map[time.Time]int64{march: 1_500_00, april: 1_409_41} {
			if got, err := payments.PaidToward(due); err != nil || got != want {
				t.Errorf("marked on %s, %s got %d, want %d, %v", today.Format(time.DateOnly), due.Format(time.DateOnly), got, want, err)
			}
		}
	}
}

// A card asks for $1,500.00 on March 20, and a bill of $50.00 that pays the card is due on March 20 too.
// $1,500.00 came on March 20 and $1,409.41 on March 26, of which $50.00 count for the bill.
// Marking the bill on March 26 gives the same result as marking it on March 27: all of March 26 goes to
// April, so April asks for $90.59 on the card (and $50.00 on the extra bill), not $140.59.
func TestMarkingCardBillOnTheDayOfALaterPaymentFreesIt(t *testing.T) {
	march, april := day(2026, 3, 20), day(2026, 4, 20)
	card := domain.Account{
		ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		MinPayment: money.New(1_500_00, "USD"), DueDayOfMonth: 20,
	}
	extra := domain.Recurring{ID: "extra", Label: "More for the card", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: march, AccountID: "checking", PaysAccountID: "card", CreatedAt: day(2026, 3, 1)}
	rows := []domain.Transaction{payRow("p1", "card", march, 1_500_00), payRow("p2", "card", day(2026, 3, 26), 1_409_41)}
	billID := bills.RecurringBill("extra")

	// Before the mark: March gets 1,550.00 (1,500.00 + 50.00), April gets 1,359.41 and still asks for 140.59.
	before := household(day(2026, 3, 26), -2_090_59, nil, rows, []domain.Recurring{extra}, card)
	before.Now = day(2026, 3, 26).Add(12 * time.Hour)
	bp, err := before.Payments(card)
	if err != nil {
		t.Fatal(err)
	}
	if bMar, err := bp.PaidToward(march); err != nil || bMar != 1_550_00 {
		t.Fatalf("before mark, march got %d, want 155000, %v", bMar, err)
	}
	if bApr, err := bp.PaidToward(april); err != nil || bApr != 1_359_41 {
		t.Fatalf("before mark, april got %d, want 135941, %v", bApr, err)
	}
	if bRest, err := before.Rest(bills.Bill{AccountID: "card", Amount: money.New(1_500_00, "USD"), DueDate: april, Scheduled: april}); err != nil || bRest.Amount != 140_59 {
		t.Fatalf("before mark, april card rest got %d, want 14059, %v", bRest.Amount, err)
	}

	for _, today := range []time.Time{day(2026, 3, 26), day(2026, 3, 27)} {
		h := household(today, -2_090_59, nil, rows, []domain.Recurring{extra}, card)
		h.Now = today.Add(12 * time.Hour)
		ok, at, err := h.MarkAt(billID, march)
		if err != nil || !ok {
			t.Fatalf("on %s the mark says nothing new: ok=%v err=%v", today.Format(time.DateOnly), ok, err)
		}
		h.Dealt = func(id string, due time.Time) (bool, error) { return id == billID && due.Equal(march), nil }
		h.DealtOn = func(id string, due time.Time) (time.Time, error) {
			if id == billID && due.Equal(march) {
				return day(at.Year(), at.Month(), at.Day()), nil
			}
			return time.Time{}, nil
		}
		payments, err := h.Payments(card)
		if err != nil {
			t.Fatal(err)
		}
		for due, want := range map[time.Time]int64{march: 1_500_00, april: 1_409_41} {
			if got, err := payments.PaidToward(due); err != nil || got != want {
				t.Errorf("marked on %s, %s got %d, want %d, %v", today.Format(time.DateOnly), due.Format(time.DateOnly), got, want, err)
			}
		}
		aprCardRest, err := h.Rest(bills.Bill{AccountID: "card", Amount: money.New(1_500_00, "USD"), DueDate: april, Scheduled: april})
		if err != nil {
			t.Fatal(err)
		}
		aprExtraRest, err := h.Rest(bills.Bill{AccountID: billID, AnchorAccountID: "card", Amount: money.New(50_00, "USD"), DueDate: april, Scheduled: april})
		if err != nil {
			t.Fatal(err)
		}
		if aprCardRest.Amount != 90_59 || aprExtraRest.Amount != 50_00 {
			t.Errorf("marked on %s, april rest card=%d extra=%d, want 9059 and 5000", today.Format(time.DateOnly), aprCardRest.Amount, aprExtraRest.Amount)
		}
	}
}

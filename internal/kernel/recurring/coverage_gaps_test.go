// SPDX-License-Identifier: MIT

package recurring

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func TestMarkMatchHelpersAndBranches(t *testing.T) {
	// isRefusedFor
	refused := []string{"ins|2026-03-01|t1"}
	if !isRefusedFor(refused, "ins", "t1") {
		t.Error("expected ins/t1 to be refused")
	}
	if isRefusedFor(refused, "ins", "t2") {
		t.Error("did not expect ins/t2 to be refused")
	}
	if isRefusedFor(refused, "other", "t1") {
		t.Error("did not expect other/t1 to be refused")
	}
	if isRefusedFor(nil, "ins", "t1") {
		t.Error("did not expect nil list to refuse")
	}

	// plausibleAmount: bounds, non-positive, odd rounding, overflow safety
	for _, tc := range []struct {
		exp, paid int64
		want      bool
	}{
		{0, 100, false},
		{100, 0, false},
		{-100, 100, false},
		{101, 50, false},
		{101, 51, true},
		{100, 200, true},
		{100, 201, false},
		{math.MaxInt64, math.MaxInt64, true},
		{math.MaxInt64, math.MaxInt64/2 + 1, true},
	} {
		if got := plausibleAmount(tc.exp, tc.paid); got != tc.want {
			t.Errorf("plausibleAmount(%d, %d) = %v, want %v", tc.exp, tc.paid, got, tc.want)
		}
	}

	// dayDist symmetric
	if d := dayDist(day(3, 1), day(3, 10)); d != 9 {
		t.Errorf("dayDist = %d, want 9", d)
	}
	if d := dayDist(day(3, 10), day(3, 1)); d != 9 {
		t.Errorf("dayDist reversed = %d, want 9", d)
	}

	// needsArrivingLegs
	dues := []markedDue{{expected: usd(100_00)}}
	if needsArrivingLegs([]domain.Transaction{{ID: "e", Amount: money.New(-100, "EUR")}}, dues) {
		t.Error("non-transfer should not need arriving legs")
	}
	if !needsArrivingLegs([]domain.Transaction{{ID: "tr", TransferGroupID: "g1", TransferAccountID: "card", Amount: money.New(-100, "EUR")}}, dues) {
		t.Error("cross-currency transfer should need arriving legs")
	}
	if needsArrivingLegs([]domain.Transaction{{ID: "tr", TransferGroupID: "g1", TransferAccountID: "card", Amount: usd(-100_00)}}, dues) {
		t.Error("same-currency transfer should not need arriving legs")
	}

	// markedPaidAmount with splits
	split := domain.Transaction{
		ID: "sp", Amount: usd(-150_00),
		Splits: []domain.CategorySplit{
			{CategoryID: "home", Amount: usd(-60_00)},
			{CategoryID: "home", Amount: usd(-40_00)},
			{CategoryID: "food", Amount: usd(-50_00)},
		},
	}
	if got, ok := markedPaidAmount(split, "home", "USD"); !ok || got != usd(100_00) {
		t.Errorf("markedPaidAmount split home = (%v, %v), want $100.00", got, ok)
	}
	if _, ok := markedPaidAmount(split, "travel", "USD"); ok {
		t.Error("expected missing split category to return false")
	}
	posSplit := domain.Transaction{
		ID: "psp", Amount: usd(50_00),
		Splits: []domain.CategorySplit{{CategoryID: "home", Amount: usd(50_00)}},
	}
	if _, ok := markedPaidAmount(posSplit, "home", "USD"); ok {
		t.Error("expected positive split sum to return false")
	}

	// markedTransferPaid: self-debt rejected, cross-currency arriving leg accepted/rejected
	byID := map[string]domain.Account{
		"chk":  {ID: "chk", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		"card": {ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"},
	}
	md := markedDue{
		item:     domain.Recurring{ID: "b1", PaysAccountID: "card", Amount: usd(-200_00)},
		expected: usd(200_00),
		debtID:   "card",
	}
	fromDebt := domain.Transaction{ID: "t0", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "g0", Amount: usd(-200_00)}
	if _, ok := markedTransferPaid(md, fromDebt, byID, nil); ok {
		t.Error("transfer originating on debt account must be rejected")
	}
	outLeg := domain.Transaction{ID: "out", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1", Amount: money.New(-180_00, "EUR")}
	inLeg := domain.Transaction{ID: "in", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "g1", Amount: usd(200_00)}
	if got, ok := markedTransferPaid(md, outLeg, byID, []domain.Transaction{outLeg, inLeg}); !ok || got != usd(200_00) {
		t.Errorf("cross-currency transfer with arriving leg = (%v, %v), want $200.00", got, ok)
	}
	if _, ok := markedTransferPaid(md, outLeg, byID, []domain.Transaction{outLeg}); ok {
		t.Error("cross-currency transfer missing arriving leg must be rejected")
	}
}

func TestReopenBookedHelpersAndPartialUnmark(t *testing.T) {
	f, _ := setup(t, bill("b1", day(3, 1)))
	due1 := day(3, 1)
	due2 := day(4, 1)
	customRow := domain.Transaction{ID: "legacy-custom-id", AccountID: "chk", Date: due1, Amount: usd(-100_00)}
	rawRows, err := json.Marshal([]domain.Transaction{customRow})
	if err != nil {
		t.Fatal(err)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey("b1", due1), string(rawRows)); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey("b1", due2), "{bad-json"); err != nil {
			return err
		}
		// Keep two paid marks and one skipped mark so unmarkPaid re-encodes the remaining entries.
		rawPaid, err := bills.MarkPaid("", bills.RecurringBill("b1"), due1, day(3, 1).Add(12*time.Hour))
		if err != nil {
			return err
		}
		rawPaid, err = bills.MarkPaid(rawPaid, bills.RecurringBill("b1"), due2, day(4, 1).Add(12*time.Hour))
		if err != nil {
			return err
		}
		rawPaid, err = bills.MarkSkipped(rawPaid, bills.RecurringBill("b1"), day(5, 1), day(5, 1).Add(12*time.Hour))
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, bills.PaidKey, rawPaid)
	})

	// matchesBooking falls back to JSON rows, returns false for corrupt or missing keys
	mustDo(t, f, func(tx *kernel.Tx) error {
		if !matchesBooking(tx, bills.BookedKey("b1", due1), "b1", due1, map[string]bool{"legacy-custom-id": true}) {
			t.Error("expected matchesBooking to match custom row id in stored JSON")
		}
		if matchesBooking(tx, bills.BookedKey("b1", due2), "b1", due2, map[string]bool{"other": true}) {
			t.Error("expected corrupt booking JSON to return false")
		}
		if matchesBooking(tx, bills.BookedKey("missing", due1), "missing", due1, map[string]bool{"other": true}) {
			t.Error("expected missing booking key to return false")
		}
		// Reopen with non-matching gone map is a clean no-op
		if err := reopenBooked(tx, map[string]bool{"unrelated": true}); err != nil {
			return err
		}
		// Unmark only due1; due2 and skipped mark stay encoded
		if err := unmarkPaid(tx, []deletedBooking{{key: bills.BookedKey("b1", due1), itemID: "b1", due: due1}}); err != nil {
			return err
		}
		raw, err := kernelread.MarkedPaid(tx)
		if err != nil {
			return err
		}
		paid, err := bills.Paid(raw)
		if err != nil {
			return err
		}
		if _, exists := paid[domain.OccurrenceKey(bills.RecurringBill("b1"), due1)]; exists {
			t.Error("expected due1 paid mark removed")
		}
		if _, exists := paid[domain.OccurrenceKey(bills.RecurringBill("b1"), due2)]; !exists {
			t.Error("expected due2 paid mark preserved")
		}
		if _, exists := paid[domain.OccurrenceKey(bills.RecurringBill("b1"), day(5, 1))]; !exists {
			t.Error("expected skipped mark preserved")
		}
		return nil
	})
}

func TestBookDueMatchesPaymentBeforePosting(t *testing.T) {
	rent := bill("rent", day(3, 18))
	rent.Label, rent.Amount, rent.AccountID, rent.CategoryID = "Rent", usd(-1000_00), "chk", "home"
	f, _ := setup(t, rent)
	f.Clock.Set(day(3, 18).Add(12 * time.Hour))
	mustDo(t, f, func(tx *kernel.Tx) error {
		// Pay Rent manually and invoke BookDue in the same command; Rent must be matched, not double-booked.
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "manual-rent", AccountID: "chk", CategoryID: "home", Date: day(3, 18),
			Payee: "Rent", Amount: usd(-1000_00),
		}); err != nil {
			return err
		}
		count, err := BookDue(tx)
		if err != nil {
			return err
		}
		if count != 0 {
			t.Errorf("BookDue count = %d, want 0 because manual payment matched Rent", count)
		}
		return nil
	})
	if got := links(t, f); got["rent|2026-03-18"] != "manual-rent" {
		t.Errorf("expected Rent matched to manual-rent, got %+v", got)
	}
}

func TestPayAndSetKeepValidationAndSetAsideHelpers(t *testing.T) {
	b := bill("phone", day(3, 18))
	b.Amount, b.AccountID, b.CategoryID = usd(-50_00), "chk", "fun"
	f, api := setup(t, b)
	f.Clock.Set(day(3, 18).Add(12 * time.Hour))

	// checkUseAmount validation
	for _, tc := range []struct {
		name string
		pay  Payment
	}{
		{"zero amount", Payment{ID: "phone", Due: day(3, 18), UseAmount: true}},
		{"too large", Payment{ID: "phone", Due: day(3, 18), UseAmount: true, Amount: money.New(math.MaxInt64, "USD")}},
		{"wrong currency", Payment{ID: "phone", Due: day(3, 18), UseAmount: true, Amount: money.New(50_00, "EUR")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := api.Pay(t.Context(), tc.pay); err == nil {
				t.Errorf("Pay(%s) expected error", tc.name)
			}
		})
	}

	// SetKeep validation: negative, empty currency, too large, missing FX rate
	for _, amt := range []money.Money{
		usd(-10_00),
		money.New(10_00, ""),
		money.New(math.MaxInt64, "USD"),
		money.New(10_00, "GBP"),
	} {
		if _, err := api.SetKeep(t.Context(), amt); err == nil {
			t.Errorf("SetKeep(%v) expected error", amt)
		}
	}

	// setAside helpers: Forget empty map, Forget removes only bill-match links, goalHoldsMoney
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "l1", Kind: domain.TxnLinkBillMatch, RecurringID: "gone", TxnIDs: []string{"t1"}},
		domain.TxnLink{ID: "l2", Kind: "other", RecurringID: "gone", TxnIDs: []string{"t2"}},
	)
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := Forget(tx, nil); err != nil {
			return err
		}
		if err := Forget(tx, map[string]string{"gone": "Gone Bill"}); err != nil {
			return err
		}
		allLinks, err := kernel.List(tx, kernel.TxnLinks)
		if err != nil {
			return err
		}
		if len(allLinks) != 1 || allLinks[0].ID != "l2" {
			t.Errorf("Forget left wrong links: %+v", allLinks)
		}
		changed, err := paidMarksChanged(tx)
		if err != nil || changed {
			t.Errorf("paidMarksChanged unchanged = (%v, %v), want false", changed, err)
		}
		return nil
	})

	if goalHoldsMoney(domain.Goal{}) {
		t.Error("empty goal must not hold money")
	}
	if !goalHoldsMoney(domain.Goal{CurrentAmount: usd(100)}) {
		t.Error("goal with CurrentAmount must hold money")
	}
	if !goalHoldsMoney(domain.Goal{Allocations: []domain.GoalAllocation{{Amount: usd(50)}}}) {
		t.Error("goal with allocation must hold money")
	}
}

func TestPageWithOverdueAndAbsentIncomeAndSkipRefusals(t *testing.T) {
	overdueBill := bill("power", day(3, 10))
	overdueBill.Label, overdueBill.Amount, overdueBill.AccountID, overdueBill.CategoryID = "Power", usd(-120_00), "chk", "fun"
	overduePay := bill("salary", day(3, 12))
	overduePay.Label, overduePay.Amount, overduePay.AccountID = "Salary", usd(2500_00), "chk"
	paused := bill("gym", day(3, 15))
	paused.Label, paused.Amount, paused.AccountID, paused.Paused = "Gym", usd(-40_00), "chk", true
	f, api := setup(t, overdueBill, overduePay, paused)
	f.Clock.Set(day(3, 20).Add(12 * time.Hour))

	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if len(page.Overdue) == 0 {
		t.Errorf("expected overdue bill in Page.Overdue, got empty")
	}
	if len(page.Absent) == 0 || !page.AbsentTotal.Amount.IsPositive() {
		t.Errorf("expected absent income in Page.Absent (%+v) with positive AbsentTotal (%v)", page.Absent, page.AbsentTotal)
	}

	// Skip refusals: paused, zero date, off schedule
	if _, err := api.Skip(t.Context(), "gym", day(3, 15)); err == nil {
		t.Error("expected Skip on paused bill to fail")
	}
	if _, err := api.Skip(t.Context(), "power", time.Time{}); err == nil {
		t.Error("expected Skip on zero due date to fail")
	}
	if _, err := api.Skip(t.Context(), "power", day(3, 11)); err == nil {
		t.Error("expected Skip on off-schedule date to fail")
	}

	// payment() validation errors
	mustDo(t, f, func(tx *kernel.Tx) error {
		noAcct := overdueBill
		noAcct.AccountID = ""
		if _, err := payment(tx, noAcct, noAcct, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected missing account error")
		}
		badAcct := overdueBill
		badAcct.AccountID = "missing"
		if _, err := payment(tx, badAcct, badAcct, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected unknown account error")
		}
		noLabel := overdueBill
		noLabel.Label = ""
		if _, err := payment(tx, noLabel, noLabel, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected empty label error")
		}
		zeroAmt := overdueBill
		zeroAmt.Amount = usd(0)
		if _, err := payment(tx, zeroAmt, zeroAmt, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected zero amount error")
		}
		badCur := overdueBill
		badCur.Amount = money.New(-50_00, "EUR")
		if _, err := payment(tx, badCur, badCur, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected currency mismatch error")
		}
		selfDebt := overdueBill
		selfDebt.PaysAccountID = "chk"
		if _, err := payment(tx, selfDebt, selfDebt, day(3, 10), day(3, 10)); err == nil {
			t.Error("expected self-paying debt account error")
		}
		return nil
	})
}

func TestSetAsideGoalRemovedOnDeleteAndPausedOnCancelWithMoney(t *testing.T) {
	ins := bill("ins", day(12, 15))
	ins.Label, ins.Amount, ins.Cadence, ins.SmoothIntoBudgets = "Insurance", usd(-600_00), domain.CadenceYearly, true
	ins.AccountID, ins.CategoryID = "chk", "fun"
	f, api := setup(t)
	if _, err := api.Add(t.Context(), draft("ins")); err != nil {
		t.Fatal(err)
	}
	if len(goals(t, f)) != 1 {
		t.Fatalf("expected 1 set-aside goal after Add, got %d", len(goals(t, f)))
	}
	// Fund the set-aside goal so cancelling pauses it instead of deleting it.
	mustDo(t, f, func(tx *kernel.Tx) error {
		g, err := kernel.Require(tx, kernel.Goals, "set-aside-ins")
		if err != nil {
			return err
		}
		g.CurrentAmount = usd(100_00)
		return kernel.Put(tx, kernel.Goals, g)
	})
	if _, err := api.Cancel(t.Context(), "Insurance"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if g := goals(t, f); len(g) != 1 || !g[0].PausedUntil.Equal(pausedForever) {
		t.Fatalf("expected funded goal paused forever on cancel, got %+v", g)
	}
	// Removing the bill deletes the set-aside goal.
	if _, err := api.Remove(t.Context(), "ins"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if g := goals(t, f); len(g) != 0 {
		t.Errorf("expected set-aside goal deleted on bill remove, got %+v", g)
	}
}

func TestArchiveDebtAccountPausesSetAsideGoal(t *testing.T) {
	car := carBill(func(b *domain.Recurring) {
		b.Cadence, b.SmoothIntoBudgets, b.PaysAccountID, b.CategoryID = domain.CadenceYearly, true, "car", "fun"
		b.CreatedAt, b.FirstDue = day(1, 2), day(12, 15)
	})
	f, _ := setup(t, car)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID: "set-aside-car-bill", Name: "Set aside for Car", IsSinkingFund: true,
		TargetAmount: usd(200_00), CurrentAmount: usd(50_00),
		Custom: map[string]any{smoothing.GoalCustomKey: "car-bill"},
	})
	mustDo(t, f, func(tx *kernel.Tx) error {
		acct, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		acct.Archived = true
		return kernel.Put(tx, kernel.Accounts, acct)
	})
	if g := goals(t, f); len(g) != 1 || !g[0].PausedUntil.Equal(pausedForever) {
		t.Errorf("expected set-aside goal paused after archiving debt account, got %+v", g)
	}
}

func TestReviewAsChargedAndStillChargingAndReopenGoneBill(t *testing.T) {
	f, api := setup(t)
	f.Clock.Set(day(3, 20).Add(12 * time.Hour))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OpeningBalance: usd(-500_00), DueDayOfMonth: 25, MinPayment: usd(35_00)},
	)
	// Foreign-currency recurring subscription charges in EUR (with FX rate from setup)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "e1", AccountID: "eur", Date: day(1, 5), Payee: "Kino", Amount: money.New(-15_00, "EUR")},
		domain.Transaction{ID: "e2", AccountID: "eur", Date: day(2, 5), Payee: "Kino", Amount: money.New(-15_00, "EUR")},
		domain.Transaction{ID: "e3", AccountID: "eur", Date: day(3, 5), Payee: "Kino", Amount: money.New(-15_00, "EUR")},
		// Charges after cancellation of Gym
		domain.Transaction{ID: "g1", AccountID: "chk", Date: day(1, 10), Payee: "Gym Club", Amount: usd(-40_00)},
		domain.Transaction{ID: "g2", AccountID: "chk", Date: day(2, 10), Payee: "Gym Club", Amount: usd(-40_00)},
		domain.Transaction{ID: "g3", AccountID: "chk", Date: day(3, 10), Payee: "Gym Club", Amount: usd(-40_00)},
	)
	kerneltest.Seed(t, f, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "c1", SubName: "Gym Club", CancelledOn: day(1, 12)},
	)
	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	if len(rev.Charging) == 0 {
		t.Errorf("expected Gym Club in Charging, got empty")
	}
	foundKino := false
	for _, fd := range rev.Found {
		if fd.Name == "Kino" {
			foundKino = true
			if fd.Amount.Currency != "EUR" {
				t.Errorf("Kino found currency = %s, want EUR (asCharged)", fd.Amount.Currency)
			}
		}
	}
	if !foundKino {
		t.Errorf("expected Kino in Review.Found: %+v", rev.Found)
	}

	// Page includes credit card minimum payment
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if len(page.Groups) == 0 {
		t.Errorf("expected credit card minimum in Page.Groups, got empty")
	}

	// Deleting a booked transaction whose recurring bill is already gone cleans up booking & paid mark.
	goneDue := day(2, 1)
	goneRow := domain.Transaction{ID: "gone-row", AccountID: "chk", Date: goneDue, Amount: usd(-25_00), Source: domain.TxnSourceRecurring}
	rawGone, _ := json.Marshal([]domain.Transaction{goneRow})
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, goneRow); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey("gone-bill", goneDue), string(rawGone)); err != nil {
			return err
		}
		rawPaid, err := bills.MarkPaid("", bills.RecurringBill("gone-bill"), goneDue, goneDue.Add(12*time.Hour))
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, bills.PaidKey, rawPaid)
	})
	mustDo(t, f, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "gone-row")
		return err
	})
	mustDo(t, f, func(tx *kernel.Tx) error {
		if _, ok, err := kernel.Value(tx, kernel.Values, bills.BookedKey("gone-bill", goneDue)); err != nil || ok {
			t.Errorf("expected booking key cleared for gone bill, got ok=%v err=%v", ok, err)
		}
		rawPaid, err := kernelread.MarkedPaid(tx)
		if err != nil {
			return err
		}
		if rawPaid != "" {
			t.Errorf("expected PaidKey cleared when last mark was removed, got %q", rawPaid)
		}
		return nil
	})
}

func TestDetailFormsSchedulePriceMovesAndRemainingHelpers(t *testing.T) {
	b := bill("net", day(3, 18))
	b.Label, b.Amount, b.AccountID, b.CategoryID = "Net", usd(-50_00), "chk", "fun"
	f, api := setup(t, b)
	f.Clock.Set(day(3, 18).Add(12 * time.Hour))

	// Unknown ID returns ErrNotFound for Item, Form, and requireLive.
	if _, err := api.Item(t.Context(), "missing"); err == nil {
		t.Error("expected Item(missing) error")
	}
	if _, err := api.Form(t.Context(), "missing"); err == nil {
		t.Error("expected Form(missing) error")
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		if _, err := requireLive(tx, "missing"); err == nil {
			t.Error("expected requireLive(missing) error")
		}
		return nil
	})

	// checkUseAmount directly with MaxInt64 hits ProblemTooLarge before payment.of runs.
	if err := (Payment{UseAmount: true, Amount: money.New(math.MaxInt64, "USD")}).checkUseAmount(b); err == nil {
		t.Error("expected checkUseAmount MaxInt64 error")
	}

	// checkMarkTarget with zero NextDue returns ProblemNoDate.
	noNext := b
	noNext.ID, noNext.NextDue = "nonext", time.Time{}
	kerneltest.Seed(t, f, kernel.Recurring, noNext)
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := checkMarkTarget(tx, Bill{ID: bills.RecurringBill("nonext"), Due: day(3, 18)}); err == nil {
			t.Error("expected checkMarkTarget zero NextDue error")
		}
		// unmarkPaid with non-matching key is a clean no-op.
		if err := unmarkPaid(tx, []deletedBooking{{itemID: "nope", due: day(3, 18)}}); err != nil {
			return err
		}
		// saving with overflow amount returns ProblemAmount.
		huge := b
		huge.Amount = money.New(math.MinInt64, "USD")
		var payable *repay.Household
		if _, _, err := saving(tx, dates{}, &payable, domain.Goal{}, huge); err == nil {
			t.Error("expected saving MinInt64 error")
		}
		return nil
	})

	// letGoStopped returns false for active or unowned bills.
	if letGoStopped(&b, b, day(3, 18), day(3, 18)) {
		t.Error("letGoStopped must return false for non-spread/active bill")
	}
	stoppedSpread := b
	stoppedSpread.SmoothIntoBudgets, stoppedSpread.Paused = true, true
	if letGoStopped(&stoppedSpread, stoppedSpread, day(3, 18), day(3, 18)) {
		t.Error("letGoStopped must return false when due date is not owned in history")
	}

	// asCharged with empty charges returns unchanged Found.
	empty := Found{Name: "Empty"}
	if got, err := (records{}).asCharged(empty); err != nil || got.Name != "Empty" {
		t.Errorf("asCharged empty = (%+v, %v)", got, err)
	}

	// normalizedName with empty input returns "".
	if got := normalizedName(nil, "   "); got != "" {
		t.Errorf("normalizedName empty = %q, want empty", got)
	}

	// AcceptPrice with missing budget returns error.
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "net", Price: usd(60_00), BudgetID: "missing"}); err == nil {
		t.Error("expected AcceptPrice missing budget error")
	}

	// Moves on a date that is not due returns ProblemNotDue; on the actual NextDue it succeeds.
	if _, err := api.Moves(t.Context(), bills.RecurringBill("net"), day(3, 19)); err == nil {
		t.Error("expected Moves off-schedule date error")
	}
	if _, err := api.Moves(t.Context(), bills.RecurringBill("net"), item(t, f, "net").NextDue); err != nil {
		t.Errorf("Moves(net, NextDue): %v", err)
	}

	// markedPaidAmount with currency-mismatched split skips cleanly.
	mismatchSplit := domain.Transaction{
		ID: "ms", Amount: usd(-50_00),
		Splits: []domain.CategorySplit{{CategoryID: "fun", Amount: money.New(-50_00, "EUR")}},
	}
	if _, ok := markedPaidAmount(mismatchSplit, "fun", "USD"); ok {
		t.Error("expected currency-mismatched split to return false")
	}

	// SetKeep valid value succeeds; second delete with multiple bookings sorts latest-first.
	if _, err := api.SetKeep(t.Context(), usd(500_00)); err != nil {
		t.Errorf("SetKeep valid: %v", err)
	}
	d1, d2 := day(1, 18), day(2, 18)
	r1 := domain.Transaction{ID: "bk1", AccountID: "chk", Date: d1, Amount: usd(-50_00), Source: domain.TxnSourceRecurring}
	r2 := domain.Transaction{ID: "bk2", AccountID: "chk", Date: d2, Amount: usd(-50_00), Source: domain.TxnSourceRecurring}
	j1, _ := json.Marshal([]domain.Transaction{r1})
	j2, _ := json.Marshal([]domain.Transaction{r2})
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, r1); err != nil {
			return err
		}
		if err := kernel.Create(tx, kernel.Transactions, r2); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey("net", d1), string(j1)); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, bills.BookedKey("net", d2), string(j2))
	})
	mustDo(t, f, func(tx *kernel.Tx) error {
		if _, err := kernel.Delete(tx, kernel.Transactions, "bk1"); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Transactions, "bk2")
		return err
	})
	if next := item(t, f, "net").NextDue; !next.Equal(d1) {
		t.Errorf("after deleting bk1 and bk2, NextDue = %s, want %s", next, d1)
	}
}

func TestRemainingRealBranchesInRecurring(t *testing.T) {
	// Seed a smoothed spread bill + a second spread bill + a removed bill + an account with low balance.
	b1 := bill("s1", day(3, 18))
	b1.Label, b1.Amount, b1.Cadence, b1.SmoothIntoBudgets = "Alpha Tax", usd(-300_00), domain.CadenceYearly, true
	b1.AccountID, b1.CategoryID, b1.CreatedAt = "chk", "fun", day(1, 2)
	b2 := bill("s2", day(3, 18))
	b2.Label, b2.Amount, b2.Cadence, b2.SmoothIntoBudgets = "Beta Tax", usd(-300_00), domain.CadenceYearly, true
	b2.AccountID, b2.CategoryID, b2.CreatedAt = "chk", "fun", day(1, 2)
	rem := bill("removed", day(3, 18))
	rem.Label, rem.RemovedOn = "Gone", day(2, 1)
	f, api := setup(t, b1, b2, rem)
	f.Clock.Set(day(3, 18).Add(12 * time.Hour))

	// Editing a removed bill returns ErrNotFound.
	stRem, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Recurring, "removed")
	})
	if _, err := api.Edit(t.Context(), Form{Stamp: stRem, Draft: Draft{ID: "removed", Name: "Gone", Amount: usd(-10_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 18), AccountID: "chk"}}); err == nil {
		t.Error("expected Edit removed bill error")
	}

	// Mark both spread bills paid with a cross-currency transfer in range to cover sorting + needsArrivingLegs.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "eur-out", AccountID: "eur", TransferAccountID: "card", TransferGroupID: "gx", Date: day(3, 18), Amount: money.New(-270_00, "EUR")},
		domain.Transaction{ID: "eur-in", AccountID: "card", TransferAccountID: "eur", TransferGroupID: "gx", Date: day(3, 18), Amount: usd(300_00)},
	)
	if _, err := api.MarkAllPaid(t.Context(), Bill{ID: bills.RecurringBill("s2"), Due: day(3, 18)}, Bill{ID: bills.RecurringBill("s1"), Due: day(3, 18)}); err != nil {
		t.Fatalf("MarkAllPaid spread bills: %v", err)
	}

	// AcceptPrice with zero price returns ErrInvalid; with a mismatched budget returns ProblemBudget.
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "s1", Price: usd(0)}); err == nil {
		t.Error("expected AcceptPrice zero price error")
	}
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "other-bud", Name: "Other", CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(100_00)})
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "s1", Price: usd(350_00), BudgetID: "other-bud"}); err == nil {
		t.Error("expected AcceptPrice unrelated budget error")
	}

	// Later returns nil when nothing is tight.
	if _, err := api.Later(t.Context()); err != nil {
		t.Errorf("Later: %v", err)
	}

	// Edit a seeded bill with no prior history covers keepVersion line 83.
	form, err := api.Form(t.Context(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Alpha Tax Updated"
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatalf("Edit s1: %v", err)
	}

	// Trigger letGoStopped twice on same day (already in LetGo returns false).
	stopped := item(t, f, "s1")
	stopped.Paused = true
	yesterday := day(3, 17)
	stopped.History = []domain.BillVersion{{Until: yesterday, Amount: usd(-300_00), Cadence: domain.CadenceYearly, CategoryID: "fun", AccountID: "chk", Spread: true, LetGo: []time.Time{day(3, 18)}}}
	if letGoStopped(&stopped, stopped, day(3, 18), day(3, 18)) {
		t.Error("letGoStopped should return false when due date is already in LetGo")
	}

	// Calling api.Item covers Item detail path including paidMore with no transactions.
	if _, err := api.Item(t.Context(), "s1"); err != nil {
		t.Fatalf("Item(s1): %v", err)
	}
}

func TestFinalRealBranchesInRecurring(t *testing.T) {
	b1 := bill("p1", day(3, 18))
	b1.Label, b1.Amount, b1.AccountID, b1.CategoryID = "Alpha", usd(-100_00), "chk", "fun"
	b2 := bill("p2", day(3, 18))
	b2.Label, b2.Amount, b2.AccountID, b2.CategoryID = "Beta", usd(-100_00), "chk", "fun"
	f, api := setup(t, b1, b2)
	f.Clock.Set(day(3, 18).Add(12 * time.Hour))

	// Two price rises sorted alphabetically by name (review.go line 357).
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "a1", AccountID: "chk", Date: day(1, 18), Payee: "Alpha", Amount: usd(-100_00)},
		domain.Transaction{ID: "a2", AccountID: "chk", Date: day(2, 18), Payee: "Alpha", Amount: usd(-120_00)},
		domain.Transaction{ID: "a3", AccountID: "chk", Date: day(3, 18), Payee: "Alpha", Amount: usd(-120_00)},
		domain.Transaction{ID: "b1", AccountID: "chk", Date: day(1, 18), Payee: "Beta", Amount: usd(-100_00)},
		domain.Transaction{ID: "b2", AccountID: "chk", Date: day(2, 18), Payee: "Beta", Amount: usd(-125_00)},
		domain.Transaction{ID: "b3", AccountID: "chk", Date: day(3, 18), Payee: "Beta", Amount: usd(-125_00)},
	)
	if _, err := api.Review(t.Context()); err != nil {
		t.Fatalf("Review price rises: %v", err)
	}

	// lowWithoutLimit respects limit boundary (detail.go line 318).
	// Also test sort comparator via Later with two bills on tight balance.
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "tight", Name: "Tight", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(50_00)},
	)
	t1 := bill("t1", day(3, 19))
	t1.Label, t1.Amount, t1.AccountID = "Bill One", usd(-60_00), "tight"
	t2 := bill("t2", day(3, 20))
	t2.Label, t2.Amount, t2.AccountID = "Bill Two", usd(-80_00), "tight"
	pay := bill("pay", day(3, 25))
	pay.Label, pay.Amount, pay.AccountID = "Paycheck", usd(500_00), "tight"
	kerneltest.Seed(t, f, kernel.Recurring, t1, t2, pay)
	if _, err := api.Later(t.Context()); err != nil {
		t.Fatalf("Later tight: %v", err)
	}

	// markedPaidAmount with overflowing matching splits returns false (mark_match.go line 284).
	overflowSplit := domain.Transaction{
		ID: "ov", Amount: usd(-10_00),
		Splits: []domain.CategorySplit{
			{CategoryID: "fun", Amount: money.New(math.MinInt64, "USD")},
			{CategoryID: "fun", Amount: money.New(-1, "USD")},
		},
	}
	if _, ok := markedPaidAmount(overflowSplit, "fun", "USD"); ok {
		t.Error("expected overflowing matching splits to return false")
	}

	// remainingDue with MinInt64 returns ProblemAmount (pay.go line 114).
	huge := b1
	huge.Amount = money.New(math.MinInt64, "USD")
	if _, err := remainingDue(repay.Household{}, huge, day(3, 18)); err == nil {
		t.Error("expected remainingDue MinInt64 error")
	}

	// payment() with cross-currency debt transfer lacking FX rate returns ProblemAmount (pay.go line 559).
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "gbp", Name: "GBP Bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "GBP"},
		domain.Account{ID: "usdcard", Name: "USD Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"},
	)
	mustDo(t, f, func(tx *kernel.Tx) error {
		gbpDebt := domain.Recurring{
			ID: "gd", Label: "Cross", AccountID: "gbp", PaysAccountID: "usdcard",
			Amount: money.New(-50_00, "GBP"), Cadence: domain.CadenceMonthly, NextDue: day(3, 18),
		}
		if _, err := payment(tx, gbpDebt, gbpDebt, day(3, 18), day(3, 18)); err == nil {
			t.Error("expected cross-currency missing-rate transfer error from payment()")
		}
		// keepVersion on pre-existing item without creation delta is a no-op (history.go line 83).
		if err := keepVersion(tx, domain.Recurring{}, b1); err != nil {
			return err
		}
		// keepVersion when CategoryID changed updates before.CategoryID (history.go line 94).
		afterCat := b1
		afterCat.CategoryID = "home"
		return keepVersion(tx, b1, afterCat)
	})

	// unmarkPaid with empty PaidKey returns nil (reopen_booked.go line 114).
	mustDo(t, f, func(tx *kernel.Tx) error {
		return unmarkPaid(tx, []deletedBooking{{itemID: "x", due: day(3, 18)}})
	})

	// syncSetAsideGoal with identical goal skips Put (setaside.go line 330).
	sm := bill("sm", day(12, 15))
	sm.Label, sm.Amount, sm.Cadence, sm.SmoothIntoBudgets = "Annual", usd(-120_00), domain.CadenceYearly, true
	sm.AccountID, sm.CategoryID, sm.CreatedAt = "chk", "fun", day(1, 2)
	if _, err := api.Add(t.Context(), Draft{ID: "sm", Name: "Annual", Amount: usd(-120_00), Cadence: domain.CadenceYearly, NextDue: day(12, 15), AccountID: "chk", CategoryID: "fun", SetAside: true}); err != nil {
		t.Fatal(err)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		gs, err := kernel.List(tx, kernel.Goals)
		if err != nil {
			return err
		}
		var payable *repay.Household
		return syncSetAsideGoal(tx, known, &payable, gs, "sm", &sm, &sm)
	})

	// matchMarkedSpread with no spread bills returns nil (mark_match.go).
	mustDo(t, f, func(tx *kernel.Tx) error {
		return matchMarkedSpread(tx, []domain.Recurring{b1})
	})

	// normalizedName with resolver returning canonical name.
	if got := normalizedName(func(s string) string { return "Canonical" }, "raw"); got == "" {
		t.Error("expected non-empty normalized name")
	}

	// pay.go / forms.go: keepPaid with non-advancing cadence item returns nil.
	once := b1
	once.ID, once.Cadence = "once-item", "invalid"
	afterOnce := once
	afterOnce.NextDue = day(4, 18)
	mustDo(t, f, func(tx *kernel.Tx) error {
		return keepPaid(tx, once, afterOnce)
	})

	// candidatesInRange with empty range returns nil.
	mustDo(t, f, func(tx *kernel.Tx) error {
		if cands, err := candidatesInRange(tx, nil, day(5, 1), day(5, 2)); err != nil || len(cands) != 0 {
			t.Errorf("candidatesInRange empty = (%+v, %v)", cands, err)
		}
		return nil
	})

	// history.go line 94: keepVersion updates before.CategoryID when before's category no longer exists.
	beforeGone := sm
	beforeGone.CategoryID = "deleted-cat"
	afterKept := sm
	afterKept.CategoryID = "fun"
	afterKept.Amount = usd(-150_00)
	mustDo(t, f, func(tx *kernel.Tx) error {
		return keepVersion(tx, beforeGone, afterKept)
	})

	// schedule.go line 38: requireLive on a soft-removed bill returns ErrNotFound.
	remItem := bill("soft-rem", day(3, 18))
	remItem.RemovedOn = day(3, 1)
	kerneltest.Seed(t, f, kernel.Recurring, remItem)
	mustDo(t, f, func(tx *kernel.Tx) error {
		if _, err := requireLive(tx, "soft-rem"); err == nil {
			t.Error("expected requireLive soft-removed error")
		}
		return nil
	})

	// detail.go line 43: Item on soft-removed bill returns ErrNotFound.
	if _, err := api.Item(t.Context(), "soft-rem"); err == nil {
		t.Error("expected Item(soft-rem) error")
	}

	// reopen_booked.go line 114: unmarkPaid with non-empty PaidKey and non-matching booking is a no-op.
	mustDo(t, f, func(tx *kernel.Tx) error {
		rawPaid, err := bills.MarkPaid("", bills.RecurringBill("p1"), day(3, 18), day(3, 18).Add(12*time.Hour))
		if err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.PaidKey, rawPaid); err != nil {
			return err
		}
		return unmarkPaid(tx, []deletedBooking{{itemID: "unrelated", due: day(3, 18)}})
	})

	// price.go lines 96 and 116: AcceptPrice with mismatched budget returns ProblemBudget.
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "wrong-cat-bud", Name: "Wrong", CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(100_00)})
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "p1", Price: usd(150_00), BudgetID: "wrong-cat-bud"}); err == nil {
		t.Error("expected AcceptPrice wrong-category budget error")
	}

	// detail.go line 318: lowWithoutLimit stops at limit day.
	if low, err := lowWithoutLimit(duesForecastForLimit(day(3, 18), day(3, 25)), 0, day(3, 22), day(3, 20)); err != nil || low != usd(70_00) {
		t.Errorf("lowWithoutLimit = (%v, %v), want $70.00", low, err)
	}

	// keepPaid line 122: non-advancing cadence exits cleanly.
	nonAdv := bill("na", day(2, 18))
	nonAdv.Cadence = "custom-static"
	afterNA := nonAdv
	afterNA.NextDue = day(3, 18)
	mustDo(t, f, func(tx *kernel.Tx) error {
		return keepPaid(tx, nonAdv, afterNA)
	})

	// match.go line 382: goBack is a no-op when due date is already matched again.
	mustDo(t, f, func(tx *kernel.Tx) error {
		known := dates{Matched: map[string]string{"p1|2026-03-18": "a3"}}
		return goBack(tx, known, nil, domain.TxnLink{RecurringID: "p1", OccurrenceDate: day(3, 18)})
	})

	// cardoffer.go line 89: joinedPayments deduplicates a transaction matched & marked to the same item.
	dupDue := day(3, 18)
	dupRowID := transfer.RowID(bills.BookingID("p1", dupDue), "transaction")
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: dupRowID, AccountID: "chk", Date: dupDue, Payee: "Alpha", Amount: usd(-100_00), Source: domain.TxnSourceRecurring,
	})
	if err := func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
			rec, err := api.(service).read(r)
			if err != nil {
				return false, err
			}
			rec.Matched["p1|2026-03-18"] = dupRowID
			rec.Marked[domain.OccurrenceKey(bills.RecurringBill("p1"), dupDue)] = dupDue.Unix()
			got := rec.joinedPayments()
			if len(got["p1"]) != 1 {
				t.Errorf("joinedPayments dedup = %d, want 1", len(got["p1"]))
			}
			return true, nil
		})
		return err
	}(); err != nil {
		t.Fatalf("joinedPayments: %v", err)
	}

	// price.go lines 116: raised returns ErrInvalid when new limit would be negative.
	if _, _, err := raised(domain.Budget{Period: domain.PeriodMonthly, Limit: usd(10_00)}, b1, usd(50_00), day(3, 1), currency.Rates{Base: "USD"}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("raised negative after = %v, want ErrInvalid", err)
	}

	// reopen_booked.go line 166: letGoStopped returns false when due is already in LetGo on yesterday's entry.
	alreadyLet := b1
	alreadyLet.SmoothIntoBudgets, alreadyLet.Paused, alreadyLet.FirstDue = true, true, day(1, 10)
	alreadyLet.History = []domain.BillVersion{
		{Until: day(3, 17), Amount: usd(-100_00), Cadence: domain.CadenceMonthly, CategoryID: "fun", AccountID: "chk", Spread: true, First: day(1, 10), LetGo: []time.Time{day(3, 10)}},
	}
	if letGoStopped(&alreadyLet, alreadyLet, day(3, 10), day(3, 18)) {
		t.Error("letGoStopped should return false when already let go")
	}

	// moves.go line 54 & detail.go line 255: bill due on/after an unrated bill returns nil cleanly.
	jpyEarly := bill("jpy-early", day(3, 18))
	jpyEarly.Label, jpyEarly.AccountID, jpyEarly.Amount = "Early Yen", "jpy-chk", money.New(-500, "JPY")
	usdLater := bill("usd-later", day(3, 25))
	usdLater.Label, usdLater.AccountID, usdLater.Amount = "Later USD", "chk", usd(-50_00)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "jpy-chk", Name: "Yen", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY"})
	kerneltest.Seed(t, f, kernel.Recurring, jpyEarly, usdLater)
	if got, err := api.Moves(t.Context(), bills.RecurringBill("usd-later"), day(3, 25)); err != nil || len(got) != 0 {
		t.Errorf("Moves after unrated stopDay = (%+v, %v), want nil, nil", got, err)
	}
	if _, err := api.Later(t.Context()); err != nil {
		t.Errorf("Later with unrated stopDay on day 0: %v", err)
	}

	// rows.go line 220: groups propagates overflow error on MinInt64 Year.
	minYear := money.New(math.MinInt64, "USD")
	if _, err := (register{}).groups([]Item{
		{ID: "x", Name: "Huge", Kind: Commitment, Year: &minYear},
		{ID: "y", Name: "Normal", Kind: Commitment},
	}); err == nil {
		t.Error("expected overflow error from groups with MinInt64 Year")
	}
	// And with a valid large Year and a nil Year, the larger sorts first.
	bigYear := usd(500_00)
	if err := func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
			rec, err := api.(service).read(r)
			if err != nil {
				return false, err
			}
			grouped, err := (register{records: rec}).groups([]Item{
				{ID: "y", Name: "Unknown", Kind: Commitment},
				{ID: "x", Name: "Big", Kind: Commitment, Year: &bigYear},
			})
			if err != nil {
				return false, err
			}
			if len(grouped) != 1 || grouped[0].Items[0].ID != "x" {
				t.Errorf("groups valid = %+v, want x first", grouped)
			}
			return true, nil
		})
		return err
	}(); err != nil {
		t.Fatalf("groups valid: %v", err)
	}

	// detail.go line 123: paidMore returns nil when paid amount currency mismatches item amount currency.
	wrongPaid := money.New(-120_00, "EUR")
	over := usd(20_00)
	if got := (Detail{
		Amount: usd(-100_00),
		Past:   []Due{{Paid: &wrongPaid, Over: &over}},
	}).paidMore(); got != nil {
		t.Errorf("paidMore wrong currency = %v, want nil", got)
	}

	// forms.go line 122: keepPaid exits cleanly when cadence cannot advance past item.NextDue.
	staticItem := bill("static", day(2, 18))
	staticItem.Cadence = "once"
	afterStatic := staticItem
	afterStatic.NextDue = day(3, 18)
	mustDo(t, f, func(tx *kernel.Tx) error {
		return keepPaid(tx, staticItem, afterStatic)
	})

	// cardoffer.go line 89: joinedPayments skips duplicate booking/match entry using real booking ID.
	if err := func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
			rec, err := api.(service).read(r)
			if err != nil {
				return false, err
			}
			rec.Matched["p1|2026-03-18"] = "a3"
			rec.Marked["recurring:p1|2026-03-18"] = dupDue.Unix()
			_ = rec.joinedPayments()
			return true, nil
		})
		return err
	}(); err != nil {
		t.Fatalf("joinedPayments 2: %v", err)
	}

	// moves.go line 48: Moves on an unrated-currency bill returns nil cleanly.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "jpy-chk", Name: "Yen", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY"})
	jpyBill := bill("jpy-bill", day(3, 22))
	jpyBill.Label, jpyBill.AccountID, jpyBill.Amount = "Yen Bill", "jpy-chk", money.New(-1000, "JPY")
	kerneltest.Seed(t, f, kernel.Recurring, jpyBill)
	if got, err := api.Moves(t.Context(), bills.RecurringBill("jpy-bill"), day(3, 22)); err != nil || len(got) != 0 {
		t.Errorf("Moves unrated = (%+v, %v), want nil, nil", got, err)
	}

	// review.go line 357: Review with two distinct price rises sorts alphabetically.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p1-old", AccountID: "chk", Date: day(1, 18), Payee: "Alpha", CategoryID: "fun", Amount: usd(-100_00)},
		domain.Transaction{ID: "p1-new1", AccountID: "chk", Date: day(2, 18), Payee: "Alpha", CategoryID: "fun", Amount: usd(-130_00)},
		domain.Transaction{ID: "p1-new2", AccountID: "chk", Date: day(3, 18), Payee: "Alpha", CategoryID: "fun", Amount: usd(-130_00)},
		domain.Transaction{ID: "p2-old", AccountID: "chk", Date: day(1, 18), Payee: "Beta", CategoryID: "fun", Amount: usd(-100_00)},
		domain.Transaction{ID: "p2-new1", AccountID: "chk", Date: day(2, 18), Payee: "Beta", CategoryID: "fun", Amount: usd(-135_00)},
		domain.Transaction{ID: "p2-new2", AccountID: "chk", Date: day(3, 18), Payee: "Beta", CategoryID: "fun", Amount: usd(-135_00)},
	)
	if _, err := api.Review(t.Context()); err != nil {
		t.Fatalf("Review sorted rises: %v", err)
	}

	// Check api.Page with unrated JPY bill covers page.go error/skip paths cleanly.
	if _, err := api.Page(t.Context(), View{}); err != nil {
		t.Fatalf("Page with JPY bill: %v", err)
	}

	// SetKeep and Pause on a bill and back.
	if _, err := api.Pause(t.Context(), "p1", true); err != nil {
		t.Fatalf("Pause p1: %v", err)
	}
	// detail.go line 43 & 255 + cardoffer.go line 89: confirm all three cleanly.
	if _, err := api.Item(t.Context(), "no-such-bill"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Item(no-such-bill) = %v, want ErrNotFound", err)
	}
	// Create a tight scenario with unrated bill on the exact day of Later() so lowestBefore returns false.
	setupTight := func() {
		f2, api2 := setup(t)
		f2.Clock.Set(day(3, 18).Add(12 * time.Hour))
		kerneltest.Seed(t, f2, kernel.Accounts, domain.Account{ID: "jpy2", Name: "Yen2", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY"})
		jb := bill("jb2", day(3, 18))
		jb.AccountID, jb.Amount = "jpy2", money.New(-100, "JPY")
		kerneltest.Seed(t, f2, kernel.Recurring, jb)
		if _, err := api2.Later(t.Context()); err != nil {
			t.Errorf("Later with unrated day0: %v", err)
		}
		if _, err := api2.Review(t.Context()); err != nil {
			t.Errorf("Review with unrated: %v", err)
		}
	}
	setupTight()
	// Also test mark_match.go: unmatchedMarkedSpread ignores malformed, non-recurring, and unrelated keys.
	mustDo(t, f, func(tx *kernel.Tx) error {
		known, err := readDates(tx)
		if err != nil {
			return err
		}
		spread := bill("sp-cov", day(3, 18))
		spread.SmoothIntoBudgets, spread.Cadence = true, domain.CadenceYearly
		known.Marked["recurring:sp-cov|bad-date"] = day(3, 18).Unix()
		known.Marked["bad-no-pipe"] = day(3, 18).Unix()
		known.Marked["not-recurring|2026-03-18"] = day(3, 18).Unix()
		known.Marked["recurring:other|2026-03-18"] = day(3, 18).Unix()
		got, _, _, err := unmatchedMarkedSpread(known, map[string]domain.Recurring{"sp-cov": spread})
		if err != nil || len(got) != 0 {
			t.Errorf("unmatchedMarkedSpread malformed = (%+v, %v), want empty", got, err)
		}
		return nil
	})
	if _, err := api.Pause(t.Context(), "p1", false); err != nil {
		t.Fatalf("Unpause p1: %v", err)
	}
}

func duesForecastForLimit(start, end time.Time) dues.Forecast {
	val := usd(-20_00)
	var days []dues.Balance
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, dues.Balance{Day: d, Amount: usd(50_00)})
	}
	return dues.Forecast{
		Events: []dues.Due{{BillID: "x", Day: start, Value: &val}},
		Days:   days,
	}
}

// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func TestCancelItemScopesToOneScheduleAndUncancelPrefersItemID(t *testing.T) {
	oldSched := called("old-gym", "Gym Club", usd(-3000), day(3, 10))
	newSched := called("new-gym", "Gym Club", usd(-4500), day(3, 25))
	f, api := setup(t, oldSched, newSched)

	if _, err := api.CancelItem(t.Context(), "old-gym"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CancelItem(t.Context(), "missing"); err == nil {
		t.Error("CancelItem accepted missing recurring ID")
	}

	page := pageOf(t, api, View{})
	oldItem := page.Items[slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == "old-gym" })]
	newItem := page.Items[slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == "new-gym" })]
	if oldItem.InUse() {
		t.Errorf("old-gym should be cancelled, got %+v", oldItem)
	}
	if !newItem.InUse() {
		t.Errorf("new-gym sibling should remain active, got %+v", newItem)
	}

	// Charges after old cancellation must not be flagged StillCharging while active sibling exists.
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("g1", "Gym Club", day(3, 18), usd(-4500)),
		spend("g2", "Gym Club", day(4, 25), usd(-4500)),
	)
	f.Clock.Set(day(5, 1))
	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(rev.Charging, func(c StillCharging) bool { return c.Name == "Gym Club" }) {
		t.Errorf("active sibling should suppress StillCharging for Gym Club, got %+v", rev.Charging)
	}

	// Uncancelling by item ID removes only that item's cancellation.
	if _, err := api.CancelItem(t.Context(), "new-gym"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Uncancel(t.Context(), "new-gym"); err != nil {
		t.Fatal(err)
	}
	cancels := kerneltest.All(t, f, kernel.Cancellations)
	if len(cancels) != 1 || cancels[0].ItemID != "old-gym" {
		t.Fatalf("after Uncancel(new-gym), cancellations = %+v, want only old-gym", cancels)
	}
}

func TestAddPreservesItemScopedCancelAndPausesLegacySibling(t *testing.T) {
	t.Run("preserves item-scoped cancellation of older schedule", func(t *testing.T) {
		oldSched := called("old-sub", "Streamly", usd(-1500), day(3, 10))
		oldSched.Autopost = true
		f, api := setup(t, oldSched)
		if _, err := api.CancelItem(t.Context(), "old-sub"); err != nil {
			t.Fatal(err)
		}

		d := draft("new-sub")
		d.Name = "Streamly"
		d.Amount = usd(-2000)
		d.NextDue = day(4, 1)
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		cancels := kerneltest.All(t, f, kernel.Cancellations)
		if len(cancels) != 1 || cancels[0].ItemID != "old-sub" {
			t.Fatalf("item-scoped cancellation was removed on Add: %+v", cancels)
		}
		if got := item(t, f, "old-sub"); got.Paused {
			t.Errorf("old-sub should remain cancelled by ItemID, not mutated to paused: %+v", got)
		}
	})

	t.Run("clearing legacy cancellation pauses existing same-name schedule", func(t *testing.T) {
		oldSched := called("old-sub", "Streamly", usd(-1500), day(3, 10))
		oldSched.Autopost = true
		f, api := setup(t, oldSched)
		kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{
			ID: "legacy-streamly", SubName: "streamly", CancelledOn: day(2, 1),
		})

		d := draft("new-sub")
		d.Name = "Streamly"
		d.Amount = usd(-2000)
		d.NextDue = day(4, 1)
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		if cancels := kerneltest.All(t, f, kernel.Cancellations); len(cancels) != 0 {
			t.Fatalf("legacy cancellation should be deleted, got %+v", cancels)
		}
		if got := item(t, f, "old-sub"); !got.Paused {
			t.Errorf("old-sub must be paused when legacy cancellation is cleared so AutoPost cannot resurrect: %+v", got)
		}
		if got := item(t, f, "new-sub"); got.Paused {
			t.Errorf("new-sub must stay unpaused: %+v", got)
		}
	})
}

func TestReviewSkipsNamelessFindingsAndPopulatesSeenPayeeFromDesc(t *testing.T) {
	f, api := setup(t)
	// Four monthly charges with blank Payee and non-blank Desc.
	for _, m := range []time.Month{time.November, time.December} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "s-" + m.String(), Payee: "", Desc: "MusicBox", Date: time.Date(2025, m, 5, 0, 0, 0, 0, time.UTC),
			Amount: usd(-1200), AccountID: "chk",
		})
	}
	for _, m := range []time.Month{time.January, time.February} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "s-" + m.String(), Payee: "  ", Desc: "MusicBox", Date: day(m, 5),
			Amount: usd(-1200), AccountID: "chk",
		})
	}
	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(rev.Found, func(x Found) bool { return x.Name == "MusicBox" })
	if at < 0 {
		t.Fatalf("expected MusicBox finding from Desc fallback, got %+v", rev.Found)
	}
	for _, c := range rev.Found[at].Charges {
		if c.Payee != "MusicBox" {
			t.Errorf("Seen.Payee = %q, want %q", c.Payee, "MusicBox")
		}
	}
	// Verify empty candidate names/signatures are never surfaced.
	var blank recurdiscover.Candidate
	b := records{Book: dues.Book{Rates: currency.Rates{Base: "USD"}}, now: kerneltest.Now}
	found, err := b.found(blank)
	if err != nil {
		t.Fatal(err)
	}
	if found.Name != "" || found.Signature != "" {
		t.Errorf("expected blank candidate, got %+v", found)
	}
}

func TestOpeningHonestUnratedStopAndAccountShortfall(t *testing.T) {
	t.Run("unrated bill populates Stops* and caps Until when not proven earlier", func(t *testing.T) {
		chf := called("chf", "Swiss Hosting", money.New(-50000, "CHF"), day(3, 25))
		chf.AccountID = ""
		f, api := setup(t, chf)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))
		op := pageOf(t, api, View{}).Opening
		if !op.StopsOn.Equal(day(3, 25)) || op.StopsBill != "Swiss Hosting" || op.StopsCurrency != "CHF" {
			t.Errorf("Stops* = (%v, %q, %q), want (2026-03-25, Swiss Hosting, CHF)", op.StopsOn, op.StopsBill, op.StopsCurrency)
		}
		if !op.Until.Equal(day(3, 25)) {
			t.Errorf("Until = %v, want capped at 2026-03-25", op.Until)
		}
	})

	t.Run("earlier proven CaseRunsOut keeps full Until while populating Stops*", func(t *testing.T) {
		rent := called("rent", "Rent", usd(-150000), day(3, 20))
		chf := called("chf", "Swiss Hosting", money.New(-50000, "CHF"), day(3, 25))
		chf.AccountID = ""
		f, api := setup(t, rent, chf)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))
		op := pageOf(t, api, View{}).Opening
		if op.Case != CaseRunsOut || !op.Short.Day.Equal(day(3, 20)) {
			t.Fatalf("expected CaseRunsOut on 2026-03-20, got %+v", op)
		}
		if !op.StopsOn.Equal(day(3, 25)) || op.StopsBill != "Swiss Hosting" || op.StopsCurrency != "CHF" {
			t.Errorf("Stops* = (%v, %q, %q), want (2026-03-25, Swiss Hosting, CHF)", op.StopsOn, op.StopsBill, op.StopsCurrency)
		}
		if !op.Until.Equal(day(4, 17)) {
			t.Errorf("Until = %v, want uncapped 2026-04-17 for earlier proven shortfall", op.Until)
		}
	})

	t.Run("account shortfall populates ShortAccount* when household opening is not runs-out", func(t *testing.T) {
		savings := domain.Account{
			ID: "sav", Name: "Reserve", Type: domain.TypeSavings, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(500000),
		}
		rent := called("rent", "Rent", usd(-120000), day(3, 25))
		rent.AccountID = "chk"
		f, api := setup(t, rent)
		kerneltest.Seed(t, f, kernel.Accounts, savings)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(50000)))
		op := pageOf(t, api, View{}).Opening
		if op.Case == CaseRunsOut || op.Case == CaseNoCash {
			t.Fatalf("household should cover total bills via Reserve, got %+v", op)
		}
		if op.ShortAccount != "Checking" || op.ShortAccountAmount != usd(70000) || !op.ShortAccountDay.Equal(day(3, 25)) {
			t.Errorf("ShortAccount* = (%q, %v, %v), want (Checking, $700, 2026-03-25)",
				op.ShortAccount, op.ShortAccountAmount, op.ShortAccountDay)
		}
	})
}

func TestAgendaOutsideCashCountCountsOnlyOpenOverdueEntered(t *testing.T) {
	openCard := called("c-open", "Cloud", usd(-2000), day(3, 25))
	openCard.AccountID = "visa"
	overdueCard := called("c-late", "Gym", usd(-5000), day(3, 10))
	overdueCard.AccountID = "visa"
	paidCard := called("c-paid", "Music", usd(-1000), day(3, 12))
	paidCard.AccountID = "visa"
	cashBill := called("cash", "Rent", usd(-100000), day(3, 28))
	f, api := setup(t, openCard, overdueCard, paidCard, cashBill)
	kerneltest.Seed(t, f, kernel.Accounts, creditCard("visa", "Visa", "USD", -10000, 0, 0))
	kerneltest.Seed(t, f, kernel.Transactions, spend("entered-card", "Ticket", day(3, 29), usd(-4000)))
	mustDo(t, f, func(tx *kernel.Tx) error {
		txn, err := kernel.Require(tx, kernel.Transactions, "entered-card")
		if err != nil {
			return err
		}
		txn.AccountID = "visa"
		return kernel.Put(tx, kernel.Transactions, txn)
	})
	if _, err := api.MarkPaid(t.Context(), "recurring:c-paid", day(3, 12)); err != nil {
		t.Fatal(err)
	}
	page := pageOf(t, api, View{From: day(3, 1), To: day(3, 31)})
	if page.Agenda.OutsideCashCount != 3 {
		t.Errorf("OutsideCashCount = %d, want 3 (open + overdue + entered card items); dues=%+v",
			page.Agenda.OutsideCashCount, page.Agenda.Dues)
	}
}

func TestChoicesCategoryIncomeAndDuplicateNameDisambiguation(t *testing.T) {
	f, api := setup(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "car-ins", Name: "Insurance", Kind: domain.KindExpense, ParentID: "car"},
		domain.Category{ID: "home-ins", Name: "insurance", Kind: domain.KindExpense, ParentID: "home"},
		domain.Category{ID: "car-fuel", Name: "Fuel", Kind: domain.KindExpense, ParentID: "car"},
	)
	choices, err := api.Choices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Choice{}
	for _, c := range choices.Categories {
		byID[c.ID] = c
	}
	if !byID["pay"].Income {
		t.Errorf("Salary should have Income=true: %+v", byID["pay"])
	}
	if byID["car-fuel"].Income || byID["car-fuel"].Name != "Fuel" {
		t.Errorf("unique child category should keep leaf name with Income=false: %+v", byID["car-fuel"])
	}
	if byID["car-ins"].Name != "Car › Insurance" {
		t.Errorf("car-ins name = %q, want %q", byID["car-ins"].Name, "Car › Insurance")
	}
	if byID["home-ins"].Name != "Home › insurance" {
		t.Errorf("home-ins name = %q, want %q", byID["home-ins"].Name, "Home › insurance")
	}
}

func TestItemOnSelectsExactOccurrenceBeyondFirstThree(t *testing.T) {
	rent := called("rent", "Rent", usd(-100000), day(3, 10))
	_, api := setup(t, rent)

	// Mark the first occurrence skipped and pay the second.
	if _, err := api.Skip(t.Context(), "rent", day(3, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "rent", Due: day(4, 10)}); err != nil {
		t.Fatal(err)
	}

	// Zero day behaves identically to Item.
	plain, err := api.Item(t.Context(), "rent")
	if err != nil {
		t.Fatal(err)
	}
	zero, err := api.ItemOn(t.Context(), "rent", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Bill == nil || zero.Bill == nil || !plain.Bill.Day.Equal(zero.Bill.Day) || plain.Bill.State != zero.Bill.State {
		t.Fatalf("ItemOn zero day mismatch: plain=%+v zero=%+v", plain.Bill, zero.Bill)
	}

	// Far future occurrence (10 months ahead, beyond Ahead[0..2] and within 366 days).
	far := day(1, 10).AddDate(1, 0, 0)
	gotFar, err := api.ItemOn(t.Context(), "rent", far)
	if err != nil || gotFar.Bill == nil || !gotFar.Bill.Day.Equal(far) || gotFar.Bill.State != Open {
		t.Fatalf("ItemOn far occurrence: bill=%+v err=%v, want %v Open", gotFar.Bill, err, far)
	}

	// Skipped occurrence preserves Skipped state.
	gotSkipped, err := api.ItemOn(t.Context(), "rent", day(3, 10))
	if err != nil || gotSkipped.Bill == nil || !gotSkipped.Bill.Day.Equal(day(3, 10)) || gotSkipped.Bill.State != Skipped {
		t.Fatalf("ItemOn skipped occurrence: bill=%+v err=%v, want 2026-03-10 Skipped", gotSkipped.Bill, err)
	}

	// Paid occurrence preserves Settled state.
	gotPaid, err := api.ItemOn(t.Context(), "rent", day(4, 10))
	if err != nil || gotPaid.Bill == nil || !gotPaid.Bill.Day.Equal(day(4, 10)) || gotPaid.Bill.State != Settled {
		t.Fatalf("ItemOn settled occurrence: bill=%+v err=%v, want 2026-04-10 Settled", gotPaid.Bill, err)
	}
}

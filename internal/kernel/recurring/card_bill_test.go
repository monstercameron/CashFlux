// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

func creditCard(id, name, code string, balance, minPay int64, dueDay int) domain.Account {
	return domain.Account{
		ID: id, Name: name, Currency: code, Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(balance, code), MinPayment: money.New(minPay, code), DueDayOfMonth: dueDay,
	}
}

func TestCreditCardBillEndToEnd(t *testing.T) {
	f, api := setup(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	card := creditCard("acct-card", "Rewards Credit Card", "USD", -500_00, 125_00, 10)
	eurCard := creditCard("eur-card", "Euro Card", "EUR", -200_00, 50_00, 15)
	closedCard := creditCard("closed-card", "Old Card", "USD", -100_00, 25_00, 20)
	closedCard.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, card, eurCard, closedCard)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "seed-cash", AccountID: "chk", Date: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		Desc: "Opening", Amount: usd(42_685_54),
	})

	// Choices offers active credit cards (USD and EUR), and excludes closed cards and loans.
	choices, err := api.Choices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	hasAccount := func(id string) bool {
		return slices.ContainsFunc(choices.Accounts, func(c Choice) bool { return c.ID == id })
	}
	if !hasAccount("chk") || !hasAccount("acct-card") || !hasAccount("eur-card") {
		t.Fatalf("Choices missing active cards: %+v", choices.Accounts)
	}
	if hasAccount("closed-card") || hasAccount("car") {
		t.Fatalf("Choices should exclude closed cards and loans: %+v", choices.Accounts)
	}

	// Add a USD card bill (DoorDash -$90 on Dec 30) and a EUR card bill (Berlin Gym -€85 on Dec 31).
	addRec, err := api.Add(t.Context(), Draft{
		ID: "doordash", Name: "DoorDash", Amount: usd(-90_00), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC), AccountID: "acct-card",
	})
	if err != nil {
		t.Fatalf("Add USD card bill: %v", err)
	}
	if _, err := api.Add(t.Context(), Draft{
		ID: "berlin-gym", Name: "Berlin Gym", Amount: money.New(-85_00, "EUR"), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC), AccountID: "eur-card",
	}); err != nil {
		t.Fatalf("Add EUR card bill: %v", err)
	}

	// Due list, forecast, and calendar keep both bills OutsideCash so cash is not double-counted.
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	page, err := api.Page(t.Context(), View{From: dec1, To: dec31})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(page.Forecast.OutsideCash, func(d Due) bool { return d.ItemID == "doordash" && d.OutsideCash && d.Way == PayNow }) {
		t.Errorf("DoorDash missing from OutsideCash: %+v", page.Forecast.OutsideCash)
	}
	if !slices.ContainsFunc(page.Forecast.OutsideCash, func(d Due) bool { return d.ItemID == "berlin-gym" && d.OutsideCash && d.Way == PayNow }) {
		t.Errorf("Berlin Gym missing from OutsideCash: %+v", page.Forecast.OutsideCash)
	}
	if slices.ContainsFunc(page.Forecast.Events, func(d Due) bool { return d.ItemID == "doordash" || d.ItemID == "berlin-gym" }) {
		t.Errorf("card bills should not appear in cash Forecast.Events: %+v", page.Forecast.Events)
	}
	// On Dec 30 cash stays $42,685.54 (unchanged by DoorDash).
	for _, dayBal := range page.Forecast.Days {
		if dayBal.Day.Equal(time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC)) && dayBal.Amount != usd(42_685_54) {
			t.Errorf("Dec 30 cash = %v, want $42,685.54", dayBal.Amount)
		}
	}
	// Calendar agenda shows both bills on their dates, while ToPay leaves them out of cash.
	if !slices.ContainsFunc(page.Agenda.Dues, func(d Due) bool { return d.ItemID == "doordash" && d.OutsideCash }) {
		t.Errorf("DoorDash missing from calendar Agenda.Dues: %+v", page.Agenda.Dues)
	}
	if !page.Agenda.ToPay.Amount.IsZero() {
		t.Errorf("Agenda.ToPay counted card bills as cash: %v", page.Agenda.ToPay.Amount)
	}

	// "You can spend" (safespend.Owe) leaves out card bills; only cash bills and card minimums count.
	owed, err := safespend.Owe(
		kerneltest.All(t, f, kernel.Accounts),
		kerneltest.All(t, f, kernel.Recurring),
		nil,
		time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC),
		currency.Rates{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(owed.All()) != 0 {
		t.Errorf("safespend.Owe included card bills due in Dec: %+v", owed.All())
	}

	// Reminders read dues.Book.Ahead, which still includes the card bills so reminders fire.
	ahead, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, f.Kernel.Now())
		if err != nil {
			return nil, err
		}
		return book.Ahead(dec31)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ahead, func(d dues.Due) bool { return d.ItemID == "doordash" && d.BillID != "" }) {
		t.Errorf("card bill missing from dues.Ahead (reminders): %+v", ahead)
	}

	// Recording a payment books the expense directly on the credit card, and Undo restores everything.
	paid, err := api.Pay(t.Context(), Payment{ID: "doordash", Due: time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("Pay on card: %v", err)
	}
	txns := booked(t, f)
	idx := slices.IndexFunc(txns, func(tx domain.Transaction) bool { return tx.AccountID == "acct-card" && tx.Desc == "DoorDash" })
	if idx < 0 || txns[idx].Amount != usd(-90_00) {
		t.Fatalf("expected -$90.00 booked on acct-card, got %+v", txns)
	}
	if _, err := f.Undo(t.Context(), paid.Receipt); err != nil {
		t.Fatalf("Undo pay on card: %v", err)
	}
	if slices.ContainsFunc(booked(t, f), func(tx domain.Transaction) bool { return tx.AccountID == "acct-card" && tx.Desc == "DoorDash" }) {
		t.Errorf("Undo did not remove card payment")
	}

	// Recording a payment on the EUR card books -€85.00 on eur-card.
	eurPaid, err := api.Pay(t.Context(), Payment{ID: "berlin-gym", Due: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("Pay on EUR card: %v", err)
	}
	if !slices.ContainsFunc(booked(t, f), func(tx domain.Transaction) bool {
		return tx.AccountID == "eur-card" && tx.Amount == money.New(-85_00, "EUR")
	}) {
		t.Errorf("expected -€85.00 booked on eur-card, got %+v", booked(t, f))
	}
	if _, err := f.Undo(t.Context(), eurPaid.Receipt); err != nil {
		t.Fatalf("Undo EUR card pay: %v", err)
	}

	// Matching links an imported credit card charge to the card bill.
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "card-charge-1", AccountID: "acct-card", Date: time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC),
			Payee: "DoorDash", Desc: "DoorDash", Amount: usd(-90_00), Source: domain.TxnSourceImported,
		})
	})
	if got := links(t, f); got["doordash|2026-12-30"] != "card-charge-1" {
		t.Errorf("card charge did not match card bill: %v", got)
	}

	// Undo of adding a card bill removes it cleanly (after removing the card charge that linked to it).
	mustDo(t, f, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "card-charge-1")
		return err
	})
	if _, err := f.Undo(t.Context(), addRec); err != nil {
		t.Fatalf("Undo add card bill: %v", err)
	}
	if slices.ContainsFunc(kerneltest.All(t, f, kernel.Recurring), func(r domain.Recurring) bool { return r.ID == "doordash" }) {
		t.Errorf("Undo did not remove added card bill")
	}
}

func TestClosedCardCannotBeBookedOrNewlyAssigned(t *testing.T) {
	f, api := setup(t)
	closed := creditCard("closed-card", "Old Card", "USD", -100_00, 25_00, 10)
	closed.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, closed)

	// Adding a new bill on a closed card is refused.
	d := Draft{ID: "new-closed", Name: "Sub", Amount: usd(-15_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 20), AccountID: "closed-card"}
	_, err := api.Add(t.Context(), d)
	refused(t, err, ProblemAccount)

	// Existing bill whose card was later closed stays OutsideCash and asks for an account (PayAsk, not PayNow).
	existing := domain.Recurring{ID: "old-sub", Label: "Legacy Sub", Amount: usd(-15_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 18), AccountID: "closed-card", Autopost: true}
	kerneltest.Seed(t, f, kernel.Recurring, existing)

	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(page.Forecast.OutsideCash, func(d Due) bool { return d.ItemID == "old-sub" })
	if i < 0 || page.Forecast.OutsideCash[i].Way != PayAsk {
		t.Fatalf("closed card bill should be OutsideCash with PayAsk, got %+v", page.Forecast.OutsideCash)
	}

	// Paying directly onto the closed card is refused; paying with an active account works.
	_, err = api.Pay(t.Context(), Payment{ID: "old-sub", Due: day(3, 18)})
	refused(t, err, ProblemAccount)

	// PostDue refuses to book onto the closed card and emits a notice.
	posted, err := api.PostDue(t.Context())
	if err != nil || posted.Count != 0 || len(posted.Notices) != 1 || posted.Notices[0].Code != NoticeNotPosted {
		t.Fatalf("PostDue on closed card = %+v, %v", posted, err)
	}

	// Unrelated edit succeeds when Autopost is off; enabling Autopost on a closed card is refused.
	form, err := api.Form(t.Context(), "old-sub")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Legacy Sub Renamed"
	form.PostsItself = false
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatalf("unrelated edit on closed-card bill failed: %v", err)
	}
	form, _ = api.Form(t.Context(), "old-sub")
	form.PostsItself = true
	_, err = api.Edit(t.Context(), form)
	refused(t, err, ProblemAccount)

	// Recording a payment with an active account succeeds.
	if _, err := api.Pay(t.Context(), Payment{ID: "old-sub", Due: day(3, 18), AccountID: "chk"}); err != nil {
		t.Fatalf("Pay with replacement active account failed: %v", err)
	}
}

func TestCardOfferForBillsThatLostTheirAccount(t *testing.T) {
	f, api := setup(t)
	cardA := creditCard("card-a", "Rewards Credit Card", "USD", -400_00, 50_00, 15)
	cardB := creditCard("card-b", "Travel Card", "USD", -100_00, 25_00, 20)
	closed := creditCard("card-closed", "Closed Card", "USD", -50_00, 25_00, 25)
	closed.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, cardA, cardB, closed)

	// 1. Bill without account whose unlinked payments were all on card-a -> offered.
	dd := domain.Recurring{ID: "dd", Label: "DoorDash", Amount: usd(-90_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25)}
	// 2. Bill without account whose matched payments were all on card-a -> offered even if payee differs.
	cloud := domain.Recurring{ID: "cloud", Label: "Cloudbox", Amount: usd(-14_99), Cadence: domain.CadenceMonthly, NextDue: day(3, 28)}
	// 3. Bill without account paid on two accounts (card-a + chk) -> NOT offered.
	mixed := domain.Recurring{ID: "mixed", Label: "Coffee Club", Amount: usd(-12_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25)}
	// 4. Bill without account paid only from checking -> NOT offered.
	cashOnly := domain.Recurring{ID: "cash-only", Label: "Water", Amount: usd(-40_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25)}
	// 5. Bill without account paid on a closed card -> NOT offered.
	onClosed := domain.Recurring{ID: "on-closed", Label: "Old Gym", Amount: usd(-30_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25)}
	// 6. Bill that already has an account -> NOT offered.
	hasAcct := domain.Recurring{ID: "has-acct", Label: "Spotify", Amount: usd(-11_99), Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "card-a"}

	kerneltest.Seed(t, f, kernel.Recurring, dd, cloud, mixed, cashOnly, onClosed, hasAcct)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-dd-1", AccountID: "card-a", Date: day(2, 10), Payee: "DoorDash", Desc: "DoorDash", Amount: usd(-90_00)},
		domain.Transaction{ID: "t-dd-2", AccountID: "card-a", Date: day(3, 10), Payee: "DoorDash", Desc: "DoorDash", Amount: usd(-90_00)},
		domain.Transaction{ID: "t-cloud-1", AccountID: "card-a", Date: day(2, 28), Payee: "CLOUDBOX INC", Desc: "CLOUDBOX", Amount: usd(-14_99)},
		domain.Transaction{ID: "t-mix-1", AccountID: "card-a", Date: day(2, 5), Payee: "Coffee Club", Amount: usd(-12_00)},
		domain.Transaction{ID: "t-mix-2", AccountID: "chk", Date: day(3, 5), Payee: "Coffee Club", Amount: usd(-12_00)},
		domain.Transaction{ID: "t-water-1", AccountID: "chk", Date: day(2, 15), Payee: "Water", Amount: usd(-40_00)},
		domain.Transaction{ID: "t-old-1", AccountID: "card-closed", Date: day(2, 1), Payee: "Old Gym", Amount: usd(-30_00)},
		domain.Transaction{ID: "t-spot-1", AccountID: "card-a", Date: day(2, 20), Payee: "Spotify", Amount: usd(-11_99)},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("cloud", day(2, 28), "t-cloud-1", day(2, 28)))

	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []CardOffer{
		{ItemID: "cloud", Name: "Cloudbox", CardID: "card-a", Card: "Rewards Credit Card", Count: 1},
		{ItemID: "dd", Name: "DoorDash", CardID: "card-a", Card: "Rewards Credit Card", Count: 2},
	}
	if !slices.Equal(rev.CardOffers, want) {
		t.Fatalf("CardOffers = %+v, want %+v", rev.CardOffers, want)
	}
	// Nothing was changed without the person.
	if item(t, f, "dd").AccountID != "" || item(t, f, "cloud").AccountID != "" {
		t.Fatalf("Review mutated bill accounts without confirmation")
	}

	// Detail also carries CardOffer.
	det, err := api.Item(t.Context(), "dd")
	if err != nil || det.CardOffer == nil || det.CardOffer.CardID != "card-a" {
		t.Fatalf("Item(dd).CardOffer = %+v, %v", det.CardOffer, err)
	}

	// Accepting assigns the card and removes the offer; Undo puts AccountID back to "".
	useRec, err := api.UseCard(t.Context(), "dd", "card-a")
	if err != nil {
		t.Fatalf("UseCard: %v", err)
	}
	if got := item(t, f, "dd").AccountID; got != "card-a" {
		t.Fatalf("after UseCard, AccountID = %q, want card-a", got)
	}
	// Trying to assign a different card once already set conflicts.
	if _, err := api.UseCard(t.Context(), "dd", "card-b"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("UseCard on bill with account: got %v, want ErrConflict", err)
	}
	if _, err := f.Undo(t.Context(), useRec); err != nil {
		t.Fatalf("Undo UseCard: %v", err)
	}
	if got := item(t, f, "dd").AccountID; got != "" {
		t.Fatalf("after Undo UseCard, AccountID = %q, want empty", got)
	}

	// Dismissing offers the card at most once; Undo restores the offer.
	disRec, err := api.DismissCardOffer(t.Context(), "cloud")
	if err != nil {
		t.Fatalf("DismissCardOffer: %v", err)
	}
	rev, err = api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(rev.CardOffers, func(o CardOffer) bool { return o.ItemID == "cloud" }) {
		t.Errorf("dismissed card offer still returned: %+v", rev.CardOffers)
	}
	if item(t, f, "cloud").AccountID != "" {
		t.Errorf("DismissCardOffer changed AccountID")
	}
	if _, err := f.Undo(t.Context(), disRec); err != nil {
		t.Fatalf("Undo DismissCardOffer: %v", err)
	}
	rev, err = api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rev.CardOffers, func(o CardOffer) bool { return o.ItemID == "cloud" }) {
		t.Errorf("Undo DismissCardOffer did not restore offer: %+v", rev.CardOffers)
	}

	// Invalid UseCard and DismissCardOffer requests are refused or idempotent.
	_, err = api.UseCard(t.Context(), "dd", "chk")
	refused(t, err, ProblemAccount)
	_, err = api.UseCard(t.Context(), "dd", "card-closed")
	refused(t, err, ProblemAccount)
	eurCard := creditCard("eur-card", "Euro Card", "EUR", -50_00, 25_00, 15)
	kerneltest.Seed(t, f, kernel.Accounts, eurCard)
	_, err = api.UseCard(t.Context(), "dd", "eur-card")
	refused(t, err, ProblemCurrency)
	if _, err := api.UseCard(t.Context(), "nobody", "card-a"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("UseCard on unknown item = %v, want ErrNotFound", err)
	}
	inc := domain.Recurring{ID: "inc", Label: "Cashback", Amount: usd(5_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25)}
	kerneltest.Seed(t, f, kernel.Recurring, inc)
	_, err = api.UseCard(t.Context(), "inc", "card-a")
	refused(t, err, ProblemAccount)
	if rec, err := api.UseCard(t.Context(), "has-acct", "card-a"); err != nil || rec.Changed() {
		t.Errorf("idempotent UseCard = %+v, %v", rec, err)
	}
	if _, err := api.DismissCardOffer(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("DismissCardOffer on unknown item = %v, want ErrNotFound", err)
	}
	if _, err := api.DismissCardOffer(t.Context(), "cloud"); err != nil {
		t.Fatal(err)
	}
	if rec, err := api.DismissCardOffer(t.Context(), "cloud"); err != nil || rec.Changed() {
		t.Errorf("idempotent DismissCardOffer = %+v, %v", rec, err)
	}

	// A bill without an account whose booked payment was recorded on one card also offers that card.
	bookedBill := domain.Recurring{ID: "booked-card", Label: "Music", Amount: usd(-11_99), Cadence: domain.CadenceMonthly, NextDue: day(3, 15)}
	kerneltest.Seed(t, f, kernel.Recurring, bookedBill)
	if _, err := api.Pay(t.Context(), Payment{ID: "booked-card", Due: day(3, 15), AccountID: "card-a"}); err != nil {
		t.Fatalf("Pay booked-card on card-a: %v", err)
	}
	rev, err = api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rev.CardOffers, func(o CardOffer) bool { return o.ItemID == "booked-card" && o.CardID == "card-a" && o.Count == 1 }) {
		t.Errorf("booked card payment did not produce CardOffer: %+v", rev.CardOffers)
	}
}

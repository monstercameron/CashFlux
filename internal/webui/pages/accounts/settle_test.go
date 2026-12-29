// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// shelf is a place for copies that can be full.
type shelf struct {
	whys   []settings.CopyWhy
	fails  error
	during func()
}

func (s *shelf) KeepCopy(_ context.Context, why settings.CopyWhy) (settings.Copy, error) {
	if s.fails != nil {
		return settings.Copy{}, s.fails
	}
	s.whys = append(s.whys, why)
	if s.during != nil {
		s.during()
	}
	return settings.Copy{ID: "before", Why: why}, nil
}

// oldCard stores the 500.00 owed on it as a positive number.
func oldCard() domain.Account {
	out := card("card", "Old Card", 0)
	out.LiabilitySign, out.OpeningBalance = domain.LiabilityPositiveOwed, usd(500_00)
	return out
}

func entry(id string, on int, minor int64, source domain.TxnSource, change ...func(*domain.Transaction)) domain.Transaction {
	out := domain.Transaction{ID: id, AccountID: "card", Date: day(on), Desc: "About " + id, Payee: "Payee " + id, Amount: usd(minor), Source: source}
	for _, c := range change {
		c(&out)
	}
	return out
}

// fee does not show how it was booked: 5.00 lower the debt now, and would raise it as a purchase.
func fee() domain.Transaction { return entry("fee", 3, -5_00, domain.TxnSourceImported) }

// debts opens the page on the old card, everyday checking and these entries.
func debts(t *testing.T, address string, on page.Device, change func(*domain.Account), rows ...domain.Transaction) (*webuitest.App, accounts.API, *webuitest.Screen) {
	t.Helper()
	old := oldCard()
	if change != nil {
		change(&old)
	}
	app, api := household(t, checking(), old)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, rows...)
	return app, api, app.Open(t, "/accounts", address, page.New(api, on), page.Copy)
}

func amountOf(t *testing.T, app *webuitest.App, id string) money.Money {
	t.Helper()
	all := kerneltest.All(t, app.Fixture, kernel.Transactions)
	i := slices.IndexFunc(all, func(row domain.Transaction) bool { return row.ID == id })
	if i < 0 {
		t.Fatalf("there is no transaction %q", id)
	}
	return all[i].Amount
}

// offers are the answers the drawer has a button for.
func offers(s *webuitest.Screen) []string {
	var out []string
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if text := strings.TrimSpace(button.Text()); strings.HasPrefix(text, "Count them") || strings.HasPrefix(text, "They are all") {
			out = append(out, text)
		}
	}
	return out
}

const needsAnswer = "CashFlux cannot tell for sure what you owe on Old Card."

func TestSettleADebt(t *testing.T) {
	for name, tt := range map[string]struct {
		press, effect, sure, total string
		entry, balance             int64
	}{
		"as now": {
			press: "Count them as now: $495 owed", effect: "Let the entries go on counting as they do now. The balance stays the same: $495 owed.",
			sure: "Old Card goes on showing $495 owed.", total: "owe $495 on cards", entry: 5_00, balance: -495_00,
		},
		"as written": {
			press: "Count them as written: $505 owed", effect: "The balance changes from $495 owed to $505 owed.",
			sure: "Old Card will show $505 owed instead of $495 owed.", total: "owe $505 on cards", entry: -5_00, balance: -505_00,
		},
	} {
		t.Run(name, func(t *testing.T) {
			copies := &shelf{}
			app, api, s := debts(t, "/accounts", page.Device{Copies: copies}, nil, fee())
			s.WaitFor("the question", has(s, needsAnswer))
			s.WaitFor("the total before", has(s, "owe $495 on cards"))
			s.Press("button", "Decide")
			s.WaitFor("what it does", has(s, tt.effect))
			s.WaitFor("the entry", has(s, "Payee fee"))
			s.WaitFor("what is written there", has(s, "Written as money out"))
			if got := offers(s); len(got) != 2 {
				t.Errorf("the answers are %q", got)
			}
			for _, id := range []string{"#settle-shown", "#settle-typed"} {
				if len(s.QueryAll(id+" svg")) == 0 {
					t.Errorf("%s button is missing its leading sign", id)
				}
			}
			s.Press("button", tt.press)
			s.WaitFor("the last question", has(s, tt.sure))
			s.WaitFor("how long it can be undone", has(s, "You can undo this until there is a new entry on the debt."))
			s.WaitFor("the title", has(s, "Settle this debt?"))
			if len(copies.whys) != 0 || amountOf(t, app, "fee") != usd(-5_00) {
				t.Fatalf("something happened before the last question was answered: %v", copies.whys)
			}
			s.Press("button", "Settle this debt")
			s.WaitFor("the figures of the page", has(s, tt.total))
			s.WaitFor("the drawer to close", closed(s))
			s.WaitFor("the question to go", lacks(s, needsAnswer))
			s.WaitFor("the message", has(s, "Old Card is settled and shows "))
			s.WaitFor("the focus on what the page says", func() bool {
				id, _ := s.QueryAll("[data-page] [data-answer]")[0].Attr("id")
				return id != "" && s.FocusedID() == id
			})
			if got := amountOf(t, app, "fee"); got != usd(tt.entry) || today(t, api, "card") != usd(tt.balance) {
				t.Errorf("the entry is %v and the balance %v", got, today(t, api, "card"))
			}
			if !slices.Equal(copies.whys, []settings.CopyWhy{settings.CopyDebts}) {
				t.Errorf("copies %v", copies.whys)
			}
			if done := stored(t, app, "card").DebtRepair; done == nil || done.Copy != "before" {
				t.Errorf("the debt does not know its copy: %+v", done)
			}
			s.Press("button", "Undo")
			s.WaitFor("the question again", has(s, needsAnswer))
			if got := amountOf(t, app, "fee"); got != usd(-5_00) || stored(t, app, "card").DebtRepair != nil {
				t.Errorf("after the Undo the entry is %v", got)
			}
		})
	}
}

func TestSecondThoughtsAboutADebt(t *testing.T) {
	copies := &shelf{}
	app, api, s := debts(t, "/accounts?settle=card", page.Device{Copies: copies}, nil, fee())
	s.Press("button", "Count them as written: $505 owed")
	s.WaitFor("the last question", has(s, "Settle this debt?"))
	s.Press("button", "Cancel")
	s.WaitFor("the last question to go", lacks(s, "Settle this debt?"))
	if len(copies.whys) != 0 || today(t, api, "card") != usd(-495_00) || stored(t, app, "card").DebtRepair != nil {
		t.Error("cancelling changed something")
	}
	if got := offers(s); len(got) != 2 {
		t.Errorf("the answers are gone: %q", got)
	}
}

// The app corrects a debt without a question by itself. When somebody took that back it stays so, and the page
// says it and offers to correct it again.
func TestACorrectionThatWasTakenBack(t *testing.T) {
	app, api, s := debts(t, "/accounts", page.Device{Copies: &shelf{}}, nil, entry("shoes", 2, -50_00, domain.TxnSourceManual))
	s.WaitFor("the page", has(s, "Old Card"))
	if strings.Contains(s.Text(), "was taken back") {
		t.Error("it asks about a debt that the app corrects by itself")
	}
	receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "before"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("what somebody did", has(s, "The correction of Old Card was taken back, so it can show a wrong balance."))
	s.Press("button", "Decide")
	s.WaitFor("what it does", has(s, "Purchases add to the debt, and payments lower it. The balance changes from $450 owed to $550 owed."))
	s.Press("button", "Correct it again: $550 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the question to go", lacks(s, "was taken back"))
	if got := today(t, api, "card"); got != usd(-550_00) {
		t.Errorf("the balance is %v", got)
	}
}

// A purchase that is certain had lowered the debt, so it raises it with either answer.
func TestTheCertainEntriesOfADebtChangeToo(t *testing.T) {
	_, api, s := debts(t, "/accounts?settle=card", page.Device{Copies: &shelf{}}, nil, fee(), entry("shoes", 2, -50_00, domain.TxnSourceManual))
	s.WaitFor("the first answer", has(s, "The balance still changes from $445 owed to $545 owed, because other entries are certain and get corrected too."))
	s.WaitFor("the second answer", has(s, "The balance changes from $445 owed to $555 owed."))
	if strings.Contains(s.Text(), "Payee shoes") {
		t.Error("it asks about an entry that is certain")
	}
	s.Press("button", "Count them as now: $545 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $545 on cards"))
	if got := today(t, api, "card"); got != usd(-545_00) {
		t.Errorf("the balance is %v", got)
	}
}

// One answer would change a balance that somebody checked, so only the other one is there.
func TestOneAnswerForACheckedDebt(t *testing.T) {
	app, _, s := debts(t, "/accounts?settle=card", page.Device{Copies: &shelf{}}, nil,
		entry("ticked", 4, -7_00, domain.TxnSourceManual, func(row *domain.Transaction) { row.Cleared = true }),
		entry("set", 5, 3_00, "", func(row *domain.Transaction) { row.BalanceCheckpointAt = day(5) }),
		entry("reconcile-adjust-1", 6, 2_00, "", func(row *domain.Transaction) { row.Cleared = true }))
	s.WaitFor("why there is one", has(s, "Any other answer would change a balance that was already confirmed"))
	if got := offers(s); len(got) != 1 || !strings.HasPrefix(got[0], "Count them as now: ") {
		t.Fatalf("the answers are %q", got)
	}
	s.Press("button", offers(s)[0])
	s.Press("button", "Settle this debt")
	s.WaitFor("the drawer to close", closed(s))
	if stored(t, app, "card").DebtRepair == nil {
		t.Error("it is not settled")
	}
}

// Without a possible answer the drawer says what has to be put right first, and leads there.
func TestDebtsWithoutAnAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		rows       []domain.Transaction
		match      *domain.Reconciliation
		says, link string
	}{
		"another currency": {
			rows: []domain.Transaction{entry("euro", 3, 0, "", func(row *domain.Transaction) { row.Amount = money.New(-7_00, "EUR") })},
			says: "An entry on this account is in another currency.", link: "Transactions",
		},
		"a statement": {
			rows: []domain.Transaction{
				entry("moved", 3, -50_00, domain.TxnSourceManual, func(row *domain.Transaction) {
					*row = row.MarkCleared(true, day(4))
					row.DebtMark = &domain.DebtMark{ID: "moved", Read: domain.DebtNew}
				}),
				entry("typed", 6, -20_00, domain.TxnSourceManual),
			},
			match: &domain.Reconciliation{StatementDate: day(5), StatementBalance: usd(-450_00), At: day(6)},
			says:  "Old Card matches the statement of Mar 5, 2026, and neither answer keeps that.", link: "See its statements",
		},
	} {
		t.Run(name, func(t *testing.T) {
			copies := &shelf{}
			app, _, s := debts(t, "/accounts", page.Device{Copies: copies}, func(old *domain.Account) {
				if tt.match != nil {
					old.Reconciliations = []domain.Reconciliation{*tt.match}
				}
			}, tt.rows...)
			s.WaitFor("the question", has(s, needsAnswer))
			s.Press("button", "Decide")
			s.WaitFor("what comes first", has(s, tt.says))
			if got := offers(s); len(got) != 0 {
				t.Errorf("it offers %q", got)
			}
			if tt.match == nil {
				app.Broken("the debt cannot be settled because of this entry", integrity.CheckCurrencyMismatch)
				s.Find("link", tt.link)
				return
			}
			if len(s.QueryAll("#settle-statements svg")) == 0 {
				t.Error("#settle-statements button is missing its leading sign")
			}
			s.Press("button", tt.link)
			s.Press("button", "Reopen")
			s.WaitFor("the statement to be open again", has(s, "Statement reopened"))
			if len(copies.whys) != 0 {
				t.Errorf("copies %v", copies.whys)
			}
		})
	}
}

// Another device may know that an expense was a payment. A person can say now that it was none.
func TestADebtThatWaitsForOtherDevices(t *testing.T) {
	unsynced := true
	on := page.Device{Copies: &shelf{}, Unsynced: func() bool { return unsynced }}
	_, api, s := debts(t, "/accounts", on, nil, entry("shoes", 2, -50_00, domain.TxnSourceManual))
	s.WaitFor("that it waits", has(s, "The balance of Old Card waits for news from your other devices."))
	s.Press("button", "Decide")
	s.WaitFor("why", has(s, "This device has not heard from your other devices"))
	s.WaitFor("the entry", has(s, "Payee shoes"))
	s.WaitFor("what it does", has(s, "All of these are purchases, and none is a payment. The balance changes from $450 owed to $550 owed."))
	if got := offers(s); !slices.Equal(got, []string{"They are all purchases: $550 owed"}) {
		t.Fatalf("the answers are %q", got)
	}
	s.Press("button", "They are all purchases: $550 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $550 on cards"))
	if got := today(t, api, "card"); got != usd(-550_00) {
		t.Errorf("the balance is %v", got)
	}
}

// While other devices were not heard, the purchases that only they could deny are named beside the entries in
// question. They count as purchases with either answer.
func TestADebtThatAsksNamesItsPurchases(t *testing.T) {
	on := page.Device{Copies: &shelf{}, Unsynced: func() bool { return true }}
	_, api, s := debts(t, "/accounts?settle=card", on, nil, fee(), entry("shoes", 2, -50_00, domain.TxnSourceManual))
	s.WaitFor("the entry in question", has(s, "Payee fee"))
	s.WaitFor("the purchases", has(s, "Purchases with either answer"))
	s.WaitFor("the purchase", has(s, "Payee shoes"))
	s.Press("button", "Count them as written: $555 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $555 on cards"))
	if got := today(t, api, "card"); got != usd(-555_00) {
		t.Errorf("the balance is %v", got)
	}
}

// Nothing is said about a debt that corrects itself, nor about one that always had the one sign.
func TestNothingToAskAboutDebts(t *testing.T) {
	_, _, s := debts(t, "/accounts", page.Device{Copies: &shelf{}}, nil, entry("shoes", 2, -50_00, domain.TxnSourceManual))
	s.WaitFor("the page", has(s, "owe $450 on cards"))
	for _, word := range []string{"for sure", "waits for news", "Decide"} {
		if strings.Contains(s.Text(), word) {
			t.Errorf("the page says %q", word)
		}
	}
	app, api := household(t, checking(), sapphire())
	s = open(t, app, api, "/accounts?settle=sapphire")
	s.WaitFor("that there is nothing", has(s, "There is nothing to decide here"))
}

func TestViewersReadAboutADebt(t *testing.T) {
	app, api := household(t, checking(), oldCard())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, fee())
	app.Identity.Become(domain.RoleViewer)
	s := app.Open(t, "/accounts", "/accounts", page.New(api, page.Device{Copies: &shelf{}}), page.Copy)
	s.WaitFor("the question", has(s, needsAnswer))
	s.Press("button", "Look")
	s.WaitFor("the first answer", has(s, "The balance stays the same: $495 owed."))
	s.WaitFor("the second answer", has(s, "The balance changes from $495 owed to $505 owed."))
	s.WaitFor("who decides", has(s, "Somebody who can change records has to decide this."))
	if got := offers(s); len(got) != 0 {
		t.Errorf("a viewer is offered %q", got)
	}
}

func TestARefusedAnswerChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		copies *shelf
		none   bool
		says   string
	}{
		"no room for a copy":   {copies: &shelf{fails: errors.New("full")}, says: "Nothing was changed, because a copy of your data could not be saved first."},
		"no place for copies":  {none: true, says: "Nothing was changed, because a copy of your data could not be saved first."},
		"changed while copied": {copies: &shelf{fails: kernel.ErrConflict}, says: "Nothing was saved."},
	} {
		t.Run(name, func(t *testing.T) {
			on := page.Device{Copies: tt.copies}
			if tt.none {
				on.Copies = nil
			}
			app, api, s := debts(t, "/accounts?settle=card", on, nil, fee())
			s.Press("button", "Count them as written: $505 owed")
			s.Press("button", "Settle this debt")
			s.WaitFor("why not", has(s, tt.says))
			if got := amountOf(t, app, "fee"); got != usd(-5_00) || today(t, api, "card") != usd(-495_00) || stored(t, app, "card").DebtRepair != nil {
				t.Errorf("something changed: the entry is %v", got)
			}
			if got := offers(s); len(got) != 2 {
				t.Errorf("the answers are gone: %q", got)
			}
		})
	}
}

// The debt changes after the person read the balance. The answer was about another one, so it does not
// count, and the drawer shows the new balances.
func TestADebtChangesBeforeTheAnswer(t *testing.T) {
	copies := &shelf{}
	app, api := household(t, checking(), oldCard())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, fee())
	copies.during = func() {
		copies.during = nil
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("late", 4, -1_00, domain.TxnSourceImported))
		app.Tell(t.Context(), "test.arrived")
	}
	s := app.Open(t, "/accounts", "/accounts?settle=card", page.New(api, page.Device{Copies: copies}), page.Copy)
	s.Press("button", "Count them as written: $505 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("that it did not count", has(s, "Nothing was saved."))
	s.WaitFor("the new balance", has(s, "Count them as written: $506 owed"))
	if stored(t, app, "card").DebtRepair != nil {
		t.Fatal("it was settled with a balance nobody saw")
	}
	s.Press("button", "Count them as written: $506 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $506 on cards"))
}

// An entry that arrives after the debt was corrected counts the new way at first. Counting it as before
// turns it around, which must not be called "as now".
func TestALateEntryOnASettledDebt(t *testing.T) {
	copies := &shelf{}
	app, api := household(t, checking(), oldCard())
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "first"}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, entry("late", 4, 10_00, domain.TxnSourceImported))
	s := app.Open(t, "/accounts", "/accounts?settle=card", page.New(api, page.Device{Copies: copies}), page.Copy)
	s.WaitFor("the first answer", has(s, "money in adds to the debt, and money out lowers it. The balance changes from $490 owed to $510 owed."))
	s.WaitFor("the second answer", has(s, "money in lowers it. The balance stays the same: $490 owed."))
	s.Press("button", "Count them as before: $510 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $510 on cards"))
	if !slices.Equal(copies.whys, []settings.CopyWhy{settings.CopyDebts}) {
		t.Errorf("copies %v", copies.whys)
	}
}

func TestSeveralDebtsAreAskedAboutOneByOne(t *testing.T) {
	app, api := household(t, checking(), oldCard())
	second := oldCard()
	second.ID, second.Name = "second", "Second Card"
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, second)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, fee(), entry("other", 3, -5_00, domain.TxnSourceImported, func(row *domain.Transaction) { row.AccountID = "second" }))
	s := app.Open(t, "/accounts", "/accounts", page.New(api, page.Device{Copies: &shelf{}}), page.Copy)
	s.WaitFor("both", has(s, "what you owe on Old Card and Second Card."))
	s.Press("button", "Decide")
	s.Press("button", "Count them as written: $505 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the other one", has(s, "what you owe on Second Card."))
}

// told lets the open page read again after a commit of the app it is shown on.
type told struct{ app *webuitest.App }

func (o told) Committed(ctx context.Context, r kernel.Receipt) { o.app.Tell(ctx, r.Command) }

// With the real device: the copy in Settings brings back the debt as it was, and with it the question. What
// the app corrects by itself later keeps copies of its own and leaves this one.
func TestTheCopyIsTheWayBack(t *testing.T) {
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	row := fee()
	for _, err := range []error{state.PutAccount(checking()), state.PutAccount(oldCard()), state.PutTransaction(row)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	screen := webuitest.New(t)
	here := device.New(state, device.Options{Observers: []kernel.Observer{told{screen}}})
	host, err := apphost.New(state, apphost.Options{Observers: []kernel.Observer{told{screen}}, Settings: here})
	if err != nil {
		t.Fatal(err)
	}
	s := screen.Open(t, "/accounts", "/accounts?settle=card", page.New(host.Accounts, page.Device{Copies: here}), page.Copy)
	s.Press("button", "Count them as written: $505 owed")
	s.Press("button", "Settle this debt")
	s.WaitFor("the figures of the page", has(s, "owe $505 on cards"))

	for range 2 {
		if _, err := here.KeepCopy(t.Context(), settings.CopyLateDebts); err != nil {
			t.Fatal(err)
		}
	}
	safety, err := host.Settings.Safety(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	answered := slices.DeleteFunc(slices.Clone(safety.Copies), func(c settings.Copy) bool { return c.Why != settings.CopyDebts })
	if len(answered) != 1 || len(safety.Copies) != 2 {
		t.Fatalf("copies %+v", safety.Copies)
	}
	if _, err := host.Settings.GoBack(t.Context(), answered[0].ID); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the question again", has(s, needsAnswer))
	s.WaitFor("the balance before", has(s, "owe $495 on cards"))
}

// With large letters the drawer opened scrolled down to the first entry, and what it asks was out of sight.
func TestAnOldDebtOpensAtItsQuestion(t *testing.T) {
	_, _, s := debts(t, "/accounts?settle=card", page.Device{}, nil, fee())
	s.WaitFor("the entry in question", has(s, "Payee fee"))
	if len(s.QueryAll(`[role="dialog"] [data-record]`)) != 1 {
		t.Error("the drawer is not one to be read from its top")
	}
}

// The settle drawer explains specifically when a prior correction was undone (DebtLeft) and when
// entries disagree with an already-confirmed balance with no ambiguous entries left (len(Open)==0).
func TestSettleDrawerExplainsUndoneRepairAndConfirmedMismatch(t *testing.T) {
	t.Run("undone repair", func(t *testing.T) {
		app, api, _ := debts(t, "/accounts", page.Device{}, nil, entry("shop", 3, 50_00, domain.TxnSourceScanned))
		receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		s := app.Open(t, "/accounts", "/accounts?settle=card", page.New(api, page.Device{}), page.Copy)
		s.WaitFor("undone explanation", has(s, "The correction of Old Card was taken back. Until it is corrected again, purchases can lower what you owe on it."))
	})

	t.Run("entries do not fit a confirmed balance", func(t *testing.T) {
		withConfirm := func(a *domain.Account) {
			a.Reconciliations = []domain.Reconciliation{{
				StatementDate: day(15), StatementBalance: usd(-500_00), DifferenceMinor: -50_00, Forced: true, At: day(16).Add(20 * time.Hour),
			}}
		}
		clearedPurchase := entry("shop", 4, -50_00, domain.TxnSourceManual, func(t *domain.Transaction) {
			*t = t.MarkCleared(true, day(10).Add(20*time.Hour))
		})
		_, _, s := debts(t, "/accounts?settle=card", page.Device{}, withConfirm, clearedPurchase)
		s.WaitFor("confirmed mismatch explanation", has(s, "The entries on Old Card do not fit a balance that was already confirmed, so only a person can say how to count them."))
	})
}

// Settling a debt that is in credit or exactly zero says "in your favor" (never "in credit" or a
// minus) and "nothing owed".
func TestSettleDebtInCreditAndZeroWords(t *testing.T) {
	t.Run("in credit to owed", func(t *testing.T) {
		_, _, s := debts(t, "/accounts?settle=card", page.Device{Copies: &shelf{}}, func(old *domain.Account) {
			old.OpeningBalance = usd(50_00)
		}, entry("refund", 3, -100_00, domain.TxnSourceImported))
		s.WaitFor("as now in your favor", has(s, "The balance stays the same: $50 in your favor."))
		s.WaitFor("as written from favor to owed", has(s, "The balance changes from $50 in your favor to $150 owed."))
		s.WaitFor("button in your favor", has(s, "Count them as now: $50 in your favor"))
		if strings.Contains(s.Text(), "in credit") || strings.Contains(s.Text(), "−") {
			t.Errorf("settle drawer said 'in credit' or minus: %s", s.Text())
		}
	})

	t.Run("zero to owed", func(t *testing.T) {
		_, _, s := debts(t, "/accounts?settle=card", page.Device{Copies: &shelf{}}, func(old *domain.Account) {
			old.OpeningBalance = usd(100_00)
		}, entry("refund", 3, -100_00, domain.TxnSourceImported))
		s.WaitFor("as now nothing owed", has(s, "The balance stays the same: nothing owed."))
		s.WaitFor("as written from nothing to owed", has(s, "The balance changes from nothing owed to $200 owed."))
	})
}

// If a person loses edit rights while the settle confirmation dialog is already open (before the page
// hears about the role change), pressing "Settle this debt" must be refused without creating a safety copy.
func TestViewerWithOpenSettleConfirmDoesNotWriteCopy(t *testing.T) {
	copies := &shelf{}
	app, _, s := debts(t, "/accounts?settle=card", page.Device{Copies: copies}, nil, fee())
	s.Press("button", "Count them as written: $505 owed")
	s.WaitFor("confirmation dialog", has(s, "Settle this debt"))
	app.Identity.Become(domain.RoleViewer)
	s.Press("button", "Settle this debt")
	s.WaitFor("refusal", has(s, "You can look at this household's records, but not change them."))
	if len(copies.whys) != 0 {
		t.Fatalf("viewer created safety copies %v before RepairDebt refused", copies.whys)
	}
	if stored(t, app, "card").DebtRepair != nil {
		t.Fatal("viewer settled the debt")
	}
}

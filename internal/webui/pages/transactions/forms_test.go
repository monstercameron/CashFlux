// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func waitDialogForm(s *webuitest.Screen) {
	s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
	s.Rest()
}

func dialogText(s *webuitest.Screen) string {
	var out strings.Builder
	for _, e := range s.QueryAll("[role=dialog]") {
		out.WriteString(e.Text())
	}
	return out.String()
}

func archivedChecking(id, name, currency string) domain.Account {
	return domain.Account{ID: id, Name: name, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: currency, OpeningBalance: money.New(100_00, currency), Archived: true}
}

func TestEditAmountInArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "arch", AccountID: "gone", Date: march(9), Payee: "Old Shop", Desc: "Old Shop", Amount: usd(-5_00), CategoryID: "food", Reviewed: true})
	s := real(t, app, "/transactions?edit=arch")
	waitDialogForm(s)
	if text := dialogText(s); !strings.Contains(text, "Closed Checking") || !strings.Contains(text, "Only accounts in USD.") {
		t.Fatalf("archived account or currency help missing: %s", text)
	}
	s.Fill("Amount", "7.00")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "arch").Amount; got != usd(-7_00) {
		t.Errorf("stored %v; the form says %s", got, dialogText(s))
	}
}

func TestEditTransferAmountFromArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "gone", TransferAccountID: "savings", Date: march(9), Payee: "Move", Desc: "Move", Amount: usd(-5_00), Reviewed: true},
		domain.Transaction{ID: "in", AccountID: "savings", TransferAccountID: "gone", Date: march(9), Payee: "Move", Desc: "Move", Amount: usd(5_00), Reviewed: true})
	s := real(t, app, "/transactions?edit=out")
	waitDialogForm(s)
	s.Fill("Amount", "7.00")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "out").Amount; got != usd(-7_00) {
		t.Errorf("stored %v; the form says %s", got, dialogText(s))
	}
}

func TestEditNoteInArchivedAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, archivedChecking("gone", "Closed Checking", "USD"))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "arch", AccountID: "gone", Date: march(9), Payee: "Old Shop", Desc: "Old Shop", Amount: usd(-5_00), CategoryID: "food", Reviewed: true})
	s := real(t, app, "/transactions?edit=arch")
	waitDialogForm(s)
	for _, e := range s.QueryAll("[role=dialog] button, [role=dialog] summary") {
		if strings.Contains(e.Text(), "More choices") {
			s.User.Click(e)
			break
		}
	}
	s.Fill("Note", "warranty")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "arch").Note; got != "warranty" {
		t.Errorf("note %q; the form says %s", got, dialogText(s))
	}
}

func TestSplitAfterMemberLeft(t *testing.T) {
	for _, stay := range []int{1, 2} {
		app := household(t)
		for i := range stay {
			kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "stays" + string(rune('a'+i)), Name: "Stays " + string(rune('A'+i))})
		}
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "old", AccountID: "checking", MemberID: "staysa", Date: march(9), Payee: "Market", Desc: "Market", Amount: usd(-50_00), Reviewed: true,
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-30_00)}, {CategoryID: "home", MemberID: domain.GroupOwnerID, Amount: usd(-20_00)}}})
		s := real(t, app, "/transactions?split=old")
		waitDialogForm(s)
		if stay == 2 {
			selects := s.QueryAll("[role=dialog] select")
			var foundGroup bool
			for _, sel := range selects {
				id, _ := sel.Attr("id")
				if !strings.Contains(id, "memberId") {
					continue
				}
				var opts []string
				for _, opt := range s.QueryAll("#" + id + " option") {
					opts = append(opts, strings.TrimSpace(opt.Text()))
				}
				if len(opts) >= 2 && opts[0] == "Everyone" && opts[1] == "The household" {
					foundGroup = true
				} else {
					t.Errorf("For options = %v, want [Everyone The household ...]", opts)
				}
			}
			if !foundGroup {
				t.Errorf("did not find memberId select with The household right after Everyone")
			}
		}
		press(t, s, "Save split")
		s.Rest()
		if text := dialogText(s); text != "" {
			t.Errorf("%d people left, the drawer stays: %s", stay, text)
		}
		if got := stored(t, app, "old").Splits[1].MemberID; got != domain.GroupOwnerID {
			t.Errorf("%d people left, second part member = %q, want %q", stay, got, domain.GroupOwnerID)
		}
	}
}

func TestSplitWithoutGroupHidesHouseholdChoice(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "a", Name: "Alex"}, domain.Member{ID: "b", Name: "Sam"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "normal", AccountID: "checking", Date: march(9), Payee: "Market", Desc: "Market", Amount: usd(-50_00), Reviewed: true,
		Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-30_00)}, {CategoryID: "home", MemberID: "a", Amount: usd(-20_00)}}})
	s := real(t, app, "/transactions?split=normal")
	waitDialogForm(s)
	for _, opt := range s.QueryAll("[role=dialog] select option") {
		if strings.TrimSpace(opt.Text()) == "The household" {
			t.Errorf("unexpected 'The household' choice when no part belongs to the household")
		}
	}
}

func TestEditTransferReceivedAmountTooLarge(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(100_00, "EUR")})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "euro", Date: march(9), Payee: "Move", Desc: "Move", Amount: usd(-5_00), TransferGroupID: "g", Reviewed: true},
		domain.Transaction{ID: "in", AccountID: "euro", TransferAccountID: "checking", Date: march(9), Payee: "Move", Desc: "Move", Amount: money.New(4_00, "EUR"), TransferGroupID: "g", Reviewed: true})
	s := real(t, app, "/transactions?edit=out")
	waitDialogForm(s)
	s.Fill("Arrives as", "5000000000000000")
	press(t, s, "Save changes")
	s.Rest()
	if got := stored(t, app, "in").Amount; got.ExceedsMax() {
		t.Errorf("stored oversized received amount: %v", got)
	}
}

func TestEditKeepsTagWithComma(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "tagged", AccountID: "checking", Date: march(9), Payee: "Tag Shop", Desc: "Tag Shop", Amount: usd(-5_00), CategoryID: "food", Reviewed: true, Tags: []string{"Paris, 2026"}})
	s := real(t, app, "/transactions?edit=tagged")
	waitDialogForm(s)
	s.Fill("Amount", "6.00")
	press(t, s, "Save changes")
	s.WaitFor("saved", func() bool { return stored(t, app, "tagged").Amount == usd(-6_00) })
	if got := stored(t, app, "tagged").Tags; !slices.Equal(got, []string{"Paris, 2026"}) {
		t.Errorf("tags %q, want [\"Paris, 2026\"]", got)
	}
}

func TestMovedLinkReplacesNewTransactionHistory(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions")
	s.WaitFor("add button", func() bool { return len(s.QueryAll("#add")) > 0 })
	s.User.Click(s.QueryAll("#add")[0])
	waitDialogForm(s)
	var moved bool
	for _, el := range s.QueryAll("[role=dialog] a, [role=dialog] button") {
		if strings.Contains(el.Text(), "Moved between your own accounts?") {
			s.User.Click(el)
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("Moved between your own accounts? control not found")
	}
	s.WaitFor("navigation to accounts", func() bool { return s.Router().Location(rx.Untracked()).Path == "/accounts" })
	s.Router().Back()
	s.WaitFor("navigation back to transactions", func() bool { return s.Router().Location(rx.Untracked()).Path == "/transactions" })
	if got := s.Router().Location(rx.Untracked()).RawQuery; strings.Contains(got, "open=new") {
		t.Errorf("Back returned to /transactions?%s, want /transactions without open=new", got)
	}
}

func TestQuickLineWithoutPayeeReadsWell(t *testing.T) {
	app := household(t)
	for _, tc := range []struct{ typed, wait string }{
		{"42", "$42 today, from Everyday Checking"},
		{"+42", "$42 today, to Everyday Checking"},
		{"42 2026-03-10", "$42 on Mar 10, from Everyday Checking"},
		{"+42 2026-03-10", "$42 on Mar 10, to Everyday Checking"},
	} {
		s := real(t, app, "/transactions?open=line")
		s.WaitFor("line field", func() bool { return s.Find("textbox", "What did you pay?") != nil })
		s.User.Type(s.Find("textbox", "What did you pay?"), tc.typed)
		s.WaitFor("preview", func() bool {
			return strings.Contains(strings.ReplaceAll(dialogText(s), "\u00a0", " "), tc.wait)
		})
		text := dialogText(s)
		if strings.Contains(text, "at ,") || strings.Contains(text, "from ,") {
			t.Errorf("%q preview has empty payee gap: %s", tc.typed, text)
		}
	}
}

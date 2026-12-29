// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// day is a day of March 2026. Today is the 18th in every test, a Wednesday.
func day(n int) time.Time { return time.Date(2026, time.March, n, 0, 0, 0, 0, time.UTC) }

// noon is a moment on that day, whatever the time zone of the household.
func noon(n int) time.Time { return day(n).Add(16 * time.Hour) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func asset(id, name string, kind domain.AccountType, minor int64) domain.Account {
	return domain.Account{
		ID: id, Name: name, Type: kind, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: usd(minor), BalanceAsOf: noon(16),
	}
}

func card(id, name string, owed int64) domain.Account {
	out := asset(id, name, domain.TypeCreditCard, -owed)
	out.Class, out.LiabilitySign, out.CreditLimit = domain.ClassLiability, domain.LiabilityNegativeOwed, usd(5_000_00)
	return out
}

func checking() domain.Account {
	return asset("checking", "Everyday Checking", domain.TypeChecking, 2_431_18)
}

// savings were confirmed so long ago that they are asked about.
func savings() domain.Account {
	out := asset("savings", "Rainy Day Savings", domain.TypeSavings, 9_310_00)
	out.BalanceAsOf = time.Date(2025, time.November, 9, 16, 0, 0, 0, time.UTC)
	return out
}

func sapphire() domain.Account { return card("sapphire", "Sapphire Card", 612_40) }

func household(t *testing.T, list ...domain.Account) (*webuitest.App, accounts.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, list...)
	return app, accounts.New(app.Kernel)
}

func open(t *testing.T, app *webuitest.App, api accounts.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/accounts", address, page.Page(api), page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

// inDrawer presses a button of the open drawer. The page behind it can have one of the same name.
func inDrawer(s *webuitest.Screen, name string) {
	find := func() *testkit.TestEl {
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			if strings.TrimSpace(strings.TrimSuffix(button.Text(), "▾")) == name {
				return button
			}
		}
		return nil
	}
	s.WaitFor("the button "+name, func() bool { return find() != nil })
	s.User.Click(find())
}

// enter puts an amount into a field at once. What the kernel says about it arrives while a person
// types, and in a native build in between two keys.
func enter(s *webuitest.Screen, label, amount string) {
	s.Field(label).Input(amount)
}

// stored is an account as it was saved.
func stored(t *testing.T, app *webuitest.App, id string) domain.Account {
	t.Helper()
	all := kerneltest.All(t, app.Fixture, kernel.Accounts)
	i := slices.IndexFunc(all, func(a domain.Account) bool { return a.ID == id })
	if i < 0 {
		t.Fatalf("there is no account %q", id)
	}
	return all[i]
}

// today is the balance the kernel gives an account now, as people read it.
func today(t *testing.T, api accounts.API, id string) money.Money {
	t.Helper()
	got, err := api.Balance(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got.Now
}

func TestAnswer(t *testing.T) {
	overdrawn := checking()
	overdrawn.OpeningBalance = usd(-85_00)
	house := asset("house", "The House", domain.TypeProperty, 350_000_00)
	mine := checking()
	mine.OwnerID, mine.Scope = "ana", domain.ScopeIndividual
	theirs := savings()
	theirs.OwnerID, theirs.Scope = "ben", domain.ScopeIndividual
	mineOverdrawn := asset("bills", "Bills Account", domain.TypeChecking, -85_00)
	mineOverdrawn.OwnerID, mineOverdrawn.Scope = "ana", domain.ScopeIndividual
	for _, tc := range []struct {
		name, address string
		list          []domain.Account
		want          string
	}{
		{"cash", "/accounts", []domain.Account{checking()}, "You have $2,431.18 in cash and savings. Every balance is confirmed."},
		{"cash and cards", "/accounts", []domain.Account{checking(), sapphire()}, "You have $2,431.18 in cash and savings and owe $612.40 on cards."},
		{"one is old", "/accounts", []domain.Account{checking(), sapphire(), savings()}, "1 of 3 balances needs confirming."},
		{"all are old", "/accounts", []domain.Account{savings()}, "You have $9,310 in cash and savings. The balance needs confirming, so the real amount may be different."},
		{"overdrawn", "/accounts", []domain.Account{overdrawn}, "Everyday Checking is overdrawn by $85."},
		{"only property", "/accounts", []domain.Account{house}, "What you own comes to $350,000."},
		{"only debts", "/accounts", []domain.Account{sapphire()}, "You owe $612.40."},
		{"one member", "/accounts?member=ana", []domain.Account{mine, theirs}, "Ana has $2,431.18 in cash and savings."},
		{"overdrawn, cash of one member", "/accounts?member=ana", []domain.Account{mineOverdrawn, mine, theirs},
			"Bills Account is overdrawn by $85. Ana has $2,431.18 in cash and savings elsewhere."},
		{"overdrawn, cash that is shared", "/accounts?member=ana", []domain.Account{mineOverdrawn, checking()},
			"Bills Account is overdrawn by $85. Ana and the household have $2,431.18 in cash and savings elsewhere."},
		{"a member without accounts", "/accounts?member=ben", []domain.Account{mine}, "Ben has no accounts yet"},
		{"no accounts", "/accounts", nil, "Start with the account you use most"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, tc.list...)
			s := open(t, app, api, tc.address)
			s.WaitFor("the answer", has(s, tc.want))
			if strings.Contains(tc.want, "overdrawn") && has(s, "Every balance is confirmed")() {
				t.Errorf("it goes on about something else: %s", s.Text())
			}
			if s.Title() != "Accounts" {
				t.Errorf("title %q", s.Title())
			}
		})
	}
}

func TestLists(t *testing.T) {
	bank := domain.Institution{ID: "north", Name: "Northern Bank"}
	held := checking()
	held.InstitutionID = "north"
	app, api := household(t, held, savings(), sapphire())
	kerneltest.Seed(t, app.Fixture, kernel.Institutions, bank)
	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "family", Name: "Family", AccountIDs: []string{"savings"}})
	s := open(t, app, api, "/accounts?view=kind")
	for _, want := range []string{"You own", "$11,741.18", "Cash and savings", "Northern Bank", "Not confirmed since Nov 9, 2025", "You owe", "Cards", "$612.40"} {
		s.WaitFor(want, has(s, want))
	}
	s.Press("button", "Bank")
	s.WaitFor("the banks", has(s, "No bank named"))
	s.Press("button", "My groups")
	s.WaitFor("the groups", has(s, "Not in a group"))
	s.WaitFor("the group", has(s, "Family"))
}

// On a phone the ways to group are in the menu of the page, not above the accounts.
func TestOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	held := checking()
	held.InstitutionID = "north"
	app, api := household(t, held, sapphire())
	kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "north", Name: "Northern Bank"})
	build := page.Page(api)
	s := app.Open(t, "/accounts", "/accounts?view=kind", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the accounts", has(s, "You own"))
	if len(s.QueryAll("#view")) > 0 {
		t.Error("the ways to group stand above the accounts")
	}
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitemradio", "Bank")
	s.WaitFor("the banks", has(s, "No bank named"))
}

func TestChooseAMember(t *testing.T) {
	mine, theirs := savings(), checking()
	mine.OwnerID, mine.Scope = "ana", domain.ScopeIndividual
	theirs.OwnerID, theirs.Scope = "ben", domain.ScopeIndividual
	app, api := household(t, theirs, mine)
	s := open(t, app, api, "/accounts")
	s.WaitFor("everybody's", has(s, "$11,741.18"))
	s.Find("combobox", "Whose").Change("ana")
	s.WaitFor("only hers", lacks(s, "Everyday Checking"))
	s.WaitFor("whose they are", has(s, "Ana has $9,310"))
}

func TestFoldingStays(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?view=kind")
	inList := func(s *webuitest.Screen, name string) func() bool {
		return func() bool {
			return slices.ContainsFunc(s.QueryAll("li"), func(row *testkit.TestEl) bool { return strings.Contains(row.Text(), name) })
		}
	}
	card := inList(s, "Sapphire Card")
	s.WaitFor("the card", card)
	s.Press("button", "Cards")
	s.WaitFor("the group to fold", func() bool { return !card() })
	again := open(t, app, api, "/accounts?view=kind")
	again.WaitFor("the account", inList(again, "Everyday Checking"))
	if inList(again, "Sapphire Card")() {
		t.Error("the group is open again")
	}
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t, checking(), savings(), sapphire())
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/accounts")
	s.WaitFor("the answer", has(s, "1 of 3 balances needs confirming."))
	if len(s.QueryAll(`#update`)) > 0 {
		t.Error("a viewer is offered to update balances")
	}
	s = open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the account", has(s, "Everyday Checking holds $2,431.18."))
	for _, button := range []string{"Update balance", "Move money"} {
		if strings.Contains(s.Text(), button) {
			t.Errorf("a viewer sees %q", button)
		}
	}
}

func TestEveryAddressOpens(t *testing.T) {
	for address, want := range map[string]string{
		"?open=checking":                      "Everyday Checking holds $2,431.18.",
		"?open=sapphire":                      "You owe $612.40 on Sapphire Card.",
		"?open=nothing":                       "This no longer exists",
		"?open=new":                           "How much is in it now?",
		"?edit=checking":                      "Starting balance",
		"?attach=checking":                    "Drop a PDF or a picture here",
		"?open=confirm":                       "Type what your bank shows now.",
		"?confirm=checking":                   "$2,431.18 now. Last confirmed Mar 16.",
		"?match=checking":                     "Balance on that day",
		"?open=transfer&account=checking":     "Everyday Checking ($2,431.18)",
		"?open=groups":                        "Add group",
		"?open=groups&group=new":              "Add group×Name",
		"?open=banks":                         "Add bank",
		"?open=banks&bank=new":                "Support phone",
		"?open=spare":                         "Add rule",
		"?open=spare&rule=new":                "Keep in it",
		"?open=spare&rule=gone":               "Add rule",
		"?open=groups&group=gone":             "This no longer exists",
		"?open=banks&bank=gone":               "This no longer exists",
		"?edit=new":                           "This no longer exists",
		"?settle=gone":                        "There is nothing to decide here",
		"?archived=1":                         "Archived",
		"?open=checking&months=12&view=group": "Everyday Checking holds",
	} {
		t.Run(address, func(t *testing.T) {
			old := asset("old", "Old Checking", domain.TypeChecking, 0)
			old.Archived = true
			app, api := household(t, checking(), savings(), sapphire(), old)
			s := open(t, app, api, "/accounts"+address)
			s.WaitFor(want, has(s, want))
			if _, key, raw := strings.Cut(s.Text(), "web.accounts."); raw {
				t.Errorf("it shows the name of a text and not the text: web.accounts.%.40s", key)
			}
		})
	}
}

func TestAttentionButtonsHaveUniqueIDs(t *testing.T) {
	a := asset("a", "Checking A", domain.TypeChecking, -1000)
	b := asset("b", "Checking B", domain.TypeChecking, -2000)
	app, api := household(t, a, b)
	s := open(t, app, api, "/accounts")
	s.WaitFor("first overdrawn", has(s, "Checking A"))
	seen := map[string]bool{}
	for _, el := range s.QueryAll("[id]") {
		id, _ := el.Attr("id")
		if id == "" {
			continue
		}
		if seen[id] {
			t.Errorf("duplicate DOM id %q", id)
		}
		seen[id] = true
	}
}

func TestShortfallLinksPrefillAmount(t *testing.T) {
	a := asset("a", "Checking A", domain.TypeChecking, -8550)
	app, api := household(t, a, savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("overdrawn alert", has(s, "Checking A is overdrawn by $85.50."))
	s.Press("button", "Move money")
	s.WaitFor("transfer drawer", func() bool { return len(s.QueryAll(`[role="dialog"] input`)) > 0 })
	if got := s.Field("Amount").Value(); got != "85.50" {
		t.Errorf("Amount = %q, want 85.50", got)
	}
}

func TestAccountFormSelectsHaveNoChooseOnePlaceholder(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?open=new")
	s.WaitFor("form open", has(s, "How much is in it now?"))
	for _, opt := range s.QueryAll("select option") {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("unexpected redundant 'Choose one' option on always-selected select")
		}
	}
}

func TestViewersCannotOpenMutationDrawers(t *testing.T) {
	for _, address := range []string{
		"?open=new",
		"?edit=checking",
		"?confirm=checking",
		"?open=confirm",
		"?match=checking",
		"?attach=checking",
		"?open=transfer&account=checking",
		"?open=groups&group=new",
		"?open=banks&bank=new",
		"?open=spare&rule=new",
	} {
		t.Run(address, func(t *testing.T) {
			app, api := household(t, checking(), sapphire())
			app.Identity.Become(domain.RoleViewer)
			s := open(t, app, api, "/accounts"+address)
			s.WaitFor("viewer notice", has(s, "You can look at this page, but not change it."))
			if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
				t.Errorf("viewer sees submit button on %s", address)
			}
		})
	}
}

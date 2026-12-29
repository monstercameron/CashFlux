// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func day(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }

func asset(id, name string, t domain.AccountType) domain.Account {
	return domain.Account{
		ID: id, Name: name, Type: t, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: money.New(100_00, "USD"),
	}
}

func debt(id, name string, t domain.AccountType, sign domain.LiabilitySign) domain.Account {
	a := asset(id, name, t)
	a.Class, a.LiabilitySign = domain.ClassLiability, sign
	return a
}

// household has a used and an unused checking account, savings, a card and an archived account.
func household(t *testing.T, options ...func(*kernel.Config)) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t, options...)
	old := asset("old", "Old savings", domain.TypeSavings)
	old.Archived = true
	savings := asset("savings", "savings", domain.TypeSavings)
	savings.OpeningBalance = money.New(90_00, "USD") // 100.00 with what arrives from checking
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("checking", "Checking", domain.TypeChecking),
		savings,
		asset("spare", "Spare", domain.TypeChecking),
		debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed),
		old,
	)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "coffee", AccountID: "checking", Date: day(3), Amount: money.New(-4_00, "USD"), Desc: "Coffee"},
		domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "savings", Date: day(4), Amount: money.New(-10_00, "USD"), Desc: "Save"},
		domain.Transaction{ID: "arrived", AccountID: "savings", TransferAccountID: "checking", Date: day(4), Amount: money.New(10_00, "USD"), Desc: "Save"},
	)
	return f, accounts.New(f.Kernel)
}

func record[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], id string) T {
	t.Helper()
	value, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (T, error) { return kernel.Require(r, c, id) })
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func exists[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], id string) bool {
	t.Helper()
	ok, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		_, ok, err := kernel.Get(r, c, id)
		return ok, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func problems(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an InvalidError", err)
	}
	var codes []string
	for _, p := range invalid.Problems {
		readable(t, p)
		codes = append(codes, p.Code)
	}
	return codes
}

// readable checks that a refusal has exactly the values that its text has places for. One too many was shown to people
// as "%!(EXTRA string=Checking)".
func readable(t *testing.T, p kernel.Problem) {
	t.Helper()
	if said := kerneltext.Say(p.Code, p.Args...); strings.Contains(said, "%!") || strings.Contains(said, "%s") || strings.Contains(said, "%d") {
		t.Errorf("%s says %q", p.Code, said)
	}
}

func wantProblems(t *testing.T, err error, want ...string) {
	t.Helper()
	if got := problems(t, err); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// command is one way to change the dataset, for the promises every command keeps.
type command struct {
	run func(context.Context, accounts.API) (kernel.Receipt, error)
	// own is set for what everybody may do.
	own bool
	// moves is set when running it again later is a new fact, such as confirming a balance.
	moves bool
}

func upkeep(t *testing.T, api accounts.API) map[string]command {
	t.Helper()
	form, err := api.GroupForm(t.Context(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Every day"
	directory, err := api.Institutions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bank := directory.Rows[0].InstitutionEdit
	bank.Note = "Ask for Sam"
	extra := sweeps(t, api).Suggestions[0]
	return map[string]command{
		"fold": {own: true, run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetFolded(ctx, "daily", true)
		}},
		"group by": {own: true, run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetGrouping(ctx, accounts.ByBank)
		}},
		"archive": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetArchived(ctx, "spare", true)
		}},
		"restore": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetArchived(ctx, "old", false)
		}},
		"confirm": {moves: true, run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.ConfirmBalances(ctx, "spare", "savings", "spare")
		}},
		"household default": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetHouseholdDefault(ctx, "savings")
		}},
		"member default": {own: true, run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.SetMemberDefault(ctx, "savings")
		}},
		"transfer": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			moved := payCard()
			moved.Fee = &money.Money{Amount: 1_50, Currency: "USD"}
			moved.Bill = &accounts.BillDue{ID: "card", Day: day(9)}
			done, err := a.Transfer(ctx, moved)
			return done.Receipt, err
		}},
		"add sweep rule": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.AddSweepRule(ctx, accounts.SweepDraft{ID: "more", FromAccountID: "spare", ToAccountID: "savings", Keep: money.New(5_00, "USD"), Cadence: domain.SweepWeekly})
		}},
		"remove sweep rule": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.RemoveSweepRule(ctx, "rest")
		}},
		"approve sweep": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			done, err := a.ApproveSweep(ctx, extra, "Extra")
			return done.Receipt, err
		}},
		"dismiss sweep": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) { return a.DismissSweep(ctx, extra) }},
		"add group": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.AddGroup(ctx, accounts.GroupDraft{ID: "new", Name: "New", AccountIDs: []string{"card", "checking"}})
		}},
		"edit group": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.EditGroup(ctx, form.GroupEdit)
		}},
		"add institution": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.AddInstitution(ctx, accounts.InstitutionDraft{ID: "new", Name: "Credit union", Color: "#abc"})
		}},
		"edit institution": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) { return a.EditInstitution(ctx, bank) }},
		"remove account":   {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) { return a.Remove(ctx, "spare") }},
		"attach document": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.AttachDocument(ctx, pdf("spare", "policy", day(30)), renewal)
		}},
		"remove document": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.RemoveDocument(ctx, "held", "title", renewal)
		}},
		"remind of renewals": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.RemindOfRenewals(ctx, renewal)
		}},
		"remove group": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) { return a.RemoveGroup(ctx, "daily") }},
		"remove institution": {run: func(ctx context.Context, a accounts.API) (kernel.Receipt, error) {
			return a.RemoveInstitution(ctx, "bank")
		}},
	}
}

// seedActors adds the people that Identity.Become turns the person into.
func seedActors(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	for _, role := range []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer} {
		kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-" + string(role), Name: string(role), Role: role})
	}
}

func organised(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.AccountGroups,
		domain.AccountGroup{ID: "daily", Name: "Daily", Order: 1, AccountIDs: []string{"checking", "old"}, VarName: "day"},
		domain.AccountGroup{ID: "rest", Name: "Rest", Order: 4, AccountIDs: []string{"savings", "card"}},
	)
	kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 50_00, Enabled: true})
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "bank", Name: "Bank", Icon: "b"})
	held := asset("held", "Held", domain.TypeSavings)
	held.InstitutionID = "bank"
	held.DocRefs = []domain.AccountDocRef{{ArtifactID: "title", Label: "Title", AttachedAt: day(1), ExpiresAt: day(25)}}
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "title", Name: "title.pdf", Kind: "document", Size: 9})
	kerneltest.Seed(t, f, kernel.Accounts, held)
	return f, api
}

// TestCommandPromises checks for each command that it works, that repeating it changes nothing,
// that a viewer is refused, that a failed write leaves the dataset alone, and that undo restores it.
func TestCommandPromises(t *testing.T) {
	_, sample := organised(t)
	for name := range upkeep(t, sample) {
		t.Run(name, func(t *testing.T) {
			f, api := organised(t)
			seedActors(t, f)
			cmd := upkeep(t, api)[name]
			before := f.Store.Dump()

			f.Identity.Become(domain.RoleViewer)
			if receipt, err := cmd.run(t.Context(), api); errors.Is(err, kernel.ErrForbidden) == cmd.own {
				t.Errorf("a viewer got %v", err)
			} else if cmd.own {
				if _, err := f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
			}
			f.Identity.Become(domain.RoleOwner)
			f.Store.FailCommits(errors.New("disk full"))
			if _, err := cmd.run(t.Context(), api); err == nil {
				t.Error("a failed write was hidden")
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatal("a failed command left something behind")
			}
			f.Store.FailCommits(nil)

			receipt, err := cmd.run(t.Context(), api)
			if err != nil || !receipt.Changed() {
				t.Fatalf("changed %v, %v", receipt.Changed(), err)
			}
			after := f.Store.Dump()
			f.Clock.Set(kerneltest.Now.Add(time.Second))
			again, err := cmd.run(t.Context(), api)
			gone := errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrConflict)
			if err != nil && !gone {
				t.Errorf("a repeat got %v", err)
			}
			if !cmd.moves && (again.Changed() || !reflect.DeepEqual(after, f.Store.Dump())) {
				t.Error("a repeat changed the dataset")
			}
			if cmd.moves {
				if _, err := f.Undo(t.Context(), again); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("undo did not restore the dataset: %v", err)
			}
		})
	}
}

func TestMissingRecordsAreReported(t *testing.T) {
	f, api := organised(t)
	before := f.Store.Dump()
	for name, run := range map[string]func() error{
		"archive":    func() error { _, err := api.SetArchived(t.Context(), "nope", true); return err },
		"confirm":    func() error { _, err := api.ConfirmBalances(t.Context(), "spare", "nope"); return err },
		"default":    func() error { _, err := api.SetHouseholdDefault(t.Context(), "nope"); return err },
		"member":     func() error { _, err := api.SetMemberDefault(t.Context(), "spare"); return err },
		"remove":     func() error { _, err := api.Remove(t.Context(), "nope"); return err },
		"group form": func() error { _, err := api.GroupForm(t.Context(), "nope"); return err },
		"group's account": func() error {
			_, err := api.AddGroup(t.Context(), accounts.GroupDraft{ID: "g", Name: "G", AccountIDs: []string{"nope"}})
			return err
		},
		"remove group":       func() error { _, err := api.RemoveGroup(t.Context(), "nope"); return err },
		"remove institution": func() error { _, err := api.RemoveInstitution(t.Context(), "nope"); return err },
	} {
		if err := run(); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused command changed the dataset")
	}
}

func TestConfirmBalances(t *testing.T) {
	f, api := household(t)
	receipt, err := api.ConfirmBalances(t.Context(), "spare", "savings", "spare")
	if err != nil || len(receipt.Changes) != 2 {
		t.Fatalf("%d changes, %v", len(receipt.Changes), err)
	}
	if got := record(t, f, kernel.Accounts, "spare").BalanceAsOf; !got.Equal(kerneltest.Now) {
		t.Errorf("confirmed at %v", got)
	}
}

func TestDefaults(t *testing.T) {
	f, api := household(t)
	seedActors(t, f)
	if _, err := api.SetHouseholdDefault(t.Context(), "spare"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetMemberDefault(t.Context(), "savings"); err != nil || record(t, f, kernel.Members, "member-owner").Prefs.DefaultAccountID != "savings" {
		t.Fatalf("the member default was not kept: %v", err)
	}
	_, err := api.SetHouseholdDefault(t.Context(), "old")
	wantProblems(t, err, accounts.ProblemDefaultArchived)
	_, err = api.SetMemberDefault(t.Context(), "old")
	wantProblems(t, err, accounts.ProblemDefaultArchived)
	if _, err = api.SetMemberDefault(t.Context(), "nope"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an account that does not exist: %v", err)
	}

	kerneltest.Seed(t, f, kernel.Accounts, asset("house", "House", domain.TypeProperty))
	_, err = api.SetHouseholdDefault(t.Context(), "house") // nothing is ever paid from a house
	wantProblems(t, err, accounts.ProblemNoCash)

	// Archiving keeps the choice for when the account comes back.
	if _, err := api.SetArchived(t.Context(), "spare", true); err != nil {
		t.Fatal(err)
	}
	if got := householdDefault(t, f); got != "spare" {
		t.Errorf("the household default became %q", got)
	}
	if _, err := api.SetHouseholdDefault(t.Context(), ""); err != nil || householdDefault(t, f) != "" {
		t.Errorf("the household default was not cleared: %v", err)
	}
	if _, err := api.SetMemberDefault(t.Context(), ""); err != nil || record(t, f, kernel.Members, "member-owner").Prefs.DefaultAccountID != "" {
		t.Errorf("the member default was not cleared: %v", err)
	}
}

func householdDefault(t *testing.T, f *kerneltest.Fixture) string {
	t.Helper()
	value, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (settings.Settings, error) { return kernel.Settings(r) })
	if err != nil {
		t.Fatal(err)
	}
	return value.DefaultAccountID
}

func TestGroupForm(t *testing.T) {
	f, api := organised(t)
	form, err := api.GroupForm(t.Context(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	want := []accounts.GroupChoice{
		{AccountID: "card", Name: "Card", OtherGroup: "Rest"},
		{AccountID: "checking", Name: "Checking"},
		{AccountID: "held", Name: "Held"},
		{AccountID: "savings", Name: "savings", OtherGroup: "Rest"},
		{AccountID: "spare", Name: "Spare"},
	}
	if !reflect.DeepEqual(form.Choices, want) || form.Name != "Daily" || form.Stamp == "" || !form.CanEdit {
		t.Errorf("got %+v", form)
	}
	f.Identity.Become(domain.RoleViewer)
	blank, err := api.GroupForm(t.Context(), "")
	if err != nil || blank.CanEdit || blank.ID != "" || len(blank.Choices) != 5 {
		t.Errorf("a new group for a viewer: %+v, %v", blank, err)
	}
}

// The form held archived accounts that it did not show, and an account that was gone, which every save then missed.
func TestAGroupFormHoldsWhatItOffers(t *testing.T) {
	f, api := organised(t)
	kerneltest.Seed(t, f, kernel.AccountGroups, domain.AccountGroup{ID: "past", Name: "Past", AccountIDs: []string{"gone", "old", "spare"}})
	form, err := api.GroupForm(t.Context(), "past")
	if err != nil || !slices.Equal(form.AccountIDs, []string{"spare"}) || form.Archived != 1 {
		t.Fatalf("the form holds %v and %d archived, %v", form.AccountIDs, form.Archived, err)
	}
	if _, err := api.EditGroup(t.Context(), form.GroupEdit); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.AccountGroups, "past").AccountIDs; !slices.Equal(got, []string{"spare", "old"}) {
		t.Errorf("the group has %v", got)
	}
}

func TestGroupsSplitTheAccountsBetweenThem(t *testing.T) {
	f, api := organised(t)
	form, err := api.GroupForm(t.Context(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	form.Name, form.AccountIDs = " Daily money ", []string{"savings", "spare", "savings"}
	if _, err := api.EditGroup(t.Context(), form.GroupEdit); err != nil {
		t.Fatal(err)
	}
	daily := record(t, f, kernel.AccountGroups, "daily")
	want := domain.AccountGroup{ID: "daily", Name: "Daily money", Order: 1, AccountIDs: []string{"savings", "spare", "old"}, VarName: "day"}
	if !reflect.DeepEqual(daily, want) {
		t.Errorf("got %+v; the archived account and the group's other details stay", daily)
	}
	if rest := record(t, f, kernel.AccountGroups, "rest"); !reflect.DeepEqual(rest.AccountIDs, []string{"card"}) {
		t.Errorf("savings is still in the other group: %v", rest.AccountIDs)
	}
	if _, err := api.EditGroup(t.Context(), form.GroupEdit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form got %v", err)
	}
	if _, err := api.AddGroup(t.Context(), accounts.GroupDraft{ID: "new", Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.AccountGroups, "new").Order; got != 5 {
		t.Errorf("the new group is at %d, want the end", got)
	}
	_, err = api.AddGroup(t.Context(), accounts.GroupDraft{ID: "new", Name: "Another"})
	if !errors.Is(err, kernel.ErrExists) {
		t.Errorf("the same id for another group got %v", err)
	}
	_, err = api.AddGroup(t.Context(), accounts.GroupDraft{ID: "blank", Name: " "})
	wantProblems(t, err, accounts.ProblemGroupName)
}

func TestInstitutions(t *testing.T) {
	f, api := organised(t)
	draft := accounts.InstitutionDraft{ID: "abc", Name: " Alpha ", Color: " #aabbcc ", SupportPhone: " 1 ", SupportURL: " https://a.example ", Note: " n "}
	if _, err := api.AddInstitution(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	directory, err := api.Institutions(t.Context())
	if err != nil || len(directory.Rows) != 2 || !directory.CanEdit {
		t.Fatalf("got %+v, %v", directory, err)
	}
	alpha, bank := directory.Rows[0], directory.Rows[1]
	if want := (accounts.InstitutionDraft{ID: "abc", Name: "Alpha", Color: "#aabbcc", SupportPhone: "1", SupportURL: "https://a.example", Note: "n"}); alpha.InstitutionDraft != want {
		t.Errorf("got %+v", alpha.InstitutionDraft)
	}
	if alpha.Accounts != 0 || bank.Color != "" || bank.Accounts != 1 {
		t.Errorf("got %+v and %+v", alpha, bank)
	}

	bank.Name, bank.Color = " ", "red; background: url(x)"
	_, err = api.EditInstitution(t.Context(), bank.InstitutionEdit)
	wantProblems(t, err, accounts.ProblemInstitutionName, accounts.ProblemInstitutionColor)
	for _, bad := range []string{"not a site", "javascript:alert(1)", "data:text/html,hi"} {
		badDraft := accounts.InstitutionDraft{ID: "bad-url", Name: "Bad", SupportURL: bad}
		_, err = api.AddInstitution(t.Context(), badDraft)
		wantProblems(t, err, accounts.ProblemInstitutionSite)
	}
	for i, good := range []string{"beaconbank.example", "https://beaconbank.example"} {
		goodDraft := accounts.InstitutionDraft{ID: "good-url-" + string(rune('a'+i)), Name: "Good", SupportURL: good}
		if _, err = api.AddInstitution(t.Context(), goodDraft); err != nil {
			t.Errorf("valid website %q rejected: %v", good, err)
		}
	}
	bank.Name, bank.Color = "Big bank", ""
	if _, err := api.EditInstitution(t.Context(), bank.InstitutionEdit); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Institutions, "bank"); got.Name != "Big bank" || got.Icon != "b" {
		t.Errorf("got %+v", got)
	}
	if _, err := api.EditInstitution(t.Context(), bank.InstitutionEdit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form got %v", err)
	}
	if _, err := api.RemoveInstitution(t.Context(), "bank"); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Accounts, "held"); got.InstitutionID != "" || got.Institution != "Big bank" {
		t.Errorf("the account is held at %q, %q", got.InstitutionID, got.Institution)
	}
}

// A bank whose name was typed on an account stood on the page and was missing in the list of banks. Adding it there made a
// second one of the same name without accounts.
func TestABankThatIsOnlyANameIsInTheList(t *testing.T) {
	f, api := household(t)
	held := func(id, bank string) domain.Account {
		a := asset(id, id, domain.TypeChecking)
		a.Institution = bank
		return a
	}
	kerneltest.Seed(t, f, kernel.Accounts, held("daily", "Harbor Bank"), held("rent", "harbor bank "), held("none", ""), held("old", "Credit Union"))
	rows := func() []accounts.InstitutionRow {
		t.Helper()
		directory, err := api.Institutions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return directory.Rows
	}
	if got := rows(); len(got) != 2 || got[0].Name != "Credit Union" || got[1].Name != "Harbor Bank" || got[1].ID != "" || got[1].Accounts != 2 || got[0].Key == got[1].Key {
		t.Fatalf("%+v", got)
	}
	// Adding one with the same name joins them, and so does entering more about the one in the list under another name.
	for _, draft := range []accounts.InstitutionDraft{{ID: "harbor", Name: "HARBOR BANK", SupportPhone: "1"}, {ID: "union", Name: "Union", Known: "Credit Union"}} {
		if _, err := api.AddInstitution(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	if got := rows(); len(got) != 2 || got[0].ID != "harbor" || got[0].Accounts != 2 || got[1].ID != "union" || got[1].Accounts != 1 {
		t.Errorf("%+v", got)
	}
	for account, bank := range map[string]string{"daily": "harbor", "rent": "harbor", "old": "union", "none": ""} {
		if got := record(t, f, kernel.Accounts, account); got.InstitutionID != bank || got.Institution != "" {
			t.Errorf("%s is held at %q, %q", account, got.InstitutionID, got.Institution)
		}
	}
	// An account that got the name in another way, such as from a file, is held at the record of that name.
	kerneltest.Seed(t, f, kernel.Accounts, held("later", "harbor bank"))
	form, err := api.Form(t.Context(), "later")
	details, wrong := api.Details(t.Context(), "later", 0)
	if err != nil || wrong != nil || form.InstitutionID != "harbor" || details.Bank != "HARBOR BANK" || len(details.Form.Institutions) != 1 || rows()[0].Accounts != 3 {
		t.Errorf("%+v, %+v, %v, %v", form.Details, details.Row, err, wrong)
	}
	edit := rows()[0].InstitutionEdit
	edit.Name = "Harbour"
	if _, err := api.EditInstitution(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := rows(); len(got) != 2 || got[0].Name != "Harbour" || got[0].Accounts != 3 {
		t.Errorf("a new name of the bank lost an account: %+v", got)
	}
}

func TestAsideMarksUnratedForeignCurrency(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("checking", "Checking", domain.TypeChecking))
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID: "trip", Name: "Kyoto", TargetAmount: money.New(500000, "JPY"),
		Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: money.New(10000, "JPY")}},
	})
	d, err := api.Details(t.Context(), "checking", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Aside) != 1 || !d.Aside[0].NoRate || d.Aside[0].Amount.Currency != "JPY" {
		t.Errorf("expected aside with NoRate=true JPY, got %+v", d.Aside)
	}
}

func TestStartOwedMinInt64RefusedWithoutPanic(t *testing.T) {
	f, api := household(t)
	_ = f
	draft := accounts.Draft{
		ID:    "min-debt",
		Start: &accounts.Start{Amount: money.New(math.MinInt64, "USD"), Owed: true},
	}
	draft.Name, draft.Type, draft.Currency, draft.OwnerID = "Overflow Card", domain.TypeCreditCard, "USD", domain.GroupOwnerID
	if _, err := api.Add(t.Context(), draft); err == nil {
		t.Fatal("expected error for MinInt64 owed start balance")
	}
}

func TestDetailsAsideSkipsSettledAndArchivedWaitingTransfers(t *testing.T) {
	f, api := household(t)
	chk := asset("checking", "Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(2000_00)
	sav := asset("savings", "Savings", domain.TypeSavings)
	kerneltest.Seed(t, f, kernel.Accounts, chk, sav)
	arrives := usd(200_00)
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{
		ID: "wait-1", FromID: "checking", DestinationID: "savings",
		DestinationKind: domain.EarmarkKindAccount, Amount: usd(200_00), Currency: "USD",
		Arrives: &arrives, Note: "Move to Savings", CreatedAt: day(10),
	})

	// Open before any transfer settles it.
	if got := details(t, api, "savings", 0); len(got.Aside) != 1 || got.Aside[0].Amount != usd(200_00) {
		t.Fatalf("open aside = %+v, want 1 item of $200.00", got.Aside)
	}

	// Archiving the source hides it; unarchiving brings it back.
	if _, err := api.SetArchived(t.Context(), "checking", true); err != nil {
		t.Fatal(err)
	}
	if got := details(t, api, "savings", 0); len(got.Aside) != 0 {
		t.Fatalf("aside with archived source = %+v, want empty", got.Aside)
	}
	if _, err := api.SetArchived(t.Context(), "checking", false); err != nil {
		t.Fatal(err)
	}
	if got := details(t, api, "savings", 0); len(got.Aside) != 1 {
		t.Fatalf("aside after unarchive = %+v, want 1 item", got.Aside)
	}

	// Booking a transfer settles the waiting transfer; undoing brings it back.
	receipt, err := api.Transfer(t.Context(), accounts.Transfer{
		ID: "t-settle", FromAccountID: "checking", ToAccountID: "savings",
		Day: day(12), Description: "Move to Savings", Amount: usd(200_00),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := details(t, api, "savings", 0); len(got.Aside) != 0 {
		t.Fatalf("aside after settling transfer = %+v, want empty", got.Aside)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt.Receipt); err != nil {
		t.Fatal(err)
	}
	if got := details(t, api, "savings", 0); len(got.Aside) != 1 {
		t.Fatalf("aside after undoing transfer = %+v, want 1 item", got.Aside)
	}
}

// The list of banks says how many accounts each one has, and how many of those are archived.
func TestABankCountsItsArchivedAccounts(t *testing.T) {
	f, api := household(t)
	for id, archived := range map[string]bool{"one": false, "two": false, "three": true} {
		held := asset(id, id, domain.TypeSavings)
		held.Institution, held.Archived = "Harbor Bank", archived
		kerneltest.Seed(t, f, kernel.Accounts, held)
	}
	got, err := api.Institutions(t.Context())
	if err != nil || len(got.Rows) != 1 || got.Rows[0].Accounts != 3 || got.Rows[0].Archived != 1 {
		t.Errorf("the banks are %+v, %v", got.Rows, err)
	}
}

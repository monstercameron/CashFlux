// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/txnform"
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func wallet() accounts.Draft {
	return accounts.Draft{ID: "wallet", Details: accountedit.Details{
		Name: " Wallet ", Type: domain.TypeCash, OwnerID: "ana", Currency: "usd", Opening: usd(20_00),
	}}
}

// problemCodes lists what an error rejects, as field=code.
func problemCodes(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v, want rejected input", err)
	}
	var codes []string
	for _, p := range invalid.Problems {
		readable(t, p)
		codes = append(codes, p.Field+"="+p.Code)
	}
	return codes
}

func history(t *testing.T, f *kerneltest.Fixture, accountID string) []domain.BalanceSnapshot {
	t.Helper()
	return slices.DeleteFunc(kerneltest.All(t, f, kernel.BalanceSnapshots), func(s domain.BalanceSnapshot) bool {
		return s.AccountID != accountID
	})
}

func TestAddCreatesTheAccountWithItsFirstBalancePoint(t *testing.T) {
	f, api := household(t)
	receipt, err := api.Add(t.Context(), wallet())
	if err != nil {
		t.Fatal(err)
	}
	got := record(t, f, kernel.Accounts, "wallet")
	if got.Name != "Wallet" || got.Currency != "USD" || got.Class != domain.ClassAsset ||
		got.Scope != domain.ScopeIndividual || got.OpeningBalance != usd(20_00) || !got.BalanceAsOf.Equal(f.Clock.Now()) {
		t.Fatalf("account = %+v", got)
	}
	points := history(t, f, "wallet")
	if len(points) != 1 || points[0].BalanceMinor != 20_00 || !points[0].AsOf.Equal(f.Clock.Now()) {
		t.Fatalf("balance history = %+v", points)
	}

	f.Clock.Set(f.Clock.Now().Add(time.Minute))
	if again, err := api.Add(t.Context(), wallet()); err != nil || again.Changed() {
		t.Fatalf("a second submit: %v, changed %v", err, again.Changed())
	}
	other := wallet()
	other.Name = "Purse"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Fatalf("a different account under the same id: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if exists(t, f, kernel.Accounts, "wallet") || len(history(t, f, "wallet")) != 0 {
		t.Fatal("undo left something behind")
	}
}

// A purchase on a new card raises the debt and is spending, whichever sign its form used (#530).
func TestAPurchaseOnANewCardIsSpendingAndIsOwed(t *testing.T) {
	for name, draft := range map[string]func(*accounts.Draft){
		"a positive amount": func(d *accounts.Draft) { d.Opening = usd(1000_00) },
		"a negative amount": func(d *accounts.Draft) { d.Opening = usd(-1000_00) },
		"said to be owed":   func(d *accounts.Draft) { d.Start = &accounts.Start{Amount: usd(1000_00), Owed: true} },
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			card := wallet()
			card.Name, card.Type = "New card", domain.TypeCreditCard
			draft(&card)
			if _, err := api.Add(t.Context(), card); err != nil {
				t.Fatal(err)
			}
			account := record(t, f, kernel.Accounts, "wallet")
			row, err := txnform.BuildQuick(txnform.QuickDraft{Amount: "50", Direction: "Expense", Payee: "Shop", Date: "2026-03-18"},
				[]domain.Account{account}, "wallet", "", "row", kerneltest.Now)
			if err != nil {
				t.Fatal(err)
			}
			balance, err := ledger.Balance(account, []domain.Transaction{row})
			if err != nil {
				t.Fatal(err)
			}
			if got := reconcile.Stated(balance.Amount, reconcile.ConventionFor(account)); !row.IsExpense() || got != -1050_00 {
				t.Errorf("spending %v, balance %d", row.IsExpense(), got)
			}
		})
	}
}

func TestAddKeepsTheSignOfANewDebt(t *testing.T) {
	f, api := household(t)
	loan := wallet()
	rate := 4.5
	loan.Name, loan.Type, loan.Opening, loan.APR, loan.Lender = "Loan", domain.TypeLoan, usd(-500_00), &rate, "city bank"
	if _, err := api.Add(t.Context(), loan); err != nil {
		t.Fatal(err)
	}
	got := record(t, f, kernel.Accounts, "wallet")
	if got.LiabilitySign != domain.LiabilityNegativeOwed || got.Institution != "City Bank" {
		t.Fatalf("sign %q, institution %q", got.LiabilitySign, got.Institution)
	}
	if apr, known := got.RateAPR(); !known || apr != 4.5 {
		t.Fatalf("rate = %v, %v", apr, known)
	}
}

func TestAccountFormRefusesWhatCannotBeRight(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.CustomFields,
		customfields.Def{ID: "f1", EntityType: "account", Key: "branch", Label: "Branch", Type: customfields.TypeText, Required: true},
		customfields.Def{ID: "f2", EntityType: "goal", Key: "why", Label: "Why", Type: customfields.TypeText, Required: true},
	)
	for name, tt := range map[string]struct {
		change func(*accounts.Draft)
		want   []string
	}{
		"nothing filled in": {func(d *accounts.Draft) { d.Details = accountedit.Details{}; d.OwnerID = "ana" },
			[]string{"name=accounts.problem.missing", "currency=accounts.problem.missing", "type=accounts.problem.unusable"}},
		"unknown owner":       {func(d *accounts.Draft) { d.OwnerID = "bob" }, []string{"owner=accounts.problem.unusable"}},
		"no owner":            {func(d *accounts.Draft) { d.OwnerID = "" }, []string{"ownerId=accounts.problem.unusable"}},
		"name in use":         {func(d *accounts.Draft) { d.Name = "Savings" }, []string{"name=accounts.problem.nameTaken"}},
		"formula name in use": {func(d *accounts.Draft) { d.VarName = "savings" }, []string{"var-name=accounts.problem.handleTaken"}},
		"owes too much to count": {func(d *accounts.Draft) {
			d.Type, d.Opening, d.Start = domain.TypeLoan, money.Money{}, &accounts.Start{Amount: usd(math.MinInt64), Owed: true}
		}, []string{"opening=accounts.problem.tooLarge"}},
		"other currency": {func(d *accounts.Draft) { d.Opening = money.New(1, "EUR") },
			[]string{"opening=accounts.problem.unusable"}},
		"score":        {func(d *accounts.Draft) { d.Liquidity = 101 }, []string{"liquidity=accounts.problem.range"}},
		"due day":      {func(d *accounts.Draft) { d.Type, d.DueDay = domain.TypeLoan, 32 }, []string{"due-day=accounts.problem.range"}},
		"credit limit": {func(d *accounts.Draft) { d.Type, d.CreditLimit = domain.TypeLoan, usd(-1) }, []string{"credit-limit=accounts.problem.negative"}},
		"custom field": {func(d *accounts.Draft) { d.Custom = nil }, []string{"custom.branch=accounts.problem.custom"}},
	} {
		t.Run(name, func(t *testing.T) {
			draft := wallet()
			draft.Custom = map[string]any{"branch": "Main street"}
			tt.change(&draft)
			_, err := api.Add(t.Context(), draft)
			if got := problemCodes(t, err); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("problems = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSharesNeedTwoMembersAndAddUp(t *testing.T) {
	f, api := household(t)
	draft := wallet()
	draft.Shares = map[string]int{"ana": 60}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatalf("with one member there is nothing to split: %v", err)
	}
	if got := record(t, f, kernel.Accounts, "wallet").OwnershipShares; got != nil {
		t.Fatalf("shares = %v, want none", got)
	}
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "bo", Name: "Bo"})
	draft.ID, draft.Name = "joint", "Joint"
	_, err := api.Add(t.Context(), draft)
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"owner-shares=accounts.problem.shares"}) {
		t.Fatalf("problems = %v", got)
	}
	draft.Shares["bo"] = 40
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
}

func edit(t *testing.T, api accounts.API, id string) accounts.Edit {
	t.Helper()
	form, err := api.Form(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return form.Edit
}

func TestEditChangesTheAccountAndItsBalanceTogether(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	change := edit(t, api, "checking")
	change.Name = "Main account"
	change.Balance = &accounts.BalanceUpdate{EntryID: "fix", Target: usd(90_00), Description: "Balance correction"}

	f.Store.FailCommits(errors.New("disk full"))
	if _, err := api.Edit(t.Context(), change); err == nil {
		t.Fatal("a failed commit was reported as saved")
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a failed commit changed something")
	}

	receipt, err := api.Edit(t.Context(), change)
	if err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Accounts, "checking"); got.Name != "Main account" || !got.BalanceAsOf.Equal(f.Clock.Now()) {
		t.Fatalf("account = %+v", got)
	}
	if got := record(t, f, kernel.Transactions, "fix"); got.Amount != usd(4_00) || !got.IsBalanceCheckpoint() {
		t.Fatalf("correction = %+v, want 4.00 on top of the 86.00 on record", got)
	}
	if _, err := api.Edit(t.Context(), change); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("an outdated form: %v, want a conflict", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("undo did not restore the account and its balance")
	}
}

func TestEditKeepsRecordedAmountsMeaningful(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "h", AccountID: "savings"})
	kerneltest.Seed(t, f, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "p1", AccountID: "spare", BalanceMinor: 1, Currency: "USD", AsOf: day(1)})
	kerneltest.Seed(t, f, kernel.Accounts, asset("jar", "Jar", domain.TypeCash))
	kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "plan", FromID: "jar", DestinationID: "card", Amount: money.New(5_00, "USD"), Currency: "USD"})
	toEuro := func(id string) error {
		change := edit(t, api, id)
		change.Currency, change.Opening = "EUR", money.New(120_00, "EUR")
		_, err := api.Edit(t.Context(), change)
		return err
	}
	for _, id := range []string{"checking", "savings", "jar"} {
		if got := problemCodes(t, toEuro(id)); !reflect.DeepEqual(got, []string{"currency=accounts.problem.currencyFixed"}) {
			t.Errorf("%s: problems = %v", id, got)
		}
	}
	if err := toEuro("spare"); err != nil {
		t.Fatal(err)
	}
	points := history(t, f, "spare")
	if len(points) != 2 || points[0].Currency != "EUR" || points[1].Currency != "EUR" {
		t.Fatalf("balance history = %+v, want both points in the new currency", points)
	}

	change := edit(t, api, "checking")
	change.Type = domain.TypeLoan
	_, err := api.Edit(t.Context(), change)
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"type=accounts.problem.kindFixed"}) {
		t.Fatalf("problems = %v", got)
	}
	card := edit(t, api, "card")
	card.Opening = usd(-5_00)
	if _, err := api.Edit(t.Context(), card); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Accounts, "card").LiabilitySign; got != domain.LiabilityPositiveOwed {
		t.Fatalf("sign = %q, want it kept", got)
	}

	// An account with realized sales cannot change between taxed and tax-free (retirement).
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("broker", "Broker", domain.TypeInvestment),
		asset("roth", "Roth", domain.TypeRetirement),
	)
	kerneltest.Seed(t, f, kernel.RealizedSales,
		domain.RealizedSale{ID: "s-broker", AccountID: "broker"},
		domain.RealizedSale{ID: "s-roth", AccountID: "roth"},
	)
	for id, next := range map[string]domain.AccountType{"broker": domain.TypeRetirement, "roth": domain.TypeInvestment} {
		ch := edit(t, api, id)
		ch.Type = next
		_, err := api.Edit(t.Context(), ch)
		if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"type=accounts.problem.taxKindFixed"}) {
			t.Fatalf("%s -> %s: problems = %v", id, next, got)
		}
	}
}

func TestSetBalanceReachesTheTargetHoweverADebtIsStored(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, debt("loan", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed))
	for _, id := range []string{"checking", "card", "loan"} {
		update := accounts.BalanceUpdate{EntryID: "fix-" + id, Target: usd(-75_50), Description: "Correction"}
		preview, err := api.PreviewBalance(t.Context(), id, update)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetBalance(t.Context(), id, update); err != nil {
			t.Fatal(err)
		}
		now, err := api.Balance(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if now.Now != usd(-75_50) || preview.Target != now.Now || preview.Difference != usd(-75_50-preview.Now.Amount) {
			t.Errorf("%s: balance %v after the preview %+v", id, now.Now, preview)
		}
		if again, err := api.SetBalance(t.Context(), id, update); err != nil || again.Changed() {
			t.Errorf("%s: a second submit: %v, changed %v", id, err, again.Changed())
		}
	}
}

func TestANewCorrectionReplacesTheOldOne(t *testing.T) {
	f, api := household(t)
	set := func(entry string, target int64) {
		t.Helper()
		if _, err := api.SetBalance(t.Context(), "checking", accounts.BalanceUpdate{EntryID: entry, Target: usd(target)}); err != nil {
			t.Fatal(err)
		}
	}
	set("first", 50_00)
	set("second", 70_00)
	if exists(t, f, kernel.Transactions, "first") {
		t.Fatal("the first correction is still there")
	}
	if got := record(t, f, kernel.Transactions, "second").Amount; got != usd(-16_00) {
		t.Fatalf("correction = %v, want the difference to the 86.00 on record", got)
	}
	set("third", 86_00)
	if exists(t, f, kernel.Transactions, "second") || exists(t, f, kernel.Transactions, "third") {
		t.Fatal("a balance that matches the record needs no correction")
	}
}

func TestSetBalanceIsAboutOneDay(t *testing.T) {
	f, api := household(t)
	today := f.Clock.Now()
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "later", AccountID: "checking", Date: today.AddDate(0, 0, 5), Amount: usd(1000_00), Desc: "Salary"})
	if _, err := api.SetBalance(t.Context(), "checking", accounts.BalanceUpdate{EntryID: "fix", Target: usd(80_00), Day: day(3)}); err != nil {
		t.Fatal(err)
	}
	now, err := api.Balance(t.Context(), "checking")
	if err != nil {
		t.Fatal(err)
	}
	if now.Now != usd(70_00) {
		t.Fatalf("balance today = %v, want 80.00 on the third less the 10.00 of the fourth, without the salary to come", now.Now)
	}
	_, err = api.SetBalance(t.Context(), "checking", accounts.BalanceUpdate{EntryID: "x", Target: usd(1), Day: today.AddDate(0, 0, 1)})
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"day=accounts.problem.futureBalance"}) {
		t.Fatalf("problems = %v", got)
	}
}

func TestSetBalanceRefusals(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	update := accounts.BalanceUpdate{EntryID: "fix", Target: usd(1_00)}
	shown := usd(85_00)
	stale := update
	stale.Shown = &shown
	if _, err := api.SetBalance(t.Context(), "checking", stale); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a balance that moved meanwhile: %v", err)
	}
	_, err := api.SetBalance(t.Context(), "old", update)
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"account=accounts.problem.archived"}) {
		t.Errorf("archived: %v", got)
	}
	foreign := update
	foreign.Target = money.New(1, "EUR")
	if _, err := api.SetBalance(t.Context(), "checking", foreign); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("another currency: %v", err)
	}
	huge := update
	huge.Target = usd(-1 << 63)
	if _, err := api.SetBalance(t.Context(), "checking", huge); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("an amount that does not fit: %v", err)
	}
	lost := update
	lost.CategoryID = "gone"
	if _, err := api.SetBalance(t.Context(), "checking", lost); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown category: %v", err)
	}
	if _, err := api.Balance(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown account: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	_, addErr := api.Add(t.Context(), wallet())
	_, setErr := api.SetBalance(t.Context(), "checking", update)
	_, editErr := api.Edit(t.Context(), edit(t, api, "checking"))
	for name, err := range map[string]error{"add": addErr, "set": setErr, "edit": editErr} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by a viewer: %v", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a refused command changed something")
	}
}

func TestFormOffersWhatCanBeChosen(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "b", Name: "Bank"})
	blank, err := api.Form(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if blank.Type != domain.TypeChecking || blank.OwnerID != domain.GroupOwnerID || blank.Currencies[0] != blank.Currency ||
		len(blank.Owners) != 2 || len(blank.Institutions) != 1 || !blank.CanEdit || blank.CurrencyFixed {
		t.Fatalf("form = %+v", blank)
	}
	used, err := api.Form(t.Context(), "checking")
	if err != nil {
		t.Fatal(err)
	}
	if used.Name != "Checking" || !used.CurrencyFixed || !used.KindFixed || used.Stamp == "" {
		t.Fatalf("form = %+v", used)
	}
	if _, err := api.Form(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("form of an unknown account: %v", err)
	}
}

func TestSetInstitutionLinksTheDirectoryOrKeepsTheText(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Institutions,
		domain.Institution{ID: "b2", Name: "City Bank"}, domain.Institution{ID: "b1", Name: "city bank"})
	for _, tt := range []struct{ typed, linked, text, shown string }{
		{" CITY BANK ", "b1", "", "city bank"},
		{"credit union", "", domain.NormalizeInstitution("credit union"), domain.NormalizeInstitution("credit union")},
		{"", "", "", ""},
	} {
		chosen, err := api.SetInstitution(t.Context(), "checking", tt.typed)
		if err != nil {
			t.Fatal(err)
		}
		got := record(t, f, kernel.Accounts, "checking")
		if got.InstitutionID != tt.linked || got.Institution != tt.text || chosen.Name != tt.shown {
			t.Errorf("%q: linked %q, text %q, shown %q", tt.typed, got.InstitutionID, got.Institution, chosen.Name)
		}
		if again, err := api.SetInstitution(t.Context(), "checking", tt.typed); err != nil || again.Changed() {
			t.Errorf("%q: a second submit: %v, changed %v", tt.typed, err, again.Changed())
		}
	}
	if _, err := api.SetInstitution(t.Context(), "gone", "x"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.SetInstitution(t.Context(), "checking", "x"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer: %v", err)
	}
}

// An account that is changed into a debt is stored like a new debt, so that a purchase raises what is owed
// and money sent to it lowers it, with the two sides of a transfer in opposite directions. One that is no
// debt after all starts with what was missing.
func TestAnEditGivesADebtTheSignOfANewOne(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "was-cash", Name: "Was cash", OwnerID: "ana", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(300_00)},
		domain.Account{ID: "old-debt", Name: "Old debt", OwnerID: "ana", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(300_00), LiabilitySign: domain.LiabilityPositiveOwed})
	turn := func(id string, kind domain.AccountType) domain.Account {
		t.Helper()
		before := f.Store.Dump()
		change := edit(t, api, id)
		change.Type = kind
		receipt, err := api.Edit(t.Context(), change)
		if err != nil {
			t.Fatal(err)
		}
		changed := record(t, f, kernel.Accounts, id)
		undone, err := f.Kernel.Undo(t.Context(), receipt)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Fatal("undo did not bring the account back")
		}
		if _, err := f.Kernel.Undo(t.Context(), undone); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if got := turn("was-cash", domain.TypeLoan); got.LiabilitySign != domain.LiabilityNegativeOwed || got.OpeningBalance != usd(-300_00) {
		t.Fatalf("a debt with %q and %v", got.LiabilitySign, got.OpeningBalance)
	}
	if got := turn("old-debt", domain.TypeChecking); got.LiabilitySign != "" || got.OpeningBalance != usd(-300_00) {
		t.Fatalf("no debt with %q and %v", got.LiabilitySign, got.OpeningBalance)
	}
	receipt, err := api.Transfer(t.Context(), accounts.Transfer{ID: "pay", FromAccountID: "checking", ToAccountID: "was-cash", Amount: usd(50_00), Day: day(4)})
	if err != nil {
		t.Fatal(err)
	}
	sides := make(map[string]money.Money)
	for _, change := range receipt.Changes {
		if change.Table == kernel.Transactions.Table() {
			row := record(t, f, kernel.Transactions, change.ID)
			sides[row.AccountID] = row.Amount
		}
	}
	if want := map[string]money.Money{"checking": usd(-50_00), "was-cash": usd(50_00)}; !reflect.DeepEqual(sides, want) {
		t.Fatalf("the sides are %v, want %v", sides, want)
	}
}

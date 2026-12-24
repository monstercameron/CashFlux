// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
)

// asViewer makes every later mutation on app fail the read-only guard.
func asViewer(app *App) {
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleViewer })
}

func acctCovAsset(id, name string, openingMinor int64, asOf time.Time) domain.Account {
	return domain.Account{
		ID: id, Name: name, Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(openingMinor, "USD"), BalanceAsOf: asOf,
	}
}

// acctCovCheckpoint stores a provisional balance checkpoint on the account dated at.
func acctCovCheckpoint(t *testing.T, app *App, id, accountID string, deltaMinor int64, at time.Time) {
	t.Helper()
	tx, ok := provisional.New(id, accountID, "Checkpoint", 0, deltaMinor, "USD", at, at)
	if !ok {
		t.Fatalf("checkpoint %s: zero delta", id)
	}
	if err := app.PutTransaction(tx); err != nil {
		t.Fatalf("PutTransaction %s: %v", id, err)
	}
}

func TestAccountHasTransactionsCountsTransferLegs(t *testing.T) {
	app := newApp(t, false)
	for _, ac := range []domain.Account{
		acctCovAsset("a", "A", 100000, time.Time{}),
		acctCovAsset("b", "B", 0, time.Time{}),
		acctCovAsset("c", "C", 0, time.Time{}),
	} {
		if err := app.PutAccount(ac); err != nil {
			t.Fatal(err)
		}
	}
	if app.AccountHasTransactions("a") {
		t.Fatal("a fresh account reports transactions")
	}
	if _, _, err := app.CreateTransferPair(TransferParams{FromAccountID: "a", ToAccountID: "b", AmountMinor: 1000}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"a": true, "b": true, "c": false, "ghost": false} {
		if got := app.AccountHasTransactions(id); got != want {
			t.Errorf("AccountHasTransactions(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestAnchoredBalanceReadsPreferTheNearestSnapshot(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	app := newApp(t, false)
	// Opening 1,000.00 confirmed on the 1st becomes the first anchor.
	if err := app.PutAccount(acctCovAsset("chk", "Checking", 100000, day(1))); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutBalanceSnapshot(domain.BalanceSnapshot{ID: "snap-10", AccountID: "chk", BalanceMinor: 150000, Currency: "USD", AsOf: day(10)}); err != nil {
		t.Fatal(err)
	}
	for _, tx := range []domain.Transaction{
		{ID: "t5", AccountID: "chk", Date: day(5), Desc: "Deposit", Amount: money.New(2000, "USD")},
		{ID: "t12", AccountID: "chk", Date: day(12), Desc: "Coffee", Amount: money.New(-500, "USD")},
	} {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		day  time.Time
		want int64
	}{
		{"before any anchor falls back to the ledger fold", time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), 100000},
		{"first anchor plus later rows", day(7), 102000},
		{"a newer anchor replaces earlier rows", day(11), 150000},
		{"rows after the newest anchor are applied", day(13), 149500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := app.AccountBalanceAsOf("chk", tt.day)
			if !ok || got != tt.want {
				t.Fatalf("AccountBalanceAsOf = %d, %v; want %d", got, ok, tt.want)
			}
		})
	}

	series := app.AccountBalanceSeries("chk", day(9), day(13))
	want := []int64{102000, 150000, 150000, 149500, 149500}
	if len(series) != len(want) {
		t.Fatalf("series has %d points, want %d: %+v", len(series), len(want), series)
	}
	for i, p := range series {
		if p.BalanceMinor != want[i] || !p.Date.Equal(day(9+i)) {
			t.Errorf("point %d = %+v, want %d on day %d", i, p, want[i], 9+i)
		}
	}

	if got := app.AccountBalanceSeries("chk", day(13), day(9)); got != nil {
		t.Errorf("inverted range = %+v, want nil", got)
	}
	if got := app.AccountBalanceSeries("ghost", day(9), day(13)); got != nil {
		t.Errorf("unknown account series = %+v, want nil", got)
	}
	if got, ok := app.AccountBalanceAsOf("ghost", day(9)); ok || got != 0 {
		t.Errorf("unknown account balance = %d, %v; want 0, false", got, ok)
	}
	if _, ok := app.findAccount("chk"); !ok {
		t.Error("findAccount missed an existing account")
	}
	if _, ok := app.findAccount("ghost"); ok {
		t.Error("findAccount found a missing account")
	}
}

func TestCreateAccountExpectedRefusals(t *testing.T) {
	base := func(id, name string) domain.Account {
		return domain.Account{ID: id, Name: name, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.Zero("USD")}
	}
	newFixture := func(t *testing.T) (*App, []domain.Account) {
		t.Helper()
		app := newApp(t, false)
		if err := app.Store().PutSettings(storeSettingsUSD()); err != nil {
			t.Fatal(err)
		}
		if err := app.PutAccount(acctCovAsset("existing", "Household", 0, time.Time{})); err != nil {
			t.Fatal(err)
		}
		archived := acctCovAsset("gone", "Closed", 0, time.Time{})
		archived.Archived = true
		if err := app.PutAccount(archived); err != nil {
			t.Fatal(err)
		}
		live, err := app.Store().ListAccounts()
		if err != nil {
			t.Fatal(err)
		}
		return app, live
	}

	t.Run("blank id", func(t *testing.T) {
		app, live := newFixture(t)
		if _, err := app.CreateAccountExpected(base("", "New"), live, "USD"); err == nil {
			t.Fatal("an account with no id was created")
		}
	})
	t.Run("invalid account", func(t *testing.T) {
		app, live := newFixture(t)
		if _, err := app.CreateAccountExpected(base("new", ""), live, "USD"); err == nil {
			t.Fatal("an account with no name was created")
		}
	})
	t.Run("name already used by an active account, ignoring case and spaces", func(t *testing.T) {
		app, live := newFixture(t)
		if _, err := app.CreateAccountExpected(base("new", "  household "), live, "USD"); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatal("a duplicate account name was created")
		}
	})
	t.Run("name used only by an archived account is allowed", func(t *testing.T) {
		app, live := newFixture(t)
		if _, err := app.CreateAccountExpected(base("new", "Closed"), live, "USD"); err != nil {
			t.Fatalf("reusing an archived account's name: %v", err)
		}
	})
	t.Run("viewer", func(t *testing.T) {
		app, live := newFixture(t)
		asViewer(app)
		if _, err := app.CreateAccountExpected(base("new", "New"), live, "USD"); !errors.Is(err, ErrReadOnly) {
			t.Fatalf("viewer create = %v, want ErrReadOnly", err)
		}
	})
	t.Run("accounts changed since the preview", func(t *testing.T) {
		app, live := newFixture(t)
		if err := app.PutAccount(acctCovAsset("late", "Late", 0, time.Time{})); err != nil {
			t.Fatal(err)
		}
		if _, err := app.CreateAccountExpected(base("new", "New"), live, "USD"); err == nil || !strings.Contains(err.Error(), "accounts changed since preview") {
			t.Fatal("created an account against a stale account list")
		}
	})
	t.Run("opening balance without a date is anchored on the clock", func(t *testing.T) {
		clock := time.Date(2026, 10, 31, 8, 0, 0, 0, time.UTC)
		app := newTestAppAt(t, clock)
		if err := app.Store().PutSettings(storeSettingsUSD()); err != nil {
			t.Fatal(err)
		}
		live, _ := app.Store().ListAccounts()
		draft := base("funded", "Funded")
		draft.OpeningBalance = money.New(25000, "USD")
		if _, err := app.CreateAccountExpected(draft, live, "USD"); err != nil {
			t.Fatalf("CreateAccountExpected: %v", err)
		}
		history := app.BalanceHistory("funded")
		if len(history) != 1 || history[0].BalanceMinor != 25000 || !history[0].AsOf.Equal(clock) {
			t.Fatalf("balance history = %+v, want one 25000 anchor on the clock", history)
		}
	})
}

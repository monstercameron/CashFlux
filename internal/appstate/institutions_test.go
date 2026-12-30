// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/acctproject"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestProjectAccountLowPoint(t *testing.T) {
	app := newApp(t, false)
	asOf := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	acc := domain.Account{ID: "a1", Name: "Checking", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(234000, "USD"), BalanceAsOf: asOf}
	if err := app.PutAccount(acc); err != nil {
		t.Fatalf("put account: %v", err)
	}
	// Rent −$1,400 on the 3rd, scoped to this account.
	rent := domain.Recurring{ID: "r1", Label: "Rent", Amount: money.New(-140000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), AccountID: "a1"}
	if err := app.PutRecurring(rent); err != nil {
		t.Fatalf("put recurring: %v", err)
	}
	p, err := app.ProjectAccount("a1", asOf, 30)
	if err != nil {
		t.Fatal(err)
	}
	if p.Low != 94000 {
		t.Errorf("Low = %d, want 94000", p.Low)
	}
	if len(p.Drivers) == 0 || p.Drivers[0].Label != "Rent" {
		t.Errorf("expected rent driver: %+v", p.Drivers)
	}
}

func TestProjectAccountRejectsRecurringCurrencyMismatch(t *testing.T) {
	app := newApp(t, false)
	asOf := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	account := domain.Account{ID: "currency", Name: "Currency", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: money.New(10000, "USD"), BalanceAsOf: asOf}
	if err := app.PutAccount(account); err != nil {
		t.Fatal(err)
	}
	if err := app.PutRecurring(domain.Recurring{ID: "foreign", AccountID: account.ID, Label: "Foreign", Amount: money.New(-100, "EUR"), NextDue: asOf.AddDate(0, 0, 1), Cadence: domain.CadenceYearly}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ProjectAccount(account.ID, asOf, 30); !errors.Is(err, acctproject.ErrCurrencyMismatch) {
		t.Fatalf("currency mismatch was not surfaced: %v", err)
	}
}

// TestProjectAccountMatchesAccountview checks that the account projection uses the same recurring
// expansion as the account views, for an overdue bill and for an asOf with a time of day.
func TestProjectAccountMatchesAccountview(t *testing.T) {
	cases := []struct {
		name    string
		asOf    time.Time
		nextDue time.Time
	}{
		{"overdue", time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"intraday", time.Date(2026, 3, 3, 15, 30, 0, 0, time.UTC), time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newApp(t, false)
			account := domain.Account{ID: "a1", Name: "Checking", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(234000, "USD"), BalanceAsOf: tc.asOf}
			if err := app.PutAccount(account); err != nil {
				t.Fatal(err)
			}
			rent := domain.Recurring{ID: "r1", Label: "Rent", Amount: money.New(-140000, "USD"), Cadence: domain.CadenceMonthly, NextDue: tc.nextDue, AccountID: "a1"}
			if err := app.PutRecurring(rent); err != nil {
				t.Fatal(err)
			}
			got, err := app.ProjectAccount("a1", tc.asOf, 30)
			if err != nil {
				t.Fatal(err)
			}
			want, err := accountview.PrepareProjectionInputs([]domain.Recurring{rent}).Project("a1", money.New(234000, "USD"), tc.asOf, 30)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ProjectAccount = %+v, want %+v", got, want)
			}
			if len(got.Drivers) == 0 {
				t.Errorf("the %s bill produced no driver", tc.name)
			}
		})
	}
}

func TestBuildEmergencyPackNoCredentials(t *testing.T) {
	app := newApp(t, false)
	if err := app.store.PutInstitution(domain.Institution{ID: "chase", Name: "Chase", SupportPhone: "1-800-935-9935"}); err != nil {
		t.Fatalf("put institution: %v", err)
	}
	acc := domain.Account{ID: "a1", Name: "Checking", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		InstitutionID: "chase", BeneficiaryNote: "TOD to Jane"}
	if err := app.PutAccount(acc); err != nil {
		t.Fatalf("put account: %v", err)
	}
	pack := app.BuildEmergencyPack("Cam", "Take care.", nil, true, time.Now())
	if len(pack.Accounts) != 1 || pack.Accounts[0].BeneficiaryNote != "TOD to Jane" {
		t.Errorf("pack account wrong: %+v", pack.Accounts)
	}
	if len(pack.Institutions) != 1 {
		t.Errorf("pack should list the institution: %+v", pack.Institutions)
	}
}

func TestBuildEmergencyPackFormatsBalancesAndLanguage(t *testing.T) {
	app := newApp(t, false)
	asOf := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(69770, "USD"), BalanceAsOf: asOf},
		{ID: "sav", Name: "Savings", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeSavings, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(2290856, "USD"), BalanceAsOf: asOf},
		{ID: "jpy", Name: "Tokyo Cash", Currency: "JPY", Class: domain.ClassAsset, Type: domain.TypeCash, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(1500, "JPY"), BalanceAsOf: asOf},
		{ID: "kwd", Name: "Kuwait Account", Currency: "KWD", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(12345, "KWD"), BalanceAsOf: asOf},
		{ID: "loan", Name: "Car Note", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypePersonalLoan, LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-5025, "USD"), BalanceAsOf: asOf},
	}
	for _, acc := range accounts {
		if err := app.PutAccount(acc); err != nil {
			t.Fatalf("put account %s: %v", acc.ID, err)
		}
	}
	if err := app.SetSettingKV("cashflux:active-lang", "es"); err != nil {
		t.Fatalf("set active-lang: %v", err)
	}
	pack := app.BuildEmergencyPack("Cam", "", nil, true, asOf)
	if pack.Language != "es" {
		t.Errorf("pack.Language = %q, want es", pack.Language)
	}
	byName := map[string]string{}
	for _, entry := range pack.Accounts {
		byName[entry.Name] = entry.Balance
	}
	for name, want := range map[string]string{
		"Checking":       "$697.70",
		"Savings":        "$22,908.56",
		"Tokyo Cash":     "¥1,500",
		"Kuwait Account": "KWD 12.345",
		"Car Note":       "-$50.25",
	} {
		if got := byName[name]; got != want {
			t.Errorf("%s balance = %q, want %q", name, got, want)
		}
		if strings.Contains(byName[name], "69770") || strings.Contains(byName[name], "2290856") {
			t.Errorf("%s leaked raw minor units: %q", name, byName[name])
		}
	}
}

// Whoever has to step in reads the balances that the app shows today. A payment that is entered for a later
// day has not happened, a debt has a minus however it is stored, and a balance that nobody knows is no zero.
func TestTheEmergencyPackHasTheBalancesOfToday(t *testing.T) {
	app := newApp(t, false)
	opened := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	account := func(id string, class domain.AccountClass, kind domain.AccountType, sign domain.LiabilitySign, opening int64) domain.Account {
		return domain.Account{ID: id, Name: id, Currency: "USD", Class: class, Type: kind, LiabilitySign: sign, OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, OpeningBalance: money.New(opening, "USD"), BalanceAsOf: opened}
	}
	for _, a := range []domain.Account{
		account("checking", domain.ClassAsset, domain.TypeChecking, "", 100000),
		account("card", domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityPositiveOwed, 50000),
		account("odd", domain.ClassAsset, domain.TypeChecking, "", 700),
	} {
		if err := app.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	pay := func(id, accountID string, day int, amount money.Money) {
		t.Helper()
		if err := app.Store().PutTransaction(domain.Transaction{ID: id, AccountID: accountID, Desc: id, Date: time.Date(2026, 4, day, 0, 0, 0, 0, time.UTC), Amount: amount}); err != nil {
			t.Fatal(err)
		}
	}
	pay("today", "checking", 10, money.New(-2500, "USD"))
	pay("later", "checking", 11, money.New(-90000, "USD"))
	pay("too much", "odd", 2, money.New(math.MaxInt64, "USD"))

	// It is still the 10th where the person is, and already the 11th in Greenwich.
	now := time.Date(2026, 4, 10, 22, 0, 0, 0, time.FixedZone("west", -5*60*60))
	got := map[string]string{}
	for _, entry := range app.BuildEmergencyPack("Cam", "", nil, false, now).Accounts {
		got[entry.Name] = entry.Balance
	}
	if want := map[string]string{"checking": "$975.00", "card": "-$500.00", "odd": ""}; !maps.Equal(got, want) {
		t.Errorf("balances %q, want %q", got, want)
	}
}

func TestProjectAccountStatesALiabilityFromItsOwnSign(t *testing.T) {
	app := newApp(t, false)
	asOf := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Name: "Card", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityPositiveOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(50000, "USD"), BalanceAsOf: asOf}
	if err := app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if err := app.PutRecurring(domain.Recurring{ID: "sub", Label: "Charge", AccountID: "card", Amount: money.New(-60000, "USD"),
		NextDue: asOf.AddDate(0, 0, 2), Cadence: domain.CadenceYearly}); err != nil {
		t.Fatal(err)
	}
	p, err := app.ProjectAccount("card", asOf, 30)
	if err != nil {
		t.Fatal(err)
	}
	if p.Low != -110000 {
		t.Fatalf("Low = %d, want -110000 (owes 500.00, then a 600.00 charge)", p.Low)
	}
}

func TestReadersOnAnAppWithoutAStoreReturnNothing(t *testing.T) {
	var app *App
	if got := app.Institutions(); got != nil {
		t.Errorf("Institutions = %v, want nil", got)
	}
	if got := app.Members(); got != nil {
		t.Errorf("Members = %v, want nil", got)
	}
	if got := app.Tasks(); got != nil {
		t.Errorf("Tasks = %v, want nil", got)
	}
	if got := app.Earmarks(); got != nil {
		t.Errorf("Earmarks = %v, want nil", got)
	}
	if _, err := app.ProjectAccount("x", time.Now(), 30); !errors.Is(err, ErrDurabilityUnavailable) {
		t.Errorf("ProjectAccount = %v, want ErrDurabilityUnavailable", err)
	}
	pack := app.BuildEmergencyPack("Owner", "note", nil, false, time.Now())
	if pack.OwnerName != "Owner" || len(pack.Accounts) != 0 {
		t.Errorf("BuildEmergencyPack = %+v, want an empty pack for the owner", pack)
	}
}

func TestProjectAccountReturnsReadErrorInsteadOfFlatProjection(t *testing.T) {
	app := newApp(t, false)
	asOf := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	p, err := app.ProjectAccount("checking", asOf, 30)
	if err == nil {
		t.Fatalf("ProjectAccount returned %+v with no error although storage reads failed", p)
	}
}

func TestProjectAccountReturnsRecurringReadError(t *testing.T) {
	app := newApp(t, false)
	ac := domain.Account{ID: "chk", Name: "Checking", Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(100000, "USD")}
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	asOf := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := app.ProjectAccount(ac.ID, asOf, 30); err != nil {
		t.Fatalf("ProjectAccount with a readable recurring table: %v", err)
	}
	// A recurring row that is valid JSON but not a recurring record makes only that table unreadable.
	bad := []store.RecordChange{{Table: "recurring", ID: "bad", After: []byte(`[]`)}}
	if err := app.Store().ReplayChanges(bad); err != nil {
		t.Fatalf("inject unreadable recurring row: %v", err)
	}
	if _, err := app.AccountsChecked(); err != nil {
		t.Fatalf("accounts must stay readable: %v", err)
	}
	p, err := app.ProjectAccount(ac.ID, asOf, 30)
	if err == nil || !strings.Contains(err.Error(), "recurring") {
		t.Fatalf("ProjectAccount = %+v, %v; want the recurring read error", p, err)
	}
}

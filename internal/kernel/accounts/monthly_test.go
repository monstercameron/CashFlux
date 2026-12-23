// SPDX-License-Identifier: MIT

package accounts_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

const monthly = `{"theme":"dark","later":7,"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":5000,` +
	`"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings"`

func automatic(t *testing.T, preferences string) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := sweeping(t)
	f.Store.Write(t, "settingskv", "cashflux:prefs", preferences)
	return f, api
}

func preferences(t *testing.T, f *kerneltest.Fixture) string {
	t.Helper()
	raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.SettingValues, "cashflux:prefs")
		return raw, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestMonthlySweepRunsOnceAMonth(t *testing.T) {
	f, api := automatic(t, monthly+"}")
	moved, err := api.RunMonthlySweep(t.Context(), "Monthly extra")
	if err != nil || moved.Amount != usd(29_00) || moved.From != "Checking" || moved.To != "savings" {
		t.Fatalf("moved %+v, %v", moved, err)
	}
	var kept map[string]any
	if err := json.Unmarshal([]byte(preferences(t, f)), &kept); err != nil || kept["sweepLastPeriod"] != "2026-03" || kept["later"] != 7.0 || kept["theme"] != "dark" {
		t.Errorf("preferences %v, %v", kept, err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bonus", AccountID: "checking", Date: kerneltest.Now, Amount: usd(40_00), Desc: "Bonus"})
	if again, err := api.RunMonthlySweep(t.Context(), ""); err != nil || again.Changed() {
		t.Errorf("a second time this month: %+v, %v", again, err)
	}

	// Another device moved this month's money, and its preferences did not get here.
	f.Store.Write(t, "settingskv", "cashflux:prefs", monthly+"}")
	if other, err := api.RunMonthlySweep(t.Context(), ""); err != nil || !other.Amount.IsZero() || !strings.Contains(preferences(t, f), `"sweepLastPeriod":"2026-03"`) {
		t.Errorf("after another device: %+v, %v", other, err)
	}

	f.Clock.Set(kerneltest.Now.AddDate(0, 1, 0))
	if next, err := api.RunMonthlySweep(t.Context(), ""); err != nil || next.Amount != usd(40_00) {
		t.Errorf("next month: %+v, %v", next, err)
	}
}

func TestMonthlySweepWaitsForMoney(t *testing.T) {
	f, api := automatic(t, strings.Replace(monthly, "5000", "9000", 1)+"}")
	before := preferences(t, f)
	if moved, err := api.RunMonthlySweep(t.Context(), ""); err != nil || moved.Changed() || preferences(t, f) != before {
		t.Errorf("with nothing to move: %+v, %v", moved, err)
	}
}

func TestMonthlyRoundUpTakesTheWholeLastMonth(t *testing.T) {
	f, api := automatic(t, monthly+"}")
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "late", AccountID: "checking", Date: day(31), Amount: usd(-3_25), Desc: "Late"},
		domain.Transaction{ID: "april", AccountID: "checking", Date: day(32), Amount: usd(-3_25), Desc: "April"})
	started, err := api.RunMonthlyRoundUp(t.Context(), "Round-ups")
	if err != nil || !started.Amount.IsZero() || !strings.Contains(preferences(t, f), `"roundUpLastPeriod":"2026-03"`) {
		t.Fatalf("in the first month: %+v, %v", started, err)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 1, 0))
	// The coffee of 4.00 adds nothing, the transfer does not count.
	moved, err := api.RunMonthlyRoundUp(t.Context(), "Round-ups")
	if err != nil || moved.Amount != usd(75) {
		t.Fatalf("a month later: %+v, %v", moved, err)
	}
	if again, err := api.RunMonthlyRoundUp(t.Context(), ""); err != nil || again.Changed() {
		t.Errorf("twice: %+v, %v", again, err)
	}
}

func TestMonthlyTransferSaysWhyItDidNotRun(t *testing.T) {
	euro := asset("euro", "Euro", domain.TypeChecking)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(90_00, "EUR")
	broken := asset("broken", "Broken", domain.TypeChecking)
	broken.OpeningBalance = money.New(5_00, "EUR")
	noBalance := "nobody can say what is in an account whose balance is in another currency"
	for name, c := range map[string]struct{ from, to, want string }{
		"an account is gone": {"gone", "savings", accounts.ProblemAutomaticAccount},
		"an account is away": {"checking", "old", accounts.ProblemAutomaticAccount},
		"a card":             {"card", "savings", accounts.ProblemAutomaticAccount},
		"no exchange rate":   {"euro", "savings", accounts.ProblemAutomaticRate},
		"no balance":         {"broken", "savings", accounts.ProblemBalanceUnknown},
		"the same on both":   {"checking", "checking", accounts.ProblemAutomaticAccount},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := automatic(t, `{"sweepEnabled":true,"sweepBufferMinor":100,"sweepFromAccountId":"`+c.from+`","sweepToAccountId":"`+c.to+`"}`)
			f.Broken(noBalance, integrity.CheckBalance)
			kerneltest.Seed(t, f, kernel.Accounts, euro, broken)
			_, err := api.RunMonthlySweep(t.Context(), "")
			wantProblems(t, err, c.want)
		})
	}
	f, api := automatic(t, "{")
	if _, err := api.RunMonthlySweep(t.Context(), ""); err == nil {
		t.Error("unreadable preferences were hidden")
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", "")
	if moved, err := api.RunMonthlySweep(t.Context(), ""); err != nil || moved.Changed() {
		t.Errorf("without preferences: %+v, %v", moved, err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RunMonthlyRoundUp(t.Context(), ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer got %v", err)
	}
}

func TestTheAmountToKeepIsInTheHouseholdsCurrency(t *testing.T) {
	f, api := automatic(t, `{"sweepEnabled":true,"sweepBufferMinor":3000,"sweepFromAccountId":"euro","sweepToAccountId":"savings"}`)
	euro := asset("euro", "Euro", domain.TypeChecking)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(90_00, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.5})})
	}}); err != nil {
		t.Fatal(err)
	}
	// 30.00 USD is 20.00 EUR.
	if moved, err := api.RunMonthlySweep(t.Context(), ""); err != nil || moved.Amount != money.New(70_00, "EUR") {
		t.Errorf("moved %+v, %v", moved, err)
	}
}

// The step of round-ups is not in the household's currency, unlike the amount to keep.
func TestRoundUpsCountInTheCurrencyOfTheAccount(t *testing.T) {
	f, api := automatic(t, `{"roundUpEnabled":true,"roundUpFromAccountId":"euro","roundUpToAccountId":"savings","roundUpGranularityMinor":500,"roundUpLastPeriod":"2026-02"}`)
	euro := asset("euro", "Euro", domain.TypeChecking)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(90_00, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "lunch", AccountID: "euro", Date: kerneltest.Now.AddDate(0, -1, 0), Amount: money.New(-3_25, "EUR"), Desc: "Lunch"})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.5})})
	}}); err != nil {
		t.Fatal(err)
	}
	if moved, err := api.RunMonthlyRoundUp(t.Context(), ""); err != nil || moved.Amount != money.New(1_75, "EUR") {
		t.Errorf("up to the next 5.00 EUR: %+v, %v", moved, err)
	}
}

func TestRemovingAnAccountStopsItsMonthlyTransfers(t *testing.T) {
	f, api := automatic(t, strings.ReplaceAll(monthly, `"sweepToAccountId":"savings"`, `"sweepToAccountId":"spare"`)+"}")
	if _, err := api.Remove(t.Context(), "spare"); err != nil {
		t.Fatal(err)
	}
	if left := preferences(t, f); !strings.Contains(left, `"sweepEnabled":false`) || !strings.Contains(left, `"roundUpEnabled":true`) {
		t.Errorf("preferences %s", left)
	}
}

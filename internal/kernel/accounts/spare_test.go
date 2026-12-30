// SPDX-License-Identifier: MIT

package accounts_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// bill is something that checking pays every month, or gets when the amount is above zero.
func bill(id string, minor int64, due int) domain.Recurring {
	return domain.Recurring{ID: id, Label: id, Amount: usd(minor), Cadence: domain.CadenceMonthly, NextDue: day(due), AccountID: "checking"}
}

// Of 2,000.00 with 500.00 to keep, the app offered 1,500.00 for savings while the rent of 900.00 was still due. The
// rent then took what was to be kept, and the account ran short.
func TestSpareMoneyWaitsForWhatIsStillToCome(t *testing.T) {
	for name, c := range map[string]struct {
		seed         func(t *testing.T, f *kerneltest.Fixture)
		coming, want int64
	}{
		"nothing": {func(*testing.T, *kerneltest.Fixture) {}, 0, 1500_00},
		"a bill this month, and the next two": {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Recurring, bill("rent", -300_00, 27))
		}, 900_00, 600_00},
		"a bill that is late": {func(t *testing.T, f *kerneltest.Fixture) {
			late := bill("roof", -300_00, 12)
			late.Cadence = domain.CadenceYearly
			kerneltest.Seed(t, f, kernel.Recurring, late)
		}, 300_00, 1200_00},
		"a bill that the pay before it covers, though not this month": {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Recurring, bill("rent", -300_00, 27), bill("pay", 400_00, 25))
		}, 300_00, 1200_00},
		"the payment of a card": {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "shoes", AccountID: "card", Date: day(2), Amount: usd(800_00), Desc: "Shoes"})
			pays := bill("card payment", -200_00, 28)
			pays.PaysAccountID, pays.Cadence = "card", domain.CadenceYearly
			kerneltest.Seed(t, f, kernel.Recurring, pays)
		}, 200_00, 1300_00},
		"a transfer that is entered for later": {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "to", AccountID: "checking", TransferAccountID: "spare", Date: day(29), Amount: usd(-250_00), Desc: "Holiday"},
				domain.Transaction{ID: "came", AccountID: "spare", TransferAccountID: "checking", Date: day(29), Amount: usd(250_00), Desc: "Holiday"})
		}, 250_00, 1250_00},
		"more than there is": {func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Recurring, bill("rent", -600_00, 27))
		}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "salary", AccountID: "checking", Date: day(5), Amount: usd(1914_00), Desc: "Salary"})
			kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 500_00, Enabled: true})
			c.seed(t, f)
			f.Store.Write(t, "settingskv", "cashflux:prefs", `{"sweepEnabled":true,"sweepBufferMinor":50000,"sweepFromAccountId":"checking","sweepToAccountId":"savings"}`)
			got := sweeps(t, api).Suggestions
			moved, err := api.RunMonthlySweep(t.Context(), "Extra")
			if err != nil || moved.Amount.Amount != c.want {
				t.Errorf("the monthly transfer moved %v, %v, want %d", moved.Amount, err, c.want)
			}
			if c.want == 0 {
				if len(got) != 0 {
					t.Errorf("suggested %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Amount != usd(c.want) || got[0].Coming != usd(c.coming) || got[0].Balance != usd(2000_00) {
				t.Fatalf("suggested %+v, want %d and %d for what comes", got, c.want, c.coming)
			}
			for _, d := range details(t, api, "checking", 30).Ahead {
				if d.Amount.Amount < 500_00 {
					t.Fatalf("after the transfer it holds %v on %s, less than what is to be kept", d.Amount, d.Day.Format("Jan 2"))
				}
			}
		})
	}
}

// A bill in a currency without an exchange rate was left out, as if nothing were due.
func TestNothingIsSpareWhileABillHasNoRate(t *testing.T) {
	f, api := sweeping(t)
	due := bill("school", 0, 10)
	due.Amount, due.NextDue = money.New(-5_000, "JPY"), day(28).AddDate(0, 0, 40)
	kerneltest.Seed(t, f, kernel.Recurring, due)
	got := sweeps(t, api)
	if p := got.Rules[0].Problem; len(got.Suggestions) != 0 || p == nil || p.Code != accounts.ProblemComingRate || !slices.Equal(p.Args, []any{"Checking", "JPY"}) {
		t.Errorf("suggested %+v, and the rule says %+v", got.Suggestions, p)
	}
	raw, _ := json.Marshal(map[string]any{"sweepEnabled": true, "sweepFromAccountId": "checking", "sweepToAccountId": "savings"})
	f.Store.Write(t, "settingskv", "cashflux:prefs", string(raw))
	_, err := api.RunMonthlySweep(t.Context(), "")
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != accounts.ProblemComingRate {
		t.Errorf("the monthly transfer: %v", err)
	}
}

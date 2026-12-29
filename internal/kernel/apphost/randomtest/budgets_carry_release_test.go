// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	appSettings "github.com/monstercameron/CashFlux/internal/settings"
)

// TestRandomCarryReleaseLaw begins with both old records (no EffectiveFrom or RolloverStart) and new
// records, across mixed periods, currencies, carrying/non-carrying budgets, overspent balances, and
// methods (Envelopes / Plan everything), and checks after deleting a budget, leaving Envelopes, and
// switching carrying over off that:
//   - "money to plan + what all budgets allow" (or its period-invariant equivalent
//     Unassigned + Planned + sum(CarriedIn) + sum(Raised)) of the running month never changes;
//   - ended months never change (for monthly/weekly changes);
//   - Undo restores the exact store bytes.
//
// CASHFLUX_BUDGETS_SEED and CASHFLUX_BUDGETS_SEEDS select the seeds (200 by default when run with -seeds or 40 in CI).
func TestRandomCarryReleaseLaw(t *testing.T) {
	first, count := stepSeeds(1, 40)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(uint64(seed), 91))
			oldRecords := seed%2 == 0
			envelope := seed%3 == 0
			jpyFood := seed%5 == 0
			dayOfMonth := 1 + r.IntN(28)
			if seed%7 == 0 {
				dayOfMonth = 31
			}
			now := time.Date(2026, time.December, dayOfMonth, 12, 0, 0, 0, time.UTC)

			f := kerneltest.New(t)
			f.Clock.Set(now)
			api := budgets.New(f.Kernel)
			st := appSettings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"JPY": 1.0 / 150.0})}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, st)
			}}); err != nil {
				t.Fatal(err)
			}
			rates := st.RatesIn("USD")

			kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
				domain.Category{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(50_000_00)},
				domain.Account{ID: "jpy", Name: "Yen", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: money.New(1_000_000, "JPY")},
			)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "sep", AccountID: "chk", CategoryID: "food", Date: in2026(time.September, 5), Amount: usd(-1_00)},
			)
			if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(4000_00)}); err != nil {
				t.Fatal(err)
			}
			if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			startMethod := budgets.ZeroBased
			if envelope {
				startMethod = budgets.Envelope
			}
			if _, err := api.SetMethod(t.Context(), startMethod); err != nil {
				t.Fatal(err)
			}

			ids := []string{"food", "fun", "trip"}
			for _, id := range ids {
				lim := usd(300_00 + int64(r.IntN(4)*100_00))
				spent := usd(-int64(r.IntN(6) * 100_00)) // includes overspent budgets
				acct := "chk"
				if id == "food" && jpyFood {
					lim = money.New(45_000, "JPY")
					spent = money.New(-int64(r.IntN(5)*15_000), "JPY")
					acct = "jpy"
				}
				period := domain.PeriodMonthly
				if r.IntN(5) == 0 {
					period = domain.PeriodWeekly
				}
				b := domain.Budget{
					ID: id, Name: id, CategoryID: id, Period: period, Limit: lim,
					OwnerID: budgets.Shared, Scope: domain.ScopeShared,
					Rollover: !envelope && r.IntN(2) == 0,
				}
				if !oldRecords {
					b.EffectiveFrom = in2026(time.November, 1)
					if b.Rollover || envelope {
						b.RolloverStart = b.EffectiveFrom
					}
					if b.Rollover && r.IntN(3) == 0 {
						b.RolloverCapPeriods = 1 + r.IntN(2)
					}
				}
				kerneltest.Seed(t, f, kernel.Budgets, b)
				if !spent.IsZero() {
					kerneltest.Seed(t, f, kernel.Transactions,
						domain.Transaction{ID: "nov-" + id, AccountID: acct, CategoryID: id, Date: in2026(time.November, 1+r.IntN(27)), Amount: spent},
					)
				}
			}

			decView := budgets.View{From: in2026(time.December, 1), To: in2026(time.December, 31)}
			// Pencil check: ALL = Unassigned + Planned + sum(CarriedIn) + sum(Raised)
			// (for monthly budgets this equals Unassigned + sum(Limit)).
			pencil := func(p budgets.Page) money.Money {
				if p.Unassigned == nil {
					t.Fatalf("Unassigned is nil")
				}
				sum, err := p.Unassigned.Add(p.Planned.Amount)
				if err != nil {
					t.Fatal(err)
				}
				for _, l := range p.Budgets {
					c, err := rates.Convert(l.CarriedIn, p.Base)
					if err != nil {
						t.Fatal(err)
					}
					rz, err := rates.Convert(l.Raised, p.Base)
					if err != nil {
						t.Fatal(err)
					}
					if sum, err = sum.Add(c); err != nil {
						t.Fatal(err)
					}
					if sum, err = sum.Add(rz); err != nil {
						t.Fatal(err)
					}
				}
				return sum
			}
			novClosing := func() budgets.Closing {
				cl, err := api.Closing(t.Context(), in2026(time.November, 1), "")
				if err != nil {
					t.Fatal(err)
				}
				return cl
			}
			decPage := func() budgets.Page {
				p, err := api.Page(t.Context(), decView)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}

			target := ids[r.IntN(len(ids))]
			checkStep := func(label string, do func() (kernel.Receipt, error)) {
				beforeP := decPage()
				beforeAll := pencil(beforeP)
				beforeNov := novClosing()
				beforeDump := f.Store.Dump()

				rec, err := do()
				if err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				afterP := decPage()
				afterAll := pencil(afterP)
				afterNov := novClosing()

				if afterAll != beforeAll {
					t.Errorf("%s: ALL changed from %v (unassigned=%v carriedIn=%v) to %v (unassigned=%v carriedIn=%v)",
						label, beforeAll, *beforeP.Unassigned, beforeP.CarriedIn.Amount, afterAll, *afterP.Unassigned, afterP.CarriedIn.Amount)
				}
				if !reflect.DeepEqual(beforeNov, afterNov) {
					t.Errorf("%s: November Closing changed:\nbefore %+v\nafter  %+v", label, beforeNov, afterNov)
				}
				if _, err := f.Undo(t.Context(), rec); err != nil {
					t.Fatalf("%s Undo: %v", label, err)
				}
				if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
					t.Errorf("%s: Undo did not restore exact bytes", label)
				}
			}

			// Step 1: delete a random budget
			checkStep("remove "+target, func() (kernel.Receipt, error) {
				fm, err := api.Form(t.Context(), target, now)
				if err != nil {
					return kernel.Receipt{}, err
				}
				return api.Remove(t.Context(), target, fm.Stamp)
			})
			// Step 2: switch carry off (when not in Envelopes) or leave Envelopes
			if envelope {
				checkStep("leave envelopes", func() (kernel.Receipt, error) {
					return api.SetMethod(t.Context(), budgets.ZeroBased)
				})
				// Also test delete then leave envelopes (without undoing the delete first)
				beforeAll := pencil(decPage())
				beforeNov := novClosing()
				fm, err := api.Form(t.Context(), target, now)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := api.Remove(t.Context(), target, fm.Stamp); err != nil {
					t.Fatal(err)
				}
				if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
					t.Fatal(err)
				}
				if afterAll := pencil(decPage()); afterAll != beforeAll {
					t.Errorf("remove %s then leave envelopes: ALL changed from %v to %v", target, beforeAll, afterAll)
				}
				if afterNov := novClosing(); !reflect.DeepEqual(beforeNov, afterNov) {
					t.Errorf("remove %s then leave envelopes: November Closing changed", target)
				}
			} else {
				checkStep("carry off "+target, func() (kernel.Receipt, error) {
					fm, err := api.Form(t.Context(), target, now)
					if err != nil {
						return kernel.Receipt{}, err
					}
					fm.Draft.CarryOver = false
					return api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
				})
			}
		})
	}
}

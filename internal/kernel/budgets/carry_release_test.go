// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func carryMonthView(y int, m time.Month, member string) budgets.View {
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	return budgets.View{From: first, To: first.AddDate(0, 1, -1), MemberID: member}
}

func allJobsBase(t *testing.T, p budgets.Page, rates currency.Rates) money.Money {
	t.Helper()
	if p.Unassigned == nil {
		t.Fatalf("Unassigned is nil for %s", p.From.Format(time.DateOnly))
	}
	total, err := p.Unassigned.Add(p.Planned.Amount)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Budgets {
		carried, err := rates.Convert(l.CarriedIn, p.Base)
		if err != nil {
			t.Fatalf("convert %s carried %v: %v", l.ID, l.CarriedIn, err)
		}
		raised, err := rates.Convert(l.Raised, p.Base)
		if err != nil {
			t.Fatalf("convert %s raised %v: %v", l.ID, l.Raised, err)
		}
		if total, err = total.Add(carried); err != nil {
			t.Fatal(err)
		}
		if total, err = total.Add(raised); err != nil {
			t.Fatal(err)
		}
	}
	return total
}

func seedCarryHouse(t *testing.T, now time.Time, method budgets.Method, pool bool, carry bool, funNovSpent int64, foodCur string, period budgets.Period) (*kerneltest.Fixture, budgets.API, currency.Rates) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := budgets.New(f.Kernel)
	quotes := currency.Quotes(map[string]float64{"JPY": 1.0 / 150.0})
	st := settings.Settings{BaseCurrency: "USD", FXRates: quotes}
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
	foodLimit := usd(300_00)
	foodSpent := usd(-100_00)
	foodAcct := "chk"
	if foodCur == "JPY" {
		foodLimit = money.New(45_000, "JPY") // $300.00
		foodSpent = money.New(-15_000, "JPY")
		foodAcct = "jpy"
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "oct", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-1_00)},
		domain.Transaction{ID: "nov-food", AccountID: foodAcct, CategoryID: "food", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Amount: foodSpent},
		domain.Transaction{ID: "nov-fun", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-funNovSpent)},
		domain.Transaction{ID: "nov-trip", AccountID: "chk", CategoryID: "trip", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-100_00)},
	)
	if _, err := api.SetMethod(t.Context(), method); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(2000_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetPoolLeftover(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if period == budgets.Quarterly {
		start = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	}
	add := func(id string, amt money.Money) {
		if _, err := api.Add(t.Context(), budgets.Draft{ID: id, CategoryIDs: []string{id}, OwnerID: budgets.Shared, Period: period, Amount: amt, Day: start, CarryOver: carry}); err != nil {
			t.Fatal(err)
		}
	}
	add("food", foodLimit)
	add("fun", usd(300_00))
	add("trip", usd(300_00))
	return f, api, rates
}

func TestCarryReleaseLaw(t *testing.T) {
	dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec01 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	dec31 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	jan10 := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		now      time.Time
		viewM    time.Month
		viewY    int
		pastM    time.Month
		pastY    int
		method   budgets.Method
		pool     bool
		carry    bool
		funSpent int64
		foodCur  string
		period   budgets.Period
		act      func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt
		wantPool money.Money // expected CarriedIn in view month after act
	}{
		{
			name: "delete carrying monthly", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(200_00),
		},
		{
			name: "delete non-carrying monthly", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: false, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(600_00),
		},
		{
			name: "leave envelopes to zero-based", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.Envelope, pool: true, carry: false, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, _ time.Time) kernel.Receipt {
				rec, err := api.SetMethod(t.Context(), budgets.ZeroBased)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(600_00),
		},
		{
			name: "switch carry off", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				fm.Draft.CarryOver = false
				rec, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(200_00),
		},
		{
			name: "delete overspent carrying budget", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 350_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(-50_00),
		},
		{
			name: "delete carrying on first day of month", now: dec01, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(200_00),
		},
		{
			name: "delete carrying on last day of month", now: dec31, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(200_00),
		},
		{
			name: "delete then leave envelopes", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.Envelope, pool: true, carry: false, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
					t.Fatal(err)
				}
				rec, err := api.SetMethod(t.Context(), budgets.ZeroBased)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(600_00),
		},
		{
			name: "leave envelopes with food in JPY beside USD", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.Envelope, pool: true, carry: false, funSpent: 100_00, foodCur: "JPY", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, _ time.Time) kernel.Receipt {
				rec, err := api.SetMethod(t.Context(), budgets.ZeroBased)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(600_00),
		},
		{
			name: "delete carrying weekly", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Weekly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(1400_00),
		},
		{
			name: "delete carrying quarterly in january", now: jan10, viewY: 2027, viewM: 1, pastY: 2026, pastM: 12,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Quarterly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(200_00),
		},
		{
			name: "switch carry off weekly", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: true, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Weekly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				fm.Draft.CarryOver = false
				rec, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(1400_00),
		},
		{
			name: "delete carrying without pool keeps pool zero", now: dec10, viewY: 2026, viewM: 12, pastY: 2026, pastM: 11,
			method: budgets.ZeroBased, pool: false, carry: true, funSpent: 100_00, foodCur: "USD", period: budgets.Monthly,
			act: func(t *testing.T, api budgets.API, now time.Time) kernel.Receipt {
				fm, err := api.Form(t.Context(), "fun", now)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := api.Remove(t.Context(), "fun", fm.Stamp)
				if err != nil {
					t.Fatal(err)
				}
				return rec
			},
			wantPool: usd(0),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, api, rates := seedCarryHouse(t, tc.now, tc.method, tc.pool, tc.carry, tc.funSpent, tc.foodCur, tc.period)
			curV := carryMonthView(tc.viewY, tc.viewM, "")
			pastV := carryMonthView(tc.pastY, tc.pastM, "")
			beforeCur := page(t, api, curV)
			beforeAll := allJobsBase(t, beforeCur, rates)
			beforePast, err := api.Closing(t.Context(), pastV.From, "")
			if err != nil {
				t.Fatal(err)
			}
			beforeDump := f.Store.Dump()

			rec := tc.act(t, api, tc.now)

			afterCur := page(t, api, curV)
			afterAll := allJobsBase(t, afterCur, rates)
			afterPast, err := api.Closing(t.Context(), pastV.From, "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.pool && afterAll != beforeAll {
				t.Errorf("ALL changed: before %v (to plan %v, carried %v), after %v (to plan %v, carried %v)",
					beforeAll, *beforeCur.Unassigned, beforeCur.CarriedIn.Amount, afterAll, *afterCur.Unassigned, afterCur.CarriedIn.Amount)
			}
			if afterCur.CarriedIn.Amount != tc.wantPool {
				t.Errorf("CarriedIn = %v, want %v", afterCur.CarriedIn.Amount, tc.wantPool)
			}
			if memberCur := page(t, api, carryMonthView(tc.viewY, tc.viewM, "ana")); memberCur.CarriedIn.Amount != usd(0) || memberCur.Unassigned != nil {
				t.Errorf("member view CarriedIn=%v Unassigned=%v, want 0 and nil", memberCur.CarriedIn.Amount, memberCur.Unassigned)
			}
			if !reflect.DeepEqual(beforePast, afterPast) {
				t.Errorf("past Closing changed:\nbefore %+v\nafter  %+v", beforePast, afterPast)
			}
			if tc.name != "delete then leave envelopes" {
				if _, err := f.Undo(t.Context(), rec); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(beforeDump, f.Store.Dump()) {
					t.Errorf("Undo did not restore exact bytes")
				}
			}
		})
	}
}

// TestCarryReleaseSavedFieldsChecksHandFigures verifies the hand-worked R1, R2, and R5 figures from
// budgets-4/carry.md on the day of change, later in the same month, and from January looking back.
func TestCarryReleaseSavedFieldsChecksHandFigures(t *testing.T) {
	dec14 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	jan10 := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	t.Run("R1 weekly deleted Dec 2 stays 1100", func(t *testing.T) {
		dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, dec2, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
		fm, err := api.Form(t.Context(), "fun", dec2)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
			t.Fatal(err)
		}
		for _, when := range []time.Time{dec2, dec14, jan10} {
			f.Clock.Set(when)
			if got := page(t, api, carryMonthView(2026, 12, "")).CarriedIn.Amount; got != usd(1100_00) {
				t.Errorf("on %s: Dec CarriedIn = %v, want $1,100.00", when.Format(time.DateOnly), got)
			}
		}
	})

	t.Run("R1 weekly deleted Dec 10 stays 1400", func(t *testing.T) {
		dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
		fm, err := api.Form(t.Context(), "fun", dec10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
			t.Fatal(err)
		}
		for _, when := range []time.Time{dec10, dec14, jan10} {
			f.Clock.Set(when)
			if got := page(t, api, carryMonthView(2026, 12, "")).CarriedIn.Amount; got != usd(1400_00) {
				t.Errorf("on %s: Dec CarriedIn = %v, want $1,400.00", when.Format(time.DateOnly), got)
			}
		}
	})

	t.Run("R2 weekly stopped Dec 2 stays 1100", func(t *testing.T) {
		dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, dec2, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
		fm, err := api.Form(t.Context(), "fun", dec2)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.CarryOver = false
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		for _, when := range []time.Time{dec2, dec14, jan10} {
			f.Clock.Set(when)
			if got := page(t, api, carryMonthView(2026, 12, "")).CarriedIn.Amount; got != usd(1100_00) {
				t.Errorf("on %s: Dec CarriedIn = %v, want $1,100.00", when.Format(time.DateOnly), got)
			}
		}
	})

	t.Run("R2 weekly stopped Dec 10 never double counts", func(t *testing.T) {
		dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
		f, api, _ := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
		fm, err := api.Form(t.Context(), "fun", dec10)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.CarryOver = false
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		for _, when := range []time.Time{dec10, dec14, jan10} {
			f.Clock.Set(when)
			p := page(t, api, carryMonthView(2026, 12, ""))
			var funCarry money.Money
			for _, l := range p.Budgets {
				if l.ID == "fun" {
					funCarry = l.CarriedIn
				}
			}
			combined, err := p.CarriedIn.Amount.Add(funCarry)
			if err != nil {
				t.Fatal(err)
			}
			if combined != usd(1400_00) {
				t.Errorf("on %s: pool(%v) + fun.CarriedIn(%v) = %v, want $1,400.00", when.Format(time.DateOnly), p.CarriedIn.Amount, funCarry, combined)
			}
			wantReleased := usd(1400_00)
			if when.Equal(jan10) {
				wantReleased = usd(300_00) // Jan 10 anchors on Nov 29 week which still shows $1,100 carry
			}
			if p.CarriedIn.Amount != wantReleased {
				t.Errorf("on %s: Dec CarriedIn = %v, want %v", when.Format(time.DateOnly), p.CarriedIn.Amount, wantReleased)
			}
		}
	})

	t.Run("R5 quarterly deleted and stopped keep Oct and Nov unchanged", func(t *testing.T) {
		seedQ := func(t *testing.T) (*kerneltest.Fixture, budgets.API, currency.Rates) {
			t.Helper()
			dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			f := kerneltest.New(t)
			f.Clock.Set(dec10)
			api := budgets.New(f.Kernel)
			st := settings.Settings{BaseCurrency: "USD"}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, st)
			}}); err != nil {
				t.Fatal(err)
			}
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(50_000_00)},
			)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "q3", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-700_00)},
				domain.Transaction{ID: "oct-fun", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-500_00)},
				domain.Transaction{ID: "nov-fun", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-500_00)},
				domain.Transaction{ID: "oct-food", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-300_00)},
				domain.Transaction{ID: "nov-food", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-300_00)},
			)
			if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
				t.Fatal(err)
			}
			if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(2000_00)}); err != nil {
				t.Fatal(err)
			}
			if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			if _, err := api.Add(t.Context(), budgets.Draft{ID: "fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared, Period: budgets.Quarterly, Amount: usd(900_00), Day: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), CarryOver: true}); err != nil {
				t.Fatal(err)
			}
			if _, err := api.Add(t.Context(), budgets.Draft{ID: "food", CategoryIDs: []string{"food"}, OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(300_00), Day: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), CarryOver: true}); err != nil {
				t.Fatal(err)
			}
			return f, api, st.RatesIn("USD")
		}
		dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

		t.Run("deleted", func(t *testing.T) {
			f, api, _ := seedQ(t)
			octBefore := page(t, api, carryMonthView(2026, 10, ""))
			novBefore := page(t, api, carryMonthView(2026, 11, ""))
			fm, err := api.Form(t.Context(), "fun", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
				t.Fatal(err)
			}
			for _, when := range []time.Time{dec10, dec14, jan10} {
				f.Clock.Set(when)
				dec := page(t, api, carryMonthView(2026, 12, ""))
				if dec.Unassigned == nil || *dec.Unassigned != usd(1500_00) {
					t.Errorf("on %s: Dec toplan = %v, want $1,500.00", when.Format(time.DateOnly), dec.Unassigned)
				}
				if got := page(t, api, carryMonthView(2026, 10, "")).CarriedIn.Amount; got != octBefore.CarriedIn.Amount {
					t.Errorf("on %s: Oct CarriedIn = %v, want %v", when.Format(time.DateOnly), got, octBefore.CarriedIn.Amount)
				}
				if got := page(t, api, carryMonthView(2026, 11, "")).CarriedIn.Amount; got != novBefore.CarriedIn.Amount {
					t.Errorf("on %s: Nov CarriedIn = %v, want %v", when.Format(time.DateOnly), got, novBefore.CarriedIn.Amount)
				}
			}
		})

		t.Run("stopped", func(t *testing.T) {
			f, api, rates := seedQ(t)
			octBefore := page(t, api, carryMonthView(2026, 10, ""))
			novBefore := page(t, api, carryMonthView(2026, 11, ""))
			decBefore := page(t, api, carryMonthView(2026, 12, ""))
			wantAll := allJobsBase(t, decBefore, rates)
			fm, err := api.Form(t.Context(), "fun", dec10)
			if err != nil {
				t.Fatal(err)
			}
			fm.Draft.CarryOver = false
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatal(err)
			}
			for _, when := range []time.Time{dec10, dec14, jan10} {
				f.Clock.Set(when)
				dec := page(t, api, carryMonthView(2026, 12, ""))
				if gotAll := allJobsBase(t, dec, rates); gotAll != wantAll {
					t.Errorf("on %s: Dec ALL = %v, want %v", when.Format(time.DateOnly), gotAll, wantAll)
				}
				if dec.CarriedIn.Amount != usd(200_00) {
					t.Errorf("on %s: Dec CarriedIn = %v, want $200.00", when.Format(time.DateOnly), dec.CarriedIn.Amount)
				}
				oct := page(t, api, carryMonthView(2026, 10, ""))
				nov := page(t, api, carryMonthView(2026, 11, ""))
				if oct.CarriedIn.Amount != octBefore.CarriedIn.Amount || allJobsBase(t, oct, rates) != allJobsBase(t, octBefore, rates) {
					t.Errorf("on %s: Oct changed: CarriedIn %v->%v", when.Format(time.DateOnly), octBefore.CarriedIn.Amount, oct.CarriedIn.Amount)
				}
				if nov.CarriedIn.Amount != novBefore.CarriedIn.Amount || allJobsBase(t, nov, rates) != allJobsBase(t, novBefore, rates) {
					t.Errorf("on %s: Nov changed: CarriedIn %v->%v", when.Format(time.DateOnly), novBefore.CarriedIn.Amount, nov.CarriedIn.Amount)
				}
			}
			// Stopping then deleting in the same month must equal deleting directly ($1,500 to plan).
			f.Clock.Set(time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
			fm, err = api.Form(t.Context(), "fun", time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
				t.Fatal(err)
			}
			if dec := page(t, api, carryMonthView(2026, 12, "")); dec.Unassigned == nil || *dec.Unassigned != usd(1500_00) {
				t.Errorf("after stop+remove: Dec toplan = %v, want $1,500.00", dec.Unassigned)
			}
		})
	})
}

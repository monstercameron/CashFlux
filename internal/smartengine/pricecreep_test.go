// SPDX-License-Identifier: MIT

package smartengine

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func gymRecurring() domain.Recurring {
	return domain.Recurring{
		ID: "rec-gym", Label: "Gym", Amount: usd(-30_00),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
	}
}

func charge(id string, when time.Time, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Date: when, Amount: usd(minor), Desc: "Gym"}
}

func TestDetectCreepFlagsTwoCycles(t *testing.T) {
	in := baseInput() // Now = 2026-06-15
	in.Recurring = []domain.Recurring{gymRecurring()}
	in.Transactions = []domain.Transaction{
		charge("t1", time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), -35_00), // cycle [5-01,6-01)
		charge("t2", time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), -35_00), // cycle [4-01,5-01)
		charge("t3", time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), -30_00), // at expected
	}
	got := DetectCreep(in)
	if len(got) != 1 {
		t.Fatalf("want 1 creep, got %d: %+v", len(got), got)
	}
	if got[0].NewMinor != 35_00 {
		t.Fatalf("newest = %d, want 3500", got[0].NewMinor)
	}
	if got[0].Cycles < priceCreepCycles {
		t.Fatalf("cycles = %d, want >= %d", got[0].Cycles, priceCreepCycles)
	}
}

func TestDetectCreepIgnoresWithinTolerance(t *testing.T) {
	in := baseInput()
	in.Recurring = []domain.Recurring{gymRecurring()}
	in.Transactions = []domain.Transaction{
		charge("t1", time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), -30_10), // <1% over
		charge("t2", time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), -30_10),
	}
	if got := DetectCreep(in); len(got) != 0 {
		t.Fatalf("within tolerance — want 0, got %d", len(got))
	}
}

func TestDetectCreepNeedsConsecutive(t *testing.T) {
	in := baseInput()
	in.Recurring = []domain.Recurring{gymRecurring()}
	in.Transactions = []domain.Transaction{
		charge("t1", time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), -35_00), // over
		charge("t2", time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), -30_00), // back to expected
	}
	if got := DetectCreep(in); len(got) != 0 {
		t.Fatalf("only one cycle over — want 0, got %d", len(got))
	}
}

// Netflix costs what it always did. The cinema of the same category used to become its new price.
func TestDetectCreepLeavesOtherPayeesAlone(t *testing.T) {
	in := baseInput()
	item := gymRecurring()
	item.Label, item.CategoryID = "Netflix", "fun"
	in.Recurring = []domain.Recurring{item}
	at := func(id, payee string, month time.Month, minor int64) domain.Transaction {
		c := charge(id, time.Date(2026, month, 15, 0, 0, 0, 0, time.UTC), minor)
		c.Payee, c.CategoryID = payee, "fun"
		return c
	}
	cinema := []domain.Transaction{at("a", "Cinema", 4, -40_00), at("b", "Cinema", 5, -40_00)}
	provider := []domain.Transaction{at("c", "Provider", 3, -30_00), at("d", "Provider", 4, -36_00), at("e", "Provider", 5, -36_00)}
	linked := []domain.Transaction{at("f", "Somebody", 4, -36_00), at("g", "Somebody", 5, -36_00)}
	elsewhere := append([]domain.Transaction(nil), linked...)
	for i := range linked {
		linked[i].BillAccountID = bills.RecurringBill(item.ID)
		elsewhere[i].Payee, elsewhere[i].BillAccountID = "Netflix", bills.RecurringBill("another")
	}
	for name, c := range map[string]struct {
		rows []domain.Transaction
		want int64
	}{
		"another payee in the category":   {cinema, 0},
		"a payee that charged it before":  {provider, 36_00},
		"both":                            {append(cinema, provider...), 36_00},
		"payments linked to the item":     {linked, 36_00},
		"payments linked to another item": {elsewhere, 0},
	} {
		in.Transactions = c.rows
		got := DetectCreep(in)
		if (len(got) == 1) != (c.want > 0) || len(got) == 1 && got[0].NewMinor != c.want {
			t.Errorf("%s: %+v, want %d", name, got, c.want)
		}
	}
}

func TestBL16InsightKeyEncodesLevel(t *testing.T) {
	in := baseInput()
	in.Recurring = []domain.Recurring{gymRecurring()}
	in.Transactions = []domain.Transaction{
		charge("t1", time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), -35_00),
		charge("t2", time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), -35_00),
	}
	ins := bl16PriceCreep(in)
	if len(ins) != 1 {
		t.Fatalf("want 1 insight, got %d", len(ins))
	}
	if !strings.HasSuffix(ins[0].Key, ":3500") {
		t.Fatalf("key should encode price level 3500, got %q", ins[0].Key)
	}
	if !ins[0].HasAmount || ins[0].Amount.Amount != 5_00 {
		t.Fatalf("delta amount = %v, want 500", ins[0].Amount)
	}
}

// #743: a gym that charged $30 twice and then $33 twice (10% more), with $99 entered for next
// month, must not read "200% more than before".
func TestPriceChangesLeaveOutFutureEntries(t *testing.T) {
	in := baseInput() // Now = 2026-06-15
	in.Transactions = []domain.Transaction{
		charge("g1", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), -30_00),
		charge("g2", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), -30_00),
		charge("g3", time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), -33_00),
		charge("g4", time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), -33_00),
		charge("g5", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), -99_00), // entered for next month
	}
	if got := su6CostCreep(in); len(got) != 1 || got[0].Title != "Gym costs 10% more than before" || got[0].Amount.Amount != 3_00 {
		t.Errorf("su6CostCreep = %+v, want 10%% (+$3.00)", got)
	}
	if got := bl7BillIncrease(in); len(got) != 1 || got[0].Title != "Gym went up 10%" || got[0].Amount.Amount != 3_00 {
		t.Errorf("bl7BillIncrease = %+v, want 10%% (+$3.00)", got)
	}
	// If only a future entry is higher, increasedNames must not claim the price rose.
	flat := baseInput()
	flat.Transactions = []domain.Transaction{
		charge("f1", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), -30_00),
		charge("f2", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), -30_00),
		charge("f3", time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), -30_00),
		charge("f4", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), -99_00),
	}
	if inc := increasedNames(flat); inc["gym"] {
		t.Errorf("increasedNames flagged future-only price rise: %+v", inc)
	}
}

// #743: a category payee only counts as the bill's provider when it actually charged the old price
// before today and was not paying another recurring item.
func TestOldPricePayeesIgnoresFutureAndOtherItemLinks(t *testing.T) {
	in := baseInput() // Now = 2026-06-15
	item := gymRecurring()
	item.Label, item.CategoryID = "Netflix", "fun"
	in.Recurring = []domain.Recurring{item}
	at := func(id, payee string, month time.Month, minor int64) domain.Transaction {
		c := charge(id, time.Date(2026, month, 15, 0, 0, 0, 0, time.UTC), minor)
		c.Payee, c.CategoryID = payee, "fun"
		return c
	}
	futureOld := []domain.Transaction{
		at("a", "Cinema", 4, -40_00),
		at("b", "Cinema", 5, -40_00),
		at("c", "Cinema", 7, -30_00), // future-dated entry at the old price
	}
	otherLinked := []domain.Transaction{
		at("d", "Cinema", 3, -30_00),
		at("e", "Cinema", 4, -40_00),
		at("f", "Cinema", 5, -40_00),
	}
	otherLinked[0].BillAccountID = bills.RecurringBill("another")
	for name, rows := range map[string][]domain.Transaction{
		"future entry at old price":        futureOld,
		"old price linked to another item": otherLinked,
	} {
		in.Transactions = rows
		if got := DetectCreep(in); len(got) != 0 {
			t.Errorf("%s: got creep %+v, want none", name, got)
		}
	}
}

func TestCreepInOwnCurrencyKeepsBillsOwnCurrency(t *testing.T) {
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	in := Input{
		Now:  now,
		Base: "USD",
		Rates: currency.Rates{
			Base:  "USD",
			Rates: currency.Quotes(map[string]float64{"EUR": 1.25}),
		},
		Recurring: []domain.Recurring{{
			ID: "sub-eur", Label: "Stream", Amount: money.New(-2000, "EUR"),
			Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		}},
		Transactions: []domain.Transaction{
			{ID: "c1", AccountID: "eur", Date: time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-2600, "EUR"), Desc: "Stream"},
			{ID: "c2", AccountID: "eur", Date: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-2600, "EUR"), Desc: "Stream"},
		},
	}
	got := CreepInOwnCurrency(in)
	if len(got) != 1 || got[0].Currency != "EUR" || got[0].ExpectedMinor != 2000 || got[0].NewMinor != 2600 {
		t.Fatalf("CreepInOwnCurrency = %+v, want EUR 2000->2600", got)
	}
}

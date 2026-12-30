// SPDX-License-Identifier: MIT

package smartengine

import (
	"reflect"
	"slices"
	"sort"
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

// referenceDetectCreep is a literal copy of the original DetectCreep for parity testing.
func referenceDetectCreep(in Input) []Creep {
	var out []Creep
	for _, r := range in.Recurring {
		if !r.Amount.IsNegative() {
			continue
		}
		expected, ok := in.inBase(abs64(r.Amount.Amount), r.Amount.Currency)
		if !ok || expected < priceCreepMinExpected {
			continue
		}
		bounds := recentCycleBoundaries(r, in.Now, priceCreepLookback)
		if len(bounds) < priceCreepCycles+1 {
			continue
		}
		threshold := expected + expected*priceCreepTolBps/10000
		if threshold <= expected {
			threshold = expected + 1
		}
		consecutive, known := 0, oldPricePayees(in, r, expected, threshold)
		var newest int64
		var txnIDs []string
		for k := 1; k < len(bounds); k++ {
			actual, id, has := matchedInWindow(in, r, known, bounds[k], bounds[k-1])
			if !has {
				break
			}
			if actual <= threshold || actual > expected*priceCreepMaxRatio {
				break
			}
			if consecutive == 0 {
				newest = actual
			}
			txnIDs = append(txnIDs, id)
			consecutive++
		}
		if consecutive >= priceCreepCycles {
			slices.Reverse(txnIDs)
			out = append(out, Creep{
				Currency: in.Base, RecurringID: r.ID, Label: r.Label, ExpectedMinor: expected,
				NewMinor: newest, Cycles: consecutive, CategoryID: r.CategoryID, TxnIDs: txnIDs,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].RecurringID < out[j].RecurringID })
	return out
}

func referenceCreepInOwnCurrency(in Input) []Creep {
	byCurrency := map[string][]domain.Recurring{}
	for _, r := range in.Recurring {
		byCurrency[r.Amount.Currency] = append(byCurrency[r.Amount.Currency], r)
	}
	var codes []string
	for code := range byCurrency {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	var out []Creep
	for _, code := range codes {
		own := in
		own.Base, own.Recurring, own.Transactions = code, byCurrency[code], nil
		for _, t := range in.Transactions {
			if t.Amount.Currency == code {
				own.Transactions = append(own.Transactions, t)
			} else if _, err := currency.ConvertBetween(t.Amount.Amount, t.Amount.Currency, code, in.Rates); err == nil {
				own.Transactions = append(own.Transactions, t)
			}
		}
		out = append(out, referenceDetectCreep(own)...)
	}
	return out
}

func TestCreepParityWithReference(t *testing.T) {
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{
		Base:  "USD",
		Rates: currency.Quotes(map[string]float64{"EUR": 1.25}),
	}
	recurring := []domain.Recurring{
		{ID: "r-gym", Label: "Gym", CategoryID: "health", Amount: usd(-30_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "r-net", Label: "Netflix", CategoryID: "fun", Amount: usd(-20_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "r-eur", Label: "Stream", CategoryID: "fun", Amount: money.New(-20_00, "EUR"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "r-jpy", Label: "NoRate", CategoryID: "fun", Amount: money.New(-2000, "JPY"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "r-inc", Label: "Salary", Amount: usd(3000_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
	}
	txns := []domain.Transaction{
		// Gym crept 30 -> 35 for 2 cycles.
		{ID: "g1", AccountID: "chk", Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-30_00), Desc: "Gym", CategoryID: "health"},
		{ID: "g2", AccountID: "chk", Date: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-35_00), Desc: "Gym", CategoryID: "health"},
		{ID: "g3", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-35_00), Desc: "Gym", CategoryID: "health"},
		// Refund (positive) and transfer (ignored).
		{ID: "g4", AccountID: "chk", Date: time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC), Amount: usd(35_00), Desc: "Gym refund", CategoryID: "health"},
		{ID: "tr1", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-40_00), Desc: "Gym", TransferGroupID: "tg-1"},
		// Category payee fallback with old price + linked to other item.
		{ID: "n1", AccountID: "chk", Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-20_00), Payee: "Provider", CategoryID: "fun"},
		{ID: "n2", AccountID: "chk", Date: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-25_00), Payee: "Provider", CategoryID: "fun"},
		{ID: "n3", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-25_00), Payee: "Provider", CategoryID: "fun"},
		{ID: "n4", AccountID: "chk", Date: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC), Amount: usd(-29_00), Payee: "Netflix", CategoryID: "fun", BillAccountID: bills.RecurringBill("other")},
		// Future date should not qualify old-price payee.
		{ID: "f1", AccountID: "chk", Date: time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-20_00), Payee: "Future", CategoryID: "fun"},
		// EUR charges.
		{ID: "e1", AccountID: "eur", Date: time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-26_00, "EUR"), Desc: "Stream", CategoryID: "fun"},
		{ID: "e2", AccountID: "eur", Date: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-26_00, "EUR"), Desc: "Stream", CategoryID: "fun"},
		// No-rate JPY charge.
		{ID: "j1", AccountID: "jpy", Date: time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-2500, "JPY"), Desc: "NoRate", CategoryID: "fun"},
		{ID: "j2", AccountID: "jpy", Date: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-2500, "JPY"), Desc: "NoRate", CategoryID: "fun"},
		// Equal date competing match (nearest to expected wins).
		{ID: "g5", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-33_00), Desc: "Gym", CategoryID: "health"},
	}

	for name, in := range map[string]Input{
		"empty":    {Now: now, Base: "USD", Rates: rates},
		"zero now": {Base: "USD", Rates: rates, Recurring: recurring, Transactions: txns},
		"full":     {Now: now, Base: "USD", Rates: rates, Recurring: recurring, Transactions: txns},
		"only eur": {Now: now, Base: "USD", Rates: rates, Recurring: recurring[2:3], Transactions: txns[10:12]},
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := DetectCreep(in), referenceDetectCreep(in); !reflect.DeepEqual(got, want) {
				t.Errorf("DetectCreep mismatch:\n got: %+v\nwant: %+v", got, want)
			}
			if got, want := CreepInOwnCurrency(in), referenceCreepInOwnCurrency(in); !reflect.DeepEqual(got, want) {
				t.Errorf("CreepInOwnCurrency mismatch:\n got: %+v\nwant: %+v", got, want)
			}
		})
	}
}

// SPDX-License-Identifier: MIT

package smartengine

import (
	"maps"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/textutil"
)

// detectCreepOld is the previous full-scan reference implementation kept only for parity tests.
func detectCreepOld(in Input) []Creep {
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
		known := map[string]bool{}
		if r.CategoryID != "" {
			for _, t := range postedTransactions(in) {
				if t.IsTransfer() || !t.Amount.IsNegative() || t.CategoryID != r.CategoryID {
					continue
				}
				if linked, isLinked := linkedItem(t); isLinked && linked != r.ID {
					continue
				}
				if base, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency); ok && base <= threshold && expected-base <= threshold-expected {
					known[payeebase.Key(t)] = true
				}
			}
			delete(known, "")
		}
		consecutive := 0
		var newest int64
		var txnIDs []string
		for k := 1; k < len(bounds); k++ {
			from, to := bounds[k], bounds[k-1]
			best, bestDist, bestByLabel, bestID := int64(0), int64(-1), false, ""
			for _, t := range in.Transactions {
				if t.IsTransfer() || !t.Amount.IsNegative() || t.Date.Before(from) || !t.Date.Before(to) {
					continue
				}
				linked, isLinked := linkedItem(t)
				if isLinked && linked != r.ID {
					continue
				}
				byLabel := isLinked || textutil.Names(txnLabel(t), r.Label)
				if !byLabel && (t.CategoryID != r.CategoryID || !known[payeebase.Key(t)]) {
					continue
				}
				if base, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency); ok {
					dist := base - expected
					if dist < 0 {
						dist = -dist
					}
					if bestDist < 0 || (byLabel && !bestByLabel) || (byLabel == bestByLabel && dist < bestDist) {
						best, bestDist, bestByLabel, bestID = base, dist, byLabel, t.ID
					}
				}
			}
			if bestDist < 0 || best <= threshold || best > expected*priceCreepMaxRatio {
				break
			}
			if consecutive == 0 {
				newest = best
			}
			txnIDs = append(txnIDs, bestID)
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

func creepInOwnCurrencyOld(in Input) []Creep {
	byCurrency := map[string][]domain.Recurring{}
	for _, r := range in.Recurring {
		byCurrency[r.Amount.Currency] = append(byCurrency[r.Amount.Currency], r)
	}
	var out []Creep
	for _, code := range slices.Sorted(maps.Keys(byCurrency)) {
		own := in
		own.Base, own.Recurring, own.Transactions = code, byCurrency[code], nil
		for _, t := range in.Transactions {
			if t.Amount.Currency == code {
				own.Transactions = append(own.Transactions, t)
			} else if _, err := currency.ConvertBetween(t.Amount.Amount, t.Amount.Currency, code, in.Rates); err == nil {
				own.Transactions = append(own.Transactions, t)
			}
		}
		out = append(out, detectCreepOld(own)...)
	}
	return out
}

func TestDetectCreepAndOwnCurrencyParity(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	in := Input{
		Now:   now,
		Base:  "USD",
		Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})},
		Recurring: []domain.Recurring{
			{ID: "gym", Label: "Gym", CategoryID: "fit", Amount: money.New(-3000, "USD"), Cadence: domain.CadenceMonthly, NextDue: d(7, 1)},
			{ID: "cloud", Label: "Cloud", CategoryID: "soft", Amount: money.New(-2000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: d(7, 1)},
			{ID: "norate", Label: "Rail", CategoryID: "tr", Amount: money.New(-1500, "CHF"), Cadence: domain.CadenceMonthly, NextDue: d(7, 1)},
		},
		Transactions: []domain.Transaction{
			{ID: "g1", Date: d(5, 15), Desc: "Gym", CategoryID: "fit", Amount: money.New(-3600, "USD")},
			{ID: "g2", Date: d(4, 15), Desc: "Gym", CategoryID: "fit", Amount: money.New(-3600, "USD")},
			{ID: "g3", Date: d(3, 15), Desc: "Gym", CategoryID: "fit", Amount: money.New(-3000, "USD")},
			// Refund (positive), transfer, split, equal date, future date, missing rate, damaged zero date.
			{ID: "ref", Date: d(5, 15), Desc: "Gym", CategoryID: "fit", Amount: money.New(500, "USD")},
			{ID: "xfer", Date: d(5, 15), Desc: "Gym", TransferAccountID: "sav", Amount: money.New(-3600, "USD")},
			{ID: "split", Date: d(4, 15), Desc: "Gym", CategoryID: "fit", Amount: money.New(-3550, "USD"), Splits: []domain.CategorySplit{{CategoryID: "fit", Amount: money.New(-3550, "USD")}}},
			{ID: "fut", Date: d(6, 20), Desc: "Gym", CategoryID: "fit", Amount: money.New(-4500, "USD")},
			{ID: "c1", Date: d(5, 10), Desc: "Cloud", CategoryID: "soft", Amount: money.New(-2500, "EUR")},
			{ID: "c2", Date: d(4, 10), Desc: "Cloud", CategoryID: "soft", Amount: money.New(-2500, "EUR")},
			{ID: "chf", Date: d(5, 10), Desc: "Rail", CategoryID: "tr", Amount: money.New(-2000, "CHF")},
			{ID: "bad", Desc: "Broken", Amount: money.New(-9999, "ZZZ")},
		},
	}
	if got, want := DetectCreep(in), detectCreepOld(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectCreep mismatch:\n got=%+v\nwant=%+v", got, want)
	}
	if got, want := CreepInOwnCurrency(in), creepInOwnCurrencyOld(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("CreepInOwnCurrency mismatch:\n got=%+v\nwant=%+v", got, want)
	}
}

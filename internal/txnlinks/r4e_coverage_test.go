// SPDX-License-Identifier: MIT

package txnlinks

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestScaleSplits(t *testing.T) {
	cases := []struct {
		name               string
		splits             []int64
		oldTotal, newTotal int64
		want               []int64
	}{
		{"zero old total zeroes splits", []int64{300, 700}, 0, 500, []int64{0, 0}},
		{"zero new total zeroes splits", []int64{300, 700}, 1000, 0, []int64{0, 0}},
		{"positive largest remainder", []int64{100, 100, 100}, 300, 100, []int64{34, 33, 33}},
		{"negative largest remainder", []int64{-100, -100, -100}, -300, -100, []int64{-34, -33, -33}},
		{"exact proportional", []int64{250, 750}, 1000, 400, []int64{100, 300}},
		{"uneven negative partial refund", []int64{-333, -667}, -1000, -501, []int64{-167, -334}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := make([]domain.CategorySplit, len(tc.splits))
			orig := make([]int64, len(tc.splits))
			for i, a := range tc.splits {
				in[i] = domain.CategorySplit{CategoryID: "c", Amount: usd(a)}
				orig[i] = a
			}
			gotSplits := ScaleSplits(in, tc.oldTotal, tc.newTotal)
			got := make([]int64, len(gotSplits))
			for i, s := range gotSplits {
				got[i] = s.Amount.Amount
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ScaleSplits = %v, want %v", got, tc.want)
			}
			for i, s := range in {
				if s.Amount.Amount != orig[i] {
					t.Fatalf("input mutated at %d: got %d, want %d", i, s.Amount.Amount, orig[i])
				}
			}
		})
	}
}

func TestPairOfAndGroupMembersDirect(t *testing.T) {
	links := []domain.TxnLink{
		{ID: "g1", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t1", "missing", "t2"}},
		{ID: "p1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"orig", "ref"}},
	}
	if _, ok := PairOf("t1", links); ok {
		t.Fatal("order group should not match PairOf")
	}
	if pair, ok := PairOf("ref", links); !ok || pair.ID != "p1" {
		t.Fatalf("PairOf(ref) = (%+v, %v), want p1/true", pair, ok)
	}
	if _, ok := PairOf("unknown", links); ok {
		t.Fatal("unknown txn should not match PairOf")
	}

	byID := map[string]domain.Transaction{
		"t2": {ID: "t2", Amount: usd(-200)},
		"t1": {ID: "t1", Amount: usd(-100)},
	}
	members := GroupMembers(links[0], byID)
	if len(members) != 2 || members[0].ID != "t1" || members[1].ID != "t2" {
		t.Fatalf("GroupMembers = %+v, want [t1 t2] in link order", members)
	}
}

func TestGroupsByTxnReconcileAndEdgeMath(t *testing.T) {
	links := []domain.TxnLink{
		{ID: "p1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"x", "y"}},
		{ID: "g1", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "b"}},
		{ID: "g2", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"b", "c"}},
	}
	idx := GroupsByTxn(links)
	if idx["a"].ID != "g1" || idx["b"].ID != "g1" || idx["c"].ID != "g2" {
		t.Fatalf("GroupsByTxn = %+v, want first-wins map", idx)
	}
	if _, ok := idx["x"]; ok {
		t.Fatal("refund pair should not be indexed by GroupsByTxn")
	}

	if rem, ok := Reconcile(money.New(100, "USD"), money.New(0, "USD")); !ok || rem.Amount != 0 {
		t.Fatalf("zero enteredTotal: rem=%+v ok=%v", rem, ok)
	}
	if rem, ok := Reconcile(money.New(100, "USD"), money.New(100, "EUR")); ok || rem.Currency != "USD" {
		t.Fatalf("mismatched currency: rem=%+v ok=%v", rem, ok)
	}
	if rem, ok := Reconcile(money.New(0, "USD"), money.New(math.MinInt64, "USD")); ok || rem.Amount != math.MaxInt64 {
		t.Fatalf("min int64 reconcile: rem=%+v ok=%v", rem, ok)
	}
	if got := abs(math.MinInt64); got != math.MaxInt64 {
		t.Fatalf("abs(MinInt64) = %d, want MaxInt64", got)
	}
	if got := addMinor(money.New(math.MaxInt64, "USD"), 5, "USD"); got.Amount != math.MaxInt64 {
		t.Fatalf("addMinor overflow pos = %+v", got)
	}
	if got := addMinor(money.New(math.MinInt64, "USD"), -5, "USD"); got.Amount != math.MinInt64 {
		t.Fatalf("addMinor overflow neg = %+v", got)
	}
}

// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDocumentsRefuseAmountsAboveMax(t *testing.T) {
	h := newHome(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// 1. Imported CSV with an oversized amount ($50,000,000,000,000.00 = 5e15 minor units)
	// must be flagged unreadable (StateNeed / DoubtUnreadable / UnreadableAmount) and refused by Decide/Add.
	csv := "2026-06-15,Mega Wire,-50000000000000.00\n2026-06-16,Coffee,-5.00\n"
	rev := h.read("imp-over", "checking", csv)
	if len(rev.Lines.Need) != 1 || rev.Lines.Need[0].Doubt != DoubtUnreadable || rev.Lines.Need[0].Problem != UnreadableAmount {
		t.Fatalf("oversized CSV line: Need=%+v, New=%+v", rev.Lines.Need, rev.Lines.New)
	}
	hugeLineID := rev.Lines.Need[0].ID

	// Decide(Separate) must refuse the oversized line.
	if _, err := h.s.Decide(t.Context(), "imp-over", Decision{Kind: Separate}, hugeLineID); err == nil {
		t.Fatalf("Decide(Separate) accepted oversized CSV line")
	}

	// Add must refuse while the oversized line is unresolved.
	if _, err := h.s.Add(t.Context(), "imp-over", rev.Stamp); err == nil {
		t.Fatalf("Add committed unresolved oversized CSV line")
	}

	// 2. EditLine refuses amounts above MaxMinor or below -MaxMinor.
	for name, amt := range map[string]int64{
		"positive over max":   over,
		"negative below -max": -over,
		"quadrillion":         quad,
		"negative MaxInt64":   -math.MaxInt64,
		"MaxInt64":            math.MaxInt64,
	} {
		m := money.New(amt, "USD")
		_, err := h.s.EditLine(t.Context(), "imp-over", LineEdit{
			ID: hugeLineID, Day: on(time.June, 15), Text: "Mega Wire", Amount: &m,
		})
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Code != ProblemAmount || invalid.Problems[0].Field != "amount" {
			t.Errorf("EditLine %s: got %v, want amount=%s", name, err, ProblemAmount)
		}
	}

	// 3. SetStatement refuses start/end balances exceeding MaxMinor.
	overM := money.New(over, "USD")
	negOverM := money.New(-over, "USD")
	if _, err := h.s.SetStatement(t.Context(), "imp-over", &overM, nil); err == nil {
		t.Errorf("SetStatement accepted start > MaxMinor")
	}
	if _, err := h.s.SetStatement(t.Context(), "imp-over", nil, &negOverM); err == nil {
		t.Errorf("SetStatement accepted end < -MaxMinor")
	}

	// 4. Fixing the line to a bounded amount (at MaxMinor) lets the import succeed.
	atMax := money.New(-money.MaxMinor, "USD")
	h.ok(h.s.EditLine(t.Context(), "imp-over", LineEdit{
		ID: hugeLineID, Day: on(time.June, 15), Text: "Mega Wire", Amount: &atMax,
	}))
	rev2, err := h.s.Review(t.Context(), "imp-over")
	if err != nil {
		t.Fatal(err)
	}
	if len(rev2.Lines.Need) != 0 || len(rev2.Lines.New) != 2 {
		t.Fatalf("after fix: Need=%d New=%d", len(rev2.Lines.Need), len(rev2.Lines.New))
	}
	h.ok(h.s.Add(t.Context(), "imp-over", rev2.Stamp))
}

func TestVerdictBookRefusesOversizedAmount(t *testing.T) {
	h := newHome(t)
	_, err := h.s.do(t.Context(), "documents.test-book", func(tx *kernel.Tx) error {
		v := verdict{}
		v.plan.ID = "bad-txn"
		v.plan.AccountID = "checking"
		v.plan.Amount = money.New(money.MaxMinor+1, "USD")
		return v.book(tx, &outcome{})
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != ProblemAmount {
		t.Fatalf("verdict.book oversized: got %v, want %s", err, ProblemAmount)
	}
}

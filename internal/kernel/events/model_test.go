// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// modelEntry mirrors CashFlux.Events.Entry in formal/lean/CashFlux/Events.lean.
type modelEntry struct {
	amount    int64
	taken     bool
	transfer  bool
	knownRate bool
}

// modelVector holds one row from formal/lean/vectors/events.tsv.
type modelVector struct {
	planned     int64
	entries     []modelEntry
	net         int64
	cost        int64
	spent       int64
	gained      int64
	incomplete  bool
	focusGained bool
	focusAmount int64
	left        int64
	remaining   int64
	over        int64
	usedPct     int
}

// leanEdgeVectors matches edgeCases in formal/lean/generate/Events.lean and lines 1-15 of
// formal/lean/vectors/events.tsv (inlined here because internal/kernel forbids importing os).
var leanEdgeVectors = []string{
	"0\t\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0",
	"5000\t\t0\t0\t0\t0\t0\t0\t0\t5000\t5000\t0\t0",
	"5000\t-1000:1:0:1,-2000:1:0:1\t-3000\t3000\t3000\t0\t0\t0\t3000\t2000\t2000\t0\t60",
	"3001\t-1000:1:0:1,-2000:1:0:1\t-3000\t3000\t3000\t0\t0\t0\t3000\t1\t1\t0\t99",
	"3000\t-1000:1:0:1,-2000:1:0:1\t-3000\t3000\t3000\t0\t0\t0\t3000\t0\t0\t0\t100",
	"2000\t-1000:1:0:1,-2000:1:0:1\t-3000\t3000\t3000\t0\t0\t0\t3000\t-1000\t0\t1000\t150",
	"0\t-3000:1:0:1\t-3000\t3000\t3000\t0\t0\t0\t3000\t-3000\t0\t3000\t100",
	"0\t3000:1:0:1\t3000\t-3000\t0\t3000\t0\t1\t3000\t3000\t3000\t0\t0",
	"1000\t-1000:1:0:1,-2000:1:0:1,9000:1:0:1\t6000\t-6000\t0\t6000\t0\t1\t6000\t7000\t7000\t0\t0",
	"5000\t-1000:1:0:1,1000:1:0:1\t0\t0\t0\t0\t0\t0\t0\t5000\t5000\t0\t0",
	"5000\t-1000:1:0:1,-500:1:1:1,-700:0:0:1\t-1000\t1000\t1000\t0\t0\t0\t1000\t4000\t4000\t0\t20",
	"5000\t-1000:1:0:1,-5000:1:0:0\t-1000\t1000\t1000\t0\t1\t0\t1000\t4000\t4000\t0\t20",
	"5000\t-1000:1:0:1,0:1:0:0\t-1000\t1000\t1000\t0\t0\t0\t1000\t4000\t4000\t0\t20",
	"5000\t-1000:1:0:1,-5000:1:1:0,-5000:0:0:0\t-1000\t1000\t1000\t0\t0\t0\t1000\t4000\t4000\t0\t20",
	"1\t-30000000:1:0:1\t-30000000\t30000000\t30000000\t0\t0\t0\t30000000\t-29999999\t0\t29999999\t2147483647",
}

func parseVector(t *testing.T, line string) modelVector {
	t.Helper()
	fields := strings.Split(line, "\t")
	if len(fields) != 13 {
		t.Fatalf("vector %q: got %d fields, want 13", line, len(fields))
	}
	mustInt := func(s string) int64 {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse int %q: %v", s, err)
		}
		return v
	}
	mustBool := func(s string) bool {
		switch s {
		case "0":
			return false
		case "1":
			return true
		default:
			t.Fatalf("parse bool %q", s)
			return false
		}
	}
	var entries []modelEntry
	if fields[1] != "" {
		for _, tok := range strings.Split(fields[1], ",") {
			parts := strings.Split(tok, ":")
			if len(parts) != 4 {
				t.Fatalf("parse entry %q", tok)
			}
			entries = append(entries, modelEntry{
				amount:    mustInt(parts[0]),
				taken:     mustBool(parts[1]),
				transfer:  mustBool(parts[2]),
				knownRate: mustBool(parts[3]),
			})
		}
	}
	return modelVector{
		planned:     mustInt(fields[0]),
		entries:     entries,
		net:         mustInt(fields[2]),
		cost:        mustInt(fields[3]),
		spent:       mustInt(fields[4]),
		gained:      mustInt(fields[5]),
		incomplete:  mustBool(fields[6]),
		focusGained: mustBool(fields[7]),
		focusAmount: mustInt(fields[8]),
		left:        mustInt(fields[9]),
		remaining:   mustInt(fields[10]),
		over:        mustInt(fields[11]),
		usedPct:     int(mustInt(fields[12])),
	}
}

// evalModel computes the exact CashFlux.Events.lean formulas in Go for cross-checking generated cases.
func evalModel(planned int64, entries []modelEntry) modelVector {
	var net int64
	incomplete := false
	for _, e := range entries {
		if e.taken && !e.transfer && e.knownRate {
			net += e.amount
		}
		if e.taken && !e.transfer && !e.knownRate && e.amount != 0 {
			incomplete = true
		}
	}
	cost := -net
	fg := net > 0
	fa := cost
	if fg {
		fa = net
	}
	used := 0
	if planned <= 0 {
		if cost > planned {
			used = 100
		}
	} else if cost > 0 {
		u := (uint64(cost) * 100) / uint64(planned)
		if u > math.MaxInt32 {
			u = math.MaxInt32
		}
		used = int(u)
	}
	return modelVector{
		planned:     planned,
		entries:     entries,
		net:         net,
		cost:        cost,
		spent:       max(cost, 0),
		gained:      max(net, 0),
		incomplete:  incomplete,
		focusGained: fg,
		focusAmount: fa,
		left:        planned - cost,
		remaining:   max(planned-cost, 0),
		over:        max(cost-planned, 0),
		usedPct:     used,
	}
}

// verifyAgainstKernel seeds a real household with v's planned budget and entries, then verifies
// Page, Choosing, Course, and Cost against the Lean model outputs and conservation invariants.
func verifyAgainstKernel(t *testing.T, v modelVector) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "USD", Name: "USD", Currency: "USD"},
		domain.Account{ID: "USD-save", Name: "USD Savings", Currency: "USD"},
		domain.Account{ID: "JPY", Name: "JPY", Currency: "JPY"},
		domain.Account{ID: "JPY-save", Name: "JPY Savings", Currency: "JPY"},
	)
	plan := money.New(v.planned, "USD")
	kerneltest.Seed(t, f, kernel.Events, domain.Event{
		ID: "ev", Name: "Model Event", Start: day(1), End: day(10), Planned: &plan,
	})
	var takenIDs []string
	for i, e := range v.entries {
		id := fmt.Sprintf("t%02d", i)
		cur, peer := "USD", "USD-save"
		if !e.knownRate {
			cur, peer = "JPY", "JPY-save"
		}
		tx := domain.Transaction{
			ID:        id,
			AccountID: cur,
			Date:      day(1 + i%10),
			Amount:    money.New(e.amount, cur),
		}
		if e.transfer {
			gid := fmt.Sprintf("tg%02d", i)
			tx.TransferAccountID = peer
			tx.TransferGroupID = gid
			other := domain.Transaction{
				ID:                id + "-peer",
				AccountID:         peer,
				Date:              tx.Date,
				Amount:            money.New(-e.amount, cur),
				TransferAccountID: cur,
				TransferGroupID:   gid,
			}
			kerneltest.Seed(t, f, kernel.Transactions, other)
		}
		kerneltest.Seed(t, f, kernel.Transactions, tx)
		if e.taken {
			takenIDs = append(takenIDs, id)
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("ev", id, kerneltest.Now))
		} else {
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.NotInEventLink("ev", id, kerneltest.Now))
		}
	}
	api := events.New(f.Kernel)
	ctx := t.Context()

	p := page(t, api)
	row := p.Events[0]
	if row.Net.Amount != money.New(v.net, "USD") || row.Net.Complete() != !v.incomplete {
		t.Fatalf("Page Net = %+v, want amount=%d complete=%v", row.Net, v.net, !v.incomplete)
	}
	if row.Left == nil || row.Left.Amount != money.New(v.left, "USD") || row.Left.Complete() != !v.incomplete {
		t.Fatalf("Page Left = %+v, want amount=%d complete=%v", row.Left, v.left, !v.incomplete)
	}
	if row.Used != v.usedPct {
		t.Fatalf("Page Used = %d, want %d", row.Used, v.usedPct)
	}
	if p.Focus == nil || p.Focus.Gained != v.focusGained || p.Focus.Amount.Amount != money.New(v.focusAmount, "USD") || p.Focus.Amount.Complete() != !v.incomplete {
		t.Fatalf("Page Focus = %+v, want gained=%v amount=%d complete=%v", p.Focus, v.focusGained, v.focusAmount, !v.incomplete)
	}
	// Conservation checks on Page results.
	if -row.Net.Amount.Amount+row.Left.Amount.Amount != v.planned {
		t.Fatalf("conservation broken: cost(%d) + left(%d) != planned(%d)", -row.Net.Amount.Amount, row.Left.Amount.Amount, v.planned)
	}
	if max(row.Left.Amount.Amount, 0)-max(-row.Left.Amount.Amount, 0) != v.planned-v.cost {
		t.Fatalf("remaining - over != planned - cost")
	}

	// Choosing must agree with Page.
	ch := choosing(t, api, "ev")
	if ch.Event.Net.Amount != row.Net.Amount || ch.Event.Net.Complete() != row.Net.Complete() ||
		ch.Event.Left == nil || ch.Event.Left.Amount != row.Left.Amount || ch.Event.Used != row.Used {
		t.Fatalf("Choosing.Event = %+v, want parity with Page %+v", ch.Event, row)
	}

	// Course must sum to cost and end at cost with matching completeness.
	c := course(t, api, "ev")
	if c.Planned == nil || *c.Planned != plan {
		t.Fatalf("Course.Planned = %v, want %v", c.Planned, plan)
	}
	var sumDayCost int64
	for _, d := range c.Days {
		sumDayCost += d.Cost.Amount.Amount
	}
	last := c.Days[len(c.Days)-1]
	if sumDayCost != v.cost || last.Total.Amount != money.New(v.cost, "USD") || last.Total.Complete() != !v.incomplete {
		t.Fatalf("Course sum=%d last=%+v, want cost=%d complete=%v", sumDayCost, last.Total, v.cost, !v.incomplete)
	}

	// Cost query must agree with Page.Net.
	costTotal, err := api.Cost(ctx, takenIDs)
	if err != nil || costTotal.Amount != row.Net.Amount || costTotal.Complete() != row.Net.Complete() {
		t.Fatalf("Cost = %+v (%v), want %+v", costTotal, err, row.Net)
	}
}

func leanNext(seed uint64) uint64 { return seed*6364136223846793005 + 1442695040888963407 }

func leanDraw(seed, bits uint64) uint64 {
	shift := (seed >> 56) % (bits + 1)
	if shift == 0 {
		return 0
	}
	return (seed >> 8) & ((uint64(1) << shift) - 1)
}

func leanRandoms(seed uint64, count int) []uint64 {
	s := seed
	out := make([]uint64, 0, count)
	for range count {
		s = leanNext(s)
		out = append(out, s)
	}
	return out
}

// TestLeanEventsParity checks all committed edge vectors and deterministic Lean random vectors
// against internal/kernel/events (Page, Choosing, Course, Cost).
func TestLeanEventsParity(t *testing.T) {
	for i, line := range leanEdgeVectors {
		v := parseVector(t, line)
		want := evalModel(v.planned, v.entries)
		if v.net != want.net || v.cost != want.cost || v.spent != want.spent || v.gained != want.gained ||
			v.incomplete != want.incomplete || v.focusGained != want.focusGained || v.focusAmount != want.focusAmount ||
			v.left != want.left || v.remaining != want.remaining || v.over != want.over || v.usedPct != want.usedPct {
			t.Fatalf("edge vector %d drifted from model: got %+v, want %+v", i, v, want)
		}
		verifyAgainstKernel(t, v)
	}

	// Run the exact CashFlux.Testing LCG stream from generate/Events.lean (seed 73, 400 cases):
	// verify the first 60 against the full kernel fixture and all 400 against conservation & monotonicity.
	for i, seed := range leanRandoms(73, 400) {
		bits := uint64(30)
		if seed%3 == 0 {
			bits = 10
		}
		var planned int64
		if seed%7 != 0 {
			planned = int64(leanDraw(leanNext(seed), bits))
		}
		count := int((seed/16)%8 + 1)
		var entries []modelEntry
		for _, s := range leanRandoms(leanNext(leanNext(seed)), count) {
			mag := int64(leanDraw(leanNext(s), bits))
			amt := -mag
			if s%4 == 0 {
				amt = mag
			}
			entries = append(entries, modelEntry{
				amount:    amt,
				taken:     (s/4)%5 != 0,
				transfer:  (s/32)%6 == 0,
				knownRate: (s/256)%5 != 0,
			})
		}
		v := evalModel(planned, entries)
		if v.cost+v.left != v.planned || v.remaining-v.over != v.left || v.spent-v.gained != v.cost || v.focusAmount < 0 {
			t.Fatalf("random case %d violated model invariants: %+v", i, v)
		}
		if i < 60 {
			verifyAgainstKernel(t, v)
		}
	}
}

// TestMonotonicityExpensesAndRefunds verifies Lean theorems add_expense_mono, add_refund_mono,
// and refund_cancels_expense directly on internal/kernel/events.
func TestMonotonicityExpensesAndRefunds(t *testing.T) {
	f, api := household(t)
	draft := trip()
	draft.Planned = planned(4000, "USD")
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	base := page(t, api).Events[0]
	baseCost := -base.Net.Amount.Amount

	// Add a linked expense: cost/used/over never decrease, left/remaining never increase.
	kerneltest.Seed(t, f, kernel.Transactions, spend("extra", 7, 1500, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "extra", true); err != nil {
		t.Fatal(err)
	}
	afterExp := page(t, api).Events[0]
	expCost := -afterExp.Net.Amount.Amount
	if expCost < baseCost || max(expCost, 0) < max(baseCost, 0) || afterExp.Left.Amount.Amount > base.Left.Amount.Amount || afterExp.Used < base.Used {
		t.Fatalf("expense broke monotonicity: base=%+v afterExp=%+v", base, afterExp)
	}

	// Add a matching linked refund: cancels the expense and restores exact base figures.
	kerneltest.Seed(t, f, kernel.Transactions, spend("extra-refund", 8, -1500, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "extra-refund", true); err != nil {
		t.Fatal(err)
	}
	afterMatch := page(t, api).Events[0]
	if afterMatch.Net.Amount != base.Net.Amount || afterMatch.Left.Amount != base.Left.Amount || afterMatch.Used != base.Used {
		t.Fatalf("matching refund did not cancel expense: base=%+v afterMatch=%+v", base, afterMatch)
	}

	// Add a large linked refund exceeding all expenses: spent clamps to 0, Used clamps to 0, Left grows.
	kerneltest.Seed(t, f, kernel.Transactions, spend("big-refund", 9, -8000, "USD"))
	if _, err := api.SetTagged(t.Context(), "trip", "big-refund", true); err != nil {
		t.Fatal(err)
	}
	afterBig := page(t, api).Events[0]
	bigCost := -afterBig.Net.Amount.Amount
	if bigCost > baseCost || max(bigCost, 0) != 0 || afterBig.Left.Amount.Amount < base.Left.Amount.Amount || afterBig.Used != 0 {
		t.Fatalf("large refund broke monotonicity: base=%+v afterBig=%+v", base, afterBig)
	}
}

// TestRestSubOverflowReturnsError verifies that overflowing whole.Sub(cost.Amount) in plan.go
// returns money.ErrOverflow cleanly instead of silently wrapping.
func TestRestSubOverflowReturnsError(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "huge-refund", AccountID: "USD", Date: day(20), Amount: money.New(math.MaxInt64, "USD")})
	draft := events.Draft{ID: "huge-gain", Name: "Huge Gain", FirstDay: day(20), LastDay: day(20), Planned: planned(1000, "USD")}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Page(t.Context()); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Page: got %v, want ErrOverflow", err)
	}
	if _, err := api.Choosing(t.Context(), "huge-gain"); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Choosing: got %v, want ErrOverflow", err)
	}
}

// SPDX-License-Identifier: MIT

package debtsign_test

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// The file is written by formal/lean/generate/DebtSign.lean, whose definitions are the ones the
// properties are proved about.
func TestConvertMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-sign.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d lines", len(lines))
	}
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, line := range lines {
		parts := strings.Split(strings.TrimRight(line, "\r"), "\t")
		account := card()
		account.OpeningBalance.Amount = number(parts[0])
		in := debtsign.Records{Account: account}
		var want []int64
		if parts[1] != "" {
			for i, r := range strings.Split(parts[1], ",") {
				entry := row(strconv.Itoa(i), i+1, number(r[1:]), map[byte]func(*domain.Transaction){'s': transfer, 'f': typed, 'c': correction}[r[0]])
				in.Rows = append(in.Rows, entry)
			}
			for _, a := range strings.Split(parts[2], ",") {
				want = append(want, number(a))
			}
		}
		out := converted(t, in, debtsign.AsTyped)
		if !slices.Equal(amounts(out.Rows), want) || out.Before.Amount != number(parts[3]) || out.After.Amount != number(parts[4]) {
			t.Fatalf("%s: got %v, %v, %v", line, amounts(out.Rows), out.Before, out.After)
		}
	}
}

// household is what one device holds.
type household struct {
	account domain.Account
	rows    map[string]domain.Transaction
}

func (h household) records() debtsign.Records {
	in := debtsign.Records{Account: h.account}
	for _, r := range h.rows {
		in.Rows = append(in.Rows, r)
	}
	slices.SortFunc(in.Rows, func(a, b domain.Transaction) int { return strings.Compare(a.ID, b.ID) })
	return in
}

func (h *household) convert(t *testing.T) {
	t.Helper()
	out := debtsign.Convert(h.records(), debtsign.Undecided)
	if out.Outcome == debtsign.Ask {
		t.Fatalf("asked: %+v", out)
	}
	if h.account = out.Account; h.account.DebtRepair == nil {
		h.account.DebtRepair = &domain.DebtRepair{}
	}
	for _, r := range out.Rows {
		h.rows[r.ID] = r
	}
}

// Two devices that convert by themselves, or one of which does not, and that sync in either order
// with either copy of a record winning, end up with what one conversion of everything gives.
func TestOnTwoDevicesItIsTheSameAsOnce(t *testing.T) {
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 530))
		entry := func(id string) domain.Transaction {
			// Corrections have days of their own. What was typed on the same day needs a person, see
			// TestAPersonDecides.
			kind, day := correction, 1+2*r.IntN(13)
			if r.IntN(5) > 0 {
				kind, day = []func(*domain.Transaction){transfer, typed, bill, statement}[r.IntN(4)], day+1
			}
			amount := r.Int64N(200_00) - 100_00
			out := row(id, day, amount, kind)
			if out.Source == domain.TxnSourceManual && !out.IsBalanceCheckpoint() {
				out.Amount.Amount = -max(amount, -amount) - 1
			}
			return out
		}
		devices := [2]household{{card(), map[string]domain.Transaction{}}, {card(), map[string]domain.Transaction{}}}
		once := household{card(), map[string]domain.Transaction{}}
		for i := range r.IntN(8) {
			e := entry("base" + strconv.Itoa(i))
			devices[0].rows[e.ID], devices[1].rows[e.ID], once.rows[e.ID] = e, e, e
		}
		var late []domain.Transaction
		for d := range devices {
			converts := d == 0 || r.IntN(2) == 0
			for i := range r.IntN(4) {
				e := entry("old" + strconv.Itoa(d) + strconv.Itoa(i))
				devices[d].rows[e.ID], once.rows[e.ID] = e, e
			}
			if converts {
				devices[d].convert(t)
				for i := range r.IntN(3) {
					e := debtsign.Mark(entry("new"+strconv.Itoa(d)+strconv.Itoa(i)), nil, devices[d].account)
					devices[d].rows[e.ID] = e
					late = append(late, e)
				}
			}
		}
		merged := household{devices[r.IntN(2)].account, map[string]domain.Transaction{}}
		for d := range devices {
			for id, e := range devices[d].rows {
				if _, other := merged.rows[id]; !other || r.IntN(2) == 0 {
					merged.rows[id] = e
				}
			}
		}
		if debtsign.Waiting(merged.account) || merged.account.DebtRepair != nil {
			merged.convert(t)
		}
		once.convert(t)
		for _, e := range late {
			once.rows[e.ID] = e
		}
		got, want := merged.records(), once.records()
		if !slices.Equal(amounts(got.Rows), amounts(want.Rows)) || got.Account.OpeningBalance != want.Account.OpeningBalance {
			t.Fatalf("seed %d:\n got %v %v\nwant %v %v", seed, got.Account.OpeningBalance, amounts(got.Rows), want.Account.OpeningBalance, amounts(want.Rows))
		}
		merged.convert(t)
		if again := merged.records(); !slices.Equal(amounts(again.Rows), amounts(want.Rows)) {
			t.Fatalf("seed %d: converting after the sync again changed something", seed)
		}
	}
}

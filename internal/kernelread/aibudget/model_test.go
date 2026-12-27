// SPDX-License-Identifier: MIT

package aibudget

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// TestAIBudgetMatchesTheProvedModel checks aibudget.Read, Spending.Allows, Begin, and End
// against the Lean model in formal/lean/CashFlux/BudgetMoves.lean via
// budget-moves-explain.tsv (kind 4).
func TestAIBudgetMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-explain.tsv")
	checked := 0
	for idx, line := range lines {
		v := parseModelInts(t, idx+1, line)
		if v[0] != 4 {
			continue
		}
		checked++
		checkAIBudgetVector(t, idx+1, v)
	}
	if checked < 7 {
		t.Fatalf("checked only %d aibudget vectors, want >= 7", checked)
	}
}

func checkAIBudgetVector(t *testing.T, row int, v []int64) {
	t.Helper()
	booked, openAmt, hasLim, lim := v[1], v[2], v[3] == 1, v[4]
	atMost, priced, reached := v[5], v[6] == 1, v[7] == 1
	tokens, cost := v[8], v[9]
	wantVerdict := verdictOfCode(t, v[10])
	wantEndBooked, wantEndOpen := v[11], v[12]

	f := kerneltest.New(t)
	if hasLim {
		setCap(t, f, float64(lim)/float64(aicost.PerDollar)) // float: settings.AISpendCapUSD
	}
	if booked > 0 {
		if err := doTx(t, f, func(tx *kernel.Tx) error {
			s, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			l := aispend.NewLedger(s.AISpend)
			l.Record(aispend.Entry{Feature: "prior", At: f.Now(), Tokens: 1, CostUSD: float64(booked) / float64(aicost.PerDollar), HasCost: true}) // float: aispend ledger
			s.AISpend = l.Buckets()
			return kernel.PutSettings(tx, s)
		}); err != nil {
			t.Fatalf("row %d: seed booked: %v", row, err)
		}
	}
	if openAmt > 0 {
		if err := doTx(t, f, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Conversations, domain.Conversation{
				ID: "c-open",
				Messages: []domain.ChatMessage{{
					ID: "m-open", Role: "assistant",
					Request: &domain.AIRequest{Open: true, At: f.Now(), AtMost: openAmt, Priced: true},
				}},
			})
		}); err != nil {
			t.Fatalf("row %d: seed open: %v", row, err)
		}
	}

	sp := readSpending(t, f)
	if got := sp.Allows(atMost, priced); got != wantVerdict {
		t.Fatalf("row %d: Allows(%d, %t) = %s, want %s (spending=%+v)", row, atMost, priced, got, wantVerdict, sp)
	}
	err := doTx(t, f, func(tx *kernel.Tx) error {
		return Begin(tx, Request{ID: "req-1", Feature: "chat", AtMost: atMost, Priced: priced})
	})
	if wantVerdict != Fits {
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Verdict != wantVerdict {
			t.Fatalf("row %d: Begin err = %v, want Refusal(%s)", row, err, wantVerdict)
		}
		after := readSpending(t, f)
		if after.Booked != wantEndBooked || after.Open != wantEndOpen {
			t.Fatalf("row %d: refused state = (%d, %d), want (%d, %d)", row, after.Booked, after.Open, wantEndBooked, wantEndOpen)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: Begin unexpected err: %v", row, err)
	}
	if err := doTx(t, f, func(tx *kernel.Tx) error {
		return End(tx, "req-1", Outcome{Reached: reached, Tokens: tokens, Cost: cost})
	}); err != nil {
		t.Fatalf("row %d: End err: %v", row, err)
	}
	after := readSpending(t, f)
	if after.Booked != wantEndBooked || after.Open != wantEndOpen {
		t.Fatalf("row %d: after End = (booked=%d, open=%d), want (%d, %d)", row, after.Booked, after.Open, wantEndBooked, wantEndOpen)
	}
}

func verdictOfCode(t *testing.T, code int64) Verdict {
	t.Helper()
	switch code {
	case 0:
		return Fits
	case 1:
		return Reached
	case 2:
		return NoPrice
	case 3:
		return TooMuch
	default:
		t.Fatalf("unknown verdict code %d", code)
		return ""
	}
}

func parseModelInts(t *testing.T, row int, line string) []int64 {
	t.Helper()
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	out := make([]int64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			t.Fatalf("row %d field %d (%q): %v", row, i, f, err)
		}
		out[i] = n
	}
	return out
}

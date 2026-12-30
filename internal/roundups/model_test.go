// SPDX-License-Identifier: MIT

package roundups

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseCSVInt64(t *testing.T, text string) []int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, len(parts))
	for i, part := range parts {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", part, err)
		}
		out[i] = n
	}
	return out
}

func currencyForStep(step int64) (string, bool) {
	switch step {
	case 1:
		return "JPY", true
	case 100:
		return "USD", true
	case 1000:
		return "KWD", true
	default:
		return "", false
	}
}

// TestRoundUpsMatchTheProvedModel verifies live internal/roundups functions
// (Delta, upToWhole, Rule.Waiting) against formal/lean/vectors/round-ups.tsv.
func TestRoundUpsMatchTheProvedModel(t *testing.T) {
	since := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)

	deltaRows, waitingRows := 0, 0
	for idx, line := range leanvectors.Lines(t, "round-ups.tsv") {
		lineNo := idx + 1
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "delta":
			if len(fields) != 4 {
				t.Fatalf("line %d: delta row has %d fields, want 4", lineNo, len(fields))
			}
			deltaRows++
			amt, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: amount: %v", lineNo, err)
			}
			step, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil {
				t.Fatalf("line %d: step: %v", lineNo, err)
			}
			wantDelta, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: roundUp: %v", lineNo, err)
			}
			gotDelta := Delta(amt, step)
			if gotDelta != wantDelta {
				t.Fatalf("line %d: Delta(%d, %d) = %d, want %d", lineNo, amt, step, gotDelta, wantDelta)
			}
			code, ok := currencyForStep(step)
			if !ok {
				t.Fatalf("line %d: unsupported step %d", lineNo, step)
			}
			if gotUp := upToWhole(money.New(amt, code), nil).Amount; gotUp != wantDelta {
				t.Fatalf("line %d: upToWhole(%d %s) = %d, want %d", lineNo, amt, code, gotUp, wantDelta)
			}
			if gotDelta < 0 || gotDelta >= step {
				t.Fatalf("line %d: Delta(%d, %d) = %d out of [0, %d)", lineNo, amt, step, gotDelta, step)
			}
			mag := new(big.Int).Abs(big.NewInt(amt))
			sum := new(big.Int).Add(mag, big.NewInt(gotDelta))
			if new(big.Int).Mod(sum, big.NewInt(step)).Sign() != 0 {
				t.Fatalf("line %d: (|%d| + %d) mod %d != 0", lineNo, amt, gotDelta, step)
			}

		case "waiting":
			if len(fields) != 5 {
				t.Fatalf("line %d: waiting row has %d fields, want 5", lineNo, len(fields))
			}
			waitingRows++
			step, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: step: %v", lineNo, err)
			}
			wantTotal, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: total: %v", lineNo, err)
			}
			wantChange := parseCSVInt64(t, fields[4])
			cur, ok := currencyForStep(step)
			if !ok {
				t.Fatalf("line %d: unsupported step %d", lineNo, step)
			}
			var txns []domain.Transaction
			if fields[2] != "" {
				for j, raw := range strings.Split(fields[2], ",") {
					parts := strings.Split(raw, ":")
					if len(parts) != 2 {
						t.Fatalf("line %d: malformed txn %q", lineNo, raw)
					}
					amt, err := strconv.ParseInt(parts[0], 10, 64)
					if err != nil {
						t.Fatalf("line %d: txn amount: %v", lineNo, err)
					}
					acct := "chk"
					if parts[1] == "0" {
						acct = "other"
					}
					txns = append(txns, domain.Transaction{
						ID:        fmt.Sprintf("t%d", j),
						AccountID: acct,
						Payee:     "Shop",
						Amount:    money.New(amt, cur),
						Date:      day,
					})
				}
			}
			rule := Rule{Enabled: true, AccountIDs: []string{"chk"}}.Starting(since)
			change, _ := rule.Waiting(txns, nil, now, nil)
			var gotChange []int64
			var sumChange int64
			for _, m := range change {
				gotChange = append(gotChange, m.Amount)
				sumChange += m.Amount
			}
			if !slices.Equal(gotChange, wantChange) {
				t.Fatalf("line %d: Rule.Waiting change = %v, want %v", lineNo, gotChange, wantChange)
			}
			if sumChange != wantTotal {
				t.Fatalf("line %d: sum(Rule.Waiting) = %d, want %d", lineNo, sumChange, wantTotal)
			}
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
	}
	if deltaRows < 300 || waitingRows < 200 {
		t.Fatalf("too few vectors checked: delta=%d waiting=%d", deltaRows, waitingRows)
	}
}

func TestRuleWaitingNormalizesTodayAndAllowsNilRefunded(t *testing.T) {
	all := []domain.Transaction{bought("a", 18, -450, "USD")}
	afternoon := time.Date(2026, 3, 18, 15, 30, 0, 0, time.UTC)
	rule := Rule{Enabled: true}.Starting(afternoon)
	change, ofToday := rule.Waiting(all, nil, afternoon, nil)
	if len(change) != 1 || change[0].Amount != 50 || !slices.Equal(ofToday, []string{"a"}) {
		t.Fatalf("got change=%v ofToday=%v, want [50 USD] [a]", change, ofToday)
	}
	rule = rule.Starting(afternoon, ofToday...)
	change, _ = rule.Waiting(all, nil, afternoon, nil)
	if len(change) != 0 {
		t.Fatalf("second sweep on same afternoon double-counted: %v", change)
	}
}

// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func parseAccountEntries(t *testing.T, text string) []AccountEntry {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]AccountEntry, 0, len(parts))
	for _, part := range parts {
		f := strings.Split(part, ":")
		if len(f) != 8 {
			t.Fatalf("bad entry %q", part)
		}
		out = append(out, AccountEntry{
			Amount:           whole(t, f[0]),
			Stated:           whole(t, f[1]) == 1,
			InternalTransfer: whole(t, f[2]) == 1,
			ExternalTransfer: whole(t, f[3]) == 1,
			HasHolding:       whole(t, f[4]) == 1,
			InvestmentReturn: whole(t, f[5]) == 1,
			Uncategorized:    whole(t, f[6]) == 1,
			IsCharge:         whole(t, f[7]) == 1,
		})
	}
	return out
}

// The entries, kinds, and accounting totals come from formal/lean/CashFlux/Investments.lean.
func TestInvestmentReturnsAsProved(t *testing.T) {
	for _, line := range lines(t, "investment-returns.tsv") {
		if len(line) != 9 {
			t.Fatalf("expected 9 columns, got %d: %v", len(line), line)
		}
		starting := whole(t, line[0])
		entries := parseAccountEntries(t, line[1])
		var wantKinds []EntryKind
		if line[2] != "" {
			for _, k := range strings.Split(line[2], ",") {
				wantKinds = append(wantKinds, EntryKind(whole(t, k)))
			}
		}
		if len(entries) != len(wantKinds) {
			t.Fatalf("%v: %d entries vs %d kinds", line, len(entries), len(wantKinds))
		}
		for i, e := range entries {
			if got := ClassifyEntry(e); got != wantKinds[i] {
				t.Errorf("%v: entry %d kind = %d, want %d", line, i, got, wantKinds[i])
			}
		}
		got, err := SummarizeReturns(starting, entries)
		if err != nil {
			t.Fatalf("%v: %v", line, err)
		}
		want := ReturnSummary{
			Ending:   whole(t, line[3]),
			PaidIn:   whole(t, line[4]),
			TakenOut: whole(t, line[5]),
			Gains:    whole(t, line[6]),
			Losses:   whole(t, line[7]),
			Fees:     whole(t, line[8]),
		}
		if got != want {
			t.Errorf("%v: got %+v, want %+v", line, got, want)
		}
		// Exact accounting identity: ending = starting + paidIn - takenOut + gains - losses - fees.
		reconstructed := starting + got.PaidIn - got.TakenOut + got.Gains - got.Losses - got.Fees
		if reconstructed != got.Ending {
			t.Errorf("%v: identity broken: %d != %d", line, reconstructed, got.Ending)
		}
		if got.PaidIn < 0 || got.TakenOut < 0 || got.Gains < 0 || got.Losses < 0 || got.Fees < 0 {
			t.Errorf("%v: negative bucket in %+v", line, got)
		}
	}
}

func TestInvestmentReturnNonMisclassification(t *testing.T) {
	gain := AccountEntry{Amount: 50_000, InvestmentReturn: true, Uncategorized: true, IsCharge: true}
	if got := ClassifyEntry(gain); got != EntryReturnGain {
		t.Errorf("InvestmentReturn positive entry = %v, want EntryReturnGain", got)
	}
	loss := AccountEntry{Amount: -12_000, InvestmentReturn: true, Uncategorized: true, IsCharge: true}
	if got := ClassifyEntry(loss); got != EntryReturnLoss {
		t.Errorf("InvestmentReturn negative entry = %v, want EntryReturnLoss", got)
	}
	if _, err := SummarizeReturns(math.MaxInt64, []AccountEntry{{Amount: 1}}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("expected overflow error, got %v", err)
	}
}

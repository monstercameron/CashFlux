// SPDX-License-Identifier: MIT

package txnlinks

import (
	"bufio"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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

// TestTxnLinksMatchTheProvedModel verifies internal/txnlinks against the
// vectors produced by formal/lean/generate/Splits.lean (CashFlux.Splits).
func TestTxnLinksMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "splits.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	scaleRows, refundRows := 0, 0
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
		switch fields[0] {
		case "scale":
			if len(fields) != 5 {
				t.Fatalf("line %d: scale row has %d fields, want 5", lineNo, len(fields))
			}
			scaleRows++
			oldTotal, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: oldTotal: %v", lineNo, err)
			}
			newTotal, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil {
				t.Fatalf("line %d: newTotal: %v", lineNo, err)
			}
			splits := parseCSVInt64(t, fields[3])
			want := parseCSVInt64(t, fields[4])

			in := make([]domain.CategorySplit, len(splits))
			for i, s := range splits {
				in[i] = domain.CategorySplit{CategoryID: fmt.Sprintf("c%d", i), Amount: usd(s)}
			}
			gotSplits := ScaleSplits(in, oldTotal, newTotal)
			got := make([]int64, len(gotSplits))
			var sum int64
			for i, s := range gotSplits {
				got[i] = s.Amount.Amount
				sum += s.Amount.Amount
			}
			if !slices.Equal(got, want) {
				t.Fatalf("line %d: ScaleSplits(%v, %d, %d) = %v, want %v", lineNo, splits, oldTotal, newTotal, got, want)
			}
			if sum != newTotal {
				t.Fatalf("line %d: scaled split sum = %d, want %d", lineNo, sum, newTotal)
			}

		case "refund":
			if len(fields) != 6 {
				t.Fatalf("line %d: refund row has %d fields, want 6", lineNo, len(fields))
			}
			refundRows++
			origAmt, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: original: %v", lineNo, err)
			}
			wantRefunded, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: totalRefunded: %v", lineNo, err)
			}
			wantNetSpend, err := strconv.ParseInt(fields[4], 10, 64)
			if err != nil {
				t.Fatalf("line %d: netSpend: %v", lineNo, err)
			}
			wantNetOriginal, err := strconv.ParseInt(fields[5], 10, 64)
			if err != nil {
				t.Fatalf("line %d: netOriginal: %v", lineNo, err)
			}

			orig := txn("orig", "Shop", origAmt, day(2026, 3, 1))
			txns := []domain.Transaction{orig}
			var links []domain.TxnLink
			if fields[2] != "" {
				for idx, pair := range strings.Split(fields[2], ",") {
					parts := strings.Split(pair, ":")
					if len(parts) != 2 {
						t.Fatalf("line %d: malformed link %q", lineNo, pair)
					}
					refAmt, err := strconv.ParseInt(parts[0], 10, 64)
					if err != nil {
						t.Fatalf("line %d: refAmt: %v", lineNo, err)
					}
					expAmt, err := strconv.ParseInt(parts[1], 10, 64)
					if err != nil {
						t.Fatalf("line %d: expAmt: %v", lineNo, err)
					}
					refID := fmt.Sprintf("r%d", idx)
					txns = append(txns, txn(refID, "Shop", refAmt, day(2026, 3, 5)))
					var linkAmt money.Money
					if expAmt != 0 {
						linkAmt = usd(expAmt)
					}
					links = append(links, domain.TxnLink{
						ID:     fmt.Sprintf("l%d", idx),
						Kind:   domain.TxnLinkRefundPair,
						TxnIDs: []string{"orig", refID},
						Amount: linkAmt,
					})
				}
			}

			// 1. NetAdjustments + NetTransactions parity
			adj := NetAdjustmentsAsOf(txns, links, time.Time{})
			if gotAdj := adj["orig"].Amount; gotAdj != wantRefunded {
				t.Fatalf("line %d: NetAdjustments[orig] = %d, want %d", lineNo, gotAdj, wantRefunded)
			}
			netted := NetTransactionsAsOf(txns, links, time.Time{})
			if gotNetOrig := netted[0].Amount.Amount; gotNetOrig != wantNetOriginal {
				t.Fatalf("line %d: NetTransactions[orig] = %d, want %d", lineNo, gotNetOrig, wantNetOriginal)
			}
			// Zero-sum cash conservation across original + all linked refunds.
			var beforeSum, afterSum big.Int
			for i := range txns {
				beforeSum.Add(&beforeSum, big.NewInt(txns[i].Amount.Amount))
				afterSum.Add(&afterSum, big.NewInt(netted[i].Amount.Amount))
			}
			if beforeSum.Cmp(&afterSum) != 0 {
				t.Fatalf("line %d: cash flow changed from %s to %s", lineNo, beforeSum.String(), afterSum.String())
			}

			// 2. RemainingRefundable parity
			gotRefunded, gotRemaining := RemainingRefundable(orig, txns, links)
			if gotRefunded != wantRefunded || gotRemaining != wantNetSpend {
				t.Fatalf("line %d: RemainingRefundable = (%d, %d), want (%d, %d)",
					lineNo, gotRefunded, gotRemaining, wantRefunded, wantNetSpend)
			}

			// 3. Unlinking all refund links restores exact original spend.
			unlinked := NetTransactionsAsOf(txns, nil, time.Time{})
			if unlinked[0].Amount.Amount != origAmt {
				t.Fatalf("line %d: unlinked original = %d, want %d", lineNo, unlinked[0].Amount.Amount, origAmt)
			}
			uRef, uRem := RemainingRefundable(orig, txns, nil)
			wantOrigSpend := int64(0)
			if origAmt < 0 {
				wantOrigSpend = -origAmt
			}
			if uRef != 0 || uRem != wantOrigSpend {
				t.Fatalf("line %d: unlinked RemainingRefundable = (%d, %d), want (0, %d)",
					lineNo, uRef, uRem, wantOrigSpend)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if scaleRows < 250 || refundRows < 300 {
		t.Fatalf("too few vectors checked: scale=%d refund=%d", scaleRows, refundRows)
	}
}

func TestScaleSplitsMixedSignRoundingBound(t *testing.T) {
	// Mixed-sign reconciled splits: [-51, -51, -51, +53] sum to -100, scaled to -9.
	// Exact shares are [-4.59, -4.59, -4.59, +4.77]. Every scaled share must be
	// within < 1 minor unit of its exact share and sum exactly to -9.
	in := []domain.CategorySplit{
		{CategoryID: "a", Amount: usd(-51)},
		{CategoryID: "b", Amount: usd(-51)},
		{CategoryID: "c", Amount: usd(-51)},
		{CategoryID: "discount", Amount: usd(53)},
	}
	got := ScaleSplits(in, -100, -9)
	var sum int64
	for i, s := range got {
		sum += s.Amount.Amount
		// |got*oldTotal - in*newTotal| < |oldTotal|
		lhs := s.Amount.Amount * (-100)
		rhs := in[i].Amount.Amount * (-9)
		diff := lhs - rhs
		if diff < 0 {
			diff = -diff
		}
		if diff >= 100 {
			t.Fatalf("line %d: scaled %d is >= 1 minor unit from exact (%d * -9 / -100)",
				i, s.Amount.Amount, in[i].Amount.Amount)
		}
	}
	if sum != -9 {
		t.Fatalf("mixed-sign scaled sum = %d, want -9 (got %+v)", sum, got)
	}
	if got[3].Amount.Amount != 4 {
		t.Fatalf("positive discount line = %d, want 4 (not dragged to 3)", got[3].Amount.Amount)
	}
}

func TestRemainingRefundableAndCandidatesOverflowAndDirection(t *testing.T) {
	// Non-expense original cannot be refunded.
	income := txn("inc", "Shop", 10000, day(2026, 3, 1))
	if refunded, rem := RemainingRefundable(income, []domain.Transaction{income}, nil); refunded != 0 || rem != 0 {
		t.Fatalf("RemainingRefundable(income) = (%d, %d), want (0, 0)", refunded, rem)
	}
	zero := txn("zero", "Shop", 0, day(2026, 3, 1))
	if refunded, rem := RemainingRefundable(zero, []domain.Transaction{zero}, nil); refunded != 0 || rem != 0 {
		t.Fatalf("RemainingRefundable(zero) = (%d, %d), want (0, 0)", refunded, rem)
	}

	// Multiple large refunds must never overflow int64 in RemainingRefundable or RefundCandidates.
	bigOrig := txn("big-orig", "Shop", -math.MaxInt64, day(2026, 3, 1))
	bigRef1 := txn("big-r1", "Shop", math.MaxInt64, day(2026, 3, 2))
	bigRef2 := txn("big-r2", "Shop", math.MaxInt64, day(2026, 3, 3))
	extraRef := txn("big-r3", "Shop", 100, day(2026, 3, 4))
	txns := []domain.Transaction{bigOrig, bigRef1, bigRef2, extraRef}
	links := []domain.TxnLink{
		{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"big-orig", "big-r1"}},
		{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"big-orig", "big-r2"}},
	}
	refunded, rem := RemainingRefundable(bigOrig, txns, links)
	if refunded != math.MaxInt64 || rem != 0 {
		t.Fatalf("RemainingRefundable(bigOrig) = (%d, %d), want (%d, 0)", refunded, rem, int64(math.MaxInt64))
	}
	if cands := RefundCandidates(extraRef, txns, links); len(cands) != 0 {
		t.Fatalf("fully-refunded large purchase resurfaced as candidate: %+v", cands)
	}

	// Shared refund across two purchases is capped consistently with NetAdjustments.
	o1 := txn("o1", "Shop", -5000, day(2026, 3, 1))
	o2 := txn("o2", "Shop", -5000, day(2026, 3, 2))
	shared := txn("sr", "Shop", 5000, day(2026, 3, 5))
	sharedLinks := []domain.TxnLink{
		{ID: "s1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"o1", "sr"}},
		{ID: "s2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"o2", "sr"}},
	}
	r2, rem2 := RemainingRefundable(o2, []domain.Transaction{o1, o2, shared}, sharedLinks)
	adj := NetAdjustmentsAsOf([]domain.Transaction{o1, o2, shared}, sharedLinks, time.Time{})
	if r2 != adj["o2"].Amount || rem2 != 5000 {
		t.Fatalf("RemainingRefundable(o2) = (%d, %d), adj[o2]=%d; want (0, 5000)", r2, rem2, adj["o2"].Amount)
	}
}

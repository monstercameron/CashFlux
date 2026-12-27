// SPDX-License-Identifier: MIT

package reports_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// TestKeptPartsMatchTheProvedModel compares reports.API.Page's Parts breakdown
// (including cross-currency transfers, missing exchange rates, excluded sides,
// same-place transfers, and flow-end splitting) against the Lean model in
// formal/lean/CashFlux/Kept.lean via formal/lean/vectors/kept.tsv.
func TestKeptPartsMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "formal", "lean", "vectors", "kept.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 100 {
		t.Fatalf("kept.tsv has only %d lines, want >= 100", len(lines))
	}

	currencies := []string{"USD", "EUR", "GBP", "JPY"}
	placeTypes := []domain.AccountType{
		domain.TypeChecking,
		domain.TypeCreditCard,
		domain.TypeSavings,
		domain.TypeVehicle,
	}

	// Build two accounts per (place, currency) so even same-place same-currency
	// transfers always connect two distinct accounts.
	var baseAccounts []domain.Account
	for p, kind := range placeTypes {
		for c, cur := range currencies {
			for _, side := range []string{"a", "b"} {
				id := fmt.Sprintf("p%dc%d-%s", p, c, side)
				a := domain.Account{
					ID:             id,
					Name:           id,
					Class:          kind.Class(),
					Type:           kind,
					Currency:       cur,
					OpeningBalance: money.New(900000, cur),
				}
				if a.IsLiability() {
					a.LiabilitySign = domain.LiabilityNegativeOwed
					a.OpeningBalance.Amount = -50000
				}
				baseAccounts = append(baseAccounts, a)
			}
		}
	}

	eurRate, err := money.NewRate(108, 100)
	if err != nil {
		t.Fatal(err)
	}
	gbpRate, err := money.NewRate(127, 100)
	if err != nil {
		t.Fatal(err)
	}
	fx := map[string]money.Rate{
		"EUR": eurRate,
		"GBP": gbpRate,
	}

	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(fields) != 32 {
			t.Fatalf("kept.tsv line %d has %d fields, want 32", idx+1, len(fields))
		}
		v := make([]int64, 32)
		for j, s := range fields {
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("kept.tsv line %d field %d: %v", idx+1, j, err)
			}
		}

		f := kerneltest.New(t)
		do(t, f, func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: fx})
		})
		api := reports.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Accounts, baseAccounts...)

		// Seed an earlier transaction so the household is non-empty and March is active.
		txs := []domain.Transaction{
			{ID: "early", AccountID: "p0c0-a", Date: on(1, 5), Payee: "early", Amount: usd(100), Reviewed: true},
		}

		// 3 booked entries (cols 0..8)
		for i := range 3 {
			pl, curIdx, amt := int(v[3*i]), int(v[3*i+1]), v[3*i+2]
			if amt == 0 {
				continue
			}
			accID := fmt.Sprintf("p%dc%d-a", pl, curIdx)
			txs = append(txs, domain.Transaction{
				ID:        fmt.Sprintf("e-%d-%d", idx, i),
				AccountID: accID,
				Date:      on(3, 2+i),
				Payee:     fmt.Sprintf("entry-%d", i),
				Amount:    money.New(amt, currencies[curIdx]),
				Reviewed:  true,
			})
		}

		// 2 transfers (cols 9..24)
		for i := range 2 {
			off := 9 + 8*i
			fp, fc, fa, fcnt := int(v[off]), int(v[off+1]), v[off+2], v[off+3]
			tp, tc, ta, tcnt := int(v[off+4]), int(v[off+5]), v[off+6], v[off+7]
			fromID := fmt.Sprintf("p%dc%d-a", fp, fc)
			toID := fmt.Sprintf("p%dc%d-b", tp, tc)
			grp := fmt.Sprintf("tr-%d-%d", idx, i)
			outLeg := domain.Transaction{
				ID:                 grp + "-out",
				AccountID:          fromID,
				Date:               on(3, 6+i),
				Payee:              grp,
				Amount:             money.New(-fa, currencies[fc]),
				TransferAccountID:  toID,
				TransferGroupID:    grp,
				ExcludeFromReports: fcnt == 0,
				Reviewed:           true,
			}
			inLeg := domain.Transaction{
				ID:                 grp + "-in",
				AccountID:          toID,
				Date:               on(3, 6+i),
				Payee:              grp,
				Amount:             money.New(ta, currencies[tc]),
				TransferAccountID:  fromID,
				TransferGroupID:    grp,
				ExcludeFromReports: tcnt == 0,
				Reviewed:           true,
			}
			txs = append(txs, outLeg, inLeg)
		}

		kerneltest.Seed(t, f, kernel.Transactions, txs...)
		p := page(t, api, march)
		if p.Parts == nil {
			t.Fatalf("line %d: nil Parts", idx+1)
		}

		wantKept, wantDebts, wantSaved, wantThings, wantLeft := v[25], v[26], v[27], v[28], v[29]
		wantMissing, wantDivides := v[30] == 1, v[31] == 1

		if p.Kept.Amount != wantKept {
			t.Fatalf("line %d: Kept = %d, want %d", idx+1, p.Kept.Amount, wantKept)
		}
		if p.Parts.Debts.Amount != wantDebts ||
			p.Parts.Saved.Amount != wantSaved ||
			p.Parts.Things.Amount != wantThings ||
			p.Parts.Left.Amount != wantLeft {
			t.Fatalf("line %d: Parts = (debts=%d saved=%d things=%d left=%d), want (%d %d %d %d)",
				idx+1,
				p.Parts.Debts.Amount, p.Parts.Saved.Amount, p.Parts.Things.Amount, p.Parts.Left.Amount,
				wantDebts, wantSaved, wantThings, wantLeft)
		}
		gotMissing := len(p.Parts.Missing) > 0
		if gotMissing != wantMissing {
			t.Fatalf("line %d: Missing = %v (want hasMissing=%v)", idx+1, p.Parts.Missing, wantMissing)
		}
		if p.Parts.Debts.Amount+p.Parts.Saved.Amount+p.Parts.Things.Amount+p.Parts.Left.Amount != p.Kept.Amount {
			t.Fatalf("line %d: parts do not sum to Kept (%d)", idx+1, p.Kept.Amount)
		}
		if wantKept > 0 {
			hasKeptLine := false
			hasSplitEnd := false
			for _, ln := range p.Flow.To {
				switch ln.Kind {
				case reports.KeptMoney:
					hasKeptLine = true
				case reports.ToDebts, reports.ToSavings, reports.ToThings, reports.ToAccounts:
					hasSplitEnd = true
				}
			}
			if wantDivides && (!hasSplitEnd || hasKeptLine) {
				t.Fatalf("line %d: expected divided flow ends, got %+v", idx+1, p.Flow.To)
			}
			if !wantDivides && (hasSplitEnd || !hasKeptLine) {
				t.Fatalf("line %d: expected single KeptMoney flow end, got %+v", idx+1, p.Flow.To)
			}
		}
	}
}

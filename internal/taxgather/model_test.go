// SPDX-License-Identifier: MIT

package taxgather

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func scheduleCVectors(t *testing.T) [][]string {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "schedule-c.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows [][]string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		rows = append(rows, strings.Split(sc.Text(), "\t"))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 1000 {
		t.Fatalf("schedule-c.tsv has only %d rows", len(rows))
	}
	return rows
}

func parseI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt(%q): %v", s, err)
	}
	return v
}

func canonicalGatherCategories() []domain.Category {
	var cats []domain.Category
	for _, ded := range []bool{false, true} {
		for _, char := range []bool{false, true} {
			for _, intr := range []bool{false, true} {
				name := "Supplies"
				switch {
				case char && intr:
					name = "Charitable Interest"
				case char:
					name = "Charitable Giving"
				case intr:
					name = "Mortgage Interest"
				}
				cats = append(cats, domain.Category{
					ID:         gatherCatID(ded, char, intr),
					Name:       name,
					Deductible: ded,
				})
			}
		}
	}
	return cats
}

func gatherCatID(ded, char, intr bool) string {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	return fmt.Sprintf("cat-%d-%d-%d", b(ded), b(char), b(intr))
}

func TestTaxGatherAndNetIncomeMatchTheProvedModel(t *testing.T) {
	rows := scheduleCVectors(t)
	cats := canonicalGatherCategories()
	start, end, err := YearBounds(2026)
	if err != nil {
		t.Fatal(err)
	}
	inDay := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)
	usdRates := currency.Rates{Base: "USD"}

	var gatherCount int
	for lineNum, fields := range rows {
		if fields[0] != "gather" {
			continue
		}
		if len(fields) != 11 {
			t.Fatalf("line %d: gather has %d fields, want 11", lineNum+1, len(fields))
		}
		gatherCount++
		wantGross := parseI64(t, fields[2])
		wantDed := parseI64(t, fields[3])
		wantNet := parseI64(t, fields[4])
		wantCharCount := int(parseI64(t, fields[5]))
		wantCharTotal := parseI64(t, fields[6])
		wantIntCount := int(parseI64(t, fields[7]))
		wantIntTotal := parseI64(t, fields[8])
		wantGapCount := int(parseI64(t, fields[9]))
		wantGapTotal := parseI64(t, fields[10])

		var txns []domain.Transaction
		if fields[1] != "" {
			for i, raw := range strings.Split(fields[1], ",") {
				parts := strings.Split(raw, ":")
				if len(parts) != 6 {
					t.Fatalf("line %d entry %d: bad encoding %q", lineNum+1, i, raw)
				}
				kind := int(parseI64(t, parts[0]))
				amount := parseI64(t, parts[1])
				ded := parts[2] == "1"
				char := parts[3] == "1"
				intr := parts[4] == "1"
				rcpt := parts[5] == "1"

				tx := domain.Transaction{
					ID:         fmt.Sprintf("t%d", i),
					Payee:      fmt.Sprintf("P%d", i),
					CategoryID: gatherCatID(ded, char, intr),
					Date:       inDay,
					Amount:     money.New(amount, "USD"),
				}
				if rcpt {
					tx.Attachments = []domain.AttachmentRef{{ArtifactID: "r1"}}
				}
				switch kind {
				case 0, 1:
					// Reportable income or expense inside [start, end).
				case 2:
					tx.TransferAccountID = "savings"
				case 3:
					tx.ExcludeFromReports = true
				case 4:
					tx.BalanceCheckpointAt = inDay
				case 5:
					tx.Date = end
				default:
					t.Fatalf("line %d: unknown kind %d", lineNum+1, kind)
				}
				txns = append(txns, tx)
			}
		}

		ni, err := NetIncomeWithLinks(NetIncomeInput{
			Transactions: txns,
			Categories:   cats,
			Year:         2026,
			From:         start,
			To:           end,
			Rates:        usdRates,
		})
		if err != nil {
			t.Fatalf("line %d: NetIncomeWithLinks err = %v", lineNum+1, err)
		}
		if ni.IncomeMinor != wantGross || ni.DeductibleMinor != wantDed || ni.NetMinor != wantNet {
			t.Fatalf("line %d: NetIncome = (inc=%d, ded=%d, net=%d); model says (%d, %d, %d)",
				lineNum+1, ni.IncomeMinor, ni.DeductibleMinor, ni.NetMinor, wantGross, wantDed, wantNet)
		}
		if ni.IncomeMinor-ni.DeductibleMinor != ni.NetMinor {
			t.Fatalf("line %d: net conservation failed: %d - %d != %d",
				lineNum+1, ni.IncomeMinor, ni.DeductibleMinor, ni.NetMinor)
		}
		if ni.IncomeMinor < 0 || ni.DeductibleMinor < 0 {
			t.Fatalf("line %d: negative income or deduction: %+v", lineNum+1, ni)
		}

		got, err := GatherWithLinks(txns, cats, nil, 2026, start, end, usdRates)
		if err != nil {
			t.Fatalf("line %d: GatherWithLinks err = %v", lineNum+1, err)
		}
		if got.Deductible.Total != wantDed {
			t.Fatalf("line %d: Gather Deductible.Total = %d, model says %d",
				lineNum+1, got.Deductible.Total, wantDed)
		}
		var dedRowSum int64
		for _, r := range got.Deductible.Rows {
			if r.Amount <= 0 {
				t.Fatalf("line %d: non-positive deductible row %+v", lineNum+1, r)
			}
			dedRowSum += r.Amount
		}
		if dedRowSum != got.Deductible.Total {
			t.Fatalf("line %d: deductible row sum %d != Total %d", lineNum+1, dedRowSum, got.Deductible.Total)
		}
		if got.Charitable.Count != wantCharCount || got.Charitable.Total != wantCharTotal {
			t.Fatalf("line %d: Charitable = %+v, model says (%d, %d)",
				lineNum+1, got.Charitable, wantCharCount, wantCharTotal)
		}
		if got.InterestPaid.Count != wantIntCount || got.InterestPaid.Total != wantIntTotal {
			t.Fatalf("line %d: InterestPaid = %+v, model says (%d, %d)",
				lineNum+1, got.InterestPaid, wantIntCount, wantIntTotal)
		}
		var gapSum int64
		for _, g := range got.Gaps {
			gapSum += g.Amount
		}
		if len(got.Gaps) != wantGapCount || gapSum != wantGapTotal {
			t.Fatalf("line %d: Gaps = (%d, %d), model says (%d, %d)",
				lineNum+1, len(got.Gaps), gapSum, wantGapCount, wantGapTotal)
		}
		if gapSum > got.Deductible.Total+got.Charitable.Total {
			t.Fatalf("line %d: gap union bound violated: %d > %d + %d",
				lineNum+1, gapSum, got.Deductible.Total, got.Charitable.Total)
		}
	}

	if gatherCount < 350 {
		t.Fatalf("too few gather vectors exercised: %d", gatherCount)
	}
}

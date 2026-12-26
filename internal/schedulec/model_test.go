// SPDX-License-Identifier: MIT

package schedulec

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

// lineKeyForIndex maps the Lean model's 1..23 key index to the real Schedule C key string.
// 0 maps to "" (unassigned) and >23 maps to an unknown code ("99z") that also lands unassigned.
func lineKeyForIndex(idx int) string {
	if idx == 0 {
		return ""
	}
	if idx < 1 || idx > len(lines) {
		return "99z"
	}
	return lines[idx-1].Key
}

// slotCodeForYear maps a Lean form slot (1..23) in year to its expected Schedule C form code.
func slotCodeForYear(slot, year int) string {
	return code(lines[slot-1].Key, year)
}

func TestScheduleCMatchesTheProvedModel(t *testing.T) {
	rows := scheduleCVectors(t)
	var schedCount, rateCount, seTaxCount int
	usdRates := currency.Rates{Base: "USD"}

	for lineNum, fields := range rows {
		switch fields[0] {
		case "schedc":
			if len(fields) != 7 {
				t.Fatalf("line %d: schedc has %d fields, want 7", lineNum+1, len(fields))
			}
			schedCount++
			year := int(parseI64(t, fields[1]))
			wantClassified := parseI64(t, fields[3])
			wantUnassigned := parseI64(t, fields[4])
			wantTotalDed := parseI64(t, fields[5])

			from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
			to := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC)
			inDay := time.Date(year, time.June, 15, 0, 0, 0, 0, time.UTC)

			var cats []domain.Category
			var txns []domain.Transaction
			if fields[2] != "" {
				for i, raw := range strings.Split(fields[2], ",") {
					parts := strings.Split(raw, ":")
					if len(parts) != 4 {
						t.Fatalf("line %d entry %d: bad encoding %q", lineNum+1, i, raw)
					}
					kind := int(parseI64(t, parts[0]))
					amount := parseI64(t, parts[1])
					ded := parts[2] == "1"
					lineIdx := int(parseI64(t, parts[3]))

					catID := fmt.Sprintf("c%d", i)
					cats = append(cats, domain.Category{
						ID:         catID,
						Name:       catID,
						Deductible: ded,
						TaxLine:    domain.TaxLine(lineKeyForIndex(lineIdx)),
					})
					tx := domain.Transaction{
						ID:         fmt.Sprintf("t%d", i),
						CategoryID: catID,
						Date:       inDay,
						Amount:     money.New(amount, "USD"),
					}
					switch kind {
					case 0, 1:
						// Reportable income or expense inside [from, to).
					case 2:
						tx.TransferAccountID = "savings"
					case 3:
						tx.ExcludeFromReports = true
					case 4:
						tx.BalanceCheckpointAt = inDay
					case 5:
						tx.Date = to
					default:
						t.Fatalf("line %d: unknown kind %d", lineNum+1, kind)
					}
					txns = append(txns, tx)
				}
			}

			got, err := Group(Input{
				Transactions: txns,
				Categories:   cats,
				From:         from,
				To:           to,
				Rates:        usdRates,
			})
			if err != nil {
				t.Fatalf("line %d: Group err = %v", lineNum+1, err)
			}
			if got.Year != year {
				t.Fatalf("line %d: Year = %d, want %d", lineNum+1, got.Year, year)
			}
			if got.Total != wantClassified || got.UnassignedMinor != wantUnassigned {
				t.Fatalf("line %d: got (Total=%d, Unassigned=%d), model says (%d, %d)",
					lineNum+1, got.Total, got.UnassignedMinor, wantClassified, wantUnassigned)
			}
			if got.Total+got.UnassignedMinor != wantTotalDed {
				t.Fatalf("line %d: conservation failed: %d + %d != %d",
					lineNum+1, got.Total, got.UnassignedMinor, wantTotalDed)
			}
			if got.Total < 0 || got.UnassignedMinor < 0 {
				t.Fatalf("line %d: negative deductible total: %+v", lineNum+1, got)
			}
			if got.UnassignedMinor == 0 && len(got.UnassignedIDs) != 0 {
				t.Fatalf("line %d: zero unassigned amount kept UnassignedIDs=%v", lineNum+1, got.UnassignedIDs)
			}

			type wantRow struct {
				code string
				amt  int64
			}
			var wantRows []wantRow
			if fields[6] != "" {
				for _, pair := range strings.Split(fields[6], ",") {
					kv := strings.Split(pair, ":")
					if len(kv) != 2 {
						t.Fatalf("line %d: bad line pair %q", lineNum+1, pair)
					}
					slot := int(parseI64(t, kv[0]))
					wantRows = append(wantRows, wantRow{
						code: slotCodeForYear(slot, year),
						amt:  parseI64(t, kv[1]),
					})
				}
			}
			if len(got.Rows) != len(wantRows) {
				t.Fatalf("line %d: len(Rows) = %d, model says %d (%+v vs %+v)",
					lineNum+1, len(got.Rows), len(wantRows), got.Rows, wantRows)
			}
			var rowSum int64
			for i, wr := range wantRows {
				if got.Rows[i].Line.Code != wr.code || got.Rows[i].AmountMinor != wr.amt {
					t.Fatalf("line %d row %d: got (%s, %d), model says (%s, %d)",
						lineNum+1, i, got.Rows[i].Line.Code, got.Rows[i].AmountMinor, wr.code, wr.amt)
				}
				if got.Rows[i].AmountMinor < 0 {
					t.Fatalf("line %d row %d: negative line amount %d", lineNum+1, i, got.Rows[i].AmountMinor)
				}
				rowSum += got.Rows[i].AmountMinor
			}
			if rowSum != got.Total {
				t.Fatalf("line %d: row sum %d != Total %d", lineNum+1, rowSum, got.Total)
			}

		case "rate":
			if len(fields) != 6 {
				t.Fatalf("line %d: rate has %d fields, want 6", lineNum+1, len(fields))
			}
			rateCount++
			amount := parseI64(t, fields[1])
			num := parseI64(t, fields[2])
			den := parseI64(t, fields[3])
			wantShare := parseI64(t, fields[4])
			wantMeals := parseI64(t, fields[5])

			gotShare, err := money.MulDiv(amount, num, den, money.RoundHalfAwayFromZero)
			if err != nil || gotShare != wantShare {
				t.Fatalf("line %d: MulDiv(%d, %d, %d) = %d, %v; model says %d",
					lineNum+1, amount, num, den, gotShare, err, wantShare)
			}
			gotMeals, err := money.MulDiv(amount, 50, 100, money.RoundHalfAwayFromZero)
			if err != nil || gotMeals != wantMeals {
				t.Fatalf("line %d: 50%% meals of %d = %d, %v; model says %d",
					lineNum+1, amount, gotMeals, err, wantMeals)
			}

		case "setax":
			if len(fields) != 4 {
				t.Fatalf("line %d: setax has %d fields, want 4", lineNum+1, len(fields))
			}
			seTaxCount++
			net := parseI64(t, fields[1])
			wantBase := parseI64(t, fields[2])
			wantTax := parseI64(t, fields[3])

			var gotBase int64
			if net > 0 {
				var err error
				gotBase, err = money.MulDiv(net, 9235, 10000, money.RoundHalfAwayFromZero)
				if err != nil {
					t.Fatalf("line %d: seTaxBase(%d) err = %v", lineNum+1, net, err)
				}
			}
			gotTax, err := money.MulDiv(gotBase, 153, 1000, money.RoundHalfAwayFromZero)
			if err != nil {
				t.Fatalf("line %d: seTax(%d) err = %v", lineNum+1, net, err)
			}
			if gotBase != wantBase || gotTax != wantTax {
				t.Fatalf("line %d: setax(%d) = (%d, %d); model says (%d, %d)",
					lineNum+1, net, gotBase, gotTax, wantBase, wantTax)
			}
		}
	}

	if schedCount < 350 || rateCount < 300 || seTaxCount < 250 {
		t.Fatalf("too few vectors exercised: schedc=%d rate=%d setax=%d", schedCount, rateCount, seTaxCount)
	}
}

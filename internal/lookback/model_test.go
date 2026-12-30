// SPDX-License-Identifier: MIT

package lookback

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLookbackMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "lookback.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	counts := map[string]int{}
	lineNo := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "0":
			checkFlowAndRowsVector(t, lineNo, fields)
		case "1":
			checkSharesVector(t, lineNo, fields)
		case "2":
			checkOutOfVector(t, lineNo, fields)
		case "3":
			checkLargestVector(t, lineNo, fields)
		case "4":
			checkChangesVector(t, lineNo, fields)
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
		counts[fields[0]]++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		kind string
		min  int
	}{{"0", 100}, {"1", 100}, {"2", 100}, {"3", 100}, {"4", 100}} {
		if counts[want.kind] < want.min {
			t.Fatalf("kind %s checked only %d vectors, want >= %d", want.kind, counts[want.kind], want.min)
		}
	}
}

func parseI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func parseInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func parseCSVStrings(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func parseCSVInt64(t *testing.T, s string) []int64 {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = parseI64(t, p)
	}
	return out
}

func parseRowStr(t *testing.T, s string) Row {
	t.Helper()
	p := strings.Split(s, ":")
	if len(p) != 4 {
		t.Fatalf("bad row %q", s)
	}
	cur := "USD"
	if p[1] != "" {
		cur = p[1]
	}
	return Row{
		Key:    p[0],
		NoRate: p[1],
		Amount: money.New(parseI64(t, p[2]), cur),
		Count:  parseInt(t, p[3]),
	}
}

func parseRowsStr(t *testing.T, s string) []Row {
	t.Helper()
	if s == "" {
		return nil
	}
	items := strings.Split(s, ";")
	out := make([]Row, len(items))
	for i, item := range items {
		out[i] = parseRowStr(t, item)
	}
	return out
}

func parseChangeStr(t *testing.T, s string) Change {
	t.Helper()
	p := strings.Split(s, ":")
	if len(p) != 7 {
		t.Fatalf("bad change %q", s)
	}
	cur := "USD"
	if p[1] != "" {
		cur = p[1]
	}
	return Change{
		Row: Row{
			Key:    p[0],
			NoRate: p[1],
			Amount: money.New(parseI64(t, p[2]), cur),
			Count:  parseInt(t, p[3]),
		},
		Before: money.New(parseI64(t, p[4]), cur),
		Change: money.New(parseI64(t, p[5]), cur),
		New:    p[6] == "1",
	}
}

func checkFlowAndRowsVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 16 {
		t.Fatalf("line %d: kind 0 has %d fields, want 16", lineNo, len(fields))
	}
	var txns []domain.Transaction
	partLookup := map[string][]Part{}
	if fields[1] != "" {
		entries := strings.Split(fields[1], ";")
		for idx, raw := range entries {
			p := strings.Split(raw, ":")
			if len(p) != 6 {
				t.Fatalf("line %d: bad entry %q", lineNo, raw)
			}
			kind, ownAmt, cur := p[0], parseI64(t, p[1]), p[4]
			txnID := "t" + strconv.Itoa(idx)
			txn := domain.Transaction{
				ID:        txnID,
				AccountID: "checking",
				Date:      on("2026-12-10"),
				Amount:    money.New(ownAmt, cur),
			}
			switch kind {
			case "N":
				txn.ExcludeFromReports = true
			case "M":
				txn.TransferAccountID = "savings"
			case "S":
				if ownAmt > 0 {
					txn.MoneyBack = true
				}
			}
			lineItems := strings.Split(p[5], "|")
			if len(lineItems) == 1 {
				amtParts := strings.SplitN(lineItems[0], "=", 2)
				catKey := txnID + "#0"
				txn.CategoryID = catKey
				partLookup[catKey] = parsePartsSpec(t, amtParts[1])
			} else {
				splits := make([]domain.CategorySplit, len(lineItems))
				for li, item := range lineItems {
					amtParts := strings.SplitN(item, "=", 2)
					catKey := txnID + "#" + strconv.Itoa(li)
					splits[li] = domain.CategorySplit{
						CategoryID: catKey,
						Amount:     money.New(parseI64(t, amtParts[0]), cur),
					}
					partLookup[catKey] = parsePartsSpec(t, amtParts[1])
				}
				txn.Splits = splits
			}
			txns = append(txns, txn)
		}
	}
	testRates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	b, err := New(txns, nil, testRates, on("2026-12-22"), Asked{})
	if err != nil {
		t.Fatalf("line %d: New: %v", lineNo, err)
	}
	p := Month(on("2026-12-01"))
	gotFlow, err := b.Flow(p)
	if err != nil {
		t.Fatalf("line %d: Flow: %v", lineNo, err)
	}
	wantIn := Sum{Amount: usd(parseI64(t, fields[2])), Count: parseInt(t, fields[3]), NoRate: parseCSVStrings(fields[4]), Entries: parseInt(t, fields[13])}
	wantOut := Sum{Amount: usd(parseI64(t, fields[5])), Count: parseInt(t, fields[6]), NoRate: parseCSVStrings(fields[7]), Entries: parseInt(t, fields[14])}
	wantKept := Sum{Amount: usd(parseI64(t, fields[8])), Count: parseInt(t, fields[9]), NoRate: parseCSVStrings(fields[10]), Entries: parseInt(t, fields[15])}
	if !equalSum(gotFlow.In, wantIn) || !equalSum(gotFlow.Out, wantOut) || !equalSum(gotFlow.Kept, wantKept) {
		t.Fatalf("line %d: Flow = %+v, want In=%+v Out=%+v Kept=%+v", lineNo, gotFlow, wantIn, wantOut, wantKept)
	}
	by := func(_ domain.Transaction, ln counted.Line) []Part {
		return partLookup[ln.CategoryID]
	}
	gotOutRows, err := b.Rows(p, Out, by)
	if err != nil {
		t.Fatalf("line %d: Rows(Out): %v", lineNo, err)
	}
	wantOutRows := parseRowsStr(t, fields[11])
	if !slices.Equal(gotOutRows, wantOutRows) {
		t.Fatalf("line %d: Rows(Out) = %+v, want %+v", lineNo, gotOutRows, wantOutRows)
	}
	gotInRows, err := b.Rows(p, In, by)
	if err != nil {
		t.Fatalf("line %d: Rows(In): %v", lineNo, err)
	}
	wantInRows := parseRowsStr(t, fields[12])
	if !slices.Equal(gotInRows, wantInRows) {
		t.Fatalf("line %d: Rows(In) = %+v, want %+v", lineNo, gotInRows, wantInRows)
	}
}

func parsePartsSpec(t *testing.T, s string) []Part {
	t.Helper()
	items := strings.Split(s, "+")
	out := make([]Part, len(items))
	for i, item := range items {
		kw := strings.SplitN(item, "*", 2)
		if len(kw) != 2 {
			t.Fatalf("bad part %q", item)
		}
		out[i] = Part{Key: kw[0], Weight: parseI64(t, kw[1])}
	}
	return out
}

func equalSum(a, b Sum) bool {
	return a.Amount == b.Amount && a.Count == b.Count && a.Entries == b.Entries && slices.Equal(a.NoRate, b.NoRate)
}

func checkSharesVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 4 {
		t.Fatalf("line %d: kind 1 has %d fields, want 4", lineNo, len(fields))
	}
	rs := parseRowsStr(t, fields[1])
	whole := parseI64(t, fields[2])
	got, err := Shares(rs, whole)
	if err != nil {
		t.Fatalf("line %d: Shares: %v", lineNo, err)
	}
	if fields[3] == "-" {
		if got != nil {
			t.Fatalf("line %d: Shares = %v, want nil", lineNo, got)
		}
		return
	}
	want := parseCSVInt64(t, fields[3])
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: Shares = %v, want %v", lineNo, got, want)
	}
}

func checkOutOfVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 5 {
		t.Fatalf("line %d: kind 2 has %d fields, want 5", lineNo, len(fields))
	}
	whole := parseI64(t, fields[1])
	total := parseI64(t, fields[2])
	parts := parseCSVInt64(t, fields[3])
	want := parseCSVInt64(t, fields[4])
	got, err := OutOf(whole, total, parts)
	if err != nil {
		t.Fatalf("line %d: OutOf: %v", lineNo, err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: OutOf(%d, %d, %v) = %v, want %v", lineNo, whole, total, parts, got, want)
	}
}

func checkLargestVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 5 {
		t.Fatalf("line %d: kind 3 has %d fields, want 5", lineNo, len(fields))
	}
	most := parseInt(t, fields[1])
	rs := parseRowsStr(t, fields[2])
	wantKept := parseRowsStr(t, fields[3])
	gotKept, gotRest, err := Largest(rs, most)
	if err != nil {
		t.Fatalf("line %d: Largest: %v", lineNo, err)
	}
	if !slices.Equal(gotKept, wantKept) {
		t.Fatalf("line %d: Largest kept = %+v, want %+v", lineNo, gotKept, wantKept)
	}
	if fields[4] == "-" {
		if gotRest != nil {
			t.Fatalf("line %d: Largest rest = %+v, want nil", lineNo, *gotRest)
		}
		return
	}
	wantRest := parseRowStr(t, fields[4])
	if gotRest == nil || *gotRest != wantRest {
		t.Fatalf("line %d: Largest rest = %+v, want %+v", lineNo, gotRest, wantRest)
	}
}

func checkChangesVector(t *testing.T, lineNo int, fields []string) {
	t.Helper()
	if len(fields) != 6 {
		t.Fatalf("line %d: kind 4 has %d fields, want 6", lineNo, len(fields))
	}
	now := parseRowsStr(t, fields[1])
	before := parseRowsStr(t, fields[2])
	got, err := Changes(now, before)
	if err != nil {
		t.Fatalf("line %d: Changes: %v", lineNo, err)
	}
	var want []Change
	if fields[3] != "" {
		for _, item := range strings.Split(fields[3], ";") {
			want = append(want, parseChangeStr(t, item))
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: Changes = %+v, want %+v", lineNo, got, want)
	}
	for _, dir := range []struct {
		fell bool
		raw  string
	}{{false, fields[4]}, {true, fields[5]}} {
		gotBest, ok := MostChanged(got, dir.fell)
		if dir.raw == "-" {
			if ok {
				t.Fatalf("line %d: MostChanged(fell=%v) = %+v, want none", lineNo, dir.fell, gotBest)
			}
			continue
		}
		wantBest := parseChangeStr(t, dir.raw)
		if !ok || gotBest != wantBest {
			t.Fatalf("line %d: MostChanged(fell=%v) = (%+v, %v), want (%+v, true)", lineNo, dir.fell, gotBest, ok, wantBest)
		}
	}
}

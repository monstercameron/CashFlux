// SPDX-License-Identifier: MIT

package reports

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReportsCoreMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "reports_core.tsv"))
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
			checkAllocPer100Vector(t, lineNo, fields)
		case "1":
			checkPer100Vector(t, lineNo, fields)
		case "2":
			checkEstimateRunwayVector(t, lineNo, fields)
		case "3":
			checkMonthlyAvgVector(t, lineNo, fields)
		case "4":
			checkInvestPerfVector(t, lineNo, fields)
		case "5":
			checkCostOfMoneyVector(t, lineNo, fields)
		case "6":
			checkDeductibleVector(t, lineNo, fields)
		case "7":
			checkYearTaxVector(t, lineNo, fields)
		case "8":
			checkRollUpVector(t, lineNo, fields)
		case "9":
			checkTrimTargetsVector(t, lineNo, fields)
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
		counts[fields[0]]++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for k := 0; k <= 9; k++ {
		ks := strconv.Itoa(k)
		if counts[ks] < 70 {
			t.Fatalf("kind %s checked only %d vectors, want >= 70", ks, counts[ks])
		}
	}
}

func rcI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func rcInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func rcPer100Row(t *testing.T, s string) Per100Row {
	t.Helper()
	p := strings.Split(s, ":")
	if len(p) != 4 {
		t.Fatalf("bad Per100Row %q", s)
	}
	return Per100Row{
		CategoryID:  p[0],
		AmountMinor: rcI64(t, p[1]),
		Per100:      rcI64(t, p[2]),
		Tenths:      rcI64(t, p[3]),
	}
}

func rcPer100Rows(t *testing.T, s string) []Per100Row {
	t.Helper()
	if s == "" {
		return nil
	}
	items := strings.Split(s, ";")
	out := make([]Per100Row, len(items))
	for i, item := range items {
		out[i] = rcPer100Row(t, item)
	}
	return out
}

func rcCatSpends(t *testing.T, s string) []CategorySpend {
	t.Helper()
	if s == "" {
		return nil
	}
	items := strings.Split(s, ";")
	out := make([]CategorySpend, len(items))
	for i, item := range items {
		p := strings.Split(item, ":")
		out[i] = CategorySpend{CategoryID: p[0], Amount: rcI64(t, p[1])}
	}
	return out
}

var rcRates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}

func checkAllocPer100Vector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	rows := rcCatSpends(t, f[1])
	inc, exp, n, dec := rcI64(t, f[2]), rcI64(t, f[3]), rcInt(t, f[4]), rcInt(t, f[5])
	gotCats, gotSav, gotHas, err := AllocatePer100Checked(rows, inc, exp, n, dec)
	if err != nil {
		t.Fatalf("line %d: AllocatePer100Checked: %v", lineNo, err)
	}
	wantCats := rcPer100Rows(t, f[6])
	wantHas := f[7] == "1"
	wantSav := rcPer100Row(t, f[8])
	if !slices.Equal(gotCats, wantCats) || gotHas != wantHas || gotSav != wantSav {
		t.Fatalf("line %d: AllocatePer100Checked = (%+v, %+v, %v), want (%+v, %+v, %v)",
			lineNo, gotCats, gotSav, gotHas, wantCats, wantSav, wantHas)
	}
}

func checkPer100Vector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	rows := rcCatSpends(t, f[1])
	inc, exp, n := rcI64(t, f[2]), rcI64(t, f[3]), rcInt(t, f[4])
	got, err := Per100Checked(rows, inc, n)
	if err != nil {
		t.Fatalf("line %d: Per100Checked: %v", lineNo, err)
	}
	want := rcPer100Rows(t, f[5])
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: Per100Checked = %+v, want %+v", lineNo, got, want)
	}
	gotW, gotT, gotOK, err := PositiveSavingsPer100(inc, exp)
	if err != nil {
		t.Fatalf("line %d: PositiveSavingsPer100: %v", lineNo, err)
	}
	wantOK, wantW, wantT := f[6] == "1", rcI64(t, f[7]), rcI64(t, f[8])
	if gotOK != wantOK || gotW != wantW || gotT != wantT {
		t.Fatalf("line %d: PositiveSavingsPer100(%d, %d) = (%d, %d, %v), want (%d, %d, %v)",
			lineNo, inc, exp, gotW, gotT, gotOK, wantW, wantT, wantOK)
	}
}

func checkEstimateRunwayVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	bal, burn := rcI64(t, f[1]), rcI64(t, f[2])
	got := EstimateRunway(bal, burn)
	want := Runway{Months: rcI64(t, f[3]), Days: rcInt(t, f[4]), Sustainable: f[5] == "1"}
	if got != want {
		t.Fatalf("line %d: EstimateRunway(%d, %d) = %+v, want %+v", lineNo, bal, burn, got, want)
	}
}

func checkMonthlyAvgVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	var flows []PeriodFlow
	if f[1] != "" {
		for _, item := range strings.Split(f[1], ";") {
			p := strings.Split(item, ":")
			flows = append(flows, PeriodFlow{Income: rcI64(t, p[0]), Expense: rcI64(t, p[1])})
		}
	}
	gotI, gotE, gotAct, err := MonthlyAveragesChecked(flows)
	if err != nil {
		t.Fatalf("line %d: MonthlyAveragesChecked: %v", lineNo, err)
	}
	wantI, wantE, wantAct := rcI64(t, f[2]), rcI64(t, f[3]), rcInt(t, f[4])
	if gotI != wantI || gotE != wantE || gotAct != wantAct {
		t.Fatalf("line %d: MonthlyAveragesChecked = (%d, %d, %d), want (%d, %d, %d)",
			lineNo, gotI, gotE, gotAct, wantI, wantE, wantAct)
	}
}

func checkInvestPerfVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	acct := domain.Account{
		ID:             "inv1",
		Name:           "Brokerage",
		Type:           domain.TypeInvestment,
		OpeningBalance: money.New(rcI64(t, f[1]), f[2]),
	}
	var txns []domain.Transaction
	if f[3] != "" {
		for i, item := range strings.Split(f[3], ";") {
			p := strings.Split(item, ":")
			tx := domain.Transaction{
				ID:        "tx" + strconv.Itoa(i),
				AccountID: "inv1",
				Amount:    money.New(rcI64(t, p[1]), p[2]),
			}
			if p[0] == "1" {
				tx.TransferAccountID = "checking"
			}
			txns = append(txns, tx)
		}
	}
	got, err := InvestmentPerformanceChecked([]domain.Account{acct}, txns, rcRates)
	if err != nil {
		t.Fatalf("line %d: InvestmentPerformanceChecked: %v", lineNo, err)
	}
	want := AccountPerformance{
		AccountID:  "inv1",
		Name:       "Brokerage",
		Invested:   rcI64(t, f[4]),
		Current:    rcI64(t, f[5]),
		Gain:       rcI64(t, f[6]),
		ReturnBips: rcInt(t, f[7]),
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("line %d: InvestmentPerformanceChecked = %+v, want [%+v]", lineNo, got, want)
	}
}

func checkCostOfMoneyVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var txns []domain.Transaction
	if f[1] != "" {
		for i, item := range strings.Split(f[1], ";") {
			p := strings.Split(item, ":")
			desc := "Bank fee"
			if p[0] == "1" {
				desc = "Card interest"
			}
			txns = append(txns, domain.Transaction{
				ID:     "c" + strconv.Itoa(i),
				Date:   day,
				Desc:   desc,
				Amount: money.New(rcI64(t, p[1]), p[2]),
			})
		}
	}
	got, err := CostOfMoney(txns, nil, start, end, rcRates)
	if err != nil {
		t.Fatalf("line %d: CostOfMoney: %v", lineNo, err)
	}
	if got.FeeTotal != rcI64(t, f[2]) || got.FeeCount != rcInt(t, f[3]) ||
		got.InterestTotal != rcI64(t, f[4]) || got.InterestCount != rcInt(t, f[5]) {
		t.Fatalf("line %d: CostOfMoney totals = %+v, want fee=(%s,%s) int=(%s,%s)",
			lineNo, got, f[2], f[3], f[4], f[5])
	}
	var wantItems []string
	if f[6] != "" {
		wantItems = strings.Split(f[6], ";")
	}
	if len(got.Items) != len(wantItems) {
		t.Fatalf("line %d: CostOfMoney len(Items)=%d, want %d", lineNo, len(got.Items), len(wantItems))
	}
	for i, w := range wantItems {
		p := strings.Split(w, ":")
		if got.Items[i].Amount != rcI64(t, p[0]) || got.Items[i].Interest != (p[1] == "1") {
			t.Fatalf("line %d: CostOfMoney item[%d] = %+v, want %s", lineNo, i, got.Items[i], w)
		}
	}
}

func checkDeductibleVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var cats []domain.Category
	if f[1] != "" {
		for _, id := range strings.Split(f[1], ",") {
			cats = append(cats, domain.Category{ID: id, Name: id, Deductible: true})
		}
	}
	var txns []domain.Transaction
	if f[2] != "" {
		for i, item := range strings.Split(f[2], ";") {
			p := strings.Split(item, ":")
			txns = append(txns, domain.Transaction{
				ID:         "d" + strconv.Itoa(i),
				Date:       day,
				CategoryID: p[0],
				Amount:     money.New(rcI64(t, p[1]), p[2]),
			})
		}
	}
	got, err := DeductibleTotals(txns, cats, start, end, rcRates)
	if err != nil {
		t.Fatalf("line %d: DeductibleTotals: %v", lineNo, err)
	}
	var wantRows []DeductibleRow
	if f[3] != "" {
		for _, item := range strings.Split(f[3], ";") {
			p := strings.Split(item, ":")
			wantRows = append(wantRows, DeductibleRow{CategoryID: p[0], Amount: rcI64(t, p[1])})
		}
	}
	if !slices.Equal(got.Rows, wantRows) || got.Total != rcI64(t, f[4]) {
		t.Fatalf("line %d: DeductibleTotals = %+v, want rows=%+v total=%s", lineNo, got, wantRows, f[4])
	}
}

func checkYearTaxVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var txns []domain.Transaction
	if f[1] != "" {
		for i, item := range strings.Split(f[1], ";") {
			p := strings.Split(item, ":")
			txns = append(txns, domain.Transaction{
				ID:         "y" + strconv.Itoa(i),
				Date:       day,
				CategoryID: p[1],
				Amount:     money.New(rcI64(t, p[2]), p[3]),
			})
		}
	}
	got, err := YearTax(txns, 2026, start, end, rcRates)
	if err != nil {
		t.Fatalf("line %d: YearTax: %v", lineNo, err)
	}
	var wantRows []YearTaxRow
	if f[2] != "" {
		for _, item := range strings.Split(f[2], ";") {
			p := strings.Split(item, ":")
			wantRows = append(wantRows, YearTaxRow{
				CategoryID: p[0], Income: rcI64(t, p[1]), Expense: rcI64(t, p[2]), Net: rcI64(t, p[3]),
			})
		}
	}
	var wantMissing []string
	if f[6] != "" {
		wantMissing = strings.Split(f[6], ",")
	}
	if !slices.Equal(got.Rows, wantRows) || got.TotalIncome != rcI64(t, f[3]) ||
		got.TotalExpense != rcI64(t, f[4]) || got.NetIncome != rcI64(t, f[5]) ||
		!slices.Equal(got.Missing, wantMissing) {
		t.Fatalf("line %d: YearTax = %+v, want rows=%+v inc=%s exp=%s net=%s missing=%v",
			lineNo, got, wantRows, f[3], f[4], f[5], wantMissing)
	}
}

func checkRollUpVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	cats := []domain.Category{
		{ID: "food"},
		{ID: "groceries", ParentID: "food"},
		{ID: "dining", ParentID: "food"},
		{ID: "coffee", ParentID: "dining"},
		{ID: "travel"},
		{ID: "flights", ParentID: "travel"},
		{ID: "hotels", ParentID: "travel"},
		{ID: "rent"},
	}
	var inRows []CategorySpend
	if f[1] != "" {
		for _, item := range strings.Split(f[1], ";") {
			p := strings.Split(item, ":")
			inRows = append(inRows, CategorySpend{
				CategoryID: p[0], Amount: rcI64(t, p[1]), Prior: rcI64(t, p[2]),
				HasDelta: p[3] == "1", PriorZero: p[4] == "1",
			})
		}
	}
	got, err := RollUpByParentChecked(inRows, cats)
	if err != nil {
		t.Fatalf("line %d: RollUpByParentChecked: %v", lineNo, err)
	}
	var want []CategorySpend
	if f[2] != "" {
		for _, item := range strings.Split(f[2], ";") {
			p := strings.Split(item, ":")
			want = append(want, CategorySpend{
				CategoryID: p[0], Amount: rcI64(t, p[1]), Prior: rcI64(t, p[2]),
				DeltaPct: rcI64(t, p[3]), HasDelta: p[4] == "1", PriorZero: p[5] == "1",
			})
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: RollUpByParentChecked = %+v, want %+v", lineNo, got, want)
	}
}

func checkTrimTargetsVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	minM, n := rcI64(t, f[1]), rcInt(t, f[2])
	var trends []CategoryTrend
	if f[3] != "" {
		for _, item := range strings.Split(f[3], ";") {
			kv := strings.SplitN(item, "=", 2)
			var spend []int64
			if kv[1] != "" {
				for _, v := range strings.Split(kv[1], ",") {
					spend = append(spend, rcI64(t, v))
				}
			}
			trends = append(trends, CategoryTrend{CategoryID: kv[0], Spend: spend})
		}
	}
	got := TrimTargets(trends, minM, n)
	var want []TrimTarget
	if f[4] != "" {
		for _, item := range strings.Split(f[4], ";") {
			p := strings.Split(item, ":")
			want = append(want, TrimTarget{
				CategoryID:       p[0],
				MedianMinor:      rcI64(t, p[1]),
				RecentAvgMinor:   rcI64(t, p[2]),
				MonthlySaveMinor: rcI64(t, p[3]),
			})
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("line %d: TrimTargets = %+v, want %+v", lineNo, got, want)
	}
}

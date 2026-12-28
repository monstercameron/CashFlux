// SPDX-License-Identifier: MIT

package capgains

import (
	"errors"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func year2026() (time.Time, time.Time) { return d(2026, time.January, 1), d(2027, time.January, 1) }

func sale(id string, when time.Time, short, long, proceeds, basis int64, method string) domain.RealizedSale {
	return domain.RealizedSale{
		ID: id, Date: when, ShortTermGainMinor: short, LongTermGainMinor: long,
		GainMinor: short + long, ProceedsMinor: proceeds, BasisMinor: basis, Method: method,
	}
}

// gather adds up sales of a household in dollars with accounts in euros and yen, and a rate for euros.
func gather(t *testing.T, sales []domain.RealizedSale, from, until time.Time) Summary {
	t.Helper()
	s, err := Gather(sales, books(), from, until)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func books() Books {
	return Books{
		Rates:    currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.5})},
		Accounts: map[string]string{"dollars": "USD", "euros": "EUR"},
	}
}

func TestSalesInOtherCurrenciesCountInTheHouseholds(t *testing.T) {
	in := func(s domain.RealizedSale, code string) domain.RealizedSale { s.Currency = code; return s }
	sales := []domain.RealizedSale{
		sale("dollars", d(2026, time.March, 1), 100, 200, 1000, 700, "fifo"),
		// The gain is 3 dollar cents and its long part 1.5, rounded to 2, so 1 is short.
		in(sale("euros", d(2026, time.March, 2), 1, 1, 100, 98, "fifo"), "EUR"),
		in(sale("yen", d(2026, time.March, 3), 5, 0, 10, 5, "fifo"), "JPY"),
	}
	from, until := year2026()
	s := gather(t, sales, from, until)
	if s.ShortTermMinor != 101 || s.LongTermMinor != 202 || s.NetMinor != 303 || s.ProceedsMinor != 1150 || s.BasisMinor != 847 {
		t.Errorf("sums: %+v", s)
	}
	if !slices.Equal(s.Missing, []string{"JPY"}) || s.NoCost != 0 || s.Unclear != 0 {
		t.Errorf("left out: %v, %d, %d", s.Missing, s.NoCost, s.Unclear)
	}
	yen, euros := s.Sales[0], s.Sales[1]
	if yen.Left != NoRate || yen.Currency != "JPY" || yen.Gain != money.New(5, "JPY") || yen.Cost != money.New(5, "JPY") {
		t.Errorf("without a rate a sale keeps its own amounts: %+v", yen)
	}
	if euros.Left != "" || euros.Currency != "USD" || euros.Received != money.New(150, "USD") || euros.Gain != money.New(3, "USD") || euros.Cost != money.New(147, "USD") {
		t.Errorf("euros: %+v", euros)
	}
}

func TestWhatNobodyKnowsIsNotAdded(t *testing.T) {
	free := sale("free", d(2026, time.March, 2), 0, 0, 500, 0, "")
	free.CostUnknown = true
	old := sale("old", d(2026, time.March, 1), 100, 0, 1000, 900, "")
	old.AccountID = "euros"
	gone := sale("gone", d(2026, time.February, 1), 7, 0, 10, 3, "")
	gone.AccountID = "deleted"
	from, until := year2026()
	s := gather(t, []domain.RealizedSale{free, old, gone}, from, until)
	if s.NetMinor != 7 || s.ProceedsMinor != 10 || s.BasisMinor != 3 || s.NoCost != 1 || s.Unclear != 1 || len(s.Sales) != 3 {
		t.Errorf("sums: %+v", s)
	}
	if got := s.Sales[0]; got.Left != CostUnknown || got.Received != money.New(500, "USD") || got.Gain.Amount != 0 {
		t.Errorf("without a cost: %+v", got)
	}
	if got := s.Sales[1]; got.Left != CurrencyUnclear || got.Received.Amount != 0 {
		t.Errorf("without a currency: %+v", got)
	}
}

func TestAGainWithoutADayOfPurchaseIsShort(t *testing.T) {
	undated := sale("a", d(2026, time.March, 1), 0, 30, 0, 0, "")
	undated.GainMinor = 100
	from, until := year2026()
	if s := gather(t, []domain.RealizedSale{undated}, from, until); s.ShortTermMinor != 70 || s.LongTermMinor != 30 || s.NetMinor != 100 {
		t.Errorf("sums: %+v", s)
	}
}

func TestADayIsTheSameEverywhere(t *testing.T) {
	home := time.FixedZone("home", -5*3600)
	from, until := time.Date(2026, 1, 1, 0, 0, 0, 0, home), time.Date(2027, 1, 1, 0, 0, 0, 0, home)
	sales := []domain.RealizedSale{sale("first", d(2026, time.January, 1), 1, 0, 0, 0, ""), sale("next", d(2027, time.January, 1), 9, 0, 0, 0, "")}
	if s := gather(t, sales, from, until); len(s.Sales) != 1 || s.Sales[0].ID != "first" {
		t.Errorf("sales of the year: %+v", s.Sales)
	}
}

func TestSumsThatAreTooLarge(t *testing.T) {
	from, until := year2026()
	most := sale("a", from, 0, math.MaxInt64, 0, 0, "")
	parts := sale("b", from, 0, 0, 0, 0, "")
	parts.GainMinor, parts.LongTermGainMinor = math.MinInt64, 1
	cost := sale("c", from, 0, 0, math.MaxInt64, 0, "")
	cost.GainMinor, cost.LongTermGainMinor = -1, -1
	euros := sale("d", from, 0, 0, math.MaxInt64, 0, "")
	euros.Currency = "EUR"
	for name, sales := range map[string][]domain.RealizedSale{
		"sum": {most, sale("e", from, 0, 1, 1, 0, "")}, "parts": {parts}, "cost": {cost}, "converted": {euros},
	} {
		if s, err := Gather(sales, books(), from, until); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: %+v, %v", name, s, err)
		}
	}
}

func TestShortAndLongAreKeptApart(t *testing.T) {
	// They are taxed at different rates. Netting them into one figure loses the
	// fact that decides what is owed.
	sales := []domain.RealizedSale{
		sale("a", d(2026, time.March, 1), 100_000, 0, 500_000, 400_000, "fifo"),
		sale("b", d(2026, time.June, 1), 0, 300_000, 800_000, 500_000, "fifo"),
	}
	from, to := year2026()
	s := gather(t, sales, from, to)
	if s.ShortTermMinor != 100_000 || s.LongTermMinor != 300_000 {
		t.Errorf("split = %d/%d, want 100000/300000", s.ShortTermMinor, s.LongTermMinor)
	}
	if s.NetMinor != 400_000 {
		t.Errorf("net = %d, want 400000", s.NetMinor)
	}
	if s.ProceedsMinor != 1_300_000 || s.BasisMinor != 900_000 {
		t.Errorf("proceeds/basis = %d/%d, want 1300000/900000", s.ProceedsMinor, s.BasisMinor)
	}
}

func TestLossesAreRealOutcomesNotErrorsToClamp(t *testing.T) {
	sales := []domain.RealizedSale{sale("a", d(2026, time.March, 1), -250_000, 0, 100_000, 350_000, "fifo")}
	from, to := year2026()
	s := gather(t, sales, from, to)
	if s.NetMinor != -250_000 {
		t.Errorf("net = %d, want -250000", s.NetMinor)
	}
}

func TestSalesComeOutNewestFirstAndDeterministically(t *testing.T) {
	sales := []domain.RealizedSale{
		sale("b", d(2026, time.March, 1), 0, 0, 0, 0, ""),
		sale("a", d(2026, time.March, 1), 0, 0, 0, 0, ""),
		sale("c", d(2026, time.June, 1), 0, 0, 0, 0, ""),
	}
	from, to := year2026()
	for i := range 5 {
		s := gather(t, sales, from, to)
		got := s.Sales[0].ID + s.Sales[1].ID + s.Sales[2].ID
		if got != "cab" {
			t.Fatalf("run %d ordered %q, want \"cab\" every time", i, got)
		}
	}
}

func TestOutOfWindowSalesAreIgnored(t *testing.T) {
	sales := []domain.RealizedSale{
		sale("old", d(2025, time.December, 31), 999, 0, 0, 0, ""),
		sale("in", d(2026, time.January, 1), 100, 0, 0, 0, ""),
		sale("next", d(2027, time.January, 1), 999, 0, 0, 0, ""),
	}
	from, to := year2026()
	s := gather(t, sales, from, to)
	if len(s.Sales) != 1 || s.ShortTermMinor != 100 {
		t.Errorf("summary = %+v, want only the sale inside the year", s)
	}
}

func TestDeductibleLossIsCappedAndTheRestCarriesForward(t *testing.T) {
	sales := []domain.RealizedSale{sale("a", d(2026, time.March, 1), -1_000_000, 0, 0, 0, "fifo")}
	from, to := year2026()
	deduct, carry, ok := gather(t, sales, from, to).DeductibleLossMinor("USD", false)
	if !ok {
		t.Fatal("a net loss must report a deductible figure")
	}
	if deduct != 300_000 {
		t.Errorf("deductible = %d, want the cap of $3,000", deduct)
	}
	if carry != 700_000 {
		t.Errorf("carried forward = %d, want %d", carry, 700_000)
	}
}

func TestWhatCountsNowAndLaterIsTheWholeLoss(t *testing.T) {
	for _, separate := range []bool{false, true} {
		limit := LossLimitMinor(separate)
		for _, net := range []int64{-1, -limit, -limit - 1, math.MinInt64} {
			now, later, ok := (Summary{NetMinor: net}).DeductibleLossMinor("USD", separate)
			if !ok || now <= 0 || now > limit || later < 0 || -now-later != net {
				t.Errorf("a loss of %d, separate %v: %d now, %d later, %v", net, separate, now, later, ok)
			}
		}
	}
}

func TestTheLimitInDollarsIsNotUsedForAnotherCurrency(t *testing.T) {
	if _, _, ok := (Summary{NetMinor: -1_000_000}).DeductibleLossMinor("EUR", false); ok {
		t.Error("the limit of $3,000 was used for euros")
	}
}

func TestASmallLossIsFullyDeductibleWithNothingCarried(t *testing.T) {
	sales := []domain.RealizedSale{sale("a", d(2026, time.March, 1), -50_000, 0, 0, 0, "fifo")}
	from, to := year2026()
	deduct, carry, ok := gather(t, sales, from, to).DeductibleLossMinor("USD", false)
	if !ok || deduct != 50_000 || carry != 0 {
		t.Errorf("got %d deductible / %d carried (ok=%v), want 50000 / 0", deduct, carry, ok)
	}
}

func TestAProfitableYearReportsNoLossRatherThanTwoZeroes(t *testing.T) {
	// "0 deductible, 0 carried forward" on a profitable year reads as a failed
	// calculation, not as good news.
	sales := []domain.RealizedSale{sale("a", d(2026, time.March, 1), 0, 400_000, 0, 0, "fifo")}
	from, to := year2026()
	if _, _, ok := gather(t, sales, from, to).DeductibleLossMinor("USD", false); ok {
		t.Error("a gain must not report a deductible loss")
	}
}

func TestMixedBasisMethodsAreVisible(t *testing.T) {
	// Legitimate, but it means the figures are not reproducible from one rule,
	// and a preparer asking "how did you pick the shares" deserves the truth.
	sales := []domain.RealizedSale{
		sale("a", d(2026, time.March, 1), 0, 0, 0, 0, "fifo"),
		sale("b", d(2026, time.April, 1), 0, 0, 0, 0, "hifo"),
	}
	from, to := year2026()
	s := gather(t, sales, from, to)
	if !s.MixedMethods() {
		t.Error("two methods in one year must be reported as mixed")
	}
	if len(s.Methods) != 2 || s.Methods[0] != "fifo" || s.Methods[1] != "hifo" {
		t.Errorf("methods = %v, want a sorted fifo,hifo", s.Methods)
	}
}

func TestOneMethodIsNotMixed(t *testing.T) {
	sales := []domain.RealizedSale{
		sale("a", d(2026, time.March, 1), 0, 0, 0, 0, "fifo"),
		sale("b", d(2026, time.April, 1), 0, 0, 0, 0, "fifo"),
	}
	from, to := year2026()
	if gather(t, sales, from, to).MixedMethods() {
		t.Error("one method used twice is not mixed")
	}
}

func TestAnEmptyYearIsAnEmptySummary(t *testing.T) {
	from, to := year2026()
	s := gather(t, nil, from, to)
	if len(s.Sales) != 0 || s.NetMinor != 0 || s.MixedMethods() {
		t.Errorf("empty summary = %+v, want zeroes", s)
	}
}

// The net losses, deductible amounts, and carryforwards come from formal/lean/CashFlux/Tax.lean.
func TestLossCapAsProved(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/loss-cap.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 500 {
		t.Fatalf("expected >= 500 loss-cap vectors, got %d", len(lines))
	}
	for _, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(fields) != 6 {
			t.Fatalf("expected 6 fields, got %d: %q", len(fields), line)
		}
		parse := func(s string) int64 {
			v, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			return v
		}
		net := parse(fields[0])
		code := "EUR"
		if parse(fields[1]) == 1 {
			code = "USD"
		}
		separate := parse(fields[2]) == 1
		wantOK := parse(fields[3]) == 1
		wantDeduct := parse(fields[4])
		wantCarry := parse(fields[5])

		gotDeduct, gotCarry, gotOK := (Summary{NetMinor: net}).DeductibleLossMinor(code, separate)
		if gotOK != wantOK || gotDeduct != wantDeduct || gotCarry != wantCarry {
			t.Errorf("%q: got (%d, %d, %v), want (%d, %d, %v)",
				line, gotDeduct, gotCarry, gotOK, wantDeduct, wantCarry, wantOK)
		}
		if gotOK {
			if gotDeduct > LossLimitMinor(separate) || gotCarry < 0 || -gotDeduct-gotCarry != net {
				t.Errorf("%q: invariant failed: deduct=%d carry=%d net=%d", line, gotDeduct, gotCarry, net)
			}
		}
	}
}

func TestLossCapWithMixedShortAndLongGains(t *testing.T) {
	from, to := year2026()
	for _, tc := range []struct {
		name      string
		short     int64
		long      int64
		wantOK    bool
		wantNow   int64
		wantLater int64
	}{
		{"net -2999.99", 100_000, -399_999, true, 299_999, 0},
		{"net -3000.00 exact cap", 100_000, -400_000, true, 300_000, 0},
		{"net -3000.01 carries 1 cent", 100_000, -400_001, true, 300_000, 1},
		{"net 0 break-even", 250_000, -250_000, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := gather(t, []domain.RealizedSale{
				sale("a", d(2026, time.March, 1), tc.short, tc.long, 0, 0, "fifo"),
			}, from, to)
			gotNow, gotLater, gotOK := s.DeductibleLossMinor("USD", false)
			if gotOK != tc.wantOK || gotNow != tc.wantNow || gotLater != tc.wantLater {
				t.Errorf("got (%d, %d, %v), want (%d, %d, %v)",
					gotNow, gotLater, gotOK, tc.wantNow, tc.wantLater, tc.wantOK)
			}
		})
	}
}

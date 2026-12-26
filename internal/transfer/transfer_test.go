// SPDX-License-Identifier: MIT

package transfer

import (
	"errors"
	"math"
	"math/big"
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

var day = time.Date(2026, 3, 4, 15, 30, 0, 0, time.FixedZone("far", 9*3600))

func account(id, code string, sign domain.LiabilitySign) domain.Account {
	a := domain.Account{ID: id, Name: "The " + id, Currency: code, Class: domain.ClassAsset, Type: domain.TypeChecking}
	if sign != "" {
		a.Class, a.Type, a.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, sign
	}
	return a
}

// TestAmountsMatchTheProvedModel reads the numbers formal/lean/generate/Accounts.lean wrote from
// the definitions that "moving money makes nobody richer or poorer" is proved about.
func TestAmountsMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "transfer.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	signs := map[string]domain.LiabilitySign{"1": domain.LiabilityPositiveOwed, "0": domain.LiabilityNegativeOwed}
	count := 0
	for line := range strings.Lines(string(raw)) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		var n [5]int64
		for i := range n {
			if n[i], err = strconv.ParseInt(f[i+2], 10, 64); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
		}
		rows, err := Build(account("from", "USD", signs[f[0]]), account("to", "USD", signs[f[1]]),
			Details{ID: "op", Amount: n[0], Fee: n[1], Date: day}, currency.Rates{Base: "USD"})
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		fee := int64(0)
		if rows.Fee != nil {
			fee = rows.Fee.Amount.Amount
		}
		if rows.Out.Amount.Amount != n[2] || rows.In.Amount.Amount != n[3] || fee != n[4] {
			t.Errorf("%q: booked %d, %d, %d", line, rows.Out.Amount.Amount, rows.In.Amount.Amount, fee)
		}
		count++
	}
	if count < 1000 {
		t.Fatalf("only %d lines", count)
	}
}

// TestCrossCurrencyAmountsMatchTheProvedModel reads formal/lean/vectors/transfer-fx.tsv produced by
// formal/lean/generate/Accounts.lean and checks that transfer.Build matches the proved FX + fee
// balance conservation, rounding drift bound, and zero-converted refusal threshold.
func TestCrossCurrencyAmountsMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "transfer-fx.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	signs := map[string]domain.LiabilitySign{"1": domain.LiabilityPositiveOwed, "0": domain.LiabilityNegativeOwed}
	stated := func(a domain.Account, booked int64) *big.Int {
		if a.InflowSign() < 0 {
			return big.NewInt(-booked)
		}
		return big.NewInt(booked)
	}
	count, zeroRefused, withFee := 0, 0, 0
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 10 {
			t.Fatalf("%q: got %d fields, want 10", line, len(f))
		}
		var n [8]int64
		for i := range n {
			if n[i], err = strconv.ParseInt(f[i+2], 10, 64); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
		}
		amount, fee, num, den := n[0], n[1], n[2], n[3]
		wantOut, wantIn, wantFee, wantDrift := n[4], n[5], n[6], n[7]
		// In currency.Rates with Base USD, Rates["EUR"] is USD per 1 EUR = den / num, so
		// converting USD minor units to EUR minor units multiplies by num / den.
		eurPerBase, err := money.NewRate(den, num)
		if err != nil {
			t.Fatalf("%q: rate %d/%d: %v", line, den, num, err)
		}
		from := account("from", "USD", signs[f[0]])
		to := account("to", "EUR", signs[f[1]])
		rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": eurPerBase}}
		rows, err := Build(from, to, Details{ID: "op", Amount: amount, Fee: fee, Date: day}, rates)
		// Lean theorem convertedArriving_pos_iff: converted > 0 iff den <= 2 * amount * num.
		twiceProd := new(big.Int).Mul(big.NewInt(2), new(big.Int).Mul(big.NewInt(amount), big.NewInt(num)))
		positiveExpected := twiceProd.Cmp(big.NewInt(den)) >= 0
		if wantIn == 0 {
			if positiveExpected {
				t.Fatalf("%q: wantIn is 0 but 2*amount*num >= den", line)
			}
			if !errors.Is(err, ErrAmount) {
				t.Fatalf("%q: zero-converted transfer error = %v, want ErrAmount", line, err)
			}
			zeroRefused++
			count++
			continue
		}
		if !positiveExpected {
			t.Fatalf("%q: wantIn is %d but 2*amount*num < den", line, wantIn)
		}
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", line, err)
		}
		feeAmt := int64(0)
		if rows.Fee != nil {
			if rows.Fee.IsTransfer() || rows.Fee.AccountID != from.ID || rows.Fee.Amount.Currency != "USD" {
				t.Fatalf("%q: fee row hidden or misfiled: %+v", line, rows.Fee)
			}
			feeAmt = rows.Fee.Amount.Amount
			withFee++
		}
		if (rows.Fee != nil) != (fee > 0) {
			t.Fatalf("%q: fee row present = %v, want %v", line, rows.Fee != nil, fee > 0)
		}
		if rows.Out.Amount.Amount != wantOut || rows.In.Amount.Amount != wantIn || feeAmt != wantFee {
			t.Errorf("%q: booked %d, %d, %d; want %d, %d, %d", line, rows.Out.Amount.Amount, rows.In.Amount.Amount, feeAmt, wantOut, wantIn, wantFee)
		}
		// Verify Lean transfer_fx_keeps_worth and transfer_fx_rate_drift_bounded exactly with big.Int.
		bigNum, bigDen := big.NewInt(num), big.NewInt(den)
		fromDelta := new(big.Int).Add(stated(from, rows.Out.Amount.Amount), stated(from, feeAmt))
		toDelta := stated(to, rows.In.Amount.Amount)
		lhs := new(big.Int).Add(new(big.Int).Mul(fromDelta, bigNum), new(big.Int).Mul(toDelta, bigDen))
		rhs := new(big.Int).Add(new(big.Int).Neg(new(big.Int).Mul(big.NewInt(fee), bigNum)), big.NewInt(wantDrift))
		if lhs.Cmp(rhs) != 0 {
			t.Errorf("%q: conservation mismatch: lhs=%s rhs=%s", line, lhs, rhs)
		}
		absTwiceDrift := new(big.Int).Abs(new(big.Int).Mul(big.NewInt(2), big.NewInt(wantDrift)))
		if absTwiceDrift.Cmp(bigDen) > 0 {
			t.Errorf("%q: drift %d exceeds half unit for den %d", line, wantDrift, den)
		}
		count++
	}
	if count < 1000 || zeroRefused == 0 || withFee == 0 {
		t.Fatalf("checked %d lines (zeroRefused=%d, withFee=%d)", count, zeroRefused, withFee)
	}
}

func TestCrossCurrencyDefectsAndEdgeCases(t *testing.T) {
	usd := account("a", "USD", "")
	eur := account("b", "EUR", "")
	jpy := account("j", "JPY", "")

	// Zero-arriving conversion must be refused rather than booking a zero-amount leg.
	smallRate, err := money.NewRate(3, 1) // 1 EUR = 3 USD -> 1 USD cent converts to 1/3 -> 0 EUR cents
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Amounts(usd, eur, 1, 0, currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": smallRate}}); !errors.Is(err, ErrAmount) {
		t.Errorf("1 cent at 1/3 rate: got %v, want ErrAmount", err)
	}
	jpyRate, err := money.NewRate(1, 250) // 1 JPY = 0.004 USD -> 1 JPY converts to 0.4 cents -> 0 USD cents
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Amounts(jpy, usd, 1, 0, currency.Rates{Base: "USD", Rates: map[string]money.Rate{"JPY": jpyRate}}); !errors.Is(err, ErrAmount) {
		t.Errorf("1 JPY at 0.004 USD: got %v, want ErrAmount", err)
	}

	// Exact half tie (1 * 1/2 = 0.5) rounds away from zero to 1 and succeeds.
	halfRate, err := money.NewRate(2, 1) // 1 EUR = 2 USD -> 1 USD cent converts to 0.5 -> 1 EUR cent
	if err != nil {
		t.Fatal(err)
	}
	if out, in, err := Amounts(usd, eur, 1, 0, currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": halfRate}}); err != nil || out != money.New(-1, "USD") || in != money.New(1, "EUR") {
		t.Errorf("half tie: got %v, %v, %v", out, in, err)
	}

	// Conversion overflow must report ErrAmount + money.ErrOverflow, never ErrNoRate.
	hugeRate, err := money.NewRate(1, 10) // 1 EUR = 0.1 USD -> USD->EUR multiplies by 10
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Amounts(usd, eur, math.MaxInt64/2, 0, currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": hugeRate}})
	if !errors.Is(err, ErrAmount) || !errors.Is(err, money.ErrOverflow) || errors.Is(err, ErrNoRate) {
		t.Errorf("overflow conversion: got %v, want ErrAmount+ErrOverflow (not ErrNoRate)", err)
	}

	// Zero / invalid rate must report ErrNoRate wrapping currency.ErrInvalidRate.
	if _, _, err := Amounts(usd, eur, 100, 0, currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": {}}}); !errors.Is(err, ErrNoRate) || !errors.Is(err, currency.ErrInvalidRate) {
		t.Errorf("invalid rate: got %v, want ErrNoRate+ErrInvalidRate", err)
	}

	// Unnormalized same-currency codes must still enforce equal leg magnitudes.
	lowerUSD := account("lo", " usd ", "")
	if out, in, err := Amounts(lowerUSD, usd, 500, 999, currency.Rates{Base: "USD"}); err != nil || out != money.New(-500, "USD") || in != money.New(500, "USD") {
		t.Errorf("unnormalized same currency: got %v, %v, %v", out, in, err)
	}
}

func TestBuildDescribesBothSides(t *testing.T) {
	from, to := account("chk", "USD", ""), account("card", "USD", domain.LiabilityPositiveOwed)
	d := Details{ID: "op", Amount: 5000, Fee: 25, Date: day}
	rows, err := Build(from, to, d, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	for _, row := range rows.All() {
		if !row.Date.Equal(want) || !row.Reviewed || row.Source != domain.TxnSourceManual || !strings.HasPrefix(row.Desc, DefaultDescription) {
			t.Errorf("row = %+v", row)
		}
	}
	if len(rows.All()) != 3 || rows.Out.TransferAccountID != "card" || rows.In.TransferAccountID != "chk" ||
		rows.Out.TransferGroupID == "" || rows.Out.TransferGroupID != rows.In.TransferGroupID ||
		rows.Out.Payee != to.Name || rows.In.Payee != from.Name || rows.Fee.IsTransfer() {
		t.Errorf("rows = %+v", rows)
	}
	again, _ := Build(from, to, d, currency.Rates{Base: "USD"})
	if again.Out.ID != rows.Out.ID || again.Out.TransferGroupID != rows.Out.TransferGroupID {
		t.Error("the same transfer got other ids")
	}
	d.Amount++
	if other, _ := Build(from, to, d, currency.Rates{Base: "USD"}); other.Out.TransferGroupID == rows.Out.TransferGroupID {
		t.Error("another amount got the same group")
	}
}

func TestAmountsBetweenCurrencies(t *testing.T) {
	usd, eur := account("a", "USD", ""), account("b", "EUR", domain.LiabilityPositiveOwed)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	if out, in, err := Amounts(usd, eur, 5000, 0, rates); err != nil || out != money.New(-5000, "USD") || in != money.New(-2500, "EUR") {
		t.Errorf("at the saved rate: %v, %v, %v", out, in, err)
	}
	if _, in, err := Amounts(usd, eur, 5000, 4610, currency.Rates{Base: "USD"}); err != nil || in != money.New(-4610, "EUR") {
		t.Errorf("with what arrived: %v, %v", in, err)
	}
	if _, _, err := Amounts(usd, eur, 5000, 0, currency.Rates{Base: "USD"}); !errors.Is(err, ErrNoRate) {
		t.Errorf("without a rate: %v", err)
	}
	if _, in, err := Amounts(usd, account("c", "USD", ""), 5000, 9999, rates); err != nil || in.Amount != 5000 {
		t.Errorf("one currency ignores what arrived: %v, %v", in, err)
	}
}

func TestBuildRefusesWhatCannotBeMoved(t *testing.T) {
	a, b := account("a", "USD", ""), account("b", "USD", "")
	for name, d := range map[string]Details{
		"nothing":              {Amount: 0, Date: day},
		"less than nothing":    {Amount: -1, Date: day},
		"the smallest number":  {Amount: math.MinInt64, Date: day},
		"a negative fee":       {Amount: 1, Fee: -1, Date: day},
		"less than 0 received": {Amount: 1, Received: -1, Date: day},
	} {
		if _, err := Build(a, b, d, currency.Rates{}); !errors.Is(err, ErrAmount) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Build(a, b, Details{Amount: 1}, currency.Rates{}); err == nil {
		t.Error("a transfer without a date was built")
	}
}

func TestWhoCanSendAndReceive(t *testing.T) {
	for _, tt := range []struct {
		kind          domain.AccountType
		archived      bool
		send, receive bool
	}{
		{domain.TypeChecking, false, true, true},
		{domain.TypeSavings, false, true, true},
		{domain.TypeChecking, true, false, false},
		{domain.TypeCreditCard, false, false, true},
		{domain.TypeInvestment, false, false, true},
		{domain.TypeProperty, false, false, false},
		{domain.TypeVehicle, false, false, false},
	} {
		a := domain.Account{Type: tt.kind, Archived: tt.archived}
		if CanSend(a) != tt.send || CanReceive(a) != tt.receive {
			t.Errorf("%s (archived %v): send %v, receive %v", tt.kind, tt.archived, CanSend(a), CanReceive(a))
		}
	}
}

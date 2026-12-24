// SPDX-License-Identifier: MIT

package transfer

import (
	"errors"
	"math"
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

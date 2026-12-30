// SPDX-License-Identifier: MIT

package waiting_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// TestWaitingMatchesTheProvedModel verifies waiting.Leaving, waiting.TakenOff, and waiting.Made
// (money on its way counts once) against every kind-1 vector generated from CashFlux.Coming.
func TestWaitingMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	parseI64 := func(s string) int64 {
		t.Helper()
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return v
	}

	acctLookup := func(id string) (domain.Account, bool) {
		if id == "card" {
			return domain.Account{ID: "card", Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed}, true
		}
		return domain.Account{ID: id, Currency: "USD"}, id == "checking"
	}
	spendable := func(id string) bool { return id == "checking" }

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if f[0] != "1" {
			continue
		}
		if len(f) != 7 {
			t.Fatalf("line %d: got %d fields, want 7", lineNo, len(f))
		}
		var earmarks []domain.Earmark
		if f[1] != "" {
			for i, s := range strings.Split(f[1], ",") {
				amt := parseI64(s)
				arr := usd(amt)
				earmarks = append(earmarks, domain.Earmark{
					ID: fmt.Sprintf("%d", i), FromID: "checking", DestinationID: "card",
					Amount: usd(amt), Currency: "USD", Arrives: &arr,
					CreatedAt: time.Date(2026, 3, 1+i, 0, 0, 0, 0, time.UTC),
				})
			}
		}
		dueAmt, comes := parseI64(f[2]), parseI64(f[3])
		wantNet, wantCovSum := parseI64(f[4]), parseI64(f[6])
		var wantCov []string
		if f[5] != "" {
			wantCov = strings.Split(f[5], ",")
		}

		gotLeave, err := waiting.Leaving(earmarks, func(from, to string) money.Money {
			if from == "checking" && to == "card" {
				return usd(dueAmt)
			}
			return money.Money{}
		})
		if err != nil {
			t.Fatalf("line %d: Leaving: %v", lineNo, err)
		}
		if gotLeave["checking"].Amount != wantNet {
			t.Fatalf("line %d: Leaving = %d, want %d", lineNo, gotLeave["checking"].Amount, wantNet)
		}

		gotTaken, err := waiting.TakenOff(earmarks, spendable, func(to string) money.Money {
			if to == "card" {
				return usd(dueAmt)
			}
			return money.Money{}
		})
		if err != nil {
			t.Fatalf("line %d: TakenOff: %v", lineNo, err)
		}
		var takenSum int64
		for _, m := range gotTaken {
			takenSum += m.Amount
		}
		if takenSum != wantNet {
			t.Fatalf("line %d: TakenOff sum = %d, want %d", lineNo, takenSum, wantNet)
		}

		// Payment to a positive-owed liability has negative stored amount (inflow = -Amount).
		txns := []domain.Transaction{{
			ID: "tx0", AccountID: "card", TransferAccountID: "checking",
			Amount: usd(-comes), Date: time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC),
		}}
		gotMade, err := waiting.Made(earmarks, coming(txns...), acctLookup, rates)
		if err != nil {
			t.Fatalf("line %d: Made: %v", lineNo, err)
		}
		if !slices.Equal(gotMade, wantCov) {
			t.Fatalf("line %d: Made = %v, want %v", lineNo, gotMade, wantCov)
		}
		var covSum int64
		for _, id := range gotMade {
			idx, _ := strconv.Atoi(id)
			covSum += earmarks[idx].Amount.Amount
		}
		if covSum != wantCovSum || covSum > comes {
			t.Fatalf("line %d: covered sum = %d (want %d, comes %d)", lineNo, covSum, wantCovSum, comes)
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked only %d waiting vectors, want >= 100", checked)
	}
}

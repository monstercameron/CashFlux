// SPDX-License-Identifier: MIT

package cardpayment

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestStatementPeriodDay31AcrossShortMonths is a regression test for the bug uncovered
// while formalizing StatementPeriod: calling dateutil.AddMonths on an already-clamped date
// (e.g. 2026-03-31 minus 1 month → 2026-03-03, or 2026-02-28 plus 1 month → 2026-03-28)
// caused March 1–2 to fall outside their own statement period and left a gap after March 28.
func TestStatementPeriodDay31AcrossShortMonths(t *testing.T) {
	acct := domain.Account{ID: "c1", DueDayOfMonth: 31}
	wantStart := time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)

	for _, day := range []time.Time{
		time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC),
	} {
		p := StatementPeriod(acct, day)
		if !p.Start.Equal(wantStart) || !p.End.Equal(wantEnd) {
			t.Errorf("StatementPeriod(day=31, %s) = [%s, %s), want [%s, %s)",
				day.Format("2006-01-02"), p.Start.Format("2006-01-02"), p.End.Format("2006-01-02"),
				wantStart.Format("2006-01-02"), wantEnd.Format("2006-01-02"))
		}
		if day.Before(p.Start) || !day.Before(p.End) {
			t.Errorf("day %s is outside its own StatementPeriod [%s, %s)",
				day.Format("2006-01-02"), p.Start.Format("2006-01-02"), p.End.Format("2006-01-02"))
		}
	}
}

func TestCardPaymentMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "card-payment.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	catIDs := [4]string{"", "cat1", "cat2", "cat3"}
	cats := []domain.Category{
		{ID: "cat1", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "cat2", Name: "Dining", Kind: domain.KindExpense},
		{ID: "cat3", Name: "Unbudgeted", Kind: domain.KindExpense},
	}
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)

	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 17 {
			t.Fatalf("card-payment.tsv line %d has %d fields, want 17", lines+1, len(fields))
		}
		var v [17]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		switch v[0] {
		case 0:
			acct := domain.Account{ID: "c1", DueDayOfMonth: int(v[1])}
			dt := time.Date(int(v[2]), time.Month(v[3]), int(v[4]), 0, 0, 0, 0, time.UTC)
			wantStart := time.Date(int(v[5]), time.Month(v[6]), int(v[7]), 0, 0, 0, 0, time.UTC)
			wantEnd := time.Date(int(v[8]), time.Month(v[9]), int(v[10]), 0, 0, 0, 0, time.UTC)
			got := StatementPeriod(acct, dt)
			if !got.Start.Equal(wantStart) || !got.End.Equal(wantEnd) {
				t.Fatalf("line %d: StatementPeriod(due=%d, %s) = [%s, %s), want [%s, %s)",
					lines+1, v[1], dt.Format("2006-01-02"),
					got.Start.Format("2006-01-02"), got.End.Format("2006-01-02"),
					wantStart.Format("2006-01-02"), wantEnd.Format("2006-01-02"))
			}
		case 1:
			p1, p2 := v[1], v[2]
			c1a, a1a, c1b, a1b, c2, a2 := v[3], v[4], v[5], v[6], v[7], v[8]
			w1Stmt, w1Fund, w1Unf := v[9], v[10], v[11]
			w2Stmt, w2Fund, w2Unf := v[12], v[13], v[14]

			card1 := domain.Account{ID: "c1", Name: "Card 1", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
			card2 := domain.Account{ID: "c2", Name: "Card 2", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
			budgets := []domain.Budget{
				{ID: "b1", CategoryID: "cat1", Limit: money.New(p1, "USD")},
				{ID: "b2", CategoryIDs: []string{"cat1", "cat2"}, Limit: money.New(p2, "USD")},
			}
			txns := []domain.Transaction{
				{ID: "t1", AccountID: "c1", Date: mid, CategoryID: catIDs[c1a], Amount: money.New(-a1a, "USD")},
				{ID: "t2", AccountID: "c1", Date: mid, CategoryID: catIDs[c1b], Amount: money.New(-a1b, "USD")},
				{ID: "t3", AccountID: "c2", Date: mid, CategoryID: catIDs[c2], Amount: money.New(-a2, "USD")},
			}
			got, err := Compute([]domain.Account{card1, card2}, txns, budgets, cats, rates, now, budgeting.MethodEnvelope)
			if err != nil {
				t.Fatalf("line %d: Compute: %v", lines+1, err)
			}
			byID := map[string]CardFunding{}
			for _, f := range got {
				byID[f.AccountID] = f
			}
			g1, g2 := byID["c1"], byID["c2"]
			if g1.StatementMinor != w1Stmt || g1.FundedMinor != w1Fund || g1.UnfundedMinor() != w1Unf || g1.FullyFunded() != (w1Unf == 0) {
				t.Fatalf("line %d card1: got (%d, %d, %d), want (%d, %d, %d)",
					lines+1, g1.StatementMinor, g1.FundedMinor, g1.UnfundedMinor(), w1Stmt, w1Fund, w1Unf)
			}
			if g2.StatementMinor != w2Stmt || g2.FundedMinor != w2Fund || g2.UnfundedMinor() != w2Unf || g2.FullyFunded() != (w2Unf == 0) {
				t.Fatalf("line %d card2: got (%d, %d, %d), want (%d, %d, %d)",
					lines+1, g2.StatementMinor, g2.FundedMinor, g2.UnfundedMinor(), w2Stmt, w2Fund, w2Unf)
			}
		default:
			t.Fatalf("line %d unexpected kind %d", lines+1, v[0])
		}
	}
	if lines < 1000 {
		t.Fatalf("card-payment.tsv has only %d lines, want >= 1000", lines)
	}
}

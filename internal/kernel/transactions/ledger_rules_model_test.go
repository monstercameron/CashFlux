// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var lrCurrencies = []string{"USD", "JPY", "KWD"}

func lrInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

func lrInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func lrFixture(t *testing.T, base string, today time.Time) (*kerneltest.Fixture, transactions.API) {
	t.Helper()
	fix := kerneltest.New(t)
	fix.Clock.Set(today.Add(12 * time.Hour))
	if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base})
	}}); err != nil {
		t.Fatal(err)
	}
	return fix, transactions.New(fix.Kernel)
}

// TestLedgerRulesMatchTheProvedModel compares transactions.API (Calendar daySums, LinkOffer/Link
// refund cap, and Details groupTotal) against formal/lean/CashFlux/TxnLedgerRules.lean via
// formal/lean/vectors/txn-ledger-rules.tsv.
func TestLedgerRulesMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "txn-ledger-rules.tsv")
	if len(rows) < 80 {
		t.Fatalf("txn-ledger-rules.tsv has only %d lines", len(rows))
	}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			checkTxnDaySumRow(t, i+1, f)
		case "1":
			checkTxnRefundRow(t, i+1, f)
		case "2":
			checkTxnGroupTotalRow(t, i+1, f)
		default:
			t.Fatalf("row %d: unknown kind %q", i+1, f[0])
		}
	}
}

func checkTxnDaySumRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 8 {
		t.Fatalf("row %d: got %d cols, want 8", row, len(f))
	}
	base := lrCurrencies[lrInt(t, f[1])]
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	wantTotal, wantIn, wantSpent, wantBack := lrInt64(t, f[3]), lrInt64(t, f[4]), lrInt64(t, f[5]), lrInt64(t, f[6])
	wantMiss := f[7] == "1"

	fix, api := lrFixture(t, base, today)
	kerneltest.Seed(t, fix, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: base, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
	)
	kerneltest.Seed(t, fix, kernel.Categories,
		domain.Category{ID: "exp", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "inc", Name: "Salary", Kind: domain.KindIncome},
	)

	var txns []domain.Transaction
	hasToday := false
	for idx, spec := range strings.Split(f[2], ",") {
		p := strings.Split(spec, ":")
		kind, amt, future, noRate := lrInt(t, p[0]), lrInt64(t, p[1]), p[2] == "1", p[3] == "1"
		day := today
		if future {
			day = today.AddDate(0, 0, 1)
		} else {
			hasToday = true
		}
		acct, cur := "chk", base
		if noRate {
			acct, cur = "eur", "EUR"
		}
		tx := domain.Transaction{
			ID:        fmt.Sprintf("t%02d", idx),
			AccountID: acct,
			Date:      day,
			Amount:    money.New(amt, cur),
		}
		if kind == 0 {
			tx.CategoryID = "exp"
			if amt > 0 {
				tx.MoneyBack = true
			}
		} else if kind == 1 {
			tx.CategoryID = "inc"
		}
		txns = append(txns, tx)
	}
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)

	cal, err := api.Calendar(t.Context(), transactions.View{
		Time: transactions.Time{Kind: transactions.Month, From: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatalf("row %d: Calendar: %v", row, err)
	}
	// Aggregate across all days in the calendar (future day contributes 0 to all sums).
	var gotTotal, gotIn, gotSpent, gotBack int64
	gotMiss := false
	for _, d := range cal.Days {
		gotTotal += d.Total.Amount.Amount
		gotIn += d.In.Amount.Amount
		gotSpent += d.Spent.Amount.Amount
		gotBack += d.Back.Amount.Amount
		if !d.Total.Complete() {
			gotMiss = true
		}
	}
	// Also check week sums conserve total!
	var weekTotal int64
	for _, w := range cal.Weeks {
		weekTotal += w.Total.Amount.Amount
	}
	if weekTotal != gotTotal {
		t.Fatalf("row %d: weeks total %d != days total %d", row, weekTotal, gotTotal)
	}
	if hasToday {
		// Check exact match on today's DaySum too (since all non-future hits are on today).
		var found *transactions.DaySum
		for i := range cal.Days {
			if cal.Days[i].Day.Equal(today) {
				found = &cal.Days[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("row %d: missing DaySum for today", row)
		}
		if found.Total.Amount.Amount != wantTotal || found.In.Amount.Amount != wantIn ||
			found.Spent.Amount.Amount != wantSpent || found.Back.Amount.Amount != wantBack ||
			(!found.Total.Complete()) != wantMiss {
			t.Fatalf("row %d: today DaySum=(tot=%d,in=%d,sp=%d,bk=%d,miss=%v), want (%d,%d,%d,%d,%v)",
				row, found.Total.Amount.Amount, found.In.Amount.Amount, found.Spent.Amount.Amount, found.Back.Amount.Amount, !found.Total.Complete(),
				wantTotal, wantIn, wantSpent, wantBack, wantMiss)
		}
	}
	if gotTotal != wantTotal || gotIn != wantIn || gotSpent != wantSpent || gotBack != wantBack || gotMiss != wantMiss {
		t.Fatalf("row %d: got (tot=%d,in=%d,sp=%d,bk=%d,miss=%v), want (%d,%d,%d,%d,%v)",
			row, gotTotal, gotIn, gotSpent, gotBack, gotMiss, wantTotal, wantIn, wantSpent, wantBack, wantMiss)
	}
}

func checkTxnRefundRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 11 {
		t.Fatalf("row %d: got %d cols, want 11", row, len(f))
	}
	base := lrCurrencies[lrInt(t, f[1])]
	origAmt, priorRef, candRef := lrInt64(t, f[2]), lrInt64(t, f[3]), lrInt64(t, f[4])
	dayDelta := lrInt(t, f[5])
	sameCur, alreadyLinked := f[6] == "1", f[7] == "1"
	wantOffer, wantLinkOk, wantCap := f[8] == "1", f[9] == "1", lrInt64(t, f[10])

	today := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	origDay := time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC)
	candDay := origDay.AddDate(0, 0, dayDelta)

	fix, api := lrFixture(t, base, today)
	otherCur := "EUR"
	if base == "EUR" {
		otherCur = "USD"
	}
	candAcct, candCur := "chk", base
	if !sameCur {
		candAcct, candCur = "alt", otherCur
	}
	kerneltest.Seed(t, fix, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: base, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "alt", Name: "Alt", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: otherCur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
	)
	txns := []domain.Transaction{
		{ID: "orig", AccountID: "chk", Date: origDay, Payee: "Shop", Amount: money.New(origAmt, base)},
		{ID: "cand", AccountID: candAcct, Date: candDay, Payee: "Shop", Amount: money.New(candRef, candCur)},
	}
	var links []domain.TxnLink
	if priorRef > 0 {
		txns = append(txns, domain.Transaction{ID: "prior", AccountID: "chk", Date: origDay, Payee: "Shop", Amount: money.New(priorRef, base)})
		links = append(links, domain.RefundLink("orig", "prior", today))
	}
	if alreadyLinked {
		txns = append(txns, domain.Transaction{ID: "other-orig", AccountID: candAcct, Date: origDay.AddDate(0, 0, -5), Payee: "Shop", Amount: money.New(-candRef-100, candCur)})
		links = append(links, domain.RefundLink("other-orig", "cand", today))
	}
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)
	if len(links) > 0 {
		kerneltest.Seed(t, fix, kernel.TxnLinks, links...)
	}

	groups, err := api.LinkOffer(t.Context(), "orig", "")
	if err != nil {
		t.Fatalf("row %d: LinkOffer: %v", row, err)
	}
	gotOffer := false
	for _, g := range groups {
		if g.Kind == transactions.LinkRefund {
			for _, c := range g.Choices {
				if c.RecordID == "cand" {
					gotOffer = true
				}
			}
		}
	}
	if gotOffer != wantOffer {
		t.Fatalf("row %d: LinkOffer offered cand=%v, want %v", row, gotOffer, wantOffer)
	}

	details, err := api.Transaction(t.Context(), "orig")
	if err != nil {
		t.Fatalf("row %d: Transaction: %v", row, err)
	}
	_, err = api.Link(t.Context(), transactions.Link{
		Transaction: transactions.Ref{ID: "orig", Stamp: details.Stamp},
		Kind:        transactions.LinkRefund,
		RecordID:    "cand",
	})
	if wantLinkOk && err != nil {
		t.Fatalf("row %d: Link failed unexpectedly: %v", row, err)
	}
	if !wantLinkOk && err == nil {
		t.Fatalf("row %d: Link succeeded unexpectedly, want error", row)
	}
	if wantLinkOk {
		after, err := api.Transaction(t.Context(), "orig")
		if err != nil {
			t.Fatalf("row %d: Details after Link: %v", row, err)
		}
		var foundCap *int64
		for _, b := range after.Belongs {
			if b.Kind == transactions.LinkRefund && b.RecordID == "cand" && b.Amount != nil {
				a := b.Amount.Amount
				foundCap = &a
			}
		}
		if foundCap == nil || *foundCap != wantCap {
			t.Fatalf("row %d: linked refund amount=%v, want %d", row, foundCap, wantCap)
		}
	}
}

func checkTxnGroupTotalRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 4 {
		t.Fatalf("row %d: got %d cols, want 4", row, len(f))
	}
	wantHas := f[2] == "1"
	wantTotal := lrInt64(t, f[3])

	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	fix, api := lrFixture(t, "USD", today)
	kerneltest.Seed(t, fix, kernel.Accounts,
		domain.Account{ID: "a0", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "a1", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		domain.Account{ID: "a2", Name: "KWD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "KWD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
	)
	var txns []domain.Transaction
	var ids []string
	for idx, spec := range strings.Split(f[1], ",") {
		p := strings.Split(spec, ":")
		ci, amt := lrInt(t, p[0]), lrInt64(t, p[1])
		id := fmt.Sprintf("g%02d", idx)
		ids = append(ids, id)
		txns = append(txns, domain.Transaction{
			ID:        id,
			AccountID: fmt.Sprintf("a%d", ci),
			Date:      today,
			Amount:    money.New(amt, lrCurrencies[ci]),
		})
	}
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)
	kerneltest.Seed(t, fix, kernel.TxnLinks, domain.TxnLink{ID: "grp-1", Kind: domain.TxnLinkOrderGroup, TxnIDs: ids, Note: "Order"})

	details, err := api.Transaction(t.Context(), ids[0])
	if err != nil {
		t.Fatalf("row %d: Details: %v", row, err)
	}
	var got *money.Money
	for _, b := range details.Belongs {
		if b.Kind == transactions.LinkOrder {
			got = b.Amount
		}
	}
	if wantHas {
		if got == nil || got.Amount != wantTotal {
			t.Fatalf("row %d: groupTotal=%v, want %d", row, got, wantTotal)
		}
	} else if got != nil {
		t.Fatalf("row %d: mixed-currency groupTotal=%v, want nil", row, got)
	}
}

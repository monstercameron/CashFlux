// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func scParseI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return v
}

func scParseCSV(t *testing.T, s string) []int64 {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = scParseI64(t, p)
	}
	return out
}

func checkHouseholdDivideVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 6 {
		t.Fatalf("line %d: hh row has %d fields, want 6", lineNo, len(f))
	}
	cur := f[1]
	amt := scParseI64(t, f[2])
	ws := scParseCSV(t, f[3])
	wantParts := scParseCSV(t, f[4])
	wantExplained := f[5] == "1"

	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts,
		domain.Account{ID: "jpy", Name: "JPY", OwnerID: "ana", Currency: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking},
		domain.Account{ID: "kwd", Name: "KWD", OwnerID: "ana", Currency: "KWD", Class: domain.ClassAsset, Type: domain.TypeChecking},
	)
	who := []string{"ana", "ben", "cleo"}
	partMap := map[string]*int{}
	for i, w := range ws {
		v := int(w)
		partMap[who[i]] = &v
	}
	m := money.New(amt, cur)
	draft := household.CostDraft{
		ID: "c1", Amount: &m, Currency: cur, PayerID: "ana",
		SharedBy: who[:len(ws)], How: household.ByParts, Parts: partMap,
	}
	got, err := h.Parts(t.Context(), draft)
	if err != nil {
		t.Fatalf("line %d: Parts(%s %d, %v) err = %v", lineNo, cur, amt, ws, err)
	}
	_, gotAmts := parts(got)
	if !slices.Equal(gotAmts, wantParts) {
		t.Fatalf("line %d: Parts = %v, want %v", lineNo, gotAmts, wantParts)
	}
	var sum int64
	for _, a := range gotAmts {
		sum += a
	}
	if sum != amt {
		t.Fatalf("line %d: sum(Parts) = %d != %d", lineNo, sum, amt)
	}
	if _, err := h.Split(t.Context(), draft); err != nil {
		t.Fatalf("line %d: Split err = %v", lineNo, err)
	}
	form, err := h.CostForm(t.Context(), "c1")
	if err != nil {
		t.Fatalf("line %d: CostForm err = %v", lineNo, err)
	}
	if wantExplained && form.Edit.How != household.ByParts {
		t.Fatalf("line %d: CostForm.Edit.How = %q, want ByParts (explains)", lineNo, form.Edit.How)
	}
}

// TestDivideMatchesTheProvedModel verifies checked.divide and explains in
// internal/kernel/household/costs.go via household.API.Parts/Split/CostForm against
// formal/lean/vectors/shared-costs-splits.tsv (CashFlux.SharedCosts).
func TestDivideMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-splits.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "hh" {
			continue
		}
		checked++
		checkHouseholdDivideVector(t, idx+1, f)
	}
	if checked < 50 {
		t.Fatalf("too few household divide vectors checked: %d", checked)
	}
}

func checkWorthVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 7 {
		t.Fatalf("line %d: worth row has %d fields, want 7", lineNo, len(f))
	}
	h := open(t)
	var accts []domain.Account
	for i, raw := range strings.Split(f[1], ";") {
		p := strings.Split(raw, ":")
		w := scParseI64(t, p[0])
		cur := p[2]
		ownID := map[string]string{"1": "ana", "2": "ben", "3": "gone"}[p[4]]
		acct := domain.Account{
			ID: fmt.Sprintf("a%d", i), Name: fmt.Sprintf("A%d", i),
			Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: cur, OwnerID: ownID, OpeningBalance: money.New(w, cur),
		}
		if p[5] != "" {
			acct.OwnershipShares = map[string]int{}
			sumPct := 0
			for _, sp := range strings.Split(p[5], ",") {
				kv := strings.Split(sp, "=")
				id := map[string]string{"1": "ana", "2": "ben", "3": "gone"}[kv[0]]
				pct, _ := strconv.Atoi(kv[2])
				acct.OwnershipShares[id] = pct
				sumPct += pct
			}
			if sumPct != 100 {
				h.Fixture.Broken("exercises owned() remainder when saved shares sum below 100", integrity.CheckOwnership)
			}
		}
		accts = append(accts, acct)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, accts...)
	page, err := h.Page(t.Context(), household.View{})
	if err != nil {
		t.Fatalf("line %d: Page err = %v", lineNo, err)
	}
	wantTot, wantShared := scParseI64(t, f[2]), scParseI64(t, f[3])
	wantAna, wantBen := scParseI64(t, f[4]), scParseI64(t, f[5])
	var wantMiss []string
	if f[6] != "" {
		wantMiss = strings.Split(f[6], ",")
	}
	if page.Worth.Amount.Amount != wantTot || page.Shared.Amount.Amount != wantShared ||
		!slices.Equal(page.Worth.Missing, wantMiss) {
		t.Fatalf("line %d: Worth=(%d, %v) Shared=%d, want (%d, %v) Shared=%d",
			lineNo, page.Worth.Amount.Amount, page.Worth.Missing, page.Shared.Amount.Amount,
			wantTot, wantMiss, wantShared)
	}
	byID := map[string]int64{}
	for _, person := range page.People {
		byID[person.ID] = person.Worth.Amount.Amount
	}
	if byID["ana"] != wantAna || byID["ben"] != wantBen {
		t.Fatalf("line %d: member worths = (ana=%d, ben=%d), want (%d, %d)",
			lineNo, byID["ana"], byID["ben"], wantAna, wantBen)
	}
	if page.Shared.Amount.Amount+byID["ana"]+byID["ben"]+byID["cleo"] != page.Worth.Amount.Amount {
		t.Fatalf("line %d: member worths + shared != household worth", lineNo)
	}
}

// TestWorthsMatchTheProvedModel verifies household/worth.go (worths, owned) via
// household.API.Page against formal/lean/vectors/shared-costs-settle.tsv.
func TestWorthsMatchTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-settle.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "worth" {
			continue
		}
		checked++
		checkWorthVector(t, idx+1, f)
	}
	if checked < 30 {
		t.Fatalf("too few worth vectors checked: %d", checked)
	}
}

func checkHouseholdSettleVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	cur := f[1]
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "dan", Name: "Dan", Order: 4, Role: domain.RoleAdmin})
	who := []string{"ana", "ben", "cleo", "dan"}
	var expenses []domain.SharedExpense
	var settlements []domain.Settlement
	for i, raw := range strings.Split(f[2], ";") {
		p := strings.Split(raw, ":")
		payerIdx, _ := strconv.Atoi(p[1])
		if p[0] == "1" {
			ab := strings.Split(p[2], "=")
			toIdx, _ := strconv.Atoi(ab[0])
			amt := scParseI64(t, ab[1])
			if amt > 0 {
				settlements = append(settlements, domain.Settlement{
					ID: fmt.Sprintf("p%d", i), Date: day(3, 10),
					FromID: who[payerIdx], ToID: who[toIdx], Amount: money.New(amt, cur),
				})
			}
			continue
		}
		ex := domain.SharedExpense{ID: fmt.Sprintf("e%d", i), Date: day(3, 10), PayerID: who[payerIdx]}
		for _, kv := range strings.Split(p[2], ",") {
			ab := strings.Split(kv, "=")
			bIdx, _ := strconv.Atoi(ab[0])
			amt := scParseI64(t, ab[1])
			if amt > 0 {
				ex.Shares = append(ex.Shares, domain.SharedExpenseShare{MemberID: who[bIdx], Amount: money.New(amt, cur)})
			}
		}
		if len(ex.Shares) > 0 {
			expenses = append(expenses, ex)
		}
	}
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, expenses...)
	kerneltest.Seed(t, h.Fixture, kernel.Settlements, settlements...)
	page := h.page(t)
	var netSum int64
	for _, b := range page.Balances {
		switch b.Standing {
		case household.Owed:
			netSum += b.Open.Amount
		case household.Owes:
			netSum -= b.Open.Amount
		}
	}
	if netSum != 0 {
		t.Fatalf("line %d: Page.Balances net sum = %d, want 0", lineNo, netSum)
	}
	for steps := 0; len(page.Payments) > 0; steps++ {
		if steps >= len(who) {
			t.Fatalf("line %d: settling did not finish in %d payments; remaining: %+v", lineNo, steps, page.Payments)
		}
		d := page.Payments[0]
		if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: d.ID}); err != nil {
			t.Fatalf("line %d: Pay(%s) err = %v", lineNo, d.ID, err)
		}
		page = h.page(t)
	}
	for _, b := range page.Balances {
		if b.Standing != household.IsEven || b.Open.Amount != 0 {
			t.Fatalf("line %d: after settling, %s has standing=%s open=%v", lineNo, b.Who.ID, b.Standing, b.Open)
		}
	}
}

// TestSettlingRoundTripMatchesTheProvedModel verifies that household.API.Page balances
// sum to zero and paying Page.Payments via household.API.Pay leaves every member even.
func TestSettlingRoundTripMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-settle.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "bal" {
			continue
		}
		checked++
		checkHouseholdSettleVector(t, idx+1, f)
	}
	if checked < 80 {
		t.Fatalf("too few bal vectors checked: %d", checked)
	}
}

// SPDX-License-Identifier: MIT

package recurringreview

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

// household has a transaction on the 5th of four months for each payee.
func household(rows map[string]money.Money) Household {
	h := Household{Now: day(5, 1), Payee: strings.ToUpper, Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}, // float: the stored form of a rate
		Accounts:   []domain.Account{{ID: "chk", Class: domain.ClassAsset, Type: domain.TypeChecking}, {ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan}},
		Categories: []domain.Category{{ID: "food", Name: "Groceries"}, {ID: "fun", Name: "Fun"}}}
	for payee, amount := range rows {
		for m := time.January; m <= time.April; m++ {
			h.Transactions = append(h.Transactions, domain.Transaction{ID: fmt.Sprint(payee, int(m)), Payee: payee, Date: day(m, 5), Amount: amount, AccountID: "chk"})
		}
	}
	return h
}

func tiers(found Found) map[string]recurdiscover.Tier {
	out := map[string]recurdiscover.Tier{}
	for _, c := range found.Candidates {
		out[c.Payee] = c.Tier
	}
	return out
}

func TestDiscover(t *testing.T) {
	h := household(map[string]money.Money{
		"Netflix": money.New(-1599, "USD"), "Zeitung": money.New(-2000, "EUR"), "Kabuki": money.New(-900, "JPY"),
		"Acme payroll": money.New(250000, "USD"), "Kroger": money.New(-8000, "USD"), "Moved": money.New(-5000, "USD"),
	})
	for i, x := range h.Transactions {
		if x.Payee == "Moved" {
			h.Transactions[i].TransferAccountID = "sav"
		}
		if x.Payee == "Kroger" {
			h.Transactions[i].CategoryID = "food"
		}
	}
	h.Transactions = append(h.Transactions, domain.Transaction{ID: "zero", Payee: "Zero", Date: day(4, 1), Amount: money.New(0, "GBP")})
	found, err := Discover(h)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(found.Missing, []string{"JPY"}) {
		t.Errorf("missing %v", found.Missing)
	}
	got := tiers(found)
	for payee, shown := range map[string]bool{"NETFLIX": true, "ZEITUNG": true, "ACME PAYROLL": true, "KROGER": false} {
		if tier, ok := got[payee]; !ok || (tier != recurdiscover.TierSilent) != shown {
			t.Errorf("%s: %v, %v", payee, tier, ok)
		}
	}
	if len(got) != 4 {
		t.Errorf("found %v", got)
	}
	for _, c := range found.Candidates {
		if c.Payee == "ZEITUNG" && c.Evidence.Amount.Typical != 2500 {
			t.Errorf("20 euros are %d", c.Evidence.Amount.Typical)
		}
	}
	// What is tracked, dismissed or paid under another name is not found.
	h.Recurring = []domain.Recurring{{ID: "news", Label: "Newspaper", Amount: money.New(-2000, "EUR"), Cadence: domain.CadenceMonthly, AccountID: "chk"}}
	h.Links = []domain.TxnLink{{Kind: domain.TxnLinkBillMatch, RecurringID: "news", TxnIDs: []string{"Zeitung3"}}}
	h.Decisions = h.Decisions.Dismiss(signature(found, "NETFLIX"), "Netflix")
	if found, err = Discover(h); err != nil {
		t.Fatal(err)
	}
	if got = tiers(found); len(got) != 2 {
		t.Errorf("afterwards found %v", got)
	}
}

// A payment that somebody entered for a later day has not been charged yet.
func TestDiscoverLeavesOutWhatIsPlanned(t *testing.T) {
	h := household(map[string]money.Money{"Netflix": money.New(-1599, "USD")})
	h.Transactions = append(h.Transactions, domain.Transaction{ID: "today", Payee: "Netflix", Date: h.Now, Amount: money.New(-1599, "USD"), AccountID: "chk"},
		domain.Transaction{ID: "planned", Payee: "Netflix", Date: day(6, 5), Amount: money.New(-1599, "USD"), AccountID: "chk"})
	rows, _, err := Transactions(h)
	if err != nil || len(rows) != 5 || slices.ContainsFunc(rows, func(x recurdiscover.Txn) bool { return x.ID == "planned" }) {
		t.Errorf("%+v, %v", rows, err)
	}
}

func signature(found Found, payee string) string {
	for _, c := range found.Candidates {
		if c.Payee == payee {
			return c.Signature
		}
	}
	return ""
}

func TestCommitments(t *testing.T) {
	h := household(map[string]money.Money{"Lender": money.New(-1000, "USD")})
	h.Transactions[0].BillAccountID = "recurring:mortgage"
	h.Links = []domain.TxnLink{
		{Kind: domain.TxnLinkBillMatch, RecurringID: "mortgage", TxnIDs: []string{"Lender2", "gone"}},
		{Kind: "other", RecurringID: "pay", TxnIDs: []string{"Lender3"}},
	}
	h.Recurring = []domain.Recurring{
		{ID: "mortgage", Label: "Mortgage", Amount: money.New(-1000, "EUR"), Cadence: domain.CadenceMonthly, AccountID: "chk"},
		{ID: "pay", Label: "Pay", Amount: money.New(500, "JPY"), Cadence: domain.CadenceWeekly},
	}
	got, err := Commitments(h)
	want := []recurdiscover.Commitment{
		{ID: "mortgage", Payee: "Mortgage", AccountID: "chk", Direction: recurdiscover.Out, AmountMinor: 1250,
			Signatures: []string{recurdiscover.Signature("LENDER")}, Cadence: recurdiscover.CadenceMonthly},
		{ID: "pay", Payee: "Pay", Direction: recurdiscover.In, Cadence: recurdiscover.CadenceWeekly},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

func TestDemoteNoise(t *testing.T) {
	h := household(nil)
	h.Recurring = []domain.Recurring{{Label: " Gym "}}
	h.Transactions = []domain.Transaction{{ID: "food", CategoryID: "food", AccountID: "chk"}, {ID: "debt", AccountID: "loan"}, {ID: "plain", AccountID: "chk", CategoryID: "fun"}}
	flat := recurdiscover.AmountModel{Kind: recurdiscover.AmountFixed, Typical: 1000}
	bill := func(payee, id string, amount recurdiscover.AmountModel) recurdiscover.Candidate {
		return recurdiscover.Candidate{Payee: payee, Direction: recurdiscover.Out, Tier: recurdiscover.TierLikely,
			Evidence: recurdiscover.Evidence{Cadence: recurdiscover.CadenceMonthly, Count: 4, TxnIDs: []string{id}, Amount: amount}}
	}
	pay := func(c recurdiscover.Cadence, count int) recurdiscover.Candidate {
		return recurdiscover.Candidate{Payee: "Acme", Direction: recurdiscover.In, Tier: recurdiscover.TierLikely, Evidence: recurdiscover.Evidence{Cadence: c, Count: count}}
	}
	band := func(low, high int64) recurdiscover.AmountModel {
		return recurdiscover.AmountModel{Kind: recurdiscover.AmountBanded, Typical: 1000, LowMinor: low, HighMinor: high}
	}
	for name, tt := range map[string]struct {
		candidate recurdiscover.Candidate
		noise     bool
	}{
		"a service": {bill("Quux", "plain", flat), false}, "tracked": {bill("GYM", "plain", flat), true},
		"a category of food": {bill("Quux", "food", flat), true}, "paid to a debt": {bill("Quux", "debt", flat), true},
		"40% apart": {bill("Quux", "plain", band(800, 1200)), false}, "more than 40% apart": {bill("Quux", "plain", band(800, 1201)), true},
		"pay": {pay(recurdiscover.CadenceBiweekly, 3), false}, "twice is not pay": {pay(recurdiscover.CadenceBiweekly, 2), true}, "interest": {pay(recurdiscover.CadenceQuarterly, 9), true},
	} {
		in := []recurdiscover.Candidate{tt.candidate}
		if got := DemoteNoise(h, in)[0].Tier == recurdiscover.TierSilent; got != tt.noise {
			t.Errorf("%s: noise %v, want %v", name, got, tt.noise)
		}
		if in[0].Tier != recurdiscover.TierLikely {
			t.Errorf("%s: the input was changed", name)
		}
	}
}

func TestOrdered(t *testing.T) {
	c := func(payee string, tier recurdiscover.Tier, cadence recurdiscover.Cadence, typical int64) recurdiscover.Candidate {
		return recurdiscover.Candidate{Payee: payee, Tier: tier, Evidence: recurdiscover.Evidence{Cadence: cadence, Amount: recurdiscover.AmountModel{Typical: typical}}}
	}
	got := Ordered([]recurdiscover.Candidate{
		c("sure", recurdiscover.TierNeedsReview, recurdiscover.CadenceMonthly, 1<<62), c("yearly", recurdiscover.TierLikely, recurdiscover.CadenceAnnual, 5100),
		c("b", recurdiscover.TierLikely, recurdiscover.CadenceMonthly, 100), c("a", recurdiscover.TierLikely, recurdiscover.CadenceMonthly, 100),
		c("weekly", recurdiscover.TierLikely, recurdiscover.CadenceWeekly, 100), c("huge", recurdiscover.TierLikely, recurdiscover.CadenceMonthly, 1<<62),
	})
	var names []string
	for _, c := range got {
		names = append(names, c.Payee)
	}
	if want := []string{"huge", "weekly", "yearly", "a", "b", "sure"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestDecisions(t *testing.T) {
	d, err := ParseDecisions(`{"suppressed":["OLD"],"neverMerge":[["A","B"]]}`)
	if err != nil {
		t.Fatal(err)
	}
	d = d.Dismiss("NEW", "New").Dismiss("NEW", "Newer").Dismiss("", "x")
	raw, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if d, err = ParseDecisions(raw); err != nil || !slices.Equal(d.Dismissed(), []Dismissed{{"OLD", "OLD"}, {"NEW", "Newer"}}) {
		t.Errorf("%v, %v", d.Dismissed(), err)
	}
	if pins := d.Pins(); !pins.Suppressed["OLD"] || !pins.Suppressed["NEW"] || !slices.Equal(pins.NeverMerge, [][2]string{{"A", "B"}}) {
		t.Errorf("pins %+v", pins)
	}
	if back := d.Restore("NEW"); !slices.Equal(back.Dismissed(), []Dismissed{{"OLD", "OLD"}}) || len(back.SuppressedNames) != 0 || len(d.Suppressed) != 2 {
		t.Errorf("restored %+v from %+v", back, d)
	}
	if empty, err := ParseDecisions(""); err != nil || len(empty.Dismissed()) != 0 {
		t.Errorf("%+v, %v", empty, err)
	}
	if _, err := ParseDecisions("["); err == nil {
		t.Error("read half a list")
	}
}

func TestTransactionsFallbackToDescAndSkipNoiseRows(t *testing.T) {
	h := Household{
		Now:   day(5, 1),
		Payee: func(s string) string { return strings.TrimSpace(s) },
		Rates: currency.Rates{Base: "USD"},
		Transactions: []domain.Transaction{
			{ID: "desc-only", Payee: "  ", Desc: "Spotify Monthly", Date: day(4, 5), Amount: money.New(-999, "USD"), AccountID: "chk"},
			{ID: "empty-both", Payee: " ", Desc: " ", Date: day(4, 5), Amount: money.New(-500, "USD"), AccountID: "chk"},
			{ID: "empty-resolved", Payee: "IgnoredAlias", Date: day(4, 5), Amount: money.New(-500, "USD"), AccountID: "chk"},
			{ID: "checkpoint", Payee: "Balance Checkpoint", Date: day(4, 5), Amount: money.New(-1000, "USD"), AccountID: "chk", BalanceCheckpointAt: day(4, 5)},
			{ID: domain.AdjustmentPrefix + "1", Payee: "Balance Adjustment", Date: day(4, 5), Amount: money.New(-1000, "USD"), AccountID: "chk"},
			{ID: "moneyback", Payee: "Store Refund", Date: day(4, 5), Amount: money.New(1000, "USD"), AccountID: "chk", MoneyBack: true},
		},
	}
	h.Payee = func(s string) string {
		if s == "IgnoredAlias" {
			return "   "
		}
		return strings.TrimSpace(s)
	}
	got, _, err := Transactions(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "desc-only" || got[0].Payee != "Spotify Monthly" {
		t.Fatalf("got %+v, want only desc-only with payee 'Spotify Monthly'", got)
	}
}

func TestCommitmentsUsesDescWhenPayeeEmpty(t *testing.T) {
	h := Household{
		Now:   day(5, 1),
		Payee: strings.ToUpper,
		Rates: currency.Rates{Base: "USD"},
		Transactions: []domain.Transaction{
			{ID: "t1", Payee: "", Desc: "Acme Utility Co", Date: day(4, 5), Amount: money.New(-5000, "USD"), AccountID: "chk", BillAccountID: "recurring:util"},
		},
		Recurring: []domain.Recurring{
			{ID: "util", Label: "Electric", Amount: money.New(-5000, "USD"), Cadence: domain.CadenceMonthly, AccountID: "chk"},
		},
	}
	got, err := Commitments(h)
	if err != nil {
		t.Fatal(err)
	}
	wantSig := recurdiscover.Signature("ACME UTILITY CO")
	if len(got) != 1 || !slices.Equal(got[0].Signatures, []string{wantSig}) {
		t.Fatalf("got %+v, want signature %q", got, wantSig)
	}
}

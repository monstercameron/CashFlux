// SPDX-License-Identifier: MIT

package recurringreview

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// referenceNoise is DemoteNoise as it was: it kept a copy of every transaction and read each text again.
func referenceNoise(h Household, c recurdiscover.Candidate) bool {
	transactions, categories, debts, planned := map[string]domain.Transaction{}, map[string]string{}, map[string]bool{}, map[string]bool{}
	for _, t := range h.Transactions {
		transactions[t.ID] = t
	}
	for _, c := range h.Categories {
		categories[c.ID] = c.Name
	}
	for _, a := range h.Accounts {
		debts[a.ID] = a.Class == domain.ClassLiability || a.Type.IsLiability()
	}
	for _, r := range h.Recurring {
		planned[nameKey(r.Label)] = true
	}
	if c.Direction == recurdiscover.In {
		return !looksLikePay(c.Evidence)
	}
	ordinary := func(text string) bool {
		return subscriptions.IsEssentialName(text) || subscriptions.IsLenderName(text) || subscriptions.IsHabitualName(text)
	}
	if planned[nameKey(c.Payee)] || recurdiscover.OverFrequent(c.Evidence) || variable(c.Evidence.Amount) || ordinary(c.Payee) {
		return true
	}
	return slices.ContainsFunc(c.Evidence.TxnIDs, func(id string) bool {
		t, ok := transactions[id]
		return ok && (debts[t.AccountID] || ordinary(t.Payee) || ordinary(t.Desc) || ordinary(categories[t.CategoryID]))
	})
}

// referenceSignatures is what Commitments said each item is paid under: the payees of its bills first,
// then those of the links.
func referenceSignatures(h Household) map[string][]string {
	found := map[string]map[string]bool{}
	add := func(itemID, payee string) {
		if itemID == "" || strings.TrimSpace(payee) == "" || recurdiscover.Signature(h.Payee(payee)) == "" {
			return
		}
		if found[itemID] == nil {
			found[itemID] = map[string]bool{}
		}
		found[itemID][recurdiscover.Signature(h.Payee(payee))] = true
	}
	payees := map[string]string{}
	for i := range h.Transactions {
		t := &h.Transactions[i]
		payee := statementPayee(t)
		payees[t.ID] = payee
		if itemID, ok := bills.RecurringIDFromAccount(t.BillAccountID); ok {
			add(itemID, payee)
		}
	}
	for _, link := range h.Links {
		if link.Kind == domain.TxnLinkBillMatch {
			for _, id := range link.TxnIDs {
				add(link.RecurringID, payees[id])
			}
		}
	}
	out := map[string][]string{}
	for id, all := range found {
		out[id] = slices.Sorted(maps.Keys(all))
	}
	return out
}

func TestParityOnRandomHouseholds(t *testing.T) {
	payees := []string{"Netflix", "Kroger", "Quux Media", "Capital One loan", "Corner Cafe", "Zeitung", "", " ", "Gym #12345678"}
	quiet, loud := 0, 0
	for seed := range uint64(40) {
		random := rand.New(rand.NewPCG(seed, 319))
		h := household(nil)
		h.Categories = append(h.Categories, domain.Category{ID: "eat", Name: "Dining out"})
		h.Accounts = append(h.Accounts, domain.Account{ID: "old", Class: domain.ClassAsset, Archived: true})
		for i := range 300 {
			row := domain.Transaction{ID: fmt.Sprint("t", i), Payee: payees[random.IntN(len(payees))], Desc: payees[random.IntN(len(payees))],
				Date: h.Now.AddDate(0, 0, 10-random.IntN(900)), AccountID: []string{"chk", "chk", "chk", "loan", "old", "gone"}[random.IntN(6)],
				CategoryID: []string{"fun", "fun", "food", "eat", "gone"}[random.IntN(5)], Amount: money.New(int64(random.IntN(4000)-3000), []string{"USD", "EUR", "JPY"}[random.IntN(3)])}
			if i < 80 {
				// A bill: the same day and amount every month.
				row.Payee, row.Desc, row.CategoryID, row.AccountID = []string{"Netflix", "Hulu", "Zeitung", "Quux Media"}[i%4], "", "fun", "chk"
				row.Date, row.Amount = h.Now.AddDate(0, -i/4, i%4-5), money.New(-1000-int64(i%4), "USD")
			}
			switch random.IntN(15) {
			case 0:
				row.TransferAccountID = "sav"
			case 1:
				row.BillAccountID = bills.RecurringBill(fmt.Sprint("r", random.IntN(3)))
			case 2:
				h.Links = append(h.Links, domain.TxnLink{Kind: domain.TxnLinkBillMatch, RecurringID: fmt.Sprint("r", random.IntN(3)), TxnIDs: []string{row.ID, "gone"}})
			case 3:
				h.Links = append(h.Links, domain.TxnLink{Kind: domain.TxnLinkRefundPair, RecurringID: "r1", TxnIDs: []string{row.ID, "gone"}})
			case 4:
				row.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: row.Amount}}
			}
			h.Transactions = append(h.Transactions, row)
		}
		for i := range 3 {
			h.Recurring = append(h.Recurring, domain.Recurring{ID: fmt.Sprint("r", i), Label: []string{"Rent", "QUUX MEDIA ", "Pay"}[i], Amount: money.New(int64(i)*1000-1500, "USD"), Cadence: domain.CadenceMonthly, AccountID: "chk"})
		}

		commitments, err := Commitments(h)
		if err != nil {
			t.Fatal(err)
		}
		want := referenceSignatures(h)
		for _, c := range commitments {
			if !slices.Equal(c.Signatures, want[c.ID]) {
				t.Fatalf("seed %d: %s is paid as %q, want %q", seed, c.ID, c.Signatures, want[c.ID])
			}
		}
		rows, _, err := Transactions(h)
		if err != nil {
			t.Fatal(err)
		}
		all := recurdiscover.Discover(rows, nil, recurdiscover.Pins{}, recurdiscover.Options{Now: h.Now}).Candidates
		for i := range all {
			all[i].Tier = recurdiscover.TierLikely
		}
		expected := slices.Clone(all)
		for i, c := range all {
			if referenceNoise(h, c) {
				expected[i].Tier = recurdiscover.TierSilent
				quiet++
			} else {
				loud++
			}
		}
		if got := DemoteNoise(h, all); !reflect.DeepEqual(got, expected) {
			t.Fatalf("seed %d: got %+v\nwant %+v", seed, got, expected)
		}
	}
	if quiet < 20 || loud < 20 {
		t.Fatalf("%d patterns were noise and %d were not: too few to compare", quiet, loud)
	}
}

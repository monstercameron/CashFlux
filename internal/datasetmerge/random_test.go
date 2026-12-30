// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// randomHouse makes a household whose ids are few, so that two of them often have the same record, or another one under the
// same id. The name of a record says which version of it this is.
func randomHouse(r *rand.Rand) store.Dataset {
	base := []string{"USD", "EUR", "JPY", ""}[r.IntN(4)]
	ds := store.Dataset{Settings: store.Settings{BaseCurrency: base}}
	pick := func(n int) bool { return r.IntN(n) > 0 }
	owners := []string{domain.GroupOwnerID}
	for i := range 3 {
		if id := fmt.Sprintf("m%d", i); pick(3) {
			ds.Members = append(ds.Members, domain.Member{ID: id, Name: fmt.Sprintf("%s v%d", id, r.IntN(4)/3)})
			owners = append(owners, id)
		}
	}
	for i := range 6 {
		if !pick(4) {
			continue
		}
		version := r.IntN(4) / 3
		a := domain.Account{ID: fmt.Sprintf("acc%d", i), OwnerID: owners[r.IntN(len(owners))], Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking}
		a.Currency = []string{"USD", "EUR", "JPY", "KWD", "GBP", ""}[(i+version)%6]
		if a.Currency != "" { // an account of an older version, which names none, opened with nothing
			a.OpeningBalance = money.New(int64(1000*i+version), a.Currency)
		}
		a.Name = fmt.Sprintf("%s v%d of %s", a.ID, version, a.OwnerID)
		ds.Accounts = append(ds.Accounts, a)
	}
	if len(ds.Accounts) == 0 {
		return ds
	}
	day := time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC)
	add := func(id string, on, other domain.Account, group string, amount int64) {
		ds.Transactions = append(ds.Transactions, domain.Transaction{ID: id, AccountID: on.ID, Desc: fmt.Sprintf("%s %d", id, amount), Date: day,
			Amount: money.New(amount, on.Currency), TransferAccountID: other.ID, TransferGroupID: group})
	}
	for i := range 14 {
		version := int64(r.IntN(4) / 3)
		on := ds.Accounts[r.IntN(len(ds.Accounts))]
		switch other := ds.Accounts[r.IntN(len(ds.Accounts))]; {
		case !pick(3):
		case i < 9:
			add(fmt.Sprintf("p%d", i), on, domain.Account{}, "", -int64(100+i)-20*version)
		case on.ID != other.ID:
			group := fmt.Sprintf("x%d", i)
			add(group+"a", on, other, group, -int64(5000+i)-20*version)
			add(group+"b", other, on, group, int64(7000+i)+20*version)
		}
	}
	return ds
}

// books says of every account, by its name and that of its owner, what is in it: the opening balance and each payment.
type books map[string][]string

// booksOf reads the accounts for which use holds. An account without a currency is in the main one.
func booksOf(t *testing.T, ds store.Dataset, use func(domain.Account) bool) books {
	t.Helper()
	people, names := map[string]string{domain.GroupOwnerID: "all"}, map[string]string{}
	for _, m := range ds.Members {
		people[m.ID] = m.Name
	}
	in := func(code string) string { return cmp.Or(code, mainOf(ds.Settings.BaseCurrency)) }
	for _, a := range ds.Accounts {
		names[a.ID] = fmt.Sprintf("%s, %s, %s", a.Name, people[a.OwnerID], in(a.Currency))
	}
	balances, err := ledger.Balances(ds.Accounts, ds.Transactions)
	if err != nil {
		t.Fatal(err)
	}
	out := books{}
	for _, a := range ds.Accounts {
		if !use(a) {
			continue
		}
		sum, lines := a.OpeningBalance.Amount, []string{fmt.Sprint("opening ", a.OpeningBalance.Amount)}
		for _, tx := range ds.Transactions {
			if tx.AccountID == a.ID {
				sum += tx.Amount.Amount
				lines = append(lines, fmt.Sprintf("%s %s with %q", tx.Desc, in(tx.Amount.Currency), names[tx.TransferAccountID]))
			}
		}
		if balances[a.ID].Amount != sum {
			t.Errorf("%s has %d, but its payments say %d", a.Name, balances[a.ID].Amount, sum)
		}
		if out[names[a.ID]] != nil {
			t.Errorf("%s is there twice", names[a.ID])
		}
		slices.Sort(lines)
		out[names[a.ID]] = lines
	}
	return out
}

// Whatever two households have, with whatever main currencies: each account of both is there once, with the payments of both
// and nothing else, a transfer still joins the same two accounts, and joining again adds nothing.
func TestRandomHouseholdsKeepTheirBooks(t *testing.T) {
	everyone := func(domain.Account) bool { return true }
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 8))
		a, b, c := randomHouse(r), randomHouse(r), randomHouse(r)
		target, source := written(t, a), written(t, b)
		ds, _ := merged(t, target, source)

		want := booksOf(t, a, everyone)
		for name, lines := range booksOf(t, b, everyone) {
			all := append(slices.Clone(want[name]), lines...)
			slices.Sort(all)
			want[name] = slices.Compact(all)
		}
		got := booksOf(t, ds, everyone)
		if !maps.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("seed %d:\n got %v\nwant %v", seed, got, want)
		}
		for i, account := range a.Accounts {
			if ds.Accounts[i].ID != account.ID || ds.Accounts[i].Name != account.Name || ds.Accounts[i].OpeningBalance.Amount != account.OpeningBalance.Amount {
				t.Fatalf("seed %d: %s of the target became %+v", seed, account.Name, ds.Accounts[i])
			}
		}

		// The third one in between changes nothing about that.
		three, _, err := Merge(written(t, ds), written(t, c), PreferTarget)
		if err != nil {
			t.Fatal(err)
		}
		again, report, err := Merge(three, source, PreferTarget)
		if err != nil || report.TotalAdded+report.Conflicts > 0 || string(again) != string(three) {
			t.Fatalf("seed %d: joined again after another one, %d are added and %d met another: %v", seed, report.TotalAdded, report.Conflicts, err)
		}
	}
}

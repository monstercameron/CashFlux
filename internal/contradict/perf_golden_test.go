// SPDX-License-Identifier: MIT

package contradict

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// updateGolden rewrites the pinned Check output. A performance change must
// never need it.
var updateGolden = flag.Bool("update-golden", false, "rewrite the contradict performance golden file")

// syntheticTransfers builds a deterministic ledger rich in transfers: grouped
// pairs, legacy ungrouped pairs, pairs whose legs disagree, same-direction
// cross-currency pairs, ambiguous legacy candidates, one-sided legs and plain
// spending, spread over several accounts and two time zones.
func syntheticTransfers(months int, seed uint64) Data {
	rng := rand.New(rand.NewPCG(seed, seed^0x2545f4914f6cdd1d))
	eastern := time.FixedZone("UTC-5", -5*60*60)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100000), Mask: "1234"},
		{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(500000), Mask: "5678"},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-30000), Mask: "9012"},
		{ID: "card-pos", Name: "Store Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(25000)},
		{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(80000, "EUR")},
		{ID: "brk", Name: "", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(1000000)},
	}
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -months, 0)
	var txns []domain.Transaction
	seq := 0
	add := func(t domain.Transaction) {
		seq++
		t.ID = fmt.Sprintf("t%05d", seq)
		if t.Amount.Currency == "" {
			t.Amount.Currency = "USD"
		}
		txns = append(txns, t)
	}
	pair := func(from, to string, a, b money.Money, at, at2 time.Time, group string) {
		add(domain.Transaction{AccountID: from, TransferAccountID: to, TransferGroupID: group, Amount: a, Date: at, Desc: "to " + to})
		add(domain.Transaction{AccountID: to, TransferAccountID: from, TransferGroupID: group, Amount: b, Date: at2, Desc: "from " + from})
	}
	for m := 0; m < months; m++ {
		first := start.AddDate(0, m, 0)
		for k := 0; k < 12; k++ {
			add(domain.Transaction{AccountID: "chk", Date: first.AddDate(0, 0, rng.IntN(28)), Payee: "Shop", Desc: "spend", Amount: usd(-int64(500 + rng.IntN(5000)))})
		}
		local := time.Date(first.Year(), first.Month(), 10, 20, 0, 0, 0, eastern)
		pair("chk", "sav", usd(-20000), usd(20000), local, local, fmt.Sprintf("g%d", m))
		pair("chk", "card", usd(-15000), usd(15000), first.AddDate(0, 0, 3), first.AddDate(0, 0, 5), "")
		pair("chk", "card-pos", usd(-8000), usd(-8000), first.AddDate(0, 0, 6), first.AddDate(0, 0, 6), fmt.Sprintf("p%d", m))
		if m%3 == 0 {
			pair("sav", "chk", usd(-7000), usd(6500), first.AddDate(0, 0, 12), first.AddDate(0, 0, 12), fmt.Sprintf("bad%d", m))
		}
		if m%4 == 1 {
			pair("chk", "eur", usd(-10000), money.New(-9000, "EUR"), first.AddDate(0, 0, 14), first.AddDate(0, 0, 14), fmt.Sprintf("fx%d", m))
			pair("chk", "eur", usd(-5000), money.New(4600, "EUR"), first.AddDate(0, 0, 15), first.AddDate(0, 0, 15), fmt.Sprintf("fxok%d", m))
		}
		if m%2 == 0 {
			// Two legacy candidates for one leg: the nearer one must win.
			add(domain.Transaction{AccountID: "brk", TransferAccountID: "chk", Amount: usd(3000), Date: first.AddDate(0, 0, 18), Desc: "near"})
			add(domain.Transaction{AccountID: "brk", TransferAccountID: "chk", Amount: usd(3000), Date: first.AddDate(0, 0, 21), Desc: "far"})
			add(domain.Transaction{AccountID: "chk", TransferAccountID: "brk", Amount: usd(-3000), Date: first.AddDate(0, 0, 19), Desc: "Transfer to x5678"})
		}
		if m%5 == 2 {
			add(domain.Transaction{AccountID: "sav", TransferAccountID: "chk", Amount: usd(-4000), Date: first.AddDate(0, 0, 22), Desc: "one-sided"})
			add(domain.Transaction{AccountID: "chk", TransferAccountID: "sav", TransferGroupID: fmt.Sprintf("lost%d", m), Amount: usd(-4100), Date: first.AddDate(0, 0, 23), Desc: "orphan leg"})
		}
		if m%6 == 5 {
			add(domain.Transaction{AccountID: "chk", TransferAccountID: "gone", Amount: usd(-900), Date: first.AddDate(0, 0, 24), Desc: "to a deleted account"})
		}
	}
	return Data{Accounts: accounts, Transactions: txns, Now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
}

// TestCheckGoldenEquivalence pins Check's full output over the synthetic
// transfer ledger, so the transfer-pairing index is proven output-identical.
func TestCheckGoldenEquivalence(t *testing.T) {
	got := Check(syntheticTransfers(36, 3))
	kinds := map[Kind]int{}
	for _, f := range got {
		kinds[f.Kind]++
	}
	if kinds[KindTransferLegsDisagree] == 0 || kinds[KindOneSidedTransfer] == 0 {
		t.Fatalf("synthetic ledger must exercise both transfer findings, got %v", kinds)
	}
	data, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", "check.golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if string(data) != string(want) {
		t.Fatalf("%s differs from the pinned output; a performance change must not alter results", path)
	}
}

func BenchmarkCheck(b *testing.B) {
	d := syntheticTransfers(240, 5)
	b.Logf("transactions: %d", len(d.Transactions))
	b.ReportAllocs()
	for b.Loop() {
		Check(d)
	}
}

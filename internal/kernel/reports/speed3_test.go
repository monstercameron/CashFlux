// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// crowd is a household with count transactions of ten years from a fixed seed, with everything that
// makes a figure hard: splits, refunds, linked and lost transfers, payments that look like one, two
// foreign currencies of which one has no rate, and an archived card.
func crowd(tb testing.TB, count int) *kerneltest.Fixture {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	if _, err := f.Do(tb.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.25})})
	}}); err != nil {
		tb.Fatal(err)
	}
	asset := func(id, code string, kind domain.AccountType) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: kind, Currency: code, OpeningBalance: money.Zero(code)}
	}
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.Zero("USD")}
	old := card
	old.ID, old.Name, old.Archived = "old", "Old card", true
	kerneltest.Seed(tb, f, kernel.Accounts, asset("chk", "USD", domain.TypeChecking), asset("sav", "USD", domain.TypeSavings), card, old,
		asset("eur", "EUR", domain.TypeChecking), asset("gbp", "GBP", domain.TypeCash))
	kerneltest.Seed(tb, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "bo", Name: "Bo"})
	var spending []string
	for i := range 24 {
		c := domain.Category{ID: fmt.Sprintf("c%02d", i), Name: fmt.Sprintf("Category %d", i), Kind: domain.KindExpense, Deductible: i%7 == 0}
		if i%3 != 0 {
			c.ParentID = fmt.Sprintf("c%02d", i/3*3)
		}
		if i%5 == 0 {
			c.CategoryClass = domain.ClassFixed
		}
		spending = append(spending, c.ID)
		kerneltest.Seed(tb, f, kernel.Categories, c)
	}
	kerneltest.Seed(tb, f, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome}, domain.Category{ID: "gig", Name: "Gigs", Kind: domain.KindIncome})
	random := rand.New(rand.NewPCG(361, 361))
	today := f.Today()
	code := map[string]string{"chk": "USD", "sav": "USD", "card": "USD", "old": "USD", "eur": "EUR", "gbp": "GBP"}
	accounts := []string{"chk", "chk", "chk", "card", "card", "sav", "old", "eur", "gbp"}
	var links []domain.TxnLink
	var all []domain.Transaction
	for i := 0; len(all) < count; i++ {
		id, at := fmt.Sprintf("t%06d", i), accounts[random.IntN(len(accounts))]
		t := domain.Transaction{ID: id, AccountID: at, Date: today.AddDate(0, 0, 20-random.IntN(3650)), Payee: fmt.Sprintf("Shop %d", random.IntN(200)), Cleared: true,
			CategoryID: spending[random.IntN(len(spending))], Amount: money.New(-int64(5+random.IntN(40))*100*int64(20+random.IntN(60))/100, code[at])}
		if random.IntN(3) == 0 {
			t.SetOwners([]string{"ann", "bo"}[:1+random.IntN(2)])
		}
		if random.IntN(12) == 0 {
			t.Tags = []string{"trip"}
		}
		all = append(all, t)
		last := &all[len(all)-1]
		again := func(suffix, account string, amount int64) domain.Transaction {
			other := *last
			other.ID, other.AccountID, other.Splits, other.Amount = id+suffix, account, nil, money.New(amount, last.Amount.Currency)
			return other
		}
		switch kind := random.IntN(40); {
		case kind < 5:
			last.CategoryID, last.Amount.Amount = []string{"pay", "gig"}[random.IntN(2)], int64(100000+random.IntN(300000))
		case kind < 7:
			half := last.Amount.Amount / 2
			last.CategoryID = ""
			last.Splits = []domain.CategorySplit{{CategoryID: spending[random.IntN(len(spending))], Amount: money.New(half, last.Amount.Currency)},
				{CategoryID: spending[random.IntN(len(spending))], MemberID: "bo", Amount: money.New(last.Amount.Amount-half, last.Amount.Currency)}}
		case kind == 7: // money back
			all = append(all, again("-back", at, -last.Amount.Amount/2))
			links = append(links, domain.TxnLink{ID: "l" + id, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{id, id + "-back"}})
		case kind == 8 && code[at] == "USD" && at != "sav": // a transfer
			last.CategoryID, last.TransferAccountID, last.TransferGroupID = "", "sav", id
			other := again("-to", "sav", -last.Amount.Amount)
			other.TransferAccountID = at
			all = append(all, other)
		case kind == 9 && code[at] == "USD" && at != "sav": // looks like one
			last.CategoryID = ""
			all = append(all, again("-twin", "sav", -last.Amount.Amount))
		case kind == 10:
			last.CategoryID = ""
		case kind == 11:
			last.ExcludeFromReports = true
		}
	}
	kerneltest.Seed(tb, f, kernel.Transactions, all...)
	kerneltest.Seed(tb, f, kernel.TxnLinks, links...)
	return f
}

func usual() View { return View{Time: Time{Kind: Months, Months: 12}} }

// oldLikely compares every transaction of the household with every other of its amount, as likelyTransfers
// did before it began with the payments that wait for a review.
func oldLikely(r *report) (Check, error) {
	out := Check{Kind: Transfers, Amount: r.zero()}
	aside, err := stored[reviewqueue.Resolutions](r.r, kernel.SettingValues, keyAsides)
	if err != nil {
		return out, err
	}
	maybe := transferpair.FindUnlinked(r.all, r.transferSides(), r.accounts).Maybe
	return out, r.book.Visit(r.span.period(), lookback.Out, func(entry lookback.Entry) error {
		t := entry.Transaction
		_, filed := r.category[t.CategoryID]
		if _, twin := maybe[t.ID]; !twin || filed || t.HasSplits() || t.Reviewed || aside.Suppressed(t.ID, r.now) {
			return nil
		}
		out.Count++
		if entry.NoRate {
			return nil
		}
		amount, err := entry.Amount()
		if err == nil {
			out.Amount, err = out.Amount.Add(amount)
		}
		return err
	})
}

func TestLikelyTransfersAsBefore(t *testing.T) {
	f := crowd(t, 1500)
	views := []View{usual(), {Time: Time{Kind: Months, Months: 3}}, {Time: Time{Kind: AllDays}}, {Time: Time{Kind: AllDays}, AccountIDs: []string{"chk", "old", "gbp"}},
		{Time: Time{Kind: AllDays}, MemberIDs: []string{"ann"}}}
	compare := func() (counts []int) {
		t.Helper()
		for i, view := range views {
			check, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Check, error) {
				facts, err := read(r, f.Now(), "")
				if err != nil {
					return Check{}, err
				}
				report, err := facts.reportOf(view)
				if err != nil {
					return Check{}, err
				}
				want, err := oldLikely(report)
				if err != nil {
					return Check{}, err
				}
				got, err := report.likelyTransfers()
				if err == nil && got != want {
					t.Errorf("view %d: %+v, was %+v", i, got, want)
				}
				return got, err
			})
			if err != nil {
				t.Fatal(err)
			}
			counts = append(counts, check.Count)
		}
		return counts
	}
	before := compare()
	if before[2] == 0 {
		t.Fatal("no payment looks like a transfer")
	}
	// Once every payment is reviewed nothing is left to compare.
	all, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	if err != nil {
		t.Fatal(err)
	}
	all = slices.Clone(all)
	for i := range all {
		all[i].Reviewed = true
	}
	kerneltest.Seed(t, f, kernel.Transactions, all...)
	for i, n := range compare() {
		if n != 0 {
			t.Errorf("view %d: %d payments wait after all were reviewed", i, n)
		}
	}
}

// BenchmarkOpen has the parts of opening the page, on records that are decoded already.
func BenchmarkOpen(b *testing.B) {
	f := crowd(b, 3000)
	now := f.Now()
	within := func(name string, work func(*testing.B, kernel.Reader)) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			if _, err := kernel.Query(b.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
				if _, err := kernel.List(r, kernel.Transactions); err != nil {
					return 0, err
				}
				b.ResetTimer()
				work(b, r)
				return 0, nil
			}); err != nil {
				b.Fatal(err)
			}
		})
	}
	facts := func(b *testing.B, r kernel.Reader) *facts {
		out, err := read(r, now, "")
		if err != nil {
			b.Fatal(err)
		}
		return out
	}
	within("read", func(b *testing.B, r kernel.Reader) {
		for b.Loop() {
			facts(b, r)
		}
	})
	within("report", func(b *testing.B, r kernel.Reader) {
		f := facts(b, r)
		for b.Loop() {
			if _, err := f.reportOf(usual()); err != nil {
				b.Fatal(err)
			}
		}
	})
	within("twins", func(b *testing.B, r kernel.Reader) {
		f := facts(b, r)
		for b.Loop() {
			f.sides = nil
			report := &report{facts: f, span: spanOf(usual().Time, f.today, f.first)}
			report.book, _ = f.books(View{}, time.Time{}, time.Time{})
			if _, err := report.likelyTransfers(); err != nil {
				b.Fatal(err)
			}
		}
	})
	within("summary", func(b *testing.B, r kernel.Reader) {
		for b.Loop() {
			f := facts(b, r)
			if _, _, err := f.summary(usual(), true); err != nil {
				b.Fatal(err)
			}
		}
	})
	within("reasons", func(b *testing.B, r kernel.Reader) {
		f := facts(b, r)
		for b.Loop() {
			report, sum, err := f.summary(usual(), true)
			if err != nil {
				b.Fatal(err)
			}
			if err := report.fillReasons(&sum); err != nil {
				b.Fatal(err)
			}
		}
	})
}

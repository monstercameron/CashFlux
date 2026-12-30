// SPDX-License-Identifier: MIT

package transactions_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// sorter knows some texts, and keeps what it was asked.
type sorter struct {
	knows  map[string]string
	off    bool
	fails  error
	most   int64
	asked  [][]string
	among  []string
	during func()
}

// Terms stand for categories only, as those of the real service do.
func (s *sorter) Terms(_ context.Context, job aidesk.Job) (aidesk.Terms, error) {
	return aidesk.Terms{To: "sorter", Standing: !s.off && job.Kind == aidesk.KindCategories, AtMost: s.most, Priced: true}, nil
}

func (s *sorter) Send(_ context.Context, job aidesk.Job) (aidesk.Reply, error) {
	s.asked, s.among = append(s.asked, job.Lines), job.Categories
	if s.during != nil {
		s.during()
	}
	if s.fails != nil {
		return aidesk.Reply{}, s.fails
	}
	out := aidesk.Reply{Picks: map[int]string{}, Reached: true, Tokens: 100, Cost: 4200}
	for i, text := range job.Lines {
		if name := s.knows[text]; name != "" {
			out.Picks[i] = name
		}
	}
	return out, nil
}

func asks(t testing.TB, api transactions.API) int {
	t.Helper()
	found, err := api.AskSmart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// What neither a rule nor the past knows is asked about once, and what the service is sure of is suggested.
func TestAskSmart(t *testing.T) {
	f, _ := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spent("mystery-2", "XJ99", "", day(15), 9_00), spent("back", "MOVIES", "", day(15), -9_00), spent("wage", "GIG", "", day(15), 9_00))
	s := &sorter{knows: map[string]string{"XJ99": "Fun", "MOVIES": "Fun", "GIG": "Salary"}, most: 10_000}
	api := transactions.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, s))
	same(t, "found", asks(t, api), 3)
	first := slices.Sorted(slices.Values(s.asked[0]))
	same(t, "asked about", first, []string{"GIG", "MOVIES", "Payment", "Shoe Shop", "XJ99"})
	same(t, "to choose from", s.among, []string{"Eating", "Fun", "Groceries", "Salary"})
	fun := transactions.Suggestion{CategoryID: "fun", Category: "Fun", Why: transactions.WhySmart}
	same(t, "suggested", *filing(t, api, "mystery", transactions.View{}).Suggested, fun)
	same(t, "money back", *filing(t, api, "back", transactions.View{}).Suggested, fun)
	if got := filing(t, api, "wage", transactions.View{}).Suggested; got != nil {
		t.Errorf("money out belongs to no income: %+v", got)
	}
	same(t, "not filed by itself", record(t, f, kernel.Transactions, "mystery").CategoryID, "")

	same(t, "asked again", []int{asks(t, api), len(s.asked)}, []int{0, 1})
	kerneltest.Seed(t, f, kernel.Transactions, spent("new", "NEW", "", day(16), 1_00))
	asks(t, api)
	same(t, "only what is new", s.asked[1], []string{"NEW"})
	same(t, "the old answer stays", *filing(t, api, "mystery", transactions.View{}).Suggested, fun)

	// With another category, what had no answer may get one.
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "shoes", Name: "Shoes", Kind: domain.KindExpense})
	asks(t, api)
	same(t, "with another category", slices.Sorted(slices.Values(s.asked[2])), []string{"NEW", "Payment", "Shoe Shop"})

	// A rule and the past come first.
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "mystery"), CategoryID: "groceries"}))
	same(t, "the past", filing(t, api, "mystery-2", transactions.View{}).Suggested.Why, transactions.WhyBefore)

	spending, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (aibudget.Spending, error) { return aibudget.Read(r, f.Kernel.Now()) })
	if err != nil || spending.Booked != 3*4200 || spending.Open != 0 {
		t.Errorf("booked %+v, %v", spending, err)
	}
}

func TestAskSmartStaysQuiet(t *testing.T) {
	f, plain := household(t)
	same(t, "without a service", asks(t, plain), 0)
	s := &sorter{off: true, most: 10_000}
	api := transactions.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, s))
	same(t, "while it is off", []int{asks(t, api), len(s.asked)}, []int{0, 0})

	// It fails, and nothing is asked for a minute.
	s.off, s.fails = false, errors.New("no answer")
	s.during = func() {
		if found, err := api.AskSmart(t.Context()); found != 0 || err != nil {
			t.Errorf("a second request: %d, %v", found, err)
		}
	}
	if _, err := api.AskSmart(t.Context()); !errors.Is(err, s.fails) {
		t.Errorf("got %v", err)
	}
	s.fails, s.during = nil, nil
	same(t, "right after", []int{asks(t, api), len(s.asked)}, []int{0, 1})
	f.Clock.Set(f.Clock.Now().Add(time.Minute))
	asks(t, api)
	same(t, "a minute later", len(s.asked), 2)

	// The limit for the month is spent.
	kerneltest.Seed(t, f, kernel.Transactions, spent("new", "NEW", "", day(16), 1_00))
	done(t)(f.Kernel.Do(t.Context(), kernel.Command{Name: "test.limit", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		now, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		now.AISpendCapUSD = 0.000001 // float: how the settings keep it
		return kernel.PutSettings(tx, now)
	}}))
	same(t, "over the limit", []int{asks(t, api), len(s.asked)}, []int{0, 2})
}

func TestAskSmartRefusesViewer(t *testing.T) {
	f, _ := household(t)
	s := &sorter{knows: map[string]string{"XJ99": "Fun"}, most: 10_000}
	api := transactions.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, s))
	f.Identity.Become(domain.RoleViewer)
	same(t, "viewer asks nothing", []int{asks(t, api), len(s.asked)}, []int{0, 0})
}

func BenchmarkAskSmartUnavailable(b *testing.B) {
	f, _ := household(b, func(c *kernel.Config) { c.VerifyReads = false; c.Reactions = nil })
	f.Broken("some splits miss a cent on purpose", integrity.CheckSplitSum)
	all, links := transactions.TenYears(3000)
	kerneltest.Seed(b, f, kernel.Transactions, all...)
	kerneltest.Seed(b, f, kernel.TxnLinks, links...)
	api := transactions.New(f.Kernel)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if n, err := api.AskSmart(b.Context()); err != nil || n != 0 {
			b.Fatalf("AskSmart = %d, %v", n, err)
		}
	}
}

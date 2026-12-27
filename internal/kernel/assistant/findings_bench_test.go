// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedLargeHousehold(tb testing.TB, n int) *home {
	tb.Helper()
	h := household(tb)
	card := account("card2", "Travel card", domain.TypeCreditCard, usd(-120000))
	card.DueDayOfMonth = 15
	card.MinPayment = usd(4500)
	loan := account("loan1", "Car loan", domain.TypeCreditCard, usd(-850000))
	loan.DueDayOfMonth = 22
	loan.MinPayment = usd(32000)
	eurAcct := account("eur1", "Euro account", domain.TypeChecking, money.New(150000, "EUR"))
	kerneltest.Seed(tb, h.Fixture, kernel.Accounts, card, loan, eurAcct)
	kerneltest.Seed(tb, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent-r", Label: "Landlord", Amount: usd(-100000), Cadence: domain.CadenceMonthly, NextDue: day(3, 2).AddDate(-2, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "net-r", Label: "Internet", Amount: usd(-6500), Cadence: domain.CadenceMonthly, NextDue: day(3, 10).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "gym-r", Label: "Gym", Amount: usd(-4000), Cadence: domain.CadenceWeekly, NextDue: day(3, 1).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "card2-r", Label: "Travel card payment", Amount: usd(-4500), Cadence: domain.CadenceMonthly, NextDue: day(3, 15).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "loan1-r", Label: "Car loan payment", Amount: usd(-32000), Cadence: domain.CadenceMonthly, NextDue: day(3, 22), AccountID: "chk"},
	)
	list := make([]domain.Transaction, n)
	accts := []string{"chk", "sav", "visa", "card2", "loan1"}
	cats := []string{"food", "rent", "fun", ""}
	for i := range list {
		on := day(3, 18).AddDate(0, 0, -(i*10)/9)
		acct := accts[i%len(accts)]
		amt := usd(int64(-1000 - (i*37)%6500))
		cat := cats[i%4]
		if i%17 == 0 {
			amt = usd(int64(20000 + (i*13)%50000))
			cat = "pay"
		} else if i%29 == 0 {
			acct = "eur1"
			amt = money.New(int64(-1500-(i*19)%4000), "EUR")
		} else if i%43 == 0 {
			cat = ""
		}
		if i%101 == 0 && acct != "eur1" {
			amt = usd(-55000)
			if cat == "pay" {
				cat = "food"
			}
		}
		list[i] = domain.Transaction{
			ID:         fmt.Sprintf("tx-%04d", i),
			AccountID:  acct,
			Date:       on,
			Payee:      fmt.Sprintf("Merchant %d", i%45),
			Desc:       fmt.Sprintf("Merchant %d purchase", i%45),
			CategoryID: cat,
			Amount:     amt,
			Reviewed:   true,
		}
	}
	kerneltest.Seed(tb, h.Fixture, kernel.Transactions, list...)
	return h
}

func BenchmarkFindingsSummary3000(b *testing.B) {
	h := seedLargeHousehold(b, 3000)
	s := service{k: h.Kernel, outside: Outside{Talker: h.service}}
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, err := kernel.Query(b.Context(), h.Kernel, func(r kernel.Reader) (found, error) {
				bk, err := readPageBooks(r, h.Kernel.Now())
				if err != nil {
					return found{}, err
				}
				return bk.computeFindings()
			})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("warm", func(b *testing.B) {
		if _, err := s.FindingsSummary(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.FindingsSummary(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

type assistantCountingStore struct {
	kernel.Storage
	history atomic.Int64
}

func (c *assistantCountingStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == kernel.History.Table() {
		c.history.Add(1)
	}
	return c.Storage.List(ctx, at, table)
}

func TestPageWithoutFindingsMatchesPageAndSkipsDebtsOnLargeHousehold(t *testing.T) {
	h := seedLargeHousehold(t, 3000)
	// Add a transfer pair, a refund pair, and a split in last month so readPageStart is verified on all mixed kinds.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tr-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tr1", Date: day(2, 10), Payee: "Transfer", Amount: usd(-20_000)},
		domain.Transaction{ID: "tr-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tr1", Date: day(2, 10), Payee: "Transfer", Amount: usd(20_000)},
		domain.Transaction{ID: "buy-ref", AccountID: "chk", CategoryID: "food", Date: day(2, 12), Payee: "Market", Amount: usd(-15_000)},
		domain.Transaction{ID: "ret-ref", AccountID: "chk", CategoryID: "food", Date: day(2, 14), Payee: "Market", Amount: usd(5_000)},
		domain.Transaction{ID: "split-tx", AccountID: "chk", Date: day(2, 15), Payee: "Store", Amount: usd(-9_000),
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-6_000)}, {CategoryID: "fun", Amount: usd(-3_000)}}},
	)
	kerneltest.Seed(t, h.Fixture, kernel.TxnLinks,
		domain.TxnLink{ID: "lnk-ref", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-ref", "ret-ref"}},
	)
	counting := &assistantCountingStore{Storage: h.Store}
	k, err := kernel.New(kernel.Config{Storage: counting, Clock: h.Clock, Identity: h.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	s := service{k: k, outside: Outside{Talker: h.service}}
	base, err := s.PageWithoutFindings(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if counting.history.Load() != 0 {
		t.Fatalf("PageWithoutFindings read History %d times, want 0", counting.history.Load())
	}
	// Compare starters against full readPageBooks.starters().
	wantStarters, err := kernel.Query(t.Context(), k, func(r kernel.Reader) ([]Fact, error) {
		pb, err := readPageBooks(r, k.Now())
		if err != nil {
			return nil, err
		}
		return pb.starters()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(base.Starters, wantStarters) {
		t.Fatalf("starters mismatch:\n got=%+v\nwant=%+v", base.Starters, wantStarters)
	}
}

func BenchmarkPageWithoutFindings3000(b *testing.B) {
	h := seedLargeHousehold(b, 3000)
	k, err := kernel.New(kernel.Config{Storage: h.Store, Clock: h.Clock, Identity: h.Identity, VerifyReads: false})
	if err != nil {
		b.Fatal(err)
	}
	s := service{k: k, outside: Outside{Talker: h.service}}
	if _, err := s.PageWithoutFindings(b.Context(), View{}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.PageWithoutFindings(b.Context(), View{}); err != nil {
			b.Fatal(err)
		}
	}
}

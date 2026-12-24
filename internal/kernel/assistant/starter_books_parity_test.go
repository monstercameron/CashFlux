// SPDX-License-Identifier: MIT

package assistant

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestStarterBooksParityAcrossHouseholds(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *home)
	}{
		{
			name: "zero-based budget with last month spending and bills",
			setup: func(t *testing.T, h *home) {
				kerneltest.Seed(t, h.Fixture, kernel.Budgets,
					domain.Budget{ID: "b-rent", Name: "Rent", CategoryID: "rent", Period: domain.PeriodMonthly, Limit: usd(100000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
					domain.Budget{ID: "b-fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(150000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID},
				)
				h.set(t, func(s *settings.Settings) { s.BudgetMethodology = "zero_based" })
			},
		},
		{
			name: "several currencies including missing rate",
			setup: func(t *testing.T, h *home) {
				kerneltest.Seed(t, h.Fixture, kernel.Accounts,
					account("eur", "Euro Cash", domain.TypeChecking, money.New(100000, "EUR")),
					account("chf", "Swiss Vault", domain.TypeSavings, money.New(50000, "CHF")),
				)
				kerneltest.Seed(t, h.Fixture, kernel.Transactions,
					domain.Transaction{ID: "t-eur", AccountID: "eur", Date: day(2, 10), Payee: "Bistro", Desc: "Bistro", Amount: money.New(-12000, "EUR"), CategoryID: "food", Reviewed: true},
					domain.Transaction{ID: "t-chf", AccountID: "chf", Date: day(2, 11), Payee: "Train", Desc: "Train", Amount: money.New(-9000, "CHF"), CategoryID: "food", Reviewed: true},
				)
				kerneltest.Seed(t, h.Fixture, kernel.Recurring,
					domain.Recurring{ID: "sub-chf", Label: "Swiss Rail", AccountID: "chf", CategoryID: "food", Amount: money.New(-5000, "CHF"), Cadence: domain.CadenceMonthly, NextDue: day(3, 20)},
				)
				h.set(t, func(s *settings.Settings) {
					s.BaseCurrency, s.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.10})
				})
			},
		},
		{
			name: "nothing entered (empty household)",
			setup: func(t *testing.T, h *home) {
				h.do(t, func(tx *kernel.Tx) error {
					for _, id := range []string{"chk", "sav", "visa"} {
						if _, err := kernel.Delete(tx, kernel.Accounts, id); err != nil {
							return err
						}
					}
					if _, err := kernel.Delete(tx, kernel.Recurring, "power"); err != nil {
						return err
					}
					txns, err := kernel.List(tx, kernel.Transactions)
					if err != nil {
						return err
					}
					for _, txn := range txns {
						if _, err := kernel.Delete(tx, kernel.Transactions, txn.ID); err != nil {
							return err
						}
					}
					return nil
				})
			},
		},
		{
			name: "nothing entered (accounts exist, no transactions or bills)",
			setup: func(t *testing.T, h *home) {
				h.do(t, func(tx *kernel.Tx) error {
					if _, err := kernel.Delete(tx, kernel.Recurring, "power"); err != nil {
						return err
					}
					txns, err := kernel.List(tx, kernel.Transactions)
					if err != nil {
						return err
					}
					for _, txn := range txns {
						if _, err := kernel.Delete(tx, kernel.Transactions, txn.ID); err != nil {
							return err
						}
					}
					return nil
				})
			},
		},
		{
			name: "bills overdue with paused bill and debt minimum behind",
			setup: func(t *testing.T, h *home) {
				loan := account("loan", "Auto Loan", domain.TypeLoan, usd(200000))
				loan.MinPayment = usd(25000)
				loan.DueDayOfMonth = 5
				kerneltest.Seed(t, h.Fixture, kernel.Accounts, loan)
				kerneltest.Seed(t, h.Fixture, kernel.Recurring,
					domain.Recurring{ID: "late", Label: "Late bill", AccountID: "chk", Amount: usd(-9500), Cadence: domain.CadenceMonthly, NextDue: day(3, 8)},
					domain.Recurring{ID: "paused", Label: "Gym", AccountID: "chk", Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: day(3, 19), Paused: true},
				)
			},
		},
		{
			name: "subscription fallback when fewer than three starters",
			setup: func(t *testing.T, h *home) {
				h.do(t, func(tx *kernel.Tx) error {
					if _, err := kernel.Delete(tx, kernel.Recurring, "power"); err != nil {
						return err
					}
					txns, err := kernel.List(tx, kernel.Transactions)
					if err != nil {
						return err
					}
					for _, txn := range txns {
						if _, err := kernel.Delete(tx, kernel.Transactions, txn.ID); err != nil {
							return err
						}
					}
					return nil
				})
				kerneltest.Seed(t, h.Fixture, kernel.Recurring,
					domain.Recurring{ID: "stream", Label: "Netflix", AccountID: "chk", CategoryID: "fun", Amount: usd(-1599), Cadence: domain.CadenceMonthly, NextDue: day(5, 10)},
				)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := household(t)
			tc.setup(t, h)
			svc := service{k: h.Kernel, outside: Outside{Talker: h.service}}
			full, err := svc.Page(t.Context(), View{})
			if err != nil {
				t.Fatalf("Page: %v", err)
			}
			base, err := svc.PageWithoutFindings(t.Context(), View{})
			if err != nil {
				t.Fatalf("PageWithoutFindings: %v", err)
			}
			sum, err := svc.FindingsSummary(t.Context())
			if err != nil {
				t.Fatalf("FindingsSummary: %v", err)
			}
			base.Findings, base.First, base.Unchecked = sum.Findings, sum.First, sum.Unchecked
			if !reflect.DeepEqual(base, full) {
				t.Fatalf("merged Page differs:\ngot:  %+v\nwant: %+v", base, full)
			}
			_, err = kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (struct{}, error) {
				pb, err := readPageBooks(r, h.Kernel.Now())
				if err != nil {
					return struct{}{}, err
				}
				sb, err := readStarterBooks(r, h.Kernel.Now())
				if err != nil {
					return struct{}{}, err
				}
				wantStarters, err := pb.starters()
				if err != nil {
					return struct{}{}, err
				}
				gotStarters, err := sb.starters()
				if err != nil {
					return struct{}{}, err
				}
				if !reflect.DeepEqual(gotStarters, wantStarters) {
					t.Errorf("starters differ:\ngot:  %+v\nwant: %+v", gotStarters, wantStarters)
				}
				bills, _, err := pb.billsUntil(monthEnd(pb.Today))
				if err != nil {
					return struct{}{}, err
				}
				gotHas, err := sb.hasBillsUntil(monthEnd(sb.Today))
				if err != nil {
					return struct{}{}, err
				}
				if gotHas != (len(bills) > 0) {
					t.Errorf("hasBillsUntil=%v, want %v (%d bills)", gotHas, len(bills) > 0, len(bills))
				}
				return struct{}{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

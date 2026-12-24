// SPDX-License-Identifier: MIT

package studio

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func TestReadTileMatchesFullRead(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }

	seed := func(t *testing.T, customMol []domain.Molecule) (*kerneltest.Fixture, service) {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(now)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.2})})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Alex"})
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: "m1"},
			domain.Account{ID: "eur-a", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OwnerID: "m1"},
			domain.Account{ID: "gbp-a", Name: "Pound", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP", OwnerID: "m1"},
			domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Scope: domain.ScopeShared},
			domain.Account{ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
		)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "food", Name: "Food"},
			domain.Category{ID: "biz", Name: "Business"},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "inc", AccountID: "chk", Date: d(6, 1), Payee: "Job", Amount: money.New(5000_00, "USD")},
			domain.Transaction{ID: "eur", AccountID: "eur-a", Date: d(6, 2), Payee: "Euro", Amount: money.New(-100_00, "EUR"), CategoryID: "food", Tags: []string{"business"}},
			domain.Transaction{ID: "gbp", AccountID: "gbp-a", Date: d(6, 2), Payee: "NoRate", Amount: money.New(-50_00, "GBP"), CategoryID: "food"},
			domain.Transaction{ID: "exp", AccountID: "chk", Date: d(6, 5), Payee: "Laptop", Amount: money.New(-400_00, "USD"), CategoryID: "biz", Tags: []string{"business"}},
			domain.Transaction{ID: "ref", AccountID: "chk", Date: d(6, 6), Payee: "Laptop", Amount: money.New(150_00, "USD"), CategoryID: "biz"},
			domain.Transaction{ID: "spl", AccountID: "chk", Date: d(6, 6), Payee: "Store", Amount: money.New(-200_00, "USD"), Tags: []string{"business"}, Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: money.New(-120_00, "USD")},
				{CategoryID: "biz", Amount: money.New(-80_00, "USD")},
			}},
			domain.Transaction{ID: "tr1", AccountID: "chk", Date: d(6, 7), Amount: money.New(-250_00, "USD"), TransferAccountID: "sav", TransferGroupID: "g1"},
			domain.Transaction{ID: "tr2", AccountID: "sav", Date: d(6, 7), Amount: money.New(250_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g1"},
			domain.Transaction{ID: "arch1", AccountID: "arch", Date: d(6, 8), Payee: "OldFee", Amount: money.New(-10_00, "USD")},
			domain.Transaction{ID: "fut", AccountID: "chk", Date: d(6, 28), Payee: "Future", Amount: money.New(-300_00, "USD"), Tags: []string{"business"}},
			domain.Transaction{ID: "prev-inc", AccountID: "chk", Date: d(5, 1), Payee: "Job", Amount: money.New(4500_00, "USD")},
			domain.Transaction{ID: "prev-exp", AccountID: "chk", Date: d(5, 10), Payee: "Rent", Amount: money.New(-2000_00, "USD")},
		)
		kerneltest.Seed(t, f, kernel.TxnLinks,
			domain.TxnLink{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp", "ref"}},
		)
		if len(customMol) > 0 {
			kerneltest.Seed(t, f, kernel.Molecules, customMol...)
		}
		svc := service{k: f.Kernel}
		saved := []Draft{
			{ID: "us:kpi", Title: "Surplus", Kind: Figure, Time: ThisMonth, Width: Small,
				Lines: []Line{{Formula: "income - expense", Below: "this month"}}},
			{ID: "us:kpi-below", Title: "With note", Kind: Figure, Time: ThisMonth, Width: Small,
				Lines: []Line{{Formula: "cashflow_net", Below: "month {{month}}"}}},
			{ID: "us:flow", Title: "Flow", Kind: Chart, Time: ThisMonth, Width: Half,
				Chart: ChartOf{Over: Flow, Months: 3}},
			{ID: "us:save", Title: "Savings rate", Kind: Chart, Time: ThisMonth, Width: Half,
				Chart: ChartOf{Over: OfFigure, Formula: "savings_rate", Months: 3}},
			{ID: "us:list", Title: "Business", Kind: Records, Time: AnyTime, Width: Half,
				List: List{Of: Transactions, Tag: "business", Rows: 5}},
		}
		for _, draft := range saved {
			if _, err := svc.AddTile(t.Context(), draft); err != nil {
				t.Fatalf("AddTile(%s): %v", draft.ID, err)
			}
		}
		// Add a damaged tile placement too.
		kerneltest.Seed(t, f, kernel.Placements, domain.Placement{ID: "t-bad", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "Bad", Graph: json.RawMessage(`{"lines":5}`)}})
		return f, svc
	}

	check := func(t *testing.T, f *kerneltest.Fixture, svc service, view View) {
		t.Helper()
		for _, id := range []string{"us:kpi", "us:kpi-below", "us:flow", "us:save", "us:list", "t-bad"} {
			got, err := svc.Tile(t.Context(), id, view)
			if err != nil {
				t.Fatalf("Tile(%s): %v", id, err)
			}
			want, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Shown, error) {
				m, err := read(r, now, view.MemberID)
				if err != nil {
					return Shown{}, err
				}
				if unread, ok := m.made.UnreadTile(id); ok {
					return Shown{ID: unread.ID, Title: unread.Title, Width: Half, Today: m.today, Trouble: damaged(unread)}, nil
				}
				tile, err := m.saved(id)
				if err != nil {
					return Shown{}, err
				}
				out, err := m.tile(tile, view)
				out.Steps = nil
				return out, err
			})
			if err != nil {
				t.Fatalf("ref read(%s): %v", id, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Tile(%s, member=%q) mismatch:\ngot:  %+v\nwant: %+v", id, view.MemberID, got, want)
			}
		}
	}

	t.Run("default", func(t *testing.T) {
		f, svc := seed(t, nil)
		check(t, f, svc, View{})
		check(t, f, svc, View{MemberID: "m1"})
	})
	t.Run("overridden molecule falls back to full read", func(t *testing.T) {
		f, svc := seed(t, []domain.Molecule{{Name: "cashflow_net", Title: "Double net", Formula: "(income - expense) * 2"}})
		check(t, f, svc, View{})
	})
}

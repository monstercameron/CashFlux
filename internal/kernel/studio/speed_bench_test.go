// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

type studioCountingStore struct {
	kernel.Storage
	workflows atomic.Int64
	budgets   atomic.Int64
	goals     atomic.Int64
	artifacts atomic.Int64
	recurring atomic.Int64
}

func (s *studioCountingStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	switch table {
	case kernel.Workflows.Table():
		s.workflows.Add(1)
	case kernel.Budgets.Table():
		s.budgets.Add(1)
	case kernel.Goals.Table():
		s.goals.Add(1)
	case kernel.Artifacts.Table():
		s.artifacts.Add(1)
	case kernel.Recurring.Table():
		s.recurring.Add(1)
	}
	return s.Storage.List(ctx, at, table)
}

func TestOpenWallStartSkipsSecondaryBoardsAndMatchesOpenWall(t *testing.T) {
	f := seedStudio3000(t)
	// Place the first 4 flow/light tiles on Home so Board 0 has only light/flow tiles and
	// remaining tiles (net_worth, 24m networth chart, P&L table) stand on the second board.
	svc0 := New(f.Kernel, Deeds{}).(service)
	if _, err := svc0.do(t.Context(), "test.place", func(tx *kernel.Tx, m *moment) error {
		for _, id := range []string{"us:surplus", "us:cashflow", "us:freelance", "us:savings"} {
			if err := m.made.PlaceOn(tx, id, []string{HomeID}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	counting := &studioCountingStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: counting, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	svc := New(k, Deeds{}).(service)
	start, err := svc.OpenWallStart(t.Context(), TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if start.Complete {
		t.Fatalf("expected Complete=false with 2 boards and own figures")
	}
	if got := counting.workflows.Load() + counting.budgets.Load() + counting.goals.Load() + counting.recurring.Load(); got != 0 {
		t.Fatalf("OpenWallStart read non-flow tables: workflows=%d budgets=%d goals=%d recurring=%d, want all 0",
			counting.workflows.Load(), counting.budgets.Load(), counting.goals.Load(), counting.recurring.Load())
	}
	full, err := svc.OpenWall(t.Context(), TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(start.Tiles, full.Tiles) {
		t.Fatalf("OpenWallStart Tiles != OpenWall Tiles")
	}
	if start.Page.OwnFigures != full.Page.OwnFigures || start.Page.Used != full.Page.Used || len(start.Page.Tiles) != len(full.Page.Tiles) {
		t.Fatalf("OpenWallStart Page header mismatch: got=(own=%d used=%d tiles=%d) want=(%d,%d,%d)",
			start.Page.OwnFigures, start.Page.Used, len(start.Page.Tiles), full.Page.OwnFigures, full.Page.Used, len(full.Page.Tiles))
	}
	if len(start.Shown) != 4 {
		t.Fatalf("OpenWallStart evaluated %d tiles, want 4 (Board 0 only)", len(start.Shown))
	}
	for _, row := range start.Tiles.Boards[0].Tiles {
		if !reflect.DeepEqual(start.Shown[row.ID], full.Shown[row.ID]) {
			t.Errorf("Board 0 tile %s Shown mismatch between OpenWallStart and OpenWall", row.ID)
		}
	}
}

func TestOpenWallSkipsWorkflowsAndReady(t *testing.T) {
	f := seedStudio3000(t)
	// Add a CHF account + a broken custom molecule so ownTroubles parity is exercised.
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chf", Name: "Swiss", OwnerID: "m1", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(5_000, "CHF")},
	)
	kerneltest.Seed(t, f, kernel.Molecules,
		domain.Molecule{Name: "broken_fig", Title: "Broken figure", Formula: "no_such_var + 1", Shown: "number"},
	)
	counting := &studioCountingStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: counting, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	svc := New(k, Deeds{}).(service)
	opened, err := svc.OpenWall(t.Context(), TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if got := counting.workflows.Load(); got != 0 {
		t.Fatalf("OpenWall read workflows %d times, want 0", got)
	}
	// Verify own-figure troubles match Page and Ready matches uncached computation.
	wantPage, err := svc.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opened.Page, wantPage) {
		t.Fatalf("OpenWall Page mismatch:\n got=%+v\nwant=%+v", opened.Page, wantPage)
	}
	var sawBroken, sawNoRate bool
	for _, tr := range opened.Page.Troubles {
		if tr.Figure && tr.ID == "broken_fig" {
			sawBroken = true
		}
		if tr.Figure && tr.Kind == NoRate {
			sawNoRate = true
		}
	}
	if !sawBroken || !sawNoRate {
		t.Fatalf("expected broken and no-rate own-figure troubles, got %+v", opened.Page.Troubles)
	}
	// Verify bounded lookback in OpenWall matches unbounded lookback on the same 3,000-txn household.
	unbounded, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (pageWithShownResult, error) {
		m, err := read(r, f.Clock.Now(), "")
		if err != nil {
			return pageWithShownResult{}, err
		}
		if _, err := m.lines(lookback.Asked{}); err != nil {
			return pageWithShownResult{}, err
		}
		page, shown, err := m.pageWithShown()
		return pageWithShownResult{page: page, shown: shown}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	unbounded.page.CanEdit = opened.Page.CanEdit
	if !reflect.DeepEqual(opened.Page, unbounded.page) || !reflect.DeepEqual(opened.Shown, unbounded.shown) {
		t.Fatalf("bounded lookback OpenWall mismatch against unbounded")
	}
}

// TestBoundedLookbackCompareAndPrevParity pins two lookback bound regressions found by 2,000-household
// differential testing: Compare + report_prev_spend on ThisYear/LastMonth, OfFigure starting in a
// 31-day month (March -> Jan 29), and calling overMonths on a wider window after pageWithShown.
func TestBoundedLookbackCompareAndPrevParity(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	today := time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "y2024", AccountID: "chk", CategoryID: "food", Date: time.Date(2024, time.June, 15, 12, 0, 0, 0, time.UTC), Amount: money.New(-4_000, "USD")},
		domain.Transaction{ID: "y2025", AccountID: "chk", CategoryID: "food", Date: time.Date(2025, time.June, 15, 12, 0, 0, 0, time.UTC), Amount: money.New(-6_000, "USD")},
		domain.Transaction{ID: "jan29", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.January, 29, 12, 0, 0, 0, time.UTC), Amount: money.New(-2_500, "USD")},
		domain.Transaction{ID: "sep26", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.September, 15, 12, 0, 0, 0, time.UTC), Amount: money.New(-3_500, "USD")},
		domain.Transaction{ID: "dec26", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC), Amount: money.New(-8_000, "USD")},
	)
	svc := New(f.Kernel, Deeds{}).(service)
	for _, d := range []Draft{
		{ID: "us:yr-prev", Title: "Year prev", Kind: Figure, Width: Half, Time: ThisYear, Lines: []Line{{Formula: "report_prev_spend", Compare: true}}},
		{ID: "us:lm-prev", Title: "Last prev", Kind: Figure, Width: Half, Time: LastMonth, Lines: []Line{{Formula: "report_prev_spend", Compare: true}}},
		{ID: "us:mar-chart", Title: "10m prev", Kind: Chart, Width: Full, Time: ThisMonth, Chart: ChartOf{Over: OfFigure, Formula: "report_prev_spend", Months: 10}},
	} {
		if _, err := svc.AddTile(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		mBound, err := read(r, today, "")
		if err != nil {
			return 0, err
		}
		mFull, err := read(r, today, "")
		if err != nil {
			return 0, err
		}
		if _, err := mFull.lines(lookback.Asked{}); err != nil {
			return 0, err
		}
		bp, bs, err := mBound.pageWithShown()
		if err != nil {
			return 0, err
		}
		fp, fs, err := mFull.pageWithShown()
		if err != nil {
			return 0, err
		}
		if !reflect.DeepEqual(bp, fp) || !reflect.DeepEqual(bs, fs) {
			t.Errorf("bounded pageWithShown mismatch against unbounded")
		}
		// Asking overMonths for 36 months after bounded pageWithShown must widen and match unbounded.
		wide := mFull.months(36)
		bd, bm, be := mBound.overMonths("report_prev_spend", wide)
		fd, fm, fe := mFull.overMonths("report_prev_spend", wide)
		if (be != nil) != (fe != nil) || !reflect.DeepEqual(bd, fd) || !reflect.DeepEqual(bm, fm) {
			t.Errorf("widened overMonths mismatch: err=(%v,%v)", be, fe)
		}
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The wall counts only the payments its tiles need. What was spent at one shop in 90 days and what was spent
// last month need more than the month of the tile and the days it is compared with.
func TestTheWallCountsAsFarBackAsItsFiguresDo(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Clock.Set(time.Date(2026, time.December, 28, 12, 0, 0, 0, time.UTC))
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	for _, paid := range []struct {
		id    string
		month time.Month
		day   int
		cents int64
	}{{"start", time.August, 3, 100}, {"oct2", time.October, 2, 70_000}, {"oct20", time.October, 20, 4_000}, {"nov", time.November, 10, 5_000}, {"dec", time.December, 9, 6_000}} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: paid.id, AccountID: "chk", Payee: "Market",
			Date: time.Date(2026, paid.month, paid.day, 0, 0, 0, 0, time.UTC), Amount: money.New(-paid.cents, "USD")})
	}
	svc := New(f.Kernel, Deeds{}).(service)
	want := map[string][2]int64{ // now, and what it is compared with
		"assistant_top_merchant": {85_000, 79_000}, "assistant_spend_prev": {5_000, 74_000}, "assistant_spend_pace": {5_000, 74_000},
	}
	for name := range want {
		if _, err := svc.AddTile(t.Context(), Draft{ID: "us:" + name, Title: name, Kind: Figure, Width: Half, Time: OnPage, Lines: []Line{{Formula: name, Compare: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	wall, err := svc.OpenWall(t.Context(), TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for name, cents := range want {
		line := wall.Shown["us:"+name].Lines[0]
		if line.Value.Money.Amount != cents[0] || line.Before == nil || line.Before.Money.Amount != cents[1] {
			t.Errorf("%s = %+v and before that %+v, want %v", name, line.Value, line.Before, cents)
		}
	}
}

func seedStudio3000(tb testing.TB) *kerneltest.Fixture {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	today := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	f.Store.Write(tb, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	kerneltest.Seed(tb, f, kernel.Members,
		domain.Member{ID: "m1", Name: "Marcus", Role: domain.RoleOwner},
		domain.Member{ID: "m2", Name: "Priya", Role: domain.RoleOwner},
	)
	kerneltest.Seed(tb, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", OwnerID: "m1", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(400_000, "USD")},
		domain.Account{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(1_900_000, "USD")},
		domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-150_000, "USD"), DueDayOfMonth: 15, MinPayment: money.New(5_000, "USD")},
		domain.Account{ID: "eur", Name: "Euro", OwnerID: "m2", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(50_000, "EUR")},
	)
	kerneltest.Seed(tb, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "biz-in", Name: "Shop income", Kind: domain.KindIncome},
		domain.Category{ID: "biz-out", Name: "Shop costs", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
	)
	kerneltest.Seed(tb, f, kernel.Recurring,
		domain.Recurring{ID: "rec1", Label: "Rent", Amount: money.New(-150_000, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 5), AccountID: "chk"},
		domain.Recurring{ID: "rec2", Label: "Fiberline", Amount: money.New(-7_500, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 10), AccountID: "chk"},
	)
	kerneltest.Seed(tb, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "Groceries", CategoryID: "food", Limit: money.New(80_000, "USD")},
	)
	kerneltest.Seed(tb, f, kernel.Goals,
		domain.Goal{ID: "g1", Name: "Emergency", TargetAmount: money.New(1_000_000, "USD"), CurrentAmount: money.New(400_000, "USD"), AccountID: "sav"},
	)
	kerneltest.Seed(tb, f, kernel.Artifacts,
		domain.Artifact{ID: "art1", Name: "pnl.csv", Kind: "csv", Columns: []string{"Month", "Rev", "Cost"}, Rows: [][]string{{"May", "$1,000", "$200"}, {"Jun", "$1,100", "$210"}}},
	)
	txns := make([]domain.Transaction, 0, 3000)
	for i := range 3000 {
		day := today.AddDate(0, 0, -(i * 3650 / 3000))
		acct, cat, amt := "chk", "food", money.New(int64(-1500-(i*31)%8000), "USD")
		var tags []string
		switch {
		case i%15 == 0:
			cat, amt = "pay", money.New(int64(150_000+(i%5)*10_000), "USD")
		case i%17 == 0:
			cat, amt, tags = "biz-in", money.New(25_000, "USD"), []string{"business"}
		case i%19 == 0:
			cat, amt, tags = "biz-out", money.New(-6_000, "USD"), []string{"business"}
		case i%23 == 0:
			acct, amt = "eur", money.New(-3_000, "EUR")
		case i%100 == 0:
			txns = append(txns,
				domain.Transaction{ID: fmt.Sprintf("tx-%04d-out", i), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: fmt.Sprintf("tr-%d", i), Date: day, Amount: money.New(-10_000, "USD"), Payee: "Transfer"},
				domain.Transaction{ID: fmt.Sprintf("tx-%04d-in", i), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: fmt.Sprintf("tr-%d", i), Date: day, Amount: money.New(10_000, "USD"), Payee: "Transfer"},
			)
			continue
		}
		txns = append(txns, domain.Transaction{
			ID: fmt.Sprintf("tx-%04d", i), AccountID: acct, CategoryID: cat, Date: day, Amount: amt,
			Payee: fmt.Sprintf("Shop %d", i%40), Desc: fmt.Sprintf("Shop %d", i%40), Tags: tags,
		})
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)

	svc := New(f.Kernel, Deeds{}).(service)
	ctx := tb.Context()
	for _, fig := range []FigureDraft{
		{Name: "months_cash_lasts", Title: "Months cash lasts", Formula: "liquid_cash / typical_cost", Shown: InMonths},
		{Name: "savings_share", Title: "Savings share", Formula: "(typical_income - typical_spending) / typical_income * 100", Shown: Percent},
		{Name: "debt_share", Title: "Debt share", Formula: "liabilities / assets * 100", Shown: Percent},
	} {
		if _, err := svc.AddFigure(ctx, fig); err != nil {
			tb.Fatal(err)
		}
	}
	drafts := []Draft{
		{ID: "us:surplus", Title: "Monthly surplus", Kind: Figure, Width: Small, Time: ThisMonth, Lines: []Line{{Formula: "income - expense"}}},
		{ID: "us:cashflow", Title: "Cash flow", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: Flow, Months: 12}},
		{ID: "us:freelance", Title: "Side projects", Kind: Records, Width: Half, Time: ThisMonth, List: List{Of: Transactions, Tag: "business", Rows: 5}},
		{ID: "us:savings", Title: "Savings rate 12m", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: OfFigure, Formula: "savings_rate", Months: 12}},
		{ID: "us:rev", Title: "Shop revenue", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: Income, CategoryID: "biz-in", Months: 12}},
		{ID: "us:costs", Title: "Shop costs", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: Spending, CategoryID: "biz-out", Months: 12}},
		{ID: "us:networth", Title: "Net worth", Kind: Figure, Width: Small, Time: ThisMonth, Lines: []Line{{Formula: "net_worth"}}},
		{ID: "us:nwtrend", Title: "Net worth 24m", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: NetWorth, Months: 24}},
		{ID: "us:pnl", Title: "P&L", Kind: Table, Width: Half, File: File{ID: "art1"}},
	}
	for _, d := range drafts {
		if _, err := svc.AddTile(ctx, d); err != nil {
			tb.Fatal(err)
		}
	}
	return f
}

func BenchmarkOpenWall3000(b *testing.B) {
	f := seedStudio3000(b)
	fresh := func(b *testing.B) service {
		b.StopTimer()
		defer b.StartTimer()
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) {
			l, err := kernel.List(r, kernel.Transactions)
			return len(l), err
		}); err != nil {
			b.Fatal(err)
		}
		return New(k, Deeds{}).(service)
	}
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			svc := fresh(b)
			if _, err := svc.OpenWall(b.Context(), TilesQuery{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("warm", func(b *testing.B) {
		svc := fresh(b)
		if _, err := svc.OpenWall(b.Context(), TilesQuery{}); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := svc.OpenWall(b.Context(), TilesQuery{}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

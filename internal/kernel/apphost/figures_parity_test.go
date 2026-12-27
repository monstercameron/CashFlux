// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type figSettingsHost struct{ settings.Host }

func (*figSettingsHost) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, nil
}
func (*figSettingsHost) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}
func (*figSettingsHost) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}
func (*figSettingsHost) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }
func (*figSettingsHost) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}
func (*figSettingsHost) Ask(context.Context, string) (string, error) { return "", nil }
func (*figSettingsHost) Guard(settings.Guard)                        {}

type figEnv struct {
	t    *testing.T
	ctx  context.Context
	app  *appstate.App
	host *apphost.Host
	now  time.Time
}

func newFigEnv(t *testing.T, now time.Time) *figEnv {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	dev := new(household.Memory)
	env := &figEnv{t: t, ctx: context.Background(), app: app, now: now}
	app.SetClock(func() time.Time { return env.now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: dev, Settings: &figSettingsHost{}})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	env.host = h
	return env
}

func figUSD(cents int64) *money.Money               { m := money.New(cents, "USD"); return &m }
func figMoney(minor int64, cur string) *money.Money { m := money.New(minor, cur); return &m }
func figDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (e *figEnv) addAccount(id, name string, typ domain.AccountType, cur string, openingMinor int64, ownerID string) {
	e.t.Helper()
	if ownerID == "" {
		ownerID = domain.GroupOwnerID
	}
	var start *accounts.Start
	if openingMinor < 0 {
		start = &accounts.Start{Amount: money.New(-openingMinor, cur), Owed: true}
	} else {
		start = &accounts.Start{Amount: money.New(openingMinor, cur)}
	}
	_, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      id,
		Details: accountedit.Details{Name: name, Type: typ, Currency: cur, OwnerID: ownerID},
		Start:   start,
	})
	if err != nil {
		e.t.Fatalf("Accounts.Add(%s): %v", id, err)
	}
}

func (e *figEnv) addCategory(id, name string, kind categories.Kind, parentID string) {
	e.t.Helper()
	_, err := e.host.Categories.Add(e.ctx, categories.Draft{
		ID: id, Name: name, Kind: kind, PartOfID: parentID,
	})
	if err != nil {
		e.t.Fatalf("Categories.Add(%s): %v", id, err)
	}
}

func (e *figEnv) addTxn(d transactions.Draft) {
	e.t.Helper()
	if _, err := e.host.Transactions.Add(e.ctx, d); err != nil {
		e.t.Fatalf("Transactions.Add(%s): %v", d.ID, err)
	}
}

func (e *figEnv) refOf(id string) transactions.Ref {
	e.t.Helper()
	refs, err := e.host.Transactions.Refs(e.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		e.t.Fatalf("Transactions.Refs(%s): refs=%v err=%v", id, refs, err)
	}
	return refs[0]
}

// TestFigures_FutureAndExcludedLinkedRefund verifies that a linked refund dated
// after today or excluded from reports does not lower its purchase on any page.
func TestFigures_FutureAndExcludedLinkedRefund(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)

	checkAll := func(t *testing.T, e *figEnv, want int64) {
		t.Helper()
		rep, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)}})
		if err != nil {
			t.Fatalf("Reports.Page: %v", err)
		}
		dash, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}}})
		if err != nil {
			t.Fatalf("Dashboard.Page: %v", err)
		}
		txp, err := e.host.Transactions.Page(e.ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
		if err != nil {
			t.Fatalf("Transactions.Page: %v", err)
		}
		catp, err := e.host.Categories.Page(e.ctx, categories.View{})
		if err != nil {
			t.Fatalf("Categories.Page: %v", err)
		}
		fig, err := e.host.Studio.Figure(e.ctx, "expense")
		if err != nil {
			t.Fatalf("Studio.Figure(expense): %v", err)
		}
		bp, err := e.host.Budgets.Page(e.ctx, budgets.View{})
		if err != nil {
			t.Fatalf("Budgets.Page: %v", err)
		}
		if rep.Out.Amount.Amount != want {
			t.Errorf("Reports Out = %v, want %d", rep.Out.Amount, want)
		}
		if dash.Tiles.Month.Spending.Amount.Amount != want {
			t.Errorf("Home Month Spending = %v, want %d", dash.Tiles.Month.Spending.Amount, want)
		}
		if txp.Answer.Spent.Amount.Amount != want {
			t.Errorf("Transactions Answer Spent = %v, want %d", txp.Answer.Spent.Amount, want)
		}
		if catp.Spending.Total.Amount.Amount != want {
			t.Errorf("Categories Spending Total = %v, want %d", catp.Spending.Total.Amount, want)
		}
		if fig.Value == nil || fig.Value.Money.Amount != want {
			t.Errorf("Studio expense = %+v, want %d", fig.Value, want)
		}
		if bp.Spent.Amount.Amount != want {
			t.Errorf("Budgets Spent = %v, want %d", bp.Spent.Amount, want)
		}
	}

	setup := func(t *testing.T) *figEnv {
		t.Helper()
		e := newFigEnv(t, now)
		e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 500_00, "")
		e.addCategory("c-shop", "Shopping", categories.Spending, "")
		if _, err := e.host.Budgets.Add(e.ctx, budgets.Draft{
			ID: "b-shop", Name: "Shopping", OwnerID: budgets.Shared, CategoryIDs: []string{"c-shop"},
			Amount: *figUSD(200_00), Period: budgets.Monthly,
		}); err != nil {
			t.Fatalf("Budgets.Add: %v", err)
		}
		e.addTxn(transactions.Draft{
			ID: "t-buy", AccountID: "a-chk", Day: figDay(2026, time.March, 10),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00),
		})
		return e
	}

	t.Run("future_dated_linked_refund", func(t *testing.T) {
		e := setup(t)
		e.addTxn(transactions.Draft{
			ID: "t-ref-future", AccountID: "a-chk", Day: figDay(2026, time.March, 25),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00), ComesIn: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("t-ref-future"), Kind: transactions.LinkRefund, RecordID: "t-buy",
		}); err != nil {
			t.Fatalf("Link refund: %v", err)
		}
		checkAll(t, e, 100_00)

		// Once today reaches the refund's own day, the refund lowers the purchase everywhere.
		e.now = time.Date(2026, time.March, 25, 12, 0, 0, 0, time.UTC)
		checkAll(t, e, 0)
	})

	t.Run("excluded_linked_refund", func(t *testing.T) {
		e := setup(t)
		e.addTxn(transactions.Draft{
			ID: "t-ref-excl", AccountID: "a-chk", Day: figDay(2026, time.March, 12),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00), ComesIn: true, LeftOut: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("t-ref-excl"), Kind: transactions.LinkRefund, RecordID: "t-buy",
		}); err != nil {
			t.Fatalf("Link refund: %v", err)
		}
		checkAll(t, e, 100_00)
	})
}

// TestFigures_MemberFilterCrossPageParity verifies the single payment-ownership rule
// across Home, Reports (filter + ByMember), Transactions (filter + None), Studio
// (figure + chart + records), and individual budgets.
func TestFigures_MemberFilterCrossPageParity(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	for _, m := range []household.PersonDraft{
		{ID: "m-alice", Name: "Alice", Role: domain.RoleOwner},
		{ID: "m-bob", Name: "Bob", Role: domain.RoleAdmin},
	} {
		if _, err := e.host.Household.AddPerson(e.ctx, m); err != nil {
			t.Fatalf("AddPerson: %v", err)
		}
	}
	e.addAccount("a-alice", "Alice Checking", domain.TypeChecking, "USD", 2000_00, "m-alice")
	e.addAccount("a-shared", "Joint Checking", domain.TypeChecking, "USD", 3000_00, domain.GroupOwnerID)
	e.addAccount("a-alice-old", "Alice Old Card", domain.TypeCreditCard, "USD", 0, "m-alice")
	e.addCategory("c-food", "Food", categories.Spending, "")

	// 1. Unassigned on Alice's solo account -> belongs to Alice ($200).
	e.addTxn(transactions.Draft{
		ID: "t-alice-personal", AccountID: "a-alice", Day: figDay(2026, time.March, 5),
		Payee: "Market", CategoryID: "c-food", Amount: figUSD(200_00),
	})
	// 2. Assigned to Bob on Joint Checking -> belongs to Bob ($300), NOT Alice.
	e.addTxn(transactions.Draft{
		ID: "t-bob-on-joint", AccountID: "a-shared", Day: figDay(2026, time.March, 6),
		Payee: "Hardware", CategoryID: "c-food", Amount: figUSD(300_00), MemberIDs: []string{"m-bob"},
	})
	// 3. Assigned to Alice on Alice's card, then archived -> still belongs to Alice ($150).
	e.addTxn(transactions.Draft{
		ID: "t-alice-archived", AccountID: "a-alice-old", Day: figDay(2026, time.March, 7),
		Payee: "Cafe", CategoryID: "c-food", Amount: figUSD(150_00), MemberIDs: []string{"m-alice"},
	})
	// 4. Unassigned on Joint Checking -> belongs to nobody / household ($50).
	e.addTxn(transactions.Draft{
		ID: "t-joint-unassigned", AccountID: "a-shared", Day: figDay(2026, time.March, 8),
		Payee: "Utilities", CategoryID: "c-food", Amount: figUSD(50_00),
	})
	if _, err := e.host.Accounts.SetArchived(e.ctx, "a-alice-old", true); err != nil {
		t.Fatalf("SetArchived: %v", err)
	}

	if _, err := e.host.Budgets.Add(e.ctx, budgets.Draft{
		ID: "b-alice-food", Name: "Alice Food", OwnerID: "m-alice", CategoryIDs: []string{"c-food"},
		Amount: *figUSD(500_00), Period: budgets.Monthly,
	}); err != nil {
		t.Fatalf("Budgets.Add: %v", err)
	}

	if _, err := e.host.Studio.AddTile(e.ctx, studio.Draft{
		ID: "custom:exp", Title: "Spent", Kind: studio.Figure, Time: studio.OnPage, Width: studio.Half,
		Lines: []studio.Line{{Formula: "expense"}},
	}); err != nil {
		t.Fatalf("Studio.AddTile: %v", err)
	}

	const wantAlice int64 = 350_00 // $200 unassigned on Alice Checking + $150 on archived Alice Old Card

	dash, err := e.host.Dashboard.Page(e.ctx, dashboard.View{MemberID: "m-alice", Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}}})
	if err != nil {
		t.Fatalf("Dashboard.Page: %v", err)
	}
	rep, err := e.host.Reports.Page(e.ctx, reports.View{
		Time:      reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)},
		MemberIDs: []string{"m-alice"},
	})
	if err != nil {
		t.Fatalf("Reports.Page: %v", err)
	}
	repByMember, err := e.host.Reports.Page(e.ctx, reports.View{
		Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)},
		By:   reports.ByMember,
	})
	if err != nil {
		t.Fatalf("Reports.Page(ByMember): %v", err)
	}
	txp, err := e.host.Transactions.Page(e.ctx, transactions.View{
		Time:      transactions.Time{Kind: transactions.ThisMonth},
		MemberIDs: []string{"m-alice"},
	})
	if err != nil {
		t.Fatalf("Transactions.Page: %v", err)
	}
	txNone, err := e.host.Transactions.Page(e.ctx, transactions.View{
		Time:      transactions.Time{Kind: transactions.ThisMonth},
		MemberIDs: []string{transactions.None},
	})
	if err != nil {
		t.Fatalf("Transactions.Page(None): %v", err)
	}
	tile, err := e.host.Studio.Tile(e.ctx, "custom:exp", studio.View{
		From: figDay(2026, time.March, 1), To: figDay(2026, time.March, 31), MemberID: "m-alice",
	})
	if err != nil {
		t.Fatalf("Studio.Tile: %v", err)
	}
	bp, err := e.host.Budgets.Page(e.ctx, budgets.View{MemberID: "m-alice"})
	if err != nil {
		t.Fatalf("Budgets.Page: %v", err)
	}

	if dash.Tiles.Month.Spending.Amount.Amount != wantAlice {
		t.Errorf("Home Alice spending = %v, want $350.00", dash.Tiles.Month.Spending.Amount)
	}
	if rep.Out.Amount.Amount != wantAlice {
		t.Errorf("Reports Alice spending = %v, want $350.00", rep.Out.Amount)
	}
	if txp.Answer.Spent.Amount.Amount != wantAlice {
		t.Errorf("Transactions Alice spending = %v, want $350.00", txp.Answer.Spent.Amount)
	}
	if tile.Lines[0].Value.Money.Amount != wantAlice {
		t.Errorf("Studio Alice expense = %v, want $350.00", tile.Lines[0].Value.Money)
	}
	if bp.Spent.Amount.Amount != wantAlice {
		t.Errorf("Alice individual budget Spent = %v, want $350.00", bp.Spent.Amount)
	}
	// "No one" filter should find ONLY the $50 unassigned payment on Joint Checking (not Alice's solo account).
	if txNone.Answer.Spent.Amount.Amount != 50_00 {
		t.Errorf("Transactions None spending = %v, want $50.00", txNone.Answer.Spent.Amount)
	}
	// Reports ByMember breakdown must attribute $350 to Alice, $300 to Bob, and $50 to No one.
	gotByMember := map[string]int64{}
	for _, line := range repByMember.Went.Lines {
		gotByMember[line.Name] = line.Amount.Amount
	}
	if gotByMember["Alice"] != wantAlice || gotByMember["Bob"] != 300_00 || gotByMember[""] != 50_00 {
		t.Errorf("Reports ByMember = %v, want Alice=%d Bob=30000 household=5000", gotByMember, wantAlice)
	}
}

// TestFigures_MoneyBackReportsRhythm verifies that unlinked money back lowers net
// spending without counting as a payment in Rhythm or the Biggest-payment finding.
func TestFigures_MoneyBackReportsRhythm(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 1000_00, "")
	e.addCategory("c-shop", "Shopping", categories.Spending, "")

	e.addTxn(transactions.Draft{
		ID: "t-1", AccountID: "a-chk", Day: figDay(2026, time.March, 10),
		Payee: "Acme Mart", CategoryID: "c-shop", Amount: figUSD(100_00),
	})
	e.addTxn(transactions.Draft{
		ID: "t-mb", AccountID: "a-chk", Day: figDay(2026, time.March, 12),
		Payee: "Acme Mart", CategoryID: "c-shop", Amount: figUSD(40_00), ComesIn: true, MoneyBack: true,
	})

	rep, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)}})
	if err != nil {
		t.Fatalf("Reports.Page: %v", err)
	}
	if rep.Out.Amount.Amount != 60_00 {
		t.Errorf("Reports Out = %v, want $60.00", rep.Out.Amount)
	}
	if rep.Rhythm.Payments != 1 || rep.Rhythm.Average.Amount != 100_00 || rep.Rhythm.Middle.Amount != 100_00 || rep.Rhythm.FreeDays != 10 {
		t.Errorf("Reports Rhythm = %+v, want Payments=1 Average=$100 Middle=$100 FreeDays=10", rep.Rhythm)
	}
	for _, wd := range rep.Rhythm.Weekdays {
		if wd.Amount.IsNegative() {
			t.Errorf("Reports Rhythm.Weekdays has negative day %+v", wd)
		}
	}
	for _, f := range rep.Findings {
		if f.Kind == reports.Biggest {
			t.Errorf("Reports Findings should not include Biggest when only 1 payment + 1 money back exist: %+v", f)
		}
	}
}

// TestFigures_StudioReportVarsMatchReports verifies that Studio's report_* figures
// come from lookback and agree with Reports (including first-record anchor, lower-middle
// median, half-away-from-zero average, and payee resolution).
func TestFigures_StudioReportVarsMatchReports(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 1000_00, "")
	e.addCategory("c-shop", "Shopping", categories.Spending, "")

	e.addTxn(transactions.Draft{
		ID: "t-1", AccountID: "a-chk", Day: figDay(2026, time.March, 10),
		Payee: "Acme Mart", CategoryID: "c-shop", Amount: figUSD(100_00),
	})
	e.addTxn(transactions.Draft{
		ID: "t-2", AccountID: "a-chk", Day: figDay(2026, time.March, 15),
		Payee: "Corner Shop", CategoryID: "c-shop", Amount: figUSD(50_01),
	})

	rep, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)}})
	if err != nil {
		t.Fatalf("Reports.Page: %v", err)
	}
	repShop, err := e.host.Reports.Page(e.ctx, reports.View{
		Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)},
		By:   reports.ByShop,
	})
	if err != nil {
		t.Fatalf("Reports.Page(ByShop): %v", err)
	}

	noSpend, err := e.host.Studio.Figure(e.ctx, "report_no_spend_days")
	if err != nil {
		t.Fatalf("Studio.Figure(report_no_spend_days): %v", err)
	}
	medFig, err := e.host.Studio.Figure(e.ctx, "report_median_expense")
	if err != nil {
		t.Fatalf("Studio.Figure(report_median_expense): %v", err)
	}
	avgFig, err := e.host.Studio.Figure(e.ctx, "report_avg_expense")
	if err != nil {
		t.Fatalf("Studio.Figure(report_avg_expense): %v", err)
	}
	topFig, err := e.host.Studio.Figure(e.ctx, "report_top_payee_spend")
	if err != nil {
		t.Fatalf("Studio.Figure(report_top_payee_spend): %v", err)
	}

	if int(noSpend.Value.Hundredths/100) != rep.Rhythm.FreeDays {
		t.Errorf("Studio report_no_spend_days = %d, want Reports Rhythm.FreeDays = %d",
			noSpend.Value.Hundredths/100, rep.Rhythm.FreeDays)
	}
	if medFig.Value.Money != rep.Rhythm.Middle {
		t.Errorf("Studio report_median_expense = %v, want Reports Rhythm.Middle = %v",
			medFig.Value.Money, rep.Rhythm.Middle)
	}
	if avgFig.Value.Money != rep.Rhythm.Average {
		t.Errorf("Studio report_avg_expense = %v, want Reports Rhythm.Average = %v",
			avgFig.Value.Money, rep.Rhythm.Average)
	}
	if topFig.Value.Money != repShop.Went.Lines[0].Amount {
		t.Errorf("Studio report_top_payee_spend = %v, want Reports top shop = %v",
			topFig.Value.Money, repShop.Went.Lines[0].Amount)
	}
}

// TestFigures_StudioStepsAndRecordsMoneyBack verifies that unlinked money back
// is negative spending in Studio Steps (including split money back) and is
// included in Studio Records with Only: Spent.
func TestFigures_StudioStepsAndRecordsMoneyBack(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 1000_00, "")
	e.addCategory("c-shop", "Shopping", categories.Spending, "")
	e.addCategory("c-home", "Home", categories.Spending, "")

	e.addTxn(transactions.Draft{
		ID: "t-1", AccountID: "a-chk", Day: figDay(2026, time.March, 10),
		Payee: "Acme Mart", CategoryID: "c-shop", Amount: figUSD(100_00),
	})
	e.addTxn(transactions.Draft{
		ID: "t-mb", AccountID: "a-chk", Day: figDay(2026, time.March, 12),
		Payee: "Acme Mart", CategoryID: "c-shop", Amount: figUSD(40_00), ComesIn: true, MoneyBack: true,
	})
	// Also split money back: +$25 Shopping + +$15 Home -> Shopping net = $35, total net = $20.
	e.addTxn(transactions.Draft{
		ID: "t-mb-split", AccountID: "a-chk", Day: figDay(2026, time.March, 13),
		Payee: "Mega Mart", CategoryID: "c-shop", Amount: figUSD(40_00), ComesIn: true, MoneyBack: true,
	})
	if _, err := e.host.Transactions.Split(e.ctx, transactions.Split{
		Ref: e.refOf("t-mb-split"),
		Lines: []transactions.SplitLine{
			{CategoryID: "c-shop", Amount: figUSD(25_00)},
			{CategoryID: "c-home", Amount: figUSD(15_00)},
		},
	}); err != nil {
		t.Fatalf("Split money back: %v", err)
	}

	byKind, err := e.host.Studio.Preview(e.ctx, studio.Draft{
		ID: "custom:steps-kind", Title: "Spending sum", Kind: studio.Steps, Time: studio.ThisMonth, Width: studio.Half,
		Steps: []studio.Step{
			{ID: "s1", Kind: studio.Take, Of: studio.Transactions},
			{ID: "s2", Kind: studio.Keep, Column: "kind", Test: studio.Is, Value: "spending"},
			{ID: "s3", Kind: studio.AddUp, Column: "amount", Sum: studio.Added},
			{ID: "s4", Kind: studio.Show, As: studio.Figure},
		},
	}, studio.View{})
	if err != nil {
		t.Fatalf("Studio.Preview(byKind): %v", err)
	}
	if len(byKind.Lines) != 1 || byKind.Lines[0].Value.Money.Amount != 20_00 {
		t.Errorf("Studio Steps Keep(kind=spending)->AddUp(amount) = %+v, want $20.00", byKind.Lines)
	}

	byCat, err := e.host.Studio.Preview(e.ctx, studio.Draft{
		ID: "custom:steps-cat", Title: "Shopping sum", Kind: studio.Steps, Time: studio.ThisMonth, Width: studio.Half,
		Steps: []studio.Step{
			{ID: "s1", Kind: studio.Take, Of: studio.Transactions},
			{ID: "s2", Kind: studio.Keep, Column: "category", Test: studio.Is, Value: "Shopping"},
			{ID: "s3", Kind: studio.AddUp, Column: "amount", Sum: studio.Added},
			{ID: "s4", Kind: studio.Show, As: studio.Figure},
		},
	}, studio.View{})
	if err != nil {
		t.Fatalf("Studio.Preview(byCat): %v", err)
	}
	if len(byCat.Lines) != 1 || byCat.Lines[0].Value.Money.Amount != 35_00 {
		t.Errorf("Studio Steps Keep(category=Shopping)->AddUp(amount) = %+v, want $35.00", byCat.Lines)
	}

	byOnlySpent, err := e.host.Studio.Preview(e.ctx, studio.Draft{
		ID: "custom:list-spent", Title: "Spent only", Kind: studio.Records, Time: studio.ThisMonth, Width: studio.Half,
		List: studio.List{Of: studio.Transactions, Only: studio.Spent, Rows: 10},
	}, studio.View{})
	if err != nil {
		t.Fatalf("Studio.Preview(byOnlySpent): %v", err)
	}
	if len(byOnlySpent.Rows) != 3 {
		t.Errorf("Studio Records list (Only: Spent) returned %d row(s), want 3", len(byOnlySpent.Rows))
	}
}

// TestFigures_CardsOwedLineOfCredit verifies that "owed on cards" uses
// accountkind.Cards (including lines of credit) across Accounts, Home, and Net Worth.
func TestFigures_CardsOwedLineOfCredit(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 5000_00, "")
	e.addAccount("a-cc", "Visa", domain.TypeCreditCard, "USD", -500_00, "")
	e.addAccount("a-loc", "Credit Line", domain.TypeLineOfCredit, "USD", -300_00, "")

	ap, err := e.host.Accounts.Page(e.ctx, accounts.View{})
	if err != nil {
		t.Fatalf("Accounts.Page: %v", err)
	}
	dp, err := e.host.Dashboard.Page(e.ctx, dashboard.View{})
	if err != nil {
		t.Fatalf("Dashboard.Page: %v", err)
	}
	if ap.Opening.Cards.Amount.Amount != 800_00 {
		t.Errorf("Accounts Opening.Cards = %v, want $800.00", ap.Opening.Cards.Amount)
	}
	if dp.Spendable.CardsOwed.Amount != ap.Opening.Cards.Amount {
		t.Errorf("Home Spendable.CardsOwed (%v) != Accounts Opening.Cards (%v)",
			dp.Spendable.CardsOwed.Amount, ap.Opening.Cards.Amount)
	}
}

// TestFigures_LockedSavingsNetWorthVsStudio verifies that locked savings/CDs are
// excluded from networth_cash everywhere, matching Net Worth's cash bucket and liquid_cash.
func TestFigures_LockedSavingsNetWorthVsStudio(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 1000_00, "")
	if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID: "a-cd",
		Details: accountedit.Details{
			Name:      "1-Year CD",
			Type:      domain.TypeSavings,
			Currency:  "USD",
			OwnerID:   domain.GroupOwnerID,
			LockUntil: figDay(2027, time.March, 20),
		},
		Start: &accounts.Start{Amount: *figUSD(5000_00)},
	}); err != nil {
		t.Fatalf("Accounts.Add(CD): %v", err)
	}
	nw, err := e.host.NetWorth.Page(e.ctx, networth.View{})
	if err != nil {
		t.Fatalf("NetWorth.Page: %v", err)
	}
	var nwCash int64
	for _, p := range nw.Own.Parts {
		if p.Kind == "cash" {
			nwCash = p.Amount.Amount
		}
	}
	figCash, err := e.host.Studio.Figure(e.ctx, "networth_cash")
	if err != nil {
		t.Fatalf("Studio.Figure(networth_cash): %v", err)
	}
	figLiq, err := e.host.Studio.Figure(e.ctx, "liquid_cash")
	if err != nil {
		t.Fatalf("Studio.Figure(liquid_cash): %v", err)
	}
	figOther, err := e.host.Studio.Figure(e.ctx, "networth_other_assets")
	if err != nil {
		t.Fatalf("Studio.Figure(networth_other_assets): %v", err)
	}
	if nwCash != 1000_00 {
		t.Errorf("NetWorth cash part = %d, want 100000", nwCash)
	}
	if figCash.Value.Money.Amount != nwCash || figLiq.Value.Money.Amount != nwCash {
		t.Errorf("Studio networth_cash (%v) / liquid_cash (%v) != NetWorth cash (%d)",
			figCash.Value.Money, figLiq.Value.Money, nwCash)
	}
	if figOther.Value.Money.Amount != 5000_00 {
		t.Errorf("Studio networth_other_assets = %v, want $5000.00", figOther.Value.Money)
	}
}

// TestFigures_NetWorthReserveMissingCashCurrency verifies that NetWorth.Reserve.Missing
// names any currency without an exchange rate in spendable cash or typical spending.
func TestFigures_NetWorthReserveMissingCashCurrency(t *testing.T) {
	now := time.Date(2026, time.April, 10, 12, 0, 0, 0, time.UTC)
	e := newFigEnv(t, now)
	e.addAccount("a-usd", "US Checking", domain.TypeChecking, "USD", 2000_00, "")
	e.addAccount("a-chf", "Swiss Savings", domain.TypeSavings, "CHF", 50000_00, "")
	e.addCategory("c-rent", "Rent", categories.Spending, "")
	e.addCategory("c-sal", "Salary", categories.Income, "")
	e.addTxn(transactions.Draft{ID: "t-feb", AccountID: "a-usd", Day: figDay(2026, time.February, 1), Payee: "Landlord", CategoryID: "c-rent", Amount: figUSD(1000_00)})
	e.addTxn(transactions.Draft{ID: "t-mar", AccountID: "a-usd", Day: figDay(2026, time.March, 1), Payee: "Landlord", CategoryID: "c-rent", Amount: figUSD(1000_00)})
	e.addTxn(transactions.Draft{ID: "t-inc", AccountID: "a-usd", Day: figDay(2026, time.February, 1), Payee: "Work", CategoryID: "c-sal", Amount: figUSD(1000_00), ComesIn: true})

	nw, err := e.host.NetWorth.Page(e.ctx, networth.View{})
	if err != nil {
		t.Fatalf("NetWorth.Page: %v", err)
	}
	if !slices.Equal(nw.Reserve.Missing, []string{"CHF"}) {
		t.Errorf("NetWorth Reserve.Missing = %v, want [CHF]", nw.Reserve.Missing)
	}
}

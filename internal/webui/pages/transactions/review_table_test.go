// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/rules"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func wideReal(t *testing.T, app *webuitest.App, address string) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.AtLG, true)
	build := page.Page(transactions.New(app.Kernel))
	return app.Open(t, "/transactions", address, func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

func phoneOpen(t *testing.T, area transactions.API, address string) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(area)
	return webuitest.New(t).Open(t, "/transactions", address, func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

func TestReviewWideTableColumnsAndSingleButton(t *testing.T) {
	s := wide(t, page.Example(), "/transactions?review=waiting")
	s.WaitFor("the review table", has(s, "Day", "Paid to or from", "Category", "Account", "Amount", "Corner Market", "Use Groceries"))
	if len(s.QueryAll("table")) != 1 {
		t.Fatalf("expected 1 table, got %d", len(s.QueryAll("table")))
	}
	if strings.Contains(s.Text(), "Suggestions we are sure of") {
		t.Error("wide review should not show tier group headings")
	}
	// The button names the category, so the reason does not say it again and fits on a line.
	if text := s.Text(); !strings.Contains(text, "You filed it there 6 times") || strings.Contains(text, "Groceries, because") {
		t.Errorf("the reason: %s", text)
	}
	// Every row has at most one button, inside the Category column (index 3 after checkbox, Day, Name).
	rows := s.QueryAll("tbody tr")
	if len(rows) == 0 {
		t.Fatal("no review rows")
	}
	if n := len(s.QueryAll("tbody th button")); n != 0 {
		t.Errorf("Name column has %d buttons, want 0", n)
	}
	if n := len(s.QueryAll("tbody [role=group] button")); n != len(rows) {
		t.Errorf("expected 1 action button per row (%d rows), got %d", len(rows), n)
	}
	cats := column(s, 3)
	if !strings.Contains(cats[0], "Use Groceries") || !strings.Contains(cats[1], "Choose category") {
		t.Errorf("Category column = %q, expected buttons inside Category column", cats)
	}
	// Second choice ("Other category") lives in the More menu and opens the categorize drawer.
	s.Press("button", "More for Corner Market")
	s.Press("menuitem", "Other category")
	s.WaitFor("categorize drawer", has(s, "Save category"))
}

func TestReviewWideUseAllAndUndo(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	// Two sure shops via rules (3 txns total) and one open shop that must stay untouched.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "a1", AccountID: "checking", Date: march(10), Payee: "Market A", Desc: "Market A", Amount: usd(-10_00)},
		domain.Transaction{ID: "a2", AccountID: "checking", Date: march(11), Payee: "Market A", Desc: "Market A", Amount: usd(-15_00)},
		domain.Transaction{ID: "b1", AccountID: "checking", Date: march(12), Payee: "Cafe B", Desc: "Cafe B", Amount: usd(-8_00)},
		domain.Transaction{ID: "u1", AccountID: "checking", Date: march(13), Payee: "Mystery Shop", Desc: "Mystery Shop", Amount: usd(-20_00)})
	// Seed rules so Market A and Cafe B are TierSure.
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		rules.Rule{ID: "r1", Match: "Market A", SetCategoryID: "food"},
		rules.Rule{ID: "r2", Match: "Cafe B", SetCategoryID: "fun"})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("use all button", has(s, "Use all 3 sure suggestions", "Payments"))
	s.Press("button", "Use all 3 sure suggestions")
	s.WaitFor("filed", has(s, "3 transactions filed"))
	if stored(t, app, "a1").CategoryID != "food" || stored(t, app, "b1").CategoryID != "fun" || stored(t, app, "u1").CategoryID != "" {
		t.Fatalf("unexpected categories after use-all: a1=%q b1=%q u1=%q",
			stored(t, app, "a1").CategoryID, stored(t, app, "b1").CategoryID, stored(t, app, "u1").CategoryID)
	}
	s.Press("button", "Undo")
	s.WaitFor("undone", has(s, "Market A", "Cafe B"))
	if stored(t, app, "a1").CategoryID != "" || stored(t, app, "a2").CategoryID != "" || stored(t, app, "b1").CategoryID != "" {
		t.Fatal("undo did not restore all three sure transactions")
	}
}

func TestReviewWideSelectShopsAndChangeCategory(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "s1", AccountID: "checking", Date: march(10), Payee: "Shop Alpha", Desc: "Shop Alpha", Amount: usd(-10_00)},
		domain.Transaction{ID: "s2", AccountID: "checking", Date: march(11), Payee: "Shop Alpha", Desc: "Shop Alpha", Amount: usd(-15_00)},
		domain.Transaction{ID: "s3", AccountID: "checking", Date: march(12), Payee: "Shop Beta", Desc: "Shop Beta", Amount: usd(-20_00)},
		domain.Transaction{ID: "s4", AccountID: "checking", Date: march(13), Payee: "Shop Gamma", Desc: "Shop Gamma", Amount: usd(-30_00)})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("shops", has(s, "Shop Alpha", "Shop Beta", "Shop Gamma"))
	boxes := s.QueryAll("tbody input[type=checkbox]")
	s.User.Click(boxes[0]) // Shop Alpha (2 txns)
	s.User.Click(boxes[1]) // Shop Beta (1 txn)
	// Bar honestly reports 3 transactions (not just 2 shops).
	s.WaitFor("honest count", has(s, "3 transactions"))
	s.Press("button", "Change")
	s.WaitFor("change drawer", has(s, "Change 3 transactions"))
	s.Press("radio", "Home")
	press(t, s, "Save changes")
	s.WaitFor("saved", has(s, "3 transactions changed"))
	if stored(t, app, "s1").CategoryID != "home" || stored(t, app, "s2").CategoryID != "home" || stored(t, app, "s3").CategoryID != "home" {
		t.Fatal("selected shops' waiting transactions were not updated")
	}
	if stored(t, app, "s4").CategoryID != "" {
		t.Fatal("unselected shop transaction was modified")
	}
}

func TestReviewWideSortWritesAddress(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.AtLG, true)
	build := page.Page(page.Example())
	var routerCtx *router.Context
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?review=waiting", func(ctx context.Context, rc *router.Context) h.Node {
		routerCtx = rc
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("table", has(s, "Paid to or from"))
	query := func() string { return routerCtx.PeekQuery("sort") }
	click := func() { s.User.Click(headingOf(t, s, "Paid to or from")) }
	click()
	s.WaitFor("sort=payee", func() bool { return query() == "payee" })
	click()
	s.WaitFor("sort=-payee", func() bool { return query() == "-payee" })
	click()
	s.WaitFor("sort cleared", func() bool { return query() == "" })
}

func TestReviewWideViewerHasNoControls(t *testing.T) {
	f := examples()
	f.review = func(r *transactions.Review) { r.CanEdit = false }
	f.page = func(p *transactions.Page) { p.CanEdit = false }
	s := wide(t, f, "/transactions?review=waiting")
	s.WaitFor("table", has(s, "Corner Market"))
	if n := len(s.QueryAll("tbody input[type=checkbox]")); n != 0 {
		t.Errorf("viewer sees %d checkboxes", n)
	}
	if n := len(s.QueryAll("tbody button")); n != 0 {
		t.Errorf("viewer sees %d row buttons", n)
	}
	if strings.Contains(s.Text(), "sure suggestion") {
		t.Error("viewer sees use-all button")
	}
}

func TestViewerReviewTableHasNoBlankCategoryColumn(t *testing.T) {
	f := examples()
	f.review = func(r *transactions.Review) {
		r.CanEdit = false
		r.Rows = append(r.Rows, transactions.ReviewRow{
			Tier: transactions.TierOpen,
			Merchant: transactions.Merchant{
				ID: "pwp", Payee: "City Parking", Category: "Dining", ByItself: true,
				Transactions: []transactions.Ref{{ID: "p1"}},
			},
		}, transactions.ReviewRow{
			Tier: transactions.TierOpen,
			Merchant: transactions.Merchant{
				ID: "bbc", Payee: "Blue Bottle", Category: "Dining", Times: 9,
				Transactions: []transactions.Ref{{ID: "b1"}},
			},
		}, transactions.ReviewRow{
			Tier: transactions.TierOpen,
			Merchant: transactions.Merchant{
				ID: "flg", Payee: "Flagged Shop", Category: "Dining",
				Transactions: []transactions.Ref{{ID: "f1"}},
			},
		})
	}
	f.page = func(p *transactions.Page) { p.CanEdit = false }
	s := wide(t, f, "/transactions?review=waiting")
	s.WaitFor("table", has(s, "Corner Market", "City Parking", "Blue Bottle", "Flagged Shop"))
	// Viewer has no checkbox column: Day=0, Payee=1, Category=2.
	cats := column(s, 2)
	if len(cats) < 4 || !strings.Contains(cats[0], "Groceries") {
		t.Errorf("viewer Category column = %q, want Groceries in first row", cats)
	}
	payees := column(s, 1)
	for _, row := range []struct {
		payee string
		want  string
	}{
		{"City Parking", "Chosen by CashFlux, not checked yet"},
		{"Blue Bottle", "9 times what you usually pay here"},
		{"Flagged Shop", "Needs a look"},
	} {
		idx := -1
		for i, p := range payees {
			if strings.Contains(p, row.payee) {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatalf("missing payee %q in %q", row.payee, payees)
		}
		if !strings.Contains(cats[idx], "Dining") {
			t.Errorf("%s Category cell = %q, want Dining", row.payee, cats[idx])
		}
		if strings.Contains(payees[idx], "Dining,") || !strings.Contains(payees[idx], row.want) {
			t.Errorf("%s Payee cell = %q, want %q without repeating Dining,", row.payee, payees[idx], row.want)
		}
	}
	if !strings.Contains(cats[1], "None yet") {
		t.Errorf("row without suggestion or category = %q, want 'None yet'", cats[1])
	}
}

func TestReviewPhoneLayoutKeepsGroupsAndOneButton(t *testing.T) {
	s := phoneOpen(t, page.Example(), "/transactions?review=waiting")
	s.WaitFor("groups", has(s, "Suggestions we are sure of", "No suggestion", "Corner Market"))
	if len(s.QueryAll("table")) != 0 {
		t.Error("phone review should not render a table")
	}
	// Corner Market has one button ("Use Groceries") and "Other category" in its menu.
	var actions []*testkit.TestEl
	for _, b := range s.QueryAll("[data-row] [role=group] button") {
		if strings.Contains(b.Text(), "Use Groceries") || strings.Contains(b.Text(), "Other category") {
			actions = append(actions, b)
		}
	}
	if len(actions) != 1 || !strings.Contains(actions[0].Text(), "Use Groceries") {
		t.Fatalf("expected 1 button (Use Groceries) on phone row, got %d", len(actions))
	}
	s.Press("button", "More for Corner Market")
	s.Press("menuitem", "Other category")
	s.WaitFor("categorize drawer", has(s, "Save category"))
}

// One shop with multiple sure payments still offers "Use all N sure suggestions".
func TestReviewWideUseAllSingleShop(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "a1", AccountID: "checking", Date: march(10), Payee: "Market A", Desc: "Market A", Amount: usd(-10_00)},
		domain.Transaction{ID: "a2", AccountID: "checking", Date: march(11), Payee: "Market A", Desc: "Market A", Amount: usd(-15_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		rules.Rule{ID: "r1", Match: "Market A", SetCategoryID: "food"})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("use all for single shop", has(s, "Use all 2 sure suggestions"))
}

// Pressing c on an unbalanced split opens the split drawer, and on a likely transfer opens the transfer drawer.
func TestReviewKeyboardCGuardsNonCategorizable(t *testing.T) {
	app := webuitest.New(t)
	app.Fixture.Broken("intentional unbalanced split", integrity.CheckSplitSum)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)},
		domain.Account{ID: "savings", Name: "Rainy Day", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(500_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "uneven", AccountID: "checking", Date: march(10), Payee: "Half Split", Desc: "Half Split", Amount: usd(-100_00),
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-60_00)}}},
		domain.Transaction{ID: "t-out", AccountID: "checking", Date: march(11), Payee: "To Savings", Desc: "To Savings", Amount: usd(-50_00)},
		domain.Transaction{ID: "t-in", AccountID: "savings", Date: march(11), Payee: "From Checking", Desc: "From Checking", Amount: usd(50_00)})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("rows", has(s, "Half Split", "To Savings"))
	links := s.QueryAll("tbody th a")
	var unevenLink, transferLink *testkit.TestEl
	for _, link := range links {
		if strings.Contains(link.Text(), "Half Split") {
			unevenLink = link
		}
		if strings.Contains(link.Text(), "To Savings") {
			transferLink = link
		}
	}
	if unevenLink == nil || transferLink == nil {
		t.Fatalf("missing expected links in review table: %s", s.Text())
	}
	s.User.Press(unevenLink, "c")
	s.WaitFor("split drawer", has(s, "Split $100"))
	s.Press("button", "Close")

	s.User.Press(transferLink, "c")
	s.WaitFor("transfer drawer", has(s, "Where did it go?"))
}

func TestReviewShowsCategorizedWaitingRows(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "checking", CategoryID: "dining", Date: march(1), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "c2", AccountID: "checking", CategoryID: "dining", Date: march(2), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "c3", AccountID: "checking", CategoryID: "dining", Date: march(3), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "high", AccountID: "checking", CategoryID: "dining", Date: march(10), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-54_00), Tags: []string{reviewqueue.ReviewTag}},
		domain.Transaction{ID: "flagged", AccountID: "checking", CategoryID: "dining", Date: march(11), Payee: "City Parking", Desc: "City Parking", Amount: usd(-14_00), Tags: []string{reviewqueue.ReviewTag}},
		domain.Transaction{ID: "self", AccountID: "checking", CategoryID: "dining", Date: march(12), Payee: "Corner Cafe", Desc: "Corner Cafe", Amount: usd(-8_00), Filing: domain.FiledByApp, Tags: []string{reviewqueue.ReviewTag}})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("categorized waiting rows", has(s, "Blue Bottle", "City Parking", "Corner Cafe"))
	text := s.Text()
	if strings.Contains(text, "Choose category") {
		t.Fatalf("categorized waiting rows should not ask Choose category: %s", text)
	}
	for _, want := range []string{
		"Dining, 9 times what you usually pay here",
		"Dining, needs a look",
		"Dining, chosen by CashFlux, not checked yet",
		"Looks right",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in review table: %s", want, text)
		}
	}
	s.Press("button", "More for City Parking")
	s.WaitFor("Change category menu item", has(s, "Change category"))
	s.Press("menuitem", "Change category")
	s.WaitFor("filing drawer explains waiting", has(s, "It is filed under Dining, and was marked for a look."))
}

func TestReviewAndMainTableIncludePaperCategoryText(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		rules.Rule{ID: "r1", Match: "Corner Market", SetCategoryID: "food"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "s1", AccountID: "checking", Date: march(10), Payee: "Corner Market", Desc: "Corner Market", Amount: usd(-20_00)},
		domain.Transaction{ID: "f1", AccountID: "checking", CategoryID: "dining", Date: march(11), Payee: "City Parking", Desc: "City Parking", Amount: usd(-14_00), Tags: []string{reviewqueue.ReviewTag}})

	s := wideReal(t, app, "/transactions?review=waiting")
	s.WaitFor("review rows", has(s, "Corner Market", "City Parking"))
	var reviewPaper []string
	for _, el := range s.QueryAll("tbody td [data-print-only]") {
		reviewPaper = append(reviewPaper, strings.TrimSpace(el.Text()))
	}
	wantReview := []string{"Groceries, suggested", "Dining"}
	for _, want := range wantReview {
		found := false
		for _, got := range reviewPaper {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Errorf("review table missing [data-print-only]=%q, got %q", want, reviewPaper)
		}
	}

	sMain := wideReal(t, app, "/transactions")
	sMain.WaitFor("main rows", has(sMain, "Corner Market"))
	var mainPaper []string
	for _, el := range sMain.QueryAll("tbody td [data-print-only]") {
		mainPaper = append(mainPaper, strings.TrimSpace(el.Text()))
	}
	found := false
	for _, got := range mainPaper {
		if got == "Groceries, suggested" {
			found = true
		}
	}
	if !found {
		t.Errorf("main table missing [data-print-only]=%q, got %q", "Groceries, suggested", mainPaper)
	}
}

func TestPhoneReviewCategorizedWaitingRowsNotUnderNoSuggestion(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "checking", CategoryID: "dining", Date: march(1), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "c2", AccountID: "checking", CategoryID: "dining", Date: march(2), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "c3", AccountID: "checking", CategoryID: "dining", Date: march(3), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-6_00), Reviewed: true},
		domain.Transaction{ID: "high", AccountID: "checking", CategoryID: "dining", Date: march(10), Payee: "Blue Bottle", Desc: "Blue Bottle", Amount: usd(-54_00), Tags: []string{reviewqueue.ReviewTag}},
		domain.Transaction{ID: "open", AccountID: "checking", Date: march(11), Payee: "Zzz Unknown Shop", Desc: "Zzz Unknown Shop", Amount: usd(-14_00)})

	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(transactions.New(app.Kernel))
	s := app.Open(t, "/transactions", "/transactions?review=waiting", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("phone review groups", has(s, "Blue Bottle", "Zzz Unknown Shop", "No suggestion"))
	text := s.Text()
	checkAt := strings.Index(text, "To check")
	openAt := strings.Index(text, "No suggestion")
	blueAt := strings.Index(text, "Blue Bottle")
	unknownAt := strings.Index(text, "Zzz Unknown Shop")
	if checkAt < 0 {
		t.Fatalf("missing 'To check' heading in phone review: %s", text)
	}
	if !(checkAt < blueAt && blueAt < openAt && openAt < unknownAt) {
		t.Errorf("wrong order in phone review (want To check -> Blue Bottle -> No suggestion -> Zzz Unknown Shop): %s", text)
	}

	// Attention banner on /transactions uses the first non-empty tier's wording.
	sHome := app.Open(t, "/transactions", "/transactions", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	sHome.WaitFor("attention banner", has(sHome, "Review"))
	if !strings.Contains(sHome.Text(), "1 transaction needs a check.") {
		t.Errorf("attention banner missing check tier wording: %s", sHome.Text())
	}
}

func TestOneAtATimeSkipsUnpairedTransfers(t *testing.T) {
	app := household(t)
	lone := func(id string, d int) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", TransferAccountID: "savings", Date: march(d), Payee: "Lone " + id, Desc: "Lone " + id, Amount: usd(-9_00)}
	}
	split := domain.Transaction{ID: "zparts", AccountID: "checking", Date: march(3), Payee: "Zoo", Desc: "Zoo", Amount: usd(-10_00),
		Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-5_00)}, {CategoryID: "home", Amount: usd(-4_00)}}}
	app.Broken("a transfer without its other side waits in Review", integrity.CheckSplitSum, integrity.CheckTransferOrphan)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, lone("a", 4), lone("b", 5), split)
	s := real(t, app, "/transactions?review=waiting")
	s.WaitFor("review", has(s, "One at a time"))
	s.Press("button", "One at a time")
	s.WaitFor("a drawer", func() bool { return len(s.QueryAll("[role=dialog]")) > 0 })
	s.Rest()
	sawZoo := false
	for range 5 {
		var dialog strings.Builder
		for _, el := range s.QueryAll("[role=dialog]") {
			dialog.WriteString(el.Text())
		}
		text := dialog.String()
		if !strings.Contains(text, "Not now") {
			break
		}
		sawZoo = sawZoo || strings.Contains(text, "Zoo")
		s.PressInDrawer("Not now")
		s.Rest()
	}
	if !sawZoo {
		t.Error("the split whose parts do not add up was never reached")
	}
}

func TestReviewNoneYetOnlyWhenCategoryMissing(t *testing.T) {
	rows := []transactions.ReviewRow{
		{
			Tier: transactions.TierBroken,
			Merchant: transactions.Merchant{
				ID: "unpaired", Payee: "Lone Transfer", Account: "Rainy Day", Unpaired: true,
				Transactions: []transactions.Ref{{ID: "t1"}},
			},
		},
		{
			Tier: transactions.TierBroken,
			Merchant: transactions.Merchant{
				ID: "filed-split", Payee: "Filed Split", Unbalanced: true, Unfiled: false, Loose: new(usd(-10_00)),
				Transactions: []transactions.Ref{{ID: "s1"}},
			},
		},
		{
			Tier: transactions.TierBroken,
			Merchant: transactions.Merchant{
				ID: "unfiled-split", Payee: "Unfiled Split", Unbalanced: true, Unfiled: true, Loose: new(usd(-10_00)),
				Transactions: []transactions.Ref{{ID: "s2"}},
			},
		},
		{
			Tier: transactions.TierOpen,
			Merchant: transactions.Merchant{
				ID: "open", Payee: "Mystery Shop",
				Transactions: []transactions.Ref{{ID: "o1"}},
			},
		},
	}

	t.Run("viewer", func(t *testing.T) {
		f := examples()
		f.review = func(r *transactions.Review) { r.CanEdit = false; r.Rows = rows }
		f.page = func(p *transactions.Page) { p.CanEdit = false }
		s := wide(t, f, "/transactions?review=waiting")
		s.WaitFor("rows", has(s, "Lone Transfer", "Filed Split", "Unfiled Split", "Mystery Shop"))
		payees, cats := column(s, 1), column(s, 2)
		want := map[string]bool{
			"Lone Transfer": false,
			"Filed Split":   false,
			"Unfiled Split": true,
			"Mystery Shop":  true,
		}
		for i, p := range payees {
			for name, wantNone := range want {
				if strings.Contains(p, name) {
					if got := strings.Contains(cats[i], "None yet"); got != wantNone {
						t.Errorf("viewer %s Category=%q (has None yet=%v), want %v", name, cats[i], got, wantNone)
					}
				}
			}
		}
	})

	t.Run("editor_print", func(t *testing.T) {
		f := examples()
		f.review = func(r *transactions.Review) { r.CanEdit = true; r.Rows = rows }
		f.page = func(p *transactions.Page) { p.CanEdit = true }
		s := wide(t, f, "/transactions?review=waiting")
		s.WaitFor("rows", has(s, "Lone Transfer", "Filed Split", "Unfiled Split", "Mystery Shop"))
		trs := s.QueryAll("tbody tr")
		want := map[string]bool{
			"Lone Transfer": false,
			"Filed Split":   false,
			"Unfiled Split": true,
			"Mystery Shop":  true,
		}
		for _, tr := range trs {
			text := tr.Text()
			for name, wantNone := range want {
				if strings.Contains(text, name) {
					if got := strings.Contains(text, "None yet"); got != wantNone {
						t.Errorf("editor %s row=%q (has None yet=%v), want %v", name, text, got, wantNone)
					}
				}
			}
		}
	})
}

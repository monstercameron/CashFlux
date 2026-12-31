// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestCategorizeDrawerOpensFullDetails(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "uncat", AccountID: "checking", Date: march(9), Payee: "Corner Bodega", Desc: "Corner Bodega", Amount: usd(-14_50)},
	)
	s := real(t, app, "/transactions?categorize=uncat&review=waiting")
	s.WaitFor("categorize drawer", has(s, "Save category", "Open full details"))
	press(t, s, "Open full details")
	s.WaitFor("details drawer opened", func() bool {
		return strings.Contains(s.Router().Location(rx.Untracked()).RawQuery, "open=uncat")
	})
	s.WaitFor("details content", has(s, "Corner Bodega", "You spent $14.50"))
}

func TestNaturalPhrasingCopyUpdates(t *testing.T) {
	single := webuitest.New(t)
	kerneltest.Seed(t, single.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
	)
	kerneltest.Seed(t, single.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, single.Fixture, kernel.Transactions,
		domain.Transaction{ID: "old1", AccountID: "checking", Date: march(2), Payee: "Fresh Market", Amount: usd(-20_00), CategoryID: "food", Reviewed: true},
		domain.Transaction{ID: "new1", AccountID: "checking", Date: march(9), Payee: "Fresh Market", Amount: usd(-25_00)},
	)
	rev := real(t, single, "/transactions?review=waiting")
	rev.WaitFor("review singular natural phrasing", has(rev, "1 transaction across all dates needs review.", "Groceries, used here 1 time before"))

	cat := real(t, single, "/transactions?categorize=new1")
	cat.WaitFor("why before natural phrasing", has(cat, "Used here 1 time before."))

	plural := household(t)
	kerneltest.Seed(t, plural.Fixture, kernel.Transactions,
		domain.Transaction{ID: "new2", AccountID: "checking", Date: march(9), Payee: "Corner Shop", Amount: usd(-15_00)},
	)
	revPlural := real(t, plural, "/transactions?review=waiting")
	revPlural.WaitFor("review plural natural phrasing", has(revPlural, "2 transactions across all dates need review."))
}

type unpairedFormAPI struct {
	transactions.API
}

func (u unpairedFormAPI) Form(ctx context.Context, id string, seed transactions.Seed) (transactions.Form, error) {
	fm, err := u.API.Form(ctx, id, seed)
	if id == "lone" {
		fm.Transfer, fm.Paired, fm.OtherAccount = true, false, "Rainy Day"
	}
	return fm, err
}

func TestPairedTransferEditShowsDeleteBothSides(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "xout", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tg1", Date: march(8), Amount: usd(-100_00), Reviewed: true},
		domain.Transaction{ID: "xin", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tg1", Date: march(8), Amount: usd(100_00), Reviewed: true},
		domain.Transaction{ID: "pay", AccountID: "checking", CategoryID: "food", Date: march(10), Payee: "Bakery", Amount: usd(-12_00), Reviewed: true},
	)

	paired := real(t, app, "/transactions?edit=xout")
	waitDialogForm(paired)
	if text := dialogText(paired); !strings.Contains(text, "Delete both sides") {
		t.Errorf("paired transfer Edit should say Delete both sides, got: %s", text)
	}

	normal := real(t, app, "/transactions?edit=pay")
	waitDialogForm(normal)
	if text := dialogText(normal); strings.Contains(text, "Delete both sides") || !strings.Contains(text, "Delete") {
		t.Errorf("normal Edit should say Delete, got: %s", text)
	}
}

func TestUnpairedTransferEditShowsPlainDelete(t *testing.T) {
	app := webuitest.New(t)
	s := app.Open(t, "/transactions", "/transactions?edit=rainy", page.Page(unpairedFormAPI{API: page.Example()}), page.Copy)
	waitDialogForm(s)
	if text := dialogText(s); strings.Contains(text, "Delete both sides") || !strings.Contains(text, "Delete") {
		t.Errorf("unpaired transfer Edit should say Delete, got: %s", text)
	}
}

func TestSplitEditShowsWarningAndEditSplitPartsLink(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "spl", AccountID: "checking", Date: march(9), Payee: "Warehouse Club", Amount: usd(-100_00), Reviewed: true,
			Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: usd(-60_00)},
				{CategoryID: "home", Amount: usd(-40_00)},
			},
		},
	)
	s := real(t, app, "/transactions?edit=spl")
	waitDialogForm(s)
	s.WaitFor("split warning and link", has(s,
		"Changing the total scales every split part proportionally. Use Edit split parts to change individual amounts.",
		"Edit split parts",
	))
	press(t, s, "Edit split parts")
	s.WaitFor("split drawer opened", func() bool {
		return strings.Contains(s.Router().Location(rx.Untracked()).RawQuery, "split=spl")
	})
	s.WaitFor("split form", has(s, "Save split"))
}

func TestSingleDayFilterSeedsAddTransactionDay(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?from=2026-10-16&to=2026-10-16&open=new")
	waitDialogForm(s)
	day := s.Field("Day")
	if day == nil {
		t.Fatal("Day field not found")
	}
	if got := day.Value(); got != "2026-10-16" {
		t.Errorf("Day seeded = %q, want %q", got, "2026-10-16")
	}

	multi := real(t, app, "/transactions?from=2026-10-16&to=2026-10-18&open=new")
	waitDialogForm(multi)
	if got := multi.Field("Day").Value(); got == "2026-10-16" {
		t.Errorf("multi-day range seeded Day = %q, want today instead of range start", got)
	}
}

func TestMovedLinkCarriesAmountAccountAndDayWithoutPayeeOrNote(t *testing.T) {
	for _, tc := range []struct {
		name      string
		comesIn   bool
		wantAcctK string
	}{
		{"outgoing", false, "account"},
		{"incoming", true, "to"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := household(t)
			s := real(t, app, "/transactions?from=2026-03-14&to=2026-03-14&open=new")
			waitDialogForm(s)
			if tc.comesIn {
				for _, r := range s.QueryAll(`[role=dialog] input[type="radio"][value="in"]`) {
					s.User.Click(r)
				}
				s.Rest()
			}
			s.Fill("Amount", "125.50")
			press(t, s, "Moved between your own accounts?")
			s.WaitFor("navigation to accounts", func() bool {
				return s.Router().Location(rx.Untracked()).Path == "/accounts"
			})
			loc := s.Router().Location(rx.Untracked())
			q, err := url.ParseQuery(loc.RawQuery)
			if err != nil {
				t.Fatalf("parse query %q: %v", loc.RawQuery, err)
			}
			if q.Get("open") != "transfer" || q.Get("amount") != "125.50" || q.Get("day") != "2026-03-14" || q.Get(tc.wantAcctK) != "checking" {
				t.Errorf("moved URL query = %v, want open=transfer amount=125.50 day=2026-03-14 %s=checking", q, tc.wantAcctK)
			}
			if q.Get("payee") != "" || q.Get("note") != "" {
				t.Errorf("moved URL leaked payee/note: %v", q)
			}
		})
	}
}

func TestIneligibleRowHidesTransferMenuAndExplainsInDrawer(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "spl", AccountID: "checking", Date: march(9), Payee: "Split Store", Amount: usd(-80_00), Reviewed: true,
			Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: usd(-50_00)},
				{CategoryID: "home", Amount: usd(-30_00)},
			},
		},
		domain.Transaction{ID: "reg", AccountID: "checking", CategoryID: "food", Date: march(10), Payee: "Regular Store", Amount: usd(-20_00), Reviewed: true},
	)
	api := transactions.New(app.Kernel)
	s := wide(t, api, "/transactions")
	s.WaitFor("rows loaded", has(s, "Split Store", "Regular Store"))

	splitMenus := s.QueryAll(`[data-row="spl"] button[aria-haspopup="menu"]`)
	if len(splitMenus) == 0 {
		t.Fatal("missing row menu on split row")
	}
	s.User.Click(splitMenus[0])
	s.Rest()
	if has(s, "Make it a transfer")() {
		t.Errorf("split row menu offered Make it a transfer")
	}

	d := real(t, app, "/transactions?transfer=spl")
	d.WaitFor("ineligible transfer explanation", has(d,
		"This transaction cannot be made into a transfer",
		"Splits, refunds, and balance adjustments cannot be paired as transfers.",
	))
	if strings.Contains(d.Text(), "Add another account first") {
		t.Errorf("ineligible transfer drawer incorrectly asked to add another account: %s", d.Text())
	}
}

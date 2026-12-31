// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestNewEventFromForm(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?open=new")
	s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
	s.Fill("Amount", "25.00")
	s.Fill("Where", "Party Store")
	choose(s, "Category", "Groceries")
	s.Press("button", "More choices")
	s.Press("radio", "New event")
	s.WaitFor("event name field", func() bool {
		return strings.Contains(s.Text(), "Name of the event")
	})
	s.Fill("Name of the event", "Garden party")
	press(t, s, "Add transaction")
	s.WaitFor("the message", has(s, "Transaction added"))

	events := kerneltest.All(t, app.Fixture, kernel.Events)
	if len(events) != 1 || events[0].Name != "Garden party" {
		t.Fatalf("events = %+v, want [Garden party]", events)
	}
	txns := kerneltest.All(t, app.Fixture, kernel.Transactions)
	if len(txns) != 4 {
		t.Fatalf("transactions = %d, want 4", len(txns))
	}
	s.Press("button", "Undo")
	s.WaitFor("undo removes event", func() bool { return len(kerneltest.All(t, app.Fixture, kernel.Events)) == 0 })
	if n := len(kerneltest.All(t, app.Fixture, kernel.Transactions)); n != 3 {
		t.Fatalf("transactions after undo = %d, want 3", n)
	}
}

func TestNoCategoryHasOneButton(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.CategoryID, d.Category, d.NoCategory, d.Waiting = "", "", true, true
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("the notice", has(s, "It needs a category.", "Choose category"))
	if strings.Contains(s.Text(), "Change category") {
		t.Error("a payment without a category still offers Change category")
	}

	// Once it has a category, Change category is offered in the row.
	s = open(t, examples(), "/transactions?open=foods")
	s.WaitFor("the button", has(s, "Change category"))
}

func TestNoCloseButtonAtEndOfRecord(t *testing.T) {
	s := open(t, examples(), "/transactions?open=foods")
	s.WaitFor("the record", has(s, "You spent $42.10 at Greenleaf Foods today."))
	for _, b := range s.QueryAll("[role=dialog] button") {
		if strings.TrimSpace(b.Text()) == "Close" {
			t.Error("the record drawer still shows a Close button")
		}
	}
}

func TestEarlierPaymentsOpen(t *testing.T) {
	// Same shop shows "This shop" and "Show all"; pressing an earlier payment opens it.
	s := open(t, examples(), "/transactions?open=foods")
	s.WaitFor("this shop", has(s, "This shop", "Show all", "−$38.40"))
	if links := s.QueryAll(`[role="dialog"] a[href="/transactions?open=foods-1"]`); len(links) != 1 {
		t.Fatalf("expected 1 link to /transactions?open=foods-1, got %d", len(links))
	}
	s.Press("link", "Dec 15")
	s.WaitFor("opened earlier payment", func() bool {
		return strings.Contains(s.Text(), "This no longer exists") || strings.Contains(s.Text(), "open=foods-1")
	})

	// Without same-shop payments, shows "Similar payments" and no "Show all".
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Usual = nil
		d.Similar = &transactions.Similar{ByShop: false, Rows: []transactions.Row{
			{Ref: transactions.Ref{ID: "corner"}, Day: d.Today.AddDate(0, 0, -2), Payee: "Corner Market", Amount: money.New(-4100, "USD"), Flow: transactions.Out},
		}}
	}
	s = open(t, f, "/transactions?open=foods")
	s.WaitFor("similar payments", has(s, "Similar payments", "Corner Market", "−$41.00"))
	if strings.Contains(s.Text(), "Show all") {
		t.Error("Similar payments should not show Show all")
	}
	s.Press("link", "Corner Market")
	s.WaitFor("opened similar payment", has(s, "You spent $31.75 at Corner Market"))
}

func TestSourceTexts(t *testing.T) {
	cases := []struct {
		name   string
		change func(*transactions.Details)
		want   []string
	}{
		{"csv", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d1", "stmt.csv", transactions.FormTable, ""
		},
			[]string{"From a CSV file", "stmt.csv"}},
		{"bank", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d2", "stmt.ofx", transactions.FormBank, ""
		},
			[]string{"From a bank file (OFX)", "stmt.ofx"}},
		{"sheet", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d3", "stmt.xlsx", transactions.FormSpreadsheet, ""
		},
			[]string{"From a spreadsheet", "stmt.xlsx"}},
		{"pdf", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d4", "stmt.pdf", transactions.FormPDF, ""
		},
			[]string{"From a PDF", "stmt.pdf"}},
		{"smart pdf", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d5", "stmt.pdf", transactions.FormPDF, "OpenAI"
		},
			[]string{"From a PDF, read with Smart+", "stmt.pdf", "Read by", "OpenAI"}},
		{"picture", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d6", "photo.jpg", transactions.FormPicture, ""
		},
			[]string{"From a picture", "photo.jpg"}},
		{"other file", func(d *transactions.Details) {
			d.ImportID, d.ImportName, d.ImportForm, d.ReadBy = "d7", "data.bin", transactions.FormOther, ""
		},
			[]string{"From a file", "data.bin"}},
		{"manual in import", func(d *transactions.Details) {
			d.Source, d.ImportID, d.ImportName, d.ReadBy = transactions.SourceManual, "d8", "stmt.csv", ""
		},
			[]string{"Added by hand to an import", "stmt.csv"}},
		{"manual", func(d *transactions.Details) {
			d.Source, d.ImportID, d.ImportName, d.ReadBy = transactions.SourceManual, "", "", ""
		},
			[]string{"Added by hand"}},
		{"assistant", func(d *transactions.Details) {
			d.Source, d.ImportID, d.ImportName, d.AgreedBy, d.ReadBy = transactions.SourceAssistant, "", "", "Maya", ""
		},
			[]string{"Added by the assistant after Maya agreed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := examples()
			f.record = tc.change
			s := open(t, f, "/transactions?open=foods")
			s.WaitFor("source text", has(s, tc.want...))
		})
	}
}

func TestRecordDrawerCrossLinksAndQuickActions(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.CategoryID, d.Category = "groceries", "Groceries"
		d.Members, d.MemberIDs = []string{"Ana"}, []string{"ana"}
		d.Tags = []string{"weekly", "organic food"}
		d.Lines = []transactions.Line{{ID: "1", CategoryID: "produce", Category: "Produce", Amount: money.New(-4210, "USD")}}
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("details", has(s, "Groceries", "Ana", "organic food", "Produce"))
	for _, want := range []string{
		`/categories?open=groceries`,
		`/categories?open=produce`,
		`/transactions?member=ana&months=all`,
		`/transactions?tag=organic+food&months=all`,
	} {
		if links := s.QueryAll(`[role="dialog"] a[href="` + want + `"]`); len(links) != 1 {
			t.Errorf("expected 1 link to %q, got %d", want, len(links))
		}
	}
	menus := s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)
	if len(menus) == 0 {
		t.Fatal("no drawer menu button")
	}
	s.User.Click(menus[0])
	s.WaitFor("menu items", has(s, "Split with the household", "Make this a bill"))
}

func TestRecurringTransactionDoesNotOfferMakeBill(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Source, d.ImportID, d.HasBill = transactions.SourceRecurring, "", true
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("recurring source", has(s, "Added by a bill"))
	menus := s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)
	if len(menus) == 0 {
		t.Fatal("no drawer menu button")
	}
	s.User.Click(menus[0])
	s.WaitFor("menu items", has(s, "Split with the household"))
	if strings.Contains(s.Text(), "Make this a bill") {
		t.Error("transaction with an existing bill must not offer Make this a bill")
	}
}

// Regression test for squad-1 L2 and specialist-8 L-1 / L-3:
// - Make this a bill disappears once the payment became a bill (Chevron),
// - returns when the bill is deleted,
// - and a payment whose bill is gone (like Netflix) does not say "Added by a bill" and offers Make this a bill.
func TestMakeBillHidesAfterBillCreatedAndReturnsWhenDeleted(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "tx-chevron", AccountID: "checking", CategoryID: "food", Payee: "Chevron",
			Date: march(12), Amount: money.New(-5200, "USD"), Source: domain.TxnSourceManual,
		},
		domain.Transaction{
			ID: "tx-netflix-orphan", AccountID: "checking", CategoryID: "food", Payee: "Netflix",
			Date: march(11), Amount: money.New(-1799, "USD"), Source: domain.TxnSourceRecurring,
		},
	)

	// 1. Orphan recurring payment (no Netflix bill): must not say "Added by a bill" and MUST offer "Make this a bill".
	s := real(t, app, "/transactions?open=tx-netflix-orphan")
	s.WaitFor("netflix drawer", has(s, "Netflix"))
	if strings.Contains(s.Text(), "Added by a bill") {
		t.Errorf("payment with no bill must not say Added by a bill:\n%s", s.Text())
	}
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("make bill offered for orphan", has(s, "Make this a bill"))

	// 2. Chevron before bill exists: offers Make this a bill.
	s = real(t, app, "/transactions?open=tx-chevron")
	s.WaitFor("chevron drawer", has(s, "Chevron"))
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("make bill offered before", has(s, "Make this a bill"))

	// 3. After Chevron becomes a bill: Make this a bill is gone.
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rec-chevron", Label: "Chevron", Amount: money.New(-5200, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.April, 12, 0, 0, 0, 0, time.UTC),
		AccountID: "checking", CategoryID: "food",
	})
	s = real(t, app, "/transactions?open=tx-chevron")
	s.WaitFor("chevron drawer with bill", has(s, "Chevron"))
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("menu open without make bill", has(s, "Split with the household"))
	if strings.Contains(s.Text(), "Make this a bill") {
		t.Error("Chevron must not offer Make this a bill after the bill exists")
	}

	// 4. After deleting the Chevron bill: Make this a bill is offered again.
	if _, err := app.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.deleteBill", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Recurring, "rec-chevron")
			return err
		},
	}); err != nil {
		t.Fatal(err)
	}
	s = real(t, app, "/transactions?open=tx-chevron")
	s.WaitFor("chevron drawer after delete", has(s, "Chevron"))
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("make bill returns", has(s, "Make this a bill"))
}

func TestSplitPaymentShowsSplitAndOpensExisting(t *testing.T) {
	total := money.New(4471, "USD")
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Belongs = []transactions.Belongs{{
			Kind: transactions.LinkShared, RecordID: "cost-barbers", Name: "Main Street Barbers", Amount: &total,
		}}
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("belongs shows split", has(s, "Split with the household", "Main Street Barbers"))
	if links := s.QueryAll(`[role="dialog"] a[href="/household?open=cost-barbers"]`); len(links) != 1 {
		t.Fatalf("expected 1 link to /household?open=cost-barbers, got %d", len(links))
	}
	menus := s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)
	if len(menus) == 0 {
		t.Fatal("no drawer menu button")
	}
	s.User.Click(menus[0])
	s.WaitFor("menu shows Show household split", has(s, "Show household split"))
	// Menu must not offer creating a second split.
	for _, item := range s.QueryAll(`[role="menuitem"]`) {
		if strings.TrimSpace(item.Text()) == "Split with the household" {
			t.Error("split payment menu must not offer Split with the household")
		}
	}
}

// Regression test for R7-specialist-10-4: when an earlier similar payment changes (e.g. $77.77
// undone back to $50.00) while a newer payment's drawer is open and Usual is nil, the open drawer
// updates immediately to show $50.00 without closing and reopening.
func TestOpenDrawerRefreshesWhenSimilarPaymentChanges(t *testing.T) {
	app := household(t)
	api := transactions.New(app.Kernel)

	// Seed two payments to the same shop (fewer than 3 so Usual is nil), edit the earlier one from
	// $50.00 to $77.77, open the newer payment, then Undo the edit.
	day1 := march(8)
	day2 := march(14)
	if _, err := api.Add(t.Context(), transactions.Draft{
		ID: "shop-old", AccountID: "checking", CategoryID: "food", Payee: "Corner Baker",
		Day: day1, Amount: new(money.New(5000, "USD")),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), transactions.Draft{
		ID: "shop-new", AccountID: "checking", CategoryID: "food", Payee: "Corner Baker",
		Day: day2, Amount: new(money.New(2000, "USD")),
	}); err != nil {
		t.Fatal(err)
	}
	form, err := api.Form(t.Context(), "shop-old", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Amount = new(money.New(7777, "USD"))
	receipt, err := api.Edit(t.Context(), form.Edit)
	if err != nil {
		t.Fatal(err)
	}

	s := real(t, app, "/transactions?open=shop-new")
	s.WaitFor("shows edited $77.77", has(s, "Corner Baker", "−$77.77"))

	if _, err := app.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("refreshes to $50.00 without stale $77.77", func() bool {
		text := s.Text()
		return strings.Contains(text, "−$50.00") && !strings.Contains(text, "77.77")
	})
}

func TestBalanceCorrectionSourceText(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Flow = transactions.Correction
		d.Source = transactions.SourceManual
		d.Tags = nil
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("correction source", has(s, "Added by CashFlux to match your balance"))
	if strings.Contains(s.Text(), "Added by hand") {
		t.Errorf("balance correction falsely said Added by hand: %s", s.Text())
	}
}

func TestCompleteTransferNotFiledSplitOrPaired(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tr-out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tg-1", Date: march(10), Payee: "To Rainy Day", Desc: "To Rainy Day", Amount: usd(-100_00), Reviewed: true},
		domain.Transaction{ID: "tr-in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tg-1", Date: march(10), Payee: "From Everyday Checking", Desc: "From Everyday Checking", Amount: usd(100_00), Reviewed: true})

	for _, verb := range []string{"categorize", "split", "transfer"} {
		t.Run(verb, func(t *testing.T) {
			s := real(t, app, "/transactions?"+verb+"=tr-out")
			s.WaitFor("record drawer", has(s, "You moved $100 from Everyday Checking to Rainy Day"))
			text := s.Text()
			for _, bad := range []string{"knows about it", "Save category", "Save split", "Where did it go?"} {
				if strings.Contains(text, bad) {
					t.Errorf("?%s=tr-out unexpectedly showed %q:\n%s", verb, bad, text)
				}
			}
		})
	}

	t.Run("keyboard c ignores paired transfer", func(t *testing.T) {
		s := wideReal(t, app, "/transactions")
		s.WaitFor("transfer row", has(s, "Everyday Checking → Rainy Day"))
		for _, link := range s.QueryAll("tbody th a") {
			if strings.Contains(link.Text(), "Everyday Checking → Rainy Day") {
				s.User.Press(link, "c")
				break
			}
		}
		s.Rest()
		if len(s.QueryAll("[role=dialog]")) != 0 {
			t.Errorf("pressing c on paired transfer opened dialog: %s", dialogText(s))
		}
	})
}

func TestMatchedStatementDateUsesFullDateNotToday(t *testing.T) {
	app := webuitest.New(t)
	today := march(18)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{
			ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OpeningBalance: usd(1_000_00),
			Reconciliations: []domain.Reconciliation{{At: today, StatementDate: today, StatementBalance: usd(960_00)}},
		})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "shop", AccountID: "checking", Date: march(10), Payee: "Corner Market", Desc: "Corner Market",
			Amount: usd(-40_00), CategoryID: "food", Cleared: true, ClearedAt: today,
		})

	s := real(t, app, "/transactions?open=shop")
	s.WaitFor("details matched statement", has(s, "Statement", "statement"))
	if !strings.Contains(s.Text(), "Matched with the Mar 18, 2026 statement") {
		t.Errorf("details matched statement text = %q, want 'Matched with the Mar 18, 2026 statement'", dialogText(s))
	}

	s2 := real(t, app, "/transactions?edit=shop")
	s2.WaitFor("edit form", has(s2, "statement"))
	if !strings.Contains(s2.Text(), "your Mar 18, 2026 statement") {
		t.Errorf("edit matched statement help = %q, want 'your Mar 18, 2026 statement'", dialogText(s2))
	}
}

func readMenuLabelsAndSeparators(s *webuitest.Screen) []string {
	var out []string
	for _, el := range s.QueryAll(`[role="menu"] [role="menuitem"], [role="menu"] [role="menuitemcheckbox"], [role="menu"] [role="separator"]`) {
		if role, _ := el.Attr("role"); role == "separator" {
			out = append(out, "---")
		} else if text := strings.TrimSpace(el.Text()); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func assertCleanSeparators(t *testing.T, name string, entries []string) {
	t.Helper()
	if len(entries) == 0 {
		t.Fatalf("%s: empty menu", name)
	}
	if entries[0] == "---" || entries[len(entries)-1] == "---" {
		t.Errorf("%s: separator at end of menu: %v", name, entries)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i] == "---" && entries[i-1] == "---" {
			t.Errorf("%s: two separators in a row: %v", name, entries)
		}
	}
}

func TestRecordDrawerMoreMenuGroups(t *testing.T) {
	// Spending transaction with all four groups populated.
	f := examples()
	f.record = func(d *transactions.Details) {
		d.CanAccept, d.CanUnfile, d.CanCategorize = true, true, true
		d.CanSplit, d.CanTransfer, d.CanMakeTemplate = true, true, true
		d.BankText = "GREENLEAF FOODS 0012"
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("drawer", has(s, "Change category", "More"))
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("menu open", has(s, "Always file it like this", "Delete"))
	got := readMenuLabelsAndSeparators(s)
	assertCleanSeparators(t, "spending", got)
	want := []string{
		"Looks right",
		"Take the category off",
		"Always file it like this",
		"---",
		"Split",
		"Split with the household",
		"Make it a transfer",
		"Link to something",
		"Leave out of reports",
		"---",
		"Make this a bill",
		"Save as template",
		"Rename everywhere",
		"Add a to-do",
		"---",
		"History",
		"Delete",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("spending More menu:\ngot  %v\nwant %v", got, want)
	}

	// Neighbour cases: empty first group, income with money back, transfer, unpaired transfer, split, refund, viewer.
	cases := []struct {
		name   string
		change func(*transactions.Details)
	}{
		{"income", func(d *transactions.Details) {
			d.Flow = transactions.In
			d.Amount = money.New(10000, "USD")
			d.Back = nil
			d.CanCategorize, d.CanSplit, d.CanTransfer, d.CanMakeTemplate = true, true, false, true
		}},
		{"paired transfer", func(d *transactions.Details) {
			d.Flow = transactions.Moved
			d.Other = "Savings"
			d.CanCategorize, d.CanUnfile, d.CanAccept, d.CanSplit = false, false, false, false
			d.CanTransfer, d.CanEndTransfer, d.CanMakeTemplate = false, true, false
			d.BankText = ""
		}},
		{"unpaired transfer", func(d *transactions.Details) {
			d.Flow = transactions.Moved
			d.Other = ""
			d.Unpaired = true
			d.CanCategorize, d.CanUnfile, d.CanAccept, d.CanSplit = false, false, false, false
			d.CanTransfer, d.CanEndTransfer, d.CanMakeTemplate = true, false, false
			d.BankText = ""
		}},
		{"split payment", func(d *transactions.Details) {
			d.Lines = []transactions.Line{{ID: "1", Category: "Groceries", Amount: money.New(-4210, "USD")}}
			d.CanCategorize, d.CanUnfile, d.CanAccept, d.CanSplit = false, false, false, true
			d.BankText = ""
		}},
		{"linked refund", func(d *transactions.Details) {
			d.Flow = transactions.In
			d.Amount = money.New(2000, "USD")
			back := money.New(2000, "USD")
			d.Back = &back
			d.CanCategorize, d.CanSplit, d.CanTransfer = true, false, false
		}},
		{"booked by bill", func(d *transactions.Details) {
			d.Source = transactions.SourceRecurring
			d.HasBill = true
			d.CanCategorize, d.CanUnfile, d.CanAccept, d.CanSplit = true, true, false, false
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := examples()
			f.record = tc.change
			s := open(t, f, "/transactions?open=foods")
			s.WaitFor("drawer", func() bool { return len(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)) == 1 })
			s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
			s.WaitFor("menu open", has(s, "History", "Delete"))
			entries := readMenuLabelsAndSeparators(s)
			assertCleanSeparators(t, tc.name, entries)
		})
	}

	// Viewer has no More menu.
	f = examples()
	f.record = func(d *transactions.Details) { d.CanEdit = false }
	s = open(t, f, "/transactions?open=foods")
	s.WaitFor("viewer drawer", has(s, "Greenleaf Foods"))
	if n := len(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)); n != 0 {
		t.Errorf("viewer saw %d More buttons, want 0", n)
	}
}

func TestBalanceCorrectionMoreMenuOmitsReportAndReuseItems(t *testing.T) {
	f := examples()
	f.record = func(d *transactions.Details) {
		d.Flow = transactions.Correction
		d.Amount = money.New(-5000, "USD")
		d.CanCategorize, d.CanUnfile, d.CanAccept, d.CanSplit = false, false, false, false
		d.CanTransfer, d.CanEndTransfer = false, false
		d.CanMakeTemplate = true
		d.BankText = ""
	}
	s := open(t, f, "/transactions?open=foods")
	s.WaitFor("correction drawer", func() bool { return len(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)) == 1 })
	s.User.Click(s.QueryAll(`[role="dialog"] button[aria-haspopup="menu"]`)[0])
	s.WaitFor("menu open", has(s, "History", "Delete"))
	entries := readMenuLabelsAndSeparators(s)
	assertCleanSeparators(t, "balance correction", entries)
	for _, forbidden := range []string{"Leave out of reports", "Split with the household", "Make this a bill", "Save as template"} {
		for _, got := range entries {
			if got == forbidden {
				t.Errorf("balance correction More menu still offers %q: %v", forbidden, entries)
			}
		}
	}
}

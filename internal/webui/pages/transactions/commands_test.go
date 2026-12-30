// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// typeInto types into a field that offers names, which is drawn again as the names follow the text.
func typeInto(s *webuitest.Screen, label, text string) {
	for _, letter := range text {
		s.User.Type(s.Field(label), string(letter))
	}
}

func TestAdd(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?open=new")
	s.Fill("Amount", "12.50")
	typeInto(s, "Where", "Greenleaf Foods")
	press(t, s, "Add transaction")
	s.WaitFor("the new one", func() bool { return len(told(f, &f.drafts)) == 1 })
	d := told(f, &f.drafts)[0]
	if d.ID == "" || d.Amount == nil || d.Amount.Amount != 1250 || d.Payee != "Greenleaf Foods" || d.ComesIn {
		t.Errorf("saved %+v", d)
	}
	if d.CategoryID != "groceries" || d.AccountID != "card" {
		t.Errorf("a known payee did not bring its category and account: %+v", d)
	}
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll("form")) == 0 })
}

func TestAddNeedsAnAmount(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?open=new")
	s.WaitFor("the form", has(s, "Moved between your own accounts?"))
	press(t, s, "Add transaction")
	s.WaitFor("the reason", func() bool { return len(s.QueryAll("[aria-invalid=true]")) > 0 })
	if len(told(f, &f.drafts)) > 0 {
		t.Error("it was saved without an amount")
	}
}

func TestEdit(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?edit=foods")
	s.WaitFor("the form", has(s, "Edit transaction"))
	s.Fill("Amount", "44")
	press(t, s, "Save changes")
	s.WaitFor("the change", func() bool { return len(told(f, &f.drafts)) == 1 })
	if d := told(f, &f.drafts)[0]; d.ID != "foods" || d.Amount.Amount != 4400 || d.CategoryID != "groceries" {
		t.Errorf("saved %+v", d)
	}
}

func TestEditWayBack(t *testing.T) {
	t.Run("save from drawer returns to record and Back returns to list", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions")
		s.WaitFor("list", has(s, "Greenleaf Foods"))
		s.Router().Navigate("/transactions?open=foods")
		s.WaitFor("record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		s.Press("button", "Edit")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Fill("Amount", "44")
		press(t, s, "Save changes")
		s.WaitFor("back at record drawer", has(s, "You spent $44 at Greenleaf Foods today."))
		if got := s.Router().PeekQuery("open"); got != "foods" {
			t.Fatalf("after Save, open=%q (edit=%q), want foods", got, s.Router().PeekQuery("edit"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back from record, open=%q, want empty", got)
		}
	})

	t.Run("cancel from drawer returns to record", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions")
		s.WaitFor("list", has(s, "Greenleaf Foods"))
		s.Router().Navigate("/transactions?open=foods")
		s.WaitFor("record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		s.Press("button", "Edit")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Press("button", "Cancel")
		s.WaitFor("back at record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		if got := s.Router().PeekQuery("open"); got != "foods" {
			t.Fatalf("after Cancel, open=%q (edit=%q), want foods", got, s.Router().PeekQuery("edit"))
		}
	})

	t.Run("cross on edit from drawer returns to record and Back closes drawer", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions")
		s.WaitFor("list", has(s, "Greenleaf Foods"))
		s.Router().Navigate("/transactions?open=foods")
		s.WaitFor("record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		s.Press("button", "Edit")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Press("button", "Close")
		s.WaitFor("back at record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		if got := s.Router().PeekQuery("open"); got != "foods" || s.Router().PeekQuery("edit") != "" {
			t.Fatalf("after Close, open=%q edit=%q, want open=foods", got, s.Router().PeekQuery("edit"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
	})

	t.Run("delete from edit opened from drawer goes to list", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions")
		s.WaitFor("list", has(s, "Greenleaf Foods"))
		s.Router().Navigate("/transactions?open=foods")
		s.WaitFor("record drawer", has(s, "You spent $42.10 at Greenleaf Foods today."))
		s.Press("button", "Edit")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Press("button", "Delete")
		s.WaitFor("drawer closed after delete", func() bool { return len(s.QueryAll("[role=dialog]")) == 0 })
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Delete, open=%q, want empty", got)
		}
	})

	t.Run("from Review returns to Review record", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions?review=waiting")
		s.WaitFor("review", has(s, "Corner Market"))
		s.Router().Navigate("/transactions?open=corner&review=waiting")
		s.WaitFor("record drawer", has(s, "You spent $31.75"))
		s.Press("button", "Edit")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Press("button", "Cancel")
		s.WaitFor("back at review record", has(s, "You spent $31.75"))
		if got := s.Router().PeekQuery("open"); got != "corner" || s.Router().PeekQuery("review") != "waiting" {
			t.Errorf("after Cancel from Review edit: open=%q review=%q", got, s.Router().PeekQuery("review"))
		}
	})

	t.Run("direct edit address closes to list", func(t *testing.T) {
		f := examples()
		s := open(t, f, "/transactions?edit=foods")
		s.WaitFor("edit form", has(s, "Edit transaction"))
		s.Press("button", "Cancel")
		s.WaitFor("closed to list", func() bool { return len(s.QueryAll("[role=dialog]")) == 0 })
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Cancel from direct edit, open=%q, want empty", got)
		}
	})
}

func TestRefusedStaysOpen(t *testing.T) {
	f := examples()
	f.refuse = kernel.ErrBusy
	s := open(t, f, "/transactions?edit=foods")
	s.WaitFor("the form", has(s, "Edit transaction"))
	s.Fill("Amount", "44")
	press(t, s, "Save changes")
	s.WaitFor("the reason", func() bool { return len(s.QueryAll("[role=alert]")) > 0 })
	if len(s.QueryAll("form")) == 0 || s.Field("Amount").Value() != "44" {
		t.Error("the input is gone")
	}
}

func TestUseSuggestion(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions")
	s.WaitFor("the suggestion", has(s, "Use Groceries"))
	s.Press("button", "Use Groceries: Corner Market")
	s.WaitFor("the category", func() bool { return len(told(f, &f.chosen)) == 1 })
	if c := told(f, &f.chosen)[0]; c.CategoryID != "groceries" || c.Transactions[0].ID != "corner" || c.Transactions[0].Stamp == "" {
		t.Errorf("filed %+v", c)
	}
	s.WaitFor("the message", has(s, "Filed under Groceries"))
}

// The row has a button for the suggestion only. Whoever wants another category finds it in the menu.
func TestAnotherThanTheSuggestedCategory(t *testing.T) {
	s := open(t, examples(), "/transactions")
	s.WaitFor("the suggestion", has(s, "Use Groceries"))
	s.Press("button", "More for Corner Market")
	s.Press("menuitem", "Other category")
	s.WaitFor("the form", has(s, "Save category"))
}

func TestReviewGoesOn(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?review=waiting&categorize=corner")
	s.WaitFor("the first", has(s, "This is 1 of 2."))
	press(t, s, "Save category")
	s.WaitFor("the category", func() bool { return len(told(f, &f.chosen)) == 1 })
	s.WaitFor("the next one", has(s, "SQ KIOSK 4471", "$12.90"))
}

func TestDelete(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Corner Market"))
	s.Press("button", "More for Corner Market")
	s.Press("menuitem", "Delete")
	s.WaitFor("it to go", without(s, "Corner Market"))
	s.WaitFor("the message", has(s, "1 transaction deleted"))
}

func TestChangeSeveral(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?account=checking")
	s.Press("button", "Select")
	s.Press("button", "Select all 6")
	s.Press("button", "Change")
	s.WaitFor("the form", has(s, "Change 6 transactions"))
	cat := s.Field("Category")
	if cat == nil {
		t.Fatal("Category select not found in bulk change form")
	}
	catID, _ := cat.Attr("id")
	var opts []string
	for _, opt := range s.QueryAll("#" + catID + " option") {
		opts = append(opts, strings.TrimSpace(opt.Text()))
	}
	if len(opts) == 0 || opts[0] != "Leave as it is" {
		t.Fatalf("Category options = %v, want first option to be \"Leave as it is\"", opts)
	}
	if slices.Contains(opts, "Choose one") {
		t.Fatalf("Category options %v contain redundant \"Choose one\" alongside \"Leave as it is\"", opts)
	}
	s.Press("radio", "Yes")
	// The form is locked until it has said what the new choice would do.
	s.WaitFor("the preview", func() bool {
		return slices.ContainsFunc(told(f, &f.previewed), func(c transactions.Change) bool { return c.Cleared != nil })
	})
	press(t, s, "Save changes")
	s.WaitFor("the change", func() bool { return len(told(f, &f.change)) == 1 })
	if c := told(f, &f.change)[0]; len(c.Transactions) != 6 || c.Cleared == nil || !*c.Cleared || c.CategoryID != nil || c.LeftOut != nil {
		t.Errorf("changed %+v", c)
	}
}

// "Select all" means all that match, not only the rows the list has shown so far.
func TestSelectAllReachesWhatIsNotShown(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) { p.Groups, p.Left = p.Groups[:1], p.Count-1 }
	s := open(t, f, "/transactions?account=checking")
	s.Press("button", "Select")
	s.Press("button", "Select all 6")
	// The bar is the last to say More; the menus of the rows have names of their own.
	more := slices.DeleteFunc(s.QueryAll("button"), func(el *testkit.TestEl) bool {
		_, named := el.Attr("aria-label")
		return named || !strings.HasPrefix(strings.TrimSpace(el.Text()), "More")
	})
	s.User.Click(more[len(more)-1])
	s.Press("menuitem", "Delete")
	s.WaitFor("the message", has(s, "6 transactions deleted"))
	if gone := told(f, &f.gone); len(gone) != 6 || slices.ContainsFunc(gone, func(r transactions.Ref) bool { return r.Stamp == "" }) {
		t.Errorf("deleted %+v", gone)
	}
}

func TestAddLine(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=line")
	s.User.Type(s.Find("textbox", "What did you pay?"), "42 Tea House yesterday")
	s.WaitFor("how it is read", has(s, "$42 at Tea House, yesterday", "Choose a category under More details"))
	press(t, s, "Add")
	s.WaitFor("the new one", has(s, "Added just now"))
}

func TestAsksForWhatTheAddressSays(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?month=2026-11&category=home,travel&member=maya&state=left-out&source=imported&by=shop&show=100")
	s.WaitFor("an answer", func() bool { return len(told(f, &f.asked)) > 0 })
	v := told(f, &f.asked)[0]
	if v.Time.Kind != transactions.Month || v.Time.From.Format("2006-01") != "2026-11" || len(v.CategoryIDs) != 2 || v.MemberIDs[0] != "maya" ||
		v.State != transactions.LeftOut || v.Source != "imported" || v.By != transactions.ByShop || v.Limit != 100 {
		t.Errorf("asked for %+v", v)
	}
}

// A link can ask for amounts before the page knows the household's currency.
func TestAsksForAmounts(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions?min=100&max=250.50")
	s.WaitFor("the amounts", func() bool {
		return slices.ContainsFunc(told(f, &f.asked), func(v transactions.View) bool {
			return v.Min != nil && v.Max != nil && *v.Min == money.New(100_00, "USD") && *v.Max == money.New(250_50, "USD")
		})
	})
	s.WaitFor("what narrows the list", has(s, "$100 to $250.50"))
}

func TestFollowsTheAddress(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("this month", has(s, "Greenleaf Foods"))
	s.Press("button", "Previous month")
	s.WaitFor("the month before", has(s, "Lakeside Title and Escrow Company"))
	s.Press("button", "Previous month")
	s.WaitFor("an empty month", has(s, "Nothing in October"))
	s.Press("button", "Show all dates")
	s.WaitFor("everything", has(s, "Greenleaf Foods", "Lakeside Title and Escrow Company"))
	s.User.Click(s.QueryAll("#order button")[0])
	s.Press("menuitemradio", "Calendar")
	s.WaitFor("the calendar", has(s, "Choose a day to see what is on it"))
}

func TestUseAll(t *testing.T) {
	f := examples()
	f.review = func(r *transactions.Review) {
		if len(r.Tiers) == 0 || r.Tiers[0].Kind != transactions.TierSure {
			return
		}
		twice := r.Tiers[0].Merchants[0]
		twice.ID, twice.Payee = "other", "Hillside Market"
		twice.Transactions = []transactions.Ref{{ID: "foods", Stamp: "1"}, {ID: "power", Stamp: "1"}}
		r.Tiers[0].Merchants = append(r.Tiers[0].Merchants, twice)
		r.Sure = []transactions.Categorized{
			{Transactions: r.Tiers[0].Merchants[0].Transactions, CategoryID: "groceries"},
			{Transactions: twice.Transactions, CategoryID: "groceries"},
		}
		r.SureCount = 3
	}
	s := open(t, f, "/transactions?review=waiting")
	s.WaitFor("the suggestions", has(s, "Suggestions we are sure of", "Hillside Market"))
	s.Press("button", "Use all 3")
	s.WaitFor("the categories", func() bool { return len(told(f, &f.chosen)) == 2 })
	if c := told(f, &f.chosen); c[0].CategoryID != "groceries" || len(c[1].Transactions) != 2 {
		t.Errorf("filed %+v", c)
	}
	s.WaitFor("the message", has(s, "3 transactions filed"))
}

func TestSplit(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=boots")
	s.WaitFor("the record", has(s, "Change category", "More"))
	s.QueryAll("[role=dialog] [data-button-row] button[aria-haspopup=menu]")[0].Click()
	s.Press("menuitem", "Split")
	s.WaitFor("the whole", has(s, "Split $89.90", "$89.90 in all at Summit Outfitters.", "The rest: $89.90"))
	s = open(t, page.Example(), "/transactions?split=warehouse")
	s.WaitFor("the parts", has(s, "$184.60 in all at Harbor Warehouse Club.", "The rest: $20"))
	if buttons := len(s.QueryAll(`input[type="radio"]`)); buttons != 2 {
		t.Errorf("%d round buttons, want only amount and percent", buttons)
	}
	press(t, s, "Do not split")
	s.WaitFor("the message", has(s, "No longer split"))
	s.WaitFor("the list without it", without(s, "3 categories"))
}

func TestDownload(t *testing.T) {
	s := open(t, page.Example(), "/transactions?account=card")
	s.WaitFor("the list", has(s, "Greenleaf Foods"))
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitem", "Download")
	// Outside a browser there is nowhere to put a file, and the page says so.
	s.WaitFor("an answer", func() bool { return len(s.QueryAll("[role=alert]")) > 0 })
}

type manyAccounts struct{ transactions.API }

func (m manyAccounts) Form(ctx context.Context, id string, seed transactions.Seed) (transactions.Form, error) {
	f, err := m.API.Form(ctx, id, seed)
	if err != nil {
		return f, err
	}
	f.Accounts = []transactions.AccountChoice{
		{ID: "a1", Name: "Checking", Currency: "USD"},
		{ID: "a2", Name: "Savings", Currency: "USD"},
		{ID: "a3", Name: "Card One", Currency: "USD"},
		{ID: "a4", Name: "Card Two", Currency: "USD"},
		{ID: "a5", Name: "Reserve", Currency: "USD"},
	}
	f.AccountID = "a1"
	return f, nil
}

func TestAccountSelectWithManyAccountsHasNoChooseOne(t *testing.T) {
	s := open(t, manyAccounts{API: page.Example()}, "/transactions?open=new")
	s.WaitFor("the account select", func() bool { return len(s.QueryAll("select option")) == 5 })
	for _, opt := range s.QueryAll("select option") {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("unexpected redundant 'Choose one' option on preselected Account select")
		}
	}
}

type heldCategorize struct {
	transactions.API
	entered chan struct{}
	release chan struct{}
	calls   chan transactions.Categorized
}

func (h *heldCategorize) Categorize(ctx context.Context, c transactions.Categorized) (kernel.Receipt, error) {
	select {
	case h.entered <- struct{}{}:
	default:
	}
	<-h.release
	h.calls <- c
	return h.API.Categorize(ctx, c)
}

func TestUseSuggestionTwice(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		rules.Rule{ID: "r1", Match: "Corner Market", SetCategoryID: "food"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "corner", AccountID: "checking", Date: march(10), Payee: "Corner Market", Desc: "Corner Market", Amount: usd(-31_75)})

	api := &heldCategorize{
		API:     transactions.New(app.Kernel),
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
		calls:   make(chan transactions.Categorized, 4),
	}
	s := app.Open(t, "/transactions", "/transactions?review=waiting", page.Page(api), page.Copy)
	s.WaitFor("the suggestion", has(s, "Use Groceries"))
	btn := s.Find("button", "Use Groceries: Corner Market")
	s.User.Click(btn)
	<-api.entered
	s.User.Click(btn)
	close(api.release)

	s.WaitFor("the message", has(s, "Filed under Groceries"))
	s.Rest()
	if got := len(api.calls); got != 1 {
		t.Fatalf("Categorize called %d times on double click, want 1", got)
	}
	if strings.Contains(s.Text(), "Someone changed this") {
		t.Fatalf("unexpected conflict message after double click: %s", s.Text())
	}

	// After Undo brings back the exact same stamp, clicking the button again works.
	s.Press("button", "Undo")
	s.WaitFor("suggestion restored", has(s, "Use Groceries"))
	s.Press("button", "Use Groceries: Corner Market")
	s.WaitFor("re-filed", has(s, "Filed under Groceries"))
	if got := len(api.calls); got != 2 {
		t.Fatalf("Categorize called %d times after Undo + second press, want 2", got)
	}
}

func TestSplitHelpMatchesAmountOrPercent(t *testing.T) {
	s := open(t, page.Example(), "/transactions?split=warehouse")
	s.WaitFor("amount help", has(s, "Leave one amount empty and it gets the rest."))
	s.Press("radio", "Percent")
	s.WaitFor("percent help", has(s, "Leave one percent empty and it gets the rest."))
	if strings.Contains(s.Text(), "Leave one amount empty") {
		t.Errorf("percent mode still showed amount help: %s", s.Text())
	}
}

func TestUseThenDeleteIsNotSwallowed(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		rules.Rule{ID: "r1", Match: "Corner Market", SetCategoryID: "food"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "corner", AccountID: "checking", Date: march(10), Payee: "Corner Market", Desc: "Corner Market", Amount: usd(-31_75)})

	api := &heldCategorize{
		API:     transactions.New(app.Kernel),
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
		calls:   make(chan transactions.Categorized, 4),
	}
	s := app.Open(t, "/transactions", "/transactions?months=all", page.Page(api), page.Copy)
	s.WaitFor("the suggestion", has(s, "Use Groceries"))
	s.User.Click(s.Find("button", "Use Groceries: Corner Market"))
	<-api.entered
	s.Press("button", "More for Corner Market")
	s.WaitFor("menu", has(s, "Delete"))
	s.User.Click(s.Find("menuitem", "Delete"))
	close(api.release)

	s.WaitFor("the message", has(s, "Filed under Groceries"))
	s.Rest()
	refs, err := api.Refs(context.Background(), []string{"corner"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) == 1 && !strings.Contains(s.Text(), "changed this") {
		t.Fatalf("Delete was swallowed: entry still exists with no conflict notice:\n%s", s.Text())
	}
}

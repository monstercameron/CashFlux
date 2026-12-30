// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestSavedViews(t *testing.T) {
	f, api := household(t)
	view := transactions.View{CategoryIDs: []string{"food", "fun"}, Time: transactions.Time{Kind: transactions.Months, Months: 2}, Min: size(5_00), Limit: 9}
	done(t)(api.SaveView(t.Context(), "v", " Groceries ", view))
	p := page(t, api, transactions.View{CategoryIDs: []string{"fun", "food"}, Time: transactions.Time{Kind: transactions.Days, From: on(2, 1), To: day(31)}, Min: size(5_00)})
	same(t, "the same view", []any{p.ActiveViewID, p.Views[0].Name, p.Views[0].View.Time.From, p.Views[0].Limit == nil}, []any{"v", "Groceries", on(2, 1), true})
	same(t, "another", page(t, api, transactions.View{}).ActiveViewID, "")

	view.Tags = []string{"gifts"}
	done(t)(api.SaveView(t.Context(), "w", "gro\x00ceries\n", view))
	p = page(t, api, view)
	same(t, "replaced", []any{len(p.Views), p.ActiveViewID, p.Views[0].Name}, []any{1, "v", "groceries"})
	for _, name := range []string{" ", "\u200b"} {
		refused(t, transactions.ProblemViewName)(api.SaveView(t.Context(), "x", name, view))
	}
	if _, err := api.SaveView(t.Context(), "", "New", view); err == nil {
		t.Error("saved without an id")
	}
	done(t)(api.ForgetView(t.Context(), "v"))
	same(t, "gone", len(page(t, api, view).Views), 0)
	for _, err := range []error{second(api.ForgetView(t.Context(), "v")), second(api.RemoveLimit(t.Context(), "v"))} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("a view that is gone: %v", err)
		}
	}
	_ = f
}

// What a saved view comes to is what the page says when somebody follows the link to it.
func TestSavedAnswers(t *testing.T) {
	f, api := household(t)
	month := transactions.Time{Kind: transactions.Days, From: day(1), To: day(31)}
	done(t)(api.SaveView(t.Context(), "fun", "Fun", transactions.View{CategoryIDs: []string{"fun"}, Time: month}))
	done(t)(api.SaveView(t.Context(), "ana", "Ana's shoes", transactions.View{Shop: "Shoe Shop", MemberIDs: []string{"ana"}}))
	done(t)(api.SaveView(t.Context(), "bank", "Checking", transactions.View{AccountIDs: []string{"checking"}}))
	done(t)(api.SaveView(t.Context(), "other", "Not asked for", transactions.View{}))
	kept := `{"id":"limit","name":"limit","criteria":{"text":"whole","periodPreset":"this-month"},"threshold":10000}`
	raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.SettingValues, "cashflux:saved-txn-views")
		return raw, err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", strings.TrimSuffix(raw, "}")+`,"limit":`+quote(kept)+"}")

	ids := []string{"fun", "ana", "bank", "limit", "gone"}
	for _, member := range []string{"", "ben"} {
		got, err := api.SavedAnswers(t.Context(), ids, member)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "found", slices.Sorted(maps.Keys(got)), []string{"ana", "bank", "fun", "limit"})
		for id, saved := range got {
			same(t, id+" as on the page for "+member, saved.Answer, page(t, api, saved.View).Answer)
		}
		var everybody []string
		if member != "" {
			everybody = []string{member}
		}
		same(t, "whose, for "+member, []any{got["fun"].View.MemberIDs, got["ana"].View.MemberIDs, got["limit"].Limit == nil}, []any{everybody, []string{"ana"}, member != ""})
		if member == "ben" { // his part of a split
			same(t, "fun for one member", got["fun"].Answer.Spent.Amount, usd(40_00))
		}
	}
	if got, err := api.SavedAnswers(t.Context(), nil, ""); err != nil || len(got) != 0 {
		t.Errorf("without views: %v, %v", got, err)
	}
	if _, err := api.SavedAnswers(t.Context(), ids, "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("for a member who is gone: %v", err)
	}
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", "{")
	if got, err := api.SavedAnswers(t.Context(), ids, ""); err != nil || len(got) != 0 {
		t.Errorf("views that nobody can read: %+v, %v", got, err)
	}
}

func second[T any](_ T, err error) error { return err }

// Views of the former page keep what they show, and the limit somebody set on them still speaks up.
func TestViewsOfTheFormerPage(t *testing.T) {
	f, api := household(t)
	saved := func(name, criteria, more string) string {
		return `"` + name + `":` + quote(`{"id":"`+name+`","name":"`+name+`","criteria":{`+criteria+`}`+more+`}`)
	}
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", "{"+strings.Join([]string{
		saved("a", `"text":"whole","periodPreset":"this-month","flow":"out","sort":"amount","cleared":"no"`, `,"threshold":10000`),
		saved("b", `"periodPreset":"last-month","uncategorized":true,"flow":"in","sort":"payee","cleared":"yes"`, `,"threshold":10000`),
		saved("c", `"periodPreset":"last-three-months","amountMin":"5","amountMax":"x","sort":"category"`, ""),
		saved("d", `"periodPreset":"custom","from":"2026-02-01","to":"2026-02-28","sort":"account","billAccount":"card"`, ""),
		saved("e", `"periodPreset":"this-year"`, ""), saved("f", `"periodPreset":"all-dates"`, ""),
	}, ",")+"}")
	p := page(t, api, transactions.View{})
	views := map[string]transactions.View{}
	for _, v := range p.Views {
		views[v.ID] = v.View
	}
	a := views["a"]
	same(t, "a", []any{a.Search, a.Time.Kind, a.Flow, a.By, a.State}, []any{"whole", transactions.ThisMonth, transactions.Out, transactions.ByAmount, transactions.Uncleared})
	same(t, "b", []any{views["b"].CategoryIDs, views["b"].Time.From, views["b"].State}, []any{[]string{transactions.None}, on(2, 1), transactions.Cleared})
	same(t, "c", []any{*views["c"].Min, views["c"].Max == nil, views["c"].Time.From, views["c"].By}, []any{usd(5_00), true, on(1, 1), transactions.ByCategory})
	same(t, "d", []any{views["d"].Time.To, views["d"].AccountIDs, views["d"].By}, []any{on(2, 28), []string{"card"}, transactions.ByAccount})
	same(t, "e and f", []any{views["e"].Time.From, views["f"].Time.From.IsZero()}, []any{on(1, 1), true})
	limit := p.Concerns[0]
	same(t, "limit", []any{limit.Kind, limit.View.ID, limit.Spent.Amount}, []any{transactions.ConcernLimit, "a", usd(121_00)})
	done(t)(api.RemoveLimit(t.Context(), "a"))
	same(t, "no limit", page(t, api, transactions.View{}).Concerns[0].Kind, transactions.ConcernWaiting)
}

func quote(text string) string { return `"` + strings.ReplaceAll(text, `"`, `\"`) + `"` }

// A sum of chosen rows is what the page says about a list of only these.
func TestSum(t *testing.T) {
	_, api := household(t)
	every := transactions.View{Time: transactions.Time{Kind: transactions.AllDays}}
	page, err := api.Page(t.Context(), every)
	if err != nil {
		t.Fatal(err)
	}
	all, err := api.Sum(t.Context(), every, page.IDs)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "everything", []any{all.Count, all.Spent, all.In, all.Moved, all.Back}, []any{page.Answer.Count, page.Answer.Spent, page.Answer.In, page.Answer.Moved, page.Answer.Back})
	pay, err := api.Sum(t.Context(), every, []string{"pay", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the salary", []any{pay.Count, pay.Case, pay.In.Amount, pay.Spent.Amount.IsZero()}, []any{1, transactions.OnlyIn, usd(3000_00), true})
	moved, err := api.Sum(t.Context(), every, []string{"out"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "a transfer", []any{moved.Case, moved.Spent.Amount.IsZero(), moved.In.Amount.IsZero(), moved.Moved.Amount.IsPositive()}, []any{transactions.OnlyMoved, true, true, true})
	none, err := api.Sum(t.Context(), every, nil)
	if err != nil || none.Case != transactions.NothingListed || none.Count != 0 {
		t.Errorf("nothing chosen comes to %+v, %v", none, err)
	}
}

func TestExport(t *testing.T) {
	_, api := household(t)
	file, err := api.Export(t.Context(), transactions.View{CategoryIDs: []string{"food", "fun"}, By: transactions.ByCategory}, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := string(file.Data)
	same(t, "name", []any{file.Name, file.MIME}, []any{"transactions-2026-03-18.csv", "text/csv"})
	same(t, "a split once", strings.Count(text, "Costco") > 0 && strings.Count(text, "\nsplit") <= 1, true)
	for _, want := range []string{"Whole Foods", "Eating / Groceries", "EUR"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %s", want, text)
		}
	}
	if file, err = api.Export(t.Context(), transactions.View{}, []string{"pay", "gone"}); err != nil || !strings.Contains(string(file.Data), "Employer") || strings.Contains(string(file.Data), "Costco") {
		t.Errorf("%s %v", file.Data, err)
	}
}

func TestExportReviewScope(t *testing.T) {
	_, api := household(t)
	ctx := t.Context()
	allReview := transactions.View{Review: transactions.AllWaiting, Time: transactions.Time{Kind: transactions.AllDays}}
	transfersReview := transactions.View{Review: transactions.TransfersOnly, Time: transactions.Time{Kind: transactions.AllDays}}

	// 1. Export(AllWaiting, nil) exports ONLY currently waiting Review transactions.
	file, err := api.Export(ctx, allReview, nil)
	if err != nil {
		t.Fatal(err)
	}
	gotIDs := csvTxnIDs(string(file.Data))
	if slices.Contains(gotIDs, "pay") || slices.Contains(gotIDs, "whole-2") {
		t.Errorf("AllWaiting export included settled rows: %v", gotIDs)
	}
	if !slices.Contains(gotIDs, "mystery") || !slices.Contains(gotIDs, "card-out") {
		t.Errorf("AllWaiting export missing expected waiting rows: %v", gotIDs)
	}

	// 2. Export(AllWaiting, [waitingID, settledID]) exports ONLY waitingID.
	file, err = api.Export(ctx, allReview, []string{"mystery", "pay"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "intersect waiting and settled", csvTxnIDs(string(file.Data)), []string{"mystery"})

	// 3. Export(TransfersOnly, [unfiledNonTransferID]) exports header only (0 data rows).
	file, err = api.Export(ctx, transfersReview, []string{"mystery"})
	if err != nil {
		t.Fatal(err)
	}
	if got := csvTxnIDs(string(file.Data)); len(got) != 0 {
		t.Errorf("TransfersOnly export for non-transfer id returned rows %v, want empty", got)
	}
	if strings.TrimSpace(string(file.Data)) == "" {
		t.Errorf("expected CSV header row, got empty output")
	}
}

func csvTxnIDs(csvText string) []string {
	lines := strings.Split(strings.TrimSpace(csvText), "\n")
	if len(lines) <= 1 {
		return nil
	}
	ids := make([]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		id, _, _ := strings.Cut(line, ",")
		ids = append(ids, strings.TrimSpace(id))
	}
	return ids
}

func TestExportFullCategoryPath(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "living", Name: "Living", Kind: domain.KindExpense},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense, ParentID: "living"},
		domain.Category{ID: "coffee", Name: "Coffee", Kind: domain.KindExpense, ParentID: "dining"},
		domain.Category{ID: "cyc-a", Name: "CycleA", Kind: domain.KindExpense, ParentID: "cyc-b"},
		domain.Category{ID: "cyc-b", Name: "CycleB", Kind: domain.KindExpense, ParentID: "cyc-a"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("espresso", "Roaster", "coffee", day(18), 5_00),
		spent("cyclic", "Loop", "cyc-a", day(18), 1_00),
	)
	file, err := api.Export(t.Context(), transactions.View{}, []string{"espresso", "cyclic"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(file.Data)
	if !strings.Contains(text, "Living / Dining / Coffee") {
		t.Errorf("expected full 3-level category path in CSV, got:\n%s", text)
	}
	if !strings.Contains(text, "CycleB / CycleA") {
		t.Errorf("expected cycle-safe category path in CSV, got:\n%s", text)
	}
}

func TestTemplates(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "appkv", "cashflux:txntemplates", `{"items":[{"id":"old","name":"Coffee","note":"Corner Cafe","categoryId":"gone","amountMinor":450,"direction":"expense"}]}`)
	done(t)(api.SaveTemplate(t.Context(), "t", "pay"))
	refused(t, transactions.ProblemTemplateTransfer)(api.SaveTemplate(t.Context(), "u", "out"))
	list, err := api.Templates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	same(t, "list", list, []transactions.Template{{ID: "old", Name: "Coffee", Amount: size(4_50)}, {ID: "t", Name: "Employer", Amount: size(3000_00), ComesIn: true, Category: "Salary"}})
	form, err := api.Form(t.Context(), "", transactions.Seed{TemplateID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "filled in", []any{form.Payee, *form.Amount, form.ComesIn, form.CategoryID, form.AccountID, form.Day, form.HasTemplates}, []any{"Employer", usd(3000_00), true, "pay", "checking", day(18), true})
	if form, err = api.Form(t.Context(), "", transactions.Seed{TemplateID: "old"}); err != nil || form.Payee != "Corner Cafe" || form.Note != "" || form.CategoryID != "" {
		t.Errorf("an old template: %+v %v", form.Draft, err)
	}
	done(t)(api.RemoveTemplate(t.Context(), "t"))
	if _, err := api.RemoveTemplate(t.Context(), "t"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
	if _, err := api.SaveTemplate(t.Context(), "u", "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a template of nothing: %v", err)
	}
}

func TestDetails(t *testing.T) {
	f, api := household(t)
	checking := record(t, f, kernel.Accounts, "checking")
	checking.Reconciliations = []domain.Reconciliation{{At: day(1), StatementDate: on(2, 28), StatementBalance: usd(960_00)}}
	kerneltest.Seed(t, f, kernel.Accounts, checking)
	whole := record(t, f, kernel.Transactions, "whole-1")
	whole.SourceDocID, whole.GoalID, whole.HoldingID = "doc", "goal", "holding"
	kerneltest.Seed(t, f, kernel.Transactions, whole)
	kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: "doc", Filename: "february.csv"})
	kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "holding", Name: "Index fund"})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "goal", Name: "Bike", TargetAmount: usd(500_00)})
	d, err := api.Transaction(t.Context(), "whole-1")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "origin", []any{d.BankText, d.ImportID, d.ImportName, d.MatchedOn, d.CanCategorize, d.CanSplit, d.CanTransfer}, []any{"WHOLEFDS 123", "doc", "february.csv", on(2, 28), true, true, true})
	same(t, "usual", *d.Usual, transactions.Usual{Low: usd(40_00), High: usd(41_00), Count: 4, Total: usd(161_00), Listed: 4})
	var kinds []transactions.LinkKind
	for _, b := range d.Belongs {
		kinds = append(kinds, b.Kind)
	}
	same(t, "belongs", kinds, []transactions.LinkKind{transactions.LinkGoal, transactions.LinkHolding})
	if d, err = api.Transaction(t.Context(), "out"); err != nil || d.OtherSide.ID != "in" || d.CanCategorize || d.CanTransfer {
		t.Errorf("a transfer: %+v %v", d, err)
	}
	if d, err = api.Transaction(t.Context(), "split"); err != nil || len(d.Lines) != 2 || d.Lines[1].Member != "Ben" {
		t.Errorf("a split: %+v %v", d.Lines, err)
	}
	if _, err = api.Transaction(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("one that is gone: %v", err)
	}
}

func TestSingleAccountCannotTransfer(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "kroger", AccountID: "checking", Date: day(10), Payee: "Kroger", Amount: usd(-45_20), CategoryID: "food"},
	)
	api := transactions.New(f.Kernel)
	d, err := api.Transaction(t.Context(), "kroger")
	if err != nil {
		t.Fatal(err)
	}
	if d.CanTransfer {
		t.Errorf("CanTransfer = true with only one account, want false")
	}
}

// Every command needs somebody who may edit, saves all or nothing, and can be undone.
func TestEveryCommand(t *testing.T) {
	type command struct {
		name string
		run  func(transactions.API, func(...string) []transactions.Ref) (kernel.Receipt, error)
	}
	fun, yes := "fun", true
	commands := []command{
		{"add", func(a transactions.API, _ func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Add(t.Context(), transactions.Draft{ID: "new", Amount: size(1), Payee: "x", CategoryID: "fun", AccountID: "checking", Day: day(1)})
		}},
		{"line", func(a transactions.API, _ func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.AddLine(t.Context(), "new", "3 whole foods", false)
		}},
		{"edit", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Edit(t.Context(), transactions.Edit{Draft: transactions.Draft{ID: "mystery", Amount: size(1), Payee: "x", CategoryID: "fun", AccountID: "checking", Day: day(1)}, Stamp: at("mystery")[0].Stamp})
		}},
		{"remove", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Remove(t.Context(), at("shoes", "out"))
		}},
		{"categorize", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Categorize(t.Context(), transactions.Categorized{Transactions: at("mystery", "split"), CategoryID: "fun", RuleID: "r"})
		}},
		{"accept", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Accept(t.Context(), at("card-out"))
		}},
		{"unfile", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Unfile(t.Context(), at("bank"))
		}},
		{"snooze", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Snooze(t.Context(), at("mystery"))
		}},
		{"split", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Split(t.Context(), transactions.Split{Ref: at("split")[0]})
		}},
		{"make a transfer", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.MakeTransfer(t.Context(), transactions.Pairing{Transaction: at("mystery")[0], NewID: "new", AccountID: "savings"})
		}},
		{"make transfers", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.MakeTransfers(t.Context(), []transactions.Pairing{{Transaction: at("mystery")[0], NewID: "new", AccountID: "savings"}})
		}},
		{"end a transfer", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.EndTransfer(t.Context(), at("in")[0])
		}},
		{"link", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Link(t.Context(), transactions.Link{Transaction: at("mystery")[0], Kind: transactions.LinkDebt, RecordID: "card"})
		}},
		{"unlink", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Unlink(t.Context(), transactions.Link{Transaction: at("shoes")[0], Kind: transactions.LinkRefund, RecordID: "shoes-back"})
		}},
		{"group", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Group(t.Context(), "g", at("shoes", "mystery"))
		}},
		{"change", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.Change(t.Context(), transactions.Change{Transactions: at("mystery", "out"), CategoryID: &fun, Cleared: &yes})
		}},
		{"leave out", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.SetLeftOut(t.Context(), at("in")[0], true)
		}},
		{"money back", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.SetMoneyBack(t.Context(), at("pay")[0], true)
		}},
		{"balance adjustment", func(a transactions.API, at func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.SetAdjustment(t.Context(), at("mystery")[0], true)
		}},
		{"template", func(a transactions.API, _ func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.SaveTemplate(t.Context(), "t", "mystery")
		}},
		{"view", func(a transactions.API, _ func(...string) []transactions.Ref) (kernel.Receipt, error) {
			return a.SaveView(t.Context(), "v", "View", transactions.View{})
		}},
	}
	for _, c := range commands {
		t.Run(c.name, func(t *testing.T) {
			f, api := household(t)
			at := func(ids ...string) []transactions.Ref { return refs(t, api, ids...) }
			bank := spent("bank", "Kiosk", "fun", day(3), 5_00)
			bank.Source, bank.Reviewed = domain.TxnSourceImported, false
			kerneltest.Seed(t, f, kernel.Transactions, bank)
			before := f.Store.Dump()
			f.Identity.Become(domain.RoleViewer)
			if _, err := c.run(api, at); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("a viewer: %v", err)
			}
			f.Identity.Become(domain.RoleOwner)
			broken := errors.New("the disk is full")
			f.Store.FailCommits(broken)
			if _, err := c.run(api, at); !errors.Is(err, broken) {
				t.Errorf("a failed save: %v", err)
			}
			same(t, "nothing saved", f.Store.Dump(), before)
			f.Store.FailCommits(nil)
			receipt := done(t)(c.run(api, at))
			if len(receipt.Changes) == 0 {
				t.Error("changed nothing")
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			same(t, "undone", f.Store.Dump(), before)
		})
	}
}

func TestDamagedListsCloseNoPage(t *testing.T) {
	for key, table := range map[string]string{"cashflux:review-resolutions": "settingskv", "cashflux:saved-txn-views": "settingskv", "cashflux:txntemplates": "appkv", "regularSpendOverrides.v1": "appkv"} {
		f, api := household(t)
		f.Store.Write(t, table, key, "{")
		_, removed := api.Remove(t.Context(), refs(t, api, "mystery"))
		_, shown := api.Page(t.Context(), transactions.View{})
		_, form := api.Form(t.Context(), "", transactions.Seed{})
		if shown != nil || form != nil {
			t.Errorf("%s: the page got %v and the form %v", key, shown, form)
		}
		if removed != nil { // a list that nobody can read names no payment, and must not keep one there
			t.Errorf("%s: removing got %v", key, removed)
		}
		if got := f.Store.Dump()[table][key]; !strings.Contains(got, "{") {
			t.Errorf("%s became %q", key, got)
		}
	}
}

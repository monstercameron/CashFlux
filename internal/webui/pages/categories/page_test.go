// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake answers like the examples, with something different about the page or a category, and
// remembers what it was told to change.
type fake struct {
	categories.API
	page   func(*categories.Page)
	record func(*categories.Details)

	mu          sync.Mutex
	drafts      []categories.Draft
	merges      []categories.Merge
	removed     []string
	refuse      error
	editErr     func(categories.Draft) error
	formHook    func(*categories.Form)
	pageHook    func(categories.View)
	effects     *categories.Effects     // what TryMerge says, instead of the examples
	editEffects *categories.EditEffects // what TryEdit says, instead of the examples
	// taken is a category somebody else adds with the name of the first new one.
	taken *categories.Choice
}

func examples() *fake { return &fake{API: page.Example()} }

func (f *fake) Page(ctx context.Context, view categories.View) (categories.Page, error) {
	if f.pageHook != nil {
		f.pageHook(view)
	}
	out, err := f.API.Page(ctx, view)
	if f.page != nil {
		f.page(&out)
	}
	return out, err
}

func (f *fake) Category(ctx context.Context, id string) (categories.Details, error) {
	out, err := f.API.Category(ctx, id)
	if f.record != nil {
		f.record(&out)
	}
	return out, err
}

func (f *fake) save(ctx context.Context, d categories.Draft, do func(context.Context, categories.Draft) (kernel.Receipt, error)) (kernel.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return kernel.Receipt{}, f.refuse
	}
	f.drafts = append(f.drafts, d)
	return do(ctx, d)
}

func (f *fake) Add(ctx context.Context, d categories.Draft) (kernel.Receipt, error) {
	return f.save(ctx, d, f.API.Add)
}

func (f *fake) Form(ctx context.Context, id, partOfID string) (categories.Form, error) {
	out, err := f.API.Form(ctx, id, partOfID)
	if f.formHook != nil {
		f.formHook(&out)
	}
	return out, err
}

func (f *fake) Edit(ctx context.Context, d categories.Draft) (kernel.Receipt, error) {
	if f.editErr != nil {
		if err := f.editErr(d); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return f.save(ctx, d, f.API.Edit)
}

func (f *fake) Merge(ctx context.Context, m categories.Merge) (categories.Merged, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.merges = append(f.merges, m)
	if f.taken != nil && m.Into.NewName != "" {
		return categories.Merged{}, &categories.NameInUseError{By: *f.taken}
	}
	return f.API.Merge(ctx, m)
}

func (f *fake) TryMerge(ctx context.Context, m categories.Merge) (categories.Effects, error) {
	if f.effects != nil {
		return *f.effects, nil
	}
	return f.API.TryMerge(ctx, m)
}

func (f *fake) TryEdit(ctx context.Context, d categories.Draft) (categories.EditEffects, error) {
	if f.editEffects != nil {
		return *f.editEffects, nil
	}
	return f.API.TryEdit(ctx, d)
}

func (f *fake) Remove(ctx context.Context, id string, stamp kernel.Stamp) (categories.Removed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, id)
	return f.API.Remove(ctx, id, stamp)
}

func (f *fake) RemoveUnused(ctx context.Context, ids []string) (kernel.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, ids...)
	return f.API.RemoveUnused(ctx, ids)
}

// told reads what the fake remembers.
func told[T any](f *fake, list *[]T) []T {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(*list)
}

func viewer(p *categories.Page) { p.CanEdit = false }

func open(t *testing.T, area categories.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/categories", address, page.Page(area), page.Copy)
}

func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(s.Text(), text) })
	}
}

func TestAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		standing categories.Standing
		missing  []string
		says     []string
		not      string
	}{
		"some":    {categories.Standing{Case: categories.SomeWithout, Without: 18}, nil, []string{"18 transactions have no category yet.", "This is about the last 12 months.", "Sort them", "See spending by category"}, "Add rate"},
		"one":     {categories.Standing{Case: categories.SomeWithout, Without: 1}, nil, []string{"1 transaction has no category yet."}, "Add rate"},
		"all":     {categories.Standing{Case: categories.AllFiled}, []string{"CHF", "SEK"}, []string{"Every transaction of the last 12 months has a category.", "Amounts in CHF and SEK are left out, because they have no exchange rate.", "Add rate"}, "Sort them"},
		"waiting": {categories.Standing{Case: categories.Waiting, Categories: 24}, nil, []string{"Your 24 categories are ready for the first transactions."}, "See spending by category"},
	} {
		t.Run(name, func(t *testing.T) {
			f := examples()
			f.page = func(p *categories.Page) { p.Standing, p.Missing = c.standing, c.missing }
			s := open(t, f, "/categories")
			s.WaitFor("the answer", has(s, c.says...))
			if strings.Contains(s.Text(), c.not) {
				t.Errorf("the page says %q", c.not)
			}
		})
	}
}

func TestEmpty(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) {
		*p = categories.Page{CanEdit: true, Standing: categories.Standing{Case: categories.NoCategories}}
	}
	s := open(t, f, "/categories")
	s.WaitFor("the invitation", has(s, "Name what your money is for"))
	s.Press("button", "Add category")
	s.Field("Name")
	// Whoever passed over the set in the setup finds it here again.
	s.Find("button", "Start with a ready set")
}

func TestEmptyPageAsViewerHidesActionButtons(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) {
		*p = categories.Page{CanEdit: false, Standing: categories.Standing{Case: categories.NoCategories}}
	}
	s := open(t, f, "/categories")
	s.WaitFor("viewer empty state", has(s, "There are no categories yet."))
	for _, b := range s.QueryAll("button") {
		if b.Text() == "Add category" || b.Text() == "Start with a ready set" {
			t.Errorf("viewer sees action button %q on empty page", b.Text())
		}
	}
}

func TestLists(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.WaitFor("both lists", has(s, "Spending", "$39,644.05", "Income", "$1,286,192.89",
		"Eating out, Groceries", "$120 in Food itself", "Last used", "Nothing in it", "$40 came back", "No exchange rate for CHF", "Without CHF", "“Gas” is in it more than once",
		"Without a category", "Received in spending categories"))
	href, _ := s.Find("link", "Without a category").Attr("href")
	if href != "/transactions?category=none&from=2026-01-01&side=spending&to=2026-12-22" {
		t.Errorf("what has no category is at %q", href)
	}
	if strings.Contains(href, "flow=out") || strings.Contains(href, "flow=in") {
		t.Errorf("Without a category href still uses flow filter: %q", href)
	}
}

func TestWithoutCategoryLinksKeepSideFlow(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) {
		p.Spending.Without = &categories.Rest{Count: 1, Total: kernel.Total{Amount: money.New(4000, "USD")}}
		p.Income.Without = &categories.Rest{Count: 1, Total: kernel.Total{Amount: money.New(90000, "USD")}}
	}
	s := open(t, f, "/categories")
	s.WaitFor("both uncategorized rows", has(s, "$40.00", "$900.00"))
	var hrefs []string
	for _, link := range s.QueryAll("a") {
		if strings.TrimSpace(link.Text()) == "Without a category" {
			href, _ := link.Attr("href")
			hrefs = append(hrefs, href)
		}
	}
	want := []string{
		"/transactions?category=none&from=2026-01-01&side=spending&to=2026-12-22",
		"/transactions?category=none&from=2026-01-01&side=income&to=2026-12-22",
	}
	if !slices.Equal(hrefs, want) {
		t.Errorf("Without a category hrefs = %q, want %q", hrefs, want)
	}
	for _, href := range hrefs {
		if strings.Contains(href, "flow=out") || strings.Contains(href, "flow=in") {
			t.Errorf("Without a category href still uses flow filter: %q", href)
		}
	}
}

func TestElsewhereRowLinksToTransactions(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.WaitFor("both lists", has(s, "Received in spending categories"))
	href, _ := s.Find("link", "Received in spending categories").Attr("href")
	if want := "/transactions?elsewhere=income&from=2026-01-01&to=2026-12-22"; href != want {
		t.Errorf("received in spending categories is at %q, want %q", href, want)
	}
}

func TestMissingRateNotRepeatedInSpendingHeading(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.WaitFor("both lists", has(s, "Spending", "Without CHF"))
	if strings.Contains(s.Text(), "Without CHF, which has no exchange rate") {
		t.Errorf("Spending heading repeats the missing-rate explanation: %q", s.Text())
	}
}

// The bar has a part for each subcategory, and the row says the share in words.
func TestShares(t *testing.T) {
	f := examples()
	f.page = func(p *categories.Page) {
		for i := range p.Spending.Categories {
			switch c := &p.Spending.Categories[i]; c.ID {
			case "food":
				c.Percent = 30
				c.Parts = []categories.Part{{ID: "groceries", Name: "Groceries", Color: "#22c55e", Percent: 21}, {ID: "eating", Name: "Eating out", Percent: 9}, {ID: "food", Name: "Food"}}
			case "school":
				c.Percent = 5
			}
		}
	}
	s := open(t, f, "/categories")
	s.WaitFor("the shares", has(s, "30% of spending", "5% of spending"))
	var bars []string
	for _, bar := range s.QueryAll("[role=img]") {
		label, _ := bar.Attr("aria-label")
		bars = append(bars, label)
	}
	if want := []string{"Groceries, 21%, Eating out, 9%", "School trips, music lessons and everything the children need for them, 5%"}; !slices.Equal(bars, want) {
		t.Errorf("the bars say %q", bars)
	}
}

func TestSearch(t *testing.T) {
	s := open(t, page.Example(), "/categories?q=electric")
	s.WaitFor("that nothing matches", has(s, "No category is called “electric”"))
	s.Press("button", "Clear search")
	s.WaitFor("the list", has(s, "Salary"))
	s = open(t, page.Example(), "/categories?q=repairs")
	s.WaitFor("what matches, below what it is in", has(s, "Getting around", "Repairs"))
	if strings.Contains(s.Text(), "Salary") {
		t.Error("the search left out nothing")
	}
}

func TestSearchDoesNotUnfoldStaleUnfilteredRows(t *testing.T) {
	release := make(chan struct{})
	f := examples()
	f.pageHook = func(v categories.View) {
		if v.Search == "zzz" {
			<-release
		}
	}
	s := open(t, f, "/categories")
	s.WaitFor("folded list", has(s, "Getting around", "Gas, Gas, Repairs"))
	s.Router().Navigate("/categories?q=zzz")
	s.Flush()
	// While the filtered page is still loading, stale unfiltered parent rows must stay folded.
	if strings.Contains(s.Text(), "$1,480.00") {
		t.Error("parent unfolded stale unfiltered rows while search was loading")
	}
	close(release)
	s.WaitFor("no match", has(s, "No category is called “zzz”"))
}

// What is in a category opens below it, and the address remembers it.
func TestFold(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.Press("button", "Show what is in Getting around")
	s.WaitFor("what is in it", has(s, "$1,480.00", "Another one has the same name"))
	s.Press("button", "Show what is in Getting around")
	s.WaitFor("it to fold", func() bool { return !has(s, "$1,480.00")() })
	s = open(t, page.Example(), "/categories?in=around&in=food")
	s.WaitFor("both", has(s, "$1,480.00", "$5,710.00"))
}

func TestOrder(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	before := func(first, second string) func() bool {
		return func() bool {
			_, after, found := strings.Cut(s.Text(), first)
			return found && strings.Contains(after, second)
		}
	}
	s.WaitFor("the largest first", before("$26,438.00", "$8,140.00"))
	s.User.Click(s.QueryAll("#order button")[0])
	s.Press("menuitemradio", "By name")
	s.WaitFor("the order of the names", before("$8,140.00", "$26,438.00"))
	s = open(t, page.Example(), "/categories?by=whatever")
	s.WaitFor("the usual order for one nobody knows", before("$26,438.00", "$8,140.00"))
}

// On a phone the search has the whole line, and the menu of the page has the order.
func TestOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(page.Example())
	s := webuitest.New(t).Open(t, "/categories", "/categories", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.Find("searchbox", "Search categories")
	if len(s.QueryAll("#order")) > 0 {
		t.Error("the order stands beside the search")
	}
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitemradio", "By name")
	s.WaitFor("the order of the names", func() bool {
		_, after, found := strings.Cut(s.Text(), "$8,140.00")
		return found && strings.Contains(after, "$26,438.00")
	})
}

// The key n opens the form for a new category, but not while something is typed or for a viewer.
func TestKeyForANewCategory(t *testing.T) {
	press := func(s *webuitest.Screen) { s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"}) }
	s := open(t, examples(), "/categories")
	s.WaitFor("the lists", has(s, "Income"))
	press(s)
	s.WaitFor("the form", func() bool { return len(s.QueryAll("form")) > 0 })
	f := examples()
	f.page = viewer
	s = open(t, f, "/categories")
	s.WaitFor("the lists", has(s, "Income"))
	press(s)
	if len(s.QueryAll("form")) > 0 {
		t.Error("a viewer gets the form")
	}
}

func TestViewer(t *testing.T) {
	f := examples()
	f.page, f.record = viewer, func(d *categories.Details) { d.CanEdit = false }
	s := open(t, f, "/categories?open=food")
	s.WaitFor("the category", has(s, "In it", "Look at one"))
	for _, text := range []string{"Add category", "Merge them"} {
		if strings.Contains(s.Text(), text) {
			t.Errorf("a viewer is offered %q", text)
		}
	}
	for _, button := range s.QueryAll("button") {
		if button.Text() == "Edit" || strings.HasPrefix(button.Text(), "More") {
			t.Errorf("a viewer has the button %q", button.Text())
		}
	}
	for _, link := range s.QueryAll("[role=dialog] a") {
		if link.Text() == "Edit" {
			t.Error("a viewer can edit")
		}
	}
	s = open(t, f, "/categories?edit=food")
	s.WaitFor("view-only explanation", has(s, "You can look at this page, but not change it."))
	if strings.Contains(s.Text(), "This could not be loaded") {
		t.Error("a viewer sees 'This could not be loaded'")
	}
	if len(s.QueryAll("form")) > 0 {
		t.Error("a viewer gets the form")
	}
}

func TestCategory(t *testing.T) {
	s := open(t, page.Example(), "/categories?open=food")
	s.WaitFor("the category", has(s, "In it", "Used by", "3 rules", "Tax-deductible"))
	href, _ := s.Find("link", "3 rules").Attr("href")
	if href != "/rules?category=food" {
		t.Errorf("the rules are at %q", href)
	}
	s = open(t, page.Example(), "/categories?open=office")
	s.WaitFor("its tax line", has(s, "Taxes", "18: Office expense", "This year so far", "$450.00"))
	s = open(t, page.Example(), "/categories?open=gone")
	s.WaitFor("that it is gone", func() bool { return len(s.QueryAll("[role=dialog]")) > 0 && !strings.Contains(s.Text(), "Edit") })
}

func TestDrawerInItDoesNotDuplicateGrandchildNames(t *testing.T) {
	f := examples()
	f.record = func(d *categories.Details) {
		if d.ID != "food" {
			return
		}
		d.In = []categories.Category{{
			ID: "eating", Name: "Eating out", Kind: categories.Spending, InNames: []string{"Coffee"},
			In: []categories.Category{{ID: "coffee", Name: "Coffee", Kind: categories.Spending}},
		}}
	}
	s := open(t, f, "/categories?open=food")
	s.WaitFor("grandchild row", has(s, "In it", "Eating out", "Coffee"))
	dialog := s.QueryAll("[role=dialog]")[0].Text()
	if got := strings.Count(dialog, "Coffee"); got != 1 {
		t.Errorf("Coffee appears %d times in drawer (want 1): %q", got, dialog)
	}
}

// The drawer of a category begins with what it stands for, as the kernel reads its total.
func TestWhatWentToACategory(t *testing.T) {
	for name, c := range map[string]struct {
		id, says string
		record   func(*categories.Details)
	}{
		"with others in it": {"food", "$8,140 went to Food in the last 12 months. $120 is in Food itself.", nil},
		"income":            {"house", "$1,234,567.89 came from Sale of the house in the last 12 months.", nil},
		"more came back":    {"returns", "$40 more came back to Returns and deposits than was spent in the last 12 months.", nil},
		"more given back": {"salary", "$48,000 more was given back from Salary than came in during the last 12 months.", func(d *categories.Details) {
			d.Activity = categories.CameBack
		}},
		"long ago": {"gifts", "Nothing was filed in Gifts in the last 12 months. The last time was in March 2024.", nil},
		"never":    {"pets", "Nothing is filed in Pets yet.", nil},
		"other came in": {"food", "$8,140 went to Food in the last 12 months. $120 is in Food itself. $65 came in.", func(d *categories.Details) {
			other := kernel.Total{Amount: money.New(6500, "USD")}
			d.Other = &other
		}},
		"other went out": {"salary", "$48,000 came from Salary in the last 12 months. $15 went out.", func(d *categories.Details) {
			other := kernel.Total{Amount: money.New(1500, "USD")}
			d.Other = &other
		}},
		"without an exchange rate": {"swiss", "Amounts in CHF are left out, because they have no exchange rate.", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := examples()
			f.record = c.record
			s := open(t, f, "/categories?open="+c.id)
			answer := func() string {
				if said := s.QueryAll("[role=dialog] [data-answer]"); len(said) > 0 {
					return said[0].Text()
				}
				return ""
			}
			s.WaitFor("the answer", func() bool { return answer() != "" })
			if got := answer(); got != c.says {
				t.Errorf("it says %q", got)
			}
		})
	}
}

// What other pages can do with a category is in the menu of its drawer, a budget only when none counts it.
func TestMenuOfACategory(t *testing.T) {
	offers := func(budgeted bool) string {
		f := examples()
		f.record = func(d *categories.Details) { d.Budgeted = budgeted }
		s := open(t, f, "/categories?open=pets")
		s.WaitFor("the category", has(s, "Nothing is filed in Pets yet."))
		s.User.Click(s.QueryAll("[role=dialog] button[aria-haspopup=menu]")[0])
		var out []string
		for _, entry := range s.QueryAll("[role=menuitem]") {
			out = append(out, entry.Text())
		}
		return strings.Join(out, ", ")
	}
	if got := offers(false); got != "Add a rule, Give it a budget, Merge into another, Add a category in it, Delete" {
		t.Errorf("without a budget it offers %q", got)
	}
	if got := offers(true); got != "Add a rule, Merge into another, Add a category in it, Delete" {
		t.Errorf("with a budget it offers %q", got)
	}
}

func TestAdd(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?open=new&category=salary")
	s.Fill("Name", "Overtime")
	press(s, "Add category")
	s.WaitFor("the new category", func() bool { return len(told(f, &f.drafts)) == 1 })
	if d := told(f, &f.drafts)[0]; d.ID == "" || d.Name != "Overtime" || d.Kind != categories.Income || d.PartOfID != "salary" {
		t.Errorf("saved %+v", d)
	}
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll("form")) == 0 })
}

func TestEdit(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.WaitFor("list", has(s, "Food"))
	s.Router().Navigate("/categories?open=gas")
	s.WaitFor("the category", has(s, "Gas"))
	press(s, "Edit")
	s.WaitFor("its name", has(s, "Edit Gas"))
	s.Fill("Name", "Fuel")
	press(s, "Save changes")
	s.WaitFor("the change", func() bool { return len(told(f, &f.drafts)) == 1 })
	if d := told(f, &f.drafts)[0]; d.ID != "gas" || d.Name != "Fuel" || d.PartOfID != "around" {
		t.Errorf("saved %+v", d)
	}
	s.WaitFor("the category", func() bool { return len(s.QueryAll("form")) == 0 && len(s.QueryAll("[role=dialog]")) > 0 })
}

func TestRefusedStaysOpen(t *testing.T) {
	f := examples()
	f.refuse = kernel.ErrBusy
	s := open(t, f, "/categories?edit=gas")
	s.WaitFor("the form", has(s, "Edit Gas"))
	s.Fill("Name", "Fuel")
	press(s, "Save changes")
	s.WaitFor("the reason", func() bool { return len(s.QueryAll("[role=alert]")) > 0 })
	if len(s.QueryAll("form")) == 0 {
		t.Error("the form closed")
	}
}

func TestEditConflictOffersUseMineAndUseTheirs(t *testing.T) {
	f := examples()
	var changed atomic.Bool
	f.editErr = func(d categories.Draft) error {
		if d.Stamp == "old" {
			return kernel.ErrConflict
		}
		return nil
	}
	f.formHook = func(form *categories.Form) {
		if changed.Load() {
			form.Draft.Name = "Food Market"
			form.Draft.Stamp = "new"
			return
		}
		form.Draft.Stamp = "old"
	}
	s := open(t, f, "/categories?edit=groceries")
	s.WaitFor("the form", has(s, "Edit Groceries"))
	s.Fill("Name", "Supermarket")
	// Simulate another window updating the record before we save.
	changed.Store(true)
	if _, err := f.API.Edit(t.Context(), categories.Draft{ID: "groceries", Name: "Food Market", Kind: categories.Spending, PartOfID: "food"}); err != nil {
		t.Fatal(err)
	}
	press(s, "Save changes")
	s.WaitFor("conflict buttons and updated list", has(s, "Use mine", "Use theirs", "Food Market", "Eating out, Food Market"))
}

func TestKindClearsPartOf(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?edit=gas")
	s.WaitFor("the form", has(s, "Edit Gas"))
	s.Press("radio", "Income")
	press(s, "Save changes")
	s.WaitFor("the change", func() bool { return len(told(f, &f.drafts)) == 1 })
	if d := told(f, &f.drafts)[0]; d.Kind != categories.Income || d.PartOfID != "" {
		t.Errorf("saved %+v", d)
	}
}

func TestEditCategorySaysAppearsBeforePictures(t *testing.T) {
	f := examples()
	f.editEffects = &categories.EditEffects{Double: []string{"Groceries", "Fuel"}}
	s := open(t, f, "/categories?edit=gas")
	s.WaitFor("warning sentence", has(s, "These budgets then count the same spending: Groceries, Fuel. Keep only one of them."))
	text := s.Text()
	atSays := strings.Index(text, "These budgets then count the same spending")
	atIcon := strings.Index(text, "Icon")
	if atSays < 0 || atIcon < 0 || atSays > atIcon {
		t.Fatalf("expected Says (%d) before Icon (%d) in form text:\n%s", atSays, atIcon, text)
	}
}

func TestDeleteUnusedRequiresPickWithCustomMessageAndBinIcon(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?open=unused")
	s.WaitFor("unused form", has(s, "Delete unused categories"))
	press(s, "Delete")
	s.WaitFor("custom error", has(s, "Pick at least one category."))
	if strings.Contains(s.Text(), "This field is required.") {
		t.Errorf("still shows generic required message: %s", s.Text())
	}
	if len(s.QueryAll(`[role="dialog"] button[type="submit"] svg`)) == 0 {
		t.Errorf("Delete submit button missing leading bin icon")
	}
}

func TestViewerSeesSeeThemInsteadOfSortThem(t *testing.T) {
	f := examples()
	f.page = viewer
	s := open(t, f, "/categories")
	s.WaitFor("viewer link", has(s, "See them"))
	if strings.Contains(s.Text(), "Sort them") {
		t.Errorf("viewer still sees Sort them: %s", s.Text())
	}
}

func TestMerge(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.Press("button", "Merge them: Gas")
	s.WaitFor("what happens", has(s, "Everything in Gas moves to the category you choose, and Gas is deleted."))
	press(s, "Merge")
	s.WaitFor("the merge", func() bool { return len(told(f, &f.merges)) == 1 })
	if m := told(f, &f.merges)[0]; m.FromID != "gas2" || m.Into != (categories.MergeTarget{ID: "gas"}) || m.NewID == "" {
		t.Errorf("merged %+v", m)
	}
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll("form")) == 0 })
}

// A merge says before it happens what else changes: how much moves, which budgets count the same spending
// afterwards, and the deductible spending of the year.
func TestMergeSaysWhatElseChanges(t *testing.T) {
	drops := &money.Money{Amount: 12345, Currency: "USD"}
	for name, tt := range map[string]struct {
		effects *categories.Effects
		says    []string
		not     string
	}{
		"two budgets": {&categories.Effects{Transactions: 168, Double: []string{"Groceries", "Baby"}},
			[]string{"168 transactions move.", "These budgets then count the same spending: Groceries, Baby. Keep only one of them."}, "tax-deductible"},
		"one transaction, less for the taxes": {&categories.Effects{Transactions: 1, Tax: categories.TaxShift{Drops: drops}},
			[]string{"1 transaction moves.", "Your tax-deductible spending this year goes down by $123.45."}, "These budgets"},
		"more for the taxes": {&categories.Effects{Tax: categories.TaxShift{Adds: drops}},
			[]string{"Your tax-deductible spending this year goes up by $123.45."}, "move."},
		"without a rate": {&categories.Effects{Tax: categories.TaxShift{Missing: []string{"CHF", "SEK"}}},
			[]string{"This also changes your tax-deductible spending this year. By how much is not known without an exchange rate for CHF and SEK."}, "goes up"},
		"all effects": {&categories.Effects{
			From: "Housing", Into: "HOA dues",
			Transactions: 20, Budgets: []string{"Housing"}, Rules: 2,
			Children:   []string{"Property tax", "Mortgage"},
			Others:     []categories.Use{{Kind: categories.UsedByWorkflow, Name: "Categorize coffee runs"}},
			Twins:      []string{"Repairs"},
			TakesPlace: true,
		}, []string{
			"20 transactions move.",
			"The budget Housing counts HOA dues instead.",
			"2 rules file into HOA dues instead.",
			"Property tax and Mortgage move into HOA dues.",
			"This changes too: Workflow (Categorize coffee runs).",
			"Both have a category called Repairs. You can merge those afterwards.",
			"HOA dues takes the place of Housing.",
		}, "only deleted"},
		"nothing uses it": {&categories.Effects{From: "Pets", Into: "Other", Nothing: true},
			[]string{"Nothing uses Pets, so it is only deleted."}, "move."},
		"nothing true still shows earlier warning": {&categories.Effects{
			From: "Insurance", Into: "Car", Nothing: true,
			Earlier: []categories.EarlierBudget{{
				Name: "Car", Month: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				Before: money.New(80_00, "USD"), After: money.New(172_31, "USD"),
			}},
		},
			[]string{"Past months of Car change too. November 2026: $80 → $172.31."}, "only deleted"},
		"the examples": {nil, []string{"7 transactions move."}, "These budgets"},
	} {
		t.Run(name, func(t *testing.T) {
			f := examples()
			f.effects = tt.effects
			s := open(t, f, "/categories")
			s.Press("button", "Merge them: Gas")
			s.WaitFor("what else changes", has(s, tt.says...))
			if strings.Contains(s.Text(), tt.not) {
				t.Errorf("it says %q", tt.not)
			}
		})
	}
}

func TestEditPreviewShowsSubcategoriesChangingKind(t *testing.T) {
	drops := &money.Money{Amount: 25000, Currency: "USD"}
	f := examples()
	f.editEffects = &categories.EditEffects{Along: []string{"Desk", "Lamp"}, Tax: categories.TaxShift{Drops: drops}}
	s := open(t, f, "/categories?edit=food")
	s.WaitFor("the form", has(s, "Edit Food"))
	s.Press("radio", "Income")
	s.WaitFor("what else changes", has(s,
		"Desk and Lamp become income too.",
		"Your tax-deductible spending this year goes down by $250.",
	))
}

func TestMergeOffersTheOneThereIs(t *testing.T) {
	f := examples()
	f.taken = &categories.Choice{ID: "groceries", Name: "Snacks", Kind: categories.Spending}
	s := open(t, f, "/categories?merge=eating")
	s.WaitFor("the form", has(s, "Everything in Eating out moves"))
	s.WaitFor("the choices", func() bool { // the field is drawn anew when they arrive
		if len(s.QueryAll("[role=option]")) == 0 {
			s.User.Press(s.Field("Move everything to"), "ArrowDown")
		}
		return len(s.QueryAll("[role=option]")) > 0
	})
	for _, letter := range "Snacks" {
		s.User.Type(s.Field("Move everything to"), string(letter)) // the field is drawn anew as fewer match
	}
	s.WaitFor("new category hint and button", has(s,
		"Create “Snacks” and merge",
		"This creates a new category and deletes Eating out. To just rename it, use Edit instead.",
	))
	press(s, "Create “Snacks” and merge")
	s.WaitFor("the offer", has(s, "You already have Snacks."))
	if m := told(f, &f.merges)[0]; m.Into != (categories.MergeTarget{NewName: "Snacks"}) {
		t.Errorf("asked for %+v", m.Into)
	}
	press(s, "Merge into Snacks")
	s.WaitFor("the merge", func() bool { return len(told(f, &f.merges)) == 2 })
	if m := told(f, &f.merges)[1]; m.FromID != "eating" || m.Into != (categories.MergeTarget{ID: "groceries"}) {
		t.Errorf("merged %+v", m)
	}
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll("form")) == 0 })
}

func TestUnused(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?open=unused")
	s.WaitFor("what nothing uses", has(s, "No transaction, budget, rule or anything else uses these.", "Pets"))
	s.Press("checkbox", "Pets")
	press(s, "Delete")
	s.WaitFor("the deletion", func() bool { return slices.Equal(told(f, &f.removed), []string{"pets"}) })
}

func TestUsedCategoryShowsMergeToRemoveAndOpensMerge(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.WaitFor("list", has(s, "Food"))
	s.Press("button", "More for Food")
	s.WaitFor("row menu", has(s, "Merge to remove…"))
	for _, entry := range s.QueryAll("[role=menuitem]") {
		if strings.TrimSpace(entry.Text()) == "Delete" {
			t.Errorf("used category row menu still shows Delete")
		}
	}
	s.Press("menuitem", "Merge to remove…")
	s.WaitFor("merge drawer", has(s, "Everything in Food moves to the category you choose"))

	s = open(t, f, "/categories?open=food")
	s.WaitFor("drawer", has(s, "Used by"))
	s.User.Click(s.QueryAll("[role=dialog] button[aria-haspopup=menu]")[0])
	s.WaitFor("drawer menu", has(s, "Merge to remove…"))
	for _, entry := range s.QueryAll("[role=menuitem]") {
		if strings.TrimSpace(entry.Text()) == "Delete" {
			t.Errorf("used category drawer menu still shows Delete")
		}
	}
}

func TestSearchExplainsSectionTotals(t *testing.T) {
	s := open(t, page.Example(), "/categories")
	s.WaitFor("unfiltered note", has(s, "Last 12 months"))
	if strings.Contains(s.Text(), "showing matches") {
		t.Errorf("unfiltered list should not say showing matches")
	}

	s = open(t, page.Example(), "/categories?q=repairs")
	s.WaitFor("filtered spending note", has(s, "All spending · last 12 months (showing matches)"))

	s = open(t, page.Example(), "/categories?q=interest")
	s.WaitFor("filtered income note", has(s, "All income · last 12 months (showing matches)"))
}

func TestMergeButtonLabelAndNewNameHint(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories?open=merge")
	s.WaitFor("empty destination button", has(s, "Everything in the first moves"))
	if got := submitText(s); got != "Merge" {
		t.Errorf("empty merge submit label = %q, want Merge", got)
	}

	s = open(t, f, "/categories?merge=gas2&into=gas")
	s.WaitFor("existing destination button", has(s, "Merge into Gas"))
	if got := submitText(s); got != "Merge into Gas" {
		t.Errorf("existing target submit label = %q, want Merge into Gas", got)
	}
	if strings.Contains(s.Text(), "To just rename it, use Edit instead.") {
		t.Errorf("existing target should not show new-name rename hint")
	}

	s = open(t, f, "/categories?merge=eating")
	s.WaitFor("merge form", has(s, "Everything in Eating out moves"))
	s.WaitFor("the choices", func() bool {
		if len(s.QueryAll("[role=option]")) == 0 {
			s.User.Press(s.Field("Move everything to"), "ArrowDown")
		}
		return len(s.QueryAll("[role=option]")) > 0
	})
	for _, letter := range "Cafes" {
		s.User.Type(s.Field("Move everything to"), string(letter))
	}
	s.WaitFor("new name button and hint", has(s,
		"Create “Cafes” and merge",
		"This creates a new category and deletes Eating out. To just rename it, use Edit instead.",
	))
}

func submitText(s *webuitest.Screen) string {
	for _, button := range s.QueryAll(`[role=dialog] button[type="submit"]`) {
		return strings.TrimSpace(button.Text())
	}
	return ""
}

func TestDelete(t *testing.T) {
	f := examples()
	s := open(t, f, "/categories")
	s.Press("button", "More for Pets")
	s.Press("menuitem", "Delete")
	s.WaitFor("the deletion", func() bool { return slices.Equal(told(f, &f.removed), []string{"pets"}) })

	s = open(t, f, "/categories?open=food")
	s.Press("button", "More for Eating out")
	s.Press("menuitem", "Merge to remove…")
	s.WaitFor("the question where it goes", has(s, "Everything in Eating out moves to the category you choose"))
	if got := told(f, &f.removed); len(got) != 1 {
		t.Errorf("deleted %v", got)
	}
}

// press presses a button of the drawer. The page below may have one with the same name.
func press(s *webuitest.Screen, name string) {
	for _, button := range s.QueryAll("[role=dialog] button") {
		if strings.HasPrefix(strings.TrimSpace(button.Text()), name) {
			s.User.Click(button)
			return
		}
	}
}

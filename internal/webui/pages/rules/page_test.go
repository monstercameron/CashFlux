// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package rules_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/rules"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// day is a day of March 2026. Today is the 18th in every test.
func day(n int) time.Time { return time.Date(2026, time.March, n, 0, 0, 0, 0, time.UTC) }

func spent(id string, on int, payee, category string, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "bank", Date: day(on), Payee: payee, Desc: payee, CategoryID: category, Amount: money.New(-cents, "USD")}
}

func uber() engine.Rule { return engine.Rule{ID: "uber", Match: "Uber", SetCategoryID: "ride"} }

func shell() engine.Rule {
	return engine.Rule{ID: "shell", Match: "Shell", SetCategoryID: "ride", SetTags: []string{"car"}, Order: 1}
}

// empty is a household with an account and categories, and nothing else.
func empty(t *testing.T) (*webuitest.App, rules.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "out", Name: "Eating out", Kind: domain.KindExpense},
		domain.Category{ID: "ride", Name: "Getting around", Kind: domain.KindExpense})
	return app, rules.New(app.Kernel)
}

// household has rules, and four transactions of which the rules for Uber and Shell decide three.
func household(t *testing.T, list ...engine.Rule) (*webuitest.App, rules.API) {
	t.Helper()
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Rules, list...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		spent("ride", 2, "Uber", "ride", 1200), spent("eats", 10, "Uber Eats", "out", 2340),
		spent("fuel", 11, "Shell 47", "", 4000), spent("bean", 18, "Bean", "", 500))
	return app, api
}

func open(t *testing.T, app *webuitest.App, api rules.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/rules", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

// starting counts the elements with an attribute that starts like this. The selectors of testkit
// know no ^= and find nothing with it (GoWebFrameWerks#240).
func starting(s *webuitest.Screen, attribute, prefix string) int {
	n := 0
	for _, el := range s.QueryAll("[" + attribute + "]") {
		if value, _ := el.Attr(attribute); strings.HasPrefix(value, prefix) {
			n++
		}
	}
	return n
}

// button finds a button of the open drawer. The page behind it can have one of the same name.
func button(s *webuitest.Screen, name string) *testkit.TestEl {
	var found *testkit.TestEl
	s.WaitFor("the button "+name, func() bool {
		for _, el := range s.QueryAll(`[role="dialog"] button`) {
			label, _ := el.Attr("aria-label")
			if label == name || strings.TrimSpace(el.Text()) == name {
				found = el
			}
		}
		return found != nil
	})
	return found
}

// search types into a field with a list. The list is drawn anew when it has loaded and with every
// letter, and the field with it, so each letter goes into the field there is then.
func search(s *webuitest.Screen, label, text string) {
	s.WaitFor(text+" in the field", func() bool {
		s.User.Clear(s.Field(label))
		for _, letter := range text {
			s.User.Type(s.Field(label), string(letter))
		}
		return s.Field(label).Value() == text
	})
}

// choose picks an entry from the menu of a row.
func choose(s *webuitest.Screen, row, entry string) {
	s.WaitFor("the menu of "+row, func() bool { // the row may be drawn anew under the first press
		if len(s.QueryAll(`[role="menuitem"]`)) == 0 {
			s.Press("button", "More for "+row)
		}
		return len(s.QueryAll(`[role="menuitem"]`)) > 0
	})
	s.Press("menuitem", entry)
}

// order are the rules as they are saved.
func order(t *testing.T, api rules.API) string {
	t.Helper()
	p, err := api.Page(t.Context(), rules.View{})
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(p.Rules))
	for i, rule := range p.Rules {
		texts[i] = rule.Text
	}
	return strings.Join(texts, ", ")
}

func stored(t *testing.T, app *webuitest.App, id string) domain.Transaction {
	t.Helper()
	all := kerneltest.All(t, app.Fixture, kernel.Transactions)
	return all[slices.IndexFunc(all, func(x domain.Transaction) bool { return x.ID == id })]
}

func TestAnswerAndRows(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules")
	s.WaitFor("the answer", has(s, "Your rules cover 3 of the 4 transactions of the last 12 months. 2 have no category yet."))
	now, err := api.Page(t.Context(), rules.View{})
	if err != nil {
		t.Fatal(err)
	}
	want := "/transactions?category=none&from=" + now.Since.Format(time.DateOnly) + "&to=2026-03-18"
	if href, _ := s.Find("link", "Show them").Attr("href"); href != want {
		t.Errorf("the link goes to %q, not to %q", href, want)
	}
	s.WaitFor("what the rules can still do", has(s, "Your rules can file 1 of them now."))
	if href, _ := s.Find("link", "File them").Attr("href"); href != "/rules?open=past" {
		t.Errorf("filing them starts at %q", href)
	}
	if menus := starting(s, "aria-label", "More for"); menus != 2 {
		t.Errorf("two rules have %d menus", menus)
	}
	for _, text := range []string{"Your rules 2", "The first rule that fits decides.", "Goes to Getting around", "Adds the tag car", "2 times", "Once"} {
		s.WaitFor(text, has(s, text))
	}
}

// The picture counts every transaction once: what each rule covers, and what none does.
func TestPicture(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules")
	s.WaitFor("the message", has(s, "“Uber” covers the most: 2 transactions."))
	parts := s.QueryAll("[data-shares] li")
	if len(parts) != 3 {
		t.Fatalf("the picture has %d parts, not 3", len(parts))
	}
	for i, want := range []string{"Uber", "Shell", "No rule and no category"} {
		if got := parts[i].Text(); !strings.Contains(got, want) {
			t.Errorf("part %d says %q, not %q", i+1, got, want)
		}
	}
	bar := s.Find("slider", "“Uber” covers the most: 2 transactions.")
	if got, _ := bar.Attr("aria-valuetext"); got != "Uber: 2 transactions, Goes to Getting around" {
		t.Errorf("the first part is read out as %q", got)
	}
	bar.KeyDown("Enter")
	s.WaitFor("the rule behind the part", has(s, "It applies to 2 transactions of the last 12 months."))
	app, api = household(t)
	s = open(t, app, api, "/rules")
	s.WaitFor("the page", has(s, "Teach it once"))
	if len(s.QueryAll("[data-part]")) > 0 {
		t.Error("a household without rules gets a picture")
	}
}

func TestOtherAnswers(t *testing.T) {
	t.Run("no transactions", func(t *testing.T) {
		app, api := empty(t)
		kerneltest.Seed(t, app.Fixture, kernel.Rules, uber())
		s := open(t, app, api, "/rules")
		s.WaitFor("the answer", has(s, "Your rules are ready for the first transactions."))
		s.WaitFor("the count", has(s, "Never"))
	})
	t.Run("nothing fits", func(t *testing.T) {
		app, api := household(t, engine.Rule{ID: "gym", Match: "Gym", SetCategoryID: "out"})
		s := open(t, app, api, "/rules")
		s.WaitFor("the answer", has(s, "None of your rules fits a transaction of the last 12 months."))
	})
	t.Run("every one", func(t *testing.T) {
		app, api := household(t, engine.Rule{ID: "all", Conditions: []engine.RuleCondition{{Field: "flow", Op: "equals", Value: "outflow"}}, SetCategoryID: "out"})
		s := open(t, app, api, "/rules")
		s.WaitFor("the answer", has(s, "Your rules cover every transaction of the last 12 months."))
		s.WaitFor("a title for a rule without a text", func() bool { return s.Find("link", "Money going out") != nil })
	})
}

func TestEmptyThenAdd(t *testing.T) {
	app, api := empty(t)
	s := open(t, app, api, "/rules")
	s.WaitFor("the empty page", has(s, "Teach it once"))
	s.Press("button", "Add rule")
	s.WaitFor("the form", has(s, "When a transaction says"))
	s.User.Click(button(s, "Add rule"))
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) > 0 })
	search(s, "When a transaction says", "Netflix")
	search(s, "File it into", "Films")
	s.User.Click(button(s, "Add rule"))
	s.WaitFor("the message", has(s, "Rule added"))
	s.WaitFor("the new rule with its new category", has(s, "Goes to Films"))
	s.WaitFor("the drawer to close", closed(s))
	s.Press("button", "Undo")
	s.WaitFor("the rule to go", has(s, "Teach it once"))
}

func TestAddFromATransaction(t *testing.T) {
	app, api := household(t, shell())
	s := open(t, app, api, "/rules?open=new&transaction=eats")
	if got := s.Field("When a transaction says").Value(); got != "Uber Eats" {
		t.Errorf("the text starts as %q", got)
	}
	s.User.Click(button(s, "Add rule"))
	s.WaitFor("the message", has(s, "Rule added"))
	if got := order(t, api); got != "Shell, Uber Eats" {
		t.Errorf("the rules are %s", got)
	}
	if got := stored(t, app, "ride").CategoryID; got != "ride" {
		t.Errorf("a saved transaction moved to %q", got)
	}
}

func TestFormSaysWhatSavingDoes(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules?open=new&transaction=eats")
	s.WaitFor("what it fits", has(s, "Fits 1 transaction of the last 12 months, such as Uber Eats."))
	s.WaitFor("its place", has(s, "It goes above “Uber”, which would have come first."))
	s.Press("radio", "Change them too")
	s.WaitFor("that nothing changes", has(s, "No past transaction changes."))
	s = open(t, app, api, "/rules?edit=shell")
	s.WaitFor("what it could do", has(s, "1 past transaction could be filled in too."))
	s.Press("radio", "Fill in what is missing")
	s.WaitFor("what it does", has(s, "Something is filled in on 1 past transaction."))
}

// A form lists the exact transactions, first those a rule fits and then those that would change.
func TestFormListsTheTransactions(t *testing.T) {
	app, api := household(t, uber(), shell())
	listed := func(s *webuitest.Screen, want ...string) func() bool {
		return func() bool {
			var got string
			for _, row := range s.QueryAll(`[role="dialog"] [data-row]`) {
				got += row.Text() + "\n"
			}
			return !slices.ContainsFunc(want, func(text string) bool { return !strings.Contains(got, text) })
		}
	}
	s := open(t, app, api, "/rules?edit=uber")
	s.WaitFor("what it fits", has(s, "What it fits"))
	s.WaitFor("of when", has(s, "In the last 12 months."))
	s.WaitFor("both transactions", listed(s, "Uber Eats", "Eating out", "Getting around"))
	s.Press("radio", "Change them too")
	s.WaitFor("what would change", has(s, "Category changes"))
	s.WaitFor("how far back", has(s, "All the way back, not only the last 12 months."))
	s.WaitFor("where it goes", listed(s, "Uber Eats", "From Eating out to Getting around"))
	if rows := s.QueryAll(`[role="dialog"] [data-row]`); len(rows) != 1 {
		t.Errorf("%d transactions are listed, and 1 would change", len(rows))
	}
	if got := stored(t, app, "eats").CategoryID; got != "out" {
		t.Errorf("a trial moved the transaction to %q", got)
	}

	s = open(t, app, api, "/rules?open=past")
	s.WaitFor("what would be filed", listed(s, "Shell", "Into Getting around", "Adds the tag car"))
	if has(s, "All the way back, not only")() {
		t.Error("the form with a choice of how far back says that it goes all the way")
	}
}

// A transaction that only gets a tag is not counted among those that are filed.
func TestFilingIsApartFromDetails(t *testing.T) {
	app, api := household(t, shell())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, spent("filed", 12, "Shell 9", "out", 3000))
	s := open(t, app, api, "/rules")
	s.WaitFor("what the rules can file", has(s, "Your rules can file 1 of them now."))
	s = open(t, app, api, "/rules?open=past")
	s.WaitFor("the one that is filed", has(s, "Category changes 1"))
	s.WaitFor("the one that gets a tag", has(s, "Only details change 1"))
	s.WaitFor("both together", has(s, "Something is filled in on 2 past transactions."))
}

func TestEditAndConflict(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules?edit=shell")
	s.WaitFor("the tags in an open part", func() bool { return s.Field("Tags").Value() == "car" })
	s.Fill("Tags", "car, trip")
	form, err := api.Form(t.Context(), rules.Seed{RuleID: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.Rename, form.Draft.Tags = "Fuel", []string{"petrol"}
	if _, err := api.Edit(t.Context(), form.Draft); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the new name, which nobody typed over", func() bool { return s.Field("Rename it to").Value() == "Fuel" })
	s.User.Click(button(s, "Save changes"))
	s.WaitFor("the question", has(s, "Someone changed this while you were editing"))
	s.Press("button", "Use mine")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the rule, open to read", has(s, "Adds the tags car, trip"))
	s.WaitFor("what the other changed", has(s, "Renames it to Fuel"))
}

func TestReadARule(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules?open=uber")
	s.WaitFor("what it does", has(s, "Goes to Getting around. It applies to 2 transactions of the last 12 months."))
	s.WaitFor("what it did in all", has(s, "2 transactions, last on"))
	if href, _ := s.Find("link", "Uber Eats").Attr("href"); href != "/transactions?open=eats" {
		t.Errorf("the transaction leads to %q", href)
	}
	s.User.Click(button(s, "Use on past transactions"))
	s.WaitFor("the form", has(s, "Use Uber on past transactions"))
	s.Press("radio", "Change them too")
	s.WaitFor("what it does", has(s, "Moves 1 past transaction to another category."))
	s.User.Click(button(s, "Change transactions"))
	s.WaitFor("the message", has(s, "Past transactions changed"))
	if got := stored(t, app, "eats").CategoryID; got != "ride" {
		t.Errorf("the transaction is in %q", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the change to be taken back", func() bool { return stored(t, app, "eats").CategoryID == "out" })
}

func TestDeleteAndMove(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules")
	choose(s, "Uber", "Move down")
	s.WaitFor("the new order", func() bool {
		// The picture above names the rules too, by how much they cover.
		_, list, _ := strings.Cut(s.Text(), "The first rule that fits decides.")
		return strings.HasPrefix(list, "Shell")
	})
	if got := order(t, api); got != "Shell, Uber" {
		t.Errorf("the rules are %s", got)
	}
	choose(s, "Uber", "Delete")
	s.WaitFor("the message", has(s, "Rule deleted"))
	s.WaitFor("one rule", has(s, "Your rules 1"))
	s.Press("button", "Undo")
	s.WaitFor("the rule to return", has(s, "Your rules 2"))
}

func TestOrderDrawer(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules?open=order")
	s.User.Click(button(s, "Move Uber down"))
	s.WaitFor("the message", has(s, "Order changed"))
	if got := order(t, api); got != "Shell, Uber" {
		t.Errorf("the rules are %s", got)
	}
	s.User.Click(button(s, "Move Uber up"))
	s.WaitFor("the order from before", func() bool { return order(t, api) == "Uber, Shell" })
}

func TestTroubles(t *testing.T) {
	hidden := engine.Rule{ID: "eats", Match: "Uber Eats", SetCategoryID: "out", Order: 2}
	gone := engine.Rule{ID: "gone", Match: "Bean", SetCategoryID: "nothing", Order: 3}
	app, api := household(t, uber(), shell(), hidden, gone)
	s := open(t, app, api, "/rules")
	s.WaitFor("the worst trouble", has(s, "“Bean” files into a category that is gone."))
	s.WaitFor("the hidden rule", has(s, "“Uber Eats” never decides anything: “Uber” above it comes first."))
	s.Press("button", "Move it up: Uber Eats")
	s.WaitFor("the trouble to go", lacks(s, "never decides anything"))
	if got := order(t, api); got != "Uber Eats, Uber, Shell, Bean" {
		t.Errorf("the rules are %s", got)
	}
	s.Press("button", "Choose another: Bean")
	s.WaitFor("the form", has(s, "Edit rule"))
}

func TestSuggestions(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		spent("a", 1, "Bean", "out", 1), spent("b", 2, "Bean", "out", 1), spent("c", 3, "Bean", "out", 1),
		spent("d", 4, "Metro", "ride", 1), spent("e", 5, "Metro", "ride", 1), spent("f", 6, "Metro", "ride", 1))
	s := open(t, app, api, "/rules")
	s.WaitFor("the answer", has(s, "You have no rules yet. 2 are ready, from how you file by hand."))
	s.WaitFor("why", has(s, "3 of 3 went to Eating out."))
	s.Press("button", "Not now: Bean")
	s.WaitFor("the message", has(s, "Hidden for 30 days"))
	s.WaitFor("one suggestion less", has(s, "1 is ready"))
	s.Press("button", "Add: Metro")
	s.WaitFor("the rule", has(s, "Your rules 1"))
}

// The first suggestions are in sight, and a button says how many more there are.
func TestManySuggestions(t *testing.T) {
	app, api := empty(t)
	var spending []domain.Transaction
	for _, payee := range []string{"Bean", "Metro", "Grove", "Kiosk", "Arcade"} {
		for on := 1; on <= 3; on++ {
			spending = append(spending, spent(payee+strconv.Itoa(on), on, payee, "out", 100))
		}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, spending...)
	s := open(t, app, api, "/rules")
	count := func() int { return starting(s, "data-row", "suggestion-") }
	s.WaitFor("the first three", func() bool { return count() == 3 })
	s.Press("button", "Show 2 more")
	s.WaitFor("all five", func() bool { return count() == 5 })
}

// searchBox types into the page's search bar and submits immediately.
func searchBox(s *webuitest.Screen, text string) {
	box := s.Find("searchbox", "Search rules")
	s.User.Clear(box)
	s.User.Type(box, text)
	s.User.Press(box, "Enter")
}

func TestSearchSuggestionsWithNoRules(t *testing.T) {
	app, api := empty(t)
	var spending []domain.Transaction
	for _, item := range []struct {
		payee, cat string
	}{
		{"Bean", "out"},
		{"Cafe", "out"},
		{"Metro", "ride"},
		{"Train", "ride"},
		{"Arcade", "out"},
	} {
		for on := 1; on <= 3; on++ {
			spending = append(spending, spent(item.payee+strconv.Itoa(on), on, item.payee, item.cat, 1000))
		}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, spending...)
	s := open(t, app, api, "/rules")
	s.WaitFor("search bar visible with zero rules", func() bool { return s.Find("searchbox", "Search rules") != nil })
	s.WaitFor("all five suggestions counted", has(s, "Suggested for you 5"))

	// Search by merchant text.
	searchBox(s, "metro")
	s.WaitFor("filtered suggestion count", has(s, "Suggested for you 1"))
	s.WaitFor("metro visible", has(s, "Metro"))
	s.WaitFor("bean hidden", lacks(s, "Bean"))

	// Search by category text shows all matching suggestions without the Show more cap.
	searchBox(s, "eating out")
	s.WaitFor("category suggestion count", has(s, "Suggested for you 3"))
	s.WaitFor("all three matching suggestions", func() bool { return starting(s, "data-row", "suggestion-") == 3 })

	// No matches shows empty filter state and Clear filters brings suggestions back.
	searchBox(s, "nowhere")
	s.WaitFor("nothing matches", has(s, "Nothing matches"))
	s.Press("button", "Clear filters")
	s.WaitFor("restored suggestions", has(s, "Suggested for you 5"))
}

func TestSearchRulesAndSuggestionsTogether(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Rules,
		engine.Rule{ID: "bean-rule", Match: "Bean Shop", SetCategoryID: "out"},
		engine.Rule{ID: "metro-rule", Match: "Metro", SetCategoryID: "ride", Order: 1},
	)
	var spending []domain.Transaction
	for _, item := range []struct {
		payee, cat string
	}{
		{"Beanery", "out"},
		{"Cafe", "out"},
		{"Train", "ride"},
		{"Ferry", "ride"},
	} {
		for on := 1; on <= 3; on++ {
			spending = append(spending, spent(item.payee+strconv.Itoa(on), on, item.payee, item.cat, 1000))
		}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, spending...)
	s := open(t, app, api, "/rules")
	s.WaitFor("both groups visible", func() bool {
		return has(s, "Suggested for you 4")() && has(s, "Your rules 2")()
	})

	// Searching "bean" matches both saved rule and suggestion with separate counts.
	searchBox(s, "bean")
	s.WaitFor("both filtered groups", func() bool {
		return has(s, "Suggested for you 1")() && has(s, "Your rules 1")() &&
			has(s, "Beanery")() && lacks(s, "Metro")()
	})

	// Searching a suggestion-only merchant hides the empty Your rules section.
	searchBox(s, "ferry")
	s.WaitFor("suggestion-only match", func() bool {
		return has(s, "Suggested for you 1")() && has(s, "Ferry")() && lacks(s, "Your rules")()
	})

	// Searching a rule-only merchant hides Suggested for you.
	searchBox(s, "metro")
	s.WaitFor("rule-only match", func() bool {
		return has(s, "Your rules 1")() && has(s, "Metro")() && lacks(s, "Suggested for you")()
	})
}

func TestRenameEverywhereDescriptionOnly(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "d1", AccountID: "bank", Date: day(10), Payee: "", Desc: "CARD 123 CAFE", Amount: money.New(-1000, "USD")},
		domain.Transaction{ID: "d2", AccountID: "bank", Date: day(11), Payee: "", Desc: "CARD 123 CAFE", Amount: money.New(-1500, "USD")},
	)
	s := open(t, app, api, "/rules?view=names&open=new&text=CARD+123+CAFE")
	s.WaitFor("new name drawer", has(s, "Add a name"))
	s.Fill("Show as", "Corner Cafe")
	s.WaitFor("preview counts both description-only rows", has(s, "Changes how 2 transactions are shown."))
	s.User.Click(button(s, "Save name"))
	s.WaitFor("saved message", has(s, "Name added"))
	s.WaitFor("row shows 2 transactions", has(s, "2 transactions"))
	s.WaitFor("drawer closed", closed(s))

	// Reopening the same Rename everywhere link opens the existing alias editor cleanly.
	s = open(t, app, api, "/rules?view=names&open=new&text=CARD+123+CAFE")
	s.WaitFor("existing alias editor", has(s, "Edit name"))
	s.WaitFor("existing shown value", func() bool { return s.Field("Show as").Value() == "Corner Cafe" })
	s.Fill("Show as", "Harbor Cafe")
	s.WaitFor("preview counts both rows on rename", has(s, "Changes how 2 transactions are shown."))
	s.User.Click(button(s, "Save name"))
	s.WaitFor("updated message", has(s, "Name saved"))
	s.WaitFor("drawer closed", closed(s))
	s.Press("link", "Harbor Cafe")
	s.WaitFor("earlier name kept", has(s, "Corner Cafe"))
}

func TestFilterAndSearch(t *testing.T) {
	app, api := household(t, uber(), engine.Rule{ID: "bean", Match: "Bean", SetCategoryID: "out", Order: 1})
	s := open(t, app, api, "/rules?category=out")
	s.WaitFor("only that category", func() bool { return has(s, "Your rules 1")() && has(s, "Bean")() })
	s = open(t, app, api, "/rules?q=nowhere")
	s.WaitFor("the explanation", has(s, "Nothing matches"))
	s.WaitFor("the way out", func() bool { return len(s.QueryAll(`button`)) > 0 })
	s.Press("button", "Clear filters")
	s.WaitFor("every rule", has(s, "Your rules 2"))
}

func TestNames(t *testing.T) {
	app, api := household(t, uber())
	s := open(t, app, api, "/rules?view=names")
	s.WaitFor("the empty view", has(s, "Give merchants names you know"))
	s.Press("button", "Add a name")
	search(s, "On statements", "Shell 47")
	s.User.Press(s.Field("On statements"), "Enter")
	s.Fill("Show as", "Shell station") // "Shell" is what it is shown as already
	s.WaitFor("what it changes", has(s, "Changes how 1 transaction is shown."))
	s.User.Click(button(s, "Save name"))
	s.WaitFor("the message", has(s, "Name added"))
	s.WaitFor("the answer", has(s, "1 name on statements is shown the way you chose."))
	s.WaitFor("the row", has(s, "On statements: Shell 47"))
	s.WaitFor("the drawer to close", closed(s))
	choose(s, "Shell station", "Edit")
	s.Fill("Show as", "Fuel")
	s.User.Click(button(s, "Save name"))
	s.WaitFor("the message", has(s, "Name saved"))
	s.WaitFor("the drawer to close", closed(s))
	s.Press("link", "Fuel")
	s.WaitFor("the name from before", has(s, "Earlier names"))
	s.User.Click(button(s, "Delete"))
	s.WaitFor("the message", has(s, "Name deleted"))
	s.Press("button", "Undo")
	s.WaitFor("the name to return", has(s, "On statements: Shell 47"))
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t, uber(), shell())
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/rules?open=uber")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("the rule", has(s, "Goes to Getting around."))
	for _, el := range s.QueryAll("button") {
		if name := el.Text(); slices.Contains([]string{"Add rule", "Edit", "Use on past transactions", "Delete"}, name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	if menus := starting(s, "aria-label", "More for"); menus > 0 {
		t.Errorf("a viewer is offered %d menus", menus)
	}
}

func TestGone(t *testing.T) {
	for _, address := range []string{"/rules?open=nothing", "/rules?edit=nothing", "/rules?view=names&open=nothing"} {
		app, api := household(t, uber())
		s := open(t, app, api, address)
		s.WaitFor("the explanation at "+address, has(s, "This no longer exists"))
	}
}

// TestOpeningInsideActiveTabPanel pins R7-13-1 and R7-13-2: Rules places its tabs via PageOpts.Tabs
// so switching between Rules and Merchant names keeps the tab strip still.
func TestOpeningInsideActiveTabPanel(t *testing.T) {
	app, api := household(t, uber(), shell())
	s := open(t, app, api, "/rules")
	s.WaitFor("rules answer", has(s, "Your rules cover"))
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("header[data-opening-head]")) != 0 {
		t.Fatal("expected rules opening answer inside active tabpanel")
	}
}

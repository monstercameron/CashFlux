// SPDX-License-Identifier: MIT

package studio_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// home is a household on March 18 with a month and a half of records. There is no exchange rate for
// francs.
type home struct {
	*kerneltest.Fixture
	studio.API
	// pressed is what buttons did in other areas.
	pressed []string
}

func household(t *testing.T) *home {
	h := &home{}
	h.Fixture = kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = append(c.Reactions, studio.Reactions()...)
		c.Invariants = append(c.Invariants, studio.Invariants()...)
	})
	press := func(what string) (kernel.Receipt, error) {
		h.pressed = append(h.pressed, what)
		return kernel.Receipt{Command: what}, nil
	}
	h.API = studio.New(h.Kernel, studio.Deeds{
		ApplyRules: func(context.Context) (kernel.Receipt, error) { return press("rules") },
		BookDue:    func(context.Context) (kernel.Receipt, error) { return press("due") },
		AddTask:    func(_ context.Context, id, title string) (kernel.Receipt, error) { return press(id + " " + title) },
	})
	f := h.Fixture
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "out", Name: "Eating out", Kind: domain.KindExpense, ParentID: "food"}, domain.Category{ID: "house", Name: "House", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "bank", Name: "Bank", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_000)},
		domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, CreditLimit: usd(100_000)},
		domain.Account{ID: "abroad", Name: "Abroad", OwnerID: "ben", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(5_000, "CHF")},
		domain.Account{ID: "closed", Name: "Closed", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", Archived: true})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay2", AccountID: "bank", CategoryID: "pay", Payee: "Work", Date: day(time.February, 2), Amount: usd(100_000)},
		domain.Transaction{ID: "feb", AccountID: "bank", CategoryID: "food", Payee: "Market", Date: day(time.February, 10), Amount: usd(-20_000)},
		domain.Transaction{ID: "pay3", AccountID: "bank", CategoryID: "pay", Payee: "Work", Date: day(time.March, 2), Amount: usd(300_000)},
		domain.Transaction{ID: "rent", AccountID: "bank", CategoryID: "house", Payee: "Landlord", Date: day(time.March, 3), Amount: usd(-100_000)},
		domain.Transaction{ID: "shop", AccountID: "bank", Payee: "Market", Date: day(time.March, 10), Amount: usd(-10_000), Tags: []string{"Trip"}, Custom: map[string]any{"shop": "North"},
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-4_000)}, {CategoryID: "house", Amount: usd(-6_000), MemberID: "ben"}}},
		domain.Transaction{ID: "snack", AccountID: "card", CategoryID: "out", Payee: "Cafe", Date: day(time.March, 12), Amount: usd(-2_500), MemberIDs: []string{"ben"}},
		domain.Transaction{ID: "zug", AccountID: "abroad", CategoryID: "food", Payee: "Zug", Date: day(time.March, 14), Amount: money.New(-1_000, "CHF")},
		domain.Transaction{ID: "later", AccountID: "bank", CategoryID: "food", Payee: "Market", Date: day(time.March, 25), Amount: usd(-5_000)})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: usd(10_000)},
		domain.Budget{ID: "house", Name: "House", CategoryID: "house", OwnerID: "ann", Period: domain.PeriodMonthly, Limit: usd(200_000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "car", Name: "Car", OwnerID: "ann", TargetAmount: usd(100_000), CurrentAmount: usd(25_000), TargetDate: day(time.December, 31)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "power", Label: "Power", Amount: usd(-8_000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 28), AccountID: "bank"})
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen, Priority: domain.PriorityHigh, Due: day(time.March, 20), MemberID: "ann"},
		domain.Task{ID: "sort", Title: "Attic", Status: domain.StatusOpen, Priority: domain.PriorityLow},
		domain.Task{ID: "done", Title: "Old", Status: domain.StatusDone})
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "s", EntityType: "transaction", Key: "shop", Label: "Shop", Type: customfields.TypeText})
	kerneltest.Seed(t, f, kernel.Artifacts,
		domain.Artifact{ID: "photo", Name: "Beach", Kind: "image"}, domain.Artifact{ID: "sheet", Name: "Prices", Kind: "csv", Columns: []string{"Thing", "Price"}, Rows: [][]string{{"Tea", "$2.50"}, {"Cake", ""}}},
		domain.Artifact{ID: "raw", Name: "raw", Kind: "csv", Bytes: []byte("a,b\n1,x\n")}, domain.Artifact{ID: "scan", Name: "Scan", Kind: "pdf"})
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "kept", Title: "What is kept", Formula: "income - expense", Doc: "After everything."})
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "trip", Name: "Trip", Slug: "trip"}, domain.CustomPage{ID: "shop", Name: "Shop", Slug: "shop", Order: 1})
	return h
}

func (h *home) show(t *testing.T, d studio.Draft) studio.Shown {
	t.Helper()
	shown, err := h.Preview(t.Context(), d, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	var said kernel.InvalidError // everything that is wrong has to be said in words
	if shown.Trouble != nil && shown.Trouble.Problem != nil {
		said.Problems = append(said.Problems, *shown.Trouble.Problem)
	}
	for _, step := range shown.Steps {
		if step.Problem != nil {
			said.Problems = append(said.Problems, *step.Problem)
		}
	}
	kerneltest.Sentences(t, &said)
	return shown
}

func (h *home) add(t *testing.T, d studio.Draft) {
	t.Helper()
	if _, err := h.AddTile(t.Context(), d); err != nil {
		t.Fatalf("add %s: %v", d.ID, err)
	}
}

func (h *home) form(t *testing.T, seed studio.Seed) studio.Form {
	t.Helper()
	form, err := h.Form(t.Context(), seed)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func (h *home) page(t *testing.T) studio.Page {
	t.Helper()
	page, err := h.API.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// saved is what a saved tile shows.
func (h *home) saved(t *testing.T, id string) studio.Shown {
	t.Helper()
	shown, err := h.Tile(t.Context(), id, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	return shown
}

// figure is a tile with some figures.
func figure(formulas ...string) studio.Draft {
	d := studio.Draft{ID: "us:t", Title: "Tile", Kind: studio.Figure, Width: studio.Half}
	for _, formula := range formulas {
		d.Lines = append(d.Lines, studio.Line{Formula: formula})
	}
	return d
}

func list(l studio.List) studio.Draft {
	return studio.Draft{ID: "us:t", Title: "Tile", Kind: studio.Records, Width: studio.Half, List: l}
}

func chart(c studio.ChartOf) studio.Draft {
	return studio.Draft{ID: "us:t", Title: "Tile", Kind: studio.Chart, Width: studio.Half, Chart: c}
}

func note(text string) studio.Draft {
	return studio.Draft{ID: "us:t", Title: "Tile", Kind: studio.Note, Width: studio.Half, Text: text}
}

// steps is a tile made of steps, called a, b, c and so on.
func steps(all ...studio.Step) studio.Draft {
	for i := range all {
		if all[i].ID == "" {
			all[i].ID = string(rune('a' + i))
		}
	}
	return studio.Draft{ID: "us:t", Title: "Tile", Kind: studio.Steps, Width: studio.Half, Steps: all}
}

func value(v *studio.Value) string {
	if v == nil {
		return "nothing"
	}
	switch v.Kind {
	case studio.Amount:
		return fmt.Sprintf("%d.%02d", v.Money.Amount/100, max(v.Money.Amount%100, -v.Money.Amount%100))
	case studio.YesNo:
		return fmt.Sprint(v.Yes)
	case studio.Month:
		return v.Day.Format("2006-01")
	case studio.Percent:
		return fmt.Sprintf("%.2f%%", float64(v.Hundredths)/100)
	}
	unit := map[studio.ValueKind]string{studio.InMonths: " months", studio.InDays: " days"}[v.Kind]
	return fmt.Sprintf("#%.2f", float64(v.Hundredths)/100) + unit
}

func words(all []studio.Words) string {
	out := ""
	for _, w := range all {
		around := ""
		if w.Stressed {
			around = "/"
		}
		if w.Strong {
			around = "+" + around + strings.Repeat("+", len(around))
		}
		out += around
		switch {
		case w.Problem != nil:
			out += "!" + w.Text
		case w.Value != nil:
			out += value(w.Value)
		case w.Link != "":
			out += "<" + w.Text + " " + w.Link + ">"
		default:
			out += w.Text
		}
		out += around
	}
	return out
}

// text writes down what a tile shows.
func text(s studio.Shown) string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if s.Waiting {
		say("waiting")
	}
	if s.Empty {
		say("empty")
	}
	if s.Trouble != nil {
		say("trouble %s", s.Trouble.Kind)
		if s.Trouble.Problem != nil {
			say("%s", s.Trouble.Problem.Code)
		}
	}
	for _, l := range s.Lines {
		one := value(&l.Value)
		if len(l.Below) > 0 {
			one += " (" + words(l.Below) + ")"
		}
		if l.Target != nil {
			one += fmt.Sprintf(" of %s %d%%", value(l.Target), l.Used)
		}
		if l.Before != nil {
			one += " before " + value(l.Before) + " change " + value(l.Change)
		}
		say("%s", one)
	}
	for _, r := range s.Rows {
		one := r.Title
		if r.Title == "" {
			one = r.Day.Format("01-02")
		}
		if r.Amount != nil {
			one += " " + value(&studio.Value{Kind: studio.Amount, Money: *r.Amount})
		}
		if r.Value != nil {
			one += " " + value(r.Value)
		}
		if r.Of != nil {
			one += fmt.Sprintf(" of %s %d%%", value(&studio.Value{Kind: studio.Amount, Money: *r.Of}), r.Used)
		}
		say("%s", one)
	}
	if s.More > 0 {
		say("+%d", s.More)
	}
	for _, p := range s.Points {
		one := p.Day.Format("01-02") + " " + value(p.Value)
		if p.Second != nil {
			one += "/" + value(p.Second)
		}
		say("%s", one)
	}
	for _, p := range s.Slices {
		say("%s %s %d", p.Name, value(&p.Value), p.Hundredths)
	}
	switch s.Says.Kind {
	case "":
	case studio.Rose, studio.Fell, studio.Same:
		say("%s %s to %s", s.Says.Kind, s.Says.Since.Format("01-02")+" "+value(&s.Says.From), s.Says.Day.Format("01-02")+" "+value(&s.Says.Value))
		say("by %s", value(&s.Says.Change))
	default:
		say("%s %s%s", s.Says.Kind, s.Says.Name, value(&s.Says.Value))
	}
	for _, b := range s.Text {
		say("%s: %s", b.Kind, words(b.Words))
	}
	if s.File.ID != "" {
		say("file %s %v %v %v %d", s.File.Name, s.File.Columns, s.File.Numbers, s.File.Cells, s.File.Count)
	}
	if s.Button != nil {
		say("button %s %s %s", s.Button.StepID, s.Button.Press, s.Button.Title)
	}
	for _, p := range s.Parts {
		say("[%s]", text(p))
	}
	if len(s.Missing) > 0 {
		say("without %s", strings.Join(s.Missing, " "))
	}
	return strings.Join(out, "; ")
}

func problems(err error) string {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return fmt.Sprint(err)
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Field+" "+strings.TrimPrefix(p.Code, "studio.problem."))
	}
	return strings.Join(out, ", ")
}

func (h *home) places(t *testing.T, tileID string) string {
	t.Helper()
	for _, row := range h.page(t).Tiles {
		if row.ID == tileID {
			var ids []string
			for _, place := range row.Places {
				ids = append(ids, place.ID)
			}
			return strings.Join(ids, " ")
		}
	}
	return "gone"
}

// TestEverythingHasWording checks that what this area names is not shown as a code.
func TestEverythingHasWording(t *testing.T) {
	h := household(t)
	form := h.form(t, studio.Seed{})
	if len(form.Figures) < 150 {
		t.Fatalf("only %d figures", len(form.Figures))
	}
	for _, choice := range form.Figures {
		if choice.Label.Code != "" && kerneltext.Say(choice.Label.Code) == choice.Label.Code {
			t.Errorf("%s has no title", choice.ID)
		}
	}
	all, err := h.Figures(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range all.Groups {
		for _, row := range group.Figures {
			if !row.Own && row.About.Code == "" {
				t.Errorf("%s is not explained", row.Name)
			}
		}
	}
	for _, of := range []studio.Listed{studio.Transactions, studio.Accounts, studio.Budgets, studio.Goals, studio.Bills, studio.Tasks, studio.Categories} {
		shown := h.show(t, steps(studio.Step{Kind: studio.Take, Of: of}, studio.Step{Kind: studio.Show}, studio.Step{Kind: studio.AddUp, Sum: studio.Rows, By: "name", From: []string{"a"}}))
		if len(shown.Steps) != 3 {
			t.Fatalf("%s has no steps: %s", of, text(shown))
		}
		for _, column := range slices.Concat(shown.Steps[0].Columns, shown.Steps[2].Columns) {
			if kerneltext.Say(column.Label.Code) == column.Label.Code {
				t.Errorf("the column %s has no name", column.Name)
			}
		}
	}
}

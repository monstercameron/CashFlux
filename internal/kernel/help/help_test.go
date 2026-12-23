// SPDX-License-Identifier: MIT

package help_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func pageOf(t *testing.T, f *kerneltest.Fixture) help.Page {
	t.Helper()
	page, err := help.New(f.Kernel).Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// take puts the first record of each kind in mask into the household.
func take(t *testing.T, f *kerneltest.Fixture, mask int) {
	t.Helper()
	if mask&1 != 0 {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Wallet", Currency: "USD", Type: domain.TypeCash, Class: domain.ClassAsset})
	}
	if mask&2 != 0 {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "a", Date: f.Today(), Amount: money.New(-100, "USD")})
	}
	if mask&4 != 0 {
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", Limit: money.New(100, "USD")})
	}
	if mask&8 != 0 {
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(100, "USD")})
	}
}

// Every combination: a step is done exactly when its record is there (#615).
func TestStepsAreDoneWithTheirRecord(t *testing.T) {
	order := []help.StepID{help.StepAccount, help.StepTransaction, help.StepBudget, help.StepGoal}
	for mask := range 16 {
		t.Run(fmt.Sprintf("%04b", mask), func(t *testing.T) {
			f := kerneltest.New(t)
			if mask&3 == 2 {
				f.Broken("the account was deleted after its transaction", integrity.CheckOrphanAccount)
			}
			take(t, f, mask)
			page := pageOf(t, f)
			if mask == 15 {
				if len(page.Steps) != 0 || page.Next != "" || page.Taken != 0 {
					t.Errorf("nothing is left, but %+v", page)
				}
				return
			}
			taken, next := 0, help.StepID("")
			for i, id := range order {
				done := mask&(1<<i) != 0
				if page.Steps[i] != (help.Step{ID: id, Done: done}) {
					t.Errorf("step %d = %+v, want %s %v", i, page.Steps[i], id, done)
				}
				if done {
					taken++
				} else if next == "" {
					next = id
				}
			}
			if len(page.Steps) != 4 || page.Taken != taken || page.Next != next {
				t.Errorf("page = %+v, want %d taken and %q next", page, taken, next)
			}
		})
	}
}

// With nothing but archived accounts there is no money to plan with. The step is open again, and the
// page knows that bringing one back is a way too (#738).
func TestEveryAccountIsArchived(t *testing.T) {
	f := kerneltest.New(t)
	take(t, f, 14)
	old := domain.Account{ID: "a", Name: "Old wallet", Currency: "USD", Type: domain.TypeCash, Class: domain.ClassAsset, Archived: true}
	kerneltest.Seed(t, f, kernel.Accounts, old)
	page := pageOf(t, f)
	if !page.AllArchived || page.Next != help.StepAccount || page.Taken != 3 || len(page.Steps) != 4 || page.Steps[0].Done {
		t.Errorf("page = %+v", page)
	}
	f.Identity.Become(domain.RoleViewer)
	if page := pageOf(t, f); page.AllArchived || len(page.Steps) != 0 {
		t.Errorf("a viewer: %+v", page)
	}
	f = kerneltest.New(t)
	old.ID = "b"
	kerneltest.Seed(t, f, kernel.Accounts, old)
	take(t, f, 1)
	if page := pageOf(t, f); page.AllArchived || !page.Steps[0].Done {
		t.Errorf("one in use: %+v", page)
	}
}

func TestWhoHasNoSteps(t *testing.T) {
	f := kerneltest.New(t)
	f.Identity.Become(domain.RoleViewer)
	if page := pageOf(t, f); len(page.Steps) != 0 || page.Next != "" {
		t.Errorf("a viewer: %+v", page)
	}
	f = kerneltest.New(t)
	take(t, f, 1)
	f.Store.Write(t, "appkv", "cashflux:sampleActive", "1")
	if page := pageOf(t, f); len(page.Steps) != 0 || page.Next != "" {
		t.Errorf("the sample household: %+v", page)
	}
}

func TestStepsPutAwayOnHome(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "settingskv", "cashflux:onboard-dismissed", "1")
	if page := pageOf(t, f); !page.Hidden || len(page.Steps) != 4 {
		t.Errorf("page = %+v", page)
	}
}

func TestPageSaysWhenItCannotRead(t *testing.T) {
	for _, table := range []string{"accounts", "transactions", "budgets", "goals"} {
		f := kerneltest.New(t)
		f.Unreadable("the page has to say that it cannot read")
		f.Store.Write(t, table, "torn", "{")
		if page, err := help.New(f.Kernel).Page(t.Context()); err == nil {
			t.Errorf("%s: %+v", table, page)
		}
	}
}

func find(t *testing.T, line string, entries ...help.Entry) help.Found {
	t.Helper()
	found, err := help.New(kerneltest.New(t).Kernel).Find(t.Context(), line, entries)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestFind(t *testing.T) {
	entries := []help.Entry{
		{ID: "answer", Question: "Where is my data?", Answer: "It stays here. A backup is a file.", Words: "storage"},
		{ID: "words", Question: "How do I keep everything safe?", Answer: "In Settings.", Words: "backup, export"},
		{ID: "question", Question: "How do I make a backup?", Answer: "Download it.", Words: "export"},
		{ID: "question", Question: "How do I make a backup twice?"},
		{ID: "uber", Question: "Was kostet Überweisung & Straße?", Answer: "Nichts.", Words: "Łódź café"},
	}
	for _, tt := range []struct {
		name, line string
		want       []string
	}{
		{"where it was found decides", "backup", []string{"question", "words", "answer"}},
		{"beginnings count", "BACK", []string{"question", "words", "answer"}},
		{"middles do not", "ckup", nil},
		{"every word is needed", "backup export", []string{"question", "words"}},
		{"in any order", "export  backup", []string{"question", "words"}},
		{"words in different places", "data storage file", []string{"answer"}},
		{"one word nowhere", "backup unicorn", nil},
		{"punctuation is nothing", "¿backup?!", []string{"question", "words", "answer"}},
		{"accents do not matter", "uber", []string{"uber"}},
		{"nor when they are typed", "ÜBERWEISUNG", []string{"uber"}},
		{"nor on their own", "cafe\u0301", []string{"uber"}},
		{"nor other letters", "strasse lodz", []string{"uber"}},
		{"nothing typed", "", nil},
		{"nothing to look for", " …? ", nil},
	} {
		if got := find(t, tt.line, entries...); !slices.Equal(got.IDs, tt.want) || got.Instead != "" {
			t.Errorf("%s: %q finds %+v, want %v", tt.name, tt.line, got, tt.want)
		}
	}
}

func TestFindForgivesOneSlip(t *testing.T) {
	entries := []help.Entry{
		{ID: "budget", Question: "How do I set a budget?", Answer: "Pick a category, such as card fees."},
		{ID: "budgets", Question: "Can two budgets share a category?", Answer: "No. In 2026 neither."},
		{ID: "backup", Question: "How do I make a backup?", Words: "ledger"},
		{ID: "leger", Question: "What does leger mean?"},
		{ID: "Übertrag", Question: "Was ist ein Übertrag?", Words: "cards, cards, carts, cafe\u0301s"},
	}
	for _, tt := range []struct {
		name, line string
		want       []string
		instead    string
	}{
		{"two letters changed places", "budgte", []string{"budget", "budgets"}, "budget"},
		{"a letter is missing", "bckup", []string{"backup"}, "backup"},
		{"a letter is too many", "backkup", []string{"backup"}, "backup"},
		{"a letter is wrong", "bavkup", []string{"backup"}, "backup"},
		{"the first letter is wrong", "vackup", []string{"backup"}, "backup"},
		{"the last letter is wrong", "backuo", []string{"backup"}, "backup"},
		{"beside a word that is right, and ranked as if it were spelled right", " categry, Budget?", []string{"budgets", "budget"}, "category, Budget?"},
		{"beside a word that is nowhere", "budgte unicorn", nil, ""},
		{"two slips are too many", "bcakpu", nil, ""},
		{"a word that is there is meant as it is", "leger", []string{"leger"}, ""},
		{"a short word is not guessed", "crd", nil, ""},
		{"nor a number", "2025", nil, ""},
		{"the word that is used most is meant", "carfs", []string{"Übertrag"}, "cards"},
		{"accents are written as they are in the texts", "ubertrga", []string{"Übertrag"}, "übertrag"},
		{"also those on their own", "cavés", []string{"Übertrag"}, "cafe\u0301s"},
	} {
		if got := find(t, tt.line, entries...); !slices.Equal(got.IDs, tt.want) || got.Instead != tt.instead {
			t.Errorf("%s: %q finds %+v, want %v for %q", tt.name, tt.line, got, tt.want, tt.instead)
		}
	}
}

func TestFindKeepsTheOrderOfEquals(t *testing.T) {
	entry := func(id string) help.Entry { return help.Entry{ID: id, Question: "Budget"} }
	if got := find(t, "budget", entry("c"), entry("a"), entry("b")); !slices.Equal(got.IDs, []string{"c", "a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestFindGivesUp(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := help.New(kerneltest.New(t).Kernel).Find(ctx, "x", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

// Whatever is typed: an entry that is found has every word, no order of the words changes what is
// found, and none is there twice.
func FuzzFind(f *testing.F) {
	f.Add("backup export", "How do I make a backup?", "Export it.")
	f.Add("Über ß", "uber", "STRASSE")
	f.Add("\xff 1", "İ1", "ı")
	f.Add("budgte", "What is a budget?", "bugdet")
	f.Fuzz(func(t *testing.T, line, question, answer string) {
		area := help.New(nil)
		entries := []help.Entry{{ID: "a", Question: question, Answer: answer}, {ID: "b", Question: answer, Words: question}, {ID: "a", Question: question}}
		found, err := area.Find(t.Context(), line, entries)
		got := found.IDs
		if err != nil || len(got) > 2 || len(got) == 2 && got[0] == got[1] {
			t.Fatalf("%v, %v", got, err)
		}
		itself, err := area.Find(t.Context(), line, []help.Entry{{ID: "a", Question: line}})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) > 0 && len(itself.IDs) == 0 {
			t.Errorf("%q does not find itself but finds %v", line, got)
		}
		if found.Instead != "" {
			right, err := area.Find(t.Context(), found.Instead, entries)
			if err != nil || right.Instead != "" || !slices.Equal(right.IDs, got) {
				t.Errorf("%q finds %+v, but what it stands for finds %+v", line, found, right)
			}
		}
		twice, err := area.Find(t.Context(), line+" "+line, entries)
		if err != nil || !slices.Equal(slices.Sorted(slices.Values(twice.IDs)), slices.Sorted(slices.Values(got))) {
			t.Errorf("%q finds %v, twice %v", line, got, twice)
		}
	})
}

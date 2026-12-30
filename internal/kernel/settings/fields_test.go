// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

func text(id, name string) settings.FieldDraft {
	return settings.FieldDraft{ID: id, For: "account", Name: name, Kind: settings.FieldText}
}

func TestNewFieldsComeLast(t *testing.T) {
	_, api, _ := household(t)
	// The ids are in another order than the submits.
	for _, draft := range []settings.FieldDraft{text("z", "Desk"), text("b", "Desk no."), text("a", "支店")} {
		if _, err := api.AddField(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	page := must(t, api.Fields)
	var got []string
	for _, field := range page.Groups[0].Fields {
		got = append(got, field.Name+"="+field.Key)
	}
	if want := []string{"Branch=branch", "Desk=desk", "Desk no.=desk_no", "支店=field"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(page.Records) != 6 || len(page.Groups) != 2 || page.Groups[1].For != "goal" || page.Groups[0].Fields[0].Used != 1 {
		t.Errorf("got %+v", page)
	}
	if _, err := api.AddField(t.Context(), text("c", "Field")); err != nil || fieldOf(t, api, "c").Key != "field_2" {
		t.Errorf("a name for formulas is used twice: %v", err)
	}
	if _, err := api.AddField(t.Context(), text("c", "Other")); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("the id belongs to another field: %v", err)
	}
}

func TestFieldProblems(t *testing.T) {
	_, api, _ := household(t)
	for name, test := range map[string]struct {
		change func(*settings.FieldDraft)
		want   string
	}{
		"no name":          {func(d *settings.FieldDraft) { d.Name = " " }, "name: " + settings.ProblemName},
		"name is taken":    {func(d *settings.FieldDraft) { d.Name = "BRANCH" }, "name: " + settings.ProblemName},
		"key is taken":     {func(d *settings.FieldDraft) { d.Key = "Branch" }, "key: " + settings.ProblemKey},
		"key is reserved":  {func(d *settings.FieldDraft) { d.Key = "id" }, "key: " + settings.ProblemKey},
		"key with a space": {func(d *settings.FieldDraft) { d.Key = "a b" }, "key: " + settings.ProblemKey},
		"one choice": {func(d *settings.FieldDraft) { d.Kind, d.Choices = settings.FieldChoice, []string{"a", " a "} },
			"choices: " + settings.ProblemChoices},
		"no such record":        {func(d *settings.FieldDraft) { d.For = "planet" }, "for: " + settings.ProblemChoice},
		"no such kind of field": {func(d *settings.FieldDraft) { d.Kind = "smell" }, "kind: " + settings.ProblemChoice},
	} {
		draft := text("new", "New")
		test.change(&draft)
		_, err := api.AddField(t.Context(), draft)
		expect(t, name, err, test.want)
	}
}

func TestEditField(t *testing.T) {
	f, api, _ := household(t)
	field := fieldOf(t, api, "f1")
	edit := settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}
	edit.Choices = []string{"South", "West"}
	_, err := api.EditField(t.Context(), edit)
	expect(t, "a choice that is used", err, "choices: "+settings.ProblemChoiceUsed)
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid); invalid.Problems[0].Args[0] != "North" {
		t.Errorf("which one? %v", invalid.Problems[0].Args)
	}
	edit.Choices, edit.Key, edit.For, edit.Kind = []string{"North", "South"}, "office", "goal", settings.FieldNumber
	if _, err := api.EditField(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := fieldOf(t, api, "f1"); got.For != "account" || got.Kind != settings.FieldChoice || got.Key != "office" || got.Used != 1 {
		t.Errorf("got %+v", got)
	}
	for _, account := range kerneltest.All(t, f, kernel.Accounts) {
		if want := map[string]any{"office": "North"}; account.ID == "dollars" && !reflect.DeepEqual(account.Custom, want) {
			t.Errorf("the value stayed behind: %v", account.Custom)
		}
	}
	edit.ID = "gone"
	if _, err := api.EditField(t.Context(), edit); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	edit.ID, edit.Name = "f1", ""
	_, err = api.EditField(t.Context(), edit)
	expect(t, "no name", err, "name: "+settings.ProblemName)
}

func TestAFieldInAFormulaStays(t *testing.T) {
	def := customfields.Def{ID: "miles", EntityType: "transaction", Key: "miles", Label: "Miles", Type: customfields.TypeNumber}
	for name, write := range map[string]func(*kerneltest.Fixture){
		"formula": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Formulas, domain.Formula{ID: "x", Name: "x", Expr: "2*cf_txn_miles"})
		},
		"molecule": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "x", Formula: "1+\ncf_txn_miles"})
		},
		"tile": func(f *kerneltest.Fixture) {
			f.Store.Write(t, "settingskv", "cashflux:wb-cards", `[{"f":["cf_txn_miles > 3"]}]`)
		},
		"chart": func(f *kerneltest.Fixture) {
			f.Store.Write(t, "appkv", "cashflux:wb-cards", `[{"Chart":{"FieldKey":"miles"}}]`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api, _ := household(t)
			kerneltest.Seed(t, f, kernel.CustomFields, def)
			if fieldOf(t, api, "miles").InFormula {
				t.Fatal("no formula uses it yet")
			}
			write(f)
			field := fieldOf(t, api, "miles")
			if !field.InFormula {
				t.Fatal("the formula was not found")
			}
			_, err := api.RemoveField(t.Context(), "miles")
			expect(t, "remove", err, "key: "+settings.ProblemKeyUsed)
			edit := settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}
			edit.Key = "km"
			_, err = api.EditField(t.Context(), edit)
			expect(t, "rename", err, "key: "+settings.ProblemKeyUsed)
			edit.Key, edit.Name = field.Key, "Way"
			if _, err := api.EditField(t.Context(), edit); err != nil {
				t.Errorf("its name for people is free: %v", err)
			}
		})
	}
	f, api, _ := household(t)
	kerneltest.Seed(t, f, kernel.CustomFields, def)
	kerneltest.Seed(t, f, kernel.Formulas, domain.Formula{ID: "x", Name: "x", Expr: "cf_txn_miles_2 + cf_acct_miles"})
	if fieldOf(t, api, "miles").InFormula {
		t.Error("another name that begins the same is not this one")
	}
}

// Every kind of record gives its values up.
func TestRemoveFieldTakesTheValues(t *testing.T) {
	f, api, _ := household(t)
	values := func() map[string]any { return map[string]any{"x": "1", "y": "2"} }
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "dollars", Date: today, Amount: money.New(-1, "USD"), Custom: values()})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "g", TargetAmount: money.New(1, "USD"), CurrentAmount: money.Zero("USD"), Custom: values()})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam", Custom: values()})
	food := kerneltest.All(t, f, kernel.Budgets)[0]
	food.Custom, food.RecurringCover = values(), &domain.RecurringCover{Custom: values()}
	kerneltest.Seed(t, f, kernel.Budgets, food)
	records := []string{"account", "transaction", "budget", "cover", "goal", "member"}
	for _, record := range records {
		kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "x-" + record, EntityType: record, Key: "x", Label: "X", Type: customfields.TypeText})
	}
	for _, record := range records {
		want := 1
		if record == "account" {
			want = 0
		}
		if used := fieldOf(t, api, "x-"+record).Used; used != want {
			t.Errorf("%s: used %d times, want %d", record, used, want)
		}
		if _, err := api.RemoveField(t.Context(), "x-"+record); err != nil {
			t.Errorf("%s: %v", record, err)
		}
	}
	rest := map[string]any{"y": "2"}
	food = kerneltest.All(t, f, kernel.Budgets)[0]
	for name, got := range map[string]map[string]any{
		"transaction": kerneltest.All(t, f, kernel.Transactions)[0].Custom, "goal": kerneltest.All(t, f, kernel.Goals)[0].Custom,
		"member": kerneltest.All(t, f, kernel.Members)[1].Custom, "budget": food.Custom, "cover": food.RecurringCover.Custom,
	} {
		if !reflect.DeepEqual(got, rest) {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestFieldsRejectInvisibleChoicesAndBadIDs(t *testing.T) {
	_, api, _ := household(t)
	for name, id := range map[string]string{"spaces": "   ", "invisible": "\u200b"} {
		_, err := api.AddField(t.Context(), text(id, "Valid"))
		expect(t, name, err, "id: "+settings.ProblemName)
	}
	invisibleChoices := settings.FieldDraft{ID: "c-inv", For: "account", Name: "Invisible", Kind: settings.FieldChoice, Choices: []string{"\u200b", "\u200c"}}
	_, err := api.AddField(t.Context(), invisibleChoices)
	expect(t, "invisible choices", err, "choices: "+settings.ProblemChoices)

	dirtyChoices := settings.FieldDraft{ID: "c-dirty", For: "account", Name: "Dirty", Kind: settings.FieldChoice, Choices: []string{"ok\x00bad", "line\nbreak"}}
	if _, err := api.AddField(t.Context(), dirtyChoices); err != nil {
		t.Fatalf("dirty choices: %v", err)
	}
	got := fieldOf(t, api, "c-dirty").Choices
	if want := []string{"okbad", "line break"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Choices = %q, want %q", got, want)
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// record has one field of every kind, slices and maps among them.
type record struct {
	Name, Currency, Kind, Bank string
	Amount, Limit              *money.Money
	Days, Rate                 *int
	Shared                     bool
	Tags                       []string
	Custom                     map[string]any
}

func options(names ...string) []kit.Option {
	out := make([]kit.Option, len(names))
	for i, name := range names {
		out[i] = kit.Option{Value: strings.ToLower(name), Label: kit.Lit(name)}
	}
	return out
}

func currencyOf(r record) string { return r.Currency }

func field(name, label string) widgets.Field { return widgets.Field{Name: name, Label: kit.Lit(label)} }

func recordFields(m *validate.TypedForm[record]) []widgets.FormField[record] {
	fields := []widgets.FormField[record]{
		design.TextInput(m, field("name", "Name"), func(r record) string { return r.Name }, func(r *record, v string) { r.Name = v }),
		design.TextInput(m, field("currency", "Currency"), currencyOf, func(r *record, v string) { r.Currency = v }),
		design.AmountInput(m, field("amount", "Amount"), func(r record) *money.Money { return r.Amount }, func(r *record, v *money.Money) { r.Amount = v }, currencyOf),
		design.ChoiceInput(m, field("kind", "Kind"), func(r record) string { return r.Kind }, func(r *record, v string) { r.Kind = v }, options("Cash", "Card", "Loan", "Car", "House")),
		design.PickInput(m, field("bank", "Bank"), func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
			func(_ context.Context, r record) ([]kit.Option, error) {
				return options("First "+r.Kind, "Second "+r.Kind), nil
			}, design.Free),
	}
	fields = append(fields, design.Fold(kit.Lit("More choices"),
		design.AmountInput(m, field("limit", "Limit"), func(r record) *money.Money { return r.Limit }, func(r *record, v *money.Money) { r.Limit = v }, currencyOf),
		design.NumberInput(m, field("days", "Days"), func(r record) *int { return r.Days }, func(r *record, v *int) { r.Days = v }),
		design.PercentInput(m, field("rate", "Rate"), func(r record) *int { return r.Rate }, func(r *record, v *int) { r.Rate = v }),
		design.SwitchInput(m, field("shared", "Shared"), func(r record) bool { return r.Shared }, func(r *record, v bool) { r.Shared = v }),
		design.ListInput(m, field("tags", "Tags"), func(r record) []string { return r.Tags }, func(r *record, v []string) { r.Tags = v }, options("Trip", "Home")),
	)...)
	return append(fields, design.CustomInputs(m, []design.CustomField{
		{Key: "colour", Label: "Colour", Kind: "text"}, {Key: "size", Label: "Size", Kind: "number"},
		{Key: "since", Label: "Since", Kind: "date"}, {Key: "big", Label: "Big", Kind: "bool"},
	}, func(r record) map[string]any { return r.Custom }, func(r *record, v map[string]any) { r.Custom = v })...)
}

// saver keeps what an editor saved, and answers with the errors it is given, in turn.
type saver struct {
	mu     sync.Mutex
	saved  []record
	errs   []error
	closed bool
}

func (s *saver) save(_ context.Context, r record) (kernel.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		return kernel.Receipt{}, err
	}
	s.saved = append(s.saved, r)
	return kernel.Receipt{}, nil
}

func (s *saver) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *saver) done() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *saver) last(t *testing.T) record {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.saved) == 0 {
		t.Fatal("nothing was saved")
	}
	return s.saved[len(s.saved)-1]
}

func edit(t *testing.T, store *saver, initial record) *webuitest.Screen {
	t.Helper()
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: initial, Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
		})
	})
	s.Find("button", "Save")
	return s
}

func refusal(field string) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: "kernel.notFound"}}}
}

func TestEditorSavesEveryKindOfField(t *testing.T) {
	store := &saver{}
	s := edit(t, store, record{Name: "Old", Currency: "USD", Kind: "cash", Custom: map[string]any{"big": true}})
	s.Fill("Name", "Everyday")
	s.Fill("Amount", "$1,204.5")
	s.Field("Kind").Change("loan")
	s.Press("button", "More choices")
	s.Fill("Limit", "0")
	s.Fill("Days", "30")
	s.Fill("Rate", "4.25%")
	s.Press("switch", "Shared")
	s.Press("checkbox", "Trip")
	for label, text := range map[string]string{"Colour": "Red", "Size": "1.50", "Since": "2026-03-01"} {
		s.User.Clear(s.ByLabel(label))
		s.User.Type(s.ByLabel(label), text)
	}
	s.Press("switch", "Big")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	want := record{
		Name: "Everyday", Currency: "USD", Kind: "loan", Amount: new(money.New(120450, "USD")), Limit: new(money.New(0, "USD")),
		Days: new(30), Rate: new(425), Shared: true, Tags: []string{"trip"},
		Custom: map[string]any{"colour": "Red", "size": 1.5, "since": "2026-03-01"},
	}
	if got := store.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestEditorKeepsWhatWasThere(t *testing.T) {
	store := &saver{}
	initial := record{
		Name: "Card", Currency: "JPY", Kind: "card", Bank: "gone", Amount: new(money.New(-5000, "JPY")), Days: new(0), Rate: new(500),
		Tags: []string{}, Custom: map[string]any{"size": 2.0, "big": false, "unknown": "kept"},
	}
	s := edit(t, store, initial)
	for label, want := range map[string]string{"Amount": "-5,000", "Days": "0", "Rate": "5", "Limit": "", "Size": "2"} {
		if got := s.ByLabel(label).Value(); got != want {
			t.Errorf("%s shows %q, want %q", label, got, want)
		}
	}
	s.Fill("Amount", "7")
	s.Fill("Amount", "-5000")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t); !reflect.DeepEqual(got, initial) {
		t.Errorf("got  %+v\nwant %+v", got, initial)
	}
}

func TestAmountFollowsItsCurrency(t *testing.T) {
	store := &saver{}
	s := edit(t, store, record{Currency: "USD", Amount: new(money.New(2000, "USD"))})
	s.Fill("Currency", "JPY")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Amount; *got != money.New(20, "JPY") {
		t.Errorf("$20.00 became %v", got)
	}
	store = &saver{}
	s = edit(t, store, record{Currency: "USD", Amount: new(money.New(1250, "USD"))})
	s.Fill("Currency", "JPY")
	s.Press("button", "Save")
	s.WaitFor("the refused amount", func() bool { return strings.Contains(s.Text(), "Use a whole number") })
	if got := s.Field("Amount").Value(); got != "12.50" {
		t.Errorf("the amount became %q", got)
	}
	s.Fill("Amount", "13")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	store = &saver{}
	s = edit(t, store, record{Currency: "JPY"})
	s.Fill("Amount", "12.50")
	s.Field("Amount").Change("12.50") // the field is left
	s.WaitFor("what is wrong with it in yen", func() bool { return strings.Contains(s.Text(), "Use a whole number") })
	s.Fill("Currency", "USD")
	if strings.Contains(s.Text(), "Use a whole number") {
		t.Error("an amount that is right in dollars keeps the error it had in yen")
	}
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Amount; *got != money.New(1250, "USD") {
		t.Errorf("$12.50 became %v", got)
	}
}

// An amount that was typed for one account is not one of the same number in the money of another account.
func TestAnAmountIsNotRelabelledForAnotherAccount(t *testing.T) {
	type entry struct {
		Account string
		Amount  *money.Money
	}
	saved := make(chan entry, 2) // saving has a goroutine of its own
	codes := map[string]string{"checking": "USD", "savings": "USD", "berlin": "EUR", "tokyo": "JPY"}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[entry]{
			Close: func() {}, Save: func(_ context.Context, e entry) (kernel.Receipt, error) {
				saved <- e
				return kernel.Receipt{}, nil
			},
			Fields: func(m *validate.TypedForm[entry]) []widgets.FormField[entry] {
				return []widgets.FormField[entry]{
					design.TextInput(m, widgets.Field{Name: "account", Label: kit.Lit("Account")}, func(e entry) string { return e.Account }, func(e *entry, v string) { e.Account = v }),
					design.AccountAmountInput(m, widgets.Field{Name: "amount", Label: kit.Lit("Amount"), Required: true},
						func(e entry) *money.Money { return e.Amount }, func(e *entry, v *money.Money) { e.Amount = v }, func(e entry) string { return codes[e.Account] }),
				}
			},
		})
	})
	const why, whole = "This account keeps its money in €.", "Use a whole number"
	s.Fill("Account", "checking")
	s.Fill("Amount", "57.01")
	s.Fill("Account", "savings")
	if got := s.Field("Amount").Value(); got != "57.01" || strings.Contains(s.Text(), why) {
		t.Errorf("another account in dollars made it %q", got)
	}
	s.Fill("Account", "berlin")
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), why) })
	if got := s.Field("Amount").Value(); got != "" {
		t.Errorf("$57.01 became €%s", got)
	}
	s.Fill("Account", "tokyo")
	s.Fill("Amount", "10.50")
	s.Field("Amount").Change("10.50") // the field is left
	s.WaitFor("what is wrong with it in yen", func() bool { return strings.Contains(s.Text(), whole) })
	s.Fill("Account", "berlin")
	s.WaitFor("the reason instead", func() bool { return strings.Contains(s.Text(), why) && !strings.Contains(s.Text(), whole) })
	s.Press("button", "Save changes")
	s.Fill("Amount", "52.60")
	if strings.Contains(s.Text(), why) {
		t.Error("the reason stays after an amount is typed")
	}
	s.Press("button", "Save changes")
	s.WaitFor("it to be saved", func() bool { return len(saved) > 0 })
	if got := <-saved; *got.Amount != money.New(5260, "EUR") || len(saved) != 0 {
		t.Errorf("saved %v, and %d more", got.Amount, len(saved))
	}
}

// A refused field that is folded away has to come into view, and get the caret.
func TestFoldOpensForWhatMatters(t *testing.T) {
	store := &saver{errs: []error{refusal("limit")}}
	s := edit(t, store, record{Currency: "USD"})
	folded := func() bool { v, _ := s.Find("button", "More choices").Attr("aria-expanded"); return v == "false" }
	if !folded() || len(s.QueryAll(`[inputmode="numeric"]`)) != 0 {
		t.Fatal("the fold starts open although nothing in it is filled in")
	}
	s.Press("button", "Save")
	s.WaitFor("the fold to open", func() bool { return !folded() })
	s.WaitFor("the refused field", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.WaitFor("the caret", func() bool { id, _ := s.Field("Limit").Attr("id"); return s.FocusedID() == id })
	s.Fill("Limit", "1,5,0")
	s.Press("button", "More choices")
	if folded() {
		t.Error("an amount that cannot be read was hidden")
	}
	s.Fill("Limit", "15")
	s.Press("button", "More choices")
	if !folded() {
		t.Error("the fold does not close")
	}
}

// The kernel may refuse one day because of another. Changing the other one must be enough.
func TestRefusalEndsWithAnyChange(t *testing.T) {
	store := &saver{errs: []error{refusal("amount")}}
	s := edit(t, store, record{Currency: "USD", Name: "A"})
	s.Press("button", "Save")
	s.WaitFor("the refused field", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Name", "B")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
}

func TestRefusedNumbersAreExplainedOnLeaving(t *testing.T) {
	s := edit(t, &saver{}, record{Currency: "USD"})
	s.Fill("Amount", "12.34,50")
	s.Field("Amount").Change(s.Field("Amount").Value())
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "This could be more than one number") })
	s.Fill("Amount", "1234.5")
	s.Field("Amount").Change(s.Field("Amount").Value())
	s.WaitFor("the amount in full", func() bool { return s.Field("Amount").Value() == "1,234.50" })
}

// Nothing with a comma is saved before the field has said how it reads it.
func TestAFieldSaysHowItReadsAComma(t *testing.T) {
	store := &saver{}
	s := edit(t, store, record{Currency: "USD"})
	s.Fill("Amount", "1,250")
	s.WaitFor("the amount", func() bool { return s.Field("Amount").Value() == "1,250" })
	if strings.Contains(s.Text(), "Read as") {
		t.Error("an amount as the app writes it needs no word")
	}
	s.Fill("Amount", "12,50")
	s.WaitFor("how it is read", func() bool { return strings.Contains(s.Text(), "Read as 12.50") })
	s.Field("Amount").Change("12,50")
	s.WaitFor("the amount as the app writes it", func() bool { return s.Field("Amount").Value() == "12.50" })
	s.WaitFor("the word to go", func() bool { return !strings.Contains(s.Text(), "Read as") })
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
}

func TestPickInputDependsOnTheForm(t *testing.T) {
	store := &saver{}
	s := edit(t, store, record{Currency: "USD", Kind: "cash", Bank: "first cash"})
	s.WaitFor("the chosen bank", func() bool { return s.Field("Bank").Value() == "First cash" })
	s.Field("Kind").Change("loan")
	found := func() []string {
		var texts []string
		for _, option := range s.QueryAll(`[role="option"]`) {
			texts = append(texts, option.Text())
		}
		return texts
	}
	s.User.Press(s.Field("Bank"), "ArrowDown")
	s.WaitFor("the banks for loans", func() bool { return slices.Contains(found(), "Second loan") })
	s.Fill("Bank", "sec")
	s.WaitFor("the one that matches", func() bool { return slices.Equal(found(), []string{"Second loan"}) })
	s.User.Click(s.QueryAll(`[role="option"]`)[0])
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Bank; got != "second loan" {
		t.Errorf("saved %q", got)
	}
}

func TestPickInputTakesOtherWords(t *testing.T) {
	store := &saver{}
	s := edit(t, store, record{Currency: "USD", Kind: "cash"})
	// The banks arrive while the page runs on, and draw the field anew. A browser does that between
	// two events, but a test can hold the old field in its hands and type into nothing.
	s.User.Press(s.Field("Bank"), "ArrowDown")
	s.WaitFor("the banks", func() bool { return len(s.QueryAll(`[role="option"]`)) == 2 })
	for _, letter := range "Harbor Credit Union" {
		s.User.Type(s.Field("Bank"), string(letter)) // the field is drawn anew as fewer banks match
	}
	s.User.Press(s.Field("Bank"), "Enter")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Bank; got != "Harbor Credit Union" {
		t.Errorf("saved %q", got)
	}
}

func TestListInputManyUsesComboboxAndChips(t *testing.T) {
	store := &saver{}
	choices := options("Alpha", "Bravo", "Charlie", "Delta", "Echo")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				return []widgets.FormField[record]{
					design.ListInput(m, field("tags", "Tags"), func(r record) []string { return r.Tags }, func(r *record, v []string) { r.Tags = v }, choices),
				}
			},
			Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
		})
	})
	if strings.Contains(s.Text(), "Clear all") {
		t.Fatal("Clear all should be hidden when nothing is chosen")
	}
	box := s.Find("combobox", "Tags")
	s.User.Press(box, "ArrowDown")
	s.WaitFor("options open", func() bool { return len(s.QueryAll(`[role="option"]`)) == len(choices) })
	s.Fill("Tags", "brav")
	s.WaitFor("filtered option", func() bool { return len(s.QueryAll(`[role="option"]`)) == 1 })
	s.User.Click(s.QueryAll(`[role="option"]`)[0])
	s.WaitFor("chip added", func() bool { return strings.Contains(s.Text(), "Bravo") && strings.Contains(s.Text(), "Clear all") })
	s.User.Press(s.Find("combobox", "Tags"), "ArrowDown")
	s.WaitFor("remaining options exclude chosen", func() bool {
		for _, opt := range s.QueryAll(`[role="option"]`) {
			if strings.Contains(opt.Text(), "Bravo") {
				return false
			}
		}
		return len(s.QueryAll(`[role="option"]`)) == len(choices)-1
	})
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Tags; !slices.Equal(got, []string{"bravo"}) {
		t.Errorf("saved tags %v, want [bravo]", got)
	}
}

func TestNumberInputNeverLeaksErrUnread(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Start: record{Currency: "USD"},
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				return []widgets.FormField[record]{
					design.AmountInput(m, field("amount", "Amount"), func(r record) *money.Money { return r.Amount }, func(r *record, v *money.Money) { r.Amount = v }, currencyOf),
				}
			},
		})
	})
	s.Fill("Amount", "abc")
	s.WaitFor("localized error shown", func() bool {
		return strings.Contains(s.Text(), "Type a number")
	})
	if strings.Contains(s.Text(), "the number cannot be read") {
		t.Fatalf("raw errUnread leaked into UI: %q", s.Text())
	}
}

func TestAChoiceThatAlwaysHasAValueOffersNoEmptyLine(t *testing.T) {
	same := func(a, b record) bool { return reflect.DeepEqual(a, b) }
	chosen := func(names ...string) widgets.Field {
		m := validate.NewTypedFormEqual(context.Background(), record{Kind: "cash"}, same)
		return design.ChosenInput(m, field("kind", "Kind"), func(r record) string { return r.Kind }, func(r *record, v string) { r.Kind = v }, options(names...)).Field
	}
	if few := chosen("Cash", "Card", "Loan", "Car"); few.Kind != widgets.FieldRadio || len(few.Options) != 4 {
		t.Errorf("four choices are no buttons: %v with %d options", few.Kind, len(few.Options))
	}
	if many := chosen("Cash", "Card", "Loan", "Car", "House"); many.Kind != widgets.FieldSelect || len(many.Options) != 5 || !many.Placeholder.Zero() {
		t.Errorf("five choices are no list without an empty line: %v with %d options", many.Kind, len(many.Options))
	}
}

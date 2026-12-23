// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type part struct {
	Name   string
	Amount *money.Money
}

type purchase struct{ Parts []part }

func usd(part) string { return "USD" }

func purchaseFields(o design.EntriesOpts[part]) func(*validate.TypedForm[purchase]) []widgets.FormField[purchase] {
	return func(m *validate.TypedForm[purchase]) []widgets.FormField[purchase] {
		return []widgets.FormField[purchase]{design.EntriesInput(m, field("parts", "Parts"),
			func(p purchase) []part { return p.Parts }, func(p *purchase, parts []part) { p.Parts = parts }, func() part { return part{} },
			func(m *validate.TypedForm[part]) []widgets.FormField[part] {
				name := field("name", "For")
				name.Required = true
				return []widgets.FormField[part]{
					design.TextInput(m, name, func(p part) string { return p.Name }, func(p *part, v string) { p.Name = v }),
					design.AmountInput(m, field("amount", "Amount"), func(p part) *money.Money { return p.Amount }, func(p *part, v *money.Money) { p.Amount = v }, usd),
				}
			}, o)}
	}
}

// inputs returns the text fields on the screen, in order: name, amount, name, amount.
func inputs(s *webuitest.Screen) []*testkit.TestEl {
	return slices.DeleteFunc(s.QueryAll("input"), func(e *testkit.TestEl) bool {
		kind, _ := e.Attr("type")
		return kind != "" && kind != "text"
	})
}

func TestEntriesInput(t *testing.T) {
	saved := make(chan purchase, 1)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[purchase]{
			Initial: purchase{Parts: []part{{"Food", new(money.New(4000, "USD"))}}}, SaveLabel: kit.Lit("Save"),
			Fields: purchaseFields(design.EntriesOpts[part]{Add: kit.Lit("Add a part"), Max: 2, Min: 1, Status: func(_ context.Context, parts []part) string {
				return "Parts so far: " + strconv.Itoa(len(parts))
			}}),
			Save: func(_ context.Context, p purchase) (kernel.Receipt, error) { saved <- p; return kernel.Receipt{}, nil },
		})
	})
	s.WaitFor("the first line", func() bool { return strings.Contains(s.Text(), "Parts so far: 1") && len(inputs(s)) == 2 })
	s.Press("button", "Add a part")
	s.WaitFor("the second line", func() bool { return strings.Contains(s.Text(), "Parts so far: 2") && len(inputs(s)) == 4 })
	if strings.Contains(s.Text(), "Add a part") {
		t.Error("it offers a third line")
	}
	s.User.Type(inputs(s)[3], "2.50")
	s.Press("button", "Save")
	s.WaitFor("what is wrong", func() bool { return strings.Contains(s.Text(), "One of the lines needs a look") })
	if !strings.Contains(s.Text(), "required") {
		t.Errorf("the empty name is not marked:\n%s", s.Text())
	}
	s.User.Type(inputs(s)[2], "Soap")
	s.Press("button", "Save")
	want := purchase{Parts: []part{{"Food", new(money.New(4000, "USD"))}, {"Soap", new(money.New(250, "USD"))}}}
	if got := <-saved; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestEntriesInputRemovesTheRightLine(t *testing.T) {
	saved := make(chan purchase, 1)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[purchase]{
			Initial: purchase{Parts: []part{{Name: "One"}, {Name: "Two"}, {Name: "Three"}}}, SaveLabel: kit.Lit("Save"),
			Fields: purchaseFields(design.EntriesOpts[part]{}),
			Save:   func(_ context.Context, p purchase) (kernel.Receipt, error) { saved <- p; return kernel.Receipt{}, nil },
		})
	})
	s.WaitFor("three lines", func() bool { return len(inputs(s)) == 6 })
	s.QueryAll(`button[aria-label="Remove line"]`)[1].Click()
	s.WaitFor("two lines", func() bool { return len(inputs(s)) == 4 })
	s.Press("button", "Save")
	if got := <-saved; len(got.Parts) != 2 || got.Parts[0].Name != "One" || got.Parts[1].Name != "Three" {
		t.Errorf("saved %+v", got)
	}
}

// button returns the button of a line by its name, or nil.
func button(s *webuitest.Screen, name string) *testkit.TestEl {
	if all := s.QueryAll(`button[aria-label="` + name + `"]`); len(all) == 1 {
		return all[0]
	}
	return nil
}

func TestEntriesInputMovesLines(t *testing.T) {
	saved := make(chan purchase, 1)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[purchase]{
			Initial: purchase{Parts: []part{{Name: "One"}, {Name: "Two"}, {Name: "Three"}}}, SaveLabel: kit.Lit("Save"),
			Fields: purchaseFields(design.EntriesOpts[part]{
				Add: kit.Lit("Add a part"), Move: true, Place: func(lines []part) int { return len(lines) - 1 },
			}),
			Save: func(_ context.Context, p purchase) (kernel.Receipt, error) { saved <- p; return kernel.Receipt{}, nil },
		})
	})
	s.WaitFor("three lines", func() bool { return len(inputs(s)) == 6 })
	for name, off := range map[string]bool{"Move line 1 up": true, "Move line 1 down": false, "Move line 3 up": false, "Move line 3 down": true} {
		if _, disabled := button(s, name).Attr("disabled"); disabled != off {
			t.Errorf("%s: disabled is %v", name, disabled)
		}
	}
	s.User.Clear(inputs(s)[4])
	s.User.Type(inputs(s)[4], "Third")
	button(s, "Move line 3 up").Click()
	s.WaitFor("the third line second", func() bool { return inputs(s)[2].Value() == "Third" })
	s.WaitFor("the focus on the same button", func() bool { return focused(s) == "Move line 2 up" })
	button(s, "Move line 2 up").Click()
	s.WaitFor("the third line first", func() bool { return inputs(s)[0].Value() == "Third" })
	s.WaitFor("the focus on the button that still leads somewhere", func() bool { return focused(s) == "Move line 1 down" })
	s.Press("button", "Add a part")
	s.WaitFor("a line before the last", func() bool { return len(inputs(s)) == 8 && inputs(s)[4].Value() == "" })
	s.User.Type(inputs(s)[4], "New")
	s.Press("button", "Save")
	got := <-saved
	var names []string
	for _, part := range got.Parts {
		names = append(names, part.Name)
	}
	if want := []string{"Third", "One", "New", "Two"}; !reflect.DeepEqual(names, want) {
		t.Errorf("saved %v, want %v", names, want)
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// banks is what the books say in these tests: the record and the banks there are.
type banks struct {
	of    record
	names []string
}

// following opens a form that follows the books.
func following(t *testing.T, books *rx.Signal[banks], store *saver) *webuitest.Screen {
	t.Helper()
	return draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now banks) h.Node {
			return h.If(rx.Const(true), func(ctx context.Context) h.Node { // as in a drawer with steps
				return design.Editor(ctx, design.EditorOpts[record]{
					Initial: now.of, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
					Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
						return []widgets.FormField[record]{
							design.TextInput(m, field("name", "Name"), func(r record) string { return r.Name }, func(r *record, v string) { r.Name = v }),
							design.PickInput(m, field("bank", "Account"), func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
								func(context.Context, record) ([]kit.Option, error) {
									out := make([]kit.Option, len(now.names))
									for i, name := range now.names {
										out[i] = kit.Option{Value: strings.Fields(name)[0], Label: kit.Lit(name)}
									}
									return out, nil
								}),
						}
					},
				})
			})
		})
	})
}

// Words that fit nothing are kept as well when the form is drawn again.
func TestWordsThatFitNothingStayWhenTheBooksChange(t *testing.T) {
	books := rx.NewEqual(banks{of: record{Name: "Rent", Bank: "Joint"}, names: []string{"Joint", "Maya"}}, nil)
	s := following(t, books, &saver{})
	s.Fill("Account", "Vacation")
	s.User.Tab()
	s.WaitFor("what is wrong", func() bool { return strings.Contains(s.Text(), "Nothing here is called “Vacation”") })
	time.Sleep(500 * time.Millisecond)
	for _, name := range []string{"Rent Two", "Rent Three"} {
		books.Set(banks{of: record{Name: name, Bank: "Joint"}, names: []string{"Joint " + name, "Maya"}})
		s.WaitFor("the new name", func() bool { return s.Field("Name").Value() == name })
		time.Sleep(300 * time.Millisecond)
		s.Flush()
		if got := s.Field("Account").Value(); got != "Vacation" || !strings.Contains(s.Text(), "Nothing here is called “Vacation”") {
			t.Errorf("after %s the field has %q, and the form says %q", name, got, s.Text())
		}
	}
}

// lines is what the books say of something with lines, and the categories there are.
type lines struct {
	of    division
	names []string
}

type division struct {
	Name  string
	Lines []portion
}

type portion struct{ Category, Note string }

// Words that a line could not take stay in it, beside what the line did take.
func TestWordsInALineStayWhenTheBooksChange(t *testing.T) {
	start := func(name string) lines {
		return lines{of: division{Name: name, Lines: []portion{{Category: "Food", Note: "half"}, {Category: "Fun", Note: "half"}}}, names: []string{"Food", "Fun"}}
	}
	books := rx.NewEqual(start("Market"), nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now lines) h.Node {
			return design.Editor(ctx, design.EditorOpts[division]{
				Initial: now.of, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: func() {},
				Save: func(context.Context, division) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
				Fields: func(m *validate.TypedForm[division]) []widgets.FormField[division] {
					line := func(m *validate.TypedForm[portion]) []widgets.FormField[portion] {
						return []widgets.FormField[portion]{
							design.PickInput(m, field("category", "Category"), func(p portion) string { return p.Category }, func(p *portion, v string) { p.Category = v },
								func(context.Context, portion) ([]kit.Option, error) { return options(now.names...), nil }),
							design.TextInput(m, field("note", "Note"), func(p portion) string { return p.Note }, func(p *portion, v string) { p.Note = v }),
						}
					}
					return []widgets.FormField[division]{
						design.TextInput(m, field("name", "Name"), func(d division) string { return d.Name }, func(d *division, v string) { d.Name = v }),
						design.EntriesInput(m, field("lines", "Part"), func(d division) []portion { return d.Lines }, func(d *division, v []portion) { d.Lines = v }, func() portion { return portion{} }, line),
					}
				},
			})
		})
	})
	s.Fill("Category", "Vacation")
	s.User.Tab()
	s.WaitFor("what is wrong", func() bool { return strings.Contains(s.Text(), "Nothing here is called “Vacation”") })
	time.Sleep(500 * time.Millisecond)
	for _, name := range []string{"Market Two", "Market Three"} {
		books.Set(start(name))
		s.WaitFor("the new name", func() bool { return s.Field("Name").Value() == name })
		if got := s.Field("Category").Value() + ", " + s.Field("Note").Value(); got != "Vacation, half" {
			t.Errorf("after %s the line has %q", name, got)
		}
	}
}

// An answer can be an interface that holds nothing, as the reason why there is nothing to show.
func TestAnewDrawsAnAnswerOfNothing(t *testing.T) {
	why := rx.New[error](nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, why.Get, design.StillThere, func(_ context.Context, now error) h.Node {
			if now == nil {
				return h.P(h.Text(rx.Const("all is there")))
			}
			return h.P(h.Text(rx.Const(now.Error())))
		})
	})
	for _, step := range []struct {
		why  error
		want string
	}{{errors.New("gone"), "gone"}, {nil, "all is there"}} {
		why.Set(step.why)
		s.WaitFor(step.want, func() bool { return strings.Contains(s.Text(), step.want) })
	}
}

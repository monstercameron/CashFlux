// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type merge = categories.Merge

// merging moves everything from one category to another, and deletes the first. Which one goes is
// known, unless the drawer was opened from the menu of the page.
func (p *page) merging(ctx context.Context, open record) h.Node {
	from := open.details
	text := kit.Msg("web.categories.merge.textAny")
	if from.ID != "" {
		text = kit.Msg("web.categories.merge.text", nameArg(from.Name))
	}
	into, taken := rx.New(""), rx.NewEqual[*categories.Choice](nil, nil)
	saved := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.categories.did.merge", design.Named("into", into.Get(t)))
	})
	initial := merge{FromID: from.ID, Stamp: from.Stamp, Into: categories.MergeTarget{ID: open.panel.into}, NewID: kernel.NewID()}
	live := rx.NewEqual(initial, func(a, b merge) bool { return a == b })
	var refused merge
	var mergedID, mergedFrom string
	save := func(ctx context.Context, m merge) (kernel.Receipt, error) {
		merged, err := p.area.Merge(ctx, m)
		into.Set(merged.Name)
		if err == nil {
			mergedID, mergedFrom = merged.ID, m.FromID
		}
		var inUse *categories.NameInUseError
		if errors.As(err, &inUse) {
			refused = m
			taken.Set(&inUse.By)
		} else {
			taken.Set(nil)
		}
		return merged.Receipt, err
	}
	done := func() {
		target, gone := mergedID, mergedFrom
		mergedID, mergedFrom = "", ""
		p.finishMerge(target, gone)
	}
	var drafts []*validate.TypedForm[merge] // Editor asks for the fields of drafts nobody sees as well
	form := func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[merge]{
			Initial: initial,
			Fields: func(m *validate.TypedForm[merge]) []widgets.FormField[merge] {
				drafts = append(drafts, m)
				fields := []widgets.FormField[merge]{p.intoField(m, open.choices)}
				if from.ID == "" {
					fields = append([]widgets.FormField[merge]{fromField(ctx, m, open.choices)}, fields...)
				}
				return fields
			},
			Shown: func(m *validate.TypedForm[merge], _ []widgets.FormField[merge]) {
				rx.WatchSync(ctx, func(t *rx.Track) { live.Set(m.Value(t)) })
			},
			Says: func(ctx context.Context, m merge) ([]design.Sentence, error) {
				return p.saysMerge(ctx, m, open.choices)
			},
			Close:     done,
			Save:      save,
			SaveLabel: kit.Fn(func(t *rx.Track) string { return mergeSaveLabel(ctx, live.Get(t), open.choices) }),
			Saved:     saved,
		})
	}
	instead := p.mergeInstead(taken, func() merge { return refused }, func() []*validate.TypedForm[merge] { return drafts }, initial, save, saved, done)
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return explained(ctx, text, form) }, instead,
	}})
}

func (p *page) mergeInstead(taken *rx.Signal[*categories.Choice], refused func() merge, drafts func() []*validate.TypedForm[merge], initial merge, save func(context.Context, merge) (kernel.Receipt, error), saved kit.Text, done func()) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return h.Key(taken.Get, func(ctx context.Context, by *categories.Choice) h.Node {
			if by == nil {
				return h.Fragment()
			}
			return p.offer(ctx, *by, func() {
				m := refused()
				m.Into = categories.MergeTarget{ID: by.ID}
				p.do.Run(design.RunOpts{
					Do:   func(ctx context.Context) (kernel.Receipt, error) { return save(ctx, m) },
					Done: saved,
					Then: func(kernel.Receipt) {
						for _, draft := range drafts() {
							// Or the page asks whether to give the form up. Reset would never return.
							draft.Store().Set(initial)
						}
						done()
					},
				})
			})
		})
	}
}

func mergeSaveLabel(ctx context.Context, m merge, all []categories.Choice) string {
	if target, ok := find(all, m.Into.ID); ok {
		return i18n.T(ctx, "web.categories.merge.saveInto", design.Named("target", target.Name))
	}
	if name := strings.TrimSpace(m.Into.NewName); name != "" {
		return i18n.T(ctx, "web.categories.merge.saveNew", design.Named("name", name))
	}
	return i18n.T(ctx, "web.categories.merge.save")
}

func fromNameOf(m merge, found categories.Effects, all []categories.Choice) string {
	if found.From != "" {
		return found.From
	}
	if choice, ok := find(all, m.FromID); ok {
		return choice.Name
	}
	return ""
}

func (p *page) finishMerge(target, gone string) {
	if target == "" {
		p.close()
		return
	}
	now, _ := p.data.Get(rx.Untracked())
	openIDs := slices.DeleteFunc(ancestorsOf(now, target), func(id string) bool { return id == gone })
	p.focusRow(target)
	p.leaveAndUnfold(openIDs)
}

// saysMerge is what a merge changes besides the two categories, in the order listed in the design.
func (p *page) saysMerge(ctx context.Context, m merge, all []categories.Choice) ([]design.Sentence, error) {
	found, err := p.area.TryMerge(ctx, m)
	if err != nil {
		return nil, err
	}
	var out []design.Sentence
	if strings.TrimSpace(m.Into.NewName) != "" {
		if fromName := fromNameOf(m, found, all); fromName != "" {
			out = append(out, design.Say("web.categories.merge.newHint", design.Word("name", fromName)))
		}
	}
	hasWarnings := len(found.Double) > 0 || len(found.Earlier) > 0 ||
		len(found.Tax.Missing) > 0 || found.Tax.Adds != nil || found.Tax.Drops != nil
	if found.Nothing && !hasWarnings {
		return append(out, design.Say("web.categories.merge.nothing", design.Word("name", found.From))), nil
	}
	into := design.Word("into", found.Into)
	if found.Transactions > 0 {
		out = append(out, design.SayCount("web.categories.merge.moves", found.Transactions))
	}
	if len(found.Budgets) > 0 {
		out = append(out, design.SayCount("web.categories.merge.budgets", len(found.Budgets), design.Word("names", design.Listed(ctx, found.Budgets)), into))
	}
	if found.Rules > 0 {
		out = append(out, design.SayCount("web.categories.merge.rules", found.Rules, into))
	}
	if len(found.Children) > 0 {
		out = append(out, design.SayCount("web.categories.merge.children", len(found.Children), design.Word("names", design.Listed(ctx, found.Children)), into))
	}
	if len(found.Others) > 0 {
		names := make([]string, len(found.Others))
		for i, use := range found.Others {
			names[i] = useLabel(ctx, use)
		}
		out = append(out, design.SayCount("web.categories.merge.others", len(found.Others), design.Word("names", design.Listed(ctx, names))))
	}
	out = append(out, saysDouble(ctx, found.Double)...)
	out = append(out, saysEarlier(ctx, found.Earlier)...)
	out = append(out, saysTax(ctx, found.Tax)...)
	if len(found.Twins) > 0 {
		out = append(out, design.SayCount("web.categories.merge.twins", len(found.Twins), design.Word("names", design.Listed(ctx, found.Twins))))
	}
	if found.TakesPlace {
		out = append(out, design.Say("web.categories.merge.place", into, design.Word("name", found.From)))
	}
	return out, nil
}

func useLabel(ctx context.Context, use categories.Use) string {
	place := i18n.T(ctx, "web.categories.use."+string(use.Kind))
	if use.Name == "" {
		return place
	}
	return i18n.T(ctx, "web.categories.missing.named", design.Named("place", place), design.Named("name", use.Name))
}

func saysDouble(ctx context.Context, budgets []string) []design.Sentence {
	if len(budgets) == 0 {
		return nil
	}
	return []design.Sentence{design.Say("web.categories.merge.double", design.Word("budgets", strings.Join(budgets, i18n.T(ctx, "web.categories.sep"))))}
}

func saysEarlier(ctx context.Context, list []categories.EarlierBudget) []design.Sentence {
	var out []design.Sentence
	for _, e := range list {
		month := design.Word("month", design.Month(e.Month))
		name := design.Word("budget", e.Name)
		if len(e.Missing) > 0 {
			out = append(out, design.Say("web.categories.earlier.changeUnknown", name, month, design.Word("currencies", design.Listed(ctx, e.Missing))))
			continue
		}
		out = append(out, design.Say("web.categories.earlier.change", name, month,
			design.Word("before", design.AmountText(e.Before)),
			design.Word("after", design.AmountText(e.After))))
	}
	return out
}

func saysTax(ctx context.Context, shift categories.TaxShift) []design.Sentence {
	switch {
	case len(shift.Missing) > 0:
		return []design.Sentence{design.Say("web.categories.merge.tax", design.Word("currencies", design.Listed(ctx, shift.Missing)))}
	case shift.Adds != nil:
		return []design.Sentence{design.Say("web.categories.merge.taxMore", design.Word("amount", design.AmountText(*shift.Adds)))}
	case shift.Drops != nil:
		return []design.Sentence{design.Say("web.categories.merge.taxLess", design.Word("amount", design.AmountText(*shift.Drops)))}
	}
	return nil
}

// offer is the way out when a new category would have the name of one there is.
func (p *page) offer(ctx context.Context, by categories.Choice, use func()) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Text:    kit.Msg("web.categories.merge.taken", nameArg(placed(ctx, by))),
		Actions: []widgets.Action{{ID: "instead", Label: kit.Msg("web.categories.merge.instead", nameArg(by.Name)), Variant: kit.Secondary, OnClick: use}},
	})
}

func find(all []categories.Choice, id string) (categories.Choice, bool) {
	i := slices.IndexFunc(all, func(c categories.Choice) bool { return c.ID == id })
	if i < 0 {
		return categories.Choice{}, false
	}
	return all[i], true
}

func fromField(ctx context.Context, m *validate.TypedForm[merge], all []categories.Choice) widgets.FormField[merge] {
	options := asOptions(ctx, all)
	return design.PickInput(m, widgets.Field{Name: "from", Label: kit.Msg("web.categories.merge.from"), Required: true},
		func(m merge) string { return m.FromID },
		func(m *merge, id string) {
			from, _ := find(all, id)
			// What takes over is chosen from those of the same kind.
			m.FromID, m.Stamp, m.Into = id, from.Stamp, categories.MergeTarget{}
		},
		func(context.Context, merge) ([]kit.Option, error) { return options, nil })
}

// intoField takes a category there is, or words for a new one.
func (p *page) intoField(m *validate.TypedForm[merge], all []categories.Choice) widgets.FormField[merge] {
	return design.PickInput(m, widgets.Field{Name: "into", Label: kit.Msg("web.categories.merge.into"), Help: kit.Msg("web.categories.merge.intoHelp"), Required: true},
		func(m merge) string { return cmp.Or(m.Into.ID, m.Into.NewName) },
		func(m *merge, v string) {
			if _, known := find(all, v); known {
				m.Into = categories.MergeTarget{ID: v}
			} else {
				m.Into = categories.MergeTarget{NewName: v}
			}
		},
		func(ctx context.Context, m merge) ([]kit.Option, error) {
			return p.choices(ctx, categories.Ask{For: categories.Into, ID: m.FromID})
		}, design.Free)
}

// cleared are the unused categories to delete.
type cleared struct{ IDs []string }

func (p *page) clearing(ctx context.Context, unused []categories.Choice) h.Node {
	return explained(ctx, kit.Msg("web.categories.unused.text"), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[cleared]{
			Fields: func(m *validate.TypedForm[cleared]) []widgets.FormField[cleared] {
				return []widgets.FormField[cleared]{design.ListInput(m, widgets.Field{
					Name: "ids", Label: kit.Msg("web.categories.unused.list"),
					Validate: func(value string, _ func(string) string) kit.Text {
						if strings.TrimSpace(value) == "" {
							return kit.Msg("web.categories.unused.pick")
						}
						return kit.Text{}
					},
				},
					func(c cleared) []string { return c.IDs }, func(c *cleared, v []string) { c.IDs = v }, asOptions(ctx, unused))}
			},
			Close:     p.close,
			Save:      func(ctx context.Context, c cleared) (kernel.Receipt, error) { return p.area.RemoveUnused(ctx, c.IDs) },
			SaveLabel: kit.Msg("web.categories.unused.save"), Saved: kit.Msg("web.categories.did.unused"),
		})
	})
}

// explained puts a sentence above a form.
func explained(ctx context.Context, text kit.Text, form func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(ds.Prose, text.Node(ctx)) }, form,
	}})
}

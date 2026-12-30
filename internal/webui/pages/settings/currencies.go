// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section, besides that of a currency.
const (
	baseDrawer   = "base"
	lookupDrawer = "lookup"
	// assumedDrawer asks about older amounts that do not say their currency.
	assumedDrawer = "amounts"
)

func (p *page) currencies(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Currencies)
	add := widgets.Action{ID: "add", Label: kit.Msg("web.settings.rate.add"), OnClick: p.open(design.OpenNew)}
	top := section{
		viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit },
		main:     &add, mainWhen: design.Field(data, func(c settings.Currencies) bool { return c.CanEdit }),
		opening: func(t *rx.Track) *design.Opening {
			if now, _ := data.Get(t); !now.CanLookUp {
				return nil
			}
			return &design.Opening{Links: []widgets.Action{{ID: "lookup", Label: kit.Msg("web.settings.lookup"), OnClick: p.open(lookupDrawer)}}}
		},
	}
	return h.Fragment(
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Currencies]{Data: data, Lines: 5, View: p.rates})),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			switch id {
			case design.OpenNew:
				return kit.Msg("web.settings.rate.add")
			case baseDrawer:
				return kit.Msg("web.settings.base.title")
			case lookupDrawer:
				return kit.Msg("web.settings.lookup")
			case assumedDrawer:
				return kit.Msg("web.settings.assumed.title")
			}
			return namedText(ctx, id)
		}, func(id string, a, b settings.Currencies) bool {
			return a.CanEdit == b.CanEdit && (id == lookupDrawer || id == assumedDrawer || design.Same(a, b))
		}, func(ctx context.Context, now settings.Currencies, id string, close func()) h.Node {
			switch {
			case !now.CanEdit:
				return viewOnlyDrawer(ctx, close)
			case id == baseDrawer:
				return p.changeBase(ctx, now, close)
			case id == lookupDrawer:
				return p.lookup(ctx, close)
			case id == assumedDrawer:
				return p.nameAssumed(ctx, close)
			default:
				return p.rateForm(ctx, now, id, close)
			}
		}),
	)
}

// namedText is named as a reactive text that follows live language changes.
func namedText(ctx context.Context, code string) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		design.Tongue(ctx)(t)
		return named(ctx, code)
	})
}

// named is a currency as people know it: "Euro (EUR)".
func named(ctx context.Context, code string) string { return design.CurrencyName(ctx, code) }

func (p *page) rates(ctx context.Context, now rx.Getter[settings.Currencies]) h.Node {
	return h.Fragment(
		p.assumed(ctx, func(t *rx.Track) bool { return now(t).CanEdit }),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.base"), Rows: func(t *rx.Track) []design.Row {
			row := design.Row{ID: baseDrawer, Title: i18n.T(ctx, "web.settings.base"), Detail: named(ctx, now(t).Base)}
			if now(t).CanEdit {
				row.Actions = []widgets.Action{button("base-change", "web.settings.change", p.open(baseDrawer))}
			}
			return []design.Row{row}
		}}),
		h.If(func(t *rx.Track) bool { return len(now(t).Rates) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label: kit.Msg("web.settings.rates"), Title: kit.Msg("web.settings.rates"), Rows: func(t *rx.Track) []design.Row {
					all := now(t)
					rows := make([]design.Row, len(all.Rates))
					for i, rate := range all.Rates {
						rows[i] = p.rateRow(ctx, rate, all)
					}
					return rows
				}})
		}),
	)
}

func (p *page) rateRow(ctx context.Context, rate settings.Rate, all settings.Currencies) design.Row {
	row := design.Row{ID: rate.Code, Title: named(ctx, rate.Code)}
	if all.CanEdit {
		row.Href = "?" + design.OpenKey + "=" + rate.Code
	}
	if rate.Worth == nil {
		row.Reading, row.Tone = i18n.T(ctx, "web.settings.rate.none"), design.Watch
		if rate.Accounts > 0 {
			row.Detail = message(ctx, "rate.uncounted", rate.Accounts)
		}
		if rate.Unread != "" {
			row.Note, row.NoteTone = i18n.T(ctx, "web.settings.rate.unread", i18n.Str("text", rate.Unread)), design.Watch
		}
		return row
	}
	row.Reading = design.ExchangeText(*rate.Worth) + " " + all.Base
	switch day := i18n.Str("day", design.Day(ctx, rate.Day, all.Today)); {
	case rate.Day.IsZero():
	case rate.Old:
		row.Note, row.NoteTone = i18n.T(ctx, "web.settings.rate.old", day), design.Watch
	default:
		row.Detail = i18n.T(ctx, "web.settings.rate.from", day)
	}
	return row
}

func (p *page) rateForm(ctx context.Context, now settings.Currencies, id string, close func()) h.Node {
	rate := settings.Rate{}
	if id != design.OpenNew {
		i := slices.IndexFunc(now.Rates, func(r settings.Rate) bool { return r.Code == id })
		if i < 0 {
			return design.Gone(ctx, close)
		}
		rate = now.Rates[i]
	}
	draft := settings.RateDraft{Code: rate.Code, Day: rate.Day}
	if rate.Worth != nil {
		draft.Worth = design.ExchangeText(*rate.Worth)
	}
	if draft.Day.IsZero() {
		draft.Day = now.Today
	}
	o := design.EditorOpts[settings.RateDraft]{
		Initial: draft, Stored: rate.Worth != nil, Close: close, SaveLabel: kit.Msg("web.settings.rate.save"), Saved: kit.Msg("web.settings.rate.saved"),
		Fields: func(model *validate.TypedForm[settings.RateDraft]) []widgets.FormField[settings.RateDraft] {
			return rateFields(model, now, rate.Code)
		},
		Save: func(ctx context.Context, draft settings.RateDraft) (kernel.Receipt, error) {
			stamp := rate.Stamp
			if i := slices.IndexFunc(now.Rates, func(r settings.Rate) bool { return r.Code == draft.Code }); i >= 0 {
				stamp = now.Rates[i].Stamp
			}
			return p.then(p.area.SetRate(ctx, settings.RateEdit{RateDraft: draft, Stamp: stamp}))
		},
		Says: func(ctx context.Context, draft settings.RateDraft) ([]design.Sentence, error) {
			effect, err := p.area.PreviewRate(ctx, draft)
			return rateSays(draft.Code, now.Base, effect), err
		},
	}
	if rate.Worth != nil || rate.Unread != "" {
		o.RemoveLabel, o.Removed = kit.Msg("web.settings.rate.remove"), kit.Msg("web.settings.rate.removed", i18n.Str("code", rate.Code))
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) {
			return p.then(p.area.RemoveRate(ctx, rate.Code, rate.Stamp))
		}
	}
	return design.Editor(ctx, o)
}

// rateSays is what a rate would do to the accounts in its currency, and the rate the other way round,
// where a slip shows.
func rateSays(code, base string, effect settings.RateEffect) []design.Sentence {
	out := []design.Sentence{design.Say("web.settings.rate.inverse", design.Word("base", base), design.Word("worth", design.ExchangeText(effect.Inverse)), design.Word("code", code))}
	if effect.Accounts > 0 {
		out = append(out, design.SayCount("web.settings.rate.effect", effect.Accounts,
			design.Word("held", design.AmountText(effect.Held)), design.Figure("counts", design.AmountText(effect.Counts), design.Plain)))
	}
	return out
}

// then makes the page read again when a command made no kernel commit (such as preview fakes or
// device-only updates). Real kernel writes already refresh once via design.Commits.Committed.
func (p *page) then(receipt kernel.Receipt, err error) (kernel.Receipt, error) {
	if err == nil && !receipt.Changed() {
		p.refresh()
	}
	return receipt, err
}

func rateFields(model *validate.TypedForm[settings.RateDraft], now settings.Currencies, code string) []widgets.FormField[settings.RateDraft] {
	var out []widgets.FormField[settings.RateDraft]
	if code == "" {
		out = append(out, design.PickInput(model, widgets.Field{Name: "code", Label: kit.Msg("web.settings.rate.code"), Required: true},
			func(d settings.RateDraft) string { return d.Code }, func(d *settings.RateDraft, v string) { d.Code = v },
			func(ctx context.Context, _ settings.RateDraft) ([]kit.Option, error) {
				return currencyOptions(ctx, now.Choices), nil
			}))
	}
	one := kit.Msg("web.settings.rate.worth", i18n.Str("code", code))
	if code == "" {
		one = kit.Msg("web.settings.rate.worth.new")
	}
	day := widgets.Field{Name: "day", Label: kit.Msg("web.settings.rate.day"), Required: true}
	if code != "" {
		day.Help = kit.Msg("web.settings.rate.day.help")
	}
	return append(out,
		design.TextInput(model, widgets.Field{Name: "worth", Label: one, Help: rateHelp(code, now.Base), Required: true},
			func(d settings.RateDraft) string { return d.Worth }, func(d *settings.RateDraft, v string) { d.Worth = v }),
		design.DayInput(model, day,
			func(d settings.RateDraft) time.Time { return d.Day }, func(d *settings.RateDraft, v time.Time) { d.Day = v }),
	)
}

// rateHelp says which currency a rate is in, with an example that fits: somebody whose main currency is the yen would
// take "such as 1.08" for a dollar the wrong way round. While the currency is still to be picked, the example names its own.
func rateHelp(code, base string) kit.Text {
	key, example := "web.settings.rate.in", code
	if code == "" {
		key, example = "web.settings.rate.in.new", "USD"
		if base == example {
			example = "EUR"
		}
	}
	worth, ok := currency.About(example, base)
	if !ok {
		return kit.Msg("web.settings.rate.in.plain", i18n.Str("base", base))
	}
	return kit.Msg(key, i18n.Str("base", base), i18n.Str("code", example), i18n.Str("worth", design.ExchangeText(worth)))
}

func currencyOptions(ctx context.Context, codes []string) []kit.Option {
	out := make([]kit.Option, len(codes))
	for i, code := range codes {
		out[i] = kit.Option{Value: code, Label: namedText(ctx, code)}
	}
	return out
}

// lookup asks the AI service for today's rates, after saying what is sent, and shows what came back.
func (p *page) lookup(ctx context.Context, close func()) h.Node {
	found := rx.NewEqual([]settings.Proposal(nil), never)
	chosen := rx.NewEqual(map[string]bool{}, never)
	return h.IfElse(func(t *rx.Track) bool { return len(found.Get(t)) == 0 }, func(ctx context.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Answer: rx.Const([]design.Sentence{design.Say("web.settings.lookup.sent")}),
			Main: &widgets.Action{ID: "ask", Label: kit.Msg("web.settings.lookup.do"), Busy: p.run.IsBusy, OnClick: func() {
				p.act(kit.Text{}, func(ctx context.Context) error {
					proposals, err := p.area.LookUp(ctx)
					ticked := map[string]bool{}
					for _, proposal := range proposals {
						ticked[proposal.Code] = !proposal.Far
					}
					chosen.Set(ticked)
					found.Set(proposals)
					return err
				}, nil)
			}},
		})
	}, func(ctx context.Context) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Main: &widgets.Action{ID: "save-rates", Label: kit.Msg("web.settings.lookup.save"), Busy: p.run.IsBusy, OnClick: func() {
				keep := slices.DeleteFunc(slices.Clone(found.Peek()), func(r settings.Proposal) bool { return !chosen.Peek()[r.Code] })
				p.do(kit.Msg("web.settings.lookup.saved"), func(ctx context.Context) (kernel.Receipt, error) {
					receipt, err := p.area.SaveProposals(ctx, keep)
					if err == nil {
						close()
					}
					return receipt, err
				})
			}},
			Sections: []design.Section{{Title: kit.Msg("web.settings.rates"), Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.rates"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					var rows []design.Row
					for _, proposal := range found.Get(t) {
						rows = append(rows, proposalRow(ctx, proposal, chosen.Get(t)[proposal.Code], func(done bool) {
							next := map[string]bool{}
							for code, on := range chosen.Peek() {
								next[code] = on
							}
							next[proposal.Code] = done
							chosen.Set(next)
						}))
					}
					return rows
				}})
			}}},
		})
	})
}

func proposalRow(ctx context.Context, proposal settings.Proposal, chosen bool, choose func(bool)) design.Row {
	row := design.Row{
		ID: proposal.Code, Title: named(ctx, proposal.Code), Reading: design.ExchangeText(proposal.Worth) + " " + proposal.Base,
		Tick: &design.Tick{Done: chosen, Label: i18n.T(ctx, "web.settings.lookup.take", i18n.Str("currency", named(ctx, proposal.Code))), Set: choose},
	}
	if proposal.Now != nil {
		row.Detail = i18n.T(ctx, "web.settings.lookup.now", i18n.Str("rate", design.ExchangeText(*proposal.Now)))
	}
	if proposal.Far {
		row.Note, row.NoteTone = i18n.T(ctx, "web.settings.lookup.far"), design.Watch
	}
	return row
}

// never makes a signal of a list or a map tell about every new one.
func never[T any](_, _ T) bool { return false }

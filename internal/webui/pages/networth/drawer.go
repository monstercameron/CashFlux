// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openCounts is the word for the drawer that says what the figures count. The other words are the
// reasons and the kinds of accounts; anything else is the id of an account.
const openCounts = "counts"

// links of a reason to the page that knows more about it. Investments counts only what is a member's own, so its
// link says nothing about whose.
var elsewhere = map[networth.StepKind]widgets.Action{
	networth.Market:   {ID: "investments", Label: kit.Msg("web.networth.investments"), Href: "/investments"},
	networth.Paid:     {ID: "debts", Label: kit.Msg("web.networth.debts"), Href: debtPage},
	networth.Borrowed: {ID: "debts", Label: kit.Msg("web.networth.debts"), Href: debtPage},
}

// debts leads to the plan for the debts, which is that of the whole household and says so in the view of a member.
func (w *worth) debts() widgets.Action {
	label := "web.networth.debts"
	if w.member(rx.Untracked()) != "" {
		label += ".household"
	}
	return widgets.Action{ID: "debts", Label: kit.Msg(label), Href: debtPage}
}

func isReason(word string) bool {
	return slices.Contains([]networth.StepKind{
		networth.Kept, networth.Market, networth.Paid, networth.Borrowed, networth.Values, networth.Rounding,
	}, networth.StepKind(word))
}

func isKind(word string) bool {
	return slices.Contains([]string{"cash", "locked", "invested", "property", "other", "cards", "loans"}, word)
}

func kindKey(kind string) string { return "web.networth.kind." + kind }

// drawer opens on what the address names, over the page, which keeps its place.
func (w *worth) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   rx.At(w.rc.Query, design.OpenKey),
		Ready: func(t *rx.Track) bool { return w.data.Ready(t) && w.part.Ready(t) },
		Close: func() { design.CloseDrawer(w.rc) },
		Title: func(word string) kit.Text {
			return kit.Fn(func(t *rx.Track) string { p, _ := w.data.Get(t); return drawerTitle(ctx, p, w.change(t), word) })
		},
		Body: func(ctx context.Context, word string, close func()) h.Node {
			page := design.Field(w.data, func(p networth.Page) networth.Page { return p })
			switch {
			case word == openCounts:
				return w.counts(ctx, page, close)
			case isReason(word):
				return h.Key(w.keptIn, func(ctx context.Context, kept string) h.Node {
					return w.reason(ctx, page, networth.StepKind(word), kept)
				})
			case isKind(word):
				return kind(ctx, page, word, close)
			}
			return w.account(ctx, page, word, close)
		},
	})
}

func drawerTitle(ctx context.Context, p networth.Page, c shownChange, word string) string {
	switch {
	case word == openCounts:
		return i18n.T(ctx, "web.networth.counts.title")
	case isReason(word):
		step := stepOf(c, networth.StepKind(word))
		return i18n.T(ctx, stepKey(step.Kind, step.Amount))
	case isKind(word):
		return i18n.T(ctx, kindKey(word))
	}
	if found, ok := find(p.Accounts, word); ok {
		return found.Name
	}
	return i18n.T(ctx, "web.networth.account")
}

// stepOf returns a reason, without an amount when it played no part.
func stepOf(c shownChange, kind networth.StepKind) networth.Step {
	for _, step := range c.Steps {
		if step.Kind == kind {
			return step
		}
	}
	return networth.Step{Kind: kind}
}

// keptIn is the address of the payments behind the money that was kept.
func (w *worth) keptIn(t *rx.Track) string { return transactions(w.change(t), w.shownIDs(t)...) }

// reason explains one step of the change and names the accounts behind it.
func (w *worth) reason(ctx context.Context, page rx.Getter[networth.Page], kind networth.StepKind, kept string) h.Node {
	step := func(t *rx.Track) networth.Step { return stepOf(w.change(t), kind) }
	var actions []widgets.Action
	if kind == networth.Kept {
		actions = append(actions, widgets.Action{ID: "transactions", Label: kit.Msg("web.networth.transactions"), Href: kept})
	} else if link, ok := elsewhere[kind]; ok {
		if link.Href == debtPage {
			link = w.debts()
		}
		actions = append(actions, link)
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			c := w.change(t)
			step := stepOf(c, kind)
			var out []design.Sentence
			if step.Amount.IsZero() {
				out = []design.Sentence{design.Say("web.networth.step.none")}
			} else {
				out = []design.Sentence{design.Say(stepKey(kind, step.Amount)+".says",
					design.Figure("amount", size(step.Amount), design.Plain)), c.time(ctx, page(t).Today)}
			}
			if len(c.Missing) > 0 {
				out = append(out, design.Say("web.networth.side.partial", currencies(ctx, c.Missing)))
			}
			return out
		},
		Actions: actions,
		Sections: []design.Section{{
			Title: kit.Msg("web.networth.accountList"),
			When:  func(t *rx.Track) bool { return len(step(t).Accounts) > 0 },
			Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.networth.accountList"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					var rows []design.Row
					for _, part := range step(t).Accounts {
						rows = append(rows, changeRow(part.AccountID, part.Name, part.Amount))
					}
					return rows
				}})
			},
		}},
	})
}

func partOf(side networth.Side, kind string) networth.Part {
	for _, part := range side.Parts {
		if string(part.Kind) == kind {
			return part
		}
	}
	return networth.Part{}
}

// kind lists the accounts of one kind. An overdrawn one is owed while the others are owned.
func kind(ctx context.Context, page rx.Getter[networth.Page], kind string, close func()) h.Node {
	own := func(t *rx.Track) networth.Part { return partOf(page(t).Own, kind) }
	owe := func(t *rx.Track) networth.Part { return partOf(page(t).Owe, kind) }
	section := func(title string, part rx.Getter[networth.Part]) design.Section {
		return design.Section{
			Title: kit.Msg(title), When: func(t *rx.Track) bool { return len(part(t).Accounts) > 0 },
			Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(title), Plain: true, Rows: func(t *rx.Track) []design.Row {
					var rows []design.Row
					for _, a := range part(t).Accounts {
						rows = append(rows, design.Row{ID: a.ID, Title: a.Name, Href: openAddress(a.ID), Detail: moved(ctx, page(t), a), Total: &kernel.Total{Amount: a.Worth}})
					}
					return rows
				}})
			},
		}
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			var out []design.Sentence
			say := func(key string, part networth.Part) {
				if len(part.Accounts) > 0 {
					out = append(out, design.Say(key, design.Figure("amount", whole(part.Amount), design.Plain), design.Word("percent", strconv.FormatInt(part.Percent, 10))))
				}
			}
			say("web.networth.kind.own", own(t))
			say("web.networth.kind.owe", owe(t))
			if out == nil {
				out = append(out, design.Say("web.networth.kind.none"))
			}
			return out
		},
		Sections: []design.Section{section("web.networth.own", own), section("web.networth.owe", owe)},
	})
}

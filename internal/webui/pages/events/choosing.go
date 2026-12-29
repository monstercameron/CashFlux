// SPDX-License-Identifier: MIT

package events

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shownAtFirst is how many payments each part of the list shows before "12 more". A kitchen of many
// weeks has a hundred on its days, and the button to save stands under them.
const shownAtFirst = 8

// choosing is the drawer in which a person says which payments belong to an event.
type choosing struct {
	ctx   context.Context
	area  events.API
	id    string
	now   rx.Getter[events.Choosing]
	today time.Time
	close func()
	do    *design.Command
	// pressed are the ticks the person changed. The others are as the kernel suggests.
	pressed *rx.Signal[map[string]bool]
	// changed are the payments nothing was saved for, because somebody changed them meanwhile.
	changed *rx.Signal[[]string]
	saved   *rx.Signal[bool]
	cost    *design.Data[cost]
}

// cost is what the event costs with some payments ticked.
type cost struct {
	count, leftOut, later int
	net                   kernel.Total
}

func choose(ctx context.Context, area events.API, id string, today time.Time, now rx.Getter[events.Choosing], close func()) h.Node {
	c := &choosing{
		ctx: ctx, area: area, id: id, now: now, today: today, close: close, do: design.NewCommand(ctx),
		pressed: rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool]),
		changed: rx.NewEqual([]string(nil), slices.Equal[[]string]),
		saved:   rx.New(false),
	}
	design.GuardDirty(ctx, func(t *rx.Track) bool {
		return !c.saved.Get(t) && c.touched(t)
	})
	const between = "\n"
	c.cost = design.ReadBy(ctx, func(t *rx.Track) string { return strings.Join(c.ticked(t), between) }, func(ctx context.Context, joined string) (cost, error) {
		var ids []string
		if joined != "" {
			ids = strings.Split(joined, between)
		}
		net, err := area.Cost(ctx, ids)
		picked := map[string]bool{}
		for _, id := range ids {
			picked[id] = true
		}
		leftOutCount, laterCount := 0, 0
		for _, p := range now(rx.Untracked()).Payments {
			if !picked[p.ID] {
				continue
			}
			switch {
			case p.Later:
				laterCount++
			case p.LeftOut:
				leftOutCount++
			}
		}
		return cost{len(ids), leftOutCount, laterCount, net}, err
	})
	return design.Record(ctx, design.RecordOpts{
		Answer:  c.answer,
		Actions: []widgets.Action{{ID: "transactions", Label: kit.Msg("web.events.transactions"), Href: transactionsOf(id)}},
		Sections: []design.Section{{Body: c.body, Title: kit.Fn(func(t *rx.Track) string {
			if now(t).CanEdit {
				return i18n.T(ctx, "web.events.choose.list")
			}
			return i18n.T(ctx, "web.events.payments")
		})}},
	})
}

func (c *choosing) isTicked(t *rx.Track, p events.Payment) bool {
	if on, ok := c.pressed.Get(t)[p.ID]; ok {
		return on
	}
	return proposed(p)
}

// proposed says whether a payment is ticked before the person did anything.
func proposed(p events.Payment) bool { return p.Place == events.Taken || p.Suggested }

// touched reports whether a tick is not as it was proposed. Who only looked has nothing to lose, although
// saving would take what is suggested.
func (c *choosing) touched(t *rx.Track) bool {
	return slices.ContainsFunc(c.now(t).Payments, func(p events.Payment) bool { return c.isTicked(t, p) != proposed(p) })
}

func (c *choosing) ticked(t *rx.Track) []string {
	var ids []string
	for _, p := range c.now(t).Payments {
		if c.isTicked(t, p) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func (c *choosing) tick(on bool, ids ...string) {
	c.saved.Set(false)
	next := maps.Clone(c.pressed.Peek())
	for _, id := range ids {
		next[id] = on
	}
	c.pressed.Set(next)
}

// answer is the cost with what is ticked. It follows every tick.
func (c *choosing) answer(t *rx.Track) []design.Sentence {
	now, ok := c.cost.Get(t)
	if !ok {
		return nil
	}
	event := design.Word("event", c.now(t).Event.Name)
	if now.count == 0 {
		return []design.Sentence{design.Say("web.events.choose.nothing", event)}
	}
	key, tone := "web.events.choose.cost", design.Plain
	if now.net.Amount.IsPositive() {
		key, tone = "web.events.choose.gained", design.Good
	}
	out := []design.Sentence{design.SayCount(key, now.count, event, design.Figure("amount", absText(now.net.Amount), tone))}
	out = append(out, leftOut(c.ctx, now.net)...)
	return append(out, notCounted(c.ctx, now.leftOut, now.later)...)
}

func (c *choosing) body(ctx context.Context) h.Node {
	some := func(t *rx.Track) bool { return slices.ContainsFunc(c.now(t).Payments, c.shows(t)) }
	return h.IfElse(some, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(context.Context) h.Node { return h.If(c.proposes, c.explain) },
			c.warn,
			func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.events.choose.list"), Limit: shownAtFirst, Groups: func(t *rx.Track) []design.Group { return c.groups(ctx, t) }})
			},
			func(context.Context) h.Node { return h.If(func(t *rx.Track) bool { return c.now(t).CanEdit }, c.save) },
		}})
	}, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.events.choose.none").Node(ctx)) })
}

func (c *choosing) proposes(t *rx.Track) bool {
	all := c.now(t)
	return all.CanEdit && all.Event.Proposed > 0
}

func (c *choosing) explain(ctx context.Context) h.Node {
	return h.P(ds.Muted, h.Text(func(t *rx.Track) string {
		if c.now(t).Short {
			return i18n.T(ctx, "web.events.choose.short")
		}
		return i18n.T(ctx, "web.events.choose.long")
	}))
}

// warn names the payments that somebody changed while the person was choosing.
func (c *choosing) warn(context.Context) h.Node {
	return h.Key(func(t *rx.Track) string { return strings.Join(c.changed.Get(t), "\n") }, func(ctx context.Context, joined string) h.Node {
		if joined == "" {
			return h.Fragment()
		}
		names := strings.Join(strings.Split(joined, "\n"), i18n.T(ctx, "web.events.sep"))
		return design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "changed"}, Tone: widgets.ToneWarning, Live: true, Title: kit.Msg("web.events.choose.changed", design.Named("names", names)),
			Text: kit.Msg("web.events.choose.changedText"),
		})
	})
}

// shows says which payments are listed. Who may only look sees what the event has, and not what others
// could still choose.
func (c *choosing) shows(t *rx.Track) func(events.Payment) bool {
	all := c.now(t)
	return func(p events.Payment) bool { return all.CanEdit || p.Place == events.Taken }
}

// part is where a payment stands in the list. It follows the kernel and not the ticks, so that no
// payment moves away under the finger.
type part struct {
	id string
	in func(events.Payment) bool
}

var parts = []part{
	{"taken", func(p events.Payment) bool { return p.Place == events.Taken }},
	{"likely", func(p events.Payment) bool { return p.Place == events.Proposed && p.Suggested }},
	{"days", func(p events.Payment) bool { return p.Place == events.Proposed && !p.Suggested }},
	{"left", func(p events.Payment) bool { return p.Place == events.Left }},
}

func (c *choosing) groups(ctx context.Context, t *rx.Track) []design.Group {
	all, shows := c.now(t), c.shows(t)
	var out []design.Group
	for _, part := range parts {
		group := design.Group{ID: part.id, Title: i18n.T(ctx, "web.events.choose."+part.id)}
		var ids, off []string
		for _, p := range all.Payments {
			if !part.in(p) || !shows(p) {
				continue
			}
			on := c.isTicked(t, p)
			group.Rows = append(group.Rows, c.row(ctx, all, p, on))
			ids = append(ids, p.ID)
			if !on {
				off = append(off, p.ID)
			}
		}
		group.Count = len(ids)
		if len(ids) == 0 {
			continue
		}
		if all.CanEdit && len(ids) > 1 {
			group.Action = &widgets.Action{ID: "all-" + part.id, Label: kit.Msg("web.events.choose.all"), Variant: kit.Ghost, OnClick: func() { c.tick(true, ids...) }}
			if len(off) == 0 {
				group.Action = &widgets.Action{ID: "all-" + part.id, Label: kit.Msg("web.events.choose.noneOf"), Variant: kit.Ghost, OnClick: func() { c.tick(false, ids...) }}
			}
		}
		out = append(out, group)
	}
	return out
}

func (c *choosing) row(ctx context.Context, all events.Choosing, p events.Payment, on bool) design.Row {
	row := design.Row{ID: p.ID, Title: nameOf(ctx, p), Total: &kernel.Total{Amount: p.Amount}, Signed: true, Facts: []design.Fact{{Text: design.DayAlone(ctx, p.Day, c.today)}}}
	if p.Amount.IsPositive() {
		row.Tone = design.Good
	}
	if p.Category != "" {
		row.Facts = append(row.Facts, design.Fact{Text: p.Category})
	}
	if p.Account != "" {
		row.Facts = append(row.Facts, design.Fact{Text: p.Account})
	}
	if p.Later {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.events.payment.later")})
	} else if p.LeftOut {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.events.payment.leftOut")})
	}
	var says []string
	if why := reasons[p.Why]; why != "" {
		says = append(says, i18n.T(ctx, why, design.Named("event", all.Event.Name)))
	}
	if len(p.Events) > 0 {
		says = append(says, i18n.T(ctx, "web.events.choose.also", i18n.Str("events", strings.Join(p.Events, i18n.T(ctx, "web.events.sep")))))
	}
	row.Note = strings.Join(says, " ")
	if all.CanEdit {
		row.Tick = &design.Tick{Done: on, Label: i18n.T(ctx, "web.events.choose.tick", design.Named("name", row.Title), design.Named("event", all.Event.Name)),
			Set: func(on bool) { c.tick(on, p.ID) }}
	}
	return row
}

var reasons = map[events.Why]string{
	events.WhyName: "web.events.why.name", events.WhyCategory: "web.events.why.category", events.WhyDays: "web.events.why.days",
}

func nameOf(ctx context.Context, p events.Payment) string {
	if p.Payee == "" {
		return i18n.T(ctx, "web.events.choose.unnamed")
	}
	return p.Payee
}

func (c *choosing) save(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "save-choice"}, Busy: c.do.IsBusy, OnClick: c.run,
				Label: kit.Fn(func(t *rx.Track) string {
					count := len(c.ticked(t))
					if count == 0 {
						return i18n.T(ctx, "web.events.choose.saveNone")
					}
					return design.Plural(ctx, "web.events.choose.save", count)
				})}))
		},
		func(context.Context) h.Node {
			leaves := func(t *rx.Track) bool { _, leave := c.choice(t); return len(leave) > 0 }
			return h.If(leaves, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.events.choose.rest").Node(ctx)) })
		},
	}})
}

// choice is what saving would change.
func (c *choosing) choice(t *rx.Track) (take, leave []events.Ref) {
	for _, p := range c.now(t).Payments {
		switch on := c.isTicked(t, p); {
		case on && p.Place != events.Taken:
			take = append(take, p.Ref)
		case !on && p.Place != events.Left:
			leave = append(leave, p.Ref)
		}
	}
	return take, leave
}

func (c *choosing) run() {
	all := c.now(rx.Untracked())
	take, leave := c.choice(rx.Untracked())
	var changed []string
	c.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			tagged, left, err := save(ctx, c.area, events.Choice{EventID: c.id, Take: take, Leave: leave})
			for _, p := range all.Payments {
				if left[p.ID] {
					changed = append(changed, nameOf(ctx, p))
				}
			}
			return tagged.Receipt, err
		},
		Done: kit.Msg("web.events.choose.saved", design.Named("event", all.Event.Name)),
		Then: func(kernel.Receipt) {
			c.changed.Set(changed)
			if len(changed) == 0 {
				c.saved.Set(true)
				c.close()
			}
		},
	})
}

// save saves a choice. The kernel refuses all of it when one payment is not as the person saw it. Those
// are left as they are, and returned, and the rest is saved.
func save(ctx context.Context, area events.API, choice events.Choice) (events.Tagged, map[string]bool, error) {
	changed := map[string]bool{}
	for {
		tagged, err := area.Choose(ctx, choice)
		if !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, kernel.ErrNotFound) {
			return tagged, changed, err
		}
		newest, failed := area.Choosing(ctx, choice.EventID)
		if failed != nil {
			return tagged, nil, failed
		}
		before := len(changed)
		same := func(refs []events.Ref) []events.Ref {
			return slices.DeleteFunc(slices.Clone(refs), func(ref events.Ref) bool {
				gone := !slices.ContainsFunc(newest.Payments, func(p events.Payment) bool { return p.Ref == ref })
				if gone {
					changed[ref.ID] = true
				}
				return gone
			})
		}
		choice.Take, choice.Leave = same(choice.Take), same(choice.Leave)
		if len(changed) == before { // nothing explains the refusal, so trying again would not help
			return tagged, nil, err
		}
	}
}

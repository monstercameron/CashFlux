// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// aiSettings is where the key and the limit of the service are.
const aiSettings = "/settings?view=ai"

// sending is the drawer that asks before anything goes to a service. It asks for every file.
type sending struct {
	*imports
	// ctx lasts as long as the drawer.
	ctx context.Context
	id  string
	// names is set to send the texts of lines without a category instead of the file.
	names  bool
	close  func()
	onRead func(documents.Outcome)
	onType func()
	onHere func()
	busy   *rx.Signal[bool]
	wrong  *rx.Signal[string]
	// setUp is set when the settings of the service are what is wrong.
	setUp *rx.Signal[bool]
	stop  context.CancelFunc
}

func (s *sending) draw(ctx context.Context) h.Node {
	s.ctx, s.busy, s.wrong, s.setUp = ctx, rx.New(false), rx.New(""), rx.New(false)
	ask := documents.AskRead
	if s.names {
		ask = documents.AskCategories
	}
	offer := design.ReadBy(ctx, rx.Const(s.id), look(func(ctx context.Context, id string) (documents.Offer, error) { return s.area.Offer(ctx, id, ask) }))
	return design.Load(ctx, design.LoadOpts[found[documents.Offer]]{Data: offer, Lines: 6, View: func(ctx context.Context, now rx.Getter[found[documents.Offer]]) h.Node {
		return h.Key(now, func(ctx context.Context, o found[documents.Offer]) h.Node {
			if o.gone {
				return design.Gone(ctx, s.close)
			}
			return s.ask(ctx, o.value, offer.Reload)
		})
	}})
}

// kind is the last word of the copy that depends on what is sent.
func (s *sending) kind(o documents.Offer) string {
	switch {
	case s.names:
		return "names"
	case o.Picture:
		return "picture"
	}
	return "file"
}

// reason says why somebody may want to send this.
func (s *sending) reason(ctx context.Context, o documents.Offer) design.Sentence {
	file := design.Word("file", fileName(ctx, o.File))
	switch {
	case s.names:
		return design.SayCount("web.documents.send.whyNames", o.Lines)
	case o.Read && o.Answered > 0:
		return design.SayCount("web.documents.send.whyAnswered", o.Answered, file)
	case o.ReadBy != "":
		return design.SayCount("web.documents.send.whyOnceMore", o.Lines, file, design.Word("service", o.ReadBy))
	case o.Read:
		return design.SayCount("web.documents.send.whyAgain", o.Lines, file)
	case o.Locked:
		return design.Say("web.documents.send.whyLocked", file)
	}
	return design.Say("web.documents.send.why", file)
}

func (s *sending) ask(ctx context.Context, o documents.Offer, again func()) h.Node {
	what := s.kind(o)
	reason := s.reason(ctx, o)
	cost := i18n.T(ctx, "web.documents.send.costUnknown")
	if o.Cost != nil {
		cost = i18n.T(ctx, "web.documents.send.about", i18n.Str("amount", design.AmountText(*o.Cost)))
	}
	facts := []design.FactItem{
		{Term: kit.Msg("web.documents.send.what"), Value: i18n.T(ctx, "web.documents.send.what."+what, i18n.Str("size", design.Bytes(ctx, o.Size)))},
		{Term: kit.Msg("web.documents.send.cost"), Value: cost},
	}
	// Nobody is chosen yet while AI is off or has no key.
	if o.Service != "" {
		to := i18n.T(ctx, "web.documents.send.through."+string(o.Through), i18n.Str("service", o.Service))
		facts = append([]design.FactItem{{Term: kit.Msg("web.documents.send.to"), Value: to}}, facts...)
	}
	return stack(ctx, "",
		func(ctx context.Context) h.Node { return h.P(reason.Nodes(ctx)) },
		func(ctx context.Context) h.Node { return design.Facts(ctx, facts) },
		func(ctx context.Context) h.Node { return h.P(kit.Msg("web.documents.send.care." + what).Node(ctx)) },
		s.refusal,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return s.busy.Get(t) && !s.names }, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{Live: true, Text: kit.Msg("web.documents.send.patience")})
			})
		},
		func(ctx context.Context) h.Node { return s.buttons(ctx, o, again) },
	)
}

func (s *sending) buttons(ctx context.Context, o documents.Offer, again func()) h.Node {
	button := func(id, label string, variant kit.Variant, press func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Msg("web.documents.send." + label), Variant: variant, OnClick: press})
		}
	}
	var items []func(context.Context) h.Node
	switch o.Blocked {
	case "":
		items = append(items, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "send"}, Label: kit.Msg("web.documents.send.do." + s.kind(o)), Busy: s.busy.Get, OnClick: func() { s.send(o, again) }})
		}, func(context.Context) h.Node {
			return h.If(s.busy.Get, button("stop", "stop", kit.Secondary, func() { s.stop() }))
		})
	case documents.BlockedKey:
		items = append(items, blocked(o), func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "key"}, Label: kit.Msg("web.documents.send.addKey"), Href: aiSettings})
		})
	case documents.BlockedOffline:
		items = append(items, blocked(o))
	default: // what is in the way is in the settings
		items = append(items, blocked(o), func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "setup"}, Label: kit.Msg("web.documents.send.settings"), Href: aiSettings})
		})
	}
	switch {
	case o.Read && s.rc != nil && s.rc.PeekQuery(reviewKey) != "":
		items = append(items, button("later", "not", kit.Ghost, func() { s.close() }))
	case o.Read:
		items = append(items, button("here", "here", kit.Secondary, func() {
			if s.onHere != nil {
				s.onHere()
				return
			}
			s.goTo(reviewKey, s.id)
		}))
	default:
		if !s.names {
			items = append(items, button("type", "type", kit.Ghost, func() {
				if s.onType != nil {
					s.onType()
					return
				}
				s.rc.Navigate("/transactions?open=new")
			}))
		}
		items = append(items, button("later", "not", kit.Ghost, func() { s.close() }))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: items})
}

// refusal says why the last try failed, and leads to the settings when they are the reason.
func (s *sending) refusal(context.Context) h.Node {
	type shown struct{ wrong, setUp bool }
	return h.Key(func(t *rx.Track) shown { return shown{s.wrong.Get(t) != "", s.setUp.Get(t)} }, func(ctx context.Context, now shown) h.Node {
		if !now.wrong {
			return h.Fragment()
		}
		o := widgets.AlertOpts{Common: kit.Common{ID: "wrong"}, Tone: widgets.ToneDanger, Live: true, Text: kit.Fn(s.wrong.Get)}
		if now.setUp {
			o.Actions = []widgets.Action{{ID: "settings", Label: kit.Msg("web.documents.send.settings"), Variant: kit.Secondary, Href: aiSettings}}
		}
		return design.Notice(ctx, o)
	})
}

// needsSettings reports whether a try failed because of how the service is set up.
func needsSettings(err error) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool {
		return slices.Contains([]string{documents.ProblemSettings, documents.ProblemKey, documents.ProblemLimit, documents.ProblemCost, documents.ProblemPrice}, p.Code)
	})
}

// blocked says why nothing can be sent now. The file waits in the list.
func blocked(o documents.Offer) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.documents.send.blocked." + string(o.Blocked))})
	}
}

func (s *sending) send(o documents.Offer, again func()) {
	if s.busy.Peek() {
		return
	}
	s.busy.Set(true)
	s.wrong.Set("")
	working, stop := context.WithCancel(s.ctx)
	s.stop = stop
	app.Go(s.ctx, func(ctx context.Context) {
		defer stop()
		outcome, err := s.area.ReadWithService(working, s.id, o.Agreed)
		stopped := working.Err() != nil
		s.busy.Set(false)
		if err != nil {
			if !stopped {
				s.setUp.Set(needsSettings(err))
				s.wrong.Set(failure(ctx, err))
			}
			again() // an agreement is good for one time only
			return
		}
		if s.refresh != nil {
			s.refresh()
		}
		if s.names {
			s.close()
			return
		}
		sayOthers(ctx, outcome)
		if s.onRead != nil {
			s.onRead(outcome)
			return
		}
		s.goTo(reviewKey, outcome.ImportID)
	})
}

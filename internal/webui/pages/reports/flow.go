// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	// intoKey is the word of the address for the line that the flow is about, instead of everything.
	intoKey = "into"

	// The drawers with everything that has no end of its own in the flow.
	openAllOut = "all-out"
	openAllIn  = "all-in"

	// keptEnd begins the ids of the ends for what was kept. There can be four, and all lead to the
	// drawer that says how the figures are worked out.
	keptEnd = "kept-"
)

// askedInto is the line that the flow is about, in what the address asks for.
type askedInto struct {
	asked
	id string
}

// stream is what the flow draws: everything, or what one line is made of.
type stream struct {
	from, to []design.FlowEnd
	through  design.FlowEnd
	title    string
}

// same reports whether two streams draw the same picture. Only one that is within a line has no from.
func (s stream) same(other stream) bool {
	return s.title == other.title && s.through == other.through && (s.from == nil) == (other.from == nil) &&
		slices.Equal(s.from, other.from) && slices.Equal(s.to, other.to)
}

// flow is the picture of the page: the money on its way from where it came to where it went.
// Pressing a category follows the money further, and pressing on leads to the payments.
func (r *report) flow(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	into := design.ReadBy(ctx, func(t *rx.Track) askedInto {
		id := r.rc.Query(t, intoKey)
		if id == "" {
			return askedInto{}
		}
		return askedInto{r.asked(t), id}
	}, func(ctx context.Context, a askedInto) (opened, error) {
		if a.id == "" {
			return opened{}, nil
		}
		detail, err := r.area.Line(ctx, a.view(), a.id, 0)
		if err != nil && !errors.Is(err, kernel.ErrNotFound) {
			return opened{}, err
		}
		return opened{id: a.id, detail: detail, err: err}, nil
	})
	// The picture stays as it is until what is asked for has come. Each of its lines asks for all ends, so
	// they are put into words once for all of them.
	now := rx.NewMemoEqual(ctx, stream.same, func(t *rx.Track) stream {
		line, _ := into.Get(t)
		if line.id != "" && line.err == nil {
			if inside := within(ctx, line.detail); len(inside.to) > 0 {
				return inside
			}
		}
		return everything(ctx, page(t), r.phone(t))
	}).Get
	inside := func(t *rx.Track) bool { return now(t).from == nil }
	return h.If(func(t *rx.Track) bool { return page(t).Flow != nil }, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "flow", Title: kit.Fn(func(t *rx.Track) string { return now(t).title }),
			Picture: design.FlowPicture(design.FlowOpts{
				From: func(t *rx.Track) []design.FlowEnd { return now(t).from }, To: func(t *rx.Track) []design.FlowEnd { return now(t).to },
				Through: func(t *rx.Track) design.FlowEnd { return now(t).through },
				Moved:   func() bool { moved := r.moved; r.moved = false; return moved },
			}),
			Choose: func(id string) { r.follow(id, inside(rx.Untracked())) },
			Waits:  func(t *rx.Track) bool { line, ok := into.Get(t); return ok && line.id != r.rc.Query(t, intoKey) },
			Control: func(ctx context.Context) h.Node {
				return h.If(inside, func(ctx context.Context) h.Node {
					return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node {
							return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "flow-back", Size: kit.SizeSm}, Label: kit.Msg("web.reports.flow.back"), Variant: kit.Outline, OnClick: func() { r.into("") }})
						},
						func(ctx context.Context) h.Node {
							return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "flow-payments", Size: kit.SizeSm}, Label: kit.Msg("web.reports.flow.payments"), Variant: kit.Ghost,
								OnClick: func() { r.open(r.rc.PeekQuery(intoKey)) }})
						},
					}})
				})
			},
		})
	})
}

// into shows what a line is made of, or everything again. Back returns to the picture before.
func (r *report) into(id string) {
	r.moved = true
	r.rc.SetQuery(intoKey, id, router.WithScroll(false))
}

// follow goes on from an end of the flow: from everything into a category, and from there, or from
// where money came from, to the payments.
func (r *report) follow(id string, inside bool) {
	if strings.HasPrefix(id, keptEnd) {
		r.open(openBasis)
		return
	}
	flow := r.data.Peek().Flow
	if flow != nil && !inside {
		for _, line := range flow.To {
			if lineKey(line) == id && line.ID != "" {
				r.into(id)
				return
			}
		}
	}
	r.open(id)
}

// everything is all the money of the time shown. A phone has fewer categories.
func everything(ctx context.Context, p reports.Page, phone bool) stream {
	if p.Flow == nil {
		return stream{}
	}
	to := p.Flow.To
	if phone && len(p.Flow.Few) > 0 {
		to = p.Flow.Few
	}
	out := stream{through: design.FlowEnd{ID: "all", Name: i18n.T(ctx, "web.reports.flow.through"), Amount: p.Flow.Through}, from: ends(ctx, p.Flow.From, openAllIn), to: ends(ctx, to, openAllOut)}
	switch {
	case p.In.Amount.IsZero():
		out.title = i18n.T(ctx, "web.reports.flow.saved")
	case p.Kept.IsNegative():
		out.title = i18n.T(ctx, "web.reports.flow.over", i18n.Str("amount", whole(negOrSame(p.Kept))))
	default:
		out.title = i18n.T(ctx, "web.reports.flow.kept", i18n.Str("amount", whole(p.Kept)), i18n.Str("in", whole(p.In.Amount)))
	}
	if codes := design.Together(p.In.Missing, p.Out.Missing); len(codes) > 0 {
		out.title = i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", out.title), i18n.Str("missing", missing(ctx, kernel.Total{Missing: codes})))
	}
	return out
}

// within is what one line is made of.
func within(ctx context.Context, d reports.Detail) stream {
	name := lineName(ctx, d.Line, wayOfID(d.Line.ID))
	title := i18n.T(ctx, "web.reports.flow.into", design.Named("name", name), i18n.Str("amount", whole(d.Line.Amount)))
	if codes := lineLeftOut(d); len(codes) > 0 {
		title = i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", title), i18n.Str("missing", missing(ctx, kernel.Total{Missing: codes})))
	}
	return stream{
		title: title,
		to:    ends(ctx, d.Parts, ""), through: design.FlowEnd{ID: d.Line.ID, Name: name, Note: changeText(ctx, d.Line), Amount: d.Line.Amount},
	}
}

// ends are lines as the picture wants them. The rest opens the drawer that has all of them.
func ends(ctx context.Context, lines []reports.Line, all string) []design.FlowEnd {
	out := make([]design.FlowEnd, 0, len(lines))
	for _, line := range lines {
		if line.Kind == reports.NoRate {
			continue // in its own currency, and in no sum
		}
		end := design.FlowEnd{ID: lineKey(line), Name: lineName(ctx, line, wayOfID(line.ID)), Note: changeText(ctx, line), Amount: line.Amount, Opens: line.ID != ""}
		switch line.Kind {
		case reports.Others:
			end.ID, end.Kind, end.Opens = all, design.FlowRest, all != ""
		case reports.KeptMoney, reports.ToDebts, reports.ToSavings, reports.ToThings, reports.ToAccounts:
			end.ID, end.Kind, end.Opens = keptEnd+string(line.Kind), design.FlowKept, true
		case reports.FromSavings:
			end.ID, end.Kind, end.Opens = openBasis, design.FlowDrawn, true
		}
		out = append(out, end)
	}
	return out
}

// changeText says how a line compares with the time before.
func changeText(ctx context.Context, line reports.Line) string {
	if line.Change == nil {
		return ""
	}
	return i18n.T(ctx, "web.reports.change."+string(line.Change.Way), i18n.Str("amount", whole(line.Change.By)))
}

// allLines is the drawer with every category, or every source of income, whatever the page lists by.
func (r *report) allLines(ctx context.Context, income bool) h.Node {
	data := design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (reports.Page, error) {
		a.by, a.sort = "", ""
		return r.area.Page(ctx, a.view())
	})
	list := func(p reports.Page) reports.List {
		if income {
			return p.Came
		}
		return p.Went
	}
	return design.Load(ctx, design.LoadOpts[reports.Page]{Data: data, Lines: 12, View: func(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
		return h.Fragment(h.P(h.Text(func(t *rx.Track) string { return inAll(ctx, list(page(t)).Total) })),
			design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.flow.all"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				p := page(t)
				return lineRows(ctx, p, list(p), reports.ByCategory)
			}}))
	}})
}

// SPDX-License-Identifier: MIT

package randomtest

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// judged is what a page says of the budgets today: how far each that is over is over, which are nearly used, and
// how many have figures.
type judged struct {
	over  map[string]money.Money
	near  []string
	known int
}

// onPage reads that from the page of budgets.
func onPage(p budgets.Page) judged {
	out := judged{over: map[string]money.Money{}}
	if p.Pool != nil {
		if p.Pool.Standing != budgets.Unknown {
			out.known = 1
		}
		switch p.Pool.Standing {
		case budgets.OverLimit:
			out.over[budgets.EverydayID] = p.Pool.By
		case budgets.ShortForBills, budgets.HeadingOver, budgets.NearlyUsed:
			out.near = append(out.near, budgets.EverydayID)
		}
		return out
	}
	for _, l := range p.Budgets {
		if l.State == budgets.Unavailable {
			continue
		}
		out.known++
		switch {
		case l.Standing == budgets.OverLimit:
			out.over[l.ID] = l.By
		case l.Group() == budgets.NeedsLook:
			out.near = append(out.near, l.ID)
		}
	}
	slices.Sort(out.near)
	return out
}

// agree holds all pages against the page of budgets, for everyone and for Ana.
func (h *stepHome) agree() {
	if err := checkIntegrity(h.t.Context(), h.f.Kernel, h.f.Today()); err != nil {
		h.fail("%v", err)
	}
	for _, member := range []string{"", "ana"} {
		page := h.page(time.December, member)
		h.why(page)
		h.inYear(page, member)
		h.home(onPage(page), member)
	}
	all := h.page(time.December, "")
	want := onPage(all)
	if all.Pool == nil || len(all.Pool.Missing) == 0 || len(want.over) > 0 { // Health does not praise what it cannot see in full
		h.health(want)
	}
	h.told(want)
}

// worthSame compares amounts of which one may be in euros, and then a cent off.
func worthSame(a, b money.Money) bool {
	inDollars := func(m money.Money) int64 {
		if m.Currency == "EUR" {
			return m.Amount * 5 / 4
		}
		return m.Amount
	}
	off := inDollars(a) - inDollars(b)
	return a.Currency == b.Currency && off == 0 || a.Currency != b.Currency && off >= -1 && off <= 1
}

// why holds the story of each budget against its line.
func (h *stepHome) why(page budgets.Page) {
	for _, line := range page.Budgets {
		why, err := h.api.Why(h.t.Context(), line.ID, h.today)
		h.must(kernel.Receipt{}, err)
		if !reflect.DeepEqual(why.Line, line) {
			h.fail("Why of %s:\n%+v\nthe page:\n%+v", line.ID, why.Line, line)
		}
	}
}

// inYear holds December in the year against the page.
func (h *stepHome) inYear(page budgets.Page, member string) {
	year, err := h.api.Year(h.t.Context(), 2026, member)
	h.must(kernel.Receipt{}, err)
	if len(year.LeftOut) == 0 && page.Method != budgets.Flex { // the year leaves a budget without figures out
		if year.Months[11].Planned != page.Planned.Amount {
			h.fail("%q: December in the year plans %v, and the page %v", member, year.Months[11].Planned, page.Planned.Amount)
		}
	}
	for _, row := range year.Budgets {
		for _, line := range page.Budgets {
			if line.ID != row.ID || line.Period != budgets.Monthly || line.State == budgets.Unavailable {
				continue
			}
			if got := row.Months[11]; !worthSame(got.Spent, line.Gone()) || !worthSame(got.Planned, line.Base) {
				h.fail("%q: %s in the year has %v of %v gone, and on the page %v of %v", member, row.ID, got.Spent, got.Planned, line.Gone(), line.Base)
			}
		}
	}
}

func (h *stepHome) home(want judged, member string) {
	view := dashboard.View{MemberID: member, Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: {"count": "10"}}}
	page, err := dashboard.New(h.f.Kernel).Page(h.t.Context(), view)
	h.must(kernel.Receipt{}, err)
	tile := page.Tiles.Budgets
	got := judged{over: map[string]money.Money{}, known: tile.Total - len(tile.Unavailable)}
	for _, row := range tile.Rows {
		switch row.State {
		case "over":
			got.over[row.ID] = row.Lacking
		case "near":
			got.near = append(got.near, row.ID)
		}
	}
	slices.Sort(got.near)
	if tile.Over != len(want.over) || tile.Look != len(want.near) {
		h.fail("Home counts for %q say %d over and %d look, and the page of budgets %d over and %d look", member, tile.Over, tile.Look, len(want.over), len(want.near))
	}
	h.alike(fmt.Sprintf("Home for %q", member), got, want)
}

func (h *stepHome) alike(where string, got, want judged) {
	if !reflect.DeepEqual(got, want) {
		h.fail("%s says %+v, and the page of budgets %+v", where, got, want)
	}
}

// health compares the budgets that are over, on the days on which Health judges the running month.
func (h *stepHome) health(want judged) {
	page, err := health.New(h.f.Kernel).Page(h.t.Context())
	h.must(kernel.Receipt{}, err)
	if page.Budgets == nil {
		if want.known > 0 {
			h.fail("Health says nothing of %+v", want)
		}
		return
	}
	if page.Budgets.Last {
		return
	}
	h.seen["Health judges this month"]++
	got := map[string]money.Money{}
	for _, over := range page.Budgets.Over {
		got[over.ID] = over.Amount
	}
	if !maps.EqualFunc(got, want.over, worthSame) {
		h.fail("Health finds over %v, and the page of budgets %v", got, want.over)
	}
}

func (h *stepHome) told(want judged) {
	api := notifications.New(h.f.Kernel)
	if _, err := api.Check(h.t.Context()); err != nil {
		h.must(kernel.Receipt{}, err)
	}
	board, err := api.Alerts(h.t.Context(), notifications.View{})
	h.must(kernel.Receipt{}, err)
	got := judged{over: map[string]money.Money{}, known: want.known}
	for _, group := range board.Groups {
		for _, entry := range group.Entries {
			for _, alert := range entry.Alerts {
				switch alert.Kind {
				case notifications.BudgetOver:
					got.over[alert.About.ID] = alert.Amount.Abs()
				case notifications.BudgetNear:
					got.near = append(got.near, alert.About.ID)
				}
			}
		}
	}
	slices.Sort(got.near)
	h.alike("Notifications", got, want)
}

// buttons presses the button of every concern of a month, sees that the concern is gone, and takes it back.
func (h *stepHome) buttons(m time.Month, member string) {
	page := h.page(m, member)
	for _, c := range page.Concerns {
		for _, press := range h.press(page, c, member) {
			receipt, name, done := press()
			if !done {
				continue
			}
			h.seen[string(c.Kind)]++
			for _, left := range h.page(m, member).Concerns {
				if sameConcern(left, c) {
					h.fail("%s of %q: %s was pressed for %+v, and it still says %+v", m, member, name, c, left)
				}
			}
			h.must(h.f.Undo(h.t.Context(), receipt))
			if back := h.page(m, member); !reflect.DeepEqual(back.Concerns, page.Concerns) {
				h.fail("%s of %q: after %s and Undo the page says %+v, want %+v", m, member, name, back.Concerns, page.Concerns)
			}
			if h.t.Failed() {
				return
			}
		}
	}
}

// sameConcern reports that a concern is the one that a button was to end: a budget that is over is one also when
// today is its last day, and several that are over are ended when none is.
func sameConcern(a, b budgets.Concern) bool {
	over := []budgets.ConcernKind{budgets.IsOver, budgets.EndsOver, budgets.EndedOver, budgets.SeveralOver}
	if slices.Contains(over, a.Kind) && slices.Contains(over, b.Kind) {
		return a.BudgetID == b.BudgetID || b.Kind == budgets.SeveralOver
	}
	return a.Kind == b.Kind && a.BudgetID == b.BudgetID
}

type button func() (receipt kernel.Receipt, name string, done bool)

// press returns what the buttons of a concern do. One that cannot help, because there is not enough money for it,
// is not done.
func (h *stepHome) press(page budgets.Page, c budgets.Concern, member string) []button {
	ctx, at := h.t.Context(), h.today
	if page.From.After(h.today) {
		at = page.From
	}
	cover := func(ask budgets.CoverAsk) button {
		return func() (kernel.Receipt, string, bool) {
			offer, err := h.api.CoverOffer(ctx, ask)
			if ask.FromNext && errors.Is(err, kernel.ErrInvalid) {
				return kernel.Receipt{}, "", false // what is left goes to the next period anyway
			}
			h.must(kernel.Receipt{}, err)
			if len(offer.Moves) == 0 || !offer.Short.Amount.IsZero() || !offer.Short.Complete() {
				return kernel.Receipt{}, "", false
			}
			receipt, err := h.api.Cover(ctx, budgets.Cover{Day: ask.Day, Moves: offer.Moves})
			return h.must(receipt, err), "Move money", true
		}
	}
	switch c.Kind {
	case budgets.IsOver, budgets.EndsOver, budgets.BillsShort:
		for _, line := range page.Budgets {
			if line.ID == c.BudgetID && (at.Before(line.From) || at.After(line.To)) {
				at = line.From
			}
		}
		raise := func() (kernel.Receipt, string, bool) {
			form, err := h.api.Form(ctx, c.BudgetID, at)
			h.must(kernel.Receipt{}, err)
			return h.must(h.api.Raise(ctx, budgets.Raise{ID: c.BudgetID, Stamp: form.Stamp, Day: at, Amount: c.Amount})), "New money", true
		}
		to := map[string]money.Money{c.BudgetID: c.Amount}
		return []button{raise, cover(budgets.CoverAsk{Day: at, MemberID: member, To: to}), cover(budgets.CoverAsk{Day: at, MemberID: member, To: to, FromNext: true})}
	case budgets.SeveralOver:
		return []button{cover(budgets.CoverAsk{Day: at, MemberID: member}), cover(budgets.CoverAsk{Day: at, MemberID: member, FromNext: true})}
	case budgets.RateMissing:
		return []button{func() (kernel.Receipt, string, bool) { return h.addRate(), "Add the rate", true }}
	case budgets.PlanTooBig:
		return []button{func() (kernel.Receipt, string, bool) { return h.replan(page, at, member) }}
	case budgets.IncomeLate:
		return []button{func() (kernel.Receipt, string, bool) {
			if c.Hundredths == 0 {
				return kernel.Receipt{}, "", false
			}
			return h.adjust(budgets.Adjustment{Day: at, MemberID: member, Hundredths: c.Hundredths}), "Lower the amounts", true
		}}
	case budgets.LeftoverWaits:
		return []button{func() (kernel.Receipt, string, bool) {
			return h.must(h.api.SkipLeftover(ctx, member, c.Day)), "Skip", true
		}, func() (kernel.Receipt, string, bool) {
			left, err := h.api.Leftover(ctx, member)
			h.must(kernel.Receipt{}, err)
			if !left.Rule.On || !left.Amount.IsPositive() {
				return kernel.Receipt{}, "", false
			}
			return h.must(h.api.MoveLeftover(ctx, budgets.MoveLeftover{MemberID: member, Month: c.Day, Amount: left.Amount})), "Set aside", true
		}}
	}
	return nil
}

// replan saves a plan that gives out no more than comes in, where there is room for one.
func (h *stepHome) replan(page budgets.Page, at time.Time, member string) (kernel.Receipt, string, bool) {
	most, err := page.Income.Amount.Add(page.CarriedIn.Amount)
	h.must(kernel.Receipt{}, err)
	if most.IsNegative() {
		return kernel.Receipt{}, "", false
	}
	plan, err := h.api.Proposal(h.t.Context(), budgets.PlanAsk{Day: at, MemberID: member, Start: budgets.StartNow, Max: &most, IncludeIDs: []string{}})
	h.must(kernel.Receipt{}, err)
	if plan.NoRoom {
		return kernel.Receipt{}, "", false
	}
	return h.must(h.api.SavePlan(h.t.Context(), plan.Plan)), "Plan again", true
}

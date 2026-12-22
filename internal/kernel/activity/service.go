// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// The history is written by the kernel itself (kernel.History). This area puts it into words a page
// can use, and shows what an undo would do before kernel.Reverse does it.

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the activity area on k.
func New(k *kernel.Kernel) API { return service{k} }

const (
	usualLimit = 50 // changes on a page
	mostItems  = 20 // other records and later changes in the details
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		h, err := s.read(r, s.k.Now())
		if err != nil {
			return Page{}, err
		}
		out := Page{Today: h.today, CanEdit: s.k.Allows(kernel.EditRecords), Members: h.members}
		find, err := h.finder(view)
		if err != nil {
			return Page{}, err
		}
		limit := cmp.Or(view.Limit, usualLimit)
		opening := counter{h: h}
		for _, e := range h.entries {
			if !find.concerns(e) {
				continue
			}
			opening.add(e)
			if !find.matches(e) {
				continue
			}
			day, last := h.day(e), len(out.Days)-1
			out.Matching++
			switch {
			case last >= 0 && out.Days[last].Day.Equal(day):
			case out.Matching > limit:
				out.HasOlder = true
				continue
			default:
				out.Days = append(out.Days, Day{Day: day})
				last++
			}
			change, err := h.change(e)
			if err != nil {
				return Page{}, err
			}
			out.Days[last].Changes = append(out.Days[last].Changes, change)
		}
		out.Opening = opening.opening(view, find.name)
		return out, nil
	})
}

// counter counts the changes for the opening.
type counter struct {
	h                *household
	all, today, mine int
	unsigned         int // the changes of today that may or may not be the active member's
	lastDay          time.Time
	makers           map[Person]bool
}

func (c *counter) add(e entry) {
	day := c.h.day(e)
	if c.all++; c.all == 1 {
		c.lastDay = day
	}
	if !day.Equal(c.h.today) {
		return
	}
	c.today++
	by := c.h.by(e)
	if by.You {
		c.mine++
	}
	if byPerson(source(e)) && (by == Person{} || c.h.who.MemberID == "") {
		c.unsigned++
	}
	if c.makers == nil {
		c.makers = make(map[Person]bool)
	}
	c.makers[by] = true
}

func (c *counter) opening(view View, record string) Opening {
	out := Opening{Count: c.today, Mine: c.mine, LastDay: c.lastDay, Record: record, Person: c.h.person(view.MemberID, "")}
	switch {
	case len(c.h.entries) == 0:
		return Opening{}
	case c.all == 0:
		out.Case = Never
	case view.Record.ID != "":
		out.Case, out.Count = OneRecord, c.all
	case c.today == 0:
		out.Case = Quiet
	case c.mine == c.today:
		out.Case = OnlyYou
	case len(c.makers) == 1 && !c.makers[Person{}]:
		out.Case = OnlyOne
		for out.Person = range c.makers {
		}
	case c.unsigned > 0:
		out.Case, out.Mine = Unsigned, 0
	case c.mine > 0:
		out.Case = Mixed
	default:
		out.Case = Others
	}
	return out
}

func (s service) Change(ctx context.Context, changeID string) (Details, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		h, err := s.read(r, s.k.Now())
		if err != nil {
			return Details{}, err
		}
		e, err := h.require(changeID)
		if err != nil {
			return Details{}, err
		}
		return h.details(e)
	})
}

func (s service) Plan(ctx context.Context, changeID string) (Plan, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Plan, error) {
		return s.plan(r, s.k.Now(), changeID, nil)
	})
}

func (s service) Undo(ctx context.Context, changeID string, stamp kernel.Stamp) (kernel.Receipt, error) {
	plan, err := s.Plan(ctx, changeID)
	switch {
	case err != nil:
		return kernel.Receipt{}, err
	case plan.Change.State == NotAllowed:
		return kernel.Receipt{}, fmt.Errorf("%w (%s)", kernel.ErrForbidden, plan.Change.Command)
	case plan.Stamp != stamp:
		return kernel.Receipt{}, changed(changeID)
	case plan.Blocked != NotBlocked:
		var problems kernel.Problems
		problems.Add("", ProblemBlocked, plan.BlockedBy)
		return kernel.Receipt{}, problems.Err()
	}
	receipt, err := s.k.Reverse(ctx, changeID, func(tx *kernel.Tx, reversal kernel.Reversal) error {
		now, err := s.plan(tx, tx.Now(), changeID, &reversal)
		if err == nil && now.Stamp != stamp {
			err = changed(changeID)
		}
		return err
	})
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && invalid.Problems[0].Code == kernel.ProblemUndo+string(kernel.ChangedSince) {
		return receipt, changed(changeID) // the plan had nothing in the way a moment ago
	}
	return receipt, err
}

func changed(changeID string) error {
	return fmt.Errorf("%w: undoing %s comes out differently by now", kernel.ErrConflict, changeID)
}

// day returns the day of the household's calendar on which a change was made. Entries of earlier
// versions can have only a day, or not even that.
func (h *household) day(e entry) time.Time {
	if e.Command == "" {
		return dateutil.RecordedDay(e.At, h.now)
	}
	return dateutil.CalendarDayUTC(h.clock(e))
}

// clock returns when a change was made in the household's time zone, or the zero time when only the
// day is known.
func (h *household) clock(e entry) time.Time {
	if e.Command == "" && dateutil.RecordedDay(e.At, h.now).Equal(e.At) {
		return time.Time{}
	}
	return e.At.In(h.now.Location()) // moment: days were taken out above
}

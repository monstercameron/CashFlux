// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// dueDays lists what the agenda says from March 1 to May 31.
func dueDays(t *testing.T, api API) string {
	t.Helper()
	a, err := agendaOf(t, api, day(3, 1), day(5, 31))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range a.Dues {
		word := d.Day.Format("Jan 2") + " " + string(d.State)
		if !d.MovedFrom.IsZero() {
			word += " from " + d.MovedFrom.Format("Jan 2")
		}
		out = append(out, word)
	}
	return strings.Join(out, ", ")
}

func TestMoveOnePayment(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 25)))
	receipt, err := api.Move(t.Context(), "gym", day(3, 25), day(4, 2))
	if err != nil {
		t.Fatal(err)
	}
	if got := dueDays(t, api); got != "Apr 2 open from Mar 25, Apr 25 open, May 25 open" {
		t.Errorf("moved: %s", got)
	}
	detail, err := api.Item(t.Context(), "gym")
	if err != nil || !detail.NextDue.Equal(day(4, 2)) || detail.Movable == nil || *detail.Movable != (Movable{Due: day(4, 2), From: day(3, 18), To: day(4, 24)}) {
		t.Errorf("the item: %+v, movable %+v, %v", detail.Item, detail.Movable, err)
	}
	// Again, and called by the day it is due now.
	if _, err := api.Move(t.Context(), "gym", day(4, 2), day(3, 18)); err != nil {
		t.Fatal(err)
	}
	if got := dueDays(t, api); got != "Mar 18 open from Mar 25, Apr 25 open, May 25 open" {
		t.Errorf("moved again: %s", got)
	}
	if _, err := api.Move(t.Context(), "gym", day(3, 18), day(3, 25)); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "gym"); got.Moves != nil {
		t.Errorf("put back: %+v", got.Moves)
	}
	if _, err := f.Undo(t.Context(), receipt); err == nil {
		t.Error("undoing the first move takes away the later ones")
	}
}

func TestMoveIsUndoneAsAWhole(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 25)))
	before := item(t, f, "gym")
	receipt, err := api.Move(t.Context(), "gym", day(3, 25), day(4, 2))
	if err != nil {
		t.Fatal(err)
	}
	form, err := api.Form(t.Context(), "gym")
	if err != nil {
		t.Fatal(err)
	}
	// Another start day drops the move, and undoing brings both back.
	form.NextDue = day(3, 27)
	edited, err := api.Edit(t.Context(), form)
	if err != nil || item(t, f, "gym").Moves != nil {
		t.Fatalf("%+v, %v", item(t, f, "gym").Moves, err)
	}
	if _, err := f.Undo(t.Context(), edited); err != nil || len(item(t, f, "gym").Moves) != 1 {
		t.Errorf("after undoing the change: %+v, %v", item(t, f, "gym"), err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || fmt.Sprint(item(t, f, "gym")) != fmt.Sprint(before) {
		t.Errorf("after undoing the move: %+v, %v", item(t, f, "gym"), err)
	}
}

func TestMoveRefusals(t *testing.T) {
	paused, twiceLate, loose := bill("paused", day(3, 25)), bill("late", day(3, 2)), bill("undated", time.Time{})
	paused.Paused, twiceLate.Cadence = true, domain.CadenceWeekly
	collected := bill("collected", day(1, 20))
	collected.Autopay = true
	_, api := setup(t, bill("gym", day(3, 25)), paused, twiceLate, loose, collected)
	for name, c := range map[string]struct {
		id      string
		due, to time.Time
		code    string
	}{
		"yesterday":            {"gym", day(3, 25), day(3, 17), ProblemMoveDay},
		"the day of the next":  {"gym", day(3, 25), day(4, 25), ProblemMoveDay},
		"a later payment":      {"gym", day(4, 25), day(4, 26), ProblemNotNext},
		"no payment":           {"gym", day(3, 26), day(3, 27), ProblemNotDue},
		"paused":               {"paused", day(3, 25), day(3, 27), ProblemPaused},
		"without a date":       {"undated", day(3, 25), day(3, 27), ProblemNoDate},
		"the next one is late": {"late", day(3, 2), day(3, 19), ProblemCannotMove},
		"long past":            {"collected", day(1, 20), day(3, 19), ProblemNotNext},
	} {
		_, err := api.Move(t.Context(), c.id, c.due, c.to)
		if err == nil {
			t.Errorf("%s: allowed", name)
			continue
		}
		refused(t, err, c.code)
	}
	_, err := api.Move(t.Context(), "gym", day(3, 25), day(4, 25))
	var problems *kernel.InvalidError
	if !errors.As(err, &problems) {
		t.Fatalf("%T", err)
	}
	if args := problems.Problems[0].Args; len(args) != 3 || args[1] != any(day(3, 18)) || args[2] != any(day(4, 24)) {
		t.Errorf("the allowed days: %v", args)
	}
	if _, err := api.Move(t.Context(), "gone", day(3, 25), day(3, 27)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an item that is gone: %v", err)
	}
	// What the biller collects has no late payments, so the next one is the first from today on.
	if _, err := api.Move(t.Context(), "collected", day(3, 20), day(3, 24)); err != nil {
		t.Errorf("collected: %v", err)
	}
}

// Whatever deals with a moved payment, it is dealt with once, under the day it had in the rhythm.
func TestAMovedPaymentIsDealtWithOnce(t *testing.T) {
	auto := bill("gym", day(3, 16))
	auto.Autopost = true
	for name, c := range map[string]struct {
		deal func(*testing.T, *kerneltest.Fixture, API) error
		want string
	}{
		"paid": {func(t *testing.T, _ *kerneltest.Fixture, api API) error {
			_, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 20)})
			return err
		}, "Mar 16 settled, Apr 16 open, May 16 open"},
		"marked": {func(t *testing.T, _ *kerneltest.Fixture, api API) error {
			_, err := api.MarkPaid(t.Context(), "recurring:gym", day(3, 20))
			return err
		}, "Mar 20 settled from Mar 16, Apr 16 open, May 16 open"},
		"skipped": {func(t *testing.T, _ *kerneltest.Fixture, api API) error {
			_, err := api.Skip(t.Context(), "gym", day(3, 20))
			return err
		}, "Mar 20 skipped from Mar 16, Apr 16 open, May 16 open"},
		"posted by itself": {func(t *testing.T, f *kerneltest.Fixture, api API) error {
			if early, err := api.PostDue(t.Context()); err != nil || early.Count != 0 {
				t.Errorf("posted before its day: %+v, %v", early, err)
			}
			f.Clock.Set(day(3, 20).Add(8 * time.Hour))
			posted, err := api.PostDue(t.Context())
			if posted.Count != 1 {
				t.Errorf("posted %+v", posted)
			}
			if rows := booked(t, f); len(rows) != 1 || !rows[0].Date.Equal(day(3, 20)) {
				t.Errorf("%+v", rows)
			}
			return err
		}, "Mar 16 settled, Apr 16 open, May 16 open"},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, auto)
			if _, err := api.Move(t.Context(), "gym", day(3, 16), day(3, 20)); err != nil {
				t.Fatal(err)
			}
			if err := c.deal(t, f, api); err != nil {
				t.Fatal(err)
			}
			if got := dueDays(t, api); got != c.want {
				t.Errorf("%s", got)
			}
			count := len(booked(t, f))
			f.Clock.Set(day(3, 22))
			if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 || len(booked(t, f)) != count {
				t.Errorf("it is booked again: %+v, %v", posted, err)
			}
			_, err := api.Move(t.Context(), "gym", day(3, 16), day(3, 24))
			if err == nil {
				t.Error("a payment that is dealt with can be moved")
			}
		})
	}
}

// A payment from the bank is found where the due date is now, and not where it was.
func TestMatchingFollowsAMove(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 10)))
	if _, err := api.Move(t.Context(), "gym", day(3, 10), day(3, 24)); err != nil {
		t.Fatal(err)
	}
	arrive(t, f, "early", day(3, 9), "Gym", -3000)
	if got := links(t, f); len(got) != 0 {
		t.Errorf("matched where it was: %v", got)
	}
	f.Clock.Set(day(3, 24))
	arrive(t, f, "bank", day(3, 23), "Gym", -3000)
	if got := links(t, f); len(got) != 1 {
		t.Errorf("matched: %v", got)
	}
	if got := dueDays(t, api); got != "Mar 24 settled from Mar 10, Apr 10 open, May 10 open" {
		t.Errorf("%s", got)
	}
}

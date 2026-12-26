// SPDX-License-Identifier: MIT

package recurring

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// These tests walk formal/recurring/Moved.tla alongside the real recurring commands (Move, Pay,
// MarkPaid, Skip, PostDue, Agenda). TLC checks every ordering of a few steps in the TLA+ model;
// here randomized traces and targeted guard checks verify that the Go kernel matches Moved.tla and
// enforces every guard tested by Moved.*.broken.cfg:
//   - KeepBetween (Moved.no-between.broken.cfg)
//   - OnlyNext    (Moved.any-payment.broken.cfg)
//   - DropUsed    (Moved.no-dropping.broken.cfg)
//   - FindName    (Moved.no-name.broken.cfg)
//   - LeaveOut    (Moved.no-leaving-out.broken.cfg)
//   - TakeIn      (Moved.no-taking-in.broken.cfg)

const (
	movedDates = 5
	movedEvery = 7
)

// movedRhythm returns Rhythm(o) for 0 <= o <= movedDates+1. Payment 1 is Mar 29, 2026, so weekly
// payments cross both the March/April and April/May month boundaries.
func movedRhythm(o int) time.Time {
	return day(3, 22).AddDate(0, 0, o*movedEvery)
}

// movedModel mirrors the state variables of formal/recurring/Moved.tla: today, next, moved, meant.
type movedModel struct {
	today time.Time
	next  int // 1-indexed payment index matching item.NextDue
	moved map[int]time.Time
	meant map[int]bool
}

func newMovedModel() *movedModel {
	return &movedModel{
		today: day(3, 23),
		next:  1,
		moved: map[int]time.Time{},
		meant: map[int]bool{},
	}
}

func (m *movedModel) dayOf(o int) time.Time {
	if d, ok := m.moved[o]; ok {
		return d
	}
	return movedRhythm(o)
}

func (m *movedModel) open(o int) bool {
	return o >= m.next && !m.meant[o]
}

func (m *movedModel) firstOpen() int {
	for o := m.next; o <= movedDates; o++ {
		if m.open(o) {
			return o
		}
	}
	return movedDates + 1
}

// after mirrors After(set) in Moved.tla: the first payment from next onward that is still open.
func (m *movedModel) after() int {
	n := m.next
	for n <= movedDates && m.meant[n] {
		n++
	}
	return n
}

func (m *movedModel) dropBefore(n int) {
	for p := range m.moved {
		if p < n {
			delete(m.moved, p)
		}
	}
}

// TestMovedFollowsTheSpecification walks the actions of formal/recurring/Moved.tla (DayPasses,
// Move, Deal via Pay/MarkPaid/Skip, and Book via PostDue) in randomized orders and checks all
// seven invariants (CountsOnce, TheRightOne, NothingForgotten, UsedUp, LeftBehind, OneLeft,
// OneADay) after every step.
func TestMovedFollowsTheSpecification(t *testing.T) {
	seen := map[string]int{}
	for run := range uint64(60) {
		rng := rand.New(rand.NewPCG(1301, run))
		start := bill("gym", movedRhythm(1))
		start.Cadence, start.Autopost = domain.CadenceWeekly, true
		f, api := setup(t, start)
		m := newMovedModel()
		f.Clock.Set(m.today)

		for range 30 {
			switch rng.IntN(10) {
			case 0, 1: // DayPasses
				nextDay := m.today.AddDate(0, 0, 1+rng.IntN(4))
				if nextDay.After(day(5, 5)) {
					continue
				}
				m.today = nextDay
				f.Clock.Set(m.today)
				seen["day passes"]++

			case 2, 3, 4: // Move(o, target) — tests OnlyNext, KeepBetween, DropUsed, FindName
				o := 1 + rng.IntN(movedDates)
				if fo := m.firstOpen(); fo <= movedDates && rng.IntN(2) == 0 {
					o = fo
				}
				low := movedRhythm(o - 1)
				span := 2*movedEvery + 3
				target := low.AddDate(0, 0, rng.IntN(span)-1)
				if rng.IntN(4) == 0 {
					target = movedRhythm(o) // put back on its rhythm day
				}
				before := f.Store.Dump()
				shownDay := m.dayOf(o)
				_, err := api.Move(t.Context(), "gym", shownDay, target)

				from := movedRhythm(o-1).AddDate(0, 0, 1)
				if from.Before(m.today) {
					from = m.today
				}
				to := movedRhythm(o+1).AddDate(0, 0, -1)

				switch {
				case !m.open(o):
					refused(t, err, ProblemNotDue)
					seen["move closed"]++
				case o != m.firstOpen():
					refused(t, err, ProblemNotNext)
					seen["move not next"]++
				case to.Before(from):
					refused(t, err, ProblemCannotMove)
					seen["move window closed"]++
				case target.Before(from) || target.After(to):
					refused(t, err, ProblemMoveDay)
					seen["move out of window"]++
				default:
					if err != nil {
						t.Fatalf("run %d: Move(%d shown %s -> %s) on %s failed: %v",
							run, o, shownDay.Format(time.DateOnly), target.Format(time.DateOnly), m.today.Format(time.DateOnly), err)
					}
					dropped := false
					for p := range m.moved {
						if p < o {
							delete(m.moved, p)
							dropped = true
						}
					}
					if dropped {
						seen["drop used"]++
					}
					if target.Equal(movedRhythm(o)) {
						delete(m.moved, o)
						seen["put back"]++
					} else {
						m.moved[o] = target
						seen["moved"]++
					}
				}
				if err != nil && !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("run %d: refused Move changed store", run)
				}

			case 5, 6, 7: // Deal(o, moveOn) — Pay, MarkPaid, or Skip using DayOf(o) (FindName)
				o := 1 + rng.IntN(movedDates)
				shownDay := m.dayOf(o)
				before := f.Store.Dump()
				if !m.open(o) {
					if rng.IntN(2) == 0 {
						_, err := api.Skip(t.Context(), "gym", shownDay)
						refused(t, err, ProblemNotDue)
						if !reflect.DeepEqual(before, f.Store.Dump()) {
							t.Fatalf("run %d: refused Skip changed store", run)
						}
						seen["skip closed"]++
					} else {
						paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: shownDay})
						if err != nil || !paid.Already || paid.Changed() {
							t.Fatalf("run %d: Pay on dealt %d = %+v, %v", run, o, paid, err)
						}
						if !reflect.DeepEqual(before, f.Store.Dump()) {
							t.Fatalf("run %d: Pay on dealt changed store", run)
						}
						seen["pay already"]++
					}
					break
				}
				switch rng.IntN(3) {
				case 0: // Pay: advances NextDue when o == next, keeps NextDue otherwise
					paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: shownDay})
					if err != nil || paid.Already || !paid.Changed() {
						t.Fatalf("run %d: Pay(%d shown %s) = %+v, %v", run, o, shownDay.Format(time.DateOnly), paid, err)
					}
					m.meant[o] = true
					if o == m.next {
						m.next = m.after()
						m.dropBefore(m.next)
						seen["pay next"]++
					} else {
						seen["pay later"]++
					}
				case 1: // MarkPaid: moveOn = FALSE, keeps move behind for undo
					if _, err := api.MarkPaid(t.Context(), bills.RecurringBill("gym"), shownDay); err != nil {
						t.Fatalf("run %d: MarkPaid(%d shown %s): %v", run, o, shownDay.Format(time.DateOnly), err)
					}
					m.meant[o] = true
					seen["mark paid"]++
				case 2: // Skip: moveOn = FALSE, keeps move behind for undo
					if _, err := api.Skip(t.Context(), "gym", shownDay); err != nil {
						t.Fatalf("run %d: Skip(%d shown %s): %v", run, o, shownDay.Format(time.DateOnly), err)
					}
					m.meant[o] = true
					seen["skip"]++
				}

			case 8, 9: // Book — PostDue books every open due date up to today
				posted, err := api.PostDue(t.Context())
				if err != nil {
					t.Fatalf("run %d: PostDue: %v", run, err)
				}
				// catchUp advances NextDue past what it books (and any earlier marked/skipped
				// payments before that booking), while keeping NextDue at a trailing marked/skipped
				// payment so that earlier command remains undoable.
				wantBooked := 0
				for {
					fo := m.firstOpen()
					if fo > movedDates || m.dayOf(fo).After(m.today) {
						break
					}
					m.meant[fo] = true
					m.next = fo + 1
					m.dropBefore(m.next)
					wantBooked++
				}
				if posted.Count < wantBooked {
					t.Fatalf("run %d: PostDue booked %d, expected at least %d (today %s)",
						run, posted.Count, wantBooked, m.today.Format(time.DateOnly))
				}
				if wantBooked > 0 {
					seen["booked"]++
				} else {
					seen["book none"]++
				}
			}

			checkMovedInvariants(t, f, api, m)
		}
	}

	for _, kind := range []string{
		"day passes", "moved", "put back", "drop used",
		"move closed", "move not next", "move out of window",
		"pay next", "pay later", "mark paid", "skip",
		"skip closed", "pay already", "booked",
	} {
		if seen[kind] < 5 {
			t.Errorf("%q happened %d times, want at least 5", kind, seen[kind])
		}
	}
}

// checkMovedInvariants asserts all seven invariants of formal/recurring/Moved.tla against the live
// kernel state and the shadow model.
func checkMovedInvariants(t *testing.T, f *kerneltest.Fixture, api API, m *movedModel) {
	t.Helper()
	stored := item(t, f, "gym")

	// NextDue matches shadow next (or beyond movedDates if PostDue booked payment 6+).
	if m.next <= movedDates && !stored.NextDue.Equal(movedRhythm(m.next)) {
		t.Fatalf("NextDue = %s, want %s", stored.NextDue.Format(time.DateOnly), movedRhythm(m.next).Format(time.DateOnly))
	}

	// UsedUp: every stored move is on or after NextDue.
	for _, mv := range stored.Moves {
		if mv.From.Before(stored.NextDue) {
			t.Fatalf("UsedUp violated: move %s->%s before NextDue %s",
				mv.From.Format(time.DateOnly), mv.To.Format(time.DateOnly), stored.NextDue.Format(time.DateOnly))
		}
	}

	// NothingForgotten: every payment before NextDue was dealt with.
	for o := 1; o <= movedDates; o++ {
		if movedRhythm(o).Before(stored.NextDue) && !m.meant[o] {
			t.Fatalf("NothingForgotten violated: payment %d (%s) is before NextDue %s but not dealt with",
				o, movedRhythm(o).Format(time.DateOnly), stored.NextDue.Format(time.DateOnly))
		}
	}

	// TheRightOne: dealt-with dates in storage equal {Rhythm(o) : o in meant}, with no moved
	// destination accidentally recorded as the key.
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		known, err := readDates(r)
		if err != nil {
			return struct{}{}, err
		}
		for o := 1; o <= movedDates; o++ {
			rhythm := movedRhythm(o)
			dealt, err := known.dealtWith("gym", rhythm)
			if err != nil {
				return struct{}{}, err
			}
			if dealt != m.meant[o] {
				t.Fatalf("TheRightOne violated: payment %d (%s) dealt=%v, want %v",
					o, rhythm.Format(time.DateOnly), dealt, m.meant[o])
			}
			if to, moved := m.moved[o]; moved && !to.Equal(rhythm) {
				if _, wrong := known.Marked[domain.OccurrenceKey(bills.RecurringBill("gym"), to)]; wrong {
					t.Fatalf("TheRightOne violated: moved destination %s was marked instead of rhythm %s",
						to.Format(time.DateOnly), rhythm.Format(time.DateOnly))
				}
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// LeftBehind: for every open payment o, ScheduledOn(DayOf(o)) == Rhythm(o).
	for o := 1; o <= movedDates; o++ {
		if !m.open(o) {
			continue
		}
		rhythm := movedRhythm(o)
		dayOf := stored.DayOf(rhythm)
		if !dayOf.Equal(m.dayOf(o)) {
			t.Fatalf("DayOf(%d) = %s, shadow wants %s", o, dayOf.Format(time.DateOnly), m.dayOf(o).Format(time.DateOnly))
		}
		if got := stored.ScheduledOn(dayOf); !got.Equal(rhythm) {
			t.Fatalf("LeftBehind violated: ScheduledOn(DayOf(%s)=%s) = %s",
				rhythm.Format(time.DateOnly), dayOf.Format(time.DateOnly), got.Format(time.DateOnly))
		}
	}

	// OneLeft: at most one dealt payment still has a move in stored.Moves.
	dealtMoves := 0
	for _, mv := range stored.Moves {
		for o := 1; o <= movedDates; o++ {
			if mv.From.Equal(movedRhythm(o)) && m.meant[o] {
				dealtMoves++
			}
		}
	}
	if dealtMoves > 1 {
		t.Fatalf("OneLeft violated: %d dealt payments still have moves: %+v", dealtMoves, stored.Moves)
	}

	// OneADay: no two open payments share a due day.
	openDays := map[time.Time]int{}
	for o := 1; o <= movedDates; o++ {
		if !m.open(o) {
			continue
		}
		d := stored.DayOf(movedRhythm(o))
		if prev, dup := openDays[d]; dup {
			t.Fatalf("OneADay violated: open payments %d and %d share day %s", prev, o, d.Format(time.DateOnly))
		}
		openDays[d] = o
	}

	// CountsOnce (LeaveOut + TakeIn): across disjoint monthly agendas covering Mar, Apr, May,
	// every payment 1..movedDates appears exactly once.
	months := [][2]time.Time{
		{day(3, 1), day(3, 31)},
		{day(4, 1), day(4, 30)},
		{day(5, 1), day(5, 31)},
	}
	counts := map[time.Time]int{}
	for _, span := range months {
		ag, err := agendaOf(t, api, span[0], span[1])
		if err != nil {
			t.Fatalf("Agenda(%s..%s): %v", span[0].Format(time.DateOnly), span[1].Format(time.DateOnly), err)
		}
		for _, d := range ag.Dues {
			if d.ItemID != "gym" {
				continue
			}
			counts[d.Named()]++
		}
	}
	for o := 1; o <= movedDates; o++ {
		rhythm := movedRhythm(o)
		if counts[rhythm] != 1 {
			t.Fatalf("CountsOnce violated: payment %d (%s, dayOf %s, dealt %v) listed %d times across Mar/Apr/May",
				o, rhythm.Format(time.DateOnly), stored.DayOf(rhythm).Format(time.DateOnly), m.meant[o], counts[rhythm])
		}
	}
}

// TestMovedGuardsMatchSpecification explicitly verifies every guard toggled off in
// formal/recurring/Moved.*.broken.cfg.
func TestMovedGuardsMatchSpecification(t *testing.T) {
	t.Run("KeepBetween (Moved.no-between.broken.cfg)", func(t *testing.T) {
		start := bill("gym", movedRhythm(1)) // Mar 29; prev Mar 22, next Apr 5
		start.Cadence = domain.CadenceWeekly
		f, api := setup(t, start)
		f.Clock.Set(day(3, 21)) // before prev rhythm day so both bounds are active

		for name, badDay := range map[string]time.Time{
			"before today":    day(3, 20),
			"on previous due": movedRhythm(0), // Mar 22
			"on next due":     movedRhythm(2), // Apr 5
			"after next due":  day(4, 6),
		} {
			before := f.Store.Dump()
			_, err := api.Move(t.Context(), "gym", movedRhythm(1), badDay)
			refused(t, err, ProblemMoveDay)
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("%s: refused Move changed store", name)
			}
		}
		// Boundary days (prev+1 = Mar 23, next-1 = Apr 4) succeed.
		if _, err := api.Move(t.Context(), "gym", movedRhythm(1), day(3, 23)); err != nil {
			t.Fatalf("prev+1 rejected: %v", err)
		}
		if _, err := api.Move(t.Context(), "gym", day(3, 23), day(4, 4)); err != nil {
			t.Fatalf("next-1 rejected: %v", err)
		}
	})

	t.Run("OnlyNext (Moved.any-payment.broken.cfg)", func(t *testing.T) {
		start := bill("gym", movedRhythm(1))
		start.Cadence = domain.CadenceWeekly
		f, api := setup(t, start)
		f.Clock.Set(day(3, 23))

		before := f.Store.Dump()
		_, err := api.Move(t.Context(), "gym", movedRhythm(2), day(4, 6))
		refused(t, err, ProblemNotNext)
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("refused non-next Move changed store")
		}
	})

	t.Run("DropUsed (Moved.no-dropping.broken.cfg)", func(t *testing.T) {
		start := bill("gym", movedRhythm(1)) // Mar 29
		start.Cadence = domain.CadenceWeekly
		f, api := setup(t, start)
		f.Clock.Set(day(3, 23))

		// Move payment 1 (Mar 29) -> Apr 3, then MarkPaid it (move stays for undo).
		if _, err := api.Move(t.Context(), "gym", movedRhythm(1), day(4, 3)); err != nil {
			t.Fatal(err)
		}
		if _, err := api.MarkPaid(t.Context(), bills.RecurringBill("gym"), day(4, 3)); err != nil {
			t.Fatal(err)
		}
		if len(item(t, f, "gym").Moves) != 1 {
			t.Fatalf("expected dealt move to stay for undo, got %+v", item(t, f, "gym").Moves)
		}

		// Now move payment 2 (Apr 5) onto Apr 3 — the exact day payment 1 used to occupy.
		// DropUsed MUST drop payment 1's old move so ScheduledOn(Apr 3) == Apr 5 (LeftBehind + OneLeft).
		if _, err := api.Move(t.Context(), "gym", movedRhythm(2), day(4, 3)); err != nil {
			t.Fatal(err)
		}
		got := item(t, f, "gym")
		if len(got.Moves) != 1 || !got.Moves[0].From.Equal(movedRhythm(2)) || !got.Moves[0].To.Equal(day(4, 3)) {
			t.Fatalf("DropUsed failed: moves = %+v", got.Moves)
		}
		if named := got.ScheduledOn(day(4, 3)); !named.Equal(movedRhythm(2)) {
			t.Fatalf("LeftBehind failed: ScheduledOn(Apr 3) = %s, want Apr 5", named.Format(time.DateOnly))
		}
	})

	t.Run("FindName (Moved.no-name.broken.cfg)", func(t *testing.T) {
		start := bill("gym", movedRhythm(1)) // Mar 29
		start.Cadence = domain.CadenceWeekly
		f, api := setup(t, start)
		f.Clock.Set(day(3, 23))

		if _, err := api.Move(t.Context(), "gym", movedRhythm(1), day(4, 2)); err != nil {
			t.Fatal(err)
		}
		// Deal with payment 1 via its displayed day Apr 2; storage must record Mar 29, not Apr 2.
		if _, err := api.MarkPaid(t.Context(), bills.RecurringBill("gym"), day(4, 2)); err != nil {
			t.Fatal(err)
		}
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			known, err := readDates(r)
			if err != nil {
				return struct{}{}, err
			}
			dealt, err := known.dealtWith("gym", movedRhythm(1))
			if err != nil || !dealt {
				t.Fatalf("rhythm day Mar 29 not marked dealt: %v, %v", dealt, err)
			}
			if _, wrong := known.Marked[domain.OccurrenceKey(bills.RecurringBill("gym"), day(4, 2))]; wrong {
				t.Fatal("moved day Apr 2 was stored instead of rhythm day Mar 29")
			}
			return struct{}{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("LeaveOut and TakeIn (Moved.no-leaving-out.broken.cfg & Moved.no-taking-in.broken.cfg)", func(t *testing.T) {
		start := bill("gym", movedRhythm(1)) // Mar 29 (March)
		start.Cadence = domain.CadenceWeekly
		f, api := setup(t, start)
		f.Clock.Set(day(3, 23))

		// Move Mar 29 across month boundary into April (Apr 2).
		if _, err := api.Move(t.Context(), "gym", movedRhythm(1), day(4, 2)); err != nil {
			t.Fatal(err)
		}
		mar, err := agendaOf(t, api, day(3, 1), day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		apr, err := agendaOf(t, api, day(4, 1), day(4, 30))
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range mar.Dues {
			if d.ItemID == "gym" && d.Named().Equal(movedRhythm(1)) {
				t.Fatalf("LeaveOut violated: moved payment Mar 29 still listed in March: %+v", d)
			}
		}
		takenIn := 0
		for _, d := range apr.Dues {
			if d.ItemID == "gym" && d.Named().Equal(movedRhythm(1)) && d.Day.Equal(day(4, 2)) {
				takenIn++
			}
		}
		if takenIn != 1 {
			t.Fatalf("TakeIn violated: moved payment Mar 29->Apr 2 listed %d times in April", takenIn)
		}
	})
}

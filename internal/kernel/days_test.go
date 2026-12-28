// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func refusedDay(err error) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && invalid.Problems[0].Code == kernel.ProblemDay
}

// A year of five digits cannot be stored. Whoever entered it is told so, and nothing changes.
func TestADayThatCannotBeKeptIsRefusedInWords(t *testing.T) {
	f := kerneltest.New(t)
	for _, year := range []int{-300, 12026} {
		far := time.Date(year, time.March, 1, 0, 0, 0, 0, time.UTC)
		for name, write := range map[string]func(*kernel.Tx) error{
			"put":    func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Due: far}) },
			"create": func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Tasks, domain.Task{ID: "t", Due: far}) },
			"inside another value": func(tx *kernel.Tx) error {
				s, err := kernel.Settings(tx)
				if err != nil {
					return err
				}
				s.FXUpdatedAt = map[string]time.Time{"EUR": far}
				return kernel.PutSettings(tx, s)
			},
		} {
			_, err := f.Do(t.Context(), kernel.Command{Name: "test.day", Needs: kernel.EditRecords, Plan: write})
			if !refusedDay(err) {
				t.Errorf("%s in the year %d: got %v, want %s", name, year, err, kernel.ProblemDay)
			}
		}
		if !refusedDay(kernel.CheckDay("day", far)) {
			t.Errorf("CheckDay let the year %d pass", year)
		}
	}
	if left := kerneltest.All(t, f, kernel.Tasks); len(left) != 0 {
		t.Errorf("a refused command left %v", left)
	}
}

// A mistyped year is refused wherever it stands in a record. A record that has one already, from an older
// version of the app, can still be changed in every other way.
func TestAMistypedYearIsRefusedInEveryRecord(t *testing.T) {
	f := kerneltest.New(t)
	put := func(write func(*kernel.Tx) error) error {
		_, err := f.Do(t.Context(), kernel.Command{Name: "test.day", Needs: kernel.EditRecords, Plan: write})
		return err
	}
	for _, year := range []int{2, 202, 1899, 2201, 9999} {
		far := time.Date(year, time.March, 1, 0, 0, 0, 0, time.UTC)
		for name, write := range map[string]func(*kernel.Tx) error{
			"a day": func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Due: far}) },
			"a list": func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Moves: []domain.GoalMove{{Day: far}}})
			},
			"a map": func(tx *kernel.Tx) error {
				s, err := kernel.Settings(tx)
				if err != nil {
					return err
				}
				s.FXUpdatedAt = map[string]time.Time{"EUR": far}
				return kernel.PutSettings(tx, s)
			},
		} {
			if err := put(write); !refusedDay(err) {
				t.Errorf("%s in the year %d: got %v, want %s", name, year, err, kernel.ProblemDay)
			}
		}
		old := domain.Task{ID: "old", Due: far}
		kerneltest.Seed(t, f, kernel.Tasks, old)
		old.Title = "Renamed"
		if err := put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, old) }); err != nil {
			t.Errorf("a task that is due in the year %d already cannot be renamed: %v", year, err)
		}
	}
}

func TestOnlyTheYearsOfAHouseholdFit(t *testing.T) {
	on := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	for day, fits := range map[time.Time]bool{
		{}: true, on(1899, 12, 31): false, on(1900, 1, 1): true, on(2200, 12, 31): true, on(2201, 1, 1): false,
	} {
		if err := kernel.CheckDay("day", day); refusedDay(err) == fits {
			t.Errorf("%v: %v", day, err)
		}
	}
}

// SPDX-License-Identifier: MIT

package made_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/money"
)

const cardsKey = "cashflux:wb-cards"

// A card of an earlier version stays with its goal when the goal goes and another one is left with its name. What nobody
// can read stays as it is, and so does everything whose names mean what they did.
func TestCardsOfAnEarlierVersionStayWithTheirGoal(t *testing.T) {
	for name, one := range map[string]struct {
		card, removed string
		changes       bool
	}{
		"its goal goes":         {`{"Card":{"nodes":[{"id":"n","props":{"formula":"goal_trip_target"}}]}}`, "z", true},
		"another goal goes":     {`{"Card":{"nodes":[{"id":"n","props":{"formula":"goal_trip_target"}}]}}`, "a", false},
		"nobody can read it":    {`{"Card":{"formula":"goal_trip_target"`, "z", false},
		"it is about no goal":   {`{"Card":{"formula":"net_worth"}}`, "z", false},
		"there are none at all": {"", "z", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = append(c.Reactions, made.KeepNames()) })
			day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "a", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(100000, "USD"), CurrentAmount: money.New(0, "USD"), CreatedAt: day.AddDate(0, 0, 1)}, domain.Goal{ID: "z", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(100000, "USD"), CurrentAmount: money.New(0, "USD"), CreatedAt: day})
			if one.card != "" {
				f.Store.Write(t, "appkv", cardsKey, one.card)
			}
			before := f.Store.Dump()
			done, err := f.Do(t.Context(), kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Goals, one.removed)
				return err
			}})
			if err != nil {
				t.Fatal(err)
			}
			now, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
				raw, _, err := kernel.Stored(r, kernel.Values, cardsKey)
				return raw, err
			})
			if err != nil || (now != one.card) != one.changes || one.changes && !strings.Contains(now, `"goal_trip__`) {
				t.Errorf("the cards are %s, %v", now, err)
			}
			if _, err := f.Undo(t.Context(), done); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("Undo is not exact: %v", err)
			}
		})
	}
}

// What is saved belongs to its goal at once, also in the command that makes the goal, and saving it again changes nothing.
func TestSavedFormulasBelongToTheirGoalAtOnce(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = append(c.Reactions, made.KeepNames()) })
	save := func(formula string) []byte {
		t.Helper()
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.save", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(100000, "USD"), CurrentAmount: money.New(0, "USD")}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Molecules, domain.Molecule{Name: "half", Formula: formula})
		}}); err != nil {
			t.Fatal(err)
		}
		all, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Molecule, error) { return kernel.List(r, kernel.Molecules) })
		if err != nil {
			t.Fatal(err)
		}
		return []byte(all[0].Formula)
	}
	first := save("goal_trip_target / 2")
	if !bytes.HasPrefix(first, []byte("goal_trip__")) || !bytes.HasSuffix(first, []byte("_target / 2")) {
		t.Errorf("saved is %s", first)
	}
	if again := save(string(first)); !bytes.Equal(first, again) {
		t.Errorf("saved again it is %s", again)
	}
}

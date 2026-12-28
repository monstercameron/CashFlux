// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// errandLife is how long an errand that nobody took on stays worth doing. A question about last
// week answers nothing any more.
const errandLife = 7 * 24 * time.Hour

// How far an errand got is kept apart from the run it belongs to. Taking a purchase back also takes
// back the run it started, and that would be refused if the run had changed since.
const (
	errandBegun = "begun"
	errandDone  = "done"
)

func errandKey(runID string, place int) string {
	return "workflow-errand:" + runID + ":" + strconv.Itoa(place)
}

func isErrand(effect workflow.Effect) bool { return effect.State == workflow.EffectWaiting }

func (s service) Errands(ctx context.Context) ([]Errand, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Errand, error) {
		runs, err := kernel.List(r, kernel.WorkflowRuns)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(runs, func(a, b workflow.Run) int {
			at, _ := runTime(a)
			bt, _ := runTime(b)
			return cmp.Or(at.Compare(bt), cmp.Compare(a.ID, b.ID))
		})
		var out []Errand
		for _, run := range runs {
			for place, effect := range run.Effects {
				if !isErrand(effect) || lapsed(run, s.k.Now()) {
					continue
				}
				_, known, err := kernel.Value(r, kernel.Values, errandKey(run.ID, place))
				if err != nil {
					return nil, err
				}
				if !known {
					out = append(out, Errand{RunID: run.ID, Place: place, Kind: effect.Kind, Question: effect.Prompt})
				}
			}
		}
		return out, nil
	})
}

func lapsed(run workflow.Run, now time.Time) bool {
	at, _ := runTime(run)
	return now.Sub(at) > errandLife
}

func (s service) Begin(ctx context.Context, errand Errand) (kernel.Receipt, error) {
	return s.do(ctx, "begin-errand", kernel.Automatic, func(tx *kernel.Tx) error {
		run, err := kernel.Require(tx, kernel.WorkflowRuns, errand.RunID)
		if err != nil {
			return err
		}
		if errand.Place < 0 || errand.Place >= len(run.Effects) || !isErrand(run.Effects[errand.Place]) {
			return fmt.Errorf("%w: %w", kernel.ErrNotFound, errErrand)
		}
		key := errandKey(errand.RunID, errand.Place)
		if _, begun, err := kernel.Value(tx, kernel.Values, key); err != nil || begun {
			return cmp.Or(err, kernel.ErrConflict)
		}
		if run.Effects[errand.Place].Kind == workflow.ActionAgentRun {
			return kernel.SetValue(tx, kernel.Values, key, errandBegun)
		}
		// An earlier version left other work as errands too. All of it is done in this step, as in a run of today.
		e := newEngine(tx, s.book)
		e.titles, e.changed = map[string]bool{}, map[string]domain.Transaction{}
		run.Effects = slices.Clone(run.Effects)
		do, err := e.effect(run, errand.Place)
		if err != nil {
			return err
		}
		if do != nil {
			if err := do(); err != nil {
				return err
			}
		}
		return kernel.SetValue(tx, kernel.Values, key, cmp.Or(run.Effects[errand.Place].Problem, errandDone))
	})
}

func (s service) Finish(ctx context.Context, errand Errand, problem string) (kernel.Receipt, error) {
	return s.do(ctx, "finish-errand", kernel.Automatic, func(tx *kernel.Tx) error {
		key := errandKey(errand.RunID, errand.Place)
		state, _, err := kernel.Value(tx, kernel.Values, key)
		if err != nil {
			return err
		}
		if state != errandBegun {
			return kernel.ErrConflict
		}
		return kernel.SetValue(tx, kernel.Values, key, cmp.Or(problem, errandDone))
	})
}

// errandState says how far an errand got, for the page.
func errandState(r kernel.Reader, run workflow.Run, place int, now time.Time) (workflow.EffectState, string, error) {
	state, known, err := kernel.Value(r, kernel.Values, errandKey(run.ID, place))
	switch {
	case err != nil:
		return "", "", err
	case !known && lapsed(run, now):
		return workflow.EffectFailed, ProblemLapsed, nil
	case !known:
		return workflow.EffectWaiting, "", nil
	case state == errandDone:
		return workflow.EffectDone, "", nil
	case state == ProblemNoneOver, state == ProblemAlreadySo:
		return workflow.EffectSkipped, state, nil
	case state != errandBegun:
		return workflow.EffectFailed, state, nil
	case lapsed(run, now):
		return workflow.EffectFailed, ProblemUnfinished, nil
	default:
		return workflow.EffectStarted, "", nil
	}
}

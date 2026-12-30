// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	engine "github.com/monstercameron/CashFlux/internal/rules"
)

// Whatever the rules and the transactions: the first rule that fits decides, a pass does what its
// trial says and nothing the second time, and undo brings the earlier categories back. When somebody
// has edited one of the transactions since, undo is refused as a whole and leaves that edit alone.
func TestAnyRulesOnAnyTransactions(t *testing.T) {
	words := []string{"Alpha", "Bravo", "Delta", "Echo"}
	filed, decided := 0, 0
	for round := range uint64(80) {
		dice := rand.New(rand.NewPCG(424, round))
		f, api := household(t)
		for _, id := range []string{"uber", "shell"} {
			must[kernel.Receipt](t)(api.Remove(t.Context(), id))
		}
		var list []engine.Rule
		for i := range 1 + dice.IntN(5) {
			list = append(list, engine.Rule{ID: fmt.Sprint("r", i), Match: words[dice.IntN(4)], SetCategoryID: []string{"food", "out", "ride"}[dice.IntN(3)], Order: i})
		}
		// They are saved in another order than they run in.
		for _, i := range dice.Perm(len(list)) {
			kerneltest.Seed(t, f, kernel.Rules, list[i])
		}
		first := map[string]string{} // by transaction, the category of the first rule that fits
		for i := range 12 {
			id := fmt.Sprint("t", i)
			payee := words[dice.IntN(4)] + " " + words[dice.IntN(4)]
			x := spent(id, today.AddDate(0, 0, -dice.IntN(60)), payee, []string{"", "", "food", "ride"}[dice.IntN(4)], 1+dice.Int64N(9000))
			x.Reviewed = dice.IntN(5) == 0
			kerneltest.Seed(t, f, kernel.Transactions, x)
			if at := slices.IndexFunc(list, func(r engine.Rule) bool { return strings.Contains(payee, r.Match) }); at >= 0 {
				first[id] = list[at].SetCategoryID
				decided++
			}
		}

		past := rules.Past{How: []rules.How{rules.Fill, rules.Change}[dice.IntN(2)]}
		before, saved := f.Store.Dump(), kerneltest.All(t, f, kernel.Transactions)
		trial := must[rules.PastTrial](t)(api.TryPast(t.Context(), past))
		receipt := must[kernel.Receipt](t)(api.FilePast(t.Context(), past))
		asListed(t, f, trial.List, saved)
		if len(receipt.Changes) != trial.Changes {
			t.Errorf("round %d: %d changed, and the trial said %d", round, len(receipt.Changes), trial.Changes)
		}
		for _, was := range saved {
			want := was.CategoryID
			if category, ok := first[was.ID]; ok && !was.Reviewed && (want == "" || past.How == rules.Change) {
				want = category
			}
			if got := stored(t, f, was.ID).CategoryID; got != want {
				t.Errorf("round %d: %s, %q, went from %q to %q, want %q", round, was.ID, was.Payee, was.CategoryID, got, want)
			}
		}
		if again := must[kernel.Receipt](t)(api.FilePast(t.Context(), past)); again.Changed() {
			t.Errorf("round %d: the second time changed something", round)
		}
		if !receipt.Changed() {
			continue
		}
		filed++
		if dice.IntN(2) == 0 {
			must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("round %d: undo left something behind", round)
			}
			continue
		}
		edited := stored(t, f, receipt.Changes[dice.IntN(len(receipt.Changes))].ID)
		if edited.CategoryID == "out" {
			edited.CategoryID = "food"
		} else {
			edited.CategoryID = "out"
		}
		kerneltest.Seed(t, f, kernel.Transactions, edited)
		now := f.Store.Dump()
		if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(now, f.Store.Dump()) {
			t.Errorf("round %d: undo after an edit: %v", round, err)
		}
	}
	if filed < 40 || decided < 200 {
		t.Errorf("only %d passes changed something, and %d transactions had a rule", filed, decided)
	}
}

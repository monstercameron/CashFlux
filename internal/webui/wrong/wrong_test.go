// SPDX-License-Identifier: MIT

package wrong

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
)

// Every value that the app can name has a sentence.
func TestEveryWordHasASentence(t *testing.T) {
	for _, word := range unusable.Words {
		if Copy.Messages["web.wrong.saved."+string(word)] == "" {
			t.Errorf("%s has no sentence", word)
		}
	}
	for _, kind := range []unusable.Kind{unusable.Rate, unusable.Entry, unusable.Entry + ".noName", unusable.Goal, unusable.Goal + ".noName", unusable.Waiting, unusable.Waiting + ".noName", unusable.Budget, unusable.Budget + ".noName"} {
		if Copy.Messages["web.wrong."+string(kind)] == "" {
			t.Errorf("%s has no sentence", kind)
		}
	}
	if got, want := len(Copy.Messages), len(unusable.Words)+10; got != want {
		t.Errorf("%d texts, want %d: one belongs to nothing", got, want)
	}
}

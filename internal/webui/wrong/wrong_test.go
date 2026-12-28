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
	if got, want := len(Copy.Messages), len(unusable.Words)+2; got != want {
		t.Errorf("%d texts, want %d: one belongs to nothing", got, want)
	}
}

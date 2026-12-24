// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"
)

// The numbers in the promises are the ones requests are made with.
func TestPromisesNameTheRealNumbers(t *testing.T) {
	var numbers []any
	for _, p := range Promises() {
		if p.Title.Code != p.Text.Code+".title" {
			t.Errorf("%+v", p)
		}
		numbers = append(numbers, p.Text.Args...)
	}
	if !slices.Equal(numbers, []any{sentTurns, sentMonths, sentPayments, hiddenDigits, hiddenDigits}) {
		t.Errorf("%v", numbers)
	}
	for name, want := range map[string]string{
		"Card 12345 of 123456": "Card 12345 of …", "12-34-56": "…", "1234 5678 x": "… x", "5 - 7 pm": "5 - 7 pm", "Shop 24": "Shop 24",
	} {
		if got := clean(name); got != want {
			t.Errorf("%q became %q", name, got)
		}
	}
}

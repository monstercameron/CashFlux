// SPDX-License-Identifier: MIT

package rulesuggest

import (
	"reflect"
	"testing"
)

func refCrossing(habits map[string]*habit) map[string]bool {
	out := make(map[string]bool)
	for longer, h := range habits {
		if !h.settled() {
			continue
		}
		letters := []rune(longer)
		for from := range letters {
			if from > 0 && (isAlphaNum(letters[from-1])) {
				continue
			}
			for to := from + 1; to <= len(letters); to++ {
				short, ok := habits[string(letters[from:to])]
				if ok && to-from < len(letters) && (short.CategoryID != h.CategoryID || !short.settled()) {
					out[string(letters[from:to])] = true
				}
			}
		}
	}
	return out
}

func isAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func TestSpeed2CrossingParity(t *testing.T) {
	habits := map[string]*habit{
		"uber":        {Idea: Idea{Text: "Uber", CategoryID: "rides", Agree: 5, Seen: 5}},
		"uber eats":   {Idea: Idea{Text: "Uber Eats", CategoryID: "food", Agree: 5, Seen: 5}},
		"eats":        {Idea: Idea{Text: "Eats", CategoryID: "food", Agree: 5, Seen: 5}},
		"ber":         {Idea: Idea{Text: "Ber", CategoryID: "other", Agree: 5, Seen: 5}},
		"coffee shop": {Idea: Idea{Text: "Coffee Shop", CategoryID: "cafe", Agree: 4, Seen: 5}},
		"coffee":      {Idea: Idea{Text: "Coffee", CategoryID: "cafe", Agree: 1, Seen: 4}},
		"amazon":      {Idea: Idea{Text: "Amazon", CategoryID: "shop", Agree: 5, Seen: 5}},
		"amazon mkt":  {Idea: Idea{Text: "Amazon Mkt", CategoryID: "shop", Agree: 5, Seen: 5}},
	}
	got := crossing(habits)
	want := refCrossing(habits)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("crossing mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

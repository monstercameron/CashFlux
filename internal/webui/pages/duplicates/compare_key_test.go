// SPDX-License-Identifier: MIT

package duplicates

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
)

func TestComparisonKeyIgnoresOnPointerAddresses(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }
	makeComp := func(qOn, cOn, sOn, lOn *bool) duplicates.Comparison {
		return duplicates.Comparison{
			Ticked: []string{"t1", "t2"},
			Questions: []duplicates.Question{{
				Field: duplicates.FieldReports,
				Options: []duplicates.Option{{
					TransactionIDs: []string{"t1"},
					Value:          duplicates.Value{On: qOn},
				}},
			}},
			Carried: []duplicates.Carried{{Kind: duplicates.CarriedValue, Field: duplicates.FieldReports, Value: duplicates.Value{On: cOn}}},
			Shared:  []duplicates.Carried{{Kind: duplicates.CarriedValue, Field: duplicates.FieldReports, Value: duplicates.Value{On: sOn}}},
			Lines: []duplicates.Line{{
				Field:  duplicates.FieldReports,
				Match:  duplicates.MatchDiffers,
				Values: []duplicates.Value{{On: lOn}},
			}},
		}
	}
	a := makeComp(boolPtr(true), boolPtr(false), boolPtr(true), boolPtr(false))
	b := makeComp(boolPtr(true), boolPtr(false), boolPtr(true), boolPtr(false))
	if a.Questions[0].Options[0].Value.On == b.Questions[0].Options[0].Value.On {
		t.Fatal("test setup: expected distinct *bool pointers")
	}
	if comparisonKey(false, a) != comparisonKey(false, b) {
		t.Fatal("equal comparisons with freshly allocated *bool pointers produced different keys")
	}
	if comparisonKey(false, a) == comparisonKey(false, makeComp(boolPtr(false), boolPtr(false), boolPtr(true), boolPtr(false))) {
		t.Fatal("expected different key when Question Value.On flips")
	}
	if comparisonKey(false, a) == comparisonKey(false, makeComp(boolPtr(true), nil, boolPtr(true), boolPtr(false))) {
		t.Fatal("expected different key when Carried Value.On changes from *false to nil")
	}
	if valueKey(duplicates.Value{On: nil}) == valueKey(duplicates.Value{On: boolPtr(false)}) {
		t.Fatal("expected valueKey to distinguish nil from *false")
	}
}

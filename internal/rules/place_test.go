// SPDX-License-Identifier: MIT

package rules

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func ids(rs []Rule) []string {
	var out []string
	for _, r := range NewList(rs, "USD").Rules() {
		out = append(out, r.ID)
	}
	return out
}

// saved returns the rules after some were saved.
func saved(rs, save []Rule) []Rule {
	out := slices.Clone(rs)
	for _, r := range save {
		if i := slices.IndexFunc(out, func(o Rule) bool { return o.ID == r.ID }); i >= 0 {
			out[i] = r
		} else {
			out = append(out, r)
		}
	}
	return out
}

func TestAdd(t *testing.T) {
	food := func(id, match string) Rule { return Rule{ID: id, Match: match, SetCategoryID: "food"} }
	first := []Rule{food("uber", "Uber"), food("shell", "Shell")}
	first[1].Order = 1
	tests := map[string]struct {
		rs    []Rule
		r     Rule
		want  []string
		above string
	}{
		"the first":                 {nil, food("a", "Aldi"), []string{"a"}, ""},
		"last":                      {first, food("a", "Aldi"), []string{"uber", "shell", "a"}, ""},
		"above the one that has it": {first, food("eats", "Uber Eats"), []string{"eats", "uber", "shell"}, "uber"},
		"between":                   {first, food("pump", "Shell pump"), []string{"uber", "pump", "shell"}, "shell"},
		"it does more":              {first, Rule{ID: "t", Match: "Uber Eats", SetCategoryID: "food", SetTags: []string{"x"}}, []string{"uber", "shell", "t"}, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			save, above := Add(test.rs, test.r, "USD")
			if got := ids(saved(test.rs, save)); !slices.Equal(got, test.want) || above != test.above || save[0].ID != test.r.ID {
				t.Errorf("got %v above %q, want %v above %q", got, above, test.want, test.above)
			}
		})
	}
}

func TestAddLeavesTheOthersAsTheyAreStored(t *testing.T) {
	amount := Rule{ID: "a", SetCategoryID: "food", Conditions: []RuleCondition{{Field: ConditionFieldAmount, Op: ConditionOpGt, Value: "5"}}}
	save, _ := Add([]Rule{amount, amount}, Rule{ID: "b", Match: "x", SetCategoryID: "food", Order: 7}, "USD")
	for _, r := range save {
		if r.ID == "a" && !reflect.DeepEqual(r.Conditions, amount.Conditions) {
			t.Errorf("a currency was written into %+v", r)
		}
	}
}

func TestMove(t *testing.T) {
	seed := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var rs []Rule
		for i := range 1 + seed.IntN(6) {
			rs = append(rs, Rule{ID: strconv.Itoa(i), Order: []int{0, 1, 2, 3, gap, 2 * gap, math.MaxInt32, math.MinInt32}[seed.IntN(8)]})
		}
		before := ids(rs)
		from, to := seed.IntN(len(rs)), seed.IntN(len(rs)+1)
		want := slices.Insert(slices.Clone(before), to, "")
		target := want[to:][min(1, len(want)-to-1)]
		want[slices.Index(want, before[from])] = "-"
		want[slices.Index(want, "")] = before[from]
		want = slices.DeleteFunc(want, func(id string) bool { return id == "-" })
		after := saved(rs, Move(rs, before[from], target))
		if got := ids(after); !slices.Equal(got, want) {
			t.Fatalf("%v: moved %d to %d: got %v, want %v", rs, from, to, got, want)
		}
		if again := Move(after, before[from], target); again != nil {
			t.Fatalf("%v: moving %d to %d twice changed something", rs, from, to)
		}
	}
	rs := []Rule{{ID: "a", Order: gap}, {ID: "b", Order: 2 * gap}, {ID: "c", Order: 3 * gap}}
	if save := Move(rs, "c", "a"); len(save) != 1 {
		t.Errorf("%d rules changed for one move", len(save))
	}
	if Move(rs, "gone", "a") != nil || Move(rs, "a", "gone") != nil {
		t.Error("moved a rule that is not there")
	}
}

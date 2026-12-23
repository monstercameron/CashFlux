// SPDX-License-Identifier: MIT

package formula

import (
	"fmt"
	"testing"
)

// A sum that is exactly at a limit is neither over nor below it, whatever binary rounding makes of the
// two amounts. A cent more or less is.
func TestASumAtItsLimit(t *testing.T) {
	want := map[int]map[string]bool{
		-1: {"<": true, "<=": true, "==": false, "!=": true, ">=": false, ">": false},
		0:  {"<": false, "<=": true, "==": true, "!=": false, ">=": true, ">": false},
		1:  {"<": false, "<=": false, "==": false, "!=": true, ">=": true, ">": true},
	}
	for _, large := range []int{0, 10_000_000_00, 5_000_000_000_00} {
		for a := large + 1; a <= large+90; a++ {
			for b := 1; b <= 90; b++ {
				for apart, says := range want {
					env := Env{Vars: map[string]float64{"a": float64(a) / 100, "b": float64(b) / 100, "limit": float64(a+b-apart) / 100}}
					for op, is := range says {
						got, err := Eval(fmt.Sprintf("a + b %s limit", op), env)
						if err != nil || got != is {
							t.Fatalf("%v + %v %s %v is %v, %v, want %v", env.Vars["a"], env.Vars["b"], op, env.Vars["limit"], got, err, is)
						}
					}
				}
			}
		}
	}
	// What is left of two large amounts carries their rounding.
	if got, err := Eval("a - b == 0.30", Env{Vars: map[string]float64{"a": 1_000_000.30, "b": 1_000_000}}); err != nil || got != true {
		t.Errorf("1,000,000.30 - 1,000,000.00 == 0.30 is %v, %v", got, err)
	}
	if got, err := Eval("a * a == 5", Env{Vars: map[string]float64{"a": 1e200}}); err != nil || got != false {
		t.Errorf("a number that is too large == 5 is %v, %v", got, err)
	}
}

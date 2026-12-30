// SPDX-License-Identifier: MIT

package formula

import (
	"fmt"
	"math"
	"strings"
)

func evalCall(c Call, env Env) (Value, error) {
	// if/and/or evaluate lazily, before the eager argument pass below: the
	// untaken branch of a guard must not run, or the natural zero-guard idiom —
	// if(count == 0, 0, total / count) — errors on the division it guards.
	switch c.Name {
	case "if":
		return evalIf(c, env)
	case "and":
		// and(a, b, …) — true when every argument is truthy, stopping at the
		// first falsy one. The language has no && operator; this is how a
		// workflow condition (or any formula) expresses a conjunction:
		// and(txn_abs > 100, contains(txn_payee, "uber")).
		return evalUntil(false, c, env)
	case "or":
		// or(a, b, …) — true when any argument is truthy, stopping there.
		return evalUntil(true, c, env)
	}

	args := make([]Value, len(c.Args))
	for i, a := range c.Args {
		v, err := eval(a, env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	if f, ok := numeric[c.Name]; ok {
		return f.call(c.Name, args)
	}
	switch c.Name {
	case "sum", "avg", "min", "max":
		return aggregate(c.Name, args)
	case "count":
		return float64(len(args)), nil
	case "not":
		// not(a) — logical negation of a truthy value.
		if err := takes(c.Name, 1, args); err != nil {
			return nil, err
		}
		return !truthy(args[0]), nil
	case "contains":
		return contains(args)
	case "lower":
		return lower(args)
	}
	return nil, fmt.Errorf("formula: unknown function %q", c.Name)
}

func evalIf(c Call, env Env) (Value, error) {
	if len(c.Args) != 3 {
		return nil, fmt.Errorf("formula: if() takes 3 arguments")
	}
	cond, err := eval(c.Args[0], env)
	if err != nil {
		return nil, err
	}
	if truthy(cond) {
		return eval(c.Args[1], env)
	}
	return eval(c.Args[2], env)
}

// evalUntil evaluates the arguments of and() and or() up to the first one that settles the answer.
func evalUntil(settles bool, c Call, env Env) (Value, error) {
	if len(c.Args) < 2 {
		return nil, fmt.Errorf("formula: %s() needs at least 2 arguments", c.Name)
	}
	for _, a := range c.Args {
		v, err := eval(a, env)
		if err != nil {
			return nil, err
		}
		if truthy(v) == settles {
			return settles, nil
		}
	}
	return !settles, nil
}

// takes is an error unless there are exactly want arguments.
func takes(name string, want int, args []Value) error {
	switch {
	case len(args) == want:
		return nil
	case want == 1:
		return fmt.Errorf("formula: %s() takes 1 argument", name)
	}
	return fmt.Errorf("formula: %s() takes %d arguments", name, want)
}

// numericFunc makes a number from a fixed count of numbers, three at most.
type numericFunc struct {
	takes int
	of    func(a [3]float64) float64
}

var numeric = map[string]numericFunc{
	"abs":   {1, func(a [3]float64) float64 { return math.Abs(a[0]) }},
	"round": {1, func(a [3]float64) float64 { return math.Round(a[0]) }},
	"floor": {1, func(a [3]float64) float64 { return math.Floor(a[0]) }},
	"ceil":  {1, func(a [3]float64) float64 { return math.Ceil(a[0]) }},
	// clamp(value, lo, hi) → value bounded to [lo, hi]. The readable way to keep a
	// derived figure (e.g. a savings-rate %) within sensible bounds.
	"clamp": {3, func(a [3]float64) float64 {
		v, lo, hi := a[0], a[1], a[2]
		if lo > hi {
			lo, hi = hi, lo
		}
		return math.Max(lo, math.Min(hi, v))
	}},
	// safediv(a, b, fallback) → a/b, or fallback when the division can't
	// produce a finite number (b zero or NaN, or a non-finite quotient).
	// The guarded division every ratio KPI needs (savings rate,
	// utilization, …) — its whole contract is "never garbage".
	"safediv": {3, func(a [3]float64) float64 {
		q := a[0] / a[1]
		if a[1] == 0 || math.IsNaN(q) || math.IsInf(q, 0) {
			return a[2]
		}
		return q
	}},
}

func (f numericFunc) call(name string, args []Value) (Value, error) {
	if err := takes(name, f.takes, args); err != nil {
		return nil, err
	}
	var numbers [3]float64
	for i, a := range args {
		n, err := asNumber(a)
		if err != nil {
			return nil, err
		}
		numbers[i] = n
	}
	return f.of(numbers), nil
}

// aggregate makes one number of any count of them. Only sum() has an answer without any.
func aggregate(name string, args []Value) (Value, error) {
	if len(args) == 0 && name != "sum" {
		return nil, fmt.Errorf("formula: %s() needs at least one argument", name)
	}
	var total, least, most float64
	for i, a := range args {
		n, err := asNumber(a)
		if err != nil {
			return nil, fmt.Errorf("formula: %s() expects numbers", name)
		}
		total += n
		if i == 0 || n < least {
			least = n
		}
		if i == 0 || n > most {
			most = n
		}
	}
	switch name {
	case "min":
		return least, nil
	case "max":
		return most, nil
	case "avg":
		return total / float64(len(args)), nil
	}
	return total, nil
}

// contains(haystack, needle) → case-insensitive substring test; the
// everyday matcher for payee/description rules ("merchant" in payee).
func contains(args []Value) (Value, error) {
	if err := takes("contains", 2, args); err != nil {
		return nil, err
	}
	hay, ok1 := args[0].(string)
	needle, ok2 := args[1].(string)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("formula: contains() expects strings")
	}
	return strings.Contains(strings.ToLower(hay), strings.ToLower(needle)), nil
}

func lower(args []Value) (Value, error) {
	if err := takes("lower", 1, args); err != nil {
		return nil, err
	}
	s, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("formula: lower() expects a string")
	}
	return strings.ToLower(s), nil
}

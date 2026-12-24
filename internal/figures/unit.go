// SPDX-License-Identifier: MIT

package figures

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/formula"
)

// same returns the unit of two values that stand for the same kind of thing: both sides of a
// comparison, or both results of if(). A typed number takes the unit of the other side.
func same(a, b Unit) (Unit, bool) {
	switch {
	case a == b:
		return a, true
	case a == Typed && (b == Amount || b == Number):
		return b, true
	case b == Typed && (a == Amount || a == Number):
		return a, true
	case counts(a) && counts(b):
		return Number, true
	}
	return 0, false
}

// Fit reports whether two values can be compared or measured against each other.
func Fit(a, b Unit) bool {
	_, ok := same(a, b)
	return ok
}

// counts reports whether a unit is a number that is no amount.
func counts(u Unit) bool { return u == Typed || u == Number || u == YesNo }

// calculate returns the unit of a sum or a difference.
func calculate(a, b Unit) (Unit, bool) {
	unit, ok := same(a, b)
	if !ok || unit == Words || unit == Month {
		return 0, false
	}
	return plain(unit), true
}

// plain is the unit of a value in a calculation, where yes and no are 1 and 0.
func plain(u Unit) Unit {
	if u == YesNo {
		return Number
	}
	return u
}

// misfit says why values of these units do not go together. A text or a month in a calculation is a
// mistake of its own and no mix of money and numbers.
func misfit(units ...Unit) Reason {
	if slices.Contains(units, Words) || slices.Contains(units, Month) {
		return Unreadable
	}
	return Mixed
}

func multiply(a, b Unit) (Unit, bool) {
	a, b = plain(a), plain(b)
	switch {
	case a == Amount && counts(b), b == Amount && counts(a):
		return Amount, true
	case a == Typed && b == Typed:
		return Typed, true
	case counts(a) && counts(b):
		return Number, true
	}
	return 0, false
}

func divide(a, b Unit) (Unit, bool) {
	a, b = plain(a), plain(b)
	switch {
	case b == Amount && (a == Amount || a == Typed):
		return Number, true
	case a == Amount && counts(b):
		return Amount, true
	case a == Typed && b == Typed:
		return Typed, true
	case counts(a) && counts(b):
		return Number, true
	}
	return 0, false
}

// unitOf returns the unit of a part of a formula, without working it out. A part that no value of
// today reaches is checked as well.
func unitOf(n formula.Node, book Book) (Unit, error) {
	switch v := n.(type) {
	case formula.NumberLit:
		return Typed, nil
	case formula.StringLit:
		return Words, nil
	case formula.Ident:
		unit, err := book.Unit(v.Name)
		return unit, inside(err, v.Where())
	case formula.Unary:
		x, err := unitOf(v.X, book)
		if err != nil {
			return 0, err
		}
		if x == Words || x == Month {
			return 0, problem(Unreadable, v.Where())
		}
		return plain(x), nil
	case formula.Binary:
		return unitOfBinary(v, book)
	case formula.Call:
		return unitOfCall(v, book)
	}
	return 0, &Problem{Reason: Unreadable}
}

func unitOfBinary(b formula.Binary, book Book) (Unit, error) {
	l, err := unitOf(b.L, book)
	if err != nil {
		return 0, err
	}
	r, err := unitOf(b.R, book)
	if err != nil {
		return 0, err
	}
	var unit Unit
	var ok bool
	switch b.Op {
	case "+", "-", "%":
		unit, ok = calculate(l, r)
	case "*":
		unit, ok = multiply(l, r)
	case "/":
		unit, ok = divide(l, r)
	case "==", "!=":
		_, ok = same(l, r)
		unit = YesNo
	default:
		unit, ok = same(l, r)
		ok = ok && unit != Words
		unit = YesNo
	}
	if !ok {
		return 0, problem(misfit(l, r), b.Where())
	}
	return unit, nil
}

// arguments says how many a function takes. most is -1 when there is no limit.
type arguments struct{ least, most int }

var functions = map[string]arguments{
	"sum": {0, -1}, "avg": {1, -1}, "min": {1, -1}, "max": {1, -1}, "count": {0, -1},
	"abs": {1, 1}, "round": {1, 1}, "floor": {1, 1}, "ceil": {1, 1},
	"clamp": {3, 3}, "safediv": {3, 3}, "if": {3, 3},
	"and": {2, -1}, "or": {2, -1}, "not": {1, 1}, "contains": {2, 2}, "lower": {1, 1},
}

func unitOfCall(c formula.Call, book Book) (Unit, error) {
	takes, known := functions[c.Name]
	if !known || len(c.Args) < takes.least || takes.most >= 0 && len(c.Args) > takes.most {
		return 0, problem(Unreadable, c.Where())
	}
	units := make([]Unit, len(c.Args))
	for i, arg := range c.Args {
		unit, err := unitOf(arg, book)
		if err != nil {
			return 0, err
		}
		units[i] = unit
	}
	unit, ok := result(c.Name, units)
	switch {
	case !ok && (c.Name == "contains" || c.Name == "lower"):
		return 0, problem(Unreadable, c.Where())
	case !ok:
		return 0, problem(misfit(units...), c.Where())
	}
	return unit, nil
}

// result returns the unit of what a function gives for values of these units.
func result(name string, units []Unit) (Unit, bool) {
	switch name {
	case "count":
		return Number, true
	case "and", "or", "not":
		return YesNo, true
	case "contains":
		return YesNo, units[0] == Words && units[1] == Words
	case "lower":
		return Words, units[0] == Words
	case "if":
		return same(units[1], units[2])
	case "safediv":
		quotient, ok := divide(units[0], units[1])
		if !ok {
			return 0, false
		}
		return calculate(quotient, units[2])
	}
	// The others give a value of the unit that all their arguments have.
	unit := Typed
	for _, u := range units {
		var ok bool
		if unit, ok = same(unit, plain(u)); !ok {
			return 0, false
		}
	}
	return unit, true
}

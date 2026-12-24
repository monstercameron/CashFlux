// SPDX-License-Identifier: MIT

// Package figures works out the figures a household writes itself: the formulas of its own figures,
// tiles, notes and first sentences of pages, and the conditions of its workflows.
//
// It computes with exact fractions and rounds once, when a value is shown. Before anything is worked
// out it checks the units: an amount and a number of things cannot be added, compared or measured
// against each other. A number typed in a formula takes the unit of what it stands beside, so that
// "income - 500" is 500 of the main currency.
//
// formal/lean/CashFlux/StudioFigures.lean proves that a formula which passes the check means the
// same in dollars as in cents, and that a formula which adds an amount to a count never passes.
package figures

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Unit is what a value counts.
type Unit uint8

const (
	// Typed is a number written in a formula, or one worked out from such numbers only. It takes the
	// unit of what it stands beside and is a Number by itself.
	Typed Unit = iota
	// Amount is money in the main currency.
	Amount
	// Number is a count, a share, a score or a percentage.
	Number
	// YesNo is true or false. In a calculation it counts as the number 1 or 0.
	YesNo
	// Words is a text.
	Words
	// Month is a calendar month. Months can be compared and nothing else.
	Month
)

// Value is a figure, worked out exactly.
type Value struct {
	Unit Unit
	// exact holds an amount in major units, a number, 1 or 0 for yes or no, and for a month the
	// number of months since year 0. It is never changed.
	exact *big.Rat
	text  string
	// Missing are the currencies, sorted and without repeats, without an exchange rate, whose amounts
	// are left out.
	Missing []string
}

// Money returns an amount of minor units as a value. decimals is how many the main currency has.
func Money(minor int64, decimals int, missing ...string) Value {
	return Value{Unit: Amount, exact: new(big.Rat).SetFrac(big.NewInt(minor), powerOfTen(decimals)), Missing: union(missing, nil)}
}

// Count returns a whole number.
func Count(n int) Value { return Value{Unit: Number, exact: new(big.Rat).SetInt64(int64(n))} }

// Ratio returns num/den as a number.
func Ratio(num, den int64) (Value, error) {
	if den == 0 {
		return Value{}, money.ErrDivisionByZero
	}
	return Value{Unit: Number, exact: big.NewRat(num, den)}, nil
}

// Bool returns yes or no.
func Bool(yes bool) Value {
	v := Value{Unit: YesNo, exact: new(big.Rat)}
	if yes {
		v.exact.SetInt64(1)
	}
	return v
}

// Text returns a text.
func Text(s string) Value { return Value{Unit: Words, exact: new(big.Rat), text: s} }

// InMonth returns the calendar month of a day.
func InMonth(day time.Time) Value {
	return Value{Unit: Month, exact: new(big.Rat).SetInt64(int64(day.Year())*12 + int64(day.Month()) - 1)}
}

// Sign returns -1, 0 or 1. It is 0 for a text.
func (v Value) Sign() int {
	if v.exact == nil {
		return 0
	}
	return v.exact.Sign()
}

// Yes reports whether a value is true: a number or an amount other than zero, or a text that is not
// empty.
func (v Value) Yes() bool {
	if v.Unit == Words {
		return v.text != ""
	}
	return v.Sign() != 0
}

// String returns the text of a value of the unit Words, and otherwise the exact fraction, for a log.
func (v Value) String() string {
	if v.Unit == Words {
		return v.text
	}
	return v.rat().RatString()
}

// Float returns the nearest plain number, an amount in major units, for conditions, which compare
// such numbers. Nothing that is shown or stored comes from it.
func (v Value) Float() float64 {
	f, _ := v.rat().Float64()
	return f
}

// Minor returns an amount in minor units of a currency with that many decimals, rounded half away
// from zero.
func (v Value) Minor(decimals int) (int64, error) { return v.rounded(powerOfTen(decimals)) }

// Hundredths returns a hundred times the value, rounded half away from zero: 1250 for 12.5.
func (v Value) Hundredths() (int64, error) { return v.rounded(powerOfTen(2)) }

// FirstDay returns the first day of a value of the unit Month.
func (v Value) FirstDay(where *time.Location) time.Time {
	months := v.rat().Num().Int64()
	return time.Date(int(months/12), time.Month(months%12+1), 1, 0, 0, 0, 0, where)
}

// UsedPercent returns how much of a target the value is in whole percent, rounded down and never
// below 0. It is false for a target that is zero or less, of which nothing can be a share.
func (v Value) UsedPercent(target Value) (int, bool) {
	if target.Sign() <= 0 {
		return 0, false
	}
	if v.Sign() <= 0 {
		return 0, true
	}
	share := new(big.Rat).Quo(v.rat(), target.rat())
	whole := floor(share.Mul(share, big.NewRat(100, 1)))
	if !whole.IsInt64() || whole.Int64() > mostPercent {
		return mostPercent, true
	}
	return int(whole.Int64()), true
}

// mostPercent is where UsedPercent stops counting.
const mostPercent = 1_000_000

// Minus returns v-w, which have to be of units that fit.
func (v Value) Minus(w Value) (Value, error) {
	unit, ok := calculate(v.Unit, w.Unit)
	if !ok {
		return Value{}, &Problem{Reason: Mixed}
	}
	return Value{Unit: unit, exact: new(big.Rat).Sub(v.rat(), w.rat()), Missing: union(v.Missing, w.Missing)}, nil
}

// As returns a number that was typed as the unit of what it stands beside. Any other value stays as it
// is.
func (v Value) As(unit Unit) Value {
	if v.Unit == Typed && (unit == Amount || unit == Number) {
		v.Unit = unit
	}
	return v
}

// Plus returns v+w, which have to be of units that fit.
func (v Value) Plus(w Value) (Value, error) {
	unit, ok := calculate(v.Unit, w.Unit)
	if !ok {
		return Value{}, &Problem{Reason: Mixed}
	}
	return Value{Unit: unit, exact: new(big.Rat).Add(v.rat(), w.rat()), Missing: union(v.Missing, w.Missing)}, nil
}

// Over returns a part of n equal ones, exactly.
func (v Value) Over(n int) (Value, error) {
	if n == 0 {
		return Value{}, &Problem{Reason: Zero}
	}
	return Value{Unit: v.Unit, exact: new(big.Rat).Quo(v.rat(), new(big.Rat).SetInt64(int64(n))), Missing: v.Missing}, nil
}

// Size returns the value without its sign.
func (v Value) Size() Value {
	return Value{Unit: v.Unit, exact: new(big.Rat).Abs(v.rat()), Missing: v.Missing}
}

// Compare returns -1, 0 or 1 as v is less than, equal to or more than w. Their units have to fit.
func (v Value) Compare(w Value) int { return v.rat().Cmp(w.rat()) }

func (v Value) rat() *big.Rat {
	if v.exact == nil {
		return new(big.Rat)
	}
	return v.exact
}

func (v Value) rounded(units *big.Int) (int64, error) {
	scaled := new(big.Rat).Mul(v.rat(), new(big.Rat).SetInt(units))
	whole := halfAway(scaled)
	if !whole.IsInt64() {
		return 0, fmt.Errorf("figures: %s is too large: %w", scaled.FloatString(0), money.ErrOverflow)
	}
	return whole.Int64(), nil
}

// halfAway rounds to a whole number, halves away from zero.
func halfAway(r *big.Rat) *big.Int {
	num := new(big.Int).Abs(r.Num())
	num.Lsh(num, 1).Add(num, r.Denom())
	num.Quo(num, new(big.Int).Lsh(r.Denom(), 1))
	if r.Sign() < 0 {
		num.Neg(num)
	}
	return num
}

// floor rounds down. Div rounds down for the positive denominator that a Rat has.
func floor(r *big.Rat) *big.Int { return new(big.Int).Div(r.Num(), r.Denom()) }

func powerOfTen(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// union returns the currencies of both lists, sorted and without repeats, and nil for none.
func union(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}

// Reason says why a formula has no value.
type Reason string

const (
	// Unreadable is a formula that breaks off, names a function that does not exist or gives one the
	// wrong things.
	Unreadable Reason = "unreadable"
	// Unknown is a name that no figure has: Problem.Name.
	Unknown Reason = "unknown"
	// Mixed is an amount and a number added, compared or measured against each other.
	Mixed Reason = "mixed"
	// Zero is a division by zero.
	Zero Reason = "zero"
	// Circle is a figure that uses itself, also through others.
	Circle Reason = "circle"
	// TooLarge is a number with more digits than anybody needs.
	TooLarge Reason = "tooLarge"
	// NoValue is a figure that CashFlux could not work out: Problem.Name.
	NoValue Reason = "noValue"
)

// Problem is why a formula has no value, and where in it. Start and End count characters, End not
// included; both are 0 when it is about the whole formula.
type Problem struct {
	Reason     Reason
	Name       string
	Start, End int
}

// Error implements error.
func (p *Problem) Error() string {
	if p.Name != "" {
		return fmt.Sprintf("figures: %s: %s", p.Reason, p.Name)
	}
	return "figures: " + string(p.Reason)
}

// ProblemOf returns the problem in an error, or nil.
func ProblemOf(err error) *Problem {
	var p *Problem
	errors.As(err, &p)
	return p
}

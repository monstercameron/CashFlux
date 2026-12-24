// SPDX-License-Identifier: MIT

package figures

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/formula"
)

// Book holds the figures a formula can name. Both methods report a *Problem.
type Book interface {
	// Unit returns what a figure counts, whether it has a value today or not.
	Unit(name string) (Unit, error)
	// Value returns a figure's value.
	Value(name string) (Value, error)
}

// Formula is a formula that has been read.
type Formula struct {
	source string
	root   formula.Node
}

// Read reads a formula. The error is a *Problem that says where it breaks off.
func Read(source string) (Formula, error) {
	root, err := formula.Parse(source)
	if err != nil {
		p := &Problem{Reason: Unreadable}
		var at *formula.Error
		if errors.As(err, &at) && at.Pos >= 0 && at.Pos < len(source) {
			p.Start, p.End = at.Pos, at.Pos+1
		}
		return Formula{}, inCharacters(p, source)
	}
	return Formula{source: source, root: root}, nil
}

// String returns the formula as it was typed.
func (f Formula) String() string { return f.source }

// Names returns the figures a formula names, in their order and without repeats.
func (f Formula) Names() []string {
	var names []string
	seen := map[string]bool{}
	var walk func(formula.Node)
	walk = func(n formula.Node) {
		switch v := n.(type) {
		case formula.Ident:
			if !seen[v.Name] {
				seen[v.Name] = true
				names = append(names, v.Name)
			}
		case formula.Unary:
			walk(v.X)
		case formula.Binary:
			walk(v.L)
			walk(v.R)
		case formula.Call:
			for _, arg := range v.Args {
				walk(arg)
			}
		}
	}
	walk(f.root)
	return names
}

// IsName reports whether a formula is nothing but the name of a figure.
func IsName(source string) bool {
	f, err := Read(source)
	if err != nil {
		return false
	}
	_, ok := f.root.(formula.Ident)
	return ok
}

// Unit returns what the formula's value counts, and a *Problem when it names a figure that does not
// exist or puts together what does not fit. It does not depend on the values of today.
func (f Formula) Unit(book Book) (Unit, error) {
	unit, err := unitOf(f.root, book)
	return unit, inCharacters(err, f.source)
}

// Work returns the value of the formula. The error is a *Problem.
func (f Formula) Work(book Book) (Value, error) {
	unit, err := unitOf(f.root, book)
	if err != nil {
		return Value{}, inCharacters(err, f.source)
	}
	w := work{book: book}
	v, err := w.value(f.root)
	if err != nil {
		return Value{}, inCharacters(err, f.source)
	}
	return Value{Unit: unit, exact: v.exact, text: v.text, Missing: w.missing}, nil
}

// work is one calculation. The units have been checked before it starts.
type work struct {
	book    Book
	missing []string
}

// raw is a value on the way. For a text, exact is nil.
type raw struct {
	exact *big.Rat
	text  string
}

func (r raw) yes() bool {
	if r.exact == nil {
		return r.text != ""
	}
	return r.exact.Sign() != 0
}

func yesNo(yes bool) raw {
	if yes {
		return raw{exact: big.NewRat(1, 1)}
	}
	return raw{exact: new(big.Rat)}
}

func (w *work) value(n formula.Node) (raw, error) {
	switch v := n.(type) {
	case formula.NumberLit:
		return literal(v)
	case formula.StringLit:
		return raw{text: v.Value}, nil
	case formula.Ident:
		found, err := w.book.Value(v.Name)
		if err != nil {
			return raw{}, inside(err, v.Where())
		}
		w.missing = union(w.missing, found.Missing)
		if found.Unit == Words {
			return raw{text: found.text}, nil
		}
		return raw{exact: found.rat()}, nil
	case formula.Unary:
		x, err := w.value(v.X)
		if err != nil || v.Op != "-" {
			return x, err
		}
		return raw{exact: new(big.Rat).Neg(x.exact)}, nil
	case formula.Binary:
		return w.binary(v)
	case formula.Call:
		return w.call(v)
	}
	return raw{}, &Problem{Reason: Unreadable}
}

func (w *work) binary(b formula.Binary) (raw, error) {
	l, err := w.value(b.L)
	if err != nil {
		return raw{}, err
	}
	r, err := w.value(b.R)
	if err != nil {
		return raw{}, err
	}
	switch b.Op {
	case "+":
		return sized(new(big.Rat).Add(l.exact, r.exact), b)
	case "-":
		return sized(new(big.Rat).Sub(l.exact, r.exact), b)
	case "*":
		return sized(new(big.Rat).Mul(l.exact, r.exact), b)
	case "/", "%":
		if r.exact.Sign() == 0 {
			return raw{}, problem(Zero, b.Where())
		}
		quotient := new(big.Rat).Quo(l.exact, r.exact)
		if b.Op == "/" {
			return sized(quotient, b)
		}
		// What is left after taking the right side away as often as it fits, with the sign of the left.
		times := new(big.Rat).SetInt(new(big.Int).Quo(quotient.Num(), quotient.Denom()))
		return sized(new(big.Rat).Sub(l.exact, times.Mul(times, r.exact)), b)
	}
	order := 0
	if l.exact == nil {
		order = strings.Compare(l.text, r.text)
	} else {
		order = l.exact.Cmp(r.exact)
	}
	return yesNo(compared(b.Op, order)), nil
}

func compared(op string, order int) bool {
	switch op {
	case "==":
		return order == 0
	case "!=":
		return order != 0
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	default:
		return order >= 0
	}
}

func (w *work) call(c formula.Call) (raw, error) {
	switch c.Name {
	case "if":
		test, err := w.value(c.Args[0])
		if err != nil {
			return raw{}, err
		}
		// Only the result that is taken is worked out: the other one may divide by zero.
		if test.yes() {
			return w.value(c.Args[1])
		}
		return w.value(c.Args[2])
	case "and", "or":
		for _, arg := range c.Args {
			v, err := w.value(arg)
			if err != nil {
				return raw{}, err
			}
			if v.yes() == (c.Name == "or") {
				return yesNo(c.Name == "or"), nil
			}
		}
		return yesNo(c.Name == "and"), nil
	}
	args := make([]raw, len(c.Args))
	for i, arg := range c.Args {
		v, err := w.value(arg)
		if err != nil {
			return raw{}, err
		}
		args[i] = v
	}
	switch c.Name {
	case "count":
		return raw{exact: new(big.Rat).SetInt64(int64(len(args)))}, nil
	case "not":
		return yesNo(!args[0].yes()), nil
	case "contains":
		return yesNo(strings.Contains(strings.ToLower(args[0].text), strings.ToLower(args[1].text))), nil
	case "lower":
		return raw{text: strings.ToLower(args[0].text)}, nil
	}
	return sized(numeric(c.Name, args), c)
}

// numeric works out the functions of numbers.
func numeric(name string, args []raw) *big.Rat {
	switch name {
	case "sum", "avg":
		total := new(big.Rat)
		for _, arg := range args {
			total.Add(total, arg.exact)
		}
		if name == "avg" {
			total.Quo(total, new(big.Rat).SetInt64(int64(len(args))))
		}
		return total
	case "min", "max":
		best := args[0].exact
		for _, arg := range args[1:] {
			if order := arg.exact.Cmp(best); name == "min" && order < 0 || name == "max" && order > 0 {
				best = arg.exact
			}
		}
		return best
	case "abs":
		return new(big.Rat).Abs(args[0].exact)
	case "round":
		return new(big.Rat).SetInt(halfAway(args[0].exact))
	case "floor":
		return new(big.Rat).SetInt(floor(args[0].exact))
	case "ceil":
		down := floor(new(big.Rat).Neg(args[0].exact))
		return new(big.Rat).SetInt(down.Neg(down))
	case "clamp":
		low, high := args[1].exact, args[2].exact
		if low.Cmp(high) > 0 {
			low, high = high, low
		}
		switch {
		case args[0].exact.Cmp(low) < 0:
			return low
		case args[0].exact.Cmp(high) > 0:
			return high
		}
		return args[0].exact
	default: // safediv
		if args[1].exact.Sign() == 0 {
			return args[2].exact
		}
		return new(big.Rat).Quo(args[0].exact, args[1].exact)
	}
}

// mostBits limits how long a number can get. Figures that multiply each other would otherwise double
// its length with every step.
const mostBits = 4096

// sized returns a number that is not too long.
func sized(r *big.Rat, n interface{ Where() formula.Span }) (raw, error) {
	if r.Num().BitLen() > mostBits || r.Denom().BitLen() > mostBits {
		return raw{}, problem(TooLarge, n.Where())
	}
	return raw{exact: r}, nil
}

// mostExponent is the largest power of ten that can be typed.
const mostExponent = 400

// literal reads a number as the decimal number that was typed.
func literal(n formula.NumberLit) (raw, error) {
	if at := strings.IndexAny(n.Text, "eE"); at >= 0 {
		if power, err := strconv.Atoi(n.Text[at+1:]); err != nil || power > mostExponent || power < -mostExponent {
			return raw{}, problem(TooLarge, n.Where())
		}
	}
	exact, ok := new(big.Rat).SetString(n.Text)
	if !ok {
		return raw{}, problem(Unreadable, n.Where())
	}
	return sized(exact, n)
}

func problem(reason Reason, where formula.Span) *Problem {
	return &Problem{Reason: reason, Start: where.Start, End: where.End}
}

// inside says of a figure's problem where the figure stands in the formula that names it.
func inside(err error, where formula.Span) error {
	if err == nil {
		return nil
	}
	p := ProblemOf(err)
	if p == nil {
		return err
	}
	return &Problem{Reason: p.Reason, Name: p.Name, Start: where.Start, End: where.End}
}

// inCharacters turns the places of a problem from bytes into characters.
func inCharacters(err error, source string) error {
	p := ProblemOf(err)
	if p == nil {
		return err
	}
	return &Problem{
		Reason: p.Reason, Name: p.Name,
		Start: utf8.RuneCountInString(source[:p.Start]), End: utf8.RuneCountInString(source[:p.End]),
	}
}

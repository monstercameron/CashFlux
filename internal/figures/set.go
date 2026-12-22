// SPDX-License-Identifier: MIT

package figures

// Definition is a figure with a formula.
type Definition struct{ Name, Formula string }

// Set is the figures of one moment: values that were read from the records, and figures with a
// formula, which are worked out when somebody asks for them and only once. The order of the
// definitions does not matter. A Set is for one goroutine.
type Set struct {
	values   map[string]Value
	missing  map[string]Unit
	formulas map[string]*defined
}

// defined is a figure with a formula and what is known of it so far.
type defined struct {
	formula       Formula
	unread        error
	unit          Unit
	value         Value
	unitErr, err  error
	unitAt, valAt progress
}

type progress uint8

const (
	untouched progress = iota
	busy
	done
)

// NewSet returns a set of values and definitions. A value wins over a definition with its name, and
// of two definitions the last one counts.
func NewSet(values map[string]Value, definitions ...Definition) *Set {
	s := &Set{values: values, missing: map[string]Unit{}, formulas: make(map[string]*defined, len(definitions))}
	for _, d := range definitions {
		read, err := Read(d.Formula)
		s.formulas[d.Name] = &defined{formula: read, unread: err}
	}
	return s
}

// Without records a figure that exists and that could not be worked out, so that a formula which
// names it has no value instead of counting it as zero.
func (s *Set) Without(name string, unit Unit) { s.missing[name] = unit }

// Unit returns what a figure counts.
func (s *Set) Unit(name string) (Unit, error) {
	if unit, ok := s.missing[name]; ok {
		return unit, nil
	}
	if v, ok := s.values[name]; ok {
		return v.Unit, nil
	}
	d, ok := s.formulas[name]
	switch {
	case !ok:
		return 0, &Problem{Reason: Unknown, Name: name}
	case d.unread != nil:
		return 0, d.unread
	case d.unitAt == busy:
		return 0, &Problem{Reason: Circle, Name: name}
	case d.unitAt == untouched:
		d.unitAt = busy
		d.unit, d.unitErr = d.formula.Unit(s)
		d.unitAt = done
	}
	return d.unit, d.unitErr
}

// Value returns a figure's value.
func (s *Set) Value(name string) (Value, error) {
	if _, ok := s.missing[name]; ok {
		return Value{}, &Problem{Reason: NoValue, Name: name}
	}
	if v, ok := s.values[name]; ok {
		return v, nil
	}
	// The unit is checked first, and with it whether the figure exists and is in no circle.
	if _, err := s.Unit(name); err != nil {
		return Value{}, err
	}
	d := s.formulas[name]
	if d.valAt == untouched {
		d.value, d.err = d.formula.Work(s)
		d.valAt = done
	}
	return d.value, d.err
}

// Definition returns the formula of a figure, and false for one that is read from the records.
func (s *Set) Definition(name string) (Formula, bool) {
	if _, ok := s.values[name]; ok {
		return Formula{}, false
	}
	d, ok := s.formulas[name]
	if !ok || d.unread != nil {
		return Formula{}, false
	}
	return d.formula, true
}

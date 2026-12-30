// SPDX-License-Identifier: MIT

package figures

// Definition is a figure with a formula.
type Definition struct{ Name, Formula string }

// Set is the figures of one moment: values that were read from the records, and figures with a
// formula, which are worked out when somebody asks for them and only once. The order of the
// definitions does not matter. A Set is for one goroutine.
type Set struct {
	values  map[string]Value
	missing map[string]gap
	// definitions are the figures with a formula by their names, and formulas those that somebody asked
	// for so far. Sets of several months share the first.
	definitions map[string]definition
	formulas    map[string]*defined
	unread      unread
	// whole answers for the names in ofWhole, nil when there are none.
	whole   *Set
	ofWhole map[string]bool
	// calls knows the names that belong to one record for good.
	calls Calls
}

// unread are figures that are read from the records when somebody asks for a value, each together with
// the others of its group.
type unread struct {
	// of has the group of each figure. Sets of several months share it.
	of map[string]slot
	// read has a function for each group that reads it. It is nil once that is done.
	read []func()
}

// slot is where an unread figure belongs.
type slot struct {
	group int
	unit  Unit
}

// find returns the group of a figure that is still to be read.
func (u unread) find(name string) (slot, bool) {
	at, ok := u.of[name]
	return at, ok && u.read[at.group] != nil
}

// definition is a Definition whose formula has been read.
type definition struct {
	name    string
	formula Formula
	err     error
}

func readAll(definitions []Definition) []definition {
	out := make([]definition, len(definitions))
	for i, d := range definitions {
		out[i].name = d.Name
		out[i].formula, out[i].err = Read(d.Formula)
	}
	return out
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

// byName has definitions by their names. Of two with one name the last one counts.
func byName(definitions []definition) map[string]definition {
	out := make(map[string]definition, len(definitions))
	for _, d := range definitions {
		out[d.name] = d
	}
	return out
}

// NewSet returns a set of values and definitions. A value wins over a definition with its name, and
// of two definitions the last one counts.
func NewSet(values map[string]Value, definitions ...Definition) *Set {
	return newSet(values, byName(readAll(definitions)))
}

func newSet(values map[string]Value, definitions map[string]definition) *Set {
	return &Set{values: values, missing: map[string]gap{}, definitions: definitions, formulas: map[string]*defined{}}
}

// formula returns a figure with a formula and what is known of it so far.
func (s *Set) formula(name string) (*defined, bool) {
	if d, ok := s.formulas[name]; ok {
		return d, true
	}
	from, ok := s.definitions[name]
	if !ok {
		return nil, false
	}
	d := &defined{formula: from.formula, unread: from.err}
	s.formulas[name] = d
	return d, true
}

// Without records a figure that exists and that could not be worked out, so that a formula which
// names it has no value instead of counting it as zero. currencies are those whose missing exchange rate is why.
func (s *Set) Without(name string, unit Unit, currencies ...string) {
	s.missing[name] = gap{unit: unit, currencies: currencies}
}

// gap is a figure without a value: what it counts, and the currencies whose missing exchange rate is the reason.
type gap struct {
	unit       Unit
	currencies []string
}

// Lacks returns the currencies without an exchange rate that a figure has no value for. It has none
// when there is another reason.
func (s *Set) Lacks(name string) []string {
	name = s.calls.Today(name)
	if s.ofWhole[name] {
		return s.whole.Lacks(name)
	}
	return s.missing[name].currencies
}

// Unit returns what a figure counts.
func (s *Set) Unit(name string) (Unit, error) {
	name = s.calls.Today(name)
	if s.ofWhole[name] {
		return s.whole.Unit(name)
	}
	if without, ok := s.missing[name]; ok {
		return without.unit, nil
	}
	if later, ok := s.unread.find(name); ok {
		return later.unit, nil
	}
	if v, ok := s.values[name]; ok {
		return v.Unit, nil
	}
	d, ok := s.formula(name)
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
	name = s.calls.Today(name)
	if s.ofWhole[name] {
		return s.whole.Value(name)
	}
	if later, ok := s.unread.find(name); ok {
		read := s.unread.read[later.group]
		s.unread.read[later.group] = nil
		read()
	}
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
	d, _ := s.formula(name)
	if d.valAt == untouched {
		d.value, d.err = d.formula.Work(s)
		d.valAt = done
	}
	return d.value, d.err
}

// Definition returns the formula of a figure, and false for one that is read from the records.
func (s *Set) Definition(name string) (Formula, bool) {
	name = s.calls.Today(name)
	if s.ofWhole[name] {
		return s.whole.Definition(name)
	}
	if _, ok := s.values[name]; ok {
		return Formula{}, false
	}
	if _, ok := s.unread.find(name); ok {
		return Formula{}, false
	}
	d, ok := s.definitions[name]
	if !ok || d.err != nil {
		return Formula{}, false
	}
	return d.formula, true
}

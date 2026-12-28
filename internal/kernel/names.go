// SPDX-License-Identifier: MIT

package kernel

import (
	"reflect"
	"strings"
	"unicode"
)

// ProblemUnseen means that a name holds only characters that nobody can see, such as a space of no width.
const ProblemUnseen = "kernel.problem.unseen"

// checkNames refuses a record whose name or title shows nothing and was not there before. A command that
// asks for a name asks whether it is empty, and such a name is not: it would be a line without a word.
func checkNames[T any](tx *Tx, c Collection[T], value T) error {
	for _, field := range [...]string{"Name", "Title"} {
		name := textOf(value, field)
		if name == "" || Seen(name) {
			continue
		}
		before, _, err := Get(tx, c, c.id(value))
		if err != nil {
			return err
		}
		if textOf(before, field) != name {
			return &InvalidError{Problems: []Problem{{Field: strings.ToLower(field), Code: ProblemUnseen}}}
		}
	}
	return nil
}

// textOf is the text of a field, and nothing when the record has no such field.
func textOf(record any, field string) string {
	value := reflect.Indirect(reflect.ValueOf(record))
	if value.Kind() != reflect.Struct {
		return ""
	}
	if held := value.FieldByName(field); held.IsValid() && held.Kind() == reflect.String {
		return held.String()
	}
	return ""
}

// Seen reports whether a name shows anything. A command asks this about a name that it keeps outside a
// record of its own; for every other, Put asks.
func Seen(name string) bool { return strings.ContainsFunc(name, seen) }

// seen says whether a character leaves something on the page. The four fillers of Korean and the empty
// pattern of Braille count as a letter and as a sign, and are drawn as nothing.
func seen(r rune) bool {
	return unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.Is(unicode.Mn, r) &&
		!strings.ContainsRune("\u115f\u1160\u3164\uffa0\u2800", r)
}

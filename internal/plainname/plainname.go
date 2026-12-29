// SPDX-License-Identifier: MIT

// Package plainname keeps line breaks and control characters out of names. A form cannot hold them, but a file, a
// program, a service or the clipboard can hand them in. "Food" and "Food" with a NUL in it look the same on every
// page and would be two categories.
package plainname

import (
	"reflect"
	"strings"
	"unicode"
)

// Clean returns a name on one line without control characters: a line break or a tab, with the spaces around it,
// becomes one space, and what is no text at all is left out. Every other name stays exactly as it is.
func Clean(name string) string {
	if !strings.ContainsFunc(name, unclean) {
		return name
	}
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case !unclean(r):
			return r
		case unicode.IsSpace(r):
			return ' '
		}
		return -1
	}, name)), " ")
}

// unclean finds control characters, line/paragraph separators, zero-width format characters
// (preserving U+200D ZWJ for compound emoji), and BiDi embedding/override/isolate controls.
func unclean(r rune) bool {
	if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
		return true
	}
	switch r {
	case '\u200b', '\u200c', '\ufeff':
		return true
	}
	return (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// fields hold what a record is called, or whom it is about.
var fields = []string{"Name", "Title", "Label", "SubName", "Provider", "Payee", "Desc", "RawPayee", "Display"}

// Fields returns the way to every field of a kind of record that holds a name.
func Fields(kind reflect.Type) [][]int {
	var out [][]int
	for _, name := range fields {
		if field, ok := kind.FieldByName(name); ok && field.Type.Kind() == reflect.String {
			out = append(out, field.Index)
		}
	}
	return out
}

// In cleans the names in every list of records of a dataset, which into points to. The lists that it changes are new
// ones, because whoever handed the dataset in may still hold them.
func In(into any) {
	dataset := reflect.ValueOf(into).Elem()
	for i := range dataset.NumField() {
		list := dataset.Field(i)
		if list.Kind() != reflect.Slice || list.Type().Elem().Kind() != reflect.Struct || !list.CanSet() {
			continue
		}
		ways, own := Fields(list.Type().Elem()), false
		for at := range list.Len() {
			for _, way := range ways {
				name := list.Index(at).FieldByIndex(way).String()
				clean := Clean(name)
				if clean == name {
					continue
				}
				if !own {
					list.Set(reflect.AppendSlice(reflect.MakeSlice(list.Type(), 0, list.Len()), list))
					own = true
				}
				list.Index(at).FieldByIndex(way).SetString(clean)
			}
		}
	}
}

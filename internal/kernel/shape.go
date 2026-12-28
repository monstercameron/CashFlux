// SPDX-License-Identifier: MIT

package kernel

import (
	"reflect"
	"sync"

	"github.com/monstercameron/CashFlux/internal/plainname"
)

// shape is where the fields of a kind of struct are that checkRecord looks at. Asking the type for them takes longer
// than looking at what they hold, and an import saves thousands of records of one kind.
type shape struct {
	exported []int
	names    map[string][]int // the way to each of nameFields that is a text
	called   [][]int          // the ways to all names, see plainname
}

var shapes sync.Map // of *shape, by reflect.Type

func shapeOf(kind reflect.Type) *shape {
	if known, ok := shapes.Load(kind); ok {
		return known.(*shape)
	}
	s := &shape{names: map[string][]int{}}
	for i := range kind.NumField() {
		if kind.Field(i).IsExported() {
			s.exported = append(s.exported, i)
		}
	}
	for _, name := range nameFields {
		if field, ok := kind.FieldByName(name); ok && field.Type.Kind() == reflect.String {
			s.names[name] = field.Index
		}
	}
	s.called = plainname.Fields(kind)
	known, _ := shapes.LoadOrStore(kind, s)
	return known.(*shape)
}

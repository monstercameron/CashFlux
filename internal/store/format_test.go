// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var writesItself = []reflect.Type{reflect.TypeFor[json.Marshaler](), reflect.TypeFor[encoding.TextMarshaler]()}

// hasFields reports whether t has fields with names of their own. A type can write itself and still save
// each of its fields, as a transaction does; a date or a decimal has none.
func hasFields(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct && slices.ContainsFunc(reflect.VisibleFields(t), func(f reflect.StructField) bool { return f.Tag.Get("json") != "" })
}

// format adds to out the path and the kind of everything that a value of type t is saved as.
func format(t reflect.Type, path string, inside []reflect.Type, out map[string]bool) {
	if t == reflect.TypeFor[json.RawMessage]() { // its own name depends on the version of Go
		out[path+" json"] = true
		return
	}
	if slices.ContainsFunc(writesItself, t.Implements) && !hasFields(t) {
		out[path+" "+t.String()] = true
		return
	}
	switch t.Kind() {
	case reflect.Pointer:
		format(t.Elem(), path, inside, out)
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			out[path+" bytes"] = true
			return
		}
		format(t.Elem(), path+"[]", inside, out)
	case reflect.Map:
		format(t.Elem(), path+"{}", inside, out)
	case reflect.Struct:
		if slices.Contains(inside, t) {
			out[path+" "+t.String()+" again"] = true
			return
		}
		for i := range t.NumField() {
			field := t.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			switch {
			case name == "-" || !field.IsExported():
				continue
			case name == "" && field.Anonymous:
				format(field.Type, path, append(slices.Clone(inside), t), out)
				continue
			case name == "":
				name = field.Name
			}
			format(field.Type, strings.TrimPrefix(path+"."+name, "."), append(slices.Clone(inside), t), out)
		}
	default:
		out[path+" "+t.Kind().String()] = true
	}
}

// An app that opens a household of its own version drops every field that it does not know with the next
// save. So a field that is new needs a new version, and testdata/format.txt says which one it came with.
func TestEveryFieldBelongsToAVersion(t *testing.T) {
	raw, err := os.ReadFile("testdata/format.txt")
	if err != nil {
		t.Fatal(err)
	}
	listed, newest := map[string]bool{}, 0
	for line := range strings.Lines(string(raw)) {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		number, field, _ := strings.Cut(line, " ")
		version, err := strconv.Atoi(number)
		if err != nil || listed[field] {
			t.Errorf("not a line of the list, or there twice: %s", line)
		}
		listed[field], newest = true, max(newest, version)
	}
	if newest != SchemaVersion {
		t.Errorf("the list ends with version %d, the app writes version %d", newest, SchemaVersion)
	}
	now := map[string]bool{}
	format(reflect.TypeFor[Dataset](), "", nil, now)
	for field := range now {
		if !listed[field] {
			t.Errorf("testdata/format.txt lacks: %d %s", SchemaVersion, field)
		}
	}
	for field := range listed {
		if !now[field] {
			t.Errorf("testdata/format.txt still has: %s", field)
		}
	}
}

// The step from version 2 to 3 changes nothing but the number, in a file, in the app and in a database.
func TestVersion2BecomesVersion3AsItIs(t *testing.T) {
	example, err := SampleHousehold(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	export := func(ds Dataset, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for name, ds := range map[string]Dataset{"one of everything": sampleDataset(), "the example": example} {
		three := export(ds, nil)
		two := bytes.Replace(three, []byte(`"schemaVersion": 3`), []byte(`"schemaVersion": 2`), 1)
		if bytes.Equal(two, three) {
			t.Fatal("the number is not where this test looks for it")
		}
		if got := export(Import(two)); !bytes.Equal(got, three) {
			t.Errorf("%s: a file of version 2 comes out as\n%s\nwant\n%s", name, got, three)
		}
		opened := map[string][]byte{}
		for version, raw := range map[string][]byte{"2": two, "3": three} {
			read, err := Import(raw)
			if err != nil {
				t.Fatal(err)
			}
			s := loadedStore(t, read)
			opened[version] = export(s.Snapshot())
			if _, err := s.db.Exec("PRAGMA user_version = " + version); err != nil {
				t.Fatal(err)
			}
			file, err := serializeConn(s.db, "main")
			if err != nil {
				t.Fatal(err)
			}
			if got := export(ImportSQLiteFile(file)); !bytes.Equal(got, opened[version]) {
				t.Errorf("%s: a database of version %s comes out as\n%s\nwant\n%s", name, version, got, opened[version])
			}
		}
		if !bytes.Equal(opened["2"], opened["3"]) {
			t.Errorf("%s: version 2 opens as\n%s\nversion 3 as\n%s", name, opened["2"], opened["3"])
		}
	}
}

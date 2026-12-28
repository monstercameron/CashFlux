// SPDX-License-Identifier: MIT

package kernel

import (
	"reflect"
	"slices"
	"unicode/utf8"
)

// ProblemLong means that a text is longer than any name or note. Its value is how many letters fit.
const ProblemLong = "kernel.problem.long"

// longestText has room for the longest note. Somebody who pastes a whole file into a name has a page that
// takes minutes to draw, and a record too large to be sent to another device.
const longestText = 100_000

// withLongTexts are the records that hold what was read from a file, an answer or a whole page.
var withLongTexts = []string{
	Documents.table, SavedInsights.table, Conversations.table, CustomPages.table, Placements.table, Molecules.table,
	Artifacts.table, Workflows.table, WorkflowRuns.table, historyTable, settingsTable,
}

// checkTexts refuses a record with a text that is too long and that it did not have before, as checkDays
// does with a day.
func checkTexts(table string, record any, before func() (any, error)) error {
	if slices.Contains(withLongTexts, table) {
		return nil
	}
	texts := longTexts(reflect.ValueOf(record), nil)
	if len(texts) == 0 {
		return nil
	}
	had, err := before()
	if err != nil {
		return err
	}
	known := longTexts(reflect.ValueOf(had), nil)
	if slices.ContainsFunc(texts, func(text string) bool { return !slices.Contains(known, text) }) {
		return &InvalidError{Problems: []Problem{{Code: ProblemLong, Args: []any{longestText}}}}
	}
	return nil
}

// longTexts adds to found every text in a value, and in what it holds, that is too long.
func longTexts(value reflect.Value, found []string) []string {
	switch value.Kind() {
	case reflect.String:
		if text := value.String(); len(text) > longestText && utf8.RuneCountInString(text) > longestText {
			found = append(found, text)
		}
	case reflect.Pointer, reflect.Interface:
		if !value.IsNil() {
			return longTexts(value.Elem(), found)
		}
	case reflect.Slice, reflect.Array:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return found
		}
		for i := range value.Len() {
			found = longTexts(value.Index(i), found)
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			found = longTexts(value.MapIndex(key), longTexts(key, found))
		}
	case reflect.Struct:
		for _, i := range shapeOf(value.Type()).exported {
			found = longTexts(value.Field(i), found)
		}
	}
	return found
}

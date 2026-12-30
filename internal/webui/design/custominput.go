// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// CustomField is one of the household's own fields, as Settings defines it.
type CustomField struct {
	Key, Label string
	// Kind is "text", "number", "date", "bool" or "select".
	Kind     string
	Options  []string // of a "select"
	Required bool
}

// CustomInputs returns the form fields for the household's own fields. Each is named
// "custom.<key>", like the kernel's problems. A field left empty has no entry in the map.
func CustomInputs[T any](model *validate.TypedForm[T], fields []CustomField, get func(T) map[string]any, set func(*T, map[string]any)) []widgets.FormField[T] {
	none := get(model.Peek())
	out := make([]widgets.FormField[T], len(fields))
	for i, own := range fields {
		out[i] = customInput(model, own, none[own.Key], customLens(own.Key, none, get, set))
	}
	return out
}

// customLens reads and writes one entry. The map is copied on every change, because the record as
// the form opened it shares it.
func customLens[T any](key string, none map[string]any, get func(T) map[string]any, set func(*T, map[string]any)) rx.Lens[T, any] {
	return rx.NewLens(func(record T) any { return get(record)[key] }, func(record *T, value any) {
		entries := maps.Clone(get(*record))
		if entries == nil {
			entries = make(map[string]any)
		}
		if value == nil {
			delete(entries, key)
		} else {
			entries[key] = value
		}
		if len(entries) == 0 && len(none) == 0 {
			entries = none
		}
		set(record, entries)
	})
}

func customInput[T any](model *validate.TypedForm[T], own CustomField, before any, lens rx.Lens[T, any]) widgets.FormField[T] {
	field := widgets.Field{Name: "custom." + own.Key, Label: kit.Lit(own.Label), Required: own.Required}
	switch own.Kind {
	case "bool":
		field.Kind = widgets.FieldSwitch
		if own.Required { // a switch that is off does not say whether anybody answered
			field = choiceField(field, []kit.Option{{Value: "true", Label: kit.Msg("web.form.yes")}, {Value: "false", Label: kit.Msg("web.form.no")}})
		}
	case "select":
		options := make([]kit.Option, len(own.Options))
		for i, option := range own.Options {
			options[i] = kit.Option{Value: option, Label: kit.Lit(option)}
		}
		if !own.Required {
			options = append([]kit.Option{{Label: kit.Msg("web.form.none")}}, options...)
		}
		field = choiceField(field, options)
	case "date":
		field.Kind = widgets.FieldDate
	case "number":
		if legacy := legacyNumberText(before); legacy != "" {
			// Widgets' FieldNumber rejects non-numeric values before Validate or StringAdapter runs
			// and browsers render them blank. Show the saved text so it stays untouched unless changed,
			// while still rejecting newly typed non-numbers.
			field.Kind = widgets.FieldText
			field.Validate = func(value string, _ func(string) string) kit.Text {
				if value == "" || value == legacy {
					return kit.Text{}
				}
				if !isValidNumber(value) {
					return kit.Msg("wg.err.number")
				}
				return kit.Text{}
			}
		} else {
			field.Kind = widgets.FieldNumber
		}
	}
	typed := validate.RegisterFieldEqual(model, field.Name, lens, reflect.DeepEqual)
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(func(text string) (any, error) {
		if text == "" && before == false {
			return false, nil // off, as it was saved
		}
		if own.Kind == "number" && text != "" && text == legacyNumberText(before) {
			return before, nil
		}
		return parseCustom(own.Kind, text)
	}, func(value any) string {
		if value == false && !own.Required {
			return ""
		}
		return writeCustom(value)
	}))}
}

func isValidNumber(text string) bool {
	v, err := strconv.ParseFloat(text, 64)
	return err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && !strings.ContainsAny(text, "_xX")
}

// legacyNumberText returns the saved text when a number field holds a legacy or imported value
// that is not a valid number, or "" otherwise.
func legacyNumberText(before any) string {
	text := writeCustom(before)
	if text == "" || isValidNumber(text) {
		return ""
	}
	return text
}

func parseCustom(kind, text string) (any, error) {
	switch {
	case text == "":
		return nil, nil
	case kind == "bool":
		return text == "true", nil
	case kind == "number":
		return strconv.ParseFloat(text, 64)
	}
	return text, nil
}

// OwnValue writes what one of the household's own fields holds, for reading: a day as every other
// day, yes or no, and a number as it was typed. It is empty when the field holds nothing.
func OwnValue(ctx context.Context, kind string, value any, today time.Time) string {
	if v, ok := value.(bool); ok {
		return ValueText(ctx, v)
	}
	text := writeCustom(value)
	if day, err := time.Parse(time.DateOnly, text); err == nil && kind == "date" {
		return DayAlone(ctx, day, today)
	}
	return text
}

func writeCustom(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

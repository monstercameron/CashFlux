// SPDX-License-Identifier: MIT

package design

import (
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// TextInput returns a form field for text. Its name is the Field of the kernel's problems.
func TextInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string)) widgets.FormField[T] {
	typed := validate.RegisterField(model, field.Name, rx.NewLens(get, set))
	same := func(s string) (string, error) { return s, nil }
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(
		typed.StringAdapter(same, func(s string) string { return s }))}
}

// DayInput returns a form field for a day. An empty field is the zero time. A browser also hands on a year of five or six
// digits, which is no day here.
func DayInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) time.Time, set func(*T, time.Time)) widgets.FormField[T] {
	typed := validate.RegisterFieldEqual(model, field.Name, rx.NewLens(get, set), time.Time.Equal)
	field.Kind = widgets.FieldDate
	more := field.Validate
	field.Validate = func(text string, values func(string) string) kit.Text {
		if _, err := parseDay(text); err != nil {
			return kit.Msg("web.form.noDay")
		}
		if more == nil {
			return kit.Text{}
		}
		return more(text, values)
	}
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(parseDay, writeDay))}
}

const dayLayout = "2006-01-02"

func parseDay(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	day, err := time.Parse(dayLayout, s)
	if err == nil && day.IsZero() {
		return day, errFirstDay
	}
	return day, err
}

// errFirstDay is for the first of January of the year 1, which stands for no day at all.
var errFirstDay = errors.New("design: a day in the year 1")

func writeDay(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(dayLayout)
}

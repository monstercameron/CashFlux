// SPDX-License-Identifier: MIT

// Package kernelcopy turns errors and notices from the kernel into sentences for people.
package kernelcopy

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Option changes how the values in a sentence are written.
type Option func(*format)

// format is how values are written.
type format struct{ day, month func(time.Time) string }

// inEnglish and monthInEnglish are how a day and a month are written unless Days and Months say otherwise.
const inEnglish, monthInEnglish = "Jan 2, 2006", "January 2006"

func formatOf(options []Option) format {
	as := format{
		day:   func(day time.Time) string { return day.Format(inEnglish) },
		month: func(month time.Time) string { return month.Format(monthInEnglish) },
	}
	for _, option := range options {
		option(&as)
	}
	return as
}

// Days writes days with write, in place of "Jan 2, 2006".
func Days(write func(day time.Time) string) Option { return func(f *format) { f.day = write } }

// Months writes the months in a kept text with write, in place of "January 2006".
func Months(write func(month time.Time) string) Option { return func(f *format) { f.month = write } }

// Problem returns the wording for err. translate looks up a copy key.
func Problem(err error, translate func(key string, args ...any) string, options ...Option) string {
	// The reason in it says that nothing was changed, which is not so here.
	if errors.Is(err, kernel.ErrNotSaved) {
		return translate("kernel.notSaved")
	}
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && len(invalid.Problems) > 0 {
		return translate(invalid.Problems[0].Code, copyArgs(invalid.Problems[0].Args, options...)...)
	}
	for _, known := range []struct {
		err error
		key string
	}{
		{kernel.ErrConflict, "kernel.conflict"},
		{kernel.ErrNotFound, "kernel.notFound"},
		{kernel.ErrUnread, "kernel.unread"}, // before ErrForbidden, which it is as well
		{kernel.ErrForbidden, "kernel.forbidden"},
		{kernel.ErrBusy, "kernel.busy"},
		{kernel.ErrNoFiles, "kernel.noFiles"},
		{kernel.ErrOpenElsewhere, "kernel.openElsewhere"},
		{money.ErrOverflow, "kernel.overflow"},
	} {
		if errors.Is(err, known.err) {
			return translate(known.key)
		}
	}
	return translate("kernel.failed")
}

// Notices returns the wording for what reactions did on the person's behalf, or "".
func Notices(notices []kernel.Notice, translate func(key string, args ...any) string, options ...Option) string {
	texts := make([]string, len(notices))
	for i, notice := range notices {
		texts[i] = translate(notice.Code, copyArgs(notice.Args, options...)...)
	}
	return strings.Join(texts, " ")
}

// Text returns the wording for a notice in a form that can be kept and shown in another language later. A day in
// it is kept as "2026-04-03", and Kept makes a day of it again.
func Text(notice kernel.Notice, translate func(key string, args ...any) string) copytext.Text {
	kept := copyArgs(notice.Args, Days(func(day time.Time) string { return day.Format(time.DateOnly) }))
	return copytext.OfKey(notice.Code, translate(notice.Code, copyArgs(notice.Args)...), kept...)
}

// keptDays are how a kept text has a day: as Text writes it, and as earlier versions did.
var keptDays = []string{time.DateOnly, inEnglish}

// Kept returns the notice that Text kept, for Notices to write in the language and the style of days of whoever
// reads it now. A month alone, which is kept in English, is written already. A text without a key has only its words.
func Kept(text copytext.Text, options ...Option) kernel.Notice {
	as, args := formatOf(options), make([]any, len(text.Args))
	for i, arg := range text.Args {
		args[i] = arg
		word := fmt.Sprint(arg)
		if month, err := time.Parse(monthInEnglish, word); err == nil {
			args[i] = as.month(month)
		}
		for _, layout := range keptDays {
			if day, err := time.Parse(layout, word); err == nil {
				args[i] = day
				break
			}
		}
	}
	return kernel.Notice{Code: text.Key, Args: args}
}

// KeptText writes a text that Text kept.
func KeptText(text copytext.Text, translate func(key string, args ...any) string, options ...Option) string {
	text.Args = copyArgs(Kept(text, options...).Args, options...)
	return text.Resolve(translate)
}

// copyArgs turns the values a problem carries into text.
func copyArgs(args []any, options ...Option) []any {
	as, out := formatOf(options), make([]any, len(args))
	for i, arg := range args {
		switch value := arg.(type) {
		case time.Time:
			out[i] = as.day(value)
		case money.Money:
			out[i] = money.FormatAccounting(value.Amount, currency.Decimals(value.Currency), currency.Symbol(value.Currency))
		default:
			out[i] = arg
		}
	}
	return out
}

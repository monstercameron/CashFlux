// SPDX-License-Identifier: MIT

// Package kernelcopy turns errors and notices from the kernel into sentences for people.
package kernelcopy

import (
	"errors"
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
type format struct{ day func(time.Time) string }

// Days writes days with write, in place of "Jan 2, 2006".
func Days(write func(day time.Time) string) Option { return func(f *format) { f.day = write } }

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

// Text returns the wording for a notice in a form that can be kept and shown in another language later.
func Text(notice kernel.Notice, translate func(key string, args ...any) string) copytext.Text {
	args := copyArgs(notice.Args)
	return copytext.OfKey(notice.Code, translate(notice.Code, args...), args...)
}

// copyArgs turns the values a problem carries into text.
func copyArgs(args []any, options ...Option) []any {
	as := format{day: func(day time.Time) string { return day.Format("Jan 2, 2006") }}
	for _, option := range options {
		option(&as)
	}
	out := make([]any, len(args))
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

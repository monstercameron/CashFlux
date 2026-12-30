// SPDX-License-Identifier: MIT

package kernelcopy

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestProblem(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	invalid := &kernel.InvalidError{Problems: []kernel.Problem{
		{Field: "amount", Code: "a.b", Args: []any{money.New(-1250, "USD"), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), 7}},
		{Field: "name", Code: "second"},
	}}
	for _, c := range []struct {
		err  error
		want string
	}{
		{invalid, "a.b($12.50)Mar 4, 20267"},
		{fmt.Errorf("saving: %w", kernel.ErrConflict), "kernel.conflict"},
		{kernel.ErrNotFound, "kernel.notFound"},
		{kernel.ErrForbidden, "kernel.forbidden"},
		{fmt.Errorf("%w (budgets.add)", kernel.ErrUnread), "kernel.unread"},
		{kernel.ErrBusy, "kernel.busy"},
		{kernel.ErrNoFiles, "kernel.noFiles"},
		{kernel.ErrOpenElsewhere, "kernel.openElsewhere"},
		{money.ErrOverflow, "kernel.overflow"},
		{fmt.Errorf("adding up: %w", money.ErrOverflow), "kernel.overflow"},
		{fmt.Errorf("%w: %w", kernel.ErrNotSaved, invalid), "kernel.notSaved"},
		{&kernel.InvalidError{}, "kernel.failed"},
		{errors.New("disk"), "kernel.failed"},
	} {
		if got := Problem(c.err, translate); got != c.want {
			t.Errorf("%v: got %q, want %q", c.err, got, c.want)
		}
	}
}

func TestNotices(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	got := Notices([]kernel.Notice{{Code: "a", Args: []any{money.New(100, "USD")}}, {Code: "b"}}, translate)
	if want := "a$1.00 b"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if Notices(nil, translate) != "" {
		t.Error("no notices need no words")
	}
}

func TestText(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	got := Text(kernel.Notice{Code: "a", Args: []any{money.New(100, "USD"), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}}, translate)
	if want := "a$1.00Mar 4, 2026"; got.Key != "a" || got.String() != want || len(got.Args) != 2 || got.Args[1] != "2026-03-04" {
		t.Errorf("got %+v, want %q", got, want)
	}
}

// A text that was kept is written with its days in the style of whoever reads it, also one that an earlier
// version kept with the day in English.
func TestKeptTextHasItsDaysInTheStyleOfTheReader(t *testing.T) {
	translate := func(key string, args ...any) string {
		return fmt.Sprintf("%s: %s on %s", append([]any{key}, args...)...)
	}
	style := Days(func(day time.Time) string { return day.Format("02/01/2006") })
	day := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	kept := Text(kernel.Notice{Code: "a", Args: []any{money.New(100, "USD"), day}}, translate)
	raw, err := json.Marshal(kept)
	if err != nil {
		t.Fatal(err)
	}
	var stored copytext.Text
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	earlier := copytext.OfKey("a", "a: $1.00 on Mar 4, 2026", "$1.00", "Mar 4, 2026")
	for name, text := range map[string]copytext.Text{"kept": kept, "stored": stored, "by an earlier version": earlier} {
		if got := KeptText(text, translate, style); got != "a: $1.00 on 04/03/2026" {
			t.Errorf("%s: %q", name, got)
		}
		if got := Notices([]kernel.Notice{Kept(text)}, translate, style); got != "a: $1.00 on 04/03/2026" {
			t.Errorf("%s, as a notice: %q", name, got)
		}
		if got := KeptText(text, translate); got != "a: $1.00 on Mar 4, 2026" {
			t.Errorf("%s, in English: %q", name, got)
		}
	}
	if got := KeptText(copytext.Plain("due Mar 4, 2026"), translate, style); got != "due Mar 4, 2026" {
		t.Errorf("a text without a key has only its words: %q", got)
	}
	if got := Kept(copytext.OfKey("b", "", "Rent 2026", int64(3))); got.Args[0] != "Rent 2026" || got.Args[1] != int64(3) {
		t.Errorf("what is no day stays as it is: %+v", got)
	}
	month := copytext.OfKey("c", "", "January 2026", "x")
	if got := KeptText(month, translate); got != "c: January 2026 on x" {
		t.Errorf("a month in English: %q", got)
	}
	if got := KeptText(month, translate, style, Months(func(month time.Time) string { return month.Format("01-2006") })); got != "c: 01-2026 on x" {
		t.Errorf("a month in another language: %q", got)
	}
}

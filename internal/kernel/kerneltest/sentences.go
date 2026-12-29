// SPDX-License-Identifier: MIT

package kerneltest

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// Sentences returns what a person reads about each problem of a refusal, in English, and fails the test when one of
// them is nothing to read. Other errors have no problems.
func Sentences(tb testing.TB, err error) []string {
	tb.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return nil
	}
	out := make([]string, len(invalid.Problems))
	for i, problem := range invalid.Problems {
		one := &kernel.InvalidError{Problems: []kernel.Problem{problem}}
		out[i] = kernelcopy.Problem(one, kerneltext.Say)
		complain(tb, problem.Code, out[i], problem.Args)
	}
	return out
}

// complain fails the test when nobody could read what is said for code with args.
func complain(tb testing.TB, code, said string, args []any) {
	tb.Helper()
	if why := unreadable(code, said, args); why != "" {
		tb.Errorf("%s says %q: %s", code, said, why)
	}
}

// aVerb is a place of a text that got no value.
var aVerb = regexp.MustCompile(`%(\[\d\])?(\.\d)?[a-z]`)

// aCode is a key of a text, such as "budgets.problem.name", that somebody forgot to turn into words.
var aCode = regexp.MustCompile(`^[a-z]+\.[a-z]+\.[A-Za-z.]+$`)

// unreadable says why nobody could read a sentence, or "".
func unreadable(code, said string, args []any) string {
	switch {
	case strings.HasPrefix(code, "test."):
		return "" // a test of the kernel has made it up
	case said == code || strings.HasPrefix(said, code+"%!"):
		return "the code has no words"
	case strings.Contains(said, "%!"):
		return "the values do not fit the text"
	case aVerb.MatchString(said):
		return "a value is missing"
	}
	for _, arg := range args {
		if day, ok := arg.(time.Time); ok && day.IsZero() {
			return "a day in it is empty"
		}
		switch word := strings.TrimSpace(fmt.Sprint(arg)); {
		case word == "":
			return "a value in it is empty"
		case aCode.MatchString(word) && strings.Contains(said, word):
			return "a value in it is a code"
		}
	}
	return ""
}

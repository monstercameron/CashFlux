// SPDX-License-Identifier: MIT

package main

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A day that is stored must not be moved into the zone of the household, where it can be the day before.
func TestMovingAStoredDayIsRefused(t *testing.T) {
	refuses(t, "RecordedDay", map[string]bool{
		"day := dateutil.CalendarDayUTC(at.In(now.Location()))": true,
		"day := at.In(zone)":                                        true,
		"day := m.at.In(zone)":                                      true,
		"day := time.Unix(seconds, 0).In(b.now.Location())":         true,
		"amount := plan.In(day)":                                    false,
		"amounts := []money.Money{plan.In(day), plan.UsualIn(day)}": false,
		"amount, err := p.rates.ToBase(plan.In(p.from))":            false,
		"h, err := m.source.In(w)":                                  false,
		"day := plan.In(now.Location())":                            true,
		"day := m.source.In(time.Local)":                            true,
		"day := at.In(zone) // moment: when it was clicked":         false,
		"day := dateutil.RecordedDay(at, now)":                      false,
		"ok := unicode.In(r, unicode.Cc, unicode.Cf)":               false,
	})
}

// A day is not always 24 hours long.
func TestAddingHoursToADayIsRefused(t *testing.T) {
	refuses(t, "DayBegins", map[string]bool{
		"next := day.Add(24 * time.Hour)":                                  true,
		"week := day.Add(-7 * 24 * time.Hour)":                             true,
		"next := day.Add(time.Duration(n) * time.Hour * 24)":               true,
		"end := now.Add(24 * time.Hour) // moment: a link works for a day": false,
		"at := day.Add(14*time.Hour + 24*time.Minute)":                     false,
		"at := day.Add(24*time.Hour + 30*time.Minute)":                     true,
		"at := day.Add(30*time.Minute - (2 * 24 * time.Hour))":             true,
		"soon := now.Add(5 * time.Hour)":                                   false,
		"next := day.AddDate(0, 0, 1)":                                     false,
		"days := to.Sub(from) / (24 * time.Hour)":                          false,
		"at := time.Date(y, m, now.Day()+7, 0, 0, 0, 0, now.Location())":   true,
		"at := time.Date(y, m, now.Day()-1, 0, 0, 0, 0, zone)":             true,
		"at := time.Date(y, m, now.Day()+7, 0, 0, 0, 0, time.UTC)":         false,
		"at := time.Date(y, m, now.Day(), 0, 0, 0, 0, zone)":               false,
		"at := dateutil.DayBegins(now, 7)":                                 false,
	})
}

// refuses checks which lines are answered with a problem that has the word.
func refuses(t *testing.T, word string, lines map[string]bool) {
	t.Helper()
	for line, refused := range lines {
		text := "package goals\n\nfunc f() {\n\t" + line + "\n}\n"
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, "x.go", text, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		found := strings.Contains(strings.Join(sourceProblems(source{path: "internal/kernel/goals/x.go", text: []byte(text), file: file, set: set}), " "), word)
		if found != refused {
			t.Errorf("%s: refused is %v", line, found)
		}
	}
}

func TestPageImportOfApphostIsRefused(t *testing.T) {
	pageSrc := source{path: "internal/webui/pages/budgets/page.go"}
	if why := importProblem(pageSrc, module+kernelDir+"/apphost"); why == "" {
		t.Fatal("expected import of internal/kernel/apphost from a page to be refused")
	}
	testSrc := source{path: "internal/webui/pages/budgets/page_test.go"}
	if why := importProblem(testSrc, module+kernelDir+"/apphost"); why != "" {
		t.Fatalf("expected test file import of internal/kernel/apphost to be allowed, got: %s", why)
	}
}

func TestPageParseFloatRequiresFloatMarker(t *testing.T) {
	for _, tc := range []struct {
		line    string
		refused bool
	}{
		{`_, _ = strconv.ParseFloat("1.5", 64)`, true},
		{`_, _ = strconv.ParseFloat("1.5", 64) // float: chart ratio`, false},
	} {
		text := "package budgets\n\nfunc f() {\n\t" + tc.line + "\n}\n"
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, "x.go", text, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		problems := sourceProblems(source{path: "internal/webui/pages/budgets/x.go", text: []byte(text), file: file, set: set})
		found := strings.Contains(strings.Join(problems, " "), "strconv.ParseFloat")
		if found != tc.refused {
			t.Errorf("%s: refused=%v, want %v (problems=%v)", tc.line, found, tc.refused, problems)
		}
	}
}

func TestPastedVectorsInKernelTestAreRefused(t *testing.T) {
	var rows strings.Builder
	for range 12 {
		rows.WriteString("0\t100\t200\t300\n")
	}
	text := "package budgets_test\n\nconst pasted = `" + rows.String() + "`\n"
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "x_test.go", text, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	problems := pastedVectorProblems(source{path: "internal/kernel/budgets/x_test.go", text: []byte(text), file: file, set: set})
	if len(problems) != 1 || !strings.Contains(problems[0], "pasted vector table") {
		t.Fatalf("got %v, want pasted vector table problem", problems)
	}
}

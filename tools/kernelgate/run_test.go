// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAFailureIsNotHiddenByThePackagesAfterIt(t *testing.T) {
	broken := "--- FAIL: TestTotal (0.00s)\n    total_test.go:12: 3, not 4\nFAIL\nFAIL\tcashflux/budgets\t0.1s\n"
	fine := strings.Repeat("ok  \tcashflux/x\t0.1s\tcoverage: 95.0% of statements\n?   \tcashflux/y\t[no test files]\n\tcashflux/z\t\tcoverage: 0.0% of statements\n", 90)
	if got := strings.Join(failure(fine+broken+fine+"FAIL\n"), "\n"); got != broken+"FAIL" {
		t.Errorf("%s", got)
	}
	long := failure(broken + strings.Repeat("    more\n", 500) + "FAIL\n")
	if long[0] != "--- FAIL: TestTotal (0.00s)" || long[1] != "FAIL" || long[2] != "FAIL\tcashflux/budgets\t0.1s" || long[3] != "FAIL" {
		t.Errorf("fail lines not printed first: %v", long[:min(len(long), 6)])
	}
	if len(long) != 165 {
		t.Errorf("%d lines, want 165 (4 fail lines + 161 cut lines)", len(long))
	}
	hidden := strings.Repeat("    log\n", 200) + "--- FAIL: TestHidden (0.01s)\n    hidden_test.go:9: boom\n" + strings.Repeat("    after\n", 200) + "FAIL\tcashflux/websync\t1.0s\nFAIL\n"
	got := failure(hidden)
	if len(got) < 3 || got[0] != "--- FAIL: TestHidden (0.01s)" || got[1] != "FAIL\tcashflux/websync\t1.0s" || got[2] != "FAIL" {
		t.Errorf("hidden fail lines lost: %v", got[:min(len(got), 6)])
	}
}

func TestWhoUsesAChangedPackage(t *testing.T) {
	imports := map[string][]string{
		".": {"./internal/app"}, "./internal/app": {"./internal/screens"}, "./internal/screens": {"fmt", "./internal/ai"},
		"./internal/ai": {"fmt"}, "./cmd/server": {"./internal/ai"},
	}
	got := strings.Join(usersOf([]string{"./internal/ai"}, imports), " ")
	if want := "./cmd/server ./internal/ai ./internal/screens"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

func TestWhatCanBreakOthers(t *testing.T) {
	for diff, want := range map[string]bool{
		"@@ -1 +1 @@\n-func ErrorMessage(status int) string {\n+func ErrorMessage(status int, body string) string {\n": true,
		"@@ -9 +9 @@\n-\tTrial(ctx context.Context) error\n":                                                           true,
		"@@ -9,0 +10 @@\n+func New() int {\n":                                                                          false,
		"@@ -9 +9 @@\n-\t\treturn nil\n+\t\treturn err\n":                                                              false,
	} {
		if altered.MatchString(diff) != want {
			t.Errorf("%q: want %v", diff, want)
		}
	}
}

// go test says nothing about a name that no test has.
func TestTheTestsThatReadSourceAreThere(t *testing.T) {
	for dir, names := range sourceTests {
		files, err := filepath.Glob(filepath.Join("..", "..", dir, "*_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		var source strings.Builder
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			source.Write(raw)
		}
		for name := range strings.SplitSeq(names, "|") {
			if !strings.Contains(source.String(), "\nfunc "+name+"(t *testing.T)") {
				t.Errorf("%s has no %s", dir, name)
			}
		}
	}
}

// A single check runs only some tests at first. What the others cover counts too, and what none of them
// covers is still missing.
func TestCoverageCountsTheTestsOfBothRuns(t *testing.T) {
	const setup, budgets = kernelDir + "/setup", kernelDir + "/budgets"
	write := func(name string, lines ...string) string {
		file := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(file, []byte("mode: atomic\n"+strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	first := write("first",
		module+setup+"/a.go:1.1,2.2 89 1", module+setup+"/a.go:3.1,4.2 6 0", module+setup+"/a.go:5.1,6.2 5 0",
		module+budgets+"/b.go:1.1,2.2 89 3", module+budgets+"/b.go:3.1,4.2 11 0")
	second := write("second",
		module+setup+"/a.go:1.1,2.2 89 0", module+setup+"/a.go:3.1,4.2 6 2", module+setup+"/a.go:5.1,6.2 5 0",
		module+budgets+"/b.go:1.1,2.2 89 0", module+budgets+"/b.go:3.1,4.2 11 0")
	one, err := packageCoverage(first)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tooLow(one), " "); got != budgets+" "+setup {
		t.Errorf("after the first run %q", got)
	}
	both, err := packageCoverage(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tooLow(both), " "); got != budgets || both[setup] != 95 || both[budgets] != 89 {
		t.Errorf("after both %q, %v", got, both)
	}
	if _, err := packageCoverage(first, filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("a run without a profile counts")
	}
}

func TestTestsThatImportTheirOwnPackage(t *testing.T) {
	imports := map[string][]string{
		"./internal/ledger":    {"./internal/money"},
		"./internal/goalplan":  {"./internal/ledger"},
		"./internal/budgeting": {"./internal/money", "./internal/goalplan"},
	}
	got := testCircles(imports, map[string][]string{
		"./internal/ledger":    {"testing", "./internal/budgeting"},
		"./internal/budgeting": {"testing", "./internal/ledger"},
	})
	want := []string{"./internal/ledger: its tests import ./internal/budgeting, which imports ./internal/goalplan, which imports ./internal/ledger: move the test to package ledger_test"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	imports["./internal/goalplan"] = nil
	if got := testCircles(imports, map[string][]string{"./internal/ledger": {"./internal/budgeting"}}); got != nil {
		t.Errorf("without a circle: %q", got)
	}
}

func TestOnlyPackagesOfThisModuleAreListed(t *testing.T) {
	got := packagesIn("go: downloading golang.org/x/text v0.30.0\n" + module + "internal/ledger time " + module + "internal/money | testing\n\n")
	if want := []string{"time", "./internal/money", "|", "testing"}; len(got) != 1 || !slices.Equal(got["./internal/ledger"], want) {
		t.Errorf("got %q, want only the ledger with %q", got, want)
	}
}

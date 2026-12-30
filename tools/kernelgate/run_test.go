// SPDX-License-Identifier: MIT

package main

import (
	"errors"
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
	if len(long) != 166 {
		t.Errorf("%d lines, want 166 (4 fail lines + 1 that the test said + 161 cut lines)", len(long))
	}
	hidden := strings.Repeat("    log\n", 200) + "--- FAIL: TestHidden (0.01s)\n    hidden_test.go:9: boom\n" + strings.Repeat("    after\n", 200) + "FAIL\tcashflux/websync\t1.0s\nFAIL\n"
	got := failure(hidden)
	if len(got) < 3 || got[0] != "--- FAIL: TestHidden (0.01s)" || got[1] != "FAIL\tcashflux/websync\t1.0s" || got[2] != "FAIL" {
		t.Errorf("hidden fail lines lost: %v", got[:min(len(got), 6)])
	}
	if got[3] != "    hidden_test.go:9: boom" {
		t.Errorf("what the test said is lost: %q", got[3])
	}
	race := "FAIL\tcashflux/before\t1.0s\nWARNING: DATA RACE\n" + strings.Repeat("  frame\n", 200) + "--- FAIL: TestRace (0.01s)\nFAIL\tcashflux/webui\t9.0s\n" + fine + "FAIL\n"
	raced := failure(race)
	if raced[0] != "WARNING: DATA RACE" {
		t.Errorf("the race does not stand first: %v", raced[0])
	}
	for _, line := range []string{"FAIL\tcashflux/before\t1.0s", "--- FAIL: TestRace (0.01s)", "FAIL\tcashflux/webui\t9.0s"} {
		if !slices.Contains(raced, line) {
			t.Errorf("a race hides %q", line)
		}
	}
}

func TestEveryTestIsInOnePart(t *testing.T) {
	list := "TestA\nTestB\nExampleC\nTestD\nFuzzE\nok  \tcashflux/webui\t0.1s\n"
	var all []string
	for number := 1; number <= 3; number++ {
		all = append(all, dealt(list, number, 3)...)
	}
	slices.Sort(all)
	if got := strings.Join(all, " "); got != "ExampleC FuzzE TestA TestB TestD" {
		t.Errorf("%s", got)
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

func TestParseTLCStates(t *testing.T) {
	cases := []struct {
		name      string
		out       string
		wantRaw   string
		wantCount int
		wantOK    bool
	}{
		{
			name:      "under 1000",
			out:       "123 states generated, 45 distinct states found, 0 states left on queue.\n",
			wantRaw:   "45",
			wantCount: 45,
			wantOK:    true,
		},
		{
			name:      "comma grouped over 999",
			out:       "12,345 states generated, 1,234 distinct states found, 0 states left on queue.\n",
			wantRaw:   "1,234",
			wantCount: 1234,
			wantOK:    true,
		},
		{
			name:      "millions with multiple commas",
			out:       "9,876,543 states generated, 1,234,567 distinct states found, 0 states left on queue.\r\n",
			wantRaw:   "1,234,567",
			wantCount: 1234567,
			wantOK:    true,
		},
		{
			name:      "plain digits over 999 without commas",
			out:       "25000 states generated, 12345 distinct states found, 0 states left on queue.\n",
			wantRaw:   "12345",
			wantCount: 12345,
			wantOK:    true,
		},
		{
			name:      "progress line then final line",
			out:       "Progress(4): 500 states generated, 200 distinct states found, 50 states left on queue.\n5,432 states generated, 2,345 distinct states found, 0 states left on queue.\n",
			wantRaw:   "2,345",
			wantCount: 2345,
			wantOK:    true,
		},
		{
			name:   "unfinished queue",
			out:    "1,234 states generated, 1,000 distinct states found, 5 states left on queue.\n",
			wantOK: false,
		},
		{
			name:   "malformed comma group is not truncated",
			out:    "1,23 distinct states found, 0 states left on queue.\n",
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, count, ok := parseTLCStates(tc.out)
			if ok != tc.wantOK || raw != tc.wantRaw || count != tc.wantCount {
				t.Errorf("parseTLCStates() = (%q, %d, %v), want (%q, %d, %v)", raw, count, ok, tc.wantRaw, tc.wantCount, tc.wantOK)
			}
		})
	}
}

func TestParseTLCViolation(t *testing.T) {
	cases := []struct {
		name     string
		out      string
		wantKind string
		wantName string
		wantOK   bool
	}{
		{
			name:     "invariant violation",
			out:      "Model checking completed. No error has been found.\nError: Invariant AskedOnce is violated.\nError: The behavior up to this point is:\n",
			wantKind: "invariant",
			wantName: "AskedOnce",
			wantOK:   true,
		},
		{
			name:     "initial state invariant violation with CRLF",
			out:      "Error: Invariant BookedOnce is violated by the initial state:\r\nState 1: ...\r\n",
			wantKind: "invariant",
			wantName: "BookedOnce",
			wantOK:   true,
		},
		{
			name:     "action property violation",
			out:      "Error: Action property Shown is violated.\n",
			wantKind: "action property",
			wantName: "Shown",
			wantOK:   true,
		},
		{
			name:     "property violation",
			out:      "Error: Property OnlyWhatWasShown is violated.\n",
			wantKind: "property",
			wantName: "OnlyWhatWasShown",
			wantOK:   true,
		},
		{
			name:     "temporal property violation",
			out:      "1,234 distinct states found, 0 states left on queue.\nError: Temporal properties were violated.\n",
			wantKind: "temporal property",
			wantName: "",
			wantOK:   true,
		},
		{
			name:   "syntax error",
			out:    "***Parse Error***\nEncountered \"==\" at line 14, column 1\nParsing or semantic analysis failed.\n",
			wantOK: false,
		},
		{
			name:   "semantic unknown operator error",
			out:    "Semantic errors:\nUnknown operator: `MissingOp'.\nParsing or semantic analysis failed.\n",
			wantOK: false,
		},
		{
			name:   "missing source file",
			out:    "Cannot find source file for module MissingSpec.\n",
			wantOK: false,
		},
		{
			name:   "type or evaluation error in invariant",
			out:    "Error: Evaluating invariant AskedOnce failed.\nError: Attempted to apply the operator to arguments of the wrong type.\n",
			wantOK: false,
		},
		{
			name:   "deadlock is not invariant violation",
			out:    "Error: Deadlock reached.\n",
			wantOK: false,
		},
		{
			name:   "assumption failure",
			out:    "Error: Assumption line 10, col 1 to line 10, col 15 of module Foo is false.\n",
			wantOK: false,
		},
		{
			name:   "stray is violated phrase in non-error line",
			out:    "Note: check whether Foo is violated when guard is off\n***Parse Error***\n",
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseTLCViolation(tc.out)
			if ok != tc.wantOK || got.kind != tc.wantKind || got.name != tc.wantName {
				t.Errorf("parseTLCViolation() = (%+v, %v), want ({kind:%q name:%q}, %v)", got, ok, tc.wantKind, tc.wantName, tc.wantOK)
			}
		})
	}
}

func TestParseTLAConfig(t *testing.T) {
	raw := `
\* EXPECT INVARIANT: BookedOnce -- fails without seen check
(* EXPECT PROPERTY Shown *)
SPECIFICATION Spec
CONSTANTS
    Devices = {"a", "b"}
\* INVARIANT CommentedOut
INVARIANTS
    NothingLeft
    BookedOnce
PROPERTY Shown
CHECK_DEADLOCK FALSE
`
	cfg := parseTLAConfig(raw)
	if want := []string{"BookedOnce", "Shown"}; !slices.Equal(cfg.expected, want) {
		t.Errorf("expected = %v, want %v", cfg.expected, want)
	}
	if want := []string{"NothingLeft", "BookedOnce"}; !slices.Equal(cfg.invariants, want) {
		t.Errorf("invariants = %v, want %v", cfg.invariants, want)
	}
	if want := []string{"Shown"}; !slices.Equal(cfg.properties, want) {
		t.Errorf("properties = %v, want %v", cfg.properties, want)
	}
}

func TestEvaluateTLC(t *testing.T) {
	exitErr := errors.New("exit status 12")
	cfgSingle := parseTLAConfig("\\* EXPECT: AskedOnce\nSPECIFICATION Spec\nINVARIANT AskedOnce\nCHECK_DEADLOCK FALSE\n")
	cfgNoExpect := parseTLAConfig("SPECIFICATION Spec\nINVARIANT AskedOnce\nCHECK_DEADLOCK FALSE\n")
	cfgUndeclaredExpect := parseTLAConfig("\\* EXPECT: MissingRule\nSPECIFICATION Spec\nINVARIANT AskedOnce\nCHECK_DEADLOCK FALSE\n")
	cfgExpected := parseTLAConfig("\\* EXPECT: BookedOnce\nSPECIFICATION Spec\nINVARIANTS TypeOK NothingLeft BookedOnce\nCHECK_DEADLOCK FALSE\n")
	cfgProp := parseTLAConfig("\\* EXPECT: Shown\nSPECIFICATION Spec\nPROPERTY Shown\nCHECK_DEADLOCK FALSE\n")
	cfgExpectTypeOK := parseTLAConfig("\\* EXPECT: TypeOK\nSPECIFICATION Spec\nINVARIANTS TypeOK NothingLeft\nCHECK_DEADLOCK FALSE\n")

	cases := []struct {
		name        string
		cfgName     string
		spec        string
		cfg         tlaConfig
		out         string
		runErr      error
		wantResult  string
		wantProblem string
	}{
		{
			name:       "normal config with over 999 states keeps full count",
			cfgName:    "DebtRound.cfg",
			spec:       "DebtRound",
			cfg:        cfgNoExpect,
			out:        "5,432 states generated, 1,234 distinct states found, 0 states left on queue.\n",
			wantResult: "DebtRound 1,234 states",
		},
		{
			name:        "normal config fails on temporal violation",
			cfgName:     "SyncLog.ends.cfg",
			spec:        "SyncLog",
			cfg:         cfgProp,
			out:         "1,234 distinct states found, 0 states left on queue.\nError: Temporal properties were violated.\n",
			runErr:      exitErr,
			wantProblem: "Temporal properties were violated",
		},
		{
			name:    "broken config passes on expected invariant violation",
			cfgName: "DebtRound.no-note.broken.cfg",
			spec:    "DebtRound",
			cfg:     cfgSingle,
			out:     "Error: Invariant AskedOnce is violated.\n",
			runErr:  exitErr,
		},
		{
			name:    "broken config passes on expected action property violation",
			cfgName: "Proposal.no-seen-check.broken.cfg",
			spec:    "Proposal",
			cfg:     cfgProp,
			out:     "Error: Action property Shown is violated.\n",
			runErr:  exitErr,
		},
		{
			name:    "broken config passes on temporal property violation when PROPERTY expected",
			cfgName: "SyncLog.no-sync.broken.cfg",
			spec:    "SyncLog",
			cfg:     cfgProp,
			out:     "1,234 distinct states found, 0 states left on queue.\nError: Temporal properties were violated.\n",
			runErr:  exitErr,
		},
		{
			name:    "broken config passes when EXPECT matches violated invariant",
			cfgName: "Reconcile.no-seen.broken.cfg",
			spec:    "Reconcile",
			cfg:     cfgExpected,
			out:     "Error: Invariant BookedOnce is violated.\n",
			runErr:  exitErr,
		},
		{
			name:        "broken config fails without EXPECT annotation",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgNoExpect,
			out:         "Error: Invariant AskedOnce is violated.\n",
			runErr:      exitErr,
			wantProblem: `broken config must declare '\* EXPECT: <Rule>'`,
		},
		{
			name:        "broken config fails when EXPECT is not declared in config",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgUndeclaredExpect,
			out:         "Error: Invariant AskedOnce is violated.\n",
			runErr:      exitErr,
			wantProblem: `EXPECT "MissingRule" is not declared`,
		},
		{
			name:        "broken config fails when EXPECT mismatches violated invariant",
			cfgName:     "Reconcile.no-seen.broken.cfg",
			spec:        "Reconcile",
			cfg:         cfgExpected,
			out:         "Error: Invariant NothingLeft is violated.\n",
			runErr:      exitErr,
			wantProblem: `violated invariant "NothingLeft", expected BookedOnce`,
		},
		{
			name:        "broken config fails on syntax error",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgSingle,
			out:         "***Parse Error***\nEncountered \"==\" at line 5\n",
			runErr:      exitErr,
			wantProblem: "expected an invariant or property violation",
		},
		{
			name:        "broken config fails on type/evaluation error",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgSingle,
			out:         "Error: Evaluating invariant AskedOnce failed.\nTLC threw an unexpected exception.\n",
			runErr:      exitErr,
			wantProblem: "expected an invariant or property violation",
		},
		{
			name:        "broken config fails on missing file",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgSingle,
			out:         "Cannot find source file DebtRound.tla\n",
			runErr:      exitErr,
			wantProblem: "expected an invariant or property violation",
		},
		{
			name:        "broken config fails if unexpected TypeOK is violated",
			cfgName:     "Schedule.no-guard.broken.cfg",
			spec:        "Schedule",
			cfg:         cfgExpected,
			out:         "Error: Invariant TypeOK is violated.\n",
			runErr:      exitErr,
			wantProblem: `violated invariant "TypeOK", expected BookedOnce`,
		},
		{
			name:    "broken config passes when TypeOK is explicitly expected",
			cfgName: "Schedule.type-bug.broken.cfg",
			spec:    "Schedule",
			cfg:     cfgExpectTypeOK,
			out:     "Error: Invariant TypeOK is violated.\n",
			runErr:  exitErr,
		},
		{
			name:        "broken config fails if model passes with no violation",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgSingle,
			out:         "5,432 states generated, 1,234 distinct states found, 0 states left on queue.\n",
			wantProblem: "the guard it switches off is not needed",
		},
		{
			name:        "broken config fails if exit status is zero despite violation text",
			cfgName:     "DebtRound.no-note.broken.cfg",
			spec:        "DebtRound",
			cfg:         cfgSingle,
			out:         "Error: Invariant AskedOnce is violated.\n",
			wantProblem: "exited 0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, prob := evaluateTLC(tc.cfgName, tc.spec, tc.cfg, tc.out, tc.runErr)
			if res != tc.wantResult {
				t.Errorf("result = %q, want %q", res, tc.wantResult)
			}
			if tc.wantProblem == "" && prob != "" {
				t.Errorf("unexpected problem: %s", prob)
			}
			if tc.wantProblem != "" && !strings.Contains(prob, tc.wantProblem) {
				t.Errorf("problem = %q, want substring %q", prob, tc.wantProblem)
			}
		})
	}
}

func TestBrokenConfigExpectProblems(t *testing.T) {
	root := t.TempDir()
	area := filepath.Join(root, "sample")
	if err := os.MkdirAll(area, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCfg := func(name, body string) {
		if err := os.WriteFile(filepath.Join(area, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCfg("Good.ok.broken.cfg", "\\* EXPECT: Safety\nSPECIFICATION Spec\nINVARIANT Safety\n")
	writeCfg("GoodProp.ok.broken.cfg", "\\* EXPECT: Live\nSPECIFICATION Spec\nPROPERTY Live\n")
	writeCfg("Normal.cfg", "SPECIFICATION Spec\nINVARIANT Safety\n")
	writeCfg("Missing.bad.broken.cfg", "SPECIFICATION Spec\nINVARIANT Safety\n")
	writeCfg("Typo.bad.broken.cfg", "\\* EXPECT: NotDeclared\nSPECIFICATION Spec\nINVARIANT Safety\n")

	probs := brokenConfigExpectProblems(root, false)
	if len(probs) != 2 {
		t.Fatalf("got %d problems (%v), want 2", len(probs), probs)
	}
	if !strings.Contains(probs[0], "Missing.bad.broken.cfg") || !strings.Contains(probs[0], "must declare") {
		t.Errorf("probs[0] = %q, want missing EXPECT error", probs[0])
	}
	if !strings.Contains(probs[1], "Typo.bad.broken.cfg") || !strings.Contains(probs[1], "not declared") {
		t.Errorf("probs[1] = %q, want undeclared EXPECT error", probs[1])
	}
}

func TestRepoBrokenConfigsHaveExpect(t *testing.T) {
	if probs := brokenConfigExpectProblems(filepath.Join("..", "..", "formal"), false); len(probs) != 0 {
		t.Errorf("broken configs missing or invalid EXPECT:\n%s", strings.Join(probs, "\n"))
	}
}

func TestOrphanVectors(t *testing.T) {
	root := t.TempDir()
	genDir := filepath.Join(root, "generate")
	vecDir := filepath.Join(root, "vectors")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(vecDir, 0o755); err != nil {
		t.Fatal(err)
	}
	leanSrc := `/-
  nested /- write args "commented-nested.tsv" rows -/
  write args "commented-block.tsv" rows
-/
def main (args : List String) : IO Unit := do
  -- write args "commented-line.tsv" rows
  write args "active.tsv" rows
  write args "second.tsv" other
`
	if err := os.WriteFile(filepath.Join(genDir, "Sample.lean"), []byte(leanSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"active.tsv", "second.tsv", "stale.tsv", "commented-line.tsv", "commented-block.tsv", "commented-nested.tsv"} {
		if err := os.WriteFile(filepath.Join(vecDir, name), []byte("1\t2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := orphanVectors(genDir, vecDir)
	wantOrphans := []string{"commented-block.tsv", "commented-line.tsv", "commented-nested.tsv", "stale.tsv"}
	if len(got) != len(wantOrphans) {
		t.Fatalf("got %d orphans (%v), want %d (%v)", len(got), got, len(wantOrphans), wantOrphans)
	}
	for i, want := range wantOrphans {
		if !strings.Contains(got[i], want) || !strings.Contains(got[i], "orphan vector file") {
			t.Errorf("got[%d] = %q, want orphan report for %q", i, got[i], want)
		}
	}
}

func TestCompareVectorsDetectsOrphans(t *testing.T) {
	fresh := t.TempDir()
	committed := t.TempDir()
	for _, dir := range []string{fresh, committed} {
		if err := os.WriteFile(filepath.Join(dir, "current.tsv"), []byte("a\tb\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(committed, "orphan.tsv"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if probs := compareVectors(fresh, committed, false); len(probs) != 0 {
		t.Errorf("with checkOrphans=false got %v, want none", probs)
	}
	probs := compareVectors(fresh, committed, true)
	if len(probs) != 1 || !strings.Contains(probs[0], "orphan.tsv") || !strings.Contains(probs[0], "orphan vector file") {
		t.Errorf("with checkOrphans=true got %v, want single orphan report for orphan.tsv", probs)
	}
}

func TestRepoVectorsHaveNoOrphans(t *testing.T) {
	genDir := filepath.Join("..", "..", "formal", "lean", "generate")
	vecDir := filepath.Join("..", "..", "formal", "lean", "vectors")
	if probs := orphanVectors(genDir, vecDir); len(probs) != 0 {
		t.Errorf("orphan vector files in repo: %v", probs)
	}
}

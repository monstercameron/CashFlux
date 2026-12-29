// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// minCoverage is the share of statements each kernel package's tests must run.
const minCoverage = 90.0

// patience is how long the tests of one package may take. Those of apphost go through whole households
// and need more than 40 minutes on a slow machine with the race detector.
const patience = "-timeout=60m"

func command(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// build runs a go command that compiles. On a computer that many agents share, it waits for one of
// the places of ~/.cache/cf-slots/go.sh first, unless that script started this program and holds a
// place for it. CI and computers without the script run it at once.
func build(env []string, args ...string) (string, error) {
	home, err := os.UserHomeDir()
	script := filepath.ToSlash(filepath.Join(home, ".cache", "cf-slots", "go.sh"))
	if _, missing := os.Stat(script); err != nil || missing != nil || os.Getenv("CI") != "" || os.Getenv("CF_PLACE") != "" {
		return command("", env, "go", args...)
	}
	return command("", env, "bash", append([]string{script}, args...)...)
}

func tail(text string, lines int) []string {
	all := strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
	return all[max(0, len(all)-lines):]
}

// isFailLine reports whether line names a failing test or package.
func isFailLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "--- FAIL") || trimmed == "FAIL" || strings.HasPrefix(trimmed, "FAIL\t") || strings.HasPrefix(trimmed, "FAIL ")
}

// failure returns the part of a test run that says what went wrong: a data race from its start,
// because its cause stands first, with all other failing lines after it, and otherwise all failing
// test/package lines first, then what those tests said, then the other lines (cut to start and end
// when long).
func failure(out string) []string {
	if i := strings.Index(out, "WARNING: DATA RACE"); i >= 0 {
		race := strings.Split(strings.ReplaceAll(out[i:], "\r\n", "\n"), "\n")
		race = race[:min(len(race), 80):min(len(race), 80)]
		for _, line := range tail(out, math.MaxInt) {
			if isFailLine(line) && !slices.Contains(race, line) {
				race = append(race, line)
			}
		}
		return append(race, tail(out, 15)...)
	}
	var lines, fails, said, rest []string
	more := 0 // lines that still belong to what a test said
	for _, line := range tail(out, math.MaxInt) {
		if strings.HasPrefix(line, "ok  \t") || strings.HasPrefix(line, "?   \t") || strings.HasSuffix(line, "\t\tcoverage: 0.0% of statements") {
			continue
		}
		lines = append(lines, line)
		if isFailLine(line) {
			fails, more = append(fails, line), 0
			continue
		}
		if testSays.MatchString(line) {
			more = 8
		}
		if more > 0 && len(said) < 200 {
			said, more = append(said, line), more-1
		} else {
			rest = append(rest, line)
		}
	}
	if len(lines) <= 160 {
		return lines
	}
	if len(rest) > 160 {
		rest = append(append(rest[:100:100], "..."), rest[len(rest)-60:]...)
	}
	return append(append(fails, said...), rest...)
}

// testSays is the first line of what a test printed.
var testSays = regexp.MustCompile(`^\s+\w+_test\.go:\d+: `)

func checkVet(bool) (string, []string) {
	packages, err := goPackages()
	if err != nil {
		return "", []string{err.Error()}
	}
	for _, target := range []struct {
		name string
		env  []string
	}{{"native", nil}, {"wasm", []string{"GOOS=js", "GOARCH=wasm"}}} {
		if target.name == "wasm" && since != "" {
			if packages, err = changedPackages(packages); err != nil || len(packages) == 0 {
				break
			}
		}
		out, err := build(target.env, append([]string{"vet"}, packages...)...)
		if err != nil {
			return "", append([]string{"go vet, " + target.name}, tail(out, 20)...)
		}
	}
	if err != nil {
		return "", []string{err.Error()}
	}
	if since != "" {
		if failed := vetUsers(); failed != nil {
			return "", failed
		}
	}
	return "native and wasm", nil
}

// browserUsers are the packages outside the new app that are built for the browser.
var browserUsers = []string{"./cmd/cashflux-web", "./internal/ai"}

// altered matches a line of git diff -U0 that takes away or changes something other packages may use.
var altered = regexp.MustCompile(`(?m)^-(func |type |var |const |\t[A-Z]\w*[ (])`)

// vetUsers builds what imports a changed package and is on no other list: the current app for the
// browser, and the commands. The tests of a commit do not reach them, so a changed function would
// first fail on a train. A commit that only adds something breaks none of them, unless it changes
// what all packages are built with.
func vetUsers() []string {
	out, err := command("", nil, "git", "diff", "-U0", "--no-renames", "--no-color", since, "HEAD", "--", "*.go", ":!*_test.go")
	if err != nil {
		return []string{"git diff: " + err.Error(), out}
	}
	breaks := altered.MatchString(out)
	for _, target := range []struct {
		env  []string
		here func(string) bool
	}{
		{[]string{"GOOS=js", "GOARCH=wasm"}, func(p string) bool { return slices.Contains(browserUsers, p) }},
		{nil, func(p string) bool { return strings.HasPrefix(p, "./cmd/") }},
	} {
		imports, err := importsOf(target.env, ".", "./cmd/...", "./internal/...")
		if err != nil {
			return []string{err.Error()}
		}
		all := slices.Sorted(maps.Keys(imports))
		changed, err := changedPackages(all)
		if err != nil {
			return []string{err.Error()}
		}
		if !breaks && len(changed) < len(all) {
			return nil
		}
		users := usersOf(changed, imports)
		users = slices.DeleteFunc(users, func(p string) bool { return !target.here(p) })
		if len(users) == 0 {
			continue
		}
		if out, err := build(target.env, append([]string{"vet"}, users...)...); err != nil {
			return append([]string{"go vet of what uses the changed packages, " + strings.Join(target.env, " ")}, tail(out, 20)...)
		}
	}
	return nil
}

// importsOf returns what each package of the patterns imports, with its tests. A package without a
// file for this target is left out.
func importsOf(env []string, patterns ...string) (map[string][]string, error) {
	return listed(env, `{{if or .GoFiles .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}{{end}}`, patterns...)
}

// listed returns what go list prints for each package in format: its name, then other packages.
func listed(env []string, format string, patterns ...string) (map[string][]string, error) {
	out, err := command("", env, "go", append([]string{"list", "-e", "-f", format}, patterns...)...)
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.Join(tail(out, 5), "\n"))
	}
	return packagesIn(out), nil
}

// packagesIn reads the lines of listed. It writes the packages of this module as their folders.
func packagesIn(out string) map[string][]string {
	imports := make(map[string][]string)
	for line := range strings.Lines(out) {
		names := strings.Fields(line)
		for i, name := range names {
			if name+"/" == module {
				names[i] = "."
			} else if local, ok := strings.CutPrefix(name, module); ok {
				names[i] = "./" + local
			}
		}
		// go list also says here what it downloads.
		if len(names) > 0 && strings.HasPrefix(names[0], ".") {
			imports[names[0]] = names[1:]
		}
	}
	return imports
}

// checkCircles looks at every package, also with -since: a commit can close such a circle far away from
// what it changes, where its own tests do not reach, and Go refuses to build the tests there.
func checkCircles(bool) (string, []string) {
	var problems []string
	seen := 0
	for _, env := range [][]string{nil, {"GOOS=js", "GOARCH=wasm"}} {
		all, err := listed(env, `{{.ImportPath}} {{join .Imports " "}} | {{join .TestImports " "}}`, "./cmd/...", "./internal/...", "./tools/...")
		if err != nil {
			return "", []string{err.Error()}
		}
		imports, inTests := make(map[string][]string), make(map[string][]string)
		for name, both := range all {
			i := slices.Index(both, "|")
			imports[name], inTests[name] = both[:i], both[i+1:]
		}
		seen = max(seen, len(imports))
		for _, circle := range testCircles(imports, inTests) {
			if !slices.Contains(problems, circle) {
				problems = append(problems, circle)
			}
		}
	}
	return fmt.Sprintf("%d packages", seen), problems
}

// testCircles names each package whose own tests import something that imports the package again. A test in
// the package beside it, with _test at the end of its name, may do that.
func testCircles(imports, inTests map[string][]string) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(inTests)) {
		from := make(map[string]string) // how each package was reached
		var next []string
		reach := func(by string, packages []string) {
			for _, p := range packages {
				if _, ok := from[p]; !ok {
					from[p] = by
					next = append(next, p)
				}
			}
		}
		reach("", inTests[name])
		for len(next) > 0 && from[name] == "" {
			p := next[0]
			next = next[1:]
			reach(p, imports[p])
		}
		if from[name] == "" {
			continue
		}
		way := []string{name}
		for p := from[name]; p != ""; p = from[p] {
			way = append(way, p)
		}
		slices.Reverse(way)
		problems = append(problems, fmt.Sprintf("%s: its tests import %s: move the test to package %s_test", name, strings.Join(way, ", which imports "), path.Base(name)))
	}
	return problems
}

// usersOf returns the changed packages and those that import one of them.
func usersOf(changed []string, imports map[string][]string) []string {
	isChanged := func(p string) bool { return slices.Contains(changed, p) }
	var out []string
	for _, name := range slices.Sorted(maps.Keys(imports)) {
		if isChanged(name) || slices.ContainsFunc(imports[name], isChanged) {
			out = append(out, name)
		}
	}
	return out
}

// since is the commit of -since. Empty means that all packages are tested.
var since string

// changedPackages leaves only the packages with a file that differs from the commit of -since. It
// leaves all of them when something changed that every package depends on.
func changedPackages(packages []string) ([]string, error) {
	out, err := command("", nil, "git", "diff", "--name-only", "--no-renames", since, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("git diff: %w: %s", err, out)
	}
	changed := make(map[string]bool)
	for _, file := range strings.Fields(out) {
		if file == "go.mod" || strings.HasPrefix(file, "tools/kernelgate/") || strings.HasPrefix(file, ".github/") {
			return packages, nil
		}
		// A file for a test or one that is embedded belongs to the closest package above it.
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			if slices.Contains(packages, "./"+dir) {
				changed["./"+dir] = true
				break
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return !changed[p] }), nil
}

// sourceTests read the source of packages that their own package does not import, so that affected
// cannot see what breaks them. With -since they run for every commit.
var sourceTests = map[string]string{
	"./internal/ai":                "TestNobodyElseKnowsTheAddress",
	"./internal/atrest":            "TestNoRawSensitiveStorageWrites",
	"./internal/kerneltext":        "TestEveryReasonAgainstAnUndoHasWording|TestKernelCodesHaveWording|TestTheAppHasNoTextsOfTheOldOne",
	"./internal/kernel/apphost":    "TestOnlyWholeHouseholdsKeepReactionsOut",
	"./internal/kernelread/dues":   "TestOnlyTheListReadsStoredItems",
	"./internal/mainmoney":         "TestEveryAmountIsConvertedOrLeftOnPurpose",
	"./internal/webui/pages/admin": "TestNoExampleServerForUsers",
	"./internal/webui/wordcheck":   "TestTheKernelGivesEveryTextItsValues|TestThePagesGiveEveryTextItsValues",
}

// affected returns what a commit since -since can break: the packages it changed and those that import
// one of them, themselves or in their tests. The core of the kernel is always there, because its tests
// hold lists of what every area stores. gated are the packages of goPackages, others those of the
// current app.
func affected(gated []string) (packages, others []string, err error) {
	imports, err := importsOf(nil, "./internal/...")
	if err != nil {
		return nil, nil, err
	}
	all := slices.Sorted(maps.Keys(imports))
	changed, err := changedPackages(all)
	if err != nil {
		return nil, nil, err
	}
	if len(changed) == len(all) { // the train runs the current app
		return gated, nil, nil
	}
	reached := usersOf(changed, imports)
	for _, name := range all {
		if name != "./"+kernelDir && !slices.Contains(reached, name) {
			continue
		}
		if slices.Contains(gated, name) {
			packages = append(packages, name)
		} else {
			others = append(others, name)
		}
	}
	return packages, others, nil
}

func checkTests(bool) (string, []string) {
	packages, err := goPackages()
	if err != nil {
		return "", []string{err.Error()}
	}
	gated := packages
	if since != "" {
		var others []string
		if packages, others, err = affected(gated); err != nil {
			return "", []string{err.Error()}
		}
		if len(others) > 0 {
			if out, err := build(nil, append([]string{"test"}, others...)...); err != nil {
				return "", failure(out)
			}
		}
		names := slices.Sorted(maps.Values(sourceTests))
		run := []string{"test", "-run", "^(" + strings.Join(names, "|") + ")$"}
		if out, err := build(nil, append(run, slices.Sorted(maps.Keys(sourceTests))...)...); err != nil {
			return "", failure(out)
		}
	}
	if part != "" {
		return checkPart(packages)
	}
	kernelPackages := slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return !strings.HasPrefix(p, "./"+kernelDir) })
	args, race := testArgs()
	covers, profile := !web && len(kernelPackages) > 0, ""
	if covers {
		args = append(args, "-coverpkg="+strings.Join(kernelPackages, ","))
		profile = filepath.Join(os.TempDir(), fmt.Sprintf("kernelgate-%d.out", os.Getpid()))
	}
	profiles, problems := runTests(args, packages, profile)
	defer func() {
		for _, one := range profiles {
			os.Remove(one)
		}
	}()
	if len(problems) > 0 {
		return "", problems
	}
	if !covers {
		return fmt.Sprintf("%d packages of the interface, %s", len(packages), race), nil
	}
	coverage, err := packageCoverage(profiles...)
	if err != nil {
		return "", []string{err.Error()}
	}
	// With -since only some tests ran. Before a package is refused, those that are left count as well.
	if low := tooLow(coverage); since != "" && len(low) > 0 {
		more := profile + ".more"
		defer os.Remove(more)
		rest := slices.DeleteFunc(slices.Clone(gated), func(p string) bool { return slices.Contains(packages, p) })
		if len(rest) > 0 {
			out, err := build(nil, append([]string{"test", "-count=1", patience, "-coverpkg=./" + strings.Join(low, ",./"), "-coverprofile=" + more}, rest...)...)
			if err != nil {
				return "", failure(out)
			}
			if coverage, err = packageCoverage(append(profiles, more)...); err != nil {
				return "", []string{err.Error()}
			}
		}
	}
	for _, name := range tooLow(coverage) {
		problems = append(problems, fmt.Sprintf("%s: %.1f%% covered, the minimum is %.0f%%", name, coverage[name], minCoverage))
	}
	lowest := 100.0
	for name, percent := range coverage {
		if !elsewhere(name) {
			lowest = min(lowest, percent)
		}
	}
	return fmt.Sprintf("%d packages covered, lowest %.1f%%, %s", len(coverage), lowest, race), problems
}

// testArgs are the arguments of every test run, and a word on the race detector, which is not
// available on Windows for ARM; CI runs it.
func testArgs() ([]string, string) {
	args := []string{"test", "-count=1", "-shuffle=on", patience}
	if runtime.GOOS == "windows" && runtime.GOARCH == "arm64" {
		return args, "no race detector here"
	}
	return append(args, "-race"), "race detector on"
}

// checkPart runs one part of the tests of the interface or of the logic, as -part says. The tests of the
// whole app and those of whole households run one after the other, so they are dealt out by name. Those of the
// other packages of the interface are in the first part; those of the logic run with -logic alone.
func checkPart(packages []string) (string, []string) {
	var number, parts int
	if _, err := fmt.Sscanf(part, "%d/%d", &number, &parts); err != nil || number < 1 || number > parts || web == logic {
		return "", []string{"-part takes a number like 2/4 and needs -web or -logic"}
	}
	whole, what := "./"+webDir, "the whole app"
	if logic {
		whole, what = wide, "whole households"
	}
	args, race := testArgs()
	if web && number == 1 {
		others := slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return p == whole })
		if out, err := build(nil, append(slices.Clone(args), others...)...); err != nil {
			return "", failure(out)
		}
	}
	list, err := build(nil, "test", "-list", ".", whole)
	if err != nil {
		return "", tail(list, 20)
	}
	mine := dealt(list, number, parts)
	if len(mine) == 0 {
		return "", []string{"no test is in part " + part}
	}
	if out, err := build(nil, append(args, "-run", "^("+strings.Join(mine, "|")+")$", whole)...); err != nil {
		return "", failure(out)
	}
	return fmt.Sprintf("part %s, %d tests of %s, %s", part, len(mine), what, race), nil
}

// dealt returns the tests of one part from the answer of go test -list. Every test is in exactly one.
func dealt(list string, number, parts int) []string {
	var mine []string
	i := 0
	for line := range strings.Lines(list) {
		name := strings.TrimSpace(line)
		if !strings.HasPrefix(name, "Test") && !strings.HasPrefix(name, "Example") && !strings.HasPrefix(name, "Fuzz") {
			continue
		}
		if i%parts == number-1 {
			mine = append(mine, name)
		}
		i++
	}
	return mine
}

// elsewhere reports a package whose coverage this run cannot judge. With -area and -since the core
// lacks the tests of the other areas, which cover part of it.
func elsewhere(name string) bool {
	base := filepath.Base(name)
	return base == "kerneltest" || len(only) > 0 && !slices.Contains(only, base) || since != "" && name == kernelDir
}

// tooLow returns the packages that miss the minimum, in order.
func tooLow(coverage map[string]float64) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(coverage)), func(name string) bool {
		return elsewhere(name) || coverage[name] >= minCoverage
	})
}

// packageCoverage merges cover profiles over all their test binaries and returns percent by package.
func packageCoverage(profiles ...string) (map[string]float64, error) {
	var raw []byte
	for _, profile := range profiles {
		one, err := os.ReadFile(profile)
		if err != nil {
			return nil, err
		}
		raw = append(raw, one...)
	}
	type block struct {
		statements int
		run        bool
	}
	blocks := make(map[string]block)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 {
			continue
		}
		statements, errA := strconv.Atoi(fields[1])
		runs, errB := strconv.Atoi(fields[2])
		if errA != nil || errB != nil {
			continue
		}
		blocks[fields[0]] = block{statements, blocks[fields[0]].run || runs > 0}
	}
	covered, all := make(map[string]int), make(map[string]int)
	for where, b := range blocks {
		name := strings.TrimPrefix(where[:strings.LastIndex(where, "/")], module)
		all[name] += b.statements
		if b.run {
			covered[name] += b.statements
		}
	}
	out := make(map[string]float64, len(all))
	for name, n := range all {
		out[name] = 100 * float64(covered[name]) / float64(max(n, 1))
	}
	return out, nil
}

// find returns the first match of a pattern under a tools folder, or the program on PATH.
func find(variable, folder, pattern, program string) string {
	root := os.Getenv(variable)
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, "tools", folder)
	}
	if matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern))); err == nil && len(matches) > 0 {
		return matches[0]
	}
	if program == "" {
		return ""
	}
	found, err := exec.LookPath(program)
	if err != nil {
		return ""
	}
	return found
}

func executable(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// statesFound matches TLC's final state-count line, including comma-grouped counts over 999
// (e.g. "1,234 distinct states found, 0 states left").
var statesFound = regexp.MustCompile(`(?m)(?:^|\s)(\d+(?:,\d{3})*) distinct states found, 0 states left`)

type tlcViolation struct {
	kind string // "invariant", "action property", "property", or "temporal property"
	name string // violated invariant or property name; empty for "temporal property"
}

type tlaConfig struct {
	expected   []string // names from \* EXPECT ... or (* EXPECT ... *) comments
	invariants []string // names declared under INVARIANT / INVARIANTS
	properties []string // names declared under PROPERTY / PROPERTIES
}

var (
	invariantViolated      = regexp.MustCompile(`(?m)^Error:\s+Invariant\s+([A-Za-z0-9_!]+)\s+is violated(?:\.| by the initial state[:.])`)
	actionPropertyViolated = regexp.MustCompile(`(?m)^Error:\s+Action property\s+([A-Za-z0-9_!]+)\s+is violated\.`)
	propertyViolated       = regexp.MustCompile(`(?m)^Error:\s+Property\s+([A-Za-z0-9_!]+)\s+is violated\.`)
	temporalViolated       = regexp.MustCompile(`(?m)^Error:\s+Temporal properties were violated\.`)
	expectAnnotation       = regexp.MustCompile(`(?im)(?:\\\*|\(\*)\s*EXPECT(?:[-_\s]+(?:INVARIANT|PROPERTY|VIOLATION))?\s*:?\s*([A-Za-z_][A-Za-z0-9_]*)`)
)

// parseTLCStates returns the distinct-state count from TLC's final summary line, both as printed
// (preserving commas for readability) and as an integer.
func parseTLCStates(out string) (raw string, count int, ok bool) {
	normalized := strings.ReplaceAll(out, "\r\n", "\n")
	matches := statesFound.FindAllStringSubmatch(normalized, -1)
	if len(matches) == 0 {
		return "", 0, false
	}
	raw = matches[len(matches)-1][1]
	n, err := strconv.Atoi(strings.ReplaceAll(raw, ",", ""))
	if err != nil {
		return "", 0, false
	}
	return raw, n, true
}

// parseTLCViolation reports whether TLC output shows a genuine INVARIANT or PROPERTY violation,
// as opposed to a syntax, parse, missing-file, deadlock, assumption, or type/evaluation error.
func parseTLCViolation(out string) (tlcViolation, bool) {
	normalized := strings.ReplaceAll(out, "\r\n", "\n")
	if m := invariantViolated.FindStringSubmatch(normalized); m != nil {
		return tlcViolation{kind: "invariant", name: m[1]}, true
	}
	if m := actionPropertyViolated.FindStringSubmatch(normalized); m != nil {
		return tlcViolation{kind: "action property", name: m[1]}, true
	}
	if m := propertyViolated.FindStringSubmatch(normalized); m != nil {
		return tlcViolation{kind: "property", name: m[1]}, true
	}
	if temporalViolated.MatchString(normalized) {
		return tlcViolation{kind: "temporal property"}, true
	}
	return tlcViolation{}, false
}

// stripTLAComments removes TLA+ line comments (\* ...) and nested block comments ((* ... *))
// while preserving string literals.
func stripTLAComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	depth := 0
	inString := false
	for i := 0; i < len(src); {
		if inString {
			ch := src[i]
			b.WriteByte(ch)
			i++
			if ch == '\\' && i < len(src) {
				b.WriteByte(src[i])
				i++
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if depth > 0 {
			if i+1 < len(src) && src[i] == '(' && src[i+1] == '*' {
				depth++
				i += 2
			} else if i+1 < len(src) && src[i] == '*' && src[i+1] == ')' {
				depth--
				i += 2
			} else {
				if src[i] == '\n' {
					b.WriteByte('\n')
				}
				i++
			}
			continue
		}
		if i+1 < len(src) && src[i] == '(' && src[i+1] == '*' {
			depth = 1
			i += 2
			continue
		}
		if i+1 < len(src) && src[i] == '\\' && src[i+1] == '*' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if src[i] == '"' {
			inString = true
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

var tlaCfgKeywords = map[string]bool{
	"SPECIFICATION":      true,
	"INIT":               true,
	"NEXT":               true,
	"CONSTANT":           true,
	"CONSTANTS":          true,
	"INVARIANT":          true,
	"INVARIANTS":         true,
	"PROPERTY":           true,
	"PROPERTIES":         true,
	"CONSTRAINT":         true,
	"CONSTRAINTS":        true,
	"ACTION_CONSTRAINT":  true,
	"ACTION_CONSTRAINTS": true,
	"SYMMETRY":           true,
	"VIEW":               true,
	"ALIAS":              true,
	"POSTCONDITION":      true,
	"CHECK_DEADLOCK":     true,
	"TERMINAL":           true,
}

// parseTLAConfig extracts declared INVARIANT/PROPERTY names and any explicit EXPECT comment
// annotations from a TLA+ .cfg file.
func parseTLAConfig(content string) tlaConfig {
	var cfg tlaConfig
	for _, m := range expectAnnotation.FindAllStringSubmatch(content, -1) {
		if !slices.Contains(cfg.expected, m[1]) {
			cfg.expected = append(cfg.expected, m[1])
		}
	}
	section := ""
	for _, tok := range strings.Fields(stripTLAComments(content)) {
		if tlaCfgKeywords[tok] {
			switch tok {
			case "INVARIANT", "INVARIANTS":
				section = "invariant"
			case "PROPERTY", "PROPERTIES":
				section = "property"
			default:
				section = ""
			}
			continue
		}
		switch section {
		case "invariant":
			if !slices.Contains(cfg.invariants, tok) {
				cfg.invariants = append(cfg.invariants, tok)
			}
		case "property":
			if !slices.Contains(cfg.properties, tok) {
				cfg.properties = append(cfg.properties, tok)
			}
		}
	}
	return cfg
}

func checkBrokenViolation(name string, cfg tlaConfig, v tlcViolation) string {
	if len(cfg.expected) == 0 {
		return name + `: broken config must declare '\* EXPECT: <Rule>'`
	}
	for _, want := range cfg.expected {
		if !slices.Contains(cfg.invariants, want) && !slices.Contains(cfg.properties, want) {
			return fmt.Sprintf("%s: EXPECT %q is not declared under INVARIANT or PROPERTY", name, want)
		}
	}
	if v.name != "" {
		if !slices.Contains(cfg.expected, v.name) {
			return fmt.Sprintf("%s: violated %s %q, expected %s", name, v.kind, v.name, strings.Join(cfg.expected, " or "))
		}
		return ""
	}
	for _, want := range cfg.expected {
		if slices.Contains(cfg.properties, want) {
			return ""
		}
	}
	return fmt.Sprintf("%s: violated temporal property, expected %s", name, strings.Join(cfg.expected, " or "))
}

// brokenConfigExpectProblems checks that every *.broken.cfg under formalDir declares at least
// one \* EXPECT: <Rule> annotation naming an INVARIANT or PROPERTY declared in that config.
func brokenConfigExpectProblems(formalDir string, honorArea bool) []string {
	configs, err := filepath.Glob(filepath.Join(filepath.FromSlash(formalDir), "*", "*.broken.cfg"))
	if err != nil {
		return []string{err.Error()}
	}
	slices.Sort(configs)
	var problems []string
	for _, config := range configs {
		if honorArea && left(filepath.ToSlash(filepath.Dir(config))) {
			continue
		}
		raw, err := os.ReadFile(config)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		cfg := parseTLAConfig(string(raw))
		rel := filepath.ToSlash(config)
		if len(cfg.expected) == 0 {
			problems = append(problems, rel+`: broken config must declare '\* EXPECT: <Rule>'`)
			continue
		}
		for _, want := range cfg.expected {
			if !slices.Contains(cfg.invariants, want) && !slices.Contains(cfg.properties, want) {
				problems = append(problems, fmt.Sprintf("%s: EXPECT %q is not declared under INVARIANT or PROPERTY", rel, want))
			}
		}
	}
	return problems
}

func evaluateTLC(name, spec string, cfg tlaConfig, out string, runErr error) (result, problem string) {
	normalized := strings.ReplaceAll(out, "\r\n", "\n")
	violation, violated := parseTLCViolation(normalized)
	rawStates, _, finished := parseTLCStates(normalized)
	if strings.HasSuffix(name, ".broken.cfg") {
		if runErr != nil && violated {
			if problem := checkBrokenViolation(name, cfg, violation); problem != "" {
				return "", problem
			}
			return "", ""
		}
		if runErr == nil && !violated && finished {
			return "", name + ": the guard it switches off is not needed, or the model does not exercise it"
		}
		if runErr == nil && violated {
			return "", name + ": checker exited 0 despite reported violation: " + strings.Join(tail(normalized, 40), "\n          ")
		}
		return "", name + ": expected an invariant or property violation, got: " + strings.Join(append(tail(normalized, 40), fmt.Sprint(runErr)), "\n          ")
	}
	if runErr != nil || violated || !finished {
		return "", name + ": " + strings.Join(tail(normalized, 40), "\n          ")
	}
	return spec + " " + rawStates + " states", ""
}

// checkTLA model-checks every configuration under formal. A file named *.broken.cfg switches one
// guard off and must fail with a violated invariant or property, which shows the specification has teeth.
func checkTLA(bool) (string, []string) {
	java := find("TLA_HOME", "tla", "jre/*/bin/"+executable("java"), "java")
	jar := find("TLA_HOME", "tla", "tla2tools.jar", "")
	if java == "" || jar == "" {
		return "", []string{"Java or tla2tools.jar was not found: see docs/adr/0001-kernel.md, Tools"}
	}
	configs, err := filepath.Glob(filepath.FromSlash("formal/*/*.cfg"))
	configs = slices.DeleteFunc(configs, func(c string) bool { return left(filepath.ToSlash(filepath.Dir(c))) })
	if err != nil || len(configs) == 0 {
		return "", []string{"there are no TLA+ configurations under formal"}
	}
	results := make([]string, len(configs))
	problems := make([]string, len(configs))
	slots := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, config := range configs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i], problems[i] = modelCheck(java, jar, config)
		})
	}
	wg.Wait()
	problems = slices.DeleteFunc(problems, func(p string) bool { return p == "" })
	return strings.Join(slices.DeleteFunc(results, func(r string) bool { return r == "" }), ", "), problems
}

func modelCheck(java, jar, config string) (result, problem string) {
	rawCfg, err := os.ReadFile(config)
	if err != nil {
		return "", err.Error()
	}
	cfg := parseTLAConfig(string(rawCfg))
	scratch, err := os.MkdirTemp("", "tlc")
	if err != nil {
		return "", err.Error()
	}
	defer os.RemoveAll(scratch)
	// TLC unpacks its standard modules under fixed names in the temporary folder, so runs that share
	// one overwrite each other's files.
	name := filepath.Base(config)
	spec, _, _ := strings.Cut(name, ".")
	out, err := command(filepath.Dir(config), nil, java, "-XX:+UseParallelGC", "-Djava.io.tmpdir="+scratch, "-cp", jar, "tlc2.TLC",
		"-workers", "4", "-metadir", scratch, "-config", name, spec+".tla")
	return evaluateTLC(name, spec, cfg, out, err)
}

// unproved are the ways to state something in Lean without proving it.
var unproved = regexp.MustCompile(`\b(sorry|admit|axiom|native_decide|implemented_by|extern|unsafe|partial)\b`)

const leanDir = "formal/lean"

// checkLean builds the proofs and checks that the committed test numbers are the ones the proved
// definitions produce.
func checkLean(update bool) (string, []string) {
	lake := find("LEAN_HOME", "lean", "dist/*/bin/"+executable("lake"), "lake")
	if lake == "" {
		return "", []string{"lake was not found: see docs/adr/0001-kernel.md, Tools"}
	}
	proofs, errA := leanFiles("CashFlux")
	generators, errB := leanFiles("generate")
	if errA != nil || errB != nil || len(proofs) == 0 || len(generators) == 0 {
		return "", []string{"there are no proofs under " + leanDir}
	}
	var problems []string
	theorems := 0
	build := []string{"build"}
	for _, name := range proofs {
		build = append(build, "CashFlux."+strings.TrimSuffix(filepath.Base(name), ".lean"))
		text, err := os.ReadFile(name)
		if err != nil {
			return "", []string{err.Error()}
		}
		if found := unproved.Find(text); found != nil {
			problems = append(problems, fmt.Sprintf("%s: %q is not a proof", name, found))
		}
		theorems += bytes.Count(text, []byte("\ntheorem "))
	}
	if out, err := command(leanDir, nil, lake, build...); err != nil || strings.Contains(out, "warning:") {
		return "", append(append(problems, leanWarnings(out)...), tail(out, 40)...)
	}
	target := "vectors"
	if !update {
		scratch, err := os.MkdirTemp("", "vectors")
		if err != nil {
			return "", append(problems, err.Error())
		}
		defer os.RemoveAll(scratch)
		target = scratch
	}
	for _, name := range generators {
		if out, err := command(leanDir, nil, lake, "env", "lean", "--run", "generate/"+filepath.Base(name), target); err != nil {
			return "", append(problems, tail(out, 20)...)
		}
	}
	vectorsDir := filepath.Join(filepath.FromSlash(leanDir), "vectors")
	if !update {
		problems = append(problems, compareVectors(target, vectorsDir, len(only) == 0)...)
	} else if len(only) == 0 {
		problems = append(problems, orphanVectors(filepath.Join(filepath.FromSlash(leanDir), "generate"), vectorsDir)...)
	}
	return fmt.Sprintf("%d theorems, test numbers current", theorems), problems
}

// leanWarnings returns the lines of a build that say what is wrong, each with the line after it. They stand
// where the file was built, which can be far from the end.
func leanWarnings(out string) []string {
	var found []string
	lines := tail(out, math.MaxInt)
	for i, line := range lines {
		if strings.Contains(line, "warning:") || strings.Contains(line, "error:") {
			found = append(found, lines[i:min(i+2, len(lines))]...)
		}
	}
	return found[:min(len(found), 40)]
}

// leanBase are the Lean files that belong to no area.
var leanBase = []string{"Rounding", "Conversion", "Allocation", "Testing", "Core"}

// leanFiles lists the Lean files in a folder. With -area it keeps the shared ones and those whose
// name starts with one of the areas.
func leanFiles(folder string) ([]string, error) {
	names, err := filepath.Glob(filepath.Join(filepath.FromSlash(leanDir), folder, "*.lean"))
	return slices.DeleteFunc(names, func(name string) bool {
		base := strings.TrimSuffix(filepath.Base(name), ".lean")
		return len(only) > 0 && !slices.Contains(leanBase, base) && !slices.ContainsFunc(only, func(area string) bool {
			return strings.HasPrefix(strings.ToLower(base), area)
		})
	}), err
}

func compareVectors(fresh, committed string, checkOrphans bool) []string {
	names, err := filepath.Glob(filepath.Join(fresh, "*.tsv"))
	if err != nil || len(names) == 0 {
		return []string{"the files in " + leanDir + "/generate wrote nothing"}
	}
	produced := make(map[string]bool, len(names))
	var problems []string
	for _, name := range names {
		base := filepath.Base(name)
		produced[base] = true
		want, errA := os.ReadFile(name)
		got, errB := os.ReadFile(filepath.Join(committed, base))
		if errA != nil || errB != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			problems = append(problems, base+" is out of date: run go run ./tools/kernelgate -update")
		}
	}
	if checkOrphans {
		existing, err := filepath.Glob(filepath.Join(committed, "*.tsv"))
		if err != nil {
			return append(problems, err.Error())
		}
		for _, vec := range existing {
			if !produced[filepath.Base(vec)] {
				problems = append(problems, filepath.ToSlash(vec)+": orphan vector file (no generator in "+leanDir+"/generate writes it)")
			}
		}
	}
	return problems
}

var leanTSVLiteral = regexp.MustCompile(`"([A-Za-z0-9._-]+\.tsv)"`)

// stripLeanComments removes Lean line comments (-- ...) and nested block comments (/- ... -/)
// while preserving string literals.
func stripLeanComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	depth := 0
	inString := false
	for i := 0; i < len(src); {
		if inString {
			ch := src[i]
			b.WriteByte(ch)
			i++
			if ch == '\\' && i < len(src) {
				b.WriteByte(src[i])
				i++
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if depth > 0 {
			if i+1 < len(src) && src[i] == '/' && src[i+1] == '-' {
				depth++
				i += 2
			} else if i+1 < len(src) && src[i] == '-' && src[i+1] == '/' {
				depth--
				i += 2
			} else {
				if src[i] == '\n' {
					b.WriteByte('\n')
				}
				i++
			}
			continue
		}
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '-' {
			depth = 1
			i += 2
			continue
		}
		if i+1 < len(src) && src[i] == '-' && src[i+1] == '-' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if src[i] == '"' {
			inString = true
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

// orphanVectors reports any .tsv file in vectorsDir that is not written by any .lean generator in
// generateDir, so stale or hand-edited vectors cannot silently drift.
func orphanVectors(generateDir, vectorsDir string) []string {
	genPath := filepath.FromSlash(generateDir)
	vecPath := filepath.FromSlash(vectorsDir)
	generators, err := filepath.Glob(filepath.Join(genPath, "*.lean"))
	if err != nil {
		return []string{err.Error()}
	}
	written := make(map[string]bool)
	for _, gen := range generators {
		text, err := os.ReadFile(gen)
		if err != nil {
			return []string{err.Error()}
		}
		cleaned := stripLeanComments(string(text))
		for _, m := range leanTSVLiteral.FindAllStringSubmatch(cleaned, -1) {
			written[m[1]] = true
		}
	}
	vectors, err := filepath.Glob(filepath.Join(vecPath, "*.tsv"))
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	for _, vec := range vectors {
		if !written[filepath.Base(vec)] {
			problems = append(problems, fmt.Sprintf("%s: orphan vector file (no generator in %s writes it)", filepath.ToSlash(vec), filepath.ToSlash(generateDir)))
		}
	}
	return problems
}

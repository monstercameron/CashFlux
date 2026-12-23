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
// and need about 10 minutes, the default of go test, on a slow machine with the race detector.
const patience = "-timeout=20m"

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

// failure returns the part of a test run that says what went wrong: a data race from its start,
// because its cause stands first, and otherwise all but the packages that passed or have no tests.
// Of a long output it returns the start and the end.
func failure(out string) []string {
	if i := strings.Index(out, "WARNING: DATA RACE"); i >= 0 {
		race := strings.Split(strings.ReplaceAll(out[i:], "\r\n", "\n"), "\n")
		return append(race[:min(len(race), 80)], tail(out, 15)...)
	}
	var lines []string
	for _, line := range tail(out, math.MaxInt) {
		if !strings.HasPrefix(line, "ok  \t") && !strings.HasPrefix(line, "?   \t") && !strings.HasSuffix(line, "\t\tcoverage: 0.0% of statements") {
			lines = append(lines, line)
		}
	}
	if len(lines) > 160 {
		return append(append(lines[:100:100], "..."), lines[len(lines)-60:]...)
	}
	return lines
}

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
	if failed := checkTestCycles(""); failed != nil {
		return "", failed
	}
	if since != "" {
		if failed := vetUsers(); failed != nil {
			return "", failed
		}
	}
	return "native and wasm", nil
}

// checkTestCycles lists every internal package with its tests, without compiling, so an import cycle in
// a test several steps away from a changed package is caught on the commit that introduces it.
func checkTestCycles(dir string) []string {
	const format = `{{if .Error}}{{.ImportPath}}: {{.Error.Err}}{{println}}{{end}}{{range .DepsErrors}}{{.Err}}{{println}}{{end}}`
	for _, target := range []struct {
		name string
		env  []string
	}{{"native", nil}, {"wasm", []string{"GOOS=js", "GOARCH=wasm"}}} {
		out, err := command(dir, target.env, "go", "list", "-e", "-test", "-f", format, "./internal/...")
		if err != nil {
			return append([]string{"go list -test, " + target.name}, tail(out, 20)...)
		}
		var cycles []string
		for line := range strings.Lines(out) {
			line = strings.TrimSpace(line)
			if strings.Contains(line, "import cycle") && !slices.Contains(cycles, line) {
				cycles = append(cycles, line)
			}
		}
		if len(cycles) > 0 {
			return append([]string{"import cycle in tests, " + target.name}, cycles...)
		}
	}
	return nil
}

// browserUsers are the packages outside the new app that are built for the browser.
var browserUsers = []string{".", "./cmd/cashflux-web", "./internal/ai", "./internal/app", "./internal/screens", "./internal/uistate"}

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

// oldScreenTests lint the screens of the current app and have been red for long; the job "The current
// app" of CI skips them too.
const oldScreenTests = "^(TestHooksKeepStableOrder|TestScreensUseCanonicalFontTokens|TestNoNewHardcodedEnglish|TestScreensUseCanonicalLayoutTokens)$"

// sourceTests read the source of packages that their own package does not import, so that affected
// cannot see what breaks them. With -since they run for every commit.
var sourceTests = map[string]string{
	"./internal/ai":                "TestNobodyElseKnowsTheAddress",
	"./internal/atrest":            "TestNoRawSensitiveStorageWrites",
	"./internal/i18n":              "TestEveryReasonAgainstAnUndoHasWording|TestKernelCodesHaveWording|TestCodesOfPlanningAreasHaveWording|TestScreensKeyCoverage",
	"./internal/kernel/apphost":    "TestOnlyWholeHouseholdsKeepReactionsOut",
	"./internal/kernelread/dues":   "TestOnlyTheListReadsStoredItems",
	"./internal/mainmoney":         "TestEveryAmountIsConvertedOrLeftOnPurpose",
	"./internal/webui/pages/admin": "TestNoExampleServerForUsers",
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
	profile := filepath.Join(os.TempDir(), fmt.Sprintf("kernelgate-%d.out", os.Getpid()))
	defer os.Remove(profile)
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
			if out, err := build(nil, append([]string{"test", "-skip", oldScreenTests}, others...)...); err != nil {
				return "", failure(out)
			}
		}
		names := slices.Sorted(maps.Values(sourceTests))
		run := []string{"test", "-run", "^(" + strings.Join(names, "|") + ")$"}
		if out, err := build(nil, append(run, slices.Sorted(maps.Keys(sourceTests))...)...); err != nil {
			return "", failure(out)
		}
	}
	kernelPackages := slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return !strings.HasPrefix(p, "./"+kernelDir) })
	// The race detector is not available on Windows for ARM; CI runs it.
	args := []string{"test", "-count=1", "-shuffle=on", patience}
	covers := !web && len(kernelPackages) > 0
	if covers {
		args = append(args, "-coverpkg="+strings.Join(kernelPackages, ","), "-coverprofile="+profile)
	}
	race := "no race detector here"
	if runtime.GOOS != "windows" || runtime.GOARCH != "arm64" {
		args, race = append(args, "-race"), "race detector on"
	}
	out, err := build(nil, append(args, packages...)...)
	if err != nil {
		return "", failure(out)
	}
	if !covers {
		return fmt.Sprintf("%d packages of the interface, %s", len(packages), race), nil
	}
	coverage, err := packageCoverage(profile)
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
			if coverage, err = packageCoverage(profile, more); err != nil {
				return "", []string{err.Error()}
			}
		}
	}
	var problems []string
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

var statesFound = regexp.MustCompile(`(\d+) distinct states found, 0 states left`)

// checkTLA model-checks every configuration under formal. A file named *.broken.cfg switches one
// guard off and must fail with a violated invariant, which shows the specification has teeth.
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
	violated := strings.Contains(out, "is violated")
	if strings.HasSuffix(name, ".broken.cfg") {
		if violated {
			return "", ""
		}
		if statesFound.MatchString(out) {
			return "", name + ": the guard it switches off is not needed, or the model does not exercise it"
		}
		return "", name + ": the checker did not finish: " + strings.Join(append(tail(out, 40), fmt.Sprint(err)), "\n          ")
	}
	states := statesFound.FindStringSubmatch(out)
	if err != nil || violated || states == nil {
		return "", name + ": " + strings.Join(tail(out, 40), "\n          ")
	}
	return spec + " " + states[1] + " states", ""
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
		return "", append(problems, tail(out, 40)...)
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
	if !update {
		problems = append(problems, compareVectors(target)...)
	}
	return fmt.Sprintf("%d theorems, test numbers current", theorems), problems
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

func compareVectors(fresh string) []string {
	names, err := filepath.Glob(filepath.Join(fresh, "*.tsv"))
	if err != nil || len(names) == 0 {
		return []string{"the files in " + leanDir + "/generate wrote nothing"}
	}
	var problems []string
	for _, name := range names {
		want, errA := os.ReadFile(name)
		got, errB := os.ReadFile(filepath.Join(leanDir, "vectors", filepath.Base(name)))
		if errA != nil || errB != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			problems = append(problems, filepath.Base(name)+" is out of date: run go run ./tools/kernelgate -update")
		}
	}
	return problems
}

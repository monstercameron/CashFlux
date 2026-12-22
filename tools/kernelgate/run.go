// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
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

func command(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func tail(text string, lines int) []string {
	all := strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
	return all[max(0, len(all)-lines):]
}

func present(patterns ...string) []string {
	return slices.DeleteFunc(patterns, func(pattern string) bool {
		_, err := os.Stat(strings.TrimSuffix(pattern, "/..."))
		return err != nil
	})
}

func checkVet(bool) (string, []string) {
	packages := present("./"+kernelDir+"/...", "./"+webDir+"/...", "./internal/money", "./internal/currency", "./internal/stopgap")
	for _, target := range []struct {
		name string
		env  []string
	}{{"native", nil}, {"wasm", []string{"GOOS=js", "GOARCH=wasm"}}} {
		out, err := command("", target.env, "go", append([]string{"vet"}, packages...)...)
		if err != nil {
			return "", append([]string{"go vet, " + target.name}, tail(out, 20)...)
		}
	}
	return "native and wasm", nil
}

func checkTests(bool) (string, []string) {
	profile := filepath.Join(os.TempDir(), fmt.Sprintf("kernelgate-%d.out", os.Getpid()))
	defer os.Remove(profile)
	packages := present("./"+kernelDir+"/...", "./"+webDir+"/...", "./internal/money", "./internal/currency", "./internal/stopgap")
	// The race detector is not available on Windows for ARM; CI runs it.
	args := []string{"test", "-count=1", "-shuffle=on", "-coverpkg=./" + kernelDir + "/...", "-coverprofile=" + profile}
	race := "no race detector here"
	if runtime.GOOS != "windows" || runtime.GOARCH != "arm64" {
		args, race = append(args, "-race"), "race detector on"
	}
	out, err := command("", nil, "go", append(args, packages...)...)
	if err != nil {
		return "", tail(out, 60)
	}
	coverage, err := packageCoverage(profile)
	if err != nil {
		return "", []string{err.Error()}
	}
	var problems []string
	lowest := 100.0
	for name, percent := range coverage {
		if filepath.Base(name) == "kerneltest" {
			continue
		}
		lowest = min(lowest, percent)
		if percent < minCoverage {
			problems = append(problems, fmt.Sprintf("%s: %.1f%% covered, the minimum is %.0f%%", name, percent, minCoverage))
		}
	}
	slices.Sort(problems)
	return fmt.Sprintf("%d packages covered, lowest %.1f%%, %s", len(coverage), lowest, race), problems
}

// packageCoverage merges a cover profile over all test binaries and returns percent by package.
func packageCoverage(profile string) (map[string]float64, error) {
	raw, err := os.ReadFile(profile)
	if err != nil {
		return nil, err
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
	name := filepath.Base(config)
	spec, _, _ := strings.Cut(name, ".")
	out, err := command(filepath.Dir(config), nil, java, "-XX:+UseParallelGC", "-cp", jar, "tlc2.TLC",
		"-workers", "4", "-metadir", scratch, "-config", name, spec+".tla")
	violated := strings.Contains(out, "is violated")
	if strings.HasSuffix(name, ".broken.cfg") {
		if !violated {
			return "", name + ": the guard it switches off is not needed, or the model does not exercise it"
		}
		return "", ""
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
	proofs, err := filepath.Glob(filepath.FromSlash(leanDir + "/CashFlux/*.lean"))
	if err != nil || len(proofs) == 0 {
		return "", []string{"there are no proofs under " + leanDir}
	}
	var problems []string
	theorems := 0
	for _, name := range proofs {
		text, err := os.ReadFile(name)
		if err != nil {
			return "", []string{err.Error()}
		}
		if found := unproved.Find(text); found != nil {
			problems = append(problems, fmt.Sprintf("%s: %q is not a proof", name, found))
		}
		theorems += bytes.Count(text, []byte("\ntheorem "))
	}
	if out, err := command(leanDir, nil, lake, "build"); err != nil || strings.Contains(out, "warning:") {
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
	if out, err := command(leanDir, nil, lake, "env", "lean", "--run", "Vectors.lean", target); err != nil {
		return "", append(problems, tail(out, 20)...)
	}
	if !update {
		problems = append(problems, compareVectors(target)...)
	}
	return fmt.Sprintf("%d theorems, test numbers current", theorems), problems
}

func compareVectors(fresh string) []string {
	names, err := filepath.Glob(filepath.Join(fresh, "*.tsv"))
	if err != nil || len(names) == 0 {
		return []string{"Vectors.lean wrote nothing"}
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

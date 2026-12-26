// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
)

// screensBudget records how often each old screen file still calls business logic directly. The
// numbers may only go down, and a new file starts at zero.
const screensBudget = "docs/port/screens-budget.json"

// viewPackages may be called from a screen: they draw, hold UI state or supply copy.
var viewPackages = []string{"ui", "ui/tw", "uistate", "i18n", "icon", "styles", "screens", "app", "kernel", "browser", "browserstore", "pages", "routebase", "buildinfo"}

func checkScreens(update bool) (string, []string) {
	var dirs []string
	for _, dir := range []string{"internal/screens", "internal/ui", "internal/app"} {
		if _, err := os.Stat(dir); err == nil {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return "0 direct calls left (legacy screens removed)", nil
	}
	files, err := load(dirs...)
	if err != nil {
		return "", []string{err.Error()}
	}
	counts := make(map[string]int)
	total := 0
	for _, f := range files {
		if f.test() {
			continue
		}
		if n := logicCalls(f); n > 0 {
			counts[f.path] = n
			total += n
		}
	}
	if update && len(only) == 0 {
		data, err := json.MarshalIndent(counts, "", "  ")
		if err == nil {
			err = os.WriteFile(screensBudget, append(data, '\n'), 0o644)
		}
		if err != nil {
			return "", []string{err.Error()}
		}
	}
	raw, err := os.ReadFile(screensBudget)
	if err != nil {
		return "", []string{err.Error()}
	}
	budget := make(map[string]int)
	if err := json.Unmarshal(raw, &budget); err != nil {
		return "", []string{screensBudget + ": " + err.Error()}
	}
	allowed := 0
	for _, n := range budget {
		allowed += n
	}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		if counts[name] > budget[name] {
			problems = append(problems, fmt.Sprintf("%s calls business logic %d times, the budget is %d: put it in the kernel", name, counts[name], budget[name]))
		}
	}
	return fmt.Sprintf("%d direct calls left, budget %d", total, allowed), problems
}

// logicCalls counts calls into CashFlux packages that are not about drawing, calls on the global
// App, and reads of the clock.
func logicCalls(f source) int {
	logic := make(map[string]bool)
	for _, spec := range f.file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local, ok := strings.CutPrefix(imported, module+"internal/")
		if !ok || slices.ContainsFunc(viewPackages, func(p string) bool { return local == p || strings.HasPrefix(local, p+"/") }) {
			continue
		}
		name := local[strings.LastIndex(local, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		logic[name] = true
	}
	count := 0
	ast.Inspect(f.file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := callName(call)
		pkg, _, qualified := strings.Cut(name, ".")
		if qualified && (logic[pkg] || pkg == "app" || name == "time.Now") {
			count++
			return true
		}
		if method, ok := call.Fun.(*ast.SelectorExpr); ok {
			if inner, ok := method.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Default" {
				count++
			}
		}
		return true
	})
	return count
}

// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	module      = "github.com/monstercameron/CashFlux/"
	kernelDir   = "internal/kernel"
	webDir      = "internal/webui"
	maxFile     = 600
	maxFunction = 80
	// exactMarker on a line, with a reason, permits floating point there.
	exactMarker = "// float:"
)

// supportDirs are the packages under internal/kernel that are not areas.
var supportDirs = []string{"kerneltest", "apphost"}

type source struct {
	path string // slash-separated, from the module root
	text []byte
	file *ast.File
	set  *token.FileSet
}

func (s source) test() bool {
	return strings.HasSuffix(s.path, "_test.go") || strings.HasPrefix(s.path, webDir+"/webuitest/")
}

func (s source) at(pos token.Pos) string {
	return fmt.Sprintf("%s:%d", s.path, s.set.Position(pos).Line)
}

// only holds the areas named with -area. Empty means all of them.
var only []string

// web is set by -web.
var web bool

// left reports whether -area leaves out a folder, given by its slash-separated path.
func left(dir string) bool {
	if len(only) == 0 {
		return false
	}
	for _, parent := range []string{kernelDir + "/", webDir + "/pages/", "formal/"} {
		rest, within := strings.CutPrefix(dir, parent)
		if !within || rest == "" {
			continue
		}
		area, _, _ := strings.Cut(rest, "/")
		return area != "kerneltest" && dir != "formal/kernel" && !slices.Contains(only, area)
	}
	return false
}

// goPackages lists the packages that are vetted and tested.
func goPackages() ([]string, error) {
	roots := []string{webDir, "internal/stopgap"}
	if !web {
		roots = append(roots, kernelDir, "internal/money", "internal/currency")
	}
	files, err := load(roots...)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for _, f := range files {
		seen["./"+path.Dir(f.path)] = true
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

// load parses every Go file under the given folders. Folders that do not exist yet are empty.
func load(roots ...string) ([]source, error) {
	var out []source
	for _, root := range roots {
		err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if entry.IsDir() {
				if left(filepath.ToSlash(name)) {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") {
				return nil
			}
			text, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			text = bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, name, text, parser.ParseComments)
			if err != nil {
				return err
			}
			out = append(out, source{path: filepath.ToSlash(name), text: text, file: file, set: set})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func checkFormat(bool) (string, []string) {
	files, err := load(kernelDir, webDir, "internal/money", "internal/currency", "internal/stopgap", "tools/kernelgate")
	if err != nil {
		return "", []string{err.Error()}
	}
	var problems []string
	for _, f := range files {
		formatted, err := format.Source(f.text)
		if err != nil || !bytes.Equal(formatted, f.text) {
			problems = append(problems, f.path+": run gofmt")
		}
		if !bytes.HasPrefix(f.text, []byte("// SPDX-License-Identifier: MIT\n")) {
			problems = append(problems, f.path+": the licence line is missing")
		}
	}
	return fmt.Sprintf("%d files", len(files)), problems
}

// webAllowed are the CashFlux packages a page may use besides the kernel's areas.
var webAllowed = []string{"internal/kernel", "internal/kernelcopy", "internal/webui", "internal/stopgap", "internal/money", "internal/currency", "internal/i18n", "internal/version", "internal/cloudoffer"}

func checkImports(bool) (string, []string) {
	files, err := load(kernelDir, webDir)
	if err != nil {
		return "", []string{err.Error()}
	}
	var problems []string
	for _, f := range files {
		for _, spec := range f.file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return "", []string{err.Error()}
			}
			if why := importProblem(f, imported); why != "" {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", f.at(spec.Pos()), imported, why))
			}
		}
	}
	return fmt.Sprintf("%d files", len(files)), problems
}

func importProblem(f source, imported string) string {
	local, isLocal := strings.CutPrefix(imported, module)
	within := func(name, dir string) bool { return name == dir || strings.HasPrefix(name, dir+"/") }
	switch {
	case imported == "syscall/js":
		return "browser calls go through GoWebFrameWerks"
	case strings.Contains(imported, "/GoWebComponents"):
		return "the old framework is not used here"
	case strings.Contains(imported, "/GoWebFrame") && within(f.path, kernelDir):
		return "the kernel does not know about rendering"
	case page(f.path) != "" && page(local+"/x.go") != "" && page(local+"/x.go") != page(f.path):
		return "pages do not import each other: share through internal/webui/design"
	case page(f.path) != "" && strings.HasSuffix(imported, "/GoWebFrameWerks/css"):
		return "pages have no styles of their own: ask for a part in internal/webui/design"
	case within(f.path, webDir) && isLocal && !f.test() && local != kernelDir+"/apphost" && !slices.ContainsFunc(webAllowed, func(dir string) bool { return within(local, dir) }):
		return "pages reach the app through internal/kernel only"
	case !within(f.path, kernelDir):
		return ""
	}
	area := areaOf(f.path)
	if area == "apphost" {
		return ""
	}
	if imported == "math/rand/v2" && f.test() {
		return ""
	}
	if slices.Contains([]string{"os", "net", "net/http", "math/rand", "math/rand/v2", "log", "database/sql", "unsafe"}, imported) {
		return "the kernel does no input or output of its own"
	}
	if isLocal && (local == "internal/store" || local == "internal/appstate") {
		return "only internal/kernel/apphost knows the storage"
	}
	if other := areaOf(local + "/x.go"); isLocal && within(local, kernelDir) && other != "" && other != area && other != "kerneltest" {
		return "areas do not import each other: share through a pure package, or react with a hook"
	}
	if isLocal && local == kernelDir+"/kerneltest" && !f.test() {
		return "for tests only"
	}
	return ""
}

// page returns the folder of the page a file belongs to, or "".
func page(file string) string {
	rest, ok := strings.CutPrefix(file, webDir+"/pages/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// areaOf returns the package folder directly under internal/kernel, or "" for the kernel itself.
func areaOf(file string) string {
	rest, ok := strings.CutPrefix(path.Dir(file), kernelDir+"/")
	if !ok {
		return ""
	}
	area, _, _ := strings.Cut(rest, "/")
	return area
}

// bannedCalls are functions the kernel and pages must not call, and what to use instead.
var bannedCalls = map[string]string{
	"time.Now":     "take the time from Kernel.Now or Tx.Now",
	"time.Since":   "take the time from Kernel.Now or Tx.Now",
	"time.Until":   "take the time from Kernel.Now or Tx.Now",
	"fmt.Print":    "log with slog",
	"fmt.Println":  "log with slog",
	"fmt.Printf":   "log with slog",
	"math.Round":   "round money with money.Rate or money.MulDiv",
	"math.Floor":   "round money with money.Rate or money.MulDiv",
	"math.Ceil":    "round money with money.Rate or money.MulDiv",
	"context.TODO": "pass the caller's context",
}

func checkSource(bool) (string, []string) {
	files, err := load(kernelDir, webDir)
	if err != nil {
		return "", []string{err.Error()}
	}
	var problems []string
	checked := 0
	for _, f := range files {
		if f.test() || areaOf(f.path) == "kerneltest" {
			continue
		}
		checked++
		problems = append(problems, sourceProblems(f)...)
	}
	return fmt.Sprintf("%d files", checked), problems
}

// rawStyle finds a colour or a size written by hand.
var rawStyle = regexp.MustCompile(`#[0-9a-fA-F]{6}\b|\brgba?\(|\b[0-9.]+(px|rem)\b`)

func sourceProblems(f source) []string {
	var problems []string
	lines := bytes.Split(f.text, []byte("\n"))
	if len(lines) > maxFile {
		problems = append(problems, fmt.Sprintf("%s: %d lines, the limit is %d", f.path, len(lines), maxFile))
	}
	marked := func(pos token.Pos) bool {
		return bytes.Contains(lines[f.set.Position(pos).Line-1], []byte(exactMarker))
	}
	kernelFile := strings.HasPrefix(f.path, kernelDir)
	ast.Inspect(f.file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncDecl:
			if size := f.set.Position(n.End()).Line - f.set.Position(n.Pos()).Line + 1; size > maxFunction {
				problems = append(problems, fmt.Sprintf("%s: %s is %d lines, the limit is %d", f.at(n.Pos()), n.Name.Name, size, maxFunction))
			}
		case *ast.BasicLit:
			if page(f.path) != "" && n.Kind == token.STRING && rawStyle.MatchString(n.Value) {
				problems = append(problems, f.at(n.Pos())+": no colours or sizes in a page: use the tokens through internal/webui/design")
			}
		case *ast.CallExpr:
			name := callName(n)
			if page(f.path) != "" && slices.Contains([]string{"h.Raw", "h.Elem", "h.Style", "h.Input", "h.Button", "h.Select", "h.Textarea"}, name) {
				problems = append(problems, fmt.Sprintf("%s: %s: controls come from GoWebFrameWidgets", f.at(n.Pos()), name))
			}
			if fix, banned := bannedCalls[name]; banned && !marked(n.Pos()) {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", f.at(n.Pos()), name, fix))
			}
			if name == "panic" {
				problems = append(problems, f.at(n.Pos())+": return an error instead of panicking")
			}
		case *ast.ValueSpec:
			if area := areaOf(f.path); area != "" {
				problems = append(problems, codeProblems(f, area, n)...)
			}
		case *ast.Ident:
			if kernelFile && (n.Name == "float64" || n.Name == "float32") && !marked(n.Pos()) {
				problems = append(problems, fmt.Sprintf("%s: %s: amounts are integers and rates are money.Rate; for a figure that is not money, end the line with %q and why", f.at(n.Pos()), n.Name, exactMarker))
			}
		}
		return true
	})
	return problems
}

// codeProblems checks that the constants Problem… and Notice… of an area are copy keys of that area,
// such as "budgets.problem.name", so that a page can translate whatever it is told.
func codeProblems(f source, area string, spec *ast.ValueSpec) []string {
	var problems []string
	for i, name := range spec.Names {
		kind := ""
		for _, prefix := range []string{"Problem", "Notice"} {
			if strings.HasPrefix(name.Name, prefix) {
				kind = strings.ToLower(prefix)
			}
		}
		if kind == "" || i >= len(spec.Values) {
			continue
		}
		literal, ok := spec.Values[i].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			continue
		}
		code, err := strconv.Unquote(literal.Value)
		if word, found := strings.CutPrefix(code, area+"."+kind+"."); err != nil || !found || !codeWord.MatchString(word) {
			problems = append(problems, fmt.Sprintf("%s: %s is %s: write \"%s.%s.<word>\"", f.at(name.Pos()), name.Name, literal.Value, area, kind))
		}
	}
	return problems
}

// codeWord is the last part of a code, written like a Go name.
var codeWord = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)

func callName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok {
			return pkg.Name + "." + fn.Sel.Name
		}
	}
	return ""
}

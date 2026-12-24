// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCheckCachedDeps(t *testing.T) {
	ctx := t.Context()

	t.Run("catches undeclared direct table read", func(t *testing.T) {
		f := kerneltest.New(t)
		_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			return kernel.Cached(r, "deps.direct", "k", []string{kernel.Tasks.Table()}, nil, func() (int, error) {
				list, err := kernel.List(r, kernel.Accounts)
				return len(list), err
			})
		})
		if !errors.Is(err, kernel.ErrInternal) {
			t.Fatalf("expected ErrInternal for undeclared Accounts read, got %v", err)
		}
		if len(calls) != 1 || !slices.Equal(calls[0].Missing, []string{kernel.Accounts.Table()}) {
			t.Fatalf("unexpected calls report: %+v", calls)
		}
	})

	t.Run("catches undeclared indirect, settings, and lazy History reads", func(t *testing.T) {
		f := kerneltest.New(t)
		indirectRead := func(r kernel.Reader) error {
			if _, err := kernel.Settings(r); err != nil {
				return err
			}
			if _, _, err := kernel.Value(r, kernel.SettingValues, "k"); err != nil {
				return err
			}
			_, err := kernel.List(r, kernel.History)
			return err
		}
		_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			return kernel.Cached(r, "deps.indirect", "k", []string{kernel.Tasks.Table()}, nil, func() (int, error) {
				return 1, indirectRead(r)
			})
		})
		if !errors.Is(err, kernel.ErrInternal) {
			t.Fatalf("expected ErrInternal, got %v", err)
		}
		want := []string{kernel.History.Table(), kernel.SettingsTable, kernel.SettingValues.Table()}
		if len(calls) != 1 || !slices.Equal(calls[0].Missing, want) {
			t.Fatalf("missing=%v, want %v (calls=%+v)", calls[0].Missing, want, calls)
		}
	})

	t.Run("warm nested Cached hit propagates inner deps to outer check", func(t *testing.T) {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "a1", Name: "f.csv"})
		inner := func(r kernel.Reader) (string, error) {
			return kernel.Cached(r, "deps.inner", "a1", []string{kernel.Artifacts.Table()}, nil, func() (string, error) {
				a, _, err := kernel.Get(r, kernel.Artifacts, "a1")
				return a.Name, err
			})
		}
		// Warm inner first.
		if _, _, err := kernel.CheckCachedDeps(ctx, f.Kernel, inner); err != nil {
			t.Fatal(err)
		}
		// Outer omits Artifacts even though inner hits cache without reading storage again.
		_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
			return kernel.Cached(r, "deps.outer", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
				return inner(r)
			})
		})
		if !errors.Is(err, kernel.ErrInternal) {
			t.Fatalf("expected outer omitting inner dep to fail, got %v (calls=%+v)", err, calls)
		}
		if len(calls) != 2 || !calls[0].Hit || !slices.Equal(calls[1].Missing, []string{kernel.Artifacts.Table()}) {
			t.Fatalf("unexpected calls: %+v", calls)
		}
	})

	t.Run("passes when all read tables are declared", func(t *testing.T) {
		f := kerneltest.New(t)
		deps := []string{kernel.Tasks.Table(), kernel.SettingsTable, kernel.Values.Table()}
		got, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			return kernel.Cached(r, "deps.ok", "k", deps, nil, func() (int, error) {
				if _, err := kernel.Settings(r); err != nil {
					return 0, err
				}
				if _, _, err := kernel.Value(r, kernel.Values, "x"); err != nil {
					return 0, err
				}
				list, err := kernel.List(r, kernel.Tasks)
				return len(list), err
			})
		})
		if err != nil || got != 0 {
			t.Fatalf("got=%d err=%v", got, err)
		}
		if len(calls) != 1 || calls[0].Hit || len(calls[0].Missing) != 0 {
			t.Fatalf("unexpected calls: %+v", calls)
		}
		wantRead := []string{kernel.Values.Table(), kernel.SettingsTable, kernel.Tasks.Table()}
		if !slices.Equal(calls[0].Read, wantRead) {
			t.Fatalf("read=%v, want %v", calls[0].Read, wantRead)
		}
	})
}

// TestEveryCachedCallerHasDepsCheck walks internal/ and fails if any package outside
// internal/kernel calls kernel.Cached without a *_test.go calling CheckCachedDeps.
func TestEveryCachedCallerHasDepsCheck(t *testing.T) {
	const kernelImport = "github.com/monstercameron/CashFlux/internal/kernel"
	root := filepath.Clean(filepath.Join(".."))
	callerPkgs := map[string][]string{}
	checkedPkgs := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		dir := filepath.Dir(path)
		if filepath.Clean(dir) == filepath.Clean(".") {
			return nil
		}
		isTest := strings.HasSuffix(path, "_test.go")
		if isTest {
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(src), "CheckCachedDeps(") {
				checkedPkgs[dir] = true
			}
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		aliases := map[string]bool{}
		for _, imp := range file.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || p != kernelImport {
				continue
			}
			name := "kernel"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			aliases[name] = true
		}
		if len(aliases) == 0 {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Cached" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] {
				callerPkgs[dir] = append(callerPkgs[dir], filepath.Base(path))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range slices.Sorted(maps.Keys(callerPkgs)) {
		if !checkedPkgs[dir] {
			t.Errorf("package %s calls kernel.Cached (%v) without a *_test.go calling kernel.CheckCachedDeps", dir, callerPkgs[dir])
		}
	}
}

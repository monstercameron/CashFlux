// SPDX-License-Identifier: MIT

package architecture_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenderWASMDoesNotLinkLegacyDeps(t *testing.T) {
	root := moduleRoot(t)
	renderDeps := goListDeps(t, root, "./cmd/cashflux-web")
	for _, forbidden := range []string{
		"github.com/monstercameron/GoWebComponents/",
		"github.com/monstercameron/GoGRPCBridge/",
		"github.com/monstercameron/CashFlux/internal/syncbridge",
	} {
		for _, dep := range renderDeps {
			if dep == forbidden || strings.HasPrefix(dep, forbidden) {
				t.Fatalf("web WASM links forbidden legacy dependency %q", dep)
			}
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller could not locate test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func goListDeps(t *testing.T, root, target string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", target)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", target, err)
	}
	return strings.Fields(string(out))
}

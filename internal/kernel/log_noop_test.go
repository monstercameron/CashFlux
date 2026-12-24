// SPDX-License-Identifier: MIT

package kernel_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/logging"
)

func TestDoLogsChangesAndFailuresButNotNoOps(t *testing.T) {
	var buf bytes.Buffer
	logger, _ := logging.New(&buf, 20, slog.LevelInfo)
	f := kerneltest.New(t, func(c *kernel.Config) { c.Log = logger })

	// No-op command logs nothing.
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name:  "test.noop",
		Needs: kernel.Automatic,
		Plan:  func(*kernel.Tx) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("no-op command logged %q, want empty", buf.String())
	}

	// Changing command logs command name and change count only.
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name:  "test.change",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "Secret Name 123.45"})
		},
	}); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "[INFO] command done command=test.change changes=1") {
		t.Fatalf("changing command logged %q", got)
	}
	if strings.Contains(got, "Secret") || strings.Contains(got, "123.45") {
		t.Fatalf("log leaked record contents: %q", got)
	}

	// Failing command still logs an error.
	buf.Reset()
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name:  "test.fail",
		Needs: kernel.EditRecords,
		Plan:  func(*kernel.Tx) error { return errors.New("boom") },
	}); err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(buf.String(), "[ERROR] command failed command=test.fail") {
		t.Fatalf("failing command logged %q", buf.String())
	}
}

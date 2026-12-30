// SPDX-License-Identifier: MIT

package kerneltest_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// nobody is a code that is no copy key. It is in two parts because every whole one in the kernel needs words.
const nobody = "budgets.problem." + "nobody"

// What nobody could read fails the test of whoever refuses.
func TestSentencesHaveToBeReadable(t *testing.T) {
	for _, tt := range []struct {
		name string
		kernel.Problem
		said, complaint string
	}{
		{"as it should be", kernel.Problem{Code: "budgets.problem.currency", Args: []any{"USD"}}, "Enter the amount in USD.", ""},
		{"an amount and a day", kernel.Problem{Code: "budgets.problem.startsLater", Args: []any{"Food", kerneltest.Now}}, "“Food” already has a budget starting Mar 18, 2026. Open it or start your budgets now.", ""},
		{"made up by a test", kernel.Problem{Code: "test.no", Args: []any{1}}, "", ""},
		{"no value", kernel.Problem{Code: "budgets.problem.currency"}, "", "a value is missing"},
		{"a value too many", kernel.Problem{Code: "budgets.problem.name", Args: []any{"Food"}}, "", "the values do not fit the text"},
		{"a value of another kind", kernel.Problem{Code: "studio.problem.used", Args: []any{"two"}}, "", "the values do not fit the text"},
		{"no words", kernel.Problem{Code: nobody}, "", "the code has no words"},
		{"no words for a value", kernel.Problem{Code: nobody, Args: []any{"Food"}}, "", "the code has no words"},
		{"an empty name", kernel.Problem{Code: "budgets.problem.rate", Args: []any{" "}}, "", "a value in it is empty"},
		{"an empty day", kernel.Problem{Code: "budgets.problem.notBegun", Args: []any{"Food", time.Time{}}}, "", "a day in it is empty"},
		{"a code for a value", kernel.Problem{Code: "budgets.problem.rate", Args: []any{"budgets.problem.name"}}, "", "a value in it is a code"},
		{"money", kernel.Problem{Code: "budgets.problem.sourceShort", Args: []any{"Fun", money.New(500, "USD")}}, "“Fun” can only give $5.00 without touching money it still needs.", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := &ended{TB: t}
			said := kerneltest.Sentences(e, &kernel.InvalidError{Problems: []kernel.Problem{tt.Problem}})
			if tt.said != "" && (len(said) != 1 || said[0] != tt.said) {
				t.Errorf("got %q, want %q", said, tt.said)
			}
			if complaint := strings.Join(e.failures, "; "); tt.complaint == "" && complaint != "" || !strings.HasSuffix(complaint, tt.complaint) {
				t.Errorf("complains %q, want %q", complaint, tt.complaint)
			}
		})
	}
	if said := kerneltest.Sentences(t, kernel.ErrConflict); said != nil {
		t.Errorf("a conflict has no problems: %q", said)
	}
}

// Every test of a command reads what it refuses and what it tells, without doing anything for it.
func TestWhatCommandsSayIsReadInEveryTest(t *testing.T) {
	for _, tt := range []struct {
		name string
		kernel.Command
		complaint string
	}{
		{"a refusal", kernel.Command{Plan: func(*kernel.Tx) error {
			return &kernel.InvalidError{Problems: []kernel.Problem{{Code: "budgets.problem.name"}, {Code: "budgets.problem.currency"}}}
		}}, "budgets.problem.currency says \"Enter the amount in %s.\": a value is missing"},
		{"a notice", kernel.Command{Plan: func(tx *kernel.Tx) error {
			tx.Notify("workflows.notice.failed", "")
			return kernel.Put(tx, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
		}}, "a value in it is empty"},
		{"why there is no undo", kernel.Command{Final: nobody, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
		}}, "the code has no words"},
		{"nothing wrong", kernel.Command{Plan: func(*kernel.Tx) error { return kernel.ErrNotFound }}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := &ended{TB: t}
			f := kerneltest.New(e)
			tt.Name, tt.Needs = "test.say", kernel.EditRecords
			_, _ = f.Do(t.Context(), tt.Command)
			if complaint := strings.Join(e.failures, "; "); tt.complaint == "" && complaint != "" || !strings.HasSuffix(complaint, tt.complaint) {
				t.Errorf("complains %q, want %q", complaint, tt.complaint)
			}
			for _, cleanup := range e.cleanups {
				cleanup()
			}
			e.failures = nil
			_, _ = f.Do(t.Context(), tt.Command)
			if len(e.failures) > 0 {
				t.Errorf("complains %q after the test has ended", e.failures)
			}
		})
	}
}

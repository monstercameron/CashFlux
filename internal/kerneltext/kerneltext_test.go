// SPDX-License-Identifier: MIT

package kerneltext

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestSayPutsTheValuesIn(t *testing.T) {
	for _, c := range []struct {
		key    string
		values []any
		want   string
	}{
		{"kernel.busy", nil, "Your records are being updated. Please try again in a moment."},
		{"notifications.overdueDays", []any{3}, "Overdue by 3 days."},
		{"budgets.problem.rate", []any{"CHF"}, "Add an exchange rate for CHF first."},
		{"nobody.says.this", nil, "nobody.says.this"},
	} {
		if got := Say(c.key, c.values...); got != c.want {
			t.Errorf("%s: %q instead of %q", c.key, got, c.want)
		}
	}
}

func TestNoTextIsEmpty(t *testing.T) {
	for key, text := range All() {
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s says nothing", key)
		}
	}
}

// Earlier versions kept alerts and to-dos with these keys. They have to stay readable although nothing writes them
// any more.
func TestWhatEarlierVersionsKeptHasWords(t *testing.T) {
	for _, key := range []string{
		"notify.billTitle", "notify.budgetNearBody", "notify.budgetOverBody", "notify.digestBody", "notify.digestBodyMonthly",
		"notify.largeBody", "notify.largeTitle", "notify.lowBalBody", "notify.lowBalTitle", "notify.paycheckBody",
		"notify.paycheckTitle", "notify.staleTitle", "notify.taskBody", "notify.taskBodyOverdue", "notify.taskBodyToday",
		"notify.unusualBody", "why.billDaysUntil", "why.lowFloor", "why.lowNow", "why.taskDays", "why.unusualNow",
		"why.unusualTypical", "tasks.budgetOverLimit", "tasks.budgetSavingShortfall", "pricecreep.taskTitle",
	} {
		if Say(key) == key {
			t.Errorf("%s has no words", key)
		}
	}
}

// The 11,000 texts of the old app were 2.3 MB of the program that every browser loads. One import anywhere
// brings all of them back.
func TestTheAppHasNoTextsOfTheOldOne(t *testing.T) {
	list := exec.Command("go", "list", "-deps", "../../cmd/cashflux-web")
	list.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	packages := strings.Fields(string(out))
	const module = "github.com/monstercameron/CashFlux/internal/"
	if !slices.Contains(packages, module+"kerneltext") {
		t.Fatal("the app has no texts of the kernel, so this looked at the wrong program")
	}
	if slices.Contains(packages, module+"i18n") {
		t.Error("cmd/cashflux-web links internal/i18n again. What the kernel says belongs in internal/kerneltext")
	}
}

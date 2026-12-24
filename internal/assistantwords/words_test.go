// SPDX-License-Identifier: MIT

package assistantwords

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

var english = i18n.Source

// kinds returns the values of the constants of a type of the assistant area.
func kinds(t *testing.T, file, of string) []string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), "../kernel/assistant/"+file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(parsed, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok && len(spec.Values) == 1 {
			name, named := spec.Type.(*ast.Ident)
			if literal, ok := spec.Values[0].(*ast.BasicLit); ok && (named && name.Name == of || of == "" && strings.HasPrefix(spec.Names[0].Name, "Problem")) {
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, value)
			}
		}
		return true
	})
	if len(out) < 5 {
		t.Fatalf("%s has only %q", file, out)
	}
	return out
}

// Everything the kernel can say has words, with and without the parts that may be missing.
func TestEveryFactHasWords(t *testing.T) {
	for _, kind := range kinds(t, "facts.go", "FactKind") {
		for _, f := range []assistant.Fact{
			{Count: 1}, {Count: 3},
			{Name: "Aldi", Other: "Food", Was: "Fun", Count: 1, Day: day(3, 1), Until: day(3, 31), Amount: money.New(150, "USD"), Than: money.New(250, "USD"), Currencies: []string{"CHF"}},
			{Name: "Aldi", Other: "Food", Was: "Fun", Count: 4, Day: day(3, 1), Until: day(3, 31), Amount: money.New(150, "USD"), Than: money.New(250, "USD"), Currencies: []string{"CHF"}},
		} {
			f.Kind = assistant.FactKind(kind)
			text := Say(f, day(3, 18), english)
			if text == "" || text == Key(f) || strings.ContainsAny(text, "{}") || strings.HasPrefix(text, "assistant.") {
				t.Errorf("%s: %q", Key(f), text)
			}
		}
	}
	for _, code := range append(kinds(t, "api.go", ""), assistant.FinalRemoved) {
		if text := english(code, "a", "b"); text == code {
			t.Errorf("%s has no words", code)
		}
	}
	for _, kind := range kinds(t, "api.go", "ItemKind") {
		for _, n := range []int{0, 1, 2} {
			if text := Item(assistant.Item{Kind: assistant.ItemKind(kind), Count: n}, english); strings.HasPrefix(text, "assistant.") || strings.Contains(text, "%") {
				t.Errorf("%s: %q", kind, text)
			}
		}
	}
}

func TestSay(t *testing.T) {
	for want, f := range map[string]assistant.Fact{
		"You spent $638.00 on {amount} from Nov 1, 2025 to Mar 18.":   {Kind: assistant.SaySpent, Name: "{amount}", Amount: money.New(63800, "USD"), Day: day(-1, 1), Until: day(3, 18)},
		"Aldi was charged 2 times, $15.49 each time.":                 {Kind: assistant.FoundDuplicate, Name: "Aldi", Amount: money.New(1549, "USD"), Count: 2},
		"Your financial health score is 72 of 100, which needs work.": {Kind: assistant.SayHealth, Count: 72, Other: "weak"},
		"There are no figures for January 2040.":                      {Kind: assistant.SayNoFigures, Day: time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)},
		"You haven't set up any goals.":                               {Kind: assistant.SayNoGoals},
		"Trip has $2.00. It has no target yet.":                       {Kind: assistant.SayGoalOpen, Name: "Trip", Amount: money.New(200, "USD")},
		"You own $5.00 and owe $2.00.":                                {Kind: assistant.SayMadeOf, Amount: money.New(500, "USD"), Than: money.New(200, "USD")},
		"3 bills went up.":                                            {Kind: assistant.FoundDearer, Count: 3},
		"Can we afford $900.00 in January 2027?":                      {Kind: assistant.StartAfford, Amount: money.New(90000, "USD"), Day: day(13, 1)},
		"Can we afford $900.00?":                                      {Kind: assistant.StartAfford, Amount: money.New(90000, "USD")},
	} {
		if got := Say(f, day(3, 18), english); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	if got := All([]assistant.Fact{{Kind: assistant.SayTasks, Count: 1}, {Kind: assistant.CannotSay}}, day(3, 18), english); got != "1 to-do is open. I cannot work that out on this device. With an AI service I could." {
		t.Error(got)
	}
}

func TestCost(t *testing.T) {
	for want, c := range map[string]assistant.Cost{"The price of this model is not known": {}, "Less than a cent": {Known: true, UnderCent: true, Amount: money.New(1, "USD")}, "$0.02": {Known: true, Amount: money.New(2, "USD")}} {
		if got := Cost(c, english); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

func TestPromisesHaveWords(t *testing.T) {
	for _, p := range assistant.Promises() {
		title, text := english(p.Title.Code, p.Title.Args...), english(p.Text.Code, p.Text.Args...)
		if strings.HasPrefix(title, "assistant.") || strings.HasPrefix(text, "assistant.") || strings.Contains(title+text, "%") {
			t.Errorf("%q: %q", title, text)
		}
	}
}

// SPDX-License-Identifier: MIT

package routines_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
)

// question is a query of an area, with what it is asked.
type question struct {
	name string
	area int
	args []reflect.Value
}

// notAsked need a service or a text that somebody typed, or show the history itself. Of Settings, much changes
// something without a receipt, so only what askedOfSettings names is asked.
var (
	notAsked = regexp.MustCompile(`^(Settings\..*|Admin\..*|Help\..*|Activity\..*|Assistant\..*|Documents\.AskSmart|Transactions\.AskSmart|Artifacts\.(DropStray|Stray|StrayContents|Contents)|` +
		`Household\.(ClearPIN|SetPIN|Use|Using)|Categories\.ProposeIcons|Investments\.ReadIndex|Planning\.Purchase|Reports\.Section)$`)
	askedOfSettings = regexp.MustCompile(`^Settings\.(Alerts|Appearance|Calendar|Checks|Currencies|Fields|Page|Safety)$`)
)

// everyQuestion is every query of every area that needs no more than a day, an id, or a view, for nobody and
// for Alice.
func everyQuestion() []question {
	ids := map[string][]string{
		"Accounts": {"a-chk", "a-empty"}, "Budgets": {"b-food"}, "Categories": {"cat-food", "cat-fun"}, "Debt": {"a-loan"}, "Events": {"ev-1"},
		"Goals": {"g-trip"}, "Household": {"m1", "dora"}, "Investments": {"h-1"}, "Loans": {"a-loan"}, "Pages": {"pg-1"}, "Planning": {"pl-1"},
		"Recurring": {"rec-manual"}, "Rules": {"rl-1"}, "Tasks": {"tk-1"}, "Transactions": {"t-coffee"}, "Workflows": {"wf-sched"}, "Documents": {"im-names"},
	}
	commands, host := discoverHostCommands(), reflect.TypeOf(apphost.Host{})
	var out []question
	for i := range host.NumField() {
		area := host.Field(i)
		if area.Type.Kind() != reflect.Interface || strings.HasPrefix(area.Name, "Old") {
			continue
		}
		for m := range area.Type.NumMethod() {
			method := area.Type.Method(m)
			name := area.Name + "." + method.Name
			if slices.Contains(commands, name) || notAsked.MatchString(name) && !askedOfSettings.MatchString(name) || method.Type.NumIn() == 0 || method.Type.In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			asked := [][]reflect.Value{nil}
			for a := 1; a < method.Type.NumIn(); a++ {
				var next [][]reflect.Value
				for _, before := range asked {
					for _, value := range worth(method.Type.In(a), ids[area.Name]) {
						next = append(next, append(slices.Clone(before), value))
					}
				}
				asked = next
			}
			for _, args := range asked {
				out = append(out, question{name: name, area: i, args: args})
			}
		}
	}
	return out
}

// worth are the values that a parameter of a query is asked with.
func worth(kind reflect.Type, ids []string) []reflect.Value {
	out := []reflect.Value{reflect.Zero(kind)}
	switch {
	case kind == reflect.TypeFor[time.Time]():
		return []reflect.Value{reflect.ValueOf(cmdTestToday)}
	case kind.Kind() == reflect.String:
		for _, id := range ids {
			out = append(out, reflect.ValueOf(id).Convert(kind))
		}
	case kind.Kind() == reflect.Int:
		return []reflect.Value{reflect.ValueOf(12).Convert(kind)}
	case kind.Kind() == reflect.Struct:
		if member, ok := kind.FieldByName("MemberID"); ok && member.Type.Kind() == reflect.String {
			alice := reflect.New(kind).Elem()
			alice.FieldByIndex(member.Index).SetString("m1")
			out = append(out, alice)
		}
	}
	return out
}

func (q question) String() string {
	out := q.name
	for _, arg := range q.args {
		if !arg.IsZero() {
			out += fmt.Sprintf(" %.20v", arg.Interface())
		}
	}
	return out
}

// minted is what is new in every answer: versions, stamps and ids for forms.
var minted = regexp.MustCompile(`"(Version|Stamp|Agreed|Token)":("[^"]*"|\d+|\{[^{}]*\})|[0-9a-f]{32}`)

// answers asks every question, which changes nothing.
func answers(t *testing.T, env *cmdEnv, all []question) map[string]string {
	t.Helper()
	before := storedValues(t, env)
	defer func() {
		if !maps.Equal(before, storedValues(t, env)) {
			t.Error("one of the questions changed the household, so what was asked after it shows nothing")
		}
	}()
	out := make(map[string]string, len(all))
	for _, q := range all {
		method := reflect.ValueOf(env.host).Elem().Field(q.area).MethodByName(q.name[strings.Index(q.name, ".")+1:])
		call := method.Call
		if method.Type().IsVariadic() {
			call = method.CallSlice
		}
		for _, value := range call(append([]reflect.Value{reflect.ValueOf(t.Context())}, q.args...)) {
			if err, ok := value.Interface().(error); ok {
				out[q.String()] += "error " + err.Error()
				continue
			}
			raw, err := json.Marshal(value.Interface())
			if err != nil {
				raw = fmt.Appendf(nil, "%+v", value.Interface())
			}
			out[q.String()] += minted.ReplaceAllString(string(raw), "-")
		}
	}
	return out
}

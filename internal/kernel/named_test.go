// SPDX-License-Identifier: MIT

package kernel

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

// nameless are the values that need nothing when a record goes, with the reason. Values that start like
// one of namedValues are here as well, for the rest of them.
var nameless = map[string]string{
	"cashflux:prefs": "", "cashflux:allocate:": "the rules name a mix and keep its weights; the rest are marks of what is done",
	"cashflux:budgets:": "marks of the months that are dealt with", "cashflux:budgets:sweepprompt": "the last month that was dealt with",
	"cashflux:notify:routes": "pages by the kind of alert", "cashflux:notify:delivered": "marks of what was said already",
	"cashflux:notify:lastSeen": "a time", "cashflux:wins-seen": "marks of what was said already",

	"cashflux:keep": "an amount", "cashflux:tax-plan": "amounts", "cashflux:planning:config": "amounts and days", "cashflux:retirement-plan": "amounts and years",
	"cashflux:inflation-pct": "a percentage", "cashflux:benchmark-series": "percentages", "cashflux:debt:config": "an order and an amount",
	"cashflux:rebalance-targets": "kinds of investments", "cashflux:bills:smartconfig": "amounts and a rhythm",
	"cashflux:report-snapshots": "copies with names and amounts of their time", "cashflux:report-range": "a stretch of time",
	"cashflux:networth:config": "a number of months", "cashflux:networth-view": "a word", "cashflux:health:trend": "scores by month",

	"cashflux:occurrences:paid":      "asked for a bill that is there; what was paid stays paid",
	"cashflux:bills:card-declined":   "asked for a bill that is there",
	"cashflux:billmatch:refused":     "asked for a bill and a payment that are there",
	"recurring-occurrence:":          "asked for a bill that is there",
	"cashflux:category-merges":       "says what became of categories that are gone",
	"cashflux:learn-tally":           "categories adds up the counts, see learned in places.go",
	"cashflux:money-back:":           "categories moves it, see takenOff in places.go",
	"cashflux:flag-verdicts":         "asked for a payment or a category that is there",
	"cashflux:review-resolutions":    "asked for payments that are there",
	"cashflux:freshness-dismissals":  "asked for an account that is there",
	"cashflux:rulesuggest:dismissed": "names of payees", "cashflux:tasksuggest:dismissed": "asked for something that is there",
	"cashflux:subs:confirmed": "names of payees", "cashflux:rhythm-detect-pins": "names of payees",
	"cashflux:smart-categories": "asked for a payment that is there", "cashflux:smart-settings": "kinds of hints, and marks of what was said",
	"cashflux:apart:": "asked for payments that are there", "cashflux:apart-names:": "names of payees",
	"cashflux:proposal:": "a proposal is checked against what is there when it is agreed to",

	"cashflux:import:": "what an import was; its account is a fact of the past", "cashflux:import-trail:": "what an import did",
	"cashflux:gone:": "what became of payments that are gone", "cashflux:import-format:": "columns of a file",
	"cashflux:import-file:": "a file", "cashflux:import-wip": "a mark", "cashflux:household:left:": "says who left and who has their things",
	"cashflux:files:places": "files by their contents", "workflow-errand:": "marks of work", "workflow-handled:": "marks of days", "workflow-bills": "a day",
	"transactions:old-filed": "a mark", "cashflux:ai-open:": "an amount", "plan.framework": "a word", "plan.q.": "answers",
	"cashflux:chat-system-prompt": "a text of a person", "cashflux:agent-memory": "texts of a person",

	"cashflux:backupCadence": "a rhythm", "cashflux:lastBackupAt": "a time", "cashflux:sampleActive": "a mark", "cashflux:look": "colours",
	"cashflux:theme": "colours", "cashflux:hidden-modules": "pages", "cashflux:active-lang": "a language", "cashflux:languages": "languages",
	"cashflux:accounts-grouping": "a word", "cashflux:layout": "tiles", "cashflux:board": "tiles", "cashflux:dash-preset": "a word",
	"cashflux:hidden-widgets": "tiles", "cashflux:widget-config": "tiles", "cashflux:wb-cards": "tiles", "cashflux:studio:before": "tiles",
	"cashflux:visit:": "times", "cashflux:onboard-dismissed": "a mark", "cashflux:setup:": "marks",
}

// Whoever stores something new says here whether it names records. When it does, it belongs in namedValues,
// and then it lets go of them by itself.
func TestEveryNamedValueSaysWhatItNames(t *testing.T) {
	covers := func(recorded, name string) bool {
		return strings.HasPrefix(name, recorded) || strings.HasSuffix(recorded, ":") && strings.HasPrefix(recorded, name)
	}
	used := map[string]bool{}
	for recorded := range recordedValues {
		reason, none := nameless[recorded]
		used[recorded] = none
		exact := slices.ContainsFunc(namedValues, func(n names) bool { return n.name == recorded })
		if exact && reason != "" || !exact && reason == "" {
			t.Errorf("%s: put it in namedValues of named.go when it holds ids of records, or say here why it needs nothing when one goes", recorded)
		}
	}
	for name := range nameless {
		if !used[name] {
			t.Errorf("%s is on the list of this test and is no value", name)
		}
	}
	for _, n := range namedValues {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(recordedValues)), func(recorded string) bool { return covers(recorded, n.name) }) {
			t.Errorf("%s is in named.go and recorded.go does not know it", n.name)
		}
		for _, table := range tablesOf(n) {
			if rewriters[table] == nil {
				t.Errorf("%s names %q, which is no table", n.name, table)
			}
		}
	}
}

func tablesOf(n names) []string {
	out := []string{n.parts, n.rest, n.text}
	for _, field := range n.in {
		out = append(out, field.table)
	}
	return slices.DeleteFunc(out, func(table string) bool { return table == "" })
}

func TestPassed(t *testing.T) {
	const views = "cashflux:saved-txn-views"
	view := func(inner string) string {
		return `{"bank":"{\"threshold\":100,\"view\":` + strings.ReplaceAll(inner, `"`, `\"`) + `}"}`
	}
	noLimit := func(inner string) string { return strings.Replace(view(inner), `\"threshold\":100,`, "", 1) }
	for name, c := range map[string]struct {
		space        Keyspace
		value, raw   string
		table        string
		heir, passed string
		gone, still  string // without an heir; what is not to change
	}{
		"one of two accounts":           {space: SettingValues, value: views, table: Accounts.table, raw: view(`{"accounts":["x","b"]}`), heir: "h", passed: view(`{"accounts":["h","b"]}`), gone: view(`{"accounts":["b"]}`)},
		"the only account":              {space: SettingValues, value: views, table: Accounts.table, raw: view(`{"accounts":["x"]}`), heir: "b", passed: view(`{"accounts":["b"]}`), gone: view(`{"accounts":["none"]}`)},
		"the only bank":                 {space: SettingValues, value: views, table: Institutions.table, raw: view(`{"bank":"x"}`), heir: "b", passed: view(`{"bank":"b"}`), gone: view(`{"bank":"none"}`)},
		"the only person":               {space: SettingValues, value: views, table: Members.table, raw: view(`{"members":["x"]}`), heir: "b", passed: view(`{"members":["b"]}`), gone: noLimit(`{"members":[]}`)},
		"the only category":             {space: SettingValues, value: views, table: Categories.table, raw: view(`{"categories":["x"]}`), heir: "b", passed: view(`{"categories":["b"]}`), gone: noLimit(`{"categories":[]}`)},
		"another kind with the same id": {space: SettingValues, value: views, table: Goals.table, raw: view(`{"accounts":["x"]}`), heir: "b", passed: view(`{"accounts":["x"]}`), gone: view(`{"accounts":["x"]}`)},
		"an earlier filter":             {space: Values, value: "cashflux:tx-filter", table: Accounts.table, raw: `{"accounts":"a,x,x","text":"x"}`, heir: "a", passed: `{"accounts":"a","text":"x"}`, gone: `{"accounts":"a","text":"x"}`},
		"an alert":                      {space: SettingValues, value: "cashflux:notify:ruleconfig", table: Members.table, raw: `{"members":{"low":"x","big":"b"}}`, heir: "h", passed: `{"members":{"big":"b","low":"h"}}`, gone: `{"members":{"big":"b"}}`},
		"a rule for one account":        {space: Values, value: "cashflux:goals:roundupconfig", table: Accounts.table, raw: `{"accountIds":["x"],"enabled":true}`, heir: "b", passed: `{"accountIds":["b"],"enabled":true}`, gone: `{"accountIds":[],"enabled":false}`},
		"a rule for all accounts":       {space: Values, value: "cashflux:goals:roundupconfig", table: Accounts.table, raw: `{"accountIds":null,"enabled":true,"since":"x"}`, heir: "b", passed: `{"accountIds":null,"enabled":true,"since":"x"}`, gone: `{"accountIds":null,"enabled":true,"since":"x"}`},
		"a favourite":                   {space: Values, value: "cashflux:txntemplates", table: Accounts.table, raw: `{"items":[{"accountId":"x","id":"1"},{"accountId":"b","id":"2"}]}`, heir: "b", passed: `{"items":[{"accountId":"b","id":"1"},{"accountId":"b","id":"2"}]}`, gone: `{"items":[{"accountId":"b","id":"2"}]}`},
		"a part of a person":            {space: Values, value: "cashflux:reports", table: Members.table, raw: `{"b":{"views":[{"memberIds":["x"]}]},"x":{}}`, heir: "h", passed: `{"b":{"views":[{"memberIds":["h"]}]}}`, gone: `{"b":{"views":[{"memberIds":[]}]}}`},
		"a file's account":              {space: Values, value: "cashflux:import-account:visa", table: Accounts.table, raw: "x", heir: "b", passed: "b", gone: ""},
		"a list that is not of ids":     {space: Values, value: "cashflux:invest:pools", table: Accounts.table, raw: `[{"accountIds":["x",7]}]`, heir: "b", passed: `[{"accountIds":["x",7]}]`, gone: `[{"accountIds":["x",7]}]`},
		"a value that names nothing":    {space: Values, value: "cashflux:keep", table: Accounts.table, raw: `{"account":"x"}`, heir: "b", passed: `{"account":"x"}`, gone: `{"account":"x"}`},
	} {
		t.Run(name, func(t *testing.T) {
			for to, want := range map[string]string{c.heir: c.passed, "": c.gone} {
				if got, err := Passed(c.space, c.value, c.raw, c.table, "x", to); err != nil || got != want {
					t.Errorf("to %q: %v\ngot  %s\nwant %s", to, err, got, want)
				}
			}
			if got, err := Passed(c.space, c.value, c.raw, c.table, "nobody-has-this", ""); err != nil || got != c.raw {
				t.Errorf("something else that goes changes it to %s, %v", got, err)
			}
		})
	}
	if got, err := Passed(SettingValues, views, "{broken", Accounts.table, "x", ""); !errors.Is(err, errDamaged) || got != "{broken" {
		t.Errorf("a damaged value: %s, %v", got, err)
	}
}

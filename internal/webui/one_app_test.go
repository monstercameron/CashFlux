// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// sentence is one text of the app and the page it stands on.
type sentence struct{ page, key, text string }

// allTexts are the English texts of the new app: those of the pages, of the parts they share, and of the kernel.
func allTexts() iter.Seq[sentence] {
	return func(yield func(sentence) bool) {
		copies := map[string][]i18n.Catalog{"design": design.Texts(), "shell": {shell.Copy, gate.Copy, saving.Copy}}
		for _, page := range pages(&apphost.Host{}, accounts.Device{}, settings.Device{}, false, false) {
			copies[page.id] = append(copies[page.id], page.copy)
		}
		for id, catalogs := range copies {
			for _, texts := range catalogs {
				for key, text := range texts.Messages {
					if !yield(sentence{id, key, text}) {
						return
					}
				}
				for key, forms := range texts.Plurals {
					if !yield(sentence{id, key, forms.One}) || !yield(sentence{id, key, forms.Other}) {
						return
					}
				}
			}
		}
		for key, text := range kerneltext.All() {
			if !yield(sentence{"kernel", key, text}) {
				return
			}
		}
	}
}

// oneWay are things that every page says in the same words. docs/port/CONSISTENCY.md has the reasons. A page whose
// round has not come yet can be among those that differ.
var oneWay = []struct {
	never  *regexp.Regexp
	say    string
	differ []string
}{
	{regexp.MustCompile(`^\{count\} more$`), "Show {count} more", nil},
	{regexp.MustCompile(`^How (it adds up|it is worked out|this is estimated)$`), "How this adds up, for a sum, and How this is worked out, for a rule", nil},
	{regexp.MustCompile(`is (\{amount\}|%s) overdrawn`), "is overdrawn by {amount}", nil},
	{regexp.MustCompile(`(?i)\boverdue\b`), "late, or Was due {day}", nil},
	{regexp.MustCompile(`(?i)balances? (is|are) (out of date|up to date)|(last|never|already) checked|needs an update`), "a balance is confirmed, or needs confirming", nil},
	{regexp.MustCompile(`^Remove (budget|goal|event|group|bank|rule|field|rate|cost|purchase|\{mix\})$|^(Transaction|Account|Bill|Budget|Goal|To-do|Event|Category|Rule|Workflow|File|Page|Tile|Figure|Merchant name|Field|Cost|Payment|Purchase|Rate|Name|Group|Bank|\{goal\}|\{mix\})s? removed(\.|,|$)|^(Categor|Compan)ies removed$`), "delete, for what is gone afterwards", []string{"accounts"}},
	{regexp.MustCompile(`^Save (budget|goal|event|holding|purchase|rule|to-do|tile|figure|workflow|field|group|account|bank)$|^(Budget|Goal|Event|Holding|Purchase|Rule|To-do|Tile|Figure|Workflow|Field|Group|Account|Bank) saved$`), "Save changes and Changes saved, or for a new one Add budget and Budget added", []string{"accounts", "studio"}},
	{regexp.MustCompile(`^Edit details$|^More options$|^More$`), "Edit, and More choices for the folded part of a form", []string{"accounts", "web.more", "web.table.more"}},
	{regexp.MustCompile(`[a-z}]’[a-z]`), "a straight apostrophe, as in Everyone's", []string{"web.settings.currency.TOP"}},
	{regexp.MustCompile(`^(Find|Search) an? [a-z]+$`), "Search accounts: Search, and the things that are searched", []string{"web.menu.search", "web.menu.find"}},
	{regexp.MustCompile(`^The household's$`), "Everyone's, for what belongs to no single person", nil},
}

func TestTheSameThingHasTheSameWords(t *testing.T) {
	for one := range allTexts() {
		for _, way := range oneWay {
			if way.never.MatchString(one.text) && !slices.Contains(way.differ, one.page) && !slices.Contains(way.differ, one.key) {
				t.Errorf("%s says %q (%s). The app says %q", one.page, one.text, one.key, way.say)
			}
		}
	}
}

// joinedCurrencies is a list of currencies that a page puts together by itself.
var joinedCurrencies = regexp.MustCompile(`"currencies", (?:strings\.Join|join|listed|missing|currencies)[A-Za-z]*\(`)

// "Without MXN, THB" stood on most pages and "without MXN and THB" on others. design.Listed writes the second.
func TestSeveralCurrenciesAreListedInOneWay(t *testing.T) {
	for file, source := range drawnBy(t, "pages/accounts/") { // Accounts does so by itself until its round
		if found := joinedCurrencies.Find(source); found != nil {
			t.Errorf("%s has %q: design.Listed writes several currencies", file, found)
		}
	}
}

// aName is a value of a sentence that a person named, by what the value is called or where it comes from.
var aName = regexp.MustCompile(`i18n\.Str\(("(name|title|payee|account|goal|budget|bill|member|merchant|event|debt|loan|card|category|person|who|household|rule|place|names|other|file|tile|tag|group|into|owner|parent|bank)"|"[a-z]+", ?[\w.]+\.(Name|Title|Payee|Member|OwnerName|GoalName)\))`)

// kept are the texts that are saved as a name again. Marks that nobody sees do not belong in a saved name.
var kept = regexp.MustCompile(`"web\.studio\.(copyOf|figure\.yours)"`)

// A name in Hebrew or Arabic turned the amount beside it around.
func TestNamesDoNotTurnTheirSentenceAround(t *testing.T) {
	for file, source := range drawnBy(t) {
		for line := range strings.Lines(string(source)) {
			if found := aName.FindString(line); found != "" && !kept.MatchString(line) {
				t.Errorf("%s has %q: design.Named keeps a name from turning the words beside it", file, found)
			}
		}
	}
}

// drawnBy is the source of everything that draws, by file, without the folders to skip.
func drawnBy(t *testing.T, skip ...string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, pattern := range []string{"design/*.go", "shell/*.go", "saving/*.go", "gate/*.go", "wrong/*.go", "pages/*/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no source at %s: %v", pattern, err)
		}
		for _, file := range files {
			file = filepath.ToSlash(file)
			if strings.HasSuffix(file, "_test.go") || slices.ContainsFunc(skip, func(part string) bool { return strings.Contains(file, part) }) {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			out[file] = source
		}
	}
	return out
}

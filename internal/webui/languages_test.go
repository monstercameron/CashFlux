// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/update"
	"github.com/monstercameron/CashFlux/internal/webui/wrong"
)

// empty is an app without records.
func empty(t *testing.T) *apphost.Host {
	t.Helper()
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{Settings: device.New(state, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// written are all English texts of the pages.
func written(t *testing.T) i18n.Catalog {
	t.Helper()
	host := empty(t)
	all := append(design.Texts(), shell.Copy, saving.Copy, gate.Copy, update.Copy, wrong.Copy)
	for _, p := range pages(host, accounts.Device{}, settings.Device{}, false, false) {
		all = append(all, p.copy)
	}
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, catalog := range all {
		maps.Copy(out.Messages, catalog.Messages)
		maps.Copy(out.Plurals, catalog.Plurals)
		if len(catalog.Selects)+len(catalog.Ordinals) > 0 {
			t.Error("texts in several forms besides plurals: the files of the languages have no place for them")
		}
	}
	return out
}

var (
	argument = regexp.MustCompile(`\{\w+\}`)
	verb     = regexp.MustCompile(`%(\.\d)?(\[\d\])?[a-z]`)
)

// slots are the places of a text that values go to. Their order is free, and one can come twice.
func slots(text string) string {
	found := argument.FindAllString(text, -1)
	slices.Sort(found)
	return strings.Join(slices.Compact(found), " ")
}

func TestLanguagesSayEverything(t *testing.T) {
	english := written(t)
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for key, text := range english.Messages {
			switch said, ok := texts.Messages[key]; {
			case !ok && text != "":
				t.Errorf("%s has no words for %s: %q", tag, key, text)
			case slots(said) != slots(text):
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, said, text)
			}
		}
		for key := range texts.Messages {
			if _, ok := english.Messages[key]; !ok {
				t.Errorf("%s has %s, which no page says", tag, key)
			}
		}
		for key, forms := range english.Plurals {
			said := texts.Plurals[key]
			if said["other"] == "" || said["one"] == "" {
				t.Errorf("%s has not all forms of %s: %v", tag, key, said)
			}
			// Neither language has a form of its own for 0, so what stands there is never said: 0 reads as 2 does.
			// Words for none are a message of their own, "….zero", and the page chooses it.
			if forms.Zero != "" || said["zero"] != "" {
				t.Errorf("%s: the words of %s for 0 are never said: %q, %q", tag, key, forms.Zero, said["zero"])
			}
			if slots(said["other"]) != slots(forms.Other) {
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, said["other"], forms.Other)
			}
			if slots(uncounted(said["one"])) != slots(uncounted(forms.One)) {
				t.Errorf("%s puts other values into %s for 1: %q instead of %q", tag, key, said["one"], forms.One)
			}
		}
		for key := range texts.Plurals {
			if _, ok := english.Plurals[key]; !ok {
				t.Errorf("%s has %s, which no page says", tag, key)
			}
		}
	}
}

// uncounted is a text without its {count}. A text for 1 can say "one" or "the" instead, in either language.
func uncounted(text string) string { return strings.ReplaceAll(text, "{count}", "") }

// TestSeveralCurrenciesAreNoSingular: a text with one form is said of one currency and of several, so it
// may not go on with "which has": "without CHF, JPY, which has no exchange rate" was on Home, in Loans, in
// Planning and under every sum.
func TestSeveralCurrenciesAreNoSingular(t *testing.T) {
	singular := regexp.MustCompile(`\{currencies\},? (which |que )?(has|no tiene) `)
	for key, text := range written(t).Messages {
		if singular.MatchString(text) {
			t.Errorf("%s speaks of one currency: %q", key, text)
		}
	}
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for key, text := range texts.Messages {
			if singular.MatchString(text) {
				t.Errorf("%s: %s speaks of one currency: %q", tag, key, text)
			}
		}
	}
}

// said are the codes of the kernel that have words, from its source. They are the keys of internal/kerneltext.
func said(t *testing.T) []string {
	t.Helper()
	code, lead := regexp.MustCompile(`"([a-z]+(?:\.[a-zA-Z0-9_]+)+)"`), regexp.MustCompile(`leadText\("([^"]+)"`)
	var out []string
	for _, pattern := range []string{"../kernel/*.go", "../kernel/*/*.go", "../kernelread/billmatches/*.go", "../kernelread/goalbook/*.go", "../kernelread/rounding/*.go", "../kernelcopy/*.go", "../notifyfeed/*.go", "../routines/*.go", "../device/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no source at %s: %v", pattern, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range code.FindAllSubmatch(source, -1) {
				if key := string(match[1]); kerneltext.Say(key) != key {
					out = append(out, key)
				}
			}
			for _, match := range lead.FindAllSubmatch(source, -1) {
				base := string(match[1])
				for _, suffix := range []string{"", "None", "One"} {
					if key := base + suffix; kerneltext.Say(key) != key {
						out = append(out, key)
					}
				}
			}
		}
	}
	// Those of the kernel, the checks of the books in Activity, routines, studio figures/labels, workflows figures, pricecreep, wfpreset
	// and ready-made to-do lists are put together from parts in some places.
	prefixes := []string{"kernel.", "activity.rule.", "routines.", "studio.figure.", "studio.below.", "studio.column.", "studio.notice.", "workflows.figure.", "pricecreep.", "wfpreset.", "todo.tmpl"}
	for key := range kerneltext.All() {
		for _, p := range prefixes {
			if strings.HasPrefix(key, p) {
				out = append(out, key)
				break
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// The values in what the kernel says are those of fmt, so their order counts.
func TestLanguagesSayWhatTheKernelSays(t *testing.T) {
	codes := said(t)
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range codes {
			text, own := kerneltext.Say(key), texts.Kernel[key]
			if own == "" {
				t.Errorf("%s has no words for %s: %q", tag, key, text)
				continue
			}
			if want, got := verb.FindAllString(text, -1), verb.FindAllString(own, -1); !slices.Equal(got, want) {
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, own, text)
			}
		}
		for key := range texts.Kernel {
			if !slices.Contains(codes, key) {
				t.Errorf("%s has %s, which the kernel does not say", tag, key)
			}
		}
	}
}

// A person can choose the languages there are texts for, and no other. Texts that somebody added are kept, but no
// page can show them.
func TestLanguagesCanBeChosen(t *testing.T) {
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	const key, added = "cashflux:languages", `{"de":{"web.save":"Sichern"}}`
	if err := state.SetSettingKV(key, added); err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{Settings: device.New(state, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := host.Settings.Calendar(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var offered []string
	for _, choice := range calendar.Languages {
		if choice.Tag == language.English {
			continue
		}
		offered = append(offered, choice.Tag)
		if _, err := host.Settings.SetLanguage(t.Context(), choice.Tag); err != nil {
			t.Errorf("choosing %s: %v", choice.Tag, err)
		}
		if _, err := language.Read(choice.Tag); err != nil {
			t.Errorf("the texts of %s: %v", choice.Tag, err)
		}
	}
	if kept, _ := state.GetSettingKV(key); kept != added {
		t.Errorf("the added texts are now %q", kept)
	}
	if have := language.Tags(); !slices.Equal(offered, have) {
		t.Errorf("Settings offers %v, and there are texts for %v", offered, have)
	}
}

var doubledSpanish = regexp.MustCompile(`(?i)(?:^|[\s«"(])(a el |de el |del el |(el|al) \{(day|from|to|until|paid)\}|del \{(from|to|until|paid)\}|al \{until\})`)

// Spanish page and kernel texts must not double articles ("a el", "de el", "el {day}", etc.) or
// put "al" before {until} (which can be "hoy"). Date keys using "a {to}" or "de {day}" are also
// checked directly against their Go callers so design.Day cannot creep back in.
func TestSpanishNoDoubledArticles(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	allow := map[string]bool{
		"web.assistant.fact.say.budgetWas":      true,
		"web.assistant.fact.say.budgetWasMet":   true,
		"web.assistant.fact.say.budgetWasOver":  true,
		"web.assistant.fact.say.budgetWasShort": true,
		"web.assistant.fact.say.noHealth":       true,
	}
	check := func(key, text string) {
		if allow[key] {
			return
		}
		if m := doubledSpanish.FindString(text); m != "" {
			t.Errorf("es %s has doubled-article risk %q in %q", key, m, text)
		}
	}
	for key, text := range texts.Messages {
		check(key, text)
	}
	for key, forms := range texts.Plurals {
		for form, text := range forms {
			check(key+"["+form+"]", text)
		}
	}
	for key, text := range texts.Kernel {
		check(key, text)
	}
	// Guard the exact callers that format "{from} a {to}" or "de {day}" in Spanish.
	for _, tc := range []struct {
		file string
		want string
	}{
		{"pages/budgets/budget.go", `design.DayStarts(ctx, past.From, today)`},
		{"pages/assistant/why.go", `design.DayAlone(ctx, figure.From, v.Today)`},
		{"pages/recurring/sums.go", `design.Day(ctx, l.Day, s.Today)`},
		{"pages/credit/payments.go", `design.Day(ctx, last.Due, p.Today)`},
		{"pages/reports/words.go", `design.Day(ctx, span.From, p.Today)`},
	} {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		if !strings.Contains(string(raw), tc.want) {
			t.Errorf("%s missing %q", tc.file, tc.want)
		}
	}
	if got := texts.Messages["web.studio.width.small"]; got != "Un cuarto" {
		t.Errorf("web.studio.width.small = %q, want %q", got, "Un cuarto")
	}
	if got := texts.Messages["web.assistant.send.serviceFallback"]; strings.HasPrefix(strings.ToLower(got), "el ") {
		t.Errorf("web.assistant.send.serviceFallback = %q would produce %q after 'a'", got, "a "+got)
	}
	wantDebtCopy := texts.Plurals["web.settings.copy.debts"]["one"]
	if got := texts.Kernel["accounts.problem.debtBooked"]; !strings.Contains(got, "«"+wantDebtCopy+"»") || strings.Contains(got, "Your data before debts were corrected") {
		t.Errorf("es accounts.problem.debtBooked = %q, want localized backup name «%s»", got, wantDebtCopy)
	}
}

func TestEveryCurrencyIsTranslated(t *testing.T) {
	english := written(t)
	codes := currency.Codes()
	for _, code := range codes {
		key := "web.settings.currency." + code
		if english.Messages[key] == "" {
			t.Errorf("en missing %s", key)
		}
	}
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for _, code := range codes {
			key := "web.settings.currency." + code
			if texts.Messages[key] == "" {
				t.Errorf("%s missing %s", tag, key)
			}
		}
	}
}

// mergedSentences are the texts that say in one Spanish sentence what English says in two, with nothing left out.
var mergedSentences = []string{
	"web.assistant.reason.credit", "web.duplicates.effect.planned", "web.duplicates.effect.plannedLow", "web.reports.basis.percent",
	"web.activity.answer.record",
}

// sentences counts the ends of sentences.
func sentences(text string) int {
	return len(regexp.MustCompile(`[.!?]+(\s|$)`).FindAllString(strings.NewReplacer("EE. ", "EE ", "vs. ", "vs ").Replace(text), -1))
}

// TestSpanishLeavesOutNoSentence: when an English text got another sentence, the Spanish one stayed as it was
// and nobody saw it. Household no longer said who can still reach the data, and quick add not where the category is.
func TestSpanishLeavesOutNoSentence(t *testing.T) {
	inBoth(t, func(key, english, spanish string) {
		if sentences(spanish) < sentences(english) && !slices.Contains(mergedSentences, key) {
			t.Errorf("%s says less in Spanish: %q instead of %q", key, spanish, english)
		}
	})
}

// inBoth hands every text over in English and in Spanish.
func inBoth(t *testing.T, look func(key, english, spanish string)) {
	t.Helper()
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	all := written(t)
	for key, text := range all.Messages {
		look(key, text, texts.Messages[key])
	}
	for key, forms := range all.Plurals {
		look(key, forms.One, texts.Plurals[key]["one"])
		look(key, forms.Other, texts.Plurals[key]["other"])
	}
	for key, text := range texts.Kernel {
		look(key, kerneltext.Say(key), text)
	}
}

// TestEverydaySpendingIsNotPerDay: "gasto diario" is also what is spent in one day. The task about the amount of a
// month read "Se ha gastado más que el importe diario", which is that the amount of a day was passed.
func TestEverydaySpendingIsNotPerDay(t *testing.T) {
	perDay := regexp.MustCompile(`(?i)\bdiari[oa]s?\b`)
	inBoth(t, func(key, english, spanish string) {
		if strings.Contains(strings.ToLower(english), "everyday") && perDay.MatchString(spanish) {
			t.Errorf("%s speaks of a day in Spanish: %q instead of %q", key, spanish, english)
		}
	})
}

// TestExamplesCanBeTyped: what the quick add fields show as an example, and what a refusal tells a person to
// type, is read as that. In Spanish it was "Mar 4" and "yesterday", because nothing else was understood.
func TestExamplesCanBeTyped(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	now, how := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC), duedate.How{Order: duedate.EitherWay, Spanish: true}
	for example, want := range map[string]string{
		texts.Messages["web.transactions.line.example"]: "42 Mercado Central",
		texts.Messages["web.todo.add.example"]:          "Llamar al seguro",
	} {
		if got := how.Parse(example, now); got.Title != want || got.Due.IsZero() {
			t.Errorf("%q is read as %+v", example, got)
		}
	}
	quoted := regexp.MustCompile(`«([^»%]+)»`).FindAllStringSubmatch(texts.Kernel["transactions.problem.dayOrAmount"], -1)
	if len(quoted) != 2 {
		t.Fatalf("the refusal gives the examples %v", quoted)
	}
	for _, example := range quoted {
		if got := how.ParsePast("Café "+example[1], now); got.Title != "Café" || got.Due.IsZero() {
			t.Errorf("%q is read as %+v", example[1], got)
		}
	}
}

// TestSpanishMenuPlaceholderFitsInNarrowRail: "Buscar una página" was cut off in the left rail at 1366 px.
func TestSpanishMenuPlaceholderFitsInNarrowRail(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	if got := texts.Messages["web.menu.find"]; len([]rune(got)) > 13 {
		t.Errorf("web.menu.find = %q (%d runes) is too long for the left rail search placeholder", got, len([]rune(got)))
	}
}

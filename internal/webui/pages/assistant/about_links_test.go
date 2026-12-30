// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// collectAboutWords scans every non-test Go file under internal/webui/pages for links to
// /assistant carrying an about= query parameter and returns the distinct about words.
func collectAboutWords(t *testing.T) []string {
	t.Helper()
	directRe := regexp.MustCompile(`/assistant\?[^"]*about=([a-z]+)`)
	helperRe := regexp.MustCompile(`"/assistant",\s*"about",\s*"([a-z]+):?`)
	constRe := regexp.MustCompile(`"/assistant",\s*aboutKey,\s*assistant\.About([A-Z][a-z]+)`)

	found := map[string]bool{}
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(raw)
		for _, m := range directRe.FindAllStringSubmatch(src, -1) {
			found[m[1]] = true
		}
		for _, m := range helperRe.FindAllStringSubmatch(src, -1) {
			found[m[1]] = true
		}
		for _, m := range constRe.FindAllStringSubmatch(src, -1) {
			found[strings.ToLower(m[1])] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for word := range found {
		out = append(out, word)
	}
	slices.Sort(out)
	return out
}

func localeContext(t *testing.T, lang string) context.Context {
	t.Helper()
	bundle := i18n.NewBundle(lang)
	if lang == "en" {
		bundle.AddCatalog("en", Copy)
	} else {
		texts, err := language.Read(lang)
		if err != nil {
			t.Fatal(err)
		}
		plurals := make(map[string]i18n.PluralForms, len(texts.Plurals))
		for k, forms := range texts.Plurals {
			plurals[k] = i18n.PluralForms{One: forms["one"], Other: forms["other"]}
		}
		bundle.AddCatalog(lang, i18n.Catalog{Messages: texts.Messages, Plurals: plurals})
	}
	return i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), lang)
}

func TestEveryPageAboutLinkWorksInBothLanguages(t *testing.T) {
	words := collectAboutWords(t)
	for _, want := range []string{"allocate", "budget", "finding", "goal", "report", "rules"} {
		if !slices.Contains(words, want) {
			t.Fatalf("collectAboutWords() = %v, expected %q to be collected from pages", words, want)
		}
	}

	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "a-chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(5000_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c-food", Name: "Groceries"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b-food", Name: "Groceries", CategoryID: "c-food", Period: domain.PeriodMonthly,
		Limit: money.New(600_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID: "g-trip", Name: "Summer Trip", TargetAmount: money.New(2000_00, "USD"),
		CurrentAmount: money.New(500_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t-1", AccountID: "a-chk", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-42_00, "USD"), Desc: "Corner Market",
	})

	api := assistant.New(f.Kernel)
	insights, err := api.Insights(t.Context())
	if err != nil || len(insights.Findings) == 0 {
		t.Fatalf("Insights: %d findings, err=%v", len(insights.Findings), err)
	}
	ids := map[string]string{
		assistant.AboutBudget:  "b-food",
		assistant.AboutFinding: insights.Findings[0].ID,
		"goal":                 "g-trip",
	}

	enCtx := localeContext(t, "en")
	esCtx := localeContext(t, "es")
	prevLang := design.Language()
	defer design.SetLanguage(prevLang)

	for _, about := range words {
		id := ids[about]
		fact, err := api.Starter(t.Context(), about, id)
		if err != nil {
			t.Errorf("Starter(%q, %q) failed: %v", about, id, err)
			continue
		}
		design.SetLanguage("en")
		enText := strings.TrimSpace(said(enCtx, fact, today))
		if enText == "" || strings.Contains(enText, "web.assistant.") || strings.ContainsAny(enText, "{}") {
			t.Errorf("Starter(%q) EN text invalid: %q", about, enText)
		}
		design.SetLanguage("es")
		esText := strings.TrimSpace(said(esCtx, fact, today))
		if esText == "" || strings.Contains(esText, "web.assistant.") || strings.ContainsAny(esText, "{}") {
			t.Errorf("Starter(%q) ES text invalid: %q", about, esText)
		}
		_, err = api.Ask(t.Context(), assistant.Question{
			ID:             "q-" + about,
			AnswerID:       "a-" + about,
			ConversationID: "c-" + about,
			Text:           enText,
			About:          about,
			AboutID:        id,
		})
		if err != nil {
			t.Errorf("Ask(about=%q, id=%q) failed: %v", about, id, err)
		}
	}
}

func TestEveryFindingStarterHasNoHole(t *testing.T) {
	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "a-chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(5000_00, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t-1", AccountID: "a-chk", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-42_00, "USD"), Desc: "Corner Market",
	})

	api := assistant.New(f.Kernel)
	insights, err := api.Insights(t.Context())
	if err != nil || len(insights.Findings) == 0 {
		t.Fatalf("Insights: %d findings, err=%v", len(insights.Findings), err)
	}
	fact, err := api.Starter(t.Context(), assistant.AboutFinding, insights.Findings[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	enCtx := localeContext(t, "en")
	esCtx := localeContext(t, "es")
	prevLang := design.Language()
	defer design.SetLanguage(prevLang)

	check := func(label string, starter assistant.Fact) {
		t.Helper()
		for _, tc := range []struct {
			lang string
			ctx  context.Context
		}{{"en", enCtx}, {"es", esCtx}} {
			design.SetLanguage(tc.lang)
			text := strings.TrimSpace(said(tc.ctx, starter, today))
			if text == "" || strings.Contains(text, "web.assistant.") || strings.ContainsAny(text, "{}") ||
				strings.Contains(text, " ?") || strings.Contains(text, "  ") {
				t.Errorf("%s (%s): starter text has hole or placeholder: %q", label, tc.lang, text)
			}
		}
	}

	check("unsorted via Starter()", fact)
	for _, kind := range []assistant.FactKind{
		assistant.FoundDuplicate, assistant.FoundUnpaid, assistant.FoundDearer, assistant.FoundLarge,
		assistant.FoundNew, assistant.FoundFee, assistant.FoundMoved, assistant.FoundOldBalance,
		assistant.FoundOverdrawn, assistant.FoundShort, assistant.FoundOverLimit, assistant.FoundUnsorted,
	} {
		check(string(kind)+" named", assistant.Fact{Kind: assistant.StartFinding, Name: "Netflix", Count: 1})
		check(string(kind)+" unnamed", assistant.Fact{Kind: assistant.StartFinding, Other: string(kind), Count: 2})
	}
}

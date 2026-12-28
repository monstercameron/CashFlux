// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestMonthAnswerWithMissingRateDoesNotSayNoEarlierMonth(t *testing.T) {
	ctx := localeContext(t, "en")
	today := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	before := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)

	sentences := monthAnswer(ctx, assistant.Insights{
		Today: today,
		Month: assistant.Month{
			Spent:    kernel.Total{Amount: money.New(5584_53, "USD"), Missing: []string{"CHF"}},
			Before:   before,
			Compared: assistant.NotCompared,
		},
	})
	var parts []string
	for _, s := range sentences {
		if s.Key == "web.assistant.month.first" {
			t.Fatalf("monthAnswer used web.assistant.month.first when CHF is missing")
		}
		parts = append(parts, s.String(ctx))
	}
	got := strings.Join(parts, " ")
	if strings.Contains(got, "no earlier month") {
		t.Errorf("monthAnswer said %q, must not claim there is no earlier month", got)
	}
	if !strings.Contains(got, "CHF") || !strings.Contains(got, "exchange rate") {
		t.Errorf("monthAnswer = %q, want mention of CHF and exchange rate", got)
	}

	// Missing rate only in the earlier month must also not claim there is no earlier month.
	priorOnly := monthAnswer(ctx, assistant.Insights{
		Today: today,
		Month: assistant.Month{
			Spent:         kernel.Total{Amount: money.New(5584_53, "USD")},
			Before:        before,
			BeforeMissing: []string{"CHF"},
			Compared:      assistant.NotCompared,
		},
	})
	if len(priorOnly) != 1 || priorOnly[0].Key != "web.assistant.month.uncompared.before" {
		t.Fatalf("priorOnly = %+v, want web.assistant.month.uncompared.before", priorOnly)
	}
	if text := priorOnly[0].String(ctx); !strings.Contains(text, "CHF") || strings.Contains(text, "no earlier month") {
		t.Errorf("priorOnly text = %q", text)
	}
}

func TestSpendingWithoutACategoryIsCalledSo(t *testing.T) {
	today := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	now := assistant.Insights{Today: today, Month: assistant.Month{
		Spent: kernel.Total{Amount: money.New(900_00, "USD")}, Before: today.AddDate(0, -1, 0),
		Compared: assistant.More, Difference: money.New(400_00, "USD"), MoverCompared: assistant.More,
	}}
	for lang, want := range map[string]string{"en": "Without a category rose most.", "es": "Sin categoría es lo que más subió."} {
		ctx := localeContext(t, lang)
		if said := monthAnswer(ctx, now); len(said) != 2 || said[1].String(ctx) != want {
			t.Errorf("%s: %v, want %q", lang, said, want)
		}
	}
}

func TestUnsortedFindingFixHrefCarriesCountedDates(t *testing.T) {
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
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-dec", AccountID: "a-chk", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-50_00, "USD"), Desc: "Dec shop"},
		domain.Transaction{ID: "t-mar", AccountID: "a-chk", Date: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-75_00, "USD"), Desc: "Mar shop"},
	)

	api := assistant.New(f.Kernel)
	insights, err := api.Insights(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var unsorted *assistant.Finding
	for i := range insights.Findings {
		if insights.Findings[i].Says.Kind == assistant.FoundUnsorted {
			unsorted = &insights.Findings[i]
			break
		}
	}
	if unsorted == nil || unsorted.Says.Count != 2 {
		t.Fatalf("expected unsorted finding with 2 payments, got %+v", insights.Findings)
	}
	href := fixHref(*unsorted)
	u, err := url.Parse(href)
	if err != nil {
		t.Fatalf("parse %q: %v", href, err)
	}
	q := u.Query()
	if u.Path != "/transactions" || q.Get("category") != "none" || q.Get("from") != "2025-12-27" || q.Get("to") != "2026-12-27" {
		t.Errorf("fixHref(unsorted) = %q, want /transactions?category=none&from=2025-12-27&to=2026-12-27", href)
	}
}

func TestUnpaidFindingFixHrefCarriesDueDate(t *testing.T) {
	due := time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC)
	href := fixHref(assistant.Finding{
		ID:       "found.unpaid:recurring:rec-gym:2026-12-03",
		Fix:      assistant.FixPay,
		RecordID: "rec-gym",
		Says:     assistant.Fact{Kind: assistant.FoundUnpaid, Name: "Gym membership", Day: due},
	})
	u, err := url.Parse(href)
	if err != nil {
		t.Fatalf("parse %q: %v", href, err)
	}
	if u.Path != "/recurring" || u.Query().Get("pay") != "rec-gym" || u.Query().Get("due") != "2026-12-03" {
		t.Errorf("fixHref(unpaid) = %q, want /recurring?due=2026-12-03&pay=rec-gym", href)
	}
}

func TestBudgetFigureHrefUsesMonth(t *testing.T) {
	href := figureHref(assistant.Figure{
		Owner: assistant.OfBudgets,
		ID:    "bud-groceries",
		From:  time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		To:    time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC),
		Says:  assistant.Fact{Kind: assistant.FigureBudget, Name: "Groceries"},
	})
	u, err := url.Parse(href)
	if err != nil {
		t.Fatalf("parse %q: %v", href, err)
	}
	if u.Path != "/budgets" || u.Query().Get("open") != "bud-groceries" || u.Query().Get("month") != "2026-11" || u.Query().Get("from") != "" || u.Query().Get("to") != "" {
		t.Errorf("figureHref(budget) = %q, want /budgets?month=2026-11&open=bud-groceries", href)
	}
}

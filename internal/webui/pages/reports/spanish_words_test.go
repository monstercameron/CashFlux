// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestSpanishWhenDaysAndPercent(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: texts.Messages})
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "es")
	prev := design.Language()
	design.SetLanguage("es")
	defer design.SetLanguage(prev)

	today := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	p := reports.Page{
		Today: today,
		Span:  reports.Span{From: from, To: today, Days: 10, Time: reports.Time{Kind: reports.Days}},
	}
	got := when(ctx, p)
	if !strings.Contains(got, "entre el\u00a01\u00a0dic y hoy") {
		t.Errorf("when() = %q, want 'entre el\\u00a01\\u00a0dic y hoy'", got)
	}
	pct := 42
	if gotPct := percent(ctx, reports.Line{Percent: &pct, Amount: money.New(100, "USD")}); gotPct != "42 %" {
		t.Errorf("percent() = %q, want %q", gotPct, "42 %")
	}
}

func TestSpanishTaxesAroundJanuaryDueDate(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: texts.Messages})
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "es")
	prev := design.Language()
	design.SetLanguage("es")
	defer design.SetLanguage(prev)

	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	setup := func(t *testing.T, now time.Time) reports.API {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(day(2026, time.December, 22).Add(15 * time.Hour))
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
			domain.Category{ID: "gigs", Name: "Gigs", Kind: domain.KindIncome},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "gig-1", AccountID: "checking", Date: day(2026, time.January, 15), Payee: "Client", Amount: money.New(1_000, "USD"), CategoryID: "gigs", Reviewed: true},
			domain.Transaction{ID: "gig-2", AccountID: "checking", Date: day(2026, time.March, 9), Payee: "Client", Amount: money.New(1_000_000, "USD"), CategoryID: "gigs", Reviewed: true},
			domain.Transaction{ID: "ded-1", AccountID: "checking", Date: day(2026, time.March, 10), Payee: "Paper", Amount: money.New(-2_500, "USD"), CategoryID: "office", Reviewed: true},
		)
		api := reports.New(f.Kernel)
		before, err := api.Tax(t.Context(), 2026)
		if err != nil {
			t.Fatal(err)
		}
		rate := 2500
		if _, err := api.EditTax(t.Context(), reports.TaxEdit{
			Stamp:    before.Stamp,
			TaxDraft: reports.TaxDraft{Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: &rate},
		}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(now.Add(15 * time.Hour))
		return api
	}

	renderSentences := func(list []design.Sentence) string {
		var out []string
		for _, s := range list {
			var args []i18n.Arg
			for _, p := range s.Parts {
				args = append(args, i18n.Str(p.Name, p.Text))
			}
			out = append(out, i18n.T(ctx, s.Key, args...))
		}
		return strings.Join(out, " ")
	}

	for _, tc := range []struct {
		name        string
		now         time.Time
		asked       int
		wantOpening []string
		wantTitle   string
		wantLastDue string
	}{
		{
			name:        "Dec 31 default",
			now:         day(2026, time.December, 31),
			asked:       0,
			wantOpening: []string{"en 2026 hasta ahora", "como tarde el\u00a015\u00a0ene\u00a02027"},
			wantTitle:   "Impuestos por enviar de 2026",
			wantLastDue: "El último pago de 2026 vence el\u00a015\u00a0ene\u00a02027.",
		},
		{
			name:        "Jan 5 default",
			now:         day(2027, time.January, 5),
			asked:       0,
			wantOpening: []string{"en 2026.", "como tarde el\u00a015\u00a0ene."},
			wantTitle:   "Impuestos por enviar de 2026",
			wantLastDue: "El último pago de 2026 vence el\u00a015\u00a0ene.",
		},
		{
			name:        "Jan 15 last payment day",
			now:         day(2027, time.January, 15),
			asked:       0,
			wantOpening: []string{"en 2026.", "como tarde hoy."},
			wantTitle:   "Impuestos por enviar de 2026",
			wantLastDue: "El último pago de 2026 vence hoy.",
		},
		{
			name:        "Jan 16 day after opens 2027",
			now:         day(2027, time.January, 16),
			asked:       0,
			wantOpening: []string{"No hay nada marcado como deducible en 2027 hasta ahora."},
		},
		{
			name:        "Jan 5 chosen 2027",
			now:         day(2027, time.January, 5),
			asked:       2027,
			wantOpening: []string{"No hay nada marcado como deducible en 2027 hasta ahora."},
		},
		{
			name:        "Jan 16 chosen 2026",
			now:         day(2027, time.January, 16),
			asked:       2026,
			wantOpening: []string{"en 2026."},
			wantTitle:   "Impuestos por enviar de 2026",
			wantLastDue: "El último pago de 2026 venció ayer.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := setup(t, tc.now).Tax(t.Context(), tc.asked)
			if err != nil {
				t.Fatal(err)
			}
			opening := renderSentences(taxOpening(ctx, got, true).Answer)
			for _, want := range tc.wantOpening {
				if !strings.Contains(opening, want) {
					t.Errorf("opening = %q, want substring %q", opening, want)
				}
			}
			if tc.wantTitle != "" {
				if gotTitle := i18n.T(ctx, "web.reports.tax.estimate", i18n.Int("year", shownYear(got))); gotTitle != tc.wantTitle {
					t.Errorf("title = %q, want %q", gotTitle, tc.wantTitle)
				}
			}
			gotLast := renderSentences(lastPaymentLine(ctx, got))
			if gotLast != tc.wantLastDue {
				t.Errorf("lastPaymentLine = %q, want %q", gotLast, tc.wantLastDue)
			}
		})
	}
}

func TestMostOfItCanHaveNoCategory(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for lang, c := range map[string]struct {
		messages map[string]string
		want     string
	}{"en": {copyAnswers, "Most of it has no category: "}, "es": {texts.Messages, "La mayor parte no tiene categoría: "}} {
		bundle := i18n.NewBundle(lang)
		bundle.AddCatalog(lang, i18n.Catalog{Messages: c.messages})
		ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), lang)
		p := reports.Page{Answer: reports.Answer{Case: reports.Alone, Amount: money.New(900_00, "USD"), Because: reports.Largest,
			Line: reports.Line{Kind: reports.NoValue, Amount: money.New(600_00, "USD")}}}
		if said := answer(ctx, p); len(said) != 2 || !strings.HasPrefix(said[1].String(ctx), c.want) {
			t.Errorf("%s: %v, want %q", lang, said, c.want)
		}
	}
}

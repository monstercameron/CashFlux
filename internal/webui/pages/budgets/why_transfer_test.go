// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestWhyCausePaidByTransferEnglishAndSpanish(t *testing.T) {
	oneBill := budgets.Why{
		Line:          budgets.Line{PaidByTransfer: money.New(140000, "USD")},
		Reason:        budgets.BillsPaidByTransfer,
		By:            money.New(10000, "USD"),
		TransferBills: []budgets.Bill{{RecurringID: "r1", Name: "Car payment", Amount: money.New(140000, "USD")}},
	}
	twoBills := budgets.Why{
		Line:   budgets.Line{PaidByTransfer: money.New(140000, "USD")},
		Reason: budgets.BillsPaidByTransfer,
		By:     money.New(10000, "USD"),
		TransferBills: []budgets.Bill{
			{RecurringID: "r1", Name: "Car payment", Amount: money.New(80000, "USD")},
			{RecurringID: "r2", Name: "Student loan", Amount: money.New(60000, "USD")},
		},
	}

	p := &plan{}
	// English
	enBundle := i18n.NewBundle("en")
	enBundle.AddCatalog("en", Copy)
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), enBundle), "en")
	enOne := p.cause(enCtx, oneBill)
	if len(enOne) != 1 || enOne[0].Key != "web.budgets.why.paid-by-transfer" || !enOne[0].Plural || enOne[0].Count != 1 {
		t.Fatalf("English single bill sentence = %+v", enOne)
	}
	enText := i18n.Plural(enCtx, enOne[0].Key, float64(enOne[0].Count),
		i18n.Str("bills", "Car payment"), i18n.Str("amount", "$1,400"))
	if !strings.Contains(enText, "Car payment") || !strings.Contains(enText, "$1,400") {
		t.Fatalf("English text = %q, want bill name and amount", enText)
	}
	enTwo := p.cause(enCtx, twoBills)
	if len(enTwo) != 1 || enTwo[0].Count != 2 {
		t.Fatalf("English two bills sentence = %+v", enTwo)
	}

	// Spanish
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	esBundle := i18n.NewBundle("es")
	esBundle.AddCatalog("es", texts.Catalog())
	esCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), esBundle), "es")
	prevLang := design.Language()
	design.SetLanguage("es")
	defer design.SetLanguage(prevLang)

	esOne := i18n.Plural(esCtx, "web.budgets.why.paid-by-transfer", 1,
		i18n.Str("bills", "Car payment"), i18n.Str("amount", "$1,400"))
	if !strings.Contains(esOne, "Car payment") || !strings.Contains(esOne, "$1,400") || !strings.Contains(esOne, "transferencia") {
		t.Fatalf("Spanish single bill text = %q", esOne)
	}
	esTwo := i18n.Plural(esCtx, "web.budgets.why.paid-by-transfer", 2,
		i18n.Str("bills", "Car payment, Student loan"), i18n.Str("amount", "$1,400"))
	if !strings.Contains(esTwo, "Car payment, Student loan") || !strings.Contains(esTwo, "$1,400") || !strings.Contains(esTwo, "transferencia") {
		t.Fatalf("Spanish two bills text = %q", esTwo)
	}
}

func TestProblemStartsLaterEnglishAndSpanish(t *testing.T) {
	f := kerneltest.New(t)
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(dec27)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense})
	api := budgets.New(f.Kernel)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: money.New(40000, "USD"), Day: jan1,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc-2", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: money.New(40000, "USD"), Day: dec27,
	})
	if err == nil {
		t.Fatal("expected ProblemStartsLater error")
	}

	saidDays := kernelcopy.Days(func(day time.Time) string { return design.DaySaid(day, design.DayFull) })
	prevLang := design.Language()
	defer design.SetLanguage(prevLang)

	// English
	design.SetLanguage("en")
	en := kernelcopy.Problem(err, kerneltext.Say, saidDays)
	if strings.Contains(en, "2027-01-01") {
		t.Fatalf("English sentence leaked raw ISO date: %q", en)
	}
	wantEnDay := design.DaySaid(jan1, design.DayFull)
	if !strings.Contains(en, "Groceries") || !strings.Contains(en, wantEnDay) {
		t.Fatalf("English sentence = %q, want Groceries and %q", en, wantEnDay)
	}

	// Spanish
	texts, readErr := language.Read("es")
	if readErr != nil {
		t.Fatal(readErr)
	}
	design.SetLanguage("es")
	esTranslate := func(key string, args ...any) string {
		tpl := texts.Kernel[key]
		if len(args) == 0 {
			return tpl
		}
		return fmt.Sprintf(tpl, args...)
	}
	es := kernelcopy.Problem(err, esTranslate, saidDays)
	if strings.Contains(es, "2027-01-01") || strings.Contains(es, "empieza el el") {
		t.Fatalf("Spanish sentence bad date/article: %q", es)
	}
	wantEsDay := design.DaySaid(jan1, design.DayFull)
	if !strings.Contains(es, "Groceries") || !strings.Contains(es, "empieza "+wantEsDay) {
		t.Fatalf("Spanish sentence = %q, want Groceries and %q", es, "empieza "+wantEsDay)
	}
}

// A month that put more aside than it had left says so, in both languages.
func TestWhyCauseSetAsideEnglishAndSpanish(t *testing.T) {
	why := budgets.Why{Line: budgets.Line{SetAside: money.New(10000, "USD")}, Reason: budgets.SetAsideForLater, By: money.New(5000, "USD")}
	said := (&plan{}).cause(t.Context(), why)
	if len(said) != 1 || said[0].Key != "web.budgets.why.set-aside" {
		t.Fatalf("the sentence is %+v", said)
	}
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for locale, want := range map[string]string{"en": "It includes $100 set aside for later bills.", "es": "Incluye $100 reservados para facturas futuras."} {
		bundle := i18n.NewBundle(locale)
		bundle.AddCatalog("en", Copy)
		bundle.AddCatalog("es", texts.Catalog())
		ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), locale)
		if got := i18n.T(ctx, said[0].Key, i18n.Str("amount", "$100")); got != want {
			t.Errorf("%s: %q, want %q", locale, got, want)
		}
	}
}

// Bills of earlier versions can be without a name, and a period without a payment has no number to say.
func TestNoneIsNoNumber(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")
	p := &plan{}
	why := budgets.Why{Line: budgets.Line{PaidByTransfer: money.New(140000, "USD")}, Reason: budgets.BillsPaidByTransfer, TransferBills: []budgets.Bill{{RecurringID: "r1"}}}
	if said := p.cause(ctx, why); len(said) != 1 || said[0].String(ctx) != "Bills paid by transfer pushed it over: $1,400." {
		t.Errorf("without names it says %+v", said)
	}
	for payments, want := range map[int]string{0: "All transactions", 1: "The transaction", 3: "All 3 transactions"} {
		label := p.shopsAction(ctx, buttons{}, rx.Const(budgets.Why{Payments: payments})).Label
		if got := label.Resolve(ctx); got != want {
			t.Errorf("%d payments: %q, want %q", payments, got, want)
		}
	}
}

// A budget says what became of the money for a bill that stopped, in both languages.
func TestWhatAStoppedBillFreedEnglishAndSpanish(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bills := []budgets.Bill{{Name: "Insurance", Amount: money.New(30000, "USD")}, {Name: "Tax", Amount: money.New(-5000, "USD")}, {Amount: money.New(100, "USD")}}
	for locale, want := range map[string][]string{
		"en": {"$300 that was put aside for Insurance is free again.", "$50 that was paid ahead for Tax counts as spent now.", "$1 that was put aside for a bill is free again."},
		"es": {"Los $300 apartados para Insurance vuelven a estar libres.", "Los $50 pagados por adelantado para Tax cuentan ahora como gastados.", "Los $1 apartados para una factura vuelven a estar libres."},
	} {
		bundle := i18n.NewBundle(locale)
		bundle.AddCatalog("en", Copy)
		bundle.AddCatalog("es", texts.Catalog())
		ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), locale)
		said := freed(ctx, bills)
		if len(said) != len(want) {
			t.Fatalf("%s: %d sentences, want %d", locale, len(said), len(want))
		}
		for i := range said {
			if got := said[i].String(ctx); got != want[i] {
				t.Errorf("%s: %q, want %q", locale, got, want[i])
			}
		}
	}
}

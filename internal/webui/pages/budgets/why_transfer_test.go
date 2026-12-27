// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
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

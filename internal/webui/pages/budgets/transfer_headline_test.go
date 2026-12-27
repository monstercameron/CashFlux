// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// Report R7-squad-2-5: The headline must name the amount already paid by
// transfer in both English and Spanish, and rows must never blame bills when no
// bills are due.
func TestHeadlineNamesTransferPaidAmountInEnglishAndSpanish(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	page := budgets.Page{
		From:  time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:    time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
		Today: time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC),
		Base:  "USD",
		Phase: budgets.Current,
		Whole: &budgets.Whole{
			Limit:          kernel.Total{Amount: usd(350000)},
			Spent:          kernel.Total{Amount: usd(191687)},
			Left:           kernel.Total{Amount: usd(158313)},
			Bills:          kernel.Total{Amount: usd(0)},
			PaidByTransfer: usd(110000),
			PerDay:         usd(9662),
			Days:           31,
			Day:            27,
			DaysLeft:       4,
			Lasts:          true,
			EndsWith:       usd(10000),
		},
	}

	render := func(ctx context.Context, sentences []design.Sentence) string {
		var parts []string
		for _, s := range sentences {
			args := make([]i18n.Arg, 0, len(s.Parts))
			for _, part := range s.Parts {
				args = append(args, i18n.Str(part.Name, part.Text))
			}
			parts = append(parts, i18n.T(ctx, s.Key, args...))
		}
		return strings.Join(parts, " ")
	}

	// English
	enBundle := i18n.NewBundle("en")
	enBundle.AddCatalog("en", answerCopy)
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), enBundle), "en")
	prevLang := design.Language()
	design.SetLanguage("en")
	defer design.SetLanguage(prevLang)

	enText := render(enCtx, lasting(enCtx, page))
	if !strings.Contains(enText, "$1,100") || !strings.Contains(enText, "transfer") || !strings.Contains(enText, "$96.62") {
		t.Errorf("EN headline = %q, want $1,100 paid by transfer and $96.62 a day", enText)
	}

	// Spanish
	esTexts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	esBundle := i18n.NewBundle("es")
	esBundle.AddCatalog("es", i18n.Catalog{Messages: esTexts.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), esBundle), "es")
	design.SetLanguage("es")

	esText := render(esCtx, lasting(esCtx, page))
	if !strings.Contains(esText, "1,100") && !strings.Contains(esText, "1.100") {
		t.Errorf("ES headline = %q, want 1,100 amount", esText)
	}
	if !strings.Contains(esText, "transferencia") {
		t.Errorf("ES headline = %q, want 'transferencia'", esText)
	}

	// Also verify all three other transfer-paid headline combinations resolve in both EN and ES.
	for _, key := range []string{
		"web.budgets.answer.whole.paid",
		"web.budgets.answer.whole.paidAndDay",
		"web.budgets.answer.whole.paidAndBills",
		"web.budgets.answer.whole.paidAndBillsAndDay",
	} {
		if _, ok := answerCopy.Messages[key]; !ok {
			t.Errorf("missing EN key %s", key)
		}
		if _, ok := esTexts.Messages[key]; !ok {
			t.Errorf("missing ES key %s", key)
		}
	}
}

// Report R7-S8-12: when a budget is over because of payments already made by
// transfer (such as Transportation: $205.14 spent + $1,100.00 paid by transfer
// against $1,300.00 = $5.14 over), both its bar note and its detail drawer must
// show the transfer-paid amount so "$205.14 of $1,300.00" beside "$5.14 over"
// does not contradict itself.
func TestBudgetRowAndDrawerNameTransferPaidAmount(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	today := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)
	line := budgets.Line{
		ID:             "b-trans",
		Name:           "Transportation",
		Period:         budgets.Monthly,
		From:           time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:             time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
		Base:           usd(130000),
		Limit:          usd(130000),
		Spent:          usd(20514),
		Left:           usd(109486),
		PaidByTransfer: usd(110000),
		Standing:       budgets.OverLimit,
		By:             usd(514),
	}

	enBundle := i18n.NewBundle("en")
	enBundle.AddCatalog("en", Copy)
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), enBundle), "en")
	prevLang := design.Language()
	design.SetLanguage("en")
	defer design.SetLanguage(prevLang)

	gotNote := note(enCtx, line, today)
	if !strings.Contains(gotNote, "$1,100.00") || !strings.Contains(gotNote, "transfer") {
		t.Errorf("bar note = %q, want $1,100.00 paid by transfer", gotNote)
	}

	facts := amounts(enCtx, budgets.Why{Line: line})
	found := false
	for _, f := range facts {
		if f.Value == "$1,100.00" && strings.Contains(strings.ToLower(f.Term.Getter(enCtx)(rx.Untracked())), "transfer") {
			found = true
		}
	}
	if !found {
		t.Errorf("drawer facts %+v lack Paid by transfer = $1,100.00", facts)
	}

	esTexts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"web.budgets.row.paidByTransfer", "web.budgets.open.paidByTransfer"} {
		if _, ok := esTexts.Messages[key]; !ok {
			t.Errorf("missing ES key %s", key)
		}
	}
}

func TestRowReadingDeductsPaidByTransferForEndedAndActiveBudgets(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	enBundle := i18n.NewBundle("en")
	enBundle.AddCatalog("en", Copy)
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), enBundle), "en")
	prevLang := design.Language()
	design.SetLanguage("en")
	defer design.SetLanguage(prevLang)

	// Ended period fully paid by transfer ($300 of $300) must read "All used", not "$300.00 left over".
	endedCar := budgets.Line{
		Limit: usd(30000), Spent: usd(0), Left: usd(30000), PaidByTransfer: usd(30000), Free: usd(0),
		Standing: budgets.Ended,
	}
	if got, _ := rowReading(enCtx, endedCar); got != "All used" {
		t.Errorf("ended transfer-paid Car reading = %q, want %q", got, "All used")
	}

	// Ended period partially paid by transfer ($1,300 limit, $117.97 spent, $1,100 transfer) must read "$82.03 left over".
	endedTrans := budgets.Line{
		Limit: usd(130000), Spent: usd(11797), Left: usd(118203), PaidByTransfer: usd(110000), Free: usd(8203),
		Standing: budgets.Ended,
	}
	if got, _ := rowReading(enCtx, endedTrans); got != "$82.03 left over" {
		t.Errorf("ended Transportation reading = %q, want %q", got, "$82.03 left over")
	}

	// Active period partially paid by transfer ($350 limit, $0 spent, $300 transfer) must read "$50.00 left".
	activeCar := budgets.Line{
		Limit: usd(35000), Spent: usd(0), Left: usd(35000), PaidByTransfer: usd(30000), Free: usd(5000),
		Standing: budgets.Fine,
	}
	if got, _ := rowReading(enCtx, activeCar); got != "$50.00 left" {
		t.Errorf("active Car reading = %q, want %q", got, "$50.00 left")
	}
}

// The bar of Transportation said "$5.14 over" and was 16 percent full, because it left out the $1,100 paid by
// transfer. The bar, its words, the drawer and the bar and the sentence about all budgets show one figure.
func TestBarsShowWhatWasPaidByTransfer(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	total := func(minor int64) kernel.Total { return kernel.Total{Amount: usd(minor)} }
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")
	before := design.Language()
	design.SetLanguage("en")
	defer design.SetLanguage(before)

	december := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	car := budgets.Line{ID: "car", Name: "Transportation", Period: budgets.Monthly, From: december(1), To: december(31), Base: usd(130000), Limit: usd(130000),
		Spent: usd(20514), Left: usd(109486), PaidByTransfer: usd(110000), Standing: budgets.OverLimit, By: usd(514), Percent: 100}
	food := budgets.Line{ID: "food", Name: "Food", Period: budgets.Monthly, From: december(1), To: december(31), Base: usd(60000), Limit: usd(60000),
		Spent: usd(16500), Left: usd(43500), Standing: budgets.Fine, Percent: 27}
	page := budgets.Page{Phase: budgets.Current, From: december(1), To: december(31), Today: december(27), Budgets: []budgets.Line{car, food}, Whole: &budgets.Whole{
		Limit: total(190000), Spent: total(37014), Left: total(152986), PaidByTransfer: usd(110000), PerDay: usd(8597), Day: 27, Days: 31, DaysLeft: 4, Lasts: true, EndsWith: usd(1000), Standing: budgets.Fine}}

	for i, want := range []struct {
		id, says, note string
		spent, limit   int64
	}{
		{wholeID, "$429.86 left", "$1,100.00 of it paid by transfer", 147014, 190000},
		{"car", "$5.14 over", "$1,100.00 of it paid by transfer", 130514, 130000},
		{"food", "$435.00 left", "", 16500, 60000},
	} {
		got := bars(ctx, page)[i]
		if got.ID != want.id || got.Says != want.says || got.Note != want.note || got.Spent != usd(want.spent) || got.Limit != usd(want.limit) {
			t.Errorf("bar %d: got %+v, want %+v", i, got, want)
		}
	}
	if got := progress(ctx, car); got != "$1,305.14 of $1,300.00" {
		t.Errorf("the drawer says %q", got)
	}
	var words []string
	for _, sentence := range lasting(ctx, page) {
		args := make([]i18n.Arg, len(sentence.Parts))
		for i, part := range sentence.Parts {
			args[i] = i18n.Str(part.Name, part.Text)
		}
		words = append(words, i18n.T(ctx, sentence.Key, args...))
	}
	if got := strings.Join(words, " "); !strings.Contains(got, "$429.86 left") || !strings.Contains(got, "$85.97 a day. It leaves out $1,100 already paid by transfer.") {
		t.Errorf("the answer is %q", got)
	}
}

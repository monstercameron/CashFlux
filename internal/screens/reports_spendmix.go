// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	reportskernel "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reportview"
	"github.com/monstercameron/CashFlux/internal/spendmix"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// ─── FP-T3b: how much of the month was a choice, and how far plans landed ────
//
// The report already said what was spent and on what. Neither answers what
// someone looking at a bad month is actually asking — how much of this could I
// have done anything about. A $4,200 month that is 80% commitments and the same
// $4,200 at 30% are completely different situations, and the category chart
// renders them identically.

// spendMixProps carries the reporting window, so this section can never describe
// a different period from the report it sits in.
type spendMixProps struct {
	From, To time.Time
}

// spendMixSection renders the commitment/discretionary split and the
// budget-variance table.
func spendMixSection(props spendMixProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := settings.RatesIn(base)
	fmtM := func(v int64) string { return fmtMoney(money.New(v, base)) }

	mixKey := fmt.Sprintf("%s|%d|%d|%s|%s", revKey(app), props.From.Unix(), props.To.Unix(), base, uistate.ActiveLanguage())
	dayKey := reportNow().Format(time.DateOnly)
	cached := memoByRev(reportSpendMixCache, mixKey+"|"+dayKey, func() spendMixMemo {
		cats := app.Categories()
		var mix spendmix.Mix
		var noRate []string
		kPage, err := askReports(reportKernelClassCache, revKey(app), dayKey, mixKey, func(ctx context.Context, api reportskernel.API) (reportskernel.Page, error) {
			return api.Page(ctx, reportskernel.View{
				Time:    reportskernel.Time{Kind: reportskernel.Days, From: props.From, To: props.To.AddDate(0, 0, -1)},
				Against: reportskernel.Nothing,
				By:      reportskernel.ByClass,
			})
		})
		if err == nil {
			noRate = kPage.Went.Total.Missing
			for _, line := range kPage.Went.Lines {
				switch line.Kind {
				case reportskernel.Bills:
					mix.FixedMinor += line.Amount.Amount
				case reportskernel.NowAndThen:
					mix.NonMonthlyMinor += line.Amount.Amount
				case reportskernel.Everyday:
					mix.FlexMinor += line.Amount.Amount
				case reportskernel.NoValue:
					mix.UncategorizedMinor += line.Amount.Amount
				}
			}
			mix.TotalMinor = kPage.Went.Total.Amount.Amount
		}
		variance := reportview.BuildBudgetVariance(app.Budgets(), budgetLedgerForApp(app), cats, props.From, props.To, rates, uistate.T("reports.uncategorized"))
		return spendMixMemo{
			mix:      mix,
			noRate:   noRate,
			variance: variance,
		}
	})
	mix, noRate, variance := cached.mix, cached.noRate, cached.variance

	return rptaSection("rpta-mix", "13", uistate.T("mix.secTitle"), "neutral",
		uistate.T("mix.secSub"), "", Fragment(
			spendMixBlock(mix, noRate, fmtM),
			budgetVarianceBlock(variance, fmtM),
		))
}

type spendMixMemo struct {
	mix      spendmix.Mix
	noRate   []string
	variance reportview.BudgetVariance
}

var reportSpendMixCache = newViewCache[spendMixMemo](8)

// spendMixBlock renders the committed-versus-chosen split.
func spendMixBlock(m spendmix.Mix, noRate []string, fmtM func(int64) string) ui.Node {
	missingNote := reportMissingNotice("mix-norate", "rpta.noRateCurrencies", noRate)
	if m.TotalMinor <= 0 {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("◑", "neutral", uistate.T("mix.splitTitle"), nil),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "mix-empty"),
				uistate.T("mix.empty")),
			missingNote)
	}
	// The headline is the SHARE, not the amount. "You spent $1,300 on things you
	// chose" is a number; "31% of what you spent was a choice" is the answer to
	// the question, and it is the one that is comparable month to month.
	var headline ui.Node = Fragment()
	if pct, ok := m.FlexSharePct(); ok {
		headline = P(css.Class("t-figure", tw.FontDisplay), Attr("data-testid", "mix-share"),
			uistate.T("mix.share", pct, fmtM(m.FlexMinor)))
	}
	var unknown ui.Node = Fragment()
	if m.UncategorizedMinor > 0 {
		// Named, not folded into the discretionary bucket: calling unknown spending
		// "a choice" is the flattering guess, and it tells the reader they had more
		// room than they did.
		unknown = P(ClassStr("t-caption "+tw.ColorClass("text-down")), Attr("data-testid", "mix-unknown"),
			uistate.T("mix.unknown", fmtM(m.UncategorizedMinor)))
	}
	return Div(css.Class("rpta-inset-card", "tax-block"),
		rptaSubG("◑", "neutral", uistate.T("mix.splitTitle"), nil),
		headline,
		Div(css.Class("stat-grid"),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("mix.fixed")),
				Div(css.Class("stat-value"), Attr("data-testid", "mix-fixed"), fmtM(m.FixedMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("mix.nonMonthly")),
				Div(css.Class("stat-value"), Attr("data-testid", "mix-nonmonthly"), fmtM(m.NonMonthlyMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("mix.flex")),
				Div(css.Class("stat-value"), Attr("data-testid", "mix-flex"), fmtM(m.FlexMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("mix.committed")),
				Div(css.Class("stat-value"), Attr("data-testid", "mix-committed"), fmtM(m.CommittedMinor()))),
		),
		P(css.Class("t-caption", tw.TextDim), uistate.T("mix.note")),
		unknown,
		missingNote,
	)
}

// budgetVarianceBlock renders how far each budget landed from plan.
func budgetVarianceBlock(v reportview.BudgetVariance, fmtM func(int64) string) ui.Node {
	r := v.Report
	var leftOut ui.Node = Fragment()
	if len(v.LeftOut) > 0 {
		leftOut = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "var-leftout"),
			uistate.T("mix.varLeftOut", strings.Join(v.LeftOut, ", ")))
	}
	if len(r.Rows) == 0 {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("⇅", "neutral", uistate.T("mix.varTitle"), nil),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "var-empty"),
				uistate.T("mix.varEmpty")),
			leftOut)
	}
	// Over and under are stated separately and never netted. Being $300 over on
	// groceries and $300 under on travel is not a month that went to plan, and a
	// net of zero would say it was.
	return Div(css.Class("rpta-inset-card", "tax-block"),
		rptaSubG("⇅", "neutral", uistate.T("mix.varTitle"), nil),
		P(css.Class("t-body"), Attr("data-testid", "var-headline"),
			uistate.T("mix.varHeadline", fmtM(r.OverMinor), fmtM(r.UnderMinor))),
		leftOut,
		Div(css.Class("rpta-table-wrap"),
			uiw.DataTable(uiw.DataTableProps{
				Class:  "tax-table tax-table-var",
				TestID: "var-table",
				Columns: []uiw.Column{
					{Label: uistate.T("mix.colBudget")},
					{Label: uistate.T("mix.colPlanned")},
					{Label: uistate.T("mix.colActual")},
					{Label: uistate.T("mix.colDiff")},
				},
				Body: MapKeyed(r.Rows,
					func(v spendmix.Variance) any { return v.BudgetID },
					func(v spendmix.Variance) ui.Node {
						// A near miss reads as on plan rather than as a failure. Flagging a
						// $2 overspend on a $400 budget trains people to ignore the flag.
						word := uistate.T("mix.under", fmtM(-v.DeltaMinor))
						tone := "text-up"
						switch {
						case v.OnPlan():
							word, tone = uistate.T("mix.onPlan"), "text-dim"
						case v.Over():
							word, tone = uistate.T("mix.over", fmtM(v.DeltaMinor)), "text-down"
						}
						return Tr(Attr("data-testid", "var-row-"+v.BudgetID),
							Td(v.Label),
							Td(fmtM(v.LimitMinor)),
							Td(fmtM(v.SpentMinor)),
							Td(ClassStr(tw.ColorClass(tone)), word))
					}),
			}),
		),
	)
}

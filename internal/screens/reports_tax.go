// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/capgains"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/esttax"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/schedulec"
	"github.com/monstercameron/CashFlux/internal/taxgather"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// ─── FP-T1e: the business-and-tax section ────────────────────────────────────
//
// Three questions a household with untaxed income has to answer, and the app
// held the facts for all three without ever putting them together: which line
// does my deductible spending go on, what did my investment sales realize, and
// what should I be sending each quarter.
//
// It is its own component so its input hooks sit at stable positions, and
// because the annual report is already long enough that adding five more hooks
// to it would be asking for a hook-order bug.

// taxSectionProps is a tax year, [From, To), and the day it is looked at. What is
// dated on Until or later is no income yet.
type taxSectionProps struct {
	From, To, Until time.Time
	Year            int
	Today           time.Time
}

// taxSectionFor returns the tax year of a report over [from, to).
func taxSectionFor(from, to time.Time) taxSectionProps {
	today := time.Now()
	year := esttax.WindowFor(from, to, today)
	return taxSectionProps{From: year.From, To: year.To, Until: year.Until, Year: year.Year, Today: today}
}

// taxDepthSection renders the Schedule C grouping, realized gains, and the
// quarterly-tax estimate.
func taxDepthSection(props taxSectionProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	return WithKey(ui.CreateElement(taxDepthContent, taxDepthContentProps{App: app, Window: props, Revision: revKey(app), Language: string(uistate.ActiveLanguage())}), strconv.FormatUint(app.InstanceID(), 10))
}

type taxDepthContentProps struct {
	App                *appstate.App
	Window             taxSectionProps
	Revision, Language string
}

// taxDepthContent owns controls only while an App is mounted. Its hooks remain
// unconditional through empty, loaded and failed-source transitions.
func taxDepthContent(p taxDepthContentProps) ui.Node {
	app, props := p.App, p.Window
	// Recheck the store on every render before consulting the bounded cache. A
	// component-local memo would hide a store close after its first successful
	// paint; the shared helper retains the expensive ledger fold across remounts.
	soFar := props
	soFar.To = props.Until
	prepared := taxNetIncomeForWindow(app, soFar)
	cfg := uistate.LoadTaxPlan()
	rateS := ui.UseState("")
	priorTaxS := ui.UseState("")
	priorIncomeS := ui.UseState("")
	paidS := ui.UseState("")

	onRate := ui.UseEvent(func(v string) {
		rateS.Set(v)
		saveTaxFloat(v, func(c *uistate.TaxPlan, f float64) { c.EffectiveRatePct = f })
	})
	onPriorTax := ui.UseEvent(func(v string) {
		priorTaxS.Set(v)
		saveTaxMinor(v, func(c *uistate.TaxPlan, m int64) { c.PriorYearTaxMinor = m })
	})
	onPriorIncome := ui.UseEvent(func(v string) {
		priorIncomeS.Set(v)
		saveTaxMinor(v, func(c *uistate.TaxPlan, m int64) { c.PriorYearIncomeMinor = m })
	})
	onPaid := ui.UseEvent(func(v string) {
		paidS.Set(v)
		saveTaxMinor(v, func(c *uistate.TaxPlan, m int64) { c.PaidToDateMinor = m })
	})

	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := currency.Rates{Base: base, Rates: settings.FXRates}
	fmtM := func(v int64) string { return fmtMoney(money.New(v, base)) }

	taxKey := fmt.Sprintf("%s|%d|%d|%s", revKey(app), props.From.Unix(), props.To.Unix(), base)
	taxMemo := memoByRev(reportTaxCache, taxKey, func() reportTaxMemo {
		cats := app.Categories()
		catName := make(map[string]string, len(cats))
		for _, c := range cats {
			catName[c.ID] = c.Name
		}
		sched, err := schedulec.Group(schedulec.Input{Transactions: app.Transactions(), Links: app.TxnLinks(),
			Categories: cats, From: props.From, To: props.Until, Rates: rates})
		accounts := map[string]string{}
		for _, a := range app.Accounts() {
			accounts[a.ID] = a.Currency
		}
		gains, gainsFailed := capgains.Gather(app.RealizedSales(), capgains.Books{Rates: rates, Accounts: accounts}, props.From, props.To)
		return reportTaxMemo{
			gains: gains, gainsFailed: gainsFailed,
			sched:   sched,
			failed:  err,
			catName: catName,
		}
	})
	sched, gains, catName := taxMemo.sched, taxMemo.gains, taxMemo.catName
	nameOf := func(id string) string {
		if n := catName[id]; n != "" {
			return n
		}
		return uistate.T("reports.uncategorized")
	}

	exportCSV := ui.UseEvent(Prevent(func() {
		downloadBytes(
			"schedule-c-"+strconv.Itoa(props.Year)+".csv",
			"text/csv",
			schedulec.CSV(sched, nameOf, func(v int64) string { return plainMinor(v, base) }))
	}))

	return rptaSection("rpta-tax", "12", uistate.T("tax.secTitleYear", props.Year), "neutral",
		uistate.T("tax.secSub"), "", Fragment(
			taxScheduleTable(sched, taxMemo.failed, nameOf, fmtM, exportCSV),
			taxGainsBlock(gains, taxMemo.gainsFailed, base, fmtM),
			taxEstimateBlock(taxEstimateProps{
				cfg: cfg, prepared: prepared, year: props.Year, today: props.Today, base: base, fmtM: fmtM,
				rate: rateS, priorTax: priorTaxS, priorIncome: priorIncomeS, paid: paidS,
				onRate: onRate, onPriorTax: onPriorTax, onPriorIncome: onPriorIncome, onPaid: onPaid,
			}),
		))
}

// taxScheduleTable renders deductible spending grouped by Schedule C line.
func taxScheduleTable(s schedulec.Summary, failed error, nameOf func(string) string,
	fmtM func(int64) string, onExport ui.Handler) ui.Node {

	if failed != nil {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("▤", "neutral", uistate.T("tax.schedTitle"), nil),
			P(css.Class("t-caption"), Attr("data-testid", "tax-sched-failed"), Attr("role", "alert"),
				uistate.T("tax.schedFailed")))
	}
	if len(s.Rows) == 0 && s.UnassignedMinor == 0 && len(s.NoRate) == 0 {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("▤", "neutral", uistate.T("tax.schedTitle"), nil),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-sched-empty"),
				uistate.T("tax.schedEmpty")))
	}

	// The unassigned line comes LAST and looks different, because it is not a
	// figure to transcribe — it is work left to do.
	var unassigned ui.Node = Fragment()
	if s.UnassignedMinor > 0 {
		names := make([]string, 0, len(s.UnassignedIDs))
		for _, id := range s.UnassignedIDs {
			names = append(names, nameOf(id))
		}
		unassigned = P(ClassStr("t-caption "+tw.ColorClass("text-down")),
			Attr("data-testid", "tax-sched-unassigned"),
			uistate.T("tax.schedUnassigned", fmtM(s.UnassignedMinor), strings.Join(names, ", ")))
	}

	return Div(css.Class("rpta-inset-card", "tax-block"),
		rptaSubG("▤", "neutral", uistate.T("tax.schedTitle"), nil),
		P(css.Class("t-caption", tw.TextDim), uistate.T("tax.schedNote")),
		Div(css.Class("rpta-table-wrap"),
			Table(css.Class("tax-table"), Attr("data-testid", "tax-sched-table"),
				Thead(Tr(
					Th(uistate.T("tax.colLine")),
					Th(uistate.T("tax.colDesc")),
					Th(uistate.T("tax.colAmount")),
					Th(uistate.T("tax.colFrom")),
				)),
				Tbody(MapKeyed(s.Rows,
					func(r schedulec.Row) any { return r.Line.Code },
					func(r schedulec.Row) ui.Node {
						names := make([]string, 0, len(r.CategoryIDs))
						for _, id := range r.CategoryIDs {
							names = append(names, nameOf(id))
						}
						return Tr(Attr("data-testid", "tax-sched-row-"+r.Line.Code),
							Td(r.Line.Code),
							Td(r.Line.Label,
								// The gloss sits with the line it corrects, not in a footnote:
								// the wording people get wrong is wrong at the moment they read
								// the label.
								If(r.Line.Note != "",
									Div(css.Class("t-caption", tw.TextDim), r.Line.Note))),
							Td(fmtM(r.AmountMinor)),
							Td(css.Class("t-caption", tw.TextDim), strings.Join(names, ", ")))
					})),
				Tfoot(Tr(Td(""), Td(uistate.T("tax.total")),
					Td(Attr("data-testid", "tax-sched-total"), fmtM(s.Total)), Td(""))),
			),
		),
		unassigned,
		If(len(s.NoRate) > 0, P(ClassStr("t-caption "+tw.ColorClass("text-down")),
			Attr("data-testid", "tax-sched-norate"),
			uistate.T("tax.schedNoRate", strings.Join(s.NoRate, ", ")))),
		Button(css.Class("btn", "btn-quiet"), Type("button"),
			Attr("data-testid", "tax-sched-export"), OnClick(onExport), uistate.T("tax.export")),
	)
}

// taxGainsBlock renders the year's realized capital gains.
func taxGainsBlock(g capgains.Summary, failed error, base string, fmtM func(int64) string) ui.Node {
	if failed != nil {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("↕", "neutral", uistate.T("tax.gainsTitle"), nil),
			P(css.Class("t-caption"), Attr("data-testid", "tax-gains-failed"), Attr("role", "alert"),
				uistate.T("tax.schedFailed")))
	}
	if len(g.Sales) == 0 {
		return Div(css.Class("rpta-inset-card", "tax-block"),
			rptaSubG("↕", "neutral", uistate.T("tax.gainsTitle"), nil),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-gains-empty"),
				uistate.T("tax.gainsEmpty")))
	}
	// Short and long stay apart at every level, including the headline: they are
	// taxed differently, and one netted figure loses the fact that decides the bill.
	var lossNode ui.Node = Fragment()
	if deduct, carry, ok := g.DeductibleLossMinor(base); ok {
		key := "tax.lossAll"
		if carry > 0 {
			key = "tax.lossCapped"
		}
		lossNode = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-gains-loss"),
			uistate.T(key, fmtM(deduct), fmtM(carry)))
	}
	var mixedNode ui.Node = Fragment()
	if g.MixedMethods() {
		// Legitimate, and worth knowing: the year's figures are then not
		// reproducible from one rule.
		mixedNode = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-gains-mixed"),
			uistate.T("tax.gainsMixed", strings.Join(g.Methods, ", ")))
	}
	return Div(css.Class("rpta-inset-card", "tax-block"),
		rptaSubG("↕", "neutral", uistate.T("tax.gainsTitle"), nil),
		Div(css.Class("stat-grid"),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("tax.shortTerm")),
				Div(ClassStr("stat-value "+tw.ColorClass(gainToneClass(g.ShortTermMinor))),
					Attr("data-testid", "tax-gains-short"), fmtM(g.ShortTermMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("tax.longTerm")),
				Div(ClassStr("stat-value "+tw.ColorClass(gainToneClass(g.LongTermMinor))),
					Attr("data-testid", "tax-gains-long"), fmtM(g.LongTermMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("tax.proceeds")),
				Div(css.Class("stat-value"), fmtM(g.ProceedsMinor))),
			Div(css.Class("stat"),
				Div(css.Class("stat-label"), uistate.T("tax.basis")),
				Div(css.Class("stat-value"), fmtM(g.BasisMinor))),
		),
		lossNode,
		mixedNode,
		taxGainsLeftOut(g),
		// The individual sales stay visible: a total nobody can decompose is a
		// total nobody can check.
		Div(css.Class("rpta-table-wrap"),
			Table(css.Class("tax-table", "tax-table-gains"), Attr("data-testid", "tax-gains-table"),
				Thead(Tr(Th(uistate.T("tax.colSold")), Th(uistate.T("tax.colWhat")),
					Th(uistate.T("tax.colProceeds")), Th(uistate.T("tax.colBasis")),
					Th(uistate.T("tax.colGain")))),
				Tbody(MapKeyed(g.Sales,
					func(r capgains.Sale) any { return r.ID },
					func(r capgains.Sale) ui.Node {
						received, cost, gain := fmtMoney(r.Received), fmtMoney(r.Cost), fmtMoney(r.Gain)
						unknown := uistate.T("tax.gainsUnknown")
						switch r.Left {
						case capgains.CurrencyUnclear:
							received, cost, gain = unknown, unknown, unknown
						case capgains.CostUnknown:
							cost, gain = unknown, unknown
						}
						return Tr(Attr("data-testid", "tax-gains-row-"+r.ID),
							Td(r.Date.Format("2 Jan 2006")),
							Td(r.Name),
							Td(received),
							Td(cost),
							Td(ClassStr(tw.ColorClass(gainToneClass(r.Gain.Amount))), gain))
					})),
			),
		),
	)
}

// taxGainsLeftOut says which sales are listed but not in the sums, and why.
func taxGainsLeftOut(g capgains.Summary) ui.Node {
	names := map[capgains.Why][]string{}
	for _, sale := range g.Sales {
		names[sale.Left] = append(names[sale.Left], sale.Name)
	}
	line := func(why capgains.Why, key string, list []string) ui.Node {
		return If(len(list) > 0, P(ClassStr("t-caption "+tw.ColorClass("text-down")),
			Attr("data-testid", "tax-gains-"+string(why)), uistate.T(key, strings.Join(list, ", "))))
	}
	return Fragment(
		line(capgains.NoRate, "tax.gainsNoRate", g.Missing),
		line(capgains.CostUnknown, "tax.gainsNoCost", names[capgains.CostUnknown]),
		line(capgains.CurrencyUnclear, "tax.gainsUnclear", names[capgains.CurrencyUnclear]),
	)
}

// taxEstimateProps is what taxEstimateBlock shows and changes.
type taxEstimateProps struct {
	cfg      uistate.TaxPlan
	prepared taxIncomePreparation
	year     int
	today    time.Time
	base     string
	fmtM     func(int64) string

	rate, priorTax, priorIncome, paid         ui.State[string]
	onRate, onPriorTax, onPriorIncome, onPaid ui.Handler
}

// taxEstimate works out the estimate from what the household entered. What was not
// entered is unknown, which is not the same as nothing.
func taxEstimate(p taxEstimateProps) (esttax.Estimate, error) {
	known := func(minor int64) *int64 {
		if minor <= 0 {
			return nil
		}
		return &minor
	}
	return esttax.ForPercent(p.cfg.EffectiveRatePct, esttax.Inputs{
		Year: p.year, Today: p.today, Net: p.prepared.Value.NetMinor,
		LastTax: known(p.cfg.PriorYearTaxMinor), LastIncome: known(p.cfg.PriorYearIncomeMinor),
		Sent: p.cfg.PaidToDateMinor,
	})
}

// taxEstimateBlock renders the quarterly estimate and the assumptions it needs.
func taxEstimateBlock(p taxEstimateProps) ui.Node {
	cfg, prepared, base, fmtM := p.cfg, p.prepared, p.base, p.fmtM
	net := prepared.Value.NetMinor
	est, estErr := taxEstimate(p)

	fields := Div(css.Class("tax-inputs"),
		labeledField(uistate.T("tax.rateLabel"),
			Input(css.Class("field"), Type("number"), Step("0.1"), Attr("min", "0"),
				Attr("data-testid", "tax-rate"),
				uiw.FieldValue(taxFieldValue(p.rate.Get(), floatStr(cfg.EffectiveRatePct))),
				OnInput(p.onRate))),
		labeledField(uistate.T("tax.priorTaxLabel", base),
			Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
				Attr("data-testid", "tax-prior"),
				uiw.FieldValue(taxFieldValue(p.priorTax.Get(), majorStr(cfg.PriorYearTaxMinor, base))),
				OnInput(p.onPriorTax))),
		labeledField(uistate.T("tax.priorIncomeLabel", base),
			Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
				Attr("data-testid", "tax-prior-income"),
				uiw.FieldValue(taxFieldValue(p.priorIncome.Get(), majorStr(cfg.PriorYearIncomeMinor, base))),
				OnInput(p.onPriorIncome))),
		labeledField(uistate.T("tax.paidLabel", base),
			Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
				Attr("data-testid", "tax-paid"),
				uiw.FieldValue(taxFieldValue(p.paid.Get(), majorStr(cfg.PaidToDateMinor, base))),
				OnInput(p.onPaid))),
	)

	var body ui.Node
	if prepared.Err != nil {
		body = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-unavailable"), uistate.T("tax.netIncomeUnavailable", prepared.Err.Error()))
	} else if errors.Is(estErr, esttax.ErrYear) {
		body = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-blocked"), uistate.T("tax.estNoRules", p.year))
	} else if estErr != nil || net <= 0 {
		// Say WHICH fact is missing. "Cannot estimate" with no reason is a dead end
		// the reader has to guess their way out of.
		reason := uistate.T("tax.estNeedRate")
		if cfg.EffectiveRatePct > 0 && net <= 0 {
			reason = uistate.T("tax.estNeedIncome")
		}
		body = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-blocked"), reason)
	} else {
		// The safe harbour leads. A projection of this year's tax is a guess about
		// income that has not finished happening; the harbour is a rule about a
		// number that is already final, and paying it removes the penalty however
		// the year turns out.
		// ONE element whose text changes, not two that swap at the same position.
		// Swapping left the previous node's data-testid in place with no text — the
		// reconciler patches a node it considers the same, and two paragraphs
		// differing only in an attribute and their content are exactly that. A
		// single node also matches what the reader sees: one line that says either
		// what the harbour is or how to get one.
		harborText := uistate.T("tax.estNoHarbor")
		if est.Safe != nil {
			harborText = uistate.T("tax.estHarbor", fmtM(*est.Safe), float64(est.SafePercent))
		}
		harbor := P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-harbor"),
			harborText)
		dueKey := "tax.estDue"
		due := est.Now
		if due < 0 {
			// Ahead is reported as ahead. Clamping it to zero would hide the fact
			// that the next payment can be smaller.
			dueKey = "tax.estAhead"
			due = -due
		}
		body = Fragment(
			P(css.Class("t-figure", tw.FontDisplay), Attr("data-testid", "tax-est-due"),
				uistate.T(dueKey, fmtM(due), est.Payment, est.Due.Format("2 Jan 2006"))),
			harbor,
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-basis"),
				uistate.T("tax.estFrom", fmtM(net), p.year, fmtM(est.Tax), fmtM(est.Target))),
			P(css.Class("t-caption", tw.TextDim), uistate.T("tax.estCaveat")),
			P(css.Class("t-caption", tw.TextDim), uistate.T("tax.estExceptions")),
		)
	}

	return Div(css.Class("rpta-inset-card", "tax-block"),
		rptaSubG("◷", "neutral", uistate.T("tax.estTitle"), nil),
		P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "tax-est-household"), uistate.T("tax.netIncomeHousehold")),
		fields,
		body,
	)
}

type taxIncomePreparation struct {
	Value taxgather.NetIncome
	Err   error
}

var taxNetIncomeCache = newViewCache[taxIncomePreparation](8)

// taxNetIncomeForWindow acquires the same household record population as the
// existing tax section, using fallible reads and explicit workspace refund links.
func taxNetIncomeForWindow(app *appstate.App, window taxSectionProps) taxIncomePreparation {
	unavailable := func(err error) taxIncomePreparation { return taxIncomePreparation{Err: err} }
	if app == nil || app.Store() == nil {
		return unavailable(fmt.Errorf("local workspace is unavailable"))
	}
	settings, err := app.Store().GetSettings()
	if err != nil {
		return unavailable(fmt.Errorf("read tax settings: %w", err))
	}
	key := fmt.Sprintf("%d:%d:%s:%s:%d", app.InstanceID(), app.Rev(),
		window.From.Format(time.RFC3339Nano), window.To.Format(time.RFC3339Nano), window.Year)
	if prepared, ok := taxNetIncomeCache.Get(key); ok {
		return prepared
	}
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	categories, err := app.CategoriesChecked()
	if err != nil {
		return unavailable(fmt.Errorf("read tax categories: %w", err))
	}
	transactions, err := app.Store().ListTransactions()
	if err != nil {
		return unavailable(fmt.Errorf("read tax transactions: %w", err))
	}
	links, err := app.Store().ListTxnLinks()
	if err != nil {
		return unavailable(fmt.Errorf("read tax refund links: %w", err))
	}
	reportModelBuilt("tax-net-income")
	value, err := taxgather.NetIncomeWithLinks(taxgather.NetIncomeInput{Transactions: transactions, Categories: categories, Links: links, Year: window.Year, From: window.From, To: window.To, Rates: currency.Rates{Base: base, Rates: settings.FXRates}})
	if err != nil {
		return unavailable(err)
	}
	prepared := taxIncomePreparation{Value: value}
	taxNetIncomeCache.Set(key, prepared)
	return prepared
}

// taxFieldValue prefers what the user is typing over what was stored, so a field
// does not fight the keyboard on every re-render.
func taxFieldValue(typed, stored string) string {
	if typed != "" {
		return typed
	}
	return stored
}

// floatStr renders a percent without trailing zeroes, blank when unset.
func floatStr(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// majorStr renders minor units as a plain major-unit number, blank when zero.
func majorStr(minor int64, base string) string {
	if minor == 0 {
		return ""
	}
	return plainMinor(minor, base)
}

// plainMinor writes an amount without symbol or grouping, for a number field or a
// spreadsheet, where "$1,234.00" arrives as text.
func plainMinor(minor int64, base string) string {
	return money.FormatMinor(minor, currency.Decimals(base))
}

// saveTaxFloat persists a percent field, ignoring input that does not parse.
func saveTaxFloat(v string, set func(*uistate.TaxPlan, float64)) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || f < 0 {
		return
	}
	cur := uistate.LoadTaxPlan()
	set(&cur, f)
	uistate.SaveTaxPlan(cur)
}

// saveTaxMinor persists a money field in major units, ignoring unparseable input.
func saveTaxMinor(v string, set func(*uistate.TaxPlan, int64)) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || f < 0 {
		return
	}
	cur := uistate.LoadTaxPlan()
	set(&cur, currency.MinorFromMajor(f, baseCurrencyOrUSD()))
	uistate.SaveTaxPlan(cur)
}

type reportTaxMemo struct {
	sched   schedulec.Summary
	failed  error
	catName map[string]string

	gains       capgains.Summary
	gainsFailed error
}

var reportTaxCache = newViewCache[reportTaxMemo](8)

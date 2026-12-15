// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type importPlacementProps struct {
	Accounts  []domain.Account
	AccountID string
	OnChange  func(id string)
	Disabled  bool
	Rows      []extract.Row
	Summary   importdraft.Summary
	Currency  string
}

func importAccountPlacement(p importPlacementProps) ui.Node {
	first, last := importdraft.DateRange(p.Rows)
	totalsState := importdraft.ClassifyTotals(p.AccountID, len(p.Rows), p.Summary)
	return Div(css.Class(importStatementHeader), Attr("data-testid", "import-account-placement"),
		Div(css.Class(importStack),
			Label(For("import-review-account"), uistate.T("importux.importInto")),
			accountpicker.Picker(accountpicker.Props{
				ID:          "import-review-account",
				Label:       uistate.T("documents.importAccount"),
				Accounts:    p.Accounts,
				Selected:    p.AccountID,
				OnChange:    p.OnChange,
				Placeholder: uistate.T("transactions.chooseAccount"),
				Disabled:    p.Disabled,
				Class:       string(importAccountSelect),
			}),
			If(p.AccountID == "" && len(p.Rows) > 0, P(css.Class("err"), Attr("data-testid", "import-choose-account-prompt"), Style(map[string]string{"margin": "0"}),
				"Choose an account for these ", len(p.Rows), " extracted transactions before importing.")),
			Div(css.Class(importMuted), Attr("data-testid", "import-statement-dates"),
				Span(uistate.T("importux.transactions", len(p.Rows))),
				If(!first.IsZero(), P(Style(map[string]string{"margin": "var(--space-2) 0 0"}), uistate.T("importux.dateRange", first.Format("Jan 2, 2006"), last.Format("Jan 2, 2006"))))),
		),
		Div(css.Class(importFacts), Attr("data-testid", "import-statement-totals"),
			If(totalsState == importdraft.TotalsPendingAccount, P(css.Class(importMuted), Attr("data-testid", "import-totals-pending"), uistate.T("importux.totalsPendingAccount"))),
			If(totalsState == importdraft.TotalsEmpty, P(css.Class(importMuted), Attr("data-testid", "import-totals-empty"), uistate.T("importux.totalsEmpty"))),
			If(totalsState == importdraft.TotalsUnavailable, P(css.Class(importMuted), uistate.T("importux.totalUnavailable"))),
			If(totalsState == importdraft.TotalsReady, Fragment(
				importStatementFigure(uistate.T("importux.totalIn"), fmtMoney(money.New(p.Summary.Income, p.Currency)), "amount-income"),
				importStatementFigure(uistate.T("importux.totalOut"), fmtMoney(money.New(p.Summary.Expense, p.Currency)), "amount-expense"),
			)),
			If(p.Summary.Duplicates > 0, P(css.Class(importMuted), uistate.T("importux.duplicates", p.Summary.Duplicates))),
		),
	)
}

func importStatementFigure(label, amount, tone string) ui.Node {
	return Div(css.Class(importStack), Style(map[string]string{"gap": "var(--space-2)", "text-align": "right"}),
		Span(css.Class(importMuted), label),
		Span(css.Class(tone), Style(map[string]string{"font-variant-numeric": "tabular-nums", "font-size": "var(--font-size-xl)", "font-weight": "var(--font-weight-medium)"}), amount))
}

func importProgress(current string) ui.Node {
	order := map[string]int{"source": 1, "read": 2, "review": 3}
	curIdx := order[current]
	step := func(num, key, name string) ui.Node {
		cls := "import-step"
		value := "false"
		if current == name {
			cls += " is-active"
			value = "step"
		} else if idx := order[name]; curIdx > idx {
			cls += " is-done"
		}
		return Span(ClassStr(cls), Attr("aria-current", value),
			Span(css.Class("import-step-dot"), Attr("aria-hidden", "true"), num),
			Span(uistate.T(key)))
	}
	return Nav(css.Class("import-stepper"), Attr("aria-label", uistate.T("importux.steps")), Attr("data-testid", "import-progress"),
		step("1", "importux.source", "source"),
		Span(css.Class("import-step-sep"), Attr("aria-hidden", "true")),
		step("2", "importux.read", "read"),
		Span(css.Class("import-step-sep"), Attr("aria-hidden", "true")),
		step("3", "importux.review", "review"))
}

// Scoped sheets avoid the legacy import card typography and decorative motion.
// Only the statement's account placement uses the existing display font.
var importSourceCard = css.New(
	css.Raw("border", "var(--border-hairline)"), css.Raw("border-radius", "var(--radius-lg)"),
	css.Raw("background", "var(--bg-elev)"), css.Raw("padding", "var(--space-5)"), css.Raw("min-width", "0"),
)
var importStack = css.New(css.Raw("display", "flex"), css.Raw("flex-direction", "column"), css.Raw("gap", "var(--space-4)"), css.Raw("min-width", "0"))
var importActionRow = css.New(css.Raw("display", "flex"), css.Raw("justify-content", "flex-end"), css.Raw("align-items", "center"), css.Raw("flex-wrap", "wrap"), css.Raw("gap", "var(--space-2)"))
var importDropZone = css.New(
	css.Raw("display", "flex"), css.Raw("align-items", "center"), css.Raw("justify-content", "space-between"),
	css.Raw("flex-wrap", "wrap"), css.Raw("gap", "var(--space-4)"), css.Raw("padding", "var(--space-5)"),
	css.Raw("border", "var(--border-dashed)"), css.Raw("border-radius", "var(--radius-lg)"),
	css.Raw("background", "var(--bg)"), css.Raw("min-width", "0"),
)
var importMuted = css.New(css.Raw("font-size", "var(--font-size-sm)"), css.Raw("line-height", "1.5"), css.Raw("color", "var(--text-dim)"), css.Raw("max-width", "72ch"), css.Raw("margin", "0"))
var importFocus = css.New(css.FocusVisible(css.Raw("outline", "2px solid var(--accent)"), css.Raw("outline-offset", "3px"))...)
var importStatementHeader = css.New(
	css.Raw("display", "grid"), css.Raw("grid-template-columns", "minmax(0, 1.4fr) minmax(0, 1fr)"),
	css.Raw("align-items", "end"), css.Raw("gap", "var(--space-5)"), css.Raw("padding", "0 0 var(--space-5)"), css.Raw("border-bottom", "var(--border-hairline)"),
)

// importAccountSelect styles the large "import into" account picker.
var importAccountSelect = css.New(css.Raw("width", "100%"), css.Raw("min-width", "0"), css.Raw("font-family", "var(--font-serif)"),
	css.Raw("font-size", "var(--font-size-hero)"), css.Raw("line-height", "1.25"), css.Raw("color", "var(--text)"),
	css.Raw("background", "var(--bg-elev)"), css.Raw("border", "var(--border-hairline)"), css.Raw("border-radius", "var(--radius-lg)"), css.Raw("padding", "var(--space-2)"))
var importFacts = css.New(css.Raw("display", "flex"), css.Raw("justify-content", "flex-end"), css.Raw("flex-wrap", "wrap"), css.Raw("gap", "var(--space-5)"), css.Raw("align-items", "end"))
var importSourceGrid = css.New(css.Raw("display", "grid"), css.Raw("grid-template-columns", "repeat(2,minmax(0,1fr))"), css.Raw("gap", "var(--space-4)"))
var importSourceTile = css.New(css.Rules(
	css.Raw("display", "flex"), css.Raw("align-items", "flex-start"), css.Raw("gap", "var(--space-4)"), css.Raw("padding", "var(--space-4)"),
	css.Raw("min-width", "0"), css.Raw("text-align", "left"), css.Raw("color", "var(--text)"), css.Raw("background", "var(--bg-elev)"),
	css.Raw("border", "var(--border-hairline)"), css.Raw("border-radius", "var(--radius-lg)"), css.Raw("cursor", "pointer"),
	css.Hover(css.Raw("border-color", "var(--accent)")), css.FocusVisible(css.Raw("outline", "2px solid var(--accent)"), css.Raw("outline-offset", "3px")),
)...)
var importStatementColumns = css.New(css.Raw("display", "grid"), css.Raw("grid-template-columns", "100px minmax(120px,1fr) minmax(100px,.7fr) minmax(80px,auto) 64px"), css.Raw("gap", "var(--space-4)"), css.Raw("align-items", "center"), css.Raw("min-width", "560px"))

var importPanelStyle = css.New(css.Rules(
	css.Raw("font-family", "var(--font-sans)"), css.Raw("color", "var(--text)"),
	css.Descendant(css.Selector(":is(button, select, summary, textarea, input):focus-visible"),
		css.Raw("outline", "2px solid var(--accent)"), css.Raw("outline-offset", "3px")),
)...)

func importDisclosure(full string) ui.Node {
	return importDisclosureFor("importux.disclosureShort", full)
}

func importDisclosureFor(short, full string) ui.Node {
	return Div(css.Class("import-disclosure-box"), Attr("data-testid", "import-ai-disclosure"),
		P(css.Class("import-disclosure-lead"), uistate.T(short)),
		Details(css.Class("import-disclosure-details"), Attr("data-testid", "import-ai-details"),
			Summary(css.Class(importFocus), uistate.T("importux.whatSent")),
			P(full),
			P(uistate.T("importux.costNote")),
		),
	)
}

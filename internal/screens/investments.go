// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// investmentAccountTypeBadge returns a short badge label for the account type.
func investmentAccountTypeBadge(t domain.AccountType) string {
	switch t {
	case domain.TypeRetirement:
		return uistate.T("investments.typeRetirement")
	case domain.TypeCrypto:
		return uistate.T("investments.typeCrypto")
	default:
		return uistate.T("investments.typeInvestment")
	}
}

// securityTypeLabel is the display label for a security type (empty → other).
func securityTypeLabel(s domain.SecurityType) string {
	switch s.Normalized() {
	case domain.SecurityStock:
		return uistate.T("investments.secStock")
	case domain.SecurityETF:
		return uistate.T("investments.secETF")
	case domain.SecurityMutualFund:
		return uistate.T("investments.secMutualFund")
	case domain.SecurityBond:
		return uistate.T("investments.secBond")
	case domain.SecurityCrypto:
		return uistate.T("investments.secCrypto")
	case domain.SecurityOption:
		return uistate.T("investments.secOption")
	case domain.SecurityCash:
		return uistate.T("investments.secCash")
	default:
		return uistate.T("investments.secOther")
	}
}

// holdingKindLabel says what a holding is: its type if it was entered with one, else its class.
func holdingKindLabel(h investments.OldHolding) string {
	if h.Type == "" {
		return investClassLabel(h.Details.Class)
	}
	return securityTypeLabel(h.Type)
}

func investClassLabel(class investments.Class) string {
	return uistate.T("investments.class." + string(class))
}

// investClassOptions builds the picker of classes.
func investClassOptions() []uiw.SelectOption {
	out := []uiw.SelectOption{{Value: string(investments.Unsorted), Label: investClassLabel(investments.Unsorted)}}
	for _, class := range investments.Classes() {
		out = append(out, uiw.SelectOption{Value: string(class), Label: investClassLabel(class)})
	}
	return out
}

// fmtSigned formats an amount with the symbol of its own currency; negatives get "−".
func fmtSigned(m money.Money) string {
	return fmtSignedMoney(m.Amount, currency.Symbol(m.Currency), currency.Decimals(m.Currency))
}

// fmtKnown formats an amount that may be unknown.
func fmtKnown(m *money.Money, unknown string) string {
	if m == nil {
		return unknown
	}
	return fmtSigned(*m)
}

// fmtSharePrice formats a price with as many decimals as it has, and at least those of its currency.
func fmtSharePrice(p investments.Price) string {
	number, fraction, _ := strings.Cut(p.Units.String(), ".")
	for len(fraction) < currency.Decimals(p.Currency) {
		fraction += "0"
	}
	if fraction != "" {
		number += "." + fraction
	}
	return currency.Symbol(p.Currency) + number
}

// fmtTenths formats tenths of a percent.
func fmtTenths(tenths int64) string { return money.FormatMinor(tenths, 1) + "%" }

// fmtSignedMoney formats a signed minor-unit amount with symbol; negatives get "−".
func fmtSignedMoney(minor int64, sym string, dec int) string {
	abs := minor
	if abs < 0 {
		abs = -abs
	}
	s := sym + fmtMinorAmount(abs, dec)
	if minor < 0 {
		return "−" + s
	}
	return s
}

// gainToneClass returns the semantic tone class for a gain/loss amount.
func gainToneClass(gainMinor int64) string {
	if gainMinor < 0 {
		return "text-down"
	}
	return "text-up"
}

// noRateNote names the currencies a total leaves out.
func noRateNote(total kernel.Total) ui.Node {
	if len(total.Missing) == 0 {
		return Fragment()
	}
	return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "invest-no-rate"),
		uistate.T("investments.noRate", strings.Join(total.Missing, ", ")))
}

// investOwnerLink is a section's link to the page that owns its data (accounts).
func investOwnerLink(route, label string) ui.Node {
	return A(css.Class("debt-owner-link"), Href(uistate.RoutePath(route)),
		Attr("data-testid", "invest-link-"+route),
		Span(label),
		uiw.Icon(icon.ChevronRight, css.Class(tw.ShrinkO, tw.W3, tw.H3)),
	)
}

// investSection wraps a tile body with a serif section title + optional owning-page link,
// reusing the debt-section chrome so /investments matches the rest of the app.
func investSection(id, title string, action, body ui.Node) ui.Node {
	args := []any{css.Class("debt-section")}
	if id != "" {
		args = append(args, Attr("id", id))
	}
	if title != "" {
		args = append(args, Div(css.Class("debt-section-head"),
			H2(css.Class("debt-section-title"), title),
			If(action != nil, action),
		))
	}
	args = append(args, body)
	return Div(args...)
}

// InvestmentsScreen is the widgetized /investments surface — a thin SURFACE HOST like
// /debt and /accounts. It builds one engine RenderCtx over the live store and renders a
// fixed set of native tiles:
//
//   - invest-summary     (Native): the portfolio-value hero + gain/return + securities/traditional split
//   - invest-toolbar     (Native): Add holding, Manage accounts, Portfolio-metrics toggle
//   - invest-securities  (Native): the per-ticker holdings (with the add-holding form)
//   - invest-traditional (Native): balance-tracked investment accounts (only when any exist)
//   - invest-allocation  (Native): asset-class + security-type allocation (only when holdings exist)
//   - invest-formula     (Native): the opt-in Portfolio-metrics FormulaBuilder (toolbar toggle)
func InvestmentsScreen() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()
	formulasAtom := uistate.UseInvestShowFormulas()
	// Defer the growth chart (a d3 time-series, the page's heaviest single render)
	// off the initial mount; the summary + holdings paint immediately.
	chartReady := useAfterSettle("investments")

	base := app.Settings().BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := currency.Rates{Base: base, Rates: app.Settings().FXRates}
	accounts := app.Accounts()
	txns := app.Transactions()
	rctx := widgetrender.RenderCtx{
		App: app, Accounts: accounts, Txns: txns,
		ScopedAccounts: accounts, ScopedTxns: txns,
		Rates: rates, Base: base,
		Start: time.Time{}, End: time.Now(),
	}

	page, err := readInvestments(app, investYear)
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), Attr("role", "alert"), uistate.KernelProblem(err))})
	}

	// Above the fold on mount: the portfolio summary, the toolbar, and the holdings
	// list. The growth chart, allocation breakdown, per-account pools, and the formula
	// tile are below-the-fold detail — mounted ~300ms after first paint so the page is
	// interactive immediately (chartReady).
	specs := []domain.WidgetSpec{
		investNativeSpec("invest-summary"),
		investNativeSpec("invest-toolbar"),
		investNativeSpec("invest-securities"),
	}
	if chartReady {
		specs = []domain.WidgetSpec{
			investNativeSpec("invest-summary"),
			investNativeSpec("invest-growth"),
			investNativeSpec("invest-toolbar"),
			investNativeSpec("invest-securities"),
		}
		if len(page.Holdings) > 0 {
			specs = append(specs, investNativeSpec("invest-allocation"))
			// C379: the drift read, which renders nothing until targets exist.
			specs = append(specs, investNativeSpec("invest-rebalance"))
		}
		specs = append(specs, investNativeSpec("invest-pools"))
		if formulasAtom.Get() {
			specs = append(specs, investNativeSpec("invest-formula"))
		}
	}

	return Div(css.Class("bento bento-invest"),
		MapKeyed(specs,
			func(sp domain.WidgetSpec) any { return sp.ID },
			func(sp domain.WidgetSpec) ui.Node {
				c := rctx
				c.Spec = sp
				if node, ok := safeRenderSpec(sp, c); ok {
					return node
				}
				return Fragment()
			},
		),
	)
}

// init registers the investments-surface widget bodies with the engine render registry.
func init() {
	R := widgetrender.Register
	R("invest-summary", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investSummaryWidget, investPanelProps{App: c.App})
	})
	R("invest-growth", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investGrowthWidget, investPanelProps{App: c.App})
	})
	R("invest-toolbar", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investToolbarWidget, investPanelProps{App: c.App})
	})
	R("invest-securities", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investSecuritiesWidget, investPanelProps{App: c.App})
	})
	R("invest-allocation", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investAllocationWidget, investPanelProps{App: c.App})
	})
	R("invest-rebalance", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investRebalanceWidget, investPanelProps{App: c.App})
	})
	R("invest-pools", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investPoolsWidget, investPanelProps{App: c.App})
	})
	R("invest-formula", func(c widgetrender.RenderCtx) ui.Node {
		return ui.CreateElement(investFormulaWidget, investPanelProps{App: c.App})
	})
}

// investNativeSpec builds the seed spec for a Native investments tile (fixed surface).
func investNativeSpec(id string) domain.WidgetSpec {
	return domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindNative, NativeID: id}
}

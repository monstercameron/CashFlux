// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/contradict"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// contradictionsMax is how many findings the strip shows before folding the
// rest behind a count. Three is enough to establish that something is wrong
// without turning the strip into the page.
const contradictionsMax = 3

// contradictionsDismissedKV is the dataset key holding the finding keys the
// household has dismissed. It is stored in the dataset rather than the browser so
// that the undo stack records dismissing and bringing back like any other change.
const contradictionsDismissedKV = "contradictions.dismissed"

// contradictionStripProps scopes the strip to one surface.
type contradictionStripProps struct {
	// Only findings about these entity kinds are shown ("account",
	// "transaction", "budget", "task"). Empty shows all of them.
	Kinds []string
}

// contradictionsCache holds the full invariant check per data revision. The
// strip renders on several pages and re-renders on every state change, while the
// check reads only stored data (no clock: Check ignores Data.Now), so one pass
// per revision serves them all. Dismissals are applied after, outside the cache,
// and every consumer of the cached slice only reads it.
var contradictionsCache = newViewCache[[]contradict.Finding](1)

// contradictionStrip surfaces places where the app's own data disagrees with
// itself, on the page they concern (E3).
//
// It is deliberately not a destination. A "run a consistency check" page is one
// people visit twice: once out of curiosity and once after something has already
// gone wrong. An invariant that has to be remembered is broken most of the time,
// which is why this renders inline, always, and disappears entirely when the
// data agrees with itself.
//
// Every row states BOTH sides. "Something is wrong with this transfer" is a
// complaint; "money left this account, but nothing arrived in the other one" is
// a contradiction the reader can act on, because they can see which half to fix.
//
// A reader can dismiss a row they have already dealt with, or know is intentional.
// Dismissals are keyed on the finding, so they survive the amounts changing and end
// when the contradiction is gone. Dismissing and "Bring back" post an undoable
// notice, so a mistaken click is one Undo away.
func contradictionStrip(props contradictionStripProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	viewMode := uistate.UseTxnViewMode()
	focusRow := uistate.UseTxnFocusRow()
	expanded := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { expanded.Set(!expanded.Get()) }))
	goToFinding := func(f contradict.Finding) {
		route, focus := contradictionTarget(f)
		if route == "" {
			return
		}
		if f.EntityKind == "transaction" && f.EntityID != "" {
			if app := appstate.Default; app != nil {
				if txn, ok := app.TransactionByID(f.EntityID); ok {
					day := dateutil.FormatDate(txn.Date)
					next := uistate.TxFilter{
						Account:      txn.AccountID,
						From:         day,
						To:           day,
						PeriodPreset: txnfilter.PeriodCustom,
					}.Normalize()
					txFilter.Set(next)
					uistate.PersistTxFilter(next)
					viewMode.Set(uistate.TxnViewTable)
					focusRow.Set(txn.ID)
				}
			}
		} else if focus != "" {
			uistate.SetDeepLinkFocus(focus)
		}
		nav.Navigate(uistate.RoutePath(route))
	}
	dismissKey := func(key string) {
		app := appstate.Default
		if app == nil || key == "" {
			return
		}
		next := dismissedContradictions(app)
		next[key] = true
		setDismissedContradictions(app, next, uistate.T("contra.dismissedNotice"))
	}

	app := appstate.Default
	var scoped []contradict.Finding
	if app != nil {
		all := memoByRev(contradictionsCache, revKey(app), func() []contradict.Finding {
			return contradict.Check(contradict.Data{
				TwoDecimals:  uistate.Units(),
				Accounts:     app.Accounts(),
				Transactions: app.Transactions(),
				Holdings:     app.Holdings(),
				Budgets:      app.Budgets(),
				Tasks:        app.Tasks(),
				Goals:        app.Goals(),
				Categories:   app.Categories(),
				Now:          time.Now(),
			})
		})
		scoped = filterContradictions(all, props.Kinds)
	}
	restore := ui.UseEvent(func(_ ui.Event) {
		app := appstate.Default
		if app == nil {
			return
		}
		next := dismissedContradictions(app)
		restored := 0
		for _, f := range scoped {
			if next[f.Key] {
				delete(next, f.Key)
				restored++
			}
		}
		if restored == 0 {
			restored = len(next)
			next = map[string]bool{}
		}
		setDismissedContradictions(app, next, uistate.T("contra.restoredNotice", restored))
	})
	restoreClick := OnClick(restore)
	toggleClick := OnClick(toggle)

	if app == nil || len(scoped) == 0 {
		// Nothing at all when the data agrees. A detector that always shows
		// something is one people learn to scroll past.
		return Fragment()
	}
	found := contradict.Visible(scoped, dismissedContradictions(app))
	hidden := len(scoped) - len(found)
	if len(found) == 0 {
		// All scoped findings were dismissed: keep a compact restore bar so
		// users can bring back earlier dismissals after the toast expires.
		return Div(css.Class("contra-strip"), Attr("data-testid", "contra-strip"),
			Attr("role", "region"), Attr("aria-label", uistate.T("contra.title")),
			Div(css.Class("contra-head"),
				Span(css.Class("muted"), Attr("data-testid", "contra-all-dismissed"),
					uistate.T("contra.allDismissed", hidden)),
				Button(css.Class("btn-link"), Type("button"), Attr("data-testid", "contra-restore"),
					restoreClick, uistate.T("contra.restore", hidden)),
			),
		)
	}

	shown := found
	if !expanded.Get() && len(shown) > contradictionsMax {
		shown = shown[:contradictionsMax]
	}

	s := contradict.Summarize(found)
	return Div(css.Class("contra-strip"), Attr("data-testid", "contra-strip"),
		Attr("role", "region"), Attr("aria-label", uistate.T("contra.title")),
		Div(css.Class("contra-head"),
			Span(css.Class("contra-title"), uistate.T("contra.title")),
			Span(css.Class("muted"), Attr("data-testid", "contra-count"),
				uistate.T("contra.count", s.Total())),
			If(hidden > 0, Button(css.Class("btn-link"), Type("button"), Attr("data-testid", "contra-restore"),
				restoreClick, uistate.T("contra.restore", hidden)))),
		Div(css.Class("contra-rows"), MapKeyed(shown,
			func(f contradict.Finding) any { return f.Key },
			func(f contradict.Finding) ui.Node {
				return ui.CreateElement(contradictionRowItem, contradictionRowProps{
					Finding:   f,
					OnGo:      goToFinding,
					OnDismiss: dismissKey,
				})
			},
		)),
		If(len(found) > contradictionsMax, Button(css.Class("btn-link"), Type("button"),
			Attr("data-testid", "contra-more"), Attr("aria-expanded", ariaBool(expanded.Get())),
			toggleClick, contradictionsMoreLabel(expanded.Get(), len(found)-contradictionsMax))),
	)
}

type contradictionRowProps struct {
	Finding   contradict.Finding
	OnGo      func(contradict.Finding)
	OnDismiss func(string)
}

// contradictionRowItem renders one finding in its own component so its OnClick
// hooks live at stable positions outside the strip's variable-length loop.
func contradictionRowItem(props contradictionRowProps) ui.Node {
	f := props.Finding
	onGo := ui.UseEvent(Prevent(func() {
		if props.OnGo != nil {
			props.OnGo(f)
		}
	}))
	onDismiss := ui.UseEvent(Prevent(func() {
		if props.OnDismiss != nil {
			props.OnDismiss(f.Key)
		}
	}))
	goClick := OnClick(onGo)
	dismissClick := OnClick(onDismiss)

	tone := "contra-notice"
	switch f.Severity {
	case contradict.SeverityCritical:
		tone = "contra-critical"
	case contradict.SeverityWarning:
		tone = "contra-warning"
	}
	var delta ui.Node = Fragment()
	if f.HasDelta {
		cur := f.Currency
		if cur == "" {
			cur = baseCurrencyOrUSD()
		}
		delta = Span(css.Class("contra-delta"),
			fmtMoney(money.New(absMinor(f.DeltaMinor), cur)))
	}
	route, _ := contradictionTarget(f)
	return Div(ClassStr("contra-row "+tone), Attr("data-testid", "contra-"+f.Key),
		Span(css.Class("contra-text"), contradict.Describe(f)),
		delta,
		If(route != "", Button(css.Class("btn-link"), Type("button"),
			Attr("data-route", route), Attr("data-testid", "contra-go-"+f.Key),
			goClick, uistate.T("contra.look"))),
		Button(css.Class("btn-link"), Type("button"),
			Attr("data-key", f.Key), Attr("data-testid", "contra-dismiss-"+f.Key),
			dismissClick, uistate.T("contra.dismiss")),
	)
}

// dismissedContradictions returns the finding keys the household has dismissed. A
// missing or unreadable value means nothing is dismissed.
func dismissedContradictions(app *appstate.App) map[string]bool {
	out := map[string]bool{}
	raw, ok := app.GetKV(contradictionsDismissedKV)
	if !ok || raw == "" {
		return out
	}
	var keys []string
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return out
	}
	for _, k := range keys {
		out[k] = true
	}
	return out
}

// setDismissedContradictions stores the dismissed set as one dataset write, so a
// single Undo reverses it, and posts the undoable notice.
func setDismissedContradictions(app *appstate.App, dismissed map[string]bool, notice string) {
	keys := make([]string, 0, len(dismissed))
	for k := range dismissed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b, err := json.Marshal(keys)
	if err != nil {
		uistate.PostNotice(err.Error(), true)
		return
	}
	if err := app.SetKV(contradictionsDismissedKV, string(b)); err != nil {
		uistate.PostNotice(err.Error(), true)
		return
	}
	uistate.BumpDataRevision()
	uistate.RequestPersist()
	uistate.PostUndoable(notice)
}

// filterContradictions narrows findings to the entity kinds a surface owns, so
// the accounts page does not report a budget problem it cannot help with.
func filterContradictions(fs []contradict.Finding, kinds []string) []contradict.Finding {
	if len(kinds) == 0 {
		return fs
	}
	want := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		want[k] = true
	}
	out := make([]contradict.Finding, 0, len(fs))
	for _, f := range fs {
		if want[f.EntityKind] {
			out = append(out, f)
		}
	}
	return out
}

// contradictionTarget maps a finding to its destination route and optional
// DOM selector for deep-link focus.
func contradictionTarget(f contradict.Finding) (route, focusSelector string) {
	if f.Kind == contradict.KindHoldingsVsBalance && f.EntityID != "" {
		return "/investments", `[data-testid="invest-acct-` + f.EntityID + `"]`
	}
	switch f.EntityKind {
	case "transaction":
		return "/transactions", ""
	case "account":
		if f.EntityID != "" {
			return "/accounts", `[data-testid="acct-row-` + f.EntityID + `"]`
		}
		return "/accounts", ""
	case "budget":
		if f.EntityID != "" {
			return "/budgets", `[data-testid="budget-card-` + f.EntityID + `"]`
		}
		return "/budgets", ""
	case "task":
		return "/todo", ""
	case "goal":
		return "/goals", ""
	}
	return "", ""
}

func contradictionsMoreLabel(expanded bool, hidden int) string {
	if expanded {
		return uistate.T("contra.less")
	}
	return uistate.T("contra.more", hidden)
}

// baseCurrencyOrUSD is the household base currency, defaulting to USD so a
// delta always renders as money rather than as a bare number.
func baseCurrencyOrUSD() string {
	if app := appstate.Default; app != nil {
		if c := app.Settings().BaseCurrency; c != "" {
			return c
		}
	}
	return "USD"
}

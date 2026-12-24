// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/smartai"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// Rules shows what the household's rules do, in the order they run. The kernel decides and counts;
// this screen only says it.
func Rules() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()

	// The header's "+ Add rule" jumps to the form on the page (G18 §1).
	addRule := ui.UseEvent(Prevent(func() { focusByID("rule-quick-match") }))
	dragged := ui.UseState("") // the id of the rule being dragged (C64)
	lastRun := ui.UseState(ruleRun{})
	saving := ui.UseState(false) // a checkpoint is being written
	replaceAll := ui.UseEvent(Prevent(func() { fileAllPast(rulekernel.Change, saving) }))
	fillAll := ui.UseEvent(Prevent(func() { fileAllPast(rulekernel.Fill, saving) }))
	smart := rulesSmart(app)

	loaded := ui.UseMemo(func() rulesLoaded {
		var out rulesLoaded
		out.problem = withRules(func(ctx context.Context, api rulekernel.API) (err error) {
			out.page, err = api.Page(ctx, rulekernel.View{})
			return err
		})
		return out
	}, app, app.Rev(), uistate.ActiveIdentityID())
	if loaded.problem != "" {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), loaded.problem)})
	}
	page := loaded.page

	headerActions := Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
		If(page.Count > 0, Fragment(
			buttonWithDisabled(saving.Get(), []any{css.Class("btn"), Type("button"), Attr("data-testid", "rules-fill-existing"),
				Title(uistate.T("rules.fillExistingTitle")), OnClick(fillAll)}, Text(uistate.T("rules.fillExisting"))),
			buttonWithDisabled(saving.Get(), []any{css.Class("btn"), Type("button"), Title(uistate.T("rules.applyExistingTitle")), OnClick(replaceAll)},
				IfElse(saving.Get(), Text(uistate.T("enc34.saving")), Text(uistate.T("rules.applyExisting")))))),
		Button(css.Class("btn btn-tool", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
			Attr("data-testid", "rules-add"), Title(uistate.T("rules.add")), OnClick(addRule),
			uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(uistate.T("rules.addRule"))),
	)

	// The household's own rules lead; what could be added comes after them (G18 §1).
	return Div(css.Class("bento bento-rules"),
		rptTile("rules-hero", "1 / span 4", rptSection("", uistate.T("rules.heroTitle"), nil, rulesHero(page))),
		rptTile("rules-list", "1 / span 4",
			rptSection("sec-rules-list", uistate.T("rules.listTitle"), headerActions, Fragment(
				Div(css.Class(tw.Mb2),
					H3(css.Class("set-label"), uistate.T("rules.quickAddTitle")),
					RuleAddForm(RuleAddFormProps{MatchInputID: "rule-quick-match", InlineSubmit: true}),
				),
				If(page.Count > 1, P(css.Class("muted"), uistate.T("rules.dragHint"))),
				rulesList(page, dragged, lastRun),
			))),
		PayeeAliasSection(),
		If(len(page.Suggestions) > 0, rptTile("rules-suggest", "1 / span 4", ui.CreateElement(rulesSuggested, rulesSuggestedProps{Suggestions: page.Suggestions}))),
		If(page.Standing.Counted > 0, rptTile("rules-smart", "1 / span 4", smart)),
	)
}

type rulesLoaded struct {
	page    rulekernel.Page
	problem string
}

// rulesHero says how much of the money files itself.
func rulesHero(page rulekernel.Page) ui.Node {
	standing := page.Standing
	idle := 0 // rules that never get to decide anything
	for _, t := range page.Troubles {
		if t.Kind == rulekernel.Hidden || t.Kind == rulekernel.Double {
			idle++
		}
	}
	percent := 0
	if standing.Counted > 0 {
		percent = standing.Covered * 100 / standing.Counted
	}
	count := uistate.T("rules.countWord", page.Count)
	if page.Count == 1 {
		count = uistate.T("rules.countWordOne")
	}
	chips := []ui.Node{rptChip(uistate.T("rules.chipRules"), fmt.Sprint(page.Count), "")}
	if standing.Counted > 0 {
		chips = append(chips, rptChip(uistate.T("rules.chipCovered"), plural(standing.Covered, "transaction"), rptToneCls("pos")))
	}
	if idle > 0 {
		chips = append(chips, rptChip(uistate.T("rules.chipShadowed"), fmt.Sprint(idle), rptToneCls("neg")))
	}
	if standing.Ready > 0 {
		chips = append(chips, rptChip(uistate.T("rules.chipSuggested"), fmt.Sprint(standing.Ready), ""))
	}

	takeaway := uistate.T("rls.noneTake")
	if page.Count > 0 && standing.Counted > 0 {
		takeaway = uistate.T("rls.coverTake", fmt.Sprint(standing.Covered), standing.Counted)
		if idle == 1 {
			takeaway += " " + uistate.T("rls.shadowClauseOne")
		} else if idle > 1 {
			takeaway += " " + uistate.T("rls.shadowClauseN", idle)
		}
		if standing.Ready > 0 {
			takeaway += " " + uistate.T("rls.suggestClause", standing.Ready)
		}
	}
	return Div(css.Class("rpt-hero"), Attr("id", "sec-rules-hero"),
		P(css.Class("rpt-hero-eyebrow", tw.TextDim), count+" · "+uistate.T("rules.firstWins")),
		Div(css.Class("rpt-hero-main"),
			Div(
				Div(css.Class("rpt-hero-label", tw.TextDim), uistate.T("rules.heroLabel")),
				Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)), fmt.Sprintf("%d%%", percent)),
			),
		),
		Div(css.Class("debt-chips"), chips),
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "rules-takeaway"), takeaway),
	)
}

// rulesList is the one place that shows the order the rules run in (C357).
func rulesList(page rulekernel.Page, dragged ui.State[string], lastRun ui.State[ruleRun]) ui.Node {
	rows := page.Rules
	if len(rows) == 0 {
		return ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("rules.empty"), CTALabel: uistate.T("rules.addFirst"), AddTarget: "rule"})
	}
	heaviest := 0
	for _, r := range rows {
		heaviest = max(heaviest, r.Decided)
	}
	return hhRowsList(MapKeyedIndexed(rows,
		func(_ int, r rulekernel.Row) any { return r.ID },
		func(i int, r rulekernel.Row) ui.Node {
			props := ruleRowProps{
				Rule: r, Precedence: i + 1, MaxMatchCount: heaviest, ShowMatchCount: page.Standing.Counted > 0,
				OnDragStart: func() { dragged.Set(r.ID) },
				OnDrop: func() {
					from := dragged.Get()
					dragged.Set("")
					dropRule(rows, from, r.ID)
				},
				OnApply: func(since rulekernel.Since) { filePastWith(r.ID, since, lastRun) },
				OnUndo:  func() { undoRun(lastRun) },
				Matches: ruleMatches,
			}
			if run := lastRun.Get(); run.ruleID == r.ID {
				props.UndoableCount = run.changes
			}
			return ui.CreateElement(RuleRow, props)
		},
	))
}

// moveRule puts a rule right before another one. Nothing happens without a place to go to.
func moveRule(id string, before *string) {
	if before == nil {
		return
	}
	doRules(func(ctx context.Context, api rulekernel.API) error {
		_, err := api.Move(ctx, id, *before)
		return err
	})
}

// dropRule gives a dragged rule the place of the one it is dropped on.
func dropRule(rows []rulekernel.Row, from, onto string) {
	at := func(id string) int {
		for i, r := range rows {
			if r.ID == id {
				return i
			}
		}
		return -1
	}
	source, target := at(from), at(onto)
	if source < 0 || target < 0 || source == target {
		return
	}
	before := onto
	if source < target { // it moves down, so the rule it is dropped on moves up
		before = ""
		if target+1 < len(rows) {
			before = rows[target+1].ID
		}
	}
	moveRule(from, &before)
}

// removeRule asks before deleting a rule.
func removeRule(id string) {
	uistate.ConfirmModal(uistate.T("rules.deleteConfirm"), true, func(ok bool) {
		if !ok {
			return
		}
		var receipt kernel.Receipt
		if doRules(func(ctx context.Context, api rulekernel.API) (err error) {
			receipt, err = api.Remove(ctx, id)
			return err
		}) {
			uistate.PostKernelUndo(uistate.T("rules.deleted"), receipt)
		}
	})
}

// ruleRun is the last pass of one rule over saved transactions, to be taken back from its row.
type ruleRun struct {
	ruleID  string
	changes int
	receipt kernel.Receipt
}

// tryPast says what a pass over saved transactions would do. ok is false when there is nothing to
// do or something is wrong; the person has been told then.
func tryPast(past rulekernel.Past) (trial rulekernel.PastTrial, ok bool) {
	if !doRules(func(ctx context.Context, api rulekernel.API) (err error) {
		trial, err = api.TryPast(ctx, past)
		return err
	}) {
		return trial, false
	}
	if trial.Changes == 0 {
		uistate.PostNotice(uistate.T("rules.appliedNone"), false)
		return trial, false
	}
	return trial, true
}

// pastQuestion asks before a pass, and names what is easy to regret: categories a person chose, and
// a rule that catches more than was meant.
func pastQuestion(trial rulekernel.PastTrial) string {
	text := uistate.T("rules.scopedConfirm", plural(trial.Changes, "transaction"))
	if trial.Replaced > 0 {
		text += " " + uistate.T("rules.scopedOverwrite", plural(trial.Replaced, "transaction"))
	}
	if trial.Categories > 0 {
		text += " " + uistate.T("rules.scopedBroad", trial.Categories)
	}
	return text
}

func filePast(past rulekernel.Past) (receipt kernel.Receipt, ok bool) {
	ok = doRules(func(ctx context.Context, api rulekernel.API) (err error) {
		receipt, err = api.FilePast(ctx, past)
		return err
	})
	return receipt, ok
}

// filePastWith uses one rule on saved transactions. The way back stays on its row (WF7).
func filePastWith(ruleID string, since rulekernel.Since, lastRun ui.State[ruleRun]) {
	past := rulekernel.Past{RuleID: ruleID, Since: since, How: rulekernel.Change}
	trial, ok := tryPast(past)
	if !ok {
		return
	}
	uistate.ConfirmModal(pastQuestion(trial), false, func(ok bool) {
		if !ok {
			return
		}
		if receipt, ok := filePast(past); ok {
			lastRun.Set(ruleRun{ruleID: ruleID, changes: trial.Changes, receipt: receipt})
			uistate.PostNotice(uistate.T("rules.applied", plural(trial.Changes, "transaction")), false)
		}
	})
}

func undoRun(lastRun ui.State[ruleRun]) {
	run := lastRun.Get()
	if run.ruleID == "" {
		return
	}
	host, err := uistate.Kernel()
	if err == nil {
		_, err = host.Kernel.Undo(context.Background(), run.receipt)
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		return
	}
	lastRun.Set(ruleRun{})
	uistate.PostNotice(uistate.T("rules.undone", plural(run.changes, "transaction")), false)
}

// fileAllPast uses all rules on saved transactions, after a checkpoint one can go back to from the
// settings even when Undo is gone (#55).
func fileAllPast(how rulekernel.How, saving ui.State[bool]) {
	if saving.Get() {
		return
	}
	past := rulekernel.Past{How: how}
	trial, ok := tryPast(past)
	if !ok {
		return
	}
	uistate.ConfirmModal(pastQuestion(trial), false, func(ok bool) {
		if !ok {
			return
		}
		saving.Set(true)
		count := plural(trial.Changes, "transaction")
		uistate.SaveCheckpointThen(uistate.T("ckpt.beforeApplyRules", count), func(_ string, err error) {
			saving.Set(false)
			if err != nil {
				uistate.PostNotice(uistate.T("enc34.checkpointFailed"), true)
				return
			}
			if receipt, ok := filePast(past); ok {
				uistate.PostKernelUndo(uistate.T("rules.applied", count), receipt)
			}
		})
	})
}

type rulesSuggestedProps struct{ Suggestions []rulekernel.Suggestion }

// rulesSuggested offers rules for what a household files the same way by hand every time.
func rulesSuggested(props rulesSuggestedProps) ui.Node {
	const few = 5
	all := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { all.Set(!all.Get()) }))
	shown := props.Suggestions
	if !all.Get() {
		shown = shown[:min(few, len(shown))]
	}
	label := uistate.T("rules.suggestShowAll", len(props.Suggestions))
	if all.Get() {
		label = uistate.T("rules.suggestShowFewer")
	}
	return rptSection("sec-rules-suggested", uistate.T("rules.suggestedTitleCount", len(props.Suggestions)), nil, Fragment(
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), uistate.T("rules.suggestedHint")),
		hhRowsList(MapKeyed(shown,
			func(s rulekernel.Suggestion) any { return s.Key },
			func(s rulekernel.Suggestion) ui.Node { return ui.CreateElement(ruleSuggestionRow, s) },
		)),
		If(len(props.Suggestions) > few, Button(css.Class("btn"), Type("button"), OnClick(toggle), label)),
	))
}

func ruleSuggestionRow(s rulekernel.Suggestion) ui.Node {
	accept := ui.UseEvent(Prevent(func() {
		var receipt kernel.Receipt
		if doRules(func(ctx context.Context, api rulekernel.API) (err error) {
			receipt, err = api.Accept(ctx, s.Key, kernel.NewID())
			return err
		}) {
			uistate.PostKernelUndo(uistate.T("rules.added"), receipt)
		}
	}))
	return Div(css.Class("row"),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), uistate.T("rules.suggestionDesc", s.Text, s.Category.Name)),
			Span(css.Class("row-meta"), uistate.T("rules.suggestionMeta", s.Seen)),
		),
		Button(css.Class("btn"), Type("button"), Title(uistate.T("rules.acceptTitle")), OnClick(accept), uistate.T("rules.accept")),
	)
}

// ruleMatches returns the newest transactions a rule decided and how many there are.
func ruleMatches(ruleID string, limit int) (lines []ruleMatchLine, total int) {
	doRules(func(ctx context.Context, api rulekernel.API) error {
		details, err := api.Rule(ctx, ruleID, limit)
		if err != nil {
			return err
		}
		total = details.Count
		for _, t := range details.Transactions {
			lines = append(lines, ruleMatchLine{Date: t.Day.Format("Jan 2, 2006"), Desc: strings.TrimSpace(t.Payee), Amount: fmtMoney(t.Amount)})
		}
		return nil
	})
	return lines, total
}

const rulesSmartFeature = "SMART-T14"

// rulesSmart is the opt-in AI scan of the transactions no rule files yet (SMART-T14). It is off by
// default: transaction details go to the configured provider only after the person turned it on and
// pressed the button. What comes back is checked against the household's own categories.
func rulesSmart(app *appstate.App) ui.Node {
	return ui.CreateElement(rulesSmartSection, rulesSmartProps{App: app})
}

type rulesSmartProps struct{ App *appstate.App }

func rulesSmartSection(props rulesSmartProps) ui.Node {
	app := props.App
	_ = uistate.UseDataRevision().Get()
	prefs := uistate.UsePrefs().Get()
	backend := uistate.BackendAIActive(prefs)
	connection := resolveAIConn(app, backend, prefs.ServerURL, prefs.ServerToken)
	found := ui.UseState([]smartai.SuggestedRule(nil))
	loading := ui.UseState(false)
	scanned := ui.UseState(false)
	errS := ui.UseState("")
	onS := ui.UseState(uistate.LoadSmartSettings().IsEnabled(rulesSmartFeature))

	done := func(rs []smartai.SuggestedRule, problem string) {
		found.Set(rs)
		errS.Set(problem)
		scanned.Set(true)
		loading.Set(false)
	}
	scan := ui.UseEvent(Prevent(func() {
		lines := unfiledLines(app)
		if lines == "" {
			done(nil, "")
			return
		}
		categoryIDs := map[string]string{}
		var names strings.Builder
		for _, c := range app.Categories() {
			categoryIDs[c.Name] = c.ID
			names.WriteString(c.Name + "\n")
		}
		loading.Set(true)
		errS.Set("")
		runSmartAI(connection, smartai.RuleSuggest(lines, names.String()),
			func(text string) {
				own := app.Rules()
				done(slices.DeleteFunc(smartai.ParseRuleSuggestions(text, categoryIDs), func(s smartai.SuggestedRule) bool {
					return rules.Category(own, s.Match, "") != ""
				}), "")
			},
			func(problem string) { done(found.Get(), problem) })
	}))
	onToggle := func(on bool) {
		uistate.SetSmartFeatureEnabled(rulesSmartFeature, on)
		onS.Set(on)
		if !on {
			found.Set(nil)
			scanned.Set(false)
			errS.Set("")
		}
	}
	onAdd := func(s smartai.SuggestedRule) {
		if problem := addCategoryRule(s.Match, s.CategoryID); problem != "" {
			errS.Set(problem)
			return
		}
		errS.Set("")
		found.Set(slices.DeleteFunc(slices.Clone(found.Get()), func(other smartai.SuggestedRule) bool { return other.Match == s.Match }))
	}

	body := []any{
		P(css.Class("muted"), uistate.T("rules.smartHint")),
		Div(Attr("data-testid", "rules-smart-toggle"), uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("rules.smartToggle"), On: onS.Get(), OnChange: onToggle})),
	}
	switch {
	case !onS.Get():
	case !aiProviderConfigured(app, backend):
		body = append(body, P(css.Class("muted"), uistate.T("smart.aiNeedsProvider")))
	default:
		body = append(body, rulesSmartScan(loading.Get(), scanned.Get() || len(found.Get()) > 0, scan))
		if errS.Get() != "" {
			body = append(body, P(css.Class("notice-danger"), Attr("data-testid", "rules-smart-err"), errS.Get()))
		}
		if scanned.Get() && !loading.Get() && errS.Get() == "" && len(found.Get()) == 0 {
			body = append(body, P(css.Class("muted"), Attr("data-testid", "rules-smart-empty"), uistate.T("rules.smartEmpty")))
		}
		if len(found.Get()) > 0 {
			body = append(body, hhRowsList(MapKeyed(found.Get(),
				func(s smartai.SuggestedRule) any { return s.Match },
				func(s smartai.SuggestedRule) ui.Node {
					return ui.CreateElement(smartSuggestionRow, smartSuggestionRowProps{Suggestion: s, OnAdd: onAdd})
				})))
		}
	}
	return rptSection("sec-rules-smart", uistate.T("rules.smartTitle"), nil, Fragment(body...))
}

func rulesSmartScan(loading, again bool, scan ui.Handler) ui.Node {
	label := uistate.T("rules.smartScan")
	if again {
		label = uistate.T("rules.smartRescan")
	}
	row := []any{css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.FlexWrap)}
	if loading {
		return Div(append(row,
			Button(css.Class("btn"), Type("button"), Attr("disabled", "disabled"), Attr("data-testid", "rules-smart-scan"), label),
			Span(css.Class("muted"), Attr("role", "status"), uistate.T("rules.smartScanning")))...)
	}
	return Div(append(row,
		Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "rules-smart-scan"), OnClick(scan), label))...)
}

// unfiledLines describes up to forty transactions no rule files, one per line, or "" for none.
func unfiledLines(app *appstate.App) string {
	const most = 40
	filer := app.RuleFiler()
	names := map[string]string{}
	for _, c := range app.Categories() {
		names[c.ID] = c.Name
	}
	var lines []string
	for _, t := range app.Transactions() {
		if !ruleapply.Concerns(t) || filedByRule(filer, t) {
			continue
		}
		category := names[t.CategoryID]
		if category == "" {
			category = "(uncategorized)"
		}
		lines = append(lines, "- "+strings.TrimSpace(t.Payee+" — "+t.Desc)+" | "+fmtMoney(t.Amount)+" | currently: "+category+"\n")
		if len(lines) == most {
			break
		}
	}
	return strings.Join(lines, "")
}

// filedByRule reports whether one of the household's own rules gives a transaction its category.
func filedByRule(filer *ruleapply.Filer, t domain.Transaction) bool {
	r := filer.Decide(t).By(rules.SetsCategory)
	return r != nil && r.ID != ""
}

type smartSuggestionRowProps struct {
	Suggestion smartai.SuggestedRule
	OnAdd      func(smartai.SuggestedRule)
}

func smartSuggestionRow(props smartSuggestionRowProps) ui.Node {
	s := props.Suggestion
	add := ui.UseEvent(Prevent(func() { props.OnAdd(s) }))
	return Div(css.Class("row"),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), uistate.T("rules.suggestionDesc", s.Match, s.CategoryName)),
			Span(css.Class("row-meta"), uistate.T("rules.smartMeta")),
		),
		Button(css.Class("btn"), Type("button"), Title(uistate.T("rules.acceptTitle")),
			Attr("data-testid", "rules-smart-add"), OnClick(add), uistate.T("rules.accept")),
	)
}

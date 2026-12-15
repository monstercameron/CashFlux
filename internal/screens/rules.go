// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"time"

	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/rulesuggest"
	"github.com/monstercameron/CashFlux/internal/smartai"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// Rules manages auto-categorization rules: a match phrase assigns a category
// (and optional tags) to transactions whose payee/description contains it. Add,
// list, inline-edit, and delete; the first matching rule wins at entry/import.
func Rules() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}

	rev := state.UseAtom("rev:rules", 0)
	bump := func() { rev.Set(rev.Get() + 1) }
	// Re-render after modal saves (RuleEditHost bumps the shared data revision).
	_ = uistate.UseDataRevision().Get()

	// In-context add (G18 §1): the header's "+ Add rule" jumps to the on-page
	// quick-add form (the page previously offered the same form TWICE — inline
	// AND in a modal — with nothing explaining the difference).
	addRule := ui.UseEvent(Prevent(func() { focusByID("rule-quick-match") }))

	errMsg := ui.UseState("")
	dragSrc := ui.UseState("") // id of the rule being dragged (precedence reorder, C64)
	notice := uistate.UseNotice()

	// SMART-T14: Smart+ rule suggestions — an opt-in AI scan of the transactions
	// no rule covers yet. Hooks declared unconditionally at stable positions.
	pr := uistate.UsePrefs().Get()
	backendAI := uistate.BackendAIActive(pr)
	hasProvider := aiProviderConfigured(app, backendAI)
	aiConn := resolveAIConn(app, backendAI, pr.ServerURL, pr.ServerToken)
	smartOn := uistate.LoadSmartSettings().IsEnabled("SMART-T14")
	aiSugs := ui.UseState([]smartai.SuggestedRule(nil))
	aiLoading := ui.UseState(false)
	aiErr := ui.UseState("")
	aiScanned := ui.UseState(false)

	cats := app.Categories()
	catName := make(map[string]string, len(cats))
	for _, c := range cats {
		catName[c.ID] = c.Name
	}
	// C373: resolved once so a rule row can name its assign-to member.
	memberName := make(map[string]string)
	for _, m := range app.Members() {
		memberName[m.ID] = m.Name
	}
	acctName := func(id string) string {
		for _, a := range app.Accounts() {
			if a.ID == id {
				return a.Name
			}
		}
		return id
	}
	base := app.Settings().BaseCurrency
	if base == "" {
		base = "USD"
	}
	fmtAmt := func(minor int64) string { return fmtMoney(money.New(minor, base)) }
	// condLine renders a rule's structured conditions in plain English ("" when
	// it has none) — the row, the precedence chain, and notices all read it.
	condLine := func(r rules.Rule) string {
		if len(r.Conditions) == 0 {
			return ""
		}
		return ruleCondsEnglish(r.Conditions, acctName, fmtAmt)
	}

	deleteRule := func(ruleID string) {
		// C110: confirm before deleting — rule deletion was immediate with no undo.
		uistate.ConfirmModal(uistate.T("rules.deleteConfirm"), true, func(ok bool) {
			if !ok {
				return
			}
			if err := app.DeleteRule(ruleID); err != nil {
				errMsg.Set(err.Error())
				return
			}
			errMsg.Set("")
			bump()
		})
	}
	// Full transaction contexts (transfers excluded, mirroring the engine at
	// entry/import) so counts, coverage, and the authoring preview evaluate
	// structured conditions exactly like FirstMatchFull.
	ctxs := ruleTxnCtxs(app)

	// runSmartScan builds the SMART-T14 context at click time (uncovered
	// transactions + the household's category names) and places the AI call
	// under the product routing policy. Results parse against the REAL category
	// list, so the model can never invent a category.
	runSmartScan := func() {
		currentRules := app.Rules()
		var txnLines strings.Builder
		n := 0
		for _, t := range app.Transactions() {
			if t.IsTransfer() {
				continue
			}
			if rules.FirstMatchFull(currentRules, t.Payee, t.Desc, t.Amount.Amount, t.AccountID, rules.NewTxnDate(t.Date)) != nil {
				continue // a rule already handles it
			}
			line := strings.TrimSpace(t.Payee + " — " + t.Desc)
			cur := catName[t.CategoryID]
			if cur == "" {
				cur = "(uncategorized)"
			}
			txnLines.WriteString("- " + line + " | " + fmtMoney(t.Amount) + " | currently: " + cur + "\n")
			if n++; n >= 40 {
				break
			}
		}
		if n == 0 {
			aiSugs.Set(nil)
			aiScanned.Set(true)
			aiErr.Set("")
			return
		}
		catIDByName := make(map[string]string, len(cats))
		var catList strings.Builder
		for _, c := range cats {
			catIDByName[c.Name] = c.ID
			catList.WriteString(c.Name + "\n")
		}
		aiLoading.Set(true)
		aiErr.Set("")
		runSmartAI(aiConn, smartai.RuleSuggest(txnLines.String(), catList.String()),
			func(text string) {
				parsed := smartai.ParseRuleSuggestions(text, catIDByName)
				// Drop anything an existing rule's phrase already covers.
				var fresh []smartai.SuggestedRule
				for _, s := range parsed {
					if rules.FirstMatch(currentRules, s.Match) == nil {
						fresh = append(fresh, s)
					}
				}
				aiSugs.Set(fresh)
				aiScanned.Set(true)
				aiLoading.Set(false)
			},
			func(errText string) {
				aiErr.Set(errText)
				aiScanned.Set(true)
				aiLoading.Set(false)
			})
	}
	onSmartScan := ui.UseEvent(Prevent(runSmartScan))
	onSmartToggle := func(on bool) {
		uistate.SetSmartFeatureEnabled("SMART-T14", on)
		if !on {
			aiSugs.Set(nil)
			aiScanned.Set(false)
			aiErr.Set("")
		}
		bump()
	}

	// ruleDisplayLabel names a rule for notices: the match phrase, or its
	// conditions in plain English for a condition-bearing rule.
	ruleDisplayLabel := func(r rules.Rule) string {
		if l := condLine(r); l != "" {
			return l
		}
		return r.Match
	}

	// Apply-to-existing is an irreversible bulk overwrite — preview the blast
	// radius first (dry-run, conditions-aware) and confirm before writing.
	// WF7: a per-rule, SCOPED apply that records what it changed, so the change
	// can be reversed without rolling back everything else that happened
	// alongside it. lastApply holds the record until the page moves on — it is
	// deliberately not persisted, because an undo offer that outlives the session
	// is an offer to reverse something the user has stopped thinking about.
	lastApply := ui.UseState([]ruleapply.Change(nil))
	lastApplyRule := ui.UseState("")
	applyScoped := func(id string, scope ruleapply.Scope) {
		var target rules.Rule
		for _, r := range app.Rules() {
			if r.ID == id {
				target = r
			}
		}
		if target.ID == "" {
			return
		}
		since := time.Time{}
		if scope == ruleapply.ScopeSince {
			// "This year" is the common retrospective case and needs no date picker.
			now := time.Now()
			since = time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, now.Location())
		}
		planned := ruleapply.Plan(target, app.Transactions(), scope, since, app.Rules())
		if len(planned) == 0 {
			notice.Set(notice.Get().With(uistate.T("rules.appliedNone"), false))
			return
		}
		// The confirmation separates FILLING a blank from OVERWRITING a category
		// somebody chose. One figure covering both hides the act that deserves a
		// second thought.
		msg := uistate.T("rules.scopedConfirm", plural(len(planned), "transaction"))
		if over := ruleapply.Reclassified(planned); over > 0 {
			msg += " " + uistate.T("rules.scopedOverwrite", plural(over, "transaction"))
		}
		if n, broad := ruleapply.OverBroad(planned); broad {
			msg += " " + uistate.T("rules.scopedBroad", n)
		}
		uistate.ConfirmModal(msg, false, func(ok bool) {
			if !ok {
				return
			}
			changed, err := app.ApplyRuleScoped(target, scope, since)
			if err != nil {
				notice.Set(notice.Get().With(err.Error(), true))
				return
			}
			lastApply.Set(changed)
			lastApplyRule.Set(id)
			notice.Set(notice.Get().With(uistate.T("rules.applied", plural(len(changed), "transaction")), false))
			bump()
		})
	}
	undoApply := func() {
		changes := lastApply.Get()
		if len(changes) == 0 {
			return
		}
		if err := app.UndoRuleChanges(changes); err != nil {
			notice.Set(notice.Get().With(err.Error(), true))
			return
		}
		lastApply.Set(nil)
		lastApplyRule.Set("")
		notice.Set(notice.Get().With(uistate.T("rules.undone", plural(len(changes), "transaction")), false))
		bump()
	}

	checkpointSaving := ui.UseState(false)
	applyExisting := ui.UseEvent(Prevent(func() {
		if checkpointSaving.Get() {
			return
		}
		currentRules := app.Rules()
		total, perRule := app.PreviewApplyRules()
		if total == 0 {
			notice.Set(notice.Get().With(uistate.T("rules.appliedNone"), false))
			return
		}
		var parts []string
		for _, r := range currentRules {
			if cnt, ok := perRule[r.ID]; ok {
				parts = append(parts, uistate.T("rules.appliedPerRule", ruleDisplayLabel(r), plural(cnt, "transaction")))
			}
		}
		confirmMsg := uistate.T("rules.applyConfirm", plural(total, "transaction"))
		if len(parts) > 0 {
			confirmMsg += " " + strings.Join(parts, ", ") + "."
		}
		uistate.ConfirmModal(confirmMsg, false, func(ok bool) {
			if !ok {
				return
			}
			// #55: checkpoint the dataset before the bulk overwrite so it can
			// be rolled back from Settings → Data even after the undo stack.
			checkpointSaving.Set(true)
			uistate.SaveCheckpointThen(uistate.T("ckpt.beforeApplyRules", plural(total, "transaction")), func(_ string, checkpointErr error) {
				checkpointSaving.Set(false)
				if checkpointErr != nil {
					uistate.PostNotice(uistate.T("enc34.checkpointFailed"), true)
					return
				}
				n, _, err := app.ApplyRulesWithCounts()
				if err != nil {
					notice.Set(notice.Get().With(err.Error(), true))
					return
				}
				// C364: a bulk rules-apply is a large overwrite — tell the undo story
				// (Ctrl+Z / Activity) instead of a silent "applied" confirmation.
				postUndoStory(uistate.T("rules.applied", plural(n, "transaction")))
				bump()
			})
		})
	}))

	rs := app.Rules()
	coverage := rules.SummarizeCoverage(rs, ctxs)
	// Flag rules that never fire because an earlier rule already matches them.
	warnByID := map[string]string{}
	for _, c := range coverage.Conflicts {
		if c.ShadowedBy >= 0 {
			warnByID[rs[c.Index].ID] = uistate.T("rules.shadowed", rs[c.ShadowedBy].Match)
		} else {
			warnByID[rs[c.Index].ID] = uistate.T("rules.noMatch")
		}
	}
	// Per-rule match counts + overall coverage — the "before you Apply to existing"
	// signal (L15), evaluated with FULL transaction context so condition-bearing
	// rules count honestly (a plain-text count read "0 caught" for a rule that
	// catches hundreds). maxMatch anchors the per-rule weight bars.
	covered := coverage.Covered
	hasTxns := len(ctxs) > 0
	maxMatch := coverage.MaxMatchCount

	// Drag-to-reorder precedence (C64): drop the dragged rule in front of the target,
	// renumber Order via appstate, and refresh. First matching rule wins, so order =
	// precedence.
	reorder := func(targetID string) {
		src := dragSrc.Get()
		dragSrc.Set("")
		if src == "" || src == targetID {
			return
		}
		res := make([]string, 0, len(rs))
		for _, r := range rs {
			if r.ID == src {
				continue
			}
			if r.ID == targetID {
				res = append(res, src)
			}
			res = append(res, r.ID)
		}
		if err := app.ReorderRules(res); err == nil {
			bump()
		}
	}
	// moveRule shifts a rule one step up or down the precedence chain — the
	// keyboard-reachable complement to drag-to-reorder (the grip is mouse-only).
	moveRule := func(id string, delta int) {
		idx := -1
		for i, r := range rs {
			if r.ID == id {
				idx = i
				break
			}
		}
		j := idx + delta
		if idx < 0 || j < 0 || j >= len(rs) {
			return
		}
		res := make([]string, len(rs))
		for i, r := range rs {
			res[i] = r.ID
		}
		res[idx], res[j] = res[j], res[idx]
		if err := app.ReorderRules(res); err == nil {
			bump()
		}
	}

	// previewFor builds the on-demand affected-transactions sample for one rule:
	// evaluated only when the row's count is expanded, so the rules list never
	// pays a full per-rule scan up front. Newest matches first would need a sort;
	// ledger order is fine for a spot check.
	previewFor := func(r rules.Rule) func(limit int) ([]ruleMatchLine, int) {
		return func(limit int) ([]ruleMatchLine, int) {
			var lines []ruleMatchLine
			total := 0
			for _, t := range app.Transactions() {
				if t.IsTransfer() {
					continue
				}
				if !r.MatchesTxn(rules.TxnCtx{Payee: t.Payee, Desc: t.Desc,
					AmountMinor: t.Amount.Amount, AccountID: t.AccountID, Date: rules.NewTxnDate(t.Date)}) {
					continue
				}
				total++
				if len(lines) < limit {
					lines = append(lines, ruleMatchLine{
						Date:   t.Date.Format("Jan 2, 2006"),
						Desc:   firstNonEmpty(t.Payee, t.Desc),
						Amount: fmtMoney(t.Amount),
					})
				}
			}
			return lines, total
		}
	}

	list := IfElse(len(rs) == 0,
		ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("rules.empty"), CTALabel: uistate.T("rules.addFirst"), AddTarget: "rule"}),
		hhRowsList(MapKeyedIndexed(rs,
			func(_ int, r rules.Rule) any { return r.ID },
			func(i int, r rules.Rule) ui.Node {
				rid := r.ID
				return ui.CreateElement(RuleRow, ruleRowProps{
					Rule: r, CategoryName: catName[r.SetCategoryID], CondLine: condLine(r),
					MemberName: memberName[r.SetMemberID],
					Precedence: i + 1,
					Warning:    warnByID[r.ID], MatchCount: coverage.Counts[i], MaxMatchCount: maxMatch, ShowMatchCount: hasTxns,
					OnApplyScoped: applyScoped, OnUndoApply: undoApply,
					UndoableCount:  undoableFor(r.ID, lastApplyRule.Get(), lastApply.Get()),
					OnDelete:       deleteRule,
					OnMove:         moveRule,
					OnDragStart:    func() { dragSrc.Set(rid) },
					OnDrop:         func() { reorder(rid) },
					PreviewMatches: previewFor(r),
				})
			},
		)),
	)

	acceptSuggestion := func(r rules.Rule) {
		r.ID = id.New()
		// Accepted suggestions append to the END of the chain (see RuleAddForm).
		r.Order = app.NextRuleOrder()
		if err := app.PutRule(r); err != nil {
			errMsg.Set(err.Error())
			return
		}
		errMsg.Set("")
		bump()
	}

	// Suggested rules from past categorizations (excluding ones a rule already covers).
	// Collapsed to 5 by default; "Show all" toggle reveals the rest.
	const suggestCap = 5
	showAllSuggestions := ui.UseState(false)
	toggleShowAll := ui.UseEvent(Prevent(func() { showAllSuggestions.Set(!showAllSuggestions.Get()) }))
	suggestions := rulesuggest.Suggest(app.Transactions(), rs, 3)
	suggestCard := Fragment()
	if len(suggestions) > 0 {
		visible := suggestions
		if !showAllSuggestions.Get() && len(suggestions) > suggestCap {
			visible = suggestions[:suggestCap]
		}
		var toggleBtn ui.Node = Fragment()
		if len(suggestions) > suggestCap {
			label := uistate.T("rules.suggestShowAll", len(suggestions))
			if showAllSuggestions.Get() {
				label = uistate.T("rules.suggestShowFewer")
			}
			toggleBtn = Button(css.Class("btn"), Type("button"), OnClick(toggleShowAll), label)
		}
		suggestCard = rptSection("sec-rules-suggested", uistate.T("rules.suggestedTitleCount", len(suggestions)), nil,
			Fragment(
				P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), uistate.T("rules.suggestedHint")),
				hhRowsList(MapKeyed(visible,
					func(s rulesuggest.Suggestion) any { return s.Rule.Match },
					func(s rulesuggest.Suggestion) ui.Node {
						return ui.CreateElement(SuggestionRow, suggestionRowProps{
							Suggestion: s, CategoryName: catName[s.Rule.SetCategoryID], OnAdd: acceptSuggestion,
						})
					},
				)),
				toggleBtn,
			),
		)
	}

	// ── Hero: the coverage figure, the health chips, and the takeaway. ──────────
	shadowedCount := len(warnByID)
	coveredPct := 0
	if len(ctxs) > 0 {
		coveredPct = covered * 100 / len(ctxs)
	}
	countLine := uistate.T("rules.countWord", len(rs))
	if len(rs) == 1 {
		countLine = uistate.T("rules.countWordOne")
	}
	eyebrow := countLine + " · " + uistate.T("rules.firstWins")
	chips := []ui.Node{
		rptChip(uistate.T("rules.chipRules"), fmt.Sprintf("%d", len(rs)), ""),
	}
	if hasTxns {
		chips = append(chips, rptChip(uistate.T("rules.chipCovered"), plural(covered, "transaction"), rptToneCls("pos")))
	}
	if shadowedCount > 0 {
		chips = append(chips, rptChip(uistate.T("rules.chipShadowed"), fmt.Sprintf("%d", shadowedCount), rptToneCls("neg")))
	}
	if len(suggestions) > 0 {
		chips = append(chips, rptChip(uistate.T("rules.chipSuggested"), fmt.Sprintf("%d", len(suggestions)), ""))
	}

	takeaway := uistate.T("rls.noneTake")
	if len(rs) > 0 && hasTxns {
		takeaway = uistate.T("rls.coverTake", fmt.Sprintf("%d", covered), len(ctxs))
		if shadowedCount == 1 {
			takeaway += " " + uistate.T("rls.shadowClauseOne")
		} else if shadowedCount > 1 {
			takeaway += " " + uistate.T("rls.shadowClauseN", shadowedCount)
		}
		if len(suggestions) > 0 {
			takeaway += " " + uistate.T("rls.suggestClause", len(suggestions))
		}
	}

	heroBody := Div(css.Class("rpt-hero"), Attr("id", "sec-rules-hero"),
		P(css.Class("rpt-hero-eyebrow", tw.TextDim), eyebrow),
		Div(css.Class("rpt-hero-main"),
			Div(
				Div(css.Class("rpt-hero-label", tw.TextDim), uistate.T("rules.heroLabel")),
				Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)), fmt.Sprintf("%d%%", coveredPct)),
			),
		),
		Div(css.Class("debt-chips"), chips),
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "rules-takeaway"), takeaway),
	)
	heroTile := rptTile("rules-hero", "1 / span 4", rptSection("", uistate.T("rules.heroTitle"), nil, heroBody))

	// Section header actions: apply-to-existing + the add-rule modal button.
	headerActions := Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
		If(len(rs) > 0, buttonWithDisabled(checkpointSaving.Get(), []any{css.Class("btn"), Type("button"), Title(uistate.T("rules.applyExistingTitle")), OnClick(applyExisting)}, IfElse(checkpointSaving.Get(), Text(uistate.T("enc34.saving")), Text(uistate.T("rules.applyExisting"))))),
		Button(css.Class("btn btn-tool", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
			Attr("data-testid", "rules-add"), Title(uistate.T("rules.add")), OnClick(addRule),
			uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(uistate.T("rules.addRule"))),
	)

	// Lead with the user's own rules (G18 §1): Your rules → Suggestions
	// (discovery aid) → Rule order (power-user precedence view).
	return Div(css.Class("bento bento-rules"),
		heroTile,
		If(errMsg.Get() != "", rptTile("rules-err", "1 / span 4", P(css.Class("notice-danger"), errMsg.Get()))),
		rptTile("rules-list", "1 / span 4",
			rptSection("sec-rules-list", uistate.T("rules.listTitle"), headerActions, Fragment(
				// GI1: an on-page add-rule row at the top of "Your rules" — match +
				// category + tags + Add, inline — so a rule can be created without
				// opening the modal. Reuses the same RuleAddForm (with its live
				// match-count preview + validation) the modal uses.
				Div(css.Class(tw.Mb2),
					H3(css.Class("set-label"), uistate.T("rules.quickAddTitle")),
					RuleAddForm(RuleAddFormProps{MatchInputID: "rule-quick-match", InlineSubmit: true, OnDone: func() { uistate.PostNotice(uistate.T("rules.added"), false) }}),
				),
				If(len(rs) > 1, P(css.Class("muted"), uistate.T("rules.dragHint"))),
				list,
			))),
		// TX1: merchant-name (payee alias) management — clean up processor-noise
		// payee names once; they display cleanly everywhere. Additive tile.
		PayeeAliasSection(),
		// Suggestions surface above the precedence chain (C38): users discover
		// AI-suggested rules before the power-user precedence view.
		If(len(suggestions) > 0, rptTile("rules-suggest", "1 / span 4", suggestCard)),
		// SMART-T14: the opt-in Smart+ AI scan, between the deterministic
		// suggestions and the precedence chain.
		If(hasTxns, rptTile("rules-smart", "1 / span 4", rulesSmartSection(rulesSmartSectionArgs{
			On:          smartOn,
			HasProvider: hasProvider,
			Loading:     aiLoading.Get(),
			Scanned:     aiScanned.Get(),
			Err:         aiErr.Get(),
			Suggestions: aiSugs.Get(),
			OnToggle:    onSmartToggle,
			OnScan:      onSmartScan,
			OnAdd: func(s smartai.SuggestedRule) {
				acceptSuggestion(rules.Rule{Match: s.Match, SetCategoryID: s.CategoryID})
				// Drop the accepted suggestion from the pending list.
				cur := aiSugs.Get()
				next := make([]smartai.SuggestedRule, 0, len(cur))
				for _, c := range cur {
					if c.Match != s.Match {
						next = append(next, c)
					}
				}
				aiSugs.Set(next)
			},
		}))),
		// C357: there is ONE ordering surface. "Your rules" above is already the
		// precedence order — numbered, draggable, with each rule's shadow warning
		// and match count inline — and a second read-only list of the same rules
		// in the same order, carrying strictly less information, made the page
		// look like it had two different notions of order. The numbering and the
		// first-match-wins sentence moved up into the list; the chain is gone.
	)
}

// validateRuleInput returns the i18n key of the first problem with a rule's
// match/category, or "" when the rule is saveable. A match phrase is required
// UNLESS structured conditions are set (conditions override the phrase at
// evaluation time, so a pure-conditions rule is legitimate — C105). Keeps the
// raw appstate error out of the UI by checking the same invariants client-side.
// ruleBillAccountPicker is the account picker for a rule's "link as bill payment"
// action: a leading "no bill account" choice plus the household's accounts.
func ruleBillAccountPicker(app *appstate.App, id, selected, testID string, onChange func(id string)) ui.Node {
	var accounts []domain.Account
	if app != nil {
		accounts = app.Accounts()
	}
	return accountpicker.Picker(accountpicker.Props{
		ID:         id,
		Label:      uistate.T("rules.billAccountFieldLabel"),
		Accounts:   accounts,
		Selected:   selected,
		OnChange:   onChange,
		ClearLabel: uistate.T("rules.billNone"),
		TestID:     testID,
	})
}

func validateRuleInput(match string, hasConditions, hasAction bool) string {
	if strings.TrimSpace(match) == "" && !hasConditions {
		return "rules.matchRequired"
	}
	if !hasAction {
		return "rules.actionRequired"
	}
	return ""
}

type suggestionRowProps struct {
	Suggestion   rulesuggest.Suggestion
	CategoryName string
	OnAdd        func(rules.Rule)
}

// SuggestionRow renders one suggested rule with its supporting evidence and an
// Add button that accepts it. It owns its own click handler (per the no-hooks-in-
// loops rule).
func SuggestionRow(props suggestionRowProps) ui.Node {
	s := props.Suggestion
	add := ui.UseEvent(Prevent(func() { props.OnAdd(s.Rule) }))
	cat := props.CategoryName
	if cat == "" {
		cat = uistate.T("rules.unknownCategory")
	}
	return Div(css.Class("row"),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), uistate.T("rules.suggestionDesc", s.Rule.Match, cat)),
			Span(css.Class("row-meta"), uistate.T("rules.suggestionMeta", s.Total)),
		),
		Button(css.Class("btn"), Type("button"), Title(uistate.T("rules.acceptTitle")), OnClick(add), uistate.T("rules.accept")),
	)
}

type ruleRowProps struct {
	Rule         rules.Rule
	CategoryName string
	// CondLine is the rule's structured conditions in plain English ("" when the
	// rule matches by phrase) — shown as the row's identity so a condition rule
	// isn't a black box behind an ignored match phrase.
	CondLine string
	// Precedence is this rule's 1-based position in the first-match-wins order.
	// The list IS the ordering surface (C357): a separate read-only "Rule order"
	// section restated the same sequence with less information, so the page
	// looked like it held two notions of order.
	Precedence int
	// MemberName is the resolved display name for the rule's assign-to action
	// (C373); empty when the rule assigns nobody.
	MemberName     string
	Warning        string // non-empty when this rule never fires (shadowed)
	MatchCount     int    // how many existing transactions this rule's phrase hits
	MaxMatchCount  int    // the heaviest rule's count — anchors the weight bar
	ShowMatchCount bool   // whether to show the count (there are transactions to count)
	OnDelete       func(string)
	OnMove         func(id string, delta int) // keyboard-reachable precedence nudge (in the row menu)
	OnDragStart    func()
	OnDrop         func()
	// OnApplyScoped applies this rule to existing transactions within a chosen
	// scope, and OnUndoApply puts back exactly what the last one changed (WF7).
	OnApplyScoped func(id string, scope ruleapply.Scope)
	OnUndoApply   func()
	// UndoableCount is how many transactions the last scoped apply changed, so
	// the row can offer to reverse it. Zero hides the offer.
	UndoableCount int
	// PreviewMatches builds the affected-transactions sample on demand (limit,
	// then the full match total) — the list behind the row's count.
	PreviewMatches func(limit int) ([]ruleMatchLine, int)
}

// ruleMatchLine is one row of a rule's affected-transactions preview.
type ruleMatchLine struct {
	Date, Desc, Amount string
}

// RuleRow is a per-rule weighted ledger row. Edit opens the shell-root flip
// modal (RuleEditHost), which — unlike the old inline form — preserves the
// rule's precedence Order and structured Conditions on save.
func RuleRow(props ruleRowProps) ui.Node {
	r := props.Rule
	// Affected-transactions disclosure: clicking the count expands the actual
	// matched rows (sampled) so "catches 41 transactions" is inspectable, not
	// just a number. Computed lazily on first open.
	matchesOpen := ui.UseState(false)
	toggleMatches := ui.UseEvent(Prevent(func() { matchesOpen.Set(!matchesOpen.Get()) }))
	del := ui.UseEvent(Prevent(func() { props.OnDelete(r.ID) }))
	applyAll := ui.UseEvent(Prevent(func() {
		if props.OnApplyScoped != nil {
			props.OnApplyScoped(r.ID, ruleapply.ScopeAll)
		}
	}))
	applyYear := ui.UseEvent(Prevent(func() {
		if props.OnApplyScoped != nil {
			props.OnApplyScoped(r.ID, ruleapply.ScopeSince)
		}
	}))
	undoApply := ui.UseEvent(Prevent(func() {
		if props.OnUndoApply != nil {
			props.OnUndoApply()
		}
	}))

	// WF7: the offer to reverse the last apply sits on the rule that did it,
	// while the reader is still looking at the thing they just changed. A bulk
	// edit whose undo lives in a settings screen is an undo nobody finds.
	var undoNode ui.Node = Fragment()
	if props.UndoableCount > 0 {
		undoNode = P(css.Class("t-caption"), Attr("data-testid", "rule-undo-"+r.ID),
			uistate.T("rules.undoOffer", plural(props.UndoableCount, "transaction")),
			Text(" "),
			Button(css.Class("btn", "btn-quiet"), Type("button"),
				Attr("data-testid", "rule-undo-btn-"+r.ID), OnClick(undoApply),
				uistate.T("rules.undoApply")))
	}

	startEdit := ui.UseEvent(Prevent(func() { uistate.SetRuleEdit(r.ID) }))
	moveUp := ui.UseEvent(Prevent(func() {
		if props.OnMove != nil {
			props.OnMove(r.ID, -1)
		}
	}))
	moveDown := ui.UseEvent(Prevent(func() {
		if props.OnMove != nil {
			props.OnMove(r.ID, 1)
		}
	}))

	target := props.CategoryName
	if target == "" {
		target = uistate.T("rules.unknownCategory")
	}
	// A condition rule's identity IS its conditions (the engine ignores the
	// phrase when conditions are set) — say so instead of showing a dead phrase.
	identity := uistate.T("rules.matchLabel", r.Match)
	if props.CondLine != "" {
		identity = uistate.T("rules.condLabel", props.CondLine)
	}
	meta := uistate.T("rules.appliesTo", target)
	if len(r.SetTags) > 0 {
		meta += " · " + strings.Join(r.SetTags, ", ")
	}
	// C102: surface the rename action in the read-only row so users can see it fires.
	if r.RenameDesc != "" {
		meta += " · " + uistate.T("rules.renameDescMeta", r.RenameDesc)
	}
	// C373: the apply-once actions read on the row too. A rule whose only visible
	// effect is a category, while it also silently assigns a member, is a rule
	// the user cannot reason about.
	if props.MemberName != "" {
		meta += " · " + uistate.T("rules.memberMeta", props.MemberName)
	}
	if r.SetReviewed {
		meta += " · " + uistate.T("rules.reviewedMeta")
	}
	if r.SetExcludeFromReports {
		meta += " · " + uistate.T("rules.excludeMeta")
	}

	// The rule's weight: how many transactions its phrase catches, as a figure
	// column + a share bar against the heaviest rule.
	var bar ui.Node = Fragment()
	if props.ShowMatchCount && props.MaxMatchCount > 0 && props.MatchCount > 0 {
		pct := props.MatchCount * 100 / props.MaxMatchCount
		bar = uiw.ProgressBar(uiw.ProgressBarProps{Percent: pct, Tone: "bg-accent", Class: "share-bar share-bar-thin"})
	}
	var figure ui.Node = Fragment()
	if props.ShowMatchCount {
		inner := Fragment(
			Span(css.Class("rule-figure-n"), plural(props.MatchCount, "transaction")),
			Span(css.Class("rule-figure-sub"), uistate.T("rules.caughtSub")),
			// C372: the DURABLE record beside the live one. The live count answers
			// "what would this catch in today's ledger"; this answers "has it ever
			// done anything" — a rule whose merchant stopped appearing shows a live
			// zero and reads as broken, when it filed forty charges and went quiet.
			If(r.HitCount > 0, Span(css.Class("rule-figure-sub", tw.TextFaint),
				Attr("data-testid", "rule-hits-"+r.ID),
				Attr("title", ruleLastRunTitle(r)),
				uistate.T("rules.hitsEver", r.HitCount))),
		)
		if props.MatchCount > 0 && props.PreviewMatches != nil {
			figure = Button(css.Class("rule-figure"), Type("button"),
				Attr("data-testid", "rule-matches-btn-"+r.ID),
				Attr("aria-expanded", ariaBool(matchesOpen.Get())),
				Title(uistate.T("rules.matchesTitle")), OnClick(toggleMatches),
				Style(map[string]string{"cursor": "pointer", "background": "none", "border": "none", "text-align": "inherit"}),
				inner)
		} else {
			figure = Div(css.Class("rule-figure"), inner)
		}
	}

	// The expanded affected-transactions sample under the row.
	var matchesNode ui.Node = Fragment()
	if matchesOpen.Get() && props.PreviewMatches != nil {
		const sample = 8
		lines, total := props.PreviewMatches(sample)
		kids := []any{css.Class("rule-matches"), Attr("data-testid", "rule-matches-list-"+r.ID),
			Style(map[string]string{"margin": "0 0 var(--space-2) var(--space-6)", "display": "grid", "gap": "var(--space-1)"})}
		for _, l := range lines {
			kids = append(kids, Div(css.Class("t-caption"),
				Style(map[string]string{"display": "flex", "gap": "var(--space-4)"}),
				Span(css.Class(tw.TextDim), l.Date),
				Span(Style(map[string]string{"flex": "1 1 auto", "min-width": "0", "overflow": "hidden", "text-overflow": "ellipsis", "white-space": "nowrap"}), l.Desc),
				Span(l.Amount)))
		}
		if extra := total - len(lines); extra > 0 {
			kids = append(kids, Div(css.Class("t-caption", tw.TextDim), uistate.T("rules.matchesMore", extra)))
		}
		matchesNode = Div(kids...)
	}

	return Fragment(Div(css.Class("row"), Attr("draggable", "true"),
		OnDragStart(func() {
			if props.OnDragStart != nil {
				props.OnDragStart()
			}
		}),
		OnDragOver(Prevent(func() {})), // allow drop
		OnDrop(Prevent(func() {
			if props.OnDrop != nil {
				props.OnDrop()
			}
		})),
		Span(css.Class("rule-grip"), Attr("aria-hidden", "true"), Title(uistate.T("rules.dragTitle")), uiw.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
		// The precedence number the retired "Rule order" section used to carry
		// (C357): first match wins, top to bottom, and the row says which it is.
		If(props.Precedence > 0, Span(css.Class("rule-prec", tw.TextFaint),
			Attr("aria-hidden", "true"), Attr("data-testid", "rule-prec-"+r.ID),
			strconv.Itoa(props.Precedence))),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), Span(css.Class("rule-match"), identity)),
			Span(css.Class("row-meta"), meta),
			If(props.Warning != "", Span(css.Class("row-meta", tw.TextWarn), props.Warning)),
			bar,
		),
		figure,
		Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"), Title(uistate.T("rules.editTitle")), OnClick(startEdit), uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("action.edit"))),
		uiw.KebabMenu(uiw.KebabMenuProps{
			ID:           "rule-menu-" + r.ID,
			AriaLabel:    uistate.T("rules.menuAria"),
			ToggleTestID: "rule-menu-btn-" + r.ID,
			Items: []ui.Node{
				// Keyboard-reachable precedence nudges (the drag grip is mouse-only).
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "rule-moveup-"+r.ID), OnClick(moveUp), uistate.T("rules.moveUp")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "rule-movedown-"+r.ID), OnClick(moveDown), uistate.T("rules.moveDown")),
				// WF7: applying to history is a separate decision from applying from
				// here on. The two are listed as two actions rather than one action
				// with a setting, because a setting is something you can be wrong
				// about without noticing.
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "rule-apply-all-"+r.ID), OnClick(applyAll),
					uistate.T("rules.applyAllHistory")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "rule-apply-year-"+r.ID), OnClick(applyYear),
					uistate.T("rules.applyThisYear")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "rule-delete-"+r.ID), Attr("aria-label", uistate.T("rules.deleteTitle")),
					Title(uistate.T("rules.deleteTitle")), OnClick(del), uistate.T("rules.deleteTitle")),
			},
		}),
	), matchesNode, undoNode)
}

// ruleCondsEnglish renders structured rule conditions as one plain-English
// clause ("amount over $100 and payee contains \u201cuber\u201d-style text) so
// condition rules are never a black box behind an ignored match phrase (C105).
func ruleCondsEnglish(conds []rules.RuleCondition, acctName func(string) string, fmtAmt func(int64) string) string {
	parts := make([]string, 0, len(conds))
	for _, c := range conds {
		parts = append(parts, ruleCondEnglish(c, acctName, fmtAmt))
	}
	return strings.Join(parts, uistate.T("rls.cond.joiner"))
}

// ruleCondEnglish renders one structured condition in plain English. Unknown
// field/op combinations fall back to a literal "field op value" so nothing is
// silently hidden.
func ruleCondEnglish(c rules.RuleCondition, acctName func(string) string, fmtAmt func(int64) string) string {
	v := strings.TrimSpace(c.Value)
	switch c.Field {
	case rules.ConditionFieldPayee, rules.ConditionFieldDescription:
		word := uistate.T("rls.cond.fieldPayee")
		if c.Field == rules.ConditionFieldDescription {
			word = uistate.T("rls.cond.fieldDesc")
		}
		if c.Op == rules.ConditionOpEquals {
			return uistate.T("rls.cond.textEquals", word, v)
		}
		return uistate.T("rls.cond.textContains", word, v)
	case rules.ConditionFieldAmount, rules.ConditionFieldLegacySignedAmount:
		amt := v
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			amt = fmtAmt(n)
		}
		switch c.Op {
		case rules.ConditionOpGt:
			return uistate.T("rls.cond.amtGt", amt)
		case rules.ConditionOpGte:
			return uistate.T("rls.cond.amtGte", amt)
		case rules.ConditionOpLt:
			return uistate.T("rls.cond.amtLt", amt)
		case rules.ConditionOpLte:
			return uistate.T("rls.cond.amtLte", amt)
		case rules.ConditionOpEq:
			return uistate.T("rls.cond.amtEq", amt)
		case rules.ConditionOpNeq:
			return uistate.T("rls.cond.amtNeq", amt)
		}
	case rules.ConditionFieldFlow:
		if strings.EqualFold(v, "inflow") {
			return uistate.T("tc4n5.rule.inflow")
		}
		if strings.EqualFold(v, "outflow") {
			return uistate.T("tc4n5.rule.outflow")
		}
	case rules.ConditionFieldAccount:
		if c.Op == rules.ConditionOpIsNot {
			return uistate.T("rls.cond.acctIsNot", acctName(v))
		}
		return uistate.T("rls.cond.acctIs", acctName(v))
	case rules.ConditionFieldDate:
		switch c.Op {
		case rules.ConditionOpInMonth:
			return uistate.T("rls.cond.dateInMonth", v)
		case rules.ConditionOpOn:
			return uistate.T("rls.cond.dateOn", v)
		case rules.ConditionOpBefore:
			return uistate.T("rls.cond.dateBefore", v)
		case rules.ConditionOpAfter:
			return uistate.T("rls.cond.dateAfter", v)
		}
	}
	return string(c.Field) + " " + string(c.Op) + " " + v
}

// rulesSmartSectionArgs bundles the SMART-T14 section's render inputs — the
// caller (Rules) owns all the state and hooks.
type rulesSmartSectionArgs struct {
	On          bool
	HasProvider bool
	Loading     bool
	Scanned     bool
	Err         string
	Suggestions []smartai.SuggestedRule
	OnToggle    func(bool)
	OnScan      ui.Handler
	OnAdd       func(smartai.SuggestedRule)
}

// rulesSmartSection renders the opt-in Smart+ AI rule-suggestion panel: the
// toggle, the scan/rescan button with its loading state, and parsed
// suggestions as add-able rows. Off by default — the scan sends transaction
// details to the configured AI provider only when the user opts in AND clicks.
func rulesSmartSection(a rulesSmartSectionArgs) ui.Node {
	body := []any{
		P(css.Class("muted"), uistate.T("rules.smartHint")),
		Div(Attr("data-testid", "rules-smart-toggle"), uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("rules.smartToggle"), On: a.On, OnChange: a.OnToggle})),
	}
	switch {
	case a.On && !a.HasProvider:
		body = append(body, P(css.Class("muted"), uistate.T("smart.aiNeedsProvider")))
	case a.On:
		scanLabel := uistate.T("rules.smartScan")
		if a.Scanned || len(a.Suggestions) > 0 {
			scanLabel = uistate.T("rules.smartRescan")
		}
		controls := []any{css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.FlexWrap)}
		if a.Loading {
			controls = append(controls,
				Button(css.Class("btn"), Type("button"), Attr("disabled", "disabled"), Attr("data-testid", "rules-smart-scan"), scanLabel),
				Span(css.Class("muted"), Attr("role", "status"), uistate.T("rules.smartScanning")))
		} else {
			controls = append(controls,
				Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "rules-smart-scan"), OnClick(a.OnScan), scanLabel))
		}
		body = append(body, Div(controls...))
		if a.Err != "" {
			body = append(body, P(css.Class("notice-danger"), Attr("data-testid", "rules-smart-err"), a.Err))
		}
		if a.Scanned && !a.Loading && a.Err == "" && len(a.Suggestions) == 0 {
			body = append(body, P(css.Class("muted"), Attr("data-testid", "rules-smart-empty"), uistate.T("rules.smartEmpty")))
		}
		if len(a.Suggestions) > 0 {
			body = append(body, hhRowsList(MapKeyed(a.Suggestions,
				func(s smartai.SuggestedRule) any { return s.Match },
				func(s smartai.SuggestedRule) ui.Node {
					return ui.CreateElement(smartSuggestionRow, smartSuggestionRowProps{Suggestion: s, OnAdd: a.OnAdd})
				})))
		}
	}
	return rptSection("sec-rules-smart", uistate.T("rules.smartTitle"), nil, Fragment(body...))
}

type smartSuggestionRowProps struct {
	Suggestion smartai.SuggestedRule
	OnAdd      func(smartai.SuggestedRule)
}

// smartSuggestionRow renders one AI-suggested rule with its Add button. Its own
// component so the click hook stays out of the variable-length list.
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

// ruleLastRunTitle is the hover detail on a rule's durable hit count: when it
// last filed something (C372). A rule that has fired but has no timestamp
// predates the field, and says so rather than inventing a date.
func ruleLastRunTitle(r rules.Rule) string {
	if r.LastRunAt.IsZero() {
		return uistate.T("rules.hitsNoDate")
	}
	return uistate.T("rules.hitsLastRun", uistate.LoadPrefs().FormatDate(r.LastRunAt))
}

// ruleMemberOptions builds the member picker for a rule's "assign to" action
// (C373): a leading "don't assign" option plus every household member.
func ruleMemberOptions(app *appstate.App) []uiw.SelectOption {
	ms := app.Members()
	out := make([]uiw.SelectOption, 0, len(ms)+1)
	out = append(out, uiw.SelectOption{Value: "", Label: uistate.T("rules.memberNone")})
	for _, m := range ms {
		out = append(out, uiw.SelectOption{Value: m.ID, Label: m.Name})
	}
	return out
}

// undoableFor is how many changes the last scoped apply left reversible on this
// rule, and zero for every other row.
//
// Keyed to the rule that did it rather than shown on all of them: an undo offer
// on a rule that did not run is an invitation to reverse somebody else's work.
func undoableFor(ruleID, lastRuleID string, changes []ruleapply.Change) int {
	if ruleID == "" || ruleID != lastRuleID {
		return 0
	}
	return len(changes)
}

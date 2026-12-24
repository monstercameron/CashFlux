// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// members_lane5.go holds the #66 household-clarity pieces: the plain-English
// roles-and-ownership explainer, the read-only "what changes when this member
// leaves" preview, and small shared helpers other surfaces use for ownership
// wording.

// ownerDisplayName resolves an owner id to its display name: a member's name,
// or "Group (shared)" for the shared owner / an unset id.
func ownerDisplayName(members []domain.Member, id string) string {
	if id == "" || id == domain.GroupOwnerID {
		return uistate.T("owner.group")
	}
	for _, m := range members {
		if m.ID == id {
			return m.Name
		}
	}
	return uistate.T("owner.group")
}

// memberRoleExplainKey maps a role value to its plain-English explainer key.
func memberRoleExplainKey(role string) string {
	switch domain.MemberRole(role) {
	case domain.RoleOwner:
		return "members.roleExplainOwner"
	case domain.RoleViewer:
		return "members.roleExplainViewer"
	default:
		return "members.roleExplainAdmin"
	}
}

// membersRolesExplainer is the collapsed "How roles & ownership work" note on
// the household page: what each role can see and change, and how account
// ownership, shared ownership, and the transaction member differ. Disclosure so
// the page stays calm for households who already know.
func membersRolesExplainer(_ struct{}) ui.Node {
	open := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()) }))
	head := Button(css.Class("goal-plan-toggle"), Type("button"),
		Attr("data-testid", "members-roles-explain-toggle"),
		Attr("aria-expanded", ariaBool(open.Get())), OnClick(toggle),
		uiw.Icon(icon.Users, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
		Span(uistate.T("members.rolesExplainToggle")))
	if !open.Get() {
		return Div(css.Class(tw.Mb2), head)
	}
	roleLine := func(titleKey, bodyKey string) ui.Node {
		return Li(css.Class(tw.Mb1),
			Strong(uistate.T(titleKey)), Span(" — "), Span(uistate.T(bodyKey)))
	}
	return Div(css.Class(tw.Mb2), head,
		Div(css.Class("rpt-headsup", tw.Mt2), Attr("data-testid", "members-roles-explain"),
			Ul(css.Class(tw.Mt1),
				roleLine("members.roleOwner", "members.roleExplainOwner"),
				roleLine("members.roleAdmin", "members.roleExplainAdmin"),
				roleLine("members.roleViewer", "members.roleExplainViewer"),
			),
			P(css.Class("muted", tw.FontXS, tw.Mt2), Attr("data-testid", "members-ownership-explain"),
				uistate.T("members.ownershipExplain")),
		),
	)
}

// askLeaving returns what belongs to a person and what stands in the way of removing them.
func askLeaving(personID string) (household.Leaving, string) {
	return askHousehold(func(ctx context.Context, api household.API) (household.Leaving, error) {
		return api.Leaving(ctx, personID)
	})
}

// leavingList names what a person would leave behind.
func leavingList(leaving household.Leaving) ui.Node {
	var owned, shared []string
	for _, account := range leaving.Accounts {
		if account.Percent == 100 {
			owned = append(owned, account.Name)
		} else {
			shared = append(shared, uistate.T("members.leavePercent", account.Name, account.Percent))
		}
	}
	line := func(testID, key string, names []string) ui.Node {
		if len(names) == 0 {
			return Fragment()
		}
		return Li(Attr("data-testid", testID),
			Span(uistate.T(key, len(names))), Span(css.Class(tw.TextDim), " — "+strings.Join(names, ", ")))
	}
	return Ul(css.Class(tw.Mt1),
		line("member-leave-accounts", "members.leaveAccounts", owned),
		line("member-leave-shares", "members.leaveShares", shared),
		line("member-leave-budgets", "members.leaveBudgets", leaving.Budgets),
		line("member-leave-goals", "members.leaveGoals", leaving.Goals),
		If(leaving.Transactions > 0, Li(Attr("data-testid", "member-leave-txns"), uistate.T("members.leaveTxns", leaving.Transactions))),
		If(leaving.Tasks > 0, Li(Attr("data-testid", "member-leave-tasks"), uistate.T("members.leaveTasks", leaving.Tasks))),
	)
}

// membersLeavePreview is the read-only "What changes when a member leaves?"
// panel (#66): pick a member and see exactly what would need a new owner, which
// is what removing them asks about.
func membersLeavePreview(_ struct{}) ui.Node {
	_ = uistate.UseDataRevision().Get()
	sel := ui.UseState("")
	onSel := ui.UseEvent(func(e ui.Event) { sel.Set(e.GetValue()) })
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	members := app.Members()
	if len(members) == 0 {
		return Fragment()
	}
	opts := []ui.Node{Option(Value(""), SelectedIf(sel.Get() == ""), uistate.T("members.leavePickPlaceholder"))}
	for _, m := range members {
		opts = append(opts, Option(Value(m.ID), SelectedIf(sel.Get() == m.ID), m.Name))
	}
	var detail ui.Node = Fragment()
	if id := sel.Get(); id != "" {
		leaving, problem := askLeaving(id)
		body := householdProblem("member-leave-problem", problem)
		switch {
		case problem != "":
		case leaving.Nothing:
			body = P(css.Class("muted"), Attr("data-testid", "member-leave-empty"),
				uistate.T("members.leaveNothing", leaving.Name))
		default:
			body = Fragment(
				P(Attr("data-testid", "member-leave-total"), uistate.T("members.leaveIntro", leaving.Name)),
				leavingList(leaving),
				P(css.Class("muted", tw.FontXS, tw.Mt2), uistate.T("members.leaveNote")),
			)
		}
		detail = Div(css.Class("rpt-headsup", tw.Mt2), Attr("data-testid", "member-leave-preview"), body)
	}
	return Div(css.Class(tw.Mt3),
		Label(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			Span(css.Class("muted", tw.FontXS), uistate.T("members.leaveTitle")),
			Select(css.Class("field"), Attr("data-testid", "member-leave-select"),
				Attr("aria-label", uistate.T("members.leaveTitle")), OnChange(onSel), opts),
		),
		detail,
	)
}

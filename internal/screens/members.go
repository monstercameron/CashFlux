// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// Members is the standalone /members route: the person roster plus the
// per-person analytics sections (worth / spending / income split). The
// /household hub renders the same roster via membersBody and keeps the
// analytics on its own "By person" tab.
func Members() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	return ui.CreateElement(membersPageBody, membersPageBodyProps{App: app})
}

type membersPageBodyProps struct{ App *appstate.App }

func membersPageBody(props membersPageBodyProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, problem := readHousehold(props.App)
	args := []any{rptSection("sec-people", uistate.T("members.listTitle"), nil, membersBody(page, problem))}
	if page != nil && len(page.People) > 0 {
		args = append(args, byPersonSections(page)...)
	}
	return Div(args...)
}

// membersBody renders the person-roster body: the orientation copy, the panel that asks who gets a
// leaving person's things, and one hh-person ledger row per member. It registers hooks, so callers
// must invoke it at a stable render position.
func membersBody(page *household.Page, readProblem string) ui.Node {
	app := appstate.Default
	if app == nil {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}
	// A save in a modal at the shell root bumps the shared revision.
	_ = uistate.UseDataRevision().Get()

	errMsg := ui.UseState("")
	leavingID := ui.UseState("") // who is about to be removed and still has things to pass on
	heirID := ui.UseState("")

	onHeir := ui.UseEvent(func(e ui.Event) { heirID.Set(e.GetValue()) })
	onAddMember := ui.UseEvent(Prevent(func() { uistate.SetAddTarget("member") }))

	remove := func(personID, heir string) bool {
		problem := changeHousehold(uistate.T("members.removed"), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.RemovePerson(ctx, personID, heir)
		})
		errMsg.Set(problem)
		return problem == ""
	}
	deleteMember := func(personID string) {
		leaving, problem := askLeaving(personID)
		switch {
		case problem != "":
			errMsg.Set(problem)
		case leaving.Nothing || leaving.LastOwner || leaving.Unclear || len(leaving.Debts) > 0:
			remove(personID, "") // the kernel says in words what stands in the way
		default:
			errMsg.Set("")
			heirID.Set("")
			leavingID.Set(personID)
		}
	}
	cancelLeaving := ui.UseEvent(Prevent(func() { leavingID.Set("") }))
	confirmLeaving := ui.UseEvent(Prevent(func() {
		if remove(leavingID.Get(), heirID.Get()) {
			leavingID.Set("")
		}
	}))
	setDefault := func(personID string) {
		errMsg.Set(changeHousehold(uistate.T("members.defaultChanged"), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.UseForNew(ctx, personID)
		}))
	}

	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	viewTransactions := func(memberID string) {
		f := uistate.TxFilter{Member: memberID}.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	// When the panel opens, move focus to its select so a keyboard user lands on the choice they
	// must make.
	ui.UseEffect(func() func() {
		if leavingID.Get() != "" {
			focusByID("member-reassign")
		}
		return nil
	}, leavingID.Get())

	leavingPanel := Fragment()
	if id := leavingID.Get(); id != "" {
		leaving, problem := askLeaving(id)
		opts := []ui.Node{Option(Value(""), SelectedIf(heirID.Get() == ""), uistate.T("owner.group"))}
		for _, heir := range leaving.Heirs {
			opts = append(opts, Option(Value(heir.ID), SelectedIf(heirID.Get() == heir.ID), heir.Name))
		}
		leavingPanel = Div(css.Class("rpt-headsup", tw.Mb2),
			H3(css.Class(tw.Mb1), uistate.T("members.reassignTitle")),
			P(css.Class("muted"), uistate.T("members.reassignDesc", leaving.Name)),
			leavingList(leaving),
			householdProblem("member-leave-problem", problem),
			Form(css.Class("form-grid"), Attr("data-testid", "member-leave-form"), OnSubmit(confirmLeaving),
				Select(css.Class("field"), Attr("id", "member-reassign"), Attr("aria-label", uistate.T("members.reassignTitle")), OnChange(onHeir), opts),
				Button(css.Class("btn btn-primary"), Type("submit"), uistate.T("members.moveAndDelete")),
				Button(css.Class("btn"), Type("button"), OnClick(cancelLeaving), uistate.T("action.cancel")),
			),
		)
	}

	roster := householdProblem("members-roster-unavailable", readProblem)
	if page != nil {
		if len(page.People) == 0 {
			roster = ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("members.empty"), CTALabel: uistate.T("members.addFirst"), AddTarget: "member"})
		} else {
			records := map[string]domain.Member{}
			for _, m := range app.Members() {
				records[m.ID] = m
			}
			defs := app.CustomFieldDefsFor("member")
			nothing := fmtMoney(money.Zero(page.Worth.Amount.Currency))
			roster = hhRowsList(MapKeyed(page.People, func(p household.Person) any { return p.ID }, func(p household.Person) ui.Node {
				return ui.CreateElement(MemberRow, memberRowProps{
					Person: p, Color: records[p.ID].Color, NoSpending: nothing, CanManage: page.CanManage, CanEdit: page.CanEdit,
					CustomLine: customSummary(defs, records[p.ID].Custom), PIN: memberPINState(p.ID),
					OnDelete: deleteMember, OnSetDefault: setDefault, OnView: viewTransactions,
				})
			}))
		}
	}

	return Fragment(
		leavingPanel,
		householdProblem("members-problem", errMsg.Get()),
		P(css.Class("muted"), uistate.T("members.desc")),
		// #66: plain-English roles + ownership explainer (collapsed by default).
		ui.CreateElement(membersRolesExplainer, struct{}{}),
		roster,
		If(page != nil && page.CanManage, Div(css.Class(tw.Mt2),
			Button(css.Class("btn"), Type("button"), OnClick(onAddMember), uistate.T("members.add")),
		)),
		// #66: read-only departure preview — what a person has, before any delete.
		ui.CreateElement(membersLeavePreview, struct{}{}),
		P(css.Class("muted", tw.FontXS, tw.Mt2), Attr("data-testid", "members-single-device-note"), uistate.T("members.singleDeviceNote")),
	)
}

// memberAvatar is a colored initial avatar (the member's first letter on a
// disc tinted with their color), for scannability and a touch of personality (C62).
// Decorative — the member name follows as text — so it's aria-hidden. Inline-styled
// base look (size is overridden by the roster's .hh-person rules); falls back to
// the accent when no color is set.
func memberAvatar(name, color string) ui.Node {
	initial := "?"
	if t := strings.TrimSpace(name); t != "" {
		initial = strings.ToUpper(string([]rune(t)[0]))
	}
	// Pick the initial's color for contrast: white hard-coded on any member color failed on
	// light fills (white on green-400 = 1.74:1, on pink-400 = 2.65:1). readableTextOn flips to
	// dark text on light avatars. No-color members get a branded accent disc (white always passes).
	bg, text := color, "#ffffff"
	if strings.TrimSpace(bg) == "" {
		bg = "var(--accent)"
	} else if strings.HasPrefix(strings.TrimSpace(bg), "#") {
		text = readableTextOn(bg)
	}
	return Span(css.Class("member-avatar"), Attr("aria-hidden", "true"),
		Style(map[string]string{
			"display": "inline-flex", "align-items": "center", "justify-content": "center",
			"width": "1.5rem", "height": "1.5rem", "border-radius": "var(--radius-pill)",
			"background": bg, "color": text, "font-weight": "var(--font-weight-semibold)",
			"vertical-align": "middle", "flex-shrink": "0",
		}),
		initial,
	)
}

// readableTextOn returns "#1c1c1e" or "#ffffff" — whichever has more contrast against the
// given hex fill (WCAG relative-luminance threshold ~0.179) — so a colored avatar/badge
// initial stays legible on any user-chosen color. Unparseable input falls back to white.
func readableTextOn(hex string) string {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return "#ffffff"
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return "#ffffff"
	}
	chanLin := func(c uint64) float64 {
		s := float64(c) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	lum := 0.2126*chanLin((v>>16)&0xff) + 0.7152*chanLin((v>>8)&0xff) + 0.0722*chanLin(v&0xff)
	if lum > 0.179 {
		return "#1c1c1e"
	}
	return "#ffffff"
}

// memberDateStyleOptions are the per-member date-style choices: a leading
// "Inherit" (empty value = use the household default) then the concrete styles.
func memberDateStyleOptions() []uiw.SelectOption {
	return []uiw.SelectOption{
		{Value: "", Label: uistate.T("members.prefInherit")},
		{Value: string(prefs.DateISO), Label: "2006-01-02"},
		{Value: string(prefs.DateUS), Label: "01/02/2006"},
		{Value: string(prefs.DateEU), Label: "02/01/2006"},
		{Value: string(prefs.DateLong), Label: uistate.T("members.dateLongSample")},
	}
}

// memberRoleOptions returns the three role choices — owner / admin / viewer —
// labelled via memberrole.Label so the select matches the canonical display names.
func memberRoleOptions() []uiw.SelectOption {
	return []uiw.SelectOption{
		{Value: string(domain.RoleOwner), Label: memberrole.Label(domain.RoleOwner)},
		{Value: string(domain.RoleAdmin), Label: memberrole.Label(domain.RoleAdmin)},
		{Value: string(domain.RoleViewer), Label: memberrole.Label(domain.RoleViewer)},
	}
}

type memberRowProps struct {
	Person household.Person
	Color  string
	// NoSpending is what to show when nothing was spent this month.
	NoSpending         string
	CanManage, CanEdit bool
	// CustomLine is the pre-built "Label: value · …" summary of the member's
	// custom-field values.
	CustomLine   string
	OnDelete     func(string)
	OnSetDefault func(string)
	OnView       func(string)
	// PIN says whether a PIN is set on this device and may be changed.
	PIN pinState
}

// MemberRow is one person's ledger row: the oversized avatar + name + role
// chips on the left, the worth/spent figure column on the right, and the
// actions behind an Edit button plus a ⋯ menu (transactions, default, PIN,
// delete). Edit and PIN set/change open the shell-root flip modal
// (MemberEditHost).
func MemberRow(props memberRowProps) ui.Node {
	m := props.Person
	color := props.Color
	if color == "" {
		color = "#7c83ff"
	}

	del := ui.UseEvent(Prevent(func() { props.OnDelete(m.ID) }))
	mkDefault := ui.UseEvent(Prevent(func() { props.OnSetDefault(m.ID) }))
	view := ui.UseEvent(Prevent(func() { props.OnView(m.ID) }))
	// Edit and PIN set/change open the shell-root flip modal (MemberEditHost) —
	// an inline row form sat under transformed tile ancestors (see BudgetEditHost).
	startEdit := ui.UseEvent(Prevent(func() {
		uistate.SetMemberEdit(uistate.MemberEdit{ID: m.ID, Mode: uistate.MemberEditModeEdit})
	}))
	onShowPINForm := ui.UseEvent(Prevent(func() {
		uistate.SetMemberEdit(uistate.MemberEdit{ID: m.ID, Mode: uistate.MemberEditModePIN})
	}))

	// C276: show the member's real role (Owner/Admin/Viewer) as a chip,
	// with the "default" quick-add-seed chip kept separately and visually distinct.
	roleLabel := memberrole.Label(m.Role)

	// The ⋯ overflow menu: transactions, make-default, PIN management, delete.
	menuItem := func(testID, label string, on ui.Handler, extra ...any) ui.Node {
		return WithKey(ui.CreateElement(memberMenuAction, memberMenuActionProps{TestID: testID, Label: label, OnClick: on, Extra: extra}), testID)
	}
	items := []ui.Node{
		menuItem("member-view-"+m.ID, uistate.T("nav.transactions"), view, Title(uistate.T("members.viewTitle"))),
	}
	if !m.Default && props.CanEdit {
		items = append(items, menuItem("member-make-default-"+m.ID, uistate.T("members.makeDefault"), mkDefault, Title(uistate.T("members.makeDefaultTitle"))))
	}
	switch {
	case !props.PIN.CanSet:
	case props.PIN.Has:
		items = append(items, menuItem("member-change-pin-"+m.ID, uistate.T("profileSwitch.changePIN"), onShowPINForm))
	default:
		items = append(items, menuItem("member-set-pin-"+m.ID, uistate.T("profileSwitch.setPIN"), onShowPINForm))
	}
	if props.CanManage {
		items = append(items, menuItem("member-delete-"+m.ID, uistate.T("members.deleteTitle"), del,
			Attr("aria-label", uistate.T("members.deleteTitle"))))
	}

	chips := []any{css.Class("hh-person-chips"),
		Span(css.Class("badge"), Attr("data-testid", "member-role-badge-"+m.ID), roleLabel),
	}
	if m.Default {
		chips = append(chips, Span(css.Class("badge badge-muted"), Attr("data-testid", "member-default-chip-"+m.ID), uistate.T("members.defaultBadge")))
	}
	if props.PIN.Has {
		chips = append(chips, Span(css.Class("badge badge-muted"), uistate.T("members.pinBadge")))
	}

	return Div(css.Class("row hh-person"), Attr("data-testid", "member-row-"+m.ID),
		Div(css.Class("hh-person-main"),
			Div(css.Class("hh-person-id"),
				memberAvatar(m.Name, color),
				Div(
					Div(css.Class("hh-person-name", tw.FontDisplay), m.Name),
					Div(chips...),
				),
			),
			Div(css.Class("hh-person-figures"),
				Span(ClassStr("hh-person-worth amount "+accentFor(m.Worth.Amount)), Attr("data-testid", "member-worth-"+m.ID), householdFigure(m.Worth)),
				Span(css.Class("hh-person-sub"), Attr("data-testid", "member-spent-"+m.ID), uistate.T("members.spentSub", householdFlow(m.Month.Spent, props.NoSpending))),
			),
			Div(css.Class("hh-person-actions"),
				If(props.CanManage, Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"), Title(uistate.T("members.editTitle")), OnClick(startEdit), uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("action.edit")))),
				uiw.KebabMenu(uiw.KebabMenuProps{
					ID:           "member-menu-" + m.ID,
					AriaLabel:    uistate.T("members.menuAria"),
					ToggleTestID: "member-menu-btn-" + m.ID,
					Items:        items,
				}),
			),
		),
		If(props.CustomLine != "", Div(css.Class("hh-person-custom"), props.CustomLine)),
	)
}

// Each optional action owns its handler hook and stable key, so changing the
// default member or PIN state cannot shift another menu action's hook identity.
type memberMenuActionProps struct {
	TestID, Label string
	OnClick       ui.Handler
	Extra         []any
}

func memberMenuAction(props memberMenuActionProps) ui.Node {
	args := []any{css.Class("add-item"), Type("button"), Attr("role", "menuitem"), Attr("data-testid", props.TestID), OnClick(props.OnClick)}
	args = append(args, props.Extra...)
	args = append(args, props.Label)
	return Button(args...)
}

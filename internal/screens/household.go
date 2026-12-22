// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// householdHubProps is intentionally empty; HouseholdHub owns all its state via
// hooks and does not need call-site configuration.
type householdHubProps struct{}

// HouseholdHub is the tabbed /household screen: a hero tile with the household's net worth, a toolbar
// tile with the three views, and the view that was chosen.
//
//   - Members: who is in the household, with their roles and PINs
//   - Split: shared costs and who owes whom
//   - By person: worth, spending and income of each person
//
// Everything it shows comes from the household area of the kernel. Each panel is mounted via
// ui.CreateElement so its hooks run in an isolated component context.
func HouseholdHub(props householdHubProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	// The revision also threads into the panel props: empty-struct props never
	// re-render a memoized child, so a modal save would leave the roster stale.
	rev := uistate.UseDataRevision().Get()
	tab := ui.UseState("members")
	page, problem := readHousehold(app)

	seg := uiw.Segmented(uiw.SegmentedProps{
		Label:    uistate.T("household.tabAriaLabel"),
		Selected: tab.Get(),
		OnSelect: func(v string) { tab.Set(v) },
		Options: []uiw.SegOption{
			{Value: "members", Label: uistate.T("household.tabMembers"), TestID: "hh-tab-members"},
			{Value: "split", Label: uistate.T("household.tabSplit"), TestID: "hh-tab-split"},
			{Value: "byperson", Label: uistate.T("household.tabByPerson"), TestID: "hh-tab-byperson"},
		},
	})
	toolbar := rptTile("hh-toolbar", "1 / span 4", Div(css.Class("filter-strip"),
		Div(css.Class("filter-strip-controls"), seg)))

	language := string(uistate.ActiveLanguage())
	// All three are made in every render, so that each one is mounted and unmounted as a whole.
	membersSection := ui.CreateElement(householdMembersPanel, householdPanelProps{Rev: rev, Page: page, Problem: problem, Language: language})
	splitSection := ui.CreateElement(Split)
	byPersonSection := ui.CreateElement(householdByPersonPanel, householdPanelProps{Rev: rev, Page: page, Problem: problem, Language: language})
	body := membersSection
	switch tab.Get() {
	case "split":
		body = splitSection
	case "byperson":
		body = byPersonSection
	}
	return Div(css.Class("bento bento-house"), householdHero(page, problem), toolbar, rptTile("hh-body", "1 / span 4", body))
}

// householdHero shows the household's one number.
func householdHero(page *household.Page, problem string) ui.Node {
	body := householdProblem("hh-unavailable", problem)
	if page != nil {
		people := uistate.T("household.peopleN", len(page.People))
		if len(page.People) == 1 {
			people = uistate.T("household.peopleOne")
		}
		chips := []ui.Node{rptChip(uistate.T("household.chipPeople"), fmt.Sprintf("%d", len(page.People)), "")}
		if !page.Shared.Amount.IsZero() || len(page.Shared.Missing) > 0 {
			chips = append(chips, rptChip(uistate.T("household.chipShared"), householdFigure(page.Shared), rptToneCls(accentFor(page.Shared.Amount))))
		}
		body = Fragment(
			P(css.Class("rpt-hero-eyebrow", tw.TextDim), people+" · "+uistate.T("household.baseSuffix", page.Worth.Amount.Currency)),
			Div(css.Class("rpt-hero-main"),
				Div(
					Div(css.Class("rpt-hero-label", tw.TextDim), uistate.T("household.heroLabel")),
					Div(ClassStr("rpt-hero-value "+tw.Fold(tw.FontDisplay)+rptToneCls(accentFor(page.Worth.Amount))), Attr("data-countup", ""), Attr("data-testid", "hh-worth-total"), householdFigure(page.Worth)),
				),
			),
			Div(css.Class("debt-chips"), chips),
		)
	}
	return rptTile("hh-hero", "1 / span 4", rptSection("", uistate.T("household.heroTitle"), nil,
		Div(css.Class("rpt-hero"), Attr("id", "sec-hh-hero"), body)))
}

// Household is the screen entry-point for the /household route. It wraps
// HouseholdHub in a ui.CreateElement call so the hub's hooks run isolated from
// the router shell.
func Household() ui.Node {
	return ui.CreateElement(HouseholdHub, householdHubProps{})
}

type householdPanelProps struct {
	Rev      int // shared data revision: re-renders after a modal saved
	Page     *household.Page
	Problem  string
	Language string
}

func householdMembersPanel(props householdPanelProps) ui.Node {
	return rptSection("sec-people", uistate.T("household.rosterTitle"), nil, membersBody(props.Page, props.Problem))
}

// hhRowsList wraps pre-built row nodes in the canonical .rows list container —
// the single literal shared by the household surface (rows-container ratchet).
func hhRowsList(rows any) ui.Node {
	return Div(css.Class("rows"), rows)
}

func householdByPersonPanel(props householdPanelProps) ui.Node {
	if props.Page == nil {
		return householdProblem("hh-by-person-unavailable", props.Problem)
	}
	if len(props.Page.People) == 0 {
		return ui.CreateElement(EmptyStateCTA, emptyCTAProps{
			Message:   uistate.T("household.byPersonEmpty"),
			CTALabel:  uistate.T("members.addFirst"),
			AddTarget: "member",
		})
	}
	return Div(byPersonSections(props.Page)...)
}

// byPersonSections builds the three sections about worth, spending and income. The hub's By person
// tab and the standalone /members route show them.
func byPersonSections(page *household.Page) []any {
	type figure struct {
		id, label string
		total     kernel.Total
	}
	var worth, spent, income []figure
	add := func(list *[]figure, kind, id, label string, total *kernel.Total) {
		if total != nil {
			*list = append(*list, figure{kind + "/" + id, label, *total})
		}
	}
	for _, person := range page.People {
		add(&worth, "worth", person.ID, person.Name, &person.Worth)
		add(&spent, "spend", person.ID, person.Name, person.Month.Spent)
		add(&income, "income", person.ID, person.Name, person.Month.Income)
	}
	if !page.Shared.Amount.IsZero() || len(page.Shared.Missing) > 0 {
		add(&worth, "worth", "shared", uistate.T("owner.group"), &page.Shared)
	}
	if rest := page.Unassigned; rest != nil {
		add(&spent, "spend", "nobody", uistate.T("household.nobodySet"), rest.Flow.Spent)
		add(&income, "income", "nobody", uistate.T("household.nobodySet"), rest.Flow.Income)
	}
	section := func(id, title, take string, figures []figure) ui.Node {
		return rptSection(id, uistate.T(title), nil, Fragment(
			P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), uistate.T(take)),
			hhRowsList(MapKeyed(figures, func(f figure) any { return f.id }, func(f figure) ui.Node {
				return Div(css.Class("row"), Attr("data-testid", "hh-row-"+f.id),
					Div(css.Class("row-main"), Span(css.Class("row-desc"), f.label)),
					Span(css.Class("amount"), Attr("data-testid", "hh-amount-"+f.id), householdFigure(f.total)))
			})),
		))
	}
	sections := []any{section("sec-worth-by-person", "members.netWorthTitle", "members.netWorthTake", worth)}
	if len(spent) > 0 {
		sections = append(sections, section("sec-spend-by-person", "members.spendTitle", "members.spendTake", spent))
	}
	if len(income) > 0 {
		sections = append(sections, section("sec-income-by-person", "members.incomeSplitTitle", "members.incomeTake", income))
	}
	return sections
}

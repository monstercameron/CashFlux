// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package plans_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/pages/plans"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// area answers the three questions of the page.
type area struct {
	settings.API
	plan    settings.Plan
	planErr error
	// can is nil when this version of the app has AI and sync.
	can error
}

func (a area) Plan(context.Context) (settings.Plan, error) { return a.plan, a.planErr }

func (a area) Service(context.Context) (settings.Service, error) {
	return settings.Service{CanReach: a.can == nil}, a.can
}

func (a area) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, a.can
}

var (
	today   = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	until   = time.Date(2027, 3, 3, 0, 0, 0, 0, time.UTC)
	notHere = &kernel.InvalidError{Problems: []kernel.Problem{{Code: settings.ProblemNotHere}}}
)

// closed stands where the prices of Cloud would be.
const closed = "CashFlux Cloud is not open for subscriptions yet."

// open shows the page once the comparison is there: as a table, or as cards on a phone.
func open(t *testing.T, api settings.API, phone bool) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, phone)
	build := plans.Page(api)
	s := webuitest.New(t).Open(t, "/plans", "/plans", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, plans.Copy)
	s.WaitFor("the comparison", func() bool { return strings.Contains(s.Text(), "Full budgeting, goals, and reports") })
	return s
}

func says(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(s.Text(), text) {
			t.Errorf("the page does not say %q", text)
		}
	}
}

func silent(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(strings.ToLower(s.Text()), strings.ToLower(text)) {
			t.Errorf("the page says %q", text)
		}
	}
}

// Without the settings area the page still says what is free, and nothing that this version of the
// app cannot do.
func TestWithoutTheKernel(t *testing.T) {
	for _, phone := range []bool{false, true} {
		s := open(t, nil, phone)
		if s.Title() != "Plans" {
			t.Errorf("title %q", s.Title())
		}
		says(t, s, "CashFlux costs $0 on this device, forever.", closed, "$0, forever")
		silent(t, s, "$34.99", "$3.99", "your plan", "OpenAI", "self-host", "a server of your own")
		if links := s.QueryAll("main a, button"); len(links) > 0 {
			t.Errorf("%d ways lead somewhere, but there is nothing to set up", len(links))
		}
	}
}

func TestTableOrCards(t *testing.T) {
	wide := open(t, area{}, false)
	if tables, heads := len(wide.QueryAll("table")), len(wide.QueryAll("th[scope=row]")); tables != 1 || heads != 8 {
		t.Errorf("%d tables with %d named lines", tables, heads)
	}
	phone := open(t, area{}, true)
	if tables, terms := len(phone.QueryAll("table")), len(phone.QueryAll("dt")); tables != 0 || terms != 16 {
		t.Errorf("a phone has %d tables and %d lines on its cards", tables, terms)
	}
}

func TestWhatThisVersionCanDo(t *testing.T) {
	s := open(t, area{}, false)
	says(t, s, "AI with your own OpenAI key", "With a server of your own", "Sync without Cloud")
	if link := s.Find("link", "Set up sync"); link == nil {
		t.Error("no way to set up sync")
	} else if href, _ := link.Attr("href"); href != "/settings?view=cloud" {
		t.Errorf("sync is set up at %q", href)
	}
	silent(t, open(t, area{can: notHere}, false), "OpenAI", "a server of your own", "Set up sync")
}

// Whether somebody has a plan is what the kernel says, never a guess.
func TestOwnPlan(t *testing.T) {
	plan := func(state settings.PlanState) settings.Plan {
		return settings.Plan{State: state, Today: today, Until: until, Reachable: true}
	}
	ends, undated, old := plan(settings.PlanPaid), plan(settings.PlanTrial), plan(settings.PlanPaid)
	ends.Ends = true
	undated.Until = time.Time{}
	old.Reachable, old.Checked = false, today
	const free, cloud = "Free, your plan", "Cloud, your plan"
	for name, c := range map[string]struct {
		area  area
		yours string
		says  []string
	}{
		"none":        {area{plan: plan(settings.PlanNone)}, free, []string{"CashFlux costs $0 on this device, forever. " + closed}},
		"trial":       {area{plan: plan(settings.PlanTrial)}, cloud, []string{"You are trying Cloud until Mar 3, 2027."}},
		"trial, when": {area{plan: undated}, cloud, []string{"You are trying Cloud."}},
		"paid":        {area{plan: plan(settings.PlanPaid)}, cloud, []string{"You have Cloud, paid until Mar 3, 2027."}},
		"cancelled":   {area{plan: ends}, cloud, []string{"You have Cloud until Mar 3, 2027. After that you are back on the free plan."}},
		"late":        {area{plan: plan(settings.PlanLate)}, cloud, []string{"You have Cloud. The last payment did not go through. Your data stays on this device."}},
		"old answer":  {area{plan: old}, cloud, []string{"Checked today. The server cannot be reached right now."}},
		"ended":       {area{plan: plan(settings.PlanEnded)}, free, []string{"Your Cloud subscription has ended. Your data is still on this device. " + closed}},
		"own server":  {area{plan: plan(settings.PlanOwnServer)}, free, []string{"You sync with your own server, so there is nothing to pay."}},
		"unknown":     {area{plan: plan(settings.PlanUnknown)}, "", []string{"Your own plan could not be checked."}},
		"failed":      {area{planErr: errors.New("no answer")}, "", []string{"Your own plan could not be checked."}},
		"not here":    {area{planErr: notHere}, "", []string{"CashFlux costs $0 on this device, forever. " + closed}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, phone := range []bool{false, true} {
				s := open(t, c.area, phone)
				answer := strings.Join(strings.Fields(s.QueryAll("[data-answer]")[0].Text()), " ")
				for _, text := range c.says {
					if !strings.Contains(strings.ReplaceAll(answer, " ", ""), strings.ReplaceAll(text, " ", "")) {
						t.Errorf("the answer is %q, without %q", answer, text)
					}
				}
				for _, mark := range []string{free, cloud} {
					if got := strings.Contains(s.Text(), mark); got != (mark == c.yours) {
						t.Errorf("%q is on the page: %v", mark, got)
					}
				}
			}
		})
	}
}

// A price stands on the page only when the kernel says that somebody can subscribe, whatever plan the
// person has. Whoever has Cloud reads about that and not that it is closed.
func TestPricesOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	prices := []string{"$34.99/year", "or $3.99/month, billed monthly"}
	def := cloudoffer.Current()
	for _, state := range []settings.PlanState{settings.PlanNone, settings.PlanTrial, settings.PlanPaid, settings.PlanLate, settings.PlanEnded, settings.PlanOwnServer, settings.PlanUnknown} {
		for _, can := range []bool{false, true} {
			for _, phone := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, can subscribe %v, phone %v", cmp.Or(string(state), "none"), can, phone), func(t *testing.T) {
					var offer cloudoffer.Offer
					if can {
						offer = def
					}
					s := open(t, area{plan: settings.Plan{State: state, Today: today, Until: until, Reachable: true, CanSubscribe: can, Offer: offer}}, phone)
					has := state == settings.PlanTrial || state == settings.PlanPaid || state == settings.PlanLate
					if can {
						says(t, s, prices...)
					} else {
						silent(t, s, prices...)
					}
					if got := strings.Contains(s.Text(), closed); got != (!can && !has) {
						t.Errorf("the page says that Cloud is closed: %v", got)
					}
					if got := strings.Contains(s.Text(), "Cloud, your plan"); got != has {
						t.Errorf("the page names Cloud as the person's plan: %v", got)
					}
					for _, cell := range append(s.QueryAll("td"), s.QueryAll("dd")...) {
						if strings.TrimSpace(cell.Text()) == "" {
							t.Error("the comparison has an empty place")
						}
					}
				})
			}
		}
	}
}

// Until #636 to #640 are settled Cloud cannot be bought, has no trial and does less than the old
// page said.
func TestPromisesOnlyWhatIsThere(t *testing.T) {
	s := open(t, area{}, false)
	if len(s.QueryAll("button")) > 0 {
		t.Error("the page has a button, but there is nothing to buy")
	}
	silent(t, s, "trial", "backup", "bundled", "cancel anytime", "end-to-end")
}

// What a plan includes is a promise too, so no line of the wording may go missing on the page (#492).
func TestEveryMessageIsShown(t *testing.T) {
	var shown strings.Builder
	see := func(a settings.API) {
		s := open(t, a, false)
		shown.WriteString(s.Title() + "\n" + s.Text() + "\n")
		for _, named := range s.QueryAll("[aria-label]") {
			label, _ := named.Attr("aria-label")
			shown.WriteString(label + "\n")
		}
	}
	see(nil)
	for _, state := range []settings.PlanState{settings.PlanNone, settings.PlanTrial, settings.PlanPaid, settings.PlanLate, settings.PlanEnded, settings.PlanOwnServer, settings.PlanUnknown} {
		see(area{plan: settings.Plan{State: state, Today: today, Until: until, Checked: today}})
		see(area{plan: settings.Plan{State: state, Today: today}})
	}
	see(area{plan: settings.Plan{State: settings.PlanPaid, Today: today, Until: until, Ends: true}})
	see(area{plan: settings.Plan{Today: today, CanSubscribe: true, Offer: cloudoffer.Current()}})
	values := regexp.MustCompile(`\{[^}]*\}`)
	for key, message := range plans.Copy.Messages {
		for _, part := range values.Split(message, -1) {
			if !strings.Contains(shown.String(), strings.TrimSpace(part)) {
				t.Errorf("%s is not on the page: %q", key, part)
			}
		}
	}
}

// TestEveryPromiseIsKept maps every message on the Plans page to the code, route,
// or server capability that keeps it, and verifies unbuilt server features stay
// off the page (#640).
func TestEveryPromiseIsKept(t *testing.T) {
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return string(data)
	}
	type keeper struct{ file, marker string }
	kept := map[string][]keeper{
		"web.plans.cloud.closed": {{file: "internal/webui/pages/plans/facts.go", marker: "if !plan.CanSubscribe"}},
		"web.plans.title":        {{file: "internal/webui/pages/plans/page.go", marker: `kit.Msg("web.plans.title")`}},
		"web.plans.answer":       {{file: "internal/webui/pages/plans/facts.go", marker: "money.Zero("}},
		"web.plans.trial":        {{file: "internal/websync/sync.go", marker: "settings.PlanTrial"}},
		"web.plans.trial.until":  {{file: "internal/websync/sync.go", marker: "settings.PlanTrial"}},
		"web.plans.has":          {{file: "internal/websync/sync.go", marker: "settings.PlanPaid"}},
		"web.plans.has.until":    {{file: "internal/websync/sync.go", marker: "settings.PlanPaid"}},
		"web.plans.ends":         {{file: "internal/websync/sync.go", marker: "out.Ends = true"}},
		"web.plans.then":         {{file: "internal/webui/pages/plans/facts.go", marker: "case plan.Ends && !plan.Until.IsZero():"}},
		"web.plans.late":         {{file: "internal/websync/sync.go", marker: "settings.PlanLate"}},
		"web.plans.ended":        {{file: "internal/websync/sync.go", marker: "settings.PlanEnded"}},
		"web.plans.ownServer":    {{file: "internal/websync/sync.go", marker: "settings.PlanOwnServer"}},
		"web.plans.unknown":      {{file: "internal/websync/sync.go", marker: "settings.PlanUnknown"}},
		"web.plans.checked":      {{file: "internal/webui/pages/plans/facts.go", marker: "!plan.Reachable && !plan.Checked.IsZero()"}},
		"web.plans.compare":      {{file: "internal/webui/pages/plans/page.go", marker: `kit.Msg("web.plans.compare")`}},
		"web.plans.what":         {{file: "internal/webui/pages/plans/page.go", marker: `kit.Msg("web.plans.what")`}},
		"web.plans.free":         {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.free"`}},
		"web.plans.free.yours":   {{file: "internal/webui/pages/plans/facts.go", marker: "func (f facts) onFree()"}},
		"web.plans.cloud":        {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.cloud"`}},
		"web.plans.cloud.yours":  {{file: "internal/webui/pages/plans/facts.go", marker: "func (f facts) onCloud()"}},
		"web.plans.included":     {{file: "internal/webui/pages/plans/page.go", marker: `kit.Msg("web.plans.included")`}},
		"web.plans.price":        {{file: "internal/webui/pages/plans/page.go", marker: `kit.Msg("web.plans.price")`}},
		"web.plans.price.free":   {{file: "internal/webui/pages/plans/page.go", marker: "money.Zero(freeCurrency)"}},
		"web.plans.price.year": {
			{file: "internal/webui/pages/plans/page.go", marker: "now.plan.CanSubscribe && offer.Valid()"},
			{file: "internal/server/config.go", marker: "EffectiveCloudOffer()"},
			{file: "internal/cloudoffer/offer.go", marker: "Year:"},
		},
		"web.plans.price.month": {
			{file: "internal/webui/pages/plans/page.go", marker: "now.plan.CanSubscribe && offer.Valid()"},
			{file: "internal/server/config.go", marker: "EffectiveCloudOffer()"},
			{file: "internal/cloudoffer/offer.go", marker: "Month:"},
		},
		"web.plans.budgets": {
			{file: "internal/webui/pages.go", marker: `"/budgets"`},
			{file: "internal/webui/pages.go", marker: `"/goals"`},
			{file: "internal/webui/pages.go", marker: `"/reports"`},
		},
		"web.plans.planning": {
			{file: "internal/webui/pages.go", marker: `"/planning"`},
			{file: "internal/webui/pages.go", marker: `"/debt"`},
			{file: "internal/webui/pages.go", marker: `"/insights"`},
		},
		"web.plans.ai":            {{file: "internal/webui/pages/plans/facts.go", marker: "out.ai = err == nil && service.CanReach"}},
		"web.plans.data":          {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.data"`}},
		"web.plans.data.free":     {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.data.free"`}},
		"web.plans.data.cloud":    {{file: "internal/server/sync_grpc.go", marker: "errWorkspaceEncryptionDowngrade"}},
		"web.plans.files":         {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.files"`}},
		"web.plans.files.free":    {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.files.free"`}},
		"web.plans.files.cloud":   {{file: "internal/appstate/ownchanges.go", marker: "clean = withoutContents"}},
		"web.plans.account":       {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.account"`}},
		"web.plans.account.free":  {{file: "internal/webui/pages/plans/page.go", marker: `"web.plans.account.free"`}},
		"web.plans.account.cloud": {{file: "internal/server/sync_grpc.go", marker: "syncUser("}},
		"web.plans.sync":          {{file: "internal/server/sync_grpc.go", marker: "RegisterSyncServiceServer"}},
		"web.plans.sync.own":      {{file: "internal/webui/pages/plans/facts.go", marker: "out.sync = err == nil"}},
		"web.plans.sync.no":       {{file: "internal/webui/pages/plans/page.go", marker: `sync := "web.plans.sync.no"`}},
		"web.plans.selfHost":      {{file: "internal/webui/pages/plans/page.go", marker: "now.sync"}},
		"web.plans.selfHost.text": {{file: "cmd/cashflux-server/main.go", marker: "func main("}},
		"web.plans.selfHost.link": {{file: "internal/webui/pages/plans/page.go", marker: `Href: "/settings?view=cloud"`}},
	}
	for key := range plans.Copy.Messages {
		checks, ok := kept[key]
		if !ok {
			t.Errorf("message %s has no keeper in TestEveryPromiseIsKept", key)
			continue
		}
		for _, k := range checks {
			if !strings.Contains(read(k.file), k.marker) {
				t.Errorf("%s lost its keeper %q in %s", key, k.marker, k.file)
			}
		}
	}
	for key := range kept {
		if _, ok := plans.Copy.Messages[key]; !ok {
			t.Errorf("keeper entry %s no longer exists in plans.Copy", key)
		}
	}
	aiSrc := read("internal/server/ai.go")
	if !strings.Contains(aiSrc, "GetAIKey(") || !strings.Contains(aiSrc, `"openai key is not configured"`) {
		t.Error("internal/server/ai.go changed AI key handling; re-check Plans AI copy (#640)")
	}
	for _, file := range []string{"internal/server/http.go", "internal/server/sync_grpc.go", "internal/server/sync.go"} {
		if strings.Contains(read(file), "SnapshotHistory(") {
			t.Errorf("%s now calls SnapshotHistory(; re-check Plans backup copy (#640)", file)
		}
	}
}

func TestPricesComeOnlyFromServerOffer(t *testing.T) {
	// CanSubscribe without a valid offer must not show hardcoded prices.
	noOffer := open(t, area{plan: settings.Plan{Today: today, CanSubscribe: true}}, false)
	says(t, noOffer, closed)
	silent(t, noOffer, "$34.99", "$3.99")

	// A custom server offer is shown verbatim without leaking defaults.
	custom := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 30}
	s := open(t, area{plan: settings.Plan{Today: today, CanSubscribe: true, Offer: custom}}, false)
	says(t, s, "$49.99/year", "or $5.99/month, billed monthly")
	silent(t, s, "$34.99", "$3.99", closed)
}

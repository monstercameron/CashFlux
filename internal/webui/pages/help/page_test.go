// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package help_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/help"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// answers are the ones of the kernel for an empty household.
func answers(t *testing.T) help.API { return help.New(kerneltest.New(t).Kernel) }

// area has other first steps, or one that cannot be read.
type area struct {
	help.API
	page   help.Page
	broken *atomic.Bool
}

func (a area) Page(context.Context) (help.Page, error) {
	if a.broken != nil && a.broken.Load() {
		return help.Page{}, errors.New("no storage")
	}
	return a.page, nil
}

// steps are the first four, of which the given ones are done.
func steps(done ...help.StepID) help.Page {
	p := help.Page{Taken: len(done)}
	for _, id := range []help.StepID{help.StepAccount, help.StepTransaction, help.StepBudget, help.StepGoal} {
		step := help.Step{ID: id}
		for _, d := range done {
			step.Done = step.Done || d == id
		}
		if !step.Done && p.Next == "" {
			p.Next = id
		}
		p.Steps = append(p.Steps, step)
	}
	return p
}

// open opens the page in a wide window, and onPhone in a narrow one without a keyboard.
func open(t *testing.T, api help.API, address string) *webuitest.Screen {
	t.Helper()
	return openAt(t, false, api, address)
}

func onPhone(t *testing.T, api help.API, address string) *webuitest.Screen {
	t.Helper()
	return openAt(t, true, api, address)
}

func openAt(t *testing.T, phone bool, api help.API, address string) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, phone)
	window.SetMediaQuery("(any-pointer: fine)", !phone)
	draw := page.Page(api)
	return webuitest.New(t).Open(t, "/help", address, func(ctx context.Context, rc *router.Context) h.Node {
		return draw(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

// ask presses a question. By its name it is not found, because testkit counts the hidden arrow as part
// of it: monstercameron/GoWebFrameWerks#220.
func ask(t *testing.T, s *webuitest.Screen, question string) {
	t.Helper()
	for _, button := range s.QueryAll("button") {
		if strings.HasPrefix(button.Text(), question) {
			s.User.Click(button)
			return
		}
	}
	t.Fatalf("no question %q in %s", question, s.Text())
}

func TestAnswer(t *testing.T) {
	hidden := steps(help.StepAccount)
	hidden.Hidden = true
	for name, c := range map[string]struct {
		page help.Page
		says string
	}{
		"nothing done": {steps(), "Add an account to see what you can spend."},
		"one done":     {steps(help.StepAccount), "1 of 4 steps is done. Next, add a transaction."},
		"two done":     {steps(help.StepAccount, help.StepTransaction), "2 of 4 steps are done. Next, set a budget."},
		"one missing":  {steps(help.StepAccount, help.StepTransaction, help.StepBudget), "3 of 4 steps are done. Next, set a goal."},
		"all done":     {help.Page{}, "What do you need help with?"},
		"put away":     {hidden, "What do you need help with?"},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, area{API: answers(t), page: c.page}, "/help")
			s.WaitFor("the answer", has(s, c.says))
			if c.says == "What do you need help with?" && (has(s, "steps are done")() || has(s, "step is done")()) {
				t.Errorf("the page still counts: %s", s.Text())
			}
		})
	}
}

func TestSlashShortcutRespectsPreference(t *testing.T) {
	draw := page.Page(answers(t))
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, false)
	window.SetMediaQuery("(any-pointer: fine)", true)
	s := webuitest.New(t).Open(t, "/help", "/help", func(ctx context.Context, rc *router.Context) h.Node {
		design.SetSingleKeysEnabled(ctx, false)
		return draw(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("search field", func() bool { return len(s.QueryAll("#search")) == 1 })
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "/"})
	s.Flush()
	if s.FocusedID() == "search" {
		t.Fatal("expected / shortcut to be ignored when single-key shortcuts are disabled")
	}
}

// The search comes first, then the first steps that are open, then the topics.
func TestOrderOnAPhone(t *testing.T) {
	s := onPhone(t, area{API: answers(t), page: steps(help.StepAccount)}, "/help")
	s.WaitFor("the steps", has(s, "First steps"))
	if got, _ := s.Find("link", "Set a budget").Attr("href"); got != "/budgets?open=new" {
		t.Errorf("the step leads to %q", got)
	}
	if text := s.Text(); strings.Index(text, "First steps") > strings.Index(text, "Accounts and transactions") {
		t.Errorf("the topics come before the steps: %s", text)
	}
	if len(s.QueryAll("#search")) != 1 {
		t.Error("there is no search")
	}

	hidden := steps(help.StepAccount)
	hidden.Hidden = true
	s = onPhone(t, area{API: answers(t), page: hidden}, "/help")
	s.WaitFor("the topics", has(s, "What do you need help with?"))
	if has(s, "First steps")() {
		t.Error("the steps were put away and are there again")
	}
}

func TestTopicsAndBack(t *testing.T) {
	s := onPhone(t, answers(t), "/help")
	if has(s, "Keyboard")() {
		t.Error("a phone is told about keys")
	}
	s.Press("link", "Accounts and transactions")
	s.WaitFor("the questions", has(s, "The same payment is there twice."))
	s.Press("link", "Back to Help")
	s.WaitFor("the topics", has(s, "Report a problem"))

	s = open(t, answers(t), "/help")
	s.WaitFor("the first topic beside the others", has(s, "Where do I begin?"))
	s.Press("link", "Keyboard")
	s.WaitFor("the keys", has(s, "On a page with a month"))
}

// An answer that comes in with a movement while its part of the page is swapped can stay unseen for good
// (monstercameron/GoWebFrameWerks#238), so what is open from the start has to be there at once. The
// attribute belongs to the box that moves.
func TestAnswersAreSeenAfterATopic(t *testing.T) {
	atOnce := func(s *webuitest.Screen, when string) {
		t.Helper()
		if moving := s.QueryAll("[data-clipped]"); len(moving) > 0 {
			t.Errorf("%s, %d answers come in with a movement", when, len(moving))
		}
	}
	s := open(t, answers(t), "/help?open=where")
	s.WaitFor("the answer", has(s, "In this browser, on this device. It leaves the device only if"))
	atOnce(s, "with an address that names it")

	s = open(t, answers(t), "/help?view=money")
	s.User.Type(s.QueryAll("#search")[0], "reconcile")
	s.WaitFor("the single answer", has(s, "type what your bank says"))
	atOnce(s, "with one result")
}

func TestStepsStandInGettingStarted(t *testing.T) {
	hidden := steps(help.StepAccount)
	hidden.Hidden = true
	s := open(t, area{API: answers(t), page: hidden}, "/help?view=start")
	s.WaitFor("the steps, though put away on Home", has(s, "First steps"))
	if got, _ := s.Find("link", "Set a goal").Attr("href"); got != "/goals?open=new" {
		t.Errorf("the step leads to %q", got)
	}
	if len(s.QueryAll(`a[href="/accounts?open=new"]`)) > 0 {
		t.Error("a step that is done is offered again")
	}
}

// Whoever has archived every account can bring one back or add one.
func TestEveryAccountIsArchived(t *testing.T) {
	archived := steps(help.StepTransaction)
	archived.AllArchived = true
	s := open(t, area{API: answers(t), page: archived}, "/help?view=start")
	s.WaitFor("the sentence", has(s, "Every account is archived."))
	for name, address := range map[string]string{"Bring one back": "/accounts?archived=1", "Add an account": "/accounts?open=new"} {
		if got, _ := s.Find("link", name).Attr("href"); got != address {
			t.Errorf("%q leads to %q", name, got)
		}
	}
	if has(s, "Set up CashFlux")() {
		t.Error("a household with accounts is sent to Setup")
	}
}

func TestAQuestionHasAnAddress(t *testing.T) {
	s := open(t, answers(t), "/help?open=currency")
	s.WaitFor("the answer", has(s, "needs an exchange rate"))
	if got, _ := s.Find("link", "Exchange rates").Attr("href"); got != "/settings?view=currencies" {
		t.Errorf("the link leads to %q", got)
	}
	ask(t, s, "Why does a total leave something out?")
	s.WaitFor("the answer to close", lacks(s, "needs an exchange rate"))
	if !has(s, "The same payment is there twice.")() {
		t.Errorf("closing an answer left its topic: %s", s.Text())
	}
}

func TestSeveralAnswersStayOpen(t *testing.T) {
	s := open(t, answers(t), "/help?view=money&open=twice")
	s.WaitFor("the first answer", has(s, "Open it under Duplicates."))
	ask(t, s, "Why does a total leave something out?")
	s.WaitFor("the second answer", has(s, "needs an exchange rate"))
	if !has(s, "Open it under Duplicates.")() {
		t.Error("opening an answer closed another")
	}
}

func TestUnknownAddressShowsTheTopics(t *testing.T) {
	s := onPhone(t, answers(t), "/help?view=nothing&open=nothing")
	s.WaitFor("the topics", has(s, "Report a problem"))
}

func TestSearch(t *testing.T) {
	s := open(t, answers(t), "/help?q=passcode")
	s.WaitFor("the count", has(s, `for "passcode"`))
	s = open(t, answers(t), "/help?q=reconcile")
	s.WaitFor("a single answer, already open", has(s, "type what your bank says"))
	if !has(s, `1 answer for "reconcile"`)() || !has(s, "More: Accounts and transactions")() {
		t.Errorf("the count or the topic is missing: %s", s.Text())
	}
}

func TestTypingSearches(t *testing.T) {
	s := open(t, answers(t), "/help?view=money")
	s.User.Type(s.QueryAll("#search")[0], "backup")
	s.WaitFor("the results", has(s, `for "backup"`))
	s.User.Clear(s.QueryAll("#search")[0])
	s.WaitFor("the topic from before", has(s, "The same payment is there twice."))
}

func TestAMisspelledWord(t *testing.T) {
	s := open(t, answers(t), "/help?q=pascode")
	s.WaitFor("what was searched for instead", has(s, `Showing results for "passcode"`))
	if has(s, "pascode\"")() {
		t.Errorf("the slip is shown as if it had been found: %s", s.Text())
	}
}

func TestNothingFound(t *testing.T) {
	s := open(t, answers(t), "/help?q=giraffe")
	s.WaitFor("the message", has(s, `Nothing here about "giraffe"`))
	if got, _ := s.Find("link", "Report a problem").Attr("href"); got != "/help?view=report" {
		t.Errorf("the way out leads to %q", got)
	}
	s.Press("button", "Clear search")
	s.WaitFor("the topics", has(s, "Household and devices"))
}

func TestBrokenDataLeavesTheAnswers(t *testing.T) {
	broken := &atomic.Bool{}
	broken.Store(true)
	s := open(t, area{API: answers(t), page: steps(), broken: broken}, "/help?view=start")
	s.WaitFor("the explanation", has(s, "This could not be loaded"))
	if !has(s, "Where do I begin?")() {
		t.Error("the questions depend on the household")
	}
	broken.Store(false)
	s.Press("button", "Try again")
	s.WaitFor("the steps", has(s, "First steps"))
}

func TestKeysHaveNames(t *testing.T) {
	s := open(t, answers(t), "/help?view=keys")
	s.WaitFor("the keys", has(s, "On a page with a month"))
	s.WaitFor("Alt+1–9", has(s, "Alt+1–9"))
	s.WaitFor("Move a pinned page", has(s, "Move a pinned page"))
	if !has(s, "Opening square bracket")() {
		t.Errorf("a sign has no name: %s", s.Text())
	}
}

// A Spanish keyboard has "Mayús" and "Espacio" on its keys, and the page showed "Shift" and "Space".
func TestKeysAreCalledAsOnTheKeyboard(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	words := map[string]string{}
	for key, text := range texts.Messages {
		if strings.HasPrefix(key, "web.help.") {
			words[key] = text
		}
	}
	s := webuitest.New(t).Open(t, "/help", "/help?view=keys", page.Page(answers(t)), i18n.Catalog{Messages: words})
	s.WaitFor("the keys", has(s, "Seleccionar varios"))
	for _, key := range []string{"Espacio", "Mayús+\u2191", "Mayús+\u2193"} {
		if !has(s, key)() {
			t.Errorf("no key %q in %s", key, s.Text())
		}
	}
	for _, key := range []string{"Space", "Shift"} {
		if has(s, key)() {
			t.Errorf("%q is not on a Spanish keyboard: %s", key, s.Text())
		}
	}
}

// Whoever cannot press keys is not sent to a list of them.
func TestKeysAreNotFoundOnAPhone(t *testing.T) {
	s := onPhone(t, answers(t), "/help?q=shortcut")
	s.WaitFor("no answer", has(s, `Nothing here about "shortcut"`))
	s = open(t, answers(t), "/help?q=shortcut")
	s.WaitFor("the answer", has(s, "Which keys can I use?"))
}

// The privacy answers in Help must be true whether AI is on or off and whether sync is on or off (#614).
func TestPrivacyAnswersHoldInEveryState(t *testing.T) {
	s := open(t, answers(t), "/help?open=where")
	s.WaitFor("where data lives", has(s, "In this browser, on this device. It leaves the device only if you turn on sync or use an AI feature."))
	if has(s, "nowhere else")() {
		t.Errorf("where answer still claims nowhere else: %s", s.Text())
	}

	s = open(t, answers(t), "/help?open=assistant")
	s.WaitFor("what the assistant sees", has(s, "It answers what it can on this device, and nothing leaves until you turn on an AI service and agree. Before anything is sent, you see what would go, to whom, and the most it can cost. Helpers you turn on send without asking each time."))
	for _, old := range []string{"nothing is sent to anybody", "cannot connect an AI service yet"} {
		if has(s, old)() {
			t.Errorf("assistant answer still claims %q: %s", old, s.Text())
		}
	}
}

func TestDataAndSyncAnswersLinkToTheirSettings(t *testing.T) {
	for _, tc := range []struct {
		address, label, want string
	}{
		{"/help?view=data&open=backup", "Backup and files", "/settings?view=data"},
		{"/help?view=data&open=passcode", "Lock and sign-ins", "/settings?view=vault"},
		{"/help?view=household&open=device", "Sync", "/settings?view=cloud"},
	} {
		s := open(t, answers(t), tc.address)
		link := s.Find("link", tc.label)
		if link == nil {
			t.Errorf("%s: missing link %q", tc.address, tc.label)
			continue
		}
		if got, _ := link.Attr("href"); got != tc.want {
			t.Errorf("%s: link %q leads to %q, want %q", tc.address, tc.label, got, tc.want)
		}
	}
}

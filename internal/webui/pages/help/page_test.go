// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package help_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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

func open(t *testing.T, api help.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/help", address, page.Page(api), page.Copy)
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
	for _, button := range s.QueryAll("h3 button") {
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
		page               help.Page
		says, link, target string
	}{
		"nothing done": {steps(), "Add an account to see what you can spend.", "Set up CashFlux", "/setup"},
		"one done":     {steps(help.StepAccount), "1 of 4 steps is done. Next, add a transaction.", "Add a transaction", "/transactions?open=new"},
		"two done":     {steps(help.StepAccount, help.StepTransaction), "2 of 4 steps are done. Next, set a budget.", "Set a budget", "/budgets?open=new"},
		"one missing":  {steps(help.StepAccount, help.StepTransaction, help.StepBudget), "3 of 4 steps are done. Next, set a goal.", "Set a goal", "/goals?open=new"},
		"all done":     {help.Page{}, "What do you need help with?", "", ""},
		"put away":     {hidden, "What do you need help with?", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, area{API: answers(t), page: c.page}, "/help")
			s.WaitFor("the topics", has(s, "Accounts and transactions"))
			s.WaitFor("the answer", has(s, c.says))
			if c.link == "" {
				if !lacks(s, "steps are done")() || !lacks(s, "step is done")() {
					t.Errorf("the page still counts: %s", s.Text())
				}
				return
			}
			if got, _ := s.Find("link", c.link).Attr("href"); got != c.target {
				t.Errorf("%s leads to %q, want %q", c.link, got, c.target)
			}
		})
	}
}

// The common questions can be read without a press, and each topic says what is in it.
func TestIndex(t *testing.T) {
	s := open(t, answers(t), "/help")
	s.WaitFor("the questions", has(s, "Common questions"))
	for _, text := range []string{
		"In this browser, on this device.", "take OFX or QFX if you can", "the categories it covers and an amount",
		"fix a balance, move money between accounts", "undo a mistake",
	} {
		if !has(s, text)() {
			t.Errorf("%q is missing: %s", text, s.Text())
		}
	}
	if opened := s.QueryAll(`h3 button[aria-expanded="true"]`); len(opened) != 3 {
		t.Errorf("%d questions are open", len(opened))
	}
	ask(t, s, "Where is my data?")
	s.WaitFor("the answer closed", func() bool { return len(s.QueryAll(`h3 button[aria-expanded="true"]`)) == 2 })
}

func TestTopicsAndBack(t *testing.T) {
	s := open(t, answers(t), "/help")
	s.Press("link", "Accounts and transactions")
	s.WaitFor("the questions", has(s, "The same payment is there twice."))
	if has(s, "steps are done")() {
		t.Error("the answer is about something else than the topic")
	}
	s.Press("link", "All topics")
	s.WaitFor("the topics", has(s, "Report a problem"))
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
	s := open(t, answers(t), "/help?view=nothing&open=nothing")
	s.WaitFor("the topics", has(s, "Report a problem"))
}

func TestSearch(t *testing.T) {
	s := open(t, answers(t), "/help?q=passcode")
	s.WaitFor("the count", has(s, `answers for "passcode"`))
	s = open(t, answers(t), "/help?q=reconcile")
	s.WaitFor("a single answer, already open", has(s, "type what your bank says"))
	if !has(s, `1 answer for "reconcile"`)() || !has(s, "Accounts and transactions")() {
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
	if !has(s, "Opening square bracket")() {
		t.Errorf("a sign has no name: %s", s.Text())
	}
}

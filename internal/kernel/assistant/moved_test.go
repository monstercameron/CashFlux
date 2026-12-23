// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

const elsewhere = "https://other.example/v1"

// weekLater lets a week pass and says how often the service has been asked after that.
func (h *home) weekLater(t *testing.T) int {
	t.Helper()
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 7))
	if err := h.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	return len(h.service.asked)
}

// What was agreed for a helper holds for the service it was agreed for. Another one gets nothing until
// somebody agreed to that one too, whoever changed the settings.
func TestAHelperKeepsToItsService(t *testing.T) {
	for name, move := range map[string]func(c *aidesk.Connection){
		"another address":        func(c *aidesk.Connection) { c.Address = elsewhere },
		"the household's server": func(c *aidesk.Connection) { c.ByServer = true },
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			week := string(HelperWeek)
			must(h.Preview(t.Context(), week, Nothing))(t)
			must(h.Allow(t.Context(), week, Totals))(t)
			must(h.SetHelper(t.Context(), week, Weekly))(t)
			if n := h.weekLater(t); n != 1 {
				t.Fatalf("asked %d times", n)
			}
			ran := h.helper(t, week).Last

			move(&h.service.connection)
			if n := h.weekLater(t); n != 1 {
				t.Fatalf("a service nobody agreed to was asked, %d times in all", n)
			}
			all := must(h.Automations(t.Context()))(t)
			if got := h.helper(t, week); !got.Moved || got.Often != Weekly || got.Share != Totals || all.On != 0 || got.Last == nil || *got.Last != *ran {
				t.Errorf("%+v, %d on", got, all.On)
			}
			_, err := h.SetHelper(t.Context(), week, Daily)
			refused(t, err, ProblemShare)

			// Agreeing again does not make it run at once.
			must(h.Preview(t.Context(), week, Nothing))(t)
			must(h.Allow(t.Context(), week, Totals))(t)
			if got := h.helper(t, week); got.Moved || got.Often != Weekly || *got.Last != *ran {
				t.Errorf("%+v", got)
			}
			if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 1 {
				t.Errorf("%v, asked %d times", err, len(h.service.asked))
			}
			if n := h.weekLater(t); n != 2 {
				t.Errorf("asked %d times", n)
			}
		})
	}
}

// Another model or key at the same address is the same service, and one that is back is agreed to still.
func TestAHelperStaysWithItsService(t *testing.T) {
	h := household(t)
	week := string(HelperWeek)
	must(h.Allow(t.Context(), week, Totals))(t)
	must(h.SetHelper(t.Context(), week, Weekly))(t)
	first := h.service.connection
	h.service.connection.Model, h.service.connection.Name = "large", "Mine"
	if n := h.weekLater(t); n != 1 || h.helper(t, week).Moved {
		t.Errorf("asked %d times", n)
	}
	for _, away := range []aidesk.Connection{{State: Off}, {State: NoService}, {State: Ready, Address: elsewhere, Price: first.Price}} {
		h.service.connection = away
		if n := h.weekLater(t); n != 1 {
			t.Errorf("%+v: asked %d times", away, n)
		}
		if moved := h.helper(t, week).Moved; moved != (away.State == Ready) {
			t.Errorf("%+v: moved is %v", away, moved)
		}
	}
	h.service.connection = first
	if n := h.weekLater(t); n != 2 || h.helper(t, week).Moved {
		t.Errorf("asked %d times", n)
	}
}

// A workflow asks no other service either.
func TestAWorkflowKeepsToItsService(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Friday", Actions: []workflow.Action{{Kind: workflow.ActionAgentRun, Prompt: "How are we?"}}})
	must(h.Allow(t.Context(), workflowHelper+"w", Totals))(t)
	must(h.SetHelper(t.Context(), workflowHelper+"w", WithWorkflow))(t)
	h.service.connection.Address = elsewhere
	if asked := must(h.AskWorkflow(t.Context(), "w", "And now?"))(t); asked || len(h.service.asked) != 0 {
		t.Errorf("%v, asked %d times", asked, len(h.service.asked))
	}
}

// Consent that does not say for which service it is, holds for none.
func TestConsentWithoutAService(t *testing.T) {
	h := household(t)
	week := string(HelperWeek)
	h.do(t, func(tx *kernel.Tx) error {
		return setHelper(tx, week, func(agreed *smart.Helper) { agreed.Share, agreed.Often = string(Totals), string(Weekly) })
	})
	if n := h.weekLater(t); n != 0 || !h.helper(t, week).Moved {
		t.Errorf("asked %d times", n)
	}
	// More that is agreed while there is no service is agreed for none, and less keeps the one there was.
	bills := string(HelperBills)
	must(h.Allow(t.Context(), bills, Detail))(t)
	here := h.service.connection
	h.service.connection = aidesk.Connection{State: Off}
	must(h.Allow(t.Context(), bills, Totals))(t)
	h.service.connection = here
	if h.helper(t, bills).Moved {
		t.Error("less was agreed, and the service forgotten")
	}
	h.service.unknown = errors.New("broken")
	must(h.Allow(t.Context(), bills, Detail))(t)
	h.service.unknown = nil
	if !h.helper(t, bills).Moved {
		t.Error("more was agreed for a service that nobody could name")
	}
}

// The person agrees to the service the preview named. When the settings changed since, nothing is added.
func TestTheServiceThatWasShown(t *testing.T) {
	h := household(t)
	bills, here := string(HelperBills), h.service.connection.Address
	must(h.Preview(t.Context(), bills, Detail))(t)
	h.service.connection.Address = elsewhere
	_, err := h.Allow(t.Context(), bills, Detail)
	isError(t, err, kernel.ErrConflict)
	must(h.Preview(t.Context(), bills, Detail))(t)
	must(h.Allow(t.Context(), bills, Detail))(t)
	h.service.connection.Address = here
	_, err = h.Allow(t.Context(), bills, Detail)
	isError(t, err, kernel.ErrConflict)
	// Taking back is always possible, and agrees to nothing new.
	must(h.Allow(t.Context(), bills, Totals))(t)
	if got := h.helper(t, bills); got.Share != Totals || !got.Moved {
		t.Errorf("%+v", got)
	}
	must(h.Allow(t.Context(), bills, Nothing))(t)
	if got := h.helper(t, bills); got.Share != Nothing || got.Moved {
		t.Errorf("%+v", got)
	}
}

// Who switches a helper on is not told that it ran.
func TestSwitchingOnIsNotARun(t *testing.T) {
	h := household(t)
	week := string(HelperWeek)
	must(h.Allow(t.Context(), week, Totals))(t)
	must(h.SetHelper(t.Context(), week, Weekly))(t)
	if got := h.helper(t, week).Last; got != nil {
		t.Errorf("it never ran, and did %+v", got)
	}
}

// The settings are exported and shared, so the address is not in them. A request says for which address
// it was agreed, and that is not sent.
func TestTheAddressIsNotKept(t *testing.T) {
	h := household(t)
	h.service.connection.Address = elsewhere
	week := string(HelperWeek)
	must(h.Allow(t.Context(), week, Totals))(t)
	must(h.SetHelper(t.Context(), week, Weekly))(t)
	if n := h.weekLater(t); n != 1 || h.service.asked[0].To != aiprovider.ServiceAt(elsewhere, false) {
		t.Fatalf("asked %d times", n)
	}
	if strings.Contains(sentText(h.service.asked[0]), "other.example") {
		t.Error("the address is part of what is sent")
	}
	kept := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (smart.Settings, error) { return hints(r) }))(t).Helpers[week]
	if kept.Service == "" || strings.Contains(kept.Service, "example") {
		t.Errorf("%+v", kept)
	}
	h.Identity.Become(domain.RoleViewer)
	_, err := h.Allow(context.Background(), week, Detail)
	isError(t, err, kernel.ErrForbidden)
}

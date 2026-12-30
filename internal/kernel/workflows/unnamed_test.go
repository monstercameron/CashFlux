// SPDX-License-Identifier: MIT

package workflows_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// A workflow without a name that fails is said by what it does, and not as “”.
func TestOneWithoutANameFailsInWords(t *testing.T) {
	f, api := members(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "old", Name: "Old", Currency: "USD", Class: domain.ClassAsset, Archived: true})
	preferences(t, f, `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"old","sweepLastPeriod":"2026-02",
		"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"old","roundUpLastPeriod":"2026-02"}`)
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "nameless", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerManual}, Actions: []workflow.Action{
		{Kind: workflow.ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "gone", TransferAmount: 100}}})
	for id, want := range map[string]string{
		workflows.SpareMoneyID: workflows.NoticeSpareMoneyFailed, workflows.RoundUpID: workflows.NoticeRoundUpFailed, "nameless": workflows.NoticeUnnamedFailed,
	} {
		ran := must[workflows.Ran](t)(api.Run(t.Context(), id, "press "+id))
		if got := ran.Receipt.Notices; !reflect.DeepEqual(got, []kernel.Notice{{Code: want}}) {
			t.Errorf("%s says %v, want %s", id, got, want)
		}
	}
}

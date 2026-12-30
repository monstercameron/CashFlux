// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The other device can put a file somewhere that this one deleted. It comes off everything.
func TestForgetAFileThatIsGone(t *testing.T) {
	f, _, _ := start(t)
	household(t, f)
	useElsewhere(t, f, "gone", "here")
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "mine", Name: "Mine", Currency: "USD", OwnerID: "member-owner", Type: domain.TypeChecking,
		Class: domain.ClassAsset, DocRefs: []domain.AccountDocRef{{ArtifactID: "gone"}}})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(1, "USD"), CurrentAmount: money.New(0, "USD"), GoalImageArtifactID: "gone"})
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.forget", Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
		return artifacts.Forget(tx, "gone")
	}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range kerneltest.All(t, f, kernel.Transactions) {
		if p.ID == "pay-his" && (len(p.Attachments) != 1 || p.Attachments[0].ArtifactID != "here") {
			t.Errorf("the payment has %+v, want only the file that is there", p.Attachments)
		}
	}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		if len(a.DocRefs) > 0 {
			t.Errorf("account %s still has %+v", a.ID, a.DocRefs)
		}
	}
	if goal := kerneltest.All(t, f, kernel.Goals)[0]; goal.GoalImageArtifactID != "" {
		t.Errorf("the goal still has the photo %q", goal.GoalImageArtifactID)
	}
}

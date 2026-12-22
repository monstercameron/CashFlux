// SPDX-License-Identifier: MIT

package smartengine

import (
	"github.com/monstercameron/CashFlux/internal/emergencyfund"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func init() {
	register("SMART-G21", g21EmergencyResize)
}

// essentialDriftPct is the drift, in percent, at which the derived essential
// month is considered to have moved enough from the target's basis to re-suggest
// a resize.
const essentialDriftPct = 10

// EssentialBasis derives the household's ESSENTIAL month (base-currency minor units): its
// commitments plus the essential spending beyond them. It is exported so that the goals surface and
// the reports size the fund off exactly the figure the re-suggest flag uses. When a rate is missing
// there is no figure, and the basis is empty.
func (in Input) EssentialBasis() emergencyfund.Basis {
	rates := in.Rates
	rates.Base = in.Base
	basis, err := emergencyfund.Derive(emergencyfund.Records{
		Recurring: in.Recurring, Categories: in.Categories, Ledger: in.budgetLedger(), Rates: rates, Now: in.Now,
	})
	if err != nil {
		return emergencyfund.Basis{Currency: in.Base}
	}
	return basis
}

// SMART-G21 — Emergency-fund resize (GL3 re-suggest). When the household has an
// emergency-fund goal whose target was derived from a stored essential-month
// basis, and the freshly derived essential month has drifted more than
// essentialDriftPct from that basis, this re-suggests updating the target. It is
// a preview-approve nudge (never auto-applies): the action carries the newly
// derived target so the goal surface can offer a one-tap "set as target". The
// insight key encodes the suggested level (3 or 6 months) so a dismissal is
// scoped to that specific suggestion — a later, different drift re-surfaces.
//
// It stays quiet when the goal was never auto-derived (EssentialBasisMinor == 0),
// since there is no basis to have drifted from — G11/G12 handle the un-sized case.
func g21EmergencyResize(in Input) []smart.Insight {
	g, ok := emergencyGoal(in.Goals)
	if !ok || g.EssentialBasisMinor <= 0 {
		return nil
	}
	basis := in.EssentialBasis()
	derived := basis.EssentialMonthlyMinor()
	if derived <= 0 {
		return nil
	}
	if !emergencyfund.DriftExceeds(g.EssentialBasisMinor, derived, essentialDriftPct) {
		return nil
	}

	// Preserve the horizon the existing target implies (round the stored target /
	// stored basis to the nearest supported level) so the re-suggest keeps the
	// user's chosen 3- or 6-month intent instead of silently switching horizons.
	level := impliedLevel(in.toBaseMinor(g.TargetAmount.Amount, g.TargetAmount.Currency), g.EssentialBasisMinor)
	sizing := emergencyfund.Size(basis)
	newTarget := sizing.TargetMinor(level)

	direction := "up"
	if derived < g.EssentialBasisMinor {
		direction = "down"
	}

	ins := smart.Insight{
		Feature:  "SMART-G21",
		Page:     smart.PageGoals,
		Key:      "SMART-G21:" + g.ID + ":" + itoa64(int64(level)),
		Severity: smart.SeverityNudge,
	}.
		WithTitle("smart.g21.title", "Your essential month has shifted — resize %s?", g.Name).
		WithDetail("smart.g21.detail",
			"Your essential month is now about %s (it has moved %s from %s). A %s-month fund would target %s. Update the target when you're ready — nothing changes until you do.",
			in.hmoney(derived), direction, in.hmoney(g.EssentialBasisMinor),
			itoa64(int64(level)), in.hmoney(newTarget)).
		WithAmount(in.baseMoney(newTarget)).
		WithAction(smart.Action{
			Kind:        smart.ActionNavigate,
			Route:       "/goals",
			RelatedType: "goal",
			RelatedID:   g.ID,
		}.WithLabel("smart.g21.action", "Review emergency fund"))
	return []smart.Insight{ins}
}

// impliedLevel picks the emergency-fund horizon (3 or 6 months) that the stored
// target/basis ratio is closest to, defaulting to six when the basis is unusable.
func impliedLevel(targetMinor, basisMinor int64) emergencyfund.Level {
	if basisMinor <= 0 {
		return emergencyfund.LevelSix
	}
	months := float64(targetMinor) / float64(basisMinor)
	// Midpoint between 3 and 6 is 4.5.
	if months < 4.5 {
		return emergencyfund.LevelThree
	}
	return emergencyfund.LevelSix
}

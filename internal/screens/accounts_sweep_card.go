// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The sweep cards show what the sweep rules suggest today: a quiet preview-and-approve moment, like
// the payday card on /goals. Nothing moves without approval.

var acctSweepsCache = newViewCache[accounts.Sweeps](4)

// loadSweeps reads the sweep rules and what they suggest. A failure is logged and shows as no rules.
func loadSweeps(app *appstate.App) accounts.Sweeps {
	return memoByRev(acctSweepsCache, revKey(app), func() accounts.Sweeps {
		var out accounts.Sweeps
		if err := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
			out, err = api.Sweeps(ctx)
			return err
		}); err != nil {
			slog.Error("accounts: read the sweep rules", "err", err)
		}
		return out
	})
}

// accountsSweepCards renders one card per suggestion, or Fragment() when there is none. Each card is
// its own component so its approve and dismiss hooks keep stable positions.
func accountsSweepCards() ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()
	suggestions := loadSweeps(app).Suggestions
	if len(suggestions) == 0 {
		return Fragment()
	}
	cards := make([]ui.Node, 0, len(suggestions))
	for _, s := range suggestions {
		cards = append(cards, WithKey(ui.CreateElement(accountsSweepCard, s), s.ID))
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2, tw.Mb2), cards)
}

// accountsSweepCard renders one suggestion. Approve makes the transfer; dismiss makes the rule wait
// until its next turn.
func accountsSweepCard(s accounts.SweepSuggestion) ui.Node {
	hidden := ui.UseState(false)
	amtStr := fmtMoney(s.Amount)

	onApprove := ui.UseEvent(func() {
		var done accounts.Transferred
		err := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
			done, err = api.ApproveSweep(ctx, s, uistate.T("acctSweep.transferDesc", s.To))
			return err
		})
		switch {
		case errors.Is(err, kernel.ErrConflict):
			// The suggestions are read again, so the outdated card goes away.
			uistate.BumpDataRevision()
			uistate.PostNotice(uistate.T("acctSweep.stale"), true)
			return
		case err != nil:
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		case done.Changed():
			uistate.PostKernelUndo(uistate.T("acctSweep.done", amtStr, s.To), done.Receipt)
		default:
			uistate.PostNotice(uistate.T("acctSweep.alreadyPosted"), false)
		}
		hidden.Set(true)
	})
	onDismiss := ui.UseEvent(func() {
		if changeAccounts(func(ctx context.Context, api accounts.API) error {
			_, err := api.DismissSweep(ctx, s)
			return err
		}) {
			hidden.Set(true)
		}
	})

	if hidden.Get() {
		return Fragment()
	}
	breakdown := P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "acct-sweep-breakdown-"+s.RuleID),
		uistate.T("acctSweep.breakdown",
			fmtMoney(s.Balance), fmtMoney(s.Keep), fmtMoney(s.Reserved)))
	// The callout is the live region and holds only the text. The approve and dismiss buttons sit
	// beside it, inside the group, so a screen reader does not announce them as part of the
	// suggestion.
	return Div(
		css.Class("acct-sweep-card"),
		Role("group"),
		Attr("data-testid", "acct-sweep-card-"+s.RuleID),
		AriaLabel(uistate.T("acctSweep.aria", s.From)),
		uiw.Callout(uiw.CalloutProps{
			Tone:   uiw.CalloutInfo,
			Title:  uistate.T("acctSweep.title"),
			Live:   uiw.CalloutLiveStatus,
			TestID: "acct-sweep-callout-" + s.RuleID,
			// The breakdown is the explainable arithmetic: balance minus keep minus earmarked is the excess to move.
			Body: Fragment(P(uistate.T("acctSweep.body", amtStr, s.From, s.To)), breakdown),
		}),
		Div(css.Class("acct-sweep-actions"),
			uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("acctSweep.approve", amtStr), Variant: "primary",
				TestID: "acct-sweep-approve-" + s.RuleID}, OnClick(onApprove)),
			uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("acctSweep.dismiss"),
				TestID: "acct-sweep-dismiss-" + s.RuleID}, OnClick(onDismiss)),
		),
	)
}

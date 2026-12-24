// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// compareCopies returns what merging the given entries of one payment does.
func compareCopies(ids []string) (duplicates.API, duplicates.Comparison, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return nil, duplicates.Comparison{}, err
	}
	if len(ids) == 0 {
		return nil, duplicates.Comparison{}, kernel.ErrNotFound
	}
	comparison, err := host.Duplicates.Compare(context.Background(), ids[0], ids)
	return host.Duplicates, comparison, err
}

// mergeCopies makes one entry of the given ones. Where they disagree, the entry keep is right.
func mergeCopies(ids []string, keep string) (kernel.Receipt, error) {
	api, comparison, err := compareCopies(ids)
	if err != nil {
		return kernel.Receipt{}, err
	}
	right := make(map[duplicates.Field]string)
	for _, question := range comparison.Questions {
		for _, option := range question.Options {
			if slices.Contains(option.TransactionIDs, keep) {
				right[question.Field] = keep
			}
		}
	}
	return api.Merge(context.Background(), duplicates.Merge{Group: comparison.Entries, TickedIDs: comparison.Ticked, Right: right})
}

// mergeEffects says what merging does to the balances, and to a balance that was confirmed before.
func mergeEffects(ids []string, pr prefs.Prefs) (string, error) {
	_, comparison, err := compareCopies(ids)
	if err != nil {
		return "", err
	}
	day := func(d time.Time) string { return pr.FormatDate(d) }
	var out []string
	for _, e := range comparison.Effects {
		switch e.Case {
		case duplicates.Holds, duplicates.Turns:
			out = append(out, uistate.T("duplicates.effectHolds", e.Account, fmtMoney(e.Before), fmtMoney(e.After)))
		case duplicates.Owes:
			out = append(out, uistate.T("duplicates.effectOwes", fmtMoney(e.Before), e.Account, fmtMoney(e.After)))
		case duplicates.Planned:
			out = append(out, uistate.T("duplicates.effectPlanned", e.Account, day(e.From), fmtMoney(e.Change)))
		default:
			out = append(out, uistate.T("duplicates.effectUnknown", e.Account, fmtMoney(e.Change)))
		}
		if !e.Reopens.IsZero() {
			out = append(out, uistate.T("duplicates.effectReopens", e.Account, day(e.Reopens)))
		}
		if !e.SetByHand.IsZero() {
			out = append(out, uistate.T("duplicates.effectSetByHand", e.Account, day(e.SetByHand)))
		}
	}
	for _, fund := range comparison.Funds {
		out = append(out, uistate.T("duplicates.effectFund", fund.Name, fmtMoney(fund.Back)))
	}
	return strings.Join(out, " "), nil
}

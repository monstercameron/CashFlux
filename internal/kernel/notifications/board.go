// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

func (s service) Alerts(ctx context.Context, view View) (Board, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Board, error) {
		now := s.k.Now()
		board := Board{Today: dateutil.DayStart(now), CanEdit: s.k.Allows(kernel.EditRecords)}
		var err error
		if board.LastVisit, err = lastVisit(r, now); err != nil {
			return board, err
		}
		if board.Members, err = members(r); err != nil {
			return board, err
		}
		if board.Missing, err = missing(r, now); err != nil {
			return board, err
		}
		items, err := loadItems(r)
		if err != nil {
			return board, err
		}
		items = slices.DeleteFunc(items, func(i notifyfeed.Item) bool {
			return view.MemberID != "" && i.MemberID != "" && i.MemberID != view.MemberID
		})
		notificationview.SortForAttention(items)
		since := view.Since
		if since.IsZero() {
			since = board.LastVisit
		}
		all, err := alerts(r, now, since, items)
		if err != nil {
			return board, err
		}
		shown := make(map[Severity][]Alert)
		for _, a := range all {
			if !a.HiddenUntil.IsZero() {
				board.Hidden = append(board.Hidden, a)
				continue
			}
			shown[a.Severity] = append(shown[a.Severity], a)
			if a.RaisedAt.After(board.LastVisit) {
				board.Unseen++
			}
		}
		slices.SortStableFunc(board.Hidden, func(a, b Alert) int { return a.HiddenUntil.Compare(b.HiddenUntil) })
		for _, severity := range []Severity{Critical, Warning, Info} {
			if list := shown[severity]; len(list) > 0 {
				board.Groups = append(board.Groups, Group{Severity: severity, Count: len(list), Entries: byKind(severity, list)})
			}
		}
		return board, nil
	})
}

// byKind puts alerts of the same kind into one entry, where the first of them stands.
func byKind(severity Severity, list []Alert) []KindEntry {
	kinds := make(map[Kind][]Alert)
	for _, a := range list {
		kinds[a.Kind] = append(kinds[a.Kind], a)
	}
	var out []KindEntry
	for _, a := range list {
		same := kinds[a.Kind]
		switch {
		case len(same) < groupFrom || severity == Critical && a.Kind != TaskDue:
			out = append(out, KindEntry{Kind: a.Kind, Alerts: []Alert{a}})
		case same[0].ID == a.ID:
			out = append(out, KindEntry{Kind: a.Kind, Alerts: same})
		}
	}
	return out
}

// missing returns the currencies without a rate that the rules need.
func missing(r kernel.Reader, now time.Time) ([]string, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	return notifyfeed.Missing(now, kernelread.Rates(household), accounts, transactions, budgeting.OneByOne(budgets, household.BudgetMethod())), nil
}

// kindOf reads the kind of an alert from its id. An account that is low is overdrawn when that is
// critical.
func kindOf(id string, severity Severity) Kind {
	rule, occurrence, _ := strings.Cut(id, "@")
	switch rule {
	case notify.RuleBillDue:
		return BillDue
	case notify.RuleBudget:
		if strings.Contains(occurrence, ":over@") {
			return BudgetOver
		}
		return BudgetNear
	case notify.RuleStale:
		return BalanceOld
	case notify.RuleLowBalance:
		if severity == Critical {
			return Overdrawn
		}
		return BalanceLow
	case notify.RuleLarge:
		return LargeCharge
	case notify.RuleUnusual:
		return UnusualCharge
	case notify.RulePaycheck:
		return Paycheck
	case notify.RuleTaskReminder:
		return TaskDue
	case notify.RuleDigest:
		return Summary
	case notify.RuleBackup:
		return BackupDue
	case notify.RuleMissingRate:
		return RateMissing
	}
	return Posted
}

// aboutOf reads what an alert is about from its id.
func aboutOf(id string) About {
	target := notify.ParseTarget(id)
	about := About{Kind: target.Kind, ID: target.ID, Day: notify.ResolutionFor(id).Occurrence}
	if code, ok := strings.CutPrefix(id, notify.RuleMissingRate+"@"); ok {
		about.ID = code
	}
	return about
}

func (s service) Wake(ctx context.Context, ids ...string) (kernel.Receipt, error) {
	return s.edit(ctx, "notifications.wake", func(_ *kernel.Tx, items []notifyfeed.Item) ([]notifyfeed.Item, error) {
		for i := range items {
			if slices.Contains(ids, items[i].ID) {
				items[i].SnoozedUntil = 0
			}
		}
		return items, nil
	})
}

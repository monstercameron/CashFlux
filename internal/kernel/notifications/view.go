// SPDX-License-Identifier: MIT

package notifications

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/milestones"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

const (
	// groupFrom is how many alerts of one rule are shown as one row.
	groupFrom = 3
	// streakDays is how far back days without spending are counted.
	streakDays = 90
	// latestAlerts is how many alerts the bell lists.
	latestAlerts = 10
)

func (s service) Page(ctx context.Context, lens Lens) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		var page Page
		items, err := loadItems(r)
		if err != nil {
			return page, err
		}
		now := s.k.Now()
		if page.LastVisit, err = lastVisit(r, now); err != nil {
			return page, err
		}
		if page.Members, err = members(r); err != nil {
			return page, err
		}
		choose := func(f notificationview.Filter) []notifyfeed.Item {
			return notificationview.Select(items, now.Unix(), f)
		}
		view := notificationview.ViewNeeds
		if lens.Tab == Watching {
			view = notificationview.ViewWatching
		}
		page.Total, page.Snoozed = len(items), len(items)-len(notificationview.Visible(items, now.Unix()))
		page.NeedsYou = len(choose(notificationview.Filter{View: notificationview.ViewNeeds}))
		page.Watching = len(choose(notificationview.Filter{View: notificationview.ViewWatching}))
		page.InTab = len(choose(notificationview.Filter{View: view}))

		counted := choose(notificationview.Filter{View: view, MemberID: lens.MemberID})
		since := page.LastVisit
		if !lens.Since.IsZero() {
			since = lens.Since
		}
		count := notificationview.Count(counted, since.Unix())
		if since.IsZero() {
			count.New = 0
		}
		page.Counts = Counts(count)
		for _, item := range counted {
			if !item.Read {
				page.Unread = append(page.Unread, item.ID)
			}
		}
		shown := choose(notificationview.Filter{View: view, MemberID: lens.MemberID, Severity: string(lens.Severity)})
		page.Shown = len(shown)
		if err := sortForAttention(r, shown); err != nil {
			return page, err
		}
		for _, group := range notificationview.GroupItems(shown, groupFrom) {
			entry := Entry{RuleID: group.Kind}
			if entry.Alerts, err = alerts(r, now, since, group.Items); err != nil {
				return page, err
			}
			page.Entries = append(page.Entries, entry)
		}
		return page, nil
	})
}

func (s service) Bell(ctx context.Context) (Bell, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Bell, error) {
		var bell Bell
		items, err := loadItems(r)
		if err != nil {
			return bell, err
		}
		now := s.k.Now()
		seen, err := lastVisit(r, now)
		if err != nil {
			return bell, err
		}
		// Those raised at one time stand in the order the page has them in.
		latest := slices.Clone(notificationview.Visible(items, now.Unix()))
		if err := sortForAttention(r, latest); err != nil {
			return bell, err
		}
		slices.SortStableFunc(latest, func(a, b notifyfeed.Item) int { return cmp.Compare(b.At, a.At) })
		if bell.Latest, err = alerts(r, now, seen, latest[:min(len(latest), latestAlerts)]); err != nil {
			return bell, err
		}
		items = notificationview.Select(items, now.Unix(), notificationview.Filter{View: notificationview.ViewNeeds})
		if err := sortForAttention(r, items); err != nil {
			return bell, err
		}
		count := notificationview.Count(items, seen.Unix())
		bell.New, bell.Critical = count.New, count.Critical
		if seen.IsZero() {
			bell.New = count.Unread
		}
		bell.NeedsYou, err = alerts(r, now, seen, items)
		return bell, err
	})
}

// sortForAttention puts alerts in the order the page has them in.
func sortForAttention(r kernel.Reader, items []notifyfeed.Item) error {
	household, err := kernel.Settings(r)
	if err != nil {
		return err
	}
	notificationview.SortForAttention(items, kernelread.Rates(household))
	return nil
}

func (s service) History(ctx context.Context, search Search) (History, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (History, error) {
		past, err := loadArchive(r)
		if err != nil {
			return History{}, err
		}
		liveItems, err := loadItems(r)
		if err != nil {
			return History{}, err
		}
		liveSeverity := make(map[string]Severity, len(liveItems))
		for _, item := range liveItems {
			liveSeverity[item.ID] = severityOf(item.Severity)
		}
		found := History{Total: len(past.Items)}
		for _, record := range past.Filter(search.Text, "") {
			severity := severityOf(record.Severity)
			if live, ok := liveSeverity[record.ID]; ok && notifyfeed.Rank(string(live)) > notifyfeed.Rank(string(severity)) {
				severity = live
			}
			if search.Severity != "" && severity != search.Severity {
				continue
			}
			title := record.MessageText
			if title.Empty() {
				title = copytext.Plain(record.Message)
			}
			found.Alerts = append(found.Alerts, Past{
				ID: record.ID, Kind: kindOf(record.ID, severity), About: aboutOf(record.ID), Severity: severity, Title: title, Link: record.Route, RaisedAt: moment(record.At, s.k.Now()), Read: record.Read,
			})
		}
		slices.SortStableFunc(found.Alerts, func(a, b Past) int {
			return cmp.Or(
				b.RaisedAt.Compare(a.RaisedAt),
				cmp.Compare(notifyfeed.Rank(string(b.Severity)), notifyfeed.Rank(string(a.Severity))),
			)
		})
		found.Found = len(found.Alerts)
		if search.Limit > 0 && len(found.Alerts) > search.Limit {
			found.Alerts = found.Alerts[:search.Limit]
		}
		return found, nil
	})
}

func (s service) Preview(ctx context.Context, ruleID string) ([]Alert, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Alert, error) {
		now := s.k.Now()
		in, err := findInput(r, now)
		if err != nil {
			return nil, err
		}
		var items []notifyfeed.Item
		for _, c := range notifyfeed.Find(in).Candidates {
			if c.RuleID == ruleID {
				items = append(items, notifyfeed.NewItem(c, now))
			}
		}
		return alerts(r, now, time.Time{}, items)
	})
}

func (s service) Wins(ctx context.Context) ([]Win, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Win, error) {
		in, err := winsInput(r, s.k.Now())
		if err != nil {
			return nil, err
		}
		seen, err := loadSeenWins(r)
		if err != nil {
			return nil, err
		}
		reached := notificationview.PrepareWins(in)
		seen = milestones.Renew(seen, reached, goalNames(in.Goals))
		var wins []Win
		for _, m := range milestones.Detect(reached) {
			win := Win{Key: m.Key, Kind: m.Kind, GoalID: m.ID, Name: m.Name, New: milestones.IsNew(m, seen, in.Rates)}
			if m.Kind == NetWorthReached {
				win.Amount = money.New(m.Value, in.Rates.Base)
			} else {
				win.Count = int(m.Value)
			}
			if month, ok := strings.CutPrefix(m.Key, "kept:"); ok && m.Kind == BudgetsKept {
				if win.Month, err = time.Parse("2006-01", month); err != nil {
					return nil, err
				}
			}
			wins = append(wins, win)
		}
		return wins, nil
	})
}

func goalNames(goals []domain.Goal) []milestones.Goal {
	out := make([]milestones.Goal, len(goals))
	for i, goal := range goals {
		out[i] = milestones.Goal{ID: goal.ID, Name: goal.Name}
	}
	return out
}

// renewSeen returns what somebody has seen with the keys of today. The household is only read when an earlier version
// left some.
func renewSeen(r kernel.Reader, now time.Time, seen []string) ([]string, error) {
	if !milestones.HasOld(seen) {
		return seen, nil
	}
	in, err := winsInput(r, now)
	if err != nil {
		return nil, err
	}
	return milestones.Renew(seen, notificationview.PrepareWins(in), goalNames(in.Goals)), nil
}

func winsInput(r kernel.Reader, now time.Time) (notificationview.WinsInput, error) {
	in := notificationview.WinsInput{Now: now, NoSpendLimit: streakDays}
	view, err := kernelread.Budgets(r, now)
	if err != nil {
		return in, err
	}
	in.Transactions, in.BudgetLedger, in.Rates, in.WeekStart = view.Transactions, *view.Ledger, view.Rates, view.Period.WeekStart
	in.Accounts, in.Categories, in.Recurring, in.PayCycleAnchor = view.Accounts, view.Categories, view.Recurring, view.Period.PayCycleAnchor
	in.PoolRollover, in.HouseholdMethod, in.Everyday = view.PoolRollover, view.HouseholdMethod, view.Everyday
	if in.Tasks, err = kernel.List(r, kernel.Tasks); err != nil {
		return in, err
	}
	book, err := saving.ReadShared(r, now, in.Accounts, in.Transactions, in.Recurring)
	if err != nil {
		return in, err
	}
	statuses, err := book.GoalStatuses(in.Tasks)
	if err != nil {
		return in, err
	}
	in.Goals, in.ReachedGoalsSet = book.All, true
	for _, st := range statuses {
		if st.Reached {
			in.ReachedGoals = append(in.ReachedGoals, milestones.Goal{ID: st.Goal.ID, Name: st.Goal.Name})
		}
	}
	in.Budgets, err = kernel.List(r, kernel.Budgets)
	return in, err
}

func members(r kernel.Reader) ([]Member, error) {
	all, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(all))
	for _, m := range all {
		out = append(out, Member{ID: m.ID, Name: m.Name})
	}
	return out, nil
}

// alerts returns stored alerts as they stand on the day of now. Those raised after since are new.
func alerts(r kernel.Reader, now, since time.Time, items []notifyfeed.Item) ([]Alert, error) {
	return alertsFrom(r, now, since, items, nil)
}

func alertsFrom(r kernel.Reader, now, since time.Time, items []notifyfeed.Item, txns []domain.Transaction) ([]Alert, error) {
	if len(items) == 0 {
		return nil, nil
	}
	routes, err := loadRoutes(r)
	if err != nil {
		return nil, err
	}
	var byTxn map[string]int
	if len(txns) > 0 {
		byTxn = make(map[string]int, len(txns))
		for i := range txns {
			byTxn[txns[i].ID] = i
		}
	}
	out := make([]Alert, 0, len(items))
	for _, item := range items {
		alert, err := alertOf(r, now, item, txns, byTxn)
		if err != nil {
			return nil, err
		}
		alert.Link = notify.RouteFor(routes, item.ID)
		alert.New = !since.IsZero() && item.At > since.Unix()
		out = append(out, alert)
	}
	return out, nil
}

func alertOf(r kernel.Reader, now time.Time, item notifyfeed.Item, txns []domain.Transaction, byTxn map[string]int) (Alert, error) {
	severity := severityOf(item.Severity)
	alert := Alert{
		ID: item.ID, Kind: kindOf(item.ID, severity), RuleID: item.Rule(), Severity: severity, RaisedAt: moment(item.At, now),
		Read: item.Read, MemberID: item.MemberID, Why: item.Reason, Amount: item.Amount, About: aboutOf(item.ID),
	}
	alert.Title, alert.Body = wording(item)
	if item.SnoozedUntil > now.Unix() {
		alert.HiddenUntil = moment(item.SnoozedUntil, now)
	}
	if item.From > 0 && item.To > 0 {
		alert.About.From, alert.About.To = time.Unix(item.From, 0).UTC(), time.Unix(item.To, 0).UTC()
	}
	if item.DueAt > 0 {
		alert.Due = time.Unix(item.DueAt, 0).UTC()
		alert.DaysLeft = dateutil.DaysBetween(dateutil.DayStart(now), alert.Due)
		alert.Late, alert.About.Day = alert.DaysLeft < 0, alert.Due
		alert.Body = notifyfeed.DueText(alert.DaysLeft)
		if alert.Kind == RunsShort {
			alert.Body = notifyfeed.ShortText(alert.DaysLeft)
		}
	}
	if alert.About.Kind == AboutTransaction {
		var txn domain.Transaction
		var found bool
		if byTxn != nil {
			if idx, ok := byTxn[alert.About.ID]; ok {
				txn, found = txns[idx], true
			}
		} else {
			var err error
			txn, found, err = kernel.Get(r, kernel.Transactions, alert.About.ID)
			if err != nil {
				return Alert{}, err
			}
		}
		if found && alert.Amount == nil {
			amount, err := txn.Amount.AbsChecked()
			if err != nil {
				return Alert{}, err
			}
			alert.Amount = &amount
		}
		alert.About.Search = searchText(txn)
	}
	if settle := notify.ResolutionFor(item.ID); settle.Resolvable() {
		alert.Action = Action{Kind: settle.Kind, ID: settle.EntityID, Day: settle.Occurrence}
		alert.Action.ToDebt = alert.Kind == BillDue && bills.OfDebt(settle.EntityID)
	}
	return alert, nil
}

func searchText(txn domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(txn.Payee), strings.TrimSpace(txn.Desc))
}

// wording returns an alert's title and body. Alerts of older versions may lack the keys, or have
// only a body, which then is the title.
func wording(item notifyfeed.Item) (title, body Text) {
	title, body = item.TitleText, item.BodyText
	if title.Empty() {
		title = copytext.Plain(strings.TrimSpace(item.Title))
	}
	if body.Empty() {
		body = copytext.Plain(strings.TrimSpace(item.Body))
	}
	if title.Empty() {
		return body, Text{}
	}
	return title, body
}

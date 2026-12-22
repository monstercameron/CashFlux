// SPDX-License-Identifier: MIT

package notifications

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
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
)

func (s service) Page(ctx context.Context, lens Lens) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		var page Page
		items, err := loadItems(r)
		if err != nil {
			return page, err
		}
		if page.LastVisit, err = lastVisit(r); err != nil {
			return page, err
		}
		if page.Members, err = members(r); err != nil {
			return page, err
		}
		now := s.k.Now()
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
		notificationview.SortForAttention(shown)
		for _, group := range notificationview.GroupItems(shown, groupFrom) {
			entry := Entry{RuleID: group.Kind}
			if entry.Alerts, err = alerts(r, now, group.Items); err != nil {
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
		seen, err := lastVisit(r)
		if err != nil {
			return bell, err
		}
		now := s.k.Now()
		items = notificationview.Select(items, now.Unix(), notificationview.Filter{View: notificationview.ViewNeeds})
		notificationview.SortForAttention(items)
		count := notificationview.Count(items, seen.Unix())
		bell.New, bell.Critical = count.New, count.Critical
		if seen.IsZero() {
			bell.New = count.Unread
		}
		bell.NeedsYou, err = alerts(r, now, items)
		return bell, err
	})
}

func (s service) History(ctx context.Context, search Search) (History, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (History, error) {
		past, err := loadArchive(r)
		if err != nil {
			return History{}, err
		}
		found := History{Total: len(past.Items)}
		for _, record := range past.Filter(search.Text, "") {
			severity := severityOf(record.Severity)
			if search.Severity != "" && severity != search.Severity {
				continue
			}
			title := record.MessageText
			if title.Empty() {
				title = copytext.Plain(record.Message)
			}
			found.Alerts = append(found.Alerts, Past{
				ID: record.ID, Severity: severity, Title: title, Link: record.Route, RaisedAt: time.Unix(record.At, 0), Read: record.Read,
			})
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
		return alerts(r, now, items)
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
		var wins []Win
		for _, m := range milestones.Detect(notificationview.PrepareWins(in)) {
			win := Win{Key: m.Key, Kind: m.Kind, Name: m.Name, New: !slices.Contains(seen, strings.TrimSpace(m.Key))}
			if m.Kind == NetWorthReached {
				win.Amount = money.New(m.Value, in.Rates.Base)
			} else {
				win.Count = int(m.Value)
			}
			wins = append(wins, win)
		}
		return wins, nil
	})
}

func winsInput(r kernel.Reader, now time.Time) (notificationview.WinsInput, error) {
	in := notificationview.WinsInput{Now: now, NoSpendLimit: streakDays}
	view, err := kernelread.Budgets(r, now)
	if err != nil {
		return in, err
	}
	in.Transactions, in.BudgetLedger, in.Rates, in.WeekStart = view.Transactions, *view.Ledger, view.Rates, view.Period.WeekStart
	if in.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return in, err
	}
	if in.Tasks, err = kernel.List(r, kernel.Tasks); err != nil {
		return in, err
	}
	if in.Goals, err = kernel.List(r, kernel.Goals); err != nil {
		return in, err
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

// alerts returns stored alerts as they stand on the day of now.
func alerts(r kernel.Reader, now time.Time, items []notifyfeed.Item) ([]Alert, error) {
	if len(items) == 0 {
		return nil, nil
	}
	routes, err := loadRoutes(r)
	if err != nil {
		return nil, err
	}
	out := make([]Alert, 0, len(items))
	for _, item := range items {
		alert := Alert{
			ID: item.ID, RuleID: item.Rule(), Severity: severityOf(item.Severity), RaisedAt: time.Unix(item.At, 0),
			Read: item.Read, MemberID: item.MemberID, Link: notify.RouteFor(routes, item.ID), Why: item.Reason,
		}
		alert.Title, alert.Body = wording(item)
		if item.DueAt > 0 {
			alert.Due = time.Unix(item.DueAt, 0).UTC()
			alert.DaysLeft = dateutil.DaysBetween(dateutil.DayStart(now), alert.Due)
			alert.Body = notifyfeed.DueText(alert.DaysLeft)
		}
		target := notify.ParseTarget(item.ID)
		alert.About = About{Kind: target.Kind, ID: target.ID}
		if target.Kind == AboutTransaction {
			txn, _, err := kernel.Get(r, kernel.Transactions, target.ID)
			if err != nil {
				return nil, err
			}
			alert.About.Search = searchText(txn)
		}
		if settle := notify.ResolutionFor(item.ID); settle.Resolvable() {
			alert.Action = Action{Kind: settle.Kind, ID: settle.EntityID, Day: settle.Occurrence}
		}
		out = append(out, alert)
	}
	return out, nil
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

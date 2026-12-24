// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/notifyhistory"
)

// longestSnooze is the most days an alert can be hidden for.
const longestSnooze = 366

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the notifications area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditOwn, Plan: plan})
}

// edit changes the stored alerts in one command.
func (s service) edit(ctx context.Context, name string, change func(*kernel.Tx, []notifyfeed.Item) ([]notifyfeed.Item, error)) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		items, err := loadItems(tx)
		if err != nil {
			return err
		}
		if items, err = change(tx, items); err != nil {
			return err
		}
		return saveItems(tx, items)
	})
}

func (s service) Check(ctx context.Context) (Raised, error) {
	var raised Raised
	receipt, err := s.do(ctx, "notifications.check", func(tx *kernel.Tx) error {
		raised = Raised{}
		in, err := findInput(tx, tx.Now())
		if err != nil {
			return err
		}
		items, err := loadItems(tx)
		if err != nil {
			return err
		}
		delivered, err := loadDelivered(tx)
		if err != nil {
			return err
		}
		out := notifyfeed.Reconcile(items, delivered, notifyfeed.Find(in), in.Config.IsEnabled, tx.Now())
		if err := saveItems(tx, out.Items); err != nil {
			return err
		}
		if err := saveJSON(tx, deliveredKey, out.Delivered.Keys(), len(delivered) == 0 && len(out.Delivered) == 0); err != nil {
			return err
		}
		if err := archive(tx, out.Raised); err != nil {
			return err
		}
		raised.Quiet = in.Config.InQuietHours(tx.Now())
		raised.New, err = alerts(tx, tx.Now(), time.Time{}, out.Raised)
		for i := range raised.New {
			raised.New[i].New = true
		}
		return err
	})
	if err != nil {
		return Raised{}, err
	}
	raised.Receipt = receipt
	return raised, nil
}

func (s service) Post(ctx context.Context, note Note) (kernel.Receipt, error) {
	return s.do(ctx, "notifications.post", func(tx *kernel.Tx) error {
		var problems kernel.Problems
		if note.ID == "" || strings.Contains(note.ID, "@") || note.Title.Empty() {
			problems.Add("id", ProblemNote)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		past, err := loadArchive(tx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(past.Items, func(r notifyhistory.Record) bool { return r.ID == note.ID }) {
			return nil
		}
		items, err := loadItems(tx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(items, func(i notifyfeed.Item) bool { return i.ID == note.ID }) {
			return nil
		}
		item := notifyfeed.Item{
			ID: note.ID, Severity: string(note.Severity), At: tx.Now().Unix(),
			Title: note.Title.String(), TitleText: note.Title, Body: note.Body.String(), BodyText: note.Body,
		}
		if err := archive(tx, []notifyfeed.Item{item}); err != nil {
			return err
		}
		return saveItems(tx, append([]notifyfeed.Item{item}, items...))
	})
}

func (s service) SetRead(ctx context.Context, read bool, ids ...string) (kernel.Receipt, error) {
	return s.edit(ctx, "notifications.set-read", func(tx *kernel.Tx, items []notifyfeed.Item) ([]notifyfeed.Item, error) {
		for i := range items {
			if slices.Contains(ids, items[i].ID) {
				items[i].Read = read
			}
		}
		past, err := loadArchive(tx)
		if err != nil {
			return nil, err
		}
		for i := range past.Items {
			if slices.Contains(ids, past.Items[i].ID) {
				past.Items[i].Read = read
			}
		}
		return items, saveArchive(tx, past)
	})
}

func (s service) Snooze(ctx context.Context, days int, ids ...string) (kernel.Receipt, error) {
	return s.edit(ctx, "notifications.snooze", func(tx *kernel.Tx, items []notifyfeed.Item) ([]notifyfeed.Item, error) {
		var problems kernel.Problems
		if days < 1 || days > longestSnooze {
			problems.Add("days", ProblemDays, longestSnooze)
		}
		if err := problems.Err(); err != nil {
			return nil, err
		}
		until := dateutil.DayBegins(tx.Now(), days).Unix()
		for i := range items {
			if slices.Contains(ids, items[i].ID) {
				items[i].SnoozedUntil = until
			}
		}
		return items, nil
	})
}

func (s service) Dismiss(ctx context.Context, ids ...string) (Dismissed, error) {
	return s.dismiss(ctx, "notifications.dismiss", func(i notifyfeed.Item) bool { return slices.Contains(ids, i.ID) })
}

func (s service) DismissAll(ctx context.Context) (Dismissed, error) {
	return s.dismiss(ctx, "notifications.dismiss-all", func(notifyfeed.Item) bool { return true })
}

// dismiss removes the chosen alerts. Those raised by older versions of the app may not be in the
// history yet, so they are put there first.
func (s service) dismiss(ctx context.Context, name string, chosen func(notifyfeed.Item) bool) (Dismissed, error) {
	var gone []notifyfeed.Item
	receipt, err := s.edit(ctx, name, func(tx *kernel.Tx, items []notifyfeed.Item) ([]notifyfeed.Item, error) {
		gone = nil
		kept := make([]notifyfeed.Item, 0, len(items))
		for _, item := range items {
			if chosen(item) {
				gone = append(gone, item)
			} else {
				kept = append(kept, item)
			}
		}
		if err := archive(tx, gone); err != nil {
			return nil, err
		}
		return kept, remember(tx, gone)
	})
	if err != nil {
		return Dismissed{}, err
	}
	return Dismissed{Receipt: receipt, Count: len(gone), items: gone}, nil
}

func (s service) Restore(ctx context.Context, dismissed Dismissed) (kernel.Receipt, error) {
	return s.edit(ctx, "notifications.restore", func(tx *kernel.Tx, items []notifyfeed.Item) ([]notifyfeed.Item, error) {
		for _, item := range dismissed.items {
			if !slices.ContainsFunc(items, func(i notifyfeed.Item) bool { return i.ID == item.ID }) {
				items = append(items, item)
			}
		}
		slices.SortStableFunc(items, notifyfeed.NewestFirst)
		return notifyfeed.Trim(items), nil
	})
}

func (s service) Visit(ctx context.Context, wins ...string) (kernel.Receipt, error) {
	return s.do(ctx, "notifications.visit", func(tx *kernel.Tx) error {
		seen, err := loadSeenWins(tx)
		if err != nil {
			return err
		}
		before := len(seen)
		for _, key := range wins {
			if key = strings.TrimSpace(key); key != "" && !slices.Contains(seen, key) {
				seen = append(seen, key)
			}
		}
		if len(seen) != before {
			if err := kernel.SetValue(tx, kernel.Values, winsKey, strings.Join(seen, "\n")); err != nil {
				return err
			}
		}
		return kernel.SetValue(tx, kernel.Values, visitKey, strconv.FormatInt(tx.Now().Unix(), 10))
	})
}

func (s service) ClearHistory(ctx context.Context) (kernel.Receipt, error) {
	return s.do(ctx, "notifications.clear-history", func(tx *kernel.Tx) error {
		return saveArchive(tx, notifyhistory.Archive{})
	})
}

// remember marks alerts as delivered, so that a Check does not raise them again.
func remember(tx *kernel.Tx, items []notifyfeed.Item) error {
	log, err := loadDelivered(tx)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Rule() != "" {
			log.Mark(item.ID)
		}
	}
	return saveJSON(tx, deliveredKey, log.Keys(), len(log) == 0)
}

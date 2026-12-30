// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/notifyhistory"
)

// longestSnooze is the most days an alert can be hidden for.
const longestSnooze = 366

type service struct {
	k     *kernel.Kernel
	cache *cache
}

var _ API = service{}

// New returns the notifications area on k.
func New(k *kernel.Kernel) API { return service{k: k, cache: &cache{}} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditOwn, Plan: plan})
}

// edit changes the stored alerts in one command.
func (s service) edit(ctx context.Context, name string, change func(*kernel.Tx, []notifyfeed.Item) ([]notifyfeed.Item, error)) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		items, err := s.storedItems(tx)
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
		now, version := tx.Now(), tx.Version()
		if cfg, ok := s.cache.checked(version, now); ok {
			raised.Quiet = cfg.InQuietHours(now)
			return nil
		}
		in, err := findInput(tx, now)
		if err != nil {
			return err
		}
		items, err := s.storedItems(tx)
		if err != nil {
			return err
		}
		delivered, err := s.delivered(tx)
		if err != nil {
			return err
		}
		answers, err := loadAnswers(tx)
		if err != nil {
			return err
		}
		kept := notifyfeed.Kept{Items: items, Delivered: delivered, Answers: answers}
		out := notifyfeed.Reconcile(kept, notifyfeed.Find(in), in.Config.IsEnabled, now)
		if err := keepWhose(tx, items, out.Items); err != nil {
			return err
		}
		changed, err := saveKept(tx, kept, out.Kept)
		if err != nil {
			return err
		}
		if err := archive(tx, out.Raised); err != nil {
			return err
		}
		s.cache.ran(version, now, in, !changed && len(out.Raised) == 0)
		raised.Quiet = in.Config.InQuietHours(now)
		raised.New, err = alerts(tx, now, time.Time{}, out.Raised)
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

// saveKept stores what a check changed, and reports whether it changed anything.
func saveKept(tx *kernel.Tx, was, next notifyfeed.Kept) (bool, error) {
	changed := false
	if !sameItems(was.Items, next.Items) {
		changed = true
		if err := saveJSON(tx, itemsKey, next.Items, len(next.Items) == 0); err != nil {
			return false, err
		}
	}
	if !maps.Equal(was.Delivered, next.Delivered) {
		changed = true
		if err := saveJSON(tx, deliveredKey, next.Delivered.Keys(), len(was.Delivered) == 0 && len(next.Delivered) == 0); err != nil {
			return false, err
		}
	}
	if !maps.EqualFunc(was.Answers, next.Answers, notifyfeed.Answer.Same) {
		changed = true
		if err := saveAnswers(tx, next.Answers); err != nil {
			return false, err
		}
	}
	return changed, nil
}

func sameItems(a, b []notifyfeed.Item) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameItem(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameItem(a, b notifyfeed.Item) bool {
	if a.ID != b.ID || a.Title != b.Title || a.Body != b.Body || a.At != b.At || a.Read != b.Read ||
		a.Severity != b.Severity || a.SnoozedUntil != b.SnoozedUntil || a.DueAt != b.DueAt ||
		a.From != b.From || a.To != b.To || a.MemberID != b.MemberID || a.Subject != b.Subject ||
		!sameText(a.TitleText, b.TitleText) || !sameText(a.BodyText, b.BodyText) || !sameReason(a.Reason, b.Reason) {
		return false
	}
	if (a.Amount == nil) != (b.Amount == nil) {
		return false
	}
	return a.Amount == nil || *a.Amount == *b.Amount
}

func sameReason(a, b notify.Reason) bool {
	return a.EntityHref == b.EntityHref &&
		sameText(a.Trigger, b.Trigger) &&
		sameText(a.Threshold, b.Threshold) &&
		sameText(a.Observed, b.Observed) &&
		sameText(a.EntityLabel, b.EntityLabel)
}

func sameText(a, b copytext.Text) bool {
	if a.Key != b.Key || a.Fallback != b.Fallback || len(a.Args) != len(b.Args) {
		return false
	}
	for i := range a.Args {
		if !sameArg(a.Args[i], b.Args[i]) {
			return false
		}
	}
	return true
}

func sameArg(a, b any) bool {
	if as, aok := a.(string); aok {
		bs, bok := b.(string)
		return bok && as == bs
	}
	if ai, aok := asInt64(a); aok {
		bi, bok := asInt64(b)
		return bok && ai == bi
	}
	return reflect.DeepEqual(a, b)
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case int32:
		return int64(n), true
	default:
		return 0, false
	}
}

func (s service) Post(ctx context.Context, note Note) (kernel.Receipt, error) {
	return s.do(ctx, "notifications.post", func(tx *kernel.Tx) error {
		if !slices.Contains([]Severity{Info, Warning, Critical}, note.Severity) {
			return kernel.ErrInvalid
		}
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
		items, err := s.storedItems(tx)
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
		return kept, s.remember(tx, gone)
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
		return items, nil
	})
}

func (s service) Visit(ctx context.Context, wins ...string) (kernel.Receipt, error) {
	return s.do(ctx, "notifications.visit", func(tx *kernel.Tx) error {
		seen, err := loadSeenWins(tx)
		if err != nil {
			return err
		}
		before := slices.Clone(seen)
		if seen, err = renewSeen(tx, tx.Now(), seen); err != nil {
			return err
		}
		for _, key := range wins {
			if key = strings.TrimSpace(key); key != "" && !slices.Contains(seen, key) {
				seen = append(seen, key)
			}
		}
		if !slices.Equal(seen, before) {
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

// remember marks alerts as delivered and dismissed, so that a Check does not raise them again, also when
// their reason ends and an Undo brings it back.
func (s service) remember(tx *kernel.Tx, items []notifyfeed.Item) error {
	log, err := s.delivered(tx)
	if err != nil {
		return err
	}
	answers, err := loadAnswers(tx)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Rule() != "" {
			log.Mark(item.ID)
			answers.Dismiss(item, tx.Now())
		}
	}
	if err := saveAnswers(tx, answers); err != nil {
		return err
	}
	return saveJSON(tx, deliveredKey, log.Keys(), len(log) == 0)
}

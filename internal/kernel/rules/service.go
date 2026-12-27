// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the rules area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "rules.add", func(tx *kernel.Tx) error {
		return save(tx, draft, rules.Rule{}, func(h *household, r rules.Rule) error { return add(tx, h, r) })
	})
}

func (s service) Edit(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "rules.edit", func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Rules, draft.ID, draft.Stamp)
		if err != nil {
			return err
		}
		return save(tx, draft, before, func(_ *household, r rules.Rule) error { return kernel.Put(tx, kernel.Rules, r) })
	})
}

const problemDuplicate = "rules.problem.duplicate"

// save stages a rule, the category it needs and what it changes on saved transactions.
func save(tx *kernel.Tx, draft Draft, before rules.Rule, put func(*household, rules.Rule) error) error {
	h, err := load(tx, tx.Now(), tx.Today())
	if err != nil {
		return err
	}
	r, category, err := h.rule(draft, before)
	if err != nil {
		return err
	}
	if r.Idle() {
		var problems kernel.Problems
		problems.Add("category", ProblemDoes)
		return problems.Err()
	}
	if slices.ContainsFunc(h.Rules, func(other rules.Rule) bool { return other.ID != r.ID && rules.Same(other, r) }) {
		var problems kernel.Problems
		problems.Add("text", problemDuplicate)
		return problems.Err()
	}
	if category != nil {
		if err := kernel.Create(tx, kernel.Categories, *category); err != nil {
			return err
		}
	}
	if err := put(h, r); err != nil {
		return err
	}
	return filePast(tx, Past{RuleID: r.ID, How: draft.Past})
}

// add stages a new rule in its place.
func add(tx *kernel.Tx, h *household, r rules.Rule) error {
	if _, ok := h.find(r.ID); ok { // submitted twice, or the id belongs to another rule
		return kernel.Create(tx, kernel.Rules, r, func(r *rules.Rule) { r.Order = 0 })
	}
	staged, _ := rules.Add(h.Rules, r, h.Currency)
	return putAll(tx, staged)
}

func putAll(tx *kernel.Tx, rs []rules.Rule) error {
	for _, r := range rs {
		if err := kernel.Put(tx, kernel.Rules, r); err != nil {
			return err
		}
	}
	return nil
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "rules.remove", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Rules, id); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Rules, id)
		return err
	})
}

func (s service) Move(ctx context.Context, id, beforeID string) (kernel.Receipt, error) {
	return s.do(ctx, "rules.move", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Rules, id); err != nil {
			return err
		}
		if beforeID != "" {
			if _, err := kernel.Require(tx, kernel.Rules, beforeID); err != nil {
				return err
			}
		}
		rs, err := kernel.List(tx, kernel.Rules)
		if err != nil {
			return err
		}
		return putAll(tx, rules.Move(rs, id, beforeID))
	})
}

func (s service) FilePast(ctx context.Context, past Past) (kernel.Receipt, error) {
	return s.do(ctx, "rules.filePast", func(tx *kernel.Tx) error {
		if past.RuleID != "" {
			if _, err := kernel.Require(tx, kernel.Rules, past.RuleID); err != nil {
				return err
			}
		}
		return filePast(tx, past)
	})
}

func filePast(tx *kernel.Tx, past Past) error {
	if past.How == Leave {
		return nil
	}
	h, err := loadFrom(tx, tx.Now(), tx.Today(), past.first(tx.Today()))
	if err != nil {
		return err
	}
	for _, t := range h.from(past.first(h.today)) {
		filed, changed := h.filer.Refile(t, ruleapply.How(past.How), past.RuleID)
		if !changed {
			continue
		}
		if err := kernel.Put(tx, kernel.Transactions, filed); err != nil {
			return err
		}
	}
	return nil
}

func (p Past) first(today time.Time) time.Time {
	switch p.Since {
	case ThisYear:
		return time.Date(today.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	case LastTwelveMonths:
		return yearAgo(today)
	default:
		return time.Time{}
	}
}

var tryPastDeps = []string{
	kernel.SettingsTable,
	kernel.Rules.Table(),
	kernel.Categories.Table(),
	kernel.Accounts.Table(),
	kernel.Members.Table(),
	kernel.PayeeAliases.Table(),
	kernel.Transactions.Table(),
}

func clonePastTrial(in PastTrial) PastTrial {
	out := in
	if in.List != nil {
		out.List = make([]Changed, len(in.List))
		for i, item := range in.List {
			item.Does.Tags = slices.Clone(item.Does.Tags)
			out.List[i] = item
		}
	}
	return out
}

func tryPastCached(r kernel.Reader, now, today time.Time, past Past) (PastTrial, error) {
	key := dateutil.DayZoneKey(now) + "\x00" + past.RuleID + "\x00" + string(past.Since) + "\x00" + string(past.How)
	return kernel.Cached(r, "rules.tryPast", key, tryPastDeps, clonePastTrial, func() (PastTrial, error) {
		if past.RuleID != "" {
			if _, err := kernel.Require(r, kernel.Rules, past.RuleID); err != nil {
				return PastTrial{}, err
			}
		}
		h, err := loadFrom(r, now, today, past.first(today))
		if err != nil {
			return PastTrial{}, err
		}
		return h.tryPast(past), nil
	})
}

func (s service) TryPast(ctx context.Context, past Past) (PastTrial, error) {
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (PastTrial, error) {
		return tryPastCached(r, now, today, past)
	})
}

func (h *household) tryPast(past Past) PastTrial {
	var out PastTrial
	now := make(map[string]bool)
	fillOnly := ruleapply.How(past.How) == ruleapply.FillIn
	for _, t := range h.from(past.first(h.today)) {
		filed, changed := h.filer.Refile(t, ruleapply.FillIn, past.RuleID)
		if changed {
			out.Fillable++
		}
		if past.How == Leave {
			continue
		}
		if !fillOnly {
			filed, changed = h.filer.Refile(t, ruleapply.How(past.How), past.RuleID)
		}
		if !changed {
			continue
		}
		out.Changes++
		out.List = append(out.List, Changed{Transaction: h.transaction(t), Does: h.difference(t, filed)})
		if t.CategoryID != "" {
			now[t.CategoryID] = true
			if filed.CategoryID != t.CategoryID {
				out.Replaced++
			}
		}
	}
	if len(now) >= wide {
		out.Categories = len(now)
	}
	return out
}

// difference says what a pass makes of a transaction.
func (h *household) difference(t, filed domain.Transaction) Does {
	var addedTags []string
	for _, tag := range filed.Tags {
		if !slices.Contains(t.Tags, tag) {
			addedTags = append(addedTags, tag)
		}
	}
	out := Does{Tags: addedTags, Reviewed: filed.Reviewed && !t.Reviewed, LeaveOut: filed.ExcludeFromReports && !t.ExcludeFromReports}
	if filed.CategoryID != t.CategoryID {
		out.Category = h.category(filed.CategoryID)
	}
	if t.IsUnassigned() {
		out.Member = choice(h.members, filed.PrimaryOwner())
	}
	if filed.BillAccountID != t.BillAccountID {
		out.Pays = choice(h.accounts, filed.BillAccountID)
	}
	if filed.Desc != t.Desc {
		out.Rename = filed.Desc
	}
	return out
}

// wide is in how many categories the transactions of a rule are when it may fit too much.
const wide = 3

func (s service) Try(ctx context.Context, draft Draft) (Trial, error) {
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Trial, error) {
		h, err := load(r, now, today)
		if err != nil {
			return Trial{}, err
		}
		before, saved := h.find(draft.ID)
		rule, category, err := h.rule(draft, before)
		if err != nil {
			return Trial{}, err
		}
		if rule.ID == "" {
			rule.ID = unsaved
		}
		if category != nil {
			h.Categories = append(slices.Clip(h.Categories), *category)
			h.categories[category.ID] = *category
		}
		out := h.fits(rule)
		staged := []rules.Rule{rule}
		if !saved {
			var above string
			staged, above = rules.Add(h.Rules, rule, h.Currency)
			if other, ok := h.find(above); ok && !rule.Idle() {
				out.Above = other.Limits(h.Currency).Text
			}
		}
		out.Past = h.with(replaced(h.Rules, staged)).tryPast(Past{RuleID: rule.ID, How: draft.Past})
		return out, nil
	})
}

// unsaved is the id of a tried rule that has none yet.
const unsaved = "unsaved"

// replaced returns the rules after some of them were saved.
func replaced(rs, staged []rules.Rule) []rules.Rule {
	out := slices.DeleteFunc(slices.Clone(rs), func(r rules.Rule) bool {
		return slices.ContainsFunc(staged, func(s rules.Rule) bool { return s.ID == r.ID })
	})
	return append(out, staged...)
}

// named is how many merchants a trial names.
const named = 3

// fits says what a rule fits, whatever the others do.
func (h *household) fits(r rules.Rule) Trial {
	var out Trial
	for _, t := range h.lately() {
		if !r.Fits(h.filer.Facts(t), h.Currency) {
			continue
		}
		out.Fits++
		out.Fitting = append(out.Fitting, h.transaction(t))
		name := h.shown(t)
		known := slices.ContainsFunc(out.Names, func(n string) bool { return strings.EqualFold(n, name) })
		if name != "" && !known && len(out.Names) < named {
			out.Names = append(out.Names, name)
		}
	}
	return out
}

// SPDX-License-Identifier: MIT

package rules

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// rawKey is what a name on statements is compared by.
func rawKey(raw string) string { return strings.ToLower(strings.TrimSpace(raw)) }

// statementPayee returns what a transaction says on statements, falling back to its description
// when it has no payee.
func statementPayee(t domain.Transaction) string {
	return cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
}

// sameRaw reports whether two names are for the same text on statements.
func sameRaw(a, b domain.PayeeAlias) bool {
	return rawKey(a.RawPayee) != "" && rawKey(a.RawPayee) == rawKey(b.RawPayee)
}

func (s service) Names(ctx context.Context, search string) (Names, error) {
	canEdit := s.k.Allows(kernel.EditRecords)
	search = strings.ToLower(strings.TrimSpace(search))
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Names, error) {
		saved, err := kernel.List(r, kernel.PayeeAliases)
		if err != nil {
			return Names{}, err
		}
		count := make(map[string]int)
		if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
			if key := rawKey(statementPayee(t)); key != "" {
				count[key]++
			}
			return nil
		}); err != nil {
			return Names{}, err
		}
		out := Names{CanEdit: canEdit, Count: len(saved)}
		for _, n := range saved {
			if strings.Contains(strings.ToLower(n.Display), search) || strings.Contains(strings.ToLower(n.RawPayee), search) {
				out.Names = append(out.Names, NameRow{ID: n.ID, Raw: n.RawPayee, Shown: n.Display, Transactions: count[rawKey(n.RawPayee)]})
			}
		}
		out.Matching = len(out.Names)
		slices.SortFunc(out.Names, func(a, b NameRow) int {
			return byName(Choice{ID: a.ID, Name: a.Shown}, Choice{ID: b.ID, Name: b.Shown})
		})
		return out, nil
	})
}

func (s service) Name(ctx context.Context, id string) (NameDetails, error) {
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (NameDetails, error) {
		if id == "" {
			h, err := load(r, now, today)
			if err != nil {
				return NameDetails{}, err
			}
			named := make(map[string]bool)
			for _, n := range h.Names {
				named[rawKey(n.RawPayee)] = true
			}
			raw := h.merchants(statementPayee)
			return NameDetails{Merchants: slices.DeleteFunc(raw, func(c Choice) bool { return named[rawKey(c.ID)] })}, nil
		}
		name, err := kernel.Require(r, kernel.PayeeAliases, id)
		if err != nil {
			return NameDetails{}, err
		}
		stamp, err := kernel.StampOf(r, kernel.PayeeAliases, id)
		out := NameDetails{Draft: NameDraft{ID: id, Stamp: stamp, Raw: name.RawPayee, Shown: name.Display}}
		for _, old := range slices.Backward(name.History) {
			out.Earlier = append(out.Earlier, EarlierName{Name: old.Display, Until: dateutil.DayStart(old.At)})
		}
		return out, err
	})
}

func (s service) TryName(ctx context.Context, name NameDraft) (int, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (int, error) {
		saved, err := kernel.List(r, kernel.PayeeAliases)
		if err != nil {
			return 0, err
		}
		now, count := payeealias.NewResolver(saved), 0
		raw, shown := rawKey(name.Raw), strings.TrimSpace(name.Shown)
		if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
			text := statementPayee(t)
			if raw != "" && shown != "" && rawKey(text) == raw && now.Resolve(text) != shown {
				count++
			}
			return nil
		}); err != nil {
			return 0, err
		}
		return count, nil
	})
}

func (s service) SaveName(ctx context.Context, draft NameDraft) (kernel.Receipt, error) {
	return s.do(ctx, "rules.saveName", func(tx *kernel.Tx) error {
		raw, shown := strings.TrimSpace(draft.Raw), strings.TrimSpace(draft.Shown)
		var problems kernel.Problems
		if shown == "" {
			problems.Add("shown", ProblemShown)
		}
		if draft.Stamp != "" {
			name, err := kernel.RequireStamp(tx, kernel.PayeeAliases, draft.ID, draft.Stamp)
			if err != nil {
				return err
			}
			if err := problems.Err(); err != nil || name.Display == shown {
				return err
			}
			if before := strings.TrimSpace(name.Display); before != "" && !strings.EqualFold(before, shown) {
				name.History = append(slices.Clip(name.History), domain.PayeeAliasRename{Display: before, At: tx.Now()})
			}
			name.Display = shown
			return kernel.Put(tx, kernel.PayeeAliases, name)
		}
		saved, err := kernel.List(tx, kernel.PayeeAliases)
		if err != nil {
			return err
		}
		if raw == "" {
			problems.Add("raw", ProblemRaw)
		}
		name := domain.PayeeAlias{ID: draft.ID, RawPayee: raw, Display: shown, CreatedAt: tx.Now()}
		if other, taken := kernel.Twin(kernel.PayeeAliases, domain.PayeeAlias{}, name, saved, sameRaw); taken {
			problems.Add("raw", ProblemNameTaken, other.Display)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.PayeeAliases, name, func(n *domain.PayeeAlias) { n.CreatedAt = time.Time{} })
	})
}

func (s service) RemoveName(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "rules.removeName", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.PayeeAliases, id); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.PayeeAliases, id)
		return err
	})
}

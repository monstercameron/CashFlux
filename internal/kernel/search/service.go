// SPDX-License-Identifier: MIT

package search

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the search area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Names(ctx context.Context) ([]Named, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Named, error) {
		var out []Named
		for _, read := range []func(kernel.Reader) ([]Named, error){
			named(kernel.Accounts, func(a domain.Account) Named { return Named{Account, a.ID, a.Name, a.Archived} }),
			func(r kernel.Reader) ([]Named, error) {
				all, err := kernel.List(r, kernel.Budgets)
				var out []Named
				for _, b := range all {
					if b.EndedOn.IsZero() {
						out = append(out, Named{Kind: Budget, ID: b.ID, Name: b.Name})
					}
				}
				return out, err
			},
			named(kernel.Goals, func(g domain.Goal) Named { return Named{Goal, g.ID, g.Name, g.Archived} }),
			named(kernel.Recurring, func(b domain.Recurring) Named { return Named{Kind: Bill, ID: b.ID, Name: b.Label} }),
			named(kernel.Tasks, openTask),
			named(kernel.Events, func(e domain.Event) Named { return Named{Kind: Event, ID: e.ID, Name: e.Name} }),
			named(kernel.Categories, func(c domain.Category) Named { return Named{Kind: Category, ID: c.ID, Name: c.Name} }),
		} {
			part, err := read(r)
			if err != nil {
				return nil, err
			}
			out = append(out, part...)
		}
		return out, nil
	})
}

// openTask leaves the name of a task that is done empty, and with it the task out.
func openTask(t domain.Task) Named {
	if t.Status == domain.StatusDone {
		return Named{}
	}
	return Named{Kind: Task, ID: t.ID, Name: t.Title}
}

// named reads one collection in the order of Names. Nobody can find a record without a name.
func named[T any](c kernel.Collection[T], of func(T) Named) func(kernel.Reader) ([]Named, error) {
	return func(r kernel.Reader) ([]Named, error) {
		records, err := kernel.List(r, c)
		if err != nil {
			return nil, err
		}
		out := make([]Named, 0, len(records))
		for _, record := range records {
			n := of(record)
			if n.Name = strings.TrimSpace(n.Name); n.Name != "" {
				out = append(out, n)
			}
		}
		slices.SortStableFunc(out, func(a, b Named) int {
			if a.Closed != b.Closed {
				if a.Closed {
					return 1
				}
				return -1
			}
			return cmp.Or(strings.Compare(fold(a.Name), fold(b.Name)), strings.Compare(a.Name, b.Name))
		})
		return out, nil
	}
}

// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// HasFiles reports whether the host supports the files and erase sections without
// running household integrity checks.
func (s service) HasFiles(ctx context.Context) error {
	if probe, ok := s.Host.(interface{ HasFiles(context.Context) error }); ok {
		return probe.HasFiles(ctx)
	}
	_, err := s.Host.Safety(ctx)
	return err
}

// Safety adds what the household's records say to what the device knows.
func (s service) Safety(ctx context.Context) (Safety, error) {
	out, err := s.Host.Safety(ctx)
	if err != nil {
		return Safety{}, err
	}
	found, err := s.Checks(ctx)
	if err != nil {
		return Safety{}, err
	}
	out.Today, out.CanEdit, out.Findings = dateutil.DayStart(s.k.Now()), s.canEdit(), len(found)
	return out, nil
}

// Checks adds the records that contradict each other to the files that are not on the device.
func (s service) Checks(ctx context.Context) ([]Finding, error) {
	files, err := s.Host.Checks(ctx)
	if err != nil {
		return nil, err
	}
	today := dateutil.DayStart(s.k.Now())
	records, err := kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Finding, error) { return check(r, today) })
	return append(records, files...), err
}

// Accept, GoBack and StartSample replace the household, which takes the right to change it.
func (s service) Accept(ctx context.Context, incomingID string) (*Copy, error) {
	if !s.canEdit() {
		return nil, s.k.Actor().Refusal()
	}
	return s.Host.Accept(ctx, incomingID)
}

func (s service) GoBack(ctx context.Context, copyID string) (Copy, error) {
	if !s.canEdit() {
		return Copy{}, s.k.Actor().Refusal()
	}
	return s.Host.GoBack(ctx, copyID)
}

func (s service) StartSample(ctx context.Context) (*Copy, error) {
	if !s.canEdit() {
		return nil, s.k.Actor().Refusal()
	}
	return s.Host.StartSample(ctx)
}

// findings puts together what is wrong with several records in the same way.
type findings struct {
	order []string
	all   map[string]*Finding
}

// add counts a record that is wrong in this way because of what. The first one gives its name.
func (f *findings) add(kind FindingKind, what, name, href string) {
	id := string(kind) + ":" + what
	if known := f.all[id]; known != nil {
		known.Count++
		return
	}
	f.order = append(f.order, id)
	f.all[id] = &Finding{ID: id, Kind: kind, Name: strings.TrimSpace(name), Count: 1, Href: href}
}

// check looks through the records. One that is missing is found once for all that point to it.
func check(r kernel.Reader, today time.Time) ([]Finding, error) {
	books, err := kernelread.Books(r, today)
	if err != nil {
		return nil, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	account, category, member := ids(books.Accounts, func(v domain.Account) string { return v.ID }),
		ids(categories, func(v domain.Category) string { return v.ID }), ids(members, func(v domain.Member) string { return v.ID })
	found := findings{all: make(map[string]*Finding)}
	for _, t := range books.Transactions {
		name := cmp.Or(strings.TrimSpace(t.Payee), t.Desc)
		if !account[t.AccountID] {
			found.add(FindingNoAccount, t.AccountID, name, "/transactions")
		}
		if t.CategoryID != "" && !category[t.CategoryID] {
			found.add(FindingNoCategory, t.CategoryID, name, "/transactions")
		}
		if len(t.Splits) > 0 {
			for _, id := range categoriesOf(t) {
				if id != t.CategoryID && !category[id] {
					found.add(FindingNoCategory, id, name, "/transactions")
				}
			}
		}
		if len(t.MemberIDs) == 0 {
			if belongs(t.MemberID) && !member[t.MemberID] {
				found.add(FindingNoMember, t.MemberID, name, "/transactions")
			}
		} else {
			for _, id := range slices.Compact(slices.Sorted(slices.Values(append([]string{t.MemberID}, t.MemberIDs...)))) {
				if belongs(id) && !member[id] {
					found.add(FindingNoMember, id, name, "/transactions")
				}
			}
		}
	}
	for _, each := range integrity.Run(books) {
		switch each.Check {
		case integrity.CheckTransferOrphan:
			found.add(FindingHalf, each.EntityID, each.Name, "/transactions")
		case integrity.CheckPaidTwice:
			found.add(FindingPaidTwice, occurrenceItem(each.EntityID), each.Name, "/recurring")
		}
	}
	for _, a := range books.Accounts {
		if belongs(a.OwnerID) && !member[a.OwnerID] {
			found.add(FindingNoMember, a.OwnerID, a.Name, "/accounts")
		}
		unnamed(&found, a.ID, a.Name, "/accounts")
	}
	for _, b := range books.Budgets {
		if !b.IsSaving() && len(b.TrackedTags) == 0 && !category[b.CategoryID] && !slices.ContainsFunc(b.CategoryIDs, func(id string) bool { return category[id] }) {
			found.add(FindingEmptyBudget, b.ID, b.Name, "/budgets")
		}
		unnamed(&found, b.ID, b.Name, "/budgets")
	}
	for _, g := range books.Goals {
		unnamed(&found, g.ID, g.Name, "/goals")
	}
	for _, c := range categories {
		unnamed(&found, c.ID, c.Name, "/categories")
	}
	var out []Finding
	for _, id := range found.order {
		out = append(out, *found.all[id])
	}
	return out, nil
}

// occurrenceItem returns the recurring item id of an occurrence key ("id|yyyy-mm-dd").
func occurrenceItem(entityID string) string {
	if at := strings.LastIndex(entityID, "|"); at > 0 {
		return entityID[:at]
	}
	return entityID
}

func unnamed(found *findings, id, name, href string) {
	if strings.TrimSpace(name) == "" {
		found.add(FindingUnnamed, id, "", href)
	}
}

// belongs reports whether an owner is a member and not the whole household.
func belongs(id string) bool { return id != "" && id != domain.GroupOwnerID }

func categoriesOf(t domain.Transaction) []string {
	out := []string{t.CategoryID}
	for _, split := range t.Splits {
		out = append(out, split.CategoryID)
	}
	slices.Sort(out)
	return slices.DeleteFunc(slices.Compact(out), func(id string) bool { return id == "" })
}

func ids[T any](values []T, id func(T) string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[id(value)] = true
	}
	return out
}

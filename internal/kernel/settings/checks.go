// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
)

// Prober says cheaply whether the host has the parts that some sections are about: nil, or the reason
// why not. The area of this package has it; it is apart from API so that a stand-in for the area need not.
type Prober interface {
	HasFiles(ctx context.Context) error
	HasBooks(ctx context.Context) error
}

var _ Prober = service{}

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
	found = slices.DeleteFunc(found, func(f Finding) bool { return f.Kind.Calm() })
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

// Unusable returns what is saved and cannot be right, for the message above every page.
func (s service) Unusable(ctx context.Context) ([]Wrong, error) {
	today := dateutil.DayStart(s.k.Now())
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Wrong, error) { return unusable.Of(r, today) })
}

// Renew removes a saved value that nobody can read.
func (s service) Renew(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.change(ctx, "renew", func(tx *kernel.Tx) error { return unusable.Renew(tx, name) })
}

// SyncStatus adds whether the active member may change the household's sync settings.
func (s service) SyncStatus(ctx context.Context) (SyncStatus, error) {
	out, err := s.Host.SyncStatus(ctx)
	if err != nil {
		return SyncStatus{}, err
	}
	out.CanEdit = s.canEdit()
	return out, nil
}

// Accept, GoBack, StartSample, RemoveCopy and RemoveOldWebKey change the household's data or safety
// copies, which takes the right to change it.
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

func (s service) RemoveCopy(ctx context.Context, copyID string) error {
	if !s.canEdit() {
		return s.k.Actor().Refusal()
	}
	return s.Host.RemoveCopy(ctx, copyID)
}

func (s service) RemoveOldWebKey(ctx context.Context) error {
	if !s.canEdit() {
		return s.k.Actor().Refusal()
	}
	return s.Host.RemoveOldWebKey(ctx)
}

// Handed records the backup on this device only when the active member may not change the household's
// settings, so a viewer can still take a backup without mutating the shared dataset.
func (s service) Handed(ctx context.Context, fileID string) error {
	if !s.canEdit() {
		if local, ok := s.Host.(interface {
			HandedLocal(context.Context, string) error
		}); ok {
			return local.HandedLocal(ctx, fileID)
		}
		return nil
	}
	return s.Host.Handed(ctx, fileID)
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
	txnByID := checkTransactions(&found, books.Transactions, account, category, member)
	for _, each := range integrity.Run(books) {
		switch each.Check {
		case integrity.CheckTransferOrphan:
			found.add(FindingHalf, each.EntityID, each.Name, txnLink(each.EntityID, txnByID))
		case integrity.CheckTransferExtras:
			found.add(FindingTransferExtras, each.EntityID, txnName(each, txnByID), txnLink(each.EntityID, txnByID))
		case integrity.CheckSplitCategory:
			found.add(FindingSplitCategory, each.EntityID, txnName(each, txnByID), txnLink(each.EntityID, txnByID))
		case integrity.CheckCategoryDirection:
			found.add(FindingCategoryDirection, each.EntityID, txnName(each, txnByID), txnLink(each.EntityID, txnByID))
		case integrity.CheckMoneyBackCategory:
			found.add(FindingMoneyBackCategory, each.EntityID, txnName(each, txnByID), txnLink(each.EntityID, txnByID))
		case integrity.CheckPaidTwice:
			itemID := occurrenceItem(each.EntityID)
			found.add(FindingPaidTwice, itemID, each.Name, recordHref("/recurring", itemID))
		}
	}
	for _, a := range books.Accounts {
		href := recordHref("/accounts", a.ID)
		if belongs(a.OwnerID) && !member[a.OwnerID] {
			found.add(FindingNoMember, a.OwnerID, a.Name, href)
		}
		unnamed(&found, a.ID, a.Name, href)
	}
	for _, b := range books.Budgets {
		href := recordHref("/budgets", b.ID)
		if !b.IsSaving() && len(b.TrackedTags) == 0 && !category[b.CategoryID] && !slices.ContainsFunc(b.CategoryIDs, func(id string) bool { return category[id] }) {
			found.add(FindingEmptyBudget, b.ID, b.Name, href)
		}
		unnamed(&found, b.ID, b.Name, href)
	}
	for _, g := range books.Goals {
		unnamed(&found, g.ID, g.Name, recordHref("/goals", g.ID))
	}
	for _, c := range categories {
		unnamed(&found, c.ID, c.Name, recordHref("/categories", c.ID))
	}
	wrong, err := unusable.Of(r, today)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, thing := range wrong {
		next := Finding{ID: string(FindingWrong) + ":" + string(thing.Kind) + ":" + thing.ID, Kind: FindingWrong, Name: thing.Name, Count: 1, Wrong: &thing}
		switch thing.Kind {
		case WrongRate:
			next.Href = "/settings?view=currencies&open=" + url.QueryEscape(thing.ID)
		case unusable.Entry:
			next.Href = txnLink(thing.ID, txnByID)
		case unusable.Goal:
			next.Href = recordHref("/goals", thing.ID)
		case unusable.Waiting:
			next.Href = "/allocate"
		case unusable.Budget:
			next.Href = recordHref("/budgets", thing.ID)
		}
		out = append(out, next)
	}
	for _, id := range found.order {
		out = append(out, *found.all[id])
	}
	return out, nil
}

func checkTransactions(found *findings, txns []domain.Transaction, account, category, member map[string]bool) map[string]domain.Transaction {
	byID := make(map[string]domain.Transaction, len(txns))
	for _, t := range txns {
		byID[t.ID] = t
		name, href := cmp.Or(strings.TrimSpace(t.Payee), t.Desc), txnHref(t)
		if !account[t.AccountID] {
			found.add(FindingNoAccount, t.AccountID, name, href)
		}
		if t.CategoryID != "" && !category[t.CategoryID] {
			found.add(FindingNoCategory, t.CategoryID, name, href)
		}
		if len(t.Splits) > 0 {
			for _, id := range categoriesOf(t) {
				if id != t.CategoryID && !category[id] {
					found.add(FindingNoCategory, id, name, href)
				}
			}
		}
		if len(t.MemberIDs) == 0 {
			if belongs(t.MemberID) && !member[t.MemberID] {
				found.add(FindingNoMember, t.MemberID, name, href)
			}
		} else {
			for _, id := range slices.Compact(slices.Sorted(slices.Values(append([]string{t.MemberID}, t.MemberIDs...)))) {
				if belongs(id) && !member[id] {
					found.add(FindingNoMember, id, name, href)
				}
			}
		}
	}
	return byID
}

func recordHref(path, id string) string {
	if id == "" {
		return path
	}
	return path + "?open=" + url.QueryEscape(id)
}

func txnHref(t domain.Transaction) string {
	if t.ID == "" {
		return "/transactions"
	}
	if t.Date.IsZero() {
		return recordHref("/transactions", t.ID)
	}
	return "/transactions?month=" + t.Date.Format("2006-01") + "&open=" + url.QueryEscape(t.ID)
}

func txnLink(id string, byID map[string]domain.Transaction) string {
	if t, ok := byID[id]; ok {
		return txnHref(t)
	}
	return recordHref("/transactions", id)
}

func txnName(each integrity.Finding, byID map[string]domain.Transaction) string {
	if t, ok := byID[each.EntityID]; ok {
		return cmp.Or(strings.TrimSpace(t.Payee), t.Desc, each.Name)
	}
	return each.Name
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

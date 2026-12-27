// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// plan works out what undoing or putting back a change does. known is the reversal, when the kernel
// has worked it out already.
func (s service) plan(r kernel.Reader, now time.Time, changeID string, known *kernel.Reversal) (Plan, error) {
	h, err := s.read(r, now)
	if err != nil {
		return Plan{}, err
	}
	e, err := h.require(changeID)
	if err != nil {
		return Plan{}, err
	}
	out := Plan{Today: h.today}
	if out.Change, err = h.change(e); err != nil {
		return Plan{}, err
	}
	out.PutsBack = out.Change.State == Undone
	var reversal kernel.Reversal
	switch {
	case !out.PutsBack && out.Change.State != Possible:
		out.Blocked, out.Effect = Unavailable, opposite(out.Change.Action)
	case known != nil:
		reversal = *known
	default:
		if reversal, err = kernel.ReversalOf(r, now, changeID); err != nil {
			return Plan{}, err
		}
	}
	if out.Blocked == NotBlocked {
		if err := h.fill(&out, e, reversal); err != nil {
			return Plan{}, err
		}
	}
	if out.Blocked == NotBlocked || out.Blocked == Books { // a rule says more than that the books do not add up
		if err := s.k.Refusal(reversal); err != nil {
			var invalid *kernel.InvalidError
			if !errors.As(err, &invalid) {
				return Plan{}, err
			}
			out.Blocked, out.BlockedBy, out.Broken = BreaksRule, "", invalid.Problems[0]
		}
	}
	out.Stamp, err = stampOf(out, reversal.Changes)
	return out, err
}

// fill adds what the reversal does to a plan.
func (h *household) fill(out *Plan, e entry, reversal kernel.Reversal) error {
	main := h.about(e)
	out.Effect, out.Records = opposite(out.Change.Action), len(reversal.Changes)
	if out.PutsBack {
		out.Effect = out.Change.Action
	}
	for _, change := range reversal.Changes {
		if change.Table == main.table && change.ID == main.id {
			out.Effect, out.Fields = h.returning(change)
		}
	}
	if e.Command == "studio.editTile" && !out.PutsBack && out.Effect == Removed {
		out.Effect = Changed
	}
	if main.table == kernel.Transactions.Table() {
		if event, ok := h.eventOf(main.id, relinks(reversal.Changes)); ok {
			event.Now, event.Before = event.Before, event.Now // Now is what it is before the undo
			out.Fields = append(out.Fields, event)
		}
	}
	if err := h.goAlong(out, e, reversal); err != nil {
		return err
	}
	if reversal.Obstacle != kernel.NoObstacle {
		h.blocked(out, reversal)
		return nil
	}
	return h.books(out, e, reversal)
}

func opposite(action Action) Action {
	switch action {
	case Added:
		return Removed
	case Removed:
		return Added
	}
	return action
}

// returning returns what happens to a record, and its details now and after.
func (h *household) returning(change kernel.Change) (Action, []Field) {
	now, hasNow := stored(change.Before)
	after, hasAfter := stored(change.After)
	switch {
	case !hasNow:
		return Added, h.whole(change.Table, after, func(value any) Field { return Field{Before: value} })
	case !hasAfter:
		return Removed, h.whole(change.Table, now, func(value any) Field { return Field{Now: value} })
	}
	var parts []string
	for _, d := range details[change.Table] {
		n, _ := now(d.part)
		a, _ := after(d.part)
		if string(n) != string(a) {
			parts = append(parts, d.part)
		}
	}
	if change.Table == settingsTable {
		parts = append(parts, "fxRates")
	}
	fields, _ := h.differing(change.Table, parts, now, after)
	return Changed, fields
}

// goAlong adds the changes that are undone with this one, or were. An undo or what was put back stands
// for all the changes it is about.
func (h *household) goAlong(out *Plan, e entry, reversal kernel.Reversal) error {
	seen := map[string]bool{e.ID: true}
	var with []entry
	for _, other := range reversal.Entries {
		for _, original := range h.originals(other) {
			if !seen[original.ID] {
				seen[original.ID] = true
				with = append(with, original)
			}
		}
	}
	auditlog.Sort(with)
	for _, other := range with {
		change, err := h.change(other)
		if err != nil {
			return err
		}
		out.Also = append(out.Also, change)
	}
	return nil
}

// blocked says why the kernel would refuse. An entry in the way is one that has to go along and
// cannot: it changed the same record later, or made another one point to it.
func (h *household) blocked(out *Plan, reversal kernel.Reversal) {
	out.Blocked = ChangedSince
	if reversal.Obstacle == kernel.InUse {
		out.Blocked = InUse
	}
	if reversal.ObstacleTable != kernel.History.Table() {
		out.BlockedBy = h.nameOf(reversal.ObstacleTable, reversal.ObstacleID)
		if out.BlockedBy == "" {
			out.BlockedBy = h.presentName(reversal.ObstacleTable, reversal.ObstacleID)
		}
		return
	}
	inTheWay, _ := h.trail.Entry(reversal.ObstacleID)
	out.BlockedBy = h.title(h.origin(inTheWay))
	if out.Blocked = InUse; inTheWay.Whole || h.sharesRecord(inTheWay, reversal.Entries) {
		out.Blocked = ChangedSince
	}
}

func (h *household) sharesRecord(e entry, others []entry) bool {
	for _, change := range e.Changes {
		for _, other := range others {
			if _, ok := changeOf(other, record{change.Table, change.ID}); ok && other.ID != e.ID {
				return true
			}
		}
	}
	return false
}

// presentName returns the name of a record that is not in the history.
func (h *household) presentName(table, id string) string {
	raw, _, err := kernel.Recorded(h.r, auditlog.RecordChange{Table: table, ID: id})
	if err != nil {
		return ""
	}
	of, ok := stored(raw)
	if !ok {
		return ""
	}
	for _, part := range []string{"name", "display", "payee", "desc", "label", "title", "filename"} {
		value, _ := of(part)
		if name, _ := read[string](value); strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

// books compares the books of today with those after the reversal.
func (h *household) books(out *Plan, e entry, reversal kernel.Reversal) error {
	before, err := kernelread.Books(h.r, h.today)
	if err != nil {
		return err
	}
	after, err := kernelread.Books(reversal.After(), h.today)
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for _, finding := range integrity.Run(before) {
		known[findingKey(finding)] = true
	}
	for _, finding := range integrity.Run(after) {
		// A statement that has to be matched again is said below, and is no reason to refuse.
		if finding.Severity == integrity.SevWarning && finding.Check != integrity.CheckReconcileDrift && !known[findingKey(finding)] {
			out.Blocked, out.BlockedBy = Books, finding.Name
			break
		}
	}
	if err := h.balances(out, e, reversal, before, after); err != nil {
		return err
	}
	h.reopens(out, movedAccounts(reversal.Changes), before, after)
	return nil
}

// reopens adds the statements that were matched and no longer are.
func (h *household) reopens(out *Plan, moved map[string]bool, before, after integrity.Input) {
	for _, account := range inOrder(after.Accounts) {
		if !moved[account.ID] {
			continue
		}
		at := slices.IndexFunc(before.Accounts, func(a domain.Account) bool { return a.ID == account.ID })
		if at < 0 {
			continue
		}
		for _, match := range account.Reconciliations {
			if matched(before, before.Accounts[at], match) && !matched(after, account, match) {
				statement := Statement{AccountID: account.ID, Account: account.Name, Day: dateutil.CalendarDayUTC(match.StatementDate)}
				if match.StatementDate.IsZero() {
					statement.Day = dateutil.RecordedDay(match.At, h.now)
				}
				out.Reopens = append(out.Reopens, statement)
			}
		}
	}
}

// matched reports whether the ticked entries of an account still come to a statement.
func matched(books integrity.Input, account domain.Account, match domain.Reconciliation) bool {
	account.Reconciliations = []domain.Reconciliation{match}
	one := integrity.Input{Rates: books.Rates, Today: books.Today, Accounts: []domain.Account{account}}
	for _, t := range books.Transactions {
		if t.AccountID == account.ID {
			one.Transactions = append(one.Transactions, t)
		}
	}
	return !slices.ContainsFunc(integrity.Run(one), func(f integrity.Finding) bool { return f.Check == integrity.CheckReconcileDrift })
}

// findingKey says which finding it is, whatever its amounts are.
func findingKey(f integrity.Finding) string {
	return fmt.Sprintf("%s %s %s %v", f.Check, f.EntityType, f.EntityID, f.Records)
}

// inOrder returns accounts as the Accounts page lists them: by name, archived ones last.
func inOrder(accounts []domain.Account) []domain.Account {
	out := slices.Clone(accounts)
	slices.SortFunc(out, func(a, b domain.Account) int {
		if a.Archived != b.Archived {
			if a.Archived {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// balances adds the accounts whose balance of today becomes another one. An account that comes or
// goes has none on one side, and is a record of the change itself.
func (h *household) balances(out *Plan, e entry, reversal kernel.Reversal, before, after integrity.Input) error {
	// Both leave out the accounts whose balance cannot be worked out.
	now, _ := ledger.BalancesThrough(before.Accounts, before.Transactions, h.today)
	then, _ := ledger.BalancesThrough(after.Accounts, after.Transactions, h.today)
	accounts := make(map[string]domain.Account, len(before.Accounts))
	for _, account := range before.Accounts {
		accounts[account.ID] = account
	}
	moved := movedAccounts(reversal.Changes)
	for _, account := range inOrder(after.Accounts) {
		present, exists := accounts[account.ID]
		if !exists {
			continue
		}
		nowStored, knownNow := now[account.ID]
		thenStored, knownThen := then[account.ID]
		if !knownNow || !knownThen {
			if moved[account.ID] {
				out.Unknown = append(out.Unknown, account.Name)
			}
			continue
		}
		b := Balance{
			AccountID: account.ID, Account: account.Name,
			Now: stated(present, nowStored), After: stated(account, thenStored),
		}
		if b.Now == b.After {
			continue
		}
		if account.IsLiability() && !b.Now.IsPositive() && !b.After.IsPositive() {
			nowNeg, err := b.Now.NegChecked()
			if err != nil {
				return fmt.Errorf("activity: negate current balance of %s: %w", account.ID, err)
			}
			afterNeg, err := b.After.NegChecked()
			if err != nil {
				return fmt.Errorf("activity: negate reversed balance of %s: %w", account.ID, err)
			}
			b.Now, b.After, b.Owed = nowNeg, afterNeg, true
		}
		if present.BalanceAsOf.After(e.At) {
			b.TypedIn = dateutil.RecordedDay(present.BalanceAsOf, h.now)
		}
		out.Balances = append(out.Balances, b)
	}
	return nil
}

func stated(account domain.Account, stored money.Money) money.Money {
	return money.New(reconcile.Stated(stored.Amount, reconcile.ConventionFor(account)), stored.Currency)
}

// movedAccounts are the accounts that changes to transactions and accounts touch.
func movedAccounts(changes []kernel.Change) map[string]bool {
	out := make(map[string]bool)
	for _, change := range changes {
		if change.Table == kernel.Accounts.Table() {
			out[change.ID] = true
		}
		if change.Table != kernel.Transactions.Table() {
			continue
		}
		for _, raw := range []json.RawMessage{change.Before, change.After} {
			if t, ok := read[domain.Transaction](raw); ok {
				out[t.AccountID] = true
			}
		}
	}
	return out
}

// stampOf identifies a plan with everything it says, and also what it writes and does not say.
func stampOf(plan Plan, changes []kernel.Change) (kernel.Stamp, error) {
	raw, err := json.Marshal(struct {
		Plan    Plan
		Changes []kernel.Change
	}{plan, changes})
	if err != nil {
		return "", fmt.Errorf("activity: stamp a plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	return kernel.Stamp(hex.EncodeToString(sum[:16])), nil
}

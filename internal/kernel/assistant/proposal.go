// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const keyProposal = "cashflux:proposal:"

func readProposal(r kernel.Reader, id string) (domain.AIProposal, bool, error) {
	out, err := storedIn[domain.AIProposal](r, kernel.Values, keyProposal+id)
	return out, out.ID != "" && out.ID == id, err
}

func requireProposal(r kernel.Reader, id string) (domain.AIProposal, error) {
	out, found, err := readProposal(r, id)
	if err == nil && !found {
		err = fmt.Errorf("%w (proposal %q)", kernel.ErrNotFound, id)
	}
	return out, err
}

func (b *books) lineOf(p domain.AIProposal) (ProposalLine, error) {
	out := ProposalLine{ID: p.ID, State: Open, Count: len(p.Changes)}
	if p.Decided == string(Declined) {
		out.State = Declined
		return out, nil
	}
	if p.Decided != "" {
		out.State = ProposalState(p.Decided)
	}
	undone, err := b.approvalUndone(p.ID)
	if err != nil {
		return out, err
	}
	if undone {
		out.State = Undone
		return out, nil
	}
	for _, change := range p.Changes {
		if change.Made {
			out.Made++
		}
	}
	return out, nil
}

// approvalUndone reports whether the latest approval entry for proposalID in kernel.History stands
// undone.
func (b *books) approvalUndone(proposalID string) (bool, error) {
	if !b.historyRead {
		entries, err := kernel.List(b.r, kernel.History)
		if err != nil {
			return false, err
		}
		b.history, b.trail, b.historyRead = entries, auditlog.NewTrail(entries), true
	}
	var latest auditlog.Entry
	for _, e := range b.history {
		if e.Cause != string(kernel.CauseAssistant) || e.CauseID != proposalID {
			continue
		}
		if e.Action == auditlog.ActionUndone || e.Action == auditlog.ActionRedone {
			continue
		}
		if latest.ID == "" || e.Later(latest) {
			latest = e
		}
	}
	if latest.ID == "" {
		return false, nil
	}
	_, undone := b.trail.Standing(latest.ID)
	return undone, nil
}

// about lists the records a change is about, as (table, id). A new record is about none of its own.
func (b *books) aboutRecords(c domain.AIChange) []domain.SeenRecord {
	var out []domain.SeenRecord
	add := func(table string, ids ...string) {
		for _, id := range ids {
			if id != "" {
				out = append(out, domain.SeenRecord{Table: table, ID: id})
			}
		}
	}
	add(kernel.Transactions.Table(), c.TransactionIDs...)
	add(kernel.Accounts.Table(), c.AccountID, c.ToAccountID)
	add(kernel.Categories.Table(), c.CategoryID)
	add(kernel.Goals.Table(), c.GoalID)
	return out
}

func (b *books) stampOf(record domain.SeenRecord) (kernel.Stamp, error) {
	switch record.Table {
	case kernel.Transactions.Table():
		return kernel.StampOf(b.r, kernel.Transactions, record.ID)
	case kernel.Accounts.Table():
		return kernel.StampOf(b.r, kernel.Accounts, record.ID)
	case kernel.Categories.Table():
		return kernel.StampOf(b.r, kernel.Categories, record.ID)
	case kernel.Goals.Table():
		return kernel.StampOf(b.r, kernel.Goals, record.ID)
	}
	return "", kernel.ErrInternal
}

// see notes how the records of a change are now.
func (b *books) see(c domain.AIChange) ([]domain.SeenRecord, error) {
	records := b.aboutRecords(c)
	for i := range records {
		stamp, err := b.stampOf(records[i])
		if err != nil {
			return nil, err
		}
		records[i].Stamp = string(stamp)
	}
	return records, nil
}

// obstacle says why a change is not possible any more, and nil when it is.
func (b *books) obstacle(c domain.AIChange) (*kernel.Problem, error) {
	changed := false
	for _, record := range c.Seen {
		stamp, err := b.stampOf(record)
		switch {
		case err != nil:
			return nil, err
		case stamp == "":
			return problemOf(ProblemGone), nil
		}
		changed = changed || string(stamp) != record.Stamp
	}
	says := readFact(c.Says)
	switch says.Kind {
	case ChangeCategory:
		if len(c.TransactionIDs) == 0 {
			return problemOf(ProblemGone), nil
		}
		if t, ok := b.transaction(c.TransactionIDs[0]); ok && t.CategoryID == c.CategoryID {
			return problemOf(ProblemDone), nil
		} else if at := slices.IndexFunc(b.categories, func(have domain.Category) bool { return have.ID == c.CategoryID }); ok && at >= 0 {
			changed = changed || !b.offers(t, b.categories[at])
		}
	case ChangeRule:
		if there, err := b.hasRule(says.Name, c.CategoryID); err != nil {
			return nil, err
		} else if there {
			return problemOf(ProblemDone), nil
		}
	case ChangeMerge:
		_, open, err := b.copies(c.TransactionIDs)
		changed = changed || !open
		if err != nil {
			return nil, err
		}
	case ChangeTransfer:
		may, err := b.mayLeave(c.AccountID)
		if err != nil {
			return nil, err
		}
		to, _ := b.Account(c.ToAccountID)
		arrives, ok, err := b.arrives(says.Amount, to)
		if err != nil {
			return nil, err
		}
		changed = changed || !may || !ok || arrives != says.Than // the exchange rate is another one now
	case ChangeGoal:
		account, _ := b.Account(c.AccountID)
		goal, _ := b.Goal(c.GoalID)
		changed = changed || !b.takesAside(goal.Goal, account) // the exchange rate can be gone
	case ChangeBalance:
		account, _ := b.Account(c.AccountID)
		now, err := b.size(account)
		switch {
		case err != nil:
			return nil, err
		case now.Equal(says.Amount):
			return problemOf(ProblemDone), nil
		}
		changed = changed || !now.Equal(says.Than)
	}
	if changed {
		return problemOf(ProblemChanged), nil
	}
	return nil, nil
}

// weigh reads a proposal with what stands in the way of each of its changes.
func (s service) weigh(b *books, id string) (Proposal, domain.AIProposal, error) {
	stored, err := requireProposal(b.r, id)
	if err != nil {
		return Proposal{}, stored, err
	}
	line, err := b.lineOf(stored)
	if err != nil {
		return Proposal{}, stored, err
	}
	out := Proposal{ProposalLine: line, Today: b.Today, CanEdit: s.k.Allows(kernel.EditRecords)}
	for _, c := range stored.Changes {
		change := Change{ID: c.ID, Says: readFact(c.Says), Made: c.Made && out.State != Undone}
		if stored.Decided == "" {
			if change.Problem, err = b.obstacle(c); err != nil {
				return out, stored, err
			}
		}
		out.Changes = append(out.Changes, change)
	}
	raw, err := json.Marshal(out.Changes)
	sum := sha256.Sum256(append(raw, string(out.State)...))
	out.Stamp = kernel.Stamp(hex.EncodeToString(sum[:16]))
	return out, stored, err
}

func (s service) Proposal(ctx context.Context, id string) (Proposal, error) {
	return ask(ctx, s, func(b *books) (Proposal, error) {
		out, _, err := s.weigh(b, id)
		return out, err
	})
}

// planned is a change as the areas get it.
func planned(c domain.AIChange) Planned {
	says := readFact(c.Says)
	return Planned{Kind: says.Kind, ID: c.ID, Name: says.Name, Amount: says.Amount, Day: says.Day, TransactionIDs: c.TransactionIDs,
		AccountID: c.AccountID, ToAccountID: c.ToAccountID, CategoryID: c.CategoryID, GoalID: c.GoalID}
}

func (s service) Approve(ctx context.Context, approval Approval) (kernel.Receipt, error) {
	if len(approval.ChangeIDs) == 0 {
		return kernel.Receipt{}, problem("changes", ProblemChoice)
	}
	if s.outside.Make == nil {
		return kernel.Receipt{}, fmt.Errorf("%w: nobody can make the change", kernel.ErrInternal)
	}
	ctx = kernel.Through(ctx, kernel.Cause{Kind: kernel.CauseAssistant, ID: approval.ProposalID})
	return s.k.Together(ctx, kernel.Command{Name: "assistant.approve", Needs: kernel.EditRecords}, func(ctx context.Context, tx *kernel.Tx) error {
		// Everything is decided from what is staged, so that nothing can come between the check and the
		// change.
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		shown, stored, err := s.weigh(b, approval.ProposalID)
		if err != nil {
			return err
		}
		if stored.Decided != "" || shown.Stamp != approval.Stamp {
			return kernel.ErrConflict
		}
		stored.Changes = slices.Clone(stored.Changes)
		made := 0
		for i, change := range shown.Changes {
			if !slices.Contains(approval.ChangeIDs, change.ID) {
				continue
			}
			if change.Problem != nil {
				return &kernel.InvalidError{Problems: []kernel.Problem{{Field: change.ID, Code: change.Problem.Code, Args: change.Problem.Args}}}
			}
			if err := s.outside.Make(ctx, planned(stored.Changes[i])); err != nil {
				return err
			}
			stored.Changes[i].Made = true
			made++
		}
		if made == 0 {
			return problem("changes", ProblemChoice)
		}
		stored.Decided = string(Approved)
		return keep(tx, kernel.Values, keyProposal+stored.ID, stored)
	})
}

func (s service) Decline(ctx context.Context, proposalID string) (kernel.Receipt, error) {
	return s.do(ctx, "decline", kernel.EditRecords, func(tx *kernel.Tx) error {
		stored, err := requireProposal(tx, proposalID)
		if err != nil {
			return err
		}
		switch ProposalState(stored.Decided) {
		case Approved:
			return kernel.ErrConflict
		case Declined:
			return nil
		}
		stored.Decided = string(Declined)
		return keep(tx, kernel.Values, keyProposal+stored.ID, stored)
	})
}

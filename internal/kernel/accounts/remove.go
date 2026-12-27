// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func (s service) Remove(ctx context.Context, accountID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.remove", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		hasTxns := false
		if err := kernel.Each(tx, kernel.Transactions, func(t domain.Transaction) error {
			if t.AccountID == accountID || t.TransferAccountID == accountID {
				hasTxns = true
			}
			return nil
		}); err != nil {
			return err
		}
		if hasTxns {
			var problems kernel.Problems
			problems.Add("", ProblemHasTransactions, account.Name)
			return problems.Err()
		}
		sold, err := soldFrom(tx, accountID)
		if err != nil {
			return err
		}
		if sold {
			var problems kernel.Problems
			problems.Add("", ProblemHasSales, account.Name)
			return problems.Err()
		}
		if err := Forget(tx, accountID); err != nil {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.Accounts, accountID); err != nil {
			return err
		}
		return removeFiles(tx, account.DocRefs)
	})
}

// soldFrom reports whether investments were sold in the account. They stay in it when the rest of the
// holding moves on, and the taxes of their year need them, so the account cannot go.
func soldFrom(r kernel.Reader, accountID string) (bool, error) {
	found := false
	err := kernel.Each(r, kernel.RealizedSales, func(s domain.RealizedSale) error {
		found = found || s.AccountID == accountID
		return nil
	})
	return found, err
}

// Forget takes an account that is gone out of everything that names it. Remove uses it, and sync when the
// other device added something for an account that this one removed.
func Forget(tx *kernel.Tx, accountID string) error {
	for _, step := range []func(*kernel.Tx, string) error{
		forgetDefaults, removeOwnRecords, detachGoals, detachRecords, detachAutomation, stopAutomatic, forgetValues,
	} {
		if err := step(tx, accountID); err != nil {
			return err
		}
	}
	return nil
}

// forgetDefaults clears the household's and the members' choice of the account for new
// transactions.
func forgetDefaults(tx *kernel.Tx, accountID string) error {
	settings, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	if settings.DefaultAccountID == accountID {
		settings.DefaultAccountID = ""
		if err := kernel.PutSettings(tx, settings); err != nil {
			return err
		}
	}
	return rewrite(tx, kernel.Members, func(m *domain.Member) outcome {
		if m.Prefs.DefaultAccountID != accountID {
			return keep
		}
		m.Prefs.DefaultAccountID = ""
		return change
	})
}

// removeOwnRecords deletes the records that mean nothing without the account.
func removeOwnRecords(tx *kernel.Tx, accountID string) error {
	for _, step := range []func() error{
		func() error {
			return removeWhere(tx, kernel.DebtPayments, func(l domain.DebtPaymentLink) bool { return l.DebtAccountID == accountID })
		},
		func() error {
			return removeWhere(tx, kernel.DebtPayeeRules, func(r domain.DebtPayeeRule) bool {
				return r.DebtAccountID == accountID || r.SourceAccountID == accountID
			})
		},
		func() error {
			return removeWhere(tx, kernel.SweepRules, func(r domain.SweepRule) bool {
				return r.SourceAccountID == accountID || r.DestAccountID == accountID
			})
		},
		func() error {
			return removeWhere(tx, kernel.Holdings, func(h domain.Holding) bool { return h.AccountID == accountID })
		},
		func() error {
			return removeWhere(tx, kernel.RealizedSales, func(s domain.RealizedSale) bool { return s.AccountID == accountID })
		},
		func() error {
			return removeWhere(tx, kernel.Recurring, func(r domain.Recurring) bool { return r.AccountID == accountID })
		},
		func() error {
			return removeWhere(tx, kernel.BalanceSnapshots, func(s domain.BalanceSnapshot) bool { return s.AccountID == accountID })
		},
		func() error {
			return removeWhere(tx, kernel.Earmarks, func(e domain.Earmark) bool { return e.DestinationID == accountID })
		},
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func detachGoals(tx *kernel.Tx, accountID string) error {
	return rewrite(tx, kernel.Goals, func(g *domain.Goal) outcome {
		linked := slices.Contains(g.AccountIDs, accountID)
		allocated := func(a domain.GoalAllocation) bool { return a.AccountID == accountID }
		if g.AccountID != accountID && !linked && !slices.ContainsFunc(g.Allocations, allocated) {
			return keep
		}
		if g.AccountID == accountID {
			g.AccountID = ""
			g.DebtStart = nil
		}
		g.AccountIDs = without(g.AccountIDs, accountID)
		g.Allocations = slices.DeleteFunc(slices.Clone(g.Allocations), allocated)
		return change
	})
}

// detachRecords takes the account off records that stay useful without it.
func detachRecords(tx *kernel.Tx, accountID string) error {
	if err := rewrite(tx, kernel.AccountGroups, func(g *domain.AccountGroup) outcome {
		if !g.HasAccount(accountID) {
			return keep
		}
		g.AccountIDs = without(g.AccountIDs, accountID)
		return change
	}); err != nil {
		return err
	}
	if err := rewrite(tx, kernel.Documents, func(d *domain.Document) outcome {
		if d.AccountID != accountID {
			return keep
		}
		d.AccountID = ""
		return change
	}); err != nil {
		return err
	}
	if err := rewrite(tx, kernel.Tasks, func(t *domain.Task) outcome {
		if t.RelatedType != domain.RelatedAccount || t.RelatedID != accountID {
			return keep
		}
		if docexpiry.TaskKey(*t) != "" {
			return remove
		}
		t.RelatedType, t.RelatedID = domain.RelatedNone, ""
		return change
	}); err != nil {
		return err
	}
	if err := rewrite(tx, kernel.Recurring, func(r *domain.Recurring) outcome {
		if r.PaysAccountID != accountID {
			return keep
		}
		r.PaysAccountID = ""
		return change
	}); err != nil {
		return err
	}
	return rewrite(tx, kernel.Transactions, func(t *domain.Transaction) outcome {
		if t.BillAccountID != accountID {
			return keep
		}
		t.BillAccountID = ""
		return change
	})
}

// detachAutomation takes the account out of rules and workflows.
func detachAutomation(tx *kernel.Tx, accountID string) error {
	if err := rewrite(tx, kernel.Rules, func(r *rules.Rule) outcome { return ruleWithout(r, accountID) }); err != nil {
		return err
	}
	return rewrite(tx, kernel.Workflows, func(w *workflow.Workflow) outcome {
		uses := func(a workflow.Action) bool {
			return a.Kind == workflow.ActionTransfer && (a.TransferFromAccountID == accountID || a.TransferToAccountID == accountID)
		}
		if !slices.ContainsFunc(w.Actions, uses) {
			return keep
		}
		w.Actions = slices.DeleteFunc(slices.Clone(w.Actions), uses)
		if len(w.Actions) == 0 {
			w.Actions, w.Enabled = nil, false
		}
		return change
	})
}

// ruleWithout takes a deleted account out of a rule. A rule that asks for the account can never
// match again and a rule left with nothing to do is pointless, so both go. "Is not this account"
// is always true now, so that condition is dropped while the rule still has something to match.
func ruleWithout(r *rules.Rule, accountID string) outcome {
	result := keep
	if r.SetBillAccountID == accountID {
		r.SetBillAccountID = ""
		result = change
	}
	conditions := slices.Clone(r.Conditions)
	names := func(c rules.RuleCondition) bool {
		return c.Field == rules.ConditionFieldAccount && strings.TrimSpace(c.Value) == accountID
	}
	if slices.ContainsFunc(conditions, func(c rules.RuleCondition) bool { return names(c) && c.Op == rules.ConditionOpIs }) {
		return remove
	}
	left := slices.DeleteFunc(conditions, func(c rules.RuleCondition) bool { return names(c) && c.Op == rules.ConditionOpIsNot })
	if len(left) < len(r.Conditions) && (len(left) > 0 || strings.TrimSpace(r.Match) != "") {
		r.Conditions = slices.Clip(left)
		result = change
	}
	idle := r.SetCategoryID == "" && r.SetBillAccountID == "" && strings.TrimSpace(r.RenameDesc) == "" &&
		len(r.SetTags) == 0 && !r.SetReviewed && !r.SetExcludeFromReports && r.SetMemberID == ""
	if result == change && idle {
		return remove
	}
	return result
}

// forgetValues removes the account's unfinished reconciliation and the quick-add favourites that
// post to it.
func forgetValues(tx *kernel.Tx, accountID string) error {
	if err := kernel.ClearValue(tx, kernel.Values, reconcile.DraftKey(accountID)); err != nil {
		return err
	}
	raw, ok, err := kernel.Value(tx, kernel.Values, txntemplate.Key)
	if err != nil || !ok {
		return err
	}
	favourites, err := txntemplate.Unmarshal(raw)
	if err != nil {
		return err
	}
	count := len(favourites.Items)
	favourites.Items = slices.DeleteFunc(favourites.Items, func(t domain.TxnTemplate) bool { return t.AccountID == accountID })
	if len(favourites.Items) == count {
		return nil
	}
	if raw, err = txntemplate.Marshal(favourites); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, txntemplate.Key, raw)
}

// removeFiles deletes the attached files nothing else uses.
func removeFiles(tx *kernel.Tx, refs []domain.AccountDocRef) error {
	if len(refs) == 0 {
		return nil
	}
	uses, err := fileuse.Of(tx, tx.Now())
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if len(uses[ref.ArtifactID]) > 0 {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.Artifacts, ref.ArtifactID); err != nil {
			return err
		}
	}
	return nil
}

// outcome says what becomes of a record.
type outcome int

const (
	keep outcome = iota
	change
	remove
)

// rewrite passes every record of a collection to edit and stages what it decides. edit must
// replace slices and maps rather than write into them.
func rewrite[T any](tx *kernel.Tx, c kernel.Collection[T], edit func(*T) outcome) error {
	values, err := kernel.List(tx, c)
	if err != nil {
		return err
	}
	for _, value := range values {
		id := c.ID(value)
		switch edit(&value) {
		case change:
			err = kernel.Put(tx, c, value)
		case remove:
			_, err = kernel.Delete(tx, c, id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func removeWhere[T any](tx *kernel.Tx, c kernel.Collection[T], match func(T) bool) error {
	return rewrite(tx, c, func(value *T) outcome {
		if match(*value) {
			return remove
		}
		return keep
	})
}

// without returns ids with one left out, as a new slice.
func without(ids []string, id string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(v string) bool { return v == id })
}

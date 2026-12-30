// SPDX-License-Identifier: MIT

package household

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// theirs is everything that names one person, apart from costs and payments, which stay.
type theirs struct {
	personID     string
	accounts     []domain.Account
	budgets      []domain.Budget
	goals        []domain.Goal
	transactions []domain.Transaction
	tasks        []domain.Task
	rules        []rules.Rule
	documents    []domain.Document
	// members are other people whose new entries go to this one.
	members []domain.Member
}

func (f *facts) theirs(personID string) (theirs, error) { return f.theirsFor(personID, true) }

func (f *facts) theirsFor(personID string, keepTxns bool) (theirs, error) {
	out := theirs{personID: personID}
	for _, load := range []func() error{
		those(f.r, kernel.Accounts, &out.accounts, func(a domain.Account) bool {
			_, part := a.OwnershipShares[personID]
			return a.OwnerID == personID || part
		}),
		those(f.r, kernel.Budgets, &out.budgets, func(b domain.Budget) bool { return b.OwnerID == personID }),
		func() error {
			all, err := goalbook.All(f.r, f.today)
			for _, g := range all {
				_, pledged := g.Pledges[personID]
				if g.OwnerID == personID || pledged ||
					slices.ContainsFunc(g.Contributions, func(c domain.GoalContribution) bool { return c.MemberID == personID }) {
					out.goals = append(out.goals, g)
				}
			}
			return err
		},
		func() error {
			transactions, err := f.transactions()
			if err != nil || !keepTxns {
				return err
			}
			for i := range transactions {
				if transactions[i].HasOwner(personID) || slices.ContainsFunc(transactions[i].Splits, func(s domain.CategorySplit) bool { return s.MemberID == personID }) {
					out.transactions = append(out.transactions, transactions[i])
				}
			}
			return nil
		},
		those(f.r, kernel.Tasks, &out.tasks, func(t domain.Task) bool { return t.MemberID == personID }),
		those(f.r, kernel.Rules, &out.rules, func(r rules.Rule) bool { return r.SetMemberID == personID }),
		those(f.r, kernel.Documents, &out.documents, func(d domain.Document) bool { return d.MemberID == personID }),
		those(f.r, kernel.Members, &out.members, func(m domain.Member) bool {
			return m.ID != personID && m.Prefs.DefaultMemberID == personID
		}),
	} {
		if err := load(); err != nil {
			return theirs{}, err
		}
	}
	return out, nil
}

func those[T any](r kernel.Reader, from kernel.Collection[T], into *[]T, match func(T) bool) func() error {
	return func() error {
		all, err := kernel.List(r, from)
		if err != nil {
			return err
		}
		for i := range all {
			if match(all[i]) {
				*into = append(*into, all[i])
			}
		}
		return nil
	}
}

// percent returns how much of an account is theirs.
func (t theirs) percent(a domain.Account) int {
	if len(a.OwnershipShares) > 0 {
		return a.OwnershipShares[t.personID]
	}
	return 100
}

// openTasks counts the to-dos that are still to be done.
func (t theirs) openTasks() int {
	n := 0
	for _, task := range t.tasks {
		if task.Status != domain.StatusDone {
			n++
		}
	}
	return n
}

// inUse counts what is not archived and belongs directly to the person (matching what the linked
// pages open for them, apart from shared accounts and budgets counted by sharedInUse).
func (t theirs) inUse() (accounts, budgets, goals, tasks int) {
	for _, a := range t.accounts {
		if !a.Archived && a.SoloOwner() == t.personID {
			accounts++
		}
	}
	for _, g := range t.goals {
		if !g.Archived && g.OwnerID == t.personID {
			goals++
		}
	}
	return accounts, len(t.budgets), goals, t.openTasks()
}

// sharedInUse counts the household's shared and co-owned non-archived accounts and shared budgets
// that also appear when opening /accounts?member=<id> and /budgets?member=<id>.
func (f *facts) sharedInUse(personID string) (accounts, budgets int, err error) {
	allAccounts, err := f.accounts()
	if err != nil {
		return 0, 0, err
	}
	for _, a := range allAccounts {
		if !a.Archived && a.IsShared() && a.InViewOf(personID) {
			accounts++
		}
	}
	allBudgets, err := kernelread.LiveBudgets(f.r)
	if err != nil {
		return 0, 0, err
	}
	for _, b := range allBudgets {
		if b.OwnerID == "" || b.OwnerID == domain.GroupOwnerID {
			budgets++
		}
	}
	return accounts, budgets, nil
}

func (f *facts) leaving(personID string) (Leaving, error) {
	i, ok := f.place[personID]
	if !ok {
		return Leaving{}, kernel.ErrNotFound
	}
	out := Leaving{ID: personID, Name: f.people[i].Name, LastOwner: !f.anotherOwner(personID)}
	t, err := f.theirs(personID)
	if err != nil {
		return Leaving{}, err
	}
	for _, a := range t.accounts {
		if percent := t.percent(a); percent > 0 {
			out.Accounts = append(out.Accounts, Holding{Name: a.Name, Percent: percent})
		}
	}
	slices.SortStableFunc(out.Accounts, func(a, b Holding) int { return named(a.Name, b.Name) })
	for _, b := range t.budgets {
		out.Budgets = append(out.Budgets, b.Name)
	}
	for _, g := range t.goals {
		if g.OwnerID == personID {
			out.Goals = append(out.Goals, g.Name)
		}
	}
	slices.SortStableFunc(out.Budgets, named)
	slices.SortStableFunc(out.Goals, named)
	out.Transactions, out.Tasks = len(t.transactions), t.openTasks()
	out.Nothing = len(out.Accounts)+len(out.Budgets)+len(out.Goals)+out.Transactions+out.Tasks == 0
	for _, m := range f.people {
		if m.ID != personID {
			out.Heirs = append(out.Heirs, Choice{ID: m.ID, Name: m.Name})
		}
	}
	s, err := f.settle()
	out.Debts, out.Unclear = debtsOf(s.debts, personID), len(f.unclear()) > 0
	return out, err
}

func named(a, b string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

// remove takes a person out of the household and hands what is theirs on.
func (f *facts) remove(tx *kernel.Tx, personID, heirID string) error {
	l, err := f.leaving(personID)
	if err != nil {
		return err
	}
	var problems kernel.Problems
	if heirID == personID || heirID != "" && !f.has(heirID) {
		problems.Add("heirId", ProblemPersonGone)
	}
	switch {
	case l.LastOwner:
		problems.Add("personId", ProblemLastOwner, l.Name)
	case l.Unclear:
		problems.Add("personId", ProblemUnclear)
	case len(l.Debts) > 0:
		problems.Add("personId", ProblemOpenDebts, l.Name)
	}
	if err := problems.Err(); err != nil {
		return err
	}
	if err := Forget(tx, personID, heirID, l.Name); err != nil {
		return err
	}
	if heirID != "" {
		if err := kernel.SetValue(tx, kernel.Values, kernel.HeirKey(personID), heirID); err != nil {
			return err
		}
	}
	if _, err := kernel.Delete(tx, kernel.Members, personID); err != nil {
		return err
	}
	if personID != f.defaultID {
		return f.keepRoles(tx, "")
	}
	for _, m := range f.people {
		if m.ID == personID || f.roles[m.ID] != domain.RoleOwner {
			continue
		}
		if m, err = kernel.Require(tx, kernel.Members, m.ID); err != nil {
			return err
		}
		m.IsDefault = true
		if err := kernel.Put(tx, kernel.Members, m); err != nil {
			return err
		}
		break
	}
	return f.keepRoles(tx, "")
}

// pass gives everything to the heir, or to the household when heirID is empty.
func (t theirs) pass(tx *kernel.Tx, heirID string) error {
	owner, scope := heirID, domain.ScopeIndividual
	if heirID == "" {
		owner, scope = domain.GroupOwnerID, domain.ScopeShared
	}
	for _, a := range t.accounts {
		if a.OwnerID == t.personID {
			a.OwnerID, a.Scope = owner, scope
		}
		shares, err := moveKey(a.OwnershipShares, t.personID, owner, func(a, b int) (int, error) { return a + b, nil })
		if err != nil {
			return err
		}
		if a.OwnershipShares = shares; len(shares) == 1 && shares[owner] == 100 {
			// All of it belongs to one now.
			a.OwnerID, a.Scope, a.OwnershipShares = owner, scope, nil
		}
		if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
			return err
		}
	}
	for _, g := range t.goals {
		if g.OwnerID == t.personID {
			g.OwnerID, g.Scope = owner, scope
		}
		// What somebody promised to put in each month goes to the heir. The household promises nothing.
		pledges, err := moveKey(g.Pledges, t.personID, heirID, money.Money.Add)
		if err != nil {
			return err
		}
		g.Pledges, g.Contributions = pledges, slices.Clone(g.Contributions)
		for i := range g.Contributions {
			if g.Contributions[i].MemberID == t.personID {
				g.Contributions[i].MemberID = heirID
			}
		}
		if err := goalbook.Put(tx, g); err != nil {
			return err
		}
	}
	for _, save := range []func() error{
		saving(tx, kernel.Budgets, t.budgets, func(b *domain.Budget) { b.OwnerID, b.Scope = owner, scope }),
		saving(tx, kernel.Transactions, t.transactions, func(transaction *domain.Transaction) { *transaction = t.handOver(*transaction, heirID) }),
		saving(tx, kernel.Tasks, t.tasks, func(task *domain.Task) { task.MemberID = heirID }),
		saving(tx, kernel.Rules, t.rules, func(rule *rules.Rule) { rule.SetMemberID = heirID }),
		saving(tx, kernel.Documents, t.documents, func(document *domain.Document) { document.MemberID = heirID }),
		saving(tx, kernel.Members, t.members, func(m *domain.Member) { m.Prefs.DefaultMemberID = heirID }),
	} {
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}

// saving saves records after a change to each of them.
func saving[T any](tx *kernel.Tx, in kernel.Collection[T], records []T, change func(*T)) func() error {
	return func() error {
		for _, record := range records {
			change(&record)
			if err := kernel.Put(tx, in, record); err != nil {
				return err
			}
		}
		return nil
	}
}

// handOver gives a person's share of a transaction to the heir or the household. Without an heir the
// share stays apart as long as others are named on the transaction, or it would count for them.
func (t theirs) handOver(transaction domain.Transaction, heirID string) domain.Transaction {
	owners := transaction.Owners()
	named := false
	for i, id := range owners {
		if id == t.personID {
			owners[i], named = heirID, true
		}
	}
	others := slices.ContainsFunc(owners, func(id string) bool { return id != "" && id != heirID })
	if named && heirID == "" && others {
		for i, id := range owners {
			if id == "" {
				owners[i] = domain.GroupOwnerID
			}
		}
	}
	if named {
		transaction.SetOwners(owners)
	}
	transaction.Splits = slices.Clone(transaction.Splits)
	for i := range transaction.Splits {
		if transaction.Splits[i].MemberID != t.personID {
			continue
		}
		transaction.Splits[i].MemberID = heirID
		if heirID == "" && !transaction.IsUnassigned() {
			transaction.Splits[i].MemberID = domain.GroupOwnerID
		}
	}
	return transaction
}

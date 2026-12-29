// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func pickOf[T any](s *story, of []T) T { return of[s.rnd.IntN(len(of))] }

// some returns an account of the story, now and then one that is gone or never was.
func (s *story) some() string {
	if s.rnd.IntN(25) == 0 {
		return pickOf(s, append(slices.Sorted(maps.Keys(s.ever)), "never"))
	}
	return pickOf(s, append(slices.Sorted(maps.Keys(s.now.accounts)), "never")[:max(1, len(s.now.accounts))])
}

func (s *story) anything() act {
	acts := []func() act{
		s.addAccount, s.edit, s.putAway, s.remove, s.remove, s.spend, s.spend, s.move, s.say, s.confirm, s.attach, s.detach,
		s.group, s.regroup, s.ungroup, s.bank, s.rebank, s.unbank, s.sweep, s.unsweep, s.start, s.startOwn,
		s.goal, s.bill, s.rule, s.join, s.role, s.leave, s.favourite, s.keepStatement, s.tick, s.tick, s.adjust, s.finish, s.finish, s.reopen,
		s.giveUp, s.approve, s.approve, s.dismiss, s.stray, s.separate, s.separate,
	}
	return pickOf(s, acts)()
}

func (s *story) addAccount() act {
	a := drawn{name: s.newID("Account"), currency: pickOf(s, []string{"USD", "USD", "EUR", "JPY"}), opening: s.rnd.Int64N(500_000), holds: map[string]int64{}, ticked: map[string]bool{}, strays: map[string]int64{},
		owner: pickOf(s, append(slices.Sorted(maps.Keys(s.now.people)), domain.GroupOwnerID))}
	if len(s.now.banks) > 0 {
		a.bank = pickOf(s, append(slices.Sorted(maps.Keys(s.now.banks)), ""))
	}
	id := s.newID("acct")
	d := accounts.Draft{ID: id, Details: accountedit.Details{Name: a.name, Currency: a.currency, OwnerID: a.owner, InstitutionID: a.bank,
		Type: pickOf(s, []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCash})}, Start: &accounts.Start{Amount: money.New(a.opening, a.currency)}}
	return act{what: "adds " + id, needs: kernel.EditRecords, run: func() (kernel.Receipt, error) { return s.h.Accounts.Add(s.ctx, d) },
		does: func(k *sketch) { k.accounts[id] = a }}
}

func (s *story) edit() act {
	id := s.some()
	a, there := s.now.accounts[id]
	form, _ := s.h.Accounts.Form(s.ctx, id)
	e := accounts.Edit{Draft: form.Draft, Stamp: form.Stamp}
	e.ID, e.Start = id, nil
	next := a
	next.name, next.owner = s.newID("Renamed"), pickOf(s, append(slices.Sorted(maps.Keys(s.now.people)), domain.GroupOwnerID))
	e.Name, e.OwnerID, e.Shares = next.name, next.owner, nil
	twin := s.rnd.IntN(6) == 0
	for other, b := range s.now.accounts {
		if twin && other != id {
			e.Name = " " + strings.ToUpper(b.name)
		}
	}
	return act{what: "edits " + id, needs: kernel.EditRecords, refused: !there || twin && len(s.now.accounts) > 1,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.Edit(s.ctx, e) }, does: func(k *sketch) { k.accounts[id] = next }}
}

func (s *story) putAway() act {
	id, away := s.some(), s.rnd.IntN(2) == 0
	return act{what: fmt.Sprintf("archives %s: %v", id, away), needs: kernel.EditRecords, refused: !s.there(id),
		run:  func() (kernel.Receipt, error) { return s.h.Accounts.SetArchived(s.ctx, id, away) },
		does: func(k *sketch) { k.change(id, func(a *drawn) { a.away = away }) }}
}

func (s *story) there(ids ...string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { _, there := s.now.accounts[id]; return !there })
}

func (s *story) remove() act {
	id := s.some()
	return act{what: "deletes " + id, needs: kernel.EditRecords, refused: !s.there(id) || len(s.now.accounts[id].holds)+len(s.now.accounts[id].strays) > 0,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.Remove(s.ctx, id) },
		does: func(k *sketch) {
			delete(k.accounts, id)
			maps.DeleteFunc(k.sweeps, func(_ string, r [2]string) bool { return r[0] == id || r[1] == id })
			maps.DeleteFunc(k.firsts, func(_, first string) bool { return first == id })
			if k.first == id {
				k.first = ""
			}
		}}
}

func (s *story) spend() act {
	id, account, amount := s.newID("t"), s.some(), 1+s.rnd.Int64N(20_000)
	a := s.now.accounts[account]
	paid := money.New(amount, a.currency)
	return act{what: "spends from " + account, needs: kernel.EditRecords, refused: !s.there(account) || a.away,
		run: func() (kernel.Receipt, error) {
			return s.h.Transactions.Add(s.ctx, transactions.Draft{ID: id, AccountID: account, CategoryID: "c-food", Payee: "Shop " + id, Amount: &paid, Day: s.h.Kernel.Today()})
		},
		does: func(k *sketch) { k.change(account, func(a *drawn) { a.holds[id] = -amount }) }}
}

func (s *story) move() act {
	id, from, to, amount := s.newID("x"), s.some(), s.some(), 1+s.rnd.Int64N(20_000)
	a, b := s.now.accounts[from], s.now.accounts[to]
	got := money.New(amount+7, b.currency)
	arrives := amount
	t := accounts.Transfer{ID: id, FromAccountID: from, ToAccountID: to, Amount: money.New(amount, a.currency)}
	if a.currency != b.currency {
		t.Received, arrives = &got, amount+7
	}
	return act{what: "moves " + from + " to " + to, needs: kernel.EditRecords, refused: !s.there(from, to) || a.away || b.away || from == to,
		run: func() (kernel.Receipt, error) { out, err := s.h.Accounts.Transfer(s.ctx, t); return out.Receipt, err },
		does: func(k *sketch) {
			k.change(from, func(a *drawn) { a.holds[transfer.RowID(id, "out")] = -amount })
			k.change(to, func(a *drawn) { a.holds[transfer.RowID(id, "in")] = arrives })
		}}
}

// say sets the balance. The correction is the one entry that has no id of its own in the sketch: a later one replaces it.
func (s *story) say() act {
	id, target := s.some(), s.rnd.Int64N(900_000)-100_000
	a := s.now.accounts[id]
	rest := a.balance() - a.holds["said"]
	return act{what: fmt.Sprintf("says %s holds %d", id, target), needs: kernel.EditRecords, refused: !s.there(id) || a.away,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.SetBalance(s.ctx, id, accounts.BalanceUpdate{EntryID: s.newID("said"), Target: money.New(target, a.currency), Description: "Correction"})
		},
		does: func(k *sketch) {
			k.change(id, func(a *drawn) {
				if a.holds["said"] = target - rest; target == rest {
					delete(a.holds, "said")
				}
			})
		}}
}

func (s *story) confirm() act {
	id, other := s.some(), s.some()
	return act{what: "confirms " + id + " and " + other, needs: kernel.EditRecords, refused: !s.there(id, other),
		run: func() (kernel.Receipt, error) { return s.h.Accounts.ConfirmBalances(s.ctx, id, other) }, does: func(*sketch) {}}
}

var renewal = accounts.RenewalTask{Title: func(name string) string { return "Renew " + name }, Notes: "Look at it"}

func (s *story) attach() act {
	id, file := s.some(), s.newID("file")
	draft := accounts.DocumentDraft{AccountID: id, FileID: file, Name: file + ".txt", MIME: "text/plain", Data: []byte(file)}
	if s.rnd.IntN(2) == 0 {
		draft.Renews = s.h.Kernel.Today().AddDate(0, 0, s.rnd.IntN(60)-10)
	}
	empty := s.rnd.IntN(8) == 0
	if empty {
		draft.Data = nil
	}
	return act{what: "keeps " + file + " with " + id, needs: kernel.EditRecords, refused: !s.there(id) || empty,
		run:  func() (kernel.Receipt, error) { return s.h.Accounts.AttachDocument(s.ctx, draft, renewal) },
		does: func(k *sketch) { k.change(id, func(a *drawn) { a.files = append(a.files, file) }) }}
}

func (s *story) detach() act {
	id := s.some()
	files := append(slices.Clone(s.now.accounts[id].files), "no-file")
	file := files[0]
	return act{what: "takes " + file + " off " + id, needs: kernel.EditRecords, refused: file == "no-file",
		run:  func() (kernel.Receipt, error) { return s.h.Accounts.RemoveDocument(s.ctx, id, file, renewal) },
		does: func(k *sketch) { k.change(id, func(a *drawn) { a.files = a.files[1:] }) }}
}

// hand are a few accounts for a group, and whether they are all there.
func (s *story) hand() ([]string, bool) {
	ids := []string{s.some(), s.some()}
	return ids, s.there(ids...)
}

func (k *sketch) into(group string, ids []string) {
	for id, a := range k.accounts {
		if a.group == group && !a.away && !slices.Contains(ids, id) {
			k.change(id, func(a *drawn) { a.group = "" })
		}
	}
	for _, id := range ids {
		k.change(id, func(a *drawn) { a.group = group })
	}
}

func (s *story) group() act {
	id, name := s.newID("group"), s.newID("Group")
	ids, there := s.hand()
	return act{what: fmt.Sprint("makes ", id, " of ", ids), needs: kernel.EditRecords, refused: !there,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.AddGroup(s.ctx, accounts.GroupDraft{ID: id, Name: name, AccountIDs: ids})
		},
		does: func(k *sketch) { k.groups[id] = name; k.into(id, ids) }}
}

func (s *story) regroup() act {
	id, name := pickOf(s, append(slices.Sorted(maps.Keys(s.now.groups)), "no-group")), s.newID("Group")
	ids, there := s.hand()
	form, err := s.h.Accounts.GroupForm(s.ctx, id)
	return act{what: fmt.Sprint("changes ", id, " to ", ids), needs: kernel.EditRecords, refused: !there || err != nil,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.EditGroup(s.ctx, accounts.GroupEdit{GroupDraft: accounts.GroupDraft{ID: id, Name: name, AccountIDs: ids}, Stamp: form.Stamp})
		},
		does: func(k *sketch) { k.groups[id] = name; k.into(id, ids) }}
}

func (s *story) ungroup() act {
	id := pickOf(s, append(slices.Sorted(maps.Keys(s.now.groups)), "no-group"))
	return act{what: "deletes " + id, needs: kernel.EditRecords, refused: id == "no-group",
		run: func() (kernel.Receipt, error) { return s.h.Accounts.RemoveGroup(s.ctx, id) },
		does: func(k *sketch) {
			delete(k.groups, id)
			for account, a := range k.accounts {
				if a.group == id {
					k.change(account, func(a *drawn) { a.group = "" })
				}
			}
		}}
}

func (s *story) bank() act {
	id, name := s.newID("bank"), s.newID("Bank")
	return act{what: "adds " + id, needs: kernel.EditRecords,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.AddInstitution(s.ctx, accounts.InstitutionDraft{ID: id, Name: name})
		},
		does: func(k *sketch) { k.banks[id] = name }}
}

func (s *story) rebank() act {
	id, name := pickOf(s, append(slices.Sorted(maps.Keys(s.now.banks)), "no-bank")), s.newID("Bank")
	list, err := s.h.Accounts.Institutions(s.ctx)
	s.ok(err)
	var stamp kernel.Stamp
	for _, row := range list.Rows {
		if row.ID == id {
			stamp = row.Stamp
		}
	}
	return act{what: "renames " + id, needs: kernel.EditRecords, refused: id == "no-bank",
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.EditInstitution(s.ctx, accounts.InstitutionEdit{InstitutionDraft: accounts.InstitutionDraft{ID: id, Name: name}, Stamp: stamp})
		},
		does: func(k *sketch) { k.banks[id] = name }}
}

func (s *story) unbank() act {
	id := pickOf(s, append(slices.Sorted(maps.Keys(s.now.banks)), "no-bank"))
	return act{what: "deletes " + id, needs: kernel.EditRecords, refused: id == "no-bank",
		run: func() (kernel.Receipt, error) { return s.h.Accounts.RemoveInstitution(s.ctx, id) },
		does: func(k *sketch) {
			for account, a := range k.accounts {
				if a.bank == id {
					k.change(account, func(a *drawn) { a.bank, a.bankName = "", k.banks[id] })
				}
			}
			delete(k.banks, id)
		}}
}

func (s *story) sweep() act {
	id, from, to := s.newID("sweep"), s.some(), s.some()
	a, b := s.now.accounts[from], s.now.accounts[to]
	return act{what: "keeps 10 in " + from + " and moves the rest to " + to, needs: kernel.EditRecords,
		refused: !s.there(from, to) || from == to || a.away || b.away || a.currency != b.currency,
		run: func() (kernel.Receipt, error) {
			return s.h.Accounts.AddSweepRule(s.ctx, accounts.SweepDraft{ID: id, FromAccountID: from, ToAccountID: to, Keep: money.New(1000, a.currency)})
		},
		does: func(k *sketch) { k.sweeps[id] = [2]string{from, to} }}
}

func (s *story) unsweep() act {
	id := pickOf(s, append(slices.Sorted(maps.Keys(s.now.sweeps)), "no-sweep")) // deleting what is gone already is no mistake
	return act{what: "deletes " + id, needs: kernel.EditRecords, run: func() (kernel.Receipt, error) { return s.h.Accounts.RemoveSweepRule(s.ctx, id) },
		does: func(k *sketch) { delete(k.sweeps, id) }}
}

func (s *story) start() act {
	id := s.some()
	return act{what: "starts everybody with " + id, needs: kernel.EditRecords, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.SetHouseholdDefault(s.ctx, id) }, does: func(k *sketch) { k.first = id }}
}

func (s *story) startOwn() act {
	id, who := s.some(), s.who
	return act{what: "starts with " + id, needs: kernel.EditOwn, refused: !s.there(id) || s.now.accounts[id].away,
		run: func() (kernel.Receipt, error) { return s.h.Accounts.SetMemberDefault(s.ctx, id) }, does: func(k *sketch) { k.firsts[who] = id }}
}

func (s *story) goal() act {
	id, account := s.newID("goal"), s.some()
	a := s.now.accounts[account]
	target := money.New(500_000, a.currency)
	return act{what: "saves in " + account, needs: kernel.EditRecords, refused: !s.there(account) || a.away,
		run: func() (kernel.Receipt, error) {
			return s.h.Goals.Add(s.ctx, goals.Draft{ID: id, Name: id, Measure: goals.Money, Currency: a.currency, Target: &target, AccountID: account, OwnerID: domain.GroupOwnerID})
		}, does: func(*sketch) {}}
}

func (s *story) bill() act {
	id, account := s.newID("bill"), s.some()
	a := s.now.accounts[account]
	return act{what: "pays a bill from " + account, needs: kernel.EditRecords, refused: !s.there(account) || a.away,
		run: func() (kernel.Receipt, error) {
			return s.h.Recurring.Add(s.ctx, recurring.Draft{ID: id, Name: id, Amount: money.New(-2_000, a.currency), Cadence: domain.CadenceMonthly,
				NextDue: s.h.Kernel.Today().Add(9 * 24 * time.Hour), AccountID: account, CategoryID: "c-food"})
		}, does: func(*sketch) {}}
}

func (s *story) rule() act {
	id, account := s.newID("rule"), s.some()
	return act{what: "makes a rule for " + account, needs: kernel.EditRecords, refused: !s.there(account),
		run: func() (kernel.Receipt, error) {
			return s.h.Rules.Add(s.ctx, rules.Draft{ID: id, Text: id, AccountID: account, Category: "c-food"})
		}, does: func(*sketch) {}}
}

// favourite keeps an entry as a template, which names its account.
func (s *story) favourite() act {
	id, entry := s.newID("template"), "no-entry"
	for _, account := range slices.Sorted(maps.Keys(s.now.accounts)) {
		for held := range s.now.accounts[account].holds {
			if strings.HasPrefix(held, "t-") && (entry == "no-entry" || held < entry) {
				entry = held
			}
		}
	}
	return act{what: "keeps " + entry + " as a template", needs: kernel.EditRecords, refused: entry == "no-entry",
		run: func() (kernel.Receipt, error) { return s.h.Transactions.SaveTemplate(s.ctx, id, entry) }, does: func(*sketch) {}}
}

func (s *story) join() act {
	id := s.newID("person")
	role := pickOf(s, []domain.MemberRole{domain.RoleAdmin, domain.RoleViewer})
	return act{what: "adds " + id, needs: kernel.ManageMembers, run: func() (kernel.Receipt, error) {
		return s.h.Household.AddPerson(s.ctx, household.PersonDraft{ID: id, Name: id, Role: role})
	}, does: func(k *sketch) { k.people[id] = role }}
}

func (s *story) role() act {
	id := pickOf(s, slices.DeleteFunc(slices.Sorted(maps.Keys(s.now.people)), func(id string) bool { return id == "m1" }))
	role := pickOf(s, []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer})
	form, err := s.h.Household.PersonForm(s.ctx, id)
	s.ok(err)
	form.Edit.Role = role
	return act{what: fmt.Sprint("makes ", id, " ", role), needs: kernel.ManageMembers,
		run: func() (kernel.Receipt, error) { return s.h.Household.EditPerson(s.ctx, form.Edit) }, does: func(k *sketch) { k.people[id] = role }}
}

// leave removes somebody. What is theirs goes to m1 or to the household.
func (s *story) leave() act {
	gone, heir := pickOf(s, slices.Sorted(maps.Keys(s.now.people))), pickOf(s, []string{"m1", ""})
	if len(s.now.people) < 3 || gone == "m1" {
		return s.join()
	}
	return act{what: gone + " leaves, for " + heir, needs: kernel.ManageMembers,
		run: func() (kernel.Receipt, error) { return s.h.Household.RemovePerson(s.ctx, gone, heir) },
		does: func(k *sketch) {
			delete(k.people, gone)
			delete(k.firsts, gone)
			for id, a := range k.accounts {
				if a.owner == gone {
					k.change(id, func(a *drawn) {
						if a.owner = heir; heir == "" {
							a.owner = domain.GroupOwnerID
						}
					})
				}
			}
			s.who = "m1"
			_ = s.dev.Choose("m1")
		}}
}

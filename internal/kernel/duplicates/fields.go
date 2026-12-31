// SPDX-License-Identifier: MIT

package duplicates

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// parts are what a transaction says in one field, in a form that can be compared. A field with nothing in
// it says nothing.
type parts map[string]string

// field is one detail that entries can disagree about.
type field struct {
	name  Field
	label string
	says  func(version) parts
	show  func(version) Value
	// set takes the value over. Only what is not there yet is taken when fill is set.
	set func(to *version, from version, fill bool)
	// agree reports whether two values can both be kept. Without it their parts must not differ.
	agree func(a, b parts) bool
}

// version is the transaction of an entry that the group is about, with what it is linked to.
type version struct {
	dedupe.Entry
	row domain.Transaction
	// due is the match with a due date of a bill, debt the payment on a debt it was recorded as.
	due  *domain.TxnLink
	debt *domain.DebtPaymentLink
}

func (f field) agreed(a, b parts) bool {
	if f.agree != nil {
		return f.agree(a, b)
	}
	for name, value := range a {
		if other, both := b[name]; both && other != value {
			return false
		}
	}
	return true
}

// single is a field with one id, which says nothing when the record is gone.
func single(id string, records map[string]string) parts {
	if _, there := records[id]; !there {
		return nil
	}
	return parts{"id": id}
}

func words(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), " ")) }

// fields returns what entries can disagree about, in the order of the Field constants.
func (b *books) fields(n namesOf, hasTransfer bool) []field {
	out := []field{
		{name: FieldDay,
			says: func(c version) parts { return parts{"day": c.row.Date.Format(time.DateOnly)} },
			show: func(c version) Value { return Value{Day: dateutil.CalendarDayUTC(c.row.Date)} },
			set:  func(*version, version, bool) {}}, // see plan.days
		{name: FieldDescription, says: description, agree: func(a, b parts) bool { return within(a, b) || within(b, a) },
			show: func(c version) Value {
				said := []string{strings.TrimSpace(c.row.Payee), strings.TrimSpace(c.row.Desc)}
				if said[0] == "" || words(said[0]) == words(said[1]) {
					said = said[1:]
				}
				return Value{Text: strings.Join(slices.DeleteFunc(said, func(s string) bool { return s == "" }), ", ")}
			},
			set: func(to *version, from version, fill bool) {
				if !fill || len(description(*to)) == 0 {
					to.row.Payee, to.row.Desc = from.row.Payee, from.row.Desc
				}
			}},
		categoryField(n),
		{name: FieldMembers, says: func(c version) parts {
			owners := ownersOf(c.row, n)
			if len(owners) == 0 {
				return nil
			}
			slices.Sort(owners)
			return parts{"members": strings.Join(owners, "\x1f")}
		}, show: func(c version) Value { return Value{Names: lookUp(n.members, ownersOf(c.row, n))} },
			set: func(to *version, from version, fill bool) {
				if !fill || len(ownersOf(to.row, n)) == 0 {
					to.row.SetOwners(from.row.Owners())
				}
			}},
		idField(FieldGoal, n.goals, func(t *domain.Transaction) *string { return &t.GoalID }),
		idField(FieldHolding, n.holdings, func(t *domain.Transaction) *string { return &t.HoldingID }),
		b.billField(n),
		{name: FieldReports, says: func(c version) parts { return parts{"out": strconv.FormatBool(c.row.ExcludeFromReports)} },
			show: func(c version) Value { on := !c.row.ExcludeFromReports; return Value{On: &on} },
			set: func(to *version, from version, fill bool) {
				if !fill {
					to.row.ExcludeFromReports = from.row.ExcludeFromReports
				}
			}},
		moneyBackField(hasTransfer),
	}
	for _, def := range n.own {
		out = append(out, ownField(def))
	}
	return out
}

func description(c version) parts {
	out := parts{}
	for _, text := range []string{words(c.row.Payee), words(c.row.Desc)} {
		if text != "" {
			out[text] = text
		}
	}
	return out
}

// within reports whether b says everything that a does.
func within(a, b parts) bool {
	for name, value := range a {
		if b[name] != value {
			return false
		}
	}
	return true
}

func categoryField(n namesOf) field {
	return field{name: FieldCategory, says: func(c version) parts {
		if c.row.HasSplits() {
			lines := make([]string, len(c.row.Splits))
			for i, line := range c.row.Splits {
				lines[i] = fmt.Sprintf("%s\x1f%d\x1f%s", line.CategoryID, line.Amount.Amount, line.MemberID)
			}
			slices.Sort(lines)
			return parts{"id": "split " + strings.Join(lines, "\x1e")}
		}
		return single(c.row.CategoryID, n.categories)
	}, show: func(c version) Value {
		if !c.row.HasSplits() {
			return Value{Names: lookUp(n.categories, []string{c.row.CategoryID})}
		}
		var ids []string
		for _, line := range c.row.Splits {
			if !slices.Contains(ids, line.CategoryID) {
				ids = append(ids, line.CategoryID)
			}
		}
		return Value{Names: lookUp(n.categories, ids), Split: true}
	}, set: func(to *version, from version, fill bool) {
		if to.row.IsTransfer() {
			return
		}
		if fill && (to.row.HasSplits() || n.categories[to.row.CategoryID] != "") {
			return
		}
		if from.row.HasSplits() {
			to.row.SetSplits(slices.Clone(from.row.Splits))
			if shared, err := txnlinks.WithAmount(to.row, to.row.Amount); err == nil { // the amounts can differ
				to.row = shared
			}
		} else {
			to.row.SetCategory(from.row.CategoryID)
		}
	}}
}

func idField(name Field, records map[string]string, at func(*domain.Transaction) *string) field {
	return field{name: name,
		says: func(c version) parts { return single(*at(&c.row), records) },
		show: func(c version) Value { return Value{Names: lookUp(records, []string{*at(&c.row)})} },
		set: func(to *version, from version, fill bool) {
			if _, there := records[*at(&to.row)]; !fill || !there {
				*at(&to.row) = *at(&from.row)
			}
		}}
}

// billField is what a payment pays: a debt or a subscription by the transaction itself, a due date of a
// bill or a debt by a link. An entry can say several of them.
func (b *books) billField(n namesOf) field {
	return field{name: FieldBill, says: func(c version) parts {
		out := parts{}
		if _, there := b.accounts[c.row.BillAccountID]; there {
			out["account"] = c.row.BillAccountID
		}
		if c.debt != nil {
			out["account"] = c.debt.DebtAccountID
		}
		if c.row.SubscriptionName != "" {
			out["subscription"] = words(c.row.SubscriptionName)
		}
		if c.due != nil {
			out["due"] = domain.OccurrenceKey(c.due.RecurringID, c.due.OccurrenceDate)
		}
		return out
	}, show: func(c version) Value {
		var said []string
		add := func(name string) {
			if name != "" && !slices.Contains(said, name) {
				said = append(said, name)
			}
		}
		if c.due != nil {
			add(n.bills[c.due.RecurringID])
		}
		add(b.accounts[c.row.BillAccountID].Name)
		if c.debt != nil {
			add(b.accounts[c.debt.DebtAccountID].Name)
		}
		add(c.row.SubscriptionName)
		return Value{Names: said}
	}, set: func(to *version, from version, fill bool) {
		if !fill {
			to.row.BillAccountID, to.row.SubscriptionName, to.due, to.debt = "", "", nil, nil
		}
		if !to.row.IsTransfer() {
			to.row.BillAccountID = cmp.Or(to.row.BillAccountID, from.row.BillAccountID)
			to.row.SubscriptionName = cmp.Or(to.row.SubscriptionName, from.row.SubscriptionName)
		}
		to.due = cmp.Or(to.due, from.due)
		// What a lender said about a payment is worth more than an estimate of it.
		if to.debt == nil || from.debt != nil && to.debt.Estimated && !from.debt.Estimated && to.debt.DebtAccountID == from.debt.DebtAccountID {
			to.debt = from.debt
		}
	}}
}

// ownField is a field the household added.
func ownField(def customfields.Def) field {
	text := func(c version) string {
		switch v := c.row.Custom[def.Key].(type) {
		case nil:
			return ""
		case float64: // float: a number the household typed, which is no amount of money
			return strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return field{name: Field("custom:" + def.ID), label: def.Label, says: func(c version) parts {
		if text(c) == "" {
			return nil
		}
		return parts{"value": text(c)}
	}, show: func(c version) Value {
		said := text(c)
		if on, isBool := c.row.Custom[def.Key].(bool); isBool {
			return Value{On: &on}
		}
		if day, err := dateutil.ParseDate(said); def.Type == customfields.TypeDate && err == nil {
			return Value{Day: day}
		}
		return Value{Text: said}
	}, set: func(to *version, from version, fill bool) {
		if fill && text(*to) != "" {
			return
		}
		to.row.Custom = maps.Clone(to.row.Custom)
		if to.row.Custom == nil {
			to.row.Custom = map[string]any{}
		}
		to.row.Custom[def.Key] = from.row.Custom[def.Key]
	}}
}

// ownersOf returns the members a transaction is for. The household as a whole is nobody.
func ownersOf(t domain.Transaction, n namesOf) []string {
	return slices.DeleteFunc(t.Owners(), func(id string) bool { _, there := n.members[id]; return !there })
}

func moneyBackEligible(t domain.Transaction) bool {
	return !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.Amount.IsPositive()
}

func moneyBackField(hasTransfer bool) field {
	return field{
		name: FieldMoneyBack,
		says: func(c version) parts {
			if hasTransfer || !moneyBackEligible(c.row) {
				return nil
			}
			return parts{"back": strconv.FormatBool(c.row.MoneyBack)}
		},
		show: func(c version) Value {
			on := c.row.MoneyBack
			return Value{On: &on}
		},
		set: func(to *version, from version, fill bool) {
			if !fill && moneyBackEligible(to.row) {
				to.row.MoneyBack = from.row.MoneyBack
			}
		},
	}
}

func lookUp(names map[string]string, ids []string) []string {
	var out []string
	for _, id := range ids {
		if name, ok := names[id]; ok {
			out = append(out, name)
		}
	}
	return out
}

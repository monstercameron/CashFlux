// SPDX-License-Identifier: MIT

package household

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// heirKey is where it is kept who got the things of somebody who left. A device that added something for
// that person before it heard of the removal gives it to the same heir.
const heirKey = "cashflux:household:left:heir:"

// ownKeys start the names of values that only say how one person uses the app. They go with the person.
var ownKeys = []string{"cashflux:nav-menu:", "cashflux:budgets:sweepprompt:member:"}

// ownParts are values with a part for each person, by the id of the person.
var ownParts = []string{"cashflux:reports", "cashflux:networth:choices"}

// NameKey is the value that says what somebody who left was called, for the costs that still name them.
func NameKey(personID string) string { return leftKey + personID }

// HeirOf returns who has the things of somebody who left now, or "" for the household. An heir who left
// as well passed them on.
func HeirOf(r kernel.Reader, personID string) (string, error) {
	seen := map[string]bool{"": true, personID: true}
	for {
		heir, _, err := kernel.Value(r, kernel.Values, heirKey+personID)
		if err != nil || seen[heir] {
			return "", err
		}
		if _, here, err := kernel.Get(r, kernel.Members, heir); err != nil || here {
			return heir, err
		}
		seen[heir], personID = true, heir
	}
}

// Forget gives everything that names somebody who is gone to the heir, or to the household when heirID is
// empty. Costs and payments between people stay as they are and get the name to go with them. Removing a
// person uses it, and sync when the other device added something for a person that this one removed.
func Forget(tx *kernel.Tx, personID, heirID, name string) error {
	t, err := (&facts{r: tx}).theirs(personID)
	if err != nil {
		return err
	}
	if err := t.pass(tx, heirID); err != nil {
		return err
	}
	if err := passValues(tx, personID, heirID); err != nil {
		return err
	}
	owes, err := inDeals(tx, personID)
	if err != nil || !owes || name == "" {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, NameKey(personID), name)
}

// inDeals reports whether a cost or a payment names somebody.
func inDeals(r kernel.Reader, personID string) (bool, error) {
	costs, err := kernel.List(r, kernel.SharedExpenses)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(costs, func(c domain.SharedExpense) bool {
		return c.PayerID == personID || slices.ContainsFunc(c.Shares, func(s domain.SharedExpenseShare) bool { return s.MemberID == personID })
	}) {
		return true, nil
	}
	payments, err := kernel.List(r, kernel.Settlements)
	return slices.ContainsFunc(payments, func(p domain.Settlement) bool { return p.FromID == personID || p.ToID == personID }), err
}

// passValues puts the heir in the place of somebody in saved filters, and forgets how they used the app.
func passValues(tx *kernel.Tx, personID, heirID string) error {
	for _, key := range ownKeys {
		if err := kernel.ClearValue(tx, kernel.Values, key+personID); err != nil {
			return err
		}
	}
	for _, place := range []struct {
		space kernel.Keyspace
		name  string
	}{
		{kernel.SettingValues, "cashflux:saved-txn-views"}, {kernel.Values, "cashflux:tx-filter"},
		{kernel.Values, ownParts[0]}, {kernel.Values, ownParts[1]},
	} {
		raw, _, err := kernel.Value(tx, place.space, place.name)
		if err != nil {
			return err
		}
		if !strings.Contains(raw, personID) {
			continue
		}
		next, err := passIn(raw, personID, heirID, slices.Contains(ownParts, place.name))
		if err != nil {
			return fmt.Errorf("household: %s: %w", place.name, err)
		}
		if next == raw {
			continue
		}
		if err := kernel.SetValue(tx, place.space, place.name, next); err != nil {
			return err
		}
	}
	return nil
}

// passIn puts to in the place of from in the fields for people of stored JSON, or leaves from out when to is
// empty. With parts the value has a part for each person, and that of from goes. What cannot be read stays.
func passIn(raw, from, to string, parts bool) (string, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return raw, nil
	}
	changed := false
	if fields, ok := value.(map[string]any); ok && parts {
		if _, changed = fields[from]; changed {
			delete(fields, from)
		}
	}
	swap := func(ids []string) []string {
		next, found := swapped(ids, from, to)
		changed = changed || found
		return next
	}
	var walk func(value any, people bool) (any, error)
	walk = func(value any, people bool) (any, error) {
		switch v := value.(type) {
		case map[string]any:
			for key, inner := range v {
				next, err := walk(inner, key == "member" || key == "members" || key == "memberIds")
				if err != nil {
					return nil, err
				}
				v[key] = next
			}
		case []any:
			ids, texts := make([]string, 0, len(v)), people
			for i, inner := range v {
				if id, ok := inner.(string); ok && people {
					ids = append(ids, id)
					continue
				}
				texts = false
				next, err := walk(inner, false)
				if err != nil {
					return nil, err
				}
				v[i] = next
			}
			if texts {
				return swap(ids), nil
			}
		case string:
			if people {
				return strings.Join(swap(strings.Split(v, ",")), ","), nil
			}
			if strings.HasPrefix(v, "{") && strings.Contains(v, from) { // a view is stored as text
				next, err := passIn(v, from, to, false)
				changed = changed || next != v
				return next, err
			}
		}
		return value, nil
	}
	value, err := walk(value, false)
	if err != nil || !changed {
		return raw, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

// swapped puts to in the place of from in a list of people, once, or leaves from out when to is empty. It says
// whether from was in the list.
func swapped(ids []string, from, to string) (out []string, found bool) {
	if !slices.Contains(ids, from) {
		return ids, false
	}
	for _, id := range ids {
		if id == from {
			id = to
		}
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, true
}

// ForgetPayments takes payments that are gone off the costs that were split from them. The costs stay.
func ForgetPayments(tx *kernel.Tx, gone map[string]bool) (unlinked bool, err error) {
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return false, err
	}
	for _, cost := range costs {
		if cost.TransactionID == "" || !gone[cost.TransactionID] {
			continue
		}
		cost.TransactionID = ""
		if err := kernel.Put(tx, kernel.SharedExpenses, cost); err != nil {
			return unlinked, err
		}
		unlinked = true
	}
	return unlinked, nil
}

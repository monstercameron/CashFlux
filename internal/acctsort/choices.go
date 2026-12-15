// SPDX-License-Identifier: MIT

package acctsort

import (
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Choice is one account offered by an account picker.
type Choice struct {
	// ID is the account id the picker commits.
	ID string
	// Label is the account name, with its type appended when another offered
	// account has the same name but a different type ("Chase · Credit card").
	Label string
	// Group is the section the account is listed under.
	Group Group
}

// Choices returns the accounts a picker offers, in [ForPicker] order. Archived
// accounts are left out unless their id is in keep, so a record that already
// points at an archived account still shows it.
func Choices(accounts []domain.Account, keep ...string) []Choice {
	ordered := ForPicker(accounts)
	visible := make([]domain.Account, 0, len(ordered))
	nameTypes := make(map[string]map[domain.AccountType]struct{}, len(ordered))
	for _, a := range ordered {
		if a.Archived && !contains(keep, a.ID) {
			continue
		}
		visible = append(visible, a)
		name := normName(a.Name)
		if nameTypes[name] == nil {
			nameTypes[name] = make(map[domain.AccountType]struct{})
		}
		nameTypes[name][a.Type] = struct{}{}
	}
	out := make([]Choice, 0, len(visible))
	for _, a := range visible {
		label := a.Name
		if len(nameTypes[normName(a.Name)]) > 1 {
			label += " · " + TypeCue(a.Type)
		}
		out = append(out, Choice{ID: a.ID, Label: label, Group: GroupOf(a.Type)})
	}
	return out
}

// TypeCue is the short readable form of an account type used to tell apart two
// accounts with the same name: "credit_card" becomes "Credit card".
func TypeCue(t domain.AccountType) string {
	label := strings.ReplaceAll(string(t), "_", " ")
	if label == "" {
		return "Other"
	}
	runes := []rune(label)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func normName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func contains(ids []string, id string) bool {
	for _, x := range ids {
		if x == id && id != "" {
			return true
		}
	}
	return false
}

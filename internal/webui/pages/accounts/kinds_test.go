// SPDX-License-Identifier: MIT

package accounts

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// The form lists the types itself, so this keeps it in step with what the rest of CashFlux takes them
// for.
func TestKindsAreThoseOfTheKernel(t *testing.T) {
	seen := map[domain.AccountType]bool{domain.TypeUtilities: true}
	for _, group := range kinds {
		for _, name := range group.types {
			kind := domain.AccountType(name)
			if seen[kind] || !kind.Valid() {
				t.Errorf("%s is there twice or unknown", name)
			}
			seen[kind] = true
			if got := string(accountkind.OfType(kind)); got != group.kind {
				t.Errorf("%s is under %s, not %s", name, got, group.kind)
			}
			if kind.IsLiability() != group.debt {
				t.Errorf("%s: debt is %v", name, kind.IsLiability())
			}
		}
	}
	for _, kind := range domain.AllAccountTypes {
		if !seen[kind] {
			t.Errorf("%s cannot be chosen", kind)
		}
		if _, ok := Copy.Messages["web.accounts.type."+string(kind)]; !ok {
			t.Errorf("%s has no name", kind)
		}
	}
	for _, kind := range accountkind.All() {
		if _, ok := Copy.Messages["web.accounts.kind."+string(kind)]; !ok {
			t.Errorf("the kind %s has no name", kind)
		}
	}
	if household != domain.GroupOwnerID || otherType != string(domain.TypeOther) || utilitiesType != string(domain.TypeUtilities) {
		t.Error("a word of the kernel changed")
	}
}

// Nothing but a website may become a link.
func TestSafeSite(t *testing.T) {
	for text, want := range map[string]string{
		"bank.example": "https://bank.example", "http://bank.example/help": "http://bank.example/help",
		"": "", "javascript:alert(1)": "", "ftp://bank.example": "", "https://": "",
	} {
		got := ""
		if site := safeSite(text); site != nil {
			got = site.String()
		}
		if got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}

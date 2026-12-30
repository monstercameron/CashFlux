// SPDX-License-Identifier: MIT

package emergencypack

import (
	"strings"
	"testing"
	"time"
)

func samplePack() Pack {
	return Pack{
		GeneratedAt:     time.Date(2026, 7, 14, 0, 0, 0, 0, time.UTC),
		OwnerName:       "Cam",
		VaultHasEntries: true,
		Accounts: []AccountEntry{{
			Name:            "Everyday Checking",
			Institution:     "Chase",
			Type:            "Checking",
			Balance:         "$2,340.00",
			BeneficiaryNote: "TOD to Jane",
			Documents:       []DocEntry{{Label: "March statement", AttachedOn: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}},
		}},
		Institutions: []InstitutionEntry{{Name: "Chase", SupportPhone: "1-800-935-9935", Accounts: []string{"Everyday Checking"}}},
		Contacts:     []Contact{{Name: "Pat Lee", Role: "Attorney", Phone: "555-1000"}},
		ClosingNote:  "You've got this.",
	}
}

// The most important guarantee: no credential-ish content leaks into either render.
func TestNoCredentialsInRender(t *testing.T) {
	p := samplePack()
	for _, doc := range []string{RenderText(p), RenderHTML(p)} {
		low := strings.ToLower(doc)
		for _, bad := range []string{"password", "pin:", "login:", "passcode"} {
			if strings.Contains(low, bad) {
				t.Errorf("pack must never contain %q", bad)
			}
		}
		// It SHOULD point to the vault without exposing it.
		if !strings.Contains(low, "vault") {
			t.Errorf("pack should mention the encrypted vault")
		}
	}
}

func TestTextRenderIncludesKeyFacts(t *testing.T) {
	out := RenderText(samplePack())
	for _, want := range []string{"Everyday Checking", "Chase", "$2,340.00", "TOD to Jane", "1-800-935-9935", "Pat Lee", "You've got this."} {
		if !strings.Contains(out, want) {
			t.Errorf("text pack missing %q", want)
		}
	}
}

func TestHTMLEscapesUserContent(t *testing.T) {
	p := samplePack()
	p.Accounts[0].Notes = "<script>alert(1)</script>"
	out := RenderHTML(p)
	if strings.Contains(out, "<script>alert(1)</script>") {
		t.Errorf("user content must be HTML-escaped")
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Errorf("expected escaped script tag in output")
	}
}

func TestHTMLRenderUsesCashFluxFaviconSet(t *testing.T) {
	out := RenderHTML(samplePack())
	for _, link := range []string{
		`type="image/svg+xml" href="data:image/svg+xml,`,
		`href="/favicon.ico" sizes="48x48"`,
		`href="/favicon-32.png"`,
		`href="/apple-touch-icon.png"`,
		`rel="mask-icon" href="/favicon.svg" color="#2e8b57"`,
		`name="theme-color" content="#2e8b57"`,
	} {
		if !strings.Contains(out, link) {
			t.Errorf("emergency pack HTML missing favicon markup %q", link)
		}
	}
}

func TestNoVaultLineWhenEmpty(t *testing.T) {
	p := samplePack()
	p.VaultHasEntries = false
	out := RenderText(p)
	if !strings.Contains(out, "No saved logins are stored") {
		t.Errorf("empty-vault pack should state no logins are stored")
	}
}

func TestSortAccountsForPack(t *testing.T) {
	entries := []AccountEntry{
		{Name: "Z", Institution: "Wells"},
		{Name: "A", Institution: "Chase"},
		{Name: "B", Institution: "Chase"},
	}
	SortAccountsForPack(entries)
	if entries[0].Name != "A" || entries[1].Name != "B" || entries[2].Name != "Z" {
		t.Errorf("sort order wrong: %+v", entries)
	}
}

func TestHumanizesRawAccountTypeCodes(t *testing.T) {
	p := samplePack()
	p.Accounts = append(p.Accounts,
		AccountEntry{Name: "Personal Loan", Type: "personal_loan", Balance: "-$5,000.00"},
		AccountEntry{Name: "Visa", Type: "credit_card", Balance: "-$420.10"},
		AccountEntry{Name: "HELOC", Type: "line_of_credit", Balance: "$0.00"},
	)
	for _, out := range []string{RenderText(p), RenderHTML(p)} {
		for _, want := range []string{"Personal loan", "Credit card", "Line of credit"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected humanized account type %q in output", want)
			}
		}
		for _, bad := range []string{"personal_loan", "credit_card", "line_of_credit"} {
			if strings.Contains(out, bad) {
				t.Errorf("raw account type code %q leaked into output", bad)
			}
		}
	}
}

func TestSpanishRenderLocalizesDocumentAndAccountTypes(t *testing.T) {
	p := samplePack()
	p.Language = "es"
	p.Accounts[0].Type = "personal_loan"
	htmlOut := RenderHTML(p)
	if !strings.Contains(htmlOut, `<html lang="es">`) {
		t.Errorf("expected Spanish html lang attribute")
	}
	for _, out := range []string{RenderText(p), htmlOut} {
		for _, want := range []string{"Préstamo personal", "Saldo reciente", "14 jul 2026", "Cam", "$2,340.00"} {
			if !strings.Contains(out, want) {
				t.Errorf("Spanish pack missing %q", want)
			}
		}
		for _, bad := range []string{"personal_loan", "Recent balance", "In case of emergency"} {
			if strings.Contains(out, bad) {
				t.Errorf("Spanish pack leaked English/raw text %q", bad)
			}
		}
	}
}

// The contents of files are not synced, so whoever reads this on another device has to know where a
// document opens. Without a document there is nothing to say.
func TestSaysWhereDocumentsOpen(t *testing.T) {
	for language, want := range map[string]string{
		"en": "Each one opens only on the device where it was added.",
		"es": "Cada uno se abre solo en el dispositivo donde se añadió.",
	} {
		with := samplePack()
		with.Language = language
		without := with
		without.Accounts = []AccountEntry{{Name: "Everyday Checking"}}
		for name, render := range map[string]func(Pack) string{"text": RenderText, "HTML": RenderHTML} {
			if got := strings.Count(render(with), want); got != 1 {
				t.Errorf("%s, %s: it says %d times where a document opens", language, name, got)
			}
			if strings.Contains(render(without), want) {
				t.Errorf("%s, %s: it says where documents open and names none", language, name)
			}
		}
	}
}

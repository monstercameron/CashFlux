// SPDX-License-Identifier: MIT

// Package emergencypack builds the "in case of emergency" document (AC16): a single,
// plain-language pack a spouse or executor can read if something happens to you —
// which accounts exist, at which institutions, how to reach those institutions, what
// documents are filed, and any beneficiary / transfer-on-death notes you left. It is
// deliberately a pure renderer with no platform dependencies, so it unit-tests on
// native Go and — critically — makes ZERO network calls: the pack is generated on
// your own machine and never leaves it unless you choose to print or save it.
//
// PRIVACY CONTRACT (do not weaken):
//   - The pack NEVER contains passwords, PINs, or login credentials. Those live only
//     in the encrypted credential vault; this document merely NOTES that a vault
//     exists and how the executor can find it. Callers must not pass secrets in.
//   - Everything here is assembled from data the user already stored locally; the
//     renderer adds no external lookups.
//
// The tone is intentionally warm and calm — this is read at a hard moment.
package emergencypack

import (
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Contact is one person the reader may need to reach — an attorney, financial
// advisor, the named executor, a trusted relative.
type Contact struct {
	Name  string
	Role  string
	Phone string
	Email string
	Note  string
}

// DocEntry is one filed document listed in the pack (never the document's contents —
// just that it exists and where it is filed in the app).
type DocEntry struct {
	Label      string
	AttachedOn time.Time
	ExpiresOn  time.Time // zero when the document does not expire
}

// AccountEntry is one account as it appears in the pack. Balance is a PRE-FORMATTED
// money string (the caller formats through the app's money formatter) — the pure
// package never guesses currency formatting. BeneficiaryNote and Notes are the
// user's own plain-text notes; Documents lists filed paperwork.
type AccountEntry struct {
	Name            string
	Institution     string
	Type            string
	Balance         string
	BeneficiaryNote string
	Notes           string
	Documents       []DocEntry
}

// InstitutionEntry is one institution and how to reach its support line. SupportURL
// is a public web address only — never a stored login.
type InstitutionEntry struct {
	Name         string
	SupportPhone string
	SupportURL   string
	Note         string
	Accounts     []string // account names held here, for the roll-up
}

// Pack is the fully-assembled input to the renderers. The caller gathers it from the
// local dataset; the renderers only format it.
type Pack struct {
	GeneratedAt time.Time
	OwnerName   string
	// Language selects the output language (for example "es" for Spanish; empty defaults to English).
	Language string
	// VaultHasEntries is true when the credential vault holds at least one login, so
	// the pack can point the reader to it WITHOUT ever revealing its contents.
	VaultHasEntries bool
	Accounts        []AccountEntry
	Institutions    []InstitutionEntry
	Contacts        []Contact
	// ClosingNote is an optional personal message the user adds to the reader.
	ClosingNote string
}

type packCopy struct {
	lang, title, preparedFor, preparedOn  string
	intro, vaultLine, noVault, safetyLine string
	accountsTitle, noAccountsText         string
	noAccountsHTML, typeLabel, balLabel   string
	beneficiaryLabel, notesLabel          string
	docOnFile, docFiled, docExpires       string
	docWhere                              string
	instTitle, noInstText, noInstHTML     string
	supportPhone, supportWeb, heldHere    string
	contactsTitle, phoneLabel, emailLabel string
	noteFrom, defaultOwner                string
	months                                [12]string
	accountTypes                          map[string]string
}

var enCopy = packCopy{
	lang:             "en",
	title:            "In case of emergency",
	preparedFor:      "Prepared for the family of ",
	preparedOn:       "Prepared on ",
	intro:            "This document was prepared by CashFlux on this computer so that someone you trust can find their way around your finances if you are not able to help. Take your time. Nothing here needs to be done today.",
	vaultLine:        "Your saved logins are kept in CashFlux's encrypted vault, which you can open in the app. For your safety, no sign-in details are printed in this document.",
	noVault:          "No saved logins are stored in CashFlux. You may need to contact each institution directly to gain access.",
	safetyLine:       "This document may list account names and balances. Please keep it somewhere private and secure.",
	accountsTitle:    "Accounts",
	noAccountsText:   "(No accounts were recorded.)",
	noAccountsHTML:   "No accounts were recorded.",
	typeLabel:        "Type",
	balLabel:         "Recent balance",
	beneficiaryLabel: "Beneficiary / transfer-on-death",
	notesLabel:       "Notes",
	docOnFile:        "Document on file: ",
	docFiled:         "filed ",
	docExpires:       "renews/expires ",
	docWhere:         "The documents named here are files in CashFlux. Each one opens only on the device where it was added.",
	instTitle:        "Institutions",
	noInstText:       "(No institutions were recorded.)",
	noInstHTML:       "No institutions were recorded.",
	supportPhone:     "Support phone",
	supportWeb:       "Support website",
	heldHere:         "Accounts held here",
	contactsTitle:    "People to contact",
	phoneLabel:       "Phone",
	emailLabel:       "Email",
	noteFrom:         "A note from ",
	defaultOwner:     "the account holder",
	months:           [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
	accountTypes: map[string]string{
		"checking":       "Checking",
		"debit":          "Debit",
		"savings":        "Savings",
		"cash":           "Cash",
		"credit_card":    "Credit card",
		"line_of_credit": "Line of credit",
		"loan":           "Loan",
		"personal_loan":  "Personal loan",
		"mortgage":       "Mortgage",
		"utilities":      "Utilities",
		"investment":     "Investment",
		"retirement":     "Retirement",
		"crypto":         "Crypto",
		"property":       "Property",
		"vehicle":        "Vehicle",
		"other":          "Other",
	},
}

var esCopy = packCopy{
	lang:             "es",
	title:            "En caso de emergencia",
	preparedFor:      "Preparado para la familia de ",
	preparedOn:       "Preparado el ",
	intro:            "Este documento se ha preparado con CashFlux en este equipo para que alguien de tu confianza pueda orientarse en tus finanzas si no puedes ayudar. Tómate tu tiempo. Nada aquí requiere hacerse hoy.",
	vaultLine:        "Tus datos de acceso guardados están en la caja fuerte cifrada de CashFlux, que puedes abrir desde la aplicación. Por tu seguridad, en este documento no se imprime ninguna clave ni dato de acceso.",
	noVault:          "No hay datos de acceso guardados en CashFlux. Es posible que debas ponerte en contacto directamente con cada entidad.",
	safetyLine:       "Este documento puede incluir nombres de cuentas y saldos. Guárdalo en un lugar privado y seguro.",
	accountsTitle:    "Cuentas",
	noAccountsText:   "(No hay cuentas registradas.)",
	noAccountsHTML:   "No hay cuentas registradas.",
	typeLabel:        "Tipo",
	balLabel:         "Saldo reciente",
	beneficiaryLabel: "Beneficiario / traspaso por fallecimiento",
	notesLabel:       "Notas",
	docOnFile:        "Documento guardado: ",
	docFiled:         "archivado el ",
	docExpires:       "renueva/vence el ",
	docWhere:         "Los documentos que se nombran aquí son archivos de CashFlux. Cada uno se abre solo en el dispositivo donde se añadió.",
	instTitle:        "Entidades",
	noInstText:       "(No hay entidades registradas.)",
	noInstHTML:       "No hay entidades registradas.",
	supportPhone:     "Teléfono de atención",
	supportWeb:       "Sitio web de atención",
	heldHere:         "Cuentas en esta entidad",
	contactsTitle:    "Personas de contacto",
	phoneLabel:       "Teléfono",
	emailLabel:       "Correo electrónico",
	noteFrom:         "Nota de ",
	defaultOwner:     "la persona titular",
	months:           [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"},
	accountTypes: map[string]string{
		"checking":       "Cuenta corriente",
		"debit":          "Cuenta de débito",
		"savings":        "Ahorros",
		"cash":           "Efectivo",
		"credit_card":    "Tarjeta de crédito",
		"line_of_credit": "Línea de crédito",
		"loan":           "Préstamo",
		"personal_loan":  "Préstamo personal",
		"mortgage":       "Hipoteca",
		"utilities":      "Suministros",
		"investment":     "Inversión",
		"retirement":     "Jubilación",
		"crypto":         "Criptoactivos",
		"property":       "Inmueble",
		"vehicle":        "Vehículo",
		"other":          "Otro",
	},
}

func copyFor(language string) packCopy {
	low := strings.ToLower(strings.TrimSpace(language))
	if low == "es" || strings.HasPrefix(low, "es-") || strings.HasPrefix(low, "es_") {
		return esCopy
	}
	return enCopy
}

func (p Pack) vaultParagraph(c packCopy) string {
	if p.VaultHasEntries {
		return c.vaultLine
	}
	return c.noVault
}

func fmtDate(t time.Time, c packCopy) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d %s %d", t.Day(), c.months[t.Month()-1], t.Year())
}

// formatAccountType turns raw enum codes like "personal_loan" into plain language in the pack's
// language, while leaving already-humanized labels intact.
func formatAccountType(raw string, c packCopy) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	norm := strings.ToLower(strings.ReplaceAll(trimmed, " ", "_"))
	if label, ok := c.accountTypes[norm]; ok {
		return label
	}
	if strings.Contains(trimmed, "_") {
		words := strings.ReplaceAll(trimmed, "_", " ")
		runes := []rune(words)
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
	return trimmed
}

func formatDocSummary(d DocEntry, c packCopy) string {
	text := d.Label
	if on := fmtDate(d.AttachedOn, c); on != "" {
		text += " (" + c.docFiled + on + ")"
	}
	if ex := fmtDate(d.ExpiresOn, c); ex != "" {
		text += " — " + c.docExpires + ex
	}
	return text
}

func orName(n string, c packCopy) string {
	if strings.TrimSpace(n) == "" {
		return c.defaultOwner
	}
	return n
}

// RenderText produces the pack as plain UTF-8 text — the most portable form, safe to
// print or save anywhere. It never contains credentials.
func RenderText(p Pack) string {
	c := copyFor(p.Language)
	var b strings.Builder
	line := func(s string) { b.WriteString(s); b.WriteByte('\n') }

	line(strings.ToUpper(c.title))
	if p.OwnerName != "" {
		line(c.preparedFor + p.OwnerName)
	}
	if !p.GeneratedAt.IsZero() {
		line(c.preparedOn + fmtDate(p.GeneratedAt, c))
	}
	line("")
	line(c.intro)
	line("")
	line(p.vaultParagraph(c))
	line(c.safetyLine)

	renderTextAccounts(line, p.Accounts, c)
	renderTextInstitutions(line, p.Institutions, c)
	renderTextContacts(line, p.Contacts, c)

	if strings.TrimSpace(p.ClosingNote) != "" {
		line("")
		line("— " + strings.ToUpper(c.noteFrom+orName(p.OwnerName, c)) + " —")
		line(p.ClosingNote)
	}
	return b.String()
}

// namesDocuments reports whether the pack names a document. The reader then has to know on which device
// it opens, because the contents of files are not synced.
func namesDocuments(accounts []AccountEntry) bool {
	return slices.ContainsFunc(accounts, func(a AccountEntry) bool { return len(a.Documents) > 0 })
}

func renderTextAccounts(line func(string), accounts []AccountEntry, c packCopy) {
	line("")
	line("— " + strings.ToUpper(c.accountsTitle) + " —")
	if len(accounts) == 0 {
		line(c.noAccountsText)
	}
	if namesDocuments(accounts) {
		line(c.docWhere)
	}
	for _, a := range accounts {
		line("")
		head := "• " + a.Name
		if a.Institution != "" {
			head += "  (" + a.Institution + ")"
		}
		line(head)
		if kind := formatAccountType(a.Type, c); kind != "" {
			line("   " + c.typeLabel + ": " + kind)
		}
		if a.Balance != "" {
			line("   " + c.balLabel + ": " + a.Balance)
		}
		if strings.TrimSpace(a.BeneficiaryNote) != "" {
			line("   " + c.beneficiaryLabel + ": " + a.BeneficiaryNote)
		}
		if strings.TrimSpace(a.Notes) != "" {
			line("   " + c.notesLabel + ": " + a.Notes)
		}
		for _, d := range a.Documents {
			line("   " + c.docOnFile + formatDocSummary(d, c))
		}
	}
}

func renderTextInstitutions(line func(string), institutions []InstitutionEntry, c packCopy) {
	line("")
	line("— " + strings.ToUpper(c.instTitle) + " —")
	if len(institutions) == 0 {
		line(c.noInstText)
	}
	for _, in := range institutions {
		line("")
		line("• " + in.Name)
		if in.SupportPhone != "" {
			line("   " + c.supportPhone + ": " + in.SupportPhone)
		}
		if in.SupportURL != "" {
			line("   " + c.supportWeb + ": " + in.SupportURL)
		}
		if len(in.Accounts) > 0 {
			line("   " + c.heldHere + ": " + strings.Join(in.Accounts, ", "))
		}
		if strings.TrimSpace(in.Note) != "" {
			line("   " + c.notesLabel + ": " + in.Note)
		}
	}
}

func renderTextContacts(line func(string), contacts []Contact, c packCopy) {
	if len(contacts) == 0 {
		return
	}
	line("")
	line("— " + strings.ToUpper(c.contactsTitle) + " —")
	for _, ct := range contacts {
		line("")
		head := "• " + ct.Name
		if ct.Role != "" {
			head += "  (" + ct.Role + ")"
		}
		line(head)
		if ct.Phone != "" {
			line("   " + c.phoneLabel + ": " + ct.Phone)
		}
		if ct.Email != "" {
			line("   " + c.emailLabel + ": " + ct.Email)
		}
		if strings.TrimSpace(ct.Note) != "" {
			line("   " + c.notesLabel + ": " + ct.Note)
		}
	}
}

// RenderHTML produces a self-contained, printable HTML document (all styles inline
// in a <style> block, no external assets or scripts, no network calls). Every piece
// of user text is HTML-escaped. It never contains credentials.
func RenderHTML(p Pack) string {
	c := copyFor(p.Language)
	e := html.EscapeString
	var b strings.Builder
	w := func(s string) { b.WriteString(s) }

	w("<!doctype html><html lang=\"" + e(c.lang) + "\"><head><meta charset=\"utf-8\">")
	w("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">")
	w("<link rel=\"icon\" type=\"image/svg+xml\" href=\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100'%3E%3Crect width='100' height='100' rx='22' fill='%232e8b57'/%3E%3Cpath d='M77 30C70 22 59 18 48 20 32 23 23 35 23 50s9 27 25 30c11 2 22-2 29-10' fill='none' stroke='%23052e13' stroke-width='14' stroke-linecap='round'/%3E%3C/svg%3E\" sizes=\"any\">")
	w("<link rel=\"icon\" href=\"/favicon.ico\" sizes=\"48x48\"><link rel=\"icon\" type=\"image/png\" sizes=\"32x32\" href=\"/favicon-32.png\"><link rel=\"apple-touch-icon\" href=\"/apple-touch-icon.png\"><link rel=\"mask-icon\" href=\"/favicon.svg\" color=\"#2e8b57\"><meta name=\"theme-color\" content=\"#2e8b57\">")
	w("<title>" + e(c.title) + "</title><style>")
	w("body{font:16px/1.6 -apple-system,Segoe UI,Roboto,sans-serif;color:#1a1a1a;background:#fff;max-width:44rem;margin:2rem auto;padding:0 1.25rem}")
	w("h1{font-size:1.7rem;margin:0 0 .25rem}h2{font-size:1.1rem;border-bottom:1px solid #ddd;padding-bottom:.3rem;margin-top:2rem}")
	w(".meta{color:#555;margin:0 0 1.25rem}.intro{background:#f5f7fa;border-radius:.6rem;padding:1rem 1.15rem;margin:1rem 0}")
	w(".safe{color:#555;font-size:.92rem}.entry{margin:1rem 0;padding-left:.25rem}.entry .name{font-weight:600}")
	w(".field{margin:.15rem 0}.field .k{color:#555}.doc{color:#333;font-size:.94rem;margin:.1rem 0}")
	w(".closing{background:#fbf8f2;border-radius:.6rem;padding:1rem 1.15rem;margin-top:1.5rem;white-space:pre-wrap}")
	w("@media print{body{margin:0}}</style></head><body>")

	w("<h1>" + e(c.title) + "</h1>")
	var meta []string
	if p.OwnerName != "" {
		meta = append(meta, e(c.preparedFor+p.OwnerName))
	}
	if !p.GeneratedAt.IsZero() {
		meta = append(meta, e(c.preparedOn+fmtDate(p.GeneratedAt, c)))
	}
	if len(meta) > 0 {
		w("<p class=\"meta\">" + strings.Join(meta, " · ") + "</p>")
	}
	w("<div class=\"intro\"><p>" + e(c.intro) + "</p><p>" + e(p.vaultParagraph(c)) + "</p></div>")
	w("<p class=\"safe\">" + e(c.safetyLine) + "</p>")

	renderHTMLAccounts(w, p.Accounts, c)
	renderHTMLInstitutions(w, p.Institutions, c)
	renderHTMLContacts(w, p.Contacts, c)

	if strings.TrimSpace(p.ClosingNote) != "" {
		w("<h2>" + e(c.noteFrom+orName(p.OwnerName, c)) + "</h2>")
		w("<div class=\"closing\">" + e(p.ClosingNote) + "</div>")
	}
	w("</body></html>")
	return b.String()
}

func htmlField(w func(string), k, v string) {
	if strings.TrimSpace(v) != "" {
		w("<div class=\"field\"><span class=\"k\">" + html.EscapeString(k) + ":</span> " + html.EscapeString(v) + "</div>")
	}
}

func renderHTMLAccounts(w func(string), accounts []AccountEntry, c packCopy) {
	e := html.EscapeString
	w("<h2>" + e(c.accountsTitle) + "</h2>")
	if len(accounts) == 0 {
		w("<p class=\"safe\">" + e(c.noAccountsHTML) + "</p>")
	}
	if namesDocuments(accounts) {
		w("<p class=\"safe\">" + e(c.docWhere) + "</p>")
	}
	for _, a := range accounts {
		w("<div class=\"entry\"><div class=\"name\">" + e(a.Name))
		if a.Institution != "" {
			w(" <span class=\"k\">— " + e(a.Institution) + "</span>")
		}
		w("</div>")
		htmlField(w, c.typeLabel, formatAccountType(a.Type, c))
		htmlField(w, c.balLabel, a.Balance)
		htmlField(w, c.beneficiaryLabel, a.BeneficiaryNote)
		htmlField(w, c.notesLabel, a.Notes)
		for _, d := range a.Documents {
			w("<div class=\"doc\">" + e(c.docOnFile+formatDocSummary(d, c)) + "</div>")
		}
		w("</div>")
	}
}

func renderHTMLInstitutions(w func(string), institutions []InstitutionEntry, c packCopy) {
	e := html.EscapeString
	w("<h2>" + e(c.instTitle) + "</h2>")
	if len(institutions) == 0 {
		w("<p class=\"safe\">" + e(c.noInstHTML) + "</p>")
	}
	for _, in := range institutions {
		w("<div class=\"entry\"><div class=\"name\">" + e(in.Name) + "</div>")
		htmlField(w, c.supportPhone, in.SupportPhone)
		htmlField(w, c.supportWeb, in.SupportURL)
		if len(in.Accounts) > 0 {
			htmlField(w, c.heldHere, strings.Join(in.Accounts, ", "))
		}
		htmlField(w, c.notesLabel, in.Note)
		w("</div>")
	}
}

func renderHTMLContacts(w func(string), contacts []Contact, c packCopy) {
	if len(contacts) == 0 {
		return
	}
	e := html.EscapeString
	w("<h2>" + e(c.contactsTitle) + "</h2>")
	for _, ct := range contacts {
		w("<div class=\"entry\"><div class=\"name\">" + e(ct.Name))
		if ct.Role != "" {
			w(" <span class=\"k\">— " + e(ct.Role) + "</span>")
		}
		w("</div>")
		htmlField(w, c.phoneLabel, ct.Phone)
		htmlField(w, c.emailLabel, ct.Email)
		htmlField(w, c.notesLabel, ct.Note)
		w("</div>")
	}
}

// SortAccountsForPack orders account entries by institution then name so the pack
// reads as an organized roll-up ("everything about Chase together").
func SortAccountsForPack(entries []AccountEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Institution != entries[j].Institution {
			return entries[i].Institution < entries[j].Institution
		}
		return entries[i].Name < entries[j].Name
	})
}

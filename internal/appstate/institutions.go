// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/acctproject"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencypack"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// --- AC10: institution directory ---

// Institutions returns every institution in the directory. The institution layer
// grounds the ★★ Multi-Institution Analytics feature with a real entity instead of
// matching on the free-text Account.Institution string.
func (a *App) Institutions() []domain.Institution {
	if a.ready() != nil {
		return nil
	}
	return a.reads.institutions.get(a.store.Rev(), func() []domain.Institution {
		v, err := a.store.ListInstitutions()
		a.logErr("institutions", err)
		return v
	})
}

// --- AC13: projected balance on the row ---

// ProjectAccount projects one account's balance over the next `horizonDays` days
// from today's exact ledger balance and its recurring cash flows. Recurring amounts are cash flows
// (negative leaves the account), so the projection runs in the stated convention: a liability's
// stored balance is normalised with its own liability sign first, and the result reads
// negative-means-owed. Storage, ledger, currency, and arithmetic errors are returned; an account that is
// verifiably absent remains a valid empty projection at zero.
func (a *App) ProjectAccount(accountID string, asOf time.Time, horizonDays int) (acctproject.Projection, error) {
	if err := a.ready(); err != nil {
		return acctproject.Projection{}, err
	}
	accounts, err := a.AccountsChecked()
	if err != nil {
		return acctproject.Projection{}, fmt.Errorf("appstate: project account %s: %w", accountID, err)
	}
	var acc domain.Account
	var found bool
	for _, x := range accounts {
		if x.ID == accountID {
			acc, found = x, true
			break
		}
	}
	if !found {
		return acctproject.Project(0, asOf, nil, horizonDays)
	}
	txns, err := a.TransactionsChecked()
	if err != nil {
		return acctproject.Projection{}, fmt.Errorf("appstate: project account %s: %w", accountID, err)
	}
	bal, err := ledger.Balance(acc, txns)
	if err != nil {
		return acctproject.Projection{}, fmt.Errorf("appstate: project account %s balance: %w", accountID, err)
	}
	recurring, err := a.store.ListRecurring()
	if err != nil {
		return acctproject.Projection{}, fmt.Errorf("appstate: project account %s recurring flows: %w", accountID, err)
	}
	return accountview.PrepareProjectionInputs(withoutServices(recurring)).ProjectFor(acc, bal, asOf, horizonDays)
}

// --- AC16: estate emergency pack ---

// institutionAccountsKey is the key the emergency pack groups an institution's accounts under: the
// cleaned name, so accounts that only carry the name as text land with the directory entry, or the
// entry's ID when the name is blank. The placeholder shown for a blank name is never a key.
func institutionAccountsKey(in domain.Institution) string {
	if name := in.CleanName(); name != "" {
		return name
	}
	return "id:" + in.ID
}

// formatEmergencyBalance formats a ledger balance in major currency units using the household's
// currency units (e.g. "$697.70", "¥1,500", "KWD 12.345", "-$50.25"), never raw minor units.
func formatEmergencyBalance(bal money.Money, units currency.Units) string {
	symbol := currency.Symbol(bal.Currency)
	if last, _ := utf8.DecodeLastRuneInString(symbol); unicode.IsLetter(last) {
		symbol += " "
	}
	text, err := money.FormatAccountingChecked(bal.Amount, units.Decimals(bal.Currency), symbol)
	if err != nil {
		return bal.String()
	}
	if inside, neg := strings.CutPrefix(text, "("); neg {
		return "-" + strings.TrimSuffix(inside, ")")
	}
	return text
}

// emergencyBalance returns what an account holds at the end of today, as its page shows it: without what is
// entered for a later day, and with a minus for money owed. It is empty when that is not known.
func (a *App) emergencyBalance(account domain.Account, transactions []domain.Transaction, units currency.Units, now time.Time) string {
	balance, err := ledger.BalanceThrough(account, transactions, dateutil.CalendarDayUTC(now))
	if err != nil {
		a.logErr("emergency pack balance", err)
		return ""
	}
	balance.Amount = reconcile.Stated(balance.Amount, reconcile.ConventionFor(account))
	return formatEmergencyBalance(balance, units)
}

// BuildEmergencyPack assembles the "in case of emergency" pack (AC16) from the
// local dataset: accounts (with balances, beneficiary/TOD notes and filed
// documents), institutions and their support contacts, and any people-to-contact.
// It NEVER reads or includes credentials — vaultHasEntries is a plain boolean the
// caller supplies so the pack can point the reader to the encrypted vault without
// exposing it. ownerName and closingNote are the user's own words; contacts are
// supplied by the caller (there is no contacts entity yet). The returned Pack is a
// pure value the emergencypack renderers turn into printable text or HTML — no data
// leaves the machine.
func (a *App) BuildEmergencyPack(ownerName, closingNote string, contacts []emergencypack.Contact, vaultHasEntries bool, now time.Time) emergencypack.Pack {
	if a.ready() != nil {
		return emergencypack.Pack{GeneratedAt: now, OwnerName: ownerName, VaultHasEntries: vaultHasEntries, Contacts: contacts, ClosingNote: closingNote}
	}
	units := a.Settings().TwoDecimals
	lang, _ := a.GetSettingKV("cashflux:active-lang")
	instByID := domain.InstitutionByID(a.Institutions())
	txns := a.Transactions()
	artByID := map[string]domain.Artifact{}
	for _, art := range a.Artifacts() {
		artByID[art.ID] = art
	}

	instAccounts := map[string][]string{}
	var accEntries []emergencypack.AccountEntry
	for _, acc := range a.Accounts() {
		if acc.Archived {
			continue
		}
		instName, instKey := acc.Institution, acc.Institution
		if in, ok := instByID[acc.InstitutionID]; ok {
			instName, instKey = in.TrimmedName(), institutionAccountsKey(in)
		}
		if instKey != "" {
			instAccounts[instKey] = append(instAccounts[instKey], acc.Name)
		}
		var docs []emergencypack.DocEntry
		for _, d := range domain.SortDocRefsByDate(acc.DocRefs) {
			docs = append(docs, emergencypack.DocEntry{
				Label:      d.DisplayLabel(artByID[d.ArtifactID].Name),
				AttachedOn: d.AttachedAt,
				ExpiresOn:  d.ExpiresAt,
			})
		}
		accEntries = append(accEntries, emergencypack.AccountEntry{
			Name:            acc.Name,
			Institution:     instName,
			Type:            acc.Type.String(),
			Balance:         a.emergencyBalance(acc, txns, units, now),
			BeneficiaryNote: acc.BeneficiaryNote,
			Notes:           acc.Notes,
			Documents:       docs,
		})
	}
	emergencypack.SortAccountsForPack(accEntries)

	var instEntries []emergencypack.InstitutionEntry
	for _, in := range a.Institutions() {
		instEntries = append(instEntries, emergencypack.InstitutionEntry{
			Name:         in.TrimmedName(),
			SupportPhone: in.SupportPhone,
			SupportURL:   in.SupportURL,
			Note:         in.Note,
			Accounts:     instAccounts[institutionAccountsKey(in)],
		})
	}

	return emergencypack.Pack{
		GeneratedAt:     now,
		OwnerName:       ownerName,
		Language:        lang,
		VaultHasEntries: vaultHasEntries,
		Accounts:        accEntries,
		Institutions:    instEntries,
		Contacts:        contacts,
		ClosingNote:     closingNote,
	}
}

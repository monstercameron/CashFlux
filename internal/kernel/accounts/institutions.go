// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func (s service) Institutions(ctx context.Context) (Institutions, error) {
	directory, err := kernel.Query(ctx, s.k, buildInstitutions)
	directory.CanEdit = s.k.Allows(kernel.EditRecords)
	return directory, err
}

func buildInstitutions(r kernel.Reader) (Institutions, error) {
	entries, err := kernel.List(r, kernel.Institutions)
	if err != nil {
		return Institutions{}, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return Institutions{}, err
	}
	type bankSlot struct {
		stored bool
		key    string
	}
	slotOf := func(bank domain.Institution) bankSlot { return bankSlot{stored: bank.ID != "", key: bankKey(bank)} }
	usedKeys := make(map[string]bool, len(entries))
	for _, entry := range entries {
		usedKeys[bankKey(entry)] = true
	}
	banks := kernelread.NewBankBook(entries)
	held, archived := map[bankSlot]int{}, map[bankSlot]int{}
	for _, account := range accounts {
		bank := banks.Of(account)
		slot := slotOf(bank)
		if !slot.stored && bank.Name != "" && held[slot] == 0 {
			entries = append(entries, bank)
		}
		held[slot]++
		if account.Archived {
			archived[slot]++
		}
	}
	institution.SortByName(entries)
	var directory Institutions
	for _, entry := range entries {
		slot := slotOf(entry)
		key := slot.key
		if !slot.stored {
			for usedKeys[key] {
				key = "name:" + key
			}
			usedKeys[key] = true
		}
		row := InstitutionRow{Key: key, Accounts: held[slot], Archived: archived[slot]}
		row.InstitutionDraft = draftOf(entry)
		if entry.ID == "" {
			row.Known = row.Name
		} else if row.Stamp, err = kernel.StampOf(r, kernel.Institutions, entry.ID); err != nil {
			return Institutions{}, err
		}
		directory.Rows = append(directory.Rows, row)
	}
	return directory, nil
}

// bankKey tells the banks apart: by their id, or by the name of one that is only a name.
func bankKey(bank domain.Institution) string {
	if bank.ID != "" {
		return bank.ID
	}
	return bankGroupID(bank.Name)
}

// draftOf is an institution as its form shows it.
func draftOf(entry domain.Institution) InstitutionDraft {
	return InstitutionDraft{
		ID: entry.ID, Name: entry.CleanName(), Color: entry.Color,
		SupportPhone: strings.TrimSpace(entry.SupportPhone), SupportURL: entry.SupportURL, Note: entry.Note,
	}
}

func (s service) AddInstitution(ctx context.Context, draft InstitutionDraft) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.add-institution", func(tx *kernel.Tx) error {
		entry := domain.Institution{ID: draft.ID}
		if err := draft.fill(&entry); err != nil {
			return err
		}
		if err := kernel.Create(tx, kernel.Institutions, entry); err != nil {
			return err
		}
		return joinBank(tx, entry.ID, entry.Name, draft.Known)
	})
}

func (s service) EditInstitution(ctx context.Context, edit InstitutionEdit) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.edit-institution", func(tx *kernel.Tx) error {
		entry, err := kernel.RequireStamp(tx, kernel.Institutions, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		before := entry.Name
		if err := edit.fill(&entry); err != nil {
			return err
		}
		if err := joinBank(tx, entry.ID, entry.Name, before); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Institutions, entry)
	})
}

func (s service) RemoveInstitution(ctx context.Context, institutionID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.remove-institution", func(tx *kernel.Tx) error {
		entry, err := kernel.Require(tx, kernel.Institutions, institutionID)
		if err != nil {
			return err
		}
		if err := ForgetInstitution(tx, institutionID, entry.CleanName()); err != nil {
			return err
		}
		_, err = kernel.Delete(tx, kernel.Institutions, institutionID)
		return err
	})
}

// ForgetInstitution leaves accounts of an institution that is gone with its name alone.
func ForgetInstitution(tx *kernel.Tx, institutionID, name string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if account.InstitutionID != institutionID {
			continue
		}
		account.InstitutionID, account.Institution = "", name
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
	}
	return nil
}

// fill checks a draft and writes it onto an institution.
func (d InstitutionDraft) fill(entry *domain.Institution) error {
	var problems kernel.Problems
	entry.Name = strings.TrimSpace(d.Name)
	if entry.Name == "" {
		problems.Add("name", ProblemInstitutionName)
	}
	color, err := institution.NormalizeColor(d.Color)
	if err != nil {
		problems.Add("color", ProblemInstitutionColor)
	}
	entry.Color = color
	entry.SupportPhone = strings.TrimSpace(d.SupportPhone)
	site, err := institution.NormalizeURL(d.SupportURL)
	if err != nil {
		problems.Add("support-url", ProblemInstitutionSite)
	}
	entry.SupportURL = site
	entry.Note = strings.TrimSpace(d.Note)
	return problems.Err()
}

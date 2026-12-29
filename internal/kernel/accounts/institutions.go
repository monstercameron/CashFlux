// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
	held, archived := map[string]int{}, map[string]int{}
	for _, account := range accounts {
		held[account.InstitutionID]++
		if account.Archived {
			archived[account.InstitutionID]++
		}
	}
	institution.SortByName(entries)
	var directory Institutions
	for _, entry := range entries {
		stamp, err := kernel.StampOf(r, kernel.Institutions, entry.ID)
		if err != nil {
			return Institutions{}, err
		}
		directory.Rows = append(directory.Rows, InstitutionRow{
			InstitutionEdit: InstitutionEdit{InstitutionDraft: draftOf(entry), Stamp: stamp},
			Swatch:          institution.SwatchColor(entry),
			Accounts:        held[entry.ID],
			Archived:        archived[entry.ID],
		})
	}
	return directory, nil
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
		return kernel.Create(tx, kernel.Institutions, entry)
	})
}

func (s service) EditInstitution(ctx context.Context, edit InstitutionEdit) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.edit-institution", func(tx *kernel.Tx) error {
		entry, err := kernel.RequireStamp(tx, kernel.Institutions, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		if err := edit.fill(&entry); err != nil {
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

func (s service) SetInstitution(ctx context.Context, accountID, name string) (InstitutionChoice, error) {
	var shown string
	receipt, err := s.do(ctx, "accounts.set-institution", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		entries, err := kernel.List(tx, kernel.Institutions)
		if err != nil {
			return err
		}
		account.InstitutionID, account.Institution = "", domain.NormalizeInstitution(name)
		shown = account.Institution
		if shown != "" && !kernel.Seen(shown) {
			return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "institution", Code: kernel.ProblemUnseen}}}
		}
		// Entries come in the order of their ids, so the same one is linked every time.
		for _, entry := range entries {
			if shown != "" && strings.EqualFold(entry.CleanName(), strings.TrimSpace(name)) {
				account.InstitutionID, account.Institution, shown = entry.ID, "", entry.CleanName()
				break
			}
		}
		return kernel.Put(tx, kernel.Accounts, account)
	})
	if err != nil {
		return InstitutionChoice{}, err
	}
	return InstitutionChoice{Receipt: receipt, Name: shown}, nil
}

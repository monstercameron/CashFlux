// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// MaxDocumentBytes is the size of the largest file that can be kept with an account.
const MaxDocumentBytes = docfile.MaxBytes

// Documents are the files kept with an account.
type Documents struct {
	// Rows start with the one filed last.
	Rows    []DocumentRow
	CanEdit bool
}

// DocumentRow is one file.
type DocumentRow struct {
	FileID string
	// Name is what the person called it, or else the name of the file. It is empty when the file is
	// gone and was never given a name.
	Name    string
	FiledOn time.Time
	// Renews is the day it runs out, or zero.
	Renews time.Time
	// CanOpen says whether there is a file to show.
	CanOpen bool
}

// DocumentDraft is a file to keep with an account.
type DocumentDraft struct {
	AccountID string
	// FileID comes from kernel.NewID when the person picks the file.
	FileID string
	// Name and MIME are what the browser says about the file.
	Name string
	MIME string
	Data []byte
	// Kept says that the caller has put the contents into the file store of this device under
	// FileID, so the record does not have to hold them.
	Kept  bool
	Label string
	// Renews is the day it runs out, or zero.
	Renews time.Time
}

// RenewalTask is the wording of the task that reminds of a document that runs out.
type RenewalTask struct {
	Title func(document string) string
	Notes string
}

// RemovedDocument is the outcome of taking a document off an account.
type RemovedDocument struct {
	kernel.Receipt
	// FileUnused says that nothing else uses the file, so its contents can go from the file store.
	FileUnused bool
}

func (s service) Documents(ctx context.Context, accountID string) (Documents, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Documents, error) {
		account, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return Documents{}, err
		}
		rows, err := documentRows(r, account)
		return Documents{Rows: rows, CanEdit: s.k.Allows(kernel.EditRecords)}, err
	})
}

// documentRows describes the files of an account, the one filed last first.
func documentRows(r kernel.Reader, account domain.Account) ([]DocumentRow, error) {
	var rows []DocumentRow
	for _, ref := range domain.SortDocRefsByDate(account.DocRefs) {
		file, _, err := kernel.Get(r, kernel.Artifacts, ref.ArtifactID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, DocumentRow{
			FileID: ref.ArtifactID, Name: documentName(ref, file), FiledOn: ref.AttachedAt, Renews: ref.ExpiresAt,
			CanOpen: len(file.Bytes) > 0 || file.Size > 0 || file.BlobRef != nil,
		})
	}
	return rows, nil
}

func documentName(ref domain.AccountDocRef, file domain.Artifact) string {
	if label := strings.TrimSpace(ref.Label); label != "" {
		return label
	}
	return strings.TrimSpace(file.Name)
}

func (s service) AttachDocument(ctx context.Context, draft DocumentDraft, reminder RenewalTask) (kernel.Receipt, error) {
	cmd := kernel.Command{Name: "accounts.attach-document", Needs: kernel.EditRecords}
	if !s.k.Allows(cmd.Needs) {
		return kernel.Receipt{}, fmt.Errorf("%w (%s)", kernel.ErrForbidden, cmd.Name)
	}
	checked, err := docfile.Check(draft.Name, draft.MIME, draft.Data)
	if err != nil {
		return kernel.Receipt{}, refusedFile(err)
	}
	name, sum := strings.TrimSpace(draft.Name), sha256.Sum256(draft.Data)
	file := domain.Artifact{
		ID: draft.FileID, Name: name, File: name, Kind: checked.Kind, MIME: checked.MIME, Size: len(draft.Data), Digest: hex.EncodeToString(sum[:]),
	}
	cmd.Plan = func(tx *kernel.Tx) error { return attach(tx, draft, file, reminder) }
	switch {
	case draft.Kept:
		return s.k.Do(ctx, cmd)
	case s.k.Files() == nil:
		file.Bytes = draft.Data
		return s.k.Do(ctx, cmd)
	}
	// Before the contents are kept, or they would lie there for an account that is gone.
	if _, err := s.Documents(ctx, draft.AccountID); err != nil {
		return kernel.Receipt{}, err
	}
	receipt, err := s.k.DoWithFiles(ctx, []kernel.FileContents{{ID: file.ID, MIME: file.MIME, Data: draft.Data}}, cmd)
	if errors.Is(err, kernel.ErrNoRoom) {
		return receipt, refusedFile(err)
	}
	return receipt, err
}

// attach files a document with its account, once.
func attach(tx *kernel.Tx, draft DocumentDraft, file domain.Artifact, reminder RenewalTask) error {
	account, err := kernel.Require(tx, kernel.Accounts, draft.AccountID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(account.DocRefs, func(ref domain.AccountDocRef) bool { return ref.ArtifactID == file.ID }) {
		return nil // sent twice
	}
	file.CreatedAt = tx.Now()
	if err := kernel.Create(tx, kernel.Artifacts, file); err != nil {
		return err
	}
	ref := domain.AccountDocRef{ArtifactID: file.ID, Label: strings.TrimSpace(draft.Label), AttachedAt: tx.Now()}
	if !draft.Renews.IsZero() {
		ref.ExpiresAt = dateutil.DayStart(draft.Renews)
	}
	account.DocRefs = append(slices.Clone(account.DocRefs), ref)
	if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
		return err
	}
	return remindOfRenewals(tx, reminder, file.ID)
}

// refusedFile says why a file cannot be attached.
func refusedFile(err error) error {
	var problems kernel.Problems
	switch {
	case errors.Is(err, docfile.ErrEmpty):
		problems.Add("file", ProblemFileEmpty)
	case errors.Is(err, docfile.ErrTooLarge):
		problems.Add("file", ProblemFileTooLarge, docfile.MaxBytes/docfile.MB)
	case errors.Is(err, docfile.ErrUnnamed):
		problems.Add("file", ProblemFileUnnamed)
	case errors.Is(err, kernel.ErrNoRoom):
		problems.Add("file", ProblemFileNoRoom)
	default:
		problems.Add("file", ProblemFileType)
	}
	return problems.Err()
}

func (s service) RemoveDocument(ctx context.Context, accountID, fileID string, reminder RenewalTask) (RemovedDocument, error) {
	unused := false
	receipt, err := s.do(ctx, "accounts.remove-document", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		removed := func(ref domain.AccountDocRef) bool { return ref.ArtifactID == fileID }
		i := slices.IndexFunc(account.DocRefs, removed)
		if i < 0 {
			return fmt.Errorf("%w: document on account %q", kernel.ErrNotFound, accountID)
		}
		ref := account.DocRefs[i]
		account.DocRefs = slices.DeleteFunc(slices.Clone(account.DocRefs), removed)
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
		if err := removeFiles(tx, []domain.AccountDocRef{ref}); err != nil {
			return err
		}
		_, kept, err := kernel.Get(tx, kernel.Artifacts, fileID)
		if err != nil {
			return err
		}
		unused = !kept
		return remindOfRenewals(tx, reminder, "")
	})
	if err != nil {
		return RemovedDocument{}, err
	}
	return RemovedDocument{Receipt: receipt, FileUnused: unused}, nil
}

func (s service) RemindOfRenewals(ctx context.Context, reminder RenewalTask) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "accounts.remind-of-renewals", Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) error {
		return remindOfRenewals(tx, reminder, "")
	}})
}

// remindOfRenewals adds a task for each document that runs out soon and completes the ones whose
// document was renewed or removed. A task that somebody undid or deleted does not come back, except for the
// document that is attached now.
func remindOfRenewals(tx *kernel.Tx, reminder RenewalTask, attached string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	missing, over := docexpiry.Plan(docexpiry.DueReminders(accounts, docexpiry.DefaultLeadDays, tx.Today()), tasks)
	for _, task := range over {
		task.Status = domain.StatusDone
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	keys := make([]string, len(missing))
	for i, r := range missing {
		keys[i] = r.Key // which is the id of its task
	}
	before, err := kernelread.WasAdded(tx, kernel.Tasks.Table(), keys...)
	if err != nil {
		return err
	}
	for _, r := range missing {
		if before[r.Key] && r.ArtifactID != attached {
			continue
		}
		file, _, err := kernel.Get(tx, kernel.Artifacts, r.ArtifactID)
		if err != nil {
			return err
		}
		name := documentName(domain.AccountDocRef{Label: r.Label}, file)
		if err := kernel.Create(tx, kernel.Tasks, domain.Task{
			// The key is the same on every device, so two of them do not add the task twice.
			ID: r.Key, Title: reminder.Title(name), Notes: reminder.Notes, Due: r.ExpiresAt,
			Status: domain.StatusOpen, Priority: domain.PriorityMedium, Source: domain.SourceNudge,
			RelatedType: domain.RelatedAccount, RelatedID: r.AccountID,
			Custom: map[string]any{docexpiry.TaskField: r.Key},
		}); err != nil {
			return err
		}
	}
	return nil
}

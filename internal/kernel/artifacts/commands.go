// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

func (s *service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	file, err := judged(draft.Upload)
	if err != nil {
		return kernel.Receipt{}, err
	}
	file.ID = draft.FileID
	// same reports whether the file is there already. With other contents its id is taken.
	same := func(r kernel.Reader) (bool, error) {
		there, ok, err := kernel.Get(r, kernel.Artifacts, file.ID)
		if err == nil && ok && there.Digest != file.Digest {
			err = fmt.Errorf("%w (file %q)", kernel.ErrExists, file.ID)
		}
		return ok, err
	}
	if _, err := kernel.Query(ctx, s.k, same); err != nil { // before the contents are kept under that id
		return kernel.Receipt{}, err
	}
	receipt, err := s.k.DoWithFiles(ctx, []kernel.FileContents{{ID: file.ID, MIME: file.MIME, Data: draft.Data}},
		kernel.Command{Name: "artifacts.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if there, err := same(tx); there || err != nil {
				return err
			}
			file.CreatedAt = tx.Now()
			return kernel.Create(tx, kernel.Artifacts, file)
		}})
	return receipt, notKept(err)
}

func (s *service) Restore(ctx context.Context, fileID string, upload Upload) (kernel.Receipt, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return kernel.Receipt{}, fmt.Errorf("%w (artifacts.restore)", kernel.ErrForbidden)
	}
	_, before, err := s.one(ctx, fileID)
	if err != nil {
		return kernel.Receipt{}, err
	}
	on, err := s.shelf(ctx)
	if err != nil {
		return kernel.Receipt{}, err
	}
	var problem *kernel.InvalidError // missing or damaged
	if _, err := s.contents(ctx, on, before.Artifact); err == nil {
		return kernel.Receipt{}, refuse("file", ProblemNotBroken)
	} else if !errors.As(err, &problem) {
		return kernel.Receipt{}, err
	}
	now, err := judged(upload)
	if err != nil {
		return kernel.Receipt{}, err
	}
	receipt, err := s.k.DoWithFiles(ctx, []kernel.FileContents{{ID: fileID, MIME: now.MIME, Data: upload.Data}},
		kernel.Command{Name: "artifacts.restore", Needs: kernel.EditRecords, Final: FinalRestore, Plan: func(tx *kernel.Tx) error {
			file, err := kernel.Require(tx, kernel.Artifacts, fileID)
			if err != nil {
				return err
			}
			if differs(file, now) {
				tx.Notify(NoticeDiffers)
			}
			if file.File == "" || kindOf(file) != kindOf(now) {
				file.File = now.File
			}
			file.Kind, file.MIME, file.Size, file.Digest = now.Kind, now.MIME, now.Size, now.Digest
			file.Columns, file.Rows = now.Columns, now.Rows
			return kernel.Put(tx, kernel.Artifacts, file)
		}})
	return receipt, notKept(err)
}

// differs reports whether contents are others than those a file had. Of older files only the kind and the
// size are known, and of tables among them only the kind.
func differs(before, now domain.Artifact) bool {
	if before.Digest != "" {
		return before.Digest != now.Digest
	}
	return kindOf(before) != kindOf(now) || kindOf(before) != Sheet && before.Size > 0 && before.Size != now.Size
}

func (s *service) Rename(ctx context.Context, fileID, name string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.change(ctx, "rename", fileID, func(tx *kernel.Tx, _ *book, file domain.Artifact) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return refuse("name", ProblemName)
		}
		if _, err := kernel.RequireStamp(tx, kernel.Artifacts, fileID, stamp); err != nil {
			return err
		}
		if file.File == "" {
			file.File = fileName(file) // the name for downloading stays
		}
		file.Name = name
		return kernel.Put(tx, kernel.Artifacts, file)
	})
}

func (s *service) Attach(ctx context.Context, fileID string, to Target) (kernel.Receipt, error) {
	return s.change(ctx, "attach", fileID, func(tx *kernel.Tx, b *book, file domain.Artifact) error {
		return b.onTarget(tx, to, func(t *domain.Transaction) {
			if !slices.ContainsFunc(t.Attachments, func(a domain.AttachmentRef) bool { return a.ArtifactID == fileID }) {
				t.Attachments = append(slices.Clone(t.Attachments), domain.AttachmentRef{ArtifactID: fileID, Name: file.Name, Kind: file.Kind, MIME: file.MIME})
			}
		}, func(a *domain.Account) {
			if !slices.ContainsFunc(a.DocRefs, func(ref domain.AccountDocRef) bool { return ref.ArtifactID == fileID }) {
				a.DocRefs = append(slices.Clone(a.DocRefs), domain.AccountDocRef{ArtifactID: fileID, AttachedAt: tx.Now()})
			}
		})
	})
}

func (s *service) Detach(ctx context.Context, fileID string, from Target) (kernel.Receipt, error) {
	return s.change(ctx, "detach", fileID, func(tx *kernel.Tx, b *book, _ domain.Artifact) error {
		return b.onTarget(tx, from, func(t *domain.Transaction) {
			t.Attachments = without(t.Attachments, func(a domain.AttachmentRef) bool { return a.ArtifactID == fileID })
		}, func(a *domain.Account) {
			a.DocRefs = without(a.DocRefs, func(ref domain.AccountDocRef) bool { return ref.ArtifactID == fileID })
		})
	})
}

func without[T any](list []T, gone func(T) bool) []T {
	if left := slices.DeleteFunc(slices.Clone(list), gone); len(left) > 0 {
		return left
	}
	return nil
}

// onTarget changes the transaction or the account that a file is attached to.
func (b *book) onTarget(tx *kernel.Tx, target Target, transaction func(*domain.Transaction), account func(*domain.Account)) error {
	hidden := fmt.Errorf("%w: %s %q", kernel.ErrNotFound, target.Kind, target.RecordID)
	switch target.Kind {
	case ForTransaction:
		t, err := kernel.Require(tx, kernel.Transactions, target.RecordID)
		if err != nil {
			return err
		}
		of, _, err := kernel.Get(tx, kernel.Accounts, t.AccountID)
		if err != nil {
			return err
		}
		if !fileuse.Shown(of.OwnerID, b.memberID) {
			return hidden
		}
		transaction(&t)
		return kernel.Put(tx, kernel.Transactions, t)
	case ForAccount:
		a, err := kernel.Require(tx, kernel.Accounts, target.RecordID)
		if err != nil {
			return err
		}
		if !fileuse.Shown(a.OwnerID, b.memberID) {
			return hidden
		}
		account(&a)
		return kernel.Put(tx, kernel.Accounts, a)
	}
	return refuse("target", ProblemTarget)
}

func (s *service) Remove(ctx context.Context, fileIDs []string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "artifacts.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := s.book(tx)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, id := range fileIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			file, err := b.require(tx, id)
			if err != nil {
				return err
			}
			if err := b.unused(file); err != nil {
				return err
			}
			if _, err := kernel.Delete(tx, kernel.Artifacts, id); err != nil {
				return err
			}
		}
		return nil
	}})
}

// unused refuses a file that something uses, and names the first use.
func (b *book) unused(file domain.Artifact) error {
	shown, hidden := b.seen(file.ID)
	name := file.Name
	if strings.TrimSpace(name) == "" {
		name = fileName(file)
	}
	switch {
	case len(shown) > 0 && strings.TrimSpace(shown[0].Name) == "": // an import has no name
		return refuse("", ProblemInUseUnnamed, name)
	case len(shown) > 0:
		return refuse("", ProblemInUse, name, shown[0].Name)
	case hidden > 0:
		return refuse("", ProblemInUseHidden, name)
	}
	return nil
}

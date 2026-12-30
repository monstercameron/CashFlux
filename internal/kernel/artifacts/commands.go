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
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
)

func (s *service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	file, err := judged(draft.Upload, false)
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
			there, err := same(tx)
			if err != nil {
				return err
			}
			if !there {
				file.CreatedAt = tx.Now()
				if err := kernel.Create(tx, kernel.Artifacts, file); err != nil {
					return err
				}
			}
			if draft.For == (Target{}) {
				return nil
			}
			b, err := s.book(tx)
			if err != nil {
				return err
			}
			if file, err = b.require(tx, file.ID); err != nil {
				return err
			}
			return b.attach(tx, []domain.Artifact{file}, draft.For)
		}})
	return receipt, notKept(err)
}

func (s *service) Restore(ctx context.Context, fileID string, upload Upload) (kernel.Receipt, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return kernel.Receipt{}, fmt.Errorf("%w (artifacts.restore)", s.k.Actor().Refusal())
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
	now, err := judged(upload, true)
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
	return s.AttachAll(ctx, []string{fileID}, to)
}

func (s *service) AttachAll(ctx context.Context, fileIDs []string, to Target) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "artifacts.attach", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := s.book(tx)
		if err != nil {
			return err
		}
		files := make([]domain.Artifact, len(fileIDs))
		for i, id := range fileIDs {
			if files[i], err = b.require(tx, id); err != nil {
				return err
			}
		}
		return b.attach(tx, files, to)
	}})
}

// attach says that files belong to a transaction or an account. Those that do already stay as they are.
func (b *book) attach(tx *kernel.Tx, files []domain.Artifact, to Target) error {
	return b.onTarget(tx, to, func(t *domain.Transaction) {
		t.Attachments = slices.Clone(t.Attachments)
		for _, file := range files {
			if !slices.ContainsFunc(t.Attachments, func(a domain.AttachmentRef) bool { return a.ArtifactID == file.ID }) {
				t.Attachments = append(t.Attachments, domain.AttachmentRef{ArtifactID: file.ID, Name: file.Name, Kind: file.Kind, MIME: file.MIME})
			}
		}
	}, func(a *domain.Account) {
		a.DocRefs = slices.Clone(a.DocRefs)
		for _, file := range files {
			if !slices.ContainsFunc(a.DocRefs, func(ref domain.AccountDocRef) bool { return ref.ArtifactID == file.ID }) {
				a.DocRefs = append(a.DocRefs, domain.AccountDocRef{ArtifactID: file.ID, AttachedAt: tx.Now()})
			}
		}
	})
}

func (s *service) Detach(ctx context.Context, fileID string, from Target) (kernel.Receipt, error) {
	return s.change(ctx, "detach", fileID, func(tx *kernel.Tx, b *book, _ domain.Artifact) error {
		return b.takeOff(tx, fileID, from)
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
		of, ok, err := kernel.Get(tx, kernel.Accounts, t.AccountID)
		if err != nil {
			return err
		}
		if ok && !of.InViewOf(b.memberID) {
			return hidden
		}
		transaction(&t)
		return kernel.Put(tx, kernel.Transactions, t)
	case ForAccount:
		a, err := kernel.Require(tx, kernel.Accounts, target.RecordID)
		if err != nil {
			return err
		}
		if !a.InViewOf(b.memberID) {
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
			if shown, hidden := b.seen(id); len(shown)+hidden > 0 {
				return inUse(file, shown)
			}
			if _, err := kernel.Delete(tx, kernel.Artifacts, id); err != nil {
				return err
			}
		}
		return nil
	}})
}

func (s *service) RemoveUsed(ctx context.Context, fileID string, known []Target) (kernel.Receipt, error) {
	return s.change(ctx, "removeUsed", fileID, func(tx *kernel.Tx, b *book, file domain.Artifact) error {
		shown, hidden := b.seen(fileID)
		if at := slices.IndexFunc(shown, holds); at >= 0 {
			return inUse(file, shown[at:])
		}
		if hidden > 0 {
			return inUse(file, nil)
		}
		for _, use := range shown {
			target := b.use(use).Target
			if !slices.Contains(known, target) {
				return fmt.Errorf("%w: file %q is used by %s %q as well", kernel.ErrConflict, fileID, target.Kind, target.RecordID)
			}
			var err error
			if target.Kind == ForGoal {
				err = removePhoto(tx, target.RecordID)
			} else {
				err = b.takeOff(tx, fileID, target)
			}
			if err != nil {
				return err
			}
		}
		_, err := kernel.Delete(tx, kernel.Artifacts, fileID)
		return err
	})
}

// holds reports whether a use keeps its file from being deleted. A page or a tile would show a hole, and
// an import could no longer say what it was read from.
func holds(use fileuse.Use) bool {
	return use.Kind != fileuse.Transaction && use.Kind != fileuse.Account && use.Kind != fileuse.Goal
}

func removePhoto(tx *kernel.Tx, goalID string) error {
	goal, err := goalbook.Require(tx, goalID, tx.Today())
	if err != nil {
		return err
	}
	goal.GoalImageArtifactID = ""
	goal.GoalImageText = ""
	return goalbook.Put(tx, goal)
}

// takeOff takes a file off a transaction or an account.
func (b *book) takeOff(tx *kernel.Tx, fileID string, from Target) error {
	return b.onTarget(tx, from, func(t *domain.Transaction) {
		t.Attachments = without(t.Attachments, func(a domain.AttachmentRef) bool { return a.ArtifactID == fileID })
	}, func(a *domain.Account) {
		a.DocRefs = without(a.DocRefs, func(ref domain.AccountDocRef) bool { return ref.ArtifactID == fileID })
	})
}

// inUse is the refusal of a file that something uses. It names the first use that the member may see.
func inUse(file domain.Artifact, shown []fileuse.Use) error {
	name := file.Name
	if strings.TrimSpace(name) == "" {
		name = fileName(file)
	}
	switch {
	case len(shown) == 0:
		return refuse("", ProblemInUseHidden, name)
	case strings.TrimSpace(shown[0].Name) == "": // an import has no name
		return refuse("", ProblemInUseUnnamed, name)
	}
	return refuse("", ProblemInUse, name, shown[0].Name)
}

// Forget takes a file that is gone off the transactions, accounts and goals that have it. Sync uses it when
// the other device put a file somewhere that this one deleted. A tile, a page or an import that names the
// file stays as it is: without the file there is nothing left of it that could be put in order.
func Forget(tx *kernel.Tx, fileID string) error {
	uses, err := fileuse.Of(tx, tx.Now())
	if err != nil {
		return err
	}
	b := &book{}
	for _, use := range uses[fileID] {
		switch use.Kind {
		case fileuse.Transaction:
			err = b.takeOff(tx, fileID, Target{Kind: ForTransaction, RecordID: use.RecordID})
		case fileuse.Account:
			err = b.takeOff(tx, fileID, Target{Kind: ForAccount, RecordID: use.RecordID})
		case fileuse.Goal:
			err = removePhoto(tx, use.RecordID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

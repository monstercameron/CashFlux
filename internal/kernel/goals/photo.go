// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
)

// MaxPhotoBytes is the size of the largest photo of a goal. It is drawn small, often, and on phones.
const MaxPhotoBytes = 5 * docfile.MB

// Photo is a picture for a goal.
type Photo struct {
	// FileID comes from kernel.NewID when the picture is chosen.
	FileID string
	// Name is that of the file. MIME is what the browser says; what counts is what the contents are.
	Name, MIME string
	Data       []byte
	// Text says what is in the picture, for somebody who cannot see it. It may be empty.
	Text string
}

func (s service) AddPhoto(ctx context.Context, goalID string, photo Photo) (kernel.Receipt, error) {
	file, err := pictureOf(photo)
	if err != nil {
		return kernel.Receipt{}, err
	}
	// same reports whether the file is there already. With other contents its id is taken.
	same := func(r kernel.Reader) (bool, error) {
		there, ok, err := kernel.Get(r, kernel.Artifacts, file.ID)
		if err == nil && ok && there.Digest != file.Digest {
			err = fmt.Errorf("%w (file %q)", kernel.ErrExists, file.ID)
		}
		return ok, err
	}
	// Both are looked at before the contents are kept under that id.
	if _, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (bool, error) {
		if _, err := goalbook.Require(r, goalID, s.k.Today()); err != nil {
			return false, err
		}
		return same(r)
	}); err != nil {
		return kernel.Receipt{}, err
	}
	receipt, err := s.k.DoWithFiles(ctx, []kernel.FileContents{{ID: file.ID, MIME: file.MIME, Data: photo.Data}},
		kernel.Command{Name: "goals.add-photo", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			goal, err := goalbook.Require(tx, goalID, tx.Today())
			if err != nil {
				return err
			}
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
			goal.GoalImageArtifactID, goal.GoalImageText = file.ID, strings.TrimSpace(photo.Text)
			return goalbook.Put(tx, goal)
		}})
	if errors.Is(err, kernel.ErrNoRoom) {
		err = problem("photo", ProblemPhotoNoRoom)
	}
	return receipt, err
}

// pictureOf is the record of a photo that may be kept. Its type is what the contents say, whatever the
// browser or the name of the file claims.
func pictureOf(photo Photo) (domain.Artifact, error) {
	if len(photo.Data) > MaxPhotoBytes {
		return domain.Artifact{}, problem("photo", ProblemPhotoLarge, MaxPhotoBytes/docfile.MB)
	}
	kind := docfile.Picture(photo.Data)
	if kind == "" {
		return domain.Artifact{}, problem("photo", ProblemPhoto)
	}
	file, err := docfile.Record(cmp.Or(strings.TrimSpace(photo.Name), "photo"), kind, photo.Data)
	if err != nil {
		return file, problem("photo", ProblemPhoto)
	}
	file.ID = photo.FileID
	return file, nil
}

func (s service) SetPhoto(ctx context.Context, goalID, fileID string) (kernel.Receipt, error) {
	return s.change(ctx, "goals.set-photo", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if goal.GoalImageArtifactID == fileID {
			return goal, nil
		}
		if fileID != "" {
			file, err := kernel.Require(tx, kernel.Artifacts, fileID)
			switch {
			case err != nil:
				return goal, err
			case !slices.Contains(docfile.PictureTypes, strings.Replace(strings.ToLower(file.MIME), "image/jpg", "image/jpeg", 1)):
				return goal, problem("photo", ProblemPhoto)
			case file.Size > MaxPhotoBytes:
				return goal, problem("photo", ProblemPhotoLarge, MaxPhotoBytes/docfile.MB)
			}
		}
		// What the words say is in the picture they were written for.
		goal.GoalImageArtifactID, goal.GoalImageText = fileID, ""
		return goal, nil
	})
}

func (s service) SetPhotoText(ctx context.Context, goalID, text string) (kernel.Receipt, error) {
	return s.change(ctx, "goals.set-photo-text", goalID, func(_ *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if goal.GoalImageArtifactID == "" {
			return goal, fmt.Errorf("%w (a photo of goal %q)", kernel.ErrNotFound, goalID)
		}
		goal.GoalImageText = strings.TrimSpace(text)
		return goal, nil
	})
}

// photoText says what is in the photo. Words of a photo that is gone say nothing.
func photoText(goal domain.Goal) string {
	if goal.GoalImageArtifactID == "" {
		return ""
	}
	return goal.GoalImageText
}

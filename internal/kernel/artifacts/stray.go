// SPDX-License-Identifier: MIT

package artifacts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

// named returns every file that a record of the household uses, also one whose own record is gone.
func (s *service) named(r kernel.Reader) (map[string]bool, error) {
	uses, err := fileuse.Of(r, s.k.Now())
	out := make(map[string]bool, len(uses))
	for id := range uses {
		out[id] = true
	}
	return out, err
}

// unsure turns what went wrong into what a person can use. The kernel has logged the rest.
func unsure(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return cmp.Or(ctx.Err(), err)
	}
	for _, known := range []error{kernel.ErrForbidden, kernel.ErrNoFiles, kernel.ErrOpenElsewhere, kernel.ErrConflict} {
		if errors.Is(err, known) {
			return err
		}
	}
	return refuse("", ProblemUnsure)
}

// strays returns the contents that belong to nothing.
func (s *service) strays(ctx context.Context) ([]kernel.HeldFile, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return nil, fmt.Errorf("%w (artifacts.stray)", s.k.Actor().Refusal())
	}
	stray, err := s.k.StrayFiles(ctx, s.named)
	return stray, unsure(ctx, err)
}

func (s *service) Stray(ctx context.Context) ([]Stray, error) {
	held, err := s.strays(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(held, func(a, b kernel.HeldFile) int { return cmp.Compare(b.Bytes, a.Bytes) })
	out, left := make([]Stray, len(held)), int64(checkedAtOnce)
	for i, file := range slices.Backward(held) { // the smallest first
		out[i] = Stray{ID: file.ID, State: Unknown, Bytes: file.Bytes, Stored: file.Written}
		if left -= file.Bytes; left < 0 {
			continue
		}
		contents, err := s.k.Files().Get(ctx, file.ID)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.Is(err, kernel.ErrDamaged):
			out[i].State = Damaged
		case errors.Is(err, kernel.ErrNotFound):
			out[i].State = Missing // it went since
		case err == nil:
			out[i].State, out[i].Kind = Here, kindOf(strayRecord(contents))
		}
	}
	return slices.DeleteFunc(out, func(file Stray) bool { return file.State == Missing }), nil
}

// strayRecord is what a record would say about contents that have none.
func strayRecord(contents kernel.FileContents) domain.Artifact {
	return domain.Artifact{ID: contents.ID, MIME: contents.MIME, Name: "cashflux-" + contents.ID}
}

func (s *service) StrayContents(ctx context.Context, fileID string) (Contents, error) {
	held, err := s.strays(ctx)
	if err != nil {
		return Contents{}, err
	}
	if !slices.ContainsFunc(held, func(file kernel.HeldFile) bool { return file.ID == fileID }) {
		return Contents{}, fmt.Errorf("%w: stored file %q", kernel.ErrNotFound, fileID)
	}
	found, err := s.k.Files().Get(ctx, fileID)
	if errors.Is(err, kernel.ErrDamaged) {
		return Contents{}, refuse("", ProblemStrayDamaged)
	}
	if err != nil {
		return Contents{}, err
	}
	return handedOut(strayRecord(found), found), nil
}

// handedOut is what is in a file, with a name and a type that a browser can do no harm with.
func handedOut(file domain.Artifact, found kernel.FileContents) Contents {
	raw := cmp.Or(file.MIME, found.MIME, mimeOf(file))
	safe, _ := docfile.SafeMIME(raw, found.Data)
	out := Contents{Name: fileName(file), MIME: safe, Data: found.Data}
	if _, err := docfile.Check(out.Name, out.MIME, out.Data[:min(len(out.Data), MaxBytes)]); errors.Is(err, docfile.ErrUnsupported) {
		out.MIME = plainData // a file of an earlier version, of a type that is not taken any more
	}
	out.CanShow = out.MIME != plainData && docfile.Picture(out.Data) != ""
	return out
}

func (s *service) DropStray(ctx context.Context, files []Stray) error {
	held := make([]kernel.HeldFile, len(files))
	for i, file := range files {
		held[i] = kernel.HeldFile{ID: file.ID, Bytes: file.Bytes, Written: file.Stored, Ours: !file.Stored.IsZero()}
	}
	return unsure(ctx, s.k.DropStray(ctx, held, s.named))
}

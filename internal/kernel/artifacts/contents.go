// SPDX-License-Identifier: MIT

package artifacts

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// reading is what came out when contents were read.
type reading struct {
	written int64 // when they were put, with held the mark that they are still the same
	held    int64
	damaged bool
	bytes   int64
}

// shelf is what the device says about contents.
type shelf struct {
	closed bool
	held   map[string]kernel.HeldFile
	read   map[string]reading
}

// shelf asks the device what it keeps. When it does not answer, the shelf is closed.
func (s *service) shelf(ctx context.Context) (shelf, error) {
	files := s.k.Files()
	if files == nil {
		return shelf{closed: true}, nil
	}
	list, err := files.Held(ctx)
	if err != nil {
		return shelf{closed: true}, ctx.Err()
	}
	out := shelf{held: make(map[string]kernel.HeldFile, len(list)), read: map[string]reading{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, file := range list {
		out.held[file.ID] = file
		if seen, ok := s.read[file.ID]; ok && seen.written == file.Written.UnixMilli() && seen.held == file.Bytes {
			out.read[file.ID] = seen
		}
	}
	return out, nil
}

// remember keeps what reading a file showed.
func (s *service) remember(on shelf, fileID string, contents []byte, damaged bool) {
	held, ok := on.held[fileID]
	if !ok {
		return
	}
	seen := reading{written: held.Written.UnixMilli(), held: held.Bytes, damaged: damaged, bytes: int64(len(contents))}
	if damaged {
		seen.bytes = held.Bytes
	}
	on.read[fileID] = seen
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read[fileID] = seen
}

// checkedAtOnce is how much Page reads to see whether files are damaged. The page stays quick, and the
// other files are read when it is asked for again.
const checkedAtOnce = 16 << 20

// check reads files that nobody has read yet, the smallest first.
func (s *service) check(ctx context.Context, on shelf, files []domain.Artifact) error {
	if on.closed {
		return nil
	}
	var unread []kernel.HeldFile
	for _, file := range files {
		held, ok := on.held[file.ID]
		if _, seen := on.read[file.ID]; ok && !seen {
			unread = append(unread, held)
		}
	}
	slices.SortFunc(unread, func(a, b kernel.HeldFile) int {
		return cmp.Or(cmp.Compare(a.Bytes, b.Bytes), cmp.Compare(a.ID, b.ID))
	})
	left := int64(checkedAtOnce)
	for _, held := range unread {
		if left -= held.Bytes; left < 0 {
			break
		}
		if err := s.checkOne(ctx, on, held.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) checkOne(ctx context.Context, on shelf, fileID string) error {
	contents, err := s.k.Files().Get(ctx, fileID)
	switch {
	case err == nil || errors.Is(err, kernel.ErrDamaged):
		s.remember(on, fileID, contents.Data, err != nil)
	case errors.Is(err, kernel.ErrNotFound):
		delete(on.held, fileID) // it went since
	}
	return ctx.Err()
}

// largest is more than any file that a browser keeps. A record says how large its file is, and one from
// elsewhere can say anything; up to here, the sizes of all files can be added up.
const largest = 1 << 40

// state says whether the contents of a file can be opened, and how large they are.
func (on shelf) state(file domain.Artifact) (State, int64) {
	held, ok := on.held[file.ID]
	seen, read := on.read[file.ID]
	switch {
	case artifacts.Carries(file):
		return Here, int64(len(file.Bytes))
	case on.closed:
		return Unknown, min(int64(max(file.Size, len(file.Bytes))), largest)
	case ok && read && seen.damaged:
		return Damaged, seen.bytes
	case ok && read:
		return Here, seen.bytes
	case ok:
		return Here, held.Bytes
	}
	if data, ok := inRecord(file); ok {
		return Here, int64(len(data))
	}
	return Missing, 0
}

// inRecord returns the contents of a file that are in its record: those of a version that had no other
// place for them, and tables of a version that did not keep the original.
func inRecord(file domain.Artifact) ([]byte, bool) {
	switch {
	case len(file.Bytes) > 0:
		return file.Bytes, true
	case file.Digest == "" && len(file.Columns) > 0:
		return artifacts.CSVBytes(file.Columns, file.Rows), true
	}
	return nil, false
}

// contents reads what is in a file. Missing and damaged contents are a refusal. What the record carries
// after a restore comes first: the store can have other contents under the same ID, or damaged ones.
func (s *service) contents(ctx context.Context, on shelf, file domain.Artifact) (kernel.FileContents, error) {
	if artifacts.Carries(file) {
		return kernel.FileContents{ID: file.ID, MIME: file.MIME, Data: file.Bytes}, nil
	}
	if _, held := on.held[file.ID]; !held {
		data, ok := inRecord(file)
		switch {
		case on.closed:
			return kernel.FileContents{}, kernel.ErrNoFiles
		case !ok:
			return kernel.FileContents{}, refuse("", ProblemMissing)
		}
		return kernel.FileContents{ID: file.ID, MIME: file.MIME, Data: data}, nil
	}
	found, err := s.k.Files().Get(ctx, file.ID)
	switch {
	case errors.Is(err, kernel.ErrDamaged):
		s.remember(on, file.ID, nil, true)
		return found, refuse("", ProblemDamaged)
	case errors.Is(err, kernel.ErrNotFound):
		delete(on.held, file.ID)
		return s.contents(ctx, on, file)
	case err == nil:
		s.remember(on, file.ID, found.Data, false)
	}
	return found, err
}

func (s *service) Contents(ctx context.Context, fileID string) (Contents, error) {
	var file domain.Artifact
	var err error
	if s.k.Actor().MemberID == "" {
		file, err = kernel.Query(ctx, s.k, func(r kernel.Reader) (domain.Artifact, error) {
			return kernel.Require(r, kernel.Artifacts, fileID)
		})
	} else {
		var k known
		_, k, err = s.one(ctx, fileID)
		file = k.Artifact
	}
	if err != nil {
		return Contents{}, err
	}
	on, err := s.shelf(ctx)
	if err != nil {
		return Contents{}, err
	}
	found, err := s.contents(ctx, on, file)
	if err != nil {
		return Contents{}, err
	}
	out := handedOut(file, found)
	if kindOf(file) == Picture && docfile.IsSVG(out.Data) {
		out.MIME = docfile.SVG // a drawing that an earlier version took; design.FileView knows how to show it
		out.CanShow = true
	}
	return out, nil
}

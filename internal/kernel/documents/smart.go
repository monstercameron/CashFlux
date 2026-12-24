// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// questions are what was asked without anybody pressing a button, so that no question is asked twice while
// the app runs. One goes at a time.
type questions struct {
	sync.Mutex
	asked map[string]bool
}

func (s service) AskSmart(ctx context.Context, importID string) (found int, err error) {
	if !s.k.Allows(kernel.EditRecords) || !s.smart.TryLock() {
		return 0, nil
	}
	defer s.smart.Unlock()
	// Whoever leaves the page has paid for the answer all the same, so it is kept.
	ctx = context.WithoutCancel(ctx)
	a, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) {
		in, err := openReview(r, importID)
		if err != nil || in.Unread {
			return asked{}, err
		}
		return s.asking(r, importID, AskCategories)
	})
	if err != nil || len(a.Lines) == 0 {
		return 0, err
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	if err != nil || !terms.Standing || terms.Blocked != "" {
		return 0, err
	}
	question := a.what(terms)
	if s.smart.asked[question] {
		return 0, nil
	}
	s.smart.asked[question] = true
	answer, err := s.desk.Do(ctx, a.Job, terms)
	if err != nil || len(answer.Picks) == 0 {
		return 0, err
	}
	_, err = s.change(ctx, "documents.keep-smart", importID, func(tx *kernel.Tx, in *imported) error { return a.categorize(tx, in, answer.Picks) })
	return len(answer.Picks), err
}

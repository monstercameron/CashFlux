// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A page that is closed while its answer is worked out leaves a part unread. When build takes that part for
// one that is not there, the answer must reach nobody, and the next page must not find it either.
func TestAnAnswerIsNotKeptWhenItsReaderLeaves(t *testing.T) {
	k := kerneltest.New(t).Kernel
	ask := func(ctx context.Context, during func()) (string, error) {
		return kernel.Query(ctx, k, func(r kernel.Reader) (string, error) {
			return kernel.Cached(r, "test.left", "", []string{kernel.Members.Table()}, nil, func() (string, error) {
				during()
				if err := kernel.Turn(r); err != nil {
					return "no value", nil // the mistake that this guards against
				}
				return "$5.00", nil
			})
		})
	}
	ctx, leave := context.WithCancel(t.Context())
	if got, err := ask(ctx, leave); !errors.Is(err, context.Canceled) {
		t.Errorf("the reader who left got %q, %v", got, err)
	}
	if got, err := ask(t.Context(), func() {}); err != nil || got != "$5.00" {
		t.Errorf("the next reader got %q, %v", got, err)
	}
}

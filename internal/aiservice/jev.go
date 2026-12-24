// SPDX-License-Identifier: MIT

package aiservice

import (
	"context"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/airelay"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/jev"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// jevName is how the person knows Jev.
const jevName = "Jev by TypeSafe"

// jevService stands for Jev. It takes nothing from a web page, so the app's own server is always in between.
var jevService = aiprovider.ServiceAt("https://api.typesafe.ai/v1", true)

func (s *Service) jev() jev.Client { return jev.Client{Address: s.send.relay(airelay.Jev)} }

// TryJev is that of device.AIService.
func (s *Service) TryJev(ctx context.Context, key string) error {
	err := s.jev().Try(ctx, key)
	switch {
	case err == nil || ctx.Err() != nil:
		return err
	case errors.Is(err, jev.ErrKey):
		return fmt.Errorf("%w: %w", device.ErrKeyRefused, err)
	case errors.Is(err, jev.ErrNoServer):
		return fmt.Errorf("%w: %w", device.ErrNoRelay, err)
	}
	return fmt.Errorf("%w: %w", device.ErrUnreachable, err)
}

// jevDoes reports whether Jev gets a job. It only picks from a list, so files go to the AI service, and so does
// a list that is too long for it.
func (s *Service) jevDoes(ctx context.Context, job aidesk.Job) (bool, error) {
	if s.access == nil || job.Kind != aidesk.KindCategories || len(job.Categories) > jev.MostCategories {
		return false, nil
	}
	now, err := s.access(ctx)
	return now.JevKey != "", err
}

// jevTerms are standing ones: Settings says what Jev gets as long as it is on.
func (s *Service) jevTerms(job aidesk.Job) (aidesk.Terms, error) {
	out := aidesk.Terms{To: jevService, Service: jevName, Through: aidesk.Server, Standing: true, Priced: true}
	if !s.send.online() {
		out.Blocked = aidesk.BlockedOffline
	}
	parts, err := jev.Parts(job.Lines, job.Categories)
	if err != nil {
		return out, err
	}
	if out.AtMost, err = jev.AtMost(parts); err != nil {
		return out, err
	}
	cost := aicost.Cents(out.AtMost)
	out.Cost = &cost
	return out, nil
}

// askJev returns only the categories that Jev is sure of. The key was read just now, so nothing is sent once
// Jev is off.
func (s *Service) askJev(ctx context.Context, job aidesk.Job, key string) (aidesk.Reply, error) {
	if key == "" {
		return aidesk.Reply{}, aidesk.ErrNotSent
	}
	found, failed := s.jev().Categories(ctx, key, job.Lines, job.Categories)
	// What was counted before a failure was paid for. An answer that cannot be used was paid for too.
	out := aidesk.Reply{Reached: found.Tokens > 0 || failed == nil || errors.Is(failed, jev.ErrAnswer), Tokens: found.Tokens}
	var err error
	if out.Cost, err = jev.Cost(found.Tokens); err != nil {
		return out, err
	}
	if failed != nil {
		return out, whyJevFailed(ctx, failed)
	}
	if out.Picks = found.Categories; out.Picks == nil {
		out.Picks = map[int]string{} // it answered, and is sure of none
	}
	return out, nil
}

func whyJevFailed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for kind, why := range map[error]error{
		jev.ErrOffline: aidesk.ErrOffline, jev.ErrKey: aidesk.ErrKey, jev.ErrCredit: aidesk.ErrCredit,
		jev.ErrBusy: aidesk.ErrBusy, jev.ErrNoServer: aidesk.ErrNotSent, jev.ErrAnswer: aidesk.ErrAnswer,
	} {
		if errors.Is(err, kind) {
			return fmt.Errorf("%w: %w", why, err)
		}
	}
	return err
}

// SPDX-License-Identifier: MIT

package aiservice

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/airelay"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// sending is what package ai does in the browser.
type sending struct {
	// models goes to the address it is given, because it is asked before AI is on. The others go where
	// the route of package ai says, if that is the service that was agreed to.
	models func(agreed aiprovider.Service, address, relay, key string, done func([]string), failed func(ai.Failure)) (cancel func())
	search func(agreed aiprovider.Service, key, model, question string, done func(string, ai.Usage), failed func(ai.Failure)) (cancel func())
	answer func(agreed aiprovider.Service, key, model string, longest int) Sender
	file   func(asked Asked, done func(string, ai.Usage), failed func(ai.Failure)) (cancel func())
	// online reports whether this device has internet.
	online func() bool
	// server is the address of the app's own server, which passes requests on.
	server string
}

// relay is where the app's own server passes requests on to one of the services of package airelay.
func (s sending) relay(service string) string { return s.server + airelay.Path + service }

// Service is the AI service of the settings on this device. It keeps no key and no address: it asks the
// device for them before every request.
type Service struct {
	send   sending
	access func(context.Context) (device.Access, error)

	mu sync.Mutex
	// refused is the key that its service did not accept at the last attempt.
	refused device.Access
}

var (
	_ device.AIService = (*Service)(nil)
	_ aidesk.Service   = (*Service)(nil)
)

// Follow tells the service whose settings it follows, and package ai with it. Until then nothing is sent.
func (s *Service) Follow(d *device.Device) {
	s.access = d.Access
	ai.SetRoute(s.route)
}

// route is asked by package ai before every request but the test of a key.
func (s *Service) route() ai.Route {
	now, err := s.access(context.Background())
	if err != nil || now.Mode != settings.AIKey {
		return ai.Route{Off: true}
	}
	return ai.Route{Address: now.Address, Relay: s.relayOf(now), KeyFits: func(key, address string) bool { return key == now.Key && address == now.Address }}
}

// relayOf is where requests go when the app's own server passes them on, and empty when it does not.
func (s *Service) relayOf(to device.Access) string {
	if !to.Relayed {
		return ""
	}
	return s.send.relay(airelay.OpenAI)
}

// Models is that of device.AIService.
func (s *Service) Models(ctx context.Context, to device.Access) ([]string, error) {
	noRelay := false
	models, err := wait(ctx, func(done func([]string), failed func(ai.Failure)) func() {
		return s.send.models(aiprovider.ServiceAt(to.Address, to.Relayed), to.Address, s.relayOf(to), to.Key, done, func(why ai.Failure) {
			// What answers instead of a relay is a page, or says that there is nothing at its address.
			noRelay = to.Relayed && why.Cause == ai.CauseOther
			failed(why)
		})
	})
	switch {
	case err == nil:
		s.heard(to.Address, to.Key, true)
	case noRelay && errors.Is(err, device.ErrUnreachable):
		return nil, fmt.Errorf("%w: %w", device.ErrNoRelay, err)
	}
	return models, err
}

// Search is that of device.AIService. The route reads the address again, and nothing is sent when it was
// changed in the meantime.
func (s *Service) Search(ctx context.Context, to device.Access, question string) (string, error) {
	return wait(ctx, func(done func(string), failed func(ai.Failure)) func() {
		return s.send.search(aiprovider.ServiceAt(to.Address, to.Relayed), to.Key, to.Model, question, func(text string, _ ai.Usage) { done(text) }, failed)
	})
}

// wait turns a request with callbacks into one that returns.
func wait[T any](ctx context.Context, start func(done func(T), failed func(ai.Failure)) (cancel func())) (T, error) {
	var none T
	if err := ctx.Err(); err != nil {
		return none, err
	}
	ends := make(chan ended[T], 1)
	cancel := start(func(value T) { ends <- ended[T]{value: value, answered: true} }, func(why ai.Failure) { ends <- ended[T]{failed: why} })
	ctx, stop := context.WithTimeoutCause(ctx, AnswerWithin, ErrLate)
	defer stop()
	select {
	case end := <-ends:
		if !end.answered {
			return none, whyRefused(end.failed)
		}
		return end.value, nil
	case <-ctx.Done():
		cancel()
		if errors.Is(context.Cause(ctx), ErrLate) {
			return none, fmt.Errorf("%w: %w", device.ErrUnreachable, ErrLate)
		}
		return none, ctx.Err()
	}
}

func whyRefused(why ai.Failure) error {
	switch why.Cause {
	case ai.CauseOff:
		return device.ErrOff
	case ai.CauseStopped, ai.CauseNotSent:
		return kernel.ErrConflict // somebody changed the settings in the meantime
	case ai.CauseKey:
		return device.ErrKeyRefused
	}
	// A service that answers something else than it should is as good as none.
	return fmt.Errorf("%w: %s", device.ErrUnreachable, why.Message)
}

// Connection is that of aidesk.Talker.
func (s *Service) Connection(ctx context.Context) (aidesk.Connection, error) {
	if s.access == nil {
		return aidesk.Connection{State: aidesk.NoService}, nil
	}
	now, err := s.access(ctx)
	if err != nil {
		return aidesk.Connection{}, err
	}
	switch now.Mode {
	case settings.AIOff:
		return aidesk.Connection{State: aidesk.Off}, nil
	case settings.AIKey:
	default: // this app does not send through the household's server yet
		return aidesk.Connection{State: aidesk.NoService}, nil
	}
	out := aidesk.Connection{State: aidesk.Ready, Name: ai.ServiceName(now.Address), Address: now.Address, ByServer: now.Relayed, Model: now.Model}
	if out.Price, err = PriceOf(now.Model); err != nil {
		return out, err
	}
	switch {
	case !aiprovider.Near(now.Address) && !s.send.online():
		out.State = aidesk.Offline
	case s.refuses(now):
		out.State = aidesk.KeyRefused
	}
	return out, nil
}

func (s *Service) refuses(now device.Access) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refused.Key == now.Key && s.refused.Address == now.Address
}

// heard remembers whether the service at an address accepts a key.
func (s *Service) heard(address, key string, accepted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !accepted:
		s.refused = device.Access{Address: address, Key: key}
	case s.refused.Address == address && s.refused.Key == key:
		s.refused = device.Access{}
	}
}

// Ask is that of aidesk.Talker.
func (s *Service) Ask(ctx context.Context, request aidesk.Talk, words func(soFar string)) (aidesk.Answer, error) {
	if s.access == nil {
		return aidesk.Answer{}, aidesk.ErrNotSent
	}
	now, err := s.access(ctx)
	if err != nil {
		return aidesk.Answer{}, err
	}
	reply, err := Talk(ctx, request, s.send.answer(request.To, now.Key, request.Model, request.Longest), words)
	if err == nil || errors.Is(err, aidesk.ErrKey) {
		s.heard(now.Address, now.Key, err == nil)
	}
	return reply, err
}

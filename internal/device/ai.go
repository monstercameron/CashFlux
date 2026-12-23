// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Why the AI service gave no answer.
var (
	ErrKeyRefused  = errors.New("device: the AI service refuses the key")
	ErrUnreachable = errors.New("device: the AI service cannot be reached")
	// ErrOff is of a request that was stopped because AI is off.
	ErrOff = errors.New("device: AI is off")
	// ErrNoRelay is of an app without a server that passes requests on.
	ErrNoRelay = errors.New("device: no server passes requests on")
)

// AIService sends to the AI service. Its errors wrap ErrKeyRefused, ErrUnreachable or ErrOff where that is
// why.
type AIService interface {
	// Models returns the models the service offers for a key. It sends nothing else.
	Models(ctx context.Context, to Access) ([]string, error)
	// Search asks one question and lets the service search the web.
	Search(ctx context.Context, to Access, question string) (string, error)
	// TryJev asks Jev whether it takes a key. It sends nothing else.
	TryJev(ctx context.Context, key string) error
}

// aiState is what the device keeps about the service. The key belongs to its address and is never
// sent to another one.
type aiState struct {
	Mode    settings.AIMode `json:"mode,omitempty"`
	Address string          `json:"address,omitempty"`
	Key     string          `json:"key,omitempty"`
	Model   string          `json:"model,omitempty"`
	Models  []string        `json:"models,omitempty"`
	// Untested is a key that was saved while AI was off, so it was sent nowhere yet.
	Untested bool `json:"untested,omitempty"`
	// Relay is the wish. It holds only while the address is that of OpenAI.
	Relay bool `json:"relay,omitempty"`
}

// relayed reports whether the app's own server is in between.
func (s aiState) relayed() bool { return s.Relay && s.Address == "" }

// models are those that can be chosen from.
func (s aiState) models() []string {
	if len(s.Models) == 0 && s.Address == "" {
		return slices.Clone(ai.DefaultModelIDs)
	}
	return slices.Clone(s.Models)
}

// end returns the last characters of a key. A short key shows none, because they would be most of it.
func end(key string) string {
	const shown, least = 4, 12
	if len(key) < least {
		return ""
	}
	return key[len(key)-shown:]
}

// Service is that of settings.AIDevice.
func (d *Device) Service(ctx context.Context) (settings.Service, error) {
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return settings.Service{}, err
	}
	now, err := ask(d, d.state)
	if err != nil {
		return settings.Service{}, err
	}
	old, err := ask(d, d.hasWebKey)
	if err != nil {
		return settings.Service{}, err
	}
	out := settings.Service{
		Mode: possible(now.AI.Mode, sync), CanReach: d.options.AI != nil, ServerReady: ready(sync.State), KeyEnd: end(now.AI.Key), Untested: now.AI.Untested, Forgets: d.forgets(), Address: now.AI.Address,
		Model: now.AI.Model, Models: now.AI.models(), OldWebKey: old,
		Relay: now.AI.relayed(), Jev: settings.Jev{On: now.Jev.On, KeyEnd: end(now.Jev.Key), Untested: now.Jev.Untested},
	}
	return out, nil
}

// possible is the mode in use: the server answers only while sync is on.
func possible(mode settings.AIMode, sync settings.SyncStatus) settings.AIMode {
	if mode == settings.AIServer && !ready(sync.State) {
		return settings.AIOff
	}
	return mode
}

// Access is what a request to the AI service needs. It holds the key, so it is for the code that sends
// and is never shown, logged or saved.
type Access struct {
	Mode settings.AIMode
	// Address, Key and Model are empty unless Mode is AIKey. The key goes to this address only.
	Address, Key, Model string
	// Relayed means that the app's own server passes requests on to Address.
	Relayed bool
	// JevKey is empty unless Jev may be asked. It does not depend on Mode.
	JevKey string
}

// Access returns how the AI service is reached now.
func (d *Device) Access(ctx context.Context) (Access, error) {
	now, err := ask(d, d.state)
	if err != nil {
		return Access{}, err
	}
	if now.AI.Mode != settings.AIKey {
		sync, err := d.syncStatus(ctx)
		return Access{Mode: possible(now.AI.Mode, sync), JevKey: now.Jev.inUse()}, err
	}
	address, err := aiprovider.Address(now.AI.Address)
	if err != nil {
		return Access{}, invalid("", settings.ProblemUnreachable)
	}
	return Access{Mode: settings.AIKey, Address: address, Key: now.AI.Key, Model: now.AI.Model, Relayed: now.AI.relayed(), JevKey: now.Jev.inUse()}, nil
}

// ready reports whether a server can be asked.
func ready(state settings.SyncState) bool {
	return slices.Contains([]settings.SyncState{settings.SyncDone, settings.SyncRunning, settings.SyncOffline, settings.SyncConflict}, state)
}

// SetAIMode is that of settings.AIDevice. This and SetKey while AI is on are all that ever tests a key.
func (d *Device) SetAIMode(ctx context.Context, mode settings.AIMode) error {
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return err
	}
	now, err := ask(d, d.state)
	if err != nil {
		return err
	}
	next := now.AI
	switch {
	case mode == settings.AIKey && next.Key == "":
		return invalid("mode", settings.ProblemNoKey)
	case mode == settings.AIServer && !ready(sync.State):
		return invalid("mode", settings.ProblemNoServer)
	case mode != settings.AIOff && mode != settings.AIKey && mode != settings.AIServer:
		return invalid("mode", settings.ProblemChoice)
	case mode == settings.AIKey && (possible(next.Mode, sync) == settings.AIOff || next.Untested):
		if next, err = d.tested(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setAIMode", func() error {
		if mode != settings.AIKey {
			return d.setState(func(s *state) { s.AI.Mode = mode })
		}
		return d.changeAI(now.AI, func(s *aiState) { *s = next; s.Mode = mode })
	})
}

// SetKey is that of settings.AIDevice.
func (d *Device) SetKey(ctx context.Context, draft settings.KeyDraft) error {
	address, err := aiprovider.Address(draft.Address)
	if err != nil {
		return invalid("address", settings.ProblemAddress)
	}
	if d.options.AI == nil {
		return invalid("", settings.ProblemNotHere)
	}
	key := strings.TrimSpace(draft.Key)
	if key == "" {
		return invalid("key", settings.ProblemNoKey)
	}
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return err
	}
	now, err := ask(d, d.state)
	if err != nil {
		return err
	}
	next := aiState{Mode: possible(now.AI.Mode, sync), Address: strings.TrimSpace(draft.Address), Key: key, Untested: true, Relay: now.AI.Relay}
	if aiprovider.SameService(address, serviceOf(now.AI)) {
		next.Model = now.AI.Model
	}
	if next.Mode != settings.AIOff {
		next.Mode = settings.AIKey
		if next, err = d.tested(ctx, next); err != nil {
			return err
		}
	}
	return d.do(ctx, "setKey", func() error {
		return d.changeAI(now.AI, func(s *aiState) { *s = next })
	})
}

// changeAI saves a change to what was read before a request. When somebody changed it in the meantime,
// such as turned AI off, that stays and it fails with kernel.ErrConflict.
func (d *Device) changeAI(before aiState, change func(*aiState)) error {
	now, err := d.state()
	if err != nil {
		return err
	}
	if encode(now.AI) != encode(before) {
		return kernel.ErrConflict
	}
	return d.setState(func(s *state) { change(&s.AI) })
}

// tested asks the service about its key and returns it with the models there are.
func (d *Device) tested(ctx context.Context, next aiState) (aiState, error) {
	address, err := aiprovider.Address(next.Address)
	if err != nil {
		return next, invalid("address", settings.ProblemAddress)
	}
	if d.options.AI == nil {
		return next, invalid("", settings.ProblemNotHere)
	}
	models, err := d.options.AI.Models(ctx, Access{Address: address, Key: next.Key, Relayed: next.relayed()})
	if err != nil {
		return next, reason("key", err)
	}
	next.Models, next.Untested = models, false
	if own := next.Address != ""; next.Model == "" || !own && !slices.Contains(models, next.Model) {
		next.Model = standard(models)
	}
	return next, nil
}

func serviceOf(now aiState) string {
	address, err := aiprovider.Address(now.Address)
	if err != nil {
		return ""
	}
	return address
}

// standard returns the model to begin with: the app's own choice when the service has it, and none when
// the service names none.
func standard(models []string) string {
	if slices.Contains(models, ai.DefaultModelID) {
		return ai.DefaultModelID
	}
	if len(models) == 0 {
		return ""
	}
	return models[0]
}

func reason(field string, err error) error {
	switch {
	case errors.Is(err, ErrKeyRefused):
		return invalid(field, settings.ProblemKeyRefused)
	case errors.Is(err, ErrOff):
		return invalid("", settings.ProblemOff)
	case errors.Is(err, ErrNoRelay):
		return invalid("", settings.ProblemNoRelay)
	case errors.Is(err, ErrUnreachable):
		return invalid("", settings.ProblemUnreachable)
	}
	return err
}

// RemoveKey is that of settings.AIDevice.
func (d *Device) RemoveKey(ctx context.Context) error {
	return d.do(ctx, "removeKey", func() error {
		return d.setState(func(s *state) {
			s.AI.Key, s.AI.Models, s.AI.Untested = "", nil, false
			if s.AI.Mode == settings.AIKey {
				s.AI.Mode = settings.AIOff
			}
		})
	})
}

// SetModel is that of settings.AIDevice.
func (d *Device) SetModel(ctx context.Context, model string) error {
	return d.do(ctx, "setModel", func() error {
		now, err := d.state()
		if err != nil {
			return err
		}
		model = strings.TrimSpace(model)
		own := now.AI.Address != ""
		if model == "" || !own && !slices.Contains(now.AI.models(), model) {
			return invalid("model", settings.ProblemChoice)
		}
		return d.setState(func(s *state) { s.AI.Model = model })
	})
}

// Ask is that of settings.Host.
func (d *Device) Ask(ctx context.Context, question string) (string, error) {
	to, err := d.Access(ctx)
	switch {
	case err != nil:
		return "", err
	case to.Mode == settings.AIOff:
		return "", invalid("", settings.ProblemOff)
	case to.Mode != settings.AIKey || d.options.AI == nil:
		return "", invalid("", settings.ProblemNotHere)
	}
	answer, err := d.options.AI.Search(ctx, to, question)
	if err != nil {
		return "", reason("", err)
	}
	return answer, nil
}

// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"slices"
	"strings"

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
)

// AIService sends to the AI service. Its errors wrap ErrKeyRefused, ErrUnreachable or ErrOff where that is
// why.
type AIService interface {
	// Models returns the models the service offers for a key. It sends nothing else.
	Models(ctx context.Context, address, key string) ([]string, error)
	// Search asks one question and lets the service search the web.
	Search(ctx context.Context, address, key, model, question string) (string, error)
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
		Model: now.AI.Model, Models: slices.Clone(now.AI.Models), OldWebKey: old,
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
}

// Access returns how the AI service is reached now.
func (d *Device) Access(ctx context.Context) (Access, error) {
	now, err := ask(d, d.state)
	if err != nil {
		return Access{}, err
	}
	if now.AI.Mode != settings.AIKey {
		sync, err := d.syncStatus(ctx)
		return Access{Mode: possible(now.AI.Mode, sync)}, err
	}
	address, err := aiprovider.Address(now.AI.Address)
	if err != nil {
		return Access{}, invalid("", settings.ProblemUnreachable)
	}
	return Access{Mode: settings.AIKey, Address: address, Key: now.AI.Key, Model: now.AI.Model}, nil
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
	ai := now.AI
	switch {
	case mode == settings.AIKey && ai.Key == "":
		return invalid("mode", settings.ProblemNoKey)
	case mode == settings.AIServer && !ready(sync.State):
		return invalid("mode", settings.ProblemNoServer)
	case mode != settings.AIOff && mode != settings.AIKey && mode != settings.AIServer:
		return invalid("mode", settings.ProblemChoice)
	case mode == settings.AIKey && (possible(ai.Mode, sync) == settings.AIOff || ai.Untested):
		if ai, err = d.tested(ctx, ai); err != nil {
			return err
		}
	}
	return d.do(ctx, "setAIMode", func() error {
		if mode != settings.AIKey {
			return d.setState(func(s *state) { s.AI.Mode = mode })
		}
		return d.changeAI(now.AI, func(s *aiState) { *s = ai; s.Mode = mode })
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
	ai := aiState{Mode: possible(now.AI.Mode, sync), Address: strings.TrimSpace(draft.Address), Key: key, Untested: true}
	if aiprovider.SameService(address, serviceOf(now.AI)) {
		ai.Model = now.AI.Model
	}
	if ai.Mode != settings.AIOff {
		ai.Mode = settings.AIKey
		if ai, err = d.tested(ctx, ai); err != nil {
			return err
		}
	}
	return d.do(ctx, "setKey", func() error {
		return d.changeAI(now.AI, func(s *aiState) { *s = ai })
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
func (d *Device) tested(ctx context.Context, ai aiState) (aiState, error) {
	address, err := aiprovider.Address(ai.Address)
	if err != nil {
		return ai, invalid("address", settings.ProblemAddress)
	}
	if d.options.AI == nil {
		return ai, invalid("", settings.ProblemNotHere)
	}
	models, err := d.options.AI.Models(ctx, address, ai.Key)
	if err != nil {
		return ai, reason("key", err)
	}
	ai.Models, ai.Untested = models, false
	if own := ai.Address != ""; ai.Model == "" || !own && !slices.Contains(models, ai.Model) {
		ai.Model = standard(models)
	}
	return ai, nil
}

func serviceOf(ai aiState) string {
	address, err := aiprovider.Address(ai.Address)
	if err != nil {
		return ""
	}
	return address
}

// standard returns the model to begin with: the app's own choice when the service has it, and none when
// the service names none.
func standard(models []string) string {
	if _, model := aiprovider.Default(); slices.Contains(models, model.ID) {
		return model.ID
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
		if model == "" || !own && !slices.Contains(now.AI.Models, model) {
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
	answer, err := d.options.AI.Search(ctx, to.Address, to.Key, to.Model, question)
	if err != nil {
		return "", reason("", err)
	}
	return answer, nil
}

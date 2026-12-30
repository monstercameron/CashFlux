// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// Host is what the app has to bring for the settings of the device. SyncStatus and LockStatus are
// refused with ProblemNotHere when it has no sync or no lock; Page counts them as off.
type Host interface {
	Files
	Sync
	Lock
	Workspaces
	AIDevice
	// SetOutside is that of Device, and Outside returns what it set.
	SetOutside(ctx context.Context, on bool) (Permission, error)
	Outside(ctx context.Context) (Permission, error)
	// Ask sends one question to the AI service, lets it search the web, and returns the text of its
	// answer. It fails as LookUp does.
	Ask(ctx context.Context, question string) (string, error)
	// Guard gives the Host the rule about who may put a household with other members in place of one that
	// is there. It is asked before anything is kept or replaced. Without one everybody may.
	Guard(rule Guard)
}

// Guard decides whether whoever uses the app may replace a workspace with the members before by one with
// those after. open says that it is the open one; another one is judged by its own members. It fails when
// they may only look there.
type Guard func(open bool, before, after []domain.Member) (may bool, err error)

type service struct {
	Host
	k    *kernel.Kernel
	desk *aidesk.Desk
}

var _ API = service{}

// New returns the settings area on k, or nil while its logic has not been moved here.
func New(*kernel.Kernel) API { return nil }

// NewWithHost returns the settings area on k with the device's part from host, or nil without a host.
func NewWithHost(k *kernel.Kernel, host Host) API {
	return NewWithHostAndDesk(k, host, nil)
}

// NewWithHostAndDesk returns the settings area on k using desk for AI requests.
func NewWithHostAndDesk(k *kernel.Kernel, host Host, desk *aidesk.Desk) API {
	if host == nil {
		return nil
	}
	return service{Host: host, k: k, desk: desk}
}

func (s service) canEdit() bool { return s.k.Allows(kernel.EditRecords) }

// change runs a command on the household's settings.
func (s service) change(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "settings." + name, Needs: kernel.EditRecords, Plan: plan})
}

// NotHere reports whether err says that this version of the app cannot do it yet: ProblemNotHere.
func NotHere(err error) bool {
	var refused *kernel.InvalidError
	return errors.As(err, &refused) && slices.ContainsFunc(refused.Problems, func(p kernel.Problem) bool { return p.Code == ProblemNotHere })
}

func invalid(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

func conflict(what, name string) error {
	return fmt.Errorf("%w (%s %q)", kernel.ErrConflict, what, name)
}

// loadJSON reads a stored value into to. What cannot be read counts as not there, because a page that
// no longer opens would leave no way to put it right.
func loadJSON(r kernel.Reader, space kernel.Keyspace, name string, to any) (bool, error) {
	raw, ok, err := kernel.Value(r, space, name)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return false, err
	}
	return json.Unmarshal([]byte(raw), to) == nil, nil
}

func saveJSON(tx *kernel.Tx, space kernel.Keyspace, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("store %s: %w", name, err)
	}
	return kernel.SetValue(tx, space, name, string(raw))
}

// setPreferences changes the named preferences and leaves the others exactly as they are stored, also
// those this version does not know. A nil value deletes one.
func setPreferences(tx *kernel.Tx, values map[string]any) error {
	stored := make(map[string]json.RawMessage)
	raw, ok, err := kernel.Stored(tx, kernel.SettingValues, kernelread.PreferencesKey)
	if err != nil {
		return err
	}
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return fmt.Errorf("read preferences: %w", err)
		}
		if stored == nil {
			stored = make(map[string]json.RawMessage)
		}
	}
	for name, value := range values {
		if value == nil {
			delete(stored, name)
			continue
		}
		if stored[name], err = json.Marshal(value); err != nil {
			return fmt.Errorf("store preference %s: %w", name, err)
		}
	}
	return saveJSON(tx, kernel.SettingValues, kernelread.PreferencesKey, stored)
}

// accountsInUse returns the accounts that are not archived by their currency.
func accountsInUse(r kernel.Reader) (map[string][]domain.Account, error) {
	all, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]domain.Account)
	for _, account := range all {
		if !account.Archived {
			out[normalCode(account.Currency)] = append(out[normalCode(account.Currency)], account)
		}
	}
	return out, nil
}

func normalCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

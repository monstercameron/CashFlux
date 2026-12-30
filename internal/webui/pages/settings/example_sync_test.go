// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The made-up server and lock. Nothing here reaches a network or keeps a secret.

func (e *whole) SyncStatus(context.Context) (settings.SyncStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sync.State == settings.SyncOff || e.sync.State == settings.SyncSetup {
		e.sync.Steps = []settings.SyncStep{settings.StepServer, settings.StepSignIn}
		if !e.lock.On {
			e.sync.Steps = append(e.sync.Steps, settings.StepLock)
		}
		e.sync.Steps = append(e.sync.Steps, settings.StepStart)
		switch {
		case e.sync.Server == "":
			e.sync.Step = settings.StepServer
		case e.sync.Account == "":
			e.sync.Step = settings.StepSignIn
		case !e.lock.On:
			e.sync.Step = settings.StepLock
		default:
			e.sync.Step = settings.StepStart
			if e.sync.HouseholdsState == settings.HouseholdsUnknown {
				e.sync.HouseholdsState = settings.HouseholdsReady
			}
		}
	}
	return e.sync, nil
}

func (e *whole) SyncNow(context.Context) error {
	return e.change(func() error { e.sync.State, e.sync.Last = settings.SyncDone, exampleToday; return nil })
}

func (e *whole) FindServer(_ context.Context, address string) error {
	server, secure := strings.CutPrefix(address, "https://")
	if !secure || server == "" {
		return refused("address", settings.ProblemAddress)
	}
	return e.change(func() error { e.sync.Server, e.sync.Own, e.sync.State = server, true, settings.SyncSetup; return nil })
}

func (e *whole) SignIn(_ context.Context, draft settings.SignInDraft) error {
	if len(draft.Password) < 4 {
		return refused("password", settings.ProblemSignIn)
	}
	return e.change(func() error {
		e.sync.Account, e.service.ServerReady, e.sync.NewCode = draft.Name, true, draft.New
		return nil
	})
}

// CodeFile is what "Save as a text file" saves.
func CodeFile(ctx context.Context, code settings.RecoveryCode) settings.File {
	return codeFile(ctx, code)
}

func (e *whole) ResetPassword(_ context.Context, draft settings.ResetDraft) error {
	if draft.Code != "MFRGG2LTEBUW4IDP" {
		return refused("code", settings.ProblemCodeRefused)
	}
	return e.change(func() error {
		e.sync.Account, e.service.ServerReady, e.sync.NewCode = draft.Name, true, true
		return nil
	})
}

func (e *whole) RecoveryCode(context.Context) (settings.RecoveryCode, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.sync.NewCode {
		return settings.RecoveryCode{}, nil
	}
	return settings.RecoveryCode{Server: e.sync.Server, Account: e.sync.Account, Code: "MFRGG2LTEBUW4IDP"}, nil
}

func (e *whole) RecoverySaved(_ context.Context, seen settings.RecoveryCode, saved bool) error {
	return e.change(func() error {
		if seen.Code != "" && !saved {
			return refused("saved", settings.ProblemCodeNotSaved)
		}
		e.sync.NewCode = false
		return nil
	})
}

func (e *whole) StartSync(context.Context, string) error {
	return e.change(func() error {
		e.sync.State, e.sync.On, e.sync.Last, e.sync.Step, e.safety.Synced = settings.SyncDone, true, exampleToday, "", true
		e.sync.Devices = []settings.SyncDevice{{ID: "this", Name: "Laptop in the kitchen", This: true, Last: exampleToday}, {ID: "phone", Name: "Ben's phone", Last: exampleToday.AddDate(0, 0, -1)}}
		return nil
	})
}

func (e *whole) JoinSync(ctx context.Context, id, _ string) error { return e.StartSync(ctx, id) }

func (e *whole) Reprotect(context.Context) error {
	return e.change(func() error { e.sync.Protection = settings.ProtectionFine; return nil })
}

func (e *whole) Unlock(ctx context.Context, passcode string) error {
	if passcode == "" {
		return refused("passcode", settings.ProblemPasscode)
	}
	return e.SyncNow(ctx)
}

func (e *whole) Conflict(context.Context) (settings.Conflict, error) {
	here, there := money.New(40000, "USD"), money.New(45000, "USD")
	return settings.Conflict{ID: "example", More: 2, Differences: []settings.Difference{
		{Record: "budget", Name: "Groceries", Here: &here, There: &there},
		{Record: "transaction", Name: "Bike repair", GoneThere: true},
	}}, nil
}

func (e *whole) Resolve(ctx context.Context, _ string, _ settings.Resolution) error {
	return e.SyncNow(ctx)
}

func (e *whole) signedOut() error {
	return e.change(func() error {
		e.sync = settings.SyncStatus{Today: exampleToday, CanEdit: true, Household: e.sync.Household, Here: e.sync.Here}
		e.service.ServerReady, e.safety.Synced = false, false
		return nil
	})
}

func (e *whole) SignOut(context.Context) (settings.Exit, error) {
	return settings.Exit{Deleted: true, Told: true}, e.signedOut()
}

func (e *whole) StopSync(context.Context) error { return e.signedOut() }

func (e *whole) SignOutDevice(_ context.Context, id string) error {
	return e.change(func() error {
		e.sync.Devices = slices.DeleteFunc(slices.Clone(e.sync.Devices), func(d settings.SyncDevice) bool { return d.ID == id })
		return nil
	})
}

func (e *whole) SetPassword(_ context.Context, draft settings.PasswordDraft) error {
	if len(draft.New) < 12 {
		return refused("new", settings.ProblemPassword)
	}
	return e.change(func() error { e.sync.NewCode = true; return nil })
}

func (e *whole) DeleteServerCopy(_ context.Context, name string) error {
	if !strings.EqualFold(strings.TrimSpace(name), e.sync.Household) {
		return refused("name", settings.ProblemName)
	}
	return e.signedOut()
}

func (e *whole) Plan(context.Context) (settings.Plan, error) {
	return settings.Plan{Today: exampleToday}, nil
}

func (e *whole) LockStatus(context.Context) (settings.LockStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.lock
	out.Syncing = e.sync.State == settings.SyncDone
	out.SignIns = slices.SortedFunc(maps.Values(e.signIns), func(a, b settings.SavedSignIn) int { return cmp.Compare(a.Account, b.Account) })
	return out, nil
}

// SetPasscode takes any present passcode: this one is made up and was never set.
func (e *whole) SetPasscode(_ context.Context, draft settings.PasscodeDraft) error {
	return e.change(func() error {
		needsOld := e.lock.NeedsOld && !(e.lock.Paused && draft.Forgot)
		switch {
		case needsOld && draft.Old == "":
			return refused("old", settings.ProblemPasscode)
		case len(draft.New) < 4:
			return refused("new", settings.ProblemWeak)
		case (draft.ForSync || e.sync.On) && settings.PassphraseProblem(draft.New) != "":
			return refused("new", settings.PassphraseProblem(draft.New))
		}
		if e.lock.Paused && draft.Forgot && e.lock.ClosedSignIns {
			e.signIns = nil
		}
		e.lock.On, e.lock.Paused, e.lock.NeedsOld = true, false, true
		e.lock.ClosedSignIns, e.lock.ClosedAIKey = false, false
		return nil
	})
}

func (e *whole) SetLockMinutes(_ context.Context, minutes int, passcode string) error {
	return e.change(func() error {
		if settings.LocksLater(e.lock.Minutes, minutes) && passcode == "" {
			return refused("passcode", settings.ProblemPasscode)
		}
		e.lock.Minutes = minutes
		return nil
	})
}

func (e *whole) SetDeviceUnlock(_ context.Context, on bool) error {
	return e.change(func() error { e.lock.DeviceUnlock = on; return nil })
}

func (e *whole) RemoveLock(_ context.Context, passcode string) error {
	return e.change(func() error {
		if passcode == "" {
			return refused("passcode", settings.ProblemPasscode)
		}
		e.lock, e.signIns = settings.LockStatus{CanDeviceUnlock: true}, nil
		return nil
	})
}

func (e *whole) SignInOf(_ context.Context, id string) (settings.SavedSignIn, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if saved, ok := e.signIns[id]; ok {
		return saved, nil
	}
	return settings.SavedSignIn{}, kernel.ErrNotFound
}

func (e *whole) SaveSignIn(_ context.Context, draft settings.SignInOfDraft) error {
	return e.change(func() error {
		saved := e.signIns[draft.AccountID]
		saved.User, saved.Address, saved.Note = draft.User, draft.Address, draft.Note
		saved.HasPassword = saved.HasPassword || draft.Password != ""
		e.signIns[draft.AccountID] = saved
		return nil
	})
}

func (e *whole) RemoveSignIn(_ context.Context, id string) error {
	return e.change(func() error { delete(e.signIns, id); return nil })
}

func (e *whole) CopyPassword(_ context.Context, _, passcode string) error {
	if passcode == "" {
		return refused("passcode", settings.ProblemPasscode)
	}
	return nil
}

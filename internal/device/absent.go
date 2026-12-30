// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func notHere() error { return invalid("", settings.ProblemNotHere) }

// noSync turns nothing on and says that it cannot.
type noSync struct{ d *Device }

func (noSync) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, notHere()
}

// syncStatus is SyncStatus, and off when the app has no sync.
func (d *Device) syncStatus(ctx context.Context) (settings.SyncStatus, error) {
	now, err := d.SyncStatus(ctx)
	if settings.NotHere(err) {
		return settings.SyncStatus{}, nil
	}
	return now, err
}

func (n noSync) Plan(context.Context) (settings.Plan, error) {
	return settings.Plan{Today: dateutil.DayStart(n.d.app.ClockNow())}, nil
}

func (noSync) Conflict(context.Context) (settings.Conflict, error) { return settings.Conflict{}, nil }

func (noSync) SyncNow(context.Context) error                              { return notHere() }
func (noSync) FindServer(context.Context, string) error                   { return notHere() }
func (noSync) SignIn(context.Context, settings.SignInDraft) error         { return notHere() }
func (noSync) ResetPassword(context.Context, settings.ResetDraft) error   { return notHere() }
func (noSync) StartSync(context.Context, string) error                    { return notHere() }
func (noSync) JoinSync(context.Context, string, string) error             { return notHere() }
func (noSync) Reprotect(context.Context) error                            { return notHere() }
func (noSync) Unlock(context.Context, string) error                       { return notHere() }
func (noSync) Resolve(context.Context, string, settings.Resolution) error { return notHere() }
func (noSync) SignOut(context.Context) (settings.Exit, error)             { return settings.Exit{}, notHere() }
func (noSync) SignOutDevice(context.Context, string) error                { return notHere() }
func (noSync) SetPassword(context.Context, settings.PasswordDraft) error  { return notHere() }
func (noSync) RecoveryCode(context.Context) (settings.RecoveryCode, error) {
	return settings.RecoveryCode{}, notHere()
}
func (noSync) RecoverySaved(context.Context, settings.RecoveryCode, bool) error { return notHere() }
func (noSync) StopSync(context.Context) error                                   { return notHere() }
func (noSync) DeleteServerCopy(context.Context, string) error                   { return notHere() }

// noLock has no lock and nothing saved behind one.
type noLock struct{ app *appstate.App }

func (noLock) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, notHere()
}

func (n noLock) SignInOf(_ context.Context, accountID string) (settings.SavedSignIn, error) {
	accounts := n.app.Accounts()
	at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == accountID })
	if at < 0 {
		return settings.SavedSignIn{}, kernel.ErrNotFound
	}
	return settings.SavedSignIn{AccountID: accountID, Account: accounts[at].Name}, nil
}

func (noLock) SetPasscode(context.Context, settings.PasscodeDraft) error { return notHere() }
func (noLock) SetLockMinutes(context.Context, int, string) error         { return notHere() }
func (noLock) SetDeviceUnlock(context.Context, bool) error               { return notHere() }
func (noLock) RemoveLock(context.Context, string) error                  { return notHere() }
func (noLock) SaveSignIn(context.Context, settings.SignInOfDraft) error {
	return invalid("", settings.ProblemNoLock)
}
func (noLock) RemoveSignIn(context.Context, string) error         { return kernel.ErrNotFound }
func (noLock) CopyPassword(context.Context, string, string) error { return kernel.ErrNotFound }

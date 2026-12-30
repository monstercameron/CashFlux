// SPDX-License-Identifier: MIT

package lock

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// signIns reads the saved sign-ins by the id of their account.
func (l *Lock) signIns() (map[string]saved.SignIn, error) {
	all := make(map[string]saved.SignIn)
	raw, err := l.o.Place.Get(saved.SignInsKey)
	if err != nil || raw == "" {
		return all, err
	}
	closed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64", saved.ErrSignIns)
	}
	plain, err := l.o.Cipher.Open(closed, l.used())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", saved.ErrSignIns, err)
	}
	if err := json.Unmarshal(plain, &all); err != nil || all == nil {
		return nil, fmt.Errorf("%w: invalid contents", saved.ErrSignIns) // the cause could show some of it
	}
	return all, nil
}

func (l *Lock) keepSignIns(all map[string]saved.SignIn) error {
	if len(all) == 0 {
		return named(l.o.Place.Set(map[string]string{saved.SignInsKey: ""}))
	}
	plain, err := json.Marshal(all)
	if err != nil {
		return fmt.Errorf("lock: save a sign-in: %w", err)
	}
	closed, err := l.o.Cipher.Close(plain, l.used())
	if err != nil {
		return fmt.Errorf("lock: save a sign-in: %w", err)
	}
	return named(l.o.Place.Set(map[string]string{saved.SignInsKey: base64.StdEncoding.EncodeToString(closed)}))
}

// signInsProblem says it in words for a person when they cannot be read.
func signInsProblem(err error) error {
	if errors.Is(err, saved.ErrSignIns) {
		return invalid("", settings.ProblemSignIns)
	}
	return err
}

func shown(id, name string, s saved.SignIn) settings.SavedSignIn {
	return settings.SavedSignIn{AccountID: id, Account: name, User: s.Username, Address: s.LoginURL, Note: s.Notes, HasPassword: s.Password != ""}
}

func byName(a, b settings.SavedSignIn) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Account), strings.ToLower(b.Account)), cmp.Compare(a.AccountID, b.AccountID))
}

// of reads what is saved for one account.
func (l *Lock) of(accountID string) (string, map[string]saved.SignIn, error) {
	name, ok := l.o.Account(accountID)
	if !ok {
		return "", nil, kernel.ErrNotFound
	}
	c, err := l.config()
	if err != nil {
		return "", nil, err
	}
	if !l.on(c) || l.used() == "" {
		return name, nil, invalid("", settings.ProblemNoLock)
	}
	all, err := l.signIns()
	if err != nil {
		return "", nil, signInsProblem(err)
	}
	return name, all, nil
}

// SignInOf implements settings.Lock.
func (l *Lock) SignInOf(_ context.Context, accountID string) (settings.SavedSignIn, error) {
	l.turn.Lock()
	defer l.turn.Unlock()
	name, all, err := l.of(accountID)
	if err != nil {
		return settings.SavedSignIn{}, err
	}
	return shown(accountID, name, all[accountID]), nil
}

// SaveSignIn implements settings.Lock.
func (l *Lock) SaveSignIn(ctx context.Context, draft settings.SignInOfDraft) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	_, all, err := l.of(draft.AccountID)
	if err != nil {
		return err
	}
	address, ok := webAddress(draft.Address)
	if !ok {
		return invalid("address", settings.ProblemAddress)
	}
	next := saved.SignIn{Username: strings.TrimSpace(draft.User), Password: draft.Password, LoginURL: address, Notes: strings.TrimSpace(draft.Note)}
	if next.Password == "" {
		next.Password = all[draft.AccountID].Password
	}
	next.UpdatedAt = l.o.Now().UTC().Format(time.RFC3339)
	all[draft.AccountID] = next
	if next.IsEmpty() {
		delete(all, draft.AccountID)
	}
	if err := l.keepSignIns(all); err != nil {
		return err
	}
	l.told(ctx, "lock.saveSignIn")
	return nil
}

// webAddress returns the address of a page as a browser opens it. "mybank.example" is one as well.
func webAddress(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", true
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " \t") {
		return "", false
	}
	return u.String(), true
}

// RemoveSignIn implements settings.Lock.
func (l *Lock) RemoveSignIn(ctx context.Context, accountID string) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	_, all, err := l.of(accountID)
	if err != nil {
		return err
	}
	if _, ok := all[accountID]; !ok {
		return nil
	}
	delete(all, accountID)
	if err := l.keepSignIns(all); err != nil {
		return err
	}
	l.told(ctx, "lock.removeSignIn")
	return nil
}

// CopyPassword implements settings.Lock.
func (l *Lock) CopyPassword(ctx context.Context, accountID, passcode string) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	if l.o.Copy == nil {
		return invalid("", settings.ProblemNotHere)
	}
	_, all, err := l.of(accountID)
	if err != nil {
		return err
	}
	c, err := l.config()
	if err != nil {
		return err
	}
	if err := l.verify(ctx, c, passcode, "passcode"); err != nil {
		return err
	}
	password := all[accountID].Password
	if password == "" {
		return kernel.ErrNotFound
	}
	return l.o.Copy(ctx, password)
}

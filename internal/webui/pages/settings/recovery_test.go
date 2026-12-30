// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const exampleCode = "MFRGG2LTEBUW4IDP"

// A new account and another password both bring a recovery code. It is shown once, and stays until it is saved.
func TestTheRecoveryCodeIsShown(t *testing.T) {
	for name, c := range map[string]struct {
		address, next string
		ask           func(s *webuitest.Screen)
	}{
		"a new account": {"/settings?view=cloud&open=connect", "Check and start", func(s *webuitest.Screen) {
			s.WaitFor("the first step", has(s, "Address of the server"))
			s.Fill("Address of the server", "https://sync.example")
			s.Press("button", "Next")
			s.WaitFor("the second step", has(s, "Make a new account"))
			s.Press("switch", "Make a new account")
			s.Fill("User name", "ana")
			s.Fill("Password", "long enough for it")
			s.Press("button", "Next")
		}},
		"another password": {"/settings?view=cloud&open=password", "", func(s *webuitest.Screen) {
			s.WaitFor("the form", has(s, "Present password"))
			s.Fill("Present password", "the one before")
			s.Fill("New password", "long enough for it")
			s.Press("button", "Save password")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			api := page.WholeExample()
			if name == "another password" {
				_ = api.FindServer(t.Context(), "https://sync.example")
				_ = api.SignIn(t.Context(), settings.SignInDraft{Name: "ana", Password: "the one before"})
			}
			s, _ := open(t, c.address, func(f *fake) { f.API = api })
			c.ask(s)
			s.WaitFor("the code", has(s, exampleCode))
			for _, text := range []string{"new recovery code of ana on sync.example", "you can choose another one with it", "shown only this once", "does not replace the passcode"} {
				if !has(s, text)() {
					t.Errorf("%q is missing in:\n%s", text, s.Text())
				}
			}
			s.Press("button", "Copy")
			s.WaitFor("a word about copying", has(s, "did not let CashFlux copy it")) // there is no clipboard here
			s.Find("button", "Save as a text file")
			s.Press("button", "Done")
			s.WaitFor("the question whether it is saved", has(s, "Save the recovery code first."))
			s.Press("switch", "I have saved it")
			s.Press("button", "Done")
			s.WaitFor("the code to go", gone(s, exampleCode))
			s.WaitFor("what comes next", has(s, c.next))
			if now, _ := api.SyncStatus(t.Context()); now.NewCode {
				t.Error("the code is still there")
			}
		})
	}
}

// codeOf has one recovery code to show, whatever became of the sign-in.
type codeOf struct {
	settings.API
	now  settings.SyncStatus
	code settings.RecoveryCode
}

func (c *codeOf) SyncStatus(context.Context) (settings.SyncStatus, error)     { return c.now, nil }
func (c *codeOf) RecoveryCode(context.Context) (settings.RecoveryCode, error) { return c.code, nil }

func TestARecoveryCodeBesideAnError(t *testing.T) {
	signIn := settings.SyncStatus{NewCode: true, State: settings.SyncSetup, Step: settings.StepSignIn, Steps: []settings.SyncStep{settings.StepServer, settings.StepSignIn}}
	for want, c := range map[string]*codeOf{
		"this device is not signed in yet":        {now: signIn, code: settings.RecoveryCode{Account: "ana", Code: exampleCode}},
		"The recovery code of ana did not arrive": {now: signIn, code: settings.RecoveryCode{Account: "ana"}},
		"There is no new recovery code":           {},
	} {
		c.API = page.WholeExample()
		s, _ := open(t, "/settings?view=cloud&open=recovery", func(f *fake) { f.API = c })
		s.WaitFor(want, has(s, want))
	}
}

func TestTheFileWithTheRecoveryCode(t *testing.T) {
	ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), design.Bundle(page.Copy)), "en")
	file := page.CodeFile(ctx, settings.RecoveryCode{Server: "sync.example", Account: "ana", Code: exampleCode})
	want := `CashFlux recovery code

Server: sync.example
User name: ana
Recovery code: MFRGG2LTEBUW4IDP

If you forget the password of this account, choose “I forgot my password” when you sign in and enter this code. It works once. Whoever has it can take over the account, so keep it where only you can find it.
`
	if file.Name != "CashFlux recovery code.txt" || string(file.Data) != want {
		t.Errorf("%q has:\n%s", file.Name, file.Data)
	}
}

// Whoever has forgotten the password reads first what a new one changes. The new recovery code follows.
func TestIForgotMyPassword(t *testing.T) {
	expired := settings.SyncStatus{CanEdit: true, State: settings.SyncSignedOut, On: true, Account: "ana", Server: "sync.example", Steps: []settings.SyncStep{settings.StepSignIn}, Step: settings.StepSignIn}
	api := &codeOf{API: page.WholeExample(), now: expired}
	s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.API = api })
	s.WaitFor("the form to sign in", has(s, "Step 1 of 1: Sign in"))
	if name := s.Field("User name").Value(); name != "ana" {
		t.Errorf("the name is %q", name)
	}
	s.Press("button", "I forgot my password")
	for _, text := range []string{
		"All your other devices are signed out at once", "You get a new recovery code", "Nothing is deleted",
		"locked with the passcode that you open CashFlux with, and not with this password", "Nobody can recover it",
	} {
		s.WaitFor(text, has(s, text))
	}
	s.Fill("User name", "ana maria")
	s.Press("button", "I know my password")
	s.WaitFor("the way back", gone(s, "Nothing is deleted"))
	if name := s.Field("User name").Value(); name != "ana maria" {
		t.Errorf("the name after coming back is %q", name)
	}
	s.Fill("User name", "ana")
	s.Press("button", "I forgot my password")
	s.WaitFor("the form", has(s, "Choose this password"))
	if name := s.Field("User name").Value(); name != "ana" {
		t.Errorf("the name in the other form is %q", name)
	}
	s.Fill("Recovery code", "wrong")
	s.Fill("New password", "long enough for it")
	s.Press("button", "Choose this password")
	s.WaitFor("the refusal", has(s, "The user name and the recovery code do not go together."))
	s.Fill("Recovery code", exampleCode)
	s.Press("button", "Choose this password")
	s.WaitFor("the command", func() bool { now, _ := api.API.SyncStatus(t.Context()); return now.NewCode })
}

// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestAIService(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	refused(t, failed(f.Ask(ctx, "q")), ": "+settings.ProblemOff)
	refused(t, f.SetAIMode(ctx, settings.AIKey), "mode: "+settings.ProblemNoKey)
	refused(t, f.SetAIMode(ctx, settings.AIServer), "mode: "+settings.ProblemNoServer)
	refused(t, f.SetAIMode(ctx, "other"), "mode: "+settings.ProblemChoice)
	refused(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: "http://ai.example"}), "address: "+settings.ProblemAddress)
	refused(t, f.SetKey(ctx, settings.KeyDraft{Key: " "}), "key: "+settings.ProblemNoKey)

	// While AI is off a key is saved and sent nowhere. Turning AI on tests it.
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: "wrong-key-5678"}))
	if s := must(t, f.Service); !s.Untested || s.KeyEnd != "5678" || s.Mode != settings.AIOff || f.ai.requests != 0 {
		t.Errorf("after %d requests: %+v", f.ai.requests, s)
	}
	refused(t, f.SetAIMode(ctx, settings.AIKey), "key: "+settings.ProblemKeyRefused)
	f.ai.fails = device.ErrUnreachable
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: " " + rightKey + " "}))
	refused(t, f.SetAIMode(ctx, settings.AIKey), ": "+settings.ProblemUnreachable)
	if s := must(t, f.Service); !s.Untested || s.KeyEnd != "1234" || s.Mode != settings.AIOff {
		t.Errorf("AI is on without a test: %+v", s)
	}
	f.ai.fails = nil
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	s := must(t, f.Service)
	if s.Untested || s.KeyEnd != "1234" || s.Mode != settings.AIKey || s.Model != "small" || len(s.Models) != 2 || s.Address != "" || s.ServerReady || s.Forgets || !s.CanReach {
		t.Errorf("service %+v", s)
	}
	if to := must(t, f.Access); to != (device.Access{Mode: settings.AIKey, Address: "https://api.openai.com/v1", Key: rightKey, Model: "small"}) {
		t.Errorf("sent to %s with %s", to.Address, to.Model)
	}
	// Now another key is tested first, and the one before it stays when that fails.
	refused(t, f.SetKey(ctx, settings.KeyDraft{Key: "wrong-key-5678"}), "key: "+settings.ProblemKeyRefused)
	if s := must(t, f.Service); s.KeyEnd != "1234" || s.Mode != settings.AIKey {
		t.Errorf("a refused key was saved: %+v", s)
	}
	refused(t, f.SetModel(ctx, "huge"), "model: "+settings.ProblemChoice)
	ok(t, f.SetModel(ctx, "large"))
	if answer := must(t, with(f.Ask, "What is a euro worth?")); answer != "answer of large" || f.ai.address != "https://api.openai.com/v1" {
		t.Errorf("%q from %s", answer, f.ai.address)
	}
	for reason, want := range map[error]string{device.ErrKeyRefused: settings.ProblemKeyRefused, device.ErrUnreachable: settings.ProblemUnreachable, device.ErrOff: settings.ProblemOff} {
		f.ai.fails = reason
		refused(t, failed(f.Ask(ctx, "q")), ": "+want)
	}
	f.ai.fails = errors.New("other")
	if err := failed(f.Ask(ctx, "q")); !errors.Is(err, f.ai.fails) {
		t.Errorf("got %v", err)
	}

	// Another service begins with a model of its own.
	f.ai.fails = nil
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: "https://ai.example/v1/"}))
	if s := must(t, f.Service); s.Model != "small" || s.Address != "https://ai.example/v1/" || f.ai.address != "https://ai.example/v1" {
		t.Errorf("service %+v at %s", s, f.ai.address)
	}
	ok(t, f.SetModel(ctx, "my-model"))
	ok(t, f.SetAIMode(ctx, settings.AIOff))
	if to := must(t, f.Access); to != (device.Access{}) {
		t.Error("the key is handed out while AI is off")
	}
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	if s := must(t, f.Service); s.Model != "my-model" {
		t.Errorf("the model of an own service became %q", s.Model)
	}
	ok(t, f.RemoveKey(ctx))
	if s := must(t, f.Service); s.KeyEnd != "" || s.Mode != settings.AIOff {
		t.Errorf("service %+v", s)
	}
}

// Whatever is changed while a key is tested stays: turning AI off then does not turn it on again.
func TestTurningAIOffDuringATest(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	f.ai.during = func() { ok(t, f.SetAIMode(ctx, settings.AIOff)) }
	if err := f.SetKey(ctx, settings.KeyDraft{Key: rightKey}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	f.ai.during = func() { ok(t, f.RemoveKey(ctx)) }
	if err := f.SetAIMode(ctx, settings.AIKey); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	if s := must(t, f.Service); s.Mode != settings.AIOff || s.KeyEnd != "" {
		t.Errorf("service %+v", s)
	}
}

// While AI is off no command and no query of the settings and the device makes a request. It calls all
// of them, also those that are added later, with nothing filled in, and those about AI as a person would.
func TestNoRequestLeavesWhileAIIsOff(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	page := settings.NewWithHost(kerneltest.New(t).Kernel, f.Device)
	called := 0
	for _, all := range []reflect.Value{reflect.ValueOf(&page).Elem(), reflect.ValueOf(f.Device)} {
		for i := range all.NumMethod() {
			method := all.Method(i)
			if method.Type().NumIn() == 0 || method.Type().In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
			in := []reflect.Value{reflect.ValueOf(ctx)}
			for n := 1; n < method.Type().NumIn(); n++ {
				in = append(in, reflect.Zero(method.Type().In(n)))
			}
			method.Call(in)
			if called++; f.ai.requests != 0 {
				t.Fatalf("%s made a request", all.Type().Method(i).Name)
			}
		}
	}
	if called < 60 {
		t.Errorf("only %d methods were called", called)
	}
	ok(t, page.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: "https://ai.example/v1"}))
	refused(t, failed(page.LookUp(ctx)), ": "+settings.ProblemOff)
	refused(t, page.SetModel(ctx, ""), "model: "+settings.ProblemChoice)
	ok(t, page.SetModel(ctx, "my-model"))
	ok(t, page.SetAIMode(ctx, settings.AIOff))
	ok(t, page.RemoveKey(ctx))
	if f.ai.requests != 0 {
		t.Errorf("%d requests", f.ai.requests)
	}
}

func TestWithoutAnything(t *testing.T) {
	d := device.New(home(t).app, device.Options{Version: "1.2.0"})
	ctx := t.Context()
	for name, err := range map[string]error{
		"key": d.SetKey(ctx, settings.KeyDraft{Key: "k"}), "sync now": d.SyncNow(ctx), "server": d.FindServer(ctx, "https://a.example"),
		"sign in": d.SignIn(ctx, settings.SignInDraft{}), "start": d.StartSync(ctx, ""), "unlock": d.Unlock(ctx, ""), "resolve": d.Resolve(ctx, "", ""),
		"sign out": second(d.SignOut(ctx)), "device": d.SignOutDevice(ctx, ""), "password": d.SetPassword(ctx, settings.PasswordDraft{}), "stop": d.StopSync(ctx),
		"server copy": d.DeleteServerCopy(ctx, ""), "passcode": d.SetPasscode(ctx, settings.PasscodeDraft{}),
		"minutes": d.SetLockMinutes(ctx, 1, ""), "unlock by device": d.SetDeviceUnlock(ctx, true), "no lock": d.RemoveLock(ctx, ""),
	} {
		t.Run(name, func(t *testing.T) { refused(t, err, ": "+settings.ProblemNotHere) })
	}
	refused(t, d.SaveSignIn(ctx, settings.SignInOfDraft{}), ": "+settings.ProblemNoLock)
	for _, err := range []error{d.RemoveSignIn(ctx, "x"), d.CopyPassword(ctx, "x", ""), failed(d.SignInOf(ctx, "x"))} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Error(err)
		}
	}
	if saved := must(t, with(d.SignInOf, "checking")); saved.Account != "checking" || saved.HasPassword {
		t.Errorf("sign-in %+v", saved)
	}
	refused(t, failed(d.SyncStatus(ctx)), ": "+settings.ProblemNotHere)
	refused(t, failed(d.LockStatus(ctx)), ": "+settings.ProblemNotHere)
	if must(t, d.Conflict).ID != "" || must(t, d.Plan).State != settings.PlanNone {
		t.Error("there is a conflict or a plan")
	}
	if state := must(t, with(d.SetOutside, true)); state != settings.PermissionNone || must(t, d.Outside) != state {
		t.Errorf("messages %s", state)
	}
	if !must(t, d.Service).Forgets {
		t.Error("a device without a drawer keeps the key")
	}
	if must(t, d.Service).CanReach {
		t.Error("there is an AI service")
	}
	if update := must(t, d.LookForUpdate); update != (settings.Update{Version: "1.2.0"}) {
		t.Errorf("update %+v", update)
	}
	if found := must(t, d.Checks); len(found) != 0 {
		t.Errorf("found %+v", found)
	}
}

func TestWhatThePlatformBrings(t *testing.T) {
	newer, broken := "1.3.0", error(nil)
	d := device.New(home(t).app, device.Options{
		Version: "1.2.0", Texts: func() ([]byte, error) { return []byte(`{"en":{}}`), broken },
		Update:  func(context.Context) (string, error) { return newer, broken },
		Outside: func(context.Context, bool) (settings.Permission, error) { return settings.PermissionOn, broken },
		Leave:   func(context.Context) (string, error) { return "/bye", nil },
	})
	ctx := t.Context()
	if update := must(t, d.LookForUpdate); update.Newer != "1.3.0" {
		t.Errorf("update %+v", update)
	}
	newer = "1.2.0"
	if update := must(t, d.LookForUpdate); update.Newer != "" {
		t.Errorf("update %+v", update)
	}
	if got := must(t, with(d.SetOutside, true)); got != settings.PermissionOn || must(t, d.Outside) != got {
		t.Errorf("messages %s", got)
	}
	if file := must(t, with(d.Export, settings.ExportTexts)); string(file.Data) != `{"en":{}}` {
		t.Errorf("texts %s", file.Data)
	}
	broken = errors.New("broken")
	refused(t, failed(d.LookForUpdate(ctx)), ": "+settings.ProblemUnreachable)
	for _, err := range []error{failed(d.SetOutside(ctx, false)), failed(d.Export(ctx, settings.ExportTexts))} {
		if !errors.Is(err, broken) {
			t.Error(err)
		}
	}
	if gone := must(t, with(d.Erase, "household")); gone.Leave != "/bye" {
		t.Errorf("goes to %s", gone.Leave)
	}
}

// A model can be chosen before there is a key, and the choice stays when the key is tested.
func TestModelBeforeAKey(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	s := must(t, f.Service)
	if len(s.Models) == 0 || s.Model != "" {
		t.Fatalf("service %+v", s)
	}
	refused(t, f.SetModel(ctx, "huge"), "model: "+settings.ProblemChoice)
	ok(t, f.SetModel(ctx, s.Models[1]))
	if got := must(t, f.Service).Model; got != s.Models[1] || f.ai.requests != 0 {
		t.Errorf("%q after %d requests", got, f.ai.requests)
	}
}

// Going through the server is tested first while AI is on, and only OpenAI is reached that way.
func TestRelay(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.SetRelay(ctx, true))
	if s := must(t, f.Service); !s.Relay || f.ai.requests != 0 {
		t.Errorf("after %d requests: %+v", f.ai.requests, s)
	}
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	if to := must(t, f.Access); !to.Relayed {
		t.Errorf("it goes straight to %s", to.Address)
	}
	ok(t, f.SetRelay(ctx, false))
	f.ai.fails = device.ErrNoRelay
	refused(t, f.SetRelay(ctx, true), ": "+settings.ProblemNoRelay)
	if to := must(t, f.Access); to.Relayed {
		t.Error("it goes through a server that is not there")
	}
	f.ai.fails = nil
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: "https://ai.example/v1"}))
	refused(t, f.SetRelay(ctx, true), "relay: "+settings.ProblemOwnAddress)
	if to := must(t, f.Access); to.Relayed {
		t.Error("the server passes on what goes to an own service")
	}
}

// Jev has a switch and a key of its own, which do not depend on the AI service.
func TestJev(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	refused(t, f.SetJev(ctx, true), "jev: "+settings.ProblemNoKey)
	refused(t, f.SetJevKey(ctx, " "), "key: "+settings.ProblemNoKey)
	ok(t, f.SetJevKey(ctx, "wrong-key-5678"))
	if s := must(t, f.Service).Jev; s.On || !s.Untested || s.KeyEnd != "5678" || f.ai.requests != 0 {
		t.Errorf("after %d requests: %+v", f.ai.requests, s)
	}
	refused(t, f.SetJev(ctx, true), "key: "+settings.ProblemKeyRefused)
	ok(t, f.SetJevKey(ctx, rightKey))
	if to := must(t, f.Access); to.JevKey != "" {
		t.Error("the key is handed out while Jev is off")
	}
	ok(t, f.SetJev(ctx, true))
	if to := must(t, f.Access); to.JevKey != rightKey || to.Mode != settings.AIOff || to.Key != "" {
		t.Errorf("Jev is on, and AI is %q", to.Mode)
	}
	// The Jev key is kept for this window only and never written to the device.
	if at := f.holds(rightKey); len(at) != 0 {
		t.Errorf("the Jev key is in %v", at)
	}
	if next := f.again(); must(t, next.Service).Jev != (settings.Jev{}) || must(t, next.Access).JevKey != "" {
		t.Errorf("the Jev key survived reopening")
	}
	refused(t, f.SetJevKey(ctx, "wrong-key-5678"), "key: "+settings.ProblemKeyRefused)
	if s := must(t, f.Service).Jev; s.KeyEnd != "1234" || !s.On || s.Untested {
		t.Errorf("a refused key was saved: %+v", s)
	}
	ok(t, f.RemoveJevKey(ctx))
	if s := must(t, f.Service).Jev; s != (settings.Jev{}) {
		t.Errorf("Jev %+v", s)
	}
	// Removing the key in one window leaves the one of another window alone.
	other := f.again()
	ok(t, other.SetJevKey(ctx, rightKey))
	ok(t, other.SetJev(ctx, true))
	ok(t, f.SetJevKey(ctx, rightKey))
	ok(t, f.RemoveJevKey(ctx))
	if must(t, other.Access).JevKey != rightKey {
		t.Error("removing the key in one window took it from another one")
	}
	// Erasing clears the Jev key in this window and in other open windows.
	ok(t, f.SetJevKey(ctx, rightKey))
	ok(t, f.SetJev(ctx, true))
	ok(t, failed(f.Erase(ctx, "household")))
	if must(t, f.Service).Jev != (settings.Jev{}) || must(t, other.Service).Jev != (settings.Jev{}) || must(t, f.Access).JevKey != "" || must(t, other.Access).JevKey != "" {
		t.Error("erase left a Jev key in memory")
	}
}

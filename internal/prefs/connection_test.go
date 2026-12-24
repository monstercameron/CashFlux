// SPDX-License-Identifier: MIT

package prefs

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func fieldsOf(t *testing.T, saved string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if saved != "" {
		if err := json.Unmarshal([]byte(saved), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func connectedTo(t *testing.T, address, code string, theme Theme) string {
	t.Helper()
	p := Default()
	p.Theme, p.ServerMode, p.ConnectionSegment, p.BackendDisabled = theme, ServerSelfHosted, ConnectionRemote, false
	p.ServerURL, p.ServerToken, p.ServerCSRF = address, code, "csrf-"+code
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestWithoutConnection(t *testing.T) {
	saved := strings.TrimSuffix(connectedTo(t, "https://money.example.test", "made-up-code", ThemeDark), "}") + `,"later":{"n":12345678901234567890}}`
	got := WithoutConnection(saved)
	if strings.Contains(got, "made-up-code") || strings.Contains(got, "money.example.test") {
		t.Errorf("got %s", got)
	}
	want := fieldsOf(t, saved)
	for _, name := range credentials {
		if want[name] == nil {
			t.Fatalf("the preferences have no %s any more", name)
		}
		delete(want, name)
	}
	if !reflect.DeepEqual(fieldsOf(t, got), want) || !strings.Contains(got, "12345678901234567890") {
		t.Errorf("something else changed: %s", got)
	}
	if again := WithoutConnection(got); again != got {
		t.Errorf("the second time gives %s", again)
	}
	for _, unreadable := range []string{"", "null", "[]", `{"serverToken":"made-up-code",`} {
		if got := WithoutConnection(unreadable); got != "" {
			t.Errorf("%q gives %q", unreadable, got)
		}
	}
}

func TestWithConnectionOf(t *testing.T) {
	mine := connectedTo(t, "https://mine.example.test", "my-code", ThemeDark)
	theirs := connectedTo(t, "https://theirs.example.test", "their-code", ThemeLight)

	got := WithConnectionOf(theirs, mine)
	if now := fieldsOf(t, got); now["serverUrl"] != "https://mine.example.test" || now["serverToken"] != "my-code" || now["serverCsrf"] != "csrf-my-code" || now["theme"] != string(ThemeLight) || strings.Contains(got, "their") {
		t.Errorf("got %s", got)
	}
	// How a file uses a server does not switch this device's off.
	off := strings.TrimSuffix(theirs, "}") + `,"backendDisabled":true}`
	if now := fieldsOf(t, WithConnectionOf(off, mine)); now["backendDisabled"] != nil || now["connectionSegment"] != string(ConnectionRemote) {
		t.Errorf("got %v", now)
	}
	// Neither does it turn the AI service on or off, or change which way the questions go. A device
	// without any preferences takes over that it is off.
	const theirOff, myOff = `{"aiDisabled":true,"aiProxyDisabled":true,"rememberAiKey":true}`, `{"aiDisabled":true}`
	for _, c := range []struct{ saved, own, want string }{
		{`{"theme":"dark"}`, myOff, `{"aiDisabled":true,"theme":"dark"}`},
		{theirOff, `{"theme":"dark"}`, `{}`},
		{theirOff, `{"aiProxyDisabled":true,"rememberAiKey":true}`, `{"aiProxyDisabled":true,"rememberAiKey":true}`},
		{theirOff, "", myOff},
		{`{"theme":"dark"}`, "", `{"theme":"dark"}`},
	} {
		if got := WithConnectionOf(c.saved, c.own); got != c.want {
			t.Errorf("%s on a device with %q gives %s, want %s", c.saved, c.own, got, c.want)
		}
	}
	for _, none := range []string{"", "{}", `{"theme":"dark"}`} {
		if got := WithConnectionOf(theirs, none); strings.Contains(got, "server") || !strings.Contains(got, string(ThemeLight)) {
			t.Errorf("a device without a server got %s", got)
		}
	}
	for _, unreadable := range []string{"", "{"} {
		if now := fieldsOf(t, WithConnectionOf(unreadable, mine)); now["serverToken"] != "my-code" || now["theme"] != nil {
			t.Errorf("%q gives %v", unreadable, now)
		}
		if got := WithConnectionOf(unreadable, ""); got != "" {
			t.Errorf("%q gives %q", unreadable, got)
		}
	}
}

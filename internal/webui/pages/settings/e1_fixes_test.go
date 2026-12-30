// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type spyBackup struct {
	settings.API
	backups atomic.Int32
}

func (s *spyBackup) Backup(ctx context.Context, passphrase string) (settings.File, error) {
	s.backups.Add(1)
	return s.API.Backup(ctx, passphrase)
}

func TestProtectedBackupRefusesPassphrase(t *testing.T) {
	for _, tc := range []struct{ name, pass, says string }{
		{"empty", "", "Enter a passphrase, or turn off protection."},
		{"whitespace", "   ", "Enter a passphrase, or turn off protection."},
		{"short", "four words", "Use 12 characters or more."},
		{"easy", "password1234", "This is easy to guess."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyBackup{API: page.WholeExample()}
			s := webuitest.New(t).Open(t, "/settings", "/settings?view=data&open=backup", page.Page(spy), page.Copy)
			s.WaitFor("backup form", has(s, "Save backup"))
			if tc.pass != "" {
				s.Fill("Passphrase", tc.pass)
				s.Fill("Type it again", tc.pass)
			}
			s.Press("button", "Save backup")
			s.WaitFor("the refusal", has(s, tc.says))
			if got := spy.backups.Load(); got != 0 {
				t.Fatalf("Backup called %d times with %q passphrase, want 0", got, tc.pass)
			}
		})
	}
}

type fakeCoverFields struct{ settings.API }

func (f fakeCoverFields) Fields(ctx context.Context) (settings.Fields, error) {
	out, err := f.API.Fields(ctx)
	out.Records = append(out.Records, "cover")
	return out, err
}

func TestCoverFieldLabelAndAppearanceActionLabels(t *testing.T) {
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=fields&open=new", page.Page(fakeCoverFields{API: page.WholeExample()}), page.Copy)
	s.WaitFor("field form", has(s, "Recurring bill cover"))
	if strings.Contains(s.Text(), "web.settings.record.cover") {
		t.Fatalf("raw key web.settings.record.cover leaked:\n%s", s.Text())
	}

	s, _ = open(t, "/settings?view=appearance")
	s.WaitFor("appearance rows", has(s, "Colours of pages and texts"))
	var labels []string
	for _, btn := range s.QueryAll("button") {
		if btn.Text() == "Change" {
			label, _ := btn.Attr("aria-label")
			labels = append(labels, label)
		}
	}
	if len(labels) < 2 {
		t.Fatalf("found %d Change buttons, want at least 2 (labels=%v)", len(labels), labels)
	}
	if labels[0] == "" || labels[1] == "" || labels[0] == labels[1] {
		t.Fatalf("Change button aria-labels must be distinct and non-empty, got %v", labels)
	}
}

func TestProtectedBackupShortPassphraseShowsTooShortBeforeMismatch(t *testing.T) {
	spy := &spyBackup{API: page.WholeExample()}
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=data&open=backup", page.Page(spy), page.Copy)
	s.WaitFor("backup form", has(s, "Save backup"))
	s.Fill("Passphrase", "short")
	s.Press("button", "Save backup")
	s.WaitFor("too short error", has(s, "Use 12 characters or more."))
	if strings.Contains(s.Text(), "The two are not the same.") {
		t.Fatalf("unexpected mismatch error when repeat is empty and passphrase is too short:\n%s", s.Text())
	}
	if got := spy.backups.Load(); got != 0 {
		t.Fatalf("Backup called %d times, want 0", got)
	}
}

// SPDX-License-Identifier: MIT

package device_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A workspace that was removed keeps its members and what they may do: bringing it back takes the same as
// replacing it. Where nothing is kept of it, it is new.
func TestARemovedWorkspaceComesBackAsItWas(t *testing.T) {
	now, other := []domain.Member{ana, ben}, []domain.Member{person("ana", domain.RoleAdmin), person("ben", domain.RoleOwner)}
	for name, c := range map[string]struct {
		person string
		after  []domain.Member
		forget bool // the copy that removing left is deleted
		damage bool // or it cannot be read
		want   bool
	}{
		"an editor with other roles":   {person: "ben", after: other},
		"an editor with the same":      {person: "ben", after: now, want: true},
		"an owner with other roles":    {person: "ana", after: other, want: true},
		"nothing is kept":              {person: "ben", after: other, forget: true, want: true},
		"what is kept is not readable": {person: "ben", after: other, damage: true, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			ctx := t.Context()
			area := f.usedBy(t, c.person, lived("after", c.after...), lived("copy"))
			ok(t, area.AddBook(ctx, "boat", "Boat"))
			file := must(t, with(area.Backup, ""))
			ok(t, area.OpenBook(ctx, "default"))
			ok(t, f.app.Store().Load(lived("now", now...)))
			ok(t, area.OpenBook(ctx, "boat"))
			kept := must(t, with(area.RemoveBook, "default"))
			if c.forget {
				ok(t, area.RemoveCopy(ctx, kept.ID))
				f.drawer.values["cashflux:checkpoints"] = ""
			}
			if c.damage {
				f.drawer.values["cashflux:checkpoint-data:"+kept.ID] = "{"
				f.drawer.values["cashflux:checkpoint-data:copy"] = ""
			}
			before := fmt.Sprint(f.drawer.values)
			in := f.read(t, file.Data, "")
			if in.NeedsOwner != !c.want {
				t.Errorf("Read NeedsOwner=%v, want %v", in.NeedsOwner, !c.want)
			}
			err := failed(area.Accept(ctx, in.ID))
			if c.want {
				ok(t, err)
				if got := f.names(t); got != "Boat, Household" {
					t.Errorf("got %s", got)
				}
				return
			}
			refused(t, err, ": "+settings.ProblemFileMembers)
			if fmt.Sprint(f.drawer.values) != before || f.names(t) != "Boat" {
				t.Error("something was brought back")
			}
		})
	}
}

// An older copy of a removed workspace is judged by its newest one.
func TestGoingBackToAnOlderCopyOfARemovedWorkspace(t *testing.T) {
	for who, want := range map[string]bool{"ben": false, "ana": true} {
		f := home(t)
		ctx := t.Context()
		area := f.usedBy(t, who, lived("now", ana, ben), lived("copy"))
		raw, err := store.Export(lived("older", person("ana", domain.RoleAdmin), person("ben", domain.RoleOwner)))
		ok(t, err)
		f.drawer.values["cashflux:checkpoints"] = `[{"id":"older","workspace":"default","workspaceName":"Household","at":"2026-01-02T03:04:05Z","label":"Import","size":2}]`
		f.drawer.values["cashflux:checkpoint-data:older"] = string(raw)
		ok(t, area.AddBook(ctx, "boat", "Boat"))
		kept := must(t, with(area.RemoveBook, "default"))
		if err := failed(area.GoBack(ctx, "older")); want {
			ok(t, err)
			continue
		} else {
			refused(t, err, ": "+settings.ProblemCopyMembers)
		}
		must(t, with(area.GoBack, kept.ID))
		if got := f.names(t); got != "Boat, Household" {
			t.Errorf("the newest copy brings back %s", got)
		}
	}
}

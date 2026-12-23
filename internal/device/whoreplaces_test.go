// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

func person(id string, role domain.MemberRole) domain.Member {
	return domain.Member{ID: id, Name: id, Role: role}
}

var (
	ana = person("ana", domain.RoleOwner)
	ben = person("ben", domain.RoleAdmin)
	mia = person("mia", domain.RoleViewer)
)

// lived is a household with these members and one account.
func lived(name string, members ...domain.Member) store.Dataset {
	ds := store.EmptyDataset()
	ds.Members, ds.Accounts = members, []domain.Account{account(name)}
	return ds
}

// usedBy opens a household on f, with a copy of another one that can be gone back to, and returns the
// settings as the app has them while this person uses it.
func (f *fixture) usedBy(t *testing.T, personID string, now, copied store.Dataset) settings.API {
	t.Helper()
	ok(t, f.app.Store().Load(now))
	raw, err := store.Export(copied)
	ok(t, err)
	f.drawer.values["cashflux:checkpoints"] = `[{"id":"copy","at":"2026-01-02T03:04:05Z","label":"Import","size":2}]`
	f.drawer.values["cashflux:checkpoint-data:copy"] = string(raw)
	using := new(household.Memory)
	ok(t, using.Choose(personID))
	host, err := apphost.New(f.app, apphost.Options{Settings: f.Device, Device: using})
	ok(t, err)
	return host.Settings
}

// An editor may put another household in place as long as that leaves the members and what they may do as
// they are. Otherwise it takes an owner, and nothing is replaced or kept before.
func TestWhoMayReplaceAHousehold(t *testing.T) {
	now := []domain.Member{ana, ben, mia}
	renamed := ben
	renamed.Name, renamed.Color = "Benjamin", "#2e8b57"
	for name, c := range map[string]struct {
		person     string
		now, after []domain.Member
		refused    bool
		forbidden  bool
	}{
		"the same members":             {person: "ben", now: now, after: now},
		"another name":                 {person: "ben", now: now, after: []domain.Member{ana, renamed, mia}},
		"an editor who would be owner": {person: "ben", now: now, after: []domain.Member{ana, person("ben", domain.RoleOwner), mia}, refused: true},
		"without the owner":            {person: "ben", now: now, after: []domain.Member{ben, mia}, refused: true},
		"from before somebody joined":  {person: "ben", now: now, after: []domain.Member{ana, ben}, refused: true},
		"without members":              {person: "ben", now: now, refused: true},
		"into one without members":     {person: "ben", after: now},
		"into one without an owner":    {person: "ben", now: []domain.Member{ben, person("carl", domain.RoleAdmin)}, after: now},
		"an owner":                     {person: "ana", now: now, after: []domain.Member{ben}},
		"somebody who looks":           {person: "mia", now: now, after: now, forbidden: true},
	} {
		for way, replace := range map[string]func(*testing.T, *fixture, settings.API) error{
			settings.ProblemFileMembers: func(t *testing.T, f *fixture, area settings.API) error {
				in, err := area.Read(t.Context(), "file", []byte(f.drawer.values["cashflux:checkpoint-data:copy"]), "")
				ok(t, err)
				if in.NeedsOwner != c.refused {
					t.Errorf("Read NeedsOwner=%v, want %v", in.NeedsOwner, c.refused)
				}
				return failed(area.Accept(t.Context(), in.ID))
			},
			settings.ProblemCopyMembers: func(t *testing.T, _ *fixture, area settings.API) error {
				return failed(area.GoBack(t.Context(), "copy"))
			},
		} {
			t.Run(name+"/"+way, func(t *testing.T) {
				f := home(t)
				area := f.usedBy(t, c.person, lived("now", c.now...), lived("after", c.after...))
				before, want := fmt.Sprint(f.drawer.values), "now"
				switch err := replace(t, f, area); {
				case c.refused:
					refused(t, err, ": "+way)
				case c.forbidden:
					if !errors.Is(err, kernel.ErrForbidden) {
						t.Errorf("got %v", err)
					}
				default:
					ok(t, err)
					want = "after"
				}
				if got := f.accounts(); got != want || want == "now" && fmt.Sprint(f.drawer.values) != before {
					t.Errorf("the household has %s, want %s, or a copy was kept", got, want)
				}
			})
		}
	}
}

// The sample replaces everybody, so where somebody is an owner it takes one.
func TestWhoMayStartTheSample(t *testing.T) {
	for name, c := range map[string]struct {
		person  string
		now     []domain.Member
		refused bool
	}{
		"an editor":        {person: "ben", now: []domain.Member{ana, ben}, refused: true},
		"an owner":         {person: "ana", now: []domain.Member{ana, ben}},
		"nobody is there":  {},
		"nobody owns it":   {person: "ben", now: []domain.Member{ben, person("carl", domain.RoleAdmin)}},
		"one person alone": {person: "", now: []domain.Member{ana}},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			area := f.usedBy(t, c.person, lived("now", c.now...), lived("copy"))
			before := fmt.Sprint(f.drawer.values)
			err := failed(area.StartSample(t.Context()))
			if !c.refused {
				ok(t, err)
				return
			}
			refused(t, err, ": "+settings.ProblemSampleMembers)
			if f.accounts() != "now" || fmt.Sprint(f.drawer.values) != before {
				t.Error("something was replaced or kept")
			}
		})
	}
}

// A workspace that is not open is judged by its own members, whoever may do what in the open one.
func TestAClosedWorkspaceIsJudgedByItsMembers(t *testing.T) {
	for who, want := range map[string]string{"ben": settings.ProblemFileMembers, "mia": "", "ana": "accepted"} {
		t.Run(who, func(t *testing.T) {
			f := home(t)
			ctx := t.Context()
			area := f.usedBy(t, who, lived("after", person("ben", domain.RoleOwner), person("carl", domain.RoleAdmin)), lived("copy"))
			ok(t, area.AddBook(ctx, "boat", "Boat"))
			file := must(t, with(area.Backup, ""))
			ok(t, area.OpenBook(ctx, "default"))
			ok(t, f.app.Store().Load(lived("now", ana, ben, mia)))
			ok(t, area.OpenBook(ctx, "boat")) // changing between workspaces is open to everybody
			before := fmt.Sprint(f.drawer.values)
			in := must(t, func(ctx context.Context) (settings.Incoming, error) { return area.Read(ctx, "file", file.Data, "") })
			if wantNeed := want == settings.ProblemFileMembers; in.NeedsOwner != wantNeed {
				t.Errorf("Read NeedsOwner=%v, want %v", in.NeedsOwner, wantNeed)
			}
			err := failed(area.Accept(ctx, in.ID))
			switch want {
			case "accepted":
				ok(t, err)
				return
			case "":
				if !errors.Is(err, kernel.ErrForbidden) {
					t.Errorf("got %v", err)
				}
			default:
				refused(t, err, ": "+want)
			}
			if fmt.Sprint(f.drawer.values) != before {
				t.Error("something was replaced or kept")
			}
		})
	}
}

// What arrives from another window is what somebody there was allowed to do.
func TestAnotherWindowIsNotAskedAgain(t *testing.T) {
	f := home(t)
	f.usedBy(t, "mia", lived("now", ana, mia), lived("copy"))
	for i, next := range []store.Dataset{lived("now", ana, mia), lived("after", mia)} {
		raw, err := store.Export(next)
		ok(t, err)
		if i == 0 {
			ok(t, f.Enter(t.Context(), raw))
			continue
		}
		ok(t, failed(f.Follow(t.Context(), raw)))
	}
	if f.accounts() != "after" || len(f.app.Members()) != 1 {
		t.Errorf("got %s", f.accounts())
	}
}

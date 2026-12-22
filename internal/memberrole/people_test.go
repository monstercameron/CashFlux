// SPDX-License-Identifier: MIT

package memberrole

import (
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestOrderAndDefault(t *testing.T) {
	people := []domain.Member{{ID: "c", Order: 2}, {ID: "b"}, {ID: "a", Order: 1}, {ID: "z"}}
	got := ""
	for _, m := range Ordered(people) {
		got += m.ID
	}
	if got != "bzac" || people[0].ID != "c" {
		t.Errorf("order %s, and the list itself starts with %s", got, people[0].ID)
	}
	if id := Default(people); id != "b" {
		t.Errorf("nobody marked: %s", id)
	}
	people[0].IsDefault = true
	if id := Default(people); id != "c" {
		t.Errorf("marked: %s", id)
	}
	if id := Default(nil); id != "" {
		t.Errorf("nobody there: %s", id)
	}
}

func TestRoles(t *testing.T) {
	type roles = map[string]domain.MemberRole
	for name, test := range map[string]struct {
		people []domain.Member
		want   roles
	}{
		"nobody":              {nil, roles{}},
		"without roles":       {[]domain.Member{{ID: "a"}, {ID: "b", IsDefault: true}}, roles{"a": domain.RoleAdmin, "b": domain.RoleOwner}},
		"a role nobody knows": {[]domain.Member{{ID: "a", Role: domain.RoleOwner}, {ID: "b", Role: "king"}}, roles{"a": domain.RoleOwner, "b": domain.RoleViewer}},
		"nobody is an owner":  {[]domain.Member{{ID: "a", Role: domain.RoleViewer}, {ID: "b", Role: domain.RoleAdmin}}, roles{"a": domain.RoleOwner, "b": domain.RoleAdmin}},
	} {
		if got := Roles(test.people); !maps.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}

func TestActing(t *testing.T) {
	three := []domain.Member{{ID: "ana", Role: domain.RoleOwner}, {ID: "ben", Role: domain.RoleAdmin}, {ID: "cleo", Role: domain.RoleViewer}}
	for _, test := range []struct {
		name   string
		people []domain.Member
		chosen string
		pin    string
		id     string
		role   domain.MemberRole
	}{
		{"nobody there", nil, "gone", "", "", domain.RoleOwner},
		{"the only person", three[:1], "", "ana", "ana", domain.RoleOwner},
		{"chosen", three, "cleo", "", "cleo", domain.RoleViewer},
		{"nobody chosen", three, "", "", "", domain.RoleOwner},
		{"nobody chosen, and an owner has a PIN", three, "", "ana", "", domain.RoleViewer},
		{"nobody chosen, and somebody else has a PIN", three, "", "ben", "", domain.RoleOwner},
		{"the person who was chosen has left", three, "dan", "ana", "", domain.RoleViewer},
	} {
		id, role := Acting(test.people, test.chosen, func(id string) bool { return id == test.pin })
		if id != test.id || role != test.role {
			t.Errorf("%s: got %q %s, want %q %s", test.name, id, role, test.id, test.role)
		}
	}
}

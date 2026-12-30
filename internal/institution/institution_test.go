// SPDX-License-Identifier: MIT

package institution

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestNormalizeColor(t *testing.T) {
	cases := []struct {
		name, in, want string
		wantErr        error
	}{
		{"blank stays blank", "   ", "", nil},
		{"valid hex is trimmed", " #1A2b3C ", "#1A2b3C", nil},
		{"short hex", "#fff", "#fff", nil},
		{"named colour rejected", "red", "", ErrInvalidColor},
		{"style injection rejected", "#fff;}x{", "", ErrInvalidColor},
		{"bad digit rejected", "#12g", "", ErrInvalidColor},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeColor(tc.in)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("NormalizeColor(%q) = %q, %v; want %q, %v", tc.in, got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestSortByNameIgnoresCase(t *testing.T) {
	insts := []domain.Institution{{ID: "1", Name: "zions"}, {ID: "2", Name: "Ally"}, {ID: "3", Name: " bmo "}}
	SortByName(insts)
	var ids []string
	for _, in := range insts {
		ids = append(ids, in.ID)
	}
	if want := []string{"2", "3", "1"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("SortByName order = %v, want %v", ids, want)
	}
}

func TestSortByNameKeepsBlankNamesLastWhateverThePlaceholder(t *testing.T) {
	insts := []domain.Institution{{ID: "blank1", Name: "  "}, {ID: "z", Name: "Zions"}, {ID: "blank2"}, {ID: "a", Name: "ally"}}
	SortByName(insts)
	var ids []string
	for _, in := range insts {
		ids = append(ids, in.ID)
	}
	if want := []string{"a", "z", "blank1", "blank2"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("SortByName order = %v, want %v", ids, want)
	}
}

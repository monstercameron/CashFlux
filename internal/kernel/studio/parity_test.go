// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// oldFigures reproduces service.Figures prior to 9ac5bcec4 (calling m.row before search filtering).
func oldFigures(ctx context.Context, s service, search string) (Figures, error) {
	out, err := ask(ctx, s, "", func(m *moment) (Figures, error) {
		found := map[Subject][]FigureRow{}
		words := strings.Fields(strings.ToLower(search))
		for _, name := range m.byTitle() {
			row, err := m.row(name)
			if err != nil {
				return Figures{}, err
			}
			all := strings.ToLower(row.Title.text() + "\n" + row.About.text() + "\n" + name)
			if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(all, word) }) {
				continue
			}
			subject := Yours
			if !row.Own {
				subject = Subject(m.builtIn[name].Subject)
			}
			found[subject] = append(found[subject], row)
		}
		out := Figures{Own: len(m.own)}
		for _, subject := range subjects {
			if len(found[subject]) > 0 {
				out.Groups = append(out.Groups, FigureGroup{Subject: subject, Figures: found[subject]})
			}
		}
		return out, nil
	})
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

// TestStudioFiguresParityMatchesOriginal compares oldFigures and service.Figures across empty,
// matching, multi-word, case-insensitive, and non-matching searches on households with valid and
// broken own figures (including an own figure sharing a built-in name), plus a failing Workflows read.
func TestStudioFiguresParityMatchesOriginal(t *testing.T) {
	searches := []string{"", "income", "NET WORTH", "own alpha", "broken", "does_not_exist_xyz", "kept"}
	for seed := range uint64(5) {
		rng := rand.New(rand.NewPCG(409+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		mols := []domain.Molecule{
			{Name: "alpha", Title: "Own Alpha", Formula: "income - expense", Doc: "Custom summary"},
			{Name: "broken_fig", Title: "Broken Figure", Formula: "1 / 0 + unknown_sym", Doc: "Always fails"},
			{Name: "income", Title: "Custom Income Override", Formula: "income * 2", Doc: "Shadows built-in"},
		}
		if rng.IntN(2) == 0 {
			mols = append(mols, domain.Molecule{Name: fmt.Sprintf("kept_%d", seed), Title: "Kept Extra", Formula: "net_worth", Doc: "Extra"})
		}
		kerneltest.Seed(t, f, kernel.Molecules, mols...)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "a1", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		)
		svc := service{k: f.Kernel}
		for _, search := range searches {
			got, gotErr := svc.Figures(t.Context(), search)
			want, wantErr := oldFigures(t.Context(), svc, search)
			if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
				t.Fatalf("seed %d search %q: err got=%v want=%v", seed, search, gotErr, wantErr)
			}
			if gotErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d search %q: Figures mismatch\ngot:  %+v\nwant: %+v", seed, search, got, want)
			}
		}
	}

	// Verify that a read error in kernel.Workflows (inside m.uses()) is still returned even when
	// the search matches zero figures.
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, kernel.Workflows.Table(), "bad", "not-a-workflow-object")
	svc := service{k: f.Kernel}
	for _, search := range []string{"", "income", "zzz_no_match_zzz"} {
		_, gotErr := svc.Figures(t.Context(), search)
		_, refErr := oldFigures(t.Context(), svc, search)
		if (gotErr == nil) != (refErr == nil) || (gotErr != nil && gotErr.Error() != refErr.Error()) {
			t.Fatalf("error case search %q: gotErr=%v wantErr=%v", search, gotErr, refErr)
		}
		if gotErr == nil {
			t.Fatalf("error case search %q: expected workflows decode error, got nil", search)
		}
	}
}

// SPDX-License-Identifier: MIT

package jev_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/jev"
)

// model answers every question about a line with what says returns for its text.
func model(t *testing.T, says func(text string) (category string, sure, clear float64)) (jev.Client, *[]string) {
	t.Helper()
	bodies := new([]string)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/models" {
			_, _ = io.WriteString(w, "{}")
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(raw))
		var asked struct {
			Questions map[string]struct {
				Type         string
				Instructions map[string]string
			}
		}
		if err := json.Unmarshal(raw, &asked); err != nil {
			t.Error(err)
		}
		answers := map[string]any{}
		for id, q := range asked.Questions {
			category, sure, clear := says(q.Instructions["bank_text"])
			if q.Type == "noul" {
				answers[id] = map[string]any{"noul": clear}
				continue
			}
			answers[id] = map[string]any{"choice": category, "probabilities": map[string]float64{category: sure}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": 100}})
	}))
	t.Cleanup(s.Close)
	return jev.Client{Address: s.URL}, bodies
}

var categories = []string{"Dining", " Gas ", "Other", "Other", ""}

func TestOnlyWhatIsSureIsUsed(t *testing.T) {
	c, bodies := model(t, func(text string) (string, float64, float64) {
		switch text {
		case "STARBUCKS":
			return "Dining", 0.99, 0.95
		case "SHELL":
			return "Gas", jev.Sure, jev.Clear
		case "CHECK 1043":
			return "Other", 0.97, 0.03 // sure of an answer that the text does not give
		}
		return "Other", 0.6, 0.9
	})
	found, err := c.Categories(t.Context(), "right", []string{"STARBUCKS", "CHECK 1043", "SHELL", "WHO KNOWS"}, categories)
	if err != nil || fmt.Sprint(found) != "{map[0:Dining 2:Gas] 100}" {
		t.Errorf("found %v, %v", found, err)
	}
	if len(*bodies) != 1 || strings.Count((*bodies)[0], `"Other":null`) != 4 || !strings.Contains((*bodies)[0], jev.Model) {
		t.Errorf("asked %q", *bodies)
	}
}

func TestManyLines(t *testing.T) {
	c, bodies := model(t, func(string) (string, float64, float64) { return "Dining", 1, 1 })
	lines := make([]string, 500)
	for i := range lines {
		lines[i] = fmt.Sprintf("SHOP %d", i)
	}
	found, err := c.Categories(t.Context(), "right", lines, categories)
	if err != nil || len(found.Categories) != 500 || found.Tokens != int64(100*len(*bodies)) || len(*bodies) < 2 {
		t.Errorf("%d found in %d requests, %d tokens, %v", len(found.Categories), len(*bodies), found.Tokens, err)
	}
	for _, body := range *bodies {
		if len(body) > 64_000 {
			t.Errorf("a request has %d bytes", len(body))
		}
	}
	parts, err := jev.Parts(lines, categories)
	if err != nil {
		t.Fatal(err)
	}
	if most, err := jev.AtMost(parts); err != nil || most <= found.Tokens*42 || most > 20_000_000 { // two cents
		t.Errorf("at most %d, %v", most, err)
	}
}

func TestNothingToAsk(t *testing.T) {
	c, bodies := model(t, nil)
	for _, lines := range [][]string{nil, {}} {
		if found, err := c.Categories(t.Context(), "right", lines, categories); err != nil || len(found.Categories) != 0 {
			t.Errorf("got %v, %v", found, err)
		}
	}
	if found, err := c.Categories(t.Context(), "right", []string{"a"}, nil); err != nil || len(found.Categories) != 0 || len(*bodies) != 0 {
		t.Errorf("got %v, %v", found, err)
	}
	many := make([]string, jev.MostCategories+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	if _, err := c.Categories(t.Context(), "right", []string{"a"}, many); !errors.Is(err, jev.ErrTooMany) {
		t.Errorf("got %v", err)
	}
}

func TestWhyThereIsNoAnswer(t *testing.T) {
	right, _ := model(t, nil)
	if err := right.Try(t.Context(), "right"); err != nil {
		t.Error(err)
	}
	if err := right.Try(t.Context(), "wrong"); !errors.Is(err, jev.ErrKey) {
		t.Errorf("got %v", err)
	}
	for status, want := range map[int]error{401: jev.ErrKey, 402: jev.ErrCredit, 403: jev.ErrKey, 404: jev.ErrNoServer, 405: jev.ErrNoServer, 422: jev.ErrAnswer, 429: jev.ErrBusy, 502: jev.ErrOffline, 529: jev.ErrBusy} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := jev.Client{Address: s.URL}.Categories(t.Context(), "right", []string{"a"}, categories)
		if s.Close(); !errors.Is(err, want) {
			t.Errorf("%d: got %v", status, err)
		}
	}
	if err := (jev.Client{Address: "http://127.0.0.1:1"}).Try(t.Context(), "right"); !errors.Is(err, jev.ErrOffline) {
		t.Errorf("got %v", err)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }))
	defer page.Close()
	if err := (jev.Client{Address: page.URL}).Try(t.Context(), "right"); !errors.Is(err, jev.ErrNoServer) {
		t.Errorf("got %v", err)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := right.Try(stopped, "right"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestAnAnswerToSomethingElse(t *testing.T) {
	c, _ := model(t, func(string) (string, float64, float64) { return "Yachts", 1, 1 })
	if found, err := c.Categories(t.Context(), "right", []string{"a"}, categories); !errors.Is(err, jev.ErrAnswer) || found.Tokens != 100 {
		t.Errorf("got %v, %v", found, err)
	}
	for _, said := range []string{"<html>", "{}", `{"answers":{"which0":{"choice":"Dining"}}}`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, said) }))
		_, err := jev.Client{Address: s.URL}.Categories(t.Context(), "right", []string{"a"}, categories)
		if s.Close(); !errors.Is(err, jev.ErrAnswer) {
			t.Errorf("%s: got %v", said, err)
		}
	}
}

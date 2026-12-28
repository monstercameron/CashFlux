// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

const strangeWords = "Date,Description,Direction,Amount,State\n2026-07-04,Corner Market,Zig,42.10,Completed\n2026-07-05,Payday,Zag,900.00,Completed\n2026-07-06,Hotel,Zig,90.00,Declined\n"

// Each word that the app does not know has a question of its own. The review says what comes in and goes out,
// and what the bank called off is left out with the bank's word until a person adds it all the same.
func TestTheReviewShowsTheDirectionOfMoney(t *testing.T) {
	f := household(t)
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", strangeWords)
	s.Press("button", "Read this text")
	shows(s, "What does “Zig” mean?", "What does “Zag” mean?", "It can be both")
	hides(s, "How are purchases written")
	area := documents.New(f.Kernel)
	id := onlyImport(t, area)
	if _, err := area.Answer(t.Context(), id, documents.QuestionWord, "in:zag"); err != nil {
		t.Fatal(err)
	}
	shows(s, "That is $900 in and $0 out.")
	s.Press("button", "Money out") // for the first word
	shows(s, "That is $900 in and $42.10 out.", "Your bank says: Declined")
	s.Press("button", "Add it anyway: Hotel")
	shows(s, "That is $900 in and $132.10 out.")
	s.Press("button", "Add 3 transactions")
	shows(s, "3 transactions added")
	sum := int64(0)
	for _, x := range kerneltest.All(t, f.Fixture, kernel.Transactions) {
		if x.ID != "typed" {
			sum += x.Amount.Amount
		}
	}
	if sum != 767_90 {
		t.Errorf("the account changed by %d, want 76790", sum)
	}
}

// A question that was answered stays with its answer while others are open. The next one took its place, right under
// the finger, and the second tap of a double one said how purchases are written.
func TestAnAnsweredQuestionStaysWhereItIs(t *testing.T) {
	f := household(t)
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", strangeWords)
	s.Press("button", "Read this text")
	shows(s, "What does “Zig” mean?", "What does “Zag” mean?")
	s.Press("button", "Money out") // for the first word
	s.WaitFor("the answer", func() bool { return len(s.QueryAll("[data-asks]")) == 1 })
	shows(s, "What does “Zig” mean?", "What does “Zag” mean?")
	if at := s.Text(); strings.Index(at, "“Zig”") > strings.Index(at, "“Zag”") {
		t.Error("the question that was answered moved")
	}
	pressed := 0
	for _, option := range s.QueryAll(`#questions button[aria-pressed="true"]`) {
		if option.Text() == "Money out" {
			pressed++
		}
	}
	if pressed != 1 {
		t.Errorf("%d answers are marked, want the one that was given", pressed)
	}
}

func onlyImport(t *testing.T, area documents.API) string {
	t.Helper()
	list, err := area.Page(t.Context(), documents.View{})
	if err != nil || len(list.Open) != 1 {
		t.Fatalf("%d imports are open, %v", len(list.Open), err)
	}
	return list.Open[0].ID
}

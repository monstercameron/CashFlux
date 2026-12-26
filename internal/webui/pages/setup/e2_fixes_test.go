// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package setup

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestSampleOnlyNowDoesNotRepeatUndoHint(t *testing.T) {
	got := Copy.Messages["web.setup.sample.gone.onlyNow"]
	if strings.Contains(got, "You can only undo it from this message.") {
		t.Fatalf("web.setup.sample.gone.onlyNow duplicates design/run.go notice: %q", got)
	}
}

func TestBillRejectsPastDueDate(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.currency, e.fixed = "USD", true
	s := open(t, app, e, "/setup?view=bills")
	s.WaitFor("bill form", has(s, "When is it due next?"))
	s.Fill("What is it?", "Rent")
	s.Fill("How much is it?", "1400")
	s.Fill("When is it due next?", "2020-01-01")
	s.Press("button", "Add bill")
	s.WaitFor("past due error", has(s, "Choose today or a coming date."))
	if len(e.bills) != 0 {
		t.Fatalf("past-dated bill was added: %+v", e.bills)
	}
}

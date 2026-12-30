// SPDX-License-Identifier: MIT

package csvsafe

import "testing"

// A spreadsheet knows the letters of a file by the mark at its beginning.
func TestFileSaysWhichLettersItHas(t *testing.T) {
	got, err := File([][]string{{"Categoría", "Importe"}, {"Café, té", "-4.50"}})
	if want := "\xef\xbb\xbfCategoría,Importe\n\"Café, té\",-4.50\n"; err != nil || string(got) != want {
		t.Errorf("%q, %v, want %q", got, err, want)
	}
}

func TestGuardAndRestore(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "equals", in: `=HYPERLINK("https://attacker.invalid","open")`, want: `'=HYPERLINK("https://attacker.invalid","open")`},
		{name: "plus", in: "+1+1", want: "'+1+1"},
		{name: "minus", in: "-1+1", want: "'-1+1"},
		{name: "at", in: "@SUM(A1:A2)", want: "'@SUM(A1:A2)"},
		{name: "tab", in: "\t=1+1", want: "'\t=1+1"},
		{name: "carriage_return", in: "\r=1+1", want: "'\r=1+1"},
		{name: "existing_quote_formula", in: "'=ordinary", want: "''=ordinary"},
		{name: "existing_quote_text", in: "'ordinary", want: "''ordinary"},
		{name: "ordinary", in: "Coffee Shop", want: "Coffee Shop"},
		{name: "leading_space", in: " =1+1", want: " =1+1"},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Guard(tt.in)
			if got != tt.want {
				t.Fatalf("Guard(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if restored := Restore(got); restored != tt.in {
				t.Errorf("Restore(Guard(%q)) = %q", tt.in, restored)
			}
		})
	}
}

// A cell of a table is guarded like text, unless it is nothing but a number.
func TestCell(t *testing.T) {
	for _, number := range []string{"-4.50", "+4", "-1,300.25", "-$1,300", "+12%", "-1 300,25 €", "4.50", "Coffee Shop", ""} {
		if got := Cell(number); got != number {
			t.Errorf("Cell(%q) = %q, want it unchanged", number, got)
		}
	}
	for _, text := range []string{"=1+1", "=4", "+1+1", "-1-1", "-2*3", "-A1", "-1E5", "-", "+$", "-(1)", "@4", "\t4", "\r-4", "-4\t=1+1", "'4", `+cmd|' /C calc'!A0`} {
		if got := Cell(text); got != "'"+text {
			t.Errorf("Cell(%q) = %q, want it guarded", text, got)
		}
	}
}

func TestRestoreLeavesUnguardedTextAlone(t *testing.T) {
	for _, value := range []string{"' text", "plain text", ""} {
		if got := Restore(value); got != value {
			t.Errorf("Restore(%q) = %q, want unchanged", value, got)
		}
	}
}

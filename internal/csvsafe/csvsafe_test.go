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
		{name: "minus_decimal", in: "-45.25", want: "'-45.25"},
		{name: "at", in: "@SUM(A1:A2)", want: "'@SUM(A1:A2)"},
		{name: "tab", in: "\t=1+1", want: "'\t=1+1"},
		{name: "carriage_return", in: "\r=1+1", want: "'\r=1+1"},
		{name: "newline", in: "\n=1+1", want: "'\n=1+1"},
		{name: "existing_quote_formula", in: "'=ordinary", want: "''=ordinary"},
		{name: "existing_quote_text", in: "'ordinary", want: "''ordinary"},
		{name: "existing_quote_leading_space_formula", in: "' =1+1", want: "'' =1+1"},
		{name: "existing_quote_bom_formula", in: "'\ufeff=1+1", want: "''\ufeff=1+1"},
		{name: "existing_quote_multiline_formula", in: "'note\n=1+1", want: "''note\n=1+1"},
		{name: "ordinary", in: "Coffee Shop", want: "Coffee Shop"},
		{name: "leading_space", in: " =1+1", want: "' =1+1"},
		{name: "leading_spaces_plus", in: "   +1+1", want: "'   +1+1"},
		{name: "leading_space_tab", in: " \tfoo", want: "' \tfoo"},
		{name: "leading_space_cr", in: " \rfoo", want: "' \rfoo"},
		{name: "leading_space_lf", in: " \nfoo", want: "' \nfoo"},
		{name: "leading_control_equals", in: "\x00=1+1", want: "'\x00=1+1"},
		{name: "leading_bom_equals", in: "\ufeff=1+1", want: "'\ufeff=1+1"},
		{name: "leading_bom_space_at", in: "\ufeff @SUM(A1)", want: "'\ufeff @SUM(A1)"},
		{name: "leading_bom_tab", in: "\ufeff\tfoo", want: "'\ufeff\tfoo"},
		{name: "leading_bom_only", in: "\ufeff", want: "\ufeff"},
		{name: "leading_spaces_only", in: "   ", want: "   "},
		{name: "leading_nbsp_minus", in: "\u00a0-1+1", want: "'\u00a0-1+1"},
		{name: "multiline_lf_equals", in: "note\n=1+1", want: "'note\n=1+1"},
		{name: "multiline_cr_equals", in: "note\r=1+1", want: "'note\r=1+1"},
		{name: "multiline_crlf_space_plus", in: "note\r\n  +1+1", want: "'note\r\n  +1+1"},
		{name: "multiline_lf_tab_minus", in: "note\n\t-1+1", want: "'note\n\t-1+1"},
		{name: "multiline_lf_at", in: "note\n@SUM(A1:A2)", want: "'note\n@SUM(A1:A2)"},
		{name: "multiline_lf_bom_equals", in: "memo\n\ufeff=1+1", want: "'memo\n\ufeff=1+1"},
		{name: "multiline_crlf_nbsp_plus", in: "memo\r\n\u00a0+1+1", want: "'memo\r\n\u00a0+1+1"},
		{name: "multiline_lf_ctrl_minus", in: "memo\n\x00-1+1", want: "'memo\n\x00-1+1"},
		{name: "plain_multiline", in: "plain\ntext", want: "plain\ntext"},
		{name: "plain_multiline_tab", in: "plain\n\ttext", want: "plain\n\ttext"},
		{name: "plain_multiline_trailing_nl", in: "plain\n", want: "plain\n"},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Guard(tt.in)
			if got != tt.want {
				t.Fatalf("Guard(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if NeedsGuard(got) {
				t.Errorf("NeedsGuard(Guard(%q)) = true for %q", tt.in, got)
			}
			if restored := Restore(got); restored != tt.in {
				t.Errorf("Restore(Guard(%q)) = %q", tt.in, restored)
			}
		})
	}
}

// A cell of a table is guarded like text, unless it is nothing but a number.
func TestCell(t *testing.T) {
	for _, number := range []string{"-4.50", "+4", "-1,300.25", "-$1,300", "+$1,300", "+12%", "-1 300,25 €", "4.50", "Coffee Shop", "plain\ntext", ""} {
		if got := Cell(number); got != number {
			t.Errorf("Cell(%q) = %q, want it unchanged", number, got)
		}
	}
	for _, text := range []string{
		"=1+1", "=4", "+1+1", "-1-1", "-2*3", "-A1", "-1E5", "-", "+$", "-(1)",
		"@4", "\t4", "\r-4", "\n=1+1", "-4\t=1+1", "'4", `+cmd|' /C calc'!A0`,
		" =1+1", " -45.25", "\ufeff=1+1", "\x00=1+1", "note\n=1+1", "note\r=1+1", "note\r\n  +1+1", "memo\n\ufeff=1+1", "memo\r\n\u00a0+1+1", "-45.25\n=1+1", "' =1+1",
	} {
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

// SPDX-License-Identifier: MIT

package settings

import "testing"

func TestPassphraseProblem(t *testing.T) {
	for text, want := range map[string]string{
		"":                             ProblemPassphrase,
		"1234":                         ProblemPassphrase,
		"  correct ho  ":               ProblemPassphrase,
		"elevenchars":                  ProblemPassphrase,
		"aaaaaaaaaaaaaaa":              ProblemPassphraseEasy,
		"abababababababab":             ProblemPassphraseEasy,
		"blue7 blue7 blue7":            ProblemPassphraseEasy,
		"123456789012":                 ProblemPassphraseEasy,
		"098765432109":                 ProblemPassphraseEasy,
		"abcdefghijkl":                 ProblemPassphraseEasy,
		"QWERTYuiop12345":              ProblemPassphraseEasy,
		"password1234":                 ProblemPassphraseEasy,
		"PasswordPassword!":            ProblemPassphraseEasy,
		"cashflux2024":                 ProblemPassphraseEasy,
		"contraseña123":                ProblemPassphraseEasy,
		"1111222233334444":             ProblemPassphraseEasy,
		"correct horse battery":        "",
		"  correct horse  ":            "",
		"mi gato duerme al sol":        "",
		"ábaco y ñandú":                "",
		"wrX7-kd2Q-9mvb":               "",
		"482913750162":                 "",
		"密码是一个很长的句子吧呢":                 "",
		"my password is a blue kettle": "",
	} {
		if got := PassphraseProblem(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestPassphraseAndPasscodeProblemRejectInvisibleAndWeak(t *testing.T) {
	invisible := "\u200b\u200c\u200d\u200e\u200f\ufeff\u2060\u2061\u2062\u2063\u2064\u00ad"
	if got := PassphraseProblem(invisible); got != ProblemPassphrase {
		t.Errorf("PassphraseProblem(invisible) = %q, want %q", got, ProblemPassphrase)
	}
	if got := PassphraseProblem("a\u200bb\u200bc\u200bd\u200be\u200bf\u200b"); got != ProblemPassphrase {
		t.Errorf("PassphraseProblem(padded invisible) = %q, want %q", got, ProblemPassphrase)
	}

	for _, tc := range []struct {
		code    string
		forSync bool
		want    string
	}{
		{" \t \t", false, ProblemWeak},
		{"\u200b\u200c\u200b\u200c", false, ProblemWeak},
		{"éé", false, ProblemWeak},
		{"1234", false, ProblemWeak},
		{"0000", false, ProblemWeak},
		{"blue7", false, ""},
		{"blue7", true, ProblemPassphrase},
		{"correct horse battery", true, ""},
	} {
		got, args := PasscodeProblem(tc.code, tc.forSync)
		if got != tc.want {
			t.Errorf("PasscodeProblem(%q, %v) = (%q, %v), want %q", tc.code, tc.forSync, got, args, tc.want)
		}
		if tc.forSync && tc.want == ProblemPassphrase && (len(args) != 1 || args[0] != LeastPassphrase) {
			t.Errorf("PasscodeProblem(%q, true) args = %v, want [%d]", tc.code, args, LeastPassphrase)
		}
	}
}

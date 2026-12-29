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

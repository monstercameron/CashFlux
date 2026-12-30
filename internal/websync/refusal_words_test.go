// SPDX-License-Identifier: MIT

package websync

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The codes of a sign-in have no words of their own: a person reads those of the settings. Every code there is has
// to become one of these, or somebody reads "connection.problem.signedIn".
func TestEveryRefusalOfASignInHasWords(t *testing.T) {
	source, err := os.ReadFile("../kernel/connection/api.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := regexp.MustCompile(`"connection\.problem\.\w+"`).FindAllString(string(source), -1)
	if len(codes) < 17 {
		t.Fatalf("found only %v", codes)
	}
	never := map[string]string{
		connection.ProblemWindow: "only signing in with Google or GitHub opens a window, and the pages do not offer it",
		connection.ProblemLate:   "as the window",
		connection.ProblemSilent: "whoever asks knows what it is silent about, see signInWith and mapPasswordError",
	}
	for _, code := range codes {
		if code = strings.Trim(code, `"`); never[code] != "" {
			continue
		}
		refused := &kernel.InvalidError{Problems: []kernel.Problem{{Code: code}}}
		for _, err := range []error{mapConnectionError(refused, "address"), mapPasswordError(refused)} {
			if said := kerneltest.Sentences(t, err); len(said) != 1 || strings.HasPrefix(err.(*kernel.InvalidError).Problems[0].Code, "connection.") {
				t.Errorf("%s says %q", code, said)
			}
		}
	}
	silent := &kernel.InvalidError{Problems: []kernel.Problem{{Code: connection.ProblemSilent}}}
	kerneltest.Sentences(t, mapPasswordError(silent))
	// Nobody is asked for a name there.
	wrong := &kernel.InvalidError{Problems: []kernel.Problem{{Code: connection.ProblemRefused}}}
	if said := kerneltest.Sentences(t, mapPasswordError(wrong)); !slices.Equal(said, []string{"This is not the password you have now. Try again."}) {
		t.Errorf("a wrong old password says %q", said)
	}
}

// plainCipher closes nothing, so that what is sealed is as long as the name.
type plainCipher struct{}

func (plainCipher) Close(plain []byte, _ string) ([]byte, error) { return plain, nil }
func (plainCipher) Open(closed []byte, _ string) ([]byte, error) { return closed, nil }

// A household from a file can have a name that the server does not take. Whoever starts sync reads how long it may be.
func TestANameThatIsTooLongForTheServer(t *testing.T) {
	s := &Sync{o: Options{Cipher: plainCipher{}}, passcode: "code"}
	_, err := s.sealLabel(t.Context(), strings.Repeat("Home ", 1000), passcodeCipher{s: s})
	if said := kerneltest.Sentences(t, err); len(said) != 1 || said[0] != "This is too long. 100 characters is the most." {
		t.Errorf("got %v, which says %q", err, said)
	}
}

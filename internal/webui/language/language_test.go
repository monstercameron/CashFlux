// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package language

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

func TestWasmTagsMatchTextsDir(t *testing.T) {
	// Keep the release WASM tag list identical to the embedded texts/*.json files.
	src, err := os.ReadFile("language_wasm.go")
	if err != nil {
		t.Fatal(err)
	}
	want := Tags()
	for _, tag := range want {
		if !containsQuoted(string(src), tag) {
			t.Errorf("language_wasm.go does not list %q (texts dir has %v)", tag, want)
		}
	}
	if !slices.Contains(want, "es") {
		t.Errorf("expected es in %v", want)
	}
}

func containsQuoted(s, tag string) bool {
	q := `"` + tag + `"`
	for i := 0; i+len(q) <= len(s); i++ {
		if s[i:i+len(q)] == q {
			return true
		}
	}
	return false
}

func TestParseTextsMergesAndRejectsBadJSON(t *testing.T) {
	out := newTexts()
	if err := parseTexts("a.pages.json", []byte(`{"messages":{"k":"v"}}`), &out); err != nil {
		t.Fatal(err)
	}
	if err := parseTexts("a.kernel.json", []byte(`{"kernel":{"e":"m"}}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.Messages["k"] != "v" || out.Kernel["e"] != "m" {
		t.Fatalf("unexpected merged texts: %+v", out)
	}
	if err := parseTexts("bad.json", []byte(`{`), &out); err == nil {
		t.Error("accepted invalid JSON")
	}
}

// TestSpanishTextsAvoidForbiddenWords pins R7-5-2 and Spanish terminology consistency:
// "movimientos" instead of "transacciones", "recuadros" instead of "cuadros",
// "Copias y archivos" instead of "Copia de seguridad y archivos", and
// "Combinar los dos" instead of "Combinar ambos". A tile is a "recuadro", an alert an "aviso" and what
// something costs its "coste"; the name of the layout "Mosaico" and what the search also finds are free.
func TestSpanishTextsAvoidForbiddenWords(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	forbidden := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\btransacci(?:ón|on|ones)\b`),
		regexp.MustCompile(`(?i)\bcuadros?\b`),
		regexp.MustCompile(`(?i)\bcopia de seguridad y archivos\b`),
		regexp.MustCompile(`(?i)\bcombinar ambos\b`),
		regexp.MustCompile(`(?i)\bmosaicos?\b`),
		regexp.MustCompile(`(?i)\balertas?\b`),
		regexp.MustCompile(`(?i)\bcostos?\b`),
	}
	check := func(kind string, entries map[string]string) {
		for key, val := range entries {
			if strings.HasPrefix(key, "web.find.words.") || key == "web.menu.layout.tiles" {
				continue
			}
			for _, re := range forbidden {
				if hit := re.FindString(val); hit != "" {
					t.Errorf("es %s %q uses forbidden word %q: %q", kind, key, hit, val)
				}
			}
		}
	}
	check("messages", texts.Messages)
	check("kernel", texts.Kernel)
	for key, forms := range texts.Plurals {
		check("plurals."+key, forms)
	}
}

// TestSpanishFiguresLookLikeTheApp: the app writes 1,000 and 1,234.50 in every language and reads a point as
// the start of the decimals. "Escribe un tipo entre 0 % y 1.000 %" therefore asked for something that was
// read as 1. The percent sign stands after a space, as in all other Spanish texts.
func TestSpanishFiguresLookLikeTheApp(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	pointed, tight := regexp.MustCompile(`\d\.\d{3}`), regexp.MustCompile(`(?:\d|\}|%[ds]|%\.\df)%`)
	check := func(kind string, entries map[string]string) {
		for key, text := range entries {
			if pointed.MatchString(text) || tight.MatchString(text) {
				t.Errorf("es %s %q writes a figure as nowhere else: %q", kind, key, text)
			}
		}
	}
	check("messages", texts.Messages)
	check("kernel", texts.Kernel)
	for key, forms := range texts.Plurals {
		check("plurals."+key, forms)
	}
}

// TestAGoalIsAMeta: a goal is a "meta" on every page. Two refusals of an Undo called it "objetivo", which is
// what the target of a goal, a budget or an investment is called.
func TestAGoalIsAMeta(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	for _, key := range []string{"activity.rule.goal-arithmetic", "activity.rule.reserved"} {
		if text := texts.Kernel[key]; !regexp.MustCompile(`(?i)\b(la|una) meta\b`).MatchString(text) {
			t.Errorf("%s does not call the goal a meta: %q", key, text)
		}
	}
}

// TestSpanishSaysOneAsOne: a Spanish verb and adjective change with a number where the English ones do not, so
// these sentences have two forms. "1 atrasados, 2 abiertos" stood on Home, "1 de tus 5 archivos no se pueden
// abrir" in Artifacts and "1 tuyos" in the history.
func TestSpanishSaysOneAsOne(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	for key, one := range map[string]string{
		"web.dashboard.todo.late":   "{late} atrasado, {open} por hacer.",
		"web.artifacts.answer.some": "{broken} no se puede abrir en este dispositivo.",
		"web.activity.strip.mine":   "{count} tuyo",
	} {
		if forms := texts.Plurals[key]; forms["one"] != one || forms["other"] == one {
			t.Errorf("%s: %q", key, forms)
		}
	}
}

// TestSpanishFitsAroundWhatIsPutIn: a title and an amount that are put into a sentence have to fit there. It read
// "Acciones de De Nómina a Ahorros", "Añadir tipo de cambio Viaje" and "hasta los siguientes 1,00".
func TestSpanishFitsAroundWhatIsPutIn(t *testing.T) {
	texts, err := Read("es")
	if err != nil {
		t.Fatalf("Read(es): %v", err)
	}
	say := strings.NewReplacer("{name}", "De Nómina a Ahorros", "{act}", "Añadir tipo de cambio", "{step}", "$1.00")
	for key, want := range map[string]string{
		"web.row.actions":                 "Acciones: De Nómina a Ahorros",
		"web.studio.for":                  "Añadir tipo de cambio: De Nómina a Ahorros",
		"web.studio.flow.do.roundUp.open": "Redondear los pagos hasta el siguiente múltiplo de $1.00 y mover la diferencia",
	} {
		if got := say.Replace(texts.Messages[key]); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

// A debt has two answers, and the refused one points at the other. The Spanish text named one of them, "the balance the
// account shows now", which is not what the English one said.
func TestARefusedAnswerPointsAtTheOther(t *testing.T) {
	es, err := Read("es")
	if err != nil {
		t.Fatal(err)
	}
	const key = "accounts.problem.debtChecked"
	if en := kerneltext.Say(key); !strings.HasSuffix(en, "Choose the other answer.") {
		t.Errorf("English says %q", en)
	}
	if got := es.Kernel[key]; !strings.HasSuffix(got, "Elige la otra respuesta.") {
		t.Errorf("Spanish says %q", got)
	}
}

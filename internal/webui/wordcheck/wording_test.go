// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wordcheck

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// saying is a place in the source where a text is said with values.
type saying struct {
	node   ast.Node
	key    ast.Expr
	values value
	plural bool
	// loose is a saying that need not be about this app: other packages have texts of their own.
	loose bool
}

// offer is what a saying gives in one chain of calls: one of the keys, with one of the lists of values.
type offer struct {
	where string
	keys  []string
	// guessed are those of keys that only a run knows in full.
	guessed bool
	built   bool // the key is put together or chosen, so that not every key has to go with every list
	lists   [][]string
	loose   bool
}

// offers looks at a saying in every chain of calls that leads to it. describe says what matters of a value.
func (s *source) offers(all []saying, words map[string]bool, describe func(arg) []string) []offer {
	var out []offer
	for _, said := range all {
		in := &frame{}
		said.values.in = in
		s.inEveryCall(in, func() {
			keys := s.texts(said.key, in, 0)
			lists, known := s.lists(said.values, 0)
			o := offer{where: s.at(s.from(said.node)), built: len(keys) > 1, loose: said.loose}
			for _, list := range lists {
				described := []string{}
				for _, a := range list {
					described = append(described, describe(a)...)
				}
				o.lists = append(o.lists, described)
			}
			if s.asked != nil || slices.ContainsFunc(keys, func(key string) bool { return strings.HasPrefix(key, anything) }) {
				return // nobody can say which text it is
			}
			if strings.Contains(o.where, "/pages/specimen/") {
				return // that page is only for its makers
			}
			if !known || s.filledLater(said.node) {
				o.lists = nil
			}
			for _, key := range keys {
				if strings.Contains(key, anything) {
					o.built, o.guessed = true, true
					o.keys = append(o.keys, matching(key, words)...)
				} else if key != "" {
					o.keys = append(o.keys, key)
				}
			}
			out = append(out, o)
		})
	}
	return out
}

func matching(pattern string, words map[string]bool) []string {
	parts := strings.Split(pattern, anything)
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	form := regexp.MustCompile("^" + strings.Join(parts, ".+") + "$")
	return slices.Sorted(maps.Keys(maps.Collect(func(yield func(string, bool) bool) {
		for word := range words {
			if form.MatchString(word) && !yield(word, true) {
				return
			}
		}
	})))
}

// ofOthers are keys whose texts are not in the files of the languages: those of Widgets, the codes of a sign-in, which
// TestEveryRefusalOfASignInHasWords turns into those of the settings, the titles of the findings of internal/smartengine,
// which the assistant says in its own words, and the start of a key whose end is empty where nothing is said.
var ofOthers = regexp.MustCompile(`^(wg|connection\.problem|smart)\.|\.$`)

// judge compares what is offered with the texts. A key that stands in the source needs words, and all its values
// have to fit. Where a key is put together, some key has to fit each list, and each key some list anywhere.
// Keys that are said elsewhere, such as in the words for a number, are no fault here.
func judge(t *testing.T, offers []offer, words, elsewhere map[string]bool, misfit func(key string, list []string) string) {
	t.Helper()
	faults, fits, misfits := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, o := range offers {
		if !o.built && len(o.keys) == 1 && !words[o.keys[0]] && !o.loose && !elsewhere[o.keys[0]] && !ofOthers.MatchString(o.keys[0]) {
			faults[fmt.Sprintf("%s: %s has no words", o.where, o.keys[0])] = true
		}
		o.keys = slices.DeleteFunc(o.keys, func(key string) bool { return !words[key] })
		if o.lists == nil {
			for _, key := range o.keys {
				fits[key] = true
			}
		}
		for _, list := range o.lists {
			var wrong []string
			for _, key := range o.keys {
				if why := misfit(key, list); why != "" {
					wrong = append(wrong, fmt.Sprintf("%s: %s %s", o.where, key, why))
					if !o.guessed {
						misfits[key] = wrong[len(wrong)-1]
					}
				} else {
					fits[key] = true
				}
			}
			if len(wrong) > 0 && (!o.built || len(wrong) == len(o.keys) && !o.guessed) {
				faults[wrong[0]] = true
			}
		}
	}
	for key, wrong := range misfits {
		if !fits[key] {
			faults[wrong] = true
		}
	}
	for _, fault := range slices.Sorted(maps.Keys(faults)) {
		t.Error(fault)
	}
	if len(fits) < len(words)*8/10 { // or the guard no longer sees what it is for
		t.Errorf("only %d of %d texts were found in the source", len(fits), len(words))
	}
}

var verb = regexp.MustCompile(`%(?:\.\d)?(?:\[(\d)\])?(?:\.\d)?([a-z%])`)

// places are the verbs of a text of the kernel by the value they show. A value that none shows is "".
func places(text string) (out []string, numbered bool) {
	next := 0
	for _, found := range verb.FindAllStringSubmatch(text, -1) {
		if found[2] == "%" {
			continue
		}
		if found[1] != "" {
			next, numbered = int(found[1][0]-'1'), true
		}
		for len(out) <= next {
			out = append(out, "")
		}
		out[next] = found[2]
		next++
	}
	return out, numbered
}

// Every problem, notice, alert and figure of the kernel gives its text as many values as it has places for, each of
// the right kind.
func TestTheKernelGivesEveryTextItsValues(t *testing.T) {
	s := read(t)
	words := map[string]bool{}
	for key := range kerneltext.All() {
		words[key] = true
	}
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	judge(t, s.offers(s.kernelSayings(), words, func(a arg) []string { return []string{s.kind(a)} }), words, nil, func(key string, list []string) string {
		for _, text := range []string{kerneltext.Say(key), spanish.Kernel[key]} {
			want, numbered := places(text)
			fits := len(list) == len(want) || numbered && len(list) > len(want)
			for i := 0; fits && i < len(want); i++ {
				fits = want[i] == "" || want[i] == "v" || list[i] == "any" || list[i] == want[i]
			}
			if text != "" && !fits {
				return fmt.Sprintf("is given %v: %q", list, text)
			}
		}
		return ""
	})
}

// kind is the verb that writes a value as people read it, "any" where only a run knows, and otherwise its type.
func (s *source) kind(a arg) string {
	if a.expr == nil || s.info.TypeOf(a.expr) == nil {
		return "any"
	}
	t := s.info.TypeOf(a.expr)
	if named := t.String(); named == module+"internal/money.Money" || named == "time.Time" {
		return "s" // kernelcopy writes them
	}
	if _, ok := t.Underlying().(*types.Interface); ok {
		return "any"
	}
	if method, _, _ := types.LookupFieldOrMethod(t, true, nil, "String"); method != nil {
		return "s"
	}
	if basic, ok := t.Underlying().(*types.Basic); ok {
		switch {
		case basic.Info()&types.IsInteger != 0:
			return "d"
		case types.Unalias(t) == types.Type(basic) && basic.Info()&types.IsString != 0:
			return "s"
		}
	}
	return t.String() // such as a state, whose code nobody can read
}

// kernelSayings are the literals with a code or a key and its values, and the calls that say one.
func (s *source) kernelSayings() []saying {
	var out []saying
	for called, calls := range s.calls {
		key, ok := s.saysKernel(called)
		if !ok {
			continue
		}
		for _, call := range calls {
			last := called.Type().Underlying().(*types.Signature).Params().Len() - 1
			_, loose := called.(*types.Var)
			out = append(out, saying{node: call, key: call.Args[key], values: value{exprs: call.Args[last:], spread: call.Ellipsis.IsValid()}, loose: loose})
		}
	}
	for literal := range s.literals {
		out = append(out, kernelPairs(literal, s.byField(literal))...)
	}
	for _, statement := range s.pairs {
		fields := map[string]ast.Expr{}
		for i, to := range statement.Lhs {
			if field, ok := to.(*ast.SelectorExpr); ok {
				fields[field.Sel.Name] = statement.Rhs[i]
			}
		}
		out = append(out, kernelPairs(statement, fields)...)
	}
	return out
}

// kernelPairs are the keys among some fields that have values beside them.
func kernelPairs(node ast.Node, fields map[string]ast.Expr) []saying {
	var out []saying
	for _, names := range [][2]string{{"Code", "Args"}, {"Reason", "Args"}, {"Key", "Args"}, {"TitleKey", "TitleArgs"}, {"Problem", "ProblemArgs"}} {
		values, ok := fields[names[1]]
		if key := fields[names[0]]; key != nil && ok {
			out = append(out, saying{node: node, key: key, values: listed(values)})
		}
	}
	return out
}

// listed are the values of a field with a list, which has none when nobody sets it.
func listed(list ast.Expr) value {
	if list == nil {
		return value{}
	}
	return value{exprs: []ast.Expr{list}, spread: true}
}

// saysKernel is which argument of a function is the key of a text of the kernel. The rest of its arguments are values.
func (s *source) saysKernel(called types.Object) (int, bool) {
	kind, ok := called.Type().Underlying().(*types.Signature)
	if !ok || !kind.Variadic() || kind.Params().At(kind.Params().Len()-1).Type().String() != "[]any" {
		return 0, false
	}
	if v, ok := called.(*types.Var); ok { // a translator that was handed in
		_, written := s.bodies[v]
		return 0, !written && kind.Params().Len() == 2 && kind.Results().Len() == 1 && types.Identical(kind.Params().At(0).Type(), kind.Results().At(0).Type())
	}
	index, ok := map[string]int{
		"internal/kernel.Add": 1, "internal/kernel.Notify": 0, "internal/copytext.OfKey": 0, "internal/kerneltext.Say": 0, "internal/webui/design.Wording": 1,
	}[strings.TrimPrefix(called.Pkg().Path()+"."+called.Name(), module)]
	return index, ok
}

var place = regexp.MustCompile(`\{(\w+)\}`)

// Every text of the pages gets all the values it has places for.
func TestThePagesGiveEveryTextItsValues(t *testing.T) {
	s := read(t)
	spanish, err := language.Read("es") // the English texts have the same keys and places, see TestLanguagesSayEverything
	if err != nil {
		t.Fatal(err)
	}
	messages, plurals := map[string]bool{}, map[string]bool{}
	for key := range spanish.Messages {
		messages[key] = true
	}
	for key := range spanish.Plurals {
		plurals[key] = true
	}
	single, several := s.pageSayings()
	names := func(a arg) []string { return s.names(a.expr, a.in, 0) }
	missing := func(text string, given []string) string {
		if slices.ContainsFunc(given, func(name string) bool { return strings.Contains(name, anything) }) {
			return ""
		}
		for _, found := range place.FindAllStringSubmatch(text, -1) {
			if !slices.Contains(given, found[1]) {
				return fmt.Sprintf("is not given {%s}, only %v: %q", found[1], given, text)
			}
		}
		return ""
	}
	alone, counted := together(s.offers(single, messages, names)), together(s.offers(several, plurals, names))
	t.Run("messages", func(t *testing.T) {
		judge(t, alone, messages, keysOf(counted, plurals), func(key string, given []string) string { return missing(spanish.Messages[key], given) })
	})
	t.Run("plurals", func(t *testing.T) {
		judge(t, counted, plurals, keysOf(alone, messages), func(key string, given []string) string {
			for _, text := range spanish.Plurals[key] {
				if why := missing(text, append(given, "count")); why != "" { // i18n.Plural gives the count itself
					return why
				}
			}
			return ""
		})
	})
}

// keysOf are the keys with words that are said.
func keysOf(offers []offer, words map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, o := range offers {
		for _, key := range o.keys {
			out[key] = words[key]
		}
	}
	return out
}

// together makes one list of all names that a saying can give. One without a place is not shown.
func together(offers []offer) []offer {
	for i, o := range offers {
		if o.lists != nil {
			offers[i].lists = [][]string{slices.Concat(o.lists...)}
		}
	}
	return offers
}

// pageSayings are the calls for a message and for one in the words for a number.
func (s *source) pageSayings() (single, several []saying) {
	for called, calls := range s.calls {
		if called.Pkg() == nil {
			continue
		}
		key, first := 1, 2
		switch called.Pkg().Path() + "." + called.Name() {
		case werks + ".T", werks + ".BindT":
		case werks + ".Plural", werks + ".BindPlural":
			first = 3
		case kit + ".Msg":
			key, first = 0, 1
		default:
			continue
		}
		for _, call := range calls {
			said := saying{node: call, key: call.Args[key], values: value{exprs: call.Args[first:], spread: call.Ellipsis.IsValid()}}
			if first == 3 {
				several = append(several, said)
			} else {
				single = append(single, said)
			}
		}
	}
	for literal := range s.literals {
		if s.info.TypeOf(literal).String() != module+"internal/webui/design.Sentence" {
			continue
		}
		fields := s.byField(literal)
		if fields["Key"] == nil {
			continue
		}
		said := saying{node: literal, key: fields["Key"], values: listed(fields["Parts"])}
		if fields["Plural"] != nil {
			several = append(several, said)
		} else {
			single = append(single, said)
		}
	}
	return single, several
}

// names are what a value of a page is called: that of i18n.Str("name", …) or design.Part{Name: "name"}.
func (s *source) names(e ast.Expr, in *frame, depth int) []string {
	if e == nil || depth > deepest || s.asked != nil {
		return []string{anything}
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return s.names(e.X, in, depth)
	case *ast.CompositeLit:
		fields := s.byField(e)
		if name := fields["Name"]; name != nil {
			return s.texts(name, in, depth+1)
		}
		return s.texts(fields["Key"], in, depth+1)
	case *ast.CallExpr:
		if called := s.object(e.Fun); called != nil && called.Pkg() != nil && called.Pkg().Path() == werks {
			return s.texts(e.Args[0], in, depth+1)
		}
		return s.results(e, in, func(result ast.Expr, inside *frame) []string { return s.names(result, inside, depth+1) })
	case *ast.Ident:
		object := s.object(e)
		if v, ok := s.valueOf(object, in); ok {
			return s.names(v.exprs[0], v.in, depth+1)
		}
		var out []string
		for _, set := range s.set[object] {
			out = append(out, s.names(set, in, depth+1)...)
		}
		if len(out) > 0 && s.owner[object] == nil {
			return distinct(out)
		}
	}
	return []string{anything}
}

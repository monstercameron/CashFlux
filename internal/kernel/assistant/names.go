// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// things are kinds of records that have a name.
type things uint8

const (
	aCategory things = 1 << iota
	aBudget
	aGoal
	anAccount
	aPerson
	aShop
)

// answered are the things whose name a question of each topic may have.
var answered = map[topic]things{
	onSpent:     aCategory,
	onSpendable: aCategory | aBudget,
	onBudgets:   aBudget,
	onGoals:     aGoal,
	onAccounts:  anAccount,
	onDebt:      anAccount,
}

// mostWords is how many words of a question can be one name.
const mostWords = 6

var (
	joining = wordSet("and y e")
	// pointing are the words that lead to a name and are not part of it.
	pointing = wordSet(`the a an my our your their this that these those
		el la los las lo un una unos unas mi mis nuestro nuestra nuestros nuestras su sus`)
	// leading come before a name. "To" and "a" also come before a verb, and lead only to who was paid.
	leading = wordSet("on at for of in from with called named en de del para con por llamado llamada")
	paidTo  = wordSet("to a")
	// doing come before a person: "did Van spend", "ha gastado Van".
	doing = wordSet("did does has have can could gasto gasta gastado debe tiene")
	// idioms look like a name after a word that leads to one, and are none.
	idioms = lineSet(`in total, en total, in all, at all, of all, for all, for now, for me, for us, of it, for it, in it, on it,
		of us, of me, por favor, por ahora, por mes, por mas, en que, de que, para que, por que, con que, for what, on what, of what`)
	// within come before a month that is a time.
	within = wordSet("in during en durante")
	// after may follow a name that is also a word such as "el": a time begins, and no other name.
	after = wordSet("this today yesterday in during este esta hoy ayer en durante")
	// nouns say what the name beside them is of. In English the name comes first as well.
	nouns = map[string]things{
		"budget": aBudget, "goal": aGoal, "account": anAccount, "balance": anAccount, "category": aCategory, "spending": aCategory,
		"presupuesto": aBudget, "meta": aGoal, "objetivo": aGoal, "cuenta": anAccount, "saldo": anAccount, "categoria": aCategory,
	}
	spanishNouns = wordSet("presupuesto meta objetivo cuenta saldo categoria")
	// common are the words that also mean something else in a question.
	common = commonWords()
)

func lineSet(text string) map[string]bool {
	out := map[string]bool{}
	for line := range strings.SplitSeq(text, ",") {
		out[strings.Join(strings.Fields(line), " ")] = true
	}
	return out
}

func commonWords() map[string]bool {
	out := map[string]bool{}
	for word := range fillers {
		out[word] = true
	}
	for _, t := range topics {
		for word := range t.more {
			out[word] = true
		}
		for _, line := range t.lines {
			for _, word := range strings.Fields(line) {
				out[foldWord(word)] = true
			}
		}
	}
	for i := range months {
		out[months[i]], out[esMonths[i]] = true, true
	}
	return out
}

// whole are the words of a name without those that only lead to it or join two. A name of only such
// words keeps them.
func whole(words []string) []string {
	out := slices.DeleteFunc(slices.Clone(words), func(word string) bool { return pointing[foldWord(word)] || joining[foldWord(word)] })
	if len(out) == 0 {
		return words
	}
	return out
}

// readName reads a question that has the name of something in the household in it, when the name could
// be taken for another word: "Van" says nothing in Spanish, "Subscriptions" is a topic, and "May" a month.
// Without this the answer would be about all budgets, or about a page. It is false when there is no such
// name, or when the question says more with the word in its usual sense.
func readName(words []string, k known) (asks, bool) {
	if k.called == nil {
		return asks{}, false
	}
	var unclear *asks
	for n := min(mostWords, len(words)); n > 0; n-- {
		for i := 0; i+n <= len(words); i++ {
			name := words[i : i+n]
			if n > 1 && slices.ContainsFunc([]string{name[0], name[n-1]}, func(w string) bool { return pointing[foldWord(w)] || leading[foldWord(w)] }) {
				continue // The same name without that word is looked at too.
			}
			if !slices.ContainsFunc(name, func(w string) bool { return common[foldWord(w)] }) {
				continue // Another word cannot be taken for something else: read finds it.
			}
			of := k.called(name)
			if of == 0 || !names(words, i, n, of) {
				continue
			}
			out := read(slices.Concat(words[:i], words[i+n:]), k)
			if out.topic == noTopic {
				continue
			}
			certain := len(out.words) == 0 && answered[out.topic]&of != 0
			out.words = append(slices.Clone(whole(name)), out.words...)
			if certain {
				return out, true
			}
			if unclear == nil && !slices.ContainsFunc(name, func(w string) bool { return !fillers[foldWord(w)] }) {
				unclear = &out // Without the name it would be a figure about more than was asked.
			}
		}
	}
	if unclear != nil {
		return *unclear, true
	}
	return asks{}, false
}

// names reports whether the n words at i are a name where they stand. A name with a word that means
// nothing else always is. One of only common words is when a word beside it says so.
func names(words []string, i, n int, of things) bool {
	at := func(i int) string {
		if i < 0 || i >= len(words) {
			return ""
		}
		return foldWord(words[i])
	}
	if slices.ContainsFunc(words[i:i+n], func(w string) bool { return !common[foldWord(w)] }) {
		return true
	}
	next, before := at(i+n), at(i-1)
	points := n == 1 && pointing[at(i)]
	if nouns[next]&of != 0 && !spanishNouns[next] && (!points || pointing[before]) {
		return true // "the Van budget". "Our budget" has no name, and "our Our budget" has.
	}
	if points {
		if next != "" && !after[next] {
			return false // "en el supermercado"
		}
		if pointing[before] {
			return true // "of the El"
		}
	} else {
		for j := i - 1; pointing[before]; j-- {
			before = at(j - 1)
		}
	}
	if n == 1 {
		if _, is := monthOf(at(i)); is && within[before] || idioms[at(i-1)+" "+at(i)] {
			return false
		}
	}
	return leading[before] || nouns[before]&of != 0 || paidTo[before] && of&(aPerson|aShop) != 0 || doing[at(i-1)] && of&aPerson != 0
}

// called says what in the household has these words as its name.
func (b *books) called(members []domain.Member) func(words []string) things {
	return func(words []string) things {
		own := whole(words)
		is := func(name string) bool { return name != "" && sameWords(whole(split(name)), own) }
		var out things
		note := func(what things, found bool) {
			if found {
				out |= what
			}
		}
		note(aCategory, slices.ContainsFunc(b.categories, func(c domain.Category) bool { return is(c.Name) }))
		note(aBudget, slices.ContainsFunc(b.budgets, func(c domain.Budget) bool { return is(b.budgetName(c)) }))
		note(aGoal, slices.ContainsFunc(b.All, func(g domain.Goal) bool { return !g.Archived && is(g.Name) }))
		note(anAccount, slices.ContainsFunc(b.Accounts, func(a domain.Account) bool { return !a.Archived && is(a.Name) }))
		note(aPerson, slices.ContainsFunc(members, func(m domain.Member) bool { return is(m.Name) }))
		if !slices.ContainsFunc(words, func(w string) bool { return !fillers[foldWord(w)] }) {
			longest := len(strings.Join(words, " ")) + 8 // There can be many payments, and few have so short a shop.
			note(aShop, slices.ContainsFunc(b.Transactions, func(t domain.Transaction) bool {
				name := shop(t)
				return len(name) <= longest && is(name)
			}))
		}
		return out
	}
}

// asked is what a question asks, read with the names of the household.
func (b *books) asked(q Question) (asks, error) {
	k := b.known()
	if q.Means != nil {
		if out := means(*q.Means, k); out.topic != "" {
			return out, nil
		}
	}
	members, err := kernel.List(b.r, kernel.Members)
	if err != nil {
		return asks{}, err
	}
	if k.comma, err = kernelread.DecimalComma(b.r); err != nil {
		return asks{}, err
	}
	k.called = b.called(members)
	return understand(q.Text, k), nil
}

// reply answers a question as it was typed.
func (b *books) reply(q Question, from heard) (answer, error) {
	asked, err := b.asked(q)
	if err != nil {
		return answer{}, err
	}
	return b.answer(asked, from)
}

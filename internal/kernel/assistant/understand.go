// SPDX-License-Identifier: MIT

package assistant

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// topic is what a question is about.
type topic string

const (
	noTopic         topic = ""
	onFindings      topic = "findings"
	onTasks         topic = "tasks"
	onSubscriptions topic = "subscriptions"
	onAfford        topic = "afford"
	onSpendable     topic = "spendable"
	onBills         topic = "bills"
	onBudgets       topic = "budgets"
	onGoals         topic = "goals"
	onWorth         topic = "worth"
	onSpent         topic = "spent"
	onAccounts      topic = "accounts"
	onDebt          topic = "debt"
	onLargest       topic = "largest"
	onMost          topic = "most"
	onLatest        topic = "latest"
	onBought        topic = "bought"
	onHealth        topic = "health"
)

// asks is a question the device understood. A question is only understood when every word of it is:
// a word that nobody knows may change what is asked, and then a figure would answer another question.
type asks struct {
	topic topic
	// words are the ones that must name a category, a budget, a goal or an account.
	words []string
	days  lookback.Period
	timed bool // the question says when
	price money.Money
	month time.Time // zero for now
}

// known says what the reader of a question has to know about the household.
type known struct {
	today     time.Time
	weekStart time.Weekday
	base      string
	units     currency.Units
}

// words that say nothing about what is asked (English and Spanish).
var fillers = wordSet(`a about account all already am an and any anything are at been can could current currently did do does
	doing for from get got had has have having hello hey hi how i in is it its just left let give look looks many me money much my now
	of on or our out over please right see show so tell that the their there these this to total totally up us was we were what
	whats when which with you your far right
	el la los las un una unos unas de del al en con por para sobre mi mis nuestro nuestra nuestros nuestras qué que cuál cuáles
	cuánto cuánta cuántos cuántas cómo como cuándo cuando dónde donde hay es son está están tengo tenemos puedo podemos quiero
	queremos nos te le les se lo y o pero más mas ya ahora favor dime muestra ver muéstrame muestrame fue dinero hemos`)

// some of them change what is asked in one topic and are not left out there.
var telling = map[topic]map[string]bool{
	onSpent:     wordSet(`or and from left over`),
	onWorth:     wordSet(`left over or`),
	onAccounts:  wordSet(`or and left over`),
	onAfford:    wordSet(`or and from left over mas`),
	onSpendable: wordSet(`or from`),
	onBills:     wordSet(`or from left over paid`),
	onGoals:     wordSet(`or and`),
	onBudgets:   wordSet(`or and`),
	onLargest:   wordSet(`or and from left over`),
	onMost:      wordSet(`or and from left over when where mas`),
	onLatest:    wordSet(`or and from left over`),
	onBought:    wordSet(`or and from left over`),
	onDebt:      wordSet(`or and left over`),
	onHealth:    wordSet(`or and`),
}

// topics are tried in this order. A question is about the first one that has all words of a line.
var topics = []struct {
	topic topic
	lines []string
	// more are words that belong to the topic and may be there as well.
	more map[string]bool
}{
	{onSpendable, []string{"can spend", "safe spend", "free spend", "left spend", "available spend", "puedo gastar", "podemos gastar", "disponible gastar", "libre gastar", "queda gastar", "gastar seguro"}, wordSet("safely freely still more")},
	{onLargest, pairs("largest biggest highest", "purchase payment expense"), wordSet("single")},
	{onLargest, []string{"most expensive purchase", "compra mas grande", "pago mas grande", "gasto mas grande", "mayor compra", "mayor pago", "mayor gasto"}, nil},
	{onMost, []string{"spend most", "spent most", "gastamos mas", "gaste mas", "gastado mas", "gasto mas"}, wordSet("category categoria")},
	{onLatest, append(pairs("latest recent last", "transactions"), "ultimos movimientos", "movimientos recientes", "ultimas transacciones", "transacciones recientes"), wordSet("most few")},
	{onBought, pairs("latest recent", "purchases payments expenses spending"), wordSet("most few")},
	{onBought, append(pairs("last", "purchases payments expenses"), "did buy", "have bought"), wordSet("few recently lately")},
	{onSpent, []string{"spend", "spent", "spending", "gaste", "gastamos", "gasto", "gastos", "gastado", "gastando"}, wordSet("did")},
	{onHealth, []string{"health score", "financial health", "healthy finances", "doing financially", "salud financiera", "finanzas saludables", "salud"}, wordSet("financial finances puntuacion financiera va esta")},
	{onFindings, []string{"unusual", "strange", "odd", "weird", "suspicious", "inusual", "inusuales", "raro", "raros", "extrano", "sospechoso", "sospechosos"}, wordSet("seem seems payments things something algo parece parecen cosas")},
	{onSubscriptions, []string{"subscriptions", "subscription", "subscribed", "suscripciones", "suscripcion"}, wordSet("cost costs pay paying month monthly per each every cuestan cuesta mes mensual pagar")},
	{onBills, []string{"bills", "bill", "due", "facturas", "factura", "vencen", "vence", "recibos", "recibo"}, wordSet("next coming upcoming pay payment payments still due soon vencen vence proximas pendientes pagar pago pagos pronto todavia atrasadas atrasada vencidas vencida")},
	{onTasks, []string{"todo", "todos", "tasks", "task", "pendientes", "pendiente", "tareas", "tarea"}, wordSet("open list still lista abiertos abiertas pendientes pendiente tareas tarea")},
	{onWorth, []string{"net worth", "networth", "assets", "financial position", "patrimonio neto", "patrimonio", "activos"}, wordSet("household overall hogar total neto")},
	{onBudgets, []string{"budget", "budgets", "presupuesto", "presupuestos"}, wordSet("going still go status update van va estado quedan queda")},
	{onGoals, []string{"goal", "goals", "close", "meta", "metas", "objetivo", "objetivos"}, wordSet("progress saved savings reach reaching going go target status update close ahorro ahorros ahorrado progreso falta faltan van va")},
	// What is left for a category, or of everything.
	{onSpendable, []string{"left"}, wordSet("still more")},
	{onDebt, []string{"owe", "debt", "debts", "debo", "debemos", "deuda", "deudas"}, wordSet("household hogar total")},
	{onAccounts, []string{"balance", "balances", "cash", "have", "account", "saldo", "saldos", "efectivo", "cuentas", "cuenta", "tengo", "tenemos"}, wordSet("bank household banco hogar total cuentas cuenta")},
}

// understand reads a question. Without a topic the device cannot answer it.
func understand(text string, k known) asks {
	words := split(text)
	if slices.Contains(words, "afford") || slices.Contains(words, "permitirme") || slices.Contains(words, "permitirnos") || spendsPrice(words, k) {
		return afford(words, k)
	}
	out := asks{}
	days, words, timed, ok := takeDays(words, k)
	if !ok {
		return asks{}
	}
	out.days, out.timed = days, timed
	for _, t := range topics {
		rest, found := takeTopic(words, t.lines)
		if !found {
			continue
		}
		if t.topic == onMost && isSpanishMost(words) && !hasSpanishMostTarget(words) {
			return asks{}
		}
		out.topic = t.topic
		for _, word := range rest {
			f := foldWord(word)
			if !t.more[f] && (!fillers[f] || telling[t.topic][f]) {
				out.words = append(out.words, word)
			}
		}
		return out
	}
	return asks{}
}

// foldWord normalizes common Spanish diacritics for keyword matching without altering display text.
var accentReplacer = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
)

func foldWord(s string) string { return accentReplacer.Replace(s) }

func isSpanishMost(words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		f := foldWord(w)
		return f == "gastamos" || f == "gaste" || f == "gastado" || f == "gasto"
	})
}

func hasSpanishMostTarget(words []string) bool {
	for i, w := range words {
		f := foldWord(w)
		if f == "donde" || f == "cual" || f == "cuales" {
			return true
		}
		if f == "en" && i+1 < len(words) && foldWord(words[i+1]) == "que" {
			return true
		}
	}
	return false
}

// spendsPrice says whether a question asks "can I spend $200" (or Spanish "puedo comprar una bici de $300"),
// which is about that price and not about how much there is to spend.
func spendsPrice(words []string, k known) bool {
	var rest []string
	switch {
	case len(words) >= 4 && (words[0] == "can" || words[0] == "could") && (words[1] == "i" || words[1] == "we") && words[2] == "spend":
		rest = words[3:]
	case len(words) >= 3 && (words[0] == "puedo" || words[0] == "podemos" || foldWord(words[0]) == "podria") &&
		(words[1] == "comprar" || words[1] == "pagar" || words[1] == "gastar"):
		rest = words[2:]
	default:
		return false
	}
	for i := range rest {
		if _, _, is := k.priceAt(rest[i:]); is {
			return true
		}
	}
	return false
}

// split breaks a text into words in small letters. A price stays one word with its sign.
func split(text string) []string {
	text = strings.ToLower(text)
	for from, to := range map[string]string{"'": "", "’": "", "to-do": "todo", "to do list": "todo", "to dos": "todos"} {
		text = strings.ReplaceAll(text, from, to)
	}
	var out []string
	for _, word := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsSymbol(r) && r != '.' && r != ',' && r != '%'
	}) {
		if word = strings.Trim(word, ".,"); word != "" {
			out = append(out, word)
		}
	}
	return out
}

func wordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.Fields(text) {
		out[foldWord(word)] = true
	}
	return out
}

// pairs are lines of one of the first words with one of the others.
func pairs(first, second string) []string {
	var out []string
	for _, a := range strings.Fields(first) {
		for _, b := range strings.Fields(second) {
			out = append(out, a+" "+b)
		}
	}
	return out
}

// takeTopic takes the words of the first line that is in the question out of it.
func takeTopic(words []string, lines []string) ([]string, bool) {
	for _, line := range lines {
		rest, found := slices.Clone(words), true
		for _, word := range strings.Fields(line) {
			target := foldWord(word)
			at := slices.IndexFunc(rest, func(w string) bool { return foldWord(w) == target })
			if found = at >= 0; !found {
				break
			}
			rest = slices.Delete(rest, at, at+1)
		}
		if found {
			return rest, true
		}
	}
	return words, false
}

var months = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
var esMonths = []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
var esShortMonths = []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

func monthOf(word string) (time.Month, bool) {
	if word == "setiembre" {
		return time.September, true
	}
	for i, name := range months {
		if word == name || len(word) >= 3 && word != "may" && (word == name[:3] || word == "sept" && i == 8) {
			return time.Month(i + 1), true
		}
		if word == esMonths[i] || word != "may" && word == esShortMonths[i] {
			return time.Month(i + 1), true
		}
	}
	return 0, false
}

// takeDays takes the words that say when out of a question. ok is false when it names two times or
// one that this does not know.
func takeDays(words []string, k known) (days lookback.Period, rest []string, timed, ok bool) {
	for i := 0; i < len(words); i++ {
		found, count := daysAt(words[i:], k)
		if count == 0 {
			rest = append(rest, words[i])
			continue
		}
		if timed {
			return days, nil, false, false
		}
		days, timed = found, true
		i += count - 1
	}
	return days, rest, timed, true
}

// daysAt reads a time at the start of words, and says how many of them it took.
func daysAt(words []string, k known) (lookback.Period, int) {
	at := func(i int) string {
		if i < len(words) {
			return words[i]
		}
		return ""
	}
	one := func(day time.Time) lookback.Period { return lookback.Period{From: day, To: day} }
	week := lookback.Period{From: dateutil.WeekStart(k.today, k.weekStart)}
	week.To = week.From.AddDate(0, 0, 6)
	switch at(0) {
	case "today", "hoy":
		return one(k.today), 1
	case "yesterday", "ayer":
		return one(k.today.AddDate(0, 0, -1)), 1
	case "this", "este", "esta":
		switch at(1) {
		case "week", "semana":
			return week, 2
		case "month", "mes":
			return lookback.Month(k.today), 2
		case "year", "año", "ano":
			return lookback.Year(k.today.Year()), 2
		}
	case "last", "previous", "past", "next", "último", "ultimo", "última", "ultima", "últimos", "ultimos", "próximo", "proximo", "próxima", "proxima", "próximos", "proximos":
		return nearDays(at(0), at(1), at(2), week, k.today)
	case "el", "la":
		if p, n := spanishPastUnit(at(1), at(2), week, k.today); n > 0 {
			return p, n + 1
		}
	case "semana", "mes", "año", "ano":
		return spanishPastUnit(at(0), at(1), week, k.today)
	case "in", "during", "for", "en", "durante", "para":
		return monthSpan(at(1), at(2), k.today)
	}
	return lookback.Period{}, 0
}

func spanishPastUnit(unit, mod string, week lookback.Period, today time.Time) (lookback.Period, int) {
	switch mod {
	case "pasado", "pasada":
		switch unit {
		case "semana":
			return lookback.Period{From: week.From.AddDate(0, 0, -7), To: week.To.AddDate(0, 0, -7)}, 2
		case "mes":
			return lookback.Month(dateutil.AddMonths(dateutil.MonthStart(today), -1)), 2
		case "año", "ano":
			return lookback.Year(today.Year() - 1), 2
		}
	}
	return lookback.Period{}, 0
}

func monthSpan(name, yearWord string, today time.Time) (lookback.Period, int) {
	month, is := monthOf(name)
	if !is {
		return lookback.Period{}, 0
	}
	year, count := today.Year(), 2
	if n, err := strconv.Atoi(yearWord); err == nil && n >= 1900 && n <= 2200 {
		year, count = n, 3
	} else if month > today.Month() {
		year--
	}
	return lookback.Month(time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)), count
}

// nearDays reads "last month", "past 30 days", "next 7 days" and their Spanish forms.
func nearDays(way, count, unit string, week lookback.Period, today time.Time) (lookback.Period, int) {
	forward := way == "next" || way == "próximo" || way == "proximo" || way == "próxima" || way == "proxima" || way == "próximos" || way == "proximos"
	if n, err := strconv.Atoi(count); err == nil && n > 0 && n <= 3660 {
		if unit != "days" && unit != "day" && unit != "días" && unit != "dias" && unit != "día" && unit != "dia" {
			return lookback.Period{}, 0
		}
		if forward {
			return lookback.Period{From: today, To: today.AddDate(0, 0, n)}, 3
		}
		return lookback.Period{From: today.AddDate(0, 0, 1-n), To: today}, 3
	}
	if way == "past" || way == "últimos" || way == "ultimos" || way == "próximos" || way == "proximos" {
		return lookback.Period{}, 0
	}
	step := -1
	if forward {
		step = 1
	}
	switch count {
	case "week", "semana":
		return lookback.Period{From: week.From.AddDate(0, 0, 7*step), To: week.To.AddDate(0, 0, 7*step)}, 2
	case "month", "mes":
		return lookback.Month(dateutil.AddMonths(dateutil.MonthStart(today), step)), 2
	case "year", "año", "ano":
		return lookback.Year(today.Year() + step), 2
	}
	return lookback.Period{}, 0
}

// Words after a price that make it another question: a price every month, a loan, two things.
var otherPrice = wordSet(`month months monthly week weekly biweekly quarterly year years yearly annual annually day daily per each every and or more if unless
	loan loans instalments installments payment payments rent lease subscription membership mortgage without after before instead extra another by next last
	two three four five dos tres cuatro cinco
	mes meses mensual mensuales semana semanas semanal semanales quincena ano anos anual anuales dia dias cada alquiler renta prestamo cuota cuotas plazos hipoteca mas sin despues antes`)

// afford reads "can we afford a $300 bike by December". What is bought may be named with up to three
// words that say nothing about the price.
func afford(words []string, k known) asks {
	out := asks{topic: onAfford}
	things := 0
	for i := 0; i < len(words); i++ {
		word := words[i]
		f := foldWord(word)
		if month, taken := payMonth(words[i:], k.today); taken > 0 {
			if out.timed {
				return asks{}
			}
			out.month, out.timed, i = month, true, i+taken-1
			continue
		}
		if word == "afford" || word == "buy" || word == "spend" || word == "permitirme" || word == "permitirnos" ||
			word == "comprar" || word == "pagar" || word == "gastar" || fillers[f] && !telling[onAfford][f] {
			continue
		}
		if price, taken, is := k.priceAt(words[i:]); is && out.price.Currency == "" {
			out.price, i = price, i+taken-1
			continue
		}
		if things++; things > 3 || otherPrice[f] || strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }) {
			return asks{}
		}
	}
	if !out.price.IsPositive() {
		return asks{}
	}
	return out
}

// payMonth reads in which month somebody wants to pay, and says how many words that took. The month is
// zero for this one.
func payMonth(words []string, today time.Time) (time.Time, int) {
	this := dateutil.MonthStart(today)
	at := func(i int) string {
		if i < len(words) {
			return words[i]
		}
		return ""
	}
	switch {
	case at(0) == "today" || at(0) == "now" || at(0) == "hoy" || at(0) == "ahora":
		return time.Time{}, 1
	case (at(0) == "this" || at(0) == "este") && (at(1) == "month" || at(1) == "mes"):
		return time.Time{}, 2
	case (at(0) == "next" || at(0) == "próximo" || at(0) == "proximo") && (at(1) == "month" || at(1) == "mes"):
		return dateutil.AddMonths(this, 1), 2
	case at(0) == "el" && (at(1) == "próximo" || at(1) == "proximo") && at(2) == "mes":
		return dateutil.AddMonths(this, 1), 3
	case at(0) != "in" && at(0) != "by" && at(0) != "en" && at(0) != "para":
		return time.Time{}, 0
	}
	if n, err := strconv.Atoi(at(1)); err == nil && n > 0 && n <= 24 && (at(2) == "month" || at(2) == "months" || at(2) == "mes" || at(2) == "meses") {
		return dateutil.AddMonths(this, n), 3
	}
	month, is := monthOf(at(1))
	if !is {
		return time.Time{}, 0
	}
	taken, first := 2, time.Date(today.Year(), month, 1, 0, 0, 0, 0, time.UTC)
	if year, err := strconv.Atoi(at(2)); err == nil && year >= today.Year() && year <= 2200 {
		taken, first = 3, time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	} else if first.Before(this) {
		first = dateutil.AddMonths(first, 12)
	}
	if !first.After(this) {
		return time.Time{}, taken
	}
	return first, taken
}

var thousands = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+(\.[0-9]+)?$`)

// priceAt reads an amount in the household's currency: "$1,200", "1200" or "1200 dollars". Another
// currency is not one, and neither is "1.5k".
func (k known) priceAt(words []string) (money.Money, int, bool) {
	base := k.base
	word, taken := words[0], 1
	symbol := strings.ToLower(currency.Symbol(base))
	switch {
	case strings.HasPrefix(word, symbol):
		word = strings.TrimPrefix(word, symbol)
	case strings.HasSuffix(word, symbol):
		word = strings.TrimSuffix(word, symbol)
	case len(words) > 1 && (words[1] == symbol || words[1] == strings.ToLower(base) || base == "USD" && (words[1] == "dollars" || words[1] == "bucks" || foldWord(words[1]) == "dolares") || base == "EUR" && words[1] == "euros"):
		taken = 2
	}
	if thousands.MatchString(word) {
		word = strings.ReplaceAll(word, ",", "")
	}
	minor, err := money.ParseMinor(word, k.units.Decimals(base))
	if err != nil {
		return money.Money{}, 0, false
	}
	return money.New(minor, base), taken, true
}

// means reads a suggestion that nobody changed.
func means(f Fact, k known) asks {
	switch f.Kind {
	case StartSpendable:
		return asks{topic: onSpendable}
	case StartBills:
		return asks{topic: onBills}
	case StartSubscriptions:
		return asks{topic: onSubscriptions}
	case StartCategory:
		return asks{topic: onSpent, words: named(f.Name), days: lookback.Month(dateutil.AddMonths(dateutil.MonthStart(k.today), -1)), timed: true}
	case StartAfford:
		out := asks{topic: onAfford, price: f.Amount}
		if month := dateutil.MonthStart(f.Day); !f.Day.IsZero() && month.After(k.today) {
			out.month = month
		}
		return out
	}
	return asks{}
}

// named are the words of a name as understand leaves them.
func named(name string) []string {
	var out []string
	for _, word := range split(name) {
		if !fillers[word] {
			out = append(out, word)
		}
	}
	return out
}

// sameWords compares a name with the words of a question, without regard to fillers and to one and
// many. "Coffee & Snacks" is also asked for as "coffee and snacks".
func sameWords(a, b []string) bool {
	b = slices.DeleteFunc(slices.Clone(b), func(word string) bool { return word == "and" })
	return slices.EqualFunc(a, b, func(x, y string) bool { return stem(x) == stem(y) })
}

func stem(word string) string {
	switch {
	case len(word) > 4 && strings.HasSuffix(word, "ies"):
		return word[:len(word)-3] + "y"
	case len(word) > 3 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss"):
		return word[:len(word)-1]
	}
	return word
}

// monthEnd is until when figures without a time of their own are about.
func monthEnd(today time.Time) time.Time { return safespend.Until(today) }

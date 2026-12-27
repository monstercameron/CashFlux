// SPDX-License-Identifier: MIT

package assistant

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/money"
)

// affordNumber maps spelled-out counts >= 2 (English and Spanish) to whole numbers.
var affordNumber = map[string]int64{
	"two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "dozen": 12,
	"dos": 2, "tres": 3, "cuatro": 4, "cinco": 5, "seis": 6,
	"siete": 7, "ocho": 8, "nueve": 9, "diez": 10, "once": 11, "doce": 12, "docena": 12,
}

// affordRepeated are words that mean a cost repeats over time or is an ongoing commitment, so one
// payment is never the whole cost.
var affordRepeated = wordSet(`month months monthly week weeks weekly biweekly fortnight fortnightly bimonthly quarter quarters
	quarterly semiannual semiannually year years yearly annual annually day days daily hour hours hourly
	per every recurring ongoing regular regularly continuing continuous repeat repeated repeating
	retainer retainers subscription subscriptions membership memberships rent lease mortgage loan loans
	instalment instalments installment installments payment payments financing contract tuition childcare
	daycare alimony pension dues stipend allowance payroll salary wage wages insurance premium policy
	utility utilities cleaner nanny tutor therapist trainer coach housekeeper gardener hosting service
	services bill bills fee fees gym club
	mes meses mensual mensuales mensualmente semana semanas semanal semanales semanalmente quincena
	quincenal quincenales quincenalmente bimestral trimestre trimestral semestre semestral ano anos anual
	anuales anualmente dia dias diario diaria diariamente hora horas recurrente recurrentes continuo
	continua periodico periodica suscripcion suscripciones membresia membresias alquiler renta arriendo
	arrendamiento hipoteca prestamo prestamos cuota cuotas plazo plazos financiacion financiamiento
	contrato matricula colegiatura guarderia seguro prima poliza servicio servicios factura facturas
	tarifa tarifas abono iguala igualas honorarios sueldo nomina gimnasio limpieza ninera`)

// affordSeveral are vague quantity words where several items are meant without an exact count.
var affordSeveral = wordSet(`couple several few some multiple various many bunch handful lots plenty
	dozens hundreds thousands both all more extra another other others plus
	unos unas par varios varias algunos algunas pocos pocas muchos muchas multiples ambos ambas todos
	todas mas otro otra otros otras docenas cientos miles`)

// affordOther are words that turn an affordability question into a condition or comparison.
var affordOther = wordSet(`and or if unless without after before instead by next last`)

// affordSingular are articles or determiners that mark a single item.
var affordSingular = wordSet(`a an the this that my our single one un una el la este esta ese esa mi nuestro nuestra`)

var affordVerbs = wordSet(`afford buy spend permitirme permitirnos comprar pagar gastar x times por at of de`)

type affordScan struct {
	prices      []money.Money
	counts      []int64
	things      []string
	repeated    bool
	several     bool
	hasEach     bool
	hasFor      bool
	hasSingular bool
	other       bool
	badToken    bool
}

// afford reads "can we afford a $300 bike by December" or "can we afford six $300 bikes". When the
// question names a clear count times a price, it works out the total. When it may mean several or
// repeated payments without a clear total, it returns onAffordAsk so the app asks instead of
// answering Yes for a single payment.
func afford(words []string, k known) asks {
	if k.otherMoney(words) {
		return asks{}
	}
	var rest []string
	var out asks
	for i := 0; i < len(words); i++ {
		if month, taken := payMonth(words[i:], k.today); taken > 0 {
			if out.timed {
				return asks{}
			}
			out.month, out.timed, i = month, true, i+taken-1
			continue
		}
		rest = append(rest, words[i])
	}
	scan := scanAfford(rest, k)
	if scan.badToken || scan.other || len(scan.prices) != 1 || !scan.prices[0].IsPositive() {
		return asks{}
	}
	price := scan.prices[0]
	if scan.repeated || scan.several || (scan.hasEach && len(scan.counts) == 0) || len(scan.counts) > 1 {
		return asks{topic: onAffordAsk, askPrice: price}
	}
	if len(scan.things) > 3 {
		return asks{}
	}
	if len(scan.counts) == 1 {
		if scan.hasFor {
			return asks{topic: onAffordAsk, askPrice: price}
		}
		total, err := price.Mul(scan.counts[0])
		if err != nil || !total.IsPositive() {
			return asks{topic: onAffordAsk, askPrice: price}
		}
		out.topic, out.price = onAfford, total
		return out
	}
	if !scan.hasSingular && len(scan.things) > 0 && looksPlural(scan.things[len(scan.things)-1]) {
		return asks{topic: onAffordAsk, askPrice: price}
	}
	out.topic, out.price = onAfford, price
	return out
}

func scanAfford(rest []string, k known) affordScan {
	hasMarked := false
	for i := range rest {
		if _, _, ok := k.parsePriceAt(rest[i:], true); ok {
			hasMarked = true
			break
		}
	}
	var s affordScan
	for i := 0; i < len(rest); i++ {
		word := rest[i]
		f := foldWord(word)
		if price, taken, ok := k.parsePriceAt(rest[i:], hasMarked); ok {
			s.prices, i = append(s.prices, price), i+taken-1
			continue
		}
		if n, ok := affordCount(f); ok {
			s.counts = append(s.counts, n)
			continue
		}
		if _, is := moneyNames[f]; is {
			continue // the household's own money, or otherMoney had stopped
		}
		switch {
		case f == "each" || f == "cada":
			s.hasEach = true
		case affordRepeated[f]:
			s.repeated = true
		case affordSeveral[f]:
			s.several = true
		case affordOther[f]:
			s.other = true
		case f == "for":
			s.hasFor = true
		case affordSingular[f]:
			s.hasSingular = true
		case affordVerbs[f], fillers[f] && !telling[onAfford][f]:
		case strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }):
			s.badToken = true
		default:
			s.things = append(s.things, f)
		}
	}
	return s
}

func affordCount(f string) (int64, bool) {
	if n, ok := affordNumber[f]; ok {
		return n, true
	}
	if n, err := strconv.ParseInt(f, 10, 64); err == nil && n >= 2 && n <= 1000 {
		return n, true
	}
	return 0, false
}

func looksPlural(w string) bool {
	return len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us")
}

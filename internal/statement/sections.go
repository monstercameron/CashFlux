// SPDX-License-Identifier: MIT

package statement

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/amountmath"
)

// A printed statement often has a list for money in and another one for money out, each below its heading.
// The heading is then all that says the direction of a line.

// sectionWords are the words that a heading can consist of, with the direction that each gives. Payments
// go into the account of a card and out of any other. A line with another word is no heading: a sentence
// about deposits says nothing about the lines below it.
var sectionWords = func() map[string]int64 {
	out := map[string]int64{}
	for way, words := range map[int64]string{
		1: "deposits deposit additions credits refunds returns received earned incoming in " +
			"gutschriften einzahlungen eingange bijschrijvingen abonos ingresos depositos versements entrees remises entrate accrediti versamenti",
		-1: "withdrawals withdrawal subtractions debits checks cheques purchases charges charged fees advances outgoing out " +
			"lastschriften belastungen auszahlungen ausgange abbuchungen afschrijvingen cargos retiros retraits depenses uscite addebiti prelievi",
		0: "and other atm debit card electronic paid online mobile cash money your account continued customer automatic direct bank service services " +
			"interest transfers transfer teller branch counter bill of the this statement period transactions und sonstige andere en overige y otros otras et autres e altri altre",
	} {
		for word := range strings.FieldsSeq(words) {
			out[word] = way
		}
	}
	return out
}()

// textWords are words in the text of a payment that say its direction when nothing else does. A deposit can also be
// paid to a landlord, and a refund or a salary have a fee, so any word of the second list takes that back.
var (
	textWords = stateWords("payroll|salary|wages|deposit|refund|gehalt|lohn|einzahlung|erstattung|nomina|salario|sueldo|deposito|reembolso|devolucion|" +
		"salaire|versement|remboursement|stipendio|versamento|rimborso|salaris|storting|terugbetaling")
	textUnsure = stateWords("to|for|fee|fees|charge|tax|taxes|service|services|security|rent|rental|withdrawal|payment|purchase|returned|reversal|reversed|safe|box|" +
		"fur|an|gebuhr|kaution|miete|para|a|por|comision|cargo|pago|alquiler|fianza|pour|frais|loyer|per|commissione|affitto|naar|voor|kosten|huur")
)

// textWay is 1 when the text of a payment says that money came in, and 0 when it does not say.
func textWay(text string) int64 {
	came := false
	for word := range strings.FieldsFuncSeq(amountmath.Unaccented(text), func(c rune) bool { return !unicode.IsLetter(c) }) {
		if textUnsure[word] {
			return 0
		}
		came = came || textWords[word]
	}
	if came {
		return 1
	}
	return 0
}

const paymentsWord = "payments"

// sectionOf returns a line that is the heading of a list of payments, and ends that a list ends there.
// Totals and balances end one, and so does a heading that is about both directions.
func sectionOf(text string) (section string, ends bool) {
	words := strings.Fields(normalizeHeader(text))
	if len(words) == 0 || len(words) > 8 {
		return "", false
	}
	in, out, payments := false, false, false
	for _, word := range words {
		switch word {
		case "total", "totals", "subtotal", "balance", "balances", "summary", "summe", "saldo", "solde", "totaal":
			return "", true
		case paymentsWord, "payment":
			payments = true
			continue
		}
		way, ok := sectionWords[word]
		if !ok {
			return "", false
		}
		in, out = in || way > 0, out || way < 0
	}
	switch {
	case in && out:
		return "", true
	case !in && !out && !payments:
		return "", false
	}
	return strings.Join(words, " "), false
}

// sectionWay is the direction of the lines below a heading, and 0 when it does not say.
func sectionWay(section string, card bool) int64 {
	var way int64
	payments := false
	for word := range strings.FieldsSeq(section) {
		if word == paymentsWord || word == "payment" {
			payments = true
		} else if w := sectionWords[word]; w != 0 {
			way = w
		}
	}
	if !payments {
		return way
	}
	paid := int64(-1)
	if card {
		paid = 1
	}
	if way != 0 && way != paid {
		return 0
	}
	return paid
}

var (
	opensWith  = regexp.MustCompile(`^(?:(?:your )?(?:beginning|opening|previous|starting|old) (?:account )?balance|balance (?:brought|carried|b) forward|balance forward|brought forward|anfangssaldo|alter (?:konto)?(?:saldo|stand)|beginsaldo|vorig saldo|saldo (?:anterior|inicial|iniziale)|solde (?:initial|precedent|anterieur))(?: (?:on|as of|at|am|per|al|au) .*)?$`)
	closesWith = regexp.MustCompile(`^(?:(?:your )?(?:ending|closing|new) (?:account )?balance|balance carried down|endsaldo|neuer (?:konto)?(?:saldo|stand)|eindsaldo|nieuw saldo|saldo (?:final|finale)|(?:nouveau )?solde(?: final)?)(?: (?:on|as of|at|am|per|al|au) .*)?$`)
	oneAmount  = regexp.MustCompile(`[$£€¥]?[-\x{2212}]?[$£€¥]?\d[\d.,']*[.,]\d{2,3}$`)
)

// stated reads a line of a printed statement that says its first or its last balance.
func stated(text string) (amount string, first, last bool) {
	text = strings.TrimSpace(text)
	if day := startsWithDay.FindStringSubmatch(text); day != nil {
		text = day[2]
	}
	amount = oneAmount.FindString(text)
	if amount == "" {
		return "", false, false
	}
	name := strings.TrimSpace(strings.TrimSuffix(text, amount))
	name = normalizeHeader(strings.TrimRight(name, "$£€¥ :"))
	first, last = opensWith.MatchString(name), closesWith.MatchString(name)
	return amount, first, last
}

// statedOnce is a balance that a statement prints on one or on every page. Two different ones are of two
// accounts, and then neither counts.
type statedOnce struct {
	amount string
	mixed  bool
}

func (b *statedOnce) add(amount string) {
	b.mixed = b.mixed || b.amount != "" && b.amount != amount
	b.amount = amount
}

func (b statedOnce) value() string {
	if b.mixed {
		return ""
	}
	return b.amount
}

// calledOffWords are what banks write for a payment that did not happen: it was declined, taken back before it
// was booked, or failed. A payment that is reversed later has a line of its own for that, so "reversed" is
// not among them.
var calledOffWords = stateWords("reverted|declined|failed|cancelled|canceled|rejected|refused|denied|expired|voided|void|unsuccessful|not completed|" +
	"abgelehnt|storniert|fehlgeschlagen|abgebrochen|geweigerd|geannuleerd|mislukt|refuse|refusee|annule|annulee|echoue|echouee|" +
	"rechazado|rechazada|cancelado|cancelada|anulado|anulada|fallido|fallida|rifiutato|rifiutata|annullato|annullata|recusado|recusada|falhou|" +
	"avvist|avbruten|afvist|odrzucona|odrzucone|anulowana|anulowane|zamitnuto|zruseno")

// wentThroughWords are what banks write for a payment that is done, and not only on its way.
var wentThroughWords = stateWords("completed|complete|booked|posted|settled|cleared|processed|executed|successful|success|paid|done|" +
	"gebucht|abgeschlossen|ausgefuhrt|erledigt|geboekt|voltooid|uitgevoerd|verwerkt|effectue|effectuee|execute|executee|comptabilise|comptabilisee|termine|terminee|" +
	"completado|completada|realizado|realizada|ejecutado|ejecutada|contabilizado|contabilizada|completato|completata|eseguito|eseguita|contabilizzato|contabilizzata|" +
	"concluido|concluida|efetuado|efetuada|bokford|bokfort|genomford|gennemfort|zrealizowana|zrealizowane|wykonana|zaksiegowano|dokonceno|zauctovano")

// pendingWords are what banks write for a payment that is on its way. Its amount can still change: a tip is added, or
// a hotel or a filling station books what it really was.
var pendingWords = stateWords("pending|authorized|authorised|authorization|authorisation|preauthorized|preauthorised|reserved|on hold|hold|processing|in progress|" +
	"unsettled|uncleared|not booked|not posted|unposted|vorgemerkt|ausstehend|offen|in bearbeitung|reserviert|nicht gebucht|in behandeling|gereserveerd|in afwachting|" +
	"en attente|en cours|autorise|autorisee|pendiente|en proceso|en curso|autorizado|autorizada|retenido|in sospeso|in attesa|in corso|autorizzato|autorizzata|" +
	"non contabilizzato|non contabilizzata|pendente|em processamento|em curso|reserverad|reserveret|reservert|afventer|vantande|oczekujaca|oczekujace|w toku|zablokowana|ceka|cekajici|blokovano")

func stateWords(list string) map[string]bool {
	out := map[string]bool{}
	for word := range strings.SplitSeq(list, "|") {
		out[word] = true
	}
	return out
}

// says reports whether the word of the bank for a line is one of a list, however it is written.
func says(state string, words map[string]bool) bool {
	return words[strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(amountmath.Unaccented(state))), " ")]
}

// calledOff returns the word of the bank when it says that a payment did not happen, and else nothing.
func calledOff(state string) string {
	if says(state, calledOffWords) {
		return state
	}
	return ""
}

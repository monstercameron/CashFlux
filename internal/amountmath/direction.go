// SPDX-License-Identifier: MIT

package amountmath

import "strings"

// Words of banks for the way money went, without accents and in small letters. Those of English come first,
// then ISO 20022 and MT940, and then the languages of Europe and the Americas. A word that means one thing
// at one bank and the other thing at another, such as "payment" or "transfer", is not here.
var (
	outWords = words("debit|debits|dr|db|dbit|d|rc|out|money out|paid out|outflow|outgoing|withdrawal|expense|charge|purchase|sale|fee|spent|-|\u2212",
		"af|afschrijving|debet|uitgaand",                                           // Dutch
		"soll|s|lastschrift|belastung|abbuchung|auszahlung|ausgang|ausgabe|abgang", // German
		"debiteur|sortie|retrait|depense",                                          // French
		"debito|cargo|debe|gasto|egreso|retiro|salida|adeudo",                      // Spanish
		"addebito|dare|uscita|prelievo",                                            // Italian
		"saida|levantamento|saque|despesa",                                         // Portuguese
		"uttag|utgift|ut|haevet|udgift|ud|uttak|belastet",                          // Swedish, Danish, Norwegian
		"otto|veloitus",                         // Finnish
		"obciazenie|wydatek|wyplata|wychodzace", // Polish
		"vydaj|odchozi|odchozi platba",          // Czech
		"terheles|borc")                         // Hungarian, Turkish
	inWords = words("credit|credits|kredit|k|cr|crdt|c|rd|in|money in|paid in|inflow|incoming|deposit|refund|return|income|received|+",
		"bij|bijschrijving|inkomend",
		"haben|h|gutschrift|einzahlung|eingang|einnahme|zugang",
		"crediteur|entree|depot|versement|recette",
		"credito|abono|haber|ingreso|deposito|entrada",
		"accredito|avere|entrata|versamento",
		"receita",
		"insattning|inkomst|indsat|indtaegt|ind|innskudd|inntekt|inn|godskrevet",
		"pano|hyvitys",
		"uznanie|wplyw|wplata|przychodzace",
		"prijem|prichozi|prichozi platba",
		"jovairas|alacak")
)

func words(lists ...string) map[string]bool {
	out := map[string]bool{}
	for _, list := range lists {
		for word := range strings.SplitSeq(list, "|") {
			out[word] = true
		}
	}
	return out
}

var plainLetters = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ą", "a", "æ", "ae",
	"ç", "c", "ć", "c", "č", "c", "ď", "d", "é", "e", "è", "e", "ê", "e", "ë", "e", "ę", "e", "ě", "e", "ğ", "g",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ı", "i", "i̇", "i", "ł", "l", "ñ", "n", "ń", "n", "ň", "n",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o", "ő", "o", "œ", "oe", "ř", "r", "ß", "ss", "ś", "s", "š", "s", "ş", "s",
	"ť", "t", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ů", "u", "ű", "u", "ý", "y", "ÿ", "y", "ź", "z", "ż", "z", "ž", "z",
)

// Unaccented returns a text in small letters and without accents, so that names of banks can be compared.
func Unaccented(text string) string {
	return plainLetters.Replace(strings.ToLower(strings.TrimSpace(text)))
}

// DirectionOf returns which way the money went by the word of a bank or a shop for a kind of entry, and
// false when the word does not say. "Payment" does not say: a payment on a card's own
// statement is money in, and on that of a checking account it is money out.
func DirectionOf(word string) (Direction, bool) {
	word = Unaccented(word)
	if word != "-" {
		word = strings.TrimRight(strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(word)), " "), ".")
	}
	switch {
	case outWords[word]:
		return Out, true
	case inWords[word]:
		return In, true
	}
	return Out, false
}

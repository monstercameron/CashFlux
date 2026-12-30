// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
)

// isKind reports whether a column tells the kind of a payment, which may or may not be its direction. Any other
// name in directionColumns promises the direction.
func isKind(name string) bool {
	return name == "type" || name == "transaction type" || name == "txn type" || name == "art" || name == "tipo"
}

// directionColumns are the names, without accents and punctuation, of columns with a word for the direction.
var directionColumns = []string{
	"type", "transaction type", "txn type", "direction", "transaction direction", "dr cr", "cr dr", "d c", "c d", "dc", "cd",
	"credit debit indicator", "debit credit indicator", "credit debit code", "debit credit code", "debit or credit", "credit or debit",
	"af bij", "bij af", "debet credit", "credit debet", "debet kredit", "kredit debet", "soll haben", "s h", "sh", "haben soll", "sens", "cargo abono", "debe haber",
	"dare avere", "creditdebet", "debetcredit", "bevetel kiadas", "ind ud", "ud ind", "inn ut", "ut inn",
}

// stateColumns and feeColumns are those for what became of a payment and for what it cost beside its amount.
// "Total fees" is not among them: that is what the amount holds already.
var (
	stateColumns = []string{"state", "status", "transaction status", "transaction state", "statut", "etat", "estado", "stato", "stav", "statuss"}
	feeColumns   = []string{"fee", "fees", "fee amount", "transaction fee", "commission", "gebuhr", "gebuhren", "frais", "comision", "commissione", "provision", "avgift", "gebyr", "poplatek", "kosten op verrichting"}
)

// textColumns are names for what a payment is about, best first. A reference is a number that only
// helps when there is nothing else.
var textColumns = []string{
	"description", "original description", "payee", "merchant", "narrative", "buchungstext", "verwendungszweck", "omschrijving",
	"libelle", "concepto", "descripcion", "descrizione", "descricao", "historico", "beskrivelse", "beskrivning", "forklaring", "opis", "popis", "transaktionsbeschreibung", "handelaar", "partner neve",
	"motif", "label", "beschreibung", "details", "name", "tekst", "text", "causale", "movimiento", "memo", "transaction", "transaktion", "reference",
}

// moneyColumns are names in the languages of banks for the columns with money and days, without accents. They
// are whole names: as a part of a longer name most of them say something else.
var moneyColumns = map[string][]string{
	"date": {"data", "dato", "dag", "day", "buchungstag", "wertstellung", "boekdatum", "dia", "buchungsdatum", "valutadatum", "belegdatum", "boekingsdatum", "transactiedatum", "dateop", "dateval",
		"bokforingsdag", "bokforingsdato", "transaktionsdag", "bogfort", "bogforingsdato", "kirjauspaiva", "data operacji", "data ksiegowania",
		"data operazione", "data contabile", "data lancamento", "data mov", "datum zauctovani", "tranzakcio datuma", "date processed", "buchung"},
	"debit": {"belastung", "belastungen", "lastschrift", "soll", "abgang", "ausgang", "ausgange", "debet", "af", "afschrijving", "ut", "ut fra konto", "uttak", "uttag", "ud",
		"cargo", "cargos", "debe", "retiro", "retiros", "gastos", "dare", "uscite", "uscita", "addebiti", "addebito", "debitos", "saidas", "saida", "sortie", "sorties",
		"obciazenia", "obciazenie", "wydatki", "outflow", "outgoing", "withdrawals", "withdrawn", "spent", "payments out", "out"},
	"credit": {"gutschrift", "gutschriften", "haben", "zugang", "eingang", "eingange", "kredit", "bij", "bijschrijving", "inn", "inn pa konto", "innskudd", "insattning", "ind",
		"abono", "abonos", "haber", "ingresos", "ingreso", "depositos", "avere", "entrate", "entrata", "accrediti", "accredito", "creditos", "entradas", "entree", "entrees",
		"uznania", "uznanie", "wplywy", "inflow", "incoming", "deposits", "received", "payments in", "in"},
	"amount":   {"umsatz", "belopp", "belop", "belob", "kwota", "kwota operacji", "importo", "monto", "valor", "castka", "objem", "osszeg", "tranzakcio osszege", "zauctovana castka", "buchungsbetrag", "maara", "tutar"},
	"balance":  {"kontostand", "running bal", "balans", "saldo po operacji", "zustatek", "egyenleg", "bakiye", "saldo disponibile", "bokfort saldo"},
	"account":  {"account", "account name", "account number", "account id"},
	"currency": {"currency", "currency code", "ccy", "wahrung", "devise", "moneda", "divisa", "munt", "waluta", "mena"},
	"category": {"category", "kategorie", "categorie", "categoria", "kategoria"},
}

// periodColumns are days of a whole statement, which some banks repeat on every line.
var periodColumns = []string{"datum von", "datum bis", "date from", "date to", "from date", "to date", "statement date", "period start", "period end", "due date"}

// columnRole returns what the name of a column says that it holds, or nothing.
func columnRole(name string) string {
	switch {
	case name == "debit credit", name == "credit debit":
		return "both"
	case slices.Contains(periodColumns, name):
		return "period"
	case slices.Contains(directionColumns, name):
		return "direction"
	case slices.Contains(stateColumns, name):
		return "state"
	case slices.Contains(feeColumns, name):
		return "fee"
	}
	// Some banks write the currency behind the name, as in "Belastung CHF".
	short := name
	if words := strings.Fields(name); len(words) > 1 && currency.Valid(strings.ToUpper(words[len(words)-1])) {
		short = strings.TrimSuffix(strings.Join(words[:len(words)-1], " "), " in")
	}
	for role, names := range moneyColumns {
		if slices.Contains(names, name) || slices.Contains(names, short) {
			return role
		}
	}
	return headerRole(name)
}

// unnamedText finds the column that says what a payment is about when no name tells: of those that hold nothing
// else, the one with most letters.
func (s Source) unnamedText(l Layout) int {
	if l.Text >= 0 || s.Separator == 0 || len(s.Header) == 0 {
		return l.Text
	}
	column, most := -1, 0
	for i, name := range s.Header {
		if columnRole(normalizeHeader(name)) != "" {
			continue
		}
		letters := 0
		for _, line := range s.Lines {
			if cell := at(line.Cells, i); !isDay(cell) && !looksLikeAmount(cell) {
				for _, r := range cell {
					if unicode.IsLetter(r) {
						letters++
					}
				}
			}
		}
		if letters > most {
			column, most = i, letters
		}
	}
	return column
}

// unnamedDirection finds the column with a word for the direction when its name does not tell, as in files of
// the German Volksbanks, where S and H stand below a blank name. Every line with an amount has such a word there.
func (s Source) unnamedDirection(l Layout) int {
	if l.Direction >= 0 || l.Amount < 0 || s.Separator == 0 {
		return l.Direction
	}
	for i := range len(s.Header) {
		if slices.Contains([]int{l.Day, l.Text, l.Balance, l.Currency, l.Category, l.Account, l.State, l.Fee}, i) {
			continue
		}
		words := 0
		for _, line := range s.Lines {
			word, amount := at(line.Cells, i), at(line.Cells, l.Amount)
			if amount == "" && word == "" {
				continue
			}
			if _, ok := amountmath.DirectionOf(word); !ok {
				words = 0
				break
			}
			words++
		}
		if words > 0 {
			return i
		}
	}
	return -1
}

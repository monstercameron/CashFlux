// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
)

// moneyNames says which currencies a word for money can mean (English and Spanish).
var moneyNames = moneyWords(map[string]string{
	"dollar dollars bucks dolar dolares": "USD CAD AUD NZD SGD HKD TWD BSD BBD BZD FJD GYD JMD LRD NAD TTD",
	"euro euros":                         "EUR",
	"pound pounds quid sterling libra libras esterlina esterlinas": "GBP EGP GIP FKP SHP SYP LBP SDG SSP",
	"franc francs franco francos":                                  "CHF XOF XAF XPF CDF GNF RWF BIF DJF KMF",
	"yen yenes":                                                    "JPY",
	"yuan yuanes renminbi rmb":                                     "CNY",
	"peso pesos":                                                   "MXN ARS CLP COP CUP DOP PHP UYU",
	"rupee rupees rupia rupias":                                    "INR PKR LKR NPR MUR SCR IDR",
	"krona kronor krone kroner corona coronas":                     "SEK NOK DKK ISK CZK",
	"zloty zlotys zlotych":                                         "PLN",
	"lira liras":                                                   "TRY",
	"rand rands":                                                   "ZAR",
	"reais":                                                        "BRL",
	"dirham dirhams":                                               "AED MAD",
	"shekel shekels":                                               "ILS",
	"baht dong ringgit rupiah forint hryvnia ruble":                "",
	"rubles rouble roubles rublo rublos":                           "RUB",
})

// moneyNations says which currency a nationality beside such a word means.
var moneyNations = moneyWords(map[string]string{
	"us american americano americanos estadounidense estadounidenses": "USD",
	"canadian canadiense canadienses":                                 "CAD",
	"australian australiano australianos":                             "AUD",
	"zealand neozelandes neozelandeses":                               "NZD",
	"singapore singapur":                                              "SGD",
	"kong":                                                            "HKD",
	"british britanica britanicas":                                    "GBP",
	"swiss suizo suizos":                                              "CHF",
	"mexican mexicano mexicanos":                                      "MXN",
	"argentine argentinian argentino argentinos":                      "ARS",
	"chilean chileno chilenos":                                        "CLP",
	"colombian colombiano colombianos":                                "COP",
	"philippine filipino filipinos":                                   "PHP",
})

// codeOrThing are currency codes that are also things to buy or plain words: "a $300 pen" is not about
// Peruvian money. They only count beside an amount without a sign.
var codeOrThing = wordSet("all cup gel mop pen sos top try")

func moneyWords(lines map[string]string) map[string][]string {
	out := map[string][]string{}
	for words, codes := range lines {
		for _, word := range strings.Fields(words) {
			out[word] = strings.Fields(codes)
		}
	}
	return out
}

// otherMoney reports whether an amount in the question is in another currency than the household's:
// "CHF 300", "300 euros" or "300 Canadian dollars". The device has to leave such a question alone. Read
// as the household's own money it would get a wrong yes.
func (k known) otherMoney(words []string) bool {
	at := func(i int) string {
		if i < 0 || i >= len(words) {
			return ""
		}
		return foldWord(words[i])
	}
	amount := func(i int) bool { return strings.ContainsFunc(at(i), unicode.IsDigit) }
	bare := func(i int) bool { return amount(i) && !strings.ContainsFunc(at(i), unicode.IsSymbol) }
	for i := range words {
		word := at(i)
		if codes, is := moneyNames[word]; is && (amount(i-1) || amount(i-2) || amount(i+1)) {
			if !slices.Contains(codes, k.base) {
				return true
			}
			for _, beside := range []string{at(i - 1), at(i + 1)} {
				if of := moneyNations[beside]; of != nil && !slices.Contains(of, k.base) {
					return true
				}
			}
		}
		if !amount(i-1) && !amount(i+1) || strings.EqualFold(word, k.base) {
			continue
		}
		if currency.Valid(word) && (!codeOrThing[word] || bare(i-1) || bare(i+1)) {
			return true
		}
	}
	return false
}

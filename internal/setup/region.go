// SPDX-License-Identifier: MIT

package setup

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

// moneyOf lists the regions of ISO 3166 by the currency people there are paid in. A region without a
// currency of its own to speak of, such as Antarctica, is missing.
var moneyOf = map[string]string{
	"AED": "AE", "AFN": "AF", "ALL": "AL", "AMD": "AM", "AOA": "AO", "ARS": "AR", "AUD": "AU CC CX HM KI NF NR TV",
	"AWG": "AW", "AZN": "AZ", "BAM": "BA", "BBD": "BB", "BDT": "BD", "BHD": "BH", "BIF": "BI", "BMD": "BM", "BND": "BN",
	"BOB": "BO", "BRL": "BR", "BSD": "BS", "BTN": "BT", "BWP": "BW", "BYN": "BY", "BZD": "BZ", "CAD": "CA", "CDF": "CD",
	"CHF": "CH LI", "CLP": "CL", "CNY": "CN", "COP": "CO", "CRC": "CR", "CUP": "CU", "CVE": "CV", "CZK": "CZ", "DJF": "DJ",
	"DKK": "DK FO GL", "DOP": "DO", "DZD": "DZ", "EGP": "EG", "ERN": "ER", "ETB": "ET",
	"EUR": "AD AT AX BE BG BL CY DE EE ES FI FR GF GP GR HR IE IT LT LU LV MC ME MF MQ MT NL PM PT RE SI SK SM TF VA XK YT",
	"FJD": "FJ", "FKP": "FK", "GBP": "GB GG GS IM JE", "GEL": "GE", "GHS": "GH", "GIP": "GI", "GMD": "GM", "GNF": "GN",
	"GTQ": "GT", "GYD": "GY", "HKD": "HK", "HNL": "HN", "HTG": "HT", "HUF": "HU", "IDR": "ID", "ILS": "IL PS", "INR": "IN",
	"IQD": "IQ", "IRR": "IR", "ISK": "IS", "JMD": "JM", "JOD": "JO", "JPY": "JP", "KES": "KE", "KGS": "KG", "KHR": "KH",
	"KMF": "KM", "KPW": "KP", "KRW": "KR", "KWD": "KW", "KYD": "KY", "KZT": "KZ", "LAK": "LA", "LBP": "LB", "LKR": "LK",
	"LRD": "LR", "LSL": "LS", "LYD": "LY", "MAD": "EH MA", "MDL": "MD", "MGA": "MG", "MKD": "MK", "MMK": "MM", "MNT": "MN",
	"MOP": "MO", "MRU": "MR", "MUR": "MU", "MVR": "MV", "MWK": "MW", "MXN": "MX", "MYR": "MY", "MZN": "MZ", "NAD": "NA",
	"NGN": "NG", "NIO": "NI", "NOK": "BV NO SJ", "NPR": "NP", "NZD": "CK NU NZ PN TK", "OMR": "OM", "PAB": "PA", "PEN": "PE",
	"PGK": "PG", "PHP": "PH", "PKR": "PK", "PLN": "PL", "PYG": "PY", "QAR": "QA", "RON": "RO", "RSD": "RS", "RUB": "RU",
	"RWF": "RW", "SAR": "SA", "SBD": "SB", "SCR": "SC", "SDG": "SD", "SEK": "SE", "SGD": "SG", "SHP": "SH", "SLE": "SL",
	"SOS": "SO", "SRD": "SR", "SSP": "SS", "STN": "ST", "SYP": "SY", "SZL": "SZ", "THB": "TH", "TJS": "TJ", "TMT": "TM",
	"TND": "TN", "TOP": "TO", "TRY": "TR", "TTD": "TT", "TWD": "TW", "TZS": "TZ", "UAH": "UA", "UGX": "UG",
	"USD": "AS BQ EC FM GU IO MH MP PR PW SV TC TL UM US VG VI", "UYU": "UY", "UZS": "UZ", "VES": "VE", "VND": "VN",
	"VUV": "VU", "WST": "WS", "XAF": "CF CG CM GA GQ TD", "XCD": "AG AI DM GD KN LC MS VC", "XCG": "CW SX",
	"XOF": "BF BJ CI GW ML NE SN TG", "XPF": "NC PF WF", "YER": "YE", "ZAR": "ZA", "ZMW": "ZM", "ZWG": "ZW",
}

// Regions whose weeks do not start on Monday, as the Unicode locale data has them. A Friday, which the
// app does not offer, counts as Saturday.
const (
	sundays = "AG AS BD BR BS BT BW BZ CA CO DM DO ET GT GU HK HN ID IL IN JM JP KE KH KR LA MH MM MO MT MX MZ NI NP " +
		"PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW"
	saturdays = "AF BH DJ DZ EG IQ IR JO KW LY MV OM QA SD SY"
)

// Region returns the region that the first of the languages with one names, such as "CH" for "de-CH",
// and "" when none does. Languages are written as browsers do, the first choice first.
func Region(languages []string) string {
	for _, language := range languages {
		parts := strings.FieldsFunc(language, func(r rune) bool { return r == '-' || r == '_' })
		for i, part := range parts {
			if len(part) == 1 {
				break // what follows is an extension or private, such as "u-ca-buddhist"
			}
			if i > 0 && len(part) == 2 && isLetters(part) {
				return strings.ToUpper(part)
			}
		}
	}
	return ""
}

func isLetters(text string) bool {
	for _, r := range strings.ToLower(text) {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// CurrencyOf returns the currency people in a region are paid in, or "" when nobody can say.
func CurrencyOf(region string) string {
	for code, regions := range moneyOf {
		if named(regions, region) {
			return code
		}
	}
	return ""
}

// WeekStartOf returns the first day of the week in a region, and Sunday, the app's own, without one.
func WeekStartOf(region string) prefs.WeekStart {
	switch {
	case region == "" || named(sundays, region):
		return prefs.WeekSunday
	case named(saturdays, region):
		return prefs.WeekSaturday
	default:
		return prefs.WeekMonday
	}
}

func named(regions, region string) bool {
	return len(region) == 2 && strings.Contains(" "+regions+" ", " "+region+" ")
}

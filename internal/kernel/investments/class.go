// SPDX-License-Identifier: MIT

package investments

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Class is what a holding is invested in.
type Class string

// The classes, in the order pages offer them. Unsorted means nobody has said.
const (
	Stocks      Class = "stocks"
	Bonds       Class = "bonds"
	MixedFunds  Class = "mixed"
	RealEstate  Class = "property"
	Commodities Class = "commodities"
	Crypto      Class = "crypto"
	Cash        Class = "cash"
	OtherClass  Class = "other"
	Unsorted    Class = ""
)

// Classes returns every class but Unsorted.
func Classes() []Class {
	return []Class{Stocks, Bonds, MixedFunds, RealEstate, Commodities, Crypto, Cash, OtherClass}
}

// classWords are the words people and brokers have for the classes, in small letters.
var classWords = map[string]Class{
	"stock": Stocks, "stocks": Stocks, "equity": Stocks, "equities": Stocks, "share": Stocks, "shares": Stocks,
	"bond": Bonds, "bonds": Bonds, "fixed": Bonds, "treasury": Bonds, "treasuries": Bonds,
	"mixed": MixedFunds, "balanced": MixedFunds, "blend": MixedFunds,
	"property": RealEstate, "estate": RealEstate, "reit": RealEstate, "reits": RealEstate,
	"commodity": Commodities, "commodities": Commodities, "gold": Commodities, "silver": Commodities,
	"crypto": Crypto, "cryptocurrency": Crypto, "cryptocurrencies": Crypto, "coin": Crypto, "coins": Crypto,
	"cash": Cash, "money": Cash,
}

// classOf reads a word for a class. Words for two classes mean a mixed fund, and a word that is
// none of them is OtherClass, because somebody did sort the holding.
func classOf(text string) Class {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return Unsorted
	}
	if slices.Contains(Classes(), Class(text)) {
		return Class(text)
	}
	found := OtherClass
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		class, ok := classWords[word]
		switch {
		case !ok || class == found:
		case found == OtherClass:
			found = class
		default:
			return MixedFunds
		}
	}
	return found
}

var securityClasses = map[domain.SecurityType]Class{
	domain.SecurityStock: Stocks, domain.SecurityBond: Bonds, domain.SecurityCrypto: Crypto, domain.SecurityCash: Cash,
}

var units = map[domain.SecurityType]Unit{
	domain.SecurityStock: SharesUnit, domain.SecurityETF: SharesUnit, domain.SecurityMutualFund: SharesUnit,
	domain.SecurityCrypto: CoinsUnit, domain.SecurityOption: ContractsUnit,
}

func (h held) option() bool { return h.SecurityType == domain.SecurityOption }

// setOption says whether a holding is an option. One that is none any more has no type.
func (h *held) setOption(option bool, expires time.Time) {
	class := h.class()
	h.Expires = time.Time{}
	switch {
	case option:
		h.SecurityType, h.Expires = domain.SecurityOption, dayOf(expires)
	case h.option():
		h.SecurityType = ""
	}
	h.setClass(class) // the type said it until now
}

// class is what a holding is invested in. The older type of a security fills it in where nobody has
// said, as far as it says anything: a fund can hold everything.
func (h held) class() Class {
	if class := classOf(h.AssetClass); class != Unsorted {
		return class
	}
	return securityClasses[h.SecurityType]
}

// setClass changes the class of a holding. The word that is stored stays while it means the same.
func (h *held) setClass(class Class) {
	if h.class() == class {
		return
	}
	h.AssetClass = string(class)
	if class == Unsorted && !h.option() {
		h.SecurityType = ""
	}
}

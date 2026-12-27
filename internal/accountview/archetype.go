// SPDX-License-Identifier: MIT

package accountview

import (
	"fmt"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Archetype classifies an account by its financial behavior so monthly-bill
// accounts, revolving monthly-statement cards, fixed installment loans,
// retirement accounts, investments, held assets, and cash accounts each present
// distinct visual styling and type-appropriate at-a-glance specs.
type Archetype string

const (
	ArchetypeCash       Archetype = "cash"
	ArchetypeRetirement Archetype = "retirement"
	ArchetypeInvest     Archetype = "invest"
	ArchetypeHeld       Archetype = "held"
	ArchetypeBill       Archetype = "bill"
	ArchetypeRevolving  Archetype = "revolving"
	ArchetypeLoan       Archetype = "loan"
)

// UtilizationTone classifies a revolving credit account's limit usage.
type UtilizationTone string

const (
	UtilToneOK     UtilizationTone = "ok"
	UtilToneWarn   UtilizationTone = "warn"
	UtilToneDanger UtilizationTone = "danger"
)

// AccountProfile carries the pure-Go visual classification and type-specific
// at-a-glance metadata for one account row.
type AccountProfile struct {
	Archetype Archetype
	// RowClass is the CSS tone modifier ("is-cash", "is-bill", "is-revolving", "is-loan", …).
	RowClass string
	// BadgeKey is an optional i18n key for the archetype pill (empty for everyday cash).
	BadgeKey string
	// BadgeTone is the semantic pill tone class ("cash", "retirement", "invest", "held", "bill", "revolving", "loan").
	BadgeTone string

	// Revolving credit utilization (CreditCard / LineOfCredit with CreditLimit > 0).
	HasUtilization bool
	UtilPct        int
	UtilBarWidth   int
	UtilTone       UtilizationTone
	CreditLimit    money.Money

	// Payment / rate / schedule facts surfaced according to account archetype.
	HasMinPayment bool
	MinPayment    money.Money
	HasAPR        bool
	APRText       string
	HasAPY        bool
	APYText       string
	DueDay        int
	DueOrdinal    string
	TermMonths    int
	HasMonthlySav bool
	MonthlySav    money.Money
}

// BuildAccountProfile classifies a domain.Account and extracts only the
// type-relevant at-a-glance facts for that archetype.
func BuildAccountProfile(a domain.Account, displayBalance money.Money) AccountProfile {
	var p AccountProfile
	switch {
	case a.Type == domain.TypeUtilities:
		p.Archetype = ArchetypeBill
		p.RowClass = "is-bill"
		p.BadgeKey = "accountsGlance.typeBill"
		p.BadgeTone = "bill"
		if a.MinPayment.Amount > 0 {
			p.HasMinPayment = true
			p.MinPayment = a.MinPayment
		}
		if a.DueDayOfMonth >= 1 && a.DueDayOfMonth <= 31 {
			p.DueDay = a.DueDayOfMonth
			p.DueOrdinal = dayOrdinal(a.DueDayOfMonth)
		}

	case a.Type.IsRevolving():
		p.Archetype = ArchetypeRevolving
		p.RowClass = "is-revolving"
		p.BadgeKey = "accountsGlance.typeRevolving"
		p.BadgeTone = "revolving"
		owed := reconcile.OwedMinor(displayBalance.Amount)
		if pct, ok, err := carduse.Percent(owed, a.CreditLimit.Amount); err == nil && ok {
			p.HasUtilization = true
			p.UtilPct = pct
			p.UtilBarWidth = pct
			if p.UtilBarWidth > 100 {
				p.UtilBarWidth = 100
			}
			p.CreditLimit = a.CreditLimit
			switch {
			case pct >= 75:
				p.UtilTone = UtilToneDanger
				p.RowClass = "is-revolving is-revolving-high"
			case pct >= 30:
				p.UtilTone = UtilToneWarn
			default:
				p.UtilTone = UtilToneOK
			}
		}
		if a.MinPayment.Amount > 0 {
			p.HasMinPayment = true
			p.MinPayment = a.MinPayment
		}
		if apr, ok := a.RateAPR(); ok {
			p.HasAPR = true
			p.APRText = formatRatePct(apr)
		}
		if a.DueDayOfMonth >= 1 && a.DueDayOfMonth <= 31 {
			p.DueDay = a.DueDayOfMonth
			p.DueOrdinal = dayOrdinal(a.DueDayOfMonth)
		}

	case a.Type.IsInstallment() || a.Class == domain.ClassLiability:
		p.Archetype = ArchetypeLoan
		p.RowClass = "is-loan"
		if a.Type == domain.TypeMortgage {
			p.BadgeKey = "accountsGlance.typeMortgage"
		} else {
			p.BadgeKey = "accountsGlance.typeLoan"
		}
		p.BadgeTone = "loan"
		if a.MinPayment.Amount > 0 {
			p.HasMinPayment = true
			p.MinPayment = a.MinPayment
		}
		if apr, ok := a.RateAPR(); ok {
			p.HasAPR = true
			p.APRText = formatRatePct(apr)
		}
		if a.DueDayOfMonth >= 1 && a.DueDayOfMonth <= 31 {
			p.DueDay = a.DueDayOfMonth
			p.DueOrdinal = dayOrdinal(a.DueDayOfMonth)
		}
		if a.TermMonths > 0 {
			p.TermMonths = a.TermMonths
		}

	case a.Type == domain.TypeRetirement:
		p.Archetype = ArchetypeRetirement
		p.RowClass = "is-retirement"
		p.BadgeKey = "accountsGlance.typeRetirement"
		p.BadgeTone = "retirement"
		if a.MonthlySavings.Amount > 0 {
			p.HasMonthlySav = true
			p.MonthlySav = a.MonthlySavings
		}

	case a.Type == domain.TypeInvestment || a.Type == domain.TypeCrypto:
		p.Archetype = ArchetypeInvest
		p.RowClass = "is-invest"
		p.BadgeKey = "accountsGlance.typeInvest"
		p.BadgeTone = "invest"
		if a.MonthlySavings.Amount > 0 {
			p.HasMonthlySav = true
			p.MonthlySav = a.MonthlySavings
		}

	case a.Type == domain.TypeProperty || a.Type == domain.TypeVehicle || a.Type == domain.TypeOther:
		p.Archetype = ArchetypeHeld
		p.RowClass = "is-held"
		p.BadgeKey = "accountsGlance.typeHeld"
		p.BadgeTone = "held"

	default:
		p.Archetype = ArchetypeCash
		p.RowClass = "is-cash"
		p.BadgeTone = "cash"
		if a.APY > 0 {
			p.HasAPY = true
			p.APYText = formatRatePct(a.APY)
		}
		if a.MonthlySavings.Amount > 0 {
			p.HasMonthlySav = true
			p.MonthlySav = a.MonthlySavings
		}
	}
	return p
}

// FormatLimitShort formats a money amount in compact accounting format for inline chips.
func FormatLimitShort(m money.Money) string {
	return money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), currency.Symbol(m.Currency))
}

func formatRatePct(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func dayOrdinal(d int) string {
	if d%100 >= 11 && d%100 <= 13 {
		return fmt.Sprintf("%dth", d)
	}
	switch d % 10 {
	case 1:
		return fmt.Sprintf("%dst", d)
	case 2:
		return fmt.Sprintf("%dnd", d)
	case 3:
		return fmt.Sprintf("%drd", d)
	default:
		return fmt.Sprintf("%dth", d)
	}
}

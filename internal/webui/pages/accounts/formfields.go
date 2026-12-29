// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// setText writes a word into a field with a type of its own.
func setText[T ~string](to *T, word string) { *to = T(word) }

// The types a form treats on their own.
const (
	otherType     = "other"
	utilitiesType = "utilities"
)

// kindGroup are the types of account under one kind, in the order of the lists.
type kindGroup struct {
	kind  string
	debt  bool
	types []string
}

// kinds are what an account can be. Bills have a page of their own by now, so "utilities" is not
// here: only an account that already is one keeps it.
var kinds = []kindGroup{
	{kind: "cash", types: []string{"checking", "debit", "savings", "cash"}},
	{kind: "cards", debt: true, types: []string{"credit_card", "line_of_credit"}},
	{kind: "loans", debt: true, types: []string{"loan", "personal_loan", "mortgage"}},
	{kind: "invested", types: []string{"investment", "retirement", "crypto"}},
	{kind: "property", types: []string{"property", "vehicle"}},
	{kind: "other", types: []string{otherType}},
}

// selectInput renders an always-selected dropdown without an empty placeholder option.
func selectInput(m *validate.TypedForm[draft], field widgets.Field, get func(draft) string, set func(*draft, string), opts []kit.Option) widgets.FormField[draft] {
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

// kind offers the types the account can still have. One with transactions stays on its side,
// because they would read the other way round.
func (f accountForm) kind(m *validate.TypedForm[draft]) widgets.FormField[draft] {
	was, debt := string(f.Type), string(f.Class()) == "liability"
	var out []kit.Option
	for _, group := range kinds {
		if f.KindFixed && group.debt != debt && group.kind != otherType {
			continue
		}
		types := group.types
		if group.kind == otherType && was == utilitiesType {
			types = append([]string{utilitiesType}, types...)
		}
		for _, name := range types {
			out = append(out, kit.Option{Value: name, Label: kit.Msg("web.accounts.type." + name), Group: kit.Msg("web.accounts.kind." + group.kind)})
		}
	}
	field := widgets.Field{Name: "type", Label: kit.Msg("web.accounts.form.kind")}
	if f.KindFixed {
		field.Help = kit.Msg("web.accounts.form.kindFixed")
	}
	return selectInput(m, field, func(d draft) string { return string(d.Type) }, func(d *draft, v string) { setText(&d.Type, v) }, out)
}

// only hides a field from accounts it says nothing about.
func only(m *validate.TypedForm[draft], when func(draft) bool) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return !when(m.Value(t)) }
}

func owned(d draft) bool { return !d.owed() }

// property is a house or a car: it is worth something, and holds no money that earns interest or is locked.
func property(d draft) bool { return ofKind("property")(d) }

// ofKind reports whether the type of an account belongs to one of the kinds.
func ofKind(names ...string) func(draft) bool {
	return func(d draft) bool {
		return slices.ContainsFunc(kinds, func(group kindGroup) bool {
			return slices.Contains(names, group.kind) && slices.Contains(group.types, string(d.Type))
		})
	}
}

// isKnownType reports whether name is one of the account types offered when adding an account.
func isKnownType(name string) bool {
	return slices.ContainsFunc(kinds, func(group kindGroup) bool {
		return slices.Contains(group.types, name)
	})
}

func amountIn(m *validate.TypedForm[draft], field widgets.Field) widgets.FormField[draft] {
	return design.AmountInput(m, field, func(d draft) *money.Money { return d.Amount }, func(d *draft, v *money.Money) { d.Amount = v }, currencyOf)
}

func currencyOf(d draft) string { return d.Currency }

// limit is an amount the kernel keeps as zero when there is none.
func limit(m *validate.TypedForm[draft], field widgets.Field, at func(*draft) *money.Money) widgets.FormField[draft] {
	return design.AmountInput(m, field, func(d draft) *money.Money {
		if amount := *at(&d); !amount.IsZero() {
			return &amount
		}
		return nil
	}, func(d *draft, v *money.Money) {
		if *at(d) = (money.Money{}); v != nil {
			*at(d) = *v
		}
	}, currencyOf)
}

// count is a number the kernel keeps as zero when there is none.
func count(m *validate.TypedForm[draft], field widgets.Field, at func(*draft) *int) widgets.FormField[draft] {
	return design.NumberInput(m, field, func(d draft) *int {
		if number := *at(&d); number != 0 {
			return &number
		}
		return nil
	}, func(d *draft, v *int) {
		if *at(d) = 0; v != nil {
			*at(d) = *v
		}
	})
}

// readRate reads a percentage with up to six decimals. One beyond every sum is handed on as a very large one, for
// the kernel to say which rates there are.
func readRate(text string) (*float64, error) {
	if text = strings.TrimSpace(text); text == "" {
		return nil, nil
	}
	parsed, err := money.ParseRate(text)
	if err != nil {
		return nil, err
	}
	steps, err := parsed.Of(1_000_000, money.RoundHalfAwayFromZero)
	if err != nil {
		value := float64(parsed.Sign()) * math.MaxInt64 // float: it only has to be beyond every rate
		return &value, nil
	}
	value := float64(steps) / 1_000_000 // float: accounts.Draft stores rate percentages as float64
	return &value, nil
}

// rate is a percentage a year with all its decimals: banks quote 4.125%, and design.PercentInput
// keeps two.
func rate(m *validate.TypedForm[draft], field widgets.Field, get func(draft) *float64, set func(*draft, *float64)) widgets.FormField[draft] {
	field.Kind = widgets.FieldNumber
	field.Validate = func(text string, _ func(string) string) kit.Text {
		if _, err := readRate(text); err != nil {
			return kit.Msg("wg.err.number")
		}
		return kit.Text{}
	}
	typed := validate.RegisterFieldEqual(m, field.Name, rx.NewLens(get, set), func(a, b *float64) bool { return a == b || a != nil && b != nil && *a == *b })
	return widgets.FormField[draft]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(
		readRate,
		func(value *float64) string {
			if value == nil {
				return ""
			}
			parsed, err := money.RateOf(*value)
			if err != nil {
				return ""
			}
			return parsed.Decimal(6)
		}))}
}

// growth is a rate the kernel keeps as zero when there is none.
func growth(m *validate.TypedForm[draft], field widgets.Field, at func(*draft) *float64) widgets.FormField[draft] {
	return rate(m, field, func(d draft) *float64 {
		if value := *at(&d); value != 0 {
			return &value
		}
		return nil
	}, func(d *draft, v *float64) {
		if *at(d) = 0; v != nil {
			*at(d) = *v
		}
	})
}

func aprDiffers(a, b *float64) bool { // float: accounts.Draft stores rate percentages as float64
	if a == nil || b == nil {
		return a != b
	}
	return *a != *b
}

// debtFields are what a debt has to say to be planned with.
func (f accountForm) debtFields(ctx context.Context, m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	field := func(name, key string, when func(draft) bool) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.accounts.form." + key), Hidden: only(m, when)}
	}
	yearly := field("apr", "rate", draft.owed)
	if f.NextRate != nil {
		yearly.Help = kit.Msg("web.loans.form.rateNext", i18n.Str("day", design.Day(ctx, f.RateBegins, f.Today)), i18n.Str("rate", design.RateText(*f.NextRate)))
	}
	out := []widgets.FormField[draft]{
		limit(m, field("credit-limit", "limit", ofKind("cards")), func(d *draft) *money.Money { return &d.CreditLimit }),
		rate(m, yearly, func(d draft) *float64 { return d.APR }, func(d *draft, v *float64) { d.APR = v }),
	}
	if !f.adds && (f.HasBookedInterest || f.PaidAtZero) {
		changedRate := func(t *rx.Track, _ func(string) string) bool {
			d := m.Value(t)
			return !d.owed() || !aprDiffers(d.APR, f.APR)
		}
		needsDay := func(t *rx.Track, _ func(string) string) bool {
			d := m.Value(t)
			return !d.owed() || !aprDiffers(d.APR, f.APR) || d.RateKind != accounts.RateChanged
		}
		out = append(out,
			design.ChoiceInput(m, widgets.Field{Name: "rateKind", Label: kit.Msg("web.loans.form.rateKind"), Hidden: changedRate},
				func(d draft) string { return string(d.RateKind) },
				func(d *draft, v string) {
					d.RateKind = accounts.RateKind(v)
					if d.RateKind == accounts.RateChanged && d.RateFrom.IsZero() {
						d.RateFrom = f.Today
					}
				},
				[]kit.Option{
					{Value: string(accounts.RateWasWrong), Label: kit.Msg("web.loans.form.rateKind.wrong")},
					{Value: string(accounts.RateChanged), Label: kit.Msg("web.loans.form.rateKind.changed")},
				}),
			design.DayInput(m, widgets.Field{Name: "rateFrom", Label: kit.Msg("web.loans.form.rateFrom"), Help: kit.Msg("web.loans.form.rateFrom.help"), Hidden: needsDay},
				func(d draft) time.Time { return d.RateFrom },
				func(d *draft, v time.Time) { d.RateFrom = v }),
		)
	}
	least := field("min-payment", "minimum", draft.owed)
	if f.MinPayment.IsPositive() {
		least.Help = kit.Msg("web.accounts.form.minimum.help")
	}
	return append(out,
		limit(m, least, func(d *draft) *money.Money { return &d.MinPayment }),
		count(m, field("due-day", "due", draft.owed), func(d *draft) *int { return &d.DueDay }),
	)
}

// rare are the fields few people need.
func (f accountForm) rare(ctx context.Context, m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	field := func(name, key string, when func(draft) bool) widgets.Field {
		out := widgets.Field{Name: name, Label: kit.Msg("web.accounts.form." + key)}
		if when != nil {
			out.Hidden = only(m, when)
		}
		return out
	}
	// What was filled in once is always there to be changed, also where nobody would be asked for it.
	growing := func(d draft) bool { return owned(d) && (!ofKind("cash")(d) || f.ExpectedReturn != 0) }
	earning := func(d draft) bool { return owned(d) && (!property(d) || f.APY != 0) }
	locked := func(d draft) bool { return owned(d) && (!property(d) || !f.LockUntil.IsZero()) }
	out := []widgets.FormField[draft]{
		f.currency(m),
		count(m, field("statement-day", "closes", draft.owed), func(d *draft) *int { return &d.StatementDay }),
		design.TextInput(m, field("lender", "lender", draft.owed), func(d draft) string { return d.Lender }, func(d *draft, v string) { d.Lender = v }),
		growth(m, field("apy", "yield", earning), func(d *draft) *float64 { return &d.APY }),
		growth(m, field("expected-return", "growth", growing), func(d *draft) *float64 { return &d.ExpectedReturn }),
		design.DayInput(m, field("lock-until", "locked", locked), func(d draft) time.Time { return d.LockUntil }, func(d *draft, v time.Time) { d.LockUntil = v }),
	}
	if !f.adds {
		start := field("opening", "start", nil)
		start.Help = kit.Msg("web.accounts.form.startHelp")
		out = append(out, amountIn(m, start), design.ChoiceInput(m, field("way", "startWay", func(d draft) bool { return d.owed() && d.Amount != nil }),
			func(d draft) string { return d.Way }, func(d *draft, v string) { d.Way = v }, ways()))
	}
	out = append(out, f.shares(ctx, m)...)
	out = append(out,
		design.SwitchInput(m, field("exclude-net-worth", "uncounted", nil), func(d draft) bool { return d.ExcludeNetWorth }, func(d *draft, v bool) { d.ExcludeNetWorth = v }),
		count(m, field("revalue-days", "every", func(d draft) bool { return !d.FreshnessExempt }), func(d *draft) *int { return &d.RevalueDays }),
		design.SwitchInput(m, field("freshness-exempt", "never", nil), func(d draft) bool { return d.FreshnessExempt }, func(d *draft, v bool) { d.FreshnessExempt = v }),
		design.TextInput(m, field("beneficiary", "heir", nil), func(d draft) string { return d.BeneficiaryNote }, func(d *draft, v string) { d.BeneficiaryNote = v }),
	)
	notes := field("notes", "notes", nil)
	notes.Kind = widgets.FieldTextarea
	out = append(out, design.TextInput(m, notes, func(d draft) string { return d.Notes }, func(d *draft, v string) { d.Notes = v }))
	return append(out, design.CustomInputs(m, f.own(), func(d draft) map[string]any { return d.Custom }, func(d *draft, v map[string]any) { d.Custom = v })...)
}

func (f accountForm) currency(m *validate.TypedForm[draft]) widgets.FormField[draft] {
	field := widgets.Field{Name: "currency", Label: kit.Msg("web.accounts.form.currency")}
	if f.CurrencyFixed {
		field.Disabled, field.Help = func(*rx.Track) bool { return true }, kit.Msg("web.accounts.form.currencyFixed")
	}
	out := make([]kit.Option, len(f.Currencies))
	for i, code := range f.Currencies {
		out[i] = kit.Option{Value: code, Label: kit.Lit(code)}
	}
	return selectInput(m, field, func(d draft) string { return d.Currency }, func(d *draft, v string) { d.Currency = v }, out)
}

// shares are how much of an account belongs to each member. The kernel says what is wrong with them
// under one name, so the first field carries it.
func (f accountForm) shares(ctx context.Context, m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	if len(f.Owners) <= 2 {
		return nil
	}
	split := func(d draft) bool { return d.OwnerID == household || len(d.Shares) > 0 }
	var out []widgets.FormField[draft]
	for _, owner := range f.Owners {
		if owner.ID == household {
			continue
		}
		name := "owner-shares"
		if len(out) > 0 {
			name += "." + owner.ID
		}
		field := widgets.Field{Name: name, Label: kit.Lit(i18n.T(ctx, "web.accounts.form.share", design.Named("member", owner.Name))), Hidden: only(m, split)}
		out = append(out, design.NumberInput(m, field, func(d draft) *int {
			if share, ok := d.Shares[owner.ID]; ok {
				return &share
			}
			return nil
		}, func(d *draft, v *int) { d.Shares = withShare(d.Shares, owner.ID, v) }))
	}
	return out
}

// withShare returns the shares with one of them changed. No shares at all means that the account is
// not split.
func withShare(before map[string]int, memberID string, share *int) map[string]int {
	after := maps.Clone(before)
	if after == nil {
		after = map[string]int{}
	}
	if delete(after, memberID); share != nil {
		after[memberID] = *share
	}
	if len(after) == 0 {
		return nil
	}
	return after
}

// own are the household's own fields for accounts.
func (f accountForm) own() []design.CustomField {
	out := make([]design.CustomField, len(f.Fields))
	for i, field := range f.Fields {
		out[i] = design.CustomField{Key: field.Key, Label: field.Label, Kind: string(field.Type), Options: field.Options, Required: field.Required}
	}
	return out
}

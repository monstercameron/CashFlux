// SPDX-License-Identifier: MIT

package activity

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// contents are the parts of a record at one moment, by the names they are stored under. The second
// result is false when nobody can say what a part was. A part that was not there is nil.
type contents func(part string) (json.RawMessage, bool)

func stored(raw json.RawMessage) (contents, bool) {
	var parts map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || parts == nil {
		return nil, false
	}
	return func(part string) (json.RawMessage, bool) { return parts[part], true }, true
}

// detail is a part of a record that has a name on a page.
type detail struct {
	part string
	key  FieldKey
	// read turns the stored part into a value of Field. Nil is an empty one.
	read func(h *household, part json.RawMessage, of contents) any
}

// details are the named parts of a kind of record by table, the most telling first.
var details = map[string][]detail{
	kernel.Transactions.Table(): {
		{"amount", FieldAmount, booked}, {"payee", FieldPayee, text}, {"desc", FieldName, text}, {"date", FieldDay, day},
		{"categoryId", FieldCategory, named(kernel.Categories.Table())}, {"splits", FieldSplit, count},
		{"accountId", FieldAccount, named(kernel.Accounts.Table())}, {"transferAccountId", FieldToAccount, named(kernel.Accounts.Table())},
		{"memberId", FieldMember, named(kernel.Members.Table())}, {"cleared", FieldCleared, yes}, {"excludeFromReports", FieldInReports, no},
		{"tags", FieldTags, list}, {"note", FieldNote, text},
	},
	kernel.Accounts.Table(): {
		{"openingBalance", FieldOpening, opening}, {"name", FieldName, text}, {"creditLimit", FieldCreditLimit, amountIfAny},
		{"interestRateApr", FieldRate, percent}, {"minPayment", FieldMinimum, amountIfAny}, {"currency", FieldCurrency, text},
		{"ownerId", FieldMember, named(kernel.Members.Table())}, {"archived", FieldArchived, yes}, {"notes", FieldNote, text},
	},
	kernel.Recurring.Table(): {
		{"amount", FieldAmount, amount}, {"label", FieldName, text}, {"cadence", FieldRepeats, text}, {"nextDue", FieldDue, day},
		{"accountId", FieldAccount, named(kernel.Accounts.Table())}, {"paysAccountId", FieldToAccount, named(kernel.Accounts.Table())}, {"categoryId", FieldCategory, named(kernel.Categories.Table())},
	},
	kernel.Budgets.Table(): {
		{"limit", FieldAmount, amount}, {"name", FieldName, text}, {"period", FieldPeriod, text},
		{"categoryId", FieldCategory, named(kernel.Categories.Table())}, {"ownerId", FieldMember, named(kernel.Members.Table())}, {"notes", FieldNote, text},
	},
	kernel.Goals.Table(): {
		{"currentAmount", FieldAmount, amount}, {"targetAmount", FieldTarget, amountIfAny}, {"name", FieldName, text}, {"targetDate", FieldTargetDay, day},
		{"accountId", FieldAccount, named(kernel.Accounts.Table())}, {"ownerId", FieldMember, named(kernel.Members.Table())},
		{"doneAt", FieldDone, happened}, {"archived", FieldArchived, yes}, {"notes", FieldNote, text},
	},
	kernel.Tasks.Table(): {
		{"status", FieldDone, done}, {"title", FieldName, text}, {"due", FieldDue, day}, {"priority", FieldPriority, text},
		{"recurrence", FieldRepeats, text}, {"memberId", FieldMember, named(kernel.Members.Table())}, {"notes", FieldNote, text},
	},
	kernel.Events.Table():     {{"start", FieldDay, day}, {"name", FieldName, text}, {"note", FieldNote, text}},
	kernel.Categories.Table(): {{"name", FieldName, text}, {"parentId", FieldCategory, named(kernel.Categories.Table())}},
	kernel.Rules.Table(): {
		{"SetCategoryID", FieldCategory, named(kernel.Categories.Table())}, {"SetBillAccountID", FieldAccount, named(kernel.Accounts.Table())},
		{"SetMemberID", FieldMember, named(kernel.Members.Table())}, {"SetTags", FieldTags, list}, {"RenameDesc", FieldName, text},
	},
	kernel.Workflows.Table(): {{"name", FieldName, text}},
	kernel.Documents.Table(): {{"filename", FieldName, text}, {"accountId", FieldAccount, named(kernel.Accounts.Table())}},
	kernel.Artifacts.Table(): {{"name", FieldName, text}},
	kernel.Members.Table():   {{"role", FieldRole, memberRole}, {"name", FieldName, text}},

	kernel.CustomPages.Table():  {{"name", FieldName, text}},
	kernel.Molecules.Table():    {{"title", FieldName, text}, {"name", FieldFormulaName, text}},
	kernel.Formulas.Table():     {{"name", FieldName, text}},
	kernel.PayeeAliases.Table(): {{"display", FieldName, text}, {"rawPayee", FieldPayee, text}},
	kernel.CustomFields.Table(): {{"label", FieldName, text}},
	kernel.Institutions.Table(): {{"name", FieldName, text}},
	settingsTable:               {{"baseCurrency", FieldCurrency, text}},
}

// silent are parts that only follow another one, so that they are no detail of their own.
var silent = map[string][]string{
	kernel.Transactions.Table(): {"clearedAt"}, kernel.Accounts.Table(): {"balanceAsOf", "knownSince", "pastPayments", "statementSince", "saidBalances"},
	kernel.Budgets.Table(): {"limitHistory", "periodHistory", "gridHistory"}, kernel.Tasks.Table(): {"doneAt"},
	kernel.Recurring.Table(): {"pastAmounts", "pastCategories", "pastAccounts", "spreadSpans"},
	settingsTable:            {"fxUpdatedAt", "pastRates"},
}

func read[T any](part json.RawMessage) (T, bool) {
	var value T
	ok := part != nil && json.Unmarshal(part, &value) == nil
	return value, ok
}

func text(_ *household, part json.RawMessage, _ contents) any {
	if value, _ := read[string](part); strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return nil
}

// memberRole treats the empty default member role as RoleAdmin ("Can edit").
func memberRole(_ *household, part json.RawMessage, _ contents) any {
	if value, _ := read[string](part); strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return string(domain.RoleAdmin)
}

func list(_ *household, part json.RawMessage, _ contents) any {
	if values, _ := read[[]string](part); len(values) > 0 {
		return strings.Join(values, ", ")
	}
	return nil
}

func count(_ *household, part json.RawMessage, _ contents) any {
	if values, _ := read[[]json.RawMessage](part); len(values) > 0 {
		return len(values)
	}
	return nil
}

func yes(_ *household, part json.RawMessage, _ contents) any {
	value, _ := read[bool](part)
	return value
}

func no(_ *household, part json.RawMessage, _ contents) any {
	value, _ := read[bool](part)
	return !value
}

func done(_ *household, part json.RawMessage, _ contents) any {
	value, _ := read[domain.TaskStatus](part)
	return value == domain.StatusDone
}

func happened(_ *household, part json.RawMessage, _ contents) any {
	value, _ := read[time.Time](part)
	return !value.IsZero()
}

func day(_ *household, part json.RawMessage, _ contents) any {
	if value, _ := read[time.Time](part); !value.IsZero() {
		return dateutil.CalendarDayUTC(value)
	}
	return nil
}

func amount(_ *household, part json.RawMessage, _ contents) any {
	if value, ok := read[money.Money](part); ok && value.Currency != "" {
		return value
	}
	return nil
}

// amountIfAny reads an amount for which zero means that there is none.
func amountIfAny(h *household, part json.RawMessage, of contents) any {
	if value, ok := amount(h, part, of).(money.Money); ok && !value.IsZero() {
		return value
	}
	return nil
}

func percent(_ *household, part json.RawMessage, _ contents) any {
	if value, ok := read[float64](part); ok { // float: an interest rate as it is stored
		if rate, err := money.Percent(value); err == nil {
			return rate
		}
	}
	return nil
}

func named(table string) func(*household, json.RawMessage, contents) any {
	return func(h *household, part json.RawMessage, _ contents) any {
		id, _ := read[string](part)
		if id == "" || id == domain.GroupOwnerID {
			return nil
		}
		if name := h.nameOf(table, id); name != "" {
			return name
		}
		return nil
	}
}

// booked reads the amount of a transaction as a person reads it: what is spent is negative, also in
// an account of a debt that is stored the other way around.
func booked(h *household, part json.RawMessage, of contents) any {
	value, ok := amount(h, part, of).(money.Money)
	if !ok {
		return nil
	}
	id, known := of("accountId")
	if !known {
		return unknown
	}
	accountID, _ := read[string](id)
	account, exists := h.accounts[accountID]
	if !exists {
		account = h.removedAccount(accountID)
	}
	return money.New(reconcile.Stated(value.Amount, reconcile.ConventionFor(account)), value.Currency)
}

// opening reads an opening balance, where money owed is negative.
func opening(h *household, part json.RawMessage, of contents) any {
	value, ok := amount(h, part, of).(money.Money)
	if !ok {
		return nil
	}
	account := domain.Account{OpeningBalance: value}
	for name, to := range map[string]any{"class": &account.Class, "type": &account.Type, "liabilitySign": &account.LiabilitySign} {
		raw, known := of(name)
		if !known {
			return unknown
		}
		if raw != nil && json.Unmarshal(raw, to) != nil {
			return unknown
		}
	}
	return money.New(reconcile.Stated(value.Amount, reconcile.ConventionFor(account)), value.Currency)
}

// unknown stands for a value nobody can tell any more.
var unknown = new(struct{ _ byte })

// removedAccount returns an account as it was when it was removed.
func (h *household) removedAccount(id string) domain.Account {
	var account domain.Account
	for _, e := range h.on(record{kernel.Accounts.Table(), id}) {
		if change, _ := changeOf(e, record{kernel.Accounts.Table(), id}); change.Removed() && json.Unmarshal(change.Record, &account) == nil {
			return account
		}
	}
	return domain.Account{}
}

// leftBy returns the parts of a record as a change left them. Only what changed is recorded, so the
// rest is read from what came later: the next change to the part, the record that was removed, or
// the record of today. A gap in between, such as a change of another device at the same time, means
// that nobody can say.
func (h *household) leftBy(e entry, change auditlog.RecordChange) (contents, error) {
	key := record{change.Table, change.ID}
	later := []entry{}
	for _, other := range h.on(key) { // newest first
		if !other.Later(e) {
			break
		}
		later = append(later, other)
	}
	slices.Reverse(later)
	earlier := make(map[string]auditlog.FieldValues) // parts by their next change
	dropped := make(map[string]bool)
	last := change
	for _, other := range later {
		next, _ := changeOf(other, key)
		if next.Before != last.After {
			return partsOnly(earlier, dropped, nil), nil
		}
		if next.Removed() {
			rest, _ := stored(next.Record)
			return partsOnly(earlier, dropped, rest), nil
		}
		for _, field := range next.Fields {
			if _, seen := earlier[field.Key]; !seen {
				earlier[field.Key], dropped[field.Key] = field, other.Dropped
			}
		}
		for _, hidden := range next.Hidden {
			if _, seen := earlier[hidden]; !seen {
				earlier[hidden], dropped[hidden] = auditlog.FieldValues{Key: hidden}, true
			}
		}
		last = next
	}
	raw, untouched, err := kernel.Recorded(h.r, last)
	if err != nil {
		return nil, err
	}
	var rest contents
	if untouched {
		rest, _ = stored(raw)
	}
	return partsOnly(earlier, dropped, rest), nil
}

func partsOnly(earlier map[string]auditlog.FieldValues, dropped map[string]bool, rest contents) contents {
	return func(part string) (json.RawMessage, bool) {
		if field, ok := earlier[part]; ok {
			return field.Before, !dropped[part]
		}
		if rest == nil {
			return nil, false
		}
		return rest(part)
	}
}

// sides returns the parts of a record before a change and after it. Before is nil when the change added
// the record or nobody can say, and after when it removed it.
func (h *household) sides(e entry, change auditlog.RecordChange) (before, after contents, err error) {
	if change.Removed() && !change.Added() { // an entry of another device can lack both checks
		before, _ = stored(change.Record)
		return before, nil, nil
	}
	left, err := h.leftBy(e, change)
	if err != nil || change.Added() {
		return nil, left, err
	}
	values := make(map[string]auditlog.FieldValues, len(change.Fields))
	for _, field := range change.Fields {
		values[field.Key] = field
	}
	side := func(pick func(auditlog.FieldValues) json.RawMessage) contents {
		return func(part string) (json.RawMessage, bool) {
			if field, ok := values[part]; ok {
				return pick(field), !e.Dropped
			}
			return left(part)
		}
	}
	return side(func(f auditlog.FieldValues) json.RawMessage { return f.Before }), side(func(f auditlog.FieldValues) json.RawMessage { return f.After }), nil
}

// fields returns the named details a change made in one record, and how many others there were.
func (h *household) fields(e entry, change auditlog.RecordChange) (named []Field, others int, err error) {
	before, after, err := h.sides(e, change)
	went, came := hides(change)
	switch {
	case err != nil:
		return nil, 0, err
	case change.Added(), came && after != nil:
		named = h.whole(change.Table, after, func(value any) Field { return Field{Now: value} })
		if change.Table == settingsTable {
			if rate, ok := exchange(after, nil); ok {
				named = append([]Field{rate.Field}, named...)
			}
		}
		return named, 0, nil
	case before == nil:
		return nil, 0, nil
	case change.Removed(), went:
		return h.whole(change.Table, before, func(value any) Field { return Field{Before: value} }), 0, nil
	}
	parts := make([]string, len(change.Fields))
	for i, field := range change.Fields {
		parts[i] = field.Key
	}
	named, others = h.differing(change.Table, parts, after, before)
	return named, others + len(change.Hidden), nil
}

// whole returns the details of a record that came or went, without those that are empty or as usual.
func (h *household) whole(table string, of contents, field func(value any) Field) []Field {
	var out []Field
	for _, d := range details[table] {
		part, known := of(d.part)
		if !known {
			continue
		}
		value := d.read(h, part, of)
		if value == nil || value == false || value == unknown || d.key == FieldInReports && value == true {
			continue
		}
		f := field(value)
		f.Key = d.key
		out = append(out, f)
	}
	return out
}

// differing returns the details among the parts, now and before, and how many parts have no name or no
// value that anybody can tell.
func (h *household) differing(table string, parts []string, now, before contents) (named []Field, others int) {
	left := make(map[string]bool, len(parts))
	for _, part := range parts {
		left[part] = !slices.Contains(silent[table], part)
	}
	for _, d := range details[table] {
		if !left[d.part] {
			continue
		}
		partNow, knownNow := now(d.part)
		partBefore, knownBefore := before(d.part)
		if !knownNow || !knownBefore {
			continue
		}
		f := Field{Key: d.key, Now: d.read(h, partNow, now), Before: d.read(h, partBefore, before)}
		if f.Now == unknown || f.Before == unknown || same(f.Now, f.Before) {
			continue
		}
		named = append(named, f)
		left[d.part] = false
	}
	if left["allocations"] && table == kernel.Goals.Table() {
		if aside, ok := setAside(now, before); ok {
			named = append([]Field{aside}, named...)
			left["allocations"] = false
		}
	}
	if left["fxRates"] && table == settingsTable {
		if rate, ok := exchange(now, before); ok {
			named = append([]Field{rate.Field}, named...)
			left["fxRates"] = false
		}
	}
	for _, other := range left {
		if other {
			others++
		}
	}
	return named, others
}

func same(a, b any) bool {
	if rate, ok := a.(money.Rate); ok {
		other, ok := b.(money.Rate)
		return ok && rate.Cmp(other) == 0
	}
	return a == b
}

// setAside returns what is set aside for a goal in accounts, when that changed in only one currency: a field has one
// amount, and without an exchange rate of that day two can't be added.
func setAside(now, before contents) (Field, bool) {
	is, known := asideIn(now)
	was, knew := asideIn(before)
	if !known || !knew {
		return Field{}, false
	}
	codes := maps.Clone(is)
	maps.Copy(codes, was)
	out := Field{Key: FieldAside}
	for code := range codes {
		if is[code] == was[code] {
			continue
		}
		if out.Now != nil {
			return Field{}, false
		}
		out.Now, out.Before = money.New(is[code], code), money.New(was[code], code)
	}
	return out, out.Now != nil
}

// asideIn adds up what is set aside, by currency. It is false when nobody can say.
func asideIn(of contents) (map[string]int64, bool) {
	out := map[string]int64{}
	part, known := of("allocations")
	allocations, _ := read[[]domain.GoalAllocation](part) // a part that is not there holds nothing
	for _, a := range allocations {
		sum, err := money.Add(out[a.Amount.Currency], a.Amount.Amount)
		if err != nil {
			return nil, false
		}
		out[a.Amount.Currency] = sum
	}
	return out, known
}

// exchangeRate is the rate of one currency that changed.
type exchangeRate struct {
	Field
	currency string
}

// rates reads the stored exchange rates, and apart from them those that can't be read.
func rates(part json.RawMessage) (map[string]money.Rate, map[string]json.RawMessage) {
	if part == nil {
		return nil, nil
	}
	read, unread, _ := settings.ReadRates(part) // a part that is no table holds no rates
	return read, unread
}

// exchange returns the exchange rate that differs, when it is only one: a field does not say of which
// currency it is, the name of the change does.
// before is nil when the settings are new, as with the first change of a household.
func exchange(now, before contents) (exchangeRate, bool) {
	var partNow, partBefore json.RawMessage
	if now != nil {
		partNow, _ = now("fxRates")
	}
	if before != nil {
		partBefore, _ = before("fxRates")
	}
	ratesNow, unreadNow := rates(partNow)
	ratesBefore, unreadBefore := rates(partBefore)
	all := make(map[string]bool)
	for _, some := range []map[string]money.Rate{ratesNow, ratesBefore} {
		for currency := range some {
			all[currency] = true
		}
	}
	for _, some := range []map[string]json.RawMessage{unreadNow, unreadBefore} {
		for currency := range some {
			all[currency] = true
		}
	}
	var out exchangeRate
	for currency := range all {
		n, hasNow := ratesNow[currency]
		b, hadBefore := ratesBefore[currency]
		if hasNow == hadBefore && n.Cmp(b) == 0 && bytes.Equal(unreadNow[currency], unreadBefore[currency]) {
			continue
		}
		if out.currency != "" {
			return exchangeRate{}, false
		}
		out = exchangeRate{Field{Key: FieldExchange}, currency}
		if hasNow {
			out.Now = n
		}
		if hadBefore {
			out.Before = b
		}
	}
	return out, out.currency != ""
}

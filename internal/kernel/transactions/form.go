// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountselect"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
)

// payeeLimit is how many payees a form offers.
const payeeLimit = 50

func (s service) Form(ctx context.Context, transactionID string, seed Seed) (Form, error) {
	return query(ctx, s, func(b *books) (Form, error) {
		if transactionID == "" {
			return b.newForm(seed, s.k.Actor().MemberID)
		}
		return b.formOf(transactionID)
	})
}

// blank is a form with what it offers and nothing filled in.
func (b *books) blank() (Form, error) {
	tags, err := b.tags()
	if err != nil {
		return Form{}, err
	}
	out := Form{Payees: b.payees(), Spending: b.tree(domain.KindExpense), Income: b.tree(domain.KindIncome),
		Members: b.memberChoices(), Tags: tags, Accounts: b.accountChoices(func(domain.Account) bool { return true })}
	templates, err := readTemplates(b.r)
	if err != nil {
		return Form{}, err
	}
	out.HasTemplates = len(templates.Items) > 0
	if out.Events, err = b.events(); err != nil {
		return Form{}, err
	}
	out.Fields, err = ownFields(b.r)
	return out, err
}

func (b *books) newForm(seed Seed, memberID string) (Form, error) {
	out, err := b.blank()
	if err != nil {
		return Form{}, err
	}
	draft := &out.Draft
	if err := b.fromTemplate(draft, seed.TemplateID); err != nil {
		return Form{}, err
	}
	if a, ok := b.account[seed.AccountID]; ok && !a.Archived {
		draft.AccountID = a.ID
		out.SeededAccount = true
	}
	if c, ok := b.category[seed.CategoryID]; ok {
		draft.CategoryID, draft.ComesIn = c.ID, c.Kind == domain.KindIncome
		out.SeededCategory = true
	}
	if seed.EventID != "" && slices.ContainsFunc(out.Events, func(c Choice) bool { return c.ID == seed.EventID }) {
		draft.EventID = seed.EventID
	}
	for _, id := range seed.MemberIDs {
		if _, ok := b.member[id]; ok {
			draft.MemberIDs = append(draft.MemberIDs, id)
		}
	}
	draft.Payee = cmp.Or(strings.TrimSpace(seed.Payee), draft.Payee)
	if !seed.Day.IsZero() {
		draft.Day = dateutil.CalendarDayUTC(seed.Day)
	}
	if seed.Amount != nil && !seed.Amount.IsZero() {
		size, err := seed.Amount.AbsChecked()
		if err != nil {
			return Form{}, err
		}
		draft.Amount, draft.ComesIn = &size, seed.Amount.IsPositive()
	}
	if seed.Line != "" {
		if err := b.fromLine(draft, seed.Line, memberID); err != nil {
			return Form{}, err
		}
	}
	if draft.AccountID == "" {
		if draft.AccountID, err = b.usualAccount(memberID); err != nil {
			return Form{}, err
		}
	}
	if draft.Day.IsZero() {
		draft.Day = b.today
	}
	if draft.Amount == nil && seed.AmountText != "" {
		code := b.account[draft.AccountID].Currency
		if minor, err := money.ParseMinor(seed.AmountText, b.rates.TwoDecimals.Decimals(code)); err == nil && minor > 0 {
			draft.Amount = sized(minor, code)
		}
	}
	if account := b.account[draft.AccountID]; draft.Amount != nil && draft.Amount.Currency != account.Currency {
		draft.Amount = nil
	}
	out.SetCategory(draft, draft.CategoryID)
	return out, nil
}

// formOf fills a form in with a transaction. A transfer is shown from the side the money left, so
// that what is asked for as received is what arrived.
func (b *books) formOf(id string) (Form, error) {
	t, err := b.one(id)
	if err != nil {
		return Form{}, err
	}
	other, paired, err := b.otherSide(id)
	if err != nil {
		return Form{}, err
	}
	if paired && b.arrives(t) && !b.arrives(other) {
		t, other = other, t
	}
	out, err := b.blank()
	if err != nil {
		return Form{}, err
	}
	out.Accounts = b.accountChoices(func(a domain.Account) bool { return a.Currency == t.Amount.Currency })
	if own, ok := b.account[t.AccountID]; ok && own.Archived { // it can stay where it is, see check
		out.Accounts = append(out.Accounts, AccountChoice{ID: own.ID, Name: own.Name, Currency: own.Currency})
	}
	if out.Draft, err = b.draftOf(t); err != nil {
		return Form{}, err
	}
	ref, err := b.ref(t.ID)
	if err != nil {
		return Form{}, err
	}
	matchedOn, err := b.matchedOn(t)
	if err != nil {
		return Form{}, err
	}
	isRefund := domain.IsRefund(b.links, t.ID)
	out.Stamp, out.Split, out.IsRefund, out.OtherCurrencyRefund, out.MatchedOn = ref.Stamp, t.HasSplits(), isRefund, isRefund && !b.isNettedRefund(t), matchedOn
	if out.FormStamp, err = b.formStamp(b.r, t.ID, other, paired); err != nil {
		return Form{}, err
	}
	if t.IsTransfer() {
		out.Transfer, out.Paired, out.OtherAccount = true, paired, b.account[t.TransferAccountID].Name
	}
	if canPair, err := b.canPair(t); err != nil {
		return Form{}, err
	} else {
		out.CanTransfer = canPair && b.hasOtherTransferAccount(t)
	}
	if paired && other.Amount.Currency != t.Amount.Currency {
		out.TwoCurrency = true
		arrived, err := other.Amount.AbsChecked()
		if err != nil {
			return Form{}, err
		}
		out.Received = &arrived
	}
	return out, nil
}

// draftOf is a transaction as a form shows it.
func (b *books) draftOf(t domain.Transaction) (Draft, error) {
	size, err := t.Amount.AbsChecked()
	if err != nil {
		return Draft{}, err
	}
	out := Draft{ID: t.ID, Amount: &size, ComesIn: !t.Amount.IsNegative(), MoneyBack: t.IsMoneyBack(), CategoryID: t.CategoryID, AccountID: t.AccountID,
		Day: dateutil.CalendarDayUTC(t.Date), Note: t.Note, Tags: domain.PersonTags(t.Tags), MemberIDs: t.Owners(), Cleared: t.Cleared,
		LeftOut: t.ExcludeFromReports, Custom: maps.Clone(t.Custom)}
	if !t.IsTransfer() {
		out.Payee = b.payee(t)
	}
	out.EventID = b.eventOf(t.ID).EventID
	return out, nil
}

// usualAccount is where a new transaction goes when nobody says so.
func (b *books) usualAccount(memberID string) (string, error) {
	household, err := kernel.Settings(b.r)
	if err != nil {
		return "", err
	}
	for _, id := range []string{b.member[memberID].Prefs.DefaultAccountID, household.DefaultAccountID} {
		if a, ok := b.account[id]; ok && !a.Archived {
			return id, nil
		}
	}
	all, err := b.txns()
	if err != nil {
		return "", err
	}
	if id := accountselect.DefaultIDAt(b.accounts, all, "", b.today); id != "" {
		return id, nil
	}
	for _, a := range b.accounts {
		if !a.Archived {
			return a.ID, nil
		}
	}
	return "", nil
}

func (b *books) accountChoices(fits func(domain.Account) bool) []AccountChoice {
	var out []AccountChoice
	for _, a := range b.accounts {
		if !a.Archived && fits(a) {
			out = append(out, AccountChoice{ID: a.ID, Name: a.Name, Currency: a.Currency})
		}
	}
	return out
}

// newest returns all transactions, the newest first. Only their places are sorted: moving the records
// themselves was most of the wait for a form to open.
func (b *books) newest() iter.Seq[domain.Transaction] {
	return func(yield func(domain.Transaction) bool) {
		all, err := b.txns()
		if err != nil {
			return
		}
		type place struct {
			day int64
			at  int
		}
		order := make([]place, len(all))
		for i := range all {
			order[i] = place{dateutil.CalendarDayUTC(all[i].Date).Unix(), i}
		}
		// all is in the order of the ids, so the place decides on one day as newestFirst does.
		slices.SortFunc(order, func(x, y place) int { return cmp.Or(cmp.Compare(y.day, x.day), cmp.Compare(x.at, y.at)) })
		for _, next := range order {
			if !yield(all[next.at]) {
				return
			}
		}
	}
}

// payees returns whom the household paid or was paid by last, with how that was filed.
// Non-refund transactions are preferred over refunds so a recent refund never teaches incoming
// direction as a shop's default; a shop with only refunds never defaults to incoming.
func (b *books) payees() []Payee {
	var out []Payee
	index := map[string]int{}
	settled := map[string]bool{}
	for t := range b.newest() {
		shop := b.shop(t)
		if t.IsTransfer() || t.IsBalanceCheckpoint() || shop == "" || settled[shop] {
			continue
		}
		isRefund := t.IsMoneyBack() || domain.IsRefund(b.links, t.ID)
		if idx, seen := index[shop]; seen {
			if isRefund {
				continue
			}
			out[idx] = b.payeeAsIn(t)
			settled[shop] = true
			if len(settled) == payeeLimit {
				break
			}
			continue
		}
		if len(out) == payeeLimit {
			continue
		}
		p := b.payeeAsIn(t)
		if isRefund {
			p.ComesIn = false
		}
		index[shop] = len(out)
		out = append(out, p)
		if !isRefund {
			settled[shop] = true
			if len(settled) == payeeLimit {
				break
			}
		}
	}
	return out
}

func (b *books) payeeAsIn(t domain.Transaction) Payee {
	p := Payee{Name: b.payee(t), ComesIn: t.Amount.IsPositive()}
	if _, ok := b.category[t.CategoryID]; ok {
		p.CategoryID = t.CategoryID
	}
	if a, ok := b.account[t.AccountID]; ok && !a.Archived {
		p.AccountID = a.ID
	}
	return p
}

// tags returns the tags the household uses, each once, in the way it was written first.
func (b *books) tags() ([]string, error) {
	written := map[string]string{}
	if err := b.eachTxn(func(t *domain.Transaction) error {
		for _, tag := range t.Tags {
			tag = strings.TrimSpace(tag)
			if key := strings.ToLower(tag); key != "" && !domain.IsSystemTag(tag) && written[key] == "" {
				written[key] = tag
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var out []string
	for _, key := range slices.Sorted(maps.Keys(written)) {
		out = append(out, written[key])
	}
	return out, nil
}

// sized is an amount above zero, or nil.
func sized(minor int64, code string) *money.Money {
	if minor <= 0 {
		return nil
	}
	out := money.New(minor, code)
	return &out
}

// Categories returns the categories offered for a direction. Incoming money also includes spending
// categories so a person can record a shop refund or reimbursement directly.
func (f Form) Categories(comesIn bool) []Choice {
	if comesIn {
		return append(slices.Clone(f.Income), f.Spending...)
	}
	return f.Spending
}

// SetDirection changes the direction of a draft and clears its category when it no longer fits
// that direction, keeping a spending category when toggling to incoming money for a refund.
func (f Form) SetDirection(d *Draft, comesIn bool) {
	d.ComesIn, d.MoneyBack = comesIn, comesIn && d.MoneyBack
	if d.CategoryID != "" && !f.fitsDirection(d.CategoryID, comesIn) {
		d.CategoryID = ""
	}
	f.SetCategory(d, d.CategoryID)
}

// SetCategory files a draft. Money that comes in under a category for spending is money back until
// somebody says otherwise, so that no refund counts as income by accident, and under one for income it is
// none (moneyback.Marked). A refund linked to its purchase in the same currency needs no mark.
func (f Form) SetCategory(d *Draft, categoryID string) {
	d.CategoryID = categoryID
	if !f.IsRefund || f.OtherCurrencyRefund {
		d.MoneyBack = moneyback.Marked(d.MoneyBack, d.ComesIn, categoryID, func(id string) (bool, bool) { return !f.spends(id), id != "" })
	}
}

func (f Form) spends(categoryID string) bool {
	return slices.ContainsFunc(f.Spending, func(c Choice) bool { return c.ID == categoryID })
}

// SetMoneyBack marks or unmarks an incoming draft as money back and clears an income category
// when turning it on so a spending category can be chosen.
func (f Form) SetMoneyBack(d *Draft, on bool) {
	d.MoneyBack = d.ComesIn && on
	if d.MoneyBack && d.CategoryID != "" && !f.spends(d.CategoryID) {
		d.CategoryID = ""
	}
}

// MatchPayee returns the remembered payee matching name, if any.
func (f Form) MatchPayee(name string) (Payee, bool) {
	for _, payee := range f.Payees {
		if payee.Name == name {
			return payee, true
		}
	}
	return Payee{}, false
}

// ApplyPayee fills category and account from a known payee for fields the person has not changed
// from filled or seeded, without flipping the draft's direction, and returns the updated baseline.
func (f Form) ApplyPayee(d *Draft, filled Payee, name string) Payee {
	d.Payee = name
	known, ok := f.MatchPayee(name)
	if !ok {
		return filled
	}
	if !f.SeededCategory && (d.CategoryID == filled.CategoryID || d.CategoryID == "") {
		match := known.ComesIn == d.ComesIn || (d.ComesIn && known.CategoryID != "" && f.spends(known.CategoryID))
		if match && known.CategoryID != "" && f.fitsDirection(known.CategoryID, d.ComesIn) {
			f.SetCategory(d, known.CategoryID)
		} else if d.CategoryID == filled.CategoryID {
			d.CategoryID = ""
		}
	}
	if !f.SeededAccount && d.AccountID == filled.AccountID && known.AccountID != "" {
		d.AccountID = known.AccountID
	}
	return Payee{CategoryID: d.CategoryID, AccountID: d.AccountID, ComesIn: d.ComesIn}
}

func (f Form) fitsDirection(categoryID string, comesIn bool) bool {
	return slices.ContainsFunc(f.Categories(comesIn), func(c Choice) bool { return c.ID == categoryID })
}

// formStamp covers everything a form writes: the entry itself, the other half of its transfer, and
// its event, refund and purchase-group links.
func (b *books) formStamp(r kernel.Reader, id string, other domain.Transaction, paired bool) (kernel.Stamp, error) {
	sum := sha256.New()
	add := func(label, s string) {
		sum.Write([]byte(label))
		sum.Write([]byte{0})
		sum.Write([]byte(s))
		sum.Write([]byte{0})
	}
	entry, err := kernel.StampOf(r, kernel.Transactions, id)
	if err != nil {
		return "", err
	}
	add("t", string(entry))
	if paired {
		side, err := kernel.StampOf(r, kernel.Transactions, other.ID)
		if err != nil {
			return "", err
		}
		add("o:"+other.ID, string(side))
	}
	var linkIDs []string
	for _, l := range b.links {
		if l.HasTxn(id) && (l.Kind == domain.TxnLinkEventTxn || l.Kind == domain.TxnLinkRefundPair || l.Kind == domain.TxnLinkOrderGroup) {
			linkIDs = append(linkIDs, l.ID)
		}
	}
	slices.Sort(linkIDs)
	for _, lid := range linkIDs {
		ls, err := kernel.StampOf(r, kernel.TxnLinks, lid)
		if err != nil {
			return "", err
		}
		add("l:"+lid, string(ls))
	}
	return kernel.Stamp(hex.EncodeToString(sum.Sum(nil)[:16])), nil
}

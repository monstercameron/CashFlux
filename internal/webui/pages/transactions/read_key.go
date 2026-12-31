// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

type keyWriter struct{ strings.Builder }

func (w *keyWriter) str(s string) {
	w.WriteString(strconv.Itoa(len(s)))
	w.WriteByte(':')
	w.WriteString(s)
	w.WriteByte('|')
}

func (w *keyWriter) num(n int64) {
	w.WriteString(strconv.FormatInt(n, 10))
	w.WriteByte('|')
}

func (w *keyWriter) flag(b bool) {
	if b {
		w.WriteByte('1')
	} else {
		w.WriteByte('0')
	}
}

func (w *keyWriter) strs(list []string) {
	w.num(int64(len(list)))
	for _, s := range list {
		w.str(s)
	}
}

func (w *keyWriter) money(m money.Money) { w.num(m.Amount); w.str(m.Currency) }

func (w *keyWriter) optMoney(m *money.Money) {
	w.flag(m != nil)
	if m != nil {
		w.money(*m)
	}
}

func (w *keyWriter) writeRow(r transactions.Row) {
	w.str(r.ID)
	w.str(string(r.Stamp))
	w.str(r.Payee)
	w.num(r.Day.UnixNano())
	w.money(r.Amount)
	w.optMoney(r.Of)
	w.optMoney(r.Back)
	w.flag(r.MoneyBack)
	w.str(string(r.Flow))
	w.str(r.CategoryID)
	w.str(r.Category)
	w.str(r.CategoryIcon)
	w.num(int64(r.Parts))
	w.optMoney(r.Loose)
	w.optMoney(r.Excess)
	w.str(r.AccountID)
	w.str(r.Account)
	w.str(r.Other)
	w.flag(r.Arrives)
	w.strs(r.Members)
	w.flag(r.ForOthers)
	w.flag(r.ForHousehold)
	w.str(string(r.Mark))
	w.num(int64(r.Times))
	w.str(r.Matched)
	w.flag(r.Cleared)
	w.flag(r.LeftOut)
	w.flag(r.NoCategory)
	w.flag(r.ByItself)
	w.flag(r.Waiting)
	w.flag(r.Suggested != nil)
	if r.Suggested != nil {
		w.str(r.Suggested.CategoryID)
		w.str(r.Suggested.Category)
		w.str(string(r.Suggested.Why))
		w.num(int64(r.Suggested.Count))
		w.str(r.Suggested.Text)
		w.flag(r.Suggested.Sure)
	}
	w.flag(r.CanCategorize)
	w.flag(r.CanAccept)
	w.flag(r.CanUnfile)
	w.flag(r.CanEndTransfer)
	w.flag(r.CanTransfer)
	w.flag(r.CanMakeTemplate)
	w.optMoney(r.Balance)
}

func (w *keyWriter) writeDetailsMeta(d transactions.Details) {
	w.num(d.Today.UnixNano())
	w.flag(d.CanEdit)
	w.flag(d.Twice)
	w.flag(d.Unpaired)
	w.str(d.BankText)
	w.str(d.Note)
	w.strs(d.Tags)
	w.strs(d.MemberIDs)
	w.str(d.AccountOwnerID)
	w.str(string(d.Source))
	w.str(d.AgreedBy)
	w.str(d.ImportID)
	w.str(d.ImportName)
	w.str(d.RuleID)
	w.str(string(d.ImportForm))
	w.str(d.ReadBy)
	w.num(d.MatchedOn.UnixNano())
	w.flag(d.CanSplit)
	w.flag(d.CanTransfer)
	w.flag(d.HasBill)
	w.flag(d.CanToggleAdjustment)
	w.num(d.NextBillDay.UnixNano())
}

func (w *keyWriter) writeDetailsLists(d transactions.Details) {
	w.num(int64(len(d.Lines)))
	for _, l := range d.Lines {
		w.str(l.ID)
		w.str(l.CategoryID)
		w.str(l.Category)
		w.str(l.MemberID)
		w.str(l.Member)
		w.money(l.Amount)
	}
	w.flag(d.OtherSide != nil)
	if d.OtherSide != nil {
		w.writeRow(*d.OtherSide)
	}
	w.num(int64(len(d.Belongs)))
	for _, b := range d.Belongs {
		w.str(string(b.Kind))
		w.str(b.RecordID)
		w.str(b.Name)
		w.num(b.Due.UnixNano())
		w.optMoney(b.Amount)
		w.flag(b.CanUnlink)
		w.flag(b.OtherCurrency)
		w.flag(b.RefundMarked)
	}
	w.num(int64(len(d.Receipts)))
	for _, r := range d.Receipts {
		w.str(r.FileID)
		w.str(r.Name)
		w.str(r.MIME)
	}
}

func (w *keyWriter) writeDetailsExtra(d transactions.Details) {
	w.num(int64(len(d.Fields)))
	for _, f := range d.Fields {
		w.str(f.ID)
		w.str(f.EntityType)
		w.str(f.Key)
		w.str(f.Label)
		w.str(string(f.Type))
		w.strs(f.Options)
		w.flag(f.Required)
		w.num(int64(f.Order))
	}
	w.num(int64(len(d.Custom)))
	for _, k := range slices.Sorted(maps.Keys(d.Custom)) {
		w.str(k)
		w.str(fmt.Sprintf("%T:%v", d.Custom[k], d.Custom[k]))
	}
	w.flag(d.Usual != nil)
	if d.Usual != nil {
		w.money(d.Usual.Low)
		w.money(d.Usual.High)
		w.num(int64(d.Usual.Count))
		w.money(d.Usual.Total)
		w.num(int64(d.Usual.Listed))
	}
	w.flag(d.Similar != nil)
	if d.Similar != nil {
		w.flag(d.Similar.ByShop)
		w.num(int64(len(d.Similar.Rows)))
		for _, r := range d.Similar.Rows {
			w.writeRow(r)
		}
	}
}

// detailsKey formats a transaction's read-drawer state using value semantics so
// freshly allocated pointer fields on an unchanged re-read keep the same key.
func detailsKey(d transactions.Details) string {
	var w keyWriter
	w.Grow(512)
	w.writeRow(d.Row)
	w.writeDetailsMeta(d)
	w.writeDetailsLists(d)
	w.writeDetailsExtra(d)
	return w.String()
}

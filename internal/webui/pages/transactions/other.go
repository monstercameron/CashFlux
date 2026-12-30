// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// landing is the other side of a transfer that has no entry yet.
type landing struct {
	accountID string
	received  *money.Money
}

// pairing asks where the money went: to an entry that is there already, or to an account that has
// none yet.
func (p *ledger) pairing(ctx context.Context, open transactions.Counterparts) h.Node {
	rows := make([]design.Row, len(open.Likely))
	for i, likely := range open.Likely {
		rows[i] = p.likely(ctx, open.Ref, likely)
	}
	if len(rows) == 0 && len(open.Accounts) == 0 {
		if transferIneligible(open.Row, len(p.data.Peek().Choices.Accounts)) {
			return design.EmptyState(ctx, widgets.EmptyOpts{
				Compact: true, HeadingLevel: 3,
				Title: kit.Msg("web.transactions.other.ineligible"),
				Text:  kit.Msg("web.transactions.other.ineligibleText"),
			})
		}
		o := widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3,
			Title: kit.Msg("web.transactions.other.noAccounts"),
			Text:  kit.Msg("web.transactions.other.noAccountsText"),
		}
		if open.CanEdit {
			o.Actions = []widgets.Action{{ID: "add-account", Label: kit.Msg("web.transactions.other.addAccount"), Variant: kit.Primary, Href: "/accounts?open=new"}}
		}
		return design.EmptyState(ctx, o)
	}
	id := kernel.NewID()
	editor := func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[landing]{
			Close: p.close, SaveLabel: kit.Msg("web.transactions.do.transfer"), Saved: kit.Msg("web.transactions.did.transfer"),
			Fields: func(m *validate.TypedForm[landing]) []widgets.FormField[landing] { return landingFields(m, open) },
			Save: func(ctx context.Context, to landing) (kernel.Receipt, error) {
				return p.area.MakeTransfer(ctx, transactions.Pairing{Transaction: open.Ref, NewID: id, AccountID: to.accountID, Received: to.received})
			},
		})
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: rx.Const(p.filingSays(ctx, transactions.Filing{Row: open.Row})),
		Sections: []design.Section{
			{Title: kit.Msg("web.transactions.other.likely"), When: rx.Const(len(rows) > 0), Body: func(ctx context.Context) h.Node { return plainRows(ctx, "other.likely", rows) }},
			{Title: kit.Msg("web.transactions.other.make"), When: rx.Const(len(open.Accounts) > 0), Body: editor},
		},
	})
}

// transferIneligible reports that an empty Counterparts response is due to the row itself being
// ineligible to pair rather than the household lacking a second active account.
func transferIneligible(row transactions.Row, accountCount int) bool {
	if row.CanTransfer {
		return false
	}
	if row.Flow == transactions.Correction || row.Parts > 0 || row.MoneyBack || row.Back != nil || row.Amount.IsZero() {
		return true
	}
	return accountCount > 1
}

// likely is an entry of another account that may be the other side, and says why.
func (p *ledger) likely(ctx context.Context, ref transactions.Ref, likely transactions.Likely) design.Row {
	why := design.Plural(ctx, "web.transactions.other.days", likely.Days)
	switch {
	case !likely.SameAmount:
		why = i18n.T(ctx, "web.transactions.other.about")
	case likely.Days == 0:
		why = i18n.T(ctx, "web.transactions.other.sameDay")
	}
	return design.Row{
		ID: likely.ID, Title: likely.Account, Total: &kernel.Total{Amount: likely.Amount}, Signed: true, Note: why,
		Facts: []design.Fact{{Text: design.DayStarts(ctx, likely.Day, p.today(rx.Untracked()))}, {Text: titleOf(ctx, likely.Row)}},
		Actions: []widgets.Action{{ID: "use", Label: kit.Msg("web.transactions.other.use"), Variant: kit.Outline, OnClick: func() {
			p.do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.MakeTransfer(ctx, transactions.Pairing{Transaction: ref, Other: &likely.Ref})
				},
				Done: kit.Msg("web.transactions.did.transfer"), Then: func(kernel.Receipt) { p.close() },
			})
		}}},
	}
}

func landingFields(m *validate.TypedForm[landing], open transactions.Counterparts) []widgets.FormField[landing] {
	there := func(to landing) string { return currencyOf(open.Accounts, to.accountID) }
	oneCurrency := func(t *rx.Track, _ func(string) string) bool {
		code := there(m.Value(t))
		return code == "" || code == open.Amount.Currency
	}
	return []widgets.FormField[landing]{
		design.ChoiceInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.transactions.form.account")},
			func(to landing) string { return to.accountID }, func(to *landing, v string) { to.accountID = v }, accountOptions(open.Accounts)),
		design.AccountAmountInput(m, widgets.Field{Name: "received", Label: kit.Msg("web.transactions.form.received"), Hidden: oneCurrency},
			func(to landing) *money.Money { return to.received }, func(to *landing, v *money.Money) { to.received = v }, there),
	}
}

type bulkTransferOffer struct {
	preview         transactions.ChangePreview
	accounts        []transactions.AccountChoice
	mixedCurrencies bool
}

func (p *ledger) loadBulkTransfer(ctx context.Context, refs []transactions.Ref) (bulkTransferOffer, error) {
	preview, err := p.area.PreviewChange(ctx, transactions.Change{Transactions: refs})
	if err != nil {
		return bulkTransferOffer{}, err
	}
	visible := map[string]transactions.Row{}
	for _, group := range p.data.Peek().Groups {
		for _, row := range group.Rows {
			visible[row.ID] = row
		}
	}
	rows := make([]transactions.Row, 0, len(refs))
	for _, ref := range refs {
		if row, ok := visible[ref.ID]; ok {
			rows = append(rows, row)
			continue
		}
		det, err := p.area.Transaction(ctx, ref.ID)
		if err != nil {
			return bulkTransferOffer{}, err
		}
		rows = append(rows, det.Row)
	}
	accounts, mixed := filterBulkAccounts(preview.Accounts, rows)
	return bulkTransferOffer{preview: preview, accounts: accounts, mixedCurrencies: mixed}, nil
}

// filterBulkAccounts excludes accounts that already hold any selected row and accounts in an
// incompatible currency when bulk transfer has no FX Received field.
func filterBulkAccounts(accounts []transactions.AccountChoice, rows []transactions.Row) ([]transactions.AccountChoice, bool) {
	if len(rows) == 0 {
		return accounts, false
	}
	srcAccounts := map[string]bool{}
	srcCurrencies := map[string]bool{}
	var soleCurrency string
	for _, row := range rows {
		if row.AccountID != "" {
			srcAccounts[row.AccountID] = true
		}
		if row.Amount.Currency != "" {
			srcCurrencies[row.Amount.Currency] = true
			soleCurrency = row.Amount.Currency
		}
	}
	if len(srcCurrencies) > 1 {
		return nil, true
	}
	var out []transactions.AccountChoice
	for _, acct := range accounts {
		if srcAccounts[acct.ID] {
			continue
		}
		if soleCurrency != "" && acct.Currency != soleCurrency {
			continue
		}
		out = append(out, acct)
	}
	return out, false
}

// bulkTransfer turns several selected transactions into transfers with one chosen account.
func (p *ledger) bulkTransfer(ctx context.Context, refs []transactions.Ref) h.Node {
	offers := design.Read(ctx, func(ctx context.Context) (bulkTransferOffer, error) {
		return p.loadBulkTransfer(ctx, refs)
	})
	done := rx.New(false)
	leave := func() {
		if sel := p.activeSelection(); done.Peek() && sel != nil {
			sel.End()
		}
		p.close()
	}
	return design.Load(ctx, design.LoadOpts[bulkTransferOffer]{Data: offers, Lines: 4, View: func(ctx context.Context, now rx.Getter[bulkTransferOffer]) h.Node {
		return design.Anew(ctx, now, nil, func(ctx context.Context, offer bulkTransferOffer) h.Node {
			if len(offer.accounts) == 0 {
				return p.bulkTransferEmpty(ctx, offer)
			}
			return design.Editor(ctx, design.EditorOpts[landing]{
				Close: leave, SaveLabel: kit.Msg("web.transactions.bulk.transfer"),
				Saved: kit.Lit(design.Plural(ctx, "web.transactions.did.transfers", len(refs))),
				Fields: func(m *validate.TypedForm[landing]) []widgets.FormField[landing] {
					return []widgets.FormField[landing]{
						design.ChoiceInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.transactions.form.account"), Help: kit.Msg("web.transactions.bulkTransfer.help")},
							func(to landing) string { return to.accountID }, func(to *landing, v string) { to.accountID = v }, accountOptions(offer.accounts)),
					}
				},
				Save: func(ctx context.Context, to landing) (kernel.Receipt, error) {
					pairs := make([]transactions.Pairing, len(refs))
					for i, ref := range refs {
						pairs[i] = transactions.Pairing{Transaction: ref, NewID: kernel.NewID(), AccountID: to.accountID}
					}
					rec, err := p.area.MakeTransfers(ctx, pairs)
					if err == nil {
						done.Set(true)
					}
					return rec, err
				},
			})
		})
	}})
}

func (p *ledger) bulkTransferEmpty(ctx context.Context, offer bulkTransferOffer) h.Node {
	o := widgets.EmptyOpts{Compact: true, HeadingLevel: 3}
	switch {
	case offer.mixedCurrencies:
		o.Title = kit.Msg("web.transactions.bulkTransfer.mixedTitle")
		o.Text = kit.Msg("web.transactions.bulkTransfer.mixedText")
	case len(offer.preview.Accounts) == 0:
		o.Title = kit.Msg("web.transactions.other.noAccounts")
		o.Text = kit.Msg("web.transactions.other.noAccountsText")
	default:
		o.Title = kit.Msg("web.transactions.bulkTransfer.noMatchTitle")
		o.Text = kit.Msg("web.transactions.bulkTransfer.noMatchText")
	}
	if !offer.mixedCurrencies && p.data.Peek().CanEdit {
		o.Actions = []widgets.Action{{ID: "add-account", Label: kit.Msg("web.transactions.other.addAccount"), Variant: kit.Primary, Href: "/accounts?open=new"}}
	}
	return design.EmptyState(ctx, o)
}

// linking asks what a transaction belongs to. Without a search only what is likely comes.
func (p *ledger) linking(ctx context.Context, open transactions.Details) h.Node {
	nothing := func() *rx.Signal[string] { return rx.New("") }
	typed, asked := design.Remembered(ctx, "typed", nothing), design.Remembered(ctx, "asked", nothing)
	pause := rx.Debounce(ctx, restBeforeSearch, func() { asked.Set(typed.Peek()) })
	offer := design.ReadBy(ctx, asked.Get, func(ctx context.Context, search string) ([]transactions.LinkGroup, error) {
		return p.area.LinkOffer(ctx, open.ID, search)
	})
	groups := func(t *rx.Track) []design.Group {
		found, _ := offer.Get(t)
		out := make([]design.Group, len(found))
		for i, group := range found {
			out[i] = design.Group{ID: string(group.Kind), Title: i18n.T(ctx, "web.transactions.link."+string(group.Kind))}
			for _, choice := range group.Choices {
				out[i].Rows = append(out[i].Rows, p.linkRow(ctx, open, group.Kind, choice))
			}
		}
		return out
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.SearchField(ctx, kit.SearchFieldOpts{
				Common: kit.Common{ID: "link-search"}, Label: kit.Msg("web.transactions.link.find"), Value: typed, Clearable: true,
				OnInput: func(string) { pause() }, OnSearch: func(text string) { asked.Set(text) },
			})
		},
		func(ctx context.Context) h.Node {
			emptyView := &widgets.EmptyOpts{Title: kit.Msg("web.transactions.link.none"), Compact: true, HeadingLevel: 3}
			if open.CanEdit && open.Flow == transactions.In && open.Back == nil && !open.MoneyBack {
				emptyView.Text = kit.Msg("web.transactions.link.none.moneyBackText")
				emptyView.Actions = []widgets.Action{{
					ID: "mark-money-back", Label: kit.Msg("web.transactions.link.none.moneyBack"), Variant: kit.Outline,
					OnClick: func() {
						p.do.Run(design.RunOpts{
							Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetMoneyBack(ctx, open.Ref, true) },
							Done: kit.Msg("web.transactions.did.moneyBack"),
							Then: func(kernel.Receipt) { p.open(panel{openVerb, open.ID}) },
						})
					},
				}}
			} else {
				emptyView.Text = kit.Msg("web.transactions.link.none.text")
			}
			return design.Load(ctx, design.LoadOpts[[]transactions.LinkGroup]{
				Data: offer, Empty: func(found []transactions.LinkGroup) bool { return len(found) == 0 },
				EmptyView: emptyView,
				View: func(ctx context.Context, _ rx.Getter[[]transactions.LinkGroup]) h.Node {
					return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.transactions.link.title"), Groups: groups})
				},
			})
		},
	}})
}

func (p *ledger) linkRow(ctx context.Context, open transactions.Details, kind transactions.LinkKind, choice transactions.LinkChoice) design.Row {
	out := design.Row{ID: choice.RecordID + choice.Day.String(), Title: choice.Name}
	if !choice.Day.IsZero() {
		out.Facts = []design.Fact{{Text: design.DayStarts(ctx, choice.Day, open.Today)}}
	}
	if choice.Amount != nil {
		out.Total = &kernel.Total{Amount: *choice.Amount}
	}
	link := transactions.Link{Transaction: open.Ref, Kind: kind, RecordID: choice.RecordID, Due: choice.Day}
	out.Actions = []widgets.Action{{ID: "link", Label: kit.Msg("web.transactions.link.do"), Variant: kit.Outline, OnClick: func() {
		p.do.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Link(ctx, link) },
			Done: kit.Msg("web.transactions.did.link"), Then: func(kernel.Receipt) { p.open(panel{openVerb, open.ID}) },
		})
	}}}
	return out
}

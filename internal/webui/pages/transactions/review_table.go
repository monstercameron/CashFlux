// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The facts of a waiting shop row in the review table.
const (
	reviewDayFact = iota
	reviewCategoryFact
	reviewCountFact
	reviewAccountFact
	reviewMemberFact
)

// reviewTable shows every waiting shop in one sortable table, matching the main page.
func (p *ledger) reviewTable(ctx context.Context, now shape, s rx.Getter[sheet]) h.Node {
	rows := func(t *rx.Track) []design.Row {
		s := s(t)
		openLink := p.rowLinkers(false).open
		out := make([]design.Row, len(s.review.Rows))
		for i, r := range s.review.Rows {
			out[i] = p.merchant(ctx, s, r.Tier, r.Merchant, true, openLink)
		}
		return out
	}
	o := design.RecordTableOpts{
		Label: kit.Msg("web.transactions.review.label"), Rows: rows, Columns: reviewColumns(now), Menus: now.edits,
		Selection: p.reviewChosen, Keys: p.reviewKeys(ctx),
		Sort: func(t *rx.Track) widgets.TableSortState {
			view := s(t).look.view()
			return widgets.TableSortState{Column: string(view.Sort), Descending: view.Down}
		},
		OnSort: func(column string, down bool) {
			p.show(map[string]string{sortKey: sortWord(transactions.Sort(column), down), byKey: "", pageKey: ""})
		},
	}
	top := &h.ElRef{}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.Div(h.Ref(top), design.RecordTable(ctx, o)) },
		func(ctx context.Context) h.Node { return p.reviewPager(ctx, s, top) },
		func(ctx context.Context) h.Node { return p.reviewSelectionBar(ctx) },
	}})
}

func reviewColumns(now shape) []design.RecordColumn {
	column := func(id transactions.Sort, fact int) design.RecordColumn {
		return design.RecordColumn{ID: string(id), Title: kit.Msg("web.transactions.head." + string(id)), Fact: fact, Sorts: true}
	}
	payee, category, amount := column(transactions.SortPayee, 0), column(transactions.SortCategory, reviewCategoryFact), column(transactions.SortAmount, 0)
	payee.Part, category.Buttons, amount.Part = design.NamePart, true, design.FigurePart
	day := column(transactions.SortDay, reviewDayFact)
	day.Short = true
	out := []design.RecordColumn{day, payee, category}
	if now.severalPayments {
		out = append(out, design.RecordColumn{ID: "payments", Title: kit.Msg("web.transactions.head.payments"), Fact: reviewCountFact, Numeric: true})
	}
	if !now.oneAccount {
		out = append(out, column(transactions.SortAccount, reviewAccountFact))
	}
	if now.forSome {
		out = append(out, column(transactions.SortMember, reviewMemberFact))
	}
	return append(out, amount)
}

func reviewFacts(ctx context.Context, m transactions.Merchant, days string, canEdit bool) []design.Fact {
	out := make([]design.Fact, reviewMemberFact+1)
	out[reviewDayFact].Text = days
	lacksCategory := !m.Unpaired && (!m.Unbalanced || m.Unfiled)
	switch {
	case m.Suggested != nil && !canEdit:
		out[reviewCategoryFact].Text = m.Suggested.Category
	case m.Suggested != nil && canEdit:
		out[reviewCategoryFact].Paper = i18n.T(ctx, "web.transactions.suggested", design.Named("category", m.Suggested.Category))
	case m.Category != "" && !canEdit:
		out[reviewCategoryFact].Text = m.Category
	case m.Category != "" && canEdit:
		out[reviewCategoryFact].Paper = m.Category
	case lacksCategory && !canEdit:
		out[reviewCategoryFact].Text = i18n.T(ctx, "web.transactions.review.none")
	case lacksCategory && canEdit:
		out[reviewCategoryFact].Paper = i18n.T(ctx, "web.transactions.review.none")
	}
	out[reviewCountFact].Text = design.CountText(len(m.Transactions))
	switch len(m.Accounts) {
	case 0:
	case 1:
		out[reviewAccountFact].Text = m.Accounts[0]
	default:
		out[reviewAccountFact].Text = design.Plural(ctx, "web.transactions.review.accounts", len(m.Accounts))
	}
	if m.ForOthers {
		out[reviewMemberFact].Text = ownersText(ctx, m.Members, m.ForHousehold, false)
	}
	return out
}

func (p *ledger) reviewPager(ctx context.Context, s rx.Getter[sheet], top *h.ElRef) h.Node {
	return design.Pager(ctx, design.PagerOpts{
		Sizes: pageSizes, List: top,
		Shown: func(t *rx.Track) design.PageShown {
			s := s(t)
			return design.PageShown{Skipped: s.review.Skipped, Size: s.look.view().Limit, Count: s.review.ShopCount}
		},
		OnPage: func(page int) { p.put(pageKey, strconv.Itoa(page)) },
		OnSize: func(size int) { p.show(map[string]string{showKey: strconv.Itoa(size), pageKey: ""}) },
	})
}

func (p *ledger) reviewSelectionBar(ctx context.Context) h.Node {
	if p.reviewChosen == nil {
		return h.Fragment()
	}
	return design.SelectionBar(ctx, p.reviewChosen, p.reviewBulk(ctx))
}

// useAllButton puts "Use all N sure suggestions" at the right end of the tools row on wide review.
func (p *ledger) useAllButton(ctx context.Context, s rx.Getter[sheet]) h.Node {
	key := func(t *rx.Track) string {
		now := s(t)
		if !now.look.reviewTable() || !now.CanEdit {
			return ""
		}
		if action := p.useAll(ctx, now.review, "use-all", "web.transactions.review.allSure"); action != nil {
			return action.Label.Resolve(ctx)
		}
		return ""
	}
	return h.Key(key, func(ctx context.Context, label string) h.Node {
		if label == "" {
			return h.Fragment()
		}
		action := p.useAll(ctx, s(rx.Untracked()).review, "use-all", "web.transactions.review.allSure")
		if action == nil {
			return h.Fragment()
		}
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: action.ID}, Label: action.Label, Variant: kit.Outline, OnClick: action.OnClick,
		})
	})
}

// reviewShopIDs returns every waiting shop id across all tiers, or nil for a viewer.
// allReviewTxnIDs returns every unique waiting transaction id across all review tiers (for both
// editors and viewers).
func allReviewTxnIDs(review transactions.Review) []string {
	seen := map[string]bool{}
	var out []string
	for _, tier := range review.Tiers {
		for _, m := range tier.Merchants {
			for _, ref := range m.Transactions {
				if !seen[ref.ID] {
					seen[ref.ID] = true
					out = append(out, ref.ID)
				}
			}
		}
	}
	return out
}

func reviewShopIDs(s sheet) []string {
	if !s.CanEdit {
		return nil
	}
	var out []string
	for _, tier := range s.review.Tiers {
		for _, m := range tier.Merchants {
			out = append(out, m.ID)
		}
	}
	return out
}

// reviewMerchant looks up a waiting shop by its id across the unpaged tiers.
func reviewMerchant(s sheet, shopID string) (transactions.ReviewRow, bool) {
	for _, tier := range s.review.Tiers {
		for _, m := range tier.Merchants {
			if m.ID == shopID {
				return transactions.ReviewRow{Merchant: m, Tier: tier.Kind}, true
			}
		}
	}
	return transactions.ReviewRow{}, false
}

// reviewRefsFor translates shop ids into the unique waiting transaction refs they cover.
func reviewRefsFor(s sheet, shopIDs []string) []transactions.Ref {
	seen := map[string]bool{}
	var out []transactions.Ref
	for _, id := range shopIDs {
		row, ok := reviewMerchant(s, id)
		if !ok {
			continue
		}
		for _, ref := range row.Transactions {
			if !seen[ref.ID] {
				seen[ref.ID] = true
				out = append(out, ref)
			}
		}
	}
	return out
}

func reviewTxnIDsFor(s sheet, shopIDs []string) []string {
	refs := reviewRefsFor(s, shopIDs)
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref.ID
	}
	return out
}

func (p *ledger) reviewRefs(_ context.Context, shopIDs []string) ([]transactions.Ref, error) {
	return reviewRefsFor(p.data.Peek(), shopIDs), nil
}

// reviewSumOf reports the honest transaction count and sum for the chosen shops.
func (p *ledger) reviewSumOf(ctx context.Context, chosen *design.Selection) rx.Getter[string] {
	asked := func(t *rx.Track) summed {
		ids := chosen.IDs(t)
		if len(ids) == 0 {
			return summed{}
		}
		s, _ := p.data.Get(t)
		return summed{p.look(t), strings.Join(reviewTxnIDsFor(s, ids), "\n")}
	}
	type answered struct {
		summed
		transactions.Answer
	}
	data := design.ReadBy(ctx, asked, func(ctx context.Context, by summed) (answered, error) {
		if by.ids == "" {
			return answered{summed: by}, nil
		}
		sum, err := p.area.Sum(ctx, p.view(), strings.Split(by.ids, "\n"))
		return answered{by, sum}, err
	})
	return func(t *rx.Track) string {
		now := asked(t)
		if now.ids == "" {
			return ""
		}
		count := design.Plural(ctx, "web.transactions.strip.count", strings.Count(now.ids, "\n")+1)
		if got, ok := data.Get(t); ok && got.summed == now {
			if sum := sumText(ctx, got.Answer); sum != "" {
				return count + i18n.T(ctx, "web.transactions.sep") + sum
			}
		}
		return count
	}
}

// reviewBulk acts on the waiting transactions of the chosen shops. Grouping unrelated shops is left out.
func (p *ledger) reviewBulk(ctx context.Context) []design.BulkAction {
	run := func(done string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) func([]string) error {
		return func(shopIDs []string) error {
			refs := reviewRefsFor(p.data.Peek(), shopIDs)
			if len(refs) == 0 {
				return nil
			}
			return p.do.Submit(ctx, design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return do(ctx, refs) },
				Done: kit.Lit(design.Plural(ctx, done, len(refs))),
			})
		}
	}
	return []design.BulkAction{
		{ID: "change", Label: kit.Msg("web.transactions.bulk.change"), Open: func([]string) { p.open(panel{openVerb, changeID}) }},
		{ID: "right", Label: kit.Msg("web.transactions.bulk.right"), Run: run("web.transactions.did.rights", p.area.Accept)},
		{ID: "download", Label: kit.Msg("web.transactions.download"), Run: func(shopIDs []string) error {
			ids := reviewTxnIDsFor(p.data.Peek(), shopIDs)
			if len(ids) == 0 {
				return nil
			}
			return p.export(ctx, ids)
		}},
		{ID: "delete", Label: kit.Msg("web.transactions.do.delete"), Run: run("web.transactions.did.delete", p.area.Remove)},
	}
}

// reviewKeys maps keyboard shortcuts on a shop row to its waiting transactions.
func (p *ledger) reviewKeys(ctx context.Context) map[string]func(id string) {
	if !p.data.Peek().CanEdit {
		return nil
	}
	return map[string]func(string){
		"c": func(shopID string) {
			row, ok := reviewMerchant(p.data.Peek(), shopID)
			if !ok || len(row.Transactions) == 0 {
				return
			}
			first := row.Transactions[0].ID
			switch {
			case row.Unfiled || row.Unbalanced:
				p.open(panel{splitVerb, first})
			case row.Unpaired || row.Tier == transactions.TierTransfer:
				p.open(panel{transferVerb, first})
			default:
				p.open(panel{fileVerb, first})
			}
		},
		"e": func(shopID string) {
			if row, ok := reviewMerchant(p.data.Peek(), shopID); ok && len(row.Transactions) > 0 {
				p.open(panel{editVerb, row.Transactions[0].ID})
			}
		},
		"r": func(shopID string) {
			if row, ok := reviewMerchant(p.data.Peek(), shopID); ok && len(row.Transactions) > 0 {
				p.accept(ctx, row.Transactions...)
			}
		},
	}
}

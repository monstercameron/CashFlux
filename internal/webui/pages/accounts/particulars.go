// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// particular is one thing known about an account.
type particular struct {
	term, value string
	// href makes the value a link, out of the app when it is not a path.
	href string
}

// particulars are the facts of an account. Only what is filled in is there.
func (p *page) particulars(ctx context.Context, now rx.Getter[accounts.Details]) h.Node {
	known := func(t *rx.Track) []particular { return p.known(ctx, now(t)) }
	return design.Rewritten(ctx, func(t *rx.Track) string { return fmt.Sprint(known(t)) }, func(ctx context.Context) h.Node {
		items := []widgets.Description{}
		for _, fact := range known(rx.Untracked()) {
			item := widgets.Description{Term: kit.Lit(fact.term), Value: kit.Lit(fact.value)}
			if fact.href != "" {
				item.Content = func(ctx context.Context) h.Node {
					return kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(fact.value), Href: fact.href, External: !strings.HasPrefix(fact.href, "/")})
				}
			}
			items = append(items, item)
		}
		list := func(ctx context.Context) h.Node {
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
		}
		d := now(rx.Untracked())
		if !d.Debt {
			return list(ctx)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{list, func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.accounts.details.payoff"), Href: pageOf("/debt", design.OpenKey, d.AccountID)})
		}}})
	})
}

// known are the particulars that are filled in, under the labels they have in the form.
func (p *page) known(ctx context.Context, d accounts.Details) []particular {
	form := d.Form
	var out []particular
	add := func(key, value string) {
		if value != "" {
			out = append(out, particular{term: i18n.T(ctx, "web.accounts."+key), value: value})
		}
	}
	day := func(key string, day time.Time) {
		if !day.IsZero() {
			add(key, design.DayAlone(ctx, day, p.today()))
		}
	}
	monthly := func(key string, day int) {
		if day > 0 {
			add(key, i18n.T(ctx, "web.accounts.details.monthly", i18n.Int("day", day)))
		}
	}
	add("form.kind", i18n.T(ctx, "web.accounts.type."+string(d.Type)))
	add("form.bank", d.Bank)
	for _, bank := range form.Institutions {
		if bank.ID != form.InstitutionID {
			continue
		}
		if site := safeSite(bank.SupportURL); site != nil {
			out = append(out, particular{i18n.T(ctx, "web.accounts.bank.site"), site.Hostname(), site.String()})
		}
		add("bank.phone", bank.SupportPhone)
	}
	add("form.whose", owners(ctx, form))
	switch {
	case d.LimitUsed != nil:
		add("details.used", i18n.T(ctx, "web.accounts.details.limit", i18n.Int("percent", *d.LimitUsed), i18n.Str("limit", design.AmountText(form.CreditLimit))))
	case form.CreditLimit.IsPositive():
		add("form.limit", design.AmountText(form.CreditLimit))
	}
	if d.Debt {
		if form.APR != nil {
			add("form.rate", percent(*form.APR))
		}
		if form.MinPayment.IsPositive() {
			add("form.minimum", design.AmountText(form.MinPayment))
		}
		monthly("form.due", form.DueDay)
		monthly("form.closes", form.StatementDay)
		add("form.lender", form.Lender)
	} else {
		if form.APY != 0 {
			add("form.yield", percent(form.APY))
		}
		if form.ExpectedReturn != 0 {
			add("form.growth", percent(form.ExpectedReturn))
		}
		day("form.locked", form.LockUntil)
	}
	day("details.matched", d.Matched)
	if form.ExcludeNetWorth {
		add("details.worth", i18n.T(ctx, "web.accounts.details.left"))
	}
	for _, field := range form.Fields {
		if value := p.ownValue(ctx, form.Custom[field.Key], string(field.Type)); value != "" {
			out = append(out, particular{term: field.Label, value: value})
		}
	}
	add("form.heir", form.BeneficiaryNote)
	add("form.notes", form.Notes)
	return out
}

// ownValue writes the value of one of the household's own fields.
func (p *page) ownValue(ctx context.Context, value any, kind string) string {
	switch v := value.(type) {
	case bool:
		if v {
			return i18n.T(ctx, "web.form.yes")
		}
		return i18n.T(ctx, "web.form.no")
	case float64: // float: a number the household typed, not an amount
		return strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		if day, err := time.Parse(time.DateOnly, v); err == nil && kind == "date" {
			return design.DayAlone(ctx, day, p.today())
		}
		return v
	}
	return ""
}

// percent writes a yearly rate. float: rates are stored as percentages, and this only shows one.
func percent(rate float64) string {
	return strconv.FormatFloat(rate, 'f', -1, 64) + design.PercentMark()
}

// owners says whose an account is: one person's, everyone's, or how it is split.
func owners(ctx context.Context, form accounts.Form) string {
	name := func(id string) string {
		i := slices.IndexFunc(form.Owners, func(o accounts.Owner) bool { return o.ID == id })
		if i < 0 {
			return ""
		}
		if form.Owners[i].Name == "" {
			return i18n.T(ctx, "web.accounts.form.everyone")
		}
		return form.Owners[i].Name
	}
	if len(form.Shares) == 0 {
		return name(form.OwnerID)
	}
	var parts []string
	for _, owner := range form.Owners {
		if share := form.Shares[owner.ID]; share > 0 {
			parts = append(parts, name(owner.ID)+" "+strconv.Itoa(share)+design.PercentMark())
		}
	}
	return strings.Join(parts, i18n.T(ctx, "web.accounts.sep"))
}

// safeSite reads the address of a bank's website. People leave out the scheme, and nothing but a
// website may become a link.
func safeSite(text string) *url.URL {
	if text == "" {
		return nil
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	site, err := url.Parse(text)
	if err != nil || site.Scheme != "https" && site.Scheme != "http" || site.Hostname() == "" {
		return nil
	}
	return site
}

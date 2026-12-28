// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words that open a drawer about something other than a record, and the actions on a holding.
const (
	pricesWord  = "prices"
	importWord  = "import"
	indexWord   = "index"
	targetsWord = "targets"

	priceKey    = "price"
	buyKey      = "buy"
	sellKey     = "sell"
	incomeKey   = "income"
	editKey     = "edit"
	purchaseKey = "purchase"
	currencyKey = "currency"
)

// verbs are the words of the address that open a drawer. Only the first one found counts.
var verbs = []string{priceKey, buyKey, sellKey, incomeKey, editKey, purchaseKey, currencyKey, design.OpenKey}

// panel is what the drawer is about: what to do, and with what. A purchase is one of the holding
// that is open: "?open=<holding>&purchase=<purchase>".
type panel struct{ verb, id, purchase string }

func panelAt(rc *router.Context) rx.Getter[panel] {
	return func(t *rx.Track) panel {
		return panelIn(func(word string) string { return rc.Query(t, word) })
	}
}

func panelIn(word func(string) string) panel {
	for _, verb := range verbs {
		id := word(verb)
		switch {
		case id == "":
		case verb == purchaseKey:
			return panel{verb: verb, id: word(design.OpenKey), purchase: id}
		default:
			return panel{verb: verb, id: id}
		}
	}
	return panel{}
}

// words are the panel in the address.
func (at panel) words() url.Values {
	switch at.verb {
	case "":
		return url.Values{}
	case purchaseKey:
		return url.Values{design.OpenKey: {at.id}, purchaseKey: {at.purchase}}
	}
	return url.Values{at.verb: {at.id}}
}

// key names the panel for the drawer, which only knows words.
func (at panel) key() string { return at.words().Encode() }

// leave takes the words of the present drawer out of the address and puts others in. It adds one step
// to the history.
func (p *page) leave(to panel) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, verb := range verbs {
		query.Del(verb)
	}
	maps.Copy(query, to.words())
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

// open shows another drawer in place of the one that is there.
func (p *page) open(at panel) { p.leave(at) }

// close leaves the drawer. A form about a holding leads back to that holding.
func (p *page) close() {
	at := panelAt(p.rc)(rx.Untracked())
	if at.verb == design.OpenKey || at.verb == currencyKey || at.verb == "" {
		design.CloseDrawer(p.rc, verbs...)
		return
	}
	p.leave(panel{verb: design.OpenKey, id: at.id})
}

// record is what a drawer shows. An id can be that of a holding or of a sale.
type record struct {
	panel    panel
	holding  *investments.Holding
	purchase *investments.Bought
	sale     *investments.Sale
	form     *investments.Form
	prices   *investments.Prices
	err      error // why there is nothing to show
}

func (p *page) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	switch {
	case at.id == "" || at.verb == currencyKey || at.verb == design.OpenKey && (at.id == targetsWord || at.id == indexWord):
	case at.verb == priceKey, at.verb == design.OpenKey && at.id == pricesWord:
		prices, err := p.area.Prices(ctx)
		out.prices, out.err = &prices, err
	case at.verb == design.OpenKey && (at.id == design.OpenNew || at.id == importWord):
		form, err := p.area.Form(ctx, "")
		out.form, out.err = &form, err
	case at.verb == editKey:
		form, err := p.area.Form(ctx, at.id)
		out.form, out.err = &form, err
	default:
		p.find(ctx, &out)
	}
	return out, nil
}

// find looks for a holding, and then for a sale with that id.
func (p *page) find(ctx context.Context, out *record) {
	holding, err := p.area.Holding(ctx, out.panel.id)
	if err == nil {
		out.holding = &holding
		if out.panel.verb == purchaseKey {
			bought, ok := purchaseIn(holding, out.panel.purchase)
			if !ok {
				err = kernel.ErrNotFound
			}
			out.purchase = &bought
		}
	}
	if out.err = err; !errors.Is(err, kernel.ErrNotFound) || out.panel.verb != design.OpenKey {
		return
	}
	sale, err := p.area.Sale(ctx, out.panel.id)
	out.sale, out.err = &sale, err
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has left
// the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
}

// drawer shows a record or a form. When one follows another, the first stays until the second has
// loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { loaded, _ := p.opened.Get(t); return loaded.panel.key() },
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(key string) kit.Text { return p.drawerTitle(ctx, key) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			opened := p.opened.Follow(ctx, func(r record) bool { return r.panel.key() == key })
			now := func(t *rx.Track) shown {
				page, _ := p.data.Get(t)
				out := shown{record: opened(t), edits: page.CanEdit}
				switch at := out.panel; {
				case at.verb == currencyKey:
					out.unclear, out.asks = unclearIn(page.Page, at.id)
				case at.verb == design.OpenKey && at.id == indexWord:
					out.index = page.IndexName
				case at.verb == design.OpenKey && at.id == targetsWord:
					out.mix = page.Mix
				}
				return out
			}
			return design.Anew(ctx, now, alike, p.panel)
		},
	})
}

// shown is what the open drawer is about, with what it takes from the page behind it.
type shown struct {
	record
	edits   bool
	asks    bool
	unclear investments.Unclear
	index   string
	mix     investments.Mix
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself,
// and so do the lines of prices and the steps of an import.
func alike(a, b shown) bool {
	if !design.StillThere(a.err, b.err) || a.edits != b.edits || !design.Same(a.sale, b.sale) {
		return false
	}
	steps := a.panel.verb == priceKey || a.panel.verb == design.OpenKey && (a.panel.id == pricesWord || a.panel.id == importWord)
	return steps || a.panel.verb == design.OpenKey && !isMutation(a.panel) || design.Same(a, b)
}

func isMutation(at panel) bool {
	if at.verb != design.OpenKey {
		return at.verb != ""
	}
	return at.id == pricesWord || at.id == importWord || at.id == indexWord || at.id == targetsWord || at.id == design.OpenNew
}

func (p *page) panel(ctx context.Context, r shown) h.Node {
	if isMutation(r.panel) && !r.edits {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx),
			Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: func() { p.leave(panel{}) }}},
		})
	}
	switch {
	case errors.Is(r.err, kernel.ErrNotFound):
		return design.Gone(ctx, func() { p.leave(panel{}) })
	case r.err != nil:
		return design.Notice(ctx, widgets.AlertOpts{
			Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: p.problem(ctx, r.err),
			Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
		})
	}
	switch r.panel.verb {
	case priceKey:
		return p.prices(ctx, r.panel.id)
	case buyKey, purchaseKey:
		return p.buy(ctx, *r.holding, r.purchase)
	case sellKey:
		return p.sell(ctx, *r.holding)
	case incomeKey:
		return p.income(ctx, *r.holding)
	case editKey:
		return p.edit(ctx, *r.form)
	case currencyKey:
		if r.asks {
			return p.currency(ctx, r.unclear)
		}
		return design.Gone(ctx, func() { p.leave(panel{}) })
	}
	switch r.panel.id {
	case pricesWord:
		return p.prices(ctx, "")
	case importWord:
		return p.importHoldings(ctx)
	case indexWord:
		return p.index(ctx)
	case targetsWord:
		return p.targets(ctx)
	case design.OpenNew:
		return p.add(ctx, *r.form, p.rc.PeekQuery(accountKey))
	}
	if r.sale != nil {
		return p.sale(ctx)
	}
	return p.holding(ctx)
}

// titles are those of the drawers whose title does not come from a record.
var titles = map[string]string{
	pricesWord: "update", importWord: "import", indexWord: "index", targetsWord: "targets", design.OpenNew: "add",
}

func (p *page) drawerTitle(ctx context.Context, key string) kit.Text {
	words, _ := url.ParseQuery(key)
	at := panelIn(words.Get)
	switch word := titles[at.id]; {
	case at.verb == design.OpenKey && word != "":
		return kit.Msg("web.investments." + word)
	case at.verb != design.OpenKey && at.verb != "":
		return kit.Msg("web.investments.one." + at.verb)
	}
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		switch {
		case loaded.panel != at || loaded.err != nil:
		case loaded.holding != nil:
			return cmp.Or(loaded.holding.Name, loaded.holding.Ticker)
		case loaded.sale != nil:
			return loaded.sale.Name
		}
		return i18n.T(ctx, "web.investments.one")
	})
}

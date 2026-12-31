// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The verbs of the address that open a drawer. One is open at a time.
const (
	openVerb     = design.OpenKey
	editVerb     = "edit"
	fileVerb     = "categorize"
	splitVerb    = "split"
	transferVerb = "transfer"
	linkVerb     = "link"
)

// The words of ?open= that are not the id of a transaction.
const (
	lineID         = "line"
	changeID       = "change"
	bulkTransferID = "transfers"
	templatesID    = "templates"
	importID       = "import"
	importSmartID  = "import-smart"
	datesID        = "dates"
)

// Words that fill in a new transaction, besides those of the filters.
const (
	amountKey   = "amount"
	templateKey = "template"
	lineKey     = "line"
)

var (
	verbs    = []string{editVerb, fileVerb, splitVerb, transferVerb, linkVerb, openVerb}
	seedKeys = []string{amountKey, templateKey, lineKey}
)

// panel says which drawer is open and for which transaction.
type panel struct{ verb, id string }

func (p panel) String() string {
	if p.id == "" {
		return ""
	}
	return p.verb + " " + p.id
}

// reads reports that the drawer shows a transaction and changes nothing by itself.
func (p panel) reads() bool {
	switch p.id {
	case "", design.OpenNew, lineID, changeID, bulkTransferID, templatesID, importID, importSmartID, datesID:
		return false
	}
	return p.verb == openVerb
}

// readOnly is what somebody who may not change anything sees at the address of a form: the
// transaction, or nothing.
func (p panel) readOnly() panel {
	switch {
	case p.verb != openVerb && p.id != "":
		return panel{openVerb, p.id}
	case p.reads():
		return p
	}
	return panel{}
}

func panelIn(words url.Values) panel {
	for _, verb := range verbs {
		if id := words.Get(verb); id != "" && id != "filters" {
			return panel{verb, id}
		}
	}
	return panel{}
}

func drawerKind(words url.Values) design.DrawerKind {
	switch at := panelIn(words); {
	case at.id == "":
		return design.NoDrawer
	case at.reads():
		return design.ReadingDrawer
	}
	return design.FormDrawer
}

func panelAt(t *rx.Track, rc *router.Context) panel {
	for _, verb := range verbs {
		if id := rc.Query(t, verb); id != "" && id != "filters" {
			return panel{verb, id}
		}
	}
	return panel{}
}

// asked is the drawer to show, once it is known what this person may do.
func (p *ledger) asked(t *rx.Track) panel {
	at := panelAt(t, p.rc)
	s, ok := p.data.Get(t)
	switch {
	case !ok:
		return panel{}
	case !s.CanEdit:
		if at == (panel{openVerb, design.OpenNew}) || at == (panel{openVerb, datesID}) {
			return at
		}
		return at.readOnly()
	case at == panel{openVerb, changeID} && len(p.selected()) == 0:
		return panel{} // after a reload nothing is selected any more
	}
	return at
}

func (p *ledger) activeSelection() *design.Selection {
	if p.look(rx.Untracked()).layout == reviewing {
		return p.reviewChosen
	}
	return p.chosen
}

func (p *ledger) selected() []string {
	sel := p.activeSelection()
	if sel == nil {
		return nil
	}
	return sel.IDs(rx.Untracked())
}

func (p *ledger) selectedRefs(ctx context.Context) ([]transactions.Ref, error) {
	if p.look(rx.Untracked()).layout == reviewing {
		return p.reviewRefs(ctx, p.selected())
	}
	return p.refs(ctx, p.selected())
}

// record is what a drawer shows, with the drawer it was loaded for.
type record struct {
	panel panel
	transactions.Details
	form      transactions.Form
	filing    transactions.Filing
	split     transactions.SplitForm
	other     transactions.Counterparts
	templates []transactions.Template
	// refs are the selected transactions, for the drawer that changes them.
	refs []transactions.Ref
	// err says why there is nothing to show.
	err error
}

func (p *ledger) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	switch {
	case at.id == "":
	case at == panel{openVerb, lineID}:
		out.form, out.err = p.area.Form(ctx, "", transactions.Seed{})
	case at == panel{openVerb, changeID}, at == panel{openVerb, bulkTransferID}:
		out.refs, out.err = p.selectedRefs(ctx)
	case at == panel{openVerb, design.OpenNew}:
		if !p.data.Peek().CanEdit {
			return out, nil
		}
		out.form, out.err = p.area.Form(ctx, "", p.seed())
	case at == panel{openVerb, templatesID}:
		out.templates, out.err = p.area.Templates(ctx)
	case at == panel{openVerb, importID}, at == panel{openVerb, importSmartID}, at == panel{openVerb, datesID}:
	case at.verb == editVerb:
		out.form, out.err = p.area.Form(ctx, at.id, transactions.Seed{})
	case at.verb == fileVerb:
		out.filing, out.err = p.area.Filing(ctx, at.id, p.view())
		if out.err == nil && !out.filing.CanCategorize {
			out.Details, out.err = p.area.Transaction(ctx, at.id)
		}
	case at.verb == splitVerb:
		out.split, out.err = p.area.SplitForm(ctx, at.id)
		if out.err == nil && !out.split.CanSplit {
			out.Details, out.err = p.area.Transaction(ctx, at.id)
		}
	case at.verb == transferVerb:
		out.other, out.err = p.area.Counterparts(ctx, at.id)
		if out.err == nil && out.other.Flow == transactions.Moved && out.other.Other != "" {
			out.Details, out.err = p.area.Transaction(ctx, at.id)
		}
	default:
		out.Details, out.err = p.area.Transaction(ctx, at.id)
	}
	return out, nil
}

// open shows a drawer in place of the one that is open.
func (p *ledger) open(at panel, more ...string) {
	p.rc.Navigate(p.addressWith(at, more...), router.WithScroll(false))
}

func (p *ledger) back() {
	if p.wayBack == nil || !p.wayBack.Go() {
		p.close()
	}
}

func (p *ledger) close() {
	design.CloseDrawer(p.rc, append(append([]string(nil), seedKeys...), verbs...)...)
}

// addressWith is the address of the page with another drawer, or with none. more are words for that
// drawer, each followed by its value.
func (p *ledger) addressWith(open panel, more ...string) string {
	path, query := p.baseQuery()
	if open.id != "" {
		query.Set(open.verb, open.id)
	}
	for i := 0; i+1 < len(more); i += 2 {
		query.Set(more[i], more[i+1])
	}
	return strings.TrimSuffix(path+"?"+query.Encode(), "?")
}

// baseQuery parses the current address once and removes drawer verbs and seed keys.
func (p *ledger) baseQuery() (string, url.Values) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, key := range seedKeys {
		query.Del(key)
	}
	for _, key := range verbs {
		query.Del(key)
	}
	return at.Path, query
}

// verbLinker builds addresses for one drawer verb without reparsing the query string per row.
type verbLinker struct {
	prefix, suffix string
}

func (v verbLinker) of(id string) string {
	if id == "" {
		return ""
	}
	return v.prefix + url.QueryEscape(id) + v.suffix
}

func linkerFor(path string, base url.Values, verb string) verbLinker {
	var before, after url.Values
	for k, vals := range base {
		if k < verb {
			if before == nil {
				before = url.Values{}
			}
			before[k] = vals
		} else if k > verb {
			if after == nil {
				after = url.Values{}
			}
			after[k] = vals
		}
	}
	prefix := path + "?"
	if len(before) > 0 {
		prefix += before.Encode() + "&"
	}
	prefix += url.QueryEscape(verb) + "="
	suffix := ""
	if len(after) > 0 {
		suffix = "&" + after.Encode()
	}
	return verbLinker{prefix: prefix, suffix: suffix}
}

type rowLinkers struct {
	open, file, split verbLinker
}

func (p *ledger) rowLinkers(withRefile bool) rowLinkers {
	path, base := p.baseQuery()
	out := rowLinkers{open: linkerFor(path, base, openVerb)}
	if withRefile {
		out.file = linkerFor(path, base, fileVerb)
		out.split = linkerFor(path, base, splitVerb)
	}
	return out
}

// drawer shows a transaction or a form. When one follows another, the first stays until the second
// has loaded.
func (p *ledger) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if p.asked(t) == (panel{}) {
				return ""
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.String()
		},
		Close: p.close,
		Title: func(string) kit.Text { return p.drawerTitle(ctx) },
		Body: func(ctx context.Context, _ string, _ func()) h.Node {
			at := p.opened.Peek().panel
			return design.Anew(ctx, p.opened.Follow(ctx, func(r record) bool { return r.panel == at }), alike, p.panel)
		},
	})
}

// alike reports two answers for which a drawer that is open is not drawn again. What is only read, and the
// line that somebody types, keep up by themselves.
func alike(a, b record) bool {
	return design.StillThere(a.err, b.err) && (a.panel.reads() || a.panel.id == lineID && (len(a.form.Accounts) == 0) == (len(b.form.Accounts) == 0) || design.Same(a, b))
}

func (p *ledger) panel(ctx context.Context, loaded record) h.Node {
	switch {
	case errors.Is(loaded.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case loaded.err != nil:
		return design.LoadFailed(ctx, loaded.err, p.opened.Reload)
	case loaded.panel.id == design.OpenNew && !p.data.Peek().CanEdit:
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
	case (loaded.panel.id == design.OpenNew || loaded.panel.id == lineID) && len(loaded.form.Accounts) == 0:
		return p.needsAccount(ctx)
	case loaded.panel.id == design.OpenNew, loaded.panel.verb == editVerb:
		return p.form(ctx, loaded.form, loaded.panel.verb == editVerb)
	case loaded.panel.verb == fileVerb && loaded.ID == "":
		return p.categorizing(ctx, loaded.filing)
	case loaded.panel.verb == splitVerb && loaded.ID == "":
		return p.splitting(ctx, loaded.split)
	case loaded.panel.verb == transferVerb && loaded.ID == "":
		return p.pairing(ctx, loaded.other)
	case loaded.panel.verb == linkVerb:
		return p.linking(ctx, loaded.Details)
	case loaded.panel.id == lineID:
		return p.lines(ctx)
	case loaded.panel.id == changeID:
		return p.changing(ctx, loaded.refs)
	case loaded.panel.id == bulkTransferID:
		return p.bulkTransfer(ctx, loaded.refs)
	case loaded.panel.id == templatesID:
		return p.templates(ctx)
	case loaded.panel.id == importID, loaded.panel.id == importSmartID:
		return p.importPanel(ctx, loaded.panel.id == importSmartID)
	case loaded.panel.id == datesID:
		return p.dateRangeForm(ctx)
	}
	return p.following(ctx, loaded)
}

func (p *ledger) importPanel(ctx context.Context, smart bool) h.Node {
	if p.importer == nil {
		return design.LoadFailed(ctx, kernel.ErrNotFound, p.opened.Reload)
	}
	accountID := ""
	if accounts := p.look(rx.Untracked()).view().AccountIDs; len(accounts) == 1 {
		accountID = accounts[0]
	}
	return p.importer(ctx, smart, accountID, func() {
		p.data.Reload()
		p.stripData.Reload()
	}, p.close)
}

func (p *ledger) drawerTitle(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		switch at := loaded.panel; {
		case at.id == design.OpenNew:
			return i18n.T(ctx, "web.transactions.add")
		case at.verb == editVerb:
			return i18n.T(ctx, "web.transactions.form.edit")
		case at.id == lineID || at.id == templatesID:
			return i18n.T(ctx, "web.transactions."+at.id)
		case at.id == importSmartID:
			return i18n.T(ctx, "web.transactions.importSmart.menu")
		case at.id == importID:
			return i18n.T(ctx, "web.transactions.importFile")
		case at.id == datesID:
			return i18n.T(ctx, "web.transactions.time.custom")
		case at.id == changeID:
			return design.Plural(ctx, "web.transactions.change.title", len(loaded.refs))
		case at.id == bulkTransferID:
			return design.Plural(ctx, "web.transactions.bulkTransfer.title", len(loaded.refs))
		case loaded.ID != "" && at.verb != linkVerb:
			return titleOf(ctx, loaded.Row)
		case at.verb == fileVerb && loaded.filing.ID != "":
			return titleOf(ctx, loaded.filing.Row)
		case at.verb == splitVerb && loaded.split.ID != "":
			return i18n.T(ctx, "web.transactions.split.title", i18n.Str("amount", design.AmountText(loaded.split.Amount)))
		case at.verb == linkVerb:
			return i18n.T(ctx, "web.transactions.link.title")
		case at.verb == transferVerb && loaded.other.ComesIn:
			return i18n.T(ctx, "web.transactions.other.in")
		case at.verb == transferVerb:
			return i18n.T(ctx, "web.transactions.other.out")
		}
		return i18n.T(ctx, "web.transactions.one")
	})
}

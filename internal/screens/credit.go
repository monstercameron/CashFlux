// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// readCredit asks the kernel how the credit cards are used.
func readCredit() (credit.Page, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return credit.Page{}, err
	}
	return host.Credit.Page(context.Background(), credit.View{})
}

// creditUse is how much of the limits is used, in percent, or -1 when there is nothing to say.
func creditUse() int {
	page, err := readCredit()
	if err != nil || page.Answer.Case == credit.Unknown || page.Answer.Case == credit.NeedsRate {
		return -1
	}
	for _, c := range page.Cards {
		switch c.State {
		case credit.Within, credit.Above, credit.Over, credit.InFavor:
			return page.Answer.Percent
		}
	}
	return -1
}

// creditSays is the answer in sentences: how much of the limits is used, what brings the cards to 30%,
// and which cards that leaves out.
func creditSays(a credit.Answer) []string {
	var says []string
	currencies := strings.Join(a.Missing, ", ")
	switch a.Case {
	case credit.Unknown:
		return []string{uistate.T("credit.unknown", a.Card)}
	case credit.NeedsRate:
		return []string{uistate.T("credit.needsRate", currencies)}
	case credit.NoLimits:
		says = []string{uistate.T("credit.noLimits", fmtMoney(a.Owed.Amount)), uistate.T("credit.addLimits")}
	case credit.Nothing:
		says = []string{uistate.T("credit.nothing")}
	case credit.Low:
		says = []string{uistate.T("credit.uses", a.Percent), uistate.T("credit.within")}
	case credit.High:
		says = []string{uistate.T("credit.uses", a.Percent), uistate.T("credit.payAll", fmtMoney(a.Pay.Amount))}
		if a.Above == 1 {
			says[1] = uistate.T("credit.payOne", fmtMoney(a.PayExact), a.AboveCard)
		}
	}
	if len(a.Missing) > 0 {
		says = append(says, uistate.T("credit.leavesOut", currencies))
	}
	if a.Case == credit.High || a.Case == credit.Low {
		if a.NoLimit == 1 {
			says = append(says, uistate.T("credit.oneNoLimit", a.NoLimitCard))
		} else if a.NoLimit > 1 {
			says = append(says, uistate.T("credit.someNoLimit", a.NoLimit))
		}
	}
	return says
}

// creditLead shows the answer, and says that CashFlux gives no score.
func creditLead(a credit.Answer) ui.Node {
	says := creditSays(a)
	rest := []any{}
	for _, text := range says[1:] {
		rest = append(rest, P(css.Class("t-body", tw.TextDim), text))
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
		P(css.Class("t-figure", tw.FontDisplay), Attr("data-testid", "credit-answer"), says[0]),
		Div(append([]any{css.Class(tw.Flex, tw.FlexCol, tw.Gap1), Attr("data-testid", "credit-more")}, rest...)...),
		P(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "credit-no-score"), uistate.T("credit.noScore")),
	)
}

func creditProblem(err error) ui.Node {
	return uiw.Card(uiw.CardProps{TestID: "credit-problem", Body: P(css.Class("err"), Attr("role", "alert"), uistate.KernelProblem(err))})
}

type creditCardProps struct {
	Card credit.Card
	App  *appstate.App
}

// creditCard is one card with its limit editor. It is keyed by its account, so a limit that is being
// typed stays when cards come and go above it.
func creditCard(p creditCardProps) ui.Node {
	c := p.Card
	var used, bar, pay ui.Node = Fragment(), Fragment(), Fragment()
	line := ""
	percent := func(tone string) {
		used = Span(css.Class("t-body", tw.TextDim), Attr("data-testid", "credit-card-util-"+c.AccountID), uistate.T("credit.used", c.Percent))
		bar = uiw.ProgressBar(uiw.ProgressBarProps{Percent: min(100, c.Percent), Tone: tone})
		line = uistate.T("credit.balanceOfLimit", fmtMoney(c.Owed), fmtMoney(c.Limit))
	}
	toPay := func(text string) {
		pay = P(css.Class("t-caption", tw.TextDim, tw.Mt1), Attr("data-testid", "credit-card-payment-"+c.AccountID), text)
	}
	switch c.State {
	case credit.Within:
		percent("bg-up")
	case credit.Above:
		percent("bg-warn")
		toPay(uistate.T("credit.payToReach", fmtMoney(c.Pay)))
	case credit.Over:
		percent("bg-down")
		toPay(uistate.T("credit.overLimit", fmtMoney(c.Excess), fmtMoney(c.Pay)))
	case credit.InFavor:
		line = uistate.T("credit.inFavor", fmtMoney(c.Favor))
	case credit.NoLimit:
		line = uistate.T("credit.owesNoLimit", fmtMoney(c.Owed))
	case credit.NoRate:
		line = uistate.T("credit.noRate", strings.Join(c.Missing, ", "))
	default:
		line = uistate.T("credit.noBalance")
	}
	closes := ""
	if !c.Closes.IsZero() {
		closes = uistate.T("credit.closes", uistate.LoadPrefs().FormatDate(c.Closes))
	}
	return Div(css.Class("credit-card-item", tw.Flex, tw.FlexCol, tw.Gap1), Attr("data-testid", "credit-card-"+c.AccountID),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween), Span(css.Class("t-body", tw.FontMedium), c.Name), used),
		bar, P(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "credit-card-balances-"+c.AccountID), line), pay,
		If(closes != "", P(css.Class("t-caption", tw.TextFaint), closes)),
		// Keep the editor's draft identity when siblings appear or disappear before it.
		WithKey(creditLimitOf(p), "credit-limit-"+c.AccountID))
}

// creditLimitOf is the limit editor of a card. The limit is edited in the currency in which it was
// entered, which can be another one than that of the card.
func creditLimitOf(p creditCardProps) ui.Node {
	if p.App == nil {
		return Fragment()
	}
	account, found, err := p.App.Store().GetAccount(p.Card.AccountID)
	if err != nil || !found {
		return Fragment()
	}
	limit := account.CreditLimit
	if limit.Currency == "" {
		limit.Currency = account.Currency
	}
	save := func(id, accountCurrency string, limit money.Money) error {
		return saveCreditLimit(p.App, id, accountCurrency, limit)
	}
	return Details(css.Class("hlt-curve"), Summary(Attr("aria-label", uistate.T("debt.creditLimitAria", account.Name)), uistate.T("credit.editLimit")),
		ui.CreateElement(creditLimitEditor, creditLimitEditorProps{AccountID: account.ID, Name: account.Name, AccountCurrency: account.Currency, Currency: limit.Currency, LimitMinor: limit.Amount, OnSave: save}))
}

type creditLimitEditorProps struct {
	AccountID, Name, AccountCurrency, Currency string
	LimitMinor                                 int64
	OnSave                                     func(string, string, money.Money) error
}

func creditLimitEditor(p creditLimitEditorProps) ui.Node {
	init := ""
	if p.LimitMinor > 0 {
		init = money.FormatMinor(p.LimitMinor, currency.Decimals(p.Currency))
	}
	val := ui.UseState(init)
	origin := ui.UseState([2]string{p.AccountCurrency, p.Currency})
	saved := ui.UseState(false)
	failed := ui.UseState(false)
	onInput := ui.UseEvent(func(v string) { val.Set(v); saved.Set(false); failed.Set(false) })
	commit := func() {
		identity := origin.Get()
		amount, err := money.ParseMinor(strings.TrimSpace(val.Get()), currency.Decimals(identity[1]))
		if err == nil && amount >= 0 && p.OnSave != nil && identity == [2]string{p.AccountCurrency, p.Currency} {
			err = p.OnSave(p.AccountID, identity[0], money.New(amount, identity[1]))
		} else {
			err = fmt.Errorf("invalid credit limit")
		}
		saved.Set(err == nil)
		failed.Set(err != nil)
	}
	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt1),
		Span(css.Class("t-caption", tw.TextFaint), uistate.T("credit.limitLabel")),
		Span(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "credit-limit-currency-"+p.AccountID), origin.Get()[1]),
		Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("any"), Attr("data-testid", "credit-limit-edit-"+p.AccountID),
			Attr("aria-label", uistate.T("credit.limitEditAria", p.Name)), Placeholder(uistate.T("credit.limitPlaceholder")), OnInput(onInput), OnBlur(func() { commit() }), uiw.FieldValue(val.Get())),
		If(saved.Get(), Span(css.Class("t-caption", tw.TextUp), Attr("role", "status"), uistate.T("credit.limitSaved"))),
		If(failed.Get(), Span(css.Class("t-caption", tw.TextDim), Attr("role", "status"), Attr("data-testid", "credit-limit-error-"+p.AccountID), uistate.T("credit.limitNotSaved"))))
}

// saveCreditLimit re-reads the current account so a draft cannot overwrite
// concurrent name, owner, or balance changes. Currency changes require a new edit.
func saveCreditLimit(app *appstate.App, id, accountCurrency string, limit money.Money) error {
	if app == nil {
		return fmt.Errorf("credit limit: app is not ready")
	}
	account, found, err := app.Store().GetAccount(id)
	if err != nil {
		return fmt.Errorf("credit limit: read account: %w", err)
	}
	if !found || account.Archived || account.Type != domain.TypeCreditCard {
		return fmt.Errorf("credit limit: account is unavailable")
	}
	currentCurrency := account.CreditLimit.Currency
	if currentCurrency == "" {
		currentCurrency = account.Currency
	}
	if account.Currency != accountCurrency || currentCurrency != limit.Currency || limit.Amount < 0 || !currency.Valid(limit.Currency) {
		return fmt.Errorf("credit limit: account currency changed or limit is invalid")
	}
	account.CreditLimit = limit
	if err := app.PutAccount(account); err != nil {
		return fmt.Errorf("credit limit: save account: %w", err)
	}
	uistate.BumpDataRevision()
	return nil
}

// creditPaid is which due dates of the last twelve months have a payment.
func creditPaid(p credit.Payments) ui.Node {
	rows := []any{css.Class(tw.Flex, tw.FlexCol, tw.Gap2)}
	if p.Judged == 0 {
		rows = append(rows, P(css.Class("empty"), Attr("data-testid", "credit-paid-none"), uistate.T("credit.paidNone")))
	} else {
		rows = append(rows, P(css.Class("t-body", tw.FontMedium), Attr("data-testid", "credit-paid"), uistate.T("credit.paid", p.Paid, p.Judged)))
	}
	for _, c := range p.Cards {
		text := uistate.T("credit.paidOf", c.Paid, c.Judged)
		if !c.HasDay {
			text = uistate.T("credit.paidNoDay")
		} else if c.Judged == 0 {
			text = uistate.T("credit.paidNothing")
		}
		rows = append(rows, Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween), Attr("data-testid", "credit-paid-"+c.AccountID),
			Span(css.Class("t-body"), c.Name), Span(css.Class("t-caption", tw.TextDim), text)))
		prefs := uistate.LoadPrefs()
		for _, m := range c.Missed {
			rows = append(rows, P(css.Class("t-caption", tw.TextWarn), Attr("data-testid", "credit-missed-"+c.AccountID), uistate.T("credit.missed", prefs.FormatDate(m.Due))))
		}
		for _, a := range c.After {
			rows = append(rows, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "credit-after-"+c.AccountID),
				uistate.TN("credit.paidAfterOne", "credit.paidAfter", a.Days, prefs.FormatDate(a.Due))))
		}
		for _, u := range c.Unsure {
			for _, in := range u.Credits {
				rows = append(rows, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "credit-unsure-"+c.AccountID),
					uistate.T("credit.unsure", prefs.FormatDate(u.Due), fmtMoney(in.Amount), prefs.FormatDate(in.Day))))
			}
		}
	}
	rows = append(rows, P(css.Class("t-caption", tw.TextFaint), uistate.T("credit.paidWhy")))
	return Div(rows...)
}

// creditPast is what the cards with a limit owed together at the end of each month.
func creditPast(h credit.History) ui.Node {
	if len(h.Points) == 0 {
		return P(css.Class("empty"), uistate.T("credit.pastEmpty"))
	}
	most := int64(1)
	for _, p := range h.Points {
		most = max(most, p.Owed.Amount)
	}
	rows := []any{css.Class(tw.Flex, tw.FlexCol, tw.Gap1), Attr("data-testid", "credit-past")}
	since := uistate.LoadPrefs().FormatDate(h.Since)
	switch h.Way {
	case credit.Less:
		rows = append(rows, P(css.Class("t-body"), uistate.T("credit.pastLess", fmtMoney(h.Change), since)))
	case credit.More:
		rows = append(rows, P(css.Class("t-body"), uistate.T("credit.pastMore", fmtMoney(h.Change), since)))
	default:
		rows = append(rows, P(css.Class("t-body"), uistate.T("credit.pastSame", since)))
	}
	for _, p := range h.Points {
		tone := "bg-up"
		if p.Owed.Amount > p.Target.Amount {
			tone = "bg-warn"
		}
		share, err := money.MulDiv(max(0, p.Owed.Amount), 100, most, money.RoundHalfAwayFromZero)
		if err != nil {
			share = 0
		}
		rows = append(rows, Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			Span(css.Class("t-caption", tw.TextFaint), Style(map[string]string{"min-width": "5rem"}), p.Day.Format("Jan 2006")),
			Div(css.Class(tw.Flex1), uiw.ProgressBar(uiw.ProgressBarProps{Percent: int(share), Tone: tone})),
			Span(css.Class("t-caption", tw.TextFaint), Style(map[string]string{"min-width": "6rem", "text-align": "right"}), fmtMoney(p.Owed))))
	}
	if h.LeftOut > 0 {
		rows = append(rows, P(css.Class("t-caption", tw.TextFaint), uistate.T("credit.pastLeftOut", h.LeftOut)))
	}
	return Div(rows...)
}

// CreditHealthPanelProps selects the short form that Debt payoff shows.
type CreditHealthPanelProps struct{ Summary bool }

// CreditHealthPanel is the answer of the Credit page with a link to the rest of it.
func CreditHealthPanel(p CreditHealthPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	if !p.Summary {
		return ui.CreateElement(CreditScreen)
	}
	page, err := readCredit()
	if err != nil {
		return creditProblem(err)
	}
	if len(page.Cards) == 0 {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("credit.emptyBody"))})
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3), uiw.Card(uiw.CardProps{Body: creditLead(page.Answer)}),
		P(css.Class("t-caption"), Attr("data-testid", "credit-handoff"), A(Href(uistate.RoutePath("/credit")), uistate.T("credit.seeFullPanel"))))
}

// CreditScreen is the /credit route: how much of the limits is used, and which payments were found. It
// gives no score. Every figure is the kernel's.
func CreditScreen() ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readCredit()
	if err != nil {
		return creditProblem(err)
	}
	if len(page.Cards) == 0 {
		return Fragment(ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("credit.emptyBody"), CTALabel: uistate.T("accounts.addFirst"), AddTarget: "account"}),
			P(css.Class("t-caption", tw.TextFaint), uistate.T("credit.noScore")))
	}
	cards := Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap4, tw.Mt3), MapKeyed(page.Cards, func(c credit.Card) any { return c.AccountID }, func(c credit.Card) ui.Node {
		return ui.CreateElement(creditCard, creditCardProps{Card: c, App: appstate.Default})
	}))
	return Div(css.Class("bento bento-credit"), []ui.Node{
		hltTile("crd-hero", "1 / span 4", hltSection("sec-credit-hero", uistate.T("credit.pageTitle"), nil, creditLead(page.Answer))),
		hltTile("crd-util", "1 / span 4", hltSection("sec-cf-util", uistate.T("credit.utilTitle"), nil, cards)),
		hltTile("crd-ontime", "span 2", hltSection("sec-cf-ontime", uistate.T("credit.ontimeTitle"), nil, creditPaid(page.Payments))),
		hltTile("crd-past", "span 2", hltSection("sec-cf-past", uistate.T("credit.pastTitle"), nil, creditPast(page.History))),
		Div(Style(map[string]string{"grid-column": "1 / span 4"}), ui.CreateElement(creditAINode)),
	})
}

// creditContextString is what the assistant is told about the cards: the facts of the page, and that
// they are no score.
func creditContextString() string {
	page, err := readCredit()
	if err != nil {
		return "Credit data unavailable.\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Credit cards of the household on %s. These are facts, not a credit score.\n", page.Today.Format("2006-01-02"))
	for _, text := range creditSays(page.Answer) {
		b.WriteString(text + "\n")
	}
	for _, c := range page.Cards {
		switch c.State {
		case credit.Within, credit.Above, credit.Over:
			fmt.Fprintf(&b, "- %s: %d%% used, %s of %s", c.Name, c.Percent, fmtMoney(c.Owed), fmtMoney(c.Limit))
			if c.Pay.IsPositive() {
				fmt.Fprintf(&b, ", pay %s to reach %d%%", fmtMoney(c.Pay), c.Target)
			}
			b.WriteByte('\n')
		case credit.InFavor:
			fmt.Fprintf(&b, "- %s: nothing owed\n", c.Name)
		case credit.NoLimit:
			fmt.Fprintf(&b, "- %s: %s owed, no limit entered\n", c.Name, fmtMoney(c.Owed))
		default:
			fmt.Fprintf(&b, "- %s: use unknown\n", c.Name)
		}
	}
	if p := page.Payments; p.Judged > 0 {
		fmt.Fprintf(&b, "Due dates with a payment, up to five days after them, in the last %d months: %d of %d.\n", p.Months, p.Paid, p.Judged)
	}
	if n := page.Payments.Unsure; n > 0 {
		fmt.Fprintf(&b, "Due dates where money came in that may be a payment or a refund, so nobody can tell: %d.\n", n)
	}
	return b.String()
}

// creditAINode asks the assistant about the cards (SMART-A11). It appears only when the feature is on;
// without a provider it says so. UsePrefs is called unconditionally so
// hook order is stable if the feature is toggled.
func creditAINode() ui.Node {
	pr := uistate.UsePrefs().Get()
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	const code = "SMART-A11"
	settings := uistate.LoadSmartSettings()
	if !settings.IsEnabled(code) || settings.IsMuted(code) {
		return Fragment()
	}
	backendAI := uistate.BackendAIActive(pr)
	if !aiProviderConfigured(app, backendAI) {
		return uiw.Card(uiw.CardProps{Title: uistate.T("credit.aiTitle"), TestID: "credit-ai",
			Body: P(css.Class("t-caption", tw.TextDim), uistate.T("smart.aiNeedsProvider"))})
	}
	f, ok := smart.ByCode(code)
	if !ok {
		return Fragment()
	}
	conn := resolveAIConn(app, backendAI, pr.ServerURL, pr.ServerToken)
	return uiw.Card(uiw.CardProps{Title: uistate.T("credit.aiTitle"), TestID: "credit-ai",
		Body: smartAIFeatureNode(f, conn)})
}

// fmtMinorAmount formats minor-unit integer cents into a comma-grouped decimal
// display string without a symbol (the symbol is prepended by callers) — the
// same grouping every other money figure gets via money.FormatAccounting.
func fmtMinorAmount(minor int64, decimals int) string {
	if decimals == 0 {
		return money.Group(fmt.Sprintf("%d", minor))
	}
	div := int64(1)
	for i := 0; i < decimals; i++ {
		div *= 10
	}
	whole := minor / div
	frac := minor % div
	if frac < 0 {
		frac = -frac
	}
	return money.Group(fmt.Sprintf("%d.%0*d", whole, decimals, frac))
}

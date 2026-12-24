// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// hundred turns a fraction into a percentage.
var hundred, _ = money.NewRate(100, 1)

// loanCardProps names the loan of a card.
type loanCardProps struct{ AccountID string }

// readLoans asks the kernel for the loans, and for one of them in full.
func readLoans(view loans.View) (loans.Page, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return loans.Page{}, err
	}
	return host.Loans.Page(context.Background(), view)
}

// saveLoanTerm keeps how many payments were agreed for a loan.
func saveLoanTerm(accountID string, count int) {
	host, err := uistate.Kernel()
	if err == nil {
		var form loans.Form
		if form, err = host.Loans.Form(context.Background(), accountID); err == nil {
			form.Count = &count
			_, err = host.Loans.SetTerms(context.Background(), form.Edit)
		}
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
}

// loanMonth writes a month and its year, or a dash for none.
func loanMonth(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("Jan 2006")
}

// loanCard is what there is to say about one loan. Every figure is the kernel's. It is a component of
// its own because of its hooks: the term, an extra amount to try, and the open schedule.
func loanCard(props loanCardProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	termS, extraS := ui.UseState(""), ui.UseState("")
	open := uistate.UseLoanScheduleOpen()
	onTerm := ui.UseEvent(func(v string) { termS.Set(v) })
	keepTerm := ui.UseEvent(func(v string) {
		termS.Set("")
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			saveLoanTerm(props.AccountID, n)
		}
	})
	onExtra := ui.UseEvent(func(v string) { extraS.Set(v) })
	toggle := ui.UseEvent(Prevent(func() {
		if open.Get() == props.AccountID {
			open.Set("")
			return
		}
		open.Set(props.AccountID)
	}))

	page, err := readLoans(loans.View{AccountID: props.AccountID, Extra: strings.TrimSpace(extraS.Get())})
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "loan-problem-"+props.AccountID), uistate.KernelProblem(err))})
	}
	if page.Loan == nil {
		return Fragment() // it went away since the list was read
	}
	l := *page.Loan
	decimals := currency.Decimals(l.Interest.Currency)
	var extraNode ui.Node = Fragment()
	if typed := strings.TrimSpace(extraS.Get()); typed != "" {
		if minor, err := money.ParseMinor(typed, decimals); err != nil || minor < 0 {
			extraNode = P(css.Class("t-caption", tw.TextWarn), Attr("data-testid", "loan-extra-error-"+l.AccountID), uistate.T("loans.extraAmountError", decimals))
		}
	}
	term := termS.Get()
	if term == "" && l.Facts.TermCount > 0 {
		term = strconv.Itoa(l.Facts.TermCount)
	}
	field := func(id, label, suffix string, input ui.Node) ui.Node {
		return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap3, tw.Mt3),
			Label(css.Class("t-caption", tw.TextDim), Attr("for", id), Style(map[string]string{"white-space": "nowrap"}), label),
			input, Span(css.Class("t-caption", tw.TextDim), suffix))
	}
	var try ui.Node = Fragment()
	if len(l.Stops) > 0 {
		try = field("loan-extra-"+l.AccountID, uistate.T("loans.extraLabel"), uistate.T("loans.extraPerMonth"),
			Input(css.Class("field"), Attr("id", "loan-extra-"+l.AccountID), Type("number"), Attr("min", "0"), Attr("step", "any"),
				Style(map[string]string{"width": "9.5rem"}), Placeholder(uistate.T("loans.extraPlaceholder", currency.Symbol(l.Interest.Currency))),
				OnInput(onExtra), Attr("aria-label", uistate.T("debt.loanExtraAria", l.Name)), uiw.FieldValue(extraS.Get())))
	}
	return uiw.Card(uiw.CardProps{Body: Div(css.Class(tw.FlexCol),
		loanHead(l), loanSays(page), loanFigures(l),
		field("loan-term-"+l.AccountID, uistate.T("loans.termLabel"), uistate.T("loans.termMonthsSuffix"),
			Input(css.Class("field"), Attr("id", "loan-term-"+l.AccountID), Type("number"), Attr("min", "1"), Attr("max", "1200"),
				Style(map[string]string{"width": "6rem"}), Placeholder(uistate.T("loans.termPlaceholder")), Disabled(!page.CanEdit),
				OnInput(onTerm), OnChange(keepTerm), Attr("aria-label", uistate.T("debt.loanTermAria", l.Name)), uiw.FieldValue(term))),
		try, extraNode, loanTried(l), loanSchedule(l, open.Get() == l.AccountID, toggle),
	)})
}

// loanHead is the name, the kind, the rate and what is owed.
func loanHead(l loans.Loan) ui.Node {
	kind := map[domain.AccountType]string{domain.TypeMortgage: "loans.typeMortgage", domain.TypePersonalLoan: "loans.typePersonalLoan"}[l.Facts.Type]
	if kind == "" {
		kind = "loans.typeLoan"
	}
	// No rate and a rate of 0% are different: only the first is a gap.
	rate, owed := uistate.T("loans.noApr"), "—"
	if l.Facts.Rate != nil {
		rate = l.Facts.Rate.Mul(hundred).Decimal(2) + "% APR"
	}
	if l.Owed != nil {
		owed = fmtMoney(*l.Owed)
	}
	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Mb3),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			Div(ClassStr("t-body "+tw.Fold(tw.FontMedium)), l.Name),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2), Span(css.Class("badge", "t-caption"), uistate.T(kind)), Span(css.Class("t-caption", tw.TextDim), rate)),
		),
		Div(ClassStr("t-figure "+tw.Fold(tw.FontDisplay)+" text-down"), Attr("data-testid", "loan-owed-"+l.AccountID), owed),
	)
}

// loanSays is why a loan has no end, and what needs a decision about it.
func loanSays(page loans.Page) ui.Node {
	l := page.Loan
	var lines []any
	say := func(tone css.Rule, id, text string) {
		lines = append(lines, P(css.Class("t-caption", tone, tw.Mb3), Attr("data-testid", id+"-"+l.AccountID), text))
	}
	switch l.State {
	case loans.NeedsRate:
		say(tw.TextWarn, "loan-state", uistate.T("loans.needsRate"))
	case loans.NeedsPayment:
		say(tw.TextWarn, "loan-state", uistate.T("loans.needsPayment"))
	case loans.NeverEnds:
		say(tw.TextWarn, "loan-state", uistate.T("loans.neverEnds", fmtMoney(page.Answer.Payment), fmtMoney(page.Answer.MonthInterest)))
	case loans.PaidOff:
		say(tw.TextDim, "loan-state", uistate.T("loans.paidOff"))
	case loans.InFavor:
		say(tw.TextDim, "loan-state", uistate.T("loans.inFavor", fmtMoney(l.Favor)))
	case loans.Unknown:
		say(tw.TextWarn, "loan-state", uistate.T("loans.unknown"))
	}
	for _, c := range page.Concerns {
		text := ""
		switch c.Kind {
		case loans.WrongBalance:
			text = uistate.T("loans.wrongBalance", fmtMoney(c.Amount))
		case loans.LeftAtTerm:
			text = uistate.T("loans.leftAtTerm", loanMonth(c.Day), fmtMoney(c.Amount))
		case loans.EndsEarly:
			text = uistate.T("loans.endsEarly", fmtMonthsHuman(c.Early.Years*12+c.Early.Months))
		case loans.OldBalance:
			if text = uistate.T("loans.neverChecked"); !c.Day.IsZero() {
				text = uistate.T("loans.oldBalance", uistate.LoadPrefs().FormatDate(c.Day))
			}
		default:
			continue
		}
		say(tw.TextWarn, "loan-"+string(c.Kind), text)
	}
	return Fragment(lines...)
}

// loanFigures are the payment, the interest and the end of a loan that has one.
func loanFigures(l loans.Loan) ui.Node {
	if l.State != loans.Ends {
		return Fragment()
	}
	tile := func(label, value, tone, note string) ui.Node {
		return Div(css.Class("stat"), Div(css.Class("stat-label"), label), Div(ClassStr("stat-value "+tone), value),
			If(note != "", Div(css.Class("t-caption", tw.TextDim), note)))
	}
	note := ""
	if l.Facts.WorkedOut {
		note = uistate.T("loans.workedOut")
	}
	return Div(css.Class(tw.Grid, tw.GridCols2, tw.Gap3, tw.Mb3), Attr("data-testid", "loan-figures-"+l.AccountID),
		tile(uistate.T("loans.monthlyPayment"), fmtMoney(l.Payment), "text-up", note),
		tile(uistate.T("loans.totalInterest"), fmtMoney(l.Interest), "text-down", ""),
		tile(uistate.T("loans.totalPaid"), fmtMoney(l.Facts.Total), "", ""),
		tile(uistate.T("loans.payoffDate"), loanMonth(l.Ends), "", uistate.T("loans.toGo", l.Facts.Left)),
	)
}

// loanTried is what the extra amount changes, what it costs each month included.
func loanTried(l loans.Loan) ui.Node {
	c := l.Chosen
	if c == nil {
		return Fragment()
	}
	row := func(tone css.Rule, name, before, after string) ui.Node {
		return P(css.Class("t-caption", tone), Attr("data-testid", "loan-preview-row-"+l.AccountID), uistate.T("preview.row", name, before, after))
	}
	rows := []any{css.Class("card-inset", tw.Mt2), Attr("data-testid", "loan-preview-"+l.AccountID),
		Div(css.Class("t-caption", tw.TextDim), uistate.T("preview.title")),
		row(tw.TextWarn, uistate.T("preview.mMonthly"), fmtMoney(l.Payment), fmtMoney(c.Pays))}
	switch c.Effect {
	case loans.Still:
		rows = append(rows, P(css.Class("t-caption", tw.TextWarn), uistate.T("loans.extraStill")))
	case loans.EndsNow:
		rows = append(rows, P(css.Class("t-caption", tw.TextUp), Attr("data-testid", "loan-savings-"+l.AccountID),
			uistate.T("loans.extraEnds", loanMonth(c.Ends), fmtMoney(c.Interest))))
	default:
		rows = append(rows, row(tw.TextUp, uistate.T("preview.mInterest"), fmtMoney(l.Interest), fmtMoney(c.Interest)))
		saves := uistate.T("loans.extraSaves", fmtMoney(c.Saves), loanMonth(c.Ends))
		if months := c.Sooner.Years*12 + c.Sooner.Months; months > 0 {
			saves = uistate.T("loans.extraSooner", fmtMoney(c.Saves), loanMonth(c.Ends), fmtMonthsHuman(months))
		}
		rows = append(rows, P(css.Class("t-caption", tw.TextUp), Attr("data-testid", "loan-savings-"+l.AccountID), saves))
	}
	return Div(rows...)
}

// loanSchedule lists every payment, with the extra amount when there is one. Its rows are only made
// while it is open, because there can be hundreds.
func loanSchedule(l loans.Loan, open bool, toggle ui.Handler) ui.Node {
	var months []loans.Month
	for _, year := range l.Years {
		months = append(months, year.Months...)
	}
	if len(months) == 0 {
		return Fragment()
	}
	label, note := uistate.T("loans.scheduleShow", len(months)), uistate.T("loans.scheduleNoteBase")
	if open {
		label = uistate.T("loans.scheduleHide")
	}
	if l.Chosen != nil {
		note = uistate.T("loans.scheduleNoteExtra")
	}
	var table ui.Node = Fragment()
	if open {
		var heads []any
		for _, name := range []string{"No", "Date", "Payment", "Principal", "Interest", "Balance"} {
			heads = append(heads, Th(uistate.T("loans.col"+name)))
		}
		type line struct {
			no int
			loans.Month
		}
		lines := make([]line, len(months))
		for i, m := range months {
			lines[i] = line{i + 1, m}
		}
		table = Div(css.Class("loan-sched-wrap"),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "loan-sched-note-"+l.AccountID), note),
			Table(css.Class("loan-sched"), Attr("data-testid", "loan-sched-"+l.AccountID), Thead(Tr(heads...)),
				Tbody(MapKeyed(lines, func(r line) any { return r.no }, func(r line) ui.Node {
					return Tr(Td(strconv.Itoa(r.no)), Td(loanMonth(r.Day)), Td(fmtMoney(r.Payment)), Td(fmtMoney(r.Principal)), Td(fmtMoney(r.Interest)), Td(fmtMoney(r.Left)))
				}))))
	}
	return Div(css.Class(tw.Mt3),
		Button(css.Class("btn", "btn-quiet"), Type("button"), Attr("data-testid", "loan-sched-toggle-"+l.AccountID),
			Attr("aria-expanded", boolAttr(open)), OnClick(ui.Handler(toggle)), label),
		table)
}

// LoansPanelProps configures LoansPanel. It needs nothing: the panel reads the kernel.
type LoansPanelProps struct{}

// LoansPanel shows a card for each loan. It is on Loans and on Debt payoff.
func LoansPanel(props LoansPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	page, err := readLoans(loans.View{})
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "loans-problem"), uistate.KernelProblem(err))})
	}
	rows := slices.Concat(page.Loans, page.PaidOff)
	if len(rows) == 0 {
		return uiw.Card(uiw.CardProps{Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(ClassStr("t-body "+tw.Fold(tw.FontMedium)), uistate.T("loans.emptyTitle")),
			P(css.Class("t-caption", tw.TextDim), uistate.T("loans.emptyBody")),
		)})
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap5), MapKeyed(rows,
		func(r loans.Row) any { return r.AccountID },
		func(r loans.Row) ui.Node { return ui.CreateElement(loanCard, loanCardProps{AccountID: r.AccountID}) }))
}

// LoansScreen is the /loans route.
func LoansScreen() ui.Node { return ui.CreateElement(LoansPanel, LoansPanelProps{}) }

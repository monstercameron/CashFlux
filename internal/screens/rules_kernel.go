// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// withRules calls the rules area of the kernel. It returns the wording of what went wrong, or ""
// when it worked. The kernel saves and redraws by itself.
func withRules(run func(ctx context.Context, api rulekernel.API) error) string {
	host, err := uistate.Kernel()
	if err == nil {
		err = run(context.Background(), host.Rules)
	}
	if err != nil {
		return uistate.KernelProblem(err)
	}
	return ""
}

// doRules is withRules for an action whose problem is shown as a notice. It says whether the action
// worked.
func doRules(run func(ctx context.Context, api rulekernel.API) error) bool {
	problem := withRules(run)
	if problem != "" {
		uistate.PostNotice(problem, true)
	}
	return problem == ""
}

// addCategoryRule adds a rule that files whatever says text into a category.
func addCategoryRule(text, categoryID string) string {
	return withRules(func(ctx context.Context, api rulekernel.API) error {
		form, err := api.Form(ctx, rulekernel.Seed{Text: text, CategoryID: categoryID})
		if err != nil {
			return err
		}
		form.Draft.ID = kernel.NewID()
		_, err = api.Add(ctx, form.Draft)
		return err
	})
}

// nameMerchant shows a merchant under another name from now on. raw is its name on statements.
func nameMerchant(raw, shown string) error {
	problem := withRules(func(ctx context.Context, api rulekernel.API) error {
		draft := rulekernel.NameDraft{ID: kernel.NewID(), Raw: raw, Shown: shown}
		names, err := api.Names(ctx, "")
		if err != nil {
			return err
		}
		for _, name := range names.Names {
			if !strings.EqualFold(strings.TrimSpace(name.Raw), strings.TrimSpace(raw)) {
				continue
			}
			saved, err := api.Name(ctx, name.ID)
			if err != nil {
				return err
			}
			draft = saved.Draft
			draft.Shown = shown
		}
		_, err = api.SaveName(ctx, draft)
		return err
	})
	if problem != "" {
		return errors.New(problem)
	}
	return nil
}

// ruleIdentity says in words what a rule fits.
func ruleIdentity(text string, l rulekernel.Limits) string {
	limits := ruleLimitTexts(l)
	switch {
	case text == "":
	case l.Exact:
		limits = append([]string{uistate.T("rls.cond.textEquals", uistate.T("rls.cond.fieldPayee"), text)}, limits...)
	case len(limits) == 0:
		return uistate.T("rules.matchLabel", text)
	default:
		limits = append([]string{uistate.T("rls.cond.says", text)}, limits...)
	}
	return uistate.T("rules.condLabel", strings.Join(limits, uistate.T("rls.cond.joiner")))
}

func ruleLimitTexts(l rulekernel.Limits) []string {
	var out []string
	add := func(key string, args ...any) { out = append(out, uistate.T(key, args...)) }
	switch l.Flow {
	case rulekernel.ComingIn:
		add("rls.cond.in")
	case rulekernel.GoingOut:
		add("rls.cond.out")
	}
	if l.From != nil && l.To != nil && *l.From == *l.To {
		add("rls.cond.amtEq", fmtMoney(*l.From))
	} else {
		if l.From != nil {
			add("rls.cond.amtGte", fmtMoney(*l.From))
		}
		if l.To != nil {
			add("rls.cond.amtLte", fmtMoney(*l.To))
		}
	}
	if l.Account.ID != "" {
		add("rls.cond.acctIs", ruleChoiceName(l.Account, "rules.unknownAccount"))
	}
	prefs := uistate.LoadPrefs()
	if !l.FirstDay.IsZero() {
		add("rls.cond.dateFrom", prefs.FormatDate(l.FirstDay))
	}
	if !l.LastDay.IsZero() {
		add("rls.cond.dateUntil", prefs.FormatDate(l.LastDay))
	}
	for _, k := range l.Kept {
		out = append(out, ruleKeptText(k))
	}
	return out
}

// ruleKeptText says in words what a limit is that the form has no field for.
func ruleKeptText(k rulekernel.Kept) string {
	amount := ""
	if k.Amount != nil {
		amount = fmtMoney(*k.Amount)
	}
	switch k.Kind {
	case rulekernel.KeptText:
		return uistate.T("rls.cond.textContains", uistate.T("rls.cond.fieldPayee"), k.Text)
	case rulekernel.KeptDetail:
		return uistate.T("rls.cond.textContains", uistate.T("rls.cond.fieldDesc"), k.Text)
	case rulekernel.KeptName:
		return uistate.T("rls.cond.textEquals", uistate.T("rls.cond.fieldPayee"), k.Text)
	case rulekernel.KeptUnlike:
		return uistate.T("rls.cond.amtNeq", amount)
	case rulekernel.KeptAbove:
		return uistate.T("rls.cond.amtGt", amount)
	case rulekernel.KeptBelow:
		return uistate.T("rls.cond.amtLt", amount)
	case rulekernel.KeptOther:
		return uistate.T("rls.cond.acctIsNot", k.Text)
	}
	return uistate.T("rls.cond.unreadable")
}

// ruleDoes says in words what a rule does.
func ruleDoes(d rulekernel.Does) string {
	var out []string
	if d.Category.ID != "" {
		out = append(out, uistate.T("rules.appliesTo", ruleChoiceName(d.Category, "rules.unknownCategory")))
	}
	if len(d.Tags) > 0 {
		out = append(out, strings.Join(d.Tags, ", "))
	}
	if d.Rename != "" {
		out = append(out, uistate.T("rules.renameDescMeta", d.Rename))
	}
	if d.Member.ID != "" {
		out = append(out, uistate.T("rules.memberMeta", ruleChoiceName(d.Member, "rules.unknownMember")))
	}
	if d.Pays.ID != "" {
		out = append(out, uistate.T("rules.paysMeta", ruleChoiceName(d.Pays, "rules.unknownAccount")))
	}
	if d.Reviewed {
		out = append(out, uistate.T("rules.reviewedMeta"))
	}
	if d.LeaveOut {
		out = append(out, uistate.T("rules.excludeMeta"))
	}
	return strings.Join(out, " · ")
}

func ruleChoiceName(c rulekernel.Choice, gone string) string {
	if c.Gone {
		return uistate.T(gone)
	}
	return c.Name
}

// ruleTrouble says what is wrong with a rule, or "".
func ruleTrouble(t *rulekernel.Trouble) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case rulekernel.Hidden, rulekernel.Double:
		return uistate.T("rules.shadowed", t.Other)
	case rulekernel.CategoryGone:
		return uistate.T("rules.problem.category")
	case rulekernel.AccountGone:
		return uistate.T("rules.problem.account")
	case rulekernel.MemberGone:
		return uistate.T("rules.problem.member")
	}
	return uistate.T("rules.problem.kept")
}

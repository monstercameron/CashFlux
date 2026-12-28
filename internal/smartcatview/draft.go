// SPDX-License-Identifier: MIT

package smartcatview

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartai"
)

// DraftFreeCode identifies the deterministic sentence parser.
const DraftFreeCode = "SMART-T22F"

// DraftAICode identifies the optional AI sentence parser.
const DraftAICode = "SMART-T22"

// DraftFill contains optional fields to merge into a transaction form.
type DraftFill struct {
	// AmountMajor is the parser's major-unit decimal string.
	AmountMajor string
	// Income is true when the sentence described money coming IN.
	Income bool
	Payee  string
	// Date is zero when the sentence named none.
	Date time.Time
	// CategoryID is set only by the Smart+ path, and only when the model named a
	// category the household actually has.
	CategoryID string
}

// Empty reports whether the parse found nothing worth applying.
func (f DraftFill) Empty() bool {
	return f.AmountMajor == "" && f.Payee == "" && f.Date.IsZero() && f.CategoryID == ""
}

// DraftSummary formats a parse using the caller's date and translation preferences.
func DraftSummary(f DraftFill, fmtDate func(time.Time) string, translate func(string, ...any) string) string {
	parts := []string{}
	if f.Payee != "" {
		parts = append(parts, f.Payee)
	}
	if f.AmountMajor != "" {
		if f.Income {
			parts = append(parts, translate("sm15.amountIn", f.AmountMajor))
		} else {
			parts = append(parts, translate("sm15.amountOut", f.AmountMajor))
		}
	}
	if !f.Date.IsZero() && fmtDate != nil {
		parts = append(parts, fmtDate(f.Date))
	}
	return strings.Join(parts, " · ")
}

// ParseAIDraft resolves an AI response against the real household catalog.
func ParseAIDraft(text string, catalog smartai.Catalog, now time.Time) (DraftFill, bool) {
	d, ok := smartai.ParseTxnDraft(strings.TrimSpace(text), catalog, now)
	if !ok {
		return DraftFill{}, false
	}
	return DraftFill{AmountMajor: d.AmountMajor, Income: !d.Negative, Payee: d.Payee, Date: d.Date, CategoryID: d.CategoryID}, true
}

// DraftView describes visibility and labels without rendering UI.
type DraftView struct {
	Raw                      string
	Offer                    DraftFill
	FromAI, Visible, ShowAsk bool
	DetailKey, Code, AskKey  string
}

// PresentDraft chooses the AI offer when available and applies feature preferences.
func PresentDraft(sentence string, local, ai DraftFill, provider, loading bool, settings smart.Settings) DraftView {
	raw := strings.TrimSpace(sentence)
	aiEnabled := provider && settings.IsEnabled(DraftAICode) && !settings.IsMuted(DraftAICode)
	freeEnabled := settings.IsEnabled(DraftFreeCode) && !settings.IsMuted(DraftFreeCode)
	v := DraftView{Raw: raw, Offer: local, Code: DraftFreeCode, DetailKey: "sm15.readLocal", AskKey: "sm15.aiAction"}
	if !ai.Empty() {
		v.Offer = ai
		v.FromAI = true
		v.Code = DraftAICode
		v.DetailKey = "catSuggest.aiSource"
	}
	v.Visible = (freeEnabled || aiEnabled) && settings.DensityOrDefault().Shows(smart.AffordanceFieldAssist)
	v.ShowAsk = aiEnabled && raw != "" && !v.FromAI
	if loading {
		v.AskKey = "sm15.aiPending"
	}
	return v
}

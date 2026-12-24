<!-- SPDX-License-Identifier: MIT -->
# Security review — data leaving the device on AI calls

**Scope of this review:** every code path where CashFlux transmits user financial
data off the device as part of an AI feature (Insights Q&A, "explain", affordability
answers, document vision import, and exchange-rate lookup). It documents *what* is
sent (scope) and *how* it is minimised (redaction / data-minimisation), and records
what the code sends today. Reviewed against `internal/aicontext`, `internal/aiprompt`,
`internal/ai` (transport), `internal/currency`, `internal/app/settings.go`, and
`internal/insights`.

Last reviewed: 2026-06-24. Re-run this review whenever the context builder, the
tier model, or the transport changes.

## 1. Trust model

- **Bring-your-own-key, client-side.** AI calls are made directly from the wasm
  client to the configured base URL (`internal/ai/transport.go` — the *only* place
  that touches the network) using the user's own API key (`ai.DefaultBaseURL` =
  `https://api.openai.com/v1`, overridable for a self-host proxy). There is no
  CashFlux-operated intermediary in the default path: the data goes to the user's
  own OpenAI account under their own terms.
- **Opt-in.** No AI call happens until the user supplies a key in Settings and
  invokes an AI feature. Local budgeting/planning/reports never call out.
- **Key storage.** The key lives in local prefs (optionally remembered) or, for the
  cloud tier, is uploaded once to the user's own server (`SetKey`, removable via the
  AI-key Remove flow + `DeleteAIKey`). The key is never embedded in screenshots,
  logs, or the context block.

## 2. Scope — what is sent

The context builder (`internal/aicontext`) is the choke point: it assembles a
**bounded, structured summary** of finances for the model's system prompt. The
governing rule (documented in the package): *inject a summary, never the raw
ledger* — bounded by top-N / recent-N and gated by an opt-in privacy tier; the
agent pulls further detail only via explicit tools (C82).

The current conversation privacy control (`aicontext.ConversationTier` in
`internal/aicontext/privacy.go`) has two levels:

| Level | What is sent |
|-------|--------------|
| `TierFull` (`"Full detail"`, current default) | Totals, category totals, KPIs, accounts, budgets, goals, top payees, recent transactions, remembered facts, and custom-field definitions; record-reading tools are available. |
| `TierAggregatesOnly` (`"Aggregates only"`) | Totals, category names, and KPIs only; individual accounts, budgets, goals, payees, transactions, remembered facts, custom-field definitions, and web lookups are withheld. |

When unset, `aicontext.ParseConversationTier("")` and `uistate.DefaultPrivacyTier()`
currently return `TierFull`. Switching the conversation chip to `"Aggregates only"`
restricts the context and tool allowlist and saves that choice as the default for
future conversations.

The graded context builder (`internal/aicontext/aicontext.go`) also supports a
separate `Tier` (`TierAggregates`, `TierFormulas`, `TierBreakdowns`,
`TierTransactions`) with bounded lists: `TopN` (default 5) per breakdown and
`RecentN` (default 10) recent transactions. Money and dates arrive pre-formatted as
display strings, so the builder stays pure (no `appstate`/`money`/`syscall/js`) and
unit-tests natively.

Looking up exchange rates with AI (`internal/app/settings.go`, `fxAIFetch`, using
`currency.BuildFXPrompt` and `ai.SendResponsesWebSearch`) sends the household's base
currency and the requested currency codes to the configured AI service with web
search. It sends no account names, balances, payees, or transactions.

## 3. Redaction / data-minimisation controls (present today)

1. **Per-conversation privacy tier.** `"Aggregates only"` (`TierAggregatesOnly`)
   filters individual records out of the context and applies an allowlist of
   aggregate tools in `internal/aicontext/privacy.go`. When no choice is saved yet,
   conversations start in `TierFull` (`"Full detail"`).
2. **Bounded volume.** Top-N / recent-N caps bound how many breakdown and recent
   transaction items are included in the summary context.
3. **Summary context plus tools.** The full transaction store is not serialised into
   the system prompt; record specifics are fetched through tools when `TierFull` is
   active.
4. **No secrets in context.** The API key, server token, and CSRF value are never
   placed in the prompt block.
5. **Minimal FX lookup prompt.** Exchange-rate lookup sends only the base currency
   and the currency codes requested.

## 4. Residual risks & recommendations

- **R1 — Verbatim descriptions/payees at `TierBreakdowns`+.** Transaction
  descriptions and payee labels are user-entered free text and can contain PII
  (merchant names, person names, memos). At `TierTransactions` they are sent
  verbatim. *Recommendation:* offer an optional payee/description scrub (hash or
  truncate) for users who opt into transaction-level sharing; surface the tier and a
  one-line "what this shares" note at the point of opt-in.
- **R2 — Third-party retention.** Once data reaches OpenAI (or a user proxy) it is
  governed by that provider's retention/training terms, outside CashFlux's control.
  *Mitigation:* the BYO-key model means the user already controls that account and
  its data-use settings; document this in the AI settings copy.
- **R3 — Vision import.** Document/image import (`internal/ai/vision.go`) sends image
  bytes for extraction. *Recommendation:* warn before first upload that the image
  leaves the device, and dedupe/review the extracted rows locally (already done) so
  nothing is auto-committed.

## 5. Summary

The assistant uses a bounded context builder, a per-conversation privacy toggle
(`TierFull` by default today, `TierAggregatesOnly` to withhold individual records),
and no secrets in prompt blocks. Document and image import sends the selected file
bytes to the configured AI service, and exchange-rate lookup sends the base currency
and requested currency codes to the configured AI service with web search.

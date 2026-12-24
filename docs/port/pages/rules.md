# Rules: what the page does today

Route `/rules`. Issue #422. Code: `internal/screens/rules.go`, `ruleaddform.go`, `payeealias_section.go`; the edit form is `RuleEditForm` in `dataedit_forms.go:411`. Logic: `internal/rules`, `ruleapply`, `rulesuggest`, `payeealias`, `payeeclean`, and `internal/appstate/appstate.go:1277-1446` and `:2376-2741`. All of it was read, nothing was run.

## What it is for

A rule says what to do with a transaction: when its text or its details fit, file it into a category and do a few more things. The page keeps the rules and the names merchants are shown under.

## What a rule is

- **Text**, without conditions: found in payee, name shown for the payee, description and cleaned payee, in any case, from the start of a word. "uber" fits "Uber Eats", not "Huber". Chinese, Japanese and Thai, and texts that start with a digit or sign, fit anywhere (`rules.go:160`, `:226`).
- **Conditions**, up to three in the forms, all of them have to fit (`conditions.go:114`): payee or description contains or equals; amount over, at least, under, at most, equal, not equal; the same for a signed amount; money in or out; account is or is not; day on, before, after, or in a month. "Contains" fits inside a word too. One whose value cannot be read never fits. With conditions the text is ignored; a new rule turns its text into "payee contains" (`:186`).
- **What it does**: category, tags, new description, member, mark as reviewed, leave out of budgets and reports, link as payment of a bill to an account.

## Which rule wins

The order is the list, top first; equal places go by id (`ListRules`). For a new transaction (`AutoCategorizeTransaction`, `appstate.go:1393`):

| What | Decided by |
| --- | --- |
| Bill link | the first rule that fits and links a bill; only when there is no link |
| Category | the first that fits and sets one; only when there is none |
| Tags, description, member, reviewed, left out | the first that fits and does anything but link a bill. Tags only when there are none; member only without an owner; description always |

- After a household's rules come its categories: one with a name of at least four letters works as a rule for that name (`transactionAutoRules`, `:1344`). The page does not say so.
- Transfers are never touched. Rules run when a transaction is added by hand, imported or read from a document, and before workflows.
- Applying to past transactions leaves out reviewed ones, replaces categories, and adds tags to those there are.

## From top to bottom

1. **Hero**: "Filed automatically" as a percentage, chips (rules, auto-filed, never fire, suggestions), and a sentence: "Your rules file 412 of your 460 transactions on their own.", with clauses for rules that never fire and suggestions. All transactions ever, without transfers.
2. **Your rules**, with "Apply to existing" (from one rule) and "Add rule", which moves the caret into the form. The form is always open: text, category (own choice of money in or out, with "New category"), tags with commas, bill account, assign to, reviewed, leave out, three conditions, a live line "Matches 14 transactions (Uber, Uber Eats)", and "Also apply to what it already matches", off.
3. **The list**, in order: number, text or conditions in words, what it does, a warning, a bar against the busiest rule, "41 transactions caught", "57 filed all-time" with the last day as a tooltip. The count opens eight matches with day, name and amount, and "…and 33 more". Buttons: Edit, and a menu with move up, move down, apply to all past transactions, apply to this year, delete.
4. **Merchant names**: original name → name shown. Add, change in the row, remove. The original stays on the transaction. One entry for each original name, in any case; adding it again replaces it. Earlier names are kept but shown only in the clean-up window of a transaction.
5. **Suggested rules**, five, then "Show all": payees seen at least three times with at least 80% in one category that no rule covers, best supported first. "Add" only; a suggestion cannot be put aside.
6. **Smart+ suggestions**: off at first. A switch, then "Scan my transactions": sends up to 40 transactions no rule fits, with amount and category, and the names of all categories to the AI provider. Answers with "Add" (`rules.go:123`).

## Actions

| Action | Rules |
| --- | --- |
| Add | Text or a condition, and one thing to do. Goes to the end. For new transactions only, unless ticked |
| Edit | A window. Without member, reviewed and leave out; with "Rename description to", which adding lacks |
| Delete | Asks first. What it changed stays |
| Reorder | Drag, or one step in the menu |
| Apply to existing | Asks, with the number for each rule. Makes a checkpoint first. Undo through Activity |
| Apply one rule | Asks: how many, how many have a category already, and a warning from three different categories on. Category only. "Undo that" stays in the row until the page is left; refused when a category changed since |
| Name: add, change, remove | Both names are needed. Removing asks first |

A rule also comes from a transaction ("Always categorize like this": payee, else description, and its category), from the review (one for each merchant), from a recurring charge, from linking a bill payment, and from the assistant.

## Recorded results

Fixed data, each checked by plain `go test` today. The issue asks that they stay true.

| Case | Result | Test |
| --- | --- | --- |
| "big", then "sofa", over the four transactions of `fullCtxs` | 2 covered; 2 and 1 matches | `rules/coverage_test.go:53` |
| The same two the other way round | 2 covered; 1 and 2 | same |
| "big", then "big store" | the second never runs | same |
| "big store", then "big" | both run | same |
| No rules, or no transactions | all zero, no warnings | same |
| "uber" in a payee with "Huber" | text: no; condition "contains": yes | `semantics_tc4n5_test.go:51`, `conditions_test.go:46` |
| Rule for "Blue Bottle Coffee", payee "SQ *BLUE BOTTLE COFFEE #47" | fits, through the cleaned name | `conditions_test.go:414` |
| Payee renamed to "QA Cleaner", rule for that name | fits | `rules_212_213_test.go:31` |
| Chinese, Japanese, Cyrillic | fit | `semantics_tc4n5_test.go:51`, `coverage_test.go:10` |
| Category rule above a bill rule | both apply | `appstate/rules_engine_test.go:80` |
| Preview before applying | same count, nothing written | same, `:128` |
| Undo after applying | the old category comes back, not a blank | `ruleapply_test.go:131` |
| Suggestion for a payee other rules cover | none | `rulesuggest_test.go:42`, `:131` |
| "AMZN Mktp US*2K4RT0", "SQ *BLUE BOTTLE", "998812" | Amazon, Blue Bottle, 998812 | `payeealias_test.go` |

## States

Not ready: one line. No rules: a sentence with "Add your first rule", which opens a second copy of the form. No transactions: no counts, no assistant part. The scan has loading, failed and nothing found. No filter, no search, no address beyond `/rules`: a prefilled form travels in memory and is lost on reload.

## Defects

- **#562, money**: an amount limit is compared with the minor units of any currency, so $50.00 fits ¥6,000; the form asks for cents, and `50.00` never fits.
- #563: counts, coverage and "never runs" do not follow the engine.
- #564: applying to past transactions does less, or more, than it says.
- #565: forms refuse valid rules, drop conditions and save ones that never match.
- Reordering rules and changing names is not refused for a view-only member (`appstate.go:1322`, `payeealias_ops.go`), unlike adding and deleting.
- Two cleaners make names from the same text, `payeealias.Normalize` and `payeeclean.Suggest`, with different results ("AMZN MKTP": Amazon, or Amzn Mktp). Rules look at both, suggestions use the second, the ledger shows the first.
- The count of a rule is over all years, so a rule for a shop that is gone looks as busy as ever.

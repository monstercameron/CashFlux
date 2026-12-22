# Assistant: what the page does today

Address `/assistant`; `/insights` and `/smart` lead here. Issue: #392. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design. Kernel area: `internal/kernel/assistant`, which is still empty; all logic is in the old packages named below. Files without a path are in `internal/screens`.

## What it is for

Three things that grew together: a chat that answers questions about the household's money and can change data after approval, a report on this month's spending, and a switchboard for 117 small helpers on other pages ("Smart").

The chat and some helpers use an AI service (OpenAI, or an address of the person's choice) with the person's own key, or the household's CashFlux server. Everything else is worked out on the device.

## Frame

- Tabs **Ask**, **Insights**, **Automations** with one line about each (`assistant.go:97`, `:202`). Addresses `/assistant/ask`, `/assistant/insights`, `/assistant/automations`. `/assistant` opens Ask, `/insights` Insights, `/smart` and `/assistant/smart` Automations; the entry in the history is replaced (`internal/assistantview/tab_route.go`).
- Text left by another page (health score, yearly report) is put into the message box, not sent (`internal/uistate/explainseed.go`).
- The report filter of the app (accounts, members) applies to Ask's figures and to Insights. A line says so on Ask and links to `/reports`.

## Ask (`insights.go`, `assistant_chat_components.go`)

**Layout.** Head with the connection ("Live agent", "Verified", "Key rejected", "On-device"), the conversation, the message box, and a side list, a drawer on narrow windows: flagged activity, spending highlights, three pinned answers, all conversations.

**An empty conversation** shows an introduction, three things it can do (ask, do, estimate), what a key is and the full list of what the assistant can change, questions to press, three recent conversations and three invented examples. Without a key the questions are limited to four that work on the device: net worth, bills due, savings goals, health score. With data, more are made from it (`assistantview/questions.go`).

**What happens to a question** (`:817`), in this order:

1. "Can I (we) afford $N", with "by <month>" or "in N months": answered on the device.
2. One of eleven known questions: answered on the device, also when a key is there. See below.
3. Everything else goes to the AI service. Without a key: "Add your OpenAI key in Settings first."

A question that is pressed is sent at once. Enter sends, Shift+Enter is a new line, Up and Down bring back earlier questions. A microphone button turns speech into text.

**What a message to the AI service holds** (`buildMessages`, `:402`): instructions (the person can replace them), net worth, income and spending of the month and the number of accounts, all category names, the household's own fields, what the assistant was told to remember, the whole conversation so far, and then whatever its tools return: up to 64 KB each, six rounds, 90 seconds a round. A line at the box says "Next message sends full detail, about N tokens" and **What's shared?** lists it (`:1833`).

- **Full detail** (standard) or **Aggregates only**, which holds back sixteen tools that return single records (list below) (`internal/aicontext/privacy.go`). One setting for all conversations; changing it stops a running answer.
- Searching the web and reading a web page are tools too. They need no approval.
- After four messages in full detail, a title is asked for by sending the conversation once more (`:1370`).
- The list of models is fetched from the service each time the page opens with a key (`:129`).

**Messages.** Answers come in word by word. Per message: copy, pin, rate up or down (stays on the device), ask again, edit and ask again (drops what follows), delete (drops what follows), "How I got this" with the tool results behind an answer that has a number, tokens and cost.

**Conversations.** The newest one opens. Saved by themselves with the household's data; the title is the first 40 characters of the first question until there is a better one. Rename, export as a text file, delete (at once), search in titles and texts. Each keeps its own model and limit.

**Settings of the chat**: model (six recommended, or all), thinking (low, medium, high; for models that have it), limit per conversation (none, 25,000, 50,000, 100,000 or 250,000 tokens), what is shared, the instructions, key or server.

**A finding on the page** can be attached to a question with **Discuss**. Its evidence goes along: the payments, the shop's history, the repeating item. Next steps are offered by kind: remove or merge a double payment, add or pause a missing one, plan for a rise, update a balance.

### Answers worked out on the device

Matching is by words, in this order; the first that fits wins (`internal/insights/localqa/matcher.go`, `answerer.go`; figures from `insights_localqa.go`).

| Question about | Answer | Rule |
|---|---|---|
| largest purchase | Your biggest expense this period was {amount} at {shop}. | this month |
| subscriptions | You have {n} subscriptions costing about {amount} a month. | every repeating item that goes out and is not paused (#573) |
| recent transactions | Your most recent: a, b and c. There are {n} more. | no transfers; future ones included (#573) |
| spending on a category | You've spent {amount} on {category} this period. | this month only; another period goes to the AI service |
| safe to spend | You have {amount} available to spend right now. | cash less bills until the end of the month less goals (#537) |
| budgets | number over and the worst one | this month or a month that is named |
| net worth | Your net worth is {amount} ({owned} in assets minus {owed} in liabilities). | |
| upcoming bills | You have {n} upcoming bills totalling {amount}. | next 30 days |
| goals | You're {n}% of the way to your "{goal}" goal. | the goal with the nearest date; the balance of its account if it has one |
| health score | Your financial health score is {n}/100 — {reading}. | |
| balance | Your current liquid balance is {amount}. | cash and savings |
| "can I afford" | yes or no, what is left, and what it is based on | net worth plus months times this month's net (#571) |

When a figure cannot be worked out: "I can't verify this from your saved data right now, so the amount is unknown, not zero."

### Tools

**Read** (no approval). Those marked * are held back in "Aggregates only".

| Area | Tools |
|---|---|
| Accounts and money | `financial_summary`, `account_balances`, `get_account_details`*, `project_account`*, `check_affordability`, `assess_financial_plan`*, `run_what_if` |
| Transactions | `list_transactions`*, `list_uncategorized_transactions`*, `find_transactions`*, `find_duplicate_transactions`*, `spending_by_category`, `spending_breakdown`, `compare_to_range`, `parse_rapid_capture` |
| Plans | `list_budgets`, `list_goals`, `check_goal_pace`, `goal_funding_plan`*, `list_goal_reservations`*, `list_recurring`*, `prepare_subscription_call`, `list_tasks` |
| Reports and formulas | `list_report_sections`, `report_section`, `trace_report_row`*, `list_formula_metrics`, `evaluate_formula`, `run_audit`, `tax_limits`, `gather_tax_records`* |
| Records and app | `data_manifest`*, `query_data`*, `read_record`*, `search_documents`*, `list_members`, `list_categories`, `list_remembered_facts`, `show_me` (opens a page), `route_image`, `build_diagnostic` |
| Internet | `web_search`, `fetch_webpage` |

**Change** (always approved first): `add_task`, `complete_task`, `add_transaction`, `update_transaction`, `delete_transaction`, `merge_duplicate_transactions`, `categorize_transactions`, `add_transfer`, `add_account`, `update_account_balance`, `add_goal_contribution`, `create_category`, `create_rule`, `create_workflow`, `dismiss_flagged_activity`, `remember_fact`. Deleting, merging and dismissing are marked "can't be undone".

### Approval (`chat_agent_trust.go`, `internal/toolperm`)

- A tool that changes something stops the answer. A card says what will change, which records it writes and whether it can be undone. **Approve** or **Decline**, one change at a time.
- Declined: the service is told "The user declined this change." and goes on.
- **Data that changed since the card was shown** is refused: "No change made: the matching transactions changed after approval was requested. Review the current matches and approve again." The same approval works once. If the household's data was replaced, the whole session ends.
- An approved change is written as done by the assistant and is one step to undo in Activity. The newest can be taken back under the conversation, as long as nothing else changed after it.
- `changeset_card.go` has a card for several changes with a switch per change, "Apply all (3)", "Applied 2 of 3" and "Undo all", which stops at the first failure. Nothing in the app creates such a plan, so it is never seen (#580).
- Viewers cannot approve; the write is refused by role.

## Insights (`assistant.go:297`)

From top to bottom. Without accounts there is only a text and a button to add one.

1. **Monthly review**, until it is done or put off for the month: recap, findings, budgets, goals, done. A step without anything to do is left out; each opens the page where the work is (`monthly_review.go`).
2. **The month**: spending in the period, more or less than before, one sentence with the category that rose most, the dates; the amount before, the top shop of this month, the number of findings. Period: this month (standard), last month, 3 months, 12 months; kept until the app closes. Compared with the same number of days just before (#575).
3. Build a custom metric with the `assistant_*` figures; links to `/reports` and `/transactions`.
4. **Spending of the last six whole months**, and last month against their average.
5. **Flagged activity**: a balance that moved unusually, likely double payments, a category that rose sharply, a repeating payment that did not come (`smart_adapter.go:122`). Three or more of one kind are folded into one. Open, discuss or dismiss. **What to do next**: findings worth money, by urgency, monthly gain, one-time gain and certainty, each with the reason it stands above the next, four at first (`next_actions.go`).
6. **Changes in spending**: categories away from their recent average, with the purchases that explain it. Each can be judged: one-time, expected, wrong category, new normal, look into it; judged ones are hidden. **Top shops**: 90 days, five of seven, each opens its transactions.
7. **Pinned answers**, newest first. **Habits**: more spent on weekends, or in the three days after pay day, from 120 days, only when it repeats (`internal/assistantview/habits.go`).

## Automations (`smart.go`, `smart_surface.go`, `smartai.go`, `internal/smart`)

- **Findings** of every helper that is on, on all pages: "Needs you" or "Watching", search, how serious, page, sort by urgency, amount or page; three per helper, ten per page. Each has one action (open, add a to-do, goal, repeating item or workflow, cancel a subscription) and Dismiss.
- **AI helpers** that are on, each with a box or button, its price per use and its last answer. They use fixed models: a small one, and once a larger one when the answer is not good enough.
- **The catalogue**: 117 helpers by page, "Free" or "AI". Free ones are on at first, AI ones off. For an AI helper: by hand, live, on opening, daily, weekly or monthly. Mute a page, how much to show, "Free only", "Enable all", "Disable all".
- **Digest** of findings as a notification: on opening, daily, weekly or monthly.
- **What AI costs**: this month's cost, calls and tokens by feature, kept 12 months, and a monthly limit in dollars (`aispendmeter.go`, `internal/appstate/aispend_ops.go`).

## States

| State | What the page does |
|---|---|
| No key | Ask answers the known questions, says so and explains a key. Insights and free helpers are complete |
| AI switched off | the head says "On-device" |
| Offline | nothing of its own: a question fails with the browser's message and "Try again" |
| Conversation limit reached | the box is closed with a sentence and a link to raise it |
| Monthly limit reached | a bar in Automations; nothing stops (#577) |
| Key refused | "Key rejected" in the head, the service's message under the question |
| Totals or net worth incomplete | a note; "can I afford" is not answered |
| Nothing flagged, no changes, no habits | a sentence each |

## Remembered

With the household's data: conversations, pinned answers, judgements, dismissed findings, helpers and their last answers, instructions, facts to remember, standard for what is shared, model, what AI cost, the limits. The key stays on the device, or on the server if the person puts it there, and is left out of sync and export. In memory only: the period, the number of tokens a conversation used, "This chat: ...".

## Links

Out: `/accounts`, `/transactions` (by category or shop), `/reports`, `/recurring`, `/todo`, `/goals`, `/workflows`, `/activity`, `/settings`, `/budgets`. In: Home ("Worth checking", the largest change), the strips of findings on other pages, the health score, the yearly report, workflows that ask a question on a schedule and leave the answer as a conversation.

## Known wrong results

| | |
|---|---|
| #571 | "Can I afford" counts the house as cash and misreads amounts |
| #573 | rent counts as a subscription, future payments as recent |
| #575 | the month is compared with the wrong days; one missing rate makes it zero |
| #577 | the monthly limit stops nothing, and some use is not counted |
| #580 | deleting has no Undo; judgements by name; one change at a time; fixed English; buttons only under a pointer |
| #537 | safe to spend, which one of the answers uses |

## Not done

Read from the code; nothing was run. #392 also asks for saved results of the device's answers, of every tool and of a script of proposals with fixed data and a fixed date. Those tests come with the logic (#393, #394): of the code above only `localqa`, `insights`, `assistantview`, `aicontext`, `toolperm`, `changeset` and `smart` run outside a browser today. All tools and `insights_localqa.go` need one.

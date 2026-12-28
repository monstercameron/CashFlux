# Assistant

Baseline: [pages/assistant.md](../pages/assistant.md). Issues: #395, #396 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What does this mean for our money, and can you sort it out for me?** A **workbench**: the list of conversations, one conversation, and a drawer that shows what is behind an answer or a proposed change. On a phone one of them at a time.
On an ordinary day somebody asks one thing, reads one sentence and leaves. On a bad day something looks wrong: the page names it and offers the way to fix it. Once a year they decide what runs by itself.

Four rules hold everywhere on the page, and the kernel enforces them, not the page:
1. **Everything stays on the device until the person says otherwise.** A question is first answered here. Only when that is not possible does the page offer to ask the service, and it shows before sending: to whom, what goes along, what stays, and the most it can cost.
2. **The choice belongs to one conversation, stays in sight at the message box and can be taken back there.** More is never sent than was agreed; if an answer needs more, it asks again.
3. **Nothing is sent by just opening the page**: no list of models, no title for a conversation, no test of the key.
4. **Nothing in the books changes without a yes**, and every yes has Undo.

## 2. The answer
On Ask it is what looks wrong, because that is what a person would ask about if they knew. Insights and Automations have their own. While a conversation is open there is none: the conversation is the answer, and its title is the title of the page.

| View, state | Sentence |
|---|---|
| Ask, findings | **2 things** are worth a look. First: Netflix was charged twice, $15.49 each time. Link: See all 2 → `?view=insights` |
| Ask, one finding | One thing is worth a look: the rent of Dec 1 has not come out of any account. Link: See it |
| Ask, none; some checks could not run | Nothing looks unusual in your accounts right now. / Nothing looks unusual in what could be checked. Amounts in CHF have no exchange rate. Link: Add rate for CHF → `/settings?view=currencies` |
| Insights; nothing to compare with; nothing spent | You spent **$2,310** by Dec 22, **$140 more** than by Nov 22. Eating out rose most. ("less than", "the same as") /  You spent **$2,310** by Dec 22. There is no earlier month to compare it with yet. / Nothing is spent yet this month. With a missing rate, added at the end: That leaves out amounts in CHF, which have no exchange rate. |
| Automations | Nothing here sends anything by itself. / **1 helper** sends data to OpenAI by itself. Then: AI has cost **$0.42** this month, of the $5.00 you allow. |
| No accounts | No answer. The empty view (section 5). |

Figures are in ink: more spending is not an error. **Attention**, amber, in two cases: the monthly limit is reached (**Change limit**), and the service refused the key at the last attempt (**Check key**), both → `/settings?view=ai`. Findings are not repeated as attention: the answer names them.

## 3. Wireframes
360 px: the start, a question that cannot be answered here (`?send=`), a conversation, a proposal (`?review=`).

```
┌────────────────────────────┐ ┌────────────────────────────┐ ┌────────────────────────────┐ ┌────────────────────────────┐
│ Assistant                  │ │ Ask OpenAI?          Close │ │ How to save on food  ⋯ [+] │ │ 3 changes            Close │
│ Ask  Insights  Automations │ │                            │ │ ‹ All conversations        │ │                            │
│                            │ │ This cannot be answered on │ │                            │ │ Nothing is changed yet.    │
│ 2 things are worth a look. │ │ this device. OpenAI can,   │ │     What did we spend on   │ │                            │
│ First: Netflix was charged │ │ with your own key.         │ │     food in November?      │ │ [x] Aldi, Dec 19    $64.20 │
│ twice, $15.49 each time.   │ │                            │ │ You spent $638 on food in  │ │     Groceries instead of   │
│ See all 2                  │ │ What it may see            │ │ November.                  │ │     no category            │
│                            │ │ (•) Totals only            │ │ Worked out on this device  │ │ [x] Costco, Dec 14 $286.40 │
│ Your question              │ │ ( ) Payments and shops too │ │ How I got this             │ │     Groceries instead of   │
│ ┌────────────────────────┐ │ │                            │ │                            │ │     Household              │
│ │ Can we afford a new…   │ │ │ What is sent               │ │     How could we spend     │ │ [ ] Corner shop, Dec 12    │
│ └────────────────────────┘ │ │ Your question              │ │     less?                  │ │     $8.10                  │
│ Stays on this device [Ask] │ │ Totals of 6 months         │ │ Food rose in October and   │ │     Groceries instead of   │
│                            │ │ 14 category names          │ │ has stayed there …         │ │     Eating out             │
│ What can we spend?         │ │ 5 budgets                  │ │ From OpenAI, which saw     │ │ Not possible any more      │
│ Which bills are due?       │ │ What stays here            │ │ totals                     │ │ Rewe, Dec 9                │
│ Can we afford $900 in May? │ │ Shops and single payments  │ │ How I got this             │ │     It was deleted         │
│                            │ │ Account names              │ │                            │ │     meanwhile.             │
│ Conversations              │ │ Costs $0.02 at most.       │ │ ┌──────────────────┐       │ │                            │
│ How to save on food   Tue  │ │                            │ │ │ Your question    │[Send] │ │ [Make 2 changes]           │
│ Car or train?       Dec 14 │ │ [Send to OpenAI]           │ │ └──────────────────┘       │ │ [Change nothing]           │
│ Show 12 more               │ │ [Not now]                  │ │ Sends totals to OpenAI     │ │                            │
│                            │ │                            │ │ Change                     │ │                            │
└────────────────────────────┘ └────────────────────────────┘ └────────────────────────────┘ └────────────────────────────┘
```

From 56.25 rem: conversations at the left (a third, at most 20 rem), the conversation beside them at 70 characters, the drawer from the right. Without `open` the right part holds the question box and the suggestions. Between 48 and 56.25 rem it is the phone's layout, wider.

```
│ Assistant                                                              [New conversation]  │
│ Ask  Insights  Automations                                                                 │
│ Conversations               │ How to save on food                                       ⋯  │
│ ▌How to save on food    Tue │                         What did we spend on food in November? │
│  Car or train?       Dec 14 │ You spent $638 on food in November.                          │
│  Year in review       Dec 2 │ Worked out on this device    How I got this                  │
│  Show 12 more               │ [ Your question                                    ]  [Send]  │
│                             │ Sends totals to OpenAI   Change                               │
```

## 4. Parts
`Page(area assistant.API) router.PageFunc`. Reads: `area.Page` for Ask, `area.Conversation` by `open`, `area.Insights` and `area.Automations` only while their tab is shown. One `design.Drawer`; its key is `send`, `review`, `why` or `edit`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`; `Main` "New conversation", `MainWhen` one is open; `MoreFn` while one is open: Rename, Download, Delete | `Conversation` | `area.Rename` (`design.Editor`, `?edit=<id>`); `device.DownloadBlob` with `Conversation.Text`; `area.Remove` with Undo |
| Tabs | `widgets.Tabs`, `Value` bound to `view` | | |
| Question box | `widgets.Conversation`: `Draft`, `OnSubmit`; on the start view without messages, in a conversation with `ConversationPage`, so that the page scrolls and the box stays at its lower edge. Its hint is always there: **Stays on this device** or **Sends totals to OpenAI**. **Change what it may see** → `?send=<conversation id>` is under the last answer and in More, because the box has no place for a button of the page | `Conversation.Share`, `Service` | `area.Ask`: it answers, or says `Needs` and `?send=<message id>` opens. If the conversation has agreed already, `area.Send` follows. While an answer is on its way a question stays in the box |
| Suggestions | three `kit.Button` `Ghost`; a press asks | `Page.Starters`: only what can be answered here | `area.Ask` |
| Messages | `ConversationMessage`: `Render` with the facts of the kernel for answers from the device and `stopgap.Markdown` with `Heading: 3` for the service's; `Note` says where an answer came from; `Actions` **How I got this** → `?why=<id>` and Copy (`ds.Copy`); `Menu` of a question: Ask again, Edit question | `Message` | `area.Ask` with `Replaces`, with Undo |
| Proposal in a conversation | `widgets.Callout` `CalloutQuiet`, "3 changes to check", **Check them**; afterwards "2 of 3 changes made", or "Nothing was changed" | `Message.Proposal` | `?review=<proposal id>` |
| Conversations | `design.Rows`, newest first, `Limit` five; beside the question box on the start view (`design.Beside`) and beside an open conversation (`design.Workbench`), where a narrow screen has **All conversations** instead; `kit.SearchField` in `q` from ten on; detail: the words that were found | `Page.Conversations` | title → `?open=<id>` |
| Drawer **send** | `kit.RadioGroup` "What it may see"; two `widgets.Descriptions`, what is sent and what stays, exact and from the kernel; the most it can cost. Main **Send to {service}**, then **Not now**. Opened by Change: main **Save changes**, then **Keep everything here** | `area.Preview` | `area.Share`, then `area.Send` with the preview's stamp |
| Drawer **review** | `design.Rows` `Plain` with `Tick` "Include this change", one sentence per change, amount; group "Not possible any more". Main **Make 2 changes**, then **Change nothing** | `area.Proposal` | `area.Approve` with the ids, with Undo; `area.Decline` |
| Drawer **why** | `design.Record`: the figures behind the answer as `design.Rows`, each a link to the page that owns it; **What was sent**: to whom, when, what, its cost, or "Nothing left this device." | `area.Explain` | |
| Insights, **Worth a look** | `design.Rows`, worst first (an overdrawn account, one that will run short, the soonest first, a card over its limit, money that may be lost, what is late, the rest), `Limit` five; several of a kind are a row that opens (`Row.Rows`). Actions: the fix, and Ask. ⋯: Dismiss | `Insights.Findings` | by `Finding.Fix`: `/duplicates?open=<id>`, `/recurring?pay=<id>`, `/accounts?confirm=<id>`, `/transactions?open=<id>`; `?about=finding:<id>`; `area.Dismiss` with Undo |
| Insights, picture | `design.Showpiece` with `design.PacePicture` and `Compare`: what each category took this month against its usual amount, at most six, the largest difference first. More than usual is ink, not red. A category without a usual amount is only in the list | `Shift.Spent`, `Shift.Usual` | a bar → the payments, like its row |
| Insights, **What changed** | `design.Rows`: category, "$120 more than usual. 2 purchases explain most of it."; five and "Show more". ⋯: It was a one-time thing, Expect this from now on | `Insights.Changes` | title → `/transactions?category=&from=&to=`; `area.Judge` with Undo. Below it **Habits**, a sentence each, from `Insights.Habits`; left out when there are none |
| Automations, **Helpers** | `design.Rows` with `Switch`: what it does, how often, what it may send and the most it costs each time. Switching on opens `?send=<helper id>` first. `internal/routines` calls `RunDue` while CashFlux is open, and the group and the sentence at the top say so | `Automations.Senders` | on: `area.Allow`, and only after it `area.SetHelper` with Monthly, or WithWorkflow for one of a workflow. Off: `area.SetHelper` with Never, which keeps what it may see |
| Automations, **Checks on this device** | beside the helpers from 56.25 rem: groups by page, folded, "11 of 12 on", a switch per check; `kit.Select` "Tell me about new findings" | `Automations.Checks`, `.Digest` | `area.SetCheck`, `area.SetDigest` |
| Automations, **What AI cost this month** | `design.Rows`, one row per use, and calls whose price is not known; link "Key, service and limit" → `/settings?view=ai` | `Automations.Cost` | |

## 5. States
- **Loading**: head and tabs at once; two lines for the answer, five for the list. While the service answers: the words as they come and **Stop**; a screen reader hears the finished answer once. Leaving the page stops it; what is there stays, marked "Stopped".
- **Empty**, no accounts: `widgets.EmptyState` "Ask about your money", **Add account** → `/accounts?open=new`. Automations still works.
- **No service** (no key, or AI is off): a question that cannot be answered here gets "I cannot work that out on this device. With an AI service I could." and **Set one up**. **Offline**: "You are offline. I can still answer questions about balances, spending, bills, budgets and goals." The question stays, with **Ask again**.
- **Limit reached**: attention, and nothing is sent, by nobody and nothing. **Too dear**: when the most it can cost is above what is left of the limit, the drawer says so instead of the button.
- **Failed**: the reason under the question with **Ask again**; what was typed is never lost. A figure that cannot be worked out is said as such, with the reason, never as a zero. **Partly**: an answer names the currencies left out (`kernel.Total`).
- **Needs more than agreed**: the answer ends with "To say more I would need to see single payments." **Decide** → `?send=`.
- **Data changed since the proposal**: changes that no longer fit move to "Not possible any more" with the reason, and the button counts the rest. If something changed between opening and pressing (`ErrConflict`), the drawer stays, shows the new state and says so. **Already decided**: what was done, no buttons.
- **View-only**: the line in the head; asks and reads. No proposals (the service is not offered the tools), no switches, no Dismiss. **Household**: from two members on, a muted line above the list: "Everybody in the household can read these." **Gone**, a conversation, message or proposal: `design.Gone`.

## 6. What moved, merged or went away
**The tools of the first release.** Each is a question or command of another kernel area, so an answer cannot differ from the page.
- *Read:* the month, accounts, net worth, what can be spent and "can we afford", spending by category in a period, budgets, goals, subscriptions, findings, to-dos. With payments agreed also: transactions, shops, bills one by one, rules.
- *Change:* add a to-do, add a transaction, set categories, merge duplicates, add a rule, move money between own accounts, update a balance, set money aside for a goal.
- *Left out:* deleting and freely editing transactions, new accounts, categories and workflows, dismissing findings, completing to-dos: quicker and safer on their own pages. Formulas, taxes, diagnostics, raw records, documents, reports by section, preparing a call: rare, and they can come one at a time. **Searching the web and reading web pages**: both send words to further services. They may return, each time with their own yes.

| Baseline | Now |
|---|---|
| Three tabs with a line about each; `/insights`, `/smart` | The tabs; their names say enough. Old addresses lead to them |
| Connection badges, server or key, model, thinking, instructions, facts to remember | Settings, "AI". This page says to whom only where something is sent |
| Full detail or aggregates only, one setting for all conversations, full at first | Per conversation: first nothing, then what is agreed. "What's shared?" is the drawer |
| Answers on the device, all twelve | Kept, first in line, translated, with their figures |
| Introduction, three tiles, what a key is, list of changes it can make, invented examples | Three suggestions from own data; the list of changes is in Help |
| Side list with flags, highlights, pins and chats; the newest one opens by itself; titles by AI | Conversations only, the rest is Insights; the start view, the newest is one press away; the first question is the title, and Rename |
| Limit per conversation in tokens, tokens and cost under each answer | The most it can cost before, the real cost in "How I got this", one monthly limit that holds |
| Rating answers, deleting single messages, Up and Down for old questions, a microphone | **Dropped.** Ratings changed nothing; edit a question or delete the conversation; the phone's keyboard has a microphone, and there it is clear who listens |
| Pinned answers | **Dropped**: an old figure kept as text looks true for ever. Existing pins become one conversation, "Kept answers" |
| Approving one change at a time; "This chat: …" | One proposal with all its changes; what was made stays in the conversation and in Activity |
| Report filter; monthly review in steps | **Dropped**: answers are about the household and say so when they are about one member or account; findings are here, and budgets and goals say on their own pages what needs a decision |
| Period picker, six-month trend, top shops, build a metric | One sentence about the month, the same as on Home; the rest is Reports and Studio |
| What to do next with its reasons; five judgements | Merged with findings, worst first, each with its fix; two judgements: "wrong category" is the title's link, "look into it" is Ask |
| 117 helpers with density, mute, "Enable all" | What runs by itself. A helper that is a button on another page is not listed; that page asks before it sends. No switch turns on several senders at once. Boxes for AI helpers (accounts, forecast, receipt) are on their own pages, or simply a question here |

## 7. Addresses and keys
`/assistant` with `view=insights`, `view=automations`; `open=<conversation id>`; `send=<message, conversation or helper id>`, `review=<proposal id>`, `why=<message id>`, `edit=<conversation id>`; `q`. `/insights` → `?view=insights`; `/smart` → `?view=automations`; `/assistant/ask`, `/assistant/insights`, `/assistant/automations` and `/assistant/smart` likewise.
`about=` opens a new conversation with a question filled in and **not asked**: `budget:<id>`, `finding:<id>`, `credit`, `rules`, `health`, `report`.
`n` goes to the question box, or starts a new conversation; `/` searches conversations; Escape closes the drawer. Enter sends and Shift+Enter is a new line; on a phone Enter is a new line. The drawer **send** starts at its title, never on the button that sends. After sending the focus returns to the box, after a proposal to its line in the conversation.
**Phone**: the box stays at the bottom edge and above the keyboard; the page scrolls, not a box in it; a table in an answer scrolls in its own box; targets are 44 px; at 200% text the send button moves below the box.

## 8. Copy
Keys start with `web.assistant.`; plural forms are one / other. `{service}` is `Service.Name`. Findings, suggestions, answers from the device and changes come as a key from the kernel (`design.Wording`).

| About | Key and text |
|---|---|
| page, conversations | `title` Assistant<br>`view` View<br>`view.ask` Ask<br>`view.insights` Insights<br>`view.automations` Automations<br>`new` New conversation<br>`all` All conversations<br>`rename` Rename<br>`name` Name<br>`renamed` Conversation renamed<br>`download` Download<br>`remove` Delete<br>`removed` Conversation deleted<br>`empty.title` Ask about your money<br>`empty.text` Add an account first. Then you can ask what you can spend, what is due and where it went.<br>`empty.add` Add account |
| answer on Ask, attention | `answer.findings` One thing is worth a look: {finding} / {count} things are worth a look. First: {finding}<br>`answer.see` See it / See all {count}<br>`answer.none` Nothing looks unusual in your accounts right now.<br>`answer.partial` Nothing looks unusual in what could be checked. Amounts in {currencies} have no exchange rate.<br>`answer.rate` Add rate for {currencies} |
| on Insights | `month.more` You spent {amount} by {day}, {change} more than by {before}.<br>`month.less` You spent {amount} by {day}, {change} less than by {before}.<br>`month.same` You spent {amount} by {day}, the same as by {before}.<br>`month.first` You spent {amount} by {day}. There is no earlier month to compare it with yet.<br>`month.none` Nothing is spent yet this month.<br>`month.rose` {category} rose most.<br>`month.fell` {category} fell most.<br>`month.missing` That leaves out amounts in {currencies}, which have no exchange rate.<br>`limit.reached` You have used the {amount} you allow for AI this month. Questions that can be answered here still work.<br>`limit.change` Change limit<br>`key.refused` {service} did not accept your key.<br>`key.check` Check key |
| question box | `ask.label` Your question<br>`ask.placeholder` Can we afford a new sofa in May?<br>`ask` Ask<br>`ask.send` Send<br>`ask.stop` Stop<br>`ask.latest` Newest message<br>`share.none` Stays on this device<br>`share.totals` Sends totals to {service}<br>`share.detail` Sends payments and shops to {service}<br>`share.change` Change |
| messages | `by.you` You asked<br>`by.device` Worked out on this device<br>`by.totals` From {service}, which saw totals<br>`by.detail` From {service}, which saw payments and shops<br>`stopped` Stopped<br>`why` How I got this<br>`copy` Copy<br>`copied` Copied<br>`again` Ask again<br>`edit` Edit question<br>`edited` Question changed, the answers after it are gone<br>`needs` To say more I would need to see single payments.<br>`needs.decide` Decide<br>`failed` {service} did not answer. Your question is kept.<br>`unknown` I cannot work that out on this device. With an AI service I could.<br>`setup` Set one up<br>`offline` You are offline. I can still answer questions about balances, spending, bills, budgets and goals.<br>`list` Conversations<br>`list.search` Search conversations<br>`list.more` Show {count} more<br>`list.none` Nothing found for "{words}".<br>`list.shared` Everybody in the household can read these. |
| sending | `send.title` Ask {service}?<br>`send.change` What {service} may see<br>`send.says` This cannot be answered on this device. {service} can, with your own key.<br>`send.server` This cannot be answered on this device. Your CashFlux server can ask {service}.<br>`send.see` What it may see<br>`send.totals` Totals only<br>`send.detail` Payments and shops too<br>`send.goes` What is sent<br>`send.stays` What stays here<br>`send.lasts` This holds for this conversation until you change it.<br>`send.cost` Costs {amount} at most.<br>`send.cent` Costs less than a cent.<br>`send.price` The price of this model is not known.<br>`send.dear` This could cost {amount}, more than the {left} left this month.<br>`send` Send to {service}<br>`send.not` Not now<br>`send.save` Save changes<br>`send.saved` Changes saved<br>`send.keep` Keep everything here |
| what is sent and what stays | `item.question` Your question<br>`item.talk` {count} earlier message / {count} earlier messages<br>`item.totals` Totals of {count} month / Totals of {count} months<br>`item.categories` {count} category name / {count} category names<br>`item.budgets` {count} budget / {count} budgets<br>`item.goals` {count} goal / {count} goals<br>`item.accounts` {count} account with name and balance / {count} accounts with name and balance<br>`item.payments` Up to {count} payment with shop, day and amount / Up to {count} payments with shop, day and amount<br>`item.bills` {count} bill / {count} bills<br>`item.own` Your instructions and what you asked it to remember<br>`stay.payments` Shops and single payments<br>`stay.accounts` Account names<br>`stay.always` Notes, files and account numbers |
| proposal, how I got this | `plan` {count} change to check / {count} changes to check<br>`plan.check` Check it / Check them<br>`plan.title` {count} change / {count} changes<br>`plan.says` Nothing is changed yet.<br>`plan.include` Include this change<br>`plan.gone` Not possible any more<br>`plan.make` Make {count} change / Make {count} changes<br>`plan.none` Choose at least one change.<br>`plan.no` Change nothing<br>`plan.made` {count} change made / {count} changes made<br>`plan.madeOf` {made} of {count} changes made<br>`plan.declined` Nothing was changed<br>`plan.moved` Your data changed meanwhile. Look at the changes again.<br>`why.title` How I got this<br>`why.figures` From your books<br>`why.sent` What was sent<br>`why.nothing` Nothing left this device.<br>`why.to` To {service}, {time}<br>`why.cost` Cost |
| insights | `look` Worth a look<br>`look.none` Nothing to look at.<br>`look.ask` Ask<br>`look.compare` Compare them<br>`look.pay` Mark as paid<br>`look.balance` Update balance<br>`look.payment` See the payment<br>`look.dismiss` Dismiss<br>`look.dismissed` Finding dismissed<br>`changed` What changed<br>`changed.more` {amount} more than usual.<br>`changed.less` {amount} less than usual.<br>`changed.by` {count} purchase explains most of it. / {count} purchases explain most of it.<br>`changed.none` Every category is close to its usual amount.<br>`changed.once` It was a one-time thing<br>`changed.expect` Expect this from now on<br>`changed.judged` Changes saved<br>`habits` Habits<br>`habit.weekend` You spend {amount} more a day on weekends.<br>`habit.payday` In the days after pay day you spend {amount} more a day. |
| automations | `auto.none` Nothing here sends anything by itself.<br>`auto.sends` {count} helper sends data to {service} by itself. / {count} helpers send data to {service} by themselves.<br>`auto.waits` What you allowed here waits until the AI service can be used.<br>`auto.cost` AI has cost {amount} this month.<br>`auto.costOf` AI has cost {amount} this month, of the {limit} you allow.<br>`helpers` Helpers<br>`helpers.note` One that is on asks by itself when its time has come and CashFlux is open.<br>`sends.totals` It may send totals to {service}, {amount} at most each time<br>`sends.detail` It may send payments and shops to {service}, {amount} at most each time<br>`sends.on` Helper switched on<br>`sends.off` Helper switched off<br>`often.never` Never<br>`often.now` At once<br>`often.daily` Every day<br>`often.weekly` Every week<br>`often.monthly` Every month<br>`checks` Checks on this device<br>`checks.count` {on} of {count} on<br>`checks.tell` Tell me about new findings<br>`checks.saved` Changes saved<br>`cost` What AI cost this month<br>`cost.unknown` {count} call without a known price / {count} calls without a known price<br>`cost.settings` Key, service and limit |

## 9. Missing
**`internal/kernel/assistant`**, most important first:

```go
type API interface {
	Page(ctx context.Context, words string) (Page, error)
	Conversation(ctx context.Context, id string) (Conversation, error)
	Starter(ctx context.Context, about, id string) (Wording, error)       // the question for ?about=
	Ask(ctx context.Context, q Question) (Asked, error)                   // saves and answers on the device; never sends
	Preview(ctx context.Context, id string, share Share) (Preview, error) // of a message, conversation or helper
	Share(ctx context.Context, id string, share Share) (kernel.Receipt, error)
	Send(ctx context.Context, s Sending, words func(soFar string)) (Message, error) // ending ctx stops it
	Explain(ctx context.Context, messageID string) (Explanation, error)
	Proposal(ctx context.Context, id string) (Proposal, error)
	Approve(ctx context.Context, id string, stamp kernel.Stamp, changeIDs ...string) (kernel.Receipt, error) // all or none; and Decline(ctx, id)
	Rename(ctx context.Context, id, title string) (kernel.Receipt, error) // and Remove(ctx, id)
	Insights(ctx context.Context) (Insights, error)
	Dismiss(ctx context.Context, findingID string) (kernel.Receipt, error)
	Judge(ctx context.Context, changeID string, verdict Verdict) (kernel.Receipt, error) // OneTime, Expected
	Automations(ctx context.Context) (Automations, error)
	SetCheck(ctx context.Context, id string, on bool) (kernel.Receipt, error)
	SetHelper(ctx context.Context, id string, often Often) (kernel.Receipt, error) // and SetDigest(ctx, often)
}
// Share is Nothing, Totals or Detail. Wording{Key string; Args []any}. Item{Kind ItemKind; Count int}.
type Service struct { State ServiceState; Name string; ByServer bool } // Ready, NoKey, Off, Offline, Refused, LimitReached
type Question struct { ID, AnswerID, ConversationID, Text, About, Replaces string }
type Asked struct { Receipt kernel.Receipt; Answered, NeedsService bool }
type Preview struct { Service Service; Sends, Stays []Item; AtMost Cost; Left *money.Money; Stamp kernel.Stamp }
type Cost struct { Amount money.Money; UnderCent, Known bool } // rounded up, never down
type Sending struct { MessageID, AnswerID string; Share Share; Stamp kernel.Stamp }
type Message struct { ID string; By Author; Says []Wording; Text string; State MessageState; Share, Needs Share
	Problem *kernel.Problem; Proposal *ProposalLine; At time.Time } // By: Person, Device, ByService. State: Done, Stopped, Failed
type Conversation struct { ID, Title, Text string; Share Share; Service Service; Messages []Message; Stamp kernel.Stamp }
type Page struct { Findings int; First *Finding; Unchecked []string; Service Service; Limit *money.Money
	Starters []Wording; Conversations []Line; Shared, CanEdit, Empty bool } // Line{ID, Title, Found string; At time.Time}. Unchecked: currencies without a rate
type ProposalLine struct { ID string; State ProposalState; Count, Made int } // Open, Made, Declined
type Proposal struct { ProposalLine; Changes []Change; Stamp kernel.Stamp }
type Change struct { ID string; Says, Detail Wording; Amount *money.Money; Problem *kernel.Problem }
type Finding struct { ID string; Kind FindingKind; Says Wording; Amount *money.Money; Fix FixKind; RecordID string } // worst first
type Insights struct { Month dashboard.Month; Findings []Finding; Changes []Shift; Habits []Habit }
type Shift struct { ID, CategoryID, Name string; Amount, Difference money.Money; More bool; Purchases int; From, To time.Time }
type Explanation struct { Figures []Figure; Sent *Sent } // Figure{Says Wording; Total kernel.Total; Owner Owner; ID string}; Sent{Service string; At time.Time; Items []Item; Cost Cost}
type Automations struct { Service Service; Senders []Helper; Checks []CheckGroup; Digest Often; Cost Spent; CanEdit bool }
```
- **`Send` is the only door** to an AI service: for this page, helpers, workflows of Studio, imports and receipts. It refuses when `Share` is Nothing or less than needed, when `AtMost` is more than what is left of the limit, and when the preview's stamp is old. What is sent is what the preview listed. It books tokens, model and price with the message, goes to the address the person set and to no other, and offers only the tools that `Share` allows. The request runs outside a plan, through a service that `apphost` passes in, so that tests can use one that records what it is given.
- Earlier messages follow the same rule: after a change from Detail to Totals, answers that saw payments are not sent again. Text that comes from payments, files or the service is data. It can never approve, raise `Share` or choose an address.
- `Month` and what can be spent are Home's (`dashboard.Month`, `dashboard.Spendable`), "can we afford" is Planning's forecast on top (#571), subscriptions are those of `recurring` (#573). Findings are ranked here for everybody: Home's tile and Notifications ask for the same list.
- `Approve` uses the commands of the other areas in one commit, so that one Undo takes all of it back. For TLA+: approving a record that changed, approving twice, approving and declining at once; two tabs that send against the last cents of the limit.
- **Old data**: pins become a conversation, judgements get category ids, and every conversation and helper starts with `Share` Nothing.
- **`kernel`**: `ErrUnavailable`, as Admin asks, for a service that did not answer. **Shared parts**: `Row.Switch *Switch`, `type Switch struct { On bool; Label string; Set func(on bool) }`: like `Tick`, at the right edge, for things that are on or off. `design.Moment` (Admin asks too). The shell should hide the bottom bar while the on-screen keyboard is open. `send`, `review` and `why` for the table of address words, and `about`, which four designs use already.
- **Other pages**: `/insights` and `/smart` in `pages.go` have to lead to their view. Settings needs `view=ai` with key, service and address, model, instructions, facts to remember, monthly limit and "AI off". Duplicates has to read `open`. Every page with an AI helper shows the same `Preview` before it sends; the drawer **send** should then become a shared part.
- **Widgets**, filed: [#222](https://github.com/monstercameron/GoWebFrameWidgets/issues/222) `Conversation`: let the page scroll, with the box above the keyboard; until then a taller box. [#223](https://github.com/monstercameron/GoWebFrameWidgets/issues/223) Stop only while busy, Enter on phones, a draft that was not accepted. [#224](https://github.com/monstercameron/GoWebFrameWidgets/issues/224) the author of a message for screen readers. [#225](https://github.com/monstercameron/GoWebFrameWidgets/issues/225) `ReviewQueue` for changes with before and after; until then `Rows` with `Tick`. **Werks**, open: [#197](https://github.com/monstercameron/GoWebFrameWerks/issues/197) Markdown; `stopgap.Markdown` until then.

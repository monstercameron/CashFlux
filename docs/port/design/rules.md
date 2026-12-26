# Rules

Baseline: [pages/rules.md](../pages/rules.md). Issues: #425 (page), #426 (phone).

## 1. Question and kind

**Does the app file my transactions by itself, and rightly?** A **register**. On an ordinary day a person comes from a transaction: "from now on, always like this". That has to be done in two presses. On a bad day something landed in the wrong place, and they want to see which rule did it and put it right, the past included.

Every week: a new rule, mostly from a transaction or a suggestion. A few times a year: order, merchant names, going over past transactions.

**The border with Studio.** A rule is about one transaction that comes in: what it says, how much, which account. It fills in that transaction's own details, and nothing else. A workflow in Studio is everything beyond: it starts on a day, a budget or a bill as well, checks a formula, and makes to-dos, messages and transfers. Rules run first. So this page has no formulas, schedules or messages. Studio keeps "set the category" and "add a tag" only for conditions a rule cannot express, and says "A rule does this" with a link to `/rules?open=new` otherwise. Regular transfers belong to Accounts, limits for alerts to Settings.

## 2. The answer

From `Page.Standing`: transactions of the last 12 months without transfers. "Covers" means that a rule chooses a category, whether or not somebody changed it later. Numbers in bold are `design.Figure`, tone `Plain`.

| State | Sentence |
| --- | --- |
| `Some` | Your rules cover **412** of the 460 transactions of the last 12 months. |
| … and some have no category | … **18** have no category yet. With the link "Show them" → `/transactions?category=none&from=…&to=…` |
| … and the rules could file some of them (`Fillable`) | … Your rules can file **6** of them now. With the link "File them" → `?open=past`, for who may edit |
| `Every` | Your rules cover every transaction of the last 12 months. |
| `Nothing` fits | None of your rules fits a transaction of the last 12 months. |
| `Waiting`, no transactions | Your rules are ready for the first transactions. |
| `NoRules`, with suggestions | You have no rules yet. **3** are ready, from how you file by hand. |
| `NoRules` | No answer; the empty view speaks. |
| Merchant names, some / none | **12** names on statements are shown the way you chose. / No answer. |

**The picture**, once a rule covers something: one bar of the same transactions, each counted once, from `Standing.Parts`: the five rules that cover most, the other rules together, what was filed without a rule, and what has neither a rule nor a category. Its title is the finding: “Uber” covers the most: 96 transactions. It is `design.SharesPicture`. A rule and its part light each other up, and "Open the rule" leads to it; the other parts lead nowhere. The last part is smaller than "have no category yet" in the answer when a rule fits a transaction that nobody has filed; so it has other words.

**Attention**, from `Page.Troubles`, worst first, three at most. The rest is a note in the rows.

| Trouble | Text and action |
| --- | --- |
| `CategoryGone`, `AccountGone`, `MemberGone` (`Bad`) | “Netflix” files into a category that is gone. **Choose another** → `?edit=<id>` |
| `Unreadable` (`Bad`) | “Rent” has a limit that cannot be read, so it never fits. **Put it right** → `?edit=<id>` |
| `Hidden` (`Watch`) | “Prime Video” never decides anything: “Prime” above it comes first. **Move it up** → `Move` |
| `Double` (`Watch`) | “Uber” is there twice. **Delete the second** → `Remove` |

## 3. Wireframes

```
PHONE, 360 px                          NEW RULE (from a transaction)          A RULE
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ Add rule                         ✕ │ │ Uber Eats                        ✕ │
│ Rules             [Add rule] More ▾│ │ When a transaction says            │ │ Goes to Eating out. It applies to  │
│ Your rules cover 412 of the 460    │ │ [Uber Eats                       ] │ │ 41 transactions of the last 12 …   │
│ transactions of the last 12        │ │ Part of the name is enough.        │ │ [Edit]  Use on past transactions   │
│ months. 18 have no category yet.   │ │ Only when                        ▸ │ │ More ▾                             │
│ Show them                          │ │ File it into                       │ │ Only when   Money goes out         │
│ ▌“Prime Video” never decides       │ │ [Eating out                     ▾] │ │ Then        Adds the tag takeaway  │
│ ▌anything: “Prime” above it comes  │ │ And also                         ▸ │ │ So far      57 transactions, last  │
│ ▌first.               [Move it up] │ │ Past transactions                  │ │             on 12 Dec              │
│ [ Rules │ Merchant names ]         │ │ ● Leave them as they are           │ │ Transactions  41                   │
│ [Search and filter]                │ │ ○ Fill in what is missing          │ │ Uber Eats                  −$23.40 │
│ Suggested for you  3               │ │ ○ Change them too                  │ │   12 Dec   Eating out              │
│ Trader Joe's           Add  Not now│ │ Fits 41 transactions of the last   │ │ Uber Eats London           −£18.00 │
│   24 of 25 went to Groceries.      │ │ 12 months, such as Uber Eats and   │ │   9 Dec    Travel                  │
│ Your rules  28                     │ │ Uber Eats London.                  │ │ Show 20 more                       │
│ The first rule that fits decides.  │ │ 12 past transactions could be      │ └────────────────────────────────────┘
│ Uber Eats               41 times  ⋯│ │ filled in too.                     │ MERCHANT NAMES
│   Goes to Eating out               │ │ It goes above “Uber”, which would  │ Shown the way you chose  12  Add a name
│   Only money going out             │ │ have come first.                   │ Blue Bottle      14 transactions  ⋯
│ Uber                    96 times  ⋯│ │              Cancel      [Add rule]│   On statements: SQ *BLUE BOTTLE
│   Goes to Getting around           │ └────────────────────────────────────┘ Dr. Weiss         3 transactions  ⋯
│ Home Transactions Add Budgets More │                                          On statements: WEISS PRAXIS 0091
└────────────────────────────────────┘

WIDE, from 56.25 rem
┌ rail ───┬──────────────────────────────────────────────────────────────────────────────────────────┐
│ …       │ Rules                                                             [Add rule]    More ▾   │
│ Rules   │ Your rules cover 412 of the 460 transactions of the last 12 months.                      │
│         │ [ Rules │ Merchant names ]                             [Search rules      ] [Filters]    │
│         │ Suggested for you  3  …                                                                  │
│         │ Your rules  28      The first rule that fits decides.                                    │
│         │ Uber Eats       Goes to Eating out    Only money going out             41 times      ⋯   │
└─────────┴──────────────────────────────────────────────────────────────────────────────────────────┘
```

One column at every width: the order of the rules is what the list says, so nothing stands beside it. **From 48 rem** the search field is on the page, below the tabs, and drawers come from the right.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`; `Main` "Add rule", `MainWhen`: `CanEdit`, view Rules, not empty. `MoreFn`: Change the order (from three rules), Go over past transactions (from one), Ask the assistant for rules → `/assistant?about=rules`, Workflows in Studio → `/studio`. `ViewOnly` | `CanEdit`, `Count` | `?open=new`, `?open=order`, `?open=past` |
| View, filter | `widgets.Tabs`: Rules, Merchant names (`?view=names`). `design.Filters`: Search, and Category with the categories rules file into. View names: search only | `Page.Categories`, `Matching` | |
| Suggestions | `design.Rows`, a list of its own, absent when there are none, with a filter, and for a view-only member. `Limit` three, and a button that says how many more. `Row.Href` opens the form filled in; `Row.Actions` Add, Not now | `Suggestions` | `Accept(key, kernel.NewID())`, `Dismiss(key)` |
| Rules | `design.Rows`, a list of its own, so that the counts stand at the edge, in the order they run, `Note` from two rules on | `Rules` | below |
| Title, facts | The text, else "Money coming in", "Money going out" or "Every transaction"; `Href` `?open=<id>`. Facts in this order: goes to; only when (exact name, direction, amounts, account, days, limits the form has no field for); adds the tags, renames to, for, counts as a payment to, marks as reviewed, left out of budgets and reports | `Row.Text`, `Does`, `Limits` | |
| Right edge, note | `Row.Reading` "41 times", at 0 "Never"; `Note` the trouble in a few words (`note.…`), without a button | `Decided`, `Trouble` | |
| Row menu ⋯ | Edit; Move to top, Move up, Move down (only without a filter, and only where it can go); Use on past transactions; Delete. The button of the fix stays in Attention and in the drawer | | `Move(id, Row.Top, Up or Down)`, `Remove` |
| A rule | `design.Drawer`, `design.Record`. `Answer` as drawn. `Main` Edit, or the action of its trouble; `Actions` Use on past transactions; `More` as in the row. `Sections`: `widgets.Descriptions` (Only when, Then, So far), and Transactions: `design.Rows` `Plain`, `Signed`, newest first, each → `/transactions?open=<id>`, with day and present category as facts; `Group.More` | `Rule(id, limit)` | |
| Form | `design.Drawer`, `design.Editor`; fields below | `Form(seed)` | `Add`, `Edit`. No Delete here: the drawer it goes back to has it |
| Order | `design.Drawer`, `widgets.SortableList` (0.17.0): `ItemsFn`, `MoveButtons`, `Card` with title and "Goes to". Each move saves by itself through `Command.Queue` | `Rules` | `Move` |
| Past transactions | `design.Drawer`, `design.Editor`: How far back (`ChoiceInput`: this year, the last 12 months, always), What to do (`ChoiceInput`: fill in, change), the transactions that change and the live lines. One rule: `?apply=<id>`; all of them: `?open=past` | `TryPast` | `FilePast` |
| Merchant names | `design.Rows`, one group, by name shown; `Group.Action` Add a name. Row: name shown, "On statements: …", number of transactions; ⋯ Edit, Remove | `Names(search)` | `RemoveName` |
| Name form | `design.Editor`: On statements (`PickInput`, `Free`, merchants seen; read-only words when editing), Show as (`TextInput`), live line. Under it, when there were any, `widgets.Descriptions` Earlier names with the day each ended | `Name(id)` | `SaveName`, `RemoveName` |

**The form.** The caret starts in the first field, or in the category when the text came with the address. Six questions, two of them folded:

1. *When a transaction says*: `PickInput`, `Free`; merchants seen, most frequent first. May stay empty when "Only when" has something.
2. `design.Fold` *Only when*: Direction (`ChoiceInput`: either way, going out, coming in), From and Up to (`AmountInput`), Currency (`ChoiceInput`, only in a household with several), Account (`PickInput`), First day and Last day (`DayInput`), Only this exact name (`SwitchInput`), and, only for a rule that has them, Also (`ListInput`): limits this form has no field for, in words; unticking one removes it.
3. *File it into*: `PickInput`, `Free`: categories by path, grouped into spending and income, the group that suits the direction first. A new name makes a category, in the same step.
4. `design.Fold` *And also*: Tags (`TextInput`, with commas), Rename to, For (`ChoiceInput`, from two members), Counts as a payment to (`PickInput`, accounts), Mark as reviewed, Leave out of budgets and reports (`SwitchInput`).
5. *Past transactions*: `ChoiceInput`. A new rule and an edit both start with "Leave them as they are": what is saved stays until a person decides otherwise (ADR 0002). When something could be filled in, a live line says so while this is chosen.
6. The trial: the exact transactions, four at first and a button that says how many more. While past ones are left as they are these are the ones the rule fits, with the category they are in; otherwise the ones that saving changes, with "From … to …" or "Into …", those that go to another category apart from those that only get a tag or another detail. The list says that it goes all the way back, because the rule itself is counted over 12 months. They come from the same pass that saves (`Trial.Fitting`, `PastTrial.List`).
7. The live lines (`EditorOpts.Says`), asked again 150 ms after the last change: how many it fits, with up to three names; what saving does to past transactions, or could do while they are left as they are; where the rule goes when another would come first.

**Fill in** sets a category, member or bill link where there is none and adds the tags. **Change** also replaces the category and the description, marks as reviewed and leaves out of reports. Both leave reviewed and split transactions alone. It is one step with the rule, so one Undo takes back both.

**Focus.** After Move it stays on the row's ⋯, after Delete it goes to the next row's. In the order drawer it stays on the button pressed. A closed drawer gives it back to what opened it.

## 5. States

- **Loading**: eight lines. **Failed**: `design.Load`; the names and the rules fail on their own.
- **Empty**: `EmptyOpts` with "Add rule"; with suggestions these stand in its place. Names: `EmptyOpts` with "Add a name". **Nothing matches**: says so, with "Clear filters".
- **View-only**: no suggestions, main button or ⋯. More has only Workflows in Studio. The drawer of a rule has only its sections.
- **Conflict**: `design.Editor`. A move carries no stamp: it names the rule it goes before. **Gone**: `design.Gone`. **Partial**: the live lines are left out while they cannot be worked out; saving still works. A limit in another currency is written in that currency.

## 6. What changed

| Before | Now |
| --- | --- |
| Percentage, four chips and a sentence | The sentence, over 12 months instead of all years; a rule for a shop that closed no longer looks busy |
| A form always open on the page, and a second one to edit | One form in a drawer, with the same fields for both |
| Three slots of field, operator and value | Questions with fields of the right kind. `widgets.RuleBuilder` is made for what Studio does and asks for field and operator each time. "Not equal", signed amounts, "is not this account" and a second text are kept and shown, no longer offered |
| Amounts in cents | Amounts with a currency (#562) |
| New rules last, so that a narrow one below a wide one never ran | A new rule goes right above the first one that would hide it, else to the end. Most people never need the order |
| "Also apply", "Apply to existing", "All past", "This year": four ways with different results | One choice in the form and one drawer (#564). The checkpoint goes: Undo covers it |
| Eight matches of a rule, and a bar against the busiest | All it applies to, in the drawer, each a link. One bar for the page instead of one in every row; the number stays |
| Suggestions that come back for ever | "Not now" hides one for 30 days, as in To-do |
| Smart+ scan with its switch | Moved to the assistant, which reads transactions and adds rules with the person's consent already |
| Merchant names changed in the row; removing asks | A tab and a form; removing offers Undo |
| Dragging in the list; "Back to the transaction" | The order drawer, and ⋯ for single steps; Back, since the form is an address |
| Bill links, tags, all a rule can do, a new category from the form, how often a rule worked in all | Kept |

## 7. Addresses and keys

`/rules` with `q`, `category=<id>`, `view=names`. Drawers: `open=<id>`, `open=new`, `edit=<id>`, `apply=<id>`, `open=order`, `open=past`; with `view=names`, `open=<id>` and `open=new` are about names. `open=new` takes `transaction=<id>`, or `text=` and `category=<id>`; in the view of names `text=`.

**From a transaction**: "Always file like this" → `/rules?open=new&transaction=<id>` → "Add rule". Text and category are filled in. A transaction names the rule that chose its category and links to `/rules?open=<id>`. The page Categories links to `/rules?category=<id>`. `n` opens the form of the view, `/` the search, arrows move between titles, Enter opens.

## 8. Copy

Keys start with `web.rules.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Rules<br>`add` Add rule<br>`view` View<br>`view.rules` Rules<br>`view.names` Merchant names<br>`more.order` Change the order<br>`more.past` Go over past transactions<br>`more.assistant` Ask the assistant for rules<br>`more.studio` Workflows in Studio<br>`list` Your rules<br>`list.note` The first rule that fits decides. |
| answer | `answer.some` Your rules cover {covered} of the {count} transaction of the last 12 months. / … {count} transactions …<br>`answer.every` Your rules cover every transaction of the last 12 months.<br>`answer.nothing` None of your rules fits a transaction of the last 12 months.<br>`answer.waiting` Your rules are ready for the first transactions.<br>`answer.none` You have no rules yet. {count} is ready, from how you file by hand. / … {count} are ready …<br>`answer.open` {count} has no category yet. / {count} have no category yet.<br>`answer.show` Show them<br>`answer.fillable` Your rules can file {count} of them now.<br>`answer.fill` File them<br>`answer.names` {count} name on statements is shown the way you chose. / {count} names on statements are shown the way you chose. |
| picture | `sources.most` “{rule}” covers the most: {count} transaction. / … {count} transactions.<br>`sources.others` {count} other rule / {count} other rules<br>`sources.hand` Filed without a rule<br>`sources.open` No rule and no category<br>`sources.show` Open the rule |
| troubles | `trouble.category` “{rule}” files into a category that is gone.<br>`trouble.account` “{rule}” names an account that is gone.<br>`trouble.member` “{rule}” is for someone who left.<br>`trouble.limit` “{rule}” has a limit that cannot be read, so it never fits.<br>`trouble.hidden` “{rule}” never decides anything: “{other}” above it comes first.<br>`trouble.double` “{rule}” is there twice.<br>`fix.choose` Choose another<br>`fix.limit` Put it right<br>`fix.up` Move it up<br>`fix.delete` Delete the second<br>`fix.look` Look at it<br>`note.category` Its category is gone<br>`note.account` Its account is gone<br>`note.member` It is for someone who left<br>`note.limit` A limit cannot be read, so it never fits<br>`note.hidden` “{other}” above it always comes first<br>`note.double` The same rule stands above it |
| titles, facts | `rule.in` Money coming in<br>`rule.out` Money going out<br>`rule.all` Every transaction<br>`does.category` Goes to {category}<br>`does.gone` Goes to a category that is gone<br>`gone` A category that is gone<br>`does.tags` Adds the tag {tags} / Adds the tags {tags}<br>`does.rename` Renames it to {name}<br>`does.member` For {name}<br>`does.pays` Counts as a payment to {account}<br>`does.reviewed` Marks it as reviewed<br>`does.leave` Left out of budgets and reports<br>`only.exact` Only this exact name<br>`only.in` Only money coming in<br>`only.out` Only money going out<br>`only.from` Only from {amount}<br>`only.to` Only up to {amount}<br>`only.between` Only {from} to {to}<br>`only.amount` Only {amount}<br>`only.account` Only in {account}<br>`only.since` Only since {day}<br>`only.until` Only until {day}<br>`only.days` Only {from} to {to}<br>`times` once / {count} times<br>`times.never` Never<br>`kept.text` Also says “{text}”<br>`kept.detail` The description says “{text}”<br>`kept.name` The merchant is “{text}”<br>`kept.unlike` Not exactly {amount}<br>`kept.above` Balance change above {amount}<br>`kept.below` Balance change below {amount}<br>`kept.other` Not in {account}<br>`kept.unknown` A limit that cannot be read |
| a rule, actions | `one.goes` Goes to {category}.<br>`one.other` It chooses no category.<br>`one.used` It applies to {count} transaction of the last 12 months. / … {count} transactions …<br>`one.unused` It applies to no transaction of the last 12 months.<br>`one.only` Only when<br>`one.then` Then<br>`one.so` So far<br>`one.total` {count} transaction, last on {day} / {count} transactions, last on {day}<br>`one.transactions` Transactions of the last 12 months<br>`one.more` Show 20 more<br>`one.noCategory` No category<br>`one.split` Split into several categories<br>`one.details` Details<br>`one.gone` Goes to a category that is gone.<br>`one.never` No transactions<br>`do.edit` Edit<br>`do.top` Move to top<br>`do.up` Move up<br>`do.down` Move down<br>`do.past` Use on past transactions<br>`do.delete` Delete |
| form | `form.add` Add rule<br>`form.edit` Edit rule<br>`form.save` Save rule<br>`form.text` When a transaction says<br>`form.textHelp` Part of the name is enough.<br>`form.only` Only when<br>`form.flow` Direction<br>`form.either` Either way<br>`form.out` Money going out<br>`form.in` Money coming in<br>`form.from` Amount from<br>`form.to` Amount up to<br>`form.currency` Currency<br>`form.account` Account<br>`form.first` First day<br>`form.last` Last day<br>`form.exact` Only this exact name<br>`form.kept` Also<br>`form.category` File it into<br>`form.categoryHelp` Type a new name to add a category.<br>`form.spending` Spending<br>`form.income` Income<br>`form.also` And also<br>`form.tags` Tags<br>`form.tagsHelp` Separate them with commas.<br>`form.rename` Rename it to<br>`form.member` For<br>`form.nobody` Leave as it is<br>`form.pays` Counts as a payment to<br>`form.reviewed` Mark as reviewed<br>`form.leave` Leave out of budgets and reports |
| past | `past` Past transactions<br>`past.leave` Leave them as they are<br>`past.fill` Fill in what is missing<br>`past.change` Change them too<br>`past.alone` What you have reviewed or split stays as it is.<br>`past.title` Use {rule} on past transactions<br>`past.all` Go over the past<br>`past.since` How far back<br>`past.year` This year<br>`past.12` The last 12 months<br>`past.always` All the way back<br>`past.do` What to do<br>`past.save` Change transactions |
| trial | `tried` The transactions<br>`tried.fits` What it fits<br>`tried.recent` In the last 12 months.<br>`tried.moved` Category changes<br>`tried.other` Only details change<br>`tried.always` All the way back, not only the last 12 months.<br>`tried.into` Into {category}<br>`tried.moves` From {from} to {to} |
| live lines | `try.fits` Fits {count} transaction of the last 12 months, such as {names}. / … {count} transactions …<br>`try.none` Fits no transaction of the last 12 months.<br>`try.could` {count} past transaction could be filled in too. / {count} past transactions could be filled in too.<br>`try.fill` Something is filled in on {count} past transaction. / … on {count} past transactions.<br>`try.change` Changes {count} past transaction. / Changes {count} past transactions.<br>`try.move` Moves {count} past transaction to another category. / Moves {count} past transactions … (when all of them do)<br>`try.replace` {count} of them goes to another category. / {count} of them go to another category.<br>`try.wide` They are in {count} categories now, so the rule may fit too much.<br>`try.nothing` No past transaction changes.<br>`try.above` It goes above “{rule}”, which would have come first. |
| suggestions, order | `suggest` Suggested for you<br>`suggest.why` {count} of {total} went to {category}.<br>`suggest.add` Add<br>`suggest.later` Not now<br>`order.title` Change the order<br>`order.text` The first rule that fits decides.<br>`order.handle` Move {rule}<br>`order.up` Move {rule} up<br>`order.down` Move {rule} down<br>`order.moved` {rule} is number {place} of {count} |
| names | `names.list` Shown the way you chose<br>`names.add` Add a name<br>`names.edit` Edit name<br>`names.save` Save name<br>`names.raw` On statements<br>`names.from` On statements: {name}<br>`names.show` Show as<br>`names.count` {count} transaction / {count} transactions<br>`names.try` Changes how {count} transaction is shown. / … {count} transactions are shown.<br>`names.old` Earlier names<br>`names.until` Until {day}<br>`names.remove` Remove |
| messages | `did.add` Rule added<br>`did.save` Rule saved<br>`did.delete` Rule deleted<br>`did.move` Order changed<br>`did.past` Past transactions changed<br>`did.later` Hidden for 30 days<br>`did.nameAdd` Name added<br>`did.name` Name saved<br>`did.nameRemove` Name removed |
| nothing there | `empty.title` Teach it once<br>`empty.text` A rule files transactions by what they say, such as everything from Netflix into Subscriptions. You can also start from a transaction, with “Always file like this”.<br>`names.emptyTitle` Give merchants names you know<br>`names.emptyText` Statements often say things like “SQ *BLUE BOTTLE 47”. Choose what you want to read instead. The original stays on the transaction.<br>`none.title` Nothing matches<br>`none.clear` Clear filters<br>`search` Search rules<br>`search.names` Search names<br>`filter.category` Category<br>`filter.any` Any category<br>`matches` Show {count} rule / Show {count} rules |

## 9. Missing

**9a. Shared parts.** `EditorOpts.Says func(ctx context.Context, draft T) ([]Sentence, error)`: what saving would do, in words under the fields. Asked again once the record rests, announced politely, left out when it fails. It comes to the shared kit, and Widgets 0.17.0, with `MoveButtons` in `SortableList`, to `go.mod`.

**9b. `internal/kernel/rules`**, most needed first. Every query also returns an `error`.

```go
Page(ctx context.Context, view View) Page // View{Search, CategoryID string}
Rule(ctx context.Context, id string, limit int) Details // Details{Row; Total int; Last time.Time; Transactions []Transaction; Count int}
Form(ctx context.Context, seed Seed) Form // Seed{RuleID, TransactionID, Text, CategoryID string}
Try(ctx context.Context, draft Draft) Trial; TryPast(ctx context.Context, past Past) PastTrial
Add(ctx context.Context, draft Draft) (kernel.Receipt, error); Edit(…); Remove(ctx, id string); Move(ctx, id, beforeID string)
FilePast(ctx context.Context, past Past) (kernel.Receipt, error)
Accept(ctx context.Context, key, id string) (kernel.Receipt, error); Dismiss(ctx context.Context, key string) (kernel.Receipt, error)
Names(ctx context.Context, search string) Names; Name(ctx context.Context, id string) NameDetails; TryName(ctx context.Context, name NameDraft) int
SaveName(ctx context.Context, name NameDraft) (kernel.Receipt, error); RemoveName(ctx context.Context, id string) (kernel.Receipt, error)

type Page struct { Today, Since time.Time; CanEdit bool; Standing Standing; Count, Matching int; Rules []Row; Troubles []Trouble; Suggestions []Suggestion; Categories []Choice }
type Standing struct { Case Case; Covered, Counted, Uncategorized, Ready, Fillable int; Parts []Part } // Part{Kind PartKind; RuleID, Text string; Category Choice; Rules, Count int}: PartRule, PartOthers, PartHand, PartOpen; they add up to Counted
type Row struct { ID, Text string; Stamp kernel.Stamp; Limits Limits; Does Does; Decided int; Trouble *Trouble; Up, Down, Top *string } // what to give to Move as beforeID, nil where it cannot go; "" is the end
type Limits struct { Exact bool; Flow Flow; From, To *money.Money; Account Choice; FirstDay, LastDay time.Time; Kept []Kept } // Kept{ID string; Kind KeptKind; Text string; Amount *money.Money}
type Does struct { Category, Member, Pays Choice; Tags []string; Rename string; Reviewed, LeaveOut bool } // Choice{ID, Name string; Gone bool}
type Trouble struct { Kind TroubleKind; RuleID, Rule, OtherID, Other string }
type Suggestion struct { Key, Text string; Category Choice; Agree, Seen int }
type Transaction struct { ID, Payee string; Day time.Time; Amount money.Money; Category Choice; Split bool }
type Draft struct { ID string; Stamp kernel.Stamp; Text, Currency, AccountID, Category, Rename, MemberID, PaysID string; Exact, Reviewed, LeaveOut bool
	Flow Flow; From, To *money.Money; FirstDay, LastDay time.Time; Kept, Tags []string; Past How } // Category: an id, or the name of a new one
type Past struct { RuleID string; Since Since; How How } // RuleID "": all rules. How: Leave, Fill, Change
type Trial struct { Fits int; Names []string; Fitting []Transaction; Above string; Past PastTrial }; type PastTrial struct { Changes, Replaced, Categories, Fillable int; List []Changed } // Changed{Transaction Transaction; Does Does} // Categories is 0 below three; Fillable also counts when How is Leave
type Form struct { Draft Draft; Merchants, Accounts, Members []Choice; Categories []CategoryChoice; Currencies []string; Kept []Kept }
```

- **One function decides** what the rules do with a transaction and which rule decided what; adding, importing, `Decided`, `Try` and `FilePast` all use it (#563). `Transactions` and `Documents` call it too, and get the id of the rule.
- **Decided:** each thing a rule does is decided by the first rule that fits and does that thing. Until now this was so for the category and the bill link only; tags, member and the rest came from the first rule of all. It applies to transactions filed from now on. Saved ones change only through `FilePast`, or through `Past` in a draft.
- `Hidden` and `Double` only when it is certain: the earlier rule fits at least the same transactions and does all the things the later one does. Limits: From and To include their amounts, so "over" and "under" move by one minor unit. `Text` starts at a word; a stored "contains" keeps its meaning until the text is changed. Limits without a currency get the household's.
- Categories with names of four letters or more also work as rules. `Covered` does not count them, and a transaction filed that way should say "Named like the category".
- `Move`, `SaveName` and `RemoveName` need `EditRecords`. Later, not now: a name for all numbers of one merchant ("SQ *BLUE BOTTLE 47" and "… 12"). Today each needs its own.

**9c. Other pages.** Transactions: "Always file like this", `category=none` with `from` and `to`, and a drawer for one merchant's name that calls `SaveName`. Assistant: `about=rules`. Studio: the border in section 1, and an address for workflows; `/workflows` leads there once its design names it. Recurring and the review add rules through `Add`.

**9d. Widgets and Werks**: #201, reordering without dragging, is in 0.17.0. The cards of the order drawer wrap unevenly (GoWebFrameWidgets#271); small icon buttons are 32 pixels wide under a finger (GoWebFrameWidgets#265). The bar at the top covers the search field when Tab reaches it (GoWebFrameWidgets#275).

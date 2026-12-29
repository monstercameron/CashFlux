# How the pages stay one app

Kept by the agent for taste (see [`AGENTS.md`](../../AGENTS.md), section "Audit rounds"). [`DESIGN_LANGUAGE.md`](./DESIGN_LANGUAGE.md) says how the
app looks, and [`DECISIONS.md`](./DECISIONS.md) what it does. This file says how one and the same thing is done on every page: its name, its place, its
order, its control and its sentence. Where they disagree, the other two win, and this file is corrected.

First look at all pages: 28 December 2026. **Guarded** means that a test over all pages fails when a page does it another way; most of these tests are
in `internal/webui/one_app_test.go`, where `differ` names the pages that still may. "Still differs" is the work of the round of that page.

## The page

**Order.** Title, scope (period, member), answer with its reason, warnings, picture, list. The answer comes first, for it is what one came for.
Still differs: in Debt, Loans and Cards have the member filter above the answer; in Notifications it stands below it.

**The answer** is one sentence in the answer face with its figure bold, and the reason in small quiet sentences below it. Links to the reason stand below:
"How this adds up", "6 things to check".

**One main button.** A page has one filled button, at the right of the title, and it does what people do there most often. Mostly that is "Add
transaction", "Add bill", "Add budget". On Accounts, Goals, Investments and Debt it is "Update balances", "Set aside", "Update prices" and "Pay".

**Adding on those four pages.** "Add account" stands beside the main button as the second one (`PageOpts.Second`; on a phone it comes first in the
menu), for whoever sets up CashFlux adds several one after the other. Still differs: Goals, Investments and Debt have it only in "More".

**One main button in a drawer**, the one that it ends in or that does the next step. A line of a list never has one when there are several lines.
Guarded: `design.Rows` takes it away (`quietlines.go`).

**"More" in a drawer** stands on the line of the last action, never alone on a line, at any width (`design.Record` sees to it).
An entry of the menu and the drawer that it opens have the same name: "Saved sign-in".

**The menu "More"** (three dots) has what people do less than once a week. First what adds, then what arranges, then the views, then downloads.
**A long menu**, from about eight entries, is divided by lines into groups of things that belong together, and "Delete" stands in the last one. Two lines
never meet, and none stands at an end.

**A person who can only look** reads "You can look at this page, but not change it." below the title, and sees no button that changes something.
A list with nothing in it says so to them ("There are no groups yet.") and does not ask them to add one.
Still differs: Notifications has no such line.

**An empty page** says what will be here and why that helps, with one main button that has the words of the page's "Add". No picture without data.

## Lists

**Search** is "Search <things>": "Search transactions", "Search to-dos". It stands above the list, with "Filters" beside it.
Guarded for "Find an account". Still differs: Activity "Search by name".

**Nothing found** is "No <thing> matches" with the button "Clear filters" where a page has filters. A page that has only a search says what was looked
for and clears that: "No account is called “x”" with "Clear search", since there is no filter that somebody could look for. Still differs: Rules says "Nothing matches", Categories "No category matches".

**What a picture's title says** is not said again beside it. When the title has the share of the part at rest, the line beside it has the name and the
amount (`ShowpieceOpts.TitleTells`). The share comes with every other part, and a screen reader and "Show the numbers" always have it.

**The filter for a member** is one choice, "Everyone" and then the names. Still differs: Goals also has "The household".

**A shortened list** ends in "Show 3 more", and then "Show fewer". The number says what the press brings. Guarded.

**Groups** have their name, their count or their sum. "Other" comes last, after everything that has a name, because it is what is left over.
The order of the kinds of accounts is in `accountkind.All`.

**A way to group** is offered when it gives at least two groups. "Bank" without a named bank gives one, so it is left out.
The ordinary way ("Kind" on Accounts) is there whenever another one is, also when it gives one group: it is the way back.
For Accounts the kernel says which ways there are (`accounts.Page.Ways`).

**A list to tick** is left out when nothing is in it, and one sentence says so. A screen reader finds no empty list.
Each line has a box, also before anything is ticked (`design.Ticks`), and a sentence says what to tick: "Tick what is on the statement."

**A row** opens its record with its title. What is done most often is one button on the row, and the rest is in the row's own menu.

**Time.** One control says which time a page is about, and it stands with the scope. A calendar on a page that has a month switch shows none of its own.
Still differs: Transactions and Budgets have arrows, Net worth a choice, Reports a menu, Investments and Planning a joined frame. Proposal for the owner.

## Records and forms

**A record** opens in a drawer at the right, on a phone from below, with an address of its own (`?open=`). It starts with a sentence in the answer face,
then warnings, buttons, facts, and what belongs to it. What the page asks or warns about a record stands in its drawer too, or an amount looks certain
there that is not.

**"Edit"** is a button beside the main one, or the main one where nothing is done more often. The drawer is called "Edit <thing>".
Guarded for "Edit details". Still differs: Bills calls the drawer only "Edit".

**A form that adds** ends in the words that opened it: "Add goal", and says "Goal added". **A form that changes** ends in "Save changes" and says
"Changes saved". `design.Editor` says the second by itself when `SaveLabel` is left out. A single value may name itself: "Save limit", "Limit saved".
Guarded. Still differs: Studio "Save tile"; Bills says "Added" for a new bill.
**A form that deletes** has the bin on its last button. Every other last button has the tick, also when the button that opened the form has a sign of its own.
Still differs: "Delete unused categories".
**A form that leads on** ends in "Next" with a pointer, not with the tick of a finished form (`EditorOpts.GoesOn`).

**After saving one is where one was.** A form that was opened from a record leads back to that record; one that was opened from the list leads back to
the list. "Cancel" does the same. Categories, Rules, Budgets, Goals and Investments lead back to the record, also when the form came from the list.
A page that leads back asks `design.WayBack`, so that Back shows the record once and as it was (Accounts does). Still differs: Household, To-do and Bills close to the page.

**What is rarely needed** is folded under "More choices", below the fields that everybody fills in. Guarded.

**What a choice changes elsewhere** stands right below the field of that choice, where it is read before saving. Still differs: "Part of" of a category.

**A record that was deleted** and still counts in past months says so there and offers nothing that changes it. Still differs: Budgets.

**After a change** a message says what happened, with "Undo", at the same place on every page. A change that cannot be taken back asks first and says so.

**Notices of the app itself** (saving, a new version) come with the next page and not while one is working, so that nothing moves under the finger.
Tested in `internal/webui/saving`.

## Words for the same thing

| What | How it is said | Not | Guarded |
|---|---|---|---|
| A sum and its parts | "How this adds up" | "Breakdown", "Details" | yes |
| A rule or a method | "How this is worked out" | "How is this calculated?" | yes |
| A payment past its day | "late", "was due Dec 3", "3 days late" | "overdue", "past due" | yes |
| An account below zero now | "overdrawn by $86" | "is $86 overdrawn" | yes |
| What one member owns and owes | "Owned" and "Debts" | "Owed" | no |
| An account that will be below zero | "gets down to $86 below zero" | | no |
| A budget past its limit | "$321.89 over"; without an amount "overspent" | "exceeded" | no |
| Too little for a goal | "$760 short a month" | "missing" | no |
| A balance somebody looked at | "confirmed", "needs confirming" | "checked", "up to date" | yes |
| Gone for good | "Delete goal", "Goal deleted" | "Remove" | yes |
| Taken out of a place, still there | "Remove from group" | "Delete" | yes |
| A bill paid with the usual amount | "Mark as paid": done at once | | no |
| A bill paid with other values | "Record payment": opens the form | | no |
| From one place to another | "Move money" | "Transfer funds" | no |
| Several currencies | "MXN and THB", "EUR, MXN and THB" | "MXN, THB" | yes |
| Money kept for a goal or a later bill | "set aside", in Spanish "apartado" | "put aside", "reservado" | no |
| A payment that CashFlux has | "added", "recorded" | "booked" | no |
| Everybody's | "Everyone's", straight apostrophe | "Everyone’s" | yes |

"Late" and "over" are said in words and in colour, never in colour alone.

Bills has "Already paid" beside "Mark as paid" in its menu.

**Accounts are said to "hold" money** only when they are money: cash, savings, cards. A house is worth something. With property or vehicles in it a sum
is "What you own comes to $300,000."

**A way that leads to a condition says the condition.** Whoever presses "Saved sign-in" and has to set a passcode first reads why.

## Amounts, dates and names

**Amounts** in a sentence leave out ".00"; amounts in a column have it, so that the points stand below each other. The same amount is the same on both
ends of a way.

**Days** are "Thursday" within the week, "Dec 19" within the year and "Jun 5, 2025" beyond it, by `design.Day`.
A day that begins a line has a capital: "Yesterday" (`design.DayStarts`). Still differs: the lists of most pages other than Accounts, Transactions and
Net worth write "yesterday" there. Within a sentence `design.DayAlone` stays.

**The percent sign** is said once, with the value: "Interest per year 24.99%". Only a field without another place for it has "(%)" in its name.
In Spanish an account below zero is "en descubierto".

**Names that people gave** go into a sentence with `design.Named` or `design.Word`, never with `i18n.Str`: a Hebrew or Arabic name would turn the
amount beside it around. Guarded for all pages. The exception is a text that is saved as a name again ("Copy of …").

**Transfers** are named by where the money went. Still differs: Home, Transactions on a desktop and Transactions on a phone each say it their own way.
Proposal for the owner.

## Signs, colours and frames

**One sign means one thing.** A page has the sign of its place in the menu, and a button has the sign of what it does. Transactions is a receipt; the
two arrows are only for money that moves. Tested in `design/actsigns_test.go`.

**Colours.** Green is good, amber wants a look, red is late or short. The main colour is for the main button and for what is chosen. Categories have
their own colours, which mean nothing else.

**With a contrast theme** every button has an edge. What reaches out by the space around its words does not do so there, or its edge is cut off. Tested
in `design/contrastedge_internal_test.go`.

**Facts in a drawer** are name and value on one line. Still differs: two components do it, `design.Facts` and `widgets.Descriptions` (Budgets,
Transactions, Files). They look nearly the same; new drawers use `design.Facts`.

## Ways between the pages

**A warning leads to its repair**, not to the top of a page: "Move money" opens the form with the budget and the amount already in it.

**The two ends have the same name and the same amount.** Checked on 28 December from Home to budgets, bills, goals, to-dos and transactions, and from
accounts to their transactions.

**Back leads to where one was**: the same address, the same place on the page, the same filters. Closing a drawer takes the place of its address (`design.CloseDrawer`).

**Search** finds pages, records and actions, with their kind at the right. When it finds nothing it offers "Look for these words in all transactions".

## How to use this file

1. Before you build a thing, look here how it is done, then use the shared part that is named.
2. Whoever changes a rule changes it for all pages in the same commit, or names the pages that still differ.
3. When a page is brought in line, take it out of "Still differs" here and out of `differ` in the guard.

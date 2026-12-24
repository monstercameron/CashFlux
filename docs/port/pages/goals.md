# Goals: what the page does today

Route `/goals`. Screens: `internal/screens/goals_*.go`, `roundups_card.go`. Logic: `internal/goals`, `goalview`, `goaltrajectory`, `goalinterest`, `goalcompare`, `goalhistory`, `fundtradeoff`, `waterfall`, `roundups`, `emergencyfund`, and `internal/appstate/goal_ops.go`, `payday_waterfall.go`. Nothing is in the kernel yet; `kernel/budgets` and `kernel/recurring` already write goals. Issue #326. Read from the code, not from a running app.

## What it is for

Goals of four kinds: an amount of money, a checklist of to-dos, a milestone (done or not) and a habit (check-ins). The page says how far each is, whether it will be reached in time and what it needs each month, and reserves money for it.

## Two kinds of money

- **Saved** (`CurrentAmount`): a number the person logs. It names no account.
- **Set aside** (`Allocations`): part of an account's balance, reserved for the goal. No transaction. The page says "earmarked", "reserved" and "set aside" for the same thing.
- **Covered** is both together (`goals/evaluation.go:84`). An account's **free** amount is its balance less what all goals reserve there, archived goals included (`goals/reservations.go:72`).

## What decides the figures

| Figure | Rule | Where |
| --- | --- | --- |
| Left to go | target less covered, never below 0 | `goals/evaluation.go:87-104` |
| Percent | covered of target, rounded down, 100 at most. Unknown when a rate is missing | `goals/evaluation.go:201` |
| Needed a month | left to go, divided by the months until the day, rounded up. This month counts; a further month counts if the target's day of the month is later than today's. At least one month. While paused, counted from the end of the pause | `goals/evaluation.go:180-199` |
| Finish month | payments needed less one, from today or from the end of the pause: the first payment is this month | `goals/goals.go:100-115` |
| Free cash a month | income less spending, average of the last months | `cashflow/monthly.go:59` |
| Fair share | free cash divided by the number of goals with a day that are not reached | `goals/health.go` |
| Verdict | needs at most its share: on track. At most all free cash: watch. More: at risk. No free cash: no verdict | `goals/health.go:48` |
| Badge, first that fits | past due; final stretch (90% or more); at risk; watch; due soon (within 60 days); on track | `goals_row.go`, `goals/evaluation.go:155` |
| Missed | the day is today or earlier, not reached, not paused | `goals/evaluation.go:149` |
| Workable day | today plus left to go divided by the fair share, 600 months at most | `goals/workable.go` |
| Habit streak | one check-in per period; a gap of up to 1.5 periods keeps it | `goals/` |

**Checked by tests** with fixed days: `goals/goals_test.go` and `goals_edge_test.go` (month's amount, finish, partial last month), `evaluation_test.go` (currencies, pause, missed), `funding_test.go`, `workable_test.go`, `goalview/*_test.go` (totals, sections, free amounts, several goals on one account), `goalcompare`, `goalhistory`, `goaltrajectory`, `goalinterest`, `roundups`, `waterfall`, `fundtradeoff`, `emergencyfund`. These are the expected results for the port, apart from the defects below.

| Example, on December 22, 2026 | Result |
| --- | --- |
| $400 by Mar 31, nothing put aside | 4 months, $100 a month |
| $600 by Jun 20, nothing put aside | 6 months, $100 a month |
| $3,000 at $1,000 a month | February 2027 |
| the same, paused until Mar 1 | May 2027 |
| $1,000, of which $330 is covered | 33%, $670 to go |
| $1,000 free a month, two goals with a day needing $100 and $800 | on track; watch |

## Which goals, in which order

"Viewing as" applies: shared goals and those of the member (`goalview.go:76-178`). Then: archived → **Achieved**; sinking fund → **Sinking funds**, also when its day has passed; missed → **Missed**; the rest **Active**. Active and missed: those with a day first, nearest first, then higher percent, then name. Funds and achieved by name.

Totals at the top add up active and missed goals in the household's currency, without funds and archived goals. Goals without a rate are left out and their currencies named.

## From top to bottom

1. **Round-up card** (`roundups_card.go`), when switched on and there is change in this period: "You've rounded up $6.37 this week. Add it to Japan trip?", how much sooner that makes it, **Add**, **Not now**.
2. **Goals at a glance** (`goals_tiles.go:40-159`), not shown without goals: headline ("4 of 5 goals need a plan", "All 5 goals are on track", "All 3 goals reached"), a badge, a bar of on track, watch and behind, needed a month in total, four figures (on track, needs a plan, funded with saved and set aside, percent), a note on funds and one on currencies left out.
3. **Toolbar** (`goals_tiles.go:169-259`): tabs **Goals** and **Earmarks**; **Compare**, **Round-ups**, **Add goal**; show all, needs a plan, on track, with counts; sort by most actionable (standard), closest, furthest, most steps, soonest deadline, name, priority. Nothing here is remembered or in the address.
4. **Payday card** (`goals_waterfall.go`), when income came in since the last one was handled (35 days back at most): income, an amount for each goal in funding order, what is short and what that costs ("lands about 2 months later"), goals left out and why (no account linked, linked to a debt, nothing free, no monthly amount), the rest. **Fund goals**, **Not now**. Each goal gets its monthly amount from its first linked account, as far as that is free.
5. **Warnings** when goals reserve more in an account than it holds.
6. **Next paycheck** (closed): the same plan for the largest income of the last 45 days.
7. **Funding order** (closed, with two goals or more): up and down. Order: the chosen one, then priority, then as stored.
8. **Lists**: Needs a plan (missed, at risk, watch), Sinking funds, Goals, goals that cannot be worked out, Achieved (folds, open at first). Choosing a sort gives one list.

**A card** (`goals_row.go`), short: name, badge, "Paused until", reason ("Needs $300/mo, more than your whole $210/mo of free cash"), covered of target (press to change the target), percent, bar in two tones, to go, needed a month, day. One button: **Set aside**, or **Archive** when reached, **Mark done**, **Reopen**, **Check in**. **What if I add more?** and **Details**.

**Details** add: photo; chips for priority, fund, streak, budgets, review; "Set aside $670 from Savings"; monthly plan and forecast with growth; amount over the target; when reached, a link to `/allocate`; linked accounts (`/transactions`, filtered); category of a fund; interest line; trajectory with 75%, 100% and 125% of the plan; a sentence by AI (SMART-G22); 12 months of contributions against the plan; notes; for a goal named like an emergency fund, "Set 3-month target" and "Set 6-month target"; a planner with a slider, 25% less and more, **Use this plan** and a link to `/budgets`; shares of the members when pledges exist; steps (three to-dos, **Add step**); round-up jar. Buttons: Set aside, Log saved, Edit, Mark reviewed, Undo last contribution, Archive. Menu: move the day to the workable one, pause or resume, archive or restore, reset to zero (asks), delete (asks).

**Earmarks tab** (`goals_earmarks.go`): cash in accounts, reserved, free; property and investments beside it; accounts with their goals; goals with **Remove** for each account; goals with nothing reserved; accounts with too much reserved; what could not be counted.

## Dialogs

- **Add** (`goaladdform.go`): eight templates (Emergency fund, Vacation, New car and Car repairs fund as sinking funds; Wedding in 18 months, New baby 9, Home down payment 36, Moving 6), copy an existing goal, a line that reads "Japan trip 3000 by June", kind, name, target, day, a preview "About $300/mo". Behind "more": saved so far, owner, linked account (cash accounts only), sinking fund, category, own fields.
- **Edit** (`goals_edit_form.go`): also priority, monthly amount, expected yearly return, review reminder (off, daily to yearly), notes, photo, several linked accounts and budgets. Not: sinking fund, category, own fields.
- **Log saved**: amount, "Finish it", and "Also debit …" for linked cash accounts. Says when 25, 50, 75 or 100% is passed.
- **Set aside** (`goals_allocate_form.go`): an amount for each account with what is free, split evenly or by balance, uncheck all, coverage before saving. Held assets have to be ticked. More than is free is refused.
- **Pause** (`goals_pause_form.go`): 1 to 12 months, "moves the finish from Jun 2027 to Sep 2027". Opening the page ends elapsed pauses and adds a to-do (`goals_widget.go:39-46`).
- **Compare** (`goals_compare.go`): two goals with an amount, side by side: target, covered, to go, a month, finish, day, priority, a sentence on which is sooner and which costs more, who is left out and why. With a monthly plan on both, in one currency: both finish months for either order.
- **Round-ups**: on or off, goal, weekly or monthly, accounts (none ticked means all). Off at first. Each purchase is rounded up to the next 100 cents; refunded ones do not count.

## Commands and rules

Contribute (one entry in the history, 50 kept, older ones as monthly totals for 240 months); undo the last; set aside; retarget; mark done; check in; review; pause; archive; reset; delete. With a category, a purchase there is taken out of a fund (`appstate.go:2880`), and once a month, when the app starts, a fund is credited its monthly amount (`appstate.go:2260`). Members who may only look are refused. Undo is offered after editing, deleting, resetting and logging, not after archiving, pausing, reviewing or changing the plan.

## States

- **Empty**: "No goals yet.", **Add your first goal**, suggestions from the smart engine. Filter without result: "No goals match this status filter.", **Show all goals**.
- **A rate is missing**: the card says "Coverage unavailable" with the currencies, and the goal is in no total.
- **Only looking**: everything can be read.

## Addresses, keys, memory

No parameters: links from Home, Budgets, Allocate, Reports, search and suggestions lead to the top of the page. No shortcuts. Saved: round-up settings (`cashflux:goals:roundupconfig`), the last period asked (`cashflux:goals:rounduprompt`), the last payday handled (`gl1.waterfall.lastHandled`).

Stored but not reachable: pledges of members cannot be entered, and a contribution never says who made it.

## Defects

| Issue | What is wrong |
| --- | --- |
| [#584](https://github.com/monstercameron/CashFlux/issues/584) | Home says that money set aside for goals can be spent |
| [#585](https://github.com/monstercameron/CashFlux/issues/585) | sinking funds are credited every month without any money |
| [#586](https://github.com/monstercameron/CashFlux/issues/586) | "Also debit" takes money out of an account and puts it nowhere |
| [#587](https://github.com/monstercameron/CashFlux/issues/587) | the same money counts as saved and as set aside |
| [#588](https://github.com/monstercameron/CashFlux/issues/588) | the payday plan mixes currencies, fills full goals and can stop half way |
| [#589](https://github.com/monstercameron/CashFlux/issues/589) | round-ups mix currencies, lose what does not fit and leave no entry |
| [#590](https://github.com/monstercameron/CashFlux/issues/590) | goals nobody could judge count as on track; some that fit count as "watch" |
| [#591](https://github.com/monstercameron/CashFlux/issues/591) | several finish dates and monthly amounts for one goal |
| [#592](https://github.com/monstercameron/CashFlux/issues/592) | forms drop input; reached or changed goals keep money reserved |
| [#582](https://github.com/monstercameron/CashFlux/issues/582), [#504](https://github.com/monstercameron/CashFlux/issues/504) | funds and transactions get out of step |
| [#566](https://github.com/monstercameron/CashFlux/issues/566), [#570](https://github.com/monstercameron/CashFlux/issues/570) | what Allocate gives to goals |

Confusing, for the new page: a card shows up to 30 facts and three ways to put money aside; four words for one thing; the same warning in the headline, badge, reason and section; the first linked account decides the payday plan and nothing says so; a goal whose day is today is already "past due".

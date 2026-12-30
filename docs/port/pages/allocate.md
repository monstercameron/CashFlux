# Allocate: what the page does today

Route `/allocate`, name "Allocate", line below it "Where to put your money next". Issue #338. Read from the code, not from a running app.

Screens: `internal/screens/allocate*.go`, `standing_panel.go`, dialog `internal/app/allocprofilehost.go`. Logic: `internal/allocateview/prepare.go`, `internal/allocate`, `internal/marginal`, `internal/standing`, `ApplyAllocation` in `internal/appstate/appstate.go:3826`. Not in the kernel yet.

## What it is for

A person types an amount. The page ranks the places it could go to (accounts, debts, goals), splits the amount, says why, and records the result. No money moves and no transaction is made.

## Which places are offered (`prepare.go:76-190`)

"Viewing as" applies: places of the member and shared ones.

| Place | Offered when | Return | Stability | Access | Debt | Goal |
| --- | --- | --- | --- | --- | --- | --- |
| Debt | has an interest rate above 0. The balance does not matter | its rate | 100 | 0 | 1 | 0 |
| Account | an asset that is not locked today | "expected return" of the account, not APY | as typed on the account, 0 to 100 | as typed | 0 | 0 |
| Goal | not archived, saved less than the target. Money set aside is not counted | 0 | 80 | 60 | 0 | percent saved |

Archived accounts are never offered. A place with the score 0 is not shown, and a note says why ("Some accounts are hidden because they have no return, stability, or liquidity set…").

## The score and the order (`internal/allocate/allocate.go:75-107`)

- Each criterion becomes 0 to 1. Return: rate divided by 15%, 1 at most. The others: divided by 100.
- Score: average of the five, weighted. Highest first. Equal scores keep the order accounts, then goals, each as stored.
- Weights (`allocate.go:82`): return, stability, access, debt, goal.

| Profile | Weights |
| --- | --- |
| Balanced (standard) | 1, 1, 1, 1, 1 |
| Maximize returns | 3, 1, 1, 1, 0 |
| Safety & access | 1, 3, 2, 1, 0 |
| Pay down debt | 1, 1, 1, 4, 0 |
| Finish goals | 1, 1, 1, 1, 4 |
| Saved profiles | as stored |

## The split

1. Amount less the emergency buffer, never below 0, is what can be shared out. If the buffer is empty, the cash floor of "What I'll remember" is used as the buffer (`prepare.go:158`).
2. **Weighted** (standard): in proportion to the scores, fractions of a cent cut off. Evenly if all scores are 0. A share above the cap is cut to the cap; the rest is not given to others.
3. **Fill to target**: goals first, in the order of the list, each up to what it lacks (or the cap). The rest as in "Weighted" over all places, goals included.
4. "Held back" is the amount less all shares: buffer, caps and lost cents.

## Reference figures

Worked out with a script that follows the rules above, not by the app. In order: Savings (4%, stability 95, access 90), Index fund (8%, 45, 70), Card (22.9%), Goal (40% saved, $600 missing). Amount $1,000.

| Profile | Scores | Weighted | Buffer $100, cap $300 |
| --- | --- | --- | --- |
| Balanced | Card 60, Savings 42, Goal 36, Fund 34 | $348.83, $246.12, $209.30, $195.73, kept $0.02 | $300.00, $221.51, $188.37, $176.16, kept $113.96 |
| Maximize returns | Card 83, Fund 46, Savings 44, Goal 23 | $423.72, $233.05, $224.57, $118.64, kept $0.02 | $300.00, $209.74, $202.11, $106.77, kept $181.38 |
| Safety & access | Card 71, Savings 70, Goal 51, Fund 47 | $297.61, $292.65, $214.28, $195.43, kept $0.03 | $267.85, $263.39, $192.85, $175.89, kept $100.02 |
| Pay down debt | Card 86, Savings 30, Fund 24, Goal 20 | $535.71, $188.98, $150.29, $125.00, kept $0.02 | $300.00, $170.08, $135.26, $112.50, kept $282.16 |
| Finish goals | Card 38, Goal 38, Savings 26, Fund 21 | $306.12, $306.12, $215.98, $171.76, kept $0.02 | $275.51, $275.51, $194.38, $154.59, kept $100.01 |

Balanced breakdown (return, stability, access, debt, goal): Savings 27, 95, 90, 0, 0. Fund 53, 45, 70, 0, 0. Card 100, 100, 0, 100, 0. Goal 0, 80, 60, 0, 40.
Fill to target, Balanced: Card $139.53, Savings $98.44, **Goal $683.72 although $600 is missing**, Fund $78.29, kept $0.02.

`allocate_test.go`, `prepare_test.go`, `actions_test.go`, `income_test.go` and `marginal_test.go` test single rules. The figures above are in no test; that belongs to the kernel issue #339, because steps 1 and 2 run nothing.

## From top to bottom (`allocate.go:418-476`)

1. **Amount to put to work** (`allocate_tiles.go:84`): the amount, in the household's currency. While it is empty: "You earned $2,150 this month. Put it to work…" with **Allocate $2,150** and **Not now**. That is all income of the calendar month, also with a later day, whatever was spent or shared out already (`allocate.go:195-200`). If it cannot be worked out: "This month's income is unavailable, so it can't be used to prefill an amount." Then "Kept back: $113.96 (buffer plus anything caps or rounding left over)." Three figures: Allocatable, Held back, Destinations.
2. **Allocation profile** (`allocate_tiles.go:162`): profile, mode, buffer and cap, if set. If the buffer comes from the cash floor: "Holding back $15,000 because you asked me to keep that much cash." **Adjust strategy**, **Plan metrics**, link **Accounts**.
3. **Where to put it** (`allocate_tiles.go:249`, `allocate_rows.go:33`): per place the rank, name ("Pay down Visa", "Goal · Trip"), amount, score "60/100", a bar, chips for return (with "22.9% APR saved" or "4.0% expected"), stability and access, tags "Pays debt" and "Goal 40%". Menu: **View account**, **View goal** or **View debt** (to the top of that page) and **Exclude**. Below: the excluded ones with **Restore**.
4. **What another dollar earns** (`allocate_view.go:123`): what the whole amount would earn or save in a year at each place, highest first: "$76.00 a year", "no interest either way", "only $200.00 of it fits here". A sentence on the distance between the first two; below $10 a year "this is not a decision worth agonising over". Excluded places and debts without a rate are listed too.
5. **Why this order?** (`allocate_tiles.go:295`): "Pay down Visa ranks first: paying it down is a guaranteed effective return under the Balanced profile." **Explain with AI** sends the names and scores of the first five places and the profile to the provider. Without a key: "Add your OpenAI key in Settings to get an explanation." and **Open settings**.
6. **What I'll remember** (`standing_panel.go:49`): "Keep at least this much cash" with Save (empty removes it) and "Never suggest drawing from…" an account with **Remember this**. Below, each with **Forget this**. "What to do next" uses them too (`next_actions.go`).
7. **Apply this allocation**, only with an amount: "This will update goal balances and record earmarks. No cash moves." **Apply allocation** shows the list ("Goal · Trip → add $209.30", "Debt paydown · … → …", "Earmark · … → …") with **Confirm** and **Cancel**. Then a sentence and **Undo**.
8. **Allocate metrics**, when switched on: the formula builder with the `alloc_*` figures.

**Dialog "Allocation strategy"** (`allocate_profile_modal.go:34`): mode, profile, buffer, cap, five weights (steps of 0.5, from 0), a name with **Save profile** ("Enter a profile name."), **Delete profile** (asks first), **Done**.

## What applying does (`appstate.go:3851-3932`)

- First a restore point is saved, then all or nothing.
- Goal: "saved" goes up, to the target at most; the rest is reported as "kept back (goals already complete)". No entry in the goal's contributions.
- Account or debt: a record "earmark" with place, amount and day. No page shows these. The assistant and the data export read them, and an account that has one keeps its currency.
- **Undo** loads the whole data set as it was before.

## States

- **No places**: "No ranked destinations yet — add an account, debt, or goal, and set its return / stability / liquidity so it can be scored."
- **Amount is wrong or negative**: "Enter valid nonnegative amounts to preview this allocation." **Data cannot be read**: "Allocation data is unavailable. Reload the page and try again."
- **A rate is missing**: nothing says so.
- **Only looking**: no difference on this page.

## Addresses, keys, memory

- No parameters and no shortcuts. Links here from Accounts (idle cash), Budgets, closing a month, Debt, Goals, the annual report, suggestions; it can be the start page.
- Remembered with the data: amount, buffer, cap, profile, mode (`cashflux:allocate:config`), cash floor and protected accounts (`cashflux:standing-instructions`), saved profiles. Not remembered: excluded places, changed weights, "Not now".
- Formula figures `alloc_amount`, `alloc_reserve`, `alloc_max_per`, `alloc_allocatable`, `alloc_reserved_pct`, `alloc_destination_count` (`AllocVarNames` in `internal/engineenv`).
- Suggestions of the smart engine (`smartengine/allocate.go`): a profile that fits, a buffer (monthly spending times months), and how soon the monthly surplus would clear the debts.

## Defects

| Issue | What is wrong |
| --- | --- |
| [#566](https://github.com/monstercameron/CashFlux/issues/566) | a goal in another currency gets the wrong amount |
| [#567](https://github.com/monstercameron/CashFlux/issues/567) | the cash floor is taken off the amount instead of being compared with the cash; protected accounts are ignored; the floor stays as a buffer after it was removed |
| [#568](https://github.com/monstercameron/CashFlux/issues/568) | debts and goals get more than they need, paid-off debts are offered, capped money and cents are left over |
| [#569](https://github.com/monstercameron/CashFlux/issues/569) | all rates from 15% up are equal; the yield (APY) of savings is ignored |
| [#570](https://github.com/monstercameron/CashFlux/issues/570) | what was shared out is not set aside, not shown, and offered again |
| [#572](https://github.com/monstercameron/CashFlux/issues/572) | Undo takes back everything else that changed since |

Confusing, for the new page: two orders on one page, by score and by dollars a year, which can contradict each other; three words for keeping money back (buffer, held back, cash floor); stability and access are numbers nobody can explain; a wrong cash floor is ignored without a word; places excluded today are back tomorrow; `alloc_destination_count` counts reached goals and locked accounts.

# Page rounds: order and state

One page at a time, until nothing is left on it. How a round runs is in [`AGENTS.md`](../../AGENTS.md), section "Audit rounds". The pages that
others take their numbers from come first, so that a closed page is seldom opened again. Accounts, Transactions, Budgets and
Categories matter most to the owner and come before all others (28 December 2026). The menu, the search and the bar at the top
are looked at with every page.

States: waiting, open (with the number of the pass), closed (with the commit whose checks are all green).

| # | Page | Address | State |
|---|---|---|---|
| 1 | Accounts | `/accounts` | nothing open; the final checks on GitHub run together with those of Transactions (29 December 2026) |
| 2 | Transactions | `/transactions` | nothing open after 4 passes (48, 41, 14 and 6 faults); the final checks on GitHub run (29 December 2026) |
| 3 | Budgets | `/budgets` | open, pass 2; last repairs of pass 1 run: yearly bills, removed bills and budgets (29 December 2026) |
| 4 | Categories | `/categories` | open, pass 1, only looking until Budgets is repaired (29 December 2026) |
| 5 | Bills | `/recurring` | waiting |
| 6 | Debt payoff, Loans and Credit | `/debt` | waiting |
| 7 | Goals | `/goals` | waiting |
| 8 | Allocate | `/allocate` | waiting |
| 9 | Planning | `/planning` | waiting |
| 10 | Home | `/` | waiting |
| 11 | Imports | `/documents` | waiting |
| 12 | Duplicates | `/duplicates` | waiting |
| 13 | Rules | `/rules` | waiting |
| 14 | Investments | `/investments` | waiting |
| 15 | Net worth | `/networth` | waiting |
| 16 | Reports and Taxes | `/reports` | waiting |
| 17 | Health | `/health` | waiting |
| 18 | Fix my finances | `/plan` | waiting |
| 19 | Household | `/household` | waiting |
| 20 | Settings, with sync, backup and lock | `/settings` | waiting |
| 21 | Setup | `/setup` | waiting |
| 22 | Activity | `/activity` | waiting |
| 23 | Notifications | `/notifications` | waiting |
| 24 | To-do | `/todo` | waiting |
| 25 | Events | `/events` | waiting |
| 26 | Studio, with workflows | `/studio` | waiting |
| 27 | Assistant and Insights | `/assistant` | waiting |
| 28 | Files | `/artifacts` | waiting |
| 29 | Plans | `/plans` | waiting |
| 30 | Admin | `/admin` | waiting |
| 31 | Help | `/help` | waiting |
| 32 | About | `/about` | waiting |

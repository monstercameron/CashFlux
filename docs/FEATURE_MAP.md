# CashFlux v2 — Feature Map

Accurate map of all **36 page packages** under [`internal/webui/pages/`](../internal/webui/pages) — **33 registered routes** in [`internal/webui/pages.go`](../internal/webui/pages.go), **2 embedded sub-views** (`credit` and `loans`, mounted inside `/debt`), and **1 dev-only specimen** (`specimen`). Navigation groups and order match [`internal/apppages/apppages.go`](../internal/apppages/apppages.go) and [`internal/webui/shell/nav.go`](../internal/webui/shell/nav.go).

All pages are built with **GoWebFrameWerks** and **GoWebFrameWidgets** and read/write solely through typed APIs in `internal/kernel/<area>`.

---

## 1. Navigation groups (menu order)

### Every day (`daily`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/` | Home | `pages/dashboard` | `kernel/dashboard` | Opening answer, attention nudges, cash position, and customizable tile board (add/move/resize/hide tiles, custom tiles from Studio, quick setup & sample household entry). |
| `/transactions` | Transactions | `pages/transactions` | `kernel/transactions` | Global ledger: income, expenses, paired & cross-currency transfers, split transactions, filters & saved views, bulk edits, calendar view, receipt attachments, and Review inbox. |
| `/accounts` | Accounts | `pages/accounts` | `kernel/accounts` | Assets, liabilities, investments, and property; multi-currency balances; statement reconciliation; balance update history; stale checks; transfers; archive/restore. |
| `/recurring` | Bills & recurring | `pages/recurring` | `kernel/recurring` | Scheduled bills, income, and auto-detected subscriptions; due calendar, price-change tracking, upcoming cash check, mark-paid & skip actions. |
| `/todo` | To-do | `pages/todo` | `kernel/tasks` | Budgeting task list with list, board, and calendar views; subtasks, checklists, recurrence, priority, entity links, bulk actions, and smart suggestions. |
| `/household` | Household | `pages/household` | `kernel/household` | Members, roles (including view-only `Can look` members), PIN switching, shared-expense splitting, running balances, and per-person cost summaries. |

### Plan (`plan`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/budgets` | Budgets | `pages/budgets` | `kernel/budgets` | Four budgeting methods (**Plan everything**, **One amount**, **Limit**, **Envelope**), carry-over, spread bills with history & landings, move-money rebalancing, savings targets, and 12-month Year Planner. |
| `/goals` | Goals | `pages/goals` | `kernel/goals` | Savings and debt-payoff goals, linked-account earmarks, goal photos, round-ups, monthly-needed pace, and what-if calculators. |
| `/allocate` | Allocate | `pages/allocate` | `kernel/allocation` | Ranks where to put new money next using configurable weights (returns, stability, liquidity, debt, goals), trials, reserve floor, and apply-with-undo. |
| `/debt` | Debt | `pages/debt` (+ `credit`, `loans`) | `kernel/debt`, `kernel/credit`, `kernel/loans` | Combined debt workspace with **Plan** (avalanche/snowball payoff order, extra-payment slider, consolidation comparison), **Loans** (amortization, rate changes, extra-payment simulator), and **Cards** (utilization, 30% target, payment detection). |
| `/plan` | Fix my finances | `pages/fixplan` | `kernel/fixplan` | Prioritized recovery & improvement steps backed by live household evidence and progress tracking. |
| `/planning` | Planning | `pages/planning` | `kernel/planning` | Cash runway, can-I-afford-it purchase checker, saved what-if plans, year projection, and retirement projections. |
| `/events` | Events | `pages/events` | `kernel/events` | One-time and seasonal financial events (reference kernel area & page). |

### Understand (`understand`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/reports` | Reports | `pages/reports` | `kernel/reports` | Cash flow, savings rate, category/payee/member breakdowns, money flow diagram, tax summary & CSV/printable paper exports, saved report filters. |
| `/networth` | Net worth | `pages/networth` | `kernel/networth` | Assets vs. liabilities trend over time, change drivers, milestones, and per-account breakdown. |
| `/investments` | Investments | `pages/investments` | `kernel/investments` | Portfolio holdings, trades, fees, cost basis, gains/losses, price history, asset-class mix, multi-currency conversion, and holding imports. |
| `/health` | Health | `pages/health` | `kernel/health` | Financial health score dial, per-factor breakdown with evidence, and stress-test shocks. |
| `/assistant` | Assistant | `pages/assistant` | `kernel/assistant` | Client-side BYO-key AI chat with tool review, insights highlights, automations management, and explain-why drill-downs. |

### Your pages (`own`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/p/{slug}` | Your page | `pages/custom` | `kernel/pages` | User-created custom pages rendered as configurable tile grids backed by Studio widgets, formulas, and datasets. |

### Organize (`organize`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/documents` | Imports | `pages/documents` | `kernel/documents` | CSV, statement text, OFX, and vision/AI receipt import with column mapping, duplicate detection, split drafts, category suggestions, and import history. |
| `/categories` | Categories | `pages/categories` | `kernel/categories` | Hierarchical income/expense category tree with icons, colors, merge & reparent impact previews, and reassign-on-delete. |
| `/rules` | Rules | `pages/rules` | `kernel/rules` | Ordered auto-categorization and tagging rules with live match previews, shadow warnings, and apply-to-existing history pass. |
| `/artifacts` | Files | `pages/artifacts` | `kernel/artifacts` | Local receipt images and imported CSV datasets with storage-usage meter, rename, preview, and reference checks before delete. |
| `/activity` | Activity | `pages/activity` | `kernel/activity` | Audit/change timeline across records with filtering, inspection drawers, and Undo support. |

### Settings & help (`setup`)

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/studio` | Studio | `pages/studio` | `kernel/studio` | Custom **Tiles** builder, **Figures** (sandboxed formula metrics), **Pages** manager, and **Workflows** (trigger → condition → action automations with run history). |
| `/settings` | Settings | `pages/settings` | `kernel/settings` | Currencies & FX rates, Calendar & dates, Own fields, Look (theme, accent, font, text size, Light/Dark/High contrast, English/Spanish, menu visibility, single-key shortcuts), Alerts, AI providers, Backup & files (`.cfbak`, JSON, SQLite, CSV, integrity check, device copies), **Sync** (blind end-to-end encrypted sync, devices, recovery codes), Lock & sign-ins, Workspaces, and **Start over or erase**. |
| `/help` | Help | `pages/help` | `kernel/help` | Setup checklist, searchable help topics, keyboard shortcut guide, and answers. |
| `/about` | About | `pages/about` | — | App identity, local-first privacy & sync disclosure, AI key handling, license, and links. |

---

## 2. Off-rail routes

Registered in [`internal/webui/pages.go`](../internal/webui/pages.go) and reachable from search, banners, or parent pages:

| Path | Label | Page package | Kernel area | What it does |
|---|---|---|---|---|
| `/duplicates` | Duplicates | `pages/duplicates` | `kernel/duplicates` | Side-by-side review and merge/delete of likely duplicate transactions. |
| `/notifications` | Notifications | `pages/notifications` | `kernel/notifications` | Reminder feed, snooze/dismiss, notification history, and milestone wins. |
| `/setup` | Set up CashFlux | `pages/setup` | `kernel/setup` | Guided first-run setup (currency, accounts, categories, recurring bills, household members). |
| `/plans` | Plans | `pages/plans` | `kernel/settings` | Local/free vs. optional hosted plan overview. |
| `/admin` | Server admin | `pages/admin` | `kernel/admin` | Operator console for self-hosted `cmd/cashflux-server` deployments (users, waiting access requests, overview metrics). |

---

## 3. Embedded sub-views & dev-only package

These 3 directories under `internal/webui/pages/` do not register standalone routes in `pages.go`:

| Package | Mounted at | Purpose |
|---|---|---|
| `pages/credit` | `/debt?view=credit` | Credit-card utilization view embedded in Debt (`kernel/credit`). |
| `pages/loans` | `/debt?view=loans` | Loan amortization and extra-payment view embedded in Debt (`kernel/loans`). |
| `pages/specimen` | Dev/test only | Design-system component specimen (not mounted in production navigation). |

---

## 4. Legacy & spoken redirects

[`internal/webui/pages.go`](../internal/webui/pages.go) redirects older v1 URLs and alternate spoken names to their v2 destinations (`301` safe local redirects):

- **Settings sub-views:** `/appearance` → `/settings?view=appearance`, `/fields` → `/settings?view=fields`, `/sync` → `/settings?view=cloud`, `/settings/ai` → `/settings?view=ai`, `/settings/alerts` → `/settings?view=alerts`, `/settings/data` → `/settings?view=data`, `/settings/advanced` → `/settings?view=vault`, `/settings/prefs` → `/settings?view=calendar`, `/settings/household` → `/settings?view=currencies`.
- **Consolidated hubs:** `/bills` → `/recurring`, `/subscriptions` → `/recurring?view=all&kind=subscription`, `/credit` & `/cards` → `/debt?view=credit`, `/loans` → `/debt?view=loans`, `/payoff` → `/debt`, `/members` → `/household`, `/split` → `/household?view=split`, `/insights` → `/assistant?view=insights`, `/smart` → `/assistant?view=automations`, `/customize` → `/studio?view=figures`, `/workflows` → `/studio?view=workflows`, `/widget-builder` → `/studio`, `/widget-manager` → `/?open=tiles`, `/privacy` → `/about`.
- **Spoken aliases:** `/home` → `/`, `/to-do` → `/todo`, `/bills-recurring` → `/recurring`, `/fix-my-finances` → `/plan`, `/net-worth` → `/networth`, `/imports` → `/documents`, `/files` → `/artifacts`, `/set-up` → `/setup`, `/server-admin` → `/admin`.

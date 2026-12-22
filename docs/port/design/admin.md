# Server admin

Baseline: [pages/admin.md](../pages/admin.md). Issues: #459 (page), #460 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `admin`, not moved yet (#457).

## 1. Question and kind

**Is my server in order, and is anybody waiting for me?** Kind: **settings**, with parts one below the other; three parts need no index.

On an ordinary day a sentence answers it. On a bad day a person says "it does not let me in" or "it does not sync", and the operator looks for that person, sees one word (suspended, never synced, payment late), and goes to the console to act.

**Can the page go?** No, but it stays small. It is for looking, with the sign-in the app already has. The console at `/console/` is for doing.

| | This page | The console |
|---|---|---|
| Looks at | who is waiting, the figures, the users | the same, one user in detail, the audit log |
| Changes | nothing | everything |
| Signs in with | the app's connection to the server | an owner's username and password |

So the page has no commands. An app that every member of a household uses should not carry a second set of buttons for running a server. The page says "users" like the console: "member" means the household and "account" means the bank.

## 2. The answer

From `Overview`. Counts have thousands separators.

| State | Sentences |
|---|---|
| Nobody waits | Nobody is waiting for access. Your server has **42 users**. |
| Somebody waits | **2 devices** are waiting for access. Your server has **42 users**. |
| No users yet | Nobody is waiting for access. Your server has no users yet. (No list of users then.) |
| `Waiting` is nil: the server does not say, or that request failed | Your server has **42 users**. Who is waiting could not be checked. |
| Not `Granted` | No answer; the body says why (section 5). |

There is no "attention": the one thing to act on is the answer itself, and its list comes next.

## 3. Wireframes

Left the page at 360 px, in the middle its end, right somebody who is not an owner.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ sam                  Suspended │ │ CashFlux                    🔔 │
│ Server admin              ⋯    │ │ 2 devices   Joined Nov 9       │ │ Server admin              ⋯    │
│                                │ │ Device user       Never synced │ │                                │
│ 2 devices are waiting for      │ │ ends in 7fK2                   │ │       Only for the owner       │
│ access. Your server has        │ │ 1 device    Joined Dec 1       │ │         of the server          │
│ 42 users.   Open the console   │ │ [Show 50 more]                 │ │ The server did not accept you  │
│ ┌ Waiting for access 2 ──────┐ │ └────────────────────────────────┘ │ as an owner. Whoever runs it   │
│ │ Names the devices give …   │ │ ┌ The server ────────────────────┐ │ can change that in the         │
│ │ Firefox on Windows         │ │ │ Stored files            3.2 GB │ │ console.                       │
│ │ Asked at 2:22 PM           │ │ │ AI requests since …      1,204 │ │          [Go to Home]          │
│ │ Ends at 2:32 PM            │ │ │ AI tokens since …       96,300 │ │                                │
│ └────────────────────────────┘ │ │ Checked                2:24 PM │ │                                │
│ ┌ Users ─────────────────────┐ │ └────────────────────────────────┘ │                                │
│ │ [Search users            ] │ │ ┌ Subscriptions ─────────────────┐ │                                │
│ │ maya@example.com           │ │ │ Active                      31 │ │                                │
│ │ Synced today  Owner        │ │ │ On trial                     4 │ │                                │
│ │ Pays yearly  3 devices …   │ │ │ Payment late                 2 │ │                                │
│ └────────────────────────────┘ │ └────────────────────────────────┘ │                                │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```

Until 64 rem, The server and Subscriptions stand side by side below the users, on a phone one below the other. From 64 rem: waiting requests over the full width; below them Users at the left (two thirds), The server and Subscriptions one under the other at the right. The order in the markup stays that of the phone.

#460 asks for users as cards with the status first. They are rows, because users are compared; a status that matters stands on the first line at the right edge, where every list has its reading.

## 4. Parts

`Page(area admin.API) router.PageFunc`. `overview := design.Read(ctx, area.Overview)`, `users := design.ReadBy(ctx, view, area.Users)`. The body is a `h.Key` on `Overview.Access`: the parts below only exist while it is `Granted`, and nothing is asked for the users before.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`; no `ViewOnly`, the page changes nothing for anybody | | |
| Console | `Opening.Links`, a quiet link under the answer: the page is for looking, and the way out of it is no main action | `Overview.ConsoleURL`, always absolute, so that the router leaves it alone | opens the console in a new tab (`target=_blank`, `rel=noopener`) |
| More | `MoreFn`: "Check again"; not there without a server | | `area.Forget()`, then both load again |
| Waiting for access | `design.Rows` with one `Group{Title, Count, Note}` and `Row{Title, Facts}`; not there when nobody waits | `Waiting.Requests`, at most 10; `Waiting.Count` in `Group.Count` | |
| Users | `design.Rows` with one `Group{Title, More}`; the answer already says how many there are | `Users.Rows`, `Users.More` | "Show 50 more" raises `View.Count` by 50 |
| Search | `design.Filters{Search, KeepSearch: true}`, no filters | `q` | |
| The server | "AI requests", because the old "Requests today" read like visits; panel with `widgets.Descriptions{Inline: true}` | `Files`, `AI`, `Checked` | |
| Subscriptions | the same; there only when `Billing != nil` | `Billing` | |

**A user's row.** Title: `Name`. Reading, from `Status`, so that one word says what matters most: `Suspended` and `PaymentLate` amber, `NeverSynced` in ink. `Synced` is the usual state and therefore the first fact, `Unknown` says nothing. Facts, only those that apply: Owner / Can only look; the plan; {count} devices; Joined {day}. No link and no buttons: the console has no address for one user, and a button on each row that opens the same start page would promise too much. A name that is an address wraps, it is never cut.

## 5. States

| State | What is shown |
|---|---|
| Loading | `design.Load`: four lines for the overview, then eight for the users |
| `NoServer` | `EmptyOpts`: "This app has no server", **Connect a server** → `/settings?view=cloud` |
| `SignedOut`, also when the sign-in ran out | "Sign in to see your server", **Sign in** → `/settings?view=cloud` |
| `Refused` | "Only for the owner of the server", **Go to Home** |
| `Unsupported` | "This server has no admin page": older servers, and servers inside another app |
| Failed | `design.Load`, for each part on its own, with "Try again"; what was loaded before stays, and "Checked at …" is still true |
| **Access lost later** | what was loaded **goes away**. Access is a value of the answer and not an error, because `design.Load` keeps old data when an error comes. Users answers with `Access` too. When it is not `Granted`, that reason counts for the whole page until a later "Check again" lets the person in, so that nothing comes back in between |
| No user matches; partial | "No user matches", **Clear search**; a figure the server does not send is left out, never 0 |

**The server decides.** Each request carries the person's own credential and the server checks it each time. The page holds no permission of its own; hiding the menu entry or a part is only tidiness and protects nothing. A role in the household changes nothing either: somebody who may only look at the budget can be the owner of the server. What came from the server stays in memory, belongs to one server and one sign-in, and is forgotten on `Forget`, on another sign-in and when access is lost. It is never written into the household's data, a backup or a log, and the assistant does not see it.

## 6. What changed

| Before | Now |
|---|---|
| Nine tiles in one grid | The answer, and two short lists. Subscriptions only when the server takes payments: 0 of everything says nothing to somebody with a server at home |
| Est. MRR | "Income per month" in Subscriptions, with what it includes. **Not shown until the server sends a right figure** (#542) |
| Past due and canceled in red | Late payments amber in the user's row, ink in the list. Canceled is not an error |
| "Stats as of" and "fetched at", twice, "cached" | "Checked at 2:24 PM", once, and "since midnight UTC" at the figures of today |
| Table with email, provider, plan, status, joined | Rows. The status is part of the plan's fact, and late payment is the reading. Provider is dropped: nobody acts on it here, and the console has it |
| The first 50 users | Search, and 50 more at a time |
| "Sign in" and "not allowed" for the same answer | Two states |

New: who is waiting for access, because a request ends after ten minutes and nobody sees it unless the console is open; suspended, last sync, devices and role, which the server already sends. Not here, and still in the console: approving and rejecting, one user in detail, usage per user with the estimated cost, all changes, moving data, the audit log, the first owner.

## 7. Addresses and keys

`/admin`, `?q=<text>`. The search also finds usernames, emails, workspaces and devices, so a workspace id from an error message leads to its user. How many rows are shown is not in the address. `/` goes to the search; arrows move between titles as in every list. There is no `n`: nothing is added here. The page does not ask again by itself. The server notes every look in its audit log, and a page left open would fill it. Requests show the time they end, so an old list is never wrong about them.

## 8. Copy

Keys start with `web.admin.`. Plural forms are written one / other.

| About | Key and text |
|---|---|
| page | `title` Server admin<br>`console` Open the console<br>`again` Check again |
| answer | `answer.none` Nobody is waiting for access.<br>`answer.waiting` {number} device is waiting for access. / {number} devices are waiting for access.<br>`answer.noUsers` Your server has no users yet.<br>`answer.users` Your server has {number} user. / Your server has {number} users.<br>`answer.unchecked` Who is waiting could not be checked. |
| waiting | `waiting` Waiting for access<br>`waiting.note` These are the names the devices give themselves. Approve a device in the console only if you know whose it is.<br>`waiting.asked` Asked at {time}<br>`waiting.ends` Ends at {time}<br>`waiting.unnamed` Device without a name |
| users | `users` Users<br>`users.search` Search users<br>`users.more` Show {count} more<br>`users.none` No user matches<br>`users.clear` Clear search<br>`user.device` Device user, ends in {end}<br>`user.unnamed` User, ends in {end} |
| a row | `status.suspended` Suspended<br>`status.late` Payment late<br>`status.never` Never synced<br>`status.synced` Synced {day}<br>`role.owner` Owner<br>`role.viewer` Can only look<br>`plan.monthly` Pays monthly<br>`plan.yearly` Pays yearly<br>`plan.other` Plan: {name}<br>`plan.trial` On trial<br>`plan.canceled` Canceled<br>`devices` {count} device / {count} devices<br>`joined` Joined {day} |
| the server | `server` The server<br>`server.files` Stored files<br>`server.requests` AI requests today (UTC)<br>`server.tokens` AI tokens today (UTC)<br>`server.checked` Checked |
| subscriptions | `subs` Subscriptions<br>`subs.active` Active<br>`subs.trial` On trial<br>`subs.late` Payment late<br>`subs.canceled` Canceled<br>`subs.income` Income per month<br>`subs.incomeNote` Active subscriptions at the price of their plan, before fees. A yearly one counts as a twelfth.<br>`subs.unpriced` It leaves out {count} subscription that has no known price. / It leaves out {count} subscriptions that have no known price. |
| nothing to see | `noServer.title` This app has no server<br>`noServer.text` This page is for people who run a CashFlux server. Everything else works without one.<br>`noServer.do` Connect a server<br>`signedOut.title` Sign in to see your server<br>`signedOut.text` Use the owner's sign-in. Your budget stays on this device either way.<br>`signedOut.do` Sign in<br>`refused.title` Only for the owner of the server<br>`refused.text` The server did not accept you as an owner. Whoever runs it can change that in the console.<br>`refused.do` Go to Home<br>`unsupported.title` This server has no admin page<br>`unsupported.text` It may be an older version, or part of another app. |

Problem codes, worded in `internal/i18n`: `admin.problem.unreachable` The server does not answer. Check that it is running and that you are online. `admin.problem.failed` The server answered with an error ({status}). `admin.problem.unreadable` The server's answer could not be read.

## 9. Missing

**9a.** The interface is `internal/kernel/admin/api.go`, and its comments are the rules. The implementation needs more than the kernel gives today: `New(k *kernel.Kernel, server Server) API`, where `Server` is an interface of the area for the requests. `apphost` implements it on `internal/adminclient`, with the credential of the current session (`uistate.EffectiveServerToken`), not the one in the settings.

**9b. The coordinator**
- A `Server` for the admin area in `apphost.Options`, and a pretend one in `cmd/cashflux-web`, so that the page can be looked at: 2 waiting, 60 users, with billing.
- A kind of error for the world outside: `kernel.ErrUnavailable`. Sync and the assistant need it too.
- The menu entry "Server admin" under "Set up", there only while `Access` is `Granted`, taken away when it is not. Something like `shell.Options.ServerAdmin rx.Getter[bool]`. The shell does not list the page at all today.

**9c. Shared parts:** none. `Clock`, `Moment`, `Bytes` and `Decimal` do what is needed.

**9d. The server** (`internal/server`, nobody's lane so far)
- Income from subscriptions, right and with its currency (#542). Until then `Income` stays nil.
- `operator bool` in `GET /v1/me`, for the menu entry. Today the app finds out by asking for the overview, which the server notes as a refused attempt for everybody who is not an owner.
- Later, an address for one user in the console, such as `/console/?user=<id>`. Then titles in the list become links.

**9e.** Settings owns connecting and signing in: this design uses `/settings?view=cloud` and follows if Settings names it otherwise. Nothing is missing in Werks and Widgets.

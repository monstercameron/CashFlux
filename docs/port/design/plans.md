# Plans

Baseline: [pages/plans.md](../pages/plans.md). Issues: #493 (page), #494 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What is free, and what costs money?** A page of the kind **settings**: short, read once or twice, changes nothing. People come from Settings or Help before they decide about sync, and later to see what they pay. The page states facts and leaves the decision to the person. Free comes first and is a plan like the other, not the lesser one.

**No pressure.** No main button in the head, no "recommended", no crossed-out price, no "you save", no countdown, no question on leaving. Both prices of Cloud are shown together, in the same size. The plans look the same; "Your plan" marks the one the person has.

**Terms are not ours to change.** Prices, trial and promises are those of the old page. Only punctuation changed, because the design language has no dashes, middle dots or slashes as decoration; section 8 shows old and new. What the code does not bear out is listed in section 9 for a decision.

## 2. The answer
From `Plan.State` (section 9a). Figures in ink in every state. `{year}` is "$34.99/year", `{month}` "$3.99/month", both from `Plan.Offer`; `{price}` is the one of `Plan.Every`; days are `design.Day`.

| State | Sentences |
|---|---|
| Free | CashFlux costs **$0** on this device, forever. Cloud is an optional add-on for **$34.99/year** or **$3.99/month**. |
| Free, while Cloud cannot be bought | CashFlux costs **$0** on this device, forever. Cloud, an optional add-on, is not available yet. |
| Trial | You are trying Cloud until **Jan 5**. After that it costs **$34.99/year**. |
| Trial, cancelled | You are trying Cloud until **Jan 5**. After that you are back on the free plan. |
| Paid | You have Cloud for **$34.99/year**, paid until **Mar 3, 2027**. |
| Paid, cancelled | You have Cloud until **Mar 3, 2027**. After that you are back on the free plan. |
| Late | You have Cloud for **$34.99/year**. |
| Ended | Your Cloud subscription has ended. You are back on the free plan, and your data is still on this device. |
| Own server | You sync with your own server, so there is nothing to pay. |
| Not known: signed in, but the server never answered | The sentences of Free. They are true for everybody, and the note of section 5 says the rest. |

A date or an interval the server did not send is left out, with the shorter message: "You are trying Cloud.", "You have Cloud." "Paid until" and not "renews on": the server does not know yet whether somebody cancelled (section 9b).

**Attention**, one case, amber: Late. "The last payment did not go through. Update it to keep syncing. Your data stays on this device." **Update payment** → `/settings?view=cloud`.

## 3. Wireframes
360 px, free. The right side is the same page during a trial, where it differs.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐
│ Plans                          │ │ Plans                          │
│ CashFlux costs $0 on this      │ │ You are trying Cloud until     │
│ device, forever. Cloud is an   │ │ Jan 5. After that it costs     │
│ optional add-on for            │ │ $34.99/year.                   │
│ $34.99/year or $3.99/month.    │ │ ┌ Free, always ──────────────┐ │
│ ┌ Free, always ─── Your plan ┐ │ │ │ …                          │ │
│ │ Everything on this device, │ │ │ └────────────────────────────┘ │
│ │ forever.                   │ │ │ ┌ Cloud, optional ─ Your plan┐ │
│ │ $0 forever                 │ │ │ │ add-on                     │ │
│ │ ✓ Full budgeting, goals,   │ │ │ │ …                          │ │
│ │   and reports              │ │ │ │ [Manage subscription]      │ │
│ │ ✓ (three more)             │ │ │ │ Cancel anytime.            │ │
│ └────────────────────────────┘ │ │ └────────────────────────────┘ │
│ ┌ Cloud, optional add-on ────┐ │ └────────────────────────────────┘
│ │ Sync, backup, and bundled  │ │
│ │ AI across devices.         │ │
│ │ $34.99/year                │ │
│ │ or $3.99/month, billed     │ │
│ │ monthly                    │ │
│ │ ✓ Everything in Free       │ │
│ │ ✓ (three more)             │ │
│ │ [Start free trial]         │ │
│ │ 14-day free trial. Cancel  │ │
│ │ anytime.                   │ │
│ └────────────────────────────┘ │
│ Cancel or export anytime. …    │
│ Prefer to self-host? …         │
│ Cloud settings                 │
└────────────────────────────────┘
```

The prices of both plans are in the answer, before any list (#494), and again above the list of each plan. **From 48 rem** the two panels stand side by side, equally wide and high, Free at the left; the notes stay below them, at most 70 characters wide. The order in the markup is the same and nothing else changes.

## 4. Parts
`Page(area settings.API) router.PageFunc`. One `design.Read` on `area.Plan`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame, answer, attention | `design.Page`, without `Main`, `More` and `ViewOnly` | `Plan.State`, `Every`, `Until`, `Ends`, `Offer` | section 2 |
| Both plans | `widgets.Stack` `Grid`, `Responsive{Base: 1, MD: 2}`, inside `design.Load` | | |
| A plan | `widgets.Panel`, `HeadingLevel: 2`, `Subtitle` the tagline, `Badge` "Your plan" | Free: `None`, `Ended`, `OwnServer`. Cloud: `Trial`, `Paid`, `Late`. `Unknown`: no badge | |
| Price | first line of the body, `design.Figure` look: strong, `--fw-font-display`. Cloud: year and month on two lines **of the same size** | `Offer.Year`, `Offer.Month` | |
| What is in it | `widgets.List` without selection, `Label` "What is in {plan}", `Leading` `widgets.Icon{Name: IconCheck, Decorative: true}` in ink | fixed text | |
| Button, only in Cloud | one of `Panel.Actions`, `kit.Secondary`, with the muted line below | `Plan.State`, `Offer.Open`, `TrialDays` | → `/settings?view=cloud` |
| Notes | `design.Prose` (asked for by Help too): trust, self-hosting; then `kit.Link` "Cloud settings" | | `/settings?view=cloud` |

The button and its line, by state:

| State | Button | Line below |
|---|---|---|
| Free, not known | Start free trial | 14-day free trial. Cancel anytime. |
| Free or ended, the trial is used (`TrialDays` 0) | Subscribe | Cancel anytime. |
| Trial, paid, late | Manage subscription | Cancel anytime. |
| Own server | none | Cloud is not needed with your own server. |
| **Cloud cannot be bought** (`Offer.Open` false), and the person has none | none | Cloud is not available yet. |

## 5. States
- **Loading**: head at once, two lines for the answer, two blocks for the plans. `Plan` does not wait for the network, so this is short.
- **Empty**: does not exist; without a dataset or an account the state is Free.
- **Offline, or the server did not answer**: everything is shown from this device. State known from before: the note "Checked Dec 20. The server cannot be reached right now." Never known: "Your own plan could not be checked. The server cannot be reached right now." A `widgets.Callout` (`CalloutQuiet`, `HideIcon`) above the plans, no button: the next visit asks again. Opening Settings from here says itself what needs a connection.
- **Failed** (the device's own data cannot be read): `design.Load` with "Try again". The notes stay, they need no data.
- **Partial**: a missing date or interval, section 2. **Conflict**: none, nothing is written.
- **View-only members** see the same page and button. A subscription belongs to the account that is signed in, not to a role in the household. So there is no "view-only" line: there is nothing here to change.
- **Suspended account**: `PlanUnknown` with `Reachable` true, so without the note. Settings explains it.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Title "Plans" | The same |
| Subtitle "Simple, honest pricing." | **Dropped**: praise of ourselves. The answer gives the prices |
| Chip "Free · on this device" for everybody | The answer, and "Your plan" on the right one of the two |
| Free card, Cloud card, every line in them, both prices | The two panels, same words, same order |
| Cloud card highlighted, its price larger than the monthly one, the only primary button | Both plans alike, both prices alike, a secondary button |
| "Start free trial", trial line | The same, for people who can still have one |
| Trust line, self-hosting | Notes below the plans; "See Settings → Cloud" is now the link "Cloud settings" |
| "Manage subscription", unused key | The button of people who have Cloud |
| Trial, late and ended banners over every page | On this page in the answer and as attention. Whether the shell keeps a banner is for the shell; only Late needs one |
| Row "CashFlux Cloud" in the menu that comes back every 30 days, upgrade sheet nobody opens | **Dropped**: advertising. Links to `/plans` are in Settings (Cloud) and Help (`/help?open=device`), and one is proposed for About |

## 7. Addresses and keys
`/plans`, without parameters. Not in the menu, as before; the menu marks no page as current. No `n`, no `/`. Tab goes through attention, the button and the link. Headings: "Plans", then the two plans. After coming back from Settings the focus is on the title.

## 8. Copy
Keys start with `web.plans.`. No plural forms are needed; "14-day" stays right for every number but 1, which is not offered.

| Key | Text | Before |
|---|---|---|
| `title` | Plans | same |
| `price.year`, `price.month` | {amount}/year, {amount}/month | $34.99/year, $3.99/month |
| `answer.free` | CashFlux costs {zero} on this device, forever. | new, from "$0 / forever" and "Free · on this device" |
| `answer.cloud` | Cloud is an optional add-on for {year} or {month}. | new, from title and prices |
| `answer.closed` | Cloud, an optional add-on, is not available yet. | new |
| `answer.trial`, `.trialUntil` | You are trying Cloud. / You are trying Cloud until {day}. | "Cloud trial active", "%d days left" |
| `answer.then`, `.thenFree` | After that it costs {price}. / After that you are back on the free plan. | "free for 14 days, then $34.99/year" |
| `answer.has`, `.hasPrice` | You have Cloud. / You have Cloud for {price}. | new |
| `answer.paid`, `.ends` | You have Cloud for {price}, paid until {day}. / You have Cloud until {day}. | new |
| `answer.ended` | Your Cloud subscription has ended. You are back on the free plan, and your data is still on this device. | "Cloud subscription ended, back to free local mode. Your data is safe." |
| `answer.own` | You sync with your own server, so there is nothing to pay. | new |
| `late`, `late.update` | The last payment did not go through. Update it to keep syncing. Your data stays on this device. / Update payment | "Cloud payment failed, update billing to keep syncing (your data stays local)" |
| `yours` | Your plan | |
| `free.title` | Free, always | Free — always |
| `free.text` | Everything on this device, forever. | same |
| `free.price` | {zero} forever | $0 / forever |
| `free.1`, `.2`, `.3` | Full budgeting, goals, and reports / Planning, debt payoff, and insights / AI with your own OpenAI key | same |
| `free.4` | No account required, no expiry | No account required · no expiry |
| `cloud.title` | Cloud, optional add-on | Cloud — optional add-on |
| `cloud.text` | Sync, backup, and bundled AI across devices. | same |
| `cloud.month` | or {month}, billed monthly | or $3.99/month billed monthly |
| `cloud.1`, `.2`, `.3` | Everything in Free / Multi-device sync (encrypted) / Automatic encrypted backups | same |
| `cloud.4` | Bundled AI, no separate key needed | Bundled AI — no separate key needed |
| `includes` | What is in {plan} | for screen readers |
| `trial`, `subscribe`, `manage` | Start free trial / Subscribe / Manage subscription | same; "Subscribe" from Settings |
| `trial.terms` | {days}-day free trial. Cancel anytime. | 14-day free trial. Cancel anytime. |
| `cancel` | Cancel anytime. | same |
| `own`, `closed` | Cloud is not needed with your own server. / Cloud is not available yet. | new |
| `trust` | Cancel or export anytime. End-to-end encrypted. The app stays free and local. | the same with middle dots |
| `selfhost` | Prefer to self-host? Run your own CashFlux server: same app, your data, no lock-in. | the same with a dash, and "See Settings → Cloud." |
| `settings` | Cloud settings | |
| `checked`, `unchecked` | Checked {day}. The server cannot be reached right now. / Your own plan could not be checked. The server cannot be reached right now. | new |

## 9. Missing
**9a. `internal/kernel/settings`**, which owns Cloud. The page works offline, so this is a query on what the device knows:

```go
Plan(ctx context.Context) (Plan, error) // never waits for the network

type PlanState string // PlanNone, PlanTrial, PlanPaid, PlanLate, PlanEnded, PlanOwnServer, PlanUnknown
type Interval string  // Yearly, Monthly; "" when the server names a plan we do not know
type Plan struct {
	Offer     Offer
	State     PlanState
	Every     Interval
	Until     time.Time // last day of the trial or of the paid time, in the household's time zone; zero when unknown
	Ends      bool      // cancelled: it stops after Until
	Today     time.Time
	Checked   time.Time // the day the server last answered; zero for never
	Reachable bool      // false after a failed try: the page then says how old this is
}
type Offer struct {
	Year, Month money.Money
	TrialDays   int  // 0 when this account has had its trial
	Open        bool // Cloud can be bought from this app
}
```

The answer of `GET /v1/billing/status` is stored by the host, at the start of the app and when `/plans` or `/settings` is opened, in a way that counts as a commit, so that `design.Read` loads again. It is kept apart for each server and account and forgotten on signing out.

**9b. One source for the offer** (#493 asks: where do prices come from?). A small pure package, `internal/cloudoffer`, with the yearly price, the monthly price and the days of trial. `settings.Offer`, the server's metrics (#542) and the checkout read it, and the server refuses to sell when the amount at Stripe or PayPal is another one (#638). So the page is right offline, and nobody pays another price than the one they read. Not fetched from the server: then the page would need a connection to say what is free. The server should also store "cancelled, ends on" (#637), else `Ends` stays false.

**9c. Promises the code does not bear out.** The page keeps them word for word until somebody decides. Facts and places are in the baseline.

| Promise | Problem | Issue | Proposal |
|---|---|---|---|
| Cloud can be bought; "Start free trial" | No hosted service to choose, and no way to subscribe in the app | #640, #639 | `Open: false` until both work: "Cloud is not available yet." |
| "14-day free trial" | Not in the checkout; the business plan says 30 days | #638 | Must be true before `Open` |
| "$34.99/year", "$3.99/month" | Nothing compares them with what is charged; the business plan recommends $39.99 and $4.99 | #638 | Confirm the prices, then 9b |
| "Bundled AI, no separate key needed" | The server needs the person's own key | #640 | Build it, or say what is true |
| "Automatic encrypted backups" | Older copies are kept, nobody can get one back | #640 | Build restoring, or call it a copy |
| "End-to-end encrypted" | Records and files yes, AI requests and names of households no | #640 | Say what it covers |
| "Cancel anytime" | With PayPal the paid time is lost | #637 | Fix before `Open` |
| "No account required" | Not when a CashFlux server serves the app | baseline | Leave: it is about the free app |

**9d. Shared parts**: `design.Prose(ctx, paragraphs ...kit.Text) h.Node`, already asked for by Help. Nothing else is new. #493 names `FeatureGrid` and `Card`; `Panel` has the badge and is what every other page uses.
**9e. Neighbours**: Settings owns signing in, subscribing and managing (`/settings?view=cloud`), and should name the prices only through `Plan.Offer`. About says "CashFlux runs no shared sync server" and "does not provide or proxy an API key": About, Settings and this page have to say the same, whatever is decided in 9c. **Werks and Widgets**: no gap found so far.

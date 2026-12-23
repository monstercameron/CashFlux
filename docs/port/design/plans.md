# Plans

Baseline: [pages/plans.md](../pages/plans.md). Issues: #493 (page), #494 (phone). Decision: "Plans and About" in [DECISIONS.md](../DECISIONS.md).

## 1. Question and kind
**What is free, what costs money, and what would I get?** A page of the kind **settings**: short, read once or twice, changes nothing. Free comes first and is a plan like the other, not the lesser one.

**No pressure.** No main button, no "recommended", no crossed-out price, no "you save", no countdown. Both prices of Cloud stand together in the same size.

**Only what is true today.** Prices and promises are those of the old page, or they are left out until they are true; none is reworded into something new. Cloud cannot be bought, so there is no button for it.

## 2. The answer
One sentence with one figure, and what else has to be said below it. Who has which plan comes from `settings.API.Plan`, never from the page.

| State | Sentence | Below it |
|---|---|---|
| None, or nobody knows about plans | CashFlux costs **$0** on this device, forever. | Cloud is not available yet. |
| `PlanEnded` | the same | Your Cloud subscription has ended. Your data is still on this device. Cloud is not available yet. |
| `PlanOwnServer` | the same | You sync with your own server, so there is nothing to pay. Cloud is not available yet. |
| `PlanUnknown`, or the question failed | the same | Your own plan could not be checked. Cloud is not available yet. |
| `PlanTrial` | You are trying Cloud until **Mar 3**. | |
| `PlanPaid` | You have Cloud, paid until **Mar 3**. | |
| the same, cancelled | You have Cloud until **Mar 3**. | After that you are back on the free plan. |
| `PlanLate` | You have Cloud. | The last payment did not go through. Your data stays on this device. |

Without a day the shorter "You are trying Cloud." and "You have Cloud." stand there. An old answer adds "Checked Dec 20. The server cannot be reached right now." Late has no button: there is no place in the app to update a payment (#639).

**The line about Cloud** is one message, `web.plans.cloud.closed`, in the answer and in the comparison. Its final wording is the owner's decision, and one line to change.

## 3. Layout

```
360                                      1280
Plans                                    Plans
CashFlux costs $0 on this                CashFlux costs $0 on this device, forever.
device, forever.                         Cloud is not available yet.
Cloud is not available yet.              ┌─────────────┬──────────────┬──────────────────────┐
┌ Free ────────────────────┐             │ Compare     │ Free         │ Cloud add-on          │
│ Price       $0, forever  │             │ Price       │ $0, forever  │ $34.99/year           │
│ Available   Now          │             │             │              │ or $3.99/month, …     │
│ …                        │             │ Available   │ Now          │ Cloud is not availa…  │
└──────────────────────────┘             │ Full budge… │ Included     │ Included              │
┌ Cloud add-on ────────────┐             │ …           │              │                       │
│ Price       $34.99/year …│             └─────────────┴──────────────┴──────────────────────┘
└──────────────────────────┘
```

A table from 48 rem, two cards below that. Both are drawn from the same lines, so they cannot say different things. The plan somebody has is named in its heading: "Free, your plan".

## 4. Parts
`Page(area settings.API) router.PageFunc`. The area may be nil.

| Part | Component | Data |
|---|---|---|
| Frame and answer | `design.Page`, `design.Read`, `design.Load` | `Plan` |
| Table | `widgets.Table`, `Ruled`, in a `widgets.Panel` | the lines below |
| Cards | `widgets.Panel` with `HeadingLevel: 2`, `widgets.Descriptions` `Inline` | the same lines |
| Prices | `design.AmountText` | `internal/cloudoffer` |
| Sync without Cloud | `widgets.SpecSection`, link to `/settings?view=cloud` | only when `SyncStatus` answers |

| Line | Free | Cloud | Shown |
|---|---|---|---|
| Price | $0, forever | $34.99/year or $3.99/month, billed monthly | always |
| Available | Now | Cloud is not available yet. | always |
| Full budgeting, goals, and reports | Included | Included | always |
| Planning, debt payoff, and insights | Included | Included | always |
| AI with your own OpenAI key | Included | Included | when `Service.CanReach` |
| Sync between devices | With a server of your own; or Not included | Included | the first when `SyncStatus` answers |
| Your data | On this device | On your devices, and an encrypted copy on the server | always |
| Account | Not needed | Needed | always |

## 5. States
- **Without the settings area**, or when it refuses with `ProblemNotHere`: the page is complete, without a word about AI, sync or a plan of one's own, and without a link to settings that are not there.
- **On Dec 23, 2026** the area answers that nobody has a subscription, and that this version has no AI and no sync. So the page says "Free, your plan" and leaves the rest out.
- **Offline**: nothing waits for the network.
- **Failed**: a question that fails leaves out its line; the page itself cannot fail.
- **Empty, conflict, read-only**: do not exist. Nothing is written.

## 6. What moved, merged or went away

| Baseline | Now |
|---|---|
| "Simple, honest pricing." | Dropped: praise of ourselves |
| Chip "Free · on this device", for everybody | In the heading of the plan somebody has, when the kernel knows |
| Two cards, both prices | Table or cards, same prices |
| "Everything on this device, forever." | In the answer, and in the line "Your data" |
| "No account required · no expiry" | The line "Account", and "forever" at the price |
| "Multi-device sync (encrypted)" | The lines "Sync between devices" and "Your data" |
| "Start free trial", "14-day free trial" | Left out: no trial in the checkout, and the button led nowhere (#638, #639) |
| "Bundled AI", "Automatic encrypted backups", "Sync, backup, and bundled AI across devices." | Left out: not built (#640) |
| "Cancel or export anytime" | Left out: with PayPal the paid time is lost (#637), and there is nothing to cancel |
| "End-to-end encrypted" | Left out: it does not cover AI requests and names (#640). "Encrypted copy" is true |
| Self-hosting, "See Settings → Cloud" | "Sync without Cloud", when this version can do it |
| "The app stays free and local." | Merged into the answer |
| Row in the menu that comes back every 30 days, upgrade sheet | Dropped: advertising. Settings and Help lead here |

## 7. Addresses and keys
`/plans`, without parameters. Not in the menu. No shortcuts. One link at most.

## 8. Copy
`web.plans.*` in [copy.go](../../../internal/webui/pages/plans/copy.go). A test fails when a message is not on the page in any state, and when the page promises a trial, a backup, bundled AI, cancelling anytime or end-to-end encryption.

## 9. Missing
- **The owner's decision**: the final wording about Cloud, and whether its prices should stand here before it can be bought.
- **Before Cloud is on sale**: #636, #637, #638, #639 and #640. The checkout and the server should read `internal/cloudoffer` too. Then the page gets a button for subscribing, and a late payment a way to settle it.
- **AI and sync** in the new app. Their lines, and the way to one's own server, appear by themselves once the settings area can do them.

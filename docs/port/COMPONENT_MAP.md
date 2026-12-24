# Component map

What replaces each CashFlux component in the move from GoWebComponents to GoWebFrameWerks. Checked against GoWebFrameWidgets v0.16.0.

- [component-map.csv](component-map.csv) lists all 1,739 components, one per row.
- `internal/stopgap` holds our own versions of what Widgets does not have yet.

## How each one was mapped

| Basis | Components | Meaning |
|---|---|---|
| shared | 147 | Shared components and their parts, mapped by hand |
| reviewed | 101 | Page components with their own drawing, dragging or browser code, or that need a missing widget. Mapped by hand |
| from parts | 1026 | Page components built from shared components and plain HTML. A script mapped them from the parts they use |
| layout only | 465 | Text and layout, with no control to replace |

Treat the "from parts" rows as a starting point: the page redesign may choose a better widget.

## Missing from Widgets

| Ours for now | Used for | Issue |
|---|---|---|
| `stopgap.Markdown` | Assistant answers and custom page text | [Werks#197](https://github.com/monstercameron/GoWebFrameWerks/issues/197) |

When an issue ships, move the callers to the real widget and delete our version.

## Shared components

| Component | Replacement | Note |
|---|---|---|
| ActionButton | `kit.Button` |  |
| Calendar | `widgets.Calendar` | `WeekContent` shows a total for each week |
| Callout | `widgets.Callout` | Use widgets.Alert when it must be announced |
| AreaChart | `charts.Area` + `charts.Sparkline` | Sparkline inside cards |
| Chart | `charts.Line` + `charts.Area` + `charts.Bar` + `charts.Pie` | Drops d3.min.js and chart.js |
| Segmented | `kit.Segmented` |  |
| StepperPill | `kit.NumberField` | Has its own step buttons |
| Toggle | `kit.Switch` |  |
| ToggleRow | `widgets.RecordRow` + `kit.Switch` |  |
| Swatch | `kit.ColorField` |  |
| SwatchPicker | `kit.ColorField` | Palette option |
| ControlStrip | `widgets.Toolbar` |  |
| DataTable | `widgets.DataTable` | Windowing, column widths, selection and totals are built in |
| Disclosure | `kit.Disclosure` |  |
| EmptyState | `widgets.EmptyState` |  |
| ExpandableList | `widgets.ShowMore` |  |
| Field | `kit.TextField` | Labels, hints and errors are part of every kit field |
| AmountField | `kit.CurrencyField` | `Evaluate` for amounts that do sums |
| FilterToolbar | `widgets.FilterBar` + `kit.SearchField` |  |
| FindingRow | `widgets.RecordRow` |  |
| FlipPanel | `widgets.Dialog` | The flip itself goes; use widgets.Drawer for long forms on phones |
| PortalFlipPanel | `widgets.Dialog` | Portals by default |
| Icon | `widgets.Icon` | `widgets/glyph` has 47 more, with animations. Draw the rest as inline SVG |
| InlineEditForm | `widgets.RecordRow` | Edit slot |
| TextInput | `kit.TextField` |  |
| NumberInput | `kit.NumberField` |  |
| TextAreaInput | `kit.TextField` | Multiline |
| Checkbox | `kit.Checkbox` |  |
| MoneyInput | `kit.CurrencyField` | `Evaluate` for amounts that do sums |
| Combobox | `kit.Combobox` |  |
| KebabMenu | `widgets.Menu` | IconOnly |
| KeyValue | `widgets.Descriptions` |  |
| Mermaid | `widgets.FlowSteps` | Workflow diagram. The who-owes-whom diagram becomes a list. Drops mermaid.min.js |
| MeterBar | `kit.Meter` | `Target` is the pace marker |
| MoneyFig | `kit.Money` |  |
| OverflowMenu | `widgets.Menu` |  |
| Overlay | `widgets.Dialog` |  |
| Sheet | `widgets.Drawer` |  |
| BottomBar | `widgets.Drawer` | Bottom edge |
| PageHeadline | `widgets.PageHeader` + `widgets.Stat` + `charts.Gauge` | Composition |
| PageHeadlineTrend | `charts.Sparkline` |  |
| PageHeadlineFigure | `kit.Money` |  |
| PageHeadlineFact | `widgets.Descriptions` |  |
| Pager | `widgets.Pagination` |  |
| Picker | `kit.Select` + `kit.Combobox` | Option.Group gives the headings |
| MultiPicker | `kit.MultiSelect` |  |
| Pill | `widgets.Badge` + `kit.Chip` | Chip when it can be pressed or removed |
| Badge | `widgets.Badge` |  |
| Node | `widgets.Badge` |  |
| MemberAvatar | `widgets.Avatar` |  |
| AvatarStack | `widgets.AvatarGroup` |  |
| MemberUnassigned | `widgets.Avatar` |  |
| Pipeline | `widgets.StatusPipeline` |  |
| PopoverTray | `widgets.Popover` |  |
| Card | `widgets.Card` |  |
| FormField | `kit.TextField` | Labels are part of every kit field |
| FormFieldTight | `kit.TextField` |  |
| FormGroup | `kit.Fieldset` |  |
| Divider | `widgets.Divider` |  |
| IconButton | `kit.Button` | IconOnly |
| EntityRow | `widgets.RecordRow` |  |
| DeleteButton | `kit.Button` | Danger, with ConfirmLabel |
| ExportButton | `kit.Button` |  |
| EntityListSection | `widgets.SpecSection` + `widgets.List` |  |
| StatTile | `widgets.Stat` |  |
| StatGrid | `widgets.StatGrid` |  |
| ProgressBar | `kit.Progress` |  |
| RadioGroup | `kit.RadioGroup` |  |
| SectionHeader | `widgets.SpecSection` |  |
| SegmentedControl | `kit.Segmented` |  |
| SelectInput | `kit.Select` |  |
| SettingRow | `widgets.RecordRow` |  |
| SettingList | `widgets.List` |  |
| Skeleton | `widgets.Skeleton` |  |
| StateChip | `widgets.Badge` |  |
| StatusHero | `widgets.Card` + `widgets.Stat` + `widgets.Alert` | Composition |
| Stepper | `widgets.Stepper` |  |
| TabStrip | `widgets.Tabs` |  |
| TabPanel | `widgets.Tabs` |  |
| ToolButton | `kit.Button` |  |
| Widget | `widgets.DashboardGrid` + `widgets.Card` | Card outside a dashboard |
| Picker | `kit.Select` + `kit.Combobox` | Option.Group gives the headings |
| Render | `widgets.Card` |  |
| RenderFrame | `widgets.Card` |  |

## The showpiece of a page, and motion

One example for each part of `internal/webui/design`. Go to `/specimen` in a preview to see them move.
No page writes an animation: the parts below play once when somebody comes by a link, glide when their
figures change, and stand still for whoever has switched motion off.

**The answer**: one sentence with one figure is set large, at most three lines on a phone. Whatever else
has to be said goes into sentences after it, which are set as text.

```go
Opening: func(t *rx.Track) *design.Opening {
	return &design.Opening{Answer: []design.Sentence{
		design.Say("web.home.spend", design.Figure("amount", design.AmountText(left), design.Plain), design.Word("day", until)),
		design.Say("web.home.unconfirmed", design.Word("count", "2")), // the note
	}}
}
```

**The key figure** in a panel of its own, with how it adds up. `Said: true` leaves the large amount out
when the answer has just said it.

```go
design.KeyFigure(ctx, design.KeyFigureOpts{Title: kit.Msg("web.home.spend.title"), Figure: total, Rows: rows, Sum: kit.Msg("web.home.left"), Note: notes})
```

**The frame.** `Title` is the message of the picture and not its subject. The frame brings the line that
reads out, the arrow keys, the table behind the picture, and the empty state.

```go
design.Showpiece(ctx, design.ShowpieceOpts{
	ID: "cash", Title: title, Picture: picture, Note: notes,
	Choose: openDay, ChooseLabel: kit.Msg("web.home.day.open"), CanChoose: hasBills, // leave out if parts lead nowhere
	Empty: &widgets.EmptyOpts{Title: kit.Msg("web.home.cash.none")}, IsEmpty: noDays,
})
```

**One amount over time**: `LinePicture`. With `Start` it is a line of steps, for cash that falls on the
day of a bill; without it a line from point to point. `Past` puts the days before today in front, `Other`
draws how it would go otherwise, `Between` fills the space between the two, `Says` adds a word of the page
to a day, and `Keep` shades what lies under the amount to keep. `Mark` names one day: the lowest one, or
the last with its date and value.

```go
design.LinePicture(design.LineOpts{Line: days, Start: cashNow, Past: balances, Drops: bills, Keep: keep, Mark: lowest, Today: today})
```

**A whole and its parts over time**: `BandsPicture`, one layer for each debt, account or kind, the sum as
a line, and marks for the days something ended. `SidesPicture` has what is owned above zero and what is
owed below it. Both, and `LinePicture`, take a `Stretch`: people choose from one day to another by
dragging, by pressing two days, or with Shift and the arrow keys.

```go
design.BandsPicture(design.BandsOpts{Line: owed, Bands: debts, Marks: paidOff, Stretch: &design.Stretch{From: from, To: to, Choose: choose}})
design.SidesPicture(design.SidesOpts{Points: points, UpName: own, DownName: owe, LineName: worth, Marks: marks, Stretch: stretch})
```

**From one amount to another**: `ReasonsPicture`, one step up or down for each reason.

```go
design.ReasonsPicture(design.ReasonsOpts{From: before, To: after, Reasons: reasons})
```

**Bars with a limit**: `PacePicture`. The limit stands at the same place in every bar, today is a line
across them, and what goes over is red. `Whole: true` makes the larger bar for all of them. In a row or a
tile the same bar is `Meter{Percent: 106, Limit: true, Marker: 71}`.

```go
design.PacePicture(func(t *rx.Track) []design.PaceBar { return bars(page(t)) })
```

**A plan with steps**: `PathPicture`, in ink up to the present stop and dotted after it.

```go
design.PathPicture(stops, here) // PathStop{ID, Name, Note, State: design.StopDone | StopOpen | StopUnclear}
```

**What if**: a slider whose picture and sentence follow while it is dragged. The page has every stop
worked out by the kernel beforehand, so nothing waits.

```go
Control: func(ctx context.Context) h.Node {
	return design.WhatIf(ctx, design.WhatIfOpts{ID: "extra", Label: kit.Msg("web.debt.extra"), Value: stop, Stops: len(plans), Format: amountOf, Says: saves, Settled: keepInAddress})
}
```

**A chart of Widgets** goes into the same frame with `ChartPicture(func(ctx) h.Node { … })`, and
`InOneInk(ctx, design.OwnedInk, chart)` draws its parts in steps of one colour.

**Moves without a picture**

```go
design.Counting(ctx, "total", total)                  // a figure that rolls to its value
design.Stamp(ctx, "goal-"+id+"-reached", kit.Msg("…")) // an ink stamp, once for each event
design.Turning(ctx, turned, front, back)              // a tile with its settings on the back
design.MarkSaved(ctx, id)                             // the pencil mark under a saved record
```

A picture of your own is a file `figure_<name>.go` in the same package that returns a `Picture`; read
`figure_reasons.go` first. `parts` are what is read out, `opened` draws the first time, `glide` moves
numbers to new ones, and `visitOf(ctx).moves(el)` says whether motion is wanted. Never hand anything on
with `rx.Provide`: `h.If`, `h.Key` and `h.ForSlice` build later, with another context.

## Page components mapped by hand

| Component | File | Replacement | Note |
|---|---|---|---|
| accountForwardLine | accounts_forward.go | `charts.Line` |  |
| sparklineFigure | accounts_groups.go | `charts.Sparkline` |  |
| acctRowSpecs | accounts_row.go | `kit.Meter` + `widgets.Descriptions` |  |
| acctLiquidityFooter | accounts_tiles.go | `charts.ShareBar` |  |
| artifactRow | artifacts.go | `widgets.RecordRow` |  |
| AssistantHub | assistant.go | `widgets.Tabs` |  |
| BillsSmartForm | bills_smart.go | `widgets.Dialog` + `widgets.Form` |  |
| coverAllBannerButton | budgets_coverall.go | `kit.Button` |  |
| flexMeterBar | budgets_flex.go | `kit.Meter` |  |
| budgetGlanceRow | budgets_glance.go | `kit.Meter` |  |
| budgetIncomeAllocation | budgets_income_alloc.go | `charts.ShareBar` | Going over income is its own part, coloured by Tone |
| budgetRecurringBody | budgets_recurring.go | `charts.ShareBar` + `widgets.List` |  |
| budgetHeroGlance | budgets_summary.go | `charts.ShareBar` + `widgets.StatGrid` | Coloured by Tone |
| CategoryRow | categories.go | `widgets.Tree` + `widgets.RecordRow` |  |
| categoryPickerComponent | categorypicker.go | `widgets.TreeSelect` |  |
| creditScoreRing | credit.go | `charts.Gauge` | Ring |
| customTile | custompage.go | `widgets.DashboardGrid` |  |
| cpImageArtifact | custompage.go | `h.Img` |  |
| dashboardController | dashboard.go | `widgets.DashboardGrid` |  |
| dashGridSkeleton | dashboard.go | `widgets.Skeleton` |  |
| breakdownFrame | dashboard.go | `charts.ShareBar` | OnPick opens the transactions |
| cashFlowFrame | dashboard.go | `charts.Bar` |  |
| ImageImportCard | documents_image_import.go | `widgets.FileDrop` |  |
| contribHistoryBar | goals_contrib_history.go | `kit.Meter` | The plan is the tick |
| goalImageBannerView | goals_image.go | `h.Img` |  |
| goalContribSlider | goals_planplus.go | `kit.Slider` |  |
| goalPledgeBar | goals_planplus.go | `charts.ShareBar` |  |
| goalSummaryWidget | goals_tiles.go | `charts.ShareBar` + `widgets.StatGrid` | Coloured by Tone |
| healthMeterBar | health.go | `kit.Meter` |  |
| healthRing | health.go | `charts.Gauge` | Ring |
| healthContribBar | health_analysis.go | `charts.ShareBar` | Coloured by Tone |
| Insights | insights.go | `widgets.Conversation` + `stopgap.Markdown` | Answers go in ConversationMessage.Render |
| asstVoiceButton | insights.go | `kit.Button` | Writes speech into the Draft signal. Speech recognition stays app code |
| memberAvatar | members.go | `widgets.Avatar` |  |
| nwsBridge | networth_bridge.go | `charts.Waterfall` |  |
| nwsIndex | networth_detail.go | `widgets.NewSectionNav` |  |
| nwsSides | networth_sides.go | `charts.RangeBand` |  |
| nwsPaceRail | networth_sides.go | `widgets.Timeline` | Milestones in order, with the months between them |
| nwsStrip | networth_sides.go | `charts.ShareBar` |  |
| notifSurfaceShell | notifications.go | `widgets.Tabs` |  |
| rhyTideline | recurring_tideline.go | `charts.Combo` | Event marks for pay days and bills |
| reportController | reports_annual.go | `widgets.SpecSection` + `widgets.NewSectionNav` |  |
| rptaFactorRow | reports_annual.go | `kit.Meter` |  |
| rptaIndex | reports_annual.go | `widgets.NewSectionNav` |  |
| rptaToolbar | reports_annual.go | `widgets.Toolbar` + `widgets.PeriodPicker` |  |
| rptaFlowView | reports_sankey.go | `charts.Sankey` |  |
| reviewConfirmAll | review_surface.go | `widgets.Dialog` | An alert dialog, in place of the inline question |
| RuleRow | rules.go | `widgets.SortableList` + `widgets.RecordRow` |  |
| scoreRingNode | scorering.go | `charts.Gauge` | Ring |
| setupStepDots | setup.go | `widgets.Stepper` |  |
| smartBadge | smart_affordances.go | `widgets.Badge` |  |
| smartInsightCard | smart_card.go | `widgets.Card` |  |
| SmartSurface | smart_surface.go | `widgets.List` + `widgets.Card` |  |
| SpotlightHost | spotlight_host.go | `widgets.NewSpotlight` |  |
| subShareBar | subscriptions_screen.go | `kit.Meter` | One share of a total, so a single bar |
| ThemeEditor | theme_editor.go | `widgets.Form` + `kit.ColorField` + `ds.Bind` |  |
| TaskRow | todo.go | `widgets.RecordRow` + `widgets.SortableList` |  |
| todoHub | todo_widget.go | `widgets.Tabs` + `widgets.Board` + `widgets.Calendar` |  |
| sparklineSVG | transaction_edit_form.go | `charts.Sparkline` |  |
| receiptThumb | transaction_edit_form.go | `h.Img` |  |
| txnCalCalendar | transactions_calendar.go | `widgets.Calendar` |  |
| txnCalWeekHeader | transactions_calendar.go | `widgets.Calendar` | WeekLabel |
| txnCalWeekTotal | transactions_calendar.go | `widgets.Calendar` | Week slot |
| txnDateScope | transactions_scopebar.go | `widgets.PeriodPicker` + `widgets.DateRangePicker` |  |
| txnToolbarCustomFilter | transactions_tiles.go | `widgets.FilterBar` |  |
| txnReceiptPreviewOverlay | transactions_widget.go | `widgets.Dialog` | With h.Img; Widgets#173 tracks a full viewer |
| txnTableRegion | transactions_widget.go | `widgets.DataTable` |  |
| txnRowSelectionCell | transactions_widget.go | `widgets.DataTable` | Selection |
| txnCategoryBreakdownComponent | txn_countline.go | `charts.ShareBar` + `widgets.Popover` | OnPick filters by category |
| txnFollowUpChip | txn_followup.go | `widgets.HoverCard` |  |
| txnScheduledGhostRow | txn_nomatch.go | `widgets.List` + `widgets.RecordRow` | Shown above the ledger, not as rows in it |
| txnScheduledTableRow | txn_nomatch.go | `widgets.List` + `widgets.RecordRow` | Shown above the ledger, not as rows in it |
| txnSelectAllHeader | txn_selectall_header.go | `widgets.DataTable` | Selection |
| VisualBuilder | widget_builder.go | `widgets.NodeEditor` |  |
| vbCanvas | widget_builder.go | `widgets.NodeEditor` |  |
| vbNodeBox | widget_builder.go | `widgets.NodeEditor` |  |
| vbInspector | widget_builder.go | `widgets.NodeEditor` | Details slot |
| vbSegBar | widget_builder.go | `charts.ShareBar` |  |
| workflowRow | workflows.go | `widgets.RecordRow` + `widgets.FlowSteps` |  |
| cloudSetupView | cloud_views.go | `widgets.Form` |  |
| customPageRow | custompagesnav.go | `widgets.NavRail` + `widgets.SortableList` |  |
| dataHealthCard | datahealth_section.go | `widgets.Card` |  |
| DeepLinkFocusHost | deeplinkfocus.go | none | App code: scroll to the row and flash it |
| staleDatasetBanner | save_failure_banner.go | `widgets.Banner` |  |
| scrollMemoryHost | scrollmemory.go | none | App code: router scroll memory |
| notifySettings | settings.go | `widgets.List` + `kit.Switch` + `widgets.StatusPipeline` |  |
| widgetColorRow | settings.go | `kit.ColorField` |  |
| globalSettingsForm | settings.go | `widgets.Tabs` |  |
| settingsTabBody | settings.go | `widgets.Tabs` + `widgets.List` |  |
| memberChip | settings.go | `kit.Chip` |  |
| mobileTabItem | shell.go | `widgets.BottomBar` |  |
| ScrollToTopButton | shell.go | `widgets.NewBackToTop` |  |
| Sidebar | shell.go | `widgets.NavRail` |  |
| navItem | shell.go | `widgets.NavRail` |  |
| TopBar | shell.go | `widgets.NavBar` |  |
| MuzakToggle | shell.go | `kit.Button` | Pressed state. The audio stays app code |
| SyncPulse | syncpulse.go | `widgets.Icon` + `widgets.Tooltip` | The state stays app code |
| Toast | toast.go | `widgets.NewToaster` |  |
| TxnEditHost | txnedithost.go | `widgets.Dialog` + `widgets.Form` |  |
| UpdatedStamp | updatedstamp.go | `kit.RelativeTime` |  |
| WorkspaceSwitcher | wsswitcher.go | `widgets.Menu` |  |

## Stays app code

These have no widget and need none: sync state, background music, speech recognition, scroll memory and jumping to a linked row.

# Component map

What replaces each CashFlux component in the move from GoWebComponents to GoWebFrameWerks. Checked against GoWebFrameWidgets v0.15.3.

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
| `stopgap.BottomBar` | Phone navigation at the bottom edge | [Widgets#179](https://github.com/monstercameron/GoWebFrameWidgets/issues/179) |
| `stopgap.TargetMeter` | Budget and goal bars with a pace marker | [Widgets#180](https://github.com/monstercameron/GoWebFrameWidgets/issues/180) |
| `stopgap.ShareBar` | Breakdown and pledge bars | [Widgets#181](https://github.com/monstercameron/GoWebFrameWidgets/issues/181) |
| `stopgap.ShowMore` | Capped lists in cards | [Widgets#182](https://github.com/monstercameron/GoWebFrameWidgets/issues/182) |
| `stopgap.SectionNav` | The index on Net worth and Reports | [Widgets#183](https://github.com/monstercameron/GoWebFrameWidgets/issues/183) |
| `stopgap.BackToTop` | Back-to-top button | [Widgets#184](https://github.com/monstercameron/GoWebFrameWidgets/issues/184) |
| `stopgap.RelativeTime` | "Updated 4 minutes ago" | [Widgets#185](https://github.com/monstercameron/GoWebFrameWidgets/issues/185) |
| `stopgap.Spotlight` | "It's over here" from Help and the assistant | [Widgets#186](https://github.com/monstercameron/GoWebFrameWidgets/issues/186) |
| `stopgap.CalcField` | Amount fields that do sums | [Widgets#187](https://github.com/monstercameron/GoWebFrameWidgets/issues/187) |
| `stopgap.FlowSteps` | Workflow diagram, in place of Mermaid | [Widgets#188](https://github.com/monstercameron/GoWebFrameWidgets/issues/188) |
| `stopgap.MonthGrid` | Transactions calendar with week totals | [Widgets#189](https://github.com/monstercameron/GoWebFrameWidgets/issues/189) |
| `stopgap.ThemeScope` | Theme editor | [Widgets#190](https://github.com/monstercameron/GoWebFrameWidgets/issues/190) |
| `stopgap.Markdown` | Assistant answers and custom page text | [Werks#197](https://github.com/monstercameron/GoWebFrameWerks/issues/197) |

When an issue ships, move the callers to the real widget and delete our version.

## Shared components

| Component | Replacement | Note |
|---|---|---|
| ActionButton | `kit.Button` |  |
| Calendar | `widgets.Calendar` | For a week total, use stopgap.MonthGrid |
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
| ExpandableList | `stopgap.ShowMore` |  |
| Field | `kit.TextField` | Labels, hints and errors are part of every kit field |
| AmountField | `stopgap.CalcField` | kit.CurrencyField where sums are not wanted |
| FilterToolbar | `widgets.FilterBar` + `kit.SearchField` |  |
| FindingRow | `widgets.RecordRow` |  |
| FlipPanel | `widgets.Dialog` | The flip itself goes; use widgets.Drawer for long forms on phones |
| PortalFlipPanel | `widgets.Dialog` | Portals by default |
| Icon | `widgets.Icon` | v0.15.3 has 13 symbols; more ship in v0.16.0. Draw the rest as inline SVG |
| InlineEditForm | `widgets.RecordRow` | Edit slot |
| TextInput | `kit.TextField` |  |
| NumberInput | `kit.NumberField` |  |
| TextAreaInput | `kit.TextField` | Multiline |
| Checkbox | `kit.Checkbox` |  |
| MoneyInput | `stopgap.CalcField` | kit.CurrencyField where sums are not wanted |
| Combobox | `kit.Combobox` |  |
| KebabMenu | `widgets.Menu` | IconOnly |
| KeyValue | `widgets.Descriptions` |  |
| Mermaid | `stopgap.FlowSteps` | Workflow diagram. The who-owes-whom diagram becomes a list. Drops mermaid.min.js |
| MeterBar | `kit.Meter` | stopgap.TargetMeter when it has a pace marker |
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

## Page components mapped by hand

| Component | File | Replacement | Note |
|---|---|---|---|
| accountForwardLine | accounts_forward.go | `charts.Line` |  |
| sparklineFigure | accounts_groups.go | `charts.Sparkline` |  |
| acctRowSpecs | accounts_row.go | `kit.Meter` + `widgets.Descriptions` |  |
| acctLiquidityFooter | accounts_tiles.go | `stopgap.ShareBar` |  |
| artifactRow | artifacts.go | `widgets.RecordRow` |  |
| AssistantHub | assistant.go | `widgets.Tabs` |  |
| BillsSmartForm | bills_smart.go | `widgets.Dialog` + `widgets.Form` |  |
| coverAllBannerButton | budgets_coverall.go | `kit.Button` |  |
| flexMeterBar | budgets_flex.go | `stopgap.TargetMeter` |  |
| budgetGlanceRow | budgets_glance.go | `stopgap.TargetMeter` |  |
| budgetIncomeAllocation | budgets_income_alloc.go | `stopgap.ShareBar` | Going over income is its own part, coloured by Tone |
| budgetRecurringBody | budgets_recurring.go | `stopgap.ShareBar` + `widgets.List` |  |
| budgetHeroGlance | budgets_summary.go | `stopgap.ShareBar` + `widgets.StatGrid` | Coloured by Tone |
| CategoryRow | categories.go | `widgets.Tree` + `widgets.RecordRow` |  |
| categoryPickerComponent | categorypicker.go | `widgets.TreeSelect` |  |
| creditScoreRing | credit.go | `charts.Gauge` | Ring |
| customTile | custompage.go | `widgets.DashboardGrid` |  |
| cpImageArtifact | custompage.go | `h.Img` |  |
| dashboardController | dashboard.go | `widgets.DashboardGrid` |  |
| dashGridSkeleton | dashboard.go | `widgets.Skeleton` |  |
| breakdownFrame | dashboard.go | `stopgap.ShareBar` | OnPick opens the transactions |
| cashFlowFrame | dashboard.go | `charts.Bar` |  |
| ImageImportCard | documents_image_import.go | `widgets.FileDrop` |  |
| contribHistoryBar | goals_contrib_history.go | `stopgap.TargetMeter` | The plan is the tick |
| goalImageBannerView | goals_image.go | `h.Img` |  |
| goalContribSlider | goals_planplus.go | `kit.Slider` |  |
| goalPledgeBar | goals_planplus.go | `stopgap.ShareBar` |  |
| goalSummaryWidget | goals_tiles.go | `stopgap.ShareBar` + `widgets.StatGrid` | Coloured by Tone |
| healthMeterBar | health.go | `stopgap.TargetMeter` |  |
| healthRing | health.go | `charts.Gauge` | Ring |
| healthContribBar | health_analysis.go | `stopgap.ShareBar` | Coloured by Tone |
| Insights | insights.go | `widgets.Conversation` + `stopgap.Markdown` | Answers go in ConversationMessage.Render |
| asstVoiceButton | insights.go | `kit.Button` | Writes speech into the Draft signal. Speech recognition stays app code |
| memberAvatar | members.go | `widgets.Avatar` |  |
| nwsBridge | networth_bridge.go | `charts.Waterfall` |  |
| nwsIndex | networth_detail.go | `stopgap.SectionNav` |  |
| nwsSides | networth_sides.go | `charts.RangeBand` |  |
| nwsPaceRail | networth_sides.go | `widgets.Timeline` | Milestones in order, with the months between them |
| nwsStrip | networth_sides.go | `stopgap.ShareBar` |  |
| notifSurfaceShell | notifications.go | `widgets.Tabs` |  |
| rhyTideline | recurring_tideline.go | `charts.Combo` | Event marks for pay days and bills |
| reportController | reports_annual.go | `widgets.SpecSection` + `stopgap.SectionNav` |  |
| rptaFactorRow | reports_annual.go | `kit.Meter` |  |
| rptaIndex | reports_annual.go | `stopgap.SectionNav` |  |
| rptaToolbar | reports_annual.go | `widgets.Toolbar` + `widgets.PeriodPicker` |  |
| rptaFlowView | reports_sankey.go | `charts.Sankey` |  |
| reviewConfirmAll | review_surface.go | `widgets.Dialog` | An alert dialog, in place of the inline question |
| RuleRow | rules.go | `widgets.SortableList` + `widgets.RecordRow` |  |
| scoreRingNode | scorering.go | `charts.Gauge` | Ring |
| setupStepDots | setup.go | `widgets.Stepper` |  |
| smartBadge | smart_affordances.go | `widgets.Badge` |  |
| smartInsightCard | smart_card.go | `widgets.Card` |  |
| SmartSurface | smart_surface.go | `widgets.List` + `widgets.Card` |  |
| SpotlightHost | spotlight_host.go | `stopgap.Spotlight` |  |
| subShareBar | subscriptions_screen.go | `kit.Meter` | One share of a total, so a single bar |
| ThemeEditor | theme_editor.go | `widgets.Form` + `kit.ColorField` + `stopgap.ThemeScope` |  |
| TaskRow | todo.go | `widgets.RecordRow` + `widgets.SortableList` |  |
| todoHub | todo_widget.go | `widgets.Tabs` + `widgets.Board` + `widgets.Calendar` |  |
| sparklineSVG | transaction_edit_form.go | `charts.Sparkline` |  |
| receiptThumb | transaction_edit_form.go | `h.Img` |  |
| txnCalCalendar | transactions_calendar.go | `stopgap.MonthGrid` |  |
| txnCalWeekHeader | transactions_calendar.go | `stopgap.MonthGrid` | WeekLabel |
| txnCalWeekTotal | transactions_calendar.go | `stopgap.MonthGrid` | Week slot |
| txnDateScope | transactions_scopebar.go | `widgets.PeriodPicker` + `widgets.DateRangePicker` |  |
| txnToolbarCustomFilter | transactions_tiles.go | `widgets.FilterBar` |  |
| txnReceiptPreviewOverlay | transactions_widget.go | `widgets.Dialog` | With h.Img; Widgets#173 tracks a full viewer |
| txnTableRegion | transactions_widget.go | `widgets.DataTable` |  |
| txnRowSelectionCell | transactions_widget.go | `widgets.DataTable` | Selection |
| txnCategoryBreakdownComponent | txn_countline.go | `stopgap.ShareBar` + `widgets.Popover` | OnPick filters by category |
| txnFollowUpChip | txn_followup.go | `widgets.HoverCard` |  |
| txnScheduledGhostRow | txn_nomatch.go | `widgets.List` + `widgets.RecordRow` | Shown above the ledger, not as rows in it |
| txnScheduledTableRow | txn_nomatch.go | `widgets.List` + `widgets.RecordRow` | Shown above the ledger, not as rows in it |
| txnSelectAllHeader | txn_selectall_header.go | `widgets.DataTable` | Selection |
| VisualBuilder | widget_builder.go | `widgets.NodeEditor` |  |
| vbCanvas | widget_builder.go | `widgets.NodeEditor` |  |
| vbNodeBox | widget_builder.go | `widgets.NodeEditor` |  |
| vbInspector | widget_builder.go | `widgets.NodeEditor` | Details slot |
| vbSegBar | widget_builder.go | `stopgap.ShareBar` |  |
| workflowRow | workflows.go | `widgets.RecordRow` + `stopgap.FlowSteps` |  |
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
| mobileTabItem | shell.go | `stopgap.BottomBar` |  |
| ScrollToTopButton | shell.go | `stopgap.BackToTop` |  |
| Sidebar | shell.go | `widgets.NavRail` |  |
| navItem | shell.go | `widgets.NavRail` |  |
| TopBar | shell.go | `widgets.NavBar` |  |
| MuzakToggle | shell.go | `kit.Button` | Pressed state. The audio stays app code |
| SyncPulse | syncpulse.go | `widgets.Icon` + `widgets.Tooltip` | The state stays app code |
| Toast | toast.go | `widgets.NewToaster` |  |
| TxnEditHost | txnedithost.go | `widgets.Dialog` + `widgets.Form` |  |
| UpdatedStamp | updatedstamp.go | `stopgap.RelativeTime` |  |
| WorkspaceSwitcher | wsswitcher.go | `widgets.Menu` |  |

## Stays app code

These have no widget and need none: sync state, background music, speech recognition, scroll memory and jumping to a linked row.

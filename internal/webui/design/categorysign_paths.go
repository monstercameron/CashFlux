// SPDX-License-Identifier: MIT

package design

// categorySigns holds all 45 household category glyphs on the 24x24 grid, reusing existing
// pictures from signs.go and choicesigns.go where they match.
var categorySigns = map[string]categoryPic{
	// Reused existing pictures (keep their existing hover animation under reduced motion).
	"bank":        {picture: picBank},
	"debt":        {picture: picDebt},
	"health":      {picture: picHealth},
	"home":        {path: IconHome},
	"investments": {picture: picInvestments},
	"other":       {picture: picCategories},
	"refund":      {picture: picUndo},
	"savings":     {picture: picNetWorth},
	"work":        {picture: picToolbox},

	// Food & drink.
	"groceries":  {path: "M4 6h2l2.2 10h9.3l1.8-7H7M9.5 20a1 1 0 1 0 0-.1M17 20a1 1 0 1 0 0-.1"},
	"eating-out": {path: "M6 4v7a2 2 0 0 0 4 0V4M8 11v9M16 4c-1.5 2-2 4.5-2 7h3v9"},
	"coffee":     {path: "M5 9h11v6a4 4 0 0 1-4 4H9a4 4 0 0 1-4-4zM16 10.5h2a2 2 0 0 1 0 4h-2M8 5v1.5M12 4.5v2"},

	// Housing & utilities.
	"rent":     {path: "M7.5 14a3.5 3.5 0 1 1 3.5-3.5c0 1.4-.8 2.6-2 3.1L19 20M15 17.5l2-2M17 19l2-2"},
	"power":    {path: "M13.5 3.5 6 13h5.5L10.5 20.5 18 11h-5.5z"},
	"water":    {path: "M12 3.5s6 6.8 6 11a6 6 0 0 1-12 0c0-4.2 6-11 6-11z"},
	"phone":    {path: "M7 3.5h10a1.5 1.5 0 0 1 1.5 1.5v14a1.5 1.5 0 0 1-1.5 1.5H7A1.5 1.5 0 0 1 5.5 19V5A1.5 1.5 0 0 1 7 3.5zM11 17.5h2"},
	"internet": {path: "M4 10a12 12 0 0 1 16 0M7 13.5a7.5 7.5 0 0 1 10 0M10 17a3 3 0 0 1 4 0M12 19.5v.1"},
	"garden":   {path: "M12 20.5v-8M12 12.5c0-3.5-2.5-6-6-6 0 3.5 2.5 6 6 6M12 10.5c0-3.5 2.5-6 6-6 0 3.5-2.5 6-6 6M7 20.5h10"},
	"tools":    {path: "M14.5 5.5a4 4 0 0 0-4.8 5.2L5 15.4 8.6 19l4.7-4.7a4 4 0 0 0 5.2-4.8l-2.3 2.3-2.5-2.5z"},
	"cleaning": {path: "M9 4h6M10.5 4v3l-4.5 4.5V19a1.5 1.5 0 0 0 1.5 1.5h9A1.5 1.5 0 0 0 18 19v-7.5L13.5 7V4M6.5 14h11"},

	// Getting around & travel.
	"car":     {path: "M5 13.5 7 8h10l2 5.5V18h-2v-1.5H7V18H5zM4 13.5h16M8 15.5h.1M16 15.5h.1"},
	"fuel":    {path: "M5 20V5.5A1.5 1.5 0 0 1 6.5 4H13a1.5 1.5 0 0 1 1.5 1.5V20M3.5 20h12.5M7 8h5.5M14.5 9l3.5 2.5V17a1.5 1.5 0 0 0 3 0v-5l-2-2"},
	"transit": {path: "M6 5h12v11.5H6zM6 11h12M8.5 19.5l1.5-3M15.5 19.5l-1.5-3M9 14h.1M15 14h.1"},
	"travel":  {path: "M3.5 15 12 12l5-6.5 1.8.8L15.5 12l4.5 1.5-1 1.5-4.5-.8-2.5 5-1.5-.5 1-5L5 16.5z"},

	// Health & personal care.
	"medicine": {path: "M9 15 15 9M7.5 11.5l5-5a3.5 3.5 0 0 1 5 5l-5 5a3.5 3.5 0 0 1-5-5z"},
	"fitness":  {path: "M4 9.5v5M7 7.5v9M17 7.5v9M20 9.5v5M7 12h10"},
	"beauty":   {path: "M12 3.5 13.8 9l5.7 1.8-5.7 1.8L12 18.5l-1.8-5.9-5.7-1.8L10.2 9zM18.5 16.5l.6 2 2 .6-2 .6-.6 2-.6-2-2-.6 2-.6z"},

	// Life & household.
	"clothes":  {path: "M9 5 5.5 7.5 4 11l3 1.2V19h10v-6.8l3-1.2-1.5-3.5L15 5a3 3 0 0 1-6 0z"},
	"children": {path: "M12 8a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5M7.5 10.5h9M12 8v7M9 20.5l3-5.5 3 5.5"},
	"pets":     {path: "M7.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3M16.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3M12 8a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3M8 15.5c0-2 1.8-3.5 4-3.5s4 1.5 4 3.5c0 2-1.5 3.5-4 3.5s-4-1.5-4-3.5z"},
	"gifts":    {path: "M4.5 9.5h15v3.5h-15zM6 13v7h12v-7M12 9.5V20M12 9.5C9 9.5 7.5 8 7.5 6.5a2 2 0 0 1 4 0c0 .8.2 2 .5 3M12 9.5c3 0 4.5-1.5 4.5-3a2 2 0 0 0-4 0c0 .8-.2 2-.5 3"},
	"donation": {path: "M12 13.5S6.5 10.5 6.5 7a2.8 2.8 0 0 1 5.5-1 2.8 2.8 0 0 1 5.5 1c0 3.5-5.5 6.5-5.5 6.5zM4 17.5h10.5c1.5 0 2.5-.8 3.5-2l2-1.5M4 20h11"},
	"shopping": {path: "M5.5 8h13l-1 12h-11zM8.5 8V6.5a3.5 3.5 0 0 1 7 0V8"},

	// Learning & fun.
	"education":     {path: "M3 9.5 12 5l9 4.5-9 4.5zM7 11.5v5c2 2 8 2 10 0v-5M21 9.5v6"},
	"books":         {path: "M5 5.5h5a2 2 0 0 1 2 2V19a2 2 0 0 0-2-1.5H5zM19 5.5h-5a2 2 0 0 0-2 2V19a2 2 0 0 1 2-1.5h5z"},
	"music":         {path: "M9 17.5V6.5l10-2v11M9 17.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0M19 15.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0"},
	"films":         {path: "M4 5.5h16v13H4zM8.5 5.5v13M15.5 5.5v13M4 10h4.5M4 14.5h4.5M15.5 10H20M15.5 14.5H20"},
	"games":         {path: "M6.5 9h11a3.5 3.5 0 0 1 3.3 4.6l-1 3.2A2 2 0 0 1 16 17l-1.5-2h-5L8 17a2 2 0 0 1-3.8-.2l-1-3.2A3.5 3.5 0 0 1 6.5 9zM7.5 12h3M9 10.5v3M15.5 11.5h.1M17.5 13h.1"},
	"subscriptions": {path: "M19 10a7 7 0 0 0-12.5-3.5L4.5 9M4.5 5v4h4M5 14a7 7 0 0 0 12.5 3.5L19.5 15M19.5 19v-4h-4"},
	"party":         {path: "M5 20 10.5 6.5l7 7zM14.5 5.5l1-1.5M18 7.5l2-.5M18.5 11l1.5 1M8 12.5l3.5 3.5"},

	// Money & tax.
	"insurance":    {path: "M12 3.5 5 6.5V12c0 4.2 3 7.3 7 8.5 4-1.2 7-4.3 7-8.5V6.5zM9 12l2 2 4-4"},
	"taxes":        {path: "M6 3.5h12v17l-2-1.5-2 1.5-2-1.5-2 1.5-2-1.5-2 1.5zM9 8h6M9 12h6M9 16h3.5"},
	"salary":       {path: "M4 7.5h16v9H4zM12 9.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5M7 12h.1M17 12h.1"},
	"bonus":        {path: "M12 3.5l2.5 5 5.5.8-4 3.9.9 5.5-4.9-2.6-4.9 2.6.9-5.5-4-3.9 5.5-.8z"},
	"other-income": {path: "M12 4v10M8 10.5l4 4 4-4M4.5 16.5V20h15v-3.5"},
}

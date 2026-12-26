// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/lookback"
)

var wednesday = known{today: day(3, 18), weekStart: time.Monday, base: "USD"}

func TestUnderstanding(t *testing.T) {
	days := func(a, b time.Time) lookback.Period { return lookback.Period{From: a, To: b} }
	for text, want := range map[string]struct {
		topic topic
		words []string
		days  lookback.Period
	}{
		"How much did we spend on dining out last month?": {onSpent, []string{"dining"}, days(day(2, 1), day(2, 28))},
		"how much did we spend on 🍕?":                     {onSpent, []string{"🍕"}, lookback.Period{}},
		"What did I spend yesterday":                      {onSpent, nil, days(day(3, 17), day(3, 17))},
		"What did I spend this week":                      {onSpent, nil, days(day(3, 16), day(3, 22))},
		"spending in January":                             {onSpent, nil, days(day(1, 1), day(1, 31))},
		"How much can I safely spend?":                    {topic: onSpendable},
		"What is left to spend":                           {topic: onSpendable},
		"Which bills are coming up this month?":           {onBills, nil, days(day(3, 1), day(3, 31))},
		"What's our net worth":                            {topic: onWorth},
		"how is the vacation goal going":                  {onGoals, []string{"vacation"}, lookback.Period{}},
		"what are my subscriptions":                       {topic: onSubscriptions},
		"what's on my to-do list?":                        {topic: onTasks},
		"which bills are due today":                       {onBills, nil, days(day(3, 18), day(3, 18))},
		"how much is left for groceries":                  {onSpendable, []string{"groceries"}, lookback.Period{}},
		"how much is left of the food budget":             {onBudgets, []string{"food"}, lookback.Period{}},
		"how much cash do we have left":                   {onSpendable, []string{"cash"}, lookback.Period{}},
		"is anything unusual?":                            {topic: onFindings},
		"balance of the savings account":                  {onAccounts, []string{"savings"}, lookback.Period{}},
		"What was our largest purchase last month?":       {onLargest, nil, days(day(2, 1), day(2, 28))},
		"the most expensive purchase this year":           {onLargest, nil, days(day(1, 1), day(12, 31))},
		"our biggest expense for groceries":               {onLargest, []string{"groceries"}, lookback.Period{}},
		"show me the last few transactions":               {topic: onLatest},
		"what have we bought lately":                      {topic: onBought},
		"my latest payments and income":                   {onBought, []string{"and", "income"}, lookback.Period{}},
		"how is our financial health":                     {topic: onHealth},
		"how much did we spend on health":                 {onSpent, []string{"health"}, lookback.Period{}},
		"how much did the biggest spending category get":  {onSpent, []string{"biggest", "category"}, lookback.Period{}},
		// Questions the chat of the first app understood.
		"What is my balance?":                                 {topic: onAccounts},
		"WHAT IS MY BALANCE":                                  {topic: onAccounts},
		"how much do I have right now":                        {topic: onAccounts},
		"What's in my account today?":                         {onAccounts, nil, days(day(3, 18), day(3, 18))},
		"Show me my checking balance":                         {onAccounts, []string{"checking"}, lookback.Period{}},
		"NET WORTH please":                                    {topic: onWorth},
		"What am I free to spend?":                            {topic: onSpendable},
		"Is it safe to spend money this week?":                {onSpendable, nil, days(day(3, 16), day(3, 22))},
		"Show me upcoming bills":                              {topic: onBills},
		"What bills are due soon?":                            {topic: onBills},
		"What's due this week?":                               {onBills, nil, days(day(3, 16), day(3, 22))},
		"What payments are due this month?":                   {onBills, nil, days(day(3, 1), day(3, 31))},
		"Show me my goal progress":                            {topic: onGoals},
		"How close am I to our trip goal?":                    {onGoals, []string{"trip"}, lookback.Period{}},
		"Give me a goal status update":                        {topic: onGoals},
		"How close am I to my vacation target?":               {onGoals, []string{"vacation"}, lookback.Period{}},
		"Am I over budget?":                                   {topic: onBudgets},
		"How are my budgets doing?":                           {topic: onBudgets},
		"How are my budgets for November 2026?":               {onBudgets, nil, days(day(11, 1), day(11, 30))},
		"How are my budgets for March?":                       {onBudgets, nil, days(day(3, 1), day(3, 31))},
		"What subscriptions am I paying for?":                 {topic: onSubscriptions},
		"How am I doing financially this year?":               {onHealth, nil, days(day(1, 1), day(12, 31))},
		"What was my biggest expense?":                        {topic: onLargest},
		"What did I spend the most on?":                       {topic: onMost},
		"which category did we spend the most on last month?": {onMost, nil, days(day(2, 1), day(2, 28))},
		"where did we spend the most":                         {onMost, []string{"where"}, lookback.Period{}},
		"how much can we spend at most":                       {onSpendable, []string{"most"}, lookback.Period{}},
		"Show me my total assets":                             {topic: onWorth},
		"What is my overall financial position right now?":    {topic: onWorth},
		"What did I buy recently?":                            {topic: onBought},
		"How much did I spend on groceries?":                  {onSpent, []string{"groceries"}, lookback.Period{}},
		"How much did I spend on dining yesterday?":           {onSpent, []string{"dining"}, days(day(3, 17), day(3, 17))},
		"My spending on entertainment this month":             {onSpent, []string{"entertainment"}, days(day(3, 1), day(3, 31))},
		"spent on coffee and snacks":                          {onSpent, []string{"coffee", "and", "snacks"}, lookback.Period{}},
		"How much have I spent on fuel this quarter?":         {onSpent, []string{"fuel", "quarter"}, lookback.Period{}},
		"How much can I spend without going over budget?":     {onSpendable, []string{"without", "going", "budget"}, lookback.Period{}},
		"What is the weather like today?":                     {}, "tell me something interesting": {}, "1234 5678": {}, "Where did my money go last month?": {},
		// Nobody knows what these ask for.
		"hello there": {}, "tell me a joke": {}, "": {},
	} {
		got := understand(text, wednesday)
		if got.topic != want.topic || !slices.Equal(got.words, want.words) || got.days != want.days || got.timed != (want.days != lookback.Period{}) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

func TestTwoTimesAreNoTime(t *testing.T) {
	if got := understand("what did we spend yesterday and last month", wednesday); got.topic != "" {
		t.Errorf("%+v", got)
	}
}

func TestUnderstandingAPrice(t *testing.T) {
	for text, want := range map[string]struct {
		price int64
		month time.Time
	}{
		"can we afford a $300 bike by December":  {30000, day(12, 1)},
		"Can I afford $1,250.50?":                {125050, time.Time{}},
		"can we afford 300 dollars next month":   {30000, day(4, 1)},
		"can we afford a $300 bike in January":   {30000, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		"could we afford a new sofa for $900":    {90000, time.Time{}},
		"Can I afford $1,200":                    {120000, time.Time{}},
		"Can we afford $3,500 in 6 months":       {350000, day(9, 1)},
		"Can I afford $100 in 1 month":           {10000, day(4, 1)},
		"Can I afford $800 by Dec":               {80000, day(12, 1)},
		"Can I afford $1,500 by Dec 2027":        {150000, time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC)},
		"CAN I AFFORD $200 IN 2 MONTHS":          {20000, day(5, 1)},
		"Can I spend $200 today?":                {20000, time.Time{}},
		"Can I spend more than $200 on food?":    {},
		"Did I spend $200 today?":                {},
		"can we afford it":                       {},
		"can we afford $300 a month":             {},
		"can we afford $300 and $400":            {},
		"can we afford a loan of $300":           {},
		"can we afford $300 without the bills":   {},
		"can we afford 30% of $300":              {},
		"can we afford $300 in May or in June":   {},
		"can we afford one big shiny red $5 bus": {},
	} {
		got := understand(text, wednesday)
		if (got.topic == onAfford) != (want.price > 0) || got.price.Amount != want.price || !got.month.Equal(want.month) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

func TestNamesWithAnAnd(t *testing.T) {
	name := named("Coffee & Snacks")
	for text, want := range map[string]bool{"coffee and snacks": true, "coffee snacks": true, "coffee or snacks": false, "coffee and tea": false, "coffee": false} {
		if sameWords(name, split(text)) != want {
			t.Errorf("%q", text)
		}
	}
}

func TestSuggestionsThatNeedTheService(t *testing.T) {
	for _, kind := range []FactKind{StartBudget, StartFinding, StartCredit, SayWorth} {
		if got := means(Fact{Kind: kind, Name: "x"}, wednesday); got.topic != "" {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	if got := means(Fact{Kind: StartAfford, Amount: usd(5), Day: day(3, 1)}, wednesday); !got.month.IsZero() {
		t.Errorf("%+v", got)
	}
}

func TestUnderstandingSpanish(t *testing.T) {
	days := func(a, b time.Time) lookback.Period { return lookback.Period{From: a, To: b} }
	for text, want := range map[string]struct {
		topic topic
		words []string
		days  lookback.Period
	}{
		"¿Qué facturas vencen?":                       {topic: onBills},
		"¿Qué facturas pendientes tengo?":             {topic: onBills},
		"¿Cuánto puedo gastar?":                       {topic: onSpendable},
		"¿Cuánto gastamos este mes?":                  {onSpent, nil, days(day(3, 1), day(3, 31))},
		"¿Cuánto gasté ayer?":                         {onSpent, nil, days(day(3, 17), day(3, 17))},
		"¿Cuánto gastamos el mes pasado?":             {onSpent, nil, days(day(2, 1), day(2, 28))},
		"¿Cuánto gastamos en enero?":                  {onSpent, nil, days(day(1, 1), day(1, 31))},
		"¿Cómo van mis presupuestos?":                 {topic: onBudgets},
		"¿Cuál es mi patrimonio neto?":                {topic: onWorth},
		"¿Qué suscripciones tengo?":                   {topic: onSubscriptions},
		"¿Cómo va mi salud financiera?":               {topic: onHealth},
		"¿Qué tareas pendientes tengo?":               {topic: onTasks},
		"¿Hay algo inusual?":                          {topic: onFindings},
		"¿Cómo van mis metas?":                        {topic: onGoals},
		"¿Cuál es el saldo de mis cuentas?":           {topic: onAccounts},
		"How much do I owe?":                          {topic: onDebt},
		"How much do we owe on the mortgage?":         {onDebt, []string{"mortgage"}, lookback.Period{}},
		"¿Cuánto debo?":                               {topic: onDebt},
		"¿Cuánto debemos en total?":                   {topic: onDebt},
		"¿En qué gastamos más este mes?":              {onMost, nil, days(day(3, 1), day(3, 31))},
		"¿En qué gastamos más?":                       {topic: onMost},
		"¿Cuál fue la compra más grande de este mes?": {onLargest, nil, days(day(3, 1), day(3, 31))},
		"Cuanto puedo gastar":                         {topic: onSpendable},
		"¿Cuánto dinero tengo?":                       {topic: onAccounts},
		"¿Cuánto hemos gastado este año?":             {onSpent, nil, days(day(1, 1), day(12, 31))},
		"¿Cuáles son los últimos movimientos?":        {topic: onLatest},
		"¿Hay facturas atrasadas?":                    {topic: onBills},
	} {
		got := understand(text, wednesday)
		if got.topic != want.topic || !slices.Equal(got.words, want.words) || got.days != want.days || got.timed != (want.days != lookback.Period{}) {
			t.Errorf("%q: got %+v, want topic=%q words=%v days=%+v", text, got, want.topic, want.words, want.days)
		}
	}
	for text, want := range map[string]struct {
		price int64
		month time.Time
	}{
		"¿Puedo comprar una bici de $300?":                 {30000, time.Time{}},
		"¿Podemos pagar 300 dólares el próximo mes?":       {30000, day(4, 1)},
		"¿Puedo comprar una bici de $300 para diciembre?":  {30000, day(12, 1)},
		"¿Puedo gastar $200 hoy?":                          {20000, time.Time{}},
		"¿Podemos permitirnos un sofá de $900?":            {90000, time.Time{}},
		"can I afford 300$?":                               {30000, time.Time{}},
		"can I afford 300 $?":                              {30000, time.Time{}},
		"¿Puedo pagar 300 $?":                              {30000, time.Time{}},
		"¿Podemos permitirnos un alquiler de $900 al mes?": {},
		"¿Puedo pagar $300 cada mes?":                      {},
		"¿Puedo pagar 300$ cada mes?":                      {},
		"¿Podemos permitirnos un préstamo de $300?":        {},
		"¿Puedo pagar $200 más cada semana?":               {},
	} {
		got := understand(text, wednesday)
		if (got.topic == onAfford) != (want.price > 0) || got.price.Amount != want.price || !got.month.Equal(want.month) {
			t.Errorf("%q: got %+v, want price=%d month=%v", text, got, want.price, want.month)
		}
	}
}

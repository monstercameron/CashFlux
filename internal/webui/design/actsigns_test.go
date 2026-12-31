// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// A button shows what its first words say, and the longest beginning counts.
func TestAButtonHasTheSignOfItsWords(t *testing.T) {
	for label, want := range map[string]sign{
		"Add account":              {glyph: glyph.Plus},
		"Not now":                  {glyph: glyph.Clock},
		"Not sure":                 {picture: picHelp},
		"Not this one":             {glyph: glyph.Close},
		"Debts":                    {glyph: glyph.ArrowRight},
		"Ask":                      {glyph: glyph.Chat},
		"Save":                     {glyph: glyph.Check},
		"Save a backup":            {glyph: glyph.Download},
		"Show payments":            {glyph: glyph.Eye},
		"Show 3 more":              {picture: picMore},
		"12 more":                  {picture: picMore},
		"Undo":                     {picture: picUndo},
		"Set a passcode":           {picture: picLock},
		"Saved sign-in":            {picture: picLock},
		"Archive":                  {glyph: glyph.Folder},
		"Change categories":        {glyph: glyph.Edit},
		"Other category":           {picture: picCategories},
		"Leave out of reports":     {picture: picHidden},
		"Hide":                     {picture: picHidden},
		"Hide from the menu":       {picture: picHidden},
		"Always file it like this": {glyph: glyph.Branch},
		"Make it a transfer":       {picture: picMove},
		"This was not a transfer":  {glyph: glyph.Close},
		"Save as template":         {glyph: glyph.Copy},
		"Take the category off":    {glyph: glyph.Close},
		"Unlink":                   {glyph: glyph.Close},
		"Open the account":         {glyph: glyph.ArrowRight},
		"Emergency fund":           {picture: picShield},
		"Trip":                     {picture: picTrip},
		"Yearly bill":              {picture: picYear},
		"Does not apply":           {picture: picBeside},
		"Allocate something":       {},
		"Addis Ababa":              {},
		"":                         {},
	} {
		got := actSign(label)
		if got == nil {
			got = &sign{}
		}
		if got.glyph != want.glyph || got.picture != want.picture {
			t.Errorf("%q has another sign", label)
		}
	}
}

// One beginning stands for one thing, so no words are in the table twice.
func TestNoWordsHaveTwoSigns(t *testing.T) {
	for _, table := range [][]labelSign{actSigns, choiceSigns} {
		seen := map[string]bool{}
		for _, act := range table {
			for tag, list := range act.words {
				for _, words := range list {
					if seen[tag+words] {
						t.Errorf("%s: %q has two signs", tag, words)
					}
					seen[tag+words] = true
				}
			}
		}
	}
}

// Another language has its own words. Its pronouns can be a part of them.
func TestSignsOfButtonsInSpanish(t *testing.T) {
	SetLanguage("es")
	t.Cleanup(func() { SetLanguage("en") })
	for label, want := range map[string]*picture{
		"Deshacer":                     picUndo,
		"Devolverlo":                   picUndo,
		"Mostrar 3 más":                picMore,
		"Unirlas":                      picMerge,
		"Otra categoría":               picCategories,
		"Dejar fuera de los informes":  picHidden,
		"Ocultar":                      picHidden,
		"Convertirlo en transferencia": picMove,
		"No lo sé":                     picHelp,
		"Fondo de emergencia":          picShield,
		"Viaje":                        picTrip,
		"Factura anual":                picYear,
		"No se aplica":                 picBeside,
		"Acceso guardado":              picLock,
		"Página":                       nil,
	} {
		got := actSign(label)
		if got == nil {
			got = &sign{}
		}
		if got.picture != want {
			t.Errorf("%q has another sign", label)
		}
	}
	for label, want := range map[string]*glyph.Symbol{
		"Añadir cuenta":            glyph.Plus,
		"Abrirlo":                  glyph.ArrowRight,
		"Deudas":                   glyph.ArrowRight,
		"Preguntar":                glyph.Chat,
		"Ahora no":                 glyph.Clock,
		"No":                       glyph.Close,
		"No era una transferencia": glyph.Close,
		"Quitar la categoría":      glyph.Close,
		"Clasificarlo siempre así": glyph.Branch,
		"Guardar como plantilla":   glyph.Copy,
		"Posponer…":                glyph.Clock,
	} {
		if got := actSign(label); got == nil || got.glyph != want {
			t.Errorf("%q has another sign", label)
		}
	}
}

// What a button does has one sign, whatever language the person reads it in.
func TestAButtonHasTheSameSignInBothLanguages(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en") })
	for english, c := range map[string]struct {
		spanish string
		want    sign
	}{
		// A bin deletes. What is only taken off a page or a list has a cross.
		"Clear history":        {"Borrar el historial", sign{glyph: glyph.Trash}},
		"Throw away":           {"Descartar importación", sign{glyph: glyph.Trash}},
		"Take off":             {"Quitar de aquí", sign{glyph: glyph.Close}},
		"Take off Home":        {"Quitar de Inicio", sign{glyph: glyph.Close}},
		"Take it off the list": {"Quitar de la lista", sign{glyph: glyph.Close}},
		"Take out of plan":     {"Sacar del plan", sign{glyph: glyph.Close}},
		"Leave setup":          {"Salir de la configuración", sign{glyph: glyph.Close}},
		"Not this time":        {"Esta vez no", sign{glyph: glyph.Close}},
		// What stays as it is, or is agreed to, has a tick.
		"Leave as is":                  {"Dejar así", sign{glyph: glyph.Check}},
		"Stay open":                    {"Seguir abierto", sign{glyph: glyph.Check}},
		"All are still right":          {"Todos siguen bien", sign{glyph: glyph.Check}},
		"It is done":                   {"Está hecha", sign{glyph: glyph.Check}},
		"Still right":                  {"Sigue bien", sign{glyph: glyph.Check}},
		"I still have it":              {"Todavía la tengo", sign{glyph: glyph.Check}},
		"Finish December 2026":         {"Terminar diciembre de 2026", sign{glyph: glyph.Check}},
		"Finish goal":                  {"Cerrar meta", sign{glyph: glyph.Check}},
		"It was a one-time thing":      {"Fue algo de una sola vez", sign{glyph: glyph.Check}},
		"No day":                       {"Sin día", sign{glyph: glyph.Close}},
		"Go over past transactions":    {"Repasar movimientos anteriores", sign{glyph: glyph.Eye}},
		"Workflows in Studio":          {"Automatizaciones en Estudio", sign{glyph: glyph.Refresh}},
		"3 more things to look at":     {"3 cosas más que mirar", moreSign},
		"Studio":                       {"Estudio", sign{glyph: glyph.Edit}},
		"Taxes":                        {"Impuestos", sign{glyph: glyph.File}},
		"Sell":                         {"Vender", sign{picture: picMove}},
		"Cards":                        {"Tarjetas", sign{picture: picDebt}},
		"Work out another debt":        {"Calcular otra deuda", sign{picture: picDebt}},
		"Goals":                        {"Metas", sign{picture: picGoals}},
		"Money by account":             {"Dinero por cuenta", sign{picture: picAccounts}},
		"I cancelled this":             {"Ya la cancelé", sign{glyph: glyph.Check}},
		"Expect this from now on":      {"Contar con esto a partir de ahora", sign{glyph: glyph.Check}},
		"Settle this debt":             {"Corregir esta deuda", sign{glyph: glyph.Check}},
		"Set the amount":               {"Fijar el importe", sign{glyph: glyph.Edit}},
		"Set targets":                  {"Fijar objetivos", sign{glyph: glyph.Edit}},
		"Set to your usual ($100)":     {"Ajustar a tu gasto habitual ($100)", sign{glyph: glyph.Edit}},
		"Restore points":               {"Puntos de restauración", sign{picture: picUndo}},
		"View activity":                {"Ver actividad", sign{glyph: glyph.Eye}},
		"What it may see":              {"Lo que puede ver", sign{glyph: glyph.Eye}},
		"Worth a look":                 {"Para echar un vistazo", sign{glyph: glyph.Eye}},
		"Look for duplicates":          {"Buscar duplicados", sign{glyph: glyph.Search}},
		"Which plan":                   {"Qué plan", sign{glyph: glyph.Chat}},
		"Ask the browser":              {"Pedírselo al navegador", sign{glyph: glyph.Chat}},
		"Report a problem":             {"Informar de un problema", sign{glyph: glyph.Send}},
		"Run now":                      {"Ejecutar ahora", sign{glyph: glyph.ArrowRight}},
		"Reports":                      {"Informes", sign{glyph: glyph.Chart}},
		"Transactions":                 {"Movimientos", sign{picture: picTransactions}},
		"Holdings":                     {"Inversiones que contiene", sign{picture: picInvestments}},
		"Investments":                  {"Inversiones", sign{picture: picInvestments}},
		"Balance or market adjustment": {"Ajuste de saldo o mercado", sign{glyph: glyph.Chart}},
		"Money back":                   {"Dinero devuelto", sign{picture: picUndo}},
		"Suggest icons with Smart+":    {"Sugerir iconos con Smart+", sign{glyph: glyph.Chat}},
		"It did not come":              {"Esta vez no", sign{glyph: glyph.Close}},
		"Back up now":                  {"Hacer copia ahora", sign{glyph: glyph.Download}},
		"Arrange tiles":                {"Ordenar recuadros", sign{picture: picOwn}},
		"Share out free money":         {"Repartir dinero libre", sign{picture: picAllocate}},
	} {
		for language, label := range map[string]string{"en": english, "es": c.spanish} {
			SetLanguage(language)
			if got := actSign(label); got == nil || *got != c.want {
				t.Errorf("%s: %q has another sign", language, label)
			}
		}
	}
}

// Two arrows stood before Transactions in the menu and before "Move money" right beside it on Home, and meant
// two things.
func TestMovingMoneyHasASignOfItsOwn(t *testing.T) {
	moves := actSign("Move money")
	if moves == nil {
		t.Fatal("moving money has no sign")
	}
	for address, page := range signs {
		if page.picture == moves.picture {
			t.Errorf("%s has the sign of moving money", address)
		}
	}
}

func TestNothingFoundWrapsLongWordsInsideEmptyState(t *testing.T) {
	got := strings.ReplaceAll(css.RenderGlobalCSS(formSigns()), " ", "")
	for _, want := range []string{
		`[data-nothing-found]:is(div,h1,h2,h3,p)`,
		`min-inline-size:0`,
		`max-inline-size:100%`,
		`overflow-wrap:anywhere`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("formSigns missing %q in:\n%s", want, got)
		}
	}
}

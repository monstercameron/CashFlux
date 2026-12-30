// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// The pictures of what buttons do, where Widgets has no glyph.
var (
	picUndo  = &picture{"undo", []signPart{{path: "M9 5 4.5 9.5 9 14M4.5 9.5H14a5 5 0 0 1 0 10h-3", x: 14, y: 14, move: away("translateX(-2px)", signBrisk, signNow)}}}
	picBack  = &picture{"back", []signPart{{path: "m15 5-7 7 7 7", move: away("translateX(-3px)", signBrisk, signNow)}}}
	picMore  = &picture{"more", []signPart{{path: "m5 9 7 7 7-7", move: away("translateY(3px)", signBrisk, signNow)}}}
	picMerge = &picture{"merge", []signPart{{path: "M5 4c0 5 7 4 7 9", move: drawn(signNow)}, {path: "M19 4c0 5-7 4-7 9", move: drawn(signNow)}, {path: "M12 13v7M9 17l3 3 3-3", move: drawn(afterBeat)}}}
	picSort  = &picture{"sort", []signPart{{path: "M4 6h10", move: drawn(signNow)}, {path: "M4 12h7", move: drawn(afterStep)}, {path: "M4 18h4", move: drawn(afterBeat)}, {path: "M18 5v14M15 16l3 3 3-3", move: away("translateY(2px)", signBrisk, signNow)}}}
	picLock  = &picture{"lock", []signPart{{path: "M5.5 11h13v9h-13zM12 14.5v2"}, {path: "M8.5 11V8a3.5 3.5 0 0 1 7 0v3", x: 8.5, y: 11, move: away("translateY(-2px)", signBrisk, signNow)}}}
	picPause = &picture{"pause", []signPart{{path: "M8.5 5v14M15.5 5v14", x: 12, y: 12, move: away("scale(0.85, 1)", signBrisk, signNow)}}}
)

// labelSign is a sign for the labels that begin with one of its words.
type labelSign struct {
	sign sign
	// words are by the language they are in.
	words map[string][]string
}

// actSigns say what a button does with a sign, by the first words of its label. The longest beginning counts,
// so that "not now" is not a refusal. One thing has one sign on every page.
var actSigns = []labelSign{
	{heartSign, map[string][]string{
		"en": {"add to favorites", "remove from favorites"},
		"es": {"añadir a favoritos", "quitar de favoritos"},
	}},
	{sign{glyph: glyph.Plus}, map[string][]string{
		"en": {"add", "new", "make", "build", "start new", "enter", "another", "from a receipt"},
		"es": {"añadir", "nuevo", "nueva", "crear", "escribir", "anotar otro", "otra", "otro", "a partir de un recibo", "empezar una nueva", "empezar otra", "empezar de cero", "de un recibo", "convertir"},
	}},
	{sign{glyph: glyph.Edit}, map[string][]string{
		"en": {"your own fields", "edit", "rename", "change", "correct", "name", "write", "say", "set", "answer", "put it right", "enter the", "other amount", "another amount", "more details", "studio"},
		"es": {"tus propios campos", "tus campos", "editar", "ajustar", "cambiar", "renombrar", "cambiar el nombre", "corregir", "poner nombre", "poner un nombre", "escribir el", "escribir la", "decir", "responder", "poner", "poner bien", "más detalles", "otro importe", "fijar", "escribir los", "escribir las", "escribir una frase", "indicar", "configurar", "estudio"},
	}},
	{sign{glyph: glyph.Trash}, map[string][]string{
		"en": {"delete", "erase", "throw", "remove", "clear history"},
		"es": {"eliminar", "borrar", "quitar", "tirar", "descartar importación"},
	}},
	{sign{glyph: glyph.Check}, map[string][]string{
		"en": {"looks right", "it has arrived", "save", "keep", "done", "finish", "yes", "got it", "mark", "tick", "use", "this", "that", "confirm", "already", "all are", "accept", "choose", "count", "it is", "settle", "everything", "apply", "check in", "stay open", "leave as", "expect", "i cancelled this", "still right", "i still have it", "it was"},
		"es": {"parece correcto", "ha llegado", "está bien", "guardar", "conservar", "dejar", "hecho", "listo", "terminar", "sí", "entendido", "marcar", "usar", "este", "esta", "ese", "esa", "confirmar", "ya", "aceptar", "elegir", "contar", "es", "son", "saldar", "aplicar", "registrar", "soy", "ahorrar", "volver a usar", "seguir mirando", "seguir abierto", "todos siguen bien", "sigue bien", "todavía la tengo", "corregir esta deuda", "está hecha", "fue", "cerrar meta"},
	}},
	{sign{glyph: glyph.CheckCircle}, map[string][]string{
		"en": {"select", "payments"},
		"es": {"seleccionar", "pagos"},
	}},
	{sign{glyph: glyph.Close}, map[string][]string{
		"en": {"clear", "cancel", "close", "stop", "dismiss", "no", "not", "leave", "skip", "forget", "unlink", "untick", "give them up", "ignore", "give up", "it does not", "it did not", "does not", "disconnect", "turn off", "sign out", "take the category off", "take off", "take it off", "take it out", "take out", "take out of", "this was not a transfer"},
		"es": {"vaciar", "cancelar", "cerrar", "detener", "parar", "descartar", "no", "omitir", "olvidar", "desenlazar", "quitar el enlace", "desmarcar", "renunciar", "ignorar", "desconectar", "desactivar", "cerrar sesión", "limpiar", "borrar la búsqueda", "este pago no", "excluir", "quitar filtros", "quitar los filtros", "desvincular", "quitar la categoría", "quitar de aquí", "quitar de inicio", "quitar de la lista", "sacar del", "separar", "salir", "sin día", "esta vez no"},
	}},
	{sign{glyph: glyph.Clock}, map[string][]string{
		"en": {"today", "in a month", "not now", "later", "remind", "decide later", "snooze", "history", "tomorrow", "in a week", "next month"},
		"es": {"hoy", "en un mes", "dentro de un mes", "ahora no", "más tarde", "recordar", "recordármelo", "decidir más tarde", "decidir después", "posponer", "historial", "mañana", "en una semana", "dentro de una semana", "el mes que viene", "el próximo mes"},
	}},
	{sign{glyph: glyph.Refresh}, map[string][]string{
		"en": {"try", "retry", "again", "reload", "refresh", "update", "ask again", "check again", "check for", "look again", "sync", "workflows"},
		"es": {"intentar", "intentarlo", "reintentar", "probar", "volver a intentar", "volver a cargar", "actualizar", "preguntar otra vez", "volver a preguntar", "comprobar otra vez", "comprobar de nuevo", "volver a comprobar", "buscar cambios", "mirar otra vez", "sincronizar", "recargar", "cargar de nuevo", "cargar otra vez", "automatizaciones"},
	}},
	{sign{picture: picUndo}, map[string][]string{
		"en": {"undo", "restore", "bring", "put back", "reopen", "reset", "take back", "take it back", "take an import", "take this import", "start over", "start again", "back to the standard", "restore points", "money back"},
		"es": {"deshacer", "restaurar", "recuperar", "traer", "devolver", "reabrir", "restablecer", "retirar", "volver a empezar", "empezar de nuevo", "volver al estándar", "volver a lo estándar", "volver a abrir", "volver a poner", "volver a mostrar", "anular", "puntos de restauración", "dinero devuelto"},
	}},
	{sign{picture: picBack}, map[string][]string{
		"en": {"back"},
		"es": {"volver", "atrás"},
	}},
	{sign{glyph: glyph.Eye}, map[string][]string{
		"en": {"things to check", "show", "see", "view", "look", "preview", "details", "worth", "read", "what", "review", "why", "whose", "check", "sort them", "go over"},
		"es": {"cosas que comprobar", "cosas por revisar", "cosas por comprobar", "mostrar", "ver", "mirar", "vista previa", "detalles", "leer", "qué", "revisar", "por qué", "de quién", "comprobar", "ordenarlos", "ordenarlas", "consultar", "lo que puede ver", "repasar", "para echar un vistazo"},
	}},
	{sign{picture: picHelp}, map[string][]string{
		"en": {"how", "help", "not sure"},
		"es": {"cómo", "ayuda", "no lo sé"},
	}},
	{sign{glyph: glyph.ArrowRight}, map[string][]string{
		"en": {"it does not add up", "open", "go", "start", "continue", "next", "all", "full", "turn on", "resume", "try a payment", "decide", "more to", "debts", "run"},
		"es": {"no cuadra", "abrir", "ir", "empezar", "continuar", "seguir", "siguiente", "toda", "activar", "reanudar", "probar un pago", "decidir", "todo", "todos", "todas", "más para empezar", "deudas", "ejecutar"},
	}},
	{sign{glyph: glyph.Download}, map[string][]string{
		"en": {"download", "export", "save a backup", "back up"},
		"es": {"descargar", "exportar", "guardar una copia de seguridad", "hacer una copia de seguridad", "hacer copia de seguridad", "guardar antes una copia", "hacer copia ahora", "hacer una copia ahora", "hacer una copia de seguridad ahora"},
	}},
	{sign{glyph: glyph.Upload}, map[string][]string{
		"en": {"import", "upload", "attach", "choose a file", "choose file", "choose another file"},
		"es": {"importar", "adjuntar", "elegir un archivo", "elegir archivo", "elegir otro archivo", "subir un archivo", "subir archivo"},
	}},
	{sign{glyph: glyph.File}, map[string][]string{
		"en": {"print", "create a report", "full report", "report", "taxes"},
		"es": {"imprimir", "crear un informe", "informe", "informe completo", "impuestos"},
	}},
	{sign{glyph: glyph.Folder}, map[string][]string{
		"en": {"groups", "files", "file", "archive", "keep a copy in files"},
		"es": {"grupos", "archivos", "archivar", "guardar una copia en archivos", "clasificar"},
	}},
	{sign{picture: picHidden}, map[string][]string{
		"en": {"hide", "leave out of reports"},
		"es": {"ocultar", "dejar fuera"},
	}},
	{sign{glyph: glyph.Copy}, map[string][]string{
		"en": {"templates", "copy", "duplicate", "duplicates", "make a copy", "save as template"},
		"es": {"plantillas", "copiar", "duplicar", "duplicados", "hacer una copia", "guardar como plantilla"},
	}},
	{sign{glyph: glyph.Share}, map[string][]string{
		"en": {"share"},
		"es": {"compartir", "repartir otra vez"},
	}},
	{sign{glyph: glyph.Link}, map[string][]string{
		"en": {"link", "connect", "match"},
		"es": {"enlazar", "conectar", "conciliar", "asociar", "vincular"},
	}},
	{sign{glyph: glyph.Chat}, map[string][]string{
		"en": {"ask", "which", "new conversation", "suggest"},
		"es": {"preguntar", "cuál", "cuáles", "qué plan", "qué puedo", "nueva conversación", "pedir", "pedírselo", "conversación nueva", "sugerir"},
	}},
	{sign{glyph: glyph.Send}, map[string][]string{
		"en": {"send", "report a problem"},
		"es": {"enviar", "informar de un problema"},
	}},
	{sign{glyph: glyph.Bell}, map[string][]string{
		"en": {"tell", "all notifications", "notify"},
		"es": {"avisar", "avísame", "todos los avisos", "notificar"},
	}},
	{sign{glyph: glyph.Search}, map[string][]string{
		"en": {"search", "find", "look for"},
		"es": {"buscar", "encontrar"},
	}},
	{sign{glyph: glyph.Calendar}, map[string][]string{
		"en": {"bills & recurring", "plan", "calendar", "time", "month", "schedule"},
		"es": {"facturas y pagos fijos", "planificar", "calendario", "mes", "programar", "periodo"},
	}},
	{sign{glyph: glyph.Branch}, map[string][]string{
		"en": {"split", "separate", "rules", "always file it like this"},
		"es": {"dividir", "separar por moneda", "reglas", "clasificarlo siempre así"},
	}},
	{sign{picture: picMerge}, map[string][]string{
		"en": {"merge", "count as one", "combine"},
		"es": {"unir", "contar como uno", "contar como una", "combinar"},
	}},
	{sign{picture: picSort}, map[string][]string{
		"en": {"sort", "order", "by day", "by"},
		"es": {"ordenar", "orden", "por día", "por"},
	}},
	{sign{picture: picLock}, map[string][]string{
		"en": {"lock", "unlock", "set a passcode", "change passcode", "sign in", "saved sign-in", "save pin"},
		"es": {"bloquear", "desbloquear", "poner un código", "cambiar el código", "cambiar código", "iniciar sesión", "acceso guardado", "entrar", "guardar pin", "guardar el pin"},
	}},
	{sign{picture: picShield}, map[string][]string{"en": {"emergency fund"}, "es": {"fondo de emergencia"}}},
	{sign{picture: picTrip}, map[string][]string{"en": {"trip"}, "es": {"viaje"}}},
	{sign{picture: picYear}, map[string][]string{"en": {"yearly bill"}, "es": {"factura anual"}}},
	// Not a cross, which says "No".
	{sign{picture: picBeside}, map[string][]string{"en": {"does not apply"}, "es": {"no se aplica"}}},
	{sign{picture: picPause}, map[string][]string{
		"en": {"pause"},
		"es": {"pausar", "poner en pausa"},
	}},
	{sign{picture: picSettings}, map[string][]string{
		"en": {"customize", "filters", "filter", "options", "page settings", "settings", "exchange rates"},
		"es": {"personalizar", "filtros", "filtrar", "opciones", "ajustes", "ajustes de la página", "tipos de cambio"},
	}},
	{sign{picture: picOwn}, map[string][]string{
		"en": {"arrange", "tiles"},
		"es": {"organizar", "ordenar recuadros", "colocar", "recuadros"},
	}},
	{sign{picture: picTransactions}, map[string][]string{"en": {"transactions", "these transactions"}, "es": {"movimientos", "estos movimientos"}}},
	{sign{picture: picMove}, map[string][]string{
		"en": {"move", "transfer", "exchange", "enter transfer", "make it a transfer", "sell"},
		"es": {"mover", "transferir", "transferencia", "escribir la transferencia", "subir", "bajar", "dejarla para", "dejarlo para", "anotar transferencia", "convertirlo en transferencia", "vender"},
	}},
	{sign{picture: picDebt}, map[string][]string{
		"en": {"pay", "record", "buy", "cards", "work out another debt"},
		"es": {"pagar", "anotar", "comprar", "tarjetas", "calcular otra deuda"},
	}},
	{sign{picture: picAllocate}, map[string][]string{
		"en": {"spare money", "round-ups", "share out", "give", "set aside", "put"},
		"es": {"dinero de sobra", "dinero libre", "redondeos", "dinero disponible", "repartir", "dar", "apartar", "apartado"},
	}},
	{sign{picture: picCategories}, map[string][]string{
		"en": {"category", "categories", "change category", "choose category", "other category"},
		"es": {"categoría", "categorías", "cambiar categoría", "cambiar la categoría", "elegir categoría", "elegir una categoría", "otra categoría"},
	}},
	{sign{picture: picBank}, map[string][]string{"en": {"banks", "saving accounts"}, "es": {"bancos", "cuentas de ahorro"}}},
	{sign{picture: picAccounts}, map[string][]string{"en": {"money by account"}, "es": {"dinero por cuenta"}}},
	{sign{picture: picGoals}, map[string][]string{"en": {"targets", "goals"}, "es": {"objetivos", "metas"}}},
	{sign{picture: picInvestments}, map[string][]string{"en": {"holdings", "investments"}, "es": {"inversiones que contiene", "inversiones"}}},
	{sign{glyph: glyph.Chart}, map[string][]string{"en": {"compare", "reports", "balance or market adjustment"}, "es": {"comparar", "informes", "ajuste de saldo"}}},
	{moreSign, map[string][]string{"en": {"more"}, "es": {"más", "cosas más"}}},
}

var moreSign = sign{picture: picMore}

// actSign finds the sign for a label, or nil when none of the words fits.
func actSign(label string) *sign {
	label = strings.ToLower(strings.TrimLeft(label, "0123456789.,+ ")) + " "
	if strings.HasSuffix(label, " more ") || strings.HasSuffix(label, " más ") {
		return &moreSign // "Show 3 more"
	}
	return signIn(actSigns, label)
}

// signIn finds the sign with the longest beginning of a label.
func signIn(list []labelSign, label string) *sign {
	label = strings.ToLower(label) + " "
	var found *sign
	longest := 0
	for i := range list {
		for _, words := range list[i].words[Language()] {
			if len(words) > longest && strings.HasPrefix(label, words) && endsWord(label[len(words):]) {
				found, longest = &list[i].sign, len(words)
			}
		}
	}
	return found
}

// attached are the pronouns a language writes on the end of a verb: "abrirlo" is "open it".
var attached = map[string][]string{"es": {"los", "las", "les", "lo", "la", "le"}}

// endsWord reports whether a word ends where the rest begins, apart from a pronoun.
func endsWord(rest string) bool {
	for _, pronoun := range append(attached[Language()], "") {
		if after, ok := strings.CutPrefix(rest, pronoun); ok {
			if first, _ := utf8.DecodeRuneInString(after); !unicode.IsLetter(first) {
				return true
			}
		}
	}
	return false
}

// signFor draws the sign of a label, and another one when the label changes. It is nil without a sign.
func signFor(ctx context.Context, label kit.Text) func(context.Context) h.Node {
	text := label.Getter(ctx)
	if actSign(text(rx.Untracked())) == nil {
		return nil
	}
	return func(context.Context) h.Node {
		return h.Key(func(t *rx.Track) *sign { return actSign(text(t)) }, func(ctx context.Context, s *sign) h.Node {
			if s == nil {
				return h.Fragment()
			}
			return s.draw(ctx, glyph.AnimSpecial, glyph.OnHover)
		})
	}
}

// Button is kit.Button with a sign before its words that says what it does. A button that has a sign, only a
// sign, or two states keeps what it has.
func Button(ctx context.Context, o kit.ButtonOpts) h.Node {
	if o.Leading == nil && o.Icon == "" && !o.IconOnly && o.Pressed == nil {
		o.Leading = signFor(ctx, o.Label)
	}
	if o.Variant == kit.Ghost {
		o.Attrs = append(slices.Clone(o.Attrs), h.Data("ghost", ""))
	}
	return kit.Button(ctx, o)
}

// withSign gives an action the sign of its words, and marks ghost actions for High Contrast edges.
func withSign(ctx context.Context, action widgets.Action) widgets.Action {
	if action.Leading == nil && action.Icon == "" {
		action.Leading = signFor(ctx, action.Label)
	}
	if action.Variant == kit.Ghost {
		action.Attrs = append(slices.Clone(action.Attrs), h.Data("ghost", ""))
	}
	return action
}

// WithSigns gives each action the sign of its words, for a widget that draws the buttons itself.
func WithSigns(ctx context.Context, list []widgets.Action) []widgets.Action {
	if len(list) == 0 {
		return nil
	}
	out := make([]widgets.Action, len(list))
	for i, action := range list {
		out[i] = withSign(ctx, action)
	}
	return out
}

// Panel is widgets.Panel with a sign on each button.
func Panel(ctx context.Context, o widgets.PanelOpts) h.Node {
	o.HeaderActions, o.Actions = WithSigns(ctx, o.HeaderActions), WithSigns(ctx, o.Actions)
	return widgets.Panel(ctx, o)
}

// EmptyState is widgets.EmptyState with a sign on each button.
func EmptyState(ctx context.Context, o widgets.EmptyOpts) h.Node {
	o.Actions = WithSigns(ctx, o.Actions)
	return widgets.EmptyState(ctx, o)
}

var nothingFoundStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("min-inline-size: 0; max-inline-size: 100%; overflow-wrap: anywhere"))
}}

// NothingFound is the EmptyState of a search or a filter that leaves nothing. It comes while somebody types, so a
// screen reader says it.
func NothingFound(ctx context.Context, o widgets.EmptyOpts) h.Node {
	return h.Div(h.Role("status"), h.Aria("live", "polite"), h.Attr("data-nothing-found", ""), nothingFoundStyle.Sheet(), EmptyState(ctx, o))
}

// Conversation is widgets.Conversation with a sign on its send and stop buttons.
func Conversation(ctx context.Context, o widgets.ConversationOpts) h.Node {
	if o.SendLeading == nil && !o.SendLabel.Zero() {
		o.SendLeading = signFor(ctx, o.SendLabel)
	}
	if o.CancelLeading == nil && !o.CancelLabel.Zero() {
		o.CancelLeading = signFor(ctx, o.CancelLabel)
	}
	return widgets.Conversation(ctx, o)
}

// formSigns are the signs of the buttons a form draws itself, which take none: a tick to save and a cross to
// give up. A form that leads on has a pointer instead of the tick. They are drawn with lines, because there is no element to put a picture in.
func formSigns() []css.GlobalRule {
	const (
		save   = `form button[type="submit"]:not(:has(svg)):not([data-icon="true"])::before`
		goesOn = `[data-goes-on] ` + save
		giveUp = `form > div > button[type="button"]:not(:has(svg)):has(+ button[type="submit"])::before`
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, save, css.Decls(`content: ""; flex: none; box-sizing: border-box; inline-size: 0.45em; block-size: 0.85em; margin-inline: 0.25em; border: solid currentColor; border-width: 0 0.11em 0.11em 0; transform: translateY(-0.1em) rotate(45deg)`)),
		css.Global(css.LayerWhen, goesOn, css.Decls("inline-size: 0.6em; block-size: 0.6em; border-width: 0.11em 0.11em 0 0; transform: rotate(45deg)")),
		css.Global(css.LayerWhen, giveUp, css.Decls(`content: ""; flex: none; inline-size: 0.8em; block-size: 0.8em; margin-inline: 0.1em; background: currentColor; clip-path: polygon(8% 0, 50% 42%, 92% 0, 100% 8%, 58% 50%, 100% 92%, 92% 100%, 50% 58%, 8% 100%, 0 92%, 42% 50%, 0 8%)`)),
		// The cross is a background, which a system that chooses the colours takes away.
		css.GlobalMedia(css.LayerWhen, forced, giveUp, ownInk, css.Decls("background: ButtonText")),
		// widgets.EmptyState uses align-items: flex-start and overflow-wrap: break-word, which lets an
		// unbroken query expand the heading past a phone viewport unless descendants allow shrinking and breaking anywhere.
		css.Global(css.LayerWhen, `[data-nothing-found] :is(div, h1, h2, h3, p)`, css.Decls("min-inline-size: 0; max-inline-size: 100%; overflow-wrap: anywhere")),
	}
}

// SPDX-License-Identifier: MIT

package caticon

import (
	"slices"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/catname"
)

// rule maps whole-word English or Spanish phrases (accent-folded, lowercase) to a glyph name.
type rule struct {
	glyph   string
	phrases [][]string
}

// rules are checked in order so multi-word and more specific phrases win before broader words.
var rules = []rule{
	{"coffee", phrases("coffee shop", "cafe", "cafes", "cafeteria", "coffee", "espresso", "latte", "tea", "te", "matcha", "bakery", "panaderia", "pasteleria")},
	{"eating-out", phrases("eating out", "eat out", "fast food", "take out", "takeaway", "comida fuera", "restaurant", "restaurants", "restaurante", "restaurantes", "dining", "lunch", "dinner", "brunch", "breakfast", "almuerzo", "cena", "desayuno", "pizza", "sushi", "burger", "bar", "bares", "pub", "delivery", "domicilio", "meals", "meal", "snacks", "snack")},
	{"pets", phrases("pet food", "comida mascota", "comida para mascotas", "pet", "pets", "dog", "dogs", "cat", "cats", "vet", "veterinary", "veterinario", "veterinaria", "mascota", "mascotas", "perro", "perros", "gato", "gatos", "animal", "animales")},
	{"children", phrases("child care", "day care", "guarderia", "child", "children", "kids", "kid", "baby", "babies", "nino", "ninos", "nina", "ninas", "hijos", "hijo", "hija", "bebe", "bebes", "daycare", "school", "escuela", "colegio", "toys", "toy", "juguetes", "diapers", "panales")},
	{"medicine", phrases("pharmacy", "farmacia", "medicine", "medicina", "medicinas", "medication", "medicamentos", "prescription", "receta", "drugstore", "drugs", "pills", "pastillas", "vitamins", "vitaminas")},
	{"health", phrases("health insurance", "seguro medico", "seguro de salud", "health", "healthcare", "salud", "doctor", "doctors", "medico", "medicos", "dentist", "dental", "dentista", "hospital", "clinic", "clinica", "therapy", "terapia", "vision", "optical", "optica", "glasses", "gafas", "lentes")},
	{"fitness", phrases("gym", "gimnasio", "fitness", "workout", "yoga", "pilates", "sport", "sports", "deporte", "deportes", "swim", "pool", "piscina", "running", "tennis", "tenis", "cycling", "bicicleta", "crossfit")},
	{"insurance", phrases("car insurance", "home insurance", "life insurance", "seguro de coche", "seguro de auto", "seguro del hogar", "seguro de vida", "insurance", "seguro", "seguros", "policy", "poliza")},
	{"fuel", phrases("gas station", "estacion de servicio", "fuel", "gas", "gasoline", "gasolina", "diesel", "petrol", "combustible", "nafta", "ev charging", "recarga", "bencina")},
	{"transit", phrases("public transport", "transporte publico", "transit", "bus", "autobus", "metro", "subway", "train", "tren", "tram", "tranvia", "rail", "taxi", "uber", "lyft", "cab", "ferry", "commute", "transporte", "boleto", "pasaje", "peaje", "toll", "tolls", "parking", "estacionamiento", "aparcamiento")},
	{"car", phrases("transportation", "transport", "car payment", "auto loan", "coche", "auto", "autos", "car", "cars", "vehicle", "vehiculo", "truck", "camioneta", "moto", "motorcycle", "motocicleta", "tires", "neumaticos", "mechanic", "mecanico", "taller", "wash", "autolavado", "repairs", "repair", "reparacion", "reparaciones", "maintenance", "mantenimiento")},
	{"travel", phrases("travel", "viaje", "viajes", "flight", "flights", "vuelo", "vuelos", "airline", "aerolinea", "hotel", "hotels", "hoteles", "hostel", "airbnb", "vacation", "vacaciones", "holiday", "holidays", "luggage", "equipaje", "passport", "pasaporte", "resort", "cruise", "crucero", "tourism", "turismo")},
	{"internet", phrases("internet", "wifi", "broadband", "fiber", "fibra", "cable", "router", "banda ancha")},
	{"phone", phrases("cell phone", "mobile phone", "telefono movil", "phone", "phones", "telefono", "telefonos", "mobile", "movil", "celular", "celulares", "cellular", "telecom", "sim")},
	{"power", phrases("electric bill", "power bill", "factura de luz", "electric", "electricity", "electricidad", "power", "luz", "energy", "energia", "heating", "calefaccion", "utilities", "utility", "servicios", "suministros")},
	{"water", phrases("water bill", "factura de agua", "water", "agua", "sewer", "alcantarillado")},
	{"rent", phrases("rent", "renta", "alquiler", "lease", "arriendo", "arrendamiento", "mortgage", "hipoteca", "hoa", "comunidad")},
	{"home", phrases("home", "house", "casa", "hogar", "vivienda", "furniture", "muebles", "decor", "decoracion", "kitchen", "cocina", "bedroom", "dormitorio", "appliances", "electrodomesticos", "housing", "remodel", "reforma")},
	{"garden", phrases("garden", "gardening", "jardin", "jardineria", "lawn", "cesped", "plants", "plantas", "flowers", "flores", "nursery", "vivero", "seeds", "semillas", "yard", "patio")},
	{"tools", phrases("tools", "tool", "herramientas", "herramienta", "hardware", "ferreteria", "diy", "bricolaje", "workshop", "lumber", "madera", "paint", "pintura")},
	{"cleaning", phrases("cleaning", "limpieza", "laundry", "lavanderia", "detergent", "detergente", "soap", "jabon", "maid", "aseo", "housekeeping")},
	{"groceries", phrases("groceries", "grocery", "supermarket", "supermercado", "mercado", "market", "despensa", "comestibles", "food", "comida", "produce", "verduras", "frutas", "meat", "carne", "dairy", "lacteos", "pantry")},
	{"clothes", phrases("clothes", "clothing", "ropa", "apparel", "shoes", "shoe", "zapatos", "calzado", "jacket", "chaqueta", "coat", "abrigo", "dress", "vestido", "shirt", "camisa", "jeans", "pants", "pantalones", "fashion", "moda", "wardrobe")},
	{"beauty", phrases("beauty", "belleza", "hair", "haircut", "pelo", "cabello", "peluqueria", "barber", "barberia", "salon", "spa", "skincare", "makeup", "maquillaje", "cosmetics", "cosmeticos", "nails", "unas", "perfume")},
	{"gifts", phrases("gift", "gifts", "regalo", "regalos", "present", "presents", "birthday", "cumpleanos", "christmas", "navidad", "wedding", "boda", "anniversary", "aniversario")},
	{"party", phrases("party", "parties", "fiesta", "fiestas", "celebration", "celebracion", "concert", "concierto", "festival", "event", "events", "evento", "eventos", "nightlife", "club", "discoteca", "drinks", "copas", "wine", "vino", "beer", "cerveza")},
	{"education", phrases("education", "educacion", "tuition", "matricula", "college", "university", "universidad", "course", "courses", "curso", "cursos", "class", "classes", "clase", "clases", "lessons", "lecciones", "tutor", "tutoring", "training", "formacion", "workshop", "exam", "examen", "student", "estudiante")},
	{"books", phrases("book", "books", "libro", "libros", "bookstore", "libreria", "reading", "lectura", "magazine", "revista", "newspaper", "periodico", "ebook", "kindle", "comic", "comics")},
	{"music", phrases("music", "musica", "spotify", "song", "songs", "album", "guitar", "guitarra", "piano", "instrument", "instrumento", "audio", "headphones", "auriculares", "vinyl", "vinilo")},
	{"games", phrases("video games", "video game", "game", "games", "juego", "juegos", "gaming", "videojuego", "videojuegos", "videogame", "videogames", "xbox", "playstation", "nintendo", "steam", "puzzle", "boardgame")},
	{"films", phrases("entertainment", "entretenimiento", "ocio", "leisure", "fun", "diversion", "film", "films", "pelicula", "peliculas", "movie", "movies", "cine", "cinema", "theater", "theatre", "teatro", "netflix", "streaming", "series", "show", "shows", "video", "videos")},
	{"subscriptions", phrases("subscription", "subscriptions", "suscripcion", "suscripciones", "membership", "memberships", "membresia", "membresias", "software", "app", "apps", "saas", "cloud", "nube", "patreon", "newsletter")},
	{"donation", phrases("donation", "donations", "donacion", "donaciones", "charity", "caridad", "tithe", "diezmo", "ngo", "ong", "nonprofit", "giving", "solidaridad", "fundraiser")},
	{"taxes", phrases("tax", "taxes", "impuesto", "impuestos", "irs", "hacienda", "vat", "iva", "accounting", "contabilidad", "accountant", "contador", "license", "licencia", "fine", "multa")},
	{"bank", phrases("bank", "banco", "bancos", "banking", "bank fee", "comision", "fee", "fees", "comisiones", "atm", "cajero", "wire", "transfer", "transferencia", "check", "cheque")},
	{"debt", phrases("debt", "deuda", "deudas", "loan", "loans", "prestamo", "prestamos", "credit card", "tarjeta de credito", "credito", "credit", "student loan", "pago tarjeta", "installment", "cuota")},
	{"investments", phrases("investment", "investments", "investing", "gains", "ganancias", "inversion", "inversiones", "invest", "stocks", "stock", "acciones", "bolsa", "etf", "bond", "bonds", "bonos", "dividend", "dividends", "dividendo", "dividendos", "crypto", "cripto", "retirement", "jubilacion", "pension", "401k", "ira", "portfolio", "broker", "fondos")},
	{"savings", phrases("savings", "saving", "ahorro", "ahorros", "emergency fund", "fondo de emergencia", "reserve", "reserva", "deposit", "deposito", "piggy", "alcancia", "hucha")},
	{"bonus", phrases("bonus", "bonuses", "bono", "prima", "aguinaldo", "commission", "comision venta", "tip", "tips", "propina", "propinas", "award", "premio", "overtime", "horas extra")},
	{"refund", phrases("refund", "refunds", "reembolso", "reembolsos", "return", "returns", "devolucion", "devoluciones", "rebate", "cashback", "reintegro")},
	{"salary", phrases("salary", "sueldo", "salario", "wages", "wage", "paycheck", "pay", "nomina", "payroll", "ingreso", "ingresos", "income", "stipend", "estipendio", "allowance", "mesada")},
	{"work", phrases("work", "trabajo", "part time", "medio tiempo", "media jornada", "side hustle", "side projects", "side project", "projects", "proyectos", "office", "oficina", "business", "negocio", "freelance", "autonomo", "client", "cliente", "supplies", "material", "stationery", "papeleria", "printing", "imprenta", "coworking", "advertising", "publicidad", "marketing", "legal", "abogado", "abogada", "shipping", "envio", "postage", "correo")},
	{"shopping", phrases("shopping", "compras", "store", "tienda", "mall", "amazon", "retail", "general", "stuff", "misc", "miscellaneous", "varios")},
	{"other-income", phrases("interest", "interes", "intereses", "other income", "otros ingresos", "extra")},
}

// Guess returns a glyph name guessed deterministically from whole words in name (English or
// Spanish, ignoring case and accents), or empty when no keyword matches.
func Guess(name string) string {
	words := tokens(name)
	if len(words) == 0 {
		return ""
	}
	for _, r := range rules {
		if !Valid(r.glyph) {
			continue
		}
		for _, phrase := range r.phrases {
			if containsPhrase(words, phrase) {
				return r.glyph
			}
		}
	}
	return ""
}

func phrases(items ...string) [][]string {
	out := make([][]string, 0, len(items))
	for _, item := range items {
		if p := tokens(item); len(p) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// tokens folds accents and splits on anything that is not a letter or digit.
func tokens(text string) []string {
	plain := catname.Plain(text)
	return strings.FieldsFunc(plain, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// containsPhrase reports whether phrase appears as consecutive whole tokens in words.
func containsPhrase(words, phrase []string) bool {
	if len(phrase) == 0 || len(phrase) > len(words) {
		return false
	}
	for i := 0; i <= len(words)-len(phrase); i++ {
		if slices.Equal(words[i:i+len(phrase)], phrase) {
			return true
		}
	}
	return false
}

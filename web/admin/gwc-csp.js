// The four pieces of JavaScript GoWebComponents builds from text at runtime, as real
// code, so the pages can run under a Content-Security-Policy without 'unsafe-eval'.
//
// The framework calls eval() once and new Function() three times, always with fixed
// text. The functions below are that text, character for character. When eval or
// Function is asked for exactly one of them it gets the function; anything else goes to
// the browser's own eval or Function, which the policy refuses. So this allows nothing
// new: it only answers for code that is already in this file.
//
// Load it before wasm_exec.js. web/admin and web/portal hold identical copies, because
// each is served from its own folder. After a framework upgrade changes or adds such
// text, TestFrameworkRuntimeCodeIsPrecompiled (internal/server) fails.
(() => {
const helpers = [
(() => {
	if (!window.__gwcAttrRegister || !window.__gwcAttrFlush) {
		const refs = [];
		const hasWeakRef = typeof WeakRef === "function";
		const finalizer = typeof FinalizationRegistry === "function"
			? new FinalizationRegistry((id) => { refs[id] = undefined; })
			: null;
		let nextID = 1;
		window.__gwcAttrRegister = (node) => {
			const id = nextID++;
			refs[id] = hasWeakRef ? new WeakRef(node) : node;
			if (finalizer) { finalizer.register(node, id); }
			return id;
		};
		window.__gwcAttrFlush = (payload) => {
			let i = 0;
			const readNumber = () => {
				let value = 0;
				while (i < payload.length) {
					const code = payload.charCodeAt(i++);
					if (code === 58) { break; }
					value = value * 10 + code - 48;
				}
				return value;
			};
			while (i < payload.length) {
				const op = payload.charCodeAt(i++);
				const id = readNumber();
				const nameLength = readNumber();
				const valueLength = readNumber();
				const name = payload.slice(i, i + nameLength);
				i += nameLength;
				const value = payload.slice(i, i + valueLength);
				i += valueLength;
				const entry = refs[id];
				const node = hasWeakRef ? entry?.deref() : entry;
				if (!node) { continue; }
				if (op === 97) {
					node.setAttribute(name, value);
				} else if (op === 114) {
					node.removeAttribute(name);
				} else if (op === 116) {
					if (node.nodeType === 3) {
						node.nodeValue = name;
					} else if (name !== "" && node.firstChild && node.firstChild.nodeType === 3 && !node.firstChild.nextSibling) {
						node.firstChild.nodeValue = name;
					} else {
						node.textContent = name;
					}
				}
			}
		};
	}
	if (!window.__gwcRemoveFlush) {
		window.__gwcRemoveFlush = (...pairs) => {
			for (let i = 0; i + 1 < pairs.length; i += 2) {
				const parent = pairs[i];
				const child = pairs[i + 1];
				if (child && child.parentNode === parent) { child.remove(); }
			}
		};
	}
}),
];
const functions = [
(target, method, args) => {try { return { ok: true, value: target[method].apply(target, args) }; } catch (error) { return { ok: false, error: error }; }},
(fn, args) => {try { return { ok: true, value: fn.apply(undefined, args) }; } catch (error) { return { ok: false, error: error }; }},
(documentRef, ids) => {
			const result = {};
			for (const id of ids) {
				const value = documentRef.getElementById(id);
				if (value !== null && value !== undefined) {
					result[id] = value;
				}
			}
			return result;
		},
];

// A function's toString() is its exact source, so each one is its own key.
const evals = new Map(helpers.map((fn) => ["(" + fn + ")()", fn]));
const bodies = new Map(functions.map((fn) => [String(fn), fn]));
const nativeEval = window.eval;
window.eval = (source) => {
  const known = evals.get(source);
  return known ? known() : nativeEval(source);
};
const lookup = (args) => bodies.get("(" + args.slice(0, -1).join(", ") + ") => {" + args.at(-1) + "}");
window.Function = new Proxy(window.Function, {
  apply: (target, self, args) => lookup(args) || Reflect.apply(target, self, args),
  construct: (target, args, newTarget) => lookup(args) || Reflect.construct(target, args, newTarget),
});
})();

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
	const g = typeof window !== "undefined" ? window : globalThis;
	if (!g.__gwcBatchV2) {
		g.__gwcBatchV2 = true;
		const refs = [null];
		let tpl = null;
		const ensureTpl = () => {
			if (!tpl) { tpl = document.createElement("template"); }
			return tpl;
		};
		g.__gwcGetRef = (id) => refs[id] || null;
		g.__gwcAttrRegister = (node) => {
			refs.push(node);
			return refs.length - 1;
		};
		g.__gwcAttrRegisterBatch = (...nodes) => {
			const base = refs.length;
			for (let i = 0; i < nodes.length; i++) {
				refs.push(nodes[i]);
			}
			return base;
		};
		g.__gwcBindChildren = (parent, startIndex, count) => {
			if (!parent || count <= 0) { return 0; }
			let n = parent.firstChild;
			for (let s = 0; s < startIndex && n; s++) {
				n = n.nextSibling;
			}
			if (!n) { return 0; }
			const base = refs.length;
			let avail = 0;
			while (n && avail < count) {
				refs.push(n);
				avail++;
				n = n.nextSibling;
			}
			return base * 1048576 + avail;
		};
		g.__gwcBindChildrenByID = (parentID, startIndex, count) => {
			return g.__gwcBindChildren(refs[parentID], startIndex, count);
		};
		g.__gwcAppendHTML = (parent, html) => {
			if (!parent) { return false; }
			const t = ensureTpl();
			t.innerHTML = html;
			parent.appendChild(t.content);
			return true;
		};
		g.__gwcAppendHTMLByID = (parentID, html) => {
			return g.__gwcAppendHTML(refs[parentID], html);
		};
		g.__gwcRemoveTail = (parent, count) => {
			if (!parent) { return false; }
			if (count < 0) {
				parent.textContent = "";
				return true;
			}
			let rem = count;
			while (rem-- > 0 && parent.lastChild) {
				parent.lastChild.remove();
			}
			return true;
		};
		g.__gwcRemoveTailByID = (parentID, count) => {
			return g.__gwcRemoveTail(refs[parentID], count);
		};
		g.__gwcClearChildrenByID = (parentID) => {
			const parent = refs[parentID];
			if (parent) { parent.textContent = ""; }
		};
		g.__gwcAttrFlush = (payload) => {
			let i = 0;
			const len = payload.length;
			const readInt = () => {
				let c = payload.charCodeAt(i++);
				if (c < 64) { return c; }
				let v = c & 63;
				let shift = 6;
				do {
					c = payload.charCodeAt(i++);
					v |= (c & 63) << shift;
					shift += 6;
				} while (c >= 64);
				return v;
			};
			while (i < len) {
				const op = payload.charCodeAt(i++);
				if (op === 102) {
					refs[readInt()] = null;
					continue;
				}
				if (op === 120) {
					const childID = readInt();
					const parentID = readInt();
					const child = refs[childID];
					const parent = refs[parentID];
					if (child && parent && child.parentNode === parent) {
						child.remove();
						refs[childID] = null;
					}
					continue;
				}
				const id = readInt();
				const node = refs[id];
				if (op === 116) {
					const textLen = readInt();
					const text = payload.slice(i, i + textLen);
					i += textLen;
					if (!node) { continue; }
					if (node.nodeType === 3) {
						node.nodeValue = text;
					} else if (text !== "" && node.firstChild && node.firstChild.nodeType === 3 && !node.firstChild.nextSibling) {
						node.firstChild.nodeValue = text;
					} else {
						node.textContent = text;
					}
				} else if (op === 99) {
					const valLen = readInt();
					const value = payload.slice(i, i + valLen);
					i += valLen;
					if (node) {
						if (typeof node.className === "string") {
							node.className = value;
						} else {
							node.setAttribute("class", value);
						}
					}
				} else if (op === 97) {
					const nameLen = readInt();
					const valLen = readInt();
					const name = payload.slice(i, i + nameLen);
					i += nameLen;
					const value = payload.slice(i, i + valLen);
					i += valLen;
					if (node) { node.setAttribute(name, value); }
				} else if (op === 114) {
					const nameLen = readInt();
					const name = payload.slice(i, i + nameLen);
					i += nameLen;
					if (node) { node.removeAttribute(name); }
				}
			}
		};
	}
	if (!g.__gwcRemoveFlush) {
		g.__gwcRemoveFlush = (...pairs) => {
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

// CashFlux Mermaid shim — mirrors chart.js for the D3 charts. The Go ui.Mermaid
// component hands a managed container element and a Mermaid source string to
// cashfluxRenderMermaid, which renders it to inline <svg>. The mermaid global is
// provided by ./mermaid.min.js (vendored locally, no CDN — C44).
//
// Security (C45): securityLevel 'strict' — no click-to-run JS, no raw-HTML labels;
// startOnLoad off so we control exactly what renders, and on any parse error we
// clear the box rather than inject error markup.
(function () {
  var seq = 0;
  var lastTheme = null;
  var mermaidLoadPromise = null;

  // Lazy-load the 3.2 MB vendored mermaid.min.js bundle on first diagram render
  // so startup/login never pays to parse or evaluate it when no diagram is shown.
  function loadMermaid() {
    if (window.mermaid) return Promise.resolve(window.mermaid);
    if (mermaidLoadPromise) return mermaidLoadPromise;
    mermaidLoadPromise = new Promise(function (resolve, reject) {
      var s = document.createElement("script");
      s.src = "./mermaid.min.js";
      s.async = true;
      s.onload = function () {
        if (window.mermaid) resolve(window.mermaid);
        else { mermaidLoadPromise = null; reject(new Error("mermaid missing")); }
      };
      s.onerror = function (err) {
        mermaidLoadPromise = null;
        reject(err);
      };
      document.head.appendChild(s);
    });
    return mermaidLoadPromise;
  }

  // Match the diagram to the app theme (C69/C70). Mermaid's stock "dark" theme
  // DARKENS the whole palette, so the money-flow Sankey's flow bands rendered
  // near-black on a dark card (v1.0 QA finding). Instead we keep the vivid
  // multi-colour "default" palette in BOTH themes and, in dark mode, override
  // only the label/value text to a light colour via themeCSS — so the bands stay
  // legible and the numbers read on the dark surface. Re-initialise when the
  // shell theme (or the Sankey value prefix) changes.
  function shellIsDark() {
    return document.documentElement.getAttribute("data-theme") !== "light";
  }

  var lastPrefix = null;

  function ensureInit(valuePrefix) {
    if (!window.mermaid) return false;
    var dark = shellIsDark();
    var themeKey = dark ? "dark" : "light";
    var prefix = valuePrefix || "";
    // The Go side passes the base-currency symbol ("$"/"€"/"£") so the money-flow
    // Sankey reads "Income $4068" rather than a bare number; per-render config.
    if (themeKey !== lastTheme || prefix !== lastPrefix) {
      var cfg = {
        startOnLoad: false,
        securityLevel: "strict",
        theme: "default", // vivid multi-colour bands in both themes
        flowchart: { useMaxWidth: true, htmlLabels: false },
        sankey: { useMaxWidth: true, prefix: prefix, showValues: true },
      };
      if (dark) {
        // Light labels/values + transparent canvas so the "default" palette's
        // dark text doesn't vanish on the dark card.
        cfg.themeCSS =
          "svg{background:transparent!important}" +
          "text,.sankey-node text,.node-label,.messageText,tspan{fill:#e6e6e6!important}";
      }
      window.mermaid.initialize(cfg);
      lastTheme = themeKey;
      lastPrefix = prefix;
    }
    return true;
  }

  // Mermaid's Sankey renders values as bare digit runs after the prefix ("$5901").
  // Every other figure in the app groups thousands, so reformat the value labels to
  // "$5,901" once the SVG is in the DOM — the one chart with raw numbers otherwise
  // stands out. Only touches text nodes matching <prefix><4+ digits>.
  function groupThousands(s) {
    return s.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  }
  function formatSankeyValues(el, prefix) {
    if (!prefix) return;
    var esc = prefix.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    var hasBig = new RegExp(esc + "\\d{4,}");
    var all = new RegExp(esc + "(\\d+)", "g");
    var nodes = el.querySelectorAll("text, tspan");
    for (var i = 0; i < nodes.length; i++) {
      var txt = nodes[i].textContent;
      if (hasBig.test(txt)) {
        nodes[i].textContent = txt.replace(all, function (m, d) {
          return prefix + groupThousands(d);
        });
      }
    }
  }

  function renderInto(el, source, valuePrefix) {
    if (!el || !el.isConnected || el.__cfMermaidSource !== source || !ensureInit(valuePrefix)) return;
    var id = "cf-mmd-" + seq++;
    try {
      // Mermaid 11 render is async and returns { svg }.
      window.mermaid
        .render(id, source)
        .then(function (res) {
          if (!el.isConnected || el.__cfMermaidSource !== source) return;
          el.innerHTML = res && res.svg ? res.svg : "";
          formatSankeyValues(el, valuePrefix);
        })
        .catch(function () {
          if (el.isConnected && el.__cfMermaidSource === source) el.textContent = ""; // never inject error HTML (strict)
        });
    } catch (e) {
      el.textContent = "";
    }
  }

  window.cashfluxRenderMermaid = function (el, source, valuePrefix) {
    if (!el || !source) return;
    el.__cfMermaidSource = source;
    if (window.mermaid) {
      renderInto(el, source, valuePrefix);
      return;
    }
    loadMermaid()
      .then(function () { renderInto(el, source, valuePrefix); })
      .catch(function () {
        if (el.isConnected && el.__cfMermaidSource === source) el.textContent = "";
      });
  };

  window.cashfluxDisposeMermaid = function (el) {
    if (el) {
      el.__cfMermaidSource = "";
      el.innerHTML = "";
    }
  };
})();

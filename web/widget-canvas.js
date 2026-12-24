// The widget builder's canvas: drag nodes, pan, zoom and re-route wires. The builder
// (internal/screens/widget_builder.go) calls cashfluxWidgetCanvas() when it opens; only
// the first call does anything. It delegates pointer events on the document so it
// survives Go re-rendering the canvas: mousedown on a .wb-node drags it (updating
// left/top + re-routing wires live), mouseup persists the position keyed by the node's
// data-step (= node id).
window.cashfluxWidgetCanvas = function(){
  if (window.__wbCanvasInit) return;
  window.__wbCanvasInit = true;
  var POS_KEY = "cashflux:wb-canvas-pos", VIEW_KEY = "cashflux:wb-canvas-view";
  var pending = window.__wbPendingStorage = window.__wbPendingStorage || {};
  var memory = window.__wbStorageMemory = window.__wbStorageMemory || {};
  var statusId = "wb-storage-status";
  function reportUnavailable(show){
    var status = document.getElementById(statusId);
    if (!show) { if (status) status.remove(); return; }
    if (!status) {
      status = document.createElement("div"); status.id = statusId; status.setAttribute("role", "status");
      status.setAttribute("aria-live", "polite");
      status.style.cssText = "position:fixed;bottom:1rem;left:1rem;z-index:var(--z-toast);padding:var(--space-2) var(--space-3);border-radius:var(--radius-md);background:var(--bg-elev,#1a1a1d);color:var(--text,#eee);border:1px solid var(--border,#555);font:13px sans-serif";
      status.textContent = "Canvas changes are waiting to save."; document.body.appendChild(status);
    }
  }
  var flushTimer = 0;
  function scheduleFlush(){
    if (flushTimer || !Object.keys(pending).length) return;
    flushTimer = window.setInterval(flush, 500);
  }
  function flush(){
    var keys = Object.keys(pending);
    if (!keys.length) {
      if (flushTimer) { window.clearInterval(flushTimer); flushTimer = 0; }
      reportUnavailable(false);
      return;
    }
    var write = typeof window.cashfluxDataSet === "function" ? window.cashfluxDataSet : (typeof window.cashfluxStoreSet === "function" ? window.cashfluxStoreSet : null);
    if (!write) { reportUnavailable(true); scheduleFlush(); return; }
    keys.forEach(function(k){ try { write(k, pending[k]); memory[k] = pending[k]; delete pending[k]; } catch(e) {} });
    var remaining = Object.keys(pending).length > 0;
    reportUnavailable(remaining);
    if (!remaining && flushTimer) { window.clearInterval(flushTimer); flushTimer = 0; }
  }
  function load(k){ try { var read = typeof window.cashfluxDataGet === "function" ? window.cashfluxDataGet : (typeof window.cashfluxStoreGet === "function" ? window.cashfluxStoreGet : null); var r = read ? read(k) : (Object.prototype.hasOwnProperty.call(memory,k) ? memory[k] : "{}"); return JSON.parse(r || "{}"); } catch(e){ return Object.prototype.hasOwnProperty.call(memory,k) ? JSON.parse(memory[k] || "{}") : {}; } }
  function save(k,v){ var s = JSON.stringify(v); memory[k] = s; pending[k] = s; flush(); }
  function getView(){ var v = load(VIEW_KEY); return { tx: v.tx||0, ty: v.ty||0, s: v.s||1 }; }
  function applyView(world, v){ world.style.transformOrigin="0 0"; world.style.transform="translate("+v.tx+"px,"+v.ty+"px) scale("+v.s+")"; }
  function clampS(s){ return Math.max(0.3, Math.min(2.5, s)); }
  function esc(x){ try { return CSS.escape(x); } catch(e){ return x; } }
  function worldOf(world, cx, cy){ var r=world.getBoundingClientRect(); var s=getView().s; return { x:(cx-r.left)/s, y:(cy-r.top)/s }; }
  // World-space center of a port dot, found by querying the live element (robust to
  // any node layout + zoom level).
  function portCenter(world, nodeId, port, dir){
    var sel = '.wb-node[data-step="'+esc(nodeId)+'"] .wb-port-'+dir;
    if(dir==="in" && port) sel += '[data-port="'+esc(port)+'"]';
    var el = world.querySelector(sel); if(!el) return null;
    var r = el.getBoundingClientRect(), wr = world.getBoundingClientRect(), s = getView().s;
    return { x:(r.left+r.width/2-wr.left)/s, y:(r.top+r.height/2-wr.top)/s };
  }
  function bez(x1,y1,x2,y2){ var dx=(x2-x1)/2; if(dx<40) dx=40; return "M "+x1+" "+y1+" C "+(x1+dx)+" "+y1+", "+(x2-dx)+" "+y2+", "+x2+" "+y2; }
  function reroute(world){
    world.querySelectorAll("path.wb-wire").forEach(function(p){
      var f = portCenter(world, p.getAttribute("data-from"), "out", "out");
      var t = portCenter(world, p.getAttribute("data-to"), p.getAttribute("data-toport"), "in");
      if(f && t) p.setAttribute("d", bez(f.x,f.y,t.x,t.y));
    });
  }
  var node=null, pan=null, wire=null, moved=false;
  document.addEventListener("mousedown", function(e){
    var outPort = e.target.closest ? e.target.closest(".wb-port-out") : null;
    if(outPort){  // start a connection drag from an output port
      var world = outPort.closest(".wb-canvas"); if(!world) return;
      var svg = world.querySelector("svg.wb-wires");
      var temp = document.createElementNS("http://www.w3.org/2000/svg","path");
      temp.setAttribute("class","wb-wire-temp"); temp.setAttribute("fill","none");
      temp.setAttribute("stroke","var(--accent,#3b82f6)"); temp.setAttribute("stroke-width","2.5");
      temp.style.pointerEvents="none";
      if(svg) svg.appendChild(temp);
      wire = { from: outPort.getAttribute("data-node"), world: world, temp: temp };
      moved=false; e.preventDefault(); e.stopPropagation(); return;
    }
    if(e.target.closest && e.target.closest(".wb-port")){ e.preventDefault(); e.stopPropagation(); return; }
    var nodeEl = e.target.closest ? e.target.closest(".wb-node") : null;
    if(nodeEl){
      var w = nodeEl.closest(".wb-canvas"); if(!w) return; var v = getView();
      node = { id:nodeEl.getAttribute("data-step"), el:nodeEl, world:w,
        startL:parseFloat(nodeEl.style.left)||0, startT:parseFloat(nodeEl.style.top)||0,
        mx:e.clientX, my:e.clientY, s:v.s };
      moved=false; e.preventDefault(); return;
    }
    var bg = e.target.closest ? e.target.closest(".wb-canvas") : null;
    if(bg){ var vv = getView(); pan = { world:bg, startTX:vv.tx, startTY:vv.ty, mx:e.clientX, my:e.clientY };
      var vp = bg.parentElement; if(vp) vp.style.cursor="grabbing"; moved=false; e.preventDefault(); }
  });
  document.addEventListener("mousemove", function(e){
    if(wire){ var f = portCenter(wire.world, wire.from, "out", "out"); var c = worldOf(wire.world, e.clientX, e.clientY);
      if(f) wire.temp.setAttribute("d", bez(f.x,f.y,c.x,c.y)); moved=true; return; }
    if(node){ var nx = node.startL + (e.clientX-node.mx)/node.s, ny = node.startT + (e.clientY-node.my)/node.s;
      if(nx<0) nx=0; if(ny<0) ny=0; node.el.style.left=nx+"px"; node.el.style.top=ny+"px"; moved=true; reroute(node.world); return; }
    if(pan){ var v = getView(); v.tx = pan.startTX + (e.clientX-pan.mx); v.ty = pan.startTY + (e.clientY-pan.my);
      applyView(pan.world, v); save(VIEW_KEY, v); moved=true; }
  });
  document.addEventListener("mouseup", function(e){
    if(wire){
      var tgt = document.elementFromPoint(e.clientX, e.clientY);
      var toNode=null, toPort=null;
      var inPort = tgt && tgt.closest ? tgt.closest(".wb-port-in") : null;
      if(inPort){ toNode=inPort.getAttribute("data-node"); toPort=inPort.getAttribute("data-port"); }
      else { var nd = tgt && tgt.closest ? tgt.closest(".wb-node") : null;
        if(nd){ var fp = nd.querySelector(".wb-port-in"); if(fp){ toNode=fp.getAttribute("data-node"); toPort=fp.getAttribute("data-port"); } } }
      if(wire.temp && wire.temp.parentNode) wire.temp.parentNode.removeChild(wire.temp);
      if(toNode && toPort && toNode!==wire.from && window.__wbConnect){ window.__wbConnect(wire.from, toNode, toPort); }
      wire=null; return;
    }
    if(node){ if(moved){ var p = load(POS_KEY); p[node.id] = { x:parseFloat(node.el.style.left)||0, y:parseFloat(node.el.style.top)||0 }; save(POS_KEY, p); } node=null; }
    if(pan){ var vp = pan.world.parentElement; if(vp) vp.style.cursor=""; pan=null; }
  });
  document.addEventListener("wheel", function(e){
    var vp = e.target.closest ? e.target.closest(".vb-canvas-scroll") : null; if(!vp) return;
    var world = vp.querySelector(".wb-canvas"); if(!world) return;
    e.preventDefault();
    var v = getView(); var r = vp.getBoundingClientRect();
    var mx = e.clientX-r.left, my = e.clientY-r.top;
    var wx = (mx-v.tx)/v.s, wy = (my-v.ty)/v.s;
    var s2 = clampS(v.s * (e.deltaY<0 ? 1.1 : 0.9));
    v.tx = mx - wx*s2; v.ty = my - wy*s2; v.s = s2;
    applyView(world, v); save(VIEW_KEY, v);
  }, {passive:false});
  document.addEventListener("click", function(e){
    if(moved){ moved=false; return; }  // a drag ended, not a click
    var w = e.target.closest ? e.target.closest("path.wb-wire") : null;
    if(w && window.__wbDisconnect){ window.__wbDisconnect(w.getAttribute("data-to"), w.getAttribute("data-toport")); return; }
    var btn = e.target.closest ? e.target.closest("[data-zoom]") : null; if(!btn) return;
    var vp = btn.closest(".vb-canvas-scroll"); if(!vp) return;
    var world = vp.querySelector(".wb-canvas"); if(!world) return;
    var v = getView(); var r = vp.getBoundingClientRect();
    var dir = btn.getAttribute("data-zoom");
    if(dir==="reset"){ v = {tx:0,ty:0,s:1}; }
    else if(dir==="fit"){
      // Frame all nodes in the viewport (with padding).
      var nodes = world.querySelectorAll(".wb-node"); if(nodes.length===0){ v={tx:0,ty:0,s:1}; }
      else {
        var minX=1e9,minY=1e9,maxX=-1e9,maxY=-1e9;
        nodes.forEach(function(n){ var x=parseFloat(n.style.left)||0, y=parseFloat(n.style.top)||0;
          if(x<minX)minX=x; if(y<minY)minY=y; if(x+176>maxX)maxX=x+176; if(y+n.offsetHeight>maxY)maxY=y+n.offsetHeight; });
        var pad=40, bw=(maxX-minX)+pad*2, bh=(maxY-minY)+pad*2;
        var s2=clampS(Math.min(r.width/bw, r.height/bh));
        v.s=s2; v.tx = r.width/2 - ((minX+maxX)/2)*s2; v.ty = r.height/2 - ((minY+maxY)/2)*s2;
      }
    }
    else { var cx=r.width/2, cy=r.height/2, wx=(cx-v.tx)/v.s, wy=(cy-v.ty)/v.s;
      var s2b = clampS(v.s * (dir==="in" ? 1.2 : 1/1.2)); v.tx = cx-wx*s2b; v.ty = cy-wy*s2b; v.s = s2b; }
    applyView(world, v); save(VIEW_KEY, v);
  });
  // Snap wires to their actual ports after Go re-renders the canvas (nodes/edges
  // change). Debounced via rAF; ignores 'd' changes so it doesn't self-trigger.
  var ro=null, rerouteRaf=0, observeTries=0;
  function observe(){
    var world = document.querySelector(".wb-canvas");
    if(!world){
      if (++observeTries < 25) setTimeout(observe, 200);
      return;
    }
    observeTries = 0;
    reroute(world);
    if(ro) ro.disconnect();
    ro = new MutationObserver(function(){
      if (rerouteRaf) return;
      rerouteRaf = requestAnimationFrame(function(){
        rerouteRaf = 0;
        var w = document.querySelector(".wb-canvas");
        if (w) reroute(w);
      });
    });
    ro.observe(world, { childList:true, subtree:true, attributes:true, attributeFilter:["style","data-from","data-to","data-toport"] });
  }
  observe();
};

// ONISM Servers: hosts with live status, terminals (xterm.js over a
// WebSocket to `onism serve`, which holds the SSH connection), files (SFTP),
// Docker/services/security, port forwards, snippets, SSH keys, website watch
// and a Claude Code watcher. Server strings always go in with textContent.
(() => {
  "use strict";
  const C = window.OnismCore;
  if (!C) return;
  const { api, apiBlob, apiUpload, saveBlob, sizeText, h, icon, toast, fail, $, emptyState, rel, buzz, NV, show, S, nativeCopy, openItem } = C;

  const SV = {
    tab: "hosts",        // hosts, sessions, claude, snippets, keys, sites
    host: null,          // open server id
    powerAt: {},         // server id -> unix time it shuts down (asked from here)
    panel: null,         // a tool inside the open server: files, docker, services, security, forwards, key
    items: [],           // server items
    mon: null,           // /api/monitor/status
    loaded: 0,
    files: { path: "", hidden: false },
    svcFilter: "failed",
    usage: {},           // server id → usage
    busy: false,
  };
  const TABS = [["hosts", "Overview", "gauge"], ["sessions", "Sessions", "terminal"], ["claude", "Claude", "spark"], ["snippets", "Snippets", "code"], ["keys", "Keys", "key"], ["sites", "Sites", "globe"]];
  // Saved settings: a browser that blocks storage (private mode, a locked-down
  // WebView) must never stop the SSH tab from loading.
  const lsGet = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
  const lsSet = (k, v) => { try { localStorage.setItem(k, v); } catch { /* storage blocked */ } };
  const lsDel = (k) => { try { localStorage.removeItem(k); } catch { /* storage blocked */ } };
  const isApp = () => !!(S.state || {}).app;
  const touch = () => matchMedia("(pointer: coarse)").matches;
  const view = () => $("view-servers");
  const fv = (it, k) => ((it.fields || []).find((f) => f.k === k && !f.secret) || {}).v || "";
  const hasSecret = (it, k) => (it.fields || []).some((f) => f.k === k && f.secret);
  const unixISO = (t) => (t ? new Date(t * 1000).toISOString() : "");
  const quiet = (e) => { if (e) e.silent = true; return e; };
  const oops = (e) => { if (e && e.silent) return; fail(e); };
  const base = (p) => { const s = String(p || "").replace(/\/+$/, ""); return s.slice(s.lastIndexOf("/") + 1) || s || "/"; };
  const pctText = (n) => (n == null || isNaN(n) ? "–" : Math.round(n) + "%");
  const gb = (b) => (b >= 1 << 30 ? (b / (1 << 30)).toFixed(b >= 10 * (1 << 30) ? 0 : 1) + " GB" : Math.round(b / (1 << 20)) + " MB");
  function upFor(sec) {
    if (!sec) return "–";
    const d = Math.floor(sec / 86400), hh = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
    return d ? d + "d " + hh + "h" : hh ? hh + "h " + m + "m" : m ? m + "m" : Math.round(sec) + "s";
  }
  const tokens = (n) => (n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? Math.round(n / 1e3) + "k" : String(n || 0));

  // ---------- small UI pieces ----------
  const NS = "http://www.w3.org/2000/svg";
  function svg(tag, attrs, ...kids) {
    const e = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs || {})) if (v != null) e.setAttribute(k, v);
    for (const k of kids.flat()) if (k) e.append(k);
    return e;
  }
  // A line of the last day's values (0–max).
  function spark(vals, opt = {}) {
    const w = opt.w || 120, hgt = opt.h || 28, max = opt.max || Math.max(1, ...vals);
    const s = svg("svg", { class: "spark" + (opt.cls ? " " + opt.cls : ""), viewBox: "0 0 " + w + " " + hgt, preserveAspectRatio: "none", "aria-hidden": "true" });
    if (vals.length < 2) return s;
    const step = w / (vals.length - 1);
    if (opt.down) opt.down.forEach((d, i) => { if (d) s.append(svg("rect", { class: "down-band", x: Math.max(0, (i - 0.5) * step).toFixed(1), y: 0, width: step.toFixed(1), height: hgt })); });
    const pts = vals.map((v, i) => (i * step).toFixed(1) + "," + (hgt - 1 - Math.min(1, (v || 0) / max) * (hgt - 2)).toFixed(1));
    s.append(svg("polyline", { points: pts.join(" "), fill: "none", stroke: "currentColor", "stroke-width": "1.5", "vector-effect": "non-scaling-stroke", "stroke-linejoin": "round" }));
    return s;
  }
  // The last 24 hours of one series, on a fixed day-long time axis: down
  // stretches shaded red, gaps (asleep, off) left empty, tap or hover for
  // the value at that time.
  const SERIES = [["cpu", "CPU", "%"], ["mem", "Memory", "%"], ["disk", "Disk", "%"], ["load", "Load", ""]];
  function chart24(hist, cores, lim) {
    const W = 300, H = 90, now = Date.now() / 1000, t0 = now - 86400;
    const x = (t) => Math.max(0, Math.min(W, (t - t0) / 86400 * W));
    const pts = hist.filter((p) => p.t > t0);
    const gaps = pts.slice(1).map((p, i) => p.t - pts[i].t).sort((a, b) => a - b);
    const gapAt = Math.max(900, 3 * (gaps[gaps.length >> 1] || 300)); // longer than this: no data, not a line
    const key = SV.chartKey || "cpu";
    const [k, label, unit] = SERIES.find((x) => x[0] === key) || SERIES[0];
    const max = k === "load" ? Math.max(1, ...pts.map((p) => p.load || 0)) * 1.25 : 100; // the cores line shows only when load gets near it
    const y = (v) => H - 2 - Math.min(1, (v || 0) / max) * (H - 4);
    const g = svg("svg", { class: "chart24", viewBox: "0 0 " + W + " " + H, preserveAspectRatio: "none", "aria-hidden": "true" });
    // grid lines at 12 AM, 6 AM, 12 PM and 6 PM local time
    const marks = [];
    for (const d = new Date(t0 * 1000 + 3600e3); d.getTime() < now * 1000; d.setHours(d.getHours() + 1)) {
      d.setMinutes(0, 0, 0);
      if (d.getHours() % 6 === 0) { const t = d.getTime() / 1000; marks.push(t); g.append(svg("line", { class: "grid", x1: x(t), x2: x(t), y1: 0, y2: H, "vector-effect": "non-scaling-stroke" })); }
    }
    const hot = k === "load" ? (cores || 0) : lim && lim[k];
    if (hot && hot < max) g.append(svg("line", { class: "hot", x1: 0, x2: W, y1: y(hot), y2: y(hot), "vector-effect": "non-scaling-stroke" }));
    pts.forEach((p, i) => { if (!p.up) { const a = i ? pts[i - 1].t : p.t - 300; g.append(svg("rect", { class: "down-band", x: x(a), y: 0, width: Math.max(1, x(p.t) - x(a)), height: H })); } });
    let line = [];
    const flush = () => { if (line.length > 1) g.append(svg("polyline", { class: "c-" + k, points: line.join(" "), fill: "none", stroke: "currentColor", "stroke-width": "1.6", "vector-effect": "non-scaling-stroke", "stroke-linejoin": "round" })); line = []; };
    pts.forEach((p, i) => { if (i && p.t - pts[i - 1].t > gapAt) flush(); if (p.up) line.push(x(p.t).toFixed(1) + "," + y(p[k]).toFixed(1)); else flush(); });
    flush();
    const cursor = svg("line", { class: "cursor", x1: 0, x2: 0, y1: 0, y2: H, "vector-effect": "non-scaling-stroke", visibility: "hidden" });
    g.append(cursor);
    const fmt = (v) => k === "load" ? (v || 0).toFixed(2) : Math.round(v || 0) + unit;
    const last = pts[pts.length - 1];
    const idle = last ? (last.up ? label + " now " + fmt(last[k]) + " · highest " + fmt(Math.max(...pts.filter((p) => p.up).map((p) => p[k] || 0))) : "Down at the last check") : "";
    const read = h("span", { class: "chart-read label", text: idle });
    const box = h("div", { class: "srv-chart-box" }, g);
    const at = (e) => {
      const r = box.getBoundingClientRect(); if (!r.width || !pts.length) return;
      const t = t0 + (e.clientX - r.left) / r.width * 86400;
      let best = pts[0]; for (const p of pts) if (Math.abs(p.t - t) < Math.abs(best.t - t)) best = p;
      if (Math.abs(best.t - t) > gapAt) { cursor.setAttribute("visibility", "hidden"); read.textContent = C.hm12(new Date(t * 1000)) + " · no data"; return; }
      cursor.setAttribute("x1", x(best.t)); cursor.setAttribute("x2", x(best.t)); cursor.setAttribute("visibility", "visible");
      read.textContent = C.hm12(new Date(best.t * 1000)) + " · " + (best.up ? label + " " + fmt(best[k]) : "down");
    };
    box.addEventListener("pointermove", at); box.addEventListener("pointerdown", at);
    box.addEventListener("pointerleave", () => { cursor.setAttribute("visibility", "hidden"); read.textContent = idle; });
    const axis = h("div", { class: "srv-chart-axis label" });
    for (const t of marks) {
      const pc = x(t) / W * 100;
      if (pc > 6 && pc < 90) axis.append(h("span", { style: "left:" + pc.toFixed(1) + "%", text: C.hm12(new Date(t * 1000)).replace(":00", "") }));
    }
    axis.append(h("span", { class: "end", text: "now" }));
    const chips = h("div", { class: "chart-chips", role: "tablist" }, ...SERIES.filter(([sk]) => sk !== "load" || pts.some((p) => p.load)).map(([sk, sl]) =>
      h("button", { type: "button", role: "tab", class: "chip" + (sk === k ? " on" : ""), "aria-selected": String(sk === k), text: sl,
        onclick: () => { SV.chartKey = sk; wrap.replaceWith(chart24(hist, cores, lim)); } })));
    const downN = pts.filter((p, i) => !p.up && (!i || pts[i - 1].up)).length; // outages, not samples
    const wrap = h("div", { class: "widget srv-chart" },
      h("div", { class: "srv-chart-head" }, h("span", { class: "label", text: "Last 24 hours" }), downN ? h("span", { class: "label red", text: "Down " + downN + "×" }) : null),
      chips, box, axis, read);
    return wrap;
  }
  function meter(label, pct, sub, hotAt) {
    const p = Math.max(0, Math.min(100, pct || 0));
    return h("div", { class: "meter" + (p >= (hotAt > 0 ? hotAt : 90) ? " hot" : "") },
      h("div", { class: "meter-top" }, h("span", { class: "label", text: label }), h("span", { class: "meter-n", text: pct == null ? "–" : pctText(p) })),
      h("div", { class: "meter-bar" }, h("i", { style: "width:" + p + "%" })),
      sub ? h("div", { class: "meter-sub", text: sub }) : null);
  }
  // A ring gauge: how full, 0 to 100. Red from hotAt (the server's own
  // alert limit, else 90), amber from 15 below that.
  function ring(label, pct, inner, hotAt) {
    const known = pct != null && !isNaN(pct), p = known ? Math.max(0, Math.min(100, pct)) : 0, R = 26, CIRC = 2 * Math.PI * R;
    const hot = hotAt > 0 ? hotAt : 90;
    const g = svg("svg", { class: "ring-svg", viewBox: "0 0 64 64", "aria-hidden": "true" });
    g.append(svg("circle", { class: "ring-track", cx: "32", cy: "32", r: String(R), fill: "none", "stroke-width": "5" }));
    g.append(svg("circle", { class: "ring-val" + (known && p > 0 ? "" : " zero"), cx: "32", cy: "32", r: String(R), fill: "none", "stroke-width": "5", "stroke-linecap": "round",
      "stroke-dasharray": (CIRC * p / 100).toFixed(1) + " " + CIRC.toFixed(1), transform: "rotate(-90 32 32)" }));
    return h("div", { class: "ring" + (p >= hot ? " hot" : p >= hot - 15 ? " warm" : "") },
      h("div", { class: "ring-box" }, g, h("div", { class: "ring-in" }, inner || h("b", { text: known ? Math.round(p) + "%" : "–" }))),
      h("span", { class: "ring-label", text: label }));
  }
  // Move a ring already on the page to a new one's value (so it glides).
  function ringTo(old, fresh) {
    old.className = fresh.className;
    const a = old.querySelector(".ring-val"), b = fresh.querySelector(".ring-val");
    if (a && b) { a.setAttribute("stroke-dasharray", b.getAttribute("stroke-dasharray")); a.setAttribute("class", b.getAttribute("class")); }
    const ia = old.querySelector(".ring-in"), ib = fresh.querySelector(".ring-in");
    if (ia && ib && ia.textContent !== ib.textContent) ia.replaceChildren(...ib.childNodes);
  }
  // Bytes a second, short: "850 B", "12 KB", "1.4 MB".
  function rate(n) {
    if (n == null || n < 0) return "–";
    if (n < 1000) return Math.round(n) + " B";
    if (n < 1e6) return (n / 1e3).toFixed(n < 1e4 ? 1 : 0) + " KB";
    if (n < 1e9) return (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + " MB";
    return (n / 1e9).toFixed(1) + " GB";
  }
  function netRing(s) {
    const known = s && s.net_rx >= 0;
    return ring("Network", known ? 0 : null, h("div", { class: "ring-net" },
      h("span", { class: "net-up" }, icon("arrowup"), known ? rate(s.net_tx) : "–"),
      h("span", { class: "net-down" }, icon("arrowdown"), known ? rate(s.net_rx) : "–")));
  }
  // A server's picture: the one chosen for it, else a laptop if it has a
  // battery, else a guess from its name.
  function srvBadge(it, cls) {
    const m = statusOf(it.id), s = m && m.status && m.status.stats;
    return C.badge(it, { cls: cls || "", auto: s && s.battery >= 0 ? "laptop" : "" });
  }
  // Choose the icon and colour shown beside an item's name. Returns the
  // changed item, or null.
  async function pickIcon(it) {
    let ic = fv(it, "icon"), col = fv(it, "color");
    const grid = h("div", { class: "icon-grid", role: "listbox", "aria-label": "Icon" });
    const tints = h("div", { class: "tint-row", role: "listbox", "aria-label": "Colour" });
    const draw = () => {
      grid.replaceChildren(
        h("button", { type: "button", class: "icon-opt auto" + (ic ? "" : " on"), onclick: () => { ic = ""; draw(); } }, "Auto"),
        ...C.ICON_CHOICES.map((n) => {
          const b = h("button", { type: "button", class: "icon-opt" + (ic === n ? " on" : ""), "aria-label": n, title: n, onclick: () => { ic = n; draw(); } }, icon(n));
          if (ic === n && C.TINTS[col]) b.style.setProperty("--tint", C.TINTS[col]);
          return b;
        }));
      tints.replaceChildren(
        h("button", { type: "button", class: "tint-opt none" + (col ? "" : " on"), "aria-label": "Default colour", onclick: () => { col = ""; draw(); } }),
        ...Object.entries(C.TINTS).map(([k, c]) => {
          const b = h("button", { type: "button", class: "tint-opt" + (col === k ? " on" : ""), "aria-label": k, title: k, onclick: () => { col = k; draw(); } });
          b.style.setProperty("--tint", c);
          return b;
        }));
    };
    draw();
    const ok = await modal("Icon for " + (it.title || "this item"), [grid, h("div", { class: "label", text: "Colour" }), tints],
      [{ text: "Cancel", value: false }, { text: "Save", value: true, cls: "btn-light" }]);
    if (!ok) return null;
    let item = null;
    try {
      if (ic !== fv(it, "icon")) item = (await api("/api/server/field", { id: it.id, k: "icon", v: ic })).item;
      if (col !== fv(it, "color")) item = (await api("/api/server/field", { id: it.id, k: "color", v: col })).item;
    } catch (e) { oops(e); return null; }
    if (item && SV.loaded) { await loadData().catch(() => {}); if (S.view === "servers") render(); }
    return item;
  }
  function stateDot(st) {
    if (!st) return h("span", { class: "sdot", title: "not checked" });
    return h("span", { class: "sdot " + (st.up ? "up" : "down"), title: st.up ? "up" : "down" });
  }
  function letter(title) {
    const ch = ((title || "").replace(/^[^\p{L}\p{N}]+/u, "")[0] || "?").toUpperCase();
    return h("span", { class: "glyph letter", "aria-hidden": "true" }, h("b", { text: ch }));
  }
  function sectionH(text, red, extra) {
    return h("h2", { class: "section-h" }, h("span", { class: "dot sm" + (red ? " red" : ""), "aria-hidden": "true" }), h("span", { class: "label", text }), extra || null);
  }
  function btn(text, onclick, cls) { return h("button", { type: "button", class: "btn btn-sm " + (cls || "btn-ghost"), onclick }, text); }
  async function busy(b, fn) {
    if (b) b.classList.add("busy");
    try { return await fn(); } catch (e) { oops(e); return undefined; } finally { if (b) b.classList.remove("busy"); }
  }
  function pre(text, cls) { return h("pre", { class: "srv-pre" + (cls ? " " + cls : ""), text: text || "" }); }
  // A button that needs a second tap (red) before it acts.
  function armed(text, armedText, fn) {
    const b = h("button", { type: "button", class: "btn btn-sm btn-ghost del", text });
    let t = 0;
    b.addEventListener("click", async () => {
      if (!b.classList.contains("armed")) { b.classList.add("armed"); b.textContent = armedText; clearTimeout(t); t = setTimeout(() => { b.classList.remove("armed"); b.textContent = text; }, 4000); return; }
      clearTimeout(t); b.classList.remove("armed"); b.textContent = text;
      await busy(b, fn);
    });
    return b;
  }
  function copyText(text, what) {
    if (nativeCopy(text, false, 0) !== false && NV()) { toast((what || "Text") + " copied"); return; }
    if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(text).then(() => toast((what || "Text") + " copied"), () => toast("Couldn't copy", { red: true }));
    else toast("Couldn't copy", { red: true });
  }

  // ---------- dialog ----------
  // modal(title, body nodes, buttons [{text, value, cls}]) → the value (null when dismissed).
  let MODAL_CLOSE = null; // closes the dialog that is open, if any (the phone's Back button)
  function modal(title, body, buttons, opt = {}) {
    const wrap = $("srv-modal");
    return new Promise((resolve) => {
      let done = false;
      const finish = (v) => { if (done) return; done = true; MODAL_CLOSE = null; wrap.hidden = true; wrap.replaceChildren(); document.removeEventListener("keydown", onKey, true); resolve(v); };
      MODAL_CLOSE = () => finish(null);
      const onKey = (e) => { if (e.key === "Escape") { e.stopPropagation(); finish(null); } };
      document.addEventListener("keydown", onKey, true);
      const btns = opt.menu
        ? (buttons || []).map((b) => h("button", { type: "button", class: "menu-row", onclick: () => finish(b.value) }, b.ico ? icon(b.ico) : null, h("span", { text: b.text }), b.note ? h("span", { class: "label", text: b.note }) : null))
        : (buttons || [{ text: "OK", value: true, cls: "btn-light" }]).map((b) =>
          h("button", { type: b.submit ? "submit" : "button", class: "btn " + (b.cls || "btn-ghost"), text: b.text, onclick: b.submit ? null : () => finish(typeof b.value === "function" ? b.value() : b.value) }));
      const form = h("form", { class: "srv-modal" + (opt.wide ? " wide" : ""), role: "dialog", "aria-modal": "true", novalidate: true },
        h("h2", { class: "srv-modal-title", text: title }), ...[].concat(body || []), h("div", { class: opt.menu ? "menu-list" : "btn-row" }, btns));
      form.addEventListener("submit", (e) => {
        e.preventDefault();
        const b = (buttons || []).find((x) => x.submit);
        if (b) finish(typeof b.value === "function" ? b.value() : b.value);
      });
      // The tap that opened the dialog is still on its way as a click, and
      // lands on whatever is under the finger now: nothing in the dialog
      // listens for the first moment.
      const born = performance.now();
      const early = (e) => { if (performance.now() - born < 400) { e.stopPropagation(); e.preventDefault(); } };
      const scrim = h("div", { class: "srv-scrim", onclick: () => finish(null) });
      scrim.addEventListener("click", early, true);
      form.addEventListener("click", early, true);
      wrap.replaceChildren(scrim, form);
      wrap.hidden = false;
      if (opt.bind) opt.bind(finish); // lets a row inside the dialog close it with a value
      const first = form.querySelector("input, textarea, select");
      if (first && (C.canAutoFocus() || opt.focus)) setTimeout(() => first.focus(), 30);
    });
  }
  // The phone app asks this when Back is pressed: a dialog closes first.
  window.OnismBack = () => {
    if (!MODAL_CLOSE) return false;
    MODAL_CLOSE();
    if (!$("term").hidden) backToTyping(ACTIVE());
    return true;
  };
  async function ask(title, label, opt = {}) {
    const input = opt.multi
      ? h("textarea", { class: "field srv-ta", rows: opt.rows || 4, placeholder: opt.placeholder || "", autocapitalize: "off", autocorrect: "off", spellcheck: "false" })
      : h("input", { class: "field", type: opt.type || "text", placeholder: opt.placeholder || "", autocapitalize: "off", autocorrect: "off", spellcheck: "false", enterkeyhint: "done" });
    input.value = opt.value || "";
    const v = await modal(title, [label ? h("p", { class: "set-note", text: label }) : null, input].filter(Boolean),
      [{ text: "Cancel", value: null }, { text: opt.ok || "OK", value: () => input.value, cls: opt.danger ? "btn-primary" : "btn-light", submit: true }], { focus: true });
    return v == null ? null : String(v);
  }
  async function confirmBox(title, text, ok, danger, extra) {
    return !!(await modal(title, [h("p", { class: "set-note", text }), extra || null].filter(Boolean),
      [{ text: "Cancel", value: false }, { text: ok || "OK", value: true, cls: danger ? "btn-primary" : "btn-light" }]));
  }
  // A list to pick one thing from: rows are {id, title, sub, ico, mono}.
  // (A row answers through the Cancel button, so the picked id is read after.)
  async function pickList(title, note, rows, opt = {}) {
    const wrap = $("srv-modal");
    wrap._pick = null;
    const box = h("div", { class: "card rows srv-pick" });
    const draw = (q) => box.replaceChildren(...rows.filter((r) => !q || (r.title + " " + (r.sub || "")).toLowerCase().includes(q)).map((r) =>
      h("button", { type: "button", class: "row compact", "data-id": r.id }, r.ico ? icon(r.ico, "glyph") : (r.item ? srvBadge(r.item) : letter(r.title)),
        h("span", { class: "row-main" }, h("div", { class: "row-title", text: r.title }), r.sub ? h("div", { class: "row-sub" + (r.mono ? " mono" : ""), text: r.sub }) : null))));
    draw("");
    const search = opt.search ? h("input", { class: "field", type: "search", placeholder: "Search", autocapitalize: "off", autocorrect: "off", spellcheck: "false", oninput: (e) => draw(e.target.value.trim().toLowerCase()) }) : null;
    await modal(title, [note ? h("p", { class: "set-note", text: note }) : null, search, box].filter(Boolean), [{ text: "Cancel", value: null }]);
    const id = wrap._pick; wrap._pick = null;
    return id;
  }
  function pick(title, note) {
    if (!SV.items.length) { toast("Add a server first", { red: true }); return Promise.resolve(null); }
    return pickList(title, note, SV.items.map((it) => ({ id: it.id, title: it.title, sub: target(it), item: it })));
  }
  // Row buttons inside a pick dialog answer with their data-id.
  document.addEventListener("click", (e) => {
    const r = e.target.closest && e.target.closest(".srv-pick [data-id]");
    if (!r) return;
    const wrap = $("srv-modal");
    const cancel = wrap.querySelector(".btn-row .btn");
    wrap._pick = r.dataset.id;
    if (cancel) cancel.click();
  });

  const target = (it) => { const u = fv(it, "user"), hst = fv(it, "host"), p = fv(it, "port"); return (u ? u + "@" : "") + hst + (p && p !== "22" ? ":" + p : ""); };
  const itemOf = (id) => SV.items.find((x) => x.id === id);
  const statusOf = (id) => ((SV.mon && SV.mon.servers) || []).find((x) => x.id === id);

  // ---------- SSH calls with host-key trust ----------
  // An SSH call; a server ONISM doesn't know yet, or one that wants a
  // browser check, is handled on the way (the retry can meet the next one).
  async function ssh(id, path, body, round = 0) {
    try { return await api("/api/x/" + path, body); }
    catch (e) {
      if (round > 2) throw e;
      if (e.code === "unknown_host") {
        if (await trustPrompt(id, e.data)) return ssh(id, path, body, round + 1);
        throw quiet(e);
      }
      if (e.code === "host_changed") { changedPrompt(id, e.data); throw quiet(e); }
      if (e.code === "ssh_check") {
        if (await checkPrompt(id, e.data)) return ssh(id, path, body, round + 1);
        throw quiet(e);
      }
      throw e;
    }
  }
  // The computer runs Tailscale SSH, which holds a login until it has been
  // approved in a browser (and asks again every so often).
  async function checkPrompt(id, d) {
    const it = itemOf(id), name = (it && it.title) || d.addr;
    const go = await modal("Approve in your browser", [
      h("p", { class: "set-note", text: name + " uses Tailscale SSH. It lets this device in only after you approve the login on Tailscale's page, and asks again from time to time." }),
      h("p", { class: "set-note mono", text: d.url }),
      h("p", { class: "set-note", text: "To use ONISM's saved password or key instead, turn Tailscale SSH off on that computer (tailscale set --ssh=false): its own SSH server answers then." }),
    ], [{ text: "Cancel", value: false }, { text: "Open the page", value: true, cls: "btn-primary" }]);
    if (!go) return false;
    openURL(d.url);
    return !!(await modal("Approved?", [h("p", { class: "set-note", text: "When Tailscale's page says the login is approved, come back and try again." })],
      [{ text: "Cancel", value: false }, { text: "Try again", value: true, cls: "btn-primary" }]));
  }
  async function trustPrompt(id, d) {
    const it = itemOf(id);
    const ok = await modal("New server", [
      h("p", { class: "set-note", text: "First connection to " + ((it && it.title) || d.addr) + " (" + d.addr + "). This is its identity:" }),
      h("div", { class: "fp" }, h("span", { class: "label", text: d.key_type || "key" }), h("code", { text: d.fingerprint || "" })),
      h("p", { class: "set-note", text: "If you can, check it matches the server's own (ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub). ONISM remembers it and stops if it ever changes." }),
    ], [{ text: "Cancel", value: false }, { text: "Trust", value: true, cls: "btn-light" }]);
    if (!ok) return false;
    await api("/api/x/ssh/trust", { id, key: d.key });
    buzz("tick");
    return true;
  }
  async function changedPrompt(id, d) {
    const forget = await modal("Server identity changed", [
      h("p", { class: "set-note warn", text: "The server at " + d.addr + " answered with a different identity than before. That happens after a reinstall, or when someone is in the middle. ONISM didn't connect." }),
      h("div", { class: "fp" }, h("span", { class: "label", text: "Now" }), h("code", { text: d.fingerprint || "" })),
      h("p", { class: "set-note", text: "Forget the old identity only if you know the server was rebuilt." }),
    ], [{ text: "Close", value: false }, { text: "Forget old identity", value: true, cls: "btn-primary" }]);
    if (forget) { await busy(null, () => api("/api/x/ssh/forget", { id })); toast("Forgotten. Connect again to trust the new identity."); }
  }

  // ---------- data ----------
  async function loadData() {
    const [items, mon] = await Promise.all([
      api("/api/items?type=server&all=1"),
      api("/api/monitor/status").catch(() => null),
    ]);
    SV.items = (items.items || []).filter((x) => !x.archived);
    SV.mon = mon;
    SV.loaded = Date.now();
  }
  let loading = null;
  async function load() {
    render();
    if (loading) return loading;
    loading = loadData().then(() => { render(); }).catch(oops).finally(() => { loading = null; });
    return loading;
  }
  function wipe() {
    SV.items = []; SV.mon = null; SV.host = null; SV.panel = null; SV.usage = {};
    IN.log.length = 0;
    closeAllTerms();
    if (window.OnismScreen) window.OnismScreen.close();
    restored = false;
    $("srv-modal").hidden = true; $("srv-modal").replaceChildren();
    if (view()) view().replaceChildren();
  }

  // ---------- render ----------
  function render() {
    const v = view();
    if (!v || S.view !== "servers") return;
    const kids = [];
    if (SV.host) kids.push(...renderHost());
    else {
      kids.push(h("div", { class: "chips scroll-x srv-tabs", role: "group", "aria-label": "Servers" },
        TABS.map(([k, label, ico]) => h("button", { type: "button", class: "chip", "aria-pressed": String(SV.tab === k), onclick: () => { SV.tab = k; render(); refreshTab(); } },
          icon(ico, "chip-ico"), label, k === "sessions" && TERMS.length ? h("span", { class: "chip-n", text: " " + TERMS.length }) : null,
          k === "claude" && waitingCount() ? h("span", { class: "dot red sm" }) : null))));
      const fn = { hosts: renderHosts, sessions: renderSessions, claude: renderClaude, snippets: renderSnippets, keys: renderKeysTab, sites: renderSites }[SV.tab];
      kids.push(...fn());
    }
    // Rows that scroll sideways keep their place when the view is drawn
    // again: the row of tabs used to jump back to its start on every tap.
    const rows = () => [...v.querySelectorAll(".scroll-x, .recent-row")];
    const at = {};
    for (const el of rows()) at[el.className] = el.scrollLeft;
    v.replaceChildren(...kids.filter(Boolean));
    for (const el of rows()) if (at[el.className]) el.scrollLeft = at[el.className];
    const on = v.querySelector(".srv-tabs .chip[aria-pressed=true]");
    if (on) { // and the chosen tab is in sight
      const box = on.parentNode, b = box.getBoundingClientRect(), r = on.getBoundingClientRect();
      if (r.left < b.left + 12) box.scrollLeft -= b.left + 12 - r.left;
      else if (r.right > b.right - 12) box.scrollLeft += r.right - (b.right - 12);
    }
    liveKick(LIVE.at ? LIVE_EVERY : 800);
  }
  function refreshTab() {
    if (SV.tab === "sessions") loadSessions();
    if (SV.tab === "keys") loadKeys();
    if (SV.tab === "snippets") loadSnippets();
  }
  const waitingCount = () => (((SV.mon || {}).claude) || []).filter((c) => c.state === "waiting").length;

  // ---------- HOSTS ----------
  // The overview: one card a server, with its vitals as rings.
  // The servers a terminal was last opened on, for one-tap chips on the overview.
  const RECENT_KEY = "onism.recent.servers";
  function recentIds() { try { return JSON.parse(lsGet(RECENT_KEY) || "[]").filter((x) => typeof x === "string"); } catch { return []; } }
  function noteRecent(id) { try { lsSet(RECENT_KEY, JSON.stringify([id, ...recentIds().filter((x) => x !== id)].slice(0, 4))); } catch { /* private mode */ } }
  function renderHosts() {
    if (!SV.loaded) return [h("div", { class: "skeleton" }), h("div", { class: "skeleton" })];
    const out = [];
    out.push(h("div", { class: "result-bar" },
      h("span", { class: "result-meta label" }, ...hostsMeta()),
      h("span", { class: "bar-btns" },
        h("button", { type: "button", class: "sort-btn label", onclick: () => importServers() }, icon("download"), "Import"),
        h("button", { type: "button", class: "sort-btn label", onclick: (e) => checkNow(e.currentTarget) }, icon("refresh"), "Check"))));
    if (!SV.items.length) {
      out.push(emptyState("No servers yet. Add one with its host, user and password or key, or bring in the ones you already have.", "Add server", () => show("add")),
        h("div", { class: "btn-row center" }, btn("Import servers", () => importServers(), "btn-light")));
      return out;
    }
    const recent = recentIds().map(itemOf).filter(Boolean);
    if (recent.length && SV.items.length > 2) {
      out.push(h("div", { class: "chips recent-row" }, h("span", { class: "label", text: "Jump in" }),
        recent.map((it) => h("button", { type: "button", class: "chip lc", title: "Terminal on " + it.title, onclick: () => terminal(it.id, "tmux").catch(oops) }, icon("terminal"), h("span", { text: it.title })))));
    }
    const downs = downList();
    out.push(h("div", { class: "srv-alert", id: "srv-downs", hidden: downs.length ? null : "" }, h("span", { class: "dot red sm" }), h("span", { text: downs.length + " down: " + downs.map((x) => x.title).join(", ") })));
    out.push(h("div", { class: "srv-cards" }, SV.items.map(hostCard)));
    return out;
  }
  const downList = () => SV.items.filter((it) => { const m = statusOf(it.id); return m && m.status && !m.status.up; });
  // "3 servers · 2 up, 1 down · Live" (or when they were last checked).
  function hostsMeta() {
    const ran = SV.mon && SV.mon.ran && !String(SV.mon.ran).startsWith("0001") ? "checked " + rel(SV.mon.ran) : "not checked yet";
    const sts = SV.items.map((it) => (statusOf(it.id) || {}).status).filter(Boolean);
    const up = sts.filter((x) => x.up).length, down = sts.length - up;
    const text = SV.items.length + " server" + (SV.items.length === 1 ? "" : "s") + (sts.length ? " · " + up + " up" + (down ? ", " + down + " down" : "") : "") + " · ";
    return liveFresh() ? [text, h("span", { class: "live-tag" }, h("i", { class: "live-dot" }), "Live")] : [text + ran];
  }

  // ---------- live ----------
  // While the overview (or one server's page) is on screen, its numbers are
  // read again every few seconds and put into the page in place: nothing
  // moves, and a tap is never lost to a redraw.
  const LIVE = { timer: null, busy: false, at: 0, fails: 0 };
  // The numbers didn't come this once (a hiccup, not a refused key): the
  // ones from a moment ago stay on screen instead of the gauges vanishing.
  function keepStats(old, st) {
    if (st.up && st.mode === "stats" && !st.stats && !st.error && old && old.stats) {
      const at = old.stats_at || Date.parse(old.checked) || 0;
      if (Date.now() - at < 180000) { st.stats = old.stats; st.stats_at = at; }
    }
    return st;
  }
  // A watched server that answers but gives no numbers: why, in a few words.
  const noStats = (st) => (st && st.up && st.mode === "stats" && !st.stats ? (st.error ? (/tailscale/i.test(st.error) ? "No numbers: " + st.error : /accepted/.test(st.error) ? "Monitoring stopped: the server no longer accepts ONISM's monitor key" : "Monitoring stopped: the server answers, but without its numbers") : "No numbers right now" + (st.no_stats ? ": " + st.no_stats : "")) : "");
  const LIVE_EVERY = 4000;
  const liveFresh = () => Date.now() - LIVE.at < 20000;
  function liveWanted() {
    return S.view === "servers" && document.visibilityState === "visible" && $("term").hidden && SV.loaded &&
      ((SV.host && !SV.panel) || (!SV.host && SV.tab === "hosts")) && !!(SV.mon && (SV.mon.servers || []).length);
  }
  function liveKick(ms) {
    if (LIVE.timer || LIVE.busy || !liveWanted()) return;
    LIVE.timer = setTimeout(liveTick, ms == null ? LIVE_EVERY : ms);
  }
  async function liveTick() {
    LIVE.timer = null;
    if (LIVE.busy || !liveWanted()) return;
    LIVE.busy = true;
    try {
      const one = SV.host;
      const r = await api("/api/x/monitor/live", one ? { ids: [one] } : {});
      for (const st of r.servers || []) { const m = statusOf(st.id); if (m) m.status = keepStats(m.status, st); }
      LIVE.at = Date.now(); LIVE.fails = 0;
      if (liveWanted() && SV.host === one) livePaint();
    } catch { LIVE.fails++; }
    LIVE.busy = false;
    liveKick(LIVE.fails ? Math.min(60000, LIVE_EVERY * 2 ** LIVE.fails) : LIVE_EVERY);
  }
  function livePaint() {
    const v = view();
    if (!v) return;
    if (SV.host) {
      const it = itemOf(SV.host);
      if (!it) return;
      const fresh = h("div", null, ...renderHost().filter(Boolean));
      for (const sel of [".srv-hero .row-sub", ".srv-stats", "#srv-host-alert", "#srv-web"]) {
        const a = v.querySelector(sel), b = fresh.querySelector(sel);
        if (!a !== !b) { render(); return; } // something appeared or went: draw it all
        if (a && b) a.replaceWith(b);
      }
      return;
    }
    const cards = v.querySelectorAll(".srv-card[data-id]");
    if (cards.length !== SV.items.length) { render(); return; }
    for (const el of cards) {
      const it = itemOf(el.dataset.id);
      if (!it) { render(); return; }
      const fresh = hostCard(it);
      const ra = el.querySelector(".rings"), rb = fresh.querySelector(".rings");
      if (!ra !== !rb) { el.replaceWith(fresh); continue; }
      el.className = fresh.className;
      el.querySelector(".srv-card-top").replaceWith(fresh.querySelector(".srv-card-top"));
      if (ra && rb) { const xs = ra.children, ys = rb.children; for (let i = 0; i < xs.length && i < ys.length; i++) ringTo(xs[i], ys[i]); }
      const ca = el.querySelector(".srv-claude-line"), cb = fresh.querySelector(".srv-claude-line");
      if (ca && cb) ca.replaceWith(cb); else if (ca) ca.remove(); else if (cb) el.insertBefore(cb, el.querySelector(".srv-web-line") || el.querySelector(".srv-card-foot"));
      const wa = el.querySelector(".srv-web-line"), wb = fresh.querySelector(".srv-web-line");
      if (wa && wb) wa.replaceWith(wb); else if (wa) wa.remove(); else if (wb) el.insertBefore(wb, el.querySelector(".srv-card-foot"));
      el.querySelector(".foot-text").textContent = fresh.querySelector(".foot-text").textContent;
    }
    const meta = v.querySelector(".result-meta");
    if (meta) meta.replaceChildren(...hostsMeta());
    const downs = downList(), box = $("srv-downs");
    if (box) { box.hidden = !downs.length; box.lastChild.textContent = downs.length + " down: " + downs.map((x) => x.title).join(", "); }
  }
  document.addEventListener("visibilitychange", () => liveKick(600));

  // ---------- import servers ----------
  // Bring in servers from an SSH config (what OpenSSH, Termius and most SSH
  // apps use), a CSV or a plain list.
  async function importServers() {
    const ta = h("textarea", { class: "field srv-ta", rows: 6, autocapitalize: "off", autocorrect: "off", spellcheck: "false",
      placeholder: "Host web\n  HostName 203.0.113.10\n  User deploy\n\nor one a line:\nweb deploy@203.0.113.10\nroot@10.0.0.5:2222" });
    const file = h("input", { type: "file", hidden: "", accept: ".txt,.csv,.conf,.config,text/*,*/*" });
    file.addEventListener("change", async () => { const f = file.files && file.files[0]; if (f) { if (f.size > 2e6) { toast("That file is too big", { red: true }); return; } ta.value = await f.text(); } });
    const keys = h("input", { type: "checkbox", checked: "" });
    const local = !isApp();
    let pick = null; // set by the button inside the dialog
    const body = [
      h("p", { class: "set-note", text: "Paste an SSH config, a CSV, or one server a line. Servers you already have are skipped." }),
      ta,
      h("div", { class: "btn-row" }, h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: () => file.click() }, icon("folder"), "Choose a file"), file),
      local ? h("div", { class: "import-local" },
        h("div", { class: "label", text: "Or straight from this computer" }),
        h("label", { class: "check-row" }, keys, h("span", { text: "Bring in the key files too (kept encrypted in ONISM, so your phone can log in as well)" })),
        h("div", { class: "btn-row" }, h("button", { type: "button", class: "btn btn-light btn-sm", onclick: () => { pick = "local"; MODAL_CLOSE && MODAL_CLOSE(); } }, icon("laptop"), "Import ~/.ssh/config"))) : null,
      h("details", { class: "import-help" }, h("summary", { text: "Coming from Termius?" }),
        h("p", { class: "set-note", text: "Termius keeps its hosts in its own account, not in a file. Two ways across: if those servers are also in ~/.ssh/config on a computer, import that. Otherwise write one line a server here (a name, then user@host), which takes a minute for a handful of servers. Passwords and keys are then added on each server's page." })),
    ].filter(Boolean);
    let v = await modal("Import servers", body, [
      { text: "Cancel", value: null },
      { text: "Import", value: "text", cls: "btn-primary" },
    ], { wide: true });
    v = v || pick;
    if (!v) return;
    try {
      let r;
      if (v === "local") r = await api("/api/import?kind=sshlocal" + (keys.checked ? "&keys=1" : ""), {});
      else {
        if (!ta.value.trim()) { toast("Nothing to import: paste the servers first", { red: true }); return; }
        r = await apiUpload("/api/import?kind=servers", new Blob([ta.value], { type: "text/plain" }), "text/plain");
      }
      await loadData(); render();
      const parts = [r.added + " server" + (r.added === 1 ? "" : "s") + " added"];
      if (r.keys) parts.push(r.keys + " key" + (r.keys === 1 ? "" : "s") + " brought in");
      if (r.skipped) parts.push(r.skipped + " skipped (already here, or git hosts)");
      if ((r.warnings || []).length) await modal("Imported", [h("p", { class: "set-note", text: parts.join(" · ") }), h("ul", { class: "import-warn" }, r.warnings.map((w) => h("li", { text: w })))], [{ text: "OK", value: true, cls: "btn-light" }]);
      else toast(parts.join(" · "));
      if (r.added) buzz("success");
    } catch (e) { oops(e); }
  }
  function hostCard(it) {
    const m = statusOf(it.id), st = m && m.status, s = st && st.stats;
    const isDown = st && !st.up;
    const sub = isDown ? (st.error || "Not answering") : s ? (s.os || s.kernel || target(it)) : target(it);
    const pill = isDown ? h("span", { class: "state-pill down", text: "Down" })
      : st ? h("span", { class: "state-pill up", text: "Up" }) : h("span", { class: "state-pill", text: "Not watched" });
    const open = () => openHost(it.id);
    const foot = [];
    if (s) { foot.push("Up " + upFor(s.uptime)); if (s.users >= 0) foot.push(s.users + (s.users === 1 ? " user" : " users")); if (s.battery >= 0) foot.push("Battery " + s.battery + "%"); }
    else if (st && st.up && st.mode === "ping") foot.push("Answers in " + st.ms + " ms");
    else if (noStats(st)) foot.push(st.error ? "Monitoring stopped · tap to fix" : "No numbers right now");
    // Not watched yet: say what monitoring gives, with the button right here.
    const offerWatch = !s && !isDown && !noStats(st) && !(m && m.keyed) && fv(it, "monitor") !== "off" && !(st && st.up && st.mode === "ping");
    const lim = (m && m.limits) || {};
    const card = h("div", { class: "srv-card widget" + (isDown ? " down" : ""), "data-id": it.id, role: "button", tabindex: "0", onclick: open,
      onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } } },
      h("div", { class: "srv-card-top" }, srvBadge(it),
        h("div", { class: "row-main" }, h("div", { class: "row-title", text: it.title }), h("div", { class: "row-sub", text: sub })),
        pill),
      s ? h("div", { class: "rings" }, ring("CPU", s.cpu, null, lim.cpu), ring("Memory", s.mem_pct, null, lim.mem), ring("Disk", s.disk_pct, null, lim.disk), netRing(s)) : null,
      s && m.history && m.history.length > 6 ? h("div", { class: "card-spark", title: "CPU, last 24 hours" }, h("span", { class: "label", text: "CPU 24h" }),
        spark(m.history.map((p) => p.up ? p.cpu : 0), { max: 100, w: 200, h: 18, down: m.history.map((p) => !p.up) })) : null,
      s && s.claude && s.claude.length ? h("div", { class: "srv-claude-line" }, h("span", { class: "dot sm" + (s.claude.some((c) => c.event === "notify") ? " red" : "") }), claudeSummary(s.claude)) : null,
      webChips(it, s, 3),
      offerWatch ? h("p", { class: "srv-watch-hint", text: "Turn on monitoring to see its CPU, memory and disk, and get told when it goes down." }) : null,
      h("div", { class: "srv-card-foot" }, h("span", { class: "foot-text", text: foot.join("  ·  ") }),
        fv(it, "personal") === "on" ? h("button", { type: "button", class: "btn btn-sm btn-ghost srv-power-btn", title: "Shut down " + it.title, "aria-label": "Shut down " + it.title,
          onclick: (e) => { e.stopPropagation(); powerOff(it, e.currentTarget).catch(oops); } }, icon("power")) : null,
        offerWatch ? h("button", { type: "button", class: "btn btn-sm btn-ghost", onclick: (e) => { e.stopPropagation(); const b = e.currentTarget;
          busy(b, async () => { await ssh(it.id, "monitor/enable", { id: it.id }); await loadData(); render(); toast("Monitoring on"); buzz("success"); }); } }, icon("gauge"), "Watch") : null,
        h("button", { type: "button", class: "btn btn-sm btn-light", onclick: (e) => { e.stopPropagation(); terminal(it.id, "tmux").catch(oops); } }, icon("terminal"), "Terminal")));
    return card;
  }
  // ---------- websites a computer runs ----------
  // From its stats: the ports its own programs listen on (a dev server,
  // a site in a container). One that listens on every address opens
  // straight over Tailscale (the computer's address and the port); one
  // that only listens on localhost opens through an SSH tunnel to a port
  // on this device.
  // A project folder first (what someone started), then named programs,
  // then the system's own (a container, tailscale serve).
  const webRank = (w) => (w.dir && w.dir.startsWith("~/") ? 0 : w.proc ? 1 : 2);
  const webSites = (s) => ((s && s.web) || []).slice().sort((a, b) => webRank(a) - webRank(b) || a.port - b.port);
  function webTitle(w) {
    const d = (w.dir || "").replace(/\/+$/, "");
    const leaf = d && d !== "~" && d !== "/" ? d.split("/").pop() : "";
    return leaf || w.proc || (w.port === 443 || w.port === 80 ? "Web server" : "Service");
  }
  function webHost(it, st, w) {
    if (st && st.mode === "self") return location.hostname || "127.0.0.1"; // this computer
    const host = w.addr || fv(it, "host") || "";
    return host.includes(":") ? "[" + host + "]" : host;
  }
  const webScheme = (w) => (w.port === 443 || w.port === 8443 ? "https" : "http");
  function webDirect(it, st, w) {
    return (st && st.mode === "self") || w.public;
  }
  // tunnel: through SSH even when Tailscale could reach it (a firewall in the way).
  async function openWeb(it, w, b, tunnel) {
    const st = (statusOf(it.id) || {}).status;
    if (!tunnel && webDirect(it, st, w)) {
      openURL(webScheme(w) + "://" + webHost(it, st, w) + ":" + w.port + "/");
      return;
    }
    await busy(b || null, async () => {
      const r = await ssh(it.id, "web/open", { id: it.id, port: w.port });
      SESS.forwards = r.forwards || SESS.forwards;
      nativeKeep(); // the phone keeps ONISM (and so the tunnel) running while it's open
      openURL(r.url);
      toast(tunnel ? "Opened through SSH" : it.title + " only serves it to itself: opened through SSH");
    });
  }
  // The sites a Claude session's project serves: started in its folder or
  // one below it (a monorepo's frontend/), or the session runs inside the
  // site's own folder. A folder is "~/…" in the stats and absolute in the
  // session, so both are compared home-relative.
  function tilde(p, home) {
    p = String(p || "").replace(/\/+$/, "");
    if (home && home !== "/" && (p === home || p.startsWith(home + "/"))) return "~" + p.slice(home.length);
    return p.replace(/^\/(home\/[^/]+|root|Users\/[^/]+)(?=\/|$)/, "~"); // an older ONISM didn't say
  }
  function sitesOf(c) {
    const st = (statusOf(c.server) || {}).status, home = st && st.stats && st.stats.home, cwd = tilde(c.cwd, home);
    if (!cwd || cwd === "~" || cwd === "/" || !st || !st.stats) return [];
    return webSites(st.stats).filter((w) => {
      const d = tilde(w.dir, home);
      return d && d !== "~" && d !== "/" && (d === cwd || d.startsWith(cwd + "/") || cwd.startsWith(d + "/"));
    });
  }

  // A row of small buttons, one a site (cards, the Claude tab).
  function webChips(it, s, max) {
    const ws = webSites(s);
    if (!ws.length) return null;
    const shown = ws.slice(0, max || 3);
    return h("div", { class: "srv-web-line" }, icon("globe"),
      ...shown.map((w) => h("button", { type: "button", class: "chip web-chip", title: (w.dir || w.proc || "") + " · port " + w.port,
        onclick: (e) => { e.stopPropagation(); openWeb(it, w, e.currentTarget).catch(oops); } },
      h("span", { text: webTitle(w) }), h("span", { class: "mono mute", text: ":" + w.port }))),
      ws.length > shown.length ? h("button", { type: "button", class: "chip web-chip", text: "+" + (ws.length - shown.length), onclick: (e) => { e.stopPropagation(); openHost(it.id); } }) : null);
  }
  // The server page's list, with how each one opens.
  function webSection(it, st, s) {
    const ws = webSites(s);
    if (!ws.length && !(s && s.web_known)) return null;
    const rows = ws.map((w) => {
      const direct = webDirect(it, st, w);
      const url = webScheme(w) + "://" + webHost(it, st, w) + ":" + w.port;
      return h("div", { class: "row compact web-row", role: "button", tabindex: "0", onclick: (e) => openWeb(it, w, e.currentTarget.querySelector(".row-side")).catch(oops),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openWeb(it, w).catch(oops); } } },
        h("span", { class: "row-main" },
          h("div", { class: "row-title" }, webTitle(w), h("span", { class: "mono mute", text: "  :" + w.port })),
          h("div", { class: "row-sub", text: [w.proc, w.dir, direct ? (st && st.mode === "self" ? "on this computer" : "over Tailscale · " + url.replace(/^https?:\/\//, "")) : "localhost only · opens through SSH"].filter(Boolean).join("  ·  ") })),
        direct && !(st && st.mode === "self") ? h("button", { type: "button", class: "btn btn-ghost btn-sm web-ssh", text: "SSH", "aria-label": "Open " + webTitle(w) + " through SSH", title: "If it doesn't open directly (a firewall on " + it.title + "), go through SSH",
          onclick: (e) => { e.stopPropagation(); openWeb(it, w, e.currentTarget, true).catch(oops); } }) : null,
        h("button", { type: "button", class: "btn btn-light btn-sm row-side", text: "Open", onclick: (e) => { e.stopPropagation(); openWeb(it, w, e.currentTarget).catch(oops); } }));
    });
    const local = ws.some((w) => !w.public) && !(st && st.mode === "self");
    return h("div", { id: "srv-web" }, sectionH("Websites running"),
      ws.length ? h("div", { class: "card rows" }, rows) : h("p", { class: "set-note", text: "Nothing running on a port right now. Start a dev server on " + it.title + " (npm run dev, …) and it shows up here within a minute." }),
      local ? h("p", { class: "set-note", text: "\"localhost only\" sites open through SSH. To open one straight over Tailscale, start it on every address: npm run dev -- --host (Vite), next dev -H 0.0.0.0, python -m http.server --bind 0.0.0.0." }) : null);
  }

  function claudeSummary(cs) {
    const w = cs.filter((c) => c.event === "notify").length, k = cs.filter((c) => c.event === "working").length;
    return "Claude: " + [w ? w + " waiting" : "", k ? k + " working" : "", cs.length - w - k ? cs.length - w - k + " idle" : ""].filter(Boolean).join(", ");
  }
  async function checkNow(b, claudeOnly) {
    await busy(b, async () => {
      const r = await api("/api/x/monitor/run", claudeOnly ? { claude: true } : {});
      await loadData();
      render();
      const n = (r.alerts || []).length;
      toast(n ? n + " alert" + (n > 1 ? "s" : "") + ": " + r.alerts.map((a) => a.title).join("; ") : "All checked");
    });
  }

  // ---------- one server ----------
  function openHost(id, panel) {
    if (id !== SV.host) SV.files.path = "";
    SV.host = id; SV.panel = panel || null;
    if (panel) { PANEL.data = null; PANEL.err = null; PANEL.loading = true; }
    if (S.view !== "servers") show("servers"); else render();
    window.scrollTo(0, 0);
    if (panel) loadPanel();
  }
  function hostBack() {
    if (SV.panel) { SV.panel = null; render(); return; }
    SV.host = null; render();
  }
  function renderHost() {
    const it = itemOf(SV.host);
    if (!it) {
      if (!SV.loaded) return [h("div", { class: "skeleton" })];
      SV.host = null; return renderHosts();
    }
    const back = h("button", { type: "button", class: "btn btn-ghost btn-sm sub-back", onclick: hostBack }, icon("back"), SV.panel ? it.title : "Servers");
    if (SV.panel) return [back, ...renderPanel(it)];
    const m = statusOf(it.id), st = m && m.status, s = st && st.stats, hist = (m && m.history) || [];
    const out = [back];
    const face = h("button", { type: "button", class: "face-btn", "aria-label": "Change the icon", title: "Change the icon", onclick: () => pickIcon(it) }, srvBadge(it, "lg"));
    out.push(h("div", { class: "srv-hero" }, face,
      h("div", { class: "row-main" }, h("h1", { class: "item-title", text: it.title }),
        h("div", { class: "row-sub" }, stateDot(st), h("span", { text: " " + target(it) + (st ? "  ·  " + (st.up ? "up" : "Down") + (st.ms ? " · " + st.ms + " ms" : "") + " · " + rel(st.checked) : "") })))));
    if (st && !st.up && st.error) out.push(h("div", { class: "srv-alert", id: "srv-host-alert" }, h("span", { class: "dot red sm" }), st.error));
    else if (noStats(st)) out.push(h("div", { class: "widget srv-note", id: "srv-host-alert" },
      h("p", { class: "mute", text: noStats(st) + (st.error ? ". Turn it on again to get CPU, memory, disk and running websites back." : ". ONISM keeps trying; if it stays like this, turn monitoring on again.") }),
      btn("Turn monitoring on again", (e) => busy(e.currentTarget, async () => { await ssh(it.id, "monitor/enable", { id: it.id }); await loadData(); render(); toast("Monitoring on"); }), "btn-light")));
    const lim = (m && m.limits) || {};
    const pAt = SV.powerAt[it.id];
    if (pAt && pAt * 1000 > Date.now() - 90000) out.push(h("div", { class: "widget srv-power-banner" },
      icon("power", "glyph"), h("span", { text: (pAt * 1000 > Date.now() ? "Shutting down at " : "Shut down at ") + C.hm12(new Date(pAt * 1000)) }),
      pAt * 1000 > Date.now() ? btn("Cancel", (e) => powerCancel(it, e.currentTarget), "btn-light") : null));
    out.push(h("div", { class: "srv-actions" },
      bigBtn("terminal", "Terminal", "Keeps running", () => terminal(it.id, "tmux"), true),
      bigBtn("spark", "Claude", fv(it, "claude_dir") ? base(fv(it, "claude_dir")) : "In tmux", () => startClaudeHere(it)),
      bigBtn("folder", "Files", "Upload, download", () => openHost(it.id, "files")),
      bigBtn("code", "Shell", "Without tmux", () => terminal(it.id, "shell")),
      Object.assign(bigBtn("desktop", "Screen", "See the desktop and control it", () => window.OnismScreen.open(it.id)), { className: "srv-big wide" }),
      fv(it, "personal") === "on" ? Object.assign(bigBtn("power", "Shut down", "Checks what's running first", () => powerOff(it)), { className: "srv-big power" }) : null));
    if (s) {
      out.push(h("div", { class: "widget srv-stats" },
        meter("CPU", s.cpu, (s.cores || "?") + " cores · load " + (s.load1 || 0).toFixed(2), lim.cpu),
        meter("Memory", s.mem_pct, gb(s.mem_used) + " of " + gb(s.mem_total) + (s.swap_used ? " · swap " + gb(s.swap_used) : ""), lim.mem),
        meter("Disk", s.disk_pct, (s.disks || []).length ? (s.disks.find((d) => d.pct === s.disk_pct) || s.disks[0]).mount : "", lim.disk),
        h("div", { class: "srv-facts" },
          fact("Uptime", upFor(s.uptime)), fact("Host", s.host || "–"),
          s.os ? fact("System", s.os) : null,
          s.net_rx >= 0 ? fact("Network", "↑ " + rate(s.net_tx) + "/s  ↓ " + rate(s.net_rx) + "/s") : null,
          s.users >= 0 ? fact("Logged in", s.users + (s.users === 1 ? " user" : " users")) : null,
          s.battery >= 0 ? fact("Battery", s.battery + "%" + (s.charging ? ", charging" : "")) : null)));
      out.push(webSection(it, st, s));
      if (s.old && st.mode === "stats") out.push(h("div", { class: "widget srv-note" },
        h("p", { class: "mute", text: "Monitoring on this server was set up by an older ONISM, so it doesn't show the websites it runs (or, older still, its network speed and users) yet." }),
        btn("Update monitoring", (e) => busy(e.currentTarget, async () => { await ssh(it.id, "monitor/enable", { id: it.id }); await api("/api/x/monitor/run", {}); await loadData(); render(); toast("Monitoring updated"); }), "btn-light")));
      if (hist.length > 2) out.push(chart24(hist, s.cores, lim));
      if ((s.disks || []).length > 1) {
        out.push(sectionH("Disks"), h("div", { class: "card rows" }, s.disks.map((d) => h("div", { class: "row compact" },
          h("span", { class: "row-main" }, h("div", { class: "row-title mono", text: d.mount }), h("div", { class: "row-sub", text: gb(d.used) + " of " + gb(d.size) })),
          h("span", { class: "row-side" + (d.pct >= 90 ? " red" : ""), text: pctText(d.pct) })))));
      }
      const tm = s.tmux || [];
      if (tm.length) {
        out.push(sectionH("Tmux sessions"), h("div", { class: "card rows" }, tm.map((n) => h("div", { class: "row compact", role: "button", tabindex: "0", onclick: () => terminal(it.id, "attach", { name: n }).catch(oops), onkeydown: (e) => { if (e.key === "Enter" && e.target === e.currentTarget) terminal(it.id, "attach", { name: n }).catch(oops); } },
          h("span", { class: "row-main" }, h("div", { class: "row-title mono", text: n }), h("div", { class: "row-sub", text: n.startsWith("claude-") ? "Claude Code" : "tmux" })),
          h("span", { class: "row-side", text: "Attach" }),
          h("button", { type: "button", class: "icon-btn sm end-btn", "aria-label": "End session " + n, title: "End this session", onclick: (e) => { e.stopPropagation(); endTmux(it, n); } }, icon("power"))))));
      }
    } else if (m) {
      out.push(h("p", { class: "set-note", text: st ? (st.mode === "ping" ? "Only reachability is checked. Turn on monitoring below for CPU, memory and disk." : noStats(st) ? "" : "No numbers yet.") : "Not checked yet. Tap Check now." }));
    }
    out.push(sectionH("Tools"), h("div", { class: "card rows" },
      toolRow("chip", "Processes", "What is using the CPU and memory", () => openHost(it.id, "procs")),
      toolRow("box", "Docker", "Containers, logs, restart", () => openHost(it.id, "docker")),
      toolRow("cog", "Services", "systemd units, failed ones first", () => openHost(it.id, "services")),
      toolRow("shield", "Security check", "Updates, open ports, SSH settings", () => openHost(it.id, "security")),
      toolRow("swap", "Port forwards", fv(it, "forwards") || "Reach a port on the server from here, or the other way", () => openHost(it.id, "forwards")),
      toolRow("desktop", "Screen settings", fv(it, "vnc_port") ? "VNC on port " + fv(it, "vnc_port") : "VNC, found by itself", () => window.OnismScreen.settings(it.id)),
      toolRow("sliders", "Terminal look", TERM_THEMES[lookOf(it.id).theme].name + " · " + TERM_FONTS[lookOf(it.id).font].name + (fv(it, "term_theme") || fv(it, "term_font") ? " (its own)" : ""), () => termLook(it.id)),
      toolRow("play", "Run a command", "Once, and see the output", () => runOn([it.id])),
      toolRow("key", "SSH key", fv(it, "identity") ? "Uses a key from ONISM" : hasSecret(it, "private_key") ? "Has its own key" : "Password login", () => openHost(it.id, "key")),
      toolRow("pulse", "Test connection", "Log in once and come back", (e) => testConn(it, e))));
    const mOn = m && m.keyed;
    out.push(sectionH("Monitoring"), h("div", { class: "widget srv-setting" },
      h("p", { class: "set-note", text: mOn
        ? "Watched every few minutes with a key that can only read: CPU, memory, disk, running websites and sessions, and Claude Code's last messages. You get a notification when it goes down, or a disk fills."
        : fv(it, "monitor") === "off" ? "Not watched." : "Only checked for being reachable. Turn on for CPU, memory, disk and alerts: ONISM adds a read-only key to the server." }),
      h("div", { class: "btn-row" },
        mOn ? btn("Turn off", (e) => busy(e.currentTarget, async () => { await api("/api/x/monitor/enable", { id: it.id, off: true }); await loadData(); render(); toast("Monitoring off"); }))
          : btn("Turn on monitoring", (e) => busy(e.currentTarget, async () => { await ssh(it.id, "monitor/enable", { id: it.id }); await loadData(); render(); toast("Monitoring on"); buzz("success"); }), "btn-light"),
        mOn ? h("button", { type: "button", class: "btn btn-ghost", onclick: () => alertLimits(it) }, icon("bell"), "Alerts: " + limitsText(lim)) : null,
        fv(it, "monitor") !== "off" && !mOn ? btn("Don't check", (e) => busy(e.currentTarget, async () => { await api("/api/server/field", { id: it.id, k: "monitor", v: "off" }); await loadData(); render(); })) : null)));
    const cOn = fv(it, "claude") === "on";
    out.push(sectionH("Claude Code"), h("div", { class: "widget srv-setting" },
      h("p", { class: "set-note", text: cOn
        ? "Watched: you get a notification when Claude finishes or needs you, and can answer from here."
        : "Get a notification when Claude Code finishes or waits for you on this computer, and answer it from here. ONISM adds four hooks to ~/.claude/settings.json (a backup is kept) and makes `claude` start in tmux." }),
      h("div", { class: "btn-row" },
        btn(cOn ? "Set up again" : "Set up watcher", (e) => setupClaude(it, e.currentTarget), cOn ? "btn-ghost" : "btn-light"),
        cOn ? btn("Turn off", (e) => claudeOff(it, e.currentTarget)) : null,
        btn("Default folder" + (fv(it, "claude_dir") ? ": " + base(fv(it, "claude_dir")) : ""), () => setClaudeDir(it)),
        cOn ? btn("Usage", () => { SV.tab = "claude"; SV.host = null; SV.usageFor = it.id; render(); loadUsage(it.id); }) : null)));
    out.push(h("div", { class: "btn-row srv-foot" },
      btn("Edit server", () => openItem(it.id)),
      armed("Forget identity", "Tap again to forget", async () => { await api("/api/x/ssh/forget", { id: it.id }); toast("Forgotten: the next connection asks again"); })));
    return out;
  }
  // "disk 90%, memory 92%" : what this server alerts at.
  function limitsText(lim) {
    const parts = [lim.disk ? "disk " + lim.disk + "%" : "", lim.mem ? "memory " + lim.mem + "%" : "", lim.cpu ? "CPU " + lim.cpu + "%" : ""].filter(Boolean);
    return parts.length ? parts.join(", ") : "off";
  }
  // Choose when this server sends a notification.
  async function alertLimits(it) {
    const m = statusOf(it.id), lim = (m && m.limits) || {};
    const rows = [
      { k: "alert_disk", name: "Disk", note: "A disk is this full", v: lim.disk, def: 90 },
      { k: "alert_mem", name: "Memory", note: "This much memory is used", v: lim.mem, def: 92 },
      { k: "alert_cpu", name: "CPU", note: "This busy for three checks in a row", v: lim.cpu, def: 90 },
    ];
    for (const r of rows) {
      r.on = h("input", { type: "checkbox", "aria-label": r.name + " alert" });
      r.on.checked = r.v > 0;
      r.num = h("input", { class: "field limit-n", type: "number", min: "1", max: "100", step: "1", inputmode: "numeric", "aria-label": r.name + " percent" });
      r.num.value = String(r.v > 0 ? r.v : r.def);
      r.num.disabled = !r.on.checked;
      r.on.addEventListener("change", () => { r.num.disabled = !r.on.checked; });
    }
    const ok = await modal("Alerts for " + it.title, [
      h("p", { class: "set-note", text: "You get a notification when one of these is reached (once a day each), and always when the server stops answering." }),
      ...rows.map((r) => h("div", { class: "limit-row" }, h("label", { class: "check-row" }, r.on, h("span", null, h("b", { text: r.name }), h("span", { class: "row-sub", text: r.note }))),
        h("span", { class: "limit-box" }, r.num, h("span", { class: "label", text: "%" })))),
    ], [{ text: "Cancel", value: false }, { text: "Save", value: true, cls: "btn-light", submit: true }]);
    if (!ok) return;
    try {
      for (const r of rows) { // all of them are checked before any is saved
        const n = Math.round(Number(r.num.value));
        if (r.on.checked && !(n >= 1 && n <= 100)) { toast(r.name + ": a percentage from 1 to 100", { red: true }); return; }
      }
      for (const r of rows) {
        const n = Math.round(Number(r.num.value));
        const val = !r.on.checked ? "off" : String(n);
        const was = r.v > 0 ? String(r.v) : "off";
        if (val !== was) await api("/api/server/field", { id: it.id, k: r.k, v: val });
      }
      await loadData(); render(); toast("Alerts saved");
    } catch (e) { oops(e); }
  }
  function bigBtn(ico, title, sub, fn, primary) {
    return h("button", { type: "button", class: "srv-big" + (primary ? " primary" : ""), onclick: (e) => busy(e.currentTarget, fn) },
      icon(ico, "glyph"), h("span", {}, h("span", { class: "srv-big-t", text: title }), h("span", { class: "label", text: sub })));
  }
  function fact(k, v) { return h("div", { class: "fact" }, h("span", { class: "label", text: k }), h("span", { class: "fact-v", text: v })); }
  function toolRow(ico, title, sub, fn) {
    return h("button", { type: "button", class: "row", onclick: fn }, icon(ico, "glyph"),
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: title }), h("div", { class: "row-sub", text: sub })), icon("chev", "row-chev"));
  }
  async function testConn(it, e) {
    await busy(e.currentTarget, async () => {
      const r = await ssh(it.id, "ssh/test", { id: it.id });
      toast("Connected to " + r.target + (r.server ? " · " + r.server.replace(/^SSH-2\.0-/, "") : ""));
      buzz("success");
    });
  }
  // ---------- shutting down your own computers ----------
  // Only items marked personal (Settings → Your computers). Checks what
  // could be lost first, then shutdown +1 with a Cancel.
  async function powerOff(it, b) {
    let ck;
    const run = async () => { ck = await ssh(it.id, "power/check", { id: it.id }); };
    if (b) await busy(b, run); else await run();
    if (!ck) return;
    if (ck.scheduled && ck.scheduled * 1000 > Date.now()) {
      SV.powerAt[it.id] = ck.scheduled; render();
      const stop = await confirmBox(it.title + " is already shutting down", "At " + C.hm12(new Date(ck.scheduled * 1000)) + ". Cancel it?", "Cancel shutdown");
      if (stop) await powerCancel(it);
      return;
    }
    const warn = [];
    if (ck.self) warn.push(h("p", { class: "set-note warn", text: "This is the computer you're using ONISM on." }));
    for (const c of ck.claude || []) warn.push(h("p", { class: "set-note warn", text: "Claude is " + (c.state === "waiting" ? "waiting for you" : "still working") + " in " + c.project + "." }));
    const repos = (ck.repos || []).filter((r) => r.changed || r.unpushed);
    if (repos.length) warn.push(h("div", { class: "set-note" }, h("div", { text: "Work not on GitHub yet:" }),
      h("ul", { class: "power-list" }, ...repos.slice(0, 6).map((r) => h("li", { text: base(r.dir) + (r.branch ? " (" + r.branch + ")" : "") + ": " +
        [r.changed ? r.changed + " changed file" + (r.changed > 1 ? "s" : "") : "", r.unpushed ? r.unpushed + " commit" + (r.unpushed > 1 ? "s" : "") + " not pushed" : ""].filter(Boolean).join(", ") })))));
    const others = (ck.users || []).map((u) => u.split(" ")[0]).filter((u, i, a) => a.indexOf(u) === i && u !== fv(it, "user"));
    if (others.length) warn.push(h("p", { class: "set-note warn", text: "Also logged in: " + others.join(", ") + "." }));
    if ((ck.tmux || []).length) warn.push(h("p", { class: "set-note", text: ck.tmux.length + " tmux session" + (ck.tmux.length > 1 ? "s" : "") + " will end: " + ck.tmux.slice(0, 5).join(", ") + (ck.tmux.length > 5 ? "…" : "") + "." }));
    if (!warn.length) warn.push(h("p", { class: "set-note", text: "Nothing running that would be lost: Claude is done and your projects are pushed." }));
    const go = await modal("Shut down " + it.title + "?", [...warn,
      h("p", { class: "set-note", text: "It shuts down in 1 minute, so there's time to cancel." })],
      [{ text: "Cancel", value: false }, { text: "Shut down in 1 minute", value: true, cls: "btn-danger" }]);
    if (!go) return;
    const r = await ssh(it.id, "power/off", { id: it.id });
    if (r.ok) { SV.powerAt[it.id] = r.at; buzz("success"); toast(it.title + " shuts down at " + C.hm12(new Date(r.at * 1000)), { action: "Cancel", onAction: () => powerCancel(it).catch(oops) }); render(); return; }
    if (r.needs_setup) await powerSetup(it, r.message);
  }
  async function powerSetup(it, why) {
    const ok = await confirmBox("Allow shutdown from ONISM on " + it.title + "?", (why ? why + " " : "") +
      "ONISM opens a terminal there with one command typed: it installs a small rule that lets only this login shut the computer down. Press Enter and type your password once (the Password key can type the saved one). Then tap Shut down again.", "Open terminal");
    if (!ok) return;
    const r = await ssh(it.id, "power/setup", { id: it.id });
    terminal(it.id, "shell", { type: r.command }).catch(oops);
  }
  async function powerCancel(it, b) {
    const run = async () => {
      const r = await ssh(it.id, "power/cancel", { id: it.id });
      if (r.needs_setup) return powerSetup(it, r.message);
      delete SV.powerAt[it.id]; render(); toast("Shutdown cancelled"); buzz("success");
    };
    if (b) await busy(b, run); else await run();
  }

  async function setupClaude(it, b) {
    if (!await confirmBox("Claude watcher on " + it.title, "ONISM adds a small script (~/.local/share/onism/claude-hook.sh) and four hooks to ~/.claude/settings.json, keeping your other settings and a backup. So you can answer Claude from here, it also makes `claude` start inside tmux (a small claude-in-tmux script and a few lines at the end of ~/.bashrc). It turns on monitoring for this computer too.", "Set up")) return;
    await busy(b, async () => {
      const r = await ssh(it.id, "claude/setup", { id: it.id });
      await loadData(); render();
      const tm = String(r.tmux || "");
      const tmNote = tm.startsWith("skipped:") ? " · not in tmux: " + tm.slice(8) + " (you can watch, not answer)" : "";
      toast(r.monitor_error ? "Hooks added, but monitoring: " + r.monitor_error : "Claude watcher on" + (r.hooks_added || tm === "installed" ? "" : " (it was already set up)") + tmNote, { red: !!r.monitor_error || !!tmNote });
      buzz("success");
    });
  }
  async function claudeOff(it, b) {
    if (!await confirmBox("Turn off the Claude watcher on " + it.title + "?", "ONISM takes its hooks out of ~/.claude/settings.json, the claude() lines out of ~/.bashrc, and deletes its two small scripts there. Claude sessions already running keep running. Monitoring stays on.", "Turn off")) return;
    await busy(b, async () => {
      await ssh(it.id, "claude/setup", { id: it.id, off: true });
      await loadData(); render();
      toast("Claude watcher off on " + it.title);
    });
  }
  async function claudeContinue(c, b) {
    const live = c.state === "working" || c.state === "waiting" || c.state === "running";
    const ok = await confirmBox("Continue in tmux?", (live
      ? "This session still looks open on " + c.server_title + ". Close it there first, or both will write to the same conversation. "
      : "") + "ONISM starts it again in tmux in " + c.cwd + " (claude --resume), so you can answer it from here.", "Continue");
    if (!ok) return;
    await busy(b, async () => {
      const r = await ssh(c.server, "claude/continue", { id: c.server, session: c.session, dir: c.cwd });
      toast("Continued in tmux", { action: "Open", onAction: () => terminal(c.server, "attach", { name: r.tmux }) });
      buzz("success");
      setTimeout(() => { if (SV.tab === "claude") checkNow(null, true).catch(() => {}); }, 2500);
    });
  }
  async function setClaudeDir(it) {
    const v = await ask("Claude's folder on " + it.title, "Where Claude Code starts (a project folder). Empty = home.", { value: fv(it, "claude_dir"), placeholder: "~/Devlogs/shop" });
    if (v == null) return;
    await busy(null, async () => { await api("/api/server/field", { id: it.id, k: "claude_dir", v }); await loadData(); render(); });
  }
  async function startClaudeHere(it) {
    await terminal(it.id, "claude", { dir: fv(it, "claude_dir") });
  }

  // ---------- server tools ----------
  const PANEL = { data: null, err: null, loading: false };
  async function loadPanel() {
    const id = SV.host, p = SV.panel;
    PANEL.data = null; PANEL.err = null; PANEL.loading = true; render();
    let data = null, err = null;
    try {
      if (p === "docker") data = await ssh(id, "server/docker", { id });
      else if (p === "services") data = await ssh(id, "server/services", { id });
      else if (p === "security") data = await ssh(id, "server/security", { id });
      else if (p === "procs") data = await ssh(id, "server/processes", { id });
      else if (p === "files") data = await ssh(id, "files/ls?id=" + encodeURIComponent(id) + "&path=" + encodeURIComponent(SV.files.path || ""));
      else if (p === "forwards") data = await api("/api/x/term/list");
      else if (p === "key") data = await api("/api/sshkey/list");
    } catch (e) { if (!e.silent) err = e.message; }
    if (SV.host !== id || SV.panel !== p) return; // another server's panel is open by now: this answer isn't its
    PANEL.data = data; PANEL.err = err; PANEL.loading = false;
    render();
  }
  function renderPanel(it) {
    const titles = { docker: "Docker", services: "Services", security: "Security", files: "Files", forwards: "Port forwards", key: "SSH key", procs: "Processes" };
    const out = [h("div", { class: "srv-panel-head" }, h("h1", { class: "item-title", text: titles[SV.panel] || "" }),
      h("button", { type: "button", class: "sort-btn label", text: "Refresh", onclick: () => loadPanel() }))];
    if (PANEL.loading && !PANEL.data) { out.push(h("div", { class: "skeleton" }), h("div", { class: "skeleton" })); return out; }
    if (PANEL.err) { out.push(h("div", { class: "srv-alert" }, h("span", { class: "dot red sm" }), PANEL.err)); return out; }
    const d = PANEL.data || {};
    return out.concat({ docker: panelDocker, services: panelServices, security: panelSecurity, files: panelFiles, forwards: panelForwards, key: panelKey, procs: panelProcs }[SV.panel](it, d));
  }

  function panelDocker(it, d) {
    if (d.message) return [h("p", { class: "set-note", text: d.message })];
    const cs = d.containers || [];
    if (!cs.length) return [emptyState("No containers on this server.")];
    return [h("div", { class: "card rows" }, cs.map((c) => {
      const run = c.state === "running";
      return h("div", { class: "row tall srv-row" },
        h("span", { class: "sdot " + (run ? "up" : c.state === "exited" ? "down" : ""), "aria-hidden": "true" }),
        h("span", { class: "row-main" },
          h("div", { class: "row-title", text: c.name }),
          h("div", { class: "row-sub", text: c.image + "  ·  " + c.status }),
          c.ports ? h("div", { class: "row-sub mono", text: c.ports }) : null,
          h("div", { class: "btn-row srv-row-btns" },
            btn("Logs", () => terminal(it.id, "cmd", { cmd: "docker logs -f --tail 200 " + c.name + " 2>&1 || sudo docker logs -f --tail 200 " + c.name })),
            run ? btn("Shell", () => terminal(it.id, "cmd", { cmd: "docker exec -it " + c.name + " sh -c 'command -v bash >/dev/null && exec bash || exec sh'" })) : null,
            btn(run ? "Restart" : "Start", (e) => dockerDo(it, c, run ? "restart" : "start", e.currentTarget)),
            run ? armed("Stop", "Tap to stop", () => dockerDo(it, c, "stop")) : null)));
    }))];
  }
  async function dockerDo(it, c, action, b) {
    await busy(b, async () => {
      const r = await ssh(it.id, "server/docker-action", { id: it.id, name: c.name, action });
      PANEL.data = { containers: r.containers || PANEL.data.containers };
      render();
      toast(c.name + ": " + action + (r.output && !/^[0-9a-f]{6,}$|^\w+$/.test(r.output) ? " · " + r.output.slice(0, 120) : " done"));
    });
  }
  function panelServices(it, d) {
    if (d.message) return [h("p", { class: "set-note", text: d.message })];
    const all = d.services || [];
    const failed = all.filter((s) => s.active === "failed");
    const f = SV.svcFilter;
    const list = f === "failed" ? failed : f === "running" ? all.filter((s) => s.sub === "running") : all;
    return [
      h("div", { class: "chips" }, [["failed", "Failed " + failed.length], ["running", "Running"], ["all", "All " + all.length]].map(([k, l]) =>
        h("button", { type: "button", class: "chip", "aria-pressed": String(f === k), text: l, onclick: () => { SV.svcFilter = k; render(); } }))),
      list.length ? h("div", { class: "card rows" }, list.slice(0, 300).map((s) => h("div", { class: "row tall srv-row" },
        h("span", { class: "sdot " + (s.active === "failed" ? "down" : s.sub === "running" ? "up" : ""), "aria-hidden": "true" }),
        h("span", { class: "row-main" },
          h("div", { class: "row-title mono", text: s.name.replace(/\.service$/, "") }),
          h("div", { class: "row-sub", text: s.active + " · " + s.sub + (s.desc ? "  ·  " + s.desc : "") }),
          h("div", { class: "btn-row srv-row-btns" },
            btn("Logs", () => terminal(it.id, "cmd", { cmd: "journalctl -fu " + s.name + " -n 200 --no-pager 2>&1 || sudo journalctl -fu " + s.name + " -n 200" })),
            btn("Status", () => terminal(it.id, "cmd", { cmd: "systemctl status " + s.name + " --no-pager -l; echo; read -r -p 'Enter to close ' _" })),
            btn("Restart", () => terminal(it.id, "cmd", { cmd: "sudo systemctl restart " + s.name + " && systemctl status " + s.name + " --no-pager -l | head -20; echo; read -r -p 'Enter to close ' _" }))))))) :
        h("p", { class: "set-note", text: f === "failed" ? "No failed services." : "Nothing here." }),
    ];
  }
  // The busiest programs, by CPU or by memory, with a way to stop one.
  function panelProcs(it, d) {
    const by = SV.procSort === "mem" ? "mem" : "cpu";
    const list = (d.procs || []).slice().sort((a, b) => (by === "mem" ? b.rss - a.rss : b.cpu - a.cpu)).slice(0, 15);
    if (!list.length) return [emptyState("Nothing to show.")];
    const cores = d.cores || 1;
    return [
      h("div", { class: "chips" }, [["cpu", "By CPU"], ["mem", "By memory"]].map(([k, l]) =>
        h("button", { type: "button", class: "chip", "aria-pressed": String(by === k), text: l, onclick: () => { SV.procSort = k; render(); } }))),
      h("div", { class: "card rows" }, list.map((p) => {
        const share = by === "mem" ? p.mem : p.cpu / cores; // of the whole server
        return h("div", { class: "row tall srv-row proc-row" },
          h("span", { class: "row-main" },
            h("div", { class: "proc-top" }, h("span", { class: "row-title mono", text: p.name }),
              h("span", { class: "proc-n" + (share >= 50 ? " red" : ""), text: by === "mem" ? gb(p.rss) : p.cpu.toFixed(p.cpu < 10 ? 1 : 0) + "%" })),
            h("div", { class: "meter-bar proc-bar" }, h("i", { style: "width:" + Math.max(0, Math.min(100, share)).toFixed(1) + "%" })),
            h("div", { class: "row-sub", text: p.user + "  ·  " + (by === "mem" ? "CPU " + p.cpu.toFixed(1) + "%" : gb(p.rss)) + "  ·  running " + upFor(p.age) + "  ·  no. " + p.pid }),
            h("div", { class: "row-sub mono wrap proc-cmd", text: p.cmd }),
            h("div", { class: "btn-row srv-row-btns" }, btn("Stop…", () => stopProc(it, p)))));
      })),
      h("p", { class: "set-note", text: (d.total || list.length) + " programs are running on " + cores + " core" + (cores === 1 ? "" : "s") + ". CPU is measured over one second: 100% is one whole core." }),
    ];
  }
  async function stopProc(it, p) {
    const v = await modal("Stop " + p.name + "?", [
      h("p", { class: "set-note", text: "Program no. " + p.pid + ", run by " + p.user + "." }),
      h("pre", { class: "srv-pre", text: p.cmd }),
      h("p", { class: "set-note", text: "Stop asks it to finish, so it can save its work. Force stop ends it at once: use it only when Stop didn't work." }),
    ], [{ text: "Cancel", value: null }, { text: "Force stop", value: "force" }, { text: "Stop", value: "stop", cls: "btn-primary" }]);
    if (!v) return;
    try {
      const r = await ssh(it.id, "server/kill", { id: it.id, pid: p.pid, start: p.start, force: v === "force" });
      if (r.ok) { toast(r.gone ? p.name + " had already ended" : p.name + (v === "force" ? " ended" : " was asked to stop")); buzz("success"); setTimeout(() => { if (SV.host === it.id && SV.panel === "procs") loadPanel(); }, 900); return; }
      const cmd = "sudo kill " + (v === "force" ? "-KILL " : "") + p.pid;
      const go = await confirmBox("Needs sudo", (r.message || "This user isn't allowed to stop it.") + " Open a terminal with the command typed (" + cmd + ")? Read it, then press Enter.", "Open terminal");
      if (go) terminal(it.id, "shell", { type: cmd }).catch(oops);
    } catch (e) { oops(e); }
  }
  function panelSecurity(it, d) {
    const s = d.security;
    if (!s) return [h("p", { class: "set-note", text: "Couldn't read this server's settings." })];
    const order = { bad: 0, warn: 1, ok: 2 };
    const fs = (s.findings || []).slice().sort((a, b) => order[a.level] - order[b.level]);
    const bad = fs.filter((f) => f.level === "bad").length, warn = fs.filter((f) => f.level === "warn").length;
    return [
      h("div", { class: "widget srv-score" },
        h("span", { class: "srv-score-n" + (bad ? " red" : ""), text: bad ? String(bad) : warn ? String(warn) : "OK" }),
        h("span", { class: "label", text: bad ? "To fix" : warn ? "To look at" : "Nothing to fix" }),
        h("span", { class: "row-sub", text: [s.os, s.pm, d.key_login ? "key login works" : "no key login yet"].filter(Boolean).join("  ·  ") })),
      h("div", { class: "card rows" }, fs.map((f) => h("div", { class: "row tall srv-row" },
        h("span", { class: "sdot " + (f.level === "ok" ? "up" : f.level === "bad" ? "down" : "warn"), "aria-hidden": "true" }),
        h("span", { class: "row-main" },
          h("div", { class: "row-title wrap", text: f.text }),
          f.fix ? h("div", { class: "row-sub mono wrap", text: f.fix }) : null,
          f.fix ? h("div", { class: "btn-row srv-row-btns" }, btn(f.label || "Fix in terminal", () => terminal(it.id, "shell", { type: f.fix })),
            btn("Copy", () => copyText(f.fix, "Command"))) : null)))),
      (s.ports || []).length ? h("div", null, sectionH("Open ports"), h("div", { class: "widget" }, pre(s.ports.join("\n")))) : null,
      h("p", { class: "set-note", text: "Fixes open a terminal with the command typed but not run: read it, then press Enter." }),
    ].filter(Boolean);
  }

  // Files (SFTP)
  function panelFiles(it, d) {
    const path = d.path || SV.files.path || "/";
    if (d.path) SV.files.path = d.path;
    const parts = path.split("/").filter(Boolean);
    const crumbs = [h("button", { type: "button", class: "crumb", text: "/", onclick: () => cd("/") })];
    parts.forEach((p, i) => crumbs.push(h("button", { type: "button", class: "crumb", text: p, onclick: () => cd("/" + parts.slice(0, i + 1).join("/")) })));
    const es = (d.entries || []).filter((e) => SV.files.hidden || !e.name.startsWith("."));
    const up = h("input", { type: "file", multiple: true, hidden: true, onchange: (e) => upload(it, Array.from(e.target.files || [])) });
    const list = h("div", { class: "card rows srv-files" },
      path !== "/" ? h("button", { type: "button", class: "row compact", onclick: () => cd(path.replace(/\/[^/]+\/?$/, "") || "/") }, icon("back", "fico"), h("span", { class: "row-main" }, h("div", { class: "row-title", text: ".." }))) : null,
      es.map((e) => h("button", { type: "button", class: "row compact", onclick: () => e.dir ? cd(join(path, e.name)) : fileMenu(it, path, e) },
        icon(e.dir ? "folder" : e.link ? "link" : "file", "fico" + (e.dir ? " dir" : "")),
        h("span", { class: "row-main" }, h("div", { class: "row-title mono", text: e.name + (e.dir ? "/" : "") }),
          h("div", { class: "row-sub", text: [e.dir ? "" : sizeText(e.size), e.mode, rel(e.mtime)].filter(Boolean).join("  ·  ") })),
        e.dir ? icon("chev", "row-chev") : null)));
    // Drop files on the list (laptop).
    list.addEventListener("dragover", (e) => { e.preventDefault(); list.classList.add("drop"); });
    list.addEventListener("dragleave", () => list.classList.remove("drop"));
    list.addEventListener("drop", (e) => { e.preventDefault(); list.classList.remove("drop"); upload(it, Array.from(e.dataTransfer.files || [])); });
    return [
      h("div", { class: "crumbs scroll-x" }, crumbs),
      h("div", { class: "btn-row" },
        btn("Upload", () => up.click(), "btn-light"), up,
        btn("New folder", () => mkdir(it, path)),
        btn("Terminal here", () => terminal(it.id, "tmux", { dir: path, name: it.title + "-" + base(path) })),
        btn(SV.files.hidden ? "Hide dotfiles" : "Show dotfiles", () => { SV.files.hidden = !SV.files.hidden; render(); })),
      es.length || path !== "/" ? list : emptyState("Empty folder."),
      h("p", { class: "set-note", text: es.length + " item" + (es.length === 1 ? "" : "s") + ((d.entries || []).length > es.length ? " (" + ((d.entries || []).length - es.length) + " hidden)" : "") + (touch() ? "" : " · drop files here to upload") }),
    ];
  }
  const join = (dir, name) => (dir.endsWith("/") ? dir : dir + "/") + name;
  function cd(p) { SV.files.path = p; loadPanel(); }
  async function upload(it, files) {
    if (!files.length) return;
    const dir = SV.files.path;
    let here = [];
    try { here = (await ssh(it.id, "files/ls?id=" + encodeURIComponent(it.id) + "&path=" + encodeURIComponent(dir))).entries || []; } catch (e) { oops(e); return; }
    const same = files.filter((f) => here.some((e) => e.name === f.name)).map((f) => f.name);
    if (same.length && !await confirmBox(same.length === 1 ? "Replace " + same[0] + "?" : "Replace " + same.length + " files?", "Already in " + dir + ": " + same.slice(0, 6).join(", ") + (same.length > 6 ? "…" : "") + ". The old " + (same.length === 1 ? "one is" : "ones are") + " gone after that.", "Replace", true)) return;
    for (const f of files) {
      toast("Uploading " + f.name + " (" + sizeText(f.size) + ")…", { ms: 2000 });
      try {
        await apiUpload("/api/x/files/put?id=" + encodeURIComponent(it.id) + "&path=" + encodeURIComponent(dir) + "&name=" + encodeURIComponent(f.name), f, f.type);
      } catch (e) { oops(e); return; }
    }
    toast(files.length === 1 ? "Uploaded " + files[0].name : "Uploaded " + files.length + " files");
    buzz("success");
    loadPanel();
  }
  async function mkdir(it, dir) {
    const n = await ask("New folder", "In " + dir, { placeholder: "name" });
    if (!n) return;
    await busy(null, async () => { await ssh(it.id, "files/mkdir", { id: it.id, path: join(dir, n.trim()) }); loadPanel(); });
  }
  async function fileMenu(it, dir, e) {
    const p = join(dir, e.name);
    const act = await modal(e.name, [h("p", { class: "set-note mono", text: p + "  ·  " + sizeText(e.size) + "  ·  " + e.mode })],
      [{ text: "Download", value: "get", cls: "btn-light" }, { text: "Edit", value: "edit" }, { text: "Rename", value: "mv" }, { text: "Permissions", value: "chmod" }, { text: "Delete", value: "rm", cls: "btn-primary" }, { text: "Close", value: null }]);
    if (!act) return;
    if (act === "get") {
      await busy(null, async () => {
        toast("Downloading " + e.name + "…", { ms: 1500 });
        const b = await apiBlob("/api/x/files/get?id=" + encodeURIComponent(it.id) + "&path=" + encodeURIComponent(p));
        await saveBlob(b, e.name, false);
      });
    } else if (act === "edit") {
      if (e.size > 1 << 20) { toast("Too big to edit here (over 1 MB): download it", { red: true }); return; }
      await busy(null, async () => {
        const r = await ssh(it.id, "files/read?id=" + encodeURIComponent(it.id) + "&path=" + encodeURIComponent(p));
        const ta = h("textarea", { class: "field srv-ta code", rows: 18, autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
        const crlf = r.text.includes("\r\n"), old = r.text.replace(/\r\n/g, "\n"); // a text box has only \n
        ta.value = old;
        const save = await modal(e.name, [ta], [{ text: "Cancel", value: false }, { text: "Save", value: true, cls: "btn-light" }], { wide: true });
        if (!save || ta.value === old) return;
        const body = { id: it.id, path: p, text: crlf ? ta.value.replace(/\n/g, "\r\n") : ta.value, was: r.sum };
        try { await ssh(it.id, "files/write", body); }
        catch (x) {
          if (x.code !== "file_changed") throw x;
          if (!await confirmBox("Replace the newer file?", e.name + " changed on the server while you were editing. Replace puts your text over it. If you cancel, your text goes to the clipboard, and you can open the file again.", "Replace", true)) { await copyText(ta.value, "Your text"); return; }
          await ssh(it.id, "files/write", { ...body, was: "" });
        }
        toast("Saved " + e.name); buzz("success");
        loadPanel();
      });
    } else if (act === "mv") {
      const to = await ask("Rename", null, { value: e.name });
      if (!to || to === e.name) return;
      await busy(null, async () => { await ssh(it.id, "files/rename", { id: it.id, path: p, to: to.includes("/") ? to : join(dir, to) }); loadPanel(); });
    } else if (act === "chmod") {
      const m = await ask("Permissions", "Octal, like 644 or 755", { value: modeOctal(e.mode) });
      if (!m) return;
      await busy(null, async () => { await ssh(it.id, "files/chmod", { id: it.id, path: p, mode: m.trim() }); loadPanel(); });
    } else if (act === "rm") {
      if (!await confirmBox("Delete " + e.name + "?", p + (e.dir ? "\nThe folder and everything in it." : ""), "Delete", true)) return;
      await busy(null, async () => { await ssh(it.id, "files/rm", { id: it.id, path: p, recursive: !!e.dir }); toast("Deleted " + e.name); loadPanel(); });
    }
  }
  function modeOctal(m) {
    const s = String(m || "").slice(-9);
    if (s.length !== 9) return "644";
    let out = "";
    for (let i = 0; i < 9; i += 3) out += (s[i] !== "-" ? 4 : 0) + (s[i + 1] !== "-" ? 2 : 0) + (s[i + 2] !== "-" && s[i + 2] !== "S" && s[i + 2] !== "T" ? 1 : 0);
    return out;
  }

  // Port forwards
  // "R:8080:localhost:3000" in words.
  function fwdText(spec) {
    const m = /^R:(\d+):(.+):(\d+)$/i.exec(spec);
    if (m) return "server:" + m[1] + " → " + m[2] + ":" + m[3] + " (this device)";
    const l = /^(\d+):(.+):(\d+)$/.exec(spec);
    return l ? "this device:" + l[1] + " → " + l[2] + ":" + l[3] + " (server)" : spec;
  }
  function panelForwards(it, d) {
    const mine = (d.forwards || []).filter((f) => f.item === it.id);
    const saved = (fv(it, "forwards") || "").split(",").map((x) => x.trim()).filter(Boolean);
    const running = new Set(mine.map((f) => f.spec));
    const rev = SV.fwdDir === "remote";
    const num = (ph, label) => h("input", { class: "field fwd-n", type: "number", min: "1", max: "65535", inputmode: "numeric", placeholder: ph, "aria-label": label });
    const p1 = num(rev ? "8080" : "5432", rev ? "Port on the server" : "Port on this device");
    const host = h("input", { class: "field", value: "localhost", autocapitalize: "off", autocorrect: "off", spellcheck: "false", inputmode: "url", "aria-label": "Host" });
    const p2 = num(rev ? "3000" : "5432", "Port it goes to");
    const rule = () => {
      if (!p1.value || !p2.value) { toast("Fill in both ports", { red: true }); return ""; }
      return (rev ? "R:" : "") + p1.value.trim() + ":" + (host.value.trim() || "localhost") + ":" + p2.value.trim();
    };
    return [
      mine.length ? h("div", { class: "card rows" }, mine.map((f) => h("div", { class: "row tall srv-row" },
        h("span", { class: "sdot " + (f.error ? "warn" : "up") }),
        h("span", { class: "row-main" }, h("div", { class: "row-title mono wrap", text: fwdText(f.spec) }),
          h("div", { class: "row-sub", text: (f.rule.reverse ? "Remote" : "Local") + " · " + (f.error || "running") + " · " + f.conns + " connection" + (f.conns === 1 ? "" : "s") + " · since " + rel(f.started) }),
          h("div", { class: "btn-row srv-row-btns" },
            f.rule.reverse ? null : btn("Open", () => openURL("http://127.0.0.1:" + f.rule.local + "/")),
            f.rule.reverse ? btn("Copy address", () => copyText("127.0.0.1:" + f.rule.remote_port, "Address on the server")) : btn("Copy address", () => copyText("127.0.0.1:" + f.rule.local, "Address")),
            btn("Stop", async (e) => busy(e.currentTarget, async () => { PANEL.data = await api("/api/x/fwd/stop", { id: f.id }); render(); nativeKeep(); }))))))) : null,
      saved.length ? h("div", null, sectionH("Saved"), h("div", { class: "card rows" }, saved.map((r) => h("div", { class: "row compact" },
        h("span", { class: "row-main" }, h("div", { class: "row-title mono wrap", text: fwdText(r) })),
        running.has(r) ? h("span", { class: "row-side", text: "ON" }) : btn("Start", (e) => startFwd(it, r, e.currentTarget)),
        btn("Remove", () => saveFwds(it, saved.filter((x) => x !== r))))))) : null,
      h("div", { class: "widget srv-setting" },
        h("div", { class: "chips" }, [["local", "Local"], ["remote", "Remote"]].map(([k, l]) =>
          h("button", { type: "button", class: "chip", "aria-pressed": String((rev ? "remote" : "local") === k), text: l, onclick: () => { SV.fwdDir = k; render(); } }))),
        h("p", { class: "set-note", text: rev
          ? "Remote: a port on the server leads to something this device can reach, like ssh -R. Show the server a web app running here, or let it reach a machine on your network. Only programs on the server can use it."
          : "Local: a port on this device leads to something the server can reach, like ssh -L. Open a web app running on the server, or point a database client at it. Only this device can use it." }),
        h("div", { class: "fwd-form" },
          h("label", { class: "fwd-f" }, h("span", { class: "label", text: rev ? "Port on the server" : "Port on this device" }), p1),
          h("label", { class: "fwd-f wide" }, h("span", { class: "label", text: rev ? "Goes to (from this device)" : "Goes to (from the server)" }), host),
          h("label", { class: "fwd-f" }, h("span", { class: "label", text: "Port" }), p2)),
        h("div", { class: "btn-row" },
          btn("Start", (e) => { const r = rule(); if (r) startFwd(it, r, e.currentTarget); }, "btn-light"),
          btn("Start and save", async (e) => { const r = rule(); if (r && await startFwd(it, r, e.currentTarget)) await saveFwds(it, saved.filter((x) => x !== r).concat(r)); }))),
    ].filter(Boolean);
  }
  async function startFwd(it, rule, b) {
    return busy(b, async () => {
      const r = await ssh(it.id, "fwd/start", { id: it.id, rule: String(rule || "").trim() });
      PANEL.data = { forwards: r.forwards };
      render();
      nativeKeep();
      if (r.url) toast("Forwarding " + r.url, { action: "Open", onAction: () => openURL(r.url) });
      else toast("The server's port " + r.forward.rule.remote_port + " now leads here");
      return true;
    });
  }
  async function saveFwds(it, rules) {
    await busy(null, async () => { await api("/api/server/field", { id: it.id, k: "forwards", v: rules.join(", ") }); await loadData(); render(); });
  }
  // The phone app keeps running (a foreground notification) while
  // terminals or forwards are open.
  function nativeKeep() { try { const nv = NV(); if (nv && nv.sessionsChanged) nv.sessionsChanged(); } catch { /* old app */ } }
  function openURL(u) {
    const nv = NV();
    if (nv && nv.openExternal) { if (!nv.openExternal(u)) toast("Couldn't open " + u, { red: true }); return; }
    window.open(u, "_blank", "noopener");
  }

  // Which key a server uses
  function panelKey(it, d) {
    const keys = (d.keys || []).filter((k) => !k.monitor); // the monitor key only reads stats: never a login key
    const cur = fv(it, "identity");
    return [
      h("p", { class: "set-note", text: cur ? "Logs in with the key below." : hasSecret(it, "private_key") ? "Logs in with the private key saved on this server item." : "Logs in with its password. A key is safer and lets you turn password logins off." }),
      keys.length ? h("div", { class: "card rows" }, keys.map((k) => h("div", { class: "row tall srv-row" },
        h("span", { class: "sdot " + (k.id === cur ? "up" : "") }),
        h("span", { class: "row-main" }, h("div", { class: "row-title", text: k.title }), h("div", { class: "row-sub mono", text: k.fingerprint }),
          h("div", { class: "btn-row srv-row-btns" },
            k.id === cur ? btn("Stop using", (e) => useKey(it, "", e.currentTarget)) : btn("Install and use", (e) => installKey(it, k, e.currentTarget), "btn-light"),
            k.id !== cur ? btn("Just use", (e) => useKey(it, k.id, e.currentTarget)) : null))))) : emptyState("No SSH keys in ONISM yet.", "Make a key", () => { SV.host = null; SV.tab = "keys"; render(); loadKeys(); }),
      h("p", { class: "set-note", text: "Install adds the key's public half to ~/.ssh/authorized_keys on the server (logging in the way it does now), then checks a key-only login works." }),
    ];
  }
  async function useKey(it, keyId, b) {
    await busy(b, async () => { await api("/api/sshkey/use", { server: it.id, key: keyId }); await loadData(); loadPanel(); toast(keyId ? "Uses the key now" : "Back to its password"); });
  }
  async function installKey(it, k, b) {
    await busy(b, async () => {
      const r = await ssh(it.id, "sshkey/install", { server: it.id, key: k.id });
      await loadData(); loadPanel();
      toast(r.verified ? "Key installed: logging in with it works" : r.note || "Key added", { red: !r.verified, ms: 6000 });
      if (r.verified) buzz("success");
    });
  }

  // ---------- SESSIONS ----------
  let SESS = { list: null, forwards: [] };
  async function loadSessions() {
    try { const r = await api("/api/x/term/list"); SESS.list = r.sessions || []; SESS.forwards = r.forwards || []; } catch (e) { oops(e); SESS.list = []; }
    if (SV.tab === "sessions" && !SV.host) render();
  }
  function renderSessions() {
    if (!SESS.list) { loadSessions(); return [h("div", { class: "skeleton" })]; }
    const out = [];
    const list = SESS.list.filter((s) => !s.ended);
    out.push(h("p", { class: "set-note", text: "Terminals stay open on " + (isApp() ? "this phone" : "this computer") + " while you're away (tmux ones even if the connection drops). Open one from any server. tmux sessions you closed here keep running on the server: monitored servers list them below." }));
    if (!list.length) out.push(emptyState("No terminals open.", SV.items.length ? "Open one" : null, async () => { const id = await pick("Open a terminal on…"); if (id) terminal(id, "tmux"); }));
    else out.push(h("div", { class: "card rows" }, list.map((s) => h("div", { class: "row compact" },
      h("button", { type: "button", class: "row-main srv-link", onclick: () => attachInfo(s) },
        h("div", { class: "row-title", text: s.title }),
        h("div", { class: "row-sub", text: [s.kind, s.tmux, "opened " + rel(s.created), s.attached ? "open in " + s.attached + " tab" + (s.attached > 1 ? "s" : "") : "in the background"].filter(Boolean).join("  ·  ") })),
      btn("End", async (e) => busy(e.currentTarget, async () => { await api("/api/x/term/close", { sid: s.id }); dropTerm(s.id); await loadSessions(); }))))));
    out.push(h("div", { class: "btn-row" },
      btn("New terminal", async () => { const id = await pick("Open a terminal on…"); if (id) terminal(id, "tmux"); }, "btn-light"),
      list.length > 1 ? armed("Close all", "Tap to close all", async () => { await api("/api/x/term/close", { all: true }); closeAllTerms(); await loadSessions(); }) : null));
    // tmux sessions kept running on servers (a closed tab, one started on
    // another device, a Claude task), from the monitored servers' stats.
    const here = new Set(list.map((x) => x.item + "|" + x.tmux));
    const kept = [];
    for (const it of SV.items) {
      const st = (statusOf(it.id) || {}).status;
      for (const n of (st && st.stats && st.stats.tmux) || []) if (!here.has(it.id + "|" + n)) kept.push({ it, n });
    }
    if (kept.length) {
      out.push(sectionH("Running on your servers"), h("div", { class: "card rows" }, kept.map(({ it, n }) => h("div", { class: "row compact", role: "button", tabindex: "0",
        onclick: () => terminal(it.id, "attach", { name: n }).catch(oops),
        onkeydown: (e) => { if (e.key === "Enter") terminal(it.id, "attach", { name: n }).catch(oops); } },
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: it.title }), h("div", { class: "row-sub mono", text: n + (n.startsWith("claude-") ? "  ·  Claude Code" : "") })),
      h("span", { class: "row-side", text: "Attach" })))));
    }
    if (SESS.forwards.length) {
      out.push(sectionH("Port forwards"), h("div", { class: "card rows" }, SESS.forwards.map((f) => h("div", { class: "row compact" },
        h("span", { class: "row-main" }, h("div", { class: "row-title mono", text: ":" + f.rule.local + " → " + f.title + " " + f.rule.remote_host + ":" + f.rule.remote_port }),
          h("div", { class: "row-sub", text: (f.error || "running") + " · " + f.conns + " conn" })),
        btn("Open", () => openURL("http://127.0.0.1:" + f.rule.local + "/")),
        btn("Stop", async (e) => busy(e.currentTarget, async () => { await api("/api/x/fwd/stop", { id: f.id }); loadSessions(); }))))));
    }
    return out;
  }

  // ---------- CLAUDE ----------
  function renderClaude() {
    const out = [];
    const sess = ((SV.mon || {}).claude) || [];
    const watched = ((SV.mon || {}).claude_servers) || [];
    out.push(h("div", { class: "result-bar" },
      h("span", { class: "result-meta label", text: watched.length ? watched.length + " computer" + (watched.length > 1 ? "s" : "") + " watched" : "Not set up" }),
      h("button", { type: "button", class: "sort-btn label", text: "Check now", onclick: (e) => checkNow(e.currentTarget, true) })));
    if (!watched.length) {
      out.push(h("div", { class: "widget srv-setting" },
        h("p", { class: "set-note", text: "Run Claude Code on your laptops and follow it from anywhere: a notification when it finishes or needs you, answer or allow from the phone, start new tasks, review and commit what it changed." }),
        h("div", { class: "btn-row" }, btn("Set up on a computer", async (e) => { const id = await pick("Which computer runs Claude Code?", "It needs SSH (sshd) running."); const it = id && itemOf(id); if (it) setupClaude(it, e.currentTarget); }, "btn-light"))));
    }
    // A watched computer this device can't read: its sessions can't be
    // shown, and saying "no sessions" would be wrong.
    const dark = watched.map((id) => {
      const m = statusOf(id), st = m && m.status, it = itemOf(id);
      if (st && st.stats) return null;
      return { id, title: (it && it.title) || (m && m.title) || "A computer", why: !st ? "It hasn't been checked yet." : st.up ? noStats(st) + "." : (st.error || "It doesn't answer") + "." };
    }).filter(Boolean);
    for (const d of dark) {
      out.push(h("div", { class: "widget srv-note claude-dark" },
        h("p", { class: "warn", text: "Can't reach " + d.title + " from this " + (isApp() ? "phone" : "computer") + ", so its Claude sessions aren't shown here." }),
        h("p", { class: "mute", text: d.why + " It needs to be switched on, with SSH allowed in, and on the same network as this device (for a Tailscale address: Tailscale on at both ends)." }),
        h("div", { class: "btn-row" }, btn("Try again", (e) => checkNow(e.currentTarget, true), "btn-light"), btn("Open " + d.title, () => openHost(d.id), "btn-ghost"))));
    }
    const waiting = sess.filter((c) => c.state === "waiting"), rest = sess.filter((c) => c.state !== "waiting");
    if (waiting.length) out.push(sectionH("Waiting for you", true), h("div", { class: "srv-claude" }, waiting.map(claudeCard)));
    if (rest.length) out.push(sectionH("Sessions"), h("div", { class: "srv-claude" }, rest.map(claudeCard)));
    else if (watched.length && !waiting.length && dark.length < watched.length) out.push(emptyState("No Claude sessions right now."));
    // What those computers are serving (a dev server Claude started, say):
    // a tap opens it here.
    const sites = watched.map((id) => { const it = itemOf(id), st = (statusOf(id) || {}).status; return it && st && st.stats && webSites(st.stats).length ? { it, s: st.stats } : null; }).filter(Boolean);
    if (sites.length) {
      out.push(sectionH("Websites running"), h("div", { class: "card rows" }, sites.map(({ it, s }) => h("div", { class: "row compact web-group" },
        h("span", { class: "row-main" }, h("div", { class: "row-title", text: it.title }), webChips(it, s, 6))))));
    }
    const nv = NV();
    if (watched.length && nv && nv.claudeLive) {
      const on = !!nv.claudeLive();
      out.push(h("div", { class: "widget srv-setting" },
        h("p", { class: "set-note", text: on
          ? "Live: this phone checks every minute and tells you as soon as Claude finishes or needs you (an ongoing notification shows it's on)."
          : "Notifications come with the regular check (about every 15 minutes). Live checks every minute while it's on." }),
        h("div", { class: "btn-row" }, btn(on ? "Stop live" : "Go live", () => { nv.setClaudeLive(!on); render(); toast(on ? "Live off" : "Live: checking every minute"); }, on ? "btn-ghost" : "btn-light"))));
    }
    if (watched.length) {
      out.push(sectionH("New task"), newTaskForm(watched));
      out.push(sectionH("Usage"), usageBlock(watched));
    }
    return out;
  }
  function claudeCard(c) {
    const st = { waiting: "Waiting", working: "Working", done: "Done", ended: "Ended", running: "Running" }[c.state] || String(c.state || "");
    const proj = c.cwd ? base(c.cwd) : c.tmux || "Claude";
    const perm = /permission/i.test(c.message || "");
    const card = h("div", { class: "widget claude-card " + c.state },
      h("div", { class: "claude-top" },
        h("span", { class: "claude-state label" + (c.state === "waiting" ? " red" : ""), text: st }),
        c.in_tmux === false ? h("span", { class: "label claude-notmux", text: "Not in tmux" }) : null,
        h("span", { class: "row-title", text: proj }),
        h("span", { class: "row-side", text: [c.server_title, c.time ? rel(unixISO(c.time)) : ""].filter(Boolean).join(" · ") })),
      c.message && c.state === "waiting" ? h("p", { class: "claude-msg", text: c.message }) : null,
      c.last ? h("p", { class: "claude-last", text: c.last.length > 600 ? c.last.slice(0, 600) + "…" : c.last }) : null,
      c.cwd ? h("div", { class: "row-sub mono", text: c.cwd }) : null,
      c.in_tmux === false ? h("p", { class: "claude-watch set-note", text: "Watch only: this session isn't in tmux, so it can't be answered from here." + (c.resumable ? " Continue it in tmux to answer it." : "") }) : null);
    const can = !!(c.pane || c.tmux) && c.alive !== false;
    const row = h("div", { class: "btn-row srv-row-btns" },
      c.tmux && c.alive ? btn("Open", () => terminal(c.server, "attach", { name: c.tmux }), "btn-light") : null,
      can && perm ? btn("Allow", (e) => claudeKey(c, "allow", e.currentTarget), "btn-light") : null,
      can && perm ? btn("Deny", (e) => claudeKey(c, "deny", e.currentTarget)) : null,
      can ? btn("Reply", () => claudeReply(c)) : null,
      can ? btn("Send file", () => claudeFile(c)) : null,
      c.cwd ? btn("Changes", () => openDiff(c.server, c.cwd, c)) : null,
      ...sitesOf(c).slice(0, 2).map((w, i, all) => btn(all.length > 1 ? "Open :" + w.port : "Open site", (e) => {
        const it = itemOf(c.server); if (it) openWeb(it, w, e.currentTarget).catch(oops);
      }, "btn-light")),
      can && c.state === "working" ? btn("Stop", (e) => claudeKey(c, "interrupt", e.currentTarget)) : null,
      c.resumable ? btn("Continue in tmux", (e) => claudeContinue(c, e.currentTarget), c.state === "waiting" ? "btn-light" : "") : null);
    card.append(row);
    return card;
  }
  async function claudeKey(c, key, b) {
    await busy(b, async () => {
      await ssh(c.server, "claude/send", { id: c.server, pane: c.pane, tmux: c.tmux, key });
      toast({ allow: "Allowed", deny: "Denied", interrupt: "Stopped" }[key] || "Sent"); buzz("tick");
      setTimeout(() => checkNow(null, true), 2500);
    });
  }
  async function claudeReply(c, prefill) {
    const text = await ask("Reply to Claude", (c.cwd ? base(c.cwd) + " on " : "") + c.server_title, { multi: true, rows: 5, ok: "Send", value: prefill || "" });
    if (!text || !text.trim()) return;
    await busy(null, async () => {
      await ssh(c.server, "claude/send", { id: c.server, pane: c.pane, tmux: c.tmux, text });
      toast("Sent to Claude"); buzz("tick");
      setTimeout(() => checkNow(null, true), 3000);
    });
  }
  async function claudeFile(c) {
    const inp = h("input", { type: "file", hidden: true });
    document.body.append(inp);
    inp.onchange = async () => {
      const f = inp.files && inp.files[0]; inp.remove();
      if (!f || !c.cwd) return;
      const dir = join(c.cwd, ".onism-inbox");
      await busy(null, async () => {
        await ssh(c.server, "files/mkdir", { id: c.server, path: dir }).catch(() => {});
        const r = await apiUpload("/api/x/files/put?id=" + encodeURIComponent(c.server) + "&path=" + encodeURIComponent(dir) + "&name=" + encodeURIComponent(f.name), f, f.type);
        const rel2 = ".onism-inbox/" + base(r.path || f.name);
        toast("Sent " + f.name, { action: "Tell Claude", onAction: () => claudeReply(c, "Look at " + rel2 + " ") , ms: 8000 });
      });
    };
    inp.click();
  }
  function newTaskForm(watched) {
    const sel = h("select", { class: "field" }, watched.map((id) => { const it = itemOf(id); return h("option", { value: id, text: it ? it.title : id }); }));
    const dir = h("input", { class: "field", placeholder: "Project folder (pick or type)", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    const prompt = h("textarea", { class: "field srv-ta", rows: 4, placeholder: "What should Claude do?" });
    const it0 = itemOf(watched[0]);
    if (it0 && fv(it0, "claude_dir")) dir.value = fv(it0, "claude_dir");
    sel.onchange = () => { const it = itemOf(sel.value); dir.value = it ? fv(it, "claude_dir") : ""; };
    return h("div", { class: "widget srv-setting" },
      sel,
      h("div", { class: "srv-inline" }, dir, btn("Pick", (e) => pickRepo(sel.value, dir, e.currentTarget))),
      prompt,
      h("div", { class: "btn-row" }, btn("Start", (e) => busy(e.currentTarget, async () => {
        if (!dir.value.trim()) { toast("Pick a project folder", { red: true }); return; }
        if (!prompt.value.trim()) { toast("Write what Claude should do", { red: true }); return; }
        const r = await ssh(sel.value, "claude/start", { id: sel.value, dir: dir.value.trim(), prompt: prompt.value });
        prompt.value = "";
        toast("Claude started in " + base(dir.value), { action: "Watch", onAction: () => terminal(sel.value, "attach", { name: r.tmux }), ms: 7000 });
        buzz("success");
        setTimeout(() => checkNow(null, true), 4000);
      }), "btn-light")),
      h("p", { class: "set-note", text: "Claude runs in a tmux session on that computer: you get a notification when it's done or needs you." }));
  }
  async function pickRepo(id, input, b) {
    const r = await busy(b, () => ssh(id, "claude/repos", { id }));
    if (!r) return;
    const repos = r.repos || [];
    if (!repos.length) { toast("No git projects found in the home folder", { red: true }); return; }
    const wrap = $("srv-modal");
    wrap._pick = null;
    await modal("Project", [h("div", { class: "card rows srv-pick" }, repos.slice(0, 80).map((x) => h("button", { type: "button", class: "row compact", "data-id": x.dir },
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: base(x.dir) }), h("div", { class: "row-sub mono", text: x.dir.replace(/^\/home\/[^/]+/, "~") + "  ·  " + x.branch + (x.changed ? "  ·  " + x.changed + " changed" : "") })),
      h("span", { class: "row-side", text: x.last ? rel(unixISO(x.last)) : "" }))))], [{ text: "Cancel", value: null }]);
    if (wrap._pick) input.value = wrap._pick;
    wrap._pick = null;
  }
  // Review changes: git status and diff, commit, push, discard.
  async function openDiff(id, dir, c) {
    const r = await busy(null, () => ssh(id, "claude/diff", { id, dir }));
    if (!r) return;
    const files = (r.status || "").split("\n").filter((l) => l && !l.startsWith("##")); // "##": the branch
    const diffBox = h("div", { class: "diff" });
    const lines = (r.diff || "").split("\n");
    for (const l of lines.slice(0, 4000)) {
      const cls = l.startsWith("+++") || l.startsWith("---") ? "f" : l.startsWith("@@") ? "hunk" : l.startsWith("diff ") ? "head" : l.startsWith("+") ? "add" : l.startsWith("-") ? "del" : "";
      diffBox.append(h("div", { class: "dl " + cls, text: l || " " }));
    }
    if (lines.length > 4000) diffBox.append(h("div", { class: "dl hunk", text: "… " + (lines.length - 4000) + " more lines" }));
    const act = await modal(base(dir) + (files.length ? " · " + files.length + " changed" : " · clean"), [
      files.length ? pre(r.status) : h("p", { class: "set-note", text: "Nothing changed." }),
      r.stat ? pre(r.stat, "dim") : null,
      r.diff ? diffBox : null,
    ].filter(Boolean), [
      files.length ? { text: "Commit", value: "commit", cls: "btn-light" } : null,
      files.length ? { text: "Commit & push", value: "commit_push" } : null,
      { text: "Push", value: "push" },
      c && (c.pane || c.tmux) ? { text: "Ask Claude…", value: "ask" } : null,
      files.length ? { text: "Discard", value: "discard", cls: "btn-primary" } : null,
      { text: "Close", value: null },
    ].filter(Boolean), { wide: true });
    if (!act) return;
    if (act === "ask") { claudeReply(c); return; }
    let message = "";
    if (act === "commit" || act === "commit_push") {
      message = await ask("Commit message", files.length + " file" + (files.length > 1 ? "s" : ""), { placeholder: "Fix the login redirect" });
      if (!message || !message.trim()) return;
    }
    if (act === "discard" && !await confirmBox("Discard all changes?", "These go back to the last commit (new untracked files stay):\n" + files.join("\n"), "Discard", true)) return;
    await busy(null, async () => {
      const g = await ssh(id, "claude/git", { id, dir, action: act, message });
      toast({ commit: "Committed", commit_push: "Committed and pushed", push: "Pushed", discard: "Discarded" }[act] + (g.output ? " · " + g.output.split("\n").slice(-1)[0].slice(0, 100) : ""), { ms: 5000 });
      buzz("success");
    });
  }
  function usageBlock(watched) {
    const id = SV.usageFor && watched.includes(SV.usageFor) ? SV.usageFor : watched[0];
    const u = SV.usage[id];
    const box = h("div", { class: "widget srv-usage" });
    box.append(h("div", { class: "chips" }, watched.map((w) => { const it = itemOf(w); return h("button", { type: "button", class: "chip", "aria-pressed": String(w === id), text: it ? it.title : w, onclick: () => { SV.usageFor = w; render(); if (!SV.usage[w]) loadUsage(w); } }); })));
    if (!u) { box.append(btn("Load usage", (e) => busy(e.currentTarget, () => loadUsage(id)))); return box; }
    if (u.error) { box.append(h("p", { class: "set-note", text: u.error })); return box; }
    const days = u.days || [];
    const max = Math.max(1, ...days.map((d) => d.output));
    const w = 300, hh = 90, bw = w / Math.max(1, days.length);
    const chart = svg("svg", { class: "usage-chart", viewBox: "0 0 " + w + " " + (hh + 16), "aria-label": "Output tokens per day" });
    days.forEach((d, i) => {
      const bh = Math.max(d.output ? 2 : 0, (d.output / max) * hh);
      chart.append(svg("rect", { x: (i * bw + 3).toFixed(1), y: (hh - bh).toFixed(1), width: (bw - 6).toFixed(1), height: bh.toFixed(1), rx: "2", class: i === days.length - 1 ? "today" : "" }));
      const t = svg("text", { x: (i * bw + bw / 2).toFixed(1), y: hh + 13, "text-anchor": "middle" }); t.textContent = d.date.slice(8); chart.append(t);
    });
    const today = days[days.length - 1] || {};
    box.append(h("div", { class: "srv-facts" }, fact("Today", tokens(today.output) + " out"), fact("8 days", tokens(days.reduce((a, d) => a + d.output, 0)) + " out"), fact("Messages", String(u.messages || 0))));
    box.append(chart);
    if (u.window) {
      const reset = new Date(u.window.reset);
      box.append(h("div", { class: "srv-inline" }, h("span", { class: "set-note", text: "5-hour window resets " + C.hm12(reset) + " (" + rel(u.window.reset) + ")" }),
        reset > new Date() ? btn("Remind me", (e) => busy(e.currentTarget, async () => {
          const l = new Date(reset.getTime() + 60e3);
          const iso = l.getFullYear() + "-" + String(l.getMonth() + 1).padStart(2, "0") + "-" + String(l.getDate()).padStart(2, "0") + "T" + String(l.getHours()).padStart(2, "0") + ":" + String(l.getMinutes()).padStart(2, "0");
          await api("/api/add", { form: { type: "reminder", title: "Claude usage window reset", when: iso, tags: ["claude"] } });
          toast("Reminder set for " + C.hm12(l)); buzz("success");
        })) : null));
    }
    if ((u.projects || []).length) box.append(h("div", { class: "rows srv-proj" }, u.projects.slice(0, 6).map((p) => h("div", { class: "row compact" },
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: p.project })), h("span", { class: "row-side", text: tokens(p.output) + " · " + p.messages + " msg" })))));
    return box;
  }
  async function loadUsage(id) {
    try { SV.usage[id] = await ssh(id, "claude/usage", { id }); } catch (e) { SV.usage[id] = { error: e.message }; }
    render();
  }

  // ---------- SNIPPETS ----------
  let SNIP = null;
  async function loadSnippets() {
    try { SNIP = ((await api("/api/items?type=snippet&all=1")).items || []).filter((x) => !x.archived); } catch (e) { oops(e); SNIP = []; }
    if (SV.tab === "snippets" && !SV.host) render();
  }
  function renderSnippets() {
    if (!SNIP) { loadSnippets(); return [h("div", { class: "skeleton" })]; }
    const out = [h("div", { class: "btn-row" }, btn("Run a command", () => runOn([]), "btn-light"), btn("New snippet", () => newSnippet()))];
    if (!SNIP.length) out.push(emptyState("Save commands you run often, then run them on one server or many at once."));
    else out.push(h("div", { class: "card rows" }, SNIP.map((s) => h("div", { class: "row tall srv-row" },
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: s.title }), h("div", { class: "row-sub mono wrap", text: fv(s, "command") }),
        h("div", { class: "btn-row srv-row-btns" },
          btn("Run", () => runOn(splitIds(fv(s, "servers")), fv(s, "command")), "btn-light"),
          ACTIVE() ? btn("Type in terminal", async () => { const cmd = await fillSnippet(fv(s, "command")); if (cmd != null) { typeInto(ACTIVE(), cmd); showTerm(); } }) : null,
          btn("Edit", () => openItem(s.id))))))));
    return out;
  }
  const splitIds = (v) => String(v || "").split(",").map((x) => x.trim()).filter(Boolean);
  async function newSnippet(cmd) {
    const title = h("input", { class: "field", placeholder: "Name, like Disk usage" });
    const command = h("textarea", { class: "field srv-ta code", rows: 4, placeholder: "df -h /", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    command.value = cmd || "";
    const ok = await modal("New snippet", [title, command, h("p", { class: "set-note", text: "For a part you fill in each time, write it in double braces: tail -n {{lines}} {{file}}" })],
      [{ text: "Cancel", value: false }, { text: "Save", value: true, cls: "btn-light" }]);
    if (!ok || !command.value.trim()) return;
    await busy(null, async () => {
      await api("/api/add", { form: { type: "snippet", title: title.value.trim() || command.value.trim().slice(0, 40), fields: [{ k: "command", v: command.value.trim() }] } });
      toast("Snippet saved"); await loadSnippets();
    });
  }
  async function runOn(ids, cmd) {
    if (!SV.items.length) { toast("Add a server first", { red: true }); return; }
    const chosen = new Set(ids.length ? ids : SV.host ? [SV.host] : []);
    const command = h("textarea", { class: "field srv-ta code", rows: 3, placeholder: "uptime", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    command.value = cmd || "";
    const login = h("input", { type: "checkbox" });
    const chips = h("div", { class: "chips wrap" }, SV.items.map((it) => {
      const c = h("button", { type: "button", class: "chip", "aria-pressed": String(chosen.has(it.id)), text: it.title });
      c.onclick = () => { if (chosen.has(it.id)) chosen.delete(it.id); else chosen.add(it.id); c.setAttribute("aria-pressed", String(chosen.has(it.id))); };
      return c;
    }));
    const ok = await modal("Run a command", [command, h("span", { class: "label", text: "ON" }), chips,
      h("label", { class: "srv-check" }, login, " Load the login profile (for nvm, pyenv, …)")],
    [{ text: "Cancel", value: false }, { text: "Save as snippet", value: "save" }, { text: "Run", value: true, cls: "btn-light" }]);
    if (ok === "save") { newSnippet(command.value); return; }
    if (!ok || !command.value.trim()) return;
    if (!chosen.size) { toast("Pick at least one server", { red: true }); return; }
    const names = [...chosen].map((id) => (itemOf(id) || {}).title || id);
    if (chosen.size > 1 && !await confirmBox("Run on " + chosen.size + " servers?", command.value.trim() + "\n\non " + names.join(", "), "Run")) return;
    const r = await busy(null, async () => { toast("Running on " + names.join(", ") + "…", { ms: 1800 }); return api("/api/x/snippet/run", { command: command.value, servers: [...chosen], login: login.checked }); });
    if (!r) return;
    await modal("Results", (r.results || []).map((x) => h("div", { class: "run-res" },
      h("div", { class: "run-head" }, h("span", { class: "sdot " + (x.error || x.code ? "down" : "up") }), h("span", { class: "row-title", text: x.title }),
        h("span", { class: "row-side", text: x.error ? "failed" : "exit " + x.code + " · " + (x.ms / 1000).toFixed(1) + "s" })),
      pre(x.error ? x.error : x.output + (x.truncated ? "\n… (cut)" : ""), x.error ? "err" : ""))), [{ text: "Close", value: null }], { wide: true });
  }

  // ---------- KEYS ----------
  let KEYS = null, KNOWN = null;
  async function loadKeys() {
    try {
      const [k, kn] = await Promise.all([api("/api/sshkey/list"), api("/api/x/ssh/known").catch(() => ({ known: [] }))]);
      KEYS = k.keys || []; KNOWN = kn.known || [];
    } catch (e) { oops(e); KEYS = []; KNOWN = []; }
    if (SV.tab === "keys" && !SV.host) render();
  }
  function renderKeysTab() {
    if (!KEYS) { loadKeys(); return [h("div", { class: "skeleton" })]; }
    const out = [h("div", { class: "btn-row" }, btn("Make a key", () => genKey(), "btn-light"), btn("Import a key", () => importKey()))];
    if (!KEYS.length) out.push(emptyState("SSH keys live encrypted in ONISM and sync to your devices. Make one, install it on a server, and log in without a password."));
    else out.push(h("div", { class: "card rows" }, KEYS.filter((k) => !k.monitor && !/onism.monitor/i.test(k.title)).map((k) => h("div", { class: "row tall srv-row" },
      h("span", { class: "row-main" }, h("div", { class: "row-title", text: k.title }), h("div", { class: "row-sub mono", text: k.fingerprint }),
        h("div", { class: "row-sub", text: k.servers.length ? "used by " + k.servers.join(", ") : "not used yet" }),
        h("div", { class: "btn-row srv-row-btns" },
          btn("Install on a server", async () => { const id = await pick("Install " + k.title + " on…"); const it = id && itemOf(id); if (it) installKey(it, k, null).then(loadKeys); }, "btn-light"),
          btn("Copy public key", () => copyText(k.public_key, "Public key")),
          btn("Open", () => openItem(k.id))))))));
    out.push(sectionH("Known servers"), h("p", { class: "set-note", text: "Server identities trusted on this device. ONISM refuses to connect if one changes." }));
    if (!KNOWN.length) out.push(h("p", { class: "set-note", text: "None yet." }));
    else out.push(h("div", { class: "card rows" }, KNOWN.map((k) => h("div", { class: "row compact" },
      h("span", { class: "row-main" }, h("div", { class: "row-title mono", text: k.host }), h("div", { class: "row-sub mono", text: k.type + " " + k.fingerprint })),
      armed("Forget", "Tap again", async () => { const r = await api("/api/x/ssh/forget", { host: k.host }); KNOWN = r.known || []; render(); })))));
    return out;
  }
  async function genKey() {
    const t = await ask("New SSH key", "An ed25519 key. Its private half stays encrypted in ONISM.", { placeholder: "desktop key", ok: "Make" });
    if (t == null) return;
    await busy(null, async () => { const r = await api("/api/sshkey/generate", { title: t.trim() || "SSH key" }); toast("Key made · " + r.fingerprint); buzz("success"); await loadKeys(); });
  }
  async function importKey() {
    const title = h("input", { class: "field", placeholder: "Name" });
    const key = h("textarea", { class: "field srv-ta code", rows: 6, placeholder: "-----BEGIN OPENSSH PRIVATE KEY-----", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    const pass = h("input", { class: "field", type: "password", placeholder: "Passphrase (if it has one)", autocomplete: "off" });
    const ok = await modal("Import a key", [title, key, pass, h("p", { class: "set-note", text: "The key is saved without its passphrase, encrypted by ONISM." })], [{ text: "Cancel", value: false }, { text: "Import", value: true, cls: "btn-light" }]);
    const k = key.value, p = pass.value; key.value = ""; pass.value = "";
    if (!ok || !k.trim()) return;
    await busy(null, async () => { const r = await api("/api/sshkey/import", { title: title.value.trim() || "Imported key", key: k, passphrase: p }); toast("Imported · " + r.fingerprint); await loadKeys(); });
  }

  // ---------- SITES ----------
  function renderSites() {
    const sites = ((SV.mon || {}).sites) || [];
    const out = [h("div", { class: "result-bar" }, h("span", { class: "result-meta label", text: sites.length + " website" + (sites.length === 1 ? "" : "s") }),
      h("button", { type: "button", class: "sort-btn label", text: "Check now", onclick: (e) => checkNow(e.currentTarget) }))];
    out.push(h("div", { class: "btn-row" }, btn("Watch a website", () => addSite(), "btn-light")));
    if (!sites.length) { out.push(emptyState("Get told when a website goes down, or its SSL certificate or domain is about to expire. Logins with a web address can be watched too.")); return out; }
    out.push(h("div", { class: "card rows" }, sites.map((s) => {
      const st = s.status, hist = s.history || [];
      const sub = [];
      if (st) { sub.push(st.up ? (st.code || "up") + " · " + st.ms + " ms" : st.error || "down"); }
      else sub.push("not checked yet");
      const cert = st && st.cert_expires && !st.cert_expires.startsWith("0001") ? new Date(st.cert_expires) : null;
      const dom = st && st.domain_expires && !st.domain_expires.startsWith("0001") ? new Date(st.domain_expires) : null;
      const days = (d) => Math.round((d - Date.now()) / 864e5);
      return h("div", { class: "row tall srv-row" + (st && !st.up ? " down" : "") },
        stateDot(st),
        h("span", { class: "row-main" }, h("div", { class: "row-title", text: s.title }), h("div", { class: "row-sub mono", text: s.url }),
          h("div", { class: "row-sub", text: sub.join(" · ") }),
          h("div", { class: "srv-site-facts" },
            cert ? h("span", { class: "label" + (days(cert) < 14 ? " red" : ""), text: "SSL " + days(cert) + "D" }) : null,
            dom ? h("span", { class: "label" + (days(dom) < 30 ? " red" : ""), text: "Domain " + days(dom) + "D" }) : null,
            hist.length > 2 ? spark(hist.map((p) => p.ms), { w: 90, h: 16, down: hist.map((p) => !p.up) }) : null),
          h("div", { class: "btn-row srv-row-btns" }, btn("Open", () => openURL(s.url)), armed("Stop watching", "Tap again", async () => { await api("/api/monitor/watch", { id: s.id, on: false }); await loadData(); render(); }))));
    })));
    return out;
  }
  async function addSite() {
    const u = await ask("Watch a website", "Checked every few minutes from this device: up or down, SSL certificate and domain expiry.", { placeholder: "example.com", type: "url" });
    if (!u || !u.trim()) return;
    await busy(null, async () => { await api("/api/monitor/watch", { url: u.trim() }); await api("/api/x/monitor/run", {}).catch(() => {}); await loadData(); render(); toast("Watching " + u.trim()); });
  }

  // =====================================================================
  // Terminal
  // =====================================================================
  const TERMS = [];        // open terminals in this page
  let ACTIVE_ID = null;
  const ACTIVE = () => TERMS.find((t) => t.sid === ACTIVE_ID) || null;
  const K = { ctrl: false, alt: false, bcast: false, bset: new Set(), split: false, keys: null, fs: 0 };
  const enc = new TextEncoder(), dec = new TextDecoder();
  const FS_KEY = "onism.term.fs", KEYS_KEY = "onism.term.keys", KBD_KEY = "onism.term.kbd";
  K.fs = +(lsGet(FS_KEY) || 0) || (touch() ? 12 : 14);
  const kv = lsGet(KEYS_KEY);
  K.keys = kv == null ? touch() : kv !== "0"; // the key bar: phones by default
  K.smart = touch() && lsGet(KBD_KEY) !== "0"; // phones: the normal keyboard, with its suggestions

  let xtermP = null;
  function loadScript(src) {
    return new Promise((ok, no) => { const s = document.createElement("script"); s.src = src; s.onload = ok; s.onerror = () => no(new Error("Couldn't load the terminal")); document.head.append(s); });
  }
  function loadXterm() {
    if (window.Terminal && window.FitAddon) return Promise.resolve();
    if (!xtermP) {
      const css = document.createElement("link"); css.rel = "stylesheet"; css.href = "/vendor/xterm/xterm.css"; document.head.append(css);
      xtermP = loadScript("/vendor/xterm/xterm.js").then(() => Promise.all(["addon-fit", "addon-unicode11", "addon-search"].map((n) => loadScript("/vendor/xterm/" + n + ".js"))))
        .catch((e) => { xtermP = null; throw e; });
    }
    return xtermP;
  }
  function theme() {
    const cs = getComputedStyle(document.documentElement);
    const bg = cs.getPropertyValue("--bg").trim() || "#141828";
    let acc = cs.getPropertyValue("--accent").trim() || "#e8435f";
    if (!acc.startsWith("#")) acc = cs.getPropertyValue("--fg").trim() || "#f1f3fa"; // mono accent
    // Selected text is tinted with the accent.
    const an = /^#[0-9a-f]{6}$/i.test(acc) ? parseInt(acc.slice(1), 16) : 0x8086a0;
    const sel = (a) => "rgba(" + ((an >> 16) & 255) + "," + ((an >> 8) & 255) + "," + (an & 255) + "," + a + ")";
    return document.documentElement.getAttribute("data-theme") === "light" ? {
      background: bg, foreground: "#1b2136", cursor: acc, cursorAccent: bg, selectionBackground: sel(".22"),
      black: "#12172a", red: "#c62f43", green: "#1a7f4b", yellow: "#946200", blue: "#1f63d0", magenta: "#8a3fb0", cyan: "#0d7b86", white: "#b6bdd0",
      brightBlack: "#69718e", brightRed: "#d92d42", brightGreen: "#12996b", brightYellow: "#a87400", brightBlue: "#2f7df6", brightMagenta: "#a055c8", brightCyan: "#1596a3", brightWhite: "#dfe3ee",
    } : {
      background: bg, foreground: "#e4e8f4", cursor: acc, cursorAccent: bg, selectionBackground: sel(".38"),
      black: "#262c44", red: "#ff6b7a", green: "#4be0a0", yellow: "#f7c56b", blue: "#6aa5ff", magenta: "#c79bff", cyan: "#6fd8e8", white: "#c6cbdd",
      brightBlack: "#6b7494", brightRed: "#ff8b97", brightGreen: "#74ecb9", brightYellow: "#fad590", brightBlue: "#8fbcff", brightMagenta: "#d9b8ff", brightCyan: "#93e4f0", brightWhite: "#ffffff",
    };
  }

  // ---------- terminal look ----------
  // Colour themes and fonts. A server can have its own (red for production),
  // saved on the server item so every device shows it the same; otherwise
  // the look chosen "for all servers" on this device is used.
  // c: black red green yellow blue magenta cyan white, then the bright eight.
  const DARK16 = ["#262c44", "#ff6b7a", "#4be0a0", "#f7c56b", "#6aa5ff", "#c79bff", "#6fd8e8", "#c6cbdd", "#6b7494", "#ff8b97", "#74ecb9", "#fad590", "#8fbcff", "#d9b8ff", "#93e4f0", "#ffffff"];
  const LIGHT16 = ["#12172a", "#c62f43", "#1a7f4b", "#946200", "#1f63d0", "#8a3fb0", "#0d7b86", "#b6bdd0", "#69718e", "#d92d42", "#12996b", "#a87400", "#2f7df6", "#a055c8", "#1596a3", "#dfe3ee"];
  const TERM_THEMES = {
    onism: { name: "ONISM", note: "Follows the app" },
    black: { name: "Black", bg: "#000000", fg: "#e6e8ee", cur: "#6aa5ff", c: DARK16 },
    red: { name: "Red", note: "Production", bg: "#2b0d12", fg: "#ffe8ea", cur: "#ff5a6a", sel: "rgba(255,90,106,.34)", tint: "#ff4d5e",
      c: ["#3d151b", "#ff8f99", "#7fe3ae", "#ffd27a", "#8fbcff", "#e0b3ff", "#86e1ee", "#f0d5d8", "#8a5a61", "#ffb0b7", "#a2efc7", "#ffe0a3", "#b3d1ff", "#ecd0ff", "#aeeaf3", "#ffffff"] },
    amber: { name: "Amber", note: "Staging", bg: "#261b06", fg: "#fff0d2", cur: "#f7b955", sel: "rgba(247,185,85,.3)", tint: "#f7b955",
      c: ["#3a2b0e", "#ff7f7f", "#9be28a", "#ffd166", "#8fbcff", "#e0b3ff", "#86e1ee", "#eadcbe", "#8a7448", "#ffa3a3", "#b8eeaa", "#ffe08f", "#b3d1ff", "#ecd0ff", "#aeeaf3", "#ffffff"] },
    green: { name: "Green", note: "Safe to try", bg: "#0a2117", fg: "#e2f7ea", cur: "#4be0a0", sel: "rgba(75,224,160,.28)", tint: "#34c98a",
      c: ["#143526", "#ff7f8a", "#6fe6ac", "#f7d27a", "#86b8ff", "#d6b0ff", "#7fe0ea", "#cfe6d8", "#5c8672", "#ffa1aa", "#98f0c6", "#fae09c", "#aecfff", "#e6ccff", "#a6ecf3", "#ffffff"] },
    dracula: { name: "Dracula", bg: "#282a36", fg: "#f8f8f2", cur: "#f8f8f2", sel: "rgba(98,114,164,.5)",
      c: ["#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2", "#6272a4", "#ff6e6e", "#69ff94", "#ffffa5", "#d6acff", "#ff92df", "#a4ffff", "#ffffff"] },
    nord: { name: "Nord", bg: "#2e3440", fg: "#d8dee9", cur: "#d8dee9", sel: "rgba(136,192,208,.3)",
      c: ["#3b4252", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1", "#b48ead", "#88c0d0", "#e5e9f0", "#616e88", "#d08770", "#b4d19a", "#f0d9a6", "#9cb9d6", "#c7a5c1", "#8fbcbb", "#eceff4"] },
    tokyo: { name: "Tokyo Night", bg: "#1a1b26", fg: "#c0caf5", cur: "#c0caf5", sel: "rgba(122,162,247,.3)",
      c: ["#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6", "#565f89", "#ff899d", "#b0dd80", "#ecc07f", "#93b4ff", "#cdb0ff", "#9bdcff", "#c0caf5"] },
    gruvbox: { name: "Gruvbox", bg: "#282828", fg: "#ebdbb2", cur: "#ebdbb2", sel: "rgba(235,219,178,.22)",
      c: ["#3c3836", "#cc241d", "#98971a", "#d79921", "#458588", "#b16286", "#689d6a", "#a89984", "#928374", "#fb4934", "#b8bb26", "#fabd2f", "#83a598", "#d3869b", "#8ec07c", "#ebdbb2"] },
    monokai: { name: "Monokai", bg: "#272822", fg: "#f8f8f2", cur: "#f8f8f0", sel: "rgba(117,113,94,.5)",
      c: ["#3a3b34", "#f92672", "#a6e22e", "#f4bf75", "#66d9ef", "#ae81ff", "#a1efe4", "#f8f8f2", "#75715e", "#ff5c95", "#bdf05a", "#f8d08f", "#8ae3f5", "#c3a3ff", "#bdf5ec", "#f9f8f5"] },
    solarized: { name: "Solarized", bg: "#002b36", fg: "#93a1a1", cur: "#93a1a1", sel: "rgba(88,110,117,.45)",
      c: ["#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5", "#586e75", "#e35d5b", "#a0b526", "#d0a31c", "#4ba3e3", "#e05c9c", "#44bdb3", "#fdf6e3"] },
    paper: { name: "Paper", note: "Light", light: true, bg: "#ffffff", fg: "#1b2136", cur: "#1f63d0", sel: "rgba(47,125,246,.2)", c: LIGHT16 },
    sand: { name: "Sand", note: "Light", light: true, bg: "#fdf6e3", fg: "#586e75", cur: "#586e75", sel: "rgba(147,161,161,.3)",
      c: ["#073642", "#dc322f", "#738a05", "#a57800", "#268bd2", "#d33682", "#2aa198", "#93a1a1", "#657b83", "#cb4b16", "#859900", "#b58900", "#3d8fd1", "#6c71c4", "#35a69c", "#002b36"] },
  };
  const TERM_FONTS = {
    system: { name: "System" },
    jetbrains: { name: "JetBrains Mono", load: true },
    fira: { name: "Fira Code", load: true },
    source: { name: "Source Code Pro", load: true },
    plex: { name: "IBM Plex Mono", load: true },
  };
  const LOOK_KEY = "onism.term.look";
  const sysMono = () => getComputedStyle(document.documentElement).getPropertyValue("--mono").trim() || "monospace";
  const fontCss = (k) => { const f = TERM_FONTS[k]; return f && f.load ? '"' + f.name + '", ' + sysMono() : sysMono(); };
  function lookDefault() { try { return JSON.parse(lsGet(LOOK_KEY) || "{}") || {}; } catch { return {}; } }
  // The look a server's terminals get: its own, else this device's usual one.
  function lookOf(id) {
    const it = id && itemOf(id), d = lookDefault();
    const theme = (it && fv(it, "term_theme")) || d.theme || "onism", font = (it && fv(it, "term_font")) || d.font || "system";
    return { theme: TERM_THEMES[theme] ? theme : "onism", font: TERM_FONTS[font] ? font : "system" };
  }
  function xtermTheme(key) {
    const t = TERM_THEMES[key];
    if (!t || !t.bg) return theme();
    const n = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white", "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];
    const out = { background: t.bg, foreground: t.fg, cursor: t.cur || t.fg, cursorAccent: t.bg, selectionBackground: t.sel || "rgba(47,125,246,.35)" };
    n.forEach((k, i) => { out[k] = t.c[i]; });
    return out;
  }
  async function fontReady(key) {
    const f = TERM_FONTS[key];
    if (!f || !f.load || !document.fonts) return;
    try { await Promise.all([document.fonts.load('400 14px "' + f.name + '"'), document.fonts.load('700 14px "' + f.name + '"')]); } catch { /* falls back to the system font */ }
  }
  // Give a terminal its look (now, and again when the look is changed).
  async function applyLook(t, look) {
    look = look || lookOf(t.item);
    t.look = look;
    const th = xtermTheme(look.theme);
    t.x.options.theme = th;
    t.el.style.setProperty("--term-bg", th.background);
    renderTabs();
    await fontReady(look.font);
    if (t.look !== look || !t.x) return; // changed again meanwhile
    t.x.options.fontFamily = fontCss(look.font);
    fitTerm(t);
  }
  function relook(id) { for (const t of TERMS) if (!id || t.item === id) applyLook(t); }
  // A small picture of a theme: its background, text and a few colours.
  function lookSwatch(key, on, pick) {
    const t = TERM_THEMES[key], th = xtermTheme(key);
    const b = h("button", { type: "button", class: "look-opt" + (on ? " on" : ""), "aria-pressed": String(on), "aria-label": t.name, onclick: pick },
      h("span", { class: "look-chip" }, h("b", { text: "$ ls" }), h("span", { class: "look-dots" }, ...["red", "green", "yellow", "blue"].map((c) => { const d = h("i"); d.style.background = th[c]; return d; }))),
      h("span", { class: "look-name", text: t.name }), t.note ? h("span", { class: "look-note", text: t.note }) : null);
    const chip = b.firstChild;
    chip.style.background = th.background; chip.style.color = th.foreground;
    return b;
  }
  // Choose the colours and font of a server's terminals (id), or of all.
  async function termLook(id) {
    const it = id && itemOf(id);
    const cur = lookOf(id);
    let theme1 = cur.theme, font1 = cur.font;
    const prev = h("div", { class: "look-prev" });
    const themes = h("div", { class: "look-grid", role: "group", "aria-label": "Colours" });
    const fonts = h("div", { class: "chips wrap", role: "group", "aria-label": "Font" });
    const draw = () => {
      const th = xtermTheme(theme1);
      const span = (text, c, bold) => { const e = h("span", { text }); if (c) e.style.color = th[c]; if (bold) e.style.fontWeight = "700"; return e; };
      prev.style.background = th.background; prev.style.color = th.foreground; prev.style.fontFamily = fontCss(font1);
      prev.replaceChildren(
        h("div", null, span("deploy@" + (it ? it.title.toLowerCase().replace(/\s+/g, "-") : "server"), "green", true), span(":"), span("~/app", "blue", true), span("$ git status")),
        h("div", null, span("modified: ", "red"), span("server.js   "), span("new: ", "green"), span("README.md")),
        h("div", null, span("warning ", "yellow"), span("2 packages are out of date   "), span("0 errors", "cyan")),
        h("div", null, span("deploy@" + (it ? it.title.toLowerCase().replace(/\s+/g, "-") : "server"), "green", true), span(":"), span("~/app", "blue", true), span("$ "), (() => { const c = h("i", { class: "look-cur" }); c.style.background = th.cursor; return c; })()));
      themes.replaceChildren(...Object.keys(TERM_THEMES).map((k) => lookSwatch(k, k === theme1, () => { theme1 = k; draw(); })));
      fonts.replaceChildren(...Object.entries(TERM_FONTS).map(([k, f]) => {
        const b = h("button", { type: "button", class: "chip lc", "aria-pressed": String(k === font1), text: f.name, onclick: () => { font1 = k; fontReady(k).then(draw); draw(); } });
        b.style.fontFamily = fontCss(k);
        return b;
      }));
    };
    draw();
    for (const k of Object.keys(TERM_FONTS)) fontReady(k); // so each name shows in its own letters
    const v = await modal(it ? "Terminal look: " + it.title : "Terminal look", [
      prev, h("div", { class: "label", text: "Colours" }), themes, h("div", { class: "label", text: "Font" }), fonts,
      h("p", { class: "set-note", text: it ? "For this server only (red for production, so you always know where you are), or for all servers that have no look of their own." : "Used for every server that has no look of its own." }),
    ], [{ text: "Cancel", value: null }, it ? { text: "For all", value: "all" } : null, { text: it ? "For this server" : "Save", value: it ? "one" : "all", cls: "btn-primary" }].filter(Boolean), { wide: true });
    if (!v) return;
    try {
      if (v === "all") {
        lsSet(LOOK_KEY, JSON.stringify({ theme: theme1, font: font1 }));
        // This server follows it too, if it had a look of its own.
        if (it && (fv(it, "term_theme") || fv(it, "term_font"))) {
          if (fv(it, "term_theme")) await api("/api/server/field", { id, k: "term_theme", v: "" });
          if (fv(it, "term_font")) await api("/api/server/field", { id, k: "term_font", v: "" });
          await loadData();
        }
        relook();
        toast("Look saved for all servers");
      } else {
        if (theme1 !== fv(it, "term_theme")) await api("/api/server/field", { id, k: "term_theme", v: theme1 });
        if (font1 !== fv(it, "term_font")) await api("/api/server/field", { id, k: "term_font", v: font1 });
        await loadData();
        relook(id);
        toast("Look saved for " + it.title);
      }
      if (S.view === "servers" && $("term").hidden) render();
    } catch (e) { oops(e); }
  }

  // Open a new terminal on a server. kind: shell, tmux, claude, attach, cmd.
  // The server's own tmux session name (sshx.TmuxName("onism", title)).
  function tmuxName(title) {
    let n = String(title || "").toLowerCase().replace(/[^a-z0-9-]+/g, "-").replace(/^-+|-+$/g, "");
    if (n.length > 32) n = n.slice(0, 32).replace(/^-+|-+$/g, "");
    return "onism-" + (n || "main");
  }
  async function terminal(id, kind, opt = {}) {
    const it = itemOf(id);
    if (!it && SV.loaded) { await loadData(); }
    // "Terminal" again on a server with its tab open: that tab, not a second
    // window on the same tmux session (everything typed showed in both).
    // "New terminal" (+) asks for its own session by name.
    if (kind === "tmux" && !opt.name && !opt.dir && !opt.type && itemOf(id)) {
      const want = tmuxName(itemOf(id).title);
      const ex = TERMS.find((t) => t.item === id && t.tmux === want && !t.ended && !t.closing);
      if (ex) { focusTerm(ex.sid); showTerm(); return ex; }
    }
    const xp = loadXterm();
    const size = guessSize();
    toast("Connecting to " + ((itemOf(id) || {}).title || "server") + "…", { ms: 1500 });
    const r = await ssh(id, "term/open", { id, kind, dir: opt.dir || "", cmd: opt.cmd || "", name: opt.name || "", cols: size.cols, rows: size.rows });
    await xp;
    const t = addTerm({ sid: r.sid, title: r.title, kind: r.kind, tmux: r.tmux, item: id, ticket: r.ticket, typeOnReady: opt.type || "" });
    noteRecent(id);
    focusTerm(t.sid);
    showTerm();
    buzz("tick");
    return t;
  }
  // Reopen a terminal that is already running in onism serve.
  async function attachInfo(s) {
    await loadXterm();
    let t = TERMS.find((x) => x.sid === s.id);
    if (!t) t = addTerm({ sid: s.id, title: s.title, kind: s.kind, tmux: s.tmux, item: s.item });
    focusTerm(t.sid);
    showTerm();
  }
  function guessSize() {
    const fs = K.fs, w = window.innerWidth, hh = (window.visualViewport ? window.visualViewport.height : window.innerHeight) - 70 - (K.keys ? 48 : 0);
    return { cols: Math.max(20, Math.min(400, Math.floor(w / (fs * 0.6)))), rows: Math.max(8, Math.min(200, Math.floor(hh / (fs * 1.2)))) };
  }
  function addTerm(o) {
    const t = Object.assign({ ws: null, ended: false, closing: false, tries: 0, status: "connecting…", el: null, x: null, fit: null, search: null, readyOnce: false }, o);
    const el = h("div", { class: "term-pane", "data-sid": t.sid });
    const host = h("div", { class: "term-x" });
    const st = h("div", { class: "term-status", hidden: true });
    el.append(host, st);
    el.addEventListener("pointerdown", () => { if (ACTIVE_ID !== t.sid) focusTerm(t.sid); });
    el.addEventListener("click", () => { if (K.smart && !t.x.hasSelection()) inFocus(); });
    t.el = el; t.statusEl = st;
    const look = lookOf(t.item);
    el.style.setProperty("--term-bg", xtermTheme(look.theme).background);
    const x = new window.Terminal({
      fontFamily: sysMono(),
      fontSize: K.fs, cursorBlink: true, scrollback: 5000, allowProposedApi: true, theme: xtermTheme(look.theme),
      macOptionIsMeta: true, rightClickSelectsWord: true, smoothScrollDuration: 0, drawBoldTextInBrightColors: false,
      cursorInactiveStyle: K.smart ? "block" : "outline",
    });
    const fit = new window.FitAddon.FitAddon();
    x.loadAddon(fit);
    try { const u = new window.Unicode11Addon.Unicode11Addon(); x.loadAddon(u); x.unicode.activeVersion = "11"; } catch { /* old browser */ }
    try { t.search = new window.SearchAddon.SearchAddon(); x.loadAddon(t.search); } catch { t.search = null; }
    t.x = x; t.fit = fit;
    x.open(host);
    x.onData((d) => {
      if (touch() && !K.smart) { inLog("keys", inMask(d.length > 24 ? d.slice(0, 24) + "…" : d)); d = spaceGuard(d, true); }
      typed(t, d);
    });
    x.onBinary((d) => sendRaw(t, Uint8Array.from(d, (c) => c.charCodeAt(0) & 255)));
    x.onTitleChange((s) => { t.remoteTitle = s; renderTabs(); });
    // A program that hides the cursor (Claude Code, a full-screen app
    // drawing its own) types somewhere else: no guessing there.
    try {
      const cur = (on) => (ps) => { if (ps.some((v) => v === 25 || (Array.isArray(v) && v.includes(25)))) { pd(t).hid = !on; predDraw(t); } return false; }; // tmux hides it for a moment while it draws
      x.parser.registerCsiHandler({ prefix: "?", final: "h" }, cur(true));
      x.parser.registerCsiHandler({ prefix: "?", final: "l" }, cur(false));
    } catch { /* old xterm */ }
    x.onScroll(() => predDraw(t));
    // Ctrl+Shift+C / V copy and paste on a keyboard; Ctrl+C stays ^C.
    x.attachCustomKeyEventHandler((e) => {
      if (e.type !== "keydown") return true;
      if (e.ctrlKey && e.shiftKey && (e.key === "C" || e.key === "c")) { copySel(t); return false; }
      if (e.ctrlKey && e.shiftKey && (e.key === "V" || e.key === "v")) { pasteClip(t); return false; }
      if (e.ctrlKey && (e.key === "+" || e.key === "=")) { fontBy(1); return false; }
      if (e.ctrlKey && e.key === "-") { fontBy(-1); return false; }
      return true;
    });
    const ta = x.textarea;
    if (ta) {
      ta.setAttribute("autocapitalize", "off"); ta.setAttribute("autocorrect", "off"); ta.setAttribute("spellcheck", "false"); ta.setAttribute("enterkeyhint", "send");
      ta.addEventListener("focus", () => { if (K.smart) inFocus(); else nativeKbd(1); });
      ta.addEventListener("blur", () => { if (!K.smart) nativeKbd(0); });
    }
    pinch(t);
    swipeScroll(t);
    new ResizeObserver(() => fitTerm(t)).observe(el);
    TERMS.push(t);
    applyLook(t, look);
    connect(t);
    nativeKeep();
    return t;
  }
  function fitTerm(t) {
    if (!t.x || !t.el.isConnected || !t.el.offsetWidth) return;
    clearTimeout(t._fit);
    t._fit = setTimeout(() => {
      try { t.fit.fit(); } catch { return; }
      sendResize(t);
    }, 40);
  }
  function sendResize(t) {
    if (t.ws && t.ws.readyState === 1 && t.x) {
      const c = t.x.cols, r = t.x.rows;
      if (c === t._c && r === t._r && !t._forceSize) return;
      t._c = c; t._r = r; t._forceSize = false;
      predReset(t, "resize");
      t.ws.send(JSON.stringify({ t: "resize", cols: c, rows: r }));
    }
  }
  function setStatus(t, s) {
    t.status = s;
    t.statusEl.hidden = !s;
    t.statusEl.textContent = s || "";
    renderTabs();
  }
  // One live connection per tab. Reconnect, a dropped line coming back and
  // the phone waking up can each start one: only the newest may finish, and
  // a replaced socket neither draws nor reconnects (two live sockets showed
  // everything twice).
  async function connect(t) {
    if (t.ended || t.closing) return;
    const gen = t.gen = (t.gen || 0) + 1;
    clearTimeout(t._retry);
    let ticket = t.ticket; t.ticket = null;
    if (!ticket) {
      try { ticket = (await api("/api/x/term/ticket", { sid: t.sid })).ticket; }
      catch (e) {
        if (gen !== t.gen) return;
        // Gone here (ONISM restarted): a tmux session still runs on the server.
        if (e.status === 404) { if (t.tmux && t.item && !t.closing) reopen(t); else ended(t, "closed"); return; }
        if (e.status === 423 || e.status === 401) { setStatus(t, "locked"); return; }
        retry(t); return;
      }
    }
    if (gen !== t.gen || t.ended || t.closing) return; // a newer connect took over
    if (t.ws) { const old = t.ws; t.ws = null; try { old.close(); } catch { /* gone */ } }
    const ws = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/term/ws?t=" + encodeURIComponent(ticket));
    ws.binaryType = "arraybuffer";
    t.ws = ws;
    ws.onmessage = (ev) => {
      if (t.ws !== ws) return; // replaced
      if (typeof ev.data === "string") {
        let m; try { m = JSON.parse(ev.data); } catch { return; }
        if (m.t === "ready") {
          t.tries = 0;
          t.x.reset();
          pd(t).hid = false; predReset(t);
          setStatus(t, "");
          t._forceSize = true;
          try { t.fit.fit(); } catch { /* hidden */ }
          sendResize(t);
          if (t.typeOnReady) { const s = t.typeOnReady; t.typeOnReady = ""; setTimeout(() => sendOne(t, enc.encode(s)), t.tmux ? 900 : 500); }
          t.readyOnce = true;
        } else if (m.t === "exit") ended(t, m.msg || "ended");
        return;
      }
      predHeard(t);
      t.x.write(new Uint8Array(ev.data), () => predSoon(t));
    };
    ws.onclose = () => {
      if (t.ws !== ws) return; // replaced on purpose: the new one carries on
      t.ws = null;
      if (t.ended || t.closing) return;
      retry(t);
    };
  }
  function retry(t) {
    if (t.ended || t.closing) return;
    t.tries++;
    setStatus(t, "reconnecting…");
    clearTimeout(t._retry);
    t._retry = setTimeout(() => connect(t), Math.min(15000, 400 * Math.pow(1.8, Math.min(t.tries, 8))));
  }
  function ended(t, why) {
    // A tmux tab whose SSH connection dropped (Wi-Fi to mobile data,
    // Tailscale reconnecting, the server's network blinking): the session
    // still runs on the server, so open SSH again and carry on in this tab.
    if (t.tmux && t.item && !t.closing && /connection lost/.test(why || "")) { reopen(t); return; }
    t.ended = true;
    clearTimeout(t._retry);
    predReset(t);
    try { t.ws && t.ws.close(); } catch { /* gone */ }
    t.ws = null;
    t.x.write("\r\n\x1b[2m[" + (why === "exit 0" ? "session ended" : "ended: " + why) + "]\x1b[0m\r\n");
    setStatus(t, "");
    renderTabs();
  }
  async function reopen(t) {
    if (t.closing || t.ended) return;
    clearTimeout(t._retry);
    if (t.ws) { const old = t.ws; t.ws = null; try { old.close(); } catch { /* gone */ } }
    t.reopening = true;
    t.tries++;
    setStatus(t, "connection lost · reconnecting…");
    renderTabs();
    let r;
    try {
      r = await api("/api/x/term/open", { id: t.item, kind: "attach", name: t.tmux, cols: (t.x && t.x.cols) || 80, rows: (t.x && t.x.rows) || 24 });
    } catch (e) {
      if (t.closing) return;
      // A problem waiting won't fix (the server's identity changed, the
      // server was deleted): say so and stop.
      if (e.status === 404 || /identity|unknown_host|hostkey/i.test((e.code || "") + " " + (e.message || ""))) {
        t.reopening = false; t.ended = true; setStatus(t, ""); renderTabs();
        t.x.write("\r\n\x1b[2m[ended: " + (e.message || "can't reconnect") + "]\x1b[0m\r\n");
        return;
      }
      if (e.status === 423 || e.status === 401) setStatus(t, "locked · unlock ONISM to reconnect");
      else setStatus(t, "can't reach " + t.title + " · trying again…");
      t._retry = setTimeout(() => reopen(t), Math.min(15000, 1000 * Math.pow(1.6, Math.min(t.tries, 8))));
      return;
    }
    if (t.closing) { api("/api/x/term/close", { sid: r.sid }).catch(() => {}); return; }
    const old = t.sid;
    t.sid = r.sid; t.ticket = r.ticket; t.reopening = false;
    t.el.dataset.sid = r.sid;
    if (ACTIVE_ID === old) ACTIVE_ID = r.sid;
    if (K.bset && K.bset.has(old)) { K.bset.delete(old); K.bset.add(r.sid); }
    if (K.splitWith === old) K.splitWith = r.sid;
    api("/api/x/term/close", { sid: old }).catch(() => {}); // the dead one
    renderTabs();
    connect(t);
  }
  // Back from the background (phone screen on), or the network is back:
  // reconnect at once instead of waiting for the next try.
  function reconnectNow() {
    for (const t of TERMS) if (!t.ws && !t.ended && !t.closing) { clearTimeout(t._retry); t.tries = 0; if (t.reopening) reopen(t); else connect(t); }
  }
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") reconnectNow(); });
  window.addEventListener("online", () => setTimeout(reconnectNow, 800)); // let the new network settle

  function sendRaw(t, bytes) {
    if (t.sink) { t.sink(dec.decode(bytes)); return; } // a computer's screen (screen.js)
    const targets = K.bcast ? TERMS.filter((x) => K.bset.has(x.sid) || x === t) : [t];
    const typedText = bytes.length <= 64 ? dec.decode(bytes) : "";
    for (const x of targets) { predict(x, typedText); deliver(x, bytes); }
  }
  // Scrolling back in a tmux tab (a swipe, a mouse wheel) puts tmux in its
  // scroll mode, where typed keys are scroll-mode commands: "echo hi"
  // typed there lost "echo ". So before the first thing typed after
  // scrolling back, tmux is asked to leave that mode (only if it's in it),
  // and what's typed meanwhile waits, at most a moment.
  const WHEEL = /^\x1b\[<(6[45]);/;
  function deliver(x, bytes) {
    if (!(x.ws && x.ws.readyState === 1 && !x.ended) && !x.hold) return;
    const head = bytes.length < 40 ? dec.decode(bytes) : "";
    const mouse = head.startsWith("\x1b[<");
    if (!mouse && x.hold) { x.hold.push(bytes); return; }
    if (!mouse && x.scrolledBack && x.tmux && x.item) {
      x.scrolledBack = false;
      x.hold = [bytes];
      const done = () => { const q = x.hold || []; x.hold = null; for (const b of q) deliver(x, b); };
      api("/api/x/term/leave-scroll", { id: x.item, tmux: x.tmux }).then(done, done);
      setTimeout(() => { if (x.hold) done(); }, 2500); // never hold typing longer
      return;
    }
    const w = WHEEL.exec(head);
    if (w && w[1] === "64" && x.tmux) x.scrolledBack = true;
    if (x.ws && x.ws.readyState === 1 && !x.ended) { x.ws.send(bytes); if (!mouse && x.x && x.x.buffer.active.viewportY < x.x.buffer.active.baseY) x.x.scrollToBottom(); }
  }
  // Typed text, with the sticky Ctrl/Alt from the key bar applied.
  function typed(t, d) {
    if ((K.ctrl || K.alt) && d.length === 1) {
      let c = d;
      if (K.ctrl) {
        const u = c.toUpperCase().charCodeAt(0);
        if (u >= 64 && u <= 95) c = String.fromCharCode(u - 64);
        else if (c === " ") c = "\x00";
        else if (c === "?") c = "\x7f";
      }
      if (K.alt) c = "\x1b" + c;
      d = c;
      K.ctrl = K.alt = false;
      renderKeys();
    }
    sendRaw(t, enc.encode(d));
  }
  // To this terminal only, also while typing goes to several: a saved
  // password, a snippet or a prepared command is meant for the one in front.
  function sendOne(t, bytes) {
    deliver(t, bytes);
  }
  function typeInto(t, text) { if (t && t.sink) t.sink(text); else if (t) { if (IN.hold) inFlush(); IN.last = ""; spaceGuardOff(); sendOne(t, enc.encode(text)); inReset(); } }

  // ---------- instant typing (predicted echo) ----------
  // On a slow connection (mobile data, a server far away) every letter
  // waits for the server to send it back before it shows. Like Mosh, ONISM
  // shows the letters you type at once, faintly underlined, over the real
  // screen; the server's reply confirms them, and if it shows something
  // else they simply go. Nothing is ever written into the terminal itself.
  // Only plain letters typed at the end of a line are guessed. After Enter,
  // a control key, an arrow or anything unusual, nothing is shown until the
  // server has echoed the first letter again: a password prompt (which
  // echoes nothing) never shows what's typed.
  const PRED_KEY = "onism.term.predict";
  let predMode = ["on", "off"].includes(lsGet(PRED_KEY)) ? lsGet(PRED_KEY) : "auto";
  function pd(t) {
    return t.pd || (t.pd = { srtt: 0, slow: false, t0: 0, keys: "", at: 0, left: -1, shown: false, dirty: false, lastKey: 0, hid: false, el: null, tm: 0, chk: 0, why: "" });
  }
  function predOn(t) {
    const p = pd(t), x = t.x;
    if (predMode === "off" || !x || !(t.ws && t.ws.readyState === 1) || t.ended || t.hold || t.scrolledBack) return false;
    // A hidden cursor: Claude Code or a full-screen app drawing its own.
    // (tmux itself is on the "alternate screen", so that says nothing; in
    // vim or less a key that isn't echoed back is never confirmed, so never shown.)
    if (p.hid) return false;
    return predMode === "on" || p.slow;
  }
  // Forget the guesses. Keys may still be on their way, so the next guess
  // waits until they're back; and the next line's first letter is shown
  // only once the server has echoed it (a password prompt never does).
  function predReset(t, why) {
    const p = pd(t);
    if (p.keys || p.shown) { p.dirty = true; p.why = why || "?"; } // why: for the test state
    p.keys = ""; p.shown = false; p.left = -1;
    clearTimeout(p.tm);
    predDraw(t);
  }
  // Places on the screen as one running count (row × columns + column), so
  // a long command carries on to the next row the way the terminal wraps it.
  const curAt = (t) => { const b = t.x.buffer.active; return (b.baseY + b.cursorY) * t.x.cols + b.cursorX; };
  const rowEmpty = (t, row) => { const l = t.x.buffer.active.getLine(row); return !l || l.translateToString(true) === ""; };
  // The keys not yet confirmed, played from the last confirmed point:
  // where the cursor ends and which cells change (an erased one is " ").
  function predSim(p, n) {
    let pos = p.at;
    const cells = new Map();
    for (let i = 0; i < n; i++) {
      const c = p.keys[i];
      if (c === "\x7f") { pos--; cells.set(pos, " "); } else { cells.set(pos, c); pos++; }
    }
    return { pos, cells };
  }
  function predict(t, s) {
    const p = pd(t), now = performance.now();
    if (!s) { predReset(t, "paste"); return; } // a long paste or raw bytes: not guessed
    if (!p.t0 && /[ -~]/.test(s)) p.t0 = now;
    if (!predOn(t)) { predReset(t, "off"); p.lastKey = now; return; }
    const x = t.x, b = x.buffer.active, cols = x.cols;
    for (const c of s) {
      const bs = c === "\x7f";
      if (!bs && !(c >= " " && c <= "~")) { predReset(t, "key"); p.lastKey = now; continue; } // Enter, Ctrl, arrows, other scripts
      if (!p.keys) {
        // Start only where nothing is still on its way, at the end of a line.
        const row = b.baseY + b.cursorY, line = b.getLine(row);
        if ((p.dirty && now - p.lastKey < 2 * p.srtt + 120) || !line || line.translateToString(true).length > b.cursorX || !rowEmpty(t, row + 1)) {
          p.dirty = true; p.lastKey = now; continue;
        }
        p.dirty = false; p.at = curAt(t);
        if (p.left < 0 || p.left > p.at) p.left = p.at; // nothing typed here yet to rub out
      }
      const pos = predSim(p, p.keys.length).pos;
      // Rub out only letters typed on this line (never the prompt). A new
      // row only if it's empty, and not much at once.
      const bad = bs ? pos - 1 < p.left
        : p.keys.length >= 200 || (pos % cols === 0 && pos > p.at && !rowEmpty(t, pos / cols));
      if (bad) { predReset(t, bs ? "rubout" : "edge"); p.lastKey = now; continue; }
      p.keys += c;
      p.lastKey = now;
    }
    predDraw(t);
    clearTimeout(p.tm);
    // Not confirmed in good time (the screen changed, echo turned off): drop it.
    if (p.keys) p.tm = setTimeout(() => predExpire(t), Math.max(1000, 4 * p.srtt));
  }
  // Output arrived: how long the server took to echo a key.
  function predHeard(t) {
    const p = t.pd;
    if (!p || !p.t0) return;
    const ms = performance.now() - p.t0;
    p.t0 = 0;
    if (ms > 5000) return;
    p.srtt = p.srtt ? 0.8 * p.srtt + 0.2 * ms : ms;
    if (p.srtt > 60) p.slow = true; else if (p.srtt < 30) p.slow = false;
  }
  function predSoon(t) {
    const p = t.pd;
    if (!p || !p.keys || p.chk) return;
    p.chk = setTimeout(() => { p.chk = 0; predCheck(t); }, 20); // a burst of output settles first
  }
  // Compare with the screen: the keys whose result the server now shows
  // (the cells and the cursor) are confirmed. Anything else on the screen
  // means the guess was wrong, and it goes.
  function predCheck(t) {
    const p = pd(t);
    if (!p.keys || !t.x) return;
    // The earliest point that fits: "x" then Backspace looks just like
    // before the x, and the server may not have had them yet.
    let n = 1;
    for (; n <= p.keys.length; n++) if (predFits(t, p, n)) break;
    if (n > p.keys.length) { if (curAt(t) !== p.at) predReset(t, "other"); return; } // nothing yet, or something else
    p.at = predSim(p, n).pos; p.keys = p.keys.slice(n); p.shown = true;
    clearTimeout(p.tm);
    if (p.keys) p.tm = setTimeout(() => predExpire(t), Math.max(1000, 4 * p.srtt));
    predDraw(t);
  }
  function predFits(t, p, n) {
    const b = t.x.buffer.active, cols = t.x.cols, st = predSim(p, n);
    if (st.pos !== curAt(t)) return false;
    for (const [i, c] of st.cells) {
      const line = b.getLine(Math.floor(i / cols)), cell = line && line.getCell(i % cols);
      if (((cell && cell.getChars()) || " ") !== c) return false;
    }
    return true;
  }
  // The wait ran out: confirmed if the screen shows them all, else wrong.
  function predExpire(t) {
    const p = pd(t);
    if (p.keys && t.x && predFits(t, p, p.keys.length)) { p.at = predSim(p, p.keys.length).pos; p.keys = ""; predDraw(t); return; }
    predReset(t, "late");
  }
  function predDraw(t) {
    const p = pd(t), x = t.x;
    const scr = x && x.element && x.element.querySelector(".xterm-screen");
    if (!p.keys || !p.shown || !scr || !predOn(t)) { if (p.el) p.el.hidden = true; return; }
    if (!p.el || !p.el.isConnected) { p.el = document.createElement("div"); p.el.className = "term-pred"; p.el.setAttribute("aria-hidden", "true"); scr.append(p.el); }
    const cols = x.cols, top = x.buffer.active.viewportY, cw = scr.clientWidth / cols, chh = scr.clientHeight / x.rows, th = x.options.theme || {};
    const st = p.el.style;
    st.fontFamily = x.options.fontFamily; st.fontSize = x.options.fontSize + "px"; st.lineHeight = chh + "px";
    st.color = th.foreground || "#ddd";
    const sim = predSim(p, p.keys.length), cells = new Map(sim.cells);
    if (!cells.has(p.at)) cells.set(p.at, " "); // cover the real cursor, which waits for the server
    const kids = [];
    const cell = (i, c, cls) => {
      const r = Math.floor(i / cols) - top;
      if (r < 0 || r >= x.rows) return null; // off the screen (the next row isn't there yet)
      const e = document.createElement("span");
      e.textContent = c; e.className = cls;
      e.style.left = (i % cols) * cw + "px"; e.style.top = r * chh + "px"; e.style.width = cw + "px"; e.style.height = chh + "px";
      e.style.background = th.background || "#000";
      kids.push(e);
      return e;
    };
    for (const [i, c] of cells) if (i !== sim.pos) cell(i, c, c === " " ? "" : "g");
    const cur = cell(sim.pos, "", "term-pred-cur");
    if (cur) cur.style.background = th.cursor || th.foreground || "#ddd";
    p.el.replaceChildren(...kids);
    p.el.hidden = false;
  }

  // ---------- phone typing ----------
  // The phone's own keyboard (word suggestions, swipe typing, any language)
  // types into a small unseen box, and every change in that box goes to the
  // server as typed text and backspaces: a suggestion that replaces "teh" by
  // "the" is two backspaces and "he". xterm's own input needs a keyboard
  // without suggestions, which is the "plain keys" choice in the menu.
  // The box holds a few line breaks (the pad) and then only the word being
  // typed. The pad is what Backspace deletes when the box has no word, and
  // a line break in front of the cursor tells the keyboard it is at the
  // start of a line, so it has no earlier space or full stop to "tidy up".
  const PADN = 8, PAD = "\n".repeat(PADN);
  // last: what the box sent last (""; after a key, a paste or anything else in between).
  // raw, pos: the box and its caret as last seen (to tell a caret move from typing).
  // moved: the keyboard's cursor gesture moved the caret and the box hasn't been started again yet.
  // mid: after such a move the caret rests in the middle of the pad, so it can go right as well as left.
  // to: where typing goes when it isn't a terminal (screen.js).
  const IN = { el: null, to: null, text: "", pad: PADN, composing: false, hold: null, log: [], t0: Date.now(), last: "", raw: PAD, pos: PADN, moved: false, mid: false, settle: null, quiet: 0, bs: 0 };
  // What the app tells Android about the keyboard: 0 normal page, 1 plain keys, 2 suggestions without autocorrect.
  function nativeKbd(mode) {
    try { const nv = NV(); if (!nv) return; if (nv.termMode) nv.termMode(mode); else if (nv.termFocus) nv.termFocus(mode === 1); } catch { /* old app */ }
  }
  // The keyboard report (in the terminal menu) shows what the keyboard did,
  // with letters, digits and most symbols hidden (space, full stop, comma,
  // slash and dash are what keyboards rewrite, so those show).
  function inMask(s) {
    return String(s == null ? "" : s).replace(/\p{Lu}/gu, "A").replace(/\p{L}/gu, "a").replace(/\p{N}/gu, "0").replace(/[^Aa0 .,\/\-\n\r\x00-\x1f\x7f]/gu, "#").replace(/ /g, "␣").replace(/\n/g, "↵").replace(/\r/g, "⏎").replace(/\x7f/g, "⌫").replace(/[\x00-\x1f]/g, "^");
  }
  function inLog(what, detail) {
    IN.log.push(((Date.now() - IN.t0) / 1000).toFixed(2) + " " + what + (detail ? " " + detail : ""));
    if (IN.log.length > 120) IN.log.splice(0, IN.log.length - 120);
  }
  // A typed space stays. Some keyboards take the space back when a full
  // stop (or other punctuation) is typed after it: "cd .." would become
  // "cd..". Whatever way the keyboard does it and however slowly, the
  // pattern is the same: a space was typed, one Backspace arrives that no
  // finger pressed, and punctuation follows at once. Then the space goes back in.
  // key: the Backspace came as the Backspace key (a finger can do that too,
  // only not this fast), so the time allowed is shorter.
  const SP = { on: false, undone: 0, wait: 0 };
  function spaceGuard(d, key) {
    const now = Date.now();
    if (d === "\x7f" && SP.on) { SP.on = false; SP.undone = now; SP.wait = key ? 100 : 160; return d; }
    if (SP.undone && now - SP.undone < SP.wait && /^[^\p{L}\p{N}\s\x00-\x1f\x7f]{1,3}$/u.test(d)) {
      SP.undone = 0; SP.on = false;
      inLog("fix", "the space before " + inMask(d) + " was put back");
      return " " + d;
    }
    SP.undone = 0;
    SP.on = d.length > 0 && d.endsWith(" ") && !/[\x00-\x1f\x7f]/.test(d);
    return d;
  }
  function spaceGuardOff() { SP.on = false; SP.undone = 0; }
  const inTo = () => IN.to || ACTIVE();
  function inParts(v) { const text = v.replace(/\n/g, ""); return { text, pad: v.length - text.length }; }
  function inReset() {
    if (!IN.el) return;
    clearTimeout(IN.hold); IN.hold = null;
    IN.el.value = PAD; IN.text = ""; IN.pad = PADN; IN.composing = false;
    const at = IN.mid ? PADN >> 1 : PADN;
    try { IN.el.setSelectionRange(at, at); } catch { /* not focused */ }
    clearTimeout(IN.settle);
    IN.raw = PAD; IN.pos = at; IN.moved = false;
  }
  // The keyboard's cursor gesture (a swipe along the space bar) moves the
  // caret in the box and changes nothing else: each step is an arrow key
  // for the terminal.
  function inCaret() {
    const el = IN.el;
    if (!el || document.activeElement !== el) return;
    const p = el.selectionStart;
    if (IN.composing || IN.hold || el.selectionEnd !== p || el.value !== IN.raw || Date.now() < IN.quiet) { IN.raw = el.value; IN.pos = p; return; }
    const d = p - IN.pos, t = inTo();
    if (!d || !t) return;
    IN.pos = p;
    inLog("caret", (d < 0 ? "left " : "right ") + Math.abs(d));
    sendRaw(t, enc.encode(keySeq(d < 0 ? "left" : "right").repeat(Math.abs(d))));
    IN.last = ""; IN.moved = true; spaceGuardOff();
    // When the gesture rests, the box starts again with room on both sides.
    clearTimeout(IN.settle);
    IN.settle = setTimeout(() => { if (IN.moved && !IN.composing && !IN.hold && document.activeElement === el) { IN.mid = true; inReset(); } }, 350);
  }
  // Typing straight after the caret moved, before the box started again:
  // what changed in the box, where the caret is, goes to the terminal as it is.
  function inMovedInput() {
    const old = IN.raw, cur = IN.el.value, t = inTo();
    let a = 0, z = 0;
    const n = Math.min(old.length, cur.length);
    while (a < n && old.charCodeAt(a) === cur.charCodeAt(a)) a++;
    while (z < n - a && old.charCodeAt(old.length - 1 - z) === cur.charCodeAt(cur.length - 1 - z)) z++;
    const gone = old.slice(a, old.length - z), add = cur.slice(a, cur.length - z).replace(/\n/g, "\r");
    const out = "\x7f".repeat(Array.from(gone).length) + add;
    inLog("send", inMask(out) + " (at the moved cursor)");
    if (t && out) sendRaw(t, enc.encode(out));
    IN.last = ""; IN.mid = true;
    inReset();
  }
  function inFocus() { if (IN.el && document.activeElement !== IN.el) IN.el.focus({ preventScroll: true }); }
  // Back to typing after a dialog (the keyboard stays up).
  function backToTyping(t) { if (!t || $("term").hidden) return; if (K.smart) inFocus(); else if (t.x) t.x.focus(); }
  function inKey(seq) {
    if (IN.hold) inFlush(); // a Backspace still waiting goes first
    const t = inTo();
    IN.last = ""; IN.mid = false; spaceGuardOff();
    if (t) sendRaw(t, enc.encode(seq));
    if (K.ctrl || K.alt) { K.ctrl = K.alt = false; renderKeys(); } // Ctrl was for this key, not the next letter
    inReset();
  }
  // inPlan: what to send for a change of the box from (text, pad) to
  // (ntext, npad). Kept free of the page so it can be tested alone.
  //   back  backspaces to send first
  //   out   text to send after them
  //   fixed the keyboard tried to rewrite something already sent, and was stopped
  // last is what was sent just before (a lone " " is a space typed by hand).
  function inPlan(text, pad, ntext, npad, last) {
    let p = 0;
    const n = Math.min(text.length, ntext.length);
    while (p < n && text.charCodeAt(p) === ntext.charCodeAt(p)) p++;
    if (p > 0 && (text.charCodeAt(p) & 0xfc00) === 0xdc00) p--; // never split an emoji's two halves
    const gone = text.slice(p), add = ntext.slice(p);
    const padLost = Math.max(0, pad - npad), enters = Math.max(0, npad - pad);
    let back = Array.from(gone).length + padLost, out = add, fixed = false;
    if (add === ". " && last === " " && ((padLost === 1 && !gone) || (gone === " " && !padLost))) {
      // Two spaces: the keyboard takes the first back and writes ". " (its
      // "double-space full stop"). A typed full stop comes as "." alone.
      // In a shell two spaces are two spaces: "rm -rf" must not become "rm -rf .".
      back = 0; out = " "; fixed = true;
    } else if (add && (padLost || (gone && !gone.trim())) && /^[^\p{L}\p{N}\s]{1,3} ?$/u.test(add)) {
      // "cd" space "." : some keyboards take the space back and put ". "
      // (and two spaces become ". "). The space was typed, so it stays.
      back = 0; out = add.replace(/ $/, ""); fixed = true;
    } else if (add && padLost) {
      back -= padLost; fixed = true; // it reached behind the box while adding text: not a Backspace
    }
    if (enters) out += "\r".repeat(enters);
    return { back, out, fixed, enters };
  }
  function inChanged(e) {
    const now = inParts(IN.el.value);
    if (e) inLog("input", (e.inputType || "") + " [" + inMask(e.data) + "] box=" + now.pad + "+" + inMask(now.text));
    if (IN.moved) { inMovedInput(); return; }
    if (now.text === IN.text && now.pad === IN.pad) return;
    // Something was only taken away. A real Backspace stays that way; a
    // keyboard tidying up follows it with new text at once, so wait a moment.
    const shorter = now.pad <= IN.pad && now.text.length < IN.text.length && IN.text.startsWith(now.text);
    if ((shorter || (now.text === IN.text && now.pad < IN.pad))) {
      // The Backspace key itself was just pressed (the keyboard said so): no
      // need to wait and see, and what is typed next can't swallow it.
      if (Date.now() - IN.bs < 120) { IN.bs = 0; IN.key = true; inFlush(); IN.key = false; return; }
      if (!IN.hold) IN.hold = setTimeout(inFlush, 24);
      return;
    }
    inFlush();
  }
  function inFlush() {
    clearTimeout(IN.hold); IN.hold = null;
    if (!IN.el) return;
    const t = inTo(), cur = IN.el.value, now = inParts(cur);
    // Several lines at once (the keyboard's clipboard chip, voice typing
    // with "new line"): a paste, so the lines stay apart and the shell
    // doesn't run them joined together or one by one unseen.
    const body = cur.replace(/^\n+/, "");
    if (/\n[^\n]/.test(body)) {
      const keep = body.startsWith(IN.text) ? IN.text.length : 0;
      IN.last = "";
      inLog("send", "paste of " + body.split("\n").length + " lines");
      if (t) {
        if (!keep && IN.text) sendRaw(t, enc.encode("\x7f".repeat(Array.from(IN.text).length)));
        t.x.paste(body.slice(keep));
      }
      inReset();
      return;
    }
    const plan = inPlan(IN.text, IN.pad, now.text, now.pad, IN.last);
    IN.text = now.text; IN.pad = now.pad;
    if (!plan.back && !plan.out) return;
    inLog("send", inMask("\x7f".repeat(plan.back) + plan.out) + (plan.fixed ? " (kept what was typed)" : ""));
    if (!t) { inReset(); return; }
    if (plan.back) sendRaw(t, enc.encode("\x7f".repeat(plan.back)));
    if (plan.back === 1 && !plan.out) spaceGuard("\x7f", IN.key);
    else if (plan.back) spaceGuardOff();
    if (plan.out) plan.out = spaceGuard(plan.out);
    IN.last = plan.out;
    const sticky = (K.ctrl || K.alt) && !plan.back && plan.out.length === 1;
    if (sticky) typed(t, plan.out); else if (plan.out) sendRaw(t, enc.encode(plan.out));
    if (sticky || plan.fixed || plan.enters || now.pad < PADN || (cur.length > 2000 && !IN.composing)) { inReset(); return; }
    // Anything that ends a word (a space, a dot, a slash): start the box
    // again, so the keyboard only ever knows the word being typed and has
    // nothing earlier to go back and change.
    if (now.text && /[^\p{L}\p{N}\p{M}]$/u.test(now.text)) setTimeout(() => { if (!IN.composing && !IN.hold && IN.el.value === cur) inReset(); }, 0);
  }
  const FKEYS = { F1: "\x1bOP", F2: "\x1bOQ", F3: "\x1bOR", F4: "\x1bOS", F5: "\x1b[15~", F6: "\x1b[17~", F7: "\x1b[18~", F8: "\x1b[19~", F9: "\x1b[20~", F10: "\x1b[21~", F11: "\x1b[23~", F12: "\x1b[24~" };
  // to: typing in this box goes there (screen.js) instead of to the terminal.
  function inSetup(el, to) {
    if (!to) { IN.el = el; inReset(); }
    el.addEventListener("input", inChanged);
    el.addEventListener("compositionstart", () => { IN.composing = true; });
    el.addEventListener("compositionend", () => {
      IN.composing = false;
      // The word is finished: if it ended with a space or a symbol, forget it.
      const cur = el.value;
      setTimeout(() => { if (!IN.composing && !IN.hold && el.value === cur && /[^\p{L}\p{N}\p{M}\n]$/u.test(cur.replace(/\n+$/, ""))) inReset(); }, 0);
    });
    el.addEventListener("beforeinput", (e) => {
      if (e.inputType === "insertLineBreak" || e.inputType === "insertParagraph") { e.preventDefault(); inKey("\r"); }
    });
    // A real keyboard (or a soft one that sends keys): the same keys a terminal knows.
    el.addEventListener("keydown", (e) => {
      if (e.isComposing || e.keyCode === 229) return;
      const k = e.key;
      inLog("key", k.length === 1 ? inMask(k) : k);
      let seq = null;
      if (k === "Enter") seq = e.altKey ? "\x1b\r" : "\r";
      else if (k === "Tab") seq = e.shiftKey ? "\x1b[Z" : "\t";
      else if (k === "Escape") seq = "\x1b";
      else if (k === "ArrowUp" || k === "ArrowDown" || k === "ArrowLeft" || k === "ArrowRight") seq = keySeq(k.slice(5).toLowerCase());
      else if (k === "Home" || k === "End") seq = keySeq(k.toLowerCase());
      else if (k === "PageUp") seq = keySeq("pgup");
      else if (k === "PageDown") seq = keySeq("pgdn");
      else if (k === "Delete") seq = "\x1b[3~";
      else if (k === "Backspace" && (e.ctrlKey || e.altKey)) seq = e.ctrlKey ? "\x17" : "\x1b\x7f"; // a word back, as in a desktop terminal
      else if (FKEYS[k] && !e.ctrlKey && !e.altKey && !e.metaKey) seq = FKEYS[k];
      else if (e.ctrlKey && !e.altKey && !e.metaKey && k.length === 1) {
        if (e.shiftKey && (k === "V" || k === "v")) { e.preventDefault(); pasteClip(ACTIVE()); return; }
        if (e.shiftKey && (k === "C" || k === "c")) { e.preventDefault(); copySel(ACTIVE()); return; }
        const u = k.toUpperCase().charCodeAt(0);
        if (u >= 64 && u <= 95) seq = String.fromCharCode(u - 64); else if (k === " ") seq = "\x00";
      } else if (e.altKey && !e.ctrlKey && k.length === 1) seq = "\x1b" + k;
      if (k === "Backspace") IN.bs = Date.now(); // a real Backspace: the box changes next
      if (seq == null) return; // letters and Backspace change the box; inChanged sends them
      e.preventDefault();
      inKey(seq);
    });
    el.addEventListener("paste", (e) => {
      const txt = e.clipboardData && e.clipboardData.getData("text");
      if (!txt) return;
      e.preventDefault();
      if (IN.hold) inFlush();
      IN.last = "";
      const t = inTo();
      if (t) t.x.paste(txt);
      inReset();
    });
    if (!IN.watching) { IN.watching = true; document.addEventListener("selectionchange", inCaret); }
    // Just after the box gets the keyboard the browser may still place the caret itself: not a gesture.
    el.addEventListener("focus", () => { if (IN.hold && IN.el !== el) { clearTimeout(IN.hold); IN.hold = null; } IN.el = el; IN.to = to || null; nativeKbd(K.smart ? 2 : 1); IN.last = ""; IN.mid = false; inReset(); IN.quiet = Date.now() + 250; });
    el.addEventListener("blur", () => nativeKbd(0));
  }

  function focusTerm(sid) {
    ACTIVE_ID = sid;
    layout();
    const t = ACTIVE();
    if (t && !touch()) setTimeout(() => t.x.focus(), 20);
  }
  function dropTerm(sid) {
    const i = TERMS.findIndex((x) => x.sid === sid);
    if (i < 0) return;
    const t = TERMS[i];
    t.closing = true;
    clearTimeout(t._retry);
    try { t.ws && t.ws.close(); } catch { /* gone */ }
    try { t.x.dispose(); } catch { /* gone */ }
    t.el.remove();
    TERMS.splice(i, 1);
    K.bset.delete(sid);
    if (ACTIVE_ID === sid) ACTIVE_ID = TERMS.length ? TERMS[Math.max(0, i - 1)].sid : null;
    if (!TERMS.length) hideTerm(); else layout();
  }
  function closeAllTerms() {
    for (const t of TERMS.slice()) dropTerm(t.sid);
    hideTerm();
  }
  async function closeTerm(t) {
    if (!t.ended) {
      const what = t.tmux ? "This session runs in tmux on the server. Keep it running to come back to it later (the server's page lists it), or end it: whatever runs in it stops." : "End this terminal? Anything running in it stops.";
      const v = await modal(t.title, [h("p", { class: "set-note", text: what })], t.tmux
        ? [{ text: "Cancel", value: null }, { text: "Keep running", value: "end" }, { text: "End session", value: "kill", cls: "btn-danger" }]
        : [{ text: "Cancel", value: null }, { text: "Hide", value: "hide" }, { text: "End", value: "end", cls: "btn-danger" }]);
      if (!v) return;
      if (v === "hide") { hideTerm(); return; }
      if (v === "kill") {
        try {
          const r = await api("/api/x/term/close", { sid: t.sid, end: true });
          toast(r.not_ended ? "Tab closed. The session on the server couldn't be ended: " + r.not_ended : "Session ended", r.not_ended ? { red: true, ms: 7000 } : {});
        } catch (e) { oops(e); }
        dropTerm(t.sid);
        if (SV.tab === "sessions") loadSessions();
        return;
      }
    }
    try { await api("/api/x/term/close", { sid: t.sid }); } catch { /* already gone */ }
    dropTerm(t.sid);
    if (SV.tab === "sessions") loadSessions();
  }

  // End a tmux session on the server (from its page: it may have no tab here).
  async function endTmux(it, name) {
    const ok = await modal("End " + name + "?", [h("p", { class: "set-note", text: "Whatever runs in this session on " + it.title + " stops." })],
      [{ text: "Cancel", value: false }, { text: "End session", value: true, cls: "btn-danger" }]);
    if (!ok) return;
    try {
      await api("/api/x/term/close", { end: true, id: it.id, tmux: name });
      for (const t of TERMS.filter((x) => x.item === it.id && x.tmux === name)) dropTerm(t.sid);
      toast("Session ended");
      const m = statusOf(it.id), stats = m && m.status && m.status.stats;
      if (stats && stats.tmux) stats.tmux = stats.tmux.filter((x) => x !== name);
      render();
    } catch (e) { oops(e); }
  }

  // ---------- terminal screen ----------
  function showTerm() {
    const w = $("term");
    if (!w.hidden) { layout(); return; }
    w.hidden = false;
    saveTabs();
    document.body.classList.add("term-open");
    document.documentElement.style.overflow = "hidden";
    if (!(history.state && history.state.term)) history.pushState({ term: 1 }, "");
    buildTerm();
    layout();
    fitViewport();
  }
  function hideTerm() {
    const w = $("term");
    if (w.hidden) return;
    w.hidden = true;
    saveTabs();
    document.body.classList.remove("term-open");
    document.documentElement.style.overflow = "";
    if (IN.el) IN.el.blur();
    nativeKbd(0);
    if (history.state && history.state.term) history.back();
    if (S.view === "servers") { if (SV.tab === "sessions") loadSessions(); else render(); }
  }
  window.addEventListener("popstate", () => {
    if ($("term").hidden || (history.state && history.state.term)) return;
    // Back with a dialog open closes the dialog, not the terminal under it.
    if (MODAL_CLOSE) { MODAL_CLOSE(); history.pushState({ term: true }, ""); backToTyping(ACTIVE()); return; }
    $("term").hidden = true; document.body.classList.remove("term-open"); document.documentElement.style.overflow = ""; render();
  });

  function buildTerm() {
    const w = $("term");
    if (w.firstChild) return;
    const top = h("div", { class: "term-top" },
      h("button", { type: "button", class: "icon-btn", "aria-label": "Back", onclick: hideTerm }, icon("back")),
      h("div", { class: "term-tabs", id: "term-tabs" }),
      h("button", { type: "button", class: "icon-btn term-new", "aria-label": "New terminal", onclick: newTermPick }, icon("plus")),
      h("button", { type: "button", class: "icon-btn", "aria-label": "More", id: "term-more", onclick: termMenu }, icon("more")));
    const search = h("div", { class: "term-search", id: "term-search", hidden: true },
      h("input", { class: "field", id: "term-q", placeholder: "Find in this terminal", autocapitalize: "off", autocorrect: "off", spellcheck: "false", enterkeyhint: "search",
        onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); find(e.shiftKey ? -1 : 1); } else if (e.key === "Escape") toggleSearch(false); } }),
      btn("Previous", () => find(-1)), btn("Next", () => find(1)),
      h("button", { type: "button", class: "icon-btn", "aria-label": "Close find", onclick: () => toggleSearch(false) }, icon("x")));
    const panes = h("div", { class: "term-panes", id: "term-panes" });
    const bc = h("div", { class: "term-bcast", id: "term-bcast", hidden: true });
    const keys = h("div", { class: "term-keys", id: "term-keys" });
    const compose = h("form", { class: "term-compose", id: "term-compose", hidden: true },
      h("textarea", { class: "field", id: "term-ctext", rows: 3, placeholder: "Write a long message here, then send it", enterkeyhint: "enter" }),
      h("div", { class: "btn-row" },
        btn("Send", () => composeSend(true), "btn-primary"), btn("Type without Enter", () => composeSend(false)), btn("Close", () => toggleCompose(false))));
    compose.addEventListener("submit", (e) => { e.preventDefault(); composeSend(true); });
    const box = h("textarea", { class: "term-in", id: "term-in", rows: 1, autocapitalize: "off", autocorrect: "off", spellcheck: "false", enterkeyhint: "enter", "aria-label": "Terminal typing" });
    inSetup(box);
    w.replaceChildren(top, search, bc, panes, compose, keys, box);
    renderKeys();
  }
  // A coloured bar on the tab of a server with its own colours (red: production).
  function tabTint(t) {
    const th = t.look && TERM_THEMES[t.look.theme];
    if (!th || !th.tint) return null;
    const e = h("i", { class: "term-tab-tint" });
    e.style.background = th.tint;
    return e;
  }
  // The open tabs, kept on this device so they come back after the page
  // reloads (Android restarting the app's view, a laptop browser refresh).
  const TABS_KEY = "onism.term.tabs";
  function saveTabs() {
    try {
      const list = TERMS.filter((t) => !t.ended && !t.closing).map((t) => ({ sid: t.sid, item: t.item, tmux: t.tmux || "" }));
      if (!list.length) lsDel(TABS_KEY);
      else lsSet(TABS_KEY, JSON.stringify({ list, active: ACTIVE_ID, shown: !$("term").hidden, at: Date.now() }));
    } catch { /* storage full or off */ }
  }
  let restored = false;
  async function restoreTabs() {
    if (restored) return;
    restored = true;
    let saved = null;
    try { saved = JSON.parse(lsGet(TABS_KEY) || "null"); } catch { /* bad */ }
    if (!saved || !Array.isArray(saved.list) || !saved.list.length || TERMS.length) return;
    if (Date.now() - (saved.at || 0) > 7 * 86400000) { lsDel(TABS_KEY); return; }
    let live = [];
    try { live = (await api("/api/x/term/list")).sessions || []; } catch { return; }
    await loadXterm();
    if (!SV.loaded) await loadData().catch(() => {});
    let active = null;
    for (const s of saved.list.slice(0, 12)) {
      const l = live.find((x) => x.id === s.sid && !x.ended);
      let t = null;
      if (l) t = TERMS.find((x) => x.sid === l.id) || addTerm({ sid: l.id, title: l.title, kind: l.kind, tmux: l.tmux, item: l.item });
      else if (s.tmux && s.item && itemOf(s.item)) {
        // ONISM itself restarted: the tmux session still runs on the server.
        const sz = guessSize();
        try {
          const r = await api("/api/x/term/open", { id: s.item, kind: "attach", name: s.tmux, cols: sz.cols, rows: sz.rows });
          t = addTerm({ sid: r.sid, title: r.title, kind: r.kind, tmux: r.tmux, item: s.item, ticket: r.ticket });
        } catch { /* the server is away: Sessions still lists it once it's back */ }
      }
      if (t && s.sid === saved.active) active = t;
    }
    if (!TERMS.length) { saveTabs(); return; }
    focusTerm((active || TERMS[0]).sid);
    if (saved.shown) showTerm();
    saveTabs();
  }
  function renderTabs() {
    saveTabs();
    const box = $("term-tabs");
    if (!box) return;
    box.replaceChildren(...TERMS.map((t) => h("button", { type: "button", class: "term-tab" + (t.sid === ACTIVE_ID ? " on" : "") + (t.ended ? " ended" : ""), onclick: () => focusTerm(t.sid) },
      h("span", { class: "sdot " + (t.ended ? "" : t.ws ? "up" : "warn") }),
      tabTint(t),
      h("span", { class: "term-tab-t", text: t.title + (t.kind === "shell" ? " · shell" : t.kind === "cmd" ? "" : TERMS.filter((x) => x.title === t.title).length > 1 && t.tmux ? " · " + t.tmux.replace(/^(onism|claude)-/, "") : "") }),
      K.bcast && K.bset.has(t.sid) ? icon("cast", "term-x-btn") : null,
      h("span", { class: "term-x-btn", role: "button", "aria-label": "Close", onclick: (e) => { e.stopPropagation(); closeTerm(t); } }, icon("x")))));
    const on = box.querySelector(".term-tab.on");
    if (on && on.scrollIntoView) on.scrollIntoView({ block: "nearest", inline: "nearest" });
    const bc = $("term-bcast");
    if (bc) {
      bc.hidden = !K.bcast;
      bc.replaceChildren(icon("cast"), h("span", { text: "Typing goes to " + (TERMS.filter((t) => K.bset.has(t.sid) || t.sid === ACTIVE_ID).length) + " terminals" }),
        btn("Stop", () => { K.bcast = false; renderTabs(); }));
    }
  }
  function layout() {
    const box = $("term-panes");
    if (!box) return;
    const a = ACTIVE();
    const wide = window.innerWidth >= 900;
    let show2 = [];
    if (a) show2.push(a);
    if (K.split && wide && TERMS.length > 1) {
      const other = TERMS.find((t) => t !== a && t.sid === K.splitWith) || TERMS.find((t) => t !== a);
      if (other) { show2.push(other); K.splitWith = other.sid; }
    }
    box.classList.toggle("split", show2.length > 1);
    for (const t of TERMS) { if (!show2.includes(t) && t.el.parentNode) t.el.remove(); }
    for (const t of show2) { if (t.el.parentNode !== box) box.append(t.el); t.el.classList.toggle("active", t === a); }
    renderTabs();
    for (const t of show2) fitTerm(t);
  }
  async function newTermPick() {
    const a = ACTIVE();
    const id = await pick("New terminal on…", a ? "Or a second one on the same server." : null);
    if (id) terminal(id, "tmux", { name: (itemOf(id) || {}).title + "-" + (TERMS.filter((t) => t.item === id).length + 1) }).catch(oops);
  }
  async function termMenu() {
    const t = ACTIVE();
    const act = await modal("Terminal", [
      h("div", { class: "srv-inline" }, h("span", { class: "label", text: "Text size " + K.fs }), btn("Smaller", () => fontBy(-1)), btn("Larger", () => fontBy(1))),
    ], [
      { ico: "sliders", text: "Look", note: t ? TERM_THEMES[(t.look || {}).theme || "onism"].name + " · " + TERM_FONTS[(t.look || {}).font || "system"].name : "", value: "look" },
      { ico: "search", text: "Find", value: "find" },
      { ico: "copy", text: "Copy selection", value: "copy" },
      { ico: "paste", text: "Paste", value: "paste" },
      { ico: "edit", text: "Write a long message", value: "compose" },
      { ico: "key", text: "Type a saved password", value: "pass" },
      { ico: "code", text: "Snippets", value: "snip" },
      touch() ? { ico: "keyboard", text: "Keyboard", note: K.smart ? "Suggestions" : "Plain keys", value: "kbd" } : null,
      touch() ? { ico: "keyboard", text: "Keyboard report", note: "If typing comes out wrong", value: "kbdlog" } : null,
      { ico: "keyboard", text: "Instant typing", note: { auto: "When the connection is slow", on: "Always", off: "Off" }[predMode], value: "predict" },
      { ico: "keyboard", text: K.keys ? "Hide the key row" : "Show the key row", value: "keys" },
      TERMS.length > 1 ? { ico: "cast", text: K.bcast ? "Stop typing to all" : "Type to several terminals…", value: "bcast" } : null,
      TERMS.length > 1 && window.innerWidth >= 900 ? { ico: "split", text: K.split ? "One pane" : "Split view", value: "split" } : null,
      t && t.item ? { ico: "folder", text: "Files on this server", value: "files" } : null,
      t ? { ico: "refresh", text: "Reconnect", value: "reconnect" } : null,
      t ? { ico: "power", text: "End session", note: t.tmux ? "Or keep it running" : "", value: "endsess" } : null,
    ].filter(Boolean), { menu: true });
    if (!act) return;
    if (act === "look") { if (IN.el) IN.el.blur(); await termLook(t && t.item); backToTyping(ACTIVE()); }
    else if (act === "find") toggleSearch(true);
    else if (act === "copy") copySel(t);
    else if (act === "paste") pasteClip(t);
    else if (act === "compose") toggleCompose(true);
    else if (act === "pass") typePassword();
    else if (act === "snip") typeSnippet();
    else if (act === "kbd") {
      K.smart = !K.smart; lsSet(KBD_KEY, K.smart ? "1" : "0");
      for (const x of TERMS) x.x.options.cursorInactiveStyle = K.smart ? "block" : "outline";
      if (IN.el) IN.el.blur();
      toast(K.smart ? "Your normal keyboard, with suggestions" : "Plain keys: no suggestions, nothing rewritten");
    }
    else if (act === "kbdlog") kbdReport();
    else if (act === "predict") {
      const ms = t && t.pd && t.pd.srtt ? Math.round(t.pd.srtt) : 0;
      const v = await modal("Instant typing", [
        h("p", { class: "muted", text: "On a slow connection, what you type shows at once (faintly underlined) and the server's reply confirms it. Passwords are never shown." + (ms ? " This terminal answers in about " + ms + " ms." : "") }),
      ], [
        { text: "When the connection is slow", note: predMode === "auto" ? "Chosen" : "", value: "auto" },
        { text: "Always", note: predMode === "on" ? "Chosen" : "", value: "on" },
        { text: "Off", note: predMode === "off" ? "Chosen" : "", value: "off" },
      ], { menu: true });
      if (v) { predMode = v; lsSet(PRED_KEY, v); for (const x of TERMS) predReset(x); }
      backToTyping(ACTIVE());
    }
    else if (act === "endsess" && t) closeTerm(t);
    else if (act === "keys") { K.keys = !K.keys; lsSet(KEYS_KEY, K.keys ? "1" : "0"); renderKeys(); layout(); }
    else if (act === "bcast") pickBroadcast();
    else if (act === "split") { K.split = !K.split; layout(); }
    else if (act === "files") { const id = t.item; hideTerm(); SV.files.path = ""; openHost(id, "files"); }
    else if (act === "reconnect" && t) { t.ended = false; t.tries = 0; connect(t); } // connect closes the old socket
  }
  // What the keyboard did with the last things typed (letters and digits
  // hidden), to copy and send when typing comes out wrong.
  async function kbdReport() {
    const text = "ONISM " + ((S.state || {}).version || "") + " keyboard report · " + (K.smart ? "suggestions" : "plain keys") + "\n" + navigator.userAgent + "\n\n" + (IN.log.join("\n") || "Nothing typed yet. Type what goes wrong, then open this again.");
    const v = await modal("Keyboard report", [
      h("p", { class: "set-note", text: "Type what comes out wrong in the terminal, then open this and copy it. Letters, digits and most symbols are hidden (a, A, 0, #), so what you typed cannot be read from it." }),
      h("pre", { class: "kbd-log", text }),
    ], [{ text: "Close", value: null }, { text: "Copy", value: "copy", cls: "btn-primary" }]);
    if (v === "copy") copyText(text, "Keyboard report");
    backToTyping(ACTIVE());
  }
  // The key button: types a saved password at a prompt (sudo, a database,
  // ssh to another machine). It goes straight to the server, never on screen.
  const secretOf = (it) => { const f = (it.fields || []).find((x) => x.secret && !/^(totp|otp|private_key|vnc_pass)$/i.test(x.k)); return f ? f.k : ""; };
  async function typePassword(to) {
    const t = to || ACTIVE();
    if (!t) return;
    let logins = [];
    try { logins = (await api("/api/items?type=login")).items || []; } catch (e) { oops(e); return; }
    const rows = [], srv = itemOf(t.item);
    if (srv && secretOf(srv)) rows.push({ id: srv.id, title: srv.title, sub: "This server's password", ico: "server", f: secretOf(srv) });
    for (const it of logins) if (secretOf(it)) rows.push({ id: it.id, title: it.title, sub: fv(it, "user") || fv(it, "url"), f: secretOf(it) });
    if (!rows.length) { toast("No saved passwords yet"); return; }
    const id = await pickList("Type a password", "It is typed where the cursor is, without Enter. It isn't shown or copied.", rows, { search: rows.length > 6 });
    const row = rows.find((r) => r.id === id);
    if (!row) { backToTyping(t); return; }
    try {
      const r = await api("/api/reveal", { id: row.id, field: row.f });
      typeInto(t, r.value || "");
      toast("Password typed. Press Enter to send it.");
    } catch (e) { oops(e); }
    backToTyping(t);
  }
  // A snippet may have parts to fill in each time: "ssh {{user}}@{{host}}".
  const PART_RE = /\{\{\s*([A-Za-z][\w -]{0,30}?)\s*\}\}/g;
  async function fillSnippet(cmd) {
    const names = [...new Set([...cmd.matchAll(PART_RE)].map((m) => m[1]))];
    if (!names.length) return cmd;
    const inputs = names.map((n) => h("input", { class: "field", placeholder: n, "aria-label": n, autocapitalize: "off", autocorrect: "off", spellcheck: "false" }));
    const ok = await modal("Fill in", [h("p", { class: "set-note mono", text: cmd }), ...inputs],
      [{ text: "Cancel", value: false }, { text: "Use it", cls: "btn-primary", submit: true, value: () => true }], { focus: true });
    if (!ok) return null;
    // A part left empty stays as written: {{end}} in a docker or Ansible template isn't ours.
    return cmd.replace(PART_RE, (all, n) => inputs[names.indexOf(n)].value || all);
  }
  async function typeSnippet() {
    const t = ACTIVE();
    if (!t) return;
    if (!SNIP) await loadSnippets();
    const rows = (SNIP || []).map((x) => ({ id: x.id, title: x.title, sub: fv(x, "command"), ico: "code", mono: true }));
    rows.push({ id: "+new", title: "New snippet", sub: "Save a command you use often", ico: "plus" });
    const id = await pickList("Snippets", rows.length > 1 ? "Typed where the cursor is. Press Enter to run it." : "No snippets yet.", rows, { search: rows.length > 7 });
    if (id === "+new") { await newSnippet(); backToTyping(t); return; }
    const sn = (SNIP || []).find((x) => x.id === id);
    if (sn) { const cmd = await fillSnippet(fv(sn, "command")); if (cmd != null) typeInto(t, cmd); }
    backToTyping(t);
  }
  async function pickBroadcast() {
    if (K.bcast) { K.bcast = false; renderTabs(); return; }
    const sel = new Set(TERMS.filter((t) => !t.ended).map((t) => t.sid));
    const chips = h("div", { class: "chips wrap" }, TERMS.filter((t) => !t.ended).map((t) => {
      const c = h("button", { type: "button", class: "chip", "aria-pressed": "true", text: t.title });
      c.onclick = () => { if (sel.has(t.sid)) sel.delete(t.sid); else sel.add(t.sid); c.setAttribute("aria-pressed", String(sel.has(t.sid))); };
      return c;
    }));
    const ok = await modal("Broadcast typing", [h("p", { class: "set-note", text: "What you type goes to every terminal picked here, at once." }), chips], [{ text: "Cancel", value: false }, { text: "Start", value: true, cls: "btn-primary" }]);
    if (!ok || sel.size < 2) return;
    K.bset = sel; K.bcast = true; renderTabs();
  }
  function fontBy(d) {
    K.fs = Math.max(8, Math.min(28, K.fs + d));
    lsSet(FS_KEY, String(K.fs));
    for (const t of TERMS) { t.x.options.fontSize = K.fs; fitTerm(t); }
    const lab = document.querySelector("#srv-modal .srv-inline .label");
    if (lab) lab.textContent = "Text size " + K.fs;
  }
  // Two fingers on the terminal change the text size.
  function pinch(t) {
    let d0 = 0, fs0 = 0;
    const dist = (e) => Math.hypot(e.touches[0].clientX - e.touches[1].clientX, e.touches[0].clientY - e.touches[1].clientY);
    t.el.addEventListener("touchstart", (e) => { if (e.touches.length === 2) { d0 = dist(e); fs0 = K.fs; } }, { passive: true });
    t.el.addEventListener("touchmove", (e) => {
      if (e.touches.length !== 2 || !d0) return;
      const want = Math.round(fs0 * dist(e) / d0);
      if (want !== K.fs) fontBy(want - K.fs);
    }, { passive: true });
    t.el.addEventListener("touchend", () => { d0 = 0; }, { passive: true });
  }
  // One finger up or down scrolls, and keeps going a little when let go.
  // A plain shell: the terminal's own history (this xterm version does not
  // scroll by touch itself). A program that asked for the mouse (tmux, vim,
  // Claude Code): mouse-wheel turns, so tmux scrolls its history. Another
  // full-screen program (less, man): arrow keys.
  function swipeScroll(t) {
    let y0 = null, acc = 0, at = { x: 0, y: 0 }, v = 0, tPrev = 0, raf = 0;
    const lineH = () => Math.max(8, t.el.getBoundingClientRect().height / t.x.rows);
    function turn(n) { // n lines: more than 0 is back, towards older lines
      if (!n) return;
      const mouse = t.x.modes.mouseTrackingMode !== "none";
      if (!mouse && t.x.buffer.active.type !== "alternate") { t.x.scrollLines(-n); return; }
      if (!t.ws || t.ws.readyState !== 1 || t.ended) return;
      let one;
      if (mouse) {
        const box = t.el.getBoundingClientRect(), cw = Math.max(4, box.width / t.x.cols);
        const col = Math.min(t.x.cols, Math.max(1, Math.floor((at.x - box.left) / cw) + 1));
        const row = Math.min(t.x.rows, Math.max(1, Math.floor((at.y - box.top) / lineH()) + 1));
        one = "\x1b[<" + (n > 0 ? 64 : 65) + ";" + col + ";" + row + "M";
      } else {
        one = (t.x.modes.applicationCursorKeysMode ? "\x1bO" : "\x1b[") + (n > 0 ? "A" : "B");
      }
      deliver(t, enc.encode(one.repeat(Math.min(Math.abs(n), 12)))); // this terminal only, never broadcast
    }
    function move(dy) {
      acc += dy;
      const lh = lineH(), n = Math.trunc(acc / lh);
      acc -= n * lh;
      turn(n);
    }
    const stop = () => { if (raf) cancelAnimationFrame(raf); raf = 0; };
    t.el.addEventListener("touchstart", (e) => {
      stop();
      y0 = e.touches.length === 1 ? e.touches[0].clientY : null; acc = 0; v = 0; tPrev = e.timeStamp;
    }, { passive: true, capture: true });
    t.el.addEventListener("touchmove", (e) => {
      if (y0 === null || e.touches.length !== 1) { y0 = null; return; }
      if (t.x.hasSelection()) return;
      e.preventDefault(); e.stopPropagation();
      const p = e.touches[0], dy = p.clientY - y0, dt = Math.max(1, e.timeStamp - tPrev);
      at = { x: p.clientX, y: p.clientY }; y0 = p.clientY; tPrev = e.timeStamp;
      v = 0.7 * (dy / dt) + 0.3 * v; // pixels per millisecond, smoothed
      move(dy);
    }, { passive: false, capture: true });
    t.el.addEventListener("touchend", (e) => {
      if (y0 === null) return;
      y0 = null;
      if (e.timeStamp - tPrev > 80 || Math.abs(v) < 0.35) return; // the finger stopped first: no glide
      let last = performance.now();
      const glide = (now) => {
        const dt = Math.min(40, now - last); last = now;
        move(v * dt);
        v *= Math.pow(0.996, dt);
        raf = Math.abs(v) > 0.03 && !$("term").hidden ? requestAnimationFrame(glide) : 0;
      };
      raf = requestAnimationFrame(glide);
    }, { passive: true, capture: true });
  }
  function copySel(t) {
    if (!t) return;
    const s = t.x.getSelection();
    if (!s) { toast("Select text first: press and hold, then drag"); return; }
    copyText(s, "Selection");
  }
  async function pasteClip(t) {
    if (!t) return;
    try {
      const s = await navigator.clipboard.readText();
      if (s) { t.x.paste(s); return; }
    } catch { /* not allowed */ }
    toggleCompose(true);
    toast("Paste into the box, then Send");
  }
  function toggleSearch(on) {
    const s = $("term-search");
    s.hidden = !on;
    if (on) setTimeout(() => $("term-q").focus(), 30); else { const t = ACTIVE(); if (t && t.search) t.search.clearDecorations && t.search.clearDecorations(); }
    layout();
    if (!on) backToTyping(ACTIVE()); // typing goes on where it was, not to the page
  }
  function find(dir) {
    const t = ACTIVE(), q = $("term-q").value;
    if (!t || !t.search || !q) return;
    const ok = dir < 0 ? t.search.findPrevious(q) : t.search.findNext(q);
    if (!ok) toast("Not found");
  }
  function toggleCompose(on) {
    $("term-compose").hidden = !on;
    if (on) setTimeout(() => $("term-ctext").focus(), 30); else backToTyping(ACTIVE());
    layout();
  }
  // Long text (a Claude prompt): sent as one paste, then Enter if asked.
  function composeSend(enter) {
    const t = ACTIVE(), ta = $("term-ctext");
    if (!t || !ta.value) return;
    if (IN.hold) inFlush();
    IN.last = "";
    t.x.paste(ta.value);
    inReset();
    if (enter) setTimeout(() => sendRaw(t, enc.encode("\r")), 60);
    ta.value = "";
    if (enter) toggleCompose(false);
  }

  // ---------- the key row above the keyboard ----------
  // [label or icon, what it sends or does, spoken name]. One row; it scrolls sideways.
  const KEYBAR = [
    ["#key", "pass", "Type a saved password"], ["#code", "snip", "Snippets"], ["#paste", "paste", "Paste"], ["#edit", "compose", "Write a long message"], ["#power", "endsess", "End this session"], null,
    ["esc", "\x1b"], ["tab", "\t"], ["ctrl", "ctrl"], ["←", "left", "Left"], ["↑", "up", "Up"], ["↓", "down", "Down"], ["→", "right", "Right"], ["alt", "alt"],
    ["shift+tab", "\x1b[Z"], ["⏎", "nl", "New line (Claude)"], ["^C", "\x03"], ["^D", "\x04"], ["^Z", "\x1a"], ["^R", "\x12"], ["^L", "\x0c"],
    ["|", "|"], ["~", "~"], ["/", "/"], ["-", "-"], ["_", "_"], ["home", "home"], ["end", "end"], ["pgup", "pgup"], ["pgdn", "pgdn"], ["^B", "\x02", "tmux prefix"],
  ];
  function arrow(dir) {
    const t = ACTIVE();
    const app = t && t.x.modes && t.x.modes.applicationCursorKeysMode;
    const ch = { up: "A", down: "B", right: "C", left: "D" }[dir];
    if (K.ctrl || K.alt) { const m = K.ctrl ? 5 : 3; K.ctrl = K.alt = false; renderKeys(); return "\x1b[1;" + m + ch; }
    return (app ? "\x1bO" : "\x1b[") + ch;
  }
  function keySeq(v) {
    switch (v) {
      case "up": case "down": case "left": case "right": return arrow(v);
      case "home": return "\x1b[H";
      case "end": return "\x1b[F";
      case "pgup": return "\x1b[5~";
      case "pgdn": return "\x1b[6~";
      case "nl": return "\x1b\r"; // Alt+Enter: a new line in Claude Code's prompt
      default: return v;
    }
  }
  function pressKey(v) {
    const t = ACTIVE();
    if (!t) return;
    if (v === "ctrl") { K.ctrl = !K.ctrl; renderKeys(); return; }
    if (v === "alt") { K.alt = !K.alt; renderKeys(); return; }
    if (v === "compose") { toggleCompose($("term-compose").hidden); return; }
    if (v === "pass") { typePassword(); return; }
    if (v === "snip") { typeSnippet(); return; }
    if (v === "paste") { pasteClip(t); return; }
    if (v === "endsess") { closeTerm(t); return; }
    if (IN.hold) inFlush(); // a Backspace still waiting goes first
    IN.last = ""; spaceGuardOff();
    buzz("tick");
    const s = keySeq(v);
    if (s.length === 1 && (K.ctrl || K.alt)) typed(t, s); else sendRaw(t, enc.encode(s));
    inReset(); // the keyboard's word in progress ends here
  }
  const REPEAT = ["up", "down", "left", "right"];
  function renderKeys() {
    const box = $("term-keys");
    if (!box) return;
    box.hidden = !K.keys;
    const left = box.scrollLeft;
    box.replaceChildren(...KEYBAR.map((k) => {
      if (!k) return h("span", { class: "tkey-sep", "aria-hidden": "true" });
      const [label, v, title] = k, ico = label[0] === "#";
      const b = h("button", { type: "button", class: "tkey" + (ico ? " ico-key" : "") + ((v === "ctrl" && K.ctrl) || (v === "alt" && K.alt) ? " on" : ""), title: title || null, "aria-label": title || label },
        ico ? icon(label.slice(1)) : label);
      // A tap presses the key; a drag scrolls the row. pointerdown is
      // cancelled so the keyboard stays up. Arrows repeat while held.
      let x0 = 0, live = false, held = false, rep = 0, rep2 = 0;
      const stop = () => { clearTimeout(rep); clearInterval(rep2); live = false; };
      b.addEventListener("pointerdown", (e) => {
        e.preventDefault();
        x0 = e.clientX; live = true; held = false;
        if (REPEAT.includes(v)) rep = setTimeout(() => { if (!live) return; held = true; pressKey(v); rep2 = setInterval(() => pressKey(v), 70); }, 380);
      });
      b.addEventListener("pointermove", (e) => { if (live && Math.abs(e.clientX - x0) > 8) stop(); });
      b.addEventListener("pointerup", () => { const tap = live && !held; stop(); if (tap) pressKey(v); });
      b.addEventListener("pointercancel", stop);
      b.addEventListener("pointerleave", stop);
      b.addEventListener("click", (e) => e.preventDefault());
      return b;
    }));
    box.scrollLeft = left;
  }
  // The soft keyboard shrinks the visible area: keep the terminal above it.
  function fitViewport() {
    const vv = window.visualViewport, w = $("term");
    if (!vv || w.hidden) return;
    w.style.height = vv.height + "px";
    w.style.top = vv.offsetTop + "px";
    // A phone on its side with the keyboard up leaves room for a line or
    // two: the tab bar goes until there's room again (the key row stays).
    w.classList.toggle("short", vv.height < 300);
    for (const t of TERMS) fitTerm(t);
  }
  if (window.visualViewport) { window.visualViewport.addEventListener("resize", fitViewport); window.visualViewport.addEventListener("scroll", fitViewport); }
  window.addEventListener("resize", () => { if (!$("term").hidden) layout(); });

  // Server names in Today's / item pages can open a server page.
  window.OnismServers = {
    load, wipe, modal,
    terminal: (id, kind, opt) => terminal(id, kind, opt).catch(oops),
    restore: () => restoreTabs().catch(() => {}),
    pickIcon,
    // For the screen viewer (screen.js).
    ssh, btn, busy, fv, itemOf, hasSecret, touch, oops, typePassword, copyText, sectionH,
    typeBox: inSetup,
    typeDone: () => { IN.to = null; IN.el = $("term-in"); inReset(); nativeKbd(0); },
    refresh: () => loadData().then(render),
    host: (id) => { SV.tab = "hosts"; openHost(id); if (!SV.loaded) loadData().then(render).catch(oops); },
    _state: () => ({ terms: TERMS.map((t) => ({ sid: t.sid, title: t.title, ws: !!t.ws, ended: t.ended, status: t.status, look: t.look, pred: t.pd ? { ms: Math.round(t.pd.srtt), slow: t.pd.slow, keys: t.pd.keys, why: t.pd.why, shown: t.pd.shown && !!t.pd.el && !t.pd.el.hidden } : null })), active: ACTIVE_ID, kbd: IN.log.slice(-40) }),
  };
})();

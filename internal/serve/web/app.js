// vault web UI. Vanilla JS, no dependencies. Talks only to the local
// `onism serve` API (see docs/SERVE_API.md). Server strings are inserted with
// textContent; the only innerHTML with server data is md(), which escapes
// every piece of text before adding its own tags.
(() => {
  "use strict";

  // ---------- token ----------
  const TOKEN_KEY = "vault.token";
  function store(fn) { try { return fn(); } catch { return null; } }

  // ---------- look: light/dark and accent (look.js applies it before first paint) ----------
  const { ACCENTS, loadLook, saveLook } = window.OnismLook;
  const RELEASES_URL = "https://github.com/iammhador/onism/releases/latest";
  const SOURCE_URL = "https://github.com/iammhador/onism";
  const R2_GUIDE_URL = SOURCE_URL + "/blob/master/docs/SYNC-CLOUDFLARE-R2.md";
  const R2_DASH_URL = "https://dash.cloudflare.com/?to=/:account/r2/overview";
  // Auto-focus only with a mouse or trackpad (no surprise keyboard on phones,
  // stylus screens included) and only when no sheet is open in front.
  const canAutoFocus = () => matchMedia("(hover: hover) and (pointer: fine)").matches && !document.body.classList.contains("sheet-open");
  let startView = null; // "#view=add" from an app shortcut
  let startItem = null; // "#item=<id>" from a reminder notification
  let startShare = null; // text shared into the app from another app
  let startType = null;  // "#type=note" from the widget
  let startCode = null;  // "#code=" from onism serve --open: good once, for a minute
  let prevToken = null;  // the token before a #token= link replaced it
  function takeToken() {
    const arg = (k) => { const x = location.hash.match(new RegExp("(?:^#|&)" + k + "=([^&]*)")); return x ? decodeURIComponent(x[1]) : null; };
    const v = arg("view"), m = arg("token"), sh = arg("share"), ty = arg("type"), it = arg("item"), code = arg("code");
    if (code && /^[0-9a-f]{32}$/.test(code)) startCode = code;
    if (v && /^\w+$/.test(v)) startView = v;
    if (it && /^[a-z0-9]{6,32}$/.test(it)) startItem = it; // a tapped reminder notification
    if (ty && /^[a-z]+$/.test(ty)) startType = ty;
    if (sh != null) { startShare = { text: sh, subject: arg("subject") || "" }; startView = "add"; }
    if (m) {
      // A link from anywhere can carry #token=…: keep the old one so a
      // wrong token can't lock this browser out (api() falls back on 401).
      const old = store(() => localStorage.getItem(TOKEN_KEY));
      if (old && old !== m) prevToken = old;
      store(() => localStorage.setItem(TOKEN_KEY, m));
    }
    if (m || code || v || sh != null || ty || it) history.replaceState(null, "", location.pathname + location.search);
    return !!(v || sh != null || ty || it);
  }
  takeToken();
  // Trades the one-time code for the token. A used or old code changes nothing.
  async function takeCode() {
    const code = startCode;
    startCode = null;
    if (!code) return;
    try {
      const r = await fetch("/signin", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code }) });
      const t = r.ok ? (await r.json()).token : "";
      if (t) store(() => localStorage.setItem(TOKEN_KEY, t));
    } catch { /* boot() shows what is wrong */ }
  }
  const token = () => store(() => localStorage.getItem(TOKEN_KEY)) || "";

  // ---------- tiny helpers ----------
  const $ = (id) => document.getElementById(id);
  const TYPES = ["note", "meeting", "login", "server", "env", "reminder", "link"];
  const SECRET_KEYS = new Set(["pass", "password", "passwd", "pw", "secret", "token", "key", "apikey", "api_key", "api-key", "pin", "otp", "totp", "value", "private_key"]);

  function h(tag, attrs, ...kids) {
    const e = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k === "class") e.className = v;
        else if (k === "text") e.textContent = v;
        else if (k.startsWith("on") && typeof v === "function") e.addEventListener(k.slice(2), v);
        else e.setAttribute(k, v === true ? "" : v);
      }
    }
    for (const kid of kids.flat()) {
      if (kid == null || kid === false) continue;
      e.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    }
    return e;
  }
  // Static icons (our own markup, never server data).
  const ICONS = {
    check: '<svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    edit: '<svg viewBox="0 0 24 24" class="ico"><path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16v4z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="M13.5 6.5l4 4" stroke="currentColor" stroke-width="1.8"/></svg>',
    plus: '<svg viewBox="0 0 24 24" class="ico"><path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
    pin: '<svg viewBox="0 0 24 24" class="ico"><path d="M9 4h6l-1 5 3 3v2H7v-2l3-3-1-5zM12 14v6" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"/></svg>',
    archive: '<svg viewBox="0 0 24 24" class="ico"><rect x="4" y="5" width="16" height="4" rx="1.2" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M5.5 9v9a1.5 1.5 0 0 0 1.5 1.5h10a1.5 1.5 0 0 0 1.5-1.5V9M10 13h4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
    share: '<svg viewBox="0 0 24 24" class="ico"><circle cx="6.5" cy="12" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8"/><circle cx="17.5" cy="6" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8"/><circle cx="17.5" cy="18" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M8.6 10.9l6.8-3.8M8.6 13.1l6.8 3.8" stroke="currentColor" stroke-width="1.8"/></svg>',
    send: '<svg viewBox="0 0 24 24"><path d="M12 19V5M6 11l6-6 6 6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    copy: '<svg viewBox="0 0 24 24" class="ico"><rect x="8.5" y="8.5" width="11" height="11" rx="3" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M15.5 5.5A2 2 0 0 0 13.5 4h-7A2.5 2.5 0 0 0 4 6.5v7a2 2 0 0 0 1.5 2" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
  };
  Object.assign(ICONS, {
    clip: '<svg viewBox="0 0 24 24" class="ico"><path d="M20 11.5l-7.8 7.8a5 5 0 0 1-7.1-7.1l8.5-8.5a3.3 3.3 0 0 1 4.7 4.7l-8.5 8.5a1.7 1.7 0 0 1-2.4-2.4l7.8-7.8" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    trash: '<svg viewBox="0 0 24 24" class="ico"><path d="M5 7h14M10 7V5h4v2M7 7l1 12.5h8L17 7M10.5 11v5M13.5 11v5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    download: '<svg viewBox="0 0 24 24" class="ico"><path d="M12 4v11M7 10.5l5 5 5-5M5 19.5h14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    back: '<svg viewBox="0 0 24 24" class="ico"><path d="M14.5 5.5L8 12l6.5 6.5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
    file: '<svg viewBox="0 0 24 24" class="ico"><path d="M7 3.5h7l4 4V20a.5.5 0 0 1-.5.5h-10A.5.5 0 0 1 7 20V3.5zM14 3.5V8h4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>',
    server: '<svg viewBox="0 0 24 24" class="ico"><rect x="4" y="4.5" width="16" height="6" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.8"/><rect x="4" y="13.5" width="16" height="6" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M7.5 7.5h.01M7.5 16.5h.01" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"/></svg>',
    chev: '<svg viewBox="0 0 24 24" class="ico"><path d="M9.5 5.5L16 12l-6.5 6.5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  });
  // Line icons, one stroke weight: item kinds, tools and the terminal's keys.
  const LI = (d) => '<svg viewBox="0 0 24 24" class="ico" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">' + d + "</svg>";
  Object.assign(ICONS, {
    note: LI('<path d="M7 3.5h7l4 4V19a1.5 1.5 0 0 1-1.5 1.5h-8A1.5 1.5 0 0 1 7 19V3.5zM14 3.5V8h4M10 12.5h5M10 16h5"/>'),
    reminder: LI('<path d="M6.5 16.5V11a5.5 5.5 0 0 1 11 0v5.5l1.5 2h-14l1.5-2zM10 20.5h4"/>'),
    meeting: LI('<rect x="3.5" y="7" width="11.5" height="10" rx="2.5"/><path d="M15 10.5l5.5-3v9l-5.5-3"/>'),
    key: LI('<circle cx="8.5" cy="14.5" r="3.8"/><path d="M11.3 11.7 19 4M15.5 7.5 18 10"/>'),
    link: LI('<path d="M10 14a4 4 0 0 0 5.7 0l3-3A4 4 0 0 0 13 5.3l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>'),
    env: LI('<path d="M9 4.5c-2 0-2.5 1-2.5 2.5v2.5c0 1.2-.8 2-2 2.5 1.2.5 2 1.3 2 2.5V17c0 1.5.5 2.5 2.5 2.5M15 4.5c2 0 2.5 1 2.5 2.5v2.5c0 1.2.8 2 2 2.5-1.2.5-2 1.3-2 2.5V17c0 1.5-.5 2.5-2.5 2.5"/>'),
    clock: LI('<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>'),
    code: LI('<path d="M8.5 7.5 4 12l4.5 4.5M15.5 7.5 20 12l-4.5 4.5M13.5 5.5l-3 13"/>'),
    terminal: LI('<rect x="3.5" y="5" width="17" height="14" rx="3"/><path d="M7.5 10l2.8 2.3-2.8 2.3M12.5 14.8h4"/>'),
    folder: LI('<path d="M3.5 8a2 2 0 0 1 2-2h3.6l2 2.2h7.4a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V8z"/>'),
    box: LI('<path d="M12 3.5l7.5 4.2v8.6L12 20.5l-7.5-4.2V7.7L12 3.5zM4.5 7.7 12 12l7.5-4.3M12 12v8.5"/>'),
    cog: LI('<circle cx="12" cy="12" r="3.2"/><path d="M12 3.5v2.4M12 18.1v2.4M3.5 12h2.4M18.1 12h2.4M6 6l1.7 1.7M16.3 16.3 18 18M18 6l-1.7 1.7M7.7 16.3 6 18"/>'),
    shield: LI('<path d="M12 3.5l7 2.6v5.4c0 4.3-2.9 7.4-7 9-4.1-1.6-7-4.7-7-9V6.1l7-2.6zM9 12l2.2 2.2 4-4.2"/>'),
    swap: LI('<path d="M4 8.5h13M14 5.5l3 3-3 3M20 15.5H7M10 12.5l-3 3 3 3"/>'),
    play: LI('<path d="M8 5.5v13l10.5-6.5L8 5.5z"/>'),
    pulse: LI('<path d="M3.5 12h4l2.5-6 4 12 2.5-6h4"/>'),
    spark: LI('<path d="M12 3.5v5M12 15.5v5M3.5 12h5M15.5 12h5M6 6l3.5 3.5M14.5 14.5 18 18M18 6l-3.5 3.5M9.5 14.5 6 18"/>'),
    paste: LI('<rect x="6" y="5" width="12" height="15.5" rx="2.5"/><path d="M9.5 5v-.5a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1V5M9.5 11h5M9.5 14.5h5"/>'),
    x: LI('<path d="M6.5 6.5l11 11M17.5 6.5l-11 11"/>'),
    more: '<svg viewBox="0 0 24 24" class="ico"><circle cx="5.5" cy="12" r="1.7" fill="currentColor"/><circle cx="12" cy="12" r="1.7" fill="currentColor"/><circle cx="18.5" cy="12" r="1.7" fill="currentColor"/></svg>',
    search: LI('<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4 4"/>'),
    globe: LI('<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17M12 3.5c2.6 2.8 2.6 14.2 0 17M12 3.5c-2.6 2.8-2.6 14.2 0 17"/>'),
    keyboard: LI('<rect x="3" y="6" width="18" height="12" rx="2.5"/><path d="M7 10h.01M10.3 10h.01M13.7 10h.01M17 10h.01M7.5 14h9"/>'),
    inbox: LI('<path d="M4 13.5 6.5 6h11L20 13.5V18a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 18v-4.5zM4 13.5h4.5l1 2.5h5l1-2.5H20"/>'),
    refresh: LI('<path d="M20 11a8 8 0 0 0-14.6-4.5M4 4v3h3M4 13a8 8 0 0 0 14.6 4.5M20 20v-3h-3"/>'),
    split: LI('<rect x="3.5" y="5" width="17" height="14" rx="3"/><path d="M12 5v14"/>'),
    cast: LI('<circle cx="12" cy="12" r="2"/><path d="M7.8 16.2a6 6 0 0 1 0-8.4M16.2 7.8a6 6 0 0 1 0 8.4M5 19a10 10 0 0 1 0-14M19 5a10 10 0 0 1 0 14"/>'),
    text: LI('<path d="M5 18 10 6l5 12M6.7 14h6.6M17 10v8M14.5 12.5h5"/>'),
  });
  Object.assign(ICONS, {
    bell: LI('<path d="M6.5 16.5V11a5.5 5.5 0 0 1 11 0v5.5l1.5 1.5H5z"/><path d="M10 20.5a2.2 2.2 0 0 0 4 0"/>'),
    gauge: LI('<path d="M4.5 17a8 8 0 1 1 15 0"/><path d="M12 13.5l3.6-4.2"/><circle cx="12" cy="14" r="1.2" fill="currentColor" stroke="none"/>'),
    sliders: LI('<path d="M5 7h8M17 7h2M5 12h2M11 12h8M5 17h9M18 17h1"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="16" cy="17" r="2"/>'),
    upload: LI('<path d="M12 15.5V5M7.5 9.2L12 4.8l4.5 4.4M5 15.5v2A1.5 1.5 0 0 0 6.5 19h11a1.5 1.5 0 0 0 1.5-1.5v-2"/>'),
    list: LI('<path d="M9 7h10M9 12h10M9 17h10"/><circle cx="5" cy="7" r="1" fill="currentColor" stroke="none"/><circle cx="5" cy="12" r="1" fill="currentColor" stroke="none"/><circle cx="5" cy="17" r="1" fill="currentColor" stroke="none"/>'),
    stop: LI('<rect x="6.5" y="6.5" width="11" height="11" rx="2.5"/>'),
    logs: LI('<path d="M6 4.5h9l3.5 3.5v10.5A1.5 1.5 0 0 1 17 20H6a1.5 1.5 0 0 1-1.5-1.5V6A1.5 1.5 0 0 1 6 4.5z"/><path d="M8.5 11h7M8.5 14.5h7M8.5 8h3"/>'),
    power: LI('<path d="M12 4v7"/><path d="M7.2 7.2a7 7 0 1 0 9.6 0"/>'),
    eye: LI('<path d="M2.8 12S6.2 6 12 6s9.2 6 9.2 6-3.4 6-9.2 6-9.2-6-9.2-6z"/><circle cx="12" cy="12" r="2.6"/>'),
  });
  // More pictures, for the icon you can give a server or any other item.
  for (const [k, d] of Object.entries({
    laptop: '<rect x="5" y="5.5" width="14" height="10" rx="1.8"/><path d="M3 18.5h18"/>',
    desktop: '<rect x="3.5" y="4.5" width="17" height="11.5" rx="2"/><path d="M9 20h6M12 16v4"/>',
    phone: '<rect x="7.5" y="3.5" width="9" height="17" rx="2.2"/><path d="M11 17.5h2"/>',
    cloud: '<path d="M7.5 18.5a4.5 4.5 0 0 1-.6-8.96 5.5 5.5 0 0 1 10.7 1.2A3.9 3.9 0 0 1 17 18.5H7.5z"/>',
    database: '<ellipse cx="12" cy="6.5" rx="7" ry="3"/><path d="M5 6.5v11c0 1.66 3.13 3 7 3s7-1.34 7-3v-11M5 12c0 1.66 3.13 3 7 3s7-1.34 7-3"/>',
    home: '<path d="M4 11l8-6.5 8 6.5M6 9.8V19.5h12V9.8M10 19.5v-5h4v5"/>',
    briefcase: '<rect x="3.5" y="7.5" width="17" height="12" rx="2.2"/><path d="M9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 13h17"/>',
    chip: '<rect x="7" y="7" width="10" height="10" rx="1.8"/><path d="M10 3.5V7M14 3.5V7M10 17v3.5M14 17v3.5M3.5 10H7M3.5 14H7M17 10h3.5M17 14h3.5"/>',
    wifi: '<path d="M4 10a12 12 0 0 1 16 0M7 13.5a7.5 7.5 0 0 1 10 0M10 17a3 3 0 0 1 4 0M12 19.8h.01"/>',
    cart: '<path d="M3.5 5h2.5l2 10h9.5l2-7H7"/><circle cx="9.5" cy="18.5" r="1.3"/><circle cx="16.5" cy="18.5" r="1.3"/>',
    bank: '<path d="M4 9.5 12 4.5l8 5M5.5 9.5v8M9.8 9.5v8M14.2 9.5v8M18.5 9.5v8M4 19.5h16"/>',
    mail: '<rect x="3.5" y="5.5" width="17" height="13" rx="2.2"/><path d="M4 7.5l8 6 8-6"/>',
    user: '<circle cx="12" cy="8.5" r="3.8"/><path d="M4.5 20a7.5 7.5 0 0 1 15 0"/>',
    users: '<circle cx="9" cy="9" r="3.3"/><path d="M2.8 19.5a6.2 6.2 0 0 1 12.4 0M15.5 5.9a3.3 3.3 0 0 1 0 6.2M17.5 14.2a6.2 6.2 0 0 1 3.7 5.3"/>',
    game: '<path d="M7 8h10a4 4 0 0 1 4 4v1.5a3.5 3.5 0 0 1-6.3 2.1L14 15h-4l-.7.6A3.5 3.5 0 0 1 3 13.5V12a4 4 0 0 1 4-4zM7.5 11v3M6 12.5h3M16 11.5h.01M18 13.5h.01"/>',
    heart: '<path d="M12 19.5s-7-4.3-7-9.4A3.9 3.9 0 0 1 12 8a3.9 3.9 0 0 1 7 2.1c0 5.1-7 9.4-7 9.4z"/>',
    star: '<path d="M12 4l2.4 5 5.4.7-4 3.8 1 5.4L12 16.3 7.2 18.9l1-5.4-4-3.8 5.4-.7L12 4z"/>',
    camera: '<path d="M4.5 8.5h3l1.5-2.5h6l1.5 2.5h3v10h-15v-10z"/><circle cx="12" cy="13.3" r="3"/>',
    music: '<path d="M9.5 17.5V6l9-2v11.5"/><circle cx="7.5" cy="17.5" r="2.2"/><circle cx="16.5" cy="15.5" r="2.2"/>',
    arrowup: '<path d="M12 19V5M6.5 10.5 12 5l5.5 5.5"/>',
    arrowdown: '<path d="M12 5v14M6.5 13.5 12 19l5.5-5.5"/>',
    image: '<rect x="3.5" y="5" width="17" height="14" rx="2.5"/><path d="M4 16l4.5-4.5 4 4 2.5-2.5 5 5M15.5 9.5h.01"/>',
  })) if (!ICONS[k]) ICONS[k] = LI(d);
  // What the icon picker offers, and the colours an icon can take.
  const ICON_CHOICES = ["server", "laptop", "desktop", "phone", "cloud", "database", "globe", "chip", "wifi", "box", "terminal", "code",
    "shield", "key", "home", "briefcase", "bank", "cart", "mail", "user", "users", "game", "camera", "music", "heart", "star", "folder", "note", "link", "clock"];
  const TINTS = { blue: "#2F7DF6", violet: "#8B6CFF", pink: "#E8559D", red: "#F0555F", orange: "#F5803A", amber: "#E5A823", green: "#2FB36D", teal: "#19A8A2" };
  function icon(name, cls) { const s = h("span", { class: cls || "", "aria-hidden": "true" }); s.innerHTML = ICONS[name]; return s; }

  const pad = (n) => String(n).padStart(2, "0");
  const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  const DAYS_LONG = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  const parseTime = (s) => { if (!s) return null; const d = new Date(s); return isNaN(d) ? null : d; };
  const hhmm = (d) => pad(d.getHours()) + ":" + pad(d.getMinutes()); // for <input> values only
  // Shown times are 12-hour: "3:05 PM".
  const h12 = (d) => d.getHours() % 12 || 12;
  const ampm = (d) => (d.getHours() < 12 ? "AM" : "PM");
  const hm12 = (d) => h12(d) + ":" + pad(d.getMinutes()) + " " + ampm(d);
  const dayStart = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  function dayLabel(d) {
    const diff = Math.round((dayStart(d) - dayStart(new Date())) / 864e5);
    if (diff === 0) return "Today";
    if (diff === 1) return "Tomorrow";
    if (diff === -1) return "Yesterday";
    if (diff > 1 && diff < 7) return DAYS[d.getDay()];
    return d.getDate() + " " + MONTHS[d.getMonth()];
  }
  function rel(iso) {
    const d = parseTime(iso);
    if (!d) return "";
    const s = Math.round((Date.now() - d.getTime()) / 1000);
    const a = Math.abs(s);
    let out;
    if (a < 45) return "now";
    if (a < 3600) out = Math.round(a / 60) + "m";
    else if (a < 86400) out = Math.round(a / 3600) + "h";
    else if (a < 86400 * 7) out = Math.round(a / 86400) + "d";
    else return d.getDate() + " " + MONTHS[d.getMonth()];
    return s >= 0 ? out + " ago" : "in " + out;
  }
  function dueShort(iso) {
    const d = parseTime(iso);
    if (!d) return "";
    const l = dayLabel(d);
    return (l === "Today" ? "" : l + " ") + hm12(d);
  }
  // H:MM AM with a two-dot colon (drawn, so it sits at the digits' middle).
  function timeNode(d) {
    const f = document.createDocumentFragment();
    if (!d) { f.append("--"); return f; }
    f.append(String(h12(d)), h("span", { class: "colon", "aria-hidden": "true" }, h("i"), h("i")), pad(d.getMinutes()),
      h("span", { class: "ampm", text: ampm(d) }));
    return f;
  }
  function lateLabel(d) {
    if (!d) return "Late";
    const m = Math.max(1, Math.round((Date.now() - d.getTime()) / 60000));
    return (m < 60 ? m + "M" : m < 1440 ? Math.round(m / 60) + "H" : Math.round(m / 1440) + "D") + " late";
  }
  function shortId(it) { return it.short || String(it.id || "").slice(0, 6); }

  // ---------- markdown (escape first) ----------
  function esc(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }
  const safeHref = (u) => /^(https?:\/\/|mailto:)/i.test(u);
  const INLINE = /(`+)([^`]+?)\1|\[([^\]\n]+)\]\(([^)\s]+)\)|\*\*([^*\n]+)\*\*|(https?:\/\/[^\s<>()"']*[^\s<>()"'.,;:!?])/g;
  function link(href, text) {
    return '<a href="' + esc(href) + '" target="_blank" rel="noopener noreferrer">' + esc(text) + "</a>";
  }
  function inline(s) {
    let out = "", last = 0;
    for (const m of s.matchAll(INLINE)) {
      out += esc(s.slice(last, m.index));
      if (m[2] != null) out += "<code>" + esc(m[2]) + "</code>";
      else if (m[3] != null) out += safeHref(m[4]) ? link(m[4], m[3]) : esc(m[3]);
      else if (m[5] != null) out += "<strong>" + esc(m[5]) + "</strong>";
      else out += link(m[6], m[6]);
      last = m.index + m[0].length;
    }
    return out + esc(s.slice(last));
  }
  // "12:47 AM · deployed staging": the whole time in one style, then the text.
  function liText(s) {
    const t = s.match(/^(\d{1,2}:\d{2}(?:\s?[AaPp][Mm])?)\s+(?:[·-]\s+)?(.*)$/);
    return t ? '<span class="t">' + esc(t[1].replace(/\s?([AaPp][Mm])$/, " $1").toUpperCase()) + "</span>" + inline(t[2]) : inline(s);
  }
  function md(src) {
    const lines = String(src || "").replace(/\r\n?/g, "\n").split("\n");
    const out = [];
    let list = null, para = [];
    const closeList = () => { if (list) { out.push("</" + list + ">"); list = null; } };
    const closePara = () => { if (para.length) { out.push("<p>" + para.map(inline).join("<br>") + "</p>"); para = []; } };
    const openList = (t) => { closePara(); if (list !== t) { closeList(); out.push("<" + t + ">"); list = t; } };
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      let m;
      if ((m = line.match(/^\s*(```|~~~)/))) {
        closePara(); closeList();
        const fence = m[1], code = [];
        for (i++; i < lines.length && !lines[i].trim().startsWith(fence); i++) code.push(lines[i]);
        out.push("<pre><code>" + esc(code.join("\n")) + "</code></pre>");
        continue;
      }
      if (!line.trim()) { closePara(); closeList(); continue; }
      if ((m = line.match(/^(#{1,6})\s+(.*)$/))) {
        closePara(); closeList();
        const n = m[1].length, tag = n <= 2 ? "h3" : n <= 4 ? "h4" : "h5";
        out.push("<" + tag + ' class="h' + n + '">' + inline(m[2]) + "</" + tag + ">");
        continue;
      }
      if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) { closePara(); closeList(); out.push("<hr>"); continue; }
      // Empty template bullets ("- ", "- [ ] ") are placeholders: don't draw them.
      if (/^\s*[-*+](\s+\[[ xX]\])?\s*$/.test(line)) continue;
      if ((m = line.match(/^\s*[-*+]\s+\[([ xX])\]\s*(.*)$/))) {
        openList("ul");
        const on = m[1] !== " ";
        out.push('<li class="task' + (on ? " done" : "") + '"><span class="box' + (on ? " on" : "") + '"></span>' + liText(m[2]) + "</li>");
        continue;
      }
      if ((m = line.match(/^\s*[-*+]\s+(.*)$/))) { openList("ul"); out.push("<li>" + liText(m[1]) + "</li>"); continue; }
      if ((m = line.match(/^\s*\d+[.)]\s+(.*)$/))) { openList("ol"); out.push("<li>" + liText(m[1]) + "</li>"); continue; }
      if ((m = line.match(/^>\s?(.*)$/))) { closePara(); closeList(); out.push("<blockquote>" + inline(m[1]) + "</blockquote>"); continue; }
      closeList();
      para.push(line.trim());
    }
    closePara(); closeList();
    return out.join("");
  }
  function mdNode(src, cls) { const d = h("div", { class: "md " + (cls || "") }); d.innerHTML = md(src); return d; }

  // ---------- API ----------
  class ApiError extends Error {
    constructor(status, data) {
      super((data && data.error) || (status ? "HTTP " + status : "Cannot reach onism serve"));
      this.status = status; this.code = (data && data.code) || ""; this.data = data || {};
    }
  }
  // Typing in a long edit is use: a light call at most once a minute keeps
  // the vault from locking under the person writing.
  let aliveAt = 0;
  function keepAlive() {
    if (Date.now() - aliveAt < 60000) return;
    aliveAt = Date.now();
    api("/api/touch", {}).catch(() => {});
  }
  // Reads made by a timer (not by a tap) are marked, so they don't keep
  // the vault from locking itself.
  let BG_UNTIL = 0;
  async function api(path, body) {
    const opts = { method: body === undefined ? "GET" : "POST", cache: "no-store", headers: { Authorization: "Bearer " + token() } };
    if (body === undefined && Date.now() < BG_UNTIL) opts.headers["X-Onism-Bg"] = "1";
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    let res;
    try { res = await fetch(path, opts); }
    catch { throw new ApiError(0, { error: "Cannot reach onism serve", code: "offline" }); }
    let data = {};
    try { data = await res.json(); } catch { /* empty body */ }
    if (res.ok) { prevToken = null; return data; }
    if (res.status === 401 && prevToken) {
      // The new token was wrong: go back to the one that worked.
      const p = prevToken; prevToken = null;
      store(() => localStorage.setItem(TOKEN_KEY, p));
      return api(path, body);
    }
    const err = new ApiError(res.status, data);
    if (res.status === 401) showGate("unauth");
    else if (res.status === 423) showLock();
    throw err;
  }
  function fail(e) {
    if (!e || e.status === 401 || e.status === 423) return;
    console.warn(e);
    const m = e.message || "Something went wrong";
    toast(m.charAt(0).toUpperCase() + m.slice(1), { red: true });
  }

  // On a wide screen an opened item sits beside the list (docked), and the
  // page behind it keeps scrolling; elsewhere it covers the page.
  const docked = () => matchMedia("(min-width: 1100px)").matches;
  function lockPage() { if (!docked()) document.documentElement.style.overflow = "hidden"; }

  // ---------- app state ----------
  const S = {
    state: null,        // /api/state
    ws: null,           // /api/workspaces
    view: "today",
    sheetId: null,      // open item id
    resume: null,       // {view, item} to restore after unlock
    timers: new Set(),  // reveal timers, cleared on lock/close
  };

  // ---------- toasts ----------
  function toast(msg, opt = {}) {
    const box = $("toasts");
    while (box.children.length >= 2) box.firstChild.remove();
    const t = h("div", { class: "toast", role: "status" },
      opt.red ? h("span", { class: "dot red sm" }) : null,
      h("span", { class: "msg", text: msg }));
    let gone = false;
    const kill = () => { if (gone) return; gone = true; t.classList.add("out"); setTimeout(() => t.remove(), 220); };
    if (opt.action) {
      t.append(h("button", { type: "button", text: opt.action, onclick: () => { kill(); opt.onAction(); } }));
    }
    box.append(t);
    setTimeout(kill, opt.ms || (opt.action ? 6000 : 3200));
  }

  // ---------- motion + haptics ----------
  // Small, mechanical moments (Nothing style), never in the way: all are
  // skipped when the system asks for reduced motion.
  const calm = () => window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches;
  const buzz = (kind) => { try { window.VaultNative && window.VaultNative.haptic && window.VaultNative.haptic(kind || "tick"); } catch { /* old app */ } };
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  // Unlocked: the ONISM title lights red and the lock screen steps away.
  async function bootOut() {
    if (calm()) return;
    $("lock").classList.add("opening");
    await wait(260);
    setTimeout(() => $("lock").classList.remove("opening"), 50);
  }
  // A red dot ring on the copy button that drains until the clipboard is cleared.
  function clipRing(btn, secs) {
    if (!btn || !secs) return;
    clearTimeout(btn._ring);
    btn.classList.add("ringing");
    btn.style.setProperty("--ring-s", secs + "s");
    btn.querySelector(".ring")?.remove();
    btn.append(h("span", { class: "ring", "aria-hidden": "true" }));
    btn._ring = setTimeout(() => { btn.classList.remove("ringing"); btn.querySelector(".ring")?.remove(); }, secs * 1000);
  }
  // A revealed secret resolves from dots to text, left to right.
  function resolveText(el, text) {
    if (calm() || text.length > 64) { el.textContent = text; return; }
    const n = text.length, steps = 8;
    let k = 0;
    const iv = setInterval(() => {
      k++;
      const upto = Math.ceil((n * k) / steps);
      el.textContent = text.slice(0, upto) + "•".repeat(Math.max(0, n - upto));
      if (k >= steps) clearInterval(iv);
    }, 28);
    el.textContent = "•".repeat(n);
  }
  // Empty lists: an icon tile, a line and, when useful, one action.
  function emptyState(text, action, onAction) {
    return h("div", { class: "empty-state" }, icon("inbox", "glyph"), h("p", { text }),
      action ? h("button", { type: "button", class: "btn btn-primary btn-sm", text: action, onclick: onAction }) : null);
  }

  // ---------- screens ----------
  function showOnly(which) {
    $("gate").hidden = which !== "gate";
    $("lock").hidden = which !== "lock";
    $("app").hidden = which !== "app";
    document.body.classList.toggle("no-tabs", which !== "app");
  }
  function showGate(kind) {
    wipe();
    const t = {
      unauth: ["No access", "This browser isn't signed in to ONISM yet. Open it once with this command, in a terminal on this computer:"],
      offline: ["Offline", "ONISM's web app isn't running. Start it:"],
    }[kind] || ["Error", "Something went wrong."];
    $("gate-label").textContent = t[0];
    $("gate-msg").textContent = t[1];
    $("gate-cmd").textContent = "onism serve --open";
    showOnly("gate");
  }
  function showLock() {
    if (!$("app").hidden || S.sheetId) S.resume = { view: S.view, item: S.sheetId, sub: S.sheetId === "settings" ? S.setView : "" };
    // Keep what was being typed in ADD (never a password) for after unlock.
    if (!$("app").hidden && S.view === "add") EZ.prefill = Object.assign(captureDraft(), EZ.prefill || {});
    // And an item's edit form (its text, not new secrets): reopened after unlock.
    if (S.edit && S.edit.dirty && S.sheetId === S.edit.id) S.editAfter = { id: S.edit.id, draft: S.edit.draft() };
    wipe();
    const init = !S.state || S.state.initialized !== false;
    $("lock-form").hidden = !init;
    $("lock-init").hidden = init;
    if (!init) renderSetup();
    $("lock-sub").textContent = "Encrypted · local · yours";
    $("lock-msg").textContent = "";
    showOnly("lock");
    lockDial(""); lockClock(new Date()); brandIcon();
    renderBioBtn();
    const manual = S.manualLock; S.manualLock = false;
    if (init && bioOn() && !manual) setTimeout(bioPrompt, 300);
    else if (init) setTimeout(() => $("lock-pass").focus(), 60);
  }
  // Drop anything decrypted from the DOM.
  function wipe() {
    for (const t of S.timers) clearTimeout(t), clearInterval(t);
    S.timers.clear();
    S.leaks = null; // leak-check results name logins
    closeSheet(true);
    for (const id of ["pin-list", "due-list", "meet-list", "log-list", "recent-list", "results", "cal-grid", "day-panel", "place-chips", "tag-chips", "filter-on", "today-stats", "renew-box"]) $(id).replaceChildren();
    LIB.items = []; CAL.days = {};
    if (window.OnismServers) window.OnismServers.wipe();
    S.places = null; S.facets = null;
    $("easy-form").replaceChildren();
    $("secret-input").value = "";
  }
  function enterApp() {
    showOnly("app");
    brandIcon();
    if (!calm()) { $("app").classList.add("boot"); setTimeout(() => $("app").classList.remove("boot"), 600); }
    renderTop();
    const r = S.resume; S.resume = null;
    const first = startView; startView = null;
    // A share or widget tap that arrived while locked wins over where you were.
    show(first === "renewals" ? "today" : first || (r ? r.view : S.view), true);
    if (first === "renewals" && window.OnismRenewals) window.OnismRenewals.open();
    if (startItem) { const id = startItem; startItem = null; openItem(id); }
    else if (!first && r && r.item) {
      // Reopen what was open before the lock: an item, or one of the other sheets.
      if (r.item === "settings") openSettings().then(() => { if (r.sub && S.sheetId === "settings") { S.setView = r.sub; renderSettings(); } });
      else if (r.item === "help") openHelp();
      else if (r.item.startsWith("place:")) openPlace(r.item.slice(6));
      else openItem(r.item);
    }
    loadWorkspaces();
    if ((S.state || {}).app) setTimeout(() => phoneRelease().catch(() => {}), 4000);
    if (!S.places) loadPlaces().then(() => refreshView()); // place colours
    if (window.OnismServers && window.OnismServers.restore) window.OnismServers.restore(); // terminals open before a reload
  }

  async function boot() {
    await takeCode();
    try {
      S.state = await api("/api/state");
    } catch (e) {
      if (e.code === "offline") showGate("offline");
      else if (e.status !== 401) showGate("error");
      return;
    }
    if (!S.state.initialized || S.state.locked) showLock();
    else enterApp();
  }
  async function refreshState() {
    try { S.state = await api("/api/state"); } catch { return; }
    if (S.state.locked || !S.state.initialized) { if ($("lock").hidden) showLock(); }
    else renderTop();
  }

  // lock form
  $("lock-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const inp = $("lock-pass"), btn = $("lock-btn");
    if (!inp.value) { shake(); return; }
    $("lock-msg").textContent = ""; inp.classList.remove("bad");
    btn.classList.add("busy"); btn.disabled = true; lockDial("busy");
    try {
      const typed = inp.value;
      S.state = await api("/api/unlock", { passphrase: typed });
      inp.value = "";
      $("lock-msg").textContent = "";
      buzz("confirm");
      await bootOut();
      enterApp();
      reportWebsiteFixes();
      offerBio(typed);
    } catch (e) {
      if (e.status === 401) return;
      $("lock-msg").textContent = e.code === "wrong_passphrase" ? "Wrong passphrase" : e.message;
      inp.select();
      shake();
      lockDial("bad");
      buzz("reject");
    } finally {
      btn.classList.remove("busy"); btn.disabled = false; $("lock-dial").classList.remove("busy");
    }
  });
  // ---------- fingerprint (Android app) ----------
  const NV = () => window.VaultNative;
  const bioOn = () => { try { return !!(NV() && NV().bioEnabled && NV().bioEnabled()); } catch (e) { return false; } };
  const bioCan = () => { try { return !!(NV() && NV().bioAvailable && NV().bioAvailable()); } catch (e) { return false; } };
  let bioBusy = false;
  function bioPrompt() {
    if (bioBusy || !bioOn() || document.hidden || $("lock").hidden) return;
    bioBusy = true;
    NV().bioUnlock();
  }
  window.vaultBio = async (kind, value) => {
    bioBusy = false;
    if (kind === "enabled") { toast("Fingerprint unlock is on"); if (S.sheetId === "settings") renderSettings(); return; }
    if (kind === "error") {
      if (value === "cancel") return;
      if (value === "changed" || value === "off") $("lock-msg").textContent = "Fingerprints changed on this phone. Type your passphrase, then turn fingerprint on again.";
      else $("lock-msg").textContent = "Fingerprint: " + value;
      renderBioBtn();
      return;
    }
    if (kind !== "pass") return;
    try {
      S.state = await api("/api/unlock", { passphrase: value });
      $("lock-msg").textContent = "";
      buzz("confirm");
      await bootOut();
      enterApp();
      reportWebsiteFixes();
    } catch (e) {
      if (e.code === "wrong_passphrase") {
        NV().bioDisable();
        $("lock-msg").textContent = "Your passphrase changed. Type the new one, then turn fingerprint on again.";
        renderBioBtn();
      } else fail(e);
    }
  };
  function renderBioBtn() {
    let b = $("bio-btn");
    if (!bioOn()) { if (b) b.remove(); return; }
    if (!b) {
      b = h("button", { type: "button", id: "bio-btn", class: "btn btn-ghost btn-block bio-btn", onclick: bioPrompt }, "Unlock with fingerprint");
      $("lock-fields").append(b);
    }
  }
  // After a typed unlock: offer fingerprint once (and again from Settings).
  function offerBio(pass) {
    if (!bioCan() || bioOn() || store(() => localStorage.getItem("vault.bioAsked"))) return;
    store(() => localStorage.setItem("vault.bioAsked", "1"));
    let p = pass;
    toast("Unlock with your fingerprint next time?", { ms: 9000, action: "Turn on", onAction: () => { if (p) NV().bioEnable(p); p = ""; } });
    setTimeout(() => { p = ""; }, 9500);
  }
  // Back to the lock screen: it may have been unlocked elsewhere meanwhile
  // (the phone's save screen, the laptop menu): then just open, else ask.
  document.addEventListener("visibilitychange", async () => {
    if (document.hidden || $("lock").hidden) return;
    try {
      const st = await api("/api/state");
      if (st.initialized && !st.locked && !$("lock").hidden) { S.state = st; enterApp(); return; }
    } catch { /* offline: ask as usual */ }
    setTimeout(bioPrompt, 150);
  });

  function shake() {
    const f = $("lock-form");
    f.classList.remove("shake"); void f.offsetWidth; f.classList.add("shake");
    $("lock-pass").classList.add("bad");
    if (!window.VaultNative && navigator.vibrate) navigator.vibrate(60); // the app buzzes natively
  }
  $("lock-pass").addEventListener("input", () => { $("lock-pass").classList.remove("bad"); lockDial(""); });

  // The dial around the logo: 48 marks, one lights for each character typed
  // (it goes round again after 48), red after a wrong passphrase, fast while
  // the passphrase is being checked.
  const DIAL_N = 48;
  function lockDial(state) {
    const g = $("lock-ticks"), dial = $("lock-dial");
    if (!g || !dial) return;
    if (!g.childNodes.length) {
      const NS = "http://www.w3.org/2000/svg";
      for (let i = 0; i < DIAL_N; i++) {
        const l = document.createElementNS(NS, "line");
        const a = (i / DIAL_N) * 2 * Math.PI - Math.PI / 2, big = i % 4 === 0;
        const r1 = big ? 84 : 87, r2 = 94;
        l.setAttribute("x1", (110 + r1 * Math.cos(a)).toFixed(2)); l.setAttribute("y1", (110 + r1 * Math.sin(a)).toFixed(2));
        l.setAttribute("x2", (110 + r2 * Math.cos(a)).toFixed(2)); l.setAttribute("y2", (110 + r2 * Math.sin(a)).toFixed(2));
        g.append(l);
      }
    }
    const n = $("lock-pass").value.length, lit = n === 0 ? 0 : ((n - 1) % DIAL_N) + 1;
    [...g.childNodes].forEach((l, i) => l.classList.toggle("on", i < lit));
    if (state !== undefined) { dial.classList.remove("bad", "busy"); if (state) dial.classList.add(state); }
  }
  function lockClock(n) {
    if ($("lock").hidden) return;
    const [t, ap] = hm12(n).split(" "), el = $("lock-clock");
    if (el.dataset.v === t + ap) return;
    el.dataset.v = t + ap;
    el.replaceChildren(t, h("small", { text: ap || "" }));
    $("lock-date").textContent = DAYS_LONG[n.getDay()] + " · " + n.getDate() + " " + MONTHS[n.getMonth()];
    const hr = n.getHours();
    $("lock-hello").textContent = hr < 5 ? "Good night" : hr < 12 ? "Good morning" : hr < 17 ? "Good afternoon" : hr < 22 ? "Good evening" : "Good night";
  }
  // ---------- sync details (Cloudflare R2): used when joining and in Settings ----------
  const formData = (f) => Object.fromEntries([...f.querySelectorAll("input[name]")].map((i) => [i.name, i.value]));
  const extLink = (text, url, cls) => h("a", { class: cls || null, href: url, target: "_blank", rel: "noopener noreferrer", text });
  // A password box with a Show button, for long things typed or pasted.
  function secretBox(attrs) {
    const box = h("input", Object.assign({ class: "field", type: "password", autocapitalize: "off", autocorrect: "off", spellcheck: "false", required: true }, attrs));
    const eye = h("button", { type: "button", class: "show-btn", text: "Show", "aria-label": "Show what is typed", "aria-pressed": "false" });
    eye.addEventListener("click", () => {
      const on = box.type === "password";
      box.type = on ? "text" : "password";
      eye.textContent = on ? "Hide" : "Show";
      eye.setAttribute("aria-pressed", String(on));
    });
    return h("div", { class: "show-wrap" }, box, eye);
  }
  // Numbered steps with each value's box in the step that finds it.
  // joining: the bucket exists and another device already syncs with it.
  function r2Steps(joining) {
    const field = (name, label) => h("input", { class: "field", name, type: "text", placeholder: label, "aria-label": label, autocomplete: "off", autocapitalize: "off", autocorrect: "off", spellcheck: "false", required: true });
    const account = field("account", "Account ID"), bucket = field("bucket", "Bucket name");
    const access = field("access_key", "Access Key ID"), secret = secretBox({ name: "secret_key", placeholder: "Secret Access Key", "aria-label": "Secret Access Key", autocomplete: "off" });
    // The S3 address of a bucket has its name on the end: fill both boxes.
    account.addEventListener("input", () => {
      const m = account.value.match(/r2\.cloudflarestorage\.com\/([a-z0-9-]+)/i);
      if (m && !bucket.value) bucket.value = m[1];
    });
    const b = (t) => h("b", { text: t });
    const step = (title, text, ...kids) => h("li", null, h("div", { class: "step-h", text: title }), h("p", null, ...text), ...kids);
    const steps = h("ol", { class: "steps" },
      joining
        ? step("Open Cloudflare", ["Use the account your other device syncs with, and go to ", b("R2"), " → ", b("Overview"), "."], extLink("Open Cloudflare", R2_DASH_URL, "btn btn-light btn-sm"))
        : step("Open Cloudflare", ["Make a free account, then go to ", b("Storage & databases"), " → ", b("R2"), " → ", b("Overview"), ". Cloudflare may ask for a payment card; the first 10 GB are free, far more than notes and passwords need."], extLink("Open Cloudflare", R2_DASH_URL, "btn btn-light btn-sm")),
      joining
        ? step("Bucket", ["The name of the bucket your other device uses. It's in the list on that page."], bucket)
        : step("Make a bucket", ["Press ", b("Create bucket"), " and give it a name, like ", h("b", { class: "nowrap", text: "my-onism" }), ". Use it for nothing else. Type the same name here."], bucket),
      step("Account ID", ["On the same page, under ", b("Account Details"), ". The address called S3 API works too: paste either one."], account),
      step("Make a token", [joining ? "Kept the two keys from your other device? Use them. If not: next to " : "Next to ", b("API Tokens"), " press ", b("Manage"), ", then ", b("Create Account API token"), ". Choose ", b("Object Read & Write"), " and ", b("Apply to specific buckets only"), " with your bucket, and create it. Copy the two keys it shows."], access, secret,
        h("p", { class: "step-note", text: "Cloudflare shows the secret only once. Lost it? Just make another token." })));
    const result = h("p", { class: "test-result", role: "status" });
    const say = (text, cls) => { result.textContent = text; result.className = "test-result" + (cls ? " " + cls : ""); };
    const test = h("button", { type: "button", class: "btn btn-ghost btn-block", text: "Test connection" });
    test.addEventListener("click", async () => {
      test.classList.add("busy"); test.disabled = true; say("Asking Cloudflare…");
      try {
        const r = await api("/api/setup/test", formData(test.closest("form")));
        if (joining) say(r.vault ? "It works, and your ONISM is there." : "The details are right, but there's no ONISM in this bucket yet. Connect sync on your other device first (Settings → Sync).", r.vault ? "ok" : "bad");
        else say(r.vault ? "It works. This bucket already has your items." : "It works. The bucket is empty and ready.", "ok");
      } catch (e) { say(sentence(e.message), "bad"); }
      finally { test.classList.remove("busy"); test.disabled = false; }
    });
    return [h("p", { class: "set-note" }, "Only encrypted data goes there: Cloudflare can't read it. ", extLink("Full guide", R2_GUIDE_URL), " if you get stuck."), steps, test, result];
  }
  const sentence = (m) => { m = String(m || "Something went wrong"); return m.charAt(0).toUpperCase() + m.slice(1) + (/[.!?)]$/.test(m) ? "" : "."); };

  // ---------- first run: start fresh, or join a vault from another device ----------
  function renderSetup(mode) {
    const box = $("lock-init");
    const back = h("button", { type: "button", class: "btn btn-ghost btn-sm sub-back", onclick: () => renderSetup("") }, icon("back"), "Back");
    const put = (...kids) => { box.replaceChildren(...kids); $("lock").scrollTop = 0; };
    const choice = (title, note, go, main) => h("button", { type: "button", class: "card start-card" + (main ? " main" : ""), onclick: go },
      h("span", { class: "start-text" }, h("span", { class: "set-big", text: title }), h("span", { class: "set-note", text: note })), icon("chev"));
    if (mode === "new") {
      put(back, h("h1", { class: "start-h", text: "Choose your passphrase" }), newVaultForm());
      return;
    }
    if (mode === "join") {
      put(back, h("h1", { class: "start-h", text: "Bring your ONISM here" }), joinForm());
      return;
    }
    if (mode === "welcome") {
      put(h("span", { class: "start-done" }, icon("check")),
        h("h1", { class: "start-h", text: "ONISM is ready" }),
        h("p", { class: "gate-msg", text: "Three good places to go next. All of them can wait." }),
        choice("Add your first item", "A note, a password, a reminder", () => { enterApp(); show("add"); }, true),
        choice("Sync your phone and computers", "Any time later: Settings → Sync", () => { enterApp(); openSettings("sync"); }),
        choice("See what it can do", "Help is always behind the ? button at the top", () => { enterApp(); openHelp(); }),
        h("button", { type: "button", class: "btn btn-ghost btn-block", text: "Skip", onclick: enterApp }));
      return;
    }
    put(h("img", { class: "brand-mark", src: "/icons/icon.svg", alt: "", width: "72", height: "72" }),
      h("h1", { class: "doto lock-title", text: "ONISM" }),
      h("p", { class: "gate-msg", text: "Your notes, passwords, reminders and servers in one place, encrypted on this device." }),
      choice("Start fresh", "New to ONISM? Begin here. No account needed.", () => renderSetup("new"), true),
      choice("I already use ONISM on another device", "Bring everything from there to this one.", () => renderSetup("join")),
      choice("I have a backup file", "It opens with the passphrase from when it was made.", restoreFirst),
      h("p", { class: "set-note", text: "Nothing leaves this device unless you connect sync yourself." }));
  }
  // A new device that starts from a backup file: then it only needs unlocking.
  async function restoreFirst() {
    const [f] = await pickFiles(false, ".gz,.tgz,application/gzip");
    if (!f) return;
    for (const b of $("lock-init").querySelectorAll("button")) b.disabled = true;
    try {
      await apiUpload("/api/backups/upload", f, "application/gzip");
      await refreshState();
      showLock();
      $("lock-sub").textContent = "Restored. Unlock with the passphrase from when the backup was made.";
    } catch (e) { fail(e); renderSetup(""); }
  }
  // Runs a setup form's request with the button busy and errors in msg.
  function onSetup(form, msg, run) {
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const btn = form.querySelector("button[type=submit]");
      msg.textContent = "";
      btn.classList.add("busy"); btn.disabled = true;
      try { await run(formData(form)); }
      catch (e) { msg.textContent = e.code === "wrong_passphrase" ? "Wrong passphrase. Use the one from your other device." : sentence(e.message); }
      finally { btn.classList.remove("busy"); btn.disabled = false; }
    });
    return form;
  }
  function newVaultForm() {
    const msg = h("p", { class: "lock-msg", role: "alert" });
    const words = h("p", { class: "words", "aria-live": "polite", text: "…" });
    const suggest = () => api("/api/setup/words", {}).then((r) => { words.replaceChildren(...r.passphrase.split(" ").map((w) => h("span", { text: w })).flatMap((x, i) => i ? [" ", x] : [x])); }).catch(() => { words.textContent = "Think of six random words"; });
    suggest();
    const p1 = secretBox({ name: "passphrase", placeholder: "Passphrase", "aria-label": "Passphrase", autocomplete: "new-password" });
    const p2 = secretBox({ name: "repeat", placeholder: "Type it again", "aria-label": "Type the passphrase again", autocomplete: "new-password" });
    const i1 = p1.firstChild, i2 = p2.firstChild;
    const hint = h("p", { class: "set-note", text: "At least 12 characters." });
    const check = () => {
      const n = [...i1.value].length;
      msg.textContent = "";
      hint.textContent = n < 12 ? "At least 12 characters" + (n ? " (" + n + " so far)." : ".") : !i2.value ? "Good. Now type it again." : i1.value === i2.value ? "Both are the same." : "Not the same yet.";
    };
    i1.addEventListener("input", check); i2.addEventListener("input", check);
    const wrote = h("input", { type: "checkbox", required: true });
    const form = h("form", { class: "setup-form" },
      h("p", { class: "gate-msg", text: "A passphrase is a long password made of words. It locks everything in ONISM, and you type it to open the app." }),
      h("div", { class: "card words-card" },
        h("div", { class: "label", text: "Six random words you can use" }), words,
        h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Other words", onclick: suggest })),
      p1, p2, hint,
      h("p", { class: "start-warn" }, h("b", { text: "Nobody can recover it." }), " There is no reset: if you lose the passphrase, everything in ONISM is lost. Write it on paper and keep it somewhere safe."),
      h("label", { class: "check-row" }, wrote, h("span", { text: "I wrote it down" })),
      msg,
      h("button", { type: "submit", class: "btn btn-primary btn-block", text: "Create" }));
    return onSetup(form, msg, async (d) => {
      if ([...d.passphrase].length < 12) throw new Error("Use at least 12 characters: six random words are best");
      // A pasted space nobody sees would lock them out later.
      if (/^\s|\s$|\s\s/.test(d.passphrase)) throw new Error("There's an extra space in the passphrase: use one space between words, and none at the start or end");
      if (d.passphrase !== d.repeat) throw new Error("The two passphrases aren't the same");
      S.state = await api("/api/setup/init", { passphrase: d.passphrase });
      form.reset();
      renderSetup("welcome");
    });
  }
  function joinForm() {
    const msg = h("p", { class: "lock-msg", role: "alert" });
    const form = h("form", { class: "setup-form" },
      h("p", { class: "gate-msg", text: "First turn on sync on your other device (Settings → Sync). Then fill in the same bucket here." }),
      ...r2Steps(true),
      h("div", { class: "step-h", text: "Your passphrase" }),
      h("p", { class: "set-note", text: "The one you use on your other device." }),
      secretBox({ name: "passphrase", placeholder: "Passphrase", "aria-label": "Passphrase", autocomplete: "current-password" }), msg,
      h("button", { type: "submit", class: "btn btn-primary btn-block", text: "Bring my items here" }));
    return onSetup(form, msg, async (d) => {
      S.state = await api("/api/setup/join", d);
      form.reset();
      toast("Everything is here · " + (S.state.items || 0) + (S.state.items === 1 ? " item" : " items"));
      enterApp();
    });
  }

  // ---------- settings ----------
  async function openSettings(view) {
    S.sheetId = "settings"; S.plOpen = null; S.plMode = ""; S.setView = typeof view === "string" ? view : "";
    $("sheet").hidden = false;
    document.body.classList.add("sheet-open");
    lockPage();
    if (!(history.state && history.state.sheet)) history.pushState({ sheet: "settings" }, "");
    await refreshState();
    await loadPlaces(true);
    renderSettings();
  }
  // ---------- settings: places ----------
  // Every workspace and project, with Default / Rename / Archive / Delete.
  async function placeAction(body, btn) {
    if (btn) { btn.classList.add("busy"); btn.disabled = true; }
    try {
      const r = await api("/api/place", body);
      S.state = r.state || S.state; S.places = r.places || null; S.ws = null; LIB.facets = null; EZ.where = "";
      S.plOpen = body.action === "rename" ? null : S.plOpen;
      if (body.action === "color") S.plMode = "";
      toast(r.message || "Done");
      if (!S.places) await loadPlaces(true);
      renderSettings(); renderTop(); refreshView();
      return true;
    } catch (e) {
      fail(e);
      if (btn) { btn.classList.remove("busy"); btn.disabled = false; }
      // The place may have changed under us: show the current list.
      await loadPlaces(true); renderSettings();
      return false;
    }
  }
  function placesSection() {
    const P = S.places || { places: [], archived: [] };
    const def = (S.state || {}).default || "";
    const rows = P.places.slice().sort((a, b) => a.path.localeCompare(b.path));
    const isDef = (p) => p.short === def || p.path === def;
    // A workspace's total includes its projects (that's what a delete removes).
    const total = (p) => p.project ? p.count : P.places.filter((q) => q.path === p.path || q.path.startsWith(p.path + "/")).reduce((n, q) => n + q.count, 0);
    const list = h("div", { class: "pl-list" });
    for (const p of rows) {
      const open = S.plOpen === p.path;
      const head = h("button", { type: "button", class: "pl-head", "aria-expanded": String(open), onclick: () => { S.plOpen = open ? null : p.path; S.plMode = ""; renderSettings(); } },
        h("span", { class: "pl-name" + (p.project ? " sub" : "") }, pcDot(p.path), "@" + p.short, isDef(p) ? h("span", { class: "def-tag label", text: "Default" }) : null),
        h("span", { class: "pl-meta", text: (p.project ? p.path : "workspace") + " · " + total(p) + (total(p) === 1 ? " item" : " items") }));
      const row = h("div", { class: "pl-row" + (open ? " open" : "") }, head);
      if (open) row.append(placePanel(Object.assign({}, p, { count: total(p) }), isDef(p)));
      list.append(row);
    }
    const name = h("input", { class: "field", type: "text", placeholder: "New workspace, e.g. family", autocapitalize: "off", autocorrect: "off", spellcheck: "false", "aria-label": "New workspace name" });
    const add = h("button", { type: "submit", class: "btn btn-light btn-sm" }, icon("plus"), "Add");
    const form = h("form", { class: "pl-new" }, name, add);
    form.addEventListener("submit", (ev) => { ev.preventDefault(); const n = name.value.trim().toLowerCase(); if (n) placeAction({ action: "new_workspace", name: n }, add); });
    const out = [h("div", { class: "label set-h", text: "Places" }),
      h("p", { class: "set-note", text: "Workspaces and projects. The dot marks the default: where things go when they have no @place. Tap one to manage it." }),
      list, form];
    if ((P.archived || []).length) {
      out.push(h("div", { class: "label set-h", text: "Archived projects" }),
        h("div", { class: "pl-list" }, P.archived.map((path) => h("div", { class: "pl-row" }, h("div", { class: "pl-head static" },
          h("span", { class: "pl-name sub", text: "@" + path }),
          h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Bring back", onclick: async (ev) => {
            const b = ev.currentTarget; b.classList.add("busy");
            try { await api("/api/archive", { where: path, undo: true }); toast("Brought back @" + path); S.places = null; LIB.facets = null; await loadPlaces(true); renderSettings(); refreshView(); }
            catch (e) { fail(e); b.classList.remove("busy"); }
          } }))))));
    }
    return out;
  }
  function placePanel(p, isDefault) {
    const panel = h("div", { class: "pl-panel" });
    if (S.plMode === "delete" && !p.project) {
      const box = h("input", { class: "field", type: "text", placeholder: p.path, autocapitalize: "off", autocorrect: "off", spellcheck: "false", "aria-label": "Type " + p.path + " to confirm" });
      const go = h("button", { type: "submit", class: "btn btn-sm del-final", text: "Delete forever", disabled: true });
      box.addEventListener("input", () => { go.disabled = box.value.trim() !== p.path; });
      const f = h("form", { class: "pl-new" }, box, go,
        h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Cancel", onclick: () => { S.plMode = ""; renderSettings(); } }));
      f.addEventListener("submit", (ev) => { ev.preventDefault(); if (box.value.trim() === p.path) placeAction({ action: "delete", where: p.path }, go); });
      panel.append(h("p", { class: "set-warn", text: "Type " + p.path + " to delete this workspace and its " + p.count + (p.count === 1 ? " item" : " items") + " on every device. This can't be undone (old backups still have it)." }), f);
      setTimeout(() => box.focus(), 0);
      return panel;
    }
    if (S.plMode === "rename") {
      const box = h("input", { class: "field", type: "text", value: p.project ? p.path.split("/").pop() : p.path, autocapitalize: "off", autocorrect: "off", spellcheck: "false", "aria-label": "New name" });
      const save = h("button", { type: "submit", class: "btn btn-primary btn-sm", text: "Save" });
      const f = h("form", { class: "pl-new" }, box, save,
        h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Cancel", onclick: () => { S.plMode = ""; renderSettings(); } }));
      f.addEventListener("submit", (ev) => { ev.preventDefault(); const n = box.value.trim(); if (n) placeAction({ action: "rename", where: p.path, name: p.project ? n : n.toLowerCase() }, save); });
      panel.append(f, h("p", { class: "set-note", text: p.project ? "Moves its " + p.count + " items to the new name, on every device." : "Copies its items under a new key with the new name. Other devices switch over at their next sync and unlock." }));
      setTimeout(() => box.focus(), 0);
      return panel;
    }
    const cur = p.color || "";
    const colors = h("div", { class: "acc-row pc-row" },
      h("button", { type: "button", class: "acc auto", "aria-pressed": String(!cur), "aria-label": "Automatic colour", title: "Automatic", text: "A", style: "--c:" + placeColor(p.path),
        onclick: () => placeAction({ action: "color", where: p.path, name: "" }) }),
      ...Object.keys(PLACE_COLORS).map((k) => h("button", { type: "button", class: "acc", "aria-pressed": String(cur === k), "aria-label": k, title: k, style: "--c:" + PLACE_COLORS[k],
        onclick: () => placeAction({ action: "color", where: p.path, name: k }) })));
    panel.append(colors);
    const btns = h("div", { class: "pl-btns" });
    if (!isDefault) btns.append(h("button", { type: "button", class: "btn btn-light btn-sm", text: "Make default", onclick: async (ev) => {
      try { S.state = await api("/api/settings", { default: p.path }); S.ws = null; EZ.where = ""; await loadPlaces(true); toast("Default · @" + p.short); renderSettings(); }
      catch (e) { fail(e); }
    } }));
    btns.append(h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Rename", onclick: () => { S.plMode = "rename"; renderSettings(); } }));
    if (p.project && p.count) btns.append(h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Archive", onclick: async (ev) => {
      const b = ev.currentTarget; b.classList.add("busy");
      try { const r = await api("/api/archive", { where: p.path }); toast("Archived " + r.changed + (r.changed === 1 ? " item" : " items") + " in @" + p.short); S.places = null; LIB.facets = null; await loadPlaces(true); renderSettings(); refreshView(); }
      catch (e) { fail(e); b.classList.remove("busy"); }
    } }));
    const noteText = p.project
      ? "Delete removes this project and everything in it, on every device." + (p.count ? " Archive only hides it; bring it back any time." : "")
      : "Delete destroys this workspace's key here, in the bucket and on your other devices: everything in it (" + p.count + (p.count === 1 ? " item" : " items") + ", with its projects) is gone for good. Old backups still have it.";
    const note = h("p", { class: "set-note", text: noteText });
    const del = h("button", { type: "button", class: "btn btn-ghost btn-sm del", text: "Delete" });
    if (p.project) {
      // A project: tap twice.
      let armed = 0;
      del.addEventListener("click", async () => {
        if (!armed) {
          del.textContent = "Tap again";
          del.classList.add("armed");
          note.textContent = "Tap again to delete @" + p.short + (p.count ? " and its " + p.count + (p.count === 1 ? " item" : " items") : "") + " on every device.";
          note.classList.add("set-warn");
          armed = setTimeout(() => { armed = 0; del.textContent = "Delete"; del.classList.remove("armed"); note.textContent = noteText; note.classList.remove("set-warn"); }, 4000);
          S.timers.add(armed);
          return;
        }
        clearTimeout(armed); armed = 0;
        await placeAction({ action: "delete", where: p.path }, del);
      });
    } else {
      // A whole workspace: type its name first.
      del.addEventListener("click", () => { S.plMode = "delete"; renderSettings(); });
    }
    btns.append(del);
    panel.append(btns, note);
    return panel;
  }

  // ---------- place colours ----------
  // A place's own colour (Settings → Places), else one picked from its name,
  // so every device shows the same colour without setting anything.
  const PLACE_COLORS = { red: "#E5484D", orange: "#F2600C", amber: "#E0A100", lime: "#7CB518", green: "#16A34A", teal: "#0E9F9A", blue: "#2F6BFF", violet: "#7C4DFF", pink: "#E0358A", gray: "#8A8A8A" };
  const AUTO_COLORS = ["blue", "green", "orange", "violet", "teal", "pink", "amber", "lime", "red"];
  function placeColorName(path) {
    if (!path) return "gray";
    const own = (((S.places || {}).places || []).find((x) => x.path === path) || {}).color;
    if (own && PLACE_COLORS[own]) return own;
    let n = 0;
    for (const ch of path) n = (n * 31 + ch.codePointAt(0)) >>> 0;
    return AUTO_COLORS[n % AUTO_COLORS.length];
  }
  const placeColor = (path) => PLACE_COLORS[placeColorName(path)];
  const pcDot = (path) => h("span", { class: "pc", style: "--pc:" + placeColor(path), "aria-hidden": "true" });

  // ---------- files: fetch with the token, save, show ----------
  async function apiBlob(path) {
    const res = await fetch(path, { cache: "no-store", headers: { Authorization: "Bearer " + token() } });
    if (!res.ok) { let m = "Could not load it"; try { m = (await res.json()).error || m; } catch {} throw new ApiError(res.status, { error: m }); }
    return res.blob();
  }
  async function apiUpload(path, body, type) {
    const res = await fetch(path, { method: "POST", cache: "no-store", headers: { Authorization: "Bearer " + token(), "Content-Type": type || "application/octet-stream" }, body });
    let data = {}; try { data = await res.json(); } catch {}
    if (!res.ok) throw new ApiError(res.status, data);
    return data;
  }
  // Save a file to the device: the phone app writes it to Downloads (and can
  // open it); a browser downloads it.
  async function saveBlob(b, name, open) {
    const nv = NV();
    if (nv && nv.saveFile) {
      // The app gets the file as one block of text: a very big one would
      // take all its memory (and every open session with it).
      if (b.size > 48 * 1048576) { toast(name + " is " + sizeText(b.size) + ": too big to save from the phone app (48 MB at most). Use ONISM on a computer, or copy it with the terminal.", { red: true }); return; }
      const b64 = await new Promise((ok, no) => { const r = new FileReader(); r.onload = () => ok(String(r.result).split(",")[1] || ""); r.onerror = no; r.readAsDataURL(b); });
      const res = nv.saveFile(name, b.type || "application/octet-stream", b64, !!open);
      if (res) toast(open ? "Opening " + name : "Saved to Downloads · " + name); else toast("Could not save " + name, { red: true });
      return;
    }
    const u = URL.createObjectURL(b);
    const a = h("a", { href: u, download: name });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(u), 30000);
  }
  const sizeText = (n) => n < 1024 ? n + " B" : n < 1048576 ? Math.round(n / 1024) + " KB" : (n / 1048576).toFixed(1) + " MB";
  // Big photos are made smaller before upload (long side 2000 px, JPEG).
  async function shrinkImage(file) {
    if (!/^image\/(jpeg|png|webp|heic|heif)$/i.test(file.type) || file.size < 1.5 * 1048576) return file;
    try {
      const bmp = await createImageBitmap(file);
      const k = Math.min(1, 2000 / Math.max(bmp.width, bmp.height));
      const c = document.createElement("canvas");
      c.width = Math.round(bmp.width * k); c.height = Math.round(bmp.height * k);
      c.getContext("2d").drawImage(bmp, 0, 0, c.width, c.height);
      const out = await new Promise((ok) => c.toBlob(ok, "image/jpeg", 0.85));
      if (!out || out.size >= file.size) return file;
      return new File([out], file.name.replace(/\.[^.]+$/, "") + ".jpg", { type: "image/jpeg" });
    } catch { return file; }
  }
  async function attachFiles(itemId, files) {
    let last = null, n = 0;
    for (const f0 of files) {
      const f = await shrinkImage(f0);
      if (f.size > 15 * 1048576) { toast(f.name + " is over 15 MB", { red: true }); continue; }
      toast("Adding " + f.name + "…", { ms: 1500 });
      try { last = await apiUpload("/api/attach?id=" + encodeURIComponent(itemId) + "&name=" + encodeURIComponent(f.name), f, f.type); n++; }
      catch (e) { fail(e); }
    }
    if (n) toast(n === 1 ? "File added" : n + " files added");
    return last && last.item;
  }
  function pickFiles(multiple, accept) {
    return new Promise((ok) => {
      const inp = h("input", { type: "file", hidden: true, multiple: multiple ? true : null, accept: accept || null });
      inp.addEventListener("change", () => { ok([...inp.files]); inp.remove(); });
      document.body.append(inp); inp.click();
    });
  }
  const blobUrls = new Map(); // item file id → object URL (this page only)
  function filesCard(it) {
    const files = it.files || [];
    const grid = h("div", { class: "files" });
    for (const f of files) {
      const isImg = /^image\//.test(f.mime || "");
      const src = "/api/file?id=" + encodeURIComponent(it.id) + "&file=" + f.id;
      const tile = h("button", { type: "button", class: "file" + (isImg ? " img" : ""), title: f.name });
      if (isImg) {
        const im = h("img", { alt: f.name, loading: "lazy" });
        tile.append(im);
        const have = blobUrls.get(f.id);
        if (have) im.src = have;
        else apiBlob(src).then((b) => { const u = URL.createObjectURL(b); blobUrls.set(f.id, u); im.src = u; }).catch(() => { tile.classList.add("missing"); tile.append(h("span", { class: "file-miss", text: "Not synced yet" })); });
      } else {
        tile.append(icon("file"), h("span", { class: "file-name", text: f.name }), h("span", { class: "file-size", text: sizeText(f.size || 0) }));
      }
      tile.addEventListener("click", () => openFile(it, f, src, isImg));
      grid.append(tile);
    }
    const add = h("button", { type: "button", class: "btn btn-ghost btn-sm" }, icon("clip"), files.length ? "Add file" : "Attach a file or photo");
    add.addEventListener("click", async () => {
      const picked = await pickFiles(true);
      if (!picked.length) return;
      add.classList.add("busy");
      const item = await attachFiles(it.id, picked);
      add.classList.remove("busy");
      if (item && S.sheetId === it.id) renderItem(Object.assign({}, it, item, { body: item.body != null ? item.body : it.body }));
      refreshView();
    });
    return h("div", { class: "card files-card" }, files.length ? h("div", { class: "label", text: "Files · " + files.length }) : null, files.length ? grid : null, add);
  }
  // A file full screen: images shown here, others saved/opened; remove it too.
  async function openFile(it, f, src, isImg) {
    // Back closes the file (not the item under it): it gets its own step.
    history.pushState({ sheet: S.sheetId, viewer: 1 }, "");
    let shut = false;
    const close = (fromBack) => {
      if (shut) return; shut = true;
      box.remove(); document.removeEventListener("keydown", esc, true); S.viewerClose = null;
      if (fromBack !== true && history.state && history.state.viewer) { S.skipPop = true; history.back(); }
    };
    S.viewerClose = close;
    const esc = (e) => { if (e.key === "Escape") { e.stopImmediatePropagation(); e.preventDefault(); close(); } };
    const view = h("div", { class: "viewer-body" });
    const del = h("button", { type: "button", class: "btn btn-ghost btn-sm del" }, icon("trash"), "Remove");
    let armed = 0;
    del.addEventListener("click", async () => {
      if (!armed) { del.lastChild.textContent = "Tap again"; del.classList.add("armed"); armed = setTimeout(() => { armed = 0; del.lastChild.textContent = "Remove"; del.classList.remove("armed"); }, 4000); return; }
      clearTimeout(armed);
      try { const r = await api("/api/detach", { id: it.id, file: f.id }); close(); toast("Removed " + f.name); if (S.sheetId === it.id && r.item) renderItem(Object.assign({}, it, r.item, { body: r.item.body != null ? r.item.body : it.body })); refreshView(); }
      catch (e) { fail(e); }
    });
    const save = h("button", { type: "button", class: "btn btn-light btn-sm" }, icon("download"), isImg ? "Save" : "Open");
    save.addEventListener("click", async () => {
      save.classList.add("busy");
      try { await saveBlob(await apiBlob(src), f.name, !isImg); } catch (e) { fail(e); }
      save.classList.remove("busy");
    });
    const box = h("div", { class: "viewer", role: "dialog", "aria-label": f.name },
      h("div", { class: "viewer-top" }, h("span", { class: "viewer-name", text: f.name + " · " + sizeText(f.size || 0) }),
        h("button", { type: "button", class: "icon-btn", "aria-label": "Close", text: "×", onclick: close })),
      view, h("div", { class: "viewer-actions" }, save, del));
    document.body.append(box);
    document.addEventListener("keydown", esc, true); // before the sheet's own Escape
    setTimeout(() => box.querySelector(".icon-btn").focus(), 0);
    if (isImg) {
      const u = blobUrls.get(f.id);
      const im = h("img", { alt: f.name });
      view.append(im);
      if (u) im.src = u; else apiBlob(src).then((b) => { const x = URL.createObjectURL(b); blobUrls.set(f.id, x); im.src = x; }).catch(fail);
    } else {
      view.append(icon("file", "viewer-ico"), h("p", { class: "set-note", text: "Open it in another app, or save it to this device." }));
    }
  }

  // ---------- settings: tools (trash, backups, passwords, calendar, import) ----------
  function subHead(title) {
    return [h("button", { type: "button", class: "btn btn-ghost btn-sm sub-back", onclick: async () => { S.setView = ""; if (!S.places) await loadPlaces(true); renderSettings(); } }, icon("back"), "Settings"),
      h("h1", { class: "item-title doto", text: title })];
  }
  function toolRow(title, note, view) {
    return h("button", { type: "button", class: "card set-card tool-row", onclick: () => { S.setView = view; renderSettings(); } },
      h("div", null, h("div", { class: "set-big", text: title }), h("div", { class: "set-note", text: note })), icon("chev"));
  }
  async function renderTool(view) {
    const body = $("sheet-body");
    const wait = h("div", { class: "skeleton" });
    const head = subHead({ trash: "Trash", backups: "Backups", health: "Passwords", calendar: "Calendar", import: "Import", sync: "Sync", licences: "Licences" }[view] || "");
    // A redraw after an action keeps the page where it is (no placeholder, same scroll).
    const keep = S.keepScroll, sc0 = scrollBox(), y0 = keep && sc0 ? sc0.scrollTop : 0;
    if (!keep) body.replaceChildren(...head, wait);
    const again = () => { if (S.sheetId === "settings" && S.setView === view) { S.keepScroll = true; renderTool(view); } };
    let parts = [];
    try {
      if (view === "trash") parts = await trashPage(again);
      else if (view === "backups") parts = await backupsPage(again);
      else if (view === "health") parts = await healthPage();
      else if (view === "calendar") parts = await calendarPage();
      else if (view === "import") parts = importPage();
      else if (view === "sync") parts = syncPage();
      else if (view === "licences") parts = await licencesPage();
    } catch (e) { fail(e); parts = [h("p", { class: "lock-msg", text: e.message || "Could not load" })]; }
    if (S.sheetId === "settings" && S.setView === view) {
      body.replaceChildren(...head, ...parts);
      if (keep && sc0) sc0.scrollTop = y0;
      S.keepScroll = false;
      if (S.scrollTo) { const el = $(S.scrollTo); S.scrollTo = ""; if (el) el.scrollIntoView({ block: "start", behavior: "smooth" }); }
    }
  }
  // The element that scrolls in the sheet (the sheet itself or its body).
  function scrollBox() {
    for (const el of [$("sheet-body"), $("sheet")]) if (el && el.scrollHeight > el.clientHeight + 1) return el;
    return $("sheet");
  }

  async function trashPage(again) {
    const r = await api("/api/trash");
    const items = r.items || [];
    const out = [h("p", { class: "set-note", text: "Deleted items stay here for " + r.days + " days, on every device. Restore puts one back as it was." })];
    if (!items.length) return out.concat(h("div", { class: "card empty-card", text: "The trash is empty." }));
    out.push(h("div", { class: "pl-list" }, items.map((x) => {
      const b = h("button", { type: "button", class: "btn btn-light btn-sm", text: "Restore" });
      b.addEventListener("click", async () => {
        b.classList.add("busy");
        try { await api("/api/trash/restore", { id: x.id }); toast("Restored · " + x.title); S.places = null; refreshView(); again(); }
        catch (e) { fail(e); b.classList.remove("busy"); }
      });
      return h("div", { class: "pl-row" }, h("div", { class: "pl-head static" },
        h("span", { class: "trash-main" }, h("span", { class: "trash-title", text: x.title || "(untitled)" }),
          h("span", { class: "pl-meta" }, pcDot(x.where), x.type + " · " + x.where + " · deleted " + rel(x.deleted))), b));
    })));
    const empty = h("button", { type: "button", class: "btn btn-ghost btn-sm del" }, icon("trash"), "Empty trash");
    let armed = 0;
    empty.addEventListener("click", async () => {
      if (!armed) { empty.lastChild.textContent = "Tap again: empty " + items.length; empty.classList.add("armed"); armed = setTimeout(() => { armed = 0; empty.lastChild.textContent = "Empty trash"; empty.classList.remove("armed"); }, 4000); return; }
      clearTimeout(armed);
      try { const r2 = await api("/api/trash/purge", { ids: items.map((x) => x.id) }); toast("Emptied " + r2.changed + (r2.changed === 1 ? " item" : " items")); again(); }
      catch (e) { fail(e); }
    });
    out.push(h("div", { class: "danger-row" }, empty));
    return out;
  }

  async function backupsPage(again) {
    const r = await api("/api/backups");
    const list = r.backups || [];
    const now = h("button", { type: "button", class: "btn btn-light btn-sm", text: "Back up now" });
    now.addEventListener("click", async () => {
      now.classList.add("busy");
      try { await api("/api/backups", { action: "now" }); toast("Backup made"); again(); } catch (e) { fail(e); now.classList.remove("busy"); }
    });
    const up = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Restore from a file…" });
    up.addEventListener("click", async () => {
      const [f] = await pickFiles(false, ".gz,.tgz,application/gzip");
      if (!f) return;
      up.classList.add("busy");
      try { const x = await apiUpload("/api/backups/upload", f, "application/gzip"); toast(x.entries ? "Restored · " + x.entries + " missing entries added back" : "Nothing was missing: this device already has everything in that backup"); refreshView(); }
      catch (e) { fail(e); }
      up.classList.remove("busy");
    });
    const out = [
      h("div", { class: "card set-card" }, h("div", null,
        h("div", { class: "set-big", text: list.length ? "Last backup " + rel(list[0].created) : "No backups yet" }),
        h("div", { class: "set-note", text: "One a day, automatically; the newest " + r.keep + " are kept on this device. Everything in them is encrypted." })), now),
      h("p", { class: "set-note", text: "Restore adds back anything this device is missing (after a reset or a lost phone). It never overwrites or undoes later changes; to bring back something you deleted, use Trash." }),
    ];
    if (list.length) out.push(h("div", { class: "pl-list" }, list.map((b) => {
      const res = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Restore" });
      let armed = 0;
      res.addEventListener("click", async () => {
        if (!armed) { res.textContent = "Tap again"; res.classList.add("armed"); armed = setTimeout(() => { armed = 0; res.textContent = "Restore"; res.classList.remove("armed"); }, 4000); return; }
        clearTimeout(armed); res.classList.add("busy");
        try { const x = await api("/api/backups", { action: "restore", name: b.name }); toast(x.entries ? "Restored · " + x.entries + " missing entries added back" : "Nothing was missing: this device already has everything in that backup"); refreshView(); }
        catch (e) { fail(e); }
        res.classList.remove("busy", "armed"); res.textContent = "Restore";
      });
      const dl = h("button", { type: "button", class: "icon-btn sm", "aria-label": "Save " + b.name }, icon("download"));
      dl.addEventListener("click", async () => { try { await saveBlob(await apiBlob("/api/backups/file?name=" + encodeURIComponent(b.name)), b.name, false); } catch (e) { fail(e); } });
      const d = parseTime(b.created);
      return h("div", { class: "pl-row" }, h("div", { class: "pl-head static" },
        h("span", { class: "trash-main" }, h("span", { class: "trash-title", text: d ? d.toLocaleString(undefined, { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : b.name }),
          h("span", { class: "pl-meta", text: sizeText(b.size) })),
        h("span", { class: "pl-btns" }, dl, res)));
    })));
    out.push(h("div", { class: "pl-btns" }, up), h("p", { class: "set-note mono", text: r.dir }));
    return out;
  }

  async function healthPage() {
    const r = await api("/api/health");
    const c = r.counts || {};
    const tile = (k, n, info) => h("div", { class: "widget tile" + (n && !info ? " hot" : "") }, h("span", { class: "label", text: k }), h("span", { class: "doto tile-num", text: String(n) }));
    const out = [
      h("div", { class: "tiles place-tiles health-tiles" }, tile("Weak", c.weak || 0), tile("Reused", c.reused || 0), tile("Old", c.old || 0), tile("Checked", r.with_password || 0, true)),
      h("p", { class: "set-note", text: "Weak, reused and old passwords are checked on this device; nothing leaves it." }),
    ];
    const issueRow = (x, text) => h("button", { type: "button", class: "pl-row tool-issue", onclick: () => { S.backTo = "health"; openItem(x.id, true); } },
      h("div", { class: "pl-head static" },
        h("span", { class: "trash-main" }, h("span", { class: "trash-title", text: x.title }),
          h("span", { class: "pl-meta" }, pcDot(x.where), x.type + " · " + x.where),
          h("span", { class: "issue-list", text })), icon("chev")));
    if (!(r.issues || []).length) out.push(h("div", { class: "card empty-card", text: r.with_password ? "All good: no weak, reused or old passwords." : "No passwords saved yet." }));
    else out.push(h("div", { class: "pl-list" }, r.issues.map((x) => issueRow(x, x.problems.join(" · ")))));
    if (r.with_password) out.push(...leakSection(issueRow));
    out.push(...await websitesSection(issueRow));
    return out;
  }

  // After unlocking: logins whose address was fixed automatically ("gmail" →
  // its sign-in page), with a way to review and undo them.
  function reportWebsiteFixes() {
    const n = (S.state && S.state.fixed_websites) || 0;
    if (!n) return;
    toast("Fixed the website on " + n + (n === 1 ? " login" : " logins") + " so autofill finds them", {
      action: "Review", ms: 8000,
      onAction: async () => { await openSettings(); S.setView = "health"; S.scrollTo = "websites-h"; renderSettings(); },
    });
  }

  // Password health → WEBSITES: addresses autofill can't use, with fixes.
  async function websitesSection(issueRow) {
    let r;
    try { r = await api("/api/sites/check"); } catch (e) { return []; }
    const again = () => { if (S.sheetId === "settings" && S.setView === "health") { S.keepScroll = true; renderTool("health"); } };
    const out = [h("div", { class: "label set-h", id: "websites-h", text: "Websites" }),
      h("p", { class: "set-note", text: "Autofill offers a login where its website matches. Logins named after a well-known site (Gmail, Facebook…) work on all of that site's addresses and apps." })];
    if ((r.fixable || []).length) {
      const fix = h("button", { type: "button", class: "btn btn-light btn-sm", text: "Fix now" });
      fix.addEventListener("click", async () => {
        fix.classList.add("busy");
        try { const x = await api("/api/sites/fix", {}); toast("Fixed " + x.fixed.length + (x.fixed.length === 1 ? " address" : " addresses")); refreshView(); again(); }
        catch (e) { fail(e); fix.classList.remove("busy"); }
      });
      out.push(h("div", { class: "card set-card" }, h("div", null,
        h("div", { class: "set-big", text: r.fixable.length + (r.fixable.length === 1 ? " address can be fixed" : " addresses can be fixed") }),
        h("div", { class: "set-note", text: r.fixable.slice(0, 3).map((f) => f.title + ": " + (f.before || "no website") + " → " + f.after).join(" · ") })), fix));
    }
    const plain = [];
    for (const x of r.issues || []) {
      const row = issueRow({ id: x.id, title: x.title, where: x.where, type: "login" }, x.problem);
      if (x.suggest) {
        const use = h("button", { type: "button", class: "btn btn-light btn-sm site-use", text: "Use " + x.suggest.name });
        use.addEventListener("click", async (ev) => {
          ev.stopPropagation(); use.classList.add("busy");
          try { await api("/api/sites/use", { id: x.id, url: x.suggest.url }); toast(x.title + " · " + x.suggest.url); again(); }
          catch (e) { fail(e); use.classList.remove("busy"); }
        });
        out.push(h("div", { class: "site-issue" }, row, use));
      } else plain.push(row);
    }
    if (plain.length) out.push(h("div", { class: "pl-list grouped" }, plain)); // one card, not one each
    if ((r.fixed || []).length) {
      out.push(h("div", { class: "label set-h", text: "Fixed automatically" }));
      out.push(h("div", { class: "pl-list" }, r.fixed.map((f) => {
        const undo = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Undo" });
        undo.addEventListener("click", async () => {
          undo.classList.add("busy");
          try { await api("/api/sites/undo", f); toast("Put back · " + f.title); refreshView(); again(); }
          catch (e) { fail(e); undo.classList.remove("busy"); }
        });
        return h("div", { class: "pl-row" }, h("div", { class: "pl-head static" },
          h("span", { class: "trash-main" }, h("span", { class: "trash-title", text: f.title }),
            h("span", { class: "pl-meta", text: (f.before || "no website") + " → " + f.after })), undo));
      })));
    }
    if (!(r.fixable || []).length && !(r.issues || []).length && !(r.fixed || []).length)
      out.push(h("div", { class: "card empty-card", text: "Every login has a website autofill can use." }));
    return out;
  }

  // Leak check: only on request. 5 characters of each password's SHA-1 hash
  // go to Have I Been Pwned; the match happens in the engine. The result is
  // kept only while the app is open.
  function leakSection(issueRow) {
    const res = h("div");
    const btn = h("button", { type: "button", class: "btn btn-light btn-sm", text: S.leaks ? "Check again" : "Check for leaks" });
    const draw = (r) => {
      if (r.error) { res.replaceChildren(h("div", { class: "card empty-card", text: "Couldn't check: " + r.error })); return; }
      const n = (r.leaked || []).length;
      res.replaceChildren(
        h("div", { class: "card empty-card" + (n ? " leak-hot" : ""), text: n
          ? n + " of " + r.checked + " passwords are in known data breaches. Change them first: attackers try these lists on every site."
          : "No leaks: none of your " + r.checked + " passwords are in known data breaches. Checked " + rel(r.at) + "." }),
        n ? h("div", { class: "pl-list" }, r.leaked.map((x) => issueRow(x, "Leaked: seen " + x.count.toLocaleString() + " times in data breaches"))) : null);
    };
    btn.addEventListener("click", async () => {
      btn.classList.add("busy"); btn.disabled = true;
      try { S.leaks = await api("/api/health/breach", {}); draw(S.leaks); btn.textContent = "Check again"; }
      catch (e) { fail(e); }
      finally { btn.classList.remove("busy"); btn.disabled = false; }
    });
    if (S.leaks) draw(S.leaks);
    return [
      h("div", { class: "label set-h", text: "Leaked passwords" }),
      h("div", { class: "card set-card" },
        h("div", null,
          h("div", { class: "set-big", text: "Data breach check" }),
          h("div", { class: "set-note", text: "Asks Have I Been Pwned whether your passwords appear in leaked password lists. Your passwords never leave this device: only the first 5 characters of each one's SHA-1 hash are sent, and the match happens here." })),
        btn),
      res,
    ];
  }

  async function calendarPage() {
    const r = await api("/api/calendar");
    const copyUrl = h("button", { type: "button", class: "btn btn-light btn-sm", text: "Copy link" });
    copyUrl.addEventListener("click", async () => {
      try { await navigator.clipboard.writeText(r.url); toast("Calendar link copied"); }
      catch { const nv = NV(); if (nv) { nv.copy(r.url, false, 0); toast("Calendar link copied"); } else toast("Copy it from the box", { red: true }); }
    });
    const dl = h("button", { type: "button", class: "btn btn-light btn-sm" }, icon("download"), "Download .ics");
    dl.addEventListener("click", async () => { try { await saveBlob(await apiBlob("/api/calendar.ics"), "onism.ics", false); } catch (e) { fail(e); } });
    const phone = !!(S.state || {}).app;
    return [
      h("p", { class: "set-note", text: "Your meetings and reminders, with times and links only (no notes or passwords)." }),
      phone ? null : h("div", { class: "label set-h", text: "Calendar apps on this computer" }),
      phone ? null : h("div", { class: "card cal-url" }, h("input", { class: "field mono", type: "text", value: r.url, readonly: true, "aria-label": "Calendar link" }), copyUrl),
      phone ? null : h("p", { class: "set-note", text: "Subscribe to this link in GNOME Calendar, Thunderbird or another calendar app here. It stays up to date while ONISM is unlocked. It works only on this computer." }),
      h("div", { class: "label set-h", text: "Google Calendar" }),
      h("div", { class: "card set-card" }, h("div", null, h("div", { class: "set-big", text: "Import a file" }),
        h("div", { class: "set-note", text: phone ? "Download the .ics, then open it with your calendar app, or import it at calendar.google.com → Settings → Import & export. Do it again later to add new ones." : "Google can't reach this computer, so download the .ics and import it: calendar.google.com → Settings → Import & export. Import again later to add new ones." })), dl),
    ].filter(Boolean);
  }

  function importPage() {
    const kinds = [["keep", "Google Keep", "The .zip from takeout.google.com (pick only Keep), or one note's .json. Photos come along."],
      ["bitwarden", "Bitwarden", "Bitwarden → Tools → Export vault → File format .json (not encrypted). Delete the export file afterwards."],
      ["text", "Text files", ".txt or .md files, alone or in a .zip. Samsung Notes: share a note → Save as file → Text."]];
    const st = { kind: S.impKind || "keep" };
    const note = h("p", { class: "set-note" });
    const chips = h("div", { class: "chips wrap" });
    const drawKinds = () => {
      chips.replaceChildren(...kinds.map(([k, t]) => h("button", { type: "button", class: "chip", "aria-pressed": String(st.kind === k), text: t, onclick: () => { st.kind = S.impKind = k; drawKinds(); } })));
      note.textContent = kinds.find((x) => x[0] === st.kind)[2];
    };
    drawKinds();
    const P = (S.places || {}).places || [];
    const sel = h("select", { class: "field", "aria-label": "Where the items go" }, P.slice().sort((a, b) => a.path.localeCompare(b.path)).map((p) => h("option", { value: p.path, text: "@" + p.path })));
    if (defaultPlace()) sel.value = defaultPlace();
    const msg = h("p", { class: "lock-msg", role: "status" });
    const go = h("button", { type: "button", class: "btn btn-primary btn-block", text: "Choose file and import" });
    go.addEventListener("click", async () => {
      const [f] = await pickFiles(false, st.kind === "bitwarden" ? ".json,application/json" : st.kind === "keep" ? ".zip,.json,application/zip,application/json" : ".txt,.md,.markdown,.zip,text/*,application/zip");
      if (!f) return;
      go.classList.add("busy"); go.disabled = true; msg.textContent = "";
      try {
        const r = await apiUpload("/api/import?kind=" + st.kind + "&where=" + encodeURIComponent(sel.value) + "&name=" + encodeURIComponent(f.name), f, f.type);
        msg.textContent = "Added " + r.added + (r.added === 1 ? " item" : " items") + (r.files ? " · " + r.files + (r.files === 1 ? " file" : " files") : "") + (r.skipped ? " · skipped " + r.skipped + " already here" : "") + ((r.warnings || []).length ? " · " + r.warnings.slice(0, 4).join(" · ") + (r.warnings.length > 4 ? " · and " + (r.warnings.length - 4) + " more" : "") : "");
        toast(r.added ? "Imported " + r.added + (r.added === 1 ? " item" : " items") : "Nothing new to import");
        S.places = null; LIB.facets = null; refreshView();
      } catch (e) { msg.textContent = e.message; }
      go.classList.remove("busy"); go.disabled = false;
    });
    return [h("div", { class: "label set-h", text: "From" }), chips, note,
      h("div", { class: "label set-h", text: "Into" }), sel,
      h("p", { class: "set-note", text: "Bitwarden folders become projects when you import into a workspace. Importing the same file twice adds nothing new." }),
      go, msg];
  }

  // ---------- settings: appearance ----------
  function appearanceSection() {
    const look = loadLook();
    const modes = h("div", { class: "chips" }, [["auto", "Auto"], ["dark", "Dark"], ["light", "White"]].map(([k, t]) => h("button", {
      type: "button", class: "chip lc", "aria-pressed": String(look.mode === k), text: t,
      onclick: () => { saveLook({ mode: k, accent: look.accent }); renderSettings(); },
    })));
    const dots = h("div", { class: "acc-row" }, ACCENTS.map(([k, t, c]) => h("button", {
      type: "button", class: "acc" + (k === "mono" ? " mono" : ""), "aria-pressed": String(look.accent === k), "aria-label": t, title: t,
      style: c ? "--c:" + c : "",
      onclick: () => { saveLook({ mode: look.mode, accent: k }); renderSettings(); },
    })));
    return [h("div", { class: "label set-h", text: "Appearance" }),
      h("p", { class: "set-note", text: "Auto follows this device's light or dark setting. Saved on this device." }),
      modes, dots, ...appIconSection()];
  }

  // ---------- settings: the app's icon on the phone ----------
  // One family: a guardian's face shaped like a shield, with a keyhole. The first is the usual one.
  const APP_ICONS = [["oni", "Oni"], ["cat", "Cat"], ["sunset", "Sunset cat"], ["owl", "Owl"], ["fox", "Fox"], ["bear", "Bear"], ["dog", "Watchdog"], ["robot", "Robot"], ["knight", "Knight"], ["shield", "Classic"]];
  // The logo inside the app follows the icon chosen on this phone.
  function brandIcon() {
    let cur = "";
    try { const nv = NV(); cur = nv && nv.appIcon ? nv.appIcon() : ""; } catch { /* older app */ }
    const src = cur && cur !== APP_ICONS[0][0] && APP_ICONS.some(([k]) => k === cur) ? "/icons/app/" + cur + ".svg" : "/icons/icon.svg";
    for (const img of document.querySelectorAll(".brand-logo, .brand-mark")) if (img.getAttribute("src") !== src) img.setAttribute("src", src);
  }
  function appIconSection() {
    const nv = NV();
    if (!nv || !nv.setAppIcon) return [];
    let cur = APP_ICONS[0][0];
    try { cur = nv.appIcon() || cur; } catch { /* older app */ }
    const grid = h("div", { class: "appicon-grid" }, APP_ICONS.map(([k, t]) => h("button", {
      type: "button", class: "appicon", "aria-pressed": String(cur === k), "aria-label": t + " icon",
      onclick: () => {
        if (k === cur) return;
        if (nv.setAppIcon(k)) { buzz("confirm"); toast("App icon: " + t + ". The home screen shows it in a few seconds."); brandIcon(); renderSettings(); }
        else toast("Couldn't change the icon", { red: true });
      },
    }, h("img", { src: "/icons/app/" + k + ".svg", alt: "", width: "56", height: "56" }), h("span", { text: t }))));
    const own = h("button", { type: "button", class: "btn btn-ghost btn-block", onclick: ownIcon }, icon("image"), h("span", { text: "Use my own picture…" }));
    return [h("div", { class: "label set-h", text: "App icon" }), grid, own,
      h("p", { class: "set-note", text: "Your own picture is added to the home screen as one more ONISM icon: Android lets an app switch only between the icons it comes with." })];
  }
  // A picture from the phone, cut square, pinned to the home screen as an ONISM icon.
  async function ownIcon() {
    const files = await pickFiles(false, "image/*");
    const f = files && files[0];
    if (!f) return;
    try {
      const img = await new Promise((ok, bad) => { const i = new Image(); i.onload = () => ok(i); i.onerror = bad; i.src = URL.createObjectURL(f); });
      const N = 432, c = document.createElement("canvas");
      c.width = c.height = N;
      const g = c.getContext("2d"), side = Math.min(img.naturalWidth, img.naturalHeight);
      // The launcher shows the middle two thirds of an icon: draw the picture a little smaller than the square so its edges aren't cut.
      g.fillStyle = "#141828"; g.fillRect(0, 0, N, N);
      const d = N * 0.84, o = (N - d) / 2;
      g.drawImage(img, (img.naturalWidth - side) / 2, (img.naturalHeight - side) / 2, side, side, o, o, d, d);
      URL.revokeObjectURL(img.src);
      const ok = NV().pinIcon(c.toDataURL("image/png").split(",")[1], "ONISM");
      toast(ok ? "Your launcher asks where to put it" : "This home screen doesn't take new icons from apps", ok ? {} : { red: true });
    } catch { toast("Couldn't read that picture", { red: true }); }
  }

  // The phone app asks GitHub itself for the newest release (the Go side
  // does, at most every 6 hours; never with "Check for updates" off).
  function getRelease(url) {
    if (NV() && NV().openExternal) NV().openExternal(url); else window.open(url, "_blank", "noopener");
  }
  async function phoneRelease() {
    if (S.relAsked) return;
    S.relAsked = true;
    const r = await api("/api/x/update/status");
    if (!r.available) return;
    const best = { name: "ONISM " + r.info.latest, url: r.info.url };
    if (store(() => localStorage.getItem("onism.release.later")) === best.name) return;
    const M = window.OnismServers && window.OnismServers.modal;
    if (!M) return;
    const go = await M(best.name + " is out", [
      h("p", { class: "set-note", text: "You have ONISM " + r.info.current + ". Download opens the release on GitHub: download onism.apk there and install it over this one. Your data stays." })],
      [{ text: "Later", value: false }, { text: "Download", value: true, cls: "btn-primary" }]);
    if (!go) { store(() => localStorage.setItem("onism.release.later", best.name)); return; }
    getRelease(best.url);
  }

  // Settings → App → Update. A laptop updates in one tap: from the source
  // folder it was built from, or from the release on GitHub. The phone opens
  // the release page. The switch stops every request about updates.
  function updateCard() {
    const box = h("div", { class: "card set-card update-card" }, h("div", null, h("div", { class: "set-note", text: "Checking for a new version…" })));
    const SOURCE = [["pull", "Download the new code"], ["test", "Run the tests"], ["backup", "Back up your data"], ["install", "Install and restart"]];
    const RELEASE = [["download", "Download the new version"], ["verify", "Check that it's the real one"], ["backup", "Back up your data"], ["install", "Install"], ["restart", "Restart"]];
    let timer = 0, source = true;
    const paint = (r) => {
      clearTimeout(timer);
      if (r.source !== undefined) source = r.source;
      const STEPS = source ? SOURCE : RELEASE.filter(([k]) => k !== "restart" || !r.restart);
      const u = (r && r.info) || {}, run = r && r.run, live = r && (r.running || (run && run.state === "running"));
      const note = (t, cls) => h("div", { class: "set-note" + (cls ? " " + cls : ""), text: t });
      const left = [];
      if (r.on === false) {
        left.push(h("div", { class: "set-big", text: "Not checking for updates" }), note("ONISM " + u.current + ". Nothing asks GitHub for a newer version on this device."));
      } else if (live || (run && (run.state === "failed" || run.state === "done") && Date.now() / 1000 - (u.checked || 0) < 3600 && S.updateShown)) {
        const reached = (run && run.steps) || [];
        left.push(h("div", { class: "set-big", text: live ? "Updating ONISM…" : run.state === "failed" ? "The update stopped" : "Updated" }),
          h("ol", { class: "update-steps" }, ...STEPS.map(([k, label]) => {
            const i = reached.indexOf(k), last = i === reached.length - 1;
            const cls = i < 0 ? "" : run.state === "failed" && run.failed === k ? "bad" : last && live ? "now" : "done";
            return h("li", { class: cls, text: label });
          })));
        if (run && run.state === "failed") left.push(note("Nothing was installed: the version you have keeps running.", "warn"), h("pre", { class: "srv-pre update-tail", text: run.tail || "" }));
        if (!live && r.restart) left.push(note("Stop ONISM and start it again to use it: onism serve --open. The version before it is kept as onism.old."));
        if (live) timer = setTimeout(poll, 2000);
      } else if (r.restart) {
        left.push(h("div", { class: "set-big", text: "ONISM " + (u.latest || "") + " is installed" }), note("Stop ONISM and start it again to use it: onism serve --open."));
      } else if (u.error) {
        left.push(h("div", { class: "set-big", text: "Can't check for updates" }), note(u.error));
      } else if (r.available && r.app) {
        left.push(h("div", { class: "set-big", text: "ONISM " + u.latest + " is out" }), note("You have " + u.current + ". Download opens the release on GitHub: download onism.apk there and install it over this one. Your data stays."));
      } else if (r.available && !source) {
        left.push(h("div", { class: "set-big", text: "ONISM " + u.latest + " is ready" }),
          note("You have " + u.current + ". " + (r.blocked || "Update now downloads it, checks that it's the real one, backs up your data and installs. If a step fails, nothing changes.")));
      } else if (r.available) {
        left.push(h("div", { class: "set-big", text: "ONISM " + (u.latest || u.local) + " is ready" }),
          note("You have " + u.current + ". " + (u.behind ? u.behind + " new change" + (u.behind > 1 ? "s" : "") + " on " + u.branch + ". " : "") + "Update now downloads it, runs the tests, backs up your data and installs. If a step fails, nothing changes."));
      } else if (u.dirty || u.ahead) {
        left.push(h("div", { class: "set-big", text: u.behind ? "A new version is out" : "Up to date" }),
          note((u.dirty ? "The source folder has uncommitted changes" : "The source folder has " + u.ahead + " commit(s) not pushed") + " (" + u.src + "), so ONISM won't update it by itself. Commit and push, or update with git there."));
      } else {
        left.push(h("div", { class: "set-big", text: "Up to date" }), note("ONISM " + u.current + " · checked " + (u.checked ? rel(new Date(u.checked * 1000).toISOString()) : "never") + ". ONISM checks every few hours and tells you when there's a new version."));
      }
      const btns = h("div", { class: "pl-btns" });
      if (!live && r.available && r.app) btns.append(h("button", { type: "button", class: "btn btn-sm btn-primary", text: "Download", onclick: () => getRelease(u.url) }));
      else if (!live && r.available && !r.blocked && !r.restart) btns.append(h("button", { type: "button", class: "btn btn-sm btn-primary", text: "Update now", onclick: (e) => start(e.currentTarget) }));
      if (!live && r.on !== false) btns.append(h("button", { type: "button", class: "btn btn-sm btn-ghost", text: "Check now", onclick: (e) => { e.currentTarget.classList.add("busy"); load(true); } }));
      const on = r.on !== false;
      if (!live) btns.append(h("button", { type: "button", class: "btn btn-sm btn-ghost", "aria-pressed": String(on), text: "Check for updates: " + (on ? "on" : "off"), onclick: async (e) => {
        e.currentTarget.classList.add("busy");
        try { await api("/api/x/update/setting", { on: !on }); } catch (err) { fail(err); }
        load(false);
      } }));
      box.replaceChildren(h("div", null, ...left), btns);
    };
    const load = (check) => api("/api/x/update/status" + (check ? "?check=1" : "")).then(paint).catch((e) => box.replaceChildren(h("div", { class: "set-note warn", text: "Couldn't check: " + (e.message || e) })));
    let before = "";
    const poll = async () => {
      if (!box.isConnected) return;
      try {
        const st = await api("/api/state");
        if (before && st.version && st.version !== before) { S.state = st; toast("Updated to ONISM " + st.version); buzz("success"); renderSettings(); return; }
        await load(false);
      } catch { timer = setTimeout(poll, 2500); } // restarting: try again
    };
    const start = async (b) => {
      b.classList.add("busy");
      try {
        before = (S.state || {}).version || "";
        await api("/api/x/update/run", {});
        S.updateShown = true;
        timer = setTimeout(poll, 1200);
        paint({ on: true, info: {}, running: true, run: { steps: [], state: "running" } });
      } catch (e) { fail(e); b.classList.remove("busy"); }
    };
    load(false);
    return box;
  }

  // Settings → Your computers: which server items are your own laptops.
  // Only those get Shut down (on their page and card in SSH).
  function yourComputers() {
    const box = h("div", { class: "pl-list" }, h("div", { class: "set-note", text: "Loading…" }));
    const fval = (it, k) => ((it.fields || []).find((f) => f.k === k && !f.secret) || {}).v || "";
    const paint = (items) => {
      if (!items.length) { box.replaceChildren(h("div", { class: "card set-card" }, h("div", { class: "set-note", text: "No computers yet. Add one in the SSH tab (as a server), then mark it here." }))); return; }
      const mine = (it) => fval(it, "personal") === "on";
      const looks = (it) => ["laptop", "desktop"].includes(fval(it, "icon") || autoIcon(it));
      items.sort((a, b) => (mine(b) - mine(a)) || (looks(b) - looks(a)) || a.title.localeCompare(b.title));
      const shown = showAll ? items : items.filter((it, i) => mine(it) || looks(it) || i < 3);
      const more = items.length - shown.length;
      box.replaceChildren(h("div", { class: "set-note your-pc-note", text: "Mark the computers that are yours (your laptops, not servers). Only those get a Shut down button in SSH, so you can turn one off when Claude's work is done. ONISM checks what's still running first." }),
        ...shown.map((it) => {
          const on = mine(it);
          const tog = h("button", { type: "button", class: "btn btn-sm " + (on ? "btn-ghost" : "btn-light"), text: on ? "Yours ✓" : "Mark as mine", "aria-pressed": String(on), title: on ? "Tap to unmark" : "",
            onclick: async () => {
              tog.classList.add("busy");
              try {
                const r = await api("/api/server/field", { id: it.id, k: "personal", v: on ? "" : "on" });
                const i = items.findIndex((x) => x.id === it.id); if (i >= 0 && r.item) items[i] = r.item;
                toast(it.title + (on ? " is no longer marked as yours" : " is marked as yours: Shut down is on its page in SSH"));
                if (window.OnismServers && window.OnismServers.load) window.OnismServers.load().catch(() => {});
                paint(items);
              } catch (e) { fail(e); tog.classList.remove("busy"); }
            } });
          return h("div", { class: "card set-card your-pc" + (on ? " on" : "") }, badge(it),
            h("div", { class: "row-main" }, h("div", { class: "row-title", text: it.title }),
              h("div", { class: "row-sub", text: on ? "Shut down is on its page" : looks(it) ? "Looks like a laptop" : "Server" })),
            tog);
        }),
        more > 0 ? h("button", { type: "button", class: "btn btn-sm btn-ghost", text: "Show all " + items.length, onclick: () => { showAll = true; paint(items); } }) : null);
    };
    let showAll = false;
    api("/api/items?type=server&all=1").then((r) => paint((r.items || []).filter((x) => !x.archived)))
      .catch((e) => box.replaceChildren(h("div", { class: "set-note warn", text: "Couldn't load your computers: " + (e.message || e) })));
    return box;
  }

  // Settings → Advanced: what nobody needs to start with. Open or closed is
  // remembered on this device.
  const advOpen = () => !!S.plOpen || store(() => localStorage.getItem("onism.advanced")) === "1";
  function advancedSection(st) {
    const on = advOpen();
    const head = h("button", { type: "button", class: "card set-card tool-row adv-row" + (on ? " open" : ""), "aria-expanded": String(on), onclick: () => {
      S.plOpen = null;
      store(() => localStorage.setItem("onism.advanced", on ? "0" : "1"));
      const sc = scrollBox(), y = sc.scrollTop;
      renderSettings(); sc.scrollTop = y;
    } }, h("div", null, h("div", { class: "set-big", text: "Places, your computers, this device" }),
      h("div", { class: "set-note", text: "ONISM works fine without touching these." })), icon("chev"));
    const out = [h("div", { class: "label set-h", text: "Advanced" }), head];
    if (!on) return out;
    const cmd = (c, note) => h("div", { class: "adv-cmd" }, h("code", { text: c }), h("span", { class: "set-note", text: note }));
    out.push(...placesSection(),
      h("div", { class: "label set-h", text: "Your computers" }), yourComputers(),
      h("div", { class: "label set-h", text: "This device" }),
      h("div", { class: "card set-card" }, h("div", null,
        h("div", { class: "set-big mono", text: st.device || "" }),
        h("div", { class: "set-note", text: "Locks after " + (st.lock_minutes || 15) + " minutes without use." + (st.app ? " Reminders arrive as notifications even while locked." : "") }))),
      h("div", { class: "label set-h", text: "In a terminal" }),
      h("p", { class: "set-note", text: "Rarely needed, so they have no button" + (st.app ? ". They run on a computer that syncs with this phone." : ".") }),
      h("div", { class: "card adv-cmds" },
        cmd("onism passwd", "Change your passphrase."),
        cmd("onism ws add production --group high", "A group: a workspace with its own passphrase, for logins that need extra care."),
        cmd("onism rekey work", "Give a workspace a new key. Old versions of its passwords can't be read any more."),
        cmd("~/.config/vault/config.toml", "This computer's settings: short names for places ([alias]), the editor, the lock time.")));
    return out;
  }
  // Settings → Sync: connect this device to a bucket (or change the keys).
  function syncPage() {
    const on = ((S.state || {}).sync || {}).configured;
    const msg = h("p", { class: "lock-msg", role: "alert" });
    const form = h("form", { class: "setup-form" },
      h("p", { class: "set-note", text: on ? "Sync is on. Fill this in again only if you made a new token or moved to another bucket." : "Sync keeps your phone and computers the same. It goes through a storage space of your own at Cloudflare, called a bucket." }),
      ...r2Steps(false), msg,
      h("button", { type: "submit", class: "btn btn-primary btn-block", text: on ? "Save" : "Connect sync" }));
    onSetup(form, msg, async (d) => {
      const r = await api("/api/remote", d);
      S.state = r.state || S.state;
      toast(r.error ? "Connected · first sync failed: " + r.error : "Sync is on" + (r.pushed + r.pulled ? " · ↑" + r.pushed + " ↓" + r.pulled : ""), { red: !!r.error });
      S.setView = "";
      await loadPlaces(true);
      renderSettings(); renderTop();
    });
    return [form];
  }
  async function licencesPage() {
    const r = await fetch("/third_party.md", { cache: "no-cache" });
    // Its links to files of the source code go to GitHub.
    const text = r.ok ? (await r.text()).replace(/^# .*\n/, "").replace(/\]\((?!https?:|#)([^)]+)\)/g, (_, p) => "](" + SOURCE_URL + "/blob/master/" + p + ")") : "";
    const full = h("pre", { class: "licence-text" });
    const gpl = h("details", { class: "licence" }, h("summary", { text: "The GNU GPL, version 3: full text" }), full);
    gpl.addEventListener("toggle", async () => {
      if (!gpl.open || full.textContent) return;
      try { const l = await fetch("/license.txt"); full.textContent = l.ok ? await l.text() : "The text could not be loaded."; } catch { full.textContent = "The text could not be loaded."; }
    });
    return [gpl, text ? mdNode(text, "guide") : h("p", { class: "set-note", text: "The list could not be loaded." })];
  }

  function renderSettings() {
    if (S.setView) return renderTool(S.setView);
    const st = S.state || {};
    const sync = st.sync || {};
    const parts = [h("h1", { class: "item-title doto", text: "Settings" })];

    parts.push(h("div", { class: "label set-h", text: "Sync" }));
    if (sync.configured) {
      const now = h("button", { type: "button", class: "btn btn-light btn-sm", text: "Sync now" });
      now.addEventListener("click", async () => {
        now.classList.add("busy");
        try { const r = await api("/api/sync", {}); toast(r.error ? "Sync failed · " + r.error : "Synced · ↑" + r.pushed + " ↓" + r.pulled, { red: !!r.error }); await refreshState(); renderSettings(); }
        catch (e) { fail(e); now.classList.remove("busy"); }
      });
      parts.push(h("div", { class: "card set-card" },
        h("div", null,
          h("div", { class: "set-big", text: sync.last_sync ? "Synced " + rel(sync.last_sync) : "Never synced" }),
          sync.error ? h("div", { class: "set-err", text: sync.error }) : h("div", { class: "set-note", text: "Every " + (st.app ? 15 : 5) + " minutes in the background, and after each change." })),
        now),
        h("p", { class: "set-note" }, "Another phone or computer? Install ONISM there and choose “I already use ONISM on another device”. ",
          h("button", { type: "button", class: "text-btn", text: "Change the sync details", onclick: () => { S.setView = "sync"; renderSettings(); } })));
    } else {
      parts.push(h("div", { class: "card set-card" },
        h("div", null, h("div", { class: "set-big", text: "Only on this device" }),
          h("div", { class: "set-note", text: "Connect sync to have the same items on your phone and computers, through storage of your own. Free for most people, about ten minutes to set up." })),
        h("button", { type: "button", class: "btn btn-light btn-sm", text: "Set up", onclick: () => { S.setView = "sync"; renderSettings(); } })));
    }

    parts.push(h("div", { class: "label set-h", text: "Tools" }), h("div", { class: "pl-list" },
      toolRow("Trash", "Bring back what you deleted (30 days)", "trash"),
      toolRow("Backups", "Daily, automatic; restore any time", "backups"),
      toolRow("Password health", "Weak, reused and old passwords", "health"),
      toolRow("Calendar", "Meetings and reminders in your calendar app", "calendar"),
      toolRow("Import", "Google Keep, Bitwarden, text files", "import")));
    parts.push(...appearanceSection());

    if (st.app && NV() && NV().addWidget) {
      parts.push(h("div", { class: "label set-h", text: "Home screen" }),
        h("div", { class: "card set-card" },
          h("div", null, h("div", { class: "set-big", text: "Widget" }), h("div", { class: "set-note", text: "Next meeting or reminder, with + Note and + Remind buttons." })),
          h("button", { type: "button", class: "btn btn-light btn-sm", text: "Add", onclick: () => { if (!NV().addWidget()) toast("Long-press the home screen → Widgets → ONISM"); } })));
    }
    if (st.app && NV() && NV().glyphSupported && NV().glyphSupported()) {
      const on = NV().glyphEnabled();
      const tog = h("button", { type: "button", class: "btn btn-sm " + (on ? "btn-ghost" : "btn-light"), text: on ? "Turn off" : "Turn on",
        onclick: () => { NV().setGlyph(!on); toast("Glyph lights " + (on ? "off" : "on")); renderSettings(); } });
      parts.push(h("div", { class: "label set-h", text: "Glyph lights" }),
        h("div", { class: "card set-card" }, h("div", null,
          h("div", { class: "set-big", text: on ? "On" : "Off" }),
          h("div", { class: "set-note", text: "The lights blink when a reminder or meeting arrives while ONISM is open (Nothing allows the lights only for the app on screen)." })), tog),
        on ? (() => {
          const cd = NV().glyphCountdown ? NV().glyphCountdown() : false;
          return h("div", { class: "card set-card" }, h("div", null,
            h("div", { class: "set-big", text: "Countdown before meetings · " + (cd ? "on" : "off") }),
            h("div", { class: "set-note", text: "From 10 minutes before a meeting, the light bar empties as it gets closer, then blinks when it starts. Keep ONISM open (e.g. on the TODAY screen)." })),
            h("button", { type: "button", class: "btn btn-sm " + (cd ? "btn-ghost" : "btn-light"), text: cd ? "Turn off" : "Turn on",
              onclick: () => { NV().setGlyphCountdown(!cd); toast("Meeting countdown " + (cd ? "off" : "on")); renderSettings(); } }));
        })() : null,
        on ? h("div", { class: "pl-btns" },
          h("button", { type: "button", class: "btn btn-light btn-sm", text: "Test lights", onclick: () => { NV().glyphTest(); toast("Blinking… nothing? See the note below"); } }),
          h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Phone settings", onclick: () => NV().openGlyphSettings() })) : null,
        h("p", { class: "set-note", text: "For reminders while ONISM is closed: phone Settings → Glyph Interface → Notifications, and turn on ONISM. If Test lights does nothing, the phone needs Glyph debug mode once (from a computer): adb shell settings put global nt_glyph_interface_debug_enable 1" }));
    }
    if (st.app && bioCan()) {
      parts.push(h("div", { class: "label set-h", text: "Fingerprint" }));
      if (bioOn()) {
        parts.push(h("div", { class: "card set-card" },
          h("div", null, h("div", { class: "set-big", text: "On" }), h("div", { class: "set-note", text: "Unlock with your fingerprint. Your passphrase is kept encrypted by the phone's secure hardware." })),
          h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Turn off", onclick: () => { NV().bioDisable(); toast("Fingerprint unlock is off"); renderSettings(); } })));
      } else {
        const pass = h("input", { class: "field", type: "password", placeholder: "Your passphrase", autocomplete: "current-password", "aria-label": "Passphrase" });
        const msg = h("p", { class: "lock-msg", role: "alert" });
        const form = h("form", { class: "setup-form" },
          h("p", { class: "set-note", text: "Type your passphrase once, then touch the sensor. After that, the fingerprint unlocks ONISM." }),
          pass, msg, h("button", { type: "submit", class: "btn btn-primary btn-block", text: "Turn on fingerprint" }));
        form.addEventListener("submit", async (ev) => {
          ev.preventDefault();
          if (!pass.value) return;
          try { await api("/api/unlock", { passphrase: pass.value }); NV().bioEnable(pass.value); pass.value = ""; msg.textContent = ""; }
          catch (e) { msg.textContent = e.code === "wrong_passphrase" ? "Wrong passphrase" : e.message; }
        });
        parts.push(form);
      }
    }

    if (st.app && NV() && NV().autofillSupported && NV().autofillSupported()) {
      const on = NV().autofillEnabled();
      parts.push(h("div", { class: "label set-h", text: "Autofill" }),
        h("div", { class: "card set-card" },
          h("div", null,
            h("div", { class: "set-big", text: on ? "On" : "Off" }),
            h("div", { class: "set-note", text: on
              ? "Your logins show above the keyboard and under username and password boxes, in apps and in Chrome. Nothing is filled until you tap one."
              : "Fill your logins and 2FA codes into other apps and websites from the keyboard. Choose ONISM as the phone's autofill service." })),
          h("button", { type: "button", class: "btn btn-sm " + (on ? "btn-ghost" : "btn-light"), text: on ? "Change" : "Turn on", onclick: () => NV().openAutofillSettings() })),
        on && NV().autofillLast ? h("p", { class: "set-note mono", text: "Last login screen: " + (NV().autofillLast() || "none yet. Tap a username box in another app, then come back here.") }) : null,
        h("p", { class: "set-note", text: "Chrome: open Chrome → ⋮ → Settings → Autofill services, pick “Autofill using another service”, then close and reopen Chrome. Without it Chrome never asks ONISM, so nothing is offered or saved there." }),
        NV().openChrome ? h("div", { class: "pl-btns" }, h("button", { type: "button", class: "btn btn-light btn-sm", text: "Open Chrome", onclick: () => { if (!NV().openChrome()) toast("Chrome isn't installed"); } })) : null,
        h("p", { class: "set-note", text: "A login is offered on its own website and its subdomains, in apps you confirmed, and for well-known sites (Gmail, Facebook, GitHub…) on all of that site's addresses and apps. When you sign in with a new password, Android asks “Save to ONISM?”, also when the email and password are on two screens. On Android 14+ a tap on Save saves it straight away and a notification confirms it (or asks, for a changed password or when ONISM is locked)." }));
    }

    const relBtn = h("a", { class: "btn btn-light btn-sm", href: RELEASES_URL, target: "_blank", rel: "noopener noreferrer", text: st.app ? "Get new version" : "Releases" });
    parts.push(h("div", { class: "label set-h", text: "App" }),
      h("div", { class: "card set-card" },
        h("div", null, h("div", { class: "set-big", text: "ONISM " + (st.version || "") }), h("div", { class: "set-note mono", text: "build " + (st.build || "dev") }),
          h("div", { class: "set-note", text: st.app ? "Opens the download page. Install onism.apk over this one: your data stays." : "New versions, also for the phone, are on the download page." })),
        relBtn),
      updateCard(),
      h("div", { class: "card set-card" },
        h("div", null, h("div", { class: "set-big", text: "GPL-3.0, source code" }), h("div", { class: "set-note", text: "Free and open: anyone may read, change and share it." })),
        extLink("GitHub", SOURCE_URL, "btn btn-light btn-sm")),
      toolRow("Open source licences", "The work of others that ONISM is built on", "licences"));
    parts.push(...advancedSection(st));
    // A row of the sections at the top (it stays in sight while scrolling):
    // one tap to Sync, Fingerprint or Your computers on a long page.
    const heads = parts.filter((p) => p && p.classList && p.classList.contains("set-h"));
    const index = h("nav", { class: "chips scroll-x set-index", "aria-label": "Settings sections" },
      heads.map((hd, i) => { hd.id = "set-sec-" + i; return h("button", { type: "button", class: "chip lc", text: hd.textContent, onclick: () => hd.scrollIntoView({ behavior: calm() ? "auto" : "smooth", block: "start" }) }); }));
    parts.splice(1, 0, index);
    $("sheet-body").replaceChildren(...parts.filter((p) => p != null && p !== false));
  }
  $("settings-btn").addEventListener("click", openSettings);
  $("gate-retry").addEventListener("click", boot);
  $("lock-now").addEventListener("click", async () => {
    try { S.state = await api("/api/lock", {}); } catch (e) { if (e.status !== 423) return fail(e); }
    S.resume = { view: S.view, item: null };
    S.manualLock = true; // locked on purpose: wait for a tap, don't pop the fingerprint prompt
    showLock();
  });

  // ---------- top bar / sync ----------
  function renderTop() {
    const sync = S.state && S.state.sync;
    const b = $("sync-btn");
    b.hidden = !(sync && sync.configured);
    if (b.hidden) return;
    const when = sync.last_sync ? rel(sync.last_sync).replace(" ago", "") : "";
    // One short word next to the icon: "Now", "5M", "2H". The icon says sync.
    $("sync-text").textContent = when || "Sync";
    b.title = when ? "Synced " + when + " ago · tap to sync now" : "Sync now";
    $("sync-err").hidden = !sync.error;
    b.title = sync.error ? "Last sync failed: " + sync.error : sync.last_sync ? "Last sync " + rel(sync.last_sync) : "Never synced";
  }
  $("sync-btn").addEventListener("click", async () => {
    const b = $("sync-btn");
    if (b.classList.contains("spin")) return;
    b.classList.add("spin");
    try {
      const r = await api("/api/sync", {});
      if (r.error) toast("Sync failed · " + r.error, { red: true });
      else toast("Synced · ↑" + (r.pushed || 0) + " ↓" + (r.pulled || 0));
      await refreshState();
      refreshView();
    } catch (e) { fail(e); }
    finally { b.classList.remove("spin"); }
  });

  // ---------- tabs ----------
  const LOADERS = { today: loadToday, days: loadDays, search: loadLibrary, add: loadAdd, servers: () => window.OnismServers && window.OnismServers.load() };
  function show(view, force) {
    if (!LOADERS[view]) view = "today";
    const same = S.view === view && !force;
    S.view = view;
    for (const v of document.querySelectorAll(".view")) v.hidden = v.dataset.view !== view;
    for (const t of document.querySelectorAll(".tab")) {
      if (t.dataset.tab === view) t.setAttribute("aria-current", "page"); else t.removeAttribute("aria-current");
    }
    if (!same) {
      window.scrollTo(0, 0);
      // Rows step in once when a view opens (not on every refresh).
      const v = document.querySelector('.view[data-view="' + view + '"]');
      if (v && !calm()) { v.classList.add("entering"); clearTimeout(v._enter); v._enter = setTimeout(() => v.classList.remove("entering"), 700); }
    }
    LOADERS[view]();
    // On touch screens the keyboard would cover the library; focus on desktop only.
    if (view === "search" && canAutoFocus()) setTimeout(() => $("q").focus(), 30);
  }
  function refreshView() { if (!$("app").hidden) LOADERS[S.view](); }
  for (const t of document.querySelectorAll(".tab")) t.addEventListener("click", () => {
    // A docked item belongs to the list it was opened from.
    if (S.sheetId && docked()) { if (keepEdit()) return; closeSheet(); }
    show(t.dataset.tab);
  });

  // ---------- the icon tile in front of an item ----------
  const TYPE_ICON = { note: "note", meeting: "meeting", login: "key", server: "server", env: "env", reminder: "reminder", link: "link", sshkey: "key", snippet: "code" };
  function glyph(it) {
    const g = icon(TYPE_ICON[it.type] || "note", "glyph");
    g.title = typeLabel(it.type);
    return g;
  }
  // The picture beside an item's name: the icon and colour chosen for it,
  // else a guess from a server's name, else the first letter (logins) or the
  // type's icon.
  function autoIcon(it) {
    if (it.type !== "server") return "";
    const t = (it.title || "").toLowerCase();
    for (const [re, ic] of [[/laptop|notebook|omen|victus|thinkpad|macbook|pavilion|zenbook/, "laptop"], [/\bpc\b|desktop|workstation|tower/, "desktop"],
      [/phone|pixel|android|termux/, "phone"], [/\bpi\b|raspberry|arduino|esp32/, "chip"], [/\bdb\b|sql|postgres|mongo|redis|maria|database/, "database"],
      [/home|house/, "home"], [/office|work\b/, "briefcase"], [/router|gateway|wifi|vpn/, "wifi"], [/shop|store|commerce/, "cart"],
      [/web|site|www|nginx|blog|portfolio/, "globe"], [/cloud|aws|vps|droplet|azure|gcp|hetzner/, "cloud"]]) if (re.test(t)) return ic;
    return "server";
  }
  function badge(it, opt) {
    const chosen = fieldV(it, "icon"), ic = ICONS[chosen] ? chosen : ((opt && opt.auto) || autoIcon(it));
    const ch = ((it.title || "").replace(/^[^\p{L}\p{N}]+/u, "")[0] || "").toUpperCase();
    let g, named = false;
    if (ic) { g = icon(ic, "glyph tint"); named = !chosen && it.type === "server"; }
    else if (ch && it.type === "login") { g = h("span", { class: "glyph letter tint", "aria-hidden": "true" }, h("b", { text: ch })); named = true; }
    else g = glyph(it);
    g.title = typeLabel(it.type);
    const col = TINTS[fieldV(it, "color")] || (named ? nameTint(it.title) : "");
    if (col) { g.classList.add("tint"); g.style.setProperty("--tint", col); }
    if (opt && opt.cls) g.className += " " + opt.cls;
    return g;
  }
  const LOOK_KEYS = new Set(["icon", "color"]);
  const fieldV = (it, k) => ((it.fields || []).find((f) => f.k === k && !f.secret) || {}).v || "";

  // ---------- words people see ----------
  // The stored names stay short (login, env, pass); lists and pages use
  // the same words as ADD and the guide.
  const TYPE_LABEL = { note: "note", meeting: "meeting", login: "login", server: "server", env: "secret key", reminder: "reminder", link: "link", sshkey: "SSH key", snippet: "snippet" };
  const typeLabel = (t) => TYPE_LABEL[t] || t || "";
  const FIELD_LABEL = {
    user: "Username", username: "Username", login: "Username", email: "Email", pass: "Password", password: "Password", passwd: "Password", pw: "Password",
    url: "Website", site: "Website", website: "Website", uri: "Address", app: "App", with: "With", host: "Host", port: "Port", ip: "IP address",
    totp: "2FA key", otp: "2FA key", value: "Value", secret: "Secret", token: "Token", key: "Key", apikey: "API key", api_key: "API key", pin: "PIN",
    private_key: "Private key", identity: "SSH key", hostkey: "Server identity", path: "Path", db: "Database", key_id: "Key ID", phone: "Phone",
    renew: "Repeats", amount: "Amount", remind: "Notice", domain: "Domain", dir: "Folder", claude_dir: "Claude folder", forwards: "Port forwards",
  };
  function fieldLabel(k) {
    const key = String(k || "");
    if (FIELD_LABEL[key.toLowerCase()]) return FIELD_LABEL[key.toLowerCase()];
    const m = key.match(/^(url|site|website)(\d+)$/i); // the extra addresses autofill learned
    if (m) return "Website " + m[2];
    const t = key.replace(/[_-]+/g, " ").trim();
    return t ? t.charAt(0).toUpperCase() + t.slice(1) : key;
  }
  // A day's work log is stored as "2026-12-17 · mobileapp log"; it reads as
  // "Work log · Thu 17 Dec" (the place shows beside it anyway).
  function displayTitle(it) {
    const t = (it && it.title) || "";
    const m = t.match(/^(\d{4})-(\d{2})-(\d{2}) · .+ log$/);
    if (m && (it.tags || []).includes("log")) {
      const d = new Date(+m[1], +m[2] - 1, +m[3]);
      const l = dayLabel(d);
      return "Work log · " + (l === "Today" || l === "Yesterday" ? l : DAYS[d.getDay()] + " " + d.getDate() + " " + MONTHS[d.getMonth()] + (d.getFullYear() !== new Date().getFullYear() ? " " + d.getFullYear() : ""));
    }
    return t || "(untitled)";
  }
  // The weekday and date after a relative day: "Tomorrow · Fri 18 Dec".
  function dayFull(d) {
    if (!d) return "";
    const l = dayLabel(d), date = DAYS[d.getDay()] + " " + d.getDate() + " " + MONTHS[d.getMonth()];
    return /^\d/.test(l) ? date : l === DAYS[d.getDay()] ? date : l + " · " + date;
  }
  // A letter badge gets a colour from its name, so Gmail and GitHub differ
  // at a glance and every device agrees.
  // Twenty-four hues 15° apart, picked by a hash of the name.
  function nameTint(name) {
    let n = 2166136261;
    for (const ch of String(name || "").toLowerCase()) n = Math.imul(n ^ ch.codePointAt(0), 16777619) >>> 0;
    return "hsl(" + (n % 24) * 15 + " 64% 52%)";
  }

  // ---------- rows ----------
  function tasksLabel(it) {
    const all = (it.tasks_open || 0) + (it.tasks_done || 0);
    return all ? (it.tasks_done || 0) + "/" + all : "";
  }
  // One meaning per column: the right side always says when the item was
  // last changed (or added, when the list is sorted that way); a time an
  // item is due shows in its second line, with a clock.
  function itemRow(it, compact, opt) {
    const stamp = opt && opt.created ? it.created || it.updated : it.updated;
    const side = h("span", { class: "row-side", text: rel(stamp) });
    const dueOn = it.due && !it.done;
    const tasks = tasksLabel(it);
    // Which account: two logins on one site differ by their username.
    const who = it.type === "login" ? fieldV(it, "user") : it.type === "server" ? fieldV(it, "host") : "";
    return h("button", { type: "button", class: "row" + (compact ? " compact" : "") + (it.done ? " done" : "") + (it.snippet && !compact ? " tall" : ""), onclick: () => openItem(it.id) },
      badge(it),
      h("span", { class: "row-main" },
        h("div", { class: "row-title" }, it.pinned ? h("span", { class: "pin-mark", "aria-label": "pinned" }, icon("pin")) : null, displayTitle(it)),
        it.snippet && !compact ? h("div", { class: "row-snip", text: it.snippet }) : null,
        h("div", { class: "row-sub" },
          h("span", { class: "type-tag", text: it.archived ? typeLabel(it.type) + " · archived" : typeLabel(it.type) }),
          h("span", { class: "sep", text: "·" }),
          dueOn ? h("span", { class: "row-due" + (it.overdue ? " red" : ""), title: it.overdue ? "Overdue" : "Due" }, icon("clock"), dueShort(it.due)) : null,
          dueOn ? h("span", { class: "sep", text: "·" }) : null,
          who ? h("span", { class: "row-who", text: who }) : null,
          who ? h("span", { class: "sep", text: "·" }) : null,
          pcDot(it.where), it.where ? h("span", { class: "row-where", text: it.where }) : null,
          (it.files || []).length ? h("span", { class: "sep", text: "·" }) : null,
          (it.files || []).length ? h("span", { class: "clip-mark" }, icon("clip"), String(it.files.length)) : null,
          tasks ? h("span", { class: "sep", text: "·" }) : null,
          tasks ? h("span", { class: "tasks" + (it.tasks_open ? "" : " all"), text: "✓ " + tasks }) : null)),
      side);
  }
  // A meeting as a card: start time, title, who, and how far away.
  function meetCard(it) {
    const d = parseTime(it.due);
    const withF = (it.fields || []).find((f) => f.k === "with");
    const now = Date.now(), t = d ? d.getTime() : 0;
    const on = d && t <= now && now < t + 3600e3; // on for an hour after it starts
    const past = d && now >= t + 3600e3;
    const away = on ? "Now" : past ? "Over" : d ? dayLabel(d) : "";
    return h("button", { type: "button", class: "rem meet" + (on ? " on" : "") + (past ? " past" : ""), onclick: () => openItem(it.id) },
      h("div", { class: "rem-when" },
        h("span", { class: "doto rem-time" }, timeNode(d)),
        h("span", { class: "label rem-day" + (on ? " red" : ""), text: away })),
      h("div", { class: "rem-main" },
        h("div", { class: "rem-title", text: it.title || "(untitled)" }),
        h("div", { class: "rem-where" }, pcDot(it.where), [withF && withF.v ? "with " + withF.v : "", "@" + (it.where || "")].filter(Boolean).join("  ·  "))),
      h("span", { class: "meet-badge label", text: tasksLabel(it) ? "✓ " + tasksLabel(it) : "Meet" }));
  }

  // ---------- TODAY ----------
  let todayBusy = false;
  async function loadToday() {
    if (todayBusy) return;
    todayBusy = true;
    if (!$("due-list").children.length && !$("recent-list").children.length) {
      $("due-list").replaceChildren(h("div", { class: "skeleton" }));
    }
    try { renderToday(await api("/api/today")); }
    catch (e) { $("due-list").replaceChildren(); fail(e); }
    finally { todayBusy = false; }
  }
  function renderToday(d) {
    const due = d.due || [], logs = d.logs || [], recent = d.recent || [];
    // "2 coming up · 1 late": the late ones are part of the Due list, so
    // they are counted once, not twice. A tap goes to the list.
    const over = due.filter((x) => x.overdue).length, soon = due.length - over;
    const meets = d.meetings || [];
    const goTo = (id) => () => { const el = $(id); if (el && !el.hidden) el.scrollIntoView({ behavior: calm() ? "auto" : "smooth", block: "start" }); };
    const stat = (n, text, cls, to) => h("button", { type: "button", class: "today-stat" + (cls ? " " + cls : ""), onclick: goTo(to) }, h("b", { text: String(n) }), " " + text);
    const meetSoon = meets.filter((x) => { const t = parseTime(x.due); return t && dayStart(t) === dayStart(new Date()); }).length;
    $("today-stats").replaceChildren(...[
      over ? stat(over, "late", "hot", "due-h") : null,
      soon ? stat(soon, "coming up", "", "due-h") : null,
      meetSoon ? stat(meetSoon, meetSoon === 1 ? "meeting today" : "meetings today", "", "meet-h") : null,
      !due.length && !meetSoon ? h("span", { class: "today-stat calm" }, icon("check"), " All clear") : null,
    ].filter(Boolean));

    const pins = d.pinned || [];
    $("pin-h").hidden = !pins.length;
    $("pin-list").hidden = !pins.length;
    $("pin-list").replaceChildren(...pins.map((it) => itemRow(it, true)));

    $("due-list").replaceChildren(...(due.length ? due.map(remCard) : [h("div", { class: "empty" }, h("span", { class: "dot sm" }), "Nothing due. Enjoy the quiet.")]));

    $("log-count").textContent = logs.length > 1 ? String(logs.length) : "";
    $("log-list").replaceChildren(...(logs.length ? logs.map(logCard) : [logCard(null)]));

    $("recent-list").replaceChildren(...(recent.length ? recent.map((it) => itemRow(it, true))
      : [emptyState("Nothing saved yet. The notes, passwords and reminders you add show up here.", "Add something", () => show("add"))]));

    if (window.OnismRenewals) window.OnismRenewals.today(d);
    morningCard(d.summary);

    $("meet-h").hidden = !meets.length;
    $("meet-count").textContent = meets.length > 1 ? String(meets.length) : "";
    $("meet-list").replaceChildren(...meets.map(meetCard));
  }
  // The morning summary (until 2 PM): overnight trouble, Claude's work and
  // what today holds. Closing it hides it for the day on this device.
  const MORNING_ICON = { claude: "spark", trouble: "server", down: "server", expiry: "shield", meeting: "meeting", due: "reminder", late: "clock", renewal: "refresh" };
  function morningCard(s) {
    const box = $("morning-box");
    if (!box) return;
    if (!s || s.empty || store(() => localStorage.getItem("onism.morning.closed")) === s.date) { box.replaceChildren(); return; }
    const close = h("button", { type: "button", class: "btn btn-sm btn-ghost morning-x", "aria-label": "Hide for today", title: "Hide for today",
      onclick: () => { store(() => localStorage.setItem("onism.morning.closed", s.date)); box.replaceChildren(); } }, icon("x"));
    box.replaceChildren(h("div", { class: "widget morning" },
      h("div", { class: "morning-head" }, h("span", { class: "label", text: "This morning" }), close),
      h("ul", { class: "morning-list" }, ...s.lines.map((l) => h("li", { class: "morning-" + l.kind + (l.kind === "down" ? " red" : "") },
        icon(MORNING_ICON[l.kind] || "bell"), h("span", { text: l.text }))))));
  }
  function remCard(it) {
    const d = parseTime(it.due);
    const card = h("div", { class: "rem" + (it.overdue && !it.done ? " overdue" : "") + (it.done ? " done" : "") });
    const check = h("button", { type: "button", class: "check" + (it.done ? " on" : ""), "aria-label": (it.done ? "Done: " : "Mark done: ") + (it.title || "") }, icon("check"));
    check.addEventListener("click", () => { if (it.done) openItem(it.id); else markDone(it, card, check); });
    card.append(
      h("div", { class: "rem-when" },
        h("span", { class: "doto rem-time" }, timeNode(d)),
        h("span", { class: "label rem-day", text: it.overdue ? lateLabel(d) : d ? dayLabel(d) : "" })),
      h("div", { class: "rem-main", role: "button", tabindex: "0", onclick: () => openItem(it.id), onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openItem(it.id); } } },
        h("div", { class: "rem-title", text: it.title || "(untitled)" }),
        h("div", { class: "rem-where" }, pcDot(it.where), it.where || "")),
      check);
    return card;
  }
  async function markDone(it, card, check) {
    if (check) check.classList.add("on");
    try {
      const res = await api("/api/done", { id: it.id, undo: false, due: it.due });
      if (card) { card.style.transition = "opacity .25s"; card.style.opacity = ".3"; }
      if (res.stale) { toast((it.title || "") + " was already moved to its next date"); setTimeout(refreshView, 350); return; }
      // A renewal that comes back moved to its next date: undo puts the date back.
      toast(res.renewed ? (it.title || "") + " · next " + new Date(res.next).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }) : "Done · " + (it.title || ""), {
        action: "Undo",
        onAction: async () => {
          try {
            await api("/api/done", { id: it.id, undo: true, prev: res.renewed ? res.prev : undefined });
            toast("Restored · " + (it.title || ""));
          }
          catch (e) { fail(e); }
          refreshView();
          if (S.sheetId === it.id) openItem(it.id, true);
        },
      });
      setTimeout(refreshView, 350);
    } catch (e) {
      if (check) check.classList.remove("on");
      fail(e);
    }
  }
  function logCard(it) {
    const body = h("div", { class: "md log-body" });
    if (it) body.innerHTML = md(it.body || "");
    else body.append(h("span", { class: "mute", text: "No log yet today." }));
    const inp = h("input", { class: "field", type: "text", placeholder: "Add to log…", autocomplete: "off", enterkeyhint: "send", "aria-label": "Add to log" });
    const form = h("form", { class: "inline-add" }, inp,
      h("button", { type: "submit", class: "send", "aria-label": "Add" }, icon("send")));
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      let line = inp.value.trim();
      if (!line) return;
      // A line typed on a project's log card goes to that project's log.
      if (it && it.where && !line.startsWith("@")) line = "@" + it.where + " " + line;
      inp.disabled = true;
      try {
        const r = await api("/api/log", { line });
        inp.value = "";
        if (it && r.item && r.item.id === it.id) {
          body.innerHTML = md(r.item.body || "");
        } else {
          await loadToday();
        }
        toast("Logged · " + ((r.item && r.item.where) || ""));
      } catch (e) { fail(e); }
      finally { inp.disabled = false; }
    });
    const where = it ? it.where : (S.ws && S.ws.default) || (S.state && S.state.default) || "";
    return h("div", { class: "card log-card" },
      h("div", { class: "log-head" },
        h("span", { class: "where", text: where ? "@" + where : "" }),
        h("span", { class: "label", text: it ? "Updated " + rel(it.updated) : "Log" })),
      body, form);
  }

  // clock
  function tickClock() {
    const n = new Date();
    const c = $("clock");
    const hm = hm12(n).split(":");
    if (c.dataset.v !== hm.join(":")) {
      c.dataset.v = hm.join(":");
      c.replaceChildren(timeNode(n));
      const hr = n.getHours();
      $("clock-day").textContent = hr < 5 ? "Good night" : hr < 12 ? "Good morning" : hr < 17 ? "Good afternoon" : hr < 22 ? "Good evening" : "Good night";
      $("clock-date").textContent = DAYS_LONG[n.getDay()] + " · " + n.getDate() + " " + MONTHS[n.getMonth()];
      const day = n.toDateString();
      if (tickClock.day && tickClock.day !== day) {
        // A new day: DAYS moves on with it if it still showed the old today.
        const old = ymd(new Date(tickClock.day));
        if (CAL.sel === old) { CAL.sel = ymd(n); CAL.month = new Date(n.getFullYear(), n.getMonth(), 1); if (S.view === "days" && !$("app").hidden && !S.sheetId) loadDays(); }
        if (S.view === "today" && !$("app").hidden) loadToday();
      }
      tickClock.day = day;
    }
    c.classList.toggle("blink", n.getSeconds() % 2 === 1);
    lockClock(n);
  }
  tickClock();
  setInterval(tickClock, 1000);
  setInterval(() => {
    if (document.hidden || $("app").hidden) return;
    BG_UNTIL = Date.now() + 2000;
    renderTop();
    if (S.view === "today" && !S.sheetId) loadToday();
  }, 60000);
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    // Not on ADD: redrawing the form would lose what's typed (e.g. after
    // leaving the app to pick a photo).
    if (!$("app").hidden) { refreshState().then(() => { if (!$("app").hidden && !S.sheetId && S.view !== "add") refreshView(); }); }
  });

  // ---------- DAYS (calendar) ----------
  const ymd = (d) => d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  const fromYmd = (s) => { const [y, m, d] = s.split("-").map(Number); return new Date(y, m - 1, d); };
  const CAL = {
    month: new Date(new Date().getFullYear(), new Date().getMonth(), 1),
    sel: ymd(new Date()),
    mode: store(() => localStorage.getItem("vault.calmode")) === "list" ? "list" : "month",
    days: {}, seq: 0,
  };
  function gridRange() {
    const first = CAL.month;
    const start = new Date(first); start.setDate(1 - ((first.getDay() + 6) % 7)); // Monday
    const last = new Date(first.getFullYear(), first.getMonth() + 1, 0);
    const end = new Date(last); end.setDate(last.getDate() + (6 - ((last.getDay() + 6) % 7)));
    return [start, end];
  }
  async function loadDays() {
    for (const b of $("cal-modes").querySelectorAll("[data-mode]")) b.setAttribute("aria-pressed", String(b.dataset.mode === CAL.mode));
    $("view-days").classList.toggle("is-list", CAL.mode === "list");
    $("cal-month").textContent = MONTHS[CAL.month.getMonth()];
    $("cal-year").textContent = String(CAL.month.getFullYear());
    const [start, end] = gridRange();
    const seq = ++CAL.seq;
    if (!$("cal-grid").children.length) renderGrid();
    try {
      const r = await api("/api/days?from=" + ymd(start) + "&to=" + ymd(end));
      if (seq !== CAL.seq) return;
      CAL.days = {};
      for (const d of r.days || []) CAL.days[d.date] = d;
      renderGrid();
      renderDayPanel();
    } catch (e) { if (seq === CAL.seq) fail(e); }
  }
  function renderGrid() {
    const grid = $("cal-grid");
    grid.hidden = CAL.mode !== "month";
    const [start, end] = gridRange();
    const today = ymd(new Date());
    const cells = ["M", "T", "W", "T", "F", "S", "S"].map((l) => h("span", { class: "cal-dow label", text: l }));
    for (let d = new Date(start); d <= end; d.setDate(d.getDate() + 1)) {
      const key = ymd(d);
      const b = CAL.days[key];
      const meet = b ? b.scheduled.filter((x) => x.type === "meeting").length : 0;
      const rem = b ? b.scheduled.length - meet : 0;
      const notes = b ? b.logs.length + b.added.length : 0;
      const dots = h("span", { class: "cal-dots" });
      for (let i = 0; i < Math.min(meet, 3); i++) dots.append(h("i", { class: "m" }));
      if (rem) dots.append(h("i", { class: "r" }));
      if (notes) dots.append(h("i", { class: "n" }));
      const out = d.getMonth() !== CAL.month.getMonth();
      const label = d.toDateString() + (meet ? ", " + meet + " meeting" + (meet > 1 ? "s" : "") : "") + (rem ? ", " + rem + " reminder" + (rem > 1 ? "s" : "") : "") + (notes ? ", " + notes + " notes" : "");
      cells.push(h("button", {
        type: "button", role: "gridcell", "aria-label": label, "aria-selected": String(key === CAL.sel),
        class: "cal-day" + (out ? " out" : "") + (key === today ? " today" : "") + (key === CAL.sel ? " sel" : "") + (b ? " has" : ""),
        onclick: () => { CAL.sel = key; if (out) { CAL.month = new Date(d.getFullYear(), d.getMonth(), 1); loadDays(); } else { renderGrid(); renderDayPanel(); } },
      }, h("span", { class: "doto cal-n", text: String(d.getDate()) }), dots));
    }
    grid.replaceChildren(...cells);
  }
  function dayTitle(key) {
    const d = fromYmd(key);
    const diff = Math.round((dayStart(d) - dayStart(new Date())) / 864e5);
    const rel = diff === 0 ? " · today" : diff === 1 ? " · tomorrow" : diff === -1 ? " · yesterday" : "";
    return DAYS[d.getDay()] + " " + d.getDate() + " " + MONTHS[d.getMonth()] + rel;
  }
  function dayBlock(key, b, full) {
    const parts = [];
    const head = h("div", { class: "day-head" },
      h("span", { class: "doto day-title", text: dayTitle(key) }),
      full ? h("span", { class: "day-add" },
        h("button", { type: "button", class: "chip lc", onclick: () => prefillEasy("meeting", key + "T10:00") }, icon("plus"), "meeting"),
        h("button", { type: "button", class: "chip lc", onclick: () => prefillEasy("reminder", key + "T09:00") }, icon("plus"), "reminder")) : null);
    parts.push(head);
    if (!b) {
      parts.push(h("div", { class: "empty" }, h("span", { class: "dot sm" }), "Nothing on this day."));
      return parts;
    }
    for (const it of b.scheduled) parts.push(it.type === "meeting" ? meetCard(it) : remCard(it));
    if (b.logs.length) {
      parts.push(h("div", { class: "card rows" }, b.logs.map((it) => logRow(it))));
    }
    if (b.added.length) {
      parts.push(h("div", { class: "label day-sub", text: "Added this day · " + b.added.length }));
      parts.push(h("div", { class: "card rows" }, b.added.map((it) => itemRow(it))));
    }
    return parts;
  }
  function logRow(it) {
    return h("button", { type: "button", class: "row tall", onclick: () => openItem(it.id) },
      icon("clock", "glyph"),
      h("span", { class: "row-main" },
        h("div", { class: "row-title", text: "@" + (it.where || "") }),
        it.snippet ? h("div", { class: "row-snip", text: it.snippet }) : null),
      h("span", { class: "row-side", text: rel(it.updated) }));
  }
  function renderDayPanel() {
    const panel = $("day-panel");
    if (CAL.mode === "month") {
      panel.replaceChildren(...dayBlock(CAL.sel, CAL.days[CAL.sel], true));
      return;
    }
    // List: every day of this month that has something, in order.
    const keys = Object.keys(CAL.days).filter((k) => fromYmd(k).getMonth() === CAL.month.getMonth()).sort();
    if (!keys.length) {
      panel.replaceChildren(h("div", { class: "empty" }, h("span", { class: "dot sm" }), "Nothing this month."));
      return;
    }
    panel.replaceChildren(...keys.map((k) => h("section", { class: "day-sec" + (k === ymd(new Date()) ? " today" : "") }, dayBlock(k, CAL.days[k], false))));
    const t = panel.querySelector(".day-sec.today");
    if (t) t.scrollIntoView({ block: "start" });
  }
  $("cal-prev").addEventListener("click", () => { CAL.month = new Date(CAL.month.getFullYear(), CAL.month.getMonth() - 1, 1); loadDays(); });
  $("cal-next").addEventListener("click", () => { CAL.month = new Date(CAL.month.getFullYear(), CAL.month.getMonth() + 1, 1); loadDays(); });
  $("cal-title").addEventListener("click", () => { const n = new Date(); CAL.month = new Date(n.getFullYear(), n.getMonth(), 1); CAL.sel = ymd(n); loadDays(); });
  for (const b of $("cal-modes").querySelectorAll("[data-mode]")) {
    b.addEventListener("click", () => {
      CAL.mode = b.dataset.mode;
      store(() => localStorage.setItem("vault.calmode", CAL.mode));
      loadDays();
    });
  }

  // ---------- LIBRARY (search + filters) ----------
  // Built for hundreds of items: filters by place, type and tag, groups by
  // date when not searching, and renders in pages.
  const PAGE = 60;
  const LIB = Object.assign({ q: "", type: "", place: "", tag: "", all: false, sort: "updated" },
    store(() => JSON.parse(localStorage.getItem("vault.lib") || "{}")) || {}, { items: [], shown: PAGE, facets: null, seq: 0, timer: 0 });
  function saveLib() {
    const { type, place, tag, all, sort, open } = LIB;
    store(() => localStorage.setItem("vault.lib", JSON.stringify({ type, place, tag, all, sort, open })));
  }
  function chip(label, pressed, onclick, extra) {
    return h("button", { type: "button", class: "chip" + (extra ? " " + extra : ""), "aria-pressed": String(!!pressed), onclick }, label);
  }
  function countChip(label, n, pressed, onclick, extra) {
    return chip([label, n != null ? h("span", { class: "chip-n", text: String(n) }) : null], pressed, onclick, extra);
  }
  function renderFilters() {
    const f = LIB.facets || { places: [], tags: [], types: {}, total: 0 };
    if (LIB.archived && LIB.facets && !f.archived) { LIB.archived = false; saveLib(); setTimeout(runSearch, 0); } // nothing archived any more
    const pick = (key, val) => () => { LIB[key] = LIB[key] === val ? "" : val; LIB.shown = PAGE; saveLib(); renderFilters(); runSearch(); };
    $("place-chips").replaceChildren(
      countChip("All", f.total, !LIB.place, () => { LIB.place = ""; LIB.shown = PAGE; saveLib(); renderFilters(); runSearch(); }),
      ...f.places.map((p) => countChip("@" + p.name, p.count, LIB.place === p.name, pick("place", p.name), "lc")));
    const types = TYPES.filter((t) => f.types[t]);
    $("type-chips").replaceChildren(...[
      ...types.map((t) => countChip(typeLabel(t), f.types[t], LIB.type === t, pick("type", t))),
      chip([h("span", { class: "dot sm" }), "Done"], LIB.all, () => { LIB.all = !LIB.all; saveLib(); renderFilters(); runSearch(); }),
      f.archived ? countChip("Archived", f.archived, LIB.archived, () => { LIB.archived = !LIB.archived; LIB.shown = PAGE; saveLib(); renderFilters(); runSearch(); }) : null].filter(Boolean));
    $("place-btn").hidden = !LIB.place;
    $("tag-chips").hidden = !f.tags.length;
    $("tag-l").hidden = !f.tags.length;
    // Collapsed, the bar shows only what is on, each a tap away from off.
    const clear = (key, val) => () => { LIB[key] = val; LIB.shown = PAGE; saveLib(); renderFilters(); runSearch(); };
    const on = [
      LIB.place ? chip([pcDot(LIB.place), "@" + LIB.place, icon("x", "chip-x")], true, clear("place", ""), "lc") : null,
      LIB.type ? chip([typeLabel(LIB.type), icon("x", "chip-x")], true, clear("type", "")) : null,
      LIB.tag ? chip(["#" + LIB.tag, icon("x", "chip-x")], true, clear("tag", ""), "lc") : null,
      LIB.all ? chip(["Done shown", icon("x", "chip-x")], true, clear("all", false)) : null,
      LIB.archived ? chip(["Archived", icon("x", "chip-x")], true, clear("archived", false)) : null,
    ].filter(Boolean);
    $("filter-on").replaceChildren(...on);
    $("filter-n").textContent = on.length ? String(on.length) : "";
    const open = !!LIB.open;
    $("filter-panel").hidden = !open;
    $("filter-btn").setAttribute("aria-expanded", String(open));
    $("filter-btn").classList.toggle("open", open);
    $("tag-chips").replaceChildren(...f.tags.map((t) => countChip("#" + t.name, t.count, LIB.tag === t.name, pick("tag", t.name), "lc")));
    $("sort-btn").textContent = "Sort · " + (LIB.sort === "created" ? "Added" : "Updated");
  }
  $("filter-btn").addEventListener("click", () => { LIB.open = !LIB.open; saveLib(); renderFilters(); });
  $("sort-btn").addEventListener("click", () => {
    LIB.sort = LIB.sort === "created" ? "updated" : "created";
    LIB.shown = PAGE; saveLib(); renderFilters(); runSearch();
  });
  $("more-btn").addEventListener("click", () => { LIB.shown += PAGE; renderResults(); });
  async function loadLibrary() {
    $("q").value = LIB.q;
    try { LIB.facets = await api("/api/facets"); } catch (e) { return fail(e); }
    // A filter whose items are gone (deleted, moved) is dropped.
    if (LIB.place && !LIB.facets.places.some((p) => p.name === LIB.place)) LIB.place = "";
    if (LIB.tag && !LIB.facets.tags.some((t) => t.name === LIB.tag)) LIB.tag = "";
    if (LIB.type && !LIB.facets.types[LIB.type]) LIB.type = "";
    renderFilters();
    runSearch();
  }
  $("q").addEventListener("input", () => { LIB.q = $("q").value; LIB.shown = PAGE; clearTimeout(LIB.timer); LIB.timer = setTimeout(runSearch, 150); });
  $("q").addEventListener("keydown", (e) => {
    if (e.key === "Enter") { const f = $("results").querySelector(".row"); if (f) f.click(); }
  });
  async function runSearch() {
    const q = LIB.q.trim().replace(/(^|\s)#(?=\S)/g, "$1"); // "#work" finds what's tagged work
    const p = new URLSearchParams();
    if (q) p.set("q", q);
    if (LIB.type) p.set("type", LIB.type);
    if (LIB.place) p.set("where", LIB.place);
    if (LIB.tag) p.set("tag", LIB.tag);
    if (LIB.archived) p.set("archived", "1");
    else if (LIB.all) p.set("all", "1");
    if (LIB.sort === "created") p.set("sort", "created");
    const seq = ++LIB.seq;
    try {
      const r = await api("/api/items" + (p.toString() ? "?" + p : ""));
      if (seq !== LIB.seq) return;
      LIB.items = r.items || [];
      LIB.total = r.total || LIB.items.length;
      renderResults();
    } catch (e) { if (seq === LIB.seq) fail(e); }
  }
  // Date sections for browsing: today, yesterday, this week, this month, then months.
  function bucketOf(d) {
    const days = Math.round((dayStart(new Date()) - dayStart(d)) / 864e5);
    if (days <= 0) return "Today";
    if (days === 1) return "Yesterday";
    if (days < 7) return "This week";
    const n = new Date();
    if (d.getFullYear() === n.getFullYear() && d.getMonth() === n.getMonth()) return "Earlier this month";
    return MONTHS[d.getMonth()] + " " + d.getFullYear();
  }
  function renderResults() {
    const q = LIB.q.trim();
    const items = LIB.items.slice(0, LIB.shown);
    const filters = [LIB.archived && "archived", LIB.place && "@" + LIB.place, LIB.type && typeLabel(LIB.type), LIB.tag && "#" + LIB.tag].filter(Boolean).join(" · ");
    let meta = q ? LIB.total + (LIB.total === 1 ? " result" : " results") : LIB.total + (LIB.total === 1 ? " item" : " items");
    if (filters) meta += " · " + filters;
    if (!LIB.items.length) meta = q ? "No matches" : filters ? "Nothing with these filters" : "Nothing here yet";
    $("result-meta").textContent = meta;
    $("sort-btn").hidden = !!q;
    $("more-btn").hidden = LIB.items.length <= LIB.shown;
    $("more-btn").textContent = "Show more · " + (LIB.items.length - LIB.shown) + " left";
    if (!LIB.items.length) {
      $("results").replaceChildren(q ? emptyState("Nothing matches “" + q + "”.", "Clear search", () => { $("q").value = ""; $("q").dispatchEvent(new Event("input")); })
        : filters ? emptyState("Nothing with these filters.")
        : emptyState("Nothing saved yet. Notes, logins, meetings: it all goes here.", "Add something", () => show("add")));
      return;
    }
    if (q) {
      $("results").replaceChildren(h("div", { class: "card rows" }, items.map((it) => itemRow(it))));
      return;
    }
    const groups = [];
    let cur = null;
    const pins = items.filter((x) => x.pinned);
    if (pins.length) groups.push({ name: "Pinned", items: pins });
    for (const it of items) {
      if (it.pinned) continue;
      const d = parseTime(LIB.sort === "created" ? it.created : it.updated) || new Date(0);
      const name = bucketOf(d);
      if (!cur || cur.name !== name) { cur = { name, items: [] }; groups.push(cur); }
      cur.items.push(it);
    }
    $("results").replaceChildren(...groups.map((g) => h("section", { class: "group" },
      h("h2", { class: "section-h" }, h("span", { class: "dot sm" }), h("span", { class: "label", text: g.name }), h("span", { class: "label count", text: String(g.items.length) })),
      h("div", { class: "card rows" }, g.items.map((it) => itemRow(it, false, { created: LIB.sort === "created" }))))));
  }

  // ---------- ITEM SHEET ----------
  async function openItem(id, replace) {
    const wasOpen = !!S.sheetId;
    S.sheetId = id;
    $("sheet").hidden = false;
    document.body.classList.add("sheet-open");
    lockPage();
    if (!wasOpen && !replace) {
      if (history.state && history.state.sheet) history.replaceState({ sheet: id }, "");
      else history.pushState({ sheet: id }, "");
    }
    const body = $("sheet-body");
    if (!replace) body.replaceChildren(h("div", { class: "skeleton", style: "height:40px;width:60%" }), h("div", { class: "skeleton" }), h("div", { class: "skeleton" }));
    try {
      const it = await api("/api/item?id=" + encodeURIComponent(id));
      if (S.sheetId !== id) return;
      renderItem(it);
    } catch (e) {
      if (e.status === 423 || e.status === 401) return;
      if (S.sheetId !== id) return;
      if (e.status === 404) { closeSheet(); toast("That item was deleted or isn't on this device yet", { red: true }); return; }
      body.replaceChildren(h("div", { class: "empty" }, h("span", { class: "dot red sm" }), e.message));
    }
  }
  function closeSheet(silent) {
    S.backTo = null;
    S.edit = null;
    if (S.viewerClose) S.viewerClose(true);
    if (!S.sheetId && $("sheet").hidden) return;
    for (const t of S.timers) clearTimeout(t), clearInterval(t);
    S.timers.clear();
    S.sheetId = null;
    $("sheet").hidden = true;
    $("sheet-body").replaceChildren();
    document.body.classList.remove("sheet-open");
    document.documentElement.style.overflow = "";
    if (!silent && history.state && history.state.sheet) history.back();
  }
  // Closing an edit with unsaved changes: the first try only warns.
  function keepEdit() {
    const ed = S.edit;
    if (!ed || !ed.dirty || S.sheetId !== ed.id) return false;
    if (ed.warned && Date.now() - ed.warned < 5000) return false;
    ed.warned = Date.now();
    toast("Unsaved changes: Save them, or close again to discard", { action: "Discard", onAction: () => { S.edit = null; closeSheet(); } });
    return true;
  }
  const tryClose = () => { if (!keepEdit()) closeSheet(); };
  $("sheet-close").addEventListener("click", tryClose);
  $("sheet-scrim").addEventListener("click", tryClose);
  window.addEventListener("popstate", () => {
    if (S.skipPop) { S.skipPop = false; return; } // our own step back from a closed file
    if (S.viewerClose) { S.viewerClose(true); return; } // Back closes a file first
    if (!S.sheetId) return;
    if (keepEdit()) { history.pushState({ sheet: S.sheetId }, ""); return; }
    closeSheet(true);
  });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && S.sheetId && !S.viewerClose) tryClose(); });

  function renderItem(it) {
    for (const t of S.timers) clearTimeout(t), clearInterval(t);
    S.timers.clear();
    S.edit = null;
    if (S.editAfter && S.editAfter.id === it.id) { // the edit the lock interrupted
      const d = S.editAfter.draft; S.editAfter = null;
      renderEdit(it, d);
      toast("Your unsaved changes were kept");
      return;
    }
    const title = displayTitle(it);
    // The dot font only for short one-word titles: it wraps badly otherwise.
    const dotoTitle = title.length <= 11 && !/\s/.test(title) && /^[\x21-\x7e]+$/.test(title);
    const parts = [];
    if (S.backTo) {
      const to = S.backTo;
      parts.push(h("button", { type: "button", class: "btn btn-ghost btn-sm sub-back", onclick: () => { S.backTo = null; S.sheetId = "settings"; S.setView = to; renderSettings(); } }, icon("back"), to === "health" ? "Password health" : "Back"));
    }
    parts.push(h("h1", { id: "item-title", class: "item-title" + (dotoTitle ? " doto" : ""), text: title }));
    parts.push(h("div", { class: "item-meta" },
      h("span", { class: "label", text: typeLabel(it.type) }),
      h("span", { class: "label mute", text: "·" }),
      h("button", { type: "button", class: "label place-link", title: "Project page", onclick: () => openPlace(it.where) }, pcDot(it.where), it.where || ""),
      h("span", { class: "label mute", text: "·" }),
      h("span", { class: "label short", text: shortId(it) })));
    if (it.archived) parts.push(h("div", { class: "banner" }, h("span", { class: "dot sm" }), h("div", null, h("b", { text: "Archived" }), "Hidden from lists, the calendar and reminders.")));
    if (it.tags && it.tags.length) parts.push(h("div", { class: "tags" }, it.tags.map((t) => h("span", { class: "tag", text: t }))));
    parts.push(h("div", { class: "tools" },
      h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: () => renderEdit(it) }, icon("edit"), "Edit"),
      it.archived ? null : flagButton(it, "pinned", it.pinned ? "Unpin" : "Pin", "pin"),
      flagButton(it, "archived", it.archived ? "Restore" : "Archive", "archive"),
      it.type === "server" && window.OnismServers ? h("button", { type: "button", class: "btn btn-light btn-sm", onclick: () => { closeSheet(); window.OnismServers.terminal(it.id, "tmux"); } }, icon("terminal"), "Terminal") : null,
      it.type === "server" && window.OnismServers ? h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: () => { closeSheet(); window.OnismServers.host(it.id); } }, icon("server"), "Server") : null,
      it.type === "server" && !(S.state || {}).app ? h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: (ev) => connectServer(it, ev.currentTarget) }, icon("code"), "Terminal app") : null,
      window.OnismServers ? h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: async () => { const ni = await window.OnismServers.pickIcon(it); if (ni) { if (S.sheetId === it.id) renderItem(Object.assign({}, it, ni, { body: ni.body != null ? ni.body : it.body })); refreshView(); } } }, icon("image"), "Icon") : null,
      h("button", { type: "button", class: "btn btn-ghost btn-sm", onclick: () => shareItem(it) }, icon("share"), "Share")));
    if (it.conflict) {
      parts.push(h("div", { class: "banner", role: "alert" }, h("span", { class: "dot red sm" }),
        h("div", null, h("b", { text: "Conflict" }), "This item was changed on two devices at once. Both versions are kept until you choose.",
          h("div", { class: "btn-row" }, h("button", { type: "button", class: "btn btn-light btn-sm", text: "Compare and choose", onclick: () => chooseVersion(it).catch(fail) })))));
    }
    if (it.due && it.type === "meeting") {
      const d = parseTime(it.due);
      const t = d ? d.getTime() : 0, now = Date.now();
      const state = t > now ? "Meeting" : t + 3600e3 > now ? "Meeting · now" : "Meeting · over";
      const url = (it.fields || []).find((f) => f.k === "url" && /^https?:\/\//i.test(f.v || ""));
      parts.push(h("div", { class: "card due-line meet-line" + (state.endsWith("now") ? " on" : "") },
        h("div", null,
          h("div", { class: "label", text: state + (d ? " · " + dayFull(d) : "") }),
          h("div", { class: "doto due-time" }, timeNode(d))),
        url ? h("a", { class: "btn btn-sm btn-light", href: url.v, target: "_blank", rel: "noopener noreferrer", text: "Join" }) : null));
    } else if (it.due) {
      const d = parseTime(it.due);
      const btn = h("button", { type: "button", class: "btn btn-sm " + (it.done ? "btn-ghost" : "btn-light"), text: it.done ? "Undo" : "Done" });
      btn.addEventListener("click", async () => {
        btn.classList.add("busy");
        try {
          const r = await api("/api/done", { id: it.id, undo: !!it.done, due: it.due });
          toast(r.stale ? title + " was already moved to its next date" : it.done ? "Restored · " + title : r.renewed ? title + " · next " + new Date(r.next).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }) : "Done · " + title, it.done || r.stale ? {} : {
            action: "Undo",
            onAction: async () => {
              try { await api("/api/done", { id: it.id, undo: true, prev: r.renewed ? r.prev : undefined }); } catch (e) { return fail(e); }
              if (S.sheetId === it.id) openItem(it.id, true);
              refreshView();
            },
          });
          if (S.sheetId === it.id) renderItem(Object.assign({}, it, r.item || {}, { body: (r.item && r.item.body != null) ? r.item.body : it.body }));
          refreshView();
        } catch (e) { fail(e); btn.classList.remove("busy"); }
      });
      const state = it.done ? "Done" : it.overdue ? "Overdue" : "Due";
      parts.push(h("div", { class: "card due-line" + (it.overdue && !it.done ? " overdue" : "") },
        h("div", null,
          h("div", { class: "label", text: state + (d ? " · " + dayFull(d) : "") }),
          h("div", { class: "doto due-time" }, timeNode(d))),
        btn));
    }
    const fields = (it.fields || []).filter((f) => f.secret || !LOOK_KEYS.has(f.k));
    if (fields.length) parts.push(h("div", { class: "card fields" }, fields.map((f) => fieldRow(it, f))));
    if (it.body) parts.push(h("div", { class: "card body-card" }, emptySections(it, taskable(it, mdNode(it.body)))));
    parts.push(filesCard(it));
    if (it.type === "note" || it.type === "meeting") parts.push(appendForm(it));
    parts.push(h("div", { class: "danger-row" }, deleteButton(it)));
    parts.push(h("div", { class: "label mute item-foot", text: "Updated " + rel(it.updated) + " · ID " + (it.id || "") }));
    $("sheet-body").replaceChildren(...parts.filter((p) => p != null && p !== false));
  }

  // A heading with nothing under it yet (a new meeting's Agenda, Notes,
  // Action items) gets a quiet "Add" that opens the editor, instead of
  // looking like a page that didn't load.
  function emptySections(it, node) {
    for (const hd of node.querySelectorAll("h3, h4, h5")) {
      const next = hd.nextElementSibling;
      if (next && !/^H[3-5]$/.test(next.tagName)) continue;
      hd.after(h("button", { type: "button", class: "md-empty", onclick: () => renderEdit(it) }, icon("plus"), "Add"));
    }
    return node;
  }

  // Ticking a task box edits the item's text: the n-th task line flips.
  const TASK_LINE = /^(\s*[-*+]\s+\[)([ xX])(\]\s*.*)$/;
  function taskable(it, node) {
    const boxes = node.querySelectorAll("li.task");
    boxes.forEach((li, n) => {
      li.setAttribute("role", "checkbox");
      li.setAttribute("tabindex", "0");
      li.setAttribute("aria-checked", String(li.classList.contains("done")));
      const flip = async () => {
        const lines = String(it.body || "").replace(/\r\n?/g, "\n").split("\n");
        let seen = -1, inFence = false;
        for (let i = 0; i < lines.length; i++) {
          if (/^\s*(```|~~~)/.test(lines[i])) inFence = !inFence;
          const m = !inFence && lines[i].match(TASK_LINE);
          // Empty "- [ ]" placeholders aren't drawn, so they aren't counted.
          if (m && m[3].replace(/^\]\s*/, "") && ++seen === n) { lines[i] = m[1] + (m[2] === " " ? "x" : " ") + m[3]; break; }
        }
        li.classList.toggle("done");
        const box = li.querySelector(".box"); if (box) box.classList.toggle("on");
        try {
          const r = await api("/api/edit", { id: it.id, body: lines.join("\n") });
          if (S.sheetId === it.id && r.item) renderItem(r.item);
          refreshView();
        } catch (e) { fail(e); if (S.sheetId === it.id) openItem(it.id, true); }
      };
      li.addEventListener("click", (e) => { if (e.target.closest("a")) return; flip(); });
      li.addEventListener("keydown", (e) => { if (e.key === " " || e.key === "Enter") { e.preventDefault(); flip(); } });
    });
    return node;
  }

  function deleteButton(it) {
    let armed = 0;
    const b = h("button", { type: "button", class: "btn btn-ghost btn-sm del", text: "Delete" });
    b.addEventListener("click", async () => {
      if (!armed) {
        b.textContent = "Tap again to delete"; b.classList.add("armed");
        armed = setTimeout(() => { armed = 0; b.textContent = "Delete"; b.classList.remove("armed"); }, 3500);
        S.timers.add(armed);
        return;
      }
      clearTimeout(armed);
      b.classList.add("busy");
      try {
        await api("/api/rm", { id: it.id });
        closeSheet();
        toast("Deleted · " + (it.title || ""), {
          action: "Undo",
          onAction: async () => {
            try { await api("/api/trash/restore", { id: it.id }); toast("Restored · " + (it.title || "")); refreshView(); } catch (e) { fail(e); }
          },
        });
        refreshView();
      } catch (e) { fail(e); b.classList.remove("busy"); }
    });
    return b;
  }

  const toLocalInput = (iso) => { const d = parseTime(iso); return d ? ymd(d) + "T" + hhmm(d) : ""; };
  // Edit form. Secret values never come to the page: they can only be replaced.
  function renderEdit(it, draft) {
    const title = h("input", { class: "field", type: "text", value: it.title || "", "aria-label": "Title", maxlength: "300" });
    const when = h("input", { class: "field", type: "datetime-local", value: toLocalInput(it.due), "aria-label": "When" });
    const tags = h("input", { class: "field", type: "text", value: (it.tags || []).map((t) => "#" + t).join(" "), placeholder: "#tag #another", "aria-label": "Tags", autocapitalize: "off" });
    const timed = ["note", "reminder", "meeting"].includes(it.type) || !!it.due;
    const body = h("textarea", { class: "field area" + (["note", "meeting"].includes(it.type) ? "" : " short"), rows: "10", "aria-label": "Text", spellcheck: "true" });
    body.value = it.body || "";
    const fieldBox = h("div", { class: "edit-fields" });
    const addFieldRow = (k, v) => {
      const kIn = h("input", { class: "field fk", type: "text", value: k || "", placeholder: "name", "aria-label": "Field name", autocapitalize: "off" });
      const vIn = h("input", { class: "field fv", type: "text", value: v || "", placeholder: "value", "aria-label": "Field value", autocapitalize: "off" });
      const urlish = () => /^(url|uri|site|website)/i.test(kIn.value.trim());
      const syncList = () => { if (it.type === "login" && urlish()) { siteDatalist(); vIn.setAttribute("list", "site-urls"); } else vIn.removeAttribute("list"); };
      kIn.addEventListener("input", syncList);
      syncList();
      const row = h("div", { class: "edit-frow" }, kIn, vIn,
        h("button", { type: "button", class: "icon-btn sm", "aria-label": "Remove field", onclick: () => row.remove(), text: "×" }));
      fieldBox.append(row);
    };
    // The icon and colour have their own picker: kept out of the form, and put back on save.
    const lookFields = (it.fields || []).filter((f) => !f.secret && LOOK_KEYS.has(f.k));
    for (const f of (it.fields || [])) if (!f.secret && !LOOK_KEYS.has(f.k)) addFieldRow(f.k, f.v);
    // The secrets being changed: k → {k, input, generate}. More than one can
    // be changed in one edit (a new password and a 2FA key): each is sent.
    const secrets = new Map();
    const secretFields = (it.fields || []).filter((f) => f.secret);
    // A login without a 2FA key gets an empty one to fill in.
    if (it.type === "login" && !secretFields.some((f) => isTotp(f.k))) secretFields.push({ k: "totp", secret: true, missing: true });
    const secretRows = secretFields.map((f) => {
      const totpKey = isTotp(f.k);
      const name = totpKey ? "2FA key" : fieldLabel(f.k);
      const inp = h("input", { class: "field mono", type: "password", placeholder: totpKey ? "Key from the site's 2FA setup, or otpauth:// link" : "New " + name.toLowerCase(), autocomplete: "new-password", hidden: true, "aria-label": "New " + name });
      const gen = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Generate", hidden: true });
      if (totpKey) gen.style.display = "none"; // the site gives the key; it can't be made up
      const change = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: f.missing ? "Add" : "Change" });
      change.addEventListener("click", () => {
        // Other open boxes stay open when something is typed in them.
        for (const x of fieldBox.parentNode.querySelectorAll(".secret-edit input")) if (x !== inp && !x.value) { x.hidden = true; const g = x.parentNode.querySelector(".gen"); if (g) g.hidden = true; }
        inp.hidden = false; gen.hidden = false; inp.focus();
        secrets.set(f.k, { k: f.k, input: inp, generate: false });
      });
      gen.classList.add("gen");
      gen.addEventListener("click", () => { secrets.set(f.k, { k: f.k, input: inp, generate: true }); save(); });
      return h("div", { class: "secret-edit" },
        h("div", { class: "frow-main" }, h("span", { class: "label", text: name }),
          f.missing ? h("span", { class: "label mute", text: "none yet" }) : h("div", { class: "masked" }, Array.from({ length: 8 }, () => h("i")))),
        change, inp, gen);
    });
    const saveBtn = h("button", { type: "submit", class: "btn btn-primary", text: "Save" });
    const form = h("form", { class: "edit-form" },
      h("label", { class: "label", text: "Title" }), title,
      timed ? h("label", { class: "label", text: it.type === "meeting" ? "Starts" : it.type === "note" ? "Remind me (optional)" : "When" }) : null,
      timed ? h("div", { class: "when-row" }, when, h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Clear", onclick: () => { when.value = ""; } })) : null,
      h("label", { class: "label", text: "Tags" }), tags,
      secretRows.length ? h("label", { class: "label", text: "Secrets" }) : null,
      ...secretRows,
      h("label", { class: "label", text: "Fields" }), fieldBox,
      h("button", { type: "button", class: "chip lc add-field", onclick: () => addFieldRow("", "") }, icon("plus"), "field"),
      h("label", { class: "label", text: ["note", "meeting"].includes(it.type) ? "Text" : "Notes" }), body,
      h("div", { class: "btn-row" },
        h("button", { type: "button", class: "btn btn-ghost", text: "Cancel", onclick: () => renderItem(it) }),
        saveBtn));
    async function save() {
      const req = { id: it.id, updated: it.updated, version: it.version };
      if (title.value.trim() !== (it.title || "")) req.title = title.value;
      if (when.value !== toLocalInput(it.due)) req.when = when.value;
      const newTags = tags.value.split(/[\s,]+/).map((t) => t.replace(/^[#+]/, "").toLowerCase()).filter(Boolean);
      if (newTags.join(" ") !== (it.tags || []).join(" ")) req.tags = newTags;
      if (body.value !== (it.body || "")) req.body = body.value;
      const fs = [...fieldBox.querySelectorAll(".edit-frow")].map((r) => ({ k: r.querySelector(".fk").value.trim(), v: r.querySelector(".fv").value.trim() })).filter((f) => f.k || f.v)
        .concat(lookFields.map((f) => ({ k: f.k, v: f.v })));
      const old = (it.fields || []).filter((f) => !f.secret && !LOOK_KEYS.has(f.k)).concat(lookFields).map((f) => f.k + "=" + f.v).join("\n");
      if (fs.map((f) => f.k + "=" + f.v).join("\n") !== old) req.fields = fs;
      const sends = [...secrets.values()].filter((x) => x.generate || x.input.value).map((x) => ({ k: x.k, v: x.generate ? "" : x.input.value, generate: x.generate }));
      if (sends.length) req.secret = sends.shift();
      if (Object.keys(req).length === 3) { renderItem(it); return; } // only id, updated, version: nothing changed
      saveBtn.classList.add("busy"); saveBtn.disabled = true;
      try {
        let r = await api("/api/edit", req);
        let gen = r.generated, copied = r.generated_copied;
        for (const sec of sends) { // the other changed secrets, one by one
          r = await api("/api/edit", { id: it.id, version: r.item.version, secret: sec });
          if (r.generated) { gen = r.generated; copied = r.generated_copied; }
        }
        r.generated_copied = copied;
        nativeCopy(gen, true, 20);
        for (const x of secrets.values()) x.input.value = "";
        toast(r.generated_copied ? "Saved · new password copied (clears in 20s)" : "Saved · " + (r.item.title || ""));
        if (S.sheetId === it.id) renderItem(r.item);
        refreshView();
      } catch (e) { fail(e); saveBtn.classList.remove("busy"); saveBtn.disabled = false; }
    }
    form.addEventListener("submit", (ev) => { ev.preventDefault(); save(); });
    // Unsaved changes: closing warns once, and a lock keeps them.
    const ed = S.edit = { id: it.id, dirty: false, draft: () => ({ title: title.value, when: when.value, tags: tags.value, body: body.value }) };
    form.addEventListener("input", () => { ed.dirty = true; keepAlive(); });
    if (draft) {
      title.value = draft.title; when.value = draft.when; tags.value = draft.tags; body.value = draft.body;
      ed.dirty = true;
    }
    $("sheet-body").replaceChildren(
      h("div", { class: "item-meta" }, h("span", { class: "label", text: "Edit · " + typeLabel(it.type) }), h("span", { class: "label mute", text: "·" }), h("span", { class: "label", text: it.where || "" })),
      form);
    title.focus();
  }

  const isTotp = (k) => /^(totp|otp)$/i.test(k || "");

  // The current 2FA code of a login, refreshed when it runs out. The key
  // stays in the engine. Refreshing stops after a few codes (and while the
  // page is hidden) so an open sheet doesn't keep ONISM unlocked forever.
  function otpRow(it) {
    const code = h("span", { class: "doto otp-code", text: "··· ···" });
    const cd = h("span", { class: "doto countdown" });
    const cp = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Copy" });
    const row = h("div", { class: "frow otp-row" },
      h("div", { class: "frow-main" }, h("span", { class: "label", text: "2FA code" }), code), cd, h("div", { class: "frow-act" }, cp));
    const fmt = (c) => c.length === 6 ? c.slice(0, 3) + " " + c.slice(3) : c.length === 8 ? c.slice(0, 4) + " " + c.slice(4) : c;
    let left = 0, loads = 0, tick = 0;
    const stop = () => { clearInterval(tick); S.timers.delete(tick); tick = 0; };
    const paused = () => { stop(); code.textContent = "Tap to show"; cd.textContent = ""; row.classList.remove("ending"); loads = 0; };
    const draw = () => { cd.textContent = left > 0 ? String(left) : ""; row.classList.toggle("ending", left > 0 && left <= 5); };
    async function load() {
      if (!row.isConnected && loads) return stop();
      if (loads >= 4 || document.hidden) return paused();
      loads++;
      try {
        const r = await api("/api/totp", { id: it.id });
        code.textContent = fmt(String(r.code || "")); left = r.remaining || 0; draw();
      } catch (e) { stop(); code.textContent = "—"; cd.textContent = ""; fail(e); return; }
      if (!tick) {
        tick = setInterval(() => {
          if (!row.isConnected) return stop();
          left--;
          if (left <= 0) load(); else draw();
        }, 1000);
        S.timers.add(tick);
      }
    }
    code.addEventListener("click", () => { if (!tick) { loads = 0; load(); } });
    cp.addEventListener("click", async () => {
      cp.classList.add("busy");
      try {
        const r = await api("/api/totp", { id: it.id, copy: true });
        nativeCopy(r.code, true, r.clears_in);
        buzz("tick");
        toast("Copied 2FA code · valid " + r.remaining + "s more");
        if (!tick) { loads = 0; load(); }
      } catch (e) { fail(e); }
      finally { cp.classList.remove("busy"); }
    });
    load();
    return row;
  }

  function fieldRow(it, f) {
    const key = f.k;
    if (f.secret && isTotp(key)) return otpRow(it);
    if (f.secret) {
      const val = h("div", { class: "masked", "aria-label": "hidden value" }, Array.from({ length: 8 }, () => h("i")));
      const holder = h("div", null, val);
      const cd = h("span", { class: "doto countdown", hidden: true });
      const rv = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Reveal" });
      const cp = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Copy" });
      cp.addEventListener("click", () => copy(it.id, key, cp));
      let iv = 0;
      const mask = () => {
        clearInterval(iv); S.timers.delete(iv);
        holder.replaceChildren(val);
        cd.hidden = true; rv.textContent = "Reveal";
      };
      rv.addEventListener("click", async () => {
        if (rv.textContent === "Hide") return mask();
        rv.classList.add("busy");
        try {
          const r = await api("/api/reveal", { id: it.id, field: key });
          const out = h("span", { class: "revealed" });
          holder.replaceChildren(out);
          resolveText(out, r.value == null ? "" : String(r.value));
          rv.textContent = "Hide";
          let left = 15;
          cd.hidden = false; cd.textContent = String(left);
          iv = setInterval(() => {
            left--; cd.textContent = String(left);
            if (left <= 0) mask();
          }, 1000);
          S.timers.add(iv);
        } catch (e) { fail(e); }
        finally { rv.classList.remove("busy"); }
      });
      return h("div", { class: "frow" },
        h("div", { class: "frow-main" },
          h("span", { class: "label", text: fieldLabel(key) }),
          holder),
        cd,
        h("div", { class: "frow-act" }, cp, rv));
    }
    const v = f.v == null ? "" : String(f.v);
    const isUrl = /^https?:\/\//i.test(v);
    const mono = /^(host|ip|port|user|username|path|db|key_id)$/i.test(key) || /^[\w.-]+@[\w.-]+$|^\d+\.\d+\.\d+\.\d+/.test(v);
    // A meeting's link already has Join at the top: no second Open here.
    const joinAbove = it.type === "meeting" && key === "url" && it.due;
    return h("div", { class: "frow" },
      h("div", { class: "frow-main" },
        h("span", { class: "label", text: it.type === "meeting" && key === "url" ? "Meeting link" : fieldLabel(key) }),
        h("button", { type: "button", class: "fval" + (mono ? " mono" : "") + (isUrl ? " url" : ""), text: v, title: "Tap to copy", onclick: () => copy(it.id, key) })),
      h("div", { class: "frow-act" },
        isUrl && !joinAbove ? h("a", { class: "open-link", href: v, target: "_blank", rel: "noopener noreferrer", text: "Open" }) : null,
        h("button", { type: "button", class: "icon-btn", "aria-label": "Copy " + fieldLabel(key).toLowerCase(), onclick: () => copy(it.id, key) }, icon("copy"))));
  }

  // In the Android app the server returns the value and the app puts it on
  // the clipboard (marked sensitive, cleared after clears_in seconds).
  // One-tap SSH. Laptop: the server opens a terminal running ssh (a saved
  // password is copied to paste at the prompt). Phone: an ssh app opens
  // ssh://user@host:port and the password is copied first.
  async function connectServer(it, btn) {
    if (btn) btn.classList.add("busy");
    try {
      const r = await api("/api/ssh", { id: it.id });
      const hasPass = (it.fields || []).some((f) => f.secret && f.k === "pass");
      if ((S.state || {}).app) {
        if (hasPass) await copy(it.id, "pass");
        const nv = NV();
        const ok = nv && nv.openSsh ? nv.openSsh(r.uri) : false;
        if (!ok) toast("Install an SSH app (Termius, JuiceSSH or ConnectBot), then tap Connect again · " + r.target + ":" + r.port, { red: true, ms: 7000 });
      } else {
        toast("Opened ssh " + r.target + (r.port !== 22 ? ":" + r.port : "") + (r.password_copied ? " · password copied: paste it at the prompt (clears in " + r.clears_in + "s)" : ""), { ms: 6000 });
      }
    } catch (e) { fail(e); }
    if (btn) btn.classList.remove("busy");
  }

  function nativeCopy(value, secret, secs) {
    if (!window.VaultNative || value == null) return false;
    window.VaultNative.copy(String(value), !!secret, secs || 20);
    return true;
  }
  async function copy(id, field, btn) {
    try {
      const r = await api("/api/copy", field ? { id, field } : { id });
      nativeCopy(r.value, r.secret, r.clears_in);
      buzz("tick");
      if (r.secret) clipRing(btn, r.clears_in);
      const what = fieldLabel(r.copied || field || "value").toLowerCase();
      toast(r.clears_in ? "Copied " + what + " · clears in " + r.clears_in + "s" : "Copied " + what);
    } catch (e) { fail(e); }
  }

  function appendForm(it) {
    const inp = h("input", { class: "field", type: "text", placeholder: "Add a line…", autocomplete: "off", enterkeyhint: "send", "aria-label": "Add a line" });
    const form = h("form", { class: "inline-add" }, inp, h("button", { type: "submit", class: "send", "aria-label": "Add line" }, icon("send")));
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const text = inp.value.trim();
      if (!text) return;
      inp.disabled = true;
      try {
        const r = await api("/api/append", { id: it.id, text });
        if (S.sheetId === it.id && r.item) {
          renderItem(r.item);
          const ni = $("sheet-body").querySelector(".inline-add .field");
          if (ni) ni.focus();
        }
        toast("Added to " + (it.title || "note"));
        if (S.view === "today") loadToday();
      } catch (e) { fail(e); inp.disabled = false; }
    });
    return h("div", { class: "widget", style: "padding:14px" }, form);
  }

  // ---------- ADD ----------
  let pending = null; // {line, optional, label}
  async function loadWorkspaces() {
    try { S.ws = await api("/api/workspaces"); } catch (e) { return fail(e); }
    renderWhereChips();
  }
  function loadAdd() {
    if (startShare) {
      // Shared text: a lone URL becomes a link, anything else a note.
      const t = startShare.text.trim(), subj = startShare.subject.trim();
      const url = /^https?:\/\/\S+$/.test(t) ? t : "";
      EZ.type = url ? "link" : "note";
      EZ.prefill = url ? { f_url: url, title: subj } : { title: subj && subj !== t ? subj : "", body: t };
      startShare = null; EZ.mode = "form";
    } else if (startType && EZ_TYPES.some((x) => x.t === startType)) {
      EZ.type = startType; EZ.mode = "form";
    }
    startType = null;
    setAddMode(EZ.mode === "line" ? "line" : "form");
    if (EZ.mode === "line") {
      if (!S.ws) loadWorkspaces(); else renderWhereChips();
      updateParse();
      if (canAutoFocus()) setTimeout(() => { if (!pending) $("add-line").focus(); }, 30);
    } else {
      // Coming back to ADD (another tab, a refresh): keep what was typed.
      if (!EZ.prefill) { const d = captureDraft(); if (Object.keys(d).length) EZ.prefill = d; }
      renderEasy(EZ.prefill && EZ.prefill.when);
    }
  }
  function renderWhereChips() {
    const ws = S.ws || {};
    const names = [];
    const def = ws.default || (S.state && S.state.default) || "";
    for (const a of Object.keys(ws.aliases || {})) if (!names.includes(a)) names.push(a);
    for (const w of ws.workspaces || []) if (w && w.name && !names.includes(w.name)) names.push(w.name);
    names.sort((a, b) => (b === def) - (a === def));
    $("where-chips").replaceChildren(...names.map((n) => {
      const c = h("button", { type: "button", class: "chip lc", title: (ws.aliases && ws.aliases[n]) || n },
        n === def ? h("span", { class: "dot red" }) : null, "@" + n);
      c.addEventListener("click", () => edit((l) => setWhere(l, n)));
      return c;
    }));
    $("add-default").textContent = def ? "Default @" + def : "";
    updateParse();
  }
  (function buildAddChips() {
    $("kind-chips").append(...TYPES.map((t) => h("button", { type: "button", class: "chip", text: t, onclick: () => edit((l) => setType(l, t)) })));
    $("when-chips").append(...["!today 6pm", "!tomorrow 10am", "!mon 10am", "!+2h"].map((w) =>
      h("button", { type: "button", class: "chip lc", text: w, onclick: () => edit((l) => setWhen(l, w)) })));
    $("more-chips").append(
      h("button", { type: "button", class: "chip lc", text: "#tag", onclick: () => edit((l) => appendTok(l, "#"), true) }),
      ...["with=", "user=", "url=", "host="].map((k) => h("button", { type: "button", class: "chip lc", text: k, onclick: () => edit((l) => appendTok(l, k), true) })),
      h("button", { type: "button", class: "chip lc", text: "-- body", onclick: () => edit((l) => /(^|\s)--(\s|$)/.test(l) ? l : l.replace(/\s*$/, "") + " -- ", true) }));
  })();

  function edit(fn) {
    const ta = $("add-line");
    const next = fn(ta.value);
    ta.value = next;
    ta.focus();
    const end = next.length;
    ta.setSelectionRange(end, end);
    updateParse();
  }
  function splitBody(l) {
    const m = l.match(/^(.*?)(\s--(?:\s.*)?)$/s);
    return m ? [m[1], m[2]] : [l, ""];
  }
  function setWhere(l, n) {
    return "@" + n + " " + l.replace(/^\s*@\S+\s*/, "").replace(/^\s+/, "");
  }
  function setType(l, t) {
    let rest = l.replace(/^\s+/, ""), pre = "";
    const w = rest.match(/^(@\S+)\s*/);
    if (w) { pre = w[1] + " "; rest = rest.slice(w[0].length); }
    const f = rest.match(/^(\S+)\s*/);
    if (f && TYPES.includes(f[1].toLowerCase())) rest = rest.slice(f[0].length);
    return pre + t + " " + rest;
  }
  function setWhen(l, w) {
    let [head, tail] = splitBody(l);
    head = head.replace(/(^|\s)!\S+(\s+\d{1,2}(?::\d{2})?(?:am|pm)?(?=\s|$))?/gi, "$1").replace(/\s{2,}/g, " ").replace(/\s+$/, "");
    return (head ? head + " " : "") + w + (tail || " ");
  }
  function appendTok(l, tok) {
    const [head, tail] = splitBody(l);
    if (tail) return head.replace(/\s*$/, "") + " " + tok + tail;
    return head.replace(/\s*$/, "") + (head.trim() ? " " : "") + tok;
  }

  // Mirror of internal/capture.Parse, for the live hint only.
  function parseLine(line) {
    const p = { target: "", type: "", typeSet: false, when: "", tags: [], fields: [], words: [], body: "", secret: "" };
    const toks = line.trim().split(/\s+/).filter(Boolean);
    const urls = [];
    for (let i = 0; i < toks.length; i++) {
      const t = toks[i];
      if (t === "--") { p.body = toks.slice(i + 1).join(" "); break; }
      if (t[0] === "@" && t.length > 1 && !p.target && !p.words.length) p.target = t.slice(1);
      else if ((t[0] === "#" || t[0] === "+") && t.length > 1 && /\p{L}/u.test(t[1])) p.tags.push(t.slice(1).toLowerCase());
      else if (t[0] === "!" && t.length > 1) {
        p.when = t.slice(1);
        if (toks[i + 1] && /^\d{1,2}(:\d{2})?(am|pm)?$/i.test(toks[i + 1]) && /:|am|pm/i.test(toks[i + 1])) p.when += " " + toks[++i];
      } else if (!p.typeSet && !p.words.length && TYPES.includes(t.toLowerCase())) { p.type = t.toLowerCase(); p.typeSet = true; }
      else {
        if (/^https?:\/\//.test(t)) urls.push(t);
        const m = t.match(/^([a-z][a-z0-9_-]{0,31})=(.+)$/);
        p.words.push(m ? { text: t, k: m[1] } : { text: t });
      }
    }
    if (!p.typeSet) p.type = p.when ? "reminder" : urls.length && p.words.length <= 3 ? "link" : "note";
    const take = p.type !== "note" && p.type !== "reminder";
    const title = [];
    for (const w of p.words) {
      if (w.k && take) { if (SECRET_KEYS.has(w.k.toLowerCase())) p.secret = w.k; else p.fields.push(w.k); }
      else if (p.type === "link" && /^https?:\/\//.test(w.text) && !p.fields.includes("url")) p.fields.push("url");
      else title.push(w.text);
    }
    p.title = title.join(" ");
    if (!p.title && p.body) p.title = p.body;
    return p;
  }
  function updateParse() {
    const line = $("add-line").value;
    const box = $("parse");
    if (!line.trim()) {
      box.replaceChildren(h("span", { class: "hint", text: "@where  type  title  k=v  !when  #tag  -- body" }));
      return;
    }
    const p = parseLine(line);
    const ws = S.ws || {};
    const def = ws.default || (S.state && S.state.default) || "";
    const where = p.target ? ((ws.aliases && ws.aliases[p.target]) || p.target) : (def ? ((ws.aliases && ws.aliases[def]) || def) + " (default)" : "default");
    const kv = (k, v) => h("span", { class: "kv" }, h("span", { class: "label", text: k }), h("span", { text: v }));
    const parts = [kv("where", where), kv("type", p.type + (p.typeSet ? "" : " (auto)"))];
    if (p.title) parts.push(kv("title", p.title));
    if (p.when) parts.push(kv("when", p.when));
    if (p.tags.length) parts.push(kv("tags", p.tags.map((t) => "#" + t).join(" ")));
    if (p.fields.length) parts.push(kv("fields", p.fields.join(", ")));
    if (p.body) parts.push(kv("body", "yes"));
    if (p.secret) parts.push(h("span", { class: "warn", text: p.secret + "=… is never taken inline. Leave it out; ONISM asks next." }));
    else if (["login", "server", "env"].includes(p.type)) parts.push(h("span", { class: "hint", text: p.type === "env" ? "ONISM asks for the value next." : p.type === "server" ? "ONISM offers a password next (optional)." : "ONISM asks for the password next." }));
    else if (p.type === "meeting") parts.push(h("span", { class: p.when ? "hint" : "warn", text: p.when ? "Gets an Agenda / Notes / Action items template. Add with=… url=…" : "When is it? Add !tomorrow 10am (or tap a When chip)." }));
    box.replaceChildren(...parts.filter((p) => p != null && p !== false));
  }
  $("add-line").addEventListener("input", () => {
    updateParse();
    if (pending && $("add-line").value.trim() !== pending.line) hideSecret();
  });
  $("add-line").addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); $("add-form").requestSubmit(); }
  });
  function hideSecret() {
    pending = null;
    $("secret-panel").hidden = true;
    $("secret-input").value = "";
    $("secret-input").classList.remove("bad");
    $("add-btn").textContent = "Save";
  }
  function showSecret(line, data) {
    pending = { line, optional: !!data.optional, label: data.secret_label || "Password" };
    $("secret-label").textContent = pending.label.charAt(0).toUpperCase() + pending.label.slice(1);
    $("secret-for").textContent = pending.optional ? "Optional" : "Required";
    $("secret-skip").hidden = !pending.optional;
    $("secret-input").placeholder = pending.optional ? "Type it, generate one, or skip" : "Type it, or generate one";
    $("secret-panel").hidden = false;
    $("add-btn").textContent = "Save with " + pending.label.toLowerCase();
    setTimeout(() => $("secret-input").focus(), 30);
  }
  async function submitAdd(extra) {
    const line = $("add-line").value.trim();
    if (!line) { $("add-line").focus(); return; }
    const btn = $("add-btn");
    if (btn.disabled) return; // a second Enter while the first is saving: one item, not two
    btn.classList.add("busy"); btn.disabled = true;
    try {
      const r = await api("/api/add", Object.assign({ line }, extra || {}));
      nativeCopy(r.generated, true, 20);
      buzz("confirm");
      const it = r.item || {};
      if (r.generated_copied) toast("Saved · generated password copied (clears in 20s)", { ms: 4500 });
      else toast("Saved · " + [it.where, it.type, it.title].filter(Boolean).join(" · "));
      hideSecret();
      $("add-line").value = "";
      updateParse();
      $("add-line").focus();
    } catch (e) {
      if (e.code === "needs_secret") showSecret(line, e.data);
      else fail(e);
    } finally {
      btn.classList.remove("busy"); btn.disabled = false;
    }
  }
  $("add-form").addEventListener("submit", (ev) => {
    ev.preventDefault();
    if (pending) {
      const v = $("secret-input").value;
      if (!v) { $("secret-input").classList.add("bad"); $("secret-input").focus(); return; }
      submitAdd({ secret: v });
    } else submitAdd();
  });
  $("secret-input").addEventListener("input", () => $("secret-input").classList.remove("bad"));
  $("secret-input").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); $("add-form").requestSubmit(); } });
  $("secret-gen").addEventListener("click", () => submitAdd({ generate: true }));
  // Skipping an optional secret (server): resend the same line with skip set.
  $("secret-skip").addEventListener("click", () => submitAdd({ skip: true }));
  $("secret-cancel").addEventListener("click", () => { hideSecret(); $("add-line").focus(); });

  // ---------- ADD: the form ----------
  // Field by field, so nothing has to be written in the one-line syntax. The
  // server gets {form: {...}} and never reads @, #, ! or k=v in what's typed.
  const EZ_TYPES = [
    { t: "note", label: "Note" },
    { t: "reminder", label: "Reminder" },
    { t: "meeting", label: "Meeting" },
    { t: "login", label: "Login" },
    { t: "link", label: "Link" },
    { t: "log", label: "Work log" },
    { t: "server", label: "Server" },
    { t: "env", label: "Secret key" },
  ];
  const EZ = Object.assign({ mode: "form", type: "note", where: "" },
    store(() => JSON.parse(localStorage.getItem("vault.ez") || "{}")) || {});
  EZ.tags = new Set();
  const saveEz = () => store(() => localStorage.setItem("vault.ez", JSON.stringify({ mode: EZ.mode, type: EZ.type, where: EZ.where })));

  async function loadPlaces(force) {
    if (S.places && !force) return S.places;
    try { S.places = await api("/api/places"); } catch (e) { fail(e); S.places = { places: [], default: "" }; }
    try { if (!S.facets || force) S.facets = await api("/api/facets"); } catch (e) { S.facets = null; }
    return S.places;
  }
  function defaultPlace() {
    const P = S.places || { places: [] };
    const def = P.default || "";
    const hit = P.places.find((p) => p.short === def || p.path === def);
    return hit ? hit.path : (P.places[0] && P.places[0].path) || "";
  }
  function placeLabel(path) {
    const hit = ((S.places || {}).places || []).find((p) => p.path === path);
    return "@" + (hit ? hit.short : path);
  }

  function setAddMode(m) {
    EZ.mode = m; saveEz();
    for (const b of $("add-modes").querySelectorAll(".chip")) b.setAttribute("aria-pressed", String(b.dataset.mode === m));
    $("easy-form").hidden = m !== "form";
    $("add-form").hidden = m !== "line";
  }
  for (const b of $("add-modes").querySelectorAll(".chip")) b.addEventListener("click", () => {
    if (b.dataset.mode === "line" && EZ.mode === "form") EZ.prefill = captureDraft();
    setAddMode(b.dataset.mode);
    if (b.dataset.mode === "line") { if (!S.ws) loadWorkspaces(); updateParse(); if (canAutoFocus()) $("add-line").focus(); }
    else renderEasy();
  });
  $("add-help").addEventListener("click", () => openHelp());

  const lbl = (text, extra) => h("div", { class: "label ez-l" }, text, extra ? h("span", { class: "mute", text: "  " + extra }) : null);
  const inp = (name, ph, attrs) => h("input", Object.assign({ class: "field", type: "text", name, placeholder: ph, autocapitalize: "off", autocorrect: "off", spellcheck: "false" }, attrs || {}));

  // When: quick picks fill a datetime-local box, which is what gets sent.
  function whenBlock(preset) {
    const box = h("input", { class: "field", type: "datetime-local", name: "when", "aria-label": "Day and time" });
    if (preset) box.value = preset;
    const at = (d) => ymd(d) + "T" + hhmm(d);
    const nextDow = (dow, hh) => { const d = new Date(); d.setHours(hh, 0, 0, 0); let n = (dow - d.getDay() + 7) % 7; if (n === 0) n = 7; d.setDate(d.getDate() + n); return d; };
    const picks = [
      ["In 1 hour", () => { const d = new Date(Date.now() + 3600e3); d.setSeconds(0, 0); return d; }],
      new Date().getHours() < 18 ? ["Today 6 PM", () => { const d = new Date(); d.setHours(18, 0, 0, 0); return d; }] : ["Tonight 9 PM", () => { const d = new Date(); if (d.getHours() >= 21) d.setDate(d.getDate() + 1); d.setHours(21, 0, 0, 0); return d; }],
      ["Tomorrow 10 AM", () => { const d = new Date(); d.setDate(d.getDate() + 1); d.setHours(10, 0, 0, 0); return d; }],
      ["Mon 10 AM", () => nextDow(1, 10)],
    ];
    const chips = h("div", { class: "chips wrap" }, picks.map(([t, f]) => h("button", { type: "button", class: "chip lc", text: t, onclick: () => { box.value = at(f()); box.classList.remove("bad"); } })));
    return h("div", { class: "ez-when" }, chips, box);
  }

  // Password box with Generate; generating sends generate=true instead of a value.
  function secretBlock(name, ph, canGenerate) {
    const box = h("input", { class: "field mono", type: "password", name, placeholder: ph, autocomplete: "new-password", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    if (!canGenerate) return box;
    const gen = h("button", { type: "button", class: "btn btn-ghost btn-sm", text: "Generate" });
    gen.addEventListener("click", () => {
      const on = box.dataset.gen !== "1";
      box.dataset.gen = on ? "1" : "";
      box.value = ""; box.disabled = on;
      box.placeholder = on ? "Generated on save" : ph;
      gen.textContent = on ? "Type it" : "Generate";
    });
    return h("div", { class: "when-row" }, box, gen);
  }

  function tagBlock() {
    const typed = inp("tags", "Type tags: client, urgent…");
    const top = ((S.facets || {}).tags || []).filter((t) => t.name !== "log").slice(0, 12); // "log" is set by the work log itself
    const chips = h("div", { class: "chips wrap" }, top.map((t) => {
      const c = h("button", { type: "button", class: "chip lc", "aria-pressed": String(EZ.tags.has(t.name)), text: "#" + t.name });
      c.addEventListener("click", () => { if (EZ.tags.has(t.name)) EZ.tags.delete(t.name); else EZ.tags.add(t.name); c.setAttribute("aria-pressed", String(EZ.tags.has(t.name))); });
      return c;
    }));
    return [lbl("Tags", "optional"), top.length ? chips : null, typed];
  }

  function placeBlock() {
    const P = S.places || { places: [] };
    if (!EZ.where || !P.places.some((p) => p.path === EZ.where)) EZ.where = defaultPlace();
    const wrap = h("div", { class: "chips wrap" });
    const newRow = h("div", { class: "ez-new", hidden: true });
    const showAll = { on: false };
    const draw = () => {
      const list = showAll.on ? P.places : P.places.slice(0, 8);
      if (!showAll.on && EZ.where && !list.some((p) => p.path === EZ.where)) { const cur = P.places.find((p) => p.path === EZ.where); if (cur) list.unshift(cur); }
      const def = defaultPlace();
      wrap.replaceChildren(...[
        ...list.map((p) => h("button", { type: "button", class: "chip lc", "aria-pressed": String(p.path === EZ.where), title: p.path,
          onclick: () => { EZ.where = p.path; saveEz(); newRow.hidden = true; syncWs(); draw(); } },
          p.path === def ? h("span", { class: "dot red" }) : null, "@" + p.short)),
        P.places.length > 8 && !showAll.on ? h("button", { type: "button", class: "chip lc", text: "All " + P.places.length + "…", onclick: () => { showAll.on = true; draw(); } }) : null,
        h("button", { type: "button", class: "chip lc", onclick: () => { newRow.hidden = !newRow.hidden; if (!newRow.hidden) newRow.querySelector("input").focus(); } }, icon("plus"), "New project")].filter(Boolean));
    };
    const wsSel = h("select", { class: "field", name: "new_ws", "aria-label": "Workspace" },
      P.places.filter((p) => !p.project).map((p) => h("option", { value: p.path, text: p.path })));
    const name = inp("new_project", "Project name, e.g. webshop");
    // The new project goes into the workspace of the chip that is selected.
    const syncWs = () => { const w = (EZ.where || "").split("/")[0]; if (w && [...wsSel.options].some((o) => o.value === w)) wsSel.value = w; };
    syncWs();
    newRow.append(wsSel, name);
    draw();
    return [lbl("Where", P.places.some((p) => p.project) ? "" : "like a folder"), wrap, newRow];
  }

  // Files to attach once the new item is saved (photos are made smaller).
  function fileBlock() {
    EZ.files = EZ.files || [];
    const list = h("div", { class: "chips wrap" });
    const draw = () => list.replaceChildren(...EZ.files.map((f, i) => h("button", { type: "button", class: "chip lc", title: "Remove " + f.name,
      onclick: () => { EZ.files.splice(i, 1); draw(); } }, icon("clip"), f.name + " ×")));
    const add = h("button", { type: "button", class: "chip lc" }, icon("plus"), "Photo or file");
    add.addEventListener("click", async () => { const fs = await pickFiles(true); if (fs.length) { EZ.files.push(...fs); draw(); } });
    draw();
    return [lbl("Files", "optional"), h("div", { class: "chips wrap" }, add), list];
  }

  // ---------- website picker ----------
  // Typing in "Site or app" suggests well-known sites and the person's own;
  // picking one fills the name and the exact sign-in address, so autofill
  // finds the login on that site's pages and apps.
  async function fetchSites(q) {
    try { return await api("/api/sites?q=" + encodeURIComponent(q || "")); } catch (e) { return { yours: [], common: [] }; }
  }
  function sitePicker(form) {
    const title = form.querySelector('[name="title"]'), url = form.querySelector('[name="f_url"]');
    if (!title || !url) return;
    const list = h("div", { class: "site-list", role: "listbox", id: "site-list", hidden: true });
    const note = h("p", { class: "set-note site-note", hidden: true });
    title.after(list);
    url.after(note);
    title.setAttribute("autocomplete", "off");
    title.setAttribute("aria-controls", "site-list");
    title.style.scrollMarginTop = "calc(var(--top-h) + var(--sat) + 8px)"; // not under the top bar
    let seq = 0, timer = 0, rows = [], active = -1, picked = "";
    const close = () => { list.hidden = true; active = -1; };
    const pick = (x) => {
      title.value = x.name;
      url.value = x.url || ""; // a site without a fixed address (cPanel) clears the old one
      picked = url.value;
      close();
      const also = [x.domain, ...(x.also || [])].filter(Boolean);
      note.textContent = x.key && also.length ? "Autofill offers it on " + also.join(", ") + (x.apps ? " and in " + x.apps + (x.apps === 1 ? " app" : " apps") : "") + "."
        : x.key && !x.url ? "Type its address in Website (e.g. https://cp.example.com:2083)." : "";
      note.hidden = !note.textContent;
      const next = form.querySelector(x.url ? '[name="f_user"]' : '[name="f_url"]');
      if (next && canAutoFocus()) next.focus();
    };
    const mark = (i) => {
      active = i;
      rows.forEach((r, j) => r.setAttribute("aria-selected", String(j === i)));
      if (rows[i]) rows[i].scrollIntoView({ block: "nearest" });
    };
    const row = (x, mine) => h("button", { type: "button", class: "site-row", role: "option", tabindex: "-1", onmousedown: (e) => e.preventDefault(), onclick: () => pick(x) },
      h("span", { class: "site-badge", text: (x.name || "?").slice(0, 1).toUpperCase() }),
      h("span", { class: "site-main" }, h("span", { class: "site-name", text: x.name }),
        h("span", { class: "site-dom", text: (x.domain || x.url || "") + (mine && x.count ? " · " + x.count + " saved" : "") })));
    const draw = async () => {
      const my = ++seq;
      const q = title.value.trim();
      const r = await fetchSites(q);
      if (my !== seq) return;
      const yours = (r.yours || []).slice(0, q ? 4 : 5);
      const seen = new Set(yours.map((x) => x.key || x.url));
      const common = (r.common || []).filter((x) => !seen.has(x.key)).slice(0, q ? 6 : 8);
      const yourRows = yours.map((x) => row(x, true)), commonRows = common.map((x) => row(x, false));
      rows = [...yourRows, ...commonRows];
      list.replaceChildren(...[
        yours.length ? h("div", { class: "label site-h", text: "Yours" }) : null, ...yourRows,
        common.length ? h("div", { class: "label site-h", text: q ? "Sites" : "Common" }) : null, ...commonRows,
      ].filter(Boolean));
      active = -1;
      const was = list.hidden;
      list.hidden = !rows.length || document.activeElement !== title;
      // On a phone the keyboard covers the lower half: bring the box and its
      // suggestions up to the top of the sheet when they first open.
      if (was && !list.hidden && window.innerHeight < 900) title.scrollIntoView({ block: "start", behavior: "smooth" });
    };
    title.addEventListener("focus", () => { clearTimeout(timer); timer = setTimeout(draw, 60); });
    title.addEventListener("input", () => {
      note.hidden = true;
      if (picked && url.value === picked) url.value = ""; // the name changed: the picked address no longer fits
      picked = "";
      clearTimeout(timer); timer = setTimeout(draw, 140);
    });
    title.addEventListener("blur", () => setTimeout(close, 150));
    title.addEventListener("keydown", (e) => {
      if (list.hidden || !rows.length) return;
      if (e.key === "ArrowDown") { e.preventDefault(); mark(Math.min(active + 1, rows.length - 1)); }
      else if (e.key === "ArrowUp") { e.preventDefault(); mark(Math.max(active - 1, 0)); }
      else if (e.key === "Enter" && active >= 0) { e.preventDefault(); rows[active].click(); }
      else if (e.key === "Escape") { e.preventDefault(); close(); }
    });
  }
  // Website fields in the edit form suggest the sign-in addresses.
  let siteDlAt = 0;
  async function siteDatalist() {
    let dl = $("site-urls");
    if (!dl) { dl = h("datalist", { id: "site-urls" }); document.body.append(dl); }
    if (Date.now() - siteDlAt < 3000) return dl; // once per edit form
    siteDlAt = Date.now();
    let r;
    try { r = await api("/api/sites?all=1"); } catch (e) { return dl; }
    dl.replaceChildren();
    const urls = new Set();
    for (const x of [...(r.yours || []), ...(r.common || [])]) if (x.url && !urls.has(x.url)) { urls.add(x.url); dl.append(h("option", { value: x.url, label: x.name })); }
    return dl;
  }

  // Which boxes each kind of thing has.
  function typeFields(t, preset) {
    const area = (name, ph, rows) => h("textarea", { class: "field area", name, placeholder: ph, rows: String(rows || 4), spellcheck: "true" });
    switch (t) {
      case "note": return [lbl("Note"), inp("title", "Title (optional)", { autocapitalize: "sentences", spellcheck: "true" }), area("body", "Write it here…", 5)];
      case "reminder": return [lbl("What"), inp("title", "e.g. Send invoice to Sam", { autocapitalize: "sentences", spellcheck: "true" }), lbl("When"), whenBlock(preset), lbl("Details", "optional"), area("body", "", 2)];
      case "meeting": return [lbl("Meeting"), inp("title", "e.g. Design review", { autocapitalize: "sentences", spellcheck: "true" }), lbl("When"), whenBlock(preset),
        lbl("With", "optional"), inp("f_with", "e.g. Sam"), lbl("Link", "optional"), inp("f_url", "https://meet.google.com/…", { type: "url" }),
        h("p", { class: "set-note", text: "Gets Agenda, Notes and Action items to fill in later. You'll be reminded 10 minutes before." })];
      case "login": return [lbl("Site or app"), inp("title", "e.g. Gmail, cPanel, Figma"), lbl("Username or email"), inp("f_user", "e.g. you@gmail.com", { autocomplete: "off" }), lbl("Website", "optional"), inp("f_url", "https://…", { type: "url" }),
        lbl("Password"), secretBlock("secret", "Type it, or Generate", true),
        lbl("2FA key", "optional"), secretBlock("totp_key", "Key from the site's 2FA setup, or otpauth:// link", false),
        lbl("Notes", "optional"), area("body", "", 2)];
      case "server": return [lbl("Name"), inp("title", "e.g. acme production"), lbl("Host"), inp("f_host", "1.2.3.4 or example.com"), lbl("User", "optional"), inp("f_user", "root"),
        lbl("Port", "optional"), inp("f_port", "22", { inputmode: "numeric" }), lbl("Password", "optional"), secretBlock("secret", "Leave empty if you use an SSH key", false), lbl("Notes", "optional"), area("body", "", 2)];
      case "env": return [lbl("Name"), inp("title", "e.g. STRIPE_SECRET_KEY"), lbl("Value"), secretBlock("secret", "Paste the secret value", false), lbl("Notes", "optional"), area("body", "", 2)];
      case "link": return [lbl("URL"), inp("f_url", "https://…", { type: "url" }), lbl("Title", "optional"), inp("title", "What is it?", { autocapitalize: "sentences", spellcheck: "true" }), lbl("Notes", "optional"), area("body", "", 2)];
      case "log": return [lbl("What did you do?"), area("text", "e.g. Fixed the checkout bug", 3),
        h("p", { class: "set-note", text: "Added to today's work log for this place, with the time." })];
    }
    return [];
  }

  // What's typed in the form, to carry over a type switch or a lock.
  // Secret boxes are never kept.
  function captureDraft() {
    const out = {};
    for (const e of $("easy-form").querySelectorAll("input[name], textarea[name]")) {
      if (!e.value || e.type === "password" || e.name === "secret" || e.name.startsWith("new_")) continue;
      out[e.name] = e.value;
    }
    if (out.text && !out.body) out.body = out.text;
    if (out.body && !out.text) out.text = out.body;
    return out;
  }
  async function renderEasy(preset) {
    const f = $("easy-form");
    if (!S.places) { f.replaceChildren(h("p", { class: "set-note", text: "Loading…" })); await loadPlaces(); }
    if (!EZ_TYPES.some((x) => x.t === EZ.type)) EZ.type = "note";
    const kinds = h("div", { class: "chips wrap ez-kinds", role: "group", "aria-label": "What is it" }, EZ_TYPES.map((x) =>
      h("button", { type: "button", class: "chip", "aria-pressed": String(x.t === EZ.type), text: x.label, onclick: () => { const keep = captureDraft(); EZ.type = x.t; saveEz(); EZ.prefill = keep; renderEasy(keep.when); } })));
    const msg = h("p", { class: "lock-msg", role: "alert" });
    const save = h("button", { type: "submit", class: "btn btn-primary btn-block", text: EZ.type === "log" ? "Add to log" : "Save" });
    f.replaceChildren(h("div", { class: "widget ez" }, ...[lbl("What is it?"), kinds, ...placeBlock(), ...typeFields(EZ.type, preset),
      ...(EZ.type === "log" ? [] : tagBlock()), ...(EZ.type === "log" ? [] : fileBlock()), msg].filter(Boolean)), save);
    if (EZ.prefill) {
      for (const [k, v] of Object.entries(EZ.prefill)) { const e = f.querySelector('[name="' + k + '"]'); if (e && v) e.value = v; }
      EZ.prefill = null;
    }
    if (EZ.type === "login") sitePicker(f);
    const first = f.querySelector('[name="title"], [name="text"], [name="f_url"]');
    if (first && canAutoFocus()) setTimeout(() => first.focus(), 30);
  }

  async function submitEasy(ev) {
    ev.preventDefault();
    const f = $("easy-form");
    const val = (n) => { const e = f.querySelector('[name="' + n + '"]'); return e ? e.value.trim() : ""; };
    const msg = f.querySelector(".lock-msg");
    const btn = f.querySelector('button[type="submit"]');
    if (btn && btn.disabled) return; // already saving
    msg.textContent = "";
    let where = EZ.where;
    const nr = f.querySelector(".ez-new");
    if (nr && !nr.hidden && val("new_project")) {
      const p = val("new_project").toLowerCase().replace(/[^\p{L}\p{M}\p{N}_-]+/gu, "-").replace(/^-+|-+$/g, "");
      if (p) where = val("new_ws") + "/" + p;
    }
    const bad = (name, text) => { const e = f.querySelector('[name="' + name + '"]'); if (e) { e.classList.add("bad"); e.focus(); } msg.textContent = text; };
    let path = "/api/add", body;
    if (EZ.type === "log") {
      if (!val("text")) return bad("text", "Write what you did.");
      path = "/api/log"; body = { where, text: val("text") };
    } else {
      const fields = [];
      for (const k of ["user", "url", "host", "port", "with"]) if (val("f_" + k)) fields.push({ k, v: val("f_" + k) });
      const tags = [...EZ.tags, ...val("tags").split(/[\s,]+/)].filter(Boolean);
      const form = { type: EZ.type, where, title: val("title"), body: (f.querySelector('[name="body"]') || {}).value || "", when: val("when"), tags, fields };
      if (EZ.type === "link" && !form.title) form.title = val("f_url").replace(/^https?:\/\/(www\.)?/, "").replace(/\/.*$/, "");
      if (EZ.type === "note" && !form.title && !form.body.trim()) {
        if (EZ.files && EZ.files.length) form.title = EZ.files[0].name; // a note can be just a photo or file
        else return bad("body", "Write something first.");
      }
      if (EZ.type !== "note" && !form.title) return bad(EZ.type === "link" ? "f_url" : "title", "This needs a name.");
      if (["reminder", "meeting"].includes(EZ.type) && !form.when) return bad("when", "Pick a day and time.");
      if (EZ.type === "server" && !val("f_host")) return bad("f_host", "Which host or IP?");
      if (EZ.type === "server" && val("f_port") && !/^\d{1,5}$/.test(val("f_port"))) return bad("f_port", "The port is a number, e.g. 22.");
      if (EZ.type === "link" && !/^https?:\/\//.test(val("f_url"))) return bad("f_url", "Start the URL with https://");
      body = { form };
      const sb = f.querySelector('[name="secret"]');
      if (sb) {
        if (sb.dataset.gen === "1") body.generate = true;
        else if (sb.value) body.secret = sb.value;
        else if (EZ.type === "server") body.skip = true;
        else if (EZ.type === "env") return bad("secret", "Paste the value.");
        else return bad("secret", "Type the password, or tap Generate.");
      }
      const tk = f.querySelector('[name="totp_key"]');
      if (tk && tk.value.trim()) body.totp = tk.value.trim();
    }
    btn.classList.add("busy"); btn.disabled = true;
    try {
      const r = await api(path, body);
      nativeCopy(r.generated, true, 20);
      buzz("confirm");
      const it = r.item || {};
      if (EZ.files && EZ.files.length && it.id) { const fs = EZ.files; EZ.files = []; await attachFiles(it.id, fs); }
      if (r.generated_copied) toast("Saved · generated password copied (clears in 20s)", { ms: 4500 });
      else toast((EZ.type === "log" ? "Logged · " : "Saved · ") + [it.where, it.title].filter(Boolean).join(" · "));
      EZ.where = where; EZ.tags.clear(); saveEz();
      S.places = null; S.facets = null;
      await renderEasy();
    } catch (e) {
      msg.textContent = e.message || String(e);
    } finally { btn.classList.remove("busy"); btn.disabled = false; }
  }
  $("easy-form").addEventListener("submit", submitEasy);
  $("easy-form").addEventListener("input", (e) => { if (e.target.classList) e.target.classList.remove("bad"); });
  $("easy-form").addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); $("easy-form").requestSubmit(); }
  });

  // Opens the form ready for a type (and a time), e.g. from a day in DAYS.
  function prefillEasy(type, whenLocal) {
    EZ.type = type; saveEz();
    show("add");
    setAddMode("form");
    renderEasy(whenLocal);
  }

  // ---------- pin, archive, share ----------
  function flagButton(it, key, label, ico) {
    const b = h("button", { type: "button", class: "btn btn-ghost btn-sm" }, icon(ico), label);
    b.addEventListener("click", async () => {
      b.classList.add("busy");
      try {
        const r = await api("/api/edit", { id: it.id, [key]: !it[key] });
        const on = !!(r.item || {})[key];
        toast((key === "pinned" ? (on ? "Pinned · " : "Unpinned · ") : (on ? "Archived · " : "Back from archive · ")) + (it.title || ""));
        // false values are left out of the reply: set both flags explicitly.
        const ni = Object.assign({}, it, r.item || {}, { pinned: !!(r.item || {}).pinned, archived: !!(r.item || {}).archived, body: (r.item && r.item.body != null) ? r.item.body : it.body });
        if (S.sheetId === it.id) renderItem(ni);
        S.places = null; LIB.facets = null;
        refreshView();
      } catch (e) { fail(e); b.classList.remove("busy"); }
    });
    return b;
  }
  // Text only: secret fields are never part of it.
  function shareTextOf(it) {
    const out = [it.title || ""];
    const d = parseTime(it.due);
    if (d) out.push(dayLabel(d) + " " + hm12(d));
    for (const f of it.fields || []) if (!f.secret) out.push(f.k + ": " + f.v);
    if ((it.body || "").trim()) out.push("", it.body.trim());
    return out.join("\n") + "\n";
  }
  // A conflict: the versions side by side (secret values never leave the
  // engine: only whether they differ), and the one to keep.
  async function chooseVersion(it) {
    const r = await api("/api/versions?id=" + encodeURIComponent(it.id));
    if (!r.conflict) { toast("Already resolved"); openItem(it.id); return; }
    const M = window.OnismServers && window.OnismServers.modal;
    if (!M) return;
    let pick = null;
    const cards = r.versions.map((v, i) => h("div", { class: "widget version-card" },
      h("div", { class: "label", text: "Version " + (i + 1) + " · " + rel(v.time) + (v.shown ? " · shown now" : "") }),
      v.op === "del" ? h("p", { class: "set-note", text: "Deleted on this device." }) : [
        h("div", { class: "row-title", text: v.title || "(no title)" }),
        v.body ? h("pre", { class: "version-body", text: v.body.length > 1200 ? v.body.slice(0, 1200) + "…" : v.body }) : null,
        (v.fields || []).length ? h("div", { class: "set-note mono", text: v.fields.map((f) => f.k + ": " + (f.secret ? (f.same ? "•••• (same)" : "•••• (different)") : f.v)).join("\n") }) : null],
      h("div", { class: "btn-row" }, h("button", { type: "button", class: "btn btn-light btn-sm", text: "Keep this one", onclick: () => { pick = v.entry; const c = document.querySelector("#srv-modal .btn-ghost, #srv-modal button"); if (c) c.click(); } }))));
    await M("Choose a version", [h("p", { class: "set-note", text: "The other version is removed when you keep one." }), ...cards], [{ text: "Cancel", value: null, cls: "btn-ghost" }], { wide: true });
    if (!pick) return;
    await api("/api/resolve", { id: it.id, keep: pick, version: r.version });
    toast("Kept that version"); buzz("success");
    openItem(it.id);
  }
  async function shareItem(it) {
    const text = shareTextOf(it);
    if (window.VaultNative && VaultNative.share) { VaultNative.share(it.title || "ONISM", text); return; }
    if (navigator.share) { try { await navigator.share({ title: it.title || "ONISM", text }); return; } catch (e) { if (e.name === "AbortError") return; } }
    try { await navigator.clipboard.writeText(text); toast("Copied as text (no passwords) · paste it anywhere"); }
    catch (e) { fail(e); }
  }

  // ---------- project page ----------
  // Everything in one place: what's coming, open action items, logins,
  // notes and the work log.
  async function openPlace(path) {
    if (!path) return;
    S.sheetId = "place:" + path;
    $("sheet").hidden = false;
    document.body.classList.add("sheet-open");
    lockPage();
    if (!(history.state && history.state.sheet)) history.pushState({ sheet: "place" }, "");
    $("sheet-body").replaceChildren(h("div", { class: "skeleton" }));
    let items = [];
    try { items = (await api("/api/items?all=1&with_archived=1&where=" + encodeURIComponent(path))).items || []; } catch (e) { return fail(e); }
    if (S.sheetId !== "place:" + path) return;
    renderPlace(path, items);
  }
  function renderPlace(path, items) {
    const short = path.split("/").pop();
    const live = items.filter((x) => !x.archived);
    const archived = items.length > 0 && !live.length;
    const now = Date.now();
    const sec = (name, list, red) => list.length ? [
      h("h2", { class: "section-h" }, h("span", { class: "dot sm" + (red ? " red" : "") }), h("span", { class: "label", text: name }), h("span", { class: "label count", text: String(list.length) })),
      h("div", { class: "card rows" }, list.map((it) => itemRow(it)))] : [];
    const isLog = (x) => (x.tags || []).includes("log");
    const pinned = live.filter((x) => x.pinned && !x.done);
    const coming = live.filter((x) => x.due && !x.done && (x.type !== "meeting" || (parseTime(x.due) || 0) > now - 3600e3))
      .sort((a, b) => (parseTime(a.due) || 0) - (parseTime(b.due) || 0));
    const tasks = live.filter((x) => x.tasks_open > 0 && !x.pinned);
    const keys = live.filter((x) => ["login", "server", "env", "link"].includes(x.type) && !x.pinned);
    const used = new Set([...pinned, ...coming, ...tasks, ...keys, ...live.filter(isLog)].map((x) => x.id));
    const notes = live.filter((x) => !used.has(x.id) && !x.done).slice(0, 30);
    const logs = live.filter(isLog).sort((a, b) => (a.title < b.title ? 1 : -1)).slice(0, 7);
    const counts = (t) => (archived ? items : live).filter((x) => x.type === t).length;
    const addHere = h("button", { type: "button", class: "btn btn-primary btn-sm" }, icon("plus"), "Add here");
    addHere.addEventListener("click", () => { EZ.where = path; saveEz(); closeSheet(); show("add"); setAddMode("form"); renderEasy(); });
    const arch = h("button", { type: "button", class: "btn btn-ghost btn-sm" }, icon("archive"), archived ? "Bring back project" : "Archive project");
    let armed = false;
    arch.addEventListener("click", async () => {
      if (!archived && !armed) { armed = true; arch.lastChild.textContent = "Tap again: hide " + live.length + " items"; return; }
      arch.classList.add("busy");
      try {
        const r = await api("/api/archive", { where: path, undo: archived });
        toast((archived ? "Brought back " : "Archived ") + r.changed + (r.changed === 1 ? " item" : " items") + " in @" + short);
        S.places = null; LIB.facets = null;
        refreshView();
        openPlace(path);
      } catch (e) { fail(e); arch.classList.remove("busy"); }
    });
    const stats = [["Notes", counts("note")], ["Meetings", counts("meeting")], ["Logins", counts("login") + counts("server") + counts("env")], ["Tasks", (archived ? items : live).reduce((n, x) => n + (x.tasks_open || 0), 0)]];
    $("sheet-body").replaceChildren(...[
      h("div", { class: "item-meta" }, h("span", { class: "label", text: path.includes("/") ? "Project" : "Workspace" }), h("span", { class: "label mute", text: "·" }), h("span", { class: "label", text: path })),
      h("h1", { class: "item-title" + (short.length <= 14 ? " doto" : ""), text: short }),
      archived ? h("div", { class: "banner" }, h("span", { class: "dot sm" }), h("div", null, h("b", { text: "Archived" }), "Hidden from lists, the calendar and reminders.")) : null,
      h("div", { class: "tiles place-tiles" }, stats.map(([k, n]) => h("div", { class: "widget tile" }, h("span", { class: "label", text: k }), h("span", { class: "doto tile-num", text: String(n) })))),
      h("div", { class: "item-actions" }, archived ? null : addHere, arch),
      ...sec("Pinned", pinned, true),
      ...sec("Coming up", coming, true),
      ...sec("Open action items", tasks),
      ...sec("Logins & links", keys),
      ...sec("Notes", notes),
      ...sec("Work log", logs),
      ...(archived ? sec("Archived items", items) : []),
      !items.length ? emptyState("Nothing here yet.") : null].flat().filter(Boolean));
  }
  $("place-btn").addEventListener("click", () => { if (LIB.place) openPlace(LIB.place); });

  // ---------- help ----------
  async function openHelp() {
    S.sheetId = "help";
    $("sheet").hidden = false;
    document.body.classList.add("sheet-open");
    lockPage();
    if (!(history.state && history.state.sheet)) history.pushState({ sheet: "help" }, "");
    $("sheet-body").replaceChildren(h("h1", { class: "item-title doto", text: "Help" }), h("p", { class: "set-note", text: "Loading…" }));
    let text = "";
    try { const r = await fetch("/guide.md", { cache: "no-cache" }); text = r.ok ? await r.text() : ""; } catch (e) { text = ""; }
    if (S.sheetId !== "help") return;
    text = text.replace(/^# .*\n/, "");
    $("sheet-body").replaceChildren(h("h1", { class: "item-title doto", text: "Help" }),
      text ? mdNode(text, "guide") : h("p", { class: "set-note", text: "The guide could not be loaded." }));
  }
  $("help-btn").addEventListener("click", openHelp);

  // ---------- service worker ----------
  if ("serviceWorker" in navigator) {
    window.addEventListener("load", () => { navigator.serviceWorker.register("/sw.js").catch(() => {}); });
  }

  // The Android app reuses the open page for a share or a widget tap and
  // only changes the #fragment.
  window.addEventListener("hashchange", () => {
    const signIn = /[#&](token|code)=/.test(location.hash);
    if (!takeToken()) { if (signIn && !$("gate").hidden) boot(); return; } // the sign-in link, pasted into this tab
    // Locked or not set up yet: check again; the shared text waits until
    // the app opens (enterApp takes startView).
    if ($("app").hidden) { boot(); return; }
    const v = startView; startView = null;
    closeSheet(true);
    show(v === "renewals" ? "today" : v || S.view, true);
    if (v === "renewals" && window.OnismRenewals) window.OnismRenewals.open();
    if (startItem) { const id = startItem; startItem = null; openItem(id); } // a tapped notification
  });

  // The Servers screen (servers.js) uses these.
  window.OnismCore = { api, apiBlob, apiUpload, saveBlob, sizeText, ApiError, h, icon, toast, fail, $, emptyState, rel, hm12, buzz, calm, wait,
    openItem, closeSheet, NV, show, S, mdNode, nativeCopy, canAutoFocus, refreshView: () => refreshView(), badge, ICONS, ICON_CHOICES, TINTS };

  boot();
})();

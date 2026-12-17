// ONISM Screen: a computer's desktop in the page. The picture is VNC, drawn
// by noVNC; it comes through `onism serve`, which reaches the computer over
// SSH (so no VNC port is ever open to the network). On a phone, fingers work
// as a touchpad or directly on the picture, with zoom, a key row and the
// phone's own keyboard.
(() => {
  "use strict";
  const C = window.OnismCore, SRV = window.OnismServers;
  if (!C || !SRV) return;
  const { api, h, icon, toast, $, buzz, NV } = C;
  const { ssh, modal, btn, busy, fv, itemOf, hasSecret, oops, copyText } = SRV;
  // The phone app is always used with fingers, also when Android reports a mouse.
  const touch = () => !!window.VaultNative || SRV.touch();

  const SND_KEY = "onism.scr.sound", MODE_KEY = "onism.scr.touch", PIC_KEY = "onism.scr.pic", ZOOM_MAX = 8;
  const PICS = { sharp: ["Sharp", "Best on Wi-Fi", 9, 1], normal: ["Balanced", "", 6, 2], light: ["Light", "Mobile data, slow links", 2, 7] };
  const get = (k, d) => { try { return localStorage.getItem(k) || d; } catch { return d; } };
  const put = (k, v) => { try { localStorage.setItem(k, v); } catch { /* private mode */ } };

  // The open screen. id: its server item, null when none is open.
  const V = {
    id: null, title: "", rfb: null, sid: "", wayvnc: false, gen: 0, tries: 0, retry: 0, up: false, // up: the picture is live
    el: null, stage: null, pic: null, ptr: null, stat: null, box: null,
    mode: get(MODE_KEY, "pad") === "direct" ? "direct" : "pad", pictureKind: PICS[get(PIC_KEY, "")] ? get(PIC_KEY, "") : "normal",
    zoom: 1, ox: 0, oy: 0, full: { w: 0, h: 0 }, // the stage's size without the keyboard
    px: 0, py: 0, fw: 0, fh: 0,                  // the pointer and the desktop's size, in its own pixels
    mods: new Set(), look: false, clip: "", asked: null, badPass: false, side: false, away: 0, paused: false,
  };
  let rfbP = null, keysyms = null;
  const late = (p, ms, why) => Promise.race([p, new Promise((_, no) => setTimeout(() => no(new Error(why)), ms))]);
  function loadRFB() {
    if (!rfbP) {
      // While noVNC loads it tries the device's H.264 decoder, with no time
      // limit, and on a device where that never answers it never loads.
      // Nothing is lost without it (wayvnc sends Tight pictures here), so
      // noVNC is told there is no decoder.
      const dec = Object.getOwnPropertyDescriptor(window, "VideoDecoder");
      try { delete window.VideoDecoder; } catch { /* stays */ }
      const p = late(Promise.all([import("/vendor/novnc/core/rfb.js"), import("/vendor/novnc/core/input/keysymdef.js")]), 20000, "it took too long")
        .then(([a, b]) => { keysyms = b.default; return a.default; })
        .catch((e) => { rfbP = null; throw new Error("the viewer didn't load on this device: " + (e.message || e)); })
        .finally(() => { if (dec && !("VideoDecoder" in window)) Object.defineProperty(window, "VideoDecoder", dec); });
      rfbP = p;
    }
    return rfbP;
  }

  // ---------- open, connect, reconnect ----------
  // The page opens at once and says what it is waiting for. Whatever goes
  // wrong ends in a dialog that stays, never in nothing.
  async function open(id) {
    if (V.id) close();
    const name = (itemOf(id) || {}).title || "the computer", gen = ++V.gen;
    Object.assign(V, { id, title: name, zoom: 1, ox: 0, oy: 0, px: -1, py: -1, fw: 0, fh: 0, tries: 0, up: false, look: false, clip: "", asked: null, badPass: false, paused: false, seen: false, fails: 0, why: "" });
    V.mods.clear(); SND.want = get(SND_KEY, "0") === "1";
    show();
    status("reaching " + name + "…");
    const lib = loadRFB();
    lib.catch(() => {}); // reported below
    try {
      const r = await ssh(id, "vnc/open", { id });
      if (gen !== V.gen) return; // closed meanwhile: an unused screen ends by itself
      if (r.needs_setup) { close(); await needs(id, r); return; }
      V.title = r.title;
      status("loading the viewer…");
      await lib;
      if (gen !== V.gen) return;
      attach(r).catch((e) => failed(id, e));
      buzz("tick");
    } catch (e) { if (gen === V.gen) failed(id, e); }
  }
  async function failed(id, e) {
    const name = V.title || "this computer", msg = String((e && e.message) || e || "something went wrong");
    if (V.id === id) close();
    if (e && (e.silent || e.status === 423 || e.status === 401)) return; // said already, or the lock screen says it
    const v = await modal("Couldn't show " + name, [
      h("p", { class: "set-note", text: msg.charAt(0).toUpperCase() + msg.slice(1) }),
    ], [{ text: "Close", value: null }, { text: "Try again", value: "again", cls: "btn-light" }]);
    if (v === "again") open(id);
  }
  // Something is missing on the computer: say what, and offer the command.
  async function needs(id, r, title) {
    const it = itemOf(id), name = (it && it.title) || "this computer";
    const v = await modal(title || "Can't show " + name + " yet", [
      h("p", { class: "set-note", text: r.message }),
      r.command ? h("p", { class: "set-note mono", text: r.command }) : null,
      r.command ? h("p", { class: "set-note", text: "ONISM can open a terminal there with this typed. Press Enter, give your password, then try again here." }) : null,
    ].filter(Boolean), [{ text: "Close", value: null }, { text: "Screen settings", value: "set" }, r.command ? { text: "Open terminal", value: "term", cls: "btn-primary" } : null].filter(Boolean));
    if (v === "term") {
      if (V.id) { close(); await new Promise((ok) => setTimeout(ok, 200)); } // its step back in the history comes first
      SRV.terminal(id, "shell", { type: r.command });
    }
    else if (v === "set") settings(id);
  }
  async function attach(r) {
    const gen = ++V.gen;
    const RFB = await loadRFB();
    if (gen !== V.gen || !V.id) return;
    drop();
    V.sid = r.sid; V.wayvnc = !!r.wayvnc;
    status("connecting…");
    clearTimeout(V.slow);
    V.slow = setTimeout(() => { if (gen === V.gen && !V.up) { V.why = "the stream from the computer didn't start within 20 seconds"; V.fails++; drop(); lost(); } }, 20000);
    const creds = V.asked || (V.badPass ? {} : { username: r.user || "", password: r.pass || "" });
    const opt = { shared: true, credentials: {} };
    if (creds.password) opt.credentials.password = creds.password;
    if (creds.username) opt.credentials.username = creds.username;
    V.pic.replaceChildren();
    const rfb = V.rfb = new RFB(V.pic, (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/vnc/ws?t=" + encodeURIComponent(r.ticket), opt);
    const mine = (fn) => (e) => { if (V.rfb === rfb) fn(e.detail || {}); };
    rfb.background = "transparent";
    rfb.scaleViewport = true;
    rfb.resizeSession = false; // the computer keeps its own resolution
    rfb.showDotCursor = !touch();
    rfb.viewOnly = V.look;
    quality();
    rfb.addEventListener("connect", mine(() => {
      clearTimeout(V.slow);
      V.up = true; V.seen = true; V.tries = 0; V.paused = false; status(V.look ? "look only" : "");
      size();
      if (V.asked && V.asked.save) saveLogin(V.id, V.asked);
      V.asked = V.asked ? Object.assign(V.asked, { save: false }) : null;
      if (!touch()) rfb.focus();
      if (SND.want) soundStart();
    }));
    rfb.addEventListener("credentialsrequired", mine((d) => askLogin(rfb, d.types || ["password"])));
    // The stream comes out of this computer's SSH connection, whose identity
    // ONISM has checked already.
    rfb.addEventListener("serververification", mine(() => rfb.approveServer()));
    rfb.addEventListener("securityfailure", mine((d) => {
      V.badPass = true; V.asked = null; V.failed = d.reason || "";
    }));
    rfb.addEventListener("clipboard", mine((d) => {
      if (!d.text || d.text === V.clip) return;
      V.clip = d.text;
      toast("Copied on " + V.title, { action: "Copy here too", onAction: () => copyText(d.text, "Text") });
    }));
    rfb.addEventListener("disconnect", mine((d) => {
      clearTimeout(V.slow); soundStop();
      const was = V.up;
      V.rfb = null; V.up = false;
      if (V.paused) { status("paused"); return; }
      if (V.failed != null) { // a wrong password: ask again
        const why = V.failed; V.failed = null;
        toast("The VNC server refused the login" + (why ? ": " + why : ""), { red: true });
        if (V.gaveUp) { V.gaveUp = false; close(); return; }
        again(600); return;
      }
      if (V.gaveUp) { V.gaveUp = false; close(); return; }
      if (was) again(300); else { V.why = d.clean ? "the computer ended the stream before the picture came" : "the stream from the computer broke off before the picture came"; lost(); }
    }));
    // The desktop's size comes with the first picture, and can change.
    const cv = V.pic.querySelector("canvas");
    if (cv) new MutationObserver(() => { if (V.rfb === rfb) size(); }).observe(cv, { attributes: true, attributeFilter: ["width", "height"] });
  }
  function drop() {
    const r = V.rfb;
    soundStop();
    V.rfb = null; V.up = false;
    if (r) try { r.disconnect(); } catch { /* gone */ }
  }
  // The stream ended before there was a picture. A screen that worked before
  // keeps trying; one that never did says why after a few tries.
  function lost() {
    if (V.seen || ++V.fails < 3) again();
    else failed(V.id, new Error(V.why));
  }
  function again(ms) {
    if (!V.id) return;
    V.tries++;
    clearTimeout(V.retry);
    status("reconnecting…");
    V.retry = setTimeout(reopen, ms || Math.min(15000, 500 * Math.pow(1.8, Math.min(V.tries, 8))));
  }
  async function reopen() {
    clearTimeout(V.retry);
    const id = V.id, gen = ++V.gen;
    if (!id) return;
    let r;
    try { r = await api("/api/x/vnc/open", { id }); } catch (e) {
      if (gen !== V.gen || V.id !== id) return;
      if (e.status === 423 || e.status === 401) { status("locked"); return; }
      // Waiting won't fix a changed identity, a deleted server or a missing program.
      if (e.status === 404 || e.code === "host_changed" || e.code === "unknown_host" || e.code === "ssh_auth" || V.tries > 12) { failed(id, e); return; }
      again(); status("can't reach it · trying again…");
      return;
    }
    if (gen !== V.gen || V.id !== id) return; // closed meanwhile: an unused screen ends by itself
    if (r.needs_setup) { close(); needs(id, r).catch(oops); return; }
    attach(r).catch((e) => failed(id, e));
  }
  // Out of sight for a while: stop the stream (data, battery), and carry on
  // where it was when the person is back.
  document.addEventListener("visibilitychange", () => {
    if (!V.id) return;
    clearTimeout(V.away);
    if (document.hidden) V.away = setTimeout(() => { if (V.id && document.hidden) { V.paused = true; clearTimeout(V.retry); if (V.rfb) V.rfb.disconnect(); } }, 45000);
    else { awake(true); if (V.paused || !V.rfb) { V.paused = false; V.tries = 0; reopen(); } }
  });
  window.addEventListener("online", () => { if (V.id && !V.rfb && !V.paused) { V.tries = 0; reopen(); } });

  // ---------- sound ----------
  // The computer's sound comes on a WebSocket of its own (sshx/sound.go): an
  // Opus packet or 20 ms of samples a message, played by sound.js.
  const SND = { want: get(SND_KEY, "0") === "1", gen: 0, ws: null, ctx: null, node: null, dec: null, wake: null, noOpus: false, opus: false, got: 0, played: 0, level: 0 };
  function soundToggle() {
    SND.want = !SND.want; put(SND_KEY, SND.want ? "1" : "0"); drawKeys(); buzz("tick");
    if (!SND.want) { soundStop(); toast("Sound off"); } else if (V.up) soundStart(true);
  }
  // Off for this screen. The saved choice goes too when it was just tapped:
  // otherwise one computer without sound would silence the others.
  function soundOff(msg, tapped) { SND.want = false; if (tapped) put(SND_KEY, "0"); soundStop(); drawKeys(); if (msg) toast(msg, { red: true }); }
  function soundStop() {
    SND.gen++;
    const { ws, dec, node, ctx, wake } = SND;
    SND.ws = SND.dec = SND.node = SND.ctx = SND.wake = null;
    if (wake) for (const k of WAKE) document.removeEventListener(k, wake, true);
    if (ws) { ws.onmessage = ws.onclose = null; ws.close(); }
    if (dec && dec.state !== "closed") try { dec.close(); } catch { /* gone */ }
    if (node) node.disconnect();
    if (ctx) ctx.close().catch(() => {});
  }
  // A browser may keep sound back until the page is tapped.
  const WAKE = ["pointerup", "keydown"];
  function soundWake(ctx) {
    if (SND.ctx !== ctx || ctx.state !== "suspended") return;
    SND.wake = () => ctx.resume().catch(() => {});
    for (const k of WAKE) document.addEventListener(k, SND.wake, true);
    toast("Tap anywhere to hear the sound");
  }
  // Asked with a time limit: a device's decoder may never answer.
  async function canOpus() {
    if (SND.noOpus || !window.AudioDecoder || !window.EncodedAudioChunk) return false;
    try { return (await late(window.AudioDecoder.isConfigSupported({ codec: "opus", sampleRate: 48000, numberOfChannels: 2 }), 2000, "")).supported; } catch { return false; }
  }
  async function soundStart(tapped) {
    soundStop();
    const gen = SND.gen, id = V.id, AC = window.AudioContext, old = () => gen !== SND.gen;
    if (!AC || !window.isSecureContext || !window.AudioWorkletNode) { soundOff("This browser can't play sound here: open ONISM on 127.0.0.1 or over https", tapped); return; }
    const ctx = SND.ctx = new AC({ sampleRate: 48000, latencyHint: "interactive" });
    ctx.resume().catch(() => {}); // now, while it still counts as a tap
    try {
      const [, opus] = await Promise.all([late(ctx.audioWorklet.addModule("/sound.js"), 8000, "the player didn't load"), canOpus()]);
      if (old()) return;
      const r = await api("/api/x/vnc/sound", { sid: V.sid, opus });
      if (old()) return;
      if (r.needs_setup) { soundOff("", tapped); if (tapped) await needs(id, r, "Can't play " + V.title + "'s sound yet"); return; }
      const node = SND.node = new AudioWorkletNode(ctx, "onism-sound", { numberOfInputs: 0, outputChannelCount: [2] });
      node.connect(ctx.destination);
      SND.opus = r.opus; SND.got = SND.played = SND.level = 0;
      const play = (l, rt) => {
        if (old()) return;
        let m = 0; for (let i = 0; i < l.length; i += 16) m = Math.max(m, Math.abs(l[i]));
        SND.level = m; SND.played++;
        node.port.postMessage([l, rt], [l.buffer, rt.buffer]);
      };
      const plain = () => { if (old()) return; SND.noOpus = true; soundStart(); }; // no Opus after all: plain samples
      if (r.opus) {
        SND.dec = new window.AudioDecoder({
          output: (d) => {
            const n = d.numberOfFrames, l = new Float32Array(n), rt = new Float32Array(n);
            d.copyTo(l, { planeIndex: 0, format: "f32-planar" });
            d.copyTo(rt, { planeIndex: d.numberOfChannels > 1 ? 1 : 0, format: "f32-planar" });
            d.close(); play(l, rt);
          },
          error: plain,
        });
        SND.dec.configure({ codec: "opus", sampleRate: 48000, numberOfChannels: 2 });
      }
      const ws = SND.ws = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/vnc/sound?t=" + encodeURIComponent(r.ticket));
      ws.binaryType = "arraybuffer";
      ws.onmessage = (e) => {
        const n = SND.got++;
        if (!r.opus) {
          const s = new Int16Array(e.data), l = new Float32Array(s.length / 2), rt = new Float32Array(s.length / 2);
          for (let i = 0; i < l.length; i++) { l[i] = s[2 * i] / 32768; rt[i] = s[2 * i + 1] / 32768; }
          play(l, rt); return;
        }
        if (n === 100 && !SND.played) { plain(); return; } // two seconds, and nothing came out
        try { SND.dec.decode(new window.EncodedAudioChunk({ type: "key", timestamp: n * 20000, data: e.data })); } catch { plain(); }
      };
      // A lost connection takes the picture along, which then starts both
      // again; only when the picture stays did the sound alone stop.
      ws.onclose = () => setTimeout(() => { if (!old() && V.up) soundOff("The sound from " + V.title + " stopped"); }, 1500);
      setTimeout(soundWake, 1000, ctx);
      if (tapped) toast("Playing " + V.title + "'s sound here");
    } catch (e) { if (!old()) { soundOff("", tapped); oops(e); } }
  }

  // ---------- login to the VNC server ----------
  async function askLogin(rfb, types) {
    clearTimeout(V.slow); // typing a password takes as long as it takes
    const it = itemOf(V.id), user = types.includes("username");
    const u = h("input", { class: "field", placeholder: "User name", "aria-label": "User name", autocapitalize: "off", autocorrect: "off", spellcheck: "false", autocomplete: "off" });
    u.value = (it && (fv(it, "vnc_user") || (user ? fv(it, "user") : ""))) || "";
    const p = h("input", { class: "field", type: "password", placeholder: "Password", "aria-label": "Password", autocomplete: "off" });
    const keep = h("input", { type: "checkbox" }); keep.checked = true;
    const ok = await modal(V.title + " asks for a password", [
      h("p", { class: "set-note", text: "This is the VNC server's own password, which may differ from the computer's login." }),
      user ? u : null, p,
      h("label", { class: "check-row" }, keep, h("span", null, h("b", { text: "Remember it" }), h("span", { class: "row-sub", text: "Encrypted, on this server's item" }))),
    ].filter(Boolean), [{ text: "Cancel", value: false }, { text: "Connect", value: true, cls: "btn-light", submit: true }], { focus: true });
    if (V.rfb !== rfb) { // the server didn't wait: use it on the next try
      if (ok) { V.asked = { username: u.value.trim(), password: p.value, save: keep.checked }; V.badPass = false; }
      return;
    }
    if (!ok) { V.gaveUp = true; rfb.disconnect(); return; }
    V.asked = { username: user ? u.value.trim() : "", password: p.value, save: keep.checked };
    V.badPass = false;
    rfb.sendCredentials(user ? { username: V.asked.username, password: p.value } : { password: p.value });
  }
  async function saveLogin(id, a) {
    const it = itemOf(id);
    try {
      if (a.username && (!it || fv(it, "vnc_user") !== a.username)) await api("/api/server/field", { id, k: "vnc_user", v: a.username });
      await api("/api/server/field", { id, k: "vnc_pass", v: a.password });
      await SRV.refresh();
    } catch (e) { oops(e); }
  }
  async function settings(id) {
    const it = itemOf(id);
    if (!it) return;
    const has = hasSecret(it, "vnc_pass");
    const port = h("input", { class: "field", type: "number", min: "1", max: "65535", inputmode: "numeric", placeholder: "Found by itself", "aria-label": "VNC port" });
    port.value = fv(it, "vnc_port");
    const user = h("input", { class: "field", placeholder: "Only if it asks for one", "aria-label": "VNC user name", autocapitalize: "off", autocorrect: "off", spellcheck: "false", autocomplete: "off" });
    user.value = fv(it, "vnc_user");
    const pass = h("input", { class: "field", type: "password", placeholder: has ? "Saved. Type a new one to change it" : "Only if it asks for one", "aria-label": "VNC password", autocomplete: "new-password" });
    const row = (label, el) => h("label", { class: "scr-set" }, h("span", { class: "label", text: label }), el);
    const v = await modal("Screen of " + it.title, [
      h("p", { class: "set-note", text: "On Hyprland and similar desktops ONISM shows the screen with wayvnc, only while you watch, and needs nothing here. Otherwise it uses the VNC server running there. All of it goes through SSH, so the VNC port can stay closed to the network." }),
      row("Port", port), row("User name", user), row("Password", pass),
    ], [{ text: "Cancel", value: null }, has ? { text: "Forget password", value: "forget" } : null, { text: "Save", value: "save", cls: "btn-light", submit: true }].filter(Boolean));
    if (!v) return;
    try {
      const set = (k, val) => api("/api/server/field", { id, k, v: val });
      if (v === "forget") await set("vnc_pass", "");
      else {
        if (port.value.trim() !== fv(it, "vnc_port")) await set("vnc_port", port.value.trim());
        if (user.value.trim() !== fv(it, "vnc_user")) await set("vnc_user", user.value.trim());
        if (pass.value) await set("vnc_pass", pass.value);
      }
      V.badPass = false; V.asked = null;
      await SRV.refresh();
      toast(v === "forget" ? "Password forgotten" : "Saved");
    } catch (e) { oops(e); }
  }

  // ---------- the page ----------
  function show() {
    build();
    V.el.hidden = false;
    document.body.classList.add("term-open");
    document.documentElement.style.overflow = "hidden";
    if (!(history.state && history.state.scr)) history.pushState({ scr: 1 }, "");
    V.full = { w: 0, h: 0 }; V.kbd = false;
    V.ptr.hidden = true; // shown once there is a picture to point at
    awake(true);
    viewport();
  }
  function close(fromBack) {
    if (!V.id) return;
    V.id = null; V.gen++;
    clearTimeout(V.retry); clearTimeout(V.away); clearTimeout(V.slow);
    if (G.down) { G.down = 0; }
    drop();
    V.asked = null; V.clip = ""; V.sid = "";
    V.box.blur(); SRV.typeDone();
    V.el.hidden = true;
    V.pic.replaceChildren();
    document.body.classList.remove("term-open");
    document.documentElement.style.overflow = "";
    V.side = false; awake(false);
    if (fromBack !== true && history.state && history.state.scr) history.back();
  }
  window.addEventListener("popstate", () => {
    if (!V.id || (history.state && history.state.scr)) return;
    // Back with a dialog open closes the dialog, not the screen under it.
    if (window.OnismBack && window.OnismBack()) { history.pushState({ scr: 1 }, ""); return; }
    close(true);
  });
  // Keep the phone's screen on, hide its bars, turn it sideways if asked.
  let lock = null;
  function awake(on) {
    const nv = NV();
    if (nv && nv.screenView) { try { nv.screenView(on, on && V.side); } catch { /* old app */ } return; }
    if (on) { if (navigator.wakeLock && !lock) navigator.wakeLock.request("screen").then((l) => { if (!V.id) l.release(); else { lock = l; l.addEventListener("release", () => { lock = null; }); } }).catch(() => {}); } else if (lock) { lock.release().catch(() => {}); lock = null; }
  }
  function status(s) { if (V.stat) { V.stat.textContent = s; V.stat.hidden = !s; V.stat.classList.toggle("mid", !V.seen); } }
  function quality() { const p = PICS[V.pictureKind]; if (V.rfb) { V.rfb.qualityLevel = p[2]; V.rfb.compressionLevel = p[3]; } }

  function build() {
    if (V.el) return;
    V.el = $("scr");
    V.pic = h("div", { class: "scr-pic" });
    V.ptr = h("div", { class: "scr-ptr", hidden: true, "aria-hidden": "true" });
    V.ptr.innerHTML = '<svg viewBox="0 0 24 24"><path d="M4 2.5v17l4.6-4.3 2.9 6.6 3.1-1.4-2.9-6.4 6.3-.4z" fill="#fff" stroke="#000" stroke-width="1.4" stroke-linejoin="round"/></svg>';
    V.stat = h("div", { class: "term-status", role: "status", hidden: true });
    V.stage = h("div", { class: "scr-stage" }, V.pic, V.ptr, V.stat);
    V.box = h("textarea", { class: "term-in", rows: 1, autocapitalize: "off", autocorrect: "off", spellcheck: "false", enterkeyhint: "enter", "aria-label": "Typing on the computer" });
    V.box.addEventListener("keydown", hardKey, true); // before the shared handler
    SRV.typeBox(V.box, TO);
    V.box.addEventListener("focus", drawKeys); V.box.addEventListener("blur", drawKeys);
    V.keys = h("div", { class: "term-keys scr-keys" });
    V.bar = h("div", { class: "scr-bar" },
      h("button", { type: "button", class: "icon-btn", "aria-label": "Close the screen", onclick: () => close() }, icon("back")),
      V.keys,
      h("button", { type: "button", class: "icon-btn", "aria-label": "More", onclick: menu }, icon("more")));
    V.el.replaceChildren(V.stage, V.bar, V.box);
    gestures(V.stage);
    drawKeys();
  }

  // ---------- size, zoom, position ----------
  // The picture is `scale` of the desktop's size. noVNC scales its canvas to
  // fill V.pic, so zooming is making V.pic larger than the stage.
  const fit = () => Math.min(V.full.w / V.fw, V.full.h / V.fh);
  const scale = () => fit() * V.zoom;
  const clamp = (v, a, b) => Math.max(a, Math.min(b, v));
  function size() {
    const cv = V.pic.querySelector("canvas");
    if (!cv || !V.up) return;
    if (cv.width === V.fw && cv.height === V.fh) return;
    V.fw = cv.width; V.fh = cv.height;
    if (V.px < 0 || V.px >= V.fw || V.py >= V.fh) { V.px = V.fw / 2; V.py = V.fh / 2; }
    if (touch()) V.ptr.hidden = false;
    place();
  }
  function viewport() {
    if (!V.id) return;
    const vv = window.visualViewport;
    if (vv) { V.el.style.height = vv.height + "px"; V.el.style.top = vv.offsetTop + "px"; }
    const w = V.stage.clientWidth, hh = V.stage.clientHeight;
    // The keyboard makes the stage lower, not the picture smaller: the fit
    // stays the one without it, and the view follows the pointer.
    const turned = w !== V.full.w;
    if (turned || hh > V.full.h) V.full = { w, h: hh };
    // Android's Back hides the keyboard but leaves the box focused: let go
    // of it, so the keyboard button opens it again with one tap.
    const kbd = V.full.h - hh > 100;
    if (V.kbd && !kbd && !turned && document.activeElement === V.box) V.box.blur();
    V.kbd = kbd;
    place(true);
  }
  // Put the picture where ox, oy say (kept inside the stage); follow: move
  // the view so the pointer is in it.
  function place(follow) {
    if (!V.fw || !V.full.w) return;
    const s = scale(), w = V.fw * s, hh = V.fh * s, sw = V.stage.clientWidth, sh = V.stage.clientHeight;
    if (follow) {
      const mx = Math.min(70, sw / 4), my = Math.min(70, sh / 4), x = V.px * s, y = V.py * s;
      if (x + V.ox < mx) V.ox = mx - x; else if (x + V.ox > sw - mx) V.ox = sw - mx - x;
      if (y + V.oy < my) V.oy = my - y; else if (y + V.oy > sh - my) V.oy = sh - my - y;
    }
    V.ox = w <= sw ? (sw - w) / 2 : clamp(V.ox, sw - w, 0);
    V.oy = hh <= sh ? (sh - hh) / 2 : clamp(V.oy, sh - hh, 0);
    V.pic.style.width = w + "px"; V.pic.style.height = hh + "px";
    V.pic.style.transform = "translate(" + V.ox + "px," + V.oy + "px)";
    V.ptr.style.transform = "translate(" + (V.ox + V.px * s) + "px," + (V.oy + V.py * s) + "px)";
  }
  function zoomTo(z, cx, cy) { // around a point of the stage
    const s0 = scale(), x = (cx - V.ox) / s0, y = (cy - V.oy) / s0;
    V.zoom = clamp(z, 1, ZOOM_MAX);
    const s = scale();
    V.ox = cx - x * s; V.oy = cy - y * s;
    place();
  }
  if (window.visualViewport) window.visualViewport.addEventListener("resize", viewport);
  window.addEventListener("resize", viewport);

  // ---------- pointer ----------
  // noVNC takes mouse positions in its canvas's CSS pixels.
  const at = () => { const s = V.rfb._display.scale; return [(Math.floor(V.px) + 0.5) * s, (Math.floor(V.py) + 0.5) * s]; };
  const live = () => V.up && V.rfb && !V.look;
  function moveTo(x, y) {
    V.px = clamp(x, 0, V.fw - 1); V.py = clamp(y, 0, V.fh - 1);
    if (live()) V.rfb._handleMouseMove(...at());
  }
  function button(mask) { if (live()) V.rfb._handleMouseButton(...at(), mask); }
  const LEFT = 1, MIDDLE = 2, RIGHT = 4, WHEEL_UP = 8, WHEEL_DOWN = 16, WHEEL_LEFT = 32, WHEEL_RIGHT = 64;
  function click(mask) {
    withMods(() => { button(mask); button(0); });
    buzz("tick");
    const p = V.ptr; p.classList.remove("hit"); void p.offsetWidth; p.classList.add("hit");
  }

  // ---------- touch ----------
  // Touchpad: one finger moves the pointer, a tap clicks. Direct: a tap
  // clicks where the finger is, one finger scrolls. In both, two fingers
  // tap for a right click and pinch to zoom, a long press is a right click,
  // and a long press (or a double tap) that then moves drags.
  const G = { n: 0, kind: "", x: 0, y: 0, x0: 0, y0: 0, t0: 0, last: 0, hold: 0, down: 0, lastTap: 0, second: false, d0: 0, z0: 1, ax: 0, ay: 0 };
  const TAP_MS = 320, HOLD_MS = 450, STEP = 14;
  function gestures(el) {
    const opt = { capture: true, passive: false };
    const pt = (e) => {
      const r = el.getBoundingClientRect(), t = Array.from(e.touches).slice(0, 2);
      return { x: t.reduce((a, b) => a + b.clientX, 0) / t.length - r.left, y: t.reduce((a, b) => a + b.clientY, 0) / t.length - r.top, d: t.length > 1 ? Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY) : 0 };
    };
    const own = (fn) => (e) => { e.preventDefault(); e.stopPropagation(); if (V.up) fn(e); }; // noVNC's own gestures stay out of it
    el.addEventListener("touchstart", own((e) => {
      V.ptr.hidden = false;
      const p = pt(e), n = e.touches.length;
      clearTimeout(G.hold);
      if (n === 1) {
        Object.assign(G, { n: 1, kind: "", x0: p.x, y0: p.y, t0: e.timeStamp, ax: 0, ay: 0 });
        G.second = e.timeStamp - G.lastTap < 300;
        G.hold = setTimeout(() => { if (G.n === 1 && !G.kind) { G.kind = "hold"; aim(G.x0, G.y0); buzz("success"); } }, HOLD_MS);
      } else if (G.kind !== "drag") { G.n = Math.max(G.n, n); if (G.kind !== "pinch" && G.kind !== "pan" && G.kind !== "scroll") G.kind = ""; G.x0 = p.x; G.y0 = p.y; G.d0 = p.d; G.z0 = V.zoom; G.ax = G.ay = 0; }
      G.x = p.x; G.y = p.y; G.last = e.timeStamp;
    }), opt);
    el.addEventListener("touchmove", own((e) => {
      const p = pt(e), dx = p.x - G.x, dy = p.y - G.y, far = Math.hypot(p.x - G.x0, p.y - G.y0);
      const dt = Math.max(1, e.timeStamp - G.last);
      if (G.n === 1 && e.touches.length === 1) {
        if (!G.kind || G.kind === "hold") {
          if (far < 7) return; // still a tap
          clearTimeout(G.hold);
          if (G.kind === "hold" || G.second) { aim(G.x0, G.y0); G.kind = "drag"; modsDown(); G.down = LEFT; button(LEFT); } else G.kind = V.mode === "pad" ? "move" : "scroll";
        }
        if (G.kind === "scroll") wheel(dx, dy);
        else {
          // Faster fingers carry the pointer further, as on a touchpad.
          const v = Math.hypot(dx, dy) / dt, k = V.mode === "pad" ? clamp(0.75 + v * 1.1, 0.75, 2.6) : 1, s = scale();
          if (G.kind === "drag" && V.mode === "direct") { const q = toDesk(p.x, p.y); moveTo(q[0], q[1]); } else moveTo(V.px + dx * k / s, V.py + dy * k / s);
          place(true);
        }
      } else if (e.touches.length >= 2 && G.kind !== "drag") {
        if (!G.kind) {
          if (Math.abs(p.d - G.d0) > 24) G.kind = "pinch";
          else if (far > 10) G.kind = V.mode === "direct" && V.zoom > 1.01 ? "pan" : "scroll";
          else return;
          G.d0 = p.d; G.z0 = V.zoom;
        }
        if (G.kind === "pinch") { V.ox += dx; V.oy += dy; zoomTo(G.z0 * p.d / G.d0, p.x, p.y); } else if (G.kind === "pan") { V.ox += dx; V.oy += dy; place(); } else wheel(dx, dy);
      }
      G.x = p.x; G.y = p.y; G.last = e.timeStamp;
    }), opt);
    const end = (cancel) => own((e) => {
      if (e.touches.length) { const p = pt(e); G.x = p.x; G.y = p.y; return; } // a finger is still down
      clearTimeout(G.hold);
      const quick = e.timeStamp - G.t0 < TAP_MS;
      if (G.kind === "drag") { G.down = 0; button(0); modsUp(); } else if (!cancel && G.kind === "hold") click(RIGHT);
      else if (!cancel && !G.kind && quick) {
        if (G.n === 1) { aim(G.x0, G.y0); click(LEFT); } else { if (V.mode === "direct") aim(G.x0, G.y0); click(G.n === 2 ? RIGHT : MIDDLE); }
      }
      G.lastTap = !G.kind && quick && G.n === 1 ? e.timeStamp : 0;
      G.n = 0; G.kind = "";
    });
    el.addEventListener("touchend", end(false), opt);
    el.addEventListener("touchcancel", end(true), opt);
    // A mouse on a touch device: the drawn pointer would only be in the way.
    el.addEventListener("mousemove", () => { V.ptr.hidden = true; }, { passive: true });
  }
  const toDesk = (x, y) => [(x - V.ox) / scale(), (y - V.oy) / scale()];
  // Direct touch: the pointer goes to the finger first.
  function aim(x, y) { if (V.mode !== "direct") return; const q = toDesk(x, y); moveTo(q[0], q[1]); place(); }
  // Fingers move the page, as everywhere on a phone: up shows what's below.
  function wheel(dx, dy) {
    G.ax += dx; G.ay += dy;
    while (Math.abs(G.ay) >= STEP) { const up = G.ay > 0; G.ay += up ? -STEP : STEP; button(up ? WHEEL_UP : WHEEL_DOWN); button(0); }
    while (Math.abs(G.ax) >= STEP * 2) { const l = G.ax > 0; G.ax += l ? -STEP * 2 : STEP * 2; button(l ? WHEEL_LEFT : WHEEL_RIGHT); button(0); }
  }

  // ---------- keys ----------
  const KEY = { esc: 0xff1b, tab: 0xff09, back: 0xff08, enter: 0xff0d, del: 0xffff, ins: 0xff63, left: 0xff51, up: 0xff52, right: 0xff53, down: 0xff54, home: 0xff50, end: 0xff57, pgup: 0xff55, pgdn: 0xff56, ctrl: 0xffe3, shift: 0xffe1, alt: 0xffe9, super: 0xffeb };
  for (let i = 1; i <= 12; i++) KEY["f" + i] = 0xffbd + i;
  const MODS = ["ctrl", "shift", "alt", "super"];
  const DOMKEY = { Escape: "esc", Tab: "tab", Enter: "enter", Delete: "del", Insert: "ins", ArrowLeft: "left", ArrowUp: "up", ArrowRight: "right", ArrowDown: "down", Home: "home", End: "end", PageUp: "pgup", PageDown: "pgdn", Backspace: "back" };
  const key = (sym, down) => { if (live()) V.rfb.sendKey(sym, null, down); };
  function modsDown() { for (const m of V.mods) key(KEY[m], true); }
  function modsUp() { if (!V.mods.size) return; for (const m of V.mods) key(KEY[m], false); V.mods.clear(); drawKeys(); }
  function withMods(fn) { modsDown(); try { fn(); } finally { modsUp(); } }
  function tapKey(name) { withMods(() => { key(KEY[name], true); key(KEY[name], false); }); }
  function tapChar(ch) {
    if (ch === "\n" || ch === "\r") { tapKey("enter"); return; }
    if (ch === "\t") { tapKey("tab"); return; }
    if (ch === "\x7f" || ch === "\b") { tapKey("back"); return; }
    const sym = keysyms.lookup(ch.codePointAt(0));
    if (sym) withMods(() => { key(sym, true); key(sym, false); });
  }
  const ARROW = { A: "up", B: "down", C: "right", D: "left" };
  // Text as key presses. A long one goes in small parts, so a slow computer keeps up.
  let queue = Promise.resolve();
  function typeText(s) {
    const parts = [];
    for (const m of String(s).matchAll(/\x1b[[O]([ABCD])|([^\x1b])/gu)) parts.push(m[1] ? { k: ARROW[m[1]] } : { c: m[2] });
    const some = (list) => { for (const p of list) if (p.k) tapKey(p.k); else tapChar(p.c); };
    if (parts.length <= 40) { queue = queue.then(() => some(parts)); return queue; }
    for (let i = 0; i < parts.length; i += 20) queue = queue.then(() => { some(parts.slice(i, i + 20)); return new Promise((r) => setTimeout(r, 12)); });
    return queue;
  }
  // Where the shared phone typing (servers.js) sends what it makes out.
  const TO = { sink: typeText, x: { paste: typeText }, get item() { return V.id; } };
  // Real keys while the typing box has the focus: as they are, with their
  // Ctrl, Alt… Letters and Backspace change the box, which sends them.
  function hardKey(e) {
    if (e.isComposing || e.keyCode === 229) return;
    const combo = e.ctrlKey || e.altKey || e.metaKey;
    const name = DOMKEY[e.key] || (/^F([1-9]|1[0-2])$/.test(e.key) ? e.key.toLowerCase() : "");
    if (name === "back" && !combo) return;
    if (!name && !(combo && Array.from(e.key).length === 1)) return;
    e.preventDefault(); e.stopImmediatePropagation();
    if (e.ctrlKey) V.mods.add("ctrl"); if (e.altKey) V.mods.add("alt"); if (e.metaKey) V.mods.add("super"); if (e.shiftKey) V.mods.add("shift");
    if (name) tapKey(name); else tapChar(e.key);
  }

  // [label or #icon, key, spoken name]
  const KEYBAR = [["#keyboard", "kbd", "Keyboard"], ["#mouse", "mode", "Touchpad or direct touch"], ["#key", "pass", "Type a saved password"], ["#paste", "paste", "Paste text"], ["#sound", "snd", "Play its sound here"], null,
    ["esc", "esc"], ["tab", "tab"], ["super", "super"], ["ctrl", "ctrl"], ["alt", "alt"], ["shift", "shift"], ["←", "left", "Left"], ["↑", "up", "Up"], ["↓", "down", "Down"], ["→", "right", "Right"], ["⌫", "back", "Backspace"], ["⏎", "enter", "Enter"], ["del", "del"],
    ["home", "home"], ["end", "end"], ["pgup", "pgup"], ["pgdn", "pgdn"], null, ...Array.from({ length: 12 }, (_, i) => ["F" + (i + 1), "f" + (i + 1)])];
  const REPEAT = ["left", "up", "down", "right", "back", "del", "pgup", "pgdn"];
  if (!C.ICONS.mouse) C.ICONS.mouse = '<svg viewBox="0 0 24 24" class="ico"><rect x="7" y="3.5" width="10" height="17" rx="5" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M12 7.5v3" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
  if (!C.ICONS.sound) C.ICONS.sound = '<svg viewBox="0 0 24 24" class="ico"><path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="M15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a7.8 7.8 0 0 1 0 11" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
  function press(k) {
    if (k === "snd") { soundToggle(); return; }
    if (k === "kbd") { if (document.activeElement === V.box) V.box.blur(); else V.box.focus({ preventScroll: true }); return; }
    if (k === "mode") { setMode(V.mode === "pad" ? "direct" : "pad"); return; }
    if (k === "pass") { password(); return; }
    if (k === "paste") { paste(); return; }
    buzz("tick");
    if (MODS.includes(k)) {
      if (!V.mods.has(k)) V.mods.add(k);
      else { V.mods.delete(k); if (k === "super") { key(KEY.super, true); key(KEY.super, false); } } // twice: Super on its own
      drawKeys(); return;
    }
    tapKey(k);
  }
  let letGo = () => {};
  function drawKeys() {
    const box = V.keys;
    if (!box) return;
    letGo(); // the buttons are made anew: the held one won't hear its release
    const left = box.scrollLeft;
    const on = (k) => V.mods.has(k) || (k === "kbd" && document.activeElement === V.box) || (k === "mode" && V.mode === "direct") || (k === "snd" && SND.want);
    const fingers = touch(); // a laptop has its own keyboard and mouse
    box.replaceChildren(...KEYBAR.filter((k) => fingers || !k || (k[1] !== "kbd" && k[1] !== "mode")).map((k) => {
      if (!k) return h("span", { class: "tkey-sep", "aria-hidden": "true" });
      const [label, v, title] = k, ico = label[0] === "#";
      const b = h("button", { type: "button", class: "tkey" + (ico ? " ico-key" : "") + (on(v) ? " on" : ""), title: title || null, "aria-label": title || label, "aria-pressed": MODS.includes(v) || v === "kbd" || v === "mode" || v === "snd" ? String(on(v)) : null }, ico ? icon(label.slice(1)) : label);
      // A tap presses the key; a drag scrolls the row. pointerdown is
      // cancelled so the keyboard stays up. Some keys repeat while held.
      let x0 = 0, on1 = false, held = false, t1 = 0, t2 = 0;
      const stop = () => { clearTimeout(t1); clearInterval(t2); on1 = false; };
      b.addEventListener("pointerdown", (e) => {
        e.preventDefault(); letGo(); letGo = stop; x0 = e.clientX; on1 = true; held = false;
        if (REPEAT.includes(v)) t1 = setTimeout(() => { if (!on1) return; held = true; press(v); t2 = setInterval(() => press(v), 70); }, 380);
      });
      b.addEventListener("pointermove", (e) => { if (on1 && Math.abs(e.clientX - x0) > 8) stop(); });
      b.addEventListener("pointerup", () => { const tap = on1 && !held; stop(); if (tap) press(v); });
      b.addEventListener("pointercancel", stop);
      b.addEventListener("pointerleave", stop);
      // Enter or Space on a focused key. Some WebViews give a finger's click
      // detail 0 as well: that tap was handled above.
      b.addEventListener("click", (e) => { if (e.detail === 0 && !e.pointerType) press(v); else e.preventDefault(); });
      return b;
    }));
    box.scrollLeft = left;
  }
  function setMode(m) {
    V.mode = m; put(MODE_KEY, m); drawKeys();
    toast(m === "pad" ? "Touchpad: slide to move the pointer, tap to click" : "Direct touch: tap where you want to click, slide to scroll");
  }
  async function password() {
    const typing = document.activeElement === V.box;
    await SRV.typePassword(TO);
    back(typing);
  }
  function back(typing) { if (!V.id) return; if (typing) V.box.focus({ preventScroll: true }); else if (!touch() && V.rfb) V.rfb.focus(); }
  async function paste() {
    const typing = document.activeElement === V.box;
    const ta = h("textarea", { class: "field srv-ta", rows: 4, placeholder: "Paste or write text here", "aria-label": "Text for the computer", autocapitalize: "off", autocorrect: "off", spellcheck: "false" });
    try { ta.value = (await navigator.clipboard.readText()) || ""; } catch { /* not allowed: pasted by hand */ }
    const v = await modal("Text for " + V.title, [ta, h("p", { class: "set-note", text: "Type it presses the keys where the cursor is. To its clipboard lets you paste there with Ctrl+V." })],
      [{ text: "Cancel", value: null }, { text: "To its clipboard", value: "clip" }, { text: "Type it", value: "type", cls: "btn-light" }], { focus: true });
    if (v && ta.value && live()) {
      if (v === "type") typeText(ta.value);
      else { V.clip = ta.value; V.rfb.clipboardPasteFrom(ta.value); toast("On " + V.title + "'s clipboard. Paste there with Ctrl+V."); }
    }
    back(typing);
  }

  // ---------- menu ----------
  async function menu() {
    const typing = document.activeElement === V.box, nv = NV();
    const act = await modal(V.title, [], [
      touch() ? { ico: "mouse", text: "Touch", note: V.mode === "pad" ? "Touchpad" : "Direct", value: "mode" } : null,
      V.zoom > 1.01 ? { ico: "split", text: "Fit the whole screen", value: "fit" } : null,
      nv && nv.screenView ? { ico: "phone", text: V.side ? "Turn back upright" : "Turn sideways", value: "side" } : null,
      { ico: "sound", text: "Sound", note: SND.want ? "Plays here" : "Off", value: "snd" },
      { ico: "image", text: "Picture", note: PICS[V.pictureKind][0], value: "pic" },
      { ico: "eye", text: "Look only", note: V.look ? "On: nothing is sent" : "Off", value: "look" },
      V.wayvnc ? { ico: "desktop", text: "Next monitor", value: "out" } : null,
      { ico: "key", text: "Type a saved password", value: "pass" },
      { ico: "paste", text: "Send text", value: "paste" },
      V.clip ? { ico: "copy", text: "Copy what was copied there", value: "copy" } : null,
      { ico: "keyboard", text: "Ctrl+Alt+Del", value: "cad" },
      { ico: "sliders", text: "Screen settings", value: "set" },
      { ico: "refresh", text: "Reconnect", value: "re" },
      { ico: "x", text: "Close", value: "close" },
    ].filter(Boolean), { menu: true });
    if (!V.id) return;
    if (act === "mode") setMode(V.mode === "pad" ? "direct" : "pad");
    else if (act === "fit") { V.zoom = 1; place(); }
    else if (act === "side") { V.side = !V.side; awake(true); }
    else if (act === "snd") soundToggle();
    else if (act === "pic") {
      const p = await modal("Picture", [], Object.entries(PICS).map(([k, x]) => ({ text: x[0], note: k === V.pictureKind ? "Chosen" : x[1], value: k })), { menu: true });
      if (p) { V.pictureKind = p; put(PIC_KEY, p); quality(); }
    } else if (act === "look") { V.look = !V.look; V.mods.clear(); drawKeys(); if (V.rfb) V.rfb.viewOnly = V.look; status(V.look ? "look only" : ""); }
    else if (act === "out") await busy(null, () => api("/api/x/vnc/output", { sid: V.sid }));
    else if (act === "pass") { await SRV.typePassword(TO); }
    else if (act === "paste") { await paste(); }
    else if (act === "copy") copyText(V.clip, "Text");
    else if (act === "cad") { V.mods.clear(); V.mods.add("ctrl"); V.mods.add("alt"); tapKey("del"); }
    else if (act === "set") { const id = V.id; await settings(id); }
    else if (act === "re") { V.tries = 0; V.badPass = false; drop(); reopen(); }
    else if (act === "close") { close(); return; }
    back(typing);
  }

  window.OnismScreen = {
    open, settings, close,
    _state: () => ({ id: V.id, up: V.up, zoom: V.zoom, mode: V.mode, px: Math.round(V.px), py: Math.round(V.py), fw: V.fw, fh: V.fh, ox: V.ox, oy: V.oy, scale: V.fw ? scale() : 0, mods: [...V.mods], status: V.stat ? V.stat.textContent : "", sound: { want: SND.want, on: !!SND.ws && SND.ws.readyState === 1, opus: SND.opus, got: SND.got, played: SND.played, level: SND.level, ctx: SND.ctx ? SND.ctx.state : "" } }),
  };
})();

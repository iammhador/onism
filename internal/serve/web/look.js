// ONISM look: light/dark mode and accent colour, per device (localStorage).
// Loaded in <head> without defer so the right theme is there before the
// first paint (inline scripts are blocked by the CSP). app.js uses
// window.OnismLook for the Settings → Appearance controls.
(() => {
  "use strict";
  function store(fn) { try { return fn(); } catch { return null; } }
  const ACCENTS = [
    ["oni", "Oni red", "#E8435F"], // the app icon's own colour: the usual one
    ["blue", "Blue", "#2F7DF6"], ["violet", "Violet", "#7C5CFF"], ["pink", "Pink", "#E0358A"], ["red", "Red", "#E5484D"],
    ["orange", "Orange", "#F2600C"], ["amber", "Amber", "#E0A100"], ["lime", "Lime", "#7CB518"], ["green", "Green", "#16A34A"],
    ["teal", "Teal", "#0E9F9A"], ["mono", "Mono", ""],
  ];
  // 3: the accent matches the app icon (the oni's red). A choice saved before
  // that keeps its light/dark mode and its colour, except blue: blue was what
  // every device had, so it moves to the new usual one (Blue is still there to pick).
  const LOOK_KEY = "vault.look3", LOOK_OLD = "vault.look2";
  function loadLook() {
    let v = store(() => JSON.parse(localStorage.getItem(LOOK_KEY) || "null"));
    if (!v) {
      v = store(() => JSON.parse(localStorage.getItem(LOOK_OLD) || "null")) || {};
      if (v.accent === "blue") v.accent = "";
    }
    return { mode: ["auto", "dark", "light"].includes(v.mode) ? v.mode : "auto", accent: ACCENTS.some((x) => x[0] === v.accent) ? v.accent : ACCENTS[0][0] };
  }
  function saveLook(l) { store(() => localStorage.setItem(LOOK_KEY, JSON.stringify(l))); applyLook(); }
  // Text on top of an accent: white, or dark on the light ones (amber, lime).
  function inkOn(hex) {
    const n = parseInt(hex.slice(1), 16), c = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2] > 0.36 ? "#141828" : "#fff";
  }
  const BG = { dark: "#141828", light: "#f2f4f9" };
  function applyLook() {
    const l = loadLook(), r = document.documentElement;
    const light = l.mode === "light" || (l.mode === "auto" && window.matchMedia && matchMedia("(prefers-color-scheme: light)").matches);
    r.setAttribute("data-theme", light ? "light" : "dark");
    r.setAttribute("data-accent", l.accent);
    const c = (ACCENTS.find((x) => x[0] === l.accent) || ACCENTS[0])[2];
    if (c) {
      const n = parseInt(c.slice(1), 16);
      r.style.setProperty("--accent", c);
      r.style.setProperty("--accent-soft", "rgba(" + ((n >> 16) & 255) + "," + ((n >> 8) & 255) + "," + (n & 255) + ",.16)");
      r.style.setProperty("--on-accent", inkOn(c));
    } else { // mono: the accent is the text colour
      r.style.setProperty("--accent", "var(--fg)");
      r.style.setProperty("--accent-soft", "rgba(128,134,160,.2)");
      r.style.setProperty("--on-accent", "var(--bg)");
    }
    for (const m of document.querySelectorAll('meta[name="theme-color"]')) m.setAttribute("content", light ? BG.light : BG.dark);
    const nv = window.VaultNative;
    if (nv && nv.setLook) store(() => nv.setLook(light));
  }
  applyLook();
  window.OnismLook = { ACCENTS, loadLook, saveLook, applyLook };
  if (window.matchMedia) store(() => matchMedia("(prefers-color-scheme: light)").addEventListener("change", applyLook));
})();

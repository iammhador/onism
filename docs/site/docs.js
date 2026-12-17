// The documentation's small helpers: colours, menu, copy buttons, search.
// The pages work without them.
(() => {
  "use strict";
  const root = document.documentElement;
  const store = { get: () => { try { return localStorage.getItem("onism-docs-theme"); } catch { return null; } }, set: (v) => { try { localStorage.setItem("onism-docs-theme", v); } catch { /* not allowed here */ } } };
  const dark = matchMedia("(prefers-color-scheme: dark)");
  const paint = () => { root.dataset.theme = store.get() || (dark.matches ? "dark" : "light"); };
  paint();
  dark.addEventListener("change", paint);

  addEventListener("DOMContentLoaded", () => {
    const $ = (s) => document.querySelector(s);
    $(".theme").onclick = () => { store.set(root.dataset.theme === "dark" ? "light" : "dark"); paint(); };

    const menu = $(".menu-btn");
    const open = (on) => { root.classList.toggle("menu-open", on); menu.setAttribute("aria-expanded", String(on)); menu.textContent = on ? "Close" : "Menu"; };
    menu.onclick = () => open(!root.classList.contains("menu-open"));
    const here = $(".menu [aria-current]");
    if (here && here.offsetTop > innerHeight - 160) $(".menu").scrollTop = here.offsetTop - 200;

    for (const b of document.querySelectorAll(".copy")) b.onclick = async () => {
      const code = b.previousElementSibling.textContent.trimEnd();
      try { await navigator.clipboard.writeText(code); b.textContent = "Copied"; } catch { getSelection().selectAllChildren(b.previousElementSibling); b.textContent = "Press Ctrl+C"; }
      setTimeout(() => { b.textContent = "Copy"; }, 1800);
    };

    // Marks where you are in "On this page".
    const links = [...document.querySelectorAll(".toc a")];
    const heads = links.map((a) => document.getElementById(decodeURIComponent(a.hash.slice(1))));
    if (links.length) {
      let waiting = false;
      const mark = () => {
        waiting = false;
        let at = heads.findLastIndex((h) => h.getBoundingClientRect().top < 130);
        if (innerHeight + scrollY > root.scrollHeight - 4) at = links.length - 1;
        links.forEach((a, i) => a.classList.toggle("here", i === at));
      };
      addEventListener("scroll", () => { if (!waiting) { waiting = true; requestAnimationFrame(mark); } }, { passive: true });
      mark();
    }

    search($("#q"), $("#hits"));
  });

  function search(box, list) {
    let parts = null, at = -1, loading;
    const load = () => loading || (loading = fetch("search.json").then((r) => { if (!r.ok) throw new Error(r.status); return r.json(); }).then((all) => {
      parts = all.map((x) => ({ ...x, head: x.h.toLowerCase(), page: x.p.toLowerCase(), text: x.t.toLowerCase() }));
    }).catch(() => { loading = null; }));
    const close = () => { list.hidden = true; box.setAttribute("aria-expanded", "false"); box.removeAttribute("aria-activedescendant"); at = -1; };
    const pick = (i) => {
      const all = [...list.querySelectorAll("a")];
      if (!all.length) return;
      at = (i + all.length) % all.length;
      all.forEach((a, n) => a.setAttribute("aria-selected", String(n === at)));
      all[at].scrollIntoView({ block: "nearest" });
      box.setAttribute("aria-activedescendant", all[at].id);
    };
    const find = (words) => parts.map((x) => {
      let score = 0;
      for (const w of words) {
        const s = (x.head.startsWith(w) ? 14 : x.head.includes(w) ? 9 : 0) + (x.page.includes(w) ? (x.h ? 4 : 12) : 0) + (x.text.includes(w) ? 2 : 0);
        if (!s) return null;
        score += s;
      }
      return { x, score };
    }).filter(Boolean).sort((a, b) => b.score - a.score).slice(0, 8).map((r) => r.x);
    const piece = (x, words) => { // the text around the first word found, with the words marked
      const first = Math.min(...words.map((w) => x.text.indexOf(w)).filter((i) => i >= 0));
      const from = Number.isFinite(first) && first > 50 ? x.t.lastIndexOf(" ", first - 40) + 1 : 0;
      const cut = (from ? "…" : "") + x.t.slice(from, from + 130) + (x.t.length > from + 130 ? "…" : "");
      const out = [], low = cut.toLowerCase();
      for (let i = 0; i < cut.length;) {
        const next = words.map((w) => [low.indexOf(w, i), w.length]).filter((m) => m[0] >= 0).sort((a, b) => a[0] - b[0] || b[1] - a[1])[0];
        if (!next) { out.push(cut.slice(i)); break; }
        const m = document.createElement("mark");
        m.textContent = cut.slice(next[0], next[0] + next[1]);
        out.push(cut.slice(i, next[0]), m);
        i = next[0] + next[1];
      }
      return out;
    };
    const draw = async () => {
      const words = box.value.toLowerCase().split(/\s+/).filter(Boolean);
      if (!words.length) { close(); return; }
      await load();
      const hits = parts ? find(words) : [];
      list.replaceChildren(...hits.map((x, i) => {
        const a = document.createElement("a"), b = document.createElement("b");
        a.href = x.u; a.id = "hit" + i; a.setAttribute("role", "option"); a.tabIndex = -1;
        a.onclick = close;
        b.textContent = x.h ? x.p + ": " + x.h : x.p;
        a.append(b, ...piece(x, words));
        return a;
      }));
      if (!hits.length) {
        const p = document.createElement("p");
        p.textContent = parts ? "Nothing found. Try one word, such as “backup”." : "The search didn't load. Try again.";
        list.append(p);
      }
      list.hidden = false;
      box.setAttribute("aria-expanded", "true");
      at = -1;
      if (hits.length) pick(0);
    };
    box.onfocus = load;
    box.oninput = draw;
    box.onkeydown = (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); pick(at + (e.key === "ArrowDown" ? 1 : -1)); }
      else if (e.key === "Enter") { const a = list.querySelectorAll("a")[at]; if (a && !list.hidden) a.click(); }
      else if (e.key === "Escape") { if (box.value) box.value = ""; else box.blur(); close(); }
    };
    addEventListener("pointerdown", (e) => { if (!e.target.closest(".find")) close(); });
    addEventListener("keydown", (e) => {
      if (e.key === "/" && !e.ctrlKey && !e.metaKey && !/^(INPUT|TEXTAREA)$/.test(document.activeElement.tagName)) { e.preventDefault(); box.focus(); }
    });
  }
})();

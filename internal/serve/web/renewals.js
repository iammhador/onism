// Renewals: subscriptions, bills, domains, servers: anything that comes back
// on a date. Each one is a reminder with a "renew" field; ONISM gives notice
// some days before and on the day, and "Paid" moves it to its next date.
(() => {
  "use strict";
  const C = window.OnismCore;
  if (!C) return;
  const { api, h, icon, toast, fail } = C;
  const modal = (...a) => window.OnismServers.modal(...a);

  const PERIODS = [["month", "Monthly"], ["year", "Yearly"], ["quarter", "Every 3 months"], ["week", "Weekly"], ["once", "Once"]];
  const PWORD = { month: "every month", year: "every year", quarter: "every 3 months", week: "every week", once: "once" };
  const REMIND = [[0, "On the day"], [1, "1 day before"], [3, "3 days"], [7, "7 days"], [14, "14 days"], [30, "30 days"]];
  const IDEAS = [["Internet bill", "month"], ["Spotify", "month"], ["Netflix", "month"], ["Phone bill", "month"], ["Electricity", "month"], ["Rent", "month"], ["Server / VPS", "month"], ["Domain", "year"]];

  const pad = (n) => String(n).padStart(2, "0");
  function localDate(iso) {
    const d = new Date(iso);
    return isNaN(d) ? "" : d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  }
  // A day and time on this device as the moment it is, zone included: the
  // engine may run in another time zone (a laptop's ONISM opened from afar).
  function moment(local) { const d = new Date(local); return isNaN(d) ? local : d.toISOString(); }
  // The day a domain ends, for the reminder: never later than the registry's
  // own day (an end at 23:59 UTC is already the next day east of it).
  function endDay(iso) { const here = localDate(iso), utc = String(iso).slice(0, 10); return /^\d{4}-\d\d-\d\d$/.test(utc) && utc < here ? utc : here; }
  function localTime(iso) {
    const d = new Date(iso);
    return isNaN(d) ? "09:00" : pad(d.getHours()) + ":" + pad(d.getMinutes());
  }
  function dateWords(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    const o = { weekday: "short", day: "numeric", month: "short" };
    if (d.getFullYear() !== new Date().getFullYear()) o.year = "numeric";
    return d.toLocaleDateString(undefined, o);
  }
  function dayWords(n) {
    return n < -1 ? -n + " days late" : n === -1 ? "1 day late" : n === 0 ? "today" : n === 1 ? "tomorrow" : "in " + n + " days";
  }
  function money(t) {
    const n = Number(t.month).toLocaleString(undefined, { maximumFractionDigits: 2 });
    const y = Number(t.year).toLocaleString(undefined, { maximumFractionDigits: 0 });
    const cur = t.currency || "";
    const put = (v) => (/^[A-Z]{2,5}$/.test(cur) ? v + " " + cur : cur + v);
    return put(n) + " a month · " + put(y) + " a year";
  }
  function glyphFor(it) {
    const t = (it.title || "").toLowerCase();
    if (it.domain || /domain|\.(com|net|org|io|dev|app|xyz)\b/.test(t)) return "globe";
    if (/server|vps|hosting|cloud|droplet/.test(t)) return "server";
    return it.renew === "once" ? "bell" : "refresh";
  }

  // One renewal as a row: how far away, what, and the button that settles it.
  function row(it, on) {
    const hot = it.days <= 0, soon = it.days > 0 && it.days <= it.remind;
    const n = Math.abs(it.days);
    const pill = h("div", { class: "rn-days" + (hot ? " hot" : soon ? " soon" : "") },
      h("span", { class: "rn-n", text: it.days === 0 ? "now" : n > 99 ? Math.round(n / 30) + "" : String(n) }),
      it.days === 0 ? null : h("span", { class: "rn-u", text: n > 99 ? "months" : it.days < 0 ? (n === 1 ? "day late" : "days late") : n === 1 ? "day" : "days" }));
    const sub = [dateWords(it.due), PWORD[it.renew] || it.renew, it.amount].filter(Boolean).join(" · ");
    const paid = h("button", { type: "button", class: "btn btn-light rn-paid", "aria-label": (it.renew === "once" ? "Done: " : "Paid: ") + it.title },
      icon("check"), h("span", { text: it.renew === "once" ? "Done" : "Paid" }));
    paid.addEventListener("click", async (e) => { e.stopPropagation(); paid.disabled = true; await settle(it); on.changed(); });
    return h("div", { class: "rn-row" }, pill,
      h("div", { class: "rn-main", role: "button", tabindex: "0", onclick: () => on.edit(it), onkeydown: (e) => { if (e.key === "Enter") on.edit(it); } },
        h("div", { class: "rn-title" }, icon(glyphFor(it)), h("span", { text: it.title || "(untitled)" })),
        h("div", { class: "rn-sub", text: sub })),
      paid);
  }

  // Paid: the engine moves a repeating one to its next date. A domain's real
  // end date comes from the registry afterwards, when it can be found.
  async function settle(it) {
    try {
      const r = await api("/api/done", { id: it.id, undo: false, due: it.due });
      if (r.stale) { toast(it.title + " was already moved to its next date"); return; }
      if (!r.renewed) { toast("Done · " + it.title, { action: "Undo", onAction: async () => { try { await api("/api/done", { id: it.id, undo: true }); } catch (e) { fail(e); } C.refreshView(); } }); return; }
      toast(it.title + " · next " + dateWords(r.next), {
        ms: 7000, action: "Undo",
        onAction: async () => { try { await api("/api/done", { id: it.id, undo: true, prev: r.prev }); } catch (e) { fail(e); } C.refreshView(); },
      });
      if (it.domain) {
        api("/api/x/domain/expiry", { domain: it.domain }).then(async (d) => {
          if (!d.ok || new Date(d.expires) < new Date(Date.now() + 30 * 864e5) || localDate(d.expires) === localDate(r.next)) return;
          await api("/api/edit", { id: it.id, when: moment(endDay(d.expires) + "T09:00") });
          toast(it.domain + " ends " + dateWords(d.expires) + " (from the registry)");
          C.refreshView();
        }).catch(() => {});
      }
    } catch (e) { fail(e); }
  }

  function chipSet(choices, value, onPick) {
    const box = h("div", { class: "chips wrap" });
    const draw = () => box.replaceChildren(...choices.map(([v, label]) => {
      const c = h("button", { type: "button", class: "chip", "aria-pressed": String(v === value), text: label });
      c.onclick = () => { value = v; draw(); if (onPick) onPick(v); };
      return c;
    }));
    draw();
    return { box, get: () => value, set: (v) => { value = v; draw(); } };
  }
  const lbl = (text) => h("span", { class: "label rn-label", text });

  // Add or change one. Returns true when something was saved or removed.
  async function edit(it) {
    const isNew = !it;
    const title = h("input", { class: "field", placeholder: "What is it? (Spotify, internet bill, example.com)", value: isNew ? "" : it.title, "aria-label": "Name", maxlength: "120" });
    const date = h("input", { class: "field", type: "date", "aria-label": "Next date", value: isNew ? "" : localDate(it.due), min: "2000-01-01" });
    const amount = h("input", { class: "field", placeholder: "Amount (optional): 9.99 USD, ৳1200", value: isNew ? "" : it.amount || "", "aria-label": "Amount", maxlength: "40" });
    const domain = h("input", { class: "field", placeholder: "example.com", value: isNew ? "" : it.domain || "", "aria-label": "Domain name", autocapitalize: "off", autocorrect: "off", spellcheck: "false", maxlength: "120" });
    const period = chipSet(PERIODS, isNew ? "month" : it.renew);
    const remind = chipSet(REMIND, isNew ? 3 : REMIND.some(([v]) => v === it.remind) ? it.remind : 3);
    const msg = h("p", { class: "set-note warn", role: "alert" });
    const dmsg = h("p", { class: "set-note" , text: "For a domain: type its name and ONISM asks the registry when it ends." });
    const find = h("button", { type: "button", class: "btn btn-ghost rn-find" }, icon("search"), h("span", { text: "Find the date" }));
    find.addEventListener("click", async () => {
      const name = domain.value.trim();
      if (!name) { domain.focus(); return; }
      find.disabled = true; dmsg.textContent = "Asking the registry…";
      try {
        const d = await api("/api/x/domain/expiry", { domain: name });
        if (d.ok) {
          domain.value = d.domain; date.value = endDay(d.expires); period.set("year");
          if (!title.value.trim()) title.value = d.domain;
          dmsg.textContent = d.domain + " ends on " + dateWords(d.expires) + ".";
        } else dmsg.textContent = d.message || "No date found. Type it yourself.";
      } catch (e) { dmsg.textContent = (e && e.message) || "Couldn't ask the registry. Type the date yourself."; }
      find.disabled = false;
    });
    const ideas = isNew ? h("div", { class: "chips wrap rn-ideas" }, IDEAS.map(([name, p]) => {
      const c = h("button", { type: "button", class: "chip lc", text: name });
      c.onclick = () => {
        if (name === "Domain") { domain.focus(); period.set("year"); return; }
        title.value = name; period.set(p); (date.value ? amount : date).focus();
      };
      return c;
    })) : null;
    const buttons = [{ text: "Cancel", value: null }];
    if (!isNew) buttons.push({ text: "Remove", value: "rm" });
    buttons.push({ text: "Save", cls: "btn-primary", submit: true, value: () => "save" });
    let again = true, changed = false;
    while (again) {
      again = false;
      const v = await modal(isNew ? "New renewal" : it.title, [
        title, ideas,
        lbl("Next date"), date,
        lbl("Comes back"), period.box,
        lbl("Tell me"), remind.box,
        amount,
        lbl("Domain (optional)"), h("div", { class: "rn-domain" }, domain, find), dmsg, msg,
      ], buttons);
      if (!v) return changed;
      if (v === "rm") {
        try { await api("/api/rm", { id: it.id }); toast("Removed · " + it.title + " (it is in the Trash)"); return true; } catch (e) { fail(e); return changed; }
      }
      const name = title.value.trim() || domain.value.trim();
      if (!name) { msg.textContent = "Give it a name."; again = true; continue; }
      if (!date.value) { msg.textContent = "Pick the next date" + (domain.value.trim() ? ", or tap Find the date." : "."); again = true; continue; }
      // The day it falls on: kept as it was unless the date was changed, so
      // a bill on the 31st stays on the 31st after an edit in April.
      const was = !isNew && ((it.fields || []).find((f) => f.k === "renew_day") || {}).v;
      const day = !isNew && was && date.value === localDate(it.due) ? Number(was) : Number(date.value.slice(8, 10));
      const fields = [{ k: "renew", v: period.get() }, { k: "remind", v: String(remind.get()) }, { k: "renew_day", v: String(day) }];
      if (amount.value.trim()) fields.push({ k: "amount", v: amount.value.trim() });
      if (domain.value.trim()) fields.push({ k: "domain", v: domain.value.trim().toLowerCase() });
      const when = moment(date.value + "T" + (isNew ? "09:00" : localTime(it.due)));
      try {
        if (isNew) await api("/api/add", { form: { type: "reminder", title: name, when, tags: ["renewal"], fields }, skip: true });
        else {
          // Saving replaces the item's fields: whatever else it has (a link, an account) goes along.
          const mine = new Set(["renew", "remind", "renew_day", "amount", "domain"]);
          const full = await api("/api/item?id=" + encodeURIComponent(it.id));
          for (const f of full.fields || []) if (!f.secret && f.v != null && !mine.has(f.k)) fields.push({ k: f.k, v: f.v });
          await api("/api/edit", { id: it.id, title: name, when, fields });
        }
        toast((isNew ? "Saved · " : "Changed · ") + name);
        changed = true;
      } catch (e) { msg.textContent = (e && e.message) || "Couldn't save it."; again = true; }
    }
    return changed;
  }

  // The whole list, with what it all costs.
  async function open() {
    for (;;) {
      let d;
      try { d = await api("/api/renewals"); } catch (e) { fail(e); return; }
      let finish = null;
      const on = { edit: (it) => finish({ edit: it }), changed: () => finish("again") };
      const items = d.items || [];
      const body = [];
      if ((d.totals || []).length) body.push(h("div", { class: "rn-total" }, d.totals.map((t) => h("div", { text: money(t) }))));
      if (items.length) body.push(h("div", { class: "rn-list" }, items.map((it) => row(it, on))));
      else body.push(h("p", { class: "set-note", text: "Nothing here yet. Add your internet bill, Spotify, a domain, a server, your rent: ONISM tells you a few days before each one is due, and again on the day, so you don't have to remember any of them." }));
      const act = await modal("Renewals", body, [{ text: "Close", value: null }, { text: "Add one", value: "add", cls: "btn-primary" }], { bind: (f) => { finish = f; } });
      if (!act) break;
      if (act === "add") await edit(null);
      else if (act.edit) await edit(act.edit);
    }
    C.refreshView();
  }

  // Today: a card that opens the list, and the ones coming up in 30 days.
  function today(d) {
    const box = document.getElementById("renew-box");
    if (!box) return;
    const list = d.renewals || [], count = d.renewal_count || 0, totals = d.renewal_totals || [];
    const on = { edit: async (it) => { if (await edit(it)) C.refreshView(); }, changed: () => setTimeout(C.refreshView, 300) };
    const next = list[0];
    const sub = !count ? "Subscriptions, bills, domains: get told before they are due"
      : next ? "Next: " + next.title + " " + dayWords(next.days) : "Nothing in the next 30 days";
    const head = h("button", { type: "button", class: "widget rn-card", onclick: open },
      h("span", { class: "rn-ico" }, icon("refresh")),
      h("span", { class: "rn-card-main" },
        h("span", { class: "rn-card-title", text: count ? "Renewals · " + count : "Renewals" }),
        h("span", { class: "rn-card-sub", text: sub }),
        totals.length ? h("span", { class: "rn-card-sub", text: totals.map((t) => money(t).split(" · ")[0]).join(" + ") }) : null),
      icon("chev"));
    box.replaceChildren(head, ...(list.length ? [h("div", { class: "rn-list" }, list.slice(0, 4).map((it) => row(it, on)))] : []));
  }

  window.OnismRenewals = { today, open, add: async () => { if (await edit(null)) C.refreshView(); } };
})();

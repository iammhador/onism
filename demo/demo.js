// The online demo. ONISM's engine is made for a computer: it opens files and
// answers on a local address. Here both are inside this page:
//   - a small file system in memory (globalThis.fs, what Go expects),
//   - fetch and WebSocket, which hand the app's requests to the engine,
//   - localStorage in memory, so that a reload starts again.
// Nothing is sent anywhere: the page's own security rule forbids it.
(() => {
  "use strict";

  // ---------- files in memory ----------
  const enc = new TextEncoder(), dec = new TextDecoder();
  const DIR = 0o040000, FILE = 0o100000;
  let ino = 1;
  const node = (mode, data) => ({ mode, data, size: 0, time: Date.now(), ino: ino++, kids: mode & DIR ? new Map() : null });
  const root = node(DIR | 0o755);
  root.kids.set("tmp", node(DIR | 0o777));
  const open = new Map();
  let nextFd = 10;
  const bad = (code) => Object.assign(new Error(code), { code });
  const parts = (p) => String(p).split("/").filter((x) => x && x !== ".");
  function find(p) {
    let n = root;
    for (const x of parts(p)) {
      if (!n.kids) throw bad("ENOTDIR");
      n = n.kids.get(x);
      if (!n) throw bad("ENOENT");
    }
    return n;
  }
  function parent(p) {
    const a = parts(p), name = a.pop();
    if (!name) throw bad("EINVAL");
    const d = find(a.join("/"));
    if (!d.kids) throw bad("ENOTDIR");
    return [d, name];
  }
  const stat = (n) => ({ dev: 1, ino: n.ino, mode: n.mode, nlink: 1, uid: 1000, gid: 1000, rdev: 0, size: n.size, blksize: 4096, blocks: Math.ceil(n.size / 512),
    atimeMs: n.time, mtimeMs: n.time, ctimeMs: n.time, isDirectory: () => !!(n.mode & DIR) });
  function resize(n, size) {
    if (!n.data || n.data.length < size) {
      const d = new Uint8Array(Math.max(size, (n.data ? n.data.length : 0) * 2, 256));
      if (n.data) d.set(n.data.subarray(0, n.size));
      n.data = d;
    } else if (size < n.size) n.data.fill(0, size, n.size);
    n.size = size;
  }
  const fdOf = (fd) => { const f = open.get(fd); if (!f) throw bad("EBADF"); return f; };
  const O = { O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_TRUNC: 512, O_APPEND: 1024, O_EXCL: 128, O_DIRECTORY: 65536 };
  let log = "";
  const ops = {
    open(p, flags, mode) {
      let n;
      try { n = find(p); if ((flags & O.O_CREAT) && (flags & O.O_EXCL)) throw bad("EEXIST"); } catch (e) {
        if (e.code !== "ENOENT" || !(flags & O.O_CREAT)) throw e;
        const [d, name] = parent(p);
        n = node(FILE | (mode & 0o777)); d.kids.set(name, n); d.time = Date.now();
      }
      if (n.kids && (flags & 3)) throw bad("EISDIR");
      if (flags & O.O_TRUNC) resize(n, 0);
      open.set(nextFd, { n, pos: 0, append: !!(flags & O.O_APPEND) });
      return nextFd++;
    },
    close(fd) { fdOf(fd); open.delete(fd); },
    read(fd, buf, off, len, pos) {
      const f = fdOf(fd);
      if (f.n.kids) throw bad("EISDIR");
      const at = pos == null ? f.pos : Number(pos), k = Math.max(0, Math.min(len, f.n.size - at));
      if (k) buf.set(f.n.data.subarray(at, at + k), off);
      if (pos == null) f.pos += k;
      return k;
    },
    write(fd, buf, off, len, pos) {
      if (fd === 1 || fd === 2) return ops.print(buf.subarray(off, off + len));
      const f = fdOf(fd), at = pos != null ? Number(pos) : f.append ? f.n.size : f.pos;
      if (at + len > f.n.size) resize(f.n, at + len);
      f.n.data.set(buf.subarray(off, off + len), at);
      if (pos == null) f.pos = at + len;
      f.n.time = Date.now();
      return len;
    },
    print(b) {
      log += dec.decode(b);
      const i = log.lastIndexOf("\n");
      if (i >= 0) { console.log(log.slice(0, i)); log = log.slice(i + 1); }
      return b.length;
    },
    stat: (p) => stat(find(p)),
    lstat: (p) => stat(find(p)),
    fstat: (fd) => stat(fdOf(fd).n),
    mkdir(p, mode) {
      const [d, name] = parent(p);
      if (d.kids.has(name)) throw bad("EEXIST");
      d.kids.set(name, node(DIR | (mode & 0o777)));
    },
    readdir(p) { const n = find(p); if (!n.kids) throw bad("ENOTDIR"); return [...n.kids.keys()]; },
    rename(a, b) {
      const [d, x] = parent(a), [e, y] = parent(b), n = d.kids.get(x), was = e.kids.get(y);
      if (!n) throw bad("ENOENT");
      if (was && was.kids && was.kids.size) throw bad("ENOTEMPTY");
      d.kids.delete(x); e.kids.set(y, n);
    },
    unlink(p) {
      const [d, x] = parent(p), n = d.kids.get(x);
      if (!n) throw bad("ENOENT");
      if (n.kids) throw bad("EISDIR");
      d.kids.delete(x);
    },
    rmdir(p) {
      const [d, x] = parent(p), n = d.kids.get(x);
      if (!n) throw bad("ENOENT");
      if (!n.kids) throw bad("ENOTDIR");
      if (n.kids.size) throw bad("ENOTEMPTY");
      d.kids.delete(x);
    },
    link(a, b) { const n = find(a), [d, x] = parent(b); if (d.kids.has(x)) throw bad("EEXIST"); d.kids.set(x, n); },
    chmod(p, m) { const n = find(p); n.mode = (n.mode & ~0o777) | (m & 0o777); },
    fchmod(fd, m) { const n = fdOf(fd).n; n.mode = (n.mode & ~0o777) | (m & 0o777); },
    truncate(p, len) { resize(find(p), Number(len)); },
    ftruncate(fd, len) { resize(fdOf(fd).n, Number(len)); },
    utimes(p, _a, m) { find(p).time = m * 1000; },
    fsync(fd) { fdOf(fd); },
    chown() {}, fchown() {}, lchown() {},
    readlink() { throw bad("EINVAL"); },
    symlink() { throw bad("EPERM"); },
  };
  const fs = { constants: O, writeSync: (fd, buf) => ops.write(fd, buf, 0, buf.length, null) };
  for (const [name, f] of Object.entries(ops)) {
    fs[name] = (...a) => {
      const done = a.pop();
      let err = null, r;
      try { r = f(...a); } catch (e) { if (!e.code) throw e; err = e; }
      // Go reads the answer after this call returned.
      queueMicrotask(() => (err ? done(err) : done(null, r)));
    };
  }
  globalThis.fs = fs;
  globalThis.process = { pid: 1, ppid: 0, getuid: () => 1000, getgid: () => 1000, geteuid: () => 1000, getegid: () => 1000, getgroups: () => [1000],
    umask: () => 0o022, cwd: () => "/", chdir() {} };

  // ---------- this visit only ----------
  const kept = new Map();
  const memory = { getItem: (k) => (kept.has(String(k)) ? kept.get(String(k)) : null), setItem: (k, v) => { kept.set(String(k), String(v)); },
    removeItem: (k) => { kept.delete(String(k)); }, clear: () => kept.clear(), key: (i) => [...kept.keys()][i] ?? null, get length() { return kept.size; } };
  Object.defineProperty(window, "localStorage", { value: memory });
  if (navigator.serviceWorker) navigator.serviceWorker.register = () => Promise.reject(new Error("not in the demo"));

  // ---------- the app's requests ----------
  let engine = null, started;
  const ready = new Promise((ok) => { started = ok; });
  const ask = async (method, path, headers, body) => {
    await ready;
    return new Promise((ok) => engine(method, path, headers, body, (status, h, b) => ok({ status, headers: h, body: b })));
  };
  const net = window.fetch.bind(window);
  window.fetch = async (what, opts = {}) => {
    const path = String(what && what.url ? what.url : what);
    if (!path.startsWith("/")) return net(what, opts); // one of the page's own files
    const headers = {};
    new Headers(opts.headers || {}).forEach((v, k) => { headers[k] = v; });
    const body = opts.body == null ? null : new Uint8Array(await new Response(opts.body).arrayBuffer());
    const stop = new Promise((_, no) => { if (opts.signal) opts.signal.addEventListener("abort", () => no(new DOMException("Aborted", "AbortError"))); });
    const r = await Promise.race([ask((opts.method || "GET").toUpperCase(), path, headers, body), stop]);
    return new Response([204, 205, 304].includes(r.status) ? null : r.body, { status: r.status, headers: r.headers || {} });
  };

  // A WebSocket of the app and the engine's end of it, joined in this page.
  const waiting = new Map();
  let sockets = 0;
  class Socket extends EventTarget {
    constructor(url) {
      super();
      const u = new URL(url);
      Object.assign(this, { url, readyState: 0, binaryType: "blob", protocol: "", extensions: "", bufferedAmount: 0, other: null });
      for (const t of ["open", "message", "close", "error"]) {
        this["on" + t] = null;
        this.addEventListener(t, (e) => { if (typeof this["on" + t] === "function") this["on" + t](e); });
      }
      if (u.hostname === "demo.invalid") { // the engine answers
        const o = waiting.get(u.pathname.slice(1));
        waiting.delete(u.pathname.slice(1));
        if (!o || o.readyState !== 0) { queueMicrotask(() => this.end(1006, "")); return; }
        this.other = o; o.other = this;
        queueMicrotask(() => { for (const s of [this, o]) { s.readyState = 1; s.dispatchEvent(new Event("open")); } });
        return;
      }
      const id = String(++sockets);
      waiting.set(id, this);
      ask("GET", u.pathname + u.search, { "x-demo-socket": id }, null).then(() => { waiting.delete(id); if (this.readyState < 2) this.end(1006, ""); });
    }
    send(data) {
      if (this.readyState !== 1) return;
      const o = this.other;
      let d = data;
      if (ArrayBuffer.isView(d)) d = d.buffer.slice(d.byteOffset, d.byteOffset + d.byteLength);
      else if (d instanceof ArrayBuffer) d = d.slice(0);
      setTimeout(() => { if (o.readyState === 1) o.dispatchEvent(new MessageEvent("message", { data: d })); }, 0);
    }
    close(code = 1000, reason = "") {
      if (this.readyState > 1) return;
      const o = this.other;
      this.readyState = 2;
      setTimeout(() => { this.end(code, reason); if (o) o.end(code, reason); }, 0);
    }
    end(code, reason) {
      if (this.readyState === 3) return;
      this.readyState = 3;
      if (code === 1006) this.dispatchEvent(new Event("error"));
      this.dispatchEvent(new CloseEvent("close", { code, reason, wasClean: code !== 1006 }));
    }
  }
  for (const [k, v] of [["CONNECTING", 0], ["OPEN", 1], ["CLOSING", 2], ["CLOSED", 3]]) { Socket[k] = v; Socket.prototype[k] = v; }
  window.WebSocket = Socket;

  // ---------- what the visitor sees around the app ----------
  const $ = (id) => document.getElementById(id);
  const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
  const progress = (part) => { if ($("demo-fill")) $("demo-fill").style.transform = "scaleX(" + Math.min(1, part).toFixed(3) + ")"; };
  const failed = (msg) => {
    if (!$("demo-load")) { // the app was already open
      const box = el("div", "demo-load"), p = el("p", "", msg);
      box.id = "demo-load"; p.id = "demo-text"; box.setAttribute("role", "alert");
      const again = el("button", "btn btn-primary", "Reload");
      again.type = "button"; again.addEventListener("click", () => location.reload());
      box.append(p, again); document.body.append(box);
    }
    $("demo-text").textContent = msg;
    $("demo-load").classList.add("failed");
  };

  // Made-up addresses lead nowhere, so they don't open.
  const madeUp = (u) => { try { return /(^|\.)example$/.test(new URL(u, location.href).hostname); } catch { return false; } };
  const say = (t) => {
    const box = $("toasts"), n = el("div", "toast", t);
    box.append(n); setTimeout(() => n.remove(), 4000);
  };
  const winOpen = window.open.bind(window);
  window.open = (u, ...a) => (madeUp(u) ? (say("A made-up address: there is nothing to open in the demo."), null) : winOpen(u, ...a));
  addEventListener("click", (e) => {
    const a = e.target.closest && e.target.closest("a[href]");
    if (a && madeUp(a.href)) { e.preventDefault(); say("A made-up address: there is nothing to open in the demo."); }
  }, true);

  const STEPS = 75; // about the number of things the made-up studio has
  window.OnismDemo = {
    step(n) { progress(0.7 + 0.3 * n / STEPS); },
    failed,
    ready(token, f) {
      engine = f;
      memory.setItem("vault.token", token);
      const tip = el("p", "demo-tip", "Demo passphrase: ");
      const fill = el("button", "demo-fillin", "demo passphrase");
      fill.type = "button";
      fill.addEventListener("click", () => { $("lock-pass").value = "demo passphrase"; $("lock-btn").click(); });
      tip.append(fill);
      $("lock-btn").after(tip);
      $("demo-load").remove();
      // The app's own scripts start now. The engine answers when all of them
      // are there: it is so fast that the first page would miss a part.
      (async () => {
        for (const src of document.body.dataset.scripts.split(" ")) {
          await new Promise((ok, no) => { const s = document.createElement("script"); s.src = src; s.onload = ok; s.onerror = no; document.body.append(s); });
        }
        started();
      })().catch(() => location.reload());
    },
  };

  async function load() {
    if (!("DecompressionStream" in window) || !window.WebAssembly) throw new Error("This browser is too old for the demo. A current Chrome, Firefox, Safari or Edge works.");
    const r = await net("onism.wasm.gz");
    if (!r.ok) throw new Error("The demo could not be loaded (" + r.status + "). Reload the page to try again.");
    const size = Number(r.headers.get("Content-Length")) || Number(document.body.dataset.size);
    let got = 0;
    const count = new TransformStream({ transform(b, c) { got += b.length; progress(0.65 * got / size); c.enqueue(b); } });
    // Some servers unpack a .gz file on the way: look at its first bytes.
    const [peek, rest] = r.body.pipeThrough(count).tee();
    const rd = peek.getReader(), first = (await rd.read()).value;
    rd.cancel();
    const packed = first[0] === 0x1f && first[1] === 0x8b;
    const bytes = packed ? rest.pipeThrough(new DecompressionStream("gzip")) : rest;
    const go = new Go();
    const { instance } = await WebAssembly.instantiateStreaming(new Response(bytes, { headers: { "Content-Type": "application/wasm" } }), go.importObject);
    progress(0.7);
    $("demo-text").textContent = "Setting up a made-up studio";
    await go.run(instance);
    failed("The demo stopped. Reload the page to start again.");
  }
  addEventListener("DOMContentLoaded", () => { load().catch((e) => { console.error(e); failed(e.message || "The demo could not start. Reload the page to try again."); }); });
})();

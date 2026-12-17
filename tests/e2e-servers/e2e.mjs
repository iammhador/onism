// End-to-end test of the Servers API; run it with tests/e2e-servers/run.sh.
// Argument: the run folder (sshd on 127.0.0.1:2222 with a fake HOME, vault
// serve on 127.0.0.1:8899, the token in <dir>/tok).
import fs from "node:fs";
import http from "node:http";
import net from "node:net";
import { execFileSync, spawn } from "node:child_process";

const E = process.argv[2];
const BASE = "http://127.0.0.1:8899";
const TOK = fs.readFileSync(E + "/tok", "utf8").trim();
const FH = E + "/fh";
const TENV = { ...process.env, HOME: FH, TMUX_TMPDIR: E + "/tmux" };
delete TENV.TMUX; delete TENV.TMUX_PANE; // $TMUX would point tmux at the real server
let pass = 0, failn = 0;
const ok = (c, m) => { if (c) { pass++; console.log("  ok  " + m); } else { failn++; console.log("  FAIL " + m); } };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function api(path, body, raw) {
  const opt = { method: body === undefined ? "GET" : "POST", headers: { Authorization: "Bearer " + TOK } };
  if (body !== undefined) { if (raw) opt.body = body; else { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); } }
  const r = await fetch(BASE + path, opt);
  const ct = r.headers.get("content-type") || "";
  return { status: r.status, data: ct.includes("json") ? await r.json() : await r.text() };
}
const must = async (path, body, raw) => { const r = await api(path, body, raw); if (r.status !== 200 && r.status !== 201) throw new Error(path + " " + r.status + " " + JSON.stringify(r.data)); return r.data; };

// The HTTP status of a WebSocket upgrade attempt (101 = accepted).
function vncOpen(ticket, path = "/vnc/ws") {
  const ws = new WebSocket(BASE.replace("http", "ws") + path + "?t=" + ticket);
  ws.binaryType = "arraybuffer";
  const st = { out: "", sizes: [], closed: false, ws };
  ws.onmessage = (e) => { st.sizes.push(e.data.byteLength); st.out += Buffer.from(e.data).toString("latin1"); };
  ws.onclose = () => { st.closed = true; };
  st.ready = new Promise((res, rej) => { ws.onopen = () => res(); ws.onerror = () => rej(new Error("ws error")); });
  st.send = (s) => ws.send(Buffer.from(s, "latin1"));
  st.until = async (fn, ms = 6000) => { const t0 = Date.now(); while (Date.now() - t0 < ms) { if (fn()) return true; await sleep(50); } return false; };
  return st;
}
function upgradeStatus(path, origin) {
  return new Promise((res) => {
    const headers = { Connection: "Upgrade", Upgrade: "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==", Host: "127.0.0.1:8899" };
    if (origin) headers.Origin = origin;
    const q = http.request({ host: "127.0.0.1", port: 8899, path, headers });
    q.on("upgrade", (r, sock) => { sock.destroy(); res(101); });
    q.on("response", (r) => { r.resume(); res(r.statusCode); });
    q.on("error", () => res(0));
    q.end();
  });
}
function wsOpen(ticket) {
  const ws = new WebSocket(BASE.replace("http", "ws") + "/term/ws?t=" + ticket);
  ws.binaryType = "arraybuffer";
  const st = { out: "", ctl: [], closed: false, ws };
  ws.onmessage = (e) => { if (typeof e.data === "string") st.ctl.push(JSON.parse(e.data)); else st.out += new TextDecoder().decode(e.data); };
  ws.onclose = (e) => { st.closed = true; st.code = e.code; };
  st.ready = new Promise((res, rej) => { ws.onopen = () => res(); ws.onerror = () => rej(new Error("ws error")); });
  st.send = (s) => ws.send(new TextEncoder().encode(s));
  st.resize = (c, r) => ws.send(JSON.stringify({ t: "resize", cols: c, rows: r }));
  st.wait = async (re, ms = 8000) => { const t0 = Date.now(); while (Date.now() - t0 < ms) { if (re.test(st.out)) return true; await sleep(50); } return false; };
  return st;
}
const sshArgs = (key) => ["-i", key, "-p", "2222", "-o", "IdentitiesOnly=yes", "-o", "UserKnownHostsFile=" + E + "/sshd/kh", "-o", "BatchMode=yes"];

async function main() {
  console.log("keys and server");
  const imp = await must("/api/sshkey/import", { title: "e2e key", key: fs.readFileSync(E + "/client_ed25519", "utf8") });
  ok(imp.fingerprint && imp.fingerprint.startsWith("SHA256:"), "import key " + imp.fingerprint);
  const add = await api("/api/add", { form: { type: "server", title: "testbox", fields: [{ k: "host", v: "127.0.0.1" }, { k: "port", v: "2222" }, { k: "user", v: process.env.USER }] }, skip: true });
  ok(add.status === 201 || add.status === 200, "add server " + add.status);
  const srv = (add.data.item || add.data).id;
  await must("/api/sshkey/use", { server: srv, key: imp.item.id });

  console.log("host key trust");
  let t = await api("/api/x/ssh/test", { id: srv });
  ok(t.status === 409 && t.data.code === "unknown_host" && t.data.fingerprint, "unknown host asks first: " + t.data.fingerprint);
  const hostFP = execFileSync("ssh-keygen", ["-lf", E + "/sshd/host_ed25519.pub"]).toString().split(" ")[1];
  ok(t.data.fingerprint === hostFP, "fingerprint matches the real host key");
  await must("/api/x/ssh/trust", { id: srv, key: t.data.key });
  t = await api("/api/x/ssh/test", { id: srv });
  ok(t.status === 200 && t.data.ok, "connects after trust " + (t.data.server || ""));
  const item = await must("/api/item?id=" + srv);
  ok((item.fields || []).some((f) => f.k === "hostkey" && f.v), "host key saved on the item (syncs)");

  console.log("terminal");
  const o = await must("/api/x/term/open", { id: srv, kind: "tmux", name: "e2e", cols: 100, rows: 30 });
  ok(o.sid && o.ticket && o.tmux === "onism-e2e", "tmux terminal opened " + o.tmux);
  let w = wsOpen(o.ticket); await w.ready;
  w.resize(100, 30); await sleep(700);
  w.send("echo hi-$((6*7))\r");
  ok(await w.wait(/hi-42/), "typing reaches the shell and output comes back");
  ok(w.ctl.some((c) => c.t === "ready" && c.tmux), "ready message says tmux");
  w.send("printf 'utf8: \\xe0\\xa6\\x86 \\xf0\\x9f\\x9a\\x80\\n'\r");
  ok(await w.wait(/utf8: আ 🚀/), "tmux shows Bangla and emoji (not _ _): a UTF-8 locale and tmux -u");
  const inMode = () => execFileSync("tmux", ["display-message", "-p", "-t", "=onism-e2e:", "#{pane_in_mode}"], { env: TENV }).toString().trim();
  execFileSync("tmux", ["copy-mode", "-t", "=onism-e2e:"], { env: TENV });
  ok(inMode() === "1", "scrolled back: tmux is in its scroll mode");
  ok((await api("/api/x/term/leave-scroll", { id: srv, tmux: "onism-e2e" })).status === 200 && inMode() === "0", "leave-scroll takes it out, so typing reaches the shell");
  ok((await api("/api/x/term/leave-scroll", { id: srv, tmux: "onism-e2e" })).status === 200 && inMode() === "0", "and does nothing when it isn't scrolled back");
  ok((await api("/api/x/term/leave-scroll", { id: srv, tmux: "x; rm -rf ~" })).status === 400, "a bad session name is refused");
  const topt = (k) => execFileSync("tmux", ["show-options", "-v", "-t", "=onism-e2e:", k], { env: TENV }).toString().trim();
  ok(topt("mouse") === "on" && topt("status") === "off", "tmux session scrolls by touch and hides its status line");
  const t0 = Date.now(); const s = await api("/api/state");
  ok(s.status === 200 && Date.now() - t0 < 1500, "/api/state answers during a stream (" + (Date.now() - t0) + " ms)");
  ok(await upgradeStatus("/term/ws?t=" + o.ticket) === 401, "a used ticket is refused");
  ok((await fetch(BASE + "/term/ws?t=nope")).status === 401, "a made-up ticket is refused");
  ok((await fetch(BASE + "/api/x/term/list")).status === 401, "/api/x needs the token");
  w.send("export MARK=persist-me\r"); await sleep(300);
  w.ws.close(); await sleep(400);
  const lst = await must("/api/x/term/list");
  ok(lst.sessions.some((x) => x.id === o.sid && !x.ended), "session lives on after the tab closes");
  w = wsOpen((await must("/api/x/term/ticket", { sid: o.sid })).ticket); await w.ready; w.resize(100, 30); await sleep(500);
  w.send("echo got-$MARK\r");
  ok(await w.wait(/got-persist-me/), "reattached to the same shell");
  const tk2 = await must("/api/x/term/ticket", { sid: o.sid });
  ok(await upgradeStatus("/term/ws?t=" + tk2.ticket, "http://evil.example") === 403, "cross-origin WebSocket refused");
  w.send("tmux kill-session -t onism-e2e\r");
  const t1 = Date.now(); while (!w.ctl.some((c) => c.t === "exit") && Date.now() - t1 < 6000) await sleep(50);
  ok(w.ctl.some((c) => c.t === "exit"), "exit message when the session ends");
  const sh = await must("/api/x/term/open", { id: srv, kind: "cmd", cmd: "printf 'cmd-out-%s\\n' 7; sleep 0.3" });
  w = wsOpen(sh.ticket); await w.ready; w.resize(80, 24);
  ok(await w.wait(/cmd-out-7/), "one-command terminal shows its output");

  console.log("files (SFTP)");
  const ls = await must("/api/x/files/ls?id=" + srv + "&path=");
  ok(ls.path && ls.path.startsWith("/") && Array.isArray(ls.entries), "file browser opens at the login folder " + ls.path);
  const up = await must("/api/x/files/put?id=" + srv + "&path=" + encodeURIComponent(FH) + "&name=" + encodeURIComponent("up load.txt"), "hello sftp\n", true);
  ok(up.size === 11 && fs.readFileSync(FH + "/up load.txt", "utf8") === "hello sftp\n", "upload");
  const rd = await must("/api/x/files/read?id=" + srv + "&path=" + encodeURIComponent(FH + "/up load.txt"));
  ok(rd.text === "hello sftp\n", "read text");
  await must("/api/x/files/write", { id: srv, path: FH + "/up load.txt", text: "edited\n" });
  ok(fs.readFileSync(FH + "/up load.txt", "utf8") === "edited\n", "edit and save");
  const late = await api("/api/x/files/write", { id: srv, path: FH + "/up load.txt", text: "mine\n", was: rd.sum });
  ok(late.status === 409 && late.data.code === "file_changed" && fs.readFileSync(FH + "/up load.txt", "utf8") === "edited\n", "a file that changed meanwhile isn't replaced");
  const now = await must("/api/x/files/read?id=" + srv + "&path=" + encodeURIComponent(FH + "/up load.txt"));
  await must("/api/x/files/write", { id: srv, path: FH + "/up load.txt", text: "edited\n", was: now.sum });
  await must("/api/x/files/rename", { id: srv, path: FH + "/up load.txt", to: FH + "/renamed.txt" });
  await must("/api/x/files/chmod", { id: srv, path: FH + "/renamed.txt", mode: "600" });
  ok((fs.statSync(FH + "/renamed.txt").mode & 0o777) === 0o600, "rename and chmod");
  const dl = await fetch(BASE + "/api/x/files/get?id=" + srv + "&path=" + encodeURIComponent(FH + "/renamed.txt"), { headers: { Authorization: "Bearer " + TOK } });
  ok(dl.status === 200 && (await dl.text()) === "edited\n" && /attachment/.test(dl.headers.get("content-disposition") || ""), "download");
  await must("/api/x/files/mkdir", { id: srv, path: FH + "/a/b" });
  ok((await api("/api/x/files/rm", { id: srv, path: FH + "/a" })).status === 400, "non-empty folder needs recursive");
  await must("/api/x/files/rm", { id: srv, path: FH + "/a", recursive: true });
  ok(!fs.existsSync(FH + "/a"), "recursive delete");
  ok((await api("/api/x/files/rm", { id: srv, path: "/", recursive: true })).status === 400, "refuses to delete /");

  console.log("port forward");
  const backend = http.createServer((q, r) => r.end("via-tunnel")).listen(0, "127.0.0.1");
  await new Promise((r) => backend.once("listening", r));
  const f = await must("/api/x/fwd/start", { id: srv, rule: "18555:127.0.0.1:" + backend.address().port });
  ok(f.url === "http://127.0.0.1:18555/", "forward started");
  ok((await (await fetch("http://127.0.0.1:18555/")).text()) === "via-tunnel", "traffic goes through the tunnel");
  ok((await api("/api/x/fwd/start", { id: srv, rule: "8787:localhost:80" })).status === 400, "ONISM's own port refused");
  await must("/api/x/fwd/stop", { id: f.forward.id });
  let gone = false; try { await fetch("http://127.0.0.1:18555/"); } catch { gone = true; }
  ok(gone, "forward stopped");
  // The other way: a port on the server that leads to this device.
  const rf = await api("/api/x/fwd/start", { id: srv, rule: "R:18666:127.0.0.1:" + backend.address().port });
  ok(rf.status === 200 && rf.data.forward.rule.reverse && rf.data.url === "" && rf.data.forward.spec === "R:18666:127.0.0.1:" + backend.address().port, "remote forward started");
  const viaSrv = await must("/api/x/snippet/run", { command: "curl -s -m 5 http://127.0.0.1:18666/", servers: [srv] });
  ok(viaSrv.results[0].output.trim() === "via-tunnel", "the server reaches this device through its own port");
  ok((await api("/api/x/fwd/start", { id: srv, rule: "R:18666:127.0.0.1:" + backend.address().port })).status === 400, "the same server port twice is refused");
  ok((await api("/api/x/fwd/start", { id: srv, rule: "R:18667:localhost:8787" })).status === 400, "ONISM's own port can't be given to a server");
  ok((await api("/api/x/fwd/start", { id: srv, rule: "R:80:localhost:3000" })).status === 400, "a low server port is refused");
  await must("/api/x/fwd/stop", { id: rf.data.forward.id });
  await sleep(300);
  const after = await must("/api/x/snippet/run", { command: "curl -s -m 3 http://127.0.0.1:18666/ || echo closed", servers: [srv] });
  ok(after.results[0].output.trim() === "closed", "remote forward stopped");
  const sf = await api("/api/server/field", { id: srv, k: "forwards", v: "18555:localhost:80, r:18666:3000" });
  ok(sf.status === 200 && ((sf.data.item.fields || []).find((x) => x.k === "forwards") || {}).v === "18555:localhost:80, R:18666:localhost:3000", "both kinds are saved on the server");
  await must("/api/server/field", { id: srv, k: "forwards", v: "" });
  backend.close();

  console.log("snippets, ops");
  const sn = await must("/api/x/snippet/run", { command: "echo snip-$((2+3)); exit 3", servers: [srv] });
  ok(sn.results[0].output.trim() === "snip-5" && sn.results[0].code === 3, "snippet output and exit code");
  const sec = await must("/api/x/server/security", { id: srv });
  ok(sec.security && Array.isArray(sec.security.findings), "security check: " + sec.security.findings.length + " findings, key login " + sec.key_login);
  const sv = await must("/api/x/server/services", { id: srv });
  ok(Array.isArray(sv.services), "services listed: " + sv.services.length + (sv.message ? " (" + sv.message + ")" : ""));
  const dk = await must("/api/x/server/docker", { id: srv });
  ok(Array.isArray(dk.containers) || dk.message, "docker panel answers: " + (dk.message || dk.containers.length + " containers"));

  console.log("monitoring");
  const en = await api("/api/x/monitor/enable", { id: srv });
  ok(en.status === 200 && en.data.status && en.data.status.up && en.data.status.stats, "monitoring on, stats read over SSH");
  // The monitor key only reads stats: it is never offered or accepted as a login key.
  const monKey = (await must("/api/sshkey/list")).keys.find((k) => k.monitor);
  ok(!!monKey, "the key list marks the monitor key");
  if (monKey) {
    const use = await api("/api/sshkey/use", { server: srv, key: monKey.id });
    const inst = await api("/api/x/sshkey/install", { server: srv, key: monKey.id });
    ok(use.status === 400 && inst.status === 400, "the monitor key can't be used or installed as a login key (" + use.status + ", " + inst.status + ")");
  }
  const ak = fs.readFileSync(FH + "/.ssh/authorized_keys", "utf8");
  ok(/command="[^"]*".*onism-monitor/.test(ak) && /no-pty/.test(ak), "read-only monitor key installed (restricted)");
  const mk = E + "/home/monitor_ed25519";
  const outM = execFileSync("ssh", [...sshArgs(mk), "127.0.0.1", "echo PWNED"]).toString();
  ok(!outM.includes("PWNED") && outM.includes("ONISM-STATS"), "monitor key only gives stats, not a shell");
  let fwdRefused = false;
  try { execFileSync("ssh", [...sshArgs(mk), "-W", "127.0.0.1:2222", "127.0.0.1"], { timeout: 5000, input: "", stdio: "pipe" }); } catch (e) { fwdRefused = /prohibited|refused|denied|failed/i.test(String(e.stderr)); }
  ok(fwdRefused, "monitor key can't forward ports");
  const run = await must("/api/x/monitor/run", {});
  ok(run.ok, "monitor run: " + (run.alerts || []).length + " alerts");
  const me = (await must("/api/monitor/status")).servers.find((x) => x.id === srv);
  ok(me && me.keyed && me.status && me.status.up && me.status.mode === "stats", "status shows the server up, keyed, read over SSH");
  ok(me.history.length > 0 && "load" in me.history[me.history.length - 1], "the 24-hour history carries load for the chart");
  const vit = me.status.stats;
  ok(vit.users >= 0 && vit.net_rx >= 0 && vit.net_tx >= 0 && !!vit.kernel && !vit.old, "stats include users, network speed and the system (" + (vit.os || vit.kernel) + ")");
  const ic = await api("/api/server/field", { id: srv, k: "icon", v: "laptop" });
  const co = await api("/api/server/field", { id: srv, k: "color", v: "green" });
  const icf = (k) => ((co.data.item || {}).fields || []).find((f) => f.k === k);
  ok(ic.status === 200 && co.status === 200 && icf("icon").v === "laptop" && icf("color").v === "green", "a server keeps the icon and colour chosen for it");
  ok((await api("/api/server/field", { id: srv, k: "icon", v: "<svg onload=x>" })).status === 400, "an icon that isn't a plain name is refused");

  console.log("live overview, alert limits");
  const logins = () => (fs.readFileSync(E + "/sshd/log", "utf8").match(/Accepted publickey/g) || []).length;
  const lv1 = await must("/api/x/monitor/live", { ids: [srv] });
  ok(lv1.servers.length === 1 && lv1.servers[0].id === srv && lv1.servers[0].up && lv1.servers[0].stats && lv1.servers[0].stats.cpu >= 0, "live check reads the server now");
  const n1 = logins();
  const histBefore = (await must("/api/monitor/status")).servers.find((x) => x.id === srv).history.length;
  await must("/api/x/monitor/live", { ids: [srv] });
  const lv3 = await must("/api/x/monitor/live", {});
  ok(lv3.servers.some((x) => x.id === srv && x.up) && logins() === n1, "more live checks reuse the connection (no new logins)");
  ok((await must("/api/monitor/status")).servers.find((x) => x.id === srv).history.length === histBefore, "live checks leave the history alone");

  console.log("websites a server runs");
  // A site that only listens on localhost (a dev server's default): the
  // monitor sees it, and it opens through an SSH tunnel.
  const site = http.createServer((q, s) => { s.writeHead(200, { "Content-Type": "text/plain" }); s.end("onism-e2e-site"); });
  let sitePort = 0;
  for (const p of [3087, 3088, 3089, 3091]) {
    try { await new Promise((res, rej) => { site.once("error", rej); site.listen(p, "127.0.0.1", res); }); sitePort = p; break; } catch { /* taken: next */ }
  }
  ok(sitePort > 0, "a test site listens on 127.0.0.1:" + sitePort);
  // Claude sessions waiting for an answer make the stats long (it was cut at 64 KB, and everything went missing).
  const bigC = [1, 2, 3].map((i) => FH + "/.local/state/onism/claude/big-" + i + ".json");
  fs.mkdirSync(FH + "/.local/state/onism/claude", { recursive: true });
  bigC.forEach((f, i) => fs.writeFileSync(f, JSON.stringify({ event: "end", time: 1, tmux: "", pane: "", tail: "QUFB".repeat(13334), payload: { session_id: "big-" + i } }) + "\n"));
  const lvw = await must("/api/x/monitor/live", { ids: [srv] });
  ok(lvw.servers[0].stats && (lvw.servers[0].stats.claude || []).filter((c) => c.session.startsWith("big-")).length === 3, "an answer far over 64 KB is read whole");
  bigC.forEach((f) => fs.unlinkSync(f));
  const sts = lvw.servers[0].stats || {};
  const ws = (sts.web || []).find((x) => x.port === sitePort);
  ok(sts.web_known === true && !!ws && ws.public === false && ws.proc === "node", "the monitor lists the site, as localhost only, run by node");
  const op = await api("/api/x/web/open", { id: srv, port: sitePort });
  ok(op.status === 200 && /^http:\/\/127\.0\.0\.1:\d+\/$/.test(op.data.url || ""), "web/open gives a local address for it");
  let body = "";
  try { body = await (await fetch(op.data.url)).text(); } catch (e) { body = String(e); }
  ok(body === "onism-e2e-site", "the page opens through the tunnel");
  const op2 = await api("/api/x/web/open", { id: srv, port: sitePort });
  ok(op2.status === 200 && op2.data.url === op.data.url, "opening it again reuses the same tunnel");
  ok((await api("/api/x/web/open", { id: srv, port: 0 })).status === 400, "a port that can't be is refused");
  const fw = (op2.data.forwards || []).find((f) => f.item === srv && f.rule.remote_port === sitePort);
  if (fw) await must("/api/x/fwd/stop", { id: fw.id });
  await new Promise((res) => site.close(res));
  let lim = (await must("/api/monitor/status")).servers.find((x) => x.id === srv).limits;
  ok(lim.disk === 90 && lim.mem === 92 && lim.cpu === 0, "usual alert limits: disk 90, memory 92, CPU off");
  await must("/api/server/field", { id: srv, k: "alert_disk", v: "1" });
  await must("/api/server/field", { id: srv, k: "alert_cpu", v: "85" });
  await must("/api/server/field", { id: srv, k: "alert_mem", v: "off" });
  lim = (await must("/api/monitor/status")).servers.find((x) => x.id === srv).limits;
  ok(lim.disk === 1 && lim.mem === 0 && lim.cpu === 85, "a server's own limits are used");
  const lr = await must("/api/x/monitor/run", {});
  ok((lr.alerts || []).some((a) => a.key === "disk:" + srv), "the lower disk limit alerts at once: " + ((lr.alerts || []).map((a) => a.title).join("; ")));
  ok((await api("/api/server/field", { id: srv, k: "alert_disk", v: "150" })).status === 400 && (await api("/api/server/field", { id: srv, k: "alert_cpu", v: "lots" })).status === 400, "a limit that isn't 1 to 100 is refused");
  for (const k of ["alert_disk", "alert_mem", "alert_cpu"]) await must("/api/server/field", { id: srv, k, v: "" });
  lim = (await must("/api/monitor/status")).servers.find((x) => x.id === srv).limits;
  ok(lim.disk === 90 && lim.mem === 92 && lim.cpu === 0, "clearing them brings the usual limits back");

  console.log("processes");
  const victim = spawn("sh", ["-c", "while :; do :; done # onism-victim"], { detached: true, stdio: "ignore" });
  victim.unref();
  await sleep(400);
  const pr = await must("/api/x/server/processes", { id: srv });
  const vp = (pr.procs || []).find((x) => x.pid === victim.pid);
  ok(pr.cores > 0 && pr.total > 5 && pr.procs.length > 3 && pr.procs.every((x) => x.pid > 0 && x.name && x.user), "processes listed: " + pr.procs.length + " of " + pr.total + ", " + pr.cores + " cores");
  ok(vp && vp.cpu > 40 && /onism-victim/.test(vp.cmd) && vp.name === "sh" && /^\d+$/.test(vp.start), "a busy program is found with its CPU now: " + (vp ? vp.cpu.toFixed(0) + "%" : "missing"));
  const alive = () => { try { process.kill(victim.pid, 0); return true; } catch { return false; } };
  if (vp) {
    const wrong = await must("/api/x/server/kill", { id: srv, pid: vp.pid, start: "1" });
    ok(wrong.ok && wrong.gone && alive(), "a process number that now belongs to another program is left alone");
    const kl = await must("/api/x/server/kill", { id: srv, pid: vp.pid, start: vp.start });
    await sleep(500);
    ok(kl.ok && !kl.gone && !alive(), "Stop ends the program");
  }
  if (alive()) process.kill(victim.pid, "SIGKILL");
  ok((await api("/api/x/server/kill", { id: srv, pid: 1, start: "5" })).status === 400 && (await api("/api/x/server/kill", { id: srv, pid: 4242, start: "5; id" })).status === 400, "process 1 and a bad request are refused");

  console.log("terminal look");
  const tl = await api("/api/server/field", { id: srv, k: "term_theme", v: "red" });
  const tf = await api("/api/server/field", { id: srv, k: "term_font", v: "jetbrains" });
  const lf = (k) => ((tf.data.item || {}).fields || []).find((f) => f.k === k);
  ok(tl.status === 200 && tf.status === 200 && lf("term_theme").v === "red" && lf("term_font").v === "jetbrains", "a server keeps its own terminal colours and font");
  ok((await api("/api/server/field", { id: srv, k: "term_theme", v: "red; x" })).status === 400, "a look that isn't a plain name is refused");

  console.log("Claude");
  fs.mkdirSync(FH + "/proj", { recursive: true });
  execFileSync("sh", ["-c", "cd " + FH + "/proj && git init -q && git -c user.email=t@t -c user.name=t commit -q --allow-empty -m init && echo hi > new.txt && echo x > tracked && git add tracked && git -c user.email=t@t -c user.name=t commit -qm t && echo y >> tracked"]);
  // A fake claude first on PATH in the fake home's shells (never the real one), recording how it was started.
  fs.mkdirSync(FH + "/bin", { recursive: true });
  fs.writeFileSync(FH + "/bin/claude", "#!/bin/sh\necho \"$*\" >> \"$HOME/claude-runs\"\nsleep 30\n", { mode: 0o755 });
  fs.writeFileSync(FH + "/.bashrc", "export PATH=\"$HOME/bin:$PATH\"\n");
  fs.writeFileSync(FH + "/.bash_profile", "[ -f ~/.bashrc ] && . ~/.bashrc\n");
  const cs = await must("/api/x/claude/setup", { id: srv });
  ok(cs.ok && fs.existsSync(FH + "/.local/share/onism/claude-hook.sh"), "watcher set up (hook installed)");
  const settings = JSON.parse(fs.readFileSync(FH + "/.claude/settings.json", "utf8"));
  ok(settings.hooks && settings.hooks.Stop && settings.hooks.Notification && settings.hooks.SessionEnd && settings.hooks.UserPromptSubmit, "hooks merged into settings.json");
  const rc1 = fs.readFileSync(FH + "/.bashrc", "utf8");
  ok(cs.tmux === "installed" && fs.existsSync(FH + "/.local/bin/claude-in-tmux") && /onism claude-in-tmux/.test(rc1) && rc1.startsWith("export PATH"), "claude-in-tmux installed and claude() added to .bashrc (" + cs.tmux + ")");
  const cs2 = await must("/api/x/claude/setup", { id: srv });
  ok(cs2.hooks_added === false && cs2.tmux === "already" && fs.readFileSync(FH + "/.bashrc", "utf8") === rc1, "setup twice adds nothing");
  execFileSync("tmux", ["new-session", "-d", "-s", "claude-proj", "-c", FH + "/proj"], { env: TENV });
  const pane = execFileSync("tmux", ["display-message", "-p", "-t", "claude-proj", "#{pane_id}"], { env: TENV }).toString().trim();
  const sock = execFileSync("tmux", ["display-message", "-p", "-t", "claude-proj", "#{socket_path}"], { env: TENV }).toString().trim();
  const tr = FH + "/tr.jsonl";
  fs.writeFileSync(tr, JSON.stringify({ type: "assistant", message: { role: "assistant", content: [{ type: "text", text: "All 12 tests pass now." }] } }) + "\n");
  execFileSync("sh", [FH + "/.local/share/onism/claude-hook.sh", "stop"], { input: JSON.stringify({ session_id: "sess-1", transcript_path: tr, cwd: FH + "/proj" }), env: { PATH: process.env.PATH, HOME: FH, TMUX: sock + ",1,0", TMUX_PANE: pane, TMUX_TMPDIR: E + "/tmux" } });
  const cr = await must("/api/x/monitor/run", { claude: true });
  const done = (cr.alerts || []).find((a) => a.kind === "claude_done");
  ok(done && /12 tests pass/.test(done.body), "Claude finished → alert: " + (done && done.title));
  const sess = (await must("/api/monitor/status")).claude.find((c) => c.session === "sess-1");
  ok(sess && sess.state === "done" && sess.pane === pane, "session listed as done, with its pane");
  await must("/api/x/claude/send", { id: srv, pane, tmux: "claude-proj", text: "echo reply-$((3*3))" });
  await sleep(500);
  ok(/reply-9/.test(execFileSync("tmux", ["capture-pane", "-p", "-t", "claude-proj"], { env: TENV }).toString()), "reply typed into the session");
  ok((await api("/api/x/claude/send", { id: srv, pane: "%1; rm -rf ~", text: "x" })).status === 400, "bad pane id refused");
  ok((await must("/api/x/claude/repos", { id: srv })).repos.some((r) => r.dir === FH + "/proj" && r.changed >= 2), "repo list finds the project");
  const df = await must("/api/x/claude/diff", { id: srv, dir: FH + "/proj" });
  ok(/tracked/.test(df.status) && /\+y/.test(df.diff), "diff shows the change");
  const noName = await api("/api/x/claude/git", { id: srv, dir: FH + "/proj", action: "commit", message: "x" });
  ok(noName.status === 400 && /doesn't know your name/.test(noName.data.error), "commit without a git name says so");
  fs.writeFileSync(FH + "/.gitconfig", "[user]\n\tname = T\n\temail = t@t\n");
  const gc = await must("/api/x/claude/git", { id: srv, dir: FH + "/proj", action: "commit", message: "from the phone" });
  ok(gc.ok && execFileSync("git", ["-C", FH + "/proj", "log", "-1", "--format=%s"]).toString().trim() === "from the phone", "commit from the app");
  const startR = await must("/api/x/claude/start", { id: srv, dir: FH + "/proj", prompt: "say hi; and $(touch /tmp/pwn)" });
  ok(/^claude-proj-/.test(startR.tmux), "new task starts a tmux session " + startR.tmux);
  await sleep(800);
  ok(!fs.existsSync("/tmp/pwn"), "the prompt is never run as shell");
  const startR2 = await must("/api/x/claude/start", { id: srv, dir: FH + "/proj", prompt: "again" });
  ok(startR2.tmux !== startR.tmux && startR2.tmux.startsWith(startR.tmux.replace(/-\d+$/, "")), "a second task the same minute gets its own session " + startR2.tmux);

  // A session outside tmux: watch only, and Continue in tmux resumes it there.
  const sid = "0f2c9a1e-5b7d-4c3a-9e21-7d8b6a5c4f30";
  fs.writeFileSync(FH + "/.local/state/onism/claude/" + sid + ".json", JSON.stringify({ event: "stop", time: Math.floor(Date.now() / 1000), tmux: "", pane: "", tail: "", payload: { session_id: sid, cwd: FH + "/proj", hook_event_name: "Stop" } }) + "\n");
  await must("/api/x/monitor/run", { claude: true });
  const outside = (await must("/api/monitor/status")).claude.find((c) => c.session === sid);
  ok(outside && outside.in_tmux === false && outside.resumable === true, "a session outside tmux is marked watch-only and resumable");
  ok((await api("/api/x/claude/continue", { id: srv, session: "x; rm -rf ~", dir: FH + "/proj" })).status === 400, "a bad session id is refused");
  const cont = await must("/api/x/claude/continue", { id: srv, session: sid, dir: FH + "/proj" });
  await sleep(1500);
  const runs = fs.existsSync(FH + "/claude-runs") ? fs.readFileSync(FH + "/claude-runs", "utf8") : "";
  ok(/^claude-proj-/.test(cont.tmux) && runs.includes("--resume " + sid), "Continue in tmux runs claude --resume in a new tmux session " + cont.tmux);
  fs.mkdirSync(FH + "/.claude/projects/-x-shop", { recursive: true });
  fs.writeFileSync(FH + "/.claude/projects/-x-shop/a.jsonl", JSON.stringify({ timestamp: new Date().toISOString(), cwd: "/x/shop", requestId: "r1", message: { id: "m1", usage: { input_tokens: 10, output_tokens: 1234 } } }) + "\n");
  const us = await must("/api/x/claude/usage", { id: srv });
  ok(us.days && us.days[us.days.length - 1].output === 1234 && us.projects[0].project === "shop", "usage counts today's tokens");
  const off = await must("/api/x/claude/setup", { id: srv, off: true });
  const settingsOff = JSON.parse(fs.readFileSync(FH + "/.claude/settings.json", "utf8"));
  ok(off.ok && !JSON.stringify(settingsOff).includes("claude-hook") && !fs.existsSync(FH + "/.local/bin/claude-in-tmux") && !fs.existsSync(FH + "/.local/share/onism/claude-hook.sh"), "Turn off removes the hooks and both scripts");
  ok(fs.readFileSync(FH + "/.bashrc", "utf8") === "export PATH=\"$HOME/bin:$PATH\"\n", ".bashrc is back to what it was");
  await must("/api/x/claude/setup", { id: srv }); // on again for what follows

  console.log("a website starts in a project");
  await must("/api/x/monitor/run", {}); // this server's sites as they are now
  let devPort = 0, dev = null;
  for (const p of [3093, 3094, 3095]) {
    dev = spawn("python3", ["-m", "http.server", "--bind", "127.0.0.1", String(p)], { cwd: FH + "/proj", stdio: "ignore" });
    await sleep(900);
    if (dev.exitCode === null) { devPort = p; break; }
  }
  ok(devPort > 0, "a dev server runs in ~/proj on :" + devPort);
  const wr = await must("/api/x/monitor/run", {});
  const wa = (wr.alerts || []).find((x) => x.kind === "web_start" && x.port === devPort);
  ok(!!wa && wa.server === srv && wa.cwd === "~/proj" && !wa.url && /proj :\d+/.test(wa.title), "the next check says it started (localhost only: no address to open)");
  const wr2 = await must("/api/x/monitor/run", {});
  ok(!(wr2.alerts || []).some((x) => x.kind === "web_start"), "and says it only once");
  const lvh = await must("/api/x/monitor/live", { ids: [srv] });
  ok(lvh.servers[0].stats.home === FH, "the stats name the home folder (to match a Claude session's folder)");
  if (dev) dev.kill();

  console.log("shut down (personal computers only)");
  ok((await api("/api/x/power/check", { id: srv })).status === 400, "a server not marked as yours can't be shut down");
  await must("/api/server/field", { id: srv, k: "personal", v: "on" });
  fs.writeFileSync(FH + "/proj/unsaved.txt", "not committed\n");
  execFileSync("git", ["-C", FH + "/proj", "add", "unsaved.txt"]);
  const pc = await must("/api/x/power/check", { id: srv });
  ok(Array.isArray(pc.repos) && Array.isArray(pc.tmux) && pc.self === true && !pc.scheduled, "check lists projects, tmux and says it's this computer");
  ok(pc.repos.some((r) => r.dir === FH + "/proj" && r.changed > 0), "unsaved work in a project is found");
  fs.writeFileSync(FH + "/shutdown-deny", "");
  const denied = await must("/api/x/power/off", { id: srv });
  ok(denied.ok === false && denied.needs_setup === true, "when logind wants a password: asks to allow it once");
  fs.rmSync(FH + "/shutdown-deny");
  const ps = await must("/api/x/power/setup", { id: srv });
  const rule = fs.readFileSync(FH + "/.local/share/onism/49-onism-power.rules", "utf8");
  ok(ps.command.startsWith("sudo install -D -m 644 ~/.local/share/onism/49-onism-power.rules /etc/polkit-1/rules.d/") && rule.includes('subject.user == "' + process.env.USER + '"'), "the rule is left for sudo, for this login only");
  const po = await must("/api/x/power/off", { id: srv });
  const calls = () => fs.readFileSync(FH + "/shutdown-calls", "utf8");
  ok(po.ok && po.at > Date.now() / 1000 && /-h \+1 /.test(calls()), "shut down in one minute (shutdown -h +1)");
  ok((await must("/api/x/power/cancel", { id: srv })).ok && /^-c$/m.test(calls()), "and cancelled (shutdown -c)");
  await must("/api/server/field", { id: srv, k: "personal", v: "" });

  console.log("screen (VNC)");
  if (!fs.existsSync("/usr/bin/Xvnc")) console.log("  skipped: no Xvnc here");
  else {
    let sc = await must("/api/x/vnc/open", { id: srv });
    ok(!sc.ok && sc.needs_setup && /No desktop/.test(sc.message) && !sc.command, "no desktop and no VNC server there: says so");
    fs.writeFileSync(FH + "/fake-desktop", "Hyprland\nbash\n");
    const way = net.createServer().listen(E + "/xdg/wayland-1");
    await sleep(100);
    if (fs.existsSync("/usr/bin/wayvnc")) console.log("  skipped: offering to install wayvnc (it is installed here; TestVNCProbe covers it)");
    else {
      sc = await must("/api/x/vnc/open", { id: srv });
      ok(sc.needs_setup && /wayvnc/.test(sc.message), "Hyprland without wayvnc: offers to install it (" + sc.command + ")");
    }
    fs.renameSync(FH + "/wayvnc.later", FH + "/bin/wayvnc");
    sc = await must("/api/x/vnc/open", { id: srv });
    const dirs = () => fs.readdirSync(E + "/xdg").filter((x) => x.startsWith("onism-vnc."));
    ok(sc.ok && sc.wayvnc && sc.ticket && dirs().length === 1, "wayvnc started for this viewer, on a socket in a private folder");
    ok((fs.statSync(E + "/xdg/" + dirs()[0]).mode & 0o777) === 0o700 && /^wayland-1 .*-S .*\/ctl unix:.*\/vnc$/m.test(fs.readFileSync(FH + "/wayvnc-calls", "utf8")), "only this login can open it");
    ok((await upgradeStatus("/vnc/ws?t=" + sc.ticket, "http://evil.example")) !== 101, "another site's page is refused");
    sc = await must("/api/x/vnc/open", { id: srv });
    let vs = vncOpen(sc.ticket); await vs.ready;
    ok(await vs.until(() => vs.out.startsWith("RFB 003.008\n")), "the VNC stream arrives");
    vs.send("RFB 003.008\n");
    ok(await vs.until(() => vs.out.length >= 14), "and answers back");
    ok((await upgradeStatus("/vnc/ws?t=" + sc.ticket)) === 401 && (await upgradeStatus("/term/ws?t=" + sc.ticket)) === 401, "a ticket works once");
    await must("/api/x/vnc/output", { sid: sc.sid });
    ok(/-S .*\/ctl output-cycle/.test(fs.readFileSync(FH + "/wayvncctl-calls", "utf8")), "next monitor");
    if (!fs.existsSync("/usr/bin/ffmpeg")) console.log("  skipped: sound (no ffmpeg here)");
    else {
      const recs = () => fs.readFileSync(FH + "/parec-calls", "utf8").trim().split("\n").map((l) => +l.split(" ")[0]);
      const alive = (p) => { try { process.kill(p, 0); return true; } catch { return false; } };
      let so = await must("/api/x/vnc/sound", { sid: sc.sid, opus: true });
      ok(so.ok && so.opus && so.ticket, "its sound starts, as Opus");
      ok((await upgradeStatus("/vnc/sound?t=" + so.ticket, "http://evil.example")) !== 101, "another site's page can't hear it");
      so = await must("/api/x/vnc/sound", { sid: sc.sid, opus: true });
      let ss = vncOpen(so.ticket, "/vnc/sound"); await ss.ready;
      const t0 = Date.now(); ok(await ss.until(() => ss.sizes.length >= 60) && Date.now() - t0 < 4000 && ss.sizes.every((n) => n > 2 && n < 1500), "20 ms packets arrive in real time");
      ok((await upgradeStatus("/vnc/sound?t=" + so.ticket)) === 401, "its ticket works once");
      ss.ws.close(); ok(await ss.until(() => !recs().some(alive)), "closing it stops the recording there");
      so = await must("/api/x/vnc/sound", { sid: sc.sid, opus: false });
      ss = vncOpen(so.ticket, "/vnc/sound"); await ss.ready;
      ok(!so.opus && await ss.until(() => ss.sizes.length >= 20) && ss.sizes.every((n) => n === 3840), "plain samples when the page can't play Opus");
      const two = await Promise.allSettled([must("/api/x/vnc/sound", { sid: sc.sid, opus: true }), must("/api/x/vnc/sound", { sid: sc.sid, opus: true })]);
      const won = two.filter((x) => x.status === "fulfilled"), last = won[won.length - 1];
      ss.ws.close(); if (last) { ss = vncOpen(last.value.ticket, "/vnc/sound"); await ss.ready; }
      ok(last && await ss.until(() => ss.sizes.length >= 20) && await ss.until(() => recs().filter(alive).length === 1), "asked twice at once: one plays, the other ends");
      so = await must("/api/x/vnc/sound", { sid: sc.sid, opus: true }); const old = so.ticket;
      so = await must("/api/x/vnc/sound", { sid: sc.sid, opus: true });
      ok((await upgradeStatus("/vnc/sound?t=" + old)) === 410, "an older ticket doesn't take the newer sound");
      fs.writeFileSync(FH + "/parec-fails", "");
      const sf = await api("/api/x/vnc/sound", { sid: sc.sid, opus: true });
      ok(sf.status === 400 && /Connection refused/.test(sf.data.error), "no sound server there: " + sf.data.error);
      fs.unlinkSync(FH + "/parec-fails");
    }
    vs.ws.close();
    ok(await vs.until(() => dirs().length <= 1), "closing the viewer stops wayvnc and removes its folder");
    ok(await vs.until(() => !(fs.existsSync(FH + "/parec-calls") ? fs.readFileSync(FH + "/parec-calls", "utf8").trim().split("\n") : []).some((l) => { try { process.kill(+l.split(" ")[0], 0); return true; } catch { return false; } })), "and the sound with it");
    ok((await api("/api/x/vnc/output", { sid: sc.sid })).status === 404, "a closed screen is gone");

    // A VNC server of its own, with a password, on a chosen port.
    execFileSync("sh", ["-c", "printf 'e2epass1' | vncpasswd -f > " + E + "/vncpw"]);
    const xv = spawn("Xvnc", [":96", "-rfbport", "5996", "-localhost", "-SecurityTypes", "VncAuth", "-PasswordFile", E + "/vncpw"], { stdio: "ignore" });
    await sleep(900);
    await must("/api/server/field", { id: srv, k: "vnc_port", v: "5996" });
    const pf = await must("/api/server/field", { id: srv, k: "vnc_pass", v: "e2epass1" });
    ok((pf.item.fields || []).some((f) => f.k === "vnc_pass" && f.secret) && !JSON.stringify(pf).includes("e2epass1"), "the VNC password is kept secret on the item");
    sc = await must("/api/x/vnc/open", { id: srv });
    ok(sc.ok && !sc.wayvnc && sc.port === 5996 && sc.pass === "e2epass1", "a saved port is used, with its password");
    vs = vncOpen(sc.ticket); await vs.ready;
    ok(await vs.until(() => vs.out.startsWith("RFB ")), "its stream arrives");
    await must("/api/server/field", { id: srv, k: "vnc_port", v: "2222" });
    let bad = await api("/api/x/vnc/open", { id: srv });
    ok(bad.status >= 400 && /isn't a VNC server/.test(bad.data.error), "a port that isn't VNC: " + bad.data.error);
    await must("/api/server/field", { id: srv, k: "vnc_port", v: "5995" });
    bad = await api("/api/x/vnc/open", { id: srv });
    ok(bad.status >= 400 && /nothing answers on port 5995/.test(bad.data.error), "a port nobody listens on: " + bad.data.error);
    ok((await api("/api/server/field", { id: srv, k: "vnc_port", v: "99999" })).status === 400, "a bad port is refused");
    fs.writeFileSync(FH + "/fake-desktop", "bash\n"); // no desktop (not this computer's real one)
    await must("/api/server/field", { id: srv, k: "vnc_port", v: "" });
    sc = await must("/api/x/vnc/open", { id: srv });
    ok(sc.ok && sc.port === 5996 && sc.ports.includes(5996), "without a saved port, the listening one is found");
    vs.ws.close(); xv.kill(); way.close();
    await must("/api/server/field", { id: srv, k: "vnc_pass", v: "" });
  }

  console.log("update and morning summary");
  const upd = await must("/api/x/update/status");
  ok(upd.info && /make/.test(upd.info.error || "") && upd.available === false, "a copy not built with make says it can't update itself");
  ok((await api("/api/x/update/run", {})).status === 400, "and Update now is refused");
  const sm = await must("/api/summary");
  ok(Array.isArray(sm.lines) && typeof sm.empty === "boolean" && /^\d{4}-\d\d-\d\d$/.test(sm.date), "summary answers: " + (sm.empty ? "nothing to report" : sm.lines.length + " lines"));

  console.log("install key");
  const gen = await must("/api/sshkey/generate", { title: "second key" });
  const ins = await must("/api/x/sshkey/install", { server: srv, key: gen.item.id });
  ok(ins.ok && ins.verified, "key installed and a key-only login verified");

  // ---- ending a session: a tab's tmux session, and one that has no tab here
  console.log("\nend session");
  const has = (n) => { try { execFileSync("tmux", ["has-session", "-t", "=" + n], { env: TENV, stdio: "ignore" }); return true; } catch { return false; } };
  const e1 = await must("/api/x/term/open", { id: srv, kind: "tmux", name: "endme", cols: 80, rows: 24 });
  const w1 = wsOpen(e1.ticket); await w1.ready; await w1.wait(/[$#] /);
  await must("/api/x/term/close", { sid: e1.sid }); await sleep(400);
  ok(!!e1.tmux && has(e1.tmux), "closing a tab keeps its tmux session running");
  await must("/api/x/term/close", { end: true, id: srv, tmux: e1.tmux }); await sleep(400);
  ok(!has(e1.tmux), "End session from the server page: the tmux session is gone");
  const e2 = await must("/api/x/term/open", { id: srv, kind: "tmux", name: "endme2", cols: 80, rows: 24 });
  const w2 = wsOpen(e2.ticket); await w2.ready; await w2.wait(/[$#] /);
  const cl = await must("/api/x/term/close", { sid: e2.sid, end: true }); await sleep(400);
  ok(!has(e2.tmux) && !(cl.sessions || []).some((x) => x.id === e2.sid), "End session from a tab: the tab and its tmux session are gone");
  ok((await api("/api/x/term/close", { end: true, id: srv, tmux: "x; rm -rf ~" })).status === 400, "a bad session name is refused");

  // ---- renewals: subscriptions, bills, domains
  console.log("\nrenewals");
  const p2 = (n) => String(n).padStart(2, "0");
  const dayAt = (n) => { const d = new Date(Date.now() + n * 864e5); return d.getFullYear() + "-" + p2(d.getMonth() + 1) + "-" + p2(d.getDate()) + "T09:00"; };
  const rnAdd = async (title, when, fields) => (await must("/api/add", { form: { type: "reminder", title, when, fields }, skip: true })).item.id;
  const bill = await rnAdd("Internet bill", dayAt(-1), [{ k: "renew", v: "month" }, { k: "amount", v: "1200 BDT" }]);
  await rnAdd("Spotify", dayAt(2), [{ k: "renew", v: "month" }, { k: "amount", v: "$9.99" }, { k: "remind", v: "3" }]);
  const once = await rnAdd("Car papers", dayAt(5), [{ k: "renew", v: "once" }]);
  await must("/api/add", { form: { type: "reminder", title: "Plain reminder", when: dayAt(3) }, skip: true });
  let rl = await must("/api/renewals");
  ok(rl.items.length === 3 && rl.items[0].id === bill && rl.items[0].overdue && rl.items[0].days === -1 && rl.items[1].title === "Spotify" && rl.items[1].remind === 3, "renewals are listed soonest first, a plain reminder isn't one");
  ok(rl.totals.length === 2 && rl.totals.some((t) => t.currency === "BDT" && t.month === 1200) && rl.totals.some((t) => t.currency === "$" && t.month === 9.99), "what they cost a month, per currency");
  const td = await must("/api/today");
  ok(td.renewal_count === 3 && td.renewals.length === 3 && td.renewals[0].id === bill, "Today has the ones coming up");
  const paid = await must("/api/done", { id: bill });
  rl = await must("/api/renewals");
  const moved = rl.items.find((x) => x.id === bill);
  ok(paid.renewed && new Date(paid.next) > new Date() && moved && !moved.overdue && moved.days > 20 && moved.days < 33 && !paid.item.done, "Paid moves a monthly bill to next month instead of closing it");
  // A second tap (or the same bill paid on another device) carries the date it saw: nothing moves twice.
  const again = await must("/api/done", { id: bill, due: paid.prev });
  ok(again.stale && !again.renewed && again.item.due === paid.next, "paying the same bill twice moves it once");
  const back = await must("/api/done", { id: bill, undo: true, prev: paid.prev });
  ok(back.item.due === paid.prev && !back.item.done, "Undo puts the date back");
  const paid2 = await must("/api/done", { id: bill, due: paid.prev });
  ok(paid2.renewed && paid2.next === paid.next, "and it can be paid again");
  const fin = await must("/api/done", { id: once });
  ok(!fin.renewed && fin.item.done && !(await must("/api/renewals")).items.some((x) => x.id === once), "a one-off closes when done");
  const ag = JSON.parse(execFileSync(E + "/../vault", ["agenda", "--json"], { env: { ...process.env, VAULT_HOME: E + "/home", VAULT_CONFIG: E + "/cfg/config.toml" } }).toString());
  ok((ag.ahead || []).some((x) => x.type === "renewal" && /^Spotify renews in 3 days · \$9\.99$/.test(x.title)) && !ag.items.some((x) => x.type === "renewal"), "the agenda holds the notice to give before a renewal");
  ok((await api("/api/x/domain/expiry", { domain: "not a domain" })).status === 400, "a bad domain name is refused");

  console.log("host key changed");
  await must("/api/x/term/close", { all: true });
  execFileSync("sh", ["-c", "pkill -P $(cat " + E + "/sshd/pid); kill $(cat " + E + "/sshd/pid); sleep 0.3; rm -f " + E + "/sshd/host_ed25519*; ssh-keygen -q -t ed25519 -N '' -f " + E + "/sshd/host_ed25519 -C other; $(command -v sshd || echo /usr/bin/sshd) -f " + E + "/sshd/sshd_config -E " + E + "/sshd/log; sleep 0.4"]);
  const ch = await api("/api/x/ssh/test", { id: srv });
  ok(ch.status === 409 && ch.data.code === "host_changed", "a changed identity is a hard stop (" + ch.data.code + ")");

  console.log("import servers");
  const list = "# my servers\nHost web web-eu\n  HostName 203.0.113.10\n  User deploy\n  Port 2200\n  IdentityFile ~/.ssh/nope\n\nHost api\n  HostName 203.0.113.11\n\nHost github.com\n  User git\n\nHost same\n  HostName 127.0.0.1\n  Port 2222\n  User " + process.env.USER + "\n\nHost bad\n  HostName a.com;id\n";
  const im = await api("/api/import?kind=servers", list, true);
  ok(im.status === 200 && im.data.added === 2 && im.data.skipped === 2 && im.data.warnings.some((w) => /bad/.test(w)) && im.data.warnings.some((w) => /key file/.test(w)), "SSH config: 2 added, the one already here and the git host skipped, a bad address reported");
  const all = (await must("/api/items?type=server&all=1")).items;
  const web = all.find((x) => x.title === "web");
  const wf = (k) => ((web || {}).fields || []).find((f) => f.k === k);
  ok(web && wf("host").v === "203.0.113.10" && wf("user").v === "deploy" && wf("port").v === "2200" && (web.tags || []).includes("imported"), "an imported server has its host, user and port");
  ok((await api("/api/import?kind=servers", list, true)).data.added === 0, "importing the same file again adds nothing");
  const im2 = await api("/api/import?kind=servers", "db1 postgres@198.51.100.7:5433\n", true);
  ok(im2.status === 200 && im2.data.added === 1, "a plain list line is read");
  const csv = await api("/api/import?kind=servers", "Groups,Label,Tags,Hostname/IP,Protocol,Port,Username,Password\nWork,Mail,eu,198.51.100.9,ssh,22,root,pw-e2e-1\n", true);
  const mail = (await must("/api/items?type=server&all=1")).items.find((x) => x.title === "Mail");
  ok(csv.data.added === 1 && mail && (mail.fields || []).some((f) => f.k === "pass" && f.secret), "a CSV row comes in with its password kept secret");
  ok((await api("/api/import?kind=servers", "\u0000\u0001", true)).status === 400, "a file that isn't text is refused");
  // This computer's own config (the test's fake home): the key file comes in too.
  const loc = await api("/api/import?kind=sshlocal&keys=1", {});
  const box = (await must("/api/items?type=server&all=1")).items.find((x) => x.title === "localbox");
  const keys = (await must("/api/sshkey/list")).keys;
  const lk = keys.find((k) => k.title === "id_local");
  ok(loc.status === 200 && loc.data.added === 2 && loc.data.keys === 1 && box && lk && (box.fields || []).some((f) => f.k === "identity" && f.v === lk.id), "~/.ssh/config: servers added and their key file brought in and chosen");
  ok(loc.data.warnings.some((w) => /passphrase/.test(w)) && loc.data.warnings.some((w) => /another server/.test(w)), "a key with a passphrase and a jump host are reported");
  const loc2 = await api("/api/import?kind=sshlocal&keys=1", {});
  ok(loc2.data.added === 0 && loc2.data.keys === 0 && (await must("/api/sshkey/list")).keys.length === keys.length, "again: nothing added twice");

  TMUX_KILL();
  console.log("\n" + pass + " passed, " + failn + " failed");
  process.exit(failn ? 1 : 0);
}
function TMUX_KILL() { try { execFileSync("tmux", ["kill-server"], { env: TENV, stdio: "ignore" }); } catch { /* none */ } }
main().catch((e) => { console.error(e); TMUX_KILL(); process.exit(2); });

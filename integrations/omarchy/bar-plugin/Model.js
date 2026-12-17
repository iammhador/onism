.pragma library

// ONISM Pulse: pure logic, no QML. Tested by tests/model.test.js (node).
//
// Everything here treats command output as untrusted: bounded sizes, plain
// strings only, control characters stripped, unknown fields ignored.

var MAX_ITEMS = 50
var MAX_TITLE = 120
var MAX_WHERE = 40
var MAX_TEXT = 200

function clean(value, max) {
  var s = typeof value === "string" ? value : (typeof value === "number" ? String(value) : "")
  s = s.replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029]+/g, " ").replace(/\s+/g, " ").trim()
  return s.length > max ? s.slice(0, max - 1) + "…" : s
}

// RFC 3339 / ISO 8601 to epoch milliseconds, or NaN. Parsed by hand so it
// does not depend on which formats the JS engine's Date.parse accepts.
function parseTime(value) {
  if (typeof value !== "string" || value.length > 40) return NaN
  var m = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:[.,](\d+))?)?\s*(Z|z|[+-]\d{2}:?\d{2})?$/.exec(value.trim())
  if (!m) return NaN
  var ms = m[7] ? Math.round(Number("0." + m[7]) * 1000) : 0
  var utc = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], m[6] ? +m[6] : 0, ms)
  if (!m[8]) {
    // No zone: local time.
    return new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], m[6] ? +m[6] : 0, ms).getTime()
  }
  if (m[8] === "Z" || m[8] === "z") return utc
  var sign = m[8].charAt(0) === "-" ? -1 : 1
  var digits = m[8].slice(1).replace(":", "")
  var offset = sign * (Number(digits.slice(0, 2)) * 60 + Number(digits.slice(2, 4)))
  return utc - offset * 60000
}

function parseJson(text) {
  var raw = String(text || "")
  if (raw.length > 512 * 1024) return null
  try {
    var v = JSON.parse(raw)
    return v && typeof v === "object" && !Array.isArray(v) ? v : null
  } catch (e) {
    return null
  }
}

// The helper prints "<exit code>\n<stdout>". Returns { code, body }.
function splitRun(text) {
  var raw = String(text || "")
  var nl = raw.indexOf("\n")
  var head = nl >= 0 ? raw.slice(0, nl) : raw
  var code = /^\s*\d+\s*$/.test(head) ? parseInt(head, 10) : -1
  return { code: code, body: nl >= 0 ? raw.slice(nl + 1) : "" }
}

// `vault status --json` -> view state.
//   state: "ready" | "missing" (no vault binary) | "uninit" (non-zero exit / bad JSON)
function parseStatus(code, body) {
  var out = {
    state: "uninit", unlocked: false, groups: [], device: "", defaultWhere: "", entries: 0,
    syncConfigured: false, lastSync: NaN, syncError: ""
  }
  if (code === 127) { out.state = "missing"; return out }
  if (code !== 0) return out
  var d = parseJson(body)
  if (!d) return out
  out.state = "ready"
  out.device = clean(d.device, MAX_WHERE)
  out.defaultWhere = clean(d["default"], MAX_WHERE)
  out.entries = isFinite(Number(d.entries)) ? Math.max(0, Math.floor(Number(d.entries))) : 0

  var groups = Array.isArray(d.groups) ? d.groups.slice(0, 12) : []
  for (var i = 0; i < groups.length; i++) {
    var g = groups[i]
    if (!g || typeof g !== "object") continue
    var name = clean(g.name, MAX_WHERE)
    if (name === "") continue
    out.groups.push({ name: name, unlocked: g.unlocked === true })
  }
  // "Unlocked" for the bar: the daily group, else the first one.
  var main = null
  for (var j = 0; j < out.groups.length; j++) if (out.groups[j].name === "daily") { main = out.groups[j]; break }
  if (!main && out.groups.length) main = out.groups[0]
  out.unlocked = !!(main && main.unlocked)

  var s = d.sync && typeof d.sync === "object" ? d.sync : {}
  out.syncConfigured = s.configured === true
  out.lastSync = parseTime(s.last_sync)
  out.syncError = clean(s.error, MAX_TEXT)
  return out
}

// `vault agenda --json` -> { generated, items: [{ id, type, title, where, due, overdue }] }
// type is "meeting" or "reminder". Meetings are never overdue.
// Items without a parseable due time are dropped; order is by due.
function parseAgenda(code, body) {
  var out = { ok: false, generated: NaN, items: [] }
  if (code !== 0) return out
  var d = parseJson(body)
  if (!d || !Array.isArray(d.items)) return out
  out.ok = true
  out.generated = parseTime(d.generated)
  var items = d.items.slice(0, 500)
  for (var i = 0; i < items.length && out.items.length < MAX_ITEMS; i++) {
    var it = items[i]
    if (!it || typeof it !== "object") continue
    var due = parseTime(it.due)
    if (!isFinite(due)) continue
    var title = clean(it.title, MAX_TITLE)
    out.items.push({
      id: clean(it.id, 64),
      type: it.type === "meeting" ? "meeting" : "reminder",
      title: title !== "" ? title : "(untitled)",
      where: clean(it.where, MAX_WHERE),
      due: due,
      overdue: it.type !== "meeting" && it.overdue === true
    })
  }
  out.items.sort(function(a, b) { return a.due - b.due })
  return out
}

function isOverdue(item, now) { return !!item && item.type !== "meeting" && (item.overdue || item.due < now) }

// A meeting that has started (and is not yet an hour old).
function isOn(item, now) { return !!item && item.type === "meeting" && item.due <= now && now < item.due + 3600000 }

// Reminders due in the next 24 h, overdue included.
function dueSoon(items, now) {
  var horizon = now + 24 * 3600 * 1000
  return (items || []).filter(function(it) { return it.due < horizon })
}

function summary(items, now) {
  var soon = dueSoon(items, now)
  var overdue = 0
  for (var i = 0; i < soon.length; i++) if (isOverdue(soon[i], now)) overdue++
  return { count: soon.length, overdue: overdue }
}

// How far away a time is, for labels: { unit, n } where unit is
// "now" | "minutes" | "hours" | "days", n >= 1 (or 0 for "now").
function distance(ms) {
  var a = Math.abs(ms)
  var min = Math.round(a / 60000)
  if (min < 1) return { unit: "now", n: 0 }
  if (min < 60) return { unit: "minutes", n: min }
  var h = Math.round(a / 3600000)
  if (h < 36) return { unit: "hours", n: h }
  return { unit: "days", n: Math.round(a / 86400000) }
}

// Which calendar day a time falls on relative to now: "today", "tomorrow",
// "yesterday", or "other".
function dayBucket(ms, now) {
  var a = new Date(ms), b = new Date(now)
  var da = new Date(a.getFullYear(), a.getMonth(), a.getDate()).getTime()
  var db = new Date(b.getFullYear(), b.getMonth(), b.getDate()).getTime()
  var diff = Math.round((da - db) / 86400000)
  return diff === 0 ? "today" : diff === 1 ? "tomorrow" : diff === -1 ? "yesterday" : "other"
}

// Strip anything a notification daemon could read as markup.
function plainMessage(text) {
  return clean(String(text || "").replace(/[<>&]/g, " "), MAX_TEXT)
}

// Last meaningful line of a command's output, without the "vault: " prefix.
function lastLine(text) {
  var lines = String(text || "").split("\n").map(function(l) { return l.trim() }).filter(function(l) { return l !== "" })
  var l = lines.length ? lines[lines.length - 1] : ""
  return plainMessage(l.replace(/^vault:\s*/, ""))
}

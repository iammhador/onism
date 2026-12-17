// Unit tests for Model.js (pure logic, no QML). Run: node tests/model.test.js
const fs = require('fs')
const path = require('path')
const assert = require('assert')

// Model.js is a QML `.pragma library`; drop that line and evaluate the rest.
const src = fs.readFileSync(path.join(__dirname, '..', 'Model.js'), 'utf8').replace(/^\.pragma library\s*$/m, '')
eval(src)

// parseTime
assert.equal(parseTime('2026-11-25T23:10:00+06:00'), Date.UTC(2026, 10, 25, 17, 10, 0))
assert.equal(parseTime('2026-11-25T17:10:00Z'), Date.UTC(2026, 10, 25, 17, 10, 0))
assert.equal(parseTime('2026-11-25T17:10:00.250Z'), Date.UTC(2026, 10, 25, 17, 10, 0, 250))
assert.equal(parseTime('2026-11-25T12:10:00-05:00'), Date.UTC(2026, 10, 25, 17, 10, 0))
assert.equal(parseTime('2026-11-25T17:10:00.123456789+00:00'), Date.UTC(2026, 10, 25, 17, 10, 0, 123))
assert.ok(isNaN(parseTime('')))
assert.ok(isNaN(parseTime(null)))
assert.ok(isNaN(parseTime('tomorrow')))

// splitRun
assert.deepEqual(splitRun('0\n{"a":1}'), { code: 0, body: '{"a":1}' })
assert.deepEqual(splitRun('2\n'), { code: 2, body: '' })
assert.deepEqual(splitRun('127\n'), { code: 127, body: '' })
assert.equal(splitRun('').code, -1)
assert.equal(splitRun('garbage').code, -1)

// parseStatus
const statusJson = JSON.stringify({
  home: '/h', device: 'laptop', entries: 12, config: '/c', default: 'mobileapp',
  groups: [{ name: 'high', unlocked: false }, { name: 'daily', unlocked: true, workspaces: ['agency'] }],
  sync: { configured: true, last_sync: '2026-11-25T23:10:00+06:00', error: '' }
})
let s = parseStatus(0, statusJson)
assert.equal(s.state, 'ready')
assert.equal(s.unlocked, true)                     // daily wins even when not first
assert.equal(s.device, 'laptop')
assert.equal(s.defaultWhere, 'mobileapp')
assert.equal(s.groups.length, 2)
assert.equal(s.syncConfigured, true)
assert.equal(s.lastSync, Date.UTC(2026, 10, 25, 17, 10))
assert.equal(parseStatus(0, JSON.stringify({ groups: [{ name: 'x', unlocked: false }, { name: 'y', unlocked: true }] })).unlocked, false) // first group
assert.equal(parseStatus(0, JSON.stringify({ groups: [] })).unlocked, false)
assert.equal(parseStatus(2, '').state, 'uninit')
assert.equal(parseStatus(127, '').state, 'missing')
assert.equal(parseStatus(0, 'not json').state, 'uninit')
assert.equal(parseStatus(0, '[1,2]').state, 'uninit')
assert.equal(parseStatus(0, '{}').state, 'ready')
assert.equal(parseStatus(0, JSON.stringify({ groups: [{ name: 'daily', unlocked: 'yes' }] })).unlocked, false) // strictly true
assert.equal(parseStatus(0, JSON.stringify({ sync: { configured: true, error: 'remote\nrejected\u0007' } })).syncError, 'remote rejected')

// parseAgenda
const now = Date.UTC(2026, 10, 25, 18, 0)
const agendaJson = JSON.stringify({
  generated: '2026-11-25T23:00:00+06:00',
  items: [
    { id: 'b', title: 'Later', where: 'work', due: '2026-11-27T10:00:00+06:00', overdue: false },
    { id: 'a', title: 'Meeting with Rahim', where: 'personal', due: '2026-11-26T10:00:00+06:00', overdue: false },
    { id: 'c', title: 'Pay rent', where: '', due: '2026-11-25T20:00:00+06:00', overdue: true },
    { id: 'd', title: 'No due', due: 'soon' },
    'junk',
    null
  ]
})
let a = parseAgenda(0, agendaJson)
assert.equal(a.ok, true)
assert.deepEqual(a.items.map(i => i.id), ['c', 'a', 'b'])   // sorted, bad rows dropped
assert.equal(a.generated, Date.UTC(2026, 10, 25, 17, 0))
assert.deepEqual(summary(a.items, now), { count: 2, overdue: 1 })
assert.deepEqual(summary([], now), { count: 0, overdue: 0 })
// overdue by time even when the flag is stale
assert.equal(isOverdue({ due: now - 1000, overdue: false }, now), true)
assert.equal(parseAgenda(2, '').ok, false)
assert.equal(parseAgenda(0, '{"items":"x"}').ok, false)
assert.equal(parseAgenda(0, '{"generated":"","items":[]}').ok, true)
assert.ok(isNaN(parseAgenda(0, '{"generated":"","items":[]}').generated))
// Bounded and plain
const big = { items: [] }
for (let i = 0; i < 300; i++) big.items.push({ id: String(i), title: 'x'.repeat(500), due: '2026-11-26T10:00:00Z' })
a = parseAgenda(0, JSON.stringify(big))
assert.equal(a.items.length, MAX_ITEMS)
assert.ok(a.items[0].title.length <= MAX_TITLE)
assert.equal(parseAgenda(0, JSON.stringify({ items: [{ title: '', due: '2026-11-26T10:00:00Z' }] })).items[0].title, '(untitled)')
assert.equal(parseAgenda(0, JSON.stringify({ items: [{ title: '<img src=x>', due: '2026-11-26T10:00:00Z' }] })).items[0].title, '<img src=x>') // shown as PlainText

// distance / dayBucket
assert.deepEqual(distance(20 * 1000), { unit: 'now', n: 0 })
assert.deepEqual(distance(-12 * 60000), { unit: 'minutes', n: 12 })
assert.deepEqual(distance(3 * 3600000), { unit: 'hours', n: 3 })
assert.deepEqual(distance(3 * 86400000), { unit: 'days', n: 3 })
const local = new Date(2026, 10, 25, 12, 0).getTime()
assert.equal(dayBucket(new Date(2026, 10, 25, 23, 0).getTime(), local), 'today')
assert.equal(dayBucket(new Date(2026, 10, 26, 0, 30).getTime(), local), 'tomorrow')
assert.equal(dayBucket(new Date(2026, 10, 24, 9, 0).getTime(), local), 'yesterday')
assert.equal(dayBucket(new Date(2026, 10, 29, 9, 0).getTime(), local), 'other')

// lastLine / plainMessage
assert.equal(lastLine('fetching\nvault: remote rejected <b>push</b>\n'), 'remote rejected b push /b')
assert.equal(lastLine(''), '')

// meetings: typed, never overdue, "on" for an hour
{
  const nowMs = Date.parse('2026-11-26T12:00:00Z')
  const ag = parseAgenda(0, JSON.stringify({ items: [
    { id: 'm', type: 'meeting', title: 'Standup', where: 'agency', due: '2026-11-26T11:30:00Z', overdue: true },
    { id: 'r', title: 'Pay', where: 'personal', due: '2026-11-26T11:00:00Z', overdue: true },
  ] }))
  const m = ag.items.find((x) => x.id === 'm'), r = ag.items.find((x) => x.id === 'r')
  assert.equal(m.type, 'meeting')
  assert.equal(r.type, 'reminder')
  assert.equal(isOverdue(m, nowMs), false)
  assert.equal(isOverdue(r, nowMs), true)
  assert.equal(isOn(m, nowMs), true)
  assert.equal(isOn(m, nowMs + 2 * 3600000), false)
  assert.deepEqual(summary(ag.items, nowMs), { count: 2, overdue: 1 })
}

console.log('model tests passed')

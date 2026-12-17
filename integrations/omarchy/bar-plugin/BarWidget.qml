// ONISM Pulse: the `vault` CLI (encrypted notes, credentials, reminders) at a
// glance in the Omarchy bar.
//
// Bar:   a lock, dim while the vault is locked, full while it is open, and
//        faint with a "!" when the vault isn't set up. Beside it, how many
//        reminders are due in the next 24 hours (overdue included), red when
//        any is overdue. Left click opens the vault search menu, right click
//        locks or unlocks, middle click syncs.
// Card:  on hover. The next reminders (when, title, where), lock state, the
//        last sync or its error, and Search / Add / Log / Sync / Lock.
//
// Data comes only from `vault status --json` and `vault agenda --json`, the
// two commands that never prompt and never extend the auto-lock timer, so
// polling them can't keep the vault open. Everything else is a click away.

import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Commons as Commons
import qs.Ui
import "Model.js" as Model

BarWidget {
  id: root
  moduleName: "io.github.iammhador.vault-pulse"

  Commons.Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  // ---------------------------------------------------------------- settings

  // `omarchy bar set` stores plain strings, so accept "false" / "0" too.
  function flag(name, fallback) {
    var v = setting(name, fallback)
    if (typeof v === "string") return !/^(false|0|no|off)$/i.test(v.trim())
    return !!v
  }
  function bounded(name, fallback, lo, hi) {
    var n = Math.floor(Number(setting(name, fallback)))
    return isFinite(n) ? Math.max(lo, Math.min(hi, n)) : fallback
  }

  readonly property int pollSeconds: bounded("pollSeconds", 20, 10, 300)
  readonly property bool showCount: flag("showCount", true)
  readonly property int upcomingRows: bounded("upcoming", 5, 1, 10)

  // ---------------------------------------------------------------- state

  readonly property string home: Quickshell.env("HOME")
  readonly property string binDir: home + "/.local/bin"

  property var status: Model.parseStatus(-1, "")
  property var agenda: Model.parseAgenda(-1, "")
  property bool statusLoaded: false
  property real now: Date.now()

  property string busyVerb: ""          // "sync" | "lock" while one runs
  property string actionError: ""
  property real burstUntil: 0

  readonly property bool ready: status.state === "ready"
  readonly property bool unlocked: ready && status.unlocked
  readonly property bool syncing: busyVerb === "sync"
  readonly property var due: Model.summary(agenda.items, now)
  readonly property var upcoming: agenda.items.slice(0, upcomingRows)
  // Right after a click the state is about to change (a password typed, a
  // sync landing): look more often for a little while.
  readonly property bool inBurst: now < burstUntil

  // ---------------------------------------------------------------- polling
  //
  // A tiny sh wrapper finds `vault` (~/.local/bin first, then PATH) and
  // prints "<exit code>\n<stdout>", so a missing binary, a non-zero exit and
  // the output all arrive in one place. The verb is a fixed literal.

  readonly property string readScript:
    'PATH="$HOME/.local/bin:$PATH"\n' +
    'command -v vault >/dev/null 2>&1 || { printf "127\\n"; exit 0; }\n' +
    'out=$(timeout 10 vault "$1" --json </dev/null 2>/dev/null)\n' +
    'rc=$?\n' +
    'printf "%s\\n%s" "$rc" "$out"\n'

  readonly property string actScript:
    'PATH="$HOME/.local/bin:$PATH"\n' +
    'command -v vault >/dev/null 2>&1 || { printf "127\\nvault not found"; exit 0; }\n' +
    'out=$(timeout "$2" vault "$1" </dev/null 2>&1)\n' +
    'rc=$?\n' +
    'printf "%s\\n%s" "$rc" "$out"\n'

  property bool statusAgain: false
  property bool agendaAgain: false

  Process {
    id: statusProc
    command: ["sh", "-c", root.readScript, "vault-pulse", "status"]
    stdout: StdioCollector { onStreamFinished: root.takeStatus(text) }
    onExited: if (root.statusAgain) { root.statusAgain = false; Qt.callLater(root.runStatus) }
  }

  Process {
    id: agendaProc
    command: ["sh", "-c", root.readScript, "vault-pulse", "agenda"]
    stdout: StdioCollector { onStreamFinished: root.takeAgenda(text) }
    onExited: if (root.agendaAgain) { root.agendaAgain = false; Qt.callLater(root.runAgenda) }
  }

  Process {
    id: actionProc
    property string verb: "sync"
    command: ["sh", "-c", root.actScript, "vault-pulse", verb, verb === "sync" ? "120" : "15"]
    stdout: StdioCollector { onStreamFinished: root.takeAction(actionProc.verb, text) }
  }

  function runStatus() { if (statusProc.running) statusAgain = true; else statusProc.running = true }
  function runAgenda() { if (agendaProc.running) agendaAgain = true; else agendaProc.running = true }

  function refresh() {
    now = Date.now()
    runStatus()
    runAgenda()
  }

  function burst() {
    burstUntil = Date.now() + 90000
    refresh()
  }

  function takeStatus(text) {
    var r = Model.splitRun(text)
    status = Model.parseStatus(r.code, r.body)
    statusLoaded = true
  }

  function takeAgenda(text) {
    var r = Model.splitRun(text)
    agenda = Model.parseAgenda(r.code, r.body)
  }

  function takeAction(verb, text) {
    var r = Model.splitRun(text)
    busyVerb = ""
    if (r.code !== 0) {
      var msg = Model.lastLine(r.body) || ("exit " + r.code)
      actionError = msg
      errorClear.restart()
      notify(verb === "sync" ? strings.t("notify.syncFailed") : strings.t("notify.lockFailed"), msg, "critical")
    } else {
      actionError = ""
    }
    burst()
  }

  Timer {
    interval: root.inBurst ? 3000 : root.pollSeconds * 1000
    running: true
    repeat: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  // Labels say "in 12 min"; keep them honest between polls while visible.
  Timer {
    interval: 30000
    running: root.hoverOpen
    repeat: true
    onTriggered: root.now = Date.now()
  }

  Timer { id: errorClear; interval: 15000; onTriggered: root.actionError = "" }

  // ---------------------------------------------------------------- actions

  readonly property string lockGlyph: "\u{f033e}"
  readonly property string openGlyph: "\u{f0fc6}"

  // GUI-ish scripts go through uwsm-app so they run in their own scope and
  // the bar never waits on them.
  function launch(script) {
    Quickshell.execDetached(["uwsm-app", "--", binDir + "/" + script])
    hoverOpen = false
    burst()
  }

  // vault-unlock opens a terminal (with `vault init` when the vault isn't set
  // up). If it isn't installed yet, open that terminal directly.
  function unlock() {
    Quickshell.execDetached(["sh", "-c",
      'if [ -x "$1" ]; then exec uwsm-app -- "$1"; fi\n' +
      'PATH="$HOME/.local/bin:$PATH"\n' +
      'exec uwsm-app -- xdg-terminal-exec --app-id=org.omarchy.terminal --title="ONISM" -e vault "$2"',
      "vault-pulse", binDir + "/vault-unlock", ready ? "unlock" : "init"])
    hoverOpen = false
    burst()
  }

  function runVerb(verb) {
    if (actionProc.running || !ready) return
    actionError = ""
    actionProc.verb = verb
    busyVerb = verb
    actionProc.running = true
  }

  function lock() { runVerb("lock") }
  function sync() { if (status.syncConfigured) runVerb("sync"); else refresh() }
  function toggleLock() { if (unlocked) lock(); else unlock() }

  function primary() {
    if (ready) launch("vault-menu")
    else unlock()
  }

  function notify(title, body, urgency) {
    var text = String(body || "").replace(/^-+/, "")
    Quickshell.execDetached(["sh", "-c",
      'if command -v omarchy-notification-send >/dev/null 2>&1; then\n' +
      '  exec omarchy-notification-send --app-name ONISM -g "$1" -u "$2" "$3" "$4"\n' +
      'fi\n' +
      'exec notify-send -a ONISM -u "$2" "$3" "$4"',
      "vault-pulse", lockGlyph, urgency || "low", title, text])
  }

  // omarchy-shell vault-pulse refresh: lets `vault` (or anything) poke the bar
  // after an unlock or lock instead of waiting for the next poll. sync and
  // lock run once, on the instance that owns the target; the next poll
  // brings the other monitors along.
  ShellIpc {
    target: "vault-pulse"
    function refresh(): void { root.broadcast("burst") }
    function sync(): void { root.sync() }
    function lock(): void { root.lock() }
  }

  // ---------------------------------------------------------------- labels

  function relAgo(ms) {
    var d = Model.distance(now - ms)
    if (d.unit === "now") return strings.t("ago.now")
    return strings.tn("ago." + d.unit, d.n).arg(Commons.I18n.formatNumber(d.n))
  }

  function whenLabel(item) {
    var delta = item.due - now
    if (Model.isOn(item, now)) return strings.t("when.meetingNow")
    if (Model.isOverdue(item, now)) {
      var o = Model.distance(delta)
      if (o.unit === "now") return strings.t("when.overdue.now")
      return strings.tn("when.overdue." + o.unit, o.n).arg(Commons.I18n.formatNumber(o.n))
    }
    if (delta < 60 * 60000) {
      var m = Math.max(1, Math.round(delta / 60000))
      return strings.tn("when.in.minutes", m).arg(Commons.I18n.formatNumber(m))
    }
    var loc = Qt.locale(Commons.I18n.formatLocale)
    var date = new Date(item.due)
    var time = loc.toString(date, loc.timeFormat(Locale.ShortFormat))
    var bucket = Model.dayBucket(item.due, now)
    if (bucket === "today") return time
    if (bucket === "tomorrow") return strings.t("when.tomorrow").arg(time)
    if (delta < 6 * 86400000) return loc.toString(date, "ddd") + " " + time
    return loc.toString(date, "d MMM")
  }

  readonly property string stateLabel: !statusLoaded ? strings.t("state.loading")
    : status.state === "missing" ? strings.t("state.missing")
    : !ready ? strings.t("state.uninit")
    : unlocked ? strings.t("state.unlocked") : strings.t("state.locked")

  readonly property string syncLabel: {
    now
    if (syncing) return strings.t("sync.running")
    if (!status.syncConfigured) return strings.t("sync.off")
    if (status.syncError !== "") return strings.t("sync.error").arg(status.syncError)
    if (isFinite(status.lastSync)) return strings.t("sync.last").arg(relAgo(status.lastSync))
    return strings.t("sync.never")
  }

  // ---------------------------------------------------------------- colors

  readonly property color fg: Commons.Color.foreground
  readonly property color barFg: bar ? bar.barForeground : fg
  readonly property color dim: Qt.darker(fg, 1.55)
  readonly property color accent: Commons.Color.accent
  readonly property color urgentColor: Commons.Color.urgent
  readonly property color subtle: Qt.alpha(fg, 0.06)
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family
  readonly property int radius: Math.max(2, Math.round(Style.space(4)))

  // ================================================================ BAR

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  WidgetButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: ""
    labelVisible: false
    hasVisualContent: true
    tooltipText: ""
    fixedWidth: root.vertical ? -1 : face.implicitWidth + Style.space(12)
    fixedHeight: root.vertical ? face.implicitHeight + Style.space(10) : -1

    onPressed: function(b) {
      hoverTimer.stop()
      if (b === Qt.RightButton) root.ready ? root.toggleLock() : root.unlock()
      else if (b === Qt.MiddleButton) root.sync()
      else { root.hoverOpen = false; root.primary() }
    }
    onTooltipHoveredChanged: {
      if (tooltipHovered) { closeTimer.stop(); hoverTimer.restart() }
      else { hoverTimer.stop(); closeTimer.restart() }
    }

    Flow {
      id: face
      anchors.centerIn: parent
      flow: root.vertical ? Flow.TopToBottom : Flow.LeftToRight
      spacing: Style.space(3)
      scale: button.pressScale

      Item {
        id: glyphBox
        width: glyph.implicitWidth + (bang.visible ? bang.implicitWidth * 0.6 : 0)
        height: glyph.implicitHeight

        Text {
          id: glyph
          textFormat: Text.PlainText
          text: root.unlocked ? root.openGlyph : root.lockGlyph
          color: root.barFg
          opacity: root.unlocked ? 1 : (root.ready || !root.statusLoaded ? 0.5 : 0.28)
          font.family: root.fontFamily
          font.pixelSize: Style.bar.iconFont
          Behavior on opacity { NumberAnimation { duration: Style.duration(160); easing.type: Easing.OutCubic } }

          // Breathes while a sync or lock runs.
          SequentialAnimation on scale {
            running: root.busyVerb !== "" && Style.duration(520) > 0
            loops: Animation.Infinite
            alwaysRunToEnd: true
            NumberAnimation { to: 0.82; duration: Style.duration(520); easing.type: Easing.InOutSine }
            NumberAnimation { to: 1; duration: Style.duration(520); easing.type: Easing.InOutSine }
          }
        }

        Text {
          id: bang
          visible: root.statusLoaded && !root.ready
          textFormat: Text.PlainText
          text: "!"
          x: glyph.implicitWidth - implicitWidth * 0.4
          y: -Style.space(2)
          color: root.barFg
          opacity: 0.8
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          font.bold: true
        }
      }

      Rectangle {
        id: countPill
        visible: root.showCount && root.ready && root.due.count > 0
        readonly property bool late: root.due.overdue > 0
        height: Math.round(Style.font.caption * 1.35)
        width: Math.max(height, countText.implicitWidth + Style.space(8))
        y: root.vertical ? 0 : Math.round((glyphBox.height - height) / 2)
        radius: root.radius
        color: late ? root.urgentColor : Qt.alpha(root.barFg, 0.14)

        Text {
          id: countText
          anchors.centerIn: parent
          textFormat: Text.PlainText
          text: root.due.count > 99 ? "99+" : Commons.I18n.formatNumber(root.due.count)
          color: countPill.late ? Commons.Color.background : root.barFg
          font.family: root.fontFamily
          font.pixelSize: Math.round(Style.font.caption * 0.95)
          font.bold: true
          font.features: { "tnum": 1 }
        }
      }
    }
  }

  // ================================================================ CARD
  //
  // Opens after a short hover and stays while the pointer is on the icon or
  // the card, so its buttons can be used.

  property bool hoverOpen: false
  onHoverOpenChanged: if (hoverOpen) refresh()

  Timer {
    id: hoverTimer
    interval: 350
    onTriggered: {
      if (!button.tooltipHovered || !root.bar) return
      var other = root.bar.activePopout
      if (other && other !== hoverOwner) return   // don't steal another open panel
      root.hoverOpen = true
    }
  }
  Timer {
    id: closeTimer
    interval: 300
    onTriggered: if (!button.tooltipHovered && !card.containsMouse) root.hoverOpen = false
  }
  QtObject {
    id: hoverOwner
    function close() { root.hoverOpen = false }
  }

  PopupCard {
    id: card
    anchorItem: button
    owner: hoverOwner
    bar: root.bar
    triggerMode: "hover"
    open: root.hoverOpen
    contentWidth: card.fittedContentWidth(Style.space(350))
    contentHeight: card.fittedContentHeight(content.implicitHeight)
    onContainsMouseChanged: if (containsMouse) closeTimer.stop(); else closeTimer.restart()

    Column {
      id: content
      width: parent.width
      spacing: Style.space(12)

      // ---- header ---------------------------------------------------------
      RowLayout {
        width: parent.width
        spacing: Style.space(8)

        PlainText {
          text: root.unlocked ? root.openGlyph : root.lockGlyph
          color: root.unlocked ? root.accent : root.dim
          font.pixelSize: Style.font.heading
        }
        PlainText {
          text: strings.t("title")
          font.pixelSize: Style.font.title
          font.bold: true
        }
        Rectangle {
          implicitWidth: stateText.implicitWidth + Style.space(12)
          implicitHeight: stateText.implicitHeight + Style.space(4)
          radius: root.radius
          readonly property color tint: !root.statusLoaded ? root.dim
            : !root.ready ? root.urgentColor : (root.unlocked ? root.accent : root.dim)
          color: Qt.alpha(tint, 0.16)
          PlainText {
            id: stateText
            anchors.centerIn: parent
            text: root.stateLabel
            color: parent.tint
            font.pixelSize: Style.font.caption
            font.bold: true
          }
        }
        Item { Layout.fillWidth: true }
        PlainText {
          visible: root.ready && root.status.device !== ""
          Layout.maximumWidth: Style.space(110)
          elide: Text.ElideRight
          text: root.status.device
          color: root.dim
          font.pixelSize: Style.font.caption
        }
      }

      // ---- not set up ----------------------------------------------------
      PlainText {
        visible: root.statusLoaded && !root.ready
        width: parent.width
        wrapMode: Text.Wrap
        text: root.status.state === "missing" ? strings.t("missing.body") : strings.t("uninit.body")
        color: root.dim
        font.pixelSize: Style.font.bodySmall
      }

      // ---- groups (only when there is more than one) ----------------------
      Flow {
        visible: root.ready && root.status.groups.length > 1
        width: parent.width
        spacing: Style.space(10)
        Repeater {
          model: root.ready ? root.status.groups : []
          Row {
            id: gRow
            required property var modelData
            spacing: Style.space(4)
            PlainText {
              text: gRow.modelData.unlocked ? root.openGlyph : root.lockGlyph
              color: gRow.modelData.unlocked ? root.accent : root.dim
              font.pixelSize: Style.font.caption
            }
            PlainText {
              text: gRow.modelData.name
              color: gRow.modelData.unlocked ? root.fg : root.dim
              font.pixelSize: Style.font.caption
            }
          }
        }
      }

      // ---- next up -------------------------------------------------------
      Column {
        visible: root.ready
        width: parent.width
        spacing: Style.space(8)

        RowLayout {
          width: parent.width
          spacing: Style.space(8)
          PlainText {
            text: strings.t("next.title")
            color: root.dim
            font.pixelSize: Style.font.caption
            font.bold: true
            font.capitalization: Font.AllUppercase
            font.letterSpacing: 0.6
          }
          Item { Layout.fillWidth: true }
          PlainText {
            visible: root.due.overdue > 0
            text: strings.tn("next.overdueCount", root.due.overdue).arg(Commons.I18n.formatNumber(root.due.overdue))
            color: root.urgentColor
            font.pixelSize: Style.font.caption
            font.bold: true
          }
          PlainText {
            visible: root.due.count > 0
            text: strings.tn("next.count", root.due.count).arg(Commons.I18n.formatNumber(root.due.count))
            color: root.dim
            font.pixelSize: Style.font.caption
          }
        }

        PlainText {
          visible: root.upcoming.length === 0
          text: root.agenda.ok && isFinite(root.agenda.generated) ? strings.t("next.empty") : strings.t("next.notLoaded")
          color: root.dim
          font.pixelSize: Style.font.bodySmall
        }

        Repeater {
          model: root.upcoming
          RowLayout {
            id: rowItem
            required property var modelData
            readonly property bool late: Model.isOverdue(modelData, root.now)
            width: parent.width
            spacing: Style.space(10)

            PlainText {
              Layout.preferredWidth: Style.space(104)
              Layout.alignment: Qt.AlignTop
              elide: Text.ElideRight
              text: root.whenLabel(rowItem.modelData)
              color: rowItem.late ? root.urgentColor : root.accent
              font.pixelSize: Style.font.bodySmall
              font.bold: rowItem.late
              font.features: { "tnum": 1 }
            }
            Column {
              Layout.fillWidth: true
              spacing: Style.space(1)
              PlainText {
                width: parent.width
                elide: Text.ElideRight
                // Meetings carry a people glyph so they stand out from reminders.
                text: (rowItem.modelData.type === "meeting" ? "\u{f000e}  " : "") + rowItem.modelData.title
                font.pixelSize: Style.font.bodySmall
              }
              PlainText {
                visible: rowItem.modelData.where !== ""
                width: parent.width
                elide: Text.ElideRight
                text: "@" + rowItem.modelData.where
                color: root.dim
                font.pixelSize: Style.font.caption
              }
            }
          }
        }

        PlainText {
          visible: root.agenda.items.length > root.upcoming.length
          readonly property int more: root.agenda.items.length - root.upcoming.length
          text: strings.tn("next.more", more).arg(Commons.I18n.formatNumber(more))
          color: root.dim
          font.pixelSize: Style.font.caption
        }
        // While locked the list comes from a cache: say how old it is.
        PlainText {
          visible: !root.unlocked && root.upcoming.length > 0 && isFinite(root.agenda.generated)
          text: strings.t("next.asOf").arg(root.relAgo(root.agenda.generated))
          color: root.dim
          font.pixelSize: Style.font.caption
          font.italic: true
        }
      }

      Rectangle { visible: root.ready; width: parent.width; height: 1; color: Qt.alpha(root.fg, 0.08) }

      // ---- sync ----------------------------------------------------------
      RowLayout {
        visible: root.ready
        width: parent.width
        spacing: Style.space(6)
        readonly property bool bad: !root.syncing && root.status.syncConfigured && root.status.syncError !== ""
        PlainText {
          Layout.alignment: Qt.AlignTop
          text: parent.bad ? "\u{f0026}" : "\u{f04e6}"
          color: parent.bad ? root.urgentColor : root.dim
          font.pixelSize: Style.font.bodySmall
        }
        PlainText {
          Layout.fillWidth: true
          wrapMode: Text.Wrap
          maximumLineCount: 3
          elide: Text.ElideRight
          text: root.syncLabel
          color: parent.bad ? root.urgentColor : root.dim
          font.pixelSize: Style.font.caption
        }
      }

      // A failed sync usually shows up in status too; say it once.
      PlainText {
        visible: root.actionError !== "" && root.actionError !== root.status.syncError
        width: parent.width
        wrapMode: Text.Wrap
        maximumLineCount: 3
        elide: Text.ElideRight
        text: root.actionError
        color: root.urgentColor
        font.pixelSize: Style.font.caption
      }

      // ---- actions -------------------------------------------------------
      RowLayout {
        width: parent.width
        spacing: Style.space(4)

        ActionButton {
          visible: root.ready
          glyph: "\u{f0349}"; label: strings.t("action.search")
          onClicked: root.launch("vault-menu")
        }
        ActionButton {
          visible: root.ready
          glyph: "\u{f0415}"; label: strings.t("action.add")
          onClicked: root.launch("vault-capture")
        }
        ActionButton {
          visible: root.ready
          glyph: "\u{f03eb}"; label: strings.t("action.log")
          onClicked: root.launch("vault-log")
        }
        ActionButton {
          visible: root.ready
          glyph: "\u{f00ed}"; label: strings.t("action.app")
          onClicked: root.launch("vault-app")
        }
        ActionButton {
          visible: root.ready
          enabled: root.status.syncConfigured && root.busyVerb === ""
          glyph: "\u{f04e6}"; label: strings.t("action.sync")
          busy: root.syncing
          onClicked: root.sync()
        }
        ActionButton {
          visible: root.ready
          enabled: root.busyVerb === ""
          glyph: root.unlocked ? root.lockGlyph : root.openGlyph
          label: root.unlocked ? strings.t("action.lock") : strings.t("action.unlock")
          busy: root.busyVerb === "lock"
          tint: root.unlocked ? root.dim : root.accent
          onClicked: root.toggleLock()
        }
        ActionButton {
          visible: root.statusLoaded && root.status.state === "uninit"
          glyph: "\u{f018d}"; label: strings.t("action.setup")
          tint: root.accent
          onClicked: root.unlock()
        }
      }
    }
  }

  // ================================================================ PARTS

  component PlainText: Text {
    textFormat: Text.PlainText
    color: root.fg
    font.family: root.fontFamily
    font.pixelSize: Style.font.body
  }

  // Glyph over a small label; the six of them share the card's width.
  component ActionButton: Rectangle {
    id: ab
    property string glyph: ""
    property string label: ""
    property color tint: root.fg
    property bool busy: false
    signal clicked()

    Layout.fillWidth: true
    implicitHeight: abCol.implicitHeight + Style.space(12)
    radius: root.radius
    opacity: enabled ? 1 : 0.35
    color: abTap.pressed && enabled ? Qt.alpha(root.fg, 0.12)
      : (abHover.hovered && enabled ? root.subtle : "transparent")

    HoverHandler { id: abHover; cursorShape: ab.enabled ? Qt.PointingHandCursor : Qt.ArrowCursor }
    TapHandler { id: abTap; onTapped: if (ab.enabled) ab.clicked() }

    Column {
      id: abCol
      anchors.centerIn: parent
      spacing: Style.space(3)
      scale: abTap.pressed && ab.enabled ? 0.95 : 1
      Behavior on scale { NumberAnimation { duration: Style.duration(120); easing.type: Easing.OutCubic } }

      Text {
        id: abGlyph
        anchors.horizontalCenter: parent.horizontalCenter
        textFormat: Text.PlainText
        text: ab.glyph
        color: abHover.hovered && ab.enabled ? root.fg : ab.tint
        font.family: root.fontFamily
        font.pixelSize: Style.font.title
        RotationAnimation on rotation {
          running: ab.busy && Style.duration(1000) > 0
          loops: Animation.Infinite
          from: 0; to: 360
          duration: 1000
          onStopped: abGlyph.rotation = 0
        }
      }
      Text {
        anchors.horizontalCenter: parent.horizontalCenter
        textFormat: Text.PlainText
        text: ab.label
        color: abHover.hovered && ab.enabled ? root.fg : root.dim
        font.family: root.fontFamily
        font.pixelSize: Style.font.caption
      }
    }
  }
}
